package smartvalve

import (
	"swplatform/internal/model"
	"time"
)

type ValveAsset struct {
	model.Base
	PlantID           uint    `gorm:"index;not null" json:"plantId"`
	AssetCode         string  `gorm:"size:64;not null" json:"assetCode"`
	AssetName         string  `gorm:"size:120;not null" json:"assetName"`
	AssetType         string  `gorm:"size:32;not null;index" json:"assetType"`
	Location          string  `gorm:"size:200" json:"location"`
	DesignPressureMPa float64 `json:"designPressureMpa"`
	Status            string  `gorm:"size:32;index" json:"status"`
}

func (ValveAsset) TableName() string { return "t68_sv_assets" }

type HammerEvent struct {
	model.Base
	PlantID         uint      `gorm:"index;not null" json:"plantId"`
	AssetID         uint      `gorm:"index;not null" json:"assetId"`
	EventNo         string    `gorm:"size:64;not null" json:"eventNo"`
	PeakPressureMPa float64   `json:"peakPressureMpa"`
	DurationSec     float64   `json:"durationSec"`
	AlertLevel      string    `gorm:"size:24;index" json:"alertLevel"`
	Operator        string    `gorm:"size:80" json:"operator"`
	ObservedAt      time.Time `json:"observedAt"`
}

func (HammerEvent) TableName() string { return "t68_sv_hammer_events" }

type HydrantCheck struct {
	model.Base
	PlantID           uint      `gorm:"index;not null" json:"plantId"`
	AssetID           uint      `gorm:"index;not null" json:"assetId"`
	CheckNo           string    `gorm:"size:64;not null" json:"checkNo"`
	StaticPressureMPa float64   `json:"staticPressureMpa"`
	HasLeak           bool      `json:"hasLeak"`
	SuspectTheft      bool      `json:"suspectTheft"`
	Inspector         string    `gorm:"size:80" json:"inspector"`
	Passed            bool      `json:"passed"`
	FailReason        string    `gorm:"type:text" json:"failReason"`
	CheckedAt         time.Time `json:"checkedAt"`
}

func (HydrantCheck) TableName() string { return "t68_sv_hydrant_checks" }

type ValveWorkOrder struct {
	model.Base
	PlantID      uint       `gorm:"index;not null" json:"plantId"`
	AssetID      uint       `gorm:"index;not null" json:"assetId"`
	OrderNo      string     `gorm:"size:64;not null" json:"orderNo"`
	OrderType    string     `gorm:"size:32;not null;index" json:"orderType"`
	TriggerRefNo string     `gorm:"size:64" json:"triggerRefNo"`
	Operator     string     `gorm:"size:80" json:"operator"`
	Verifier     string     `gorm:"size:80" json:"verifier"`
	CheckNote    string     `gorm:"type:text" json:"checkNote"`
	Status       string     `gorm:"size:24;index" json:"status"`
	ClosedAt     *time.Time `json:"closedAt"`
}

func (ValveWorkOrder) TableName() string { return "t68_sv_work_orders" }
