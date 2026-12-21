package meterverify

import (
	"swplatform/internal/model"
	"time"
)

type TradeMeter struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	MeterCode     string     `gorm:"size:64;index" json:"meterCode"`
	CustomerName  string     `gorm:"size:128" json:"customerName"`
	CaliberDN     int        `json:"caliberDN"`
	InstallAt     *time.Time `json:"installAt"`
	NextVerifyDue *time.Time `gorm:"index" json:"nextVerifyDue"`
	Status        string     `gorm:"size:16;index" json:"status"`
}

func (TradeMeter) TableName() string { return "t72_mv_meters" }

type VerifyOrder struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	MeterID       uint       `gorm:"index" json:"meterId"`
	OrderNo       string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	VerifyAgency  string     `gorm:"size:128" json:"verifyAgency"`
	OldReadingM3  float64    `json:"oldReadingM3"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Status        string     `gorm:"size:16;index" json:"status"`
	ClosedAt      *time.Time `json:"closedAt"`
}

func (VerifyOrder) TableName() string { return "t72_mv_orders" }

type VerifyCert struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	MeterID      uint       `gorm:"index" json:"meterId"`
	OrderID      uint       `gorm:"index" json:"orderId"`
	CertNo       string     `gorm:"size:64;uniqueIndex" json:"certNo"`
	ErrorPct     float64    `json:"errorPct"`
	Passed       bool       `json:"passed"`
	Tester       string     `gorm:"size:64" json:"tester"`
	TesterUserID uint       `gorm:"index" json:"testerUserId"`
	VerifiedAt   *time.Time `json:"verifiedAt"`
}

func (VerifyCert) TableName() string { return "t72_mv_certs" }

type FeeAdjustBill struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	MeterID          uint       `gorm:"index" json:"meterId"`
	CertID           uint       `gorm:"index" json:"certId"`
	BillNo           string     `gorm:"size:64;uniqueIndex" json:"billNo"`
	DisputeM3        float64    `json:"disputeM3"`
	UnitPrice        float64    `json:"unitPrice"`
	AdjustYuan       float64    `json:"adjustYuan"`
	Direction        string     `gorm:"size:8" json:"direction"`
	Calculator       string     `gorm:"size:64" json:"calculator"`
	CalculatorUserID uint       `gorm:"index" json:"calculatorUserId"`
	Approver         string     `gorm:"size:64" json:"approver"`
	ApproverUserID   uint       `gorm:"index" json:"approverUserId"`
	Status           string     `gorm:"size:16;index" json:"status"`
	ApprovedAt       *time.Time `json:"approvedAt"`
}

func (FeeAdjustBill) TableName() string { return "t72_mv_adjusts" }
