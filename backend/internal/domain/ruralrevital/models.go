package ruralrevital

import (
	"swplatform/internal/model"
	"time"
)

type GridSteward struct {
	model.Base
	PlantID       uint    `gorm:"index" json:"plantId"`
	StewardCode   string  `gorm:"size:64;index" json:"stewardCode"`
	StewardName   string  `gorm:"size:64" json:"stewardName"`
	VillageName   string  `gorm:"size:96" json:"villageName"`
	AnnualFundWan float64 `json:"annualFundWan"`
	UsedFundWan   float64 `json:"usedFundWan"`
	AssessStatus  string  `gorm:"size:16;index" json:"assessStatus"`
}

func (GridSteward) TableName() string { return "t67_rm_grid_stewards" }

type FeeCollect struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	StewardID      uint    `gorm:"index" json:"stewardId"`
	Period         string  `gorm:"size:16;index" json:"period"`
	DueYuan        float64 `json:"dueYuan"`
	CollectedYuan  float64 `json:"collectedYuan"`
	CollectRatePct float64 `json:"collectRatePct"`
	TargetMet      bool    `json:"targetMet"`
}

func (FeeCollect) TableName() string { return "t67_rm_fee_collects" }

type FundGrant struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	StewardID   uint       `gorm:"index" json:"stewardId"`
	GrantNo     string     `gorm:"size:64;index" json:"grantNo"`
	AcceptDocNo string     `gorm:"size:64" json:"acceptDocNo"`
	AuditedWan  float64    `json:"auditedWan"`
	Applicant   string     `gorm:"size:64" json:"applicant"`
	Approver    string     `gorm:"size:64" json:"approver"`
	Status      string     `gorm:"size:16;index" json:"status"`
	DisbursedAt *time.Time `json:"disbursedAt"`
}

func (FundGrant) TableName() string { return "t67_rm_fund_grants" }

type QualityAudit struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	StewardID     uint      `gorm:"index" json:"stewardId"`
	AuditNo       string    `gorm:"size:64;index" json:"auditNo"`
	ResidualClMgL float64   `json:"residualClMgL"`
	TurbidityNTU  float64   `json:"turbidityNTU"`
	Passed        bool      `json:"passed"`
	AuditedAt     time.Time `json:"auditedAt"`
}

func (QualityAudit) TableName() string { return "t67_rm_quality_audits" }
