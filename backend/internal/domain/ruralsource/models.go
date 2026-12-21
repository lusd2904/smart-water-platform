package ruralsource

import (
	"swplatform/internal/model"
	"time"
)

// RuralSource 农村集中供水水源地台账。
type RuralSource struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	SourceCode       string     `gorm:"size:64;uniqueIndex" json:"sourceCode"`
	SourceName       string     `gorm:"size:128" json:"sourceName"`
	SourceType       string     `gorm:"size:32;index" json:"sourceType"`
	DesignM3Day      float64    `gorm:"column:design_m3_day" json:"designM3Day"`
	BackupSourceName string     `gorm:"size:128" json:"backupSourceName"`
	Status           string     `gorm:"size:32;index" json:"status"`
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
}

func (RuralSource) TableName() string { return "t85_rs_sources" }

// SourcePatrol 水源保护区围网立标与原水快检巡查记录。
type SourcePatrol struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SourceID        uint       `gorm:"index" json:"sourceId"`
	PatrolNo        string     `gorm:"size:64;uniqueIndex" json:"patrolNo"`
	FenceIntact     bool       `json:"fenceIntact"`
	TurbidityNtu    float64    `gorm:"column:turbidity_ntu" json:"turbidityNtu"`
	Nh3nMgL         float64    `gorm:"column:nh3n_mg_l" json:"nh3nMgL"`
	Abnormal        bool       `gorm:"index" json:"abnormal"`
	Remark          string     `gorm:"size:255" json:"remark"`
	PatrolledAt     *time.Time `gorm:"index" json:"patrolledAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
}

func (SourcePatrol) TableName() string { return "t85_rs_patrols" }

// BackupSwitchOrder 备用水源切换与应急供水保供令。
type BackupSwitchOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SourceID       uint       `gorm:"index" json:"sourceId"`
	SwitchNo       string     `gorm:"size:64;uniqueIndex" json:"switchNo"`
	BackupMode     string     `gorm:"size:32;index" json:"backupMode"`
	SupplyM3Day    float64    `gorm:"column:supply_m3_day" json:"supplyM3Day"`
	Remark         string     `gorm:"size:255" json:"remark"`
	Status         string     `gorm:"size:32;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	Finisher       string     `gorm:"size:64" json:"finisher"`
	FinisherUserID uint       `gorm:"index" json:"finisherUserId"`
	FinishedAt     *time.Time `json:"finishedAt"`
}

func (BackupSwitchOrder) TableName() string { return "t85_rs_switches" }

// SourceResumeReq 主水源复检合格恢复取水审批单。
type SourceResumeReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SourceID       uint       `gorm:"index" json:"sourceId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	RetestPatrolID uint       `gorm:"index" json:"retestPatrolId"`
	Remark         string     `gorm:"size:255" json:"remark"`
	Status         string     `gorm:"size:32;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (SourceResumeReq) TableName() string { return "t85_rs_resumes" }
