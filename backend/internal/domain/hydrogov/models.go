package hydrogov

import "swplatform/internal/model"

type FourDisorder struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	Code         string  `gorm:"size:48;uniqueIndex" json:"code"`
	Site         string  `gorm:"size:128" json:"site"`
	Source       string  `gorm:"size:32" json:"source"`
	AIChangeArea float64 `json:"aiChangeArea"`
	AIConfidence float64 `json:"aiConfidence"`
	BeforeImage  string  `gorm:"type:text" json:"beforeImage"`
	AfterImage   string  `gorm:"type:text" json:"afterImage"`
	Checked      bool    `json:"checked"`
	RecheckNote  string  `gorm:"type:text" json:"recheckNote"`
	Status       string  `gorm:"size:24;index" json:"status"`
}

func (FourDisorder) TableName() string { return "t61_hg_four_disorders" }

type CanalBalance struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	Code        string  `gorm:"size:48;uniqueIndex" json:"code"`
	Period      string  `gorm:"size:10;index" json:"period"`
	MainFlow    float64 `json:"mainFlow"`
	BranchFlow  float64 `json:"branchFlow"`
	LateralFlow float64 `json:"lateralFlow"`
	FarmFlow    float64 `json:"farmFlow"`
	Topology    string  `gorm:"type:text" json:"topology"`

	ErrorPct        float64 `json:"errorPct"`
	BranchErrorPct  float64 `json:"branchErrorPct"`
	LateralErrorPct float64 `json:"lateralErrorPct"`
	FarmErrorPct    float64 `json:"farmErrorPct"`
	BaselineWater   float64 `json:"baselineWater"`
	RewardRate      float64 `json:"rewardRate"`
	SavedWater      float64 `json:"savedWater"`
	RewardYuan      float64 `json:"rewardYuan"`
	Status          string  `gorm:"size:24;index" json:"status"`
}

func (CanalBalance) TableName() string { return "t61_hg_canal_balances" }

type SoilProject struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	Code          string  `gorm:"size:48;uniqueIndex" json:"code"`
	Name          string  `gorm:"size:128" json:"name"`
	PermitArea    float64 `json:"permitArea"`
	DisturbedArea float64 `json:"disturbedArea"`
	SpoilChecked  bool    `json:"spoilChecked"`
	Acceptance    string  `gorm:"type:text" json:"acceptance"`
	Status        string  `gorm:"size:24;index" json:"status"`
}

func (SoilProject) TableName() string { return "t61_hg_soil_projects" }

type EcoHealth struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Period    string  `gorm:"size:10;index" json:"period"`
	Water     float64 `json:"water"`
	Quality   float64 `json:"quality"`
	Biology   float64 `json:"biology"`
	Bankline  float64 `json:"bankline"`
	Score     float64 `json:"score"`
	Action    string  `gorm:"size:32" json:"action"`
	LinkOrder string  `gorm:"size:64" json:"linkOrder"`
}

func (EcoHealth) TableName() string { return "t61_hg_eco_health" }

type DispatchOrder struct {
	model.Base
	PlantID      uint    `gorm:"index" json:"plantId"`
	PlanName     string  `gorm:"size:128" json:"planName"`
	Version      string  `gorm:"size:32" json:"version"`
	ModelResult  string  `gorm:"type:text" json:"modelResult"`
	Issued       bool    `json:"issued"`
	Frozen       bool    `json:"frozen"`
	Issuer       string  `gorm:"size:64" json:"issuer"`
	Reviewer     string  `gorm:"size:64" json:"reviewer"`
	Receipt      string  `gorm:"type:text" json:"receipt"`
	ReviewNote   string  `gorm:"type:text" json:"reviewNote"`
	ForecastFlow float64 `json:"forecastFlow"`
	ActualFlow   float64 `json:"actualFlow"`
	ErrorPct     float64 `json:"errorPct"`
}

func (DispatchOrder) TableName() string { return "t61_hg_dispatch_orders" }

type VillageSubsidy struct {
	model.Base
	PlantID         uint    `gorm:"index" json:"plantId"`
	Village         string  `gorm:"size:128;index" json:"village"`
	Period          string  `gorm:"size:10" json:"period"`
	ExpectedSamples int     `json:"expectedSamples"`
	OnlineSamples   int     `json:"onlineSamples"`
	AssetOwner      string  `gorm:"size:128" json:"assetOwner"`
	AssetEvidence   string  `gorm:"type:text" json:"assetEvidence"`
	OnlineRate      float64 `json:"onlineRate"`
	AssetVerified   bool    `json:"assetVerified"`
	AmountYuan      float64 `json:"amountYuan"`
	Status          string  `gorm:"size:24;index" json:"status"`
}

func (VillageSubsidy) TableName() string { return "t61_hg_village_subsidies" }
