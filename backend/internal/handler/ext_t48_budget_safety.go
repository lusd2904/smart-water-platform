package handler

// ============================================================================
// T48-06：全面预算管理/吨水六维全成本/应收账龄分析 + 变配电电气两票/应急演练全流程评估
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-budget-safety/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，遵循 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限控制（跨厂 403）；
//   - 文件内所有非导出符号均以 t48BudSaf 为前缀，杜绝包内命名冲突；
//   - 导出 PolishT48BudgetSafetyDemoData(db *gorm.DB) error 供幂等初始化与严格空库守卫校验。
// ============================================================================

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/dataplatform"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48BudgetSafety(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T48AnnualBudget 厂站年度/季度全面预算与执行控制表
type T48AnnualBudget struct {
	model.Base
	BudgetCode      string  `gorm:"size:48;uniqueIndex" json:"budgetCode"`
	PlantID         uint    `gorm:"index" json:"plantId"`
	BudgetYear      int     `gorm:"index" json:"budgetYear"`
	CostCenter      string  `gorm:"size:32;index" json:"costCenter"` // 制水生产|污水运营|管网养护|泵站运行|机关管理
	Category        string  `gorm:"size:32;index" json:"category"`   // 电费|药剂费|人工成本|维修大修|污泥处置|折旧摊销|管理费
	AnnualBudgetWan float64 `json:"annualBudgetWan"`
	ExecutedWan     float64 `json:"executedWan"`
	CommittedWan    float64 `json:"committedWan"`
	ExecRatePct     float64 `json:"execRatePct"`
	AlertLevel      string  `gorm:"size:16;index" json:"alertLevel"` // green|yellow|red
	OwnerName       string  `gorm:"size:64" json:"ownerName"`
	Status          string  `gorm:"size:16;index" json:"status"` // active|locked
	Note            string  `gorm:"size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48AnnualBudget) TableName() string { return "t48_annual_budgets" }

// T48UnitWaterCost 吨水六维全成本核算表
type T48UnitWaterCost struct {
	model.Base
	CostCode           string     `gorm:"size:48;uniqueIndex" json:"costCode"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	Period             string     `gorm:"size:7;index" json:"period"`     // YYYY-MM
	PlantType          string     `gorm:"size:24;index" json:"plantType"` // water_supply|wwtp
	VolumeWanM3        float64    `json:"volumeWanM3"`
	PowerCostWan       float64    `json:"powerCostWan"`
	ChemCostWan        float64    `json:"chemCostWan"`
	LaborCostWan       float64    `json:"laborCostWan"`
	MaintCostWan       float64    `json:"maintCostWan"`
	SludgeOrRawCostWan float64    `json:"sludgeOrRawCostWan"`
	DeprecAdminCostWan float64    `json:"deprecAdminCostWan"`
	TotalCostWan       float64    `json:"totalCostWan"`
	UnitCostYuan       float64    `json:"unitCostYuan"` // TotalCostWan / VolumeWanM3 = 元/m³
	BenchmarkYuan      float64    `json:"benchmarkYuan"`
	VariancePct        float64    `json:"variancePct"`
	Status             string     `gorm:"size:16;index" json:"status"` // draft|confirmed
	ConfirmedBy        string     `gorm:"size:64" json:"confirmedBy"`
	ConfirmedAt        *time.Time `json:"confirmedAt"`
	Note               string     `gorm:"size:512" json:"note"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
}

func (T48UnitWaterCost) TableName() string { return "t48_unit_water_costs" }

// T48ArAgingLedger 水费/污水处理费/再生水应收账龄与催收台账
type T48ArAgingLedger struct {
	model.Base
	LedgerCode          string     `gorm:"size:48;uniqueIndex" json:"ledgerCode"`
	PlantID             uint       `gorm:"index" json:"plantId"`
	CustomerName        string     `gorm:"size:128" json:"customerName"`
	CustomerType        string     `gorm:"size:24;index" json:"customerType"` // gov_fiscal|industrial|commercial|resident_pool|reclaimed
	ContractNo          string     `gorm:"size:64" json:"contractNo"`
	Period              string     `gorm:"size:7;index" json:"period"`
	ReceivableWan       float64    `json:"receivableWan"`
	CollectedWan        float64    `json:"collectedWan"`
	OutstandingWan      float64    `json:"outstandingWan"`
	AgingBucket         string     `gorm:"size:16;index" json:"agingBucket"` // 0-30|31-90|91-180|181-365|365+
	OverdueDays         int        `json:"overdueDays"`
	BadDebtRatePct      float64    `json:"badDebtRatePct"`
	BadDebtProvisionWan float64    `json:"badDebtProvisionWan"`
	DunningStatus       string     `gorm:"size:24;index" json:"dunningStatus"` // normal|reminded|escalated|legal|settled
	LastDunningAt       *time.Time `json:"lastDunningAt"`
	LastDunningNote     string     `gorm:"size:512" json:"lastDunningNote"`
	OwnerName           string     `gorm:"size:64" json:"ownerName"`
	PlantName           string     `gorm:"-" json:"plantName,omitempty"`
}

func (T48ArAgingLedger) TableName() string { return "t48_ar_aging_ledgers" }

// T48ElectricTwoTicket 变配电室电气“两票”（工作票 + 倒闸操作票，GB 26860）
type T48ElectricTwoTicket struct {
	model.Base
	TicketCode      string     `gorm:"size:48;uniqueIndex" json:"ticketCode"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	TicketType      string     `gorm:"size:24;index" json:"ticketType"` // work_first|work_second|switch_op
	SubstationName  string     `gorm:"size:128" json:"substationName"`
	VoltageLevel    string     `gorm:"size:16;index" json:"voltageLevel"` // 10kV|35kV|0.4kV
	WorkContent     string     `gorm:"size:512" json:"workContent"`
	SafetyMeasures  string     `gorm:"size:1024" json:"safetyMeasures"`
	SwitchStepsJson string     `gorm:"type:text" json:"switchStepsJson"`
	GroundConfirmed bool       `json:"groundConfirmed"`
	IssuerName      string     `gorm:"size:64" json:"issuerName"`
	LeaderName      string     `gorm:"size:64" json:"leaderName"`
	GuardianName    string     `gorm:"size:64" json:"guardianName"`
	PermitterName   string     `gorm:"size:64" json:"permitterName"`
	PlannedStart    string     `gorm:"size:32" json:"plannedStart"`
	PlannedEnd      string     `gorm:"size:32" json:"plannedEnd"`
	Status          string     `gorm:"size:16;index" json:"status"` // draft|issued|permitted|executing|closed|cancelled
	WorkOrderID     uint       `json:"workOrderId"`
	WorkOrderCode   string     `gorm:"size:48" json:"workOrderCode"`
	CloseNote       string     `gorm:"size:512" json:"closeNote"`
	IssuedAt        *time.Time `json:"issuedAt"`
	PermittedAt     *time.Time `json:"permittedAt"`
	ClosedAt        *time.Time `json:"closedAt"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
}

func (T48ElectricTwoTicket) TableName() string { return "t48_electric_two_tickets" }

// T48EmergencyDrill 应急预案演练全流程计划-执行-评估-改进闭环台账
type T48EmergencyDrill struct {
	model.Base
	DrillCode        string  `gorm:"size:48;uniqueIndex" json:"drillCode"`
	PlantID          uint    `gorm:"index" json:"plantId"`
	PlanTitle        string  `gorm:"size:128" json:"planTitle"`
	Scenario         string  `gorm:"size:32;index" json:"scenario"`  // flood|power_outage|chemical_leak|water_pollution|pipe_burst|confined_space
	DrillMode        string  `gorm:"size:24;index" json:"drillMode"` // tabletop|practical|blind
	PlannedDate      string  `gorm:"size:10" json:"plannedDate"`
	ActualDate       string  `gorm:"size:10" json:"actualDate"`
	CommanderName    string  `gorm:"size:64" json:"commanderName"`
	ParticipantCount int     `json:"participantCount"`
	Stage            string  `gorm:"size:16;index" json:"stage"` // planned|briefed|executed|evaluated|improved
	ResponseMinutes  float64 `json:"responseMinutes"`
	Score            float64 `json:"score"`
	IssuesFound      string  `gorm:"size:1024" json:"issuesFound"`
	ImproveActions   string  `gorm:"size:1024" json:"improveActions"`
	EvaluatorName    string  `gorm:"size:64" json:"evaluatorName"`
	VerifyNote       string  `gorm:"size:512" json:"verifyNote"`
	StatusLabel      string  `gorm:"size:32" json:"statusLabel"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48EmergencyDrill) TableName() string { return "t48_emergency_drills" }

// T49BudgetTxn 全面预算逐笔执行明细、合同承诺与预算追加/调剂审批子表
type T49BudgetTxn struct {
	model.Base
	TxnCode       string  `gorm:"size:48;uniqueIndex" json:"txnCode"`
	PlantID       uint    `gorm:"index" json:"plantId"`
	BudgetID      uint    `gorm:"index" json:"budgetId"`
	BudgetCode    string  `gorm:"size:48;index" json:"budgetCode"`
	TxnType       string  `gorm:"size:24;index" json:"txnType"` // expense|commit|adjust_add|adjust_cut
	AmountWan     float64 `json:"amountWan"`
	RefDocNo      string  `gorm:"size:64" json:"refDocNo"`
	Summary       string  `gorm:"size:512" json:"summary"`
	ApplicantName string  `gorm:"size:64" json:"applicantName"`
	ApproverName  string  `gorm:"size:64" json:"approverName"`
	TxnStatus     string  `gorm:"size:16;index" json:"txnStatus"` // submitted|approved|rejected
	TxnDate       string  `gorm:"size:10" json:"txnDate"`         // YYYY-MM-DD
	ReviewNote    string  `gorm:"size:512" json:"reviewNote"`
	PlantName     string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49BudgetTxn) TableName() string { return "t49_budget_txns" }

// T49ArDunningLog 应收账款历史催收跟进与分期回款流水子表
type T49ArDunningLog struct {
	model.Base
	LogCode       string  `gorm:"size:48;uniqueIndex" json:"logCode"`
	PlantID       uint    `gorm:"index" json:"plantId"`
	LedgerID      uint    `gorm:"index" json:"ledgerId"`
	LedgerCode    string  `gorm:"size:48;index" json:"ledgerCode"`
	ActionType    string  `gorm:"size:24;index" json:"actionType"` // phone|letter|onsite|lawyer|collect
	ActionDate    string  `gorm:"size:10" json:"actionDate"`       // YYYY-MM-DD
	ContactPerson string  `gorm:"size:64" json:"contactPerson"`
	PromisedDate  string  `gorm:"size:10" json:"promisedDate"`
	AmountWan     float64 `json:"amountWan"`
	VoucherNo     string  `gorm:"size:64" json:"voucherNo"`
	OperatorName  string  `gorm:"size:64" json:"operatorName"`
	ResultNote    string  `gorm:"size:512" json:"resultNote"`
	PlantName     string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49ArDunningLog) TableName() string { return "t49_ar_dunning_logs" }

// T49DrillIssue 应急演练暴露问题整改与复核闭环跟踪子表
type T49DrillIssue struct {
	model.Base
	IssueCode     string `gorm:"size:48;uniqueIndex" json:"issueCode"`
	PlantID       uint   `gorm:"index" json:"plantId"`
	DrillID       uint   `gorm:"index" json:"drillId"`
	DrillCode     string `gorm:"size:48;index" json:"drillCode"`
	IssueDesc     string `gorm:"size:512" json:"issueDesc"`
	Severity      string `gorm:"size:16;index" json:"severity"` // high|medium|low
	OwnerDept     string `gorm:"size:64" json:"ownerDept"`
	OwnerName     string `gorm:"size:64" json:"ownerName"`
	DueDate       string `gorm:"size:10" json:"dueDate"` // YYYY-MM-DD
	RectifyAction string `gorm:"size:512" json:"rectifyAction"`
	VerifyNote    string `gorm:"size:512" json:"verifyNote"`
	VerifierName  string `gorm:"size:64" json:"verifierName"`
	IssueStatus   string `gorm:"size:16;index" json:"issueStatus"` // open|rectified|verified
	PlantName     string `gorm:"-" json:"plantName,omitempty"`
}

func (T49DrillIssue) TableName() string { return "t49_drill_issues" }

// ---------------------------------------------------------------- 常量、字典与计算结构

type t48BudSafSwitchStep struct {
	Seq       int    `json:"seq"`
	Step      string `json:"step"`
	Done      bool   `json:"done"`
	CheckedAt string `json:"checkedAt,omitempty"`
	CheckedBy string `json:"checkedBy,omitempty"`
}

var (
	t48BudSafSeq uint32

	t48BudSafCostCenters = map[string]bool{
		"制水生产": true,
		"污水运营": true,
		"管网养护": true,
		"泵站运行": true,
		"机关管理": true,
	}

	t48BudSafBudgetCats = map[string]bool{
		"电费":   true,
		"药剂费":  true,
		"人工成本": true,
		"维修大修": true,
		"污泥处置": true,
		"折旧摊销": true,
		"管理费":  true,
	}

	t48BudSafPlantTypes = map[string]bool{
		"water_supply": true,
		"wwtp":         true,
	}

	t48BudSafCustomerTypes = map[string]bool{
		"gov_fiscal":    true,
		"industrial":    true,
		"commercial":    true,
		"resident_pool": true,
		"reclaimed":     true,
	}

	t48BudSafDunningStatuses = map[string]bool{
		"normal":    true,
		"reminded":  true,
		"escalated": true,
		"legal":     true,
		"settled":   true,
	}

	t48BudSafTicketTypes = map[string]bool{
		"work_first":  true,
		"work_second": true,
		"switch_op":   true,
	}

	t48BudSafVoltages = map[string]bool{
		"10kV":  true,
		"35kV":  true,
		"0.4kV": true,
	}

	t48BudSafScenarios = map[string]bool{
		"flood":           true,
		"power_outage":    true,
		"chemical_leak":   true,
		"water_pollution": true,
		"pipe_burst":      true,
		"confined_space":  true,
	}

	t48BudSafDrillModes = map[string]bool{
		"tabletop":  true,
		"practical": true,
		"blind":     true,
	}

	t48BudSafDrillOrder = []string{"planned", "briefed", "executed", "evaluated", "improved"}

	t48BudSafDrillLabels = map[string]string{
		"planned":   "已立项待宣贯",
		"briefed":   "已宣贯待实战",
		"executed":  "已执行待评估",
		"evaluated": "已评估待整改",
		"improved":  "已改进闭环",
	}

	t48BudSafAgingOrder = []string{"0-30", "31-90", "91-180", "181-365", "365+"}

	t49BudSafTxnTypes = map[string]bool{
		"expense":    true,
		"commit":     true,
		"adjust_add": true,
		"adjust_cut": true,
	}

	t49BudSafTxnStatuses = map[string]bool{
		"submitted": true,
		"approved":  true,
		"rejected":  true,
	}

	t49BudSafActionTypes = map[string]bool{
		"phone":   true,
		"letter":  true,
		"onsite":  true,
		"lawyer":  true,
		"collect": true,
	}

	t49BudSafSeverities = map[string]bool{
		"high":   true,
		"medium": true,
		"low":    true,
	}

	t49BudSafIssueStatuses = map[string]bool{
		"open":      true,
		"rectified": true,
		"verified":  true,
	}
)

// ---------------------------------------------------------------- 工具函数

func t48BudSafRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t48BudSafRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t48BudSafFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t48BudSafClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48BudSafNextCode(prefix string) string {
	n := atomic.AddUint32(&t48BudSafSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t48BudSafID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48BudSafActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "值班管理员"
}

func t48BudSafValidPeriod(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 7 {
		return false
	}
	_, err := time.ParseInLocation("2006-01", s, bizLoc)
	return err == nil
}

func t48BudSafValidDate(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	return err == nil
}

func t48BudSafPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t48BudSafOrgPath(db *gorm.DB, plantID uint) string {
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

func t48BudSafCheckPlantQuery(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || v == 0 || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", v), true
}

func t48BudSafPageSlice[T any](all []T, page, size int) []T {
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

// ---------------------------------------------------------------- 核心业务口径计算

func t48BudSafCalcBudget(row *T48AnnualBudget) {
	if row.AnnualBudgetWan <= 0 {
		row.ExecRatePct = 0
		row.AlertLevel = "green"
		return
	}
	rate := (row.ExecutedWan + row.CommittedWan) / row.AnnualBudgetWan * 100.0
	row.ExecRatePct = t48BudSafRound2(rate)
	switch {
	case row.ExecRatePct > 100:
		row.AlertLevel = "red"
	case row.ExecRatePct >= 85:
		row.AlertLevel = "yellow"
	default:
		row.AlertLevel = "green"
	}
}

func t48BudSafCalcUnitCost(row *T48UnitWaterCost) {
	total := row.PowerCostWan + row.ChemCostWan + row.LaborCostWan +
		row.MaintCostWan + row.SludgeOrRawCostWan + row.DeprecAdminCostWan
	row.TotalCostWan = t48BudSafRound2(total)
	if row.VolumeWanM3 > 0 {
		row.UnitCostYuan = t48BudSafRound4(row.TotalCostWan / row.VolumeWanM3)
	} else {
		row.UnitCostYuan = 0
	}
	if row.BenchmarkYuan > 0 {
		row.VariancePct = t48BudSafRound2((row.UnitCostYuan - row.BenchmarkYuan) / row.BenchmarkYuan * 100.0)
	} else {
		row.VariancePct = 0
	}
}

func t48BudSafAgingRule(overdueDays int) (string, float64) {
	switch {
	case overdueDays <= 30:
		return "0-30", 0
	case overdueDays <= 90:
		return "31-90", 2
	case overdueDays <= 180:
		return "91-180", 5
	case overdueDays <= 365:
		return "181-365", 20
	default:
		return "365+", 50
	}
}

func t48BudSafCalcAr(row *T48ArAgingLedger) {
	out := t48BudSafRound2(row.ReceivableWan - row.CollectedWan)
	if out <= 0.005 {
		row.CollectedWan = t48BudSafRound2(row.ReceivableWan)
		row.OutstandingWan = 0
		row.OverdueDays = 0
		row.AgingBucket = "0-30"
		row.BadDebtRatePct = 0
		row.BadDebtProvisionWan = 0
		row.DunningStatus = "settled"
		return
	}
	row.OutstandingWan = out
	if row.OverdueDays < 0 {
		row.OverdueDays = 0
	}
	bucket, rate := t48BudSafAgingRule(row.OverdueDays)
	row.AgingBucket = bucket
	row.BadDebtRatePct = rate
	row.BadDebtProvisionWan = t48BudSafRound2(row.OutstandingWan * rate / 100.0)
	if row.DunningStatus == "" || row.DunningStatus == "settled" {
		row.DunningStatus = "normal"
	}
}

func t48BudSafParseSteps(raw string) ([]t48BudSafSwitchStep, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []t48BudSafSwitchStep{}, nil
	}
	var rawSteps []t48BudSafSwitchStep
	if err := json.Unmarshal([]byte(s), &rawSteps); err != nil {
		return nil, fmt.Errorf("倒闸操作步骤 JSON 格式不正确")
	}
	valid := make([]t48BudSafSwitchStep, 0, len(rawSteps))
	for i, st := range rawSteps {
		text := t48BudSafClip(st.Step, 255)
		if text == "" {
			continue
		}
		seq := st.Seq
		if seq <= 0 {
			seq = i + 1
		}
		valid = append(valid, t48BudSafSwitchStep{
			Seq:       seq,
			Step:      text,
			Done:      st.Done,
			CheckedAt: t48BudSafClip(st.CheckedAt, 32),
			CheckedBy: t48BudSafClip(st.CheckedBy, 64),
		})
	}
	return valid, nil
}

func t48BudSafMarshalSteps(steps []t48BudSafSwitchStep) string {
	if len(steps) == 0 {
		return "[]"
	}
	for i := range steps {
		steps[i].Seq = i + 1
	}
	b, err := json.Marshal(steps)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func t48BudSafNextDrillStage(cur string) (string, bool) {
	for i, st := range t48BudSafDrillOrder {
		if st == cur {
			if i+1 < len(t48BudSafDrillOrder) {
				return t48BudSafDrillOrder[i+1], true
			}
			return "", false
		}
	}
	return "", false
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48BudgetSafety(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48AnnualBudget{},
			&T48UnitWaterCost{},
			&T48ArAgingLedger{},
			&T48ElectricTwoTicket{},
			&T48EmergencyDrill{},
			&T49BudgetTxn{},
			&T49ArDunningLog{},
			&T49DrillIssue{},
		); err != nil {
			fmt.Println("t48budsaf automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT48BudgetSafetyDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t48-budget-safety", h.bizAudit(), h.bizLoad())

	// 综合驾驶舱总览（按 finance / safety 权限放行并裁剪返回段）
	bizR(g, "GET", "/overview", "预算成本应收与电气两票演练总览", bizMenuGuardAny("finance", "safety"), h.t48BudSafOverview)

	// 业财子组（finance 菜单）
	gf := g.Group("", bizMenuGuard("finance"))
	needFinWrite := bizNeedAny("finance.edit", "finance.approve")
	needFinApprove := bizNeedAny("finance.approve")

	// 1. 全面预算与红黄灯控费 + T49 逐笔明细/调剂审批
	bizR(gf, "GET", "/budgets", "查询厂站全面预算台账", h.t48BudSafBudgetList)
	bizR(gf, "GET", "/budgets/:id/detail", "查询全面预算详情与逐笔调剂流水", h.t49BudSafBudgetDetail)
	bizR(gf, "POST", "/budgets", "新建全面预算条目", needFinWrite, h.t48BudSafBudgetCreate)
	bizR(gf, "PUT", "/budgets/:id", "更新全面预算条目", needFinWrite, h.t48BudSafBudgetUpdate)
	bizR(gf, "POST", "/budgets/:id/expense", "登记预算执行发生额或承诺额", needFinWrite, h.t48BudSafBudgetExpense)
	bizR(gf, "GET", "/budget-txns", "查询预算逐笔明细与调剂审批列表", h.t49BudSafBudgetTxnList)
	bizR(gf, "POST", "/budget-txns", "发起预算支出承诺或追加核减申请", needFinWrite, h.t49BudSafBudgetTxnCreate)
	bizR(gf, "POST", "/budget-txns/:id/approve", "审批通过预算明细或追加调剂", needFinApprove, h.t49BudSafBudgetTxnApprove)
	bizR(gf, "POST", "/budget-txns/:id/reject", "驳回预算明细或追加调剂", needFinApprove, h.t49BudSafBudgetTxnReject)

	// 2. 吨水六维全成本核算 + 多期趋势对标
	bizR(gf, "GET", "/unit-costs", "查询吨水六维全成本台账", h.t48BudSafUnitCostList)
	bizR(gf, "GET", "/unit-costs/:id/detail", "查询吨水六维全成本趋势与对标详情", h.t49BudSafUnitCostDetail)
	bizR(gf, "POST", "/unit-costs", "新建吨水六维全成本核算单", needFinWrite, h.t48BudSafUnitCostCreate)
	bizR(gf, "PUT", "/unit-costs/:id", "更新吨水六维全成本草稿", needFinWrite, h.t48BudSafUnitCostUpdate)
	bizR(gf, "POST", "/unit-costs/:id/confirm", "核定确认吨水六维全成本", needFinApprove, h.t48BudSafUnitCostConfirm)

	// 3. 应收账龄与坏账催收 + 催收流水
	bizR(gf, "GET", "/ar-ledgers", "查询应收账龄与坏账台账", h.t48BudSafArList)
	bizR(gf, "GET", "/ar-ledgers/:id/detail", "查询应收账龄详情与历史催收回款流水", h.t49BudSafArDetail)
	bizR(gf, "POST", "/ar-ledgers", "新建应收账龄台账", needFinWrite, h.t48BudSafArCreate)
	bizR(gf, "POST", "/ar-ledgers/:id/collect", "登记应收账款回款", needFinWrite, h.t48BudSafArCollect)
	bizR(gf, "POST", "/ar-ledgers/:id/dunning", "登记催收记录并升级状态", needFinWrite, h.t48BudSafArDunning)
	bizR(gf, "GET", "/ar-dunning-logs", "查询应收催收与分期回款流水", h.t49BudSafArDunningLogList)

	// 安全子组（safety 菜单）
	gs := g.Group("", bizMenuGuard("safety"))
	needSafWrite := bizNeedAny("safety.hazard.handle", "safety.hazard.accept", "safety.permit.approve")
	needSafApprove := bizNeedAny("safety.permit.approve", "safety.hazard.accept")

	// 4. 变配电电气两票（工作票 + 倒闸操作票）+ 逐项唱票打钩与票面详情
	bizR(gs, "GET", "/two-tickets", "查询变配电电气两票台账", h.t48BudSafTicketList)
	bizR(gs, "GET", "/two-tickets/:id/detail", "查询GB26860标准电气两票票面详情", h.t49BudSafTicketDetail)
	bizR(gs, "POST", "/two-tickets", "新建电气两票草稿", needSafWrite, h.t48BudSafTicketCreate)
	bizR(gs, "POST", "/two-tickets/:id/issue", "签发电气两票", needSafApprove, h.t48BudSafTicketIssue)
	bizR(gs, "POST", "/two-tickets/:id/permit", "许可电气两票开工", needSafApprove, h.t48BudSafTicketPermit)
	bizR(gs, "POST", "/two-tickets/:id/toggle-step", "逐项勾选确认倒闸操作步骤", needSafWrite, h.t49BudSafTicketToggleStep)
	bizR(gs, "POST", "/two-tickets/:id/close", "终结关闭电气两票", needSafApprove, h.t48BudSafTicketClose)
	bizR(gs, "POST", "/two-tickets/:id/create-wo", "电气两票联动生成检修工单", needSafWrite, h.t48BudSafTicketCreateWO)

	// 5. 应急预案演练五步闭环评估 + 暴露问题整改子表
	bizR(gs, "GET", "/drills", "查询应急预案演练台账", h.t48BudSafDrillList)
	bizR(gs, "GET", "/drills/:id/detail", "查询应急演练详情与暴露问题整改子表", h.t49BudSafDrillDetail)
	bizR(gs, "POST", "/drills", "新建应急演练计划", needSafWrite, h.t48BudSafDrillCreate)
	bizR(gs, "POST", "/drills/:id/advance", "推进应急演练闭环阶段", needSafWrite, h.t48BudSafDrillAdvance)
	bizR(gs, "GET", "/drill-issues", "查询应急演练暴露问题列表", h.t49BudSafDrillIssueList)
	bizR(gs, "POST", "/drill-issues", "新建应急演练暴露问题", needSafWrite, h.t49BudSafDrillIssueCreate)
	bizR(gs, "POST", "/drill-issues/:id/verify", "登记演练问题整改或异人复核关闭", needSafApprove, h.t49BudSafDrillIssueVerify)
}

// ---------------------------------------------------------------- 综合总览

func (h *H) t48BudSafOverview(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	canFinance := b.admin() || b.menus["finance"]
	canSafety := b.admin() || b.menus["safety"]

	plantIDs := sc.PlantIDs
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || v == 0 || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站综合总览数据")
			return
		}
		plantIDs = []uint{uint(v)}
	}

	dataSource, adsCostSummary := h.t48BudSafLoadAdsCostSummary(c.Request.Context(), plantIDs)

	charts := gin.H{}
	out := gin.H{
		"charts":         charts,
		"dataSource":     dataSource,
		"adsCostSummary": adsCostSummary,
	}

	if canFinance {
		var budgetTotal, executedTotal, committedTotal float64
		var greenCnt, yellowCnt, redCnt int
		var pendingBudgetTxns int64
		var latestPeriod string
		var avgUnitCost any
		var unitCostCount int
		var arTotal, arCollected, arOutstanding, arOverdue, badDebtTotal float64
		agingMap := map[string]struct {
			outstanding float64
			provision   float64
			count       int
		}{}
		for _, bk := range t48BudSafAgingOrder {
			agingMap[bk] = struct {
				outstanding float64
				provision   float64
				count       int
			}{}
		}
		budgetChart := []gin.H{}
		unitCostChart := []gin.H{}
		unitCostTrend := []gin.H{}
		agingChart := []gin.H{}

		if len(plantIDs) > 0 {
			var budgets []T48AnnualBudget
			h.DB.Where("plant_id IN ?", plantIDs).Order("exec_rate_pct DESC, id DESC").Find(&budgets)
			pnames := t48BudSafPlantMap(h.DB, plantIDs)
			for _, r := range budgets {
				budgetTotal += r.AnnualBudgetWan
				executedTotal += r.ExecutedWan
				committedTotal += r.CommittedWan
				switch r.AlertLevel {
				case "red":
					redCnt++
				case "yellow":
					yellowCnt++
				default:
					greenCnt++
				}
				if len(budgetChart) < 12 {
					budgetChart = append(budgetChart, gin.H{
						"id":          r.ID,
						"budgetCode":  r.BudgetCode,
						"label":       pnames[r.PlantID] + "·" + r.Category,
						"execRatePct": r.ExecRatePct,
						"alertLevel":  r.AlertLevel,
						"budgetWan":   r.AnnualBudgetWan,
						"usedWan":     t48BudSafRound2(r.ExecutedWan + r.CommittedWan),
					})
				}
			}
			if h.DB.Migrator().HasTable(&T49BudgetTxn{}) {
				h.DB.Model(&T49BudgetTxn{}).Where("plant_id IN ? AND txn_status = ?", plantIDs, "submitted").Count(&pendingBudgetTxns)
			}

			var costs []T48UnitWaterCost
			h.DB.Where("plant_id IN ?", plantIDs).Order("period DESC, plant_id ASC, id DESC").Find(&costs)
			unitCostCount = len(costs)
			if len(costs) > 0 {
				latestPeriod = costs[0].Period
				var volSum, costSum float64
				var powSum, chemSum, labSum, mntSum, sluSum, depSum float64
				seenPlant := map[uint]bool{}
				periodAgg := map[string]*struct {
					vol, total, pow, chem, lab, mnt, slu, dep, bmSum float64
					count                                            int
				}{}
				for _, r := range costs {
					pa, ok := periodAgg[r.Period]
					if !ok {
						pa = &struct {
							vol, total, pow, chem, lab, mnt, slu, dep, bmSum float64
							count                                            int
						}{}
						periodAgg[r.Period] = pa
					}
					pa.vol += r.VolumeWanM3
					pa.total += r.TotalCostWan
					pa.pow += r.PowerCostWan
					pa.chem += r.ChemCostWan
					pa.lab += r.LaborCostWan
					pa.mnt += r.MaintCostWan
					pa.slu += r.SludgeOrRawCostWan
					pa.dep += r.DeprecAdminCostWan
					if r.BenchmarkYuan > 0 {
						pa.bmSum += r.BenchmarkYuan
						pa.count++
					}
					if r.Period != latestPeriod {
						continue
					}
					volSum += r.VolumeWanM3
					costSum += r.TotalCostWan
					powSum += r.PowerCostWan
					chemSum += r.ChemCostWan
					labSum += r.LaborCostWan
					mntSum += r.MaintCostWan
					sluSum += r.SludgeOrRawCostWan
					depSum += r.DeprecAdminCostWan
					if !seenPlant[r.PlantID] {
						seenPlant[r.PlantID] = true
						unitCostChart = append(unitCostChart, gin.H{
							"id":            r.ID,
							"plantId":       r.PlantID,
							"plantName":     pnames[r.PlantID],
							"plantType":     r.PlantType,
							"period":        r.Period,
							"unitCostYuan":  r.UnitCostYuan,
							"benchmarkYuan": r.BenchmarkYuan,
							"power":         t48BudSafRound4(r.PowerCostWan / math.Max(r.VolumeWanM3, 1e-6)),
							"chem":          t48BudSafRound4(r.ChemCostWan / math.Max(r.VolumeWanM3, 1e-6)),
							"labor":         t48BudSafRound4(r.LaborCostWan / math.Max(r.VolumeWanM3, 1e-6)),
							"maint":         t48BudSafRound4(r.MaintCostWan / math.Max(r.VolumeWanM3, 1e-6)),
							"sludgeOrRaw":   t48BudSafRound4(r.SludgeOrRawCostWan / math.Max(r.VolumeWanM3, 1e-6)),
							"deprecAdmin":   t48BudSafRound4(r.DeprecAdminCostWan / math.Max(r.VolumeWanM3, 1e-6)),
						})
					}
				}
				if volSum > 0 {
					avgUnitCost = t48BudSafRound4(costSum / volSum)
				}
				pKeys := make([]string, 0, len(periodAgg))
				for k := range periodAgg {
					pKeys = append(pKeys, k)
				}
				sort.Strings(pKeys)
				if len(pKeys) > 3 {
					pKeys = pKeys[len(pKeys)-3:]
				}
				for _, pk := range pKeys {
					pa := periodAgg[pk]
					var bmAvg float64
					if pa.count > 0 {
						bmAvg = t48BudSafRound4(pa.bmSum / float64(pa.count))
					}
					unitCostTrend = append(unitCostTrend, gin.H{
						"period":        pk,
						"volumeWanM3":   t48BudSafRound2(pa.vol),
						"totalCostWan":  t48BudSafRound2(pa.total),
						"unitCostYuan":  t48BudSafRound4(pa.total / math.Max(pa.vol, 1e-6)),
						"benchmarkYuan": bmAvg,
						"power":         t48BudSafRound4(pa.pow / math.Max(pa.vol, 1e-6)),
						"chem":          t48BudSafRound4(pa.chem / math.Max(pa.vol, 1e-6)),
						"labor":         t48BudSafRound4(pa.lab / math.Max(pa.vol, 1e-6)),
						"maint":         t48BudSafRound4(pa.mnt / math.Max(pa.vol, 1e-6)),
						"sludgeOrRaw":   t48BudSafRound4(pa.slu / math.Max(pa.vol, 1e-6)),
						"deprecAdmin":   t48BudSafRound4(pa.dep / math.Max(pa.vol, 1e-6)),
					})
				}
				out["unitCostBreakdown"] = gin.H{
					"period":      latestPeriod,
					"volumeWanM3": t48BudSafRound2(volSum),
					"power":       t48BudSafRound4(powSum / math.Max(volSum, 1e-6)),
					"chem":        t48BudSafRound4(chemSum / math.Max(volSum, 1e-6)),
					"labor":       t48BudSafRound4(labSum / math.Max(volSum, 1e-6)),
					"maint":       t48BudSafRound4(mntSum / math.Max(volSum, 1e-6)),
					"sludgeOrRaw": t48BudSafRound4(sluSum / math.Max(volSum, 1e-6)),
					"deprecAdmin": t48BudSafRound4(depSum / math.Max(volSum, 1e-6)),
				}
			}

			var ars []T48ArAgingLedger
			h.DB.Where("plant_id IN ?", plantIDs).Find(&ars)
			for _, r := range ars {
				arTotal += r.ReceivableWan
				arCollected += r.CollectedWan
				arOutstanding += r.OutstandingWan
				badDebtTotal += r.BadDebtProvisionWan
				if r.OutstandingWan > 0 && r.OverdueDays > 0 {
					arOverdue += r.OutstandingWan
				}
				if r.OutstandingWan > 0 {
					ag := agingMap[r.AgingBucket]
					ag.outstanding += r.OutstandingWan
					ag.provision += r.BadDebtProvisionWan
					ag.count++
					agingMap[r.AgingBucket] = ag
				}
			}
		}

		for _, bk := range t48BudSafAgingOrder {
			ag := agingMap[bk]
			agingChart = append(agingChart, gin.H{
				"bucket":         bk,
				"outstandingWan": t48BudSafRound2(ag.outstanding),
				"provisionWan":   t48BudSafRound2(ag.provision),
				"count":          ag.count,
			})
		}

		var execRate any
		if budgetTotal > 0 {
			execRate = t48BudSafRound2((executedTotal + committedTotal) / budgetTotal * 100.0)
		}
		out["budget"] = gin.H{
			"totalWan":     t48BudSafRound2(budgetTotal),
			"executedWan":  t48BudSafRound2(executedTotal),
			"committedWan": t48BudSafRound2(committedTotal),
			"execRatePct":  execRate,
			"greenCount":   greenCnt,
			"yellowCount":  yellowCnt,
			"redCount":     redCnt,
			"count":        greenCnt + yellowCnt + redCnt,
			"pendingTxns":  pendingBudgetTxns,
		}
		out["pendingBudgetTxns"] = pendingBudgetTxns
		out["unitCost"] = gin.H{
			"latestPeriod": latestPeriod,
			"avgUnitYuan":  avgUnitCost,
			"count":        unitCostCount,
		}
		out["unitCostTrend"] = unitCostTrend
		out["ar"] = gin.H{
			"receivableWan":       t48BudSafRound2(arTotal),
			"collectedWan":        t48BudSafRound2(arCollected),
			"outstandingWan":      t48BudSafRound2(arOutstanding),
			"overdueWan":          t48BudSafRound2(arOverdue),
			"badDebtProvisionWan": t48BudSafRound2(badDebtTotal),
		}
		charts["budgetExec"] = budgetChart
		charts["unitCostBench"] = unitCostChart
		charts["unitCostTrend"] = unitCostTrend
		charts["arAging"] = agingChart
	}

	if canSafety {
		var draftCnt, issuedCnt, permittedCnt, executingCnt, closedCnt, switchCnt int
		typeCount := map[string]int{"work_first": 0, "work_second": 0, "switch_op": 0}
		statusCount := map[string]int{"draft": 0, "issued": 0, "permitted": 0, "executing": 0, "closed": 0, "cancelled": 0}
		var drillTotal, drillImproved, scoredCnt int
		var openDrillIssues, issueTotal, issueVerified int64
		var scoreSum float64
		scenarioStats := map[string]*struct {
			count    int
			scoreSum float64
			scored   int
		}{}

		if len(plantIDs) > 0 {
			var tickets []T48ElectricTwoTicket
			h.DB.Where("plant_id IN ?", plantIDs).Find(&tickets)
			for _, t := range tickets {
				typeCount[t.TicketType]++
				statusCount[t.Status]++
				if t.TicketType == "switch_op" {
					switchCnt++
				}
				switch t.Status {
				case "draft":
					draftCnt++
				case "issued":
					issuedCnt++
				case "permitted":
					permittedCnt++
				case "executing":
					executingCnt++
				case "closed":
					closedCnt++
				}
			}

			var drills []T48EmergencyDrill
			h.DB.Where("plant_id IN ?", plantIDs).Find(&drills)
			drillTotal = len(drills)
			for _, d := range drills {
				if d.Stage == "improved" {
					drillImproved++
				}
				st, ok := scenarioStats[d.Scenario]
				if !ok {
					st = &struct {
						count    int
						scoreSum float64
						scored   int
					}{}
					scenarioStats[d.Scenario] = st
				}
				st.count++
				if d.Score > 0 {
					scoreSum += d.Score
					scoredCnt++
					st.scoreSum += d.Score
					st.scored++
				}
			}
		}

		if len(plantIDs) > 0 && h.DB.Migrator().HasTable(&T49DrillIssue{}) {
			h.DB.Model(&T49DrillIssue{}).Where("plant_id IN ?", plantIDs).Count(&issueTotal)
			h.DB.Model(&T49DrillIssue{}).Where("plant_id IN ? AND issue_status = ?", plantIDs, "verified").Count(&issueVerified)
			openDrillIssues = issueTotal - issueVerified
		}
		var avgDrillScore, drillCloseRate, issueCloseRate any
		if scoredCnt > 0 {
			avgDrillScore = t48BudSafRound2(scoreSum / float64(scoredCnt))
		}
		if drillTotal > 0 {
			drillCloseRate = t48BudSafRound2(float64(drillImproved) / float64(drillTotal) * 100.0)
		}
		if issueTotal > 0 {
			issueCloseRate = t48BudSafRound2(float64(issueVerified) / float64(issueTotal) * 100.0)
		}

		scenarios := make([]gin.H, 0, len(scenarioStats))
		keys := make([]string, 0, len(scenarioStats))
		for k := range scenarioStats {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			st := scenarioStats[k]
			var avg any
			if st.scored > 0 {
				avg = t48BudSafRound2(st.scoreSum / float64(st.scored))
			}
			scenarios = append(scenarios, gin.H{
				"scenario": k,
				"count":    st.count,
				"avgScore": avg,
			})
		}

		out["tickets"] = gin.H{
			"total":          draftCnt + issuedCnt + permittedCnt + executingCnt + closedCnt,
			"draftCount":     draftCnt,
			"issuedCount":    issuedCnt,
			"activeCount":    permittedCnt + executingCnt,
			"permittedCount": permittedCnt,
			"executingCount": executingCnt,
			"closedCount":    closedCnt,
			"switchOpCount":  switchCnt,
			"byType":         typeCount,
			"byStatus":       statusCount,
		}
		out["drills"] = gin.H{
			"total":          drillTotal,
			"improved":       drillImproved,
			"closeRatePct":   drillCloseRate,
			"avgScore":       avgDrillScore,
			"openIssues":     openDrillIssues,
			"issueTotal":     issueTotal,
			"issueVerified":  issueVerified,
			"issueCloseRate": issueCloseRate,
		}
		out["openDrillIssues"] = openDrillIssues
		charts["ticketDistribution"] = []gin.H{
			{"name": "第一种工作票", "type": "work_first", "count": typeCount["work_first"]},
			{"name": "第二种工作票", "type": "work_second", "count": typeCount["work_second"]},
			{"name": "倒闸操作票", "type": "switch_op", "count": typeCount["switch_op"]},
		}
		charts["drillByScenario"] = scenarios
	}

	resp.OK(c, out)
}

// t48BudSafLoadAdsCostSummary 从数据中台 ADS 驾驶舱宽表加载能耗与参考吨水成本汇总，未命中时优雅回退。
func (h *H) t48BudSafLoadAdsCostSummary(ctx context.Context, plantIDs []uint) (string, gin.H) {
	empty := gin.H{
		"statDay":         "",
		"plantCount":      0,
		"totalInflow":     0.0,
		"totalPower":      0.0,
		"avgKwhPerKt":     0.0,
		"avgUnitCostRef":  0.0,
		"avgQualityScore": 0.0,
	}
	if h.DB == nil || len(plantIDs) == 0 || !h.DB.Migrator().HasTable(&dataplatform.AdsCockpitKpi{}) {
		return "ods_fallback", empty
	}
	rows, err := dataplatform.LoadAdsCockpit(ctx, h.DB, h.Cache, plantIDs)
	if err != nil || len(rows) == 0 {
		return "ods_fallback", empty
	}

	var (
		statDay     string
		totalInflow float64
		totalPower  float64
		unitCostSum float64
		qualitySum  float64
		kwhPerKtSum float64
	)
	for _, r := range rows {
		if r.StatDay > statDay {
			statDay = r.StatDay
		}
		totalInflow += r.Inflow
		totalPower += r.Power
		kwhPerKtSum += r.KwhPerKt
		unitCostSum += r.UnitCostRef
		qualitySum += r.DataQualityScore
	}

	n := float64(len(rows))
	avgKwhPerKt := 0.0
	if totalInflow > 0 {
		avgKwhPerKt = totalPower * 1000.0 / totalInflow
	} else {
		avgKwhPerKt = kwhPerKtSum / n
	}

	return "ads", gin.H{
		"statDay":         statDay,
		"plantCount":      len(rows),
		"totalInflow":     t48BudSafRound2(totalInflow),
		"totalPower":      t48BudSafRound2(totalPower),
		"avgKwhPerKt":     t48BudSafRound2(avgKwhPerKt),
		"avgUnitCostRef":  t48BudSafRound4(unitCostSum / n),
		"avgQualityScore": t48BudSafRound2(qualitySum / n),
	}
}

// ---------------------------------------------------------------- 1. 全面预算管理

func (h *H) t48BudSafBudgetList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48AnnualBudget{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48AnnualBudget{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "全面预算")
	if !ok {
		return
	}
	if yr := strings.TrimSpace(c.Query("budgetYear")); yr != "" {
		if v, err := strconv.Atoi(yr); err == nil {
			q = q.Where("budget_year = ?", v)
		}
	}
	if cc := strings.TrimSpace(c.Query("costCenter")); cc != "" {
		q = q.Where("cost_center = ?", cc)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if lv := strings.TrimSpace(c.Query("alertLevel")); lv != "" {
		q = q.Where("alert_level = ?", lv)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(budget_code LIKE ? OR owner_name LIKE ? OR note LIKE ? OR category LIKE ? OR cost_center LIKE ?)", lk, lk, lk, lk, lk)
	}

	var all []T48AnnualBudget
	q.Order("budget_year DESC, exec_rate_pct DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t48BudSafBudgetCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		BudgetCode      string  `json:"budgetCode"`
		PlantID         uint    `json:"plantId"`
		BudgetYear      int     `json:"budgetYear"`
		CostCenter      string  `json:"costCenter"`
		Category        string  `json:"category"`
		AnnualBudgetWan float64 `json:"annualBudgetWan"`
		ExecutedWan     float64 `json:"executedWan"`
		CommittedWan    float64 `json:"committedWan"`
		OwnerName       string  `json:"ownerName"`
		Note            string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "预算参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建全面预算")
		return
	}
	if !t48BudSafCostCenters[strings.TrimSpace(in.CostCenter)] {
		resp.Fail(c, http.StatusBadRequest, "成本中心不合法，须为：制水生产、污水运营、管网养护、泵站运行、机关管理")
		return
	}
	if !t48BudSafBudgetCats[strings.TrimSpace(in.Category)] {
		resp.Fail(c, http.StatusBadRequest, "预算科目不合法，须为：电费、药剂费、人工成本、维修大修、污泥处置、折旧摊销、管理费")
		return
	}
	if !t48BudSafFinite(in.AnnualBudgetWan) || in.AnnualBudgetWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "年度预算金额须大于 0")
		return
	}
	if !t48BudSafFinite(in.ExecutedWan) || in.ExecutedWan < 0 || !t48BudSafFinite(in.CommittedWan) || in.CommittedWan < 0 {
		resp.Fail(c, http.StatusBadRequest, "已执行金额与已承诺金额不得为负数")
		return
	}
	yr := in.BudgetYear
	if yr <= 0 {
		yr = bizNow().Year()
	}
	code := t48BudSafClip(in.BudgetCode, 48)
	if code == "" {
		code = t48BudSafNextCode("BG")
	}
	var dup int64
	h.DB.Model(&T48AnnualBudget{}).Where("budget_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "预算编码已存在，请勿重复创建")
		return
	}
	owner := t48BudSafClip(in.OwnerName, 64)
	if owner == "" {
		owner = t48BudSafActor(c)
	}
	note := t48BudSafClip(in.Note, 512)
	row := T48AnnualBudget{
		BudgetCode:      code,
		PlantID:         in.PlantID,
		BudgetYear:      yr,
		CostCenter:      strings.TrimSpace(in.CostCenter),
		Category:        strings.TrimSpace(in.Category),
		AnnualBudgetWan: t48BudSafRound2(in.AnnualBudgetWan),
		ExecutedWan:     t48BudSafRound2(in.ExecutedWan),
		CommittedWan:    t48BudSafRound2(in.CommittedWan),
		OwnerName:       owner,
		Status:          "active",
		Note:            note,
	}
	t48BudSafCalcBudget(&row)
	if row.AlertLevel == "red" && row.Note == "" {
		resp.Fail(c, http.StatusBadRequest, "预算执行率已超 100%（红灯超支），必须在备注中填写超支原因")
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建全面预算失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafBudgetUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48AnnualBudget
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "全面预算条目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权编辑该厂站全面预算")
		return
	}
	if row.Status == "locked" {
		resp.Fail(c, http.StatusBadRequest, "该预算条目已锁定，禁止直接修改")
		return
	}

	var in struct {
		CostCenter      *string  `json:"costCenter"`
		Category        *string  `json:"category"`
		AnnualBudgetWan *float64 `json:"annualBudgetWan"`
		ExecutedWan     *float64 `json:"executedWan"`
		CommittedWan    *float64 `json:"committedWan"`
		OwnerName       *string  `json:"ownerName"`
		Status          *string  `json:"status"`
		Note            *string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "更新参数格式不正确")
		return
	}
	if in.CostCenter != nil {
		cc := strings.TrimSpace(*in.CostCenter)
		if !t48BudSafCostCenters[cc] {
			resp.Fail(c, http.StatusBadRequest, "成本中心不合法")
			return
		}
		row.CostCenter = cc
	}
	if in.Category != nil {
		cat := strings.TrimSpace(*in.Category)
		if !t48BudSafBudgetCats[cat] {
			resp.Fail(c, http.StatusBadRequest, "预算科目不合法")
			return
		}
		row.Category = cat
	}
	if in.AnnualBudgetWan != nil {
		if !t48BudSafFinite(*in.AnnualBudgetWan) || *in.AnnualBudgetWan <= 0 {
			resp.Fail(c, http.StatusBadRequest, "年度预算金额须大于 0")
			return
		}
		row.AnnualBudgetWan = t48BudSafRound2(*in.AnnualBudgetWan)
	}
	if in.ExecutedWan != nil {
		if !t48BudSafFinite(*in.ExecutedWan) || *in.ExecutedWan < 0 {
			resp.Fail(c, http.StatusBadRequest, "已执行金额不得为负数")
			return
		}
		row.ExecutedWan = t48BudSafRound2(*in.ExecutedWan)
	}
	if in.CommittedWan != nil {
		if !t48BudSafFinite(*in.CommittedWan) || *in.CommittedWan < 0 {
			resp.Fail(c, http.StatusBadRequest, "已承诺金额不得为负数")
			return
		}
		row.CommittedWan = t48BudSafRound2(*in.CommittedWan)
	}
	if in.OwnerName != nil {
		row.OwnerName = t48BudSafClip(*in.OwnerName, 64)
	}
	if in.Note != nil {
		row.Note = t48BudSafClip(*in.Note, 512)
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if st != "active" && st != "locked" {
			resp.Fail(c, http.StatusBadRequest, "预算状态仅支持 active 或 locked")
			return
		}
		row.Status = st
	}
	t48BudSafCalcBudget(&row)
	if row.AlertLevel == "red" && strings.TrimSpace(row.Note) == "" {
		resp.Fail(c, http.StatusBadRequest, "预算执行率超 100%（红灯），请在备注中填写超支原因")
		return
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新全面预算失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafBudgetExpense(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48AnnualBudget
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "全面预算条目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站全面预算")
		return
	}
	if row.Status == "locked" {
		resp.Fail(c, http.StatusBadRequest, "该预算条目已锁定，禁止登记新发生额")
		return
	}
	var in struct {
		ExecutedDeltaWan  float64 `json:"executedDeltaWan"`
		CommittedDeltaWan float64 `json:"committedDeltaWan"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "发生额参数格式不正确")
		return
	}
	if !t48BudSafFinite(in.ExecutedDeltaWan) || !t48BudSafFinite(in.CommittedDeltaWan) {
		resp.Fail(c, http.StatusBadRequest, "发生额与承诺额必须为有效数字")
		return
	}
	if in.ExecutedDeltaWan < 0 {
		resp.Fail(c, http.StatusBadRequest, "新增实际发生额不得为负数")
		return
	}
	if in.ExecutedDeltaWan == 0 && in.CommittedDeltaWan == 0 {
		resp.Fail(c, http.StatusBadRequest, "新增实际发生额或承诺额至少填写一项非零值")
		return
	}
	newCommitted := t48BudSafRound2(row.CommittedWan + in.CommittedDeltaWan)
	if newCommitted < 0 {
		resp.Fail(c, http.StatusBadRequest, "扣减后已承诺金额不得小于 0")
		return
	}
	newExecuted := t48BudSafRound2(row.ExecutedWan + in.ExecutedDeltaWan)

	prevNote := row.Note
	row.ExecutedWan = newExecuted
	row.CommittedWan = newCommitted
	t48BudSafCalcBudget(&row)

	noteInput := t48BudSafClip(in.Note, 512)
	if row.AlertLevel == "red" && noteInput == "" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("本次录入后执行率达 %.2f%%（超 100%% 红灯），必须在 note 中填写超支原因", row.ExecRatePct))
		return
	}
	if noteInput != "" {
		if prevNote != "" && !strings.Contains(prevNote, noteInput) {
			row.Note = t48BudSafClip(prevNote+"；"+noteInput, 512)
		} else {
			row.Note = noteInput
		}
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记预算发生额失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 2. 吨水六维全成本核算

func (h *H) t48BudSafUnitCostList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48UnitWaterCost{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48UnitWaterCost{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "吨水全成本")
	if !ok {
		return
	}
	if p := strings.TrimSpace(c.Query("period")); p != "" {
		q = q.Where("period = ?", p)
	}
	if pt := strings.TrimSpace(c.Query("plantType")); pt != "" {
		q = q.Where("plant_type = ?", pt)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(cost_code LIKE ? OR period LIKE ? OR note LIKE ?)", lk, lk, lk)
	}

	var all []T48UnitWaterCost
	q.Order("period DESC, plant_id ASC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t48BudSafValidateUnitCostNums(vol, p, ch, lb, mn, sr, dp, bm float64) string {
	if !t48BudSafFinite(vol) || vol <= 0 {
		return "当月处理/供水量须大于 0（万m³）"
	}
	for _, item := range []struct {
		n string
		v float64
	}{
		{"电费", p},
		{"药剂费", ch},
		{"人工成本", lb},
		{"维修养护/大修", mn},
		{"污泥处置/原水费", sr},
		{"折旧及分摊管理费", dp},
		{"标杆成本", bm},
	} {
		if !t48BudSafFinite(item.v) || item.v < 0 {
			return fmt.Sprintf("%s不得为负数", item.n)
		}
	}
	return ""
}

func (h *H) t48BudSafUnitCostCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		CostCode           string  `json:"costCode"`
		PlantID            uint    `json:"plantId"`
		Period             string  `json:"period"`
		PlantType          string  `json:"plantType"`
		VolumeWanM3        float64 `json:"volumeWanM3"`
		PowerCostWan       float64 `json:"powerCostWan"`
		ChemCostWan        float64 `json:"chemCostWan"`
		LaborCostWan       float64 `json:"laborCostWan"`
		MaintCostWan       float64 `json:"maintCostWan"`
		SludgeOrRawCostWan float64 `json:"sludgeOrRawCostWan"`
		DeprecAdminCostWan float64 `json:"deprecAdminCostWan"`
		BenchmarkYuan      float64 `json:"benchmarkYuan"`
		Note               string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "成本核算参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建吨水成本核算单")
		return
	}
	period := strings.TrimSpace(in.Period)
	if !t48BudSafValidPeriod(period) {
		resp.Fail(c, http.StatusBadRequest, "核算账期格式须为 YYYY-MM")
		return
	}
	pt := strings.TrimSpace(in.PlantType)
	if !t48BudSafPlantTypes[pt] {
		resp.Fail(c, http.StatusBadRequest, "厂站类型须为 water_supply（供水）或 wwtp（污水）")
		return
	}
	if msg := h.t48BudSafValidateUnitCostNums(in.VolumeWanM3, in.PowerCostWan, in.ChemCostWan, in.LaborCostWan, in.MaintCostWan, in.SludgeOrRawCostWan, in.DeprecAdminCostWan, in.BenchmarkYuan); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	code := t48BudSafClip(in.CostCode, 48)
	if code == "" {
		code = t48BudSafNextCode("UC")
	}
	var dup int64
	h.DB.Model(&T48UnitWaterCost{}).Where("cost_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "成本核算单号已存在")
		return
	}
	row := T48UnitWaterCost{
		CostCode:           code,
		PlantID:            in.PlantID,
		Period:             period,
		PlantType:          pt,
		VolumeWanM3:        t48BudSafRound2(in.VolumeWanM3),
		PowerCostWan:       t48BudSafRound2(in.PowerCostWan),
		ChemCostWan:        t48BudSafRound2(in.ChemCostWan),
		LaborCostWan:       t48BudSafRound2(in.LaborCostWan),
		MaintCostWan:       t48BudSafRound2(in.MaintCostWan),
		SludgeOrRawCostWan: t48BudSafRound2(in.SludgeOrRawCostWan),
		DeprecAdminCostWan: t48BudSafRound2(in.DeprecAdminCostWan),
		BenchmarkYuan:      t48BudSafRound4(in.BenchmarkYuan),
		Status:             "draft",
		Note:               t48BudSafClip(in.Note, 512),
	}
	t48BudSafCalcUnitCost(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建吨水全成本核算单失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafUnitCostUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48UnitWaterCost
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "吨水成本核算单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权编辑该厂站吨水成本核算单")
		return
	}
	if row.Status == "confirmed" {
		resp.Fail(c, http.StatusBadRequest, "该核算单已核定确认，禁止直接修改")
		return
	}

	var in struct {
		VolumeWanM3        *float64 `json:"volumeWanM3"`
		PowerCostWan       *float64 `json:"powerCostWan"`
		ChemCostWan        *float64 `json:"chemCostWan"`
		LaborCostWan       *float64 `json:"laborCostWan"`
		MaintCostWan       *float64 `json:"maintCostWan"`
		SludgeOrRawCostWan *float64 `json:"sludgeOrRawCostWan"`
		DeprecAdminCostWan *float64 `json:"deprecAdminCostWan"`
		BenchmarkYuan      *float64 `json:"benchmarkYuan"`
		Note               *string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "更新参数格式不正确")
		return
	}
	if in.VolumeWanM3 != nil {
		row.VolumeWanM3 = t48BudSafRound2(*in.VolumeWanM3)
	}
	if in.PowerCostWan != nil {
		row.PowerCostWan = t48BudSafRound2(*in.PowerCostWan)
	}
	if in.ChemCostWan != nil {
		row.ChemCostWan = t48BudSafRound2(*in.ChemCostWan)
	}
	if in.LaborCostWan != nil {
		row.LaborCostWan = t48BudSafRound2(*in.LaborCostWan)
	}
	if in.MaintCostWan != nil {
		row.MaintCostWan = t48BudSafRound2(*in.MaintCostWan)
	}
	if in.SludgeOrRawCostWan != nil {
		row.SludgeOrRawCostWan = t48BudSafRound2(*in.SludgeOrRawCostWan)
	}
	if in.DeprecAdminCostWan != nil {
		row.DeprecAdminCostWan = t48BudSafRound2(*in.DeprecAdminCostWan)
	}
	if in.BenchmarkYuan != nil {
		row.BenchmarkYuan = t48BudSafRound4(*in.BenchmarkYuan)
	}
	if in.Note != nil {
		row.Note = t48BudSafClip(*in.Note, 512)
	}
	if msg := h.t48BudSafValidateUnitCostNums(row.VolumeWanM3, row.PowerCostWan, row.ChemCostWan, row.LaborCostWan, row.MaintCostWan, row.SludgeOrRawCostWan, row.DeprecAdminCostWan, row.BenchmarkYuan); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	t48BudSafCalcUnitCost(&row)
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新吨水全成本失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafUnitCostConfirm(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48UnitWaterCost
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "吨水成本核算单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权核定该厂站吨水成本核算单")
		return
	}
	if row.Status == "confirmed" {
		resp.Fail(c, http.StatusBadRequest, "该核算单已完成核定确认，请勿重复操作")
		return
	}
	if msg := h.t48BudSafValidateUnitCostNums(row.VolumeWanM3, row.PowerCostWan, row.ChemCostWan, row.LaborCostWan, row.MaintCostWan, row.SludgeOrRawCostWan, row.DeprecAdminCostWan, row.BenchmarkYuan); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	// 核定时由服务端强制重算全部汇总字段确保账实严格一致
	t48BudSafCalcUnitCost(&row)
	now := bizNow()
	row.Status = "confirmed"
	row.ConfirmedBy = t48BudSafActor(c)
	row.ConfirmedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "核定吨水全成本失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 3. 应收账龄与坏账催收

func (h *H) t48BudSafArList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48ArAgingLedger{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48ArAgingLedger{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "应收账龄台账")
	if !ok {
		return
	}
	if ct := strings.TrimSpace(c.Query("customerType")); ct != "" {
		q = q.Where("customer_type = ?", ct)
	}
	if bk := strings.TrimSpace(c.Query("agingBucket")); bk != "" {
		q = q.Where("aging_bucket = ?", bk)
	}
	if ds := strings.TrimSpace(c.Query("dunningStatus")); ds != "" {
		q = q.Where("dunning_status = ?", ds)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(ledger_code LIKE ? OR customer_name LIKE ? OR contract_no LIKE ? OR owner_name LIKE ?)", lk, lk, lk, lk)
	}

	var all []T48ArAgingLedger
	q.Order("overdue_days DESC, outstanding_wan DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t48BudSafArCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		LedgerCode    string  `json:"ledgerCode"`
		PlantID       uint    `json:"plantId"`
		CustomerName  string  `json:"customerName"`
		CustomerType  string  `json:"customerType"`
		ContractNo    string  `json:"contractNo"`
		Period        string  `json:"period"`
		ReceivableWan float64 `json:"receivableWan"`
		CollectedWan  float64 `json:"collectedWan"`
		OverdueDays   int     `json:"overdueDays"`
		OwnerName     string  `json:"ownerName"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "应收台账参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建应收台账")
		return
	}
	cust := t48BudSafClip(in.CustomerName, 128)
	if cust == "" {
		resp.Fail(c, http.StatusBadRequest, "客户名称不能为空")
		return
	}
	ct := strings.TrimSpace(in.CustomerType)
	if !t48BudSafCustomerTypes[ct] {
		resp.Fail(c, http.StatusBadRequest, "客户类型不合法")
		return
	}
	period := strings.TrimSpace(in.Period)
	if period == "" {
		period = bizNow().Format("2006-01")
	} else if !t48BudSafValidPeriod(period) {
		resp.Fail(c, http.StatusBadRequest, "账期格式须为 YYYY-MM")
		return
	}
	if !t48BudSafFinite(in.ReceivableWan) || in.ReceivableWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "应收总额须大于 0")
		return
	}
	if !t48BudSafFinite(in.CollectedWan) || in.CollectedWan < 0 || in.CollectedWan > in.ReceivableWan+1e-6 {
		resp.Fail(c, http.StatusBadRequest, "已收金额须在 0 与应收总额之间")
		return
	}
	if in.OverdueDays < 0 {
		resp.Fail(c, http.StatusBadRequest, "逾期天数不得为负数")
		return
	}
	code := t48BudSafClip(in.LedgerCode, 48)
	if code == "" {
		code = t48BudSafNextCode("AR")
	}
	var dup int64
	h.DB.Model(&T48ArAgingLedger{}).Where("ledger_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "应收台账编号已存在")
		return
	}
	owner := t48BudSafClip(in.OwnerName, 64)
	if owner == "" {
		owner = t48BudSafActor(c)
	}
	row := T48ArAgingLedger{
		LedgerCode:    code,
		PlantID:       in.PlantID,
		CustomerName:  cust,
		CustomerType:  ct,
		ContractNo:    t48BudSafClip(in.ContractNo, 64),
		Period:        period,
		ReceivableWan: t48BudSafRound2(in.ReceivableWan),
		CollectedWan:  t48BudSafRound2(in.CollectedWan),
		OverdueDays:   in.OverdueDays,
		DunningStatus: "normal",
		OwnerName:     owner,
	}
	t48BudSafCalcAr(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建应收台账失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafArCollect(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ArAgingLedger
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应收账龄台账不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站应收台账")
		return
	}
	if row.DunningStatus == "settled" || row.OutstandingWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "该应收账款已全额结清，无需重复登记回款")
		return
	}
	var in struct {
		AmountWan     float64 `json:"amountWan"`
		ActionDate    string  `json:"actionDate"`
		ContactPerson string  `json:"contactPerson"`
		VoucherNo     string  `json:"voucherNo"`
		Note          string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "回款参数格式不正确")
		return
	}
	if !t48BudSafFinite(in.AmountWan) || in.AmountWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "回款金额须大于 0")
		return
	}
	if in.AmountWan > row.OutstandingWan+0.0001 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("回款金额 %.2f 万元超出未收余额 %.2f 万元", in.AmountWan, row.OutstandingWan))
		return
	}
	actDate := strings.TrimSpace(in.ActionDate)
	if actDate == "" {
		actDate = bizNow().Format("2006-01-02")
	} else if !t48BudSafValidDate(actDate) {
		resp.Fail(c, http.StatusBadRequest, "回款日期格式须为 YYYY-MM-DD")
		return
	}
	note := t48BudSafClip(in.Note, 255)
	if note == "" {
		note = fmt.Sprintf("登记回款 %.2f 万元", in.AmountWan)
	}
	row.CollectedWan = t48BudSafRound2(row.CollectedWan + in.AmountWan)
	t48BudSafCalcAr(&row)
	now := bizNow()
	row.LastDunningAt = &now
	row.LastDunningNote = "回款登记：" + note
	logRow := T49ArDunningLog{
		LogCode:       t48BudSafNextCode("DL"),
		PlantID:       row.PlantID,
		LedgerID:      row.ID,
		LedgerCode:    row.LedgerCode,
		ActionType:    "collect",
		ActionDate:    actDate,
		ContactPerson: t48BudSafClip(in.ContactPerson, 64),
		AmountWan:     t48BudSafRound2(in.AmountWan),
		VoucherNo:     t48BudSafClip(in.VoucherNo, 64),
		OperatorName:  t48BudSafActor(c),
		ResultNote:    note,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Create(&logRow).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记回款失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafArDunning(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ArAgingLedger
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应收账龄台账不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站应收催收")
		return
	}
	if row.DunningStatus == "settled" || row.OutstandingWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "已结清账款无需发起催收")
		return
	}
	var in struct {
		DunningStatus string `json:"dunningStatus"`
		ActionType    string `json:"actionType"`
		ActionDate    string `json:"actionDate"`
		ContactPerson string `json:"contactPerson"`
		PromisedDate  string `json:"promisedDate"`
		VoucherNo     string `json:"voucherNo"`
		Note          string `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "催收参数格式不正确")
		return
	}
	note := t48BudSafClip(in.Note, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "催收说明 note 为必填项")
		return
	}
	st := strings.TrimSpace(in.DunningStatus)
	if st == "" {
		switch row.DunningStatus {
		case "normal":
			st = "reminded"
		case "reminded":
			st = "escalated"
		default:
			st = "legal"
		}
	}
	if !t48BudSafDunningStatuses[st] || st == "settled" || st == "normal" {
		resp.Fail(c, http.StatusBadRequest, "催收状态仅支持 reminded（提醒）、escalated（升级催收）、legal（法务介入）")
		return
	}
	actType := strings.TrimSpace(in.ActionType)
	if actType == "" {
		switch st {
		case "reminded":
			actType = "letter"
		case "escalated":
			actType = "onsite"
		default:
			actType = "lawyer"
		}
	}
	if !t49BudSafActionTypes[actType] || actType == "collect" {
		resp.Fail(c, http.StatusBadRequest, "催收方式仅支持 phone、letter、onsite、lawyer")
		return
	}
	actDate := strings.TrimSpace(in.ActionDate)
	if actDate == "" {
		actDate = bizNow().Format("2006-01-02")
	} else if !t48BudSafValidDate(actDate) {
		resp.Fail(c, http.StatusBadRequest, "催收日期格式须为 YYYY-MM-DD")
		return
	}
	promDate := strings.TrimSpace(in.PromisedDate)
	if promDate != "" && !t48BudSafValidDate(promDate) {
		resp.Fail(c, http.StatusBadRequest, "承诺回款日格式须为 YYYY-MM-DD")
		return
	}
	now := bizNow()
	row.DunningStatus = st
	row.LastDunningAt = &now
	row.LastDunningNote = note
	logRow := T49ArDunningLog{
		LogCode:       t48BudSafNextCode("DL"),
		PlantID:       row.PlantID,
		LedgerID:      row.ID,
		LedgerCode:    row.LedgerCode,
		ActionType:    actType,
		ActionDate:    actDate,
		ContactPerson: t48BudSafClip(in.ContactPerson, 64),
		PromisedDate:  promDate,
		AmountWan:     0,
		VoucherNo:     t48BudSafClip(in.VoucherNo, 64),
		OperatorName:  t48BudSafActor(c),
		ResultNote:    note,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Create(&logRow).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新催收状态失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 变配电电气两票（GB 26860）

func (h *H) t48BudSafTicketList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48ElectricTwoTicket{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48ElectricTwoTicket{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "电气两票")
	if !ok {
		return
	}
	if tt := strings.TrimSpace(c.Query("ticketType")); tt != "" {
		q = q.Where("ticket_type = ?", tt)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if vl := strings.TrimSpace(c.Query("voltageLevel")); vl != "" {
		q = q.Where("voltage_level = ?", vl)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(ticket_code LIKE ? OR substation_name LIKE ? OR work_content LIKE ? OR issuer_name LIKE ? OR leader_name LIKE ? OR guardian_name LIKE ?)", lk, lk, lk, lk, lk, lk)
	}

	var all []T48ElectricTwoTicket
	q.Order("id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t48BudSafTicketCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		TicketCode      string `json:"ticketCode"`
		PlantID         uint   `json:"plantId"`
		TicketType      string `json:"ticketType"`
		SubstationName  string `json:"substationName"`
		VoltageLevel    string `json:"voltageLevel"`
		WorkContent     string `json:"workContent"`
		SafetyMeasures  string `json:"safetyMeasures"`
		SwitchStepsJson string `json:"switchStepsJson"`
		IssuerName      string `json:"issuerName"`
		LeaderName      string `json:"leaderName"`
		GuardianName    string `json:"guardianName"`
		PermitterName   string `json:"permitterName"`
		PlannedStart    string `json:"plannedStart"`
		PlannedEnd      string `json:"plannedEnd"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "电气两票参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建电气两票")
		return
	}
	tt := strings.TrimSpace(in.TicketType)
	if !t48BudSafTicketTypes[tt] {
		resp.Fail(c, http.StatusBadRequest, "票种须为 work_first（第一种工作票）、work_second（第二种工作票）或 switch_op（倒闸操作票）")
		return
	}
	vl := strings.TrimSpace(in.VoltageLevel)
	if !t48BudSafVoltages[vl] {
		resp.Fail(c, http.StatusBadRequest, "电压等级须为 10kV、35kV 或 0.4kV")
		return
	}
	sub := t48BudSafClip(in.SubstationName, 128)
	work := t48BudSafClip(in.WorkContent, 512)
	if sub == "" || work == "" {
		resp.Fail(c, http.StatusBadRequest, "变配电站名称与工作/操作任务不能为空")
		return
	}
	issuer := t48BudSafClip(in.IssuerName, 64)
	leader := t48BudSafClip(in.LeaderName, 64)
	guardian := t48BudSafClip(in.GuardianName, 64)
	if leader == "" {
		resp.Fail(c, http.StatusBadRequest, "工作负责人/操作人不能为空")
		return
	}
	steps, err := t48BudSafParseSteps(in.SwitchStepsJson)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if tt == "switch_op" {
		if guardian == "" {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票必须指定专责监护人")
			return
		}
		if guardian == leader {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票中操作人与专责监护人严禁为同一人")
			return
		}
		if len(steps) < 2 {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票至少须包含 2 条有效操作步骤")
			return
		}
	}
	code := t48BudSafClip(in.TicketCode, 48)
	if code == "" {
		code = t48BudSafNextCode("ET")
	}
	var dup int64
	h.DB.Model(&T48ElectricTwoTicket{}).Where("ticket_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "电气两票编号已存在")
		return
	}
	row := T48ElectricTwoTicket{
		TicketCode:      code,
		PlantID:         in.PlantID,
		TicketType:      tt,
		SubstationName:  sub,
		VoltageLevel:    vl,
		WorkContent:     work,
		SafetyMeasures:  t48BudSafClip(in.SafetyMeasures, 1024),
		SwitchStepsJson: t48BudSafMarshalSteps(steps),
		IssuerName:      issuer,
		LeaderName:      leader,
		GuardianName:    guardian,
		PermitterName:   t48BudSafClip(in.PermitterName, 64),
		PlannedStart:    t48BudSafClip(in.PlannedStart, 32),
		PlannedEnd:      t48BudSafClip(in.PlannedEnd, 32),
		Status:          "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建电气两票失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafTicketIssue(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权签发该厂站电气两票")
		return
	}
	if row.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅草稿状态的两票允许签发")
		return
	}
	var in struct {
		IssuerName      string `json:"issuerName"`
		LeaderName      string `json:"leaderName"`
		GuardianName    string `json:"guardianName"`
		SafetyMeasures  string `json:"safetyMeasures"`
		SwitchStepsJson string `json:"switchStepsJson"`
	}
	_ = c.ShouldBindJSON(&in)
	if s := t48BudSafClip(in.IssuerName, 64); s != "" {
		row.IssuerName = s
	} else if strings.TrimSpace(row.IssuerName) == "" {
		row.IssuerName = t48BudSafActor(c)
	}
	if s := t48BudSafClip(in.LeaderName, 64); s != "" {
		row.LeaderName = s
	}
	if s := t48BudSafClip(in.GuardianName, 64); s != "" {
		row.GuardianName = s
	}
	if s := t48BudSafClip(in.SafetyMeasures, 1024); s != "" {
		row.SafetyMeasures = s
	}
	if strings.TrimSpace(in.SwitchStepsJson) != "" {
		steps, err := t48BudSafParseSteps(in.SwitchStepsJson)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
		row.SwitchStepsJson = t48BudSafMarshalSteps(steps)
	}

	if strings.TrimSpace(row.IssuerName) == "" || strings.TrimSpace(row.LeaderName) == "" {
		resp.Fail(c, http.StatusBadRequest, "签发人与工作负责人/操作人不能为空")
		return
	}
	// GB 26860 硬门禁：签发人与工作负责人严禁为同一人
	if strings.TrimSpace(row.IssuerName) == strings.TrimSpace(row.LeaderName) {
		resp.Fail(c, http.StatusBadRequest, "违反 GB 26860：工作票签发人与工作负责人严禁为同一人")
		return
	}
	if strings.TrimSpace(row.SafetyMeasures) == "" {
		resp.Fail(c, http.StatusBadRequest, "签发前必须填写完整安全措施与验电/接地/挂牌要求")
		return
	}
	if row.TicketType == "switch_op" {
		if strings.TrimSpace(row.GuardianName) == "" {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票签发前必须指定专责监护人")
			return
		}
		if strings.TrimSpace(row.GuardianName) == strings.TrimSpace(row.LeaderName) {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票中操作人与专责监护人严禁为同一人")
			return
		}
		steps, err := t48BudSafParseSteps(row.SwitchStepsJson)
		if err != nil || len(steps) < 2 {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票签发前至少须包含 2 条有效操作步骤")
			return
		}
	}

	now := bizNow()
	row.Status = "issued"
	row.IssuedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "签发电气两票失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafTicketPermit(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权许可该厂站电气两票")
		return
	}
	if row.Status != "issued" {
		resp.Fail(c, http.StatusBadRequest, "仅已签发（issued）状态的两票允许办理开工许可")
		return
	}
	var in struct {
		PermitterName   string `json:"permitterName"`
		GroundConfirmed bool   `json:"groundConfirmed"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "许可参数格式不正确")
		return
	}
	permitter := t48BudSafClip(in.PermitterName, 64)
	if permitter == "" {
		permitter = t48BudSafClip(row.PermitterName, 64)
	}
	if permitter == "" {
		permitter = t48BudSafActor(c)
	}
	if row.TicketType == "work_first" && !in.GroundConfirmed {
		resp.Fail(c, http.StatusBadRequest, "第一种工作票许可前必须勾选确认停电、验电、装设接地线措施齐全")
		return
	}

	now := bizNow()
	row.PermitterName = permitter
	row.GroundConfirmed = in.GroundConfirmed
	row.Status = "permitted"
	row.PermittedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "办理电气两票许可失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafTicketClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权终结该厂站电气两票")
		return
	}
	if row.Status != "permitted" && row.Status != "executing" {
		resp.Fail(c, http.StatusBadRequest, "仅已许可或执行中的电气两票允许终结关闭")
		return
	}
	var in struct {
		CloseNote       string `json:"closeNote"`
		SwitchStepsJson string `json:"switchStepsJson"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "终结参数格式不正确")
		return
	}
	closeNote := t48BudSafClip(in.CloseNote, 512)
	if closeNote == "" {
		resp.Fail(c, http.StatusBadRequest, "终结关闭说明 closeNote 为必填项")
		return
	}
	if strings.TrimSpace(in.SwitchStepsJson) != "" {
		steps, err := t48BudSafParseSteps(in.SwitchStepsJson)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
		row.SwitchStepsJson = t48BudSafMarshalSteps(steps)
	}
	if row.TicketType == "switch_op" {
		steps, err := t48BudSafParseSteps(row.SwitchStepsJson)
		if err != nil || len(steps) < 2 {
			resp.Fail(c, http.StatusBadRequest, "倒闸操作票操作步骤数据不完整，禁止关闭")
			return
		}
		for _, st := range steps {
			if !st.Done {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("倒闸操作票第 %d 步「%s」尚未勾选确认完成，禁止终结关闭", st.Seq, st.Step))
				return
			}
		}
	}

	now := bizNow()
	row.CloseNote = closeNote
	row.Status = "closed"
	row.ClosedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "终结关闭电气两票失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafTicketCreateWO(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站电气两票创建工单")
		return
	}
	if row.WorkOrderCode != "" {
		resp.Fail(c, http.StatusBadRequest, "该两票已关联检修工单："+row.WorkOrderCode)
		return
	}
	if !h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		resp.Fail(c, http.StatusBadRequest, "当前环境未初始化工单表")
		return
	}
	actor := t48BudSafActor(c)
	now := bizNow()
	due := now.Add(24 * time.Hour)
	var createdWO model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		wo := model.WorkOrder{
			Code:     t48BudSafNextCode("WO-ET"),
			PlantID:  row.PlantID,
			OrgPath:  t48BudSafOrgPath(tx, row.PlantID),
			Type:     "安全",
			Title:    t48BudSafClip(fmt.Sprintf("电气检修联动：%s（%s %s）", row.SubstationName, row.VoltageLevel, row.TicketCode), 255),
			Content:  fmt.Sprintf("关联电气两票：%s\n电压等级：%s\n作业地点：%s\n作业内容：%s\n安全措施：%s\n负责人：%s", row.TicketCode, row.VoltageLevel, row.SubstationName, row.WorkContent, row.SafetyMeasures, row.LeaderName),
			Priority: 1,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		row.WorkOrderID = wo.ID
		row.WorkOrderCode = wo.Code
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		createdWO = wo
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建联动检修工单失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"ticket": row, "workOrder": createdWO})
}

// ---------------------------------------------------------------- 5. 应急演练五步闭环

func (h *H) t48BudSafDrillList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48EmergencyDrill{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48EmergencyDrill{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "应急演练")
	if !ok {
		return
	}
	if scName := strings.TrimSpace(c.Query("scenario")); scName != "" {
		q = q.Where("scenario = ?", scName)
	}
	if dm := strings.TrimSpace(c.Query("drillMode")); dm != "" {
		q = q.Where("drill_mode = ?", dm)
	}
	if st := strings.TrimSpace(c.Query("stage")); st != "" {
		q = q.Where("stage = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(drill_code LIKE ? OR plan_title LIKE ? OR commander_name LIKE ? OR issues_found LIKE ?)", lk, lk, lk, lk)
	}

	var all []T48EmergencyDrill
	q.Order("planned_date DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t48BudSafDrillCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		DrillCode        string  `json:"drillCode"`
		PlantID          uint    `json:"plantId"`
		PlanTitle        string  `json:"planTitle"`
		Scenario         string  `json:"scenario"`
		DrillMode        string  `json:"drillMode"`
		PlannedDate      string  `json:"plannedDate"`
		CommanderName    string  `json:"commanderName"`
		ParticipantCount int     `json:"participantCount"`
		ResponseMinutes  float64 `json:"responseMinutes"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "应急演练参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建应急演练计划")
		return
	}
	title := t48BudSafClip(in.PlanTitle, 128)
	commander := t48BudSafClip(in.CommanderName, 64)
	if title == "" || commander == "" {
		resp.Fail(c, http.StatusBadRequest, "演练方案标题与总指挥不能为空")
		return
	}
	if !t48BudSafScenarios[strings.TrimSpace(in.Scenario)] {
		resp.Fail(c, http.StatusBadRequest, "演练场景不合法")
		return
	}
	if !t48BudSafDrillModes[strings.TrimSpace(in.DrillMode)] {
		resp.Fail(c, http.StatusBadRequest, "演练方式须为 tabletop（桌面推演）、practical（实战演练）或 blind（无脚本盲演）")
		return
	}
	if in.ParticipantCount <= 0 {
		resp.Fail(c, http.StatusBadRequest, "参演人数须大于 0")
		return
	}
	if !t48BudSafFinite(in.ResponseMinutes) || in.ResponseMinutes < 0 {
		resp.Fail(c, http.StatusBadRequest, "响应耗时不得为负数")
		return
	}
	pDate := strings.TrimSpace(in.PlannedDate)
	if pDate == "" {
		pDate = bizNow().Format("2006-01-02")
	} else if !t48BudSafValidDate(pDate) {
		resp.Fail(c, http.StatusBadRequest, "计划演练日期格式须为 YYYY-MM-DD")
		return
	}
	code := t48BudSafClip(in.DrillCode, 48)
	if code == "" {
		code = t48BudSafNextCode("ED")
	}
	var dup int64
	h.DB.Model(&T48EmergencyDrill{}).Where("drill_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "演练编号已存在")
		return
	}
	row := T48EmergencyDrill{
		DrillCode:        code,
		PlantID:          in.PlantID,
		PlanTitle:        title,
		Scenario:         strings.TrimSpace(in.Scenario),
		DrillMode:        strings.TrimSpace(in.DrillMode),
		PlannedDate:      pDate,
		CommanderName:    commander,
		ParticipantCount: in.ParticipantCount,
		Stage:            "planned",
		ResponseMinutes:  t48BudSafRound2(in.ResponseMinutes),
		StatusLabel:      t48BudSafDrillLabels["planned"],
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建应急演练失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t48BudSafDrillAdvance(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48EmergencyDrill
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急演练记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权推进该厂站应急演练")
		return
	}
	nextStage, canAdv := t48BudSafNextDrillStage(row.Stage)
	if !canAdv {
		resp.Fail(c, http.StatusBadRequest, "该应急演练已完成全部五步闭环，无需再推进")
		return
	}
	var in struct {
		TargetStage      string   `json:"targetStage"`
		ActualDate       string   `json:"actualDate"`
		ParticipantCount *int     `json:"participantCount"`
		ResponseMinutes  *float64 `json:"responseMinutes"`
		Score            *float64 `json:"score"`
		IssuesFound      string   `json:"issuesFound"`
		ImproveActions   string   `json:"improveActions"`
		EvaluatorName    string   `json:"evaluatorName"`
		VerifyNote       string   `json:"verifyNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "推进参数格式不正确")
		return
	}
	if target := strings.TrimSpace(in.TargetStage); target != "" && target != nextStage {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("严禁跳步推进：当前阶段 %s 下一步须为 %s，不可直接进入 %s", row.Stage, nextStage, target))
		return
	}

	if in.ParticipantCount != nil {
		if *in.ParticipantCount <= 0 {
			resp.Fail(c, http.StatusBadRequest, "参演人数须大于 0")
			return
		}
		row.ParticipantCount = *in.ParticipantCount
	}
	if in.ResponseMinutes != nil {
		if !t48BudSafFinite(*in.ResponseMinutes) || *in.ResponseMinutes < 0 {
			resp.Fail(c, http.StatusBadRequest, "响应耗时不得为负数")
			return
		}
		row.ResponseMinutes = t48BudSafRound2(*in.ResponseMinutes)
	}

	switch nextStage {
	case "executed":
		ad := strings.TrimSpace(in.ActualDate)
		if ad == "" {
			ad = bizNow().Format("2006-01-02")
		} else if !t48BudSafValidDate(ad) {
			resp.Fail(c, http.StatusBadRequest, "实际演练日期格式须为 YYYY-MM-DD")
			return
		}
		row.ActualDate = ad
	case "evaluated":
		if in.Score == nil || !t48BudSafFinite(*in.Score) || *in.Score < 1 || *in.Score > 100 {
			resp.Fail(c, http.StatusBadRequest, "进入评估阶段必须填写 1~100 之间的演练评估得分")
			return
		}
		issues := t48BudSafClip(in.IssuesFound, 1024)
		if issues == "" {
			resp.Fail(c, http.StatusBadRequest, "进入评估阶段必须填写暴露问题清单 issuesFound")
			return
		}
		row.Score = t48BudSafRound2(*in.Score)
		row.IssuesFound = issues
		ev := t48BudSafClip(in.EvaluatorName, 64)
		if ev == "" {
			ev = t48BudSafActor(c)
		}
		row.EvaluatorName = ev
	case "improved":
		actions := t48BudSafClip(in.ImproveActions, 1024)
		vNote := t48BudSafClip(in.VerifyNote, 512)
		if actions == "" || vNote == "" {
			resp.Fail(c, http.StatusBadRequest, "进入改进闭环阶段必须填写整改改进措施 improveActions 与复核验证说明 verifyNote")
			return
		}
		row.ImproveActions = actions
		row.VerifyNote = vNote
	}

	row.Stage = nextStage
	row.StatusLabel = t48BudSafDrillLabels[nextStage]
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "推进应急演练阶段失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- T49 深度子表与详情接口

// 1) 全面预算详情与逐笔明细/调剂审批
func (h *H) t49BudSafBudgetDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48AnnualBudget
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "全面预算条目不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站全面预算详情")
		return
	}
	names := t48BudSafPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = names[row.PlantID]

	var txns []T49BudgetTxn
	h.DB.Where("budget_id = ?", row.ID).Order("txn_date DESC, id DESC").Find(&txns)
	var pendingCnt int
	var approvedExp, approvedCom, approvedAdd, approvedCut float64
	for i := range txns {
		txns[i].PlantName = names[txns[i].PlantID]
		if txns[i].TxnStatus == "submitted" {
			pendingCnt++
		}
		if txns[i].TxnStatus == "approved" {
			switch txns[i].TxnType {
			case "expense":
				approvedExp += txns[i].AmountWan
			case "commit":
				approvedCom += txns[i].AmountWan
			case "adjust_add":
				approvedAdd += txns[i].AmountWan
			case "adjust_cut":
				approvedCut += txns[i].AmountWan
			}
		}
	}
	remaining := t48BudSafRound2(row.AnnualBudgetWan - row.ExecutedWan - row.CommittedWan)
	resp.OK(c, gin.H{
		"budget":       row,
		"txns":         txns,
		"remainingWan": remaining,
		"summary": gin.H{
			"totalTxns":       len(txns),
			"pendingCount":    pendingCnt,
			"approvedExpense": t48BudSafRound2(approvedExp),
			"approvedCommit":  t48BudSafRound2(approvedCom),
			"approvedAdd":     t48BudSafRound2(approvedAdd),
			"approvedCut":     t48BudSafRound2(approvedCut),
		},
	})
}

func (h *H) t49BudSafBudgetTxnList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49BudgetTxn{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49BudgetTxn{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "预算明细")
	if !ok {
		return
	}
	if bid := strings.TrimSpace(c.Query("budgetId")); bid != "" {
		if v, err := strconv.ParseUint(bid, 10, 32); err == nil && v > 0 {
			q = q.Where("budget_id = ?", v)
		}
	}
	if tt := strings.TrimSpace(c.Query("txnType")); tt != "" {
		q = q.Where("txn_type = ?", tt)
	}
	if ts := strings.TrimSpace(c.Query("txnStatus")); ts != "" {
		q = q.Where("txn_status = ?", ts)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(txn_code LIKE ? OR budget_code LIKE ? OR ref_doc_no LIKE ? OR summary LIKE ? OR applicant_name LIKE ?)", lk, lk, lk, lk, lk)
	}
	var all []T49BudgetTxn
	q.Order("txn_date DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t49BudSafBudgetTxnCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		TxnCode       string  `json:"txnCode"`
		BudgetID      uint    `json:"budgetId"`
		TxnType       string  `json:"txnType"`
		AmountWan     float64 `json:"amountWan"`
		RefDocNo      string  `json:"refDocNo"`
		Summary       string  `json:"summary"`
		ApplicantName string  `json:"applicantName"`
		TxnDate       string  `json:"txnDate"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "预算明细参数格式不正确")
		return
	}
	if in.BudgetID == 0 {
		resp.Fail(c, http.StatusBadRequest, "必须指定关联预算条目 budgetId")
		return
	}
	var budget T48AnnualBudget
	if h.DB.Limit(1).Find(&budget, in.BudgetID); budget.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "关联全面预算条目不存在")
		return
	}
	if !bizHasPlant(sc, budget.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站发起预算明细或调剂申请")
		return
	}
	if budget.Status == "locked" {
		resp.Fail(c, http.StatusBadRequest, "该预算条目已锁定，禁止发起支出或调剂申请")
		return
	}
	tt := strings.TrimSpace(in.TxnType)
	if !t49BudSafTxnTypes[tt] {
		resp.Fail(c, http.StatusBadRequest, "单据类型须为 expense、commit、adjust_add 或 adjust_cut")
		return
	}
	if !t48BudSafFinite(in.AmountWan) || in.AmountWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "金额须大于 0（万元）")
		return
	}
	summary := t48BudSafClip(in.Summary, 512)
	if summary == "" {
		resp.Fail(c, http.StatusBadRequest, "业务摘要 summary 为必填项")
		return
	}
	if tt == "adjust_cut" && budget.AnnualBudgetWan-in.AmountWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("核减金额 %.2f 万元将导致年度预算 %.2f 万元降至 0 或负数", in.AmountWan, budget.AnnualBudgetWan))
		return
	}
	txnDate := strings.TrimSpace(in.TxnDate)
	if txnDate == "" {
		txnDate = bizNow().Format("2006-01-02")
	} else if !t48BudSafValidDate(txnDate) {
		resp.Fail(c, http.StatusBadRequest, "单据日期格式须为 YYYY-MM-DD")
		return
	}
	applicant := t48BudSafClip(in.ApplicantName, 64)
	if applicant == "" {
		applicant = t48BudSafActor(c)
	}
	code := t48BudSafClip(in.TxnCode, 48)
	if code == "" {
		code = t48BudSafNextCode("BGT")
	}
	var dup int64
	h.DB.Model(&T49BudgetTxn{}).Where("txn_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "预算明细单号已存在")
		return
	}
	row := T49BudgetTxn{
		TxnCode:       code,
		PlantID:       budget.PlantID,
		BudgetID:      budget.ID,
		BudgetCode:    budget.BudgetCode,
		TxnType:       tt,
		AmountWan:     t48BudSafRound2(in.AmountWan),
		RefDocNo:      t48BudSafClip(in.RefDocNo, 64),
		Summary:       summary,
		ApplicantName: applicant,
		TxnStatus:     "submitted",
		TxnDate:       txnDate,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建预算明细申请失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t49BudSafBudgetTxnApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var txn T49BudgetTxn
	if h.DB.Limit(1).Find(&txn, id); txn.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "预算明细申请单不存在")
		return
	}
	if !bizHasPlant(sc, txn.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批该厂站预算明细")
		return
	}
	if txn.TxnStatus != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的单据允许批准")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48BudSafClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48BudSafActor(c)
	}
	// 硬门禁：同人禁自审
	if strings.TrimSpace(approver) == strings.TrimSpace(txn.ApplicantName) {
		resp.Fail(c, http.StatusBadRequest, "违反内控红线：申请人与审批人严禁为同一人")
		return
	}
	reviewNote := t48BudSafClip(in.ReviewNote, 512)
	if reviewNote == "" {
		reviewNote = "审核通过并已同步更新年度预算台账"
	}

	var budget T48AnnualBudget
	var bizErr string
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if tx.Limit(1).Find(&budget, txn.BudgetID); budget.ID == 0 {
			bizErr = "关联全面预算条目不存在"
			return gorm.ErrRecordNotFound
		}
		if budget.Status == "locked" {
			bizErr = "关联预算条目已锁定，禁止审批入账"
			return fmt.Errorf("budget locked")
		}
		switch txn.TxnType {
		case "expense":
			budget.ExecutedWan = t48BudSafRound2(budget.ExecutedWan + txn.AmountWan)
		case "commit":
			budget.CommittedWan = t48BudSafRound2(budget.CommittedWan + txn.AmountWan)
		case "adjust_add":
			budget.AnnualBudgetWan = t48BudSafRound2(budget.AnnualBudgetWan + txn.AmountWan)
		case "adjust_cut":
			next := t48BudSafRound2(budget.AnnualBudgetWan - txn.AmountWan)
			if next <= 0 {
				bizErr = fmt.Sprintf("核减金额 %.2f 万元将导致年度预算降至 %.2f 万元（须大于 0）", txn.AmountWan, next)
				return fmt.Errorf("budget cut invalid")
			}
			budget.AnnualBudgetWan = next
		default:
			bizErr = "未知的预算明细单据类型"
			return fmt.Errorf("invalid txn type")
		}
		t48BudSafCalcBudget(&budget)
		if err := tx.Save(&budget).Error; err != nil {
			return err
		}
		txn.TxnStatus = "approved"
		txn.ApproverName = approver
		txn.ReviewNote = reviewNote
		return tx.Save(&txn).Error
	})
	if err != nil {
		if bizErr != "" {
			resp.Fail(c, http.StatusBadRequest, bizErr)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "审批预算明细失败："+err.Error())
		return
	}
	pnames := t48BudSafPlantMap(h.DB, []uint{txn.PlantID})
	txn.PlantName = pnames[txn.PlantID]
	budget.PlantName = pnames[budget.PlantID]
	resp.OK(c, gin.H{"txn": txn, "budget": budget})
}

func (h *H) t49BudSafBudgetTxnReject(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var txn T49BudgetTxn
	if h.DB.Limit(1).Find(&txn, id); txn.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "预算明细申请单不存在")
		return
	}
	if !bizHasPlant(sc, txn.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回该厂站预算明细")
		return
	}
	if txn.TxnStatus != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批（submitted）状态的单据允许驳回")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "驳回参数格式不正确")
		return
	}
	approver := t48BudSafClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48BudSafActor(c)
	}
	if strings.TrimSpace(approver) == strings.TrimSpace(txn.ApplicantName) {
		resp.Fail(c, http.StatusBadRequest, "违反内控红线：申请人与审批人严禁为同一人")
		return
	}
	note := t48BudSafClip(in.ReviewNote, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "驳回意见 reviewNote 为必填项")
		return
	}
	txn.TxnStatus = "rejected"
	txn.ApproverName = approver
	txn.ReviewNote = note
	if err := h.DB.Save(&txn).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回预算明细失败："+err.Error())
		return
	}
	txn.PlantName = t48BudSafPlantMap(h.DB, []uint{txn.PlantID})[txn.PlantID]
	resp.OK(c, txn)
}

// 2) 吨水六维全成本详情与多期趋势
func (h *H) t49BudSafUnitCostDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48UnitWaterCost
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "吨水成本核算单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站吨水成本详情")
		return
	}
	names := t48BudSafPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = names[row.PlantID]

	var history []T48UnitWaterCost
	h.DB.Where("plant_id = ?", row.PlantID).Order("period ASC, id ASC").Find(&history)
	trend := make([]gin.H, 0, len(history))
	for _, r := range history {
		v := math.Max(r.VolumeWanM3, 1e-6)
		trend = append(trend, gin.H{
			"id":            r.ID,
			"period":        r.Period,
			"volumeWanM3":   r.VolumeWanM3,
			"totalCostWan":  r.TotalCostWan,
			"unitCostYuan":  r.UnitCostYuan,
			"benchmarkYuan": r.BenchmarkYuan,
			"variancePct":   r.VariancePct,
			"power":         t48BudSafRound4(r.PowerCostWan / v),
			"chem":          t48BudSafRound4(r.ChemCostWan / v),
			"labor":         t48BudSafRound4(r.LaborCostWan / v),
			"maint":         t48BudSafRound4(r.MaintCostWan / v),
			"sludgeOrRaw":   t48BudSafRound4(r.SludgeOrRawCostWan / v),
			"deprecAdmin":   t48BudSafRound4(r.DeprecAdminCostWan / v),
		})
	}

	// 同类型厂站当期集团均值对标
	var peers []T48UnitWaterCost
	h.DB.Where("plant_id IN ? AND plant_type = ? AND period = ?", sc.PlantIDs, row.PlantType, row.Period).Find(&peers)
	var peerVol, peerCost float64
	for _, p := range peers {
		peerVol += p.VolumeWanM3
		peerCost += p.TotalCostWan
	}
	peerAvg := row.UnitCostYuan
	if peerVol > 0 {
		peerAvg = t48BudSafRound4(peerCost / peerVol)
	}
	vol := math.Max(row.VolumeWanM3, 1e-6)
	tot := math.Max(row.TotalCostWan, 1e-6)
	dimItem := func(key, label string, amt float64) gin.H {
		return gin.H{
			"key":       key,
			"label":     label,
			"amountWan": amt,
			"unitYuan":  t48BudSafRound4(amt / vol),
			"sharePct":  t48BudSafRound2(amt / tot * 100.0),
		}
	}
	sludgeLabel := "污泥处置费"
	if row.PlantType == "water_supply" {
		sludgeLabel = "原水费/水资源税"
	}
	composition := []gin.H{
		dimItem("power", "电费", row.PowerCostWan),
		dimItem("chem", "药剂费", row.ChemCostWan),
		dimItem("labor", "人工成本", row.LaborCostWan),
		dimItem("maint", "维修大修", row.MaintCostWan),
		dimItem("sludgeOrRaw", sludgeLabel, row.SludgeOrRawCostWan),
		dimItem("deprecAdmin", "折旧及管理费", row.DeprecAdminCostWan),
	}
	unitDiffBench := t48BudSafRound4(row.UnitCostYuan - row.BenchmarkYuan)
	annualizedImpact := t48BudSafRound2((row.BenchmarkYuan - row.UnitCostYuan) * row.VolumeWanM3 * 12.0)

	resp.OK(c, gin.H{
		"unitCost":    row,
		"trend":       trend,
		"composition": composition,
		"benchmarks": gin.H{
			"benchmarkYuan":       row.BenchmarkYuan,
			"unitVsBenchmarkYuan": unitDiffBench,
			"peerAvgUnitYuan":     peerAvg,
			"unitVsPeerYuan":      t48BudSafRound4(row.UnitCostYuan - peerAvg),
			"annualizedImpactWan": annualizedImpact,
		},
	})
}

// 3) 应收账龄详情与催收/回款流水
func (h *H) t49BudSafArDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ArAgingLedger
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应收账龄台账不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站应收账龄详情")
		return
	}
	names := t48BudSafPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = names[row.PlantID]

	var logs []T49ArDunningLog
	h.DB.Where("ledger_id = ?", row.ID).Order("action_date DESC, id DESC").Find(&logs)
	var collectSum float64
	var dunningCount, collectCount int
	for i := range logs {
		logs[i].PlantName = names[logs[i].PlantID]
		if logs[i].ActionType == "collect" {
			collectSum += logs[i].AmountWan
			collectCount++
		} else {
			dunningCount++
		}
	}
	resp.OK(c, gin.H{
		"ledger": row,
		"logs":   logs,
		"summary": gin.H{
			"totalLogs":    len(logs),
			"dunningCount": dunningCount,
			"collectCount": collectCount,
			"collectedSum": t48BudSafRound2(collectSum),
		},
		"badDebtFormula": fmt.Sprintf("未收余额 %.2f 万 × 账龄档 %s 天对应计提率 %.0f%% = 坏账准备 %.2f 万",
			row.OutstandingWan, row.AgingBucket, row.BadDebtRatePct, row.BadDebtProvisionWan),
	})
}

func (h *H) t49BudSafArDunningLogList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49ArDunningLog{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49ArDunningLog{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "催收流水")
	if !ok {
		return
	}
	if lid := strings.TrimSpace(c.Query("ledgerId")); lid != "" {
		if v, err := strconv.ParseUint(lid, 10, 32); err == nil && v > 0 {
			q = q.Where("ledger_id = ?", v)
		}
	}
	if at := strings.TrimSpace(c.Query("actionType")); at != "" {
		q = q.Where("action_type = ?", at)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(log_code LIKE ? OR ledger_code LIKE ? OR contact_person LIKE ? OR voucher_no LIKE ? OR result_note LIKE ?)", lk, lk, lk, lk, lk)
	}
	var all []T49ArDunningLog
	q.Order("action_date DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

// 4) 变配电电气两票 GB 26860 票面详情与倒闸票逐项唱票打钩
func (h *H) t49BudSafTicketDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站电气两票详情")
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	steps, err := t48BudSafParseSteps(row.SwitchStepsJson)
	if err != nil {
		steps = []t48BudSafSwitchStep{}
	}
	doneCnt := 0
	for _, st := range steps {
		if st.Done {
			doneCnt++
		}
	}
	var wo any
	if row.WorkOrderID > 0 && h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var w model.WorkOrder
		if h.DB.Limit(1).Find(&w, row.WorkOrderID); w.ID > 0 {
			wo = w
		}
	}
	timeline := []gin.H{
		{"stage": "draft", "label": "编制草稿", "time": row.CreatedAt.Format("2006-01-02 15:04"), "actor": row.LeaderName, "done": true},
		{"stage": "issued", "label": "审查签发", "time": "", "actor": row.IssuerName, "done": row.IssuedAt != nil},
		{"stage": "permitted", "label": "开工许可", "time": "", "actor": row.PermitterName, "done": row.PermittedAt != nil},
		{"stage": "executing", "label": "现场执行", "time": "", "actor": row.GuardianName, "done": row.Status == "executing" || row.Status == "closed"},
		{"stage": "closed", "label": "终结归档", "time": "", "actor": row.PermitterName, "done": row.ClosedAt != nil},
	}
	if row.IssuedAt != nil {
		timeline[1]["time"] = row.IssuedAt.Format("2006-01-02 15:04")
	}
	if row.PermittedAt != nil {
		timeline[2]["time"] = row.PermittedAt.Format("2006-01-02 15:04")
	}
	if row.ClosedAt != nil {
		timeline[4]["time"] = row.ClosedAt.Format("2006-01-02 15:04")
	}
	resp.OK(c, gin.H{
		"ticket":          row,
		"switchSteps":     steps,
		"doneSteps":       doneCnt,
		"totalSteps":      len(steps),
		"groundConfirmed": row.GroundConfirmed,
		"workOrder":       wo,
		"timeline":        timeline,
	})
}

func (h *H) t49BudSafTicketToggleStep(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48ElectricTwoTicket
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电气两票不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站电气两票")
		return
	}
	if row.TicketType != "switch_op" {
		resp.Fail(c, http.StatusBadRequest, "仅倒闸操作票支持逐项唱票打钩确认")
		return
	}
	if row.Status != "permitted" && row.Status != "executing" {
		resp.Fail(c, http.StatusBadRequest, "仅已许可或执行中的倒闸操作票允许逐项确认步骤")
		return
	}
	var in struct {
		Seq       int    `json:"seq"`
		Done      *bool  `json:"done"`
		CheckedBy string `json:"checkedBy"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Seq <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请提供有效的操作步骤序号 seq")
		return
	}
	steps, err := t48BudSafParseSteps(row.SwitchStepsJson)
	if err != nil || len(steps) == 0 {
		resp.Fail(c, http.StatusBadRequest, "倒闸操作步骤数据异常")
		return
	}
	actor := t48BudSafClip(in.CheckedBy, 64)
	if actor == "" {
		actor = t48BudSafActor(c)
		if row.GuardianName != "" && !strings.Contains(actor, row.GuardianName) {
			actor = fmt.Sprintf("%s（监护:%s）", actor, row.GuardianName)
		}
	}
	found := false
	nowStr := bizNow().Format("2006-01-02 15:04:05")
	doneCnt := 0
	for i := range steps {
		if steps[i].Seq == in.Seq {
			found = true
			nextDone := !steps[i].Done
			if in.Done != nil {
				nextDone = *in.Done
			}
			steps[i].Done = nextDone
			if nextDone {
				steps[i].CheckedAt = nowStr
				steps[i].CheckedBy = t48BudSafClip(actor, 64)
			} else {
				steps[i].CheckedAt = ""
				steps[i].CheckedBy = ""
			}
		}
		if steps[i].Done {
			doneCnt++
		}
	}
	if !found {
		resp.Fail(c, http.StatusNotFound, fmt.Sprintf("未找到第 %d 步倒闸操作项", in.Seq))
		return
	}
	row.SwitchStepsJson = t48BudSafMarshalSteps(steps)
	if row.Status == "permitted" && doneCnt > 0 {
		row.Status = "executing"
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新倒闸操作步骤失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{
		"ticket":      row,
		"switchSteps": steps,
		"doneSteps":   doneCnt,
		"totalSteps":  len(steps),
	})
}

// 5) 应急演练详情与暴露问题整改跟踪子表
func (h *H) t49BudSafDrillDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T48EmergencyDrill
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急演练记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站应急演练详情")
		return
	}
	names := t48BudSafPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = names[row.PlantID]

	var issues []T49DrillIssue
	h.DB.Where("drill_id = ?", row.ID).Order("id DESC").Find(&issues)
	var openCnt, rectCnt, verCnt int
	for i := range issues {
		issues[i].PlantName = names[issues[i].PlantID]
		switch issues[i].IssueStatus {
		case "verified":
			verCnt++
		case "rectified":
			rectCnt++
		default:
			openCnt++
		}
	}
	var closeRate any
	if len(issues) > 0 {
		closeRate = t48BudSafRound2(float64(verCnt) / float64(len(issues)) * 100.0)
	}
	resp.OK(c, gin.H{
		"drill":  row,
		"issues": issues,
		"issueStats": gin.H{
			"total":        len(issues),
			"open":         openCnt,
			"rectified":    rectCnt,
			"verified":     verCnt,
			"closeRatePct": closeRate,
		},
	})
}

func (h *H) t49BudSafDrillIssueList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49DrillIssue{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49DrillIssue{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t48BudSafCheckPlantQuery(c, sc, q, "演练问题")
	if !ok {
		return
	}
	if did := strings.TrimSpace(c.Query("drillId")); did != "" {
		if v, err := strconv.ParseUint(did, 10, 32); err == nil && v > 0 {
			q = q.Where("drill_id = ?", v)
		}
	}
	if st := strings.TrimSpace(c.Query("issueStatus")); st != "" && t49BudSafIssueStatuses[st] {
		q = q.Where("issue_status = ?", st)
	}
	if sev := strings.TrimSpace(c.Query("severity")); sev != "" && t49BudSafSeverities[sev] {
		q = q.Where("severity = ?", sev)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(issue_code LIKE ? OR drill_code LIKE ? OR issue_desc LIKE ? OR owner_name LIKE ? OR owner_dept LIKE ?)", lk, lk, lk, lk, lk)
	}
	var all []T49DrillIssue
	q.Order("due_date ASC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t48BudSafPageSlice(all, page, size)
	names := t48BudSafPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t49BudSafDrillIssueCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		IssueCode     string `json:"issueCode"`
		DrillID       uint   `json:"drillId"`
		IssueDesc     string `json:"issueDesc"`
		Severity      string `json:"severity"`
		OwnerDept     string `json:"ownerDept"`
		OwnerName     string `json:"ownerName"`
		DueDate       string `json:"dueDate"`
		RectifyAction string `json:"rectifyAction"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "演练问题参数格式不正确")
		return
	}
	if in.DrillID == 0 {
		resp.Fail(c, http.StatusBadRequest, "必须指定关联演练记录 drillId")
		return
	}
	var drill T48EmergencyDrill
	if h.DB.Limit(1).Find(&drill, in.DrillID); drill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "关联应急演练记录不存在")
		return
	}
	if !bizHasPlant(sc, drill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新增演练暴露问题")
		return
	}
	desc := t48BudSafClip(in.IssueDesc, 512)
	owner := t48BudSafClip(in.OwnerName, 64)
	if desc == "" || owner == "" {
		resp.Fail(c, http.StatusBadRequest, "问题描述与整改责任人不能为空")
		return
	}
	sev := strings.TrimSpace(in.Severity)
	if sev == "" {
		sev = "medium"
	}
	if !t49BudSafSeverities[sev] {
		resp.Fail(c, http.StatusBadRequest, "严重等级须为 high、medium 或 low")
		return
	}
	due := strings.TrimSpace(in.DueDate)
	if due == "" {
		due = bizNow().AddDate(0, 0, 14).Format("2006-01-02")
	} else if !t48BudSafValidDate(due) {
		resp.Fail(c, http.StatusBadRequest, "整改期限格式须为 YYYY-MM-DD")
		return
	}
	code := t48BudSafClip(in.IssueCode, 48)
	if code == "" {
		code = t48BudSafNextCode("DI")
	}
	var dup int64
	h.DB.Model(&T49DrillIssue{}).Where("issue_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "演练问题编码已存在")
		return
	}
	rectify := t48BudSafClip(in.RectifyAction, 512)
	status := "open"
	if rectify != "" {
		status = "rectified"
	}
	row := T49DrillIssue{
		IssueCode:     code,
		PlantID:       drill.PlantID,
		DrillID:       drill.ID,
		DrillCode:     drill.DrillCode,
		IssueDesc:     desc,
		Severity:      sev,
		OwnerDept:     t48BudSafClip(in.OwnerDept, 64),
		OwnerName:     owner,
		DueDate:       due,
		RectifyAction: rectify,
		IssueStatus:   status,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建演练暴露问题失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t49BudSafDrillIssueVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48BudSafID(c)
	if !ok {
		return
	}
	var row T49DrillIssue
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练暴露问题不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权复核该厂站演练暴露问题")
		return
	}
	if row.IssueStatus == "verified" {
		resp.Fail(c, http.StatusBadRequest, "该问题已完成异人复核闭环，无需重复操作")
		return
	}
	var in struct {
		Action        string `json:"action"` // rectify|verify（默认 verify）
		RectifyAction string `json:"rectifyAction"`
		VerifyNote    string `json:"verifyNote"`
		VerifierName  string `json:"verifierName"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "整改复核参数格式不正确")
		return
	}
	if s := t48BudSafClip(in.RectifyAction, 512); s != "" {
		row.RectifyAction = s
	}
	if strings.TrimSpace(row.RectifyAction) == "" {
		resp.Fail(c, http.StatusBadRequest, "整改措施 rectifyAction 不能为空")
		return
	}
	if strings.TrimSpace(in.Action) == "rectify" {
		row.IssueStatus = "rectified"
		if err := h.DB.Save(&row).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "登记问题整改失败："+err.Error())
			return
		}
		row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
		resp.OK(c, row)
		return
	}
	verifier := t48BudSafClip(in.VerifierName, 64)
	if verifier == "" {
		verifier = t48BudSafActor(c)
	}
	if strings.TrimSpace(verifier) == strings.TrimSpace(row.OwnerName) {
		resp.Fail(c, http.StatusBadRequest, "违反安全闭环红线：整改责任人与复核人严禁为同一人")
		return
	}
	vNote := t48BudSafClip(in.VerifyNote, 512)
	if vNote == "" {
		resp.Fail(c, http.StatusBadRequest, "复核验证结论 verifyNote 为必填项")
		return
	}
	row.VerifierName = verifier
	row.VerifyNote = vNote
	row.IssueStatus = "verified"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "复核关闭演练问题失败："+err.Error())
		return
	}
	row.PlantName = t48BudSafPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等初始化（含严格空库守卫）

// PolishT48BudgetSafetyDemoData 在存在厂站数据时按唯一编码幂等写入逼真水务业财与电气两票演练数据。
// 空库守卫：db == nil、无 plants 表或 plants 为 0 行时直接返回 nil，绝不建表或写入任何记录。
func PolishT48BudgetSafetyDemoData(db *gorm.DB) error {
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
		&T48AnnualBudget{},
		&T48UnitWaterCost{},
		&T48ArAgingLedger{},
		&T48ElectricTwoTicket{},
		&T48EmergencyDrill{},
		&T49BudgetTxn{},
		&T49ArDunningLog{},
		&T49DrillIssue{},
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
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc)
	curPeriod := firstOfMonth.Format("2006-01")
	prevPeriod := firstOfMonth.AddDate(0, -1, 0).Format("2006-01")
	prev2Period := firstOfMonth.AddDate(0, -2, 0).Format("2006-01")
	tIss1 := now.Add(-18 * time.Hour)
	tIss2 := now.Add(-12 * time.Hour)
	tPerm2 := now.Add(-10 * time.Hour)
	tIss3 := now.Add(-36 * time.Hour)
	tPerm3 := now.Add(-34 * time.Hour)
	tClose3 := now.Add(-30 * time.Hour)
	tIss4 := now.Add(-8 * time.Hour)
	tPerm4 := now.Add(-6 * time.Hour)
	tDun1 := now.Add(-72 * time.Hour)
	tDun2 := now.Add(-24 * time.Hour)
	tConf1 := now.Add(-5 * 24 * time.Hour)
	tConf2 := now.Add(-35 * 24 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 全面预算 12 条（红灯 2 项 / 黄灯 4 项 / 绿灯 6 项）
		budgetSeeds := []T48AnnualBudget{
			{
				BudgetCode: "BG-2026-CN-01", PlantID: pAt(0).ID, BudgetYear: 2026,
				CostCenter: "污水运营", Category: "电费", AnnualBudgetWan: 1280.00,
				ExecutedWan: 965.40, CommittedWan: 142.60, OwnerName: "陈志远",
				Status: "active", Note: "迎峰度夏期间鼓风机电耗处于黄灯预警区间，已启动谷电蓄能优化。",
			},
			{
				BudgetCode: "BG-2026-CN-02", PlantID: pAt(0).ID, BudgetYear: 2026,
				CostCenter: "污水运营", Category: "药剂费", AnnualBudgetWan: 620.00,
				ExecutedWan: 548.20, CommittedWan: 98.50, OwnerName: "赵雪梅",
				Status: "active", Note: "汛期进水总氮负荷波动加大，乙酸钠投加量上升导致超支 4.31%。",
			},
			{
				BudgetCode: "BG-2026-CN-03", PlantID: pAt(0).ID, BudgetYear: 2026,
				CostCenter: "污水运营", Category: "污泥处置", AnnualBudgetWan: 460.00,
				ExecutedWan: 318.00, CommittedWan: 46.00, OwnerName: "陈志远",
				Status: "active", Note: "板框压滤含水率降至 58%，外运处置单价稳定受控。",
			},
			{
				BudgetCode: "BG-2026-CB-01", PlantID: pAt(1).ID, BudgetYear: 2026,
				CostCenter: "制水生产", Category: "维修大修", AnnualBudgetWan: 480.00,
				ExecutedWan: 292.00, CommittedWan: 64.00, OwnerName: "周明辉",
				Status: "active", Note: "全年按大修滚动计划稳步执行。",
			},
			{
				BudgetCode: "BG-2026-CB-02", PlantID: pAt(1).ID, BudgetYear: 2026,
				CostCenter: "管网养护", Category: "人工成本", AnnualBudgetWan: 560.00,
				ExecutedWan: 438.00, CommittedWan: 52.00, OwnerName: "林晓峰",
				Status: "active", Note: "第四季度抢修值班补贴已纳入承诺金额管控。",
			},
			{
				BudgetCode: "BG-2026-CB-03", PlantID: pAt(1).ID, BudgetYear: 2026,
				CostCenter: "制水生产", Category: "电费", AnnualBudgetWan: 920.00,
				ExecutedWan: 650.00, CommittedWan: 78.00, OwnerName: "周明辉",
				Status: "active", Note: "送水泵房变频改造节电成效显著，保持绿灯受控。",
			},
			{
				BudgetCode: "BG-2026-PJ-01", PlantID: pAt(2).ID, BudgetYear: 2026,
				CostCenter: "泵站运行", Category: "污泥处置", AnnualBudgetWan: 390.00,
				ExecutedWan: 268.50, CommittedWan: 41.20, OwnerName: "沈建国",
				Status: "active", Note: "与城东建材处置协议稳定履行，费用可控。",
			},
			{
				BudgetCode: "BG-2026-PJ-02", PlantID: pAt(2).ID, BudgetYear: 2026,
				CostCenter: "管网养护", Category: "维修大修", AnnualBudgetWan: 310.00,
				ExecutedWan: 288.40, CommittedWan: 42.60, OwnerName: "沈建国",
				Status: "active", Note: "老旧主干管冬季两次抢修及顶管置换导致超支 6.77%，已发起追加审批。",
			},
			{
				BudgetCode: "BG-2026-PJ-03", PlantID: pAt(2).ID, BudgetYear: 2026,
				CostCenter: "泵站运行", Category: "电费", AnnualBudgetWan: 540.00,
				ExecutedWan: 420.00, CommittedWan: 62.00, OwnerName: "孙家豪",
				Status: "active", Note: "冬季枯水期进水提升扬程升高，处于黄灯预警区间。",
			},
			{
				BudgetCode: "BG-2026-GX-01", PlantID: pAt(3).ID, BudgetYear: 2026,
				CostCenter: "机关管理", Category: "管理费", AnnualBudgetWan: 210.00,
				ExecutedWan: 148.60, CommittedWan: 18.40, OwnerName: "顾文静",
				Status: "locked", Note: "年度管理费预算已通过集团预算委锁定审批。",
			},
			{
				BudgetCode: "BG-2026-GX-02", PlantID: pAt(3).ID, BudgetYear: 2026,
				CostCenter: "制水生产", Category: "药剂费", AnnualBudgetWan: 420.00,
				ExecutedWan: 336.00, CommittedWan: 40.00, OwnerName: "顾文静",
				Status: "active", Note: "次氯酸钠及 PAC 冬季低温投加量略升，进入黄灯管控。",
			},
			{
				BudgetCode: "BG-2026-GX-03", PlantID: pAt(3).ID, BudgetYear: 2026,
				CostCenter: "机关管理", Category: "折旧摊销", AnnualBudgetWan: 880.00,
				ExecutedWan: 640.00, CommittedWan: 20.00, OwnerName: "顾文静",
				Status: "active", Note: "年度固定资产折旧与无形资产摊销按月均匀计提。",
			},
		}
		budgetByCode := map[string]T48AnnualBudget{}
		for _, r := range budgetSeeds {
			t48BudSafCalcBudget(&r)
			var existing T48AnnualBudget
			if err := tx.Where("budget_code = ?", r.BudgetCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
				existing = r
			}
			budgetByCode[existing.BudgetCode] = existing
		}

		// 1b. 全面预算逐笔明细与调剂审批 16 条（含 2 笔待审批预算追加单）
		txnSeeds := []struct {
			code, bCode, tType, ref, summary, app, apr, status, date, rNote string
			amt                                                             float64
		}{
			{"BGT-202612-001", "BG-2026-CN-01", "expense", "FP-DL-202610", "10 月份主厂区工业电费结算付款", "陈志远", "顾文静", "approved", prev2Period + "-28", "核对国网电费账单无误", 182.40},
			{"BGT-202612-002", "BG-2026-CN-01", "expense", "FP-DL-202611", "11 月份鼓风机与提升泵房电费结算", "陈志远", "顾文静", "approved", prevPeriod + "-27", "峰谷电价执行核验通过", 174.80},
			{"BGT-202612-003", "BG-2026-CN-01", "commit", "HT-DL-202612", "12 月份迎峰度冬暂估电费合同承诺", "陈志远", "顾文静", "approved", curPeriod + "-05", "已纳入月度资金计划", 142.60},
			{"BGT-202612-004", "BG-2026-CN-02", "expense", "FK-YJ-202611", "乙酸钠碳源应急采购结算单", "赵雪梅", "顾文静", "approved", prevPeriod + "-20", "水质总氮波动应急保供", 96.50},
			{"BGT-202612-005", "BG-2026-CN-02", "commit", "HT-YJ-202612", "Q4 复合碳源框架补充协议承诺额", "赵雪梅", "顾文静", "approved", curPeriod + "-02", "按招标框架价执行", 98.50},
			{"BGT-202612-006", "BG-2026-CN-02", "adjust_add", "SQ-TJ-2026-01", "因进水总氮超标申请追加药剂费预算 85 万元", "赵雪梅", "", "submitted", curPeriod + "-16", "", 85.00},
			{"BGT-202612-007", "BG-2026-CN-03", "expense", "JS-WN-202611", "11 月污泥压滤外运与焚烧处置结算", "陈志远", "顾文静", "approved", prevPeriod + "-25", "凭电子联单及过磅单核销", 62.40},
			{"BGT-202612-008", "BG-2026-CB-01", "expense", "WX-2026-088", "2# 澄清池刮泥机减速箱大修结算", "周明辉", "顾文静", "approved", prevPeriod + "-18", "验收合格转固/核销", 48.00},
			{"BGT-202612-009", "BG-2026-CB-02", "commit", "HT-RG-202612", "第四季度管网抢修班组加班及津贴预提", "林晓峰", "顾文静", "approved", curPeriod + "-03", "人资部门核定口径", 52.00},
			{"BGT-202612-010", "BG-2026-CB-03", "expense", "FP-CB-202611", "城北厂 11 月送水泵房电费结算", "周明辉", "顾文静", "approved", prevPeriod + "-26", "变频改造后同比降耗 6.2%", 108.50},
			{"BGT-202612-011", "BG-2026-PJ-01", "expense", "JS-PJ-202611", "泵站栅渣及沉砂外运处置费用", "沈建国", "顾文静", "approved", prevPeriod + "-24", "处置单位发票已入账", 38.20},
			{"BGT-202612-012", "BG-2026-PJ-02", "expense", "QX-PJ-202612", "DN800 污水压力主干管爆管抢修结算", "沈建国", "顾文静", "approved", curPeriod + "-08", "含顶管应急施工与降水费用", 74.60},
			{"BGT-202612-013", "BG-2026-PJ-02", "adjust_add", "SQ-TJ-2026-02", "主干管冬季应急抢修申请追加维修大修预算 60 万元", "沈建国", "", "submitted", curPeriod + "-18", "", 60.00},
			{"BGT-202612-014", "BG-2026-PJ-03", "commit", "HT-PJ-DL12", "冬季提升泵站谷峰电费合同承诺", "孙家豪", "顾文静", "approved", curPeriod + "-04", "按调度曲线估算", 62.00},
			{"BGT-202612-015", "BG-2026-GX-02", "adjust_cut", "SQ-HJ-2026-01", "PAC 集中采购降价拟核减部分富余药剂预算", "顾文静", "陈志远", "rejected", prevPeriod + "-15", "冬季低温期仍需保留应急余量，暂不核减", 30.00},
			{"BGT-202612-016", "BG-2026-GX-03", "expense", "JT-ZJ-202611", "11 月份厂站固定资产与管网折旧摊销", "顾文静", "陈志远", "approved", prevPeriod + "-30", "ERP 总账自动凭证核对一致", 73.50},
		}
		for _, s := range txnSeeds {
			bg, ok := budgetByCode[s.bCode]
			if !ok {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49BudgetTxn{}).Where("txn_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				row := T49BudgetTxn{
					TxnCode:       s.code,
					PlantID:       bg.PlantID,
					BudgetID:      bg.ID,
					BudgetCode:    bg.BudgetCode,
					TxnType:       s.tType,
					AmountWan:     s.amt,
					RefDocNo:      s.ref,
					Summary:       s.summary,
					ApplicantName: s.app,
					ApproverName:  s.apr,
					TxnStatus:     s.status,
					TxnDate:       s.date,
					ReviewNote:    s.rNote,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		// 2. 吨水六维全成本核算 12 条（4 厂连续 3 个月 2026-10 / 2026-11 / 2026-12，供水与污水双口径）
		costSeeds := []T48UnitWaterCost{
			// 厂0（污水厂）
			{
				CostCode: "UC-202610-CN", PlantID: pAt(0).ID, Period: prev2Period,
				PlantType: "wwtp", VolumeWanM3: 532.00,
				PowerCostWan: 114.40, ChemCostWan: 72.10, LaborCostWan: 96.00,
				MaintCostWan: 50.20, SludgeOrRawCostWan: 78.50, DeprecAdminCostWan: 134.00,
				BenchmarkYuan: 1.08, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf2, Note: "秋季水量平稳，吨水全成本优于集团标杆。",
			},
			{
				CostCode: "UC-202611-CN", PlantID: pAt(0).ID, Period: prevPeriod,
				PlantType: "wwtp", VolumeWanM3: 540.00,
				PowerCostWan: 118.80, ChemCostWan: 75.60, LaborCostWan: 97.20,
				MaintCostWan: 54.00, SludgeOrRawCostWan: 81.00, DeprecAdminCostWan: 135.00,
				BenchmarkYuan: 1.08, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf1, Note: "上月度污水吨水全成本经财务与运行联合复核归档。",
			},
			{
				CostCode: "UC-202612-CN", PlantID: pAt(0).ID, Period: curPeriod,
				PlantType: "wwtp", VolumeWanM3: 560.00,
				PowerCostWan: 126.50, ChemCostWan: 86.20, LaborCostWan: 98.40,
				MaintCostWan: 58.80, SludgeOrRawCostWan: 84.50, DeprecAdminCostWan: 136.20,
				BenchmarkYuan: 1.08, Status: "draft",
				Note: "当月暂估核算，碳源药耗较上月略有抬头。",
			},
			// 厂1（供水厂 - 原水费口径）
			{
				CostCode: "UC-202610-CB", PlantID: pAt(1).ID, Period: prev2Period,
				PlantType: "water_supply", VolumeWanM3: 605.00,
				PowerCostWan: 95.80, ChemCostWan: 41.20, LaborCostWan: 103.50,
				MaintCostWan: 47.00, SludgeOrRawCostWan: 145.20, DeprecAdminCostWan: 154.00,
				BenchmarkYuan: 0.99, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf2, Note: "原水费按实测取水量计提，制水综合单耗受控。",
			},
			{
				CostCode: "UC-202611-CB", PlantID: pAt(1).ID, Period: prevPeriod,
				PlantType: "water_supply", VolumeWanM3: 612.00,
				PowerCostWan: 97.40, ChemCostWan: 42.10, LaborCostWan: 104.20,
				MaintCostWan: 48.20, SludgeOrRawCostWan: 146.90, DeprecAdminCostWan: 154.50,
				BenchmarkYuan: 0.99, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf1, Note: "送水泵组变频优化后千吨水电耗环比下降 1.8%。",
			},
			{
				CostCode: "UC-202612-CB", PlantID: pAt(1).ID, Period: curPeriod,
				PlantType: "water_supply", VolumeWanM3: 620.00,
				PowerCostWan: 99.20, ChemCostWan: 43.40, LaborCostWan: 105.40,
				MaintCostWan: 49.60, SludgeOrRawCostWan: 148.80, DeprecAdminCostWan: 155.00,
				BenchmarkYuan: 0.99, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf1, Note: "供水原水费及水资源税计入原水维度，单位成本优于标杆。",
			},
			// 厂2（污水厂）
			{
				CostCode: "UC-202610-PJ", PlantID: pAt(2).ID, Period: prev2Period,
				PlantType: "wwtp", VolumeWanM3: 312.00,
				PowerCostWan: 74.20, ChemCostWan: 48.60, LaborCostWan: 66.00,
				MaintCostWan: 35.40, SludgeOrRawCostWan: 49.00, DeprecAdminCostWan: 82.00,
				BenchmarkYuan: 1.12, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf2, Note: "进水浓度平稳，单位运行成本略高于标杆。",
			},
			{
				CostCode: "UC-202611-PJ", PlantID: pAt(2).ID, Period: prevPeriod,
				PlantType: "wwtp", VolumeWanM3: 316.00,
				PowerCostWan: 76.10, ChemCostWan: 50.40, LaborCostWan: 66.50,
				MaintCostWan: 36.80, SludgeOrRawCostWan: 50.10, DeprecAdminCostWan: 82.60,
				BenchmarkYuan: 1.12, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf1, Note: "除磷药剂单耗小幅上行，需关注絮凝沉淀效率。",
			},
			{
				CostCode: "UC-202612-PJ", PlantID: pAt(2).ID, Period: curPeriod,
				PlantType: "wwtp", VolumeWanM3: 320.00,
				PowerCostWan: 78.40, ChemCostWan: 52.80, LaborCostWan: 67.20,
				MaintCostWan: 38.40, SludgeOrRawCostWan: 51.20, DeprecAdminCostWan: 83.20,
				BenchmarkYuan: 1.12, Status: "draft",
				Note: "待污泥过磅单结算完成后转正式核定。",
			},
			// 厂3（供水厂 - 原水费口径）
			{
				CostCode: "UC-202610-GX", PlantID: pAt(3).ID, Period: prev2Period,
				PlantType: "water_supply", VolumeWanM3: 410.00,
				PowerCostWan: 64.50, ChemCostWan: 29.80, LaborCostWan: 71.00,
				MaintCostWan: 31.20, SludgeOrRawCostWan: 96.40, DeprecAdminCostWan: 102.00,
				BenchmarkYuan: 0.98, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf2, Note: "管网漏损治理后供水单耗保持行业前列。",
			},
			{
				CostCode: "UC-202611-GX", PlantID: pAt(3).ID, Period: prevPeriod,
				PlantType: "water_supply", VolumeWanM3: 418.00,
				PowerCostWan: 66.00, ChemCostWan: 31.40, LaborCostWan: 71.80,
				MaintCostWan: 32.00, SludgeOrRawCostWan: 98.20, DeprecAdminCostWan: 102.50,
				BenchmarkYuan: 0.98, Status: "confirmed", ConfirmedBy: "财务资产部-顾文静",
				ConfirmedAt: &tConf1, Note: "原水浊度平稳，PAC 投加比维持低位。",
			},
			{
				CostCode: "UC-202612-GX", PlantID: pAt(3).ID, Period: curPeriod,
				PlantType: "water_supply", VolumeWanM3: 425.00,
				PowerCostWan: 68.10, ChemCostWan: 33.20, LaborCostWan: 72.50,
				MaintCostWan: 33.60, SludgeOrRawCostWan: 99.80, DeprecAdminCostWan: 103.00,
				BenchmarkYuan: 0.98, Status: "draft",
				Note: "低温低浊期助凝剂微增，待月末复核原水资源税回单。",
			},
		}
		for _, r := range costSeeds {
			t48BudSafCalcUnitCost(&r)
			var cnt int64
			if err := tx.Model(&T48UnitWaterCost{}).Where("cost_code = ?", r.CostCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 3. 应收账龄与坏账准备 10 条（覆盖全部 5 个账龄桶与 5 类客户）
		arSeeds := []T48ArAgingLedger{
			{
				LedgerCode: "AR-2026-KH-01", PlantID: pAt(0).ID,
				CustomerName: "苏州市吴中区财政局（污水服务费）", CustomerType: "gov_fiscal",
				ContractNo: "HT-WZ-2026-018", Period: curPeriod,
				ReceivableWan: 860.00, CollectedWan: 620.00, OverdueDays: 22,
				DunningStatus: "normal", OwnerName: "吴建华",
			},
			{
				LedgerCode: "AR-2026-GY-02", PlantID: pAt(0).ID,
				CustomerName: "苏州恒瑞电子印制线路板有限公司", CustomerType: "industrial",
				ContractNo: "HT-GY-2026-104", Period: prevPeriod,
				ReceivableWan: 145.00, CollectedWan: 60.00, OverdueDays: 68,
				DunningStatus: "reminded", LastDunningAt: &tDun1,
				LastDunningNote: "已发送书面缴款提示函，对方承诺月底前付清首笔 45 万元。", OwnerName: "徐丽华",
			},
			{
				LedgerCode: "AR-2026-SY-03", PlantID: pAt(1).ID,
				CustomerName: "太湖新城商业广场物业管理中心", CustomerType: "commercial",
				ContractNo: "HT-SY-2026-052", Period: "2026-08",
				ReceivableWan: 92.40, CollectedWan: 32.40, OverdueDays: 132,
				DunningStatus: "escalated", LastDunningAt: &tDun2,
				LastDunningNote: "财务负责人已完成现场对账约谈，拟于下周升级至总经办督办。", OwnerName: "徐丽华",
			},
			{
				LedgerCode: "AR-2026-JM-04", PlantID: pAt(2).ID,
				CustomerName: "城西片区居民供水代收资金池", CustomerType: "resident_pool",
				ContractNo: "HT-JM-2026-009", Period: "2026-05",
				ReceivableWan: 210.00, CollectedWan: 150.00, OverdueDays: 225,
				DunningStatus: "escalated", LastDunningAt: &tDun1,
				LastDunningNote: "部分老旧小区表具核对存在跨期挂账，已派驻催收专员跟进。", OwnerName: "吴建华",
			},
			{
				LedgerCode: "AR-2026-ZS-05", PlantID: pAt(3).ID,
				CustomerName: "江南热电联产有限公司（再生水）", CustomerType: "reclaimed",
				ContractNo: "HT-ZS-2025-077", Period: "2025-10",
				ReceivableWan: 120.00, CollectedWan: 40.00, OverdueDays: 410,
				DunningStatus: "legal", LastDunningAt: &tDun2,
				LastDunningNote: "已移交法务部发送律师函并准备诉讼保全材料。", OwnerName: "顾文静",
			},
			{
				LedgerCode: "AR-2026-ZS-06", PlantID: pAt(1).ID,
				CustomerName: "工业园区市政绿化和河道补水中心", CustomerType: "reclaimed",
				ContractNo: "HT-ZS-2026-011", Period: prevPeriod,
				ReceivableWan: 58.60, CollectedWan: 58.60, OverdueDays: 0,
				DunningStatus: "settled", OwnerName: "吴建华",
			},
			{
				LedgerCode: "AR-2026-KH-07", PlantID: pAt(2).ID,
				CustomerName: "高新区水务发展财政专户（管网运维费）", CustomerType: "gov_fiscal",
				ContractNo: "HT-GX-2026-033", Period: prevPeriod,
				ReceivableWan: 420.00, CollectedWan: 280.00, OverdueDays: 48,
				DunningStatus: "reminded", LastDunningAt: &tDun1,
				LastDunningNote: "已完成财政局绩效考核材料报送，预计本月拨付。", OwnerName: "吴建华",
			},
			{
				LedgerCode: "AR-2026-GY-08", PlantID: pAt(3).ID,
				CustomerName: "苏州华鑫精密镀膜科技有限公司", CustomerType: "industrial",
				ContractNo: "HT-GY-2026-119", Period: "2026-09",
				ReceivableWan: 84.00, CollectedWan: 24.00, OverdueDays: 105,
				DunningStatus: "reminded", LastDunningAt: &tDun2,
				LastDunningNote: "已电话联系对方财务主管，承诺分两期清偿。", OwnerName: "徐丽华",
			},
			{
				LedgerCode: "AR-2026-SY-09", PlantID: pAt(0).ID,
				CustomerName: "运河汇国际酒店管理有限公司", CustomerType: "commercial",
				ContractNo: "HT-SY-2026-071", Period: curPeriod,
				ReceivableWan: 46.50, CollectedWan: 20.00, OverdueDays: 14,
				DunningStatus: "normal", OwnerName: "徐丽华",
			},
			{
				LedgerCode: "AR-2026-JM-10", PlantID: pAt(1).ID,
				CustomerName: "城北安置小区总表代扣专户", CustomerType: "resident_pool",
				ContractNo: "HT-JM-2025-044", Period: "2025-11",
				ReceivableWan: 76.00, CollectedWan: 30.00, OverdueDays: 382,
				DunningStatus: "legal", LastDunningAt: &tDun2,
				LastDunningNote: "属地街道与法务正在协同推动历史欠费清缴。", OwnerName: "顾文静",
			},
		}
		arByCode := map[string]T48ArAgingLedger{}
		for _, r := range arSeeds {
			t48BudSafCalcAr(&r)
			var existing T48ArAgingLedger
			if err := tx.Where("ledger_code = ?", r.LedgerCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
				existing = r
			}
			arByCode[existing.LedgerCode] = existing
		}

		// 3b. 应收催收跟进与回款流水 14 条
		dunLogSeeds := []struct {
			code, lCode, aType, aDate, contact, pDate, voucher, op, note string
			amt                                                          float64
		}{
			{"DL-202612-001", "AR-2026-KH-01", "collect", curPeriod + "-03", "王处长", "", "YH-20261203-01", "吴建华", "财政专户第一批污水处理服务费到账", 620.00},
			{"DL-202612-002", "AR-2026-GY-02", "collect", prevPeriod + "-12", "刘财务", "", "YH-20261112-09", "徐丽华", "首期对公转账回款入账", 60.00},
			{"DL-202612-003", "AR-2026-GY-02", "phone", curPeriod + "-02", "刘财务", curPeriod + "-28", "", "徐丽华", "电话催收确认发票已收妥，对方申请内部付款审批中", 0},
			{"DL-202612-004", "AR-2026-GY-02", "letter", curPeriod + "-15", "刘财务", curPeriod + "-30", "CH-2026-041", "徐丽华", "已发送书面缴款提示函，对方承诺月底前付清首笔 45 万元", 0},
			{"DL-202612-005", "AR-2026-SY-03", "phone", prev2Period + "-20", "张经理", prevPeriod + "-15", "", "徐丽华", "电话核对水表读数与水量清单", 0},
			{"DL-202612-006", "AR-2026-SY-03", "collect", prevPeriod + "-16", "张经理", "", "YH-20261116-03", "徐丽华", "物业中心部分回款入账", 32.40},
			{"DL-202612-007", "AR-2026-SY-03", "onsite", curPeriod + "-14", "张经理", curPeriod + "-31", "DY-2026-019", "徐丽华", "财务负责人完成现场对账约谈，拟升级至总经办督办", 0},
			{"DL-202612-008", "AR-2026-JM-04", "onsite", curPeriod + "-10", "社区李主任", "2027-01-15", "DY-2026-016", "吴建华", "老旧小区表具复核完成，启动分户催缴联动", 0},
			{"DL-202612-009", "AR-2026-ZS-05", "letter", "2026-09-10", "赵总", "2026-10-10", "CH-2026-022", "顾文静", "寄发正式催款函件并留存签收回执", 0},
			{"DL-202612-010", "AR-2026-ZS-05", "lawyer", curPeriod + "-12", "法务对接人", "", "LSH-2026-008", "顾文静", "移交法务部发送律师函并准备诉讼保全材料", 0},
			{"DL-202612-011", "AR-2026-ZS-06", "collect", prevPeriod + "-28", "周会计", "", "YH-20261128-11", "吴建华", "市政绿化补水费用全额结清入账", 58.60},
			{"DL-202612-012", "AR-2026-KH-07", "collect", curPeriod + "-01", "陈科长", "", "YH-20261201-05", "吴建华", "财政进度款部分到账", 280.00},
			{"DL-202612-013", "AR-2026-GY-08", "phone", curPeriod + "-11", "孙主管", curPeriod + "-29", "", "徐丽华", "电话催收达成两期还款意向", 0},
			{"DL-202612-014", "AR-2026-JM-10", "lawyer", curPeriod + "-16", "街道办法律顾问", "", "LSH-2026-011", "顾文静", "联合属地街道推动历史欠费专项清缴函告", 0},
		}
		for _, s := range dunLogSeeds {
			lg, ok := arByCode[s.lCode]
			if !ok {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49ArDunningLog{}).Where("log_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				row := T49ArDunningLog{
					LogCode:       s.code,
					PlantID:       lg.PlantID,
					LedgerID:      lg.ID,
					LedgerCode:    lg.LedgerCode,
					ActionType:    s.aType,
					ActionDate:    s.aDate,
					ContactPerson: s.contact,
					PromisedDate:  s.pDate,
					AmountWan:     s.amt,
					VoucherNo:     s.voucher,
					OperatorName:  s.op,
					ResultNote:    s.note,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		// 4. 变配电电气两票 8 张（覆盖 35kV/10kV/0.4kV、3种票型、draft/issued/permitted/executing/closed 全态）
		stepsPending := t48BudSafMarshalSteps([]t48BudSafSwitchStep{
			{Seq: 1, Step: "核对 1# 鼓风机高压开关柜运行方式、保护定值及模拟图板", Done: true, CheckedAt: now.Add(-9 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "王海涛（监护:沈建国）"},
			{Seq: 2, Step: "检查 1# 鼓风机已停机且进出口阀门处于安全隔离状态", Done: true, CheckedAt: now.Add(-9 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "王海涛（监护:沈建国）"},
			{Seq: 3, Step: "断开 10kV 进线 102 断路器并确认分闸红绿指示灯准确", Done: false},
			{Seq: 4, Step: "将 102 断路器小车摇至试验位置并核对机械闭锁到位", Done: false},
			{Seq: 5, Step: "使用 10kV 合格验电器在出线侧逐相验电确认无电压", Done: false},
			{Seq: 6, Step: "合上 102 接地刀闸并悬挂“禁止合闸，有人工作”标示牌", Done: false},
		})
		stepsExecuting := t48BudSafMarshalSteps([]t48BudSafSwitchStep{
			{Seq: 1, Step: "核实 II 段母线负荷已全部转移至 I 段母线运行", Done: true, CheckedAt: now.Add(-5 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "陆晨阳（监护:周明辉）"},
			{Seq: 2, Step: "拉开 10kV 母联 100 断路器并检查三相电流指示归零", Done: true, CheckedAt: now.Add(-5 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "陆晨阳（监护:周明辉）"},
			{Seq: 3, Step: "将 100 断路器手车由运行位置摇至检修位置", Done: true, CheckedAt: now.Add(-4 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "陆晨阳（监护:周明辉）"},
			{Seq: 4, Step: "在 II 段母线 PT 柜三相验电确认无残余电压", Done: false},
			{Seq: 5, Step: "装设 #3 临时接地线并记录接地线编号与装设位置", Done: false},
		})
		stepsDone := t48BudSafMarshalSteps([]t48BudSafSwitchStep{
			{Seq: 1, Step: "确认 2# 主变低负荷倒闸切换条件满足并获调度许可", Done: true, CheckedAt: now.Add(-33 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "孙家豪（监护:陈志远）"},
			{Seq: 2, Step: "断开 35kV 202 断路器并确认机械分闸指示正确", Done: true, CheckedAt: now.Add(-33 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "孙家豪（监护:陈志远）"},
			{Seq: 3, Step: "断开 10kV 联络开关 100 并复核电流指示为零", Done: true, CheckedAt: now.Add(-32 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "孙家豪（监护:陈志远）"},
			{Seq: 4, Step: "逐相验电确认 2# 主变高低压侧均无电压", Done: true, CheckedAt: now.Add(-32 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "孙家豪（监护:陈志远）"},
			{Seq: 5, Step: "合上 2# 主变接地刀闸并挂设“禁止合闸，线路有人工作”牌", Done: true, CheckedAt: now.Add(-31 * time.Hour).Format("2006-01-02 15:04:05"), CheckedBy: "孙家豪（监护:陈志远）"},
		})
		ticketSeeds := []T48ElectricTwoTicket{
			{
				TicketCode: "ET-202612-001", PlantID: pAt(0).ID,
				TicketType: "work_first", SubstationName: "10kV 总配电室 I 段母线", VoltageLevel: "10kV",
				WorkContent:     "更换 1# 进线高压柜电流互感器及二次回路紧固",
				SafetyMeasures:  "停电范围：I 段母线全停；两侧验电确认无电；装设 #1、#2 接地线；悬挂“禁止合闸，有人工作”标示牌并设红白遮栏。",
				SwitchStepsJson: "[]", GroundConfirmed: false,
				IssuerName: "周明辉", LeaderName: "王海涛", GuardianName: "电气运行一班-沈建国",
				PlannedStart: now.Format("2006-01-02") + " 08:30", PlannedEnd: now.Format("2006-01-02") + " 16:30",
				Status: "issued", IssuedAt: &tIss1,
			},
			{
				TicketCode: "ET-202612-002", PlantID: pAt(0).ID,
				TicketType: "switch_op", SubstationName: "鼓风机高压配电室", VoltageLevel: "10kV",
				WorkContent:     "1# 离心鼓风机高压柜由运行状态转检修状态倒闸操作",
				SafetyMeasures:  "穿戴 10kV 绝缘靴、绝缘手套，严格执行唱票复诵与一人操作一人监护。",
				SwitchStepsJson: stepsPending, GroundConfirmed: true,
				IssuerName: "周明辉", LeaderName: "王海涛", GuardianName: "沈建国",
				PermitterName: "林晓峰",
				PlannedStart:  now.Format("2006-01-02") + " 09:00", PlannedEnd: now.Format("2006-01-02") + " 10:30",
				Status: "permitted", IssuedAt: &tIss2, PermittedAt: &tPerm2,
			},
			{
				TicketCode: "ET-202612-003", PlantID: pAt(1).ID,
				TicketType: "work_second", SubstationName: "取水泵房低压配电间", VoltageLevel: "0.4kV",
				WorkContent:     "带电红外测温及变频器冷却风机滤网清理（不接触带电体）",
				SafetyMeasures:  "保持安全距离 ≥0.7m，使用绝缘工具并安排专人监护。",
				SwitchStepsJson: "[]", GroundConfirmed: false,
				IssuerName: "林晓峰", LeaderName: "陆晨阳", GuardianName: "孙家豪",
				PlannedStart: now.AddDate(0, 0, 1).Format("2006-01-02") + " 13:30", PlannedEnd: now.AddDate(0, 0, 1).Format("2006-01-02") + " 16:00",
				Status: "draft",
			},
			{
				TicketCode: "ET-202612-004", PlantID: pAt(2).ID,
				TicketType: "switch_op", SubstationName: "35kV 变电所主控室", VoltageLevel: "35kV",
				WorkContent:     "2# 主变压器由冷备用转检修倒闸操作",
				SafetyMeasures:  "双人唱票核对模拟盘，严格验电并合上接地刀闸。",
				SwitchStepsJson: stepsDone, GroundConfirmed: true,
				IssuerName: "周明辉", LeaderName: "孙家豪", GuardianName: "陈志远",
				PermitterName: "林晓峰",
				PlannedStart:  now.AddDate(0, 0, -2).Format("2006-01-02") + " 08:00", PlannedEnd: now.AddDate(0, 0, -2).Format("2006-01-02") + " 10:00",
				Status: "closed", IssuedAt: &tIss3, PermittedAt: &tPerm3, ClosedAt: &tClose3,
				CloseNote: "全部 5 步倒闸操作已逐项复诵完成，接地线编号与标示牌悬挂核对无误。",
			},
			{
				TicketCode: "ET-202612-005", PlantID: pAt(1).ID,
				TicketType: "switch_op", SubstationName: "送水泵房 10kV 配电室", VoltageLevel: "10kV",
				WorkContent:     "10kV II 段母线倒闸停电转检修操作",
				SafetyMeasures:  "双人复核负荷转移曲线，穿戴全套 10kV 绝缘防护用具，逐项唱票打钩执行。",
				SwitchStepsJson: stepsExecuting, GroundConfirmed: true,
				IssuerName: "陈志远", LeaderName: "陆晨阳", GuardianName: "周明辉",
				PermitterName: "林晓峰",
				PlannedStart:  now.Format("2006-01-02") + " 13:00", PlannedEnd: now.Format("2006-01-02") + " 15:30",
				Status: "executing", IssuedAt: &tIss4, PermittedAt: &tPerm4,
			},
			{
				TicketCode: "ET-202612-006", PlantID: pAt(3).ID,
				TicketType: "work_first", SubstationName: "35kV 总降压变电所", VoltageLevel: "35kV",
				WorkContent:     "1# 主变套管清扫、介损预防性试验与避雷器校验",
				SafetyMeasures:  "全停 1# 主变高低压侧，装设 #4、#5 接地线，设专责监护人与围栏。",
				SwitchStepsJson: "[]", GroundConfirmed: true,
				IssuerName: "陈志远", LeaderName: "王海涛", GuardianName: "沈建国",
				PermitterName: "周明辉",
				PlannedStart:  now.Format("2006-01-02") + " 08:00", PlannedEnd: now.Format("2006-01-02") + " 17:00",
				Status: "permitted", IssuedAt: &tIss2, PermittedAt: &tPerm2,
			},
			{
				TicketCode: "ET-202612-007", PlantID: pAt(2).ID,
				TicketType: "work_second", SubstationName: "污泥脱水间 0.4kV 配电柜", VoltageLevel: "0.4kV",
				WorkContent:     "在线谐波检测及电容器柜指示灯更换（邻近带电体作业）",
				SafetyMeasures:  "使用绝缘包裹工具，严守低压安全距离并安排两人协同作业。",
				SwitchStepsJson: "[]", GroundConfirmed: false,
				IssuerName: "林晓峰", LeaderName: "孙家豪", GuardianName: "陆晨阳",
				PermitterName: "周明辉",
				PlannedStart:  now.AddDate(0, 0, -1).Format("2006-01-02") + " 09:00", PlannedEnd: now.AddDate(0, 0, -1).Format("2006-01-02") + " 11:30",
				Status: "closed", IssuedAt: &tIss3, PermittedAt: &tPerm3, ClosedAt: &tClose3,
				CloseNote: "谐波数据采样完成，指示灯恢复正常，现场工器具清点无遗留。",
			},
			{
				TicketCode: "ET-202612-008", PlantID: pAt(3).ID,
				TicketType: "work_first", SubstationName: "加压站 10kV 开关室", VoltageLevel: "10kV",
				WorkContent:     "备自投装置逻辑定检及继保插件升级",
				SafetyMeasures:  "停电隔离备自投相关回路，核对压板状态并挂设警示牌。",
				SwitchStepsJson: "[]", GroundConfirmed: false,
				IssuerName: "周明辉", LeaderName: "陈志远", GuardianName: "沈建国",
				PlannedStart: now.AddDate(0, 0, 2).Format("2006-01-02") + " 08:30", PlannedEnd: now.AddDate(0, 0, 2).Format("2006-01-02") + " 15:00",
				Status: "draft",
			},
		}
		for _, r := range ticketSeeds {
			var existing T48ElectricTwoTicket
			if err := tx.Where("ticket_code = ?", r.TicketCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 5. 应急演练全流程 7 场（覆盖全 6 场景与五态）
		drillSeeds := []T48EmergencyDrill{
			{
				DrillCode: "ED-2026-01", PlantID: pAt(0).ID,
				PlanTitle: "汛期极端暴雨防倒灌与应急抽排实战演练", Scenario: "flood", DrillMode: "practical",
				PlannedDate: "2026-06-15", ActualDate: "2026-06-15",
				CommanderName: "陈志远", ParticipantCount: 28, Stage: "improved",
				ResponseMinutes: 11.5, Score: 92,
				IssuesFound:    "西侧雨水闸门沙袋搬运通道夜间照明不足，备用排水泵启动电缆偏短。",
				ImproveActions: "新增移动式防爆 LED 投光灯 4 套，配备 50m 防水加长电缆盘 2 组并固定存放于防汛仓库。",
				EvaluatorName:  "安全生产部-黄芳", VerifyNote: "已现场点检核实物资入库且完成复测，整改闭环通过。",
				StatusLabel: t48BudSafDrillLabels["improved"],
			},
			{
				DrillCode: "ED-2026-02", PlantID: pAt(0).ID,
				PlanTitle: "全厂双回路失电与应急柴油发电切换盲演", Scenario: "power_outage", DrillMode: "blind",
				PlannedDate: "2026-09-20", ActualDate: "2026-09-20",
				CommanderName: "林晓峰", ParticipantCount: 19, Stage: "evaluated",
				ResponseMinutes: 14.2, Score: 86,
				IssuesFound:   "中控室值班员对 UPS 后备续航余量口头汇报滞后 3 分钟，柴油发电机ATS联动切换未第一时间通知加药间。",
				EvaluatorName: "安全生产部-黄芳",
				StatusLabel:   t48BudSafDrillLabels["evaluated"],
			},
			{
				DrillCode: "ED-2026-03", PlantID: pAt(1).ID,
				PlanTitle: "次氯酸钠储罐泄漏与碱液中和处置演练", Scenario: "chemical_leak", DrillMode: "practical",
				PlannedDate: "2026-11-12", ActualDate: "2026-11-12",
				CommanderName: "沈建国", ParticipantCount: 16, Stage: "executed",
				ResponseMinutes: 9.8,
				StatusLabel:     t48BudSafDrillLabels["executed"],
			},
			{
				DrillCode: "ED-2026-04", PlantID: pAt(2).ID,
				PlanTitle: "原水取水口突发藻类/氨氮异常污染桌面推演", Scenario: "water_pollution", DrillMode: "tabletop",
				PlannedDate:   "2026-12-26",
				CommanderName: "周明辉", ParticipantCount: 14, Stage: "briefed",
				StatusLabel: t48BudSafDrillLabels["briefed"],
			},
			{
				DrillCode: "ED-2026-05", PlantID: pAt(3).ID,
				PlanTitle: "地下综合管廊有限空间中毒窒息救援演练", Scenario: "confined_space", DrillMode: "practical",
				PlannedDate:   "2027-01-18",
				CommanderName: "王海涛", ParticipantCount: 12, Stage: "planned",
				StatusLabel: t48BudSafDrillLabels["planned"],
			},
			{
				DrillCode: "ED-2026-06", PlantID: pAt(1).ID,
				PlanTitle: "DN1000 供水主干管突发爆管关阀保压与应急供水演练", Scenario: "pipe_burst", DrillMode: "practical",
				PlannedDate: "2026-08-22", ActualDate: "2026-08-22",
				CommanderName: "陆晨阳", ParticipantCount: 24, Stage: "improved",
				ResponseMinutes: 12.8, Score: 89,
				IssuesFound:    "部分老旧阀门井井盖启闭耗时偏长，夜间临时送水车引导牌反光效果一般。",
				ImproveActions: "配发液压启井器和便携电动开阀扳手各 2 套，增配高反光 LED 导向标识 6 面。",
				EvaluatorName:  "安全生产部-黄芳", VerifyNote: "已随管网月度巡检完成器材实战抽测，全部达标闭环。",
				StatusLabel: t48BudSafDrillLabels["improved"],
			},
			{
				DrillCode: "ED-2026-07", PlantID: pAt(2).ID,
				PlanTitle: "冬季低温寒潮冰冻及次氯酸钠管路爆裂盲演", Scenario: "chemical_leak", DrillMode: "blind",
				PlannedDate: "2026-12-05", ActualDate: "2026-12-05",
				CommanderName: "孙家豪", ParticipantCount: 18, Stage: "evaluated",
				ResponseMinutes: 10.6, Score: 84,
				IssuesFound:   "应急洗眼器冬季伴热温度巡检频次不足，现场警戒带拉设范围偏小。",
				EvaluatorName: "安全生产部-黄芳",
				StatusLabel:   t48BudSafDrillLabels["evaluated"],
			},
		}
		drillByCode := map[string]T48EmergencyDrill{}
		for _, r := range drillSeeds {
			var existing T48EmergencyDrill
			if err := tx.Where("drill_code = ?", r.DrillCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
				existing = r
			}
			drillByCode[existing.DrillCode] = existing
		}

		// 5b. 应急演练暴露问题整改跟踪子表 12 条（覆盖 open/rectified/verified 与 high/medium/low）
		issueSeeds := []struct {
			code, dCode, desc, sev, dept, owner, due, rectify, vNote, verifier, status string
		}{
			{"DI-2026-001", "ED-2026-01", "西侧雨水闸门沙袋搬运通道夜间照明照度低于 30lx", "high", "设备运行部", "王海涛", "2026-06-30", "购置并固定防爆移动 LED 投光灯 4 盏至防汛柜", "夜间实测照度达到 85lx，符合应急作业要求", "黄芳", "verified"},
			{"DI-2026-002", "ED-2026-01", "备用潜水排水泵启动电缆长度不足 25m", "medium", "物资保障部", "沈建国", "2026-07-05", "配备 50m 防水加长电缆盘 2 组并完成绝缘耐压检测", "绝缘测试合格且标识清晰，已入库定置管理", "黄芳", "verified"},
			{"DI-2026-003", "ED-2026-02", "中控室值班员对 UPS 后备续航余量口头汇报滞后 3 分钟", "high", "调度运行部", "陈志远", "2026-12-28", "在中控大屏新增 UPS 续航倒计时弹窗并更新口头汇报卡", "", "", "rectified"},
			{"DI-2026-004", "ED-2026-02", "柴油发电机 ATS 联动切换未第一时间对讲通知加药间", "high", "电气维修班", "周明辉", "2026-12-30", "", "", "", "open"},
			{"DI-2026-005", "ED-2026-02", "双电源应急切换操作卡字号偏小且未塑封防潮", "low", "安全生产部", "林晓峰", "2027-01-05", "重新排版放大关键节点字号并塑封张贴于配电柜门内", "现场核查已张贴到位", "黄芳", "verified"},
			{"DI-2026-006", "ED-2026-03", "防化服快速穿戴区储物柜门锁略紧影响响应速度", "medium", "设备运行部", "沈建国", "2026-12-25", "更换推拉式磁吸柜门并每月开展一次穿戴计时抽查", "", "", "rectified"},
			{"DI-2026-007", "ED-2026-03", "酸碱中和沙桶旁缺清晰用量估算对照牌", "low", "安全生产部", "陆晨阳", "2027-01-10", "", "", "", "open"},
			{"DI-2026-008", "ED-2026-06", "老旧阀门井井盖锈蚀启闭耗时超过 8 分钟", "high", "管网养护部", "陆晨阳", "2026-09-10", "配发液压启井器 2 套并完成重点 16 座阀门井润滑除锈", "抽测启闭耗时均降至 2 分钟以内", "黄芳", "verified"},
			{"DI-2026-009", "ED-2026-06", "夜间临时送水车引导牌反光膜老化", "low", "管网养护部", "孙家豪", "2026-09-15", "增配高反光 LED 导向标识 6 面", "夜间 100m 可视距离核验达标", "黄芳", "verified"},
			{"DI-2026-010", "ED-2026-07", "室外应急洗眼器冬季伴热温度巡检频次不足", "high", "设备运行部", "孙家豪", "2026-12-24", "加密至每 4 小时点检并增设伴热温控低限报警", "", "", "rectified"},
			{"DI-2026-011", "ED-2026-07", "现场警戒带拉设范围未覆盖下风向 15m 扩散区", "medium", "安全生产部", "周明辉", "2026-12-29", "", "", "", "open"},
			{"DI-2026-012", "ED-2026-07", "应急物资台账中备用耐酸手套尺码分布不均", "low", "物资保障部", "顾文静", "2027-01-08", "", "", "", "open"},
		}
		for _, s := range issueSeeds {
			dr, ok := drillByCode[s.dCode]
			if !ok {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49DrillIssue{}).Where("issue_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				row := T49DrillIssue{
					IssueCode:     s.code,
					PlantID:       dr.PlantID,
					DrillID:       dr.ID,
					DrillCode:     dr.DrillCode,
					IssueDesc:     s.desc,
					Severity:      s.sev,
					OwnerDept:     s.dept,
					OwnerName:     s.owner,
					DueDate:       s.due,
					RectifyAction: s.rectify,
					VerifyNote:    s.vNote,
					VerifierName:  s.verifier,
					IssueStatus:   s.status,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
