package reclaimnet

import (
	"swplatform/internal/model"
	"time"
)

type ReclaimContract struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	ContractNo     string  `gorm:"size:48" json:"contractNo"`
	EnterpriseName string  `gorm:"size:120" json:"enterpriseName"`
	UsageType      string  `gorm:"size:32" json:"usageType"`
	UnitPrice      float64 `json:"unitPrice"`
	QuotaM3Day     float64 `json:"quotaM3Day"`
	SupplyStatus   string  `gorm:"size:24" json:"supplyStatus"`
	Status         string  `gorm:"size:24" json:"status"`
}

func (ReclaimContract) TableName() string { return "t65_rn_contracts" }

type QualityLog struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	ContractID     uint      `gorm:"index" json:"contractId"`
	SampleNo       string    `gorm:"size:48" json:"sampleNo"`
	TurbidityNTU   float64   `json:"turbidityNtu"`
	ConductivityUS float64   `json:"conductivityUs"`
	ResidualClMgL  float64   `json:"residualClMgL"`
	Passed         bool      `json:"passed"`
	FailReason     string    `gorm:"type:text" json:"failReason"`
	SampledAt      time.Time `json:"sampledAt"`
}

func (QualityLog) TableName() string { return "t65_rn_quality_logs" }

type ReturnEvent struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	ContractID    uint       `gorm:"index" json:"contractId"`
	QualityLogID  uint       `json:"qualityLogId"`
	EventNo       string     `gorm:"size:48" json:"eventNo"`
	TriggerReason string     `gorm:"type:text" json:"triggerReason"`
	DivertedM3    float64    `json:"divertedM3"`
	Operator      string     `gorm:"size:80" json:"operator"`
	Approver      string     `gorm:"size:80" json:"approver"`
	ResumeNote    string     `gorm:"type:text" json:"resumeNote"`
	Status        string     `gorm:"size:24" json:"status"`
	TriggeredAt   time.Time  `json:"triggeredAt"`
	ResumedAt     *time.Time `json:"resumedAt"`
}

func (ReturnEvent) TableName() string { return "t65_rn_return_events" }

type CoolingStat struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	ContractID     uint    `gorm:"index" json:"contractId"`
	Period         string  `gorm:"size:16" json:"period"`
	FreshSavedM3   float64 `json:"freshSavedM3"`
	TotalCoolingM3 float64 `json:"totalCoolingM3"`
	ReplaceRatePct float64 `json:"replaceRatePct"`
	TargetRatePct  float64 `json:"targetRatePct"`
	TargetMet      bool    `json:"targetMet"`
}

func (CoolingStat) TableName() string { return "t65_rn_cooling_stats" }
