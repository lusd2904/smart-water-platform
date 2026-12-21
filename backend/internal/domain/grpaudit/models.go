package grpaudit

import "swplatform/internal/model"

// Decision 保存集团重大事项决策及前置审查记录。
type Decision struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	Title        string  `gorm:"size:160" json:"title"`
	Category     string  `gorm:"size:32" json:"category"`
	AmountWan    float64 `json:"amountWan"`
	PartyRecord  string  `gorm:"type:text" json:"partyRecord"`
	LegalOpinion string  `gorm:"type:text" json:"legalOpinion"`
	Status       string  `gorm:"size:24" json:"status"`
}

func (Decision) TableName() string { return "t62_ga_decisions" }

// AuditIssue 保存审计问题、责任人及整改复核证据。
type AuditIssue struct {
	model.Base
	PlantID  uint   `gorm:"index" json:"plantId"`
	Title    string `gorm:"size:160" json:"title"`
	Owner    string `gorm:"size:96" json:"owner"`
	DueDate  string `gorm:"size:10" json:"dueDate"`
	Evidence string `gorm:"type:text" json:"evidence"`
	Auditor  string `gorm:"size:96" json:"auditor"`
	Reviewer string `gorm:"size:96" json:"reviewer"`
	Status   string `gorm:"size:24" json:"status"`
}

func (AuditIssue) TableName() string { return "t62_ga_audit_issues" }

// BidCase 保存招采标段、投标信息及纪检核查签字。
type BidCase struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Lot       string  `gorm:"size:128;index" json:"lot"`
	Bidder    string  `gorm:"size:128" json:"bidder"`
	IP        string  `gorm:"size:64" json:"ip"`
	Contact   string  `gorm:"size:96" json:"contact"`
	QuoteWan  float64 `json:"quoteWan"`
	Status    string  `gorm:"size:24" json:"status"`
	CheckSign string  `gorm:"size:96" json:"checkSign"`
}

func (BidCase) TableName() string { return "t62_ga_bids" }

// LegalCase 保存诉讼、仲裁及履约风险案件。
type LegalCase struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Title     string  `gorm:"size:160" json:"title"`
	Kind      string  `gorm:"size:32" json:"kind"`
	AmountWan float64 `json:"amountWan"`
	RiskLevel string  `gorm:"size:24" json:"riskLevel"`
	Status    string  `gorm:"size:24" json:"status"`
	Note      string  `gorm:"type:text" json:"note"`
}

func (LegalCase) TableName() string { return "t62_ga_legal_cases" }
