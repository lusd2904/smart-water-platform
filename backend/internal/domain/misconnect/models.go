package misconnect

import (
	"swplatform/internal/model"
	"time"
)

// MisconnectPoint 雨污混错接点位台账。
type MisconnectPoint struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PointCode      string     `gorm:"size:64;uniqueIndex" json:"pointCode"`
	Location       string     `gorm:"size:255" json:"location"`
	MixType        string     `gorm:"size:24" json:"mixType"`
	Severity       string     `gorm:"size:16" json:"severity"`
	SourceUnit     string     `gorm:"size:128" json:"sourceUnit"`
	FoundAt        *time.Time `json:"foundAt"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (MisconnectPoint) TableName() string { return "t77_mc_points" }

// MisconnectRectify 混错接整改工单。
type MisconnectRectify struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	PointID       uint       `gorm:"index" json:"pointId"`
	OrderNo       string     `gorm:"size:64;uniqueIndex" json:"orderNo"`
	PlanDesc      string     `gorm:"type:text" json:"planDesc"`
	Contractor    string     `gorm:"size:128" json:"contractor"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	FinishedAt    *time.Time `json:"finishedAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (MisconnectRectify) TableName() string { return "t77_mc_rectifies" }

// MisconnectRecheck 整改复检与销号记录。
type MisconnectRecheck struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PointID        uint       `gorm:"index" json:"pointId"`
	RectifyID      uint       `gorm:"index" json:"rectifyId"`
	RecheckNo      string     `gorm:"size:64;uniqueIndex" json:"recheckNo"`
	Passed         bool       `json:"passed"`
	TurbidityNtu   float64    `json:"turbidityNtu"`
	CodMgL         float64    `json:"codMgL"`
	CheckedAt      *time.Time `json:"checkedAt"`
	Checker        string     `gorm:"size:64" json:"checker"`
	CheckerUserID  uint       `gorm:"index" json:"checkerUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (MisconnectRecheck) TableName() string { return "t77_mc_rechecks" }

// ThirdPartyProtect 第三方涉排施工保护交底与沉降监测。
type ThirdPartyProtect struct {
	model.Base
	PlantID              uint       `gorm:"index" json:"plantId"`
	ProjectCode          string     `gorm:"size:64;uniqueIndex" json:"projectCode"`
	ProjectName          string     `gorm:"size:128" json:"projectName"`
	PipeZone             string     `gorm:"size:128" json:"pipeZone"`
	Briefed              bool       `json:"briefed"`
	SettlementMm         float64    `json:"settlementMm"`
	LimitMm              float64    `json:"limitMm"`
	Creator              string     `gorm:"size:64" json:"creator"`
	CreatorUserID        uint       `gorm:"index" json:"creatorUserId"`
	LastMonitor          string     `gorm:"size:64" json:"lastMonitor"`
	LastMonitorUserID    uint       `gorm:"index" json:"lastMonitorUserId"`
	LastStopAt           *time.Time `json:"lastStopAt"`
	ResumeApprover       string     `gorm:"size:64" json:"resumeApprover"`
	ResumeApproverUserID uint       `gorm:"index" json:"resumeApproverUserId"`
	Status               string     `gorm:"size:24;index" json:"status"`
	UpdatedCheckAt       *time.Time `json:"updatedCheckAt"`
}

func (ThirdPartyProtect) TableName() string { return "t77_mc_protections" }
