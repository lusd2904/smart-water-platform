package chemstock

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/bays", h.bays)
	g.GET("/lots", h.lots)
	g.POST("/lots", h.createLot)
	g.GET("/txns", h.txns)
	g.POST("/txns", h.createTxn)
	g.PUT("/txns/:id/confirm", h.confirm)
	g.GET("/stocktakes", h.stocktakes)
	g.POST("/stocktakes", h.createStocktake)
	g.PUT("/stocktakes/:id/approve", h.approve)
}
func scopePlantIDs(db *gorm.DB, role string, plantIDs []uint) []uint {
	if strings.EqualFold(strings.TrimSpace(role), "admin") && plantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return []uint{}
		}
		var ids []uint
		_ = db.Table("plants").Pluck("id", &ids).Error
		return ids
	}
	return plantIDs
}
func (h *Handler) ids(c *gin.Context) []uint {
	sc := mw.Get(c)
	return scopePlantIDs(h.DB.WithContext(c.Request.Context()), sc.Role, sc.PlantIDs)
}
func (h *Handler) scope(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, ruleError("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbiddenError("无权访问该厂站数据")
		}
		q = q.Where("plant_id=?", n)
	}
	return q, nil
}

type forbiddenError string

func (e forbiddenError) Error() string { return string(e) }
func respondErr(c *gin.Context, e error) {
	var f forbiddenError
	switch {
	case errors.As(e, &f):
		resp.Fail(c, 403, e.Error())
	case IsRuleError(e):
		resp.Fail(c, 400, e.Error())
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	default:
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func (h *Handler) list(c *gin.Context, m any, out any) {
	q, e := h.scope(c, m)
	if e == nil {
		e = q.Order("id desc").Find(out).Error
	}
	if e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) bays(c *gin.Context) { var a []StorageBay; h.list(c, &StorageBay{}, &a) }
func (h *Handler) lots(c *gin.Context) { var a []ChemLot; h.list(c, &ChemLot{}, &a) }
func (h *Handler) txns(c *gin.Context) { var a []ChemTxn; h.list(c, &ChemTxn{}, &a) }
func (h *Handler) stocktakes(c *gin.Context) {
	var a []StocktakeAudit
	h.list(c, &StocktakeAudit{}, &a)
}
func (h *Handler) check(c *gin.Context, p uint) bool {
	if p == 0 {
		respondErr(c, ruleError("请选择厂站"))
		return false
	}
	if !httputil.ContainsPlant(h.ids(c), p) {
		respondErr(c, forbiddenError("无权访问该厂站数据"))
		return false
	}
	return true
}
func (h *Handler) createLot(c *gin.Context) {
	var r ChemLot
	if c.ShouldBindJSON(&r) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	if e := CreateLot(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createTxn(c *gin.Context) {
	var r ChemTxn
	if c.ShouldBindJSON(&r) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	r.HandlerUserID = actor.UserID
	if actor.Name != "" {
		r.Handler = actor.Name
	}
	if e := CreateTxn(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) id(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, ruleError("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) confirm(c *gin.Context) {
	id, e := h.id(c)
	if e != nil {
		respondErr(c, e)
		return
	}
	var in struct {
		Reviewer string `json:"reviewer"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	var t ChemTxn
	if e = h.DB.WithContext(c.Request.Context()).First(&t, id).Error; e != nil {
		respondErr(c, e)
		return
	}
	if !h.check(c, t.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	reviewer := in.Reviewer
	if actor.Name != "" {
		reviewer = actor.Name
	}
	if e = ConfirmTxnByActor(h.DB.WithContext(c.Request.Context()), id, reviewer, actor.UserID); e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已完成"})
}
func (h *Handler) createStocktake(c *gin.Context) {
	var r StocktakeAudit
	if c.ShouldBindJSON(&r) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !h.check(c, r.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	r.CounterUserID = actor.UserID
	if actor.Name != "" {
		r.Counter = actor.Name
	}
	if e := CreateStocktake(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approve(c *gin.Context) {
	id, e := h.id(c)
	if e != nil {
		respondErr(c, e)
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	var a StocktakeAudit
	if e = h.DB.WithContext(c.Request.Context()).First(&a, id).Error; e != nil {
		respondErr(c, e)
		return
	}
	if !h.check(c, a.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	approver := in.Approver
	if actor.Name != "" {
		approver = actor.Name
	}
	if e = ApproveStocktakeByActor(h.DB.WithContext(c.Request.Context()), id, approver, actor.UserID); e != nil {
		respondErr(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已核销"})
}
