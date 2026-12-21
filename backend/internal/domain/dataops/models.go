package dataops

import (
	"swplatform/internal/model"
	"time"
)

type DataPipelineSla struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	PipelineCode string  `gorm:"size:64;index" json:"pipelineCode"`
	PipelineName string  `gorm:"size:128" json:"pipelineName"`
	Layer        string  `gorm:"size:8" json:"layer"`
	SlaMinutes   int     `json:"slaMinutes"`
	MinScore     float64 `json:"minScore"`
	Status       string  `gorm:"size:16;index" json:"status"`
}

func (DataPipelineSla) TableName() string { return "t71_dq_pipelines" }

type QualityCheckRun struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	PipelineID  uint       `gorm:"index" json:"pipelineId"`
	RunNo       string     `gorm:"size:64;index" json:"runNo"`
	RowCount    int64      `json:"rowCount"`
	NullRatePct float64    `json:"nullRatePct"`
	DupKeyCount int        `json:"dupKeyCount"`
	OnTimePct   float64    `json:"onTimePct"`
	Score       float64    `json:"score"`
	Passed      bool       `json:"passed"`
	ExecutedAt  *time.Time `json:"executedAt"`
}

func (QualityCheckRun) TableName() string { return "t71_dq_runs" }

type QualityIncident struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PipelineID     uint       `gorm:"index" json:"pipelineId"`
	RunID          uint       `gorm:"index" json:"runId"`
	IncidentNo     string     `gorm:"size:64;index" json:"incidentNo"`
	RootCause      string     `gorm:"size:32" json:"rootCause"`
	OwnerName      string     `gorm:"size:64" json:"ownerName"`
	OwnerUserID    uint       `json:"ownerUserId"`
	RectifyAction  string     `gorm:"type:text" json:"rectifyAction"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `json:"verifierUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (QualityIncident) TableName() string { return "t71_dq_incidents" }

type PipelineRelease struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	PipelineID      uint       `gorm:"index" json:"pipelineId"`
	ReleaseNo       string     `gorm:"size:64;index" json:"releaseNo"`
	Reason          string     `gorm:"type:text" json:"reason"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:16;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (PipelineRelease) TableName() string { return "t71_dq_releases" }
