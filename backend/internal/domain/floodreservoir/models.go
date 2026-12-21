package floodreservoir

import (
	"swplatform/internal/model"
	"time"
)

type ReservoirAsset struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	ResCode       string  `gorm:"size:48;index" json:"resCode"`
	ResName       string  `gorm:"size:128" json:"resName"`
	FloodLimitM   float64 `json:"floodLimitM"`
	CurrentLevelM float64 `json:"currentLevelM"`
	TotalCapWanM3 float64 `json:"totalCapWanM3"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (ReservoirAsset) TableName() string { return "t68_fr_reservoirs" }

type PreReleaseCalc struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	ReservoirID   uint      `gorm:"index" json:"reservoirId"`
	CalcNo        string    `gorm:"size:64;index" json:"calcNo"`
	InflowM3S     float64   `json:"inflowM3S"`
	OutflowM3S    float64   `json:"outflowM3S"`
	DurationHours float64   `json:"durationHours"`
	VacatedWanM3  float64   `json:"vacatedWanM3"`
	Operator      string    `gorm:"size:64" json:"operator"`
	CalculatedAt  time.Time `json:"calculatedAt"`
}

func (PreReleaseCalc) TableName() string { return "t68_fr_pre_releases" }

type DispatchOrder struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ReservoirID      uint       `gorm:"index" json:"reservoirId"`
	OrderNo          string     `gorm:"size:64;index" json:"orderNo"`
	TargetOutflowM3S float64    `json:"targetOutflowM3S"`
	Reason           string     `gorm:"type:text" json:"reason"`
	Drafter          string     `gorm:"size:64" json:"drafter"`
	DrafterUserID    uint       `gorm:"index" json:"drafterUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `gorm:"index" json:"reviewerUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	IssuedAt         *time.Time `json:"issuedAt"`
}

func (DispatchOrder) TableName() string { return "t68_fr_dispatch_orders" }

type DownstreamAck struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	OrderID       uint       `gorm:"index" json:"orderId"`
	AckNo         string     `gorm:"size:64;index" json:"ackNo"`
	TownName      string     `gorm:"size:128" json:"townName"`
	ContactPerson string     `gorm:"size:64" json:"contactPerson"`
	AckNote       string     `gorm:"type:text" json:"ackNote"`
	Status        string     `gorm:"size:24;index" json:"status"`
	AckedAt       *time.Time `json:"ackedAt"`
}

func (DownstreamAck) TableName() string { return "t68_fr_downstream_acks" }
