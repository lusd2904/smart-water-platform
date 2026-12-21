package supplychem

import (
	"swplatform/internal/model"
	"time"
)

const (
	// 供水厂混凝剂与消毒剂类型白名单
	ChemTypePAC   = "聚合氯化铝PAC"
	ChemTypePAM   = "聚丙烯酰胺PAM"
	ChemTypeNaClO = "次氯酸钠"

	// 投加线状态
	LineStatusNormal = "正常投加"
	LineStatusLocked = "超红线锁线"

	// 投加运行记录状态
	LogStatusNormal      = "正常"
	LogStatusBoosted     = "应急提量运行"
	LogStatusOverRedline = "超红线锁线"

	// 高浊应急提量单状态
	BoostStatusPending  = "待审批"
	BoostStatusActive   = "已生效"
	BoostStatusRejected = "已驳回"
	BoostStatusClosed   = "已关闭"

	// 月度药耗定稿锁状态
	MonthLockStatusDraft  = "待定稿"
	MonthLockStatusLocked = "已定稿"
)

// DoseLine 水厂混凝剂/消毒剂投加线台账。
type DoseLine struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	LineCode         string     `gorm:"size:64;uniqueIndex" json:"lineCode"`
	LineName         string     `gorm:"size:128" json:"lineName"`
	ChemType         string     `gorm:"size:32;index" json:"chemType"`
	StdDoseMgL       float64    `json:"stdDoseMgL"`
	MaxDoseMgL       float64    `json:"maxDoseMgL"`
	Status           string     `gorm:"size:24;index" json:"status"`
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `json:"lastLockerUserId"`
}

func (DoseLine) TableName() string { return "t83_sc_lines" }

// DoseLog 水厂药剂投加运行记录（服务端核算实测投加率、偏差率及超红线自动锁线）。
type DoseLog struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	LineID            uint       `gorm:"index" json:"lineId"`
	LogNo             string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	PeriodMonth       string     `gorm:"size:7;index" json:"periodMonth"`
	InflowM3          float64    `json:"inflowM3"`
	ActualKg          float64    `json:"actualKg"`
	ActualDoseMgL     float64    `json:"actualDoseMgL"`
	StdDoseMgL        float64    `json:"stdDoseMgL"`
	MaxDoseMgL        float64    `json:"maxDoseMgL"`
	EffectiveLimitMgL float64    `json:"effectiveLimitMgL"`
	DeviationPct      float64    `json:"deviationPct"`
	OverRedline       bool       `json:"overRedline"`
	BoostID           uint       `gorm:"index" json:"boostId"`
	DosedAt           *time.Time `json:"dosedAt"`
	Operator          string     `gorm:"size:64" json:"operator"`
	OperatorUserID    uint       `json:"operatorUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
}

func (DoseLog) TableName() string { return "t83_sc_logs" }

// EmergencyBoost 高浊度/突发水质应急提量申请单（上限常规红线 150%，三方异人双签审批）。
type EmergencyBoost struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	LineID           uint       `gorm:"index" json:"lineId"`
	BoostNo          string     `gorm:"size:64;uniqueIndex" json:"boostNo"`
	TurbidityNtu     float64    `json:"turbidityNtu"`
	RequestedDoseMgL float64    `json:"requestedDoseMgL"`
	MaxDoseMgL       float64    `json:"maxDoseMgL"`
	Reason           string     `gorm:"type:text" json:"reason"`
	ValidUntil       *time.Time `json:"validUntil"`
	Status           string     `gorm:"size:24;index" json:"status"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `json:"creatorUserId"`
	Approver         string     `gorm:"size:64" json:"approver"`
	ApproverUserID   uint       `json:"approverUserId"`
	ApprovedAt       *time.Time `json:"approvedAt"`
	ReviewNote       string     `gorm:"type:text" json:"reviewNote"`
	Closer           string     `gorm:"size:64" json:"closer"`
	CloserUserID     uint       `json:"closerUserId"`
	ClosedAt         *time.Time `json:"closedAt"`
}

func (EmergencyBoost) TableName() string { return "t83_sc_boosts" }

// MonthChemLock 月度药耗考核定稿锁（联合唯一索引，定稿需无未闭环锁线与待审批提量单并异人双签）。
type MonthChemLock struct {
	model.Base
	PlantID           uint       `gorm:"uniqueIndex:ux_t83_sc_mlock_pm,priority:1" json:"plantId"`
	PeriodMonth       string     `gorm:"size:7;uniqueIndex:ux_t83_sc_mlock_pm,priority:2" json:"periodMonth"`
	TotalKg           float64    `json:"totalKg"`
	AvgDeviationPct   float64    `json:"avgDeviationPct"`
	OpenLockCount     int        `json:"openLockCount"`
	PendingBoostCount int        `json:"pendingBoostCount"`
	Status            string     `gorm:"size:24;index" json:"status"`
	Creator           string     `gorm:"size:64" json:"creator"`
	CreatorUserID     uint       `json:"creatorUserId"`
	Approver          string     `gorm:"size:64" json:"approver"`
	ApproverUserID    uint       `json:"approverUserId"`
	LockedAt          *time.Time `json:"lockedAt"`
}

func (MonthChemLock) TableName() string { return "t83_sc_month_locks" }
