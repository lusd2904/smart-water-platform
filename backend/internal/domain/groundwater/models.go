package groundwater

import (
	"time"

	"swplatform/internal/model"
)

type MonitorWell struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	WellCode      string     `gorm:"size:48;index" json:"wellCode"`
	WellName      string     `gorm:"size:128" json:"wellName"`
	ControlDepthM float64    `json:"controlDepthM"`
	AnnualQuotaM3 float64    `json:"annualQuotaM3"`
	UsedQuotaM3   float64    `json:"usedQuotaM3"`
	Status        string     `gorm:"size:24;index" json:"status"`
	LockedAt      *time.Time `json:"lockedAt"`
}

func (MonitorWell) TableName() string { return "t67_gw_wells" }

type LevelLog struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	WellID         uint      `gorm:"index" json:"wellId"`
	LogNo          string    `gorm:"size:64;index" json:"logNo"`
	MeasuredDepthM float64   `json:"measuredDepthM"`
	AlertLevel     string    `gorm:"size:24;index" json:"alertLevel"`
	ObservedAt     time.Time `json:"observedAt"`
}

func (LevelLog) TableName() string { return "t67_gw_level_logs" }

type ExtractQuota struct {
	model.Base
	PlantID    uint      `gorm:"index" json:"plantId"`
	WellID     uint      `gorm:"index" json:"wellId"`
	RecordNo   string    `gorm:"size:64;index" json:"recordNo"`
	ExtractM3  float64   `json:"extractM3"`
	Operator   string    `gorm:"size:64" json:"operator"`
	RecordedAt time.Time `json:"recordedAt"`
}

func (ExtractQuota) TableName() string { return "t67_gw_extract_quotas" }

type RechargeLog struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	WellID         uint      `gorm:"index" json:"wellId"`
	RechargeNo     string    `gorm:"size:64;index" json:"rechargeNo"`
	RechargeM3     float64   `json:"rechargeM3"`
	TurbidityNTU   float64   `json:"turbidityNtu"`
	QualityPassed  bool      `json:"qualityPassed"`
	BalanceRatePct float64   `json:"balanceRatePct"`
	Operator       string    `gorm:"size:64" json:"operator"`
	RechargedAt    time.Time `json:"rechargedAt"`
}

func (RechargeLog) TableName() string { return "t67_gw_recharge_logs" }
