package dredgesludge

import (
	"swplatform/internal/model"
	"time"
)

type DredgeProject struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	ProjectNo     string  `gorm:"size:64;index" json:"projectNo"`
	WaterbodyName string  `gorm:"size:128" json:"waterbodyName"`
	TargetVolM3   float64 `json:"targetVolM3"`
	ActualVolM3   float64 `json:"actualVolM3"`
	Method        string  `gorm:"size:24" json:"method"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (DredgeProject) TableName() string { return "t65_ds_projects" }

type DewaterBatch struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ProjectID      uint       `gorm:"index" json:"projectId"`
	BatchNo        string     `gorm:"size:64;index" json:"batchNo"`
	InWetWeightT   float64    `json:"inWetWeightT"`
	InMoisturePct  float64    `json:"inMoisturePct"`
	OutMoisturePct float64    `json:"outMoisturePct"`
	DrySolidT      float64    `json:"drySolidT"`
	OutWetWeightT  float64    `json:"outWetWeightT"`
	Status         string     `gorm:"size:24;index" json:"status"`
	SampledAt      *time.Time `json:"sampledAt"`
}

func (DewaterBatch) TableName() string { return "t65_ds_dewater_batches" }

type DisposalSite struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	SiteCode  string  `gorm:"size:48;index" json:"siteCode"`
	SiteName  string  `gorm:"size:128" json:"siteName"`
	SiteType  string  `gorm:"size:24" json:"siteType"`
	TotalCapT float64 `json:"totalCapT"`
	UsedCapT  float64 `json:"usedCapT"`
	Status    string  `gorm:"size:24;index" json:"status"`
}

func (DisposalSite) TableName() string { return "t65_ds_disposal_sites" }

type HaulManifest struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	BatchID     uint       `gorm:"index" json:"batchId"`
	SiteID      uint       `gorm:"index" json:"siteId"`
	ManifestNo  string     `gorm:"size:64;index" json:"manifestNo"`
	VehicleNo   string     `gorm:"size:32" json:"vehicleNo"`
	SendWeightT float64    `json:"sendWeightT"`
	RecvWeightT float64    `json:"recvWeightT"`
	DiffPct     float64    `json:"diffPct"`
	Operator    string     `gorm:"size:64" json:"operator"`
	Reviewer    string     `gorm:"size:64" json:"reviewer"`
	DiffNote    string     `gorm:"type:text" json:"diffNote"`
	Status      string     `gorm:"size:24;index" json:"status"`
	SettledAt   *time.Time `json:"settledAt"`
}

func (HaulManifest) TableName() string { return "t65_ds_haul_manifests" }
