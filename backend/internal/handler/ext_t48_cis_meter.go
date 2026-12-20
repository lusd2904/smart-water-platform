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

	"swplatform/internal/httputil"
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
	BillCode      string     `gorm:"column:bill_code;size:48;uniqueIndex" json:"billCode"`
	PlantID       uint       `gorm:"column:plant_id;index" json:"plantId"`
	AccountNo     string     `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName  string     `gorm:"column:customer_name;size:128" json:"customerName"`
	UserCategory  string     `gorm:"column:user_category;size:24;index" json:"userCategory"`
	PlanCode      string     `gorm:"column:plan_code;size:48;index" json:"planCode"`
	MeterNo       string     `gorm:"column:meter_no;size:48" json:"meterNo"`
	Period        string     `gorm:"column:bill_period;size:7;index" json:"period"` // YYYY-MM
	PrevReading   float64    `gorm:"column:prev_reading" json:"prevReading"`
	CurrReading   float64    `gorm:"column:curr_reading" json:"currReading"`
	UsageM3       float64    `gorm:"column:usage_m3" json:"usageM3"`
	Tier1M3       float64    `gorm:"column:tier1_m3" json:"tier1M3"`
	Tier2M3       float64    `gorm:"column:tier2_m3" json:"tier2M3"`
	Tier3M3       float64    `gorm:"column:tier3_m3" json:"tier3M3"`
	BaseWaterFee  float64    `gorm:"column:base_water_fee" json:"baseWaterFee"`
	SewageFee     float64    `gorm:"column:sewage_fee" json:"sewageFee"`
	ResourceFee   float64    `gorm:"column:resource_fee" json:"resourceFee"`
	LateFee       float64    `gorm:"column:late_fee" json:"lateFee"`
	TotalAmount   float64    `gorm:"column:total_amount" json:"totalAmount"`
	PaidAmount    float64    `gorm:"column:paid_amount" json:"paidAmount"`
	UnpaidAmount  float64    `gorm:"column:unpaid_amount" json:"unpaidAmount"`
	DueDate       string     `gorm:"column:due_date;size:10" json:"dueDate"`
	OverdueDays   int        `gorm:"column:overdue_days" json:"overdueDays"`
	Status        string     `gorm:"column:status;size:16;index" json:"status"` // unpaid|partial|paid|overdue
	PayChannel    string     `gorm:"column:pay_channel;size:32" json:"payChannel"`
	InvoiceNo     string     `gorm:"column:invoice_no;size:64" json:"invoiceNo"`
	PaidAt        *time.Time `gorm:"column:paid_at" json:"paidAt"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
	PopExpandedM3 float64    `gorm:"-" json:"popExpandedM3,omitempty"`
	PopPeople     int        `gorm:"-" json:"popPeople,omitempty"`
	PopAppCode    string     `gorm:"-" json:"popAppCode,omitempty"`
	PopExpandNote string     `gorm:"-" json:"popExpandNote,omitempty"`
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

// T49CisHouseholdPop 居民合表户/多人口阶梯基数扩容核定台账
// 发改委政策：标准 4 口之家，第 5 口起每增 1 人月增 5m³ 一二阶梯水量上限。
type T49CisHouseholdPop struct {
	model.Base
	AppCode         string  `gorm:"column:app_code;size:48;uniqueIndex" json:"appCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	AccountNo       string  `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName    string  `gorm:"column:customer_name;size:128" json:"customerName"`
	PopulationCount int     `gorm:"column:population_count" json:"populationCount"`
	ExtraPeople     int     `gorm:"column:extra_people" json:"extraPeople"`
	ExtraM3PerMonth float64 `gorm:"column:extra_m3_per_month" json:"extraM3PerMonth"`
	IdProofVoucher  string  `gorm:"column:id_proof_voucher;size:128" json:"idProofVoucher"`
	ValidFrom       string  `gorm:"column:valid_from;size:10" json:"validFrom"`
	ValidUntil      string  `gorm:"column:valid_until;size:10" json:"validUntil"`
	ApplicantName   string  `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName    string  `gorm:"column:approver_name;size:64" json:"approverName"`
	Status          string  `gorm:"column:status;size:16;index" json:"status"` // submitted|approved|expired|rejected
	Note            string  `gorm:"column:note;size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49CisHouseholdPop) TableName() string { return "t49_cis_household_pops" }

// T49CisBillAdjustment 水费账单冲红、错抄更正与表后暗漏减免退补审批单
type T49CisBillAdjustment struct {
	model.Base
	AdjCode       string     `gorm:"column:adj_code;size:48;uniqueIndex" json:"adjCode"`
	PlantID       uint       `gorm:"column:plant_id;index" json:"plantId"`
	BillID        uint       `gorm:"column:bill_id;index" json:"billId"`
	BillCode      string     `gorm:"column:bill_code;size:48;index" json:"billCode"`
	AccountNo     string     `gorm:"column:account_no;size:48;index" json:"accountNo"`
	CustomerName  string     `gorm:"column:customer_name;size:128" json:"customerName"`
	AdjType       string     `gorm:"column:adj_type;size:24;index" json:"adjType"` // credit_reduce|debit_supplement|leak_waiver|red_reverse
	AdjustAmount  float64    `gorm:"column:adjust_amount" json:"adjustAmount"`     // 统一存正数金额，按 adjType 判定增减方向
	ReasonDetail  string     `gorm:"column:reason_detail;size:512" json:"reasonDetail"`
	EvidenceNo    string     `gorm:"column:evidence_no;size:128" json:"evidenceNo"`
	ApplicantName string     `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName  string     `gorm:"column:approver_name;size:64" json:"approverName"`
	Status        string     `gorm:"column:status;size:16;index" json:"status"` // submitted|approved|rejected
	ApprovedAt    *time.Time `gorm:"column:approved_at" json:"approvedAt"`
	ReviewNote    string     `gorm:"column:review_note;size:512" json:"reviewNote"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

func (T49CisBillAdjustment) TableName() string { return "t49_cis_bill_adjustments" }

// T49CisMeterVerifyLog JJG 162-2019 饮用冷水水表三流量点（Q1/Q2/Q3）示值误差检定明细子表
type T49CisMeterVerifyLog struct {
	model.Base
	VerifyCode     string  `gorm:"column:verify_code;size:48;uniqueIndex" json:"verifyCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	MeterID        uint    `gorm:"column:meter_id;index" json:"meterId"`
	MeterCode      string  `gorm:"column:meter_code;size:48;index" json:"meterCode"`
	CaliberDn      int     `gorm:"column:caliber_dn" json:"caliberDn"`
	VerifyDate     string  `gorm:"column:verify_date;size:10;index" json:"verifyDate"`
	VerifyOrg      string  `gorm:"column:verify_org;size:128" json:"verifyOrg"`
	CertNo         string  `gorm:"column:cert_no;size:64" json:"certNo"`
	SealNo         string  `gorm:"column:seal_no;size:64" json:"sealNo"`
	Q1ErrPct       float64 `gorm:"column:q1_err_pct" json:"q1ErrPct"` // 限值 ±5.0%
	Q2ErrPct       float64 `gorm:"column:q2_err_pct" json:"q2ErrPct"` // 限值 ±2.0%
	Q3ErrPct       float64 `gorm:"column:q3_err_pct" json:"q3ErrPct"` // 限值 ±2.0%
	PressureTestOk bool    `gorm:"column:pressure_test_ok" json:"pressureTestOk"`
	Qualified      bool    `gorm:"column:qualified;index" json:"qualified"`
	InspectorName  string  `gorm:"column:inspector_name;size:64" json:"inspectorName"`
	Conclusion     string  `gorm:"column:conclusion;size:512" json:"conclusion"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49CisMeterVerifyLog) TableName() string { return "t49_cis_meter_verify_logs" }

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

	t48CisAdjTypes = map[string]bool{
		"credit_reduce":    true,
		"debit_supplement": true,
		"leak_waiver":      true,
		"red_reverse":      true,
	}
)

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
	UsageM3               float64 `json:"usageM3"`
	Tier1M3               float64 `json:"tier1M3"`
	Tier2M3               float64 `json:"tier2M3"`
	Tier3M3               float64 `json:"tier3M3"`
	BaseWaterFee          float64 `json:"baseWaterFee"`
	SewageFee             float64 `json:"sewageFee"`
	ResourceFee           float64 `json:"resourceFee"`
	LateFee               float64 `json:"lateFee"`
	TotalAmount           float64 `json:"totalAmount"`
	PopExpandedM3         float64 `json:"popExpandedM3"`
	PopPeople             int     `json:"popPeople,omitempty"`
	PopAppCode            string  `json:"popAppCode,omitempty"`
	PopExpandNote         string  `json:"popExpandNote,omitempty"`
	EffectiveTier1LimitM3 float64 `json:"effectiveTier1LimitM3,omitempty"`
	EffectiveTier2LimitM3 float64 `json:"effectiveTier2LimitM3,omitempty"`
}

func t48CisFindActivePop(db *gorm.DB, accountNo, periodOrDate string) *T49CisHouseholdPop {
	acct := strings.TrimSpace(accountNo)
	if db == nil || acct == "" || !db.Migrator().HasTable(&T49CisHouseholdPop{}) {
		return nil
	}
	ref := strings.TrimSpace(periodOrDate)
	if len(ref) == 7 && t48CisValidPeriod(ref) {
		ref = ref + "-15"
	} else if !t48CisValidDate(ref) {
		ref = t48CisTodayStr()
	}
	var pop T49CisHouseholdPop
	db.Where("account_no = ? AND status = ? AND valid_from <= ? AND valid_until >= ?", acct, "approved", ref, ref).
		Order("id DESC").Limit(1).Find(&pop)
	if pop.ID == 0 {
		return nil
	}
	return &pop
}

func t48CisJjgEvaluate(q1, q2, q3 float64, pressureOk bool) (bool, string) {
	issues := make([]string, 0, 4)
	if math.Abs(q1) > 5.0+1e-9 {
		issues = append(issues, fmt.Sprintf("Q1 最小流量误差 %.2f%% 超出 ±5.0%% 限值", q1))
	}
	if math.Abs(q2) > 2.0+1e-9 {
		issues = append(issues, fmt.Sprintf("Q2 分界流量误差 %.2f%% 超出 ±2.0%% 限值", q2))
	}
	if math.Abs(q3) > 2.0+1e-9 {
		issues = append(issues, fmt.Sprintf("Q3 常用流量误差 %.2f%% 超出 ±2.0%% 限值", q3))
	}
	if !pressureOk {
		issues = append(issues, "1.6MPa 15min 密封耐压试验不合格")
	}
	if len(issues) == 0 {
		return true, "Q1/Q2/Q3 三流量点示值误差及 1.6MPa 密封耐压试验均符合 JJG 162-2019 要求，准予出具强检合格证并装表使用。"
	}
	return false, "不合格：" + strings.Join(issues, "；") + "；严禁装入贸易结算现场！"
}

func t48CisSplitTariffWithPop(plan T48CisTariffPlan, usage, lateFee float64, pop *T49CisHouseholdPop) t48CisCalcResult {
	effPlan := plan
	var expanded float64
	var popPeople int
	var popCode, popNote string
	if plan.UserCategory == "resident" && pop != nil && pop.ExtraM3PerMonth > 0 {
		expanded = httputil.Round2(pop.ExtraM3PerMonth)
		popPeople = pop.PopulationCount
		popCode = pop.AppCode
		effPlan.Tier1LimitM3 = httputil.Round2(plan.Tier1LimitM3 + expanded)
		effPlan.Tier2LimitM3 = httputil.Round2(plan.Tier2LimitM3 + expanded)
		popNote = fmt.Sprintf("多人口扩容已生效（核定 %d 口之家，申请单 %s）：一阶上限 %.1f→%.1f m³，二阶上限 %.1f→%.1f m³（各扩容 +%.1f m³/月）",
			pop.PopulationCount, pop.AppCode, plan.Tier1LimitM3, effPlan.Tier1LimitM3, plan.Tier2LimitM3, effPlan.Tier2LimitM3, expanded)
	}
	res := t48CisSplitTariff(effPlan, usage, lateFee)
	res.PopExpandedM3 = expanded
	res.PopPeople = popPeople
	res.PopAppCode = popCode
	res.PopExpandNote = popNote
	if plan.UserCategory == "resident" {
		res.EffectiveTier1LimitM3 = effPlan.Tier1LimitM3
		res.EffectiveTier2LimitM3 = effPlan.Tier2LimitM3
	}
	return res
}

func t48CisSplitTariff(plan T48CisTariffPlan, usage, lateFee float64) t48CisCalcResult {
	u := math.Max(0, httputil.Round2(usage))
	lf := math.Max(0, httputil.Round2(lateFee))
	var t1, t2, t3, baseFee float64
	if plan.UserCategory == "resident" && plan.Tier1LimitM3 > 0 && plan.Tier2LimitM3 >= plan.Tier1LimitM3 {
		t1 = math.Min(u, plan.Tier1LimitM3)
		if u > plan.Tier1LimitM3 {
			t2 = math.Min(u-plan.Tier1LimitM3, plan.Tier2LimitM3-plan.Tier1LimitM3)
		}
		if u > plan.Tier2LimitM3 {
			t3 = u - plan.Tier2LimitM3
		}
		baseFee = httputil.Round2(t1*plan.Tier1BasePrice + t2*plan.Tier2BasePrice + t3*plan.Tier3BasePrice)
	} else {
		t1 = u
		t2 = 0
		t3 = 0
		baseFee = httputil.Round2(u * plan.Tier1BasePrice)
	}
	t1 = httputil.Round2(t1)
	t2 = httputil.Round2(t2)
	t3 = httputil.Round2(t3)
	sewageFee := httputil.Round2(u * plan.SewageFeeRate)
	resourceFee := httputil.Round2(u * plan.ResourceFeeRate)
	total := httputil.Round2(baseFee + sewageFee + resourceFee + lf)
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
			&T49CisHouseholdPop{},
			&T49CisBillAdjustment{},
			&T49CisMeterVerifyLog{},
		); err != nil {
			fmt.Println("t48cis automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT48CisMeterDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t48-cis", h.bizAudit(), h.bizLoad(), bizMenuGuard("cis"))
	needWrite := bizNeedAny("public.appeal.handle", "public.appeal.visit", "finance.edit")
	needApprove := bizNeedAny("finance.approve", "public.appeal.visit", "public.appeal.handle")

	// 总览
	bizR(g, "GET", "/overview", "营销营业与表务总览", h.t48CisOverview)
	bizR(g, "GET", "/cis-accounts", "查询营业户档选户列表", h.t48CisAccountOptions)

	// 1. 水价方案与账单
	bizR(g, "GET", "/tariffs", "查询阶梯水价方案", h.t48CisTariffList)
	bizR(g, "POST", "/tariffs", "新建阶梯水价方案", needWrite, h.t48CisTariffCreate)
	bizR(g, "GET", "/bills", "查询水费核算账单", h.t48CisBillList)
	bizR(g, "GET", "/bills/:id/detail", "查询账单全景详情与电子通知单", h.t48CisBillDetail)
	bizR(g, "POST", "/bills/calculate", "试算或生成阶梯水费账单", needWrite, h.t48CisBillCalculate)
	bizR(g, "POST", "/bills/batch-generate", "月度一键批量生成账单", needWrite, h.t48CisBillBatchGenerate)
	bizR(g, "POST", "/bills/:id/pay", "水费账单缴费核销", needWrite, h.t48CisBillPay)

	// 1b. 多人口/合表户阶梯扩容核定
	bizR(g, "GET", "/pop-expansions", "查询多人口阶梯扩容台账", h.t48CisPopList)
	bizR(g, "POST", "/pop-expansions", "申报多人口阶梯扩容", needWrite, h.t48CisPopCreate)
	bizR(g, "POST", "/pop-expansions/:id/approve", "核准多人口阶梯扩容", needApprove, h.t48CisPopApprove)
	bizR(g, "POST", "/pop-expansions/:id/reject", "驳回多人口阶梯扩容", needApprove, h.t48CisPopReject)

	// 1c. 水费账单冲红、退补与暗漏减免审批
	bizR(g, "GET", "/bill-adjustments", "查询账单冲红退补审批单", h.t48CisAdjList)
	bizR(g, "POST", "/bill-adjustments", "发起账单冲红退补申请", needWrite, h.t48CisAdjCreate)
	bizR(g, "POST", "/bill-adjustments/:id/approve", "审批账单冲红退补并调账", needApprove, h.t48CisAdjApprove)
	bizR(g, "POST", "/bill-adjustments/:id/reject", "驳回账单冲红退补申请", needApprove, h.t48CisAdjReject)

	// 2. 欠费催缴与停复水审批闭环
	bizR(g, "GET", "/shutoffs", "查询停复水审批单", h.t48CisShutoffList)
	bizR(g, "POST", "/shutoffs", "发起欠费停水申请单", needWrite, h.t48CisShutoffCreate)
	bizR(g, "POST", "/shutoffs/:id/approve", "审批停水申请", needApprove, h.t48CisShutoffApprove)
	bizR(g, "POST", "/shutoffs/:id/execute-shutoff", "执行停水并派发外勤工单", needWrite, h.t48CisShutoffExecute)
	bizR(g, "POST", "/shutoffs/:id/restore", "核验复水申请", needWrite, h.t48CisShutoffRestore)

	// 3. 反窃水与用水性质稽查
	bizR(g, "GET", "/audit-cases", "查询反窃水稽查工单", h.t48CisAuditList)
	bizR(g, "GET", "/audit-cases/:id/detail", "查询稽查工单详情与追补算式", h.t48CisAuditDetail)
	bizR(g, "POST", "/audit-cases", "登记反窃水稽查工单", needWrite, h.t48CisAuditCreate)
	bizR(g, "POST", "/audit-cases/:id/confirm", "复核确认窃水/混价事实", needApprove, h.t48CisAuditConfirm)
	bizR(g, "POST", "/audit-cases/:id/recover", "登记追补水费实缴", needWrite, h.t48CisAuditRecover)
	bizR(g, "POST", "/audit-cases/:id/close", "稽查工单结案归档", needApprove, h.t48CisAuditClose)

	// 4. JJG 162-2019 贸易结算水表全生命周期与三流量点检定
	bizR(g, "GET", "/meters", "查询贸易结算水表台账", h.t48CisMeterList)
	bizR(g, "GET", "/meters/:id/detail", "查询水表全生命周期详情与检定履历", h.t48CisMeterDetail)
	bizR(g, "POST", "/meters", "登记水表入库台账", needWrite, h.t48CisMeterCreate)
	bizR(g, "POST", "/meters/:id/install", "水表强检校验装表", needWrite, h.t48CisMeterInstall)
	bizR(g, "POST", "/meters/:id/verify", "水表强检复检换证", needWrite, h.t48CisMeterVerify)
	bizR(g, "POST", "/meters/:id/rotate", "到期水表轮换报废", needWrite, h.t48CisMeterRotate)
	bizR(g, "GET", "/meter-verifies", "查询 JJG 162 三流量点检定明细", h.t48CisVerifyList)
	bizR(g, "POST", "/meter-verifies", "登记 JJG 162 三流量点检定", needWrite, h.t48CisVerifyCreate)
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
		collectionRate = httputil.Round2(totalPaid / totalReceivable * 100)
	}
	for _, cs := range catStats {
		cs["receivable"] = httputil.Round2(cs["receivable"])
		cs["paid"] = httputil.Round2(cs["paid"])
		cs["unpaid"] = httputil.Round2(cs["unpaid"])
		cs["usageM3"] = httputil.Round2(cs["usageM3"])
	}

	// 近 3 个账期应收/实收/收缴率趋势
	monthAgg := map[string]struct {
		receivable float64
		paid       float64
		unpaid     float64
		count      int
	}{}
	for _, b := range bills {
		p := strings.TrimSpace(b.Period)
		if p == "" {
			continue
		}
		acc := monthAgg[p]
		acc.receivable += b.TotalAmount
		acc.paid += b.PaidAmount
		acc.unpaid += b.UnpaidAmount
		acc.count++
		monthAgg[p] = acc
	}
	monthKeys := make([]string, 0, len(monthAgg))
	for k := range monthAgg {
		monthKeys = append(monthKeys, k)
	}
	sort.Strings(monthKeys)
	if len(monthKeys) > 3 {
		monthKeys = monthKeys[len(monthKeys)-3:]
	}
	monthlyTrend := make([]gin.H, 0, len(monthKeys))
	for _, mk := range monthKeys {
		acc := monthAgg[mk]
		var rate any
		if acc.receivable > 0 {
			rate = httputil.Round2(acc.paid / acc.receivable * 100)
		}
		monthlyTrend = append(monthlyTrend, gin.H{
			"period":            mk,
			"receivable":        httputil.Round2(acc.receivable),
			"paid":              httputil.Round2(acc.paid),
			"unpaid":            httputil.Round2(math.Max(0, acc.unpaid)),
			"collectionRatePct": rate,
			"billCount":         acc.count,
		})
	}

	// 多人口扩容核定数 & 待审冲红退补数
	var popApprovedCount, pendingAdjCount int64
	if h.DB.Migrator().HasTable(&T49CisHouseholdPop{}) {
		pq := h.DB.Model(&T49CisHouseholdPop{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "approved")
		if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
			if v, err := strconv.ParseUint(pid, 10, 32); err == nil {
				pq = pq.Where("plant_id = ?", v)
			}
		}
		pq.Count(&popApprovedCount)
	}
	if h.DB.Migrator().HasTable(&T49CisBillAdjustment{}) {
		adq := h.DB.Model(&T49CisBillAdjustment{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "submitted")
		if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
			if v, err := strconv.ParseUint(pid, 10, 32); err == nil {
				adq = adq.Where("plant_id = ?", v)
			}
		}
		adq.Count(&pendingAdjCount)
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
		auditByType[a.CaseType]["recoveryM3"] = httputil.Round2(auditByType[a.CaseType]["recoveryM3"] + a.RecoveryM3)
		auditByType[a.CaseType]["recoveryYuan"] = httputil.Round2(auditByType[a.CaseType]["recoveryYuan"] + a.RecoveryYuan)
		auditByType[a.CaseType]["paidYuan"] = httputil.Round2(auditByType[a.CaseType]["paidYuan"] + a.PaidRecoveryYuan)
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

	// JJG 162 三流量点检定合格率
	var verifyTotal, verifyPassed, verifyFailed int
	var jjgPassRate any
	if h.DB.Migrator().HasTable(&T49CisMeterVerifyLog{}) {
		vq := h.DB.Model(&T49CisMeterVerifyLog{}).Where("plant_id IN ?", sc.PlantIDs)
		if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
			if v, err := strconv.ParseUint(pid, 10, 32); err == nil {
				vq = vq.Where("plant_id = ?", v)
			}
		}
		var vlogs []T49CisMeterVerifyLog
		vq.Find(&vlogs)
		verifyTotal = len(vlogs)
		for _, vl := range vlogs {
			if vl.Qualified {
				verifyPassed++
			} else {
				verifyFailed++
			}
		}
		if verifyTotal > 0 {
			jjgPassRate = httputil.Round2(float64(verifyPassed) / float64(verifyTotal) * 100)
		}
	}

	resp.OK(c, gin.H{
		"monthlyTrend":     monthlyTrend,
		"popApprovedCount": popApprovedCount,
		"pendingAdjCount":  pendingAdjCount,
		"jjgPassRatePct":   jjgPassRate,
		"billing": gin.H{
			"totalBills":        len(bills),
			"paidBills":         paidCount,
			"overdueBills":      overdueCount,
			"totalReceivable":   httputil.Round2(totalReceivable),
			"totalPaid":         httputil.Round2(totalPaid),
			"totalUnpaid":       httputil.Round2(math.Max(0, totalReceivable-totalPaid)),
			"totalOverdue":      httputil.Round2(totalOverdue),
			"collectionRatePct": collectionRate,
			"byCategory":        catStats,
			"monthlyTrend":      monthlyTrend,
			"popApprovedCount":  popApprovedCount,
			"pendingAdjCount":   pendingAdjCount,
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
			"recoveryM3":       httputil.Round2(auditRecoveryM3),
			"recoveryYuan":     httputil.Round2(auditRecoveryYuan),
			"penaltyYuan":      httputil.Round2(auditPenaltyYuan),
			"paidRecoveryYuan": httputil.Round2(auditPaidRecovery),
			"byType":           auditByType,
		},
		"meter": gin.H{
			"total":          len(meters),
			"inStock":        meterInStock,
			"installed":      meterInstalled,
			"overdue":        meterOverdue,
			"dueSoon90":      meterDueSoon90,
			"scrapped":       meterScrapped,
			"byCaliber":      caliberDist,
			"byStatus":       statusDist,
			"verifyTotal":    verifyTotal,
			"verifyPassed":   verifyPassed,
			"verifyFailed":   verifyFailed,
			"jjgPassRatePct": jjgPassRate,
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
			t2Price = httputil.Round2(in.Tier1BasePrice * 1.5)
		}
		if t3Price <= 0 {
			t3Price = httputil.Round2(in.Tier1BasePrice * 3.0)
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
		Tier1LimitM3:    httputil.Round2(in.Tier1LimitM3),
		Tier2LimitM3:    httputil.Round2(in.Tier2LimitM3),
		Tier1BasePrice:  httputil.Round2(in.Tier1BasePrice),
		Tier2BasePrice:  httputil.Round2(t2Price),
		Tier3BasePrice:  httputil.Round2(t3Price),
		SewageFeeRate:   httputil.Round2(in.SewageFeeRate),
		ResourceFeeRate: httputil.Round2(in.ResourceFeeRate),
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
		if all[i].UserCategory == "resident" {
			if pop := t48CisFindActivePop(h.DB, all[i].AccountNo, all[i].Period); pop != nil {
				all[i].PopExpandedM3 = pop.ExtraM3PerMonth
				all[i].PopPeople = pop.PopulationCount
				all[i].PopAppCode = pop.AppCode
			}
		}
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

	periodForCalc := strings.TrimSpace(in.Period)
	if periodForCalc == "" {
		periodForCalc = bizNow().Format("2006-01")
	}
	var activePop *T49CisHouseholdPop
	if plan.UserCategory == "resident" && strings.TrimSpace(in.AccountNo) != "" {
		activePop = t48CisFindActivePop(h.DB, in.AccountNo, periodForCalc)
	}
	usage := httputil.Round2(in.CurrReading - in.PrevReading)
	calc := t48CisSplitTariffWithPop(plan, usage, in.LateFee, activePop)

	if in.DryRun {
		resp.OK(c, gin.H{
			"dryRun":        true,
			"plan":          plan,
			"prevReading":   httputil.Round2(in.PrevReading),
			"currReading":   httputil.Round2(in.CurrReading),
			"calculation":   calc,
			"popExpansion":  activePop,
			"popExpandedM3": calc.PopExpandedM3,
			"popExpandNote": calc.PopExpandNote,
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
		PrevReading:  httputil.Round2(in.PrevReading),
		CurrReading:  httputil.Round2(in.CurrReading),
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
	bill.PopExpandedM3 = calc.PopExpandedM3
	bill.PopPeople = calc.PopPeople
	bill.PopAppCode = calc.PopAppCode
	bill.PopExpandNote = calc.PopExpandNote
	resp.OK(c, bill)
}

// t48CisBillDetail 账单全景详情与电子水费通知单/收据打印字段
func (h *H) t48CisBillDetail(c *gin.Context) {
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
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站/片区的账单详情")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{bill.PlantID})
	bill.PlantName = pMap[bill.PlantID]

	var plan T48CisTariffPlan
	h.DB.Where("plan_code = ?", bill.PlanCode).Limit(1).Find(&plan)

	var pop *T49CisHouseholdPop
	effT1 := plan.Tier1LimitM3
	effT2 := plan.Tier2LimitM3
	var popExpandNote string
	var popExpandedM3 float64
	if bill.UserCategory == "resident" {
		pop = t48CisFindActivePop(h.DB, bill.AccountNo, bill.Period)
		if pop != nil {
			popExpandedM3 = pop.ExtraM3PerMonth
			effT1 = httputil.Round2(plan.Tier1LimitM3 + pop.ExtraM3PerMonth)
			effT2 = httputil.Round2(plan.Tier2LimitM3 + pop.ExtraM3PerMonth)
			popExpandNote = fmt.Sprintf("核定 %d 口之家（%s），一二阶梯月基数各扩容 +%.1f m³（一阶上限 %.1f m³ / 二阶上限 %.1f m³）",
				pop.PopulationCount, pop.AppCode, pop.ExtraM3PerMonth, effT1, effT2)
			bill.PopExpandedM3 = popExpandedM3
			bill.PopPeople = pop.PopulationCount
			bill.PopAppCode = pop.AppCode
			bill.PopExpandNote = popExpandNote
		}
	}

	var adjustments []T49CisBillAdjustment
	if h.DB.Migrator().HasTable(&T49CisBillAdjustment{}) {
		h.DB.Where("bill_id = ?", bill.ID).Order("id DESC").Find(&adjustments)
		for i := range adjustments {
			adjustments[i].PlantName = pMap[adjustments[i].PlantID]
		}
	}
	var shutoffs []T48CisShutoffOrder
	h.DB.Where("bill_id = ?", bill.ID).Order("id DESC").Find(&shutoffs)
	for i := range shutoffs {
		shutoffs[i].PlantName = pMap[shutoffs[i].PlantID]
	}

	tierBreakdown := []gin.H{
		{
			"tier":     "第一阶梯",
			"usageM3":  bill.Tier1M3,
			"price":    plan.Tier1BasePrice,
			"subtotal": httputil.Round2(bill.Tier1M3 * plan.Tier1BasePrice),
			"limitM3":  effT1,
		},
	}
	if bill.UserCategory == "resident" {
		tierBreakdown = append(tierBreakdown,
			gin.H{
				"tier":     "第二阶梯",
				"usageM3":  bill.Tier2M3,
				"price":    plan.Tier2BasePrice,
				"subtotal": httputil.Round2(bill.Tier2M3 * plan.Tier2BasePrice),
				"limitM3":  effT2,
			},
			gin.H{
				"tier":     "第三阶梯",
				"usageM3":  bill.Tier3M3,
				"price":    plan.Tier3BasePrice,
				"subtotal": httputil.Round2(bill.Tier3M3 * plan.Tier3BasePrice),
				"limitM3":  0,
			},
		)
	}

	docTitle := "苏州水务集团电子水费通知单"
	if bill.Status == "paid" {
		docTitle = "苏州水务集团电子水费专用收据"
	}
	receipt := gin.H{
		"title":         docTitle,
		"noticeNo":      "NT-" + bill.BillCode,
		"issuer":        bill.PlantName + "营业大厅",
		"issuedAt":      bizNow().Format("2006-01-02 15:04"),
		"invoiceNo":     bill.InvoiceNo,
		"payAdvice":     "请于缴费截止日前通过微信/支付宝/银行托收/柜面完成缴费，逾期将按日计收违约金。",
		"tierBreakdown": tierBreakdown,
		"sewageFeeRate": plan.SewageFeeRate,
		"resourceRate":  plan.ResourceFeeRate,
	}

	resp.OK(c, gin.H{
		"bill":                  bill,
		"plan":                  plan,
		"popExpansion":          pop,
		"popExpandedM3":         popExpandedM3,
		"popExpandNote":         popExpandNote,
		"effectiveTier1LimitM3": effT1,
		"effectiveTier2LimitM3": effT2,
		"adjustments":           adjustments,
		"shutoffs":              shutoffs,
		"receipt":               receipt,
	})
}

// t48CisBillBatchGenerate 按账期与厂站幂等批量生成月度抄表账单
func (h *H) t48CisBillBatchGenerate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Period  string `json:"period"`
		PlantID uint   `json:"plantId"`
		DueDate string `json:"dueDate"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "批量出账请求参数格式错误")
		return
	}
	period := strings.TrimSpace(in.Period)
	if period == "" {
		period = bizNow().Format("2006-01")
	}
	if !t48CisValidPeriod(period) {
		resp.Fail(c, http.StatusBadRequest, "批量出账账期格式须为 YYYY-MM")
		return
	}
	targetPlants := sc.PlantIDs
	if in.PlantID > 0 {
		if !bizHasPlant(sc, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区批量出账")
			return
		}
		targetPlants = []uint{in.PlantID}
	}
	dueDate := strings.TrimSpace(in.DueDate)
	if dueDate == "" {
		dueDate = bizNow().AddDate(0, 0, 20).Format("2006-01-02")
	} else if !t48CisValidDate(dueDate) {
		resp.Fail(c, http.StatusBadRequest, "缴费截止日格式须为 YYYY-MM-DD")
		return
	}

	var plans []T48CisTariffPlan
	h.DB.Where("status = ?", "active").Find(&plans)
	planByCat := map[string]T48CisTariffPlan{}
	for _, p := range plans {
		if _, ok := planByCat[p.UserCategory]; !ok {
			planByCat[p.UserCategory] = p
		}
	}
	if _, ok := planByCat["resident"]; !ok {
		resp.Fail(c, http.StatusBadRequest, "缺少现行有效的居民水价方案，无法批量出账")
		return
	}

	type batchAcct struct {
		accountNo    string
		customerName string
		category     string
		meterNo      string
		prevReading  float64
		usage        float64
	}
	roster := []batchAcct{
		{"KH-GS-100238", "姑苏区沧浪新城小区总表", "resident", "WM-DN20-20240511", 1272, 26},
		{"KH-GS-100912", "沧浪街道桂花新村 6 幢 101 室", "resident", "WM-DN20-20210112", 618, 34},
		{"KH-GS-114902", "吴门桥街道南园新村 12 幢 302 室", "resident", "WM-DN20-20200418", 845, 22},
		{"KH-GS-126508", "双塔街道觅渡桥合表户 4 幢 202 室", "resident", "WM-DN25-20230618", 940, 38},
		{"KH-YQ-208841", "苏州工业园区精工电子有限公司", "non_resident", "WM-DN100-20251008", 43950, 1780},
		{"KH-PJ-305612", "平江路印象城商业综合体", "non_resident", "WM-DN80-20220315", 20300, 960},
		{"KH-TZ-502871", "姑苏区友新路洁顺汽车精洗中心", "special", "WM-DN40-20221104", 6820, 295},
		{"KH-YY-401205", "苏州市立医院东区", "public_welfare", "WM-DN100-20250920", 31840, 620},
	}

	var createdCount, skippedCount int
	var totalReceivable float64
	createdBills := make([]T48CisBill, 0)
	pMap := t48CisPlantMap(h.DB, targetPlants)
	periodTag := strings.ReplaceAll(period, "-", "")

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, pid := range targetPlants {
			for idx, ac := range roster {
				// 仅在首站或按户号归属校验存在性，避免同一账期跨站重复写入同一户号
				var dup int64
				tx.Model(&T48CisBill{}).
					Where("plant_id = ? AND account_no = ? AND bill_period = ?", pid, ac.accountNo, period).
					Count(&dup)
				if dup > 0 {
					skippedCount++
					continue
				}
				plan, ok := planByCat[ac.category]
				if !ok {
					plan = planByCat["resident"]
				}
				pop := t48CisFindActivePop(tx, ac.accountNo, period)
				calc := t48CisSplitTariffWithPop(plan, ac.usage, 0, pop)
				code := fmt.Sprintf("BL-%s-B%d%02d", periodTag, pid, idx+1)
				var codeDup int64
				tx.Model(&T48CisBill{}).Where("bill_code = ?", code).Count(&codeDup)
				if codeDup > 0 {
					code = t48CisNextCode("BL-" + periodTag)
				}
				bill := T48CisBill{
					BillCode:     code,
					PlantID:      pid,
					AccountNo:    ac.accountNo,
					CustomerName: ac.customerName,
					UserCategory: plan.UserCategory,
					PlanCode:     plan.PlanCode,
					MeterNo:      ac.meterNo,
					Period:       period,
					PrevReading:  httputil.Round2(ac.prevReading),
					CurrReading:  httputil.Round2(ac.prevReading + ac.usage),
					UsageM3:      calc.UsageM3,
					Tier1M3:      calc.Tier1M3,
					Tier2M3:      calc.Tier2M3,
					Tier3M3:      calc.Tier3M3,
					BaseWaterFee: calc.BaseWaterFee,
					SewageFee:    calc.SewageFee,
					ResourceFee:  calc.ResourceFee,
					LateFee:      0,
					TotalAmount:  calc.TotalAmount,
					PaidAmount:   0,
					UnpaidAmount: calc.TotalAmount,
					DueDate:      dueDate,
					OverdueDays:  0,
					Status:       "unpaid",
				}
				if err := tx.Create(&bill).Error; err != nil {
					return err
				}
				bill.PlantName = pMap[pid]
				bill.PopExpandedM3 = calc.PopExpandedM3
				bill.PopPeople = calc.PopPeople
				bill.PopAppCode = calc.PopAppCode
				createdBills = append(createdBills, bill)
				createdCount++
				totalReceivable += bill.TotalAmount
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "批量生成月度账单失败")
		return
	}
	resp.OK(c, gin.H{
		"period":          period,
		"createdCount":    createdCount,
		"skippedCount":    skippedCount,
		"totalReceivable": httputil.Round2(totalReceivable),
		"createdBills":    createdBills,
	})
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
	amt := httputil.Round2(in.Amount)
	if amt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "缴费金额须大于 0")
		return
	}
	if amt > httputil.Round2(bill.UnpaidAmount)+0.001 {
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
	bill.PaidAmount = httputil.Round2(bill.PaidAmount + amt)
	bill.UnpaidAmount = httputil.Round2(bill.TotalAmount - bill.PaidAmount)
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

// ---------------------------------------------------------------- 1b. 多人口/合表户阶梯扩容核定

func (h *H) t48CisPopList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T49CisHouseholdPop{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "多人口扩容台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("app_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ? OR id_proof_voucher LIKE ?", like, like, like, like)
	}
	var all []T49CisHouseholdPop
	q.Order("id DESC").Find(&all)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	today := t48CisTodayStr()
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
		if all[i].Status == "approved" && all[i].ValidUntil != "" && all[i].ValidUntil < today {
			all[i].Status = "expired"
		}
	}
	resp.OK(c, gin.H{
		"list":  t48CisPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t48CisPopCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		AppCode         string `json:"appCode"`
		PlantID         uint   `json:"plantId"`
		AccountNo       string `json:"accountNo"`
		CustomerName    string `json:"customerName"`
		PopulationCount int    `json:"populationCount"`
		IdProofVoucher  string `json:"idProofVoucher"`
		ValidFrom       string `json:"validFrom"`
		ValidUntil      string `json:"validUntil"`
		ApplicantName   string `json:"applicantName"`
		Note            string `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "多人口扩容申请参数格式错误")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站/营业片区")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区申报多人口扩容")
		return
	}
	acct := t48CisClip(in.AccountNo, 48)
	cust := t48CisClip(in.CustomerName, 128)
	if acct == "" || cust == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写供水户号与客户名称")
		return
	}
	if in.PopulationCount < 5 {
		resp.Fail(c, http.StatusBadRequest, "多人口阶梯扩容核定要求常住人口须 ≥ 5 人（标准 4 口之家内不扩容）")
		return
	}
	proof := t48CisClip(in.IdProofVoucher, 128)
	if proof == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写户口本/居住证核验凭证编号")
		return
	}
	vFrom := strings.TrimSpace(in.ValidFrom)
	if vFrom == "" {
		vFrom = t48CisTodayStr()
	} else if !t48CisValidDate(vFrom) {
		resp.Fail(c, http.StatusBadRequest, "生效日期格式须为 YYYY-MM-DD")
		return
	}
	vUntil := strings.TrimSpace(in.ValidUntil)
	if vUntil == "" {
		tFrom, _ := time.ParseInLocation("2006-01-02", vFrom, bizLoc)
		vUntil = tFrom.AddDate(2, 0, 0).Format("2006-01-02")
	} else if !t48CisValidDate(vUntil) {
		resp.Fail(c, http.StatusBadRequest, "有效期截止日格式须为 YYYY-MM-DD")
		return
	}
	if vUntil < vFrom {
		resp.Fail(c, http.StatusBadRequest, "有效期截止日不得早于生效日期")
		return
	}
	code := t48CisClip(in.AppCode, 48)
	if code == "" {
		code = t48CisNextCode("POP")
	}
	var dup int64
	h.DB.Model(&T49CisHouseholdPop{}).Where("app_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "多人口扩容申请编号已存在")
		return
	}
	applicant := t48CisClip(in.ApplicantName, 64)
	if applicant == "" {
		applicant = t48CisActor(c)
	}
	extraPeople := in.PopulationCount - 4
	extraM3 := httputil.Round2(float64(extraPeople) * 5.0)
	row := T49CisHouseholdPop{
		AppCode:         code,
		PlantID:         in.PlantID,
		AccountNo:       acct,
		CustomerName:    cust,
		PopulationCount: in.PopulationCount,
		ExtraPeople:     extraPeople,
		ExtraM3PerMonth: extraM3,
		IdProofVoucher:  proof,
		ValidFrom:       vFrom,
		ValidUntil:      vUntil,
		ApplicantName:   applicant,
		Status:          "submitted",
		Note:            t48CisClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交多人口阶梯扩容申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48CisPopApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var row T49CisHouseholdPop
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该多人口扩容申请单")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批其他厂站/片区的多人口扩容申请")
		return
	}
	if row.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的扩容申请允许核准")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		Note         string `json:"note"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48CisClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(row.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "多人口扩容审批人与申请人严禁为同一人，须执行不相容岗位分离")
		return
	}
	row.ApproverName = approver
	row.Status = "approved"
	if n := t48CisClip(in.Note, 512); n != "" {
		row.Note = n
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "核准多人口扩容申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48CisPopReject(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var row T49CisHouseholdPop
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该多人口扩容申请单")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回其他厂站/片区的多人口扩容申请")
		return
	}
	if row.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的扩容申请允许驳回")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		Note         string `json:"note"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48CisClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(row.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "多人口扩容审批人与申请人严禁为同一人")
		return
	}
	row.ApproverName = approver
	row.Status = "rejected"
	if n := t48CisClip(in.Note, 512); n != "" {
		row.Note = n
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回多人口扩容申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 1c. 水费账单冲红、错抄更正与暗漏减免退补审批

func (h *H) t48CisAdjList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T49CisBillAdjustment{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "账单调账审批单")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if tp := strings.TrimSpace(c.Query("adjType")); tp != "" {
		q = q.Where("adj_type = ?", tp)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("adj_code LIKE ? OR bill_code LIKE ? OR account_no LIKE ? OR customer_name LIKE ? OR evidence_no LIKE ?", like, like, like, like, like)
	}
	var all []T49CisBillAdjustment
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

func (h *H) t48CisAdjCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		AdjCode       string  `json:"adjCode"`
		BillID        uint    `json:"billId"`
		BillCode      string  `json:"billCode"`
		AdjType       string  `json:"adjType"`
		AdjustAmount  float64 `json:"adjustAmount"`
		AdjustYuan    float64 `json:"adjustYuan"`
		ReasonDetail  string  `json:"reasonDetail"`
		EvidenceNo    string  `json:"evidenceNo"`
		ApplicantName string  `json:"applicantName"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "账单调账申请参数格式错误")
		return
	}
	var bill T48CisBill
	if in.BillID > 0 {
		h.DB.Limit(1).Find(&bill, in.BillID)
	} else if bc := strings.TrimSpace(in.BillCode); bc != "" {
		h.DB.Where("bill_code = ?", bc).Limit(1).Find(&bill)
	}
	if bill.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请关联有效的水费账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为其他厂站/片区的账单发起冲红退补")
		return
	}
	adjType := strings.TrimSpace(in.AdjType)
	if !t48CisAdjTypes[adjType] {
		resp.Fail(c, http.StatusBadRequest, "调账类型须为 credit_reduce/debit_supplement/leak_waiver/red_reverse")
		return
	}
	amt := in.AdjustYuan
	if amt <= 0 {
		amt = in.AdjustAmount
	}
	amt = httputil.Round2(amt)
	if adjType == "red_reverse" && amt <= 0 {
		amt = bill.TotalAmount
	}
	if amt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "调账金额须大于 0")
		return
	}
	reason := t48CisClip(in.ReasonDetail, 512)
	if reason == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写冲红退补或暗漏减免详细原因")
		return
	}
	evidence := t48CisClip(in.EvidenceNo, 128)
	if evidence == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写复核抄表照片/维修发票或佐证编号")
		return
	}
	code := t48CisClip(in.AdjCode, 48)
	if code == "" {
		code = t48CisNextCode("ADJ")
	}
	var dup int64
	h.DB.Model(&T49CisBillAdjustment{}).Where("adj_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "调账审批单号已存在")
		return
	}
	applicant := t48CisClip(in.ApplicantName, 64)
	if applicant == "" {
		applicant = t48CisActor(c)
	}
	row := T49CisBillAdjustment{
		AdjCode:       code,
		PlantID:       bill.PlantID,
		BillID:        bill.ID,
		BillCode:      bill.BillCode,
		AccountNo:     bill.AccountNo,
		CustomerName:  bill.CustomerName,
		AdjType:       adjType,
		AdjustAmount:  amt,
		ReasonDetail:  reason,
		EvidenceNo:    evidence,
		ApplicantName: applicant,
		Status:        "submitted",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发起账单冲红退补申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pMap[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48CisAdjApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var adj T49CisBillAdjustment
	if h.DB.Limit(1).Find(&adj, id); adj.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该账单冲红退补审批单")
		return
	}
	if !bizHasPlant(sc, adj.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批其他厂站/片区的账单调账申请")
		return
	}
	if adj.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的调账单允许审批")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48CisClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(adj.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "冲红退补审批人与申请人严禁为同一人，须执行不相容岗位分离")
		return
	}

	var bill T48CisBill
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if tx.Limit(1).Find(&bill, adj.BillID); bill.ID == 0 {
			return fmt.Errorf("bill_not_found")
		}
		if adj.AdjType == "debit_supplement" {
			bill.TotalAmount = httputil.Round2(bill.TotalAmount + adj.AdjustAmount)
			bill.UnpaidAmount = httputil.Round2(math.Max(0, bill.TotalAmount-bill.PaidAmount))
			if bill.Status == "paid" && bill.UnpaidAmount > 0.01 {
				bill.Status = "partial"
			}
		} else {
			if adj.AdjType == "red_reverse" && adj.AdjustAmount >= bill.TotalAmount {
				bill.TotalAmount = 0
			} else {
				bill.TotalAmount = httputil.Round2(math.Max(0, bill.TotalAmount-adj.AdjustAmount))
			}
			bill.UnpaidAmount = httputil.Round2(math.Max(0, bill.TotalAmount-bill.PaidAmount))
			if bill.UnpaidAmount <= 0.01 {
				bill.UnpaidAmount = 0
				bill.Status = "paid"
				bill.OverdueDays = 0
			} else if bill.PaidAmount > 0.01 {
				bill.Status = "partial"
			}
		}
		if err := tx.Save(&bill).Error; err != nil {
			return err
		}
		now := bizNow()
		adj.ApproverName = approver
		adj.ApprovedAt = &now
		adj.Status = "approved"
		adj.ReviewNote = t48CisClip(in.ReviewNote, 512)
		if adj.ReviewNote == "" {
			adj.ReviewNote = "审批通过，已原子更新关联水费账单金额与状态。"
		}
		return tx.Save(&adj).Error
	})
	if err != nil {
		if err.Error() == "bill_not_found" {
			resp.Fail(c, http.StatusNotFound, "未找到调账关联的水费账单")
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "审批冲红退补并事务更新账单失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{adj.PlantID})
	adj.PlantName = pMap[adj.PlantID]
	bill.PlantName = pMap[bill.PlantID]
	resp.OK(c, gin.H{"adjustment": adj, "bill": bill})
}

func (h *H) t48CisAdjReject(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48CisID(c)
	if !ok {
		return
	}
	var adj T49CisBillAdjustment
	if h.DB.Limit(1).Find(&adj, id); adj.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该账单冲红退补审批单")
		return
	}
	if !bizHasPlant(sc, adj.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回其他厂站/片区的账单调账申请")
		return
	}
	if adj.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的调账单允许驳回")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48CisClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48CisActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(adj.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "冲红退补审批人与申请人严禁为同一人")
		return
	}
	now := bizNow()
	adj.ApproverName = approver
	adj.ApprovedAt = &now
	adj.Status = "rejected"
	adj.ReviewNote = t48CisClip(in.ReviewNote, 512)
	if err := h.DB.Save(&adj).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回账单调账申请失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{adj.PlantID})
	adj.PlantName = pMap[adj.PlantID]
	resp.OK(c, adj)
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
		arrears = httputil.Round2(in.ArrearsAmount)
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

func (h *H) t48CisAuditDetail(c *gin.Context) {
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
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站/片区的稽查工单详情")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{item.PlantID})
	item.PlantName = pMap[item.PlantID]

	// 追补算式拆解（按违章类型给出工程/营销专业测算模型）
	methodName := "历史同期日均法"
	formulaExpr := "追补水量 = (历史同期正常日均水量 - 窃水期表显日均水量) × 持续天数"
	unitPrice := float64(0)
	if item.RecoveryM3 > 0 {
		unitPrice = httputil.Round2(item.RecoveryYuan / item.RecoveryM3)
	}
	params := []gin.H{
		{"label": "核算依据说明", "value": item.CalcBasis},
		{"label": "核定追补水量", "value": fmt.Sprintf("%.2f m³", item.RecoveryM3)},
		{"label": "折合综合追补单价", "value": fmt.Sprintf("%.2f 元/m³", unitPrice)},
	}
	switch item.CaseType {
	case "bypass_pipe":
		methodName = "管径流速法（GB/T 778）"
		formulaExpr = "追补水量 = 3600 × (π × d² / 4) × v × t（日均折算 × 违章天数）"
		params = append(params, gin.H{"label": "管径流速模型", "value": "按绕表旁通管内径与实测供水压力核算日均过流量"})
	case "category_misuse":
		methodName = "用水性质价差法"
		formulaExpr = "追补水费 = 混价水量 × (目标性质综合水价 - 原登记性质综合水价)"
		params = append(params, gin.H{"label": "价差核算逻辑", "value": "按居民转非居民/特种行业综合水价差额补收"})
	case "fire_hydrant_theft":
		methodName = "槽车容积 / 执法核算法"
		formulaExpr = "追补水量 = 单车有效容积 × 取水频次（或消防栓出口流量 × 取水时长）"
		params = append(params, gin.H{"label": "取证来源", "value": "执法记录仪影像 + 现场取水容积标定"})
	case "magnet_tamper", "meter_reverse":
		methodName = "历史同期对比法"
		formulaExpr = "追补水量 = (正常基准月日均水量 - 异常期抄见日均水量) × 干扰天数"
		params = append(params, gin.H{"label": "基准期选取", "value": "异常发生前连续 3 个正常抄表周期日均值"})
	}
	if item.CalcBasis == "" {
		params[0]["value"] = "待现场复核确认后录入测算依据"
	}

	totalDue := httputil.Round2(item.RecoveryYuan + item.PenaltyYuan)
	remainYuan := httputil.Round2(math.Max(0, item.RecoveryYuan-item.PaidRecoveryYuan))
	var recoverPct any
	if item.RecoveryYuan > 0 {
		recoverPct = httputil.Round2(math.Min(100, item.PaidRecoveryYuan/item.RecoveryYuan*100))
	}

	var relatedBills []T48CisBill
	if strings.TrimSpace(item.AccountNo) != "" {
		h.DB.Where("account_no = ? AND plant_id IN ?", item.AccountNo, sc.PlantIDs).
			Order("bill_period DESC, id DESC").Limit(12).Find(&relatedBills)
		for i := range relatedBills {
			relatedBills[i].PlantName = pMap[relatedBills[i].PlantID]
		}
	}

	resp.OK(c, gin.H{
		"auditCase": item,
		"formulaBreakdown": gin.H{
			"method":           methodName,
			"formula":          formulaExpr,
			"params":           params,
			"unitPrice":        unitPrice,
			"recoveryM3":       item.RecoveryM3,
			"recoveryYuan":     item.RecoveryYuan,
			"penaltyYuan":      item.PenaltyYuan,
			"totalDueYuan":     totalDue,
			"paidRecoveryYuan": item.PaidRecoveryYuan,
			"remainYuan":       remainYuan,
			"recoverPct":       recoverPct,
		},
		"relatedBills": relatedBills,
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
		RecoveryM3:       math.Max(0, httputil.Round2(in.RecoveryM3)),
		RecoveryYuan:     math.Max(0, httputil.Round2(in.RecoveryYuan)),
		PenaltyYuan:      math.Max(0, httputil.Round2(in.PenaltyYuan)),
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
		m3 = httputil.Round2(in.RecoveryM3)
	}
	yuan := item.RecoveryYuan
	if in.RecoveryYuan > 0 {
		yuan = httputil.Round2(in.RecoveryYuan)
	}
	penalty := item.PenaltyYuan
	if in.PenaltyYuan >= 0 {
		penalty = httputil.Round2(in.PenaltyYuan)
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
	amt := httputil.Round2(in.Amount)
	if amt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "实缴追补金额须大于 0")
		return
	}
	item.PaidRecoveryYuan = httputil.Round2(item.PaidRecoveryYuan + amt)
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

// t48CisMeterDetail 水表全生命周期详情（含强检剩余天数、三流量点检定履历、替换表链）
func (h *H) t48CisMeterDetail(c *gin.Context) {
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
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站/片区的水表详情")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	meter.PlantName = pMap[meter.PlantID]

	today := t48CisTodayStr()
	overdue := meter.Status != "scrapped" && (meter.Status == "due_rotate" || t48CisIsMeterOverdue(meter.NextDueDate, today))
	var daysRemaining any
	if d, ok := t48CisDaysUntil(meter.NextDueDate, today); ok {
		daysRemaining = d
	}

	var verifyLogs []T49CisMeterVerifyLog
	if h.DB.Migrator().HasTable(&T49CisMeterVerifyLog{}) {
		h.DB.Where("meter_id = ? OR meter_code = ?", meter.ID, meter.MeterCode).
			Order("verify_date DESC, id DESC").Find(&verifyLogs)
		for i := range verifyLogs {
			verifyLogs[i].PlantName = pMap[verifyLogs[i].PlantID]
		}
	}

	var replacedByMeter *T48CisWaterMeter
	if strings.TrimSpace(meter.ReplacedByCode) != "" {
		var nm T48CisWaterMeter
		if h.DB.Where("meter_code = ?", meter.ReplacedByCode).Limit(1).Find(&nm); nm.ID > 0 {
			nm.PlantName = pMap[nm.PlantID]
			replacedByMeter = &nm
		}
	}
	var replacesMeters []T48CisWaterMeter
	h.DB.Where("replaced_by_code = ?", meter.MeterCode).Order("id DESC").Find(&replacesMeters)
	for i := range replacesMeters {
		replacesMeters[i].PlantName = pMap[replacesMeters[i].PlantID]
	}

	resp.OK(c, gin.H{
		"meter":           meter,
		"daysRemaining":   daysRemaining,
		"isOverdue":       overdue,
		"verifyLogs":      verifyLogs,
		"replacedByMeter": replacedByMeter,
		"replacesMeters":  replacesMeters,
		"jjgLimits": gin.H{
			"q1MaxErrPct": 5.0,
			"q2MaxErrPct": 2.0,
			"q3MaxErrPct": 2.0,
			"ruleText":    fmt.Sprintf("JJG 162-2019：DN%d 法定强检轮换周期 %d 年（DN≤25 六年 / DN26~50 四年 / DN>50 两年）", meter.CaliberDn, meter.CycleYears),
		},
	})
}

func (h *H) t48CisVerifyList(c *gin.Context) {
	sc := mw.Get(c)
	page, size := t48CisPageParams(c)
	q := h.DB.Model(&T49CisMeterVerifyLog{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "水表检定明细")
	if !ok {
		return
	}
	if mid := strings.TrimSpace(c.Query("meterId")); mid != "" {
		if v, err := strconv.ParseUint(mid, 10, 32); err == nil && v > 0 {
			q = q.Where("meter_id = ?", v)
		}
	}
	if qf := strings.TrimSpace(c.Query("qualified")); qf != "" {
		if qf == "1" || qf == "true" {
			q = q.Where("qualified = ?", true)
		} else if qf == "0" || qf == "false" {
			q = q.Where("qualified = ?", false)
		}
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("verify_code LIKE ? OR meter_code LIKE ? OR cert_no LIKE ? OR seal_no LIKE ? OR verify_org LIKE ?", like, like, like, like, like)
	}
	var all []T49CisMeterVerifyLog
	q.Order("verify_date DESC, id DESC").Find(&all)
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

func (h *H) t48CisVerifyCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		VerifyCode     string  `json:"verifyCode"`
		MeterID        uint    `json:"meterId"`
		MeterCode      string  `json:"meterCode"`
		VerifyDate     string  `json:"verifyDate"`
		VerifyOrg      string  `json:"verifyOrg"`
		CertNo         string  `json:"certNo"`
		SealNo         string  `json:"sealNo"`
		Q1ErrPct       float64 `json:"q1ErrPct"`
		Q2ErrPct       float64 `json:"q2ErrPct"`
		Q3ErrPct       float64 `json:"q3ErrPct"`
		PressureTestOk *bool   `json:"pressureTestOk"`
		InspectorName  string  `json:"inspectorName"`
		Conclusion     string  `json:"conclusion"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "JJG 162 三流量点检定参数格式错误")
		return
	}
	var meter T48CisWaterMeter
	if in.MeterID > 0 {
		h.DB.Limit(1).Find(&meter, in.MeterID)
	} else if mc := strings.TrimSpace(in.MeterCode); mc != "" {
		h.DB.Where("meter_code = ?", mc).Limit(1).Find(&meter)
	}
	if meter.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请关联有效的水表档案")
		return
	}
	if !bizHasPlant(sc, meter.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权检定其他厂站/片区的水表")
		return
	}
	if meter.Status == "scrapped" {
		resp.Fail(c, http.StatusBadRequest, "已报废轮换水表无法再次登记三流量点检定")
		return
	}
	vDate := strings.TrimSpace(in.VerifyDate)
	if vDate == "" {
		vDate = t48CisTodayStr()
	} else if !t48CisValidDate(vDate) {
		resp.Fail(c, http.StatusBadRequest, "检定日期格式须为 YYYY-MM-DD")
		return
	}
	verifyOrg := t48CisClip(in.VerifyOrg, 128)
	if verifyOrg == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写法定计量检定机构名称")
		return
	}
	certNo := t48CisClip(in.CertNo, 64)
	if certNo == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写检定证书编号（不合格也须填检测报告编号）")
		return
	}
	sealNo := t48CisClip(in.SealNo, 64)
	inspector := t48CisClip(in.InspectorName, 64)
	if inspector == "" {
		inspector = t48CisActor(c)
	}
	pressureOk := true
	if in.PressureTestOk != nil {
		pressureOk = *in.PressureTestOk
	}
	q1 := httputil.Round2(in.Q1ErrPct)
	q2 := httputil.Round2(in.Q2ErrPct)
	q3 := httputil.Round2(in.Q3ErrPct)
	qualified, autoConclusion := t48CisJjgEvaluate(q1, q2, q3, pressureOk)
	conclusion := t48CisClip(in.Conclusion, 512)
	if conclusion == "" {
		conclusion = autoConclusion
	} else if !qualified && !strings.Contains(conclusion, "不合格") && !strings.Contains(conclusion, "禁止") {
		conclusion = autoConclusion + "（补充说明：" + conclusion + "）"
	}

	code := t48CisClip(in.VerifyCode, 48)
	if code == "" {
		code = t48CisNextCode("VRF-JJG")
	}
	var dup int64
	h.DB.Model(&T49CisMeterVerifyLog{}).Where("verify_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "检定明细编号已存在")
		return
	}

	logRow := T49CisMeterVerifyLog{
		VerifyCode:     code,
		PlantID:        meter.PlantID,
		MeterID:        meter.ID,
		MeterCode:      meter.MeterCode,
		CaliberDn:      meter.CaliberDn,
		VerifyDate:     vDate,
		VerifyOrg:      verifyOrg,
		CertNo:         certNo,
		SealNo:         sealNo,
		Q1ErrPct:       q1,
		Q2ErrPct:       q2,
		Q3ErrPct:       q3,
		PressureTestOk: pressureOk,
		Qualified:      qualified,
		InspectorName:  inspector,
		Conclusion:     conclusion,
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&logRow).Error; err != nil {
			return err
		}
		if qualified {
			cycle := t48CisCycleYears(meter.CaliberDn)
			nextDue := t48CisCalcNextDue(vDate, cycle)
			meter.VerifyCertNo = certNo
			meter.LastVerifyDate = vDate
			meter.CycleYears = cycle
			meter.NextDueDate = nextDue
			if meter.Status == "due_rotate" && !t48CisIsMeterOverdue(nextDue, t48CisTodayStr()) {
				if strings.TrimSpace(meter.AccountNo) != "" {
					meter.Status = "installed"
				} else {
					meter.Status = "in_stock"
				}
			}
			return tx.Save(&meter).Error
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记 JJG 162 三流量点检定明细失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	logRow.PlantName = pMap[logRow.PlantID]
	meter.PlantName = pMap[meter.PlantID]
	resp.OK(c, gin.H{
		"verifyLog": logRow,
		"meter":     meter,
		"limits": gin.H{
			"q1MaxErrPct": 5.0,
			"q2MaxErrPct": 2.0,
			"q3MaxErrPct": 2.0,
		},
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
		TotalVolumeM3:  math.Max(0, httputil.Round2(in.TotalVolumeM3)),
		InstallAddr:    t48CisClip(in.InstallAddr, 255),
		Status:         status,
		LastReading:    math.Max(0, httputil.Round2(in.LastReading)),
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
	meter.LastReading = httputil.Round2(in.LastReading)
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

func (h *H) t48CisAccountOptions(c *gin.Context) {
	sc := mw.Get(c)
	rows := []T42CisAccount{}
	if h == nil || h.DB == nil || sc == nil || len(sc.PlantIDs) == 0 || !h.DB.Migrator().HasTable(&T42CisAccount{}) {
		resp.OK(c, gin.H{"list": rows, "total": 0})
		return
	}
	q := h.DB.Model(&T42CisAccount{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48CisCheckPlantQuery(c, sc, q, "营业户档")
	if !ok {
		return
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(account_code LIKE ? OR customer_name LIKE ? OR meter_code LIKE ? OR address LIKE ?)", like, like, like, like)
	}
	q.Order("id DESC").Limit(100).Find(&rows)
	pMap := t48CisPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = pMap[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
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
		OldEndReading  *float64 `json:"oldEndReading"`
		NewInitReading *float64 `json:"newInitReading"`
		NewMeterCode   string   `json:"newMeterCode"`
		Note           string   `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "到期轮换参数格式错误")
		return
	}
	oldEnd := meter.LastReading
	if in.OldEndReading != nil {
		oldEnd = *in.OldEndReading
	}
	if oldEnd < meter.LastReading {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("旧表拆表止度（%.2f）不得小于上次抄见底度（%.2f）", oldEnd, meter.LastReading))
		return
	}
	if in.NewInitReading != nil && *in.NewInitReading < 0 {
		resp.Fail(c, http.StatusBadRequest, "新表初始底度不得小于 0")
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

	delta := httputil.Round2(oldEnd - meter.LastReading)
	accountUpdated := false
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		meter.LastReading = httputil.Round2(oldEnd)
		meter.TotalVolumeM3 = httputil.Round2(meter.TotalVolumeM3 + delta)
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
			if in.NewInitReading != nil {
				newMeter.LastReading = httputil.Round2(*in.NewInitReading)
			}
			if err := tx.Save(&newMeter).Error; err != nil {
				return err
			}
		}
		if strings.TrimSpace(meter.AccountNo) != "" && tx.Migrator().HasTable(&T42CisAccount{}) {
			updates := map[string]any{
				"meter_code": newCode,
			}
			if in.NewInitReading != nil {
				initR := httputil.Round2(*in.NewInitReading)
				updates["prev_reading"] = initR
				updates["last_reading"] = initR
			} else if in.OldEndReading != nil {
				endR := httputil.Round2(oldEnd)
				updates["prev_reading"] = endR
				updates["last_reading"] = endR
			}
			res := tx.Model(&T42CisAccount{}).Where("account_code = ? AND plant_id = ?", meter.AccountNo, meter.PlantID).Updates(updates)
			if res.Error != nil {
				return res.Error
			}
			accountUpdated = res.RowsAffected > 0
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行到期水表轮换失败")
		return
	}
	pMap := t48CisPlantMap(h.DB, []uint{meter.PlantID})
	meter.PlantName = pMap[meter.PlantID]
	resp.OK(c, gin.H{"oldMeter": meter, "newMeter": newMeter, "accountUpdated": accountUpdated})
}

// ---------------------------------------------------------------- 幂等业务基线数据（含严格空库守卫）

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
		&T49CisHouseholdPop{},
		&T49CisBillAdjustment{},
		&T49CisMeterVerifyLog{},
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

		// 1b. 居民合表户/多人口阶梯扩容核定台账（5 笔：5~7 口之家，覆盖 approved/submitted/rejected）
		popValidFrom := "2026-01-01"
		popValidUntil := "2027-12-31"
		pops := []T49CisHouseholdPop{
			{
				AppCode: "POP-2026-001", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-126508", CustomerName: "双塔街道觅渡桥合表户 4 幢 202 室",
				PopulationCount: 6, ExtraPeople: 2, ExtraM3PerMonth: 10,
				IdProofVoucher: "HKB-SZGS-320508-8821", ValidFrom: popValidFrom, ValidUntil: popValidUntil,
				ApplicantName: "顾明诚", ApproverName: "沈佳宁", Status: "approved",
				Note: "户主与父母、子女共 6 人常住，户口本原件现场核验通过，月增一二阶梯基数 10m³。",
			},
			{
				AppCode: "POP-2026-002", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100912", CustomerName: "沧浪街道桂花新村 6 幢 101 室",
				PopulationCount: 5, ExtraPeople: 1, ExtraM3PerMonth: 5,
				IdProofVoucher: "JZZ-SZGS-2026-3410", ValidFrom: popValidFrom, ValidUntil: popValidUntil,
				ApplicantName: "周建平", ApproverName: "沈佳宁", Status: "approved",
				Note: "常住 5 人（含 1 名持有效居住证老人），核准月增一二阶梯上限 5m³。",
			},
			{
				AppCode: "POP-2026-003", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-138801", CustomerName: "平江街道菉葭巷 18 号合表大院",
				PopulationCount: 7, ExtraPeople: 3, ExtraM3PerMonth: 15,
				IdProofVoucher: "HKB-SZGS-320508-9104", ValidFrom: "2026-06-01", ValidUntil: "2028-05-31",
				ApplicantName: "顾明诚", ApproverName: "钱慧敏", Status: "approved",
				Note: "一表两户合表居民 7 人，社区居委会开具共同居住证明，核准月增 15m³。",
			},
			{
				AppCode: "POP-2026-004", PlantID: pAt(1).ID,
				AccountNo: "KH-WX-142290", CustomerName: "吴中区长桥街道蠡墅花园 9 幢 501 室",
				PopulationCount: 6, ExtraPeople: 2, ExtraM3PerMonth: 10,
				IdProofVoucher: "HKB-SZWZ-2026-5521", ValidFrom: "2026-12-01", ValidUntil: "2028-11-30",
				ApplicantName: "顾明诚", Status: "submitted",
				Note: "三代同堂 6 口之家，已线上上传户口本与出生医学证明，待营业所复核。",
			},
			{
				AppCode: "POP-2026-005", PlantID: pAt(2).ID,
				AccountNo: "KH-XQ-159012", CustomerName: "高新区狮山街道滨河苑 2 幢 1103 室",
				PopulationCount: 5, ExtraPeople: 1, ExtraM3PerMonth: 5,
				IdProofVoucher: "JZZ-SZXQ-2024-0082", ValidFrom: "2026-10-01", ValidUntil: "2027-09-30",
				ApplicantName: "周建平", ApproverName: "钱慧敏", Status: "rejected",
				Note: "所提交居住证已过签注有效期，需补换有效居住证后重新申报。",
			},
		}
		popByAcct := map[string]*T49CisHouseholdPop{}
		for i := range pops {
			p := pops[i]
			var existing T49CisHouseholdPop
			tx.Where("app_code = ?", p.AppCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
				if p.Status == "approved" {
					pc := p
					popByAcct[p.AccountNo] = &pc
				}
			} else if existing.Status == "approved" {
				ec := existing
				popByAcct[existing.AccountNo] = &ec
			}
		}

		// 2. 水费核算账单与收缴台账（16 笔：覆盖 2026-10 / 2026-11 / 2026-12 近 3 个账期）
		b1Calc := t48CisSplitTariff(tariffs[0], 32, 0) // 居民三阶梯全覆盖
		b2Calc := t48CisSplitTariff(tariffs[1], 1850, 0)
		b3Calc := t48CisSplitTariff(tariffs[1], 920, 46.5)
		b4Calc := t48CisSplitTariff(tariffs[0], 29, 12.8)
		b5Calc := t48CisSplitTariff(tariffs[3], 640, 0)
		b6Calc := t48CisSplitTariff(tariffs[2], 310, 0)
		b7Calc := t48CisSplitTariffWithPop(tariffs[0], 34, 0, popByAcct["KH-GS-126508"]) // 6口之家扩容+10m³
		b8Calc := t48CisSplitTariffWithPop(tariffs[0], 26, 0, popByAcct["KH-GS-100912"]) // 5口之家扩容+5m³
		b9Calc := t48CisSplitTariffWithPop(tariffs[0], 39, 0, popByAcct["KH-PJ-138801"]) // 7口合表扩容+15m³
		b10Calc := t48CisSplitTariff(tariffs[0], 15, 0)                                  // 居民一阶
		b11Calc := t48CisSplitTariff(tariffs[0], 23, 0)                                  // 居民二阶
		b12Calc := t48CisSplitTariff(tariffs[1], 1620, 0)                                // 工业 2026-10
		b13Calc := t48CisSplitTariff(tariffs[1], 1910, 0)                                // 工业 2026-12
		b14Calc := t48CisSplitTariff(tariffs[2], 268, 18.4)                              // 洗车特种 2026-12
		b15Calc := t48CisSplitTariff(tariffs[3], 720, 0)                                 // 学校公益 2026-10
		b16Calc := t48CisSplitTariff(tariffs[1], 880, 0)                                 // 商业 2026-12
		tPaidOct1 := now.AddDate(0, -1, -18)
		tPaidOct2 := now.AddDate(0, -1, -14)
		tPaidNov3 := now.AddDate(0, 0, -10)
		tPaidDec1 := now.AddDate(0, 0, -3)
		duePast35 := now.AddDate(0, 0, -35).Format("2006-01-02")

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
				LateFee: 46.5, TotalAmount: b3Calc.TotalAmount, PaidAmount: 1500, UnpaidAmount: httputil.Round2(b3Calc.TotalAmount - 1500),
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
				LateFee: 0, TotalAmount: b6Calc.TotalAmount, PaidAmount: 800, UnpaidAmount: httputil.Round2(b6Calc.TotalAmount - 800),
				DueDate: duePast20, OverdueDays: 20, Status: "partial", PayChannel: "支付宝",
			},
			{
				BillCode: "BL-202612-0001", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-126508", CustomerName: "双塔街道觅渡桥合表户 4 幢 202 室",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN25-20230618",
				Period: "2026-12", PrevReading: 906, CurrReading: 940,
				UsageM3: b7Calc.UsageM3, Tier1M3: b7Calc.Tier1M3, Tier2M3: b7Calc.Tier2M3, Tier3M3: b7Calc.Tier3M3,
				BaseWaterFee: b7Calc.BaseWaterFee, SewageFee: b7Calc.SewageFee, ResourceFee: b7Calc.ResourceFee,
				LateFee: 0, TotalAmount: b7Calc.TotalAmount, PaidAmount: b7Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "微信", InvoiceNo: "FP-SZ-202612-1018", PaidAt: &tPaidDec1,
			},
			{
				BillCode: "BL-202611-0014", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100912", CustomerName: "沧浪街道桂花新村 6 幢 101 室",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN20-20210112",
				Period: "2026-11", PrevReading: 592, CurrReading: 618,
				UsageM3: b8Calc.UsageM3, Tier1M3: b8Calc.Tier1M3, Tier2M3: b8Calc.Tier2M3, Tier3M3: b8Calc.Tier3M3,
				BaseWaterFee: b8Calc.BaseWaterFee, SewageFee: b8Calc.SewageFee, ResourceFee: b8Calc.ResourceFee,
				LateFee: 0, TotalAmount: b8Calc.TotalAmount, PaidAmount: b8Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "支付宝", InvoiceNo: "FP-SZ-202611-8099", PaidAt: &tPaidNov3,
			},
			{
				BillCode: "BL-202612-0005", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-138801", CustomerName: "平江街道菉葭巷 18 号合表大院",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN25-20240809",
				Period: "2026-12", PrevReading: 1410, CurrReading: 1449,
				UsageM3: b9Calc.UsageM3, Tier1M3: b9Calc.Tier1M3, Tier2M3: b9Calc.Tier2M3, Tier3M3: b9Calc.Tier3M3,
				BaseWaterFee: b9Calc.BaseWaterFee, SewageFee: b9Calc.SewageFee, ResourceFee: b9Calc.ResourceFee,
				LateFee: 0, TotalAmount: b9Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b9Calc.TotalAmount,
				DueDate: dueNext, OverdueDays: 0, Status: "unpaid",
			},
			{
				BillCode: "BL-202610-0006", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-105512", CustomerName: "竹辉街道南林苑 2 幢 401 室",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN15-20230410",
				Period: "2026-10", PrevReading: 320, CurrReading: 335,
				UsageM3: b10Calc.UsageM3, Tier1M3: b10Calc.Tier1M3, Tier2M3: b10Calc.Tier2M3, Tier3M3: b10Calc.Tier3M3,
				BaseWaterFee: b10Calc.BaseWaterFee, SewageFee: b10Calc.SewageFee, ResourceFee: b10Calc.ResourceFee,
				LateFee: 0, TotalAmount: b10Calc.TotalAmount, PaidAmount: b10Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "银行托收", InvoiceNo: "FP-SZ-202610-5011", PaidAt: &tPaidOct1,
			},
			{
				BillCode: "BL-202612-0008", PlantID: pAt(2).ID,
				AccountNo: "KH-XQ-118824", CustomerName: "高新区狮山路金色家园 7 幢 602 室",
				UserCategory: "resident", PlanCode: "TP-SZ-2026-RES", MeterNo: "WM-DN20-20240511",
				Period: "2026-12", PrevReading: 412, CurrReading: 435,
				UsageM3: b11Calc.UsageM3, Tier1M3: b11Calc.Tier1M3, Tier2M3: b11Calc.Tier2M3, Tier3M3: b11Calc.Tier3M3,
				BaseWaterFee: b11Calc.BaseWaterFee, SewageFee: b11Calc.SewageFee, ResourceFee: b11Calc.ResourceFee,
				LateFee: 0, TotalAmount: b11Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b11Calc.TotalAmount,
				DueDate: dueNext, OverdueDays: 0, Status: "unpaid",
			},
			{
				BillCode: "BL-202610-0012", PlantID: pAt(0).ID,
				AccountNo: "KH-YQ-208841", CustomerName: "苏州工业园区精工电子有限公司",
				UserCategory: "non_resident", PlanCode: "TP-SZ-2026-NRS", MeterNo: "WM-DN100-20251008",
				Period: "2026-10", PrevReading: 40480, CurrReading: 42100,
				UsageM3: b12Calc.UsageM3, Tier1M3: b12Calc.Tier1M3, Tier2M3: b12Calc.Tier2M3, Tier3M3: b12Calc.Tier3M3,
				BaseWaterFee: b12Calc.BaseWaterFee, SewageFee: b12Calc.SewageFee, ResourceFee: b12Calc.ResourceFee,
				LateFee: 0, TotalAmount: b12Calc.TotalAmount, PaidAmount: b12Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "对公转账", InvoiceNo: "FP-SZ-202610-5088", PaidAt: &tPaidOct2,
			},
			{
				BillCode: "BL-202612-0015", PlantID: pAt(0).ID,
				AccountNo: "KH-YQ-208841", CustomerName: "苏州工业园区精工电子有限公司",
				UserCategory: "non_resident", PlanCode: "TP-SZ-2026-NRS", MeterNo: "WM-DN100-20251008",
				Period: "2026-12", PrevReading: 43950, CurrReading: 45860,
				UsageM3: b13Calc.UsageM3, Tier1M3: b13Calc.Tier1M3, Tier2M3: b13Calc.Tier2M3, Tier3M3: b13Calc.Tier3M3,
				BaseWaterFee: b13Calc.BaseWaterFee, SewageFee: b13Calc.SewageFee, ResourceFee: b13Calc.ResourceFee,
				LateFee: 0, TotalAmount: b13Calc.TotalAmount, PaidAmount: 5000, UnpaidAmount: httputil.Round2(b13Calc.TotalAmount - 5000),
				DueDate: dueNext, OverdueDays: 0, Status: "partial", PayChannel: "对公转账",
			},
			{
				BillCode: "BL-202612-0019", PlantID: pAt(1).ID,
				AccountNo: "KH-TZ-509102", CustomerName: "吴中区东吴北路亮洁洗车行",
				UserCategory: "special", PlanCode: "TP-SZ-2026-SPC", MeterNo: "WM-DN40-20221104",
				Period: "2026-12", PrevReading: 3240, CurrReading: 3508,
				UsageM3: b14Calc.UsageM3, Tier1M3: b14Calc.Tier1M3, Tier2M3: b14Calc.Tier2M3, Tier3M3: b14Calc.Tier3M3,
				BaseWaterFee: b14Calc.BaseWaterFee, SewageFee: b14Calc.SewageFee, ResourceFee: b14Calc.ResourceFee,
				LateFee: 18.4, TotalAmount: b14Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b14Calc.TotalAmount,
				DueDate: duePast35, OverdueDays: 35, Status: "overdue",
			},
			{
				BillCode: "BL-202610-0021", PlantID: pAt(2).ID,
				AccountNo: "KH-JY-408812", CustomerName: "苏州市实验中学校区",
				UserCategory: "public_welfare", PlanCode: "TP-SZ-2026-PUB", MeterNo: "WM-DN150-20250412",
				Period: "2026-10", PrevReading: 18200, CurrReading: 18920,
				UsageM3: b15Calc.UsageM3, Tier1M3: b15Calc.Tier1M3, Tier2M3: b15Calc.Tier2M3, Tier3M3: b15Calc.Tier3M3,
				BaseWaterFee: b15Calc.BaseWaterFee, SewageFee: b15Calc.SewageFee, ResourceFee: b15Calc.ResourceFee,
				LateFee: 0, TotalAmount: b15Calc.TotalAmount, PaidAmount: b15Calc.TotalAmount, UnpaidAmount: 0,
				DueDate: dueNext, OverdueDays: 0, Status: "paid", PayChannel: "银行托收", InvoiceNo: "FP-SZ-202610-5190", PaidAt: &tPaidOct2,
			},
			{
				BillCode: "BL-202612-0024", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-305612", CustomerName: "平江路印象城商业综合体",
				UserCategory: "non_resident", PlanCode: "TP-SZ-2026-NRS", MeterNo: "WM-DN80-20220315",
				Period: "2026-12", PrevReading: 20300, CurrReading: 21180,
				UsageM3: b16Calc.UsageM3, Tier1M3: b16Calc.Tier1M3, Tier2M3: b16Calc.Tier2M3, Tier3M3: b16Calc.Tier3M3,
				BaseWaterFee: b16Calc.BaseWaterFee, SewageFee: b16Calc.SewageFee, ResourceFee: b16Calc.ResourceFee,
				LateFee: 0, TotalAmount: b16Calc.TotalAmount, PaidAmount: 0, UnpaidAmount: b16Calc.TotalAmount,
				DueDate: dueNext, OverdueDays: 0, Status: "unpaid",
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

		// 2b. 水费账单冲红、错抄更正与暗漏减免退补审批单（5 笔）
		adjComBill := billMap["BL-202610-0018"]
		adjResBill := billMap["BL-202609-0045"]
		adjPubBill := billMap["BL-202611-0009"]
		adjSpcBill := billMap["BL-202612-0019"]
		adjIndBill := billMap["BL-202612-0015"]
		adjs := []T49CisBillAdjustment{
			{
				AdjCode: "ADJ-202612-001", PlantID: adjResBill.PlantID,
				BillID: adjResBill.ID, BillCode: adjResBill.BillCode,
				AccountNo: adjResBill.AccountNo, CustomerName: adjResBill.CustomerName,
				AdjType: "leak_waiver", AdjustAmount: 28.60,
				ReasonDetail: "表后卫生间暗漏经维修师傅现场核验出具凭证，按集团暗漏减免政策核减部分二三阶梯差价。",
				EvidenceNo:   "WX-SZGS-202612-041", ApplicantName: "顾明诚", Status: "submitted",
			},
			{
				AdjCode: "ADJ-202612-002", PlantID: adjComBill.PlantID,
				BillID: adjComBill.ID, BillCode: adjComBill.BillCode,
				AccountNo: adjComBill.AccountNo, CustomerName: adjComBill.CustomerName,
				AdjType: "credit_reduce", AdjustAmount: 196.00,
				ReasonDetail: "人工复核抄表照片发现末位估抄多计 40m³，核减基本水费及代征费用。",
				EvidenceNo:   "CB-PH-202612-1102", ApplicantName: "周建平", ApproverName: "沈佳宁",
				Status: "approved", ApprovedAt: &tApprove1, ReviewNote: "照片复核属实，准予按实核减。",
			},
			{
				AdjCode: "ADJ-202612-003", PlantID: adjPubBill.PlantID,
				BillID: adjPubBill.ID, BillCode: adjPubBill.BillCode,
				AccountNo: adjPubBill.AccountNo, CustomerName: adjPubBill.CustomerName,
				AdjType: "debit_supplement", AdjustAmount: 118.50,
				ReasonDetail: "副表漏抄 30m³，补发漏抄补收调账单。",
				EvidenceNo:   "CB-PH-202612-1156", ApplicantName: "顾明诚", Status: "submitted",
			},
			{
				AdjCode: "ADJ-202612-004", PlantID: adjSpcBill.PlantID,
				BillID: adjSpcBill.ID, BillCode: adjSpcBill.BillCode,
				AccountNo: adjSpcBill.AccountNo, CustomerName: adjSpcBill.CustomerName,
				AdjType: "leak_waiver", AdjustAmount: 120.00,
				ReasonDetail: "洗车机进水软管夜间爆裂，次日清晨关闭总阀并提交维修发票申请减免。",
				EvidenceNo:   "FP-WX-202612-0884", ApplicantName: "孙志华", Status: "submitted",
			},
			{
				AdjCode: "ADJ-202612-005", PlantID: adjIndBill.PlantID,
				BillID: adjIndBill.ID, BillCode: adjIndBill.BillCode,
				AccountNo: adjIndBill.AccountNo, CustomerName: adjIndBill.CustomerName,
				AdjType: "red_reverse", AdjustAmount: 450.00,
				ReasonDetail: "上期预存冲抵重复计收，财务复核后局部冲红退补。",
				EvidenceNo:   "CW-CZ-202612-0071", ApplicantName: "周建平", ApproverName: "钱慧敏",
				Status: "approved", ApprovedAt: &tPaid2, ReviewNote: "财务对账确认无误，已冲减账单应收。",
			},
		}
		for _, ad := range adjs {
			var cnt int64
			if err := tx.Model(&T49CisBillAdjustment{}).Where("adj_code = ?", ad.AdjCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&ad).Error; err != nil {
					return err
				}
			}
		}

		// 3. 欠费催缴与停复水审批闭环单（6 笔：覆盖 reminded/approved/shutoff/restored 全态）
		resBill := billMap["BL-202609-0045"]
		comBill := billMap["BL-202610-0018"]
		spcBill := billMap["BL-202610-0033"]
		spcDecBill := billMap["BL-202612-0019"]
		resNovBill := billMap["BL-202612-0005"]
		comDecBill := billMap["BL-202612-0024"]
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
				Status:        "approved", ApprovedAt: &tApprove1,
			},
			{
				OrderCode: "SO-202611-009", PlantID: spcBill.PlantID,
				BillID: spcBill.ID, BillCode: spcBill.BillCode,
				AccountNo: spcBill.AccountNo, CustomerName: spcBill.CustomerName,
				UserCategory: "special", ArrearsAmount: 1511.50, OverdueDays: 38,
				NoticeChannel: "电话告知+纸质催告单", NoticeSentAt: &tNoticeOld,
				ApplicantName: "周建平", ApproverName: "沈佳宁", ExecutorName: "陆文博",
				ShutoffReason: "特种行业欠费逾期超 30 天，经审批执行限流关阀后达成还款协议复水。",
				RestoreBasis:  "分期协议：FQ-SZ-202612-018",
				Status:        "restored", ApprovedAt: &tApprove1, ShutoffAt: &tShut1, RestoredAt: &tRestore1,
			},
			{
				OrderCode: "SO-202612-004", PlantID: spcDecBill.PlantID,
				BillID: spcDecBill.ID, BillCode: spcDecBill.BillCode,
				AccountNo: spcDecBill.AccountNo, CustomerName: spcDecBill.CustomerName,
				UserCategory: "special", ArrearsAmount: spcDecBill.UnpaidAmount, OverdueDays: 35,
				NoticeChannel: "短信+纸质催告单", NoticeSentAt: &tNoticeMid,
				ApplicantName: "顾明诚", ApproverName: "沈佳宁", ExecutorName: "陆文博",
				WorkOrderCode: "WO-CS-2612150910-0012",
				ShutoffReason: "洗车行特种行业用水逾期满 35 天未缴，已完成关阀停水并派发外勤工单。",
				Status:        "shutoff", ApprovedAt: &tApprove1, ShutoffAt: &tShut1,
			},
			{
				OrderCode: "SO-202612-005", PlantID: resNovBill.PlantID,
				BillID: resNovBill.ID, BillCode: resNovBill.BillCode,
				AccountNo: resNovBill.AccountNo, CustomerName: resNovBill.CustomerName,
				UserCategory: "resident", ArrearsAmount: resNovBill.UnpaidAmount, OverdueDays: 22,
				NoticeChannel: "短信+纸质催告单", NoticeSentAt: &tNoticeMid,
				ApplicantName: "周建平",
				ShutoffReason: "居民户前期催缴预警（逾期未满 60 天，仅记录催告，系统红线拦截停水审批）。",
				Status:        "reminded",
			},
			{
				OrderCode: "SO-202612-006", PlantID: comDecBill.PlantID,
				BillID: comDecBill.ID, BillCode: comDecBill.BillCode,
				AccountNo: comDecBill.AccountNo, CustomerName: comDecBill.CustomerName,
				UserCategory: "non_resident", ArrearsAmount: comDecBill.UnpaidAmount, OverdueDays: 31,
				NoticeChannel: "EMS 函告", NoticeSentAt: &tNoticeMid,
				ApplicantName: "孙志华", ApproverName: "钱慧敏",
				ShutoffReason: "商业户逾期 31 天完成催告与双人审批，待外勤班组排期执行。",
				Status:        "approved", ApprovedAt: &tApprove1,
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
			{
				CaseCode: "AU-202612-005", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-114902", CustomerName: "吴门桥街道南园新村 12 幢 302 室",
				CaseType: "meter_reverse", DiscoverChannel: "AI 抄表突降",
				EvidenceNo: "EV-JC-202612-0139", CalcBasis: "历史同期日均法（正常日均 0.95m³ × 60 天倒装期间）",
				RecoveryM3: 57, RecoveryYuan: 216.60, PenaltyYuan: 400.00, PaidRecoveryYuan: 216.60,
				InvestigatorName: "陈致远", ReviewerName: "沈佳宁",
				Status: "closed", CloseNote: "已更正表位方向并加装防倒装铅封，涉案户已足额补缴追补水费。",
			},
			{
				CaseCode: "AU-202612-006", PlantID: pAt(2).ID,
				AccountNo: "KH-XQ-662019", CustomerName: "高新区浒墅关镇某建筑工地临时接水点",
				CaseType: "bypass_pipe", DiscoverChannel: "群众举报",
				EvidenceNo: "", CalcBasis: "",
				RecoveryM3: 0, RecoveryYuan: 0, PenaltyYuan: 0, PaidRecoveryYuan: 0,
				InvestigatorName: "营销稽查二组", Status: "reported",
			},
			{
				CaseCode: "AU-202612-007", PlantID: pAt(1).ID,
				AccountNo: "KH-TZ-509102", CustomerName: "吴中区东吴北路亮洁洗车行",
				CaseType: "category_misuse", DiscoverChannel: "AI 抄表突降",
				EvidenceNo: "EV-JC-202612-0148", CalcBasis: "居民转特种行业混价差额法（近 4 个月核查 280m³）",
				RecoveryM3: 280, RecoveryYuan: 1246.00, PenaltyYuan: 2492.00, PaidRecoveryYuan: 600.00,
				InvestigatorName: "周建平", ReviewerName: "钱慧敏",
				Status: "confirmed",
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
			{
				MeterCode: "WM-DN15-20230410", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-105512", CustomerName: "竹辉街道南林苑 2 幢 401 室",
				CaliberDn: 15, MeterType: "mechanical_dry", Manufacturer: "宁波水表（集团）",
				VerifyCertNo: "JJG-SZ-2023-0410", LastVerifyDate: verOk6y,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verOk6y, 6),
				TotalVolumeM3: 486.0, InstallAddr: "南林苑 2 幢管道井",
				Status: "installed", LastReading: 335,
			},
			{
				MeterCode: "WM-DN25-20230618", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-126508", CustomerName: "双塔街道觅渡桥合表户 4 幢 202 室",
				CaliberDn: 25, MeterType: "nb_ultrasonic", Manufacturer: "威胜信息",
				VerifyCertNo: "JJG-SZ-2023-0618", LastVerifyDate: verOk6y,
				CycleYears: 6, NextDueDate: t48CisCalcNextDue(verOk6y, 6),
				TotalVolumeM3: 940.0, InstallAddr: "觅渡桥 4 幢室外表箱",
				Status: "installed", LastReading: 940,
			},
			{
				MeterCode: "WM-DN80-20220315", PlantID: pAt(1).ID,
				AccountNo: "KH-PJ-305612", CustomerName: "平江路印象城商业综合体",
				CaliberDn: 80, MeterType: "electromagnetic", Manufacturer: "上海光华仪表",
				VerifyCertNo: "JJG-SZ-2024-8820", LastVerifyDate: verOk2y,
				CycleYears: 2, NextDueDate: t48CisCalcNextDue(verOk2y, 2),
				TotalVolumeM3: 21180.0, InstallAddr: "印象城负一层总表泵房",
				Status: "installed", LastReading: 21180,
			},
			{
				MeterCode: "WM-DN150-20250412", PlantID: pAt(2).ID,
				AccountNo: "KH-JY-408812", CustomerName: "苏州市实验中学校区",
				CaliberDn: 150, MeterType: "electromagnetic", Manufacturer: "肯特仪表",
				VerifyCertNo: "JJG-SZ-2025-1504", LastVerifyDate: verOk2y,
				CycleYears: 2, NextDueDate: t48CisCalcNextDue(verOk2y, 2),
				TotalVolumeM3: 18920.0, InstallAddr: "实验中学南门供水总井",
				Status: "installed", LastReading: 18920,
			},
			{
				MeterCode: "WM-DN200-20240120", PlantID: pAt(0).ID,
				AccountNo: "KH-YQ-900100", CustomerName: "苏州工业园区东沙湖片区总表",
				CaliberDn: 200, MeterType: "electromagnetic", Manufacturer: "上海光华仪表",
				VerifyCertNo: "JJG-SZ-2024-2009", LastVerifyDate: now.AddDate(-2, -1, -5).Format("2006-01-02"),
				CycleYears: 2, NextDueDate: t48CisCalcNextDue(now.AddDate(-2, -1, -5).Format("2006-01-02"), 2),
				TotalVolumeM3: 186420.0, InstallAddr: "东沙湖主干管计量井",
				Status: "due_rotate", LastReading: 186420,
				Note: "DN200 贸易结算大表满 2 年强检周期超期，待停水窗口实施轮换。",
			},
			{
				MeterCode: "WM-DN20-20180901", PlantID: pAt(0).ID,
				AccountNo: "KH-GS-100238", CustomerName: "姑苏区沧浪新城小区总表",
				CaliberDn: 20, MeterType: "mechanical_wet", Manufacturer: "宁波水表（集团）",
				VerifyCertNo: "JJG-SZ-2018-0901", LastVerifyDate: "2018-09-01",
				CycleYears: 6, NextDueDate: "2024-09-01",
				TotalVolumeM3: 5420.0, InstallAddr: "沧浪新城东门表井（已拆下存档）",
				Status: "scrapped", LastReading: 5420, ReplacedByCode: "WM-DN20-20240511",
				Note: "已到期轮换报废，现场替换为 WM-DN20-20240511。",
			},
		}
		meterMap := map[string]T48CisWaterMeter{}
		for _, m := range meters {
			var existing T48CisWaterMeter
			tx.Where("meter_code = ?", m.MeterCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&m).Error; err != nil {
					return err
				}
				meterMap[m.MeterCode] = m
			} else {
				meterMap[m.MeterCode] = existing
			}
		}

		// 6. JJG 162-2019 三流量点（Q1/Q2/Q3）示值误差检定明细（10 条，含 1 条 Q1 超差 -6.4% 判不合格案例）
		vSeeds := []struct {
			code       string
			meterCode  string
			date       string
			org        string
			cert       string
			seal       string
			q1, q2, q3 float64
			pressOk    bool
			inspector  string
			note       string
		}{
			{"VRF-JJG-202612-001", "WM-DN20-20240511", verOk6y, "苏州市计量测试院", "JJG-SZ-2024-2216", "QF-2024-1102", -1.8, -0.6, 0.4, true, "张文斌", ""},
			{"VRF-JJG-202612-002", "WM-DN20-20210112", verSoon6y, "苏州市计量测试院", "JJG-SZ-2021-0388", "QF-2021-0844", -2.4, -0.9, 0.5, true, "张文斌", ""},
			{"VRF-JJG-202612-003", "WM-DN20-20200418", now.AddDate(0, 0, -10).Format("2006-01-02"), "苏州市计量测试院", "JJG-SZ-2026-ERR1", "QF-2026-9901", -6.4, -1.5, -0.8, true, "李明远", "老旧湿式表叶轮磨损致最小流量 Q1 严重负偏差（-6.4%），判定不合格，禁止继续在用装表，立即安排到期轮换。"},
			{"VRF-JJG-202612-004", "WM-DN40-20221104", verPast4y, "江苏省计量科学研究院", "JJG-SZ-2022-4190", "QF-2022-3318", 1.9, 0.7, 0.3, true, "陈晓峰", ""},
			{"VRF-JJG-202612-005", "WM-DN50-20230208", verSoon4y, "苏州市计量测试院", "JJG-SZ-2023-0851", "QF-2023-1204", -1.2, 0.4, 0.2, true, "张文斌", ""},
			{"VRF-JJG-202612-006", "WM-DN100-20251008", verOk2y, "江苏省计量科学研究院", "JJG-SZ-2025-6012", "QF-2025-6012", 0.9, 0.3, -0.2, true, "王海燕", ""},
			{"VRF-JJG-202612-007", "WM-DN20-20261115", verNew, "苏州市计量测试院", "JJG-SZ-2026-9015", "QF-2026-9015", -0.8, -0.2, 0.1, true, "李明远", ""},
			{"VRF-JJG-202612-008", "WM-DN40-20261122", verNew, "苏州市计量测试院", "JJG-SZ-2026-9088", "QF-2026-9088", 1.1, 0.5, 0.2, true, "李明远", ""},
			{"VRF-JJG-202612-009", "WM-DN150-20250412", verOk2y, "江苏省计量科学研究院", "JJG-SZ-2025-1504", "QF-2025-1504", -0.6, -0.3, 0.2, true, "王海燕", ""},
			{"VRF-JJG-202612-010", "WM-DN80-20220315", verOk2y, "苏州市计量测试院", "JJG-SZ-2024-8820", "QF-2024-8820", 1.4, 0.6, -0.3, true, "陈晓峰", ""},
		}
		for _, vs := range vSeeds {
			m, ok := meterMap[vs.meterCode]
			if !ok || m.ID == 0 {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49CisMeterVerifyLog{}).Where("verify_code = ?", vs.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt > 0 {
				continue
			}
			qualified, autoConc := t48CisJjgEvaluate(vs.q1, vs.q2, vs.q3, vs.pressOk)
			conc := vs.note
			if conc == "" {
				conc = autoConc
			}
			vl := T49CisMeterVerifyLog{
				VerifyCode: vs.code, PlantID: m.PlantID,
				MeterID: m.ID, MeterCode: m.MeterCode, CaliberDn: m.CaliberDn,
				VerifyDate: vs.date, VerifyOrg: vs.org, CertNo: vs.cert, SealNo: vs.seal,
				Q1ErrPct: vs.q1, Q2ErrPct: vs.q2, Q3ErrPct: vs.q3,
				PressureTestOk: vs.pressOk, Qualified: qualified,
				InspectorName: vs.inspector, Conclusion: conc,
			}
			if err := tx.Create(&vl).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
