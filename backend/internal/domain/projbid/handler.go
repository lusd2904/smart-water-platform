package projbid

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

// Handler 提供涉水工程招投标保证金托管、退付双签与质疑冻结闭环 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t80-proj-bid 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/tenders", h.listTenders)
	g.POST("/tenders", h.createTender)
	g.GET("/bonds", h.listBonds)
	g.POST("/bonds", h.createBond)
	g.GET("/refunds", h.listRefunds)
	g.POST("/refunds", h.createRefund)
	g.PUT("/refunds/:id/approve", h.approveRefund)
	g.GET("/protests", h.listProtests)
	g.POST("/protests", h.createProtest)
	g.PUT("/protests/:id/resolve", h.resolveProtest)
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
	sc := h.bizScope(c)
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

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, bool, error) {
	ids := h.plantIDs(c)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, false, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, false, denied("无权访问该厂站数据")
		}
		q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids).
			Where("plant_id = ?", uint(n))
		return q, false, nil
	}
	if len(ids) == 0 {
		return nil, true, nil
	}
	return httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids), false, nil
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "数据冲突，请检查唯一编号或重复记录"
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
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any) {
	q, empty, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]T, 0)})
		return
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listTenders(c *gin.Context)  { listRecords[WaterTender](h, c, &WaterTender{}) }
func (h *Handler) listBonds(c *gin.Context)    { listRecords[BidBond](h, c, &BidBond{}) }
func (h *Handler) listRefunds(c *gin.Context)  { listRecords[BondRefund](h, c, &BondRefund{}) }
func (h *Handler) listProtests(c *gin.Context) { listRecords[TenderProtest](h, c, &TenderProtest{}) }

type createTenderInput struct {
	PlantID     uint    `json:"plantId"`
	TenderCode  string  `json:"tenderCode"`
	TenderName  string  `json:"tenderName"`
	BudgetYuan  float64 `json:"budgetYuan"`
	BondRatePct float64 `json:"bondRatePct"`
}

func (h *Handler) createTender(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createTenderInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	row := WaterTender{
		PlantID:     in.PlantID,
		TenderCode:  in.TenderCode,
		TenderName:  in.TenderName,
		BudgetYuan:  in.BudgetYuan,
		BondRatePct: in.BondRatePct,
	}
	if err := CreateTender(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createBondInput struct {
	PlantID       uint    `json:"plantId"`
	TenderID      uint    `json:"tenderId"`
	BondNo        string  `json:"bondNo"`
	BidderCode    string  `json:"bidderCode"`
	BidderName    string  `json:"bidderName"`
	AmountYuan    float64 `json:"amountYuan"`
	BankReceiptNo string  `json:"bankReceiptNo"`
	IsWinner      bool    `json:"isWinner"`
}

func (h *Handler) createBond(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createBondInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前登记人"))
		return
	}
	now := time.Now().UTC()
	row := BidBond{
		PlantID:       in.PlantID,
		TenderID:      in.TenderID,
		BondNo:        in.BondNo,
		BidderCode:    in.BidderCode,
		BidderName:    in.BidderName,
		AmountYuan:    in.AmountYuan,
		BankReceiptNo: in.BankReceiptNo,
		IsWinner:      in.IsWinner,
		PaidAt:        &now,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBond(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createRefundInput struct {
	PlantID    uint   `json:"plantId"`
	BondID     uint   `json:"bondId"`
	TenderID   uint   `json:"tenderId"`
	RefundNo   string `json:"refundNo"`
	RefundType string `json:"refundType"`
}

func (h *Handler) createRefund(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createRefundInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前退付申请人"))
		return
	}
	row := BondRefund{
		PlantID:        in.PlantID,
		BondID:         in.BondID,
		TenderID:       in.TenderID,
		RefundNo:       in.RefundNo,
		RefundType:     in.RefundType,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateRefund(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRefund(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签审批人身份"))
		return
	}
	row, err := ApproveRefund(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createProtestInput struct {
	PlantID    uint   `json:"plantId"`
	TenderID   uint   `json:"tenderId"`
	ProtestNo  string `json:"protestNo"`
	BidderName string `json:"bidderName"`
	Reason     string `json:"reason"`
}

func (h *Handler) createProtest(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createProtestInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前受理登记人"))
		return
	}
	now := time.Now().UTC()
	row := TenderProtest{
		PlantID:        in.PlantID,
		TenderID:       in.TenderID,
		ProtestNo:      in.ProtestNo,
		BidderName:     in.BidderName,
		Reason:         in.Reason,
		FiledAt:        &now,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateProtest(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type resolveProtestInput struct {
	ResolutionNote string `json:"resolutionNote"`
}

func (h *Handler) resolveProtest(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in resolveProtestInput
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前答复闭环人身份"))
		return
	}
	row, err := ResolveProtest(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ResolutionNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
