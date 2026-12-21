package budgetcap

import (
	"swplatform/internal/model"
	"time"
)

// BudgetLine 水务集团年度全面预算科目封顶台账。
type BudgetLine struct {
	model.Base
	PlantID       uint    `gorm:"uniqueIndex:ux_t82_bc_line_pyc,priority:1" json:"plantId"`
	FiscalYear    int     `gorm:"uniqueIndex:ux_t82_bc_line_pyc,priority:2" json:"fiscalYear"`
	SubjectCode   string  `gorm:"size:64;uniqueIndex:ux_t82_bc_line_pyc,priority:3" json:"subjectCode"`
	SubjectName   string  `gorm:"size:128" json:"subjectName"`
	CapYuan       float64 `json:"capYuan"`
	RemainingYuan float64 `json:"remainingYuan"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (BudgetLine) TableName() string { return "t82_bc_lines" }

// BudgetSpendReq 预算支付申请与刚性锁付扣减单。
type BudgetSpendReq struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	LineID          uint       `gorm:"index" json:"lineId"`
	SpendNo         string     `gorm:"size:64;uniqueIndex" json:"spendNo"`
	PayeeName       string     `gorm:"size:128" json:"payeeName"`
	AmountYuan      float64    `json:"amountYuan"`
	Purpose         string     `gorm:"type:text" json:"purpose"`
	RequestedAt     *time.Time `json:"requestedAt"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (BudgetSpendReq) TableName() string { return "t82_bc_spends" }

// BudgetAddendum 预算追加与三重一大异人双签审批单。
type BudgetAddendum struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	LineID         uint       `gorm:"index" json:"lineId"`
	AddNo          string     `gorm:"size:64;uniqueIndex" json:"addNo"`
	AddYuan        float64    `json:"addYuan"`
	MeetingResNo   string     `gorm:"size:64" json:"meetingResNo"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (BudgetAddendum) TableName() string { return "t82_bc_addenda" }

// BudgetCloseLock 年度预算执行冻结封账审计单。
type BudgetCloseLock struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t82_bc_lock_py,priority:1" json:"plantId"`
	FiscalYear     int        `gorm:"uniqueIndex:ux_t82_bc_lock_py,priority:2" json:"fiscalYear"`
	LockNo         string     `gorm:"size:64;uniqueIndex" json:"lockNo"`
	TotalCapYuan   float64    `json:"totalCapYuan"`
	TotalSpentYuan float64    `json:"totalSpentYuan"`
	ExecRatePct    float64    `json:"execRatePct"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	LockedAt       *time.Time `json:"lockedAt"`
}

func (BudgetCloseLock) TableName() string { return "t82_bc_locks" }
