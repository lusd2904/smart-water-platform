package scadactrl

import (
	"swplatform/internal/model"
	"time"
)

type InterlockRule struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	RuleCode    string  `gorm:"size:64;index" json:"ruleCode"`
	DeviceTag   string  `gorm:"size:64;index" json:"deviceTag"`
	MetricName  string  `gorm:"size:64" json:"metricName"`
	Unit        string  `gorm:"size:24" json:"unit"`
	MinLimit    float64 `json:"minLimit"`
	MaxLimit    float64 `json:"maxLimit"`
	Enabled     bool    `json:"enabled"`
	Description string  `gorm:"type:text" json:"description"`
}

func (InterlockRule) TableName() string { return "t63_sc_interlocks" }

type ControlTicket struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	TicketNo        string     `gorm:"size:64;index" json:"ticketNo"`
	DeviceTag       string     `gorm:"size:64;index" json:"deviceTag"`
	ActionType      string     `gorm:"size:32" json:"actionType"`
	TargetValue     float64    `json:"targetValue"`
	Unit            string     `gorm:"size:24" json:"unit"`
	InterlockRuleID uint       `gorm:"index" json:"interlockRuleId"`
	Operator        string     `gorm:"size:64" json:"operator"`
	Guardian        string     `gorm:"size:64" json:"guardian"`
	Reason          string     `gorm:"type:text" json:"reason"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ReviewedAt      *time.Time `json:"reviewedAt"`
	ExecutedAt      *time.Time `json:"executedAt"`
}

func (ControlTicket) TableName() string { return "t63_sc_tickets" }

type CommandReceipt struct {
	model.Base
	PlantID         uint      `gorm:"index" json:"plantId"`
	TicketID        uint      `gorm:"index" json:"ticketId"`
	CommandNo       string    `gorm:"size:64;index" json:"commandNo"`
	DeviceTag       string    `gorm:"size:64" json:"deviceTag"`
	TargetValue     float64   `json:"targetValue"`
	OverrideAuditID uint      `gorm:"index" json:"overrideAuditId"`
	IssuedBy        string    `gorm:"size:64" json:"issuedBy"`
	ResultStatus    string    `gorm:"size:24" json:"resultStatus"`
	ReceiptMsg      string    `gorm:"type:text" json:"receiptMsg"`
	IssuedAt        time.Time `json:"issuedAt"`
}

func (CommandReceipt) TableName() string { return "t63_sc_commands" }

type OverrideAudit struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	AuditNo         string     `gorm:"size:64;index" json:"auditNo"`
	InterlockRuleID uint       `gorm:"index" json:"interlockRuleId"`
	DeviceTag       string     `gorm:"size:64;index" json:"deviceTag"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	Approver        string     `gorm:"size:64" json:"approver"`
	Reason          string     `gorm:"type:text" json:"reason"`
	ExpiresAt       time.Time  `json:"expiresAt"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (OverrideAudit) TableName() string { return "t63_sc_audits" }
