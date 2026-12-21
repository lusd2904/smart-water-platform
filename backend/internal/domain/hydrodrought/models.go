package hydrodrought

import (
	"time"

	"swplatform/internal/model"
)

const (
	GradeNormal          = "常态"
	GradeYellowDrought   = "黄色抗旱"
	GradeRedLockIndustry = "红色特旱锁工业"

	UseCategoryDomestic    = "城乡生活保供"
	UseCategoryAgriculture = "农业灌溉"
	UseCategoryIndustry    = "工业生产"

	StatusAllocDone = "已核销放水"

	StatusTankerPending = "待双签派遣"
	StatusTankerDone    = "已完成送水"

	StatusLiftPending  = "待双签解警"
	StatusLiftApproved = "已解除旱警"
)

// DroughtSource 流域抗旱水源水库台账（死水位红线与旱情分级门禁基线）。
type DroughtSource struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	SourceCode     string  `gorm:"size:64;uniqueIndex" json:"sourceCode"`
	SourceName     string  `gorm:"size:128" json:"sourceName"`
	DeadLevelM     float64 `json:"deadLevelM"`
	CurrentLevelM  float64 `json:"currentLevelM"`
	AvailableWanM3 float64 `json:"availableWanM3"`
	DroughtGrade   string  `gorm:"size:16;index" json:"droughtGrade"`
}

func (DroughtSource) TableName() string { return "t83_hd_sources" }

// WaterQuotaAlloc 先生活后工业分档供水配额核销放水台账。
type WaterQuotaAlloc struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SourceID       uint       `gorm:"index" json:"sourceId"`
	AllocNo        string     `gorm:"size:64;uniqueIndex" json:"allocNo"`
	UseCategory    string     `gorm:"size:24;index" json:"useCategory"`
	RequestWanM3   float64    `json:"requestWanM3"`
	AllocatedAt    *time.Time `json:"allocatedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (WaterQuotaAlloc) TableName() string { return "t83_hd_allocs" }

// DroughtTankerOrder 应急拉水车队异人双签派遣单。
type DroughtTankerOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SourceID       uint       `gorm:"index" json:"sourceId"`
	OrderNo        string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	TargetTown     string     `gorm:"size:128" json:"targetTown"`
	TruckCount     int        `json:"truckCount"`
	VolumeM3       float64    `json:"volumeM3"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (DroughtTankerOrder) TableName() string { return "t83_hd_tankers" }

// DroughtLiftReq 旱情解除复核与异人双签解警申请单。
type DroughtLiftReq struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SourceID        uint       `gorm:"index" json:"sourceId"`
	LiftNo          string     `gorm:"size:64;uniqueIndex" json:"liftNo"`
	ObservedLevelM  float64    `json:"observedLevelM"`
	ReplenishNote   string     `gorm:"type:text" json:"replenishNote"`
	ObservedAt      *time.Time `json:"observedAt"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (DroughtLiftReq) TableName() string { return "t83_hd_lifts" }
