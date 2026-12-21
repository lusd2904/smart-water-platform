package customerbi

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func allowed(c *gin.Context, id uint) error {
	if id == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		return requestError{status: 403, message: "无权访问该厂站数据"}
	}
	return nil
}
func idOf(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) scope(c *gin.Context, model any) (*gorm.DB, error) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", mw.Get(c).PlantIDs)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if e = allowed(c, uint(n)); e != nil {
			return nil, e
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func list(c *gin.Context, q *gorm.DB, rows any) {
	if e := q.Order("id DESC").Find(rows).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) quotas(c *gin.Context) {
	var rows []Quota
	q, e := h.scope(c, &Quota{})
	if e != nil {
		fail(c, e)
		return
	}
	list(c, q, &rows)
}
func (h *Handler) createQuota(c *gin.Context) {
	var in Quota
	if !bind(c, &in) {
		return
	}
	if e := allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := normalizeQuota(&in); e != nil {
		fail(c, e)
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&in).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) updateQuota(c *gin.Context) {
	id, e := idOf(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in Quota
	if !bind(c, &in) {
		return
	}
	q, e := h.scope(c, &Quota{})
	if e != nil {
		fail(c, e)
		return
	}
	var row Quota
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{403, "禁止转移厂站数据"})
		return
	}
	in.PlantID = row.PlantID
	if e = normalizeQuota(&in); e != nil {
		fail(c, e)
		return
	}
	row.CustomerCode, row.CustomerName, row.Industry, row.Period, row.PlanVolumeM3, row.BasePrice, row.SupplyPromise, row.Status = in.CustomerCode, in.CustomerName, in.Industry, in.Period, in.PlanVolumeM3, in.BasePrice, in.SupplyPromise, in.Status
	if e = h.DB.WithContext(c.Request.Context()).Save(&row).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) surcharges(c *gin.Context) {
	var rows []SurchargeBill
	q, e := h.scope(c, &SurchargeBill{})
	if e != nil {
		fail(c, e)
		return
	}
	list(c, q, &rows)
}
func (h *Handler) createSurcharge(c *gin.Context) {
	var in SurchargeBill
	if !bind(c, &in) {
		return
	}
	q, e := findQuota(h.DB.WithContext(c.Request.Context()), in.QuotaID, mw.Get(c).PlantIDs)
	if e != nil {
		fail(c, e)
		return
	}
	if e = allowed(c, q.PlantID); e != nil {
		fail(c, e)
		return
	}
	if q.Status != "执行中" {
		fail(c, invalid("已停用定额不能核算超计划加价"))
		return
	}
	if strings.TrimSpace(in.BillNo) == "" || strings.TrimSpace(in.Calculator) == "" || !finite(in.ActualVolumeM3) {
		fail(c, invalid("请填写单号、核算人和实际用水量"))
		return
	}
	if in.ActualVolumeM3 < 0 {
		fail(c, invalid("实际用水量须为非负数"))
		return
	}
	over, rate, t1, t2, t3, total, e := CalculateSurcharge(q.PlanVolumeM3, in.ActualVolumeM3, q.BasePrice)
	if e != nil {
		fail(c, e)
		return
	}
	in.PlantID, in.CustomerName, in.Period, in.PlanVolumeM3, in.BasePrice = q.PlantID, q.CustomerName, q.Period, q.PlanVolumeM3, q.BasePrice
	in.OverVolumeM3, in.OverRatePct, in.Tier1Fee, in.Tier2Fee, in.Tier3Fee, in.TotalSurcharge = over, rate, t1, t2, t3, total
	in.Status = "待核销"
	if e = h.DB.WithContext(c.Request.Context()).Create(&in).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) verifySurcharge(c *gin.Context) {
	id, e := idOf(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct{ Reviewer string }
	if !bind(c, &in) {
		return
	}
	in.Reviewer = strings.TrimSpace(in.Reviewer)
	if in.Reviewer == "" {
		fail(c, invalid("核销人不能为空"))
		return
	}
	q, e := h.scope(c, &SurchargeBill{})
	if e != nil {
		fail(c, e)
		return
	}
	var row SurchargeBill
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if row.Status == "已核销" {
		fail(c, invalid("该核算单已核销"))
		return
	}
	if strings.EqualFold(in.Reviewer, strings.TrimSpace(row.Calculator)) {
		fail(c, invalid("核销人与核算人必须为不同人员"))
		return
	}
	now := time.Now()
	res := h.DB.WithContext(c.Request.Context()).Model(&SurchargeBill{}).
		Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, "待核销").
		Updates(map[string]any{"reviewer": in.Reviewer, "status": "已核销", "verified_at": now})
	if res.Error != nil {
		fail(c, res.Error)
		return
	}
	if res.RowsAffected != 1 {
		fail(c, invalid("该核算单已核销，禁止重复核销"))
		return
	}
	row.Reviewer = in.Reviewer
	row.Status = "已核销"
	row.VerifiedAt = &now
	resp.OK(c, row)
}

func (h *Handler) balanceTests(c *gin.Context) {
	var rows []BalanceTest
	q, e := h.scope(c, &BalanceTest{})
	if e != nil {
		fail(c, e)
		return
	}
	list(c, q, &rows)
}
func (h *Handler) createBalanceTest(c *gin.Context) {
	var in BalanceTest
	if !bind(c, &in) {
		return
	}
	if e := allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := normalizeBalance(&in); e != nil {
		fail(c, e)
		return
	}
	in.Status = "待验收"
	if e := h.DB.WithContext(c.Request.Context()).Create(&in).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) approveBalanceTest(c *gin.Context) {
	id, e := idOf(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in struct{ AgencyName, CertNo, FirstReviewer, SecondReviewer string }
	if !bind(c, &in) {
		return
	}
	in.AgencyName, in.CertNo, in.FirstReviewer, in.SecondReviewer = strings.TrimSpace(in.AgencyName), strings.TrimSpace(in.CertNo), strings.TrimSpace(in.FirstReviewer), strings.TrimSpace(in.SecondReviewer)
	if in.AgencyName == "" || in.CertNo == "" {
		fail(c, invalid("检测机构和检测资质编号不能为空"))
		return
	}
	if in.FirstReviewer == "" || in.SecondReviewer == "" || strings.EqualFold(in.FirstReviewer, in.SecondReviewer) {
		fail(c, invalid("一审人与二审人不能为空且必须不同"))
		return
	}
	q, e := h.scope(c, &BalanceTest{})
	if e != nil {
		fail(c, e)
		return
	}
	var row BalanceTest
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if row.Status == "已验收" {
		fail(c, invalid("该水平衡报告已验收，禁止重复验收"))
		return
	}
	if row.Status != "待验收" {
		fail(c, invalid("当前状态不允许验收"))
		return
	}
	result := h.DB.WithContext(c.Request.Context()).Model(&BalanceTest{}).Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, "待验收").Updates(map[string]any{"agency_name": in.AgencyName, "cert_no": in.CertNo, "first_reviewer": in.FirstReviewer, "second_reviewer": in.SecondReviewer, "status": "已验收"})
	if result.Error != nil {
		fail(c, result.Error)
		return
	}
	if result.RowsAffected != 1 {
		fail(c, invalid("该水平衡报告已被处理，禁止重复验收"))
		return
	}
	if e = h.DB.WithContext(c.Request.Context()).First(&row, row.ID).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) savingCerts(c *gin.Context) {
	var rows []SavingCert
	q, e := h.scope(c, &SavingCert{})
	if e != nil {
		fail(c, e)
		return
	}
	list(c, q, &rows)
}
func (h *Handler) createSavingCert(c *gin.Context) {
	var in SavingCert
	if !bind(c, &in) {
		return
	}
	if e := allowed(c, in.PlantID); e != nil {
		fail(c, e)
		return
	}
	if e := normalizeSaving(&in); e != nil {
		fail(c, e)
		return
	}
	in.Status = "申创中"
	if e := h.DB.WithContext(c.Request.Context()).Create(&in).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) issueSavingCert(c *gin.Context) {
	id, e := idOf(c)
	if e != nil {
		fail(c, e)
		return
	}
	var in SavingCert
	if !bind(c, &in) {
		return
	}
	q, e := h.scope(c, &SavingCert{})
	if e != nil {
		fail(c, e)
		return
	}
	var row SavingCert
	if e = q.First(&row, id).Error; e != nil {
		fail(c, e)
		return
	}
	if row.Status == "已授牌" {
		fail(c, invalid("该企业已授牌，禁止重复授牌"))
		return
	}
	if in.PlantID != 0 && in.PlantID != row.PlantID {
		fail(c, requestError{403, "禁止转移厂站数据"})
		return
	}
	if strings.TrimSpace(in.Issuer) != "" {
		row.Issuer = strings.TrimSpace(in.Issuer)
	}
	if !in.ValidUntil.IsZero() {
		row.ValidUntil = in.ValidUntil
	}
	if row.Issuer == "" || row.ValidUntil.IsZero() {
		fail(c, invalid("授牌机构和有效期不能为空"))
		return
	}
	approved, e := savingGate(h.DB.WithContext(c.Request.Context()), &row, time.Now())
	if e != nil {
		fail(c, e)
		return
	}
	now := time.Now()
	result := h.DB.WithContext(c.Request.Context()).Model(&SavingCert{}).Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, "申创中").Updates(map[string]any{"balance_test_id": approved.ID, "status": "已授牌", "issued_at": now, "issuer": row.Issuer, "valid_until": row.ValidUntil})
	if result.Error != nil {
		fail(c, result.Error)
		return
	}
	if result.RowsAffected != 1 {
		fail(c, invalid("该企业已被处理，禁止重复授牌"))
		return
	}
	if e = h.DB.WithContext(c.Request.Context()).First(&row, row.ID).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}

// Register 注册重点用水户接口，并在路由可用前完成表结构初始化。
func Register(g *gin.RouterGroup, db *gorm.DB, seed bool) {
	h := &Handler{DB: db}
	schemaErr := EnsureSchema(db)
	if schemaErr == nil && seed {
		schemaErr = PolishDemoData(db)
	}
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, 500, "重点用水户领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/quotas", h.quotas)
	g.POST("/quotas", h.createQuota)
	g.PUT("/quotas/:id", h.updateQuota)
	g.GET("/surcharges", h.surcharges)
	g.POST("/surcharges", h.createSurcharge)
	g.PUT("/surcharges/:id/verify", h.verifySurcharge)
	g.GET("/balance-tests", h.balanceTests)
	g.POST("/balance-tests", h.createBalanceTest)
	g.PUT("/balance-tests/:id/approve", h.approveBalanceTest)
	g.GET("/saving-certs", h.savingCerts)
	g.POST("/saving-certs", h.createSavingCert)
	g.PUT("/saving-certs/:id/issue", h.issueSavingCert)
}
