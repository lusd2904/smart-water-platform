package equipcalib

import (
	"swplatform/internal/model"
	"time"
)

// OnlineMeter 在线监测仪表档案及比对偏差锁数状态。
type OnlineMeter struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	MeterCode  string     `gorm:"size:64;uniqueIndex" json:"meterCode"`
	MeterName  string     `gorm:"size:128" json:"meterName"`
	ParamType  string     `gorm:"size:24;index" json:"paramType"`
	MaxErrPct  float64    `json:"maxErrPct"`
	CalibDueAt *time.Time `json:"calibDueAt"`
	LastLockID uint       `json:"lastLockId"`
	LastLockAt *time.Time `json:"lastLockAt"`
	Status     string     `gorm:"size:24;index" json:"status"`
}

func (OnlineMeter) TableName() string { return "t78_ec_meters" }

// CalibSolution 标液与参比溶液台账。
type CalibSolution struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	LotNo        string     `gorm:"size:64;uniqueIndex" json:"lotNo"`
	SolutionName string     `gorm:"size:128" json:"solutionName"`
	ParamType    string     `gorm:"size:24;index" json:"paramType"`
	StockMl      float64    `json:"stockMl"`
	ExpiryAt     *time.Time `json:"expiryAt"`
	Status       string     `gorm:"size:24;index" json:"status"`
}

func (CalibSolution) TableName() string { return "t78_ec_solutions" }

// CompareRecord 在线仪表与实验室比对记录。
type CompareRecord struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	MeterID        uint       `gorm:"index" json:"meterId"`
	CompareNo      string     `gorm:"size:64;uniqueIndex" json:"compareNo"`
	OnlineVal      float64    `json:"onlineVal"`
	LabVal         float64    `json:"labVal"`
	ErrPct         float64    `json:"errPct"`
	Passed         bool       `json:"passed"`
	ComparedAt     *time.Time `json:"comparedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `json:"operatorUserId"`
}

func (CompareRecord) TableName() string { return "t78_ec_compares" }

// MeterUnlock 偏差锁数仪表整改复测双签解锁申请单。
type MeterUnlock struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	MeterID         uint       `gorm:"index" json:"meterId"`
	UnlockNo        string     `gorm:"size:64;uniqueIndex" json:"unlockNo"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (MeterUnlock) TableName() string { return "t78_ec_unlocks" }
