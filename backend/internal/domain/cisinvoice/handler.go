package cisinvoice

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

// Handler 提供水费数电专票防超开、红字冲销双签与月度税控结账锁 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t84-cis-invoice 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/bills", h.listBills)
	g.POST("/bills", h.createBill)
	g.GET("/invoices", h.listInvoices)
	g.POST("/invoices", h.createInvoice)
	g.GET("/red-notes", h.listRedNotes)
	g.POST("/red-notes", h.createRedNote)
	g.PUT("/red-notes/:id/approve", h.approveRedNote)
	g.PUT("/red-notes/:id/reject", h.rejectRedNote)
	g.GET("/tax-closes", h.listTaxCloses)
	g.POST("/tax-closes", h.generateTaxClose)
	g.PUT("/tax-closes/:id/close", h.closeTaxMonth)
}

// HTTP 专用输入 DTO：严禁直接绑定数据库模型，阻断客户端伪造 ID/Status/InvoicedYuan/RemainingYuan/Approver 等受控字段。
type createBillReq struct {
	PlantID      uint    `json:"plantId"`
	BillNo       string  `json:"billNo"`
	CustomerName string  `json:"customerName"`
	TaxNo        string  `json:"taxNo"`
	PeriodMonth  string  `json:"periodMonth"`
	PaidYuan     float64 `json:"paidYuan"`
}

type createInvoiceReq struct {
	PlantID     uint       `json:"plantId"`
	BillID      uint       `json:"billId"`
	InvoiceNo   string     `json:"invoiceNo"`
	InvoiceType string     `json:"invoiceType"`
	AmountYuan  float64    `json:"amountYuan"`
	IssuedAt    *time.Time `json:"issuedAt"`
}

type createRedNoteReq struct {
	PlantID   uint   `json:"plantId"`
	InvoiceID uint   `json:"invoiceId"`
	BillID    uint   `json:"billId"`
	RedNo     string `json:"redNo"`
	Reason    string `json:"reason"`
}

type generateTaxCloseReq struct {
	PlantID     uint   `json:"plantId"`
	PeriodMonth string `json:"periodMonth"`
}

func bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := bizScope(c)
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
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号、发票号或同账期记录已存在，请勿重复提交"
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

func (h *Handler) scopedListQuery(c *gin.Context, modelPtr any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0，读接口返回空集 []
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
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedListQuery(c, modelPtr)
	if err == nil && extra != nil {
		q, err = extra(q)
	}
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

func (h *Handler) listBills(c *gin.Context) {
	listRows[WaterBillQuota](h, c, &WaterBillQuota{}, func(q *gorm.DB) (*gorm.DB, error) {
		if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
			if !validPeriodMonth(pm) {
				return nil, invalid("账期月份参数格式必须为 YYYY-MM")
			}
			q = q.Where("period_month = ?", pm)
		}
		return q, nil
	})
}

func (h *Handler) listInvoices(c *gin.Context) {
	listRows[WaterInvoice](h, c, &WaterInvoice{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("billId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("账单编号参数无效")
			}
			q = q.Where("bill_id = ?", uint(n))
		}
		if it := strings.TrimSpace(c.Query("invoiceType")); it != "" {
			q = q.Where("invoice_type = ?", it)
		}
		return q, nil
	})
}

func (h *Handler) listRedNotes(c *gin.Context) {
	listRows[RedCreditNote](h, c, &RedCreditNote{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("invoiceId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("发票编号参数无效")
			}
			q = q.Where("invoice_id = ?", uint(n))
		}
		if raw := strings.TrimSpace(c.Query("billId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("账单编号参数无效")
			}
			q = q.Where("bill_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) listTaxCloses(c *gin.Context) {
	listRows[TaxMonthClose](h, c, &TaxMonthClose{}, func(q *gorm.DB) (*gorm.DB, error) {
		if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
			if !validPeriodMonth(pm) {
				return nil, invalid("税控月份参数格式必须为 YYYY-MM")
			}
			q = q.Where("period_month = ?", pm)
		}
		return q, nil
	})
}

func (h *Handler) createBill(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createBillReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前账单登记人身份"))
		return
	}
	row := WaterBillQuota{
		BillNo:        in.BillNo,
		PlantID:       in.PlantID,
		CustomerName:  in.CustomerName,
		TaxNo:         in.TaxNo,
		PeriodMonth:   in.PeriodMonth,
		PaidYuan:      in.PaidYuan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBill(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createInvoice(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createInvoiceReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前开票人身份"))
		return
	}
	now := time.Now().UTC()
	row := WaterInvoice{
		InvoiceNo:    in.InvoiceNo,
		BillID:       in.BillID,
		PlantID:      in.PlantID,
		InvoiceType:  in.InvoiceType,
		AmountYuan:   in.AmountYuan,
		Issuer:       name,
		IssuerUserID: uid,
		IssuedAt:     in.IssuedAt,
	}
	if err := CreateInvoice(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRedNote(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createRedNoteReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前红冲申请人身份"))
		return
	}
	row := RedCreditNote{
		RedNo:         in.RedNo,
		InvoiceID:     in.InvoiceID,
		BillID:        in.BillID,
		PlantID:       in.PlantID,
		Reason:        in.Reason,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRedNote(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRedNote(c *gin.Context) {
	// PUT 入口优先检查 scope != nil && len(ids) > 0 返回 403，再校验 actor
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前红冲审批人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	updated, err := ApproveRedNote(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	// 写后直接返回 engine 实体，绝不解析 URL query 参数
	resp.OK(c, updated)
}

func (h *Handler) rejectRedNote(c *gin.Context) {
	// PUT 入口优先检查 scope != nil && len(ids) > 0 返回 403，再校验 actor
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前驳回操作人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	updated, err := RejectRedNote(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	// 写后直接返回 engine 实体，绝不解析 URL query 参数
	resp.OK(c, updated)
}

func (h *Handler) generateTaxClose(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in generateTaxCloseReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前月结制单人身份"))
		return
	}
	row, err := GenerateTaxMonthClose(h.DB.WithContext(c.Request.Context()), in.PlantID, in.PeriodMonth, ids, name, uid)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeTaxMonth(c *gin.Context) {
	// PUT 入口优先检查 scope != nil && len(ids) > 0 返回 403，再校验 actor
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前结账审批人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	updated, err := CloseTaxMonth(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	// 写后直接返回 engine 实体，绝不解析 URL query 参数
	resp.OK(c, updated)
}
