package secwater

import (
	"swplatform/internal/model"
	"time"
)

type SecWaterTank struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	TankCode      string     `gorm:"size:64;index" json:"tankCode"`
	CommunityName string     `gorm:"size:128" json:"communityName"`
	PumpRoomName  string     `gorm:"size:128" json:"pumpRoomName"`
	VolumeM3      float64    `json:"volumeM3"`
	CycleDays     int        `gorm:"default:180" json:"cycleDays"`
	LastWashAt    *time.Time `json:"lastWashAt"`
	NextDueAt     *time.Time `json:"nextDueAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (SecWaterTank) TableName() string { return "t70_sw_tanks" }

type WashOrder struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	TankID           uint       `gorm:"index" json:"tankId"`
	OrderNo          string     `gorm:"size:64;index" json:"orderNo"`
	VendorName       string     `gorm:"size:128" json:"vendorName"`
	HygieneLicenseNo string     `gorm:"size:96" json:"hygieneLicenseNo"`
	WorkerName       string     `gorm:"size:64" json:"workerName"`
	HealthCertNo     string     `gorm:"size:96" json:"healthCertNo"`
	HealthCertExpiry *time.Time `json:"healthCertExpiry"`
	WashDate         *time.Time `json:"washDate"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
	Verifier         string     `gorm:"size:64" json:"verifier"`
	VerifierUserID   uint       `gorm:"index" json:"verifierUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	VerifiedAt       *time.Time `json:"verifiedAt"`
}

func (WashOrder) TableName() string { return "t70_sw_wash_orders" }

type TankQualityCheck struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	TankID           uint       `gorm:"index" json:"tankId"`
	OrderID          uint       `gorm:"index" json:"orderId"`
	ResidualChlorine float64    `json:"residualChlorine"`
	TurbidityNTU     float64    `json:"turbidityNtu"`
	ColonyCountCFU   float64    `json:"colonyCountCfu"`
	LabName          string     `gorm:"size:128" json:"labName"`
	Analyst          string     `gorm:"size:64" json:"analyst"`
	AnalystUserID    uint       `gorm:"index" json:"analystUserId"`
	Passed           bool       `gorm:"index" json:"passed"`
	SampledAt        *time.Time `json:"sampledAt"`
}

func (TankQualityCheck) TableName() string { return "t70_sw_quality_checks" }

type TankPublicSign struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	TankID          uint       `gorm:"index" json:"tankId"`
	OrderID         uint       `gorm:"index" json:"orderId"`
	Channel         string     `gorm:"size:64" json:"channel"`
	Publisher       string     `gorm:"size:64" json:"publisher"`
	PublisherUserID uint       `gorm:"index" json:"publisherUserId"`
	PublishedAt     *time.Time `json:"publishedAt"`
	Status          string     `gorm:"size:24;index" json:"status"`
}

func (TankPublicSign) TableName() string { return "t70_sw_public_signs" }
