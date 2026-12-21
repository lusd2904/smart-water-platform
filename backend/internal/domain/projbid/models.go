package projbid

import (
	"swplatform/internal/model"
	"time"
)

// WaterTender 涉水工程招标标段主档。
type WaterTender struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	TenderCode  string  `gorm:"size:64;uniqueIndex" json:"tenderCode"`
	TenderName  string  `gorm:"size:128" json:"tenderName"`
	BudgetYuan  float64 `json:"budgetYuan"`
	BondRatePct float64 `json:"bondRatePct"`
	PrevStatus  string  `gorm:"size:24" json:"prevStatus"`
	Status      string  `gorm:"size:24;index" json:"status"`
}

func (WaterTender) TableName() string { return "t80_pb_tenders" }

// BidBond 投标保证金托管登记台账。
type BidBond struct {
	model.Base
	PlantID       uint       `gorm:"uniqueIndex:ux_t80_pb_bond_ptb,priority:1" json:"plantId"`
	TenderID      uint       `gorm:"uniqueIndex:ux_t80_pb_bond_ptb,priority:2" json:"tenderId"`
	BidderCode    string     `gorm:"size:64;uniqueIndex:ux_t80_pb_bond_ptb,priority:3" json:"bidderCode"`
	BondNo        string     `gorm:"size:64;uniqueIndex" json:"bondNo"`
	BidderName    string     `gorm:"size:128" json:"bidderName"`
	AmountYuan    float64    `json:"amountYuan"`
	BankReceiptNo string     `gorm:"size:64;uniqueIndex" json:"bankReceiptNo"`
	IsWinner      bool       `json:"isWinner"`
	PaidAt        *time.Time `json:"paidAt"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (BidBond) TableName() string { return "t80_pb_bonds" }

// BondRefund 保证金退付/中标转履约保函防重双签单。
type BondRefund struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t80_pb_refund_pb,priority:1" json:"plantId"`
	BondID         uint       `gorm:"uniqueIndex:ux_t80_pb_refund_pb,priority:2" json:"bondId"`
	TenderID       uint       `gorm:"index" json:"tenderId"`
	RefundNo       string     `gorm:"size:64;uniqueIndex" json:"refundNo"`
	RefundType     string     `gorm:"size:24;index" json:"refundType"`
	RefundYuan     float64    `json:"refundYuan"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (BondRefund) TableName() string { return "t80_pb_refunds" }

// TenderProtest 招投标质疑投诉与标段冻结闭环记录。
type TenderProtest struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TenderID       uint       `gorm:"index" json:"tenderId"`
	ProtestNo      string     `gorm:"size:64;uniqueIndex" json:"protestNo"`
	BidderName     string     `gorm:"size:128" json:"bidderName"`
	Reason         string     `gorm:"type:text" json:"reason"`
	FiledAt        *time.Time `json:"filedAt"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Resolver       string     `gorm:"size:64" json:"resolver"`
	ResolverUserID uint       `gorm:"index" json:"resolverUserId"`
	ResolutionNote string     `gorm:"type:text" json:"resolutionNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
}

func (TenderProtest) TableName() string { return "t80_pb_protests" }
