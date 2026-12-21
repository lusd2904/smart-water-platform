package fixedasset

import (
	"swplatform/internal/model"
	"time"
)

type AssetCard struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	AssetNo       string     `gorm:"size:48;uniqueIndex" json:"assetNo"`
	AssetName     string     `gorm:"size:128" json:"assetName"`
	Category      string     `gorm:"size:32" json:"category"`
	OriginalValue float64    `json:"originalValue"`
	AccumDepr     float64    `json:"accumDepr"`
	NetValue      float64    `json:"netValue"`
	EnabledAt     *time.Time `json:"enabledAt"`
	UsefulYears   int        `json:"usefulYears"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (AssetCard) TableName() string { return "t73_fa_cards" }

type AssetTransfer struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ToPlantID       uint       `gorm:"index" json:"toPlantId"`
	AssetID         uint       `gorm:"index" json:"assetId"`
	TransferNo      string     `gorm:"size:48;uniqueIndex" json:"transferNo"`
	Reason          string     `gorm:"size:512" json:"reason"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Receiver        string     `gorm:"size:64" json:"receiver"`
	ReceiverUserID  uint       `json:"receiverUserId"`
	Status          string     `gorm:"size:16;index" json:"status"`
	CompletedAt     *time.Time `json:"completedAt"`
}

func (AssetTransfer) TableName() string { return "t73_fa_transfers" }

type AssetScrap struct {
	model.Base
	PlantID            uint       `gorm:"index" json:"plantId"`
	AssetID            uint       `gorm:"index" json:"assetId"`
	ScrapNo            string     `gorm:"size:48;uniqueIndex" json:"scrapNo"`
	Reason             string     `gorm:"size:512" json:"reason"`
	TechAppraisalDocNo string     `gorm:"size:96" json:"techAppraisalDocNo"`
	ResolutionDocNo    string     `gorm:"size:96" json:"resolutionDocNo"`
	SalvageValue       float64    `json:"salvageValue"`
	SalvageVoucherNo   string     `gorm:"size:96" json:"salvageVoucherNo"`
	Applicant          string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID    uint       `json:"applicantUserId"`
	Approver           string     `gorm:"size:64" json:"approver"`
	ApproverUserID     uint       `json:"approverUserId"`
	Status             string     `gorm:"size:16;index" json:"status"`
	WrittenOffAt       *time.Time `json:"writtenOffAt"`
}

func (AssetScrap) TableName() string { return "t73_fa_scraps" }

type AssetStocktake struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AssetID        uint       `gorm:"index" json:"assetId"`
	StocktakeNo    string     `gorm:"size:48;uniqueIndex" json:"stocktakeNo"`
	StocktakeYear  int        `json:"stocktakeYear"`
	BookNetValue   float64    `json:"bookNetValue"`
	Result         string     `gorm:"size:16" json:"result"`
	DifferenceNote string     `gorm:"size:512" json:"differenceNote"`
	Counter        string     `gorm:"size:64" json:"counter"`
	CounterUserID  uint       `json:"counterUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	WrittenOffAt   *time.Time `json:"writtenOffAt"`
}

func (AssetStocktake) TableName() string { return "t73_fa_stocktakes" }
