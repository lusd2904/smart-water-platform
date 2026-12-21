package cisfin

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type HTTPHandler struct{ engine *Engine }

func NewHandler(db *gorm.DB) *HTTPHandler { return &HTTPHandler{engine: NewEngine(db)} }
func (h *HTTPHandler) Register(g *gin.RouterGroup) {
	g.GET("/overview", h.overview)
	g.GET("/einvoices", h.invoices)
	g.POST("/einvoices", h.applyInvoice)
	g.POST("/einvoices/:id/issue", h.issueInvoice)
	g.POST("/einvoices/:id/red", h.redInvoice)
	g.GET("/collections", h.collections)
	g.POST("/collections", h.recordCollection)
	g.POST("/collections/reconcile", h.reconcile)
	g.GET("/clearing-rules", h.rules)
	g.POST("/clearing-rules", h.saveRule)
	g.POST("/collections/:id/refund-review", h.refund)
	g.GET("/tariff-hearings", h.hearings)
	g.POST("/tariff-hearings", h.createHearing)
	g.POST("/tariff-hearings/:id/advance", h.advanceHearing)
	g.POST("/tariff-hearings/preview", h.preview)
	g.GET("/key-users", h.users)
	g.POST("/key-users/:id/score", h.score)
	g.GET("/audit-signals", h.signals)
	g.POST("/audit-signals/:id/verify", h.verify)
}
func scope(c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return nil
	}
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || !httputil.ContainsPlant(s.PlantIDs, uint(id)) {
			return nil
		}
		return []uint{uint(id)}
	}
	return s.PlantIDs
}
func fail(c *gin.Context, err error) { resp.Fail(c, http.StatusBadRequest, err.Error()) }
func idParam(c *gin.Context) uint    { n, _ := strconv.ParseUint(c.Param("id"), 10, 32); return uint(n) }
func (h *HTTPHandler) overview(c *gin.Context) {
	ids := scope(c)
	out := gin.H{}
	for name, model := range map[string]any{"invoices": &EInvoice{}, "collections": &CollectionDetail{}, "hearings": &TariffHearing{}, "signals": &AuditSignal{}} {
		var n int64
		httputil.ApplyPlantScope(h.engine.DB.Model(model), "plant_id", ids).Count(&n)
		out[name] = n
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) invoices(c *gin.Context) {
	var rows []EInvoice
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Limit(200).Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) applyInvoice(c *gin.Context) {
	var v EInvoice
	if c.ShouldBindJSON(&v) != nil || !httputil.ContainsPlant(scope(c), v.PlantID) {
		resp.Fail(c, 400, "发票申请信息无效或无权访问厂站")
		return
	}
	out, err := h.engine.ApplyInvoice(v)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) issueInvoice(c *gin.Context) {
	var v EInvoice
	if h.engine.DB.Where("id = ?", idParam(c)).First(&v).Error != nil || !httputil.ContainsPlant(scope(c), v.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	out, err := h.engine.IssueInvoice(v.ID)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) redInvoice(c *gin.Context) {
	var v struct {
		Amount    float64 `json:"amount"`
		TaxAmount float64 `json:"taxAmount"`
		Reason    string  `json:"reason"`
	}
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "红冲参数无效")
		return
	}
	var old EInvoice
	if h.engine.DB.First(&old, idParam(c)).Error != nil || !httputil.ContainsPlant(scope(c), old.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	out, err := h.engine.RedInvoice(old.ID, v.Amount, v.TaxAmount, v.Reason)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) collections(c *gin.Context) {
	var rows []CollectionDetail
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Limit(200).Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) recordCollection(c *gin.Context) {
	var v CollectionDetail
	if c.ShouldBindJSON(&v) != nil || !httputil.ContainsPlant(scope(c), v.PlantID) || v.ChannelTxnNo == "" || v.BillNo == "" || v.AccountNo == "" || v.Amount <= 0 {
		resp.Fail(c, 400, "渠道收款信息无效或无权访问厂站")
		return
	}
	var old CollectionDetail
	if h.engine.DB.Where("plant_id = ? AND channel_txn_no = ? AND bill_no = ?", v.PlantID, v.ChannelTxnNo, v.BillNo).First(&old).Error == nil {
		resp.OK(c, old)
		return
	}
	v.Amount = httputil.Round2(v.Amount)
	v.Status = "pending"
	if err := h.engine.DB.Create(&v).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, v)
}
func (h *HTTPHandler) reconcile(c *gin.Context) {
	var v struct {
		PlantID  uint       `json:"plantId"`
		BatchNo  string     `json:"batchNo"`
		BankName string     `json:"bankName"`
		Lines    []BankLine `json:"lines"`
	}
	if c.ShouldBindJSON(&v) != nil || !httputil.ContainsPlant(scope(c), v.PlantID) {
		resp.Fail(c, 400, "对账信息无效或无权访问厂站")
		return
	}
	b, d, err := h.engine.Reconcile(v.PlantID, v.BatchNo, v.BankName, v.Lines)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"batch": b, "details": d})
}
func (h *HTTPHandler) rules(c *gin.Context) {
	var rows []ClearingRule
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) saveRule(c *gin.Context) {
	var v ClearingRule
	if c.ShouldBindJSON(&v) != nil || !httputil.ContainsPlant(scope(c), v.PlantID) {
		resp.Fail(c, 400, "清分规则无效或无权访问厂站")
		return
	}
	if err := h.engine.SaveRule(v); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, v)
}
func (h *HTTPHandler) refund(c *gin.Context) {
	var v struct {
		Applicant string `json:"applicant"`
		Reviewer  string `json:"reviewer"`
	}
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "退款复核信息无效")
		return
	}
	var d CollectionDetail
	if h.engine.DB.First(&d, idParam(c)).Error != nil || !httputil.ContainsPlant(scope(c), d.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	if err := h.engine.Refund(d.ID, v.Applicant, v.Reviewer); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"status": "approved"})
}
func (h *HTTPHandler) hearings(c *gin.Context) {
	var rows []TariffHearing
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) createHearing(c *gin.Context) {
	var v TariffHearing
	if c.ShouldBindJSON(&v) != nil || !httputil.ContainsPlant(scope(c), v.PlantID) {
		resp.Fail(c, 400, "调价听证信息无效或无权访问厂站")
		return
	}
	if v.Version == "" || v.NewRate < 0 {
		resp.Fail(c, 400, "调价版本或水价无效")
		return
	}
	v.Status = "draft"
	v.OldRate = httputil.Round4(v.OldRate)
	v.NewRate = httputil.Round4(v.NewRate)
	if err := h.engine.DB.Create(&v).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, v)
}
func (h *HTTPHandler) advanceHearing(c *gin.Context) {
	var v struct {
		Action     string `json:"action"`
		Record     string `json:"record"`
		Approver   string `json:"approver"`
		PublicDays int    `json:"publicDays"`
	}
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "流程参数无效")
		return
	}
	var x TariffHearing
	if h.engine.DB.First(&x, idParam(c)).Error != nil || !httputil.ContainsPlant(scope(c), x.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	out, err := h.engine.AdvanceHearing(x.ID, v.Action, v.Record, v.Approver, v.PublicDays)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) preview(c *gin.Context) {
	var v struct {
		OldRate float64 `json:"oldRate"`
		NewRate float64 `json:"newRate"`
		Usage   float64 `json:"usage"`
	}
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "预演参数无效")
		return
	}
	out, err := PreviewImpact(v.OldRate, v.NewRate, v.Usage)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *HTTPHandler) users(c *gin.Context) {
	var rows []KeyUser
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) score(c *gin.Context) {
	var u KeyUser
	if h.engine.DB.First(&u, idParam(c)).Error != nil || !httputil.ContainsPlant(scope(c), u.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	sig := ScoreUser(u)
	if err := h.engine.CreateSignal(&sig); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, sig)
}
func (h *HTTPHandler) signals(c *gin.Context) {
	var rows []AuditSignal
	httputil.ApplyPlantScope(h.engine.DB, "plant_id", scope(c)).Order("id desc").Find(&rows)
	resp.OK(c, rows)
}
func (h *HTTPHandler) verify(c *gin.Context) {
	var v struct {
		FieldChecked   bool    `json:"fieldChecked"`
		Reviewer       string  `json:"reviewer"`
		RecoveryAmount float64 `json:"recoveryAmount"`
	}
	if c.ShouldBindJSON(&v) != nil {
		resp.Fail(c, 400, "核查信息无效")
		return
	}
	var s AuditSignal
	if h.engine.DB.First(&s, idParam(c)).Error != nil || !httputil.ContainsPlant(scope(c), s.PlantID) {
		resp.Fail(c, 404, "记录不存在或无权访问")
		return
	}
	if err := h.engine.VerifySignal(s.ID, v.FieldChecked, v.Reviewer, v.RecoveryAmount); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"status": "recovery_confirmed"})
}
