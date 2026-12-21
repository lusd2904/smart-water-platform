package watertheft

import (
	"swplatform/internal/model"
	"time"
)

// TheftCase 反窃水稽查立案主档。
type TheftCase struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	CaseNo          string     `gorm:"size:64;uniqueIndex" json:"caseNo"`
	AccountNo       string     `gorm:"size:64;index" json:"accountNo"`
	SuspectName     string     `gorm:"size:128" json:"suspectName"`
	TheftMethod     string     `gorm:"size:24;index" json:"theftMethod"`
	EvidenceSummary string     `gorm:"type:text" json:"evidenceSummary"`
	RefusedRectify  bool       `json:"refusedRectify"`
	FoundAt         *time.Time `json:"foundAt"`
	Reporter        string     `gorm:"size:64" json:"reporter"`
	ReporterUserID  uint       `gorm:"index" json:"reporterUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
}

func (TheftCase) TableName() string { return "t78_wt_cases" }

// TheftAssessment 违约水量与违约金核定单。
type TheftAssessment struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CaseID         uint       `gorm:"index" json:"caseId"`
	AssessNo       string     `gorm:"size:64;uniqueIndex" json:"assessNo"`
	DiameterMm     float64    `json:"diameterMm"`
	FlowVelocityMs float64    `json:"flowVelocityMs"`
	DurationHours  float64    `json:"durationHours"`
	UnitPriceYuan  float64    `json:"unitPriceYuan"`
	PenaltyRate    float64    `json:"penaltyRate"`
	VolumeM3       float64    `json:"volumeM3"`
	PenaltyYuan    float64    `json:"penaltyYuan"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (TheftAssessment) TableName() string { return "t78_wt_assessments" }

// TheftRecovery 违约金追缴银行回单核销记录。
type TheftRecovery struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CaseID         uint       `gorm:"index" json:"caseId"`
	AssessmentID   uint       `gorm:"index" json:"assessmentId"`
	BankReceiptNo  string     `gorm:"size:64;uniqueIndex" json:"bankReceiptNo"`
	AmountYuan     float64    `json:"amountYuan"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (TheftRecovery) TableName() string { return "t78_wt_recoveries" }

// TheftReferral 重大窃水案件移送行政执法双签单。
type TheftReferral struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CaseID         uint       `gorm:"index" json:"caseId"`
	ReferralNo     string     `gorm:"size:64;uniqueIndex" json:"referralNo"`
	AgencyName     string     `gorm:"size:128" json:"agencyName"`
	LegalBasis     string     `gorm:"type:text" json:"legalBasis"`
	AmountYuan     float64    `json:"amountYuan"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (TheftReferral) TableName() string { return "t78_wt_referrals" }
