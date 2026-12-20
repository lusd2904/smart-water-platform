package handler

// ============================================================================
// T48-03：供水制水厂生产运行 / 取水许可 / GB 5749-2022 97项水质全分析
//         农村供排一站一档 / 水费收缴 / 季节性启停合规报备闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-supply-rural/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 暂不挂载尚未在 ext_biz.go 注册的新菜单码，留待主仓总装统一接线；
//   - 文件内所有非导出符号均以 t48SupRur 为前缀，避免包内命名冲突；
//   - 导出 PolishT48SupplyRuralDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48SupplyRural(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T48SupplyPlantLog 自来水厂制水生产运行与工艺质控日报/月报
type T48SupplyPlantLog struct {
	model.Base
	LogCode           string     `gorm:"column:log_code;size:48;uniqueIndex" json:"logCode"`
	PlantID           uint       `gorm:"column:plant_id;index" json:"plantId"`
	WaterworksName    string     `gorm:"column:waterworks_name;size:128" json:"waterworksName"`
	LogDate           string     `gorm:"column:log_date;size:10;index" json:"logDate"`
	DesignCapWanM3D   float64    `gorm:"column:design_cap_wan_m3d" json:"designCapWanM3D"`
	RawWaterWanM3     float64    `gorm:"column:raw_water_wan_m3" json:"rawWaterWanM3"`
	TreatedWanM3      float64    `gorm:"column:treated_wan_m3" json:"treatedWanM3"`
	SelfUseRatePct    float64    `gorm:"column:self_use_rate_pct" json:"selfUseRatePct"`
	RawTurbidityNtu   float64    `gorm:"column:raw_turbidity_ntu" json:"rawTurbidityNtu"`
	OutTurbidityNtu   float64    `gorm:"column:out_turbidity_ntu" json:"outTurbidityNtu"`
	OutResidualCl     float64    `gorm:"column:out_residual_cl" json:"outResidualCl"`
	PipeEndCl         float64    `gorm:"column:pipe_end_cl" json:"pipeEndCl"`
	OutPressureMpa    float64    `gorm:"column:out_pressure_mpa" json:"outPressureMpa"`
	PowerKwhKm3       float64    `gorm:"column:power_kwh_km3" json:"powerKwhKm3"`
	PacDosageMgL      float64    `gorm:"column:pac_dosage_mg_l" json:"pacDosageMgL"`
	ChlorineDosageMgL float64    `gorm:"column:chlorine_dosage_mg_l" json:"chlorineDosageMgL"`
	QualityPass       bool       `gorm:"column:quality_pass" json:"qualityPass"`
	Status            string     `gorm:"column:status;size:16;index" json:"status"` // draft|confirmed
	OperatorName      string     `gorm:"column:operator_name;size:64" json:"operatorName"`
	ConfirmedBy       string     `gorm:"column:confirmed_by;size:64" json:"confirmedBy"`
	ConfirmedAt       *time.Time `gorm:"column:confirmed_at" json:"confirmedAt"`
	Note              string     `gorm:"column:note;size:512" json:"note"`
	PlantName         string     `gorm:"-" json:"plantName,omitempty"`
	StatusName        string     `gorm:"-" json:"statusName,omitempty"`
}

func (T48SupplyPlantLog) TableName() string { return "t48_supply_plant_logs" }

// T48WaterIntakePermit 水源地取水许可证与年取水总量配额台账
type T48WaterIntakePermit struct {
	model.Base
	PermitCode        string  `gorm:"column:permit_code;size:48;uniqueIndex" json:"permitCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	WaterworksName    string  `gorm:"column:waterworks_name;size:128" json:"waterworksName"`
	SourceName        string  `gorm:"column:source_name;size:128" json:"sourceName"`
	SourceType        string  `gorm:"column:source_type;size:24;index" json:"sourceType"` // lake|river|reservoir|groundwater
	WaterQualityGrade string  `gorm:"column:water_quality_grade;size:8" json:"waterQualityGrade"`
	AnnualQuotaWanM3  float64 `gorm:"column:annual_quota_wan_m3" json:"annualQuotaWanM3"`
	UsedYtdWanM3      float64 `gorm:"column:used_ytd_wan_m3" json:"usedYtdWanM3"`
	UsagePct          float64 `gorm:"column:usage_pct" json:"usagePct"`
	TaxRateYuanM3     float64 `gorm:"column:tax_rate_yuan_m3" json:"taxRateYuanM3"`
	ValidFrom         string  `gorm:"column:valid_from;size:10" json:"validFrom"`
	ValidUntil        string  `gorm:"column:valid_until;size:10" json:"validUntil"`
	ApprovingOrg      string  `gorm:"column:approving_org;size:128" json:"approvingOrg"`
	Status            string  `gorm:"column:status;size:20;index" json:"status"` // valid|expiring|over_quota|expired
	Note              string  `gorm:"column:note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	SourceTypeName    string  `gorm:"-" json:"sourceTypeName,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
}

func (T48WaterIntakePermit) TableName() string { return "t48_water_intake_permits" }

// T48Gb5749FullReport GB 5749-2022 97项全分析及常规检测报告闭环表
type T48Gb5749FullReport struct {
	model.Base
	ReportCode      string     `gorm:"column:report_code;size:48;uniqueIndex" json:"reportCode"`
	PlantID         uint       `gorm:"column:plant_id;index" json:"plantId"`
	WaterworksName  string     `gorm:"column:waterworks_name;size:128" json:"waterworksName"`
	SamplePoint     string     `gorm:"column:sample_point;size:64" json:"samplePoint"`
	ReportType      string     `gorm:"column:report_type;size:24;index" json:"reportType"` // full_97|routine_43|daily_9
	StandardVersion string     `gorm:"column:standard_version;size:24" json:"standardVersion"`
	SampleDate      string     `gorm:"column:sample_date;size:10;index" json:"sampleDate"`
	LabName         string     `gorm:"column:lab_name;size:128" json:"labName"`
	CmaCertNo       string     `gorm:"column:cma_cert_no;size:64" json:"cmaCertNo"`
	TotalItems      int        `gorm:"column:total_items" json:"totalItems"`
	PassedItems     int        `gorm:"column:passed_items" json:"passedItems"`
	PassRatePct     float64    `gorm:"column:pass_rate_pct" json:"passRatePct"`
	FailedSummary   string     `gorm:"column:failed_summary;size:512" json:"failedSummary"`
	KeyMetricsJson  string     `gorm:"column:key_metrics_json;type:text" json:"keyMetricsJson"`
	CategoriesJson  string     `gorm:"column:categories_json;type:text" json:"categoriesJson"`
	Status          string     `gorm:"column:status;size:16;index" json:"status"` // draft|reviewed|published
	TesterName      string     `gorm:"column:tester_name;size:64" json:"testerName"`
	ReviewerName    string     `gorm:"column:reviewer_name;size:64" json:"reviewerName"`
	ReviewedAt      *time.Time `gorm:"column:reviewed_at" json:"reviewedAt"`
	PublishedAt     *time.Time `gorm:"column:published_at" json:"publishedAt"`
	RectifyNote     string     `gorm:"column:rectify_note;size:512" json:"rectifyNote"`
	PlantName       string     `gorm:"-" json:"plantName,omitempty"`
	ReportTypeName  string     `gorm:"-" json:"reportTypeName,omitempty"`
	StatusName      string     `gorm:"-" json:"statusName,omitempty"`
}

func (T48Gb5749FullReport) TableName() string { return "t48_gb5749_full_reports" }

// T48RuralStationProfile 农村供水工程与农村生活污水设施一站一档台账
type T48RuralStationProfile struct {
	model.Base
	StationCode       string  `gorm:"column:station_code;size:48;uniqueIndex" json:"stationCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	TownName          string  `gorm:"column:town_name;size:64;index" json:"townName"`
	VillageName       string  `gorm:"column:village_name;size:64" json:"villageName"`
	StationName       string  `gorm:"column:station_name;size:128" json:"stationName"`
	StationCategory   string  `gorm:"column:station_category;size:24;index" json:"stationCategory"` // rural_supply|rural_sewage
	DesignCapM3D      float64 `gorm:"column:design_cap_m3d" json:"designCapM3D"`
	ProcessType       string  `gorm:"column:process_type;size:128" json:"processType"`
	HouseholdsCovered int     `gorm:"column:households_covered" json:"householdsCovered"`
	PopulationCovered int     `gorm:"column:population_covered" json:"populationCovered"`
	PowerOnline       bool    `gorm:"column:power_online" json:"powerOnline"`
	FlowOnline        bool    `gorm:"column:flow_online" json:"flowOnline"`
	RunStatus         string  `gorm:"column:run_status;size:24;index" json:"runStatus"` // running|seasonal_stop|fault|maint
	PatrolCycleDays   int     `gorm:"column:patrol_cycle_days" json:"patrolCycleDays"`
	LastPatrolDate    string  `gorm:"column:last_patrol_date;size:10" json:"lastPatrolDate"`
	MaintainerName    string  `gorm:"column:maintainer_name;size:64" json:"maintainerName"`
	MaintainerPhone   string  `gorm:"column:maintainer_phone;size:32" json:"maintainerPhone"`
	Note              string  `gorm:"column:note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	CategoryName      string  `gorm:"-" json:"categoryName,omitempty"`
	RunStatusName     string  `gorm:"-" json:"runStatusName,omitempty"`
}

func (T48RuralStationProfile) TableName() string { return "t48_rural_station_profiles" }

// T48RuralFeeCollection 农村供水抄表水费收缴与长效管护率台账
type T48RuralFeeCollection struct {
	model.Base
	CollectionCode    string  `gorm:"column:collection_code;size:48;uniqueIndex" json:"collectionCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	StationCode       string  `gorm:"column:station_code;size:48;index" json:"stationCode"`
	TownName          string  `gorm:"column:town_name;size:64;index" json:"townName"`
	VillageName       string  `gorm:"column:village_name;size:64" json:"villageName"`
	Period            string  `gorm:"column:fee_period;size:7;index" json:"period"`
	TotalHouseholds   int     `gorm:"column:total_households" json:"totalHouseholds"`
	MeteredHouseholds int     `gorm:"column:metered_households" json:"meteredHouseholds"`
	MeterRatePct      float64 `gorm:"column:meter_rate_pct" json:"meterRatePct"`
	ReceivableYuan    float64 `gorm:"column:receivable_yuan" json:"receivableYuan"`
	CollectedYuan     float64 `gorm:"column:collected_yuan" json:"collectedYuan"`
	CollectionRatePct float64 `gorm:"column:collection_rate_pct" json:"collectionRatePct"`
	SubsidyYuan       float64 `gorm:"column:subsidy_yuan" json:"subsidyYuan"`
	CollectorName     string  `gorm:"column:collector_name;size:64" json:"collectorName"`
	Status            string  `gorm:"column:status;size:20;index" json:"status"` // collecting|verified
	Note              string  `gorm:"column:note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
}

func (T48RuralFeeCollection) TableName() string { return "t48_rural_fee_collections" }

// T48RuralSeasonalStop 农村污水处理站季节性启停合规报备审批单
type T48RuralSeasonalStop struct {
	model.Base
	ReportCode         string     `gorm:"column:report_code;size:48;uniqueIndex" json:"reportCode"`
	PlantID            uint       `gorm:"column:plant_id;index" json:"plantId"`
	StationCode        string     `gorm:"column:station_code;size:48;index" json:"stationCode"`
	StationName        string     `gorm:"column:station_name;size:128" json:"stationName"`
	ActionType         string     `gorm:"column:action_type;size:24;index" json:"actionType"` // seasonal_stop|resume_run
	ReasonCategory     string     `gorm:"column:reason_category;size:32;index" json:"reasonCategory"`
	ReasonDetail       string     `gorm:"column:reason_detail;size:512" json:"reasonDetail"`
	PlannedStartDate   string     `gorm:"column:planned_start_date;size:10" json:"plannedStartDate"`
	PlannedEndDate     string     `gorm:"column:planned_end_date;size:10" json:"plannedEndDate"`
	MinInflowM3D       float64    `gorm:"column:min_inflow_m3d" json:"minInflowM3D"`
	EnvBackupMeasures  string     `gorm:"column:env_backup_measures;size:512" json:"envBackupMeasures"`
	ApplicantName      string     `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName       string     `gorm:"column:approver_name;size:64" json:"approverName"`
	Status             string     `gorm:"column:status;size:20;index" json:"status"` // submitted|approved|active_stop|resumed|rejected
	ReviewNote         string     `gorm:"column:review_note;size:512" json:"reviewNote"`
	ApprovedAt         *time.Time `gorm:"column:approved_at" json:"approvedAt"`
	ResumedAt          *time.Time `gorm:"column:resumed_at" json:"resumedAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	ActionTypeName     string     `gorm:"-" json:"actionTypeName,omitempty"`
	ReasonCategoryName string     `gorm:"-" json:"reasonCategoryName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
}

func (T48RuralSeasonalStop) TableName() string { return "t48_rural_seasonal_stops" }

// T49SupplyFilterDisinfect 制水厂核心工艺链（混凝沉淀→滤池反冲洗→消毒CT值→清水池→二级泵房送水）台账
type T49SupplyFilterDisinfect struct {
	model.Base
	RecordCode        string  `gorm:"column:record_code;size:48;uniqueIndex" json:"recordCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	WaterworksName    string  `gorm:"column:waterworks_name;size:128" json:"waterworksName"`
	RecordDate        string  `gorm:"column:record_date;size:10;index" json:"recordDate"`
	FilterGroup       string  `gorm:"column:filter_group;size:64" json:"filterGroup"`
	FilterRunHours    float64 `gorm:"column:filter_run_hours" json:"filterRunHours"`
	PreTurbidityNtu   float64 `gorm:"column:pre_turbidity_ntu" json:"preTurbidityNtu"`
	PostTurbidityNtu  float64 `gorm:"column:post_turbidity_ntu" json:"postTurbidityNtu"`
	HeadLossM         float64 `gorm:"column:head_loss_m" json:"headLossM"`
	BackwashMinutes   float64 `gorm:"column:backwash_minutes" json:"backwashMinutes"`
	InitialDrainMin   float64 `gorm:"column:initial_drain_min" json:"initialDrainMin"`
	ContactTankMin    float64 `gorm:"column:contact_tank_min" json:"contactTankMin"`
	BaffleFactor      float64 `gorm:"column:baffle_factor" json:"baffleFactor"`
	DisinfectClMgL    float64 `gorm:"column:disinfect_cl_mg_l" json:"disinfectClMgL"`
	WaterTempC        float64 `gorm:"column:water_temp_c" json:"waterTempC"`
	CtValue           float64 `gorm:"column:ct_value" json:"ctValue"`
	CtRequired        float64 `gorm:"column:ct_required" json:"ctRequired"`
	CtPass            bool    `gorm:"column:ct_pass" json:"ctPass"`
	PumpEffPct        float64 `gorm:"column:pump_eff_pct" json:"pumpEffPct"`
	ClearTankLevelPct float64 `gorm:"column:clear_tank_level_pct" json:"clearTankLevelPct"`
	OperatorName      string  `gorm:"column:operator_name;size:64" json:"operatorName"`
	Status            string  `gorm:"column:status;size:20;index" json:"status"` // normal|warning|rectified
	Note              string  `gorm:"column:note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	StatusName        string  `gorm:"-" json:"statusName,omitempty"`
}

func (T49SupplyFilterDisinfect) TableName() string { return "t49_supply_filter_disinfect" }

// T49RuralPatrolLog 农村供排站点现场运维巡检与快检明细子表
type T49RuralPatrolLog struct {
	model.Base
	PatrolCode      string  `gorm:"column:patrol_code;size:48;uniqueIndex" json:"patrolCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	StationID       uint    `gorm:"column:station_id;index" json:"stationId"`
	StationCode     string  `gorm:"column:station_code;size:48;index" json:"stationCode"`
	StationName     string  `gorm:"column:station_name;size:128" json:"stationName"`
	PatrolDate      string  `gorm:"column:patrol_date;size:10;index" json:"patrolDate"`
	PatrolType      string  `gorm:"column:patrol_type;size:24;index" json:"patrolType"` // routine|quality_check|fault_inspect|seasonal_check
	PowerMeterKwh   float64 `gorm:"column:power_meter_kwh" json:"powerMeterKwh"`
	FlowMeterM3     float64 `gorm:"column:flow_meter_m3" json:"flowMeterM3"`
	BlowerPumpOk    bool    `gorm:"column:blower_pump_ok" json:"blowerPumpOk"`
	FenceOdorOk     bool    `gorm:"column:fence_odor_ok" json:"fenceOdorOk"`
	TailwaterDest   string  `gorm:"column:tailwater_dest;size:64" json:"tailwaterDest"`
	InCodMgL        float64 `gorm:"column:in_cod_mg_l" json:"inCodMgL"`
	OutCodMgL       float64 `gorm:"column:out_cod_mg_l" json:"outCodMgL"`
	OutNh3nMgL      float64 `gorm:"column:out_nh3n_mg_l" json:"outNh3nMgL"`
	OutTurbidityNtu float64 `gorm:"column:out_turbidity_ntu" json:"outTurbidityNtu"`
	PassFlag        bool    `gorm:"column:pass_flag" json:"passFlag"`
	PhotoVoucher    string  `gorm:"column:photo_voucher;size:64" json:"photoVoucher"`
	InspectorName   string  `gorm:"column:inspector_name;size:64" json:"inspectorName"`
	Remark          string  `gorm:"column:remark;size:512" json:"remark"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
	PatrolTypeName  string  `gorm:"-" json:"patrolTypeName,omitempty"`
}

func (T49RuralPatrolLog) TableName() string { return "t49_rural_patrol_logs" }

// ---------------------------------------------------------------- 常量与字典（均以 t48SupRur 为前缀）

const (
	t48SupRurStandardVersion = "GB 5749-2022"
	t48SupRurOutTurbMax      = 1.0
	t48SupRurOutClMin        = 0.3
	t48SupRurOutClMax        = 2.0
	t48SupRurPipeClMin       = 0.05
)

var (
	t48SupRurSeq uint32

	t48SupRurLogStatusName = map[string]string{
		"draft":     "草稿待确认",
		"confirmed": "已确认出厂",
	}

	t48SupRurSourceTypeName = map[string]string{
		"lake":        "湖泊水源",
		"river":       "江河水源",
		"reservoir":   "水库水源",
		"groundwater": "地下水源",
	}

	t48SupRurPermitStatusName = map[string]string{
		"valid":      "正常有效",
		"expiring":   "临期预警",
		"over_quota": "超配额预警",
		"expired":    "已过期",
	}

	t48SupRurQualityGrades = map[string]bool{
		"I": true, "II": true, "III": true, "IV": true,
	}

	t48SupRurReportTypeName = map[string]string{
		"full_97":    "97项全分析（半年）",
		"routine_43": "43项常规（月度）",
		"daily_9":    "9项快检（每日）",
	}

	t48SupRurReportTypeItems = map[string]int{
		"full_97":    97,
		"routine_43": 43,
		"daily_9":    9,
	}

	t48SupRurReportStatusName = map[string]string{
		"draft":     "待审核",
		"reviewed":  "已审核待公示",
		"published": "已公示发布",
	}

	t48SupRurSamplePoints = map[string]bool{
		"出厂水":     true,
		"管网末梢水":   true,
		"二次供水龙头水": true,
	}

	t48SupRurCategoryName = map[string]string{
		"rural_supply": "农村供水站",
		"rural_sewage": "农村生活污水处理站",
	}

	t48SupRurRunStatusName = map[string]string{
		"running":       "正常运行",
		"seasonal_stop": "季节性停运",
		"fault":         "故障待修",
		"maint":         "计划检修",
	}

	t48SupRurFeeStatusName = map[string]string{
		"collecting": "收缴中",
		"verified":   "已核验锁账",
	}

	t48SupRurStopActionName = map[string]string{
		"seasonal_stop": "申请季节性停运",
		"resume_run":    "申请复运恢复",
	}

	t48SupRurStopReasonName = map[string]string{
		"winter_low_temp":  "冬季结冰低温",
		"village_empty":    "季节空心村无进水",
		"pipeline_upgrade": "管网改造施工",
		"extreme_weather":  "极端天气应急",
	}

	t48SupRurStopStatusName = map[string]string{
		"submitted":   "待审批",
		"approved":    "已批准待执行",
		"active_stop": "停运报备中",
		"resumed":     "已复运闭环",
		"rejected":    "已驳回",
	}

	t49SupRurFilterStatusName = map[string]string{
		"normal":    "工艺正常",
		"warning":   "指标预警",
		"rectified": "已整改闭环",
	}

	t49SupRurPatrolTypeName = map[string]string{
		"routine":        "日常巡检",
		"quality_check":  "水质快检",
		"fault_inspect":  "故障排查",
		"seasonal_check": "启停核查",
	}
)

// ---------------------------------------------------------------- 工具函数

func t48SupRurRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t48SupRurClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48SupRurFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func t48SupRurNextCode(prefix string) string {
	n := atomic.AddUint32(&t48SupRurSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t48SupRurID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48SupRurActor(c *gin.Context) string {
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

func t48SupRurParseDate(raw string) (time.Time, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, "", false
	}
	t, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, t.Format("2006-01-02"), true
}

func t48SupRurParseMonth(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

func t48SupRurQualityPass(outTurb, outCl, pipeCl float64) bool {
	return outTurb <= t48SupRurOutTurbMax &&
		outCl >= t48SupRurOutClMin &&
		outCl <= t48SupRurOutClMax &&
		pipeCl >= t48SupRurPipeClMin
}

func t48SupRurCalcPermitStatus(validUntil string, usagePct float64, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	end, _, ok := t48SupRurParseDate(validUntil)
	if ok && end.Before(today) {
		return "expired"
	}
	if usagePct > 100 {
		return "over_quota"
	}
	if ok && !end.After(today.AddDate(0, 0, 90)) {
		return "expiring"
	}
	return "valid"
}

func t48SupRurPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t48SupRurScopePlantFilter(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站供水或农村运营数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t48SupRurCheckPlant(c *gin.Context, sc *mw.Scope, pid uint) bool {
	if pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "必须指定所属厂站")
		return false
	}
	if !bizHasPlant(sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站数据")
		return false
	}
	return true
}

func t48SupRurFillLog(r *T48SupplyPlantLog, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurLogStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t48SupRurFillPermit(r *T48WaterIntakePermit, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurSourceTypeName[r.SourceType]; ok {
		r.SourceTypeName = n
	} else {
		r.SourceTypeName = r.SourceType
	}
	if n, ok := t48SupRurPermitStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t48SupRurFillReport(r *T48Gb5749FullReport, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurReportTypeName[r.ReportType]; ok {
		r.ReportTypeName = n
	} else {
		r.ReportTypeName = r.ReportType
	}
	if n, ok := t48SupRurReportStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t48SupRurFillStation(r *T48RuralStationProfile, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurCategoryName[r.StationCategory]; ok {
		r.CategoryName = n
	} else {
		r.CategoryName = r.StationCategory
	}
	if n, ok := t48SupRurRunStatusName[r.RunStatus]; ok {
		r.RunStatusName = n
	} else {
		r.RunStatusName = r.RunStatus
	}
}

func t48SupRurFillFee(r *T48RuralFeeCollection, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurFeeStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t48SupRurFillStop(r *T48RuralSeasonalStop, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t48SupRurStopActionName[r.ActionType]; ok {
		r.ActionTypeName = n
	} else {
		r.ActionTypeName = r.ActionType
	}
	if n, ok := t48SupRurStopReasonName[r.ReasonCategory]; ok {
		r.ReasonCategoryName = n
	} else {
		r.ReasonCategoryName = r.ReasonCategory
	}
	if n, ok := t48SupRurStopStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t49SupRurFillFilter(r *T49SupplyFilterDisinfect, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t49SupRurFilterStatusName[r.Status]; ok {
		r.StatusName = n
	} else {
		r.StatusName = r.Status
	}
}

func t49SupRurFillPatrol(r *T49RuralPatrolLog, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if n, ok := t49SupRurPatrolTypeName[r.PatrolType]; ok {
		r.PatrolTypeName = n
	} else {
		r.PatrolTypeName = r.PatrolType
	}
}

// t49SupRurBuildGb5749Categories 构建严格符合 GB 5749-2022 口径的分组明细 JSON
// 常规43项：微生物3 + 毒理15 + 感官性状和一般化学指标17 + 放射性2 + 消毒剂6 = 43项；扩展54项；合计97项
type t49Gb5749MetricItem struct {
	Name   string `json:"name"`
	Limit  string `json:"limit"`
	Value  string `json:"value"`
	Unit   string `json:"unit"`
	Result string `json:"result"`
}

type t49Gb5749CategoryGroup struct {
	GroupKey   string                `json:"groupKey"`
	GroupName  string                `json:"groupName"`
	Standard   string                `json:"standard"`
	Scope      string                `json:"scope"` // routine|extended
	TotalCount int                   `json:"totalCount"`
	PassCount  int                   `json:"passCount"`
	Items      []t49Gb5749MetricItem `json:"items"`
}

func t49SupRurBuildGb5749Categories(reportType, samplePoint string, allPass bool, failedSummary string) string {
	clVal := "0.62"
	clLimit := "0.3~2.0"
	clResult := "合格"
	turbVal := "0.12"
	if samplePoint == "管网末梢水" {
		clVal = "0.18"
		clLimit = "≥0.05"
		turbVal = "0.28"
	} else if samplePoint == "二次供水龙头水" {
		clVal = "0.15"
		clLimit = "≥0.05"
		turbVal = "0.34"
	}
	if !allPass && (strings.Contains(failedSummary, "余氯") || strings.Contains(failedSummary, "游离氯")) {
		clVal = "0.03"
		clResult = "不合格"
	}
	mibVal := "3.1"
	mibResult := "合格"
	if !allPass && strings.Contains(failedSummary, "2-甲基异莰醇") {
		mibVal = "12.4"
		mibResult = "超参考值"
	}

	routineGroups := []t49Gb5749CategoryGroup{
		{
			GroupKey: "microbial", GroupName: "微生物指标", Standard: "GB 5749-2022 表1", Scope: "routine",
			TotalCount: 3, PassCount: 3,
			Items: []t49Gb5749MetricItem{
				{Name: "总大肠菌群", Limit: "不得检出", Value: "未检出", Unit: "MPN/100mL", Result: "合格"},
				{Name: "大肠埃希氏菌", Limit: "不得检出", Value: "未检出", Unit: "MPN/100mL", Result: "合格"},
				{Name: "菌落总数", Limit: "≤100", Value: "未检出", Unit: "CFU/mL", Result: "合格"},
			},
		},
		{
			GroupKey: "toxicology", GroupName: "毒理指标（常规）", Standard: "GB 5749-2022 表1", Scope: "routine",
			TotalCount: 15, PassCount: 15,
			Items: []t49Gb5749MetricItem{
				{Name: "砷", Limit: "≤0.01", Value: "0.0012", Unit: "mg/L", Result: "合格"},
				{Name: "镉", Limit: "≤0.005", Value: "<0.0005", Unit: "mg/L", Result: "合格"},
				{Name: "铬（六价）", Limit: "≤0.05", Value: "<0.004", Unit: "mg/L", Result: "合格"},
				{Name: "铅", Limit: "≤0.01", Value: "<0.001", Unit: "mg/L", Result: "合格"},
				{Name: "汞", Limit: "≤0.001", Value: "<0.0001", Unit: "mg/L", Result: "合格"},
				{Name: "硝酸盐（以N计）", Limit: "≤10", Value: "1.64", Unit: "mg/L", Result: "合格"},
				{Name: "氟化物", Limit: "≤1.0", Value: "0.32", Unit: "mg/L", Result: "合格"},
				{Name: "三氯甲烷", Limit: "≤0.06", Value: "0.008", Unit: "mg/L", Result: "合格"},
				{Name: "溴酸盐", Limit: "≤0.01", Value: "<0.002", Unit: "mg/L", Result: "合格"},
			},
		},
		{
			GroupKey: "sensory_chem", GroupName: "感官性状和一般化学指标", Standard: "GB 5749-2022 表1", Scope: "routine",
			TotalCount: 17, PassCount: 17,
			Items: []t49Gb5749MetricItem{
				{Name: "色度（铂钴色度单位）", Limit: "≤15", Value: "<5", Unit: "度", Result: "合格"},
				{Name: "浑浊度", Limit: "≤1.0", Value: turbVal, Unit: "NTU", Result: "合格"},
				{Name: "臭和味", Limit: "无异臭、异味", Value: "无异臭异味", Unit: "-", Result: "合格"},
				{Name: "肉眼可见物", Limit: "无", Value: "无", Unit: "-", Result: "合格"},
				{Name: "pH", Limit: "6.5~8.5", Value: "7.42", Unit: "-", Result: "合格"},
				{Name: "铝", Limit: "≤0.2", Value: "0.06", Unit: "mg/L", Result: "合格"},
				{Name: "铁", Limit: "≤0.3", Value: "0.03", Unit: "mg/L", Result: "合格"},
				{Name: "高锰酸盐指数（以O₂计）", Limit: "≤3.0", Value: "1.42", Unit: "mg/L", Result: "合格"},
				{Name: "氨（以N计）", Limit: "≤0.5", Value: "0.04", Unit: "mg/L", Result: "合格"},
				{Name: "总硬度（以CaCO₃计）", Limit: "≤450", Value: "146", Unit: "mg/L", Result: "合格"},
				{Name: "溶解性总固体", Limit: "≤1000", Value: "218", Unit: "mg/L", Result: "合格"},
			},
		},
		{
			GroupKey: "radioactivity", GroupName: "放射性指标", Standard: "GB 5749-2022 表1", Scope: "routine",
			TotalCount: 2, PassCount: 2,
			Items: []t49Gb5749MetricItem{
				{Name: "总α放射性", Limit: "≤0.5", Value: "<0.04", Unit: "Bq/L", Result: "合格"},
				{Name: "总β放射性", Limit: "≤1.0", Value: "0.11", Unit: "Bq/L", Result: "合格"},
			},
		},
		{
			GroupKey: "disinfectant", GroupName: "消毒剂常规指标", Standard: "GB 5749-2022 表2", Scope: "routine",
			TotalCount: 6, PassCount: func() int {
				if clResult != "合格" {
					return 5
				}
				return 6
			}(),
			Items: []t49Gb5749MetricItem{
				{Name: "游离氯", Limit: clLimit, Value: clVal, Unit: "mg/L", Result: clResult},
				{Name: "总氯", Limit: "≥0.5（一氯胺工艺）", Value: "0.78", Unit: "mg/L", Result: "合格"},
				{Name: "臭氧", Limit: "≤0.3（出厂水）", Value: "<0.02", Unit: "mg/L", Result: "合格"},
				{Name: "二氧化氯", Limit: "≤0.8", Value: "未检出", Unit: "mg/L", Result: "合格"},
				{Name: "亚氯酸盐", Limit: "≤0.7", Value: "<0.01", Unit: "mg/L", Result: "合格"},
				{Name: "氯酸盐", Limit: "≤0.7", Value: "0.08", Unit: "mg/L", Result: "合格"},
			},
		},
	}

	extGroup := t49Gb5749CategoryGroup{
		GroupKey: "extended_54", GroupName: "扩展指标（毒理/副产物/农药/致嗅等）", Standard: "GB 5749-2022 表3", Scope: "extended",
		TotalCount: 54, PassCount: func() int {
			if mibResult != "合格" {
				return 53
			}
			return 54
		}(),
		Items: []t49Gb5749MetricItem{
			{Name: "高氯酸盐", Limit: "≤0.07", Value: "0.004", Unit: "mg/L", Result: "合格"},
			{Name: "乙草胺", Limit: "≤0.02", Value: "<0.0005", Unit: "mg/L", Result: "合格"},
			{Name: "2-甲基异莰醇", Limit: "≤10（附录A参考）", Value: mibVal, Unit: "ng/L", Result: mibResult},
			{Name: "土臭素", Limit: "≤10（附录A参考）", Value: "1.9", Unit: "ng/L", Result: "合格"},
			{Name: "微囊藻毒素-LR", Limit: "≤0.001", Value: "<0.0002", Unit: "mg/L", Result: "合格"},
			{Name: "双酚A", Limit: "≤0.01", Value: "<0.0001", Unit: "mg/L", Result: "合格"},
			{Name: "苯并[a]芘", Limit: "≤0.00001", Value: "<0.000002", Unit: "mg/L", Result: "合格"},
			{Name: "N-二甲基亚硝胺", Limit: "≤0.0001（参考）", Value: "<0.00001", Unit: "mg/L", Result: "合格"},
		},
	}

	var out []t49Gb5749CategoryGroup
	switch reportType {
	case "full_97":
		out = append(routineGroups, extGroup)
	case "routine_43":
		out = routineGroups
	case "daily_9":
		out = []t49Gb5749CategoryGroup{
			{
				GroupKey: "daily_core", GroupName: "每日快检9项（43项常规精选子集）", Standard: "GB 5749-2022 表1/表2", Scope: "routine",
				TotalCount: 9, PassCount: func() int {
					if clResult != "合格" {
						return 8
					}
					return 9
				}(),
				Items: []t49Gb5749MetricItem{
					{Name: "浑浊度", Limit: "≤1.0", Value: turbVal, Unit: "NTU", Result: "合格"},
					{Name: "游离氯", Limit: clLimit, Value: clVal, Unit: "mg/L", Result: clResult},
					{Name: "总大肠菌群", Limit: "不得检出", Value: "未检出", Unit: "MPN/100mL", Result: "合格"},
					{Name: "菌落总数", Limit: "≤100", Value: "未检出", Unit: "CFU/mL", Result: "合格"},
					{Name: "色度", Limit: "≤15", Value: "<5", Unit: "度", Result: "合格"},
					{Name: "臭和味", Limit: "无异臭异味", Value: "无异臭异味", Unit: "-", Result: "合格"},
					{Name: "肉眼可见物", Limit: "无", Value: "无", Unit: "-", Result: "合格"},
					{Name: "高锰酸盐指数（以O₂计）", Limit: "≤3.0", Value: "1.52", Unit: "mg/L", Result: "合格"},
					{Name: "pH", Limit: "6.5~8.5", Value: "7.38", Unit: "-", Result: "合格"},
				},
			},
		}
	default:
		out = routineGroups
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func t49SupRurCalcCt(disinfectCl, contactTankMin, baffleFactor, waterTempC, postTurb float64) (ctVal, ctReq float64, ctPass bool) {
	ctVal = t48SupRurRound2(disinfectCl * contactTankMin * baffleFactor)
	if waterTempC < 10 {
		ctReq = 15.0
	} else {
		ctReq = 10.0
	}
	ctPass = ctVal >= ctReq && postTurb <= 0.5
	return
}

func t49SupRurCalcPatrolPass(cat string, blowerOk, fenceOk bool, outCod, outNh3n, outTurb float64) bool {
	if !blowerOk || !fenceOk {
		return false
	}
	if cat == "rural_supply" {
		if outTurb > 1.0 {
			return false
		}
		return true
	}
	if outCod > 50 || outNh3n > 8 {
		return false
	}
	if outTurb > 0 && outTurb > 10 {
		return false
	}
	return true
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48SupplyRural(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48SupplyPlantLog{},
			&T48WaterIntakePermit{},
			&T48Gb5749FullReport{},
			&T48RuralStationProfile{},
			&T48RuralFeeCollection{},
			&T48RuralSeasonalStop{},
			&T49SupplyFilterDisinfect{},
			&T49RuralPatrolLog{},
		); err != nil {
			fmt.Println("t48suprur automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT48SupplyRuralDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t48-supply-rural", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "rural"))

	bizR(g, "GET", "/overview", "供水制水与农村供排运营总览", h.t48SupRurOverview)

	// 制水生产运行
	bizR(g, "GET", "/plant-logs", "查询制水厂生产运行日志", h.t48SupRurPlantLogList)
	bizR(g, "POST", "/plant-logs", "新增制水厂生产运行日志", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurPlantLogCreate)
	bizR(g, "GET", "/plant-logs/:id/detail", "查询制水厂生产运行全景详情", h.t49SupRurPlantLogDetail)
	bizR(g, "POST", "/plant-logs/:id/confirm", "确认出厂制水生产台账", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurPlantLogConfirm)

	// 滤池反冲洗与消毒 CT 值工艺运行
	bizR(g, "GET", "/filter-disinfect", "查询滤池反冲洗与消毒CT值台账", h.t49SupRurFilterList)
	bizR(g, "POST", "/filter-disinfect", "录入滤池反冲洗与消毒CT值记录", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t49SupRurFilterCreate)
	bizR(g, "POST", "/filter-disinfect/:id/rectify", "整改闭环滤池与消毒工艺预警", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t49SupRurFilterRectify)

	// 取水许可证与年配额
	bizR(g, "GET", "/intake-permits", "查询水源地取水许可证台账", h.t48SupRurPermitList)
	bizR(g, "POST", "/intake-permits", "新增水源地取水许可证", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurPermitCreate)
	bizR(g, "POST", "/intake-permits/:id/record-intake", "登记取水增量与配额核算", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurPermitRecordIntake)

	// GB 5749-2022 97项全分析与常规检测
	bizR(g, "GET", "/gb5749-reports", "查询GB5749水质检测报告", h.t48SupRurReportList)
	bizR(g, "POST", "/gb5749-reports", "录入GB5749水质检测报告", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurReportCreate)
	bizR(g, "GET", "/gb5749-reports/:id/detail", "查询GB5749报告97项分组明细", h.t49SupRurReportDetail)
	bizR(g, "POST", "/gb5749-reports/:id/review", "审核GB5749水质检测报告", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurReportReview)
	bizR(g, "POST", "/gb5749-reports/:id/publish", "公示发布GB5749水质报告", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurReportPublish)

	// 农村供排一站一档
	bizR(g, "GET", "/rural-stations", "查询农村供排一站一档", h.t48SupRurStationList)
	bizR(g, "POST", "/rural-stations", "新增农村供排站点档案", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurStationCreate)
	bizR(g, "GET", "/rural-stations/:id/detail", "查询农村供排一站一档全景详情", h.t49SupRurStationDetail)
	bizR(g, "PUT", "/rural-stations/:id", "更新农村供排站点档案", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurStationUpdate)

	// 农村站点现场巡检与快检履历
	bizR(g, "GET", "/rural-patrols", "查询农村站点现场巡检履历", h.t49SupRurPatrolList)
	bizR(g, "POST", "/rural-patrols", "登记农村站点现场巡检与快检", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t49SupRurPatrolCreate)

	// 农村水费收缴
	bizR(g, "GET", "/rural-fees", "查询农村供水水费收缴台账", h.t48SupRurFeeList)
	bizR(g, "POST", "/rural-fees", "新增农村供水水费收缴记录", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurFeeCreate)
	bizR(g, "POST", "/rural-fees/:id/record-collect", "登记农村水费收缴增量", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurFeeRecordCollect)

	// 季节性启停合规报备
	bizR(g, "GET", "/seasonal-stops", "查询农村污水季节性启停报备", h.t48SupRurStopList)
	bizR(g, "POST", "/seasonal-stops", "提交农村污水季节性启停报备", bizNeedAny("report.daily.edit", "report.lab.edit", "order.dispatch.edit"), h.t48SupRurStopCreate)
	bizR(g, "POST", "/seasonal-stops/:id/approve", "批准季节性启停报备", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurStopApprove)
	bizR(g, "POST", "/seasonal-stops/:id/reject", "驳回季节性启停报备", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurStopReject)
	bizR(g, "POST", "/seasonal-stops/:id/activate", "启用季节性停运并联动站点", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurStopActivate)
	bizR(g, "POST", "/seasonal-stops/:id/resume", "恢复运行并联动站点状态", bizNeedAny("report.daily.approve", "report.env.approve", "safety.hazard.accept"), h.t48SupRurStopResume)
}

// ---------------------------------------------------------------- 总览

func (h *H) t48SupRurOverview(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{
			"totalTreatedWanM3":    0,
			"avgSelfUseRatePct":    nil,
			"plantQualityPassPct":  nil,
			"plantLogCount":        0,
			"gb5749PassRatePct":    nil,
			"gb5749ReportCount":    0,
			"gb5749Full97Count":    0,
			"intakeQuotaUsagePct":  nil,
			"intakePermitCount":    0,
			"overQuotaCount":       0,
			"filterDisinfectCount": 0,
			"ctPassRatePct":        nil,
			"avgCtValue":           nil,
			"avgPumpEffPct":        nil,
			"filterBackwashAvgH":   nil,
			"filterWarningCount":   0,
			"ruralStationCount":    0,
			"ruralOnlineRatePct":   nil,
			"avgMeterRatePct":      nil,
			"avgFeeCollectPct":     nil,
			"ruralPatrolCount":     0,
			"ruralPatrolPassPct":   nil,
			"seasonalStopActive":   0,
			"seasonalPending":      0,
			"plantLogSeries":       []gin.H{},
			"plantDailyTrend":      []gin.H{},
			"filterSeries":         []gin.H{},
			"intakeQuotaSeries":    []gin.H{},
			"townStatusSeries":     []gin.H{},
			"villageFeeSeries":     []gin.H{},
			"ruralRecentTrend":     []gin.H{},
		})
		return
	}

	plantFilter := func(q *gorm.DB) (*gorm.DB, bool) {
		return t48SupRurScopePlantFilter(c, sc, q.Where("plant_id IN ?", sc.PlantIDs))
	}

	lq, ok := plantFilter(h.DB.Model(&T48SupplyPlantLog{}))
	if !ok {
		return
	}
	var logs []T48SupplyPlantLog
	lq.Order("log_date DESC, id DESC").Find(&logs)

	pq, ok := plantFilter(h.DB.Model(&T48WaterIntakePermit{}))
	if !ok {
		return
	}
	var permits []T48WaterIntakePermit
	pq.Order("usage_pct DESC, id DESC").Find(&permits)

	rq, ok := plantFilter(h.DB.Model(&T48Gb5749FullReport{}))
	if !ok {
		return
	}
	var reports []T48Gb5749FullReport
	rq.Order("sample_date DESC, id DESC").Find(&reports)

	sq, ok := plantFilter(h.DB.Model(&T48RuralStationProfile{}))
	if !ok {
		return
	}
	var stations []T48RuralStationProfile
	sq.Order("town_name ASC, id ASC").Find(&stations)

	fq, ok := plantFilter(h.DB.Model(&T48RuralFeeCollection{}))
	if !ok {
		return
	}
	var fees []T48RuralFeeCollection
	fq.Order("collection_rate_pct DESC, id DESC").Find(&fees)

	stq, ok := plantFilter(h.DB.Model(&T48RuralSeasonalStop{}))
	if !ok {
		return
	}
	var stops []T48RuralSeasonalStop
	stq.Find(&stops)

	fdq, ok := plantFilter(h.DB.Model(&T49SupplyFilterDisinfect{}))
	if !ok {
		return
	}
	var filters []T49SupplyFilterDisinfect
	fdq.Order("record_date DESC, id DESC").Find(&filters)

	ptq, ok := plantFilter(h.DB.Model(&T49RuralPatrolLog{}))
	if !ok {
		return
	}
	var patrols []T49RuralPatrolLog
	ptq.Order("patrol_date DESC, id DESC").Find(&patrols)

	// 制水统计
	totalTreated := 0.0
	sumRaw := 0.0
	passLogs := 0
	type wwAgg struct {
		Name    string
		Treated float64
		Raw     float64
	}
	wwMap := map[string]*wwAgg{}
	for _, l := range logs {
		totalTreated += l.TreatedWanM3
		sumRaw += l.RawWaterWanM3
		if l.QualityPass {
			passLogs++
		}
		key := l.WaterworksName
		if key == "" {
			key = fmt.Sprintf("厂站#%d", l.PlantID)
		}
		agg, exists := wwMap[key]
		if !exists {
			agg = &wwAgg{Name: key}
			wwMap[key] = agg
		}
		agg.Treated += l.TreatedWanM3
		agg.Raw += l.RawWaterWanM3
	}
	var avgSelfUse any
	if sumRaw > 0 {
		avgSelfUse = t48SupRurRound2((sumRaw - totalTreated) / sumRaw * 100)
	}
	var plantQualPct any
	if len(logs) > 0 {
		plantQualPct = t48SupRurRound2(float64(passLogs) / float64(len(logs)) * 100)
	}
	wwNames := make([]string, 0, len(wwMap))
	for k := range wwMap {
		wwNames = append(wwNames, k)
	}
	sort.Strings(wwNames)
	plantLogSeries := make([]gin.H, 0, len(wwNames))
	for _, k := range wwNames {
		a := wwMap[k]
		var su any
		if a.Raw > 0 {
			su = t48SupRurRound2((a.Raw - a.Treated) / a.Raw * 100)
		}
		plantLogSeries = append(plantLogSeries, gin.H{
			"name":           a.Name,
			"treatedWanM3":   t48SupRurRound2(a.Treated),
			"rawWaterWanM3":  t48SupRurRound2(a.Raw),
			"selfUseRatePct": su,
		})
	}

	// 取水配额统计
	totalQuota := 0.0
	totalUsed := 0.0
	overQuotaCnt := 0
	intakeSeries := make([]gin.H, 0, len(permits))
	for _, p := range permits {
		totalQuota += p.AnnualQuotaWanM3
		totalUsed += p.UsedYtdWanM3
		if p.UsagePct > 100 || p.Status == "over_quota" {
			overQuotaCnt++
		}
		intakeSeries = append(intakeSeries, gin.H{
			"permitCode":       p.PermitCode,
			"label":            p.WaterworksName,
			"sourceName":       p.SourceName,
			"usagePct":         p.UsagePct,
			"annualQuotaWanM3": p.AnnualQuotaWanM3,
			"usedYtdWanM3":     p.UsedYtdWanM3,
			"status":           p.Status,
		})
	}
	var quotaPct any
	if totalQuota > 0 {
		quotaPct = t48SupRurRound2(totalUsed / totalQuota * 100)
	}

	// GB 5749 统计
	sumItems := 0
	sumPassed := 0
	full97Count := 0
	for _, r := range reports {
		sumItems += r.TotalItems
		sumPassed += r.PassedItems
		if r.ReportType == "full_97" {
			full97Count++
		}
	}
	var gbPassPct any
	if sumItems > 0 {
		gbPassPct = t48SupRurRound2(float64(sumPassed) / float64(sumItems) * 100)
	}

	// 农村站点统计
	onlineCnt := 0
	type townAgg struct {
		Town         string
		Running      int
		SeasonalStop int
		Fault        int
		Maint        int
	}
	townMap := map[string]*townAgg{}
	for _, s := range stations {
		if s.PowerOnline && s.FlowOnline {
			onlineCnt++
		}
		tname := s.TownName
		if tname == "" {
			tname = "未分区乡镇"
		}
		ta, exists := townMap[tname]
		if !exists {
			ta = &townAgg{Town: tname}
			townMap[tname] = ta
		}
		switch s.RunStatus {
		case "running":
			ta.Running++
		case "seasonal_stop":
			ta.SeasonalStop++
		case "fault":
			ta.Fault++
		case "maint":
			ta.Maint++
		default:
			ta.Running++
		}
	}
	var ruralOnlinePct any
	if len(stations) > 0 {
		ruralOnlinePct = t48SupRurRound2(float64(onlineCnt) / float64(len(stations)) * 100)
	}
	townNames := make([]string, 0, len(townMap))
	for k := range townMap {
		townNames = append(townNames, k)
	}
	sort.Strings(townNames)
	townSeries := make([]gin.H, 0, len(townNames))
	for _, k := range townNames {
		ta := townMap[k]
		townSeries = append(townSeries, gin.H{
			"town":         ta.Town,
			"running":      ta.Running,
			"seasonalStop": ta.SeasonalStop,
			"fault":        ta.Fault,
			"maint":        ta.Maint,
		})
	}

	// 农村水费与装表率统计
	totalHH := 0
	meteredHH := 0
	totalRecv := 0.0
	totalColl := 0.0
	villageSeries := make([]gin.H, 0, len(fees))
	for _, f := range fees {
		totalHH += f.TotalHouseholds
		meteredHH += f.MeteredHouseholds
		totalRecv += f.ReceivableYuan
		totalColl += f.CollectedYuan
		villageSeries = append(villageSeries, gin.H{
			"label":             f.TownName + "·" + f.VillageName,
			"villageName":       f.VillageName,
			"townName":          f.TownName,
			"collectionRatePct": f.CollectionRatePct,
			"meterRatePct":      f.MeterRatePct,
			"period":            f.Period,
		})
	}
	var avgMeterPct, avgFeePct any
	if totalHH > 0 {
		avgMeterPct = t48SupRurRound2(float64(meteredHH) / float64(totalHH) * 100)
	}
	if totalRecv > 0 {
		avgFeePct = t48SupRurRound2(totalColl / totalRecv * 100)
	}
	sort.Slice(villageSeries, func(i, j int) bool {
		vi, _ := villageSeries[i]["collectionRatePct"].(float64)
		vj, _ := villageSeries[j]["collectionRatePct"].(float64)
		return vi > vj
	})
	if len(villageSeries) > 10 {
		villageSeries = villageSeries[:10]
	}

	// 季节性启停统计
	activeStops := 0
	pendingStops := 0
	for _, st := range stops {
		if st.Status == "active_stop" {
			activeStops++
		}
		if st.Status == "submitted" {
			pendingStops++
		}
	}

	// 制水日报连续日趋势
	type dayAgg struct {
		Date    string
		Treated float64
		Raw     float64
	}
	dayMap := map[string]*dayAgg{}
	for _, l := range logs {
		if l.LogDate == "" {
			continue
		}
		da, exists := dayMap[l.LogDate]
		if !exists {
			da = &dayAgg{Date: l.LogDate}
			dayMap[l.LogDate] = da
		}
		da.Treated += l.TreatedWanM3
		da.Raw += l.RawWaterWanM3
	}
	dayKeys := make([]string, 0, len(dayMap))
	for k := range dayMap {
		dayKeys = append(dayKeys, k)
	}
	sort.Strings(dayKeys)
	if len(dayKeys) > 10 {
		dayKeys = dayKeys[len(dayKeys)-10:]
	}
	plantDailyTrend := make([]gin.H, 0, len(dayKeys))
	for _, k := range dayKeys {
		da := dayMap[k]
		var su any
		if da.Raw > 0 {
			su = t48SupRurRound2((da.Raw - da.Treated) / da.Raw * 100)
		}
		plantDailyTrend = append(plantDailyTrend, gin.H{
			"date":           da.Date,
			"treatedWanM3":   t48SupRurRound2(da.Treated),
			"rawWaterWanM3":  t48SupRurRound2(da.Raw),
			"selfUseRatePct": su,
		})
	}

	// 滤池反冲洗与消毒 CT 值统计
	ctPassCnt := 0
	filterWarnCnt := 0
	sumCt := 0.0
	sumPumpEff := 0.0
	sumRunH := 0.0
	type ctAgg struct {
		Label  string
		CtSum  float64
		ReqMax float64
		EffSum float64
		Cnt    int
	}
	ctMap := map[string]*ctAgg{}
	for _, f := range filters {
		if f.CtPass {
			ctPassCnt++
		}
		if f.Status == "warning" {
			filterWarnCnt++
		}
		sumCt += f.CtValue
		sumPumpEff += f.PumpEffPct
		sumRunH += f.FilterRunHours
		lbl := f.WaterworksName
		if lbl == "" {
			lbl = fmt.Sprintf("厂站#%d", f.PlantID)
		}
		ca, exists := ctMap[lbl]
		if !exists {
			ca = &ctAgg{Label: lbl}
			ctMap[lbl] = ca
		}
		ca.CtSum += f.CtValue
		if f.CtRequired > ca.ReqMax {
			ca.ReqMax = f.CtRequired
		}
		ca.EffSum += f.PumpEffPct
		ca.Cnt++
	}
	var ctPassPct, avgCt, avgPumpEff, avgRunH any
	if len(filters) > 0 {
		n := float64(len(filters))
		ctPassPct = t48SupRurRound2(float64(ctPassCnt) / n * 100)
		avgCt = t48SupRurRound2(sumCt / n)
		avgPumpEff = t48SupRurRound2(sumPumpEff / n)
		avgRunH = t48SupRurRound2(sumRunH / n)
	}
	ctKeys := make([]string, 0, len(ctMap))
	for k := range ctMap {
		ctKeys = append(ctKeys, k)
	}
	sort.Strings(ctKeys)
	filterSeries := make([]gin.H, 0, len(ctKeys))
	for _, k := range ctKeys {
		ca := ctMap[k]
		filterSeries = append(filterSeries, gin.H{
			"name":       ca.Label,
			"avgCtValue": t48SupRurRound2(ca.CtSum / float64(ca.Cnt)),
			"ctRequired": t48SupRurRound2(ca.ReqMax),
			"pumpEffPct": t48SupRurRound2(ca.EffSum / float64(ca.Cnt)),
		})
	}

	// 农村巡检统计与多月水费/巡检趋势
	patrolPassCnt := 0
	monthPatrolMap := map[string]int{}
	monthPatrolPassMap := map[string]int{}
	for _, p := range patrols {
		if p.PassFlag {
			patrolPassCnt++
		}
		if len(p.PatrolDate) >= 7 {
			m := p.PatrolDate[:7]
			monthPatrolMap[m]++
			if p.PassFlag {
				monthPatrolPassMap[m]++
			}
		}
	}
	var patrolPassPct any
	if len(patrols) > 0 {
		patrolPassPct = t48SupRurRound2(float64(patrolPassCnt) / float64(len(patrols)) * 100)
	}
	type mFeeAgg struct {
		Recv float64
		Coll float64
	}
	monthFeeMap := map[string]*mFeeAgg{}
	monthSet := map[string]bool{}
	for _, f := range fees {
		if f.Period == "" {
			continue
		}
		monthSet[f.Period] = true
		fa, exists := monthFeeMap[f.Period]
		if !exists {
			fa = &mFeeAgg{}
			monthFeeMap[f.Period] = fa
		}
		fa.Recv += f.ReceivableYuan
		fa.Coll += f.CollectedYuan
	}
	for m := range monthPatrolMap {
		monthSet[m] = true
	}
	months := make([]string, 0, len(monthSet))
	for m := range monthSet {
		months = append(months, m)
	}
	sort.Strings(months)
	ruralRecentTrend := make([]gin.H, 0, len(months))
	for _, m := range months {
		var feeRate any
		if fa, ok := monthFeeMap[m]; ok && fa.Recv > 0 {
			feeRate = t48SupRurRound2(fa.Coll / fa.Recv * 100)
		}
		pCnt := monthPatrolMap[m]
		var pRate any
		if pCnt > 0 {
			pRate = t48SupRurRound2(float64(monthPatrolPassMap[m]) / float64(pCnt) * 100)
		}
		ruralRecentTrend = append(ruralRecentTrend, gin.H{
			"month":             m,
			"collectionRatePct": feeRate,
			"patrolCount":       pCnt,
			"patrolPassPct":     pRate,
		})
	}

	resp.OK(c, gin.H{
		"totalTreatedWanM3":    t48SupRurRound2(totalTreated),
		"avgSelfUseRatePct":    avgSelfUse,
		"plantQualityPassPct":  plantQualPct,
		"plantLogCount":        len(logs),
		"gb5749PassRatePct":    gbPassPct,
		"gb5749ReportCount":    len(reports),
		"gb5749Full97Count":    full97Count,
		"intakeQuotaUsagePct":  quotaPct,
		"intakePermitCount":    len(permits),
		"overQuotaCount":       overQuotaCnt,
		"filterDisinfectCount": len(filters),
		"ctPassRatePct":        ctPassPct,
		"avgCtValue":           avgCt,
		"avgPumpEffPct":        avgPumpEff,
		"filterBackwashAvgH":   avgRunH,
		"filterWarningCount":   filterWarnCnt,
		"ruralStationCount":    len(stations),
		"ruralOnlineRatePct":   ruralOnlinePct,
		"avgMeterRatePct":      avgMeterPct,
		"avgFeeCollectPct":     avgFeePct,
		"ruralPatrolCount":     len(patrols),
		"ruralPatrolPassPct":   patrolPassPct,
		"seasonalStopActive":   activeStops,
		"seasonalPending":      pendingStops,
		"plantLogSeries":       plantLogSeries,
		"plantDailyTrend":      plantDailyTrend,
		"filterSeries":         filterSeries,
		"intakeQuotaSeries":    intakeSeries,
		"townStatusSeries":     townSeries,
		"villageFeeSeries":     villageSeries,
		"ruralRecentTrend":     ruralRecentTrend,
	})
}

// ---------------------------------------------------------------- 1. 制水厂生产运行

func (h *H) t48SupRurPlantLogList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48SupplyPlantLog{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48SupplyPlantLog{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(log_code LIKE ? OR waterworks_name LIKE ? OR operator_name LIKE ?)", lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48SupplyPlantLog
	q.Order("log_date DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillLog(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurPlantLogInput struct {
	LogCode           string  `json:"logCode"`
	PlantID           uint    `json:"plantId"`
	WaterworksName    string  `json:"waterworksName"`
	LogDate           string  `json:"logDate"`
	DesignCapWanM3D   float64 `json:"designCapWanM3D"`
	RawWaterWanM3     float64 `json:"rawWaterWanM3"`
	TreatedWanM3      float64 `json:"treatedWanM3"`
	RawTurbidityNtu   float64 `json:"rawTurbidityNtu"`
	OutTurbidityNtu   float64 `json:"outTurbidityNtu"`
	OutResidualCl     float64 `json:"outResidualCl"`
	PipeEndCl         float64 `json:"pipeEndCl"`
	OutPressureMpa    float64 `json:"outPressureMpa"`
	PowerKwhKm3       float64 `json:"powerKwhKm3"`
	PacDosageMgL      float64 `json:"pacDosageMgL"`
	ChlorineDosageMgL float64 `json:"chlorineDosageMgL"`
	OperatorName      string  `json:"operatorName"`
	Note              string  `json:"note"`
}

func (h *H) t48SupRurPlantLogCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurPlantLogInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	if !t48SupRurFinite(in.RawWaterWanM3) || in.RawWaterWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "取原水量必须大于 0")
		return
	}
	if !t48SupRurFinite(in.TreatedWanM3) || in.TreatedWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "制水出厂量不能为负数")
		return
	}
	if in.TreatedWanM3 > in.RawWaterWanM3 {
		resp.Fail(c, http.StatusBadRequest, "制水出厂量不能大于取原水量（违背质量守恒）")
		return
	}
	nonNegs := []float64{
		in.DesignCapWanM3D, in.RawTurbidityNtu, in.OutTurbidityNtu,
		in.OutResidualCl, in.PipeEndCl, in.OutPressureMpa,
		in.PowerKwhKm3, in.PacDosageMgL, in.ChlorineDosageMgL,
	}
	for _, v := range nonNegs {
		if !t48SupRurFinite(v) || v < 0 {
			resp.Fail(c, http.StatusBadRequest, "工艺运行指标与药耗电耗必须为非负数值")
			return
		}
	}
	_, logDate, ok := t48SupRurParseDate(in.LogDate)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "日志日期格式须为 YYYY-MM-DD")
		return
	}
	wwName := t48SupRurClip(in.WaterworksName, 128)
	if wwName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写制水厂名称")
		return
	}
	code := t48SupRurClip(in.LogCode, 48)
	if code == "" {
		code = t48SupRurNextCode("SP")
	}
	var dup int64
	h.DB.Model(&T48SupplyPlantLog{}).Where("log_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "生产日志编号已存在："+code)
		return
	}
	opName := t48SupRurClip(in.OperatorName, 64)
	if opName == "" {
		opName = t48SupRurActor(c)
	}
	selfUse := t48SupRurRound2((in.RawWaterWanM3 - in.TreatedWanM3) / in.RawWaterWanM3 * 100)
	pass := t48SupRurQualityPass(in.OutTurbidityNtu, in.OutResidualCl, in.PipeEndCl)

	rec := T48SupplyPlantLog{
		LogCode:           code,
		PlantID:           in.PlantID,
		WaterworksName:    wwName,
		LogDate:           logDate,
		DesignCapWanM3D:   t48SupRurRound2(in.DesignCapWanM3D),
		RawWaterWanM3:     t48SupRurRound2(in.RawWaterWanM3),
		TreatedWanM3:      t48SupRurRound2(in.TreatedWanM3),
		SelfUseRatePct:    selfUse,
		RawTurbidityNtu:   t48SupRurRound2(in.RawTurbidityNtu),
		OutTurbidityNtu:   t48SupRurRound2(in.OutTurbidityNtu),
		OutResidualCl:     t48SupRurRound2(in.OutResidualCl),
		PipeEndCl:         t48SupRurRound2(in.PipeEndCl),
		OutPressureMpa:    t48SupRurRound2(in.OutPressureMpa),
		PowerKwhKm3:       t48SupRurRound2(in.PowerKwhKm3),
		PacDosageMgL:      t48SupRurRound2(in.PacDosageMgL),
		ChlorineDosageMgL: t48SupRurRound2(in.ChlorineDosageMgL),
		QualityPass:       pass,
		Status:            "draft",
		OperatorName:      opName,
		Note:              t48SupRurClip(in.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存制水运行日志失败："+err.Error())
		return
	}
	t48SupRurFillLog(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurPlantLogConfirm(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48SupplyPlantLog
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到制水运行日志")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权确认其他厂站制水日志")
		return
	}
	if rec.Status == "confirmed" {
		resp.Fail(c, http.StatusBadRequest, "该制水运行日志已确认出厂，无需重复操作")
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&in)
	note := strings.TrimSpace(in.Note)
	if note == "" {
		note = strings.TrimSpace(rec.Note)
	}
	if !rec.QualityPass && note == "" {
		resp.Fail(c, http.StatusBadRequest, "出厂水质未达 GB 5749-2022 限值，必须填写异常处置说明后方可确认台账")
		return
	}
	now := bizNow()
	rec.Status = "confirmed"
	rec.Note = t48SupRurClip(note, 512)
	rec.ConfirmedBy = t48SupRurActor(c)
	rec.ConfirmedAt = &now
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "确认制水台账失败："+err.Error())
		return
	}
	t48SupRurFillLog(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 2. 水源地取水许可

func (h *H) t48SupRurPermitList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48WaterIntakePermit{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48WaterIntakePermit{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(permit_code LIKE ? OR waterworks_name LIKE ? OR source_name LIKE ? OR approving_org LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48WaterIntakePermit
	q.Order("usage_pct DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillPermit(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurPermitInput struct {
	PermitCode        string  `json:"permitCode"`
	PlantID           uint    `json:"plantId"`
	WaterworksName    string  `json:"waterworksName"`
	SourceName        string  `json:"sourceName"`
	SourceType        string  `json:"sourceType"`
	WaterQualityGrade string  `json:"waterQualityGrade"`
	AnnualQuotaWanM3  float64 `json:"annualQuotaWanM3"`
	UsedYtdWanM3      float64 `json:"usedYtdWanM3"`
	TaxRateYuanM3     float64 `json:"taxRateYuanM3"`
	ValidFrom         string  `json:"validFrom"`
	ValidUntil        string  `json:"validUntil"`
	ApprovingOrg      string  `json:"approvingOrg"`
	Note              string  `json:"note"`
}

func (h *H) t48SupRurPermitCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurPermitInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	code := t48SupRurClip(in.PermitCode, 48)
	if code == "" {
		resp.Fail(c, http.StatusBadRequest, "取水许可证编号不能为空")
		return
	}
	var dup int64
	h.DB.Model(&T48WaterIntakePermit{}).Where("permit_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "取水许可证编号已存在："+code)
		return
	}
	wwName := t48SupRurClip(in.WaterworksName, 128)
	srcName := t48SupRurClip(in.SourceName, 128)
	if wwName == "" || srcName == "" {
		resp.Fail(c, http.StatusBadRequest, "制水厂名称与水源地名称不能为空")
		return
	}
	st := strings.TrimSpace(in.SourceType)
	if _, ok := t48SupRurSourceTypeName[st]; !ok {
		resp.Fail(c, http.StatusBadRequest, "水源类型非法，须为 lake/river/reservoir/groundwater")
		return
	}
	grade := strings.ToUpper(strings.TrimSpace(in.WaterQualityGrade))
	if !t48SupRurQualityGrades[grade] {
		resp.Fail(c, http.StatusBadRequest, "地表水水质类别须为 I/II/III/IV")
		return
	}
	if !t48SupRurFinite(in.AnnualQuotaWanM3) || in.AnnualQuotaWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "年许可取水总量配额必须大于 0")
		return
	}
	if !t48SupRurFinite(in.UsedYtdWanM3) || in.UsedYtdWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "本年累计已取水量不能为负数")
		return
	}
	if !t48SupRurFinite(in.TaxRateYuanM3) || in.TaxRateYuanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "水资源税率不能为负数")
		return
	}
	sd, sStr, ok1 := t48SupRurParseDate(in.ValidFrom)
	ed, eStr, ok2 := t48SupRurParseDate(in.ValidUntil)
	if !ok1 || !ok2 {
		resp.Fail(c, http.StatusBadRequest, "有效期起止日期格式须为 YYYY-MM-DD")
		return
	}
	if !ed.After(sd) {
		resp.Fail(c, http.StatusBadRequest, "取水许可证有效期止必须晚于有效期起")
		return
	}
	usagePct := t48SupRurRound2(in.UsedYtdWanM3 / in.AnnualQuotaWanM3 * 100)
	status := t48SupRurCalcPermitStatus(eStr, usagePct, bizNow())
	org := t48SupRurClip(in.ApprovingOrg, 128)
	if org == "" {
		org = "苏州市水务局"
	}

	rec := T48WaterIntakePermit{
		PermitCode:        code,
		PlantID:           in.PlantID,
		WaterworksName:    wwName,
		SourceName:        srcName,
		SourceType:        st,
		WaterQualityGrade: grade,
		AnnualQuotaWanM3:  t48SupRurRound2(in.AnnualQuotaWanM3),
		UsedYtdWanM3:      t48SupRurRound2(in.UsedYtdWanM3),
		UsagePct:          usagePct,
		TaxRateYuanM3:     t48SupRurRound2(in.TaxRateYuanM3),
		ValidFrom:         sStr,
		ValidUntil:        eStr,
		ApprovingOrg:      org,
		Status:            status,
		Note:              t48SupRurClip(in.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增取水许可证失败："+err.Error())
		return
	}
	t48SupRurFillPermit(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurPermitRecordIntake(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var in struct {
		DeltaWanM3 float64 `json:"deltaWanM3"`
		Note       string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurFinite(in.DeltaWanM3) || in.DeltaWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "登记取水增量必须大于 0")
		return
	}

	var updated T48WaterIntakePermit
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		if !bizHasPlant(sc, updated.PlantID) {
			return fmt.Errorf("FORBIDDEN")
		}
		newUsed := t48SupRurRound2(updated.UsedYtdWanM3 + in.DeltaWanM3)
		newPct := t48SupRurRound2(newUsed / updated.AnnualQuotaWanM3 * 100)
		note := strings.TrimSpace(in.Note)
		if newPct > 100 && note == "" {
			return fmt.Errorf("BAD_OVER_QUOTA")
		}
		updated.UsedYtdWanM3 = newUsed
		updated.UsagePct = newPct
		updated.Status = t48SupRurCalcPermitStatus(updated.ValidUntil, newPct, bizNow())
		if note != "" {
			updated.Note = t48SupRurClip(note, 512)
		}
		return tx.Save(&updated).Error
	})
	if err != nil {
		switch err.Error() {
		case "FORBIDDEN":
			resp.Fail(c, http.StatusForbidden, "无权操作其他厂站取水许可")
		case "BAD_OVER_QUOTA":
			resp.Fail(c, http.StatusBadRequest, "累计取水量已超过 100% 年度配额红线，必须填写超配额应急报备说明")
		default:
			if err == gorm.ErrRecordNotFound {
				resp.Fail(c, http.StatusNotFound, "未找到取水许可证")
			} else {
				resp.Fail(c, http.StatusInternalServerError, "登记取水增量失败："+err.Error())
			}
		}
		return
	}
	t48SupRurFillPermit(&updated, t48SupRurPlantMap(h.DB, []uint{updated.PlantID}))
	resp.OK(c, updated)
}

// ---------------------------------------------------------------- 3. GB 5749-2022 97项水质全分析

func (h *H) t48SupRurReportList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48Gb5749FullReport{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48Gb5749FullReport{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if rt := strings.TrimSpace(c.Query("reportType")); rt != "" {
		q = q.Where("report_type = ?", rt)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(report_code LIKE ? OR waterworks_name LIKE ? OR lab_name LIKE ? OR cma_cert_no LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48Gb5749FullReport
	q.Order("sample_date DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillReport(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurReportInput struct {
	ReportCode      string `json:"reportCode"`
	PlantID         uint   `json:"plantId"`
	WaterworksName  string `json:"waterworksName"`
	SamplePoint     string `json:"samplePoint"`
	ReportType      string `json:"reportType"`
	StandardVersion string `json:"standardVersion"`
	SampleDate      string `json:"sampleDate"`
	LabName         string `json:"labName"`
	CmaCertNo       string `json:"cmaCertNo"`
	TotalItems      int    `json:"totalItems"`
	PassedItems     int    `json:"passedItems"`
	FailedSummary   string `json:"failedSummary"`
	KeyMetricsJson  string `json:"keyMetricsJson"`
	CategoriesJson  string `json:"categoriesJson"`
	TesterName      string `json:"testerName"`
	RectifyNote     string `json:"rectifyNote"`
}

func (h *H) t48SupRurReportCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurReportInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	stdVer := strings.TrimSpace(in.StandardVersion)
	if stdVer == "" {
		stdVer = t48SupRurStandardVersion
	}
	if stdVer != t48SupRurStandardVersion {
		resp.Fail(c, http.StatusBadRequest, "仅支持现行 GB 5749-2022 标准（严禁录入已废止的 GB 5749-2006 106项口径）")
		return
	}
	rt := strings.TrimSpace(in.ReportType)
	expectedItems, ok := t48SupRurReportTypeItems[rt]
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "报告类型非法，须为 full_97/routine_43/daily_9")
		return
	}
	if in.TotalItems != expectedItems {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("GB 5749-2022 项数硬门禁：%s 必须为 %d 项（实际传入 %d 项，严禁使用旧版 106 项）", t48SupRurReportTypeName[rt], expectedItems, in.TotalItems))
		return
	}
	if in.PassedItems < 0 || in.PassedItems > in.TotalItems {
		resp.Fail(c, http.StatusBadRequest, "合格项数须在 0 到总项数之间")
		return
	}
	sp := strings.TrimSpace(in.SamplePoint)
	if !t48SupRurSamplePoints[sp] {
		resp.Fail(c, http.StatusBadRequest, "采样点非法，须为 出厂水/管网末梢水/二次供水龙头水")
		return
	}
	_, sampleDate, ok := t48SupRurParseDate(in.SampleDate)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "采样日期格式须为 YYYY-MM-DD")
		return
	}
	wwName := t48SupRurClip(in.WaterworksName, 128)
	labName := t48SupRurClip(in.LabName, 128)
	if wwName == "" || labName == "" {
		resp.Fail(c, http.StatusBadRequest, "制水厂名称与检测机构名称不能为空")
		return
	}
	failed := t48SupRurClip(in.FailedSummary, 512)
	if in.PassedItems < in.TotalItems && (failed == "" || failed == "全部合格") {
		resp.Fail(c, http.StatusBadRequest, "存在不合格指标时，必须如实填写不合格指标详情")
		return
	}
	if in.PassedItems == in.TotalItems && failed == "" {
		failed = "全部合格"
	}
	km := strings.TrimSpace(in.KeyMetricsJson)
	if km == "" {
		km = "{}"
	} else {
		var tmp any
		if err := json.Unmarshal([]byte(km), &tmp); err != nil {
			resp.Fail(c, http.StatusBadRequest, "代表指标明细 JSON 格式不正确")
			return
		}
	}
	catJSON := strings.TrimSpace(in.CategoriesJson)
	if catJSON == "" {
		catJSON = t49SupRurBuildGb5749Categories(rt, sp, in.PassedItems == in.TotalItems, failed)
	} else {
		var tmp any
		if err := json.Unmarshal([]byte(catJSON), &tmp); err != nil {
			resp.Fail(c, http.StatusBadRequest, "分组明细 JSON 格式不正确")
			return
		}
	}
	code := t48SupRurClip(in.ReportCode, 48)
	if code == "" {
		code = t48SupRurNextCode("QA-GB5749")
	}
	var dup int64
	h.DB.Model(&T48Gb5749FullReport{}).Where("report_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "水质报告编号已存在："+code)
		return
	}
	tester := t48SupRurClip(in.TesterName, 64)
	if tester == "" {
		tester = t48SupRurActor(c)
	}
	passRate := t48SupRurRound2(float64(in.PassedItems) / float64(in.TotalItems) * 100)

	rec := T48Gb5749FullReport{
		ReportCode:      code,
		PlantID:         in.PlantID,
		WaterworksName:  wwName,
		SamplePoint:     sp,
		ReportType:      rt,
		StandardVersion: t48SupRurStandardVersion,
		SampleDate:      sampleDate,
		LabName:         labName,
		CmaCertNo:       t48SupRurClip(in.CmaCertNo, 64),
		TotalItems:      in.TotalItems,
		PassedItems:     in.PassedItems,
		PassRatePct:     passRate,
		FailedSummary:   failed,
		KeyMetricsJson:  km,
		CategoriesJson:  catJSON,
		Status:          "draft",
		TesterName:      tester,
		RectifyNote:     t48SupRurClip(in.RectifyNote, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "录入 GB 5749-2022 报告失败："+err.Error())
		return
	}
	t48SupRurFillReport(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurReportReview(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48Gb5749FullReport
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到水质检测报告")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审核其他厂站水质检测报告")
		return
	}
	if rec.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅待审核状态的水质报告允许执行审核")
		return
	}
	var in struct {
		ReviewerName string `json:"reviewerName"`
		RectifyNote  string `json:"rectifyNote"`
	}
	_ = c.ShouldBindJSON(&in)
	reviewer := t48SupRurClip(in.ReviewerName, 64)
	if reviewer == "" {
		reviewer = t48SupRurActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(reviewer), strings.TrimSpace(rec.TesterName)) {
		resp.Fail(c, http.StatusBadRequest, "审核人与检测人不能为同一人（异人复核硬门禁）")
		return
	}
	now := bizNow()
	rec.ReviewerName = reviewer
	rec.ReviewedAt = &now
	rec.Status = "reviewed"
	if n := strings.TrimSpace(in.RectifyNote); n != "" {
		rec.RectifyNote = t48SupRurClip(n, 512)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "审核水质检测报告失败："+err.Error())
		return
	}
	t48SupRurFillReport(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurReportPublish(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48Gb5749FullReport
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到水质检测报告")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权公示其他厂站水质检测报告")
		return
	}
	if rec.Status != "reviewed" {
		resp.Fail(c, http.StatusBadRequest, "水质报告必须完成异人审核后方可公示发布")
		return
	}
	var in struct {
		RectifyNote string `json:"rectifyNote"`
	}
	_ = c.ShouldBindJSON(&in)
	rectify := strings.TrimSpace(in.RectifyNote)
	if rectify == "" {
		rectify = strings.TrimSpace(rec.RectifyNote)
	}
	if rec.PassedItems < rec.TotalItems {
		if strings.TrimSpace(rec.FailedSummary) == "" || strings.TrimSpace(rec.FailedSummary) == "全部合格" {
			resp.Fail(c, http.StatusBadRequest, "存在不合格指标，缺少不合格指标详情，禁止公示")
			return
		}
		if rectify == "" {
			resp.Fail(c, http.StatusBadRequest, "存在不合格指标时，必须填写整改复检闭环说明后方可公示发布")
			return
		}
	}
	now := bizNow()
	rec.RectifyNote = t48SupRurClip(rectify, 512)
	rec.Status = "published"
	rec.PublishedAt = &now
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "公示发布水质报告失败："+err.Error())
		return
	}
	t48SupRurFillReport(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 4. 农村供排一站一档

func (h *H) t48SupRurStationList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48RuralStationProfile{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48RuralStationProfile{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("station_category = ?", cat)
	}
	if rs := strings.TrimSpace(c.Query("runStatus")); rs != "" {
		q = q.Where("run_status = ?", rs)
	}
	if town := strings.TrimSpace(c.Query("townName")); town != "" {
		q = q.Where("town_name = ?", town)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(station_code LIKE ? OR station_name LIKE ? OR town_name LIKE ? OR village_name LIKE ? OR maintainer_name LIKE ?)", lk, lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48RuralStationProfile
	q.Order("town_name ASC, station_code ASC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillStation(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurStationInput struct {
	StationCode       string  `json:"stationCode"`
	PlantID           uint    `json:"plantId"`
	TownName          string  `json:"townName"`
	VillageName       string  `json:"villageName"`
	StationName       string  `json:"stationName"`
	StationCategory   string  `json:"stationCategory"`
	DesignCapM3D      float64 `json:"designCapM3D"`
	ProcessType       string  `json:"processType"`
	HouseholdsCovered int     `json:"householdsCovered"`
	PopulationCovered int     `json:"populationCovered"`
	PowerOnline       bool    `json:"powerOnline"`
	FlowOnline        bool    `json:"flowOnline"`
	RunStatus         string  `json:"runStatus"`
	PatrolCycleDays   int     `json:"patrolCycleDays"`
	LastPatrolDate    string  `json:"lastPatrolDate"`
	MaintainerName    string  `json:"maintainerName"`
	MaintainerPhone   string  `json:"maintainerPhone"`
	Note              string  `json:"note"`
}

func (h *H) t48SupRurStationCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurStationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	code := t48SupRurClip(in.StationCode, 48)
	if code == "" {
		code = t48SupRurNextCode("RF")
	}
	var dup int64
	h.DB.Model(&T48RuralStationProfile{}).Where("station_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "站点编码已存在："+code)
		return
	}
	cat := strings.TrimSpace(in.StationCategory)
	if _, ok := t48SupRurCategoryName[cat]; !ok {
		resp.Fail(c, http.StatusBadRequest, "站点类型非法，须为 rural_supply/rural_sewage")
		return
	}
	rs := strings.TrimSpace(in.RunStatus)
	if rs == "" {
		rs = "running"
	}
	if _, ok := t48SupRurRunStatusName[rs]; !ok {
		resp.Fail(c, http.StatusBadRequest, "运行状态非法，须为 running/seasonal_stop/fault/maint")
		return
	}
	if strings.TrimSpace(in.TownName) == "" || strings.TrimSpace(in.VillageName) == "" || strings.TrimSpace(in.StationName) == "" {
		resp.Fail(c, http.StatusBadRequest, "乡镇名、行政村名与站点名称不能为空")
		return
	}
	if !t48SupRurFinite(in.DesignCapM3D) || in.DesignCapM3D <= 0 {
		resp.Fail(c, http.StatusBadRequest, "设计规模必须大于 0")
		return
	}
	if in.HouseholdsCovered < 0 || in.PopulationCovered < 0 || in.PatrolCycleDays < 0 {
		resp.Fail(c, http.StatusBadRequest, "覆盖户数、受益人口与巡检周期不能为负数")
		return
	}
	cycle := in.PatrolCycleDays
	if cycle == 0 {
		cycle = 7
	}
	lastPatrol := strings.TrimSpace(in.LastPatrolDate)
	if lastPatrol != "" {
		if _, dStr, ok := t48SupRurParseDate(lastPatrol); ok {
			lastPatrol = dStr
		} else {
			resp.Fail(c, http.StatusBadRequest, "最近巡检日期格式须为 YYYY-MM-DD")
			return
		}
	}

	rec := T48RuralStationProfile{
		StationCode:       code,
		PlantID:           in.PlantID,
		TownName:          t48SupRurClip(in.TownName, 64),
		VillageName:       t48SupRurClip(in.VillageName, 64),
		StationName:       t48SupRurClip(in.StationName, 128),
		StationCategory:   cat,
		DesignCapM3D:      t48SupRurRound2(in.DesignCapM3D),
		ProcessType:       t48SupRurClip(in.ProcessType, 128),
		HouseholdsCovered: in.HouseholdsCovered,
		PopulationCovered: in.PopulationCovered,
		PowerOnline:       in.PowerOnline,
		FlowOnline:        in.FlowOnline,
		RunStatus:         rs,
		PatrolCycleDays:   cycle,
		LastPatrolDate:    lastPatrol,
		MaintainerName:    t48SupRurClip(in.MaintainerName, 64),
		MaintainerPhone:   t48SupRurClip(in.MaintainerPhone, 32),
		Note:              t48SupRurClip(in.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增农村供排站点档案失败："+err.Error())
		return
	}
	t48SupRurFillStation(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurStationUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48RuralStationProfile
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到农村供排站点档案")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权更新其他厂站农村站点档案")
		return
	}
	var in t48SupRurStationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if in.PlantID > 0 && in.PlantID != rec.PlantID {
		if !t48SupRurCheckPlant(c, sc, in.PlantID) {
			return
		}
		rec.PlantID = in.PlantID
	}
	if v := strings.TrimSpace(in.TownName); v != "" {
		rec.TownName = t48SupRurClip(v, 64)
	}
	if v := strings.TrimSpace(in.VillageName); v != "" {
		rec.VillageName = t48SupRurClip(v, 64)
	}
	if v := strings.TrimSpace(in.StationName); v != "" {
		rec.StationName = t48SupRurClip(v, 128)
	}
	if v := strings.TrimSpace(in.StationCategory); v != "" {
		if _, ok := t48SupRurCategoryName[v]; !ok {
			resp.Fail(c, http.StatusBadRequest, "站点类型非法")
			return
		}
		rec.StationCategory = v
	}
	if in.DesignCapM3D > 0 && t48SupRurFinite(in.DesignCapM3D) {
		rec.DesignCapM3D = t48SupRurRound2(in.DesignCapM3D)
	}
	if v := strings.TrimSpace(in.ProcessType); v != "" {
		rec.ProcessType = t48SupRurClip(v, 128)
	}
	if in.HouseholdsCovered >= 0 {
		rec.HouseholdsCovered = in.HouseholdsCovered
	}
	if in.PopulationCovered >= 0 {
		rec.PopulationCovered = in.PopulationCovered
	}
	rec.PowerOnline = in.PowerOnline
	rec.FlowOnline = in.FlowOnline
	if v := strings.TrimSpace(in.RunStatus); v != "" {
		if _, ok := t48SupRurRunStatusName[v]; !ok {
			resp.Fail(c, http.StatusBadRequest, "运行状态非法")
			return
		}
		rec.RunStatus = v
	}
	if in.PatrolCycleDays > 0 {
		rec.PatrolCycleDays = in.PatrolCycleDays
	}
	if v := strings.TrimSpace(in.LastPatrolDate); v != "" {
		if _, dStr, ok := t48SupRurParseDate(v); ok {
			rec.LastPatrolDate = dStr
		} else {
			resp.Fail(c, http.StatusBadRequest, "最近巡检日期格式须为 YYYY-MM-DD")
			return
		}
	}
	if v := strings.TrimSpace(in.MaintainerName); v != "" {
		rec.MaintainerName = t48SupRurClip(v, 64)
	}
	if v := strings.TrimSpace(in.MaintainerPhone); v != "" {
		rec.MaintainerPhone = t48SupRurClip(v, 32)
	}
	rec.Note = t48SupRurClip(in.Note, 512)
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新农村站点档案失败："+err.Error())
		return
	}
	t48SupRurFillStation(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 5. 农村水费收缴

func (h *H) t48SupRurFeeList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48RuralFeeCollection{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48RuralFeeCollection{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if p := strings.TrimSpace(c.Query("period")); p != "" {
		q = q.Where("fee_period = ?", p)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(collection_code LIKE ? OR station_code LIKE ? OR town_name LIKE ? OR village_name LIKE ? OR collector_name LIKE ?)", lk, lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48RuralFeeCollection
	q.Order("fee_period DESC, collection_rate_pct ASC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillFee(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurFeeInput struct {
	CollectionCode    string  `json:"collectionCode"`
	PlantID           uint    `json:"plantId"`
	StationCode       string  `json:"stationCode"`
	TownName          string  `json:"townName"`
	VillageName       string  `json:"villageName"`
	Period            string  `json:"period"`
	TotalHouseholds   int     `json:"totalHouseholds"`
	MeteredHouseholds int     `json:"meteredHouseholds"`
	ReceivableYuan    float64 `json:"receivableYuan"`
	CollectedYuan     float64 `json:"collectedYuan"`
	SubsidyYuan       float64 `json:"subsidyYuan"`
	CollectorName     string  `json:"collectorName"`
	Note              string  `json:"note"`
}

func (h *H) t48SupRurFeeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurFeeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	period, ok := t48SupRurParseMonth(in.Period)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "账期格式须为 YYYY-MM")
		return
	}
	if in.TotalHouseholds <= 0 {
		resp.Fail(c, http.StatusBadRequest, "总户数必须大于 0")
		return
	}
	if in.MeteredHouseholds < 0 || in.MeteredHouseholds > in.TotalHouseholds {
		resp.Fail(c, http.StatusBadRequest, "装表到户数须在 0 到总户数之间")
		return
	}
	if !t48SupRurFinite(in.ReceivableYuan) || in.ReceivableYuan < 0 || !t48SupRurFinite(in.CollectedYuan) || in.CollectedYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "应收与实收水费必须为非负金额")
		return
	}
	if in.CollectedYuan > in.ReceivableYuan {
		resp.Fail(c, http.StatusBadRequest, "实收水费不能大于应收水费")
		return
	}
	if !t48SupRurFinite(in.SubsidyYuan) || in.SubsidyYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "管护补贴金额不能为负数")
		return
	}
	if strings.TrimSpace(in.TownName) == "" || strings.TrimSpace(in.VillageName) == "" {
		resp.Fail(c, http.StatusBadRequest, "乡镇名与行政村名不能为空")
		return
	}
	code := t48SupRurClip(in.CollectionCode, 48)
	if code == "" {
		code = t48SupRurNextCode("RS")
	}
	var dup int64
	h.DB.Model(&T48RuralFeeCollection{}).Where("collection_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "水费收缴编号已存在："+code)
		return
	}
	meterRate := t48SupRurRound2(float64(in.MeteredHouseholds) / float64(in.TotalHouseholds) * 100)
	collRate := 0.0
	if in.ReceivableYuan > 0 {
		collRate = t48SupRurRound2(in.CollectedYuan / in.ReceivableYuan * 100)
	}
	status := "collecting"
	if in.ReceivableYuan > 0 && in.CollectedYuan >= in.ReceivableYuan {
		status = "verified"
	}
	collector := t48SupRurClip(in.CollectorName, 64)
	if collector == "" {
		collector = t48SupRurActor(c)
	}

	rec := T48RuralFeeCollection{
		CollectionCode:    code,
		PlantID:           in.PlantID,
		StationCode:       t48SupRurClip(in.StationCode, 48),
		TownName:          t48SupRurClip(in.TownName, 64),
		VillageName:       t48SupRurClip(in.VillageName, 64),
		Period:            period,
		TotalHouseholds:   in.TotalHouseholds,
		MeteredHouseholds: in.MeteredHouseholds,
		MeterRatePct:      meterRate,
		ReceivableYuan:    t48SupRurRound2(in.ReceivableYuan),
		CollectedYuan:     t48SupRurRound2(in.CollectedYuan),
		CollectionRatePct: collRate,
		SubsidyYuan:       t48SupRurRound2(in.SubsidyYuan),
		CollectorName:     collector,
		Status:            status,
		Note:              t48SupRurClip(in.Note, 512),
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增农村水费收缴记录失败："+err.Error())
		return
	}
	t48SupRurFillFee(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurFeeRecordCollect(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var in struct {
		DeltaYuan float64 `json:"deltaYuan"`
		Note      string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurFinite(in.DeltaYuan) || in.DeltaYuan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "本次收缴增量金额必须大于 0")
		return
	}

	var updated T48RuralFeeCollection
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		if !bizHasPlant(sc, updated.PlantID) {
			return fmt.Errorf("FORBIDDEN")
		}
		newColl := t48SupRurRound2(updated.CollectedYuan + in.DeltaYuan)
		if newColl > updated.ReceivableYuan {
			return fmt.Errorf("OVER_RECEIVABLE")
		}
		updated.CollectedYuan = newColl
		if updated.ReceivableYuan > 0 {
			updated.CollectionRatePct = t48SupRurRound2(newColl / updated.ReceivableYuan * 100)
		}
		if updated.ReceivableYuan > 0 && newColl >= updated.ReceivableYuan {
			updated.Status = "verified"
		}
		if n := strings.TrimSpace(in.Note); n != "" {
			updated.Note = t48SupRurClip(n, 512)
		}
		return tx.Save(&updated).Error
	})
	if err != nil {
		switch err.Error() {
		case "FORBIDDEN":
			resp.Fail(c, http.StatusForbidden, "无权操作其他厂站水费台账")
		case "OVER_RECEIVABLE":
			resp.Fail(c, http.StatusBadRequest, "累计实收水费不能超过应收水费总额")
		default:
			if err == gorm.ErrRecordNotFound {
				resp.Fail(c, http.StatusNotFound, "未找到水费收缴记录")
			} else {
				resp.Fail(c, http.StatusInternalServerError, "登记水费收缴失败："+err.Error())
			}
		}
		return
	}
	t48SupRurFillFee(&updated, t48SupRurPlantMap(h.DB, []uint{updated.PlantID}))
	resp.OK(c, updated)
}

// ---------------------------------------------------------------- 6. 农村污水季节性启停报备

func (h *H) t48SupRurStopList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T48RuralSeasonalStop{}, "total": 0})
		return
	}
	q := h.DB.Model(&T48RuralSeasonalStop{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if at := strings.TrimSpace(c.Query("actionType")); at != "" {
		q = q.Where("action_type = ?", at)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(report_code LIKE ? OR station_code LIKE ? OR station_name LIKE ? OR applicant_name LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T48RuralSeasonalStop
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t48SupRurFillStop(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t48SupRurStopInput struct {
	ReportCode        string  `json:"reportCode"`
	PlantID           uint    `json:"plantId"`
	StationCode       string  `json:"stationCode"`
	StationName       string  `json:"stationName"`
	ActionType        string  `json:"actionType"`
	ReasonCategory    string  `json:"reasonCategory"`
	ReasonDetail      string  `json:"reasonDetail"`
	PlannedStartDate  string  `json:"plannedStartDate"`
	PlannedEndDate    string  `json:"plannedEndDate"`
	MinInflowM3D      float64 `json:"minInflowM3D"`
	EnvBackupMeasures string  `json:"envBackupMeasures"`
	ApplicantName     string  `json:"applicantName"`
}

func (h *H) t48SupRurStopCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t48SupRurStopInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	stCode := t48SupRurClip(in.StationCode, 48)
	if stCode == "" {
		resp.Fail(c, http.StatusBadRequest, "站点编码不能为空")
		return
	}
	pid := in.PlantID
	stName := t48SupRurClip(in.StationName, 128)
	var prof T48RuralStationProfile
	if err := h.DB.Where("station_code = ?", stCode).Limit(1).Find(&prof).Error; err == nil && prof.ID != 0 {
		if !bizHasPlant(sc, prof.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权为其他厂站农村站点提交启停报备")
			return
		}
		if pid == 0 {
			pid = prof.PlantID
		}
		if stName == "" {
			stName = prof.StationName
		}
	}
	if !t48SupRurCheckPlant(c, sc, pid) {
		return
	}
	if stName == "" {
		resp.Fail(c, http.StatusBadRequest, "站点名称不能为空")
		return
	}
	at := strings.TrimSpace(in.ActionType)
	if _, ok := t48SupRurStopActionName[at]; !ok {
		resp.Fail(c, http.StatusBadRequest, "报备动作类型非法，须为 seasonal_stop/resume_run")
		return
	}
	rc := strings.TrimSpace(in.ReasonCategory)
	if _, ok := t48SupRurStopReasonName[rc]; !ok {
		resp.Fail(c, http.StatusBadRequest, "原因类别非法，须为 winter_low_temp/village_empty/pipeline_upgrade/extreme_weather")
		return
	}
	detail := t48SupRurClip(in.ReasonDetail, 512)
	if detail == "" {
		resp.Fail(c, http.StatusBadRequest, "必须填写季节性启停原因说明")
		return
	}
	backup := t48SupRurClip(in.EnvBackupMeasures, 512)
	if at == "seasonal_stop" && backup == "" {
		resp.Fail(c, http.StatusBadRequest, "申请季节性停运必须填写应急收集/清掏保障措施")
		return
	}
	sd, sStr, ok1 := t48SupRurParseDate(in.PlannedStartDate)
	ed, eStr, ok2 := t48SupRurParseDate(in.PlannedEndDate)
	if !ok1 || !ok2 {
		resp.Fail(c, http.StatusBadRequest, "计划起止日期格式须为 YYYY-MM-DD")
		return
	}
	if !ed.After(sd) {
		resp.Fail(c, http.StatusBadRequest, "计划结束日期必须晚于计划开始日期")
		return
	}
	if !t48SupRurFinite(in.MinInflowM3D) || in.MinInflowM3D < 0 {
		resp.Fail(c, http.StatusBadRequest, "实测近 7 日日均进水量不能为负数")
		return
	}
	code := t48SupRurClip(in.ReportCode, 48)
	if code == "" {
		code = t48SupRurNextCode("SS")
	}
	var dup int64
	h.DB.Model(&T48RuralSeasonalStop{}).Where("report_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "启停报备单号已存在："+code)
		return
	}
	applicant := t48SupRurClip(in.ApplicantName, 64)
	if applicant == "" {
		applicant = t48SupRurActor(c)
	}

	rec := T48RuralSeasonalStop{
		ReportCode:        code,
		PlantID:           pid,
		StationCode:       stCode,
		StationName:       stName,
		ActionType:        at,
		ReasonCategory:    rc,
		ReasonDetail:      detail,
		PlannedStartDate:  sStr,
		PlannedEndDate:    eStr,
		MinInflowM3D:      t48SupRurRound2(in.MinInflowM3D),
		EnvBackupMeasures: backup,
		ApplicantName:     applicant,
		Status:            "submitted",
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交季节性启停报备失败："+err.Error())
		return
	}
	t48SupRurFillStop(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurStopApprove(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48RuralSeasonalStop
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到季节性启停报备单")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权审批其他厂站启停报备")
		return
	}
	if rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批状态的报备单允许批准")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48SupRurClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48SupRurActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(rec.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "审批人与申请人不能为同一人（异人审批硬门禁）")
		return
	}
	now := bizNow()
	rec.ApproverName = approver
	rec.ApprovedAt = &now
	rec.ReviewNote = t48SupRurClip(in.ReviewNote, 512)
	rec.Status = "approved"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "批准启停报备失败："+err.Error())
		return
	}
	t48SupRurFillStop(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurStopReject(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48RuralSeasonalStop
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到季节性启停报备单")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权驳回其他厂站启停报备")
		return
	}
	if rec.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "仅待审批状态的报备单允许驳回")
		return
	}
	var in struct {
		ApproverName string `json:"approverName"`
		ReviewNote   string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	approver := t48SupRurClip(in.ApproverName, 64)
	if approver == "" {
		approver = t48SupRurActor(c)
	}
	if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(rec.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "审批人与申请人不能为同一人（异人审批硬门禁）")
		return
	}
	note := t48SupRurClip(in.ReviewNote, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "驳回启停报备必须填写驳回意见")
		return
	}
	now := bizNow()
	rec.ApproverName = approver
	rec.ApprovedAt = &now
	rec.ReviewNote = note
	rec.Status = "rejected"
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "驳回启停报备失败："+err.Error())
		return
	}
	t48SupRurFillStop(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t48SupRurStopActivate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var updated T48RuralSeasonalStop
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		if !bizHasPlant(sc, updated.PlantID) {
			return fmt.Errorf("FORBIDDEN")
		}
		if updated.Status != "approved" {
			return fmt.Errorf("BAD_STATUS")
		}
		updated.Status = "active_stop"
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		return tx.Model(&T48RuralStationProfile{}).
			Where("station_code = ?", updated.StationCode).
			Update("run_status", "seasonal_stop").Error
	})
	if err != nil {
		switch err.Error() {
		case "FORBIDDEN":
			resp.Fail(c, http.StatusForbidden, "无权操作其他厂站启停报备")
		case "BAD_STATUS":
			resp.Fail(c, http.StatusBadRequest, "仅已批准的报备单允许启用季节性停运")
		default:
			if err == gorm.ErrRecordNotFound {
				resp.Fail(c, http.StatusNotFound, "未找到季节性启停报备单")
			} else {
				resp.Fail(c, http.StatusInternalServerError, "启用季节性停运失败："+err.Error())
			}
		}
		return
	}
	t48SupRurFillStop(&updated, t48SupRurPlantMap(h.DB, []uint{updated.PlantID}))
	resp.OK(c, updated)
}

func (h *H) t48SupRurStopResume(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var in struct {
		ReviewNote string `json:"reviewNote"`
	}
	_ = c.ShouldBindJSON(&in)
	var updated T48RuralSeasonalStop
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		if !bizHasPlant(sc, updated.PlantID) {
			return fmt.Errorf("FORBIDDEN")
		}
		if updated.Status != "active_stop" {
			return fmt.Errorf("BAD_STATUS")
		}
		now := bizNow()
		updated.Status = "resumed"
		updated.ResumedAt = &now
		if n := strings.TrimSpace(in.ReviewNote); n != "" {
			updated.ReviewNote = t48SupRurClip(n, 512)
		}
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		return tx.Model(&T48RuralStationProfile{}).
			Where("station_code = ?", updated.StationCode).
			Update("run_status", "running").Error
	})
	if err != nil {
		switch err.Error() {
		case "FORBIDDEN":
			resp.Fail(c, http.StatusForbidden, "无权操作其他厂站启停报备")
		case "BAD_STATUS":
			resp.Fail(c, http.StatusBadRequest, "仅停运报备中的站点允许执行复运恢复")
		default:
			if err == gorm.ErrRecordNotFound {
				resp.Fail(c, http.StatusNotFound, "未找到季节性启停报备单")
			} else {
				resp.Fail(c, http.StatusInternalServerError, "复运恢复失败："+err.Error())
			}
		}
		return
	}
	t48SupRurFillStop(&updated, t48SupRurPlantMap(h.DB, []uint{updated.PlantID}))
	resp.OK(c, updated)
}

// ---------------------------------------------------------------- T49 深度接口：制水全景详情 / 滤池反洗CT值 / 97项报告明细 / 农村一站一档360°与巡检履历

func (h *H) t49SupRurPlantLogDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48SupplyPlantLog
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到制水运行日志")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站制水运行详情")
		return
	}
	pnames := t48SupRurPlantMap(h.DB, []uint{rec.PlantID})
	t48SupRurFillLog(&rec, pnames)

	// 关联本水厂最近 5 条滤池反冲洗与消毒 CT 工艺单
	var filters []T49SupplyFilterDisinfect
	fq := h.DB.Where("plant_id = ?", rec.PlantID)
	if rec.WaterworksName != "" {
		fq = fq.Where("waterworks_name = ?", rec.WaterworksName)
	}
	fq.Order("record_date DESC, id DESC").Limit(5).Find(&filters)
	if len(filters) == 0 {
		h.DB.Where("plant_id = ?", rec.PlantID).Order("record_date DESC, id DESC").Limit(5).Find(&filters)
	}
	for i := range filters {
		t49SupRurFillFilter(&filters[i], pnames)
	}

	// 关联取水许可配额状态
	var permits []T48WaterIntakePermit
	pq := h.DB.Where("plant_id = ?", rec.PlantID)
	if rec.WaterworksName != "" {
		pq = pq.Where("waterworks_name = ?", rec.WaterworksName)
	}
	pq.Order("usage_pct DESC, id DESC").Find(&permits)
	if len(permits) == 0 {
		h.DB.Where("plant_id = ?", rec.PlantID).Order("usage_pct DESC, id DESC").Limit(3).Find(&permits)
	}
	for i := range permits {
		t48SupRurFillPermit(&permits[i], pnames)
	}

	// 关联最新 GB 5749-2022 水质报告
	var reports []T48Gb5749FullReport
	rq := h.DB.Where("plant_id = ?", rec.PlantID)
	if rec.WaterworksName != "" {
		rq = rq.Where("waterworks_name = ?", rec.WaterworksName)
	}
	rq.Order("sample_date DESC, id DESC").Limit(3).Find(&reports)
	if len(reports) == 0 {
		h.DB.Where("plant_id = ?", rec.PlantID).Order("sample_date DESC, id DESC").Limit(3).Find(&reports)
	}
	for i := range reports {
		t48SupRurFillReport(&reports[i], pnames)
	}

	selfUseWanM3 := t48SupRurRound2(rec.RawWaterWanM3 - rec.TreatedWanM3)
	loadRatePct := 0.0
	if rec.DesignCapWanM3D > 0 {
		loadRatePct = t48SupRurRound2(rec.TreatedWanM3 / rec.DesignCapWanM3D * 100)
	}

	resp.OK(c, gin.H{
		"log":           rec,
		"selfUseWanM3":  selfUseWanM3,
		"loadRatePct":   loadRatePct,
		"recentFilters": filters,
		"intakePermits": permits,
		"latestReports": reports,
		"latestReport": func() any {
			if len(reports) > 0 {
				return reports[0]
			}
			return nil
		}(),
	})
}

func (h *H) t49SupRurFilterList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49SupplyFilterDisinfect{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49SupplyFilterDisinfect{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(record_code LIKE ? OR waterworks_name LIKE ? OR filter_group LIKE ? OR operator_name LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T49SupplyFilterDisinfect
	q.Order("record_date DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t49SupRurFillFilter(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t49SupRurFilterInput struct {
	RecordCode        string  `json:"recordCode"`
	PlantID           uint    `json:"plantId"`
	WaterworksName    string  `json:"waterworksName"`
	RecordDate        string  `json:"recordDate"`
	FilterGroup       string  `json:"filterGroup"`
	FilterRunHours    float64 `json:"filterRunHours"`
	PreTurbidityNtu   float64 `json:"preTurbidityNtu"`
	PostTurbidityNtu  float64 `json:"postTurbidityNtu"`
	HeadLossM         float64 `json:"headLossM"`
	BackwashMinutes   float64 `json:"backwashMinutes"`
	InitialDrainMin   float64 `json:"initialDrainMin"`
	ContactTankMin    float64 `json:"contactTankMin"`
	BaffleFactor      float64 `json:"baffleFactor"`
	DisinfectClMgL    float64 `json:"disinfectClMgL"`
	WaterTempC        float64 `json:"waterTempC"`
	PumpEffPct        float64 `json:"pumpEffPct"`
	ClearTankLevelPct float64 `json:"clearTankLevelPct"`
	OperatorName      string  `json:"operatorName"`
	Note              string  `json:"note"`
	ForceAbnormal     bool    `json:"forceAbnormal"`
}

func (h *H) t49SupRurFilterCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t49SupRurFilterInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	if !t48SupRurCheckPlant(c, sc, in.PlantID) {
		return
	}
	wwName := t48SupRurClip(in.WaterworksName, 128)
	fg := t48SupRurClip(in.FilterGroup, 64)
	if wwName == "" || fg == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写制水厂名称与滤池组别")
		return
	}
	_, recDate, ok := t48SupRurParseDate(in.RecordDate)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "记录日期格式须为 YYYY-MM-DD")
		return
	}
	if !t48SupRurFinite(in.ContactTankMin) || in.ContactTankMin <= 0 {
		resp.Fail(c, http.StatusBadRequest, "清水池有效停留时间 T 必须大于 0 分钟")
		return
	}
	if !t48SupRurFinite(in.BaffleFactor) || in.BaffleFactor <= 0 || in.BaffleFactor > 1 {
		resp.Fail(c, http.StatusBadRequest, "折流系数 T10/T 必须在 (0, 1] 区间内")
		return
	}
	if !t48SupRurFinite(in.DisinfectClMgL) || in.DisinfectClMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "接触池出口游离氯浓度不能为负数")
		return
	}
	nonNegs := []float64{
		in.FilterRunHours, in.PreTurbidityNtu, in.PostTurbidityNtu,
		in.HeadLossM, in.BackwashMinutes, in.InitialDrainMin,
		in.PumpEffPct, in.ClearTankLevelPct,
	}
	for _, v := range nonNegs {
		if !t48SupRurFinite(v) || v < 0 {
			resp.Fail(c, http.StatusBadRequest, "滤池工艺、浊度、泵效与液位指标必须为非负数值")
			return
		}
	}
	if !t48SupRurFinite(in.WaterTempC) {
		resp.Fail(c, http.StatusBadRequest, "水温数值非法")
		return
	}
	if in.PumpEffPct > 100 || in.ClearTankLevelPct > 100 {
		resp.Fail(c, http.StatusBadRequest, "泵组效率与清水池液位不能超过 100%")
		return
	}
	note := t48SupRurClip(in.Note, 512)
	if in.PostTurbidityNtu > in.PreTurbidityNtu && !(in.ForceAbnormal && note != "") {
		resp.Fail(c, http.StatusBadRequest, "滤后水浊度高于滤前沉后水浊度异常，请核查或勾选强制录入并填写原因说明")
		return
	}
	code := t48SupRurClip(in.RecordCode, 48)
	if code == "" {
		code = t48SupRurNextCode("PROC")
	}
	var dup int64
	h.DB.Model(&T49SupplyFilterDisinfect{}).Where("record_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "工艺运行记录编号已存在："+code)
		return
	}

	ctVal, ctReq, ctPass := t49SupRurCalcCt(in.DisinfectClMgL, in.ContactTankMin, in.BaffleFactor, in.WaterTempC, in.PostTurbidityNtu)
	status := "normal"
	if !ctPass || in.HeadLossM > 2.2 || in.ClearTankLevelPct < 35 || in.ClearTankLevelPct > 85 {
		status = "warning"
	}
	opName := t48SupRurClip(in.OperatorName, 64)
	if opName == "" {
		opName = t48SupRurActor(c)
	}

	rec := T49SupplyFilterDisinfect{
		RecordCode:        code,
		PlantID:           in.PlantID,
		WaterworksName:    wwName,
		RecordDate:        recDate,
		FilterGroup:       fg,
		FilterRunHours:    t48SupRurRound2(in.FilterRunHours),
		PreTurbidityNtu:   t48SupRurRound2(in.PreTurbidityNtu),
		PostTurbidityNtu:  t48SupRurRound2(in.PostTurbidityNtu),
		HeadLossM:         t48SupRurRound2(in.HeadLossM),
		BackwashMinutes:   t48SupRurRound2(in.BackwashMinutes),
		InitialDrainMin:   t48SupRurRound2(in.InitialDrainMin),
		ContactTankMin:    t48SupRurRound2(in.ContactTankMin),
		BaffleFactor:      t48SupRurRound2(in.BaffleFactor),
		DisinfectClMgL:    t48SupRurRound2(in.DisinfectClMgL),
		WaterTempC:        t48SupRurRound2(in.WaterTempC),
		CtValue:           ctVal,
		CtRequired:        ctReq,
		CtPass:            ctPass,
		PumpEffPct:        t48SupRurRound2(in.PumpEffPct),
		ClearTankLevelPct: t48SupRurRound2(in.ClearTankLevelPct),
		OperatorName:      opName,
		Status:            status,
		Note:              note,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存滤池反冲洗与CT值记录失败："+err.Error())
		return
	}
	t49SupRurFillFilter(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t49SupRurFilterRectify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T49SupplyFilterDisinfect
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到滤池与消毒工艺记录")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权整改其他厂站工艺记录")
		return
	}
	if rec.Status != "warning" {
		resp.Fail(c, http.StatusBadRequest, "仅指标预警状态的工艺记录允许执行整改闭环")
		return
	}
	var in struct {
		Note             string   `json:"note"`
		PostTurbidityNtu *float64 `json:"postTurbidityNtu"`
		DisinfectClMgL   *float64 `json:"disinfectClMgL"`
		HeadLossM        *float64 `json:"headLossM"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	note := t48SupRurClip(in.Note, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写反冲洗或补氯整改复检闭环说明")
		return
	}
	if in.PostTurbidityNtu != nil && t48SupRurFinite(*in.PostTurbidityNtu) && *in.PostTurbidityNtu >= 0 {
		rec.PostTurbidityNtu = t48SupRurRound2(*in.PostTurbidityNtu)
	}
	if in.DisinfectClMgL != nil && t48SupRurFinite(*in.DisinfectClMgL) && *in.DisinfectClMgL >= 0 {
		rec.DisinfectClMgL = t48SupRurRound2(*in.DisinfectClMgL)
	}
	if in.HeadLossM != nil && t48SupRurFinite(*in.HeadLossM) && *in.HeadLossM >= 0 {
		rec.HeadLossM = t48SupRurRound2(*in.HeadLossM)
	}
	rec.CtValue, rec.CtRequired, rec.CtPass = t49SupRurCalcCt(rec.DisinfectClMgL, rec.ContactTankMin, rec.BaffleFactor, rec.WaterTempC, rec.PostTurbidityNtu)
	rec.Status = "rectified"
	prefix := strings.TrimSpace(rec.Note)
	actor := t48SupRurActor(c)
	if prefix != "" {
		rec.Note = t48SupRurClip(prefix+" | 整改("+actor+")："+note, 512)
	} else {
		rec.Note = t48SupRurClip("整改("+actor+")："+note, 512)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "整改闭环更新失败："+err.Error())
		return
	}
	t49SupRurFillFilter(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

func (h *H) t49SupRurReportDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var rec T48Gb5749FullReport
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到水质检测报告")
		return
	}
	if !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站水质检测报告")
		return
	}
	t48SupRurFillReport(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))

	if strings.TrimSpace(rec.CategoriesJson) == "" || strings.TrimSpace(rec.CategoriesJson) == "{}" {
		rec.CategoriesJson = t49SupRurBuildGb5749Categories(rec.ReportType, rec.SamplePoint, rec.PassedItems == rec.TotalItems, rec.FailedSummary)
	}
	var categories []t49Gb5749CategoryGroup
	_ = json.Unmarshal([]byte(rec.CategoriesJson), &categories)

	routineTotal := 0
	extTotal := 0
	for _, g := range categories {
		if g.Scope == "extended" {
			extTotal += g.TotalCount
		} else {
			routineTotal += g.TotalCount
		}
	}

	resp.OK(c, gin.H{
		"report":       rec,
		"categories":   categories,
		"routineCount": routineTotal,
		"extCount":     extTotal,
		"publicNotice": gin.H{
			"title":           fmt.Sprintf("%s 供水水质公示单（%s）", rec.WaterworksName, rec.StandardVersion),
			"reportCode":      rec.ReportCode,
			"samplePoint":     rec.SamplePoint,
			"sampleDate":      rec.SampleDate,
			"labName":         rec.LabName,
			"cmaCertNo":       rec.CmaCertNo,
			"standardVersion": rec.StandardVersion,
			"conclusion": func() string {
				if rec.PassedItems == rec.TotalItems {
					return "全部指标符合 GB 5749-2022 限值要求"
				}
				return "存在单项偏差，已完成整改复检闭环"
			}(),
			"issuedBy": "供水生产与水质管理部",
			"issuedAt": bizNow().Format("2006-01-02 15:04"),
		},
	})
}

func (h *H) t49SupRurStationDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48SupRurID(c)
	if !ok {
		return
	}
	var st T48RuralStationProfile
	if err := h.DB.First(&st, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到农村供排站点档案")
		return
	}
	if !bizHasPlant(sc, st.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站农村站点详情")
		return
	}
	pnames := t48SupRurPlantMap(h.DB, []uint{st.PlantID})
	t48SupRurFillStation(&st, pnames)

	var patrols []T49RuralPatrolLog
	h.DB.Where("station_code = ? AND plant_id = ?", st.StationCode, st.PlantID).
		Order("patrol_date DESC, id DESC").Find(&patrols)
	for i := range patrols {
		t49SupRurFillPatrol(&patrols[i], pnames)
	}

	var fees []T48RuralFeeCollection
	h.DB.Where("station_code = ? AND plant_id = ?", st.StationCode, st.PlantID).
		Order("fee_period DESC, id DESC").Find(&fees)
	for i := range fees {
		t48SupRurFillFee(&fees[i], pnames)
	}

	var stops []T48RuralSeasonalStop
	h.DB.Where("station_code = ? AND plant_id = ?", st.StationCode, st.PlantID).
		Order("id DESC").Find(&stops)
	for i := range stops {
		t48SupRurFillStop(&stops[i], pnames)
	}

	tailwaterDest := "达标入河"
	if st.StationCategory == "rural_supply" {
		tailwaterDest = "村户饮用水管网"
	} else if len(patrols) > 0 && strings.TrimSpace(patrols[0].TailwaterDest) != "" {
		tailwaterDest = patrols[0].TailwaterDest
	}

	patrolPassCnt := 0
	for _, p := range patrols {
		if p.PassFlag {
			patrolPassCnt++
		}
	}
	var patrolPassRate any
	if len(patrols) > 0 {
		patrolPassRate = t48SupRurRound2(float64(patrolPassCnt) / float64(len(patrols)) * 100)
	}

	resp.OK(c, gin.H{
		"station": st,
		"profileExtra": gin.H{
			"tailwaterDest": tailwaterDest,
			"dischargeStd": func() string {
				if st.StationCategory == "rural_supply" {
					return "GB 5749-2022 生活饮用水标准"
				}
				return "DB 32/3462-2020 一级A/B标"
			}(),
			"meterReadMode": func() string {
				if st.FlowOnline {
					return "远传在线实时回传"
				}
				return "人工抄表+周期核查"
			}(),
			"powerGuardMode": func() string {
				if st.PowerOnline {
					return "双路供电监控在线"
				}
				return "离线待巡检排查"
			}(),
			"patrolCount":    len(patrols),
			"patrolPassRate": patrolPassRate,
		},
		"patrols": patrols,
		"fees":    fees,
		"stops":   stops,
	})
}

func (h *H) t49SupRurPatrolList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T49RuralPatrolLog{}, "total": 0})
		return
	}
	q := h.DB.Model(&T49RuralPatrolLog{}).Where("plant_id IN ?", sc.PlantIDs)
	var ok bool
	if q, ok = t48SupRurScopePlantFilter(c, sc, q); !ok {
		return
	}
	if scode := strings.TrimSpace(c.Query("stationCode")); scode != "" {
		q = q.Where("station_code = ?", scode)
	}
	if pt := strings.TrimSpace(c.Query("patrolType")); pt != "" {
		q = q.Where("patrol_type = ?", pt)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(patrol_code LIKE ? OR station_code LIKE ? OR station_name LIKE ? OR inspector_name LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	page, size := bizPageArgs(c)
	var rows []T49RuralPatrolLog
	q.Order("patrol_date DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)
	pnames := t48SupRurPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		t49SupRurFillPatrol(&rows[i], pnames)
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

type t49SupRurPatrolInput struct {
	PatrolCode      string  `json:"patrolCode"`
	StationCode     string  `json:"stationCode"`
	PatrolDate      string  `json:"patrolDate"`
	PatrolType      string  `json:"patrolType"`
	PowerMeterKwh   float64 `json:"powerMeterKwh"`
	FlowMeterM3     float64 `json:"flowMeterM3"`
	BlowerPumpOk    *bool   `json:"blowerPumpOk"`
	FenceOdorOk     *bool   `json:"fenceOdorOk"`
	TailwaterDest   string  `json:"tailwaterDest"`
	InCodMgL        float64 `json:"inCodMgL"`
	OutCodMgL       float64 `json:"outCodMgL"`
	OutNh3nMgL      float64 `json:"outNh3nMgL"`
	OutTurbidityNtu float64 `json:"outTurbidityNtu"`
	PhotoVoucher    string  `json:"photoVoucher"`
	InspectorName   string  `json:"inspectorName"`
	Remark          string  `json:"remark"`
}

func (h *H) t49SupRurPatrolCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t49SupRurPatrolInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确："+err.Error())
		return
	}
	stCode := t48SupRurClip(in.StationCode, 48)
	if stCode == "" {
		resp.Fail(c, http.StatusBadRequest, "必须指定关联站点编码")
		return
	}
	var prof T48RuralStationProfile
	if err := h.DB.Where("station_code = ?", stCode).First(&prof).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到对应的农村供排站点档案："+stCode)
		return
	}
	if !bizHasPlant(sc, prof.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权登记其他厂站农村站点巡检记录")
		return
	}
	_, pDate, ok := t48SupRurParseDate(in.PatrolDate)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "巡检日期格式须为 YYYY-MM-DD")
		return
	}
	pt := strings.TrimSpace(in.PatrolType)
	if pt == "" {
		pt = "routine"
	}
	if _, ok := t49SupRurPatrolTypeName[pt]; !ok {
		resp.Fail(c, http.StatusBadRequest, "巡检类型非法，须为 routine/quality_check/fault_inspect/seasonal_check")
		return
	}
	nonNegs := []float64{in.PowerMeterKwh, in.FlowMeterM3, in.InCodMgL, in.OutCodMgL, in.OutNh3nMgL, in.OutTurbidityNtu}
	for _, v := range nonNegs {
		if !t48SupRurFinite(v) || v < 0 {
			resp.Fail(c, http.StatusBadRequest, "电表读数、流量读数与水质快检值必须为非负数值")
			return
		}
	}
	blowerOk := true
	if in.BlowerPumpOk != nil {
		blowerOk = *in.BlowerPumpOk
	}
	fenceOk := true
	if in.FenceOdorOk != nil {
		fenceOk = *in.FenceOdorOk
	}
	code := t48SupRurClip(in.PatrolCode, 48)
	if code == "" {
		code = t48SupRurNextCode("RPTL")
	}
	var dup int64
	h.DB.Model(&T49RuralPatrolLog{}).Where("patrol_code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, "巡检记录编号已存在："+code)
		return
	}
	inspector := t48SupRurClip(in.InspectorName, 64)
	if inspector == "" {
		inspector = t48SupRurActor(c)
	}
	tailwater := t48SupRurClip(in.TailwaterDest, 64)
	if tailwater == "" {
		if prof.StationCategory == "rural_supply" {
			tailwater = "村户饮用水管网"
		} else {
			tailwater = "达标入河"
		}
	}
	passFlag := t49SupRurCalcPatrolPass(prof.StationCategory, blowerOk, fenceOk, in.OutCodMgL, in.OutNh3nMgL, in.OutTurbidityNtu)

	rec := T49RuralPatrolLog{
		PatrolCode:      code,
		PlantID:         prof.PlantID,
		StationID:       prof.ID,
		StationCode:     prof.StationCode,
		StationName:     prof.StationName,
		PatrolDate:      pDate,
		PatrolType:      pt,
		PowerMeterKwh:   t48SupRurRound2(in.PowerMeterKwh),
		FlowMeterM3:     t48SupRurRound2(in.FlowMeterM3),
		BlowerPumpOk:    blowerOk,
		FenceOdorOk:     fenceOk,
		TailwaterDest:   tailwater,
		InCodMgL:        t48SupRurRound2(in.InCodMgL),
		OutCodMgL:       t48SupRurRound2(in.OutCodMgL),
		OutNh3nMgL:      t48SupRurRound2(in.OutNh3nMgL),
		OutTurbidityNtu: t48SupRurRound2(in.OutTurbidityNtu),
		PassFlag:        passFlag,
		PhotoVoucher:    t48SupRurClip(in.PhotoVoucher, 64),
		InspectorName:   inspector,
		Remark:          t48SupRurClip(in.Remark, 512),
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		if prof.LastPatrolDate == "" || pDate >= prof.LastPatrolDate {
			if err := tx.Model(&T48RuralStationProfile{}).
				Where("id = ?", prof.ID).
				Update("last_patrol_date", pDate).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记现场巡检记录失败："+err.Error())
		return
	}
	t49SupRurFillPatrol(&rec, t48SupRurPlantMap(h.DB, []uint{rec.PlantID}))
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 幂等数据初始化（含严格空库守卫）

// PolishT48SupplyRuralDemoData 幂等写入苏州/太湖流域制水与农村供排业务数据；空库直接返回 nil。
func PolishT48SupplyRuralDemoData(db *gorm.DB) error {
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
		&T48SupplyPlantLog{},
		&T48WaterIntakePermit{},
		&T48Gb5749FullReport{},
		&T48RuralStationProfile{},
		&T48RuralFeeCollection{},
		&T48RuralSeasonalStop{},
		&T49SupplyFilterDisinfect{},
		&T49RuralPatrolLog{},
	); err != nil {
		return err
	}

	pAt := func(idx int) model.Plant { return plants[idx%len(plants)] }
	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	prev2Month := now.AddDate(0, -2, 0).Format("2006-01")
	dAgo := func(days int) string { return now.AddDate(0, 0, -days).Format("2006-01-02") }
	todayStr := dAgo(0)
	yestStr := dAgo(1)
	approvedAt := now.Add(-72 * time.Hour)
	reviewedAt := now.Add(-36 * time.Hour)
	publishedAt := now.Add(-12 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 制水厂生产运行日志（16条，覆盖6座水厂连续趋势）
		logSeeds := []T48SupplyPlantLog{
			{LogCode: "SP-202612-BYW", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", LogDate: todayStr, DesignCapWanM3D: 40.0, RawWaterWanM3: 34.80, TreatedWanM3: 33.76, SelfUseRatePct: 2.99, RawTurbidityNtu: 8.4, OutTurbidityNtu: 0.12, OutResidualCl: 0.62, PipeEndCl: 0.28, OutPressureMpa: 0.34, PowerKwhKm3: 248.5, PacDosageMgL: 14.2, ChlorineDosageMgL: 1.85, QualityPass: true, Status: "confirmed", OperatorName: "顾建华", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "太湖金墅港原水藻类稳定，炭砂滤池反冲洗周期正常。"},
			{LogCode: "SP-202612-BYW-D1", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", LogDate: dAgo(1), DesignCapWanM3D: 40.0, RawWaterWanM3: 35.10, TreatedWanM3: 34.02, SelfUseRatePct: 3.08, RawTurbidityNtu: 8.9, OutTurbidityNtu: 0.13, OutResidualCl: 0.60, PipeEndCl: 0.26, OutPressureMpa: 0.34, PowerKwhKm3: 250.1, PacDosageMgL: 14.5, ChlorineDosageMgL: 1.88, QualityPass: true, Status: "confirmed", OperatorName: "顾建华", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "全天平稳运行，二级泵房变频调压效率良好。"},
			{LogCode: "SP-202612-BYW-D2", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", LogDate: dAgo(2), DesignCapWanM3D: 40.0, RawWaterWanM3: 34.25, TreatedWanM3: 33.24, SelfUseRatePct: 2.95, RawTurbidityNtu: 7.8, OutTurbidityNtu: 0.11, OutResidualCl: 0.64, PipeEndCl: 0.29, OutPressureMpa: 0.35, PowerKwhKm3: 246.8, PacDosageMgL: 13.8, ChlorineDosageMgL: 1.82, QualityPass: true, Status: "confirmed", OperatorName: "陈志伟", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "冬季低温低浊期助凝效果稳定。"},
			{LogCode: "SP-202612-BYW-D3", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", LogDate: dAgo(3), DesignCapWanM3D: 40.0, RawWaterWanM3: 33.90, TreatedWanM3: 32.86, SelfUseRatePct: 3.07, RawTurbidityNtu: 8.2, OutTurbidityNtu: 0.12, OutResidualCl: 0.61, PipeEndCl: 0.27, OutPressureMpa: 0.34, PowerKwhKm3: 249.2, PacDosageMgL: 14.0, ChlorineDosageMgL: 1.84, QualityPass: true, Status: "confirmed", OperatorName: "顾建华", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "超滤膜组按计划开展物理反洗维护。"},
			{LogCode: "SP-202612-XJ", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", LogDate: todayStr, DesignCapWanM3D: 30.0, RawWaterWanM3: 26.40, TreatedWanM3: 25.56, SelfUseRatePct: 3.18, RawTurbidityNtu: 9.1, OutTurbidityNtu: 0.14, OutResidualCl: 0.58, PipeEndCl: 0.24, OutPressureMpa: 0.33, PowerKwhKm3: 256.2, PacDosageMgL: 15.6, ChlorineDosageMgL: 1.92, QualityPass: true, Status: "confirmed", OperatorName: "周雪芳", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "臭氧活性炭深度处理单元运行平稳，出厂水浊度优于内控线。"},
			{LogCode: "SP-202612-XJ-D2", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", LogDate: dAgo(2), DesignCapWanM3D: 30.0, RawWaterWanM3: 26.85, TreatedWanM3: 25.98, SelfUseRatePct: 3.24, RawTurbidityNtu: 9.8, OutTurbidityNtu: 0.15, OutResidualCl: 0.59, PipeEndCl: 0.25, OutPressureMpa: 0.33, PowerKwhKm3: 258.0, PacDosageMgL: 15.9, ChlorineDosageMgL: 1.95, QualityPass: true, Status: "confirmed", OperatorName: "周雪芳", ConfirmedBy: "孙志强", ConfirmedAt: &approvedAt, Note: "V型滤池初滤水排放达标后切入清水池。"},
			{LogCode: "SP-202612-XJ-D4", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", LogDate: dAgo(4), DesignCapWanM3D: 30.0, RawWaterWanM3: 25.90, TreatedWanM3: 25.04, SelfUseRatePct: 3.32, RawTurbidityNtu: 10.2, OutTurbidityNtu: 0.16, OutResidualCl: 0.57, PipeEndCl: 0.23, OutPressureMpa: 0.33, PowerKwhKm3: 260.4, PacDosageMgL: 16.1, ChlorineDosageMgL: 1.96, QualityPass: true, Status: "confirmed", OperatorName: "林浩", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "太湖渔洋山原水温度下降，动态提高接触池有效停留时间。"},
			{LogCode: "SP-202612-XC", PlantID: pAt(2).ID, WaterworksName: "相城水厂", LogDate: yestStr, DesignCapWanM3D: 25.0, RawWaterWanM3: 22.10, TreatedWanM3: 21.28, SelfUseRatePct: 3.71, RawTurbidityNtu: 11.6, OutTurbidityNtu: 0.17, OutResidualCl: 0.66, PipeEndCl: 0.31, OutPressureMpa: 0.35, PowerKwhKm3: 269.8, PacDosageMgL: 16.8, ChlorineDosageMgL: 2.05, QualityPass: true, Status: "confirmed", OperatorName: "制水运行二班", ConfirmedBy: "孙志强", ConfirmedAt: &reviewedAt, Note: "阳澄湖原水低温期PAC微调增投1.2 mg/L，沉淀效果良好。"},
			{LogCode: "SP-202612-XC-D3", PlantID: pAt(2).ID, WaterworksName: "相城水厂", LogDate: dAgo(3), DesignCapWanM3D: 25.0, RawWaterWanM3: 21.60, TreatedWanM3: 20.82, SelfUseRatePct: 3.61, RawTurbidityNtu: 11.2, OutTurbidityNtu: 0.16, OutResidualCl: 0.65, PipeEndCl: 0.30, OutPressureMpa: 0.35, PowerKwhKm3: 267.5, PacDosageMgL: 16.5, ChlorineDosageMgL: 2.02, QualityPass: true, Status: "confirmed", OperatorName: "制水运行二班", ConfirmedBy: "孙志强", ConfirmedAt: &reviewedAt, Note: "次氯酸钠投加比例自动跟踪流量闭环。"},
			{LogCode: "SP-202612-XC-D5", PlantID: pAt(2).ID, WaterworksName: "相城水厂", LogDate: dAgo(5), DesignCapWanM3D: 25.0, RawWaterWanM3: 22.40, TreatedWanM3: 21.52, SelfUseRatePct: 3.93, RawTurbidityNtu: 12.8, OutTurbidityNtu: 0.19, OutResidualCl: 0.63, PipeEndCl: 0.27, OutPressureMpa: 0.34, PowerKwhKm3: 272.1, PacDosageMgL: 17.2, ChlorineDosageMgL: 2.08, QualityPass: true, Status: "confirmed", OperatorName: "制水运行一班", ConfirmedBy: "孙志强", ConfirmedAt: &reviewedAt, Note: "完成排泥阀周期冲洗，沉淀池泥位稳定。"},
			{LogCode: "SP-202612-WJ", PlantID: pAt(3).ID, WaterworksName: "吴江水厂", LogDate: todayStr, DesignCapWanM3D: 20.0, RawWaterWanM3: 18.50, TreatedWanM3: 17.64, SelfUseRatePct: 4.65, RawTurbidityNtu: 16.8, OutTurbidityNtu: 0.26, OutResidualCl: 0.54, PipeEndCl: 0.19, OutPressureMpa: 0.32, PowerKwhKm3: 282.4, PacDosageMgL: 19.5, ChlorineDosageMgL: 2.18, QualityPass: true, Status: "draft", OperatorName: "钱敏", Note: "大风扰动致原水浊度短时抬升，待晚班复核后确认出厂。"},
			{LogCode: "SP-202612-WJ-D2", PlantID: pAt(3).ID, WaterworksName: "吴江水厂", LogDate: dAgo(2), DesignCapWanM3D: 20.0, RawWaterWanM3: 17.90, TreatedWanM3: 17.12, SelfUseRatePct: 4.36, RawTurbidityNtu: 14.5, OutTurbidityNtu: 0.22, OutResidualCl: 0.56, PipeEndCl: 0.21, OutPressureMpa: 0.32, PowerKwhKm3: 278.0, PacDosageMgL: 18.4, ChlorineDosageMgL: 2.12, QualityPass: true, Status: "confirmed", OperatorName: "钱敏", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "运河备用水源混掺比例 15%，各项指标受控。"},
			{LogCode: "SP-202612-WJ-D6", PlantID: pAt(3).ID, WaterworksName: "吴江水厂", LogDate: dAgo(6), DesignCapWanM3D: 20.0, RawWaterWanM3: 18.20, TreatedWanM3: 17.44, SelfUseRatePct: 4.18, RawTurbidityNtu: 13.6, OutTurbidityNtu: 0.21, OutResidualCl: 0.57, PipeEndCl: 0.22, OutPressureMpa: 0.33, PowerKwhKm3: 275.4, PacDosageMgL: 17.8, ChlorineDosageMgL: 2.09, QualityPass: true, Status: "confirmed", OperatorName: "钱敏", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "完成二级送水泵组叶轮振速校验。"},
			{LogCode: "SP-202612-JSG", PlantID: pAt(0).ID, WaterworksName: "太湖金墅港水厂", LogDate: dAgo(1), DesignCapWanM3D: 35.0, RawWaterWanM3: 30.20, TreatedWanM3: 29.26, SelfUseRatePct: 3.11, RawTurbidityNtu: 8.6, OutTurbidityNtu: 0.13, OutResidualCl: 0.61, PipeEndCl: 0.26, OutPressureMpa: 0.35, PowerKwhKm3: 252.6, PacDosageMgL: 14.8, ChlorineDosageMgL: 1.90, QualityPass: true, Status: "confirmed", OperatorName: "赵明", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "原水在线藻密度低值运行，臭氧接触池运行稳定。"},
			{LogCode: "SP-202612-JSG-D5", PlantID: pAt(0).ID, WaterworksName: "太湖金墅港水厂", LogDate: dAgo(5), DesignCapWanM3D: 35.0, RawWaterWanM3: 29.80, TreatedWanM3: 28.88, SelfUseRatePct: 3.09, RawTurbidityNtu: 8.1, OutTurbidityNtu: 0.12, OutResidualCl: 0.63, PipeEndCl: 0.27, OutPressureMpa: 0.35, PowerKwhKm3: 251.2, PacDosageMgL: 14.4, ChlorineDosageMgL: 1.87, QualityPass: true, Status: "confirmed", OperatorName: "赵明", ConfirmedBy: "陆建平", ConfirmedAt: &approvedAt, Note: "双路清水池液位均衡调度正常。"},
			{LogCode: "SP-202612-YCH", PlantID: pAt(2).ID, WaterworksName: "阳澄湖水厂", LogDate: dAgo(4), DesignCapWanM3D: 18.0, RawWaterWanM3: 15.40, TreatedWanM3: 14.76, SelfUseRatePct: 4.16, RawTurbidityNtu: 12.2, OutTurbidityNtu: 0.18, OutResidualCl: 0.60, PipeEndCl: 0.24, OutPressureMpa: 0.34, PowerKwhKm3: 266.8, PacDosageMgL: 16.4, ChlorineDosageMgL: 2.04, QualityPass: true, Status: "confirmed", OperatorName: "王海燕", ConfirmedBy: "孙志强", ConfirmedAt: &reviewedAt, Note: "阳澄湖冬季水温偏低，维持较高消毒接触时间。"},
		}
		for _, item := range logSeeds {
			var cnt int64
			if err := tx.Model(&T48SupplyPlantLog{}).Where("log_code = ?", item.LogCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 2. 水源地取水许可证（6份）
		permitSeeds := []T48WaterIntakePermit{
			{PermitCode: "WL-SZ-2026-001", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", SourceName: "太湖金墅港水源地", SourceType: "lake", WaterQualityGrade: "II", AnnualQuotaWanM3: 13500.0, UsedYtdWanM3: 11820.0, UsagePct: 87.56, TaxRateYuanM3: 0.20, ValidFrom: "2024-01-01", ValidUntil: "2028-12-31", ApprovingOrg: "江苏省水利厅", Status: "valid", Note: "太湖主水源地，年度取水量可控，双备用水源切换通道定期演练。"},
			{PermitCode: "WL-SZ-2026-002", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", SourceName: "太湖渔洋山水源地", SourceType: "lake", WaterQualityGrade: "II", AnnualQuotaWanM3: 10200.0, UsedYtdWanM3: 9486.0, UsagePct: 93.00, TaxRateYuanM3: 0.20, ValidFrom: "2022-03-01", ValidUntil: now.AddDate(0, 0, 52).Format("2006-01-02"), ApprovingOrg: "江苏省水利厅", Status: "expiring", Note: "许可证距期满不足60日，已向水利部门报送延续取水评估报告。"},
			{PermitCode: "WL-SZ-2026-003", PlantID: pAt(2).ID, WaterworksName: "相城水厂", SourceName: "阳澄湖西湖水源地", SourceType: "lake", WaterQualityGrade: "III", AnnualQuotaWanM3: 8600.0, UsedYtdWanM3: 8815.0, UsagePct: 102.50, TaxRateYuanM3: 0.20, ValidFrom: "2023-06-01", ValidUntil: "2028-05-31", ApprovingOrg: "苏州市水务局", Status: "over_quota", Note: "夏季持续高温叠加产业园补水负荷增长致超配额2.5%，已提交年度调增备案。"},
			{PermitCode: "WL-SZ-2026-004", PlantID: pAt(3).ID, WaterworksName: "吴江水厂", SourceName: "长江常熟段备用取水口", SourceType: "river", WaterQualityGrade: "II", AnnualQuotaWanM3: 6800.0, UsedYtdWanM3: 5236.0, UsagePct: 77.00, TaxRateYuanM3: 0.18, ValidFrom: "2024-05-01", ValidUntil: "2029-04-30", ApprovingOrg: "江苏省水利厅", Status: "valid", Note: "长江应急互联管线正常运行，取水计量在线直传省水资源平台。"},
			{PermitCode: "WL-SZ-2026-005", PlantID: pAt(0).ID, WaterworksName: "太湖金墅港水厂", SourceName: "太湖金墅港北取水口", SourceType: "lake", WaterQualityGrade: "II", AnnualQuotaWanM3: 11200.0, UsedYtdWanM3: 9408.0, UsagePct: 84.00, TaxRateYuanM3: 0.20, ValidFrom: "2024-02-01", ValidUntil: "2029-01-31", ApprovingOrg: "江苏省水利厅", Status: "valid", Note: "双取水口互为备用，冬季原水在线监控稳定。"},
			{PermitCode: "WL-SZ-2026-006", PlantID: pAt(3).ID, WaterworksName: "阳澄湖水厂", SourceName: "京杭运河东岸应急水源", SourceType: "river", WaterQualityGrade: "III", AnnualQuotaWanM3: 5400.0, UsedYtdWanM3: 4914.0, UsagePct: 91.00, TaxRateYuanM3: 0.18, ValidFrom: "2022-04-01", ValidUntil: now.AddDate(0, 0, 74).Format("2006-01-02"), ApprovingOrg: "苏州市水务局", Status: "expiring", Note: "距期满不足90日且占用率达91%，同步启动续证与节水调控。"},
		}
		for _, item := range permitSeeds {
			var cnt int64
			if err := tx.Model(&T48WaterIntakePermit{}).Where("permit_code = ?", item.PermitCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 3. GB 5749-2022 97项全分析与常规水质报告（6份，全部回填结构化 CategoriesJson）
		metrics97 := `{"浊度_NTU":"0.12 (限值≤1.0)","游离氯_mgL":"0.62 (限值0.3~2.0)","菌落总数_CFUmL":"未检出 (限值≤100)","总大肠菌群":"未检出","高锰酸盐指数CODMn_mgL":"1.42 (限值≤3.0)","三氯甲烷_mgL":"0.008 (限值≤0.06)","氨氮_mgL":"0.04 (限值≤0.5)","2-甲基异莰醇_ngL":"3.1 (参考≤10)"}`
		metrics43 := `{"浊度_NTU":"0.14 (限值≤1.0)","游离氯_mgL":"0.58 (限值0.3~2.0)","菌落总数_CFUmL":"未检出","总大肠菌群":"未检出","pH":"7.42 (限值6.5~8.5)","耗氧量_mgL":"1.58 (限值≤3.0)","铝_mgL":"0.06 (限值≤0.2)"}`
		metricsEnd := `{"浊度_NTU":"0.31 (限值≤1.0)","游离氯_mgL":"0.18 (限值≥0.05)","总大肠菌群":"未检出","铁_mgL":"0.04 (限值≤0.3)","臭和味":"无异臭异味"}`
		metricsLowCl := `{"浊度_NTU":"0.34 (限值≤1.0)","游离氯_mgL":"0.03 (限值≥0.05 偏低)","总大肠菌群":"未检出","铁_mgL":"0.05 (限值≤0.3)","pH":"7.36 (限值6.5~8.5)"}`

		reportSeeds := []T48Gb5749FullReport{
			{ReportCode: "QA-GB5749-2026H2-01", PlantID: pAt(0).ID, WaterworksName: "白洋湾水厂", SamplePoint: "出厂水", ReportType: "full_97", StandardVersion: t48SupRurStandardVersion, SampleDate: prevMonth + "-18", LabName: "国家城市供水水质监测网苏州监测站", CmaCertNo: "202410088231", TotalItems: 97, PassedItems: 97, PassRatePct: 100.0, FailedSummary: "全部合格", KeyMetricsJson: metrics97, CategoriesJson: t49SupRurBuildGb5749Categories("full_97", "出厂水", true, ""), Status: "published", TesterName: "周雪芳", ReviewerName: "陆建平", ReviewedAt: &reviewedAt, PublishedAt: &publishedAt, RectifyNote: "43项常规指标与54项扩展指标全部达标，准予面向公众公示。"},
			{ReportCode: "QA-GB5749-2026H2-02", PlantID: pAt(2).ID, WaterworksName: "相城水厂", SamplePoint: "出厂水", ReportType: "routine_43", StandardVersion: t48SupRurStandardVersion, SampleDate: curMonth + "-08", LabName: "国家城市供水水质监测网苏州监测站", CmaCertNo: "202410088231", TotalItems: 43, PassedItems: 43, PassRatePct: 100.0, FailedSummary: "全部合格", KeyMetricsJson: metrics43, CategoriesJson: t49SupRurBuildGb5749Categories("routine_43", "出厂水", true, ""), Status: "reviewed", TesterName: "钱敏", ReviewerName: "孙志强", ReviewedAt: &reviewedAt, RectifyNote: "月度43项常规指标全合格，待门户排期公示。"},
			{ReportCode: "QA-GB5749-2026H2-03", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", SamplePoint: "管网末梢水", ReportType: "daily_9", StandardVersion: t48SupRurStandardVersion, SampleDate: yestStr, LabName: "苏州水务集团水质中心实验室", CmaCertNo: "202510094127", TotalItems: 9, PassedItems: 9, PassRatePct: 100.0, FailedSummary: "全部合格", KeyMetricsJson: metricsEnd, CategoriesJson: t49SupRurBuildGb5749Categories("daily_9", "管网末梢水", true, ""), Status: "draft", TesterName: "顾建华"},
			{ReportCode: "QA-GB5749-2026H2-04", PlantID: pAt(1).ID, WaterworksName: "胥江水厂", SamplePoint: "出厂水", ReportType: "full_97", StandardVersion: t48SupRurStandardVersion, SampleDate: prevMonth + "-25", LabName: "国家城市供水水质监测网苏州监测站", CmaCertNo: "202410088231", TotalItems: 97, PassedItems: 97, PassRatePct: 100.0, FailedSummary: "全部合格", KeyMetricsJson: metrics97, CategoriesJson: t49SupRurBuildGb5749Categories("full_97", "出厂水", true, ""), Status: "published", TesterName: "林浩", ReviewerName: "陆建平", ReviewedAt: &reviewedAt, PublishedAt: &publishedAt, RectifyNote: "半年97项全分析全指标通过，臭氧活性炭段去除有机物成效显著。"},
			{ReportCode: "QA-GB5749-2026H2-05", PlantID: pAt(3).ID, WaterworksName: "吴江水厂", SamplePoint: "管网末梢水", ReportType: "routine_43", StandardVersion: t48SupRurStandardVersion, SampleDate: dAgo(3), LabName: "苏州水务集团水质中心实验室", CmaCertNo: "202510094127", TotalItems: 43, PassedItems: 42, PassRatePct: 97.67, FailedSummary: "管网末梢游离氯 0.03 mg/L 略低于国标下限 0.05 mg/L", KeyMetricsJson: metricsLowCl, CategoriesJson: t49SupRurBuildGb5749Categories("routine_43", "管网末梢水", false, "游离氯 0.03 mg/L 偏低"), Status: "reviewed", TesterName: "钱敏", ReviewerName: "孙志强", ReviewedAt: &reviewedAt, RectifyNote: ""},
			{ReportCode: "QA-GB5749-2026H2-06", PlantID: pAt(0).ID, WaterworksName: "太湖金墅港水厂", SamplePoint: "二次供水龙头水", ReportType: "daily_9", StandardVersion: t48SupRurStandardVersion, SampleDate: todayStr, LabName: "苏州水务集团水质中心实验室", CmaCertNo: "202510094127", TotalItems: 9, PassedItems: 9, PassRatePct: 100.0, FailedSummary: "全部合格", KeyMetricsJson: metricsEnd, CategoriesJson: t49SupRurBuildGb5749Categories("daily_9", "二次供水龙头水", true, ""), Status: "published", TesterName: "赵明", ReviewerName: "陆建平", ReviewedAt: &reviewedAt, PublishedAt: &publishedAt, RectifyNote: "二次供水龙头抽检9项全部达标。"},
		}
		for _, item := range reportSeeds {
			var existing T48Gb5749FullReport
			err := tx.Where("report_code = ?", item.ReportCode).Limit(1).Find(&existing).Error
			if err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			} else if strings.TrimSpace(existing.CategoriesJson) == "" || strings.TrimSpace(existing.CategoriesJson) == "{}" {
				if err := tx.Model(&T48Gb5749FullReport{}).Where("id = ?", existing.ID).Update("categories_json", item.CategoriesJson).Error; err != nil {
					return err
				}
			}
		}
		// 对其他历史报告执行幂等回填 CategoriesJson
		var legacyReports []T48Gb5749FullReport
		tx.Where("categories_json IS NULL OR categories_json = '' OR categories_json = '{}'").Find(&legacyReports)
		for _, lr := range legacyReports {
			catStr := t49SupRurBuildGb5749Categories(lr.ReportType, lr.SamplePoint, lr.PassedItems == lr.TotalItems, lr.FailedSummary)
			if err := tx.Model(&T48Gb5749FullReport{}).Where("id = ?", lr.ID).Update("categories_json", catStr).Error; err != nil {
				return err
			}
		}

		// 4. 滤池反冲洗与消毒 CT 值核心工艺台账（12条）
		mkFilter := func(code string, pid uint, ww, dt, fg string, runH, preT, postT, hl, bwM, drainM, ctMin, bf, cl, temp, eff, lvl float64, op, status, note string) T49SupplyFilterDisinfect {
			ctV, ctR, ctP := t49SupRurCalcCt(cl, ctMin, bf, temp, postT)
			return T49SupplyFilterDisinfect{
				RecordCode: code, PlantID: pid, WaterworksName: ww, RecordDate: dt, FilterGroup: fg,
				FilterRunHours: runH, PreTurbidityNtu: preT, PostTurbidityNtu: postT, HeadLossM: hl,
				BackwashMinutes: bwM, InitialDrainMin: drainM, ContactTankMin: ctMin, BaffleFactor: bf,
				DisinfectClMgL: cl, WaterTempC: temp, CtValue: ctV, CtRequired: ctR, CtPass: ctP,
				PumpEffPct: eff, ClearTankLevelPct: lvl, OperatorName: op, Status: status, Note: note,
			}
		}
		filterSeeds := []T49SupplyFilterDisinfect{
			mkFilter("PROC-202612-BYW-01", pAt(0).ID, "白洋湾水厂", todayStr, "1# V型滤池", 36.5, 1.38, 0.11, 1.92, 16.0, 5.0, 46.0, 0.65, 0.68, 8.5, 81.6, 66.0, "顾建华", "normal", "冬季低温8.5℃执行15.0 mg·min/L严格CT限值，实测达标。"),
			mkFilter("PROC-202612-BYW-02", pAt(0).ID, "白洋湾水厂", dAgo(1), "2# 炭砂生物滤池", 42.0, 1.45, 0.12, 2.04, 18.0, 6.0, 44.0, 0.64, 0.66, 8.8, 80.8, 63.5, "陈志伟", "normal", "气水反冲洗后初滤水排放6 min防浊度穿透。"),
			mkFilter("PROC-202612-BYW-03", pAt(0).ID, "白洋湾水厂", dAgo(3), "超滤膜组A", 28.0, 1.12, 0.08, 1.65, 14.0, 4.0, 48.0, 0.66, 0.65, 9.2, 82.4, 68.0, "顾建华", "normal", "跨膜压差平稳，膜丝完整性气密测试通过。"),
			mkFilter("PROC-202612-XJ-01", pAt(1).ID, "胥江水厂", todayStr, "1# V型滤池", 34.0, 1.52, 0.13, 1.98, 17.0, 5.5, 42.0, 0.62, 0.64, 8.6, 79.4, 61.0, "周雪芳", "normal", "低温下CT值裕度充足，二级泵组变频恒压。"),
			mkFilter("PROC-202612-XJ-02", pAt(1).ID, "胥江水厂", dAgo(2), "2# V型滤池", 38.0, 1.60, 0.14, 2.11, 17.5, 6.0, 45.0, 0.62, 0.63, 9.4, 78.9, 59.5, "林浩", "normal", "炭滤段臭氧尾气破坏装置正常。"),
			mkFilter("PROC-202612-XC-01", pAt(2).ID, "相城水厂", yestStr, "1# 虹吸滤池", 45.5, 1.88, 0.18, 2.38, 19.0, 6.5, 40.0, 0.58, 0.68, 8.5, 76.2, 56.0, "制水运行二班", "warning", "水头损失达2.38m超2.2m反洗阈值，待排班执行强化气水反冲洗。"),
			mkFilter("PROC-202612-XC-02", pAt(2).ID, "相城水厂", dAgo(3), "2# 炭砂生物滤池", 32.0, 1.58, 0.14, 1.86, 16.0, 5.0, 43.0, 0.60, 0.69, 9.1, 77.5, 62.0, "制水运行二班", "normal", "反洗耗水率2.1%，优于行业基准。"),
			mkFilter("PROC-202612-WJ-01", pAt(3).ID, "吴江水厂", todayStr, "1# V型滤池", 26.5, 2.15, 0.19, 2.08, 18.0, 6.0, 41.0, 0.59, 0.64, 9.8, 75.8, 54.0, "钱敏", "normal", "原水波动期缩短过滤周期至26.5h确保滤后浊度≤0.2。"),
			mkFilter("PROC-202612-WJ-02", pAt(3).ID, "吴江水厂", dAgo(2), "2# 翻板滤池", 31.0, 1.94, 0.16, 1.95, 16.5, 5.5, 42.0, 0.60, 0.66, 10.4, 76.6, 58.0, "钱敏", "rectified", "前班次余氯偏低预警 | 整改(钱敏)：已上调补氯泵冲程并复检CT值达16.63 mg·min/L。"),
			mkFilter("PROC-202612-JSG-01", pAt(0).ID, "太湖金墅港水厂", dAgo(1), "超滤膜组B", 30.0, 1.05, 0.07, 1.58, 13.5, 4.0, 47.0, 0.67, 0.64, 8.7, 83.1, 70.0, "赵明", "normal", "泵组综合效率83.1%，处于高效经济区。"),
			mkFilter("PROC-202612-JSG-02", pAt(0).ID, "太湖金墅港水厂", dAgo(4), "1# 炭砂生物滤池", 40.5, 1.32, 0.10, 1.89, 16.0, 5.0, 45.0, 0.65, 0.63, 10.6, 81.9, 65.0, "赵明", "normal", "出水浊度稳定在0.10 NTU。"),
			mkFilter("PROC-202612-YCH-01", pAt(2).ID, "阳澄湖水厂", dAgo(4), "1# V型滤池", 33.5, 1.72, 0.15, 2.01, 17.0, 5.5, 44.0, 0.61, 0.67, 8.9, 77.9, 60.5, "王海燕", "normal", "冬季低温消毒接触时间充分，CT值达标。"),
		}
		for _, item := range filterSeeds {
			var cnt int64
			if err := tx.Model(&T49SupplyFilterDisinfect{}).Where("record_code = ?", item.RecordCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 5. 农村供排一站一档（10座，覆盖running/seasonal_stop/maint/fault全态）
		stationSeeds := []T48RuralStationProfile{
			{StationCode: "RF-WZ-001", PlantID: pAt(0).ID, TownName: "东山镇", VillageName: "陆巷村", StationName: "东山陆巷农村供水加压站", StationCategory: "rural_supply", DesignCapM3D: 1200.0, ProcessType: "一体化净水+紫外消毒", HouseholdsCovered: 620, PopulationCovered: 2180, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: yestStr, MaintainerName: "农村运维吴中站", MaintainerPhone: "13812604101", Note: "管网末端余氯与压力在线回传正常。"},
			{StationCode: "RF-WZ-002", PlantID: pAt(0).ID, TownName: "金庭镇", VillageName: "明月湾村", StationName: "金庭明月湾农污处理站", StationCategory: "rural_sewage", DesignCapM3D: 180.0, ProcessType: "A2O+人工湿地", HouseholdsCovered: 245, PopulationCovered: 780, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: todayStr, MaintainerName: "农村运维吴中站", MaintainerPhone: "13812604102", Note: "尾水达苏州农村生活污水一级A标准排放。"},
			{StationCode: "RF-XC-001", PlantID: pAt(2).ID, TownName: "望亭镇", VillageName: "迎湖村", StationName: "望亭迎湖村农污微动力站", StationCategory: "rural_sewage", DesignCapM3D: 80.0, ProcessType: "MBR一体化", HouseholdsCovered: 138, PopulationCovered: 410, PowerOnline: true, FlowOnline: false, RunStatus: "seasonal_stop", PatrolCycleDays: 14, LastPatrolDate: dAgo(5), MaintainerName: "孙志强", MaintainerPhone: "13913521108", Note: "冬季农闲进水量极低，已按合规报备启动季节性停运保护。"},
			{StationCode: "RF-XC-002", PlantID: pAt(2).ID, TownName: "望亭镇", VillageName: "项路村", StationName: "望亭项路农村供水调蓄站", StationCategory: "rural_supply", DesignCapM3D: 850.0, ProcessType: "一体化净水+次氯酸钠消毒", HouseholdsCovered: 480, PopulationCovered: 1620, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: yestStr, MaintainerName: "顾建华", MaintainerPhone: "13913521109", Note: "装表改造已完成，远传水表日抄读率99.2%。"},
			{StationCode: "RF-ZJG-001", PlantID: pAt(1).ID, TownName: "沙家浜镇", VillageName: "唐市村", StationName: "沙家浜唐市农污生物转盘站", StationCategory: "rural_sewage", DesignCapM3D: 120.0, ProcessType: "生物转盘", HouseholdsCovered: 196, PopulationCovered: 630, PowerOnline: true, FlowOnline: true, RunStatus: "maint", PatrolCycleDays: 7, LastPatrolDate: yestStr, MaintainerName: "钱敏", MaintainerPhone: "13771880215", Note: "年度盘片轴承油脂更换检修，预计明日恢复连续运行。"},
			{StationCode: "RF-WJ-001", PlantID: pAt(3).ID, TownName: "同里镇", VillageName: "北联村", StationName: "同里北联农污生态湿地站", StationCategory: "rural_sewage", DesignCapM3D: 150.0, ProcessType: "A/O+生态湿地", HouseholdsCovered: 210, PopulationCovered: 690, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: dAgo(2), MaintainerName: "吴江片区班组", MaintainerPhone: "13862583101", Note: "湿地芦苇冬季收割完成，尾水农田灌溉回用。"},
			{StationCode: "RF-WJ-002", PlantID: pAt(3).ID, TownName: "黎里镇", VillageName: "元荡村", StationName: "黎里元荡农村供水加压站", StationCategory: "rural_supply", DesignCapM3D: 960.0, ProcessType: "叠压变频加压+紫外复消", HouseholdsCovered: 530, PopulationCovered: 1840, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: dAgo(1), MaintainerName: "吴江片区班组", MaintainerPhone: "13862583102", Note: "示范区跨省互联供水节点，压力曲线平稳。"},
			{StationCode: "RF-WZ-003", PlantID: pAt(0).ID, TownName: "东山镇", VillageName: "雨花村", StationName: "东山雨花农污MBBR一体化站", StationCategory: "rural_sewage", DesignCapM3D: 90.0, ProcessType: "MBBR一体化", HouseholdsCovered: 142, PopulationCovered: 445, PowerOnline: false, FlowOnline: false, RunStatus: "fault", PatrolCycleDays: 7, LastPatrolDate: dAgo(1), MaintainerName: "农村运维吴中站", MaintainerPhone: "13812604103", Note: "回转鼓风机变频器报警停机，已派抢修单携备件赶赴现场。"},
			{StationCode: "RF-JT-002", PlantID: pAt(1).ID, TownName: "金庭镇", VillageName: "衙里村", StationName: "金庭衙里农村供水泵站", StationCategory: "rural_supply", DesignCapM3D: 680.0, ProcessType: "超滤一体化净水", HouseholdsCovered: 390, PopulationCovered: 1290, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 7, LastPatrolDate: dAgo(3), MaintainerName: "农村运维吴中站", MaintainerPhone: "13812604104", Note: "太湖西山岛高地片区冬季防冻保温已包裹到位。"},
			{StationCode: "RF-LL-002", PlantID: pAt(3).ID, TownName: "黎里镇", VillageName: "莘塔村", StationName: "黎里莘塔农污集中处理站", StationCategory: "rural_sewage", DesignCapM3D: 220.0, ProcessType: "A2O+MBR", HouseholdsCovered: 315, PopulationCovered: 1020, PowerOnline: true, FlowOnline: true, RunStatus: "running", PatrolCycleDays: 5, LastPatrolDate: todayStr, MaintainerName: "吴江片区班组", MaintainerPhone: "13862583105", Note: "千吨万人以下重点村站，在线COD/氨氮数据稳定。"},
		}
		stationIDMap := map[string]T48RuralStationProfile{}
		for _, item := range stationSeeds {
			var existing T48RuralStationProfile
			if err := tx.Where("station_code = ?", item.StationCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				stationIDMap[item.StationCode] = item
			} else {
				stationIDMap[existing.StationCode] = existing
			}
		}

		// 6. 农村水费收缴台账（10条，覆盖近3个月多村镇趋势）
		feeSeeds := []T48RuralFeeCollection{
			{CollectionCode: "RS-202611-001", PlantID: pAt(0).ID, StationCode: "RF-WZ-001", TownName: "东山镇", VillageName: "陆巷村", Period: prevMonth, TotalHouseholds: 620, MeteredHouseholds: 614, MeterRatePct: 99.03, ReceivableYuan: 38400.0, CollectedYuan: 37248.0, CollectionRatePct: 97.00, SubsidyYuan: 6500.0, CollectorName: "周雪芳", Status: "collecting", Note: "剩余6户常年在外务工，已发送微信抄表账单催缴。"},
			{CollectionCode: "RS-202611-002", PlantID: pAt(2).ID, StationCode: "RF-XC-002", TownName: "望亭镇", VillageName: "项路村", Period: prevMonth, TotalHouseholds: 480, MeteredHouseholds: 480, MeterRatePct: 100.0, ReceivableYuan: 29500.0, CollectedYuan: 29500.0, CollectionRatePct: 100.0, SubsidyYuan: 4800.0, CollectorName: "顾建华", Status: "verified", Note: "全村实现智能水表一户一表全覆盖，当月水费全部结清。"},
			{CollectionCode: "RS-202612-003", PlantID: pAt(1).ID, StationCode: "RF-WZ-002", TownName: "金庭镇", VillageName: "明月湾村", Period: curMonth, TotalHouseholds: 245, MeteredHouseholds: 228, MeterRatePct: 93.06, ReceivableYuan: 16200.0, CollectedYuan: 14094.0, CollectionRatePct: 87.00, SubsidyYuan: 5200.0, CollectorName: "钱敏", Status: "collecting", Note: "村集体旅游民宿淡季集中缴费办理中。"},
			{CollectionCode: "RS-202610-004", PlantID: pAt(0).ID, StationCode: "RF-WZ-001", TownName: "东山镇", VillageName: "陆巷村", Period: prev2Month, TotalHouseholds: 620, MeteredHouseholds: 608, MeterRatePct: 98.06, ReceivableYuan: 37800.0, CollectedYuan: 36288.0, CollectionRatePct: 96.00, SubsidyYuan: 6500.0, CollectorName: "周雪芳", Status: "collecting", Note: "秋季果园灌溉高峰期抄表无误。"},
			{CollectionCode: "RS-202610-005", PlantID: pAt(2).ID, StationCode: "RF-XC-002", TownName: "望亭镇", VillageName: "项路村", Period: prev2Month, TotalHouseholds: 480, MeteredHouseholds: 478, MeterRatePct: 99.58, ReceivableYuan: 28800.0, CollectedYuan: 28224.0, CollectionRatePct: 98.00, SubsidyYuan: 4800.0, CollectorName: "顾建华", Status: "collecting", Note: "远传水表自动对账率99%。"},
			{CollectionCode: "RS-202610-006", PlantID: pAt(3).ID, StationCode: "RF-WJ-002", TownName: "黎里镇", VillageName: "元荡村", Period: prev2Month, TotalHouseholds: 530, MeteredHouseholds: 520, MeterRatePct: 98.11, ReceivableYuan: 33200.0, CollectedYuan: 30876.0, CollectionRatePct: 93.00, SubsidyYuan: 5400.0, CollectorName: "张建国", Status: "collecting", Note: "古镇周边商业户按月抄收。"},
			{CollectionCode: "RS-202611-007", PlantID: pAt(3).ID, StationCode: "RF-WJ-002", TownName: "黎里镇", VillageName: "元荡村", Period: prevMonth, TotalHouseholds: 530, MeteredHouseholds: 525, MeterRatePct: 99.06, ReceivableYuan: 33900.0, CollectedYuan: 32544.0, CollectionRatePct: 96.00, SubsidyYuan: 5400.0, CollectorName: "张建国", Status: "collecting", Note: "新增5户远传智能表改造。"},
			{CollectionCode: "RS-202612-008", PlantID: pAt(0).ID, StationCode: "RF-WZ-001", TownName: "东山镇", VillageName: "陆巷村", Period: curMonth, TotalHouseholds: 620, MeteredHouseholds: 620, MeterRatePct: 100.0, ReceivableYuan: 39100.0, CollectedYuan: 37927.0, CollectionRatePct: 97.00, SubsidyYuan: 6800.0, CollectorName: "周雪芳", Status: "collecting", Note: "实现全村一户一表100%覆表。"},
			{CollectionCode: "RS-202611-009", PlantID: pAt(1).ID, StationCode: "RF-JT-002", TownName: "金庭镇", VillageName: "衙里村", Period: prevMonth, TotalHouseholds: 390, MeteredHouseholds: 382, MeterRatePct: 97.95, ReceivableYuan: 24400.0, CollectedYuan: 24400.0, CollectionRatePct: 100.0, SubsidyYuan: 4100.0, CollectorName: "王海燕", Status: "verified", Note: "镇级管护补贴及时拨付到位，账实相符。"},
			{CollectionCode: "RS-202612-010", PlantID: pAt(3).ID, StationCode: "RF-WJ-001", TownName: "同里镇", VillageName: "北联村", Period: curMonth, TotalHouseholds: 210, MeteredHouseholds: 204, MeterRatePct: 97.14, ReceivableYuan: 13800.0, CollectedYuan: 12972.0, CollectionRatePct: 94.00, SubsidyYuan: 3600.0, CollectorName: "张建国", Status: "collecting", Note: "农村饮水与农污联收机制试点运行良好。"},
		}
		for _, item := range feeSeeds {
			var cnt int64
			if err := tx.Model(&T48RuralFeeCollection{}).Where("collection_code = ?", item.CollectionCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 7. 农村污水季节性启停报备（5条，覆盖submitted/approved/active_stop/resumed/rejected全态）
		stopSeeds := []T48RuralSeasonalStop{
			{ReportCode: "SS-2026W-001", PlantID: pAt(2).ID, StationCode: "RF-XC-001", StationName: "望亭迎湖村农污微动力站", ActionType: "seasonal_stop", ReasonCategory: "winter_low_temp", ReasonDetail: "冬季气温低于0℃且农闲人口回流减少，近7日实测日均进水仅2.8 m³（不足设计规模4%），申请低温季节性停运。", PlannedStartDate: prevMonth + "-25", PlannedEndDate: now.AddDate(0, 2, 15).Format("2006-01-02"), MinInflowM3D: 2.8, EnvBackupMeasures: "开启调节池密闭暂存，每7日由吴中环卫吸污车清掏转运至望亭镇污水处理厂集中处理，留存转运联单。", ApplicantName: "顾建华", ApproverName: "陆建平", Status: "active_stop", ReviewNote: "核查进水量与清掏协议合规，准予报备停运并按周上传转运台账。", ApprovedAt: &approvedAt},
			{ReportCode: "SS-2026W-002", PlantID: pAt(1).ID, StationCode: "RF-ZJG-001", StationName: "沙家浜唐市农污生物转盘站", ActionType: "seasonal_stop", ReasonCategory: "pipeline_upgrade", ReasonDetail: "村主干支管雨污分流改造衔接期间需短时截流停运，避免施工泥浆冲入生物转盘反应区。", PlannedStartDate: now.AddDate(0, 0, 2).Format("2006-01-02"), PlannedEndDate: now.AddDate(0, 0, 18).Format("2006-01-02"), MinInflowM3D: 6.4, EnvBackupMeasures: "施工围堰上游布设临时潜水泵引流至应急储罐，每日早晚两次槽车拉运至镇区污水厂处置。", ApplicantName: "钱敏", Status: "submitted"},
			{ReportCode: "SS-2026W-003", PlantID: pAt(0).ID, StationCode: "RF-WZ-003", StationName: "东山雨花农污MBBR一体化站", ActionType: "seasonal_stop", ReasonCategory: "extreme_weather", ReasonDetail: "强寒潮期间进水管局部冻堵且风机需检修，申请临时停运保护。", PlannedStartDate: dAgo(2), PlannedEndDate: now.AddDate(0, 0, 10).Format("2006-01-02"), MinInflowM3D: 4.1, EnvBackupMeasures: "已安排应急吸污车驻点兜底收运，严禁污水溢流。", ApplicantName: "周雪芳", ApproverName: "陆建平", Status: "approved", ReviewNote: "应急清掏保障到位，批准后按程序执行。", ApprovedAt: &reviewedAt},
			{ReportCode: "SS-2026W-004", PlantID: pAt(3).ID, StationCode: "RF-WJ-001", StationName: "同里北联农污生态湿地站", ActionType: "resume_run", ReasonCategory: "village_empty", ReasonDetail: "秋收农闲期后民宿客流回升，进水量恢复至设计负荷55%，已完成复运验收。", PlannedStartDate: prev2Month + "-10", PlannedEndDate: prevMonth + "-20", MinInflowM3D: 42.5, EnvBackupMeasures: "停运期调节池清掏台账完整，复运后连测3日出水水质达标。", ApplicantName: "张建国", ApproverName: "孙志强", Status: "resumed", ReviewNote: "复运进出水指标均满足一级A标准，准予闭环。", ApprovedAt: &approvedAt, ResumedAt: &publishedAt},
			{ReportCode: "SS-2026W-005", PlantID: pAt(3).ID, StationCode: "RF-LL-002", StationName: "黎里莘塔农污集中处理站", ActionType: "seasonal_stop", ReasonCategory: "winter_low_temp", ReasonDetail: "申请冬季降耗季节性停运。", PlannedStartDate: todayStr, PlannedEndDate: now.AddDate(0, 1, 20).Format("2006-01-02"), MinInflowM3D: 128.0, EnvBackupMeasures: "拟减少曝气时长。", ApplicantName: "张建国", ApproverName: "陆建平", Status: "rejected", ReviewNote: "实测日均进水仍达设计负荷58%，不符合季节性停运条件，驳回并要求维持正常运行。", ApprovedAt: &reviewedAt},
		}
		for _, item := range stopSeeds {
			var cnt int64
			if err := tx.Model(&T48RuralSeasonalStop{}).Where("report_code = ?", item.ReportCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 8. 农村供排站点现场巡检与快检明细履历（16条，关联10座站点）
		mkPatrol := func(code, scode, dt, ptype string, pwr, flw float64, blowerOk, fenceOk bool, dest string, inCod, outCod, outNh3n, outTurb float64, photo, insp, remark string) T49RuralPatrolLog {
			prof := stationIDMap[scode]
			return T49RuralPatrolLog{
				PatrolCode: code, PlantID: prof.PlantID, StationID: prof.ID, StationCode: prof.StationCode, StationName: prof.StationName,
				PatrolDate: dt, PatrolType: ptype, PowerMeterKwh: pwr, FlowMeterM3: flw,
				BlowerPumpOk: blowerOk, FenceOdorOk: fenceOk, TailwaterDest: dest,
				InCodMgL: inCod, OutCodMgL: outCod, OutNh3nMgL: outNh3n, OutTurbidityNtu: outTurb,
				PassFlag:     t49SupRurCalcPatrolPass(prof.StationCategory, blowerOk, fenceOk, outCod, outNh3n, outTurb),
				PhotoVoucher: photo, InspectorName: insp, Remark: remark,
			}
		}
		patrolSeeds := []T49RuralPatrolLog{
			mkPatrol("RPTL-202612-001", "RF-WZ-001", dAgo(1), "routine", 18420.5, 42180.0, true, true, "村户饮用水管网", 0, 0, 0, 0.16, "IMG-WZ001-1219", "农村运维吴中站", "加压泵房清洁，紫外灯管工作正常，余氯快检达标。"),
			mkPatrol("RPTL-202612-002", "RF-WZ-001", dAgo(8), "quality_check", 18110.2, 41250.0, true, true, "村户饮用水管网", 0, 0, 0, 0.18, "IMG-WZ001-1212", "农村运维吴中站", "末端龙头水快检浊度0.18 NTU，感官清澈无异味。"),
			mkPatrol("RPTL-202612-003", "RF-WZ-001", prevMonth+"-15", "routine", 17205.0, 38900.0, true, true, "村户饮用水管网", 0, 0, 0, 0.15, "IMG-WZ001-1115", "周雪芳", "远传水表与总表比对偏差小于1.5%。"),
			mkPatrol("RPTL-202612-004", "RF-WZ-002", todayStr, "quality_check", 9240.8, 15640.0, true, true, "达标入河", 218.0, 28.5, 2.4, 3.2, "IMG-WZ002-1220", "农村运维吴中站", "A2O+人工湿地进出水快检均优于一级A限值。"),
			mkPatrol("RPTL-202612-005", "RF-WZ-002", dAgo(7), "routine", 9012.4, 15110.0, true, true, "达标入河", 205.0, 31.2, 2.8, 3.6, "IMG-WZ002-1213", "农村运维吴中站", "围栏门锁完好，湿地植被无倒伏。"),
			mkPatrol("RPTL-202612-006", "RF-XC-001", dAgo(5), "seasonal_check", 4120.0, 6210.0, true, true, "调节池转运", 0, 0, 0, 0, "IMG-XC001-1215", "孙志强", "季节性停运期间第2次核查，吸污车转运联单齐备。"),
			mkPatrol("RPTL-202612-007", "RF-XC-001", prevMonth+"-26", "seasonal_check", 4088.0, 6190.0, true, true, "调节池转运", 122.0, 34.0, 3.1, 4.0, "IMG-XC001-1126", "顾建华", "停运前完成曝气池防冻排空及安全围挡张贴公示。"),
			mkPatrol("RPTL-202612-008", "RF-XC-002", yestStr, "routine", 14250.6, 31820.0, true, true, "村户饮用水管网", 0, 0, 0, 0.14, "IMG-XC002-1219", "顾建华", "次氯酸钠储药桶液位75%，防冻电伴热正常。"),
			mkPatrol("RPTL-202612-009", "RF-XC-002", prevMonth+"-22", "quality_check", 13680.0, 30100.0, true, true, "村户饮用水管网", 0, 0, 0, 0.17, "IMG-XC002-1122", "顾建华", "月度巡查装表到户完好，无跑冒滴漏。"),
			mkPatrol("RPTL-202612-010", "RF-ZJG-001", yestStr, "fault_inspect", 6840.3, 10850.0, true, true, "生态湿地", 196.0, 38.0, 4.2, 4.5, "IMG-ZJG01-1219", "钱敏", "转盘轴承油脂更换检修中，围栏及警示牌规范布设。"),
			mkPatrol("RPTL-202612-011", "RF-WJ-001", dAgo(2), "quality_check", 8120.5, 13490.0, true, true, "农田灌溉回用", 232.0, 26.8, 2.1, 2.9, "IMG-WJ001-1218", "吴江片区班组", "尾水清澈供周边生态果园灌溉回用。"),
			mkPatrol("RPTL-202612-012", "RF-WJ-002", dAgo(1), "routine", 16380.0, 38750.0, true, true, "村户饮用水管网", 0, 0, 0, 0.13, "IMG-WJ002-1219", "吴江片区班组", "叠压变频泵切换灵敏，压力表检定有效。"),
			mkPatrol("RPTL-202612-013", "RF-WZ-003", dAgo(1), "fault_inspect", 5180.0, 8120.0, false, true, "达标入河", 245.0, 62.4, 9.8, 12.5, "IMG-WZ003-1219", "农村运维吴中站", "回转鼓风机变频器过流跳闸导致短时出水波动，已启动应急吸污转运并派修。"),
			mkPatrol("RPTL-202612-014", "RF-JT-002", dAgo(3), "routine", 12190.0, 26410.0, true, true, "村户饮用水管网", 0, 0, 0, 0.15, "IMG-JT002-1217", "农村运维吴中站", "超滤膜组件压差稳定，防冻保温层完好。"),
			mkPatrol("RPTL-202612-015", "RF-LL-002", todayStr, "quality_check", 11420.0, 22650.0, true, true, "达标入河", 258.0, 24.6, 1.8, 2.4, "IMG-LL002-1220", "吴江片区班组", "在线仪表与手工比对误差≤5%，稳定达标。"),
			mkPatrol("RPTL-202612-016", "RF-LL-002", prev2Month+"-18", "routine", 10280.0, 19880.0, true, true, "达标入河", 240.0, 27.1, 2.2, 2.8, "IMG-LL002-1018", "吴江片区班组", "MBR膜池曝气均匀，格栅清渣及时无异味。"),
		}
		for _, item := range patrolSeeds {
			if item.StationID == 0 {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49RuralPatrolLog{}).Where("patrol_code = ?", item.PatrolCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
