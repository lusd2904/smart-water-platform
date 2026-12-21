package canalquota

import (
	"time"

	"swplatform/internal/model"
)

// CanalQuota 数字灌区干支渠年度农业配水定额台账（超流红牌锁闸基线与定额余额管控）。
type CanalQuota struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	CanalCode        string     `gorm:"size:64;uniqueIndex" json:"canalCode"`
	CanalName        string     `gorm:"size:128" json:"canalName"`
	Year             int        `gorm:"index" json:"year"`
	AnnualQuotaWanM3 float64    `gorm:"column:annual_quota_wan_m3" json:"annualQuotaWanM3"`
	UsedWanM3        float64    `gorm:"column:used_wan_m3" json:"usedWanM3"`
	RemainingWanM3   float64    `gorm:"column:remaining_wan_m3" json:"remainingWanM3"`
	MaxFlowM3s       float64    `gorm:"column:max_flow_m3s" json:"maxFlowM3s"`
	Status           string     `gorm:"size:32;index" json:"status"`
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
}

func (CanalQuota) TableName() string { return "t86_cq_quotas" }

// GateReleaseLog 渠首开闸放水与农业用水定额原子核销单。
type GateReleaseLog struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	ReleaseNo      string     `gorm:"size:64;uniqueIndex" json:"releaseNo"`
	FlowM3s        float64    `gorm:"column:flow_m3s" json:"flowM3s"`
	VolumeWanM3    float64    `gorm:"column:volume_wan_m3" json:"volumeWanM3"`
	OverFlow       bool       `gorm:"column:over_flow;index" json:"overFlow"`
	Remark         string     `gorm:"size:255" json:"remark"`
	ReleasedAt     *time.Time `gorm:"index" json:"releasedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (GateReleaseLog) TableName() string { return "t86_cq_releases" }

// GateUnlockReq 超流红牌安全复检解闸三方异人双签审批单。
type GateUnlockReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	CheckNote      string     `gorm:"size:255" json:"checkNote"`
	Status         string     `gorm:"size:32;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"size:255" json:"reviewNote"`
}

func (GateUnlockReq) TableName() string { return "t86_cq_unlocks" }

// SavingRebateOrder 灌区节水精准补贴/水权回购奖励异人双签核销单。
type SavingRebateOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	RebateNo       string     `gorm:"size:64;uniqueIndex" json:"rebateNo"`
	BankVoucher    string     `gorm:"size:64;uniqueIndex" json:"bankVoucher"`
	SavedWanM3     float64    `gorm:"column:saved_wan_m3" json:"savedWanM3"`
	UnitYuanPerWan float64    `gorm:"column:unit_yuan_per_wan" json:"unitYuanPerWan"`
	RebateYuan     float64    `gorm:"column:rebate_yuan" json:"rebateYuan"`
	Remark         string     `gorm:"size:255" json:"remark"`
	Status         string     `gorm:"size:32;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"size:255" json:"reviewNote"`
}

func (SavingRebateOrder) TableName() string { return "t86_cq_rebates" }
