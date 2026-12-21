package drainsilt

import (
	"swplatform/internal/model"
	"time"
)

const (
	StatusManholeNormal     = "正常通水"
	StatusManholeSiltRed    = "淤积红牌"
	StatusManholeMissingNet = "防坠缺失红牌"

	StatusManifestPending  = "待过磅核销"
	StatusManifestBlocked  = "偏差拦截"
	StatusManifestVerified = "已核销"

	StatusClosePending  = "待双签销号"
	StatusCloseApproved = "已销号恢复"

	DefaultMaxSiltPct       = 20.0
	MaxManifestDeviationPct = 5.0
)

// ManholeAsset 排水管网检查井台账。
type ManholeAsset struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	WellCode       string     `gorm:"size:64;uniqueIndex" json:"wellCode"`
	RoadName       string     `gorm:"size:128" json:"roadName"`
	PipeDiameterMm int        `json:"pipeDiameterMm"`
	MaxSiltPct     float64    `json:"maxSiltPct"`
	HasSafetyNet   bool       `json:"hasSafetyNet"`
	LastAlertID    uint       `json:"lastAlertId"`
	LastAlertAt    *time.Time `json:"lastAlertAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (ManholeAsset) TableName() string { return "t82_ds_manholes" }

// SiltInspectLog 检查井淤积排查与井盖防坠网核查记录。
type SiltInspectLog struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ManholeID       uint       `gorm:"index" json:"manholeId"`
	InspectNo       string     `gorm:"size:64;uniqueIndex" json:"inspectNo"`
	SiltPct         float64    `json:"siltPct"`
	NetIntact       bool       `json:"netIntact"`
	Passed          bool       `json:"passed"`
	InspectedAt     *time.Time `json:"inspectedAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
}

func (SiltInspectLog) TableName() string { return "t82_ds_inspects" }

// SiltDisposalManifest 清淤作业与淤泥外运电子联单。
type SiltDisposalManifest struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ManholeID      uint       `gorm:"index" json:"manholeId"`
	ManifestNo     string     `gorm:"size:64;uniqueIndex" json:"manifestNo"`
	DredgeTon      float64    `json:"dredgeTon"`
	ReceiveTon     float64    `json:"receiveTon"`
	DeviationPct   float64    `json:"deviationPct"`
	SiteName       string     `gorm:"size:128" json:"siteName"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (SiltDisposalManifest) TableName() string { return "t82_ds_manifests" }

// WellAcceptClose 井盖防坠网与清淤恢复异人双签验收销号单。
type WellAcceptClose struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ManholeID       uint       `gorm:"index" json:"manholeId"`
	CloseNo         string     `gorm:"size:64;uniqueIndex" json:"closeNo"`
	NetInstalled    bool       `json:"netInstalled"`
	CloseNote       string     `gorm:"type:text" json:"closeNote"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (WellAcceptClose) TableName() string { return "t82_ds_closes" }
