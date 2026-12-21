package rainstorage

import (
	"swplatform/internal/model"
	"time"
)

type StorageTank struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	TankCode      string     `gorm:"size:64;index" json:"tankCode"`
	Name          string     `gorm:"size:128" json:"name"`
	CapacityM3    float64    `json:"capacityM3"`
	CurrentVolM3  float64    `json:"currentVolM3"`
	LevelPct      float64    `json:"levelPct"`
	InflowCODMgL  float64    `json:"inflowCodMgL"`
	InflowSSMgL   float64    `json:"inflowSsMgL"`
	Status        string     `gorm:"size:24;index" json:"status"`
	LastVacatedAt *time.Time `json:"lastVacatedAt"`
}

func (StorageTank) TableName() string { return "t73_rst_tanks" }

type CaptureEvent struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	TankID       uint       `gorm:"index" json:"tankId"`
	EventNo      string     `gorm:"size:64;index" json:"eventNo"`
	RainMM       float64    `json:"rainMM"`
	InflowM3     float64    `json:"inflowM3"`
	CapturedM3   float64    `json:"capturedM3"`
	OverflowM3   float64    `json:"overflowM3"`
	ReducedCODKg float64    `json:"reducedCODKg"`
	ReducedSSKg  float64    `json:"reducedSSKg"`
	OccurredAt   *time.Time `json:"occurredAt"`
	Recorder     string     `gorm:"size:64" json:"recorder"`
	UserID       uint       `gorm:"index" json:"userId"`
}

func (CaptureEvent) TableName() string { return "t73_rst_capture_events" }

type DrainOrder struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	TankID           uint       `gorm:"index" json:"tankId"`
	OrderNo          string     `gorm:"size:64;index" json:"orderNo"`
	TargetPlant      string     `gorm:"size:128" json:"targetPlant"`
	PlantMarginM3    float64    `json:"plantMarginM3"`
	DrainVolM3       float64    `json:"drainVolM3"`
	Dispatcher       string     `gorm:"size:64" json:"dispatcher"`
	DispatcherUserID uint       `gorm:"index" json:"dispatcherUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `gorm:"index" json:"reviewerUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ExecutedAt       *time.Time `json:"executedAt"`
}

func (DrainOrder) TableName() string { return "t73_rst_drain_orders" }

type FlushRecord struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	TankID            uint       `gorm:"index" json:"tankId"`
	FlushNo           string     `gorm:"size:64;index" json:"flushNo"`
	SludgeTon         float64    `json:"sludgeTon"`
	PostFlushLevelPct float64    `json:"postFlushLevelPct"`
	Executor          string     `gorm:"size:64" json:"executor"`
	ExecutorUserID    uint       `gorm:"index" json:"executorUserId"`
	Reviewer          string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID    uint       `gorm:"index" json:"reviewerUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	AcceptedAt        *time.Time `json:"acceptedAt"`
}

func (FlushRecord) TableName() string { return "t73_rst_flush_records" }
