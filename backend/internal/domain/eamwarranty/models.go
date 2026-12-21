package eamwarranty

import (
	"swplatform/internal/model"
	"time"
)

// WarrantyContract 水厂大型机电设备质保与质保金托管台账。
type WarrantyContract struct {
	model.Base
	ContractNo    string     `gorm:"size:64;uniqueIndex" json:"contractNo"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	EquipName     string     `gorm:"size:128" json:"equipName"`
	VendorName    string     `gorm:"size:128" json:"vendorName"`
	ContractYuan  float64    `json:"contractYuan"`
	RetentionYuan float64    `json:"retentionYuan"`
	DeductedYuan  float64    `json:"deductedYuan"`
	RemainingYuan float64    `json:"remainingYuan"`
	StartAt       *time.Time `json:"startAt"`
	ExpireAt      *time.Time `json:"expireAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
}

func (WarrantyContract) TableName() string { return "t84_ew_contracts" }

// WarrantyDefect 质保期设备故障报修与锁付单。
type WarrantyDefect struct {
	model.Base
	DefectNo       string     `gorm:"size:64;uniqueIndex" json:"defectNo"`
	ContractID     uint       `gorm:"index" json:"contractId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	Severity       string     `gorm:"size:16;index" json:"severity"`
	FaultDesc      string     `gorm:"type:text" json:"faultDesc"`
	ReportedAt     *time.Time `json:"reportedAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `gorm:"index" json:"verifierUserId"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (WarrantyDefect) TableName() string { return "t84_ew_defects" }

// BondDeduction 厂商响应超时或代修违约质保金扣减单。
type BondDeduction struct {
	model.Base
	DeductNo       string     `gorm:"size:64;uniqueIndex" json:"deductNo"`
	ContractID     uint       `gorm:"index" json:"contractId"`
	DefectID       uint       `gorm:"index" json:"defectId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	AmountYuan     float64    `json:"amountYuan"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (BondDeduction) TableName() string { return "t84_ew_deductions" }

// BondReleaseReq 质保期满余款解付双签审批单。
type BondReleaseReq struct {
	model.Base
	ReleaseNo      string     `gorm:"size:64;uniqueIndex" json:"releaseNo"`
	ContractID     uint       `gorm:"index" json:"contractId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	BankVoucher    string     `gorm:"size:64;uniqueIndex" json:"bankVoucher"`
	ReleaseYuan    float64    `json:"releaseYuan"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (BondReleaseReq) TableName() string { return "t84_ew_releases" }
