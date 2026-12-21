package supplierperf

import (
	"swplatform/internal/model"
	"time"
)

type VendorProfile struct {
	model.Base
	PlantID    uint   `gorm:"index" json:"plantId"`
	VendorCode string `gorm:"size:64;uniqueIndex" json:"vendorCode"`
	VendorName string `gorm:"size:128" json:"vendorName"`
	Category   string `gorm:"size:32" json:"category"`
	CreditCode string `gorm:"size:32" json:"creditCode"`
	Grade      string `gorm:"size:16;index" json:"grade"`
	Status     string `gorm:"size:24;index" json:"status"`
}

func (VendorProfile) TableName() string { return "t75_sp_vendors" }

type QuarterlyEval struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	VendorID        uint       `gorm:"index" json:"vendorId"`
	EvalNo          string     `gorm:"size:64;uniqueIndex" json:"evalNo"`
	Quarter         string     `gorm:"size:16;index" json:"quarter"`
	QualityScore    float64    `json:"qualityScore"`
	DeliveryScore   float64    `json:"deliveryScore"`
	ServiceScore    float64    `json:"serviceScore"`
	TotalScore      float64    `json:"totalScore"`
	GradeResult     string     `gorm:"size:16" json:"gradeResult"`
	Evaluator       string     `gorm:"size:64" json:"evaluator"`
	EvaluatorUserID uint       `gorm:"index" json:"evaluatorUserId"`
	EvaluatedAt     *time.Time `json:"evaluatedAt"`
}

func (QuarterlyEval) TableName() string { return "t75_sp_evals" }

type VendorBlacklist struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	VendorID        uint       `gorm:"index" json:"vendorId"`
	CaseNo          string     `gorm:"size:64;uniqueIndex" json:"caseNo"`
	Reason          string     `gorm:"type:text" json:"reason"`
	BannedUntil     *time.Time `json:"bannedUntil"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ReleasedAt      *time.Time `json:"releasedAt"`
}

func (VendorBlacklist) TableName() string { return "t75_sp_blacklists" }

type QualityClaim struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	VendorID        uint       `gorm:"index" json:"vendorId"`
	ClaimNo         string     `gorm:"size:64;uniqueIndex" json:"claimNo"`
	IssueDesc       string     `gorm:"type:text" json:"issueDesc"`
	ClaimAmountYuan float64    `json:"claimAmountYuan"`
	VoucherNo       string     `gorm:"size:64" json:"voucherNo"`
	Proposer        string     `gorm:"size:64" json:"proposer"`
	ProposerUserID  uint       `gorm:"index" json:"proposerUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	SettledAt       *time.Time `json:"settledAt"`
}

func (QualityClaim) TableName() string { return "t75_sp_claims" }
