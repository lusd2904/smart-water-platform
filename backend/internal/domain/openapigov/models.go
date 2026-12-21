package openapigov

import (
	"swplatform/internal/model"
	"time"
)

// OpenApiApp 政务共享 OpenAPI 应用备案台账。
type OpenApiApp struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AppCode        string     `gorm:"size:64;uniqueIndex" json:"appCode"`
	AppName        string     `gorm:"size:128" json:"appName"`
	OrgName        string     `gorm:"size:128" json:"orgName"`
	DailyQuota     int        `json:"dailyQuota"`
	RemainingQuota int        `json:"remainingQuota"`
	KeyVersion     int        `json:"keyVersion"`
	LastBreachID   uint       `json:"lastBreachId"`
	LastBreachAt   *time.Time `json:"lastBreachAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (OpenApiApp) TableName() string { return "t80_oa_apps" }

// ApiQuotaCall 政务共享接口日配额调用核销记录。
type ApiQuotaCall struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AppID          uint       `gorm:"index" json:"appId"`
	CallNo         string     `gorm:"size:64;uniqueIndex" json:"callNo"`
	ApiPath        string     `gorm:"size:128" json:"apiPath"`
	CallCount      int        `json:"callCount"`
	CalledAt       *time.Time `json:"calledAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (ApiQuotaCall) TableName() string { return "t80_oa_quotas" }

// ApiKeyRotation 应用密钥双签轮换单。
type ApiKeyRotation struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AppID          uint       `gorm:"index" json:"appId"`
	RotateNo       string     `gorm:"size:64;uniqueIndex" json:"rotateNo"`
	Reason         string     `gorm:"type:text" json:"reason"`
	OldKeyVersion  int        `json:"oldKeyVersion"`
	NewKeyVersion  int        `json:"newKeyVersion"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (ApiKeyRotation) TableName() string { return "t80_oa_key_rotations" }

// ApiBreachEvent 异常调用熔断与解封事件记录。
type ApiBreachEvent struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	AppID           uint       `gorm:"index" json:"appId"`
	BreachNo        string     `gorm:"size:64;uniqueIndex" json:"breachNo"`
	BreachType      string     `gorm:"size:32;index" json:"breachType"`
	Detail          string     `gorm:"type:text" json:"detail"`
	OccurredAt      *time.Time `json:"occurredAt"`
	Reporter        string     `gorm:"size:64" json:"reporter"`
	ReporterUserID  uint       `gorm:"index" json:"reporterUserId"`
	Unfreezer       string     `gorm:"size:64" json:"unfreezer"`
	UnfreezerUserID uint       `gorm:"index" json:"unfreezerUserId"`
	RectifyNote     string     `gorm:"type:text" json:"rectifyNote"`
	Status          string     `gorm:"size:24;index" json:"status"`
	UnfrozenAt      *time.Time `json:"unfrozenAt"`
}

func (ApiBreachEvent) TableName() string { return "t80_oa_breaches" }
