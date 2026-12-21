package boosterops

import (
	"swplatform/internal/model"
	"time"
)

// BoosterRoom 二次供水加压泵房台账
type BoosterRoom struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	RoomCode          string     `gorm:"size:64;uniqueIndex" json:"roomCode"`
	RoomName          string     `gorm:"size:128" json:"roomName"`
	BoostMode         string     `gorm:"size:32;index" json:"boostMode"`
	BenchmarkKwh      float64    `json:"benchmarkKwh"`
	DesignPressureMpa float64    `json:"designPressureMpa"`
	BackflowDueAt     *time.Time `json:"backflowDueAt"`
	Status            string     `gorm:"size:24;index" json:"status"`
}

func (BoosterRoom) TableName() string { return "t77_bp_rooms" }

// BoosterEnergyLog 加压泵房单位能耗对标核算记录
type BoosterEnergyLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	RoomID         uint       `gorm:"index" json:"roomId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	SupplyM3       float64    `json:"supplyM3"`
	PowerKwh       float64    `json:"powerKwh"`
	LiftMpa        float64    `json:"liftMpa"`
	UnitKwh        float64    `json:"unitKwh"`
	OverBenchmark  bool       `json:"overBenchmark"`
	RecordedAt     *time.Time `json:"recordedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `json:"operatorUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (BoosterEnergyLog) TableName() string { return "t77_bp_energy_logs" }

// BackflowTest 倒流防止器年检与锁停解锁记录
type BackflowTest struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	RoomID           uint       `gorm:"index" json:"roomId"`
	TestNo           string     `gorm:"size:64;uniqueIndex" json:"testNo"`
	CheckPressureMpa float64    `json:"checkPressureMpa"`
	Passed           bool       `json:"passed"`
	TestedAt         *time.Time `json:"testedAt"`
	Inspector        string     `gorm:"size:64" json:"inspector"`
	InspectorUserID  uint       `json:"inspectorUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `json:"reviewerUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ReviewedAt       *time.Time `json:"reviewedAt"`
}

func (BackflowTest) TableName() string { return "t77_bp_backflow_tests" }

// FreqSavePlan 错峰变频节能方案
type FreqSavePlan struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	RoomID            uint       `gorm:"index" json:"roomId"`
	PlanNo            string     `gorm:"size:64;uniqueIndex" json:"planNo"`
	PeakStart         string     `gorm:"size:16" json:"peakStart"`
	PeakEnd           string     `gorm:"size:16" json:"peakEnd"`
	TargetPressureMpa float64    `json:"targetPressureMpa"`
	ExpectedSavePct   float64    `json:"expectedSavePct"`
	Proposer          string     `gorm:"size:64" json:"proposer"`
	ProposerUserID    uint       `json:"proposerUserId"`
	Approver          string     `gorm:"size:64" json:"approver"`
	ApproverUserID    uint       `json:"approverUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	ApprovedAt        *time.Time `json:"approvedAt"`
}

func (FreqSavePlan) TableName() string { return "t77_bp_freq_plans" }
