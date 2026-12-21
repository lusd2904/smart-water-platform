package waterlab

import (
	"swplatform/internal/model"
	"time"
)

type ProtectionZone struct {
	model.Base
	PlantID          uint    `gorm:"index" json:"plantId"`
	Name             string  `gorm:"size:128" json:"name"`
	Level            string  `gorm:"size:24;index" json:"level"`
	IntakeStatus     string  `gorm:"size:48" json:"intakeStatus"`
	ActiveIncidentID uint    `gorm:"index" json:"activeIncidentId"`
	AreaMu           float64 `json:"areaMu"`
	Address          string  `gorm:"size:240" json:"address"`
}

func (ProtectionZone) TableName() string { return "t63_ws_zones" }

type PatrolIssue struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ZoneID           uint       `gorm:"index" json:"zoneId"`
	IssueNo          string     `gorm:"size:64;index" json:"issueNo"`
	Finding          string     `gorm:"type:text" json:"finding"`
	Violation        bool       `json:"violation"`
	Rectification    string     `gorm:"type:text" json:"rectification"`
	EnforceOrderNo   string     `gorm:"size:64" json:"enforceOrderNo"`
	VerifyConclusion string     `gorm:"type:text" json:"verifyConclusion"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ReportedAt       time.Time  `json:"reportedAt"`
	ClosedAt         *time.Time `json:"closedAt"`
}

func (PatrolIssue) TableName() string { return "t63_ws_patrols" }

type PollutionIncident struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ZoneID           uint       `gorm:"index" json:"zoneId"`
	IncidentNo       string     `gorm:"size:64;index" json:"incidentNo"`
	Pollutant        string     `gorm:"size:64" json:"pollutant"`
	MeasuredVal      float64    `json:"measuredVal"`
	LimitVal         float64    `json:"limitVal"`
	ExceedRatio      float64    `json:"exceedRatio"`
	FlowM3H          float64    `json:"flowM3h"`
	Chemical         string     `gorm:"size:48" json:"chemical"`
	SuggestedDoseKgH float64    `json:"suggestedDoseKgH"`
	RiskLevel        string     `gorm:"size:16;index" json:"riskLevel"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ReportedBy       string     `gorm:"size:64" json:"reportedBy"`
	ReleasedBy       string     `gorm:"size:64" json:"releasedBy"`
	ReportedAt       time.Time  `json:"reportedAt"`
	ReleasedAt       *time.Time `json:"releasedAt"`
}

func (PollutionIncident) TableName() string { return "t63_ws_pollutions" }

type TraceSample struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	IncidentID  uint      `gorm:"index" json:"incidentId"`
	SampleNo    string    `gorm:"size:64;index" json:"sampleNo"`
	Tester      string    `gorm:"size:64;index" json:"tester"`
	MeasuredVal float64   `json:"measuredVal"`
	LimitVal    float64   `json:"limitVal"`
	Passed      bool      `gorm:"index" json:"passed"`
	SampledAt   time.Time `json:"sampledAt"`
}

func (TraceSample) TableName() string { return "t63_ws_trace_samples" }
