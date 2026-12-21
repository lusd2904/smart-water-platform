package hydropower

import (
	"time"

	"swplatform/internal/model"
)

const (
	StatusUnitNormal = "正常发电"
	StatusUnitLocked = "生态红线锁机"
	StatusUnitMaint  = "检修停运"

	StatusBillPending  = "待核销"
	StatusBillVerified = "已核销"

	StatusResumePending  = "待双签"
	StatusResumeApproved = "已复机"
)

// HydroUnit 水库小水电/生态机组台账。
type HydroUnit struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	UnitCode      string     `gorm:"size:64;uniqueIndex" json:"unitCode"`
	UnitName      string     `gorm:"size:128" json:"unitName"`
	RatedKw       float64    `json:"ratedKw"`
	MinEcoFlowM3s float64    `json:"minEcoFlowM3s"`
	LastLockID    uint       `gorm:"index" json:"lastLockId"`
	LastLockAt    *time.Time `json:"lastLockAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (HydroUnit) TableName() string { return "t79_hp_units" }

// EcoFlowCheck 生态基流下泄监测与红线锁机判定记录。
type EcoFlowCheck struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	UnitID        uint       `gorm:"index" json:"unitId"`
	CheckNo       string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	ActualFlowM3s float64    `json:"actualFlowM3s"`
	Passed        bool       `json:"passed"`
	CheckedAt     *time.Time `json:"checkedAt"`
	Checker       string     `gorm:"size:64" json:"checker"`
	CheckerUserID uint       `gorm:"index" json:"checkerUserId"`
}

func (EcoFlowCheck) TableName() string { return "t79_hp_eco_checks" }

// PowerGenBill 上网发电量与电费结算防重核销台账。
type PowerGenBill struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t79_hp_gen_pup,priority:1" json:"plantId"`
	UnitID         uint       `gorm:"uniqueIndex:ux_t79_hp_gen_pup,priority:2" json:"unitId"`
	PeriodMonth    string     `gorm:"size:7;uniqueIndex:ux_t79_hp_gen_pup,priority:3" json:"periodMonth"`
	BillNo         string     `gorm:"size:64;uniqueIndex" json:"billNo"`
	GenKwh         float64    `json:"genKwh"`
	TariffYuan     float64    `json:"tariffYuan"`
	SettleYuan     float64    `json:"settleYuan"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (PowerGenBill) TableName() string { return "t79_hp_generations" }

// UnitResumeReq 生态基流恢复复机异人双签申请单。
type UnitResumeReq struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	UnitID          uint       `gorm:"index" json:"unitId"`
	ResumeNo        string     `gorm:"size:64;uniqueIndex" json:"resumeNo"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (UnitResumeReq) TableName() string { return "t79_hp_resumes" }
