// Package smartfleet 管理特种车辆调度、油耗对账与维保锁车。
package smartfleet

import (
	"swplatform/internal/model"
	"time"
)

type Vehicle struct {
	model.Base
	PlantID         uint      `gorm:"index" json:"plantId"`
	PlateNo         string    `gorm:"size:32;index" json:"plateNo"`
	VehicleType     string    `gorm:"size:32" json:"vehicleType"`
	StdFuelPer100Km float64   `json:"stdFuelPer100Km"`
	OdometerKm      float64   `json:"odometerKm"`
	InspectionDue   time.Time `json:"inspectionDue"`
	InsuranceDue    time.Time `json:"insuranceDue"`
	FaultLocked     bool      `json:"faultLocked"`
	Status          string    `gorm:"size:32;index" json:"status"`
}

func (Vehicle) TableName() string { return "t63_fl_vehicles" }

type Dispatch struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	VehicleID    uint       `gorm:"index" json:"vehicleId"`
	DispatchNo   string     `gorm:"size:64;uniqueIndex" json:"dispatchNo"`
	Driver       string     `gorm:"size:64" json:"driver"`
	TaskTitle    string     `gorm:"size:128" json:"taskTitle"`
	StartKm      float64    `json:"startKm"`
	EndKm        float64    `json:"endKm"`
	Status       string     `gorm:"size:32;index" json:"status"`
	DispatchedAt time.Time  `json:"dispatchedAt"`
	ReturnedAt   *time.Time `json:"returnedAt"`
}

func (Dispatch) TableName() string { return "t63_fl_dispatches" }

type FuelLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	VehicleID      uint       `gorm:"index" json:"vehicleId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	MileageDeltaKm float64    `json:"mileageDeltaKm"`
	ActualLiters   float64    `json:"actualLiters"`
	TheoryLiters   float64    `json:"theoryLiters"`
	DeviationPct   float64    `json:"deviationPct"`
	Recorder       string     `gorm:"size:64" json:"recorder"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	AuditNote      string     `gorm:"size:1000" json:"auditNote"`
	UnitPrice      float64    `json:"unitPrice"`
	Amount         float64    `json:"amount"`
	Status         string     `gorm:"size:32;index" json:"status"`
	SettledAt      *time.Time `json:"settledAt"`
}

func (FuelLog) TableName() string { return "t63_fl_fuel_logs" }

type MaintRecord struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	VehicleID   uint       `gorm:"index" json:"vehicleId"`
	RecordNo    string     `gorm:"size:64;uniqueIndex" json:"recordNo"`
	MaintType   string     `gorm:"size:32;index" json:"maintType"`
	Description string     `gorm:"type:text" json:"description"`
	Cost        float64    `json:"cost"`
	Closed      bool       `json:"closed"`
	Inspector   string     `gorm:"size:64" json:"inspector"`
	ClosedAt    *time.Time `json:"closedAt"`
}

func (MaintRecord) TableName() string { return "t63_fl_maint_records" }
