package occhealth

import (
	"swplatform/internal/model"
	"time"
)

type HazardPost struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PostCode       string     `gorm:"size:64;index" json:"postCode"`
	PostName       string     `gorm:"size:128" json:"postName"`
	HazardFactor   string     `gorm:"size:32;index" json:"hazardFactor"`
	LimitVal       float64    `json:"limitVal"`
	Unit           string     `gorm:"size:24" json:"unit"`
	Status         string     `gorm:"size:24;index" json:"status"`
	LastExceedAt   *time.Time `json:"lastExceedAt"`
	Unlocker       string     `gorm:"size:64" json:"unlocker"`
	UnlockerUserID uint       `json:"unlockerUserId"`
	UnlockedAt     *time.Time `json:"unlockedAt"`
}

func (HazardPost) TableName() string { return "t73_oh_hazard_posts" }

type EnvMonitor struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	PostID        uint       `gorm:"index" json:"postId"`
	MonitorNo     string     `gorm:"size:64;index" json:"monitorNo"`
	MeasuredVal   float64    `json:"measuredVal"`
	Passed        bool       `gorm:"index" json:"passed"`
	SampledAt     *time.Time `json:"sampledAt"`
	Monitor       string     `gorm:"size:64" json:"monitor"`
	MonitorUserID uint       `json:"monitorUserId"`
}

func (EnvMonitor) TableName() string { return "t73_oh_env_monitors" }

type MedicalExam struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	PostID          uint       `gorm:"index" json:"postId"`
	ExamNo          string     `gorm:"size:64;index" json:"examNo"`
	EmployeeName    string     `gorm:"size:64;index" json:"employeeName"`
	EmployeeCode    string     `gorm:"size:64;index" json:"employeeCode"`
	ExamType        string     `gorm:"size:24" json:"examType"`
	Conclusion      string     `gorm:"size:24;index" json:"conclusion"`
	Qualification   string     `gorm:"size:24;index" json:"qualification"`
	ExaminedAt      *time.Time `json:"examinedAt"`
	Registrar       string     `gorm:"size:64" json:"registrar"`
	RegistrarUserID uint       `json:"registrarUserId"`
	Unlocker        string     `gorm:"size:64" json:"unlocker"`
	UnlockerUserID  uint       `json:"unlockerUserId"`
	UnlockedAt      *time.Time `json:"unlockedAt"`
}

func (MedicalExam) TableName() string { return "t73_oh_medical_exams" }

type PPEIssue struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	EquipmentCode string     `gorm:"size:64;index" json:"equipmentCode"`
	EquipmentName string     `gorm:"size:64" json:"equipmentName"`
	StockQty      int        `json:"stockQty"`
	ExpiryDate    *time.Time `json:"expiryDate"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (PPEIssue) TableName() string { return "t73_oh_ppe_issues" }

type PPEIssueLog struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	PPEIssueID   uint       `gorm:"index" json:"ppeIssueId"`
	IssueNo      string     `gorm:"size:64;index" json:"issueNo"`
	EmployeeName string     `gorm:"size:64" json:"employeeName"`
	Qty          int        `json:"qty"`
	IssuedAt     *time.Time `json:"issuedAt"`
	Issuer       string     `gorm:"size:64" json:"issuer"`
	IssuerUserID uint       `json:"issuerUserId"`
}

func (PPEIssueLog) TableName() string { return "t73_oh_ppe_issue_logs" }
