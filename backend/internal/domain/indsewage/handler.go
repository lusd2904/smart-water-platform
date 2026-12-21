package indsewage

import (
	"errors"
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

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/enterprises", h.enterprises)
	g.POST("/enterprises", h.createEnterprise)
	g.GET("/monitors", h.monitors)
	g.POST("/monitors", h.createMonitor)
	g.GET("/bills", h.bills)
	g.PUT("/bills/:id/settle", h.settle)
	g.GET("/valve-orders", h.orders)
	g.POST("/valve-orders", h.propose)
	g.PUT("/valve-orders/:id/approve", h.approve)
}
func scopePlantIDs(db *gorm.DB, role string, ids []uint) []uint {
	if strings.EqualFold(strings.TrimSpace(role), "admin") && ids == nil {
		if !db.Migrator().HasTable("plants") {
			return []uint{}
		}
		var all []uint
		_ = db.Table("plants").Pluck("id", &all).Error
		return all
	}
	return ids
}
func (h *Handler) ids(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	return scopePlantIDs(h.DB.WithContext(c.Request.Context()), sc.Role, sc.PlantIDs)
}
func fail(c *gin.Context, e error) {
	var re ruleError
	switch {
	case errors.As(e, &re):
		resp.Fail(c, 400, e.Error())
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	default:
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, ruleError("FORBIDDEN:无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Find(out).Error
	}
	if e != nil {
		if strings.HasPrefix(e.Error(), "FORBIDDEN:") {
			resp.Fail(c, 403, strings.TrimPrefix(e.Error(), "FORBIDDEN:"))
		} else {
			fail(c, e)
		}
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) check(c *gin.Context, p uint) bool {
	if p == 0 {
		fail(c, invalid("请选择厂站"))
		return false
	}
	if !httputil.ContainsPlant(h.ids(c), p) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func (h *Handler) enterprises(c *gin.Context) {
	var rows []IndEnterprise
	h.list(c, &IndEnterprise{}, &rows)
}
func (h *Handler) monitors(c *gin.Context) {
	var rows []DischargeMonitor
	h.list(c, &DischargeMonitor{}, &rows)
}
func (h *Handler) bills(c *gin.Context) { var rows []SurchargeBill; h.list(c, &SurchargeBill{}, &rows) }
func (h *Handler) orders(c *gin.Context) {
	var rows []ValveControlOrder
	h.list(c, &ValveControlOrder{}, &rows)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) createEnterprise(c *gin.Context) {
	var r IndEnterprise
	if !bind(c, &r) {
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	if e := CreateEnterprise(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createMonitor(c *gin.Context) {
	var r DischargeMonitor
	if !bind(c, &r) {
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	now := time.Now()
	r.SampledAt = &now
	r.Analyst = a.Name
	r.AnalystUserID = a.UserID
	if e := CreateMonitor(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func id(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) settle(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var b SurchargeBill
	if e = h.DB.WithContext(c.Request.Context()).First(&b, n).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.check(c, b.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = SettleBill(h.DB.WithContext(c.Request.Context()), n, a.UserID, a.Name); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": n, "status": "已核销"})
}
func (h *Handler) propose(c *gin.Context) {
	var r ValveControlOrder
	if !bind(c, &r) {
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e := ProposeReopen(h.DB.WithContext(c.Request.Context()), &r, a.UserID, a.Name); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approve(c *gin.Context) {
	n, e := id(c)
	if e != nil {
		fail(c, e)
		return
	}
	var o ValveControlOrder
	if e = h.DB.WithContext(c.Request.Context()).First(&o, n).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.check(c, o.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	if e = ApproveReopen(h.DB.WithContext(c.Request.Context()), n, a.UserID, a.Name); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": n, "status": "已执行"})
}
