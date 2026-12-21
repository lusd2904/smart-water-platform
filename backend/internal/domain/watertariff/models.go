package watertariff

import (
	"swplatform/internal/model"
	"time"
)

type CostAudit struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	AuditNo           string     `gorm:"size:64;index" json:"auditNo"`
	PeriodYear        int        `json:"periodYear"`
	PermittedCostWan  float64    `json:"permittedCostWan"`
	EffectiveAssetWan float64    `json:"effectiveAssetWan"`
	ReturnRatePct     float64    `json:"returnRatePct"`
	PermittedRevWan   float64    `json:"permittedRevWan"`
	Preparer          string     `gorm:"size:64" json:"preparer"`
	Reviewer          string     `gorm:"size:64" json:"reviewer"`
	Status            string     `gorm:"size:16;index" json:"status"`
	ReviewedAt        *time.Time `json:"reviewedAt"`
}

func (CostAudit) TableName() string { return "t68_wt_cost_audits" }

type TariffPlan struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	AuditID           uint       `gorm:"index" json:"auditId"`
	PlanNo            string     `gorm:"size:64;index" json:"planNo"`
	CustomerClass     string     `gorm:"size:24;index" json:"customerClass"`
	CurrentPriceYuan  float64    `json:"currentPriceYuan"`
	ProposedPriceYuan float64    `json:"proposedPriceYuan"`
	Applicant         string     `gorm:"size:64" json:"applicant"`
	Approver          string     `gorm:"size:64" json:"approver"`
	Status            string     `gorm:"size:16;index" json:"status"`
	ApprovedAt        *time.Time `json:"approvedAt"`
}

func (TariffPlan) TableName() string { return "t68_wt_tariff_plans" }

type HearingRecord struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	PlanID        uint      `gorm:"index" json:"planId"`
	HearingNo     string    `gorm:"size:64;index" json:"hearingNo"`
	Venue         string    `gorm:"size:128" json:"venue"`
	AttendeeCount int       `json:"attendeeCount"`
	Summary       string    `gorm:"type:text" json:"summary"`
	HeldAt        time.Time `json:"heldAt"`
}

func (HearingRecord) TableName() string { return "t68_wt_hearing_records" }

type SubsidyClaim struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	ClaimNo     string     `gorm:"size:64;index" json:"claimNo"`
	PolicyBasis string     `gorm:"type:text" json:"policyBasis"`
	AmountWan   float64    `json:"amountWan"`
	Applicant   string     `gorm:"size:64" json:"applicant"`
	Approver    string     `gorm:"size:64" json:"approver"`
	Status      string     `gorm:"size:16;index" json:"status"`
	DisbursedAt *time.Time `json:"disbursedAt"`
}

func (SubsidyClaim) TableName() string { return "t68_wt_subsidy_claims" }
