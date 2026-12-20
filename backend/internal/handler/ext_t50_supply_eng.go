package handler

// ============================================================================
// T50-01：大型水务集团供水板块三大核心工程与运营系统
//   1. 获得用水极速报装全生命周期工程管理（国办函〔2020〕129号红线外0收费硬门禁）
//   2. 二次供水产权统管移交与泵房六维安防 / 五步洗消与 CMA 复检闭环（180天强制周期）
//   3. 管网阀门全生命周期与爆管停水影响推演仿真引擎（孔口出流机理 + 卡涩阀扩大关阀）
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-supply-eng/*；
//   - 挂载 h.bizAudit()、h.bizLoad()、bizMenuGuardAny("supply", "cis")；
//   - 全部非导出符号前缀 t50SupEng；所有表列显式声明 gorm:"column:..."；
//   - 导出 PolishT50SupplyEngDemoData(db *gorm.DB) error，内置严格空库守卫。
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50SupplyEng(a) })
}

// ---------------------------------------------------------------- 常量与工程规范阈值

const (
	t50SupEngPressureTestMinMpa = 0.9   // 报装竣工水压试验最低压力 MPa
	t50SupEngDisinfectClMin     = 20.0  // 报装管网冲洗消毒最低游离氯 mg/L
	t50SupEngDisinfectHoursMin  = 24.0  // 报装消毒浸泡最短时长 h
	t50SupEngSecSoakClMin       = 50.0  // 二供水箱消毒液最低浓度 mg/L
	t50SupEngSecSoakMinMinutes  = 30    // 二供水箱消毒浸泡最短时长 min
	t50SupEngSecRinseTurbMax    = 1.0   // 二供冲洗后浊度上限 NTU
	t50SupEngSecRinseClMin      = 0.3   // 二供冲洗后游离氯下限 mg/L
	t50SupEngSecRinseClMax      = 2.0   // 二供冲洗后游离氯上限 mg/L
	t50SupEngCleanCycleDays     = 180   // 二供水箱强制清洗消毒周期（天）
	t50SupEngGravityAccel       = 9.81  // 重力加速度 m/s^2
	t50SupEngOrificeCd          = 0.62  // 爆管孔口出流流量系数
	t50SupEngTankerCapM3        = 12.0  // 单台应急送水车标准容积 m³
	t50SupEngDailyLPerCapita    = 110.0 // 应急基本保供人均日需水量 L/人·d
	t50SupEngPersonsPerHH       = 2.8   // 户均人口系数
)

var (
	t50SupEngSeq uint32

	t50SupEngProjTypeName = map[string]string{
		"micro_3d":  "小微企业3日免外线",
		"std_5d":    "一般工商5工作日",
		"major_10d": "大型小区工业园10日",
	}
	t50SupEngProjTypeSLA = map[string]int{
		"micro_3d":  3,
		"std_5d":    5,
		"major_10d": 10,
	}
	t50SupEngStageName = map[string]string{
		"accepted":     "受理登记",
		"surveyed":     "联合踏勘",
		"quoted":       "方案预算",
		"constructing": "施工接入",
		"tested":       "试压消毒",
		"connected":    "装表通水",
		"rejected":     "已退回终止",
	}
	t50SupEngStageOrder = []string{
		"accepted", "surveyed", "quoted", "constructing", "tested", "connected",
	}
	t50SupEngSlaStatusName = map[string]string{
		"on_time": "按期推进",
		"warn":    "临期预警",
		"overdue": "超期督办",
	}
	t50SupEngHandoverTypeName = map[string]string{
		"new_build":    "新建统建统管",
		"old_retrofit": "老旧小区改造移交",
		"entrusted":    "委托专业运维",
	}
	t50SupEngHandoverStageName = map[string]string{
		"applying":   "移交申报",
		"rectifying": "隐患整改",
		"accepted":   "验收移交",
		"operating":  "统管运行",
	}
	t50SupEngCleanStatusName = map[string]string{
		"in_progress": "洗消作业中",
		"qualified":   "复检合格",
		"failed":      "复检不合格",
	}
	t50SupEngValveTypeName = map[string]string{
		"gate":      "闸阀",
		"butterfly": "蝶阀",
		"prv":       "减压阀",
		"air":       "排气阀",
		"check":     "止回阀",
	}
	t50SupEngTurnDirName = map[string]string{
		"clockwise": "顺时针关",
		"ccw":       "逆时针关",
	}
	t50SupEngWellCondName = map[string]string{
		"good":    "完好正常",
		"silted":  "井室淤积",
		"flooded": "井室积水",
		"stuck":   "锈死卡涩",
	}
	t50SupEngSimStatusName = map[string]string{
		"simulated":  "推演完成",
		"dispatched": "已派单抢修",
		"isolating":  "关阀隔离中",
		"restored":   "冲洗复水闭环",
	}
)

// ---------------------------------------------------------------- 5张深度耦合 GORM 模型

// T50InstallProject 获得用水极速报装接水全生命周期工程表
type T50InstallProject struct {
	model.Base
	ProjCode          string     `gorm:"column:proj_code;size:48;uniqueIndex" json:"projCode"`
	PlantID           uint       `gorm:"column:plant_id;index" json:"plantId"`
	ApplicantOrg      string     `gorm:"column:applicant_org;size:160" json:"applicantOrg"`
	ProjectName       string     `gorm:"column:project_name;size:180" json:"projectName"`
	ProjectType       string     `gorm:"column:project_type;size:24;index" json:"projectType"` // micro_3d|std_5d|major_10d
	SlaWorkdays       int        `gorm:"column:sla_workdays" json:"slaWorkdays"`
	ElapsedDays       float64    `gorm:"column:elapsed_days" json:"elapsedDays"`
	SlaStatus         string     `gorm:"column:sla_status;size:16;index" json:"slaStatus"` // on_time|warn|overdue
	DesignDn          int        `gorm:"column:design_dn" json:"designDn"`                 // 25..300
	DailyDemandM3     float64    `gorm:"column:daily_demand_m3" json:"dailyDemandM3"`
	SurveyCoord       string     `gorm:"column:survey_coord;size:160" json:"surveyCoord"`
	RedlineOutsideFee float64    `gorm:"column:redline_outside_fee" json:"redlineOutsideFee"` // 国办函〔2020〕129号硬红线=0
	InsideBudgetWan   float64    `gorm:"column:inside_budget_wan" json:"insideBudgetWan"`
	PaidFlag          bool       `gorm:"column:paid_flag" json:"paidFlag"`
	PressureTestMpa   float64    `gorm:"column:pressure_test_mpa" json:"pressureTestMpa"`
	DisinfectClMgL    float64    `gorm:"column:disinfect_cl_mg_l" json:"disinfectClMgL"`
	DisinfectHours    float64    `gorm:"column:disinfect_hours" json:"disinfectHours"`
	LinkedAccountNo   string     `gorm:"column:linked_account_no;size:48;index" json:"linkedAccountNo"`
	LinkedMeterCode   string     `gorm:"column:linked_meter_code;size:48" json:"linkedMeterCode"`
	Stage             string     `gorm:"column:stage;size:24;index" json:"stage"` // accepted|surveyed|quoted|constructing|tested|connected|rejected
	SurveyorName      string     `gorm:"column:surveyor_name;size:64" json:"surveyorName"`
	ApproverName      string     `gorm:"column:approver_name;size:64" json:"approverName"`
	SurveyedAt        *time.Time `gorm:"column:surveyed_at" json:"surveyedAt"`
	QuotedAt          *time.Time `gorm:"column:quoted_at" json:"quotedAt"`
	StartedAt         *time.Time `gorm:"column:started_at" json:"startedAt"`
	TestedAt          *time.Time `gorm:"column:tested_at" json:"testedAt"`
	ConnectedAt       *time.Time `gorm:"column:connected_at" json:"connectedAt"`
	RejectReason      string     `gorm:"column:reject_reason;size:256" json:"rejectReason"`
	Note              string     `gorm:"column:note;size:512" json:"note"`
	PlantName         string     `gorm:"-" json:"plantName,omitempty"`
	ProjectTypeName   string     `gorm:"-" json:"projectTypeName,omitempty"`
	StageName         string     `gorm:"-" json:"stageName,omitempty"`
	SlaStatusName     string     `gorm:"-" json:"slaStatusName,omitempty"`
}

func (T50InstallProject) TableName() string { return "t50_install_projects" }

// T50SecPumpHandover 二次供水高楼加压泵房产权统管移交与恒压运行档案表
type T50SecPumpHandover struct {
	model.Base
	RoomCode           string  `gorm:"column:room_code;size:48;uniqueIndex" json:"roomCode"`
	PlantID            uint    `gorm:"column:plant_id;index" json:"plantId"`
	CommunityName      string  `gorm:"column:community_name;size:128" json:"communityName"`
	DistrictName       string  `gorm:"column:district_name;size:64;index" json:"districtName"`
	DeveloperOrHoa     string  `gorm:"column:developer_or_hoa;size:160" json:"developerOrHoa"`
	HandoverType       string  `gorm:"column:handover_type;size:24;index" json:"handoverType"` // new_build|old_retrofit|entrusted
	DesignHouseholds   int     `gorm:"column:design_households" json:"designHouseholds"`
	SupplyZones        string  `gorm:"column:supply_zones;size:160" json:"supplyZones"`
	PumpUnitSpec       string  `gorm:"column:pump_unit_spec;size:160" json:"pumpUnitSpec"`
	TankCount          int     `gorm:"column:tank_count" json:"tankCount"`
	TankVolM3          float64 `gorm:"column:tank_vol_m3" json:"tankVolM3"`
	HandoverFundWan    float64 `gorm:"column:handover_fund_wan" json:"handoverFundWan"`
	TargetPressureMpa  float64 `gorm:"column:target_pressure_mpa" json:"targetPressureMpa"`
	NightPressureMpa   float64 `gorm:"column:night_pressure_mpa" json:"nightPressureMpa"`
	EnergySavePct      float64 `gorm:"column:energy_save_pct" json:"energySavePct"`
	SecurityJson       string  `gorm:"column:security_json;type:text" json:"securityJson"`
	LastCleanDate      string  `gorm:"column:last_clean_date;size:10" json:"lastCleanDate"`
	NextCleanDueDate   string  `gorm:"column:next_clean_due_date;size:10;index" json:"nextCleanDueDate"`
	HandoverStage      string  `gorm:"column:handover_stage;size:24;index" json:"handoverStage"` // applying|rectifying|accepted|operating
	MaintLeader        string  `gorm:"column:maint_leader;size:64" json:"maintLeader"`
	Note               string  `gorm:"column:note;size:512" json:"note"`
	PlantName          string  `gorm:"-" json:"plantName,omitempty"`
	HandoverTypeName   string  `gorm:"-" json:"handoverTypeName,omitempty"`
	HandoverStageName  string  `gorm:"-" json:"handoverStageName,omitempty"`
	CleanDaysRemaining int     `gorm:"-" json:"cleanDaysRemaining"`
	CleanOverdue       bool    `gorm:"-" json:"cleanOverdue"`
	CleanCount         int64   `gorm:"-" json:"cleanCount"`
}

func (T50SecPumpHandover) TableName() string { return "t50_sec_pump_handovers" }

// T50SecCleanRecord 二次供水水箱清洗消毒五步留痕与水质复检子表
type T50SecCleanRecord struct {
	model.Base
	CleanCode         string  `gorm:"column:clean_code;size:48;uniqueIndex" json:"cleanCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	RoomID            uint    `gorm:"column:room_id;index" json:"roomId"`
	RoomCode          string  `gorm:"column:room_code;size:48;index" json:"roomCode"`
	CleanDate         string  `gorm:"column:clean_date;size:10;index" json:"cleanDate"`
	DrainConfirmed    bool    `gorm:"column:drain_confirmed" json:"drainConfirmed"`
	ScrubConfirmed    bool    `gorm:"column:scrub_confirmed" json:"scrubConfirmed"`
	SoakClMgL         float64 `gorm:"column:soak_cl_mg_l" json:"soakClMgL"`
	SoakMinutes       int     `gorm:"column:soak_minutes" json:"soakMinutes"`
	RinseTurbidityNtu float64 `gorm:"column:rinse_turbidity_ntu" json:"rinseTurbidityNtu"`
	RinseClMgL        float64 `gorm:"column:rinse_cl_mg_l" json:"rinseClMgL"`
	ColiformPass      bool    `gorm:"column:coliform_pass" json:"coliformPass"`
	LabReportNo       string  `gorm:"column:lab_report_no;size:64" json:"labReportNo"`
	CleanStatus       string  `gorm:"column:clean_status;size:20;index" json:"cleanStatus"` // in_progress|qualified|failed
	ExecutorName      string  `gorm:"column:executor_name;size:64" json:"executorName"`
	VerifierName      string  `gorm:"column:verifier_name;size:64" json:"verifierName"`
	Note              string  `gorm:"column:note;size:512" json:"note"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	CommunityName     string  `gorm:"-" json:"communityName,omitempty"`
	CleanStatusName   string  `gorm:"-" json:"cleanStatusName,omitempty"`
}

func (T50SecCleanRecord) TableName() string { return "t50_sec_clean_records" }

// T50PipeValve 供水管网关键阀门全生命周期与启闭维保台账
type T50PipeValve struct {
	model.Base
	ValveCode        string  `gorm:"column:valve_code;size:48;uniqueIndex" json:"valveCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	RoadSection      string  `gorm:"column:road_section;size:160" json:"roadSection"`
	ZoneCode         string  `gorm:"column:zone_code;size:48;index" json:"zoneCode"`
	PipeDn           int     `gorm:"column:pipe_dn" json:"pipeDn"`
	ValveType        string  `gorm:"column:valve_type;size:24;index" json:"valveType"` // gate|butterfly|prv|air|check
	TurnDir          string  `gorm:"column:turn_dir;size:16" json:"turnDir"`         // clockwise|ccw
	FullTurns        int     `gorm:"column:full_turns" json:"fullTurns"`
	CurrentTurns     int     `gorm:"column:current_turns" json:"currentTurns"`
	OpenPct          float64 `gorm:"column:open_pct" json:"openPct"`
	BuriedDepthM     float64 `gorm:"column:buried_depth_m" json:"buriedDepthM"`
	WellCondition    string  `gorm:"column:well_condition;size:20;index" json:"wellCondition"` // good|silted|flooded|stuck
	LastExerciseDate string  `gorm:"column:last_exercise_date;size:10" json:"lastExerciseDate"`
	UpstreamNode     string  `gorm:"column:upstream_node;size:64" json:"upstreamNode"`
	DownstreamNode   string  `gorm:"column:downstream_node;size:64" json:"downstreamNode"`
	CriticalFlag     bool    `gorm:"column:critical_flag;index" json:"criticalFlag"`
	Note             string  `gorm:"column:note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	ValveTypeName    string  `gorm:"-" json:"valveTypeName,omitempty"`
	TurnDirName      string  `gorm:"-" json:"turnDirName,omitempty"`
	WellCondName     string  `gorm:"-" json:"wellCondName,omitempty"`
}

func (T50PipeValve) TableName() string { return "t50_pipe_valves" }

// T50BurstSimulation 管网爆管关阀影响推演仿真与停水公告处置单
type T50BurstSimulation struct {
	model.Base
	SimCode            string     `gorm:"column:sim_code;size:48;uniqueIndex" json:"simCode"`
	PlantID            uint       `gorm:"column:plant_id;index" json:"plantId"`
	ZoneCode           string     `gorm:"column:zone_code;size:48;index" json:"zoneCode"`
	BurstLocation      string     `gorm:"column:burst_location;size:180" json:"burstLocation"`
	BurstPipeDn        int        `gorm:"column:burst_pipe_dn" json:"burstPipeDn"`
	WorkPressureMpa    float64    `gorm:"column:work_pressure_mpa" json:"workPressureMpa"`
	BurstHours         float64    `gorm:"column:burst_hours" json:"burstHours"`
	EstLeakRateM3H     float64    `gorm:"column:est_leak_rate_m3h" json:"estLeakRateM3H"`
	EstTotalLossM3     float64    `gorm:"column:est_total_loss_m3" json:"estTotalLossM3"`
	PrimaryValvesJson  string     `gorm:"column:primary_valves_json;type:text" json:"primaryValvesJson"`
	StuckValvesJson    string     `gorm:"column:stuck_valves_json;type:text" json:"stuckValvesJson"`
	ExpandedValvesJson string     `gorm:"column:expanded_valves_json;type:text" json:"expandedValvesJson"`
	AffectedHouseholds int        `gorm:"column:affected_households" json:"affectedHouseholds"`
	KeyUsersJson       string     `gorm:"column:key_users_json;type:text" json:"keyUsersJson"`
	TankerCountNeeded  int        `gorm:"column:tanker_count_needed" json:"tankerCountNeeded"`
	NoticeText         string     `gorm:"column:notice_text;type:text" json:"noticeText"`
	FlushVerified      bool       `gorm:"column:flush_verified" json:"flushVerified"`
	WorkOrderID        uint       `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode      string     `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Status             string     `gorm:"column:status;size:20;index" json:"status"` // simulated|dispatched|isolating|restored
	OperatorName       string     `gorm:"column:operator_name;size:64" json:"operatorName"`
	DispatchedAt       *time.Time `gorm:"column:dispatched_at" json:"dispatchedAt"`
	RestoredAt         *time.Time `gorm:"column:restored_at" json:"restoredAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
	ExpandedTriggered  bool       `gorm:"-" json:"expandedTriggered"`
}

func (T50BurstSimulation) TableName() string { return "t50_burst_simulations" }

// ---------------------------------------------------------------- JSON 辅助结构

type t50SupEngSecurityState struct {
	Access    string `json:"access"`    // normal|warn|fault
	Video     string `json:"video"`     // normal|warn|fault
	Flood     string `json:"flood"`     // normal|warn|fault
	Smoke     string `json:"smoke"`     // normal|warn|fault
	Chlorine  string `json:"chlorine"`  // normal|warn|fault
	Turbidity string `json:"turbidity"` // normal|warn|fault
	ClVal     string `json:"clVal"`     // e.g. "0.48 mg/L"
	TurbVal   string `json:"turbVal"`   // e.g. "0.18 NTU"
}

type t50SupEngValveRef struct {
	ID            uint   `json:"id"`
	ValveCode     string `json:"valveCode"`
	RoadSection   string `json:"roadSection"`
	PipeDn        int    `json:"pipeDn"`
	ValveType     string `json:"valveType"`
	ValveTypeName string `json:"valveTypeName"`
	TurnDir       string `json:"turnDir"`
	FullTurns     int    `json:"fullTurns"`
	WellCondition string `json:"wellCondition"`
	WellCondName  string `json:"wellCondName"`
	UpstreamNode  string `json:"upstreamNode"`
	Downstream    string `json:"downstreamNode"`
	Role          string `json:"role"` // primary|stuck_failed|expanded_backup
}

type t50SupEngKeyUser struct {
	Name     string `json:"name"`
	Category string `json:"category"` // 医院|学校|消防重点单位|大型商业体|政务中心
	Level    string `json:"level"`    // 特级|一级|二级
	Measure  string `json:"measure"`
}

// ---------------------------------------------------------------- 通用工具函数

func t50SupEngNextCode(prefix string) string {
	n := atomic.AddUint32(&t50SupEngSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t50SupEngRound(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t50SupEngID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50SupEngActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "供水调度专责"
}

func t50SupEngParseDate(raw string) (time.Time, string, bool) {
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

func t50SupEngPage(c *gin.Context) (int, int) {
	p, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || p < 1 {
		p = 1
	}
	s, err := strconv.Atoi(c.DefaultQuery("size", "15"))
	if err != nil || s < 1 {
		s = 15
	}
	if s > 100 {
		s = 100
	}
	return p, s
}

func t50SupEngPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t50SupEngScopePlantFilter(c *gin.Context, sc *mw.Scope, q *gorm.DB) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		if len(sc.PlantIDs) == 0 {
			return q.Where("1 = 0"), true
		}
		return q.Where("plant_id IN ?", sc.PlantIDs), true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站供水工程与管网数据")
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t50SupEngCheckPlant(c *gin.Context, sc *mw.Scope, pid uint) bool {
	if pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "必须指定所属供水厂站")
		return false
	}
	if !bizHasPlant(sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站供水工程数据")
		return false
	}
	return true
}

func t50SupEngCalcSlaStatus(sla int, elapsed float64, stage string) string {
	if stage == "rejected" {
		return "on_time"
	}
	if elapsed > float64(sla) {
		return "overdue"
	}
	if elapsed >= float64(sla)*0.75 {
		return "warn"
	}
	return "on_time"
}

func t50SupEngCalcEnergySave(dayMpa, nightMpa float64) float64 {
	if dayMpa <= 0 || nightMpa >= dayMpa {
		return 0
	}
	drop := dayMpa - nightMpa
	// 泵站夜间变频降压节能经验公式：电功率近似与扬程成正比，叠加减漏节电系数 1.15
	pct := (drop / dayMpa) * 100.0 * 1.15
	if pct > 38 {
		pct = 38
	}
	return t50SupEngRound(pct, 2)
}

func t50SupEngFillInstall(r *T50InstallProject, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	r.ProjectTypeName = t50SupEngProjTypeName[r.ProjectType]
	r.StageName = t50SupEngStageName[r.Stage]
	r.SlaStatusName = t50SupEngSlaStatusName[r.SlaStatus]
}

func t50SupEngFillRoom(r *T50SecPumpHandover, pnames map[uint]string, cleanCnt map[uint]int64, now time.Time) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	r.HandoverTypeName = t50SupEngHandoverTypeName[r.HandoverType]
	r.HandoverStageName = t50SupEngHandoverStageName[r.HandoverStage]
	if cleanCnt != nil {
		r.CleanCount = cleanCnt[r.ID]
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	if due, _, ok := t50SupEngParseDate(r.NextCleanDueDate); ok {
		diff := int(math.Round(due.Sub(today).Hours() / 24.0))
		r.CleanDaysRemaining = diff
		r.CleanOverdue = diff < 0
	}
}

func t50SupEngFillClean(r *T50SecCleanRecord, pnames map[uint]string, rnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	if rnames != nil {
		r.CommunityName = rnames[r.RoomID]
	}
	r.CleanStatusName = t50SupEngCleanStatusName[r.CleanStatus]
}

func t50SupEngFillValve(r *T50PipeValve, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	r.ValveTypeName = t50SupEngValveTypeName[r.ValveType]
	r.TurnDirName = t50SupEngTurnDirName[r.TurnDir]
	r.WellCondName = t50SupEngWellCondName[r.WellCondition]
}

func t50SupEngFillSim(r *T50BurstSimulation, pnames map[uint]string) {
	if r == nil {
		return
	}
	r.PlantName = pnames[r.PlantID]
	r.StatusName = t50SupEngSimStatusName[r.Status]
	var stuck []t50SupEngValveRef
	if r.StuckValvesJson != "" && json.Unmarshal([]byte(r.StuckValvesJson), &stuck) == nil && len(stuck) > 0 {
		r.ExpandedTriggered = true
	}
}

func t50SupEngToValveRef(v T50PipeValve, role string) t50SupEngValveRef {
	return t50SupEngValveRef{
		ID:            v.ID,
		ValveCode:     v.ValveCode,
		RoadSection:   v.RoadSection,
		PipeDn:        v.PipeDn,
		ValveType:     v.ValveType,
		ValveTypeName: t50SupEngValveTypeName[v.ValveType],
		TurnDir:       v.TurnDir,
		FullTurns:     v.FullTurns,
		WellCondition: v.WellCondition,
		WellCondName:  t50SupEngWellCondName[v.WellCondition],
		UpstreamNode:  v.UpstreamNode,
		Downstream:    v.DownstreamNode,
		Role:          role,
	}
}

// t50SupEngOrificeLeak 计算爆管孔口出流瞬时漏损流量 (m³/h)
// 物理公式：Q = Cd * A_eq * sqrt(2 * g * H) * 3600
// 其中 H = Pressure(MPa) * 102 m 水柱，等效破口面积取主管横截面积的 12%（局部环裂/撕裂典型值）。
func t50SupEngOrificeLeak(dnMm int, pressureMpa, hours float64) (float64, float64) {
	if dnMm < 50 {
		dnMm = 150
	}
	if pressureMpa <= 0 {
		pressureMpa = 0.28
	}
	if hours <= 0 {
		hours = 4
	}
	dM := float64(dnMm) / 1000.0
	pipeArea := math.Pi * dM * dM / 4.0
	// 等效局部破口面积系数（小口径脆断偏大，大口径局部劈裂偏小）
	ratio := 0.16
	if dnMm >= 600 {
		ratio = 0.08
	} else if dnMm >= 400 {
		ratio = 0.11
	} else if dnMm >= 250 {
		ratio = 0.13
	}
	effArea := pipeArea * ratio
	headM := pressureMpa * 102.0
	qM3S := t50SupEngOrificeCd * effArea * math.Sqrt(2.0*t50SupEngGravityAccel*headM)
	qM3H := t50SupEngRound(qM3S*3600.0, 2)
	total := t50SupEngRound(qM3H*hours, 2)
	return qM3H, total
}

// t50SupEngCalcTankers 根据受影响户数与抢修历时测算应急送水车调派台次
func t50SupEngCalcTankers(households int, hours float64) int {
	if households <= 0 || hours <= 0 {
		return 0
	}
	// 当停水时长超过 3 小时启动应急送水
	effDays := hours / 24.0
	if effDays < 0.25 {
		effDays = 0.25
	}
	demandM3 := float64(households) * t50SupEngPersonsPerHH * (t50SupEngDailyLPerCapita / 1000.0) * effDays
	cnt := int(math.Ceil(demandM3 / t50SupEngTankerCapM3))
	if cnt < 1 {
		cnt = 1
	}
	if cnt > 60 {
		cnt = 60
	}
	return cnt
}

// t50SupEngPickKeyUsers 按分区与扩大状态返回真实语境重点保障单位列表
func t50SupEngPickKeyUsers(zoneCode string, expanded bool, dn int) []t50SupEngKeyUser {
	baseMap := map[string][]t50SupEngKeyUser{
		"DMA-GS-01": {
			{Name: "苏州市立医院本部", Category: "医院", Level: "特级", Measure: "优先切换东线双电源备供并驻场保障水车"},
			{Name: "平江实验学校", Category: "学校", Level: "一级", Measure: "提前通知校方启用屋顶蓄水箱"},
		},
		"DMA-GS-02": {
			{Name: "姑苏区消防救援大队特勤站", Category: "消防重点单位", Level: "特级", Measure: "开启相邻环网市政消火栓临时加压"},
			{Name: "观前街商业综合体", Category: "大型商业体", Level: "二级", Measure: "提前发送低峰储水告知函"},
		},
		"DMA-XC-01": {
			{Name: "相城区人民医院", Category: "医院", Level: "特级", Measure: "启动相城大道DN800联络管跨区转供"},
			{Name: "相城第一中学", Category: "学校", Level: "一级", Measure: "课间及食堂时段定点送水车驻守"},
		},
		"DMA-WZ-01": {
			{Name: "吴中区妇幼保健院", Category: "医院", Level: "特级", Measure: "应急供水车每2小时循环补水"},
			{Name: "太湖国际会议中心", Category: "大型商业体", Level: "一级", Measure: "启用备用水池并限压保障"},
		},
		"DMA-GX-01": {
			{Name: "苏州科技城医院", Category: "医院", Level: "特级", Measure: "双回路管网瞬时倒闸切换"},
			{Name: "高新区消防救援中队", Category: "消防重点单位", Level: "特级", Measure: "消防水鹤专管保压"},
		},
		"DMA-GY-01": {
			{Name: "苏州大学附属儿童医院", Category: "医院", Level: "特级", Measure: "双水源备供并派专员驻点测压"},
			{Name: "金鸡湖政务服务中心", Category: "政务中心", Level: "一级", Measure: "关闭非必要冷却补水阀"},
		},
	}
	list := make([]t50SupEngKeyUser, 0, 4)
	if preset, ok := baseMap[zoneCode]; ok {
		list = append(list, preset...)
	} else {
		list = append(list,
			t50SupEngKeyUser{Name: zoneCode + "辖区社区卫生服务中心", Category: "医院", Level: "一级", Measure: "驻点应急送水车保障"},
			t50SupEngKeyUser{Name: zoneCode + "辖区中心小学", Category: "学校", Level: "一级", Measure: "通知学校储水备用"},
		)
	}
	if expanded || dn >= 600 {
		list = append(list,
			t50SupEngKeyUser{Name: zoneCode + "扩大区重点消防保护单位", Category: "消防重点单位", Level: "特级", Measure: "二次扩大关阀期间启动邻区消火栓跨区供水"},
			t50SupEngKeyUser{Name: zoneCode + "周边老年养护院", Category: "医院", Level: "一级", Measure: "定向增派1台饮用水应急保障车"},
		)
	}
	return list
}

func t50SupEngBuildNotice(simCode, zoneCode, loc string, dn int, hours float64, hh int, tankers int, primary, stuck, expanded []t50SupEngValveRef, keyUsers []t50SupEngKeyUser) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("【苏州水务集团紧急停水及降压通知】\n编号：%s\n停水事由：%s DN%d 供水主干管发生突发爆管，需紧急关阀隔离抢修。\n影响分区：%s\n", simCode, loc, dn, zoneCode))
	b.WriteString(fmt.Sprintf("预计停水时长：约 %.1f 小时；预计受影响户数：约 %d 户。\n", hours, hh))
	if len(primary) > 0 {
		codes := make([]string, 0, len(primary))
		for _, v := range primary {
			codes = append(codes, fmt.Sprintf("%s(%s)", v.ValveCode, v.RoadSection))
		}
		b.WriteString("一次关阀清单：" + strings.Join(codes, "、") + "。\n")
	}
	if len(stuck) > 0 {
		scodes := make([]string, 0, len(stuck))
		for _, v := range stuck {
			scodes = append(scodes, v.ValveCode)
		}
		ecodes := make([]string, 0, len(expanded))
		for _, v := range expanded {
			ecodes = append(ecodes, fmt.Sprintf("%s(%s)", v.ValveCode, v.RoadSection))
		}
		b.WriteString(fmt.Sprintf("风险升级提示：检测到 %s 存在锈死卡涩无法正常关断，已自动触发二次扩大关阀方案（增关：%s）。\n", strings.Join(scodes, "、"), strings.Join(ecodes, "、")))
	}
	if len(keyUsers) > 0 {
		unames := make([]string, 0, len(keyUsers))
		for _, u := range keyUsers {
			unames = append(unames, u.Name)
		}
		b.WriteString("重点保障单位：" + strings.Join(unames, "、") + "。\n")
	}
	b.WriteString(fmt.Sprintf("应急供水保障：集团调度中心将调派 %d 台次应急送水车前往停水片区定点轮换保供。\n温馨提示：请沿线用户提前做好储水准备，复水后如出现短暂浑水属管壁冲刷正常现象，请放水数分钟待清澈后使用；24小时服务热线：0512-65111515。", tankers))
	return b.String()
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50SupplyEng(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50InstallProject{},
			&T50SecPumpHandover{},
			&T50SecCleanRecord{},
			&T50PipeValve{},
			&T50BurstSimulation{},
		); err != nil {
			fmt.Println("t50supeng automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50SupplyEngDemoData(h.DB)
		}
	}

	g := a.Group("/biz/t50-supply-eng", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "cis"))

	bizR(g, "GET", "/overview", "供水报装、二供统管洗消与爆管仿真总览", h.t50SupEngOverview)

	// 获得用水极速报装全生命周期
	bizR(g, "GET", "/installs", "查询获得用水报装工程台账", h.t50SupEngInstallList)
	bizR(g, "GET", "/installs/:id/detail", "查询报装工程全景详情", h.t50SupEngInstallDetail)
	bizR(g, "POST", "/installs", "新建获得用水报装接水工程", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngInstallCreate)
	bizR(g, "POST", "/installs/:id/advance", "推进报装工程流转节点", bizNeedAny("order.dispatch.edit", "report.daily.edit", "report.daily.approve", "safety.hazard.accept"), h.t50SupEngInstallAdvance)

	// 二次供水产权统管移交与五步洗消
	bizR(g, "GET", "/sec-rooms", "查询二供统管泵房与六维安防台账", h.t50SupEngSecRoomList)
	bizR(g, "GET", "/sec-rooms/:id/detail", "查询二供泵房全景及历次洗消记录", h.t50SupEngSecRoomDetail)
	bizR(g, "POST", "/sec-rooms", "登记二供泵房产权移交档案", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngSecRoomCreate)
	bizR(g, "POST", "/sec-rooms/:id/clean", "登记水箱五步清洗消毒与CMA复检", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngSecRoomClean)

	// 管网关键阀门全生命周期台账
	bizR(g, "GET", "/valves", "查询供水管网关键阀门台账", h.t50SupEngValveList)
	bizR(g, "POST", "/valves", "新建供水管网关键阀门档案", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngValveCreate)
	bizR(g, "POST", "/valves/:id/exercise", "记录阀门启闭活动保养及井室状态", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngValveExercise)

	// 管网爆管关阀影响推演仿真引擎
	bizR(g, "GET", "/burst-sims", "查询爆管关阀仿真推演记录", h.t50SupEngBurstSimList)
	bizR(g, "GET", "/burst-sims/:id/detail", "查询爆管仿真与停水公告详情", h.t50SupEngBurstSimDetail)
	bizR(g, "POST", "/burst-sims/simulate", "运行水力爆管关阀影响推演仿真", bizNeedAny("order.dispatch.edit", "order.leak.handle", "report.daily.edit"), h.t50SupEngBurstSimRun)
	bizR(g, "POST", "/burst-sims/:id/dispatch", "派发爆管抢修工单", bizNeedAny("report.daily.approve", "order.dispatch.edit", "safety.hazard.accept"), h.t50SupEngBurstSimDispatch)
	bizR(g, "POST", "/burst-sims/:id/restore", "核验排气冲洗并恢复供水闭环", bizNeedAny("report.daily.approve", "order.dispatch.edit", "safety.hazard.accept"), h.t50SupEngBurstSimRestore)
}

// ---------------------------------------------------------------- 总览大盘接口

func (h *H) t50SupEngOverview(c *gin.Context) {
	sc := mw.Get(c)
	iq, ok := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50InstallProject{}))
	if !ok {
		return
	}
	rq, _ := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50SecPumpHandover{}))
	vq, _ := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50PipeValve{}))
	sq, _ := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50BurstSimulation{}))
	cq, _ := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50SecCleanRecord{}))

	var installs []T50InstallProject
	var rooms []T50SecPumpHandover
	var valves []T50PipeValve
	var sims []T50BurstSimulation
	var cleans []T50SecCleanRecord

	iq.Find(&installs)
	rq.Find(&rooms)
	vq.Find(&valves)
	sq.Find(&sims)
	cq.Find(&cleans)

	now := bizNow()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)

	// 1. 报装 KPI & 阶段漏斗
	stageCnt := map[string]int{}
	activeInstalls := 0
	onTimeInstalls := 0
	validForSla := 0
	for _, it := range installs {
		stageCnt[it.Stage]++
		if it.Stage != "connected" && it.Stage != "rejected" {
			activeInstalls++
		}
		if it.Stage != "rejected" {
			validForSla++
			if it.SlaStatus != "overdue" {
				onTimeInstalls++
			}
		}
	}
	slaRate := 100.0
	if validForSla > 0 {
		slaRate = t50SupEngRound(float64(onTimeInstalls)*100.0/float64(validForSla), 1)
	}
	stageSeries := make([]map[string]any, 0, len(t50SupEngStageOrder)+1)
	for _, st := range t50SupEngStageOrder {
		stageSeries = append(stageSeries, map[string]any{
			"stage": st,
			"name":  t50SupEngStageName[st],
			"count": stageCnt[st],
		})
	}
	if stageCnt["rejected"] > 0 {
		stageSeries = append(stageSeries, map[string]any{
			"stage": "rejected",
			"name":  t50SupEngStageName["rejected"],
			"count": stageCnt["rejected"],
		})
	}

	// 按报装类型 SLA 达标统计
	typeStat := map[string]struct {
		Total  int
		OnTime int
	}{}
	for _, it := range installs {
		if it.Stage == "rejected" {
			continue
		}
		s := typeStat[it.ProjectType]
		s.Total++
		if it.SlaStatus != "overdue" {
			s.OnTime++
		}
		typeStat[it.ProjectType] = s
	}
	slaByType := []map[string]any{}
	for _, k := range []string{"micro_3d", "std_5d", "major_10d"} {
		st := typeStat[k]
		rate := 100.0
		if st.Total > 0 {
			rate = t50SupEngRound(float64(st.OnTime)*100.0/float64(st.Total), 1)
		}
		slaByType = append(slaByType, map[string]any{
			"type":     k,
			"name":     t50SupEngProjTypeName[k],
			"total":    st.Total,
			"onTime":   st.OnTime,
			"ratePct":  rate,
			"slaLimit": t50SupEngProjTypeSLA[k],
		})
	}

	// 2. 二供泵房 KPI & 降压节电/洗消倒计时图表
	overdueCleanCnt := 0
	soonCleanCnt := 0
	energySum := 0.0
	roomSeries := make([]map[string]any, 0, len(rooms))
	for _, rm := range rooms {
		energySum += rm.EnergySavePct
		daysLeft := 999
		if due, _, ok := t50SupEngParseDate(rm.NextCleanDueDate); ok {
			daysLeft = int(math.Round(due.Sub(today).Hours() / 24.0))
			if daysLeft < 0 {
				overdueCleanCnt++
			} else if daysLeft <= 30 {
				soonCleanCnt++
			}
		}
		roomSeries = append(roomSeries, map[string]any{
			"roomCode":          rm.RoomCode,
			"name":              rm.CommunityName,
			"energySavePct":     rm.EnergySavePct,
			"targetPressureMpa": rm.TargetPressureMpa,
			"nightPressureMpa":  rm.NightPressureMpa,
			"daysRemaining":     daysLeft,
			"overdue":           daysLeft < 0,
		})
	}
	avgEnergySave := 0.0
	if len(rooms) > 0 {
		avgEnergySave = t50SupEngRound(energySum/float64(len(rooms)), 2)
	}
	sort.Slice(roomSeries, func(i, j int) bool {
		return roomSeries[i]["daysRemaining"].(int) < roomSeries[j]["daysRemaining"].(int)
	})

	qualifiedCleanCnt := 0
	failedCleanCnt := 0
	for _, cl := range cleans {
		if cl.CleanStatus == "qualified" {
			qualifiedCleanCnt++
		} else if cl.CleanStatus == "failed" {
			failedCleanCnt++
		}
	}

	// 3. 管网阀门 KPI & 井室状态分布
	goodValveCnt := 0
	stuckValveCnt := 0
	criticalValveCnt := 0
	zoneSet := map[string]struct{}{}
	condCnt := map[string]int{}
	for _, v := range valves {
		zoneSet[v.ZoneCode] = struct{}{}
		condCnt[v.WellCondition]++
		if v.CriticalFlag {
			criticalValveCnt++
		}
		if v.WellCondition == "good" {
			goodValveCnt++
		}
		if v.WellCondition == "stuck" {
			stuckValveCnt++
		}
	}
	valveGoodRate := 100.0
	if len(valves) > 0 {
		valveGoodRate = t50SupEngRound(float64(goodValveCnt)*100.0/float64(len(valves)), 1)
	}
	zoneCodes := make([]string, 0, len(zoneSet))
	for z := range zoneSet {
		zoneCodes = append(zoneCodes, z)
	}
	sort.Strings(zoneCodes)

	// 4. 爆管仿真 KPI & 漏损/送水车汇总
	totalEstLoss := 0.0
	totalTankers := 0
	expandedSimCnt := 0
	simSeries := make([]map[string]any, 0, len(sims))
	for _, sm := range sims {
		totalEstLoss += sm.EstTotalLossM3
		totalTankers += sm.TankerCountNeeded
		var stks []t50SupEngValveRef
		if sm.StuckValvesJson != "" && json.Unmarshal([]byte(sm.StuckValvesJson), &stks) == nil && len(stks) > 0 {
			expandedSimCnt++
		}
		simSeries = append(simSeries, map[string]any{
			"simCode":            sm.SimCode,
			"zoneCode":           sm.ZoneCode,
			"dn":                 sm.BurstPipeDn,
			"estLeakRateM3H":     sm.EstLeakRateM3H,
			"estTotalLossM3":     sm.EstTotalLossM3,
			"affectedHouseholds": sm.AffectedHouseholds,
			"tankerCountNeeded":  sm.TankerCountNeeded,
			"expanded":           len(stks) > 0,
		})
	}
	valveCondSeries := []map[string]any{}
	for _, k := range []string{"good", "silted", "flooded", "stuck"} {
		valveCondSeries = append(valveCondSeries, map[string]any{
			"condition": k,
			"name":      t50SupEngWellCondName[k],
			"count":     condCnt[k],
		})
	}

	resp.OK(c, gin.H{
		"installTotal":       len(installs),
		"installActive":      activeInstalls,
		"installConnected":   stageCnt["connected"],
		"installSlaRatePct":  slaRate,
		"installStageSeries": stageSeries,
		"installSlaByType":   slaByType,
		"secRoomTotal":       len(rooms),
		"secOverdueClean":    overdueCleanCnt,
		"secSoonClean":       soonCleanCnt,
		"secAvgEnergySave":   avgEnergySave,
		"secCleanTotal":      len(cleans),
		"secCleanQualified":  qualifiedCleanCnt,
		"secCleanFailed":     failedCleanCnt,
		"secRoomSeries":      roomSeries,
		"valveTotal":         len(valves),
		"valveCriticalTotal": criticalValveCnt,
		"valveGoodRatePct":   valveGoodRate,
		"valveStuckCount":    stuckValveCnt,
		"valveCondSeries":    valveCondSeries,
		"zoneCodes":          zoneCodes,
		"simTotal":           len(sims),
		"simExpandedCount":   expandedSimCnt,
		"simTotalEstLossM3":  t50SupEngRound(totalEstLoss, 1),
		"simTotalTankers":    totalTankers,
		"simSeries":          simSeries,
	})
}

// ---------------------------------------------------------------- 模块一：获得用水极速报装全生命周期

func (h *H) t50SupEngInstallList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50InstallProject{}))
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("stage")); st != "" {
		q = q.Where("stage = ?", st)
	}
	if pt := strings.TrimSpace(c.Query("projectType")); pt != "" {
		q = q.Where("project_type = ?", pt)
	}
	if sla := strings.TrimSpace(c.Query("slaStatus")); sla != "" {
		q = q.Where("sla_status = ?", sla)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("proj_code LIKE ? OR applicant_org LIKE ? OR project_name LIKE ? OR linked_account_no LIKE ?", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := t50SupEngPage(c)
	var rows []T50InstallProject
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)

	pids := make([]uint, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.PlantID)
	}
	pnames := t50SupEngPlantMap(h.DB, pids)
	for i := range rows {
		t50SupEngFillInstall(&rows[i], pnames)
	}
	resp.OK(c, resp.Page{List: rows, Total: total})
}

func (h *H) t50SupEngInstallDetail(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var row T50InstallProject
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该报装工程档案")
		return
	}
	sc := mw.Get(c)
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站报装工程")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{row.PlantID})
	t50SupEngFillInstall(&row, pnames)

	gates := []map[string]any{
		{
			"name":     "营商环境红线外0收费",
			"standard": "红线外接入工程费用 = 0 元（国办函〔2020〕129号）",
			"actual":   fmt.Sprintf("%.2f 元", row.RedlineOutsideFee),
			"pass":     row.RedlineOutsideFee == 0,
		},
		{
			"name":     "竣工水压试验",
			"standard": "≥ 0.90 MPa（保压30min无渗漏）",
			"actual":   fmt.Sprintf("%.2f MPa", row.PressureTestMpa),
			"pass":     row.PressureTestMpa >= t50SupEngPressureTestMinMpa,
		},
		{
			"name":     "管网冲洗消毒游离氯",
			"standard": "≥ 20.0 mg/L",
			"actual":   fmt.Sprintf("%.1f mg/L", row.DisinfectClMgL),
			"pass":     row.DisinfectClMgL >= t50SupEngDisinfectClMin,
		},
		{
			"name":     "消毒浸泡时长",
			"standard": "≥ 24 小时",
			"actual":   fmt.Sprintf("%.1f h", row.DisinfectHours),
			"pass":     row.DisinfectHours >= t50SupEngDisinfectHoursMin,
		},
	}
	var syncedAccount any
	if strings.TrimSpace(row.LinkedAccountNo) != "" && h.DB.Migrator().HasTable(&T42CisAccount{}) {
		var acc T42CisAccount
		if h.DB.Where("account_code = ?", row.LinkedAccountNo).Limit(1).Find(&acc); acc.ID > 0 {
			syncedAccount = acc
		}
	}
	var syncedMeter any
	if strings.TrimSpace(row.LinkedMeterCode) != "" && h.DB.Migrator().HasTable(&T48CisWaterMeter{}) {
		var meter T48CisWaterMeter
		if h.DB.Where("meter_code = ?", row.LinkedMeterCode).Limit(1).Find(&meter); meter.ID > 0 {
			syncedMeter = meter
		}
	}
	resp.OK(c, gin.H{"project": row, "gates": gates, "syncedAccount": syncedAccount, "syncedMeter": syncedMeter})
}

func (h *H) t50SupEngInstallCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID           uint    `json:"plantId"`
		ApplicantOrg      string  `json:"applicantOrg"`
		ProjectName       string  `json:"projectName"`
		ProjectType       string  `json:"projectType"`
		DesignDn          int     `json:"designDn"`
		DailyDemandM3     float64 `json:"dailyDemandM3"`
		SurveyCoord       string  `json:"surveyCoord"`
		RedlineOutsideFee float64 `json:"redlineOutsideFee"`
		InsideBudgetWan   float64 `json:"insideBudgetWan"`
		ElapsedDays       float64 `json:"elapsedDays"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "报装请求参数解析失败")
		return
	}
	if !t50SupEngCheckPlant(c, sc, req.PlantID) {
		return
	}
	// 硬红线：国办函〔2020〕129号
	if req.RedlineOutsideFee > 0 {
		resp.Fail(c, http.StatusBadRequest, "依据国办函〔2020〕129号，建筑区划红线外接入工程严禁向用户收费")
		return
	}
	if req.RedlineOutsideFee < 0 {
		resp.Fail(c, http.StatusBadRequest, "红线外工程费用不能为负数")
		return
	}
	sla, ok := t50SupEngProjTypeSLA[req.ProjectType]
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "报装工程类型必须为 micro_3d / std_5d / major_10d")
		return
	}
	if strings.TrimSpace(req.ApplicantOrg) == "" || strings.TrimSpace(req.ProjectName) == "" {
		resp.Fail(c, http.StatusBadRequest, "申报单位与工程名称不能为空")
		return
	}
	if req.DesignDn < 25 || req.DesignDn > 300 {
		resp.Fail(c, http.StatusBadRequest, "报装口径须在 DN25 ~ DN300 之间")
		return
	}
	if req.DailyDemandM3 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "预计日均用水量必须大于 0 m³")
		return
	}
	elapsed := req.ElapsedDays
	if elapsed < 0 {
		elapsed = 0
	}
	row := T50InstallProject{
		ProjCode:          t50SupEngNextCode("BZ"),
		PlantID:           req.PlantID,
		ApplicantOrg:      strings.TrimSpace(req.ApplicantOrg),
		ProjectName:       strings.TrimSpace(req.ProjectName),
		ProjectType:       req.ProjectType,
		SlaWorkdays:       sla,
		ElapsedDays:       t50SupEngRound(elapsed, 1),
		SlaStatus:         t50SupEngCalcSlaStatus(sla, elapsed, "accepted"),
		DesignDn:          req.DesignDn,
		DailyDemandM3:     t50SupEngRound(req.DailyDemandM3, 1),
		SurveyCoord:       strings.TrimSpace(req.SurveyCoord),
		RedlineOutsideFee: 0,
		InsideBudgetWan:   t50SupEngRound(math.Max(0, req.InsideBudgetWan), 2),
		Stage:             "accepted",
		Note:              strings.TrimSpace(req.Note),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存报装工程失败："+err.Error())
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{row.PlantID})
	t50SupEngFillInstall(&row, pnames)
	resp.OK(c, row)
}

func (h *H) t50SupEngInstallAdvance(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var req struct {
		Action            string  `json:"action"` // survey|quote|start|test-accept|connect|reject
		SurveyCoord       string  `json:"surveyCoord"`
		SurveyorName      string  `json:"surveyorName"`
		ApproverName      string  `json:"approverName"`
		RedlineOutsideFee float64 `json:"redlineOutsideFee"`
		InsideBudgetWan   float64 `json:"insideBudgetWan"`
		PaidFlag          *bool   `json:"paidFlag"`
		PressureTestMpa   float64 `json:"pressureTestMpa"`
		DisinfectClMgL    float64 `json:"disinfectClMgL"`
		DisinfectHours    float64 `json:"disinfectHours"`
		ElapsedDays       *float64 `json:"elapsedDays"`
		RejectReason      string  `json:"rejectReason"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "流转参数解析失败")
		return
	}
	sc := mw.Get(c)
	actor := t50SupEngActor(c)
	now := bizNow()

	action := strings.TrimSpace(req.Action)
	if action == "quote" || action == "quoted" || strings.Contains(action, "test") || action == "connect" || action == "reject" {
		b := bizGet(c)
		if !b.admin() && !b.can("report.daily.approve") && !b.can("safety.hazard.accept") {
			resp.Fail(c, http.StatusForbidden, "无操作权限：预算审核/试压验收/装表通水/退回须具备审批签发权限")
			return
		}
	}

	var updated T50InstallProject
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var row T50InstallProject
		if e := tx.First(&row, id).Error; e != nil {
			resp.Fail(c, http.StatusNotFound, "未找到该报装工程")
			return e
		}
		if !bizHasPlant(sc, row.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权操作其他厂站报装工程")
			return fmt.Errorf("forbidden")
		}
		// 红线外 0 收费硬门禁贯穿全周期
		if req.RedlineOutsideFee > 0 {
			resp.Fail(c, http.StatusBadRequest, "依据国办函〔2020〕129号，建筑区划红线外接入工程严禁向用户收费")
			return fmt.Errorf("redline")
		}
		switch action {
		case "survey":
			if row.Stage != "accepted" {
				resp.Fail(c, http.StatusBadRequest, "仅[受理登记]状态可推进联合踏勘，严禁跳步")
				return fmt.Errorf("stage")
			}
			coord := strings.TrimSpace(req.SurveyCoord)
			if coord == "" {
				coord = strings.TrimSpace(row.SurveyCoord)
			}
			if coord == "" {
				resp.Fail(c, http.StatusBadRequest, "联合踏勘必须填写接驳坐标与管网桩号")
				return fmt.Errorf("coord")
			}
			surveyor := strings.TrimSpace(req.SurveyorName)
			if surveyor == "" {
				surveyor = actor
			}
			row.SurveyCoord = coord
			row.SurveyorName = surveyor
			row.SurveyedAt = &now
			row.Stage = "surveyed"
		case "quote":
			if row.Stage != "surveyed" {
				resp.Fail(c, http.StatusBadRequest, "仅[联合踏勘]完成后方可核定方案预算，严禁跳步")
				return fmt.Errorf("stage")
			}
			approver := strings.TrimSpace(req.ApproverName)
			if approver == "" {
				approver = actor
			}
			// 审勘分离：审核人与踏勘人禁同人
			if strings.TrimSpace(row.SurveyorName) != "" && approver == strings.TrimSpace(row.SurveyorName) {
				resp.Fail(c, http.StatusBadRequest, "方案预算审核人与联合踏勘人不得为同一人（审勘分离硬门禁）")
				return fmt.Errorf("same_person")
			}
			row.ApproverName = approver
			row.RedlineOutsideFee = 0
			if req.InsideBudgetWan > 0 {
				row.InsideBudgetWan = t50SupEngRound(req.InsideBudgetWan, 2)
			}
			row.QuotedAt = &now
			row.Stage = "quoted"
		case "start":
			if row.Stage != "quoted" {
				resp.Fail(c, http.StatusBadRequest, "仅[方案预算]核定后方可开工接入，严禁跳步")
				return fmt.Errorf("stage")
			}
			if req.PaidFlag != nil {
				row.PaidFlag = *req.PaidFlag
			} else if row.InsideBudgetWan == 0 {
				row.PaidFlag = true
			}
			row.StartedAt = &now
			row.Stage = "constructing"
		case "test-accept":
			if row.Stage != "constructing" {
				resp.Fail(c, http.StatusBadRequest, "仅[施工接入]完成后方可进行竣工试压消毒验收，严禁跳步")
				return fmt.Errorf("stage")
			}
			if req.PressureTestMpa < t50SupEngPressureTestMinMpa {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("水压试验压力 %.2f MPa 未达标（须 ≥ %.2f MPa 保压30min无渗漏），严禁通过验收", req.PressureTestMpa, t50SupEngPressureTestMinMpa))
				return fmt.Errorf("pressure")
			}
			if req.DisinfectClMgL < t50SupEngDisinfectClMin {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("管网冲洗消毒游离氯 %.1f mg/L 未达标（须 ≥ %.1f mg/L），严禁通过验收", req.DisinfectClMgL, t50SupEngDisinfectClMin))
				return fmt.Errorf("disinfect_cl")
			}
			if req.DisinfectHours < t50SupEngDisinfectHoursMin {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("消毒浸泡时长 %.1f h 未达标（须 ≥ %.0f 小时），严禁通过验收", req.DisinfectHours, t50SupEngDisinfectHoursMin))
				return fmt.Errorf("disinfect_hours")
			}
			row.PressureTestMpa = t50SupEngRound(req.PressureTestMpa, 2)
			row.DisinfectClMgL = t50SupEngRound(req.DisinfectClMgL, 1)
			row.DisinfectHours = t50SupEngRound(req.DisinfectHours, 1)
			row.TestedAt = &now
			row.Stage = "tested"
		case "connect":
			if row.Stage != "tested" {
				resp.Fail(c, http.StatusBadRequest, "仅[试压消毒]验收合格后方可装表通水，严禁跳步")
				return fmt.Errorf("stage")
			}
			// 二次校验防止脏数据绕过
			if row.PressureTestMpa < t50SupEngPressureTestMinMpa || row.DisinfectClMgL < t50SupEngDisinfectClMin || row.DisinfectHours < t50SupEngDisinfectHoursMin {
				resp.Fail(c, http.StatusBadRequest, "试压或消毒指标不达标，严禁装表通水")
				return fmt.Errorf("gate")
			}
			if strings.TrimSpace(row.LinkedAccountNo) == "" {
				row.LinkedAccountNo = fmt.Sprintf("CIS-3205-%06d", 500000+row.ID)
			}
			if strings.TrimSpace(row.LinkedMeterCode) == "" {
				row.LinkedMeterCode = fmt.Sprintf("WM-DN%d-%04d", row.DesignDn, row.ID)
			}
			row.ConnectedAt = &now
			row.Stage = "connected"

			clipStr := func(s string, maxLen int) string {
				s = strings.TrimSpace(s)
				rs := []rune(s)
				if len(rs) > maxLen {
					return string(rs[:maxLen])
				}
				return s
			}
			custType := "商业"
			switch row.ProjectType {
			case "major_10d":
				custType = "市政"
			case "std_5d":
				custType = "工业"
			case "micro_3d":
				custType = "商业"
			}
			installAddr := strings.TrimSpace(row.ProjectName)
			if strings.TrimSpace(row.SurveyCoord) != "" {
				installAddr = installAddr + "（" + strings.TrimSpace(row.SurveyCoord) + "）"
			}
			if tx.Migrator().HasTable(&T42CisAccount{}) {
				var acc T42CisAccount
				tx.Where("account_code = ?", row.LinkedAccountNo).Limit(1).Find(&acc)
				if acc.ID == 0 {
					acc = T42CisAccount{
						AccountCode:  row.LinkedAccountNo,
						PlantID:      row.PlantID,
						CustomerName: clipStr(row.ApplicantOrg, 128),
						CustomerType: custType,
						Address:      clipStr(installAddr, 255),
						MeterCode:    row.LinkedMeterCode,
						MeterDnMm:    row.DesignDn,
						InstallAppID: row.ID,
						Status:       "normal",
						BoundAt:      &now,
					}
					if e := tx.Create(&acc).Error; e != nil {
						resp.Fail(c, http.StatusInternalServerError, "同步营销户档失败："+e.Error())
						return e
					}
				} else {
					acc.PlantID = row.PlantID
					acc.CustomerName = clipStr(row.ApplicantOrg, 128)
					acc.CustomerType = custType
					acc.Address = clipStr(installAddr, 255)
					acc.MeterCode = row.LinkedMeterCode
					acc.MeterDnMm = row.DesignDn
					acc.InstallAppID = row.ID
					acc.Status = "normal"
					acc.BoundAt = &now
					if e := tx.Save(&acc).Error; e != nil {
						resp.Fail(c, http.StatusInternalServerError, "更新营销户档失败："+e.Error())
						return e
					}
				}
			}
			if tx.Migrator().HasTable(&T48CisWaterMeter{}) {
				meterType := "nb_ultrasonic"
				cycleYears := 4
				if row.DesignDn >= 50 {
					meterType = "electromagnetic"
				} else if row.DesignDn <= 25 {
					cycleYears = 6
				}
				verifyDate := now.Format("2006-01-02")
				nextDue := now.AddDate(cycleYears, 0, 0).Format("2006-01-02")
				var meter T48CisWaterMeter
				tx.Where("meter_code = ?", row.LinkedMeterCode).Limit(1).Find(&meter)
				if meter.ID == 0 {
					meter = T48CisWaterMeter{
						MeterCode:      row.LinkedMeterCode,
						PlantID:        row.PlantID,
						AccountNo:      row.LinkedAccountNo,
						CustomerName:   clipStr(row.ApplicantOrg, 128),
						CaliberDn:      row.DesignDn,
						MeterType:      meterType,
						Manufacturer:   "报装自动建档",
						VerifyCertNo:   fmt.Sprintf("JJG-BZ-%s", row.ProjCode),
						LastVerifyDate: verifyDate,
						CycleYears:     cycleYears,
						NextDueDate:    nextDue,
						InstallAddr:    clipStr(installAddr, 255),
						Status:         "installed",
						Note:           clipStr(fmt.Sprintf("由报装工程 %s 装表通水自动落户生成", row.ProjCode), 512),
					}
					if e := tx.Create(&meter).Error; e != nil {
						resp.Fail(c, http.StatusInternalServerError, "同步水表台账失败："+e.Error())
						return e
					}
				} else {
					meter.PlantID = row.PlantID
					meter.AccountNo = row.LinkedAccountNo
					meter.CustomerName = clipStr(row.ApplicantOrg, 128)
					meter.CaliberDn = row.DesignDn
					meter.MeterType = meterType
					meter.InstallAddr = clipStr(installAddr, 255)
					meter.Status = "installed"
					meter.Note = clipStr(fmt.Sprintf("由报装工程 %s 装表通水自动落户更新", row.ProjCode), 512)
					if e := tx.Save(&meter).Error; e != nil {
						resp.Fail(c, http.StatusInternalServerError, "更新水表台账失败："+e.Error())
						return e
					}
				}
			}
		case "reject":
			if row.Stage == "connected" || row.Stage == "rejected" {
				resp.Fail(c, http.StatusBadRequest, "已通水或已退回工程无法再次退回")
				return fmt.Errorf("stage")
			}
			reason := strings.TrimSpace(req.RejectReason)
			if reason == "" {
				reason = strings.TrimSpace(req.Note)
			}
			if reason == "" {
				resp.Fail(c, http.StatusBadRequest, "退回终止必须填写退回原因说明")
				return fmt.Errorf("reason")
			}
			row.RejectReason = reason
			row.Stage = "rejected"
		default:
			resp.Fail(c, http.StatusBadRequest, "不支持的报装流转动作："+action)
			return fmt.Errorf("action")
		}
		if req.ElapsedDays != nil && *req.ElapsedDays >= 0 {
			row.ElapsedDays = t50SupEngRound(*req.ElapsedDays, 1)
		}
		if strings.TrimSpace(req.Note) != "" {
			row.Note = strings.TrimSpace(req.Note)
		}
		row.SlaStatus = t50SupEngCalcSlaStatus(row.SlaWorkdays, row.ElapsedDays, row.Stage)
		if e := tx.Save(&row).Error; e != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新报装工程状态失败")
			return e
		}
		updated = row
		return nil
	})
	if err != nil {
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{updated.PlantID})
	t50SupEngFillInstall(&updated, pnames)
	resp.OK(c, updated)
}

// ---------------------------------------------------------------- 模块二：二供泵房统管移交与五步洗消

func (h *H) t50SupEngSecRoomList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50SecPumpHandover{}))
	if !ok {
		return
	}
	if ht := strings.TrimSpace(c.Query("handoverType")); ht != "" {
		q = q.Where("handover_type = ?", ht)
	}
	if hs := strings.TrimSpace(c.Query("handoverStage")); hs != "" {
		q = q.Where("handover_stage = ?", hs)
	}
	if dist := strings.TrimSpace(c.Query("district")); dist != "" {
		q = q.Where("district_name = ?", dist)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("room_code LIKE ? OR community_name LIKE ? OR developer_or_hoa LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := t50SupEngPage(c)
	var rows []T50SecPumpHandover
	q.Order("next_clean_due_date ASC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)

	pids := make([]uint, 0, len(rows))
	rids := make([]uint, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.PlantID)
		rids = append(rids, r.ID)
	}
	pnames := t50SupEngPlantMap(h.DB, pids)
	cleanCnt := map[uint]int64{}
	if len(rids) > 0 {
		var stat []struct {
			RoomID uint
			Cnt    int64
		}
		h.DB.Model(&T50SecCleanRecord{}).Select("room_id, count(*) as cnt").Where("room_id IN ?", rids).Group("room_id").Scan(&stat)
		for _, s := range stat {
			cleanCnt[s.RoomID] = s.Cnt
		}
	}
	now := bizNow()
	for i := range rows {
		t50SupEngFillRoom(&rows[i], pnames, cleanCnt, now)
	}
	resp.OK(c, resp.Page{List: rows, Total: total})
}

func (h *H) t50SupEngSecRoomDetail(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var room T50SecPumpHandover
	if err := h.DB.First(&room, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该二次供水泵房档案")
		return
	}
	sc := mw.Get(c)
	if !bizHasPlant(sc, room.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站二供泵房档案")
		return
	}
	var cleans []T50SecCleanRecord
	h.DB.Where("room_id = ?", room.ID).Order("clean_date DESC, id DESC").Find(&cleans)
	pnames := t50SupEngPlantMap(h.DB, []uint{room.PlantID})
	rnames := map[uint]string{room.ID: room.CommunityName}
	cleanCnt := map[uint]int64{room.ID: int64(len(cleans))}
	t50SupEngFillRoom(&room, pnames, cleanCnt, bizNow())
	for i := range cleans {
		t50SupEngFillClean(&cleans[i], pnames, rnames)
	}
	var sec t50SupEngSecurityState
	_ = json.Unmarshal([]byte(room.SecurityJson), &sec)
	resp.OK(c, gin.H{"room": room, "security": sec, "cleanRecords": cleans})
}

func (h *H) t50SupEngSecRoomCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID           uint    `json:"plantId"`
		CommunityName     string  `json:"communityName"`
		DistrictName      string  `json:"districtName"`
		DeveloperOrHoa    string  `json:"developerOrHoa"`
		HandoverType      string  `json:"handoverType"`
		DesignHouseholds  int     `json:"designHouseholds"`
		SupplyZones       string  `json:"supplyZones"`
		PumpUnitSpec      string  `json:"pumpUnitSpec"`
		TankCount         int     `json:"tankCount"`
		TankVolM3         float64 `json:"tankVolM3"`
		HandoverFundWan   float64 `json:"handoverFundWan"`
		TargetPressureMpa float64 `json:"targetPressureMpa"`
		NightPressureMpa  float64 `json:"nightPressureMpa"`
		LastCleanDate     string  `json:"lastCleanDate"`
		HandoverStage     string  `json:"handoverStage"`
		MaintLeader       string  `json:"maintLeader"`
		Note              string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "二供泵房移交参数解析失败")
		return
	}
	if !t50SupEngCheckPlant(c, sc, req.PlantID) {
		return
	}
	if strings.TrimSpace(req.CommunityName) == "" {
		resp.Fail(c, http.StatusBadRequest, "小区名称不能为空")
		return
	}
	if _, ok := t50SupEngHandoverTypeName[req.HandoverType]; !ok {
		resp.Fail(c, http.StatusBadRequest, "移交类型必须为 new_build / old_retrofit / entrusted")
		return
	}
	stage := strings.TrimSpace(req.HandoverStage)
	if stage == "" {
		stage = "applying"
	}
	if _, ok := t50SupEngHandoverStageName[stage]; !ok {
		resp.Fail(c, http.StatusBadRequest, "移交阶段取值不合法")
		return
	}
	dayP := req.TargetPressureMpa
	if dayP <= 0 {
		dayP = 0.52
	}
	nightP := req.NightPressureMpa
	if nightP <= 0 || nightP > dayP {
		nightP = t50SupEngRound(math.Max(0.28, dayP-0.07), 2)
	}
	lastDate := strings.TrimSpace(req.LastCleanDate)
	dueDate := ""
	if lt, norm, ok := t50SupEngParseDate(lastDate); ok {
		lastDate = norm
		dueDate = lt.AddDate(0, 0, t50SupEngCleanCycleDays).Format("2006-01-02")
	} else {
		now := bizNow()
		lastDate = now.Format("2006-01-02")
		dueDate = now.AddDate(0, 0, t50SupEngCleanCycleDays).Format("2006-01-02")
	}
	sec := t50SupEngSecurityState{
		Access: "normal", Video: "normal", Flood: "normal", Smoke: "normal",
		Chlorine: "normal", Turbidity: "normal", ClVal: "0.48 mg/L", TurbVal: "0.18 NTU",
	}
	secBytes, _ := json.Marshal(sec)
	row := T50SecPumpHandover{
		RoomCode:          t50SupEngNextCode("EG"),
		PlantID:           req.PlantID,
		CommunityName:     strings.TrimSpace(req.CommunityName),
		DistrictName:      strings.TrimSpace(req.DistrictName),
		DeveloperOrHoa:    strings.TrimSpace(req.DeveloperOrHoa),
		HandoverType:      req.HandoverType,
		DesignHouseholds:  req.DesignHouseholds,
		SupplyZones:       strings.TrimSpace(req.SupplyZones),
		PumpUnitSpec:      strings.TrimSpace(req.PumpUnitSpec),
		TankCount:         req.TankCount,
		TankVolM3:         t50SupEngRound(req.TankVolM3, 1),
		HandoverFundWan:   t50SupEngRound(req.HandoverFundWan, 2),
		TargetPressureMpa: t50SupEngRound(dayP, 2),
		NightPressureMpa:  t50SupEngRound(nightP, 2),
		EnergySavePct:     t50SupEngCalcEnergySave(dayP, nightP),
		SecurityJson:      string(secBytes),
		LastCleanDate:     lastDate,
		NextCleanDueDate:  dueDate,
		HandoverStage:     stage,
		MaintLeader:       strings.TrimSpace(req.MaintLeader),
		Note:              strings.TrimSpace(req.Note),
	}
	if row.TankCount <= 0 {
		row.TankCount = 2
	}
	if row.DistrictName == "" {
		row.DistrictName = "姑苏区"
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建二供泵房档案失败："+err.Error())
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{row.PlantID})
	t50SupEngFillRoom(&row, pnames, map[uint]int64{}, bizNow())
	resp.OK(c, row)
}

func (h *H) t50SupEngSecRoomClean(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var req struct {
		CleanDate         string  `json:"cleanDate"`
		DrainConfirmed    bool    `json:"drainConfirmed"`
		ScrubConfirmed    bool    `json:"scrubConfirmed"`
		SoakClMgL         float64 `json:"soakClMgL"`
		SoakMinutes       int     `json:"soakMinutes"`
		RinseTurbidityNtu float64 `json:"rinseTurbidityNtu"`
		RinseClMgL        float64 `json:"rinseClMgL"`
		ColiformPass      bool    `json:"coliformPass"`
		LabReportNo       string  `json:"labReportNo"`
		ExecutorName      string  `json:"executorName"`
		VerifierName      string  `json:"verifierName"`
		Note              string  `json:"note"`
		RecordIfFailed    bool    `json:"recordIfFailed"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "洗消复检参数解析失败")
		return
	}
	sc := mw.Get(c)
	actor := t50SupEngActor(c)
	cleanTime, cleanDate, okDate := t50SupEngParseDate(req.CleanDate)
	if !okDate {
		cleanTime = bizNow()
		cleanDate = cleanTime.Format("2006-01-02")
	}

	var reasons []string
	if !req.DrainConfirmed {
		reasons = append(reasons, "未确认水箱彻底放空")
	}
	if !req.ScrubConfirmed {
		reasons = append(reasons, "未确认内壁机械刷洗")
	}
	if req.SoakClMgL < t50SupEngSecSoakClMin {
		reasons = append(reasons, fmt.Sprintf("消毒液浓度 %.1f mg/L 低于 %.0f mg/L", req.SoakClMgL, t50SupEngSecSoakClMin))
	}
	if req.SoakMinutes < t50SupEngSecSoakMinMinutes {
		reasons = append(reasons, fmt.Sprintf("消毒浸泡时长 %d 分钟不足 %d 分钟", req.SoakMinutes, t50SupEngSecSoakMinMinutes))
	}
	if req.RinseTurbidityNtu > t50SupEngSecRinseTurbMax {
		reasons = append(reasons, fmt.Sprintf("冲洗后浊度 %.2f NTU 高于 %.1f NTU", req.RinseTurbidityNtu, t50SupEngSecRinseTurbMax))
	}
	if req.RinseClMgL < t50SupEngSecRinseClMin || req.RinseClMgL > t50SupEngSecRinseClMax {
		reasons = append(reasons, fmt.Sprintf("冲洗后游离氯 %.2f mg/L 超出 %.1f~%.1f mg/L", req.RinseClMgL, t50SupEngSecRinseClMin, t50SupEngSecRinseClMax))
	}
	if !req.ColiformPass {
		reasons = append(reasons, "总大肠菌群复检未通过")
	}
	qualified := len(reasons) == 0

	if !qualified && !req.RecordIfFailed {
		resp.Fail(c, http.StatusBadRequest, "五步洗消与水质复检未达标，严禁恢复供水："+strings.Join(reasons, "；"))
		return
	}

	var rec T50SecCleanRecord
	var room T50SecPumpHandover
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.First(&room, id).Error; e != nil {
			resp.Fail(c, http.StatusNotFound, "未找到该二供泵房")
			return e
		}
		if !bizHasPlant(sc, room.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权登记其他厂站二供洗消记录")
			return fmt.Errorf("forbidden")
		}
		execName := strings.TrimSpace(req.ExecutorName)
		if execName == "" {
			execName = actor
		}
		status := "failed"
		if qualified {
			status = "qualified"
		}
		rec = T50SecCleanRecord{
			CleanCode:         t50SupEngNextCode("QX"),
			PlantID:           room.PlantID,
			RoomID:            room.ID,
			RoomCode:          room.RoomCode,
			CleanDate:         cleanDate,
			DrainConfirmed:    req.DrainConfirmed,
			ScrubConfirmed:    req.ScrubConfirmed,
			SoakClMgL:         t50SupEngRound(req.SoakClMgL, 1),
			SoakMinutes:       req.SoakMinutes,
			RinseTurbidityNtu: t50SupEngRound(req.RinseTurbidityNtu, 2),
			RinseClMgL:        t50SupEngRound(req.RinseClMgL, 2),
			ColiformPass:      req.ColiformPass,
			LabReportNo:       strings.TrimSpace(req.LabReportNo),
			CleanStatus:       status,
			ExecutorName:      execName,
			VerifierName:      strings.TrimSpace(req.VerifierName),
			Note:              strings.TrimSpace(req.Note),
		}
		if e := tx.Create(&rec).Error; e != nil {
			resp.Fail(c, http.StatusInternalServerError, "写入洗消复检记录失败")
			return e
		}
		// 仅五步消毒且水质复检全部合格，才事务内刷新主表 180 天周期
		if qualified {
			nextDue := cleanTime.AddDate(0, 0, t50SupEngCleanCycleDays).Format("2006-01-02")
			if e := tx.Model(&room).Updates(map[string]any{
				"last_clean_date":     cleanDate,
				"next_clean_due_date": nextDue,
			}).Error; e != nil {
				resp.Fail(c, http.StatusInternalServerError, "刷新泵房洗消周期失败")
				return e
			}
			room.LastCleanDate = cleanDate
			room.NextCleanDueDate = nextDue
		}
		return nil
	})
	if err != nil {
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{room.PlantID})
	t50SupEngFillClean(&rec, pnames, map[uint]string{room.ID: room.CommunityName})
	t50SupEngFillRoom(&room, pnames, nil, bizNow())
	resp.OK(c, gin.H{"record": rec, "room": room, "failReasons": reasons})
}

// ---------------------------------------------------------------- 模块三：供水管网关键阀门全生命周期

func (h *H) t50SupEngValveList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50PipeValve{}))
	if !ok {
		return
	}
	if z := strings.TrimSpace(c.Query("zoneCode")); z != "" {
		q = q.Where("zone_code = ?", z)
	}
	if cond := strings.TrimSpace(c.Query("wellCondition")); cond != "" {
		q = q.Where("well_condition = ?", cond)
	}
	if vt := strings.TrimSpace(c.Query("valveType")); vt != "" {
		q = q.Where("valve_type = ?", vt)
	}
	if c.Query("criticalOnly") == "1" {
		q = q.Where("critical_flag = ?", true)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("valve_code LIKE ? OR road_section LIKE ? OR zone_code LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := t50SupEngPage(c)
	var rows []T50PipeValve
	q.Order("critical_flag DESC, pipe_dn DESC, id ASC").Offset((page - 1) * size).Limit(size).Find(&rows)

	pids := make([]uint, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.PlantID)
	}
	pnames := t50SupEngPlantMap(h.DB, pids)
	for i := range rows {
		t50SupEngFillValve(&rows[i], pnames)
	}
	resp.OK(c, resp.Page{List: rows, Total: total})
}

func (h *H) t50SupEngValveCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID        uint    `json:"plantId"`
		ValveCode      string  `json:"valveCode"`
		RoadSection    string  `json:"roadSection"`
		ZoneCode       string  `json:"zoneCode"`
		PipeDn         int     `json:"pipeDn"`
		ValveType      string  `json:"valveType"`
		TurnDir        string  `json:"turnDir"`
		FullTurns      int     `json:"fullTurns"`
		CurrentTurns   int     `json:"currentTurns"`
		BuriedDepthM   float64 `json:"buriedDepthM"`
		WellCondition  string  `json:"wellCondition"`
		UpstreamNode   string  `json:"upstreamNode"`
		DownstreamNode string  `json:"downstreamNode"`
		CriticalFlag   bool    `json:"criticalFlag"`
		Note           string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "阀门档案参数解析失败")
		return
	}
	if !t50SupEngCheckPlant(c, sc, req.PlantID) {
		return
	}
	if strings.TrimSpace(req.RoadSection) == "" || strings.TrimSpace(req.ZoneCode) == "" {
		resp.Fail(c, http.StatusBadRequest, "所在路段与所属分区编码不能为空")
		return
	}
	if req.PipeDn < 100 || req.PipeDn > 1200 {
		resp.Fail(c, http.StatusBadRequest, "管网阀门公称口径须在 DN100 ~ DN1200 之间")
		return
	}
	if _, ok := t50SupEngValveTypeName[req.ValveType]; !ok {
		resp.Fail(c, http.StatusBadRequest, "阀门类型不合法")
		return
	}
	if req.FullTurns <= 0 {
		req.FullTurns = 36
	}
	if req.CurrentTurns < 0 || req.CurrentTurns > req.FullTurns {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("当前圈数须在 0 ~ %d 之间", req.FullTurns))
		return
	}
	td := strings.TrimSpace(req.TurnDir)
	if td == "" {
		td = "clockwise"
	}
	cond := strings.TrimSpace(req.WellCondition)
	if cond == "" {
		cond = "good"
	}
	if _, ok := t50SupEngWellCondName[cond]; !ok {
		resp.Fail(c, http.StatusBadRequest, "井室及阀体状态不合法")
		return
	}
	code := strings.TrimSpace(req.ValveCode)
	if code == "" {
		code = t50SupEngNextCode(fmt.Sprintf("V-DN%d", req.PipeDn))
	}
	openPct := t50SupEngRound(float64(req.CurrentTurns)*100.0/float64(req.FullTurns), 1)
	row := T50PipeValve{
		ValveCode:        code,
		PlantID:          req.PlantID,
		RoadSection:      strings.TrimSpace(req.RoadSection),
		ZoneCode:         strings.TrimSpace(req.ZoneCode),
		PipeDn:           req.PipeDn,
		ValveType:        req.ValveType,
		TurnDir:          td,
		FullTurns:        req.FullTurns,
		CurrentTurns:     req.CurrentTurns,
		OpenPct:          openPct,
		BuriedDepthM:     t50SupEngRound(req.BuriedDepthM, 2),
		WellCondition:    cond,
		LastExerciseDate: bizNow().Format("2006-01-02"),
		UpstreamNode:     strings.TrimSpace(req.UpstreamNode),
		DownstreamNode:   strings.TrimSpace(req.DownstreamNode),
		CriticalFlag:     req.CriticalFlag,
		Note:             strings.TrimSpace(req.Note),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "新建阀门档案失败（可能编码重复）")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{row.PlantID})
	t50SupEngFillValve(&row, pnames)
	resp.OK(c, row)
}

func (h *H) t50SupEngValveExercise(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var req struct {
		CurrentTurns  *int   `json:"currentTurns"`
		WellCondition string `json:"wellCondition"`
		ExerciseDate  string `json:"exerciseDate"`
		Note          string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "阀门保养参数解析失败")
		return
	}
	var row T50PipeValve
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该阀门档案")
		return
	}
	sc := mw.Get(c)
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站阀门")
		return
	}
	if req.CurrentTurns == nil {
		resp.Fail(c, http.StatusBadRequest, "阀门启闭保养必须记录实测圈数")
		return
	}
	turns := *req.CurrentTurns
	if turns < 0 || turns > row.FullTurns {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("实测圈数 %d 越界，须在 0 ~ %d（满开总圈数）之间", turns, row.FullTurns))
		return
	}
	cond := strings.TrimSpace(req.WellCondition)
	if cond == "" {
		cond = row.WellCondition
	}
	if _, ok := t50SupEngWellCondName[cond]; !ok {
		resp.Fail(c, http.StatusBadRequest, "井室及阀体状态不合法（good/silted/flooded/stuck）")
		return
	}
	exDate := bizNow().Format("2006-01-02")
	if _, norm, okDate := t50SupEngParseDate(req.ExerciseDate); okDate {
		exDate = norm
	}
	row.CurrentTurns = turns
	row.OpenPct = t50SupEngRound(float64(turns)*100.0/float64(row.FullTurns), 1)
	row.WellCondition = cond
	row.LastExerciseDate = exDate
	if strings.TrimSpace(req.Note) != "" {
		row.Note = strings.TrimSpace(req.Note)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新阀门保养记录失败")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{row.PlantID})
	t50SupEngFillValve(&row, pnames)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 模块四：爆管关阀影响推演仿真引擎

func (h *H) t50SupEngBurstSimList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t50SupEngScopePlantFilter(c, sc, h.DB.Model(&T50BurstSimulation{}))
	if !ok {
		return
	}
	if z := strings.TrimSpace(c.Query("zoneCode")); z != "" {
		q = q.Where("zone_code = ?", z)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("sim_code LIKE ? OR burst_location LIKE ? OR zone_code LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := t50SupEngPage(c)
	var rows []T50BurstSimulation
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows)

	pids := make([]uint, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.PlantID)
	}
	pnames := t50SupEngPlantMap(h.DB, pids)
	for i := range rows {
		t50SupEngFillSim(&rows[i], pnames)
	}
	resp.OK(c, resp.Page{List: rows, Total: total})
}

func (h *H) t50SupEngBurstSimDetail(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var sim T50BurstSimulation
	if err := h.DB.First(&sim, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该爆管仿真推演记录")
		return
	}
	sc := mw.Get(c)
	if !bizHasPlant(sc, sim.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权查看其他厂站爆管仿真数据")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{sim.PlantID})
	t50SupEngFillSim(&sim, pnames)
	var primary, stuck, expanded []t50SupEngValveRef
	var keyUsers []t50SupEngKeyUser
	_ = json.Unmarshal([]byte(sim.PrimaryValvesJson), &primary)
	_ = json.Unmarshal([]byte(sim.StuckValvesJson), &stuck)
	_ = json.Unmarshal([]byte(sim.ExpandedValvesJson), &expanded)
	_ = json.Unmarshal([]byte(sim.KeyUsersJson), &keyUsers)
	resp.OK(c, gin.H{
		"simulation":     sim,
		"primaryValves":  primary,
		"stuckValves":    stuck,
		"expandedValves": expanded,
		"keyUsers":       keyUsers,
	})
}

func (h *H) t50SupEngBurstSimRun(c *gin.Context) {
	sc := mw.Get(c)
	var req struct {
		PlantID         uint    `json:"plantId"`
		ZoneCode        string  `json:"zoneCode"`
		BurstLocation   string  `json:"burstLocation"`
		BurstPipeDn     int     `json:"burstPipeDn"`
		WorkPressureMpa float64 `json:"workPressureMpa"`
		BurstHours      float64 `json:"burstHours"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "爆管仿真参数解析失败")
		return
	}
	if !t50SupEngCheckPlant(c, sc, req.PlantID) {
		return
	}
	zone := strings.TrimSpace(req.ZoneCode)
	loc := strings.TrimSpace(req.BurstLocation)
	if zone == "" || loc == "" {
		resp.Fail(c, http.StatusBadRequest, "请选择压力分区并填写爆管路段位置")
		return
	}
	if req.BurstPipeDn < 100 || req.BurstPipeDn > 1200 {
		resp.Fail(c, http.StatusBadRequest, "爆管管径须在 DN100 ~ DN1200 之间")
		return
	}
	if req.WorkPressureMpa <= 0.05 || req.WorkPressureMpa > 1.2 {
		resp.Fail(c, http.StatusBadRequest, "管网工作压力须在 0.05 ~ 1.20 MPa 之间")
		return
	}
	if req.BurstHours <= 0 || req.BurstHours > 72 {
		resp.Fail(c, http.StatusBadRequest, "预计抢修历时须在 0.5 ~ 72 小时之间")
		return
	}

	// 真实查询同分区阀门库；优先选取同分区关键干管闸阀/蝶阀作为一次关阀组合
	var zoneValves []T50PipeValve
	h.DB.Where("zone_code = ? AND valve_type IN ?", zone, []string{"gate", "butterfly", "prv"}).
		Order("critical_flag DESC, pipe_dn DESC, id ASC").Find(&zoneValves)
	if len(zoneValves) == 0 {
		h.DB.Where("plant_id = ? AND valve_type IN ?", req.PlantID, []string{"gate", "butterfly", "prv"}).
			Order("critical_flag DESC, pipe_dn DESC, id ASC").Limit(4).Find(&zoneValves)
	}

	primaryLimit := 2
	if req.BurstPipeDn >= 500 && len(zoneValves) >= 4 {
		primaryLimit = 3
	}
	if primaryLimit > len(zoneValves) {
		primaryLimit = len(zoneValves)
	}
	primaryRefs := make([]t50SupEngValveRef, 0, primaryLimit)
	stuckRefs := make([]t50SupEngValveRef, 0)
	usedIDs := map[uint]bool{}
	for i := 0; i < primaryLimit; i++ {
		v := zoneValves[i]
		usedIDs[v.ID] = true
		if v.WellCondition == "stuck" {
			primaryRefs = append(primaryRefs, t50SupEngToValveRef(v, "stuck_failed"))
			stuckRefs = append(stuckRefs, t50SupEngToValveRef(v, "stuck_failed"))
		} else {
			primaryRefs = append(primaryRefs, t50SupEngToValveRef(v, "primary"))
		}
	}

	// 若一次关阀中任意阀门锈死卡涩，自动触发二次扩大关阀方案
	expandedRefs := make([]t50SupEngValveRef, 0)
	if len(stuckRefs) > 0 {
		for _, v := range zoneValves {
			if usedIDs[v.ID] || v.WellCondition == "stuck" {
				continue
			}
			expandedRefs = append(expandedRefs, t50SupEngToValveRef(v, "expanded_backup"))
			usedIDs[v.ID] = true
			if len(expandedRefs) >= len(stuckRefs)*2 {
				break
			}
		}
		// 同分区备选阀不足时，跨同厂站邻区搜索外围边界隔离阀
		if len(expandedRefs) < len(stuckRefs) {
			var neighborValves []T50PipeValve
			h.DB.Where("plant_id = ? AND well_condition <> ? AND valve_type IN ?", req.PlantID, "stuck", []string{"gate", "butterfly"}).
				Order("critical_flag DESC, pipe_dn DESC, id ASC").Limit(6).Find(&neighborValves)
			for _, nv := range neighborValves {
				if usedIDs[nv.ID] {
					continue
				}
				expandedRefs = append(expandedRefs, t50SupEngToValveRef(nv, "expanded_backup"))
				usedIDs[nv.ID] = true
				if len(expandedRefs) >= len(stuckRefs)+1 {
					break
				}
			}
		}
	}

	leakRate, totalLoss := t50SupEngOrificeLeak(req.BurstPipeDn, req.WorkPressureMpa, req.BurstHours)
	baseHouseholds := int(math.Round(float64(req.BurstPipeDn)*2.4 + req.WorkPressureMpa*650.0))
	if len(stuckRefs) > 0 {
		// 每个卡涩失效阀扩大约 65% 的关阀受影响面
		baseHouseholds = int(math.Round(float64(baseHouseholds) * (1.0 + 0.65*float64(len(stuckRefs)))))
	}
	tankers := t50SupEngCalcTankers(baseHouseholds, req.BurstHours)
	keyUsers := t50SupEngPickKeyUsers(zone, len(stuckRefs) > 0, req.BurstPipeDn)
	simCode := t50SupEngNextCode("SIM")
	notice := t50SupEngBuildNotice(simCode, zone, loc, req.BurstPipeDn, req.BurstHours, baseHouseholds, tankers, primaryRefs, stuckRefs, expandedRefs, keyUsers)

	pj, _ := json.Marshal(primaryRefs)
	sj, _ := json.Marshal(stuckRefs)
	ej, _ := json.Marshal(expandedRefs)
	kj, _ := json.Marshal(keyUsers)

	sim := T50BurstSimulation{
		SimCode:            simCode,
		PlantID:            req.PlantID,
		ZoneCode:           zone,
		BurstLocation:      loc,
		BurstPipeDn:        req.BurstPipeDn,
		WorkPressureMpa:    t50SupEngRound(req.WorkPressureMpa, 2),
		BurstHours:         t50SupEngRound(req.BurstHours, 1),
		EstLeakRateM3H:     leakRate,
		EstTotalLossM3:     totalLoss,
		PrimaryValvesJson:  string(pj),
		StuckValvesJson:    string(sj),
		ExpandedValvesJson: string(ej),
		AffectedHouseholds: baseHouseholds,
		KeyUsersJson:       string(kj),
		TankerCountNeeded:  tankers,
		NoticeText:         notice,
		FlushVerified:      false,
		Status:             "simulated",
		OperatorName:       t50SupEngActor(c),
	}
	if err := h.DB.Create(&sim).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存爆管仿真方案失败")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{sim.PlantID})
	t50SupEngFillSim(&sim, pnames)
	resp.OK(c, gin.H{
		"simulation":     sim,
		"primaryValves":  primaryRefs,
		"stuckValves":    stuckRefs,
		"expandedValves": expandedRefs,
		"keyUsers":       keyUsers,
	})
}

func (h *H) t50SupEngBurstSimDispatch(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var req struct {
		Assignee string `json:"assignee"`
	}
	_ = c.ShouldBindJSON(&req)
	sc := mw.Get(c)
	actor := t50SupEngActor(c)
	now := bizNow()

	var sim T50BurstSimulation
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.First(&sim, id).Error; e != nil {
			resp.Fail(c, http.StatusNotFound, "未找到该爆管仿真方案")
			return e
		}
		if !bizHasPlant(sc, sim.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权派发其他厂站抢修工单")
			return fmt.Errorf("forbidden")
		}
		if sim.Status != "simulated" {
			resp.Fail(c, http.StatusBadRequest, "仅[推演完成]方案可派发爆管抢修工单")
			return fmt.Errorf("status")
		}
		assignee := strings.TrimSpace(req.Assignee)
		if assignee == "" {
			assignee = "管网应急抢修一班"
		}
		var orgPath string
		var pl model.Plant
		if tx.First(&pl, sim.PlantID).Error == nil {
			var org model.Org
			if tx.First(&org, pl.OrgID).Error == nil {
				orgPath = org.Path
			}
		}
		due := now.Add(time.Duration(math.Ceil(sim.BurstHours)) * time.Hour)
		wo := model.WorkOrder{
			Code:     t50SupEngNextCode("WO"),
			PlantID:  sim.PlantID,
			OrgPath:  orgPath,
			Type:     "维修",
			Title:    fmt.Sprintf("【爆管抢修】%s DN%d 关阀隔离与抢修保供（%s）", sim.BurstLocation, sim.BurstPipeDn, sim.ZoneCode),
			Content:  sim.NoticeText,
			Priority: 1,
			Status:   "pending",
			Assignee: assignee,
			Creator:  actor,
			DueAt:    &due,
		}
		if e := tx.Create(&wo).Error; e != nil {
			resp.Fail(c, http.StatusInternalServerError, "创建联动抢修工单失败："+e.Error())
			return e
		}
		sim.WorkOrderID = wo.ID
		sim.WorkOrderCode = wo.Code
		sim.Status = "dispatched"
		sim.DispatchedAt = &now
		if e := tx.Save(&sim).Error; e != nil {
			resp.Fail(c, http.StatusInternalServerError, "回写抢修工单关联失败")
			return e
		}
		return nil
	})
	if err != nil {
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{sim.PlantID})
	t50SupEngFillSim(&sim, pnames)
	resp.OK(c, sim)
}

func (h *H) t50SupEngBurstSimRestore(c *gin.Context) {
	id, ok := t50SupEngID(c)
	if !ok {
		return
	}
	var req struct {
		FlushVerified bool `json:"flushVerified"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		resp.Fail(c, http.StatusBadRequest, "复水核验参数解析失败")
		return
	}
	var sim T50BurstSimulation
	if err := h.DB.First(&sim, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该爆管仿真处置单")
		return
	}
	sc := mw.Get(c)
	if !bizHasPlant(sc, sim.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作其他厂站复水闭环")
		return
	}
	if sim.Status != "dispatched" && sim.Status != "isolating" {
		resp.Fail(c, http.StatusBadRequest, "仅[已派单抢修/关阀隔离中]处置单可执行复水闭环")
		return
	}
	if !req.FlushVerified {
		resp.Fail(c, http.StatusBadRequest, "复水前必须完成管网排气冲洗且浊度余氯达标确认，严禁带气浑水复水")
		return
	}
	now := bizNow()
	sim.FlushVerified = true
	sim.Status = "restored"
	sim.RestoredAt = &now
	if err := h.DB.Save(&sim).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存复水闭环状态失败")
		return
	}
	pnames := t50SupEngPlantMap(h.DB, []uint{sim.PlantID})
	t50SupEngFillSim(&sim, pnames)
	resp.OK(c, sim)
}

// ---------------------------------------------------------------- 幂等丰满种子初始化（含严格空库守卫）

// PolishT50SupplyEngDemoData 幂等写入苏州水务供水报装、二供统管洗消、管网阀门与爆管仿真真实语境数据。
// 内置严格空库守卫：db 为 nil、无 plants 表或 plants 为空时直接 return nil，绝不 AutoMigrate 或写数。
func PolishT50SupplyEngDemoData(db *gorm.DB) error {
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
		&T50InstallProject{},
		&T50SecPumpHandover{},
		&T50SecCleanRecord{},
		&T50PipeValve{},
		&T50BurstSimulation{},
	); err != nil {
		return err
	}

	pAt := func(i int) model.Plant { return plants[i%len(plants)] }
	now := bizNow()
	dAgo := func(days int) string { return now.AddDate(0, 0, -days).Format("2006-01-02") }
	dAhead := func(days int) string { return now.AddDate(0, 0, days).Format("2006-01-02") }
	tAgo := func(hours int) *time.Time { t := now.Add(-time.Duration(hours) * time.Hour); return &t }

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 获得用水报装工程（10条，覆盖7态与3/5/10日三类）
		installSeeds := []T50InstallProject{
			{
				ProjCode: "BZ-202612-001", PlantID: pAt(0).ID, ApplicantOrg: "苏州姑苏云裳精密服饰有限公司",
				ProjectName: "平江新城小微工坊DN40免外线极速接水", ProjectType: "micro_3d", SlaWorkdays: 3, ElapsedDays: 1.5,
				SlaStatus: "on_time", DesignDn: 40, DailyDemandM3: 18.5, SurveyCoord: "干将东路K2+180 / X:31.3018 Y:120.6312",
				RedlineOutsideFee: 0, InsideBudgetWan: 1.2, PaidFlag: true, PressureTestMpa: 0.95, DisinfectClMgL: 24.5, DisinfectHours: 26,
				LinkedAccountNo: "CIS-3205-500101", LinkedMeterCode: "WM-DN40-0101", Stage: "connected",
				SurveyorName: "顾建华", ApproverName: "周志远", SurveyedAt: tAgo(68), QuotedAt: tAgo(56), StartedAt: tAgo(48), TestedAt: tAgo(28), ConnectedAt: tAgo(12),
				Note: "红线外零费用全免，1.5工作日完成装表通水",
			},
			{
				ProjCode: "BZ-202612-002", PlantID: pAt(0).ID, ApplicantOrg: "苏州吴门医药研发中心",
				ProjectName: "人民路研发实验楼DN100生产用水报装", ProjectType: "std_5d", SlaWorkdays: 5, ElapsedDays: 3.8,
				SlaStatus: "warn", DesignDn: 100, DailyDemandM3: 145.0, SurveyCoord: "人民路与竹辉路交叉口北45m K1+640",
				RedlineOutsideFee: 0, InsideBudgetWan: 12.6, PaidFlag: true, PressureTestMpa: 0.98, DisinfectClMgL: 25.0, DisinfectHours: 24.5,
				Stage: "tested", SurveyorName: "顾建华", ApproverName: "陈明磊", SurveyedAt: tAgo(84), QuotedAt: tAgo(72), StartedAt: tAgo(48), TestedAt: tAgo(8),
				Note: "水压试验0.98MPa保压30min无压降，待装远传水表通水",
			},
			{
				ProjCode: "BZ-202612-003", PlantID: pAt(1).ID, ApplicantOrg: "苏州相城高铁新城投资建设有限公司",
				ProjectName: "青龙港路人才公寓DN200生活加压接水", ProjectType: "major_10d", SlaWorkdays: 10, ElapsedDays: 7.2,
				SlaStatus: "on_time", DesignDn: 200, DailyDemandM3: 680.0, SurveyCoord: "相城大道K4+320 / 环网DN600预留T型支口",
				RedlineOutsideFee: 0, InsideBudgetWan: 48.5, PaidFlag: true, Stage: "constructing",
				SurveyorName: "陆建平", ApproverName: "韩静怡", SurveyedAt: tAgo(160), QuotedAt: tAgo(130), StartedAt: tAgo(72),
				Note: "球墨铸铁管顶管施工已完成80%，计划明日打压消毒",
			},
			{
				ProjCode: "BZ-202612-004", PlantID: pAt(1).ID, ApplicantOrg: "苏州阳澄生态文旅发展有限公司",
				ProjectName: "美人腿游客服务中心DN80报装接水", ProjectType: "std_5d", SlaWorkdays: 5, ElapsedDays: 2.5,
				SlaStatus: "on_time", DesignDn: 80, DailyDemandM3: 62.0, SurveyCoord: "澄中路K0+910 / DN300主干西侧",
				RedlineOutsideFee: 0, InsideBudgetWan: 6.4, PaidFlag: false, Stage: "quoted",
				SurveyorName: "陆建平", ApproverName: "沈家诚", SurveyedAt: tAgo(48), QuotedAt: tAgo(24),
				Note: "红线内方案预算已批复，待用户确认开工交底",
			},
			{
				ProjCode: "BZ-202612-005", PlantID: pAt(0).ID, ApplicantOrg: "苏州苏绣非遗文创产业园",
				ProjectName: "镇湖绣品街文创工作室DN32接水", ProjectType: "micro_3d", SlaWorkdays: 3, ElapsedDays: 1.2,
				SlaStatus: "on_time", DesignDn: 32, DailyDemandM3: 11.0, SurveyCoord: "绣品街88号前门井室",
				RedlineOutsideFee: 0, InsideBudgetWan: 0.8, PaidFlag: false, Stage: "surveyed",
				SurveyorName: "王海涛", SurveyedAt: tAgo(16),
				Note: "已完成联合踏勘，接驳距离6.5m满足免外线直通",
			},
			{
				ProjCode: "BZ-202612-006", PlantID: pAt(1).ID, ApplicantOrg: "苏州金鸡湖微纳智造有限公司",
				ProjectName: "星湖街封装测试二期DN150工业接水", ProjectType: "std_5d", SlaWorkdays: 5, ElapsedDays: 5.4,
				SlaStatus: "overdue", DesignDn: 150, DailyDemandM3: 420.0, SurveyCoord: "星湖街与现代大道交叉口东南侧",
				RedlineOutsideFee: 0, InsideBudgetWan: 29.8, PaidFlag: false, Stage: "accepted",
				Note: "涉及夜间占道涉路协调，已启动营商环境超期督办",
			},
			{
				ProjCode: "BZ-202612-007", PlantID: pAt(0).ID, ApplicantOrg: "苏州吴中越溪康养医院",
				ProjectName: "越溪医养中心DN250双回路安全供水", ProjectType: "major_10d", SlaWorkdays: 10, ElapsedDays: 8.6,
				SlaStatus: "warn", DesignDn: 250, DailyDemandM3: 920.0, SurveyCoord: "吴中大道K6+120 / 南北双干管互备",
				RedlineOutsideFee: 0, InsideBudgetWan: 66.0, PaidFlag: true, PressureTestMpa: 1.05, DisinfectClMgL: 28.0, DisinfectHours: 28,
				LinkedAccountNo: "CIS-3205-500107", LinkedMeterCode: "WM-DN250-0107", Stage: "connected",
				SurveyorName: "陈明磊", ApproverName: "顾建华", SurveyedAt: tAgo(210), QuotedAt: tAgo(180), StartedAt: tAgo(140), TestedAt: tAgo(60), ConnectedAt: tAgo(20),
				Note: "重点医疗机构双回路通水成功，已同步建档CIS",
			},
			{
				ProjCode: "BZ-202612-008", PlantID: pAt(1).ID, ApplicantOrg: "苏州高新氢能装备产业园",
				ProjectName: "太湖科学城氢能基地DN300生产接水", ProjectType: "major_10d", SlaWorkdays: 10, ElapsedDays: 6.0,
				SlaStatus: "on_time", DesignDn: 300, DailyDemandM3: 1580.0, SurveyCoord: "科技城太湖大道K9+450",
				RedlineOutsideFee: 0, InsideBudgetWan: 84.5, PaidFlag: true, Stage: "constructing",
				SurveyorName: "徐建新", ApproverName: "林晓峰", SurveyedAt: tAgo(120), QuotedAt: tAgo(96), StartedAt: tAgo(54),
				Note: "正在安装DN300电磁水表井与倒流防止器",
			},
			{
				ProjCode: "BZ-202612-009", PlantID: pAt(0).ID, ApplicantOrg: "苏州平江老字号茶坊",
				ProjectName: "山塘街沿街商铺DN25扩容接水", ProjectType: "micro_3d", SlaWorkdays: 3, ElapsedDays: 2.0,
				SlaStatus: "on_time", DesignDn: 25, DailyDemandM3: 6.8, SurveyCoord: "山塘街112号古建风貌保护区",
				RedlineOutsideFee: 0, InsideBudgetWan: 0.5, PaidFlag: true, PressureTestMpa: 0.92, DisinfectClMgL: 22.0, DisinfectHours: 24,
				LinkedAccountNo: "CIS-3205-500109", LinkedMeterCode: "WM-DN25-0109", Stage: "connected",
				SurveyorName: "王海涛", ApproverName: "周志远", SurveyedAt: tAgo(90), QuotedAt: tAgo(72), StartedAt: tAgo(60), TestedAt: tAgo(40), ConnectedAt: tAgo(24),
				Note: "采用非开挖短管内衬施工，保护历史街区路面",
			},
			{
				ProjCode: "BZ-202612-010", PlantID: pAt(1).ID, ApplicantOrg: "苏州临湖物流仓储中心",
				ProjectName: "东山大道临时施工DN50接水申请", ProjectType: "std_5d", SlaWorkdays: 5, ElapsedDays: 1.5,
				SlaStatus: "on_time", DesignDn: 50, DailyDemandM3: 35.0, SurveyCoord: "东山大道南侧临时红线",
				RedlineOutsideFee: 0, InsideBudgetWan: 0, Stage: "rejected",
				RejectReason: "申报地块暂未取得建设工程规划许可证，待补齐证件后重新受理",
				Note: "已一次性告知补正清单",
			},
		}
		for _, it := range installSeeds {
			if err := tx.Where("proj_code = ?", it.ProjCode).FirstOrCreate(&it).Error; err != nil {
				return err
			}
		}

		// 2. 二次供水泵房产权统管移交（10座，含超期/临期/正常清洗倒计时）
		secOK := `{"access":"normal","video":"normal","flood":"normal","smoke":"normal","chlorine":"normal","turbidity":"normal","clVal":"0.46 mg/L","turbVal":"0.16 NTU"}`
		secWarn := `{"access":"normal","video":"normal","flood":"warn","smoke":"normal","chlorine":"normal","turbidity":"normal","clVal":"0.38 mg/L","turbVal":"0.24 NTU"}`
		secClWarn := `{"access":"normal","video":"warn","flood":"normal","smoke":"normal","chlorine":"warn","turbidity":"normal","clVal":"0.22 mg/L","turbVal":"0.31 NTU"}`

		roomSeeds := []T50SecPumpHandover{
			{
				RoomCode: "EG-GS-001", PlantID: pAt(0).ID, CommunityName: "姑苏雅苑", DistrictName: "姑苏区",
				DeveloperOrHoa: "姑苏雅苑业主委员会", HandoverType: "old_retrofit", DesignHouseholds: 1480,
				SupplyZones: "低区1-6F直供 / 中区7-18F / 高区19-32F", PumpUnitSpec: "3用1备 不锈钢立式多级泵+箱式叠压",
				TankCount: 2, TankVolM3: 180, HandoverFundWan: 265.0, TargetPressureMpa: 0.56, NightPressureMpa: 0.48,
				EnergySavePct: t50SupEngCalcEnergySave(0.56, 0.48), SecurityJson: secOK,
				LastCleanDate: dAgo(195), NextCleanDueDate: dAgo(15), HandoverStage: "operating", MaintLeader: "李建强",
				Note: "已超180天强制洗消周期15天，需优先派队清洗",
			},
			{
				RoomCode: "EG-GS-002", PlantID: pAt(0).ID, CommunityName: "平江观澜府", DistrictName: "姑苏区",
				DeveloperOrHoa: "苏州润筑置业有限公司", HandoverType: "new_build", DesignHouseholds: 1120,
				SupplyZones: "低区1-5F / 中区6-16F / 高区17-28F", PumpUnitSpec: "3用1备 静音永磁变频箱式无负压",
				TankCount: 2, TankVolM3: 140, HandoverFundWan: 198.0, TargetPressureMpa: 0.54, NightPressureMpa: 0.46,
				EnergySavePct: t50SupEngCalcEnergySave(0.54, 0.46), SecurityJson: secOK,
				LastCleanDate: dAgo(35), NextCleanDueDate: dAhead(145), HandoverStage: "operating", MaintLeader: "李建强",
				Note: "六维安防与在线余氯浊度全部正常",
			},
			{
				RoomCode: "EG-XC-003", PlantID: pAt(1).ID, CommunityName: "阳澄茗居", DistrictName: "相城区",
				DeveloperOrHoa: "相城城投置业有限公司", HandoverType: "new_build", DesignHouseholds: 1860,
				SupplyZones: "低区1-6F / 中区7-19F / 高区20-34F", PumpUnitSpec: "4用1备 箱式叠压恒压变频机组",
				TankCount: 3, TankVolM3: 240, HandoverFundWan: 342.0, TargetPressureMpa: 0.58, NightPressureMpa: 0.49,
				EnergySavePct: t50SupEngCalcEnergySave(0.58, 0.49), SecurityJson: secWarn,
				LastCleanDate: dAgo(162), NextCleanDueDate: dAhead(18), HandoverStage: "operating", MaintLeader: "张明辉",
				Note: "集水井水浸传感器轻度湿度预警，临近180天洗消期限",
			},
			{
				RoomCode: "EG-XC-004", PlantID: pAt(1).ID, CommunityName: "元和翡翠园", DistrictName: "相城区",
				DeveloperOrHoa: "元和翡翠园小区业委会", HandoverType: "old_retrofit", DesignHouseholds: 960,
				SupplyZones: "低区1-5F / 中区6-17F", PumpUnitSpec: "2用1备 变频恒压供水机组",
				TankCount: 2, TankVolM3: 110, HandoverFundWan: 174.5, TargetPressureMpa: 0.50, NightPressureMpa: 0.43,
				EnergySavePct: t50SupEngCalcEnergySave(0.50, 0.43), SecurityJson: secClWarn,
				LastCleanDate: dAgo(188), NextCleanDueDate: dAgo(8), HandoverStage: "operating", MaintLeader: "张明辉",
				Note: "末梢游离氯偏低且已超期8天，立即安排刷洗浸泡消毒",
			},
			{
				RoomCode: "EG-WZ-005", PlantID: pAt(0).ID, CommunityName: "太湖香格里拉湾", DistrictName: "吴中区",
				DeveloperOrHoa: "太湖湾物业管理委员会", HandoverType: "entrusted", DesignHouseholds: 1320,
				SupplyZones: "低区1-6F / 中区7-18F / 高区19-30F", PumpUnitSpec: "3用1备 全自动无负压机组",
				TankCount: 2, TankVolM3: 165, HandoverFundWan: 145.0, TargetPressureMpa: 0.55, NightPressureMpa: 0.47,
				EnergySavePct: t50SupEngCalcEnergySave(0.55, 0.47), SecurityJson: secOK,
				LastCleanDate: dAgo(74), NextCleanDueDate: dAhead(106), HandoverStage: "operating", MaintLeader: "吴志勇",
				Note: "夜间降压控漏成效显著",
			},
			{
				RoomCode: "EG-WZ-006", PlantID: pAt(0).ID, CommunityName: "越溪云栖里", DistrictName: "吴中区",
				DeveloperOrHoa: "苏州越溪建设开发有限公司", HandoverType: "new_build", DesignHouseholds: 780,
				SupplyZones: "低区1-4F / 高区5-18F", PumpUnitSpec: "2用1备 静音厢式泵组",
				TankCount: 2, TankVolM3: 95, HandoverFundWan: 138.0, TargetPressureMpa: 0.48, NightPressureMpa: 0.41,
				EnergySavePct: t50SupEngCalcEnergySave(0.48, 0.41), SecurityJson: secOK,
				LastCleanDate: dAgo(20), NextCleanDueDate: dAhead(160), HandoverStage: "accepted", MaintLeader: "吴志勇",
				Note: "完成竣工验收移交，准备接入集团统一集控",
			},
			{
				RoomCode: "EG-GX-007", PlantID: pAt(1).ID, CommunityName: "狮山天誉华庭", DistrictName: "高新区",
				DeveloperOrHoa: "苏州高新地产集团有限公司", HandoverType: "new_build", DesignHouseholds: 2150,
				SupplyZones: "低区1-6F / 中区7-20F / 高区21-38F", PumpUnitSpec: "4用1备 超高层分区叠压泵组",
				TankCount: 3, TankVolM3: 280, HandoverFundWan: 410.0, TargetPressureMpa: 0.62, NightPressureMpa: 0.52,
				EnergySavePct: t50SupEngCalcEnergySave(0.62, 0.52), SecurityJson: secOK,
				LastCleanDate: dAgo(95), NextCleanDueDate: dAhead(85), HandoverStage: "operating", MaintLeader: "孙伟东",
				Note: "超高层3区联动变频运行平稳",
			},
			{
				RoomCode: "EG-GX-008", PlantID: pAt(1).ID, CommunityName: "枫桥翠庭老小区", DistrictName: "高新区",
				DeveloperOrHoa: "枫桥街道社区业委会", HandoverType: "old_retrofit", DesignHouseholds: 640,
				SupplyZones: "低区1-3F / 加压4-11F", PumpUnitSpec: "2用1备 改造不锈钢水箱+变频泵",
				TankCount: 1, TankVolM3: 60, HandoverFundWan: 112.0, TargetPressureMpa: 0.46, NightPressureMpa: 0.40,
				EnergySavePct: t50SupEngCalcEnergySave(0.46, 0.40), SecurityJson: secOK,
				LastCleanDate: dAgo(155), NextCleanDueDate: dAhead(25), HandoverStage: "rectifying", MaintLeader: "孙伟东",
				Note: "整改泵房防潮通风与门禁人脸识别终端",
			},
			{
				RoomCode: "EG-GY-009", PlantID: pAt(1).ID, CommunityName: "湖西星辰大厦", DistrictName: "工业园区",
				DeveloperOrHoa: "园区恒业物管有限公司", HandoverType: "entrusted", DesignHouseholds: 1620,
				SupplyZones: "低区1-7F / 中区8-22F / 高区23-36F", PumpUnitSpec: "3用1备 智能低噪变频机组",
				TankCount: 2, TankVolM3: 210, HandoverFundWan: 228.0, TargetPressureMpa: 0.59, NightPressureMpa: 0.50,
				EnergySavePct: t50SupEngCalcEnergySave(0.59, 0.50), SecurityJson: secOK,
				LastCleanDate: dAgo(48), NextCleanDueDate: dAhead(132), HandoverStage: "operating", MaintLeader: "赵鹏程",
				Note: "金鸡湖片区示范智慧标准泵房",
			},
			{
				RoomCode: "EG-GY-010", PlantID: pAt(0).ID, CommunityName: "独墅湖畔学府苑", DistrictName: "工业园区",
				DeveloperOrHoa: "独墅湖科教置业有限公司", HandoverType: "new_build", DesignHouseholds: 890,
				SupplyZones: "低区1-5F / 中区6-16F / 高区17-24F", PumpUnitSpec: "2用1备 箱式无负压机组",
				TankCount: 2, TankVolM3: 120, HandoverFundWan: 156.0, TargetPressureMpa: 0.52, NightPressureMpa: 0.45,
				EnergySavePct: t50SupEngCalcEnergySave(0.52, 0.45), SecurityJson: secOK,
				LastCleanDate: dAgo(12), NextCleanDueDate: dAhead(168), HandoverStage: "applying", MaintLeader: "赵鹏程",
				Note: "已提交统管移交申请资料，待现场联合查验",
			},
		}
		roomByCode := map[string]T50SecPumpHandover{}
		for _, rm := range roomSeeds {
			if err := tx.Where("room_code = ?", rm.RoomCode).FirstOrCreate(&rm).Error; err != nil {
				return err
			}
			roomByCode[rm.RoomCode] = rm
		}

		// 3. 二供水箱五步洗消与 CMA 复检记录（14条）
		cleanSeeds := []struct {
			Code      string
			RoomCode  string
			DaysAgo   int
			SoakCl    float64
			SoakMin   int
			Turb      float64
			RinseCl   float64
			ColiPass  bool
			Status    string
			LabNo     string
			Exec      string
			Verif     string
			Note      string
		}{
			{"QX-2026-001", "EG-GS-001", 195, 58.0, 35, 0.22, 0.55, true, "qualified", "CMA-3205-260101", "李建强", "陈明磊", "上次半年周期洗消合格"},
			{"QX-2026-002", "EG-GS-002", 35, 62.0, 40, 0.16, 0.48, true, "qualified", "CMA-3205-260205", "李建强", "顾建华", "新建交付前全项消毒复检合格"},
			{"QX-2026-003", "EG-GS-002", 215, 55.0, 35, 0.20, 0.52, true, "qualified", "CMA-3205-250812", "王海涛", "顾建华", "历史周期归档"},
			{"QX-2026-004", "EG-XC-003", 162, 56.5, 35, 0.25, 0.46, true, "qualified", "CMA-3205-260309", "张明辉", "陆建平", "即将到期，排入下周洗消计划"},
			{"QX-2026-005", "EG-XC-004", 188, 42.0, 20, 1.25, 0.24, false, "failed", "CMA-3205-260318", "张明辉", "陆建平", "浸泡浓度与时间不足，浊度超标，严禁恢复供水"},
			{"QX-2026-006", "EG-XC-004", 368, 57.0, 35, 0.21, 0.50, true, "qualified", "CMA-3205-250411", "张明辉", "沈家诚", "去年同期合格记录"},
			{"QX-2026-007", "EG-WZ-005", 74, 60.0, 40, 0.18, 0.54, true, "qualified", "CMA-3205-260402", "吴志勇", "周志远", "五步留痕照片齐全"},
			{"QX-2026-008", "EG-WZ-005", 254, 54.0, 32, 0.24, 0.49, true, "qualified", "CMA-3205-250720", "吴志勇", "周志远", "历史半年周期记录"},
			{"QX-2026-009", "EG-WZ-006", 20, 64.0, 45, 0.14, 0.51, true, "qualified", "CMA-3205-260501", "吴志勇", "陈明磊", "竣工验收洗消一次通过"},
			{"QX-2026-010", "EG-GX-007", 95, 59.0, 38, 0.19, 0.47, true, "qualified", "CMA-3205-260415", "孙伟东", "林晓峰", "三座水箱同步清洗消毒"},
			{"QX-2026-011", "EG-GX-008", 155, 53.0, 32, 0.28, 0.45, true, "qualified", "CMA-3205-260327", "孙伟东", "林晓峰", "整改期间加强余氯监测"},
			{"QX-2026-012", "EG-GY-009", 48, 65.0, 42, 0.12, 0.56, true, "qualified", "CMA-3205-260488", "赵鹏程", "韩静怡", "示范泵房优异指标"},
			{"QX-2026-013", "EG-GY-009", 228, 60.0, 38, 0.17, 0.50, true, "qualified", "CMA-3205-250902", "赵鹏程", "韩静怡", "历史周期合格"},
			{"QX-2026-014", "EG-GY-010", 12, 61.0, 36, 0.15, 0.49, true, "qualified", "CMA-3205-260516", "赵鹏程", "沈家诚", "移交前第三方 CMA 检测合格"},
		}
		for _, cs := range cleanSeeds {
			rm, ok := roomByCode[cs.RoomCode]
			if !ok {
				continue
			}
			rec := T50SecCleanRecord{
				CleanCode: cs.Code, PlantID: rm.PlantID, RoomID: rm.ID, RoomCode: rm.RoomCode,
				CleanDate: dAgo(cs.DaysAgo), DrainConfirmed: true, ScrubConfirmed: true,
				SoakClMgL: cs.SoakCl, SoakMinutes: cs.SoakMin, RinseTurbidityNtu: cs.Turb, RinseClMgL: cs.RinseCl,
				ColiformPass: cs.ColiPass, LabReportNo: cs.LabNo, CleanStatus: cs.Status,
				ExecutorName: cs.Exec, VerifierName: cs.Verif, Note: cs.Note,
			}
			if err := tx.Where("clean_code = ?", rec.CleanCode).FirstOrCreate(&rec).Error; err != nil {
				return err
			}
		}

		// 4. 供水管网关键阀门台账（16只，包含关键锈死卡涩阀用于仿真扩大关阀）
		valveSeeds := []T50PipeValve{
			{ValveCode: "V-DN600-001", PlantID: pAt(0).ID, RoadSection: "干将东路与临顿路交叉口", ZoneCode: "DMA-GS-01", PipeDn: 600, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 64, CurrentTurns: 64, OpenPct: 100, BuriedDepthM: 2.15, WellCondition: "good", LastExerciseDate: dAgo(40), UpstreamNode: "N-GS-101", DownstreamNode: "N-GS-102", CriticalFlag: true, Note: "姑苏东线主干蝶阀"},
			{ValveCode: "V-DN600-002", PlantID: pAt(0).ID, RoadSection: "干将东路与相门桥东", ZoneCode: "DMA-GS-01", PipeDn: 600, ValveType: "gate", TurnDir: "clockwise", FullTurns: 58, CurrentTurns: 58, OpenPct: 100, BuriedDepthM: 2.30, WellCondition: "stuck", LastExerciseDate: dAgo(410), UpstreamNode: "N-GS-102", DownstreamNode: "N-GS-103", CriticalFlag: true, Note: "丝杆锈死卡涩，已列为年度紧急换阀清单"},
			{ValveCode: "V-DN400-003", PlantID: pAt(0).ID, RoadSection: "平江路南口总闸", ZoneCode: "DMA-GS-01", PipeDn: 400, ValveType: "gate", TurnDir: "clockwise", FullTurns: 42, CurrentTurns: 42, OpenPct: 100, BuriedDepthM: 1.85, WellCondition: "good", LastExerciseDate: dAgo(65), UpstreamNode: "N-GS-103", DownstreamNode: "N-GS-104", CriticalFlag: true, Note: "扩大隔离外围备选阀"},
			{ValveCode: "V-DN500-004", PlantID: pAt(0).ID, RoadSection: "十全街凤凰街口", ZoneCode: "DMA-GS-01", PipeDn: 500, ValveType: "gate", TurnDir: "clockwise", FullTurns: 48, CurrentTurns: 48, OpenPct: 100, BuriedDepthM: 1.95, WellCondition: "silted", LastExerciseDate: dAgo(125), UpstreamNode: "N-GS-104", DownstreamNode: "N-GS-105", CriticalFlag: false, Note: "井底淤积约15cm待清掏"},
			{ValveCode: "V-DN800-005", PlantID: pAt(0).ID, RoadSection: "人民路观前街南口", ZoneCode: "DMA-GS-02", PipeDn: 800, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 76, CurrentTurns: 76, OpenPct: 100, BuriedDepthM: 2.60, WellCondition: "good", LastExerciseDate: dAgo(28), UpstreamNode: "N-GS-201", DownstreamNode: "N-GS-202", CriticalFlag: true, Note: "老城区南北动脉控制阀"},
			{ValveCode: "V-DN500-006", PlantID: pAt(0).ID, RoadSection: "竹辉路南园路交叉口", ZoneCode: "DMA-GS-02", PipeDn: 500, ValveType: "prv", TurnDir: "clockwise", FullTurns: 44, CurrentTurns: 36, OpenPct: 81.8, BuriedDepthM: 2.05, WellCondition: "good", LastExerciseDate: dAgo(18), UpstreamNode: "N-GS-202", DownstreamNode: "N-GS-203", CriticalFlag: true, Note: "夜间恒压减压控制阀"},
			{ValveCode: "V-DN300-007", PlantID: pAt(0).ID, RoadSection: "养育巷景德路口", ZoneCode: "DMA-GS-02", PipeDn: 300, ValveType: "gate", TurnDir: "ccw", FullTurns: 32, CurrentTurns: 32, OpenPct: 100, BuriedDepthM: 1.65, WellCondition: "flooded", LastExerciseDate: dAgo(92), UpstreamNode: "N-GS-203", DownstreamNode: "N-GS-204", CriticalFlag: false, Note: "雨后井室积水，需抽排"},
			{ValveCode: "V-DN800-008", PlantID: pAt(1).ID, RoadSection: "相城大道阳澄湖中路", ZoneCode: "DMA-XC-01", PipeDn: 800, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 80, CurrentTurns: 80, OpenPct: 100, BuriedDepthM: 2.55, WellCondition: "good", LastExerciseDate: dAgo(33), UpstreamNode: "N-XC-101", DownstreamNode: "N-XC-102", CriticalFlag: true, Note: "相城主干跨河控制阀"},
			{ValveCode: "V-DN600-009", PlantID: pAt(1).ID, RoadSection: "齐门北大街春申湖路", ZoneCode: "DMA-XC-01", PipeDn: 600, ValveType: "gate", TurnDir: "clockwise", FullTurns: 60, CurrentTurns: 60, OpenPct: 100, BuriedDepthM: 2.20, WellCondition: "stuck", LastExerciseDate: dAgo(380), UpstreamNode: "N-XC-102", DownstreamNode: "N-XC-103", CriticalFlag: true, Note: "闸板锈蚀卡死，需触发扩大关阀"},
			{ValveCode: "V-DN500-010", PlantID: pAt(1).ID, RoadSection: "华元路织锦路口", ZoneCode: "DMA-XC-01", PipeDn: 500, ValveType: "gate", TurnDir: "clockwise", FullTurns: 50, CurrentTurns: 50, OpenPct: 100, BuriedDepthM: 1.90, WellCondition: "good", LastExerciseDate: dAgo(51), UpstreamNode: "N-XC-103", DownstreamNode: "N-XC-104", CriticalFlag: true, Note: "外围联络备份阀"},
			{ValveCode: "V-DN400-011", PlantID: pAt(0).ID, RoadSection: "吴中大道东吴南路", ZoneCode: "DMA-WZ-01", PipeDn: 400, ValveType: "gate", TurnDir: "clockwise", FullTurns: 40, CurrentTurns: 40, OpenPct: 100, BuriedDepthM: 1.80, WellCondition: "good", LastExerciseDate: dAgo(45), UpstreamNode: "N-WZ-101", DownstreamNode: "N-WZ-102", CriticalFlag: true, Note: "吴中东线主力闸阀"},
			{ValveCode: "V-DN300-012", PlantID: pAt(0).ID, RoadSection: "越溪塔韵路南", ZoneCode: "DMA-WZ-01", PipeDn: 300, ValveType: "air", TurnDir: "clockwise", FullTurns: 12, CurrentTurns: 12, OpenPct: 100, BuriedDepthM: 1.40, WellCondition: "good", LastExerciseDate: dAgo(22), UpstreamNode: "N-WZ-102", DownstreamNode: "N-WZ-103", CriticalFlag: false, Note: "高点自动复合排气阀"},
			{ValveCode: "V-DN1000-013", PlantID: pAt(1).ID, RoadSection: "太湖大道科普路口", ZoneCode: "DMA-GX-01", PipeDn: 1000, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 96, CurrentTurns: 96, OpenPct: 100, BuriedDepthM: 2.85, WellCondition: "good", LastExerciseDate: dAgo(19), UpstreamNode: "N-GX-101", DownstreamNode: "N-GX-102", CriticalFlag: true, Note: "科技城DN1000原配输水主管阀"},
			{ValveCode: "V-DN600-014", PlantID: pAt(1).ID, RoadSection: "长江路狮山路口", ZoneCode: "DMA-GX-01", PipeDn: 600, ValveType: "check", TurnDir: "clockwise", FullTurns: 16, CurrentTurns: 16, OpenPct: 100, BuriedDepthM: 2.10, WellCondition: "good", LastExerciseDate: dAgo(60), UpstreamNode: "N-GX-102", DownstreamNode: "N-GX-103", CriticalFlag: false, Note: "分区防倒流止回阀"},
			{ValveCode: "V-DN1200-015", PlantID: pAt(1).ID, RoadSection: "现代大道星湖街西", ZoneCode: "DMA-GY-01", PipeDn: 1200, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 112, CurrentTurns: 112, OpenPct: 100, BuriedDepthM: 3.10, WellCondition: "good", LastExerciseDate: dAgo(14), UpstreamNode: "N-GY-101", DownstreamNode: "N-GY-102", CriticalFlag: true, Note: "工业园区主输水环管电动蝶阀"},
			{ValveCode: "V-DN600-016", PlantID: pAt(1).ID, RoadSection: "金鸡湖大道星港街", ZoneCode: "DMA-GY-01", PipeDn: 600, ValveType: "gate", TurnDir: "clockwise", FullTurns: 60, CurrentTurns: 60, OpenPct: 100, BuriedDepthM: 2.25, WellCondition: "stuck", LastExerciseDate: dAgo(430), UpstreamNode: "N-GY-102", DownstreamNode: "N-GY-103", CriticalFlag: true, Note: "长期未活动锈死，待安排不停水抢修更换"},
		}
		valveByCode := map[string]T50PipeValve{}
		for _, vs := range valveSeeds {
			if err := tx.Where("valve_code = ?", vs.ValveCode).FirstOrCreate(&vs).Error; err != nil {
				return err
			}
			valveByCode[vs.ValveCode] = vs
		}

		// 5. 管网爆管关阀影响推演仿真单（8场，涵盖正常关阀与卡涩阀自动扩大关阀场景）
		simSpecs := []struct {
			Code     string
			PlantIdx int
			Zone     string
			Loc      string
			Dn       int
			Press    float64
			Hours    float64
			Primary  []string
			Expanded []string
			Status   string
			Flush    bool
			Op       string
		}{
			{"SIM-202612-001", 0, "DMA-GS-01", "干将东路与相门桥交界处", 600, 0.34, 6.0, []string{"V-DN600-001", "V-DN600-002"}, []string{"V-DN400-003", "V-DN500-004"}, "simulated", false, "顾建华"},
			{"SIM-202612-002", 0, "DMA-GS-02", "人民路饮马桥北侧", 800, 0.36, 5.5, []string{"V-DN800-005", "V-DN500-006"}, nil, "dispatched", false, "周志远"},
			{"SIM-202612-003", 1, "DMA-XC-01", "相城大道与春申湖路东", 800, 0.38, 7.0, []string{"V-DN800-008", "V-DN600-009"}, []string{"V-DN500-010"}, "isolating", false, "陆建平"},
			{"SIM-202612-004", 0, "DMA-WZ-01", "吴中大道友新路高架东", 400, 0.32, 4.0, []string{"V-DN400-011"}, nil, "restored", true, "陈明磊"},
			{"SIM-202612-005", 1, "DMA-GX-01", "太湖大道龙山路口", 1000, 0.40, 8.0, []string{"V-DN1000-013"}, nil, "simulated", false, "林晓峰"},
			{"SIM-202612-006", 1, "DMA-GY-01", "金鸡湖大道星湖街交叉口", 1200, 0.42, 6.5, []string{"V-DN1200-015", "V-DN600-016"}, []string{"V-DN800-008", "V-DN500-010"}, "simulated", false, "韩静怡"},
			{"SIM-202612-007", 0, "DMA-GS-02", "竹辉路桂花公园南门", 300, 0.28, 3.5, []string{"V-DN300-007"}, nil, "restored", true, "王海涛"},
			{"SIM-202612-008", 1, "DMA-XC-01", "齐门北大街苏州北站南", 600, 0.35, 5.0, []string{"V-DN600-009", "V-DN500-010"}, []string{"V-DN800-008"}, "dispatched", false, "沈家诚"},
		}
		for _, ss := range simSpecs {
			var pRefs, sRefs, eRefs []t50SupEngValveRef
			for _, c := range ss.Primary {
				if v, ok := valveByCode[c]; ok {
					role := "primary"
					if v.WellCondition == "stuck" {
						role = "stuck_failed"
						sRefs = append(sRefs, t50SupEngToValveRef(v, role))
					}
					pRefs = append(pRefs, t50SupEngToValveRef(v, role))
				}
			}
			for _, c := range ss.Expanded {
				if v, ok := valveByCode[c]; ok {
					eRefs = append(eRefs, t50SupEngToValveRef(v, "expanded_backup"))
				}
			}
			qRate, qTotal := t50SupEngOrificeLeak(ss.Dn, ss.Press, ss.Hours)
			hh := int(math.Round(float64(ss.Dn)*2.4 + ss.Press*650.0))
			if len(sRefs) > 0 {
				hh = int(math.Round(float64(hh) * (1.0 + 0.65*float64(len(sRefs)))))
			}
			tankers := t50SupEngCalcTankers(hh, ss.Hours)
			keyUsers := t50SupEngPickKeyUsers(ss.Zone, len(sRefs) > 0, ss.Dn)
			notice := t50SupEngBuildNotice(ss.Code, ss.Zone, ss.Loc, ss.Dn, ss.Hours, hh, tankers, pRefs, sRefs, eRefs, keyUsers)
			pj, _ := json.Marshal(pRefs)
			sj, _ := json.Marshal(sRefs)
			ej, _ := json.Marshal(eRefs)
			kj, _ := json.Marshal(keyUsers)

			sim := T50BurstSimulation{
				SimCode: ss.Code, PlantID: pAt(ss.PlantIdx).ID, ZoneCode: ss.Zone,
				BurstLocation: ss.Loc, BurstPipeDn: ss.Dn, WorkPressureMpa: ss.Press, BurstHours: ss.Hours,
				EstLeakRateM3H: qRate, EstTotalLossM3: qTotal,
				PrimaryValvesJson: string(pj), StuckValvesJson: string(sj), ExpandedValvesJson: string(ej),
				AffectedHouseholds: hh, KeyUsersJson: string(kj), TankerCountNeeded: tankers,
				NoticeText: notice, FlushVerified: ss.Flush, Status: ss.Status, OperatorName: ss.Op,
			}
			if ss.Status == "dispatched" || ss.Status == "isolating" || ss.Status == "restored" {
				sim.DispatchedAt = tAgo(10)
				sim.WorkOrderCode = "WO-T50-" + strings.TrimPrefix(ss.Code, "SIM-202612-")
			}
			if ss.Status == "restored" {
				sim.RestoredAt = tAgo(2)
			}
			if err := tx.Where("sim_code = ?", sim.SimCode).FirstOrCreate(&sim).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
