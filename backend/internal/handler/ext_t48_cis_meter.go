package handler

// ============================================================================
// T48-02：大型水务集团营销营业 CIS 深度闭环
//   1. 阶梯水价方案配置与水费账单核算收缴（居民 1:1.5:3 仅作用于基本水价，代征污水费与水资源税按总水量统一征收）
//   2. 欠费催缴与停复水审批闭环（居民逾期≥60天红线、非居民≥30天、同人禁自审、事务联动创建外勤工单、复水核验）
//   3. 反窃水与用水性质混价稽查闭环（取证/测算依据门禁、复核同人禁审、追缴或执法移交结案）
//   4. JJG 162-2019 贸易结算水表全生命周期（口径自动判强检周期、超期禁装表、检定换证与到期轮换）
//
// 零冲突自注册：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-cis，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 菜单守卫留待主仓总装在 ext_biz.go 注册后统一挂载；
//   - 全部非导出符号均以 t48Cis 为前缀；
//   - 导出 PolishT48CisMeterDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"fmt"
	"math"
	"net/http"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48CisMeter(a) })
}

// ---------------------------------------------------------------- GORM 模型（兼容 MySQL 8.0 与 SQLite）

// T48CisTariffPlan 水价方案与阶梯分档配置表
type T48CisTariffPlan struct {
	model.Base
	PlanCode        string  `gorm:"column:plan_code;size:48;uniqueIndex" json:"planCode"`
	PlanName        string  `gorm:"column:plan_name;size:128" json:"planName"`
	UserCategory    string  `gorm:"column:user_category;size:24;index" json:"userCategory"` // resident|non_resident|special|public_welfare
	PeriodUnit      string  `gorm:"column:period_unit;size:16" json:"periodUnit"`           // month|year
	Tier1LimitM3    float64 `gorm:"column:tier1_limit_m3" json:"tier1LimitM3"`
	Tier2LimitM3    float64 `gorm:"column:tier2_limit_m3" json:"tier2LimitM3"`
	Tier1BasePrice  float64 `gorm:"column:tier1_base_price" json:"tier1BasePrice"`
	Tier2BasePrice  float64 `gorm:"column:tier2_base_price" json:"tier2BasePrice"`
	Tier3BasePrice  float64 `gorm:"column:tier3_base_price" json:"tier3BasePrice"`
	SewageFeeRate   float64 `gorm:"column:sewage_fee_rate" json:"sewageFeeRate"`
	ResourceFeeRate float64 `gorm:"column:resource_fee_rate" json:"resourceFeeRate"`
	EffectiveFrom   string  `gorm:"column:effective_from;size:10" json:"effectiveFrom"`
	Status          string  `gorm:"column:status;size:16;index" json:"status"` // active|deprecated
	Note            string  `gorm:"column:note;size:512" json:"note"`
}

func (T48CisTariffPlan) TableName() string { return "t48_cis_tariff_plans" }

// T48CisBill 水费核算账单与收缴台账
type T48CisBill struct {
	model.Base
	BillCode     string     `gorm:"column:bill_code;size:48;uniqueIndex" json:"billCode"`
	PlantID      uint       `gorm:"column:plant_id;index" json:"plantId"`
	AccountNo    string     `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName string     `gorm:"column:customer_name;size:128" json:"customerName"`
	UserCategory string     `gorm:"column:user_category;size:24;index" json:"userCategory"`
	PlanCode     string     `gorm:"column:plan_code;size:48;index" json:"planCode"`
	MeterNo      string     `gorm:"column:meter_no;size:48" json:"meterNo"`
	Period       string     `gorm:"column:bill_period;size:7;index" json:"period"` // YYYY-MM
	PrevReading  float64    `gorm:"column:prev_reading" json:"prevReading"`
	CurrReading  float64    `gorm:"column:curr_reading" json:"currReading"`
	UsageM3      float64    `gorm:"column:usage_m3" json:"usageM3"`
	Tier1M3      float64    `gorm:"column:tier1_m3" json:"tier1M3"`
	Tier2M3      float64    `gorm:"column:tier2_m3" json:"tier2M3"`
	Tier3M3      float64    `gorm:"column:tier3_m3" json:"tier3M3"`
	BaseWaterFee float64    `gorm:"column:base_water_fee" json:"baseWaterFee"`
	SewageFee    float64    `gorm:"column:sewage_fee" json:"sewageFee"`
	ResourceFee  float64    `gorm:"column:resource_fee" json:"resourceFee"`
	LateFee      float64    `gorm:"column:late_fee" json:"lateFee"`
	TotalAmount  float64    `gorm:"column:total_amount" json:"totalAmount"`
	PaidAmount   float64    `gorm:"column:paid_amount" json:"paidAmount"`
	UnpaidAmount float64    `gorm:"column:unpaid_amount" json:"unpaidAmount"`
	DueDate      string     `gorm:"column:due_date;size:10" json:"dueDate"`
	OverdueDays  int        `gorm:"column:overdue_days" json:"overdueDays"`
	Status       string     `gorm:"column:status;size:16;index" json:"status"` // unpaid|partial|paid|overdue
	PayChannel   string     `gorm:"column:pay_channel;size:32" json:"payChannel"`
	InvoiceNo    string     `gorm:"column:invoice_no;size:64" json:"invoiceNo"`
	PaidAt       *time.Time `gorm:"column:paid_at" json:"paidAt"`
	PlantName    string     `gorm:"-" json:"plantName,omitempty"`
}

func (T48CisBill) TableName() string { return "t48_cis_bills" }

// T48CisShutoffOrder 欠费催缴与停复水审批闭环单
type T48CisShutoffOrder struct {
	model.Base
	OrderCode     string     `gorm:"column:order_code;size:48;uniqueIndex" json:"orderCode"`
	PlantID       uint       `gorm:"column:plant_id;index" json:"plantId"`
	BillID        uint       `gorm:"column:bill_id;index" json:"billId"`
	BillCode      string     `gorm:"column:bill_code;size:48;index" json:"billCode"`
	AccountNo     string     `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName  string     `gorm:"column:customer_name;size:128" json:"customerName"`
	UserCategory  string     `gorm:"column:user_category;size:24;index" json:"userCategory"`
	ArrearsAmount float64    `gorm:"column:arrears_amount" json:"arrearsAmount"`
	OverdueDays   int        `gorm:"column:overdue_days" json:"overdueDays"`
	NoticeChannel string     `gorm:"column:notice_channel;size:64" json:"noticeChannel"`
	NoticeSentAt  *time.Time `gorm:"column:notice_sent_at" json:"noticeSentAt"`
	ApplicantName string     `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName  string     `gorm:"column:approver_name;size:64" json:"approverName"`
	ExecutorName  string     `gorm:"column:executor_name;size:64" json:"executorName"`
	ShutoffReason string     `gorm:"column:shutoff_reason;size:512" json:"shutoffReason"`
	RestoreBasis  string     `gorm:"column:restore_basis;size:255" json:"restoreBasis"`
	WorkOrderID   uint       `gorm:"column:work_order_id" json:"workOrderId"`
	WorkOrderCode string     `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Status        string     `gorm:"column:status;size:16;index" json:"status"` // reminded|approved|shutoff|restored|cancelled
	ApprovedAt    *time.Time `gorm:"column:approved_at" json:"approvedAt"`
	ShutoffAt     *time.Time `gorm:"column:shutoff_at" json:"shutoffAt"`
	RestoredAt    *time.Time `gorm:"column:restored_at" json:"restoredAt"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

func (T48CisShutoffOrder) TableName() string { return "t48_cis_shutoff_orders" }

// T48CisAuditCase 反窃水与用水性质稽查工单
type T48CisAuditCase struct {
	model.Base
	CaseCode         string  `gorm:"column:case_code;size:48;uniqueIndex" json:"caseCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	AccountNo        string  `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName     string  `gorm:"column:customer_name;size:128" json:"customerName"`
	CaseType         string  `gorm:"column:case_type;size:32;index" json:"caseType"` // bypass_pipe|magnet_tamper|meter_reverse|category_misuse|fire_hydrant_theft
	DiscoverChannel  string  `gorm:"column:discover_channel;size:64" json:"discoverChannel"`
	EvidenceNo       string  `gorm:"column:evidence_no;size:128" json:"evidenceNo"`
	CalcBasis        string  `gorm:"column:calc_basis;size:512" json:"calcBasis"`
	RecoveryM3       float64 `gorm:"column:recovery_m3" json:"recoveryM3"`
	RecoveryYuan     float64 `gorm:"column:recovery_yuan" json:"recoveryYuan"`
	PenaltyYuan      float64 `gorm:"column:penalty_yuan" json:"penaltyYuan"`
	PaidRecoveryYuan float64 `gorm:"column:paid_recovery_yuan" json:"paidRecoveryYuan"`
	HandoverLaw      bool    `gorm:"column:handover_law" json:"handoverLaw"`
	InvestigatorName string  `gorm:"column:investigator_name;size:64" json:"investigatorName"`
	ReviewerName     string  `gorm:"column:reviewer_name;size:64" json:"reviewerName"`
	Status           string  `gorm:"column:status;size:16;index" json:"status"` // reported|investigating|confirmed|recovered|closed
	CloseNote        string  `gorm:"column:close_note;size:512" json:"closeNote"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48CisAuditCase) TableName() string { return "t48_cis_audit_cases" }

// T48CisWaterMeter JJG 162-2019 贸易结算水表全生命周期台账
type T48CisWaterMeter struct {
	model.Base
	MeterCode      string  `gorm:"column:meter_code;size:48;uniqueIndex" json:"meterCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	AccountNo      string  `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName   string  `gorm:"column:customer_name;size:128" json:"customerName"`
	CaliberDn      int     `gorm:"column:caliber_dn;index" json:"caliberDn"`
	MeterType      string  `gorm:"column:meter_type;size:32;index" json:"meterType"` // mechanical_wet|mechanical_dry|nb_ultrasonic|electromagnetic
	Manufacturer   string  `gorm:"column:manufacturer;size:128" json:"manufacturer"`
	VerifyCertNo   string  `gorm:"column:verify_cert_no;size:64" json:"verifyCertNo"`
	LastVerifyDate string  `gorm:"column:last_verify_date;size:10" json:"lastVerifyDate"`
	CycleYears     int     `gorm:"column:cycle_years" json:"cycleYears"`
	NextDueDate    string  `gorm:"column:next_due_date;size:10;index" json:"nextDueDate"`
	TotalVolumeM3  float64 `gorm:"column:total_volume_m3" json:"totalVolumeM3"`
	InstallAddr    string  `gorm:"column:install_addr;size:255" json:"installAddr"`
	Status         string  `gorm:"column:status;size:16;index" json:"status"` // in_stock|installed|due_rotate|rotating|scrapped
	LastReading    float64 `gorm:"column:last_reading" json:"lastReading"`
	ReplacedByCode string  `gorm:"column:replaced_by_code;size:48" json:"replacedByCode"`
	Note           string  `gorm:"column:note;size:512" json:"note"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48CisWaterMeter) TableName() string { return "t48_cis_water_meters" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t48CisSeq uint32

	t48CisUserCategories = map[string]bool{
		"resident":       true,
		"non_resident":   true,
		"special":        true,
		"public_welfare": true,
	}

	t48CisPayChannels = map[string]bool{
		"微信":   true,
		"支付宝":  true,
		"银行托收": true,
		"对公转账": true,
		"柜面":   true,
	}

	t48CisAuditTypes = map[string]bool{
		"bypass_pipe":        true,
		"magnet_tamper":      true,
		"meter_reverse":      true,
		"category_misuse":    true,
		"fire_hydrant_theft": true,
	}

	t48CisMeterTypes = map[string]bool{
		"mechanical_wet":  true,
		"mechanical_dry":  true,
		"nb_ultrasonic":   true,
		"electromagnetic": true,
	}

	t48CisCalibers = map[int]bool{
		15: true, 20: true, 25: true, 40: true, 50: true,
		80: true, 100: true, 150: true, 200: true,
	}
)

func t48CisRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t48CisClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48CisNextCode(prefix string) string {
	n := atomic.AddUint32(&t48CisSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("200601"), n)
}

func t48CisNextWoCode() string {
	n := atomic.AddUint32(&t48CisSeq, 1) % 10000
	return fmt.Sprintf("WO-CS-%s-%04d", bizNow().Format("060102150405"), n)
}

func t48CisID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48CisActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "营业经办员"
}

func t48CisTodayStr() string {
	return bizNow().Format("2006-01-02")
}

func t48CisValidDate(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	return err == nil
}

func t48CisValidPeriod(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 7 || s[4] != '-' {
		return false
	}
	_, err := time.ParseInLocation("2006-01", s, bizLoc)
	return err == nil
}

// t48CisCycleYears 严格遵循 JJG 162-2019《饮用冷水水表检定规程》到期轮换年限
func t48CisCycleYears(dn int) int {
	if dn <= 25 {
		return 6
	}
	if dn <= 50 {
		return 4
	}
	return 2
}

func t48CisCalcNextDue(lastVerifyDate string, cycleYears int) string {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(lastVerifyDate), bizLoc)
	if err != nil || cycleYears <= 0 {
		return ""
	}
	return t.AddDate(cycleYears, 0, 0).Format("2006-01-02")
}

func t48CisIsMeterOverdue(nextDueDate, today string) bool {
	s := strings.TrimSpace(nextDueDate)
	if s == "" {
		return true
	}
	return s < today
}

func t48CisDaysUntil(dateStr, today string) (int, bool) {
	tDue, err1 := time.ParseInLocation("2006-01-02", strings.TrimSpace(dateStr), bizLoc)
	tNow, err2 := time.ParseInLocation("2006-01-02", strings.TrimSpace(today), bizLoc)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return int(math.Round(tDue.Sub(tNow).Hours() / 24)), true
}

func t48CisPlantMap(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	var ps []model.Plant
	db.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		name := strings.TrimSpace(p.ShortName)
		if name == "" {
			name = strings.TrimSpace(p.Name)
		}
		out[p.ID] = name
	}
	return out
}

func t48CisOrgPath(db *gorm.DB, plantID uint) string {
	if db == nil || plantID == 0 || !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&model.Org{}) {
		return ""
	}
	var p model.Plant
	if db.Select("id, org_id").Limit(1).Find(&p, plantID); p.ID == 0 || p.OrgID == 0 {
		return ""
	}
	var o model.Org
	if db.Select("id, path").Limit(1).Find(&o, p.OrgID); o.ID == 0 {
		return ""
	}
	return o.Path
}

func t48CisCheckPlantQuery(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", v), true
}

func t48CisPageParams(c *gin.Context) (int, int) {
	page, err := strconv.Atoi(c.Query("page"))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(c.Query("size"))
	if err != nil || size < 1 || size > 100 {
		size = 20
	}
	return page, size
}

func t48CisPageSlice[T any](all []T, page, size int) []T {
	start := (page - 1) * size
	if start >= len(all) {
		return []T{}
	}
	end := start + size
	if end > len(all) {
		end = len(all)
	}
	out := make([]T, 0, end-start)
	return append(out, all[start:end]...)
}

// t48CisSplitTariff 执行发改委城镇供水价格管理办法计费拆分：
//   - 居民三阶梯（1:1.5:3）仅作用于基本水价；
//   - 代征污水处理费与水资源税按总水量统一征收；
//   - 非居民/特种行业/学校公益按单一基本水价 + 代征污水费 + 水资源税征收。
type t48CisCalcResult struct {
	UsageM3      float64 `json:"usageM3"`
	Tier1M3      float64 `json:"tier1M3"`
	Tier2M3      float64 `json:"tier2M3"`
	Tier3M3      float64 `json:"tier3M3"`
	BaseWaterFee float64 `json:"baseWaterFee"`
	SewageFee    float64 `json:"sewageFee"`
	ResourceFee  float64 `json:"resourceFee"`
	LateFee      float64 `json:"lateFee"`
	TotalAmount  float64 `json:"totalAmount"`
}

func t48CisSplitTariff(plan T48CisTariffPlan, usage, lateFee float64) t48CisCalcResult {
	u := math.Max(0, t48CisRound2(usage))
	lf := math.Max(0, t48CisRound2(lateFee))
	var t1, t2, t3, baseFee float64
	if plan.UserCategory == "resident" && plan.Tier1LimitM3 > 0 && plan.Tier2LimitM3 >= plan.Tier1LimitM3 {
		t1 = math.Min(u, plan.Tier1LimitM3)
		if u > plan.Tier1LimitM3 {
			t2 = math.Min(u-plan.Tier1LimitM3, plan.Tier2LimitM3-plan.Tier1LimitM3)
		}
		if u > plan.Tier2LimitM3 {
			t3 = u - plan.Tier2LimitM3
		}
		baseFee = t48CisRound2(t1*plan.Tier1BasePrice + t2*plan.Tier2BasePrice + t3*plan.Tier3BasePrice)
	} else {
		t1 = u
		t2 = 0
		t3 = 0
		baseFee = t48CisRound2(u * plan.Tier1BasePrice)
	}
	t1 = t48CisRound2(t1)
	t2 = t48CisRound2(t2)
	t3 = t48CisRound2(t3)
	sewageFee := t48CisRound2(u * plan.SewageFeeRate)
	resourceFee := t48CisRound2(u * plan.ResourceFeeRate)
	total := t48CisRound2(baseFee + sewageFee + resourceFee + lf)
	return t48CisCalcResult{
		UsageM3:      u,
		Tier1M3:      t1,
		Tier2M3:      t2,
		Tier3M3:      t3,
		BaseWaterFee: baseFee,
		SewageFee:    sewageFee,
		ResourceFee:  resourceFee,
		LateFee:      lf,
		TotalAmount:  total,
	}
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48CisMeter(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48CisTariffPlan{},
			&T48CisBill{},
			&T48CisShutoffOrder{},
			&T48CisAuditCase{},
			&T48CisWaterMeter{},
		); err != nil {
			fmt.Println("t48cis automigrate:", err)
		}
		_ = PolishT48CisMeterDemoData(h.DB)
	}

	g := a.Group("/biz/t48-cis", h.bizAudit(), h.bizLoad(), bizMenuGuard("cis"))
	needWrite := bizNeedAny("public.appeal.handle", "public.appeal.visit", "finance.edit")
	needApprove := bizNeedAny("finance.approve", "public.appeal.visit", "public.appeal.handle")

	// 总览
	bizR(g, "GET", "/overview", "营销营业与表务总览", h.t48CisOverview)

	// 1. 水价方案与账单
	bizR(g, "GET", "/tariffs", "查询阶梯水价方案", h.t48CisTariffList)
	bizR(g, "POST", "/tariffs", "新建阶梯水价方案", needWrite, h.t48CisTariffCreate)
	bizR(g, "GET", "/bills", "查询水费核算账单", h.t48CisBillList)
	bizR(g, "POST", "/bills/calculate", "试算或生成阶梯水费账单", needWrite, h.t48CisBillCalculate)
	bizR(g, "POST", "/bills/:id/pay", "水费账单缴费核销", needWrite, h.t48CisBillPay)

	// 2. 欠费催缴与停复水审批闭环
	bizR(g, "GET", "/shutoffs", "查询停复水审批单", h.t48CisShutoffList)
	bizR(g, "POST", "/shutoffs", "发起欠费停水申请单", needWrite, h.t48CisShutoffCreate)
	bizR(g, "POST", "/shutoffs/:id/approve", "审批停水申请", needApprove, h.t48CisShutoffApprove)
	bizR(g, "POST", "/shutoffs/:id/execute-shutoff", "执行停水并派发外勤工单", needWrite, h.t48CisShutoffExecute)
	bizR(g, "POST", "/shutoffs/:id/restore", "核验复水申请", needWrite, h.t48CisShutoffRestore)

	// 3. 反窃水与用水性质稽查
	bizR(g, "GET", "/audit-cases", "查询反窃水稽查工单", h.t48CisAuditList)
	bizR(g, "POST", "/audit-cases", "登记反窃水稽查工单", needWrite, h.t48CisAuditCreate)
	bizR(g, "POST", "/audit-cases/:id/confirm", "复核确认窃水/混价事实", needApprove, h.t48CisAuditConfirm)
	bizR(g, "POST", "/audit-cases/:id/recover", "登记追补水费实缴", needWrite, h.t48CisAuditRecover)
	bizR(g, "POST", "/audit-cases/:id/close", "稽查工单结案归档", needApprove, h.t48CisAuditClose)

	// 4. JJG 162-2019 贸易结算水表全生命周期
	bizR(g, "GET", "/meters", "查询贸易结算水表台账", h.t48CisMeterList)
	bizR(g, "POST", "/meters", "登记水表入库台账", needWrite, h.t48CisMeterCreate)
	bizR(g, "POST", "/meters/:id/install", "水表强检校验装表", needWrite, h.t48CisMeterInstall)
	bizR(g, "POST", "/meters/:id/verify", "水表强检复检换证", needWrite, h.t48CisMeterVerify)
	bizR(g, "POST", "/meters/:id/rotate", "到期水表轮换报废", needWrite, h.t48CisMeterRotate)
}

// ---------------------------------------------------------------- 总览统计

func (h *H) t48CisOverview(c *gin.Context) {
	sc := mw.Get(c)
	today := t48CisTodayStr()

	bq := h.DB.Model(&T48CisBill{}).Where("plant_id IN ?", sc.PlantIDs)
	bq, ok := t48CisCheckPlantQuery(c, sc, bq, "账单数据")
	if !ok {
		return
	}
	var bills []T48CisBill
	bq.Find(&bills)

	var totalReceivable, totalPaid, totalOverdue float64
	var overdueCount, paidCount int
	catStats := map[string]map[string]float64{}
	for _, cat := range []string{"resident", "non_resident", "special", "public_welfare"} {
		catStats[cat] = map[string]float64{"receivable": 0, "paid": 0, "unpaid": 0, "usageM3": 0, "count": 0}
	}
	for _, b := range bills {
		totalReceivable += b.TotalAmount
		totalPaid += b.PaidAmount
		if b.Status == "paid" {
			paidCount++
		}
		if b.Status == "overdue" || (b.OverdueDays > 0 && b.UnpaidAmount > 0.01) {
			totalOverdue += b.UnpaidAmount
			overdueCount++
		}
		if cs, ok := catStats[b.UserCategory]; ok {
			cs["receivable"] += b.TotalAmount
			cs["paid"] += b.PaidAmount
			cs["unpaid"] += b.UnpaidAmount
			cs["usageM3"] += b.UsageM3
			cs["count"] += 1
		}
	}
	var collectionRate any
	if totalReceivable > 0 {
		collectionRate = t48CisRound2(totalPaid / totalReceivable * 100)
	}
	for _, cs := range catStats {
		cs["receivable"] = t48CisRound2(cs["receivable"])
		cs["paid"] = t48CisRound2(cs["paid"])
		cs["unpaid"] = t48CisRound2(cs["unpaid"])
		cs["usageM3"] = t48CisRound2(cs["usageM3"])
	}

	sq := h.DB.Model(&T48CisShutoffOrder{}).Where("plant_id IN ?", sc.PlantIDs)
	sq, ok = t48CisCheckPlantQuery(c, sc, sq, "停复水单")
	if !ok {
		return
	}
	var shutoffs []T48CisShutoffOrder
	sq.Find(&shutoffs)
	var shutReminded, shutApproved, shutActive, shutRestored int
	for _, s := range shutoffs {
		switch s.Status {
		case "reminded":
			shutReminded++
		case "approved":
			shutApproved++
		case "shutoff":
			shutActive++
		case "restored":
			shutRestored++
		}
	}

	aq := h.DB.Model(&T48CisAuditCase{}).Where("plant_id IN ?", sc.PlantIDs)
	aq, ok = t48CisCheckPlantQuery(c, sc, aq, "稽查工单")
	if !ok {
		return
	}
	var audits []T48CisAuditCase
	aq.Find(&audits)
	var auditRecoveryM3, auditRecoveryYuan, auditPenaltyYuan, auditPaidRecovery float64
	auditByType := map[string]map[string]float64{}
	var auditOpen int
	for _, a := range audits {
		auditRecoveryM3 += a.RecoveryM3
		auditRecoveryYuan += a.RecoveryYuan
		auditPenaltyYuan += a.PenaltyYuan
		auditPaidRecovery += a.PaidRecoveryYuan
		if a.Status != "closed" {
			auditOpen++
		}
		if _, exists := auditByType[a.CaseType]; !exists {
			auditByType[a.CaseType] = map[string]float64{"count": 0, "recoveryM3": 0, "recoveryYuan": 0, "paidYuan": 0}
		}
		auditByType[a.CaseType]["count"] += 1
		auditByType[a.CaseType]["recoveryM3"] = t48CisRound2(auditByType[a.CaseType]["recoveryM3"] + a.RecoveryM3)
		auditByType[a.CaseType]["recoveryYuan"] = t48CisRound2(auditByType[a.CaseType]["recoveryYuan"] + a.RecoveryYuan)
		auditByType[a.CaseType]["paidYuan"] = t48CisRound2(auditByType[a.CaseType]["paidYuan"] + a.PaidRecoveryYuan)
	}

	mq := h.DB.Model(&T48CisWaterMeter{}).Where("plant_id IN ?", sc.PlantIDs)
	mq, ok = t48CisCheckPlantQuery(c, sc, mq, "水表台账")
	if !ok {
		return
	}
	var meters []T48CisWaterMeter
	mq.Find(&meters)
	var meterInStock, meterInstalled, meterOverdue, meterDueSoon90, meterScrapped int
	caliberDist := map[string]int{}
	statusDist := map[string]int{}
	for _, m := range meters {
		statusDist[m.Status]++
		caliberKey := fmt.Sprintf("DN%d", m.CaliberDn)
		caliberDist[caliberKey]++
		switch m.Status {
		case "in_stock":
			meterInStock++
		case "installed":
			meterInstalled++
		case "scrapped":
			meterScrapped++
		}
		if m.Status != "scrapped" {
			if m.Status == "due_rotate" || t48CisIsMeterOverdue(m.NextDueDate, today) {
				meterOverdue++
			} else if d, ok := t48CisDaysUntil(m.NextDueDate, today); ok && d >= 0 && d <= 90 {
				meterDueSoon90++
			}
		}
	}

	resp.OK(c, gin.H{
		"billing": gin.H{
			"totalBills":       len(bills),
			"paidBills":        paidCount,
			"overdueBills":     overdueCount,
			"totalReceivable":  t48CisRound2(totalReceivable),
			"totalPaid":        t48CisRound2(totalPaid),
			"totalUnpaid":      t48CisRound2(math.Max(0, totalReceivable-totalPaid)),
			"totalOverdue":     t48CisRound2(totalOverdue),
			"collectionRatePct": collectionRate,
			"byCategory":       catStats,
		},
		"shutoff": gin.H{
			"total":    len(shutoffs),
			"reminded": shutReminded,
			"approved": shutApproved,
			"shutoff":  shutActive,
			"restored": shutRestored,
			"inFlight": shutReminded + shutApproved + shutActive,
		},
		"audit": gin.H{
			"total":            len(audits),
			"open":             auditOpen,
			"recoveryM3":       t48CisRound2(auditRecoveryM3),
			"recoveryYuan":     t48CisRound2(auditRecoveryYuan),
			"penaltyYuan":      t48CisRound2(auditPenaltyYuan),
			"paidRecoveryYuan": t48CisRound2(auditPaidRecovery),
			"byType":           auditByType,
		},
		"meter": gin.H{
			"total":      len(meters),
			"inStock":    meterInStock,
			"installed":  meterInstalled,
			"overdue":    meterOverdue,
			"dueSoon90":  meterDueSoon90,
			"scrapped":   meterScrapped,
			"byCaliber":  caliberDist,
			"byStatus":   statusDist,
		},
	})
}

// ---------------------------------------------------------------- 1. 水价方案与账单

func (h *H) t48CisTariffList(c *gin.Context) {
	q := h.DB.Model(&T48CisTariffPlan{})
	if cat := strings.TrimSpace(c.Query("userCategory")); cat != "" {
		q = q.Where("user_category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	var list []T48CisTariffPlan
	q.Order("status ASC, user_category ASC, id DESC").Find(&list)
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48CisTariffCreate(c *gin.Context) {
	var in struct {
		PlanCode        string  `json:"planCode"`
		PlanName        string  `json:"planName"`
		UserCategory    string  `json:"userCategory"`
		PeriodUnit      string  `json:"periodUnit"`
		Tier1LimitM3    float64 `json:"tier1LimitM3"`
		Tier2LimitM3    float64 `json:"tier2LimitM3"`
		Tier1BasePrice  float64 `json:"tier1BasePrice"`
		Tier2BasePrice  float64 `json:"tier2BasePrice"`
		Tier3BasePrice  float64 `json:"tier3BasePrice"`
		SewageFeeRate   float64 `json:"sewageFeeRate"`
		ResourceFeeRate float64 `json:"resourceFeeRate"`
		EffectiveFrom   string  `json:"effectiveFrom"`
		Status          string  `json:"status"`
		Note            string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "水价方案请求参数格式错误")
		return
	}
	code := t48CisClip(in.PlanCode, 48)
	if code == "" {
		code = t48CisNextCode("TP-SZ")
	}
	name := t48CisClip(in.PlanName, 128)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写水价方案名称")
		return
	}
	cat := strings.TrimSpace(in.UserCategory)
	if !t48CisUserCategories[cat] {
		resp.Fail(c, http.StatusBadRequest, "用户性质须为 resident/non_resident/special/public_welfare")
		return
	}
	unit := strings.TrimSpace(in.PeriodUnit)
	if unit == "" {
		unit = "month"
	}
	if unit != "month" && unit != "year" {
		resp.Fail(c, http.StatusBadRequest, "阶梯周期须为 month 或 year")
		return
	}
	if in.Tier1BasePrice <= 0 {
		resp.Fail(c, http.StatusBadRequest, "一阶/基础基本水价须大于 0")
		return
	}
	if in.SewageFeeRate < 0 || in.ResourceFeeRate < 0 {
		resp.Fail(c, http.StatusBadRequest, "代征污水处理费与水资源税不能为负数")
		return
	}
	t2Price := in.Tier2BasePrice
	t3Price := in.Tier3BasePrice
	if cat == "resident" {
		if in.Tier1LimitM3 <= 0 || in.Tier2LimitM3 <= in.Tier1LimitM3 {
			resp.Fail(c, http.StatusBadRequest, "居民阶梯方案须满足 0 < 一阶上限 < 二阶上限")
			return
		}
		if t2Price <= 0 {
			t2Price = t48CisRound2(in.Tier1BasePrice * 1.5)
		}
		if t3Price <= 0 {
			t3Price = t48CisRound2(in.Tier1BasePrice * 3.0)
		}
	} else {
		t2Price = in.Tier1BasePrice
		t3Price = in.Tier1BasePrice
	}
	eff := strings.TrimSpace(in.EffectiveFrom)
	if eff == "" {
		eff = t48CisTodayStr()
	} else if !t48CisValidDate(eff) {
		resp.Fail(c, http.StatusBadRequest, "生效日期格式须为 YYYY-MM-DD")
		return
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "deprecated" {
		resp.Fail(c, http.StatusBadRequest, "方案状态须为 active 或 deprecated")
		return
	}
	var dup int64
	h.DB.Model(&T48CisTariffPlan{}).Where("plan_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "水价方案编码已存在")
		return
	}

	row := T48CisTariffPlan{
		PlanCode:        code,
		PlanName:        name,
		UserCategory:    cat,
		PeriodUnit:      unit,
		Tier1LimitM3:    t48CisRound2(in.Tier1LimitM3),
		Tier2LimitM3:    t48CisRound2(in.Tier2LimitM3),
		Tier1BasePrice:  t48CisRound2(in.Tier1BasePrice),
		Tier2BasePrice:  t48CisRound2(t2Price),
		Tier3BasePrice:  t48CisRound2(t3Price),
		SewageFeeRate:   t48CisRound2(in.SewageFeeRate),
		ResourceFeeRate: t48CisRound2(in.ResourceFeeRate),
		EffectiveFrom:   eff,
		Status:          status,
		Note:            t48CisClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建水价方案失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48CisBillList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T48CisBill{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "账单数据")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if cat := strings.TrimSpace(c.Query("userCategory")); cat != "" {
		q = q.Where("user_category = ?", cat)
	}
	if p := strings.TrimSpace(c.Query("period")); p != "" {
		q = q.Where("bill_period = ?", p)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("bill_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ? OR meter_no LIKE ?", like, like, like, like)
	}
	var all []T48CisBill
	q.Order("overdue_days DESC, id DESC").Find(&all)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  t48CisPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t48CisBillCalculate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		AccountNo    string  `json:"accountNo"`
		CustomerName string  `json:"customerName"`
		PlanCode     string  `json:"planCode"`
		MeterNo      string  `json:"meterNo"`
		Period       string  `json:"period"`
		PrevReading  float64 `json:"prevReading"`
		CurrReading  float64 `json:"currReading"`
		LateFee      float64 `json:"lateFee"`
		DueDate      string  `json:"dueDate"`
		OverdueDays  int     `json:"overdueDays"`
		DryRun       bool    `json:"dryRun"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "账单核算请求参数格式错误")
		return
	}
	if in.CurrReading < in.PrevReading {
		resp.Fail(c, http.StatusBadRequest, "本期抄表止度不得小于上期起度（防止倒表异常直接出账）")
		return
	}
	if in.PrevReading < 0 || in.CurrReading < 0 {
		resp.Fail(c, http.StatusBadRequest, "水表读数不得为负数")
		return
	}
	if in.LateFee < 0 {
		resp.Fail(c, http.StatusBadRequest, "违约金不得为负数")
		return
	}
	planCode := strings.TrimSpace(in.PlanCode)
	if planCode == "" {
		resp.Fail(c, http.StatusBadRequest, "请选择有效的水价方案编码")
		return
	}
	var plan T48CisTariffPlan
	if h.DB.Where("plan_code = ?", planCode).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "未找到指定的水价方案："+planCode)
		return
	}
	if plan.Status != "active" {
		resp.Fail(c, http.StatusBadRequest, "所选水价方案已停用，请选择现行有效方案")
		return
	}

	usage := t48CisRound2(in.CurrReading - in.PrevReading)
	calc := t48CisSplitTariff(plan, usage, in.LateFee)

	if in.DryRun {
		resp.OK(c, gin.H{
			"dryRun":       true,
			"plan":         plan,
			"prevReading":  t48CisRound2(in.PrevReading),
			"currReading":  t48CisRound2(in.CurrReading),
			"calculation":  calc,
		})
		return
	}

	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站/营业片区")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区生成水费账单")
		return
	}
	acctNo := t48CisClip(in.AccountNo, 48)
	custName := t48CisClip(in.CustomerName, 128)
	if acctNo == "" || custName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写供水户号与客户名称")
		return
	}
	period := strings.TrimSpace(in.Period)
	if period == "" {
		period = bizNow().Format("2006-01")
	} else if !t48CisValidPeriod(period) {
		resp.Fail(c, http.StatusBadRequest, "计费账期格式须为 YYYY-MM")
		return
	}
	dueDate := strings.TrimSpace(in.DueDate)
	if dueDate == "" {
		dueDate = bizNow().AddDate(0, 0, 20).Format("2006-01-02")
	} else if !t48CisValidDate(dueDate) {
		resp.Fail(c, http.StatusBadRequest, "缴费截止日格式须为 YYYY-MM-DD")
		return
	}
	overdue := in.OverdueDays
	if overdue < 0 {
		overdue = 0
	}
	status := "unpaid"
	if overdue > 0 && calc.TotalAmount > 0 {
		status = "overdue"
	} else if calc.TotalAmount == 0 {
		status = "paid"
	}
	bill := T48CisBill{
		BillCode:     t48CisNextCode("BL-" + strings.ReplaceAll(period, "-", "")),
		PlantID:      in.PlantID,
		AccountNo:    acctNo,
		CustomerName: custName,
		UserCategory: plan.UserCategory,
		PlanCode:     plan.PlanCode,
		MeterNo:      t48CisClip(in.MeterNo, 48),
		Period:       period,
		PrevReading:  t48CisRound2(in.PrevReading),
		CurrReading:  t48CisRound2(in.CurrReading),
		UsageM3:      calc.UsageM3,
		Tier1M3:      calc.Tier1M3,
		Tier2M3:      calc.Tier2M3,
		Tier3M3:      calc.Tier3M3,
		BaseWaterFee: calc.BaseWaterFee,
		SewageFee:    calc.SewageFee,
		ResourceFee:  calc.ResourceFee,
		LateFee:      calc.LateFee,
		TotalAmount:  calc.TotalAmount,
		PaidAmount:   0,
		UnpaidAmount: calc.TotalAmount,
		DueDate:      dueDate,
		OverdueDays:  overdue,
		Status:       status,
	}
	if err := h.DB.Create(&bill).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生成水费账单失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{bill.PlantID})
	bill.PlantName = pMap[bill.PlantID]
	resp.OK(c, bill)
}

func (h *H) t48CisBillPay(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var bill T48CisBill
	if h.DB.Limit(1).Find(&bill, id); bill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该水费账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站/片区的水费账单")
		return
	}
	var in struct {
		Amount     float64 `json:"amount"`
		PayChannel string  `json:"payChannel"`
		InvoiceNo  string  `json:"invoiceNo"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "缴费核销参数格式错误")
		return
	}
	if bill.Status == "paid" || bill.UnpaidAmount <= 0.009 {
		resp.Fail(c, http.StatusBadRequest, "该账单已全额结清，无需重复缴费")
		return
	}
	amt := t48CisRound2(in.Amount)
	if amt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "缴费金额须大于 0")
		return
	}
	if amt > t48CisRound2(bill.UnpaidAmount)+0.001 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("缴费金额（%.2f 元）超过未收余额（%.2f 元）", amt, bill.UnpaidAmount))
		return
	}
	ch := strings.TrimSpace(in.PayChannel)
	if ch == "" {
		ch = "微信"
	}
	if !t48CisPayChannels[ch] {
		resp.Fail(c, http.StatusBadRequest, "缴费渠道须为 微信/支付宝/银行托收/对公转账/柜面")
		return
	}

	now := bizNow()
	bill.PaidAmount = t48CisRound2(bill.PaidAmount + amt)
	bill.UnpaidAmount = t48CisRound2(bill.TotalAmount - bill.PaidAmount)
	if bill.UnpaidAmount < 0 {
		bill.UnpaidAmount = 0
	}
	bill.PayChannel = ch
	bill.PaidAt = &now
	if bill.UnpaidAmount <= 0.01 {
		bill.UnpaidAmount = 0
		bill.PaidAmount = bill.TotalAmount
		bill.Status = "paid"
		bill.OverdueDays = 0
		if strings.TrimSpace(in.InvoiceNo) != "" {
			bill.InvoiceNo = t48CisClip(in.InvoiceNo, 64)
		} else if bill.InvoiceNo == "" {
			bill.InvoiceNo = t48CisNextCode("FP-SZ")
		}
	} else {
		bill.Status = "partial"
	}
	if err := h.DB.Save(&bill).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新水费账单核销状态失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{bill.PlantID})
	bill.PlantName = pMap[bill.PlantID]
	resp.OK(c, bill)
}

// ---------------------------------------------------------------- 2. 欠费催缴与停复水审批闭环

func (h *H) t48CisShutoffList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T48CisShutoffOrder{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "停复水单")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if cat := strings.TrimSpace(c.Query("userCategory")); cat != "" {
		q = q.Where("user_category = ?", cat)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("order_code LIKE ? OR bill_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ?", like, like, like, like)
	}
	var all []T48CisShutoffOrder
	q.Order("overdue_days DESC, id DESC").Find(&all)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  t48CisPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t48CisShutoffCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID       uint    `json:"plantId"`
		BillID        uint    `json:"billId"`
		BillCode      string  `json:"billCode"`
		NoticeChannel string  `json:"noticeChannel"`
		NoticeSentAt  string  `json:"noticeSentAt"`
		MarkNoticed   *bool   `json:"markNoticed"`
		ApplicantName string  `json:"applicantName"`
		ShutoffReason string  `json:"shutoffReason"`
		ArrearsAmount float64 `json:"arrearsAmount"`
		OverdueDays   *int    `json:"overdueDays"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "停水申请参数格式错误")
		return
	}
	var bill T48CisBill
	if in.BillID > 0 {
		h.DB.Limit(1).Find(&bill, in.BillID)
	} else if bc := strings.TrimSpace(in.BillCode); bc != "" {
		h.DB.Where("bill_code = ?", bc).Limit(1).Find(&bill)
	}
	if bill.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请关联有效的欠费水费账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区发起停水申请")
		return
	}
	if bill.Status == "paid" || bill.UnpaidAmount <= 0.01 {
		resp.Fail(c, http.StatusBadRequest, "关联账单已结清，禁止发起欠费停水单")
		return
	}
	arrears := bill.UnpaidAmount
	if in.ArrearsAmount > 0 {
		arrears = t48CisRound2(in.ArrearsAmount)
	} else if in.ArrearsAmount < 0 {
		resp.Fail(c, http.StatusBadRequest, "欠费金额须大于 0")
		return
	}
	if arrears <= 0 {
		resp.Fail(c, http.StatusBadRequest, "欠费金额须大于 0")
		return
	}
	overdueDays := bill.OverdueDays
	if in.OverdueDays != nil && *in.OverdueDays >= 0 {
		overdueDays = *in.OverdueDays
	}
	noticeChannel := t48CisClip(in.NoticeChannel, 64)
	if noticeChannel == "" {
		noticeChannel = "短信+纸质催告单"
	}
	var noticeSentAt *time.Time
	if s := strings.TrimSpace(in.NoticeSentAt); s != "" {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, bizLoc); err == nil {
			noticeSentAt = &t
		} else if t, err := time.ParseInLocation("2006-01-02", s, bizLoc); err == nil {
			noticeSentAt = &t
		} else if t, err := time.Parse(time.RFC3339, s); err == nil {
			tt := t.In(bizLoc)
			noticeSentAt = &tt
		} else {
			resp.Fail(c, http.StatusBadRequest, "催告发送时间格式错误（支持 YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS）")
			return
		}
	} else if in.MarkNoticed != nil && *in.MarkNoticed {
		now := bizNow()
		noticeSentAt = &now
	}
	applicant := t48CisClip(in.ApplicantName, 64)
	if applicant == "" {
		applicant = t48CisActor(c)
	}
	reason := t48CisClip(in.ShutoffReason, 512)
	if reason == "" {
		reason = fmt.Sprintf("账单 %s 逾期 %d 天未缴（欠费 %.2f 元）", bill.BillCode, overdueDays, arrears)
	}

	order := T48CisShutoffOrder{
		OrderCode:     t48CisNextCode("SO"),
		PlantID:       bill.PlantID,
		BillID:        bill.ID,
		BillCode:      bill.BillCode,
		AccountNo:     bill.AccountNo,
		CustomerName:  bill.CustomerName,
		UserCategory:  bill.UserCategory,
		ArrearsAmount: arrears,
		OverdueDays:   overdueDays,
		NoticeChannel: noticeChannel,
		NoticeSentAt:  noticeSentAt,
		ApplicantName: applicant,
		ShutoffReason: reason,
		Status:        "reminded",
	}
	if err := h.DB.Create(&order).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发起停水申请单失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{order.PlantID})
	order.PlantName = pMap[order.PlantID]
	resp.OK(c, order)
}

func (h *H) t48CisShutoffApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var order T48CisShutoffOrder
	if h.DB.Limit(1).Find(&order, id); order.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该停复水审批单")
		return
	}
	if !bizHasPlant(sc, order.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批其他厂站/片区的停水申请")
		return
	}
	if order.Status != "reminded" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（已催告）状态的停水单允许审批")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		NoticeSentAt string `json:"noticeSentAt"`
	}
	_ = c.ShouldBindJSON(&in)
	if s := strings.TrimSpace(in.NoticeSentAt); s != "" && order.NoticeSentAt == nil {
		if t, err := time.ParseInLocation("2006-01-02", s, bizLoc); err == nil {
			order.NoticeSentAt = &t
		} else if t, err := time.Parse(time.RFC3339, s); err == nil {
			tt := t.In(bizLoc)
			order.NoticeSentAt = &tt
		}
	}
	if order.NoticeSentAt == nil {
		resp.Fail(c, http.StatusBadRequest, "未履行书面/短信催告程序（催告时间为空），严禁审批停水")
		return
	}
	// 核心红线：居民用户必须逾期满 60 天；非居民/特种/公益须逾期满 30 天
	if order.UserCategory == "resident" && order.OverdueDays < 60 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("居民用户停水须逾期满 60 天且完成催告（当前仅逾期 %d 天），触及民生保障红线禁止审批", order.OverdueDays))
		return
	}
	if order.UserCategory != "resident" && order.OverdueDays < 30 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("非居民用户停水须逾期满 30 天且完成催告（当前仅逾期 %d 天），禁止审批", order.OverdueDays))
		return
	}
	approver := t48CisClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(order.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "停水审批人与申请人严禁为同一人，须执行不相容岗位分离")
		return
	}

	now := bizNow()
	order.ApproverName = approver
	order.ApprovedAt = &now
	order.Status = "approved"
	if err := h.DB.Save(&order).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "审批停水申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{order.PlantID})
	order.PlantName = pMap[order.PlantID]
	resp.OK(c, order)
}

func (h *H) t48CisShutoffExecute(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var order T48CisShutoffOrder
	if h.DB.Limit(1).Find(&order, id); order.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该停复水审批单")
		return
	}
	if !bizHasPlant(sc, order.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权执行其他厂站/片区的停水任务")
		return
	}
	if order.Status != "approved" {
		resp.Fail(c, http.StatusBadRequest, "仅已完成审批（approved）的停水单可执行停水")
		return
	}
	var in struct {
		ExecutorName string `json:"executorName"`
	}
	_ = c.ShouldBindJSON(&in)
	executor := t48CisClip(in.ExecutorName, 64)
	if executor == "" {
		executor = t48CisActor(c)
	}

	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		now := bizNow()
		due := now.Add(24 * time.Hour)
		wo = model.WorkOrder{
			Code:     t48CisNextWoCode(),
			PlantID:  order.PlantID,
			OrgPath:  t48CisOrgPath(tx, order.PlantID),
			Type:     "维修",
			Title:    fmt.Sprintf("欠费停水执行：%s（%s）", order.CustomerName, order.AccountNo),
			Content:  fmt.Sprintf("停水单号：%s；关联账单：%s；欠费金额：%.2f 元；逾期：%d 天；催告方式：%s；审批人：%s", order.OrderCode, order.BillCode, order.ArrearsAmount, order.OverdueDays, order.NoticeChannel, order.ApproverName),
			Priority: 2,
			Status:   "pending",
			Assignee: executor,
			Creator:  order.ApproverName,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		order.WorkOrderID = wo.ID
		order.WorkOrderCode = wo.Code
		order.ExecutorName = executor
		order.ShutoffAt = &now
		order.Status = "shutoff"
		return tx.Save(&order).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行停水并生成外勤工单失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{order.PlantID})
	order.PlantName = pMap[order.PlantID]
	resp.OK(c, gin.H{"order": order, "workOrder": wo})
}

func (h *H) t48CisShutoffRestore(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var order T48CisShutoffOrder
	if h.DB.Limit(1).Find(&order, id); order.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该停复水审批单")
		return
	}
	if !bizHasPlant(sc, order.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站/片区的复水业务")
		return
	}
	if order.Status != "shutoff" {
		resp.Fail(c, http.StatusBadRequest, "仅已停水（shutoff）状态的单据可执行复水")
		return
	}
	var in struct {
		RestoreBasis string `json:"restoreBasis"`
	}
	_ = c.ShouldBindJSON(&in)
	basis := t48CisClip(in.RestoreBasis, 255)

	var bill T48CisBill
	if order.BillID > 0 {
		h.DB.Limit(1).Find(&bill, order.BillID)
	}
	billSettled := bill.ID > 0 && (bill.Status == "paid" || bill.UnpaidAmount <= 0.01)
	if !billSettled && basis == "" {
		resp.Fail(c, http.StatusBadRequest, "关联账单尚未结清，复水必须先结清欠费或填写经审批的分期还款协议编号")
		return
	}
	if basis == "" && bill.InvoiceNo != "" {
		basis = "全额结清发票：" + bill.InvoiceNo
	} else if basis == "" {
		basis = "全额结清账单：" + bill.BillCode
	}
	now := bizNow()
	order.RestoreBasis = basis
	order.RestoredAt = &now
	order.Status = "restored"
	if err := h.DB.Save(&order).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "办理复水失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{order.PlantID})
	order.PlantName = pMap[order.PlantID]
	resp.OK(c, order)
}

// ---------------------------------------------------------------- 3. 反窃水与混价稽查

func (h *H) t48CisAuditList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T48CisAuditCase{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "稽查工单")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if tp := strings.TrimSpace(c.Query("caseType")); tp != "" {
		q = q.Where("case_type = ?", tp)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("case_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ? OR evidence_no LIKE ?", like, like, like, like)
	}
	var all []T48CisAuditCase
	q.Order("id DESC").Find(&all)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  t48CisPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t48CisAuditCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID          uint    `json:"plantId"`
		AccountNo        string  `json:"accountNo"`
		CustomerName     string  `json:"customerName"`
		CaseType         string  `json:"caseType"`
		DiscoverChannel  string  `json:"discoverChannel"`
		EvidenceNo       string  `json:"evidenceNo"`
		CalcBasis        string  `json:"calcBasis"`
		RecoveryM3       float64 `json:"recoveryM3"`
		RecoveryYuan     float64 `json:"recoveryYuan"`
		PenaltyYuan      float64 `json:"penaltyYuan"`
		InvestigatorName string  `json:"investigatorName"`
		Status           string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "稽查工单参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站/营业片区")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区登记稽查工单")
		return
	}
	if !t48CisAuditTypes[strings.TrimSpace(in.CaseType)] {
		resp.Fail(c, http.StatusBadRequest, "违章用水类型须为 bypass_pipe/magnet_tamper/meter_reverse/category_misuse/fire_hydrant_theft")
		return
	}
	acct := t48CisClip(in.AccountNo, 48)
	cust := t48CisClip(in.CustomerName, 128)
	if cust == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写涉案户名或现场对象")
		return
	}
	investigator := t48CisClip(in.InvestigatorName, 64)
	if investigator == "" {
		investigator = t48CisActor(c)
	}
	st := strings.TrimSpace(in.Status)
	if st == "" {
		st = "investigating"
	}
	if st != "reported" && st != "investigating" {
		st = "investigating"
	}
	row := T48CisAuditCase{
		CaseCode:         t48CisNextCode("AU"),
		PlantID:          in.PlantID,
		AccountNo:        acct,
		CustomerName:     cust,
		CaseType:         strings.TrimSpace(in.CaseType),
		DiscoverChannel:  t48CisClip(in.DiscoverChannel, 64),
		EvidenceNo:       t48CisClip(in.EvidenceNo, 128),
		CalcBasis:        t48CisClip(in.CalcBasis, 512),
		RecoveryM3:       math.Max(0, t48CisRound2(in.RecoveryM3)),
		RecoveryYuan:     math.Max(0, t48CisRound2(in.RecoveryYuan)),
		PenaltyYuan:      math.Max(0, t48CisRound2(in.PenaltyYuan)),
		InvestigatorName: investigator,
		Status:           st,
	}
	if row.DiscoverChannel == "" {
		row.DiscoverChannel = "DMA 夜间最小流量异常"
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记稽查工单失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48CisAuditConfirm(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var item T48CisAuditCase
	if h.DB.Limit(1).Find(&item, id); item.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该反窃水稽查工单")
		return
	}
	if !bizHasPlant(sc, item.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权复核其他厂站/片区的稽查工单")
		return
	}
	if item.Status != "reported" && item.Status != "investigating" {
		resp.Fail(c, http.StatusBadRequest, "仅线索登记或现场调查中的工单允许确认违章事实")
		return
	}
	var in struct {
		EvidenceNo   string  `json:"evidenceNo"`
		CalcBasis    string  `json:"calcBasis"`
		RecoveryM3   float64 `json:"recoveryM3"`
		RecoveryYuan float64 `json:"recoveryYuan"`
		PenaltyYuan  float64 `json:"penaltyYuan"`
		ReviewerName string  `json:"reviewerName"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "确认违章参数格式错误")
		return
	}
	ev := t48CisClip(in.EvidenceNo, 128)
	if ev == "" {
		ev = item.EvidenceNo
	}
	basis := t48CisClip(in.CalcBasis, 512)
	if basis == "" {
		basis = item.CalcBasis
	}
	m3 := item.RecoveryM3
	if in.RecoveryM3 > 0 {
		m3 = t48CisRound2(in.RecoveryM3)
	}
	yuan := item.RecoveryYuan
	if in.RecoveryYuan > 0 {
		yuan = t48CisRound2(in.RecoveryYuan)
	}
	penalty := item.PenaltyYuan
	if in.PenaltyYuan >= 0 {
		penalty = t48CisRound2(in.PenaltyYuan)
	}
	if ev == "" {
		resp.Fail(c, http.StatusBadRequest, "确认窃水/混价必须填写现场笔录与取证编号")
		return
	}
	if basis == "" {
		resp.Fail(c, http.StatusBadRequest, "确认窃水/混价必须填写追补水量测算依据")
		return
	}
	if m3 <= 0 || yuan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "追补水量与追补水费金额均须大于 0")
		return
	}
	reviewer := t48CisClip(in.ReviewerName, 64)
	if reviewer == "" {
		reviewer = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(reviewer), strings.TrimSpace(item.InvestigatorName)) {
		resp.Fail(c, http.StatusBadRequest, "稽查复核人与调查人严禁为同一人")
		return
	}

	item.EvidenceNo = ev
	item.CalcBasis = basis
	item.RecoveryM3 = m3
	item.RecoveryYuan = yuan
	item.PenaltyYuan = penalty
	item.ReviewerName = reviewer
	item.Status = "confirmed"
	if err := h.DB.Save(&item).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "确认稽查违章事实失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{item.PlantID})
	item.PlantName = pMap[item.PlantID]
	resp.OK(c, item)
}

func (h *H) t48CisAuditRecover(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var item T48CisAuditCase
	if h.DB.Limit(1).Find(&item, id); item.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该反窃水稽查工单")
		return
	}
	if !bizHasPlant(sc, item.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站/片区的追缴记录")
		return
	}
	if item.Status != "confirmed" && item.Status != "recovered" {
		resp.Fail(c, http.StatusBadRequest, "仅已确认违章（confirmed/recovered）的工单可登记追缴")
		return
	}
	var in struct {
		Amount float64 `json:"amount"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "追缴登记参数格式错误")
		return
	}
	amt := t48CisRound2(in.Amount)
	if amt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "实缴追补金额须大于 0")
		return
	}
	item.PaidRecoveryYuan = t48CisRound2(item.PaidRecoveryYuan + amt)
	if item.PaidRecoveryYuan >= item.RecoveryYuan-0.01 {
		item.Status = "recovered"
	}
	if err := h.DB.Save(&item).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新追补收缴金额失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{item.PlantID})
	item.PlantName = pMap[item.PlantID]
	resp.OK(c, item)
}

func (h *H) t48CisAuditClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var item T48CisAuditCase
	if h.DB.Limit(1).Find(&item, id); item.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该反窃水稽查工单")
		return
	}
	if !bizHasPlant(sc, item.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权结案其他厂站/片区的稽查工单")
		return
	}
	if item.Status != "confirmed" && item.Status != "recovered" {
		resp.Fail(c, http.StatusBadRequest, "仅已确认或已追缴的稽查工单允许结案")
		return
	}
	var in struct {
		HandoverLaw bool   `json:"handoverLaw"`
		CloseNote   string `json:"closeNote"`
	}
	_ = c.ShouldBindJSON(&in)
	note := t48CisClip(in.CloseNote, 512)
	handover := in.HandoverLaw || item.HandoverLaw
	paidDone := item.PaidRecoveryYuan >= item.RecoveryYuan-0.01

	if !paidDone && !(handover && note != "") {
		resp.Fail(c, http.StatusBadRequest, "追补水费尚未足额实缴且未移交公安/综合执法（须填写移交说明），禁止结案")
		return
	}
	item.HandoverLaw = handover
	if note != "" {
		item.CloseNote = note
	} else if paidDone && item.CloseNote == "" {
		item.CloseNote = "追补水费已足额实缴到位，完成整改验收结案。"
	}
	item.Status = "closed"
	if err := h.DB.Save(&item).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "稽查工单结案失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{item.PlantID})
	item.PlantName = pMap[item.PlantID]
	resp.OK(c, item)
}

// ---------------------------------------------------------------- 4. JJG 162-2019 贸易结算水表全生命周期

func (h *H) t48CisMeterList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T48CisWaterMeter{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "水表台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if dn := strings.TrimSpace(c.Query("caliberDn")); dn != "" {
		if v, err := strconv.Atoi(dn); err == nil && v > 0 {
			q = q.Where("caliber_dn = ?", v)
		}
	}
	if mt := strings.TrimSpace(c.Query("meterType")); mt != "" {
		q = q.Where("meter_type = ?", mt)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("meter_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ? OR verify_cert_no LIKE ? OR install_addr LIKE ?", like, like, like, like, like)
	}
	var all []T48CisWaterMeter
	q.Order("next_due_date ASC, id DESC").Find(&all)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	today := t48CisTodayStr()
	if strings.TrimSpace(c.Query("warnOnly")) == "1" {
		filtered := make([]T48CisWaterMeter, 0, len(all))
		for _, m := range all {
			if m.Status == "scrapped" {
				continue
			}
			d, ok := t48CisDaysUntil(m.NextDueDate, today)
			if m.Status == "due_rotate" || t48CisIsMeterOverdue(m.NextDueDate, today) || (ok && d <= 90) {
				filtered = append(filtered, m)
			}
		}
		all = filtered
	}
	// 排序时将超期未报废优先提前，方便运营核查
	sort.SliceStable(all, func(i, j int) bool {
		oi := all[i].Status != "scrapped" && (all[i].Status == "due_rotate" || t48CisIsMeterOverdue(all[i].NextDueDate, today))
		oj := all[j].Status != "scrapped" && (all[j].Status == "due_rotate" || t48CisIsMeterOverdue(all[j].NextDueDate, today))
		if oi != oj {
			return oi
		}
		return all[i].NextDueDate < all[j].NextDueDate
	})
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
	}
	resp.OK(c, gin.H{
		"list":  t48CisPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t48CisMeterCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		MeterCode      string  `json:"meterCode"`
		PlantID        uint    `json:"plantId"`
		AccountNo      string  `json:"accountNo"`
		CustomerName   string  `json:"customerName"`
		CaliberDn      int     `json:"caliberDn"`
		MeterType      string  `json:"meterType"`
		Manufacturer   string  `json:"manufacturer"`
		VerifyCertNo   string  `json:"verifyCertNo"`
		LastVerifyDate string  `json:"lastVerifyDate"`
		TotalVolumeM3  float64 `json:"totalVolumeM3"`
		InstallAddr    string  `json:"installAddr"`
		LastReading    float64 `json:"lastReading"`
		Note           string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "水表登记参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站/营业片区")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区登记水表")
		return
	}
	if !t48CisCalibers[in.CaliberDn] {
		resp.Fail(c, http.StatusBadRequest, "水表口径须为 15/20/25/40/50/80/100/150/200 mm")
		return
	}
	mt := strings.TrimSpace(in.MeterType)
	if !t48CisMeterTypes[mt] {
		resp.Fail(c, http.StatusBadRequest, "水表类型须为 mechanical_wet/mechanical_dry/nb_ultrasonic/electromagnetic")
		return
	}
	code := t48CisClip(in.MeterCode, 48)
	if code == "" {
		code = fmt.Sprintf("WM-DN%d-%s", in.CaliberDn, bizNow().Format("20060102150405"))
	}
	var dup int64
	h.DB.Model(&T48CisWaterMeter{}).Where("meter_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "表号已存在")
		return
	}
	lastVerify := strings.TrimSpace(in.LastVerifyDate)
	if lastVerify != "" && !t48CisValidDate(lastVerify) {
		resp.Fail(c, http.StatusBadRequest, "检定日期格式须为 YYYY-MM-DD")
		return
	}
	cycle := t48CisCycleYears(in.CaliberDn)
	nextDue := ""
	if lastVerify != "" {
		nextDue = t48CisCalcNextDue(lastVerify, cycle)
	}
	status := "in_stock"
	if nextDue != "" && t48CisIsMeterOverdue(nextDue, t48CisTodayStr()) {
		status = "due_rotate"
	}
	row := T48CisWaterMeter{
		MeterCode:      code,
		PlantID:        in.PlantID,
		AccountNo:      t48CisClip(in.AccountNo, 48),
		CustomerName:   t48CisClip(in.CustomerName, 128),
		CaliberDn:      in.CaliberDn,
		MeterType:      mt,
		Manufacturer:   t48CisClip(in.Manufacturer, 128),
		VerifyCertNo:   t48CisClip(in.VerifyCertNo, 64),
		LastVerifyDate: lastVerify,
		CycleYears:     cycle,
		NextDueDate:    nextDue,
		TotalVolumeM3:  math.Max(0, t48CisRound2(in.TotalVolumeM3)),
		InstallAddr:    t48CisClip(in.InstallAddr, 255),
		Status:         status,
		LastReading:    math.Max(0, t48CisRound2(in.LastReading)),
		Note:           t48CisClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "水表登记入库失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48CisMeterInstall(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var meter T48CisWaterMeter
	if h.DB.Limit(1).Find(&meter, id); meter.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该水表档案")
		return
	}
	if !bizHasPlant(sc, meter.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站/片区的水表")
		return
	}
	if meter.Status == "scrapped" {
		resp.Fail(c, http.StatusBadRequest, "已报废轮换的水表严禁重新装表使用")
		return
	}
	// 核心强检红线：缺首检/周检证书号或已超强检有效期，禁止装入贸易结算现场
	if strings.TrimSpace(meter.VerifyCertNo) == "" {
		resp.Fail(c, http.StatusBadRequest, "该水表缺少强检合格证书号（JJG 162-2019），严禁装入贸易结算现场")
		return
	}
	today := t48CisTodayStr()
	if t48CisIsMeterOverdue(meter.NextDueDate, today) {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("该水表已超过强检有效期（到期日 %s），严禁将超期未强检水表装入贸易结算现场", meter.NextDueDate))
		return
	}
	var in struct {
		AccountNo    string  `json:"accountNo"`
		CustomerName string  `json:"customerName"`
		InstallAddr  string  `json:"installAddr"`
		LastReading  float64 `json:"lastReading"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "装表参数格式错误")
		return
	}
	acct := t48CisClip(in.AccountNo, 48)
	cust := t48CisClip(in.CustomerName, 128)
	if acct == "" || cust == "" {
		resp.Fail(c, http.StatusBadRequest, "装表必须填写绑定户号与客户名称")
		return
	}
	if in.LastReading < 0 {
		resp.Fail(c, http.StatusBadRequest, "装表起度不得为负数")
		return
	}
	meter.AccountNo = acct
	meter.CustomerName = cust
	if addr := t48CisClip(in.InstallAddr, 255); addr != "" {
		meter.InstallAddr = addr
	}
	meter.LastReading = t48CisRound2(in.LastReading)
	meter.Status = "installed"
	if err := h.DB.Save(&meter).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "装表状态更新失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	meter.PlantName = pMap[meter.PlantID]
	resp.OK(c, meter)
}

func (h *H) t48CisMeterVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var meter T48CisWaterMeter
	if h.DB.Limit(1).Find(&meter, id); meter.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该水表档案")
		return
	}
	if !bizHasPlant(sc, meter.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权检定其他厂站/片区的水表")
		return
	}
	if meter.Status == "scrapped" {
		resp.Fail(c, http.StatusBadRequest, "已报废轮换水表无法再次登记强检换证")
		return
	}
	var in struct {
		VerifyCertNo   string `json:"verifyCertNo"`
		LastVerifyDate string `json:"lastVerifyDate"`
		Note           string `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "强检复检参数格式错误")
		return
	}
	certNo := t48CisClip(in.VerifyCertNo, 64)
	if certNo == "" {
		resp.Fail(c, http.StatusBadRequest, "强检复检必须填写新检定合格证书号")
		return
	}
	vDate := strings.TrimSpace(in.LastVerifyDate)
	if vDate == "" {
		vDate = t48CisTodayStr()
	} else if !t48CisValidDate(vDate) {
		resp.Fail(c, http.StatusBadRequest, "检定日期格式须为 YYYY-MM-DD")
		return
	}
	cycle := t48CisCycleYears(meter.CaliberDn)
	nextDue := t48CisCalcNextDue(vDate, cycle)
	meter.VerifyCertNo = certNo
	meter.LastVerifyDate = vDate
	meter.CycleYears = cycle
	meter.NextDueDate = nextDue
	if n := t48CisClip(in.Note, 512); n != "" {
		meter.Note = n
	}
	if meter.Status == "due_rotate" && !t48CisIsMeterOverdue(nextDue, t48CisTodayStr()) {
		if strings.TrimSpace(meter.AccountNo) != "" {
			meter.Status = "installed"
		} else {
			meter.Status = "in_stock"
		}
	}
	if err := h.DB.Save(&meter).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新强检证书与到期日失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	meter.PlantName = pMap[meter.PlantID]
	resp.OK(c, meter)
}

func (h *H) t48CisMeterRotate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var meter T48CisWaterMeter
	if h.DB.Limit(1).Find(&meter, id); meter.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到待轮换的水表")
		return
	}
	if !bizHasPlant(sc, meter.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权轮换其他厂站/片区的水表")
		return
	}
	if meter.Status != "installed" && meter.Status != "due_rotate" && meter.Status != "rotating" {
		resp.Fail(c, http.StatusBadRequest, "仅在用、到期或轮换中的水表允许执行轮换报废")
		return
	}
	var in struct {
		OldEndReading float64 `json:"oldEndReading"`
		NewMeterCode  string  `json:"newMeterCode"`
		Note          string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "到期轮换参数格式错误")
		return
	}
	if in.OldEndReading < meter.LastReading {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("旧表拆表止度（%.2f）不得小于上次抄见底度（%.2f）", in.OldEndReading, meter.LastReading))
		return
	}
	newCode := t48CisClip(in.NewMeterCode, 48)
	if newCode == "" {
		resp.Fail(c, http.StatusBadRequest, "到期轮换必须填写替换新表号")
		return
	}
	if strings.EqualFold(newCode, meter.MeterCode) {
		resp.Fail(c, http.StatusBadRequest, "替换新表号不得与旧表号相同")
		return
	}

	var newMeter T48CisWaterMeter
	h.DB.Where("meter_code = ?", newCode).Limit(1).Find(&newMeter)
	if newMeter.ID > 0 {
		if !bizHasPlant(sc, newMeter.PlantID) {
			resp.Fail(c, http.StatusForbidden, "替换新表不属于当前有权限的厂站/片区")
			return
		}
		if newMeter.Status == "scrapped" {
			resp.Fail(c, http.StatusBadRequest, "替换新表已报废，严禁用于到期轮换")
			return
		}
		if strings.TrimSpace(newMeter.VerifyCertNo) == "" || t48CisIsMeterOverdue(newMeter.NextDueDate, t48CisTodayStr()) {
			resp.Fail(c, http.StatusBadRequest, "替换新表缺少有效强检证书或已超期，禁止换装")
			return
		}
	}

	delta := t48CisRound2(in.OldEndReading - meter.LastReading)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		meter.LastReading = t48CisRound2(in.OldEndReading)
		meter.TotalVolumeM3 = t48CisRound2(meter.TotalVolumeM3 + delta)
		meter.ReplacedByCode = newCode
		meter.Status = "scrapped"
		if n := t48CisClip(in.Note, 512); n != "" {
			meter.Note = n
		}
		if err := tx.Save(&meter).Error; err != nil {
			return err
		}
		if newMeter.ID > 0 {
			newMeter.AccountNo = meter.AccountNo
			newMeter.CustomerName = meter.CustomerName
			newMeter.InstallAddr = meter.InstallAddr
			newMeter.Status = "installed"
			return tx.Save(&newMeter).Error
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行到期水表轮换失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	meter.PlantName = pMap[meter.PlantID]
	resp.OK(c, gin.H{"oldMeter": meter, "newMeter": newMeter})
}

// ---------------------------------------------------------------- 幂等演示数据（含严格空库守卫）

// PolishT48CisMeterDemoData 幂等写入苏州/江南水务集团营销营业、反窃水与 JJG 162 表务业务数据；
// 空库守卫：db == nil、无 plants 表或 plants 为空时直接 return nil，绝不执行 AutoMigrate 或写入任何记录。
func PolishT48CisMeterDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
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
		&T48CisTariffPlan{},
		&T48CisBill{},
		&T48CisShutoffOrder{},
		&T48CisAuditCase{},
		&T48CisWaterMeter{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}

	now := bizNow()
	tNoticeOld := now.AddDate(0, 0, -18)
	tNoticeMid := now.AddDate(0, 0, -9)
	tApprove1 := now.AddDate(0, 0, -6)
	tShut1 := now.AddDate(0, 0, -5)
	tRestore1 := now.AddDate(0, 0, -1)
	tPaid1 := now.AddDate(0, 0, -12)
	tPaid2 := now.AddDate(0, 0, -7)
	dueNext := now.AddDate(0, 0, 15).Format("2006-01-02")
	duePast20 := now.AddDate(0, 0, -20).Format("2006-01-02")
	duePast42 := now.AddDate(0, 0, -42).Format("2006-01-02")
	duePast76 := now.AddDate(0, 0, -76).Format("2006-01-02")

	// 计算表务真实 JJG 162 到期日期
	verPast6y := now.AddDate(-6, -2, -10).Format("2006-01-02")
	verSoon6y := now.AddDate(-5, -10, -5).Format("2006-01-02")
	verOk6y := now.AddDate(-2, 0, -14).Format("2006-01-02")
	verPast4y := now.AddDate(-4, -1, -8).Format("2006-01-02")
	verSoon4y := now.AddDate(-3, -10, -2).Format("2006-01-02")
	verOk2y := now.AddDate(-1, -1, -12).Format("2006-01-02")
	verNew := now.AddDate(0, -1, -3).Format("2006-01-02")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 发改委标准阶梯水价方案（苏州/江南水务口径）
		tariffs := []T48CisTariffPlan{
			{
				PlanCode: "TP-SZ-2026-RES", PlanName: "苏州市居民生活用水三阶梯水价（月度口径）",
				UserCategory: "resident", PeriodUnit: "month",
				Tier1LimitM3: 18, Tier2LimitM3: 25,
				Tier1BasePrice: 2.15, Tier2BasePrice: 3.23, Tier3BasePrice: 6.45,
				SewageFeeRate: 1.45, ResourceFeeRate: 0.20,
				EffectiveFrom: "2026-01-01", Status: "active",
				Note: "一二三阶梯按 1:1.5:3 仅对基本水价累进；代征污水处理费 1.45 元/m³ 与水资源税 0.20 元/m³ 按总水量统一计收。",
			},
			{
				PlanCode: "TP-SZ-2026-NRS", PlanName: "苏州市非居民经营及工业用水单一水价",
				UserCategory: "non_resident", PeriodUnit: "month",
				Tier1LimitM3: 0, Tier2LimitM3: 0,
				Tier1BasePrice: 2.85, Tier2BasePrice: 2.85, Tier3BasePrice: 2.85,
				SewageFeeRate: 1.85, ResourceFeeRate: 0.20,
				EffectiveFrom: "2026-01-01", Status: "active",
				Note: "适用于工商企业、商业综合体及写字楼，基本水价叠加代征污水处理费与水资源税。",
			},
			{
				PlanCode: "TP-SZ-2026-SPC", PlanName: "苏州市特种行业用水水价（洗车/洗浴/高耗水）",
				UserCategory: "special", PeriodUnit: "month",
				Tier1LimitM3: 0, Tier2LimitM3: 0,
				Tier1BasePrice: 5.10, Tier2BasePrice: 5.10, Tier3BasePrice: 5.10,
				SewageFeeRate: 2.15, ResourceFeeRate: 0.20,
				EffectiveFrom: "2026-01-01", Status: "active",
				Note: "依据发改委城镇供水价格管理办法，特种行业实行差别化高水价。",
			},
			{
				PlanCode: "TP-SZ-2026-PUB", PlanName: "苏州市学校、养老院及公益医疗机构优惠水价",
				UserCategory: "public_welfare", PeriodUnit: "month",
				Tier1LimitM3: 0, Tier2LimitM3: 0,
				Tier1BasePrice: 2.30, Tier2BasePrice: 2.30, Tier3BasePrice: 2.30,
				SewageFeeRate: 1.45, ResourceFeeRate: 0.20,
				EffectiveFrom: "2026-01-01", Status: "active",
				Note: "执行居民一阶水价上浮统筹标准，落实教育医疗公益保障政策。",
			},
		}
		for _, tPlan := range tariffs {
			var cnt int64
			if err := tx.Model(&T48CisTariffPlan{}).Where("plan_code = ?", tPlan.PlanCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&tPlan).Error; err != nil {
					return err
				}
			}
		}

		// 2. 水费核算账单与收缴台账
		b1Calc := t48CisSplitTariff(tariffs[0], 32, 0) // 居民三阶梯全覆盖
		b2Calc := t48CisSplitTariff(tariffs[1], 1850, 0)
		b3Calc := t48CisSplitTariff(tariffs[1], 920, 46.5)
		b4Calc := t48CisSplitTariff(tariffs[0], 29, 12.8)
		b5Calc := t48CisSplitTariff(tariffs[3], 640, 0)
		b6Calc := t48CisSplitTariff(tariffs[2], 310, 0)

		bills := []T48CisBill{
			{
				BillCode: "BL-202611-0001", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100238", CustomerName: "姑苏区沧浪新城小区总表",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN20-20240511",
				Period: "2026-11", PrevReading: 1240, CurrReading: 1272,
				UsageM3: b1Calc.UsageM3, Tier1M3: b1Calc.Tier1M3, Tier2M3: b1Calc.Tier2M3, Tier3M3: b1Calc.Tier3M3,
				BaseWaterFee: b1Calc.BaseWaterFee, SewageFee: b1Calc.SewageFee, ResourceFee: b1Calc.ResourceFee,
				LateFee: 0, TotalAmount: b1Calc.TotalAmount, PaidAmount: b1Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "微信", InvoiceNo: "FP-SZ-202611-8012", PaidAt: &tPaid1,
			},
			{
				BillCode: "BL-202611-0002", PlantID: pAt(0).ID,
				AccountNo: "KH-YQ-208841", CustomerName: "苏州工业园区精工电子有限公司",
				UserCategory: "non_resident", PlanCode: "TP-SZ-2026-NRS", MeterNo: "WM-DN100-20251008",
				Period: "2026-11", PrevReading: 42100, CurrReading: 43950,
				UsageM3: b2Calc.UsageM3, Tier1M3: b2Calc.Tier1M3, Tier2M3: b2Calc.Tier2M3, Tier3M3: b2Calc.Tier3M3,
				BaseWaterFee: b2Calc.BaseWaterFee, SewageFee: b2Calc.SewageFee, ResourceFee: b2Calc.ResourceFee,
				LateFee: 0, TotalAmount: b2Calc.TotalAmount, PaidAmount: b2Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "对公转账", InvoiceNo: "FP-SZ-202611-8026", PaidAt: &tPaid2,
			},
			{
				BillCode: "BL-202610-0018", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-305612", CustomerName: "平江路印象城商业综合体",
				UserCategory: "non_resident", PlanCode: "TP-SZ-2026-NRS", MeterNo: "WM-DN80-20220315",
				Period: "2026-10", PrevReading: 19380, CurrReading: 20300,
				UsageM3: b3Calc.UsageM3, Tier1M3: b3Calc.Tier1M3, Tier2M3: b3Calc.Tier2M3, Tier3M3: b3Calc.Tier3M3,
				BaseWaterFee: b3Calc.BaseWaterFee, SewageFee: b3Calc.SewageFee, ResourceFee: b3Calc.ResourceFee,
				LateFee: 46.5, TotalAmount: b3Calc.TotalAmount, PaidAmount: 1500, UnpaidAmount: t48CisRound2(b3Calc.TotalAmount - 1500),
				DueDate: duePast42, OverdueDays: 42, Status: "overdue", PayChannel: "银行托收",
			},
			{
				BillCode: "BL-202609-0045", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-114902", CustomerName: "吴门桥街道南园新村 12 幢 302 室",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN20-20200418",
				Period: "2026-09", PrevReading: 816, CurrReading: 845,
				UsageM3: b4Calc.UsageM3, Tier1M3: b4Calc.Tier1M3, Tier2M3: b4Calc.Tier2M3, Tier3M3: b4Calc.Tier3M3,
				BaseWaterFee: b4Calc.BaseWaterFee, SewageFee: b4Calc.SewageFee, ResourceFee: b4Calc.ResourceFee,
				LateFee: 12.8, TotalAmount: b4Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b4Calc.TotalAmount,
				DueDate: duePast76, OverdueDays: 76, Status: "overdue",
			},
			{
				BillCode: "BL-202611-0009", PlantID: pAt(2).ID,
				AccountNo: "KH-YY-401205", CustomerName: "苏州市立医院东区",
				UserCategory: "public_welfare", PlanCode: "TP-SZ-2026-PUB", MeterNo: "WM-DN100-20250920",
				Period: "2026-11", PrevReading: 31200, CurrReading: 31840,
				UsageM3: b5Calc.UsageM3, Tier1M3: b5Calc.Tier1M3, Tier2M3: b5Calc.Tier2M3, Tier3M3: b5Calc.Tier3M3,
				BaseWaterFee: b5Calc.BaseWaterFee, SewageFee: b5Calc.SewageFee, ResourceFee: b5Calc.ResourceFee,
				LateFee: 0, TotalAmount: b5Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b5Calc.TotalAmount,
				DueDate: dueNext, OverdueDays: 0, Status: "unpaid",
			},
			{
				BillCode: "BL-202610-0033", PlantID: pAt(1).ID,
				AccountNo: "KH-TZ-502871", CustomerName: "姑苏区友新路洁顺汽车精洗中心",
				UserCategory: "special", PlanCode: "TP-SZ-2026-SPC", MeterNo: "WM-DN40-20221104",
				Period: "2026-10", PrevReading: 6510, CurrReading: 6820,
				UsageM3: b6Calc.UsageM3, Tier1M3: b6Calc.Tier1M3, Tier2M3: b6Calc.Tier2M3, Tier3M3: b6Calc.Tier3M3,
				BaseWaterFee: b6Calc.BaseWaterFee, SewageFee: b6Calc.SewageFee, ResourceFee: b6Calc.ResourceFee,
				LateFee: 0, TotalAmount: b6Calc.TotalAmount, PaidAmount: 800, UnpaidAmount: t48CisRound2(b6Calc.TotalAmount - 800),
				DueDate: duePast20, OverdueDays: 20, Status: "partial", PayChannel: "支付宝",
			},
		}
		billMap := map[string]T48CisBill{}
		for _, b := range bills {
			var existing T48CisBill
			tx.Where("bill_code = ?", b.BillCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&b).Error; err != nil {
					return err
				}
				billMap[b.BillCode] = b
			} else {
				billMap[b.BillCode] = existing
			}
		}

		// 3. 欠费催缴与停复水审批闭环单
		resBill := billMap["BL-202609-0045"]
		comBill := billMap["BL-202610-0018"]
		spcBill := billMap["BL-202610-0033"]
		shutoffs := []T48CisShutoffOrder{
			{
				OrderCode: "SO-202612-001", PlantID: resBill.PlantID,
				BillID: resBill.ID, BillCode: resBill.BillCode,
				AccountNo: resBill.AccountNo, CustomerName: resBill.CustomerName,
				UserCategory: "resident", ArrearsAmount: resBill.UnpaidAmount, OverdueDays: 76,
				NoticeChannel: "短信+纸质催告单", NoticeSentAt: &tNoticeOld,
				ApplicantName: "顾明诚", ShutoffReason: "居民户逾期 76 天未缴费，已完成两次入户张贴与短信催告。",
				Status: "reminded",
			},
			{
				OrderCode: "SO-202612-002", PlantID: comBill.PlantID,
				BillID: comBill.ID, BillCode: comBill.BillCode,
				AccountNo: comBill.AccountNo, CustomerName: comBill.CustomerName,
				UserCategory: "non_resident", ArrearsAmount: comBill.UnpaidAmount, OverdueDays: 42,
				NoticeChannel: "EMS 函告", NoticeSentAt: &tNoticeMid,
				ApplicantName: "顾明诚", ApproverName: "沈佳宁", ExecutorName: "陆文博",
				ShutoffReason: "商业综合体部分付款后余款逾期 42 天，已下发 EMS 律师函催告。",
				Status: "approved", ApprovedAt: &tApprove1,
			},
			{
				OrderCode: "SO-202611-009", PlantID: spcBill.PlantID,
				BillID: spcBill.ID, BillCode: spcBill.BillCode,
				AccountNo: spcBill.AccountNo, CustomerName: spcBill.CustomerName,
				UserCategory: "special", ArrearsAmount: 1511.50, OverdueDays: 38,
				NoticeChannel: "电话告知+纸质催告单", NoticeSentAt: &tNoticeOld,
				ApplicantName: "周建平", ApproverName: "沈佳宁", ExecutorName: "陆文博",
				ShutoffReason: "特种行业欠费逾期超 30 天，经审批执行限流关阀后达成还款协议复水。",
				RestoreBasis: "分期协议：FQ-SZ-202612-018",
				Status: "restored", ApprovedAt: &tApprove1, ShutoffAt: &tShut1, RestoredAt: &tRestore1,
			},
		}
		for _, so := range shutoffs {
			var cnt int64
			if err := tx.Model(&T48CisShutoffOrder{}).Where("order_code = ?", so.OrderCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&so).Error; err != nil {
					return err
				}
			}
		}

		// 4. 反窃水与混价稽查工单
		audits := []T48CisAuditCase{
			{
				CaseCode: "AU-202612-001", PlantID: pAt(1).ID,
				AccountNo: "KH-WX-601182", CustomerName: "吴中区木渎镇金鼎汽修厂",
				CaseType: "bypass_pipe", DiscoverChannel: "DMA 夜间最小流量异常",
				EvidenceNo: "EV-JC-202612-0104", CalcBasis: "DN25 旁通管流速法测算（日均 4.2m³ × 90 天）",
				RecoveryM3: 378, RecoveryYuan: 1852.20, PenaltyYuan: 5556.60, PaidRecoveryYuan: 1852.20,
				InvestigatorName: "营销稽查一组", ReviewerName: "沈佳宁",
				Status: "recovered",
			},
			{
				CaseCode: "AU-202612-002", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-218940", CustomerName: "十全街南林巷私营足浴馆",
				CaseType: "category_misuse", DiscoverChannel: "AI 抄表突降",
				EvidenceNo: "EV-JC-202612-0118", CalcBasis: "居民转特种行业混价差额法（近 6 个月累计 520m³）",
				RecoveryM3: 520, RecoveryYuan: 2340.00, PenaltyYuan: 1200.00, PaidRecoveryYuan: 0,
				InvestigatorName: "陈致远", ReviewerName: "沈佳宁",
				Status: "confirmed",
			},
			{
				CaseCode: "AU-202612-003", PlantID: pAt(2).ID,
				AccountNo: "KH-XQ-704512", CustomerName: "高新区枫桥街道顺丰物流园北侧消火栓",
				CaseType: "fire_hydrant_theft", DiscoverChannel: "群众举报",
				EvidenceNo: "EV-JC-202612-0126", CalcBasis: "执法记录仪与槽罐车容积核算法（12 车 × 10m³）",
				RecoveryM3: 120, RecoveryYuan: 894.00, PenaltyYuan: 3000.00, PaidRecoveryYuan: 0,
				HandoverLaw: true, InvestigatorName: "营销稽查一组", ReviewerName: "钱慧敏",
				Status: "closed", CloseNote: "已整理取证影像与笔录移交高新区综合行政执法局立案处理（移交回执 ZFJ-2026-089）。",
			},
			{
				CaseCode: "AU-202612-004", PlantID: pAt(1).ID,
				AccountNo: "KH-YQ-309128", CustomerName: "相城区黄桥街道某塑胶加工作坊",
				CaseType: "magnet_tamper", DiscoverChannel: "日常巡检",
				EvidenceNo: "", CalcBasis: "",
				RecoveryM3: 0, RecoveryYuan: 0, PenaltyYuan: 0, PaidRecoveryYuan: 0,
				InvestigatorName: "孙志华", Status: "investigating",
			},
		}
		for _, au := range audits {
			var cnt int64
			if err := tx.Model(&T48CisAuditCase{}).Where("case_code = ?", au.CaseCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&au).Error; err != nil {
					return err
				}
			}
		}

		// 5. JJG 162-2019 贸易结算水表全生命周期台账
		meters := []T48CisWaterMeter{
			{
				MeterCode: "WM-DN20-20200418", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-114902", CustomerName: "吴门桥街道南园新村 12 幢 302 室",
				CaliberDn: 20, MeterType: "mechanical_wet", Manufacturer: "宁波水表（集团）",
				VerifyCertNo: "JJG-SZ-2020-1142", LastVerifyDate: verPast6y,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verPast6y, 6),
				TotalVolumeM3: 1842.6, InstallAddr: "南园新村 12 幢楼梯间表箱",
				Status: "due_rotate", LastReading: 845,
				Note: "DN20 小口径满 6 年强检到期，已纳入下周轮换计划。",
			},
			{
				MeterCode: "WM-DN20-20210112", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100912", CustomerName: "沧浪街道桂花新村 6 幢 101 室",
				CaliberDn: 20, MeterType: "nb_ultrasonic", Manufacturer: "苏州自来水计量设备",
				VerifyCertNo: "JJG-SZ-2021-0388", LastVerifyDate: verSoon6y,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verSoon6y, 6),
				TotalVolumeM3: 1320.4, InstallAddr: "桂花新村 6 幢单元水表井",
				Status: "installed", LastReading: 618,
				Note: "距 6 年到期不足 90 天，预警提前安排周检轮换。",
			},
			{
				MeterCode: "WM-DN20-20240511", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100238", CustomerName: "姑苏区沧浪新城小区总表",
				CaliberDn: 20, MeterType: "nb_ultrasonic", Manufacturer: "三川智慧科技",
				VerifyCertNo: "JJG-SZ-2024-2216", LastVerifyDate: verOk6y,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verOk6y, 6),
				TotalVolumeM3: 1272.0, InstallAddr: "沧浪新城东门表井",
				Status: "installed", LastReading: 1272,
			},
			{
				MeterCode: "WM-DN40-20221104", PlantID: pAt(1).ID,
				AccountNo: "KH-TZ-502871", CustomerName: "姑苏区友新路洁顺汽车精洗中心",
				CaliberDn: 40, MeterType: "mechanical_dry", Manufacturer: "杭州竞达电子",
				VerifyCertNo: "JJG-SZ-2022-4190", LastVerifyDate: verPast4y,
				CycleYears: 4, NextDueDate: t48CisCalcNextDue(verPast4y, 4),
				TotalVolumeM3: 6820.0, InstallAddr: "友新路 108 号门面北侧",
				Status: "due_rotate", LastReading: 6820,
				Note: "DN40 口径满 4 年强检到期，待换装新检定合格表。",
			},
			{
				MeterCode: "WM-DN50-20230208", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-305619", CustomerName: "平江路文创园 B 座副表",
				CaliberDn: 50, MeterType: "nb_ultrasonic", Manufacturer: "威胜信息",
				VerifyCertNo: "JJG-SZ-2023-0851", LastVerifyDate: verSoon4y,
				CycleYears: 4, NextDueDate: t48CisCalcNextDue(verSoon4y, 4),
				TotalVolumeM3: 11240.5, InstallAddr: "平江路 68 号地下泵房",
				Status: "installed", LastReading: 11240.5,
			},
			{
				MeterCode: "WM-DN100-20251008", PlantID: pAt(0).ID,
				AccountNo: "KH-YQ-208841", CustomerName: "苏州工业园区精工电子有限公司",
				CaliberDn: 100, MeterType: "electromagnetic", Manufacturer: "上海光华仪表",
				VerifyCertNo: "JJG-SZ-2025-6012", LastVerifyDate: verOk2y,
				CycleYears: 2, NextDueDate: t48CisCalcNextDue(verOk2y, 2),
				TotalVolumeM3: 43950.0, InstallAddr: "园区金鸡湖大道 218 号进水管井",
				Status: "installed", LastReading: 43950,
			},
			{
				MeterCode: "WM-DN20-20261115", PlantID: pAt(0).ID,
				AccountNo: "", CustomerName: "",
				CaliberDn: 20, MeterType: "nb_ultrasonic", Manufacturer: "宁波水表（集团）",
				VerifyCertNo: "JJG-SZ-2026-9015", LastVerifyDate: verNew,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verNew, 6),
				TotalVolumeM3: 0, InstallAddr: "姑苏表务中心一号库房",
				Status: "in_stock", LastReading: 0,
				Note: "新首检合格备表，可供到期轮换领用。",
			},
			{
				MeterCode: "WM-DN40-20261122", PlantID: pAt(1).ID,
				AccountNo: "", CustomerName: "",
				CaliberDn: 40, MeterType: "electromagnetic", Manufacturer: "三川智慧科技",
				VerifyCertNo: "JJG-SZ-2026-9088", LastVerifyDate: verNew,
				CycleYears: 4, NextDueDate: t48CisCalcNextDue(verNew, 4),
				TotalVolumeM3: 0, InstallAddr: "城南营业所计量备件库",
				Status: "in_stock", LastReading: 0,
			},
		}
		for _, m := range meters {
			var cnt int64
			if err := tx.Model(&T48CisWaterMeter{}).Where("meter_code = ?", m.MeterCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&m).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
