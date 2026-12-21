package supplierperf

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&VendorProfile{}, &QuarterlyEval{}, &VendorBlacklist{}, &QualityClaim{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/vendors", h.vendors)
	g.POST("/vendors", h.createVendor)
	g.GET("/evals", h.evals)
	g.POST("/evals", h.createEval)
	g.GET("/blacklists", h.blacklists)
	g.POST("/blacklists", h.createBlacklist)
	g.PUT("/blacklists/:id/release", h.release)
	g.GET("/claims", h.claims)
	g.POST("/claims", h.createClaim)
	g.PUT("/claims/:id/settle", h.settle)
	g.GET("/award-check/:vendorId", h.award)
}
func (h *Handler) plantIDs(c *gin.Context) []uint {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, ok := raw.(*mw.Scope)
	if !ok || sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		_ = h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
		return ids
	}
	return sc.PlantIDs
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}
func fail(c *gin.Context, e error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(e, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func list[T any](h *Handler, c *gin.Context, m any, out *[]T) {
	q, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Find(out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) vendors(c *gin.Context) { var x []VendorProfile; list(h, c, &VendorProfile{}, &x) }
func (h *Handler) evals(c *gin.Context)   { var x []QuarterlyEval; list(h, c, &QuarterlyEval{}, &x) }
func (h *Handler) blacklists(c *gin.Context) {
	var x []VendorBlacklist
	list(h, c, &VendorBlacklist{}, &x)
}
func (h *Handler) claims(c *gin.Context) { var x []QualityClaim; list(h, c, &QualityClaim{}, &x) }
func (h *Handler) actor(c *gin.Context) (uint, string) {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return 0, ""
	}
	sc, ok := raw.(*mw.Scope)
	if !ok || sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	n := a.Name
	if n == "" {
		n = a.Username
	}
	return a.UserID, strings.TrimSpace(n)
}
func oneOf(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}
func (h *Handler) createVendor(c *gin.Context) {
	var r VendorProfile
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.VendorCode = strings.TrimSpace(r.VendorCode)
	r.VendorName = strings.TrimSpace(r.VendorName)
	r.Category = strings.TrimSpace(r.Category)
	r.CreditCode = strings.TrimSpace(r.CreditCode)
	if r.VendorCode == "" || r.VendorName == "" || !oneOf(r.Category, "药剂", "设备", "管材", "工程服务") {
		fail(c, invalid("供应商档案信息无效"))
		return
	}
	r.ID = 0
	r.Status = "正常准入"
	r.Grade = "C"
	if e := h.DB.WithContext(c.Request.Context()).Create(&r).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createEval(c *gin.Context) {
	var r QuarterlyEval
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前评定人"))
		return
	}
	r.ID = 0
	r.EvaluatorUserID = uid
	r.Evaluator = name
	now := time.Now()
	r.EvaluatedAt = &now
	if e := createEval(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createBlacklist(c *gin.Context) {
	var r VendorBlacklist
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.CaseNo = strings.TrimSpace(r.CaseNo)
	r.Reason = strings.TrimSpace(r.Reason)
	if r.VendorID == 0 || r.CaseNo == "" || r.Reason == "" {
		fail(c, invalid("黑名单案件编号、供应商与不良行为不能为空"))
		return
	}
	if r.BannedUntil == nil || !r.BannedUntil.After(time.Now()) {
		fail(c, invalid("禁入截止时间无效"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	ids := h.plantIDs(c)
	r.ID = 0
	r.ApplicantUserID = uid
	r.Applicant = name
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.ReleasedAt = nil
	r.Status = "冻结中"
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var v VendorProfile
		if e := httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, "id = ? AND plant_id = ?", r.VendorID, r.PlantID).Error; e != nil {
			return e
		}
		if e := tx.Create(&r).Error; e != nil {
			return e
		}
		res := httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", ids).Where("id = ? AND plant_id = ?", r.VendorID, r.PlantID).Update("status", "黑名单冻结")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("供应商状态更新冲突")
		}
		return nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) release(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	ctx := c.Request.Context()
	e = releaseBlacklist(h.DB.WithContext(ctx), id, ids, name, uid, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	var r VendorBlacklist
	e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&VendorBlacklist{}), "plant_id", ids).First(&r, id).Error
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createClaim(c *gin.Context) {
	var r QualityClaim
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	r.ClaimNo = strings.TrimSpace(r.ClaimNo)
	r.IssueDesc = strings.TrimSpace(r.IssueDesc)
	if r.VendorID == 0 || r.ClaimNo == "" || math.IsNaN(r.ClaimAmountYuan) || math.IsInf(r.ClaimAmountYuan, 0) || r.ClaimAmountYuan < 0 {
		fail(c, invalid("索赔信息无效"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前提出人"))
		return
	}
	ids := h.plantIDs(c)
	var v VendorProfile
	if e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&VendorProfile{}), "plant_id", ids).First(&v, "id = ? AND plant_id = ?", r.VendorID, r.PlantID).Error; e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.ProposerUserID = uid
	r.Proposer = name
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.VoucherNo = ""
	r.Status = "待核销"
	r.SettledAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&r).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) settle(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct {
		VoucherNo string `json:"voucherNo"`
	}
	if !bind(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	ctx := c.Request.Context()
	e = settleClaim(h.DB.WithContext(ctx), id, ids, in.VoucherNo, name, uid, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	var r QualityClaim
	e = httputil.ApplyPlantScope(h.DB.WithContext(ctx).Model(&QualityClaim{}), "plant_id", ids).First(&r, id).Error
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) award(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("vendorId"), 10, 32)
	if e != nil || id == 0 {
		fail(c, invalid("供应商编号无效"))
		return
	}
	if len(h.plantIDs(c)) == 0 {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e = checkAward(h.DB.WithContext(c.Request.Context()), h.plantIDs(c), uint(id)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"eligible": true})
}
