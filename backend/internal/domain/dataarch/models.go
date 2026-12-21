package dataarch

import (
	"swplatform/internal/model"
	"time"
)

// ArchiveBatch 政务数据归档数据集批次台账。
type ArchiveBatch struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	BatchNo       string     `gorm:"size:64;uniqueIndex" json:"batchNo"`
	DatasetName   string     `gorm:"size:128" json:"datasetName"`
	DataDomain    string     `gorm:"size:32;index" json:"dataDomain"`
	SecLevel      string     `gorm:"size:16;index" json:"secLevel"`
	RecordCount   int64      `json:"recordCount"`
	SizeMB        float64    `json:"sizeMb"`
	ArchivedAt    *time.Time `json:"archivedAt"`
	RetainUntil   *time.Time `json:"retainUntil"`
	Status        string     `gorm:"size:24;index" json:"status"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
}

func (ArchiveBatch) TableName() string { return "t83_da_batches" }

// LegalHold 司法保全/审计冻结单。
type LegalHold struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	HoldNo         string     `gorm:"size:64;uniqueIndex" json:"holdNo"`
	BatchID        uint       `gorm:"index" json:"batchId"`
	CaseNo         string     `gorm:"size:64;index" json:"caseNo"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Issuer         string     `gorm:"size:64" json:"issuer"`
	IssuerUserID   uint       `gorm:"index" json:"issuerUserId"`
	IssuedAt       *time.Time `json:"issuedAt"`
	Releaser       string     `gorm:"size:64" json:"releaser"`
	ReleaserUserID uint       `gorm:"index" json:"releaserUserId"`
	ReleasedAt     *time.Time `json:"releasedAt"`
	ReleaseNote    string     `gorm:"type:text" json:"releaseNote"`
}

func (LegalHold) TableName() string { return "t83_da_holds" }

// DestroyRequest 期满销毁申请与双签审批单。
type DestroyRequest struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	BatchID        uint       `gorm:"index" json:"batchId"`
	Method         string     `gorm:"size:32;index" json:"method"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (DestroyRequest) TableName() string { return "t83_da_destroys" }

// DestroyCert 数据销毁电子存证（单批次与单申请均唯一防重）。
type DestroyCert struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	CertNo       string     `gorm:"size:64;uniqueIndex" json:"certNo"`
	BatchID      uint       `gorm:"uniqueIndex" json:"batchId"`
	ReqID        uint       `gorm:"uniqueIndex" json:"reqId"`
	BatchNo      string     `gorm:"size:64;index" json:"batchNo"`
	Method       string     `gorm:"size:32" json:"method"`
	DigestSHA256 string     `gorm:"size:64;index" json:"digestSha256"`
	IssuedAt     *time.Time `json:"issuedAt"`
	Issuer       string     `gorm:"size:64" json:"issuer"`
	IssuerUserID uint       `gorm:"index" json:"issuerUserId"`
}

func (DestroyCert) TableName() string { return "t83_da_certs" }
