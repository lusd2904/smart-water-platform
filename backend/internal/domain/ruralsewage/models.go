package ruralsewage

import (
	"swplatform/internal/model"
	"time"
)

type RuralSewageSite struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	SiteCode       string  `gorm:"size:64;index" json:"siteCode"`
	TownName       string  `gorm:"size:96" json:"townName"`
	VillageName    string  `gorm:"size:96" json:"villageName"`
	ProcessType    string  `gorm:"size:32;index" json:"processType"`
	DesignM3Day    float64 `json:"designM3Day"`
	VendorName     string  `gorm:"size:96" json:"vendorName"`
	MonthlyFeeYuan float64 `json:"monthlyFeeYuan"`
	Status         string  `gorm:"size:24;index" json:"status"`
}

func (RuralSewageSite) TableName() string { return "t72_rs_sites" }

type SiteInspectLog struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SiteID          uint       `gorm:"index" json:"siteId"`
	LogNo           string     `gorm:"size:64;index" json:"logNo"`
	PowerOnline     bool       `gorm:"index" json:"powerOnline"`
	EffluentCod     float64    `json:"effluentCod"`
	EffluentNh3n    float64    `json:"effluentNh3n"`
	Passed          bool       `gorm:"index" json:"passed"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
	InspectedAt     *time.Time `json:"inspectedAt"`
}

func (SiteInspectLog) TableName() string { return "t72_rs_inspects" }

type VendorDeduction struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	SiteID           uint       `gorm:"index" json:"siteId"`
	PeriodMonth      string     `gorm:"size:7;index" json:"periodMonth"`
	BaseFeeYuan      float64    `json:"baseFeeYuan"`
	FailCount        int        `json:"failCount"`
	DeductYuan       float64    `json:"deductYuan"`
	PayableYuan      float64    `json:"payableYuan"`
	Calculator       string     `gorm:"size:64" json:"calculator"`
	CalculatorUserID uint       `gorm:"index" json:"calculatorUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `gorm:"index" json:"reviewerUserId"`
	Status           string     `gorm:"size:24;index" json:"status"`
	SettledAt        *time.Time `json:"settledAt"`
}

func (VendorDeduction) TableName() string { return "t72_rs_deductions" }

type SiteResumeOrder struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SiteID          uint       `gorm:"index" json:"siteId"`
	OrderNo         string     `gorm:"size:64;index" json:"orderNo"`
	RepairDesc      string     `gorm:"type:text" json:"repairDesc"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (SiteResumeOrder) TableName() string { return "t72_rs_resumes" }
