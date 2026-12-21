package cisfin

import "swplatform/internal/model"

// EInvoice stores the complete electronic invoice lifecycle.
type EInvoice struct {
	model.Base
	PlantID        uint    `gorm:"uniqueIndex:idx_cis_invoice_idem" json:"plantId"`
	AccountNo      string  `gorm:"size:48;index" json:"accountNo"`
	BillNo         string  `gorm:"size:48;index" json:"billNo"`
	IdempotencyKey string  `gorm:"size:96;uniqueIndex:idx_cis_invoice_idem" json:"idempotencyKey"`
	InvoiceNo      string  `gorm:"size:48;index" json:"invoiceNo"`
	Amount         float64 `json:"amount"`
	TaxAmount      float64 `json:"taxAmount"`
	Status         string  `gorm:"size:20;index" json:"status"`
	OriginalID     uint    `gorm:"index" json:"originalId"`
	Reason         string  `gorm:"size:255" json:"reason"`
}

func (EInvoice) TableName() string { return "t60_cis_einvoices" }

type CollectionBatch struct {
	model.Base
	PlantID     uint    `gorm:"uniqueIndex:idx_cis_batch_plant" json:"plantId"`
	BatchNo     string  `gorm:"size:48;uniqueIndex:idx_cis_batch_plant" json:"batchNo"`
	BankName    string  `gorm:"size:96" json:"bankName"`
	Status      string  `gorm:"size:20;index" json:"status"`
	TotalAmount float64 `json:"totalAmount"`
}

func (CollectionBatch) TableName() string { return "t60_cis_col_batches" }

type CollectionDetail struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	BatchID      uint    `gorm:"index" json:"batchId"`
	ChannelTxnNo string  `gorm:"size:64;index" json:"channelTxnNo"`
	BillNo       string  `gorm:"size:48;index" json:"billNo"`
	AccountNo    string  `gorm:"size:48;index" json:"accountNo"`
	Amount       float64 `json:"amount"`
	BankAmount   float64 `json:"bankAmount"`
	Status       string  `gorm:"size:20;index" json:"status"`
	Exception    string  `gorm:"type:text" json:"exception"`
	Applicant    string  `gorm:"size:64" json:"applicant"`
	Reviewer     string  `gorm:"size:64" json:"reviewer"`
	RefundStatus string  `gorm:"size:20" json:"refundStatus"`
}

func (CollectionDetail) TableName() string { return "t60_cis_col_details" }

type ClearingRule struct {
	model.Base
	PlantID uint    `gorm:"uniqueIndex:idx_cis_rule_version" json:"plantId"`
	Version string  `gorm:"size:32;uniqueIndex:idx_cis_rule_version" json:"version"`
	Channel string  `gorm:"size:32;uniqueIndex:idx_cis_rule_version" json:"channel"`
	FeeRate float64 `json:"feeRate"`
	Locked  bool    `gorm:"index" json:"locked"`
}

func (ClearingRule) TableName() string { return "t60_cis_clearing_rules" }

type TariffHearing struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	Version       string  `gorm:"size:32;index" json:"version"`
	Status        string  `gorm:"size:20;index" json:"status"`
	OldRate       float64 `json:"oldRate"`
	NewRate       float64 `json:"newRate"`
	HearingRecord string  `gorm:"type:text" json:"hearingRecord"`
	PublicDays    int     `json:"publicDays"`
	ApprovedBy    string  `gorm:"size:64" json:"approvedBy"`
}

func (TariffHearing) TableName() string { return "t60_cis_tariff_hearings" }

type KeyUser struct {
	model.Base
	PlantID          uint    `gorm:"index" json:"plantId"`
	AccountNo        string  `gorm:"size:48;index" json:"accountNo"`
	UserName         string  `gorm:"size:96" json:"userName"`
	SeasonalBaseline float64 `json:"seasonalBaseline"`
	NightMinFlow     float64 `json:"nightMinFlow"`
	RecentUsage      float64 `json:"recentUsage"`
	Status           string  `gorm:"size:20;index" json:"status"`
}

func (KeyUser) TableName() string { return "t60_cis_key_users" }

type AuditSignal struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	KeyUserID      uint    `gorm:"index" json:"keyUserId"`
	Score          float64 `json:"score"`
	Evidence       string  `gorm:"type:text" json:"evidence"`
	Status         string  `gorm:"size:24;index" json:"status"`
	FieldChecked   bool    `json:"fieldChecked"`
	Reviewer       string  `gorm:"size:64" json:"reviewer"`
	RecoveryAmount float64 `json:"recoveryAmount"`
}

func (AuditSignal) TableName() string { return "t60_cis_audit_signals" }
