package stormsponge

import (
	"swplatform/internal/model"
	"time"
)

type SpongeProject struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ProjectNo        string     `gorm:"size:64;index" json:"projectNo"`
	ZoneName         string     `gorm:"size:128" json:"zoneName"`
	AreaHa           float64    `json:"areaHa"`
	TargetControlPct float64    `json:"targetControlPct"`
	Status           string     `gorm:"size:24;index" json:"status"`
	ArchivedAt       *time.Time `json:"archivedAt"`
}

func (SpongeProject) TableName() string { return "t66_sf_projects" }

type RunoffCheck struct {
	model.Base
	PlantID          uint      `gorm:"index" json:"plantId"`
	ProjectID        uint      `gorm:"index" json:"projectId"`
	CheckNo          string    `gorm:"size:64;index" json:"checkNo"`
	HardAreaHa       float64   `json:"hardAreaHa"`
	GreenAreaHa      float64   `json:"greenAreaHa"`
	HardCoeff        float64   `json:"hardCoeff"`
	GreenCoeff       float64   `json:"greenCoeff"`
	CompositeCoeff   float64   `json:"compositeCoeff"`
	ActualControlPct float64   `json:"actualControlPct"`
	Passed           bool      `gorm:"index" json:"passed"`
	CheckedAt        time.Time `json:"checkedAt"`
}

func (RunoffCheck) TableName() string { return "t66_sf_runoff_checks" }

type WaterlogPoint struct {
	model.Base
	PlantID      uint   `gorm:"index" json:"plantId"`
	PointCode    string `gorm:"size:64;index" json:"pointCode"`
	LocationName string `gorm:"size:160" json:"locationName"`
	RiskLevel    string `gorm:"size:16;index" json:"riskLevel"`
	Status       string `gorm:"size:24;index" json:"status"`
}

func (WaterlogPoint) TableName() string { return "t66_sf_waterlog_points" }

type RectifyPlan struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	PointID      uint       `gorm:"index" json:"pointId"`
	PlanNo       string     `gorm:"size:64;index" json:"planNo"`
	MeasureDesc  string     `gorm:"type:text" json:"measureDesc"`
	Owner        string     `gorm:"size:96" json:"owner"`
	Verifier     string     `gorm:"size:96" json:"verifier"`
	VerifyRainMM float64    `json:"verifyRainMM"`
	MaxDepthCM   float64    `json:"maxDepthCM"`
	Status       string     `gorm:"size:24;index" json:"status"`
	ClosedAt     *time.Time `json:"closedAt"`
}

func (RectifyPlan) TableName() string { return "t66_sf_rectify_plans" }
