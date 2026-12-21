package labaccr

import (
	"swplatform/internal/model"
	"time"
)

const (
	ScopeStatusValid     = "认可有效"
	ScopeStatusSuspended = "盲样暂停签发"
	ScopeStatusRevoked   = "已注销"

	VerdictSatisfactory   = "满意"
	VerdictQuestionable   = "可疑"
	VerdictUnsatisfactory = "不满意"

	DeviationStatusPending  = "待批准"
	DeviationStatusActive   = "已生效"
	DeviationStatusRejected = "已驳回"

	ResumeStatusPending  = "待双签"
	ResumeStatusApproved = "已恢复签发"
)

// AccrScope CMA/CNAS 实验室认可项目台账。
type AccrScope struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	ScopeCode     string     `gorm:"size:64;uniqueIndex" json:"scopeCode"`
	ItemName      string     `gorm:"size:128" json:"itemName"`
	MethodStd     string     `gorm:"size:128" json:"methodStd"`
	LastSuspendID uint       `json:"lastSuspendId"`
	LastSuspendAt *time.Time `json:"lastSuspendAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (AccrScope) TableName() string { return "t78_la_scopes" }

// BlindTest 实验室盲样考核记录。
type BlindTest struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	ScopeID      uint       `gorm:"index" json:"scopeId"`
	TestNo       string     `gorm:"size:64;uniqueIndex" json:"testNo"`
	ZScore       float64    `json:"zScore"`
	Verdict      string     `gorm:"size:16;index" json:"verdict"`
	TestedAt     *time.Time `json:"testedAt"`
	Tester       string     `gorm:"size:64" json:"tester"`
	TesterUserID uint       `json:"testerUserId"`
}

func (BlindTest) TableName() string { return "t78_la_blind_tests" }

// MethodDeviation 检测方法偏离双签记录。
type MethodDeviation struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ScopeID        uint       `gorm:"index" json:"scopeId"`
	DevNo          string     `gorm:"size:64;uniqueIndex" json:"devNo"`
	Reason         string     `gorm:"type:text" json:"reason"`
	TempMeasure    string     `gorm:"type:text" json:"tempMeasure"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (MethodDeviation) TableName() string { return "t78_la_deviations" }

// ResumeRequest 盲样暂停后复测恢复签发申请。
type ResumeRequest struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ScopeID         uint       `gorm:"index" json:"scopeId"`
	ResumeNo        string     `gorm:"size:64;uniqueIndex" json:"resumeNo"`
	RectifyDesc     string     `gorm:"type:text" json:"rectifyDesc"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (ResumeRequest) TableName() string { return "t78_la_resumes" }
