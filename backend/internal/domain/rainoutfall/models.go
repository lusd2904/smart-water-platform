package rainoutfall

import (
	"swplatform/internal/model"
	"time"
)

const (
	OutfallTypeRain     = "雨水排口"
	OutfallTypeCSO      = "合流溢流口"
	OutfallTypeEffluent = "尾水排放口"

	StatusOutfallNormal   = "正常受控"
	StatusOutfallRed      = "晴天异常红牌"
	StatusOutfallBlocking = "封堵整治中"

	WeatherDry  = "晴天"
	WeatherRain = "雨天"

	BlockMethodWall   = "砌墙封堵"
	BlockMethodAirbag = "气囊封堵"
	BlockMethodRewire = "错接改管"
	BlockMethodWeir   = "截流井改造"

	StatusBlockInProgress = "施工封堵中"
	StatusBlockVerified   = "已验收闭环"

	StatusClearPending  = "待审批"
	StatusClearApproved = "已核准销号"
	StatusClearRejected = "已驳回"
)

// RiverOutfall 入河排污口/雨水排口一档台账。
type RiverOutfall struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	OutfallNo        string     `gorm:"size:64;uniqueIndex" json:"outfallNo"`
	RiverName        string     `gorm:"size:128" json:"riverName"`
	OutfallType      string     `gorm:"size:32;index" json:"outfallType"`
	MaxCodMgL        float64    `json:"maxCodMgL"`
	MaxNh3nMgL       float64    `json:"maxNh3nMgL"`
	Status           string     `gorm:"size:24;index" json:"status"`
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
}

func (RiverOutfall) TableName() string { return "t85_ro_outfalls" }

// OutfallPatrol 排口晴天巡测与水质快检记录。
type OutfallPatrol struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	OutfallID       uint       `gorm:"index" json:"outfallId"`
	PatrolNo        string     `gorm:"size:64;uniqueIndex" json:"patrolNo"`
	Weather         string     `gorm:"size:16;index" json:"weather"`
	IsFlowing       bool       `json:"isFlowing"`
	CodMgL          float64    `json:"codMgL"`
	Nh3nMgL         float64    `json:"nh3nMgL"`
	Abnormal        bool       `gorm:"index" json:"abnormal"`
	PatrolledAt     *time.Time `json:"patrolledAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
}

func (OutfallPatrol) TableName() string { return "t85_ro_patrols" }

// OutfallBlockOrder 排口溯源封堵与应急截流处置工单。
type OutfallBlockOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	OutfallID      uint       `gorm:"index" json:"outfallId"`
	BlockNo        string     `gorm:"size:64;uniqueIndex" json:"blockNo"`
	SourceUnit     string     `gorm:"size:128" json:"sourceUnit"`
	BlockMethod    string     `gorm:"size:32;index" json:"blockMethod"`
	CostYuan       float64    `json:"costYuan"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `gorm:"index" json:"verifierUserId"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (OutfallBlockOrder) TableName() string { return "t85_ro_blocks" }

// OutfallClearReq 排口晴天复测达标销号审批单。
type OutfallClearReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	OutfallID      uint       `gorm:"index" json:"outfallId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	RetestPatrolID uint       `gorm:"index" json:"retestPatrolId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (OutfallClearReq) TableName() string { return "t85_ro_clears" }
