package odorcontrol

import (
	"swplatform/internal/model"
	"time"
)

type OdorUnit struct {
	model.Base
	PlantID     uint   `gorm:"index" json:"plantId"`
	UnitCode    string `gorm:"size:64;index" json:"unitCode"`
	UnitName    string `gorm:"size:128" json:"unitName"`
	ProcessType string `gorm:"size:32" json:"processType"`
	Status      string `gorm:"size:24;index" json:"status"`
}

func (OdorUnit) TableName() string { return "t67_od_units" }

type MonitorLog struct {
	model.Base
	PlantID           uint      `gorm:"index" json:"plantId"`
	UnitID            uint      `gorm:"index" json:"unitId"`
	LogNo             string    `gorm:"size:64;index" json:"logNo"`
	H2SMgM3           float64   `json:"h2sMgM3"`
	NH3MgM3           float64   `json:"nh3MgM3"`
	OdorDimensionless float64   `json:"odorDimensionless"`
	Passed            bool      `gorm:"index" json:"passed"`
	FailReason        string    `gorm:"type:text" json:"failReason"`
	MonitoredAt       time.Time `gorm:"index" json:"monitoredAt"`
}

func (MonitorLog) TableName() string { return "t67_od_monitor_logs" }

type CarbonReplace struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	UnitID       uint       `gorm:"index" json:"unitId"`
	MonitorLogID uint       `gorm:"index" json:"monitorLogId"`
	OrderNo      string     `gorm:"size:64;index" json:"orderNo"`
	CertNo       string     `gorm:"size:96" json:"certNo"`
	Operator     string     `gorm:"size:64" json:"operator"`
	Verifier     string     `gorm:"size:64" json:"verifier"`
	Status       string     `gorm:"size:16;index" json:"status"`
	CreatedAt    time.Time  `json:"createdAt"`
	VerifiedAt   *time.Time `json:"verifiedAt"`
}

func (CarbonReplace) TableName() string { return "t67_od_carbon_replaces" }

type OdorComplaint struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	UnitID       uint       `gorm:"index" json:"unitId"`
	ComplaintNo  string     `gorm:"size:64;index" json:"complaintNo"`
	LocationDesc string     `gorm:"size:240" json:"locationDesc"`
	MeasureDesc  string     `gorm:"type:text" json:"measureDesc"`
	Satisfaction string     `gorm:"size:16" json:"satisfaction"`
	Handler      string     `gorm:"size:64" json:"handler"`
	Reviewer     string     `gorm:"size:64" json:"reviewer"`
	Status       string     `gorm:"size:16;index" json:"status"`
	ClosedAt     *time.Time `json:"closedAt"`
}

func (OdorComplaint) TableName() string { return "t67_od_complaints" }
