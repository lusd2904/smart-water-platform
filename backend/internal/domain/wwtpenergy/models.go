package wwtpenergy

import (
	"swplatform/internal/model"
	"time"
)

const (
	StageAeration      = "鼓风曝气"
	StageInflowLift    = "进水提升"
	StageSludgeDewater = "污泥脱水"
	StageDeepFilter    = "深度过滤"

	StatusUnitMonitoring = "运行监控"
	StatusUnitMaint      = "检修停运"

	StatusLogNormal      = "正常达标"
	StatusLogOverPending = "超耗待核"
	StatusLogReviewed    = "已复核归因"

	StatusPlanPending = "待双签"
	StatusPlanEnabled = "已启用"

	StatusLockPending   = "待双签锁定"
	StatusLockFinalized = "已定稿锁定"
)

// EnergyUnit 污水厂高耗能工艺单元台账。
type EnergyUnit struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	UnitCode      string  `gorm:"size:64;uniqueIndex" json:"unitCode"`
	UnitName      string  `gorm:"size:128" json:"unitName"`
	ProcessStage  string  `gorm:"size:24;index" json:"processStage"`
	BenchKwhPerM3 float64 `json:"benchKwhPerM3"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (EnergyUnit) TableName() string { return "t83_we_units" }

// UnitPowerLog 单元吨水电耗监测记录与红牌超耗归因复核台账。
type UnitPowerLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	UnitID         uint       `gorm:"index" json:"unitId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	PeriodMonth    string     `gorm:"size:7;index" json:"periodMonth"`
	TreatedM3      float64    `json:"treatedM3"`
	PowerKwh       float64    `json:"powerKwh"`
	UnitKwhPerM3   float64    `json:"unitKwhPerM3"`
	OverPct        float64    `json:"overPct"`
	OverAlert      bool       `json:"overAlert"`
	LoggedAt       *time.Time `json:"loggedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (UnitPowerLog) TableName() string { return "t83_we_logs" }

// PeakShiftPlan 低谷错峰曝气优化方案与双签审批台账。
type PeakShiftPlan struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	UnitID          uint       `gorm:"index" json:"unitId"`
	PlanNo          string     `gorm:"size:64;uniqueIndex" json:"planNo"`
	TargetSavePct   float64    `json:"targetSavePct"`
	DoLowerBoundMgL float64    `json:"doLowerBoundMgL"`
	StrategyDesc    string     `gorm:"type:text" json:"strategyDesc"`
	Proposer        string     `gorm:"size:64" json:"proposer"`
	ProposerUserID  uint       `gorm:"index" json:"proposerUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (PeakShiftPlan) TableName() string { return "t83_we_plans" }

// EnergyMonthLock 厂站月度能效定稿锁台账（兼作同厂同月并发锁协调行）。
type EnergyMonthLock struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t83_we_lock_pm,priority:1" json:"plantId"`
	PeriodMonth    string     `gorm:"size:7;uniqueIndex:ux_t83_we_lock_pm,priority:2" json:"periodMonth"`
	LockNo         string     `gorm:"size:64;uniqueIndex" json:"lockNo"`
	TotalTreatedM3 float64    `json:"totalTreatedM3"`
	TotalPowerKwh  float64    `json:"totalPowerKwh"`
	AvgKwhPerM3    float64    `json:"avgKwhPerM3"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	LockedAt       *time.Time `json:"lockedAt"`
}

func (EnergyMonthLock) TableName() string { return "t83_we_locks" }
