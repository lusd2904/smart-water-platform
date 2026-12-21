package leveeops

import (
	"time"

	"swplatform/internal/model"
)

// LeveeSection 河湖堤防险工险段台账。
type LeveeSection struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	SectionCode string  `gorm:"size:64;uniqueIndex" json:"sectionCode"`
	RiverName   string  `gorm:"size:64" json:"riverName"`
	StakeRange  string  `gorm:"size:64" json:"stakeRange"`
	RiskLevel   string  `gorm:"size:16" json:"riskLevel"` // 一般/重点/极高
	CrestElevM  float64 `json:"crestElevM"`
	WarnLevelM  float64 `json:"warnLevelM"`
	Status      string  `gorm:"size:24;index" json:"status"` // 正常/红色预警/抢险中
}

func (LeveeSection) TableName() string { return "t77_lv_sections" }

// LeveePatrol 汛期巡堤查险记录。
type LeveePatrol struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SectionID       uint       `gorm:"index" json:"sectionId"`
	PatrolNo        string     `gorm:"size:64;uniqueIndex" json:"patrolNo"`
	WaterLevelM     float64    `json:"waterLevelM"`
	DefectType      string     `gorm:"size:16" json:"defectType"` // 无异常/渗漏/管涌/滑坡/漫溢
	Note            string     `gorm:"type:text" json:"note"`
	Patroller       string     `gorm:"size:64" json:"patroller"`
	PatrollerUserID uint       `gorm:"index" json:"patrollerUserId"`
	PatrolledAt     *time.Time `json:"patrolledAt"`
	AlertTriggered  bool       `gorm:"index" json:"alertTriggered"`
}

func (LeveePatrol) TableName() string { return "t77_lv_patrols" }

// LeveeHazard 险情处置与闭环复核销警单。
type LeveeHazard struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SectionID       uint       `gorm:"index" json:"sectionId"`
	PatrolID        uint       `gorm:"index" json:"patrolId"`
	HazardNo        string     `gorm:"size:64;uniqueIndex" json:"hazardNo"`
	DefectType      string     `gorm:"size:16" json:"defectType"`
	Severity        string     `gorm:"size:16;index" json:"severity"` // 黄警/橙警/红警
	MeasureDesc     string     `gorm:"type:text" json:"measureDesc"`
	Creator         string     `gorm:"size:64" json:"creator"`
	CreatorUserID   uint       `gorm:"index" json:"creatorUserId"`
	Submitter       string     `gorm:"size:64" json:"submitter"`
	SubmitterUserID uint       `gorm:"index" json:"submitterUserId"`
	Reviewer        string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID  uint       `gorm:"index" json:"reviewerUserId"`
	Status          string     `gorm:"size:24;index" json:"status"` // 处置中/待复核销警/已销警
	SubmittedAt     *time.Time `json:"submittedAt"`
	ClosedAt        *time.Time `json:"closedAt"`
}

func (LeveeHazard) TableName() string { return "t77_lv_hazards" }

// FloodMaterial 防汛抢险物料库存。
type FloodMaterial struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	ItemCode       string  `gorm:"size:64;uniqueIndex" json:"itemCode"`
	ItemName       string  `gorm:"size:128" json:"itemName"`
	Unit           string  `gorm:"size:16" json:"unit"`
	StockQty       float64 `json:"stockQty"`
	MinReserveQty  float64 `json:"minReserveQty"`
	LastDispatchNo string  `gorm:"size:64" json:"lastDispatchNo"`
	UpdatedBy      string  `gorm:"size:64" json:"updatedBy"`
	Status         string  `gorm:"size:24;index" json:"status"` // 充足/紧缺/告急
}

func (FloodMaterial) TableName() string { return "t77_lv_materials" }
