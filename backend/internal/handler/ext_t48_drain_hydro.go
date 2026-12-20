package handler

// ============================================================================
// T48-05：排水管网清淤/第三方施工保护/雨污混错接/调蓄池与黑臭水体治理
//        + 水利取水权/生态基流保障/河湖长巡河与闸泵维养
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-drain-hydro/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 不硬挂尚未在 ext_biz.go 注册的新菜单码，菜单守卫留待主仓总装统一挂载；
//   - 文件内所有非导出符号均以 t48DrHy 为前缀避免包内冲突；
//   - 全部接口仅使用 GET / POST，跨厂越权返 HTTP 403，业务门禁拦截返 HTTP 400；
//   - 导出 PolishT48DrainHydroDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"fmt"
	"math"
	"net/http"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48DrainHydro(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 & SQLite）

// T48DrainDesiltingOrder 排水管网、检查井、雨水口清淤养护计划与量化验收台账
type T48DrainDesiltingOrder struct {
	model.Base
	OrderCode       string  `gorm:"column:order_code;size:48;uniqueIndex" json:"orderCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	RoadSection     string  `gorm:"column:road_area;size:128" json:"roadSection"`
	FacilityType    string  `gorm:"column:facility_type;size:24;index" json:"facilityType"` // sewer_pipe|rain_pipe|manhole|gully
	PipeDn          string  `gorm:"column:pipe_dn;size:32" json:"pipeDn"`
	PlanLengthM     float64 `gorm:"column:plan_length_m" json:"planLengthM"`
	ActualLengthM   float64 `gorm:"column:actual_length_m" json:"actualLengthM"`
	SludgeM3        float64 `gorm:"column:sludge_m3" json:"sludgeM3"`
	DisposalVoucher string  `gorm:"column:disposal_voucher;size:64" json:"disposalVoucher"`
	TeamName        string  `gorm:"column:team_name;size:64" json:"teamName"`
	PlannedDate     string  `gorm:"column:planned_date;size:10" json:"plannedDate"`
	CompletedDate   string  `gorm:"column:completed_date;size:10" json:"completedDate"`
	Status          string  `gorm:"column:rec_status;size:24;index" json:"status"` // planned|executing|verified
	VerifierName    string  `gorm:"column:verifier_name;size:64" json:"verifierName"`
	Note            string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainDesiltingOrder) TableName() string { return "t48_drain_desilting_orders" }

// T48DrainThirdPartyProt 排水设施第三方施工保护四步受控审批与现场监护单（对接《城镇排水与污水处理条例》第43条）
type T48DrainThirdPartyProt struct {
	model.Base
	ProtCode         string  `gorm:"column:prot_code;size:48;uniqueIndex" json:"protCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	ProjectName      string  `gorm:"column:project_name;size:128" json:"projectName"`
	ConstructorOrg   string  `gorm:"column:constructor_org;size:128" json:"constructorOrg"`
	AffectedPipeDesc string  `gorm:"column:affected_pipe_desc;size:255" json:"affectedPipeDesc"`
	DistanceToPipeM  float64 `gorm:"column:distance_to_pipe_m" json:"distanceToPipeM"`
	RiskLevel        string  `gorm:"column:risk_level;size:16;index" json:"riskLevel"` // high|medium|low
	ProtSchemeNo     string  `gorm:"column:prot_scheme_no;size:64" json:"protSchemeNo"`
	BriefingRecord   string  `gorm:"column:briefing_record;size:512" json:"briefingRecord"`
	GuardianName     string  `gorm:"column:guardian_name;size:64" json:"guardianName"`
	CheckinCount     int     `gorm:"column:checkin_count" json:"checkinCount"`
	SettlementMm     float64 `gorm:"column:settlement_mm" json:"settlementMm"`
	ApplicantName    string  `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName     string  `gorm:"column:approver_name;size:64" json:"approverName"`
	Stage            string  `gorm:"column:prot_stage;size:24;index" json:"stage"` // reported|scheme_approved|guardian_on_site|accepted|suspended
	SuspendReason    string  `gorm:"column:suspend_reason;size:512" json:"suspendReason"`
	WorkOrderID      uint    `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode    string  `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Note             string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainThirdPartyProt) TableName() string { return "t48_drain_third_party_prots" }

// T48DrainMisconnection 雨污混错接排查溯源与工程改造闭环台账
type T48DrainMisconnection struct {
	model.Base
	CaseCode        string  `gorm:"column:case_code;size:48;uniqueIndex" json:"caseCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	DistrictName    string  `gorm:"column:district_name;size:64" json:"districtName"`
	AddressDesc     string  `gorm:"column:address_desc;size:255" json:"addressDesc"`
	MisconnType     string  `gorm:"column:misconn_type;size:24;index" json:"misconnType"` // sewage_to_rain|rain_to_sewage|illegal_direct
	SourceUnit      string  `gorm:"column:source_unit;size:128" json:"sourceUnit"`
	EstLeakM3D      float64 `gorm:"column:est_leak_m3d" json:"estLeakM3D"`
	EstCodReduceKgD float64 `gorm:"column:est_cod_reduce_kgd" json:"estCodReduceKgD"`
	DesignPlan      string  `gorm:"column:design_plan;size:512" json:"designPlan"`
	RectifyUnit     string  `gorm:"column:rectify_unit;size:128" json:"rectifyUnit"`
	WaterTestPassed bool    `gorm:"column:water_test_passed" json:"waterTestPassed"`
	Status          string  `gorm:"column:rec_status;size:24;index" json:"status"` // found|rectifying|verified
	VerifierName    string  `gorm:"column:verifier_name;size:64" json:"verifierName"`
	Note            string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainMisconnection) TableName() string { return "t48_drain_misconnections" }

// T48DrainStorageRiver 调蓄池三态运行调度 + 城市黑臭水体长制久清监测评估台账
type T48DrainStorageRiver struct {
	model.Base
	RecordCode     string  `gorm:"column:record_code;size:48;uniqueIndex" json:"recordCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	RecordKind     string  `gorm:"column:record_kind;size:24;index" json:"recordKind"` // storage_tank|black_odorous_river
	AssetName      string  `gorm:"column:asset_name;size:128" json:"assetName"`
	DesignVolM3    float64 `gorm:"column:design_vol_m3" json:"designVolM3"`
	CurrentVolM3   float64 `gorm:"column:current_vol_m3" json:"currentVolM3"`
	StorageMode    string  `gorm:"column:storage_mode;size:24;index" json:"storageMode"` // dry_standby|rain_capture|post_drain_flush
	FlushCompleted bool    `gorm:"column:flush_completed" json:"flushCompleted"`
	TransparencyCm float64 `gorm:"column:transparency_cm" json:"transparencyCm"`
	DoMgL          float64 `gorm:"column:do_mg_l" json:"doMgL"`
	Nh3nMgL        float64 `gorm:"column:nh3n_mg_l" json:"nh3nMgL"`
	OrpMv          float64 `gorm:"column:orp_mv" json:"orpMv"`
	BlackOdorGrade string  `gorm:"column:bo_grade;size:16;index" json:"blackOdorGrade"` // severe|mild|clear
	SampleDate     string  `gorm:"column:sample_date;size:10" json:"sampleDate"`
	OperatorName   string  `gorm:"column:operator_name;size:64" json:"operatorName"`
	Note           string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainStorageRiver) TableName() string { return "t48_drain_storage_rivers" }

// T48HydroEcoFlow 流域取水权台账与生态基流下泄保障考核
type T48HydroEcoFlow struct {
	model.Base
	FlowCode         string  `gorm:"column:flow_code;size:48;uniqueIndex" json:"flowCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	BasinOrRiver     string  `gorm:"column:basin_or_river;size:128" json:"basinOrRiver"`
	ControlSection   string  `gorm:"column:ctrl_point;size:128" json:"controlSection"`
	WaterRightWanM3  float64 `gorm:"column:water_right_wan_m3" json:"waterRightWanM3"`
	ActualUseWanM3   float64 `gorm:"column:actual_use_wan_m3" json:"actualUseWanM3"`
	MinEcoFlowM3S    float64 `gorm:"column:min_eco_flow_m3s" json:"minEcoFlowM3S"`
	ActualFlowM3S    float64 `gorm:"column:actual_flow_m3s" json:"actualFlowM3S"`
	GuaranteeRatePct float64 `gorm:"column:guarantee_rate_pct" json:"guaranteeRatePct"`
	EcoStatus        string  `gorm:"column:eco_status;size:16;index" json:"ecoStatus"` // compliant|warning|breach
	DispatchMeasure  string  `gorm:"column:dispatch_measure;size:512" json:"dispatchMeasure"`
	Period           string  `gorm:"column:stat_period;size:16;index" json:"period"`
	RecorderName     string  `gorm:"column:recorder_name;size:64" json:"recorderName"`
	Note             string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48HydroEcoFlow) TableName() string { return "t48_hydro_eco_flows" }

// T48HydroRiverGate 河湖长日常巡河交办闭环 + 闸泵站启闭机/机电维养台账
type T48HydroRiverGate struct {
	model.Base
	ItemCode           string `gorm:"column:item_code;size:48;uniqueIndex" json:"itemCode"`
	PlantID            uint   `gorm:"column:plant_id;index" json:"plantId"`
	ItemKind           string `gorm:"column:item_kind;size:24;index" json:"itemKind"` // river_patrol|gate_maint
	RiverOrStationName string `gorm:"column:river_or_station;size:128" json:"riverOrStationName"`
	ChiefOrMaintainer  string `gorm:"column:chief_or_maintainer;size:64" json:"chiefOrMaintainer"`
	IssueOrTaskTitle   string `gorm:"column:issue_or_task_title;size:255" json:"issueOrTaskTitle"`
	Severity           string `gorm:"column:severity_level;size:16;index" json:"severity"` // high|medium|low
	PatrolOrMaintDate  string `gorm:"column:patrol_or_maint_date;size:10" json:"patrolOrMaintDate"`
	DueDate            string `gorm:"column:due_date;size:10" json:"dueDate"`
	RectifyMeasure     string `gorm:"column:rectify_measure;size:512" json:"rectifyMeasure"`
	PhotoVoucherNo     string `gorm:"column:photo_voucher_no;size:64" json:"photoVoucherNo"`
	WorkOrderID        uint   `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode      string `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Status             string `gorm:"column:rec_status;size:24;index" json:"status"` // open|processing|closed
	VerifierName       string `gorm:"column:verifier_name;size:64" json:"verifierName"`
	PlantName          string `gorm:"-" json:"plantName,omitempty"`
}

func (T48HydroRiverGate) TableName() string { return "t48_hydro_river_gates" }

// T49DrainFloodCso 城市易涝积水点“一点一策”防汛布防 + 合流制溢流口（CSO）晴雨监测与污染负荷台账
type T49DrainFloodCso struct {
	model.Base
	RecordCode           string  `gorm:"column:record_code;size:48;uniqueIndex" json:"recordCode"`
	PlantID              uint    `gorm:"column:plant_id;index" json:"plantId"`
	RecordType           string  `gorm:"column:record_type;size:24;index" json:"recordType"` // flood_point|cso_outfall
	PointName            string  `gorm:"column:point_name;size:128" json:"pointName"`
	DistrictName         string  `gorm:"column:district_name;size:64" json:"districtName"`
	ElevationM           float64 `gorm:"column:elevation_m" json:"elevationM"`
	WarnDepthCm          float64 `gorm:"column:warn_depth_cm" json:"warnDepthCm"`
	MaxHistDepthCm       float64 `gorm:"column:max_hist_depth_cm" json:"maxHistDepthCm"`
	MobilePumpM3H        float64 `gorm:"column:mobile_pump_m3h" json:"mobilePumpM3H"`
	SandbagCount         int     `gorm:"column:sandbag_count" json:"sandbagCount"`
	DutyLeader           string  `gorm:"column:duty_leader;size:64" json:"dutyLeader"`
	OnePointPlan         string  `gorm:"column:one_point_plan;size:1000" json:"onePointPlan"`
	RainfallMm           float64 `gorm:"column:rainfall_mm" json:"rainfallMm"`
	OverflowMin          float64 `gorm:"column:overflow_min" json:"overflowMin"`
	OverflowVolM3        float64 `gorm:"column:overflow_vol_m3" json:"overflowVolM3"`
	OverflowCodMgL       float64 `gorm:"column:overflow_cod_mg_l" json:"overflowCodMgL"`
	CodLoadKg            float64 `gorm:"column:cod_load_kg" json:"codLoadKg"`
	ResponseStatus       string  `gorm:"column:response_status;size:24;index" json:"responseStatus"` // standby|deployed|draining|cleared
	LastDrillOrEventDate string  `gorm:"column:last_event_date;size:10" json:"lastDrillOrEventDate"`
	Note                 string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName            string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49DrainFloodCso) TableName() string { return "t49_drain_flood_cso" }

// T49DrainTpCheckin 第三方施工保护现场旁站监护签到与管线沉降监测日志子表
type T49DrainTpCheckin struct {
	model.Base
	LogCode        string  `gorm:"column:log_code;size:48;uniqueIndex" json:"logCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	ProtID         uint    `gorm:"column:prot_id;index" json:"protId"`
	ProtCode       string  `gorm:"column:prot_code;size:48;index" json:"protCode"`
	CheckinDate    string  `gorm:"column:checkin_date;size:20" json:"checkinDate"`
	GuardianName   string  `gorm:"column:guardian_name;size:64" json:"guardianName"`
	SettlementMm   float64 `gorm:"column:settlement_mm" json:"settlementMm"`
	PipeIntact     bool    `gorm:"column:pipe_intact" json:"pipeIntact"`
	PhotoVoucherNo string  `gorm:"column:photo_voucher_no;size:64" json:"photoVoucherNo"`
	FindingNote    string  `gorm:"column:finding_note;size:512" json:"findingNote"`
}

func (T49DrainTpCheckin) TableName() string { return "t49_drain_tp_checkins" }

// T49HydroIrrigationPlan 现代化灌区干-支-斗三级轮灌配水、渠系水利用系数与农业水价计量台账
type T49HydroIrrigationPlan struct {
	model.Base
	PlanCode               string  `gorm:"column:plan_code;size:48;uniqueIndex" json:"planCode"`
	PlantID                uint    `gorm:"column:plant_id;index" json:"plantId"`
	DistrictName           string  `gorm:"column:district_name;size:64" json:"districtName"`
	CanalHierarchy         string  `gorm:"column:canal_hierarchy;size:255" json:"canalHierarchy"`
	CropType               string  `gorm:"column:crop_type;size:64" json:"cropType"`
	IrrAreaWanMu           float64 `gorm:"column:irr_area_wan_mu" json:"irrAreaWanMu"`
	RotationRound          string  `gorm:"column:rotation_round;size:32" json:"rotationRound"`
	HeadIntakeWanM3        float64 `gorm:"column:head_intake_wan_m3" json:"headIntakeWanM3"`
	QuotaWanM3             float64 `gorm:"column:quota_wan_m3" json:"quotaWanM3"`
	TerminalDeliveredWanM3 float64 `gorm:"column:terminal_deliv_wan_m3" json:"terminalDeliveredWanM3"`
	CanalEfficiency        float64 `gorm:"column:canal_efficiency" json:"canalEfficiency"`
	BaseWaterPrice         float64 `gorm:"column:base_water_price" json:"baseWaterPrice"`
	ExcessSurchargeRate    float64 `gorm:"column:excess_surcharge_rate" json:"excessSurchargeRate"`
	TotalWaterFeeWan       float64 `gorm:"column:total_water_fee_wan" json:"totalWaterFeeWan"`
	DroughtLevel           string  `gorm:"column:drought_level;size:16;index" json:"droughtLevel"` // normal|mild|moderate|severe
	Stage                  string  `gorm:"column:plan_stage;size:24;index" json:"stage"`         // planned|irrigating|settled
	ManagerName            string  `gorm:"column:manager_name;size:64" json:"managerName"`
	Note                   string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName              string  `gorm:"-" json:"plantName,omitempty"`
}

func (T49HydroIrrigationPlan) TableName() string { return "t49_hydro_irrigation_plans" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t48DrHySeq uint32

	t48DrHyFacilityTypes = map[string]bool{
		"sewer_pipe": true,
		"rain_pipe":  true,
		"manhole":    true,
		"gully":      true,
	}

	t48DrHyRiskLevels = map[string]bool{
		"high":   true,
		"medium": true,
		"low":    true,
	}

	t48DrHyMisconnTypes = map[string]bool{
		"sewage_to_rain": true,
		"rain_to_sewage": true,
		"illegal_direct": true,
	}

	t48DrHyRecordKinds = map[string]bool{
		"storage_tank":        true,
		"black_odorous_river": true,
	}

	t48DrHyStorageModes = map[string]bool{
		"dry_standby":      true,
		"rain_capture":     true,
		"post_drain_flush": true,
	}

	t48DrHyItemKinds = map[string]bool{
		"river_patrol": true,
		"gate_maint":   true,
	}

	t49DrHyFloodTypes = map[string]bool{
		"flood_point": true,
		"cso_outfall": true,
	}

	t49DrHyRespStatuses = map[string]bool{
		"standby":  true,
		"deployed": true,
		"draining": true,
		"cleared":  true,
	}

	t49DrHyDroughtLevels = map[string]bool{
		"normal":   true,
		"mild":     true,
		"moderate": true,
		"severe":   true,
	}

	t49DrHyIrrStages = map[string]bool{
		"planned":    true,
		"irrigating": true,
		"settled":    true,
	}
)

func t49DrHyRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t49DrHyCalcCodLoadKg(overflowVolM3, overflowCodMgL float64) float64 {
	if overflowVolM3 <= 0 || overflowCodMgL <= 0 {
		return 0
	}
	return t48DrHyRound2(overflowVolM3 * overflowCodMgL / 1000.0)
}

func t49DrHyCalcIrrigation(headIntakeWanM3, quotaWanM3, deliveredWanM3, basePrice, surchargeRate float64) (eff float64, feeWan float64) {
	if headIntakeWanM3 > 0 && deliveredWanM3 >= 0 {
		eff = t49DrHyRound4(deliveredWanM3 / headIntakeWanM3)
	}
	if deliveredWanM3 <= 0 || basePrice <= 0 {
		return eff, 0
	}
	if surchargeRate < 1 {
		surchargeRate = 1.5
	}
	if quotaWanM3 > 0 && deliveredWanM3 > quotaWanM3 {
		excess := deliveredWanM3 - quotaWanM3
		feeWan = quotaWanM3*basePrice + excess*basePrice*surchargeRate
	} else {
		feeWan = deliveredWanM3 * basePrice
	}
	return eff, t48DrHyRound2(feeWan)
}

func t49DrHyRiverThresholdItems(r T48DrainStorageRiver) []gin.H {
	judge := func(val float64, isSevere, isMild bool) string {
		if isSevere {
			return "severe"
		}
		if isMild {
			return "mild"
		}
		return "clear"
	}
	return []gin.H{
		{
			"metric": "透明度", "unit": "cm", "value": r.TransparencyCm,
			"clearRule": "≥ 25", "mildRule": "10 ~ 25", "severeRule": "< 10",
			"grade": judge(r.TransparencyCm, r.TransparencyCm < 10, r.TransparencyCm < 25),
		},
		{
			"metric": "溶解氧 DO", "unit": "mg/L", "value": r.DoMgL,
			"clearRule": "≥ 2.0", "mildRule": "0.2 ~ 2.0", "severeRule": "< 0.2",
			"grade": judge(r.DoMgL, r.DoMgL < 0.2, r.DoMgL < 2.0),
		},
		{
			"metric": "氨氮 NH3-N", "unit": "mg/L", "value": r.Nh3nMgL,
			"clearRule": "≤ 8.0", "mildRule": "8.0 ~ 15.0", "severeRule": "> 15.0",
			"grade": judge(r.Nh3nMgL, r.Nh3nMgL > 15, r.Nh3nMgL > 8),
		},
		{
			"metric": "氧化还原电位 ORP", "unit": "mV", "value": r.OrpMv,
			"clearRule": "≥ 50", "mildRule": "-200 ~ 50", "severeRule": "< -200",
			"grade": judge(r.OrpMv, r.OrpMv < -200, r.OrpMv < 50),
		},
	}
}

func t48DrHyRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t48DrHyClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48DrHyNextCode(prefix string) string {
	n := atomic.AddUint32(&t48DrHySeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t48DrHyNextWoCode(tag string) string {
	n := atomic.AddUint32(&t48DrHySeq, 1) % 10000
	return fmt.Sprintf("WO-%s-%s-%04d", tag, bizNow().Format("060102150405"), n)
}

func t48DrHyID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录编号格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48DrHyActor(c *gin.Context) string {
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

func t48DrHyTodayStr() string {
	return bizNow().Format("2006-01-02")
}

func t48DrHyMonthStr() string {
	return bizNow().Format("2006-01")
}

func t48DrHyPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t48DrHyOrgPath(db *gorm.DB, plantID uint) string {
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

func t48DrHyAllowPlant(c *gin.Context, sc *mw.Scope, pid uint, label string) bool {
	if pid == 0 || !bizHasPlant(sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站"+label)
		return false
	}
	return true
}

func t48DrHyFilterPlant(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		if len(sc.PlantIDs) == 0 {
			return q.Where("1 = 0"), true
		}
		return q.Where("plant_id IN ?", sc.PlantIDs), true
	}
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t48DrHyPickPlant(c *gin.Context, sc *mw.Scope, requested uint, label string) (uint, bool) {
	if requested == 0 {
		if len(sc.PlantIDs) == 0 {
			resp.Fail(c, http.StatusForbidden, "当前账号无可用厂站"+label)
			return 0, false
		}
		return sc.PlantIDs[0], true
	}
	if !bizHasPlant(sc, requested) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站"+label)
		return 0, false
	}
	return requested, true
}

func t48DrHyBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return false
	}
	return true
}

// t48DrHyCalcBlackOdorGrade 按住建部《城市黑臭水体整治工作指南》严格判定黑臭等级
// severe：透明度 < 10 cm 或 DO < 0.2 mg/L 或 NH3-N > 15 mg/L 或 ORP < -200 mV
// mild：透明度 < 25 cm 或 DO < 2.0 mg/L 或 NH3-N > 8.0 mg/L 或 ORP < 50 mV
// clear：全部指标达标（消除黑臭长制久清）
func t48DrHyCalcBlackOdorGrade(transparencyCm, doMgL, nh3nMgL, orpMv float64) string {
	if transparencyCm < 10 || doMgL < 0.2 || nh3nMgL > 15 || orpMv < -200 {
		return "severe"
	}
	if transparencyCm < 25 || doMgL < 2.0 || nh3nMgL > 8.0 || orpMv < 50 {
		return "mild"
	}
	return "clear"
}

// t48DrHyCalcEcoStatus 计算生态基流下泄保障状态与瞬时达标率
func t48DrHyCalcEcoStatus(minFlow, actualFlow float64) (status string, ratePct float64) {
	if minFlow > 0 {
		r := (actualFlow / minFlow) * 100.0
		if r > 100 {
			r = 100
		}
		if r < 0 {
			r = 0
		}
		ratePct = t48DrHyRound2(r)
	}
	if actualFlow < minFlow {
		return "breach", ratePct
	}
	if actualFlow < minFlow*1.1 {
		return "warning", ratePct
	}
	return "compliant", ratePct
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48DrainHydro(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48DrainDesiltingOrder{},
			&T48DrainThirdPartyProt{},
			&T48DrainMisconnection{},
			&T48DrainStorageRiver{},
			&T48HydroEcoFlow{},
			&T48HydroRiverGate{},
			&T49DrainFloodCso{},
			&T49DrainTpCheckin{},
			&T49HydroIrrigationPlan{},
		); err != nil {
			fmt.Println("t48-drain-hydro automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT48DrainHydroDemoData(h.DB)
		}
	}
	if a == nil {
		return
	}

	g := a.Group("/biz/t48-drain-hydro", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "hydro"))
	needDrainWrite := bizNeedAny("archive.household.edit", "safety.hazard.handle", "safety.hazard.accept")
	needDrainAccept := bizNeedAny("safety.hazard.accept", "archive.household.edit")
	needHydroWrite := bizNeedAny("order.dispatch.edit", "safety.levee.close", "safety.hazard.handle", "safety.hazard.accept")

	// 总览
	bizR(g, http.MethodGet, "/overview", "排水管网生态水利总览", h.t48DrHyOverview)

	// 1. 排水管网清淤养护
	bizR(g, http.MethodGet, "/desilting", "查询排水清淤养护台账", h.t48DrHyDesiltingList)
	bizR(g, http.MethodGet, "/desilting/:id/detail", "查询排水清淤养护详情", h.t49DrHyDesiltingDetail)
	bizR(g, http.MethodPost, "/desilting", "新建排水清淤养护计划", needDrainWrite, h.t48DrHyDesiltingCreate)
	bizR(g, http.MethodPost, "/desilting/:id/verify", "验收排水清淤养护与处置联单", needDrainAccept, h.t48DrHyDesiltingVerify)

	// 2. 第三方施工保护四步受控审批
	bizR(g, http.MethodGet, "/third-party", "查询第三方施工保护台账", h.t48DrHyThirdPartyList)
	bizR(g, http.MethodGet, "/third-party/:id/detail", "查询第三方施工保护与旁站日志详情", h.t49DrHyThirdPartyDetail)
	bizR(g, http.MethodPost, "/third-party", "申报第三方施工保护", needDrainWrite, h.t48DrHyThirdPartyCreate)
	bizR(g, http.MethodPost, "/third-party/:id/approve-scheme", "审批第三方施工保护方案", needDrainAccept, h.t48DrHyThirdPartyApproveScheme)
	bizR(g, http.MethodPost, "/third-party/:id/start-guard", "登记第三方施工进场旁站监护", needDrainWrite, h.t48DrHyThirdPartyStartGuard)
	bizR(g, http.MethodPost, "/third-party/:id/checkin", "现场监护签到与沉降监测", needDrainWrite, h.t48DrHyThirdPartyCheckin)
	bizR(g, http.MethodPost, "/third-party/:id/accept", "第三方施工完工复测验收", needDrainAccept, h.t48DrHyThirdPartyAccept)
	bizR(g, http.MethodPost, "/third-party/:id/suspend", "责令第三方施工停工整改", needDrainAccept, h.t48DrHyThirdPartySuspend)

	// 3. 雨污混错接排查溯源改造
	bizR(g, http.MethodGet, "/misconnections", "查询雨污混错接台账", h.t48DrHyMisconnList)
	bizR(g, http.MethodGet, "/misconnections/:id/detail", "查询雨污混错接详情", h.t49DrHyMisconnDetail)
	bizR(g, http.MethodPost, "/misconnections", "登记雨污混错接问题", needDrainWrite, h.t48DrHyMisconnCreate)
	bizR(g, http.MethodPost, "/misconnections/:id/start-rectify", "启动雨污混错接工程改造", needDrainWrite, h.t48DrHyMisconnStartRectify)
	bizR(g, http.MethodPost, "/misconnections/:id/verify", "验收销号雨污混错接", needDrainAccept, h.t48DrHyMisconnVerify)

	// 4. 调蓄池三态调度与黑臭水体治理评估
	bizR(g, http.MethodGet, "/storage-rivers", "查询调蓄池与黑臭水体台账", h.t48DrHyStorageRiverList)
	bizR(g, http.MethodGet, "/storage-rivers/:id/detail", "查询调蓄池与黑臭水体详情", h.t49DrHyStorageRiverDetail)
	bizR(g, http.MethodPost, "/storage-rivers", "登记调蓄池或黑臭水体监测", needDrainWrite, h.t48DrHyStorageRiverCreate)
	bizR(g, http.MethodPost, "/storage-rivers/:id/switch-mode", "切换调蓄池运行模式", needDrainWrite, h.t48DrHyStorageSwitchMode)
	bizR(g, http.MethodPost, "/storage-rivers/:id/sample", "录入黑臭水体监测采样", needDrainWrite, h.t48DrHyRiverSample)

	// 5. 易涝点一点一策与 CSO 溢流污染负荷
	bizR(g, http.MethodGet, "/flood-cso", "查询易涝点与CSO溢流口台账", h.t49DrHyFloodCsoList)
	bizR(g, http.MethodGet, "/flood-cso/:id/detail", "查询易涝点与CSO溢流口详情", h.t49DrHyFloodCsoDetail)
	bizR(g, http.MethodPost, "/flood-cso", "登记易涝点或CSO溢流口", needDrainWrite, h.t49DrHyFloodCsoCreate)
	bizR(g, http.MethodPost, "/flood-cso/:id/deploy", "易涝点启动一点一策防汛布防", needDrainWrite, h.t49DrHyFloodCsoDeploy)
	bizR(g, http.MethodPost, "/flood-cso/:id/record-event", "登记CSO雨季溢流事件与污染负荷", needDrainWrite, h.t49DrHyFloodCsoRecordEvent)

	// 6. 流域取水权与生态基流保障
	bizR(g, http.MethodGet, "/eco-flows", "查询取水权与生态基流台账", h.t48DrHyEcoFlowList)
	bizR(g, http.MethodGet, "/eco-flows/:id/detail", "查询取水权与生态基流详情", h.t49DrHyEcoFlowDetail)
	bizR(g, http.MethodPost, "/eco-flows", "登记取水权与生态基流监测", needHydroWrite, h.t48DrHyEcoFlowCreate)
	bizR(g, http.MethodPost, "/eco-flows/:id/dispatch", "执行生态补水调度措施", needHydroWrite, h.t48DrHyEcoFlowDispatch)

	// 7. 现代化灌区干-支-斗三级轮灌配水与农业水价
	bizR(g, http.MethodGet, "/irrigations", "查询现代化灌区轮灌配水台账", h.t49DrHyIrrList)
	bizR(g, http.MethodGet, "/irrigations/:id/detail", "查询灌区轮灌配水与水费详情", h.t49DrHyIrrDetail)
	bizR(g, http.MethodPost, "/irrigations", "新建灌区轮灌配水计划", needHydroWrite, h.t49DrHyIrrCreate)
	bizR(g, http.MethodPost, "/irrigations/:id/advance", "推进灌区轮灌配水或计量结算", needHydroWrite, h.t49DrHyIrrAdvance)

	// 8. 河湖长巡河与闸泵维养
	bizR(g, http.MethodGet, "/river-gates", "查询河湖长巡河与闸泵维养台账", h.t48DrHyRiverGateList)
	bizR(g, http.MethodGet, "/river-gates/:id/detail", "查询河湖长巡河与闸泵维养详情", h.t49DrHyRiverGateDetail)
	bizR(g, http.MethodPost, "/river-gates", "登记巡河问题或闸泵维养任务", needHydroWrite, h.t48DrHyRiverGateCreate)
	bizR(g, http.MethodPost, "/river-gates/:id/dispatch", "交办派单并联动工单", needHydroWrite, h.t48DrHyRiverGateDispatch)
	bizR(g, http.MethodPost, "/river-gates/:id/close", "巡河销号或闸泵维养验收", needHydroWrite, h.t48DrHyRiverGateClose)
}

// ---------------------------------------------------------------- 总览统计

func (h *H) t48DrHyOverview(c *gin.Context) {
	sc := mw.Get(c)
	out := gin.H{
		"desilting": gin.H{
			"total": 0, "verified": 0, "executing": 0, "planned": 0,
			"planLengthM": 0.0, "actualLengthM": 0.0, "sludgeM3": 0.0, "completePct": nil,
		},
		"thirdParty": gin.H{
			"total": 0, "reported": 0, "schemeApproved": 0, "activeGuard": 0, "accepted": 0, "suspended": 0, "highRisk": 0,
		},
		"misconnections": gin.H{
			"total": 0, "found": 0, "rectifying": 0, "verified": 0, "closePct": nil, "codReduceKgD": 0.0,
		},
		"storageRivers": gin.H{
			"tankTotal": 0, "tankStandby": 0, "tankCapture": 0, "tankFlush": 0,
			"riverTotal": 0, "riverClear": 0, "riverMild": 0, "riverSevere": 0, "riverClearPct": nil,
		},
		"ecoFlows": gin.H{
			"total": 0, "compliant": 0, "warning": 0, "breach": 0, "passRatePct": nil,
			"waterRightWanM3": 0.0, "actualUseWanM3": 0.0,
		},
		"riverGates": gin.H{
			"total": 0, "open": 0, "processing": 0, "closed": 0,
			"patrolPending": 0, "gateMaintPending": 0,
		},
		"floodCso": gin.H{
			"total": 0, "floodTotal": 0, "floodDeployed": 0, "floodDraining": 0, "floodStandby": 0, "floodCleared": 0,
			"csoTotal": 0, "totalOverflowVolM3": 0.0, "totalCodLoadKg": 0.0, "totalPumpM3H": 0.0, "totalSandbags": 0,
		},
		"irrigation": gin.H{
			"total": 0, "planned": 0, "irrigating": 0, "settled": 0,
			"avgEfficiency": nil, "leakageWarnCount": 0, "excessCount": 0,
			"totalAreaWanMu": 0.0, "totalHeadIntakeWanM3": 0.0, "totalDeliveredWanM3": 0.0, "totalWaterFeeWan": 0.0,
		},
		"charts": gin.H{
			"drainProgress":     []gin.H{},
			"riverQuality":      []gin.H{},
			"ecoCompare":        []gin.H{},
			"riverGateStat":     []gin.H{},
			"floodCsoStat":      []gin.H{},
			"irrigationCompare": []gin.H{},
		},
	}

	plantIDs := sc.PlantIDs
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站总览数据")
			return
		}
		plantIDs = []uint{uint(v)}
	}
	if len(plantIDs) == 0 {
		resp.OK(c, out)
		return
	}

	// 1. 清淤养护
	var desilts []T48DrainDesiltingOrder
	h.DB.Where("plant_id IN ?", plantIDs).Find(&desilts)
	var dVerified, dExec, dPlan int
	var dPlanLen, dActLen, dSludge float64
	for _, r := range desilts {
		dPlanLen += r.PlanLengthM
		dActLen += r.ActualLengthM
		dSludge += r.SludgeM3
		switch r.Status {
		case "verified":
			dVerified++
		case "executing":
			dExec++
		default:
			dPlan++
		}
	}
	var dCompletePct any
	if dPlanLen > 0 {
		pct := dActLen * 100.0 / dPlanLen
		if pct > 100 {
			pct = 100
		}
		dCompletePct = t48DrHyRound2(pct)
	}
	out["desilting"] = gin.H{
		"total": len(desilts), "verified": dVerified, "executing": dExec, "planned": dPlan,
		"planLengthM": t48DrHyRound2(dPlanLen), "actualLengthM": t48DrHyRound2(dActLen),
		"sludgeM3": t48DrHyRound2(dSludge), "completePct": dCompletePct,
	}

	// 2. 第三方施工保护
	var prots []T48DrainThirdPartyProt
	h.DB.Where("plant_id IN ?", plantIDs).Find(&prots)
	var tpRep, tpApp, tpGuard, tpAcc, tpSusp, tpHigh int
	for _, r := range prots {
		if r.RiskLevel == "high" {
			tpHigh++
		}
		switch r.Stage {
		case "reported":
			tpRep++
		case "scheme_approved":
			tpApp++
		case "guardian_on_site":
			tpGuard++
		case "accepted":
			tpAcc++
		case "suspended":
			tpSusp++
		}
	}
	out["thirdParty"] = gin.H{
		"total": len(prots), "reported": tpRep, "schemeApproved": tpApp,
		"activeGuard": tpGuard, "accepted": tpAcc, "suspended": tpSusp, "highRisk": tpHigh,
	}

	// 3. 雨污混错接
	var mcs []T48DrainMisconnection
	h.DB.Where("plant_id IN ?", plantIDs).Find(&mcs)
	var mcFound, mcRect, mcVer int
	var mcCod float64
	for _, r := range mcs {
		switch r.Status {
		case "verified":
			mcVer++
			mcCod += r.EstCodReduceKgD
		case "rectifying":
			mcRect++
		default:
			mcFound++
		}
	}
	var mcClosePct any
	if len(mcs) > 0 {
		mcClosePct = t48DrHyRound2(float64(mcVer) * 100.0 / float64(len(mcs)))
	}
	out["misconnections"] = gin.H{
		"total": len(mcs), "found": mcFound, "rectifying": mcRect, "verified": mcVer,
		"closePct": mcClosePct, "codReduceKgD": t48DrHyRound2(mcCod),
	}

	// 4. 调蓄池与黑臭水体
	var srs []T48DrainStorageRiver
	h.DB.Where("plant_id IN ?", plantIDs).Find(&srs)
	var tTotal, tStandby, tCapture, tFlush int
	var rTotal, rClear, rMild, rSevere int
	riverQuality := make([]gin.H, 0)
	for _, r := range srs {
		if r.RecordKind == "storage_tank" {
			tTotal++
			switch r.StorageMode {
			case "rain_capture":
				tCapture++
			case "post_drain_flush":
				tFlush++
			default:
				tStandby++
			}
		} else {
			rTotal++
			switch r.BlackOdorGrade {
			case "severe":
				rSevere++
			case "mild":
				rMild++
			default:
				rClear++
			}
			riverQuality = append(riverQuality, gin.H{
				"name":           r.AssetName,
				"transparencyCm": r.TransparencyCm,
				"doMgL":          r.DoMgL,
				"nh3nMgL":        r.Nh3nMgL,
				"orpMv":          r.OrpMv,
				"grade":          r.BlackOdorGrade,
			})
		}
	}
	var rClearPct any
	if rTotal > 0 {
		rClearPct = t48DrHyRound2(float64(rClear) * 100.0 / float64(rTotal))
	}
	out["storageRivers"] = gin.H{
		"tankTotal": tTotal, "tankStandby": tStandby, "tankCapture": tCapture, "tankFlush": tFlush,
		"riverTotal": rTotal, "riverClear": rClear, "riverMild": rMild, "riverSevere": rSevere, "riverClearPct": rClearPct,
	}

	// 5. 生态基流
	var ecos []T48HydroEcoFlow
	h.DB.Where("plant_id IN ?", plantIDs).Find(&ecos)
	var eComp, eWarn, eBreach int
	var eRight, eUse float64
	ecoCompare := make([]gin.H, 0, len(ecos))
	for _, r := range ecos {
		eRight += r.WaterRightWanM3
		eUse += r.ActualUseWanM3
		switch r.EcoStatus {
		case "breach":
			eBreach++
		case "warning":
			eWarn++
		default:
			eComp++
		}
		ecoCompare = append(ecoCompare, gin.H{
			"name":       r.ControlSection,
			"minFlow":    r.MinEcoFlowM3S,
			"actualFlow": r.ActualFlowM3S,
			"status":     r.EcoStatus,
		})
	}
	var ePassPct any
	if len(ecos) > 0 {
		ePassPct = t48DrHyRound2(float64(eComp+eWarn) * 100.0 / float64(len(ecos)))
	}
	out["ecoFlows"] = gin.H{
		"total": len(ecos), "compliant": eComp, "warning": eWarn, "breach": eBreach,
		"passRatePct": ePassPct, "waterRightWanM3": t48DrHyRound2(eRight), "actualUseWanM3": t48DrHyRound2(eUse),
	}

	// 6. 巡河与闸泵维养
	var rgs []T48HydroRiverGate
	h.DB.Where("plant_id IN ?", plantIDs).Find(&rgs)
	var rgOpen, rgProc, rgClosed, patrolPend, gatePend int
	var pOpen, pProc, pClosed, gOpen, gProc, gClosed int
	for _, r := range rgs {
		isPatrol := r.ItemKind == "river_patrol"
		switch r.Status {
		case "closed":
			rgClosed++
			if isPatrol {
				pClosed++
			} else {
				gClosed++
			}
		case "processing":
			rgProc++
			if isPatrol {
				pProc++
				patrolPend++
			} else {
				gProc++
				gatePend++
			}
		default:
			rgOpen++
			if isPatrol {
				pOpen++
				patrolPend++
			} else {
				gOpen++
				gatePend++
			}
		}
	}
	out["riverGates"] = gin.H{
		"total": len(rgs), "open": rgOpen, "processing": rgProc, "closed": rgClosed,
		"patrolPending": patrolPend, "gateMaintPending": gatePend,
	}

	// 7. 易涝点一点一策与 CSO 溢流负荷
	var fcs []T49DrainFloodCso
	if h.DB.Migrator().HasTable(&T49DrainFloodCso{}) {
		h.DB.Where("plant_id IN ?", plantIDs).Find(&fcs)
	}
	var fcFlood, fcDep, fcDrain, fcStand, fcClear, fcCso, fcSand int
	var fcOvVol, fcCodLoad, fcPump float64
	floodCsoStat := make([]gin.H, 0, len(fcs))
	for _, r := range fcs {
		fcPump += r.MobilePumpM3H
		fcSand += r.SandbagCount
		if r.RecordType == "cso_outfall" {
			fcCso++
			fcOvVol += r.OverflowVolM3
			fcCodLoad += r.CodLoadKg
			floodCsoStat = append(floodCsoStat, gin.H{
				"name": r.PointName, "type": "cso_outfall",
				"codLoadKg": r.CodLoadKg, "overflowVolM3": r.OverflowVolM3, "pumpM3H": r.MobilePumpM3H,
			})
		} else {
			fcFlood++
			switch r.ResponseStatus {
			case "deployed":
				fcDep++
			case "draining":
				fcDrain++
			case "cleared":
				fcClear++
			default:
				fcStand++
			}
			floodCsoStat = append(floodCsoStat, gin.H{
				"name": r.PointName, "type": "flood_point",
				"maxDepthCm": r.MaxHistDepthCm, "warnDepthCm": r.WarnDepthCm, "pumpM3H": r.MobilePumpM3H,
			})
		}
	}
	out["floodCso"] = gin.H{
		"total": len(fcs), "floodTotal": fcFlood, "floodDeployed": fcDep, "floodDraining": fcDrain,
		"floodStandby": fcStand, "floodCleared": fcClear, "csoTotal": fcCso,
		"totalOverflowVolM3": t48DrHyRound2(fcOvVol), "totalCodLoadKg": t48DrHyRound2(fcCodLoad),
		"totalPumpM3H": t48DrHyRound2(fcPump), "totalSandbags": fcSand,
	}

	// 8. 现代化灌区轮灌配水、渠系利用系数与水费
	var irrs []T49HydroIrrigationPlan
	if h.DB.Migrator().HasTable(&T49HydroIrrigationPlan{}) {
		h.DB.Where("plant_id IN ?", plantIDs).Find(&irrs)
	}
	var irPlan, irRun, irSet, irLeak, irExcess int
	var irArea, irHead, irDeliv, irFee, irEffSum float64
	var irEffCnt int
	irrigationCompare := make([]gin.H, 0, len(irrs))
	for _, r := range irrs {
		irArea += r.IrrAreaWanMu
		irHead += r.HeadIntakeWanM3
		irDeliv += r.TerminalDeliveredWanM3
		irFee += r.TotalWaterFeeWan
		if r.HeadIntakeWanM3 > 0 && r.CanalEfficiency > 0 {
			irEffSum += r.CanalEfficiency
			irEffCnt++
			if r.CanalEfficiency < 0.55 {
				irLeak++
			}
		}
		if r.QuotaWanM3 > 0 && r.TerminalDeliveredWanM3 > r.QuotaWanM3 {
			irExcess++
		}
		switch r.Stage {
		case "settled":
			irSet++
		case "irrigating":
			irRun++
		default:
			irPlan++
		}
		irrigationCompare = append(irrigationCompare, gin.H{
			"name":         r.DistrictName + "·" + r.RotationRound,
			"districtName": r.DistrictName,
			"efficiency":   r.CanalEfficiency,
			"headIntake":   r.HeadIntakeWanM3,
			"delivered":    r.TerminalDeliveredWanM3,
			"quota":        r.QuotaWanM3,
			"feeWan":       r.TotalWaterFeeWan,
			"leakWarn":     r.CanalEfficiency > 0 && r.CanalEfficiency < 0.55,
			"stage":        r.Stage,
		})
	}
	var avgEff any
	if irEffCnt > 0 {
		avgEff = t49DrHyRound4(irEffSum / float64(irEffCnt))
	}
	out["irrigation"] = gin.H{
		"total": len(irrs), "planned": irPlan, "irrigating": irRun, "settled": irSet,
		"avgEfficiency": avgEff, "leakageWarnCount": irLeak, "excessCount": irExcess,
		"totalAreaWanMu": t48DrHyRound2(irArea), "totalHeadIntakeWanM3": t48DrHyRound2(irHead),
		"totalDeliveredWanM3": t48DrHyRound2(irDeliv), "totalWaterFeeWan": t48DrHyRound2(irFee),
	}

	out["charts"] = gin.H{
		"drainProgress": []gin.H{
			{"name": "清淤养护", "done": dVerified, "doing": dExec, "todo": dPlan},
			{"name": "混错接改造", "done": mcVer, "doing": mcRect, "todo": mcFound},
			{"name": "施工保护", "done": tpAcc, "doing": tpGuard + tpApp, "todo": tpRep + tpSusp},
			{"name": "易涝布防", "done": fcClear, "doing": fcDep + fcDrain, "todo": fcStand},
		},
		"riverQuality": riverQuality,
		"ecoCompare":   ecoCompare,
		"riverGateStat": []gin.H{
			{"name": "河湖长巡河", "open": pOpen, "processing": pProc, "closed": pClosed},
			{"name": "闸泵机电维养", "open": gOpen, "processing": gProc, "closed": gClosed},
		},
		"floodCsoStat":      floodCsoStat,
		"irrigationCompare": irrigationCompare,
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 1. 排水管网清淤养护

func (h *H) t48DrHyDesiltingList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainDesiltingOrder{}), "清淤养护台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if ft := strings.TrimSpace(c.Query("facilityType")); ft != "" {
		q = q.Where("facility_type = ?", ft)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("order_code LIKE ? OR road_area LIKE ? OR team_name LIKE ?", like, like, like)
	}
	var list []T48DrainDesiltingOrder
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyDesiltingCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		OrderCode    string  `json:"orderCode"`
		RoadSection  string  `json:"roadSection"`
		FacilityType string  `json:"facilityType"`
		PipeDn       string  `json:"pipeDn"`
		PlanLengthM  float64 `json:"planLengthM"`
		TeamName     string  `json:"teamName"`
		PlannedDate  string  `json:"plannedDate"`
		Status       string  `json:"status"`
		Note         string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "清淤养护计划")
	if !ok {
		return
	}
	road := strings.TrimSpace(in.RoadSection)
	if road == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写清淤路段或片区名称")
		return
	}
	ft := strings.TrimSpace(in.FacilityType)
	if !t48DrHyFacilityTypes[ft] {
		resp.Fail(c, http.StatusBadRequest, "设施类型必须为 sewer_pipe、rain_pipe、manhole 或 gully")
		return
	}
	if in.PlanLengthM <= 0 {
		resp.Fail(c, http.StatusBadRequest, "计划清淤长度必须大于 0 m")
		return
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "planned"
	}
	if status != "planned" && status != "executing" {
		resp.Fail(c, http.StatusBadRequest, "新建清淤计划初始状态仅允许 planned 或 executing")
		return
	}
	code := strings.TrimSpace(in.OrderCode)
	if code == "" {
		code = t48DrHyNextCode("DS")
	}
	plannedDate := strings.TrimSpace(in.PlannedDate)
	if plannedDate == "" {
		plannedDate = t48DrHyTodayStr()
	}
	row := T48DrainDesiltingOrder{
		OrderCode:    t48DrHyClip(code, 48),
		PlantID:      pid,
		RoadSection:  t48DrHyClip(road, 128),
		FacilityType: ft,
		PipeDn:       t48DrHyClip(in.PipeDn, 32),
		PlanLengthM:  t48DrHyRound2(in.PlanLengthM),
		TeamName:     t48DrHyClip(in.TeamName, 64),
		PlannedDate:  t48DrHyClip(plannedDate, 10),
		Status:       status,
		Note:         t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "清淤计划编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyDesiltingVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		ActualLengthM   *float64 `json:"actualLengthM"`
		SludgeM3        *float64 `json:"sludgeM3"`
		DisposalVoucher string   `json:"disposalVoucher"`
		CompletedDate   string   `json:"completedDate"`
		VerifierName    string   `json:"verifierName"`
		Note            string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainDesiltingOrder
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到清淤养护单据")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "清淤养护单据") {
		return
	}
	if row.Status == "verified" {
		resp.Fail(c, http.StatusBadRequest, "该清淤养护单据已完成验收，请勿重复操作")
		return
	}
	if in.ActualLengthM == nil || *in.ActualLengthM <= 0 {
		resp.Fail(c, http.StatusBadRequest, "验收时实清长度必须大于 0 m")
		return
	}
	if in.SludgeM3 == nil || *in.SludgeM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写有效清出淤泥量（不小于 0 m³）")
		return
	}
	voucher := strings.TrimSpace(in.DisposalVoucher)
	if voucher == "" {
		resp.Fail(c, http.StatusBadRequest, "必须填写合规淤泥外运处置联单号，严禁清淤淤泥无联单偷排")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		resp.Fail(c, http.StatusBadRequest, "验收人姓名不能为空")
		return
	}
	doneDate := strings.TrimSpace(in.CompletedDate)
	if doneDate == "" {
		doneDate = t48DrHyTodayStr()
	}
	row.ActualLengthM = t48DrHyRound2(*in.ActualLengthM)
	row.SludgeM3 = t48DrHyRound2(*in.SludgeM3)
	row.DisposalVoucher = t48DrHyClip(voucher, 64)
	row.CompletedDate = t48DrHyClip(doneDate, 10)
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "verified"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "清淤验收保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 2. 第三方施工保护四步受控审批

func (h *H) t48DrHyThirdPartyList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainThirdPartyProt{}), "第三方施工保护台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("stage")); st != "" {
		q = q.Where("prot_stage = ?", st)
	}
	if rl := strings.TrimSpace(c.Query("riskLevel")); rl != "" {
		q = q.Where("risk_level = ?", rl)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("prot_code LIKE ? OR project_name LIKE ? OR constructor_org LIKE ?", like, like, like)
	}
	var list []T48DrainThirdPartyProt
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyThirdPartyCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID          uint    `json:"plantId"`
		ProtCode         string  `json:"protCode"`
		ProjectName      string  `json:"projectName"`
		ConstructorOrg   string  `json:"constructorOrg"`
		AffectedPipeDesc string  `json:"affectedPipeDesc"`
		DistanceToPipeM  float64 `json:"distanceToPipeM"`
		RiskLevel        string  `json:"riskLevel"`
		ApplicantName    string  `json:"applicantName"`
		Note             string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "第三方施工保护申报")
	if !ok {
		return
	}
	proj := strings.TrimSpace(in.ProjectName)
	org := strings.TrimSpace(in.ConstructorOrg)
	pipeDesc := strings.TrimSpace(in.AffectedPipeDesc)
	if proj == "" || org == "" || pipeDesc == "" {
		resp.Fail(c, http.StatusBadRequest, "工程名称、施工单位及受影响管线说明均为必填项")
		return
	}
	if in.DistanceToPipeM < 0 {
		resp.Fail(c, http.StatusBadRequest, "距管线净距不能为负数")
		return
	}
	risk := strings.TrimSpace(in.RiskLevel)
	if risk == "" {
		risk = "medium"
	}
	if !t48DrHyRiskLevels[risk] {
		resp.Fail(c, http.StatusBadRequest, "风险等级必须为 high、medium 或 low")
		return
	}
	applicant := strings.TrimSpace(in.ApplicantName)
	if applicant == "" {
		applicant = t48DrHyActor(c)
	}
	code := strings.TrimSpace(in.ProtCode)
	if code == "" {
		code = t48DrHyNextCode("TP")
	}
	row := T48DrainThirdPartyProt{
		ProtCode:         t48DrHyClip(code, 48),
		PlantID:          pid,
		ProjectName:      t48DrHyClip(proj, 128),
		ConstructorOrg:   t48DrHyClip(org, 128),
		AffectedPipeDesc: t48DrHyClip(pipeDesc, 255),
		DistanceToPipeM:  t48DrHyRound2(in.DistanceToPipeM),
		RiskLevel:        risk,
		ApplicantName:    t48DrHyClip(applicant, 64),
		Stage:            "reported",
		Note:             t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "第三方施工保护编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyApproveScheme(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		ProtSchemeNo   string `json:"protSchemeNo"`
		BriefingRecord string `json:"briefingRecord"`
		ApproverName   string `json:"approverName"`
		Note           string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "reported" {
		resp.Fail(c, http.StatusBadRequest, "仅允许对已申报（reported）单据执行保护方案审批，严禁跳步")
		return
	}
	schemeNo := strings.TrimSpace(in.ProtSchemeNo)
	brief := strings.TrimSpace(in.BriefingRecord)
	if schemeNo == "" || brief == "" {
		resp.Fail(c, http.StatusBadRequest, "保护方案编号与管线现场交底确认记录均为必填项")
		return
	}
	approver := strings.TrimSpace(in.ApproverName)
	if approver == "" {
		approver = t48DrHyActor(c)
	}
	if strings.EqualFold(approver, strings.TrimSpace(row.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "保护方案审批人与申报人不得为同一人")
		return
	}
	row.ProtSchemeNo = t48DrHyClip(schemeNo, 64)
	row.BriefingRecord = t48DrHyClip(brief, 512)
	row.ApproverName = t48DrHyClip(approver, 64)
	row.Stage = "scheme_approved"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "方案审批保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyStartGuard(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		GuardianName string `json:"guardianName"`
		Note         string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "scheme_approved" {
		resp.Fail(c, http.StatusBadRequest, "须先完成保护方案审批（scheme_approved），方可进入进场监护")
		return
	}
	guardian := strings.TrimSpace(in.GuardianName)
	if guardian == "" {
		resp.Fail(c, http.StatusBadRequest, "现场旁站监护人姓名不能为空")
		return
	}
	row.GuardianName = t48DrHyClip(guardian, 64)
	row.Stage = "guardian_on_site"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "进场监护登记失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyCheckin(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		GuardianName   string   `json:"guardianName"`
		CheckinDate    string   `json:"checkinDate"`
		SettlementMm   *float64 `json:"settlementMm"`
		PipeIntact     *bool    `json:"pipeIntact"`
		PhotoVoucherNo string   `json:"photoVoucherNo"`
		FindingNote    string   `json:"findingNote"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "guardian_on_site" {
		resp.Fail(c, http.StatusBadRequest, "仅进场监护中（guardian_on_site）的施工单可执行现场签到")
		return
	}
	if in.SettlementMm != nil && *in.SettlementMm < 0 {
		resp.Fail(c, http.StatusBadRequest, "实测管线沉降值不能为负数")
		return
	}
	guardian := strings.TrimSpace(in.GuardianName)
	if guardian == "" {
		guardian = row.GuardianName
	}
	if guardian == "" {
		guardian = t48DrHyActor(c)
	}
	finding := strings.TrimSpace(in.FindingNote)
	if finding == "" {
		finding = strings.TrimSpace(in.Note)
	}
	pipeIntact := true
	if in.PipeIntact != nil {
		pipeIntact = *in.PipeIntact
	}
	checkinDate := strings.TrimSpace(in.CheckinDate)
	if checkinDate == "" {
		checkinDate = bizNow().Format("2006-01-02 15:04")
	}
	settlement := row.SettlementMm
	if in.SettlementMm != nil {
		settlement = t48DrHyRound2(*in.SettlementMm)
	}
	overLimit := settlement > 20.0
	logRow := T49DrainTpCheckin{
		LogCode:        t48DrHyNextCode("TPL"),
		PlantID:        row.PlantID,
		ProtID:         row.ID,
		ProtCode:       row.ProtCode,
		CheckinDate:    t48DrHyClip(checkinDate, 20),
		GuardianName:   t48DrHyClip(guardian, 64),
		SettlementMm:   settlement,
		PipeIntact:     pipeIntact,
		PhotoVoucherNo: t48DrHyClip(in.PhotoVoucherNo, 64),
		FindingNote:    t48DrHyClip(finding, 512),
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&logRow).Error; err != nil {
			return err
		}
		row.GuardianName = t48DrHyClip(guardian, 64)
		row.CheckinCount++
		if in.SettlementMm != nil {
			row.SettlementMm = settlement
		}
		if finding != "" {
			row.Note = t48DrHyClip(finding, 512)
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "监护签到与沉降日志保存失败")
		return
	}
	resp.OK(c, gin.H{
		"record":    row,
		"log":       logRow,
		"overLimit": overLimit,
		"warning": func() string {
			if overLimit {
				return "实测管线沉降超过 20.0mm 安全红线，请立即责令停工整改并复核管线结构安全！"
			}
			return ""
		}(),
	})
}

func (h *H) t48DrHyThirdPartyAccept(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		SettlementMm *float64 `json:"settlementMm"`
		Note         string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "guardian_on_site" {
		resp.Fail(c, http.StatusBadRequest, "须处于进场监护中（guardian_on_site）方可办理完工复测验收")
		return
	}
	if row.CheckinCount < 1 {
		resp.Fail(c, http.StatusBadRequest, "无现场旁站监护签到记录，禁止直接验收")
		return
	}
	if in.SettlementMm == nil || *in.SettlementMm < 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写有效完工复测管线沉降量（不小于 0 mm）")
		return
	}
	if *in.SettlementMm > 20 {
		resp.Fail(c, http.StatusBadRequest, "完工复测管线沉降量超过 20mm 安全限值，须先整改或责令停工，不可直接通过验收")
		return
	}
	row.SettlementMm = t48DrHyRound2(*in.SettlementMm)
	row.Stage = "accepted"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "完工复测验收保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartySuspend(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		SuspendReason   string `json:"suspendReason"`
		CreateWorkOrder *bool  `json:"createWorkOrder"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage == "accepted" {
		resp.Fail(c, http.StatusBadRequest, "已完工验收单据不可责令停工")
		return
	}
	reason := strings.TrimSpace(in.SuspendReason)
	if reason == "" {
		resp.Fail(c, http.StatusBadRequest, "责令停工必须填写具体停工整改原因")
		return
	}
	createWO := true
	if in.CreateWorkOrder != nil {
		createWO = *in.CreateWorkOrder
	}
	actor := t48DrHyActor(c)
	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		row.Stage = "suspended"
		row.SuspendReason = t48DrHyClip(reason, 512)
		if createWO && tx.Migrator().HasTable(&model.WorkOrder{}) {
			due := bizNow().Add(24 * time.Hour)
			wo := model.WorkOrder{
				Code:     t48DrHyNextWoCode("TP"),
				PlantID:  row.PlantID,
				OrgPath:  t48DrHyOrgPath(tx, row.PlantID),
				Type:     "巡检",
				Title:    t48DrHyClip(fmt.Sprintf("第三方施工停工执法巡查：%s（%s）", row.ProjectName, row.ProtCode), 255),
				Content:  fmt.Sprintf("保护单号：%s\n施工单位：%s\n受影响管线：%s\n停工原因：%s\n下达人：%s", row.ProtCode, row.ConstructorOrg, row.AffectedPipeDesc, reason, actor),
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
			createdWO = &wo
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "停工整改指令下达失败")
		return
	}
	resp.OK(c, gin.H{"record": row, "workOrder": createdWO})
}

// ---------------------------------------------------------------- 3. 雨污混错接排查溯源改造

func (h *H) t48DrHyMisconnList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainMisconnection{}), "雨污混错接台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if mt := strings.TrimSpace(c.Query("misconnType")); mt != "" {
		q = q.Where("misconn_type = ?", mt)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("case_code LIKE ? OR source_unit LIKE ? OR address_desc LIKE ?", like, like, like)
	}
	var list []T48DrainMisconnection
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyMisconnCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID         uint    `json:"plantId"`
		CaseCode        string  `json:"caseCode"`
		DistrictName    string  `json:"districtName"`
		AddressDesc     string  `json:"addressDesc"`
		MisconnType     string  `json:"misconnType"`
		SourceUnit      string  `json:"sourceUnit"`
		EstLeakM3D      float64 `json:"estLeakM3D"`
		EstCodReduceKgD float64 `json:"estCodReduceKgD"`
		DesignPlan      string  `json:"designPlan"`
		RectifyUnit     string  `json:"rectifyUnit"`
		Note            string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "雨污混错接问题")
	if !ok {
		return
	}
	addr := strings.TrimSpace(in.AddressDesc)
	unit := strings.TrimSpace(in.SourceUnit)
	if addr == "" || unit == "" {
		resp.Fail(c, http.StatusBadRequest, "错接位置描述及涉事单位均为必填项")
		return
	}
	mt := strings.TrimSpace(in.MisconnType)
	if !t48DrHyMisconnTypes[mt] {
		resp.Fail(c, http.StatusBadRequest, "混错接类型必须为 sewage_to_rain、rain_to_sewage 或 illegal_direct")
		return
	}
	if in.EstLeakM3D < 0 || in.EstCodReduceKgD < 0 {
		resp.Fail(c, http.StatusBadRequest, "错接水量与 COD 削减量不能为负数")
		return
	}
	code := strings.TrimSpace(in.CaseCode)
	if code == "" {
		code = t48DrHyNextCode("MC")
	}
	row := T48DrainMisconnection{
		CaseCode:        t48DrHyClip(code, 48),
		PlantID:         pid,
		DistrictName:    t48DrHyClip(in.DistrictName, 64),
		AddressDesc:     t48DrHyClip(addr, 255),
		MisconnType:     mt,
		SourceUnit:      t48DrHyClip(unit, 128),
		EstLeakM3D:      t48DrHyRound2(in.EstLeakM3D),
		EstCodReduceKgD: t48DrHyRound2(in.EstCodReduceKgD),
		DesignPlan:      t48DrHyClip(in.DesignPlan, 512),
		RectifyUnit:     t48DrHyClip(in.RectifyUnit, 128),
		WaterTestPassed: false,
		Status:          "found",
		Note:            t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "混错接案件编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyMisconnStartRectify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		DesignPlan  string `json:"designPlan"`
		RectifyUnit string `json:"rectifyUnit"`
		Note        string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainMisconnection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到雨污混错接记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "雨污混错接记录") {
		return
	}
	if row.Status != "found" {
		resp.Fail(c, http.StatusBadRequest, "仅已排查发现（found）的记录可启动工程改造")
		return
	}
	if dp := strings.TrimSpace(in.DesignPlan); dp != "" {
		row.DesignPlan = t48DrHyClip(dp, 512)
	}
	if ru := strings.TrimSpace(in.RectifyUnit); ru != "" {
		row.RectifyUnit = t48DrHyClip(ru, 128)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	row.Status = "rectifying"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "启动改造保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyMisconnVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		WaterTestPassed *bool  `json:"waterTestPassed"`
		VerifierName    string `json:"verifierName"`
		Note            string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainMisconnection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到雨污混错接记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "雨污混错接记录") {
		return
	}
	if row.Status != "rectifying" {
		resp.Fail(c, http.StatusBadRequest, "混错接记录须处于改造中（rectifying）方可验收销号，严禁跳步")
		return
	}
	passed := row.WaterTestPassed
	if in.WaterTestPassed != nil {
		passed = *in.WaterTestPassed
	}
	if !passed {
		resp.Fail(c, http.StatusBadRequest, "未通过通水/闭水试验，禁止验收销号")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		resp.Fail(c, http.StatusBadRequest, "验收销号人姓名不能为空")
		return
	}
	row.WaterTestPassed = true
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "verified"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "混错接销号保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 调蓄池三态调度与黑臭水体治理评估

func (h *H) t48DrHyStorageRiverList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainStorageRiver{}), "调蓄池与黑臭水体台账")
	if !ok {
		return
	}
	if rk := strings.TrimSpace(c.Query("recordKind")); rk != "" {
		q = q.Where("record_kind = ?", rk)
	}
	if gr := strings.TrimSpace(c.Query("grade")); gr != "" {
		q = q.Where("bo_grade = ?", gr)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("record_code LIKE ? OR asset_name LIKE ?", like, like)
	}
	var list []T48DrainStorageRiver
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyStorageRiverCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID        uint    `json:"plantId"`
		RecordCode     string  `json:"recordCode"`
		RecordKind     string  `json:"recordKind"`
		AssetName      string  `json:"assetName"`
		DesignVolM3    float64 `json:"designVolM3"`
		CurrentVolM3   float64 `json:"currentVolM3"`
		StorageMode    string  `json:"storageMode"`
		FlushCompleted bool    `json:"flushCompleted"`
		TransparencyCm float64 `json:"transparencyCm"`
		DoMgL          float64 `json:"doMgL"`
		Nh3nMgL        float64 `json:"nh3nMgL"`
		OrpMv          float64 `json:"orpMv"`
		SampleDate     string  `json:"sampleDate"`
		OperatorName   string  `json:"operatorName"`
		Note           string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "调蓄池或河道断面")
	if !ok {
		return
	}
	rk := strings.TrimSpace(in.RecordKind)
	if !t48DrHyRecordKinds[rk] {
		resp.Fail(c, http.StatusBadRequest, "记录类型必须为 storage_tank 或 black_odorous_river")
		return
	}
	name := strings.TrimSpace(in.AssetName)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "调蓄池或河道断面名称不能为空")
		return
	}
	code := strings.TrimSpace(in.RecordCode)
	if code == "" {
		code = t48DrHyNextCode("SR")
	}
	sampleDate := strings.TrimSpace(in.SampleDate)
	if sampleDate == "" {
		sampleDate = t48DrHyTodayStr()
	}
	op := strings.TrimSpace(in.OperatorName)
	if op == "" {
		op = t48DrHyActor(c)
	}
	row := T48DrainStorageRiver{
		RecordCode:   t48DrHyClip(code, 48),
		PlantID:      pid,
		RecordKind:   rk,
		AssetName:    t48DrHyClip(name, 128),
		SampleDate:   t48DrHyClip(sampleDate, 10),
		OperatorName: t48DrHyClip(op, 64),
		Note:         t48DrHyClip(in.Note, 512),
	}
	if rk == "storage_tank" {
		if in.DesignVolM3 <= 0 {
			resp.Fail(c, http.StatusBadRequest, "调蓄池有效容积必须大于 0 m³")
			return
		}
		if in.CurrentVolM3 < 0 || in.CurrentVolM3 > in.DesignVolM3 {
			resp.Fail(c, http.StatusBadRequest, "当前蓄水量须介于 0 与设计有效容积之间")
			return
		}
		mode := strings.TrimSpace(in.StorageMode)
		if mode == "" {
			mode = "dry_standby"
		}
		if !t48DrHyStorageModes[mode] {
			resp.Fail(c, http.StatusBadRequest, "调蓄池运行模式必须为 dry_standby、rain_capture 或 post_drain_flush")
			return
		}
		if mode == "dry_standby" && in.CurrentVolM3 > in.DesignVolM3*0.05+1e-9 {
			resp.Fail(c, http.StatusBadRequest, "旱季空池待命状态下当前蓄水量不得超过设计容积的 5%")
			return
		}
		row.DesignVolM3 = t48DrHyRound2(in.DesignVolM3)
		row.CurrentVolM3 = t48DrHyRound2(in.CurrentVolM3)
		row.StorageMode = mode
		row.FlushCompleted = in.FlushCompleted
		if mode == "dry_standby" {
			row.FlushCompleted = true
		}
	} else {
		if in.TransparencyCm < 0 || in.DoMgL < 0 || in.Nh3nMgL < 0 {
			resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧及氨氮实测值不能为负数")
			return
		}
		row.TransparencyCm = t48DrHyRound2(in.TransparencyCm)
		row.DoMgL = t48DrHyRound2(in.DoMgL)
		row.Nh3nMgL = t48DrHyRound2(in.Nh3nMgL)
		row.OrpMv = t48DrHyRound2(in.OrpMv)
		// 严格由服务端按住建部标准自动判定，绝不采信前端传入等级
		row.BlackOdorGrade = t48DrHyCalcBlackOdorGrade(row.TransparencyCm, row.DoMgL, row.Nh3nMgL, row.OrpMv)
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "调蓄池/河道记录编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyStorageSwitchMode(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		StorageMode    string   `json:"storageMode"`
		CurrentVolM3   *float64 `json:"currentVolM3"`
		FlushCompleted *bool    `json:"flushCompleted"`
		OperatorName   string   `json:"operatorName"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainStorageRiver
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到调蓄池记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "调蓄池记录") {
		return
	}
	if row.RecordKind != "storage_tank" {
		resp.Fail(c, http.StatusBadRequest, "该记录不是调蓄池设施，不支持模式切换")
		return
	}
	target := strings.TrimSpace(in.StorageMode)
	if !t48DrHyStorageModes[target] {
		resp.Fail(c, http.StatusBadRequest, "目标模式必须为 dry_standby、rain_capture 或 post_drain_flush")
		return
	}
	curVol := row.CurrentVolM3
	if in.CurrentVolM3 != nil {
		curVol = *in.CurrentVolM3
	}
	if curVol < 0 || curVol > row.DesignVolM3 {
		resp.Fail(c, http.StatusBadRequest, "当前蓄水量不得为负且不得超过设计有效容积")
		return
	}
	flushDone := row.FlushCompleted
	if in.FlushCompleted != nil {
		flushDone = *in.FlushCompleted
	}
	// 硬门禁：严禁从 rain_capture 跳过 post_drain_flush 直接切回 dry_standby
	if row.StorageMode == "rain_capture" && target == "dry_standby" {
		resp.Fail(c, http.StatusBadRequest, "严禁从降雨截流蓄水跳过雨后抽排冲洗直接切回旱季空池待命")
		return
	}
	// 硬门禁：切回 dry_standby 须满足冲洗完成且余水 ≤ 5% 设计容积
	if target == "dry_standby" {
		if !flushDone {
			resp.Fail(c, http.StatusBadRequest, "须完成雨后清淤冲洗后方可恢复旱季空池待命")
			return
		}
		if curVol > row.DesignVolM3*0.05+1e-9 {
			resp.Fail(c, http.StatusBadRequest, "当前余水量超过设计容积 5%，未抽空待命禁止切回旱季空池待命")
			return
		}
	}
	if target == "rain_capture" && row.StorageMode != "rain_capture" {
		flushDone = false
	}
	row.StorageMode = target
	row.CurrentVolM3 = t48DrHyRound2(curVol)
	row.FlushCompleted = flushDone
	if op := strings.TrimSpace(in.OperatorName); op != "" {
		row.OperatorName = t48DrHyClip(op, 64)
	} else {
		row.OperatorName = t48DrHyActor(c)
	}
	row.SampleDate = t48DrHyTodayStr()
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "调蓄池模式切换失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyRiverSample(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		TransparencyCm *float64 `json:"transparencyCm"`
		DoMgL          *float64 `json:"doMgL"`
		Nh3nMgL        *float64 `json:"nh3nMgL"`
		OrpMv          *float64 `json:"orpMv"`
		SampleDate     string   `json:"sampleDate"`
		OperatorName   string   `json:"operatorName"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainStorageRiver
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到黑臭水体监测断面")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "黑臭水体监测断面") {
		return
	}
	if row.RecordKind != "black_odorous_river" {
		resp.Fail(c, http.StatusBadRequest, "该记录不是河道水质断面，不支持黑臭水体采样评估")
		return
	}
	if in.TransparencyCm == nil || in.DoMgL == nil || in.Nh3nMgL == nil || in.OrpMv == nil {
		resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧、氨氮与 ORP 四项实测指标必须齐全")
		return
	}
	if *in.TransparencyCm < 0 || *in.DoMgL < 0 || *in.Nh3nMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧与氨氮实测值不能为负数")
		return
	}
	row.TransparencyCm = t48DrHyRound2(*in.TransparencyCm)
	row.DoMgL = t48DrHyRound2(*in.DoMgL)
	row.Nh3nMgL = t48DrHyRound2(*in.Nh3nMgL)
	row.OrpMv = t48DrHyRound2(*in.OrpMv)
	row.BlackOdorGrade = t48DrHyCalcBlackOdorGrade(row.TransparencyCm, row.DoMgL, row.Nh3nMgL, row.OrpMv)
	if sd := strings.TrimSpace(in.SampleDate); sd != "" {
		row.SampleDate = t48DrHyClip(sd, 10)
	} else {
		row.SampleDate = t48DrHyTodayStr()
	}
	if op := strings.TrimSpace(in.OperatorName); op != "" {
		row.OperatorName = t48DrHyClip(op, 64)
	} else {
		row.OperatorName = t48DrHyActor(c)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "黑臭水体采样评估保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 5. 流域取水权与生态基流保障

func (h *H) t48DrHyEcoFlowList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48HydroEcoFlow{}), "取水权与生态基流台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("ecoStatus")); st != "" {
		q = q.Where("eco_status = ?", st)
	}
	if pd := strings.TrimSpace(c.Query("period")); pd != "" {
		q = q.Where("stat_period = ?", pd)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("flow_code LIKE ? OR basin_or_river LIKE ? OR ctrl_point LIKE ?", like, like, like)
	}
	var list []T48HydroEcoFlow
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyEcoFlowCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID         uint    `json:"plantId"`
		FlowCode        string  `json:"flowCode"`
		BasinOrRiver    string  `json:"basinOrRiver"`
		ControlSection  string  `json:"controlSection"`
		WaterRightWanM3 float64 `json:"waterRightWanM3"`
		ActualUseWanM3  float64 `json:"actualUseWanM3"`
		MinEcoFlowM3S   float64 `json:"minEcoFlowM3S"`
		ActualFlowM3S   float64 `json:"actualFlowM3S"`
		DispatchMeasure string  `json:"dispatchMeasure"`
		Period          string  `json:"period"`
		RecorderName    string  `json:"recorderName"`
		Note            string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "取水权与生态基流记录")
	if !ok {
		return
	}
	basin := strings.TrimSpace(in.BasinOrRiver)
	ctrl := strings.TrimSpace(in.ControlSection)
	if basin == "" || ctrl == "" {
		resp.Fail(c, http.StatusBadRequest, "流域/河湖名称与考核断面名称均为必填项")
		return
	}
	if in.MinEcoFlowM3S <= 0 || in.ActualFlowM3S < 0 {
		resp.Fail(c, http.StatusBadRequest, "核定生态基流必须大于 0 m³/s，且实测流量不能为负")
		return
	}
	if in.WaterRightWanM3 < 0 || in.ActualUseWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "取水权总量与实际取水量不能为负")
		return
	}
	ecoStatus, ratePct := t48DrHyCalcEcoStatus(in.MinEcoFlowM3S, in.ActualFlowM3S)
	code := strings.TrimSpace(in.FlowCode)
	if code == "" {
		code = t48DrHyNextCode("EF")
	}
	period := strings.TrimSpace(in.Period)
	if period == "" {
		period = t48DrHyMonthStr()
	}
	rec := strings.TrimSpace(in.RecorderName)
	if rec == "" {
		rec = t48DrHyActor(c)
	}
	row := T48HydroEcoFlow{
		FlowCode:         t48DrHyClip(code, 48),
		PlantID:          pid,
		BasinOrRiver:     t48DrHyClip(basin, 128),
		ControlSection:   t48DrHyClip(ctrl, 128),
		WaterRightWanM3:  t48DrHyRound2(in.WaterRightWanM3),
		ActualUseWanM3:   t48DrHyRound2(in.ActualUseWanM3),
		MinEcoFlowM3S:    t48DrHyRound2(in.MinEcoFlowM3S),
		ActualFlowM3S:    t48DrHyRound2(in.ActualFlowM3S),
		GuaranteeRatePct: ratePct,
		EcoStatus:        ecoStatus,
		DispatchMeasure:  t48DrHyClip(in.DispatchMeasure, 512),
		Period:           t48DrHyClip(period, 16),
		RecorderName:     t48DrHyClip(rec, 64),
		Note:             t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "生态基流记录编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyEcoFlowDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		DispatchMeasure string   `json:"dispatchMeasure"`
		ActualFlowM3S   *float64 `json:"actualFlowM3S"`
		RecorderName    string   `json:"recorderName"`
		Note            string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroEcoFlow
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到生态基流考核断面")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "生态基流考核断面") {
		return
	}
	measure := strings.TrimSpace(in.DispatchMeasure)
	if measure == "" {
		resp.Fail(c, http.StatusBadRequest, "执行生态补水调度必须填写具体补水/开闸保障措施")
		return
	}
	if in.ActualFlowM3S != nil {
		if *in.ActualFlowM3S < 0 {
			resp.Fail(c, http.StatusBadRequest, "实测生态下泄流量不能为负数")
			return
		}
		row.ActualFlowM3S = t48DrHyRound2(*in.ActualFlowM3S)
	}
	ecoStatus, ratePct := t48DrHyCalcEcoStatus(row.MinEcoFlowM3S, row.ActualFlowM3S)
	// 已填写补水调度措施时，若实测流量仍未完全恢复，由 breach 缓解为 warning，达标后为 compliant
	if ecoStatus == "breach" {
		ecoStatus = "warning"
	}
	row.GuaranteeRatePct = ratePct
	row.EcoStatus = ecoStatus
	row.DispatchMeasure = t48DrHyClip(measure, 512)
	if rec := strings.TrimSpace(in.RecorderName); rec != "" {
		row.RecorderName = t48DrHyClip(rec, 64)
	} else {
		row.RecorderName = t48DrHyActor(c)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生态补水调度保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 6. 河湖长巡河与闸泵维养

func (h *H) t48DrHyRiverGateList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48HydroRiverGate{}), "河湖长巡河与闸泵维养台账")
	if !ok {
		return
	}
	if ik := strings.TrimSpace(c.Query("itemKind")); ik != "" {
		q = q.Where("item_kind = ?", ik)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("item_code LIKE ? OR river_or_station LIKE ? OR issue_or_task_title LIKE ?", like, like, like)
	}
	var list []T48HydroRiverGate
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyRiverGateCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID            uint   `json:"plantId"`
		ItemCode           string `json:"itemCode"`
		ItemKind           string `json:"itemKind"`
		RiverOrStationName string `json:"riverOrStationName"`
		ChiefOrMaintainer  string `json:"chiefOrMaintainer"`
		IssueOrTaskTitle   string `json:"issueOrTaskTitle"`
		Severity           string `json:"severity"`
		PatrolOrMaintDate  string `json:"patrolOrMaintDate"`
		DueDate            string `json:"dueDate"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "巡河/闸泵任务")
	if !ok {
		return
	}
	ik := strings.TrimSpace(in.ItemKind)
	if !t48DrHyItemKinds[ik] {
		resp.Fail(c, http.StatusBadRequest, "任务类型必须为 river_patrol 或 gate_maint")
		return
	}
	target := strings.TrimSpace(in.RiverOrStationName)
	title := strings.TrimSpace(in.IssueOrTaskTitle)
	if target == "" || title == "" {
		resp.Fail(c, http.StatusBadRequest, "河道/闸泵站名称与问题/维养项目均为必填项")
		return
	}
	sev := strings.TrimSpace(in.Severity)
	if sev == "" {
		sev = "medium"
	}
	if !t48DrHyRiskLevels[sev] {
		resp.Fail(c, http.StatusBadRequest, "严重程度必须为 high、medium 或 low")
		return
	}
	code := strings.TrimSpace(in.ItemCode)
	if code == "" {
		code = t48DrHyNextCode("RG")
	}
	pDate := strings.TrimSpace(in.PatrolOrMaintDate)
	if pDate == "" {
		pDate = t48DrHyTodayStr()
	}
	dueDate := strings.TrimSpace(in.DueDate)
	if dueDate == "" {
		dueDate = bizNow().AddDate(0, 0, 7).Format("2006-01-02")
	}
	row := T48HydroRiverGate{
		ItemCode:           t48DrHyClip(code, 48),
		PlantID:            pid,
		ItemKind:           ik,
		RiverOrStationName: t48DrHyClip(target, 128),
		ChiefOrMaintainer:  t48DrHyClip(in.ChiefOrMaintainer, 64),
		IssueOrTaskTitle:   t48DrHyClip(title, 255),
		Severity:           sev,
		PatrolOrMaintDate:  t48DrHyClip(pDate, 10),
		DueDate:            t48DrHyClip(dueDate, 10),
		Status:             "open",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "巡河/闸泵任务编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyRiverGateDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		Assignee        string `json:"assignee"`
		DueDate         string `json:"dueDate"`
		CreateWorkOrder *bool  `json:"createWorkOrder"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroRiverGate
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到巡河/闸泵任务")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "巡河/闸泵任务") {
		return
	}
	if row.Status != "open" {
		resp.Fail(c, http.StatusBadRequest, "仅待交办（open）任务可派发处置工单")
		return
	}
	createWO := true
	if in.CreateWorkOrder != nil {
		createWO = *in.CreateWorkOrder
	}
	actor := t48DrHyActor(c)
	woType := "巡检"
	if row.ItemKind == "gate_maint" {
		woType = "保养"
	}
	prio := 2
	if row.Severity == "high" {
		prio = 1
	} else if row.Severity == "low" {
		prio = 3
	}
	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		row.Status = "processing"
		if dd := strings.TrimSpace(in.DueDate); dd != "" {
			row.DueDate = t48DrHyClip(dd, 10)
		}
		if createWO && tx.Migrator().HasTable(&model.WorkOrder{}) {
			due := bizNow().Add(72 * time.Hour)
			assignee := strings.TrimSpace(in.Assignee)
			if assignee == "" {
				assignee = row.ChiefOrMaintainer
			}
			wo := model.WorkOrder{
				Code:     t48DrHyNextWoCode("RG"),
				PlantID:  row.PlantID,
				OrgPath:  t48DrHyOrgPath(tx, row.PlantID),
				Type:     woType,
				Title:    t48DrHyClip(fmt.Sprintf("%s：%s", row.RiverOrStationName, row.IssueOrTaskTitle), 255),
				Content:  fmt.Sprintf("任务编号：%s\n类型：%s\n责任主体：%s\n内容：%s\n派发人：%s", row.ItemCode, woType, assignee, row.IssueOrTaskTitle, actor),
				Priority: prio,
				Status:   "pending",
				Assignee: t48DrHyClip(assignee, 64),
				Creator:  actor,
				DueAt:    &due,
			}
			if err := tx.Create(&wo).Error; err != nil {
				return err
			}
			row.WorkOrderID = wo.ID
			row.WorkOrderCode = wo.Code
			createdWO = &wo
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "交办派单失败")
		return
	}
	resp.OK(c, gin.H{"record": row, "workOrder": createdWO})
}

func (h *H) t48DrHyRiverGateClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		RectifyMeasure string `json:"rectifyMeasure"`
		PhotoVoucherNo string `json:"photoVoucherNo"`
		VerifierName   string `json:"verifierName"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroRiverGate
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到巡河/闸泵任务")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "巡河/闸泵任务") {
		return
	}
	if row.Status != "processing" {
		resp.Fail(c, http.StatusBadRequest, "须先交办进入处置中（processing），严禁从待交办跳步直接销号验收")
		return
	}
	measure := strings.TrimSpace(in.RectifyMeasure)
	photo := strings.TrimSpace(in.PhotoVoucherNo)
	if measure == "" || photo == "" {
		resp.Fail(c, http.StatusBadRequest, "整改/维养记录与现场复核影像编号均为必填项")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		verifier = t48DrHyActor(c)
	}
	row.RectifyMeasure = t48DrHyClip(measure, 512)
	row.PhotoVoucherNo = t48DrHyClip(photo, 64)
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "closed"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "销号验收保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- T49 深度业务接口：详情聚合、易涝点/CSO 与现代化灌区轮灌配水

func (h *H) t49DrHyDesiltingDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48DrainDesiltingOrder
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到清淤养护单据")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "清淤养护单据") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	var completePct float64
	if row.PlanLengthM > 0 {
		completePct = t48DrHyRound2(math.Min(100, row.ActualLengthM*100.0/row.PlanLengthM))
	}
	var sludgePer100m float64
	if row.ActualLengthM > 0 {
		sludgePer100m = t48DrHyRound2(row.SludgeM3 * 100.0 / row.ActualLengthM)
	}
	resp.OK(c, gin.H{
		"record":        row,
		"completePct":   completePct,
		"sludgePer100m": sludgePer100m,
		"voucherBound":  strings.TrimSpace(row.DisposalVoucher) != "",
	})
}

func (h *H) t49DrHyThirdPartyDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	var logs []T49DrainTpCheckin
	if h.DB.Migrator().HasTable(&T49DrainTpCheckin{}) {
		h.DB.Where("prot_id = ?", row.ID).Order("checkin_date asc, id asc").Find(&logs)
	}
	maxSettlement := row.SettlementMm
	overLimitCount := 0
	for _, lg := range logs {
		if lg.SettlementMm > maxSettlement {
			maxSettlement = lg.SettlementMm
		}
		if lg.SettlementMm > 20.0 {
			overLimitCount++
		}
	}
	resp.OK(c, gin.H{
		"record":         row,
		"logs":           logs,
		"maxSettlement":  t48DrHyRound2(maxSettlement),
		"limitMm":        20.0,
		"overLimitCount": overLimitCount,
	})
}

func (h *H) t49DrHyMisconnDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48DrainMisconnection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到雨污混错接记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "雨污混错接记录") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	resp.OK(c, gin.H{
		"record":           row,
		"annualLeakM3":     t48DrHyRound2(row.EstLeakM3D * 365),
		"annualCodReduceT": t48DrHyRound2(row.EstCodReduceKgD * 365 / 1000.0),
	})
}

func (h *H) t49DrHyStorageRiverDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48DrainStorageRiver
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到调蓄池或黑臭水体记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "调蓄池或黑臭水体记录") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	out := gin.H{"record": row}
	if row.RecordKind == "storage_tank" {
		var ratioPct float64
		if row.DesignVolM3 > 0 {
			ratioPct = t48DrHyRound2(row.CurrentVolM3 * 100.0 / row.DesignVolM3)
		}
		out["fillRatioPct"] = ratioPct
		out["emptyLimitM3"] = t48DrHyRound2(row.DesignVolM3 * 0.05)
		out["remainCapM3"] = t48DrHyRound2(math.Max(0, row.DesignVolM3-row.CurrentVolM3))
		out["stateRules"] = []gin.H{
			{"mode": "dry_standby", "name": "旱季空池待命", "rule": "余水量 ≤ 设计容积 5%，且已完成雨后门式冲洗。"},
			{"mode": "rain_capture", "name": "降雨截流蓄水", "rule": "拦截初期雨污合流径流，严禁跳过冲洗直接恢复待命。"},
			{"mode": "post_drain_flush", "name": "雨后抽排冲洗", "rule": "抽排至污水厂并高压冲洗池底淤泥，完成后方可切换待命。"},
		}
	} else {
		out["standardRef"] = "住建部《城市黑臭水体整治工作指南》"
		out["thresholds"] = t49DrHyRiverThresholdItems(row)
	}
	resp.OK(c, out)
}

func (h *H) t49DrHyFloodCsoList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T49DrainFloodCso{}), "易涝点与CSO溢流口台账")
	if !ok {
		return
	}
	if rt := strings.TrimSpace(c.Query("recordType")); rt != "" {
		q = q.Where("record_type = ?", rt)
	}
	if st := strings.TrimSpace(c.Query("responseStatus")); st != "" {
		q = q.Where("response_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("record_code LIKE ? OR point_name LIKE ? OR district_name LIKE ? OR duty_leader LIKE ?", like, like, like, like)
	}
	var list []T49DrainFloodCso
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t49DrHyFloodCsoDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T49DrainFloodCso
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到易涝点或CSO溢流口记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "易涝点或CSO溢流口记录") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	resp.OK(c, gin.H{
		"record":      row,
		"codFormula":  "COD 负荷(kg) = 溢流总量(m³) × 溢流实测 COD(mg/L) ÷ 1000",
		"calcPreview": fmt.Sprintf("%.2f m³ × %.2f mg/L ÷ 1000 = %.2f kg", row.OverflowVolM3, row.OverflowCodMgL, row.CodLoadKg),
	})
}

func (h *H) t49DrHyFloodCsoCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID              uint    `json:"plantId"`
		RecordCode           string  `json:"recordCode"`
		RecordType           string  `json:"recordType"`
		PointName            string  `json:"pointName"`
		DistrictName         string  `json:"districtName"`
		ElevationM           float64 `json:"elevationM"`
		WarnDepthCm          float64 `json:"warnDepthCm"`
		MaxHistDepthCm       float64 `json:"maxHistDepthCm"`
		MobilePumpM3H        float64 `json:"mobilePumpM3H"`
		SandbagCount         int     `json:"sandbagCount"`
		DutyLeader           string  `json:"dutyLeader"`
		OnePointPlan         string  `json:"onePointPlan"`
		RainfallMm           float64 `json:"rainfallMm"`
		OverflowMin          float64 `json:"overflowMin"`
		OverflowVolM3        float64 `json:"overflowVolM3"`
		OverflowCodMgL       float64 `json:"overflowCodMgL"`
		ResponseStatus       string  `json:"responseStatus"`
		LastDrillOrEventDate string  `json:"lastDrillOrEventDate"`
		Note                 string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "易涝点或CSO溢流口")
	if !ok {
		return
	}
	rt := strings.TrimSpace(in.RecordType)
	if !t49DrHyFloodTypes[rt] {
		resp.Fail(c, http.StatusBadRequest, "点位类型必须为 flood_point 或 cso_outfall")
		return
	}
	pointName := strings.TrimSpace(in.PointName)
	if pointName == "" {
		resp.Fail(c, http.StatusBadRequest, "易涝点或溢流口名称不能为空")
		return
	}
	if in.OverflowVolM3 < 0 || in.OverflowCodMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "溢流总量与溢流 COD 浓度不能为负数")
		return
	}
	if in.RainfallMm < 0 || in.OverflowMin < 0 || in.WarnDepthCm < 0 || in.MaxHistDepthCm < 0 || in.MobilePumpM3H < 0 || in.SandbagCount < 0 {
		resp.Fail(c, http.StatusBadRequest, "降雨量、历时、积水深度及防汛物资数量不能为负数")
		return
	}
	rs := strings.TrimSpace(in.ResponseStatus)
	if rs == "" {
		rs = "standby"
	}
	if !t49DrHyRespStatuses[rs] {
		resp.Fail(c, http.StatusBadRequest, "响应状态必须为 standby、deployed、draining 或 cleared")
		return
	}
	if rt == "flood_point" && rs == "deployed" && (strings.TrimSpace(in.DutyLeader) == "" || strings.TrimSpace(in.OnePointPlan) == "") {
		resp.Fail(c, http.StatusBadRequest, "易涝点启动布防必须明确包保责任人与“一点一策”处置方案")
		return
	}
	code := strings.TrimSpace(in.RecordCode)
	if code == "" {
		prefix := "FP"
		if rt == "cso_outfall" {
			prefix = "CSO"
		}
		code = t48DrHyNextCode(prefix)
	}
	evDate := strings.TrimSpace(in.LastDrillOrEventDate)
	if evDate == "" {
		evDate = t48DrHyTodayStr()
	}
	row := T49DrainFloodCso{
		RecordCode:           t48DrHyClip(code, 48),
		PlantID:              pid,
		RecordType:           rt,
		PointName:            t48DrHyClip(pointName, 128),
		DistrictName:         t48DrHyClip(in.DistrictName, 64),
		ElevationM:           t48DrHyRound2(in.ElevationM),
		WarnDepthCm:          t48DrHyRound2(in.WarnDepthCm),
		MaxHistDepthCm:       t48DrHyRound2(in.MaxHistDepthCm),
		MobilePumpM3H:        t48DrHyRound2(in.MobilePumpM3H),
		SandbagCount:         in.SandbagCount,
		DutyLeader:           t48DrHyClip(in.DutyLeader, 64),
		OnePointPlan:         t48DrHyClip(in.OnePointPlan, 1000),
		RainfallMm:           t48DrHyRound2(in.RainfallMm),
		OverflowMin:          t48DrHyRound2(in.OverflowMin),
		OverflowVolM3:        t48DrHyRound2(in.OverflowVolM3),
		OverflowCodMgL:       t48DrHyRound2(in.OverflowCodMgL),
		CodLoadKg:            t49DrHyCalcCodLoadKg(in.OverflowVolM3, in.OverflowCodMgL),
		ResponseStatus:       rs,
		LastDrillOrEventDate: t48DrHyClip(evDate, 10),
		Note:                 t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "点位编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t49DrHyFloodCsoDeploy(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		DutyLeader     string   `json:"dutyLeader"`
		OnePointPlan   string   `json:"onePointPlan"`
		MobilePumpM3H  *float64 `json:"mobilePumpM3H"`
		SandbagCount   *int     `json:"sandbagCount"`
		ResponseStatus string   `json:"responseStatus"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T49DrainFloodCso
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到易涝点或CSO溢流口记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "易涝点或CSO溢流口记录") {
		return
	}
	leader := strings.TrimSpace(in.DutyLeader)
	if leader == "" {
		leader = strings.TrimSpace(row.DutyLeader)
	}
	plan := strings.TrimSpace(in.OnePointPlan)
	if plan == "" {
		plan = strings.TrimSpace(row.OnePointPlan)
	}
	if leader == "" || plan == "" {
		resp.Fail(c, http.StatusBadRequest, "启动防汛布防须具备“一点一策”包保责任人与处置方案要点")
		return
	}
	target := strings.TrimSpace(in.ResponseStatus)
	if target == "" {
		target = "deployed"
	}
	if !t49DrHyRespStatuses[target] {
		resp.Fail(c, http.StatusBadRequest, "目标状态必须为 standby、deployed、draining 或 cleared")
		return
	}
	if in.MobilePumpM3H != nil {
		if *in.MobilePumpM3H < 0 {
			resp.Fail(c, http.StatusBadRequest, "移动泵车排涝能力不能为负数")
			return
		}
		row.MobilePumpM3H = t48DrHyRound2(*in.MobilePumpM3H)
	}
	if in.SandbagCount != nil {
		if *in.SandbagCount < 0 {
			resp.Fail(c, http.StatusBadRequest, "防汛沙袋数量不能为负数")
			return
		}
		row.SandbagCount = *in.SandbagCount
	}
	row.DutyLeader = t48DrHyClip(leader, 64)
	row.OnePointPlan = t48DrHyClip(plan, 1000)
	row.ResponseStatus = target
	row.LastDrillOrEventDate = t48DrHyTodayStr()
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "防汛布防状态更新失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t49DrHyFloodCsoRecordEvent(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		RainfallMm           *float64 `json:"rainfallMm"`
		OverflowMin          *float64 `json:"overflowMin"`
		OverflowVolM3        *float64 `json:"overflowVolM3"`
		OverflowCodMgL       *float64 `json:"overflowCodMgL"`
		ResponseStatus       string   `json:"responseStatus"`
		LastDrillOrEventDate string   `json:"lastDrillOrEventDate"`
		Note                 string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T49DrainFloodCso
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到易涝点或CSO溢流口记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "易涝点或CSO溢流口记录") {
		return
	}
	if in.OverflowVolM3 == nil || in.OverflowCodMgL == nil {
		resp.Fail(c, http.StatusBadRequest, "登记溢流事件须填写溢流总量(m³)与实测 COD(mg/L)")
		return
	}
	if *in.OverflowVolM3 < 0 || *in.OverflowCodMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "溢流总量与溢流 COD 浓度不能为负数")
		return
	}
	if in.RainfallMm != nil {
		if *in.RainfallMm < 0 {
			resp.Fail(c, http.StatusBadRequest, "场次降雨量不能为负数")
			return
		}
		row.RainfallMm = t48DrHyRound2(*in.RainfallMm)
	}
	if in.OverflowMin != nil {
		if *in.OverflowMin < 0 {
			resp.Fail(c, http.StatusBadRequest, "溢流历时不能为负数")
			return
		}
		row.OverflowMin = t48DrHyRound2(*in.OverflowMin)
	}
	row.OverflowVolM3 = t48DrHyRound2(*in.OverflowVolM3)
	row.OverflowCodMgL = t48DrHyRound2(*in.OverflowCodMgL)
	row.CodLoadKg = t49DrHyCalcCodLoadKg(row.OverflowVolM3, row.OverflowCodMgL)
	if rs := strings.TrimSpace(in.ResponseStatus); rs != "" {
		if !t49DrHyRespStatuses[rs] {
			resp.Fail(c, http.StatusBadRequest, "响应状态必须为 standby、deployed、draining 或 cleared")
			return
		}
		row.ResponseStatus = rs
	}
	if ev := strings.TrimSpace(in.LastDrillOrEventDate); ev != "" {
		row.LastDrillOrEventDate = t48DrHyClip(ev, 10)
	} else {
		row.LastDrillOrEventDate = t48DrHyTodayStr()
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "CSO溢流事件保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t49DrHyEcoFlowDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48HydroEcoFlow
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到生态基流考核断面")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "生态基流考核断面") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	var quotaUsePct float64
	if row.WaterRightWanM3 > 0 {
		quotaUsePct = t48DrHyRound2(row.ActualUseWanM3 * 100.0 / row.WaterRightWanM3)
	}
	resp.OK(c, gin.H{
		"record":      row,
		"quotaUsePct": quotaUsePct,
		"quotaLeft":   t48DrHyRound2(row.WaterRightWanM3 - row.ActualUseWanM3),
		"flowGapM3S":  t48DrHyRound2(row.ActualFlowM3S - row.MinEcoFlowM3S),
		"warnBandM3S": t48DrHyRound2(row.MinEcoFlowM3S * 1.1),
	})
}

func (h *H) t49DrHyRiverGateDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T48HydroRiverGate
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到巡河/闸泵任务")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "巡河/闸泵任务") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	var wo *model.WorkOrder
	if row.WorkOrderID > 0 && h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var w model.WorkOrder
		if err := h.DB.First(&w, row.WorkOrderID).Error; err == nil {
			wo = &w
		}
	}
	resp.OK(c, gin.H{
		"record":    row,
		"workOrder": wo,
	})
}

func (h *H) t49DrHyIrrList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T49HydroIrrigationPlan{}), "现代化灌区轮灌配水台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("stage")); st != "" {
		q = q.Where("plan_stage = ?", st)
	}
	if dl := strings.TrimSpace(c.Query("droughtLevel")); dl != "" {
		q = q.Where("drought_level = ?", dl)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("plan_code LIKE ? OR district_name LIKE ? OR canal_hierarchy LIKE ? OR crop_type LIKE ?", like, like, like, like)
	}
	var list []T49HydroIrrigationPlan
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t49DrHyIrrDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var row T49HydroIrrigationPlan
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到灌区轮灌配水计划")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "灌区轮灌配水计划") {
		return
	}
	pm := t48DrHyPlantMap(h.DB, []uint{row.PlantID})
	row.PlantName = pm[row.PlantID]
	lossWanM3 := t48DrHyRound2(math.Max(0, row.HeadIntakeWanM3-row.TerminalDeliveredWanM3))
	excessWanM3 := 0.0
	baseVol := row.TerminalDeliveredWanM3
	if row.QuotaWanM3 > 0 && row.TerminalDeliveredWanM3 > row.QuotaWanM3 {
		baseVol = row.QuotaWanM3
		excessWanM3 = t48DrHyRound2(row.TerminalDeliveredWanM3 - row.QuotaWanM3)
	}
	baseFeeWan := t48DrHyRound2(baseVol * row.BaseWaterPrice)
	excessFeeWan := t48DrHyRound2(excessWanM3 * row.BaseWaterPrice * row.ExcessSurchargeRate)
	resp.OK(c, gin.H{
		"record":       row,
		"lossWanM3":    lossWanM3,
		"leakWarn":     row.HeadIntakeWanM3 > 0 && row.CanalEfficiency > 0 && row.CanalEfficiency < 0.55,
		"benchmarkEff": 0.60,
		"warnEff":      0.55,
		"baseVolWanM3": t48DrHyRound2(baseVol),
		"excessWanM3":  excessWanM3,
		"baseFeeWan":   baseFeeWan,
		"excessFeeWan": excessFeeWan,
		"feeFormula": fmt.Sprintf(
			"定额内 %.2f 万m³ × %.2f 元/m³ + 超定额 %.2f 万m³ × %.2f 元/m³ × %.2f 倍 = %.2f 万元",
			baseVol, row.BaseWaterPrice, excessWanM3, row.BaseWaterPrice, row.ExcessSurchargeRate, row.TotalWaterFeeWan,
		),
	})
}

func (h *H) t49DrHyIrrCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID                uint    `json:"plantId"`
		PlanCode               string  `json:"planCode"`
		DistrictName           string  `json:"districtName"`
		CanalHierarchy         string  `json:"canalHierarchy"`
		CropType               string  `json:"cropType"`
		IrrAreaWanMu           float64 `json:"irrAreaWanMu"`
		RotationRound          string  `json:"rotationRound"`
		HeadIntakeWanM3        float64 `json:"headIntakeWanM3"`
		QuotaWanM3             float64 `json:"quotaWanM3"`
		TerminalDeliveredWanM3 float64 `json:"terminalDeliveredWanM3"`
		BaseWaterPrice         float64 `json:"baseWaterPrice"`
		ExcessSurchargeRate    float64 `json:"excessSurchargeRate"`
		DroughtLevel           string  `json:"droughtLevel"`
		ManagerName            string  `json:"managerName"`
		Note                   string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "灌区轮灌配水计划")
	if !ok {
		return
	}
	district := strings.TrimSpace(in.DistrictName)
	hierarchy := strings.TrimSpace(in.CanalHierarchy)
	crop := strings.TrimSpace(in.CropType)
	if district == "" || hierarchy == "" || crop == "" {
		resp.Fail(c, http.StatusBadRequest, "灌区名称、干-支-斗渠系路径及作物类型均为必填项")
		return
	}
	if in.HeadIntakeWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "渠首引水量必须大于 0 万m³")
		return
	}
	if in.TerminalDeliveredWanM3 < 0 || in.QuotaWanM3 < 0 || in.IrrAreaWanMu < 0 {
		resp.Fail(c, http.StatusBadRequest, "实配水量、定额水量及灌溉面积不能为负数")
		return
	}
	if in.TerminalDeliveredWanM3 > in.HeadIntakeWanM3 {
		resp.Fail(c, http.StatusBadRequest, "末级斗口实配水量不得大于渠首引水量（违背水量守恒）")
		return
	}
	price := in.BaseWaterPrice
	if price <= 0 {
		price = 0.12
	}
	surcharge := in.ExcessSurchargeRate
	if surcharge <= 0 {
		surcharge = 1.5
	}
	if surcharge < 1 {
		resp.Fail(c, http.StatusBadRequest, "超定额累进加价倍率不能小于 1.0 倍")
		return
	}
	dl := strings.TrimSpace(in.DroughtLevel)
	if dl == "" {
		dl = "normal"
	}
	if !t49DrHyDroughtLevels[dl] {
		resp.Fail(c, http.StatusBadRequest, "旱情等级必须为 normal、mild、moderate 或 severe")
		return
	}
	round := strings.TrimSpace(in.RotationRound)
	if round == "" {
		round = "第1轮灌"
	}
	mgr := strings.TrimSpace(in.ManagerName)
	if mgr == "" {
		mgr = t48DrHyActor(c)
	}
	code := strings.TrimSpace(in.PlanCode)
	if code == "" {
		code = t48DrHyNextCode("IRR")
	}
	eff, feeWan := t49DrHyCalcIrrigation(in.HeadIntakeWanM3, in.QuotaWanM3, in.TerminalDeliveredWanM3, price, surcharge)
	row := T49HydroIrrigationPlan{
		PlanCode:               t48DrHyClip(code, 48),
		PlantID:                pid,
		DistrictName:           t48DrHyClip(district, 64),
		CanalHierarchy:         t48DrHyClip(hierarchy, 255),
		CropType:               t48DrHyClip(crop, 64),
		IrrAreaWanMu:           t48DrHyRound2(in.IrrAreaWanMu),
		RotationRound:          t48DrHyClip(round, 32),
		HeadIntakeWanM3:        t48DrHyRound2(in.HeadIntakeWanM3),
		QuotaWanM3:             t48DrHyRound2(in.QuotaWanM3),
		TerminalDeliveredWanM3: t48DrHyRound2(in.TerminalDeliveredWanM3),
		CanalEfficiency:        eff,
		BaseWaterPrice:         t49DrHyRound4(price),
		ExcessSurchargeRate:    t48DrHyRound2(surcharge),
		TotalWaterFeeWan:       feeWan,
		DroughtLevel:           dl,
		Stage:                  "planned",
		ManagerName:            t48DrHyClip(mgr, 64),
		Note:                   t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "灌区轮灌计划编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t49DrHyIrrAdvance(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		TargetStage            string   `json:"targetStage"`
		HeadIntakeWanM3        *float64 `json:"headIntakeWanM3"`
		TerminalDeliveredWanM3 *float64 `json:"terminalDeliveredWanM3"`
		Note                   string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T49HydroIrrigationPlan
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到灌区轮灌配水计划")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "灌区轮灌配水计划") {
		return
	}
	if row.Stage == "settled" {
		resp.Fail(c, http.StatusBadRequest, "该轮灌计划已完成计量结算，请勿重复推进")
		return
	}
	expectedNext := "irrigating"
	if row.Stage == "irrigating" {
		expectedNext = "settled"
	}
	target := strings.TrimSpace(in.TargetStage)
	if target == "" {
		target = expectedNext
	}
	if !t49DrHyIrrStages[target] || target != expectedNext {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("状态推进必须严格按 planned -> irrigating -> settled 执行，当前为 %s，仅允许推进至 %s", row.Stage, expectedNext))
		return
	}
	if in.HeadIntakeWanM3 != nil {
		if *in.HeadIntakeWanM3 <= 0 {
			resp.Fail(c, http.StatusBadRequest, "渠首引水量必须大于 0 万m³")
			return
		}
		row.HeadIntakeWanM3 = t48DrHyRound2(*in.HeadIntakeWanM3)
	}
	if in.TerminalDeliveredWanM3 != nil {
		if *in.TerminalDeliveredWanM3 < 0 {
			resp.Fail(c, http.StatusBadRequest, "末级斗口实配水量不能为负数")
			return
		}
		row.TerminalDeliveredWanM3 = t48DrHyRound2(*in.TerminalDeliveredWanM3)
	}
	if target == "settled" && row.TerminalDeliveredWanM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "计量结算须填写大于 0 的末级斗口实配水量")
		return
	}
	if row.TerminalDeliveredWanM3 > row.HeadIntakeWanM3 {
		resp.Fail(c, http.StatusBadRequest, "末级斗口实配水量不得大于渠首引水量（违背水量守恒）")
		return
	}
	eff, feeWan := t49DrHyCalcIrrigation(row.HeadIntakeWanM3, row.QuotaWanM3, row.TerminalDeliveredWanM3, row.BaseWaterPrice, row.ExcessSurchargeRate)
	row.CanalEfficiency = eff
	row.TotalWaterFeeWan = feeWan
	row.Stage = target
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "轮灌状态推进保存失败")
		return
	}
	resp.OK(c, gin.H{
		"record":   row,
		"leakWarn": row.HeadIntakeWanM3 > 0 && row.CanalEfficiency > 0 && row.CanalEfficiency < 0.55,
	})
}

// ---------------------------------------------------------------- 幂等业务初始化（含严格空库守卫）

// PolishT48DrainHydroDemoData 按苏州江南水网真实业务场景幂等补齐 6 张表基础台账。
// 严格空库守卫：db == nil、无 plants 表或 0 行厂站时直接 return nil，绝不调用 AutoMigrate 或写数。
func PolishT48DrainHydroDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil || len(plants) == 0 {
		return nil
	}
	// 若本模块表尚未迁移则直接跳过，不越权建表
	if !db.Migrator().HasTable(&T48DrainDesiltingOrder{}) ||
		!db.Migrator().HasTable(&T48DrainThirdPartyProt{}) ||
		!db.Migrator().HasTable(&T48DrainMisconnection{}) ||
		!db.Migrator().HasTable(&T48DrainStorageRiver{}) ||
		!db.Migrator().HasTable(&T48HydroEcoFlow{}) ||
		!db.Migrator().HasTable(&T48HydroRiverGate{}) ||
		!db.Migrator().HasTable(&T49DrainFloodCso{}) ||
		!db.Migrator().HasTable(&T49DrainTpCheckin{}) ||
		!db.Migrator().HasTable(&T49HydroIrrigationPlan{}) {
		return nil
	}

	pAt := func(idx int) uint {
		return plants[idx%len(plants)].ID
	}
	now := bizNow()
	today := now.Format("2006-01-02")
	prev1 := now.AddDate(0, 0, -1).Format("2006-01-02")
	prev2 := now.AddDate(0, 0, -2).Format("2006-01-02")
	prev3 := now.AddDate(0, 0, -3).Format("2006-01-02")
	prev5 := now.AddDate(0, 0, -5).Format("2006-01-02")
	prev7 := now.AddDate(0, 0, -7).Format("2006-01-02")
	prev10 := now.AddDate(0, 0, -10).Format("2006-01-02")
	next5 := now.AddDate(0, 0, 5).Format("2006-01-02")
	next10 := now.AddDate(0, 0, 10).Format("2006-01-02")
	month := now.Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 排水管网清淤养护台账（8 条）
		desilts := []T48DrainDesiltingOrder{
			{
				OrderCode: "DS-202612-001", PlantID: pAt(0),
				RoadSection: "姑苏区干将东路（相门桥—临顿路段）", FacilityType: "sewer_pipe",
				PipeDn: "DN800", PlanLengthM: 420, ActualLengthM: 428, SludgeM3: 18.6,
				DisposalVoucher: "SZ-SL-202612-0412", TeamName: "姑苏管网养护一队",
				PlannedDate: prev7, CompletedDate: prev3, Status: "verified", VerifierName: "周宏伟",
				Note: "高压射水配合吸污车作业完成，污泥经密闭罐车运至城南处置中心。",
			},
			{
				OrderCode: "DS-202612-002", PlantID: pAt(0),
				RoadSection: "平江历史街区悬桥巷支管段", FacilityType: "manhole",
				PipeDn: "DN400", PlanLengthM: 180, ActualLengthM: 180, SludgeM3: 6.4,
				DisposalVoucher: "SZ-SL-202612-0419", TeamName: "姑苏管网养护二队",
				PlannedDate: prev7, CompletedDate: prev3, Status: "verified", VerifierName: "顾晓峰",
				Note: "完成 24 座砖砌检查井清掏及防坠网复装。",
			},
			{
				OrderCode: "DS-202612-003", PlantID: pAt(1),
				RoadSection: "工业园区斜塘街道星湖街雨水管", FacilityType: "rain_pipe",
				PipeDn: "DN1200", PlanLengthM: 650, ActualLengthM: 320, SludgeM3: 14.2,
				DisposalVoucher: "", TeamName: "园区市政清淤班",
				PlannedDate: prev3, CompletedDate: "", Status: "executing", VerifierName: "",
				Note: "主干管清淤推进至中段，待全段完工后汇总淤泥转移联单验收。",
			},
			{
				OrderCode: "DS-202612-004", PlantID: pAt(2),
				RoadSection: "观前片区学士街沿街雨水口群", FacilityType: "gully",
				PipeDn: "DN300", PlanLengthM: 260, ActualLengthM: 0, SludgeM3: 0,
				DisposalVoucher: "", TeamName: "姑苏管网养护一队",
				PlannedDate: next5, CompletedDate: "", Status: "planned", VerifierName: "",
				Note: "冬季枯水期专项清掏计划，重点清除落叶与餐饮板结沉泥。",
			},
			{
				OrderCode: "DS-202612-005", PlantID: pAt(0),
				RoadSection: "吴中区东吴北路（宝带桥—澄湖路段）", FacilityType: "sewer_pipe",
				PipeDn: "DN1000", PlanLengthM: 520, ActualLengthM: 530, SludgeM3: 24.5,
				DisposalVoucher: "SZ-SL-202612-0431", TeamName: "吴中主干管养护班",
				PlannedDate: prev10, CompletedDate: prev5, Status: "verified", VerifierName: "周宏伟",
				Note: "完成 CCTV 复测，管道沉积厚度由 32% 降至 3% 以下。",
			},
			{
				OrderCode: "DS-202612-006", PlantID: pAt(1),
				RoadSection: "园区金鸡湖大道现代大道雨水箱涵", FacilityType: "rain_pipe",
				PipeDn: "BX1500x1200", PlanLengthM: 380, ActualLengthM: 215, SludgeM3: 19.8,
				DisposalVoucher: "", TeamName: "园区市政清淤班",
				PlannedDate: prev2, CompletedDate: "", Status: "executing", VerifierName: "",
				Note: "夜间错峰导流作业，已配气体检测与有限空间作业监护。",
			},
			{
				OrderCode: "DS-202612-007", PlantID: pAt(2),
				RoadSection: "相城区元和街道阳澄湖西路检查井群", FacilityType: "manhole",
				PipeDn: "DN600", PlanLengthM: 240, ActualLengthM: 244, SludgeM3: 8.9,
				DisposalVoucher: "SZ-SL-202612-0442", TeamName: "相城养护应急队",
				PlannedDate: prev5, CompletedDate: prev1, Status: "verified", VerifierName: "顾晓峰",
				Note: "清掏检查井 32 座，更换破损重型防盗井盖 4 套。",
			},
			{
				OrderCode: "DS-202612-008", PlantID: pAt(1),
				RoadSection: "虎丘区狮山路商圈低洼段雨水口", FacilityType: "gully",
				PipeDn: "DN300", PlanLengthM: 310, ActualLengthM: 0, SludgeM3: 0,
				DisposalVoucher: "", TeamName: "高新管网养护一队",
				PlannedDate: next10, CompletedDate: "", Status: "planned", VerifierName: "",
				Note: "汛前排涝能力恢复专项清掏，同步核验防臭水封装置。",
			},
		}
		for _, r := range desilts {
			var cnt int64
			if err := tx.Model(&T48DrainDesiltingOrder{}).Where("order_code = ?", r.OrderCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 2. 第三方施工保护四步受控台账（6 条）
		prots := []T48DrainThirdPartyProt{
			{
				ProtCode: "TP-202612-001", PlantID: pAt(0),
				ProjectName: "轨道交通6号线临顿路站出入口围护", ConstructorOrg: "中铁十局姑苏地铁项目部",
				AffectedPipeDesc: "DN1000 污水主干管，埋深 4.2m，位于基坑北侧红线外",
				DistanceToPipeM:  2.8, RiskLevel: "high",
				ProtSchemeNo: "BH-2026-GS018", BriefingRecord: "已完成管线物探标识、钢板桩隔离方案及应急封堵交底签字。",
				GuardianName: "林志强", CheckinCount: 4, SettlementMm: 9.8,
				ApplicantName: "陆建明", ApproverName: "周宏伟", Stage: "guardian_on_site",
				Note: "基坑开挖阶段实行早晚两次旁站巡护及沉降观测。",
			},
			{
				ProtCode: "TP-202612-002", PlantID: pAt(1),
				ProjectName: "干将东路综合管廊西延段沟槽开挖", ConstructorOrg: "苏州交建市政工程公司",
				AffectedPipeDesc: "DN800 雨水方涵及 DN500 压力污水管并行段",
				DistanceToPipeM:  3.5, RiskLevel: "medium",
				ProtSchemeNo: "BH-2026-YQ009", BriefingRecord: "施工单位已确认悬吊保护节点详图并签收管线迁改须知。",
				GuardianName: "", CheckinCount: 0, SettlementMm: 0,
				ApplicantName: "王慧敏", ApproverName: "顾晓峰", Stage: "scheme_approved",
				Note: "保护方案已批复，待进场前指派旁站监护员。",
			},
			{
				ProtCode: "TP-202612-003", PlantID: pAt(0),
				ProjectName: "外城河相门桥北侧燃气中压管顶管穿越", ConstructorOrg: "苏州燃气输配工程队",
				AffectedPipeDesc: "DN600 沿河截污干管，埋深 3.6m",
				DistanceToPipeM:  2.2, RiskLevel: "high",
				ProtSchemeNo: "", BriefingRecord: "",
				GuardianName: "", CheckinCount: 0, SettlementMm: 0,
				ApplicantName: "陆建明", ApproverName: "", Stage: "reported",
				Note: "已提交施工保护申请，等待审查保护方案与组织现场交底。",
			},
			{
				ProtCode: "TP-202612-004", PlantID: pAt(2),
				ProjectName: "人民路南延段供热管网接驳施工", ConstructorOrg: "吴中市政建设集团",
				AffectedPipeDesc: "DN500 污水支干管，埋深 2.9m",
				DistanceToPipeM:  4.1, RiskLevel: "low",
				ProtSchemeNo: "BH-2026-WZ004", BriefingRecord: "已完成井位交底及路面沉降基准点复核。",
				GuardianName: "顾晓峰", CheckinCount: 3, SettlementMm: 6.8,
				ApplicantName: "王慧敏", ApproverName: "周宏伟", Stage: "accepted",
				Note: "完工复测管线最大沉降量 6.8mm，符合 ≤20mm 控制要求。",
			},
			{
				ProtCode: "TP-202612-005", PlantID: pAt(1),
				ProjectName: "吴中太湖新城地下连廊支护桩施工", ConstructorOrg: "中建八局华东基础设施部",
				AffectedPipeDesc: "DN1200 雨污分流主干管并行廊道，埋深 4.8m",
				DistanceToPipeM:  1.9, RiskLevel: "high",
				ProtSchemeNo: "BH-2026-TH027", BriefingRecord: "已落实袖阀管注浆加固与加密沉降监测点（每 10m 一点）。",
				GuardianName: "陈建国", CheckinCount: 4, SettlementMm: 18.2,
				ApplicantName: "王慧敏", ApproverName: "周宏伟", Stage: "guardian_on_site",
				Note: "最新沉降监测已达 18.2mm，接近 20mm 警戒红线，已加密每日复测。",
			},
			{
				ProtCode: "TP-202612-006", PlantID: pAt(2),
				ProjectName: "独墅湖大道燃气改造定向钻顶管", ConstructorOrg: "苏南管线安装工程队",
				AffectedPipeDesc: "DN800 污水压力输送干管，埋深 3.8m",
				DistanceToPipeM:  1.4, RiskLevel: "high",
				ProtSchemeNo: "BH-2026-DS011", BriefingRecord: "交底明确禁区 2m 内采用人工探挖。",
				GuardianName: "林志强", CheckinCount: 3, SettlementMm: 22.4,
				ApplicantName: "陆建明", ApproverName: "顾晓峰", Stage: "suspended",
				SuspendReason: "实测管线沉降达 22.4mm（超 20mm 安全限值）且局部冒浆，已责令立即停工注浆加固。",
				WorkOrderCode: "WO-TP-261215-0012",
				Note: "已联动执法巡查工单，完成 CCTV 内窥复核及注浆稳固前严禁复工。",
			},
		}
		protIDByCode := map[string]uint{}
		for _, r := range prots {
			var existing T48DrainThirdPartyProt
			err := tx.Where("prot_code = ?", r.ProtCode).First(&existing).Error
			if err != nil {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
				protIDByCode[r.ProtCode] = r.ID
			} else {
				protIDByCode[r.ProtCode] = existing.ID
			}
		}

		// 2b. 第三方施工旁站监护签到与管线沉降监测日志子表（14 条）
		tpLogs := []struct {
			logCode, protCode, date, guardian, photo, finding string
			plantIdx                                          int
			settlement                                        float64
			intact                                            bool
		}{
			{"TPL-202612-001", "TP-202612-001", prev10 + " 09:15", "林志强", "IMG-TP1-01", "围护桩打设初期，基坑北侧管线基准点稳定。", 0, 2.4, true},
			{"TPL-202612-002", "TP-202612-001", prev7 + " 14:30", "林志强", "IMG-TP1-02", "第一层土方开挖完毕，管周土体略有卸载位移。", 0, 4.6, true},
			{"TPL-202612-003", "TP-202612-001", prev3 + " 08:40", "林志强", "IMG-TP1-03", "钢支撑架设到位，检查井内无渗漏。", 0, 7.2, true},
			{"TPL-202612-004", "TP-202612-001", today + " 10:05", "林志强", "IMG-TP1-04", "降水井稳定运行，管线沉降处于可控范围。", 0, 9.8, true},

			{"TPL-202612-005", "TP-202612-004", prev10 + " 10:00", "顾晓峰", "IMG-TP4-01", "沟槽开挖前完成人工探挖复核管位。", 2, 2.1, true},
			{"TPL-202612-006", "TP-202612-004", prev7 + " 15:20", "顾晓峰", "IMG-TP4-02", "供热支管焊接完毕，回填砂砾分层夯实。", 2, 4.5, true},
			{"TPL-202612-007", "TP-202612-004", prev3 + " 11:10", "顾晓峰", "IMG-TP4-03", "完工 CCTV 复测无错口变形，满足验收条件。", 2, 6.8, true},

			{"TPL-202612-008", "TP-202612-005", prev7 + " 09:00", "陈建国", "IMG-TP5-01", "支护桩成孔阶段观测到轻度累计沉降。", 1, 5.2, true},
			{"TPL-202612-009", "TP-202612-005", prev5 + " 16:15", "陈建国", "IMG-TP5-02", "局部地下水波动导致沉降速率加快，要求补强支撑。", 1, 9.8, true},
			{"TPL-202612-010", "TP-202612-005", prev2 + " 09:30", "陈建国", "IMG-TP5-03", "沉降达 14.5mm，已通知施工单位启动预警响应并加密监测。", 1, 14.5, true},
			{"TPL-202612-011", "TP-202612-005", today + " 08:50", "陈建国", "IMG-TP5-04", "袖阀管注浆进行中，当前 18.2mm，距 20mm 红线仅 1.8mm。", 1, 18.2, true},

			{"TPL-202612-012", "TP-202612-006", prev5 + " 10:20", "林志强", "IMG-TP6-01", "定向钻入土段泥浆压力偏高，出现轻微抬升后沉降。", 2, 8.5, true},
			{"TPL-202612-013", "TP-202612-006", prev3 + " 14:10", "林志强", "IMG-TP6-02", "路面出现细微裂缝，实测沉降骤增至 15.6mm。", 2, 15.6, true},
			{"TPL-202612-014", "TP-202612-006", prev1 + " 09:05", "林志强", "IMG-TP6-03", "沉降突破 20mm 红线达 22.4mm，接口存在渗漏风险，立即责令停工。", 2, 22.4, false},
		}
		for _, s := range tpLogs {
			pid := protIDByCode[s.protCode]
			if pid == 0 {
				continue
			}
			var cnt int64
			if err := tx.Model(&T49DrainTpCheckin{}).Where("log_code = ?", s.logCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				rec := T49DrainTpCheckin{
					LogCode: s.logCode, PlantID: pAt(s.plantIdx), ProtID: pid, ProtCode: s.protCode,
					CheckinDate: s.date, GuardianName: s.guardian, SettlementMm: s.settlement,
					PipeIntact: s.intact, PhotoVoucherNo: s.photo, FindingNote: s.finding,
				}
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 3. 雨污混错接排查溯源改造台账（7 条）
		mcs := []T48DrainMisconnection{
			{
				CaseCode: "MC-202612-001", PlantID: pAt(0),
				DistrictName: "姑苏区", AddressDesc: "十全街南侧临河餐饮排档后院雨水管口",
				MisconnType: "sewage_to_rain", SourceUnit: "南园特色餐饮集中区",
				EstLeakM3D: 36.5, EstCodReduceKgD: 12.8,
				DesignPlan:  "增设隔油池并改接 DN200 污水支管至十全街污水干管。",
				RectifyUnit: "姑苏雨污分流改造项目部", WaterTestPassed: true,
				Status: "verified", VerifierName: "周宏伟",
				Note: "闭水试验及通水复核合格，已完成销号归档。",
			},
			{
				CaseCode: "MC-202612-002", PlantID: pAt(1),
				DistrictName: "工业园区", AddressDesc: "斜塘老镇东市河边地块雨水检查井 YW-18",
				MisconnType: "rain_to_sewage", SourceUnit: "星海商业广场南地块",
				EstLeakM3D: 58.0, EstCodReduceKgD: 9.4,
				DesignPlan:  "封堵错接盲板，重铺 45m 屋面雨水专用管直排市政雨水系统。",
				RectifyUnit: "园区环境工程公司", WaterTestPassed: false,
				Status: "rectifying", VerifierName: "",
				Note: "管道铺设已完成 80%，待雨天通水及闭水试验合格后申请销号。",
			},
			{
				CaseCode: "MC-202612-003", PlantID: pAt(0),
				DistrictName: "姑苏区", AddressDesc: "平江河东岸洗车服务站边沟直排口",
				MisconnType: "illegal_direct", SourceUnit: "平江路快捷汽车养护点",
				EstLeakM3D: 14.2, EstCodReduceKgD: 5.6,
				DesignPlan:  "拟配建三级沉砂隔油设施后接入市政污水管网。",
				RectifyUnit: "", WaterTestPassed: false,
				Status: "found", VerifierName: "",
				Note: "已下达排查告知单并完成溯源取证，待编制改造设计方案。",
			},
			{
				CaseCode: "MC-202612-004", PlantID: pAt(2),
				DistrictName: "吴中区", AddressDesc: "长桥街道宝带东路老旧小区阳台立管错接点",
				MisconnType: "sewage_to_rain", SourceUnit: "宝带新村3幢物业",
				EstLeakM3D: 42.0, EstCodReduceKgD: 15.2,
				DesignPlan:  "增设专用洗衣污水立管，与屋面雨水立管彻底分离。",
				RectifyUnit: "吴中海绵城市建设公司", WaterTestPassed: true,
				Status: "verified", VerifierName: "顾晓峰",
				Note: "雨污分流立管改造完成并通过染料示踪试验。",
			},
			{
				CaseCode: "MC-202612-005", PlantID: pAt(1),
				DistrictName: "工业园区", AddressDesc: "唯亭街道科技园食堂雨水管接入井 WS-42",
				MisconnType: "sewage_to_rain", SourceUnit: "创智产业园物业中心",
				EstLeakM3D: 28.4, EstCodReduceKgD: 11.6,
				DesignPlan:  "新建 15m³ 隔油调节池后重新接驳至污水主干管。",
				RectifyUnit: "园区环境工程公司", WaterTestPassed: false,
				Status: "rectifying", VerifierName: "",
				Note: "隔油池基坑已开挖，预计本周完成管道切换。",
			},
			{
				CaseCode: "MC-202612-006", PlantID: pAt(2),
				DistrictName: "相城区", AddressDesc: "元和塘南侧农贸市场雨水排放口",
				MisconnType: "illegal_direct", SourceUnit: "元和生鲜农贸市场",
				EstLeakM3D: 64.0, EstCodReduceKgD: 22.4,
				DesignPlan:  "增设格栅沉砂预处理井，封堵临河直排孔。",
				RectifyUnit: "", WaterTestPassed: false,
				Status: "found", VerifierName: "",
				Note: "旱天排口实测氨氮 19.6mg/L，属重点挂牌督办点位。",
			},
			{
				CaseCode: "MC-202612-007", PlantID: pAt(0),
				DistrictName: "高新区", AddressDesc: "狮山街道商业综合体车库坡道截水沟",
				MisconnType: "rain_to_sewage", SourceUnit: "狮山汇购物广场",
				EstLeakM3D: 95.0, EstCodReduceKgD: 8.8,
				DesignPlan:  "安装雨污分流切换阀门并改造坡道雨水导排管。",
				RectifyUnit: "高新市政管网公司", WaterTestPassed: true,
				Status: "verified", VerifierName: "周宏伟",
				Note: "有效缓解强降雨期间污水厂进水峰值冲击负荷。",
			},
		}
		for _, r := range mcs {
			var cnt int64
			if err := tx.Model(&T48DrainMisconnection{}).Where("case_code = ?", r.CaseCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 4. 调蓄池三态调度与黑臭水体监测评估台账（10 条：4 调蓄池 + 6 河道断面）
		srs := []T48DrainStorageRiver{
			{
				RecordCode: "SR-202612-001", PlantID: pAt(0),
				RecordKind: "storage_tank", AssetName: "姑苏干将路地下初期雨水调蓄池",
				DesignVolM3: 12000, CurrentVolM3: 320, StorageMode: "dry_standby",
				FlushCompleted: true, SampleDate: today, OperatorName: "林志强",
				Note: "已完成门式冲洗并排空至 2.7%，具备强降雨调蓄库容。",
			},
			{
				RecordCode: "SR-202612-002", PlantID: pAt(1),
				RecordKind: "storage_tank", AssetName: "斜塘河口初期雨水截流调蓄池",
				DesignVolM3: 8500, CurrentVolM3: 5240, StorageMode: "rain_capture",
				FlushCompleted: false, SampleDate: today, OperatorName: "陆建明",
				Note: "截流本轮降雨初期径流，待外网水位回落后启动抽排冲洗。",
			},
			{
				RecordCode: "SR-202612-003", PlantID: pAt(2),
				RecordKind: "storage_tank", AssetName: "外城河相门节点调蓄池",
				DesignVolM3: 6000, CurrentVolM3: 960, StorageMode: "post_drain_flush",
				FlushCompleted: false, SampleDate: today, OperatorName: "顾晓峰",
				Note: "正在执行雨后抽排及池底高压冲洗作业。",
			},
			{
				RecordCode: "SR-202612-007", PlantID: pAt(0),
				RecordKind: "storage_tank", AssetName: "盘门滨水公园地下调蓄设施",
				DesignVolM3: 15000, CurrentVolM3: 480, StorageMode: "dry_standby",
				FlushCompleted: true, SampleDate: today, OperatorName: "陈建国",
				Note: "真空冲洗系统自检正常，蓄水量占设计容积 3.2%。",
			},
			{
				RecordCode: "SR-202612-004", PlantID: pAt(0),
				RecordKind: "black_odorous_river", AssetName: "平江河中段考核断面",
				TransparencyCm: 48, DoMgL: 5.4, Nh3nMgL: 1.6, OrpMv: 182,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(48, 5.4, 1.6, 182),
				SampleDate:     today, OperatorName: "王慧敏",
				Note: "水质清澈无异味，维持长制久清达标状态。",
			},
			{
				RecordCode: "SR-202612-005", PlantID: pAt(1),
				RecordKind: "black_odorous_river", AssetName: "外城河东支河口断面",
				TransparencyCm: 21, DoMgL: 1.8, Nh3nMgL: 6.2, OrpMv: 68,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(21, 1.8, 6.2, 68),
				SampleDate:     today, OperatorName: "王慧敏",
				Note: "透明度与溶解氧略低于长清阈值，已联动调蓄池及河道活水补给。",
			},
			{
				RecordCode: "SR-202612-006", PlantID: pAt(2),
				RecordKind: "black_odorous_river", AssetName: "斜塘河支浜断头河考核点",
				TransparencyCm: 8, DoMgL: 0.15, Nh3nMgL: 16.4, OrpMv: -215,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(8, 0.15, 16.4, -215),
				SampleDate:     today, OperatorName: "陆建明",
				Note: "监测触发重度黑臭预警，已同步派发排口溯源与清淤活水整改。",
			},
			{
				RecordCode: "SR-202612-008", PlantID: pAt(0),
				RecordKind: "black_odorous_river", AssetName: "山塘河西段景观断面",
				TransparencyCm: 52, DoMgL: 6.1, Nh3nMgL: 1.2, OrpMv: 205,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(52, 6.1, 1.2, 205),
				SampleDate:     today, OperatorName: "王慧敏",
				Note: "生态浮岛与活水循环运行良好，四项指标稳定优于国标。",
			},
			{
				RecordCode: "SR-202612-009", PlantID: pAt(1),
				RecordKind: "black_odorous_river", AssetName: "跨塘港中游交界断面",
				TransparencyCm: 19, DoMgL: 2.3, Nh3nMgL: 9.2, OrpMv: 32,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(19, 2.3, 9.2, 32),
				SampleDate:     today, OperatorName: "林志强",
				Note: "氨氮与 ORP 触发轻度黑臭预警，已加大生态补水并排查沿岸企事业排口。",
			},
			{
				RecordCode: "SR-202612-010", PlantID: pAt(2),
				RecordKind: "black_odorous_river", AssetName: "元和塘支流永昌浜断面",
				TransparencyCm: 36, DoMgL: 4.5, Nh3nMgL: 2.8, OrpMv: 148,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(36, 4.5, 2.8, 148),
				SampleDate:     today, OperatorName: "顾晓峰",
				Note: "底泥疏浚及雨污混接改造后稳定消除黑臭。",
			},
		}
		for _, r := range srs {
			var cnt int64
			if err := tx.Model(&T48DrainStorageRiver{}).Where("record_code = ?", r.RecordCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 5. 易涝点一点一策与 CSO 合流制溢流口台账（10 条：5 易涝点 + 5 CSO）
		floodSeeds := []T49DrainFloodCso{
			{
				RecordCode: "FP-2026-001", PlantID: pAt(0), RecordType: "flood_point",
				PointName: "火车站北广场下穿立交通道", DistrictName: "姑苏区",
				ElevationM: 1.85, WarnDepthCm: 15, MaxHistDepthCm: 48,
				MobilePumpM3H: 1500, SandbagCount: 400, DutyLeader: "周宏伟",
				OnePointPlan: "降雨超 20mm/h 自动启动限行红灯；前移 1500m³/h 龙吸水泵车驻守东侧引道，双路电源热备并同步开启立交泵站全速强排。",
				RainfallMm: 36.5, OverflowMin: 0, OverflowVolM3: 0, OverflowCodMgL: 0, CodLoadKg: 0,
				ResponseStatus: "deployed", LastDrillOrEventDate: today, Note: "汛期重点包保一类下穿立交。",
			},
			{
				RecordCode: "FP-2026-002", PlantID: pAt(1), RecordType: "flood_point",
				PointName: "星海街跨轨交下穿低洼段", DistrictName: "工业园区",
				ElevationM: 2.10, WarnDepthCm: 20, MaxHistDepthCm: 35,
				MobilePumpM3H: 1000, SandbagCount: 280, DutyLeader: "陆建明",
				OnePointPlan: "液位计达 15cm 推送短信预警，达 20cm 联动交警封闭慢车道；启用移动排水子母车抽排至金鸡湖雨水总渠。",
				RainfallMm: 42.0, OverflowMin: 0, OverflowVolM3: 0, OverflowCodMgL: 0, CodLoadKg: 0,
				ResponseStatus: "draining", LastDrillOrEventDate: today, Note: "强降雨过后正在收尾强排。",
			},
			{
				RecordCode: "FP-2026-003", PlantID: pAt(0), RecordType: "flood_point",
				PointName: "彩香新村老旧小区低洼院落", DistrictName: "姑苏区",
				ElevationM: 2.25, WarnDepthCm: 15, MaxHistDepthCm: 28,
				MobilePumpM3H: 600, SandbagCount: 350, DutyLeader: "王慧敏",
				OnePointPlan: "由社区网格员前置防汛挡水板与 350 只沙袋，架设便携式潜水电泵就近接入 DN600 市政雨水管。",
				RainfallMm: 18.2, OverflowMin: 0, OverflowVolM3: 0, OverflowCodMgL: 0, CodLoadKg: 0,
				ResponseStatus: "standby", LastDrillOrEventDate: prev5, Note: "已完成季度防汛演练。",
			},
			{
				RecordCode: "FP-2026-004", PlantID: pAt(2), RecordType: "flood_point",
				PointName: "友新高架宝带路匝道低点", DistrictName: "吴中区",
				ElevationM: 2.02, WarnDepthCm: 20, MaxHistDepthCm: 42,
				MobilePumpM3H: 1200, SandbagCount: 300, DutyLeader: "顾晓峰",
				OnePointPlan: "暴雨橙色预警前置大流量移动泵车，联动上游雨水闸门错峰调蓄，清障车值守清除落叶篦污。",
				RainfallMm: 29.4, OverflowMin: 0, OverflowVolM3: 0, OverflowCodMgL: 0, CodLoadKg: 0,
				ResponseStatus: "cleared", LastDrillOrEventDate: prev2, Note: "上轮降雨积水 25min 内退清。",
			},
			{
				RecordCode: "FP-2026-005", PlantID: pAt(1), RecordType: "flood_point",
				PointName: "阳澄湖西路铁路涵洞低洼处", DistrictName: "相城区",
				ElevationM: 1.92, WarnDepthCm: 18, MaxHistDepthCm: 52,
				MobilePumpM3H: 1800, SandbagCount: 500, DutyLeader: "陈建国",
				OnePointPlan: "设置电子水尺与高清球机 24h 盯防，涵洞入口安装升降限高防溺水栏杆，配双机热备龙吸水。",
				RainfallMm: 12.6, OverflowMin: 0, OverflowVolM3: 0, OverflowCodMgL: 0, CodLoadKg: 0,
				ResponseStatus: "standby", LastDrillOrEventDate: prev7, Note: "设备保养完好，油料储备充足。",
			},
			{
				RecordCode: "CSO-2026-001", PlantID: pAt(0), RecordType: "cso_outfall",
				PointName: "老城平江路合流制1#溢流口", DistrictName: "姑苏区",
				ElevationM: 1.65, WarnDepthCm: 0, MaxHistDepthCm: 0,
				MobilePumpM3H: 0, SandbagCount: 60, DutyLeader: "林志强",
				OnePointPlan: "降雨初 15mm 优先截流至干将路地下调蓄池；超堰顶溢流时同步开启自动水质采样与受纳河道曝气补氧。",
				RainfallMm: 46.8, OverflowMin: 95, OverflowVolM3: 3850, OverflowCodMgL: 245,
				CodLoadKg: t49DrHyCalcCodLoadKg(3850, 245),
				ResponseStatus: "cleared", LastDrillOrEventDate: prev2, Note: "本轮溢流已溯源登记污染负荷。",
			},
			{
				RecordCode: "CSO-2026-002", PlantID: pAt(0), RecordType: "cso_outfall",
				PointName: "齐门外护城河合流溢流闸门", DistrictName: "姑苏区",
				ElevationM: 1.58, WarnDepthCm: 0, MaxHistDepthCm: 0,
				MobilePumpM3H: 0, SandbagCount: 80, DutyLeader: "周宏伟",
				OnePointPlan: "采用智能限流堰与雨污分流截流井联动控制，超汛限水位自动记录历时与溢流量。",
				RainfallMm: 52.3, OverflowMin: 128, OverflowVolM3: 5200, OverflowCodMgL: 268,
				CodLoadKg: t49DrHyCalcCodLoadKg(5200, 268),
				ResponseStatus: "draining", LastDrillOrEventDate: today, Note: "重点监测 CSO 排口，COD 负荷较高。",
			},
			{
				RecordCode: "CSO-2026-003", PlantID: pAt(1), RecordType: "cso_outfall",
				PointName: "斜塘老镇西岸2#溢流堰口", DistrictName: "工业园区",
				ElevationM: 1.72, WarnDepthCm: 0, MaxHistDepthCm: 0,
				MobilePumpM3H: 0, SandbagCount: 50, DutyLeader: "陆建明",
				OnePointPlan: "与斜塘河口调蓄池联调，雨后 24 小时内将初期雨水抽排回污水厂处理。",
				RainfallMm: 38.0, OverflowMin: 64, OverflowVolM3: 2420, OverflowCodMgL: 196,
				CodLoadKg: t49DrHyCalcCodLoadKg(2420, 196),
				ResponseStatus: "cleared", LastDrillOrEventDate: prev3, Note: "经调蓄削减约 62% 初期污染负荷。",
			},
			{
				RecordCode: "CSO-2026-004", PlantID: pAt(2), RecordType: "cso_outfall",
				PointName: "木渎古镇南街合流溢流排口", DistrictName: "吴中区",
				ElevationM: 1.78, WarnDepthCm: 0, MaxHistDepthCm: 0,
				MobilePumpM3H: 0, SandbagCount: 40, DutyLeader: "顾晓峰",
				OnePointPlan: "配置拦渣格栅与浮筒式液位监测仪，溢流发生时自动联动下游活水泵站稀释。",
				RainfallMm: 31.2, OverflowMin: 48, OverflowVolM3: 1680, OverflowCodMgL: 215,
				CodLoadKg: t49DrHyCalcCodLoadKg(1680, 215),
				ResponseStatus: "standby", LastDrillOrEventDate: prev5, Note: "堰口清渣已完成，晴天无溢流。",
			},
			{
				RecordCode: "CSO-2026-005", PlantID: pAt(2), RecordType: "cso_outfall",
				PointName: "枫桥南街运河侧合流溢流口", DistrictName: "高新区",
				ElevationM: 1.68, WarnDepthCm: 0, MaxHistDepthCm: 0,
				MobilePumpM3H: 0, SandbagCount: 70, DutyLeader: "陈建国",
				OnePointPlan: "依托截流干管提升泵站动态降水位预腾空，最大限度压减暴雨溢流历时。",
				RainfallMm: 44.5, OverflowMin: 82, OverflowVolM3: 3140, OverflowCodMgL: 232,
				CodLoadKg: t49DrHyCalcCodLoadKg(3140, 232),
				ResponseStatus: "deployed", LastDrillOrEventDate: today, Note: "强降雨预警期间严阵以待。",
			},
		}
		for _, r := range floodSeeds {
			var cnt int64
			if err := tx.Model(&T49DrainFloodCso{}).Where("record_code = ?", r.RecordCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 6. 流域取水权与生态基流保障台账（6 条）
		ecoSeeds := []struct {
			code, basin, ctrl, period, recorder, measure, note string
			plantIdx                                           int
			right, use, minF, actF                             float64
		}{
			{"EF-202612-001", "阳澄湖水系", "阳澄湖引水闸下泄断面", month, "林志强", "维持双孔闸门常开生态补水", "取水量受控于年度取水许可配额内。", 0, 1800, 1320, 12.0, 15.6},
			{"EF-202612-002", "吴淞江流域", "吴淞江排涝泵站控制断面", month, "陆建明", "按周动态校核引排调度方案", "实测流量接近生态基流上浮 10% 警戒带。", 1, 2400, 1980, 18.0, 18.8},
			{"EF-202612-003", "太湖胥口水系", "胥口节制闸生态考核断面", month, "王慧敏", "", "受枯水期来水偏少影响，当前下泄流量低于核定基流，须立即补水调度。", 0, 1500, 1410, 10.0, 7.6},
			{"EF-202612-004", "京杭大运河苏州段", "枫桥控制断面", month, "顾晓峰", "常态化开启引清调水通道", "生态基流保障率保持 100%。", 2, 3200, 2240, 22.0, 26.5},
			{"EF-202612-005", "金鸡湖—斜塘河水系", "斜塘河节制闸生态断面", month, "陈建国", "启动金鸡湖生态活水轮换补水", "保障率稳定达标，有效改善下游水动力条件。", 1, 1600, 1120, 8.5, 11.2},
			{"EF-202612-006", "太浦河引水通道", "七都跨省断面考核点", month, "周宏伟", "按流域联调指令动态核减非紧急取水", "取水权配额余量充足，生态下泄流量高于核定目标 18%。", 2, 4200, 2960, 28.0, 33.4},
		}
		for _, s := range ecoSeeds {
			var cnt int64
			if err := tx.Model(&T48HydroEcoFlow{}).Where("flow_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				st, pct := t48DrHyCalcEcoStatus(s.minF, s.actF)
				rec := T48HydroEcoFlow{
					FlowCode: s.code, PlantID: pAt(s.plantIdx),
					BasinOrRiver: s.basin, ControlSection: s.ctrl,
					WaterRightWanM3: s.right, ActualUseWanM3: s.use,
					MinEcoFlowM3S: s.minF, ActualFlowM3S: s.actF,
					GuaranteeRatePct: pct, EcoStatus: st,
					DispatchMeasure: s.measure, Period: s.period,
					RecorderName: s.recorder, Note: s.note,
				}
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 7. 现代化灌区干-支-斗三级轮灌配水与水价计量台账（7 条）
		irrSeeds := []struct {
			code, district, hierarchy, crop, round, drought, stage, mgr, note string
			plantIdx                                                          int
			area, head, quota, deliv, price, surcharge                        float64
		}{
			{"IRR-2026-001", "吴中太湖生态灌区", "西干渠 → 二支渠 → 陆巷3#斗口", "水稻", "第3轮灌", "mild", "settled", "周宏伟", "现代化防渗衬砌渠道运行平稳，渠系水利用系数高于 0.60 标杆。", 0, 2.45, 160.0, 105.0, 102.4, 0.12, 1.5},
			{"IRR-2026-002", "常熟白茆灌区", "北干渠 → 四支渠 → 莫城1#斗口", "冬小麦", "第2轮灌", "normal", "settled", "顾晓峰", "本轮水量略超核定定额 18.0 万m³，按 1.5 倍执行超定额累进加价。", 1, 3.10, 210.0, 118.0, 136.0, 0.12, 1.5},
			{"IRR-2026-003", "张家港永联灌区", "江边总干渠 → 一支渠 → 永合2#斗口", "设施蔬菜", "第4轮灌", "normal", "settled", "林志强", "支渠老旧土渠渗漏偏大，利用系数跌破 0.55 预警线，已列入防渗改造计划。", 2, 1.35, 125.0, 72.0, 64.5, 0.14, 1.6},
			{"IRR-2026-004", "吴中太湖生态灌区", "东干渠 → 一支渠 → 东山茶园5#斗口", "太湖翠竹茶园", "第1轮灌", "moderate", "irrigating", "王慧敏", "抗旱保茶关键期实行分时段滴灌精配。", 0, 0.85, 68.0, 48.0, 43.2, 0.15, 1.5},
			{"IRR-2026-005", "常熟白茆灌区", "南干渠 → 三支渠 → 古里4#斗口", "水稻", "第3轮灌", "mild", "irrigating", "陈建国", "斗口一体化测控闸门实时计量下放中。", 1, 2.80, 190.0, 120.0, 100.8, 0.12, 1.5},
			{"IRR-2026-006", "昆山锦溪现代化灌区", "淀山湖干渠 → 二支渠 → 计家墩2#斗口", "水稻", "第4轮灌", "normal", "planned", "陆建明", "已完成轮灌配水调度令编制，待开启干渠节制闸。", 2, 1.95, 140.0, 92.0, 0, 0.12, 1.5},
			{"IRR-2026-007", "太仓沙溪生态灌区", "杨林干渠 → 五支渠 → 庄西1#斗口", "冬小麦", "第2轮灌", "severe", "settled", "周宏伟", "重旱应急配水，末级支渠渗漏损失偏高且超定额 12 万m³，同步预警。", 1, 2.20, 180.0, 82.0, 94.0, 0.12, 1.8},
		}
		for _, s := range irrSeeds {
			var cnt int64
			if err := tx.Model(&T49HydroIrrigationPlan{}).Where("plan_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				eff, feeWan := t49DrHyCalcIrrigation(s.head, s.quota, s.deliv, s.price, s.surcharge)
				rec := T49HydroIrrigationPlan{
					PlanCode: s.code, PlantID: pAt(s.plantIdx), DistrictName: s.district,
					CanalHierarchy: s.hierarchy, CropType: s.crop, IrrAreaWanMu: s.area,
					RotationRound: s.round, HeadIntakeWanM3: s.head, QuotaWanM3: s.quota,
					TerminalDeliveredWanM3: s.deliv, CanalEfficiency: eff,
					BaseWaterPrice: s.price, ExcessSurchargeRate: s.surcharge, TotalWaterFeeWan: feeWan,
					DroughtLevel: s.drought, Stage: s.stage, ManagerName: s.mgr, Note: s.note,
				}
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 8. 河湖长巡河“四乱”与闸泵维养台账（10 条：5 巡河 + 5 闸泵）
		rgs := []T48HydroRiverGate{
			{
				ItemCode: "RG-202612-001", PlantID: pAt(0),
				ItemKind: "river_patrol", RiverOrStationName: "平江河（干将桥—白塔东路段）",
				ChiefOrMaintainer: "周宏伟", IssueOrTaskTitle: "驳岸护坡零星浮萍与枯叶聚集清理",
				Severity: "low", PatrolOrMaintDate: prev3, DueDate: next5,
				RectifyMeasure: "已组织河道保洁船完成打捞清运。", PhotoVoucherNo: "IMG-PJ-20261201",
				Status: "closed", VerifierName: "顾晓峰",
			},
			{
				ItemCode: "RG-202612-002", PlantID: pAt(1),
				ItemKind: "river_patrol", RiverOrStationName: "斜塘河东岸生态缓冲带",
				ChiefOrMaintainer: "王慧敏", IssueOrTaskTitle: "疑似施工泥浆水临时漫溢“乱堆”隐患点",
				Severity: "high", PatrolOrMaintDate: today, DueDate: next5,
				RectifyMeasure: "", PhotoVoucherNo: "", Status: "open",
			},
			{
				ItemCode: "RG-202612-005", PlantID: pAt(0),
				ItemKind: "river_patrol", RiverOrStationName: "外城河齐门段北岸管理范围",
				ChiefOrMaintainer: "林志强", IssueOrTaskTitle: "岸线违搭临时渔具棚“乱建”整改交办",
				Severity: "high", PatrolOrMaintDate: prev5, DueDate: next5,
				RectifyMeasure: "已完成执法告知及现场拆除警戒，计划明日清障。", PhotoVoucherNo: "",
				WorkOrderCode: "WO-RG-261216-0008", Status: "processing",
			},
			{
				ItemCode: "RG-202612-006", PlantID: pAt(2),
				ItemKind: "river_patrol", RiverOrStationName: "京杭大运河枫桥段西堤",
				ChiefOrMaintainer: "顾晓峰", IssueOrTaskTitle: "河坡非法“乱占”菜地复绿整治验收",
				Severity: "medium", PatrolOrMaintDate: prev10, DueDate: prev2,
				RectifyMeasure: "清理违规菜地 280㎡ 并补植耐湿草坪与垂柳。", PhotoVoucherNo: "IMG-FQ-20261206",
				Status: "closed", VerifierName: "周宏伟",
			},
			{
				ItemCode: "RG-202612-007", PlantID: pAt(1),
				ItemKind: "river_patrol", RiverOrStationName: "阳澄湖西湖岸滩涂",
				ChiefOrMaintainer: "陈建国", IssueOrTaskTitle: "发现未经许可“乱采”围网养殖残桩清理",
				Severity: "medium", PatrolOrMaintDate: prev2, DueDate: next10,
				RectifyMeasure: "", PhotoVoucherNo: "", Status: "open",
			},
			{
				ItemCode: "RG-202612-003", PlantID: pAt(0),
				ItemKind: "gate_maint", RiverOrStationName: "阳澄湖引水闸",
				ChiefOrMaintainer: "苏州水利闸泵运维中心", IssueOrTaskTitle: "2号孔启闭机钢丝绳防腐涂油与行程限位校验",
				Severity: "medium", PatrolOrMaintDate: prev3, DueDate: next10,
				RectifyMeasure: "已完成钢丝绳去锈涂油，待复测启闭行程零位。", PhotoVoucherNo: "",
				WorkOrderCode: "WO-RG-261217-0011", Status: "processing",
			},
			{
				ItemCode: "RG-202612-004", PlantID: pAt(2),
				ItemKind: "gate_maint", RiverOrStationName: "吴淞江排涝泵站",
				ChiefOrMaintainer: "苏州水利闸泵运维中心", IssueOrTaskTitle: "1#、3#轴流泵电机绝缘电阻测试及拍门密封核查",
				Severity: "high", PatrolOrMaintDate: prev7, DueDate: next5,
				RectifyMeasure: "", PhotoVoucherNo: "", Status: "open",
			},
			{
				ItemCode: "RG-202612-008", PlantID: pAt(0),
				ItemKind: "gate_maint", RiverOrStationName: "胥口节制闸",
				ChiefOrMaintainer: "太湖水系机电保障班", IssueOrTaskTitle: "液压启闭缸密封圈更换与油位补注",
				Severity: "high", PatrolOrMaintDate: prev10, DueDate: prev3,
				RectifyMeasure: "更换主油缸密封组件并保压试验 4h 无渗漏。", PhotoVoucherNo: "IMG-XK-20261208",
				Status: "closed", VerifierName: "周宏伟",
			},
			{
				ItemCode: "RG-202612-009", PlantID: pAt(1),
				ItemKind: "gate_maint", RiverOrStationName: "斜塘河口排涝闸站",
				ChiefOrMaintainer: "园区机电运维班", IssueOrTaskTitle: "PLC 远程测控终端与水位计防雷模块年度校验",
				Severity: "low", PatrolOrMaintDate: prev3, DueDate: next5,
				RectifyMeasure: "已更换防雷浪涌保护器，正在联调 SCADA 遥测精度。", PhotoVoucherNo: "",
				WorkOrderCode: "WO-RG-261218-0015", Status: "processing",
			},
			{
				ItemCode: "RG-202612-010", PlantID: pAt(2),
				ItemKind: "gate_maint", RiverOrStationName: "七都跨省引水泵站",
				ChiefOrMaintainer: "太湖水系机电保障班", IssueOrTaskTitle: "清污机齿耙链条张紧度调节与备用柴油机组带载演练",
				Severity: "medium", PatrolOrMaintDate: prev7, DueDate: prev1,
				RectifyMeasure: "齿耙链条张紧合格，柴发机组 30min 满载试验正常运行。", PhotoVoucherNo: "IMG-QD-20261210",
				Status: "closed", VerifierName: "顾晓峰",
			},
		}
		for _, r := range rgs {
			var cnt int64
			if err := tx.Model(&T48HydroRiverGate{}).Where("item_code = ?", r.ItemCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
