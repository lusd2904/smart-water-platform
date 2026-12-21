package waterinsure

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Handler 提供水务资产与责任保单、理赔、打款核销与续保接口。
type Handler struct {
	DB *gorm.DB
}

// EnsureSchema 确保水务资产保单与理赔领域数据表结构已迁移。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&InsurePolicy{}, &InsureClaim{}, &InsurePayout{}, &PolicyRenewal{})
}

// Register 注册 T76-03 水务资产保单与理赔核销领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/policies", h.listPolicies)
	g.POST("/policies", h.createPolicy)
	g.GET("/claims", h.listClaims)
	g.POST("/claims", h.createClaim)
	g.PUT("/claims/:id/approve", h.approveClaim)
	g.GET("/payouts", h.listPayouts)
	g.POST("/payouts", h.createPayout)
	g.PUT("/payouts/:id/verify", h.verifyPayout)
	g.GET("/renewals", h.listRenewals)
	g.POST("/renewals", h.createRenewal)
	g.PUT("/renewals/:id/approve", h.approveRenewal)
}

func bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, ok := raw.(*mw.Scope)
	if !ok || sc == nil {
		return nil
	}
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := bizScope(c)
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

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := bizScope(c)
	if sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或凭证号已存在，请勿重复提交"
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

func listRecords[T any](h *Handler, c *gin.Context, modelPtr any) {
	q, err := h.scopedQuery(c, modelPtr)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listPolicies(c *gin.Context) { listRecords[InsurePolicy](h, c, &InsurePolicy{}) }
func (h *Handler) listClaims(c *gin.Context)   { listRecords[InsureClaim](h, c, &InsureClaim{}) }
func (h *Handler) listPayouts(c *gin.Context)  { listRecords[InsurePayout](h, c, &InsurePayout{}) }
func (h *Handler) listRenewals(c *gin.Context) { listRecords[PolicyRenewal](h, c, &PolicyRenewal{}) }

type createPolicyInput struct {
	PlantID        uint       `json:"plantId"`
	PolicyNo       string     `json:"policyNo"`
	InsurerName    string     `json:"insurerName"`
	PolicyType     string     `json:"policyType"`
	CoverageYuan   float64    `json:"coverageYuan"`
	DeductibleYuan float64    `json:"deductibleYuan"`
	StartAt        *time.Time `json:"startAt"`
	EndAt          *time.Time `json:"endAt"`
}

func (h *Handler) createPolicy(c *gin.Context) {
	var in createPolicyInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := InsurePolicy{
		PlantID:        in.PlantID,
		PolicyNo:       in.PolicyNo,
		InsurerName:    in.InsurerName,
		PolicyType:     in.PolicyType,
		CoverageYuan:   in.CoverageYuan,
		DeductibleYuan: in.DeductibleYuan,
		StartAt:        in.StartAt,
		EndAt:          in.EndAt,
	}
	if err := createPolicy(h.DB.WithContext(c.Request.Context()), ids, &row, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createClaimInput struct {
	PlantID          uint    `json:"plantId"`
	PolicyID         uint    `json:"policyId"`
	ClaimNo          string  `json:"claimNo"`
	IncidentDesc     string  `json:"incidentDesc"`
	AssessedLossYuan float64 `json:"assessedLossYuan"`
}

func (h *Handler) createClaim(c *gin.Context) {
	var in createClaimInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前报案人"))
		return
	}
	now := time.Now()
	row := InsureClaim{
		PlantID:          in.PlantID,
		PolicyID:         in.PolicyID,
		ClaimNo:          in.ClaimNo,
		IncidentDesc:     in.IncidentDesc,
		AssessedLossYuan: in.AssessedLossYuan,
		OccurredAt:       &now,
		Reporter:         name,
		ReporterUserID:   uid,
	}
	if err := createClaim(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveClaim(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核赔人"))
		return
	}
	updated, err := approveClaim(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

type createPayoutInput struct {
	PlantID       uint    `json:"plantId"`
	ClaimID       uint    `json:"claimId"`
	BankReceiptNo string  `json:"bankReceiptNo"`
	AmountYuan    float64 `json:"amountYuan"`
}

func (h *Handler) createPayout(c *gin.Context) {
	var in createPayoutInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前制单人"))
		return
	}
	row := InsurePayout{
		PlantID:       in.PlantID,
		ClaimID:       in.ClaimID,
		BankReceiptNo: in.BankReceiptNo,
		AmountYuan:    in.AmountYuan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := createPayout(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyPayout(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	updated, err := verifyPayout(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

type createRenewalInput struct {
	PlantID           uint       `json:"plantId"`
	OldPolicyID       uint       `json:"oldPolicyId"`
	NewPolicyNo       string     `json:"newPolicyNo"`
	NewCoverageYuan   float64    `json:"newCoverageYuan"`
	NewDeductibleYuan float64    `json:"newDeductibleYuan"`
	NewEndAt          *time.Time `json:"newEndAt"`
}

func (h *Handler) createRenewal(c *gin.Context) {
	var in createRenewalInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前续保发起人"))
		return
	}
	row := PolicyRenewal{
		PlantID:           in.PlantID,
		OldPolicyID:       in.OldPolicyID,
		NewPolicyNo:       in.NewPolicyNo,
		NewCoverageYuan:   in.NewCoverageYuan,
		NewDeductibleYuan: in.NewDeductibleYuan,
		NewEndAt:          in.NewEndAt,
		Proposer:          name,
		ProposerUserID:    uid,
	}
	if err := createRenewal(h.DB.WithContext(c.Request.Context()), ids, &row, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRenewal(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	rn, newPolicy, err := approveRenewal(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"renewal": rn, "newPolicy": newPolicy})
}
