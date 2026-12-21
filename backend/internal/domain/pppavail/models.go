package pppavail

import (
	"swplatform/internal/model"
	"time"
)

// PppProjectCap 水务 PPP/特许经营项目可用性付费年度额度台账。
type PppProjectCap struct {
	model.Base
	PlantID           uint    `gorm:"index" json:"plantId"`
	ProjCode          string  `gorm:"size:64;uniqueIndex" json:"projCode"`
	SpvName           string  `gorm:"size:128" json:"spvName"`
	Year              int     `gorm:"index" json:"year"`
	AnnualCapYuan     float64 `json:"annualCapYuan"`
	PaidYuan          float64 `json:"paidYuan"`
	RemainingYuan     float64 `json:"remainingYuan"`
	MinPassScore      float64 `json:"minPassScore"`
	Status            string  `gorm:"size:24;index" json:"status"`
	LastRedEvalID     uint    `gorm:"index" json:"lastRedEvalId"`
	LastRedCreator    string  `gorm:"size:64" json:"lastRedCreator"`
	LastRedCreatorUID uint    `gorm:"column:last_red_creator_uid;index" json:"lastRedCreatorUid"`
	Creator           string  `gorm:"size:64" json:"creator"`
	CreatorUserID     uint    `gorm:"index" json:"creatorUserId"`
}

func (PppProjectCap) TableName() string { return "t85_pa_projects" }

// QuarterKpiEval 季度绩效考核与自动扣款评定单。
type QuarterKpiEval struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t85_pa_eval_ppq,priority:1" json:"plantId"`
	ProjID         uint       `gorm:"uniqueIndex:ux_t85_pa_eval_ppq,priority:2" json:"projId"`
	Quarter        string     `gorm:"size:16;uniqueIndex:ux_t85_pa_eval_ppq,priority:3" json:"quarter"`
	EvalNo         string     `gorm:"size:64;uniqueIndex" json:"evalNo"`
	BaseFeeYuan    float64    `json:"baseFeeYuan"`
	KpiScore       float64    `json:"kpiScore"`
	DeductYuan     float64    `json:"deductYuan"`
	PayableYuan    float64    `json:"payableYuan"`
	EvaluatedAt    *time.Time `json:"evaluatedAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
	Note           string     `gorm:"type:text" json:"note"`
}

func (QuarterKpiEval) TableName() string { return "t85_pa_evals" }

// RectifyAppeal 红牌违约整改验收与解红审批单。
type RectifyAppeal struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	RectifyNo      string     `gorm:"size:64;uniqueIndex" json:"rectifyNo"`
	ProjID         uint       `gorm:"index" json:"projId"`
	EvalID         uint       `gorm:"index" json:"evalId"`
	RectifyDesc    string     `gorm:"type:text" json:"rectifyDesc"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (RectifyAppeal) TableName() string { return "t85_pa_rectifies" }

// FiscalPayOrder 季度财政可用性付费请款核销单。
// ActiveEvalKey 仅对非驳回态（待拨付审批/已核销拨付）写入唯一键，驳回时置 NULL，既实现数据库级防一季双付，又允许驳回后重提。
type FiscalPayOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PayNo          string     `gorm:"size:64;uniqueIndex" json:"payNo"`
	ProjID         uint       `gorm:"index" json:"projId"`
	EvalID         uint       `gorm:"index" json:"evalId"`
	ActiveEvalKey  *string    `gorm:"size:64;uniqueIndex" json:"-"`
	BankVoucher    string     `gorm:"size:64;uniqueIndex" json:"bankVoucher"`
	AmountYuan     float64    `json:"amountYuan"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (FiscalPayOrder) TableName() string { return "t85_pa_payments" }
