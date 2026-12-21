package waterlab

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/zones", h.zones)
	g.POST("/zones", h.createZone)
	g.GET("/patrols", h.patrols)
	g.POST("/patrols", h.createPatrol)
	g.PUT("/patrols/:id/close", h.closePatrol)
	g.GET("/pollutions", h.pollutions)
	g.POST("/pollutions", h.createPollution)
	g.PUT("/pollutions/:id/release", h.releasePollution)
	g.GET("/samples", h.samples)
	g.POST("/samples", h.createSample)
}
func fail(c *gin.Context, err error) {
	var re requestError
	code, message := http.StatusInternalServerError, "数据库操作失败"
	if errors.As(err, &re) {
		code, message = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, message = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, message)
}
func adminAll(c *gin.Context) bool {
	s := mw.Get(c)
	return s != nil && strings.EqualFold(strings.TrimSpace(s.Role), "admin") && s.PlantIDs == nil
}
func effectivePlantIDs(c *gin.Context, db *gorm.DB) []uint {
	s := mw.Get(c)
	if !adminAll(c) {
		return s.PlantIDs
	}
	var ids []uint
	if db.Migrator().HasTable("plants") {
		_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
	}
	return ids
}
func allowed(c *gin.Context, db *gorm.DB, id uint) bool {
	return id > 0 && httputil.ContainsPlant(effectivePlantIDs(c, db), id)
}
func scoped(c *gin.Context, db *gorm.DB, model any) (*gorm.DB, error) {
	ids := effectivePlantIDs(c, db)
	base := db.WithContext(c.Request.Context()).Model(model)
	q := httputil.ApplyPlantScope(base, "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}
func (h *Handler) query(c *gin.Context, model any) (*gorm.DB, error) { return scoped(c, h.DB, model) }
func (h *Handler) list(c *gin.Context, model, out any) {
	q, err := h.query(c, model)
	if err == nil {
		err = q.Order("id DESC").Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) zones(c *gin.Context) {
	var rows []ProtectionZone
	h.list(c, &ProtectionZone{}, &rows)
}
func (h *Handler) patrols(c *gin.Context) { var rows []PatrolIssue; h.list(c, &PatrolIssue{}, &rows) }
func (h *Handler) pollutions(c *gin.Context) {
	var rows []PollutionIncident
	h.list(c, &PollutionIncident{}, &rows)
}
func (h *Handler) samples(c *gin.Context) { var rows []TraceSample; h.list(c, &TraceSample{}, &rows) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) createZone(c *gin.Context) {
	var row ProtectionZone
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	row.Name = strings.TrimSpace(row.Name)
	if row.Name == "" || row.Level == "" {
		fail(c, invalid("请填写保护区名称和级别"))
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createPatrol(c *gin.Context) {
	var row PatrolIssue
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if row.ZoneID != 0 {
		var zone ProtectionZone
		q, err := h.query(c, &ProtectionZone{})
		if err == nil {
			err = q.First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error
		}
		if err != nil {
			fail(c, err)
			return
		}
	}
	row.Status = "整改中"
	if row.ReportedAt.IsZero() {
		row.ReportedAt = time.Now()
	}
	if err := h.DB.Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) closePatrol(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("巡查记录编号无效"))
		return
	}
	var in struct {
		EnforceOrderNo   string `json:"enforceOrderNo"`
		VerifyConclusion string `json:"verifyConclusion"`
	}
	if !bind(c, &in) {
		return
	}
	q, err := h.query(c, &PatrolIssue{})
	var row PatrolIssue
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err == nil {
		err = closePatrol(h.DB.WithContext(c.Request.Context()), &row, in.EnforceOrderNo, in.VerifyConclusion, effectivePlantIDs(c, h.DB))
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createPollution(c *gin.Context) {
	var row PollutionIncident
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if row.ZoneID != 0 {
		q, err := h.query(c, &ProtectionZone{})
		var zone ProtectionZone
		if err == nil {
			err = q.First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error
		}
		if err != nil {
			fail(c, err)
			return
		}
	}
	if err := createPollution(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createSample(c *gin.Context) {
	var row TraceSample
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if row.IncidentID != 0 {
		q, err := h.query(c, &PollutionIncident{})
		var incident PollutionIncident
		if err == nil {
			err = q.First(&incident, "id = ? AND plant_id = ?", row.IncidentID, row.PlantID).Error
		}
		if err != nil {
			fail(c, err)
			return
		}
	}
	if err := createSample(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) releasePollution(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("污染事件编号无效"))
		return
	}
	var in struct {
		ReleasedBy string `json:"releasedBy"`
	}
	if !bind(c, &in) {
		return
	}
	q, err := h.query(c, &PollutionIncident{})
	var row PollutionIncident
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err == nil {
		err = releasePollution(h.DB.WithContext(c.Request.Context()), uint(id), in.ReleasedBy, effectivePlantIDs(c, h.DB))
	}
	if err != nil {
		fail(c, err)
		return
	}
	q, err = h.query(c, &PollutionIncident{})
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
