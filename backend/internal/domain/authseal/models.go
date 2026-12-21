package authseal

import (
	"time"

	"swplatform/internal/model"
)

const (
	SealTypeOfficial = "公章"
	SealTypeContract = "合同专用章"
	SealTypeFinance  = "财务专用章"
	SealTypeEsign    = "电子签章"

	SealStatusActive  = "在管正常"
	SealStatusFrozen  = "审计冻结"
	SealStatusRevoked = "已缴销"

	GrantStatusPending   = "待双签"
	GrantStatusApproved  = "已授权"
	GrantStatusExhausted = "已用罄"
	GrantStatusVoid      = "已作废"

	IssueTypeUnauthorized = "越权用印"
	IssueTypeBlankPage    = "空白页用印"
	IssueTypeDualMissing  = "双人保管缺失"

	FreezeStatusPending  = "冻结待整改"
	FreezeStatusUnfrozen = "已解封"
)

// OrgSeal 集团电子印章与实物印模双人保管台账。
type OrgSeal struct {
	model.Base
	PlantID    uint   `gorm:"index" json:"plantId"`
	SealCode   string `gorm:"size:64;uniqueIndex" json:"sealCode"`
	SealName   string `gorm:"size:128" json:"sealName"`
	SealType   string `gorm:"size:24;index" json:"sealType"` // 公章/合同专用章/财务专用章/电子签章
	CustodianA string `gorm:"size:64" json:"custodianA"`
	CustodianB string `gorm:"size:64" json:"custodianB"`
	Status     string `gorm:"size:24;index" json:"status"` // 在管正常/审计冻结/已缴销
}

func (OrgSeal) TableName() string { return "t81_as_seals" }

// SealAuthGrant 用印申请与异人双签授权单。
type SealAuthGrant struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SealID          uint       `gorm:"index" json:"sealId"`
	GrantNo         string     `gorm:"size:64;uniqueIndex" json:"grantNo"`
	DocTitle        string     `gorm:"size:160" json:"docTitle"`
	MaxUses         int        `json:"maxUses"`
	RemainingUses   int        `json:"remainingUses"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"` // 待双签/已授权/已用罄/已作废
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (SealAuthGrant) TableName() string { return "t81_as_grants" }

// SealUseLog 核定用印次数原子扣减流水记录。
type SealUseLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SealID         uint       `gorm:"index" json:"sealId"`
	GrantID        uint       `gorm:"index" json:"grantId"`
	LogNo          string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	UseCount       int        `json:"useCount"`
	DocHash        string     `gorm:"size:128" json:"docHash"`
	UsedAt         *time.Time `json:"usedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (SealUseLog) TableName() string { return "t81_as_use_logs" }

// SealAuditFreeze 越权用印审计冻结与异人解封记录。
type SealAuditFreeze struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SealID          uint       `gorm:"index" json:"sealId"`
	FreezeNo        string     `gorm:"size:64;uniqueIndex" json:"freezeNo"`
	IssueType       string     `gorm:"size:32;index" json:"issueType"` // 越权用印/空白页用印/双人保管缺失
	Detail          string     `gorm:"type:text" json:"detail"`
	OccurredAt      *time.Time `json:"occurredAt"`
	Reporter        string     `gorm:"size:64" json:"reporter"`
	ReporterUserID  uint       `gorm:"index" json:"reporterUserId"`
	Unfreezer       string     `gorm:"size:64" json:"unfreezer"`
	UnfreezerUserID uint       `gorm:"index" json:"unfreezerUserId"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Status          string     `gorm:"size:24;index" json:"status"` // 冻结待整改/已解封
	UnfrozenAt      *time.Time `json:"unfrozenAt"`
}

func (SealAuditFreeze) TableName() string { return "t81_as_freezes" }
