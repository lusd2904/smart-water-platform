package groundwater

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&MonitorWell{}, &LevelLog{}, &ExtractQuota{}, &RechargeLog{})
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/wells", h.listWells)
	g.GET("/level-logs", h.listLevels)
	g.GET("/extract-quotas", h.listExtractions)
	g.GET("/recharge-logs", h.listRecharges)
	g.POST("/level-logs", h.createLevel)
	g.POST("/extract-quotas", h.createExtraction)
	g.POST("/recharge-logs", h.createRecharge)
	g.PUT("/wells/:id/unfreeze", h.unfreeze)
}

func (h Handler) scope(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return sc.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
func fail(c *gin.Context, err error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) plant(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scope(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, model, out any) {
	ids := h.scope(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(id)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", id)
	}
	if err := q.Order("id DESC").Limit(300).Find(out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listWells(c *gin.Context)  { rows := []MonitorWell{}; h.list(c, &MonitorWell{}, &rows) }
func (h Handler) listLevels(c *gin.Context) { rows := []LevelLog{}; h.list(c, &LevelLog{}, &rows) }
func (h Handler) listExtractions(c *gin.Context) {
	rows := []ExtractQuota{}
	h.list(c, &ExtractQuota{}, &rows)
}
func (h Handler) listRecharges(c *gin.Context) {
	rows := []RechargeLog{}
	h.list(c, &RechargeLog{}, &rows)
}
func (h Handler) actor(c *gin.Context) string {
	a := httputil.ResolveActor(h.DB, mw.Get(c))
	if s := strings.TrimSpace(a.Name); s != "" {
		return s
	}
	if s := strings.TrimSpace(a.Username); s != "" {
		return s
	}
	if a.UserID > 0 {
		return strconv.Itoa(int(a.UserID))
	}
	return ""
}
func (h Handler) createLevel(c *gin.Context) {
	var r LevelLog
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.WellID == 0 {
		fail(c, invalid("机井编号无效"))
		return
	}
	if err := recordLevel(h.DB.WithContext(c.Request.Context()), &r); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) createExtraction(c *gin.Context) {
	var r ExtractQuota
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.WellID == 0 {
		fail(c, invalid("机井编号无效"))
		return
	}
	r.Operator = h.actor(c)
	if err := recordExtraction(h.DB.WithContext(c.Request.Context()), &r); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) createRecharge(c *gin.Context) {
	var r RechargeLog
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.WellID == 0 {
		fail(c, invalid("机井编号无效"))
		return
	}
	r.Operator = h.actor(c)
	if err := recordRecharge(h.DB.WithContext(c.Request.Context()), &r); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) unfreeze(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("机井编号无效"))
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !bind(c, &in) {
		return
	}
	var well MonitorWell
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&MonitorWell{}), "plant_id", h.scope(c)).First(&well, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	if !h.plant(c, well.PlantID) {
		return
	}
	if err = unfreezeWell(h.DB.WithContext(c.Request.Context()), uint(id), in.Approver, h.actor(c)); err != nil {
		fail(c, err)
		return
	}
	if err = h.DB.WithContext(c.Request.Context()).First(&well, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, well)
}
