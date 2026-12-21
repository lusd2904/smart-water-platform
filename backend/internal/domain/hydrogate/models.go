package hydrogate

import (
	"swplatform/internal/model"
	"time"
)

type GateAsset struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	GateCode     string  `gorm:"size:64;index" json:"gateCode"`
	GateName     string  `gorm:"size:128" json:"gateName"`
	WidthM       float64 `json:"widthM"`
	MaxOpenM     float64 `json:"maxOpenM"`
	CurrentOpenM float64 `json:"currentOpenM"`
	ControlMode  string  `gorm:"size:16" json:"controlMode"`
	Status       string  `gorm:"size:16;index" json:"status"`
}

func (GateAsset) TableName() string { return "t65_hg_gates" }

type GateOrder struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	GateID      uint       `gorm:"index" json:"gateId"`
	OrderNo     string     `gorm:"size:64;index" json:"orderNo"`
	TargetOpenM float64    `json:"targetOpenM"`
	DeltaOpenM  float64    `json:"deltaOpenM"`
	Reason      string     `gorm:"type:text" json:"reason"`
	Issuer      string     `gorm:"size:64" json:"issuer"`
	Reviewer    string     `gorm:"size:64" json:"reviewer"`
	Status      string     `gorm:"size:16;index" json:"status"`
	ExecutedAt  *time.Time `json:"executedAt"`
}

func (GateOrder) TableName() string { return "t65_hg_orders" }

type FlowCalc struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	GateID         uint      `gorm:"index" json:"gateId"`
	CalcNo         string    `gorm:"size:64;index" json:"calcNo"`
	OpenM          float64   `json:"openM"`
	HeadDiffM      float64   `json:"headDiffM"`
	DischargeCoeff float64   `json:"dischargeCoeff"`
	CalcFlowM3S    float64   `json:"calcFlowM3S"`
	CalcAt         time.Time `json:"calcAt"`
}

func (FlowCalc) TableName() string { return "t65_hg_flow_calcs" }

type GatePatrol struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	GateID      uint       `gorm:"index" json:"gateId"`
	PatrolNo    string     `gorm:"size:64;index" json:"patrolNo"`
	DefectLevel string     `gorm:"size:16;index" json:"defectLevel"`
	Description string     `gorm:"type:text" json:"description"`
	Inspector   string     `gorm:"size:64" json:"inspector"`
	Status      string     `gorm:"size:16;index" json:"status"`
	PatrolledAt time.Time  `json:"patrolledAt"`
	ClosedAt    *time.Time `json:"closedAt"`
}

func (GatePatrol) TableName() string { return "t65_hg_patrols" }
