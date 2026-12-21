package draincarbon

import (
	"swplatform/internal/model"
	"time"
)

// LIDRecord 保存年度监测及汛前维护证据；控制率为百分数。
type LIDRecord struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	Name            string     `gorm:"size:96" json:"name"`
	Kind            string     `gorm:"size:32" json:"kind"`
	Area            string     `gorm:"size:96;index" json:"area"`
	Year            int        `json:"year"`
	AreaM2          float64    `json:"areaM2"`
	ControlledRate  float64    `json:"controlledRate"`
	InflowM3        float64    `json:"inflowM3"`
	RetainedM3      float64    `json:"retainedM3"`
	TargetRate      float64    `json:"targetRate"`
	Status          string     `gorm:"size:24" json:"status"`
	MaintenanceNote string     `gorm:"type:text" json:"maintenanceNote"`
	Maintainer      uint       `json:"maintainer"`
	MaintainedAt    *time.Time `json:"maintainedAt"`
}

func (LIDRecord) TableName() string { return "t61_dc_lid_records" }

// TraceCase 保留参照指纹、现场指纹及实验室和双签证据。
type TraceCase struct {
	model.Base
	PlantID            uint       `gorm:"index" json:"plantId"`
	Household          string     `gorm:"size:96" json:"household"`
	Metal              float64    `json:"metal"`
	Oil                float64    `json:"oil"`
	Conductivity       float64    `json:"conductivity"`
	SampleMetal        float64    `json:"sampleMetal"`
	SampleOil          float64    `json:"sampleOil"`
	SampleConductivity float64    `json:"sampleConductivity"`
	Similarity         float64    `json:"similarity"`
	LabReport          string     `gorm:"size:128" json:"labReport"`
	SampledAt          *time.Time `json:"sampledAt"`
	ReviewerA          uint       `json:"reviewerA"`
	ReviewerB          uint       `json:"reviewerB"`
	Status             string     `gorm:"size:24" json:"status"`
}

func (TraceCase) TableName() string { return "t61_dc_trace_cases" }

// MRVRecord 统一以吨二氧化碳当量核算，光伏仅计上网替代量以避免与购电重复抵扣。
type MRVRecord struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	Period          string     `gorm:"size:16" json:"period"`
	PVKWh           float64    `json:"pvKwh"`
	PVExportKWh     float64    `json:"pvExportKwh"`
	HeatKWh         float64    `json:"heatKwh"`
	CoolKWh         float64    `json:"coolKwh"`
	PumpKWh         float64    `json:"pumpKwh"`
	GridKWh         float64    `json:"gridKwh"`
	GridFactor      float64    `json:"gridFactor"`
	HeatFactor      float64    `json:"heatFactor"`
	CoolFactor      float64    `json:"coolFactor"`
	Scope1          float64    `json:"scope1"`
	Scope2          float64    `json:"scope2"`
	PVAvoided       float64    `json:"pvAvoided"`
	HeatAvoided     float64    `json:"heatAvoided"`
	CoolAvoided     float64    `json:"coolAvoided"`
	Net             float64    `json:"net"`
	Certificate     string     `gorm:"size:96" json:"certificate"`
	CertificateKind string     `gorm:"size:24" json:"certificateKind"`
	Credit          float64    `json:"credit"`
	Evidence        string     `gorm:"type:text" json:"evidence"`
	Locked          bool       `json:"locked"`
	SignedBy        uint       `json:"signedBy"`
	SignedAt        *time.Time `json:"signedAt"`
}

func (MRVRecord) TableName() string { return "t61_dc_mrv_records" }

// CredentialLock 为凭证的永久唯一核销记录，禁止删除或改绑至其他核算单。
type CredentialLock struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	Certificate string  `gorm:"size:96;uniqueIndex" json:"certificate"`
	MRVID       uint    `gorm:"uniqueIndex" json:"mrvId"`
	Kind        string  `gorm:"size:24" json:"kind"`
	Credit      float64 `json:"credit"`
}

func (CredentialLock) TableName() string { return "t61_dc_credential_locks" }
