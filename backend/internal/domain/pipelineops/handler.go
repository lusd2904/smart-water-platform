package pipelineops

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) scope(c *gin.Context, model any) (*gorm.DB, error) {
	ids := mw.Get(c).PlantIDs
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, model, out any) {
	q, e := h.scope(c, model)
	if e != nil {
		fail(c, e)
		return
	}
	if e = q.Order("id DESC").Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) excavations(c *gin.Context) {
	var rows []ExcavationPermit
	h.list(c, &ExcavationPermit{}, &rows)
}
func (h *Handler) pressures(c *gin.Context) {
	var rows []PressureTest
	h.list(c, &PressureTest{}, &rows)
}
func (h *Handler) watertights(c *gin.Context) {
	var rows []WatertightTest
	h.list(c, &WatertightTest{}, &rows)
}
func (h *Handler) intakes(c *gin.Context) { var rows []GisIntake; h.list(c, &GisIntake{}, &rows) }
func allowed(c *gin.Context, id uint) error {
	if id == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) createExcavation(c *gin.Context) {
	var v ExcavationPermit
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := validateExcavation(&v); e != nil {
		fail(c, e)
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) updateExcavation(c *gin.Context) {
	id, e := recordID(c)
	if e != nil {
		fail(c, e)
		return
	}
	q, e := h.scope(c, &ExcavationPermit{})
	if e != nil {
		fail(c, e)
		return
	}
	var old ExcavationPermit
	if e = q.First(&old, id).Error; e != nil {
		fail(c, e)
		return
	}
	if e = allowed(c, old.PlantID); e != nil {
		fail(c, e)
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Status != "已批准" && in.Status != "已完工" {
		fail(c, invalid("许可状态仅可变更为已批准或已完工"))
		return
	}
	old.Status = in.Status
	if e = h.DB.WithContext(c.Request.Context()).Model(&old).Where("plant_id = ?", old.PlantID).Update("status", old.Status).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, old)
}
func (h *Handler) createPressure(c *gin.Context) {
	var v PressureTest
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := createPressure(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createWatertight(c *gin.Context) {
	var v WatertightTest
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := createWatertight(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createIntake(c *gin.Context) {
	var v GisIntake
	if !bind(c, &v) {
		return
	}
	if e := allowed(c, v.PlantID); e != nil {
		fail(c, e)
		return
	}
	if v.TestType != "打压" && v.TestType != "闭水" {
		fail(c, invalid("试验类型仅支持打压或闭水"))
		return
	}
	if v.TestID == 0 || v.SegmentCode == "" || v.Builder == "" {
		fail(c, invalid("请填写试验编号、管段编码和施工方"))
		return
	}
	v.Status = "待入库"
	v.IngestedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func recordID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) ingest(c *gin.Context) {
	id, e := recordID(c)
	if e == nil {
		e = Ingest(h.DB.WithContext(c.Request.Context()), id, mw.Get(c).PlantIDs)
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已入库", "ingestedAt": time.Now()})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	h := &Handler{DB: db}
	schemaErr := EnsureSchema(db)
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, http.StatusInternalServerError, "管网施工运维领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/excavations", h.excavations)
	g.POST("/excavations", h.createExcavation)
	g.PUT("/excavations/:id/status", h.updateExcavation)
	g.GET("/pressure-tests", h.pressures)
	g.POST("/pressure-tests", h.createPressure)
	g.GET("/watertight-tests", h.watertights)
	g.POST("/watertight-tests", h.createWatertight)
	g.GET("/gis-intakes", h.intakes)
	g.POST("/gis-intakes", h.createIntake)
	g.PUT("/gis-intakes/:id/ingest", h.ingest)
}
