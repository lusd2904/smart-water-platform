// Package hrtalent 提供人力资质、排班与计件津贴业务。
package hrtalent

import (
	"swplatform/internal/model"
	"time"
)

type Certificate struct {
	model.Base
	PlantID          uint      `gorm:"index" json:"plantId"`
	PersonName       string    `gorm:"size:64" json:"personName"`
	CertificateType  string    `gorm:"size:64" json:"certificateType"`
	CertificateNo    string    `gorm:"size:64" json:"certificateNo"`
	IssuingAuthority string    `gorm:"size:128" json:"issuingAuthority"`
	ValidUntil       time.Time `json:"validUntil"`
	Status           string    `gorm:"size:32" json:"status"`
	RemainingDays    int       `gorm:"-" json:"remainingDays"`
}

func (Certificate) TableName() string { return "t62_hr_certificates" }

type Shift struct {
	model.Base
	PlantID    uint      `gorm:"index" json:"plantId"`
	PersonName string    `gorm:"size:64;index" json:"personName"`
	JobName    string    `gorm:"size:128" json:"jobName"`
	IsSpecial  bool      `json:"isSpecial"`
	StartAt    time.Time `json:"startAt"`
	EndAt      time.Time `json:"endAt"`
	Hours      float64   `json:"hours"`
	Status     string    `gorm:"size:32" json:"status"`
}

func (Shift) TableName() string { return "t62_hr_shifts" }

type SkillAssessment struct {
	model.Base
	PlantID         uint    `gorm:"index" json:"plantId"`
	PersonName      string  `gorm:"size:64" json:"personName"`
	CurrentLevel    string  `gorm:"size:32" json:"currentLevel"`
	AppliedLevel    string  `gorm:"size:32" json:"appliedLevel"`
	PracticalScore  float64 `json:"practicalScore"`
	Assessor        string  `gorm:"size:64" json:"assessor"`
	PromotionResult string  `gorm:"size:64" json:"promotionResult"`
	Status          string  `gorm:"size:32" json:"status"`
}

func (SkillAssessment) TableName() string { return "t62_hr_skill_assessments" }

type PieceworkAllowance struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	WorkOrderNo string  `gorm:"size:64" json:"workOrderNo"`
	WorkerName  string  `gorm:"size:64" json:"workerName"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unitPrice"`
	Amount      float64 `json:"amount"`
	Preparer    string  `gorm:"size:64" json:"preparer"`
	Reviewer    string  `gorm:"size:64" json:"reviewer"`
	Status      string  `gorm:"size:32" json:"status"`
}

func (PieceworkAllowance) TableName() string { return "t62_hr_piecework_allowances" }
