package ruraltank

import (
	"swplatform/internal/model"
	"time"
)

const (
	StatusTankNormal   = "正常蓄水"
	StatusTankLocked   = "停泵锁池"
	StatusTankCleaning = "清洗消毒中"
	StatusTankDisabled = "已停用"

	StatusCleanInProgress = "洗消中"
	StatusCleanVerified   = "验收合格"

	StatusRestorePending  = "待双签"
	StatusRestoreApproved = "已复供"
)

// HighTank 农村高位水池/蓄水池台账及防干烧锁池状态。
type HighTank struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	TankCode    string     `gorm:"size:64;uniqueIndex" json:"tankCode"`
	TankName    string     `gorm:"size:128" json:"tankName"`
	VillageName string     `gorm:"size:128" json:"villageName"`
	CapacityM3  float64    `json:"capacityM3"`
	MinLevelM   float64    `json:"minLevelM"`
	MaxLevelM   float64    `json:"maxLevelM"`
	LastLockID  uint       `json:"lastLockId"`
	LastLockAt  *time.Time `json:"lastLockAt"`
	Status      string     `gorm:"size:24;index" json:"status"`
}

func (HighTank) TableName() string { return "t80_rt_tanks" }

// ChlorineLog 农村高位水池液位巡测与投氯余氯浊度校验记录。
type ChlorineLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TankID         uint       `gorm:"index" json:"tankId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	LevelM         float64    `json:"levelM"`
	ResidualClMgL  float64    `json:"residualClMgL"`
	TurbidityNtu   float64    `json:"turbidityNtu"`
	Passed         bool       `json:"passed"`
	FailReason     string     `gorm:"size:128" json:"failReason"`
	SampledAt      *time.Time `json:"sampledAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (ChlorineLog) TableName() string { return "t80_rt_chlor_logs" }

// TankCleanOrder 高位水池清洗消毒与异人验收工单。
type TankCleanOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TankID         uint       `gorm:"index" json:"tankId"`
	OrderNo        string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	Disinfectant   string     `gorm:"size:64" json:"disinfectant"`
	CleanTeam      string     `gorm:"size:128" json:"cleanTeam"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `gorm:"index" json:"verifierUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (TankCleanOrder) TableName() string { return "t80_rt_cleanings" }

// TankRestoreReq 高位水池复检合规后异人双签复供申请单。
type TankRestoreReq struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	TankID          uint       `gorm:"index" json:"tankId"`
	RestoreNo       string     `gorm:"size:64;uniqueIndex" json:"restoreNo"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (TankRestoreReq) TableName() string { return "t80_rt_restores" }
