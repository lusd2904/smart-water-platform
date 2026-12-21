package supplydeep

import "swplatform/internal/model"

// Source 保存水源预测浓度、许可总量和累计取水量。
type Source struct {
	Name       string  `json:"name"`
	Chloride   float64 `json:"chloride"`
	Ammonia    float64 `json:"ammonia"`
	Odor       float64 `json:"odor"`
	Quota      float64 `json:"quota"`
	Used       float64 `json:"used"`
	Allocation float64 `json:"allocation"`
}

// Link 描述供水拓扑边，关闭阀门后该边不可达。
type Link struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Valve string `json:"valve"`
}
type Customer struct {
	Node string `json:"node"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}
type RawWater struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Name      string  `json:"name" gorm:"size:96"`
	Sources   string  `json:"sources" gorm:"type:text"`
	Demand    float64 `json:"demand"`
	Allocated float64 `json:"allocated"`
	Status    string  `json:"status" gorm:"size:24"`
	Allocate  bool    `json:"allocate"`
}

func (RawWater) TableName() string { return "t61_sup_raw_water" }

type Residual struct {
	model.Base
	PlantID  uint    `gorm:"index" json:"plantId"`
	Site     string  `json:"site" gorm:"size:96"`
	Initial  float64 `json:"initial"`
	Decay    float64 `json:"decay"`
	Age      float64 `json:"age"`
	Residual float64 `json:"residual"`
	Status   string  `json:"status" gorm:"size:24"`
	Conclude bool    `json:"conclude"`
	Dispatch bool    `json:"dispatch"`
	Task     string  `json:"task" gorm:"size:128"`
}

func (Residual) TableName() string { return "t61_sup_residual" }

type Burst struct {
	model.Base
	PlantID   uint   `gorm:"index" json:"plantId"`
	Area      string `json:"area" gorm:"size:96"`
	Topology  string `json:"topology" gorm:"type:text"`
	Customers string `json:"customers" gorm:"type:text"`
	Roots     string `json:"roots" gorm:"type:text"`
	Closed    string `json:"closed" gorm:"type:text"`
	Broken    string `json:"broken" gorm:"size:96"`
	Valves    string `json:"valves" gorm:"type:text"`
	Critical  string `json:"critical" gorm:"type:text"`
	Reviewed  bool   `json:"reviewed"`
	Notified  bool   `json:"notified"`
}

func (Burst) TableName() string { return "t61_sup_burst" }

type DMA struct {
	model.Base
	PlantID   uint     `gorm:"index" json:"plantId"`
	Level     int      `json:"level"`
	Zone      string   `json:"zone" gorm:"size:96"`
	Input     *float64 `json:"input"`
	Billed    *float64 `json:"billed"`
	NightFlow *float64 `json:"nightFlow"`
	NightUse  *float64 `json:"nightUse"`
	Hours     *float64 `json:"hours"`
	NRW       *float64 `json:"nrw"`
	RBL       *float64 `json:"rbl"`
	Dispatch  bool     `json:"dispatch"`
	Task      string   `json:"task" gorm:"size:128"`
}

func (DMA) TableName() string { return "t61_sup_dma" }

type Dosing struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Process   string  `json:"process" gorm:"size:48"`
	Current   float64 `json:"current"`
	Turbidity float64 `json:"turbidity"`
	Ammonia   float64 `json:"ammonia"`
	HeadLoss  float64 `json:"headLoss"`
	Suggested float64 `json:"suggested"`
	Minimum   float64 `json:"minimum"`
	Maximum   float64 `json:"maximum"`
	Approved  bool    `json:"approved"`
}

func (Dosing) TableName() string { return "t61_sup_dosing" }

type Takeover struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	Site          string  `json:"site" gorm:"size:96"`
	Drawing       bool    `json:"drawing"`
	Quality       bool    `json:"quality"`
	Equipment     bool    `json:"equipment"`
	Agreement     bool    `json:"agreement"`
	Cost          float64 `json:"cost"`
	Years         float64 `json:"years"`
	Life          float64 `json:"life"`
	Fee           float64 `json:"fee"`
	PropertyShare float64 `json:"propertyShare"`
	Value         float64 `json:"value"`
	PropertyFee   float64 `json:"propertyFee"`
	UtilityFee    float64 `json:"utilityFee"`
	Transferred   bool    `json:"transferred"`
}

func (Takeover) TableName() string { return "t61_sup_takeover" }
