package aigovern

import (
	"swplatform/internal/model"
	"time"
)

type AiModelRegistry struct {
	model.Base
	PlantID   uint   `gorm:"index;not null" json:"plantId"`
	ModelCode string `gorm:"size:64;index" json:"modelCode"`
	ModelName string `gorm:"size:120" json:"modelName"`
	Scenario  string `gorm:"size:32" json:"scenario"`
	VersionNo string `gorm:"size:64" json:"versionNo"`
	FilingNo  string `gorm:"size:64" json:"filingNo"`
	Status    string `gorm:"size:24;index" json:"status"`
}

func (AiModelRegistry) TableName() string { return "t71_ai_models" }

type ModelEvalReport struct {
	model.Base
	PlantID         uint       `gorm:"index;not null" json:"plantId"`
	ModelID         uint       `gorm:"index;not null" json:"modelId"`
	EvalNo          string     `gorm:"size:64" json:"evalNo"`
	MapePct         float64    `json:"mapePct"`
	RecallPct       float64    `json:"recallPct"`
	RedTeamPassed   bool       `json:"redTeamPassed"`
	Passed          bool       `json:"passed"`
	Evaluator       string     `gorm:"size:64" json:"evaluator"`
	EvaluatorUserID uint       `json:"evaluatorUserId"`
	EvaluatedAt     *time.Time `json:"evaluatedAt"`
}

func (ModelEvalReport) TableName() string { return "t71_ai_evals" }

type RolloutDecision struct {
	model.Base
	PlantID         uint       `gorm:"index;not null" json:"plantId"`
	ModelID         uint       `gorm:"index;not null" json:"modelId"`
	DecisionNo      string     `gorm:"size:64" json:"decisionNo"`
	TrafficPct      int        `json:"trafficPct"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (RolloutDecision) TableName() string { return "t71_ai_rollouts" }

type CircuitBreakEvent struct {
	model.Base
	PlantID         uint       `gorm:"index;not null" json:"plantId"`
	ModelID         uint       `gorm:"index;not null" json:"modelId"`
	EventNo         string     `gorm:"size:64" json:"eventNo"`
	DriftMetric     float64    `json:"driftMetric"`
	Reason          string     `gorm:"size:255" json:"reason"`
	Operator        string     `gorm:"size:64" json:"operator"`
	OperatorUserID  uint       `json:"operatorUserId"`
	RollbackVersion string     `gorm:"size:64" json:"rollbackVersion"`
	Status          string     `gorm:"size:24;index" json:"status"`
	TriggeredAt     *time.Time `json:"triggeredAt"`
}

func (CircuitBreakEvent) TableName() string { return "t71_ai_breakers" }
