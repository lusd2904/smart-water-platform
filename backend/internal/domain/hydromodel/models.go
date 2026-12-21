package hydromodel

import "time"

type ThreeLineRun struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	PlantID           uint      `gorm:"index;not null" json:"plantId"`
	Name              string    `gorm:"size:120;not null" json:"name"`
	RadarCoverage     float64   `json:"radarCoverage"`
	RainGaugeOnline   float64   `json:"rainGaugeOnline"`
	HydroQC           float64   `json:"hydroQc"`
	Threshold         float64   `json:"threshold"`
	RainMM            float64   `json:"rainMm"`
	RunoffCoefficient float64   `json:"runoffCoefficient"`
	RunoffMM          float64   `json:"runoffMm"`
	Status            string    `gorm:"size:24;index" json:"status"`
	Published         bool      `json:"published"`
	CreatedAt         time.Time `json:"createdAt"`
}

func (ThreeLineRun) TableName() string { return "t60_hy_three_line_runs" }

type XAJScenario struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	PlantID           uint      `gorm:"index;not null" json:"plantId"`
	Name              string    `gorm:"size:120;not null" json:"name"`
	AreaKM2           float64   `json:"areaKm2"`
	InitialRainMM     float64   `json:"initialRainMm"`
	EvapMM            float64   `json:"evapMm"`
	StorageMM         float64   `json:"storageMm"`
	RunoffCoefficient float64   `json:"runoffCoefficient"`
	PeakM3S           float64   `json:"peakM3s"`
	VolumeM3          float64   `json:"volumeM3"`
	InundationKM2     float64   `json:"inundationKm2"`
	Population        int       `json:"population"`
	Reviewed          bool      `json:"reviewed"`
	ReviewedBy        string    `gorm:"size:120" json:"reviewedBy"`
	EvacuationBasis   bool      `json:"evacuationBasis"`
	CreatedAt         time.Time `json:"createdAt"`
}

func (XAJScenario) TableName() string { return "t60_hy_xaj_scenarios" }

type WaterQuota struct {
	ID         uint     `gorm:"primaryKey" json:"id"`
	PlantID    uint     `gorm:"index;not null" json:"plantId"`
	Name       string   `gorm:"size:120" json:"name"`
	QuotaM3    float64  `json:"quotaM3"`
	BalanceM3  float64  `json:"balanceM3"`
	MeterM3    *float64 `json:"meterM3"`
	MeterValid bool     `json:"meterValid"`
}

func (WaterQuota) TableName() string { return "t60_hy_water_quotas" }

type WaterTaxAssessment struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	PlantID   uint    `gorm:"index;not null" json:"plantId"`
	QuotaID   uint    `gorm:"index" json:"quotaId"`
	MeterM3   float64 `json:"meterM3"`
	TaxRate   float64 `json:"taxRate"`
	TaxAmount float64 `json:"taxAmount"`
	Status    string  `gorm:"size:24" json:"status"`
}

func (WaterTaxAssessment) TableName() string { return "t60_hy_tax_assessments" }

type WaterTrade struct {
	ID          uint    `gorm:"primaryKey" json:"id"`
	PlantID     uint    `gorm:"index;not null" json:"plantId"`
	FromQuotaID uint    `json:"fromQuotaId"`
	ToQuotaID   uint    `json:"toQuotaId"`
	VolumeM3    float64 `json:"volumeM3"`
	Approved    bool    `json:"approved"`
	Status      string  `gorm:"size:24" json:"status"`
}

func (WaterTrade) TableName() string { return "t60_hy_water_trades" }

type TermiteHazard struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	PlantID    uint   `gorm:"index;not null" json:"plantId"`
	DamSection string `gorm:"size:120" json:"damSection"`
	AntTrail   string `gorm:"type:text" json:"antTrail"`
	RiskLevel  string `gorm:"size:24;index" json:"riskLevel"`
	Owner      string `gorm:"size:120" json:"owner"`
	Dispatched bool   `json:"dispatched"`
	Rechecked  bool   `json:"rechecked"`
	Closed     bool   `json:"closed"`
}

func (TermiteHazard) TableName() string { return "t60_hy_termite_hazards" }

type RuralServiceArea struct {
	ID      uint   `gorm:"primaryKey" json:"id"`
	PlantID uint   `gorm:"index;not null" json:"plantId"`
	County  string `gorm:"size:120" json:"county"`
	Name    string `gorm:"size:120" json:"name"`
	Assets  string `gorm:"type:text" json:"assets"`
}

func (RuralServiceArea) TableName() string { return "t60_ru_service_areas" }

type RuralOutageCase struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	PlantID        uint       `gorm:"index;not null" json:"plantId"`
	AreaID         uint       `json:"areaId"`
	Status         string     `gorm:"size:24" json:"status"`
	RestoredAt     *time.Time `json:"restoredAt"`
	WaterQualityOK bool       `json:"waterQualityOk"`
}

func (RuralOutageCase) TableName() string { return "t60_ru_outage_cases" }

type ReuseBatch struct {
	ID             uint   `gorm:"primaryKey" json:"id"`
	PlantID        uint   `gorm:"index;not null" json:"plantId"`
	Name           string `gorm:"size:120" json:"name"`
	EffluentTest   string `gorm:"type:text" json:"effluentTest"`
	UseLimitOK     bool   `json:"useLimitOk"`
	ReceiverSigned bool   `json:"receiverSigned"`
	Status         string `gorm:"size:24" json:"status"`
}

func (ReuseBatch) TableName() string { return "t60_ru_reuse_batches" }
