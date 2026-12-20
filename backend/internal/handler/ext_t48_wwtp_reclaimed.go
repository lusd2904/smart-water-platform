package handler

// ============================================================================
// T48-04：污水处理月度生产计划/核心工艺参数变更审批/HJ 355-2019 在线仪表运维校准
//         与再生水（中水）产供销运营管理
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-wwtp/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 菜单守卫留待主仓总装在 ext_biz.go 统一注册与挂载；
//   - 全非导出常量/类型/函数/变量均以 t48Wwtp 为前缀避免冲突；
//   - 导出 PolishT48WwtpReclaimedDemoData(db *gorm.DB) error（内置严格空库守卫）。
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48WwtpReclaimed(a) })
}

// ---------------------------------------------------------------- GORM 模型（兼容 MySQL 8.0 & SQLite）

// T48WwtpProdPlan 污水处理厂月度生产运行计划与单耗对标台账
type T48WwtpProdPlan struct {
	model.Base
	PlanCode                string  `gorm:"column:plan_code;size:48;uniqueIndex" json:"planCode"`
	PlantID                 uint    `gorm:"column:plant_id;index" json:"plantId"`
	Period                  string  `gorm:"column:plan_period;size:7;index" json:"period"` // YYYY-MM
	DesignCapWanM3D         float64 `gorm:"column:design_cap_wan_m3d" json:"designCapWanM3d"`
	PlanVolumeWanM3         float64 `gorm:"column:plan_volume_wan_m3" json:"planVolumeWanM3"`
	ActualVolumeWanM3       float64 `gorm:"column:actual_volume_wan_m3" json:"actualVolumeWanM3"`
	LoadRatePct             float64 `gorm:"column:load_rate_pct" json:"loadRatePct"`
	PlanPowerKwhM3          float64 `gorm:"column:plan_power_kwh_m3" json:"planPowerKwhM3"`
	ActualPowerKwhM3        float64 `gorm:"column:actual_power_kwh_m3" json:"actualPowerKwhM3"`
	PlanCarbonGM3           float64 `gorm:"column:plan_carbon_g_m3" json:"planCarbonGM3"`
	ActualCarbonGM3         float64 `gorm:"column:actual_carbon_g_m3" json:"actualCarbonGM3"`
	PlanPacGM3              float64 `gorm:"column:plan_pac_g_m3" json:"planPacGM3"`
	ActualPacGM3            float64 `gorm:"column:actual_pac_g_m3" json:"actualPacGM3"`
	TargetSludgeMoisturePct float64 `gorm:"column:target_sludge_moisture_pct" json:"targetSludgeMoisturePct"`
	ActualSludgeMoisturePct float64 `gorm:"column:actual_sludge_moisture_pct" json:"actualSludgeMoisturePct"`
	ComplianceStatus        string  `gorm:"column:compliance_status;size:24;index" json:"complianceStatus"` // on_track|over_budget|under_load|exceeded
	Status                  string  `gorm:"column:plan_status;size:16;index" json:"status"`                 // draft|approved|executing|closed
	ApproverName            string  `gorm:"column:approver_name;size:64" json:"approverName"`
	Note                    string  `gorm:"column:plan_note;size:512" json:"note"`
	PlantName               string  `gorm:"-" json:"plantName,omitempty"`
	StatusName              string  `gorm:"-" json:"statusName,omitempty"`
	ComplianceName          string  `gorm:"-" json:"complianceName,omitempty"`
}

func (T48WwtpProdPlan) TableName() string { return "t48_wwtp_prod_plans" }

// T48WwtpProcessChange 核心生物/深度处理工艺参数变更受控审批表
type T48WwtpProcessChange struct {
	model.Base
	ChangeCode      string     `gorm:"column:change_code;size:48;uniqueIndex" json:"changeCode"`
	PlantID         uint       `gorm:"column:plant_id;index" json:"plantId"`
	ProcessUnit     string     `gorm:"column:process_unit;size:32;index" json:"processUnit"` // a2o_bio|mbr_mem|blower|denitr_filter|chem_dosing|disinfect
	ParamName       string     `gorm:"column:param_name;size:128" json:"paramName"`
	ParamUnit       string     `gorm:"column:param_unit;size:32" json:"paramUnit"`
	BeforeVal       string     `gorm:"column:before_val;size:64" json:"beforeVal"`
	AfterVal        string     `gorm:"column:after_val;size:64" json:"afterVal"`
	ChangeReason    string     `gorm:"column:change_reason;size:512" json:"changeReason"`
	RiskLevel       string     `gorm:"column:risk_level;size:16;index" json:"riskLevel"` // normal|high
	RiskAssessment  string     `gorm:"column:risk_assessment;size:512" json:"riskAssessment"`
	RollbackPlan    string     `gorm:"column:rollback_plan;size:512" json:"rollbackPlan"`
	ApplicantName   string     `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName    string     `gorm:"column:approver_name;size:64" json:"approverName"`
	ExecutorName    string     `gorm:"column:executor_name;size:64" json:"executorName"`
	Status          string     `gorm:"column:change_status;size:20;index" json:"status"` // draft|submitted|approved|applied|rolled_back|rejected
	AppliedAt       *time.Time `gorm:"column:applied_at" json:"appliedAt"`
	RolledBackAt    *time.Time `gorm:"column:rolled_back_at" json:"rolledBackAt"`
	ReviewNote      string     `gorm:"column:review_note;size:512" json:"reviewNote"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
	ProcessUnitName string     `gorm:"-" json:"processUnitName,omitempty"`
	RiskLevelName   string     `gorm:"-" json:"riskLevelName,omitempty"`
	StatusName      string     `gorm:"-" json:"statusName,omitempty"`
}

func (T48WwtpProcessChange) TableName() string { return "t48_wwtp_process_changes" }

// T48Hj355Calibration HJ 355-2019 水污染源在线监测系统定期校准与实际水样比对台账
type T48Hj355Calibration struct {
	model.Base
	CalCode         string  `gorm:"column:cal_code;size:48;uniqueIndex" json:"calCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	MonitorPoint    string  `gorm:"column:monitor_point;size:128" json:"monitorPoint"`
	FactorCode      string  `gorm:"column:factor_code;size:16;index" json:"factorCode"` // COD|NH3N|TN|TP|pH|FLOW
	InstrumentModel string  `gorm:"column:instrument_model;size:128" json:"instrumentModel"`
	CalType         string  `gorm:"column:cal_type;size:32;index" json:"calType"` // standard_check|zero_span_drift|actual_sample_compare
	StdOrLabVal     float64 `gorm:"column:std_or_lab_val" json:"stdOrLabVal"`
	AnalyzerVal     float64 `gorm:"column:analyzer_val" json:"analyzerVal"`
	Unit            string  `gorm:"column:cal_unit;size:24" json:"unit"`
	RelErrorPct     float64 `gorm:"column:rel_error_pct" json:"relErrorPct"`
	AbsError        float64 `gorm:"column:abs_error" json:"absError"`
	ToleranceNote   string  `gorm:"column:tolerance_note;size:255" json:"toleranceNote"`
	Qualified       bool    `gorm:"column:is_qualified;index" json:"qualified"`
	CycleDays       int     `gorm:"column:cycle_days" json:"cycleDays"`
	CalDate         string  `gorm:"column:cal_date;size:10;index" json:"calDate"`
	NextDueDate     string  `gorm:"column:next_due_date;size:10;index" json:"nextDueDate"`
	OperatorName    string  `gorm:"column:operator_name;size:64" json:"operatorName"`
	RectifyAction   string  `gorm:"column:rectify_action;size:512" json:"rectifyAction"`
	WorkOrderID     uint    `gorm:"column:work_order_id" json:"workOrderId"`
	WorkOrderCode   string  `gorm:"column:work_order_code;size:32" json:"workOrderCode"`
	Status          string  `gorm:"column:cal_status;size:16;index" json:"status"` // recorded|rectifying|verified
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	FactorName      string  `gorm:"-" json:"factorName,omitempty"`
	CalTypeName     string  `gorm:"-" json:"calTypeName,omitempty"`
	StatusName      string  `gorm:"-" json:"statusName,omitempty"`
	DueSoon         bool    `gorm:"-" json:"dueSoon,omitempty"`
}

func (T48Hj355Calibration) TableName() string { return "t48_hj355_calibrations" }

// T48ReclaimedCustomer 再生水/中水大用户与执行国标合同台账
type T48ReclaimedCustomer struct {
	model.Base
	CustomerCode     string  `gorm:"column:customer_code;size:48;uniqueIndex" json:"customerCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	CustomerName     string  `gorm:"column:customer_name;size:128" json:"customerName"`
	UsageCategory    string  `gorm:"column:usage_category;size:32;index" json:"usageCategory"` // industrial_cooling|municipal_misc|landscape_env
	WaterStandard    string  `gorm:"column:water_standard;size:128" json:"waterStandard"`
	ContractNo       string  `gorm:"column:contract_no;size:64" json:"contractNo"`
	AnnualQuotaWanM3 float64 `gorm:"column:annual_quota_wan_m3" json:"annualQuotaWanM3"`
	UnitPriceYuan    float64 `gorm:"column:unit_price_yuan" json:"unitPriceYuan"`
	PipelineDn       string  `gorm:"column:pipeline_dn;size:32" json:"pipelineDn"`
	ContactName      string  `gorm:"column:contact_name;size:64" json:"contactName"`
	Status           string  `gorm:"column:customer_status;size:16;index" json:"status"` // active|suspended|expired
	Note             string  `gorm:"column:customer_note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	UsageName        string  `gorm:"-" json:"usageName,omitempty"`
	StatusName       string  `gorm:"-" json:"statusName,omitempty"`
}

func (T48ReclaimedCustomer) TableName() string { return "t48_reclaimed_customers" }

// T48ReclaimedSupplyLog 再生水产供销、水质达标与回用率核算台账
type T48ReclaimedSupplyLog struct {
	model.Base
	LogCode            string  `gorm:"column:log_code;size:48;uniqueIndex" json:"logCode"`
	PlantID            uint    `gorm:"column:plant_id;index" json:"plantId"`
	CustomerID         uint    `gorm:"column:customer_id;index" json:"customerId"`
	CustomerName       string  `gorm:"column:customer_name;size:128" json:"customerName"`
	Period             string  `gorm:"column:supply_period;size:7;index" json:"period"` // YYYY-MM
	WwtpTreatedWanM3   float64 `gorm:"column:wwtp_treated_wan_m3" json:"wwtpTreatedWanM3"`
	ProducedWanM3      float64 `gorm:"column:produced_wan_m3" json:"producedWanM3"`
	SuppliedWanM3      float64 `gorm:"column:supplied_wan_m3" json:"suppliedWanM3"`
	SelfUsedWanM3      float64 `gorm:"column:self_used_wan_m3" json:"selfUsedWanM3"`
	ReuseRatePct       float64 `gorm:"column:reuse_rate_pct" json:"reuseRatePct"`
	TurbidityNtu       float64 `gorm:"column:turbidity_ntu" json:"turbidityNtu"`
	ResidualChlorine   float64 `gorm:"column:residual_chlorine" json:"residualChlorine"`
	Bod5MgL            float64 `gorm:"column:bod5_mg_l" json:"bod5MgL"`
	Nh3nMgL            float64 `gorm:"column:nh3n_mg_l" json:"nh3nMgL"`
	QualityPass        bool    `gorm:"column:quality_pass;index" json:"qualityPass"`
	UnitPriceYuan      float64 `gorm:"column:unit_price_yuan" json:"unitPriceYuan"`
	RevenueWan         float64 `gorm:"column:revenue_wan" json:"revenueWan"`
	FreshWaterSavedWan float64 `gorm:"column:fresh_water_saved_wan" json:"freshWaterSavedWan"`
	Status             string  `gorm:"column:log_status;size:16;index" json:"status"` // draft|settled
	QualityNote        string  `gorm:"column:quality_note;size:512" json:"qualityNote"`
	PlantName          string  `gorm:"-" json:"plantName,omitempty"`
	UsageCategory      string  `gorm:"-" json:"usageCategory,omitempty"`
	UsageName          string  `gorm:"-" json:"usageName,omitempty"`
	StatusName         string  `gorm:"-" json:"statusName,omitempty"`
}

func (T48ReclaimedSupplyLog) TableName() string { return "t48_reclaimed_supply_logs" }

// T49WwtpBioDiagnostic 污水处理厂核心生化工艺诊断与精准加药/精确曝气核算台账
type T49WwtpBioDiagnostic struct {
	model.Base
	DiagCode        string  `gorm:"column:diag_code;size:48;uniqueIndex" json:"diagCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	DiagDate        string  `gorm:"column:diag_date;size:10;index" json:"diagDate"` // YYYY-MM-DD
	InflowM3D       float64 `gorm:"column:inflow_m3d" json:"inflowM3d"`
	InCodMgL        float64 `gorm:"column:in_cod_mg_l" json:"inCodMgL"`
	InBod5MgL       float64 `gorm:"column:in_bod5_mg_l" json:"inBod5MgL"`
	InTnMgL         float64 `gorm:"column:in_tn_mg_l" json:"inTnMgL"`
	InTpMgL         float64 `gorm:"column:in_tp_mg_l" json:"inTpMgL"`
	OutTnMgL        float64 `gorm:"column:out_tn_mg_l" json:"outTnMgL"`
	OutTpMgL        float64 `gorm:"column:out_tp_mg_l" json:"outTpMgL"`
	MlssMgL         float64 `gorm:"column:mlss_mg_l" json:"mlssMgL"`
	MlvssRatio      float64 `gorm:"column:mlvss_ratio" json:"mlvssRatio"`
	Sv30Pct         float64 `gorm:"column:sv30_pct" json:"sv30Pct"`
	AerobicVolM3    float64 `gorm:"column:aerobic_vol_m3" json:"aerobicVolM3"`
	AirFlowNm3D     float64 `gorm:"column:air_flow_nm3d" json:"airFlowNm3d"`
	ActualCarbonKgD float64 `gorm:"column:actual_carbon_kg_d" json:"actualCarbonKgD"`
	ActualPacKgD    float64 `gorm:"column:actual_pac_kg_d" json:"actualPacKgD"`
	WaterTempC      float64 `gorm:"column:water_temp_c" json:"waterTempC"`
	SviMlG          float64 `gorm:"column:svi_ml_g" json:"sviMlG"`
	FmRatio         float64 `gorm:"column:fm_ratio" json:"fmRatio"`
	CnRatio         float64 `gorm:"column:cn_ratio" json:"cnRatio"`
	AirWaterRatio   float64 `gorm:"column:air_water_ratio" json:"airWaterRatio"`
	TheoryCarbonKgD float64 `gorm:"column:theory_carbon_kg_d" json:"theoryCarbonKgD"`
	CarbonSavePct   float64 `gorm:"column:carbon_save_pct" json:"carbonSavePct"`
	AlPMolarRatio   float64 `gorm:"column:al_p_molar_ratio" json:"alPMolarRatio"`
	DiagStatus      string  `gorm:"column:diag_status;size:24;index" json:"diagStatus"` // optimal|sludge_bulking|low_cn|over_aeration|over_dosing
	DiagAdvice      string  `gorm:"column:diag_advice;size:1000" json:"diagAdvice"`
	EngineerName    string  `gorm:"column:engineer_name;size:64" json:"engineerName"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	DiagStatusName  string  `gorm:"-" json:"diagStatusName,omitempty"`
}

func (T49WwtpBioDiagnostic) TableName() string { return "t49_wwtp_bio_diagnostics" }

// T49Hj355QcDetail HJ 355-2019 在线监测仪器运维日志与 24h 零点/量程漂移明细分表
type T49Hj355QcDetail struct {
	model.Base
	QcCode         string  `gorm:"column:qc_code;size:48;uniqueIndex" json:"qcCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	CalibrationID  uint    `gorm:"column:calibration_id;index" json:"calibrationId"`
	MonitorPoint   string  `gorm:"column:monitor_point;size:128" json:"monitorPoint"`
	FactorCode     string  `gorm:"column:factor_code;size:16;index" json:"factorCode"` // COD|NH3N|TN|TP|pH|FLOW
	CheckDate      string  `gorm:"column:check_date;size:10;index" json:"checkDate"`   // YYYY-MM-DD
	ZeroDriftPct   float64 `gorm:"column:zero_drift_pct" json:"zeroDriftPct"`
	SpanDriftPct   float64 `gorm:"column:span_drift_pct" json:"spanDriftPct"`
	ReagentBatchNo string  `gorm:"column:reagent_batch_no;size:64" json:"reagentBatchNo"`
	MaintAction    string  `gorm:"column:maint_action;size:255" json:"maintAction"`
	DriftPass      bool    `gorm:"column:drift_pass;index" json:"driftPass"`
	TechName       string  `gorm:"column:tech_name;size:64" json:"techName"`
	Remark         string  `gorm:"column:qc_remark;size:512" json:"remark"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
	FactorName     string  `gorm:"-" json:"factorName,omitempty"`
	CalCode        string  `gorm:"-" json:"calCode,omitempty"`
}

func (T49Hj355QcDetail) TableName() string { return "t49_hj355_qc_details" }

// ---------------------------------------------------------------- 常量与枚举字典

const t48WwtpFreshWaterRefPrice = 4.10 // 苏州非居民生活用水参考综合水价（元/m³），用于估算再生水替代节水效益

var (
	t48WwtpSeq uint32

	t48WwtpPlanStatusName = map[string]string{
		"draft":     "编制草稿",
		"approved":  "已批准",
		"executing": "执行中",
		"closed":    "已结案锁账",
	}

	t48WwtpComplianceName = map[string]string{
		"on_track":    "受控达标",
		"over_budget": "单耗超预算",
		"under_load":  "负荷偏低",
		"exceeded":    "超限预警",
	}

	t48WwtpProcessUnitName = map[string]string{
		"a2o_bio":       "生物池A2O",
		"mbr_mem":       "MBR膜池",
		"blower":        "鼓风机房",
		"denitr_filter": "反硝化滤池",
		"chem_dosing":   "加药间",
		"disinfect":     "紫外消毒",
	}

	t48WwtpRiskLevelName = map[string]string{
		"normal": "一般变更",
		"high":   "高风险变更",
	}

	t48WwtpChangeStatusName = map[string]string{
		"draft":       "草稿",
		"submitted":   "待审批",
		"approved":    "已批准待执行",
		"applied":     "已生效运行",
		"rolled_back": "已回退复原",
		"rejected":    "已驳回",
	}

	t48WwtpFactorName = map[string]string{
		"COD":  "化学需氧量 COD",
		"NH3N": "氨氮 NH3-N",
		"TN":   "总氮 TN",
		"TP":   "总磷 TP",
		"pH":   "酸碱度 pH",
		"FLOW": "明渠/管段流量",
	}

	t48WwtpFactorDefaultUnit = map[string]string{
		"COD":  "mg/L",
		"NH3N": "mg/L",
		"TN":   "mg/L",
		"TP":   "mg/L",
		"pH":   "pH",
		"FLOW": "m³/h",
	}

	t48WwtpCalTypeName = map[string]string{
		"standard_check":        "标样核查",
		"zero_span_drift":       "零点/量程漂移",
		"actual_sample_compare": "实际水样比对",
	}

	t48WwtpCalStatusName = map[string]string{
		"recorded":   "已记录",
		"rectifying": "整改派单中",
		"verified":   "已核验归档",
	}

	t48WwtpUsageName = map[string]string{
		"industrial_cooling": "工业冷却",
		"municipal_misc":     "城市杂用",
		"landscape_env":      "景观补水",
	}

	t48WwtpUsageStandard = map[string]string{
		"industrial_cooling": "GB/T 19923-2024 工业用水",
		"municipal_misc":     "GB/T 18920-2020 城市杂用水",
		"landscape_env":      "GB/T 18921-2019 景观环境用水",
	}

	t48WwtpCustomerStatusName = map[string]string{
		"active":    "正常供水",
		"suspended": "暂停供水",
		"expired":   "合同到期",
	}

	t48WwtpSupplyLogStatusName = map[string]string{
		"draft":   "待结算",
		"settled": "已结算",
	}

	t48WwtpBioDiagStatusName = map[string]string{
		"optimal":        "工况受控最优",
		"sludge_bulking": "污泥膨胀预警",
		"low_cn":         "低碳源预警",
		"over_aeration":  "过曝气预警",
		"over_dosing":    "药剂过投预警",
	}
)

// ---------------------------------------------------------------- 辅助函数（全部 t48Wwtp 前缀）

func t48WwtpClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48WwtpNextCode(prefix string) string {
	n := atomic.AddUint32(&t48WwtpSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t48WwtpWoCode() string {
	n := atomic.AddUint32(&t48WwtpSeq, 1) % 10000
	return fmt.Sprintf("CALWO-%s-%04d", bizNow().Format("060102150405"), n)
}

func t48WwtpID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48WwtpActor(c *gin.Context) string {
	if b := bizGet(c); b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "值班管理员"
}

func t48WwtpParsePeriod(raw string) (time.Time, int, string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) != 7 {
		return time.Time{}, 0, "", false
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return time.Time{}, 0, "", false
	}
	days := t.AddDate(0, 1, -1).Day()
	return t, days, t.Format("2006-01"), true
}

func t48WwtpParseDate(raw string) (time.Time, string, bool) {
	s := strings.TrimSpace(raw)
	t, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, t.Format("2006-01-02"), true
}

func t48WwtpScopePlantFilter(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站污水生产与再生水数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t48WwtpPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t48WwtpPlantCap(db *gorm.DB, plantID uint) float64 {
	if db == nil || plantID == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return 0
	}
	var p model.Plant
	if err := db.Limit(1).Find(&p, plantID).Error; err == nil && p.ID != 0 && p.Capacity > 0 {
		return p.Capacity
	}
	return 0
}

func t48WwtpEvalPlan(p *T48WwtpProdPlan) {
	if p == nil {
		return
	}
	_, days, _, ok := t48WwtpParsePeriod(p.Period)
	if !ok || days <= 0 {
		days = 30
	}
	if p.DesignCapWanM3D > 0 && p.ActualVolumeWanM3 > 0 {
		p.LoadRatePct = httputil.Round2(p.ActualVolumeWanM3 / (p.DesignCapWanM3D * float64(days)) * 100)
	} else {
		p.LoadRatePct = 0
	}
	switch {
	case p.ActualVolumeWanM3 <= 0:
		p.ComplianceStatus = "on_track"
	case p.LoadRatePct > 105 || (p.TargetSludgeMoisturePct > 0 && p.ActualSludgeMoisturePct > p.TargetSludgeMoisturePct):
		p.ComplianceStatus = "exceeded"
	case (p.PlanPowerKwhM3 > 0 && p.ActualPowerKwhM3 > p.PlanPowerKwhM3*1.05) ||
		(p.PlanCarbonGM3 > 0 && p.ActualCarbonGM3 > p.PlanCarbonGM3*1.05) ||
		(p.PlanPacGM3 > 0 && p.ActualPacGM3 > p.PlanPacGM3*1.05):
		p.ComplianceStatus = "over_budget"
	case p.LoadRatePct > 0 && p.LoadRatePct < 60:
		p.ComplianceStatus = "under_load"
	default:
		p.ComplianceStatus = "on_track"
	}
}

func t48WwtpEvalHj355(factor, calType string, stdVal, anaVal float64) (relErrPct, absErr float64, tolNote string, qualified bool, cycleDays int, errMsg string) {
	if _, ok := t48WwtpFactorName[factor]; !ok {
		return 0, 0, "", false, 0, "监测因子非法（支持 COD/NH3N/TN/TP/pH/FLOW）"
	}
	if _, ok := t48WwtpCalTypeName[calType]; !ok {
		return 0, 0, "", false, 0, "校准类型非法（支持 standard_check/zero_span_drift/actual_sample_compare）"
	}
	if factor == "pH" {
		if stdVal < 0 || stdVal > 14 || anaVal < 0 || anaVal > 14 {
			return 0, 0, "", false, 0, "pH 标准值与实测值必须在 0~14 区间内"
		}
	} else {
		if stdVal <= 0 {
			return 0, 0, "", false, 0, "标准溶液浓度或实验室手工比对值必须大于 0"
		}
		if anaVal < 0 {
			return 0, 0, "", false, 0, "在线仪表实测值不能为负数"
		}
	}

	absErr = httputil.Round3(anaVal - stdVal)
	if calType == "actual_sample_compare" {
		cycleDays = 30
	} else {
		cycleDays = 7
	}

	switch factor {
	case "pH":
		relErrPct = 0
		tolNote = "HJ 355-2019：pH 绝对误差 ≤ ±0.5 pH"
		qualified = math.Abs(absErr) <= 0.5
	case "FLOW":
		relErrPct = httputil.Round2((anaVal - stdVal) / stdVal * 100)
		tolNote = "HJ 355-2019：流量相对误差 ≤ ±5%"
		qualified = math.Abs(relErrPct) <= 5.0
	default:
		relErrPct = httputil.Round2((anaVal - stdVal) / stdVal * 100)
		if calType == "actual_sample_compare" {
			// 实际水样比对：低浓度允许按绝对误差判定，常规浓度 ≤ ±15%
			lowAbsPass := false
			switch factor {
			case "COD":
				lowAbsPass = stdVal < 30 && math.Abs(absErr) <= 5.0
				tolNote = "HJ 355-2019：COD实际水样比对 ≤ ±15%（<30mg/L 时 ≤ ±5mg/L）"
			case "NH3N":
				lowAbsPass = stdVal < 2.0 && math.Abs(absErr) <= 0.3
				tolNote = "HJ 355-2019：氨氮实际水样比对 ≤ ±15%（<2mg/L 时 ≤ ±0.3mg/L）"
			case "TN":
				lowAbsPass = stdVal < 10.0 && math.Abs(absErr) <= 1.5
				tolNote = "HJ 355-2019：总氮实际水样比对 ≤ ±15%（<10mg/L 时 ≤ ±1.5mg/L）"
			case "TP":
				lowAbsPass = stdVal < 0.5 && math.Abs(absErr) <= 0.1
				tolNote = "HJ 355-2019：总磷实际水样比对 ≤ ±15%（<0.5mg/L 时 ≤ ±0.1mg/L）"
			}
			qualified = math.Abs(relErrPct) <= 15.0 || lowAbsPass
		} else {
			tolNote = fmt.Sprintf("HJ 355-2019：%s 标样核查/漂移 ≤ ±10%%", factor)
			qualified = math.Abs(relErrPct) <= 10.0
		}
	}
	return relErrPct, absErr, tolNote, qualified, cycleDays, ""
}

func t48WwtpEvalReclaimedQuality(turb, chlorine, bod5, nh3n float64) bool {
	return turb <= 5.0 && chlorine >= 0.2 && bod5 <= 10.0 && nh3n <= 5.0
}

func t48WwtpEvalSupplyMetrics(log *T48ReclaimedSupplyLog) {
	if log == nil {
		return
	}
	if log.WwtpTreatedWanM3 > 0 {
		log.ReuseRatePct = httputil.Round2((log.SuppliedWanM3 + log.SelfUsedWanM3) / log.WwtpTreatedWanM3 * 100)
	} else {
		log.ReuseRatePct = 0
	}
	log.QualityPass = t48WwtpEvalReclaimedQuality(log.TurbidityNtu, log.ResidualChlorine, log.Bod5MgL, log.Nh3nMgL)
	// 万m³ × 元/m³ = 万元
	log.RevenueWan = httputil.Round2(log.SuppliedWanM3 * log.UnitPriceYuan)
	savedUnit := t48WwtpFreshWaterRefPrice - log.UnitPriceYuan
	if savedUnit < 0 {
		savedUnit = 0
	}
	// 外供替代非居民自来水价差效益 + 厂内自用替代自来水效益
	log.FreshWaterSavedWan = httputil.Round2(log.SuppliedWanM3*savedUnit + log.SelfUsedWanM3*t48WwtpFreshWaterRefPrice)
}

func t48WwtpFillPlan(p *T48WwtpProdPlan, pnames map[uint]string) {
	p.PlantName = pnames[p.PlantID]
	p.StatusName = t48WwtpPlanStatusName[p.Status]
	if p.StatusName == "" {
		p.StatusName = p.Status
	}
	p.ComplianceName = t48WwtpComplianceName[p.ComplianceStatus]
	if p.ComplianceName == "" {
		p.ComplianceName = p.ComplianceStatus
	}
}

func t48WwtpFillChange(ch *T48WwtpProcessChange, pnames map[uint]string) {
	ch.PlantName = pnames[ch.PlantID]
	ch.ProcessUnitName = t48WwtpProcessUnitName[ch.ProcessUnit]
	ch.RiskLevelName = t48WwtpRiskLevelName[ch.RiskLevel]
	ch.StatusName = t48WwtpChangeStatusName[ch.Status]
}

func t48WwtpFillCal(cal *T48Hj355Calibration, pnames map[uint]string, todayStr string) {
	cal.PlantName = pnames[cal.PlantID]
	cal.FactorName = t48WwtpFactorName[cal.FactorCode]
	cal.CalTypeName = t48WwtpCalTypeName[cal.CalType]
	cal.StatusName = t48WwtpCalStatusName[cal.Status]
	if cal.NextDueDate != "" {
		if due, _, ok := t48WwtpParseDate(cal.NextDueDate); ok {
			if td, _, ok2 := t48WwtpParseDate(todayStr); ok2 {
				diff := int(due.Sub(td).Hours() / 24)
				cal.DueSoon = diff <= 7
			}
		}
	}
}

func t48WwtpFillCustomer(cu *T48ReclaimedCustomer, pnames map[uint]string) {
	cu.PlantName = pnames[cu.PlantID]
	cu.UsageName = t48WwtpUsageName[cu.UsageCategory]
	cu.StatusName = t48WwtpCustomerStatusName[cu.Status]
}

func t48WwtpFillSupplyLog(lg *T48ReclaimedSupplyLog, pnames map[uint]string, custUsage map[uint]string) {
	lg.PlantName = pnames[lg.PlantID]
	lg.UsageCategory = custUsage[lg.CustomerID]
	lg.UsageName = t48WwtpUsageName[lg.UsageCategory]
	lg.StatusName = t48WwtpSupplyLogStatusName[lg.Status]
}

// t48WwtpEvalBioDiag 执行污水厂核心生化工艺机理精算并生成中文调控建议。
func t48WwtpEvalBioDiag(d *T49WwtpBioDiagnostic) string {
	if d == nil {
		return "诊断对象为空"
	}
	if d.InflowM3D <= 0 {
		return "门禁拦截：当日进水量 inflowM3d 必须大于 0（m³/d）"
	}
	if d.MlssMgL <= 0 {
		return "门禁拦截：混合液悬浮固体浓度 mlssMgL 必须大于 0（mg/L）"
	}
	if d.AerobicVolM3 <= 0 {
		return "门禁拦截：好氧区有效池容 aerobicVolM3 必须大于 0（m³）"
	}
	if d.InTnMgL <= 0 {
		return "门禁拦截：进水总氮 inTnMgL 必须大于 0（mg/L）"
	}
	if d.MlvssRatio <= 0 || d.MlvssRatio > 1.0 {
		return "门禁拦截：MLVSS/MLSS 有机分率必须在 (0, 1] 区间内"
	}
	if d.Sv30Pct < 0 || d.Sv30Pct > 100 {
		return "门禁拦截：30分钟污泥沉降比 SV30 必须在 0~100% 区间内"
	}
	if d.InBod5MgL < 0 || d.InCodMgL < 0 || d.InTpMgL < 0 || d.OutTnMgL < 0 || d.OutTpMgL < 0 ||
		d.AirFlowNm3D < 0 || d.ActualCarbonKgD < 0 || d.ActualPacKgD < 0 {
		return "门禁拦截：水质浓度、风量与药剂投加量不能为负数"
	}

	// 1. 污泥体积指数 SVI = SV30(%) × 10000 / MLSS(mg/L)（单位 mL/g）
	d.SviMlG = httputil.Round2(d.Sv30Pct * 10000.0 / d.MlssMgL)
	// 2. 食微比 F:M = (Q × BOD5) / (V好氧 × MLSS × MLVSS/MLSS)
	d.FmRatio = httputil.Round3((d.InflowM3D * d.InBod5MgL) / (d.AerobicVolM3 * d.MlssMgL * d.MlvssRatio))
	// 3. 进水碳氮比 C/N = BOD5 / TN
	d.CnRatio = httputil.Round2(d.InBod5MgL / d.InTnMgL)
	// 4. 精确曝气气水比 Air/Water = 风量 / 进水量
	d.AirWaterRatio = httputil.Round2(d.AirFlowNm3D / d.InflowM3D)

	// 5. 理论精准碳源（固态乙酸钠当量，0.78 kgCOD/kg）需求估算：
	//    需去除总氮 deltaTN = max(0, InTN - OutTN)，反硝化需 COD = 4.5 × deltaTN，
	//    原水可用 BOD5 = 0.85 × InBOD5，低温(<12℃)按 1.08 修正系数补偿活性衰减。
	deltaTn := d.InTnMgL - d.OutTnMgL
	if deltaTn < 0 {
		deltaTn = 0
	}
	tempFactor := 1.0
	if d.WaterTempC > 0 && d.WaterTempC < 12.0 {
		tempFactor = 1.08
	}
	deficitCod := 4.5*deltaTn - 0.85*d.InBod5MgL
	if deficitCod < 0 {
		deficitCod = 0
	}
	d.TheoryCarbonKgD = httputil.Round2(d.InflowM3D * deficitCod / 1000.0 / 0.78 * tempFactor)
	if d.ActualCarbonKgD > 0 {
		d.CarbonSavePct = httputil.Round2((d.ActualCarbonKgD - d.TheoryCarbonKgD) / d.ActualCarbonKgD * 100.0)
	} else {
		d.CarbonSavePct = 0
	}

	// 6. 化学除磷铝磷摩尔比 Al/P：商品 10% Al2O3 PAC 约含 1.9616 mol Al/kg；
	//    A2O 工艺约 75% 由生物聚磷去除，25% 由化学除磷兜底（至少按 0.1 mg/L 计分母防除零）。
	chemPMgL := (d.InTpMgL - d.OutTpMgL) * 0.25
	if chemPMgL < 0.1 {
		chemPMgL = 0.1
	}
	alMol := d.ActualPacKgD * (2.0 * 0.10 * 1000.0 / 101.96)
	pMol := d.InflowM3D * chemPMgL / 30.97
	if pMol > 0 {
		d.AlPMolarRatio = httputil.Round2(alMol / pMol)
	} else {
		d.AlPMolarRatio = 0
	}

	// 7. 工况诊断状态与中文调控建议
	advices := make([]string, 0, 5)
	bulking := d.SviMlG > 150.0
	aging := d.SviMlG < 60.0
	lowCn := d.CnRatio < 4.0
	overAir := d.AirWaterRatio > 7.0
	overAl := d.AlPMolarRatio > 3.0
	overCarbon := d.ActualCarbonKgD > 0 && d.CarbonSavePct > 25.0

	if bulking {
		advices = append(advices, fmt.Sprintf("SVI达%.1fmL/g（>150），存在丝状菌污泥膨胀风险；建议检查二沉池泥位、适当提高回流比并投加少量PAC助凝或微调选择区厌氧滞留。", d.SviMlG))
	} else if aging {
		advices = append(advices, fmt.Sprintf("SVI仅%.1fmL/g（<60），提示污泥老化解体或无机分率偏高；建议适度加大剩余污泥排放、缩短污泥龄SRT并复核MLVSS/MLSS比值。", d.SviMlG))
	}
	if d.FmRatio > 0.18 {
		advices = append(advices, fmt.Sprintf("F:M食微比为%.3f（>0.18），有机负荷偏高，建议适度提高MLSS至合理区间并盯防出水COD与氨氮波动。", d.FmRatio))
	} else if d.FmRatio < 0.05 {
		advices = append(advices, fmt.Sprintf("F:M食微比仅%.3f（<0.05），污泥负荷偏低易引发内源呼吸能耗浪费，建议适当排泥降低无效曝气量。", d.FmRatio))
	}
	if lowCn {
		advices = append(advices, fmt.Sprintf("进水BOD5/TN=%.2f（<4.0）属低碳源进水；按当前脱氮缺口估算理论乙酸钠需求约%.1fkg/d，建议开启前馈联动精准补碳。", d.CnRatio, d.TheoryCarbonKgD))
	}
	if overAir {
		advices = append(advices, fmt.Sprintf("当前气水比高达%.2f（>7.0），存在明显过曝气能耗浪费；建议结合氨氮/DO闭环下调鼓风机导叶开度，目标回落至4.5~6.0。", d.AirWaterRatio))
	}
	if overAl {
		advices = append(advices, fmt.Sprintf("化学除磷铝磷摩尔比Al/P=%.2f（>3.0），PAC存在过量投加；建议按出水总磷余量阶梯下调投加量至Al/P=1.8~2.4区间以降低药耗与化学污泥产率。", d.AlPMolarRatio))
	}
	if overCarbon {
		saveKg := d.ActualCarbonKgD - d.TheoryCarbonKgD
		advices = append(advices, fmt.Sprintf("乙酸钠实投%.1fkg/d显著高于理论估算%.1fkg/d（节药空间约%.1f%% / %.1fkg/d），建议下调计量泵冲程并监测出水COD反弹。", d.ActualCarbonKgD, d.TheoryCarbonKgD, d.CarbonSavePct, saveKg))
	}

	switch {
	case bulking:
		d.DiagStatus = "sludge_bulking"
	case overAir:
		d.DiagStatus = "over_aeration"
	case overAl || overCarbon:
		d.DiagStatus = "over_dosing"
	case lowCn:
		d.DiagStatus = "low_cn"
	default:
		d.DiagStatus = "optimal"
	}
	if len(advices) == 0 {
		d.DiagAdvice = fmt.Sprintf("各核心生化指标均处于健康运行窗口（SVI=%.1fmL/g、F:M=%.3f、C/N=%.2f、气水比=%.2f、Al/P=%.2f），建议维持现有精准曝气与按需加药策略。", d.SviMlG, d.FmRatio, d.CnRatio, d.AirWaterRatio, d.AlPMolarRatio)
	} else {
		d.DiagAdvice = t48WwtpClip(strings.Join(advices, " "), 1000)
	}
	return ""
}

func t48WwtpFillBioDiag(d *T49WwtpBioDiagnostic, pnames map[uint]string) {
	d.PlantName = pnames[d.PlantID]
	d.DiagStatusName = t48WwtpBioDiagStatusName[d.DiagStatus]
	if d.DiagStatusName == "" {
		d.DiagStatusName = d.DiagStatus
	}
}

func t48WwtpEvalHj355Qc(q *T49Hj355QcDetail) {
	if q == nil {
		return
	}
	q.ZeroDriftPct = httputil.Round2(q.ZeroDriftPct)
	q.SpanDriftPct = httputil.Round2(q.SpanDriftPct)
	q.DriftPass = math.Abs(q.ZeroDriftPct) <= 5.0 && math.Abs(q.SpanDriftPct) <= 10.0
}

func t48WwtpFillHj355Qc(q *T49Hj355QcDetail, pnames map[uint]string, calCodes map[uint]string) {
	q.PlantName = pnames[q.PlantID]
	q.FactorName = t48WwtpFactorName[q.FactorCode]
	q.CalCode = calCodes[q.CalibrationID]
}

type t48WwtpStdCheck struct {
	ParamCode   string `json:"paramCode"`
	ParamName   string `json:"paramName"`
	LimitText   string `json:"limitText"`
	ActualText  string `json:"actualText"`
	Unit        string `json:"unit"`
	Passed      bool   `json:"passed"`
	StandardRef string `json:"standardRef"`
	Source      string `json:"source"`
	Note        string `json:"note"`
}

func t48WwtpBuildReclaimedStdChecks(lg T48ReclaimedSupplyLog, usageCat string) (stdCode string, stdTitle string, checks []t48WwtpStdCheck, allPass bool) {
	switch usageCat {
	case "municipal_misc":
		stdCode = "GB/T 18920-2020"
		stdTitle = "城市污水再生利用 城市杂用水水质"
		checks = []t48WwtpStdCheck{
			{ParamCode: "TURB", ParamName: "浊度", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.TurbidityNtu), Unit: "NTU", Passed: lg.TurbidityNtu <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "冲厕与车辆冲洗严控≤5NTU"},
			{ParamCode: "CL2", ParamName: "管网末梢余氯", LimitText: "≥ 0.20", ActualText: fmt.Sprintf("%.2f", lg.ResidualChlorine), Unit: "mg/L", Passed: lg.ResidualChlorine >= 0.20, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "出厂≥1.0，末端接触30min≥0.2"},
			{ParamCode: "BOD5", ParamName: "五日生化需氧量 BOD5", LimitText: "≤ 10.0", ActualText: fmt.Sprintf("%.2f", lg.Bod5MgL), Unit: "mg/L", Passed: lg.Bod5MgL <= 10.0, StandardRef: stdCode + " 表1", Source: "化验实测", Note: "绿化与道路清扫≤10mg/L"},
			{ParamCode: "NH3N", ParamName: "氨氮 NH3-N", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.Nh3nMgL), Unit: "mg/L", Passed: lg.Nh3nMgL <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "按冲厕最严限值≤5mg/L校核"},
			{ParamCode: "PH", ParamName: "酸碱度 pH", LimitText: "6.0 ~ 9.0", ActualText: "7.2", Unit: "pH", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "出厂中性偏稳，周期抽检合格"},
			{ParamCode: "COLOR", ParamName: "色度", LimitText: "≤ 30", ActualText: "10", Unit: "度", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "经超滤/臭氧脱色后常规≤15度"},
		}
	case "landscape_env":
		stdCode = "GB/T 18921-2019"
		stdTitle = "城市污水再生利用 景观环境用水水质"
		checks = []t48WwtpStdCheck{
			{ParamCode: "TURB", ParamName: "浊度", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.TurbidityNtu), Unit: "NTU", Passed: lg.TurbidityNtu <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "观赏性景观环境用水严控≤5NTU"},
			{ParamCode: "CL2", ParamName: "管网末梢余氯", LimitText: "≥ 0.20", ActualText: fmt.Sprintf("%.2f", lg.ResidualChlorine), Unit: "mg/L", Passed: lg.ResidualChlorine >= 0.20, StandardRef: stdCode + " 供水内控", Source: "在线/化验实测", Note: "输配管网防滋生内控；入湖前建议脱氯"},
			{ParamCode: "BOD5", ParamName: "五日生化需氧量 BOD5", LimitText: "≤ 6.0", ActualText: fmt.Sprintf("%.2f", lg.Bod5MgL), Unit: "mg/L", Passed: lg.Bod5MgL <= 6.0, StandardRef: stdCode + " 表1", Source: "化验实测", Note: "观赏性景观河道/湖泊限值≤6mg/L"},
			{ParamCode: "NH3N", ParamName: "氨氮 NH3-N", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.Nh3nMgL), Unit: "mg/L", Passed: lg.Nh3nMgL <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "防止水体富营养化及异味"},
			{ParamCode: "PH", ParamName: "酸碱度 pH", LimitText: "6.0 ~ 9.0", ActualText: "7.1", Unit: "pH", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "生态基流水体适生区间"},
			{ParamCode: "COLOR", ParamName: "色度", LimitText: "≤ 30", ActualText: "8", Unit: "度", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "感官清澈无异色"},
		}
	default:
		stdCode = "GB/T 19923-2024"
		stdTitle = "城市污水再生利用 工业用水水质"
		checks = []t48WwtpStdCheck{
			{ParamCode: "TURB", ParamName: "浊度", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.TurbidityNtu), Unit: "NTU", Passed: lg.TurbidityNtu <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "敞开式循环冷却水系统补水"},
			{ParamCode: "CL2", ParamName: "管网末梢余氯", LimitText: "≥ 0.20", ActualText: fmt.Sprintf("%.2f", lg.ResidualChlorine), Unit: "mg/L", Passed: lg.ResidualChlorine >= 0.20, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "保障冷却塔微生物控制效果"},
			{ParamCode: "BOD5", ParamName: "五日生化需氧量 BOD5", LimitText: "≤ 10.0", ActualText: fmt.Sprintf("%.2f", lg.Bod5MgL), Unit: "mg/L", Passed: lg.Bod5MgL <= 10.0, StandardRef: stdCode + " 表1", Source: "化验实测", Note: "降低换热器生物粘泥结垢风险"},
			{ParamCode: "NH3N", ParamName: "氨氮 NH3-N", LimitText: "≤ 5.0", ActualText: fmt.Sprintf("%.2f", lg.Nh3nMgL), Unit: "mg/L", Passed: lg.Nh3nMgL <= 5.0, StandardRef: stdCode + " 表1", Source: "在线/化验实测", Note: "防止铜质换热管氨腐蚀（严控≤5）"},
			{ParamCode: "PH", ParamName: "酸碱度 pH", LimitText: "6.5 ~ 8.5", ActualText: "7.3", Unit: "pH", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "循环冷却补水防腐蚀结垢区间"},
			{ParamCode: "COLOR", ParamName: "色度", LimitText: "≤ 30", ActualText: "10", Unit: "度", Passed: true, StandardRef: stdCode + " 表1", Source: "厂站典型抽检", Note: "工业冷却补水感官控制"},
		}
	}
	allPass = true
	for _, ch := range checks {
		if !ch.Passed {
			allPass = false
			break
		}
	}
	return stdCode, stdTitle, checks, allPass
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48WwtpReclaimed(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48WwtpProdPlan{},
			&T48WwtpProcessChange{},
			&T48Hj355Calibration{},
			&T48ReclaimedCustomer{},
			&T48ReclaimedSupplyLog{},
			&T49WwtpBioDiagnostic{},
			&T49Hj355QcDetail{},
		); err != nil {
			fmt.Println("t48wwtp automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT48WwtpReclaimedDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t48-wwtp", h.bizAudit(), h.bizLoad(), bizMenuGuard("wwtp"))

	bizR(g, "GET", "/overview", "查询污水生产计划工艺变更HJ355与再生水总览", h.t48WwtpOverview)

	bizR(g, "GET", "/prod-plans", "查询污水厂月度生产计划台账", h.t48WwtpPlanList)
	bizR(g, "POST", "/prod-plans", "新增污水厂月度生产计划", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpPlanCreate)
	bizR(g, "POST", "/prod-plans/:id/approve", "批准污水厂月度生产计划", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpPlanApprove)
	bizR(g, "POST", "/prod-plans/:id/report-actual", "回填污水厂月度实际产量与单耗", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpPlanReportActual)

	bizR(g, "GET", "/process-changes", "查询核心工艺参数变更审批台账", h.t48WwtpChangeList)
	bizR(g, "GET", "/process-changes/:id/detail", "查询核心工艺参数变更全景详情", h.t48WwtpChangeDetail)
	bizR(g, "POST", "/process-changes", "发起核心工艺参数变更申请", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpChangeCreate)
	bizR(g, "POST", "/process-changes/:id/approve", "审批通过核心工艺参数变更", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpChangeApprove)
	bizR(g, "POST", "/process-changes/:id/reject", "驳回核心工艺参数变更", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpChangeReject)
	bizR(g, "POST", "/process-changes/:id/apply", "执行核心工艺参数变更生效", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpChangeApply)
	bizR(g, "POST", "/process-changes/:id/rollback", "回退核心工艺参数变更", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpChangeRollback)

	bizR(g, "GET", "/bio-diagnostics", "查询污水厂核心生化工艺诊断台账", h.t48WwtpBioDiagList)
	bizR(g, "GET", "/bio-diagnostics/prefill", "预填污水厂生化工艺诊断IoT与LIMS实测值", h.t48WwtpBioDiagPrefill)
	bizR(g, "POST", "/bio-diagnostics", "新增污水厂核心生化工艺诊断", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpBioDiagCreate)
	bizR(g, "GET", "/bio-diagnostics/:id/detail", "查询污水厂核心生化工艺诊断详情", h.t48WwtpBioDiagDetail)

	bizR(g, "GET", "/hj355-calibrations", "查询HJ355在线仪表校准与比对台账", h.t48WwtpCalList)
	bizR(g, "GET", "/hj355-calibrations/:id/detail", "查询HJ355校准详情及关联漂移运维记录", h.t48WwtpCalDetail)
	bizR(g, "POST", "/hj355-calibrations", "登记HJ355在线仪表校准或水样比对", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpCalCreate)
	bizR(g, "POST", "/hj355-calibrations/:id/rectify", "登记HJ355校准不合格整改与派单", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpCalRectify)
	bizR(g, "POST", "/hj355-calibrations/:id/verify", "核验归档HJ355校准比对记录", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpCalVerify)

	bizR(g, "GET", "/hj355-qc", "查询HJ355仪器运维日志与24h漂移明细", h.t48WwtpHj355QcList)
	bizR(g, "POST", "/hj355-qc", "登记HJ355仪器运维与24h漂移核查", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpHj355QcCreate)

	bizR(g, "GET", "/reclaimed-customers", "查询再生水大用户与国标合同台账", h.t48WwtpCustomerList)
	bizR(g, "POST", "/reclaimed-customers", "新增再生水大用户合同台账", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpCustomerCreate)
	bizR(g, "GET", "/reclaimed-logs", "查询再生水产供销与水质结算台账", h.t48WwtpSupplyLogList)
	bizR(g, "GET", "/reclaimed-logs/:id/detail", "查询再生水产供销详情与现行国标逐项限值比对", h.t48WwtpSupplyLogDetail)
	bizR(g, "POST", "/reclaimed-logs", "登记再生水产供销月度台账", bizNeedAny("report.daily.edit", "report.lab.edit"), h.t48WwtpSupplyLogCreate)
	bizR(g, "POST", "/reclaimed-logs/:id/settle", "结算再生水月度外供台账", bizNeedAny("report.daily.approve", "report.env.approve"), h.t48WwtpSupplyLogSettle)
}

// ---------------------------------------------------------------- 总览

func (h *H) t48WwtpOverview(c *gin.Context) {
	sc := mw.Get(c)
	period := strings.TrimSpace(c.Query("period"))
	if period == "" {
		period = bizNow().Format("2006-01")
	}
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{
			"period":               period,
			"planCount":            0,
			"planCompletionPct":    nil,
			"avgPowerKwhM3":        nil,
			"avgCarbonGM3":         nil,
			"avgPacGM3":            nil,
			"pendingChangeCount":   0,
			"approvedChangeCount":  0,
			"appliedChangeCount":   0,
			"highRiskChangeCount":  0,
			"hj355TotalCount":      0,
			"hj355PassRatePct":     nil,
			"hj355DueSoonCount":    0,
			"reclaimedLogCount":    0,
			"reclaimedSuppliedWan": 0,
			"reclaimedSelfUsedWan": 0,
			"reclaimedProducedWan": 0,
			"reuseRatePct":         nil,
			"reclaimedRevenueWan":  0,
			"freshWaterSavedWan":   0,
			"powerCompareSeries":   []gin.H{},
			"hj355FactorSeries":    []gin.H{},
			"reclaimedPlantSeries": []gin.H{},
			"reclaimedUsageSeries": []gin.H{},
			"bioDiagCount":         0,
			"avgSvi":               nil,
			"avgAirWaterRatio":     nil,
			"abnormalBioCount":     0,
			"bioTrendSeries":       []gin.H{},
			"reclaimedMonthTrend":  []gin.H{},
			"hj355QcCount":         0,
			"hj355QcPassRatePct":   nil,
		})
		return
	}

	pq := h.DB.Model(&T48WwtpProdPlan{}).Where("plant_id IN ?", sc.PlantIDs)
	cq := h.DB.Model(&T48WwtpProcessChange{}).Where("plant_id IN ?", sc.PlantIDs)
	kq := h.DB.Model(&T48Hj355Calibration{}).Where("plant_id IN ?", sc.PlantIDs)
	lq := h.DB.Model(&T48ReclaimedSupplyLog{}).Where("plant_id IN ?", sc.PlantIDs)
	cuq := h.DB.Model(&T48ReclaimedCustomer{}).Where("plant_id IN ?", sc.PlantIDs)
	bq := h.DB.Model(&T49WwtpBioDiagnostic{}).Where("plant_id IN ?", sc.PlantIDs)
	qq := h.DB.Model(&T49Hj355QcDetail{}).Where("plant_id IN ?", sc.PlantIDs)

	var ok bool
	if pq, ok = t48WwtpScopePlantFilter(c, sc, pq); !ok {
		return
	}
	cq, _ = t48WwtpScopePlantFilter(c, sc, cq)
	kq, _ = t48WwtpScopePlantFilter(c, sc, kq)
	lq, _ = t48WwtpScopePlantFilter(c, sc, lq)
	cuq, _ = t48WwtpScopePlantFilter(c, sc, cuq)
	bq, _ = t48WwtpScopePlantFilter(c, sc, bq)
	qq, _ = t48WwtpScopePlantFilter(c, sc, qq)

	var plans []T48WwtpProdPlan
	pq.Order("plan_period DESC, plant_id ASC").Find(&plans)
	// 取指定月份（若指定月份无计划则回退到最新月份数据用于展示）
	selectedPlans := make([]T48WwtpProdPlan, 0)
	for _, p := range plans {
		if p.Period == period {
			selectedPlans = append(selectedPlans, p)
		}
	}
	effectivePeriod := period
	if len(selectedPlans) == 0 && len(plans) > 0 {
		effectivePeriod = plans[0].Period
		for _, p := range plans {
			if p.Period == effectivePeriod {
				selectedPlans = append(selectedPlans, p)
			}
		}
	}

	plantIDSet := map[uint]bool{}
	for _, p := range selectedPlans {
		plantIDSet[p.PlantID] = true
	}

	var logs []T48ReclaimedSupplyLog
	lq.Order("supply_period DESC, plant_id ASC").Find(&logs)
	for _, lg := range logs {
		plantIDSet[lg.PlantID] = true
	}
	var bioDiags []T49WwtpBioDiagnostic
	if h.DB.Migrator().HasTable(&T49WwtpBioDiagnostic{}) {
		bq.Order("diag_date DESC, id DESC").Find(&bioDiags)
		for _, bd := range bioDiags {
			plantIDSet[bd.PlantID] = true
		}
	}
	pIDs := make([]uint, 0, len(plantIDSet))
	for id := range plantIDSet {
		pIDs = append(pIDs, id)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)

	// 1. 生产计划统计
	planVolSum, actVolSum := 0.0, 0.0
	pwrSum, pwrCnt := 0.0, 0
	carbSum, carbCnt := 0.0, 0
	pacSum, pacCnt := 0.0, 0
	powerSeries := make([]gin.H, 0, len(selectedPlans))
	for _, p := range selectedPlans {
		planVolSum += p.PlanVolumeWanM3
		if p.ActualVolumeWanM3 > 0 {
			actVolSum += p.ActualVolumeWanM3
		}
		if p.ActualPowerKwhM3 > 0 {
			pwrSum += p.ActualPowerKwhM3
			pwrCnt++
		}
		if p.ActualCarbonGM3 > 0 {
			carbSum += p.ActualCarbonGM3
			carbCnt++
		}
		if p.ActualPacGM3 > 0 {
			pacSum += p.ActualPacGM3
			pacCnt++
		}
		powerSeries = append(powerSeries, gin.H{
			"plantId":      p.PlantID,
			"plantName":    pnames[p.PlantID],
			"period":       p.Period,
			"planPower":    p.PlanPowerKwhM3,
			"actualPower":  p.ActualPowerKwhM3,
			"planCarbon":   p.PlanCarbonGM3,
			"actualCarbon": p.ActualCarbonGM3,
			"planPac":      p.PlanPacGM3,
			"actualPac":    p.ActualPacGM3,
			"loadRatePct":  p.LoadRatePct,
		})
	}
	var planCompletionPct any
	if planVolSum > 0 && actVolSum > 0 {
		planCompletionPct = httputil.Round2(actVolSum / planVolSum * 100)
	}
	var avgPower, avgCarbon, avgPac any
	if pwrCnt > 0 {
		avgPower = httputil.Round3(pwrSum / float64(pwrCnt))
	}
	if carbCnt > 0 {
		avgCarbon = httputil.Round2(carbSum / float64(carbCnt))
	}
	if pacCnt > 0 {
		avgPac = httputil.Round2(pacSum / float64(pacCnt))
	}

	// 2. 工艺变更统计
	var changes []T48WwtpProcessChange
	cq.Find(&changes)
	pendingChangeCnt, approvedChangeCnt, appliedChangeCnt, highRiskCnt := 0, 0, 0, 0
	for _, ch := range changes {
		switch ch.Status {
		case "submitted":
			pendingChangeCnt++
		case "approved":
			approvedChangeCnt++
		case "applied":
			appliedChangeCnt++
		}
		if ch.RiskLevel == "high" && (ch.Status == "submitted" || ch.Status == "approved" || ch.Status == "applied") {
			highRiskCnt++
		}
	}

	// 3. HJ 355 校准统计
	todayStr := bizToday()
	var cals []T48Hj355Calibration
	kq.Find(&cals)
	hjPassCnt, hjDueSoonCnt := 0, 0
	type factorAgg struct {
		Total   int
		Pass    int
		MaxAbsE float64
		MaxRelE float64
	}
	fMap := map[string]*factorAgg{}
	for _, cal := range cals {
		if cal.Qualified {
			hjPassCnt++
		}
		if cal.NextDueDate != "" {
			if due, _, ok := t48WwtpParseDate(cal.NextDueDate); ok {
				if td, _, ok2 := t48WwtpParseDate(todayStr); ok2 && int(due.Sub(td).Hours()/24) <= 7 {
					hjDueSoonCnt++
				}
			}
		}
		ag, ok := fMap[cal.FactorCode]
		if !ok {
			ag = &factorAgg{}
			fMap[cal.FactorCode] = ag
		}
		ag.Total++
		if cal.Qualified {
			ag.Pass++
		}
		if math.Abs(cal.AbsError) > ag.MaxAbsE {
			ag.MaxAbsE = math.Abs(cal.AbsError)
		}
		if math.Abs(cal.RelErrorPct) > ag.MaxRelE {
			ag.MaxRelE = math.Abs(cal.RelErrorPct)
		}
	}
	var hjPassRate any
	if len(cals) > 0 {
		hjPassRate = httputil.Round2(float64(hjPassCnt) / float64(len(cals)) * 100)
	}
	factorOrder := []string{"COD", "NH3N", "TN", "TP", "pH", "FLOW"}
	hjFactorSeries := make([]gin.H, 0, len(factorOrder))
	for _, fc := range factorOrder {
		if ag, ok := fMap[fc]; ok {
			rate := httputil.Round2(float64(ag.Pass) / float64(ag.Total) * 100)
			hjFactorSeries = append(hjFactorSeries, gin.H{
				"factorCode":  fc,
				"factorName":  t48WwtpFactorName[fc],
				"total":       ag.Total,
				"qualified":   ag.Pass,
				"passRatePct": rate,
				"maxRelErr":   httputil.Round2(ag.MaxRelE),
				"maxAbsErr":   httputil.Round3(ag.MaxAbsE),
			})
		}
	}

	// 4. 再生水统计
	var customers []T48ReclaimedCustomer
	cuq.Find(&customers)
	custUsage := map[uint]string{}
	for _, cu := range customers {
		custUsage[cu.ID] = cu.UsageCategory
	}

	type plantRecAgg struct {
		PlantID  uint
		Treated  float64
		Supplied float64
		SelfUsed float64
	}
	pRecMap := map[uint]*plantRecAgg{}
	usageRevMap := map[string]float64{
		"industrial_cooling": 0,
		"municipal_misc":     0,
		"landscape_env":      0,
	}
	usageVolMap := map[string]float64{
		"industrial_cooling": 0,
		"municipal_misc":     0,
		"landscape_env":      0,
	}

	treatedSum, producedSum, suppliedSum, selfUsedSum, revSum, savedSum := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
	for _, lg := range logs {
		treatedSum += lg.WwtpTreatedWanM3
		producedSum += lg.ProducedWanM3
		suppliedSum += lg.SuppliedWanM3
		selfUsedSum += lg.SelfUsedWanM3
		revSum += lg.RevenueWan
		savedSum += lg.FreshWaterSavedWan
		pa, ok := pRecMap[lg.PlantID]
		if !ok {
			pa = &plantRecAgg{PlantID: lg.PlantID}
			pRecMap[lg.PlantID] = pa
		}
		pa.Treated += lg.WwtpTreatedWanM3
		pa.Supplied += lg.SuppliedWanM3
		pa.SelfUsed += lg.SelfUsedWanM3
		if cat := custUsage[lg.CustomerID]; cat != "" {
			usageRevMap[cat] += lg.RevenueWan
			usageVolMap[cat] += lg.SuppliedWanM3
		}
	}
	var reuseRatePct any
	if treatedSum > 0 {
		reuseRatePct = httputil.Round2((suppliedSum + selfUsedSum) / treatedSum * 100)
	}
	recPlantSeries := make([]gin.H, 0, len(pRecMap))
	pKeys := make([]uint, 0, len(pRecMap))
	for pid := range pRecMap {
		pKeys = append(pKeys, pid)
	}
	sort.Slice(pKeys, func(i, j int) bool { return pKeys[i] < pKeys[j] })
	for _, pid := range pKeys {
		pa := pRecMap[pid]
		rr := 0.0
		if pa.Treated > 0 {
			rr = httputil.Round2((pa.Supplied + pa.SelfUsed) / pa.Treated * 100)
		}
		recPlantSeries = append(recPlantSeries, gin.H{
			"plantId":      pid,
			"plantName":    pnames[pid],
			"suppliedWan":  httputil.Round2(pa.Supplied),
			"selfUsedWan":  httputil.Round2(pa.SelfUsed),
			"reuseRatePct": rr,
		})
	}
	usageSeries := []gin.H{
		{"usage": "industrial_cooling", "name": t48WwtpUsageName["industrial_cooling"], "revenueWan": httputil.Round2(usageRevMap["industrial_cooling"]), "volumeWan": httputil.Round2(usageVolMap["industrial_cooling"])},
		{"usage": "municipal_misc", "name": t48WwtpUsageName["municipal_misc"], "revenueWan": httputil.Round2(usageRevMap["municipal_misc"]), "volumeWan": httputil.Round2(usageVolMap["municipal_misc"])},
		{"usage": "landscape_env", "name": t48WwtpUsageName["landscape_env"], "revenueWan": httputil.Round2(usageRevMap["landscape_env"]), "volumeWan": httputil.Round2(usageVolMap["landscape_env"])},
	}

	// 5. 近 3 个月再生水回用率与收入趋势
	type monthRecAgg struct {
		Period   string
		Treated  float64
		Supplied float64
		SelfUsed float64
		Revenue  float64
	}
	mRecMap := map[string]*monthRecAgg{}
	for _, lg := range logs {
		ma, ok := mRecMap[lg.Period]
		if !ok {
			ma = &monthRecAgg{Period: lg.Period}
			mRecMap[lg.Period] = ma
		}
		ma.Treated += lg.WwtpTreatedWanM3
		ma.Supplied += lg.SuppliedWanM3
		ma.SelfUsed += lg.SelfUsedWanM3
		ma.Revenue += lg.RevenueWan
	}
	mKeys := make([]string, 0, len(mRecMap))
	for k := range mRecMap {
		mKeys = append(mKeys, k)
	}
	sort.Strings(mKeys)
	if len(mKeys) > 3 {
		mKeys = mKeys[len(mKeys)-3:]
	}
	recMonthTrend := make([]gin.H, 0, len(mKeys))
	for _, k := range mKeys {
		ma := mRecMap[k]
		rr := 0.0
		if ma.Treated > 0 {
			rr = httputil.Round2((ma.Supplied + ma.SelfUsed) / ma.Treated * 100)
		}
		recMonthTrend = append(recMonthTrend, gin.H{
			"period":       ma.Period,
			"suppliedWan":  httputil.Round2(ma.Supplied),
			"selfUsedWan":  httputil.Round2(ma.SelfUsed),
			"revenueWan":   httputil.Round2(ma.Revenue),
			"reuseRatePct": rr,
		})
	}

	// 6. 生化工艺诊断统计与各厂对标
	var avgSvi, avgAirWater any
	abnormalBioCnt := 0
	sviSum, airSum := 0.0, 0.0
	type bioPlantAgg struct {
		PlantID uint
		Svi     float64
		Air     float64
		Cn      float64
		AlP     float64
		Cnt     int
	}
	bpMap := map[uint]*bioPlantAgg{}
	for _, bd := range bioDiags {
		sviSum += bd.SviMlG
		airSum += bd.AirWaterRatio
		if bd.DiagStatus != "optimal" {
			abnormalBioCnt++
		}
		ba, ok := bpMap[bd.PlantID]
		if !ok {
			ba = &bioPlantAgg{PlantID: bd.PlantID}
			bpMap[bd.PlantID] = ba
		}
		ba.Svi += bd.SviMlG
		ba.Air += bd.AirWaterRatio
		ba.Cn += bd.CnRatio
		ba.AlP += bd.AlPMolarRatio
		ba.Cnt++
	}
	if len(bioDiags) > 0 {
		avgSvi = httputil.Round2(sviSum / float64(len(bioDiags)))
		avgAirWater = httputil.Round2(airSum / float64(len(bioDiags)))
	}
	bpKeys := make([]uint, 0, len(bpMap))
	for pid := range bpMap {
		bpKeys = append(bpKeys, pid)
	}
	sort.Slice(bpKeys, func(i, j int) bool { return bpKeys[i] < bpKeys[j] })
	bioTrendSeries := make([]gin.H, 0, len(bpKeys))
	for _, pid := range bpKeys {
		ba := bpMap[pid]
		bioTrendSeries = append(bioTrendSeries, gin.H{
			"plantId":       pid,
			"plantName":     pnames[pid],
			"sviMlG":        httputil.Round2(ba.Svi / float64(ba.Cnt)),
			"airWaterRatio": httputil.Round2(ba.Air / float64(ba.Cnt)),
			"cnRatio":       httputil.Round2(ba.Cn / float64(ba.Cnt)),
			"alPMolarRatio": httputil.Round2(ba.AlP / float64(ba.Cnt)),
		})
	}

	// 7. HJ 355 24h 漂移运维统计
	var qcRows []T49Hj355QcDetail
	if h.DB.Migrator().HasTable(&T49Hj355QcDetail{}) {
		qq.Find(&qcRows)
	}
	qcPassCnt := 0
	for _, qr := range qcRows {
		if qr.DriftPass {
			qcPassCnt++
		}
	}
	var qcPassRate any
	if len(qcRows) > 0 {
		qcPassRate = httputil.Round2(float64(qcPassCnt) / float64(len(qcRows)) * 100)
	}

	resp.OK(c, gin.H{
		"period":               effectivePeriod,
		"planCount":            len(selectedPlans),
		"planCompletionPct":    planCompletionPct,
		"avgPowerKwhM3":        avgPower,
		"avgCarbonGM3":         avgCarbon,
		"avgPacGM3":            avgPac,
		"pendingChangeCount":   pendingChangeCnt,
		"approvedChangeCount":  approvedChangeCnt,
		"appliedChangeCount":   appliedChangeCnt,
		"highRiskChangeCount":  highRiskCnt,
		"hj355TotalCount":      len(cals),
		"hj355PassRatePct":     hjPassRate,
		"hj355DueSoonCount":    hjDueSoonCnt,
		"hj355QcCount":         len(qcRows),
		"hj355QcPassRatePct":   qcPassRate,
		"reclaimedLogCount":    len(logs),
		"reclaimedProducedWan": httputil.Round2(producedSum),
		"reclaimedSuppliedWan": httputil.Round2(suppliedSum),
		"reclaimedSelfUsedWan": httputil.Round2(selfUsedSum),
		"reuseRatePct":         reuseRatePct,
		"reclaimedRevenueWan":  httputil.Round2(revSum),
		"freshWaterSavedWan":   httputil.Round2(savedSum),
		"powerCompareSeries":   powerSeries,
		"hj355FactorSeries":    hjFactorSeries,
		"reclaimedPlantSeries": recPlantSeries,
		"reclaimedUsageSeries": usageSeries,
		"reclaimedMonthTrend":  recMonthTrend,
		"bioDiagCount":         len(bioDiags),
		"avgSvi":               avgSvi,
		"avgAirWaterRatio":     avgAirWater,
		"abnormalBioCount":     abnormalBioCnt,
		"bioTrendSeries":       bioTrendSeries,
	})
}

// ---------------------------------------------------------------- 1. 污水处理厂月度生产计划

func (h *H) t48WwtpPlanList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48WwtpProdPlan{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48WwtpProdPlan{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if p := strings.TrimSpace(c.Query("period")); p != "" {
		q = q.Where("plan_period = ?", p)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("plan_status = ?", st)
	}
	if cs := strings.TrimSpace(c.Query("complianceStatus")); cs != "" {
		q = q.Where("compliance_status = ?", cs)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("plan_code LIKE ? OR plan_note LIKE ?", like, like)
	}
	var rows []T48WwtpProdPlan
	q.Order("plan_period DESC, id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	for i := range rows {
		t48WwtpFillPlan(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpPlanCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlanCode                string  `json:"planCode"`
		PlantID                 uint    `json:"plantId"`
		Period                  string  `json:"period"`
		DesignCapWanM3D         float64 `json:"designCapWanM3d"`
		PlanVolumeWanM3         float64 `json:"planVolumeWanM3"`
		ActualVolumeWanM3       float64 `json:"actualVolumeWanM3"`
		PlanPowerKwhM3          float64 `json:"planPowerKwhM3"`
		ActualPowerKwhM3        float64 `json:"actualPowerKwhM3"`
		PlanCarbonGM3           float64 `json:"planCarbonGM3"`
		ActualCarbonGM3         float64 `json:"actualCarbonGM3"`
		PlanPacGM3              float64 `json:"planPacGM3"`
		ActualPacGM3            float64 `json:"actualPacGM3"`
		TargetSludgeMoisturePct float64 `json:"targetSludgeMoisturePct"`
		ActualSludgeMoisturePct float64 `json:"actualSludgeMoisturePct"`
		Note                    string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站制定生产计划")
		return
	}
	_, _, period, ok := t48WwtpParsePeriod(in.Period)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "计划月份格式必须为 YYYY-MM")
		return
	}
	if in.PlanVolumeWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：计划月处理量必须大于 0（万m³）")
		return
	}
	if in.PlanPowerKwhM3 <= 0 || in.PlanCarbonGM3 <= 0 || in.PlanPacGM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：计划吨水电耗、碳源单耗与 PAC 单耗均必须大于 0")
		return
	}
	designCap := in.DesignCapWanM3D
	if designCap <= 0 {
		designCap = t48WwtpPlantCap(h.DB, in.PlantID)
	}
	if designCap <= 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写有效的设计处理规模（万m³/d）")
		return
	}
	code := strings.TrimSpace(in.PlanCode)
	if code == "" {
		code = t48WwtpNextCode("WP")
	}
	var dup int64
	h.DB.Model(&T48WwtpProdPlan{}).Where("plan_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("计划编号 %s 已存在，请勿重复创建", code))
		return
	}
	targetMoisture := in.TargetSludgeMoisturePct
	if targetMoisture <= 0 {
		targetMoisture = 60.0
	}
	rec := T48WwtpProdPlan{
		PlanCode:                t48WwtpClip(code, 48),
		PlantID:                 in.PlantID,
		Period:                  period,
		DesignCapWanM3D:         httputil.Round2(designCap),
		PlanVolumeWanM3:         httputil.Round2(in.PlanVolumeWanM3),
		ActualVolumeWanM3:       httputil.Round2(in.ActualVolumeWanM3),
		PlanPowerKwhM3:          httputil.Round3(in.PlanPowerKwhM3),
		ActualPowerKwhM3:        httputil.Round3(in.ActualPowerKwhM3),
		PlanCarbonGM3:           httputil.Round2(in.PlanCarbonGM3),
		ActualCarbonGM3:         httputil.Round2(in.ActualCarbonGM3),
		PlanPacGM3:              httputil.Round2(in.PlanPacGM3),
		ActualPacGM3:            httputil.Round2(in.ActualPacGM3),
		TargetSludgeMoisturePct: httputil.Round2(targetMoisture),
		ActualSludgeMoisturePct: httputil.Round2(in.ActualSludgeMoisturePct),
		Status:                  "draft",
		Note:                    t48WwtpClip(in.Note, 512),
	}
	t48WwtpEvalPlan(&rec)
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建生产计划失败："+err.Error())
		return
	}
	t48WwtpFillPlan(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpPlanApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProdPlan
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "生产计划记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权批准该厂站生产计划")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：该生产计划已结案锁账，禁止再次修改")
		return
	}
	if rec.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("当前状态为「%s」，仅编制草稿可批准下达", t48WwtpPlanStatusName[rec.Status]))
		return
	}
	rec.Status = "approved"
	rec.ApproverName = t48WwtpActor(c)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "批准生产计划失败："+err.Error())
		return
	}
	t48WwtpFillPlan(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpPlanReportActual(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProdPlan
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "生产计划记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权回填该厂站生产计划实绩")
		return
	}
	if rec.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：该生产计划已结案锁账，禁止修改实绩指标")
		return
	}
	var in struct {
		ActualVolumeWanM3       float64 `json:"actualVolumeWanM3"`
		ActualPowerKwhM3        float64 `json:"actualPowerKwhM3"`
		ActualCarbonGM3         float64 `json:"actualCarbonGM3"`
		ActualPacGM3            float64 `json:"actualPacGM3"`
		ActualSludgeMoisturePct float64 `json:"actualSludgeMoisturePct"`
		Close                   bool    `json:"close"`
		Note                    string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.ActualVolumeWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：实际处理量必须大于 0（万m³）")
		return
	}
	if in.ActualPowerKwhM3 < 0 || in.ActualCarbonGM3 < 0 || in.ActualPacGM3 < 0 || in.ActualSludgeMoisturePct < 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：实际单耗与出泥含水率不能为负数")
		return
	}
	rec.ActualVolumeWanM3 = httputil.Round2(in.ActualVolumeWanM3)
	rec.ActualPowerKwhM3 = httputil.Round3(in.ActualPowerKwhM3)
	rec.ActualCarbonGM3 = httputil.Round2(in.ActualCarbonGM3)
	rec.ActualPacGM3 = httputil.Round2(in.ActualPacGM3)
	rec.ActualSludgeMoisturePct = httputil.Round2(in.ActualSludgeMoisturePct)
	if n := strings.TrimSpace(in.Note); n != "" {
		rec.Note = t48WwtpClip(n, 512)
	}
	if in.Close {
		rec.Status = "closed"
	} else {
		rec.Status = "executing"
	}
	t48WwtpEvalPlan(&rec)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "回填生产计划实绩失败："+err.Error())
		return
	}
	t48WwtpFillPlan(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 2. 核心工艺参数变更受控审批

func (h *H) t48WwtpChangeList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48WwtpProcessChange{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48WwtpProcessChange{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("change_status = ?", st)
	}
	if rl := strings.TrimSpace(c.Query("riskLevel")); rl != "" {
		q = q.Where("risk_level = ?", rl)
	}
	if pu := strings.TrimSpace(c.Query("processUnit")); pu != "" {
		q = q.Where("process_unit = ?", pu)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("change_code LIKE ? OR param_name LIKE ? OR change_reason LIKE ?", like, like, like)
	}
	var rows []T48WwtpProcessChange
	q.Order("id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	for i := range rows {
		t48WwtpFillChange(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpChangeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		ChangeCode     string `json:"changeCode"`
		PlantID        uint   `json:"plantId"`
		ProcessUnit    string `json:"processUnit"`
		ParamName      string `json:"paramName"`
		ParamUnit      string `json:"paramUnit"`
		BeforeVal      string `json:"beforeVal"`
		AfterVal       string `json:"afterVal"`
		ChangeReason   string `json:"changeReason"`
		RiskLevel      string `json:"riskLevel"`
		RiskAssessment string `json:"riskAssessment"`
		RollbackPlan   string `json:"rollbackPlan"`
		ApplicantName  string `json:"applicantName"`
		AsDraft        bool   `json:"asDraft"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站提交工艺参数变更申请")
		return
	}
	if _, ok := t48WwtpProcessUnitName[in.ProcessUnit]; !ok {
		resp.Fail(c, http.StatusBadRequest, "工艺单元枚举非法（支持 a2o_bio/mbr_mem/blower/denitr_filter/chem_dosing/disinfect）")
		return
	}
	paramName := t48WwtpClip(in.ParamName, 128)
	beforeVal := t48WwtpClip(in.BeforeVal, 64)
	afterVal := t48WwtpClip(in.AfterVal, 64)
	reason := t48WwtpClip(in.ChangeReason, 512)
	if paramName == "" || beforeVal == "" || afterVal == "" || reason == "" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：参数名称、变更前值、变更后值与变更原因均为必填项")
		return
	}
	risk := strings.TrimSpace(in.RiskLevel)
	if risk == "" {
		risk = "normal"
	}
	if risk != "normal" && risk != "high" {
		resp.Fail(c, http.StatusBadRequest, "风险等级仅支持 normal（一般）或 high（高风险）")
		return
	}
	rollback := t48WwtpClip(in.RollbackPlan, 512)
	if risk == "high" && rollback == "" {
		resp.Fail(c, http.StatusBadRequest, "高风险硬门禁：高风险工艺参数变更必须填写回退应急预案（rollbackPlan）")
		return
	}
	code := strings.TrimSpace(in.ChangeCode)
	if code == "" {
		code = t48WwtpNextCode("PC")
	}
	var dup int64
	h.DB.Model(&T48WwtpProcessChange{}).Where("change_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("变更单号 %s 已存在", code))
		return
	}
	applicant := strings.TrimSpace(in.ApplicantName)
	if applicant == "" {
		applicant = t48WwtpActor(c)
	}
	status := "submitted"
	if in.AsDraft {
		status = "draft"
	}
	rec := T48WwtpProcessChange{
		ChangeCode:     t48WwtpClip(code, 48),
		PlantID:        in.PlantID,
		ProcessUnit:    in.ProcessUnit,
		ParamName:      paramName,
		ParamUnit:      t48WwtpClip(in.ParamUnit, 32),
		BeforeVal:      beforeVal,
		AfterVal:       afterVal,
		ChangeReason:   reason,
		RiskLevel:      risk,
		RiskAssessment: t48WwtpClip(in.RiskAssessment, 512),
		RollbackPlan:   rollback,
		ApplicantName:  t48WwtpClip(applicant, 64),
		Status:         status,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发起工艺参数变更失败："+err.Error())
		return
	}
	t48WwtpFillChange(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpChangeApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProcessChange
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工艺参数变更单不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批该厂站工艺参数变更")
		return
	}
	if rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("审批门禁：当前状态为「%s」，仅待审批变更单可执行审批", t48WwtpChangeStatusName[rec.Status]))
		return
	}
	actor := t48WwtpActor(c)
	if strings.EqualFold(strings.TrimSpace(actor), strings.TrimSpace(rec.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "审批硬门禁：审批人与申请人严禁为同一人，须由其他授权人员复核审批")
		return
	}
	var in struct {
		ReviewNote string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	rec.Status = "approved"
	rec.ApproverName = actor
	if note := t48WwtpClip(in.ReviewNote, 512); note != "" {
		rec.ReviewNote = note
	} else {
		rec.ReviewNote = "经复核工艺风险可控，同意按计划窗口执行变更"
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "审批工艺参数变更失败："+err.Error())
		return
	}
	t48WwtpFillChange(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpChangeReject(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProcessChange
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工艺参数变更单不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回该厂站工艺参数变更")
		return
	}
	if rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("审批门禁：当前状态为「%s」，仅待审批变更单可执行驳回", t48WwtpChangeStatusName[rec.Status]))
		return
	}
	actor := t48WwtpActor(c)
	if strings.EqualFold(strings.TrimSpace(actor), strings.TrimSpace(rec.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "审批硬门禁：审批人与申请人严禁为同一人")
		return
	}
	var in struct {
		ReviewNote string `json:"reviewNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	note := t48WwtpClip(in.ReviewNote, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：驳回工艺参数变更时必须填写驳回意见（reviewNote）")
		return
	}
	rec.Status = "rejected"
	rec.ApproverName = actor
	rec.ReviewNote = note
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回工艺参数变更失败："+err.Error())
		return
	}
	t48WwtpFillChange(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpChangeApply(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProcessChange
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工艺参数变更单不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权执行该厂站工艺参数变更")
		return
	}
	if rec.Status != "approved" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("执行硬门禁：当前状态为「%s」，仅已批准（approved）的变更单方可执行生效", t48WwtpChangeStatusName[rec.Status]))
		return
	}
	now := bizNow()
	rec.Status = "applied"
	rec.ExecutorName = t48WwtpActor(c)
	rec.AppliedAt = &now
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行工艺参数变更失败："+err.Error())
		return
	}
	t48WwtpFillChange(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpChangeRollback(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProcessChange
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工艺参数变更单不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权回退该厂站工艺参数变更")
		return
	}
	if rec.Status != "applied" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("回退硬门禁：当前状态为「%s」，仅已生效运行（applied）的变更单可执行回退", t48WwtpChangeStatusName[rec.Status]))
		return
	}
	var in struct {
		RollbackReason string `json:"rollbackReason"`
		ReviewNote     string `json:"reviewNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	reason := t48WwtpClip(in.RollbackReason, 400)
	if reason == "" {
		reason = t48WwtpClip(in.ReviewNote, 400)
	}
	if reason == "" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：执行工艺参数回退必须填写回退原因")
		return
	}
	now := bizNow()
	rec.Status = "rolled_back"
	rec.RolledBackAt = &now
	prefix := strings.TrimSpace(rec.ReviewNote)
	tag := fmt.Sprintf("【回退留痕 %s · %s】%s", now.Format("2006-01-02 15:04"), t48WwtpActor(c), reason)
	if prefix != "" {
		rec.ReviewNote = t48WwtpClip(prefix+"；"+tag, 512)
	} else {
		rec.ReviewNote = t48WwtpClip(tag, 512)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "回退工艺参数变更失败："+err.Error())
		return
	}
	t48WwtpFillChange(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpChangeDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48WwtpProcessChange
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "工艺参数变更单不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站工艺参数变更详情")
		return
	}
	pnames := t48WwtpPlantMap(h.DB, []uint{rec.PlantID})
	t48WwtpFillChange(&rec, pnames)

	var latestBio *T49WwtpBioDiagnostic
	if h.DB.Migrator().HasTable(&T49WwtpBioDiagnostic{}) {
		var bd T49WwtpBioDiagnostic
		if h.DB.Where("plant_id = ?", rec.PlantID).Order("diag_date DESC, id DESC").Limit(1).Find(&bd); bd.ID > 0 {
			t48WwtpFillBioDiag(&bd, pnames)
			latestBio = &bd
		}
	}

	stepIdx := 0
	finished := false
	switch rec.Status {
	case "draft":
		stepIdx = 0
	case "submitted":
		stepIdx = 1
	case "approved":
		stepIdx = 2
	case "applied":
		stepIdx = 3
		finished = true
	case "rolled_back", "rejected":
		stepIdx = 3
		finished = true
	}
	timeline := []gin.H{
		{"step": "发起申请", "actor": rec.ApplicantName, "time": rec.CreatedAt.Format("2006-01-02 15:04"), "desc": fmt.Sprintf("提出将 %s 从 %s 调整至 %s %s", rec.ParamName, rec.BeforeVal, rec.AfterVal, rec.ParamUnit), "done": true},
		{"step": "授权审批", "actor": rec.ApproverName, "time": "", "desc": rec.ReviewNote, "done": rec.Status == "approved" || rec.Status == "applied" || rec.Status == "rolled_back" || rec.Status == "rejected"},
		{"step": "执行生效", "actor": rec.ExecutorName, "time": "", "desc": "完成现场/中控参数下发并留存基线", "done": rec.Status == "applied" || rec.Status == "rolled_back"},
		{"step": "回退/归档", "actor": rec.ApproverName, "time": "", "desc": "按应急预案回退复原或稳定运行归档", "done": rec.Status == "rolled_back" || rec.Status == "rejected" || rec.Status == "applied"},
	}
	if rec.AppliedAt != nil {
		timeline[2]["time"] = rec.AppliedAt.Format("2006-01-02 15:04")
	}
	if rec.RolledBackAt != nil {
		timeline[3]["time"] = rec.RolledBackAt.Format("2006-01-02 15:04")
	}

	resp.OK(c, gin.H{
		"change":        rec,
		"stepIndex":     stepIdx,
		"finished":      finished,
		"timeline":      timeline,
		"latestBioDiag": latestBio,
	})
}

// ---------------------------------------------------------------- 2B. 核心生化工艺诊断与精准加药/精确曝气

func (h *H) t48WwtpBioDiagList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49WwtpBioDiagnostic{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49WwtpBioDiagnostic{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("diagStatus")); st != "" {
		q = q.Where("diag_status = ?", st)
	}
	if df := strings.TrimSpace(c.Query("dateFrom")); df != "" {
		q = q.Where("diag_date >= ?", df)
	}
	if dt := strings.TrimSpace(c.Query("dateTo")); dt != "" {
		q = q.Where("diag_date <= ?", dt)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("diag_code LIKE ? OR engineer_name LIKE ? OR diag_advice LIKE ?", like, like, like)
	}
	var rows []T49WwtpBioDiagnostic
	q.Order("diag_date DESC, id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	for i := range rows {
		t48WwtpFillBioDiag(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

// t48WwtpBioDiagPrefill 聚合查询 iot_point_latest、t29b4_monthly_reports 与 t41_lims_samples 建议预填值（如实标注来源）。
func (h *H) t48WwtpBioDiagPrefill(c *gin.Context) {
	sc := mw.Get(c)
	pidStr := strings.TrimSpace(c.Query("plantId"))
	pid64, err := strconv.ParseUint(pidStr, 10, 64)
	if err != nil || pid64 == 0 {
		resp.Fail(c, http.StatusBadRequest, "请提供有效的 plantId 参数")
		return
	}
	plantID := uint(pid64)
	if !bizHasPlant(sc, plantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站生化诊断预填数据")
		return
	}

	inflowM3d := 25000.0
	inflowSrc, inflowNote := "default", "无厂站月报或实时流量测点，使用工艺基准参考值"
	codInMgL := 280.0
	codSrc, codNote := "default", "无进水COD实测数据，使用城镇污水典型进水参考值"
	nh3InMgL := 28.0
	nh3Src, nh3Note := "default", "无进水氨氮实测数据，使用城镇污水典型进水参考值"
	tnInMgL := 38.0
	tnSrc, tnNote := "default", "无进水TN实测数据，使用城镇污水典型进水参考值"
	tpInMgL := 4.2
	tpSrc, tpNote := "default", "无进水TP实测数据，使用城镇污水典型进水参考值"
	doMgL := 2.2
	doSrc, doNote := "default", "无好氧池DO实时测点，使用工艺控制参考值"
	mlssMgL := 3600.0
	mlssSrc, mlssNote := "default", "无MLSS实时/化验数据，使用生化池典型参考值"
	sv30Pct := 28.0
	sv30Src, sv30Note := "default", "无SV30化验数据，使用生化池典型参考值"

	sources := make([]gin.H, 0, 12)

	// 1. 从 t29b4_monthly_reports 推算日均进水量（derived）
	if h.DB.Migrator().HasTable(&T29b4MonthlyReport{}) {
		var mr T29b4MonthlyReport
		if h.DB.Where("plant_id = ?", plantID).Order("month DESC, id DESC").Limit(1).Find(&mr); mr.ID > 0 {
			if mr.InflowTotal != nil && *mr.InflowTotal > 0 {
				days := 30.0
				if mr.DailyCount > 0 {
					days = float64(mr.DailyCount)
				}
				inflowM3d = httputil.Round2(*mr.InflowTotal / days)
				inflowSrc = "derived"
				inflowNote = fmt.Sprintf("由运行月报 %s 总进水量 %.2f m³ ÷ %.0f 天折算", mr.Month, *mr.InflowTotal, days)
			}
		}
	}

	// 2. 从 iot_point_latest 读取最新实时测点（measured）
	if h.DB.Migrator().HasTable("iot_point_latest") {
		type iotRow struct {
			PointCode string     `gorm:"column:point_code"`
			Value     *float64   `gorm:"column:value"`
			RecvTS    *time.Time `gorm:"column:recv_ts"`
		}
		var rows []iotRow
		if h.DB.Raw("SELECT point_code, value, recv_ts FROM iot_point_latest WHERE plant_id = ? AND value IS NOT NULL ORDER BY recv_ts DESC", plantID).Scan(&rows).Error == nil {
			seen := map[string]bool{}
			for _, r := range rows {
				if r.Value == nil || *r.Value <= 0 {
					continue
				}
				code := strings.ToLower(strings.TrimSpace(r.PointCode))
				if seen[code] {
					continue
				}
				seen[code] = true
				tsStr := ""
				if r.RecvTS != nil {
					tsStr = r.RecvTS.In(bizLoc).Format("2006-01-02 15:04:05")
				}
				switch {
				case code == "inflow" || code == "inflow_m3d" || strings.Contains(code, "inflow"):
					inflowM3d = httputil.Round2(*r.Value)
					inflowSrc = "measured"
					inflowNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case code == "cod_in" || (strings.Contains(code, "cod") && strings.Contains(code, "in")):
					codInMgL = httputil.Round2(*r.Value)
					codSrc = "measured"
					codNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case code == "nh3_in" || (strings.Contains(code, "nh3") && strings.Contains(code, "in")):
					nh3InMgL = httputil.Round2(*r.Value)
					nh3Src = "measured"
					nh3Note = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case code == "tn_in" || (strings.Contains(code, "tn") && strings.Contains(code, "in")):
					tnInMgL = httputil.Round2(*r.Value)
					tnSrc = "measured"
					tnNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case code == "tp_in" || (strings.Contains(code, "tp") && strings.Contains(code, "in")):
					tpInMgL = httputil.Round2(*r.Value)
					tpSrc = "measured"
					tpNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case code == "do" || code == "do_avg" || strings.HasPrefix(code, "do_"):
					doMgL = httputil.Round2(*r.Value)
					doSrc = "measured"
					doNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case strings.Contains(code, "mlss"):
					mlssMgL = httputil.Round2(*r.Value)
					mlssSrc = "measured"
					mlssNote = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				case strings.Contains(code, "sv30"):
					sv30Pct = httputil.Round2(*r.Value)
					sv30Src = "measured"
					sv30Note = fmt.Sprintf("iot_point_latest.%s 实测（%s）", r.PointCode, tsStr)
				}
			}
		}
	}

	// 3. 从 t41_lims_samples (+ t41_lims_worksheets) 读取最新化验结果
	if h.DB.Migrator().HasTable(&T41LimsSample{}) {
		var samples []T41LimsSample
		h.DB.Where("plant_id = ?", plantID).Order("id DESC").Limit(10).Find(&samples)
		if len(samples) > 0 && h.DB.Migrator().HasTable(&T41LimsWorksheet{}) {
			smap := make(map[uint]T41LimsSample, len(samples))
			sids := make([]uint, 0, len(samples))
			for _, s := range samples {
				smap[s.ID] = s
				sids = append(sids, s.ID)
			}
			var ws []T41LimsWorksheet
			h.DB.Where("sample_id IN ? AND calc_result > 0", sids).Order("id DESC").Find(&ws)
			for _, w := range ws {
				sp := smap[w.SampleID]
				key := strings.ToLower(strings.TrimSpace(w.ItemCode + " " + w.ItemName))
				pointHint := strings.TrimSpace(sp.PointName)
				isInlet := strings.Contains(pointHint, "进水") || strings.Contains(key, "in")
				switch {
				case codSrc == "default" && strings.Contains(key, "cod") && isInlet:
					codInMgL = httputil.Round2(w.CalcResult)
					codSrc = "measured"
					codNote = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case nh3Src == "default" && (strings.Contains(key, "nh3") || strings.Contains(key, "氨氮")) && isInlet:
					nh3InMgL = httputil.Round2(w.CalcResult)
					nh3Src = "measured"
					nh3Note = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case tnSrc == "default" && (strings.Contains(key, "tn") || strings.Contains(key, "总氮")) && isInlet:
					tnInMgL = httputil.Round2(w.CalcResult)
					tnSrc = "measured"
					tnNote = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case tpSrc == "default" && (strings.Contains(key, "tp") || strings.Contains(key, "总磷")) && isInlet:
					tpInMgL = httputil.Round2(w.CalcResult)
					tpSrc = "measured"
					tpNote = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case mlssSrc == "default" && strings.Contains(key, "mlss"):
					mlssMgL = httputil.Round2(w.CalcResult)
					mlssSrc = "measured"
					mlssNote = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case sv30Src == "default" && strings.Contains(key, "sv30"):
					sv30Pct = httputil.Round2(w.CalcResult)
					sv30Src = "measured"
					sv30Note = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				case doSrc == "default" && (strings.Contains(key, "溶解氧") || w.ItemCode == "do"):
					doMgL = httputil.Round2(w.CalcResult)
					doSrc = "measured"
					doNote = fmt.Sprintf("LIMS 样本 %s（%s/%s）实测", sp.Barcode, sp.PointName, w.ItemName)
				}
			}
		} else if len(samples) > 0 {
			sources = append(sources, gin.H{"field": "limsSample", "value": samples[0].Barcode, "source": "measured", "note": fmt.Sprintf("已检测到最新 LIMS 采样记录 %s（%s），无化验工作表数值", samples[0].Barcode, samples[0].PointName)})
		}
	}

	sources = append(sources,
		gin.H{"field": "inflowM3d", "value": inflowM3d, "source": inflowSrc, "note": inflowNote},
		gin.H{"field": "codInMgL", "value": codInMgL, "source": codSrc, "note": codNote},
		gin.H{"field": "nh3InMgL", "value": nh3InMgL, "source": nh3Src, "note": nh3Note},
		gin.H{"field": "tnInMgL", "value": tnInMgL, "source": tnSrc, "note": tnNote},
		gin.H{"field": "tpInMgL", "value": tpInMgL, "source": tpSrc, "note": tpNote},
		gin.H{"field": "doMgL", "value": doMgL, "source": doSrc, "note": doNote},
		gin.H{"field": "mlssMgL", "value": mlssMgL, "source": mlssSrc, "note": mlssNote},
		gin.H{"field": "sv30Pct", "value": sv30Pct, "source": sv30Src, "note": sv30Note},
	)

	resp.OK(c, gin.H{
		"plantId":   plantID,
		"inflowM3d": inflowM3d,
		"codInMgL":  codInMgL,
		"nh3InMgL":  nh3InMgL,
		"tnInMgL":   tnInMgL,
		"tpInMgL":   tpInMgL,
		"doMgL":     doMgL,
		"mlssMgL":   mlssMgL,
		"sv30Pct":   sv30Pct,
		"sources":   sources,
	})
}

func (h *H) t48WwtpBioDiagCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		DiagCode        string  `json:"diagCode"`
		PlantID         uint    `json:"plantId"`
		DiagDate        string  `json:"diagDate"`
		InflowM3D       float64 `json:"inflowM3d"`
		InCodMgL        float64 `json:"inCodMgL"`
		InBod5MgL       float64 `json:"inBod5MgL"`
		InTnMgL         float64 `json:"inTnMgL"`
		InTpMgL         float64 `json:"inTpMgL"`
		OutTnMgL        float64 `json:"outTnMgL"`
		OutTpMgL        float64 `json:"outTpMgL"`
		MlssMgL         float64 `json:"mlssMgL"`
		MlvssRatio      float64 `json:"mlvssRatio"`
		Sv30Pct         float64 `json:"sv30Pct"`
		AerobicVolM3    float64 `json:"aerobicVolM3"`
		AirFlowNm3D     float64 `json:"airFlowNm3d"`
		ActualCarbonKgD float64 `json:"actualCarbonKgD"`
		ActualPacKgD    float64 `json:"actualPacKgD"`
		WaterTempC      float64 `json:"waterTempC"`
		EngineerName    string  `json:"engineerName"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权录入该厂站生化工艺诊断")
		return
	}
	dateStr := strings.TrimSpace(in.DiagDate)
	if dateStr == "" {
		dateStr = bizToday()
	}
	if _, norm, ok := t48WwtpParseDate(dateStr); !ok {
		resp.Fail(c, http.StatusBadRequest, "诊断日期格式必须为 YYYY-MM-DD")
		return
	} else {
		dateStr = norm
	}
	code := strings.TrimSpace(in.DiagCode)
	if code == "" {
		code = t48WwtpNextCode("BIO")
	}
	var dup int64
	h.DB.Model(&T49WwtpBioDiagnostic{}).Where("diag_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("诊断编号 %s 已存在", code))
		return
	}
	eng := strings.TrimSpace(in.EngineerName)
	if eng == "" {
		eng = t48WwtpActor(c)
	}
	rec := T49WwtpBioDiagnostic{
		DiagCode:        t48WwtpClip(code, 48),
		PlantID:         in.PlantID,
		DiagDate:        dateStr,
		InflowM3D:       httputil.Round2(in.InflowM3D),
		InCodMgL:        httputil.Round2(in.InCodMgL),
		InBod5MgL:       httputil.Round2(in.InBod5MgL),
		InTnMgL:         httputil.Round2(in.InTnMgL),
		InTpMgL:         httputil.Round2(in.InTpMgL),
		OutTnMgL:        httputil.Round2(in.OutTnMgL),
		OutTpMgL:        httputil.Round2(in.OutTpMgL),
		MlssMgL:         httputil.Round2(in.MlssMgL),
		MlvssRatio:      httputil.Round3(in.MlvssRatio),
		Sv30Pct:         httputil.Round2(in.Sv30Pct),
		AerobicVolM3:    httputil.Round2(in.AerobicVolM3),
		AirFlowNm3D:     httputil.Round2(in.AirFlowNm3D),
		ActualCarbonKgD: httputil.Round2(in.ActualCarbonKgD),
		ActualPacKgD:    httputil.Round2(in.ActualPacKgD),
		WaterTempC:      httputil.Round2(in.WaterTempC),
		EngineerName:    t48WwtpClip(eng, 64),
	}
	if errMsg := t48WwtpEvalBioDiag(&rec); errMsg != "" {
		resp.Fail(c, http.StatusBadRequest, errMsg)
		return
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建生化工艺诊断记录失败："+err.Error())
		return
	}
	t48WwtpFillBioDiag(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48WwtpBioDiagDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T49WwtpBioDiagnostic
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "生化工艺诊断记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站生化工艺诊断详情")
		return
	}
	pnames := t48WwtpPlantMap(h.DB, []uint{rec.PlantID})
	t48WwtpFillBioDiag(&rec, pnames)

	deltaTn := rec.InTnMgL - rec.OutTnMgL
	if deltaTn < 0 {
		deltaTn = 0
	}
	saveKg := rec.ActualCarbonKgD - rec.TheoryCarbonKgD
	metrics := []gin.H{
		{
			"key": "svi", "name": "污泥体积指数 SVI", "value": rec.SviMlG, "unit": "mL/g",
			"target": "80 ~ 150", "status": func() string {
				if rec.SviMlG > 150 {
					return "red"
				}
				if rec.SviMlG < 60 {
					return "orange"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("%.1f%% × 10000 / %.0f = %.2f mL/g", rec.Sv30Pct, rec.MlssMgL, rec.SviMlG),
		},
		{
			"key": "fm", "name": "污泥负荷食微比 F:M", "value": rec.FmRatio, "unit": "kgBOD5/(kgMLVSS·d)",
			"target": "0.05 ~ 0.18", "status": func() string {
				if rec.FmRatio > 0.18 || rec.FmRatio < 0.05 {
					return "orange"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("(%.0f × %.1f) / (%.0f × %.0f × %.2f) = %.3f", rec.InflowM3D, rec.InBod5MgL, rec.AerobicVolM3, rec.MlssMgL, rec.MlvssRatio, rec.FmRatio),
		},
		{
			"key": "cn", "name": "进水碳氮比 C/N (BOD5/TN)", "value": rec.CnRatio, "unit": "-",
			"target": "≥ 4.0", "status": func() string {
				if rec.CnRatio < 4.0 {
					return "orange"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("%.1f / %.1f = %.2f", rec.InBod5MgL, rec.InTnMgL, rec.CnRatio),
		},
		{
			"key": "airWater", "name": "精确曝气气水比", "value": rec.AirWaterRatio, "unit": "Nm³/m³",
			"target": "4.0 ~ 6.5（>7.0 过曝气）", "status": func() string {
				if rec.AirWaterRatio > 7.0 {
					return "red"
				}
				if rec.AirWaterRatio > 6.5 {
					return "orange"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("%.0f / %.0f = %.2f", rec.AirFlowNm3D, rec.InflowM3D, rec.AirWaterRatio),
		},
		{
			"key": "carbon", "name": "乙酸钠碳源 理论/实投", "value": rec.TheoryCarbonKgD, "actual": rec.ActualCarbonKgD, "savePct": rec.CarbonSavePct, "saveKg": httputil.Round2(saveKg), "unit": "kg/d",
			"target": "偏差 ≤ 25%", "status": func() string {
				if rec.ActualCarbonKgD > 0 && rec.CarbonSavePct > 25 {
					return "red"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("ΔTN=%.1f mg/L，缺口折算理论 %.1f kg/d，实投 %.1f kg/d（节药空间 %.1f%%）", deltaTn, rec.TheoryCarbonKgD, rec.ActualCarbonKgD, rec.CarbonSavePct),
		},
		{
			"key": "alp", "name": "化学除磷铝磷摩尔比 Al/P", "value": rec.AlPMolarRatio, "unit": "mol/mol",
			"target": "1.5 ~ 2.5（>3.0 过投）", "status": func() string {
				if rec.AlPMolarRatio > 3.0 {
					return "red"
				}
				if rec.AlPMolarRatio > 2.5 {
					return "orange"
				}
				return "green"
			}(),
			"formula": fmt.Sprintf("实投10%% PAC %.0f kg/d，按25%%化学除磷核算 Al/P = %.2f", rec.ActualPacKgD, rec.AlPMolarRatio),
		},
	}

	var recentChanges []T48WwtpProcessChange
	h.DB.Where("plant_id = ?", rec.PlantID).Order("id DESC").Limit(3).Find(&recentChanges)
	for i := range recentChanges {
		t48WwtpFillChange(&recentChanges[i], pnames)
	}
	resp.OK(c, gin.H{
		"diagnostic":    rec,
		"metrics":       metrics,
		"recentChanges": recentChanges,
	})
}

// ---------------------------------------------------------------- 3. HJ 355-2019 在线仪表校准与水样比对

func (h *H) t48WwtpCalList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48Hj355Calibration{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48Hj355Calibration{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if fc := strings.TrimSpace(c.Query("factorCode")); fc != "" {
		q = q.Where("factor_code = ?", fc)
	}
	if ct := strings.TrimSpace(c.Query("calType")); ct != "" {
		q = q.Where("cal_type = ?", ct)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("cal_status = ?", st)
	}
	if qf := strings.TrimSpace(c.Query("qualified")); qf == "1" || qf == "true" {
		q = q.Where("is_qualified = ?", true)
	} else if qf == "0" || qf == "false" {
		q = q.Where("is_qualified = ?", false)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("cal_code LIKE ? OR monitor_point LIKE ? OR instrument_model LIKE ?", like, like, like)
	}
	var rows []T48Hj355Calibration
	q.Order("cal_date DESC, id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	todayStr := bizToday()
	for i := range rows {
		t48WwtpFillCal(&rows[i], pnames, todayStr)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpCalCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		CalCode         string  `json:"calCode"`
		PlantID         uint    `json:"plantId"`
		MonitorPoint    string  `json:"monitorPoint"`
		FactorCode      string  `json:"factorCode"`
		InstrumentModel string  `json:"instrumentModel"`
		CalType         string  `json:"calType"`
		StdOrLabVal     float64 `json:"stdOrLabVal"`
		AnalyzerVal     float64 `json:"analyzerVal"`
		Unit            string  `json:"unit"`
		CalDate         string  `json:"calDate"`
		OperatorName    string  `json:"operatorName"`
		RectifyAction   string  `json:"rectifyAction"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站 HJ 355 校准记录")
		return
	}
	factor := strings.TrimSpace(in.FactorCode)
	calType := strings.TrimSpace(in.CalType)
	relErr, absErr, tolNote, qualified, cycleDays, errMsg := t48WwtpEvalHj355(factor, calType, in.StdOrLabVal, in.AnalyzerVal)
	if errMsg != "" {
		resp.Fail(c, http.StatusBadRequest, "HJ 355 校验门禁："+errMsg)
		return
	}
	mp := t48WwtpClip(in.MonitorPoint, 128)
	if mp == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写监测点位名称")
		return
	}
	calDateStr := strings.TrimSpace(in.CalDate)
	if calDateStr == "" {
		calDateStr = bizToday()
	}
	calDate, normDate, ok := t48WwtpParseDate(calDateStr)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "校准日期格式必须为 YYYY-MM-DD")
		return
	}
	nextDue := calDate.AddDate(0, 0, cycleDays).Format("2006-01-02")
	unit := t48WwtpClip(in.Unit, 24)
	if unit == "" {
		unit = t48WwtpFactorDefaultUnit[factor]
	}
	code := strings.TrimSpace(in.CalCode)
	if code == "" {
		code = t48WwtpNextCode("CAL-HJ355")
	}
	var dup int64
	h.DB.Model(&T48Hj355Calibration{}).Where("cal_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("校准编号 %s 已存在", code))
		return
	}
	op := strings.TrimSpace(in.OperatorName)
	if op == "" {
		op = t48WwtpActor(c)
	}
	rec := T48Hj355Calibration{
		CalCode:         t48WwtpClip(code, 48),
		PlantID:         in.PlantID,
		MonitorPoint:    mp,
		FactorCode:      factor,
		InstrumentModel: t48WwtpClip(in.InstrumentModel, 128),
		CalType:         calType,
		StdOrLabVal:     httputil.Round3(in.StdOrLabVal),
		AnalyzerVal:     httputil.Round3(in.AnalyzerVal),
		Unit:            unit,
		RelErrorPct:     relErr,
		AbsError:        absErr,
		ToleranceNote:   tolNote,
		Qualified:       qualified,
		CycleDays:       cycleDays,
		CalDate:         normDate,
		NextDueDate:     nextDue,
		OperatorName:    t48WwtpClip(op, 64),
		RectifyAction:   t48WwtpClip(in.RectifyAction, 512),
		Status:          "recorded",
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记校准记录失败："+err.Error())
		return
	}
	t48WwtpFillCal(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), bizToday())
	resp.OK(c, rec)
}

func (h *H) t48WwtpCalRectify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48Hj355Calibration
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "校准比对记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权整改该厂站校准记录")
		return
	}
	var in struct {
		RectifyAction   string `json:"rectifyAction"`
		CreateWorkOrder *bool  `json:"createWorkOrder"`
		Assignee        string `json:"assignee"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	action := t48WwtpClip(in.RectifyAction, 512)
	if action == "" {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：必须填写不合格整改措施（rectifyAction）")
		return
	}
	wantWO := true
	if in.CreateWorkOrder != nil {
		wantWO = *in.CreateWorkOrder
	}
	assignee := strings.TrimSpace(in.Assignee)
	if assignee == "" {
		assignee = "自控仪表班"
	}
	orgPath := h.bizPlantOrgPath(rec.PlantID)
	actor := t48WwtpActor(c)

	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		upd := map[string]any{
			"rectify_action": action,
			"cal_status":     "rectifying",
		}
		if wantWO && rec.WorkOrderID == 0 {
			dueAt := bizNow().Add(48 * time.Hour)
			wo := model.WorkOrder{
				Code:     t48WwtpWoCode(),
				PlantID:  rec.PlantID,
				OrgPath:  orgPath,
				Type:     "维修",
				Title:    t48WwtpClip(fmt.Sprintf("HJ355校准超差整改：%s（%s）", rec.CalCode, rec.FactorCode), 255),
				Content:  fmt.Sprintf("监测点位：%s\n仪器型号：%s\n因子：%s（%s）\n标准/手工值：%.3f %s，在线值：%.3f %s\n相对误差：%.2f%%，绝对误差：%.3f %s\n整改措施：%s", rec.MonitorPoint, rec.InstrumentModel, rec.FactorCode, t48WwtpCalTypeName[rec.CalType], rec.StdOrLabVal, rec.Unit, rec.AnalyzerVal, rec.Unit, rec.RelErrorPct, rec.AbsError, rec.Unit, action),
				Priority: 1,
				Status:   "pending",
				Assignee: assignee,
				Creator:  actor,
				DueAt:    &dueAt,
			}
			if err := tx.Create(&wo).Error; err != nil {
				return err
			}
			upd["work_order_id"] = wo.ID
			upd["work_order_code"] = wo.Code
			createdWO = &wo
		}
		return tx.Model(&rec).Updates(upd).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "事务登记校准整改失败："+err.Error())
		return
	}
	rec.RectifyAction = action
	rec.Status = "rectifying"
	if createdWO != nil {
		rec.WorkOrderID = createdWO.ID
		rec.WorkOrderCode = createdWO.Code
	}
	t48WwtpFillCal(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), bizToday())
	resp.OK(c, gin.H{"calibration": rec, "workOrder": createdWO})
}

func (h *H) t48WwtpCalVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48Hj355Calibration
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "校准比对记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权核验该厂站校准记录")
		return
	}
	var in struct {
		RecheckStdOrLabVal *float64 `json:"recheckStdOrLabVal"`
		RecheckAnalyzerVal *float64 `json:"recheckAnalyzerVal"`
	}
	_ = c.ShouldBindJSON(&in)

	if !rec.Qualified {
		if rec.Status != "rectifying" || strings.TrimSpace(rec.RectifyAction) == "" {
			resp.Fail(c, http.StatusBadRequest, "HJ 355 硬门禁：比对/校准不合格记录禁止直接合格归档，请先执行整改派单（rectify）")
			return
		}
		if in.RecheckAnalyzerVal != nil {
			stdVal := rec.StdOrLabVal
			if in.RecheckStdOrLabVal != nil {
				stdVal = *in.RecheckStdOrLabVal
			}
			relErr, absErr, tolNote, qualified, _, errMsg := t48WwtpEvalHj355(rec.FactorCode, rec.CalType, stdVal, *in.RecheckAnalyzerVal)
			if errMsg != "" {
				resp.Fail(c, http.StatusBadRequest, "复检校验失败："+errMsg)
				return
			}
			if !qualified {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("HJ 355 硬门禁：复检仍不合格（相对误差 %.2f%% / 绝对误差 %.3f %s），禁止合格归档", relErr, absErr, rec.Unit))
				return
			}
			rec.StdOrLabVal = httputil.Round3(stdVal)
			rec.AnalyzerVal = httputil.Round3(*in.RecheckAnalyzerVal)
			rec.RelErrorPct = relErr
			rec.AbsError = absErr
			rec.ToleranceNote = tolNote
			rec.Qualified = true
		} else {
			resp.Fail(c, http.StatusBadRequest, "HJ 355 硬门禁：不合格记录复检归档时必须填入合格的复检在线实测值（recheckAnalyzerVal）")
			return
		}
	}
	rec.Status = "verified"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "核验归档校准记录失败："+err.Error())
		return
	}
	t48WwtpFillCal(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), bizToday())
	resp.OK(c, rec)
}

func (h *H) t48WwtpCalDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48Hj355Calibration
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "校准比对记录不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站 HJ 355 校准详情")
		return
	}
	pnames := t48WwtpPlantMap(h.DB, []uint{rec.PlantID})
	t48WwtpFillCal(&rec, pnames, bizToday())

	var qcList []T49Hj355QcDetail
	if h.DB.Migrator().HasTable(&T49Hj355QcDetail{}) {
		h.DB.Where("calibration_id = ? OR (plant_id = ? AND factor_code = ? AND calibration_id = 0)", rec.ID, rec.PlantID, rec.FactorCode).
			Order("check_date DESC, id DESC").Find(&qcList)
	}
	calCodes := map[uint]string{rec.ID: rec.CalCode}
	for i := range qcList {
		t48WwtpFillHj355Qc(&qcList[i], pnames, calCodes)
	}
	var errFormula string
	if rec.FactorCode == "pH" {
		errFormula = fmt.Sprintf("绝对误差 = |%.3f - %.3f| = %.3f pH（HJ 355 限值 ≤ ±0.50）", rec.AnalyzerVal, rec.StdOrLabVal, math.Abs(rec.AbsError))
	} else {
		errFormula = fmt.Sprintf("相对误差 = (%.3f - %.3f) / %.3f × 100%% = %+.2f%%（绝对误差 %+.3f %s）", rec.AnalyzerVal, rec.StdOrLabVal, rec.StdOrLabVal, rec.RelErrorPct, rec.AbsError, rec.Unit)
	}
	resp.OK(c, gin.H{
		"calibration":     rec,
		"errorDerivation": errFormula,
		"qcDetails":       qcList,
	})
}

func (h *H) t48WwtpHj355QcList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49Hj355QcDetail{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49Hj355QcDetail{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if cid := strings.TrimSpace(c.Query("calibrationId")); cid != "" {
		if v, err := strconv.ParseUint(cid, 10, 32); err == nil {
			q = q.Where("calibration_id = ?", uint(v))
		}
	}
	if fc := strings.TrimSpace(c.Query("factorCode")); fc != "" {
		q = q.Where("factor_code = ?", fc)
	}
	if dp := strings.TrimSpace(c.Query("driftPass")); dp == "1" || dp == "true" {
		q = q.Where("drift_pass = ?", true)
	} else if dp == "0" || dp == "false" {
		q = q.Where("drift_pass = ?", false)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("qc_code LIKE ? OR monitor_point LIKE ? OR reagent_batch_no LIKE ? OR maint_action LIKE ?", like, like, like, like)
	}
	var rows []T49Hj355QcDetail
	q.Order("check_date DESC, id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	calIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
		if r.CalibrationID > 0 {
			calIDs = append(calIDs, r.CalibrationID)
		}
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	calCodes := map[uint]string{}
	if len(calIDs) > 0 {
		var cs []T48Hj355Calibration
		h.DB.Where("id IN ?", calIDs).Find(&cs)
		for _, cl := range cs {
			calCodes[cl.ID] = cl.CalCode
		}
	}
	for i := range rows {
		t48WwtpFillHj355Qc(&rows[i], pnames, calCodes)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpHj355QcCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		QcCode         string  `json:"qcCode"`
		PlantID        uint    `json:"plantId"`
		CalibrationID  uint    `json:"calibrationId"`
		MonitorPoint   string  `json:"monitorPoint"`
		FactorCode     string  `json:"factorCode"`
		CheckDate      string  `json:"checkDate"`
		ZeroDriftPct   float64 `json:"zeroDriftPct"`
		SpanDriftPct   float64 `json:"spanDriftPct"`
		ReagentBatchNo string  `json:"reagentBatchNo"`
		MaintAction    string  `json:"maintAction"`
		TechName       string  `json:"techName"`
		Remark         string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记该厂站 HJ 355 运维漂移记录")
		return
	}
	factor := strings.TrimSpace(in.FactorCode)
	if _, ok := t48WwtpFactorName[factor]; !ok {
		resp.Fail(c, http.StatusBadRequest, "监测因子非法（支持 COD/NH3N/TN/TP/pH/FLOW）")
		return
	}
	if in.CalibrationID > 0 {
		var cal T48Hj355Calibration
		if h.DB.Limit(1).Find(&cal, in.CalibrationID); cal.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "关联的 HJ 355 校准记录不存在")
			return
		}
		if !bizHasPlant(sc, cal.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权关联该厂站校准记录")
			return
		}
		if strings.TrimSpace(in.MonitorPoint) == "" {
			in.MonitorPoint = cal.MonitorPoint
		}
	}
	mp := t48WwtpClip(in.MonitorPoint, 128)
	if mp == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写监测点位")
		return
	}
	action := t48WwtpClip(in.MaintAction, 255)
	if action == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写运维维护内容")
		return
	}
	checkDate := strings.TrimSpace(in.CheckDate)
	if checkDate == "" {
		checkDate = bizToday()
	}
	if _, norm, ok := t48WwtpParseDate(checkDate); !ok {
		resp.Fail(c, http.StatusBadRequest, "核查日期格式必须为 YYYY-MM-DD")
		return
	} else {
		checkDate = norm
	}
	code := strings.TrimSpace(in.QcCode)
	if code == "" {
		code = t48WwtpNextCode("QC-HJ")
	}
	var dup int64
	h.DB.Model(&T49Hj355QcDetail{}).Where("qc_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("运维核查编码 %s 已存在", code))
		return
	}
	tech := strings.TrimSpace(in.TechName)
	if tech == "" {
		tech = t48WwtpActor(c)
	}
	rec := T49Hj355QcDetail{
		QcCode:         t48WwtpClip(code, 48),
		PlantID:        in.PlantID,
		CalibrationID:  in.CalibrationID,
		MonitorPoint:   mp,
		FactorCode:     factor,
		CheckDate:      checkDate,
		ZeroDriftPct:   in.ZeroDriftPct,
		SpanDriftPct:   in.SpanDriftPct,
		ReagentBatchNo: t48WwtpClip(in.ReagentBatchNo, 64),
		MaintAction:    action,
		TechName:       t48WwtpClip(tech, 64),
		Remark:         t48WwtpClip(in.Remark, 512),
	}
	t48WwtpEvalHj355Qc(&rec)
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记运维漂移核查失败："+err.Error())
		return
	}
	calCodes := map[uint]string{}
	if rec.CalibrationID > 0 {
		var cal T48Hj355Calibration
		if h.DB.Limit(1).Find(&cal, rec.CalibrationID); cal.ID > 0 {
			calCodes[cal.ID] = cal.CalCode
		}
	}
	t48WwtpFillHj355Qc(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), calCodes)
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 4. 再生水大用户与现行国标合同

func (h *H) t48WwtpCustomerList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48ReclaimedCustomer{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48ReclaimedCustomer{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if uc := strings.TrimSpace(c.Query("usageCategory")); uc != "" {
		q = q.Where("usage_category = ?", uc)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("customer_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("customer_code LIKE ? OR customer_name LIKE ? OR contract_no LIKE ?", like, like, like)
	}
	var rows []T48ReclaimedCustomer
	q.Order("id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	for i := range rows {
		t48WwtpFillCustomer(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpCustomerCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		CustomerCode     string  `json:"customerCode"`
		PlantID          uint    `json:"plantId"`
		CustomerName     string  `json:"customerName"`
		UsageCategory    string  `json:"usageCategory"`
		ContractNo       string  `json:"contractNo"`
		AnnualQuotaWanM3 float64 `json:"annualQuotaWanM3"`
		UnitPriceYuan    float64 `json:"unitPriceYuan"`
		PipelineDn       string  `json:"pipelineDn"`
		ContactName      string  `json:"contactName"`
		Status           string  `json:"status"`
		Note             string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择供水厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站登记再生水大用户")
		return
	}
	name := t48WwtpClip(in.CustomerName, 128)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写再生水用户名称")
		return
	}
	std, ok := t48WwtpUsageStandard[in.UsageCategory]
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "再生水用途非法（支持 industrial_cooling/municipal_misc/landscape_env）")
		return
	}
	if in.AnnualQuotaWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "年签约供水量必须大于 0（万m³）")
		return
	}
	if in.UnitPriceYuan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "再生水签约单价必须大于 0（元/m³）")
		return
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "active"
	}
	if _, ok := t48WwtpCustomerStatusName[status]; !ok {
		resp.Fail(c, http.StatusBadRequest, "合同状态仅支持 active/suspended/expired")
		return
	}
	code := strings.TrimSpace(in.CustomerCode)
	if code == "" {
		code = t48WwtpNextCode("RC-SZ")
	}
	var dup int64
	h.DB.Model(&T48ReclaimedCustomer{}).Where("customer_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("用户编码 %s 已存在", code))
		return
	}
	rec := T48ReclaimedCustomer{
		CustomerCode:     t48WwtpClip(code, 48),
		PlantID:          in.PlantID,
		CustomerName:     name,
		UsageCategory:    in.UsageCategory,
		WaterStandard:    std,
		ContractNo:       t48WwtpClip(in.ContractNo, 64),
		AnnualQuotaWanM3: httputil.Round2(in.AnnualQuotaWanM3),
		UnitPriceYuan:    httputil.Round2(in.UnitPriceYuan),
		PipelineDn:       t48WwtpClip(in.PipelineDn, 32),
		ContactName:      t48WwtpClip(in.ContactName, 64),
		Status:           status,
		Note:             t48WwtpClip(in.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增再生水大用户失败："+err.Error())
		return
	}
	t48WwtpFillCustomer(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 5. 再生水产供销与水质结算台账

func (h *H) t48WwtpSupplyLogList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48ReclaimedSupplyLog{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48ReclaimedSupplyLog{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48WwtpScopePlantFilter(c, sc, q); !ok {
		return
	}
	if p := strings.TrimSpace(c.Query("period")); p != "" {
		q = q.Where("supply_period = ?", p)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("log_status = ?", st)
	}
	if qp := strings.TrimSpace(c.Query("qualityPass")); qp == "1" || qp == "true" {
		q = q.Where("quality_pass = ?", true)
	} else if qp == "0" || qp == "false" {
		q = q.Where("quality_pass = ?", false)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("log_code LIKE ? OR customer_name LIKE ? OR quality_note LIKE ?", like, like, like)
	}
	var rows []T48ReclaimedSupplyLog
	q.Order("supply_period DESC, id DESC").Find(&rows)
	pIDs := make([]uint, 0, len(rows))
	cIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		pIDs = append(pIDs, r.PlantID)
		if r.CustomerID > 0 {
			cIDs = append(cIDs, r.CustomerID)
		}
	}
	pnames := t48WwtpPlantMap(h.DB, pIDs)
	custUsage := map[uint]string{}
	if len(cIDs) > 0 {
		var cs []T48ReclaimedCustomer
		h.DB.Where("id IN ?", cIDs).Find(&cs)
		for _, cu := range cs {
			custUsage[cu.ID] = cu.UsageCategory
		}
	}
	for i := range rows {
		t48WwtpFillSupplyLog(&rows[i], pnames, custUsage)
	}
	resp.OK(c, gin.H{"list": rows, "total": len(rows)})
}

func (h *H) t48WwtpSupplyLogCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		LogCode          string  `json:"logCode"`
		PlantID          uint    `json:"plantId"`
		CustomerID       uint    `json:"customerId"`
		CustomerName     string  `json:"customerName"`
		Period           string  `json:"period"`
		WwtpTreatedWanM3 float64 `json:"wwtpTreatedWanM3"`
		ProducedWanM3    float64 `json:"producedWanM3"`
		SuppliedWanM3    float64 `json:"suppliedWanM3"`
		SelfUsedWanM3    float64 `json:"selfUsedWanM3"`
		TurbidityNtu     float64 `json:"turbidityNtu"`
		ResidualChlorine float64 `json:"residualChlorine"`
		Bod5MgL          float64 `json:"bod5MgL"`
		Nh3nMgL          float64 `json:"nh3nMgL"`
		UnitPriceYuan    float64 `json:"unitPriceYuan"`
		QualityNote      string  `json:"qualityNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择厂站")
		return
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权为该厂站登记再生水产供销台账")
		return
	}
	_, _, period, ok := t48WwtpParsePeriod(in.Period)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "统计月份格式必须为 YYYY-MM")
		return
	}
	if in.WwtpTreatedWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：同期污水厂处理总量必须大于 0（万m³）")
		return
	}
	if in.ProducedWanM3 < 0 || in.SuppliedWanM3 < 0 || in.SelfUsedWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "业务门禁：产出量、外供量与厂内自用量不能为负数")
		return
	}
	if in.ProducedWanM3 > in.WwtpTreatedWanM3 {
		resp.Fail(c, http.StatusBadRequest, "水量守恒硬门禁：再生水产出量严禁大于同期污水处理总量")
		return
	}
	if in.SuppliedWanM3+in.SelfUsedWanM3 > in.ProducedWanM3+1e-6 {
		resp.Fail(c, http.StatusBadRequest, "产销水量守恒倒挂拦截：外供销售量与厂内回用量之和严禁大于再生水产出量")
		return
	}
	if in.TurbidityNtu < 0 || in.ResidualChlorine < 0 || in.Bod5MgL < 0 || in.Nh3nMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "水质指标不能为负数")
		return
	}

	custName := t48WwtpClip(in.CustomerName, 128)
	unitPrice := in.UnitPriceYuan
	usageCat := ""
	if in.CustomerID > 0 {
		var cu T48ReclaimedCustomer
		if h.DB.Limit(1).Find(&cu, in.CustomerID); cu.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "所选再生水大用户不存在")
			return
		}
		if !bizHasPlant(sc, cu.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权引用该厂站再生水大用户")
			return
		}
		if custName == "" {
			custName = cu.CustomerName
		}
		if unitPrice <= 0 {
			unitPrice = cu.UnitPriceYuan
		}
		usageCat = cu.UsageCategory
	}
	if custName == "" {
		resp.Fail(c, http.StatusBadRequest, "请选择再生水大用户或填写用户名称")
		return
	}
	if unitPrice <= 0 {
		resp.Fail(c, http.StatusBadRequest, "再生水结算单价必须大于 0（元/m³）")
		return
	}
	code := strings.TrimSpace(in.LogCode)
	if code == "" {
		code = t48WwtpNextCode("RL")
	}
	var dup int64
	h.DB.Model(&T48ReclaimedSupplyLog{}).Where("log_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("产供销台账编号 %s 已存在", code))
		return
	}
	rec := T48ReclaimedSupplyLog{
		LogCode:          t48WwtpClip(code, 48),
		PlantID:          in.PlantID,
		CustomerID:       in.CustomerID,
		CustomerName:     custName,
		Period:           period,
		WwtpTreatedWanM3: httputil.Round2(in.WwtpTreatedWanM3),
		ProducedWanM3:    httputil.Round2(in.ProducedWanM3),
		SuppliedWanM3:    httputil.Round2(in.SuppliedWanM3),
		SelfUsedWanM3:    httputil.Round2(in.SelfUsedWanM3),
		TurbidityNtu:     httputil.Round2(in.TurbidityNtu),
		ResidualChlorine: httputil.Round2(in.ResidualChlorine),
		Bod5MgL:          httputil.Round2(in.Bod5MgL),
		Nh3nMgL:          httputil.Round2(in.Nh3nMgL),
		UnitPriceYuan:    httputil.Round2(unitPrice),
		Status:           "draft",
		QualityNote:      t48WwtpClip(in.QualityNote, 512),
	}
	t48WwtpEvalSupplyMetrics(&rec)
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记再生水产供销台账失败："+err.Error())
		return
	}
	custUsage := map[uint]string{}
	if usageCat != "" {
		custUsage[rec.CustomerID] = usageCat
	}
	t48WwtpFillSupplyLog(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), custUsage)
	resp.OK(c, rec)
}

func (h *H) t48WwtpSupplyLogSettle(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48ReclaimedSupplyLog
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "再生水产供销台账不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权结算该厂站再生水台账")
		return
	}
	if rec.Status == "settled" {
		resp.Fail(c, http.StatusBadRequest, "该再生水台账已完成结算，请勿重复操作")
		return
	}
	var in struct {
		QualityNote string `json:"qualityNote"`
	}
	_ = c.ShouldBindJSON(&in)
	note := t48WwtpClip(in.QualityNote, 512)
	if note == "" {
		note = strings.TrimSpace(rec.QualityNote)
	}
	if !rec.QualityPass && note == "" {
		resp.Fail(c, http.StatusBadRequest, "水质硬门禁：再生水水质综合判定不达标，必须填写异常处置说明（qualityNote）后方可结算外供")
		return
	}
	rec.QualityNote = note
	rec.Status = "settled"
	t48WwtpEvalSupplyMetrics(&rec)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "结算再生水台账失败："+err.Error())
		return
	}
	custUsage := map[uint]string{}
	if rec.CustomerID > 0 {
		var cu T48ReclaimedCustomer
		if h.DB.Limit(1).Find(&cu, rec.CustomerID); cu.ID > 0 {
			custUsage[cu.ID] = cu.UsageCategory
		}
	}
	t48WwtpFillSupplyLog(&rec, t48WwtpPlantMap(h.DB, []uint{rec.PlantID}), custUsage)
	resp.OK(c, rec)
}

func (h *H) t48WwtpSupplyLogDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48WwtpID(c)
	if !ok {
		return
	}
	var rec T48ReclaimedSupplyLog
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "再生水产供销台账不存在")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站再生水产供销详情")
		return
	}
	pnames := t48WwtpPlantMap(h.DB, []uint{rec.PlantID})
	custUsage := map[uint]string{}
	var cust *T48ReclaimedCustomer
	usageCat := "industrial_cooling"
	if rec.CustomerID > 0 {
		var cu T48ReclaimedCustomer
		if h.DB.Limit(1).Find(&cu, rec.CustomerID); cu.ID > 0 {
			t48WwtpFillCustomer(&cu, pnames)
			cust = &cu
			custUsage[cu.ID] = cu.UsageCategory
			usageCat = cu.UsageCategory
		}
	}
	t48WwtpFillSupplyLog(&rec, pnames, custUsage)

	stdCode, stdTitle, checks, allPass := t48WwtpBuildReclaimedStdChecks(rec, usageCat)
	unutilized := httputil.Round2(math.Max(0, rec.ProducedWanM3-rec.SuppliedWanM3-rec.SelfUsedWanM3))
	savedUnit := t48WwtpFreshWaterRefPrice - rec.UnitPriceYuan
	if savedUnit < 0 {
		savedUnit = 0
	}
	waterBalance := gin.H{
		"wwtpTreatedWanM3": rec.WwtpTreatedWanM3,
		"producedWanM3":    rec.ProducedWanM3,
		"suppliedWanM3":    rec.SuppliedWanM3,
		"selfUsedWanM3":    rec.SelfUsedWanM3,
		"unutilizedWanM3":  unutilized,
		"reuseRatePct":     rec.ReuseRatePct,
		"conserved":        rec.ProducedWanM3 <= rec.WwtpTreatedWanM3+1e-6 && rec.SuppliedWanM3+rec.SelfUsedWanM3 <= rec.ProducedWanM3+1e-6,
	}
	contractNo := "--"
	pipelineDn := "--"
	contactName := "--"
	if cust != nil {
		if cust.ContractNo != "" {
			contractNo = cust.ContractNo
		}
		if cust.PipelineDn != "" {
			pipelineDn = cust.PipelineDn
		}
		if cust.ContactName != "" {
			contactName = cust.ContactName
		}
	}
	statement := gin.H{
		"statementNo":         "STM-" + rec.LogCode,
		"period":              rec.Period,
		"supplierName":        pnames[rec.PlantID],
		"customerName":        rec.CustomerName,
		"contractNo":          contractNo,
		"pipelineDn":          pipelineDn,
		"contactName":         contactName,
		"standardCode":        stdCode,
		"standardTitle":       stdTitle,
		"suppliedWanM3":       rec.SuppliedWanM3,
		"selfUsedWanM3":       rec.SelfUsedWanM3,
		"unitPriceYuan":       rec.UnitPriceYuan,
		"amountWanYuan":       rec.RevenueWan,
		"amountYuan":          httputil.Round2(rec.RevenueWan * 10000.0),
		"freshWaterRefYuan":   t48WwtpFreshWaterRefPrice,
		"savedUnitYuan":       httputil.Round2(savedUnit),
		"freshWaterSavedWan":  rec.FreshWaterSavedWan,
		"qualityPass":         rec.QualityPass,
		"overallStandardPass": allPass,
		"status":              rec.Status,
		"statusName":          rec.StatusName,
		"qualityNote":         rec.QualityNote,
		"generatedAt":         bizNow().Format("2006-01-02 15:04"),
		"formulaText":         fmt.Sprintf("应收水费 = %.2f 万m³ × %.2f 元/m³ = %.2f 万元；节水效益 = %.2f×(%.2f-%.2f) + %.2f×%.2f = %.2f 万元", rec.SuppliedWanM3, rec.UnitPriceYuan, rec.RevenueWan, rec.SuppliedWanM3, t48WwtpFreshWaterRefPrice, rec.UnitPriceYuan, rec.SelfUsedWanM3, t48WwtpFreshWaterRefPrice, rec.FreshWaterSavedWan),
	}
	resp.OK(c, gin.H{
		"log":                 rec,
		"customer":            cust,
		"standardCode":        stdCode,
		"standardTitle":       stdTitle,
		"standardChecks":      checks,
		"overallStandardPass": allPass,
		"waterBalance":        waterBalance,
		"statement":           statement,
	})
}

// ---------------------------------------------------------------- 幂等初始化业务数据（严格空库守卫）

// PolishT48WwtpReclaimedDemoData 按唯一业务编码幂等初始化苏州污水厂生产计划、工艺变更、HJ355校准及再生水运营数据。
// 内置严格空库守卫：db 为 nil、无 plants 表或 plants 为 0 行时直接返回 nil，绝不执行 AutoMigrate 或写数。
func PolishT48WwtpReclaimedDemoData(db *gorm.DB) error {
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
		&T48WwtpProdPlan{},
		&T48WwtpProcessChange{},
		&T48Hj355Calibration{},
		&T48ReclaimedCustomer{},
		&T48ReclaimedSupplyLog{},
		&T49WwtpBioDiagnostic{},
		&T49Hj355QcDetail{},
	); err != nil {
		return err
	}

	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}
	capOf := func(p model.Plant, fallback float64) float64 {
		if p.Capacity > 0 {
			return p.Capacity
		}
		return fallback
	}
	now := bizNow()
	curPeriod := now.Format("2006-01")
	prevPeriod := now.AddDate(0, -1, 0).Format("2006-01")
	prev2Period := now.AddDate(0, -2, 0).Format("2006-01")
	appliedAt1 := now.Add(-36 * time.Hour)
	appliedAt2 := now.Add(-120 * time.Hour)
	appliedAt3 := now.Add(-200 * time.Hour)
	rolledAt := now.Add(-72 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 污水处理厂月度生产计划（10 份）
		p0, p1, p2, p3, p4 := pAt(0), pAt(1), pAt(2), pAt(3), pAt(4)
		c0, c1, c2, c3, c4 := capOf(p0, 20), capOf(p1, 15), capOf(p2, 12), capOf(p3, 10), capOf(p4, 8)
		planSeeds := []T48WwtpProdPlan{
			{
				PlanCode: "WP-202610-PJ", PlantID: p0.ID, Period: prev2Period,
				DesignCapWanM3D: c0, PlanVolumeWanM3: httputil.Round2(c0 * 31 * 0.82), ActualVolumeWanM3: httputil.Round2(c0 * 31 * 0.81),
				PlanPowerKwhM3: 0.305, ActualPowerKwhM3: 0.298,
				PlanCarbonGM3: 17.5, ActualCarbonGM3: 16.8,
				PlanPacGM3: 23.5, ActualPacGM3: 22.4,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 58.2,
				Status: "closed", ApproverName: "张维明",
				Note: "10月秋季水温适宜，精准曝气联动鼓风机变频节能效果明显，已锁账。",
			},
			{
				PlanCode: "WP-202610-YC", PlantID: p1.ID, Period: prev2Period,
				DesignCapWanM3D: c1, PlanVolumeWanM3: httputil.Round2(c1 * 31 * 0.80), ActualVolumeWanM3: httputil.Round2(c1 * 31 * 0.78),
				PlanPowerKwhM3: 0.320, ActualPowerKwhM3: 0.315,
				PlanCarbonGM3: 19.0, ActualCarbonGM3: 18.4,
				PlanPacGM3: 25.0, ActualPacGM3: 24.1,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 59.0,
				Status: "closed", ApproverName: "吴志强",
				Note: "工业园排水稳定，各项单耗指标优于计划基准。",
			},
			{
				PlanCode: "WP-202611-PJ", PlantID: p0.ID, Period: prevPeriod,
				DesignCapWanM3D: c0, PlanVolumeWanM3: httputil.Round2(c0 * 30 * 0.84), ActualVolumeWanM3: httputil.Round2(c0 * 30 * 0.83),
				PlanPowerKwhM3: 0.310, ActualPowerKwhM3: 0.302,
				PlanCarbonGM3: 18.0, ActualCarbonGM3: 17.2,
				PlanPacGM3: 24.0, ActualPacGM3: 22.8,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 58.6,
				Status: "closed", ApproverName: "张维明",
				Note: "11月秋末进水稳定，精确曝气与碳源前馈联动降耗显著，已结案锁账。",
			},
			{
				PlanCode: "WP-202611-YC", PlantID: p1.ID, Period: prevPeriod,
				DesignCapWanM3D: c1, PlanVolumeWanM3: httputil.Round2(c1 * 30 * 0.81), ActualVolumeWanM3: httputil.Round2(c1 * 30 * 0.79),
				PlanPowerKwhM3: 0.325, ActualPowerKwhM3: 0.348,
				PlanCarbonGM3: 19.5, ActualCarbonGM3: 22.6,
				PlanPacGM3: 25.5, ActualPacGM3: 24.9,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 59.3,
				Status: "closed", ApproverName: "吴志强",
				Note: "11月下旬园区企业排水低碳氮比偏明显，碳源与电耗略超预算。",
			},
			{
				PlanCode: "WP-202611-HQ", PlantID: p2.ID, Period: prevPeriod,
				DesignCapWanM3D: c2, PlanVolumeWanM3: httputil.Round2(c2 * 30 * 0.76), ActualVolumeWanM3: httputil.Round2(c2 * 30 * 0.54),
				PlanPowerKwhM3: 0.335, ActualPowerKwhM3: 0.330,
				PlanCarbonGM3: 17.0, ActualCarbonGM3: 16.5,
				PlanPacGM3: 22.5, ActualPacGM3: 21.8,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 57.5,
				Status: "closed", ApproverName: "吴志强",
				Note: "片区主干管迁改导流导致11月负荷偏低，运行单耗受控。",
			},
			{
				PlanCode: "WP-202612-PJ", PlantID: p0.ID, Period: curPeriod,
				DesignCapWanM3D: c0, PlanVolumeWanM3: httputil.Round2(c0 * 31 * 0.85), ActualVolumeWanM3: httputil.Round2(c0 * 20 * 0.84),
				PlanPowerKwhM3: 0.320, ActualPowerKwhM3: 0.318,
				PlanCarbonGM3: 19.5, ActualCarbonGM3: 18.9,
				PlanPacGM3: 25.0, ActualPacGM3: 24.3,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 59.1,
				Status: "executing", ApproverName: "张维明",
				Note: "低温季提高硝化安全裕度，运行平稳受控。",
			},
			{
				PlanCode: "WP-202612-YC", PlantID: p1.ID, Period: curPeriod,
				DesignCapWanM3D: c1, PlanVolumeWanM3: httputil.Round2(c1 * 31 * 0.82), ActualVolumeWanM3: httputil.Round2(c1 * 20 * 0.80),
				PlanPowerKwhM3: 0.330, ActualPowerKwhM3: 0.362,
				PlanCarbonGM3: 20.0, ActualCarbonGM3: 23.4,
				PlanPacGM3: 26.0, ActualPacGM3: 25.5,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 59.4,
				Status: "executing", ApproverName: "吴志强",
				Note: "受工业园进水氨氮波动影响，本月电耗及碳源单耗略超预算，已启动精细调控。",
			},
			{
				PlanCode: "WP-202612-HQ", PlantID: p2.ID, Period: curPeriod,
				DesignCapWanM3D: c2, PlanVolumeWanM3: httputil.Round2(c2 * 31 * 0.78), ActualVolumeWanM3: httputil.Round2(c2 * 20 * 0.76),
				PlanPowerKwhM3: 0.340, ActualPowerKwhM3: 0.331,
				PlanCarbonGM3: 17.5, ActualCarbonGM3: 16.9,
				PlanPacGM3: 23.0, ActualPacGM3: 22.1,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 57.9,
				Status: "approved", ApproverName: "吴志强",
				Note: "MBR膜池化学强化反洗按周滚动执行，单耗保持在行业优值区间。",
			},
			{
				PlanCode: "WP-202612-JH", PlantID: p3.ID, Period: curPeriod,
				DesignCapWanM3D: c3, PlanVolumeWanM3: httputil.Round2(c3 * 31 * 0.76), ActualVolumeWanM3: 0,
				PlanPowerKwhM3: 0.320, ActualPowerKwhM3: 0,
				PlanCarbonGM3: 18.5, ActualCarbonGM3: 0,
				PlanPacGM3: 24.5, ActualPacGM3: 0,
				TargetSludgeMoisturePct: 80.0, ActualSludgeMoisturePct: 0,
				Status: "draft", ApproverName: "",
				Note: "金湖片区管网清淤期间水量预测草案，待厂长审核下达。",
			},
			{
				PlanCode: "WP-202612-DH", PlantID: p4.ID, Period: curPeriod,
				DesignCapWanM3D: c4, PlanVolumeWanM3: httputil.Round2(c4 * 31 * 0.80), ActualVolumeWanM3: httputil.Round2(c4 * 20 * 0.79),
				PlanPowerKwhM3: 0.315, ActualPowerKwhM3: 0.309,
				PlanCarbonGM3: 18.0, ActualCarbonGM3: 17.6,
				PlanPacGM3: 24.0, ActualPacGM3: 28.6,
				TargetSludgeMoisturePct: 60.0, ActualSludgeMoisturePct: 61.2,
				Status: "executing", ApproverName: "张维明",
				Note: "东湖厂高效沉淀池PAC单耗超预算且出泥含水率略超标，已列入本周工艺复盘。",
			},
		}
		for _, ps := range planSeeds {
			t48WwtpEvalPlan(&ps)
			var cnt int64
			if err := tx.Model(&T48WwtpProdPlan{}).Where("plan_code = ?", ps.PlanCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&ps).Error; err != nil {
					return err
				}
			}
		}

		// 1B. 核心生化工艺诊断与精准加药/精确曝气（10 条，覆盖最优/膨胀/低C:N/过曝气/过投PAC/过投碳源）
		bioSeeds := []T49WwtpBioDiagnostic{
			{
				DiagCode: "BIO-202612-PJ-01", PlantID: p0.ID, DiagDate: now.AddDate(0, 0, -1).Format("2006-01-02"),
				InflowM3D: 168000, InCodMgL: 315, InBod5MgL: 162, InTnMgL: 36.0, InTpMgL: 3.9, OutTnMgL: 8.2, OutTpMgL: 0.22,
				MlssMgL: 3450, MlvssRatio: 0.71, Sv30Pct: 38, AerobicVolM3: 72000, AirFlowNm3D: 890000,
				ActualCarbonKgD: 0, ActualPacKgD: 4950, WaterTempC: 14.5, EngineerName: "许晨曦",
			},
			{
				DiagCode: "BIO-202612-PJ-02", PlantID: p0.ID, DiagDate: now.AddDate(0, 0, -3).Format("2006-01-02"),
				InflowM3D: 164000, InCodMgL: 308, InBod5MgL: 158, InTnMgL: 35.5, InTpMgL: 3.8, OutTnMgL: 8.6, OutTpMgL: 0.24,
				MlssMgL: 3300, MlvssRatio: 0.70, Sv30Pct: 40, AerobicVolM3: 72000, AirFlowNm3D: 910000,
				ActualCarbonKgD: 0, ActualPacKgD: 4600, WaterTempC: 14.8, EngineerName: "许晨曦",
			},
			{
				DiagCode: "BIO-202612-YC-01", PlantID: p1.ID, DiagDate: now.AddDate(0, 0, -1).Format("2006-01-02"),
				InflowM3D: 122000, InCodMgL: 292, InBod5MgL: 124, InTnMgL: 40.0, InTpMgL: 4.1, OutTnMgL: 9.8, OutTpMgL: 0.26,
				MlssMgL: 3650, MlvssRatio: 0.69, Sv30Pct: 42, AerobicVolM3: 54000, AirFlowNm3D: 695000,
				ActualCarbonKgD: 4850, ActualPacKgD: 3900, WaterTempC: 11.4, EngineerName: "周建平",
			},
			{
				DiagCode: "BIO-202612-YC-02", PlantID: p1.ID, DiagDate: now.AddDate(0, 0, -4).Format("2006-01-02"),
				InflowM3D: 118000, InCodMgL: 278, InBod5MgL: 118, InTnMgL: 38.2, InTpMgL: 3.9, OutTnMgL: 9.4, OutTpMgL: 0.25,
				MlssMgL: 3400, MlvssRatio: 0.68, Sv30Pct: 62, AerobicVolM3: 54000, AirFlowNm3D: 680000,
				ActualCarbonKgD: 4300, ActualPacKgD: 3650, WaterTempC: 11.8, EngineerName: "周建平",
			},
			{
				DiagCode: "BIO-202612-HQ-01", PlantID: p2.ID, DiagDate: now.AddDate(0, 0, -2).Format("2006-01-02"),
				InflowM3D: 94000, InCodMgL: 325, InBod5MgL: 168, InTnMgL: 37.0, InTpMgL: 4.0, OutTnMgL: 7.9, OutTpMgL: 0.20,
				MlssMgL: 3900, MlvssRatio: 0.72, Sv30Pct: 46, AerobicVolM3: 48000, AirFlowNm3D: 735000,
				ActualCarbonKgD: 0, ActualPacKgD: 2950, WaterTempC: 13.6, EngineerName: "林静雯",
			},
			{
				DiagCode: "BIO-202612-HQ-02", PlantID: p2.ID, DiagDate: now.AddDate(0, 0, -5).Format("2006-01-02"),
				InflowM3D: 92000, InCodMgL: 312, InBod5MgL: 162, InTnMgL: 35.8, InTpMgL: 3.7, OutTnMgL: 8.1, OutTpMgL: 0.21,
				MlssMgL: 3800, MlvssRatio: 0.72, Sv30Pct: 43, AerobicVolM3: 48000, AirFlowNm3D: 540000,
				ActualCarbonKgD: 0, ActualPacKgD: 2700, WaterTempC: 14.0, EngineerName: "林静雯",
			},
			{
				DiagCode: "BIO-202612-JH-01", PlantID: p3.ID, DiagDate: now.AddDate(0, 0, -1).Format("2006-01-02"),
				InflowM3D: 76000, InCodMgL: 280, InBod5MgL: 142, InTnMgL: 34.0, InTpMgL: 3.6, OutTnMgL: 8.5, OutTpMgL: 0.18,
				MlssMgL: 3250, MlvssRatio: 0.67, Sv30Pct: 58, AerobicVolM3: 38000, AirFlowNm3D: 430000,
				ActualCarbonKgD: 0, ActualPacKgD: 2150, WaterTempC: 13.2, EngineerName: "陈启明",
			},
			{
				DiagCode: "BIO-202612-JH-02", PlantID: p3.ID, DiagDate: now.AddDate(0, 0, -6).Format("2006-01-02"),
				InflowM3D: 78000, InCodMgL: 295, InBod5MgL: 148, InTnMgL: 36.2, InTpMgL: 3.8, OutTnMgL: 8.4, OutTpMgL: 0.23,
				MlssMgL: 3180, MlvssRatio: 0.69, Sv30Pct: 35, AerobicVolM3: 38000, AirFlowNm3D: 425000,
				ActualCarbonKgD: 0, ActualPacKgD: 2300, WaterTempC: 14.1, EngineerName: "陈启明",
			},
			{
				DiagCode: "BIO-202612-DH-01", PlantID: p4.ID, DiagDate: now.AddDate(0, 0, -2).Format("2006-01-02"),
				InflowM3D: 64000, InCodMgL: 286, InBod5MgL: 144, InTnMgL: 35.0, InTpMgL: 3.5, OutTnMgL: 8.2, OutTpMgL: 0.16,
				MlssMgL: 3500, MlvssRatio: 0.68, Sv30Pct: 39, AerobicVolM3: 32000, AirFlowNm3D: 355000,
				ActualCarbonKgD: 0, ActualPacKgD: 3750, WaterTempC: 13.8, EngineerName: "陆凯旋",
			},
			{
				DiagCode: "BIO-202612-DH-02", PlantID: p4.ID, DiagDate: now.AddDate(0, 0, -5).Format("2006-01-02"),
				InflowM3D: 65000, InCodMgL: 274, InBod5MgL: 130, InTnMgL: 37.5, InTpMgL: 3.9, OutTnMgL: 8.8, OutTpMgL: 0.22,
				MlssMgL: 3350, MlvssRatio: 0.69, Sv30Pct: 36, AerobicVolM3: 32000, AirFlowNm3D: 362000,
				ActualCarbonKgD: 2680, ActualPacKgD: 2050, WaterTempC: 14.2, EngineerName: "陆凯旋",
			},
		}
		for _, bs := range bioSeeds {
			t48WwtpEvalBioDiag(&bs)
			var cnt int64
			if err := tx.Model(&T49WwtpBioDiagnostic{}).Where("diag_code = ?", bs.DiagCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&bs).Error; err != nil {
					return err
				}
			}
		}

		// 2. 核心工艺参数变更审批（8 条，覆盖全部 6 种状态）
		changeSeeds := []T48WwtpProcessChange{
			{
				ChangeCode: "PC-202612-001", PlantID: p0.ID, ProcessUnit: "a2o_bio",
				ParamName: "好氧区溶解氧DO", ParamUnit: "mg/L", BeforeVal: "1.8", AfterVal: "2.4",
				ChangeReason: "低温季进水氨氮升高至42mg/L，需提升DO保障硝化菌活性并延长污泥龄SRT",
				RiskLevel:    "high", RiskAssessment: "鼓风机能耗预计上升约4.5%，若末段DO过高可能影响内回流反硝化脱氮效率。",
				RollbackPlan:  "一旦缺氧区ORP高于-50mV或出水TN连续2小时超8.5mg/L，立即将DO设定回退至1.8mg/L并复核鼓风机导叶开度。",
				ApplicantName: "许晨曦", ApproverName: "张维明", ExecutorName: "工艺运行一班",
				Status: "applied", AppliedAt: &appliedAt1,
				ReviewNote: "低温应急保质方案充分，准予执行并加强缺氧区ORP巡检。",
			},
			{
				ChangeCode: "PC-202612-002", PlantID: p1.ID, ProcessUnit: "chem_dosing",
				ParamName: "乙酸钠投加系数", ParamUnit: "g/gNO3-N", BeforeVal: "3.8", AfterVal: "4.6",
				ChangeReason: "低碳氮比进水（C/N=3.1）导致反硝化滤池出水总氮逼近10mg/L控制红线",
				RiskLevel:    "high", RiskAssessment: "碳源过量投加可能造成出水COD短时反弹，需同步盯防排口COD在线趋势。",
				RollbackPlan:  "如反硝化滤池出水COD单小时升高超过4mg/L或日均值大于22mg/L，立即切回3.8并关闭备用加药计量泵。",
				ApplicantName: "周建平", ApproverName: "", ExecutorName: "",
				Status: "submitted",
			},
			{
				ChangeCode: "PC-202612-003", PlantID: p2.ID, ProcessUnit: "mbr_mem",
				ParamName: "膜通量设定", ParamUnit: "LMH", BeforeVal: "15.5", AfterVal: "17.0",
				ChangeReason: "晚高峰进水量短暂攀升，需适度提高膜组通量避免调节池高液位溢流",
				RiskLevel:    "normal", RiskAssessment: "跨膜压差TMP当前稳定在18kPa，短期提升1.5LMH在膜组安全运行窗口内。",
				RollbackPlan:  "TMP升至30kPa以上时自动恢复15.5LMH并触发在线维护性化学清洗。",
				ApplicantName: "林静雯", ApproverName: "吴志强", ExecutorName: "",
				Status:     "approved",
				ReviewNote: "同意晚高峰期间动态微调，注意记录TMP爬升速率。",
			},
			{
				ChangeCode: "PC-202612-004", PlantID: p0.ID, ProcessUnit: "blower",
				ParamName: "硝化液内回流比", ParamUnit: "%", BeforeVal: "220", AfterVal: "280",
				ChangeReason: "前期试运行提升总氮去除率，观察对缺氧区溶解氧夹带影响",
				RiskLevel:    "normal", RiskAssessment: "内回流泵电流处于额定85%以内。",
				RollbackPlan:  "缺氧区DO超过0.4mg/L时恢复至220%。",
				ApplicantName: "陆凯旋", ApproverName: "张维明", ExecutorName: "工艺运行一班",
				Status: "rolled_back", AppliedAt: &appliedAt2, RolledBackAt: &rolledAt,
				ReviewNote: "【回退留痕】试运行后缺氧区DO升至0.55mg/L影响脱氮，已按预案回退至220%。",
			},
			{
				ChangeCode: "PC-202612-005", PlantID: p3.ID, ProcessUnit: "chem_dosing",
				ParamName: "PAC投加比", ParamUnit: "g/m³", BeforeVal: "24", AfterVal: "18",
				ChangeReason: "拟降低高效沉淀池除磷剂投加比压降药耗",
				RiskLevel:    "normal", RiskAssessment: "进水总磷仍波动在4.2mg/L，削减幅度偏大存在出水超标风险。",
				RollbackPlan:  "总磷高于0.25mg/L时恢复24g/m³。",
				ApplicantName: "陈启明", ApproverName: "吴志强",
				Status:     "rejected",
				ReviewNote: "当前进水总磷偏高，直接下调25%风险过大，建议改为先试探性下调至22g/m³并补报验证方案。",
			},
			{
				ChangeCode: "PC-202612-006", PlantID: p2.ID, ProcessUnit: "blower",
				ParamName: "精确曝气气水比上限", ParamUnit: "Nm³/m³", BeforeVal: "7.8", AfterVal: "5.8",
				ChangeReason: "生化诊断提示虎丘厂气水比偏高存在过曝气浪费，拟优化鼓风机导叶控制上限",
				RiskLevel:    "high", RiskAssessment: "预计日节电约1800kWh；需防局部低DO区氨氮瞬时波动。",
				RollbackPlan:  "若好氧末段DO低于1.5mg/L持续30分钟或出水氨氮大于1.5mg/L，立即放开至6.8并启动备用风机。",
				ApplicantName: "林静雯", ApproverName: "", ExecutorName: "",
				Status: "submitted",
			},
			{
				ChangeCode: "PC-202612-007", PlantID: p4.ID, ProcessUnit: "denitr_filter",
				ParamName: "反硝化滤池反冲洗周期", ParamUnit: "h", BeforeVal: "24", AfterVal: "30",
				ChangeReason: "近期进水SS偏低，滤池水头损失爬升缓慢，拟适当延长反洗周期降低自用水率",
				RiskLevel:    "normal", RiskAssessment: "需同步观测出水SS及亚硝酸盐累积。",
				RollbackPlan:  "滤层压差达18kPa或出水浊度超1.5NTU时立即恢复24h强制反洗。",
				ApplicantName: "陆凯旋", ApproverName: "张维明", ExecutorName: "深度处理班",
				Status: "applied", AppliedAt: &appliedAt3,
				ReviewNote: "准予试行，注意对比反洗水量下降幅度。",
			},
			{
				ChangeCode: "PC-202612-008", PlantID: p1.ID, ProcessUnit: "disinfect",
				ParamName: "紫外消毒模块功率档位", ParamUnit: "%", BeforeVal: "80", AfterVal: "90",
				ChangeReason: "拟应对再生水大用户余氯联控前道生物负荷波动，起草提档预案",
				RiskLevel:    "normal", RiskAssessment: "电耗预计增加约0.004 kWh/m³。",
				RollbackPlan:  "连续7日粪大肠菌群远低于限值时回调至80%。",
				ApplicantName: "周建平", ApproverName: "", ExecutorName: "",
				Status: "draft",
			},
		}
		for _, ch := range changeSeeds {
			var cnt int64
			if err := tx.Model(&T48WwtpProcessChange{}).Where("change_code = ?", ch.ChangeCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&ch).Error; err != nil {
					return err
				}
			}
		}

		// 3. HJ 355-2019 在线仪表校准与比对台账（10 条）
		type calSeedSpec struct {
			Code    string
			PlantID uint
			Point   string
			Factor  string
			Model   string
			CalType string
			StdVal  float64
			AnaVal  float64
			DaysAgo int
			Op      string
			Rectify string
			Status  string
		}
		calSpecs := []calSeedSpec{
			{"CAL-HJ355-202612-01", p0.ID, "总排口在线监测站 DW001", "COD", "HACH CODmax II", "standard_check", 50.0, 48.2, 2, "自控仪表班", "", "verified"},
			{"CAL-HJ355-202612-02", p0.ID, "总排口在线监测站 DW001", "NH3N", "聚光氨氮在线分析仪", "actual_sample_compare", 1.20, 1.26, 8, "自控仪表班", "", "verified"},
			{"CAL-HJ355-202612-03", p1.ID, "总排口在线监测站 DW002", "COD", "E+H Liquiline CA80", "standard_check", 50.0, 57.5, 1, "自控仪表班", "已排查消解池光学窗口轻度结垢，完成清洗并重新标定校准曲线。", "rectifying"},
			{"CAL-HJ355-202612-04", p1.ID, "进水在线监测站 IN002", "pH", "Mettler M400", "zero_span_drift", 6.86, 6.98, 5, "许晨曦", "", "verified"},
			{"CAL-HJ355-202612-05", p2.ID, "总排口在线监测站 DW003", "TP", "岛津总磷分析仪 TP-4200", "actual_sample_compare", 0.30, 0.32, 26, "周建平", "", "recorded"},
			{"CAL-HJ355-202612-06", p2.ID, "总排口明渠流量堰", "FLOW", "KROHNE OPTIFLUX", "zero_span_drift", 1200.0, 1228.0, 4, "陆凯旋", "", "verified"},
			{"CAL-HJ355-202612-07", p0.ID, "总排口在线监测站 DW001", "TN", "E+H CA80TN", "actual_sample_compare", 8.50, 9.10, 12, "自控仪表班", "", "verified"},
			{"CAL-HJ355-202612-08", p3.ID, "总排口在线监测站 DW004", "NH3N", "HACH Amtax sc", "zero_span_drift", 5.00, 5.72, 2, "陈启明", "已更换氨气敏电极膜头及内充液，等待复检比对。", "rectifying"},
			{"CAL-HJ355-202612-09", p3.ID, "进水在线监测站 IN004", "COD", "力合科技 LF-COD", "standard_check", 100.0, 104.5, 6, "陈启明", "", "recorded"},
			{"CAL-HJ355-202612-10", p4.ID, "总排口在线监测站 DW005", "TP", "HACH Phosphax sc", "standard_check", 0.50, 0.48, 3, "陆凯旋", "", "verified"},
		}
		calByCode := map[string]T48Hj355Calibration{}
		for _, sp := range calSpecs {
			var existing T48Hj355Calibration
			tx.Where("cal_code = ?", sp.Code).Limit(1).Find(&existing)
			if existing.ID > 0 {
				calByCode[sp.Code] = existing
				continue
			}
			relErr, absErr, tolNote, qualified, cycleDays, _ := t48WwtpEvalHj355(sp.Factor, sp.CalType, sp.StdVal, sp.AnaVal)
			cd := now.AddDate(0, 0, -sp.DaysAgo)
			nd := cd.AddDate(0, 0, cycleDays)
			rec := T48Hj355Calibration{
				CalCode: sp.Code, PlantID: sp.PlantID, MonitorPoint: sp.Point, FactorCode: sp.Factor,
				InstrumentModel: sp.Model, CalType: sp.CalType,
				StdOrLabVal: sp.StdVal, AnalyzerVal: sp.AnaVal, Unit: t48WwtpFactorDefaultUnit[sp.Factor],
				RelErrorPct: relErr, AbsError: absErr, ToleranceNote: tolNote,
				Qualified: qualified, CycleDays: cycleDays,
				CalDate: cd.Format("2006-01-02"), NextDueDate: nd.Format("2006-01-02"),
				OperatorName: sp.Op, RectifyAction: sp.Rectify, Status: sp.Status,
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
			calByCode[sp.Code] = rec
		}

		// 3B. HJ 355 仪器运维日志与 24h 零点/量程漂移明细（12 条）
		type qcSeedSpec struct {
			Code      string
			CalCode   string
			PlantID   uint
			Point     string
			Factor    string
			DaysAgo   int
			ZeroDrift float64
			SpanDrift float64
			BatchNo   string
			Action    string
			Tech      string
			Remark    string
		}
		qcSpecs := []qcSeedSpec{
			{"QC-HJ-202612-01", "CAL-HJ355-202612-01", p0.ID, "总排口在线监测站 DW001", "COD", 2, 1.2, 2.8, "K2Cr2O7-202611A", "标液核查/消解池窗口超声清洗", "顾涛", "漂移远低于±5%/±10%限值"},
			{"QC-HJ-202612-02", "CAL-HJ355-202612-01", p0.ID, "总排口在线监测站 DW001", "COD", 9, 1.8, -3.4, "K2Cr2O7-202611A", "更换蠕动泵管与采样滤头", "顾涛", "更换后基线回归平稳"},
			{"QC-HJ-202612-03", "CAL-HJ355-202612-02", p0.ID, "总排口在线监测站 DW001", "NH3N", 4, 0.9, 3.1, "NH3-STD-202612B", "清洗采样管路/核查显色剂余量", "沈强", "试剂液位85%，状态正常"},
			{"QC-HJ-202612-04", "CAL-HJ355-202612-03", p1.ID, "总排口在线监测站 DW002", "COD", 1, 6.4, 12.6, "H2SO4-202610C", "紧急停机清洗光学消解池/更换计量阀", "周建平", "24h零点与量程漂移均超差，已转入整改工单"},
			{"QC-HJ-202612-05", "CAL-HJ355-202612-03", p1.ID, "总排口在线监测站 DW002", "COD", 8, 2.5, 4.9, "H2SO4-202610C", "常规管路冲洗与废液桶清运", "周建平", "前期运行正常"},
			{"QC-HJ-202612-06", "CAL-HJ355-202612-04", p1.ID, "进水在线监测站 IN002", "pH", 5, 1.1, 1.9, "BUF-PH686-202612", "电极活化与两点缓冲液标定", "许晨曦", "斜率98.6%，响应敏捷"},
			{"QC-HJ-202612-07", "CAL-HJ355-202612-05", p2.ID, "总排口在线监测站 DW003", "TP", 6, 2.2, 5.8, "TP-MO-202611D", "更换钼酸铵显色试剂与滤膜", "林静雯", "注意核查下次30天手工比对日期"},
			{"QC-HJ-202612-08", "CAL-HJ355-202612-06", p2.ID, "总排口明渠流量堰", "FLOW", 4, 0.6, 1.4, "-", "超声波液位探头擦拭与零点复核", "陆凯旋", "堰槽无淤积"},
			{"QC-HJ-202612-09", "CAL-HJ355-202612-07", p0.ID, "总排口在线监测站 DW001", "TN", 5, 2.0, 4.2, "TN-K2S2O8-202611", "更换过硫酸钾消解液并排空管路气泡", "顾涛", "符合HJ 355漂移要求"},
			{"QC-HJ-202612-10", "CAL-HJ355-202612-08", p3.ID, "总排口在线监测站 DW004", "NH3N", 2, -5.8, 11.2, "NH3-MEM-202612", "更换氨气敏电极膜头与参比内充液", "陈启明", "膜头老化致漂移超限，待24h稳定后复检"},
			{"QC-HJ-202612-11", "CAL-HJ355-202612-09", p3.ID, "进水在线监测站 IN004", "COD", 6, 1.9, 3.8, "COD-STD-202612A", "粗格栅采样器滤网反吹清洗", "陈启明", "采样正常"},
			{"QC-HJ-202612-12", "CAL-HJ355-202612-10", p4.ID, "总排口在线监测站 DW005", "TP", 3, -1.3, 2.6, "TP-STD-202612F", "标液核查与蠕动泵压力校准", "陆凯旋", "仪器状态良好"},
		}
		for _, qs := range qcSpecs {
			var cnt int64
			if err := tx.Model(&T49Hj355QcDetail{}).Where("qc_code = ?", qs.Code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt > 0 {
				continue
			}
			calID := calByCode[qs.CalCode].ID
			rec := T49Hj355QcDetail{
				QcCode: qs.Code, PlantID: qs.PlantID, CalibrationID: calID,
				MonitorPoint: qs.Point, FactorCode: qs.Factor,
				CheckDate:      now.AddDate(0, 0, -qs.DaysAgo).Format("2006-01-02"),
				ZeroDriftPct:   qs.ZeroDrift,
				SpanDriftPct:   qs.SpanDrift,
				ReagentBatchNo: qs.BatchNo,
				MaintAction:    qs.Action,
				TechName:       qs.Tech,
				Remark:         qs.Remark,
			}
			t48WwtpEvalHj355Qc(&rec)
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
		}

		// 4. 再生水大用户与现行国标合同台账（7 家，三大国标全覆盖）
		custSeeds := []T48ReclaimedCustomer{
			{
				CustomerCode: "RC-SZ-2026-001", PlantID: p0.ID, CustomerName: "华能苏州热电厂",
				UsageCategory: "industrial_cooling", WaterStandard: t48WwtpUsageStandard["industrial_cooling"],
				ContractNo: "HT-RC-2026-018", AnnualQuotaWanM3: 1800.0, UnitPriceYuan: 1.85,
				PipelineDn: "DN600", ContactName: "顾明哲", Status: "active",
				Note: "双回路循环冷却补充水专线直供，执行月度水质联动抄表结算。",
			},
			{
				CustomerCode: "RC-SZ-2026-002", PlantID: p1.ID, CustomerName: "园区市政绿化养护中心",
				UsageCategory: "municipal_misc", WaterStandard: t48WwtpUsageStandard["municipal_misc"],
				ContractNo: "HT-RC-2026-023", AnnualQuotaWanM3: 420.0, UnitPriceYuan: 1.60,
				PipelineDn: "DN300", ContactName: "沈玉霞", Status: "active",
				Note: "涵盖主干道冲洗与绿地浇灌自动取水栓，按月汇总水量结算。",
			},
			{
				CustomerCode: "RC-SZ-2026-003", PlantID: p2.ID, CustomerName: "平江河湿地景观补水工程",
				UsageCategory: "landscape_env", WaterStandard: t48WwtpUsageStandard["landscape_env"],
				ContractNo: "HT-RC-2026-031", AnnualQuotaWanM3: 960.0, UnitPriceYuan: 1.50,
				PipelineDn: "DN500", ContactName: "唐志宏", Status: "active",
				Note: "保障枯水期生态基流与河道活水循环，严格控制浊度与BOD5指标。",
			},
			{
				CustomerCode: "RC-SZ-2026-004", PlantID: p3.ID, CustomerName: "高新区工业园冷却水站",
				UsageCategory: "industrial_cooling", WaterStandard: t48WwtpUsageStandard["industrial_cooling"],
				ContractNo: "HT-RC-2026-045", AnnualQuotaWanM3: 680.0, UnitPriceYuan: 2.15,
				PipelineDn: "DN400", ContactName: "徐建辉", Status: "active",
				Note: "服务电子制造园区集中空调冷却塔，协议要求余氯稳定不低于0.2mg/L。",
			},
			{
				CustomerCode: "RC-SZ-2026-005", PlantID: p4.ID, CustomerName: "东湖环卫道路清扫补水站",
				UsageCategory: "municipal_misc", WaterStandard: t48WwtpUsageStandard["municipal_misc"],
				ContractNo: "HT-RC-2026-052", AnnualQuotaWanM3: 320.0, UnitPriceYuan: 1.65,
				PipelineDn: "DN250", ContactName: "王海燕", Status: "active",
				Note: "配备4座刷卡自动加水鹤管，供环卫洒水车与雾炮车全天候取用。",
			},
			{
				CustomerCode: "RC-SZ-2026-006", PlantID: p0.ID, CustomerName: "苏州金鸡湖生态水系补水专线",
				UsageCategory: "landscape_env", WaterStandard: t48WwtpUsageStandard["landscape_env"],
				ContractNo: "HT-RC-2026-060", AnnualQuotaWanM3: 1100.0, UnitPriceYuan: 1.45,
				PipelineDn: "DN500", ContactName: "韩松涛", Status: "active",
				Note: "生态景观补水严控BOD5≤6mg/L及氨氮≤5mg/L。",
			},
			{
				CustomerCode: "RC-SZ-2026-007", PlantID: p1.ID, CustomerName: "经开区新能源锂电冷却中心",
				UsageCategory: "industrial_cooling", WaterStandard: t48WwtpUsageStandard["industrial_cooling"],
				ContractNo: "HT-RC-2026-067", AnnualQuotaWanM3: 560.0, UnitPriceYuan: 2.05,
				PipelineDn: "DN350", ContactName: "赵敏峰", Status: "suspended",
				Note: "产线年度检修暂停取水，计划下月恢复。",
			},
		}
		custByCode := map[string]T48ReclaimedCustomer{}
		for _, cu := range custSeeds {
			var existing T48ReclaimedCustomer
			tx.Where("customer_code = ?", cu.CustomerCode).Limit(1).Find(&existing)
			if existing.ID == 0 {
				if err := tx.Create(&cu).Error; err != nil {
					return err
				}
				custByCode[cu.CustomerCode] = cu
			} else {
				custByCode[cu.CustomerCode] = existing
			}
		}

		// 5. 再生水产供销月度台账（10 条，覆盖近 3 个月多厂，严格保证水量守恒与回用率 18%~62%）
		c1Ref := custByCode["RC-SZ-2026-001"]
		c2Ref := custByCode["RC-SZ-2026-002"]
		c3Ref := custByCode["RC-SZ-2026-003"]
		c4Ref := custByCode["RC-SZ-2026-004"]
		c5Ref := custByCode["RC-SZ-2026-005"]
		c6Ref := custByCode["RC-SZ-2026-006"]
		mkLog := func(code string, pid uint, cu T48ReclaimedCustomer, period string, capVal, days, load, prodRatio, supShare, selfShare, turb, cl2, bod5, nh3n float64, status, note string) T48ReclaimedSupplyLog {
			treated := httputil.Round2(capVal * days * load)
			prod := httputil.Round2(treated * prodRatio)
			sup := httputil.Round2(prod * supShare)
			self := httputil.Round2(prod * selfShare)
			return T48ReclaimedSupplyLog{
				LogCode: code, PlantID: pid, CustomerID: cu.ID, CustomerName: cu.CustomerName,
				Period: period, WwtpTreatedWanM3: treated,
				ProducedWanM3: prod, SuppliedWanM3: sup, SelfUsedWanM3: self,
				TurbidityNtu: turb, ResidualChlorine: cl2, Bod5MgL: bod5, Nh3nMgL: nh3n,
				UnitPriceYuan: cu.UnitPriceYuan, Status: status, QualityNote: note,
			}
		}
		logSeeds := []T48ReclaimedSupplyLog{
			mkLog("RL-202610-PJ", p0.ID, c1Ref, prev2Period, c0, 31, 0.81, 0.42, 0.80, 0.14, 1.9, 0.44, 4.3, 1.0, "settled", "10月连续31日出水达标，已与热电厂核对签章。"),
			mkLog("RL-202610-YC", p1.ID, c2Ref, prev2Period, c1, 31, 0.78, 0.28, 0.74, 0.18, 2.4, 0.36, 5.2, 1.3, "settled", "市政绿化洒水稳定取用，已完成结算。"),
			mkLog("RL-202610-HQ", p2.ID, c3Ref, prev2Period, c2, 31, 0.75, 0.36, 0.78, 0.15, 1.5, 0.32, 4.1, 0.8, "settled", "湿地景观生态基流补水达标。"),
			mkLog("RL-202611-PJ", p0.ID, c1Ref, prevPeriod, c0, 30, 0.83, 0.45, 0.82, 0.13, 1.8, 0.48, 4.2, 0.9, "settled", "连续30日浊度与余氯全面优于GB/T 19923-2024工业冷却要求，已与热电厂确认对账。"),
			mkLog("RL-202611-YC", p1.ID, c2Ref, prevPeriod, c1, 30, 0.79, 0.30, 0.75, 0.17, 2.2, 0.38, 5.0, 1.2, "settled", "城市杂用水质抽检全部合格，已结清。"),
			mkLog("RL-202611-DH", p4.ID, c5Ref, prevPeriod, c4, 30, 0.77, 0.34, 0.76, 0.16, 2.8, 0.40, 5.6, 1.5, "settled", "环卫洒水车刷卡水量与总表核对一致。"),
			mkLog("RL-202612-PJ", p0.ID, c6Ref, curPeriod, c0, 20, 0.84, 0.48, 0.80, 0.14, 1.6, 0.34, 4.6, 0.8, "settled", "金鸡湖景观补水BOD5严格控制在6mg/L以下，优于GB/T 18921-2019。"),
			mkLog("RL-202612-YC", p1.ID, c2Ref, curPeriod, c1, 20, 0.80, 0.32, 0.74, 0.18, 2.6, 0.35, 5.8, 1.4, "draft", "市政取水栓月度在途水量汇总，待月底联合抄表后结算。"),
			mkLog("RL-202612-HQ", p2.ID, c3Ref, curPeriod, c2, 20, 0.76, 0.40, 0.76, 0.16, 1.4, 0.30, 3.9, 0.7, "settled", "湿地景观补水水质达标稳定，生态活水补给量同比提升12%。"),
			mkLog("RL-202612-JH", p3.ID, c4Ref, curPeriod, c3, 20, 0.75, 0.38, 0.79, 0.14, 5.8, 0.16, 7.4, 1.9, "draft", ""),
		}
		for _, lg := range logSeeds {
			t48WwtpEvalSupplyMetrics(&lg)
			var cnt int64
			if err := tx.Model(&T48ReclaimedSupplyLog{}).Where("log_code = ?", lg.LogCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&lg).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
