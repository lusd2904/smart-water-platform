package chemstock

import (
	"swplatform/internal/model"
	"time"
)

type StorageBay struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	BayCode     string  `gorm:"size:48" json:"bayCode"`
	BayName     string  `gorm:"size:96" json:"bayName"`
	HazardClass string  `gorm:"size:32" json:"hazardClass"`
	CapacityTon float64 `json:"capacityTon"`
	Status      string  `gorm:"size:16" json:"status"`
}

func (StorageBay) TableName() string { return "t69_cs_bays" }

type ChemLot struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	BayID       uint       `gorm:"index" json:"bayId"`
	LotNo       string     `gorm:"size:48" json:"lotNo"`
	ChemName    string     `gorm:"size:96" json:"chemName"`
	HazardClass string     `gorm:"size:32" json:"hazardClass"`
	QtyTon      float64    `json:"qtyTon"`
	ExpiryDate  *time.Time `json:"expiryDate"`
	Status      string     `gorm:"size:24" json:"status"`
}

func (ChemLot) TableName() string { return "t69_cs_lots" }

type ChemTxn struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	BayID          uint       `json:"bayId"`
	LotID          uint       `gorm:"index" json:"lotId"`
	TxnNo          string     `gorm:"size:48" json:"txnNo"`
	TxnType        string     `gorm:"size:12" json:"txnType"`
	QtyTon         float64    `json:"qtyTon"`
	Handler        string     `gorm:"size:64" json:"handler"`
	HandlerUserID  uint       `json:"handlerUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `gorm:"size:16" json:"status"`
	ConfirmedAt    *time.Time `json:"confirmedAt"`
}

func (ChemTxn) TableName() string { return "t69_cs_txns" }

type StocktakeAudit struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	LotID          uint       `gorm:"index" json:"lotId"`
	AuditNo        string     `gorm:"size:48" json:"auditNo"`
	BookQtyTon     float64    `json:"bookQtyTon"`
	CountedQtyTon  float64    `json:"countedQtyTon"`
	DiffTon        float64    `json:"diffTon"`
	Counter        string     `gorm:"size:64" json:"counter"`
	CounterUserID  uint       `json:"counterUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:16" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (StocktakeAudit) TableName() string { return "t69_cs_stocktakes" }
