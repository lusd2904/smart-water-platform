package waterinstall

import (
	"swplatform/internal/model"
	"time"
)

type InstallApplication struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	AppNo         string     `gorm:"size:64;uniqueIndex" json:"appNo"`
	ApplicantName string     `gorm:"size:64" json:"applicantName"`
	UserType      string     `gorm:"size:24;index" json:"userType"`
	CaliberDN     float64    `json:"caliberDn"`
	Address       string     `gorm:"size:256" json:"address"`
	MeterNo       string     `gorm:"size:64" json:"meterNo"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Status        string     `gorm:"size:24;index" json:"status"`
	ConnectedAt   *time.Time `json:"connectedAt"`
}

func (InstallApplication) TableName() string { return "t74_wi_applications" }

type SiteSurvey struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AppID          uint       `gorm:"index" json:"appId"`
	SurveyNo       string     `gorm:"size:64;uniqueIndex" json:"surveyNo"`
	PipeLengthM    float64    `json:"pipeLengthM"`
	PlanSummary    string     `gorm:"type:text" json:"planSummary"`
	Surveyor       string     `gorm:"size:64" json:"surveyor"`
	SurveyorUserID uint       `gorm:"index" json:"surveyorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	SurveyedAt     *time.Time `json:"surveyedAt"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (SiteSurvey) TableName() string { return "t74_wi_surveys" }

type ConnectAcceptance struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	AppID             uint       `gorm:"index" json:"appId"`
	AcceptNo          string     `gorm:"size:64;uniqueIndex" json:"acceptNo"`
	PressureMpa       float64    `json:"pressureMpa"`
	PressurePassed    bool       `json:"pressurePassed"`
	FlushTurbidityNTU float64    `json:"flushTurbidityNtu"`
	QualityPassed     bool       `json:"qualityPassed"`
	MeterNo           string     `gorm:"size:64" json:"meterNo"`
	Submitter         string     `gorm:"size:64" json:"submitter"`
	SubmitterUserID   uint       `gorm:"index" json:"submitterUserId"`
	Acceptor          string     `gorm:"size:64" json:"acceptor"`
	AcceptorUserID    uint       `gorm:"index" json:"acceptorUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	SubmittedAt       *time.Time `json:"submittedAt"`
	AcceptedAt        *time.Time `json:"acceptedAt"`
}

func (ConnectAcceptance) TableName() string { return "t74_wi_acceptances" }

type FeeExemption struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	AppID           uint       `gorm:"index" json:"appId"`
	ExemptNo        string     `gorm:"size:64;uniqueIndex" json:"exemptNo"`
	OuterLineYuan   float64    `json:"outerLineYuan"`
	Reason          string     `gorm:"size:256" json:"reason"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ReviewedAt      *time.Time `json:"reviewedAt"`
}

func (FeeExemption) TableName() string { return "t74_wi_fee_exempts" }
