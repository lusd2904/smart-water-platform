package ciscredit

import (
	"swplatform/internal/model"
	"time"
)

// ArrearsAccount 供水欠费户与民生保供禁停台账。
type ArrearsAccount struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	AccountNo    string  `gorm:"size:64;uniqueIndex" json:"accountNo"`
	CustomerName string  `gorm:"size:128" json:"customerName"`
	CustomerType string  `gorm:"size:24;index" json:"customerType"`
	IsLifeline   bool    `json:"isLifeline"`
	ArrearsYuan  float64 `json:"arrearsYuan"`
	LateFeeYuan  float64 `json:"lateFeeYuan"`
	OverdueDays  int     `json:"overdueDays"`
	NoticeCount  int     `json:"noticeCount"`
	Status       string  `gorm:"size:24;index" json:"status"`
}

func (ArrearsAccount) TableName() string { return "t81_cc_accounts" }

// DunningNotice 欠费催缴送达记录。
type DunningNotice struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AccountID      uint       `gorm:"index" json:"accountId"`
	NoticeNo       string     `gorm:"size:64;uniqueIndex" json:"noticeNo"`
	Channel        string     `gorm:"size:24;index" json:"channel"`
	SentAt         *time.Time `json:"sentAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (DunningNotice) TableName() string { return "t81_cc_notices" }

// ShutoffOrder 欠费停水令双签与复水闭环单。
type ShutoffOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AccountID      uint       `gorm:"index" json:"accountId"`
	OrderNo        string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	RestoredAt     *time.Time `json:"restoredAt"`
}

func (ShutoffOrder) TableName() string { return "t81_cc_shutoffs" }

// FeeWaiverRestore 违约金减免与缴费复水双签单。
type FeeWaiverRestore struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AccountID      uint       `gorm:"index" json:"accountId"`
	RecordNo       string     `gorm:"size:64;uniqueIndex" json:"recordNo"`
	ActionType     string     `gorm:"size:24;index" json:"actionType"`
	WaiveYuan      float64    `json:"waiveYuan"`
	PaidYuan       float64    `json:"paidYuan"`
	BankReceiptNo  *string    `gorm:"size:64;uniqueIndex" json:"bankReceiptNo"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (FeeWaiverRestore) TableName() string { return "t81_cc_waivers" }
