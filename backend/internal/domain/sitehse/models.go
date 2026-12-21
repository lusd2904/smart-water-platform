// Package sitehse 提供智慧工地与安全生产标准化独立领域。
package sitehse

import (
	"swplatform/internal/model"
	"time"
)

type Project struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	Name              string     `gorm:"size:128" json:"name"`
	Kind              string     `gorm:"size:32" json:"kind"`
	Status            string     `gorm:"size:32" json:"status"`
	Expert            string     `gorm:"size:64" json:"expert"`
	Opinion           string     `gorm:"type:text" json:"opinion"`
	ApprovalDoc       string     `gorm:"size:128" json:"approvalDoc"`
	Rectification     string     `gorm:"type:text" json:"rectification"`
	DisplacementLimit float64    `json:"displacementLimit"`
	SettlementLimit   float64    `json:"settlementLimit"`
	WaterLimit        float64    `json:"waterLimit"`
	RectifiedAt       *time.Time `json:"rectifiedAt"`
	RetestedAt        *time.Time `json:"retestedAt"`
}

func (Project) TableName() string { return "t61_sh_projects" }

type Reading struct {
	model.Base
	PlantID      uint      `gorm:"index" json:"plantId"`
	ProjectID    uint      `gorm:"index" json:"projectId"`
	Displacement float64   `json:"displacement"`
	Settlement   float64   `json:"settlement"`
	Water        float64   `json:"water"`
	Exceeded     bool      `json:"exceeded"`
	Retest       bool      `json:"retest"`
	MeasuredAt   time.Time `json:"measuredAt"`
}

func (Reading) TableName() string { return "t61_sh_readings" }

type Environment struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	Location   string  `gorm:"size:128" json:"location"`
	PM10       float64 `json:"pm10"`
	Noise      float64 `json:"noise"`
	PM10Limit  float64 `json:"pm10Limit"`
	NoiseLimit float64 `json:"noiseLimit"`
	SprayOrder string  `gorm:"type:text" json:"sprayOrder"`
	Status     string  `gorm:"size:32" json:"status"`
}

func (Environment) TableName() string { return "t61_sh_environments" }

type Assessment struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	Year       int     `gorm:"index" json:"year"`
	Evaluator  string  `gorm:"size:64" json:"evaluator"`
	ScoresJSON string  `gorm:"type:text" json:"scoresJson"`
	Score      float64 `json:"score"`
	Status     string  `gorm:"size:32" json:"status"`
}

func (Assessment) TableName() string { return "t61_sh_assessments" }

type Issue struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	AssessmentID uint    `gorm:"index" json:"assessmentId"`
	Element      int     `json:"element"`
	Description  string  `gorm:"type:text" json:"description"`
	Deduction    float64 `json:"deduction"`
	Veto         bool    `json:"veto"`
	Owner        string  `gorm:"size:64" json:"owner"`
	Remedy       string  `gorm:"type:text" json:"remedy"`
	Verifier     string  `gorm:"size:64" json:"verifier"`
	Status       string  `gorm:"size:32" json:"status"`
}

func (Issue) TableName() string { return "t61_sh_issues" }

type Review struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	AssessmentID uint    `gorm:"index" json:"assessmentId"`
	Year         int     `json:"year"`
	Score        float64 `json:"score"`
	Reviewer     string  `gorm:"size:64" json:"reviewer"`
	Conclusion   string  `gorm:"type:text" json:"conclusion"`
	Status       string  `gorm:"size:32" json:"status"`
}

func (Review) TableName() string { return "t61_sh_reviews" }
