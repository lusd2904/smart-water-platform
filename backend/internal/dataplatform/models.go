// Package dataplatform 提供智慧水务数据中台的真实 ODS→DWD→DWS→ADS 数仓模型、
// ELT 定时/手动计算引擎、SQL 质量规则执行器以及统一 ADS 读取层。
package dataplatform

import (
	"time"

	"gorm.io/gorm"
)

// DwdWqHour 进出水水质小时明细表（DWD 层）。
type DwdWqHour struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"uniqueIndex:idx_dwd_wq_hour,priority:1" json:"plantId"`
	Hour        string    `gorm:"size:16;uniqueIndex:idx_dwd_wq_hour,priority:2" json:"hour"`
	Day         string    `gorm:"size:10;index" json:"day"`
	CodIn       float64   `json:"codIn"`
	Nh3In       float64   `json:"nh3In"`
	TnIn        float64   `json:"tnIn"`
	TpIn        float64   `json:"tpIn"`
	CodOut      float64   `json:"codOut"`
	Nh3Out      float64   `json:"nh3Out"`
	TnOut       float64   `json:"tnOut"`
	TpOut       float64   `json:"tpOut"`
	DoAvg       float64   `json:"doAvg"`
	Mlss        float64   `json:"mlss"`
	SampleCount int       `json:"sampleCount"`
	Compliant   bool      `json:"compliant"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (DwdWqHour) TableName() string { return "dwd_wq_hour" }

// DwdEnergyHour 电耗药耗小时明细表（DWD 层）。
type DwdEnergyHour struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"uniqueIndex:idx_dwd_energy_hour,priority:1" json:"plantId"`
	Hour        string    `gorm:"size:16;uniqueIndex:idx_dwd_energy_hour,priority:2" json:"hour"`
	Day         string    `gorm:"size:10;index" json:"day"`
	Inflow      float64   `json:"inflow"`
	Power       float64   `json:"power"`
	Pac         float64   `json:"pac"`
	Carbon      float64   `json:"carbon"`
	Sludge      float64   `json:"sludge"`
	KwhPerKt    float64   `json:"kwhPerKt"`
	SampleCount int       `json:"sampleCount"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (DwdEnergyHour) TableName() string { return "dwd_energy_hour" }

// DwdAlarmEvent 告警事件日明细统计表（DWD 层）。
type DwdAlarmEvent struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	PlantID        uint      `gorm:"uniqueIndex:idx_dwd_alarm_event,priority:1" json:"plantId"`
	Day            string    `gorm:"size:10;uniqueIndex:idx_dwd_alarm_event,priority:2" json:"day"`
	TotalCount     int       `json:"totalCount"`
	OpenCount      int       `json:"openCount"`
	ClosedCount    int       `json:"closedCount"`
	AiCount        int       `json:"aiCount"`
	HighLevelCount int       `json:"highLevelCount"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (DwdAlarmEvent) TableName() string { return "dwd_alarm_event" }

// DwsWqDay 水质日汇总表（DWS 层）。
type DwsWqDay struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	PlantID       uint      `gorm:"uniqueIndex:idx_dws_wq_day,priority:1" json:"plantId"`
	Day           string    `gorm:"size:10;uniqueIndex:idx_dws_wq_day,priority:2" json:"day"`
	Month         string    `gorm:"size:7;index" json:"month"`
	CodInAvg      float64   `json:"codInAvg"`
	Nh3InAvg      float64   `json:"nh3InAvg"`
	CodOutAvg     float64   `json:"codOutAvg"`
	Nh3OutAvg     float64   `json:"nh3OutAvg"`
	TnOutAvg      float64   `json:"tnOutAvg"`
	TpOutAvg      float64   `json:"tpOutAvg"`
	CodRemovalPct float64   `json:"codRemovalPct"`
	CompliantRate float64   `json:"compliantRate"`
	HoursCount    int       `json:"hoursCount"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (DwsWqDay) TableName() string { return "dws_wq_day" }

// DwsEnergyDay 能耗药耗日汇总表（DWS 层）。
type DwsEnergyDay struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	PlantID         uint      `gorm:"uniqueIndex:idx_dws_energy_day,priority:1" json:"plantId"`
	Day             string    `gorm:"size:10;uniqueIndex:idx_dws_energy_day,priority:2" json:"day"`
	Month           string    `gorm:"size:7;index" json:"month"`
	InflowSum       float64   `json:"inflowSum"`
	PowerSum        float64   `json:"powerSum"`
	PacSum          float64   `json:"pacSum"`
	CarbonSum       float64   `json:"carbonSum"`
	SludgeSum       float64   `json:"sludgeSum"`
	KwhPerKt        float64   `json:"kwhPerKt"`
	CarbonEmissionT float64   `json:"carbonEmissionT"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (DwsEnergyDay) TableName() string { return "dws_energy_day" }

// DwsOpsDay 运营综合日汇总表（DWS 层）。
type DwsOpsDay struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	PlantID          uint      `gorm:"uniqueIndex:idx_dws_ops_day,priority:1" json:"plantId"`
	Day              string    `gorm:"size:10;uniqueIndex:idx_dws_ops_day,priority:2" json:"day"`
	Month            string    `gorm:"size:7;index" json:"month"`
	InflowSum        float64   `json:"inflowSum"`
	PowerSum         float64   `json:"powerSum"`
	CodOutAvg        float64   `json:"codOutAvg"`
	Nh3OutAvg        float64   `json:"nh3OutAvg"`
	TnOutAvg         float64   `json:"tnOutAvg"`
	TpOutAvg         float64   `json:"tpOutAvg"`
	CompliantRate    float64   `json:"compliantRate"`
	DeviceTotal      int       `json:"deviceTotal"`
	DeviceRunning    int       `json:"deviceRunning"`
	AlarmTotal       int       `json:"alarmTotal"`
	AlarmOpen        int       `json:"alarmOpen"`
	WorkOrderTotal   int       `json:"workOrderTotal"`
	WorkOrderPending int       `json:"workOrderPending"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

func (DwsOpsDay) TableName() string { return "dws_ops_day" }

// AdsCockpitKpi 驾驶舱指标宽表（ADS 层）。
type AdsCockpitKpi struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	PlantID           uint      `gorm:"uniqueIndex" json:"plantId"`
	PlantName         string    `gorm:"size:64" json:"plantName"`
	StatDay           string    `gorm:"size:10" json:"statDay"`
	Capacity          float64   `json:"capacity"`
	Inflow            float64   `json:"inflow"`
	Power             float64   `json:"power"`
	Pac               float64   `json:"pac"`
	Carbon            float64   `json:"carbon"`
	Sludge            float64   `json:"sludge"`
	KwhPerKt          float64   `json:"kwhPerKt"`
	CodOut            float64   `json:"codOut"`
	Nh3Out            float64   `json:"nh3Out"`
	TnOut             float64   `json:"tnOut"`
	TpOut             float64   `json:"tpOut"`
	CompliantRate     float64   `json:"compliantRate"`
	CarbonEmissionT   float64   `json:"carbonEmissionT"`
	UnitCostRef       float64   `json:"unitCostRef"`
	DeviceOnlineRate  float64   `json:"deviceOnlineRate"`
	DataQualityScore  float64   `json:"dataQualityScore"`
	OpenAlarms        int       `json:"openAlarms"`
	AiAlarms          int       `json:"aiAlarms"`
	PendingWorkOrders int       `json:"pendingWorkOrders"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (AdsCockpitKpi) TableName() string { return "ads_cockpit_kpi" }

// AdsGovReport 主管部门月度上报数据集（ADS 层）。
type AdsGovReport struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	PlantID              uint      `gorm:"uniqueIndex:idx_ads_gov_report,priority:1" json:"plantId"`
	Month                string    `gorm:"size:7;uniqueIndex:idx_ads_gov_report,priority:2" json:"month"`
	DaysCount            int       `json:"daysCount"`
	TotalInflowKt        float64   `json:"totalInflowKt"`
	TotalPowerMwh        float64   `json:"totalPowerMwh"`
	TotalSludgeT         float64   `json:"totalSludgeT"`
	TotalCarbonEmissionT float64   `json:"totalCarbonEmissionT"`
	AvgCodOut            float64   `json:"avgCodOut"`
	AvgNh3Out            float64   `json:"avgNh3Out"`
	AvgTnOut             float64   `json:"avgTnOut"`
	AvgTpOut             float64   `json:"avgTpOut"`
	ComplianceRate       float64   `json:"complianceRate"`
	QualityScore         float64   `json:"qualityScore"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

func (AdsGovReport) TableName() string { return "ads_gov_report" }

// AdsAssessScore 运维考核评分数据集（ADS 层）。
type AdsAssessScore struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	PlantID           uint      `gorm:"uniqueIndex:idx_ads_assess_score,priority:1" json:"plantId"`
	Day               string    `gorm:"size:10;uniqueIndex:idx_ads_assess_score,priority:2" json:"day"`
	CompletenessScore float64   `json:"completenessScore"`
	AccuracyScore     float64   `json:"accuracyScore"`
	TimelinessScore   float64   `json:"timelinessScore"`
	ConsistencyScore  float64   `json:"consistencyScore"`
	UniquenessScore   float64   `json:"uniquenessScore"`
	CompositeScore    float64   `json:"compositeScore"`
	ComplianceRate    float64   `json:"complianceRate"`
	DeviceRunRate     float64   `json:"deviceRunRate"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (AdsAssessScore) TableName() string { return "ads_assess_score" }

// DpEltRun 数据中台 ELT 执行流水表。
type DpEltRun struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	RunID          string     `gorm:"size:64;uniqueIndex" json:"runId"`
	TriggerMode    string     `gorm:"size:24" json:"triggerMode"`
	Status         string     `gorm:"size:24;index" json:"status"` // running|success|failed|skipped_lock
	LookbackDays   int        `json:"lookbackDays"`
	DwdRows        int        `json:"dwdRows"`
	DwsRows        int        `json:"dwsRows"`
	AdsRows        int        `json:"adsRows"`
	RulesEvaluated int        `json:"rulesEvaluated"`
	IssuesFound    int        `json:"issuesFound"`
	DurationMs     int64      `json:"durationMs"`
	ErrorMsg       string     `gorm:"size:512" json:"errorMsg"`
	StartedAt      time.Time  `gorm:"index" json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
}

func (DpEltRun) TableName() string { return "dp_elt_runs" }

// AllModels 返回本包管理的所有物理表模型（9 张数仓表 + 1 张 ELT 流水表）。
func AllModels() []any {
	return []any{
		&DwdWqHour{},
		&DwdEnergyHour{},
		&DwdAlarmEvent{},
		&DwsWqDay{},
		&DwsEnergyDay{},
		&DwsOpsDay{},
		&AdsCockpitKpi{},
		&AdsGovReport{},
		&AdsAssessScore{},
		&DpEltRun{},
	}
}

// AutoMigrate 自动迁移数据中台所有数仓物理表与执行流水表。
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(AllModels()...)
}

// ================= 既有表轻量映射（避免循环依赖 handler 包） =================

type dpAssetRow struct {
	ID        uint   `gorm:"primaryKey"`
	PlantID   uint   `gorm:"index"`
	Tbl       string `gorm:"column:tbl_name;size:64"`
	Fields    int
	Rows      int64
	SizeMB    float64   `gorm:"column:size_mb"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (dpAssetRow) TableName() string { return "dp_assets" }

type dpRuleRow struct {
	ID        uint   `gorm:"primaryKey"`
	Code      string `gorm:"size:32;uniqueIndex"`
	Name      string `gorm:"size:64"`
	Dimension string `gorm:"size:8"`
	Target    string `gorm:"size:64"`
	Expr      string `gorm:"size:255"`
	Level     int
	Enabled   bool
}

func (dpRuleRow) TableName() string { return "dp_quality_rules" }

type dpScoreRow struct {
	ID        uint   `gorm:"primaryKey"`
	PlantID   uint   `gorm:"index:idx_dp_score,priority:1"`
	Day       string `gorm:"size:10;index:idx_dp_score,priority:2"`
	Dimension string `gorm:"size:8"`
	Score     float64
}

func (dpScoreRow) TableName() string { return "dp_quality_scores" }

type dpIssueRow struct {
	ID        uint   `gorm:"primaryKey"`
	PlantID   uint   `gorm:"index"`
	RuleID    uint   `gorm:"index"`
	Code      string `gorm:"size:32;uniqueIndex"`
	Title     string `gorm:"size:255"`
	Dimension string `gorm:"size:8"`
	Asset     string `gorm:"size:128"`
	Level     int
	Count     int
	Status    string `gorm:"size:16;index"`
	Assignee  string `gorm:"size:32"`
	FoundAt   time.Time
	ClosedAt  *time.Time
}

func (dpIssueRow) TableName() string { return "dp_quality_issues" }

type dpMetricJobRow struct {
	ID         uint   `gorm:"primaryKey"`
	MetricCode string `gorm:"size:64;uniqueIndex"`
	LastRun    time.Time
	CostMs     float64
	Status     string `gorm:"size:16"`
}

func (dpMetricJobRow) TableName() string { return "dp_metric_jobs" }

type dpJobLogRow struct {
	ID      uint      `gorm:"primaryKey"`
	PlantID uint      `gorm:"index"`
	Name    string    `gorm:"size:128"`
	Kind    string    `gorm:"size:8"`
	StartAt time.Time `gorm:"index"`
	Seconds float64
	Rows    int64
	Status  string `gorm:"size:16;index"`
	Msg     string `gorm:"size:255"`
}

func (dpJobLogRow) TableName() string { return "dp_job_logs" }
