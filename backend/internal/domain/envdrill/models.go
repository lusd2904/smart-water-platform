package envdrill

import (
	"swplatform/internal/model"
	"time"
)

type EnvContingencyPlan struct {
	model.Base
	PlantID      uint       `json:"plantId" gorm:"index"`
	PlanCode     string     `json:"planCode"`
	PlanName     string     `json:"planName"`
	ScenarioType string     `json:"scenarioType"`
	FilingNo     string     `json:"filingNo"`
	EffectiveAt  *time.Time `json:"effectiveAt"`
	ReviewDueAt  *time.Time `json:"reviewDueAt"`
	Status       string     `json:"status"`
}

func (EnvContingencyPlan) TableName() string { return "t70_ed_plans" }

type DrillExercise struct {
	model.Base
	PlantID         uint       `json:"plantId" gorm:"index"`
	PlanID          uint       `json:"planId"`
	DrillNo         string     `json:"drillNo"`
	Topic           string     `json:"topic"`
	Participants    string     `json:"participants"`
	Commander       string     `json:"commander"`
	Organizer       string     `json:"organizer"`
	OrganizerUserID uint       `json:"organizerUserId"`
	Evaluator       string     `json:"evaluator"`
	EvaluatorUserID uint       `json:"evaluatorUserId"`
	Score           float64    `json:"score"`
	Status          string     `json:"status"`
	ArchivedAt      *time.Time `json:"archivedAt"`
}

func (DrillExercise) TableName() string { return "t70_ed_drills" }

type DrillDefect struct {
	model.Base
	PlantID        uint       `json:"plantId" gorm:"index"`
	DrillID        uint       `json:"drillId"`
	DefectDesc     string     `json:"defectDesc"`
	Severity       string     `json:"severity"`
	OwnerName      string     `json:"ownerName"`
	OwnerUserID    uint       `json:"ownerUserId"`
	RectifyAction  string     `json:"rectifyAction"`
	Verifier       string     `json:"verifier"`
	VerifierUserID uint       `json:"verifierUserId"`
	Status         string     `json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (DrillDefect) TableName() string { return "t70_ed_defects" }

type PlanRevision struct {
	model.Base
	PlantID        uint       `json:"plantId" gorm:"index"`
	PlanID         uint       `json:"planId"`
	VersionNo      string     `json:"versionNo"`
	Summary        string     `json:"summary"`
	Drafter        string     `json:"drafter"`
	DrafterUserID  uint       `json:"drafterUserId"`
	Approver       string     `json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (PlanRevision) TableName() string { return "t70_ed_revisions" }
