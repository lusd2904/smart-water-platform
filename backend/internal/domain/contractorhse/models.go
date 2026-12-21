package contractorhse

import (
	"swplatform/internal/model"
	"time"
)

const (
	StatusContractorActive    = "正常准入"
	StatusContractorExpired   = "资质过期锁定"
	StatusContractorSuspended = "熔断停工"

	PermitIssued  = "已签入场证"
	PermitBlocked = "未通过禁入"
	PermitExpired = "过期失效"

	ViolationGeneral = "一般违章"
	ViolationSerious = "严重违章"
	ViolationRedline = "红线违章"

	ViolationScored    = "已记分"
	ViolationSuspended = "触发熔断"

	ResumePending  = "待双签"
	ResumeApproved = "已复工解锁"
	ResumeRejected = "已驳回"

	trainingPassScore = 80.0
	suspendThreshold  = 12
)

// ContractorProfile 承包商资质与安许台账。
type ContractorProfile struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	UnitCode      string     `gorm:"size:64;uniqueIndex" json:"unitCode"`
	UnitName      string     `gorm:"size:128" json:"unitName"`
	LicenseNo     string     `gorm:"size:64" json:"licenseNo"`
	LicenseDueAt  *time.Time `json:"licenseDueAt"`
	PointsTotal   int        `json:"pointsTotal"`
	LastSuspendID uint       `gorm:"index" json:"lastSuspendId"`
	LastSuspendAt *time.Time `json:"lastSuspendAt"`
	Status        string     `gorm:"size:32;index" json:"status"`
}

func (ContractorProfile) TableName() string { return "t76_ch_contractors" }

// SafetyTraining 人员三级安全教育考试与入场门禁记录。
type SafetyTraining struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	ContractorID  uint       `gorm:"index" json:"contractorId"`
	TrainNo       string     `gorm:"size:64;uniqueIndex" json:"trainNo"`
	WorkerName    string     `gorm:"size:64" json:"workerName"`
	Score         float64    `json:"score"`
	Passed        bool       `json:"passed"`
	ValidUntil    *time.Time `json:"validUntil"`
	TestedAt      *time.Time `json:"testedAt"`
	Trainer       string     `gorm:"size:64" json:"trainer"`
	TrainerUserID uint       `gorm:"index" json:"trainerUserId"`
	PermitStatus  string     `gorm:"size:32;index" json:"permitStatus"`
}

func (SafetyTraining) TableName() string { return "t76_ch_trainings" }

// ViolationRecord 承包商违章记分与熔断记录。
type ViolationRecord struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ContractorID   uint       `gorm:"index" json:"contractorId"`
	RecordNo       string     `gorm:"size:64;uniqueIndex" json:"recordNo"`
	Category       string     `gorm:"size:32;index" json:"category"`
	Points         int        `json:"points"`
	Detail         string     `gorm:"type:text" json:"detail"`
	OccurredAt     *time.Time `json:"occurredAt"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Status         string     `gorm:"size:32;index" json:"status"`
}

func (ViolationRecord) TableName() string { return "t76_ch_violations" }

// ResumeApproval 停工整改与异人双签复工审批单。
type ResumeApproval struct {
	model.Base
	PlantID            uint       `gorm:"index" json:"plantId"`
	ContractorID       uint       `gorm:"index" json:"contractorId"`
	ResumeNo           string     `gorm:"size:64;uniqueIndex" json:"resumeNo"`
	RectifySummary     string     `gorm:"type:text" json:"rectifySummary"`
	RectifyPassed      bool       `json:"rectifyPassed"`
	SuspendViolationID uint       `gorm:"index" json:"suspendViolationId"`
	SubmittedAt        *time.Time `json:"submittedAt"`
	Applicant          string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID    uint       `gorm:"index" json:"applicantUserId"`
	Approver           string     `gorm:"size:64" json:"approver"`
	ApproverUserID     uint       `gorm:"index" json:"approverUserId"`
	Status             string     `gorm:"size:32;index" json:"status"`
	ApprovedAt         *time.Time `json:"approvedAt"`
}

func (ResumeApproval) TableName() string { return "t76_ch_resumes" }
