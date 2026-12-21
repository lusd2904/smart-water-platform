package ruralmeter

import (
	"time"

	"swplatform/internal/model"
)

// VillageMeter 村级供水总分表台账
type VillageMeter struct {
	model.Base
	PlantID        uint   `gorm:"index" json:"plantId"`
	VillageCode    string `gorm:"size:64;uniqueIndex" json:"villageCode"`
	TownName       string `gorm:"size:64" json:"townName"`
	VillageName    string `gorm:"size:64" json:"villageName"`
	MasterMeterNo  string `gorm:"size:64" json:"masterMeterNo"`
	HouseholdCount int    `json:"householdCount"`
	Status         string `gorm:"size:24;index" json:"status"`
}

func (VillageMeter) TableName() string { return "t76_rm_villages" }

// VillageNrwLog 村级月度产销差核算与红牌复核记录
type VillageNrwLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	VillageID      uint       `gorm:"index" json:"villageId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	PeriodMonth    string     `gorm:"size:7;index" json:"periodMonth"`
	SupplyM3       float64    `json:"supplyM3"`
	BilledM3       float64    `json:"billedM3"`
	NrwPct         float64    `json:"nrwPct"`
	HighAlert      bool       `json:"highAlert"`
	RecordedAt     *time.Time `json:"recordedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `json:"operatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (VillageNrwLog) TableName() string { return "t76_rm_nrw_logs" }

// HardshipRelief 低保/特困/重残户水费减免防重核销台账
type HardshipRelief struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:ux_t76_rm_relief_hp,priority:1" json:"plantId"`
	HouseholdNo     string     `gorm:"size:64;uniqueIndex:ux_t76_rm_relief_hp,priority:2" json:"householdNo"`
	PeriodMonth     string     `gorm:"size:7;uniqueIndex:ux_t76_rm_relief_hp,priority:3" json:"periodMonth"`
	ReliefNo        string     `gorm:"size:64;uniqueIndex" json:"reliefNo"`
	HouseholdName   string     `gorm:"size:64" json:"householdName"`
	ReliefType      string     `gorm:"size:24;index" json:"reliefType"`
	AmountYuan      float64    `json:"amountYuan"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	VerifiedAt      *time.Time `json:"verifiedAt"`
}

func (HardshipRelief) TableName() string { return "t76_rm_reliefs" }

// PowerSubsidy 农村水厂优惠电价补贴双签拨付台账
type PowerSubsidy struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SubNo          string     `gorm:"size:64;uniqueIndex" json:"subNo"`
	PeriodMonth    string     `gorm:"size:7;index" json:"periodMonth"`
	PowerKwh       float64    `json:"powerKwh"`
	NormalFeeYuan  float64    `json:"normalFeeYuan"`
	SubsidyYuan    float64    `json:"subsidyYuan"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (PowerSubsidy) TableName() string { return "t76_rm_power_subs" }
