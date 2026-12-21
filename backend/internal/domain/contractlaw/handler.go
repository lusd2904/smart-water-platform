package contractlaw

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/drafts", h.list(func() any { return &ContractDraft{} }))
	g.POST("/drafts", h.createDraft)
	g.GET("/reviews", h.list(func() any { return &LegalReviewRecord{} }))
	g.POST("/reviews", h.createReview)
	g.GET("/seals", h.list(func() any { return &SealApproval{} }))
	g.POST("/seals", h.createSeal)
	g.PUT("/seals/:id/approve", h.approveSeal)
	g.GET("/breaches", h.list(func() any { return &BreachClaim{} }))
	g.POST("/breaches", h.createBreach)
	g.PUT("/breaches/:id/close", h.closeBreach)
}
func (h Handler) scopePlantIDs(c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return []uint{}
	}
	if s.PlantIDs != nil {
		return s.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(s.Role), "admin") || !h.DB.Migrator().HasTable(&model.Plant{}) {
		return []uint{}
	}
	var ids []uint
	if h.DB.Model(&model.Plant{}).Pluck("id", &ids).Error != nil {
		return []uint{}
	}
	return ids
}
func (h Handler) allowed(c *gin.Context, id uint) bool {
	return httputil.ContainsPlant(h.scopePlantIDs(c), id)
}
func (h Handler) actor(c *gin.Context) httputil.Actor {
	return httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
}
func (h Handler) list(factory func() any) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := h.scopePlantIDs(c)
		if len(ids) == 0 {
			resp.Fail(c, 403, "无权访问厂站数据")
			return
		}
		m := factory()
		q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
		if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
			n, e := strconv.ParseUint(raw, 10, 32)
			if e != nil || !httputil.ContainsPlant(ids, uint(n)) {
				resp.Fail(c, 403, "无权访问该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", uint(n))
		}
		var rows any
		switch m.(type) {
		case *ContractDraft:
			rows = &[]ContractDraft{}
		case *LegalReviewRecord:
			rows = &[]LegalReviewRecord{}
		case *SealApproval:
			rows = &[]SealApproval{}
		default:
			rows = &[]BreachClaim{}
		}
		if e := q.Order("id DESC").Find(rows).Error; e != nil {
			resp.Fail(c, 500, "查询失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func (h Handler) bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "提交数据格式不正确")
		return false
	}
	if !h.allowed(c, plantID(v)) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func plantID(v any) uint {
	switch x := v.(type) {
	case *ContractDraft:
		return x.PlantID
	case *LegalReviewRecord:
		return x.PlantID
	case *SealApproval:
		return x.PlantID
	case *BreachClaim:
		return x.PlantID
	}
	return 0
}
func (h Handler) run(c *gin.Context, e error) {
	if e == nil {
		resp.OK(c, gin.H{"ok": true})
		return
	}
	var oe opError
	if errors.As(e, &oe) {
		resp.Fail(c, 400, oe.message)
		return
	}
	if errors.Is(e, gorm.ErrRecordNotFound) {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	resp.Fail(c, 500, "操作失败")
}
func (h Handler) createDraft(c *gin.Context) {
	var v ContractDraft
	if !h.bind(c, &v) {
		return
	}
	h.run(c, CreateDraft(h.DB.WithContext(c.Request.Context()), &v, h.actor(c)))
}
func (h Handler) createReview(c *gin.Context) {
	var v LegalReviewRecord
	if !h.bind(c, &v) {
		return
	}
	h.run(c, CreateReview(h.DB.WithContext(c.Request.Context()), &v, h.actor(c)))
}
func (h Handler) createSeal(c *gin.Context) {
	var v SealApproval
	if !h.bind(c, &v) {
		return
	}
	h.run(c, CreateSeal(h.DB.WithContext(c.Request.Context()), &v, h.actor(c)))
}
func (h Handler) createBreach(c *gin.Context) {
	var v BreachClaim
	if !h.bind(c, &v) {
		return
	}
	h.run(c, CreateBreach(h.DB.WithContext(c.Request.Context()), &v, h.actor(c)))
}
func (h Handler) id(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录编号无效")
		return 0, false
	}
	return uint(n), true
}
func (h Handler) approveSeal(c *gin.Context) {
	id, ok := h.id(c)
	if !ok {
		return
	}
	var s SealApproval
	if e := httputil.ApplyPlantScope(h.DB.Model(&s), "plant_id", h.scopePlantIDs(c)).First(&s, id).Error; e != nil {
		resp.Fail(c, 403, "无权访问该用印单")
		return
	}
	h.run(c, ApproveSeal(h.DB.WithContext(c.Request.Context()), id, h.actor(c)))
}
func (h Handler) closeBreach(c *gin.Context) {
	id, ok := h.id(c)
	if !ok {
		return
	}
	var b BreachClaim
	if e := httputil.ApplyPlantScope(h.DB.Model(&b), "plant_id", h.scopePlantIDs(c)).First(&b, id).Error; e != nil {
		resp.Fail(c, 403, "无权访问该追责单")
		return
	}
	h.run(c, CloseBreach(h.DB.WithContext(c.Request.Context()), id, h.actor(c)))
}
