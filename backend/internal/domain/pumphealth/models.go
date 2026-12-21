package pumphealth

import (
	"swplatform/internal/model"
	"time"
)

type PumpProfile struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	AssetCode    string  `gorm:"size:64" json:"assetCode"`
	AssetName    string  `gorm:"size:128" json:"assetName"`
	EquipType    string  `gorm:"size:32" json:"equipType"`
	DesignEffPct float64 `json:"designEffPct"`
	RatedFlowM3H float64 `json:"ratedFlowM3H"`
	RatedHeadM   float64 `json:"ratedHeadM"`
	Status       string  `gorm:"size:32;index" json:"status"`
}

func (PumpProfile) TableName() string { return "t64_ph_profiles" }

type VibSample struct {
	model.Base
	PlantID      uint      `gorm:"index" json:"plantId"`
	ProfileID    uint      `gorm:"index" json:"profileId"`
	SampleNo     string    `gorm:"size:64" json:"sampleNo"`
	RmsVelMmS    float64   `json:"rmsVelMmS"`
	BearingTempC float64   `json:"bearingTempC"`
	IsoZone      string    `gorm:"size:8" json:"isoZone"`
	AlertLevel   string    `gorm:"size:32;index" json:"alertLevel"`
	SampledAt    time.Time `json:"sampledAt"`
}

func (VibSample) TableName() string { return "t64_ph_vib_samples" }

type EffAudit struct {
	model.Base
	PlantID           uint      `gorm:"index" json:"plantId"`
	ProfileID         uint      `gorm:"index" json:"profileId"`
	AuditNo           string    `gorm:"size:64" json:"auditNo"`
	FlowM3H           float64   `json:"flowM3H"`
	HeadM             float64   `json:"headM"`
	ShaftPowerKW      float64   `json:"shaftPowerKW"`
	ActualEffPct      float64   `json:"actualEffPct"`
	DesignEffPct      float64   `json:"designEffPct"`
	DecayPct          float64   `json:"decayPct"`
	RecommendOverhaul bool      `json:"recommendOverhaul"`
	AuditedAt         time.Time `json:"auditedAt"`
}

func (EffAudit) TableName() string { return "t64_ph_eff_audits" }

type OverhaulOrder struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	ProfileID   uint       `gorm:"index" json:"profileId"`
	OrderNo     string     `gorm:"size:64" json:"orderNo"`
	TriggerType string     `gorm:"size:32;index" json:"triggerType"`
	Maintainer  string     `gorm:"size:64" json:"maintainer"`
	Verifier    string     `gorm:"size:64" json:"verifier"`
	PostVibMmS  float64    `json:"postVibMmS"`
	PostIsoZone string     `gorm:"size:8" json:"postIsoZone"`
	Status      string     `gorm:"size:32;index" json:"status"`
	ClosedAt    *time.Time `json:"closedAt"`
}

func (OverhaulOrder) TableName() string { return "t64_ph_overhaul_orders" }
