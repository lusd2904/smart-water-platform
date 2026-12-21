package eamlease

import (
	"swplatform/internal/model"
	"time"
)

// SharedGear 集团特检与抢修专用共享装备池台账。
type SharedGear struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	GearCode     string     `gorm:"size:64;uniqueIndex" json:"gearCode"`
	GearName     string     `gorm:"size:128" json:"gearName"`
	Category     string     `gorm:"size:24;index" json:"category"`
	InspectDueAt *time.Time `json:"inspectDueAt"`
	Status       string     `gorm:"size:24;index" json:"status"`
}

func (SharedGear) TableName() string { return "t81_el_gears" }

// GearLoanOrder 跨厂装备借用申请与双签出库单。
type GearLoanOrder struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	GearID          uint       `gorm:"index" json:"gearId"`
	LoanNo          string     `gorm:"size:64;uniqueIndex" json:"loanNo"`
	BorrowerPlantID uint       `gorm:"index" json:"borrowerPlantId"`
	Purpose         string     `gorm:"type:text" json:"purpose"`
	DueReturnAt     *time.Time `json:"dueReturnAt"`
	Borrower        string     `gorm:"size:64" json:"borrower"`
	BorrowerUserID  uint       `gorm:"index" json:"borrowerUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
	ReturnedAt      *time.Time `json:"returnedAt"`
}

func (GearLoanOrder) TableName() string { return "t81_el_loans" }

// GearReturnCheck 跨厂装备归还验收与异人复核归库单。
type GearReturnCheck struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	GearID          uint       `gorm:"index" json:"gearId"`
	LoanID          uint       `gorm:"index" json:"loanId"`
	CheckNo         string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	Intact          bool       `json:"intact"`
	DamageNote      string     `gorm:"type:text" json:"damageNote"`
	CheckedAt       *time.Time `json:"checkedAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	VerifiedAt      *time.Time `json:"verifiedAt"`
}

func (GearReturnCheck) TableName() string { return "t81_el_returns" }

// GearDamageClaim 归还损坏定责赔偿与异人双签核销单。
type GearDamageClaim struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	GearID         uint       `gorm:"index" json:"gearId"`
	ReturnCheckID  uint       `gorm:"uniqueIndex" json:"returnCheckId"`
	ClaimNo        string     `gorm:"size:64;uniqueIndex" json:"claimNo"`
	RepairYuan     float64    `json:"repairYuan"`
	LiableUnit     string     `gorm:"size:128" json:"liableUnit"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (GearDamageClaim) TableName() string { return "t81_el_claims" }
