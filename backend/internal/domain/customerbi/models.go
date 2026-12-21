// Package customerbi 提供重点用水户综合服务业务。
package customerbi

import (
	"swplatform/internal/model"
	"time"
)

type Quota struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	CustomerCode  string  `gorm:"size:64;index" json:"customerCode"`
	CustomerName  string  `gorm:"size:128" json:"customerName"`
	Industry      string  `gorm:"size:64" json:"industry"`
	Period        string  `gorm:"size:32" json:"period"`
	PlanVolumeM3  float64 `json:"planVolumeM3"`
	BasePrice     float64 `json:"basePrice"`
	SupplyPromise string  `gorm:"type:text" json:"supplyPromise"`
	Status        string  `gorm:"size:16" json:"status"`
}

func (Quota) TableName() string { return "t63_kc_quotas" }

type SurchargeBill struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	QuotaID        uint       `gorm:"index" json:"quotaId"`
	BillNo         string     `gorm:"size:64;uniqueIndex" json:"billNo"`
	CustomerName   string     `gorm:"size:128" json:"customerName"`
	Period         string     `gorm:"size:32" json:"period"`
	PlanVolumeM3   float64    `json:"planVolumeM3"`
	ActualVolumeM3 float64    `json:"actualVolumeM3"`
	OverVolumeM3   float64    `json:"overVolumeM3"`
	OverRatePct    float64    `json:"overRatePct"`
	BasePrice      float64    `json:"basePrice"`
	Tier1Fee       float64    `json:"tier1Fee"`
	Tier2Fee       float64    `json:"tier2Fee"`
	Tier3Fee       float64    `json:"tier3Fee"`
	TotalSurcharge float64    `json:"totalSurcharge"`
	Calculator     string     `gorm:"size:64" json:"calculator"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	Status         string     `gorm:"size:16" json:"status"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
}

func (SurchargeBill) TableName() string { return "t63_kc_surcharges" }

type BalanceTest struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	CustomerCode   string    `gorm:"size:64;index" json:"customerCode"`
	CustomerName   string    `gorm:"size:128" json:"customerName"`
	AgencyName     string    `gorm:"size:128" json:"agencyName"`
	CertNo         string    `gorm:"size:64" json:"certNo"`
	TestedAt       time.Time `json:"testedAt"`
	ReuseRatePct   float64   `json:"reuseRatePct"`
	LeakageRatePct float64   `json:"leakageRatePct"`
	FirstReviewer  string    `gorm:"size:64" json:"firstReviewer"`
	SecondReviewer string    `gorm:"size:64" json:"secondReviewer"`
	Status         string    `gorm:"size:16" json:"status"`
}

func (BalanceTest) TableName() string { return "t63_kc_balance_tests" }

type SavingCert struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	CustomerCode  string     `gorm:"size:64;index" json:"customerCode"`
	CustomerName  string     `gorm:"size:128" json:"customerName"`
	CertNo        string     `gorm:"size:64;uniqueIndex" json:"certNo"`
	BalanceTestID uint       `gorm:"index" json:"balanceTestId"`
	Grade         string     `gorm:"size:16" json:"grade"`
	ValidUntil    time.Time  `json:"validUntil"`
	Issuer        string     `gorm:"size:128" json:"issuer"`
	Status        string     `gorm:"size:16" json:"status"`
	IssuedAt      *time.Time `json:"issuedAt"`
}

func (SavingCert) TableName() string { return "t63_kc_saving_certs" }
