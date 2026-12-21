package directdrink

import (
	"time"

	"swplatform/internal/model"
)

type DrinkStation struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	StationCode    string     `gorm:"size:48;index" json:"stationCode"`
	StationName    string     `gorm:"size:128" json:"stationName"`
	CommunityName  string     `gorm:"size:128" json:"communityName"`
	DeltaPBar      float64    `json:"deltaPBar"`
	LastFilterDate *time.Time `json:"lastFilterDate"`
	Status         string     `gorm:"size:32;index" json:"status"`
	LockedAt       *time.Time `json:"lockedAt"`
	LockReason     string     `gorm:"type:text" json:"lockReason"`
}

func (DrinkStation) TableName() string { return "t67_dd_stations" }

type QualityTest struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	StationID     uint      `gorm:"index" json:"stationId"`
	TestNo        string    `gorm:"size:64;index" json:"testNo"`
	TurbidityNTU  float64   `json:"turbidityNtu"`
	BacteriaCFU   float64   `json:"bacteriaCfu"`
	TotalColiform float64   `json:"totalColiform"`
	PH            float64   `json:"ph"`
	OxygenMgL     float64   `json:"oxygenMgL"`
	Tester        string    `gorm:"size:64" json:"tester"`
	Passed        bool      `gorm:"index" json:"passed"`
	FailReason    string    `gorm:"type:text" json:"failReason"`
	TestedAt      time.Time `json:"testedAt"`
}

func (QualityTest) TableName() string { return "t67_dd_quality_tests" }

type FilterChange struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	StationID      uint      `gorm:"index" json:"stationId"`
	ChangeNo       string    `gorm:"size:64;index" json:"changeNo"`
	FilterModel    string    `gorm:"size:128" json:"filterModel"`
	HealthPermitNo string    `gorm:"size:128;index" json:"healthPermitNo"`
	Operator       string    `gorm:"size:64" json:"operator"`
	ChangedAt      time.Time `json:"changedAt"`
}

func (FilterChange) TableName() string { return "t67_dd_filter_changes" }

type WaterCard struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	StationID   uint    `gorm:"index" json:"stationId"`
	CardNo      string  `gorm:"size:64;index" json:"cardNo"`
	HolderName  string  `gorm:"size:64" json:"holderName"`
	BalanceYuan float64 `json:"balanceYuan"`
	Status      string  `gorm:"size:24;index" json:"status"`
}

func (WaterCard) TableName() string { return "t67_dd_water_cards" }
