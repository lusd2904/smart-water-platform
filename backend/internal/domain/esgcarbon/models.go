package esgcarbon

import (
	"swplatform/internal/model"
	"time"
)

type EmissionFactor struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	FactorCode  string  `gorm:"size:64" json:"factorCode"`
	Name        string  `gorm:"size:128" json:"name"`
	Scope       string  `gorm:"size:24" json:"scope"`
	Unit        string  `gorm:"size:48" json:"unit"`
	ValueKgCO2e float64 `json:"valueKgCO2e"`
	SourceDoc   string  `gorm:"type:text" json:"sourceDoc"`
	Status      string  `gorm:"size:24" json:"status"`
}

func (EmissionFactor) TableName() string { return "t65_ec_factors" }

type CarbonInventory struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	ReportYear  int       `gorm:"index" json:"reportYear"`
	BatchNo     string    `gorm:"size:64" json:"batchNo"`
	CH4Ton      float64   `json:"ch4Ton"`
	N2OTon      float64   `json:"n2oTon"`
	Scope1TCO2e float64   `json:"scope1TCO2e"`
	Scope2TCO2e float64   `json:"scope2TCO2e"`
	Scope3TCO2e float64   `json:"scope3TCO2e"`
	TotalTCO2e  float64   `json:"totalTCO2e"`
	Compiler    string    `gorm:"size:96" json:"compiler"`
	RecordedAt  time.Time `json:"recordedAt"`
}

func (CarbonInventory) TableName() string { return "t65_ec_inventories" }

type OffsetVoucher struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	ReportYear  int        `gorm:"index" json:"reportYear"`
	VoucherNo   string     `gorm:"size:64;uniqueIndex" json:"voucherNo"`
	VoucherType string     `gorm:"size:24" json:"voucherType"`
	OffsetTCO2e float64    `json:"offsetTCO2e"`
	RegistryOrg string     `gorm:"size:128" json:"registryOrg"`
	Status      string     `gorm:"size:24;index" json:"status"`
	RetiredBy   string     `gorm:"size:96" json:"retiredBy"`
	RetiredAt   *time.Time `json:"retiredAt"`
}

func (OffsetVoucher) TableName() string { return "t65_ec_vouchers" }

type ReportLock struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	ReportYear  int        `gorm:"index" json:"reportYear"`
	ReportNo    string     `gorm:"size:64" json:"reportNo"`
	GrossTCO2e  float64    `json:"grossTCO2e"`
	OffsetTCO2e float64    `json:"offsetTCO2e"`
	NetTCO2e    float64    `json:"netTCO2e"`
	VerifierOrg string     `gorm:"size:128" json:"verifierOrg"`
	CertNo      string     `gorm:"size:96" json:"certNo"`
	Compiler    string     `gorm:"size:96" json:"compiler"`
	Approver    string     `gorm:"size:96" json:"approver"`
	Status      string     `gorm:"size:24;index" json:"status"`
	LockedAt    *time.Time `json:"lockedAt"`
}

func (ReportLock) TableName() string { return "t65_ec_report_locks" }
