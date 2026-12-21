package piperehab

import (
	"swplatform/internal/model"
	"time"
)

type RehabProject struct {
	model.Base
	PlantID         uint    `gorm:"index" json:"plantId"`
	ProjectNo       string  `gorm:"size:64" json:"projectNo"`
	PipeSegmentCode string  `gorm:"size:64" json:"pipeSegmentCode"`
	DefectLevel     int     `json:"defectLevel"`
	Method          string  `gorm:"size:32" json:"method"`
	LengthM         float64 `json:"lengthM"`
	Status          string  `gorm:"size:32" json:"status"`
}

func (RehabProject) TableName() string { return "t69_pr_projects" }

type GasCheck struct {
	model.Base
	PlantID    uint      `gorm:"index" json:"plantId"`
	ProjectID  uint      `gorm:"index" json:"projectId"`
	CheckNo    string    `gorm:"size:64" json:"checkNo"`
	O2Pct      float64   `json:"o2Pct"`
	H2SPpm     float64   `json:"h2sPpm"`
	CH4LelPct  float64   `json:"ch4LelPct"`
	COPpm      float64   `json:"coPpm"`
	Tester     string    `gorm:"size:64" json:"tester"`
	Passed     bool      `json:"passed"`
	FailReason string    `gorm:"type:text" json:"failReason"`
	CheckedAt  time.Time `json:"checkedAt"`
}

func (GasCheck) TableName() string { return "t69_pr_gas_checks" }

type EntryPermit struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ProjectID       uint       `gorm:"index" json:"projectId"`
	PermitNo        string     `gorm:"size:64" json:"permitNo"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:32" json:"status"`
	IssuedAt        *time.Time `json:"issuedAt"`
}

func (EntryPermit) TableName() string { return "t69_pr_entry_permits" }

type RehabAcceptance struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ProjectID        uint       `gorm:"index" json:"projectId"`
	AcceptNo         string     `gorm:"size:64" json:"acceptNo"`
	WaterTightPassed bool       `json:"waterTightPassed"`
	CctvPassed       bool       `json:"cctvPassed"`
	Operator         string     `gorm:"size:64" json:"operator"`
	OperatorUserID   uint       `json:"operatorUserId"`
	Verifier         string     `gorm:"size:64" json:"verifier"`
	VerifierUserID   uint       `json:"verifierUserId"`
	Note             string     `gorm:"type:text" json:"note"`
	Status           string     `gorm:"size:32" json:"status"`
	ClosedAt         *time.Time `json:"closedAt"`
}

func (RehabAcceptance) TableName() string { return "t69_pr_acceptances" }
