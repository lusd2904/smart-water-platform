package eampro

import "swplatform/internal/model"

type CbmRecord struct {
	model.Base
	PlantID     uint     `gorm:"index" json:"plantId"`
	AssetCode   string   `gorm:"size:48;index" json:"assetCode"`
	AssetName   string   `gorm:"size:128" json:"assetName"`
	Vibration   *float64 `json:"vibration"`
	Temperature *float64 `json:"temperature"`
	IronPpm     *float64 `json:"ironPpm"`
	Health      *float64 `json:"health"`
	RULHours    *float64 `json:"rulHours"`
	Status      string   `gorm:"size:24;index" json:"status"`
	WorkOrder   string   `gorm:"size:64" json:"workOrder"`
}

func (CbmRecord) TableName() string { return "t61_ep_cbm_records" }

type SpareStock struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	Code         string  `gorm:"size:48;index" json:"code"`
	Name         string  `gorm:"size:128" json:"name"`
	OnHand       float64 `json:"onHand"`
	DailyUse     float64 `json:"dailyUse"`
	LeadDays     float64 `json:"leadDays"`
	SafetyDays   float64 `json:"safetyDays"`
	SafetyStock  float64 `json:"safetyStock"`
	ReorderPoint float64 `json:"reorderPoint"`
	Suggested    float64 `json:"suggested"`
}

func (SpareStock) TableName() string { return "t61_ep_spare_stocks" }

type VMISettlement struct {
	model.Base
	PlantID  uint    `gorm:"index" json:"plantId"`
	Supplier string  `gorm:"size:128" json:"supplier"`
	Item     string  `gorm:"size:128" json:"item"`
	Consumed float64 `json:"consumed"`
	Settled  float64 `json:"settled"`
	Status   string  `gorm:"size:24;index" json:"status"`
}

func (VMISettlement) TableName() string { return "t61_ep_vmi_settlements" }

type Supplier struct {
	model.Base
	PlantID     uint   `gorm:"index" json:"plantId"`
	Name        string `gorm:"size:128;index" json:"name"`
	CreditCode  string `gorm:"size:32" json:"creditCode"`
	Status      string `gorm:"size:24;index" json:"status"`
	Blacklisted bool   `gorm:"index" json:"blacklisted"`
	Category    string `gorm:"size:64" json:"category"`
}

func (Supplier) TableName() string { return "t61_ep_suppliers" }

type Bid struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	Title      string  `gorm:"size:160" json:"title"`
	SupplierID uint    `json:"supplierId"`
	TechScore  float64 `json:"techScore"`
	BizScore   float64 `json:"bizScore"`
	TechWeight float64 `json:"techWeight"`
	BizWeight  float64 `json:"bizWeight"`
	TotalScore float64 `json:"totalScore"`
	Applicant  string  `gorm:"size:64" json:"applicant"`
	Approver   string  `gorm:"size:64" json:"approver"`
	Status     string  `gorm:"size:24;index" json:"status"`
}

func (Bid) TableName() string { return "t61_ep_bids" }

type LCCRecord struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	AssetCode string  `gorm:"size:48;index" json:"assetCode"`
	Stage     string  `gorm:"size:24;index" json:"stage"`
	Amount    float64 `json:"amount"`
}

func (LCCRecord) TableName() string { return "t61_ep_lcc_records" }

type ScrapApproval struct {
	model.Base
	PlantID                 uint    `gorm:"index" json:"plantId"`
	AssetCode               string  `gorm:"size:48;index" json:"assetCode"`
	AccumulatedDepreciation float64 `json:"accumulatedDepreciation"`
	NetResidual             float64 `json:"netResidual"`
	FinanceSigner           string  `gorm:"size:64" json:"financeSigner"`
	EquipmentSigner         string  `gorm:"size:64" json:"equipmentSigner"`
	Status                  string  `gorm:"size:24;index" json:"status"`
}

func (ScrapApproval) TableName() string { return "t61_ep_scrap_approvals" }
