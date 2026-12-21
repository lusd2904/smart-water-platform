package watertariff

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

func (h *Handler) ids(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return []uint{}
	}
	var ids []uint
	if h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return []uint{}
	}
	return ids
}
func (h *Handler) scoped(c *gin.Context, m any) (*gorm.DB, []uint, int) {
	ids := h.ids(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, ids, 400
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, ids, 403
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, ids, 0
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, _, code := h.scoped(c, m)
	if code != 0 {
		resp.Fail(c, code, "厂站参数或权限错误")
		return
	}
	if e := q.Order("id DESC").Find(out).Error; e != nil {
		resp.Fail(c, 500, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) costList(c *gin.Context)    { var v []CostAudit; h.list(c, &CostAudit{}, &v) }
func (h *Handler) planList(c *gin.Context)    { var v []TariffPlan; h.list(c, &TariffPlan{}, &v) }
func (h *Handler) hearingList(c *gin.Context) { var v []HearingRecord; h.list(c, &HearingRecord{}, &v) }
func (h *Handler) claimList(c *gin.Context)   { var v []SubsidyClaim; h.list(c, &SubsidyClaim{}, &v) }
func allowed(c *gin.Context, ids []uint, id uint) bool {
	if id == 0 || !httputil.ContainsPlant(ids, id) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func (h *Handler) createCost(c *gin.Context) {
	var v CostAudit
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !allowed(c, h.ids(c), v.PlantID) {
		return
	}
	v.ID = 0
	if e := CreateCostAudit(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e, "成本监审参数无效")
		return
	}
	resp.OK(c, v)
}
func parseID(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(n), e == nil && n > 0
}
func (h *Handler) review(c *gin.Context) {
	id, ok := parseID(c)
	var in struct {
		Reviewer string `json:"reviewer"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if e := ReviewCostAudit(h.DB.WithContext(c.Request.Context()), id, h.ids(c), in.Reviewer); e != nil {
		fail(c, e, "审定未通过")
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已审定"})
}
func (h *Handler) createPlan(c *gin.Context) {
	var v TariffPlan
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !allowed(c, h.ids(c), v.PlantID) {
		return
	}
	v.ID = 0
	if e := CreateTariffPlan(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e, "调价方案参数无效")
		return
	}
	resp.OK(c, v)
}
func (h *Handler) approve(c *gin.Context) {
	id, ok := parseID(c)
	var in struct {
		Approver string `json:"approver"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if e := ApproveTariffPlan(h.DB.WithContext(c.Request.Context()), id, h.ids(c), in.Approver); e != nil {
		fail(c, e, "调价批准未通过")
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已批准"})
}
func (h *Handler) createHearing(c *gin.Context) {
	var v HearingRecord
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !allowed(c, h.ids(c), v.PlantID) {
		return
	}
	v.ID = 0
	if e := CreateHearingRecord(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e, "听证记录参数无效")
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createClaim(c *gin.Context) {
	var v SubsidyClaim
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if !allowed(c, h.ids(c), v.PlantID) {
		return
	}
	v.ID = 0
	if e := CreateSubsidyClaim(h.DB.WithContext(c.Request.Context()), &v); e != nil {
		fail(c, e, "补贴申领参数无效")
		return
	}
	resp.OK(c, v)
}
func (h *Handler) disburse(c *gin.Context) {
	id, ok := parseID(c)
	var in struct {
		Approver string `json:"approver"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return
	}
	if e := DisburseSubsidy(h.DB.WithContext(c.Request.Context()), id, h.ids(c), in.Approver); e != nil {
		fail(c, e, "拨付未通过")
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已拨付"})
}
func fail(c *gin.Context, e error, invalid string) {
	switch {
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "关联记录不存在")
	case errors.Is(e, ErrDenied):
		resp.Fail(c, 400, invalid)
	default:
		resp.Fail(c, 500, "处理失败")
	}
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/cost-audits", h.costList)
	g.POST("/cost-audits", h.createCost)
	g.PUT("/cost-audits/:id/review", h.review)
	g.GET("/tariff-plans", h.planList)
	g.POST("/tariff-plans", h.createPlan)
	g.PUT("/tariff-plans/:id/approve", h.approve)
	g.GET("/hearing-records", h.hearingList)
	g.POST("/hearing-records", h.createHearing)
	g.GET("/subsidy-claims", h.claimList)
	g.POST("/subsidy-claims", h.createClaim)
	g.PUT("/subsidy-claims/:id/disburse", h.disburse)
}
