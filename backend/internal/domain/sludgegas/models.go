package sludgegas

import (
	"swplatform/internal/model"
	"time"
)

const (
	StatusDigesterNormal = "正常产气"
	StatusDigesterFlared = "联锁切火炬"
	StatusDigesterMaint  = "停机检修"

	StatusChpPending  = "待核销"
	StatusChpVerified = "已核销"

	StatusResumePending  = "待双签"
	StatusResumeApproved = "已恢复产气"
)

// BiogasDigester 厌氧消化池与沼气柜台账。
type BiogasDigester struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	DigesterCode string     `gorm:"size:64;uniqueIndex" json:"digesterCode"`
	DigesterName string     `gorm:"size:128" json:"digesterName"`
	MaxH2sPpm    float64    `json:"maxH2sPpm"`
	MinCh4Pct    float64    `json:"minCh4Pct"`
	LastTripID   uint       `gorm:"index" json:"lastTripId"`
	LastTripAt   *time.Time `json:"lastTripAt"`
	Status       string     `gorm:"size:24;index" json:"status"`
}

func (BiogasDigester) TableName() string { return "t79_sg_digesters" }

// GasQualityCheck 沼气成分脱硫检测与联锁切火炬记录。
type GasQualityCheck struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	DigesterID    uint       `gorm:"index" json:"digesterId"`
	CheckNo       string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	H2sPpm        float64    `json:"h2sPpm"`
	Ch4Pct        float64    `json:"ch4Pct"`
	Passed        bool       `json:"passed"`
	CheckedAt     *time.Time `json:"checkedAt"`
	Checker       string     `gorm:"size:64" json:"checker"`
	CheckerUserID uint       `gorm:"index" json:"checkerUserId"`
}

func (GasQualityCheck) TableName() string { return "t79_sg_gas_checks" }

// ChpRunLog CHP 热电并网发电与余热核销记录。
type ChpRunLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	DigesterID     uint       `gorm:"index" json:"digesterId"`
	RunNo          string     `gorm:"size:64;uniqueIndex" json:"runNo"`
	PeriodMonth    string     `gorm:"size:7;index" json:"periodMonth"`
	BiogasNm3      float64    `json:"biogasNm3"`
	PowerKwh       float64    `json:"powerKwh"`
	HeatGj         float64    `json:"heatGj"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (ChpRunLog) TableName() string { return "t79_sg_chp_runs" }

// GasResumeReq 脱硫整改复测复供异人双签审批单。
type GasResumeReq struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	DigesterID      uint       `gorm:"index" json:"digesterId"`
	ResumeNo        string     `gorm:"size:64;uniqueIndex" json:"resumeNo"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (GasResumeReq) TableName() string { return "t79_sg_resumes" }
