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
		); err != nil {
			fmt.Println("t48suprur automigrate:", err)
		}
		_ = PolishT48SupplyRuralDemoData(h.DB)
	}

	g := a.Group("/biz/t48-supply-rural", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "rural"))

	bizR(g, "GET", "/overview", "供水制水与农村供排运营总览", h.t48SupRurOverview)

	// 制水生产运行
	bizR(g, "GET", "/plant-logs", "查询制水厂生产运行日志", h.t48SupRurPlantLogList)
	bizR(g, "POST", "/plant-logs", "新增制水厂生产运行日志", h.t48SupRurPlantLogCreate)
	bizR(g, "POST", "/plant-logs/:id/confirm", "确认出厂制水生产台账", h.t48SupRurPlantLogConfirm)

	// 取水许可证与年配额
	bizR(g, "GET", "/intake-permits", "查询水源地取水许可证台账", h.t48SupRurPermitList)
	bizR(g, "POST", "/intake-permits", "新增水源地取水许可证", h.t48SupRurPermitCreate)
	bizR(g, "POST", "/intake-permits/:id/record-intake", "登记取水增量与配额核算", h.t48SupRurPermitRecordIntake)

	// GB 5749-2022 97项全分析与常规检测
	bizR(g, "GET", "/gb5749-reports", "查询GB5749水质检测报告", h.t48SupRurReportList)
	bizR(g, "POST", "/gb5749-reports", "录入GB5749水质检测报告", h.t48SupRurReportCreate)
	bizR(g, "POST", "/gb5749-reports/:id/review", "审核GB5749水质检测报告", h.t48SupRurReportReview)
	bizR(g, "POST", "/gb5749-reports/:id/publish", "公示发布GB5749水质报告", h.t48SupRurReportPublish)

	// 农村供排一站一档
	bizR(g, "GET", "/rural-stations", "查询农村供排一站一档", h.t48SupRurStationList)
	bizR(g, "POST", "/rural-stations", "新增农村供排站点档案", h.t48SupRurStationCreate)
	bizR(g, "PUT", "/rural-stations/:id", "更新农村供排站点档案", h.t48SupRurStationUpdate)

	// 农村水费收缴
	bizR(g, "GET", "/rural-fees", "查询农村供水水费收缴台账", h.t48SupRurFeeList)
	bizR(g, "POST", "/rural-fees", "新增农村供水水费收缴记录", h.t48SupRurFeeCreate)
	bizR(g, "POST", "/rural-fees/:id/record-collect", "登记农村水费收缴增量", h.t48SupRurFeeRecordCollect)

	// 季节性启停合规报备
	bizR(g, "GET", "/seasonal-stops", "查询农村污水季节性启停报备", h.t48SupRurStopList)
	bizR(g, "POST", "/seasonal-stops", "提交农村污水季节性启停报备", h.t48SupRurStopCreate)
	bizR(g, "POST", "/seasonal-stops/:id/approve", "批准季节性启停报备", h.t48SupRurStopApprove)
	bizR(g, "POST", "/seasonal-stops/:id/reject", "驳回季节性启停报备", h.t48SupRurStopReject)
	bizR(g, "POST", "/seasonal-stops/:id/activate", "启用季节性停运并联动站点", h.t48SupRurStopActivate)
	bizR(g, "POST", "/seasonal-stops/:id/resume", "恢复运行并联动站点状态", h.t48SupRurStopResume)
}

// ---------------------------------------------------------------- 总览

func (h *H) t48SupRurOverview(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{
			"totalTreatedWanM3":   0,
			"avgSelfUseRatePct":   nil,
			"plantQualityPassPct": nil,
			"gb5749PassRatePct":   nil,
			"gb5749ReportCount":   0,
			"intakeQuotaUsagePct": nil,
			"overQuotaCount":      0,
			"ruralStationCount":   0,
			"ruralOnlineRatePct":  nil,
			"avgMeterRatePct":     nil,
			"avgFeeCollectPct":    nil,
			"seasonalStopActive":  0,
			"seasonalPending":     0,
			"plantLogSeries":      []gin.H{},
			"intakeQuotaSeries":   []gin.H{},
			"townStatusSeries":    []gin.H{},
			"villageFeeSeries":    []gin.H{},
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

	resp.OK(c, gin.H{
		"totalTreatedWanM3":   t48SupRurRound2(totalTreated),
		"avgSelfUseRatePct":   avgSelfUse,
		"plantQualityPassPct": plantQualPct,
		"plantLogCount":       len(logs),
		"gb5749PassRatePct":   gbPassPct,
		"gb5749ReportCount":   len(reports),
		"gb5749Full97Count":   full97Count,
		"intakeQuotaUsagePct": quotaPct,
		"intakePermitCount":   len(permits),
		"overQuotaCount":      overQuotaCnt,
		"ruralStationCount":   len(stations),
		"ruralOnlineRatePct":  ruralOnlinePct,
		"avgMeterRatePct":     avgMeterPct,
		"avgFeeCollectPct":    avgFeePct,
		"seasonalStopActive":  activeStops,
		"seasonalPending":     pendingStops,
		"plantLogSeries":      plantLogSeries,
		"intakeQuotaSeries":   intakeSeries,
		"townStatusSeries":    townSeries,
		"villageFeeSeries":    villageSeries,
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
	); err != nil {
		return err
	}

	pAt := func(idx int) model.Plant { return plants[idx%len(plants)] }
	now := bizNow()
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	todayStr := now.Format("2006-01-02")
	yestStr := now.AddDate(0, 0, -1).Format("2006-01-02")
	approvedAt := now.Add(-72 * time.Hour)
	reviewedAt := now.Add(-36 * time.Hour)
	publishedAt := now.Add(-12 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 制水厂生产运行日志
		logSeeds := []T48SupplyPlantLog{
			{
				LogCode:           "SP-202612-BYW",
				PlantID:           pAt(0).ID,
				WaterworksName:    "白洋湾水厂",
				LogDate:           todayStr,
				DesignCapWanM3D:   40.0,
				RawWaterWanM3:     34.80,
				TreatedWanM3:      33.76,
				SelfUseRatePct:    2.99,
				RawTurbidityNtu:   8.4,
				OutTurbidityNtu:   0.12,
				OutResidualCl:     0.62,
				PipeEndCl:         0.28,
				OutPressureMpa:    0.34,
				PowerKwhKm3:       248.5,
				PacDosageMgL:      14.2,
				ChlorineDosageMgL: 1.85,
				QualityPass:       true,
				Status:            "confirmed",
				OperatorName:      "顾建华",
				ConfirmedBy:       "陆建平",
				ConfirmedAt:       &approvedAt,
				Note:              "太湖金墅港原水藻类稳定，炭砂滤池反冲洗周期正常。",
			},
			{
				LogCode:           "SP-202612-XJ",
				PlantID:           pAt(1).ID,
				WaterworksName:    "胥江水厂",
				LogDate:           todayStr,
				DesignCapWanM3D:   30.0,
				RawWaterWanM3:     26.40,
				TreatedWanM3:      25.56,
				SelfUseRatePct:    3.18,
				RawTurbidityNtu:   9.1,
				OutTurbidityNtu:   0.14,
				OutResidualCl:     0.58,
				PipeEndCl:         0.24,
				OutPressureMpa:    0.33,
				PowerKwhKm3:       256.2,
				PacDosageMgL:      15.6,
				ChlorineDosageMgL: 1.92,
				QualityPass:       true,
				Status:            "confirmed",
				OperatorName:      "周雪芳",
				ConfirmedBy:       "陆建平",
				ConfirmedAt:       &approvedAt,
				Note:              "臭氧活性炭深度处理单元运行平稳，出厂水浊度优于内控线。",
			},
			{
				LogCode:           "SP-202612-XC",
				PlantID:           pAt(2).ID,
				WaterworksName:    "相城水厂",
				LogDate:           yestStr,
				DesignCapWanM3D:   25.0,
				RawWaterWanM3:     22.10,
				TreatedWanM3:      21.28,
				SelfUseRatePct:    3.71,
				RawTurbidityNtu:   11.6,
				OutTurbidityNtu:   0.17,
				OutResidualCl:     0.66,
				PipeEndCl:         0.31,
				OutPressureMpa:    0.35,
				PowerKwhKm3:       269.8,
				PacDosageMgL:      16.8,
				ChlorineDosageMgL: 2.05,
				QualityPass:       true,
				Status:            "confirmed",
				OperatorName:      "制水运行二班",
				ConfirmedBy:       "孙志强",
				ConfirmedAt:       &reviewedAt,
				Note:              "阳澄湖原水低温期PAC微调增投1.2 mg/L，沉淀效果良好。",
			},
			{
				LogCode:           "SP-202612-WJ",
				PlantID:           pAt(3).ID,
				WaterworksName:    "吴江水厂",
				LogDate:           todayStr,
				DesignCapWanM3D:   20.0,
				RawWaterWanM3:     18.50,
				TreatedWanM3:      17.64,
				SelfUseRatePct:    4.65,
				RawTurbidityNtu:   16.8,
				OutTurbidityNtu:   0.26,
				OutResidualCl:     0.54,
				PipeEndCl:         0.19,
				OutPressureMpa:    0.32,
				PowerKwhKm3:       282.4,
				PacDosageMgL:      19.5,
				ChlorineDosageMgL: 2.18,
				QualityPass:       true,
				Status:            "draft",
				OperatorName:      "钱敏",
				Note:              "大风扰动致原水浊度短时抬升，待晚班复核后确认出厂。",
			},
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

		// 2. 水源地取水许可证
		permitSeeds := []T48WaterIntakePermit{
			{
				PermitCode:        "WL-SZ-2026-001",
				PlantID:           pAt(0).ID,
				WaterworksName:    "白洋湾水厂",
				SourceName:        "太湖金墅港水源地",
				SourceType:        "lake",
				WaterQualityGrade: "II",
				AnnualQuotaWanM3:  13500.0,
				UsedYtdWanM3:      11820.0,
				UsagePct:          87.56,
				TaxRateYuanM3:     0.20,
				ValidFrom:         "2024-01-01",
				ValidUntil:        "2028-12-31",
				ApprovingOrg:      "江苏省水利厅",
				Status:            "valid",
				Note:              "太湖主水源地，年度取水量可控，双备用水源切换通道定期演练。",
			},
			{
				PermitCode:        "WL-SZ-2026-002",
				PlantID:           pAt(1).ID,
				WaterworksName:    "胥江水厂",
				SourceName:        "太湖渔洋山水源地",
				SourceType:        "lake",
				WaterQualityGrade: "II",
				AnnualQuotaWanM3:  10200.0,
				UsedYtdWanM3:      9486.0,
				UsagePct:          93.00,
				TaxRateYuanM3:     0.20,
				ValidFrom:         "2022-03-01",
				ValidUntil:        now.AddDate(0, 0, 52).Format("2006-01-02"),
				ApprovingOrg:      "江苏省水利厅",
				Status:            "expiring",
				Note:              "许可证距期满不足60日，已向水利部门报送延续取水评估报告。",
			},
			{
				PermitCode:        "WL-SZ-2026-003",
				PlantID:           pAt(2).ID,
				WaterworksName:    "相城水厂",
				SourceName:        "阳澄湖西湖水源地",
				SourceType:        "lake",
				WaterQualityGrade: "III",
				AnnualQuotaWanM3:  8600.0,
				UsedYtdWanM3:      8815.0,
				UsagePct:          102.50,
				TaxRateYuanM3:     0.20,
				ValidFrom:         "2023-06-01",
				ValidUntil:        "2028-05-31",
				ApprovingOrg:      "苏州市水务局",
				Status:            "over_quota",
				Note:              "夏季持续高温叠加产业园补水负荷增长致超配额2.5%，已提交年度调增备案。",
			},
			{
				PermitCode:        "WL-SZ-2026-004",
				PlantID:           pAt(3).ID,
				WaterworksName:    "吴江水厂",
				SourceName:        "长江常熟段备用取水口",
				SourceType:        "river",
				WaterQualityGrade: "II",
				AnnualQuotaWanM3:  6800.0,
				UsedYtdWanM3:      5236.0,
				UsagePct:          77.00,
				TaxRateYuanM3:     0.18,
				ValidFrom:         "2024-05-01",
				ValidUntil:        "2029-04-30",
				ApprovingOrg:      "江苏省水利厅",
				Status:            "valid",
				Note:              "长江应急互联管线正常运行，取水计量在线直传省水资源平台。",
			},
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

		// 3. GB 5749-2022 97项全分析与常规水质报告
		metrics97 := `{"浊度_NTU":"0.12 (限值≤1.0)","游离氯_mgL":"0.62 (限值0.3~2.0)","菌落总数_CFUmL":"未检出 (限值≤100)","总大肠菌群":"未检出","高锰酸盐指数CODMn_mgL":"1.42 (限值≤3.0)","三氯甲烷_mgL":"0.008 (限值≤0.06)","氨氮_mgL":"0.04 (限值≤0.5)","2-甲基异莰醇_ngL":"3.1 (参考≤10)"}`
		metrics43 := `{"浊度_NTU":"0.14 (限值≤1.0)","游离氯_mgL":"0.58 (限值0.3~2.0)","菌落总数_CFUmL":"未检出","总大肠菌群":"未检出","pH":"7.42 (限值6.5~8.5)","耗氧量_mgL":"1.58 (限值≤3.0)","铝_mgL":"0.06 (限值≤0.2)"}`
		metricsEnd := `{"浊度_NTU":"0.31 (限值≤1.0)","游离氯_mgL":"0.18 (限值≥0.05)","总大肠菌群":"未检出","铁_mgL":"0.04 (限值≤0.3)","臭和味":"无异臭异味"}`

		reportSeeds := []T48Gb5749FullReport{
			{
				ReportCode:      "QA-GB5749-2026H2-01",
				PlantID:         pAt(0).ID,
				WaterworksName:  "白洋湾水厂",
				SamplePoint:     "出厂水",
				ReportType:      "full_97",
				StandardVersion: t48SupRurStandardVersion,
				SampleDate:      prevMonth + "-18",
				LabName:         "国家城市供水水质监测网苏州监测站",
				CmaCertNo:       "202410088231",
				TotalItems:      97,
				PassedItems:     97,
				PassRatePct:     100.0,
				FailedSummary:   "全部合格",
				KeyMetricsJson:  metrics97,
				Status:          "published",
				TesterName:      "周雪芳",
				ReviewerName:    "陆建平",
				ReviewedAt:      &reviewedAt,
				PublishedAt:     &publishedAt,
				RectifyNote:     "43项常规指标与54项扩展指标全部达标，准予面向公众公示。",
			},
			{
				ReportCode:      "QA-GB5749-2026H2-02",
				PlantID:         pAt(2).ID,
				WaterworksName:  "相城水厂",
				SamplePoint:     "出厂水",
				ReportType:      "routine_43",
				StandardVersion: t48SupRurStandardVersion,
				SampleDate:      curMonth + "-08",
				LabName:         "国家城市供水水质监测网苏州监测站",
				CmaCertNo:       "202410088231",
				TotalItems:      43,
				PassedItems:     43,
				PassRatePct:     100.0,
				FailedSummary:   "全部合格",
				KeyMetricsJson:  metrics43,
				Status:          "reviewed",
				TesterName:      "钱敏",
				ReviewerName:    "孙志强",
				ReviewedAt:      &reviewedAt,
				RectifyNote:     "月度43项常规指标全合格，待门户排期公示。",
			},
			{
				ReportCode:      "QA-GB5749-2026H2-03",
				PlantID:         pAt(1).ID,
				WaterworksName:  "胥江水厂",
				SamplePoint:     "管网末梢水",
				ReportType:      "daily_9",
				StandardVersion: t48SupRurStandardVersion,
				SampleDate:      yestStr,
				LabName:         "苏州水务集团水质中心实验室",
				CmaCertNo:       "202510094127",
				TotalItems:      9,
				PassedItems:     9,
				PassRatePct:     100.0,
				FailedSummary:   "全部合格",
				KeyMetricsJson:  metricsEnd,
				Status:          "draft",
				TesterName:      "顾建华",
			},
		}
		for _, item := range reportSeeds {
			var cnt int64
			if err := tx.Model(&T48Gb5749FullReport{}).Where("report_code = ?", item.ReportCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 4. 农村供排一站一档
		stationSeeds := []T48RuralStationProfile{
			{
				StationCode:       "RF-WZ-001",
				PlantID:           pAt(0).ID,
				TownName:          "东山镇",
				VillageName:       "陆巷村",
				StationName:       "东山陆巷农村供水加压站",
				StationCategory:   "rural_supply",
				DesignCapM3D:      1200.0,
				ProcessType:       "一体化净水+紫外消毒",
				HouseholdsCovered: 620,
				PopulationCovered: 2180,
				PowerOnline:       true,
				FlowOnline:        true,
				RunStatus:         "running",
				PatrolCycleDays:   7,
				LastPatrolDate:    yestStr,
				MaintainerName:    "农村运维吴中站",
				MaintainerPhone:   "13812604101",
				Note:              "管网末端余氯与压力在线回传正常。",
			},
			{
				StationCode:       "RF-WZ-002",
				PlantID:           pAt(0).ID,
				TownName:          "金庭镇",
				VillageName:       "明月湾村",
				StationName:       "金庭明月湾农污处理站",
				StationCategory:   "rural_sewage",
				DesignCapM3D:      180.0,
				ProcessType:       "A2O+人工湿地",
				HouseholdsCovered: 245,
				PopulationCovered: 780,
				PowerOnline:       true,
				FlowOnline:        true,
				RunStatus:         "running",
				PatrolCycleDays:   7,
				LastPatrolDate:    todayStr,
				MaintainerName:    "农村运维吴中站",
				MaintainerPhone:   "13812604102",
				Note:              "尾水达苏州农村生活污水一级A标准排放。",
			},
			{
				StationCode:       "RF-XC-001",
				PlantID:           pAt(2).ID,
				TownName:          "望亭镇",
				VillageName:       "迎湖村",
				StationName:       "望亭迎湖村农污微动力站",
				StationCategory:   "rural_sewage",
				DesignCapM3D:      80.0,
				ProcessType:       "MBR一体化",
				HouseholdsCovered: 138,
				PopulationCovered: 410,
				PowerOnline:       true,
				FlowOnline:        false,
				RunStatus:         "seasonal_stop",
				PatrolCycleDays:   14,
				LastPatrolDate:    prevMonth + "-26",
				MaintainerName:    "孙志强",
				MaintainerPhone:   "13913521108",
				Note:              "冬季农闲进水量极低，已按合规报备启动季节性停运保护。",
			},
			{
				StationCode:       "RF-XC-002",
				PlantID:           pAt(2).ID,
				TownName:          "望亭镇",
				VillageName:       "项路村",
				StationName:       "望亭项路农村供水调蓄站",
				StationCategory:   "rural_supply",
				DesignCapM3D:      850.0,
				ProcessType:       "一体化净水+次氯酸钠消毒",
				HouseholdsCovered: 480,
				PopulationCovered: 1620,
				PowerOnline:       true,
				FlowOnline:        true,
				RunStatus:         "running",
				PatrolCycleDays:   7,
				LastPatrolDate:    yestStr,
				MaintainerName:    "顾建华",
				MaintainerPhone:   "13913521109",
				Note:              "装表改造已完成，远传水表日抄读率99.2%。",
			},
			{
				StationCode:       "RF-ZJG-001",
				PlantID:           pAt(1).ID,
				TownName:          "沙家浜镇",
				VillageName:       "唐市村",
				StationName:       "沙家浜唐市农污生物转盘站",
				StationCategory:   "rural_sewage",
				DesignCapM3D:      120.0,
				ProcessType:       "生物转盘",
				HouseholdsCovered: 196,
				PopulationCovered: 630,
				PowerOnline:       true,
				FlowOnline:        true,
				RunStatus:         "maint",
				PatrolCycleDays:   7,
				LastPatrolDate:    yestStr,
				MaintainerName:    "钱敏",
				MaintainerPhone:   "13771880215",
				Note:              "年度盘片轴承油脂更换检修，预计明日恢复连续运行。",
			},
		}
		for _, item := range stationSeeds {
			var cnt int64
			if err := tx.Model(&T48RuralStationProfile{}).Where("station_code = ?", item.StationCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 5. 农村水费收缴台账
		feeSeeds := []T48RuralFeeCollection{
			{
				CollectionCode:    "RS-202611-001",
				PlantID:           pAt(0).ID,
				StationCode:       "RF-WZ-001",
				TownName:          "东山镇",
				VillageName:       "陆巷村",
				Period:            prevMonth,
				TotalHouseholds:   620,
				MeteredHouseholds: 614,
				MeterRatePct:      99.03,
				ReceivableYuan:    38400.0,
				CollectedYuan:     37248.0,
				CollectionRatePct: 97.00,
				SubsidyYuan:       6500.0,
				CollectorName:     "周雪芳",
				Status:            "collecting",
				Note:              "剩余6户常年在外务工，已发送微信抄表账单催缴。",
			},
			{
				CollectionCode:    "RS-202611-002",
				PlantID:           pAt(2).ID,
				StationCode:       "RF-XC-002",
				TownName:          "望亭镇",
				VillageName:       "项路村",
				Period:            prevMonth,
				TotalHouseholds:   480,
				MeteredHouseholds: 480,
				MeterRatePct:      100.0,
				ReceivableYuan:    29500.0,
				CollectedYuan:     29500.0,
				CollectionRatePct: 100.0,
				SubsidyYuan:       4800.0,
				CollectorName:     "顾建华",
				Status:            "verified",
				Note:              "全村实现智能水表一户一表全覆盖，当月水费全部结清。",
			},
			{
				CollectionCode:    "RS-202611-003",
				PlantID:           pAt(1).ID,
				StationCode:       "RF-WZ-002",
				TownName:          "金庭镇",
				VillageName:       "明月湾村",
				Period:            curMonth,
				TotalHouseholds:   245,
				MeteredHouseholds: 228,
				MeterRatePct:      93.06,
				ReceivableYuan:    16200.0,
				CollectedYuan:     14094.0,
				CollectionRatePct: 87.00,
				SubsidyYuan:       5200.0,
				CollectorName:     "钱敏",
				Status:            "collecting",
				Note:              "村集体旅游民宿淡季集中缴费办理中。",
			},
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

		// 6. 农村污水季节性启停报备
		stopSeeds := []T48RuralSeasonalStop{
			{
				ReportCode:        "SS-2026W-001",
				PlantID:           pAt(2).ID,
				StationCode:       "RF-XC-001",
				StationName:       "望亭迎湖村农污微动力站",
				ActionType:        "seasonal_stop",
				ReasonCategory:    "winter_low_temp",
				ReasonDetail:      "冬季气温低于0℃且农闲人口回流减少，近7日实测日均进水仅2.8 m³（不足设计规模4%），申请低温季节性停运。",
				PlannedStartDate:  prevMonth + "-25",
				PlannedEndDate:    now.AddDate(0, 2, 15).Format("2006-01-02"),
				MinInflowM3D:      2.8,
				EnvBackupMeasures: "开启调节池密闭暂存，每7日由吴中环卫吸污车清掏转运至望亭镇污水处理厂集中处理，留存转运联单。",
				ApplicantName:     "顾建华",
				ApproverName:      "陆建平",
				Status:            "active_stop",
				ReviewNote:        "核查进水量与清掏协议合规，准予报备停运并按周上传转运台账。",
				ApprovedAt:        &approvedAt,
			},
			{
				ReportCode:        "SS-2026W-002",
				PlantID:           pAt(1).ID,
				StationCode:       "RF-ZJG-001",
				StationName:       "沙家浜唐市农污生物转盘站",
				ActionType:        "seasonal_stop",
				ReasonCategory:    "pipeline_upgrade",
				ReasonDetail:      "村主干支管雨污分流改造衔接期间需短时截流停运，避免施工泥浆冲入生物转盘反应区。",
				PlannedStartDate:  now.AddDate(0, 0, 2).Format("2006-01-02"),
				PlannedEndDate:    now.AddDate(0, 0, 18).Format("2006-01-02"),
				MinInflowM3D:      6.4,
				EnvBackupMeasures: "施工围堰上游布设临时潜水泵引流至应急储罐，每日早晚两次槽车拉运至镇区污水厂处置。",
				ApplicantName:     "钱敏",
				Status:            "submitted",
			},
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

		return nil
	})
}
