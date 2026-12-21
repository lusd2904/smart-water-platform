package labwaste

import (
	"swplatform/internal/model"
	"time"
)

type LabReagent struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	ReagentCode string     `gorm:"size:64;uniqueIndex" json:"reagentCode"`
	Name        string     `gorm:"size:128" json:"name"`
	Category    string     `gorm:"size:24;index" json:"category"`
	StockGram   float64    `json:"stockGram"`
	Unit        string     `gorm:"size:16" json:"unit"`
	ExpiryDate  *time.Time `json:"expiryDate"`
	Status      string     `gorm:"size:24;index" json:"status"`
}

func (LabReagent) TableName() string { return "t75_lw_reagents" }

type ReagentTxn struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ReagentID       uint       `gorm:"index" json:"reagentId"`
	TxnNo           string     `gorm:"size:64;uniqueIndex" json:"txnNo"`
	TxnType         string     `gorm:"size:16" json:"txnType"`
	QtyGram         float64    `json:"qtyGram"`
	Purpose         string     `gorm:"type:text" json:"purpose"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	RequestedAt     *time.Time `json:"requestedAt"`
	ConfirmedAt     *time.Time `json:"confirmedAt"`
}

func (ReagentTxn) TableName() string { return "t75_lw_reagent_txns" }

type WasteDrum struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	DrumCode    string     `gorm:"size:64;uniqueIndex" json:"drumCode"`
	WasteCode   string     `gorm:"size:32" json:"wasteCode"`
	CapacityKg  float64    `json:"capacityKg"`
	CurrentKg   float64    `json:"currentKg"`
	FirstFillAt *time.Time `json:"firstFillAt"`
	Status      string     `gorm:"size:24;index" json:"status"`
}

func (WasteDrum) TableName() string { return "t75_lw_waste_drums" }

type WasteManifest struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	DrumID         uint       `gorm:"index" json:"drumId"`
	ManifestNo     string     `gorm:"size:64;uniqueIndex" json:"manifestNo"`
	Carrier        string     `gorm:"size:128" json:"carrier"`
	OutWeightKg    float64    `json:"outWeightKg"`
	RecvWeightKg   float64    `json:"recvWeightKg"`
	DeviationPct   float64    `json:"deviationPct"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (WasteManifest) TableName() string { return "t75_lw_manifests" }
