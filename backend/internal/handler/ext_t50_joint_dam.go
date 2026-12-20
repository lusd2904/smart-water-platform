package handler

// ============================================================================
// T50-05：数字孪生四预（预报/预警/预演/预案）核心后端业务引擎
//   1. 厂-网-泵-闸-河一体化暴雨情景水力联调推演与调度指令复盘闭环系统
//   2. 大坝与堤防工程安全监测（SL 725 / SL 601）与三类坝限运联控系统
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t50-joint-dam/*
//   - 挂载 h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "hydro")
//   - 所有非导出符号统一使用 t50JntDam 前缀避免包内命名冲突
//   - 跨厂越权返回 HTTP 403，业务硬门禁拦截返回 HTTP 400
//   - 全部列名显式声明，避开 MySQL 8.0 保留字
//   - 导出 PolishT50JointDamDemoData(db *gorm.DB) error，严格空库守卫且幂等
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT50JointDam(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 & SQLite）

// T50StormSimulation 厂-网-泵-闸-河一体化暴雨情景水力推演方案引擎表
type T50StormSimulation struct {
	model.Base
	SimCode           string  `gorm:"column:sim_code;size:48;uniqueIndex" json:"simCode"`
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	BasinName         string  `gorm:"column:basin_name;size:128;index" json:"basinName"`
	ReturnPeriodYr    int     `gorm:"column:return_period_yr;index" json:"returnPeriodYr"` // 1|5|20|50
	RainfallMm        float64 `gorm:"column:rainfall_mm" json:"rainfallMm"`
	DurationHours     float64 `gorm:"column:duration_hours" json:"durationHours"`
	CatchmentKm2      float64 `gorm:"column:catchment_km2" json:"catchmentKm2"`
	RunoffCoeff       float64 `gorm:"column:runoff_coeff" json:"runoffCoeff"`
	RiverLevelM       float64 `gorm:"column:river_level_m" json:"riverLevelM"`
	StorageCapWanM3   float64 `gorm:"column:storage_cap_wan_m3" json:"storageCapWanM3"`
	PumpCapM3S        float64 `gorm:"column:pump_cap_m3s" json:"pumpCapM3S"`
	WwtpMaxShockM3H   float64 `gorm:"column:wwtp_max_shock_m3h" json:"wwtpMaxShockM3H"`
	TotalRunoffWanM3  float64 `gorm:"column:total_runoff_wan_m3" json:"totalRunoffWanM3"`
	PeakInflowM3S     float64 `gorm:"column:peak_inflow_m3s" json:"peakInflowM3S"`
	StorageFillPct    float64 `gorm:"column:storage_fill_pct" json:"storageFillPct"`
	EstOverflowWanM3  float64 `gorm:"column:est_overflow_wan_m3" json:"estOverflowWanM3"`
	OverflowReducePct float64 `gorm:"column:overflow_reduce_pct" json:"overflowReducePct"`
	WwtpShockLoadPct  float64 `gorm:"column:wwtp_shock_load_pct" json:"wwtpShockLoadPct"`
	EstDrainHours     float64 `gorm:"column:est_drain_hours" json:"estDrainHours"`
	HourlySeriesJson  string  `gorm:"column:hourly_series_json;type:text" json:"hourlySeriesJson"`
	ActionPlanJson    string  `gorm:"column:action_plan_json;type:text" json:"actionPlanJson"`
	SimStatus         string  `gorm:"column:sim_status;size:24;index" json:"simStatus"` // simulated|dispatched|reviewed
	CreatorName       string  `gorm:"column:creator_name;size:64" json:"creatorName"`
	PlantName         string  `gorm:"-" json:"plantName,omitempty"`
	CmdCount          int     `gorm:"-" json:"cmdCount"`
	ReviewedCmdCount  int     `gorm:"-" json:"reviewedCmdCount"`
	AvgErrorPct       float64 `gorm:"-" json:"avgErrorPct"`
}

func (T50StormSimulation) TableName() string { return "t50_storm_simulations" }

// T50JointDispatchCmd 联调推演一键下发的厂/网/泵/闸协同调度指令执行与复盘子表
type T50JointDispatchCmd struct {
	model.Base
	CmdCode      string  `gorm:"column:cmd_code;size:48;uniqueIndex" json:"cmdCode"`
	PlantID      uint    `gorm:"column:plant_id;index" json:"plantId"`
	SimID        uint    `gorm:"column:sim_id;index" json:"simId"`
	SimCode      string  `gorm:"column:sim_code;size:48;index" json:"simCode"`
	TargetType   string  `gorm:"column:target_type;size:32;index" json:"targetType"` // pump_station|storage_tank|sluice_gate|wwtp_inlet
	TargetName   string  `gorm:"column:target_name;size:128" json:"targetName"`
	Instruction  string  `gorm:"column:instruction_txt;size:512" json:"instruction"`
	PlannedTime  string  `gorm:"column:planned_time;size:32" json:"plannedTime"`
	ExecutorName string  `gorm:"column:executor_name;size:64" json:"executorName"`
	AckAt        string  `gorm:"column:ack_at;size:32" json:"ackAt"`
	ExecutedAt   string  `gorm:"column:executed_at;size:32" json:"executedAt"`
	MeasuredVal  float64 `gorm:"column:measured_val" json:"measuredVal"`
	PredictedVal float64 `gorm:"column:predicted_val" json:"predictedVal"`
	ErrorPct     float64 `gorm:"column:error_pct" json:"errorPct"`
	CmdStatus    string  `gorm:"column:cmd_status;size:24;index" json:"cmdStatus"` // issued|acked|executed|reviewed
	ReviewNote   string  `gorm:"column:review_note;size:512" json:"reviewNote"`
	PlantName    string  `gorm:"-" json:"plantName,omitempty"`
}

func (T50JointDispatchCmd) TableName() string { return "t50_joint_dispatch_cmds" }

// T50DamMonitorPoint 水库大坝与骨干堤防工程安全监测测点档案表（对齐 SL 725 / SL 601）
type T50DamMonitorPoint struct {
	model.Base
	PointCode    string  `gorm:"column:point_code;size:48;uniqueIndex" json:"pointCode"`
	PlantID      uint    `gorm:"column:plant_id;index" json:"plantId"`
	DamName      string  `gorm:"column:dam_name;size:128;index" json:"damName"`
	DamGrade     string  `gorm:"column:dam_grade;size:24;index" json:"damGrade"` // grade1_safe|grade2_watch|grade3_limit
	SectionStake string  `gorm:"column:section_stake;size:128" json:"sectionStake"`
	SensorType   string  `gorm:"column:sensor_type;size:32;index" json:"sensorType"` // piezometer|displacement|seepage|crack
	Unit         string  `gorm:"column:meas_unit;size:16" json:"unit"`
	NormalUpper  float64 `gorm:"column:normal_upper" json:"normalUpper"`
	AlertUpper   float64 `gorm:"column:alert_upper" json:"alertUpper"`
	LatestValue  float64 `gorm:"column:latest_value" json:"latestValue"`
	LatestTime   string  `gorm:"column:latest_time;size:32" json:"latestTime"`
	SafetyStatus string  `gorm:"column:safety_status;size:24;index" json:"safetyStatus"` // normal|attention|danger
	Note         string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName    string  `gorm:"-" json:"plantName,omitempty"`
	ReadingCount int     `gorm:"-" json:"readingCount"`
}

func (T50DamMonitorPoint) TableName() string { return "t50_dam_monitor_points" }

// T50DamReading 大坝监测测点历次实测读数与库水位关联子表
type T50DamReading struct {
	model.Base
	ReadingCode      string  `gorm:"column:reading_code;size:48;uniqueIndex" json:"readingCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	PointID          uint    `gorm:"column:point_id;index" json:"pointId"`
	PointCode        string  `gorm:"column:point_code;size:48;index" json:"pointCode"`
	SampleTime       string  `gorm:"column:sample_time;size:32;index" json:"sampleTime"`
	ReservoirLevelM  float64 `gorm:"column:reservoir_level_m" json:"reservoirLevelM"`
	FloodLimitLevelM float64 `gorm:"column:flood_limit_level_m" json:"floodLimitLevelM"`
	MeasuredValue    float64 `gorm:"column:measured_val" json:"measuredValue"`
	UpliftCoeff      float64 `gorm:"column:uplift_coeff" json:"upliftCoeff"`
	DeltaPrev        float64 `gorm:"column:delta_prev" json:"deltaPrev"`
	ReadingGrade     string  `gorm:"column:reading_grade;size:24;index" json:"readingGrade"` // normal|attention|danger
	ObserverName     string  `gorm:"column:observer_name;size:64" json:"observerName"`
	Remark           string  `gorm:"column:remark_txt;size:512" json:"remark"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
	DamName          string  `gorm:"-" json:"damName,omitempty"`
	SensorType       string  `gorm:"-" json:"sensorType,omitempty"`
	Unit             string  `gorm:"-" json:"unit,omitempty"`
	OverFloodLimit   bool    `gorm:"-" json:"overFloodLimit"`
}

func (T50DamReading) TableName() string { return "t50_dam_readings" }

// T50DamIncident 大坝/堤防监测异常与工程险情多级联动应急抢险单（含三类坝限运指令）
type T50DamIncident struct {
	model.Base
	IncidentCode    string `gorm:"column:incident_code;size:48;uniqueIndex" json:"incidentCode"`
	PlantID         uint   `gorm:"column:plant_id;index" json:"plantId"`
	DamName         string `gorm:"column:dam_name;size:128;index" json:"damName"`
	PointID         uint   `gorm:"column:point_id;index" json:"pointId"`
	PointCode       string `gorm:"column:point_code;size:48" json:"pointCode"`
	IncidentType    string `gorm:"column:incident_type;size:32;index" json:"incidentType"`     // uplift_high|seepage_muddy|crest_settle|flood_limit_exceed
	Severity        string `gorm:"column:severity_grade;size:24;index" json:"severity"`        // general|major|critical
	LimitRunMeasure string `gorm:"column:limit_run_measure;size:512" json:"limitRunMeasure"`
	RescueTeam      string `gorm:"column:rescue_team;size:128" json:"rescueTeam"`
	WorkOrderID     uint   `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode   string `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	CommanderName   string `gorm:"column:commander_name;size:64" json:"commanderName"`
	IncidentStatus  string `gorm:"column:incident_status;size:24;index" json:"incidentStatus"` // reported|limiting|rescued|closed
	CloseEvidence   string `gorm:"column:close_evidence;size:512" json:"closeEvidence"`
	VerifierName    string `gorm:"column:verifier_name;size:64" json:"verifierName"`
	PlantName       string `gorm:"-" json:"plantName,omitempty"`
}

func (T50DamIncident) TableName() string { return "t50_dam_incidents" }

// ---------------------------------------------------------------- 水文水力过程线与预案结构

type t50JntDamHourPoint struct {
	Step                    int     `json:"step"`
	HourLabel               string  `json:"hourLabel"`
	RainfallMm              float64 `json:"rainfallMm"`
	RainIntensityMmH        float64 `json:"rainIntensityMmH"`
	InflowM3S               float64 `json:"inflowM3S"`
	PumpOutM3S              float64 `json:"pumpOutM3S"`
	PumpsRunning            int     `json:"pumpsRunning"`
	StorageUsedWanM3        float64 `json:"storageUsedWanM3"`
	StorageLevelPct         float64 `json:"storageLevelPct"`
	OverflowWanM3           float64 `json:"overflowWanM3"`
	NoDispatchOverflowWanM3 float64 `json:"noDispatchOverflowWanM3"`
	RiverLevelM             float64 `json:"riverLevelM"`
	WwtpLoadPct             float64 `json:"wwtpLoadPct"`
}

type t50JntDamActionItem struct {
	TargetType   string  `json:"targetType"`
	TargetName   string  `json:"targetName"`
	PlannedTime  string  `json:"plannedTime"`
	Instruction  string  `json:"instruction"`
	PredictedVal float64 `json:"predictedVal"`
	Unit         string  `json:"unit"`
}

type t50JntDamHydroResult struct {
	TotalRunoffWanM3        float64               `json:"totalRunoffWanM3"`
	PeakInflowM3S           float64               `json:"peakInflowM3S"`
	StorageFillPct          float64               `json:"storageFillPct"`
	EstOverflowWanM3        float64               `json:"estOverflowWanM3"`
	NoDispatchOverflowWanM3 float64               `json:"noDispatchOverflowWanM3"`
	OverflowReducePct       float64               `json:"overflowReducePct"`
	WwtpShockLoadPct        float64               `json:"wwtpShockLoadPct"`
	EstDrainHours           float64               `json:"estDrainHours"`
	RiskLevel               string                `json:"riskLevel"`
	Warnings                []string              `json:"warnings"`
	HourlySeries            []t50JntDamHourPoint  `json:"hourlySeries"`
	ActionPlan              []t50JntDamActionItem `json:"actionPlan"`
	HourlySeriesJson        string                `json:"hourlySeriesJson"`
	ActionPlanJson          string                `json:"actionPlanJson"`
}

// ---------------------------------------------------------------- 常量与基础工具

var (
	t50JntDamSeq uint32

	t50JntDamReturnPeriods = map[int]bool{
		1: true, 5: true, 20: true, 50: true,
	}

	t50JntDamTargetTypes = map[string]bool{
		"pump_station": true,
		"storage_tank": true,
		"sluice_gate":  true,
		"wwtp_inlet":   true,
	}

	t50JntDamDamGrades = map[string]bool{
		"grade1_safe":  true,
		"grade2_watch": true,
		"grade3_limit": true,
	}

	t50JntDamSensorTypes = map[string]bool{
		"piezometer":   true,
		"displacement": true,
		"seepage":      true,
		"crack":        true,
	}

	t50JntDamSensorDefaultUnit = map[string]string{
		"piezometer":   "kPa",
		"displacement": "mm",
		"seepage":      "L/s",
		"crack":        "mm",
	}

	t50JntDamIncidentTypes = map[string]bool{
		"uplift_high":        true,
		"seepage_muddy":      true,
		"crest_settle":       true,
		"flood_limit_exceed": true,
	}

	t50JntDamSeverities = map[string]bool{
		"general":  true,
		"major":    true,
		"critical": true,
	}

	t50JntDamReturnRainDefault = map[int]float64{
		1:  52.0,
		5:  88.0,
		20: 132.0,
		50: 168.0,
	}
)

func t50JntDamRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t50JntDamRound4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func t50JntDamClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func t50JntDamClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t50JntDamNextCode(prefix string) string {
	n := atomic.AddUint32(&t50JntDamSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t50JntDamNextWoCode(tag string) string {
	n := atomic.AddUint32(&t50JntDamSeq, 1) % 10000
	return fmt.Sprintf("WO-%s-%s-%04d", tag, bizNow().Format("060102150405"), n)
}

func t50JntDamID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录编号格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t50JntDamActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "调度值班员"
}

func t50JntDamBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return false
	}
	return true
}

func t50JntDamPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t50JntDamOrgPath(db *gorm.DB, plantID uint) string {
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

func t50JntDamAllowPlant(c *gin.Context, sc *mw.Scope, pid uint, label string) bool {
	if pid == 0 || !bizHasPlant(sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站"+label)
		return false
	}
	return true
}

func t50JntDamFilterPlant(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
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

func t50JntDamPickPlant(c *gin.Context, sc *mw.Scope, requested uint, label string) (uint, bool) {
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

func t50JntDamPage(c *gin.Context) (page, size, offset int) {
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ = strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size, (page - 1) * size
}

// ---------------------------------------------------------------- 核心水文水力与大坝判定精算引擎

// t50JntDamBuildChicagoWeights 构建 12 步长芝加哥雨型（Chicago Hyetograph）归一化降雨权重
func t50JntDamBuildChicagoWeights(returnPeriodYr int) []float64 {
	const steps = 12
	peakPos := 3.6 // 雨峰位于第 4~5 小时步长附近
	sharpness := 1.0 + 0.14*math.Log(math.Max(float64(returnPeriodYr), 1.0))
	raw := make([]float64, steps)
	sum := 0.0
	for i := 0; i < steps; i++ {
		dist := math.Abs(float64(i) - peakPos)
		var base float64
		if float64(i) <= peakPos {
			// 峰前上升陡峭
			base = math.Exp(-math.Pow(dist/2.1, 1.35) * sharpness)
		} else {
			// 峰后衰减相对平缓（长尾产汇流）
			base = math.Exp(-math.Pow(dist/3.4, 1.08) * (0.85 + 0.1*sharpness))
		}
		if base < 0.03 {
			base = 0.03
		}
		raw[i] = base
		sum += base
	}
	for i := 0; i < steps; i++ {
		raw[i] = raw[i] / sum
	}
	return raw
}

// t50JntDamRunHydraulic 厂-网-泵-闸-河一体化 12 步长暴雨情景水文水力联调精算
func t50JntDamRunHydraulic(
	basinName string,
	returnPeriodYr int,
	rainfallMm float64,
	durationHours float64,
	catchmentKm2 float64,
	runoffCoeff float64,
	riverLevelM float64,
	storageCapWanM3 float64,
	pumpCapM3S float64,
	wwtpMaxShockM3H float64,
) t50JntDamHydroResult {
	if !t50JntDamReturnPeriods[returnPeriodYr] {
		returnPeriodYr = 20
	}
	if durationHours <= 0 {
		durationHours = 6.0
	}
	if runoffCoeff <= 0 {
		runoffCoeff = 0.68
	}
	if riverLevelM <= 0 {
		riverLevelM = 2.95
	}
	if wwtpMaxShockM3H <= 0 {
		wwtpMaxShockM3H = 6500
	}

	// 1. 总产流径流量：CatchmentKm2 * RainfallMm * RunoffCoeff / 10.0（万m³）
	totalRunoffWanM3 := t50JntDamRound2(catchmentKm2 * rainfallMm * runoffCoeff / 10.0)

	// 2. 12 步长降雨与线性水库产汇流演进
	const steps = 12
	weights := t50JntDamBuildChicagoWeights(returnPeriodYr)
	stepHours := math.Max(durationHours/float64(steps), 0.25)
	stepSec := stepHours * 3600.0
	peakShape := 1.0 + 0.08*math.Log(math.Max(float64(returnPeriodYr), 1.0))

	rainStepMm := make([]float64, steps)
	inflowWan := make([]float64, steps)
	prevRaw := 0.0
	for i := 0; i < steps; i++ {
		rMm := rainfallMm * weights[i]
		rainStepMm[i] = rMm
		rawRunoff := totalRunoffWanM3 * weights[i]
		// 简化的地表-管网汇流滞后卷积（72% 当期 + 28% 前期）
		routed := 0.72*rawRunoff + 0.28*prevRaw
		if i == steps-1 {
			// 末期保留余流补齐总量平衡
			routed += 0.28 * rawRunoff
		}
		prevRaw = rawRunoff
		inflowWan[i] = routed
	}

	// 归一化汇流总量与总产流量严格一致
	routedSum := 0.0
	for _, v := range inflowWan {
		routedSum += v
	}
	if routedSum > 0 && totalRunoffWanM3 > 0 {
		scale := totalRunoffWanM3 / routedSum
		for i := range inflowWan {
			inflowWan[i] *= scale
		}
	}

	// 3. 对比演进：不调度基准情景 vs 厂-网-泵-闸-河联调预腾空情景
	series := make([]t50JntDamHourPoint, steps)
	peakInflowM3S := 0.0
	maxStorageFillPct := 0.0
	totalOverflowWanM3 := 0.0
	noDispatchOverflowTotal := 0.0
	maxWwtpLoadPct := 0.0

	// 联调情景：雨前预腾空释放 100% 调蓄库容，闸门预降 0.35m，泵站全功率联排
	jointStorageUsed := 0.0
	jointCap := math.Max(storageCapWanM3, 0.0)
	jointRiverBase := math.Max(riverLevelM-0.35, 1.5)

	// 不调度情景：调蓄池未预腾空已占 45%，泵站响应滞后仅发挥 52% 效率
	baseStorageUsed := jointCap * 0.45
	baseRiver := riverLevelM

	// 假设单台排涝强排泵额定流量 4.0 m³/s
	unitPumpM3S := 4.0
	totalPumpUnits := int(math.Ceil(pumpCapM3S / unitPumpM3S))
	if pumpCapM3S > 0 && totalPumpUnits < 1 {
		totalPumpUnits = 1
	}

	wwtpBaseFlowM3H := wwtpMaxShockM3H * 0.62 // 旱季常态进水约 62% 抗冲击能力

	for i := 0; i < steps; i++ {
		inflowM3S := (inflowWan[i] * 10000.0) / stepSec
		if inflowM3S > peakInflowM3S {
			peakInflowM3S = inflowM3S
		}

		// 动态外河水位演化（随累计产流与潮位顶托变化）
		tideRise := (0.48 + 0.14*math.Log(math.Max(float64(returnPeriodYr), 1.0))) * math.Sin(math.Pi*float64(i+1)/float64(steps+1))
		jointRiverLvl := jointRiverBase + tideRise*0.78
		baseRiverLvl := baseRiver + tideRise

		// --- 联调预腾空情景演算 ---
		// 污水厂优先接纳与截流（雨天初雨负荷攀升，超 130% 自动启动初雨分流保护）
		rainShockM3H := (inflowM3S * 3600.0) * 0.18
		wwtpLoadPct := ((wwtpBaseFlowM3H + rainShockM3H) / wwtpMaxShockM3H) * 100.0
		if wwtpLoadPct > maxWwtpLoadPct {
			maxWwtpLoadPct = wwtpLoadPct
		}
		// 污水厂实际分担径流（限幅不超过 1.35 倍冲击峰值）
		effectiveWwtpM3H := math.Min(rainShockM3H, wwtpMaxShockM3H*0.75)
		wwtpTakeWan := (effectiveWwtpM3H * stepHours) / 10000.0

		// 受纳河道顶托折减因子（外河 > 3.85m 轻度顶托 0.90）
		backwaterFactor := 1.0
		if jointRiverLvl > 3.85 {
			backwaterFactor = 0.90
		} else if jointRiverLvl > 3.55 {
			backwaterFactor = 0.95
		}
		pumpMaxStepWan := (pumpCapM3S * backwaterFactor * stepSec) / 10000.0

		// 可用总水量 = 前期调蓄留存 + 当期产流 - 污水厂截流接纳
		remInflow := math.Max(inflowWan[i]-wwtpTakeWan, 0)
		availableWan := jointStorageUsed + remInflow

		// 泵站强排调度策略：峰期或蓄满 > 35% 时尽可能全功率抽排
		pumpDemandWan := availableWan
		if i < 2 && jointCap > 0 && availableWan < jointCap*0.45 {
			pumpDemandWan = availableWan * 0.72
		}
		jointPumpWan := math.Min(pumpDemandWan, pumpMaxStepWan)
		pumpOutM3S := (jointPumpWan * 10000.0) / stepSec
		pumpsRunning := 0
		if pumpOutM3S > 0.05 {
			pumpsRunning = int(math.Ceil(pumpOutM3S / unitPumpM3S))
			if pumpsRunning > totalPumpUnits {
				pumpsRunning = totalPumpUnits
			}
		}

		afterPump := math.Max(availableWan-jointPumpWan, 0)
		stepOverflow := 0.0
		fillPct := 0.0
		if jointCap > 0 {
			fillPct = (afterPump / jointCap) * 100.0
			if afterPump > jointCap {
				stepOverflow = afterPump - jointCap
				jointStorageUsed = jointCap
			} else {
				jointStorageUsed = afterPump
			}
		} else {
			if afterPump > 0 {
				stepOverflow = afterPump
				fillPct = 100.0
			}
		}
		if fillPct > maxStorageFillPct {
			maxStorageFillPct = fillPct
		}
		totalOverflowWanM3 += stepOverflow

		// --- 不调度基准情景演算（无预腾空、无节制闸预降、泵站响应滞后） ---
		baseBackwater := 0.85
		if baseRiverLvl > 3.70 {
			baseBackwater = 0.72
		}
		basePumpCapWan := (pumpCapM3S * 0.52 * baseBackwater * stepSec) / 10000.0
		// 不调度情景污水厂无预分流调节，仅自然截流 45%
		baseWwtpTake := wwtpTakeWan * 0.45
		baseAvail := baseStorageUsed + math.Max(inflowWan[i]-baseWwtpTake, 0)
		basePumpWan := math.Min(baseAvail, basePumpCapWan)
		baseAfter := math.Max(baseAvail-basePumpWan, 0)
		baseOverflow := 0.0
		if jointCap > 0 {
			if baseAfter > jointCap {
				baseOverflow = baseAfter - jointCap
				baseStorageUsed = jointCap
			} else {
				baseStorageUsed = baseAfter
			}
		} else {
			baseOverflow = baseAfter
		}
		noDispatchOverflowTotal += baseOverflow

		series[i] = t50JntDamHourPoint{
			Step:                    i + 1,
			HourLabel:               fmt.Sprintf("T+%02dh", i+1),
			RainfallMm:              t50JntDamRound2(rainStepMm[i]),
			RainIntensityMmH:        t50JntDamRound2(rainStepMm[i] / stepHours),
			InflowM3S:               t50JntDamRound2(inflowM3S),
			PumpOutM3S:              t50JntDamRound2(pumpOutM3S),
			PumpsRunning:            pumpsRunning,
			StorageUsedWanM3:        t50JntDamRound2(jointStorageUsed),
			StorageLevelPct:         t50JntDamRound2(t50JntDamClamp(fillPct, 0, 140)),
			OverflowWanM3:           t50JntDamRound2(stepOverflow),
			NoDispatchOverflowWanM3: t50JntDamRound2(baseOverflow),
			RiverLevelM:             t50JntDamRound2(jointRiverLvl),
			WwtpLoadPct:             t50JntDamRound2(wwtpLoadPct),
		}
	}

	// 推理公式校验下限确保峰值合理
	rationalPeak := 0.278 * runoffCoeff * (rainfallMm / durationHours) * catchmentKm2 * peakShape
	if rationalPeak > peakInflowM3S {
		peakInflowM3S = rationalPeak
	}

	overflowReducePct := 0.0
	if noDispatchOverflowTotal > 0.001 {
		overflowReducePct = ((noDispatchOverflowTotal - totalOverflowWanM3) / noDispatchOverflowTotal) * 100.0
	} else if totalOverflowWanM3 <= 0.001 {
		overflowReducePct = 100.0
	}
	overflowReducePct = t50JntDamClamp(overflowReducePct, 0, 100)

	// 预计退水耗时（考虑剩余调蓄水位排空 + 溢流积水抽排）
	residualWan := jointStorageUsed + totalOverflowWanM3*1.15
	drainRateWanPerH := math.Max((pumpCapM3S*0.82*3600.0)/10000.0, 0.35)
	estDrainHours := t50JntDamRound2(t50JntDamClamp(residualWan/drainRateWanPerH+durationHours*0.22, 0.5, 48.0))

	// 风险分级与预警提示
	riskLevel := "normal"
	warnings := []string{}
	if maxStorageFillPct > 100 || totalOverflowWanM3 > 0 {
		riskLevel = "danger"
		warnings = append(warnings, fmt.Sprintf("调蓄池预计蓄满率 %.1f%%，存在 %.2f 万m³净溢流风险，建议立即增派移动泵车", maxStorageFillPct, totalOverflowWanM3))
	} else if maxStorageFillPct >= 82 {
		riskLevel = "warning"
		warnings = append(warnings, fmt.Sprintf("调蓄池高水位运行（峰值蓄满率 %.1f%%），请加密液位巡测", maxStorageFillPct))
	}
	if maxWwtpLoadPct > 130 {
		if riskLevel == "normal" {
			riskLevel = "warning"
		}
		warnings = append(warnings, fmt.Sprintf("污水厂进水冲击负荷率达 %.1f%%（>130%%），须联动开启初雨分流超越保护生化池", maxWwtpLoadPct))
	}
	if riverLevelM >= 3.6 {
		warnings = append(warnings, fmt.Sprintf("受纳河道起始水位 %.2fm 偏高，雨前节制闸需提前预降至 %.2fm 防顶托倒灌", riverLevelM, math.Max(riverLevelM-0.35, 1.8)))
	}
	if len(warnings) == 0 {
		warnings = append(warnings, "当前预腾空库容与泵排能力满足该重现期暴雨防御标准，风险总体可控")
	}

	// 自动生成 4 条分时段厂-网-泵-闸联调协同指令清单
	preDrainTargetM := 0.50
	preGateTargetM := t50JntDamRound2(math.Max(riverLevelM-0.35, 1.80))
	peakPumpTargetM3S := t50JntDamRound2(math.Min(peakInflowM3S, math.Max(pumpCapM3S, 0)))
	wwtpTargetPct := t50JntDamRound2(math.Min(maxWwtpLoadPct, 125.0))
	if maxWwtpLoadPct <= 130 {
		wwtpTargetPct = t50JntDamRound2(maxWwtpLoadPct)
	}
	wwtpInstruction := fmt.Sprintf("保持%s下游污水厂进水提升泵平稳加量，控制冲击负荷率 ≤ %.1f%%", basinName, wwtpTargetPct)
	if maxWwtpLoadPct > 130 {
		wwtpInstruction = fmt.Sprintf("预计冲击负荷达 %.1f%%(>130%%)，立即启动初雨分流调节闸，将入厂负荷率压控在 %.1f%%以内保护生化系统", maxWwtpLoadPct, wwtpTargetPct)
	}

	actionPlan := []t50JntDamActionItem{
		{
			TargetType:   "storage_tank",
			TargetName:   basinName + "核心调蓄池",
			PlannedTime:  "雨前 T-3h",
			Instruction:  fmt.Sprintf("提前开启排空提升泵将调蓄池液位预腾空至 %.2fm，释放 %.2f 万m³有效调蓄库容", preDrainTargetM, storageCapWanM3),
			PredictedVal: preDrainTargetM,
			Unit:         "m",
		},
		{
			TargetType:   "sluice_gate",
			TargetName:   basinName + "受纳河道节制闸",
			PlannedTime:  "雨前 T-2h",
			Instruction:  fmt.Sprintf("趁低潮窗口开启节制闸预降内河水位至 %.2fm，雨峰期间根据外河水位自动闭闸防倒灌", preGateTargetM),
			PredictedVal: preGateTargetM,
			Unit:         "m",
		},
		{
			TargetType:   "pump_station",
			TargetName:   basinName + "骨干排涝泵站",
			PlannedTime:  "雨峰 T+2h~T+6h",
			Instruction:  fmt.Sprintf("按潮位与液位梯级开启 %d 台强排泵，洪峰期目标抽排流量 %.2f m³/s，预计退水耗时 %.2fh", totalPumpUnits, peakPumpTargetM3S, estDrainHours),
			PredictedVal: peakPumpTargetM3S,
			Unit:         "m³/s",
		},
		{
			TargetType:   "wwtp_inlet",
			TargetName:   basinName + "下游污水厂进水调节",
			PlannedTime:  "雨中 T+1h~T+8h",
			Instruction:  wwtpInstruction,
			PredictedVal: wwtpTargetPct,
			Unit:         "%",
		},
	}

	hsBytes, _ := json.Marshal(series)
	apBytes, _ := json.Marshal(actionPlan)

	return t50JntDamHydroResult{
		TotalRunoffWanM3:        totalRunoffWanM3,
		PeakInflowM3S:           t50JntDamRound2(peakInflowM3S),
		StorageFillPct:          t50JntDamRound2(maxStorageFillPct),
		EstOverflowWanM3:        t50JntDamRound2(totalOverflowWanM3),
		NoDispatchOverflowWanM3: t50JntDamRound2(noDispatchOverflowTotal),
		OverflowReducePct:       t50JntDamRound2(overflowReducePct),
		WwtpShockLoadPct:        t50JntDamRound2(maxWwtpLoadPct),
		EstDrainHours:           estDrainHours,
		RiskLevel:               riskLevel,
		Warnings:                warnings,
		HourlySeries:            series,
		ActionPlan:              actionPlan,
		HourlySeriesJson:        string(hsBytes),
		ActionPlanJson:          string(apBytes),
	}
}

// t50JntDamCalcErrorPct 计算预演目标值 vs 实测复盘值误差百分比
func t50JntDamCalcErrorPct(predicted, measured float64) float64 {
	denom := math.Abs(predicted)
	if denom < 0.001 {
		denom = 1.0
	}
	return t50JntDamRound2((math.Abs(measured-predicted) / denom) * 100.0)
}

// t50JntDamJudgeSafety 对齐 SL 725 / SL 601 大坝监测特征值自动定级
func t50JntDamJudgeSafety(measured, normalUpper, alertUpper float64) string {
	if measured >= alertUpper {
		return "danger"
	}
	if measured > normalUpper {
		return "attention"
	}
	return "normal"
}

// t50JntDamCalcUpliftCoeff 渗压计扬压力折减系数估算（实测渗透压力 / 同期静水压力）
func t50JntDamCalcUpliftCoeff(sensorType string, measuredKpa, reservoirLevelM float64, explicit *float64) float64 {
	if explicit != nil && *explicit >= 0 {
		return t50JntDamRound4(*explicit)
	}
	if sensorType != "piezometer" || reservoirLevelM <= 0 {
		return 0
	}
	hydrostatic := math.Max(reservoirLevelM*9.81, 1.0)
	return t50JntDamRound4(t50JntDamClamp(measuredKpa/hydrostatic, 0, 1.5))
}

func t50JntDamParseSeries(raw string) []t50JntDamHourPoint {
	var out []t50JntDamHourPoint
	if strings.TrimSpace(raw) == "" {
		return []t50JntDamHourPoint{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []t50JntDamHourPoint{}
	}
	return out
}

func t50JntDamParseActions(raw string) []t50JntDamActionItem {
	var out []t50JntDamActionItem
	if strings.TrimSpace(raw) == "" {
		return []t50JntDamActionItem{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []t50JntDamActionItem{}
	}
	return out
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT50JointDam(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T50StormSimulation{},
			&T50JointDispatchCmd{},
			&T50DamMonitorPoint{},
			&T50DamReading{},
			&T50DamIncident{},
		); err != nil {
			fmt.Println("t50-joint-dam automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT50JointDamDemoData(h.DB)
		}
	}
	if a == nil {
		return
	}

	g := a.Group("/biz/t50-joint-dam", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "hydro"))
	needStormWrite := bizNeedAny("order.dispatch.edit", "order.dispatch.exec", "archive.household.edit", "safety.hazard.handle", "safety.hazard.accept")
	needDamWrite := bizNeedAny("safety.levee.report", "safety.levee.handle", "safety.levee.close", "safety.hazard.handle", "safety.hazard.accept")

	// 总览
	bizR(g, http.MethodGet, "/overview", "暴雨联调推演与大坝安全监测总览", h.t50JntDamOverview)

	// 厂-网-泵-闸-河一体化暴雨联调推演与指令复盘
	bizR(g, http.MethodGet, "/storm-sims", "查询暴雨情景水力推演方案", h.t50JntDamStormList)
	bizR(g, http.MethodGet, "/storm-sims/:id/detail", "查询暴雨推演过程线与协同指令详情", h.t50JntDamStormDetail)
	bizR(g, http.MethodPost, "/storm-sims/simulate", "执行暴雨情景水力推演", needStormWrite, h.t50JntDamStormSimulate)
	bizR(g, http.MethodPost, "/storm-sims/:id/dispatch", "一键下发厂网泵闸协同调度指令", needStormWrite, h.t50JntDamStormDispatch)
	bizR(g, http.MethodPost, "/dispatch-cmds/:id/advance", "推进协同调度指令执行与误差复盘", needStormWrite, h.t50JntDamCmdAdvance)

	// 大坝/堤防工程安全监测与三类坝限运险情联控
	bizR(g, http.MethodGet, "/dam-points", "查询大坝与堤防安全监测测点", h.t50JntDamPointList)
	bizR(g, http.MethodGet, "/dam-points/:id/detail", "查询大坝测点特征值与历史读数相关性", h.t50JntDamPointDetail)
	bizR(g, http.MethodPost, "/dam-points", "新建大坝与堤防安全监测测点", needDamWrite, h.t50JntDamPointCreate)
	bizR(g, http.MethodPost, "/dam-points/:id/reading", "录入大坝监测实测读数并自动定级", needDamWrite, h.t50JntDamPointAddReading)
	bizR(g, http.MethodGet, "/dam-incidents", "查询大坝监测异常与工程险情单", h.t50JntDamIncidentList)
	bizR(g, http.MethodPost, "/dam-incidents", "立案大坝/堤防工程险情与限运单", needDamWrite, h.t50JntDamIncidentCreate)
	bizR(g, http.MethodPost, "/dam-incidents/:id/advance", "推进大坝险情限运抢险与异人复核销号", needDamWrite, h.t50JntDamIncidentAdvance)
}

// ---------------------------------------------------------------- 总览聚合接口

func (h *H) t50JntDamOverview(c *gin.Context) {
	sc := mw.Get(c)
	pidFilter := uint(0)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站总览数据")
			return
		}
		pidFilter = uint(v)
	}

	applyPlant := func(q *gorm.DB) *gorm.DB {
		if pidFilter > 0 {
			return q.Where("plant_id = ?", pidFilter)
		}
		if len(sc.PlantIDs) == 0 {
			return q.Where("1 = 0")
		}
		return q.Where("plant_id IN ?", sc.PlantIDs)
	}

	var sims []T50StormSimulation
	applyPlant(h.DB.Model(&T50StormSimulation{})).Order("id desc").Find(&sims)

	var cmds []T50JointDispatchCmd
	applyPlant(h.DB.Model(&T50JointDispatchCmd{})).Order("id desc").Find(&cmds)

	var points []T50DamMonitorPoint
	applyPlant(h.DB.Model(&T50DamMonitorPoint{})).Order("id asc").Find(&points)

	var readings []T50DamReading
	applyPlant(h.DB.Model(&T50DamReading{})).Order("sample_time asc, id asc").Find(&readings)

	var incidents []T50DamIncident
	applyPlant(h.DB.Model(&T50DamIncident{})).Order("id desc").Find(&incidents)

	// 暴雨推演汇总
	reduceSum := 0.0
	dispatchedSimCnt := 0
	reviewedSimCnt := 0
	simCompare := make([]gin.H, 0, len(sims))
	for _, s := range sims {
		reduceSum += s.OverflowReducePct
		if s.SimStatus == "dispatched" {
			dispatchedSimCnt++
		} else if s.SimStatus == "reviewed" {
			reviewedSimCnt++
		}
		series := t50JntDamParseSeries(s.HourlySeriesJson)
		noDispTotal := 0.0
		for _, pt := range series {
			noDispTotal += pt.NoDispatchOverflowWanM3
		}
		simCompare = append(simCompare, gin.H{
			"simCode":                 s.SimCode,
			"basinName":               s.BasinName,
			"returnPeriodYr":          s.ReturnPeriodYr,
			"overflowReducePct":       s.OverflowReducePct,
			"estOverflowWanM3":        s.EstOverflowWanM3,
			"noDispatchOverflowWanM3": t50JntDamRound2(noDispTotal),
			"storageFillPct":          s.StorageFillPct,
			"wwtpShockLoadPct":        s.WwtpShockLoadPct,
		})
	}
	avgReducePct := 0.0
	if len(sims) > 0 {
		avgReducePct = t50JntDamRound2(reduceSum / float64(len(sims)))
	}

	// 指令复盘误差均值
	cmdErrSum := 0.0
	reviewedCmdCnt := 0
	pendingCmdCnt := 0
	for _, cmd := range cmds {
		if cmd.CmdStatus == "reviewed" {
			cmdErrSum += cmd.ErrorPct
			reviewedCmdCnt++
		} else {
			pendingCmdCnt++
		}
	}
	avgCmdErrorPct := 0.0
	if reviewedCmdCnt > 0 {
		avgCmdErrorPct = t50JntDamRound2(cmdErrSum / float64(reviewedCmdCnt))
	}

	// 大坝监测点统计与分类分布
	normalPtCnt := 0
	attentionPtCnt := 0
	dangerPtCnt := 0
	grade3LimitCnt := 0
	sensorDistMap := map[string]map[string]int{
		"piezometer":   {"normal": 0, "attention": 0, "danger": 0},
		"displacement": {"normal": 0, "attention": 0, "danger": 0},
		"seepage":      {"normal": 0, "attention": 0, "danger": 0},
		"crack":        {"normal": 0, "attention": 0, "danger": 0},
	}
	for _, p := range points {
		switch p.SafetyStatus {
		case "normal":
			normalPtCnt++
		case "attention":
			attentionPtCnt++
		case "danger":
			dangerPtCnt++
		}
		if p.DamGrade == "grade3_limit" {
			grade3LimitCnt++
		}
		if bucket, ok := sensorDistMap[p.SensorType]; ok {
			bucket[p.SafetyStatus]++
		}
	}
	normalRatePct := 0.0
	if len(points) > 0 {
		normalRatePct = t50JntDamRound2(float64(normalPtCnt) / float64(len(points)) * 100.0)
	}

	sensorOrder := []string{"piezometer", "displacement", "seepage", "crack"}
	sensorDist := make([]gin.H, 0, len(sensorOrder))
	for _, st := range sensorOrder {
		b := sensorDistMap[st]
		sensorDist = append(sensorDist, gin.H{
			"sensorType": st,
			"normal":     b["normal"],
			"attention":  b["attention"],
			"danger":     b["danger"],
		})
	}

	// 超汛限读数与相关性代表曲线
	overFloodLimitCnt := 0
	pointByID := map[uint]T50DamMonitorPoint{}
	for _, p := range points {
		pointByID[p.ID] = p
	}
	corrSeries := make([]gin.H, 0)
	repPointID := uint(0)
	for _, p := range points {
		if p.SensorType == "piezometer" && (p.SafetyStatus == "danger" || p.SafetyStatus == "attention") {
			repPointID = p.ID
			break
		}
	}
	if repPointID == 0 && len(points) > 0 {
		repPointID = points[0].ID
	}
	for _, r := range readings {
		if r.ReservoirLevelM > r.FloodLimitLevelM && r.FloodLimitLevelM > 0 {
			overFloodLimitCnt++
		}
		if r.PointID == repPointID {
			p := pointByID[r.PointID]
			corrSeries = append(corrSeries, gin.H{
				"sampleTime":       r.SampleTime,
				"pointCode":        r.PointCode,
				"damName":          p.DamName,
				"unit":             p.Unit,
				"measuredValue":    r.MeasuredValue,
				"reservoirLevelM":  r.ReservoirLevelM,
				"floodLimitLevelM": r.FloodLimitLevelM,
				"normalUpper":      p.NormalUpper,
				"alertUpper":       p.AlertUpper,
			})
		}
	}

	// 在办险情统计
	activeIncCnt := 0
	criticalIncCnt := 0
	for _, inc := range incidents {
		if inc.IncidentStatus != "closed" {
			activeIncCnt++
			if inc.Severity == "critical" {
				criticalIncCnt++
			}
		}
	}

	// 默认代表性水文过程线
	var featuredSim gin.H
	if len(sims) > 0 {
		s := sims[0]
		featuredSim = gin.H{
			"id":                s.ID,
			"simCode":           s.SimCode,
			"basinName":         s.BasinName,
			"returnPeriodYr":    s.ReturnPeriodYr,
			"overflowReducePct": s.OverflowReducePct,
			"hourlySeries":      t50JntDamParseSeries(s.HourlySeriesJson),
		}
	}

	resp.OK(c, gin.H{
		"storm": gin.H{
			"simCount":          len(sims),
			"dispatchedSimCnt":  dispatchedSimCnt,
			"reviewedSimCnt":    reviewedSimCnt,
			"avgReducePct":      avgReducePct,
			"cmdCount":          len(cmds),
			"pendingCmdCnt":     pendingCmdCnt,
			"reviewedCmdCnt":    reviewedCmdCnt,
			"avgCmdErrorPct":    avgCmdErrorPct,
			"simCompare":        simCompare,
			"featuredSim":       featuredSim,
		},
		"dam": gin.H{
			"pointCount":        len(points),
			"normalCount":       normalPtCnt,
			"attentionCount":    attentionPtCnt,
			"dangerCount":       dangerPtCnt,
			"normalRatePct":     normalRatePct,
			"grade3LimitCount":  grade3LimitCnt,
			"readingCount":      len(readings),
			"overFloodLimitCnt": overFloodLimitCnt,
			"activeIncidentCnt": activeIncCnt,
			"criticalIncCnt":    criticalIncCnt,
			"totalIncidentCnt":  len(incidents),
			"sensorDist":        sensorDist,
			"corrSeries":        corrSeries,
		},
	})
}

// ---------------------------------------------------------------- 暴雨联合调度推演接口

func (h *H) t50JntDamStormList(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&T50StormSimulation{})
	var ok bool
	if q, ok = t50JntDamFilterPlant(c, sc, q, "暴雨推演方案"); !ok {
		return
	}
	if rp := strings.TrimSpace(c.Query("returnPeriodYr")); rp != "" {
		if v, err := strconv.Atoi(rp); err == nil && v > 0 {
			q = q.Where("return_period_yr = ?", v)
		}
	}
	if st := strings.TrimSpace(c.Query("simStatus")); st != "" {
		q = q.Where("sim_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("sim_code LIKE ? OR basin_name LIKE ? OR creator_name LIKE ?", like, like, like)
	}

	var total int64
	q.Count(&total)
	page, size, offset := t50JntDamPage(c)
	var list []T50StormSimulation
	q.Order("id desc").Offset(offset).Limit(size).Find(&list)

	pids := make([]uint, 0, len(list))
	simIDs := make([]uint, 0, len(list))
	for _, s := range list {
		pids = append(pids, s.PlantID)
		simIDs = append(simIDs, s.ID)
	}
	pm := t50JntDamPlantMap(h.DB, pids)

	// 聚合关联调度指令统计
	cmdMap := map[uint][]T50JointDispatchCmd{}
	if len(simIDs) > 0 {
		var cmds []T50JointDispatchCmd
		h.DB.Where("sim_id IN ?", simIDs).Find(&cmds)
		for _, cmd := range cmds {
			cmdMap[cmd.SimID] = append(cmdMap[cmd.SimID], cmd)
		}
	}
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
		cs := cmdMap[list[i].ID]
		list[i].CmdCount = len(cs)
		rev := 0
		errSum := 0.0
		for _, cmd := range cs {
			if cmd.CmdStatus == "reviewed" {
				rev++
				errSum += cmd.ErrorPct
			}
		}
		list[i].ReviewedCmdCount = rev
		if rev > 0 {
			list[i].AvgErrorPct = t50JntDamRound2(errSum / float64(rev))
		}
	}

	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50JntDamStormDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var sim T50StormSimulation
	if err := h.DB.First(&sim, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该暴雨推演方案")
		return
	}
	if !t50JntDamAllowPlant(c, sc, sim.PlantID, "暴雨推演方案") {
		return
	}
	pm := t50JntDamPlantMap(h.DB, []uint{sim.PlantID})
	sim.PlantName = pm[sim.PlantID]

	var cmds []T50JointDispatchCmd
	h.DB.Where("sim_id = ?", sim.ID).Order("id asc").Find(&cmds)
	rev := 0
	errSum := 0.0
	for i := range cmds {
		cmds[i].PlantName = sim.PlantName
		if cmds[i].CmdStatus == "reviewed" {
			rev++
			errSum += cmds[i].ErrorPct
		}
	}
	sim.CmdCount = len(cmds)
	sim.ReviewedCmdCount = rev
	if rev > 0 {
		sim.AvgErrorPct = t50JntDamRound2(errSum / float64(rev))
	}

	series := t50JntDamParseSeries(sim.HourlySeriesJson)
	actions := t50JntDamParseActions(sim.ActionPlanJson)
	noDispTotal := 0.0
	for _, pt := range series {
		noDispTotal += pt.NoDispatchOverflowWanM3
	}

	resp.OK(c, gin.H{
		"simulation":              sim,
		"hourlySeries":            series,
		"actionPlan":              actions,
		"noDispatchOverflowWanM3": t50JntDamRound2(noDispTotal),
		"commands":                cmds,
	})
}

type t50JntDamSimReq struct {
	PlantID         uint    `json:"plantId"`
	SimCode         string  `json:"simCode"`
	BasinName       string  `json:"basinName"`
	ReturnPeriodYr  int     `json:"returnPeriodYr"`
	RainfallMm      float64 `json:"rainfallMm"`
	DurationHours   float64 `json:"durationHours"`
	CatchmentKm2    float64 `json:"catchmentKm2"`
	RunoffCoeff     float64 `json:"runoffCoeff"`
	RiverLevelM     float64 `json:"riverLevelM"`
	StorageCapWanM3 float64 `json:"storageCapWanM3"`
	PumpCapM3S      float64 `json:"pumpCapM3S"`
	WwtpMaxShockM3H float64 `json:"wwtpMaxShockM3H"`
	CreatorName     string  `json:"creatorName"`
	DryRun          bool    `json:"dryRun"`
}

func (h *H) t50JntDamStormSimulate(c *gin.Context) {
	sc := mw.Get(c)
	var req t50JntDamSimReq
	if !t50JntDamBind(c, &req) {
		return
	}
	pid, ok := t50JntDamPickPlant(c, sc, req.PlantID, "暴雨推演方案")
	if !ok {
		return
	}

	basin := t50JntDamClip(req.BasinName, 120)
	if basin == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写汇水片区名称")
		return
	}
	if req.ReturnPeriodYr == 0 {
		req.ReturnPeriodYr = 20
	}
	if !t50JntDamReturnPeriods[req.ReturnPeriodYr] {
		resp.Fail(c, http.StatusBadRequest, "暴雨重现期仅支持 1 / 5 / 20 / 50 年一遇")
		return
	}
	rainfall := req.RainfallMm
	if rainfall <= 0 {
		rainfall = t50JntDamReturnRainDefault[req.ReturnPeriodYr]
	}
	if rainfall <= 0 || rainfall > 1000 {
		resp.Fail(c, http.StatusBadRequest, "总降雨量须在 (0, 1000] mm 范围内")
		return
	}
	duration := req.DurationHours
	if duration <= 0 {
		duration = 6.0
	}
	if duration > 72 {
		resp.Fail(c, http.StatusBadRequest, "降雨历时不能超过 72 小时")
		return
	}
	if req.CatchmentKm2 <= 0 {
		resp.Fail(c, http.StatusBadRequest, "汇水面积须大于 0 km²")
		return
	}
	coeff := req.RunoffCoeff
	if coeff <= 0 {
		coeff = 0.68
	}
	if coeff < 0.1 || coeff > 0.98 {
		resp.Fail(c, http.StatusBadRequest, "综合径流系数须在 0.10 ~ 0.98 范围内")
		return
	}
	if req.StorageCapWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "调蓄池可用库容不能为负数")
		return
	}
	if req.PumpCapM3S < 0 {
		resp.Fail(c, http.StatusBadRequest, "排涝泵站总抽排能力不能为负数")
		return
	}
	riverLvl := req.RiverLevelM
	if riverLvl <= 0 {
		riverLvl = 2.95
	}
	wwtpMax := req.WwtpMaxShockM3H
	if wwtpMax <= 0 {
		wwtpMax = 6500
	}

	res := t50JntDamRunHydraulic(basin, req.ReturnPeriodYr, rainfall, duration, req.CatchmentKm2, coeff, riverLvl, req.StorageCapWanM3, req.PumpCapM3S, wwtpMax)

	if req.DryRun {
		resp.OK(c, gin.H{
			"dryRun":                  true,
			"plantId":                 pid,
			"basinName":               basin,
			"returnPeriodYr":          req.ReturnPeriodYr,
			"rainfallMm":              t50JntDamRound2(rainfall),
			"durationHours":           t50JntDamRound2(duration),
			"catchmentKm2":            t50JntDamRound2(req.CatchmentKm2),
			"runoffCoeff":             t50JntDamRound2(coeff),
			"riverLevelM":             t50JntDamRound2(riverLvl),
			"storageCapWanM3":         t50JntDamRound2(req.StorageCapWanM3),
			"pumpCapM3S":              t50JntDamRound2(req.PumpCapM3S),
			"wwtpMaxShockM3H":         t50JntDamRound2(wwtpMax),
			"totalRunoffWanM3":        res.TotalRunoffWanM3,
			"peakInflowM3S":           res.PeakInflowM3S,
			"storageFillPct":          res.StorageFillPct,
			"estOverflowWanM3":        res.EstOverflowWanM3,
			"noDispatchOverflowWanM3": res.NoDispatchOverflowWanM3,
			"overflowReducePct":       res.OverflowReducePct,
			"wwtpShockLoadPct":        res.WwtpShockLoadPct,
			"estDrainHours":           res.EstDrainHours,
			"riskLevel":               res.RiskLevel,
			"warnings":                res.Warnings,
			"hourlySeries":            res.HourlySeries,
			"actionPlan":              res.ActionPlan,
		})
		return
	}

	code := t50JntDamClip(req.SimCode, 48)
	if code == "" {
		code = t50JntDamNextCode(fmt.Sprintf("STM-%dY", req.ReturnPeriodYr))
	}
	creator := t50JntDamClip(req.CreatorName, 64)
	if creator == "" {
		creator = t50JntDamActor(c)
	}
	sim := T50StormSimulation{
		SimCode:           code,
		PlantID:           pid,
		BasinName:         basin,
		ReturnPeriodYr:    req.ReturnPeriodYr,
		RainfallMm:        t50JntDamRound2(rainfall),
		DurationHours:     t50JntDamRound2(duration),
		CatchmentKm2:      t50JntDamRound2(req.CatchmentKm2),
		RunoffCoeff:       t50JntDamRound2(coeff),
		RiverLevelM:       t50JntDamRound2(riverLvl),
		StorageCapWanM3:   t50JntDamRound2(req.StorageCapWanM3),
		PumpCapM3S:        t50JntDamRound2(req.PumpCapM3S),
		WwtpMaxShockM3H:   t50JntDamRound2(wwtpMax),
		TotalRunoffWanM3:  res.TotalRunoffWanM3,
		PeakInflowM3S:     res.PeakInflowM3S,
		StorageFillPct:    res.StorageFillPct,
		EstOverflowWanM3:  res.EstOverflowWanM3,
		OverflowReducePct: res.OverflowReducePct,
		WwtpShockLoadPct:  res.WwtpShockLoadPct,
		EstDrainHours:     res.EstDrainHours,
		HourlySeriesJson:  res.HourlySeriesJson,
		ActionPlanJson:    res.ActionPlanJson,
		SimStatus:         "simulated",
		CreatorName:       creator,
	}
	if err := h.DB.Create(&sim).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "保存推演方案失败（编号可能已存在）")
		return
	}
	pm := t50JntDamPlantMap(h.DB, []uint{sim.PlantID})
	sim.PlantName = pm[sim.PlantID]
	resp.OK(c, gin.H{
		"dryRun":                  false,
		"id":                      sim.ID,
		"simulation":              sim,
		"noDispatchOverflowWanM3": res.NoDispatchOverflowWanM3,
		"riskLevel":               res.RiskLevel,
		"warnings":                res.Warnings,
		"hourlySeries":            res.HourlySeries,
		"actionPlan":              res.ActionPlan,
	})
}

func (h *H) t50JntDamStormDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var sim T50StormSimulation
	if err := h.DB.First(&sim, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该暴雨推演方案")
		return
	}
	if !t50JntDamAllowPlant(c, sc, sim.PlantID, "暴雨推演方案") {
		return
	}
	if sim.SimStatus != "simulated" {
		resp.Fail(c, http.StatusBadRequest, "该推演方案已下发过协同调度指令，请勿重复下发")
		return
	}
	actions := t50JntDamParseActions(sim.ActionPlanJson)
	if len(actions) == 0 {
		resp.Fail(c, http.StatusBadRequest, "推演方案缺少分时段联调指令清单，无法下发")
		return
	}

	var created []T50JointDispatchCmd
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var existCnt int64
		if err := tx.Model(&T50JointDispatchCmd{}).Where("sim_id = ?", sim.ID).Count(&existCnt).Error; err != nil {
			return err
		}
		if existCnt > 0 {
			return fmt.Errorf("DUP_DISPATCH")
		}
		for idx, act := range actions {
			tt := act.TargetType
			if !t50JntDamTargetTypes[tt] {
				tt = "pump_station"
			}
			cmd := T50JointDispatchCmd{
				CmdCode:      t50JntDamNextCode(fmt.Sprintf("CMD-%d", idx+1)),
				PlantID:      sim.PlantID,
				SimID:        sim.ID,
				SimCode:      sim.SimCode,
				TargetType:   tt,
				TargetName:   t50JntDamClip(act.TargetName, 128),
				Instruction:  t50JntDamClip(act.Instruction, 512),
				PlannedTime:  t50JntDamClip(act.PlannedTime, 32),
				PredictedVal: t50JntDamRound2(act.PredictedVal),
				CmdStatus:    "issued",
			}
			if err := tx.Create(&cmd).Error; err != nil {
				return err
			}
			created = append(created, cmd)
		}
		sim.SimStatus = "dispatched"
		if err := tx.Model(&sim).Update("sim_status", "dispatched").Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if err.Error() == "DUP_DISPATCH" {
			resp.Fail(c, http.StatusBadRequest, "该方案已存在关联调度指令，请勿重复下发")
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "下发协同调度指令失败")
		return
	}
	resp.OK(c, gin.H{"simulation": sim, "commands": created, "count": len(created)})
}

type t50JntDamCmdAdvanceReq struct {
	Action       string   `json:"action"` // ack|execute|review
	ExecutorName string   `json:"executorName"`
	MeasuredVal  *float64 `json:"measuredVal"`
	ReviewNote   string   `json:"reviewNote"`
}

func (h *H) t50JntDamCmdAdvance(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var req t50JntDamCmdAdvanceReq
	if !t50JntDamBind(c, &req) {
		return
	}
	var cmd T50JointDispatchCmd
	if err := h.DB.First(&cmd, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该协同调度指令")
		return
	}
	if !t50JntDamAllowPlant(c, sc, cmd.PlantID, "协同调度指令") {
		return
	}
	nowStr := bizNow().Format("2006-01-02 15:04")
	action := strings.TrimSpace(req.Action)

	switch action {
	case "ack":
		if cmd.CmdStatus != "issued" {
			resp.Fail(c, http.StatusBadRequest, "仅已下达(issued)的指令允许签收，严禁跳步")
			return
		}
		execName := t50JntDamClip(req.ExecutorName, 64)
		if execName == "" {
			execName = t50JntDamActor(c)
		}
		cmd.ExecutorName = execName
		cmd.AckAt = nowStr
		cmd.CmdStatus = "acked"
		h.DB.Model(&cmd).Updates(map[string]any{
			"executor_name": cmd.ExecutorName,
			"ack_at":        cmd.AckAt,
			"cmd_status":    cmd.CmdStatus,
		})
	case "execute":
		if cmd.CmdStatus != "acked" {
			resp.Fail(c, http.StatusBadRequest, "须先签收(acked)后才允许执行，严禁跳步")
			return
		}
		cmd.ExecutedAt = nowStr
		cmd.CmdStatus = "executed"
		h.DB.Model(&cmd).Updates(map[string]any{
			"executed_at": cmd.ExecutedAt,
			"cmd_status":  cmd.CmdStatus,
		})
	case "review":
		if cmd.CmdStatus != "executed" {
			resp.Fail(c, http.StatusBadRequest, "须先执行完毕(executed)后才允许复盘误差评估，严禁跳步")
			return
		}
		if req.MeasuredVal == nil {
			resp.Fail(c, http.StatusBadRequest, "复盘评估必须填写实测结果数值以精算预演误差")
			return
		}
		measured := t50JntDamRound2(*req.MeasuredVal)
		errPct := t50JntDamCalcErrorPct(cmd.PredictedVal, measured)
		cmd.MeasuredVal = measured
		cmd.ErrorPct = errPct
		cmd.ReviewNote = t50JntDamClip(req.ReviewNote, 512)
		cmd.CmdStatus = "reviewed"
		if err := h.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&cmd).Updates(map[string]any{
				"measured_val": cmd.MeasuredVal,
				"error_pct":    cmd.ErrorPct,
				"review_note":  cmd.ReviewNote,
				"cmd_status":   cmd.CmdStatus,
			}).Error; err != nil {
				return err
			}
			// 若该场次全部指令均已复盘，则自动推进主表状态为 reviewed
			var unreviewed int64
			if err := tx.Model(&T50JointDispatchCmd{}).Where("sim_id = ? AND cmd_status <> ?", cmd.SimID, "reviewed").Count(&unreviewed).Error; err != nil {
				return err
			}
			if unreviewed == 0 {
				if err := tx.Model(&T50StormSimulation{}).Where("id = ?", cmd.SimID).Update("sim_status", "reviewed").Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			resp.Fail(c, http.StatusInternalServerError, "复盘记录保存失败")
			return
		}
	default:
		resp.Fail(c, http.StatusBadRequest, "不支持的指令推进动作，仅允许 ack / execute / review")
		return
	}

	resp.OK(c, gin.H{"command": cmd})
}

// ---------------------------------------------------------------- 大坝/堤防安全监测接口

func (h *H) t50JntDamPointList(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&T50DamMonitorPoint{})
	var ok bool
	if q, ok = t50JntDamFilterPlant(c, sc, q, "大坝监测测点"); !ok {
		return
	}
	if dg := strings.TrimSpace(c.Query("damGrade")); dg != "" {
		q = q.Where("dam_grade = ?", dg)
	}
	if st := strings.TrimSpace(c.Query("sensorType")); st != "" {
		q = q.Where("sensor_type = ?", st)
	}
	if ss := strings.TrimSpace(c.Query("safetyStatus")); ss != "" {
		q = q.Where("safety_status = ?", ss)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("point_code LIKE ? OR dam_name LIKE ? OR section_stake LIKE ?", like, like, like)
	}

	var total int64
	q.Count(&total)
	page, size, offset := t50JntDamPage(c)
	var list []T50DamMonitorPoint
	q.Order("id desc").Offset(offset).Limit(size).Find(&list)

	pids := make([]uint, 0, len(list))
	ptIDs := make([]uint, 0, len(list))
	for _, p := range list {
		pids = append(pids, p.PlantID)
		ptIDs = append(ptIDs, p.ID)
	}
	pm := t50JntDamPlantMap(h.DB, pids)

	rcMap := map[uint]int{}
	if len(ptIDs) > 0 {
		type rcRow struct {
			PointID uint
			Cnt     int
		}
		var rows []rcRow
		h.DB.Model(&T50DamReading{}).Select("point_id, count(*) as cnt").Where("point_id IN ?", ptIDs).Group("point_id").Scan(&rows)
		for _, r := range rows {
			rcMap[r.PointID] = r.Cnt
		}
	}
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
		list[i].ReadingCount = rcMap[list[i].ID]
	}

	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

func (h *H) t50JntDamPointDetail(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var pt T50DamMonitorPoint
	if err := h.DB.First(&pt, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该大坝监测测点")
		return
	}
	if !t50JntDamAllowPlant(c, sc, pt.PlantID, "大坝监测测点") {
		return
	}
	pm := t50JntDamPlantMap(h.DB, []uint{pt.PlantID})
	pt.PlantName = pm[pt.PlantID]

	var readings []T50DamReading
	h.DB.Where("point_id = ?", pt.ID).Order("sample_time asc, id asc").Find(&readings)
	for i := range readings {
		readings[i].PlantName = pt.PlantName
		readings[i].DamName = pt.DamName
		readings[i].SensorType = pt.SensorType
		readings[i].Unit = pt.Unit
		readings[i].OverFloodLimit = readings[i].FloodLimitLevelM > 0 && readings[i].ReservoirLevelM > readings[i].FloodLimitLevelM
	}
	pt.ReadingCount = len(readings)

	// 计算与库水位皮尔逊相关系数（样本 ≥ 2 时计算）
	corr := 0.0
	if len(readings) >= 2 {
		xs := make([]float64, len(readings))
		ys := make([]float64, len(readings))
		mx, my := 0.0, 0.0
		for i, r := range readings {
			xs[i] = r.ReservoirLevelM
			ys[i] = r.MeasuredValue
			mx += xs[i]
			my += ys[i]
		}
		mx /= float64(len(readings))
		my /= float64(len(readings))
		num, dx, dy := 0.0, 0.0, 0.0
		for i := range readings {
			num += (xs[i] - mx) * (ys[i] - my)
			dx += (xs[i] - mx) * (xs[i] - mx)
			dy += (ys[i] - my) * (ys[i] - my)
		}
		if dx > 0 && dy > 0 {
			corr = t50JntDamRound4(num / math.Sqrt(dx*dy))
		}
	}

	var incidents []T50DamIncident
	h.DB.Where("point_id = ?", pt.ID).Order("id desc").Find(&incidents)
	for i := range incidents {
		incidents[i].PlantName = pt.PlantName
	}

	resp.OK(c, gin.H{
		"point":       pt,
		"readings":    readings,
		"correlation": corr,
		"incidents":   incidents,
	})
}

type t50JntDamPointReq struct {
	PlantID      uint    `json:"plantId"`
	PointCode    string  `json:"pointCode"`
	DamName      string  `json:"damName"`
	DamGrade     string  `json:"damGrade"`
	SectionStake string  `json:"sectionStake"`
	SensorType   string  `json:"sensorType"`
	Unit         string  `json:"unit"`
	NormalUpper  float64 `json:"normalUpper"`
	AlertUpper   float64 `json:"alertUpper"`
	Note         string  `json:"note"`
}

func (h *H) t50JntDamPointCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req t50JntDamPointReq
	if !t50JntDamBind(c, &req) {
		return
	}
	pid, ok := t50JntDamPickPlant(c, sc, req.PlantID, "大坝监测测点")
	if !ok {
		return
	}
	damName := t50JntDamClip(req.DamName, 128)
	if damName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写水库大坝或堤防名称")
		return
	}
	if !t50JntDamDamGrades[req.DamGrade] {
		resp.Fail(c, http.StatusBadRequest, "坝型安全等级仅支持 grade1_safe / grade2_watch / grade3_limit")
		return
	}
	if !t50JntDamSensorTypes[req.SensorType] {
		resp.Fail(c, http.StatusBadRequest, "传感器类型仅支持 piezometer / displacement / seepage / crack")
		return
	}
	if req.NormalUpper <= 0 {
		resp.Fail(c, http.StatusBadRequest, "正常特征值上限须大于 0")
		return
	}
	if req.AlertUpper <= req.NormalUpper {
		resp.Fail(c, http.StatusBadRequest, "险情警戒上限必须严格大于正常特征值上限")
		return
	}
	unit := t50JntDamClip(req.Unit, 16)
	if unit == "" {
		unit = t50JntDamSensorDefaultUnit[req.SensorType]
	}
	code := t50JntDamClip(req.PointCode, 48)
	if code == "" {
		tag := "PT"
		switch req.SensorType {
		case "piezometer":
			tag = "PZ"
		case "displacement":
			tag = "DS"
		case "seepage":
			tag = "SP"
		case "crack":
			tag = "CR"
		}
		code = t50JntDamNextCode("DAM-" + tag)
	}
	pt := T50DamMonitorPoint{
		PointCode:    code,
		PlantID:      pid,
		DamName:      damName,
		DamGrade:     req.DamGrade,
		SectionStake: t50JntDamClip(req.SectionStake, 128),
		SensorType:   req.SensorType,
		Unit:         unit,
		NormalUpper:  t50JntDamRound2(req.NormalUpper),
		AlertUpper:   t50JntDamRound2(req.AlertUpper),
		SafetyStatus: "normal",
		Note:         t50JntDamClip(req.Note, 512),
	}
	if err := h.DB.Create(&pt).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "新建监测测点失败（测点编号可能重复）")
		return
	}
	pm := t50JntDamPlantMap(h.DB, []uint{pt.PlantID})
	pt.PlantName = pm[pt.PlantID]
	resp.OK(c, gin.H{"id": pt.ID, "point": pt})
}

type t50JntDamReadingReq struct {
	ReadingCode      string   `json:"readingCode"`
	SampleTime       string   `json:"sampleTime"`
	ReservoirLevelM  float64  `json:"reservoirLevelM"`
	FloodLimitLevelM float64  `json:"floodLimitLevelM"`
	MeasuredValue    *float64 `json:"measuredValue"`
	UpliftCoeff      *float64 `json:"upliftCoeff"`
	ObserverName     string   `json:"observerName"`
	Remark           string   `json:"remark"`
}

func (h *H) t50JntDamPointAddReading(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var req t50JntDamReadingReq
	if !t50JntDamBind(c, &req) {
		return
	}
	var pt T50DamMonitorPoint
	if err := h.DB.First(&pt, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该大坝监测测点")
		return
	}
	if !t50JntDamAllowPlant(c, sc, pt.PlantID, "大坝监测测点") {
		return
	}
	if req.MeasuredValue == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写实测读数数值")
		return
	}
	if req.ReservoirLevelM < 0 {
		resp.Fail(c, http.StatusBadRequest, "同期库水位/外河水位不能为负数")
		return
	}
	measured := t50JntDamRound2(*req.MeasuredValue)
	sampleTime := t50JntDamClip(req.SampleTime, 32)
	if sampleTime == "" {
		sampleTime = bizNow().Format("2006-01-02 15:04")
	}
	observer := t50JntDamClip(req.ObserverName, 64)
	if observer == "" {
		observer = t50JntDamActor(c)
	}
	rCode := t50JntDamClip(req.ReadingCode, 48)
	if rCode == "" {
		rCode = t50JntDamNextCode("RD")
	}

	grade := t50JntDamJudgeSafety(measured, pt.NormalUpper, pt.AlertUpper)
	uplift := t50JntDamCalcUpliftCoeff(pt.SensorType, measured, req.ReservoirLevelM, req.UpliftCoeff)
	overFlood := req.FloodLimitLevelM > 0 && req.ReservoirLevelM > req.FloodLimitLevelM

	var reading T50DamReading
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var prev T50DamReading
		deltaPrev := 0.0
		if tx.Where("point_id = ?", pt.ID).Order("sample_time desc, id desc").Limit(1).Find(&prev); prev.ID > 0 {
			deltaPrev = t50JntDamRound2(measured - prev.MeasuredValue)
		}
		reading = T50DamReading{
			ReadingCode:      rCode,
			PlantID:          pt.PlantID,
			PointID:          pt.ID,
			PointCode:        pt.PointCode,
			SampleTime:       sampleTime,
			ReservoirLevelM:  t50JntDamRound2(req.ReservoirLevelM),
			FloodLimitLevelM: t50JntDamRound2(req.FloodLimitLevelM),
			MeasuredValue:    measured,
			UpliftCoeff:      uplift,
			DeltaPrev:        deltaPrev,
			ReadingGrade:     grade,
			ObserverName:     observer,
			Remark:           t50JntDamClip(req.Remark, 512),
			OverFloodLimit:   overFlood,
		}
		if err := tx.Create(&reading).Error; err != nil {
			return err
		}
		pt.LatestValue = measured
		pt.LatestTime = sampleTime
		pt.SafetyStatus = grade
		if err := tx.Model(&pt).Updates(map[string]any{
			"latest_value":  pt.LatestValue,
			"latest_time":   pt.LatestTime,
			"safety_status": pt.SafetyStatus,
		}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "录入监测读数失败（读数编号可能重复）")
		return
	}

	triggerIncident := false
	reasons := []string{}
	if grade == "danger" {
		triggerIncident = true
		reasons = append(reasons, fmt.Sprintf("实测值 %.2f %s 达到/超过险情警戒上限 %.2f %s", measured, pt.Unit, pt.AlertUpper, pt.Unit))
	}
	if overFlood {
		triggerIncident = true
		reasons = append(reasons, fmt.Sprintf("同期库水位 %.2fm 超过汛限水位 %.2fm", req.ReservoirLevelM, req.FloodLimitLevelM))
	}

	resp.OK(c, gin.H{
		"reading":         reading,
		"point":           pt,
		"triggerIncident": triggerIncident,
		"triggerReasons":  reasons,
	})
}

// ---------------------------------------------------------------- 大坝/堤防险情多级联动接口

func (h *H) t50JntDamIncidentList(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&T50DamIncident{})
	var ok bool
	if q, ok = t50JntDamFilterPlant(c, sc, q, "大坝险情单"); !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("incidentStatus")); st != "" {
		q = q.Where("incident_status = ?", st)
	}
	if sev := strings.TrimSpace(c.Query("severity")); sev != "" {
		q = q.Where("severity_grade = ?", sev)
	}
	if it := strings.TrimSpace(c.Query("incidentType")); it != "" {
		q = q.Where("incident_type = ?", it)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("incident_code LIKE ? OR dam_name LIKE ? OR point_code LIKE ? OR work_order_code LIKE ?", like, like, like, like)
	}

	var total int64
	q.Count(&total)
	page, size, offset := t50JntDamPage(c)
	var list []T50DamIncident
	q.Order("id desc").Offset(offset).Limit(size).Find(&list)

	pids := make([]uint, 0, len(list))
	for _, inc := range list {
		pids = append(pids, inc.PlantID)
	}
	pm := t50JntDamPlantMap(h.DB, pids)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}

	resp.OK(c, gin.H{"list": list, "total": total, "page": page, "size": size})
}

type t50JntDamIncidentReq struct {
	PlantID         uint   `json:"plantId"`
	IncidentCode    string `json:"incidentCode"`
	DamName         string `json:"damName"`
	PointID         uint   `json:"pointId"`
	PointCode       string `json:"pointCode"`
	IncidentType    string `json:"incidentType"`
	Severity        string `json:"severity"`
	LimitRunMeasure string `json:"limitRunMeasure"`
	RescueTeam      string `json:"rescueTeam"`
	CommanderName   string `json:"commanderName"`
}

func (h *H) t50JntDamIncidentCreate(c *gin.Context) {
	sc := mw.Get(c)
	var req t50JntDamIncidentReq
	if !t50JntDamBind(c, &req) {
		return
	}
	pid, ok := t50JntDamPickPlant(c, sc, req.PlantID, "大坝险情单")
	if !ok {
		return
	}
	if req.PointID > 0 {
		var pt T50DamMonitorPoint
		if err := h.DB.First(&pt, req.PointID).Error; err == nil {
			if !t50JntDamAllowPlant(c, sc, pt.PlantID, "大坝监测测点") {
				return
			}
			pid = pt.PlantID
			if strings.TrimSpace(req.DamName) == "" {
				req.DamName = pt.DamName
			}
			if strings.TrimSpace(req.PointCode) == "" {
				req.PointCode = pt.PointCode
			}
		}
	}
	damName := t50JntDamClip(req.DamName, 128)
	if damName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写出险大坝或堤防名称")
		return
	}
	if !t50JntDamIncidentTypes[req.IncidentType] {
		resp.Fail(c, http.StatusBadRequest, "险情类型仅支持 uplift_high / seepage_muddy / crest_settle / flood_limit_exceed")
		return
	}
	sev := req.Severity
	if sev == "" {
		sev = "major"
	}
	if !t50JntDamSeverities[sev] {
		resp.Fail(c, http.StatusBadRequest, "险情等级仅支持 general / major / critical")
		return
	}
	code := t50JntDamClip(req.IncidentCode, 48)
	if code == "" {
		code = t50JntDamNextCode("DMI")
	}
	commander := t50JntDamClip(req.CommanderName, 64)
	if commander == "" {
		commander = t50JntDamActor(c)
	}
	inc := T50DamIncident{
		IncidentCode:    code,
		PlantID:         pid,
		DamName:         damName,
		PointID:         req.PointID,
		PointCode:       t50JntDamClip(req.PointCode, 48),
		IncidentType:    req.IncidentType,
		Severity:        sev,
		LimitRunMeasure: t50JntDamClip(req.LimitRunMeasure, 512),
		RescueTeam:      t50JntDamClip(req.RescueTeam, 128),
		CommanderName:   commander,
		IncidentStatus:  "reported",
	}
	if err := h.DB.Create(&inc).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "新建险情处置单失败（单号可能重复）")
		return
	}
	pm := t50JntDamPlantMap(h.DB, []uint{inc.PlantID})
	inc.PlantName = pm[inc.PlantID]
	resp.OK(c, gin.H{"id": inc.ID, "incident": inc})
}

type t50JntDamIncidentAdvanceReq struct {
	Action          string `json:"action"` // limit|rescue|close
	LimitRunMeasure string `json:"limitRunMeasure"`
	RescueTeam      string `json:"rescueTeam"`
	CommanderName   string `json:"commanderName"`
	CloseEvidence   string `json:"closeEvidence"`
	VerifierName    string `json:"verifierName"`
}

func (h *H) t50JntDamIncidentAdvance(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t50JntDamID(c)
	if !ok {
		return
	}
	var req t50JntDamIncidentAdvanceReq
	if !t50JntDamBind(c, &req) {
		return
	}
	var inc T50DamIncident
	if err := h.DB.First(&inc, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到该大坝险情单")
		return
	}
	if !t50JntDamAllowPlant(c, sc, inc.PlantID, "大坝险情单") {
		return
	}

	action := strings.TrimSpace(req.Action)
	var wo *model.WorkOrder

	switch action {
	case "limit":
		if inc.IncidentStatus != "reported" {
			resp.Fail(c, http.StatusBadRequest, "仅已上报(reported)状态的险情允许下达限运并联动防汛工单，严禁跳步")
			return
		}
		measure := t50JntDamClip(req.LimitRunMeasure, 512)
		if measure == "" {
			measure = inc.LimitRunMeasure
		}
		if measure == "" {
			resp.Fail(c, http.StatusBadRequest, "下达限运指令必须填写控制水位或泄洪压降措施")
			return
		}
		commander := t50JntDamClip(req.CommanderName, 64)
		if commander == "" {
			commander = inc.CommanderName
		}
		if commander == "" {
			commander = t50JntDamActor(c)
		}
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			due := bizNow().Add(12 * time.Hour)
			woCode := t50JntDamNextWoCode("DMI")
			createdWo := model.WorkOrder{
				Code:     woCode,
				PlantID:  inc.PlantID,
				OrgPath:  t50JntDamOrgPath(tx, inc.PlantID),
				Type:     "安全",
				Title:    t50JntDamClip(fmt.Sprintf("【大坝险情限运抢险】%s (%s)", inc.DamName, inc.IncidentCode), 240),
				Content:  t50JntDamClip(fmt.Sprintf("测点：%s；险情类型：%s；等级：%s；限运措施：%s", inc.PointCode, inc.IncidentType, inc.Severity, measure), 2000),
				Priority: 1,
				Status:   "pending",
				Assignee: commander,
				Creator:  t50JntDamActor(c),
				DueAt:    &due,
			}
			if err := tx.Create(&createdWo).Error; err != nil {
				return err
			}
			wo = &createdWo
			inc.LimitRunMeasure = measure
			inc.CommanderName = commander
			inc.WorkOrderID = createdWo.ID
			inc.WorkOrderCode = createdWo.Code
			inc.IncidentStatus = "limiting"
			return tx.Model(&inc).Updates(map[string]any{
				"limit_run_measure": inc.LimitRunMeasure,
				"commander_name":    inc.CommanderName,
				"work_order_id":     inc.WorkOrderID,
				"work_order_code":   inc.WorkOrderCode,
				"incident_status":   inc.IncidentStatus,
			}).Error
		})
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "限运指令联动创建防汛抢险工单失败")
			return
		}
	case "rescue":
		if inc.IncidentStatus != "limiting" {
			resp.Fail(c, http.StatusBadRequest, "须先下达限运令(limiting)后才允许推进抢险处置，严禁跳步")
			return
		}
		team := t50JntDamClip(req.RescueTeam, 128)
		if team == "" {
			team = inc.RescueTeam
		}
		if team == "" {
			resp.Fail(c, http.StatusBadRequest, "抢险处置须填写到场抢险队伍名称")
			return
		}
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			inc.RescueTeam = team
			inc.IncidentStatus = "rescued"
			if err := tx.Model(&inc).Updates(map[string]any{
				"rescue_team":     inc.RescueTeam,
				"incident_status": inc.IncidentStatus,
			}).Error; err != nil {
				return err
			}
			if inc.WorkOrderID > 0 {
				_ = tx.Model(&model.WorkOrder{}).Where("id = ?", inc.WorkOrderID).Update("status", "review").Error
			}
			return nil
		})
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "更新抢险处置状态失败")
			return
		}
	case "close":
		if inc.IncidentStatus != "rescued" {
			resp.Fail(c, http.StatusBadRequest, "险情须完成抢险处置(rescued)后才允许复核销号，严禁跳步")
			return
		}
		evidence := t50JntDamClip(req.CloseEvidence, 512)
		if evidence == "" {
			resp.Fail(c, http.StatusBadRequest, "险情销号必须填写复测消险佐证材料与结论")
			return
		}
		verifier := t50JntDamClip(req.VerifierName, 64)
		if verifier == "" {
			verifier = t50JntDamActor(c)
		}
		if strings.TrimSpace(inc.CommanderName) != "" && verifier == strings.TrimSpace(inc.CommanderName) {
			resp.Fail(c, http.StatusBadRequest, "险情销号必须由异人复核确认，复核人不得与抢险指挥人相同")
			return
		}
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			inc.CloseEvidence = evidence
			inc.VerifierName = verifier
			inc.IncidentStatus = "closed"
			if err := tx.Model(&inc).Updates(map[string]any{
				"close_evidence":  inc.CloseEvidence,
				"verifier_name":   inc.VerifierName,
				"incident_status": inc.IncidentStatus,
			}).Error; err != nil {
				return err
			}
			if inc.WorkOrderID > 0 {
				_ = tx.Model(&model.WorkOrder{}).Where("id = ?", inc.WorkOrderID).Update("status", "done").Error
			}
			return nil
		})
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "险情销号闭环失败")
			return
		}
	default:
		resp.Fail(c, http.StatusBadRequest, "不支持的险情流转动作，仅允许 limit / rescue / close")
		return
	}

	out := gin.H{"incident": inc}
	if wo != nil {
		out["workOrder"] = wo
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 丰满真实感幂等初始化（严格空库守卫）

// PolishT50JointDamDemoData 幂等写入暴雨联合调度推演与大坝安全监测真实感业务数据
func PolishT50JointDamDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil || len(plants) == 0 {
		return nil
	}
	if !db.Migrator().HasTable(&T50StormSimulation{}) ||
		!db.Migrator().HasTable(&T50JointDispatchCmd{}) ||
		!db.Migrator().HasTable(&T50DamMonitorPoint{}) ||
		!db.Migrator().HasTable(&T50DamReading{}) ||
		!db.Migrator().HasTable(&T50DamIncident{}) {
		return nil
	}

	pAt := func(idx int) uint {
		return plants[idx%len(plants)].ID
	}
	now := bizNow()
	tDay := func(offsetDays int, hhmm string) string {
		return now.AddDate(0, 0, offsetDays).Format("2006-01-02") + " " + hhmm
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 暴雨情景水力推演方案：6 场
		type simSpec struct {
			code       string
			plantIdx   int
			basin      string
			rp         int
			rainMm     float64
			durH       float64
			areaKm2    float64
			coeff      float64
			riverLvlM  float64
			storageWan float64
			pumpM3S    float64
			wwtpMax    float64
			status     string
			creator    string
		}
		simSpecs := []simSpec{
			{"STM-2026-50Y-01", 0, "姑苏古城厂网河片区", 50, 168.0, 6.0, 8.6, 0.76, 3.65, 18.5, 42.0, 7200, "reviewed", "周宏伟"},
			{"STM-2026-20Y-02", 1, "园区金鸡湖流域", 20, 132.0, 5.0, 11.2, 0.72, 3.25, 24.0, 56.0, 8500, "dispatched", "顾晓峰"},
			{"STM-2026-20Y-03", 2, "高新区狮山排涝片区", 20, 128.0, 6.0, 9.8, 0.70, 3.40, 20.0, 48.0, 6800, "dispatched", "林志强"},
			{"STM-2026-05Y-04", 0, "吴中太湖新城排水片区", 5, 88.0, 4.0, 7.4, 0.65, 3.10, 14.0, 36.0, 6000, "reviewed", "王慧敏"},
			{"STM-2026-01Y-05", 1, "相城阳澄西湖流域", 1, 52.0, 4.0, 6.2, 0.58, 2.85, 10.5, 28.0, 5400, "simulated", "陈建国"},
			{"STM-2026-50Y-06", 2, "姑苏古城护城河核心区", 50, 174.0, 5.0, 6.9, 0.79, 3.82, 16.0, 38.0, 6600, "simulated", "周宏伟"},
		}

		simIDMap := map[string]T50StormSimulation{}
		for _, sp := range simSpecs {
			var exist T50StormSimulation
			if tx.Where("sim_code = ?", sp.code).Limit(1).Find(&exist); exist.ID > 0 {
				simIDMap[sp.code] = exist
				continue
			}
			calc := t50JntDamRunHydraulic(sp.basin, sp.rp, sp.rainMm, sp.durH, sp.areaKm2, sp.coeff, sp.riverLvlM, sp.storageWan, sp.pumpM3S, sp.wwtpMax)
			sim := T50StormSimulation{
				SimCode:           sp.code,
				PlantID:           pAt(sp.plantIdx),
				BasinName:         sp.basin,
				ReturnPeriodYr:    sp.rp,
				RainfallMm:        sp.rainMm,
				DurationHours:     sp.durH,
				CatchmentKm2:      sp.areaKm2,
				RunoffCoeff:       sp.coeff,
				RiverLevelM:       sp.riverLvlM,
				StorageCapWanM3:   sp.storageWan,
				PumpCapM3S:        sp.pumpM3S,
				WwtpMaxShockM3H:   sp.wwtpMax,
				TotalRunoffWanM3:  calc.TotalRunoffWanM3,
				PeakInflowM3S:     calc.PeakInflowM3S,
				StorageFillPct:    calc.StorageFillPct,
				EstOverflowWanM3:  calc.EstOverflowWanM3,
				OverflowReducePct: calc.OverflowReducePct,
				WwtpShockLoadPct:  calc.WwtpShockLoadPct,
				EstDrainHours:     calc.EstDrainHours,
				HourlySeriesJson:  calc.HourlySeriesJson,
				ActionPlanJson:    calc.ActionPlanJson,
				SimStatus:         sp.status,
				CreatorName:       sp.creator,
			}
			if err := tx.Create(&sim).Error; err != nil {
				return err
			}
			simIDMap[sp.code] = sim
		}

		// 2. 厂/网/泵/闸协同调度指令：14 条
		type cmdSpec struct {
			code       string
			simCode    string
			targetType string
			targetName string
			instr      string
			planTime   string
			execName   string
			ackAt      string
			execAt     string
			predicted  float64
			measured   float64
			status     string
			note       string
		}
		cmdSpecs := []cmdSpec{
			{"JDC-202612-001", "STM-2026-50Y-01", "storage_tank", "姑苏古城核心调蓄池", "雨前3小时开启排空泵将调蓄池液位预腾空至 0.50m", "雨前 T-3h", "张明辉", tDay(-4, "16:10"), tDay(-4, "17:45"), 0.50, 0.53, "reviewed", "预腾空到位，实测与目标偏差 6%"},
			{"JDC-202612-002", "STM-2026-50Y-01", "sluice_gate", "护城河盘门节制闸", "趁退潮窗口预降内河水位至 3.30m 防外河顶托倒灌", "雨前 T-2h", "李建新", tDay(-4, "16:25"), tDay(-4, "18:30"), 3.30, 3.24, "reviewed", "水位预降效果理想，内河余量充足"},
			{"JDC-202612-003", "STM-2026-50Y-01", "pump_station", "姑苏西环排涝泵站", "洪峰期梯级开启 11 台强排泵维持目标抽排流量 42.0 m³/s", "雨峰 T+2h~T+6h", "王志远", tDay(-4, "19:00"), tDay(-4, "21:15"), 42.00, 40.30, "reviewed", "1#泵短时清污导致实际抽排略低"},
			{"JDC-202612-004", "STM-2026-50Y-01", "wwtp_inlet", "福星污水厂进水调节闸", "启动初雨分流调节控制入厂冲击负荷率 ≤ 125.0%", "雨中 T+1h~T+8h", "赵敏华", tDay(-4, "19:12"), tDay(-4, "22:00"), 125.00, 121.80, "reviewed", "生化系统稳定，未发生污泥流失"},

			{"JDC-202612-005", "STM-2026-20Y-02", "storage_tank", "金鸡湖西岸调蓄池", "雨前3小时预腾空液位至 0.50m 腾出 24 万m³库容", "雨前 T-3h", "顾晓峰", tDay(-2, "10:15"), tDay(-2, "11:50"), 0.50, 0.51, "reviewed", "调蓄池按计划腾空完毕"},
			{"JDC-202612-006", "STM-2026-20Y-02", "sluice_gate", "斜塘河口防洪节制闸", "雨前预降内河至 2.90m 并在外河高潮位前关闸", "雨前 T-2h", "陈伟强", tDay(-2, "10:30"), tDay(-2, "12:15"), 2.90, 0, "executed", ""},
			{"JDC-202612-007", "STM-2026-20Y-02", "pump_station", "金鸡湖东排涝泵站", "按液位联锁启动 14 台轴流泵强排入吴淞江", "雨峰 T+2h~T+6h", "孙凯旋", tDay(-2, "12:40"), "", 56.00, 0, "acked", ""},
			{"JDC-202612-008", "STM-2026-20Y-02", "wwtp_inlet", "园区第一污水厂调节井", "控制进水提升泵频率，确保负荷率不超 125.0%", "雨中 T+1h~T+8h", "", "", "", 125.00, 0, "issued", ""},

			{"JDC-202612-009", "STM-2026-20Y-03", "storage_tank", "狮山地下初雨调蓄池", "雨前启动潜污排空泵将池底水位降至 0.50m", "雨前 T-3h", "林志强", tDay(-1, "08:20"), tDay(-1, "09:40"), 0.50, 0, "executed", ""},
			{"JDC-202612-010", "STM-2026-20Y-03", "sluice_gate", "京杭运河狮山节制闸", "闸前预泄降至 3.05m 增强管网自由出流能力", "雨前 T-2h", "周永康", tDay(-1, "08:35"), "", 3.05, 0, "acked", ""},
			{"JDC-202612-011", "STM-2026-20Y-03", "pump_station", "狮山南排涝泵站", "雨峰时段保持 12 台泵联排目标流量 48.0 m³/s", "雨峰 T+2h~T+6h", "", "", "", 48.00, 0, "issued", ""},

			{"JDC-202612-012", "STM-2026-05Y-04", "storage_tank", "太湖新城北调蓄池", "雨前预腾空至 0.50m 备用", "雨前 T-3h", "王慧敏", tDay(-6, "14:00"), tDay(-6, "15:10"), 0.50, 0.49, "reviewed", "精准达标"},
			{"JDC-202612-013", "STM-2026-05Y-04", "pump_station", "吴中湾排涝泵站", "控制抽排流量 30.2 m³/s 保障低洼立交无积水", "雨峰 T+2h~T+5h", "陆海涛", tDay(-6, "15:20"), tDay(-6, "17:40"), 30.20, 29.40, "reviewed", "实测抽排流畅，退水及时"},
			{"JDC-202612-014", "STM-2026-05Y-04", "wwtp_inlet", "太湖新城污水厂进水泵房", "按雨量增幅平缓升频至 116.5% 负荷率", "雨中 T+1h~T+6h", "黄丽娟", tDay(-6, "15:30"), tDay(-6, "18:05"), 116.50, 114.20, "reviewed", "误差可控在 2% 以内"},
		}
		for _, cs := range cmdSpecs {
			sim, ok := simIDMap[cs.simCode]
			if !ok {
				continue
			}
			var cnt int64
			if err := tx.Model(&T50JointDispatchCmd{}).Where("cmd_code = ?", cs.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt > 0 {
				continue
			}
			errPct := 0.0
			if cs.status == "reviewed" {
				errPct = t50JntDamCalcErrorPct(cs.predicted, cs.measured)
			}
			cmd := T50JointDispatchCmd{
				CmdCode:      cs.code,
				PlantID:      sim.PlantID,
				SimID:        sim.ID,
				SimCode:      sim.SimCode,
				TargetType:   cs.targetType,
				TargetName:   cs.targetName,
				Instruction:  cs.instr,
				PlannedTime:  cs.planTime,
				ExecutorName: cs.execName,
				AckAt:        cs.ackAt,
				ExecutedAt:   cs.execAt,
				PredictedVal: cs.predicted,
				MeasuredVal:  cs.measured,
				ErrorPct:     errPct,
				CmdStatus:    cs.status,
				ReviewNote:   cs.note,
			}
			if err := tx.Create(&cmd).Error; err != nil {
				return err
			}
		}

		// 3. 水库大坝与骨干堤防工程安全监测测点：12 个
		type ptSpec struct {
			code    string
			pIdx    int
			dam     string
			grade   string
			stake   string
			sensor  string
			unit    string
			normUp  float64
			alertUp float64
			r1Val   float64
			r1Lvl   float64
			r2Val   float64
			r2Lvl   float64
			floodL  float64
			obs     string
			note    string
		}
		ptSpecs := []ptSpec{
			{"DAM-PZ-01", 0, "太湖大堤吴中段", "grade2_watch", "K0+350 迎水坡脚坝基", "piezometer", "kPa", 48.0, 62.0, 44.2, 3.32, 65.4, 3.92, 3.80, "周宏伟", "高水位期需加密观测坝基扬压力变化"},
			{"DAM-DS-02", 0, "太湖大堤吴中段", "grade2_watch", "K0+350 坝顶下游肩", "displacement", "mm", 12.0, 20.0, 8.6, 3.32, 13.8, 3.92, 3.80, "周宏伟", "重点核查汛期堤顶累计沉降趋势"},
			{"DAM-SP-03", 0, "太湖大堤吴中段", "grade2_watch", "K0+820 背水坡渗流集水廊", "seepage", "L/s", 6.5, 10.0, 4.9, 3.32, 6.1, 3.92, 3.80, "王慧敏", "出水清澈无细颗粒带出"},
			{"DAM-CR-04", 0, "太湖大堤吴中段", "grade2_watch", "K1+120 浆砌石护坡伸缩缝", "crack", "mm", 2.5, 4.5, 1.4, 3.32, 1.8, 3.92, 3.80, "王慧敏", "伸缩缝开合度随气温稳定波动"},

			{"DAM-PZ-05", 1, "阳澄西湖防洪闸坝", "grade1_safe", "0+180 闸室底板上游侧", "piezometer", "kPa", 40.0, 54.0, 29.8, 2.95, 34.5, 3.25, 3.55, "顾晓峰", "闸基防渗帷幕工作状态良好"},
			{"DAM-DS-06", 1, "阳澄西湖防洪闸坝", "grade1_safe", "0+210 交通桥北侧墩顶", "displacement", "mm", 10.0, 18.0, 4.2, 2.95, 5.1, 3.25, 3.55, "顾晓峰", "水平垂直位移处于一类坝优级范围"},
			{"DAM-SP-07", 1, "阳澄西湖防洪闸坝", "grade1_safe", "0+240 翼墙后测渗井", "seepage", "L/s", 4.5, 7.5, 2.3, 2.95, 2.9, 3.25, 3.55, "陈建国", "渗流量稳定且与湖水位相关性显著"},
			{"DAM-CR-08", 1, "阳澄西湖防洪闸坝", "grade1_safe", "0+195 闸墩胸墙混凝土缝", "crack", "mm", 2.0, 4.0, 0.9, 2.95, 1.1, 3.25, 3.55, "陈建国", "无渗水剥落迹象"},

			{"DAM-PZ-09", 2, "天池山水库大坝", "grade3_limit", "K0+120 均质土坝心墙底", "piezometer", "kPa", 52.0, 68.0, 55.6, 26.80, 71.2, 28.40, 27.60, "林志强", "三类病险坝汛期按限运水位管控"},
			{"DAM-DS-10", 2, "天池山水库大坝", "grade3_limit", "K0+120 最大坝高处坝顶", "displacement", "mm", 15.0, 25.0, 14.2, 26.80, 26.4, 28.40, 27.60, "林志强", "坝顶沉降超警戒上限须立即复核限运"},
			{"DAM-SP-11", 2, "天池山水库大坝", "grade3_limit", "K0+180 坝脚反滤排水棱体", "seepage", "L/s", 8.0, 12.5, 7.4, 26.80, 10.6, 28.40, 27.60, "周永康", "出现局部关注级渗流增长趋势"},
			{"DAM-CR-12", 2, "旺山应急备用水库", "grade2_watch", "K0+090 溢洪道左侧边墙", "crack", "mm", 3.0, 5.0, 2.1, 18.20, 3.4, 19.30, 19.80, "陆海涛", "边墙接缝轻微张开持续监测"},
		}

		ptIDMap := map[string]T50DamMonitorPoint{}
		for _, ps := range ptSpecs {
			var exist T50DamMonitorPoint
			if tx.Where("point_code = ?", ps.code).Limit(1).Find(&exist); exist.ID > 0 {
				ptIDMap[ps.code] = exist
				continue
			}
			latestGrade := t50JntDamJudgeSafety(ps.r2Val, ps.normUp, ps.alertUp)
			pt := T50DamMonitorPoint{
				PointCode:    ps.code,
				PlantID:      pAt(ps.pIdx),
				DamName:      ps.dam,
				DamGrade:     ps.grade,
				SectionStake: ps.stake,
				SensorType:   ps.sensor,
				Unit:         ps.unit,
				NormalUpper:  ps.normUp,
				AlertUpper:   ps.alertUp,
				LatestValue:  ps.r2Val,
				LatestTime:   tDay(-1, "09:00"),
				SafetyStatus: latestGrade,
				Note:         ps.note,
			}
			if err := tx.Create(&pt).Error; err != nil {
				return err
			}
			ptIDMap[ps.code] = pt
		}

		// 4. 历次实测读数：24 条（每个测点 2 条对比序列）
		for _, ps := range ptSpecs {
			pt, ok := ptIDMap[ps.code]
			if !ok {
				continue
			}
			r1Code := "RD-" + ps.code + "-01"
			r2Code := "RD-" + ps.code + "-02"
			var cnt1 int64
			tx.Model(&T50DamReading{}).Where("reading_code = ?", r1Code).Count(&cnt1)
			if cnt1 == 0 {
				r1 := T50DamReading{
					ReadingCode:      r1Code,
					PlantID:          pt.PlantID,
					PointID:          pt.ID,
					PointCode:        pt.PointCode,
					SampleTime:       tDay(-7, "08:30"),
					ReservoirLevelM:  ps.r1Lvl,
					FloodLimitLevelM: ps.floodL,
					MeasuredValue:    ps.r1Val,
					UpliftCoeff:      t50JntDamCalcUpliftCoeff(ps.sensor, ps.r1Val, ps.r1Lvl, nil),
					DeltaPrev:        0,
					ReadingGrade:     t50JntDamJudgeSafety(ps.r1Val, ps.normUp, ps.alertUp),
					ObserverName:     ps.obs,
					Remark:           "常规汛期加密巡测基线读数",
				}
				if err := tx.Create(&r1).Error; err != nil {
					return err
				}
			}
			var cnt2 int64
			tx.Model(&T50DamReading{}).Where("reading_code = ?", r2Code).Count(&cnt2)
			if cnt2 == 0 {
				r2 := T50DamReading{
					ReadingCode:      r2Code,
					PlantID:          pt.PlantID,
					PointID:          pt.ID,
					PointCode:        pt.PointCode,
					SampleTime:       tDay(-1, "09:00"),
					ReservoirLevelM:  ps.r2Lvl,
					FloodLimitLevelM: ps.floodL,
					MeasuredValue:    ps.r2Val,
					UpliftCoeff:      t50JntDamCalcUpliftCoeff(ps.sensor, ps.r2Val, ps.r2Lvl, nil),
					DeltaPrev:        t50JntDamRound2(ps.r2Val - ps.r1Val),
					ReadingGrade:     t50JntDamJudgeSafety(ps.r2Val, ps.normUp, ps.alertUp),
					ObserverName:     ps.obs,
					Remark:           "高水位对比观测读数",
				}
				if err := tx.Create(&r2).Error; err != nil {
					return err
				}
			}
		}

		// 5. 大坝/堤防监测异常与工程险情多级联动单：6 笔
		type incSpec struct {
			code      string
			ptCode    string
			incType   string
			severity  string
			measure   string
			team      string
			woCode    string
			commander string
			status    string
			evidence  string
			verifier  string
		}
		incSpecs := []incSpec{
			{"DMI-202612-001", "DAM-PZ-01", "uplift_high", "critical", "立即开启太湖大堤吴中段导流泄水闸降压至 3.65m 以下，暂停背水坡重车通行", "苏州水利应急抢险一队", "WO-DMI-261218-0001", "周宏伟", "limiting", "", ""},
			{"DMI-202612-002", "DAM-PZ-09", "flood_limit_exceed", "critical", "三类病险坝严格执行低水位限运，开启输水洞与溢洪闸预泄压降至 27.10m", "高新区防汛专业突击队", "WO-DMI-261217-0002", "林志强", "rescued", "", ""},
			{"DMI-202612-003", "DAM-DS-10", "crest_settle", "major", "在 K0+120 沉降异常断面设置加密观测标并实施坝顶限载管制", "高新区防汛专业突击队", "", "林志强", "reported", "", ""},
			{"DMI-202612-004", "DAM-SP-11", "seepage_muddy", "major", "背水坡反滤棱体加筑砂石反滤压重围井，严密观测渗流浑浊度", "苏州水利应急抢险二队", "WO-DMI-261214-0004", "周永康", "closed", "反滤压重处置后连续 48h 出水清澈，渗流量回落至 7.1 L/s 以下", "顾晓峰"},
			{"DMI-202612-005", "DAM-SP-03", "seepage_muddy", "general", "疏通渗流集水廊排水沟并复核测堰读数曲线", "吴中堤防管护班", "WO-DMI-261212-0005", "王慧敏", "closed", "复测渗流量 4.8 L/s 处于正常范围，无细砂流失迹象", "周宏伟"},
			{"DMI-202612-006", "DAM-CR-12", "crest_settle", "general", "对溢洪道左侧边墙伸缩缝增设测缝计与防雨密封条", "旺山水库管理所", "", "陆海涛", "reported", "", ""},
		}
		for _, is := range incSpecs {
			var cnt int64
			if err := tx.Model(&T50DamIncident{}).Where("incident_code = ?", is.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt > 0 {
				continue
			}
			pt := ptIDMap[is.ptCode]
			inc := T50DamIncident{
				IncidentCode:    is.code,
				PlantID:         pt.PlantID,
				DamName:         pt.DamName,
				PointID:         pt.ID,
				PointCode:       pt.PointCode,
				IncidentType:    is.incType,
				Severity:        is.severity,
				LimitRunMeasure: is.measure,
				RescueTeam:      is.team,
				WorkOrderCode:   is.woCode,
				CommanderName:   is.commander,
				IncidentStatus:  is.status,
				CloseEvidence:   is.evidence,
				VerifierName:    is.verifier,
			}
			if err := tx.Create(&inc).Error; err != nil {
				return err
			}
		}

		// 确保按 ID 排序稳定性，避免多余变量告警
		var allPts []T50DamMonitorPoint
		tx.Model(&T50DamMonitorPoint{}).Find(&allPts)
		sort.Slice(allPts, func(i, j int) bool { return allPts[i].ID < allPts[j].ID })

		return nil
	})
}
