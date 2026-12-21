package dataprivacy

import (
	"swplatform/internal/model"
	"time"
)

type DataCatalog struct {
	model.Base
	PlantID     uint   `gorm:"index" json:"plantId"`
	CatalogCode string `gorm:"size:64;index" json:"catalogCode"`
	DatasetName string `gorm:"size:128" json:"datasetName"`
	SecLevel    string `gorm:"size:16;index" json:"secLevel"`
	HasPII      bool   `json:"hasPII"`
	OwnerDept   string `gorm:"size:64" json:"ownerDept"`
}

func (DataCatalog) TableName() string { return "t69_dp_catalogs" }

type ShareRequest struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	CatalogID       uint       `gorm:"index" json:"catalogId"`
	ReqNo           string     `gorm:"size:64;index" json:"reqNo"`
	ConsumerName    string     `gorm:"size:128" json:"consumerName"`
	Purpose         string     `gorm:"type:text" json:"purpose"`
	MaskRule        string     `gorm:"type:text" json:"maskRule"`
	MaxCalls        int        `json:"maxCalls"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `json:"approverUserId"`
	Status          string     `gorm:"size:16;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (ShareRequest) TableName() string { return "t69_dp_share_reqs" }

type ShareToken struct {
	model.Base
	PlantID      uint   `gorm:"index" json:"plantId"`
	ReqID        uint   `gorm:"index" json:"reqId"`
	TokenCode    string `gorm:"size:64;uniqueIndex" json:"tokenCode"`
	MaxCalls     int    `json:"maxCalls"`
	UsedCalls    int    `json:"usedCalls"`
	WatermarkTag string `gorm:"size:128" json:"watermarkTag"`
	Status       string `gorm:"size:16;index" json:"status"`
}

func (ShareToken) TableName() string { return "t69_dp_tokens" }

type ShareAuditLog struct {
	model.Base
	PlantID      uint      `gorm:"index" json:"plantId"`
	TokenID      uint      `gorm:"index" json:"tokenId"`
	ConsumerName string    `gorm:"size:128" json:"consumerName"`
	WatermarkTag string    `gorm:"size:128" json:"watermarkTag"`
	CalledBy     string    `gorm:"size:64" json:"calledBy"`
	CalledAt     time.Time `json:"calledAt"`
}

func (ShareAuditLog) TableName() string { return "t69_dp_audit_logs" }
