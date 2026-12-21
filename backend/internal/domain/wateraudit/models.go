package wateraudit

import (
	"swplatform/internal/model"
	"time"
)

const (
	PlanStatusTesting    = "测试中"
	PlanStatusPending    = "待评定"
	PlanStatusCompliant  = "已达标"
	PlanStatusRectifying = "需整改"

	BalanceStatusPassed   = "合格"
	BalanceStatusExceeded = "超标待整改"

	LeakTypePhysical = "物理暗漏"
	LeakTypeBurst    = "明漏爆管"
	LeakTypeApparent = "表观误差"

	LeakStatusOpen   = "整改中"
	LeakStatusClosed = "已销号"

	CertStatusPending  = "待评定"
	CertStatusApproved = "已授牌"
)

// BalancePlan 城市供水水平衡测试计划台账。
type BalancePlan struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	PlanCode      string  `gorm:"size:64;uniqueIndex" json:"planCode"`
	PlanName      string  `gorm:"size:128" json:"planName"`
	PeriodMonth   string  `gorm:"size:7;index" json:"periodMonth"`
	MaxLeakPct    float64 `json:"maxLeakPct"`
	Creator       string  `gorm:"size:64" json:"creator"`
	CreatorUserID uint    `gorm:"index" json:"creatorUserId"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (BalancePlan) TableName() string { return "t79_wa_plans" }

// BalanceRecord 供售水水平衡测试与漏损核算记录。
type BalanceRecord struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PlanID         uint       `gorm:"index" json:"planId"`
	RecordNo       string     `gorm:"size:64;uniqueIndex" json:"recordNo"`
	SupplyM3       float64    `json:"supplyM3"`
	BilledM3       float64    `json:"billedM3"`
	LeakPct        float64    `json:"leakPct"`
	Passed         bool       `json:"passed"`
	TestedAt       *time.Time `json:"testedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (BalanceRecord) TableName() string { return "t79_wa_balances" }

// LeakRectify 漏损点排查与异人复核销号工单。
type LeakRectify struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PlanID         uint       `gorm:"index" json:"planId"`
	LeakNo         string     `gorm:"size:64;uniqueIndex" json:"leakNo"`
	LeakType       string     `gorm:"size:24;index" json:"leakType"`
	Location       string     `gorm:"size:160" json:"location"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (LeakRectify) TableName() string { return "t79_wa_leaks" }

// SavingCert 节水型水厂评定与异人双签授牌台账。
type SavingCert struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	PlanID          uint       `gorm:"index" json:"planId"`
	CertNo          string     `gorm:"size:64;uniqueIndex" json:"certNo"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (SavingCert) TableName() string { return "t79_wa_certs" }
