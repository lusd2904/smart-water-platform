package limsqc

import (
	"swplatform/internal/model"
	"time"
)

type Instrument struct {
	model.Base
	PlantID              uint       `gorm:"index" json:"plantId"`
	Code                 string     `gorm:"size:64;index" json:"code"`
	Name                 string     `gorm:"size:128" json:"name"`
	VerificationCycleDay int        `json:"verificationCycleDay"`
	NextDueAt            *time.Time `json:"nextDueAt"`
	Status               string     `gorm:"size:16;index" json:"status"`
	Remark               string     `gorm:"type:text" json:"remark"`
}

func (Instrument) TableName() string { return "t62_lq_instruments" }

type CalibrationCurve struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	Name        string     `gorm:"size:128" json:"name"`
	MethodCode  string     `gorm:"size:64" json:"methodCode"`
	PointsJSON  string     `gorm:"type:text" json:"points"`
	Slope       float64    `json:"slope"`
	Intercept   float64    `json:"intercept"`
	R2          float64    `json:"r2"`
	Active      bool       `json:"active"`
	Status      string     `gorm:"size:16;index" json:"status"`
	ActivatedAt *time.Time `json:"activatedAt"`
}

func (CalibrationCurve) TableName() string { return "t62_lq_curves" }

type AnalysisBatch struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	BatchNo         string     `gorm:"size:64;index" json:"batchNo"`
	MethodCode      string     `gorm:"size:64" json:"methodCode"`
	InstrumentID    uint       `gorm:"index" json:"instrumentId"`
	CurveID         uint       `gorm:"index" json:"curveId"`
	Status          string     `gorm:"size:16;index" json:"status"`
	BlankValue      float64    `json:"blankValue"`
	DetectionLimit  float64    `json:"detectionLimit"`
	ParallelA       float64    `json:"parallelA"`
	ParallelB       float64    `json:"parallelB"`
	RPDPercent      float64    `json:"rpdPercent"`
	BaseValue       float64    `json:"baseValue"`
	SpikedValue     float64    `json:"spikedValue"`
	AddedValue      float64    `json:"addedValue"`
	RecoveryPercent float64    `json:"recoveryPercent"`
	CMAReportNo     string     `gorm:"size:96" json:"cmaReportNo"`
	SignedAt        *time.Time `json:"signedAt"`
	SignRemark      string     `gorm:"type:text" json:"signRemark"`
}

func (AnalysisBatch) TableName() string { return "t62_lq_batches" }

type MaterialLedger struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	MaterialType  string     `gorm:"size:16;index" json:"materialType"`
	BatchNo       string     `gorm:"size:64;index" json:"batchNo"`
	Name          string     `gorm:"size:128" json:"name"`
	Concentration float64    `json:"concentration"`
	Unit          string     `gorm:"size:32" json:"unit"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	RemainingQty  float64    `json:"remainingQty"`
	Status        string     `gorm:"size:16;index" json:"status"`
	Remark        string     `gorm:"type:text" json:"remark"`
}

func (MaterialLedger) TableName() string { return "t62_lq_materials" }
