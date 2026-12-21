package rdinnov

import (
	"swplatform/internal/model"
	"time"
)

type RdProject struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	ProjectCode string  `gorm:"size:64;uniqueIndex:idx_t71_rd_project" json:"projectCode"`
	ProjectName string  `gorm:"size:128" json:"projectName"`
	LeadDept    string  `gorm:"size:64" json:"leadDept"`
	Category    string  `gorm:"size:32" json:"category"`
	BudgetWan   float64 `json:"budgetWan"`
	SpentWan    float64 `json:"spentWan"`
	Status      string  `gorm:"size:32" json:"status"`
}

func (RdProject) TableName() string { return "t71_rd_projects" }

type RdExpenseLedger struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:idx_t71_rd_voucher" json:"plantId"`
	ProjectID       uint       `gorm:"index" json:"projectId"`
	VoucherNo       string     `gorm:"size:64;uniqueIndex:idx_t71_rd_voucher" json:"voucherNo"`
	CostType        string     `gorm:"size:32" json:"costType"`
	AmountWan       float64    `json:"amountWan"`
	Collector       string     `gorm:"size:64" json:"collector"`
	CollectorUserID uint       `json:"collectorUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `json:"reviewerUserId"`
	Status          string     `gorm:"size:32" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (RdExpenseLedger) TableName() string { return "t71_rd_expenses" }

type PatentAsset struct {
	model.Base
	PlantID       uint   `gorm:"index" json:"plantId"`
	ProjectID     uint   `gorm:"index" json:"projectId"`
	AppNo         string `gorm:"size:64" json:"appNo"`
	PatentName    string `gorm:"size:128" json:"patentName"`
	PatentType    string `gorm:"size:32" json:"patentType"`
	FirstInventor string `gorm:"size:64" json:"firstInventor"`
	Status        string `gorm:"size:32" json:"status"`
}

func (PatentAsset) TableName() string { return "t71_rd_patents" }

type ProjectClosure struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ProjectID       uint       `gorm:"index" json:"projectId"`
	ClosureNo       string     `gorm:"size:64" json:"closureNo"`
	AchieveRatePct  float64    `json:"achieveRatePct"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:32" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (ProjectClosure) TableName() string { return "t71_rd_closures" }
