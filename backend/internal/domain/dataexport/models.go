package dataexport

import (
	"swplatform/internal/model"
	"time"
)

const (
	DomainSCADA     = "水厂SCADA"
	DomainMarketing = "营销户表"
	DomainFinance   = "财务票据"
	DomainBasin     = "流域监测"

	SecLevelNormal    = "一般"
	SecLevelImportant = "重要"
	SecLevelCore      = "核心"

	DatasetStatusOpen   = "开放审批"
	DatasetStatusFrozen = "安全熔断禁出"

	OrderStatusPending   = "待审批"
	OrderStatusApproved  = "已核准可下"
	OrderStatusExhausted = "次数耗尽"
	OrderStatusRejected  = "已驳回"
	OrderStatusRevoked   = "安全吊销"

	SeverityMinor = "一般违规"
	SeverityMajor = "严重外泄"

	IncidentStatusPending = "待处置"
	IncidentStatusClosed  = "已核销闭环"

	UnfreezeStatusPending  = "待审批"
	UnfreezeStatusApproved = "已核准解封"
	UnfreezeStatusRejected = "已驳回"

	MinMaxDownloads = 1
	MaxMaxDownloads = 5
)

// ExportDataset 涉敏可导出政务数据集目录台账。
type ExportDataset struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	DatasetCode      string     `gorm:"size:64;uniqueIndex" json:"datasetCode"`
	DatasetName      string     `gorm:"size:128" json:"datasetName"`
	DomainName       string     `gorm:"size:32;index" json:"domainName"`
	SecLevel         string     `gorm:"size:16;index" json:"secLevel"`
	MaxRowsPerExport int        `json:"maxRowsPerExport"`
	RequireWatermark bool       `json:"requireWatermark"`
	Status           string     `gorm:"size:24;index" json:"status"`
	LastLockID       uint       `gorm:"index" json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
}

func (ExportDataset) TableName() string { return "t86_de_datasets" }

// ExportOrder 批量数据导出审批与下载次数配额单。
type ExportOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	OrderNo        string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	DatasetID      uint       `gorm:"index" json:"datasetId"`
	TargetOrg      string     `gorm:"size:128" json:"targetOrg"`
	RowCount       int        `json:"rowCount"`
	MaskVerified   bool       `json:"maskVerified"`
	WatermarkCode  string     `gorm:"size:64" json:"watermarkCode"`
	MaxDownloads   int        `json:"maxDownloads"`
	UsedDownloads  int        `json:"usedDownloads"`
	ExpireAt       *time.Time `json:"expireAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (ExportOrder) TableName() string { return "t86_de_orders" }

// LeakIncident 数据外泄或违规传播水印溯源事件单。
type LeakIncident struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	IncidentNo     string     `gorm:"size:64;uniqueIndex" json:"incidentNo"`
	DatasetID      uint       `gorm:"index" json:"datasetId"`
	OrderID        uint       `gorm:"index" json:"orderId"`
	Severity       string     `gorm:"size:24;index" json:"severity"`
	EvidenceDesc   string     `gorm:"type:text" json:"evidenceDesc"`
	DetectedAt     *time.Time `json:"detectedAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Closer         string     `gorm:"size:64" json:"closer"`
	CloserUserID   uint       `gorm:"index" json:"closerUserId"`
	ClosedAt       *time.Time `json:"closedAt"`
	CloseNote      string     `gorm:"type:text" json:"closeNote"`
}

func (LeakIncident) TableName() string { return "t86_de_incidents" }

// DatasetUnfreezeReq 熔断数据集整改解封双签审批单。
type DatasetUnfreezeReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	DatasetID      uint       `gorm:"index" json:"datasetId"`
	AuditNote      string     `gorm:"type:text" json:"auditNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (DatasetUnfreezeReq) TableName() string { return "t86_de_unfreezes" }
