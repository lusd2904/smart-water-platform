package ruralpipe

import (
	"swplatform/internal/model"
	"time"
)

type RuralPipeSegment struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	SegmentCode string  `gorm:"size:64;uniqueIndex" json:"segmentCode"`
	TownName    string  `gorm:"size:96" json:"townName"`
	VillageName string  `gorm:"size:96" json:"villageName"`
	Material    string  `gorm:"size:64" json:"material"`
	BuryDepthM  float64 `json:"buryDepthM"`
	FreezeRisk  string  `gorm:"size:16;index" json:"freezeRisk"`
	Status      string  `gorm:"size:24;index" json:"status"`
}

func (RuralPipeSegment) TableName() string { return "t74_rp_segments" }

type FreezeCheck struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	SegmentID        uint       `gorm:"index" json:"segmentId"`
	CheckNo          string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	MeasuredDepthM   float64    `json:"measuredDepthM"`
	InsulationIntact bool       `json:"insulationIntact"`
	Passed           bool       `gorm:"index" json:"passed"`
	Inspector        string     `gorm:"size:64" json:"inspector"`
	InspectorUserID  uint       `gorm:"index" json:"inspectorUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `gorm:"index" json:"reviewerUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	CheckedAt        *time.Time `json:"checkedAt"`
	ReviewedAt       *time.Time `json:"reviewedAt"`
	RectifyMeasure   string     `gorm:"type:text" json:"rectifyMeasure"`
}

func (FreezeCheck) TableName() string { return "t74_rp_freeze_checks" }

type BurstRepair struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SegmentID       uint       `gorm:"index" json:"segmentId"`
	RepairNo        string     `gorm:"size:64;uniqueIndex" json:"repairNo"`
	FaultDesc       string     `gorm:"type:text" json:"faultDesc"`
	PressureTestMpa float64    `json:"pressureTestMpa"`
	PressurePassed  bool       `json:"pressurePassed"`
	Operator        string     `gorm:"size:64" json:"operator"`
	OperatorUserID  uint       `gorm:"index" json:"operatorUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	StartedAt       *time.Time `json:"startedAt"`
	RestoredAt      *time.Time `json:"restoredAt"`
}

func (BurstRepair) TableName() string { return "t74_rp_burst_repairs" }

type DroughtPlan struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	PlanNo          string     `gorm:"size:64;uniqueIndex" json:"planNo"`
	VillageName     string     `gorm:"size:96" json:"villageName"`
	SupplySource    string     `gorm:"size:128" json:"supplySource"`
	PlannedM3       float64    `json:"plannedM3"`
	ActualM3        float64    `json:"actualM3"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Closer          string     `gorm:"size:64" json:"closer"`
	CloserUserID    uint       `gorm:"index" json:"closerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
	ClosedAt        *time.Time `json:"closedAt"`
}

func (DroughtPlan) TableName() string { return "t74_rp_drought_plans" }
