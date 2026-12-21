package projsettle

import (
	"swplatform/internal/model"
	"time"
)

type CapitalProject struct {
	model.Base
	PlantID           uint    `gorm:"index" json:"plantId"`
	ProjectCode       string  `gorm:"size:64;index" json:"projectCode"`
	ProjectName       string  `gorm:"size:160" json:"projectName"`
	ApprovedBudgetWan float64 `json:"approvedBudgetWan"`
	ApprovedChangeWan float64 `json:"approvedChangeWan"`
	PaidWan           float64 `json:"paidWan"`
	Status            string  `gorm:"size:32;index" json:"status"`
}

func (CapitalProject) TableName() string { return "t70_ps_projects" }

type DesignChangeOrder struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	ProjectID         uint       `gorm:"index" json:"projectId"`
	ChangeNo          string     `gorm:"size:64;index" json:"changeNo"`
	Reason            string     `gorm:"type:text" json:"reason"`
	ChangeAmountWan   float64    `json:"changeAmountWan"`
	BoardResolutionNo string     `gorm:"size:96" json:"boardResolutionNo"`
	Proposer          string     `gorm:"size:64" json:"proposer"`
	ProposerUserID    uint       `gorm:"index" json:"proposerUserId"`
	Approver          string     `gorm:"size:64" json:"approver"`
	ApproverUserID    uint       `gorm:"index" json:"approverUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	ApprovedAt        *time.Time `json:"approvedAt"`
}

func (DesignChangeOrder) TableName() string { return "t70_ps_changes" }

type FinalSettlement struct {
	model.Base
	PlantID             uint       `gorm:"index" json:"plantId"`
	ProjectID           uint       `gorm:"index" json:"projectId"`
	SettleNo            string     `gorm:"size:64;index" json:"settleNo"`
	SubmittedWan        float64    `json:"submittedWan"`
	AuditedWan          float64    `json:"auditedWan"`
	ReductionRatePct    float64    `json:"reductionRatePct"`
	AuditFirm           string     `gorm:"size:128" json:"auditFirm"`
	Submitter           string     `gorm:"size:64" json:"submitter"`
	SubmitterUserID     uint       `gorm:"index" json:"submitterUserId"`
	FinalApprover       string     `gorm:"size:64" json:"finalApprover"`
	FinalApproverUserID uint       `gorm:"index" json:"finalApproverUserId"`
	Status              string     `gorm:"size:24;index" json:"status"`
	ApprovedAt          *time.Time `json:"approvedAt"`
}

func (FinalSettlement) TableName() string { return "t70_ps_settlements" }

type SettlePayment struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:idx_t70_ps_pay_idem" json:"plantId"`
	ProjectID      uint       `gorm:"index" json:"projectId"`
	SettlementID   uint       `gorm:"index" json:"settlementId"`
	IdempotencyKey string     `gorm:"size:96;uniqueIndex:idx_t70_ps_pay_idem" json:"idempotencyKey"`
	PayAmountWan   float64    `json:"payAmountWan"`
	Handler        string     `gorm:"size:64" json:"handler"`
	HandlerUserID  uint       `gorm:"index" json:"handlerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	PaidAt         *time.Time `json:"paidAt"`
}

func (SettlePayment) TableName() string { return "t70_ps_payments" }
