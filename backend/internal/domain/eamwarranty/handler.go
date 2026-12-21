package eamwarranty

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

// Handler 提供水厂大型机电设备质保期锁赔、扣款与期满双签解付 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t84-eam-warranty 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/contracts", h.listContracts)
	g.POST("/contracts", h.createContract)
	g.GET("/defects", h.listDefects)
	g.POST("/defects", h.createDefect)
	g.PUT("/defects/:id/verify", h.verifyDefect)
	g.GET("/deductions", h.listDeductions)
	g.POST("/deductions", h.createDeduction)
	g.PUT("/deductions/:id/approve", h.approveDeduction)
	g.PUT("/deductions/:id/reject", h.rejectDeduction)
	g.GET("/releases", h.listReleases)
	g.POST("/releases", h.createRelease)
	g.PUT("/releases/:id/approve", h.approveRelease)
	g.PUT("/releases/:id/reject", h.rejectRelease)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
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
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, false, invalid("厂站编号无效")
		}
		if sc == nil || !httputil.ContainsPlant(ids, uint(n)) {
			return nil, false, denied("无权访问该厂站数据")
		}
		q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids).
			Where("plant_id = ?", uint(n))
		return q, false, nil
	}
	if sc == nil || len(ids) == 0 {
		return nil, true, nil
	}
	return httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids), false, nil
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	switch {
	case errors.As(err, &re):
		code, msg = re.code, re.message
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, msg = http.StatusNotFound, "记录不存在"
	case isDuplicateErr(err):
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

func (h *Handler) listContracts(c *gin.Context) {
	listRecords[WarrantyContract](h, c, &WarrantyContract{})
}
func (h *Handler) listDefects(c *gin.Context)    { listRecords[WarrantyDefect](h, c, &WarrantyDefect{}) }
func (h *Handler) listDeductions(c *gin.Context) { listRecords[BondDeduction](h, c, &BondDeduction{}) }
func (h *Handler) listReleases(c *gin.Context)   { listRecords[BondReleaseReq](h, c, &BondReleaseReq{}) }

type createContractInput struct {
	PlantID       uint       `json:"plantId"`
	ContractNo    string     `json:"contractNo"`
	EquipName     string     `json:"equipName"`
	VendorName    string     `json:"vendorName"`
	ContractYuan  float64    `json:"contractYuan"`
	RetentionYuan float64    `json:"retentionYuan"`
	StartAt       *time.Time `json:"startAt"`
	ExpireAt      *time.Time `json:"expireAt"`
}

func (h *Handler) createContract(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createContractInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前登记人身份"))
		return
	}
	row := WarrantyContract{
		ContractNo:    in.ContractNo,
		PlantID:       in.PlantID,
		EquipName:     in.EquipName,
		VendorName:    in.VendorName,
		ContractYuan:  in.ContractYuan,
		RetentionYuan: in.RetentionYuan,
		StartAt:       in.StartAt,
		ExpireAt:      in.ExpireAt,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateContract(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createDefectInput struct {
	PlantID    uint       `json:"plantId"`
	ContractID uint       `json:"contractId"`
	DefectNo   string     `json:"defectNo"`
	Severity   string     `json:"severity"`
	FaultDesc  string     `json:"faultDesc"`
	ReportedAt *time.Time `json:"reportedAt"`
}

func (h *Handler) createDefect(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createDefectInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前报修人身份"))
		return
	}
	now := time.Now().UTC()
	row := WarrantyDefect{
		DefectNo:       in.DefectNo,
		ContractID:     in.ContractID,
		PlantID:        in.PlantID,
		Severity:       in.Severity,
		FaultDesc:      in.FaultDesc,
		ReportedAt:     in.ReportedAt,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateDefect(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyDefect(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前验收人身份"))
		return
	}
	row, err := VerifyDefect(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createDeductionInput struct {
	PlantID    uint    `json:"plantId"`
	ContractID uint    `json:"contractId"`
	DefectID   uint    `json:"defectId"`
	DeductNo   string  `json:"deductNo"`
	AmountYuan float64 `json:"amountYuan"`
	Reason     string  `json:"reason"`
}

func (h *Handler) createDeduction(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createDeductionInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前扣款发起人身份"))
		return
	}
	row := BondDeduction{
		DeductNo:      in.DeductNo,
		ContractID:    in.ContractID,
		DefectID:      in.DefectID,
		PlantID:       in.PlantID,
		AmountYuan:    in.AmountYuan,
		Reason:        in.Reason,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateDeduction(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveDeduction(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前核定审批人身份"))
		return
	}
	row, err := ApproveDeduction(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectDeduction(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	row, err := RejectDeduction(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createReleaseInput struct {
	PlantID     uint   `json:"plantId"`
	ContractID  uint   `json:"contractId"`
	ReleaseNo   string `json:"releaseNo"`
	BankVoucher string `json:"bankVoucher"`
}

func (h *Handler) createRelease(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createReleaseInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解付申请人身份"))
		return
	}
	row := BondReleaseReq{
		ReleaseNo:     in.ReleaseNo,
		ContractID:    in.ContractID,
		PlantID:       in.PlantID,
		BankVoucher:   in.BankVoucher,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRelease(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRelease(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
	row, err := ApproveRelease(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectRelease(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	row, err := RejectRelease(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
