package waterinsure

import (
	"swplatform/internal/model"
	"time"
)

const (
	PolicyTypeProperty  = "财产一切险"
	PolicyTypeLiability = "公众责任险"
	PolicyTypeMachinery = "机损险"
	PolicyTypeProject   = "工程险"

	StatusPolicyPending  = "待生效"
	StatusPolicyActive   = "有效在保"
	StatusPolicyLapsed   = "已脱保"
	StatusPolicyArchived = "已续保归档"

	StatusClaimPending  = "待理赔"
	StatusClaimApproved = "已核赔待打款"
	StatusClaimPaid     = "已赔付"
	StatusClaimRejected = "已驳回"

	StatusPayoutPending  = "待复核"
	StatusPayoutVerified = "已核销"

	StatusRenewalPending  = "待审批"
	StatusRenewalApproved = "已完成续保"
)

// InsurePolicy 水务资产与责任保单台账。
type InsurePolicy struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PolicyNo       string     `gorm:"size:64;uniqueIndex" json:"policyNo"`
	InsurerName    string     `gorm:"size:128" json:"insurerName"`
	PolicyType     string     `gorm:"size:32;index" json:"policyType"`
	CoverageYuan   float64    `json:"coverageYuan"`
	RemainingYuan  float64    `json:"remainingYuan"`
	DeductibleYuan float64    `json:"deductibleYuan"`
	StartAt        *time.Time `json:"startAt"`
	EndAt          *time.Time `json:"endAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (InsurePolicy) TableName() string { return "t76_wi_policies" }

// InsureClaim 出险报案与免赔核赔记录。
type InsureClaim struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	PolicyID          uint       `gorm:"index" json:"policyId"`
	ClaimNo           string     `gorm:"size:64;uniqueIndex" json:"claimNo"`
	IncidentDesc      string     `gorm:"type:text" json:"incidentDesc"`
	AssessedLossYuan  float64    `json:"assessedLossYuan"`
	DeductibleApplied float64    `json:"deductibleApplied"`
	PayableYuan       float64    `json:"payableYuan"`
	OccurredAt        *time.Time `json:"occurredAt"`
	Reporter          string     `gorm:"size:64" json:"reporter"`
	ReporterUserID    uint       `gorm:"index" json:"reporterUserId"`
	Approver          string     `gorm:"size:64" json:"approver"`
	ApproverUserID    uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt        *time.Time `json:"approvedAt"`
	Status            string     `gorm:"size:24;index" json:"status"`
}

func (InsureClaim) TableName() string { return "t76_wi_claims" }

// InsurePayout 银行回单防重核销记录。
type InsurePayout struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ClaimID        uint       `gorm:"index" json:"claimId"`
	BankReceiptNo  string     `gorm:"size:64;uniqueIndex" json:"bankReceiptNo"`
	AmountYuan     float64    `json:"amountYuan"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (InsurePayout) TableName() string { return "t76_wi_payouts" }

// PolicyRenewal 保单续保审批与原子切换记录。
type PolicyRenewal struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	OldPolicyID       uint       `gorm:"index" json:"oldPolicyId"`
	NewPolicyNo       string     `gorm:"size:64;uniqueIndex" json:"newPolicyNo"`
	NewCoverageYuan   float64    `json:"newCoverageYuan"`
	NewDeductibleYuan float64    `json:"newDeductibleYuan"`
	NewEndAt          *time.Time `json:"newEndAt"`
	Proposer          string     `gorm:"size:64" json:"proposer"`
	ProposerUserID    uint       `gorm:"index" json:"proposerUserId"`
	Approver          string     `gorm:"size:64" json:"approver"`
	ApproverUserID    uint       `gorm:"index" json:"approverUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	ApprovedAt        *time.Time `json:"approvedAt"`
}

func (PolicyRenewal) TableName() string { return "t76_wi_renewals" }
