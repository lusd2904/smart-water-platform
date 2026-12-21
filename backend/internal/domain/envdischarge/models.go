package envdischarge

import (
	"swplatform/internal/model"
	"time"
)

// PermitQuota 厂站排污许可证年度污染物总量配额台账。
type PermitQuota struct {
	model.Base
	PermitNo         string     `gorm:"size:64;uniqueIndex" json:"permitNo"`
	PlantID          uint       `gorm:"index" json:"plantId"`
	Pollutant        string     `gorm:"size:24;index" json:"pollutant"`
	Year             int        `gorm:"index" json:"year"`
	LimitTon         float64    `json:"limitTon"`
	UsedTon          float64    `json:"usedTon"`
	RemainingTon     float64    `json:"remainingTon"`
	ConcLimitMgL     float64    `json:"concLimitMgL"`
	Status           string     `gorm:"size:24;index" json:"status"`
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	ValidUntil       *time.Time `json:"validUntil"`
}

func (PermitQuota) TableName() string { return "t84_ed_quotas" }

// DischargeSample 排口在线/手工监测与污染物总量核销记录。
type DischargeSample struct {
	model.Base
	SampleNo      string     `gorm:"size:64;uniqueIndex" json:"sampleNo"`
	QuotaID       uint       `gorm:"index" json:"quotaId"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	FlowM3        float64    `json:"flowM3"`
	ConcMgL       float64    `json:"concMgL"`
	LoadTon       float64    `json:"loadTon"`
	Exceeded      bool       `gorm:"index" json:"exceeded"`
	SampledAt     *time.Time `gorm:"index" json:"sampledAt"`
	Sampler       string     `gorm:"size:64" json:"sampler"`
	SamplerUserID uint       `gorm:"index" json:"samplerUserId"`
	Remark        string     `gorm:"size:255" json:"remark"`
}

func (DischargeSample) TableName() string { return "t84_ed_samples" }

// RectifyOrder 超标整改与排口溯源处置单。
type RectifyOrder struct {
	model.Base
	OrderNo        string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	RootCause      string     `gorm:"type:text" json:"rootCause"`
	ActionPlan     string     `gorm:"type:text" json:"actionPlan"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `gorm:"index" json:"verifierUserId"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (RectifyOrder) TableName() string { return "t84_ed_rectifies" }

// UnlockPermitReq 排口复测解锁恢复排污审批单。
type UnlockPermitReq struct {
	model.Base
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	RetestSampleID uint       `gorm:"index" json:"retestSampleId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	Remark         string     `gorm:"size:255" json:"remark"`
}

func (UnlockPermitReq) TableName() string { return "t84_ed_unlocks" }
