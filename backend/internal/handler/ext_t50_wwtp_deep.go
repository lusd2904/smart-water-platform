package handler

// ============================================================================
// T50-02：工业废水纳管特征因子监控与超标阶梯惩罚计费引擎、
//         MBR/超滤膜系统 TMP 衰减与化学清洗 CIP/换膜寿命预测台账、
//         污泥干基绝干质量守恒与干化焚烧/建材资源化全链结算系统
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-wwtp-deep；
//   - 挂载 h.bizAudit()、h.bizLoad() 与 bizMenuGuardAny("wwtp", "material")；
//   - 全非导出常量/类型/函数/变量均以 t50WwtpDeep 为前缀避免冲突；
//   - 导出 PolishT50WwtpDeepDemoData(db *gorm.DB) error（严格空库守卫）。
// ============================================================================

import (
	"encoding/json"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50WwtpDeep(a) })
}

// ---------------------------------------------------------------- GORM 模型（兼容 MySQL 8.0 & SQLite）

// T50IndDischargeContract 上游工业企业废水纳管特征因子与错峰协议档案表
type T50IndDischargeContract struct {
	model.Base
	ContractCode      string  `gorm:"column:contract_code;size:48;uniqueIndex" json:"contractCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	EnterpriseName    string  `gorm:"column:enterprise_name;size:160" json:"enterpriseName"`
	IndustryType      string  `gorm:"column:industry_type;size:48;index" json:"industryType"`
	AgreedDailyM3     float64 `gorm:"column:agreed_daily_m3" json:"agreedDailyM3"`
	StdCodLimit       float64 `gorm:"column:std_cod_limit" json:"stdCodLimit"`
	StdNh3Limit       float64 `gorm:"column:std_nh3_limit" json:"stdNh3Limit"`
	FeaturePollutants string  `gorm:"column:feature_pollutants;size:255" json:"featurePollutants"`
	BaseFeeYuanM3     float64 `gorm:"column:base_fee_yuan_m3" json:"baseFeeYuanM3"`
	ValveRemoteReady  bool    `gorm:"column:valve_remote_ready" json:"valveRemoteReady"`
	StaggerSchedule   string  `gorm:"column:stagger_schedule;size:160" json:"staggerSchedule"`
	ContractStatus    string  `gorm:"column:contract_status;size:24;index" json:"contractStatus"` // active|warn_restricted|valve_closed
	ContactName       string  `gorm:"column:contact_name;size:64" json:"contactName"`
	Note              string  `gorm:"column:contract_note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
	BillCount         int     `gorm:"-" json:"billCount"`
	TotalPenaltyYuan  float64 `gorm:"-" json:"totalPenaltyYuan"`
}

func (T50IndDischargeContract) TableName() string { return "t50_ind_discharge_contracts" }

// T50IndSurchargeBill 工业废水月度/批次实测浓度超标阶梯加价惩罚计费与应急截流单
type T50IndSurchargeBill struct {
	model.Base
	BillCode          string  `gorm:"column:bill_code;size:48;uniqueIndex" json:"billCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	ContractID        uint    `gorm:"column:contract_id;index" json:"contractId"`
	EnterpriseName    string  `gorm:"column:enterprise_name;size:160" json:"enterpriseName"`
	PeriodMonth       string  `gorm:"column:period_month;size:7;index" json:"periodMonth"`
	ActualVolM3       float64 `gorm:"column:actual_vol_m3" json:"actualVolM3"`
	MeasuredCodMgL    float64 `gorm:"column:measured_cod_mg_l" json:"measuredCodMgL"`
	MeasuredNh3MgL    float64 `gorm:"column:measured_nh3_mg_l" json:"measuredNh3MgL"`
	FeatureFactorHit  bool    `gorm:"column:feature_factor_hit;index" json:"featureFactorHit"`
	FeatureFactorDesc string  `gorm:"column:feature_factor_desc;size:255" json:"featureFactorDesc"`
	BasePriceYuan     float64 `gorm:"column:base_price_yuan" json:"basePriceYuan"`
	SurchargeFactor   float64 `gorm:"column:surcharge_factor" json:"surchargeFactor"`
	TriggerCutoff     bool    `gorm:"column:trigger_cutoff;index" json:"triggerCutoff"`
	BaseFeeYuan       float64 `gorm:"column:base_fee_yuan" json:"baseFeeYuan"`
	PenaltyFeeYuan    float64 `gorm:"column:penalty_fee_yuan" json:"penaltyFeeYuan"`
	TotalFeeYuan      float64 `gorm:"column:total_fee_yuan" json:"totalFeeYuan"`
	CutoffExecuted    bool    `gorm:"column:cutoff_executed" json:"cutoffExecuted"`
	WorkOrderID       uint    `gorm:"column:work_order_id" json:"workOrderId"`
	WorkOrderCode     string  `gorm:"column:work_order_code;size:40" json:"workOrderCode"`
	BillStatus        string  `gorm:"column:bill_status;size:24;index" json:"billStatus"` // draft|confirmed|cutoff_enforced|settled
	CreatorName       string  `gorm:"column:creator_name;size:64" json:"creatorName"`
	ReviewerName      string  `gorm:"column:reviewer_name;size:64" json:"reviewerName"`
	Note              string  `gorm:"column:bill_note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	ContractCode      string  `gorm:"-" json:"contractCode,omitempty"`
	IndustryType      string  `gorm:"-" json:"industryType,omitempty"`
	StdCodLimit       float64 `gorm:"-" json:"stdCodLimit,omitempty"`
	StdNh3Limit       float64 `gorm:"-" json:"stdNh3Limit,omitempty"`
	CodRatio          float64 `gorm:"-" json:"codRatio"`
	Nh3Ratio          float64 `gorm:"-" json:"nh3Ratio"`
	MaxRatio          float64 `gorm:"-" json:"maxRatio"`
	TierLabel         string  `gorm:"-" json:"tierLabel,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
	ValveRemoteReady  bool    `gorm:"-" json:"valveRemoteReady"`
	StaggerSchedule   string  `gorm:"-" json:"staggerSchedule,omitempty"`
	FeaturePollutants string  `gorm:"-" json:"featurePollutants,omitempty"`
	ContactName       string  `gorm:"-" json:"contactName,omitempty"`
}

func (T50IndSurchargeBill) TableName() string { return "t50_ind_surcharge_bills" }

// T50MembraneTrain MBR / 超滤 UF / 反渗透 RO 膜组全生命周期运行状态与寿命预测台账
type T50MembraneTrain struct {
	model.Base
	TrainCode           string  `gorm:"column:train_code;size:48;uniqueIndex" json:"trainCode"`
	PlantID             uint    `gorm:"column:plant_id;index" json:"plantId"`
	ProcessStage        string  `gorm:"column:process_stage;size:24;index" json:"processStage"` // mbr_bio|uf_reclaimed|ro_industrial
	MembraneBrand       string  `gorm:"column:membrane_brand;size:128" json:"membraneBrand"`
	ModuleCount         int     `gorm:"column:module_count" json:"moduleCount"`
	TotalAreaM2         float64 `gorm:"column:total_area_m2" json:"totalAreaM2"`
	InstallDate         string  `gorm:"column:install_date;size:10" json:"installDate"`
	DesignLifeYears     float64 `gorm:"column:design_life_years" json:"designLifeYears"`
	ReplacementCostWan  float64 `gorm:"column:replacement_cost_wan" json:"replacementCostWan"`
	CurrentFluxLmh      float64 `gorm:"column:current_flux_lmh" json:"currentFluxLmh"`
	CurrentTmpKpa       float64 `gorm:"column:current_tmp_kpa" json:"currentTmpKpa"`
	BasePermLmhBar      float64 `gorm:"column:base_perm_lmh_bar" json:"basePermLmhBar"`
	CurrentPermLmhBar   float64 `gorm:"column:current_perm_lmh_bar" json:"currentPermLmhBar"`
	DecayRatePct        float64 `gorm:"column:decay_rate_pct;index" json:"decayRatePct"`
	RemainingLifeMonths float64 `gorm:"column:remaining_life_months" json:"remainingLifeMonths"`
	LastCipDate         string  `gorm:"column:last_cip_date;size:10" json:"lastCipDate"`
	NextCipDueDate      string  `gorm:"column:next_cip_due_date;size:10" json:"nextCipDueDate"`
	HealthStatus        string  `gorm:"column:health_status;size:24;index" json:"healthStatus"` // healthy|need_efm|need_cip|replace_warn
	Note                string  `gorm:"column:train_note;size:512" json:"note"`
	PlantName           string  `gorm:"-" json:"plantName,omitempty"`
	StageName           string  `gorm:"-" json:"stageName,omitempty"`
	HealthName          string  `gorm:"-" json:"healthName,omitempty"`
	TmpWarnThreshold    float64 `gorm:"-" json:"tmpWarnThreshold"`
	TmpCritThreshold    float64 `gorm:"-" json:"tmpCritThreshold"`
	CipCount            int     `gorm:"-" json:"cipCount"`
	AvgRecoveryPct      float64 `gorm:"-" json:"avgRecoveryPct"`
	LastRecoveryPct     float64 `gorm:"-" json:"lastRecoveryPct"`
}

func (T50MembraneTrain) TableName() string { return "t50_membrane_trains" }

// T50MembraneCipLog 膜系统在线维护清洗（EFM）与离线恢复性化学浸泡清洗（CIP）药剂核算与通量恢复率子表
type T50MembraneCipLog struct {
	model.Base
	CipCode         string  `gorm:"column:cip_code;size:48;uniqueIndex" json:"cipCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	TrainID         uint    `gorm:"column:train_id;index" json:"trainId"`
	TrainCode       string  `gorm:"column:train_code;size:48" json:"trainCode"`
	CleanMode       string  `gorm:"column:clean_mode;size:24;index" json:"cleanMode"` // efm_online|cip_offline
	CleanDate       string  `gorm:"column:clean_date;size:10;index" json:"cleanDate"`
	NaoclConcMgL    float64 `gorm:"column:naocl_conc_mg_l" json:"naoclConcMgL"`
	CitricConcMgL   float64 `gorm:"column:citric_conc_mg_l" json:"citricConcMgL"`
	SoakHours       float64 `gorm:"column:soak_hours" json:"soakHours"`
	TmpBeforeKpa    float64 `gorm:"column:tmp_before_kpa" json:"tmpBeforeKpa"`
	TmpAfterKpa     float64 `gorm:"column:tmp_after_kpa" json:"tmpAfterKpa"`
	PermBefore      float64 `gorm:"column:perm_before" json:"permBefore"`
	PermAfter       float64 `gorm:"column:perm_after" json:"permAfter"`
	RecoveryRatePct float64 `gorm:"column:recovery_rate_pct" json:"recoveryRatePct"`
	ChemCostYuan    float64 `gorm:"column:chem_cost_yuan" json:"chemCostYuan"`
	OperatorName    string  `gorm:"column:operator_name;size:64" json:"operatorName"`
	Conclusion      string  `gorm:"column:cip_conclusion;size:512" json:"conclusion"`
	CleanModeName   string  `gorm:"-" json:"cleanModeName,omitempty"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50MembraneCipLog) TableName() string { return "t50_membrane_cip_logs" }

// T50SludgeDisposal 污泥干化减量与资源化干基质量守恒结算台账
type T50SludgeDisposal struct {
	model.Base
	BatchCode         string  `gorm:"column:batch_code;size:48;uniqueIndex" json:"batchCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	PeriodMonth       string  `gorm:"column:period_month;size:7;index" json:"periodMonth"`
	DisposalRoute     string  `gorm:"column:disposal_route;size:24;index" json:"disposalRoute"` // incineration|brick_building|compost_soil|cement_kiln
	ReceiverOrg       string  `gorm:"column:receiver_org;size:160" json:"receiverOrg"`
	WetWeightInT      float64 `gorm:"column:wet_weight_in_t" json:"wetWeightInT"`
	MoistureInPct     float64 `gorm:"column:moisture_in_pct" json:"moistureInPct"`
	WetWeightOutT     float64 `gorm:"column:wet_weight_out_t" json:"wetWeightOutT"`
	MoistureOutPct    float64 `gorm:"column:moisture_out_pct" json:"moistureOutPct"`
	DrySolidsInT      float64 `gorm:"column:dry_solids_in_t" json:"drySolidsInT"`
	DrySolidsOutT     float64 `gorm:"column:dry_solids_out_t" json:"drySolidsOutT"`
	DryMassDiffPct    float64 `gorm:"column:dry_mass_diff_pct;index" json:"dryMassDiffPct"`
	HeatValueKcalKg   float64 `gorm:"column:heat_value_kcal_kg" json:"heatValueKcalKg"`
	HeavyMetalPass    bool    `gorm:"column:heavy_metal_pass;index" json:"heavyMetalPass"`
	LabCertNo         string  `gorm:"column:lab_cert_no;size:64" json:"labCertNo"`
	UnitPriceDryYuanT float64 `gorm:"column:unit_price_dry_yuan_t" json:"unitPriceDryYuanT"`
	SettlementWan     float64 `gorm:"column:settlement_wan" json:"settlementWan"`
	CarbonOffsetTco2e float64 `gorm:"column:carbon_offset_tco2e" json:"carbonOffsetTco2e"`
	BatchStatus       string  `gorm:"column:batch_status;size:24;index" json:"batchStatus"` // draft|lab_checked|settled|disputed
	ManifestCodesJson string  `gorm:"column:manifest_codes_json;type:text" json:"manifestCodesJson"`
	ManifestCount     int     `gorm:"column:manifest_count" json:"manifestCount"`
	AuditorName       string  `gorm:"column:auditor_name;size:64" json:"auditorName"`
	Note              string  `gorm:"column:batch_note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	RouteName         string  `gorm:"-" json:"routeName,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
	ReductionRatePct  float64 `gorm:"-" json:"reductionRatePct"`
	MassWarn          bool    `gorm:"-" json:"massWarn"`
	MassCritical      bool    `gorm:"-" json:"massCritical"`
	StandardRef       string  `gorm:"-" json:"standardRef,omitempty"`
}

func (T50SludgeDisposal) TableName() string { return "t50_sludge_disposals" }

// ---------------------------------------------------------------- 常量与字典

var (
	t50WwtpDeepSeq uint32

	t50WwtpDeepContractStatusName = map[string]string{
		"active":          "正常纳管",
		"warn_restricted": "黄牌限排",
		"valve_closed":    "应急关阀截流",
	}

	t50WwtpDeepBillStatusName = map[string]string{
		"draft":           "待异人审核",
		"confirmed":       "已审核确认",
		"cutoff_enforced": "已执行截流",
		"settled":         "已收缴结清",
	}

	t50WwtpDeepIndustrySet = map[string]bool{
		"电子半导体": true,
		"纺织印染":  true,
		"生物医药":  true,
		"精细化工":  true,
		"食品酿造":  true,
	}

	t50WwtpDeepStageName = map[string]string{
		"mbr_bio":       "MBR生物膜池",
		"uf_reclaimed":  "再生水超滤UF",
		"ro_industrial": "工业回用反渗透RO",
	}

	t50WwtpDeepHealthName = map[string]string{
		"healthy":      "健康受控",
		"need_efm":     "需在线EFM维护洗",
		"need_cip":     "需离线CIP浸泡洗",
		"replace_warn": "濒临换膜寿命",
	}

	t50WwtpDeepCleanModeName = map[string]string{
		"efm_online":  "在线维护性清洗(EFM)",
		"cip_offline": "离线恢复性浸泡(CIP)",
	}

	t50WwtpDeepRouteName = map[string]string{
		"incineration":   "热电协同焚烧",
		"brick_building": "建材制砖",
		"compost_soil":   "好氧发酵园林用土",
		"cement_kiln":    "水泥窑协同处置",
	}

	t50WwtpDeepRouteStd = map[string]string{
		"incineration":   "GB/T 24602《城镇污水处理厂污泥处置 单独焚烧用泥质》",
		"brick_building": "GB/T 25031《城镇污水处理厂污泥处置 制砖用泥质》",
		"compost_soil":   "GB 4284 / CJ/T 309《农用污泥污染物控制标准 / 园林绿化用泥质》",
		"cement_kiln":    "GB/T 30760《水泥窑协同处置固体废物技术规范》",
	}

	t50WwtpDeepBatchStatusName = map[string]string{
		"draft":       "待检验复核",
		"lab_checked": "质检合格待结",
		"settled":     "已干基结算",
		"disputed":    "质量偏差争议",
	}
)

// ---------------------------------------------------------------- 纯数学与通用辅助函数

func t50WwtpDeepRound(v float64, dec int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(dec))
	return math.Round(v*p) / p
}

func t50WwtpDeepClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t50WwtpDeepNextCode(prefix string) string {
	n := atomic.AddUint32(&t50WwtpDeepSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t50WwtpDeepWoCode() string {
	n := atomic.AddUint32(&t50WwtpDeepSeq, 1) % 10000
	return fmt.Sprintf("CUTWO-%s-%04d", bizNow().Format("060102150405"), n)
}

func t50WwtpDeepID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50WwtpDeepActor(c *gin.Context) string {
	if b := bizGet(c); b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "工艺值班工程师"
}

func t50WwtpDeepParsePeriod(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) != 7 {
		return "", false
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

func t50WwtpDeepParseDate(raw string) (time.Time, string, bool) {
	s := strings.TrimSpace(raw)
	t, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, t.Format("2006-01-02"), true
}

func t50WwtpDeepScopePlantFilter(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		if len(sc.PlantIDs) == 0 {
			return q.Where("1 = 0"), true
		}
		return q.Where("plant_id IN ?", sc.PlantIDs), true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || v == 0 || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站工业纳管、膜系统或污泥资源化数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t50WwtpDeepPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

// ---------------------------------------------------------------- 核心业务精算引擎

type t50WwtpDeepSurchargeResult struct {
	CodRatio        float64 `json:"codRatio"`
	Nh3Ratio        float64 `json:"nh3Ratio"`
	MaxRatio        float64 `json:"maxRatio"`
	SurchargeFactor float64 `json:"surchargeFactor"`
	TriggerCutoff   bool    `json:"triggerCutoff"`
	TierLabel       string  `json:"tierLabel"`
	TierCode        string  `json:"tierCode"`
	BaseFeeYuan     float64 `json:"baseFeeYuan"`
	PenaltyFeeYuan  float64 `json:"penaltyFeeYuan"`
	TotalFeeYuan    float64 `json:"totalFeeYuan"`
	FormulaDesc     string  `json:"formulaDesc"`
}

// t50WwtpDeepCalcSurcharge 严格按工业废水超标倍数精算 4 档阶梯惩罚系数与应缴金额
func t50WwtpDeepCalcSurcharge(vol, basePrice, stdCod, stdNh3, measCod, measNh3 float64, featureHit bool) t50WwtpDeepSurchargeResult {
	var codR, nh3R float64
	if stdCod > 0 {
		codR = t50WwtpDeepRound(measCod/stdCod, 3)
	}
	if stdNh3 > 0 {
		nh3R = t50WwtpDeepRound(measNh3/stdNh3, 3)
	}
	maxR := math.Max(codR, nh3R)

	factor := 1.00
	cutoff := false
	tierCode := "tier_normal"
	tierLabel := "达标排放（1.00倍基准费率）"

	switch {
	case featureHit:
		factor = 2.50
		cutoff = true
		tierCode = "tier_toxic_cutoff"
		tierLabel = "检出超标有毒/特征因子（2.50倍顶格惩罚+触发应急关阀）"
	case maxR > 2.5:
		factor = 2.50
		cutoff = true
		tierCode = "tier_severe_cutoff"
		tierLabel = "严重超标 >2.5倍（2.50倍顶格惩罚+触发应急关阀）"
	case maxR > 1.5:
		factor = 1.80
		tierCode = "tier_high"
		tierLabel = "中度超标 1.5~2.5倍（1.80倍阶梯加价）"
	case maxR > 1.0:
		factor = 1.30
		tierCode = "tier_mild"
		tierLabel = "轻度超标 ≤1.5倍（1.30倍阶梯加价）"
	}

	baseFee := t50WwtpDeepRound(vol*basePrice, 2)
	totalFee := t50WwtpDeepRound(baseFee*factor, 2)
	penaltyFee := t50WwtpDeepRound(totalFee-baseFee, 2)

	formula := fmt.Sprintf("基础费 = %.1f m³ × %.2f 元/m³ = %.2f 元；惩罚系数 = %.2f（COD比 %.2f，NH3-N比 %.2f，特征因子超标=%v）；加价罚金 = %.2f × (%.2f - 1) = %.2f 元；合计 = %.2f 元",
		vol, basePrice, baseFee, factor, codR, nh3R, featureHit, baseFee, factor, penaltyFee, totalFee)

	return t50WwtpDeepSurchargeResult{
		CodRatio:        codR,
		Nh3Ratio:        nh3R,
		MaxRatio:        t50WwtpDeepRound(maxR, 3),
		SurchargeFactor: factor,
		TriggerCutoff:   cutoff,
		TierLabel:       tierLabel,
		TierCode:        tierCode,
		BaseFeeYuan:     baseFee,
		PenaltyFeeYuan:  penaltyFee,
		TotalFeeYuan:    totalFee,
		FormulaDesc:     formula,
	}
}

func t50WwtpDeepTmpThresholds(stage string) (warnKpa, critKpa float64) {
	switch stage {
	case "mbr_bio":
		return 35.0, 42.0
	case "uf_reclaimed":
		return 80.0, 95.0
	case "ro_industrial":
		return 180.0, 220.0
	default:
		return 35.0, 42.0
	}
}

// t50WwtpDeepCalcMembraneHealth 精算比通量衰减率、剩余寿命月数与健康状态分级
func t50WwtpDeepCalcMembraneHealth(stage, installDate string, designLifeYears, basePerm, currPerm, currTmp float64, refNow time.Time) (decayPct, remMonths float64, health string) {
	if basePerm > 0 {
		d := (basePerm - currPerm) / basePerm * 100.0
		if d < 0 {
			d = 0
		}
		if d > 100 {
			d = 100
		}
		decayPct = t50WwtpDeepRound(d, 2)
	}

	designMonths := designLifeYears * 12.0
	if designMonths <= 0 {
		designMonths = 72.0
	}
	elapsedMonths := 6.0
	if t, _, ok := t50WwtpDeepParseDate(installDate); ok {
		diffDays := refNow.Sub(t).Hours() / 24.0
		if diffDays > 0 {
			elapsedMonths = diffDays / 30.4375
		}
	}
	if elapsedMonths < 1.0 {
		elapsedMonths = 1.0
	}

	const eolDecay = 55.0
	if decayPct >= eolDecay {
		remMonths = 0
	} else {
		ratePerMonth := decayPct / elapsedMonths
		if ratePerMonth < 0.25 {
			ratePerMonth = eolDecay / designMonths
		}
		remByDecay := (eolDecay - decayPct) / ratePerMonth
		remByDesign := designMonths - elapsedMonths
		if remByDesign < 0 {
			remByDesign = 0
		}
		if decayPct > 45.0 {
			remMonths = math.Min(remByDecay, 10.0)
		} else if remByDesign > 0 {
			remMonths = math.Min(remByDecay, remByDesign*1.15)
		} else {
			remMonths = math.Min(remByDecay, 6.0)
		}
		if remMonths < 0 {
			remMonths = 0
		}
	}
	remMonths = t50WwtpDeepRound(remMonths, 1)

	warnTmp, critTmp := t50WwtpDeepTmpThresholds(stage)
	switch {
	case decayPct > 45.0:
		health = "replace_warn"
	case currTmp >= critTmp || decayPct >= 30.0:
		health = "need_cip"
	case currTmp >= warnTmp || decayPct >= 18.0:
		health = "need_efm"
	default:
		health = "healthy"
	}
	return decayPct, remMonths, health
}

func t50WwtpDeepCalcCipRecovery(basePerm, permBefore, permAfter float64) float64 {
	denom := basePerm - permBefore
	if denom <= 0.01 {
		return 0
	}
	r := (permAfter - permBefore) / denom * 100.0
	if r < -50 {
		r = -50
	}
	if r > 120 {
		r = 120
	}
	return t50WwtpDeepRound(r, 2)
}

func t50WwtpDeepCalcSludgeMetrics(route string, wetIn, moistIn, wetOut, moistOut, heatVal, unitPriceDry float64) (dryIn, dryOut, diffPct, settleWan, carbonTco2e, reductionPct float64) {
	dryIn = t50WwtpDeepRound(wetIn*(100.0-moistIn)/100.0, 2)
	dryOut = t50WwtpDeepRound(wetOut*(100.0-moistOut)/100.0, 2)
	if dryIn > 0 {
		diffPct = t50WwtpDeepRound(math.Abs(dryIn-dryOut)/dryIn*100.0, 2)
	}
	if wetIn > 0 {
		reductionPct = t50WwtpDeepRound((wetIn-wetOut)/wetIn*100.0, 2)
	}
	settleWan = t50WwtpDeepRound(dryOut*unitPriceDry/10000.0, 2)

	coef := 0.30
	switch route {
	case "incineration":
		coef = 0.28 + math.Max(0, heatVal)/10000.0*0.12
	case "brick_building":
		coef = 0.44
	case "cement_kiln":
		coef = 0.52
	case "compost_soil":
		coef = 0.36
	}
	carbonTco2e = t50WwtpDeepRound(dryOut*coef, 2)
	return
}

// ---------------------------------------------------------------- 数据填充辅助

func t50WwtpDeepFillContract(r *T50IndDischargeContract, pm map[uint]string) {
	r.PlantName = pm[r.PlantID]
	r.StatusName = t50WwtpDeepContractStatusName[r.ContractStatus]
}

func t50WwtpDeepFillBill(r *T50IndSurchargeBill, pm map[uint]string, cm map[uint]T50IndDischargeContract) {
	r.PlantName = pm[r.PlantID]
	r.StatusName = t50WwtpDeepBillStatusName[r.BillStatus]
	if ct, ok := cm[r.ContractID]; ok {
		r.ContractCode = ct.ContractCode
		r.IndustryType = ct.IndustryType
		r.StdCodLimit = ct.StdCodLimit
		r.StdNh3Limit = ct.StdNh3Limit
		r.ValveRemoteReady = ct.ValveRemoteReady
		r.StaggerSchedule = ct.StaggerSchedule
		r.FeaturePollutants = ct.FeaturePollutants
		r.ContactName = ct.ContactName
		res := t50WwtpDeepCalcSurcharge(r.ActualVolM3, r.BasePriceYuan, ct.StdCodLimit, ct.StdNh3Limit, r.MeasuredCodMgL, r.MeasuredNh3MgL, r.FeatureFactorHit)
		r.CodRatio = res.CodRatio
		r.Nh3Ratio = res.Nh3Ratio
		r.MaxRatio = res.MaxRatio
		r.TierLabel = res.TierLabel
	} else {
		res := t50WwtpDeepCalcSurcharge(r.ActualVolM3, r.BasePriceYuan, 450, 40, r.MeasuredCodMgL, r.MeasuredNh3MgL, r.FeatureFactorHit)
		r.CodRatio = res.CodRatio
		r.Nh3Ratio = res.Nh3Ratio
		r.MaxRatio = res.MaxRatio
		r.TierLabel = res.TierLabel
	}
}

func t50WwtpDeepFillTrain(r *T50MembraneTrain, pm map[uint]string) {
	r.PlantName = pm[r.PlantID]
	r.StageName = t50WwtpDeepStageName[r.ProcessStage]
	r.HealthName = t50WwtpDeepHealthName[r.HealthStatus]
	w, cr := t50WwtpDeepTmpThresholds(r.ProcessStage)
	r.TmpWarnThreshold = w
	r.TmpCritThreshold = cr
}

func t50WwtpDeepFillCip(r *T50MembraneCipLog, pm map[uint]string) {
	r.PlantName = pm[r.PlantID]
	r.CleanModeName = t50WwtpDeepCleanModeName[r.CleanMode]
}

func t50WwtpDeepFillSludge(r *T50SludgeDisposal, pm map[uint]string) {
	r.PlantName = pm[r.PlantID]
	r.RouteName = t50WwtpDeepRouteName[r.DisposalRoute]
	r.StatusName = t50WwtpDeepBatchStatusName[r.BatchStatus]
	r.StandardRef = t50WwtpDeepRouteStd[r.DisposalRoute]
	if r.WetWeightInT > 0 {
		r.ReductionRatePct = t50WwtpDeepRound((r.WetWeightInT-r.WetWeightOutT)/r.WetWeightInT*100.0, 2)
	}
	r.MassWarn = r.DryMassDiffPct > 5.0
	r.MassCritical = r.DryMassDiffPct > 8.0
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50WwtpDeep(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50IndDischargeContract{},
			&T50IndSurchargeBill{},
			&T50MembraneTrain{},
			&T50MembraneCipLog{},
			&T50SludgeDisposal{},
		); err != nil {
			fmt.Println("t50wwtpdeep automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50WwtpDeepDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t50-wwtp-deep", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "material"))

	bizR(g, "GET", "/overview", "查询工业纳管膜系统衰减CIP与污泥干基资源化总览", h.t50WwtpDeepOverview)

	bizR(g, "GET", "/ind-contracts", "查询工业废水纳管特征因子与错峰协议档案", h.t50WwtpDeepContractList)
	bizR(g, "POST", "/ind-contracts", "新增工业废水纳管协议档案", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepContractCreate)

	bizR(g, "GET", "/ind-bills", "查询工业废水超标阶梯加价惩罚计费台账", h.t50WwtpDeepBillList)
	bizR(g, "GET", "/ind-bills/:id/detail", "查询工业废水超标惩罚与应急截流详情", h.t50WwtpDeepBillDetail)
	bizR(g, "POST", "/ind-bills/calculate", "精算或试算工业废水超标阶梯加价惩罚账单", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepBillCalculate)
	bizR(g, "POST", "/ind-bills/:id/confirm", "异人审核确认工业废水超标加价账单", bizNeedAny("report.env.approve", "finance.approve", "safety.hazard.accept"), h.t50WwtpDeepBillConfirm)
	bizR(g, "POST", "/ind-bills/:id/enforce-cutoff", "执行工业纳管远程应急截流关阀与环保取证派单", bizNeedAny("report.env.approve", "finance.approve", "safety.hazard.accept"), h.t50WwtpDeepBillEnforceCutoff)

	bizR(g, "GET", "/membranes", "查询MBR/UF/RO膜组全生命周期与寿命预测台账", h.t50WwtpDeepMembraneList)
	bizR(g, "GET", "/membranes/:id/detail", "查询膜组TMP衰减曲线、CIP清洗记录与换膜预算预警", h.t50WwtpDeepMembraneDetail)
	bizR(g, "GET", "/membranes/:id/prefill-iot", "从IoT最新测点预填膜组TMP与比通量参数", h.t50WwtpDeepMembranePrefillIot)
	bizR(g, "POST", "/membranes", "新增MBR/UF/RO膜组台账", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepMembraneCreate)
	bizR(g, "POST", "/membranes/:id/cip", "登记膜组EFM/CIP化学清洗并联动更新衰减率", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepMembraneCipCreate)

	bizR(g, "GET", "/sludge-disposals", "查询污泥干基质量守恒与资源化结算台账", h.t50WwtpDeepSludgeList)
	bizR(g, "GET", "/sludge-disposals/:id/detail", "查询污泥干基质量守恒推导与结算单详情", h.t50WwtpDeepSludgeDetail)
	bizR(g, "POST", "/sludge-disposals/sync-from-manifests", "汇总污泥五联单生成干基结算批次", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepSludgeSyncFromManifests)
	bizR(g, "POST", "/sludge-disposals", "登记污泥干化减量与资源化处置批次", bizNeedAny("report.daily.edit", "material.txn"), h.t50WwtpDeepSludgeCreate)
	bizR(g, "POST", "/sludge-disposals/:id/settle", "执行污泥干基资源化批次结算或争议挂账", bizNeedAny("report.env.approve", "finance.approve", "safety.hazard.accept"), h.t50WwtpDeepSludgeSettle)
}

// ---------------------------------------------------------------- 总览

func (h *H) t50WwtpDeepOverview(c *gin.Context) {
	sc := mw.Get(c)
	period := strings.TrimSpace(c.Query("period"))

	cq, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50IndDischargeContract{}))
	if !ok {
		return
	}
	var contracts []T50IndDischargeContract
	cq.Find(&contracts)

	bq, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50IndSurchargeBill{}))
	if !ok {
		return
	}
	if period != "" {
		bq = bq.Where("period_month = ?", period)
	}
	var bills []T50IndSurchargeBill
	bq.Find(&bills)

	mq, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50MembraneTrain{}))
	if !ok {
		return
	}
	var trains []T50MembraneTrain
	mq.Find(&trains)

	cipq, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50MembraneCipLog{}))
	if !ok {
		return
	}
	var cips []T50MembraneCipLog
	cipq.Find(&cips)

	sq, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50SludgeDisposal{}))
	if !ok {
		return
	}
	if period != "" {
		sq = sq.Where("period_month = ?", period)
	}
	var sludges []T50SludgeDisposal
	sq.Find(&sludges)

	// 汇总植物名称
	pidList := make([]uint, 0, len(contracts)+len(trains)+len(sludges))
	for _, x := range contracts {
		pidList = append(pidList, x.PlantID)
	}
	for _, x := range trains {
		pidList = append(pidList, x.PlantID)
	}
	for _, x := range sludges {
		pidList = append(pidList, x.PlantID)
	}
	pm := t50WwtpDeepPlantMap(h.DB, pidList)

	// 工业纳管 KPI & 图表序列
	var totalBaseFee, totalPenaltyFee, totalIndFee float64
	var cutoffCount, valveClosedContracts, restrictedContracts int
	for _, ct := range contracts {
		if ct.ContractStatus == "valve_closed" {
			valveClosedContracts++
		} else if ct.ContractStatus == "warn_restricted" {
			restrictedContracts++
		}
	}
	type entAgg struct {
		Name    string
		Base    float64
		Penalty float64
		MaxFac  float64
	}
	entMap := map[string]*entAgg{}
	for _, b := range bills {
		totalBaseFee += b.BaseFeeYuan
		totalPenaltyFee += b.PenaltyFeeYuan
		totalIndFee += b.TotalFeeYuan
		if b.CutoffExecuted {
			cutoffCount++
		}
		a, ok := entMap[b.EnterpriseName]
		if !ok {
			a = &entAgg{Name: b.EnterpriseName}
			entMap[b.EnterpriseName] = a
		}
		a.Base += b.BaseFeeYuan
		a.Penalty += b.PenaltyFeeYuan
		if b.SurchargeFactor > a.MaxFac {
			a.MaxFac = b.SurchargeFactor
		}
	}
	entSeries := make([]map[string]any, 0, len(entMap))
	for _, a := range entMap {
		entSeries = append(entSeries, map[string]any{
			"enterpriseName": a.Name,
			"baseFeeYuan":    t50WwtpDeepRound(a.Base, 2),
			"penaltyFeeYuan": t50WwtpDeepRound(a.Penalty, 2),
			"maxFactor":      a.MaxFac,
		})
	}
	sort.Slice(entSeries, func(i, j int) bool {
		return entSeries[i]["penaltyFeeYuan"].(float64) > entSeries[j]["penaltyFeeYuan"].(float64)
	})

	// 膜系统 KPI & 图表序列
	var totalAreaM2, decaySum, replaceBudgetWan, replaceWarnBudgetWan float64
	var replaceWarnCount, needCipCount, needEfmCount int
	memSeries := make([]map[string]any, 0, len(trains))
	for _, tr := range trains {
		totalAreaM2 += tr.TotalAreaM2
		decaySum += tr.DecayRatePct
		replaceBudgetWan += tr.ReplacementCostWan
		switch tr.HealthStatus {
		case "replace_warn":
			replaceWarnCount++
			replaceWarnBudgetWan += tr.ReplacementCostWan
		case "need_cip":
			needCipCount++
		case "need_efm":
			needEfmCount++
		}
		w, cr := t50WwtpDeepTmpThresholds(tr.ProcessStage)
		memSeries = append(memSeries, map[string]any{
			"id":                  tr.ID,
			"trainCode":           tr.TrainCode,
			"plantName":           pm[tr.PlantID],
			"processStage":        tr.ProcessStage,
			"stageName":           t50WwtpDeepStageName[tr.ProcessStage],
			"currentTmpKpa":       tr.CurrentTmpKpa,
			"tmpWarnThreshold":    w,
			"tmpCritThreshold":    cr,
			"decayRatePct":        tr.DecayRatePct,
			"remainingLifeMonths": tr.RemainingLifeMonths,
			"healthStatus":        tr.HealthStatus,
		})
	}
	sort.Slice(memSeries, func(i, j int) bool {
		return memSeries[i]["decayRatePct"].(float64) > memSeries[j]["decayRatePct"].(float64)
	})
	avgDecay := 0.0
	if len(trains) > 0 {
		avgDecay = t50WwtpDeepRound(decaySum/float64(len(trains)), 2)
	}
	var cipRecSum float64
	var lowRecoveryCipCount int
	for _, cp := range cips {
		cipRecSum += cp.RecoveryRatePct
		if cp.RecoveryRatePct < 30.0 {
			lowRecoveryCipCount++
		}
	}
	avgCipRecovery := 0.0
	if len(cips) > 0 {
		avgCipRecovery = t50WwtpDeepRound(cipRecSum/float64(len(cips)), 2)
	}

	// 污泥干基质量守恒 KPI & 图表序列
	var totalWetInT, totalWetOutT, totalDryInT, totalDryOutT, totalSettleWan, totalCarbonTco2e float64
	var massCompliantCount, massWarnCount, massCriticalCount, heavyMetalPassCount int
	routeMap := map[string]float64{}
	type plantSludgeAgg struct {
		PlantID uint
		Name    string
		WetIn   float64
		WetOut  float64
		DryIn   float64
		DryOut  float64
		DiffSum float64
		MaxDiff float64
		Count   int
	}
	psMap := map[uint]*plantSludgeAgg{}
	for _, s := range sludges {
		totalWetInT += s.WetWeightInT
		totalWetOutT += s.WetWeightOutT
		totalDryInT += s.DrySolidsInT
		totalDryOutT += s.DrySolidsOutT
		totalSettleWan += s.SettlementWan
		totalCarbonTco2e += s.CarbonOffsetTco2e
		if s.DryMassDiffPct <= 5.0 {
			massCompliantCount++
		} else {
			massWarnCount++
		}
		if s.DryMassDiffPct > 8.0 {
			massCriticalCount++
		}
		if s.HeavyMetalPass {
			heavyMetalPassCount++
		}
		routeMap[s.DisposalRoute] += s.DrySolidsOutT
		pa, ok := psMap[s.PlantID]
		if !ok {
			pa = &plantSludgeAgg{PlantID: s.PlantID, Name: pm[s.PlantID]}
			psMap[s.PlantID] = pa
		}
		pa.WetIn += s.WetWeightInT
		pa.WetOut += s.WetWeightOutT
		pa.DryIn += s.DrySolidsInT
		pa.DryOut += s.DrySolidsOutT
		pa.DiffSum += s.DryMassDiffPct
		if s.DryMassDiffPct > pa.MaxDiff {
			pa.MaxDiff = s.DryMassDiffPct
		}
		pa.Count++
	}
	massComplianceRate := 0.0
	heavyMetalRate := 0.0
	if len(sludges) > 0 {
		massComplianceRate = t50WwtpDeepRound(float64(massCompliantCount)/float64(len(sludges))*100.0, 1)
		heavyMetalRate = t50WwtpDeepRound(float64(heavyMetalPassCount)/float64(len(sludges))*100.0, 1)
	}
	avgReductionRate := 0.0
	if totalWetInT > 0 {
		avgReductionRate = t50WwtpDeepRound((totalWetInT-totalWetOutT)/totalWetInT*100.0, 1)
	}
	routeOrder := []string{"incineration", "brick_building", "cement_kiln", "compost_soil"}
	routeSeries := make([]map[string]any, 0, len(routeOrder))
	for _, rk := range routeOrder {
		v := t50WwtpDeepRound(routeMap[rk], 2)
		routeSeries = append(routeSeries, map[string]any{
			"route":     rk,
			"routeName": t50WwtpDeepRouteName[rk],
			"dryTon":    v,
		})
	}
	plantSludgeSeries := make([]map[string]any, 0, len(psMap))
	for _, pa := range psMap {
		red := 0.0
		if pa.WetIn > 0 {
			red = t50WwtpDeepRound((pa.WetIn-pa.WetOut)/pa.WetIn*100.0, 1)
		}
		avgDiff := 0.0
		if pa.Count > 0 {
			avgDiff = t50WwtpDeepRound(pa.DiffSum/float64(pa.Count), 2)
		}
		plantSludgeSeries = append(plantSludgeSeries, map[string]any{
			"plantId":          pa.PlantID,
			"plantName":        pa.Name,
			"reductionRatePct": red,
			"avgDiffPct":       avgDiff,
			"maxDiffPct":       t50WwtpDeepRound(pa.MaxDiff, 2),
			"dryOutT":          t50WwtpDeepRound(pa.DryOut, 2),
		})
	}
	sort.Slice(plantSludgeSeries, func(i, j int) bool {
		return plantSludgeSeries[i]["plantId"].(uint) < plantSludgeSeries[j]["plantId"].(uint)
	})

	resp.OK(c, gin.H{
		"period": period,
		"industrial": gin.H{
			"contractCount":        len(contracts),
			"valveClosedContracts": valveClosedContracts,
			"restrictedContracts":  restrictedContracts,
			"billCount":            len(bills),
			"totalBaseFeeYuan":     t50WwtpDeepRound(totalBaseFee, 2),
			"totalPenaltyFeeYuan":  t50WwtpDeepRound(totalPenaltyFee, 2),
			"totalFeeYuan":         t50WwtpDeepRound(totalIndFee, 2),
			"cutoffCount":          cutoffCount,
		},
		"membrane": gin.H{
			"trainCount":           len(trains),
			"totalAreaM2":          t50WwtpDeepRound(totalAreaM2, 1),
			"replaceWarnCount":     replaceWarnCount,
			"needCipCount":         needCipCount,
			"needEfmCount":         needEfmCount,
			"avgDecayRatePct":      avgDecay,
			"avgCipRecoveryPct":    avgCipRecovery,
			"cipLogCount":          len(cips),
			"lowRecoveryCipCount":  lowRecoveryCipCount,
			"replaceBudgetWan":     t50WwtpDeepRound(replaceBudgetWan, 2),
			"replaceWarnBudgetWan": t50WwtpDeepRound(replaceWarnBudgetWan, 2),
		},
		"sludge": gin.H{
			"batchCount":         len(sludges),
			"totalWetInT":        t50WwtpDeepRound(totalWetInT, 2),
			"totalWetOutT":       t50WwtpDeepRound(totalWetOutT, 2),
			"totalDryInT":        t50WwtpDeepRound(totalDryInT, 2),
			"totalDryOutT":       t50WwtpDeepRound(totalDryOutT, 2),
			"resourceRatePct":    100.0,
			"avgReductionRate":   avgReductionRate,
			"massComplianceRate": massComplianceRate,
			"massWarnCount":      massWarnCount,
			"massCriticalCount":  massCriticalCount,
			"heavyMetalRate":     heavyMetalRate,
			"totalSettlementWan": t50WwtpDeepRound(totalSettleWan, 2),
			"totalCarbonTco2e":   t50WwtpDeepRound(totalCarbonTco2e, 2),
		},
		"indFeeSeries":       entSeries,
		"membraneTmpSeries":  memSeries,
		"sludgeRouteSeries":  routeSeries,
		"sludgePlantSeries":  plantSludgeSeries,
	})
}

// ---------------------------------------------------------------- 一、工业废水纳管协议与超标阶梯加价引擎

func (h *H) t50WwtpDeepContractList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50IndDischargeContract{}))
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("contractStatus")); st != "" {
		q = q.Where("contract_status = ?", st)
	}
	if it := strings.TrimSpace(c.Query("industryType")); it != "" {
		q = q.Where("industry_type = ?", it)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("contract_code LIKE ? OR enterprise_name LIKE ? OR feature_pollutants LIKE ?", like, like, like)
	}
	var list []T50IndDischargeContract
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询纳管协议台账失败")
		return
	}
	pids := make([]uint, 0, len(list))
	cids := make([]uint, 0, len(list))
	for _, r := range list {
		pids = append(pids, r.PlantID)
		cids = append(cids, r.ID)
	}
	pm := t50WwtpDeepPlantMap(h.DB, pids)

	billCntMap := map[uint]int{}
	penMap := map[uint]float64{}
	if len(cids) > 0 {
		var bs []T50IndSurchargeBill
		h.DB.Where("contract_id IN ?", cids).Find(&bs)
		for _, b := range bs {
			billCntMap[b.ContractID]++
			penMap[b.ContractID] += b.PenaltyFeeYuan
		}
	}
	for i := range list {
		t50WwtpDeepFillContract(&list[i], pm)
		list[i].BillCount = billCntMap[list[i].ID]
		list[i].TotalPenaltyYuan = t50WwtpDeepRound(penMap[list[i].ID], 2)
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t50WwtpDeepContractCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID           uint    `json:"plantId"`
		EnterpriseName    string  `json:"enterpriseName"`
		IndustryType      string  `json:"industryType"`
		AgreedDailyM3     float64 `json:"agreedDailyM3"`
		StdCodLimit       float64 `json:"stdCodLimit"`
		StdNh3Limit       float64 `json:"stdNh3Limit"`
		FeaturePollutants string  `json:"featurePollutants"`
		BaseFeeYuanM3     float64 `json:"baseFeeYuanM3"`
		ValveRemoteReady  bool    `json:"valveRemoteReady"`
		StaggerSchedule   string  `json:"staggerSchedule"`
		ContactName       string  `json:"contactName"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "纳管协议请求参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新增工业纳管协议")
		return
	}
	ent := t50WwtpDeepClip(req.EnterpriseName, 160)
	if ent == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写纳管工业企业名称")
		return
	}
	if !t50WwtpDeepIndustrySet[req.IndustryType] {
		resp.Fail(c, http.StatusBadRequest, "行业类型无效，请从电子半导体/纺织印染/生物医药/精细化工/食品酿造中选择")
		return
	}
	if req.AgreedDailyM3 <= 0 || req.StdCodLimit <= 0 || req.StdNh3Limit <= 0 || req.BaseFeeYuanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "协议日纳管量、COD限值、氨氮限值与基础费率均须大于 0")
		return
	}
	rec := T50IndDischargeContract{
		ContractCode:      t50WwtpDeepNextCode("IND-NG"),
		PlantID:           req.PlantID,
		EnterpriseName:    ent,
		IndustryType:      req.IndustryType,
		AgreedDailyM3:     t50WwtpDeepRound(req.AgreedDailyM3, 1),
		StdCodLimit:       t50WwtpDeepRound(req.StdCodLimit, 1),
		StdNh3Limit:       t50WwtpDeepRound(req.StdNh3Limit, 1),
		FeaturePollutants: t50WwtpDeepClip(req.FeaturePollutants, 255),
		BaseFeeYuanM3:     t50WwtpDeepRound(req.BaseFeeYuanM3, 2),
		ValveRemoteReady:  req.ValveRemoteReady,
		StaggerSchedule:   t50WwtpDeepClip(req.StaggerSchedule, 160),
		ContractStatus:    "active",
		ContactName:       t50WwtpDeepClip(req.ContactName, 64),
		Note:              t50WwtpDeepClip(req.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建工业纳管协议失败")
		return
	}
	t50WwtpDeepFillContract(&rec, t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t50WwtpDeepBillList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50IndSurchargeBill{}))
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("billStatus")); st != "" {
		q = q.Where("bill_status = ?", st)
	}
	if pm := strings.TrimSpace(c.Query("period")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	if cid := strings.TrimSpace(c.Query("contractId")); cid != "" {
		if v, err := strconv.ParseUint(cid, 10, 32); err == nil && v > 0 {
			q = q.Where("contract_id = ?", uint(v))
		}
	}
	if cut := strings.TrimSpace(c.Query("triggerCutoff")); cut == "1" || cut == "true" {
		q = q.Where("trigger_cutoff = ?", true)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("bill_code LIKE ? OR enterprise_name LIKE ? OR feature_factor_desc LIKE ?", like, like, like)
	}
	var list []T50IndSurchargeBill
	if err := q.Order("id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询工业超标惩罚计费账单失败")
		return
	}
	pids := make([]uint, 0, len(list))
	cids := make([]uint, 0, len(list))
	for _, r := range list {
		pids = append(pids, r.PlantID)
		cids = append(cids, r.ContractID)
	}
	pmap := t50WwtpDeepPlantMap(h.DB, pids)
	cmap := map[uint]T50IndDischargeContract{}
	if len(cids) > 0 {
		var cs []T50IndDischargeContract
		h.DB.Where("id IN ?", cids).Find(&cs)
		for _, ct := range cs {
			cmap[ct.ID] = ct
		}
	}
	for i := range list {
		t50WwtpDeepFillBill(&list[i], pmap, cmap)
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t50WwtpDeepBillDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var bill T50IndSurchargeBill
	if err := h.DB.First(&bill, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该工业废水超标加价账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问其他厂站工业超标惩罚账单")
		return
	}
	var ct T50IndDischargeContract
	hasCt := h.DB.First(&ct, bill.ContractID).Error == nil
	pmap := t50WwtpDeepPlantMap(h.DB, []uint{bill.PlantID})
	cmap := map[uint]T50IndDischargeContract{}
	if hasCt {
		t50WwtpDeepFillContract(&ct, pmap)
		cmap[ct.ID] = ct
	}
	t50WwtpDeepFillBill(&bill, pmap, cmap)

	stdCod, stdNh3 := bill.StdCodLimit, bill.StdNh3Limit
	if stdCod <= 0 {
		stdCod = 450
	}
	if stdNh3 <= 0 {
		stdNh3 = 40
	}
	calc := t50WwtpDeepCalcSurcharge(bill.ActualVolM3, bill.BasePriceYuan, stdCod, stdNh3, bill.MeasuredCodMgL, bill.MeasuredNh3MgL, bill.FeatureFactorHit)

	var wo *model.WorkOrder
	if bill.WorkOrderID > 0 {
		var w model.WorkOrder
		if err := h.DB.First(&w, bill.WorkOrderID).Error; err == nil {
			wo = &w
		}
	}
	var history []T50IndSurchargeBill
	h.DB.Where("contract_id = ?", bill.ContractID).Order("period_month DESC, id DESC").Limit(12).Find(&history)
	for i := range history {
		t50WwtpDeepFillBill(&history[i], pmap, cmap)
	}

	resp.OK(c, gin.H{
		"bill":        bill,
		"contract":    ct,
		"calculation": calc,
		"workOrder":   wo,
		"history":     history,
	})
}

func (h *H) t50WwtpDeepBillCalculate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		ContractID        uint    `json:"contractId"`
		PeriodMonth       string  `json:"periodMonth"`
		ActualVolM3       float64 `json:"actualVolM3"`
		MeasuredCodMgL    float64 `json:"measuredCodMgL"`
		MeasuredNh3MgL    float64 `json:"measuredNh3MgL"`
		FeatureFactorHit  bool    `json:"featureFactorHit"`
		FeatureFactorDesc string  `json:"featureFactorDesc"`
		Note              string  `json:"note"`
		DryRun            bool    `json:"dryRun"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "超标加价精算参数格式不正确")
		return
	}
	if req.ContractID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择关联的工业纳管协议企业")
		return
	}
	var ct T50IndDischargeContract
	if err := h.DB.First(&ct, req.ContractID).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到关联的工业纳管协议")
		return
	}
	if !bizHasPlant(sc, ct.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站的工业纳管协议")
		return
	}
	if req.ActualVolM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：实测纳管水量须大于 0 m³")
		return
	}
	if req.MeasuredCodMgL < 0 || req.MeasuredNh3MgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：实测 COD 与氨氮浓度不得为负数")
		return
	}
	if req.FeatureFactorHit && strings.TrimSpace(req.FeatureFactorDesc) == "" {
		resp.Fail(c, http.StatusBadRequest, "检出有毒/特征因子超标时，请填写检出因子及浓度说明")
		return
	}

	calc := t50WwtpDeepCalcSurcharge(req.ActualVolM3, ct.BaseFeeYuanM3, ct.StdCodLimit, ct.StdNh3Limit, req.MeasuredCodMgL, req.MeasuredNh3MgL, req.FeatureFactorHit)
	if req.DryRun {
		resp.OK(c, gin.H{
			"dryRun":      true,
			"contract":    ct,
			"calculation": calc,
		})
		return
	}

	period, ok := t50WwtpDeepParsePeriod(req.PeriodMonth)
	if !ok {
		period = bizNow().Format("2006-01")
	}
	actor := t50WwtpDeepActor(c)
	bill := T50IndSurchargeBill{
		BillCode:          t50WwtpDeepNextCode("SUR-" + strings.ReplaceAll(period, "-", "")),
		PlantID:           ct.PlantID,
		ContractID:        ct.ID,
		EnterpriseName:    ct.EnterpriseName,
		PeriodMonth:       period,
		ActualVolM3:       t50WwtpDeepRound(req.ActualVolM3, 1),
		MeasuredCodMgL:    t50WwtpDeepRound(req.MeasuredCodMgL, 1),
		MeasuredNh3MgL:    t50WwtpDeepRound(req.MeasuredNh3MgL, 2),
		FeatureFactorHit:  req.FeatureFactorHit,
		FeatureFactorDesc: t50WwtpDeepClip(req.FeatureFactorDesc, 255),
		BasePriceYuan:     ct.BaseFeeYuanM3,
		SurchargeFactor:   calc.SurchargeFactor,
		TriggerCutoff:     calc.TriggerCutoff,
		BaseFeeYuan:       calc.BaseFeeYuan,
		PenaltyFeeYuan:    calc.PenaltyFeeYuan,
		TotalFeeYuan:      calc.TotalFeeYuan,
		BillStatus:        "draft",
		CreatorName:       actor,
		Note:              t50WwtpDeepClip(req.Note, 512),
	}
	if err := h.DB.Create(&bill).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存工业废水超标加价账单失败")
		return
	}
	pmap := t50WwtpDeepPlantMap(h.DB, []uint{bill.PlantID})
	t50WwtpDeepFillBill(&bill, pmap, map[uint]T50IndDischargeContract{ct.ID: ct})
	resp.OK(c, gin.H{
		"dryRun":      false,
		"bill":        bill,
		"calculation": calc,
	})
}

func (h *H) t50WwtpDeepBillConfirm(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)

	var bill T50IndSurchargeBill
	if err := h.DB.First(&bill, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该工业超标加价账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审核其他厂站账单")
		return
	}
	if bill.BillStatus != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅待审核草稿状态账单允许执行确认")
		return
	}
	actor := t50WwtpDeepActor(c)
	if strings.TrimSpace(bill.CreatorName) != "" && bill.CreatorName == actor {
		resp.Fail(c, http.StatusBadRequest, "异人审核硬门禁：账单制单人与审核确认人不得为同一人")
		return
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		note := bill.Note
		if n := t50WwtpDeepClip(req.Note, 200); n != "" {
			if note != "" {
				note = t50WwtpDeepClip(note+"；审核意见："+n, 512)
			} else {
				note = t50WwtpDeepClip("审核意见："+n, 512)
			}
		}
		if err := tx.Model(&bill).Updates(map[string]any{
			"bill_status":   "confirmed",
			"reviewer_name": actor,
			"bill_note":     note,
		}).Error; err != nil {
			return err
		}
		if bill.SurchargeFactor > 1.0 {
			var ct T50IndDischargeContract
			if err := tx.First(&ct, bill.ContractID).Error; err == nil && ct.ContractStatus == "active" {
				if err := tx.Model(&ct).Update("contract_status", "warn_restricted").Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "审核确认工业超标账单失败")
		return
	}
	h.DB.First(&bill, id)
	var ct T50IndDischargeContract
	cmap := map[uint]T50IndDischargeContract{}
	if h.DB.First(&ct, bill.ContractID).Error == nil {
		cmap[ct.ID] = ct
	}
	t50WwtpDeepFillBill(&bill, t50WwtpDeepPlantMap(h.DB, []uint{bill.PlantID}), cmap)
	resp.OK(c, bill)
}

func (h *H) t50WwtpDeepBillEnforceCutoff(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var req struct {
		Reason   string `json:"reason"`
		Assignee string `json:"assignee"`
	}
	_ = c.ShouldBindJSON(&req)

	var bill T50IndSurchargeBill
	if err := h.DB.First(&bill, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该工业超标账单")
		return
	}
	if !bizHasPlant(sc, bill.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权对其他厂站执行远程截流关阀")
		return
	}
	if !bill.TriggerCutoff {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：当前账单未达到超标 >2.5倍或特征因子超标截流条件")
		return
	}
	if bill.CutoffExecuted {
		resp.Fail(c, http.StatusBadRequest, "该账单已执行过远程应急截流关阀，请勿重复操作")
		return
	}

	actor := t50WwtpDeepActor(c)
	assignee := t50WwtpDeepClip(req.Assignee, 64)
	if assignee == "" {
		assignee = "环保联查应急班组"
	}
	reason := t50WwtpDeepClip(req.Reason, 240)
	if reason == "" {
		reason = "超标倍数超过2.5倍或检出有毒特征因子，远程关阀保护生化系统并同步提请环保联合取证"
	}
	orgPath := h.bizPlantOrgPath(bill.PlantID)

	var createdWO model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var ct T50IndDischargeContract
		if err := tx.First(&ct, bill.ContractID).Error; err != nil {
			return err
		}
		if err := tx.Model(&ct).Update("contract_status", "valve_closed").Error; err != nil {
			return err
		}
		dueAt := bizNow().Add(4 * time.Hour)
		createdWO = model.WorkOrder{
			Code:     t50WwtpDeepWoCode(),
			PlantID:  bill.PlantID,
			OrgPath:  orgPath,
			Type:     "安全",
			Title:    t50WwtpDeepClip(fmt.Sprintf("工业纳管应急关阀与环保取证：%s（%s）", bill.EnterpriseName, bill.BillCode), 255),
			Content:  fmt.Sprintf("账单编号：%s（%s）\n纳管协议：%s\n排污企业：%s\n实测水量：%.1f m³，COD：%.1f mg/L（限值 %.1f），氨氮：%.2f mg/L（限值 %.1f）\n特征因子超标：%v（%s）\n惩罚倍率：%.2f 倍，超标加价罚金：%.2f 元\n截流指令原因：%s", bill.BillCode, bill.PeriodMonth, ct.ContractCode, bill.EnterpriseName, bill.ActualVolM3, bill.MeasuredCodMgL, ct.StdCodLimit, bill.MeasuredNh3MgL, ct.StdNh3Limit, bill.FeatureFactorHit, bill.FeatureFactorDesc, bill.SurchargeFactor, bill.PenaltyFeeYuan, reason),
			Priority: 1,
			Status:   "pending",
			Assignee: assignee,
			Creator:  actor,
			DueAt:    &dueAt,
		}
		if err := tx.Create(&createdWO).Error; err != nil {
			return err
		}
		note := bill.Note
		appendStr := "已远程关阀截流并联动工单 " + createdWO.Code + "：" + reason
		if note != "" {
			note = t50WwtpDeepClip(note+"；"+appendStr, 512)
		} else {
			note = t50WwtpDeepClip(appendStr, 512)
		}
		return tx.Model(&bill).Updates(map[string]any{
			"cutoff_executed": true,
			"work_order_id":   createdWO.ID,
			"work_order_code": createdWO.Code,
			"bill_status":     "cutoff_enforced",
			"reviewer_name":   actor,
			"bill_note":       note,
		}).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "事务执行应急截流关阀与环保取证派单失败："+err.Error())
		return
	}
	h.DB.First(&bill, id)
	var ct T50IndDischargeContract
	cmap := map[uint]T50IndDischargeContract{}
	if h.DB.First(&ct, bill.ContractID).Error == nil {
		cmap[ct.ID] = ct
	}
	t50WwtpDeepFillBill(&bill, t50WwtpDeepPlantMap(h.DB, []uint{bill.PlantID}), cmap)
	resp.OK(c, gin.H{
		"bill":      bill,
		"contract":  ct,
		"workOrder": createdWO,
	})
}

// ---------------------------------------------------------------- 二、MBR / UF / RO 膜系统全生命周期与 CIP

func (h *H) t50WwtpDeepMembraneList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50MembraneTrain{}))
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("processStage")); st != "" {
		q = q.Where("process_stage = ?", st)
	}
	if hs := strings.TrimSpace(c.Query("healthStatus")); hs != "" {
		q = q.Where("health_status = ?", hs)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("train_code LIKE ? OR membrane_brand LIKE ? OR train_note LIKE ?", like, like, like)
	}
	var list []T50MembraneTrain
	if err := q.Order("decay_rate_pct DESC, id ASC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询膜组寿命预测台账失败")
		return
	}
	pids := make([]uint, 0, len(list))
	tids := make([]uint, 0, len(list))
	for _, tr := range list {
		pids = append(pids, tr.PlantID)
		tids = append(tids, tr.ID)
	}
	pm := t50WwtpDeepPlantMap(h.DB, pids)

	cipMap := map[uint][]T50MembraneCipLog{}
	if len(tids) > 0 {
		var cips []T50MembraneCipLog
		h.DB.Where("train_id IN ?", tids).Order("clean_date DESC, id DESC").Find(&cips)
		for _, cp := range cips {
			cipMap[cp.TrainID] = append(cipMap[cp.TrainID], cp)
		}
	}
	for i := range list {
		t50WwtpDeepFillTrain(&list[i], pm)
		cs := cipMap[list[i].ID]
		list[i].CipCount = len(cs)
		if len(cs) > 0 {
			var s float64
			for _, cp := range cs {
				s += cp.RecoveryRatePct
			}
			list[i].AvgRecoveryPct = t50WwtpDeepRound(s/float64(len(cs)), 1)
			list[i].LastRecoveryPct = cs[0].RecoveryRatePct
		}
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t50WwtpDeepMembraneDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var tr T50MembraneTrain
	if err := h.DB.First(&tr, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该膜组运行台账")
		return
	}
	if !bizHasPlant(sc, tr.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问其他厂站膜组运行数据")
		return
	}
	pm := t50WwtpDeepPlantMap(h.DB, []uint{tr.PlantID})
	t50WwtpDeepFillTrain(&tr, pm)

	var cips []T50MembraneCipLog
	h.DB.Where("train_id = ?", tr.ID).Order("clean_date ASC, id ASC").Find(&cips)
	for i := range cips {
		t50WwtpDeepFillCip(&cips[i], pm)
	}
	tr.CipCount = len(cips)
	var sumRec, totalChemCost float64
	lowRecCount := 0
	trend := make([]map[string]any, 0, len(cips)*2+1)
	for _, cp := range cips {
		sumRec += cp.RecoveryRatePct
		totalChemCost += cp.ChemCostYuan
		if cp.RecoveryRatePct < 30.0 {
			lowRecCount++
		}
		trend = append(trend, map[string]any{
			"label":       cp.CleanDate + " 洗前",
			"tmpKpa":      cp.TmpBeforeKpa,
			"permLmhBar":  cp.PermBefore,
			"recoveryPct": nil,
		})
		trend = append(trend, map[string]any{
			"label":       cp.CleanDate + " 洗后",
			"tmpKpa":      cp.TmpAfterKpa,
			"permLmhBar":  cp.PermAfter,
			"recoveryPct": cp.RecoveryRatePct,
		})
	}
	trend = append(trend, map[string]any{
		"label":       "当前在线",
		"tmpKpa":      tr.CurrentTmpKpa,
		"permLmhBar":  tr.CurrentPermLmhBar,
		"recoveryPct": nil,
	})
	if len(cips) > 0 {
		tr.AvgRecoveryPct = t50WwtpDeepRound(sumRec/float64(len(cips)), 1)
		tr.LastRecoveryPct = cips[len(cips)-1].RecoveryRatePct
	}

	budgetAdvice := "当前膜丝透水衰减受控，按既定 EFM/CIP 周期开展维护性化学清洗。"
	if tr.HealthStatus == "replace_warn" || lowRecCount > 0 {
		budgetAdvice = fmt.Sprintf("预警：比通量衰减率已达 %.1f%%（预估剩余寿命 %.1f 个月），建议启动 %.0f 万元整组换膜资本化立项审批！", tr.DecayRatePct, tr.RemainingLifeMonths, tr.ReplacementCostWan)
	} else if tr.HealthStatus == "need_cip" {
		budgetAdvice = "跨膜压差或衰减率已触及恢复性清洗红线，建议 7 日内安排离线 CIP 酸碱浸泡清洗。"
	}

	resp.OK(c, gin.H{
		"train":         tr,
		"cipLogs":       cips,
		"trendSeries":   trend,
		"totalChemCost": t50WwtpDeepRound(totalChemCost, 2),
		"lowRecCount":   lowRecCount,
		"budgetAdvice":  budgetAdvice,
	})
}

// t50WwtpDeepMembranePrefillIot 从 iot_point_latest 安全查询该厂最新压力/流量相关点位，预填清洗前 TMP 与比通量。
func (h *H) t50WwtpDeepMembranePrefillIot(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var tr T50MembraneTrain
	if err := h.DB.First(&tr, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该膜组运行台账")
		return
	}
	if !bizHasPlant(sc, tr.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问其他厂站膜组运行数据")
		return
	}

	tmpBefore := t50WwtpDeepRound(tr.CurrentTmpKpa, 2)
	permBefore := t50WwtpDeepRound(tr.CurrentPermLmhBar, 2)
	tmpSrc, tmpCode, tmpNote := "default", "", "未匹配到膜组 TMP/压力实时测点，沿用膜组当前运行值"
	permSrc, permCode, permNote := "default", "", "未匹配到比通量/膜通量实时测点，沿用膜组当前运行值"
	recvTSMap := map[string]string{}

	if h.DB.Migrator().HasTable("iot_point_latest") {
		type iotRow struct {
			PointCode string     `gorm:"column:point_code"`
			Value     *float64   `gorm:"column:value"`
			RecvTS    *time.Time `gorm:"column:recv_ts"`
		}
		var rows []iotRow
		if h.DB.Raw("SELECT point_code, value, recv_ts FROM iot_point_latest WHERE plant_id = ? AND value IS NOT NULL ORDER BY recv_ts DESC", tr.PlantID).Scan(&rows).Error == nil {
			for _, r := range rows {
				if r.Value == nil || *r.Value <= 0 {
					continue
				}
				code := strings.ToLower(strings.TrimSpace(r.PointCode))
				tsStr := ""
				if r.RecvTS != nil {
					tsStr = r.RecvTS.In(bizLoc).Format("2006-01-02 15:04:05")
				}
				if tmpSrc == "default" && strings.Contains(code, "tmp") {
					tmpBefore = t50WwtpDeepRound(*r.Value, 2)
					tmpSrc = "measured"
					tmpCode = r.PointCode
					tmpNote = fmt.Sprintf("来自 iot_point_latest.%s 实测 TMP", r.PointCode)
					recvTSMap["tmpBeforeKpa"] = tsStr
				} else if tmpSrc == "default" && (strings.Contains(code, "press") || strings.Contains(code, "kpa")) {
					v := *r.Value
					if v > 0 && v < 1.5 {
						tmpBefore = t50WwtpDeepRound(v*100.0, 2)
						tmpSrc = "derived"
						tmpCode = r.PointCode
						tmpNote = fmt.Sprintf("由 iot_point_latest.%s（%.3f bar）折算 kPa", r.PointCode, v)
					} else {
						tmpBefore = t50WwtpDeepRound(v, 2)
						tmpSrc = "measured"
						tmpCode = r.PointCode
						tmpNote = fmt.Sprintf("来自 iot_point_latest.%s 实测压力", r.PointCode)
					}
					recvTSMap["tmpBeforeKpa"] = tsStr
				}
				if permSrc == "default" && (strings.Contains(code, "perm") || strings.Contains(code, "flux")) {
					permBefore = t50WwtpDeepRound(*r.Value, 2)
					permSrc = "measured"
					permCode = r.PointCode
					permNote = fmt.Sprintf("来自 iot_point_latest.%s 实测比通量/膜通量", r.PointCode)
					recvTSMap["permBeforeLmhBar"] = tsStr
				} else if permSrc == "default" && (strings.Contains(code, "flow") || strings.Contains(code, "inflow")) && tr.TotalAreaM2 > 0 && tmpBefore > 0 {
					// 流量(m³/h 或 m³/d)仅做参考说明，不盲目覆盖合理比通量；若膜组当前比通量<=0则折算
					if permBefore <= 0 {
						flux := (*r.Value * 1000.0 / 24.0) / tr.TotalAreaM2
						permBefore = t50WwtpDeepRound(flux/(tmpBefore/100.0), 2)
						permSrc = "derived"
						permCode = r.PointCode
						permNote = fmt.Sprintf("由 iot_point_latest.%s 流量与膜面积 %.0f m² 折算", r.PointCode, tr.TotalAreaM2)
						recvTSMap["permBeforeLmhBar"] = tsStr
					} else {
						permCode = r.PointCode
						permNote = fmt.Sprintf("检测到流量测点 %s=%.2f，沿用膜组当前比通量 %.2f LMH/bar", r.PointCode, *r.Value, permBefore)
						recvTSMap["permBeforeLmhBar"] = tsStr
					}
				}
			}
		}
	}

	sources := []gin.H{
		{"field": "tmpBeforeKpa", "value": tmpBefore, "source": tmpSrc, "pointCode": tmpCode, "recvTs": recvTSMap["tmpBeforeKpa"], "note": tmpNote},
		{"field": "permBeforeLmhBar", "value": permBefore, "source": permSrc, "pointCode": permCode, "recvTs": recvTSMap["permBeforeLmhBar"], "note": permNote},
	}

	resp.OK(c, gin.H{
		"trainId":          tr.ID,
		"trainCode":        tr.TrainCode,
		"plantId":          tr.PlantID,
		"tmpBeforeKpa":     tmpBefore,
		"permBeforeLmhBar": permBefore,
		"sources":          sources,
	})
}

func (h *H) t50WwtpDeepMembraneCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID            uint    `json:"plantId"`
		TrainCode          string  `json:"trainCode"`
		ProcessStage       string  `json:"processStage"`
		MembraneBrand      string  `json:"membraneBrand"`
		ModuleCount        int     `json:"moduleCount"`
		TotalAreaM2        float64 `json:"totalAreaM2"`
		InstallDate        string  `json:"installDate"`
		DesignLifeYears    float64 `json:"designLifeYears"`
		ReplacementCostWan float64 `json:"replacementCostWan"`
		CurrentFluxLmh     float64 `json:"currentFluxLmh"`
		CurrentTmpKpa      float64 `json:"currentTmpKpa"`
		BasePermLmhBar     float64 `json:"basePermLmhBar"`
		CurrentPermLmhBar  float64 `json:"currentPermLmhBar"`
		Note               string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "膜组台账参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新增膜组台账")
		return
	}
	if _, ok := t50WwtpDeepStageName[req.ProcessStage]; !ok {
		resp.Fail(c, http.StatusBadRequest, "工艺段无效，请选择 mbr_bio/uf_reclaimed/ro_industrial")
		return
	}
	if req.ModuleCount <= 0 || req.TotalAreaM2 <= 0 || req.BasePermLmhBar <= 0 || req.CurrentPermLmhBar <= 0 || req.CurrentTmpKpa <= 0 {
		resp.Fail(c, http.StatusBadRequest, "膜组件支数、膜面积、出厂基准/当前比通量及当前TMP须大于 0")
		return
	}
	code := t50WwtpDeepClip(req.TrainCode, 48)
	if code == "" {
		code = t50WwtpDeepNextCode("MEM")
	}
	installDate := strings.TrimSpace(req.InstallDate)
	if _, s, ok := t50WwtpDeepParseDate(installDate); ok {
		installDate = s
	} else {
		installDate = bizNow().AddDate(-1, 0, 0).Format("2006-01-02")
	}
	lifeY := req.DesignLifeYears
	if lifeY <= 0 {
		lifeY = 6.0
	}
	decay, rem, health := t50WwtpDeepCalcMembraneHealth(req.ProcessStage, installDate, lifeY, req.BasePermLmhBar, req.CurrentPermLmhBar, req.CurrentTmpKpa, bizNow())

	rec := T50MembraneTrain{
		TrainCode:           code,
		PlantID:             req.PlantID,
		ProcessStage:        req.ProcessStage,
		MembraneBrand:       t50WwtpDeepClip(req.MembraneBrand, 128),
		ModuleCount:         req.ModuleCount,
		TotalAreaM2:         t50WwtpDeepRound(req.TotalAreaM2, 1),
		InstallDate:         installDate,
		DesignLifeYears:     lifeY,
		ReplacementCostWan:  t50WwtpDeepRound(req.ReplacementCostWan, 2),
		CurrentFluxLmh:      t50WwtpDeepRound(req.CurrentFluxLmh, 2),
		CurrentTmpKpa:       t50WwtpDeepRound(req.CurrentTmpKpa, 1),
		BasePermLmhBar:      t50WwtpDeepRound(req.BasePermLmhBar, 1),
		CurrentPermLmhBar:   t50WwtpDeepRound(req.CurrentPermLmhBar, 1),
		DecayRatePct:        decay,
		RemainingLifeMonths: rem,
		LastCipDate:         bizToday(),
		NextCipDueDate:      bizNow().AddDate(0, 1, 0).Format("2006-01-02"),
		HealthStatus:        health,
		Note:                t50WwtpDeepClip(req.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建膜组台账失败（请检查编号是否重复）")
		return
	}
	t50WwtpDeepFillTrain(&rec, t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t50WwtpDeepMembraneCipCreate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var req struct {
		CleanMode     string  `json:"cleanMode"`
		CleanDate     string  `json:"cleanDate"`
		NaoclConcMgL  float64 `json:"naoclConcMgL"`
		CitricConcMgL float64 `json:"citricConcMgL"`
		SoakHours     float64 `json:"soakHours"`
		TmpBeforeKpa  float64 `json:"tmpBeforeKpa"`
		TmpAfterKpa   float64 `json:"tmpAfterKpa"`
		PermBefore    float64 `json:"permBefore"`
		PermAfter     float64 `json:"permAfter"`
		ChemCostYuan  float64 `json:"chemCostYuan"`
		Conclusion    string  `json:"conclusion"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "化学清洗参数格式不正确")
		return
	}
	var tr T50MembraneTrain
	if err := h.DB.First(&tr, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到关联膜组")
		return
	}
	if !bizHasPlant(sc, tr.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记其他厂站膜组化学清洗记录")
		return
	}
	if _, ok := t50WwtpDeepCleanModeName[req.CleanMode]; !ok {
		resp.Fail(c, http.StatusBadRequest, "清洗模式无效，请选择 efm_online 或 cip_offline")
		return
	}
	if req.TmpBeforeKpa <= 0 || req.TmpAfterKpa <= 0 || req.PermBefore <= 0 || req.PermAfter <= 0 || req.SoakHours < 0 || req.ChemCostYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "清洗前后 TMP 与比通量须大于 0，浸泡时长与药剂费用不得为负")
		return
	}
	cleanDate := strings.TrimSpace(req.CleanDate)
	if _, s, ok := t50WwtpDeepParseDate(cleanDate); ok {
		cleanDate = s
	} else {
		cleanDate = bizToday()
	}

	recoveryPct := t50WwtpDeepCalcCipRecovery(tr.BasePermLmhBar, req.PermBefore, req.PermAfter)
	conclusion := strings.TrimSpace(req.Conclusion)
	if recoveryPct < 30.0 {
		warnText := "化学清洗不可逆污染严重，建议列入换膜资本化计划"
		if !strings.Contains(conclusion, "不可逆污染") {
			if conclusion == "" {
				conclusion = warnText
			} else {
				conclusion = warnText + "；" + conclusion
			}
		}
	} else if conclusion == "" {
		conclusion = fmt.Sprintf("本次清洗通量恢复率 %.1f%%，跨膜压差由 %.1f kPa 降至 %.1f kPa，膜面透水性恢复良好。", recoveryPct, req.TmpBeforeKpa, req.TmpAfterKpa)
	}

	nextDays := 15
	if req.CleanMode == "cip_offline" {
		nextDays = 60
	}
	refTime, _, ok := t50WwtpDeepParseDate(cleanDate)
	if !ok {
		refTime = bizNow()
	}
	nextDue := refTime.AddDate(0, 0, nextDays).Format("2006-01-02")

	newDecay, newRem, newHealth := t50WwtpDeepCalcMembraneHealth(tr.ProcessStage, tr.InstallDate, tr.DesignLifeYears, tr.BasePermLmhBar, req.PermAfter, req.TmpAfterKpa, bizNow())
	if recoveryPct < 30.0 && newDecay > 35.0 {
		newHealth = "replace_warn"
	}

	cipLog := T50MembraneCipLog{
		CipCode:         t50WwtpDeepNextCode("CIP"),
		PlantID:         tr.PlantID,
		TrainID:         tr.ID,
		TrainCode:       tr.TrainCode,
		CleanMode:       req.CleanMode,
		CleanDate:       cleanDate,
		NaoclConcMgL:    t50WwtpDeepRound(req.NaoclConcMgL, 1),
		CitricConcMgL:   t50WwtpDeepRound(req.CitricConcMgL, 1),
		SoakHours:       t50WwtpDeepRound(req.SoakHours, 1),
		TmpBeforeKpa:    t50WwtpDeepRound(req.TmpBeforeKpa, 1),
		TmpAfterKpa:     t50WwtpDeepRound(req.TmpAfterKpa, 1),
		PermBefore:      t50WwtpDeepRound(req.PermBefore, 1),
		PermAfter:       t50WwtpDeepRound(req.PermAfter, 1),
		RecoveryRatePct: recoveryPct,
		ChemCostYuan:    t50WwtpDeepRound(req.ChemCostYuan, 2),
		OperatorName:    t50WwtpDeepActor(c),
		Conclusion:      t50WwtpDeepClip(conclusion, 512),
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&cipLog).Error; err != nil {
			return err
		}
		return tx.Model(&tr).Updates(map[string]any{
			"current_tmp_kpa":       t50WwtpDeepRound(req.TmpAfterKpa, 1),
			"current_perm_lmh_bar":  t50WwtpDeepRound(req.PermAfter, 1),
			"decay_rate_pct":        newDecay,
			"remaining_life_months": newRem,
			"last_cip_date":         cleanDate,
			"next_cip_due_date":     nextDue,
			"health_status":         newHealth,
		}).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "事务登记化学清洗并更新膜组主表失败")
		return
	}
	h.DB.First(&tr, tr.ID)
	pm := t50WwtpDeepPlantMap(h.DB, []uint{tr.PlantID})
	t50WwtpDeepFillCip(&cipLog, pm)
	t50WwtpDeepFillTrain(&tr, pm)
	resp.OK(c, gin.H{
		"cipLog": cipLog,
		"train":  tr,
	})
}

// ---------------------------------------------------------------- 三、污泥干基质量守恒与资源化全链结算

func (h *H) t50WwtpDeepSludgeList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50WwtpDeepScopePlantFilter(c, sc, h.DB.Model(&T50SludgeDisposal{}))
	if !ok {
		return
	}
	if rt := strings.TrimSpace(c.Query("disposalRoute")); rt != "" {
		q = q.Where("disposal_route = ?", rt)
	}
	if st := strings.TrimSpace(c.Query("batchStatus")); st != "" {
		q = q.Where("batch_status = ?", st)
	}
	if pm := strings.TrimSpace(c.Query("period")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("batch_code LIKE ? OR receiver_org LIKE ? OR lab_cert_no LIKE ?", like, like, like)
	}
	var list []T50SludgeDisposal
	if err := q.Order("period_month DESC, id DESC").Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询污泥干基资源化结算台账失败")
		return
	}
	pids := make([]uint, 0, len(list))
	for _, r := range list {
		pids = append(pids, r.PlantID)
	}
	pm := t50WwtpDeepPlantMap(h.DB, pids)
	for i := range list {
		t50WwtpDeepFillSludge(&list[i], pm)
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t50WwtpDeepSludgeDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var rec T50SludgeDisposal
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该污泥干基资源化批次")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问其他厂站污泥干基结算数据")
		return
	}
	pm := t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID})
	t50WwtpDeepFillSludge(&rec, pm)

	dryLossT := t50WwtpDeepRound(rec.DrySolidsInT-rec.DrySolidsOutT, 2)
	waterRemovedT := t50WwtpDeepRound(rec.WetWeightInT-rec.WetWeightOutT, 2)
	settleFormula := fmt.Sprintf("进泥绝干量 = %.2f t × (1 - %.1f%%) = %.2f t；外运绝干量 = %.2f t × (1 - %.1f%%) = %.2f t；干基偏差率 = |%.2f - %.2f| / %.2f × 100%% = %.2f%%；结算额 = %.2f t × %.2f 元/t ÷ 10000 = %.2f 万元",
		rec.WetWeightInT, rec.MoistureInPct, rec.DrySolidsInT,
		rec.WetWeightOutT, rec.MoistureOutPct, rec.DrySolidsOutT,
		rec.DrySolidsInT, rec.DrySolidsOutT, rec.DrySolidsInT, rec.DryMassDiffPct,
		rec.DrySolidsOutT, rec.UnitPriceDryYuanT, rec.SettlementWan)

	var linkedManifests []T41SludgeManifest
	if strings.TrimSpace(rec.ManifestCodesJson) != "" && h.DB.Migrator().HasTable(&T41SludgeManifest{}) {
		var codes []string
		if json.Unmarshal([]byte(rec.ManifestCodesJson), &codes) == nil && len(codes) > 0 {
			h.DB.Where("manifest_no IN ?", codes).Order("id ASC").Find(&linkedManifests)
		}
	}
	if linkedManifests == nil {
		linkedManifests = []T41SludgeManifest{}
	}

	resp.OK(c, gin.H{
		"batch": rec,
		"balance": gin.H{
			"dryLossT":        dryLossT,
			"waterRemovedT":   waterRemovedT,
			"massVerdict":     map[bool]string{true: "严重失衡（>8% 禁直接结算）", false: map[bool]string{true: "偏差偏高（>5% 预警复核）", false: "干基质量守恒合规（≤5%）"}[rec.DryMassDiffPct > 5.0]}[rec.DryMassDiffPct > 8.0],
			"settleFormula":   settleFormula,
			"compostEligible": rec.HeavyMetalPass,
			"standardRef":     t50WwtpDeepRouteStd[rec.DisposalRoute],
		},
		"linkedManifests": linkedManifests,
	})
}

// t50WwtpDeepSludgeSyncFromManifests 汇总指定厂站月份的污泥五联单，折算生成干基资源化结算批次。
func (h *H) t50WwtpDeepSludgeSyncFromManifests(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID           uint    `json:"plantId"`
		PeriodMonth       string  `json:"periodMonth"`
		DisposalRoute     string  `json:"disposalRoute"`
		MoistureInPct     float64 `json:"moistureInPct"`
		MoistureOutPct    float64 `json:"moistureOutPct"`
		UnitPriceDryYuanT float64 `json:"unitPriceDryYuanT"`
		HeatValueKcalKg   float64 `json:"heatValueKcalKg"`
		HeavyMetalPass    bool    `json:"heavyMetalPass"`
		LabCertNo         string  `json:"labCertNo"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "五联单汇总参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站汇总生成污泥干基批次")
		return
	}
	period, ok := t50WwtpDeepParsePeriod(req.PeriodMonth)
	if !ok {
		period = bizNow().Format("2006-01")
	}
	route := strings.TrimSpace(req.DisposalRoute)
	if route == "" {
		route = "incineration"
	}
	if _, ok := t50WwtpDeepRouteName[route]; !ok {
		resp.Fail(c, http.StatusBadRequest, "资源化路线无效，请选择 incineration/brick_building/compost_soil/cement_kiln")
		return
	}
	moistIn := req.MoistureInPct
	if moistIn <= 0 {
		moistIn = 80.0
	}
	moistOut := req.MoistureOutPct
	if moistOut <= 0 {
		moistOut = 45.0
	}
	if moistIn <= 0 || moistIn >= 100 || moistOut <= 0 || moistOut >= 100 || moistIn <= moistOut {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：进泥含水率须大于出厂含水率且均位于 (0%, 100%) 区间内")
		return
	}
	unitPrice := req.UnitPriceDryYuanT
	if unitPrice <= 0 {
		unitPrice = 1050.0
	}
	if !req.HeavyMetalPass && route == "compost_soil" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：GB 4284 / CJ/T 309 重金属检测不合格，严禁用于好氧发酵园林用土")
		return
	}
	if !h.DB.Migrator().HasTable(&T41SludgeManifest{}) {
		resp.Fail(c, http.StatusBadRequest, "五联单台账表不存在，无法执行跨表汇总")
		return
	}

	var allManifests []T41SludgeManifest
	h.DB.Where("plant_id = ?", req.PlantID).Order("id ASC").Find(&allManifests)
	matched := make([]T41SludgeManifest, 0)
	codes := make([]string, 0)
	destSeen := map[string]bool{}
	destUnits := make([]string, 0)
	var totalOutNetKg float64

	for _, m := range allManifests {
		ts := m.CreatedAt
		if m.OutAt != nil {
			ts = *m.OutAt
		}
		if ts.In(bizLoc).Format("2006-01") != period {
			continue
		}
		matched = append(matched, m)
		if strings.TrimSpace(m.ManifestNo) != "" {
			codes = append(codes, strings.TrimSpace(m.ManifestNo))
		}
		totalOutNetKg += m.OutNetWeightKg
		du := strings.TrimSpace(m.DestUnit)
		if du != "" && !destSeen[du] {
			destSeen[du] = true
			destUnits = append(destUnits, du)
		}
	}
	if len(matched) == 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("厂站 %d 在 %s 无匹配的污泥五联单记录", req.PlantID, period))
		return
	}
	wetOutT := totalOutNetKg / 1000.0
	if wetOutT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "汇总五联单出厂净重必须大于 0 t")
		return
	}
	drySolidsRef := wetOutT * (1.0 - moistOut/100.0)
	wetInT := drySolidsRef / (1.0 - moistIn/100.0)

	receiverOrg := "五联单汇总接收单位"
	if len(destUnits) > 0 {
		receiverOrg = t50WwtpDeepClip(strings.Join(destUnits, " / "), 160)
	}
	codesRaw, _ := json.Marshal(codes)

	dryIn, dryOut, diffPct, settleWan, carbon, _ := t50WwtpDeepCalcSludgeMetrics(
		route, wetInT, moistIn, wetOutT, moistOut, req.HeatValueKcalKg, unitPrice,
	)
	status := "draft"
	if req.HeavyMetalPass && strings.TrimSpace(req.LabCertNo) != "" && diffPct <= 5.0 {
		status = "lab_checked"
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		note = fmt.Sprintf("由 %s 共 %d 张污泥五联单自动汇总生成（出厂净重 %.2f t）", period, len(matched), wetOutT)
	}

	rec := T50SludgeDisposal{
		BatchCode:         t50WwtpDeepNextCode("SLR-" + strings.ReplaceAll(period, "-", "")),
		PlantID:           req.PlantID,
		PeriodMonth:       period,
		DisposalRoute:     route,
		ReceiverOrg:       receiverOrg,
		WetWeightInT:      t50WwtpDeepRound(wetInT, 2),
		MoistureInPct:     t50WwtpDeepRound(moistIn, 2),
		WetWeightOutT:     t50WwtpDeepRound(wetOutT, 2),
		MoistureOutPct:    t50WwtpDeepRound(moistOut, 2),
		DrySolidsInT:      dryIn,
		DrySolidsOutT:     dryOut,
		DryMassDiffPct:    diffPct,
		HeatValueKcalKg:   t50WwtpDeepRound(req.HeatValueKcalKg, 1),
		HeavyMetalPass:    req.HeavyMetalPass,
		LabCertNo:         t50WwtpDeepClip(req.LabCertNo, 64),
		UnitPriceDryYuanT: t50WwtpDeepRound(unitPrice, 2),
		SettlementWan:     settleWan,
		CarbonOffsetTco2e: carbon,
		BatchStatus:       status,
		ManifestCodesJson: string(codesRaw),
		ManifestCount:     len(matched),
		Note:              t50WwtpDeepClip(note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "五联单汇总写入干基结算批次失败："+err.Error())
		return
	}
	t50WwtpDeepFillSludge(&rec, t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, gin.H{"batch": rec, "linkedManifests": matched})
}

func (h *H) t50WwtpDeepSludgeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID           uint    `json:"plantId"`
		PeriodMonth       string  `json:"periodMonth"`
		DisposalRoute     string  `json:"disposalRoute"`
		ReceiverOrg       string  `json:"receiverOrg"`
		WetWeightInT      float64 `json:"wetWeightInT"`
		MoistureInPct     float64 `json:"moistureInPct"`
		WetWeightOutT     float64 `json:"wetWeightOutT"`
		MoistureOutPct    float64 `json:"moistureOutPct"`
		HeatValueKcalKg   float64 `json:"heatValueKcalKg"`
		HeavyMetalPass    bool    `json:"heavyMetalPass"`
		LabCertNo         string  `json:"labCertNo"`
		UnitPriceDryYuanT float64 `json:"unitPriceDryYuanT"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "污泥干基批次参数格式不正确")
		return
	}
	if req.PlantID == 0 || !bizHasPlant(sc, req.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站登记污泥资源化批次")
		return
	}
	if _, ok := t50WwtpDeepRouteName[req.DisposalRoute]; !ok {
		resp.Fail(c, http.StatusBadRequest, "资源化路线无效，请选择 incineration/brick_building/compost_soil/cement_kiln")
		return
	}
	if req.WetWeightInT <= 0 || req.WetWeightOutT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：干化前湿泥量与出厂泥量均须大于 0 t")
		return
	}
	if req.MoistureInPct <= 0 || req.MoistureInPct >= 100 || req.MoistureOutPct <= 0 || req.MoistureOutPct >= 100 {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：含水率须在 (0%, 100%) 区间内")
		return
	}
	if req.MoistureInPct <= req.MoistureOutPct {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：干化后出厂含水率未低于进泥含水率，请核查脱水/干化工序数据")
		return
	}
	if !req.HeavyMetalPass && req.DisposalRoute == "compost_soil" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：GB 4284 / CJ/T 309 重金属检测不合格，严禁用于好氧发酵园林用土（土地利用）")
		return
	}
	if req.UnitPriceDryYuanT <= 0 {
		resp.Fail(c, http.StatusBadRequest, "绝干泥吨单价须大于 0 元/t")
		return
	}
	recv := t50WwtpDeepClip(req.ReceiverOrg, 160)
	if recv == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写污泥处置接收单位名称")
		return
	}
	period, ok := t50WwtpDeepParsePeriod(req.PeriodMonth)
	if !ok {
		period = bizNow().Format("2006-01")
	}

	dryIn, dryOut, diffPct, settleWan, carbon, _ := t50WwtpDeepCalcSludgeMetrics(
		req.DisposalRoute, req.WetWeightInT, req.MoistureInPct, req.WetWeightOutT, req.MoistureOutPct, req.HeatValueKcalKg, req.UnitPriceDryYuanT,
	)
	status := "draft"
	if req.HeavyMetalPass && strings.TrimSpace(req.LabCertNo) != "" && diffPct <= 5.0 {
		status = "lab_checked"
	}

	rec := T50SludgeDisposal{
		BatchCode:         t50WwtpDeepNextCode("SLR-" + strings.ReplaceAll(period, "-", "")),
		PlantID:           req.PlantID,
		PeriodMonth:       period,
		DisposalRoute:     req.DisposalRoute,
		ReceiverOrg:       recv,
		WetWeightInT:      t50WwtpDeepRound(req.WetWeightInT, 2),
		MoistureInPct:     t50WwtpDeepRound(req.MoistureInPct, 2),
		WetWeightOutT:     t50WwtpDeepRound(req.WetWeightOutT, 2),
		MoistureOutPct:    t50WwtpDeepRound(req.MoistureOutPct, 2),
		DrySolidsInT:      dryIn,
		DrySolidsOutT:     dryOut,
		DryMassDiffPct:    diffPct,
		HeatValueKcalKg:   t50WwtpDeepRound(req.HeatValueKcalKg, 1),
		HeavyMetalPass:    req.HeavyMetalPass,
		LabCertNo:         t50WwtpDeepClip(req.LabCertNo, 64),
		UnitPriceDryYuanT: t50WwtpDeepRound(req.UnitPriceDryYuanT, 2),
		SettlementWan:     settleWan,
		CarbonOffsetTco2e: carbon,
		BatchStatus:       status,
		Note:              t50WwtpDeepClip(req.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建污泥干基资源化批次失败")
		return
	}
	t50WwtpDeepFillSludge(&rec, t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t50WwtpDeepSludgeSettle(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50WwtpDeepID(c)
	if !ok {
		return
	}
	var req struct {
		Dispute bool   `json:"dispute"`
		Note    string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)

	var rec T50SludgeDisposal
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该污泥干基资源化批次")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权结算其他厂站污泥干基批次")
		return
	}
	if rec.BatchStatus == "settled" {
		resp.Fail(c, http.StatusBadRequest, "该批次已完成干基结算锁账，请勿重复操作")
		return
	}
	if !rec.HeavyMetalPass && rec.DisposalRoute == "compost_soil" {
		resp.Fail(c, http.StatusBadRequest, "硬门禁拦截：GB 4284 重金属不合格批次严禁用于好氧堆肥土地利用结算")
		return
	}

	actor := t50WwtpDeepActor(c)
	note := strings.TrimSpace(req.Note)
	newStatus := "settled"

	if rec.DryMassDiffPct > 8.0 {
		if !req.Dispute || note == "" {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("硬门禁拦截：干基质量守恒偏差率高达 %.2f%%（>8.0%% 红线），存在偷排或虚报重量嫌疑，严禁直接结算！如确需留痕请填写核查结论转争议处理。", rec.DryMassDiffPct))
			return
		}
		newStatus = "disputed"
	} else if req.Dispute {
		if note == "" {
			resp.Fail(c, http.StatusBadRequest, "转争议挂账时必须填写核查说明")
			return
		}
		newStatus = "disputed"
	}

	finalNote := rec.Note
	if note != "" {
		prefix := "结算核验："
		if newStatus == "disputed" {
			prefix = "偏差核查结论（争议挂账）："
		}
		if finalNote != "" {
			finalNote = t50WwtpDeepClip(finalNote+"；"+prefix+note, 512)
		} else {
			finalNote = t50WwtpDeepClip(prefix+note, 512)
		}
	}

	if err := h.DB.Model(&rec).Updates(map[string]any{
		"batch_status": newStatus,
		"auditor_name": actor,
		"batch_note":   finalNote,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新污泥干基批次结算状态失败")
		return
	}
	h.DB.First(&rec, id)
	t50WwtpDeepFillSludge(&rec, t50WwtpDeepPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 幂等丰满种子初始化（严格空库守卫）

// PolishT50WwtpDeepDemoData 按唯一业务编码幂等初始化工业纳管协议、超标惩罚账单、膜组及 CIP 清洗、污泥干基结算数据。
// 严格空库守卫：db 为 nil、无 plants 表或 plants 为 0 行时直接返回 nil，绝不执行 AutoMigrate 或写数。
func PolishT50WwtpDeepDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id ASC").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := db.AutoMigrate(
		&T50IndDischargeContract{},
		&T50IndSurchargeBill{},
		&T50MembraneTrain{},
		&T50MembraneCipLog{},
		&T50SludgeDisposal{},
	); err != nil {
		return err
	}

	pAt := func(i int) model.Plant { return plants[i%len(plants)] }
	now := bizNow()
	curPeriod := now.Format("2006-01")
	prevPeriod := now.AddDate(0, -1, 0).Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 工业企业纳管特征因子与错峰协议（8 家）
		contractSeeds := []T50IndDischargeContract{
			{
				ContractCode: "IND-NG-2026-001", PlantID: pAt(0).ID,
				EnterpriseName: "苏州晶微半导体封装有限公司", IndustryType: "电子半导体",
				AgreedDailyM3: 1850, StdCodLimit: 400, StdNh3Limit: 35,
				FeaturePollutants: "总铜/氟化物/总磷/氨氮", BaseFeeYuanM3: 3.60,
				ValveRemoteReady: true, StaggerSchedule: "00:00-06:00 均衡谷电排放",
				ContractStatus: "active", ContactName: "周海波",
				Note: "园区重点半导体封装客户，已联网总排口在线铜/氟化物仪表。",
			},
			{
				ContractCode: "IND-NG-2026-002", PlantID: pAt(1).ID,
				EnterpriseName: "盛泽宏泰精染织造有限公司", IndustryType: "纺织印染",
				AgreedDailyM3: 3200, StdCodLimit: 480, StdNh3Limit: 40,
				FeaturePollutants: "苯胺类/色度/硫化物/AOX", BaseFeeYuanM3: 3.40,
				ValveRemoteReady: true, StaggerSchedule: "22:00-05:30 分批错峰排放",
				ContractStatus: "valve_closed", ContactName: "陈建国",
				Note: "因前期检出苯胺类特征因子超标，已接入远程电动截流闸阀联锁控制。",
			},
			{
				ContractCode: "IND-NG-2026-003", PlantID: pAt(0).ID,
				EnterpriseName: "苏州恒瑞生物制药产业园", IndustryType: "生物医药",
				AgreedDailyM3: 1200, StdCodLimit: 420, StdNh3Limit: 38,
				FeaturePollutants: "总氮/急性毒性/抗生素残留", BaseFeeYuanM3: 3.85,
				ValveRemoteReady: true, StaggerSchedule: "01:00-07:00 低峰稳定排放",
				ContractStatus: "warn_restricted", ContactName: "林芳",
				Note: "发酵母液需厂内厌氧预处理达标后方可并入市政污水主管。",
			},
			{
				ContractCode: "IND-NG-2026-004", PlantID: pAt(1).ID,
				EnterpriseName: "太仓瑞达精细化工股份有限公司", IndustryType: "精细化工",
				AgreedDailyM3: 1450, StdCodLimit: 450, StdNh3Limit: 42,
				FeaturePollutants: "总镍/总氰化物/AOX/挥发酚", BaseFeeYuanM3: 4.10,
				ValveRemoteReady: true, StaggerSchedule: "23:00-06:00 避开早高峰排放",
				ContractStatus: "warn_restricted", ContactName: "吴志远",
				Note: "高盐含重金属预处理车间配备应急事故池 4500m³。",
			},
			{
				ContractCode: "IND-NG-2026-005", PlantID: pAt(2).ID,
				EnterpriseName: "吴江锦禾食品酿造有限公司", IndustryType: "食品酿造",
				AgreedDailyM3: 2400, StdCodLimit: 500, StdNh3Limit: 45,
				FeaturePollutants: "BOD5/动植物油/悬浮物", BaseFeeYuanM3: 2.95,
				ValveRemoteReady: false, StaggerSchedule: "全天连续均衡限流",
				ContractStatus: "active", ContactName: "沈明华",
				Note: "优质高碳源易生化废水，适度协调错峰补给前端反硝化碳源。",
			},
			{
				ContractCode: "IND-NG-2026-006", PlantID: pAt(2).ID,
				EnterpriseName: "昆山华科印制电路有限公司", IndustryType: "电子半导体",
				AgreedDailyM3: 2100, StdCodLimit: 400, StdNh3Limit: 35,
				FeaturePollutants: "总铜/总镍/络合铜/氟化物", BaseFeeYuanM3: 3.75,
				ValveRemoteReady: true, StaggerSchedule: "00:30-06:30 谷段集中纳管",
				ContractStatus: "active", ContactName: "赵晓明",
				Note: "PCB显影蚀刻废水分质分流，铜离子在线比对合格率 99.1%。",
			},
			{
				ContractCode: "IND-NG-2026-007", PlantID: pAt(3).ID,
				EnterpriseName: "常熟青云新材料印染科技有限公司", IndustryType: "纺织印染",
				AgreedDailyM3: 2750, StdCodLimit: 460, StdNh3Limit: 40,
				FeaturePollutants: "苯胺/色度/六价铬", BaseFeeYuanM3: 3.35,
				ValveRemoteReady: true, StaggerSchedule: "21:30-05:00 双时段错峰",
				ContractStatus: "active", ContactName: "陆敏",
				Note: "已完成中水回用改造，外排浓度持续低于协议基准值。",
			},
			{
				ContractCode: "IND-NG-2026-008", PlantID: pAt(3).ID,
				EnterpriseName: "张家港联丰化工助剂有限公司", IndustryType: "精细化工",
				AgreedDailyM3: 980, StdCodLimit: 450, StdNh3Limit: 40,
				FeaturePollutants: "AOX/总锌/表面活性剂", BaseFeeYuanM3: 3.90,
				ValveRemoteReady: true, StaggerSchedule: "02:00-07:30 限流纳管",
				ContractStatus: "active", ContactName: "钱程",
				Note: "协议约定瞬时流量超 120m³/h 自动触发截流缓冲报警。",
			},
		}
		contractByCode := map[string]T50IndDischargeContract{}
		for _, seed := range contractSeeds {
			var existing T50IndDischargeContract
			if err := tx.Where("contract_code = ?", seed.ContractCode).First(&existing).Error; err == nil {
				contractByCode[seed.ContractCode] = existing
				continue
			}
			if err := tx.Create(&seed).Error; err != nil {
				return err
			}
			contractByCode[seed.ContractCode] = seed
		}

		// 2. 工业废水超标阶梯惩罚计费账单（12 笔，覆盖 4 档倍率与关阀联动）
		type billSeedSpec struct {
			Code      string
			Contract  string
			Period    string
			Vol       float64
			Cod       float64
			Nh3       float64
			FeatHit   bool
			FeatDesc  string
			CutoffExe bool
			WoCode    string
			Status    string
			Creator   string
			Reviewer  string
			Note      string
		}
		billSpecs := []billSeedSpec{
			{"SUR-202612-001", "IND-NG-2026-001", curPeriod, 48200, 342, 27.4, false, "", false, "", "settled", "徐晨曦", "张维明", "月度综合采样全因子达标，按1.00倍基准费率结算。"},
			{"SUR-202612-002", "IND-NG-2026-002", curPeriod, 76500, 812, 64.5, true, "检出苯胺类 1.65 mg/L（超标 2.3 倍）", true, "CUTWO-261215-0102", "cutoff_enforced", "王磊", "周明", "触发2.50倍顶格惩罚及远程应急关阀，环保联合取证工单已派发。"},
			{"SUR-202612-003", "IND-NG-2026-003", curPeriod, 31400, 565, 44.2, false, "", false, "", "confirmed", "徐晨曦", "张维明", "COD超标1.35倍，按1.30倍轻度超标阶梯加价确认。"},
			{"SUR-202612-004", "IND-NG-2026-004", curPeriod, 38900, 860, 74.8, false, "", false, "", "confirmed", "王磊", "张维明", "COD达协议限值1.91倍，适用1.80倍中度超标惩罚系数。"},
			{"SUR-202612-005", "IND-NG-2026-005", curPeriod, 68400, 448, 36.2, false, "", false, "", "settled", "沈佳琪", "张维明", "酿造高BOD废水达标并入，兼作生物池低碳源补给。"},
			{"SUR-202612-006", "IND-NG-2026-006", curPeriod, 54100, 388, 31.5, false, "", false, "", "settled", "沈佳琪", "周明", "总铜/氟化物均在协议安全限值内，正常核结。"},
			{"SUR-202612-007", "IND-NG-2026-007", curPeriod, 71200, 615, 48.0, false, "", false, "", "draft", "李志强", "", "月初退浆批次负荷略高，COD超限1.34倍，待异人审核。"},
			{"SUR-202612-008", "IND-NG-2026-008", curPeriod, 24600, 1210, 86.0, false, "", false, "", "draft", "李志强", "", "COD超标2.69倍触及应急关阀红线，待审核并执行远程截流。"},
			{"SUR-202611-009", "IND-NG-2026-001", prevPeriod, 46900, 355, 29.1, false, "", false, "", "settled", "徐晨曦", "张维明", "上月稳定受控运行。"},
			{"SUR-202611-010", "IND-NG-2026-002", prevPeriod, 82100, 960, 72.0, false, "", false, "", "settled", "王磊", "周明", "上月COD超标2.00倍，已收缴1.80倍加价惩罚费。"},
			{"SUR-202611-011", "IND-NG-2026-003", prevPeriod, 29800, 410, 33.4, false, "", false, "", "settled", "徐晨曦", "张维明", "上月预处理单元稳定，达标排放。"},
			{"SUR-202611-012", "IND-NG-2026-004", prevPeriod, 35200, 495, 58.6, true, "总镍 0.42 mg/L 超出预处理纳管红线", false, "", "draft", "王磊", "", "特征重金属总镍检出超标，自动标记触发截流关阀待复核。"},
		}
		for _, sp := range billSpecs {
			var existing T50IndSurchargeBill
			if err := tx.Where("bill_code = ?", sp.Code).First(&existing).Error; err == nil {
				continue
			}
			ct, ok := contractByCode[sp.Contract]
			if !ok {
				continue
			}
			calc := t50WwtpDeepCalcSurcharge(sp.Vol, ct.BaseFeeYuanM3, ct.StdCodLimit, ct.StdNh3Limit, sp.Cod, sp.Nh3, sp.FeatHit)
			bill := T50IndSurchargeBill{
				BillCode:          sp.Code,
				PlantID:           ct.PlantID,
				ContractID:        ct.ID,
				EnterpriseName:    ct.EnterpriseName,
				PeriodMonth:       sp.Period,
				ActualVolM3:       sp.Vol,
				MeasuredCodMgL:    sp.Cod,
				MeasuredNh3MgL:    sp.Nh3,
				FeatureFactorHit:  sp.FeatHit,
				FeatureFactorDesc: sp.FeatDesc,
				BasePriceYuan:     ct.BaseFeeYuanM3,
				SurchargeFactor:   calc.SurchargeFactor,
				TriggerCutoff:     calc.TriggerCutoff,
				BaseFeeYuan:       calc.BaseFeeYuan,
				PenaltyFeeYuan:    calc.PenaltyFeeYuan,
				TotalFeeYuan:      calc.TotalFeeYuan,
				CutoffExecuted:    sp.CutoffExe,
				WorkOrderCode:     sp.WoCode,
				BillStatus:        sp.Status,
				CreatorName:       sp.Creator,
				ReviewerName:      sp.Reviewer,
				Note:              sp.Note,
			}
			if err := tx.Create(&bill).Error; err != nil {
				return err
			}
		}

		// 3. MBR / UF / RO 膜组台账（10 套）
		type trainSeedSpec struct {
			Code      string
			PlantIdx  int
			Stage     string
			Brand     string
			Modules   int
			Area      float64
			Install   string
			LifeY     float64
			CostWan   float64
			Flux      float64
			Tmp       float64
			BasePerm  float64
			CurrPerm  float64
			LastCip   string
			NextCip   string
			Note      string
		}
		trainSpecs := []trainSeedSpec{
			{"MBR-PJ-01", 0, "mbr_bio", "碧水源 RF-150 增强型 PVDF 中空纤维", 48, 19200, "2021-03-15", 6, 360, 14.8, 39.5, 165, 86, "2026-11-12", "2026-12-22", "膜丝已运行近5年8个月，不可逆有机污染累积显著，需规划资本化换膜。"},
			{"MBR-PJ-02", 0, "mbr_bio", "碧水源 RF-150 增强型 PVDF 中空纤维", 48, 19200, "2022-09-10", 6, 360, 16.5, 31.2, 165, 128, "2026-11-28", "2027-01-12", "在线曝气擦洗效果稳定，衰减可控。"},
			{"MBR-YC-01", 1, "mbr_bio", "津膜科技 UFM-200 帘式超滤膜组件", 40, 16000, "2020-11-20", 6, 310, 13.6, 44.2, 158, 79, "2026-10-30", "2026-12-15", "TMP持续高于42kPa警戒值，比通量衰减达50%，列为第一顺位换膜对象。"},
			{"MBR-YC-02", 1, "mbr_bio", "津膜科技 UFM-200 帘式超滤膜组件", 40, 16000, "2024-04-01", 6, 320, 17.8, 22.4, 162, 149, "2026-12-01", "2027-01-18", "次新膜组，通量接近出厂基准状态。"},
			{"UF-PJ-01", 0, "uf_reclaimed", "海德能 HYDRAcap MAX80 柱式超滤膜", 64, 11520, "2023-05-18", 7, 185, 58.0, 62.5, 220, 188, "2026-11-20", "2027-01-05", "供园区再生水厂前置过滤，出水浊度稳定 <0.1 NTU。"},
			{"UF-WJ-01", 2, "uf_reclaimed", "杜邦 SFP-2880 外压式超滤膜", 56, 10080, "2022-01-12", 7, 172, 52.4, 86.0, 215, 142, "2026-10-26", "2026-12-26", "跨膜压差升至86kPa（≥80警戒线），建议尽快执行离线CIP酸洗。"},
			{"UF-WJ-02", 2, "uf_reclaimed", "杜邦 SFP-2880 外压式超滤膜", 56, 10080, "2024-08-22", 7, 178, 60.2, 54.0, 225, 204, "2026-12-04", "2027-01-20", "运行状态优异，压差斜率平缓。"},
			{"RO-YC-01", 1, "ro_industrial", "海德能 ESPA2-LD 低压抗污染反渗透膜", 96, 14400, "2021-07-08", 5, 240, 16.4, 196.0, 95, 49, "2026-11-05", "2026-12-20", "工业回用脱盐率下降至97.2%，段间压差接近200kPa，濒临换膜寿命。"},
			{"RO-CS-01", 3, "ro_industrial", "杜邦 BW30-400/34i 苦咸水反渗透膜", 84, 12600, "2023-02-14", 5, 215, 19.2, 142.0, 98, 76, "2026-11-18", "2027-01-08", "常规酸碱洗后压差回落正常，脱盐率维持99.1%。"},
			{"MBR-CS-01", 3, "mbr_bio", "碧水源 RF-150 增强型 PVDF 中空纤维", 36, 14400, "2023-11-01", 6, 268, 17.1, 36.2, 160, 124, "2026-11-10", "2026-12-24", "近期气温降低导致粘度上升，TMP小幅越过35kPa建议安排EFM维护洗。"},
		}
		trainByCode := map[string]T50MembraneTrain{}
		for _, sp := range trainSpecs {
			var existing T50MembraneTrain
			if err := tx.Where("train_code = ?", sp.Code).First(&existing).Error; err == nil {
				trainByCode[sp.Code] = existing
				continue
			}
			decay, rem, health := t50WwtpDeepCalcMembraneHealth(sp.Stage, sp.Install, sp.LifeY, sp.BasePerm, sp.CurrPerm, sp.Tmp, now)
			tr := T50MembraneTrain{
				TrainCode:           sp.Code,
				PlantID:             pAt(sp.PlantIdx).ID,
				ProcessStage:        sp.Stage,
				MembraneBrand:       sp.Brand,
				ModuleCount:         sp.Modules,
				TotalAreaM2:         sp.Area,
				InstallDate:         sp.Install,
				DesignLifeYears:     sp.LifeY,
				ReplacementCostWan:  sp.CostWan,
				CurrentFluxLmh:      sp.Flux,
				CurrentTmpKpa:       sp.Tmp,
				BasePermLmhBar:      sp.BasePerm,
				CurrentPermLmhBar:   sp.CurrPerm,
				DecayRatePct:        decay,
				RemainingLifeMonths: rem,
				LastCipDate:         sp.LastCip,
				NextCipDueDate:      sp.NextCip,
				HealthStatus:        health,
				Note:                sp.Note,
			}
			if err := tx.Create(&tr).Error; err != nil {
				return err
			}
			trainByCode[sp.Code] = tr
		}

		// 4. 膜组 EFM / CIP 化学清洗记录（14 条）
		type cipSeedSpec struct {
			Code      string
			TrainCode string
			Mode      string
			Date      string
			Naocl     float64
			Citric    float64
			Hours     float64
			TmpB      float64
			TmpA      float64
			PermB     float64
			PermA     float64
			Cost      float64
			Op        string
			Note      string
		}
		cipSpecs := []cipSeedSpec{
			{"CIP-2026-001", "MBR-PJ-01", "efm_online", "2026-08-18", 500, 1500, 2.5, 36.4, 27.8, 92, 118, 4200, "顾志军", "在线反洗维护后压差阶段性恢复。"},
			{"CIP-2026-002", "MBR-PJ-01", "cip_offline", "2026-10-05", 3000, 2200, 8.0, 41.0, 34.2, 82, 102, 18600, "顾志军", "离线酸碱浸泡恢复率偏低，膜孔深层存在不可逆腐殖质结垢。"},
			{"CIP-2026-003", "MBR-PJ-01", "cip_offline", "2026-11-12", 3200, 2500, 10.0, 43.2, 39.5, 76, 86, 21400, "顾志军", "化学清洗不可逆污染严重，建议列入换膜资本化计划。"},
			{"CIP-2026-004", "MBR-PJ-02", "efm_online", "2026-11-28", 500, 1200, 2.0, 35.8, 25.4, 108, 136, 3900, "陈伟", "通量恢复良好，维持15天在线维护周期。"},
			{"CIP-2026-005", "MBR-YC-01", "cip_offline", "2026-09-14", 3000, 2000, 8.5, 45.6, 39.0, 74, 90, 16800, "孙健", "清洗后恢复不足20%，建议评估整组更换。"},
			{"CIP-2026-006", "MBR-YC-01", "cip_offline", "2026-10-30", 3500, 2400, 10.0, 47.8, 44.2, 70, 79, 19500, "孙健", "化学清洗不可逆污染严重，建议列入换膜资本化计划。"},
			{"CIP-2026-007", "MBR-YC-02", "efm_online", "2026-12-01", 450, 1000, 1.5, 27.6, 21.8, 132, 150, 2800, "孙健", "次新膜组轻度污染清洗恢复极佳。"},
			{"CIP-2026-008", "UF-PJ-01", "efm_online", "2026-11-20", 500, 1500, 2.0, 76.0, 58.5, 162, 194, 4600, "徐晨曦", "再生水超滤通量大幅回升，恢复率超过55%。"},
			{"CIP-2026-009", "UF-WJ-01", "efm_online", "2026-09-22", 550, 1800, 2.5, 84.5, 71.0, 136, 164, 5100, "吴敏", "在线维护可短暂压低TMP，但冬季上升斜率加快。"},
			{"CIP-2026-010", "UF-WJ-01", "cip_offline", "2026-10-26", 2800, 2200, 6.5, 92.0, 68.5, 124, 168, 14800, "吴敏", "离线柠檬酸浸泡有效清除铁铝絮体沉淀。"},
			{"CIP-2026-011", "UF-WJ-02", "efm_online", "2026-12-04", 450, 1000, 1.5, 64.0, 52.0, 186, 206, 3200, "吴敏", "状态优异，药耗低于年度预算。"},
			{"CIP-2026-012", "RO-YC-01", "cip_offline", "2026-11-05", 0, 2500, 8.0, 218.0, 196.0, 42, 49, 17900, "赵强", "化学清洗不可逆污染严重，建议列入换膜资本化计划（RO硅酸盐结垢固化）。"},
			{"CIP-2026-013", "RO-CS-01", "cip_offline", "2026-11-18", 0, 2000, 6.0, 168.0, 138.0, 64, 80, 13600, "沈佳琪", "酸洗+非氧化杀菌剂协同清洗后恢复正常压差。"},
			{"CIP-2026-014", "MBR-CS-01", "efm_online", "2026-11-10", 500, 1500, 2.0, 38.4, 30.2, 110, 132, 3700, "沈佳琪", "常规EFM维护性清洗，膜面通量稳定。"},
		}
		for _, sp := range cipSpecs {
			var existing T50MembraneCipLog
			if err := tx.Where("cip_code = ?", sp.Code).First(&existing).Error; err == nil {
				continue
			}
			tr, ok := trainByCode[sp.TrainCode]
			if !ok {
				continue
			}
			rec := T50MembraneCipLog{
				CipCode:         sp.Code,
				PlantID:         tr.PlantID,
				TrainID:         tr.ID,
				TrainCode:       tr.TrainCode,
				CleanMode:       sp.Mode,
				CleanDate:       sp.Date,
				NaoclConcMgL:    sp.Naocl,
				CitricConcMgL:   sp.Citric,
				SoakHours:       sp.Hours,
				TmpBeforeKpa:    sp.TmpB,
				TmpAfterKpa:     sp.TmpA,
				PermBefore:      sp.PermB,
				PermAfter:       sp.PermA,
				RecoveryRatePct: t50WwtpDeepCalcCipRecovery(tr.BasePermLmhBar, sp.PermB, sp.PermA),
				ChemCostYuan:    sp.Cost,
				OperatorName:    sp.Op,
				Conclusion:      sp.Note,
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
		}

		// 5. 污泥干基质量守恒与资源化处置批次（12 批）
		type sludgeSeedSpec struct {
			Code      string
			PlantIdx  int
			Period    string
			Route     string
			Receiver  string
			WetIn     float64
			MoistIn   float64
			WetOut    float64
			MoistOut  float64
			Heat      float64
			Pass      bool
			Cert      string
			PriceDry  float64
			Status    string
			Auditor   string
			Note      string
		}
		sludgeSpecs := []sludgeSeedSpec{
			{"SLR-202612-001", 0, curPeriod, "incineration", "苏州工业园区蓝天热电有限公司", 1840, 80.0, 618, 41.2, 2480, true, "SZLAB-2026-8801", 1120, "settled", "张维明", "干化至41.2%含水率协同焚烧发电，热值达标，质量守恒偏差1.3%。"},
			{"SLR-202612-002", 0, curPeriod, "brick_building", "苏州市绿建新型墙体材料厂", 960, 79.5, 428, 54.6, 1980, true, "SZLAB-2026-8805", 980, "settled", "张维明", "符合GB/T 25031制砖泥质要求，替代部分页岩粘土原料。"},
			{"SLR-202612-003", 1, curPeriod, "cement_kiln", "吴中金峰水泥协同处置中心", 1320, 80.5, 462, 45.2, 2320, true, "SZLAB-2026-8812", 1080, "settled", "周明", "高温水泥窑彻底分解有机物并固化重金属，碳减排效益显著。"},
			{"SLR-202612-004", 2, curPeriod, "compost_soil", "昆山绿园市政园林基质基地", 740, 78.8, 396, 61.0, 1720, true, "SZLAB-2026-8819", 860, "lab_checked", "", "GB 4284 / CJ/T 309八项重金属及蛔虫卵死亡率检验全部合格，待结算。"},
			{"SLR-202612-005", 1, curPeriod, "incineration", "阳澄湖绿色能源环保热电厂", 1580, 81.0, 468, 42.5, 2410, true, "SZLAB-2026-8824", 1150, "draft", "", "出厂磅单复核发现干基偏差超10%，怀疑含水率取样点偏干或地磅零漂，待严查！"},
			{"SLR-202612-006", 3, curPeriod, "incineration", "常熟滨江热电协同焚烧站", 1120, 80.2, 412, 46.8, 2290, false, "SZLAB-2026-8830", 1260, "lab_checked", "", "批次重金属镍超GB 4284农用限值，已强制分流至热电焚烧并严禁土地利用。"},
			{"SLR-202612-007", 2, curPeriod, "brick_building", "吴江生态环保烧结砖厂", 890, 79.2, 398, 53.8, 2050, true, "SZLAB-2026-8836", 960, "settled", "周明", "全链干基守恒误差0.7%，已按绝干吨结算完毕。"},
			{"SLR-202612-008", 3, curPeriod, "cement_kiln", "张家港海螺环保水泥协同线", 1250, 80.0, 445, 44.5, 2360, true, "SZLAB-2026-8841", 1090, "lab_checked", "", "已完成第三方质检报告备案，待财务确认结算。"},
			{"SLR-202611-009", 0, prevPeriod, "incineration", "苏州工业园区蓝天热电有限公司", 1790, 80.1, 608, 42.0, 2460, true, "SZLAB-2026-7910", 1120, "settled", "张维明", "上月干化焚烧运行稳定，守恒偏差低于2%。"},
			{"SLR-202611-010", 1, prevPeriod, "brick_building", "苏州市绿建新型墙体材料厂", 1040, 79.8, 472, 55.8, 1940, true, "SZLAB-2026-7918", 980, "settled", "周明", "上月制砖外运泥量与进泥绝干量高度吻合。"},
			{"SLR-202611-011", 2, prevPeriod, "compost_soil", "昆山绿园市政园林基质基地", 680, 78.5, 368, 60.8, 1750, true, "SZLAB-2026-7926", 860, "settled", "张维明", "上月园林绿化基质用土合格出厂并完成碳减排核证。"},
			{"SLR-202611-012", 3, prevPeriod, "cement_kiln", "张家港海螺环保水泥协同线", 1190, 80.4, 488, 55.2, 2180, true, "SZLAB-2026-7933", 1090, "disputed", "周明", "偏差核查结论（争议挂账）：偏差6.28%且出厂含水率波动偏大，已发函要求复检地磅传感器后重核。"},
		}
		for _, sp := range sludgeSpecs {
			var existing T50SludgeDisposal
			if err := tx.Where("batch_code = ?", sp.Code).First(&existing).Error; err == nil {
				continue
			}
			dryIn, dryOut, diffPct, settleWan, carbon, _ := t50WwtpDeepCalcSludgeMetrics(sp.Route, sp.WetIn, sp.MoistIn, sp.WetOut, sp.MoistOut, sp.Heat, sp.PriceDry)
			rec := T50SludgeDisposal{
				BatchCode:         sp.Code,
				PlantID:           pAt(sp.PlantIdx).ID,
				PeriodMonth:       sp.Period,
				DisposalRoute:     sp.Route,
				ReceiverOrg:       sp.Receiver,
				WetWeightInT:      sp.WetIn,
				MoistureInPct:     sp.MoistIn,
				WetWeightOutT:     sp.WetOut,
				MoistureOutPct:    sp.MoistOut,
				DrySolidsInT:      dryIn,
				DrySolidsOutT:     dryOut,
				DryMassDiffPct:    diffPct,
				HeatValueKcalKg:   sp.Heat,
				HeavyMetalPass:    sp.Pass,
				LabCertNo:         sp.Cert,
				UnitPriceDryYuanT: sp.PriceDry,
				SettlementWan:     settleWan,
				CarbonOffsetTco2e: carbon,
				BatchStatus:       sp.Status,
				AuditorName:       sp.Auditor,
				Note:              sp.Note,
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
