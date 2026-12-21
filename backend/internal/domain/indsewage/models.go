package indsewage

import (
	"time"

	"swplatform/internal/model"
)

type IndEnterprise struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	EntCode      string  `gorm:"size:48" json:"entCode"`
	EntName      string  `gorm:"size:128" json:"entName"`
	IndustryType string  `gorm:"size:64" json:"industryType"`
	PermitNo     string  `gorm:"size:64" json:"permitNo"`
	CodLimit     float64 `json:"codLimit"`
	Nh3nLimit    float64 `json:"nh3nLimit"`
	TpLimit      float64 `json:"tpLimit"`
	Status       string  `gorm:"size:24" json:"status"`
}

func (IndEnterprise) TableName() string { return "t71_is_enterprises" }

type DischargeMonitor struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	EnterpriseID     uint       `gorm:"index" json:"enterpriseId"`
	MonitorNo        string     `gorm:"size:48" json:"monitorNo"`
	CodVal           float64    `json:"codVal"`
	Nh3nVal          float64    `json:"nh3nVal"`
	TpVal            float64    `json:"tpVal"`
	FlowM3           float64    `json:"flowM3"`
	ExceedRatio      float64    `json:"exceedRatio"`
	SurchargeYuan    float64    `json:"surchargeYuan"`
	RedLineTriggered bool       `json:"redLineTriggered"`
	Passed           bool       `json:"passed"`
	Analyst          string     `gorm:"size:64" json:"analyst"`
	AnalystUserID    uint       `json:"analystUserId"`
	SampledAt        *time.Time `json:"sampledAt"`
}

func (DischargeMonitor) TableName() string { return "t71_is_monitors" }

type SurchargeBill struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	EnterpriseID     uint       `gorm:"index" json:"enterpriseId"`
	MonitorID        uint       `gorm:"index" json:"monitorId"`
	BillNo           string     `gorm:"size:48" json:"billNo"`
	AmountYuan       float64    `json:"amountYuan"`
	Calculator       string     `gorm:"size:64" json:"calculator"`
	CalculatorUserID uint       `json:"calculatorUserId"`
	Settler          string     `gorm:"size:64" json:"settler"`
	SettlerUserID    uint       `json:"settlerUserId"`
	Status           string     `gorm:"size:16" json:"status"`
	SettledAt        *time.Time `json:"settledAt"`
}

func (SurchargeBill) TableName() string { return "t71_is_bills" }

type ValveControlOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	EnterpriseID   uint       `gorm:"index" json:"enterpriseId"`
	OrderNo        string     `gorm:"size:48" json:"orderNo"`
	ActionType     string     `gorm:"size:16" json:"actionType"`
	Reason         string     `gorm:"size:255" json:"reason"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:16" json:"status"`
	ExecutedAt     *time.Time `json:"executedAt"`
}

func (ValveControlOrder) TableName() string { return "t71_is_valve_orders" }
