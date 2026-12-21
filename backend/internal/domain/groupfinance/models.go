package groupfinance

import (
	"swplatform/internal/model"
	"time"
)

type CapInstrument struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	InstrumentNo   string  `gorm:"size:64" json:"instrumentNo"`
	Name           string  `gorm:"size:128" json:"name"`
	InstrumentType string  `gorm:"size:32" json:"instrumentType"`
	TotalAmountWan float64 `json:"totalAmountWan"`
	UsedAmountWan  float64 `json:"usedAmountWan"`
	CouponRatePct  float64 `json:"couponRatePct"`
	Status         string  `gorm:"size:32;index" json:"status"`
}

func (CapInstrument) TableName() string { return "t66_cf_instruments" }

type Drawdown struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	InstrumentID    uint       `gorm:"index" json:"instrumentId"`
	DrawdownNo      string     `gorm:"size:64" json:"drawdownNo"`
	PurposeType     string     `gorm:"size:32" json:"purposeType"`
	AmountWan       float64    `json:"amountWan"`
	AuditDocNo      string     `gorm:"size:64" json:"auditDocNo"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func (Drawdown) TableName() string { return "t66_cf_drawdowns" }

type Repayment struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	InstrumentID uint       `gorm:"index" json:"instrumentId"`
	RepayNo      string     `gorm:"size:64" json:"repayNo"`
	DueDate      time.Time  `json:"dueDate"`
	PrincipalWan float64    `json:"principalWan"`
	InterestWan  float64    `json:"interestWan"`
	TotalWan     float64    `json:"totalWan"`
	Payer        string     `gorm:"size:64" json:"payer"`
	Status       string     `gorm:"size:32;index" json:"status"`
	PaidAt       *time.Time `json:"paidAt"`
}

func (Repayment) TableName() string { return "t66_cf_repayments" }

type DscrTest struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	InstrumentID   uint      `gorm:"index" json:"instrumentId"`
	TestNo         string    `gorm:"size:64" json:"testNo"`
	ScenarioName   string    `gorm:"size:128" json:"scenarioName"`
	EbitdaWan      float64   `json:"ebitdaWan"`
	DebtServiceWan float64   `json:"debtServiceWan"`
	DscrRatio      float64   `json:"dscrRatio"`
	RiskLevel      string    `gorm:"size:32;index" json:"riskLevel"`
	TestedAt       time.Time `json:"testedAt"`
}

func (DscrTest) TableName() string { return "t66_cf_dscr_tests" }
