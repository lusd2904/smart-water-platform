package smartmeter

import (
	"swplatform/internal/model"
	"time"
)

type MeterDevice struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	MeterCode   string    `gorm:"size:64;index" json:"meterCode"`
	Protocol    string    `gorm:"size:16" json:"protocol"`
	DnMM        int       `json:"dnMM"`
	BatteryVolt float64   `json:"batteryVolt"`
	VerifyDue   time.Time `json:"verifyDue"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	Status      string    `gorm:"size:16;index" json:"status"`
}

func (MeterDevice) TableName() string { return "t64_sm_devices" }

type MeterAlert struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	MeterID      uint    `gorm:"index" json:"meterId"`
	AlertNo      string  `gorm:"size:64;index" json:"alertNo"`
	AlertType    string  `gorm:"size:24" json:"alertType"`
	ReadingVolt  float64 `json:"readingVolt"`
	OfflineHours int     `json:"offlineHours"`
	Severity     string  `gorm:"size:16;index" json:"severity"`
	Status       string  `gorm:"size:16;index" json:"status"`
	Remark       string  `gorm:"type:text" json:"remark"`
}

func (MeterAlert) TableName() string { return "t64_sm_alerts" }

type ReplaceOrder struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	OldMeterID      uint       `gorm:"index" json:"oldMeterId"`
	OrderNo         string     `gorm:"size:64;index" json:"orderNo"`
	NewMeterCode    string     `gorm:"size:64" json:"newMeterCode"`
	NewVerifyCertNo string     `gorm:"size:64" json:"newVerifyCertNo"`
	OldEndIndex     float64    `json:"oldEndIndex"`
	NewStartIndex   float64    `json:"newStartIndex"`
	Installer       string     `gorm:"size:64" json:"installer"`
	Status          string     `gorm:"size:16;index" json:"status"`
	CompletedAt     *time.Time `json:"completedAt"`
}

func (ReplaceOrder) TableName() string { return "t64_sm_replace_orders" }

type CommStat struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	AreaName    string  `gorm:"size:96" json:"areaName"`
	Period      string  `gorm:"size:24" json:"period"`
	TotalCount  int     `json:"totalCount"`
	OnlineCount int     `json:"onlineCount"`
	CommRatePct float64 `json:"commRatePct"`
	TargetMet   bool    `json:"targetMet"`
}

func (CommStat) TableName() string { return "t64_sm_comm_stats" }
