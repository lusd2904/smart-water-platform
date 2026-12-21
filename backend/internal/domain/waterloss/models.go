// Package waterloss 提供压力管理、降压节水核算与漏点修复验收。
package waterloss

import (
	"swplatform/internal/model"
	"time"
)

type PmzZone struct {
	model.Base
	PlantID         uint    `gorm:"index" json:"plantId"`
	ZoneCode        string  `gorm:"size:64" json:"zoneCode"`
	ZoneName        string  `gorm:"size:128" json:"zoneName"`
	BasePressureMPa float64 `json:"basePressureMPa"`
	BaseLeakM3D     float64 `json:"baseLeakM3D"`
	FavadN1         float64 `json:"favadN1"`
	WorstPointDesc  string  `gorm:"size:255" json:"worstPointDesc"`
	Status          string  `gorm:"size:32" json:"status"`
}

func (PmzZone) TableName() string { return "t63_wl_pmz_zones" }

type PrvSchedule struct {
	model.Base
	PlantID               uint       `gorm:"index" json:"plantId"`
	ZoneID                uint       `gorm:"index" json:"zoneId"`
	ScheduleNo            string     `gorm:"size:64" json:"scheduleNo"`
	WindowLabel           string     `gorm:"size:64" json:"windowLabel"`
	BasePressureMPa       float64    `json:"basePressureMPa"`
	TargetPressureMPa     float64    `json:"targetPressureMPa"`
	WorstPointPressureMPa float64    `json:"worstPointPressureMPa"`
	FavadN1               float64    `json:"favadN1"`
	BaseLeakM3D           float64    `json:"baseLeakM3D"`
	ExpectedSavingM3D     float64    `json:"expectedSavingM3D"`
	Status                string     `gorm:"size:32;index" json:"status"`
	PublishedBy           string     `gorm:"size:64" json:"publishedBy"`
	PublishedAt           *time.Time `json:"publishedAt"`
}

func (PrvSchedule) TableName() string { return "t63_wl_prv_schedules" }

type MnfAlert struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	ZoneID         uint    `gorm:"index" json:"zoneId"`
	AlertNo        string  `gorm:"size:64" json:"alertNo"`
	MonitorDate    string  `gorm:"size:10" json:"monitorDate"`
	GrossMnfM3H    float64 `json:"grossMnfM3H"`
	LegalNightM3H  float64 `json:"legalNightM3H"`
	SuspectLeakM3H float64 `json:"suspectLeakM3H"`
	ThresholdM3H   float64 `json:"thresholdM3H"`
	Status         string  `gorm:"size:32;index" json:"status"`
	Remark         string  `gorm:"type:text" json:"remark"`
}

func (MnfAlert) TableName() string { return "t63_wl_mnf_alerts" }

type LeakRepair struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	ZoneID            uint       `gorm:"index" json:"zoneId"`
	AlertID           uint       `gorm:"uniqueIndex" json:"alertId"`
	RepairNo          string     `gorm:"size:64" json:"repairNo"`
	Location          string     `gorm:"size:255" json:"location"`
	PipeDn            string     `gorm:"size:32" json:"pipeDn"`
	Repairer          string     `gorm:"size:64" json:"repairer"`
	Verifier          string     `gorm:"size:64" json:"verifier"`
	BeforeLeakM3H     float64    `json:"beforeLeakM3H"`
	AfterLeakM3H      *float64   `json:"afterLeakM3H"`
	BeforePressureMPa float64    `json:"beforePressureMPa"`
	AfterPressureMPa  *float64   `json:"afterPressureMPa"`
	SavedLeakM3H      float64    `json:"savedLeakM3H"`
	Status            string     `gorm:"size:32;index" json:"status"`
	VerifiedAt        *time.Time `json:"verifiedAt"`
}

func (LeakRepair) TableName() string { return "t63_wl_leak_repairs" }
