package watertheft

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

// Handler 提供反窃水稽查立案、违约核定、回单核销与移送执法 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t78-water-theft 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/cases", h.listCases)
	g.POST("/cases", h.createCase)
	g.GET("/assessments", h.listAssessments)
	g.POST("/assessments", h.createAssessment)
	g.PUT("/assessments/:id/approve", h.approveAssessment)
	g.GET("/recoveries", h.listRecoveries)
	g.POST("/recoveries", h.createRecovery)
	g.PUT("/recoveries/:id/verify", h.verifyRecovery)
	g.GET("/referrals", h.listReferrals)
	g.POST("/referrals", h.createReferral)
	g.PUT("/referrals/:id/approve", h.approveReferral)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := h.bizScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), h.bizScope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或回单号已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	if out == nil {
		out = make([]T, 0)
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listCases(c *gin.Context) { listRecords[TheftCase](h, c, &TheftCase{}) }
func (h *Handler) listAssessments(c *gin.Context) {
	listRecords[TheftAssessment](h, c, &TheftAssessment{})
}
func (h *Handler) listRecoveries(c *gin.Context) { listRecords[TheftRecovery](h, c, &TheftRecovery{}) }
func (h *Handler) listReferrals(c *gin.Context)  { listRecords[TheftReferral](h, c, &TheftReferral{}) }

type createCaseInput struct {
	PlantID         uint   `json:"plantId"`
	CaseNo          string `json:"caseNo"`
	AccountNo       string `json:"accountNo"`
	SuspectName     string `json:"suspectName"`
	TheftMethod     string `json:"theftMethod"`
	EvidenceSummary string `json:"evidenceSummary"`
	RefusedRectify  bool   `json:"refusedRectify"`
}

func (h *Handler) createCase(c *gin.Context) {
	var in createCaseInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前立案人"))
		return
	}
	now := time.Now()
	row := TheftCase{
		PlantID:         in.PlantID,
		CaseNo:          in.CaseNo,
		AccountNo:       in.AccountNo,
		SuspectName:     in.SuspectName,
		TheftMethod:     in.TheftMethod,
		EvidenceSummary: in.EvidenceSummary,
		RefusedRectify:  in.RefusedRectify,
		FoundAt:         &now,
		Reporter:        name,
		ReporterUserID:  uid,
	}
	if err := CreateCase(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createAssessmentInput struct {
	PlantID        uint    `json:"plantId"`
	CaseID         uint    `json:"caseId"`
	AssessNo       string  `json:"assessNo"`
	DiameterMm     float64 `json:"diameterMm"`
	FlowVelocityMs float64 `json:"flowVelocityMs"`
	DurationHours  float64 `json:"durationHours"`
	UnitPriceYuan  float64 `json:"unitPriceYuan"`
	PenaltyRate    float64 `json:"penaltyRate"`
}

func (h *Handler) createAssessment(c *gin.Context) {
	var in createAssessmentInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核定人"))
		return
	}
	row := TheftAssessment{
		PlantID:        in.PlantID,
		CaseID:         in.CaseID,
		AssessNo:       in.AssessNo,
		DiameterMm:     in.DiameterMm,
		FlowVelocityMs: in.FlowVelocityMs,
		DurationHours:  in.DurationHours,
		UnitPriceYuan:  in.UnitPriceYuan,
		PenaltyRate:    in.PenaltyRate,
		Creator:        name,
		CreatorUserID:  uid,
	}
	if err := CreateAssessment(h.DB.WithContext(c.Request.Context()), &row, h.plantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveAssessment(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if err := ApproveAssessment(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row TheftAssessment
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TheftAssessment{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createRecoveryInput struct {
	PlantID       uint    `json:"plantId"`
	CaseID        uint    `json:"caseId"`
	AssessmentID  uint    `json:"assessmentId"`
	BankReceiptNo string  `json:"bankReceiptNo"`
	AmountYuan    float64 `json:"amountYuan"`
}

func (h *Handler) createRecovery(c *gin.Context) {
	var in createRecoveryInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前登记人"))
		return
	}
	row := TheftRecovery{
		PlantID:       in.PlantID,
		CaseID:        in.CaseID,
		AssessmentID:  in.AssessmentID,
		BankReceiptNo: in.BankReceiptNo,
		AmountYuan:    in.AmountYuan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRecovery(h.DB.WithContext(c.Request.Context()), &row, h.plantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyRecovery(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核销复核人"))
		return
	}
	if err := VerifyRecovery(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row TheftRecovery
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TheftRecovery{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createReferralInput struct {
	PlantID    uint   `json:"plantId"`
	CaseID     uint   `json:"caseId"`
	ReferralNo string `json:"referralNo"`
	AgencyName string `json:"agencyName"`
	LegalBasis string `json:"legalBasis"`
}

func (h *Handler) createReferral(c *gin.Context) {
	var in createReferralInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前提请人"))
		return
	}
	row := TheftReferral{
		PlantID:        in.PlantID,
		CaseID:         in.CaseID,
		ReferralNo:     in.ReferralNo,
		AgencyName:     in.AgencyName,
		LegalBasis:     in.LegalBasis,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateReferral(h.DB.WithContext(c.Request.Context()), &row, h.plantIDs(c)); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveReferral(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前批准人"))
		return
	}
	if err := ApproveReferral(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row TheftReferral
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TheftReferral{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
