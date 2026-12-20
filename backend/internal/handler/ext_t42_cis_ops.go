package handler

// T42-01 供水 CIS 营业、96xxx 客服热线与报装接水业扩闭环：
// 1. 供水户表强绑定档案（户号、表号、口径、余/欠费状态）
// 2. 抄表流水、倒走/环比暴增 > 150% 硬拦截与人工复核后出账
// 3. 报装接水业扩 7 步严密状态机与验收单事务自动开户绑表
// 4. 96xxx 客服热线派发运维工单（防重）、满意度 <= 2 拒绝结案与二次督办闭环

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT42CisOps(a) })
}

var (
	t42CisSeq            uint32
	t42CisMonthRe        = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	t42CisCustomerTypes  = map[string]bool{"居民": true, "商业": true, "工业": true, "市政": true}
	t42CisAccountStatus  = map[string]bool{"normal": true, "arrears": true, "suspended": true}
	t42CisReadingStatus  = map[string]bool{"draft": true, "pending_verify": true, "verified": true, "billed": true}
	t42CisInstallStatus  = map[string]bool{"applied": true, "surveyed": true, "budgeted": true, "contracted": true, "constructed": true, "meter_installed": true, "accepted": true}
	t42CisInstallNext    = map[string]string{
		"applied":         "surveyed",
		"surveyed":        "budgeted",
		"budgeted":        "contracted",
		"contracted":      "constructed",
		"constructed":     "meter_installed",
		"meter_installed": "accepted",
	}
	t42CisTicketCategories = map[string]bool{"停水报修": true, "水压偏低": true, "水质异味": true, "抄表争议": true, "报装咨询": true}
	t42CisTicketUrgency    = map[string]bool{"紧急": true, "普通": true}
	t42CisTicketStatus     = map[string]bool{"open": true, "dispatched": true, "handled": true, "supervising": true, "closed": true}
	t42CisWaterPrices      = map[string]float64{"居民": 3.2, "商业": 4.8, "工业": 5.2, "市政": 3.8}
)

const t42CisSpikeLimitPct = 150.0

// ---------------------------------------------------------------- GORM 模型

// T42CisAccount 供水户表强绑定档案
type T42CisAccount struct {
	model.Base
	AccountCode  string     `gorm:"size:64;uniqueIndex" json:"accountCode"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	CustomerName string     `gorm:"size:128" json:"customerName"`
	CustomerType string     `gorm:"size:24;index" json:"customerType"` // 居民|商业|工业|市政
	Address      string     `gorm:"size:255" json:"address"`
	MeterCode    string     `gorm:"size:64;index" json:"meterCode"`
	MeterDnMm    int        `json:"meterDnMm"`
	InstallAppID uint       `gorm:"index" json:"installAppId"`
	PrevReading  float64    `json:"prevReading"`
	LastReading  float64    `json:"lastReading"`
	BalanceYuan  float64    `json:"balanceYuan"`
	ArrearsDays  int        `json:"arrearsDays"`
	Status       string     `gorm:"size:24;index" json:"status"` // normal|arrears|suspended
	BoundAt      *time.Time `json:"boundAt"`
	PlantName    string     `gorm:"-" json:"plantName,omitempty"`
}

func (T42CisAccount) TableName() string { return "t42_cis_accounts" }

// T42CisMeterReading 抄表流水与异常复核
type T42CisMeterReading struct {
	model.Base
	ReadCode         string     `gorm:"size:64;uniqueIndex" json:"readCode"`
	PlantID          uint       `gorm:"index" json:"plantId"`
	AccountID        uint       `gorm:"index" json:"accountId"`
	AccountCode      string     `gorm:"size:64;index" json:"accountCode"`
	CustomerName     string     `gorm:"size:128" json:"customerName"`
	PeriodMonth      string     `gorm:"size:16;index" json:"periodMonth"`
	LastIndex        float64    `json:"lastIndex"`
	CurrIndex        float64    `json:"currIndex"`
	UsageM3          float64    `json:"usageM3"`
	PrevMonthUsageM3 float64    `json:"prevMonthUsageM3"`
	SpikePct         float64    `json:"spikePct"`
	NeedVerify       bool       `json:"needVerify"`
	AbnormalReason   string     `gorm:"size:255" json:"abnormalReason"`
	VerifiedBy       string     `gorm:"size:64" json:"verifiedBy"`
	VerifiedAt       *time.Time `json:"verifiedAt"`
	VerifyNote       string     `gorm:"size:255" json:"verifyNote"`
	WaterFeeYuan     float64    `json:"waterFeeYuan"`
	Status           string     `gorm:"size:24;index" json:"status"` // draft|pending_verify|verified|billed
	Reader           string     `gorm:"size:64" json:"reader"`
	RecordedAt       *time.Time `json:"recordedAt"`
	PlantName        string     `gorm:"-" json:"plantName,omitempty"`
}

func (T42CisMeterReading) TableName() string { return "t42_cis_meter_readings" }

// T42CisInstallApp 报装接水业扩工程全周期
type T42CisInstallApp struct {
	model.Base
	AppCode         string     `gorm:"size:64;uniqueIndex" json:"appCode"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	ApplicantName   string     `gorm:"size:128" json:"applicantName"`
	CustomerType    string     `gorm:"size:24" json:"customerType"`
	Phone           string     `gorm:"size:32" json:"phone"`
	ProjectAddr     string     `gorm:"size:255" json:"projectAddr"`
	PipeDnMm        int        `json:"pipeDnMm"`
	ExpectedFlowTpd float64    `json:"expectedFlowTpd"`
	SurveyNote      string     `gorm:"size:500" json:"surveyNote"`
	BudgetYuan      float64    `json:"budgetYuan"`
	ContractNo      string     `gorm:"size:64" json:"contractNo"`
	ConstructTeam   string     `gorm:"size:128" json:"constructTeam"`
	MeterCode       string     `gorm:"size:64" json:"meterCode"`
	AccountID       uint       `gorm:"index" json:"accountId"`
	AccountCode     string     `gorm:"size:64" json:"accountCode"`
	Status          string     `gorm:"size:24;index" json:"status"` // applied|surveyed|budgeted|contracted|constructed|meter_installed|accepted
	Handler         string     `gorm:"size:64" json:"handler"`
	AppliedAt       *time.Time `json:"appliedAt"`
	AcceptedAt      *time.Time `json:"acceptedAt"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
}

func (T42CisInstallApp) TableName() string { return "t42_cis_install_apps" }

// T42HotlineTicket 96xxx 客服热线与满意度闭环
type T42HotlineTicket struct {
	model.Base
	TicketCode    string     `gorm:"size:64;uniqueIndex" json:"ticketCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	HotlineNo     string     `gorm:"size:16" json:"hotlineNo"` // 默认 96011
	CallerName    string     `gorm:"size:64" json:"callerName"`
	CallerPhone   string     `gorm:"size:32" json:"callerPhone"`
	Category      string     `gorm:"size:32;index" json:"category"` // 停水报修|水压偏低|水质异味|抄表争议|报装咨询
	Address       string     `gorm:"size:255" json:"address"`
	Content       string     `gorm:"size:1000" json:"content"`
	Urgency       string     `gorm:"size:16" json:"urgency"` // 紧急|普通
	WorkOrderID   uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode string     `gorm:"size:32" json:"workOrderCode"`
	SatisfyScore  int        `json:"satisfyScore"` // 1~5
	VisitNote     string     `gorm:"size:500" json:"visitNote"`
	Status        string     `gorm:"size:24;index" json:"status"` // open|dispatched|handled|supervising|closed
	Creator       string     `gorm:"size:64" json:"creator"`
	ClosedAt      *time.Time `json:"closedAt"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

func (T42HotlineTicket) TableName() string { return "t42_hotline_tickets" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT42CisOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		_ = h.DB.AutoMigrate(
			&T42CisAccount{},
			&T42CisMeterReading{},
			&T42CisInstallApp{},
			&T42HotlineTicket{},
		)
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/t42-cis", bizMenuGuard("public"))
	needWrite := bizNeedAny("public.appeal.handle", "public.appeal.visit")

	// 1. 供水户表强绑定档案
	bizR(g, "GET", "/accounts", "供水户表档案列表", h.t42CisAccountList)
	bizR(g, "POST", "/accounts", "新建供水户表档案", needWrite, h.t42CisAccountCreate)
	bizR(g, "PUT", "/accounts/:id", "更新供水户表档案", needWrite, h.t42CisAccountUpdate)

	// 2. 抄表流水与异常复核出账
	bizR(g, "GET", "/readings", "抄表流水列表", h.t42CisReadingList)
	bizR(g, "POST", "/readings", "新增抄表流水", needWrite, h.t42CisReadingCreate)
	bizR(g, "PUT", "/readings/:id", "重算更新抄表流水", needWrite, h.t42CisReadingUpdate)
	bizR(g, "POST", "/readings/:id/verify", "异常抄表人工复核", needWrite, h.t42CisReadingVerify)
	bizR(g, "POST", "/readings/:id/bill", "抄表水费出账", needWrite, h.t42CisReadingBill)

	// 3. 报装接水业扩 7 步流程
	bizR(g, "GET", "/install-apps", "报装接水业扩列表", h.t42CisInstallList)
	bizR(g, "POST", "/install-apps", "登记报装接水申请", needWrite, h.t42CisInstallCreate)
	bizR(g, "PUT", "/install-apps/:id", "更新报装接水信息", needWrite, h.t42CisInstallUpdate)
	bizR(g, "POST", "/install-apps/:id/advance", "推进报装接水阶段", needWrite, h.t42CisInstallAdvance)

	// 4. 96xxx 客服热线与满意度闭环
	bizR(g, "GET", "/tickets", "96xxx热线工单列表", h.t42CisTicketList)
	bizR(g, "POST", "/tickets", "登记96xxx热线工单", needWrite, h.t42CisTicketCreate)
	bizR(g, "PUT", "/tickets/:id", "更新96xxx热线工单", needWrite, h.t42CisTicketUpdate)
	bizR(g, "POST", "/tickets/:id/to-wo", "热线工单派发运维", needWrite, h.t42CisTicketToWO)
	bizR(g, "POST", "/tickets/:id/handle", "热线工单处置反馈", needWrite, h.t42CisTicketHandle)
	bizR(g, "POST", "/tickets/:id/supervise", "热线低分转二次督办", needWrite, h.t42CisTicketSupervise)
	bizR(g, "POST", "/tickets/:id/close", "热线工单回访结案", needWrite, h.t42CisTicketClose)
	bizR(g, "GET", "/hotline-stats", "96xxx热线诉求与满意度统计", h.t42CisHotlineStats)
}

// ---------------------------------------------------------------- 通用工具（全部以 t42Cis 开头）

func t42CisRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t42CisFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t42CisCode(prefix string) string {
	n := atomic.AddUint32(&t42CisSeq, 1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, bizNow().Format("060102150405"), n)
}

func t42CisTrunc(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t42CisActor(b *bizCtx) string {
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "系统"
}

func t42CisID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "参数 ID 无效")
		return 0, false
	}
	return uint(v), true
}

func t42CisScopedPlants(c *gin.Context, sc *mw.Scope) ([]uint, bool) {
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		pid, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || pid == 0 || !bizHasPlant(sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
			return nil, false
		}
		return []uint{uint(pid)}, true
	}
	if len(sc.PlantIDs) == 0 {
		return nil, true
	}
	return sc.PlantIDs, true
}

func t42CisResolvePlant(c *gin.Context, sc *mw.Scope, reqPlantID uint) (uint, bool) {
	if reqPlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return 0, false
		}
		return pid, true
	}
	if !bizHasPlant(sc, reqPlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站数据")
		return 0, false
	}
	return reqPlantID, true
}

func t42CisPlantOrgPath(tx *gorm.DB, pid uint) string {
	var o model.Org
	tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).Limit(1).Find(&o)
	return o.Path
}

func t42CisWaterPrice(custType string) float64 {
	if p, ok := t42CisWaterPrices[custType]; ok {
		return p
	}
	return 3.5
}

func t42CisEvalReading(rec *T42CisMeterReading, custType string) {
	rec.LastIndex = t42CisRound(rec.LastIndex, 2)
	rec.CurrIndex = t42CisRound(rec.CurrIndex, 2)
	rec.PrevMonthUsageM3 = t42CisRound(rec.PrevMonthUsageM3, 2)
	rec.UsageM3 = t42CisRound(rec.CurrIndex-rec.LastIndex, 2)

	if rec.PrevMonthUsageM3 > 0 {
		rec.SpikePct = t42CisRound((rec.UsageM3-rec.PrevMonthUsageM3)/rec.PrevMonthUsageM3*100, 2)
	} else {
		rec.SpikePct = 0
	}

	var reasons []string
	if rec.CurrIndex < rec.LastIndex {
		reasons = append(reasons, fmt.Sprintf("水表倒走/负水量（本期 %.2f < 上期 %.2f）", rec.CurrIndex, rec.LastIndex))
	}
	if rec.PrevMonthUsageM3 > 0 && rec.SpikePct > t42CisSpikeLimitPct {
		reasons = append(reasons, fmt.Sprintf("水量环比暴增 %.2f%%（> %.0f%% 阈值）", rec.SpikePct, t42CisSpikeLimitPct))
	}

	if len(reasons) > 0 {
		rec.NeedVerify = true
		rec.AbnormalReason = t42CisTrunc(strings.Join(reasons, "；"), 255)
		rec.Status = "pending_verify"
		rec.VerifiedBy = ""
		rec.VerifiedAt = nil
		rec.VerifyNote = ""
	} else {
		rec.NeedVerify = false
		rec.AbnormalReason = ""
		if rec.Status == "" || rec.Status == "pending_verify" || rec.Status == "verified" {
			rec.Status = "draft"
		}
	}

	if rec.UsageM3 > 0 {
		rec.WaterFeeYuan = t42CisRound(rec.UsageM3*t42CisWaterPrice(custType), 2)
	} else {
		rec.WaterFeeYuan = 0
	}
}

// ---------------------------------------------------------------- 1. 供水户表强绑定档案

func (h *H) t42CisAccountList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t42CisScopedPlants(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T42CisAccount{}, "total": 0, "summary": gin.H{}})
		return
	}
	base := h.DB.Model(&T42CisAccount{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(account_code LIKE ? OR customer_name LIKE ? OR meter_code LIKE ? OR address LIKE ?)", lk, lk, lk, lk)
	}
	if ct := strings.TrimSpace(c.Query("customerType")); ct != "" {
		if !t42CisCustomerTypes[ct] {
			resp.Fail(c, http.StatusBadRequest, "用水性质参数无效")
			return
		}
		base = base.Where("customer_type = ?", ct)
	}

	var allRows []T42CisAccount
	base.Session(&gorm.Session{}).Select("status, balance_yuan").Find(&allRows)
	var normalCnt, arrearsCnt, suspendedCnt int64
	var totalBal float64
	for _, r := range allRows {
		totalBal += r.BalanceYuan
		switch r.Status {
		case "normal":
			normalCnt++
		case "arrears":
			arrearsCnt++
		case "suspended":
			suspendedCnt++
		}
	}

	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t42CisAccountStatus[st] {
			resp.Fail(c, http.StatusBadRequest, "账户状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T42CisAccount
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"summary": gin.H{
			"totalCount":       len(allRows),
			"normalCount":      normalCnt,
			"arrearsCount":     arrearsCnt,
			"suspendedCount":   suspendedCnt,
			"totalBalanceYuan": t42CisRound(totalBal, 2),
		},
	})
}

func (h *H) t42CisAccountCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		AccountCode  string  `json:"accountCode"`
		CustomerName string  `json:"customerName"`
		CustomerType string  `json:"customerType"`
		Address      string  `json:"address"`
		MeterCode    string  `json:"meterCode"`
		MeterDnMm    int     `json:"meterDnMm"`
		PrevReading  float64 `json:"prevReading"`
		LastReading  float64 `json:"lastReading"`
		BalanceYuan  float64 `json:"balanceYuan"`
		ArrearsDays  int     `json:"arrearsDays"`
		Status       string  `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	pid, ok := t42CisResolvePlant(c, b.sc, in.PlantID)
	if !ok {
		return
	}
	in.CustomerName = t42CisTrunc(in.CustomerName, 128)
	in.Address = t42CisTrunc(in.Address, 255)
	in.MeterCode = t42CisTrunc(in.MeterCode, 64)
	if in.CustomerName == "" || in.Address == "" || in.MeterCode == "" {
		resp.Fail(c, http.StatusBadRequest, "户名、装表地址与绑定水表号必填")
		return
	}
	if in.MeterDnMm <= 0 {
		in.MeterDnMm = 20
	}
	if in.CustomerType == "" {
		in.CustomerType = "居民"
	}
	if !t42CisCustomerTypes[in.CustomerType] {
		resp.Fail(c, http.StatusBadRequest, "用水性质须为 居民|商业|工业|市政")
		return
	}
	if in.Status == "" {
		if in.BalanceYuan < 0 || in.ArrearsDays > 0 {
			in.Status = "arrears"
		} else {
			in.Status = "normal"
		}
	}
	if !t42CisAccountStatus[in.Status] {
		resp.Fail(c, http.StatusBadRequest, "账户状态须为 normal|arrears|suspended")
		return
	}
	if !t42CisFinite(in.PrevReading) || !t42CisFinite(in.LastReading) || !t42CisFinite(in.BalanceYuan) || in.PrevReading < 0 || in.LastReading < 0 {
		resp.Fail(c, http.StatusBadRequest, "水表读数与账户余额数值无效")
		return
	}
	code := t42CisTrunc(in.AccountCode, 64)
	if code == "" {
		code = t42CisCode("KH")
	}
	var dup int64
	h.DB.Model(&T42CisAccount{}).Where("account_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "户号已存在，请勿重复开户")
		return
	}
	now := bizNow()
	rec := T42CisAccount{
		AccountCode:  code,
		PlantID:      pid,
		CustomerName: in.CustomerName,
		CustomerType: in.CustomerType,
		Address:      in.Address,
		MeterCode:    in.MeterCode,
		MeterDnMm:    in.MeterDnMm,
		PrevReading:  t42CisRound(in.PrevReading, 2),
		LastReading:  t42CisRound(in.LastReading, 2),
		BalanceYuan:  t42CisRound(in.BalanceYuan, 2),
		ArrearsDays:  in.ArrearsDays,
		Status:       in.Status,
		BoundAt:      &now,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建供水户表档案失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisAccountUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42CisAccount
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "户表档案不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站户表")
		return
	}
	var in struct {
		CustomerName string   `json:"customerName"`
		CustomerType string   `json:"customerType"`
		Address      string   `json:"address"`
		MeterCode    string   `json:"meterCode"`
		MeterDnMm    int      `json:"meterDnMm"`
		BalanceYuan  *float64 `json:"balanceYuan"`
		ArrearsDays  *int     `json:"arrearsDays"`
		Status       string   `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.CustomerName) != "" {
		rec.CustomerName = t42CisTrunc(in.CustomerName, 128)
	}
	if strings.TrimSpace(in.CustomerType) != "" {
		if !t42CisCustomerTypes[in.CustomerType] {
			resp.Fail(c, http.StatusBadRequest, "用水性质参数无效")
			return
		}
		rec.CustomerType = in.CustomerType
	}
	if strings.TrimSpace(in.Address) != "" {
		rec.Address = t42CisTrunc(in.Address, 255)
	}
	if strings.TrimSpace(in.MeterCode) != "" {
		rec.MeterCode = t42CisTrunc(in.MeterCode, 64)
		if rec.BoundAt == nil {
			now := bizNow()
			rec.BoundAt = &now
		}
	}
	if in.MeterDnMm > 0 {
		rec.MeterDnMm = in.MeterDnMm
	}
	if in.BalanceYuan != nil {
		if !t42CisFinite(*in.BalanceYuan) {
			resp.Fail(c, http.StatusBadRequest, "余额数值无效")
			return
		}
		rec.BalanceYuan = t42CisRound(*in.BalanceYuan, 2)
	}
	if in.ArrearsDays != nil && *in.ArrearsDays >= 0 {
		rec.ArrearsDays = *in.ArrearsDays
	}
	if strings.TrimSpace(in.Status) != "" {
		if !t42CisAccountStatus[in.Status] {
			resp.Fail(c, http.StatusBadRequest, "账户状态参数无效")
			return
		}
		rec.Status = in.Status
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新户表档案失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 2. 抄表流水与异常复核硬拦截

func (h *H) t42CisReadingList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t42CisScopedPlants(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T42CisMeterReading{}, "total": 0, "summary": gin.H{}})
		return
	}
	base := h.DB.Model(&T42CisMeterReading{}).Where("plant_id IN ?", pids)
	if m := strings.TrimSpace(c.Query("periodMonth")); m != "" {
		base = base.Where("period_month = ?", m)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(read_code LIKE ? OR account_code LIKE ? OR customer_name LIKE ?)", lk, lk, lk)
	}

	var allRows []T42CisMeterReading
	base.Session(&gorm.Session{}).Select("status, need_verify, water_fee_yuan, usage_m3").Find(&allRows)
	var draftCnt, pendingCnt, verifiedCnt, billedCnt int64
	var billedFee, totalUsage float64
	for _, r := range allRows {
		if r.UsageM3 > 0 {
			totalUsage += r.UsageM3
		}
		switch r.Status {
		case "draft":
			draftCnt++
		case "pending_verify":
			pendingCnt++
		case "verified":
			verifiedCnt++
		case "billed":
			billedCnt++
			billedFee += r.WaterFeeYuan
		}
	}

	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t42CisReadingStatus[st] {
			resp.Fail(c, http.StatusBadRequest, "抄表状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	if c.Query("needVerify") == "1" {
		q = q.Where("need_verify = ?", true)
	}

	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T42CisMeterReading
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"summary": gin.H{
			"totalCount":         len(allRows),
			"draftCount":         draftCnt,
			"pendingVerifyCount": pendingCnt,
			"verifiedCount":      verifiedCnt,
			"billedCount":        billedCnt,
			"billedFeeYuan":      t42CisRound(billedFee, 2),
			"totalUsageM3":       t42CisRound(totalUsage, 2),
		},
	})
}

func (h *H) t42CisReadingCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		AccountID        uint     `json:"accountId"`
		ReadCode         string   `json:"readCode"`
		PeriodMonth      string   `json:"periodMonth"`
		LastIndex        *float64 `json:"lastIndex"`
		CurrIndex        *float64 `json:"currIndex"`
		PrevMonthUsageM3 *float64 `json:"prevMonthUsageM3"`
		Reader           string   `json:"reader"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.AccountID == 0 || in.CurrIndex == nil {
		resp.Fail(c, http.StatusBadRequest, "户表档案与本期表码读数必填")
		return
	}
	var acct T42CisAccount
	if h.DB.Limit(1).Find(&acct, in.AccountID); acct.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "关联供水户表档案不存在")
		return
	}
	if !bizHasPlant(b.sc, acct.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站户表录入抄表")
		return
	}
	period := strings.TrimSpace(in.PeriodMonth)
	if period == "" {
		period = bizNow().Format("2006-01")
	}
	if !t42CisMonthRe.MatchString(period) {
		resp.Fail(c, http.StatusBadRequest, "抄表月份格式应为 YYYY-MM")
		return
	}
	lastIdx := acct.LastReading
	if in.LastIndex != nil {
		lastIdx = *in.LastIndex
	}
	if !t42CisFinite(lastIdx) || lastIdx < 0 || !t42CisFinite(*in.CurrIndex) || *in.CurrIndex < 0 {
		resp.Fail(c, http.StatusBadRequest, "水表读数须为非负有效数值")
		return
	}
	prevUsage := 0.0
	if in.PrevMonthUsageM3 != nil {
		if !t42CisFinite(*in.PrevMonthUsageM3) || *in.PrevMonthUsageM3 < 0 {
			resp.Fail(c, http.StatusBadRequest, "上月对比水量不能为负")
			return
		}
		prevUsage = *in.PrevMonthUsageM3
	} else {
		var prevRec T42CisMeterReading
		if h.DB.Where("account_id = ? AND usage_m3 > 0", acct.ID).Order("id desc").Limit(1).Find(&prevRec); prevRec.ID > 0 {
			prevUsage = prevRec.UsageM3
		}
	}

	code := t42CisTrunc(in.ReadCode, 64)
	if code == "" {
		code = t42CisCode("CB")
	}
	reader := t42CisTrunc(in.Reader, 64)
	if reader == "" {
		reader = t42CisActor(b)
	}
	now := bizNow()
	rec := T42CisMeterReading{
		ReadCode:         code,
		PlantID:          acct.PlantID,
		AccountID:        acct.ID,
		AccountCode:      acct.AccountCode,
		CustomerName:     acct.CustomerName,
		PeriodMonth:      period,
		LastIndex:        lastIdx,
		CurrIndex:        *in.CurrIndex,
		PrevMonthUsageM3: prevUsage,
		Reader:           reader,
		RecordedAt:       &now,
	}
	t42CisEvalReading(&rec, acct.CustomerType)
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存抄表流水失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisReadingUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42CisMeterReading
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "抄表流水不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站抄表流水")
		return
	}
	if rec.Status == "billed" {
		resp.Fail(c, http.StatusBadRequest, "已出账流水不可再修改")
		return
	}
	var in struct {
		LastIndex        *float64 `json:"lastIndex"`
		CurrIndex        *float64 `json:"currIndex"`
		PrevMonthUsageM3 *float64 `json:"prevMonthUsageM3"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.LastIndex != nil {
		if !t42CisFinite(*in.LastIndex) || *in.LastIndex < 0 {
			resp.Fail(c, http.StatusBadRequest, "上期表码读数无效")
			return
		}
		rec.LastIndex = *in.LastIndex
	}
	if in.CurrIndex != nil {
		if !t42CisFinite(*in.CurrIndex) || *in.CurrIndex < 0 {
			resp.Fail(c, http.StatusBadRequest, "本期表码读数无效")
			return
		}
		rec.CurrIndex = *in.CurrIndex
	}
	if in.PrevMonthUsageM3 != nil {
		if !t42CisFinite(*in.PrevMonthUsageM3) || *in.PrevMonthUsageM3 < 0 {
			resp.Fail(c, http.StatusBadRequest, "上月水量无效")
			return
		}
		rec.PrevMonthUsageM3 = *in.PrevMonthUsageM3
	}

	var acct T42CisAccount
	h.DB.Limit(1).Find(&acct, rec.AccountID)
	t42CisEvalReading(&rec, acct.CustomerType)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "重算抄表流水失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisReadingVerify(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42CisMeterReading
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "抄表流水不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权复核该厂站抄表流水")
		return
	}
	if rec.Status == "billed" {
		resp.Fail(c, http.StatusBadRequest, "该抄表流水已出账，无需重复复核")
		return
	}
	var in struct {
		VerifyNote string `json:"verifyNote"`
		Note       string `json:"note"`
		Opinion    string `json:"opinion"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	note := strings.TrimSpace(in.VerifyNote)
	if note == "" {
		note = strings.TrimSpace(in.Note)
	}
	if note == "" {
		note = strings.TrimSpace(in.Opinion)
	}
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写人工复核意见后方可通过复核")
		return
	}

	now := bizNow()
	rec.NeedVerify = false
	rec.VerifiedBy = t42CisActor(b)
	rec.VerifiedAt = &now
	rec.VerifyNote = t42CisTrunc(note, 255)
	rec.Status = "verified"

	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存复核结果失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisReadingBill(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var check T42CisMeterReading
	if h.DB.Limit(1).Find(&check, id); check.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "抄表流水不存在")
		return
	}
	if !bizHasPlant(b.sc, check.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站抄表流水")
		return
	}

	var rec T42CisMeterReading
	var acct T42CisAccount
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&rec, id).Error; err != nil {
			return err
		}
		if rec.Status == "billed" {
			return errors.New("该抄表流水已出账，请勿重复出账")
		}
		if rec.NeedVerify || rec.Status == "pending_verify" {
			return fmt.Errorf("异常抄表拦截（%s）：未经过人工复核，禁止直接出账", rec.AbnormalReason)
		}
		if err := tx.First(&acct, rec.AccountID).Error; err != nil {
			return errors.New("关联供水户表档案不存在")
		}
		if rec.UsageM3 > 0 {
			rec.WaterFeeYuan = t42CisRound(rec.UsageM3*t42CisWaterPrice(acct.CustomerType), 2)
		} else {
			rec.WaterFeeYuan = 0
		}
		rec.Status = "billed"
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		acct.PrevReading = rec.LastIndex
		acct.LastReading = rec.CurrIndex
		acct.BalanceYuan = t42CisRound(acct.BalanceYuan-rec.WaterFeeYuan, 2)
		if acct.BalanceYuan < 0 && acct.Status == "normal" {
			acct.Status = "arrears"
		}
		return tx.Save(&acct).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"reading": rec, "account": acct})
}

// ---------------------------------------------------------------- 3. 报装接水业扩 7 步严密状态机与自动开户

func (h *H) t42CisInstallList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t42CisScopedPlants(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T42CisInstallApp{}, "total": 0, "counts": gin.H{}})
		return
	}
	base := h.DB.Model(&T42CisInstallApp{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(app_code LIKE ? OR applicant_name LIKE ? OR project_addr LIKE ? OR account_code LIKE ?)", lk, lk, lk, lk)
	}
	type kv struct {
		K string
		N int64
	}
	var kvs []kv
	base.Session(&gorm.Session{}).Select("status as k, count(*) as n").Group("status").Scan(&kvs)
	counts := map[string]int64{
		"applied": 0, "surveyed": 0, "budgeted": 0, "contracted": 0,
		"constructed": 0, "meter_installed": 0, "accepted": 0,
	}
	var totalAll int64
	for _, x := range kvs {
		counts[x.K] = x.N
		totalAll += x.N
	}
	counts["total"] = totalAll

	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t42CisInstallStatus[st] {
			resp.Fail(c, http.StatusBadRequest, "报装状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T42CisInstallApp
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": total, "counts": counts})
}

func (h *H) t42CisInstallCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID         uint    `json:"plantId"`
		AppCode         string  `json:"appCode"`
		ApplicantName   string  `json:"applicantName"`
		CustomerType    string  `json:"customerType"`
		Phone           string  `json:"phone"`
		ProjectAddr     string  `json:"projectAddr"`
		PipeDnMm        int     `json:"pipeDnMm"`
		ExpectedFlowTpd float64 `json:"expectedFlowTpd"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	pid, ok := t42CisResolvePlant(c, b.sc, in.PlantID)
	if !ok {
		return
	}
	in.ApplicantName = t42CisTrunc(in.ApplicantName, 128)
	in.Phone = t42CisTrunc(in.Phone, 32)
	in.ProjectAddr = t42CisTrunc(in.ProjectAddr, 255)
	if in.ApplicantName == "" || in.Phone == "" || in.ProjectAddr == "" || in.PipeDnMm <= 0 {
		resp.Fail(c, http.StatusBadRequest, "申报人、联系电话、接水地址及申请管径 DN 必填")
		return
	}
	if !t42CisFinite(in.ExpectedFlowTpd) || in.ExpectedFlowTpd < 0 {
		resp.Fail(c, http.StatusBadRequest, "预计日用水量不能为负")
		return
	}
	if in.CustomerType == "" {
		in.CustomerType = "居民"
	}
	if !t42CisCustomerTypes[in.CustomerType] {
		resp.Fail(c, http.StatusBadRequest, "用水性质须为 居民|商业|工业|市政")
		return
	}
	code := t42CisTrunc(in.AppCode, 64)
	if code == "" {
		code = t42CisCode("BZ")
	}
	now := bizNow()
	rec := T42CisInstallApp{
		AppCode:         code,
		PlantID:         pid,
		ApplicantName:   in.ApplicantName,
		CustomerType:    in.CustomerType,
		Phone:           in.Phone,
		ProjectAddr:     in.ProjectAddr,
		PipeDnMm:        in.PipeDnMm,
		ExpectedFlowTpd: t42CisRound(in.ExpectedFlowTpd, 2),
		Status:          "applied",
		Handler:         t42CisActor(b),
		AppliedAt:       &now,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交报装申请失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisInstallUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42CisInstallApp
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "报装申请不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站报装申请")
		return
	}
	if rec.Status == "accepted" {
		resp.Fail(c, http.StatusBadRequest, "报装申请已竣工验收开户，不可修改")
		return
	}
	var in struct {
		ApplicantName   string   `json:"applicantName"`
		CustomerType    string   `json:"customerType"`
		Phone           string   `json:"phone"`
		ProjectAddr     string   `json:"projectAddr"`
		PipeDnMm        int      `json:"pipeDnMm"`
		ExpectedFlowTpd *float64 `json:"expectedFlowTpd"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.ApplicantName) != "" {
		rec.ApplicantName = t42CisTrunc(in.ApplicantName, 128)
	}
	if strings.TrimSpace(in.CustomerType) != "" {
		if !t42CisCustomerTypes[in.CustomerType] {
			resp.Fail(c, http.StatusBadRequest, "用水性质参数无效")
			return
		}
		rec.CustomerType = in.CustomerType
	}
	if strings.TrimSpace(in.Phone) != "" {
		rec.Phone = t42CisTrunc(in.Phone, 32)
	}
	if strings.TrimSpace(in.ProjectAddr) != "" {
		rec.ProjectAddr = t42CisTrunc(in.ProjectAddr, 255)
	}
	if in.PipeDnMm > 0 {
		rec.PipeDnMm = in.PipeDnMm
	}
	if in.ExpectedFlowTpd != nil && t42CisFinite(*in.ExpectedFlowTpd) && *in.ExpectedFlowTpd >= 0 {
		rec.ExpectedFlowTpd = t42CisRound(*in.ExpectedFlowTpd, 2)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新报装信息失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

// t42CisInstallAdvance 严格按 7 步顺序推进；跳步/逆行返 400；accepted 在单事务内自动开户绑表
func (h *H) t42CisInstallAdvance(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var check T42CisInstallApp
	if h.DB.Limit(1).Find(&check, id); check.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "报装申请不存在")
		return
	}
	if !bizHasPlant(b.sc, check.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权推进该厂站报装流程")
		return
	}
	var in struct {
		TargetStatus  string   `json:"targetStatus"`
		Status        string   `json:"status"`
		SurveyNote    string   `json:"surveyNote"`
		BudgetYuan    *float64 `json:"budgetYuan"`
		ContractNo    string   `json:"contractNo"`
		ConstructTeam string   `json:"constructTeam"`
		MeterCode     string   `json:"meterCode"`
		MeterDnMm     int      `json:"meterDnMm"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	want := strings.TrimSpace(in.TargetStatus)
	if want == "" {
		want = strings.TrimSpace(in.Status)
	}

	var rec T42CisInstallApp
	var boundAcct *T42CisAccount
	actor := t42CisActor(b)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&rec, id).Error; err != nil {
			return err
		}
		if rec.Status == "accepted" {
			return errors.New("该报装申请已竣工验收并完成开户绑表")
		}
		expectedNext, exists := t42CisInstallNext[rec.Status]
		if !exists {
			return fmt.Errorf("当前状态 %s 无法继续推进", rec.Status)
		}
		if want == "" {
			want = expectedNext
		}
		if !t42CisInstallStatus[want] {
			return fmt.Errorf("目标状态 %s 无效", want)
		}
		if want != expectedNext {
			return fmt.Errorf("业扩状态机禁止跳步或逆行：当前 [%s] 仅允许推进至 [%s]，拒绝跳转 [%s]", rec.Status, expectedNext, want)
		}

		switch want {
		case "surveyed":
			note := t42CisTrunc(in.SurveyNote, 500)
			if note != "" {
				rec.SurveyNote = note
			}
			if rec.SurveyNote == "" {
				return errors.New("推进至现场勘察阶段必须填写勘察意见")
			}
		case "budgeted":
			if in.BudgetYuan != nil {
				if !t42CisFinite(*in.BudgetYuan) || *in.BudgetYuan <= 0 {
					return errors.New("工程预算金额必须大于 0")
				}
				rec.BudgetYuan = t42CisRound(*in.BudgetYuan, 2)
			}
			if rec.BudgetYuan <= 0 {
				return errors.New("推进至工程预算阶段必须填写有效预算金额")
			}
		case "contracted":
			cn := t42CisTrunc(in.ContractNo, 64)
			if cn != "" {
				rec.ContractNo = cn
			}
			if rec.ContractNo == "" {
				return errors.New("推进至合同签订阶段必须填写合同编号")
			}
		case "constructed":
			team := t42CisTrunc(in.ConstructTeam, 128)
			if team != "" {
				rec.ConstructTeam = team
			}
			if rec.ConstructTeam == "" {
				return errors.New("推进至接水施工阶段必须指定施工班组")
			}
		case "meter_installed":
			mc := t42CisTrunc(in.MeterCode, 64)
			if mc != "" {
				rec.MeterCode = mc
			}
			if rec.MeterCode == "" {
				return errors.New("推进至装表通水阶段必须填写安装水表号")
			}
			if in.MeterDnMm > 0 {
				rec.PipeDnMm = in.MeterDnMm
			}
		case "accepted":
			if mc := t42CisTrunc(in.MeterCode, 64); mc != "" {
				rec.MeterCode = mc
			}
			if rec.MeterCode == "" {
				return errors.New("竣工验收前必须完成水表号绑定")
			}
			now := bizNow()
			rec.AcceptedAt = &now

			var existing T42CisAccount
			if rec.AccountID > 0 {
				tx.Limit(1).Find(&existing, rec.AccountID)
			}
			if existing.ID == 0 {
				tx.Where("install_app_id = ?", rec.ID).Limit(1).Find(&existing)
			}
			if existing.ID == 0 {
				custType := rec.CustomerType
				if !t42CisCustomerTypes[custType] {
					custType = "居民"
				}
				dn := rec.PipeDnMm
				if dn <= 0 {
					dn = 20
				}
				acctCode := fmt.Sprintf("KH%s%04d", now.Format("0601"), rec.ID)
				var codeCnt int64
				tx.Model(&T42CisAccount{}).Where("account_code = ?", acctCode).Count(&codeCnt)
				if codeCnt > 0 {
					acctCode = t42CisCode("KH")
				}
				existing = T42CisAccount{
					AccountCode:  acctCode,
					PlantID:      rec.PlantID,
					CustomerName: rec.ApplicantName,
					CustomerType: custType,
					Address:      rec.ProjectAddr,
					MeterCode:    rec.MeterCode,
					MeterDnMm:    dn,
					InstallAppID: rec.ID,
					PrevReading:  0,
					LastReading:  0,
					BalanceYuan:  0,
					ArrearsDays:  0,
					Status:       "normal",
					BoundAt:      &now,
				}
				if err := tx.Create(&existing).Error; err != nil {
					return err
				}
			}
			rec.AccountID = existing.ID
			rec.AccountCode = existing.AccountCode
			boundAcct = &existing
		}

		rec.Status = want
		rec.Handler = actor
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	names := h.plantNames(b.sc.PlantIDs)
	rec.PlantName = names[rec.PlantID]
	out := gin.H{"app": rec}
	if boundAcct != nil {
		boundAcct.PlantName = names[boundAcct.PlantID]
		out["account"] = boundAcct
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 4. 96xxx 客服热线与满意度闭环

func (h *H) t42CisTicketList(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t42CisScopedPlants(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{"list": []T42HotlineTicket{}, "total": 0, "summary": gin.H{}})
		return
	}
	base := h.DB.Model(&T42HotlineTicket{}).Where("plant_id IN ?", pids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		base = base.Where("(ticket_code LIKE ? OR caller_name LIKE ? OR caller_phone LIKE ? OR address LIKE ? OR content LIKE ? OR work_order_code LIKE ?)", lk, lk, lk, lk, lk, lk)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		if !t42CisTicketCategories[cat] {
			resp.Fail(c, http.StatusBadRequest, "诉求类别参数无效")
			return
		}
		base = base.Where("category = ?", cat)
	}
	if urg := strings.TrimSpace(c.Query("urgency")); urg != "" {
		if !t42CisTicketUrgency[urg] {
			resp.Fail(c, http.StatusBadRequest, "紧急程度参数无效")
			return
		}
		base = base.Where("urgency = ?", urg)
	}

	var allRows []T42HotlineTicket
	base.Session(&gorm.Session{}).Select("status, satisfy_score").Find(&allRows)
	var openCnt, dispCnt, handledCnt, supCnt, closedCnt int64
	var scoreSum, scoreCnt int64
	for _, r := range allRows {
		if r.SatisfyScore > 0 {
			scoreSum += int64(r.SatisfyScore)
			scoreCnt++
		}
		switch r.Status {
		case "open":
			openCnt++
		case "dispatched":
			dispCnt++
		case "handled":
			handledCnt++
		case "supervising":
			supCnt++
		case "closed":
			closedCnt++
		}
	}
	avgScore := 0.0
	if scoreCnt > 0 {
		avgScore = t42CisRound(float64(scoreSum)/float64(scoreCnt), 2)
	}

	q := base.Session(&gorm.Session{})
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !t42CisTicketStatus[st] {
			resp.Fail(c, http.StatusBadRequest, "热线工单状态参数无效")
			return
		}
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []T42HotlineTicket
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  list,
		"total": total,
		"summary": gin.H{
			"totalCount":       len(allRows),
			"openCount":        openCnt,
			"dispatchedCount":  dispCnt,
			"handledCount":     handledCnt,
			"supervisingCount": supCnt,
			"closedCount":      closedCnt,
			"avgSatisfyScore":  avgScore,
		},
	})
}

func (h *H) t42CisTicketCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID     uint   `json:"plantId"`
		TicketCode  string `json:"ticketCode"`
		HotlineNo   string `json:"hotlineNo"`
		CallerName  string `json:"callerName"`
		CallerPhone string `json:"callerPhone"`
		Category    string `json:"category"`
		Address     string `json:"address"`
		Content     string `json:"content"`
		Urgency     string `json:"urgency"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	pid, ok := t42CisResolvePlant(c, b.sc, in.PlantID)
	if !ok {
		return
	}
	in.CallerName = t42CisTrunc(in.CallerName, 64)
	in.CallerPhone = t42CisTrunc(in.CallerPhone, 32)
	in.Address = t42CisTrunc(in.Address, 255)
	in.Content = t42CisTrunc(in.Content, 1000)
	if in.CallerName == "" || in.CallerPhone == "" || in.Content == "" {
		resp.Fail(c, http.StatusBadRequest, "来电人姓名、联系电话与诉求内容必填")
		return
	}
	if in.Category == "" {
		in.Category = "停水报修"
	}
	if !t42CisTicketCategories[in.Category] {
		resp.Fail(c, http.StatusBadRequest, "诉求类别须为 停水报修|水压偏低|水质异味|抄表争议|报装咨询")
		return
	}
	if in.Urgency == "" {
		in.Urgency = "普通"
	}
	if !t42CisTicketUrgency[in.Urgency] {
		resp.Fail(c, http.StatusBadRequest, "紧急程度须为 紧急|普通")
		return
	}
	hotlineNo := t42CisTrunc(in.HotlineNo, 16)
	if hotlineNo == "" {
		hotlineNo = "96011"
	}
	code := t42CisTrunc(in.TicketCode, 64)
	if code == "" {
		code = t42CisCode("RX")
	}
	rec := T42HotlineTicket{
		TicketCode:  code,
		PlantID:     pid,
		HotlineNo:   hotlineNo,
		CallerName:  in.CallerName,
		CallerPhone: in.CallerPhone,
		Category:    in.Category,
		Address:     in.Address,
		Content:     in.Content,
		Urgency:     in.Urgency,
		Status:      "open",
		Creator:     t42CisActor(b),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记热线工单失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisTicketUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42HotlineTicket
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "热线工单不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站热线工单")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "已回访结案工单不可修改")
		return
	}
	var in struct {
		Category string `json:"category"`
		Address  string `json:"address"`
		Content  string `json:"content"`
		Urgency  string `json:"urgency"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.Category) != "" {
		if !t42CisTicketCategories[in.Category] {
			resp.Fail(c, http.StatusBadRequest, "诉求类别无效")
			return
		}
		rec.Category = in.Category
	}
	if strings.TrimSpace(in.Address) != "" {
		rec.Address = t42CisTrunc(in.Address, 255)
	}
	if strings.TrimSpace(in.Content) != "" {
		rec.Content = t42CisTrunc(in.Content, 1000)
	}
	if strings.TrimSpace(in.Urgency) != "" {
		if !t42CisTicketUrgency[in.Urgency] {
			resp.Fail(c, http.StatusBadRequest, "紧急程度无效")
			return
		}
		rec.Urgency = in.Urgency
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新热线工单失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisTicketToWO(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var check T42HotlineTicket
	if h.DB.Limit(1).Find(&check, id); check.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "热线工单不存在")
		return
	}
	if !bizHasPlant(b.sc, check.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站热线工单")
		return
	}

	var rec T42HotlineTicket
	var wo model.WorkOrder
	actor := t42CisActor(b)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&rec, id).Error; err != nil {
			return err
		}
		if rec.Status == "closed" {
			return errors.New("热线工单已结案，不可派发运维工单")
		}
		if rec.WorkOrderID > 0 || rec.WorkOrderCode != "" {
			return errors.New("该热线工单已派发运维工单，禁止重复生单")
		}

		now := bizNow()
		prio := 2
		due := now.Add(24 * time.Hour)
		if rec.Urgency == "紧急" {
			prio = 1
			due = now.Add(4 * time.Hour)
		}
		woType := "维修"
		if rec.Category == "水质异味" || rec.Category == "抄表争议" {
			woType = "巡检"
		}
		orgPath := t42CisPlantOrgPath(tx, rec.PlantID)
		if orgPath == "" && b != nil && b.sc != nil {
			orgPath = b.sc.RootPath
		}
		if orgPath == "" {
			orgPath = "/"
		}
		loc := rec.Address
		if loc == "" {
			loc = rec.CallerName
		}

		wo = model.WorkOrder{
			Code:     t42CisCode("WO"),
			PlantID:  rec.PlantID,
			OrgPath:  orgPath,
			Type:     woType,
			Title:    t42CisTrunc(fmt.Sprintf("[%s热线]%s：%s", rec.HotlineNo, rec.Category, loc), 255),
			Content:  t42CisTrunc(fmt.Sprintf("热线单号 %s；来电人：%s (%s)；地址：%s；诉求：%s", rec.TicketCode, rec.CallerName, rec.CallerPhone, rec.Address, rec.Content), 1000),
			Priority: prio,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			if err := tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     rec.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       actor,
				Opinion:     fmt.Sprintf("96xxx 热线工单 %s 派发运维工单", rec.TicketCode),
			}).Error; err != nil {
				return err
			}
		}

		rec.WorkOrderID = wo.ID
		rec.WorkOrderCode = wo.Code
		rec.Status = "dispatched"
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"ticket": rec, "workOrder": wo})
}

func (h *H) t42CisTicketHandle(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42HotlineTicket
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "热线工单不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站热线工单")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该热线工单已结案")
		return
	}
	var in struct {
		VisitNote string `json:"visitNote"`
	}
	_ = c.ShouldBindJSON(&in)
	if note := t42CisTrunc(in.VisitNote, 500); note != "" {
		rec.VisitNote = note
	}
	rec.Status = "handled"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新热线工单处置状态失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisTicketSupervise(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42HotlineTicket
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "热线工单不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权督办该厂站热线工单")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该热线工单已结案，无需转督办")
		return
	}
	var in struct {
		SatisfyScore *int   `json:"satisfyScore"`
		VisitNote    string `json:"visitNote"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if in.SatisfyScore != nil {
		if *in.SatisfyScore < 0 || *in.SatisfyScore > 5 {
			resp.Fail(c, http.StatusBadRequest, "满意度评分须在 1~5 之间")
			return
		}
		rec.SatisfyScore = *in.SatisfyScore
	}
	if note := t42CisTrunc(in.VisitNote, 500); note != "" {
		rec.VisitNote = note
	} else if rec.VisitNote == "" {
		rec.VisitNote = fmt.Sprintf("[%s] 客户满意度偏低，已转入二次督办整改", t42CisActor(b))
	}
	rec.Status = "supervising"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "转入二次督办失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisTicketClose(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42CisID(c)
	if !ok {
		return
	}
	var rec T42HotlineTicket
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "热线工单不存在")
		return
	}
	if !bizHasPlant(b.sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权结案该厂站热线工单")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该热线工单已结案")
		return
	}
	var in struct {
		SatisfyScore *int   `json:"satisfyScore"`
		VisitNote    string `json:"visitNote"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	score := rec.SatisfyScore
	if in.SatisfyScore != nil {
		if *in.SatisfyScore < 0 || *in.SatisfyScore > 5 {
			resp.Fail(c, http.StatusBadRequest, "满意度评分须在 1~5 之间")
			return
		}
		score = *in.SatisfyScore
	}
	if score <= 2 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("低满意度拦截：当前回访满意度为 %d 分（须 >= 3 分或先转二次督办复查满意后方准结案）", score))
		return
	}

	now := bizNow()
	rec.SatisfyScore = score
	if note := t42CisTrunc(in.VisitNote, 500); note != "" {
		rec.VisitNote = note
	}
	rec.Status = "closed"
	rec.ClosedAt = &now
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "热线工单结案失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42CisHotlineStats(c *gin.Context) {
	b := bizGet(c)
	pids, ok := t42CisScopedPlants(c, b.sc)
	if !ok {
		return
	}
	if len(pids) == 0 {
		resp.OK(c, gin.H{
			"total": 0, "avgSatisfyScore": 0, "satisfyRatePct": 0,
			"byCategory": []any{}, "byStatus": gin.H{}, "byScore": []any{},
		})
		return
	}
	var rows []T42HotlineTicket
	h.DB.Where("plant_id IN ?", pids).Find(&rows)

	type catAgg struct {
		Category    string  `json:"category"`
		Count       int     `json:"count"`
		UrgentCount int     `json:"urgentCount"`
		ClosedCount int     `json:"closedCount"`
		AvgScore    float64 `json:"avgScore"`
		scoreSum    int
		scoreCnt    int
	}
	cats := map[string]*catAgg{}
	for k := range t42CisTicketCategories {
		cats[k] = &catAgg{Category: k}
	}
	statusCnt := map[string]int{"open": 0, "dispatched": 0, "handled": 0, "supervising": 0, "closed": 0}
	scoreCntMap := map[int]int{0: 0, 1: 0, 2: 0, 3: 0, 4: 0, 5: 0}
	var totalScore, ratedCnt, goodCnt int

	for _, r := range rows {
		statusCnt[r.Status]++
		scoreCntMap[r.SatisfyScore]++
		if r.SatisfyScore > 0 {
			totalScore += r.SatisfyScore
			ratedCnt++
			if r.SatisfyScore >= 4 {
				goodCnt++
			}
		}
		ca := cats[r.Category]
		if ca == nil {
			ca = &catAgg{Category: r.Category}
			cats[r.Category] = ca
		}
		ca.Count++
		if r.Urgency == "紧急" {
			ca.UrgentCount++
		}
		if r.Status == "closed" {
			ca.ClosedCount++
		}
		if r.SatisfyScore > 0 {
			ca.scoreSum += r.SatisfyScore
			ca.scoreCnt++
		}
	}

	catList := make([]catAgg, 0, len(cats))
	for _, ca := range cats {
		if ca.scoreCnt > 0 {
			ca.AvgScore = t42CisRound(float64(ca.scoreSum)/float64(ca.scoreCnt), 2)
		}
		catList = append(catList, *ca)
	}
	sort.Slice(catList, func(i, j int) bool {
		if catList[i].Count != catList[j].Count {
			return catList[i].Count > catList[j].Count
		}
		return catList[i].Category < catList[j].Category
	})

	type scoreItem struct {
		Score int `json:"score"`
		Count int `json:"count"`
	}
	scoreList := make([]scoreItem, 0, 6)
	for s := 1; s <= 5; s++ {
		scoreList = append(scoreList, scoreItem{Score: s, Count: scoreCntMap[s]})
	}
	scoreList = append(scoreList, scoreItem{Score: 0, Count: scoreCntMap[0]})

	avgScore := 0.0
	satisfyRate := 0.0
	if ratedCnt > 0 {
		avgScore = t42CisRound(float64(totalScore)/float64(ratedCnt), 2)
		satisfyRate = t42CisRound(float64(goodCnt)/float64(ratedCnt)*100, 1)
	}

	resp.OK(c, gin.H{
		"total":           len(rows),
		"ratedCount":      ratedCnt,
		"avgSatisfyScore": avgScore,
		"satisfyRatePct":  satisfyRate,
		"byCategory":      catList,
		"byStatus":        statusCnt,
		"byScore":         scoreList,
	})
}

// ---------------------------------------------------------------- 幂等演示数据注入

// PolishT42CisDemoData 为 T42-01 供水 CIS 营业、抄表复核、报装业扩与 96xxx 热线注入幂等演示数据；空库直接返回且不建表
func PolishT42CisDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}
	if err := db.AutoMigrate(
		&T42CisAccount{},
		&T42CisMeterReading{},
		&T42CisInstallApp{},
		&T42HotlineTicket{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	p1 := plants[0].ID
	p2 := plants[len(plants)-1].ID

	now := bizNow()
	period := now.Format("2006-01")
	prevPeriod := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc).AddDate(0, -1, 0).Format("2006-01")
	boundAt := now.AddDate(0, -2, 0)
	recordedAt := now.Add(-6 * time.Hour)
	appliedAt := now.AddDate(0, 0, -12)
	acceptedAt := now.AddDate(0, 0, -2)
	closedAt := now.Add(-24 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 供水户表强绑定档案
		accounts := []T42CisAccount{
			{
				AccountCode: "T42-KH-001", PlantID: p1, CustomerName: "湖畔花园一期 12 幢 301",
				CustomerType: "居民", Address: "姑苏区湖畔路 18 号 12-301", MeterCode: "WM-NB-202601",
				MeterDnMm: 20, PrevReading: 412.0, LastReading: 430.0, BalanceYuan: 286.4,
				ArrearsDays: 0, Status: "normal", BoundAt: &boundAt,
			},
			{
				AccountCode: "T42-KH-002", PlantID: p1, CustomerName: "苏水餐饮管理中心",
				CustomerType: "商业", Address: "人民路 268 号商业裙楼", MeterCode: "WM-DN50-8802",
				MeterDnMm: 50, PrevReading: 1200.0, LastReading: 1320.0, BalanceYuan: 1540.0,
				ArrearsDays: 0, Status: "normal", BoundAt: &acceptedAt,
			},
			{
				AccountCode: "T42-KH-003", PlantID: p1, CustomerName: "精工精密制造有限公司",
				CustomerType: "工业", Address: "工业园纬三路 19 号", MeterCode: "WM-DN100-3309",
				MeterDnMm: 100, PrevReading: 5200.0, LastReading: 5760.0, BalanceYuan: -680.5,
				ArrearsDays: 18, Status: "arrears", BoundAt: &boundAt,
			},
			{
				AccountCode: "T42-KH-004", PlantID: p2, CustomerName: "东港市政绿化泵点",
				CustomerType: "市政", Address: "东港大道绿化带 3 号井", MeterCode: "WM-DN40-1105",
				MeterDnMm: 40, PrevReading: 860.0, LastReading: 860.0, BalanceYuan: -1240.0,
				ArrearsDays: 45, Status: "suspended", BoundAt: &boundAt,
			},
		}
		acctMap := map[string]T42CisAccount{}
		for i := range accounts {
			var existing T42CisAccount
			tx.Where("account_code = ?", accounts[i].AccountCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&accounts[i]).Error; err != nil {
					return err
				}
				existing = accounts[i]
			}
			acctMap[existing.AccountCode] = existing
		}

		// 2. 报装接水业扩全周期（含已验收绑表 + 在办各阶段）
		acct2 := acctMap["T42-KH-002"]
		apps := []T42CisInstallApp{
			{
				AppCode: "T42-BZ-001", PlantID: p1, ApplicantName: "苏水餐饮管理中心", CustomerType: "商业",
				Phone: "13805128802", ProjectAddr: "人民路 268 号商业裙楼", PipeDnMm: 50, ExpectedFlowTpd: 45.0,
				SurveyNote: "具备市政 DN200 干管开梯接水条件", BudgetYuan: 32800.0, ContractNo: "HT-BZ-202601",
				ConstructTeam: "一公司接水一队", MeterCode: "WM-DN50-8802", AccountID: acct2.ID,
				AccountCode: acct2.AccountCode, Status: "accepted", Handler: "系统校准",
				AppliedAt: &appliedAt, AcceptedAt: &acceptedAt,
			},
			{
				AppCode: "T42-BZ-002", PlantID: p1, ApplicantName: "星湖实验小学扩建项目", CustomerType: "市政",
				Phone: "13913501122", ProjectAddr: "星湖街 99 号新校区", PipeDnMm: 100, ExpectedFlowTpd: 120.0,
				SurveyNote: "需穿越非开挖顶管 35 米并配 DN100 远传表", BudgetYuan: 86500.0, ContractNo: "HT-BZ-202602",
				ConstructTeam: "城建管道二队", MeterCode: "WM-DN100-9012", Status: "meter_installed",
				Handler: "王工", AppliedAt: &appliedAt,
			},
			{
				AppCode: "T42-BZ-003", PlantID: p1, ApplicantName: "清风雅筑小区二期", CustomerType: "居民",
				Phone: "13776014433", ProjectAddr: "清风路 120 号", PipeDnMm: 150, ExpectedFlowTpd: 260.0,
				SurveyNote: "主供水管压力 0.34MPa，满足直供+二供接驳", BudgetYuan: 142000.0,
				Status: "budgeted", Handler: "李工", AppliedAt: &appliedAt,
			},
			{
				AppCode: "T42-BZ-004", PlantID: p2, ApplicantName: "高新科创产业园 B 栋", CustomerType: "工业",
				Phone: "15050127766", ProjectAddr: "科创路 66 号", PipeDnMm: 80, ExpectedFlowTpd: 90.0,
				Status: "applied", Handler: "陈工", AppliedAt: &now,
			},
		}
		for i := range apps {
			var cnt int64
			tx.Model(&T42CisInstallApp{}).Where("app_code = ?", apps[i].AppCode).Count(&cnt)
			if cnt == 0 {
				if err := tx.Create(&apps[i]).Error; err != nil {
					return err
				}
				if apps[i].AccountID > 0 {
					_ = tx.Model(&T42CisAccount{}).Where("id = ? AND install_app_id = 0", apps[i].AccountID).
						Update("install_app_id", apps[i].ID).Error
				}
			}
		}

		// 3. 抄表流水与异常复核（正常已出账 + 正常待出账 + 倒走待复核 + 暴增>150%待复核）
		acct1 := acctMap["T42-KH-001"]
		acct3 := acctMap["T42-KH-003"]
		readings := []T42CisMeterReading{
			{
				ReadCode: "T42-CB-001", PlantID: acct1.PlantID, AccountID: acct1.ID, AccountCode: acct1.AccountCode,
				CustomerName: acct1.CustomerName, PeriodMonth: prevPeriod, LastIndex: 396.0, CurrIndex: 412.0,
				PrevMonthUsageM3: 15.0, Status: "billed", Reader: "张抄表", RecordedAt: &boundAt,
			},
			{
				ReadCode: "T42-CB-002", PlantID: acct1.PlantID, AccountID: acct1.ID, AccountCode: acct1.AccountCode,
				CustomerName: acct1.CustomerName, PeriodMonth: period, LastIndex: 412.0, CurrIndex: 430.0,
				PrevMonthUsageM3: 16.0, Status: "draft", Reader: "张抄表", RecordedAt: &recordedAt,
			},
			{
				ReadCode: "T42-CB-003", PlantID: acct2.PlantID, AccountID: acct2.ID, AccountCode: acct2.AccountCode,
				CustomerName: acct2.CustomerName, PeriodMonth: period, LastIndex: 1320.0, CurrIndex: 1295.0,
				PrevMonthUsageM3: 120.0, Reader: "赵抄表", RecordedAt: &recordedAt,
			},
			{
				ReadCode: "T42-CB-004", PlantID: acct3.PlantID, AccountID: acct3.ID, AccountCode: acct3.AccountCode,
				CustomerName: acct3.CustomerName, PeriodMonth: period, LastIndex: 5200.0, CurrIndex: 5760.0,
				PrevMonthUsageM3: 180.0, Reader: "张抄表", RecordedAt: &recordedAt,
			},
		}
		for i := range readings {
			var cnt int64
			tx.Model(&T42CisMeterReading{}).Where("read_code = ?", readings[i].ReadCode).Count(&cnt)
			if cnt == 0 {
				custType := "居民"
				switch readings[i].AccountCode {
				case "T42-KH-002":
					custType = "商业"
				case "T42-KH-003":
					custType = "工业"
				}
				keepStatus := readings[i].Status
				t42CisEvalReading(&readings[i], custType)
				if keepStatus == "billed" && !readings[i].NeedVerify {
					readings[i].Status = "billed"
				}
				if err := tx.Create(&readings[i]).Error; err != nil {
					return err
				}
			}
		}

		// 4. 96xxx 客服热线工单
		tickets := []T42HotlineTicket{
			{
				TicketCode: "T42-RX-001", PlantID: p1, HotlineNo: "96011", CallerName: "周女士",
				CallerPhone: "13962109988", Category: "停水报修", Address: "湖畔花园一期 12 幢北侧",
				Content: "单元立管阀门渗水导致临时停水，请求抢修", Urgency: "紧急",
				Status: "open", Creator: "96011坐席01",
			},
			{
				TicketCode: "T42-RX-002", PlantID: p1, HotlineNo: "96011", CallerName: "吴先生",
				CallerPhone: "13812603311", Category: "水压偏低", Address: "姑苏区十全街 88 号 6 楼",
				Content: "晚高峰 19:00-21:00 顶层水压不足", Urgency: "普通",
				WorkOrderCode: "WO-DEMO-9602", Status: "dispatched", Creator: "96011坐席02",
			},
			{
				TicketCode: "T42-RX-003", PlantID: p1, HotlineNo: "96011", CallerName: "精工财务",
				CallerPhone: "13606205544", Category: "抄表争议", Address: "工业园纬三路 19 号",
				Content: "本月水量突增怀疑地下支管暗漏，需上门复核", Urgency: "普通",
				SatisfyScore: 2, VisitNote: "初次解释未打消疑虑，客户评分 2 分，已转二次督办复测",
				Status: "supervising", Creator: "96011坐席01",
			},
			{
				TicketCode: "T42-RX-004", PlantID: p2, HotlineNo: "96011", CallerName: "钱先生",
				CallerPhone: "13584802277", Category: "水质异味", Address: "东港新村 5 幢",
				Content: "早间放水略有氯味，经末梢取样余氯 0.32mg/L 正常并已回访解释", Urgency: "普通",
				SatisfyScore: 5, VisitNote: "已上门检测余氯浊度达标，居民回访非常满意",
				Status: "closed", Creator: "96011坐席03", ClosedAt: &closedAt,
			},
			{
				TicketCode: "T42-RX-005", PlantID: p1, HotlineNo: "96011", CallerName: "林经理",
				CallerPhone: "13771889900", Category: "报装咨询", Address: "人民路 310 号",
				Content: "咨询商业综合体 DN80 报装接水流程与预算周期", Urgency: "普通",
				Status: "handled", VisitNote: "已告知报装 7 步流程并发送材料清单", Creator: "96011坐席02",
			},
		}
		for i := range tickets {
			var cnt int64
			tx.Model(&T42HotlineTicket{}).Where("ticket_code = ?", tickets[i].TicketCode).Count(&cnt)
			if cnt == 0 {
				if err := tx.Create(&tickets[i]).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
