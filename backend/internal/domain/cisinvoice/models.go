package cisinvoice

import (
	"swplatform/internal/model"
	"time"
)

// WaterBillQuota 已实收可开票水费账单台账。
type WaterBillQuota struct {
	model.Base
	BillNo        string  `gorm:"size:64;uniqueIndex" json:"billNo"`
	PlantID       uint    `gorm:"index" json:"plantId"`
	CustomerName  string  `gorm:"size:128" json:"customerName"`
	TaxNo         string  `gorm:"size:64;index" json:"taxNo"`
	PeriodMonth   string  `gorm:"size:7;index" json:"periodMonth"`
	PaidYuan      float64 `json:"paidYuan"`
	InvoicedYuan  float64 `json:"invoicedYuan"`
	RemainingYuan float64 `json:"remainingYuan"`
	Status        string  `gorm:"size:24;index" json:"status"`
	Creator       string  `gorm:"size:64" json:"creator"`
	CreatorUserID uint    `gorm:"index" json:"creatorUserId"`
}

func (WaterBillQuota) TableName() string { return "t84_ci_bills" }

// WaterInvoice 水费数电发票台账。
type WaterInvoice struct {
	model.Base
	InvoiceNo    string     `gorm:"size:64;uniqueIndex" json:"invoiceNo"`
	BillID       uint       `gorm:"index" json:"billId"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	InvoiceType  string     `gorm:"size:24;index" json:"invoiceType"`
	AmountYuan   float64    `json:"amountYuan"`
	Status       string     `gorm:"size:24;index" json:"status"`
	Issuer       string     `gorm:"size:64" json:"issuer"`
	IssuerUserID uint       `gorm:"index" json:"issuerUserId"`
	IssuedAt     *time.Time `json:"issuedAt"`
}

func (WaterInvoice) TableName() string { return "t84_ci_invoices" }

// RedCreditNote 水费数电发票红字冲销申请单。
type RedCreditNote struct {
	model.Base
	RedNo          string     `gorm:"size:64;uniqueIndex" json:"redNo"`
	InvoiceID      uint       `gorm:"index" json:"invoiceId"`
	BillID         uint       `gorm:"index" json:"billId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	Reason         string     `gorm:"type:text" json:"reason"`
	AmountYuan     float64    `json:"amountYuan"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (RedCreditNote) TableName() string { return "t84_ci_red_notes" }

// TaxMonthClose 月度税控结账锁。
type TaxMonthClose struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:ux_t84_ci_close_pm,priority:1" json:"plantId"`
	PeriodMonth     string     `gorm:"size:7;uniqueIndex:ux_t84_ci_close_pm,priority:2" json:"periodMonth"`
	TotalIssuedYuan float64    `json:"totalIssuedYuan"`
	TotalRedYuan    float64    `json:"totalRedYuan"`
	OpenRedCount    int64      `json:"openRedCount"`
	Status          string     `gorm:"size:24;index" json:"status"`
	Creator         string     `gorm:"size:64" json:"creator"`
	CreatorUserID   uint       `gorm:"index" json:"creatorUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	ClosedAt        *time.Time `json:"closedAt"`
}

func (TaxMonthClose) TableName() string { return "t84_ci_tax_closes" }
