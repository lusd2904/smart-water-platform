package fixedasset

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
	h := &Handler{db}
	g.GET("/cards", h.cards)
	g.POST("/cards", h.createCard)
	g.PUT("/cards/:id/depreciate", h.depreciate)
	g.GET("/transfers", h.transfers)
	g.POST("/transfers", h.createTransfer)
	g.PUT("/transfers/:id/receive", h.receive)
	g.GET("/scraps", h.scraps)
	g.POST("/scraps", h.createScrap)
	g.PUT("/scraps/:id/approve", h.approveScrap)
	g.GET("/stocktakes", h.stocktakes)
	g.POST("/stocktakes", h.createStocktake)
	g.PUT("/stocktakes/:id/review", h.reviewStocktake)
}
func (h *Handler) ids(c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return []uint{}
	}
	if s.PlantIDs != nil {
		return s.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(s.Role), "admin") || !h.DB.Migrator().HasTable("plants") {
		return []uint{}
	}
	var ids []uint
	if h.DB.WithContext(c.Request.Context()).Table("plants").Pluck("id", &ids).Error != nil {
		return []uint{}
	}
	return ids
}
func (h *Handler) allowed(c *gin.Context, p uint) bool {
	return p > 0 && httputil.ContainsPlant(h.ids(c), p)
}
func (h *Handler) list(c *gin.Context, m, out any, transfer bool) {
	ids := h.ids(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问厂站数据")
		return
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if transfer {
		q = q.Or("to_plant_id IN ?", ids)
	}
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 || !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if transfer {
			q = h.DB.WithContext(c.Request.Context()).Model(m).Where("plant_id = ? OR to_plant_id = ?", n, n)
		} else {
			q = q.Where("plant_id = ?", n)
		}
	}
	if e := q.Order("id desc").Find(out).Error; e != nil {
		resp.Fail(c, 500, "查询固定资产数据失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) cards(c *gin.Context) { var x []AssetCard; h.list(c, &AssetCard{}, &x, false) }
func (h *Handler) transfers(c *gin.Context) {
	var x []AssetTransfer
	h.list(c, &AssetTransfer{}, &x, true)
}
func (h *Handler) scraps(c *gin.Context) { var x []AssetScrap; h.list(c, &AssetScrap{}, &x, false) }
func (h *Handler) stocktakes(c *gin.Context) {
	var x []AssetStocktake
	h.list(c, &AssetStocktake{}, &x, false)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}
func (h *Handler) fail(c *gin.Context, e error) {
	var f forbiddenError
	switch {
	case errors.As(e, &f):
		resp.Fail(c, 403, e.Error())
	case IsRuleError(e):
		resp.Fail(c, 400, e.Error())
	case errors.Is(e, gorm.ErrRecordNotFound):
		resp.Fail(c, 404, "记录不存在")
	default:
		resp.Fail(c, 500, "固定资产业务操作失败")
	}
}

type forbiddenError string

func (e forbiddenError) Error() string { return string(e) }
func (h *Handler) createCard(c *gin.Context) {
	var r AssetCard
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		resp.Fail(c, 403, "无权写入该厂站数据")
		return
	}
	if e := CreateCard(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) depreciate(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		h.fail(c, e)
		return
	}
	var in struct {
		Amount float64 `json:"amount"`
	}
	if !bind(c, &in) {
		return
	}
	var a AssetCard
	if e = h.DB.WithContext(c.Request.Context()).First(&a, id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if !h.allowed(c, a.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站资产")
		return
	}
	if e = AccrueDepreciation(h.DB.WithContext(c.Request.Context()), id, in.Amount); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已计提"})
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, ruleError("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) createTransfer(c *gin.Context) {
	var r AssetTransfer
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) || !h.allowed(c, r.ToPlantID) {
		resp.Fail(c, 403, "调出与调入厂站均须在授权范围内")
		return
	}
	uid, name := h.actor(c)
	r.ApplicantUserID = uid
	r.Applicant = name
	if e := CreateTransfer(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) receive(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		h.fail(c, e)
		return
	}
	var t AssetTransfer
	if e = h.DB.WithContext(c.Request.Context()).First(&t, id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if !h.allowed(c, t.PlantID) || !h.allowed(c, t.ToPlantID) {
		resp.Fail(c, 403, "无权操作该调拨单")
		return
	}
	uid, name := h.actor(c)
	if e = ReceiveTransfer(h.DB.WithContext(c.Request.Context()), id, uid, name); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已完成"})
}
func (h *Handler) createScrap(c *gin.Context) {
	var r AssetScrap
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		resp.Fail(c, 403, "无权写入该厂站数据")
		return
	}
	uid, name := h.actor(c)
	r.ApplicantUserID = uid
	r.Applicant = name
	if e := CreateScrap(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approveScrap(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		h.fail(c, e)
		return
	}
	var s AssetScrap
	if e = h.DB.WithContext(c.Request.Context()).First(&s, id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if !h.allowed(c, s.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站报废单")
		return
	}
	var in struct {
		TechAppraisalDocNo string  `json:"techAppraisalDocNo"`
		ResolutionDocNo    string  `json:"resolutionDocNo"`
		SalvageValue       float64 `json:"salvageValue"`
		SalvageVoucherNo   string  `json:"salvageVoucherNo"`
	}
	if !bind(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if e = ApproveScrap(h.DB.WithContext(c.Request.Context()), id, uid, name, in.TechAppraisalDocNo, in.ResolutionDocNo, in.SalvageVoucherNo, in.SalvageValue); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已报废核销"})
}
func (h *Handler) createStocktake(c *gin.Context) {
	var r AssetStocktake
	if !bind(c, &r) {
		return
	}
	if !h.allowed(c, r.PlantID) {
		resp.Fail(c, 403, "无权写入该厂站数据")
		return
	}
	uid, name := h.actor(c)
	r.CounterUserID = uid
	r.Counter = name
	if e := CreateStocktake(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewStocktake(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		h.fail(c, e)
		return
	}
	var s AssetStocktake
	if e = h.DB.WithContext(c.Request.Context()).First(&s, id).Error; e != nil {
		h.fail(c, e)
		return
	}
	if !h.allowed(c, s.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站盘点单")
		return
	}
	uid, name := h.actor(c)
	if e = ReviewStocktake(h.DB.WithContext(c.Request.Context()), id, uid, name); e != nil {
		h.fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已核销"})
}
