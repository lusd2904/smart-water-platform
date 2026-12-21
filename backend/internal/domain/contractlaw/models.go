package contractlaw

import (
	"swplatform/internal/model"
	"time"
)

type ContractDraft struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	ContractNo    string  `gorm:"size:64;index" json:"contractNo"`
	ContractName  string  `gorm:"size:160" json:"contractName"`
	Category      string  `gorm:"size:32;index" json:"category"`
	Counterparty  string  `gorm:"size:128" json:"counterparty"`
	AmountWan     float64 `json:"amountWan"`
	Drafter       string  `gorm:"size:64" json:"drafter"`
	DrafterUserID uint    `json:"drafterUserId"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (ContractDraft) TableName() string { return "t72_cl_drafts" }

type LegalReviewRecord struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ContractID     uint       `gorm:"index" json:"contractId"`
	ReviewNo       string     `gorm:"size:64;index" json:"reviewNo"`
	RiskLevel      string     `gorm:"size:24;index" json:"riskLevel"`
	Findings       string     `gorm:"type:text" json:"findings"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Approved       bool       `gorm:"index" json:"approved"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (LegalReviewRecord) TableName() string { return "t72_cl_reviews" }

type SealApproval struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ContractID      uint       `gorm:"index" json:"contractId"`
	SealNo          string     `gorm:"size:64;index" json:"sealNo"`
	SealType        string     `gorm:"size:24" json:"sealType"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	SealedAt        *time.Time `json:"sealedAt"`
}

func (SealApproval) TableName() string { return "t72_cl_seals" }

type BreachClaim struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ContractID     uint       `gorm:"index" json:"contractId"`
	ClaimNo        string     `gorm:"size:64;index" json:"claimNo"`
	BreachDesc     string     `gorm:"type:text" json:"breachDesc"`
	PenaltyWan     float64    `json:"penaltyWan"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `json:"proposerUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `json:"verifierUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (BreachClaim) TableName() string { return "t72_cl_breaches" }
