package handler

// ============================================================================
// T50-04：PPP/BOT/TOT/ROT 特许经营项目全生命周期（保底水量 Take-or-Pay 结算 +
//         法定 CPI/电价/药价/人工权重水价调价公式引擎 + 期满移交重置准备金）
//         与集团全生命周期合同法务及防超付付款里程碑矩阵
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-ppp-contract/*；
//   - 挂载 h.bizAudit()、h.bizLoad() 与 bizMenuGuardAny("finance", "project")；
//   - 全部非导出符号均以 t50PppCon 为前缀，全部显式列名避开 MySQL 8.0 保留字；
//   - 导出 PolishT50PppContractDemoData(db *gorm.DB) error（严格空库守卫与幂等初始化）。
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
	"gorm.io/gorm/clause"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50PppContract(a) })
}

// ---------------------------------------------------------------- GORM 数据模型（兼容 MySQL 8.0 与 SQLite）

// T50PppConcession 水务特许经营（BOT/TOT/PPP/ROT）项目全生命周期主档表
type T50PppConcession struct {
	model.Base
	ProjectCode         string  `gorm:"column:project_code;size:48;uniqueIndex" json:"projectCode"`
	PlantID             uint    `gorm:"column:plant_id;index" json:"plantId"`
	ProjectName         string  `gorm:"column:project_name;size:128" json:"projectName"`
	ModeType            string  `gorm:"column:mode_type;size:16;index" json:"modeType"` // BOT|TOT|PPP|ROT
	GrantorGov          string  `gorm:"column:grantor_gov;size:128" json:"grantorGov"`
	TotalInvestWan      float64 `gorm:"column:total_invest_wan" json:"totalInvestWan"`
	ConcessionYears     int     `gorm:"column:concession_years" json:"concessionYears"`
	StartDate           string  `gorm:"column:start_date;size:10" json:"startDate"`
	HandbackDate        string  `gorm:"column:handback_date;size:10" json:"handbackDate"`
	RemainingYears      float64 `gorm:"column:remaining_years" json:"remainingYears"`
	DesignCapWanM3D     float64 `gorm:"column:design_cap_wan_m3d" json:"designCapWanM3D"`
	GuaranteedRatioPct  float64 `gorm:"column:guaranteed_ratio_pct" json:"guaranteedRatioPct"`
	BaseUnitPrice       float64 `gorm:"column:base_unit_price" json:"baseUnitPrice"`
	ExcessDiscountRatio float64 `gorm:"column:excess_discount_ratio" json:"excessDiscountRatio"`
	LastAdjustDate      string  `gorm:"column:last_adjust_date;size:10" json:"lastAdjustDate"`
	AdjustCycleYears    int     `gorm:"column:adjust_cycle_years" json:"adjustCycleYears"`
	TriggerThresholdPct float64 `gorm:"column:trigger_threshold_pct" json:"triggerThresholdPct"`
	HandbackReserveWan  float64 `gorm:"column:handback_reserve_wan" json:"handbackReserveWan"`
	TargetReserveWan    float64 `gorm:"column:target_reserve_wan" json:"targetReserveWan"`
	ProjStatus          string  `gorm:"column:proj_status;size:24;index" json:"projStatus"` // operating|price_adjusting|handback_prep|transferred
	Note                string  `gorm:"column:note;size:512" json:"note"`
	PlantName           string  `gorm:"-" json:"plantName,omitempty"`
	ReserveRatioPct     float64 `gorm:"-" json:"reserveRatioPct"`
	NextAdjustDate      string  `gorm:"-" json:"nextAdjustDate,omitempty"`
	AdjustDueFlag       bool    `gorm:"-" json:"adjustDueFlag"`
}

func (T50PppConcession) TableName() string { return "t50_ppp_concessions" }

// T50PppPriceAdjust 特许经营水价法定联动调价公式测算与听证批复闭环表
type T50PppPriceAdjust struct {
	model.Base
	AdjustCode        string  `gorm:"column:adjust_code;size:48;uniqueIndex" json:"adjustCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	ConcessionID      uint    `gorm:"column:concession_id;index" json:"concessionId"`
	ProjectCode       string  `gorm:"column:project_code;size:48;index" json:"projectCode"`
	ProjectName       string  `gorm:"column:project_name;size:128" json:"projectName"`
	OldPriceYuan      float64 `gorm:"column:old_price_yuan" json:"oldPriceYuan"`
	WeightPower       float64 `gorm:"column:weight_power" json:"weightPower"`
	WeightChem        float64 `gorm:"column:weight_chem" json:"weightChem"`
	WeightLabor       float64 `gorm:"column:weight_labor" json:"weightLabor"`
	WeightCpi         float64 `gorm:"column:weight_cpi" json:"weightCpi"`
	WeightFixed       float64 `gorm:"column:weight_fixed" json:"weightFixed"`
	DeltaPowerPct     float64 `gorm:"column:delta_power_pct" json:"deltaPowerPct"`
	DeltaChemPct      float64 `gorm:"column:delta_chem_pct" json:"deltaChemPct"`
	DeltaLaborPct     float64 `gorm:"column:delta_labor_pct" json:"deltaLaborPct"`
	DeltaCpiPct       float64 `gorm:"column:delta_cpi_pct" json:"deltaCpiPct"`
	CompositeIndexPct float64 `gorm:"column:composite_index_pct" json:"compositeIndexPct"`
	ProposedPriceYuan float64 `gorm:"column:proposed_price_yuan" json:"proposedPriceYuan"`
	TriggerMet        bool    `gorm:"column:trigger_met" json:"triggerMet"`
	ApprovedPriceYuan float64 `gorm:"column:approved_price_yuan" json:"approvedPriceYuan"`
	HearingRefNo      string  `gorm:"column:hearing_ref_no;size:80" json:"hearingRefNo"`
	ApplicantName     string  `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName      string  `gorm:"column:approver_name;size:64" json:"approverName"`
	AdjustStage       string  `gorm:"column:adjust_stage;size:24;index" json:"adjustStage"` // draft|submitted|hearing|approved|rejected
	EffectiveDate     string  `gorm:"column:effective_date;size:10" json:"effectiveDate"`
	Note              string  `gorm:"column:note;size:1024" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	TriggerThreshold  float64 `gorm:"-" json:"triggerThresholdPct,omitempty"`
	AnnualImpactWan   float64 `gorm:"-" json:"annualImpactWan"`
}

func (T50PppPriceAdjust) TableName() string { return "t50_ppp_price_adjusts" }

// T50PppTakeOrPay 特许经营月度保底水量（Take-or-Pay）与超额阶梯结算表
type T50PppTakeOrPay struct {
	model.Base
	SettleCode       string  `gorm:"column:settle_code;size:48;uniqueIndex" json:"settleCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	ConcessionID     uint    `gorm:"column:concession_id;index" json:"concessionId"`
	ProjectCode      string  `gorm:"column:project_code;size:48;index" json:"projectCode"`
	PeriodMonth      string  `gorm:"column:period_month;size:7;index" json:"periodMonth"`
	DaysInMonth      int     `gorm:"column:days_in_month" json:"daysInMonth"`
	GuaranteedVolWan float64 `gorm:"column:guaranteed_vol_wan" json:"guaranteedVolWan"`
	ActualVolWan     float64 `gorm:"column:actual_vol_wan" json:"actualVolWan"`
	ShortfallVolWan  float64 `gorm:"column:shortfall_vol_wan" json:"shortfallVolWan"`
	ExcessVolWan     float64 `gorm:"column:excess_vol_wan" json:"excessVolWan"`
	BasePriceYuan    float64 `gorm:"column:base_price_yuan" json:"basePriceYuan"`
	ExcessPriceYuan  float64 `gorm:"column:excess_price_yuan" json:"excessPriceYuan"`
	GuaranteedFeeWan float64 `gorm:"column:guaranteed_fee_wan" json:"guaranteedFeeWan"`
	ExcessFeeWan     float64 `gorm:"column:excess_fee_wan" json:"excessFeeWan"`
	KpiScore         float64 `gorm:"column:kpi_score" json:"kpiScore"`
	PerfFactor       float64 `gorm:"column:perf_factor" json:"perfFactor"`
	PayableFeeWan    float64 `gorm:"column:payable_fee_wan" json:"payableFeeWan"`
	SettleStatus     string  `gorm:"column:settle_status;size:24;index" json:"settleStatus"` // draft|confirmed|paid
	ArLedgerID       uint    `gorm:"column:ar_ledger_id;index" json:"arLedgerId"`
	ArLedgerCode     string  `gorm:"column:ar_ledger_code;size:64" json:"arLedgerCode"`
	Note             string  `gorm:"column:note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	ProjectName      string  `gorm:"-" json:"projectName,omitempty"`
	PerfTierLabel    string  `gorm:"-" json:"perfTierLabel,omitempty"`
}

func (T50PppTakeOrPay) TableName() string { return "t50_ppp_take_or_pay" }

// T50GroupContract 全集团法务合同主档表
type T50GroupContract struct {
	model.Base
	ContractNo       string  `gorm:"column:contract_no;size:48;uniqueIndex" json:"contractNo"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	ContractName     string  `gorm:"column:contract_name;size:160" json:"contractName"`
	Direction        string  `gorm:"column:direction;size:16;index" json:"direction"` // income|expense
	Category         string  `gorm:"column:category;size:24;index" json:"category"`   // concession|engineering|chemical|sludge|om_outsource|reclaimed
	CounterpartyName string  `gorm:"column:counterparty_name;size:160" json:"counterpartyName"`
	OriginalAmtWan   float64 `gorm:"column:original_amt_wan" json:"originalAmtWan"`
	ChangeAmtWan     float64 `gorm:"column:change_amt_wan" json:"changeAmtWan"`
	CurrentAmtWan    float64 `gorm:"column:current_amt_wan" json:"currentAmtWan"`
	ChangeRatioPct   float64 `gorm:"column:change_ratio_pct" json:"changeRatioPct"`
	PaidOrRecWan     float64 `gorm:"column:paid_or_rec_wan" json:"paidOrRecWan"`
	ExecPct          float64 `gorm:"column:exec_pct" json:"execPct"`
	RetentionRatePct float64 `gorm:"column:retention_rate_pct" json:"retentionRatePct"`
	RetentionWan     float64 `gorm:"column:retention_wan" json:"retentionWan"`
	SignDate         string  `gorm:"column:sign_date;size:10" json:"signDate"`
	ExpireDate       string  `gorm:"column:expire_date;size:10" json:"expireDate"`
	LegalReviewer    string  `gorm:"column:legal_reviewer;size:64" json:"legalReviewer"`
	ContractStatus   string  `gorm:"column:contract_status;size:24;index" json:"contractStatus"` // draft|legal_review|executing|completed|terminated
	RiskNote         string  `gorm:"column:risk_note;size:1024" json:"riskNote"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	UnpaidWan        float64 `gorm:"-" json:"unpaidWan"`
	ChangeWarn       bool    `gorm:"-" json:"changeWarn"`
	DaysToExpire     int     `gorm:"-" json:"daysToExpire"`
	ExpiringSoon     bool    `gorm:"-" json:"expiringSoon"`
	MilestoneCount   int     `gorm:"-" json:"milestoneCount"`
}

func (T50GroupContract) TableName() string { return "t50_group_contracts" }

// T50ContractMilestone 合同付款/收款里程碑节点与防超付硬控制子表
type T50ContractMilestone struct {
	model.Base
	MilestoneCode  string  `gorm:"column:milestone_code;size:48;uniqueIndex" json:"milestoneCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	ContractID     uint    `gorm:"column:contract_id;index" json:"contractId"`
	ContractNo     string  `gorm:"column:contract_no;size:48;index" json:"contractNo"`
	SeqNo          int     `gorm:"column:seq_no" json:"seqNo"`
	NodeName       string  `gorm:"column:node_name;size:160" json:"nodeName"`
	RatioPct       float64 `gorm:"column:ratio_pct" json:"ratioPct"`
	PlanAmtWan     float64 `gorm:"column:plan_amt_wan" json:"planAmtWan"`
	DueDate        string  `gorm:"column:due_date;size:10" json:"dueDate"`
	ActualAmtWan   float64 `gorm:"column:actual_amt_wan" json:"actualAmtWan"`
	InvoiceNo      string  `gorm:"column:invoice_no;size:80" json:"invoiceNo"`
	PaymentVoucher string  `gorm:"column:payment_voucher;size:80" json:"paymentVoucher"`
	ApplicantName  string  `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName   string  `gorm:"column:approver_name;size:64" json:"approverName"`
	NodeStatus     string  `gorm:"column:node_status;size:24;index" json:"nodeStatus"` // pending|submitted|paid|rejected
	PaidDate       string  `gorm:"column:paid_date;size:10" json:"paidDate"`
	BudgetID       uint    `gorm:"column:budget_id;index" json:"budgetId"`
	BudgetCode     string  `gorm:"column:budget_code;size:64" json:"budgetCode"`
	BudgetTxnCode  string  `gorm:"column:budget_txn_code;size:64" json:"budgetTxnCode"`
	Note           string  `gorm:"column:note;size:512" json:"note"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
	ContractName   string  `gorm:"-" json:"contractName,omitempty"`
	Direction      string  `gorm:"-" json:"direction,omitempty"`
	CurrentAmtWan  float64 `gorm:"-" json:"currentAmtWan,omitempty"`
	PaidOrRecWan   float64 `gorm:"-" json:"paidOrRecWan,omitempty"`
}

func (T50ContractMilestone) TableName() string { return "t50_contract_milestones" }

// ---------------------------------------------------------------- 常量与字典

var (
	t50PppConSeq uint32

	t50PppConModeTypes = map[string]bool{
		"BOT": true, "TOT": true, "PPP": true, "ROT": true,
	}

	t50PppConProjStatuses = map[string]bool{
		"operating":       true,
		"price_adjusting": true,
		"handback_prep":   true,
		"transferred":     true,
	}

	t50PppConAdjustStages = map[string]bool{
		"draft":     true,
		"submitted": true,
		"hearing":   true,
		"approved":  true,
		"rejected":  true,
	}

	t50PppConSettleStatuses = map[string]bool{
		"draft":     true,
		"confirmed": true,
		"paid":      true,
	}

	t50PppConDirections = map[string]bool{
		"income":  true,
		"expense": true,
	}

	t50PppConCategories = map[string]bool{
		"concession":   true,
		"engineering":  true,
		"chemical":     true,
		"sludge":       true,
		"om_outsource": true,
		"reclaimed":    true,
	}

	t50PppConCatOrder = []string{"concession", "engineering", "chemical", "sludge", "om_outsource", "reclaimed"}

	t50PppConCatLabels = map[string]string{
		"concession":   "特许经营",
		"engineering":  "工程建设",
		"chemical":     "药剂采购",
		"sludge":       "污泥处置",
		"om_outsource": "委托运维",
		"reclaimed":    "再生水",
	}

	t50PppConContractStatuses = map[string]bool{
		"draft":        true,
		"legal_review": true,
		"executing":    true,
		"completed":    true,
		"terminated":   true,
	}

	t50PppConNodeStatuses = map[string]bool{
		"pending":   true,
		"submitted": true,
		"paid":      true,
		"rejected":  true,
	}
)

// ---------------------------------------------------------------- 工具函数

func t50PppConRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t50PppConRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t50PppConFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t50PppConClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t50PppConNextCode(prefix string) string {
	n := atomic.AddUint32(&t50PppConSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t50PppConID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50PppConActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "集团经办人"
}

func t50PppConValidDate(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	return err == nil
}

func t50PppConDaysInMonth(period string) (int, bool) {
	s := strings.TrimSpace(period)
	if len(s) != 7 {
		return 0, false
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return 0, false
	}
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, bizLoc)
	return last.Day(), true
}

func t50PppConCalcRemainingYears(handbackDate, projStatus string) float64 {
	if projStatus == "transferred" {
		return 0
	}
	hb, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(handbackDate), bizLoc)
	if err != nil {
		return 0
	}
	now := bizNow()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	diff := hb.Sub(today).Hours() / 24.0 / 365.25
	if diff <= 0 {
		return 0
	}
	return t50PppConRound2(diff)
}

func t50PppConEnrichConcession(row *T50PppConcession, pMap map[uint]string) {
	row.PlantName = pMap[row.PlantID]
	row.RemainingYears = t50PppConCalcRemainingYears(row.HandbackDate, row.ProjStatus)
	if row.TargetReserveWan > 0 {
		row.ReserveRatioPct = t50PppConRound2(row.HandbackReserveWan / row.TargetReserveWan * 100.0)
	}
	if row.AdjustCycleYears > 0 && t50PppConValidDate(row.LastAdjustDate) {
		if dt, err := time.ParseInLocation("2006-01-02", row.LastAdjustDate, bizLoc); err == nil {
			nextDt := dt.AddDate(row.AdjustCycleYears, 0, 0)
			row.NextAdjustDate = nextDt.Format("2006-01-02")
			if row.ProjStatus != "transferred" && !nextDt.After(bizNow()) {
				row.AdjustDueFlag = true
			}
		}
	}
}

func t50PppConPerfRule(kpiScore float64) (float64, string) {
	switch {
	case kpiScore >= 90:
		return 1.00, "优秀(≥90分·全额100%)"
	case kpiScore >= 80:
		return 0.95, "良好(80-89.9分·付费95%)"
	case kpiScore >= 70:
		return 0.85, "合格(70-79.9分·付费85%)"
	default:
		return 0.70, "预警(<70分·按效扣减至70%)"
	}
}

func t50PppConCalcTakeOrPay(row *T50PppTakeOrPay, con *T50PppConcession, days int) {
	row.DaysInMonth = days
	row.GuaranteedVolWan = t50PppConRound2(con.DesignCapWanM3D * float64(days) * con.GuaranteedRatioPct / 100.0)
	if row.ActualVolWan < 0 {
		row.ActualVolWan = 0
	}
	row.ActualVolWan = t50PppConRound2(row.ActualVolWan)
	if row.ActualVolWan < row.GuaranteedVolWan {
		row.ShortfallVolWan = t50PppConRound2(row.GuaranteedVolWan - row.ActualVolWan)
		row.ExcessVolWan = 0
	} else {
		row.ShortfallVolWan = 0
		row.ExcessVolWan = t50PppConRound2(row.ActualVolWan - row.GuaranteedVolWan)
	}
	row.BasePriceYuan = t50PppConRound4(con.BaseUnitPrice)
	row.ExcessPriceYuan = t50PppConRound4(row.BasePriceYuan * con.ExcessDiscountRatio)
	row.GuaranteedFeeWan = t50PppConRound2(row.GuaranteedVolWan * row.BasePriceYuan)
	row.ExcessFeeWan = t50PppConRound2(row.ExcessVolWan * row.ExcessPriceYuan)
	factor, tierLabel := t50PppConPerfRule(row.KpiScore)
	row.PerfFactor = factor
	row.PerfTierLabel = tierLabel
	row.PayableFeeWan = t50PppConRound2((row.GuaranteedFeeWan + row.ExcessFeeWan) * factor)
}

func t50PppConCalcContract(row *T50GroupContract) {
	row.OriginalAmtWan = t50PppConRound2(row.OriginalAmtWan)
	row.ChangeAmtWan = t50PppConRound2(row.ChangeAmtWan)
	row.CurrentAmtWan = t50PppConRound2(row.OriginalAmtWan + row.ChangeAmtWan)
	if row.OriginalAmtWan > 0 {
		row.ChangeRatioPct = t50PppConRound2(row.ChangeAmtWan / row.OriginalAmtWan * 100.0)
	} else {
		row.ChangeRatioPct = 0
	}
	row.PaidOrRecWan = t50PppConRound2(row.PaidOrRecWan)
	if row.CurrentAmtWan > 0 {
		row.ExecPct = t50PppConRound2(row.PaidOrRecWan / row.CurrentAmtWan * 100.0)
	} else {
		row.ExecPct = 0
	}
	row.RetentionWan = t50PppConRound2(row.CurrentAmtWan * row.RetentionRatePct / 100.0)
	row.UnpaidWan = t50PppConRound2(math.Max(0, row.CurrentAmtWan-row.PaidOrRecWan))
	row.ChangeWarn = row.ChangeRatioPct > 10.0
	if t50PppConValidDate(row.ExpireDate) {
		if ex, err := time.ParseInLocation("2006-01-02", row.ExpireDate, bizLoc); err == nil {
			now := bizNow()
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
			days := int(math.Round(ex.Sub(today).Hours() / 24.0))
			row.DaysToExpire = days
			if row.ContractStatus == "executing" && days >= 0 && days <= 90 {
				row.ExpiringSoon = true
			}
		}
	}
}

func t50PppConPlantMap(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	seen := map[uint]bool{}
	uniq := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return out
	}
	var ps []model.Plant
	db.Where("id IN ?", uniq).Find(&ps)
	for _, p := range ps {
		name := strings.TrimSpace(p.ShortName)
		if name == "" {
			name = strings.TrimSpace(p.Name)
		}
		out[p.ID] = name
	}
	return out
}

func t50PppConLockForUpdate(tx *gorm.DB) *gorm.DB {
	if tx != nil && tx.Dialector != nil && tx.Dialector.Name() == "mysql" {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

func t50PppConScopeQuery(q *gorm.DB, sc *mw.Scope) *gorm.DB {
	if sc == nil || len(sc.PlantIDs) == 0 {
		return q.Where("1 = 0")
	}
	return q.Where("plant_id IN ?", sc.PlantIDs)
}

func t50PppConCheckPlantQuery(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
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

func t50PppConCheckWeights(wPower, wChem, wLabor, wCpi, wFixed float64) (float64, error) {
	ws := []struct {
		n string
		v float64
	}{
		{"电价权重", wPower}, {"药剂权重", wChem}, {"人工权重", wLabor}, {"CPI 权重", wCpi}, {"固定折旧权重", wFixed},
	}
	sum := 0.0
	for _, item := range ws {
		if !t50PppConFinite(item.v) || item.v < 0 || item.v > 1 {
			return 0, fmt.Errorf("%s必须在 0~1 之间", item.n)
		}
		sum += item.v
	}
	sum = t50PppConRound4(sum)
	if math.Abs(sum-1.0) > 0.005 {
		return sum, fmt.Errorf("五项联动因子权重之和必须等于 1.00（容差 ±0.005），当前合计为 %.4f", sum)
	}
	return sum, nil
}

func t50PppConPageSlice[T any](all []T, page, size int) []T {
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

func t50PppConAppendNote(oldNote, add string, maxLen int) string {
	a := strings.TrimSpace(add)
	if a == "" {
		return t50PppConClip(oldNote, maxLen)
	}
	o := strings.TrimSpace(oldNote)
	if o == "" {
		return t50PppConClip(a, maxLen)
	}
	return t50PppConClip(o+"；"+a, maxLen)
}

func t50PppConHasApprovePerm(c *gin.Context) bool {
	b := bizGet(c)
	if b == nil {
		return false
	}
	return b.admin() || b.can("finance.approve")
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50PppContract(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50PppConcession{},
			&T50PppPriceAdjust{},
			&T50PppTakeOrPay{},
			&T50GroupContract{},
			&T50ContractMilestone{},
		); err != nil {
			fmt.Println("t50pppcon automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50PppContractDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t50-ppp-contract", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project"))
	needWrite := bizNeedAny("finance.edit", "finance.approve", "project.edit")
	needApprove := bizNeedAny("finance.approve")

	// 总览仪表板
	bizR(g, "GET", "/overview", "特许经营与集团合同法务综合总览", h.t50PppConOverview)

	// 特许经营主档 / 法定调价公式引擎 / 保底水量 Take-or-Pay 结算
	bizR(g, "GET", "/concessions", "查询特许经营项目台账", h.t50PppConListConcessions)
	bizR(g, "GET", "/concessions/:id/detail", "查询特许经营项目全景详情", h.t50PppConGetConcessionDetail)
	bizR(g, "POST", "/concessions", "新建特许经营项目主档", needWrite, h.t50PppConCreateConcession)

	bizR(g, "GET", "/price-adjusts", "查询特许经营水价调价申请台账", h.t50PppConListPriceAdjusts)
	bizR(g, "POST", "/price-adjusts/simulate", "法定水价联动公式测算与申请提交", needWrite, h.t50PppConSimulatePriceAdjust)
	bizR(g, "POST", "/price-adjusts/:id/approve", "特许经营调价听证推进与批复回写", needApprove, h.t50PppConApprovePriceAdjust)

	bizR(g, "GET", "/take-or-pay", "查询保底水量结算台账", h.t50PppConListTakeOrPay)
	bizR(g, "POST", "/take-or-pay/calculate", "精算月度保底水量与按效付费", needWrite, h.t50PppConCalcTakeOrPayHandler)
	bizR(g, "POST", "/take-or-pay/:id/confirm", "确认或核销保底水量结算单", needApprove, h.t50PppConConfirmTakeOrPay)

	// 集团合同法务与防超付付款里程碑矩阵
	bizR(g, "GET", "/contracts", "查询集团合同法务主档", h.t50PppConListContracts)
	bizR(g, "GET", "/contracts/:id/detail", "查询集团合同全景详情与里程碑", h.t50PppConGetContractDetail)
	bizR(g, "POST", "/contracts", "新建集团法务合同", needWrite, h.t50PppConCreateContract)
	bizR(g, "POST", "/contracts/:id/change", "登记合同变更签证与双审留痕", needWrite, h.t50PppConChangeContract)
	bizR(g, "POST", "/contracts/:id/milestones", "新增合同付款或收款里程碑节点", needWrite, h.t50PppConCreateMilestone)
	bizR(g, "POST", "/milestones/:id/pay", "提交发票或防超付核准付款里程碑", needWrite, h.t50PppConPayMilestone)
}

// ---------------------------------------------------------------- 总览 API

func (h *H) t50PppConOverview(c *gin.Context) {
	sc := mw.Get(c)

	qc := t50PppConScopeQuery(h.DB.Model(&T50PppConcession{}), sc)
	qc, ok := t50PppConCheckPlantQuery(c, sc, qc, "特许经营数据")
	if !ok {
		return
	}
	var cons []T50PppConcession
	qc.Order("id ASC").Find(&cons)

	qa := t50PppConScopeQuery(h.DB.Model(&T50PppPriceAdjust{}), sc)
	qa, _ = t50PppConCheckPlantQuery(c, sc, qa, "调价数据")
	var adjusts []T50PppPriceAdjust
	qa.Find(&adjusts)

	qt := t50PppConScopeQuery(h.DB.Model(&T50PppTakeOrPay{}), sc)
	qt, _ = t50PppConCheckPlantQuery(c, sc, qt, "保底结算数据")
	var settles []T50PppTakeOrPay
	qt.Order("period_month DESC, id ASC").Find(&settles)

	qg := t50PppConScopeQuery(h.DB.Model(&T50GroupContract{}), sc)
	qg, _ = t50PppConCheckPlantQuery(c, sc, qg, "合同数据")
	var contracts []T50GroupContract
	qg.Order("id ASC").Find(&contracts)

	qm := t50PppConScopeQuery(h.DB.Model(&T50ContractMilestone{}), sc)
	qm, _ = t50PppConCheckPlantQuery(c, sc, qm, "里程碑数据")
	var milestones []T50ContractMilestone
	qm.Order("due_date ASC, seq_no ASC").Find(&milestones)

	plantIDs := make([]uint, 0, len(cons)+len(contracts))
	for _, r := range cons {
		plantIDs = append(plantIDs, r.PlantID)
	}
	for _, r := range contracts {
		plantIDs = append(plantIDs, r.PlantID)
	}
	pMap := t50PppConPlantMap(h.DB, plantIDs)

	// 特许经营 KPI 汇总
	var totalInvestWan, remSum, reserveSum, targetReserveSum, shortfallVolWan, shortfallFeeEstWan, totalPayableWan float64
	var operatingCount, adjustingCount, handbackPrepCount, adjustDueCount int
	reserveProgress := make([]gin.H, 0, len(cons))
	conMap := map[uint]T50PppConcession{}
	for i := range cons {
		t50PppConEnrichConcession(&cons[i], pMap)
		conMap[cons[i].ID] = cons[i]
		totalInvestWan += cons[i].TotalInvestWan
		remSum += cons[i].RemainingYears
		reserveSum += cons[i].HandbackReserveWan
		targetReserveSum += cons[i].TargetReserveWan
		if cons[i].AdjustDueFlag {
			adjustDueCount++
		}
		switch cons[i].ProjStatus {
		case "operating":
			operatingCount++
		case "price_adjusting":
			adjustingCount++
		case "handback_prep":
			handbackPrepCount++
		}
		reserveProgress = append(reserveProgress, gin.H{
			"id":                 cons[i].ID,
			"projectCode":        cons[i].ProjectCode,
			"projectName":        cons[i].ProjectName,
			"modeType":           cons[i].ModeType,
			"remainingYears":     cons[i].RemainingYears,
			"handbackReserveWan": cons[i].HandbackReserveWan,
			"targetReserveWan":   cons[i].TargetReserveWan,
			"reserveRatioPct":    cons[i].ReserveRatioPct,
			"projStatus":         cons[i].ProjStatus,
		})
	}
	avgRemainingYears := 0.0
	if len(cons) > 0 {
		avgRemainingYears = t50PppConRound2(remSum / float64(len(cons)))
	}
	reserveRatioPct := 0.0
	if targetReserveSum > 0 {
		reserveRatioPct = t50PppConRound2(reserveSum / targetReserveSum * 100.0)
	}

	var pendingAdjusts int
	for _, a := range adjusts {
		if a.AdjustStage == "submitted" || a.AdjustStage == "hearing" {
			pendingAdjusts++
		}
	}

	// 按项目取最新月份保底水量对比 + 累计补差
	latestVolByProj := map[uint]T50PppTakeOrPay{}
	for _, s := range settles {
		shortfallVolWan += s.ShortfallVolWan
		shortfallFeeEstWan += s.ShortfallVolWan * s.BasePriceYuan
		totalPayableWan += s.PayableFeeWan
		cur, exists := latestVolByProj[s.ConcessionID]
		if !exists || s.PeriodMonth > cur.PeriodMonth {
			latestVolByProj[s.ConcessionID] = s
		}
	}
	volCompare := make([]gin.H, 0, len(cons))
	for _, con := range cons {
		s, ok := latestVolByProj[con.ID]
		gVol := 0.0
		aVol := 0.0
		sfVol := 0.0
		exVol := 0.0
		pMonth := ""
		if ok {
			gVol = s.GuaranteedVolWan
			aVol = s.ActualVolWan
			sfVol = s.ShortfallVolWan
			exVol = s.ExcessVolWan
			pMonth = s.PeriodMonth
		}
		volCompare = append(volCompare, gin.H{
			"id":               con.ID,
			"projectCode":      con.ProjectCode,
			"projectName":      con.ProjectName,
			"periodMonth":      pMonth,
			"guaranteedVolWan": gVol,
			"actualVolWan":     aVol,
			"shortfallVolWan":  sfVol,
			"excessVolWan":     exVol,
		})
	}

	// 合同 KPI 与图表聚合
	var incomeTotalWan, expenseTotalWan, incomeRecWan, expensePaidWan, retentionTotalWan float64
	var changeWarnCount, expiringSoonCount int
	type catAgg struct {
		incomeAmt   float64
		incomeExec  float64
		expenseAmt  float64
		expenseExec float64
	}
	catMap := map[string]*catAgg{}
	for _, k := range t50PppConCatOrder {
		catMap[k] = &catAgg{}
	}
	for i := range contracts {
		t50PppConCalcContract(&contracts[i])
		ca := catMap[contracts[i].Category]
		if ca == nil {
			ca = &catAgg{}
			catMap[contracts[i].Category] = ca
		}
		if contracts[i].Direction == "income" {
			incomeTotalWan += contracts[i].CurrentAmtWan
			incomeRecWan += contracts[i].PaidOrRecWan
			ca.incomeAmt += contracts[i].CurrentAmtWan
			ca.incomeExec += contracts[i].PaidOrRecWan
		} else {
			expenseTotalWan += contracts[i].CurrentAmtWan
			expensePaidWan += contracts[i].PaidOrRecWan
			ca.expenseAmt += contracts[i].CurrentAmtWan
			ca.expenseExec += contracts[i].PaidOrRecWan
		}
		retentionTotalWan += contracts[i].RetentionWan
		if contracts[i].ChangeWarn {
			changeWarnCount++
		}
		if contracts[i].ExpiringSoon {
			expiringSoonCount++
		}
	}
	contractByCategory := make([]gin.H, 0, len(t50PppConCatOrder))
	for _, k := range t50PppConCatOrder {
		ca := catMap[k]
		incPct := 0.0
		if ca.incomeAmt > 0 {
			incPct = t50PppConRound2(ca.incomeExec / ca.incomeAmt * 100.0)
		}
		expPct := 0.0
		if ca.expenseAmt > 0 {
			expPct = t50PppConRound2(ca.expenseExec / ca.expenseAmt * 100.0)
		}
		contractByCategory = append(contractByCategory, gin.H{
			"category":      k,
			"label":         t50PppConCatLabels[k],
			"incomeAmtWan":  t50PppConRound2(ca.incomeAmt),
			"incomeExecWan": t50PppConRound2(ca.incomeExec),
			"incomeExecPct": incPct,
			"expenseAmtWan": t50PppConRound2(ca.expenseAmt),
			"expensePaid":   t50PppConRound2(ca.expenseExec),
			"expensePct":    expPct,
		})
	}

	// 里程碑汇总与图表
	var pendingMilestoneCount, submittedMilestoneCount, paidMilestoneCount int
	var pendingMilestoneAmtWan, paidMilestoneAmtWan float64
	milestoneByStatus := map[string]struct {
		plan float64
		act  float64
		cnt  int
	}{}
	for _, m := range milestones {
		st := milestoneByStatus[m.NodeStatus]
		st.plan += m.PlanAmtWan
		st.act += m.ActualAmtWan
		st.cnt++
		milestoneByStatus[m.NodeStatus] = st
		switch m.NodeStatus {
		case "pending":
			pendingMilestoneCount++
			pendingMilestoneAmtWan += m.PlanAmtWan
		case "submitted":
			submittedMilestoneCount++
			pendingMilestoneAmtWan += m.PlanAmtWan
		case "paid":
			paidMilestoneCount++
			paidMilestoneAmtWan += m.ActualAmtWan
		}
	}
	milestoneByContract := make([]gin.H, 0, len(contracts))
	mPlanMap := map[uint]float64{}
	mPaidMap := map[uint]float64{}
	for _, m := range milestones {
		mPlanMap[m.ContractID] += m.PlanAmtWan
		if m.NodeStatus == "paid" {
			mPaidMap[m.ContractID] += m.ActualAmtWan
		}
	}
	for _, ct := range contracts {
		milestoneByContract = append(milestoneByContract, gin.H{
			"contractId":   ct.ID,
			"contractNo":   ct.ContractNo,
			"contractName": ct.ContractName,
			"direction":    ct.Direction,
			"currentAmt":   ct.CurrentAmtWan,
			"planAmtWan":   t50PppConRound2(mPlanMap[ct.ID]),
			"actualAmtWan": t50PppConRound2(mPaidMap[ct.ID]),
		})
	}

	resp.OK(c, gin.H{
		"ppp": gin.H{
			"projectCount":       len(cons),
			"operatingCount":     operatingCount,
			"adjustingCount":     adjustingCount,
			"handbackPrepCount":  handbackPrepCount,
			"adjustDueCount":     adjustDueCount,
			"pendingAdjusts":     pendingAdjusts,
			"totalInvestWan":     t50PppConRound2(totalInvestWan),
			"avgRemainingYears":  avgRemainingYears,
			"handbackReserveWan": t50PppConRound2(reserveSum),
			"targetReserveWan":   t50PppConRound2(targetReserveSum),
			"reserveRatioPct":    reserveRatioPct,
			"shortfallVolWan":    t50PppConRound2(shortfallVolWan),
			"shortfallFeeEstWan": t50PppConRound2(shortfallFeeEstWan),
			"totalPayableWan":    t50PppConRound2(totalPayableWan),
			"settleCount":        len(settles),
		},
		"contracts": gin.H{
			"contractCount":           len(contracts),
			"incomeTotalWan":          t50PppConRound2(incomeTotalWan),
			"incomeRecWan":            t50PppConRound2(incomeRecWan),
			"expenseTotalWan":         t50PppConRound2(expenseTotalWan),
			"expensePaidWan":          t50PppConRound2(expensePaidWan),
			"retentionTotalWan":       t50PppConRound2(retentionTotalWan),
			"changeWarnCount":         changeWarnCount,
			"expiringSoonCount":       expiringSoonCount,
			"milestoneTotalCount":     len(milestones),
			"pendingMilestoneCount":   pendingMilestoneCount,
			"submittedMilestoneCount": submittedMilestoneCount,
			"paidMilestoneCount":      paidMilestoneCount,
			"pendingMilestoneAmtWan":  t50PppConRound2(pendingMilestoneAmtWan),
			"paidMilestoneAmtWan":     t50PppConRound2(paidMilestoneAmtWan),
		},
		"charts": gin.H{
			"volCompare":          volCompare,
			"reserveProgress":     reserveProgress,
			"contractByCategory":  contractByCategory,
			"milestoneByContract": milestoneByContract,
		},
	})
}

// ---------------------------------------------------------------- 1. 特许经营项目主档 API

func (h *H) t50PppConListConcessions(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	q := t50PppConScopeQuery(h.DB.Model(&T50PppConcession{}), sc)
	q, ok := t50PppConCheckPlantQuery(c, sc, q, "特许经营项目")
	if !ok {
		return
	}
	if mt := strings.TrimSpace(c.Query("modeType")); mt != "" {
		q = q.Where("mode_type = ?", mt)
	}
	if st := strings.TrimSpace(c.Query("projStatus")); st != "" {
		q = q.Where("proj_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("project_code LIKE ? OR project_name LIKE ? OR grantor_gov LIKE ?", like, like, like)
	}
	var all []T50PppConcession
	q.Order("remaining_years ASC, id ASC").Find(&all)
	pids := make([]uint, 0, len(all))
	for _, r := range all {
		pids = append(pids, r.PlantID)
	}
	pMap := t50PppConPlantMap(h.DB, pids)
	for i := range all {
		t50PppConEnrichConcession(&all[i], pMap)
	}
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].RemainingYears < all[j].RemainingYears
	})
	resp.OK(c, gin.H{
		"list":  t50PppConPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t50PppConGetConcessionDetail(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var con T50PppConcession
	if h.DB.Limit(1).Find(&con, id); con.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该特许经营项目")
		return
	}
	if !bizHasPlant(sc, con.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站特许经营项目")
		return
	}
	pMap := t50PppConPlantMap(h.DB, []uint{con.PlantID})
	t50PppConEnrichConcession(&con, pMap)

	var adjusts []T50PppPriceAdjust
	h.DB.Where("concession_id = ?", con.ID).Order("id DESC").Find(&adjusts)
	annualGuaranteedVol := con.DesignCapWanM3D * 365.0 * con.GuaranteedRatioPct / 100.0
	for i := range adjusts {
		adjusts[i].PlantName = pMap[adjusts[i].PlantID]
		adjusts[i].TriggerThreshold = con.TriggerThresholdPct
		adjusts[i].AnnualImpactWan = t50PppConRound2((adjusts[i].ProposedPriceYuan - adjusts[i].OldPriceYuan) * annualGuaranteedVol)
	}

	var settles []T50PppTakeOrPay
	h.DB.Where("concession_id = ?", con.ID).Order("period_month DESC, id DESC").Find(&settles)
	for i := range settles {
		settles[i].PlantName = pMap[settles[i].PlantID]
		settles[i].ProjectName = con.ProjectName
		_, settles[i].PerfTierLabel = t50PppConPerfRule(settles[i].KpiScore)
	}

	var totalShortfallWan, totalExcessWan, totalPayableWan float64
	for _, s := range settles {
		totalShortfallWan += s.ShortfallVolWan
		totalExcessWan += s.ExcessVolWan
		totalPayableWan += s.PayableFeeWan
	}

	resp.OK(c, gin.H{
		"concession": con,
		"adjusts":    adjusts,
		"settles":    settles,
		"stats": gin.H{
			"adjustCount":       len(adjusts),
			"settleCount":       len(settles),
			"totalShortfallWan": t50PppConRound2(totalShortfallWan),
			"totalExcessWan":    t50PppConRound2(totalExcessWan),
			"totalPayableWan":   t50PppConRound2(totalPayableWan),
		},
	})
}

func (h *H) t50PppConCreateConcession(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		ProjectCode         string  `json:"projectCode"`
		PlantID             uint    `json:"plantId"`
		ProjectName         string  `json:"projectName"`
		ModeType            string  `json:"modeType"`
		GrantorGov          string  `json:"grantorGov"`
		TotalInvestWan      float64 `json:"totalInvestWan"`
		ConcessionYears     int     `json:"concessionYears"`
		StartDate           string  `json:"startDate"`
		HandbackDate        string  `json:"handbackDate"`
		DesignCapWanM3D     float64 `json:"designCapWanM3D"`
		GuaranteedRatioPct  float64 `json:"guaranteedRatioPct"`
		BaseUnitPrice       float64 `json:"baseUnitPrice"`
		ExcessDiscountRatio float64 `json:"excessDiscountRatio"`
		LastAdjustDate      string  `json:"lastAdjustDate"`
		AdjustCycleYears    int     `json:"adjustCycleYears"`
		TriggerThresholdPct float64 `json:"triggerThresholdPct"`
		HandbackReserveWan  float64 `json:"handbackReserveWan"`
		TargetReserveWan    float64 `json:"targetReserveWan"`
		ProjStatus          string  `json:"projStatus"`
		Note                string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建特许经营项目")
		return
	}
	name := t50PppConClip(req.ProjectName, 128)
	gov := t50PppConClip(req.GrantorGov, 128)
	if name == "" || gov == "" {
		resp.Fail(c, http.StatusBadRequest, "项目名称与政府实施机构不能为空")
		return
	}
	mode := strings.ToUpper(strings.TrimSpace(req.ModeType))
	if !t50PppConModeTypes[mode] {
		resp.Fail(c, http.StatusBadRequest, "特许经营模式须为 BOT/TOT/PPP/ROT")
		return
	}
	if !t50PppConFinite(req.TotalInvestWan) || req.TotalInvestWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "总投资额必须大于 0")
		return
	}
	if req.ConcessionYears < 5 || req.ConcessionYears > 50 {
		resp.Fail(c, http.StatusBadRequest, "特许经营年限须在 5~50 年之间")
		return
	}
	if !t50PppConValidDate(req.StartDate) || !t50PppConValidDate(req.HandbackDate) || req.HandbackDate <= req.StartDate {
		resp.Fail(c, http.StatusBadRequest, "起算日期与期满移交日期格式须为 YYYY-MM-DD，且移交日须晚于起算日")
		return
	}
	if !t50PppConFinite(req.DesignCapWanM3D) || req.DesignCapWanM3D <= 0 {
		resp.Fail(c, http.StatusBadRequest, "设计处理规模必须大于 0")
		return
	}
	if req.GuaranteedRatioPct <= 0 || req.GuaranteedRatioPct > 100 {
		resp.Fail(c, http.StatusBadRequest, "保底水量比例须在 (0, 100] 区间内")
		return
	}
	if !t50PppConFinite(req.BaseUnitPrice) || req.BaseUnitPrice <= 0 {
		resp.Fail(c, http.StatusBadRequest, "核定基本服务费单价必须大于 0")
		return
	}
	excessRatio := req.ExcessDiscountRatio
	if excessRatio == 0 {
		excessRatio = 0.45
	}
	if excessRatio <= 0 || excessRatio > 1 {
		resp.Fail(c, http.StatusBadRequest, "超保底折价系数须在 (0, 1] 区间内")
		return
	}
	cycle := req.AdjustCycleYears
	if cycle == 0 {
		cycle = 3
	}
	if cycle < 1 || cycle > 10 {
		resp.Fail(c, http.StatusBadRequest, "调价周期须在 1~10 年之间")
		return
	}
	threshold := req.TriggerThresholdPct
	if threshold == 0 {
		threshold = 5.0
	}
	if threshold <= 0 || threshold > 50 {
		resp.Fail(c, http.StatusBadRequest, "联动调价触发阈值须在 (0, 50] 区间内")
		return
	}
	if req.HandbackReserveWan < 0 || req.TargetReserveWan < 0 {
		resp.Fail(c, http.StatusBadRequest, "重置准备金金额不能为负数")
		return
	}
	lastAdj := strings.TrimSpace(req.LastAdjustDate)
	if lastAdj == "" {
		lastAdj = strings.TrimSpace(req.StartDate)
	} else if !t50PppConValidDate(lastAdj) {
		resp.Fail(c, http.StatusBadRequest, "上次调价日期格式须为 YYYY-MM-DD")
		return
	}
	status := strings.TrimSpace(req.ProjStatus)
	if status == "" {
		status = "operating"
	}
	if !t50PppConProjStatuses[status] {
		resp.Fail(c, http.StatusBadRequest, "项目状态不合法")
		return
	}
	code := t50PppConClip(req.ProjectCode, 48)
	if code == "" {
		code = t50PppConNextCode(mode)
	}
	var dup int64
	h.DB.Model(&T50PppConcession{}).Where("project_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "项目编码已存在，请更换编码")
		return
	}

	row := T50PppConcession{
		ProjectCode:         code,
		PlantID:             req.PlantID,
		ProjectName:         name,
		ModeType:            mode,
		GrantorGov:          gov,
		TotalInvestWan:      t50PppConRound2(req.TotalInvestWan),
		ConcessionYears:     req.ConcessionYears,
		StartDate:           strings.TrimSpace(req.StartDate),
		HandbackDate:        strings.TrimSpace(req.HandbackDate),
		RemainingYears:      t50PppConCalcRemainingYears(req.HandbackDate, status),
		DesignCapWanM3D:     t50PppConRound2(req.DesignCapWanM3D),
		GuaranteedRatioPct:  t50PppConRound2(req.GuaranteedRatioPct),
		BaseUnitPrice:       t50PppConRound4(req.BaseUnitPrice),
		ExcessDiscountRatio: t50PppConRound4(excessRatio),
		LastAdjustDate:      lastAdj,
		AdjustCycleYears:    cycle,
		TriggerThresholdPct: t50PppConRound2(threshold),
		HandbackReserveWan:  t50PppConRound2(req.HandbackReserveWan),
		TargetReserveWan:    t50PppConRound2(req.TargetReserveWan),
		ProjStatus:          status,
		Note:                t50PppConClip(req.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建特许经营项目失败")
		return
	}
	t50PppConEnrichConcession(&row, t50PppConPlantMap(h.DB, []uint{row.PlantID}))
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 2. 法定水价联动调价公式引擎 API

func (h *H) t50PppConListPriceAdjusts(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	q := t50PppConScopeQuery(h.DB.Model(&T50PppPriceAdjust{}), sc)
	q, ok := t50PppConCheckPlantQuery(c, sc, q, "调价申请")
	if !ok {
		return
	}
	if cid := strings.TrimSpace(c.Query("concessionId")); cid != "" {
		if v, err := strconv.ParseUint(cid, 10, 32); err == nil && v > 0 {
			q = q.Where("concession_id = ?", v)
		}
	}
	if st := strings.TrimSpace(c.Query("adjustStage")); st != "" {
		q = q.Where("adjust_stage = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("adjust_code LIKE ? OR project_code LIKE ? OR project_name LIKE ? OR hearing_ref_no LIKE ?", like, like, like, like)
	}
	var all []T50PppPriceAdjust
	q.Order("id DESC").Find(&all)
	pids := make([]uint, 0, len(all))
	cids := make([]uint, 0, len(all))
	for _, r := range all {
		pids = append(pids, r.PlantID)
		cids = append(cids, r.ConcessionID)
	}
	pMap := t50PppConPlantMap(h.DB, pids)
	conMap := map[uint]T50PppConcession{}
	if len(cids) > 0 {
		var cs []T50PppConcession
		h.DB.Where("id IN ?", cids).Find(&cs)
		for _, cc := range cs {
			conMap[cc.ID] = cc
		}
	}
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
		if con, ok2 := conMap[all[i].ConcessionID]; ok2 {
			all[i].TriggerThreshold = con.TriggerThresholdPct
			annualVol := con.DesignCapWanM3D * 365.0 * con.GuaranteedRatioPct / 100.0
			all[i].AnnualImpactWan = t50PppConRound2((all[i].ProposedPriceYuan - all[i].OldPriceYuan) * annualVol)
		}
	}
	resp.OK(c, gin.H{
		"list":  t50PppConPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t50PppConSimulatePriceAdjust(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		ConcessionID       uint     `json:"concessionId"`
		DryRun             bool     `json:"dryRun"`
		WeightPower        *float64 `json:"weightPower"`
		WeightChem         *float64 `json:"weightChem"`
		WeightLabor        *float64 `json:"weightLabor"`
		WeightCpi          *float64 `json:"weightCpi"`
		WeightFixed        *float64 `json:"weightFixed"`
		DeltaPowerPct      float64  `json:"deltaPowerPct"`
		DeltaChemPct       float64  `json:"deltaChemPct"`
		DeltaLaborPct      float64  `json:"deltaLaborPct"`
		DeltaCpiPct        float64  `json:"deltaCpiPct"`
		AdjustStage        string   `json:"adjustStage"`
		ApplicantName      string   `json:"applicantName"`
		SpecialPolicyBasis string   `json:"specialPolicyBasis"`
		Note               string   `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.ConcessionID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择关联的特许经营项目")
		return
	}
	var con T50PppConcession
	if h.DB.Limit(1).Find(&con, req.ConcessionID); con.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到关联的特许经营项目")
		return
	}
	if !bizHasPlant(sc, con.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站特许经营项目调价")
		return
	}

	wp := 0.28
	wc := 0.16
	wl := 0.22
	wcpi := 0.19
	wf := 0.15
	if req.WeightPower != nil {
		wp = *req.WeightPower
	}
	if req.WeightChem != nil {
		wc = *req.WeightChem
	}
	if req.WeightLabor != nil {
		wl = *req.WeightLabor
	}
	if req.WeightCpi != nil {
		wcpi = *req.WeightCpi
	}
	if req.WeightFixed != nil {
		wf = *req.WeightFixed
	}

	weightSum, err := t50PppConCheckWeights(wp, wc, wl, wcpi, wf)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	for _, d := range []struct {
		n string
		v float64
	}{
		{"电价涨幅", req.DeltaPowerPct},
		{"药剂涨幅", req.DeltaChemPct},
		{"人工涨幅", req.DeltaLaborPct},
		{"CPI 涨幅", req.DeltaCpiPct},
	} {
		if !t50PppConFinite(d.v) || d.v < -50 || d.v > 200 {
			resp.Fail(c, http.StatusBadRequest, d.n+"须在 -50% ~ 200% 合理区间内")
			return
		}
	}

	composite := t50PppConRound4(
		wp*req.DeltaPowerPct +
			wc*req.DeltaChemPct +
			wl*req.DeltaLaborPct +
			wcpi*req.DeltaCpiPct,
	)
	oldPrice := t50PppConRound4(con.BaseUnitPrice)
	proposedPrice := t50PppConRound4(oldPrice * (1.0 + composite/100.0))
	if proposedPrice <= 0 {
		resp.Fail(c, http.StatusBadRequest, "测算新单价必须大于 0，请检查各因子变动幅度")
		return
	}
	triggerMet := composite >= con.TriggerThresholdPct-1e-9
	annualGuaranteedVol := t50PppConRound2(con.DesignCapWanM3D * 365.0 * con.GuaranteedRatioPct / 100.0)
	annualImpactWan := t50PppConRound2((proposedPrice - oldPrice) * annualGuaranteedVol)
	formulaText := fmt.Sprintf(
		"综合成本指数 = %.2f×(%.2f%%) + %.2f×(%.2f%%) + %.2f×(%.2f%%) + %.2f×(%.2f%%) = %.4f%%；建议新单价 = %.4f × (1 + %.4f%%) = %.4f 元/m³",
		wp, req.DeltaPowerPct, wc, req.DeltaChemPct, wl, req.DeltaLaborPct, wcpi, req.DeltaCpiPct, composite,
		oldPrice, composite, proposedPrice,
	)

	if req.DryRun {
		resp.OK(c, gin.H{
			"dryRun":              true,
			"concessionId":        con.ID,
			"projectCode":         con.ProjectCode,
			"projectName":         con.ProjectName,
			"oldPriceYuan":        oldPrice,
			"weightSum":           weightSum,
			"weightPower":         t50PppConRound4(wp),
			"weightChem":          t50PppConRound4(wc),
			"weightLabor":         t50PppConRound4(wl),
			"weightCpi":           t50PppConRound4(wcpi),
			"weightFixed":         t50PppConRound4(wf),
			"deltaPowerPct":       t50PppConRound2(req.DeltaPowerPct),
			"deltaChemPct":        t50PppConRound2(req.DeltaChemPct),
			"deltaLaborPct":       t50PppConRound2(req.DeltaLaborPct),
			"deltaCpiPct":         t50PppConRound2(req.DeltaCpiPct),
			"compositeIndexPct":   composite,
			"proposedPriceYuan":   proposedPrice,
			"triggerThresholdPct": con.TriggerThresholdPct,
			"triggerMet":          triggerMet,
			"annualGuaranteedVol": annualGuaranteedVol,
			"annualImpactWan":     annualImpactWan,
			"formulaText":         formulaText,
		})
		return
	}

	stage := strings.TrimSpace(req.AdjustStage)
	if stage == "" {
		stage = "submitted"
	}
	if stage != "draft" && stage != "submitted" && stage != "hearing" {
		resp.Fail(c, http.StatusBadRequest, "新建调价申请阶段仅支持 draft/submitted/hearing")
		return
	}
	specialBasis := t50PppConClip(req.SpecialPolicyBasis, 300)
	if (stage == "submitted" || stage == "hearing") && !triggerMet && specialBasis == "" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf(
			"综合成本变动幅(%.2f%%)未达触发调价阈值(%.2f%%)，禁止提交正式调价申请（特殊政策调价请填写依据）",
			composite, con.TriggerThresholdPct,
		))
		return
	}

	applicant := t50PppConClip(req.ApplicantName, 64)
	if applicant == "" {
		applicant = t50PppConActor(c)
	}
	note := t50PppConClip(req.Note, 800)
	if specialBasis != "" {
		note = t50PppConAppendNote(note, "【特殊政策调价依据】"+specialBasis, 1024)
	}

	row := T50PppPriceAdjust{
		AdjustCode:        t50PppConNextCode("PA"),
		PlantID:           con.PlantID,
		ConcessionID:      con.ID,
		ProjectCode:       con.ProjectCode,
		ProjectName:       con.ProjectName,
		OldPriceYuan:      oldPrice,
		WeightPower:       t50PppConRound4(wp),
		WeightChem:        t50PppConRound4(wc),
		WeightLabor:       t50PppConRound4(wl),
		WeightCpi:         t50PppConRound4(wcpi),
		WeightFixed:       t50PppConRound4(wf),
		DeltaPowerPct:     t50PppConRound2(req.DeltaPowerPct),
		DeltaChemPct:      t50PppConRound2(req.DeltaChemPct),
		DeltaLaborPct:     t50PppConRound2(req.DeltaLaborPct),
		DeltaCpiPct:       t50PppConRound2(req.DeltaCpiPct),
		CompositeIndexPct: composite,
		ProposedPriceYuan: proposedPrice,
		TriggerMet:        triggerMet,
		AdjustStage:       stage,
		ApplicantName:     applicant,
		Note:              note,
	}
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if (stage == "submitted" || stage == "hearing") && con.ProjStatus == "operating" {
			return tx.Model(&T50PppConcession{}).Where("id = ?", con.ID).Update("proj_status", "price_adjusting").Error
		}
		return nil
	}); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交调价申请失败")
		return
	}
	row.PlantName = t50PppConPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	row.TriggerThreshold = con.TriggerThresholdPct
	row.AnnualImpactWan = annualImpactWan
	resp.OK(c, row)
}

func (h *H) t50PppConApprovePriceAdjust(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		Action             string  `json:"action"` // approve|reject|hearing|submit
		ApprovedPriceYuan  float64 `json:"approvedPriceYuan"`
		HearingRefNo       string  `json:"hearingRefNo"`
		ApproverName       string  `json:"approverName"`
		EffectiveDate      string  `json:"effectiveDate"`
		SpecialPolicyBasis string  `json:"specialPolicyBasis"`
		Note               string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "approve"
	}

	var updatedAdj T50PppPriceAdjust
	var updatedCon T50PppConcession
	var httpErr int
	var errMsg string

	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		var adj T50PppPriceAdjust
		if t50PppConLockForUpdate(tx).Limit(1).Find(&adj, id); adj.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到该水价调整申请单"
			return fmt.Errorf("%s", errMsg)
		}
		if !bizHasPlant(sc, adj.PlantID) {
			httpErr = http.StatusForbidden
			errMsg = "无权审批该厂站调价申请"
			return fmt.Errorf("%s", errMsg)
		}
		var con T50PppConcession
		if t50PppConLockForUpdate(tx).Limit(1).Find(&con, adj.ConcessionID); con.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到关联的特许经营项目"
			return fmt.Errorf("%s", errMsg)
		}

		actor := t50PppConClip(req.ApproverName, 64)
		if actor == "" {
			actor = t50PppConActor(c)
		}

		switch action {
		case "submit":
			if adj.AdjustStage != "draft" {
				httpErr = http.StatusBadRequest
				errMsg = "仅草稿状态可提交正式调价申请"
				return fmt.Errorf("%s", errMsg)
			}
			specialBasis := t50PppConClip(req.SpecialPolicyBasis, 300)
			if !adj.TriggerMet && specialBasis == "" && !strings.Contains(adj.Note, "【特殊政策调价依据】") {
				httpErr = http.StatusBadRequest
				errMsg = fmt.Sprintf("综合成本变动幅(%.2f%%)未达触发阈值(%.2f%%)，禁止提交正式调价申请", adj.CompositeIndexPct, con.TriggerThresholdPct)
				return fmt.Errorf("%s", errMsg)
			}
			adj.AdjustStage = "submitted"
			if specialBasis != "" {
				adj.Note = t50PppConAppendNote(adj.Note, "【特殊政策调价依据】"+specialBasis, 1024)
			}
			if err := tx.Save(&adj).Error; err != nil {
				return err
			}
			if con.ProjStatus == "operating" {
				con.ProjStatus = "price_adjusting"
				if err := tx.Model(&T50PppConcession{}).Where("id = ?", con.ID).Update("proj_status", con.ProjStatus).Error; err != nil {
					return err
				}
			}

		case "hearing":
			if adj.AdjustStage != "submitted" {
				httpErr = http.StatusBadRequest
				errMsg = "仅已提交状态可推进至价格听证阶段"
				return fmt.Errorf("%s", errMsg)
			}
			adj.AdjustStage = "hearing"
			if ref := t50PppConClip(req.HearingRefNo, 80); ref != "" {
				adj.HearingRefNo = ref
			}
			adj.Note = t50PppConAppendNote(adj.Note, req.Note, 1024)
			if err := tx.Save(&adj).Error; err != nil {
				return err
			}

		case "reject":
			if adj.AdjustStage != "submitted" && adj.AdjustStage != "hearing" {
				httpErr = http.StatusBadRequest
				errMsg = "当前状态不允许驳回"
				return fmt.Errorf("%s", errMsg)
			}
			if strings.EqualFold(strings.TrimSpace(adj.ApplicantName), strings.TrimSpace(actor)) {
				httpErr = http.StatusBadRequest
				errMsg = "驳回人与申报人不得为同一人"
				return fmt.Errorf("%s", errMsg)
			}
			adj.AdjustStage = "rejected"
			adj.ApproverName = actor
			adj.Note = t50PppConAppendNote(adj.Note, "【驳回意见】"+strings.TrimSpace(req.Note), 1024)
			if err := tx.Save(&adj).Error; err != nil {
				return err
			}
			if con.ProjStatus == "price_adjusting" {
				con.ProjStatus = "operating"
				_ = tx.Model(&T50PppConcession{}).Where("id = ?", con.ID).Update("proj_status", con.ProjStatus).Error
			}

		case "approve":
			if adj.AdjustStage != "submitted" && adj.AdjustStage != "hearing" {
				httpErr = http.StatusBadRequest
				errMsg = "仅已提交或听证中状态的调价单可执行批复"
				return fmt.Errorf("%s", errMsg)
			}
			if strings.EqualFold(strings.TrimSpace(adj.ApplicantName), strings.TrimSpace(actor)) {
				httpErr = http.StatusBadRequest
				errMsg = "调价批复必须异人审批，审批人与申报人不得为同一人"
				return fmt.Errorf("%s", errMsg)
			}
			hearingRef := t50PppConClip(req.HearingRefNo, 80)
			if hearingRef == "" {
				hearingRef = strings.TrimSpace(adj.HearingRefNo)
			}
			if hearingRef == "" {
				httpErr = http.StatusBadRequest
				errMsg = "批复调价必须填写价格听证/政府批复文号（hearingRefNo）"
				return fmt.Errorf("%s", errMsg)
			}
			approvedPrice := req.ApprovedPriceYuan
			if approvedPrice == 0 {
				approvedPrice = adj.ProposedPriceYuan
			}
			if !t50PppConFinite(approvedPrice) || approvedPrice <= 0 {
				httpErr = http.StatusBadRequest
				errMsg = "批复核定新单价必须大于 0"
				return fmt.Errorf("%s", errMsg)
			}
			effDate := strings.TrimSpace(req.EffectiveDate)
			if effDate == "" {
				effDate = bizToday()
			} else if !t50PppConValidDate(effDate) {
				httpErr = http.StatusBadRequest
				errMsg = "生效日期格式须为 YYYY-MM-DD"
				return fmt.Errorf("%s", errMsg)
			}

			adj.AdjustStage = "approved"
			adj.ApprovedPriceYuan = t50PppConRound4(approvedPrice)
			adj.HearingRefNo = hearingRef
			adj.ApproverName = actor
			adj.EffectiveDate = effDate
			adj.Note = t50PppConAppendNote(adj.Note, req.Note, 1024)
			if err := tx.Save(&adj).Error; err != nil {
				return err
			}

			// 原子回写特许经营主表新核定基本水价与上次调价日期
			con.BaseUnitPrice = adj.ApprovedPriceYuan
			con.LastAdjustDate = effDate
			if con.ProjStatus == "price_adjusting" {
				con.ProjStatus = "operating"
			}
			if err := tx.Model(&T50PppConcession{}).Where("id = ?", con.ID).Updates(map[string]any{
				"base_unit_price":  con.BaseUnitPrice,
				"last_adjust_date": con.LastAdjustDate,
				"proj_status":      con.ProjStatus,
			}).Error; err != nil {
				return err
			}

		default:
			httpErr = http.StatusBadRequest
			errMsg = "不支持的调价审批动作"
			return fmt.Errorf("%s", errMsg)
		}

		updatedAdj = adj
		updatedCon = con
		return nil
	})
	if txErr != nil {
		if httpErr > 0 {
			resp.Fail(c, httpErr, errMsg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "调价审批处理失败")
		return
	}

	pMap := t50PppConPlantMap(h.DB, []uint{updatedCon.PlantID})
	t50PppConEnrichConcession(&updatedCon, pMap)
	updatedAdj.PlantName = pMap[updatedAdj.PlantID]
	updatedAdj.TriggerThreshold = updatedCon.TriggerThresholdPct
	resp.OK(c, gin.H{
		"adjust":     updatedAdj,
		"concession": updatedCon,
	})
}

// ---------------------------------------------------------------- 3. 保底水量 Take-or-Pay 结算 API

func (h *H) t50PppConListTakeOrPay(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	q := t50PppConScopeQuery(h.DB.Model(&T50PppTakeOrPay{}), sc)
	q, ok := t50PppConCheckPlantQuery(c, sc, q, "保底水量结算")
	if !ok {
		return
	}
	if cid := strings.TrimSpace(c.Query("concessionId")); cid != "" {
		if v, err := strconv.ParseUint(cid, 10, 32); err == nil && v > 0 {
			q = q.Where("concession_id = ?", v)
		}
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	if st := strings.TrimSpace(c.Query("settleStatus")); st != "" {
		q = q.Where("settle_status = ?", st)
	}
	var all []T50PppTakeOrPay
	q.Order("period_month DESC, id DESC").Find(&all)
	pids := make([]uint, 0, len(all))
	cids := make([]uint, 0, len(all))
	for _, r := range all {
		pids = append(pids, r.PlantID)
		cids = append(cids, r.ConcessionID)
	}
	pMap := t50PppConPlantMap(h.DB, pids)
	conMap := map[uint]string{}
	if len(cids) > 0 {
		var cs []T50PppConcession
		h.DB.Select("id, project_name").Where("id IN ?", cids).Find(&cs)
		for _, cc := range cs {
			conMap[cc.ID] = cc.ProjectName
		}
	}
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
		all[i].ProjectName = conMap[all[i].ConcessionID]
		_, all[i].PerfTierLabel = t50PppConPerfRule(all[i].KpiScore)
	}
	resp.OK(c, gin.H{
		"list":  t50PppConPageSlice(all, page, size),
		"total": len(all),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t50PppConCalcTakeOrPayHandler(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		ConcessionID uint    `json:"concessionId"`
		PeriodMonth  string  `json:"periodMonth"`
		ActualVolWan float64 `json:"actualVolWan"`
		KpiScore     float64 `json:"kpiScore"`
		DryRun       bool    `json:"dryRun"`
		Note         string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.ConcessionID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择关联的特许经营项目")
		return
	}
	days, ok := t50PppConDaysInMonth(req.PeriodMonth)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "结算月份格式须为 YYYY-MM")
		return
	}
	if !t50PppConFinite(req.ActualVolWan) || req.ActualVolWan < 0 {
		resp.Fail(c, http.StatusBadRequest, "当月实际计量水量不能为负数")
		return
	}
	if !t50PppConFinite(req.KpiScore) || req.KpiScore < 0 || req.KpiScore > 100 {
		resp.Fail(c, http.StatusBadRequest, "绩效考核得分须在 0~100 分之间")
		return
	}

	var con T50PppConcession
	if h.DB.Limit(1).Find(&con, req.ConcessionID); con.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到关联的特许经营项目")
		return
	}
	if !bizHasPlant(sc, con.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站保底水量结算")
		return
	}

	row := T50PppTakeOrPay{
		PlantID:      con.PlantID,
		ConcessionID: con.ID,
		ProjectCode:  con.ProjectCode,
		PeriodMonth:  strings.TrimSpace(req.PeriodMonth),
		ActualVolWan: req.ActualVolWan,
		KpiScore:     t50PppConRound2(req.KpiScore),
		SettleStatus: "draft",
		Note:         t50PppConClip(req.Note, 512),
	}
	t50PppConCalcTakeOrPay(&row, &con, days)
	row.ProjectName = con.ProjectName
	row.PlantName = t50PppConPlantMap(h.DB, []uint{con.PlantID})[con.PlantID]

	if req.DryRun {
		resp.OK(c, gin.H{
			"dryRun": true,
			"settle": row,
		})
		return
	}

	var existing T50PppTakeOrPay
	h.DB.Where("concession_id = ? AND period_month = ?", con.ID, row.PeriodMonth).Limit(1).Find(&existing)
	if existing.ID > 0 {
		if existing.SettleStatus == "confirmed" || existing.SettleStatus == "paid" {
			resp.Fail(c, http.StatusBadRequest, "该月份保底水量结算单已确认或已付款，禁止重复重算")
			return
		}
		row.Base = existing.Base
		row.SettleCode = existing.SettleCode
		if err := h.DB.Save(&row).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新保底水量结算单失败")
			return
		}
	} else {
		row.SettleCode = t50PppConNextCode("TOP")
		if err := h.DB.Create(&row).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "保存保底水量结算单失败")
			return
		}
	}
	resp.OK(c, row)
}

func (h *H) t50PppConConfirmTakeOrPay(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		Action string `json:"action"` // confirm|pay
		Note   string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "confirm"
	}

	var row T50PppTakeOrPay
	var httpErr int
	var errMsg string
	actor := t50PppConActor(c)

	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		if t50PppConLockForUpdate(tx).Limit(1).Find(&row, id); row.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到该保底水量结算单"
			return fmt.Errorf("%s", errMsg)
		}
		if !bizHasPlant(sc, row.PlantID) {
			httpErr = http.StatusForbidden
			errMsg = "无权确认该厂站保底水量结算单"
			return fmt.Errorf("%s", errMsg)
		}

		switch action {
		case "confirm":
			if row.SettleStatus != "draft" {
				httpErr = http.StatusBadRequest
				errMsg = "仅草稿状态可执行政府对账确认"
				return fmt.Errorf("%s", errMsg)
			}
			row.SettleStatus = "confirmed"
			if tx.Migrator().HasTable(&T48ArAgingLedger{}) {
				ledgerCode := t50PppConClip("AR-PPP-"+row.SettleCode, 48)
				var ar T48ArAgingLedger
				tx.Where("ledger_code = ?", ledgerCode).Limit(1).Find(&ar)
				if ar.ID == 0 {
					custName := "政府财政付费方"
					var con T50PppConcession
					if tx.Limit(1).Find(&con, row.ConcessionID); con.ID > 0 {
						if strings.TrimSpace(con.GrantorGov) != "" {
							custName = strings.TrimSpace(con.GrantorGov)
						} else if strings.TrimSpace(con.ProjectName) != "" {
							custName = strings.TrimSpace(con.ProjectName)
						}
					}
					ar = T48ArAgingLedger{
						LedgerCode:      ledgerCode,
						PlantID:         row.PlantID,
						CustomerName:    t50PppConClip(custName, 128),
						CustomerType:    "gov_ppp",
						ContractNo:      t50PppConClip(row.ProjectCode, 64),
						Period:          t50PppConClip(row.PeriodMonth, 7),
						ReceivableWan:   t50PppConRound2(row.PayableFeeWan),
						CollectedWan:    0,
						OutstandingWan:  t50PppConRound2(row.PayableFeeWan),
						AgingBucket:     "0-30",
						OverdueDays:     0,
						DunningStatus:   "normal",
						OwnerName:       t50PppConClip(actor, 64),
						LastDunningNote: t50PppConClip(fmt.Sprintf("PPP保底水量结算确认自动入应收（结算单 %s，账期 %s）", row.SettleCode, row.PeriodMonth), 512),
					}
					t48BudSafCalcAr(&ar)
					if err := tx.Create(&ar).Error; err != nil {
						return err
					}
				}
				row.ArLedgerID = ar.ID
				row.ArLedgerCode = ar.LedgerCode
			}
		case "pay":
			if row.SettleStatus != "confirmed" {
				httpErr = http.StatusBadRequest
				errMsg = "仅已确认状态可标记为财政拨付结清"
				return fmt.Errorf("%s", errMsg)
			}
			row.SettleStatus = "paid"
		default:
			httpErr = http.StatusBadRequest
			errMsg = "不支持的结算单动作"
			return fmt.Errorf("%s", errMsg)
		}
		row.Note = t50PppConAppendNote(row.Note, req.Note, 512)
		return tx.Save(&row).Error
	})
	if txErr != nil {
		if httpErr > 0 {
			resp.Fail(c, httpErr, errMsg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "更新保底水量结算状态失败")
		return
	}
	_, row.PerfTierLabel = t50PppConPerfRule(row.KpiScore)
	row.PlantName = t50PppConPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 集团法务合同主档 API

func (h *H) t50PppConListContracts(c *gin.Context) {
	sc := mw.Get(c)
	page, size := bizPageArgs(c)
	q := t50PppConScopeQuery(h.DB.Model(&T50GroupContract{}), sc)
	q, ok := t50PppConCheckPlantQuery(c, sc, q, "合同台账")
	if !ok {
		return
	}
	if dir := strings.TrimSpace(c.Query("direction")); dir != "" {
		q = q.Where("direction = ?", dir)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("contractStatus")); st != "" {
		q = q.Where("contract_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("contract_no LIKE ? OR contract_name LIKE ? OR counterparty_name LIKE ?", like, like, like)
	}
	var all []T50GroupContract
	q.Order("change_ratio_pct DESC, id DESC").Find(&all)

	pids := make([]uint, 0, len(all))
	cids := make([]uint, 0, len(all))
	for _, r := range all {
		pids = append(pids, r.PlantID)
		cids = append(cids, r.ID)
	}
	pMap := t50PppConPlantMap(h.DB, pids)
	mCount := map[uint]int{}
	if len(cids) > 0 {
		var rows []struct {
			ContractID uint
			Cnt        int
		}
		h.DB.Model(&T50ContractMilestone{}).
			Select("contract_id, COUNT(*) AS cnt").
			Where("contract_id IN ?", cids).
			Group("contract_id").
			Scan(&rows)
		for _, rr := range rows {
			mCount[rr.ContractID] = rr.Cnt
		}
	}
	changeWarnOnly := strings.TrimSpace(c.Query("changeWarnOnly")) == "1"
	filtered := make([]T50GroupContract, 0, len(all))
	for i := range all {
		all[i].PlantName = pMap[all[i].PlantID]
		all[i].MilestoneCount = mCount[all[i].ID]
		t50PppConCalcContract(&all[i])
		if changeWarnOnly && !all[i].ChangeWarn {
			continue
		}
		filtered = append(filtered, all[i])
	}
	resp.OK(c, gin.H{
		"list":  t50PppConPageSlice(filtered, page, size),
		"total": len(filtered),
		"page":  page,
		"size":  size,
	})
}

func (h *H) t50PppConGetContractDetail(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var ct T50GroupContract
	if h.DB.Limit(1).Find(&ct, id); ct.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到该集团合同")
		return
	}
	if !bizHasPlant(sc, ct.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站合同详情")
		return
	}
	pMap := t50PppConPlantMap(h.DB, []uint{ct.PlantID})
	ct.PlantName = pMap[ct.PlantID]
	t50PppConCalcContract(&ct)

	var milestones []T50ContractMilestone
	h.DB.Where("contract_id = ?", ct.ID).Order("seq_no ASC, id ASC").Find(&milestones)
	var totalPlanWan, totalPaidWan, totalSubmittedWan float64
	for i := range milestones {
		milestones[i].PlantName = ct.PlantName
		milestones[i].ContractName = ct.ContractName
		milestones[i].Direction = ct.Direction
		milestones[i].CurrentAmtWan = ct.CurrentAmtWan
		milestones[i].PaidOrRecWan = ct.PaidOrRecWan
		totalPlanWan += milestones[i].PlanAmtWan
		if milestones[i].NodeStatus == "paid" {
			totalPaidWan += milestones[i].ActualAmtWan
		} else if milestones[i].NodeStatus == "submitted" {
			totalSubmittedWan += milestones[i].PlanAmtWan
		}
	}
	ct.MilestoneCount = len(milestones)

	resp.OK(c, gin.H{
		"contract":   ct,
		"milestones": milestones,
		"summary": gin.H{
			"totalPlanWan":      t50PppConRound2(totalPlanWan),
			"totalPaidWan":      t50PppConRound2(totalPaidWan),
			"totalSubmittedWan": t50PppConRound2(totalSubmittedWan),
			"remainingCapWan":   t50PppConRound2(math.Max(0, ct.CurrentAmtWan-ct.PaidOrRecWan)),
			"planOverrunWarn":   totalPlanWan > ct.CurrentAmtWan+0.01,
			"changeWarn":        ct.ChangeWarn,
		},
	})
}

func (h *H) t50PppConCreateContract(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		ContractNo       string  `json:"contractNo"`
		PlantID          uint    `json:"plantId"`
		ContractName     string  `json:"contractName"`
		Direction        string  `json:"direction"`
		Category         string  `json:"category"`
		CounterpartyName string  `json:"counterpartyName"`
		OriginalAmtWan   float64 `json:"originalAmtWan"`
		RetentionRatePct float64 `json:"retentionRatePct"`
		SignDate         string  `json:"signDate"`
		ExpireDate       string  `json:"expireDate"`
		LegalReviewer    string  `json:"legalReviewer"`
		ContractStatus   string  `json:"contractStatus"`
		RiskNote         string  `json:"riskNote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建集团合同")
		return
	}
	name := t50PppConClip(req.ContractName, 160)
	cp := t50PppConClip(req.CounterpartyName, 160)
	if name == "" || cp == "" {
		resp.Fail(c, http.StatusBadRequest, "合同名称与相对方名称不能为空")
		return
	}
	dir := strings.TrimSpace(req.Direction)
	if !t50PppConDirections[dir] {
		resp.Fail(c, http.StatusBadRequest, "合同方向须为 income 或 expense")
		return
	}
	cat := strings.TrimSpace(req.Category)
	if !t50PppConCategories[cat] {
		resp.Fail(c, http.StatusBadRequest, "合同类别不合法")
		return
	}
	if !t50PppConFinite(req.OriginalAmtWan) || req.OriginalAmtWan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "原始签约额必须大于 0")
		return
	}
	if req.RetentionRatePct < 0 || req.RetentionRatePct > 30 {
		resp.Fail(c, http.StatusBadRequest, "质保金比例须在 0~30% 之间")
		return
	}
	if !t50PppConValidDate(req.SignDate) || !t50PppConValidDate(req.ExpireDate) || req.ExpireDate < req.SignDate {
		resp.Fail(c, http.StatusBadRequest, "签订日与到期日格式须为 YYYY-MM-DD，且到期日不得早于签订日")
		return
	}
	status := strings.TrimSpace(req.ContractStatus)
	if status == "" {
		status = "executing"
	}
	if !t50PppConContractStatuses[status] {
		resp.Fail(c, http.StatusBadRequest, "合同状态不合法")
		return
	}
	code := t50PppConClip(req.ContractNo, 48)
	if code == "" {
		code = t50PppConNextCode("HT")
	}
	var dup int64
	h.DB.Model(&T50GroupContract{}).Where("contract_no = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "合同编号已存在，请更换编号")
		return
	}

	row := T50GroupContract{
		ContractNo:       code,
		PlantID:          req.PlantID,
		ContractName:     name,
		Direction:        dir,
		Category:         cat,
		CounterpartyName: cp,
		OriginalAmtWan:   t50PppConRound2(req.OriginalAmtWan),
		ChangeAmtWan:     0,
		CurrentAmtWan:    t50PppConRound2(req.OriginalAmtWan),
		ChangeRatioPct:   0,
		PaidOrRecWan:     0,
		ExecPct:          0,
		RetentionRatePct: t50PppConRound2(req.RetentionRatePct),
		SignDate:         strings.TrimSpace(req.SignDate),
		ExpireDate:       strings.TrimSpace(req.ExpireDate),
		LegalReviewer:    t50PppConClip(req.LegalReviewer, 64),
		ContractStatus:   status,
		RiskNote:         t50PppConClip(req.RiskNote, 1024),
	}
	t50PppConCalcContract(&row)
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建合同失败")
		return
	}
	row.PlantName = t50PppConPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t50PppConChangeContract(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		DeltaAmtWan     float64 `json:"deltaAmtWan"`
		ChangeRefNo     string  `json:"changeRefNo"`
		Reason          string  `json:"reason"`
		LegalOpinion    string  `json:"legalOpinion"`
		ChiefEngOpinion string  `json:"chiefEngOpinion"`
		LegalReviewer   string  `json:"legalReviewer"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if !t50PppConFinite(req.DeltaAmtWan) || math.Abs(req.DeltaAmtWan) < 0.01 {
		resp.Fail(c, http.StatusBadRequest, "变更签证金额绝对值须不小于 0.01 万元")
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		resp.Fail(c, http.StatusBadRequest, "必须填写合同变更签证事由")
		return
	}

	var updated T50GroupContract
	var httpErr int
	var errMsg string

	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		var ct T50GroupContract
		if t50PppConLockForUpdate(tx).Limit(1).Find(&ct, id); ct.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到该合同"
			return fmt.Errorf("%s", errMsg)
		}
		if !bizHasPlant(sc, ct.PlantID) {
			httpErr = http.StatusForbidden
			errMsg = "无权操作该厂站合同变更"
			return fmt.Errorf("%s", errMsg)
		}
		if ct.ContractStatus == "terminated" {
			httpErr = http.StatusBadRequest
			errMsg = "已终止合同禁止登记变更签证"
			return fmt.Errorf("%s", errMsg)
		}

		newChange := t50PppConRound2(ct.ChangeAmtWan + req.DeltaAmtWan)
		newCurrent := t50PppConRound2(ct.OriginalAmtWan + newChange)
		if newCurrent < ct.PaidOrRecWan-0.0001 {
			httpErr = http.StatusBadRequest
			errMsg = fmt.Sprintf("核减后现行合同总额(%.2f万)不得低于累计已付/已收(%.2f万)", newCurrent, ct.PaidOrRecWan)
			return fmt.Errorf("%s", errMsg)
		}
		newRatio := 0.0
		if ct.OriginalAmtWan > 0 {
			newRatio = t50PppConRound2(newChange / ct.OriginalAmtWan * 100.0)
		}

		legalOp := strings.TrimSpace(req.LegalOpinion)
		chiefOp := strings.TrimSpace(req.ChiefEngOpinion)
		if newRatio > 10.0 && (legalOp == "" || chiefOp == "") {
			httpErr = http.StatusBadRequest
			errMsg = fmt.Sprintf("变更占比将达到 %.2f%%（超过 10%% 红线），必须同时填写法务意见与总师意见（双审留痕）", newRatio)
			return fmt.Errorf("%s", errMsg)
		}

		ct.ChangeAmtWan = newChange
		if lr := t50PppConClip(req.LegalReviewer, 64); lr != "" {
			ct.LegalReviewer = lr
		}
		refTag := strings.TrimSpace(req.ChangeRefNo)
		if refTag == "" {
			refTag = "BGQZ"
		}
		entry := fmt.Sprintf("[%s 变更%+.2f万·累计%.2f%%] %s", refTag, req.DeltaAmtWan, newRatio, strings.TrimSpace(req.Reason))
		if legalOp != "" || chiefOp != "" {
			entry += fmt.Sprintf("（法务：%s / 总师：%s）", legalOp, chiefOp)
		}
		ct.RiskNote = t50PppConAppendNote(ct.RiskNote, entry, 1024)
		t50PppConCalcContract(&ct)
		if err := tx.Save(&ct).Error; err != nil {
			return err
		}
		updated = ct
		return nil
	})
	if txErr != nil {
		if httpErr > 0 {
			resp.Fail(c, httpErr, errMsg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "登记合同变更签证失败")
		return
	}
	updated.PlantName = t50PppConPlantMap(h.DB, []uint{updated.PlantID})[updated.PlantID]
	resp.OK(c, updated)
}

// ---------------------------------------------------------------- 5. 合同里程碑与防超付硬控制 API

func (h *H) t50PppConCreateMilestone(c *gin.Context) {
	contractID, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		SeqNo      int     `json:"seqNo"`
		NodeName   string  `json:"nodeName"`
		RatioPct   float64 `json:"ratioPct"`
		PlanAmtWan float64 `json:"planAmtWan"`
		DueDate    string  `json:"dueDate"`
		Note       string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	var ct T50GroupContract
	if h.DB.Limit(1).Find(&ct, contractID); ct.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "未找到关联的集团合同")
		return
	}
	if !bizHasPlant(sc, ct.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权向该厂站合同添加里程碑")
		return
	}
	nodeName := t50PppConClip(req.NodeName, 160)
	if nodeName == "" {
		resp.Fail(c, http.StatusBadRequest, "里程碑节点名称不能为空")
		return
	}
	if !t50PppConValidDate(req.DueDate) {
		resp.Fail(c, http.StatusBadRequest, "计划应付/应收日期格式须为 YYYY-MM-DD")
		return
	}

	planAmt := req.PlanAmtWan
	ratio := req.RatioPct
	if planAmt <= 0 && ratio > 0 {
		planAmt = t50PppConRound2(ct.CurrentAmtWan * ratio / 100.0)
	}
	if !t50PppConFinite(planAmt) || planAmt <= 0 {
		resp.Fail(c, http.StatusBadRequest, "计划付款/收款金额必须大于 0")
		return
	}
	if ratio <= 0 && ct.CurrentAmtWan > 0 {
		ratio = t50PppConRound2(planAmt / ct.CurrentAmtWan * 100.0)
	}
	if ratio < 0 || ratio > 100 {
		resp.Fail(c, http.StatusBadRequest, "节点比例须在 0~100% 之间")
		return
	}

	seqNo := req.SeqNo
	if seqNo <= 0 {
		var maxSeq int
		h.DB.Model(&T50ContractMilestone{}).Where("contract_id = ?", ct.ID).Select("COALESCE(MAX(seq_no), 0)").Scan(&maxSeq)
		seqNo = maxSeq + 1
	}

	m := T50ContractMilestone{
		MilestoneCode: t50PppConNextCode("MS"),
		PlantID:       ct.PlantID,
		ContractID:    ct.ID,
		ContractNo:    ct.ContractNo,
		SeqNo:         seqNo,
		NodeName:      nodeName,
		RatioPct:      t50PppConRound2(ratio),
		PlanAmtWan:    t50PppConRound2(planAmt),
		DueDate:       strings.TrimSpace(req.DueDate),
		NodeStatus:    "pending",
		Note:          t50PppConClip(req.Note, 512),
	}
	if err := h.DB.Create(&m).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建里程碑节点失败")
		return
	}
	m.PlantName = t50PppConPlantMap(h.DB, []uint{ct.PlantID})[ct.PlantID]
	m.ContractName = ct.ContractName
	m.Direction = ct.Direction
	m.CurrentAmtWan = ct.CurrentAmtWan
	m.PaidOrRecWan = ct.PaidOrRecWan
	resp.OK(c, m)
}

func (h *H) t50PppConPayMilestone(c *gin.Context) {
	id, ok := t50PppConID(c)
	if !ok {
		return
	}
	sc := mw.Get(c)
	var req struct {
		Action         string  `json:"action"` // submit|pay|reject
		ActualAmtWan   float64 `json:"actualAmtWan"`
		InvoiceNo      string  `json:"invoiceNo"`
		PaymentVoucher string  `json:"paymentVoucher"`
		ApplicantName  string  `json:"applicantName"`
		ApproverName   string  `json:"approverName"`
		PaidDate       string  `json:"paidDate"`
		Note           string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "pay"
	}
	if (action == "pay" || action == "reject") && !t50PppConHasApprovePerm(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：需要财务核准审批权限")
		return
	}

	var updatedMS T50ContractMilestone
	var updatedCT T50GroupContract
	var httpErr int
	var errMsg string

	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		var m T50ContractMilestone
		if t50PppConLockForUpdate(tx).Limit(1).Find(&m, id); m.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到该付款里程碑节点"
			return fmt.Errorf("%s", errMsg)
		}
		if !bizHasPlant(sc, m.PlantID) {
			httpErr = http.StatusForbidden
			errMsg = "无权操作该厂站合同里程碑"
			return fmt.Errorf("%s", errMsg)
		}
		var ct T50GroupContract
		if t50PppConLockForUpdate(tx).Limit(1).Find(&ct, m.ContractID); ct.ID == 0 {
			httpErr = http.StatusNotFound
			errMsg = "未找到关联的集团合同主档"
			return fmt.Errorf("%s", errMsg)
		}
		if m.NodeStatus == "paid" {
			httpErr = http.StatusBadRequest
			errMsg = "该里程碑节点已完成付款核销，禁止重复支付"
			return fmt.Errorf("%s", errMsg)
		}
		actor := t50PppConActor(c)

		switch action {
		case "submit":
			if m.NodeStatus != "pending" && m.NodeStatus != "rejected" {
				httpErr = http.StatusBadRequest
				errMsg = "仅待申请或已驳回节点可提交发票请款"
				return fmt.Errorf("%s", errMsg)
			}
			inv := t50PppConClip(req.InvoiceNo, 80)
			if inv == "" {
				httpErr = http.StatusBadRequest
				errMsg = "请款必须填写增值税发票号（invoiceNo）"
				return fmt.Errorf("%s", errMsg)
			}
			amt := req.ActualAmtWan
			if amt == 0 {
				amt = m.PlanAmtWan
			}
			if !t50PppConFinite(amt) || amt <= 0 {
				httpErr = http.StatusBadRequest
				errMsg = "请款金额必须大于 0"
				return fmt.Errorf("%s", errMsg)
			}
			// 提交阶段即提前拦截超付风险
			if (ct.PaidOrRecWan + amt) > ct.CurrentAmtWan+0.0001 {
				httpErr = http.StatusBadRequest
				errMsg = fmt.Sprintf(
					"触发防超付硬拦截：合同累计已付 %.2f 万 + 本笔请款 %.2f 万 = %.2f 万，超过现行合同总额 %.2f 万（超付 %.2f 万）",
					ct.PaidOrRecWan, amt, ct.PaidOrRecWan+amt, ct.CurrentAmtWan, (ct.PaidOrRecWan+amt)-ct.CurrentAmtWan,
				)
				return fmt.Errorf("%s", errMsg)
			}
			applicant := t50PppConClip(req.ApplicantName, 64)
			if applicant == "" {
				applicant = actor
			}
			m.NodeStatus = "submitted"
			m.ActualAmtWan = t50PppConRound2(amt)
			m.InvoiceNo = inv
			m.ApplicantName = applicant
			m.Note = t50PppConAppendNote(m.Note, req.Note, 512)
			if err := tx.Save(&m).Error; err != nil {
				return err
			}

		case "reject":
			if m.NodeStatus != "submitted" {
				httpErr = http.StatusBadRequest
				errMsg = "仅已提交请款节点可执行驳回"
				return fmt.Errorf("%s", errMsg)
			}
			approver := t50PppConClip(req.ApproverName, 64)
			if approver == "" {
				approver = actor
			}
			m.NodeStatus = "rejected"
			m.ApproverName = approver
			m.Note = t50PppConAppendNote(m.Note, "【驳回】"+strings.TrimSpace(req.Note), 512)
			if err := tx.Save(&m).Error; err != nil {
				return err
			}

		case "pay":
			inv := t50PppConClip(req.InvoiceNo, 80)
			if inv == "" {
				inv = strings.TrimSpace(m.InvoiceNo)
			}
			if inv == "" {
				httpErr = http.StatusBadRequest
				errMsg = "核准付款必须填写发票号（invoiceNo）"
				return fmt.Errorf("%s", errMsg)
			}
			amt := req.ActualAmtWan
			if amt == 0 {
				if m.ActualAmtWan > 0 {
					amt = m.ActualAmtWan
				} else {
					amt = m.PlanAmtWan
				}
			}
			if !t50PppConFinite(amt) || amt <= 0 {
				httpErr = http.StatusBadRequest
				errMsg = "实付/实收金额必须大于 0"
				return fmt.Errorf("%s", errMsg)
			}
			applicant := strings.TrimSpace(m.ApplicantName)
			if applicant == "" {
				applicant = t50PppConClip(req.ApplicantName, 64)
			}
			approver := t50PppConClip(req.ApproverName, 64)
			if approver == "" {
				approver = actor
			}
			if applicant != "" && strings.EqualFold(applicant, approver) {
				httpErr = http.StatusBadRequest
				errMsg = "审批人与请款申报人不得为同一人"
				return fmt.Errorf("%s", errMsg)
			}

			// 铁律防超付硬门禁：严禁任何形式超付（哪怕超 0.01 万元直接拦截 400）
			if (ct.PaidOrRecWan + amt) > ct.CurrentAmtWan+0.0001 {
				httpErr = http.StatusBadRequest
				errMsg = fmt.Sprintf(
					"触发防超付硬拦截：合同累计已付 %.2f 万 + 本笔实付 %.2f 万 = %.2f 万，超过现行合同总额 %.2f 万（超付 %.2f 万）",
					ct.PaidOrRecWan, amt, ct.PaidOrRecWan+amt, ct.CurrentAmtWan, (ct.PaidOrRecWan+amt)-ct.CurrentAmtWan,
				)
				return fmt.Errorf("%s", errMsg)
			}

			paidDate := strings.TrimSpace(req.PaidDate)
			if paidDate == "" {
				paidDate = bizToday()
			} else if !t50PppConValidDate(paidDate) {
				httpErr = http.StatusBadRequest
				errMsg = "付款日期格式须为 YYYY-MM-DD"
				return fmt.Errorf("%s", errMsg)
			}

			m.NodeStatus = "paid"
			m.ActualAmtWan = t50PppConRound2(amt)
			m.InvoiceNo = inv
			if v := t50PppConClip(req.PaymentVoucher, 80); v != "" {
				m.PaymentVoucher = v
			} else if m.PaymentVoucher == "" {
				m.PaymentVoucher = t50PppConNextCode("BKV")
			}
			if applicant != "" {
				m.ApplicantName = applicant
			}
			m.ApproverName = approver
			m.PaidDate = paidDate
			m.Note = t50PppConAppendNote(m.Note, req.Note, 512)
			if err := tx.Save(&m).Error; err != nil {
				return err
			}

			// 原子累加合同主表已付/已收与执行进度
			ct.PaidOrRecWan = t50PppConRound2(ct.PaidOrRecWan + m.ActualAmtWan)
			t50PppConCalcContract(&ct)
			if err := tx.Model(&T50GroupContract{}).Where("id = ?", ct.ID).Updates(map[string]any{
				"paid_or_rec_wan": ct.PaidOrRecWan,
				"exec_pct":        ct.ExecPct,
			}).Error; err != nil {
				return err
			}

			// 支出合同付款自动扣减全面预算并生成已核准预算流水
			if ct.Direction == "expense" && tx.Migrator().HasTable(&T48AnnualBudget{}) && tx.Migrator().HasTable(&T49BudgetTxn{}) {
				payYear := bizNow().Year()
				if len(paidDate) >= 4 {
					if y, err := strconv.Atoi(paidDate[:4]); err == nil && y > 2000 {
						payYear = y
					}
				}
				prefCat := ""
				switch ct.Category {
				case "chemical":
					prefCat = "药剂费"
				case "sludge":
					prefCat = "污泥处置"
				case "engineering", "om_outsource":
					prefCat = "维修大修"
				}
				var bud T48AnnualBudget
				if prefCat != "" {
					t50PppConLockForUpdate(tx).Where("plant_id = ? AND status = ? AND budget_year = ? AND category = ?", ct.PlantID, "active", payYear, prefCat).Order("id DESC").Limit(1).Find(&bud)
				}
				if bud.ID == 0 {
					t50PppConLockForUpdate(tx).Where("plant_id = ? AND status = ? AND budget_year = ?", ct.PlantID, "active", payYear).Order("id DESC").Limit(1).Find(&bud)
				}
				if bud.ID == 0 && prefCat != "" {
					t50PppConLockForUpdate(tx).Where("plant_id = ? AND status = ? AND category = ?", ct.PlantID, "active", prefCat).Order("budget_year DESC, id DESC").Limit(1).Find(&bud)
				}
				if bud.ID == 0 {
					t50PppConLockForUpdate(tx).Where("plant_id = ? AND status = ?", ct.PlantID, "active").Order("budget_year DESC, id DESC").Limit(1).Find(&bud)
				}
				if bud.ID > 0 {
					txnCode := t50PppConClip(fmt.Sprintf("BTX-CON-%s", m.MilestoneCode), 48)
					var dup int64
					if tx.Model(&T49BudgetTxn{}).Where("txn_code = ?", txnCode).Count(&dup); dup > 0 {
						txnCode = t50PppConClip(t50PppConNextCode("BTX-CON"), 48)
					}
					txn := T49BudgetTxn{
						TxnCode:       txnCode,
						PlantID:       ct.PlantID,
						BudgetID:      bud.ID,
						BudgetCode:    bud.BudgetCode,
						TxnType:       "expense",
						AmountWan:     m.ActualAmtWan,
						RefDocNo:      t50PppConClip(ct.ContractNo+"/"+m.MilestoneCode, 64),
						Summary:       t50PppConClip(fmt.Sprintf("支出合同 %s 里程碑 %s 付款自动扣减预算（%s）", ct.ContractNo, m.MilestoneCode, m.NodeName), 512),
						ApplicantName: t50PppConClip(m.ApplicantName, 64),
						ApproverName:  t50PppConClip(approver, 64),
						TxnStatus:     "approved",
						TxnDate:       paidDate,
						ReviewNote:    t50PppConClip(fmt.Sprintf("来自合同 %s + 里程碑 %s 核准付款自动入账", ct.ContractNo, m.MilestoneCode), 512),
					}
					if err := tx.Create(&txn).Error; err != nil {
						return err
					}
					bud.ExecutedWan = t50PppConRound2(bud.ExecutedWan + m.ActualAmtWan)
					t48BudSafCalcBudget(&bud)
					if err := tx.Model(&T48AnnualBudget{}).Where("id = ?", bud.ID).Updates(map[string]any{
						"executed_wan":  bud.ExecutedWan,
						"exec_rate_pct": bud.ExecRatePct,
						"alert_level":   bud.AlertLevel,
					}).Error; err != nil {
						return err
					}
					m.BudgetID = bud.ID
					m.BudgetCode = bud.BudgetCode
					m.BudgetTxnCode = txn.TxnCode
					if err := tx.Model(&T50ContractMilestone{}).Where("id = ?", m.ID).Updates(map[string]any{
						"budget_id":       m.BudgetID,
						"budget_code":     m.BudgetCode,
						"budget_txn_code": m.BudgetTxnCode,
					}).Error; err != nil {
						return err
					}
				}
			}

		default:
			httpErr = http.StatusBadRequest
			errMsg = "不支持的里程碑操作动作"
			return fmt.Errorf("%s", errMsg)
		}

		updatedMS = m
		updatedCT = ct
		return nil
	})
	if txErr != nil {
		if httpErr > 0 {
			resp.Fail(c, httpErr, errMsg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "里程碑付款处理失败")
		return
	}

	pMap := t50PppConPlantMap(h.DB, []uint{updatedCT.PlantID})
	updatedCT.PlantName = pMap[updatedCT.PlantID]
	t50PppConCalcContract(&updatedCT)
	updatedMS.PlantName = updatedCT.PlantName
	updatedMS.ContractName = updatedCT.ContractName
	updatedMS.Direction = updatedCT.Direction
	updatedMS.CurrentAmtWan = updatedCT.CurrentAmtWan
	updatedMS.PaidOrRecWan = updatedCT.PaidOrRecWan
	resp.OK(c, gin.H{
		"milestone": updatedMS,
		"contract":  updatedCT,
	})
}

// ---------------------------------------------------------------- 幂等丰满初始化（严格空库守卫）

// PolishT50PppContractDemoData 为 T50-04 初始化特许经营/调价/保底结算/合同/里程碑业务数据。
// 严格空库守卫：无 plants 表或 plants 表 0 行时直接 return nil，不建表、不写数。
func PolishT50PppContractDemoData(db *gorm.DB) error {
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
		&T50PppConcession{},
		&T50PppPriceAdjust{},
		&T50PppTakeOrPay{},
		&T50GroupContract{},
		&T50ContractMilestone{},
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
	curMonth := firstOfMonth.AddDate(0, -1, 0).Format("2006-01")
	prevMonth := firstOfMonth.AddDate(0, -2, 0).Format("2006-01")
	expSoon1 := now.AddDate(0, 0, 42).Format("2006-01-02")
	expSoon2 := now.AddDate(0, 0, 68).Format("2006-01-02")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 6 个特许经营项目主档
		conSeeds := []T50PppConcession{
			{
				ProjectCode: "PPP-SZ-2016-01", PlantID: pAt(0).ID,
				ProjectName: "城南再生水与污水提标 PPP 项目", ModeType: "PPP", GrantorGov: "苏州市水务局",
				TotalInvestWan: 48600.00, ConcessionYears: 28, StartDate: "2016-07-01", HandbackDate: "2044-06-30",
				DesignCapWanM3D: 20.0, GuaranteedRatioPct: 85.0, BaseUnitPrice: 1.6800, ExcessDiscountRatio: 0.45,
				LastAdjustDate: "2023-09-01", AdjustCycleYears: 3, TriggerThresholdPct: 5.0,
				HandbackReserveWan: 3260.00, TargetReserveWan: 5200.00, ProjStatus: "operating",
				Note: "执行一级 A 提标标准，每 3 年启动一次电药人工 CPI 四因子联动调价。",
			},
			{
				ProjectCode: "BOT-SZ-2019-02", PlantID: pAt(1).ID,
				ProjectName: "城北工业园污水厂二期 BOT 项目", ModeType: "BOT", GrantorGov: "吴中区住建与水务局",
				TotalInvestWan: 36200.00, ConcessionYears: 25, StartDate: "2019-04-01", HandbackDate: "2044-03-31",
				DesignCapWanM3D: 15.0, GuaranteedRatioPct: 82.0, BaseUnitPrice: 1.9200, ExcessDiscountRatio: 0.48,
				LastAdjustDate: "2022-06-01", AdjustCycleYears: 3, TriggerThresholdPct: 5.0,
				HandbackReserveWan: 2180.00, TargetReserveWan: 4100.00, ProjStatus: "price_adjusting",
				Note: "因化工园高浓度进水加药成本飙升，已启动调价听证程序。",
			},
			{
				ProjectCode: "TOT-SZ-2018-03", PlantID: pAt(0).ID,
				ProjectName: "太湖西岸供水深度处理 TOT 项目", ModeType: "TOT", GrantorGov: "太湖新城管委会",
				TotalInvestWan: 52400.00, ConcessionYears: 30, StartDate: "2018-01-01", HandbackDate: "2047-12-31",
				DesignCapWanM3D: 25.0, GuaranteedRatioPct: 80.0, BaseUnitPrice: 2.1500, ExcessDiscountRatio: 0.42,
				LastAdjustDate: "2025-01-15", AdjustCycleYears: 3, TriggerThresholdPct: 5.0,
				HandbackReserveWan: 2940.00, TargetReserveWan: 6200.00, ProjStatus: "operating",
				Note: "臭氧-活性炭深度处理工艺，含原水资源费传导条款。",
			},
			{
				ProjectCode: "PPP-SZ-2021-04", PlantID: pAt(2).ID,
				ProjectName: "东郊高品质再生水回用 PPP 项目", ModeType: "PPP", GrantorGov: "相城区生态环境与水务局",
				TotalInvestWan: 24800.00, ConcessionYears: 25, StartDate: "2021-05-01", HandbackDate: "2046-04-30",
				DesignCapWanM3D: 10.0, GuaranteedRatioPct: 80.0, BaseUnitPrice: 1.3800, ExcessDiscountRatio: 0.50,
				LastAdjustDate: "2024-05-01", AdjustCycleYears: 2, TriggerThresholdPct: 4.5,
				HandbackReserveWan: 1120.00, TargetReserveWan: 2800.00, ProjStatus: "operating",
				Note: "定向服务电子信息产业园冷却循环水补水，按季考核产水水质。",
			},
			{
				ProjectCode: "ROT-SZ-2002-05", PlantID: pAt(1).ID,
				ProjectName: "老城河东污水厂提质增效 ROT 项目", ModeType: "ROT", GrantorGov: "姑苏区城市管理局",
				TotalInvestWan: 18500.00, ConcessionYears: 25, StartDate: "2002-11-01", HandbackDate: "2027-10-31",
				DesignCapWanM3D: 12.0, GuaranteedRatioPct: 90.0, BaseUnitPrice: 1.5600, ExcessDiscountRatio: 0.45,
				LastAdjustDate: "2024-03-01", AdjustCycleYears: 2, TriggerThresholdPct: 5.0,
				HandbackReserveWan: 2680.00, TargetReserveWan: 3000.00, ProjStatus: "handback_prep",
				Note: "距离期满无偿移交不足 1 年，已专项编制大修恢复与备品备件移交清单。",
			},
			{
				ProjectCode: "BOT-SZ-2020-06", PlantID: pAt(3).ID,
				ProjectName: "高新区污泥干化协同处置 BOT 项目", ModeType: "BOT", GrantorGov: "高新区水务管理中心",
				TotalInvestWan: 21400.00, ConcessionYears: 25, StartDate: "2020-08-01", HandbackDate: "2045-07-31",
				DesignCapWanM3D: 8.5, GuaranteedRatioPct: 86.0, BaseUnitPrice: 2.4200, ExcessDiscountRatio: 0.46,
				LastAdjustDate: "2023-08-01", AdjustCycleYears: 3, TriggerThresholdPct: 5.0,
				HandbackReserveWan: 1450.00, TargetReserveWan: 3200.00, ProjStatus: "price_adjusting",
				Note: "含水率 80% 压滤至 30% 焚烧协同处置，与工业蒸汽价格联动。",
			},
		}

		conByCode := map[string]T50PppConcession{}
		for _, seed := range conSeeds {
			seed.RemainingYears = t50PppConCalcRemainingYears(seed.HandbackDate, seed.ProjStatus)
			var cur T50PppConcession
			if err := tx.Where("project_code = ?", seed.ProjectCode).FirstOrCreate(&cur, seed).Error; err != nil {
				return err
			}
			conByCode[cur.ProjectCode] = cur
		}

		// 2. 6 笔水价法定联动调价单
		adjSeeds := []struct {
			code          string
			projCode      string
			wP, wC, wL, wI, wF float64
			dP, dC, dL, dI     float64
			approvedPrice float64
			hearingRef    string
			applicant     string
			approver      string
			stage         string
			effDate       string
			note          string
		}{
			{"PA-2026-001", "TOT-SZ-2018-03", 0.28, 0.16, 0.22, 0.19, 0.15, 8.8, 11.2, 9.5, 3.8, 2.1500, "苏发改价〔2025〕18号", "陈志远", "黄芳", "approved", "2025-01-15", "经价格听证会全票通过，已同步回写主表基本水价。"},
			{"PA-2026-002", "BOT-SZ-2019-02", 0.30, 0.18, 0.20, 0.17, 0.15, 9.4, 14.5, 8.6, 4.2, 0, "吴发改听〔2026〕07号", "林晓峰", "", "hearing", "", "综合指数超 7.8%，正在开展成本监审与公众听证。"},
			{"PA-2026-003", "BOT-SZ-2020-06", 0.28, 0.16, 0.22, 0.19, 0.15, 11.0, 9.8, 7.5, 4.0, 0, "", "周明辉", "", "submitted", "", "电价与药剂双涨触发 7.06% 联动红线，正式报请发改与水务联审。"},
			{"PA-2026-004", "PPP-SZ-2021-04", 0.28, 0.16, 0.22, 0.19, 0.15, 3.2, 4.0, 3.5, 2.1, 0, "", "赵雪梅", "", "draft", "", "预演测算未达 4.5% 触发阈值，留存草稿继续跟踪二季度药价。"},
			{"PA-2025-005", "PPP-SZ-2016-01", 0.28, 0.16, 0.22, 0.19, 0.15, 7.6, 10.4, 8.2, 3.6, 1.6800, "苏水价批〔2023〕42号", "王海涛", "许建平", "approved", "2023-09-01", "上一调价周期法定批复归档单。"},
			{"PA-2026-006", "ROT-SZ-2002-05", 0.25, 0.15, 0.25, 0.20, 0.15, 5.2, 6.0, 4.8, 2.5, 0, "", "沈建国", "顾文静", "rejected", "", "距离期满移交不足一年，实施机构暂缓调价改为移交补偿核算。"},
		}
		for _, a := range adjSeeds {
			con := conByCode[a.projCode]
			comp := t50PppConRound4(a.wP*a.dP + a.wC*a.dC + a.wL*a.dL + a.wI*a.dI)
			oldP := con.BaseUnitPrice
			if a.stage == "approved" {
				oldP = t50PppConRound4(a.approvedPrice / (1 + comp/100.0))
			}
			propP := t50PppConRound4(oldP * (1 + comp/100.0))
			row := T50PppPriceAdjust{
				AdjustCode: a.code, PlantID: con.PlantID, ConcessionID: con.ID,
				ProjectCode: con.ProjectCode, ProjectName: con.ProjectName,
				OldPriceYuan: oldP,
				WeightPower: a.wP, WeightChem: a.wC, WeightLabor: a.wL, WeightCpi: a.wI, WeightFixed: a.wF,
				DeltaPowerPct: a.dP, DeltaChemPct: a.dC, DeltaLaborPct: a.dL, DeltaCpiPct: a.dI,
				CompositeIndexPct: comp, ProposedPriceYuan: propP,
				TriggerMet: comp >= con.TriggerThresholdPct-1e-9,
				ApprovedPriceYuan: a.approvedPrice, HearingRefNo: a.hearingRef,
				ApplicantName: a.applicant, ApproverName: a.approver,
				AdjustStage: a.stage, EffectiveDate: a.effDate, Note: a.note,
			}
			var cur T50PppPriceAdjust
			if err := tx.Where("adjust_code = ?", a.code).FirstOrCreate(&cur, row).Error; err != nil {
				return err
			}
		}

		// 3. 12 笔月度保底水量 Take-or-Pay 结算（覆盖补差、超额折价与绩效四档）
		topSeeds := []struct {
			code     string
			projCode string
			month    string
			actual   float64
			kpi      float64
			status   string
			note     string
		}{
			{"TOP-26A-01", "PPP-SZ-2016-01", prevMonth, 482.5, 93.5, "paid", "水量略低于保底线，按保底水量全额结算。"},
			{"TOP-26B-01", "PPP-SZ-2016-01", curMonth, 568.0, 91.2, "confirmed", "汛期来水超保底，超额部分按 0.45 变动成本计收。"},
			{"TOP-26A-02", "BOT-SZ-2019-02", prevMonth, 336.0, 84.6, "paid", "绩效得分 84.6 分，按财办金〔2020〕13 号付 95%。"},
			{"TOP-26B-02", "BOT-SZ-2019-02", curMonth, 392.4, 88.0, "draft", "化工园纳管增量明显，待政府核对化验台账。"},
			{"TOP-26A-03", "TOT-SZ-2018-03", prevMonth, 635.0, 95.8, "paid", "供水水质综合合格率 100%，全额结算。"},
			{"TOP-26B-03", "TOT-SZ-2018-03", curMonth, 580.2, 92.4, "confirmed", "淡季水量小幅回落触发保底补差机制。"},
			{"TOP-26A-04", "PPP-SZ-2021-04", prevMonth, 214.0, 76.5, "paid", "中水电导率短时偏高扣分，绩效折算系数 0.85。"},
			{"TOP-26B-04", "PPP-SZ-2021-04", curMonth, 266.8, 86.2, "confirmed", "RO 膜化学清洗后水质恢复优良。"},
			{"TOP-26A-05", "ROT-SZ-2002-05", prevMonth, 298.4, 68.0, "paid", "曝气头老化导致氨氮超标扣分，绩效折算 0.70。"},
			{"TOP-26B-05", "ROT-SZ-2002-05", curMonth, 344.2, 82.5, "draft", "完成大修替换后出水指标回升至 82.5 分。"},
			{"TOP-26A-06", "BOT-SZ-2020-06", prevMonth, 198.0, 90.5, "paid", "污泥干化热值达标，全额拨付服务费。"},
			{"TOP-26B-06", "BOT-SZ-2020-06", curMonth, 241.5, 94.0, "confirmed", "协同焚烧稳定运行，含超额阶梯结算部分。"},
		}
		for _, s := range topSeeds {
			con := conByCode[s.projCode]
			days, _ := t50PppConDaysInMonth(s.month)
			row := T50PppTakeOrPay{
				SettleCode: s.code, PlantID: con.PlantID, ConcessionID: con.ID,
				ProjectCode: con.ProjectCode, PeriodMonth: s.month,
				ActualVolWan: s.actual, KpiScore: s.kpi, SettleStatus: s.status, Note: s.note,
			}
			t50PppConCalcTakeOrPay(&row, &con, days)
			var cur T50PppTakeOrPay
			if err := tx.Where("settle_code = ?", s.code).FirstOrCreate(&cur, row).Error; err != nil {
				return err
			}
		}

		// 4. 10 份全集团法务合同（含 2 份变更超 10% 预警、2 份 90 天内到期）
		ctSeeds := []T50GroupContract{
			{
				ContractNo: "HT-SZ-2026-001", PlantID: pAt(0).ID,
				ContractName: "城南再生水与污水提标特许经营补充协议", Direction: "income", Category: "concession",
				CounterpartyName: "苏州市水务局", OriginalAmtWan: 8400.00, ChangeAmtWan: 0, PaidOrRecWan: 5040.00,
				RetentionRatePct: 0, SignDate: "2024-01-01", ExpireDate: "2028-12-31",
				LegalReviewer: "顾文静", ContractStatus: "executing", RiskNote: "履约稳定，财政月度按效付费直拨。",
			},
			{
				ContractNo: "HT-SZ-2026-002", PlantID: pAt(1).ID,
				ContractName: "城北工业园二期深床滤池提标改造 EPC 合同", Direction: "expense", Category: "engineering",
				CounterpartyName: "华东市政建设工程有限公司", OriginalAmtWan: 2600.00, ChangeAmtWan: 320.00, PaidOrRecWan: 1752.00,
				RetentionRatePct: 5.0, SignDate: "2025-03-15", ExpireDate: "2027-06-30",
				LegalReviewer: "顾文静", ContractStatus: "executing", RiskNote: "地下管廊迁改签证累计变更 12.31%，已触发法务与总师双审意见留痕。",
			},
			{
				ContractNo: "HT-SZ-2026-003", PlantID: pAt(0).ID,
				ContractName: "太湖西岸 PAC 与液体乙酸钠年度框架采购", Direction: "expense", Category: "chemical",
				CounterpartyName: "江苏清源精细化工有限公司", OriginalAmtWan: 680.00, ChangeAmtWan: 0, PaidOrRecWan: 408.00,
				RetentionRatePct: 3.0, SignDate: "2026-01-05", ExpireDate: expSoon1,
				LegalReviewer: "许建平", ContractStatus: "executing", RiskNote: "合同剩余有效期不足 60 天，需提前启动下一年度招标。",
			},
			{
				ContractNo: "HT-SZ-2026-004", PlantID: pAt(3).ID,
				ContractName: "高新区污泥干化焚烧协同处置服务合同", Direction: "expense", Category: "sludge",
				CounterpartyName: "苏州环能绿色环保科技有限公司", OriginalAmtWan: 920.00, ChangeAmtWan: 118.00, PaidOrRecWan: 622.80,
				RetentionRatePct: 5.0, SignDate: "2025-02-01", ExpireDate: "2027-01-31",
				LegalReviewer: "顾文静", ContractStatus: "executing", RiskNote: "汛期泥量超预期导致变更占比 12.83%，已通过法务及总师双审备案。",
			},
			{
				ContractNo: "HT-SZ-2026-005", PlantID: pAt(2).ID,
				ContractName: "东郊再生水直供电子产业园购水合同", Direction: "income", Category: "reclaimed",
				CounterpartyName: "苏州联芯半导体科技股份有限公司", OriginalAmtWan: 1450.00, ChangeAmtWan: 45.00, PaidOrRecWan: 897.00,
				RetentionRatePct: 0, SignDate: "2025-06-01", ExpireDate: "2028-05-31",
				LegalReviewer: "许建平", ContractStatus: "executing", RiskNote: "保底月用 18 万 m³，电导率与浊度按在线仪表结算。",
			},
			{
				ContractNo: "HT-SZ-2026-006", PlantID: pAt(1).ID,
				ContractName: "河东污水厂鼓风机及自控仪表委托运维合同", Direction: "expense", Category: "om_outsource",
				CounterpartyName: "中衡智控运维服务有限公司", OriginalAmtWan: 480.00, ChangeAmtWan: 0, PaidOrRecWan: 288.00,
				RetentionRatePct: 5.0, SignDate: "2025-04-01", ExpireDate: expSoon2,
				LegalReviewer: "张伟杰", ContractStatus: "executing", RiskNote: "与年度 SLA 故障响应时效挂钩考核，临近续签窗口。",
			},
			{
				ContractNo: "HT-SZ-2026-007", PlantID: pAt(0).ID,
				ContractName: "城南供水片区老旧管网更新改造施工合同", Direction: "expense", Category: "engineering",
				CounterpartyName: "长三角水利水电工程局有限公司", OriginalAmtWan: 1800.00, ChangeAmtWan: 90.00, PaidOrRecWan: 945.00,
				RetentionRatePct: 5.0, SignDate: "2025-09-01", ExpireDate: "2027-09-30",
				LegalReviewer: "顾文静", ContractStatus: "executing", RiskNote: "变更占比 5.00%，处于 10% 受控阈值以内。",
			},
			{
				ContractNo: "HT-SZ-2026-008", PlantID: pAt(2).ID,
				ContractName: "相城工业集中区再生水热电补给协议", Direction: "income", Category: "reclaimed",
				CounterpartyName: "苏州热电联产有限公司", OriginalAmtWan: 1120.00, ChangeAmtWan: 0, PaidOrRecWan: 784.00,
				RetentionRatePct: 0, SignDate: "2024-08-01", ExpireDate: "2027-07-31",
				LegalReviewer: "许建平", ContractStatus: "executing", RiskNote: "按月对账开票，回款记录良好。",
			},
			{
				ContractNo: "HT-SZ-2026-009", PlantID: pAt(1).ID,
				ContractName: "吴中片区排水分区泵站智能运维外包合同", Direction: "expense", Category: "om_outsource",
				CounterpartyName: "苏州泽润水环境运维有限公司", OriginalAmtWan: 360.00, ChangeAmtWan: 18.00, PaidOrRecWan: 189.00,
				RetentionRatePct: 3.0, SignDate: "2025-07-01", ExpireDate: "2027-06-30",
				LegalReviewer: "张伟杰", ContractStatus: "executing", RiskNote: "汛期增配应急移动泵车产生 5% 合理签证。",
			},
			{
				ContractNo: "HT-SZ-2026-010", PlantID: pAt(3).ID,
				ContractName: "高新区污水处理厂臭气生物除臭药剂采购", Direction: "expense", Category: "chemical",
				CounterpartyName: "浙江碧波环保材料股份有限公司", OriginalAmtWan: 240.00, ChangeAmtWan: 0, PaidOrRecWan: 240.00,
				RetentionRatePct: 5.0, SignDate: "2025-01-10", ExpireDate: "2026-12-31",
				LegalReviewer: "许建平", ContractStatus: "completed", RiskNote: "全部里程碑节点已付款闭环，无未结款项。",
			},
		}

		ctByNo := map[string]T50GroupContract{}
		for _, seed := range ctSeeds {
			t50PppConCalcContract(&seed)
			var cur T50GroupContract
			if err := tx.Where("contract_no = ?", seed.ContractNo).FirstOrCreate(&cur, seed).Error; err != nil {
				return err
			}
			ctByNo[cur.ContractNo] = cur
		}

		// 5. 24 个合同付款/收款里程碑节点
		msSeeds := []struct {
			code       string
			ctNo       string
			seq        int
			name       string
			ratio      float64
			due        string
			actual     float64
			inv        string
			voucher    string
			applicant  string
			approver   string
			status     string
			paidDate   string
			note       string
		}{
			{"MS-2601-01", "HT-SZ-2026-001", 1, "1.第一季度特许经营服务费回款 20%", 20, "2026-04-15", 1680.00, "FP-202604-001", "BK-202604-110", "陈志远", "黄芳", "paid", "2026-04-12", "财政直拨到账"},
			{"MS-2601-02", "HT-SZ-2026-001", 2, "2.第二季度特许经营服务费回款 40%", 40, "2026-07-15", 3360.00, "FP-202607-008", "BK-202607-205", "陈志远", "黄芳", "paid", "2026-07-14", "按效核定足额回款"},
			{"MS-2601-03", "HT-SZ-2026-001", 3, "3.第三季度特许经营服务费回款 40%", 40, "2026-12-30", 0, "", "", "", "", "pending", "", "待三季度绩效考核发文后开票"},

			{"MS-2602-01", "HT-SZ-2026-002", 1, "1.合同签订预付款 20%", 20, "2025-04-10", 584.00, "FP-202504-102", "BK-202504-019", "林晓峰", "黄芳", "paid", "2025-04-08", "首笔预付款已核销"},
			{"MS-2602-02", "HT-SZ-2026-002", 2, "2.滤池设备到货进度款 40%", 40, "2025-11-20", 1168.00, "FP-202511-215", "BK-202511-088", "林晓峰", "黄芳", "paid", "2025-11-18", "监理签认设备进场清单"},
			{"MS-2602-03", "HT-SZ-2026-002", 3, "3.竣工验收结算款 35%", 35, "2026-12-28", 1022.00, "FP-202612-301", "", "林晓峰", "", "submitted", "", "已提交专票，待财务核准付款"},
			{"MS-2602-04", "HT-SZ-2026-002", 4, "4.质保期满尾款 5%", 5, "2027-06-30", 0, "", "", "", "", "pending", "", "质保金留存 146 万元"},

			{"MS-2603-01", "HT-SZ-2026-003", 1, "1.上半年药剂供货结算款 60%", 60, "2026-06-30", 408.00, "FP-202606-082", "BK-202606-114", "赵雪梅", "许建平", "paid", "2026-06-28", "磅单核对一致"},
			{"MS-2603-02", "HT-SZ-2026-003", 2, "2.下半年药剂供货结算款 40%", 40, "2026-12-31", 272.00, "FP-202612-119", "", "赵雪梅", "", "submitted", "", "化验单与到货单齐备待付"},

			{"MS-2604-01", "HT-SZ-2026-004", 1, "1.年度预付款与首季泥量款 60%", 60, "2026-05-15", 622.80, "FP-202605-054", "BK-202605-071", "周明辉", "黄芳", "paid", "2026-05-12", "含变更签证对应泥量款"},
			{"MS-2604-02", "HT-SZ-2026-004", 2, "2.下半年协同焚烧结算款 40%", 40, "2027-01-15", 0, "", "", "", "", "pending", "", "待环保联单月度核销"},

			{"MS-2605-01", "HT-SZ-2026-005", 1, "1.上半年直供再生水费 60%", 60, "2026-06-25", 897.00, "FP-202606-310", "BK-202606-209", "陈志远", "许建平", "paid", "2026-06-24", "在线流量表确认"},
			{"MS-2605-02", "HT-SZ-2026-005", 2, "2.下半年直供再生水费 40%", 40, "2026-12-30", 0, "", "", "", "", "pending", "", "月底抄表对账"},

			{"MS-2606-01", "HT-SZ-2026-006", 1, "1.上半年运维服务费 60%", 60, "2026-06-20", 288.00, "FP-202606-145", "BK-202606-132", "王海涛", "顾文静", "paid", "2026-06-19", "SLA 达标全额支付"},
			{"MS-2606-02", "HT-SZ-2026-006", 2, "2.下半年运维与备件尾款 40%", 40, "2027-01-31", 192.00, "FP-202612-204", "", "王海涛", "", "submitted", "", "等待考评结果签批"},

			{"MS-2607-01", "HT-SZ-2026-007", 1, "1.管网施工进场预付款 50%", 50, "2025-10-15", 945.00, "FP-202510-031", "BK-202510-044", "沈建国", "黄芳", "paid", "2025-10-13", "履约保函已收存"},
			{"MS-2607-02", "HT-SZ-2026-007", 2, "2.沟槽回填与打压验收款 45%", 45, "2027-03-31", 0, "", "", "", "", "pending", "", "闭水试验完成后申请"},
			{"MS-2607-03", "HT-SZ-2026-007", 3, "3.质保期满尾款 5%", 5, "2027-09-30", 0, "", "", "", "", "pending", "", "质保金留存 94.5 万元"},

			{"MS-2608-01", "HT-SZ-2026-008", 1, "1.阶段再生水结算回款 70%", 70, "2026-08-30", 784.00, "FP-202608-092", "BK-202608-181", "张伟杰", "许建平", "paid", "2026-08-27", "按月正常结算"},
			{"MS-2608-02", "HT-SZ-2026-008", 2, "2.余量再生水结算回款 30%", 30, "2027-01-31", 0, "", "", "", "", "pending", "", "计划一季度结算"},

			{"MS-2609-01", "HT-SZ-2026-009", 1, "1.上半年泵站运维结算 50%", 50, "2026-06-30", 189.00, "FP-202606-220", "BK-202606-255", "王海涛", "顾文静", "paid", "2026-06-28", "汛期值守无中断"},
			{"MS-2609-02", "HT-SZ-2026-009", 2, "2.下半年泵站运维结算 50%", 50, "2027-01-20", 189.00, "FP-202612-288", "", "王海涛", "", "rejected", "", "缺防汛值守签到表，退回补正"},

			{"MS-2610-01", "HT-SZ-2026-010", 1, "1.除臭药剂首批次款 50%", 50, "2025-06-15", 120.00, "FP-202506-066", "BK-202506-091", "赵雪梅", "许建平", "paid", "2025-06-14", "检验合格入库"},
			{"MS-2610-02", "HT-SZ-2026-010", 2, "2.除臭药剂尾款结算 50%", 50, "2026-11-30", 120.00, "FP-202611-118", "BK-202611-177", "赵雪梅", "许建平", "paid", "2026-11-26", "全部结清归档"},
		}
		for _, ms := range msSeeds {
			ct := ctByNo[ms.ctNo]
			planAmt := t50PppConRound2(ct.CurrentAmtWan * ms.ratio / 100.0)
			row := T50ContractMilestone{
				MilestoneCode: ms.code, PlantID: ct.PlantID, ContractID: ct.ID,
				ContractNo: ct.ContractNo, SeqNo: ms.seq, NodeName: ms.name,
				RatioPct: ms.ratio, PlanAmtWan: planAmt, DueDate: ms.due,
				ActualAmtWan: ms.actual, InvoiceNo: ms.inv, PaymentVoucher: ms.voucher,
				ApplicantName: ms.applicant, ApproverName: ms.approver,
				NodeStatus: ms.status, PaidDate: ms.paidDate, Note: ms.note,
			}
			var cur T50ContractMilestone
			if err := tx.Where("milestone_code = ?", ms.code).FirstOrCreate(&cur, row).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
