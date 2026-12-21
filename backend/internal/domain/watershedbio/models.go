package watershedbio

import (
	"swplatform/internal/model"
	"time"
)

type BioStation struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	StationCode   string  `gorm:"size:64;index" json:"stationCode"`
	WaterbodyName string  `gorm:"size:128" json:"waterbodyName"`
	TargetLevelM  float64 `json:"targetLevelM"`
	Status        string  `gorm:"size:16;index" json:"status"`
}

func (BioStation) TableName() string { return "t66_ae_stations" }

type BloomAlert struct {
	model.Base
	PlantID          uint      `gorm:"index" json:"plantId"`
	StationID        uint      `gorm:"index" json:"stationId"`
	AlertNo          string    `gorm:"size:64;index" json:"alertNo"`
	ChlAUgL          float64   `json:"chlAUgL"`
	AlgaeDensityWanL float64   `json:"algaeDensityWanL"`
	Severity         string    `gorm:"size:24;index" json:"severity"`
	ObservedAt       time.Time `json:"observedAt"`
}

func (BloomAlert) TableName() string { return "t66_ae_bloom_alerts" }

type SalvageTask struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	AlertID     uint       `gorm:"index" json:"alertId"`
	TaskNo      string     `gorm:"size:64;index" json:"taskNo"`
	Operator    string     `gorm:"size:64" json:"operator"`
	Verifier    string     `gorm:"size:64" json:"verifier"`
	WetWeightT  float64    `json:"wetWeightT"`
	DisposalWay string     `gorm:"size:32" json:"disposalWay"`
	Status      string     `gorm:"size:16;index" json:"status"`
	ClosedAt    *time.Time `json:"closedAt"`
}

func (SalvageTask) TableName() string { return "t66_ae_salvage_tasks" }

type EcoReplenish struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	StationID      uint       `gorm:"index" json:"stationId"`
	PlanNo         string     `gorm:"size:64;index" json:"planNo"`
	FlowM3S        float64    `json:"flowM3S"`
	TargetLevelM   float64    `json:"targetLevelM"`
	Issuer         string     `gorm:"size:64" json:"issuer"`
	IssuerUserID   uint       `gorm:"index" json:"issuerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (EcoReplenish) TableName() string { return "t66_ae_eco_replenish" }
