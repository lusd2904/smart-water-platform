package spareparts

import (
	"swplatform/internal/model"
	"time"
)

type SpareCatalog struct {
	model.Base
	PlantID      uint    `gorm:"index;not null" json:"plantId"`
	PartCode     string  `gorm:"size:64;not null" json:"partCode"`
	PartName     string  `gorm:"size:120;not null" json:"partName"`
	AbcClass     string  `gorm:"size:16;index;not null" json:"abcClass"`
	SafeStock    int     `json:"safeStock"`
	OnHandQty    int     `json:"onHandQty"`
	UnitCostYuan float64 `json:"unitCostYuan"`
	Status       string  `gorm:"size:24;index" json:"status"`
}

func (SpareCatalog) TableName() string { return "t72_sp_catalogs" }

type StockIssueOrder struct {
	model.Base
	PlantID          uint       `gorm:"index;not null" json:"plantId"`
	CatalogID        uint       `gorm:"index;not null" json:"catalogId"`
	OrderNo          string     `gorm:"size:64;not null" json:"orderNo"`
	WorkOrderNo      string     `gorm:"size:64" json:"workOrderNo"`
	IssueQty         int        `json:"issueQty"`
	RequireOldReturn bool       `json:"requireOldReturn"`
	Applicant        string     `gorm:"size:80" json:"applicant"`
	ApplicantUserID  uint       `json:"applicantUserId"`
	Approver         string     `gorm:"size:80" json:"approver"`
	ApproverUserID   uint       `json:"approverUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ApprovedAt       *time.Time `json:"approvedAt"`
}

func (StockIssueOrder) TableName() string { return "t72_sp_issues" }

type OldPartReturn struct {
	model.Base
	PlantID        uint       `gorm:"index;not null" json:"plantId"`
	IssueID        uint       `gorm:"index;not null" json:"issueId"`
	ReturnNo       string     `gorm:"size:64;not null" json:"returnNo"`
	OldSerialNo    string     `gorm:"size:80" json:"oldSerialNo"`
	ScrapDisposal  string     `gorm:"size:16" json:"scrapDisposal"`
	Receiver       string     `gorm:"size:80" json:"receiver"`
	ReceiverUserID uint       `json:"receiverUserId"`
	ReturnedAt     *time.Time `json:"returnedAt"`
}

func (OldPartReturn) TableName() string { return "t72_sp_returns" }

type ReplenishReq struct {
	model.Base
	PlantID        uint       `gorm:"index;not null" json:"plantId"`
	CatalogID      uint       `gorm:"index;not null" json:"catalogId"`
	ReqNo          string     `gorm:"size:64;not null" json:"reqNo"`
	RequestQty     int        `json:"requestQty"`
	EstAmountYuan  float64    `json:"estAmountYuan"`
	Proposer       string     `gorm:"size:80" json:"proposer"`
	ProposerUserID uint       `json:"proposerUserId"`
	Approver       string     `gorm:"size:80" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (ReplenishReq) TableName() string { return "t72_sp_replenish" }
