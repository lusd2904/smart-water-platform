package pipelineops

import (
	"swplatform/internal/model"
	"time"
)

type ExcavationPermit struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	PermitNo    string    `gorm:"size:64;index" json:"permitNo"`
	ProjectName string    `gorm:"size:160" json:"projectName"`
	RoadSection string    `gorm:"size:160" json:"roadSection"`
	PipeBriefed string    `gorm:"type:text" json:"pipeBriefed"`
	Builder     string    `gorm:"size:64" json:"builder"`
	Supervisor  string    `gorm:"size:64" json:"supervisor"`
	StartDate   time.Time `json:"startDate"`
	EndDate     time.Time `json:"endDate"`
	Status      string    `gorm:"size:16;index" json:"status"`
}

func (ExcavationPermit) TableName() string { return "t64_po_excavations" }

type PressureTest struct {
	model.Base
	PlantID           uint      `gorm:"index" json:"plantId"`
	ExcavationID      uint      `gorm:"index" json:"excavationId"`
	TestNo            string    `gorm:"size:64;index" json:"testNo"`
	PipeSection       string    `gorm:"size:160" json:"pipeSection"`
	DesignPressureMPa float64   `json:"designPressureMPa"`
	TestPressureMPa   float64   `json:"testPressureMPa"`
	Drop10MinMPa      float64   `json:"drop10MinMPa"`
	Passed            bool      `gorm:"index" json:"passed"`
	Tester            string    `gorm:"size:64" json:"tester"`
	TestedAt          time.Time `json:"testedAt"`
}

func (PressureTest) TableName() string { return "t64_po_pressure_tests" }

type WatertightTest struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	ExcavationID   uint      `gorm:"index" json:"excavationId"`
	TestNo         string    `gorm:"size:64;index" json:"testNo"`
	PipeSection    string    `gorm:"size:160" json:"pipeSection"`
	AllowedLeakM3  float64   `json:"allowedLeakM3"`
	MeasuredLeakM3 float64   `json:"measuredLeakM3"`
	Passed         bool      `gorm:"index" json:"passed"`
	Tester         string    `gorm:"size:64" json:"tester"`
	TestedAt       time.Time `json:"testedAt"`
}

func (WatertightTest) TableName() string { return "t64_po_watertight_tests" }

type GisIntake struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	TestType    string     `gorm:"size:16;index" json:"testType"`
	TestID      uint       `gorm:"index" json:"testId"`
	SegmentCode string     `gorm:"size:64" json:"segmentCode"`
	Builder     string     `gorm:"size:64" json:"builder"`
	Supervisor  string     `gorm:"size:64" json:"supervisor"`
	Status      string     `gorm:"size:16;index" json:"status"`
	IngestedAt  *time.Time `json:"ingestedAt"`
}

func (GisIntake) TableName() string { return "t64_po_gis_intakes" }
