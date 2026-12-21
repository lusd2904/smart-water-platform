package pipeasset

import "swplatform/internal/model"

// Contract 年度采购框架协议及已下单金额。
type Contract struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	Code       string  `gorm:"size:64;uniqueIndex" json:"code"`
	Supplier   string  `gorm:"size:128" json:"supplier"`
	Category   string  `gorm:"size:48" json:"category"`
	CapWan     float64 `json:"capWan"`
	OrderedWan float64 `json:"orderedWan"`
	StartDate  string  `gorm:"size:10" json:"startDate"`
	EndDate    string  `gorm:"size:10" json:"endDate"`
}

func (Contract) TableName() string { return "t62_pa_contracts" }

// PurchaseOrder 记录在框架额度内发起的采购订单。
type PurchaseOrder struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	ContractID uint    `gorm:"index" json:"contractId"`
	Code       string  `gorm:"size:64;uniqueIndex" json:"code"`
	AmountWan  float64 `json:"amountWan"`
	Supplier   string  `gorm:"size:128" json:"supplier"`
}

func (PurchaseOrder) TableName() string { return "t62_pa_orders" }

// Acceptance 记录涉水物资到货与卫生、质检凭证验收。
type Acceptance struct {
	model.Base
	PlantID       uint   `gorm:"index" json:"plantId"`
	Code          string `gorm:"size:64;uniqueIndex" json:"code"`
	Category      string `gorm:"size:32" json:"category"`
	Item          string `gorm:"size:128" json:"item"`
	WaterRelated  bool   `json:"waterRelated"`
	HygienePermit string `gorm:"size:96" json:"hygienePermit"`
	PermitExpiry  string `gorm:"size:10" json:"permitExpiry"`
	QualityReport string `gorm:"size:96" json:"qualityReport"`
	Passed        bool   `json:"passed"`
	Status        string `gorm:"size:24" json:"status"`
}

func (Acceptance) TableName() string { return "t62_pa_acceptances" }

// TraceItem 绑定单件物资码、批次、工程位置和供应质检信息。
type TraceItem struct {
	model.Base
	PlantID      uint   `gorm:"index" json:"plantId"`
	Code         string `gorm:"size:96;uniqueIndex" json:"code"`
	Batch        string `gorm:"size:96;index" json:"batch"`
	Supplier     string `gorm:"size:128" json:"supplier"`
	QualityBatch string `gorm:"size:96" json:"qualityBatch"`
	Project      string `gorm:"size:128" json:"project"`
	Segment      string `gorm:"size:128" json:"segment"`
	Community    string `gorm:"size:128" json:"community"`
	RecallStatus string `gorm:"size:24" json:"recallStatus"`
}

func (TraceItem) TableName() string { return "t62_pa_trace_items" }

// Recall 追踪批次缺陷召回和整改更换状态。
type Recall struct {
	model.Base
	PlantID       uint   `gorm:"index" json:"plantId"`
	Batch         string `gorm:"size:96;index" json:"batch"`
	Defect        string `gorm:"type:text" json:"defect"`
	Status        string `gorm:"size:24" json:"status"`
	LinkedCount   int    `json:"linkedCount"`
	ReplacedCount int    `json:"replacedCount"`
}

func (Recall) TableName() string { return "t62_pa_recalls" }

// Disposal 记录废旧水表、管材处置申请与独立审批。
type Disposal struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Assets    string  `gorm:"type:text" json:"assets"`
	Appraisal float64 `json:"appraisal"`
	Recycler  string  `gorm:"size:128" json:"recycler"`
	Applicant string  `gorm:"size:64" json:"applicant"`
	Approver  string  `gorm:"size:64" json:"approver"`
	Approved  bool    `json:"approved"`
	Status    string  `gorm:"size:24" json:"status"`
}

func (Disposal) TableName() string { return "t62_pa_disposals" }
