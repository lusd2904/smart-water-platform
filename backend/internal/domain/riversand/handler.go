package riversand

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

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{db}
	g.GET("/permits", h.list(&SandPermit{}))
	g.POST("/permits", h.createPermit)
	g.GET("/manifests", h.list(&TransportManifest{}))
	g.POST("/manifests", h.issue)
	g.PUT("/manifests/:id/verify", h.verify)
	g.GET("/shoreline-projects", h.list(&ShorelineProject{}))
	g.POST("/shoreline-projects", h.createProject)
	g.PUT("/shoreline-projects/:id/review", h.review)
	g.PUT("/shoreline-projects/:id/approve", h.approve)
	g.GET("/seizures", h.list(&PatrolSeizure{}))
	g.POST("/seizures", h.createSeizure)
	g.PUT("/seizures/:id/payable", h.payable)
	g.PUT("/seizures/:id/close", h.close)
}
func (h Handler) ids(c *gin.Context) []uint {
	return PlantIDsForScope(h.DB.WithContext(c.Request.Context()), mw.Get(c))
}
func (h Handler) fail(c *gin.Context, e error) {
	var re RuleError
	switch {
	case errors.As(e, &re):
		code := 400
		if strings.Contains(string(re), "无权") {
			code = 403
		}
		resp.Fail(c, code, e.Error())
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	default:
		resp.Fail(c, 500, "数据库操作失败")
	}
}
func (h Handler) allowed(c *gin.Context, p uint) bool {
	if p > 0 && httputil.ContainsPlant(h.ids(c), p) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(m any) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := h.ids(c)
		var out any
		switch m.(type) {
		case *SandPermit:
			out = &[]SandPermit{}
		case *TransportManifest:
			out = &[]TransportManifest{}
		case *ShorelineProject:
			out = &[]ShorelineProject{}
		default:
			out = &[]PatrolSeizure{}
		}
		if len(ids) == 0 {
			resp.OK(c, gin.H{"list": []any{}})
			return
		}
		q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
		if e := q.Order("id DESC").Limit(500).Find(out).Error; e != nil {
			h.fail(c, e)
			return
		}
		resp.OK(c, gin.H{"list": out})
	}
}
func (h Handler) bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) id(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		resp.Fail(c, 400, "记录编号无效")
		return 0, false
	}
	return uint(n), true
}
func (h Handler) createPermit(c *gin.Context) {
	var p SandPermit
	if !h.bind(c, &p) {
		return
	}
	if !h.allowed(c, p.PlantID) {
		return
	}
	if strings.TrimSpace(p.PermitNo) == "" || !finitePositive(p.ApprovedM3) {
		h.fail(c, rule("许可证编号或核定许可量无效"))
		return
	}
	p.ID = 0
	p.UsedM3 = 0
	p.Status = "生效中"
	if e := h.DB.WithContext(c.Request.Context()).Create(&p).Error; e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, p)
}
func (h Handler) issue(c *gin.Context) {
	var p TransportManifest
	if !h.bind(c, &p) {
		return
	}
	ids := h.ids(c)
	if !h.allowed(c, p.PlantID) {
		return
	}
	if e := IssueManifest(h.DB.WithContext(c.Request.Context()), &p, actor(h.DB, mw.Get(c)), ids, nowUTC()); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, p)
}
func (h Handler) verify(c *gin.Context) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, ok := h.id(c)
	if !ok {
		return
	}
	if e := VerifyManifest(h.DB.WithContext(c.Request.Context()), id, ids, actor(h.DB, mw.Get(c))); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已核验"})
}
func (h Handler) createProject(c *gin.Context) {
	var p ShorelineProject
	if !h.bind(c, &p) {
		return
	}
	if !h.allowed(c, p.PlantID) {
		return
	}
	if e := CreateShoreline(h.DB.WithContext(c.Request.Context()), &p); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, p)
}
func (h Handler) review(c *gin.Context) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, ok := h.id(c)
	if !ok {
		return
	}
	var in struct {
		Conclusion string `json:"reviewConclusion"`
	}
	if !h.bind(c, &in) {
		return
	}
	if e := ReviewShoreline(h.DB.WithContext(c.Request.Context()), id, ids, actor(h.DB, mw.Get(c)), in.Conclusion); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "已审查待批"})
}
func (h Handler) approve(c *gin.Context) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, ok := h.id(c)
	if !ok {
		return
	}
	if e := ApproveShoreline(h.DB.WithContext(c.Request.Context()), id, ids, actor(h.DB, mw.Get(c))); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "已批复"})
}
func (h Handler) createSeizure(c *gin.Context) {
	var p PatrolSeizure
	if !h.bind(c, &p) {
		return
	}
	if !h.allowed(c, p.PlantID) {
		return
	}
	a := actor(h.DB, mw.Get(c))
	p.Officer = a.Name
	p.OfficerUserID = a.UserID
	if e := CreateSeizure(h.DB.WithContext(c.Request.Context()), &p); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, p)
}
func (h Handler) payable(c *gin.Context) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, ok := h.id(c)
	if !ok {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var p PatrolSeizure
	if e := httputil.ApplyPlantScope(db.Model(&PatrolSeizure{}), "plant_id", ids).First(&p, "id = ?", id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if e := MarkPayable(db, id, p.PlantID, ids); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "待缴款"})
}
func (h Handler) close(c *gin.Context) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, ok := h.id(c)
	if !ok {
		return
	}
	var in struct {
		Voucher string `json:"paymentVoucher"`
	}
	if !h.bind(c, &in) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var p PatrolSeizure
	if e := httputil.ApplyPlantScope(db.Model(&PatrolSeizure{}), "plant_id", ids).First(&p, "id = ?", id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if e := CloseSeizure(db, id, p.PlantID, ids, actor(h.DB, mw.Get(c)), in.Voucher); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"status": "已结案"})
}
