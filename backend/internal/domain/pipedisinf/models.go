package pipedisinf

import (
	"time"

	"swplatform/internal/model"
)

// PipeSection 待并网新建/大修供水主干管段台账（GB 50268 试压消毒与并网管控对象）。
type PipeSection struct {
	model.Base
	SectionCode    string     `gorm:"size:64;uniqueIndex" json:"sectionCode"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	RoadName       string     `gorm:"size:128;index" json:"roadName"`
	DNMm           int        `json:"dnMm"`
	LengthM        float64    `json:"lengthM"`
	WorkMpa        float64    `json:"workMpa"`
	Status         string     `gorm:"size:24;index" json:"status"`
	LastTestFailID uint       `json:"lastTestFailId"`
	LastTestFailAt *time.Time `json:"lastTestFailAt"`
	LastLabFailID  uint       `json:"lastLabFailId"`
	LastLabFailAt  *time.Time `json:"lastLabFailAt"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
}

func (PipeSection) TableName() string { return "t86_pd_sections" }

// PressureDisinf 水压试验与高氯消毒浸泡记录。
type PressureDisinf struct {
	model.Base
	TestNo          string     `gorm:"size:64;uniqueIndex" json:"testNo"`
	SectionID       uint       `gorm:"index" json:"sectionId"`
	PlantID         uint       `gorm:"index" json:"plantId"`
	TestMpa         float64    `json:"testMpa"`
	DropMpa         float64    `json:"dropMpa"`
	SoakHours       float64    `json:"soakHours"`
	ChlorineMgL     float64    `json:"chlorineMgL"`
	Passed          bool       `gorm:"index" json:"passed"`
	TestedAt        *time.Time `gorm:"index" json:"testedAt"`
	Inspector       string     `gorm:"size:64" json:"inspector"`
	InspectorUserID uint       `gorm:"index" json:"inspectorUserId"`
	Remark          string     `gorm:"size:255" json:"remark"`
}

func (PressureDisinf) TableName() string { return "t86_pd_tests" }

// FlushLabSample 冲洗后末梢水质化验单（并网前须满足连续两次化验全部合格）。
type FlushLabSample struct {
	model.Base
	SampleNo         string     `gorm:"size:64;uniqueIndex" json:"sampleNo"`
	SectionID        uint       `gorm:"index" json:"sectionId"`
	PlantID          uint       `gorm:"index" json:"plantId"`
	TurbidityNtu     float64    `json:"turbidityNtu"`
	ResidualClMgL    float64    `json:"residualClMgL"`
	ColiformDetected bool       `gorm:"index" json:"coliformDetected"`
	Passed           bool       `gorm:"index" json:"passed"`
	SampledAt        *time.Time `gorm:"index" json:"sampledAt"`
	Analyst          string     `gorm:"size:64" json:"analyst"`
	AnalystUserID    uint       `gorm:"index" json:"analystUserId"`
	Remark           string     `gorm:"size:255" json:"remark"`
}

func (FlushLabSample) TableName() string { return "t86_pd_samples" }

// TieInPermit 供水管段并网通水三方异人双签许可单。
type TieInPermit struct {
	model.Base
	PermitNo       string     `gorm:"size:64;uniqueIndex" json:"permitNo"`
	SectionID      uint       `gorm:"index" json:"sectionId"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	TieInNote      string     `gorm:"size:500" json:"tieInNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	RejectReason   string     `gorm:"size:255" json:"rejectReason"`
}

func (TieInPermit) TableName() string { return "t86_pd_permits" }
