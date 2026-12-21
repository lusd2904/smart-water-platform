package biosolids

import (
	"swplatform/internal/model"
	"time"
)

type KilnUnit struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	KilnCode   string     `gorm:"size:64;index" json:"kilnCode"`
	KilnName   string     `gorm:"size:128" json:"kilnName"`
	DryCapTPD  float64    `json:"dryCapTpd"`
	Status     string     `gorm:"size:32;index" json:"status"`
	LockedAt   *time.Time `json:"lockedAt"`
	LockReason string     `gorm:"type:text" json:"lockReason"`
}

func (KilnUnit) TableName() string { return "t68_bs_kilns" }

type FlueLog struct {
	model.Base
	PlantID      uint      `gorm:"index" json:"plantId"`
	KilnID       uint      `gorm:"index" json:"kilnId"`
	LogNo        string    `gorm:"size:64;index" json:"logNo"`
	PmMgNm3      float64   `json:"pmMgNm3"`
	So2MgNm3     float64   `json:"so2MgNm3"`
	NoxMgNm3     float64   `json:"noxMgNm3"`
	HclMgNm3     float64   `json:"hclMgNm3"`
	FurnaceTempC float64   `json:"furnaceTempC"`
	Passed       bool      `gorm:"index" json:"passed"`
	FailReason   string    `gorm:"type:text" json:"failReason"`
	Tester       string    `gorm:"size:64" json:"tester"`
	MonitoredAt  time.Time `gorm:"index" json:"monitoredAt"`
}

func (FlueLog) TableName() string { return "t68_bs_flue_logs" }

type AshBatch struct {
	model.Base
	PlantID     uint       `gorm:"index" json:"plantId"`
	KilnID      uint       `gorm:"index" json:"kilnId"`
	BatchNo     string     `gorm:"size:64;index" json:"batchNo"`
	AshType     string     `gorm:"size:16;index" json:"ashType"`
	MassTon     float64    `json:"massTon"`
	LeachPassed bool       `json:"leachPassed"`
	DisposalWay string     `gorm:"size:24" json:"disposalWay"`
	Operator    string     `gorm:"size:64" json:"operator"`
	Verifier    string     `gorm:"size:64" json:"verifier"`
	Status      string     `gorm:"size:16;index" json:"status"`
	VerifiedAt  *time.Time `json:"verifiedAt"`
}

func (AshBatch) TableName() string { return "t68_bs_ash_batches" }

type UnlockAudit struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	KilnID      uint      `gorm:"index" json:"kilnId"`
	AuditNo     string    `gorm:"size:64;index" json:"auditNo"`
	RectifyNote string    `gorm:"type:text" json:"rectifyNote"`
	Approver    string    `gorm:"size:64" json:"approver"`
	ApprovedAt  time.Time `json:"approvedAt"`
}

func (UnlockAudit) TableName() string { return "t68_bs_unlock_audits" }
