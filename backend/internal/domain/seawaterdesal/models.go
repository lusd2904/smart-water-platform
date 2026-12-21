package seawaterdesal

import (
	"swplatform/internal/model"
	"time"
)

type SwroTrain struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	TrainCode     string  `gorm:"size:48;index" json:"trainCode"`
	TrainName     string  `gorm:"size:128" json:"trainName"`
	CapacityM3Day float64 `json:"capacityM3Day"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (SwroTrain) TableName() string { return "t66_sd_trains" }

type RoLog struct {
	model.Base
	PlantID         uint      `gorm:"index" json:"plantId"`
	TrainID         uint      `gorm:"index" json:"trainId"`
	LogNo           string    `gorm:"size:64;index" json:"logNo"`
	FeedFlowM3H     float64   `json:"feedFlowM3H"`
	PermeateFlowM3H float64   `json:"permeateFlowM3H"`
	FeedTdsMgL      float64   `json:"feedTdsMgL"`
	PermeateTdsMgL  float64   `json:"permeateTdsMgL"`
	PowerKW         float64   `json:"powerKW"`
	DeltaPBar       float64   `json:"deltaPBar"`
	RecoveryPct     float64   `json:"recoveryPct"`
	SaltRejPct      float64   `json:"saltRejPct"`
	SpecEnergyKwhM3 float64   `json:"specEnergyKwhM3"`
	NeedCIP         bool      `json:"needCip"`
	LoggedAt        time.Time `json:"loggedAt"`
}

func (RoLog) TableName() string { return "t66_sd_ro_logs" }

type CipOrder struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	TrainID       uint       `gorm:"index" json:"trainId"`
	RoLogID       uint       `gorm:"index" json:"roLogId"`
	OrderNo       string     `gorm:"size:64;index" json:"orderNo"`
	ChemicalPlan  string     `gorm:"type:text" json:"chemicalPlan"`
	Operator      string     `gorm:"size:64" json:"operator"`
	Verifier      string     `gorm:"size:64" json:"verifier"`
	PostDeltaPBar float64    `json:"postDeltaPBar"`
	Status        string     `gorm:"size:24;index" json:"status"`
	VerifiedAt    *time.Time `json:"verifiedAt"`
}

func (CipOrder) TableName() string { return "t66_sd_cip_orders" }

type BrineDischarge struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	TrainID       uint      `gorm:"index" json:"trainId"`
	DischargeNo   string    `gorm:"size:64;index" json:"dischargeNo"`
	BrineFlowM3H  float64   `json:"brineFlowM3H"`
	ResidualClMgL float64   `json:"residualClMgL"`
	TempRiseC     float64   `json:"tempRiseC"`
	SalinityG_L   float64   `json:"salinityG_L"`
	Operator      string    `gorm:"size:64" json:"operator"`
	DischargedAt  time.Time `json:"dischargedAt"`
}

func (BrineDischarge) TableName() string { return "t66_sd_brine_discharges" }
