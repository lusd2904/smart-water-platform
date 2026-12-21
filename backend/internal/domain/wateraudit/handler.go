package wateraudit

import (
	"errors"
	"io"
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

// Handler 提供城市供水水平衡测试、漏损核算、漏点整改异人销号与节水型水厂评定双签接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T79-03 城市供水水平衡测试与节水评定领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/plans", h.listPlans)
	g.POST("/plans", h.createPlan)
	g.GET("/balances", h.listBalances)
	g.POST("/balances", h.createBalance)
	g.GET("/leaks", h.listLeaks)
	g.POST("/leaks", h.createLeak)
	g.PUT("/leaks/:id/close", h.closeLeak)
	g.GET("/certs", h.listCerts)
	g.POST("/certs", h.createCert)
	g.PUT("/certs/:id/approve", h.approveCert)
}

// 专用输入 DTO：忽略客户端伪造的 ID/Status/LeakPct/Passed/TestedAt/Reviewer/Approver 等服务端受控字段。
type createPlanReq struct {
	PlantID     uint    `json:"plantId"`
	PlanCode    string  `json:"planCode"`
	PlanName    string  `json:"planName"`
	PeriodMonth string  `json:"periodMonth"`
	MaxLeakPct  float64 `json:"maxLeakPct"`
}

type createBalanceReq struct {
	PlantID  uint    `json:"plantId"`
	PlanID   uint    `json:"planId"`
	RecordNo string  `json:"recordNo"`
	SupplyM3 float64 `json:"supplyM3"`
	BilledM3 float64 `json:"billedM3"`
}

type createLeakReq struct {
	PlantID  uint   `json:"plantId"`
	PlanID   uint   `json:"planId"`
	LeakNo   string `json:"leakNo"`
	LeakType string `json:"leakType"`
	Location string `json:"location"`
}

type closeLeakReq struct {
	ReviewNote string `json:"reviewNote"`
}

type createCertReq struct {
	PlantID uint   `json:"plantId"`
	PlanID  uint   `json:"planId"`
	CertNo  string `json:"certNo"`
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

func (h *Handler) allowedPlant(c *gin.Context, plantID uint) bool {
	ids, ok := h.plantIDs(c)
	return ok && plantID > 0 && len(ids) > 0 && httputil.ContainsPlant(ids, plantID)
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
		code, msg = http.StatusConflict, "单号或编码已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any, allowPlanFilter bool) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0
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
	if allowPlanFilter {
		if raw := strings.TrimSpace(c.Query("planId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("测试计划编号无效")
			}
			q = q.Where("plan_id = ?", uint(n))
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, allowPlanFilter bool) {
	q, err := h.scopedQuery(c, modelPtr, allowPlanFilter)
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

func (h *Handler) listPlans(c *gin.Context)    { listRows[BalancePlan](h, c, &BalancePlan{}, false) }
func (h *Handler) listBalances(c *gin.Context) { listRows[BalanceRecord](h, c, &BalanceRecord{}, true) }
func (h *Handler) listLeaks(c *gin.Context)    { listRows[LeakRectify](h, c, &LeakRectify{}, true) }
func (h *Handler) listCerts(c *gin.Context)    { listRows[SavingCert](h, c, &SavingCert{}, true) }

func (h *Handler) createPlan(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createPlanReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前计划制单人"))
		return
	}
	row := BalancePlan{
		PlantID:       in.PlantID,
		PlanCode:      in.PlanCode,
		PlanName:      in.PlanName,
		PeriodMonth:   in.PeriodMonth,
		MaxLeakPct:    in.MaxLeakPct,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreatePlan(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createBalance(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createBalanceReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前测试操作人"))
		return
	}
	now := time.Now()
	row := BalanceRecord{
		PlantID:        in.PlantID,
		PlanID:         in.PlanID,
		RecordNo:       in.RecordNo,
		SupplyM3:       in.SupplyM3,
		BilledM3:       in.BilledM3,
		TestedAt:       &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateBalance(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createLeak(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createLeakReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前漏点登记人"))
		return
	}
	row := LeakRectify{
		PlantID:       in.PlantID,
		PlanID:        in.PlanID,
		LeakNo:        in.LeakNo,
		LeakType:      in.LeakType,
		Location:      in.Location,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateLeak(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeLeak(c *gin.Context) {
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
	var in closeLeakReq
	if c.Request.Body != nil {
		if bindErr := c.ShouldBindJSON(&in); bindErr != nil && !errors.Is(bindErr, io.EOF) {
			fail(c, invalid("请求参数格式错误"))
			return
		}
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复核销号人"))
		return
	}
	if err = CloseLeak(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row LeakRectify
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&LeakRectify{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createCert(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createCertReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前评定申请人"))
		return
	}
	row := SavingCert{
		PlantID:         in.PlantID,
		PlanID:          in.PlanID,
		CertNo:          in.CertNo,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateCert(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveCert(c *gin.Context) {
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
		fail(c, invalid("无法识别当前评定审批人"))
		return
	}
	if err = ApproveCert(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row SavingCert
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SavingCert{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
