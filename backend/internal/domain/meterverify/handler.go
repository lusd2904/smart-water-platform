package meterverify

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func (h *Handler) scopePlantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	_ = h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error
	return ids
}
func (h *Handler) list(c *gin.Context, model, out any) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", h.scopePlantIDs(c))
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			resp.Fail(c, 400, "厂站参数无效")
			return
		}
		if !httputil.ContainsPlant(h.scopePlantIDs(c), uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	if e := q.Order("id DESC").Find(out).Error; e != nil {
		resp.Fail(c, 500, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) meters(c *gin.Context)  { var v []TradeMeter; h.list(c, &TradeMeter{}, &v) }
func (h *Handler) orders(c *gin.Context)  { var v []VerifyOrder; h.list(c, &VerifyOrder{}, &v) }
func (h *Handler) certs(c *gin.Context)   { var v []VerifyCert; h.list(c, &VerifyCert{}, &v) }
func (h *Handler) adjusts(c *gin.Context) { var v []FeeAdjustBill; h.list(c, &FeeAdjustBill{}, &v) }
func fail(c *gin.Context, e error) {
	switch {
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	case errors.Is(e, ErrDenied):
		resp.Fail(c, 400, "业务门禁未通过")
	default:
		resp.Fail(c, 500, "处理失败")
	}
}
func (h *Handler) createMeter(c *gin.Context) {
	var v TradeMeter
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	if v.PlantID == 0 || !httputil.ContainsPlant(h.scopePlantIDs(c), v.PlantID) {
		resp.Fail(c, 403, "无权访问该厂站")
		return
	}
	if v.CaliberDN <= 0 || strings.TrimSpace(v.MeterCode) == "" {
		resp.Fail(c, 400, "水表参数无效")
		return
	}
	v.ID = 0
	v.Status = "正常计费"
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		resp.Fail(c, 500, "创建失败")
		return
	}
	resp.OK(c, v)
}
func (h *Handler) scan(c *gin.Context) {
	ids := h.scopePlantIDs(c)
	if ids == nil || len(ids) == 0 {
		resp.Fail(c, 403, "厂站范围为空")
		return
	}
	now := time.Now()
	r := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TradeMeter{}), "plant_id", ids).Where("next_verify_due < ? AND status = ?", now, "正常计费").Update("status", "超期预警")
	if r.Error != nil {
		resp.Fail(c, 500, "扫描失败")
		return
	}
	resp.OK(c, gin.H{"updated": r.RowsAffected})
}
func (h *Handler) createOrder(c *gin.Context) {
	var v VerifyOrder
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	if !httputil.ContainsPlant(h.scopePlantIDs(c), v.PlantID) {
		resp.Fail(c, 403, "无权访问该厂站")
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	v.Creator = a.Name
	if strings.TrimSpace(v.Creator) == "" {
		v.Creator = a.Username
	}
	v.CreatorUserID = a.UserID
	if e := CreateOrder(h.DB.WithContext(c.Request.Context()), &v, h.scopePlantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createCert(c *gin.Context) {
	var v VerifyCert
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	if !httputil.ContainsPlant(h.scopePlantIDs(c), v.PlantID) {
		resp.Fail(c, 403, "无权访问该厂站")
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	now := time.Now()
	v.VerifiedAt = &now
	v.Tester = a.Name
	if strings.TrimSpace(v.Tester) == "" {
		v.Tester = a.Username
	}
	v.TesterUserID = a.UserID
	if e := CreateCert(h.DB.WithContext(c.Request.Context()), &v, h.scopePlantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createAdjust(c *gin.Context) {
	var v FeeAdjustBill
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	if !httputil.ContainsPlant(h.scopePlantIDs(c), v.PlantID) {
		resp.Fail(c, 403, "无权访问该厂站")
		return
	}
	if !validNum(v.DisputeM3) || !validNum(v.UnitPrice) || math.IsInf(v.AdjustYuan, 0) {
		resp.Fail(c, 400, "数值无效")
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e := CreateAdjust(h.DB.WithContext(c.Request.Context()), &v, h.scopePlantIDs(c), a); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) approve(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		resp.Fail(c, 400, "单据编号无效")
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = ApproveAdjust(h.DB.WithContext(c.Request.Context()), uint(n), h.scopePlantIDs(c), a); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": n, "status": "已审定"})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/meters", h.meters)
	g.POST("/meters", h.createMeter)
	g.POST("/meters/scan-overdue", h.scan)
	g.GET("/orders", h.orders)
	g.POST("/orders", h.createOrder)
	g.GET("/certs", h.certs)
	g.POST("/certs", h.createCert)
	g.GET("/adjusts", h.adjusts)
	g.POST("/adjusts", h.createAdjust)
	g.PUT("/adjusts/:id/approve", h.approve)
}
