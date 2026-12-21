package hsefire

import (
	"swplatform/internal/model"
	"time"
)

// FireZone 厂站重点防火区台账。
type FireZone struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	ZoneCode     string     `gorm:"size:64;uniqueIndex" json:"zoneCode"`
	ZoneName     string     `gorm:"size:128" json:"zoneName"`
	RiskLevel    string     `gorm:"size:16;index" json:"riskLevel"`
	HydrantCount int        `json:"hydrantCount"`
	LastLockID   uint       `json:"lastLockId"`
	LastLockAt   *time.Time `json:"lastLockAt"`
	Status       string     `gorm:"size:24;index" json:"status"`
}

func (FireZone) TableName() string { return "t81_hf_zones" }

// FireEquipCheck 消防设施巡检与缺陷判定记录。
type FireEquipCheck struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ZoneID          uint       `gorm:"index" json:"zoneId"`
	CheckNo         string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	PressureMpa     float64    `json:"pressureMpa"`
	ExtinguisherOk  bool       `json:"extinguisherOk"`
	AlarmLinked     bool       `json:"alarmLinked"`
	Passed          bool       `json:"passed"`
	DefectNote      string     `gorm:"size:200" json:"defectNote"`
	CheckedAt       *time.Time `json:"checkedAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
}

func (FireEquipCheck) TableName() string { return "t81_hf_checks" }

// HotWorkGate 动火作业许可联动门禁单。
type HotWorkGate struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ZoneID          uint       `gorm:"index" json:"zoneId"`
	PermitNo        string     `gorm:"size:64;uniqueIndex" json:"permitNo"`
	WorkDesc        string     `gorm:"type:text" json:"workDesc"`
	GasCleared      bool       `json:"gasCleared"`
	FireWatchName   string     `gorm:"size:64" json:"fireWatchName"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (HotWorkGate) TableName() string { return "t81_hf_hotworks" }

// FireDefectClose 防火区消防缺陷整改复检解禁单。
type FireDefectClose struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	ZoneID          uint       `gorm:"index" json:"zoneId"`
	UnlockNo        string     `gorm:"size:64;uniqueIndex" json:"unlockNo"`
	RectifyDetail   string     `gorm:"type:text" json:"rectifyDetail"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (FireDefectClose) TableName() string { return "t81_hf_unlocks" }
