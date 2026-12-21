package hydromodel

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"swplatform/internal/httputil"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	return db.AutoMigrate(&ThreeLineRun{}, &XAJScenario{}, &WaterQuota{}, &WaterTaxAssessment{}, &WaterTrade{}, &TermiteHazard{}, &RuralServiceArea{}, &RuralOutageCase{}, &ReuseBatch{})
}
func plantIDs(c *gin.Context) []uint {
	ids, _ := c.Get("hydromodel.plant_ids")
	v, _ := ids.([]uint)
	return v
}
func fail(c *gin.Context, err error) { resp.Fail(c, http.StatusBadRequest, err.Error()) }
func (h *Handler) RegisterHydro(g *gin.RouterGroup) {
	g.GET("/three-line-runs", h.listThree)
	g.POST("/three-line-runs", h.createThree)
	g.POST("/three-line-runs/:id/publish", h.publishThree)
	g.GET("/xaj-scenarios", h.listXAJ)
	g.POST("/xaj-scenarios", h.createXAJ)
	g.POST("/xaj-scenarios/:id/review", h.reviewXAJ)
	g.POST("/xaj-scenarios/:id/evacuation-basis", h.evacuationBasis)
	g.GET("/water-quotas", h.listQuotas)
	g.POST("/water-quotas", h.createQuota)
	g.POST("/tax-assessments", h.assessTax)
	g.GET("/tax-assessments", h.listTax)
	g.POST("/water-trades", h.createTrade)
	g.POST("/water-trades/:id/approve", h.approveTrade)
	g.GET("/termite-hazards", h.listTermite)
	g.POST("/termite-hazards", h.createTermite)
	g.POST("/termite-hazards/:id/dispatch", h.dispatchTermite)
	g.POST("/termite-hazards/:id/recheck", h.recheckTermite)
	g.POST("/termite-hazards/:id/close", h.closeTermite)
}
func (h *Handler) RegisterRural(g *gin.RouterGroup) {
	g.GET("/service-areas", h.listAreas)
	g.POST("/service-areas", h.createArea)
	g.GET("/outage-cases", h.listOutages)
	g.POST("/outage-cases", h.createOutage)
	g.POST("/outage-cases/:id/close", h.closeOutage)
	g.GET("/reuse-batches", h.listReuse)
	g.POST("/reuse-batches", h.createReuse)
	g.POST("/reuse-batches/:id/close", h.closeReuse)
}
func scoped[T any](h *Handler, c *gin.Context, model any, rows *[]T) {
	httputil.ApplyPlantScope(h.DB.Model(model), "plant_id", plantIDs(c)).Order("id desc").Limit(200).Find(rows)
}
func (h *Handler) listThree(c *gin.Context) {
	var r []ThreeLineRun
	scoped(h, c, &ThreeLineRun{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createThree(c *gin.Context) {
	var r ThreeLineRun
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	if strings.TrimSpace(r.Name) == "" || r.RadarCoverage < 0 || r.RadarCoverage > 1 || r.RainGaugeOnline < 0 || r.RainGaugeOnline > 1 || r.HydroQC < 0 || r.HydroQC > 1 || r.Threshold <= 0 || r.Threshold > 1 || r.RainMM < 0 || r.RunoffCoefficient < 0 || r.RunoffCoefficient > 1 {
		fail(c, errors.New("预报名称、覆盖率、降雨量或降级阈值无效"))
		return
	}
	x := FuseThreeLines(ThreeLineInput{r.RadarCoverage, r.RainGaugeOnline, r.HydroQC, r.Threshold, r.RainMM, r.RunoffCoefficient})
	r.RainMM = x.RainMM
	r.RunoffMM = x.RunoffMM
	r.Status = x.Status
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) publishThree(c *gin.Context) {
	var r ThreeLineRun
	if err := httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error; err != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if r.Status == "degraded" {
		fail(c, errors.New("覆盖率不足，已拦截确定性预警发布"))
		return
	}
	if err := h.DB.Model(&r).Update("published", true).Error; err != nil {
		fail(c, err)
		return
	}
	r.Published = true
	resp.OK(c, r)
}
func (h *Handler) listXAJ(c *gin.Context) {
	var r []XAJScenario
	scoped(h, c, &XAJScenario{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createXAJ(c *gin.Context) {
	var r XAJScenario
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	if strings.TrimSpace(r.Name) == "" || r.AreaKM2 <= 0 || r.InitialRainMM < 0 || r.EvapMM < 0 || r.StorageMM < 0 || r.RunoffCoefficient < 0 || r.RunoffCoefficient > 1 {
		fail(c, errors.New("场景名称、流域参数或径流系数无效"))
		return
	}
	x := SimulateXAJ(XAJInput{r.AreaKM2, r.InitialRainMM, r.EvapMM, r.StorageMM, r.RunoffCoefficient})
	r.PeakM3S = x.PeakM3S
	r.VolumeM3 = x.VolumeM3
	if r.AreaKM2 > 0 {
		r.InundationKM2 = httputil.Round2(x.VolumeM3 / 1000000)
	}
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewXAJ(c *gin.Context) {
	var x struct {
		Reviewer string `json:"reviewer"`
	}
	var r XAJScenario
	if c.ShouldBindJSON(&x) != nil || strings.TrimSpace(x.Reviewer) == "" || httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error != nil {
		fail(c, errors.New("复核信息无效"))
		return
	}
	if err := h.DB.Model(&r).Updates(map[string]any{"reviewed": true, "reviewed_by": strings.TrimSpace(x.Reviewer)}).Error; err != nil {
		fail(c, err)
		return
	}
	r.Reviewed = true
	r.ReviewedBy = strings.TrimSpace(x.Reviewer)
	resp.OK(c, r)
}
func (h *Handler) evacuationBasis(c *gin.Context) {
	var r XAJScenario
	if httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if err := ValidateEvacuationBasis(r.Reviewed); err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.Model(&r).Update("evacuation_basis", true).Error; err != nil {
		fail(c, err)
		return
	}
	r.EvacuationBasis = true
	resp.OK(c, r)
}
func (h *Handler) listQuotas(c *gin.Context) {
	var r []WaterQuota
	scoped(h, c, &WaterQuota{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createQuota(c *gin.Context) {
	var r WaterQuota
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	if r.QuotaM3 < 0 || r.BalanceM3 < 0 || (r.BalanceM3 > r.QuotaM3 && r.QuotaM3 > 0) || (r.MeterM3 != nil && (*r.MeterM3 < 0 || math.IsNaN(*r.MeterM3) || math.IsInf(*r.MeterM3, 0))) {
		fail(c, errors.New("额度余额或表计读数无效"))
		return
	}
	if r.BalanceM3 == 0 {
		r.BalanceM3 = r.QuotaM3
	}
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) listTax(c *gin.Context) {
	var r []WaterTaxAssessment
	scoped(h, c, &WaterTaxAssessment{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) assessTax(c *gin.Context) {
	var in struct {
		QuotaID uint    `json:"quotaId"`
		TaxRate float64 `json:"taxRate"`
	}
	var q WaterQuota
	if c.ShouldBindJSON(&in) != nil || in.TaxRate < 0 || math.IsNaN(in.TaxRate) || math.IsInf(in.TaxRate, 0) || httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&q, in.QuotaID).Error != nil {
		fail(c, errors.New("额度不存在或越权"))
		return
	}
	if err := ValidateTaxMeter(q.MeterValid, q.MeterM3); err != nil {
		fail(c, err)
		return
	}
	r := WaterTaxAssessment{PlantID: q.PlantID, QuotaID: q.ID, MeterM3: *q.MeterM3, TaxRate: in.TaxRate, TaxAmount: httputil.Round2(*q.MeterM3 * in.TaxRate), Status: "assessed"}
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createTrade(c *gin.Context) {
	var r WaterTrade
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) || r.FromQuotaID == r.ToQuotaID || r.VolumeM3 <= 0 {
		fail(c, errors.New("交易参数无效"))
		return
	}
	r.Status = "pending"
	r.Approved = false
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approveTrade(c *gin.Context) {
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var t WaterTrade
		if err := httputil.ApplyPlantScope(tx, "plant_id", plantIDs(c)).First(&t, c.Param("id")).Error; err != nil {
			return err
		}
		if t.Status != "pending" {
			return errors.New("交易状态不允许审批")
		}
		claim := tx.Model(&WaterTrade{}).Where("id = ? AND status = ?", t.ID, "pending").Update("status", "processing")
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return errors.New("交易已被處理")
		}
		debit := tx.Model(&WaterQuota{}).Where("id = ? AND plant_id = ? AND balance_m3 >= ?", t.FromQuotaID, t.PlantID, t.VolumeM3).UpdateColumn("balance_m3", gorm.Expr("balance_m3 - ?", t.VolumeM3))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return errors.New("转让方额度不存在、越权或余额不足")
		}
		credit := tx.Model(&WaterQuota{}).Where("id = ? AND plant_id = ?", t.ToQuotaID, t.PlantID).UpdateColumn("balance_m3", gorm.Expr("balance_m3 + ?", t.VolumeM3))
		if credit.Error != nil {
			return credit.Error
		}
		if credit.RowsAffected != 1 {
			return errors.New("受让方额度不存在或越权")
		}
		return tx.Model(&WaterTrade{}).Where("id = ?", t.ID).Updates(map[string]any{"approved": true, "status": "completed"}).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"status": "completed"})
}
func (h *Handler) listTermite(c *gin.Context) {
	var r []TermiteHazard
	scoped(h, c, &TermiteHazard{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createTermite(c *gin.Context) {
	var r TermiteHazard
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	h.DB.Create(&r)
	resp.OK(c, r)
}
func (h *Handler) termiteUpdate(c *gin.Context, update func(*TermiteHazard) error) {
	var r TermiteHazard
	if httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if e := update(&r); e != nil {
		fail(c, e)
		return
	}
	h.DB.Save(&r)
	resp.OK(c, r)
}
func (h *Handler) dispatchTermite(c *gin.Context) {
	h.termiteUpdate(c, func(r *TermiteHazard) error { r.Dispatched = true; return nil })
}
func (h *Handler) recheckTermite(c *gin.Context) {
	h.termiteUpdate(c, func(r *TermiteHazard) error { r.Rechecked = true; return nil })
}
func (h *Handler) closeTermite(c *gin.Context) {
	h.termiteUpdate(c, func(r *TermiteHazard) error {
		if r.RiskLevel == "high" && (!r.Dispatched || !r.Rechecked) {
			return errors.New("高风险隐患须派单并复查后销号")
		}
		r.Closed = true
		return nil
	})
}
func (h *Handler) listAreas(c *gin.Context) {
	var r []RuralServiceArea
	scoped(h, c, &RuralServiceArea{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createArea(c *gin.Context) {
	var r RuralServiceArea
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	h.DB.Create(&r)
	resp.OK(c, r)
}
func (h *Handler) listOutages(c *gin.Context) {
	var r []RuralOutageCase
	scoped(h, c, &RuralOutageCase{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createOutage(c *gin.Context) {
	var r RuralOutageCase
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	if r.Status == "" {
		r.Status = "open"
	}
	h.DB.Create(&r)
	resp.OK(c, r)
}
func (h *Handler) closeOutage(c *gin.Context) {
	var r RuralOutageCase
	if httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	var in struct {
		RestoredAt     *time.Time `json:"restoredAt"`
		WaterQualityOK bool       `json:"waterQualityOk"`
	}
	if c.ShouldBindJSON(&in) != nil || in.RestoredAt == nil || !in.WaterQualityOK {
		fail(c, errors.New("关闭停水事件须填写恢复时间并确认末梢水质合格"))
		return
	}
	r.RestoredAt = in.RestoredAt
	r.WaterQualityOK = true
	r.Status = "closed"
	h.DB.Save(&r)
	resp.OK(c, r)
}
func (h *Handler) listReuse(c *gin.Context) {
	var r []ReuseBatch
	scoped(h, c, &ReuseBatch{}, &r)
	resp.OK(c, gin.H{"list": r})
}
func (h *Handler) createReuse(c *gin.Context) {
	var r ReuseBatch
	if c.ShouldBindJSON(&r) != nil || !httputil.ContainsPlant(plantIDs(c), r.PlantID) {
		fail(c, errors.New("参数无效或厂站越权"))
		return
	}
	h.DB.Create(&r)
	resp.OK(c, r)
}
func (h *Handler) closeReuse(c *gin.Context) {
	var r ReuseBatch
	if httputil.ApplyPlantScope(h.DB, "plant_id", plantIDs(c)).First(&r, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if r.EffluentTest == "" || !r.UseLimitOK || !r.ReceiverSigned {
		fail(c, errors.New("回用批次须有出水检测、用途限值合规及接收方签收"))
		return
	}
	r.Status = "closed"
	h.DB.Save(&r)
	resp.OK(c, r)
}
