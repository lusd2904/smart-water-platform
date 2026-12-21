package ruralwq

import (
	"swplatform/internal/model"
	"time"
)

type RuralWaterWorks struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	WorksCode     string  `gorm:"size:64;index" json:"worksCode"`
	TownName      string  `gorm:"size:96" json:"townName"`
	VillageName   string  `gorm:"size:96" json:"villageName"`
	ScaleType     string  `gorm:"size:24;index" json:"scaleType"`
	DesignM3Day   float64 `json:"designM3Day"`
	CoveredPop    int     `json:"coveredPop"`
	DisinfectMode string  `gorm:"size:64" json:"disinfectMode"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (RuralWaterWorks) TableName() string { return "t70_rw_works" }

type DisinfectSample struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	WorksID          uint       `gorm:"index" json:"worksId"`
	SamplePoint      string     `gorm:"size:128" json:"samplePoint"`
	ResidualChlorine float64    `json:"residualChlorine"`
	TurbidityNTU     float64    `json:"turbidityNtu"`
	ColiformMPN      float64    `json:"coliformMpn"`
	Analyst          string     `gorm:"size:64" json:"analyst"`
	AnalystUserID    uint       `gorm:"index" json:"analystUserId"`
	Passed           bool       `gorm:"index" json:"passed"`
	SampledAt        *time.Time `json:"sampledAt"`
}

func (DisinfectSample) TableName() string { return "t70_rw_samples" }

type EmergencyTruckOrder struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	WorksID          uint       `gorm:"index" json:"worksId"`
	OrderNo          string     `gorm:"size:64;index" json:"orderNo"`
	AffectedPop      int        `json:"affectedPop"`
	TruckPlate       string     `gorm:"size:32" json:"truckPlate"`
	WaterTon         float64    `json:"waterTon"`
	Dispatcher       string     `gorm:"size:64" json:"dispatcher"`
	DispatcherUserID uint       `gorm:"index" json:"dispatcherUserId"`
	Receiver         string     `gorm:"size:64" json:"receiver"`
	ReceiverUserID   uint       `gorm:"index" json:"receiverUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ReceivedAt       *time.Time `json:"receivedAt"`
}

func (EmergencyTruckOrder) TableName() string { return "t70_rw_trucks" }

type WorksRestoreReview struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	WorksID         uint       `gorm:"index" json:"worksId"`
	ReviewNo        string     `gorm:"size:64;index" json:"reviewNo"`
	RectifyMeasure  string     `gorm:"type:text" json:"rectifyMeasure"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	RetestSampleID  uint       `gorm:"index" json:"retestSampleId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (WorksRestoreReview) TableName() string { return "t70_rw_restores" }
