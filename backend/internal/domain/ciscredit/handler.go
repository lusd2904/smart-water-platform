package ciscredit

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

// Handler 提供供水欠费户档案、催缴记录、停水令双签与减免复水双签 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t81-cis-credit 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/accounts", h.listAccounts)
	g.POST("/accounts", h.createAccount)
	g.GET("/notices", h.listNotices)
	g.POST("/notices", h.createNotice)
	g.GET("/shutoffs", h.listShutoffs)
	g.POST("/shutoffs", h.createShutoff)
	g.PUT("/shutoffs/:id/approve", h.approveShutoff)
	g.GET("/waivers", h.listWaivers)
	g.POST("/waivers", h.createWaiver)
	g.PUT("/waivers/:id/approve", h.approveWaiver)
}

type createAccountInput struct {
	PlantID      uint    `json:"plantId"`
	AccountNo    string  `json:"accountNo"`
	CustomerName string  `json:"customerName"`
	CustomerType string  `json:"customerType"`
	IsLifeline   bool    `json:"isLifeline"`
	ArrearsYuan  float64 `json:"arrearsYuan"`
	LateFeeYuan  float64 `json:"lateFeeYuan"`
	OverdueDays  int     `json:"overdueDays"`
}

type createNoticeInput struct {
	PlantID   uint   `json:"plantId"`
	AccountID uint   `json:"accountId"`
	NoticeNo  string `json:"noticeNo"`
	Channel   string `json:"channel"`
}

type createShutoffInput struct {
	PlantID   uint   `json:"plantId"`
	AccountID uint   `json:"accountId"`
	OrderNo   string `json:"orderNo"`
	Reason    string `json:"reason"`
}

type createWaiverInput struct {
	PlantID       uint    `json:"plantId"`
	AccountID     uint    `json:"accountId"`
	RecordNo      string  `json:"recordNo"`
	ActionType    string  `json:"actionType"`
	WaiveYuan     float64 `json:"waiveYuan"`
	PaidYuan      float64 `json:"paidYuan"`
	BankReceiptNo string  `json:"bankReceiptNo"`
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := h.bizScope(c)
	if sc == nil {
		return nil, false
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return []uint{}, true
		}
		var ids []uint
		if err := h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
			return []uint{}, true
		}
		return ids, true
	}
	if len(sc.PlantIDs) == 0 {
		return []uint{}, true
	}
	return sc.PlantIDs, true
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

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或唯一编码已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any, allowAccountFilter bool) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0 返回空集
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(modelPtr), "plant_id", ids)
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
	if allowAccountFilter {
		if raw := strings.TrimSpace(c.Query("accountId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("欠费户编号无效")
			}
			q = q.Where("account_id = ?", uint(n))
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, allowAccountFilter bool) {
	q, err := h.scopedQuery(c, modelPtr, allowAccountFilter)
	rows := make([]T, 0)
	if err == nil {
		err = q.Order("id DESC").Find(&rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) listAccounts(c *gin.Context) {
	listRows[ArrearsAccount](h, c, &ArrearsAccount{}, false)
}
func (h *Handler) listNotices(c *gin.Context)  { listRows[DunningNotice](h, c, &DunningNotice{}, true) }
func (h *Handler) listShutoffs(c *gin.Context) { listRows[ShutoffOrder](h, c, &ShutoffOrder{}, true) }
func (h *Handler) listWaivers(c *gin.Context) {
	listRows[FeeWaiverRestore](h, c, &FeeWaiverRestore{}, true)
}

func (h *Handler) createAccount(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createAccountInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档经办人"))
		return
	}
	row := ArrearsAccount{
		PlantID:      in.PlantID,
		AccountNo:    in.AccountNo,
		CustomerName: in.CustomerName,
		CustomerType: in.CustomerType,
		IsLifeline:   in.IsLifeline,
		ArrearsYuan:  in.ArrearsYuan,
		LateFeeYuan:  in.LateFeeYuan,
		OverdueDays:  in.OverdueDays,
	}
	if err := CreateAccount(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createNotice(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createNoticeInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前催缴经办人"))
		return
	}
	now := time.Now().UTC()
	row := DunningNotice{
		PlantID:        in.PlantID,
		AccountID:      in.AccountID,
		NoticeNo:       in.NoticeNo,
		Channel:        in.Channel,
		SentAt:         &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateNotice(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createShutoff(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createShutoffInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前停水提请人"))
		return
	}
	row := ShutoffOrder{
		PlantID:        in.PlantID,
		AccountID:      in.AccountID,
		OrderNo:        in.OrderNo,
		Reason:         in.Reason,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateShutoff(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveShutoff(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前停水审批人"))
		return
	}
	row, err := ApproveShutoff(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createWaiver(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createWaiverInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前申请提请人"))
		return
	}
	var receiptPtr *string
	if r := strings.TrimSpace(in.BankReceiptNo); r != "" {
		receiptPtr = &r
	}
	row := FeeWaiverRestore{
		PlantID:        in.PlantID,
		AccountID:      in.AccountID,
		RecordNo:       in.RecordNo,
		ActionType:     in.ActionType,
		WaiveYuan:      in.WaiveYuan,
		PaidYuan:       in.PaidYuan,
		BankReceiptNo:  receiptPtr,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateWaiver(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveWaiver(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前核销审批人"))
		return
	}
	row, err := ApproveWaiver(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
