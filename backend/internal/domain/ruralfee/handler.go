package ruralfee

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

// Handler 提供农村供水联户分摊水费账单、特困兜底减免与县财政运维转移支付 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t82-rural-fee 路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/clusters", h.listClusters)
	g.POST("/clusters", h.createCluster)
	g.GET("/bills", h.listBills)
	g.POST("/bills", h.createBill)
	g.PUT("/bills/:id/verify", h.verifyBill)
	g.GET("/exempts", h.listExempts)
	g.POST("/exempts", h.createExempt)
	g.PUT("/exempts/:id/approve", h.approveExempt)
	g.GET("/transfers", h.listTransfers)
	g.POST("/transfers", h.createTransfer)
	g.PUT("/transfers/:id/approve", h.approveTransfer)
}

// HTTP 专用输入 DTO：严禁接收客户端伪造的 ID/Status/ReceivableYuan/BilledAt/Creator/Reviewer/Approver 等受控字段。
type createClusterReq struct {
	PlantID        uint    `json:"plantId"`
	ClusterCode    string  `json:"clusterCode"`
	VillageName    string  `json:"villageName"`
	HouseholdCount int     `json:"householdCount"`
	UnitPriceYuan  float64 `json:"unitPriceYuan"`
}

type createBillReq struct {
	PlantID     uint    `json:"plantId"`
	ClusterID   uint    `json:"clusterId"`
	PeriodMonth string  `json:"periodMonth"`
	BillNo      string  `json:"billNo"`
	VolumeM3    float64 `json:"volumeM3"`
}

type verifyBillReq struct {
	PaidYuan      float64 `json:"paidYuan"`
	BankReceiptNo string  `json:"bankReceiptNo"`
}

type createExemptReq struct {
	PlantID       uint    `json:"plantId"`
	ClusterID     uint    `json:"clusterId"`
	HouseholdCode string  `json:"householdCode"`
	PeriodMonth   string  `json:"periodMonth"`
	ExemptNo      string  `json:"exemptNo"`
	HouseholdName string  `json:"householdName"`
	ExemptYuan    float64 `json:"exemptYuan"`
}

type createTransferReq struct {
	PlantID     uint    `json:"plantId"`
	PeriodMonth string  `json:"periodMonth"`
	TransferNo  string  `json:"transferNo"`
	GrantYuan   float64 `json:"grantYuan"`
	VoucherNo   string  `json:"voucherNo"`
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

func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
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
		code, msg = http.StatusConflict, "单号、凭证或同账期记录已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any) (*gorm.DB, error) {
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
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, modelPtr)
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

func filterPeriodAndCluster(c *gin.Context, allowCluster bool) func(*gorm.DB) (*gorm.DB, error) {
	return func(q *gorm.DB) (*gorm.DB, error) {
		if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
			q = q.Where("period_month = ?", pm)
		}
		if allowCluster {
			if raw := strings.TrimSpace(c.Query("clusterId")); raw != "" {
				n, err := strconv.ParseUint(raw, 10, 32)
				if err != nil || n == 0 {
					return nil, invalid("联户编号无效")
				}
				q = q.Where("cluster_id = ?", uint(n))
			}
		}
		return q, nil
	}
}

func (h *Handler) listClusters(c *gin.Context) {
	listRows[VillageCluster](h, c, &VillageCluster{}, nil)
}

func (h *Handler) listBills(c *gin.Context) {
	listRows[ClusterWaterBill](h, c, &ClusterWaterBill{}, filterPeriodAndCluster(c, true))
}

func (h *Handler) listExempts(c *gin.Context) {
	listRows[DestituteExemption](h, c, &DestituteExemption{}, filterPeriodAndCluster(c, true))
}

func (h *Handler) listTransfers(c *gin.Context) {
	listRows[FiscalTransfer](h, c, &FiscalTransfer{}, filterPeriodAndCluster(c, false))
}

func (h *Handler) createCluster(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createClusterReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := VillageCluster{
		PlantID:        in.PlantID,
		ClusterCode:    in.ClusterCode,
		VillageName:    in.VillageName,
		HouseholdCount: in.HouseholdCount,
		UnitPriceYuan:  in.UnitPriceYuan,
	}
	if err := CreateCluster(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createBill(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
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
		fail(c, invalid("无法识别当前账单制单人"))
		return
	}
	now := time.Now().UTC()
	row := ClusterWaterBill{
		PlantID:       in.PlantID,
		ClusterID:     in.ClusterID,
		PeriodMonth:   in.PeriodMonth,
		BillNo:        in.BillNo,
		VolumeM3:      in.VolumeM3,
		BilledAt:      &now,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBill(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyBill(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in verifyBillReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前核销复核人"))
		return
	}
	updated, err := VerifyBill(
		h.DB.WithContext(c.Request.Context()),
		id,
		ids,
		in.PaidYuan,
		in.BankReceiptNo,
		name,
		uid,
		time.Now().UTC(),
	)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) createExempt(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createExemptReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前减免申请人"))
		return
	}
	row := DestituteExemption{
		PlantID:         in.PlantID,
		ClusterID:       in.ClusterID,
		HouseholdCode:   in.HouseholdCode,
		PeriodMonth:     in.PeriodMonth,
		ExemptNo:        in.ExemptNo,
		HouseholdName:   in.HouseholdName,
		ExemptYuan:      in.ExemptYuan,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateExemption(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveExempt(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前减免审批人"))
		return
	}
	updated, err := ApproveExemption(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) createTransfer(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createTransferReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前转移支付申报人"))
		return
	}
	row := FiscalTransfer{
		PlantID:        in.PlantID,
		PeriodMonth:    in.PeriodMonth,
		TransferNo:     in.TransferNo,
		GrantYuan:      in.GrantYuan,
		VoucherNo:      in.VoucherNo,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateTransfer(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveTransfer(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前转移支付审批人"))
		return
	}
	updated, err := ApproveTransfer(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}
