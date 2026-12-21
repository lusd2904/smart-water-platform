package ruralfee

import (
	"time"

	"swplatform/internal/model"
)

const (
	ClusterStatusNormal = "正常收缴"
	ClusterStatusPaused = "暂停供水"

	BillStatusPending  = "待收缴"
	BillStatusVerified = "已核销"

	ExemptStatusPending  = "待双签"
	ExemptStatusApproved = "已减免"

	TransferStatusPending  = "待双签拨付"
	TransferStatusApproved = "已拨付到账"

	MaxExemptYuanPerHousehold = 200.0
)

// VillageCluster 农村供水村级联户台账。
type VillageCluster struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	ClusterCode    string  `gorm:"size:64;uniqueIndex" json:"clusterCode"`
	VillageName    string  `gorm:"size:128" json:"villageName"`
	HouseholdCount int     `json:"householdCount"`
	UnitPriceYuan  float64 `json:"unitPriceYuan"`
	Status         string  `gorm:"size:24;index" json:"status"`
}

func (VillageCluster) TableName() string { return "t82_rf_clusters" }

// ClusterWaterBill 农村联户分摊水费账单与回单核销记录。
type ClusterWaterBill struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t82_rf_bill_pcm,priority:1" json:"plantId"`
	ClusterID      uint       `gorm:"uniqueIndex:ux_t82_rf_bill_pcm,priority:2" json:"clusterId"`
	PeriodMonth    string     `gorm:"size:7;uniqueIndex:ux_t82_rf_bill_pcm,priority:3" json:"periodMonth"`
	BillNo         string     `gorm:"size:64;uniqueIndex" json:"billNo"`
	VolumeM3       float64    `json:"volumeM3"`
	ReceivableYuan float64    `json:"receivableYuan"`
	PaidYuan       float64    `json:"paidYuan"`
	BankReceiptNo  *string    `gorm:"size:64;uniqueIndex" json:"bankReceiptNo"`
	BilledAt       *time.Time `json:"billedAt"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (ClusterWaterBill) TableName() string { return "t82_rf_bills" }

// DestituteExemption 特困/五保户农村供水兜底减免防重审批单。
type DestituteExemption struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:ux_t82_rf_ex_phm,priority:1" json:"plantId"`
	HouseholdCode   string     `gorm:"size:64;uniqueIndex:ux_t82_rf_ex_phm,priority:2" json:"householdCode"`
	PeriodMonth     string     `gorm:"size:7;uniqueIndex:ux_t82_rf_ex_phm,priority:3" json:"periodMonth"`
	ExemptNo        string     `gorm:"size:64;uniqueIndex" json:"exemptNo"`
	ClusterID       uint       `gorm:"index" json:"clusterId"`
	HouseholdName   string     `gorm:"size:64" json:"householdName"`
	ExemptYuan      float64    `json:"exemptYuan"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (DestituteExemption) TableName() string { return "t82_rf_exempts" }

// FiscalTransfer 县财政农村供水运维转移支付双签拨付单。
type FiscalTransfer struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t82_rf_tr_pm,priority:1" json:"plantId"`
	PeriodMonth    string     `gorm:"size:7;uniqueIndex:ux_t82_rf_tr_pm,priority:2" json:"periodMonth"`
	TransferNo     string     `gorm:"size:64;uniqueIndex" json:"transferNo"`
	GrantYuan      float64    `json:"grantYuan"`
	VoucherNo      string     `gorm:"size:64;uniqueIndex" json:"voucherNo"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (FiscalTransfer) TableName() string { return "t82_rf_transfers" }
