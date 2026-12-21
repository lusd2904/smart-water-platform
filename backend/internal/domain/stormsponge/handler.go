package stormsponge

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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
	g.GET("/projects", h.listProjects)
	g.POST("/projects", h.createProject)
	g.PUT("/projects/:id/archive", h.archiveProject)
	g.GET("/runoff-checks", h.listRunoffChecks)
	g.POST("/runoff-checks", h.createRunoffCheck)
	g.GET("/waterlog-points", h.listWaterlogPoints)
	g.POST("/waterlog-points", h.createWaterlogPoint)
	g.GET("/rectify-plans", h.listRectifyPlans)
	g.POST("/rectify-plans", h.createRectifyPlan)
	g.PUT("/rectify-plans/:id/close", h.closeRectifyPlan)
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

func effectivePlantIDs(c *gin.Context, db *gorm.DB) []uint {
	sc := mw.Get(c)
	if !(strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil) {
		return sc.PlantIDs
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
		return nil
	}
	return ids
}

func allowed(c *gin.Context, db *gorm.DB, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(effectivePlantIDs(c, db), plantID)
}

func scoped(c *gin.Context, db *gorm.DB, entity any) (*gorm.DB, error) {
	ids := effectivePlantIDs(c, db)
	q := httputil.ApplyPlantScope(db.WithContext(c.Request.Context()).Model(entity), "plant_id", ids)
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

func listRows[T any](h *Handler, c *gin.Context, entity any) {
	q, err := scoped(c, h.DB, entity)
	if err == nil {
		var rows []T
		err = q.Order("id DESC").Find(&rows).Error
		if err == nil {
			resp.OK(c, gin.H{"list": rows})
			return
		}
	}
	fail(c, err)
}

func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func idParam(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("记录编号无效"))
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) listProjects(c *gin.Context)       { listRows[SpongeProject](h, c, &SpongeProject{}) }
func (h *Handler) listRunoffChecks(c *gin.Context)   { listRows[RunoffCheck](h, c, &RunoffCheck{}) }
func (h *Handler) listWaterlogPoints(c *gin.Context) { listRows[WaterlogPoint](h, c, &WaterlogPoint{}) }
func (h *Handler) listRectifyPlans(c *gin.Context)   { listRows[RectifyPlan](h, c, &RectifyPlan{}) }

func (h *Handler) createProject(c *gin.Context) {
	var row SpongeProject
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	row.ProjectNo, row.ZoneName = strings.TrimSpace(row.ProjectNo), strings.TrimSpace(row.ZoneName)
	if row.ProjectNo == "" || row.ZoneName == "" || !finiteNonNegative(row.AreaHa) || row.AreaHa <= 0 || row.TargetControlPct < 0 || row.TargetControlPct > 100 {
		fail(c, invalid("海绵项目参数无效"))
		return
	}
	row.ID, row.ArchivedAt, row.Status = 0, nil, "建设中"
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) archiveProject(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := ArchiveProject(h.DB.WithContext(c.Request.Context()), id, effectivePlantIDs(c, h.DB)); err != nil {
		fail(c, err)
		return
	}
	var row SpongeProject
	q, err := scoped(c, h.DB, &SpongeProject{})
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRunoffCheck(c *gin.Context) {
	var row RunoffCheck
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if err := CreateRunoffCheck(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createWaterlogPoint(c *gin.Context) {
	var row WaterlogPoint
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	row.PointCode, row.LocationName = strings.TrimSpace(row.PointCode), strings.TrimSpace(row.LocationName)
	if row.PointCode == "" || row.LocationName == "" || (row.RiskLevel != "高" && row.RiskLevel != "中" && row.RiskLevel != "低") {
		fail(c, invalid("积水点参数无效"))
		return
	}
	row.ID, row.Status = 0, "整治中"
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRectifyPlan(c *gin.Context) {
	var row RectifyPlan
	if !bind(c, &row) {
		return
	}
	if !allowed(c, h.DB, row.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	row.PlanNo, row.MeasureDesc, row.Owner = strings.TrimSpace(row.PlanNo), strings.TrimSpace(row.MeasureDesc), strings.TrimSpace(row.Owner)
	if row.PlanNo == "" || row.MeasureDesc == "" || row.Owner == "" || row.PointID == 0 {
		fail(c, invalid("整改方案参数无效"))
		return
	}
	var point WaterlogPoint
	q, err := scoped(c, h.DB, &WaterlogPoint{})
	if err == nil {
		err = q.Where("id = ? AND plant_id = ?", row.PointID, row.PlantID).First(&point).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	row.ID, row.Status, row.ClosedAt = 0, "整改中", nil
	if err := h.DB.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeRectifyPlan(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Verifier     string
		VerifyRainMM float64
		MaxDepthCM   float64
	}
	if !bind(c, &in) {
		return
	}
	if err := CloseRectifyPlan(h.DB.WithContext(c.Request.Context()), id, in.Verifier, in.VerifyRainMM, in.MaxDepthCM, effectivePlantIDs(c, h.DB)); err != nil {
		fail(c, err)
		return
	}
	var row RectifyPlan
	q, err := scoped(c, h.DB, &RectifyPlan{})
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
