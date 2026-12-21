package carbonchem

import (
	"swplatform/internal/model"
	"time"
)

const (
	ChemTypeSodiumAcetate = "乙酸钠"
	ChemTypeGlucose       = "葡萄糖"
	ChemTypePAC           = "PAC"
	ChemTypePFS           = "聚合硫酸铁"

	StatusBatchQualified = "合格在库"
	StatusBatchRejected  = "拒收锁批"
	StatusBatchDepleted  = "耗尽"

	StatusDosageNormal        = "正常"
	StatusDosagePendingReview = "超耗待复核"
	StatusDosageReviewed      = "已复核归因"

	StatusBenchmarkActive   = "生效中"
	StatusBenchmarkDisabled = "停用"

	StatusAuditDraft  = "待定稿"
	StatusAuditLocked = "已锁定"
)

// ChemBatch 外加碳源与除磷药剂到厂批次化验台账。
type ChemBatch struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	BatchNo         string     `gorm:"size:64;uniqueIndex" json:"batchNo"`
	ChemType        string     `gorm:"size:24;index" json:"chemType"`
	MinPurityPct    float64    `json:"minPurityPct"`
	ActualPurityPct float64    `json:"actualPurityPct"`
	StockTon        float64    `json:"stockTon"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `json:"inspectorUserId"`
	TestedAt        *time.Time `json:"testedAt"`
	Status          string     `gorm:"size:24;index" json:"status"`
}

func (ChemBatch) TableName() string { return "t77_cc_batches" }

// ChemDosage 精准投加记录与 C/N 超耗告警归因单。
type ChemDosage struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	BatchID        uint       `gorm:"index" json:"batchId"`
	DosageNo       string     `gorm:"size:64;uniqueIndex" json:"dosageNo"`
	PeriodMonth    string     `gorm:"size:7;index" json:"periodMonth"`
	InflowM3       float64    `json:"inflowM3"`
	TargetDoseMgL  float64    `json:"targetDoseMgL"`
	ActualKg       float64    `json:"actualKg"`
	ActualDoseMgL  float64    `json:"actualDoseMgL"`
	DeviationPct   float64    `json:"deviationPct"`
	OverAlert      bool       `json:"overAlert"`
	DosedAt        *time.Time `json:"dosedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `json:"operatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (ChemDosage) TableName() string { return "t77_cc_dosages" }

// ChemBenchmark 厂站药剂单耗基准与超耗告警阈值配置。
type ChemBenchmark struct {
	model.Base
	PlantID    uint    `gorm:"uniqueIndex:ux_t77_cc_bm_pc,priority:1" json:"plantId"`
	ChemType   string  `gorm:"size:32;uniqueIndex:ux_t77_cc_bm_pc,priority:2" json:"chemType"`
	StdDoseMgL float64 `json:"stdDoseMgL"`
	MaxOverPct float64 `json:"maxOverPct"`
	UpdatedBy  string  `gorm:"size:64" json:"updatedBy"`
	Status     string  `gorm:"size:24;index" json:"status"`
}

func (ChemBenchmark) TableName() string { return "t77_cc_benchmarks" }

// ChemMonthAudit 厂站月度药剂单耗考核定稿台账（兼作月度并发锁协调行）。
type ChemMonthAudit struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:ux_t77_cc_audit_pm,priority:1" json:"plantId"`
	PeriodMonth     string     `gorm:"size:7;uniqueIndex:ux_t77_cc_audit_pm,priority:2" json:"periodMonth"`
	TotalTon        float64    `json:"totalTon"`
	AvgDeviationPct float64    `json:"avgDeviationPct"`
	OpenAlertCount  int        `json:"openAlertCount"`
	Creator         string     `gorm:"size:64" json:"creator"`
	CreatorUserID   uint       `json:"creatorUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	LockedAt        *time.Time `json:"lockedAt"`
}

func (ChemMonthAudit) TableName() string { return "t77_cc_audits" }
