package contractlaw

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var p model.Plant
	if e := db.Order("id").First(&p).Error; e != nil {
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		return e
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	draft := ContractDraft{PlantID: p.ID, ContractNo: "HT-2026-1201", ContractName: "污水处理设施运维托管合同", Category: "运维托管", Counterparty: "清源环境服务有限公司", AmountWan: 860, Drafter: "集团合同管理", DrafterUserID: 90001, Status: "生效履约"}
	if e := db.Unscoped().Where("plant_id = ? AND contract_no = ?", p.ID, draft.ContractNo).Attrs(draft).FirstOrCreate(&draft).Error; e != nil {
		return e
	}
	review := LegalReviewRecord{PlantID: p.ID, ContractID: draft.ID, ReviewNo: "FL-2026-1201", RiskLevel: "低风险", Findings: "履约范围、付款节点及违约责任条款完整。", Reviewer: "集团法务", ReviewerUserID: 90002, Approved: true, ReviewedAt: &now}
	if e := db.Unscoped().Where("plant_id = ? AND review_no = ?", p.ID, review.ReviewNo).Attrs(review).FirstOrCreate(&review).Error; e != nil {
		return e
	}
	sealed := now.Add(time.Hour)
	seal := SealApproval{PlantID: p.ID, ContractID: draft.ID, SealNo: "YY-2026-1201", SealType: "合同专用章", Applicant: "合同经办", ApplicantUserID: 90003, Approver: "集团授权签批", ApproverUserID: 90004, Status: "已用印生效", SealedAt: &sealed}
	if e := db.Unscoped().Where("plant_id = ? AND seal_no = ?", p.ID, seal.SealNo).Attrs(seal).FirstOrCreate(&seal).Error; e != nil {
		return e
	}
	closed := now.Add(24 * time.Hour)
	breach := BreachClaim{PlantID: p.ID, ContractID: draft.ID, ClaimNo: "WY-2026-1201", BreachDesc: "月度运行报表提交延迟，经核验完成整改。", PenaltyWan: 2.5, Proposer: "履约管理", ProposerUserID: 90005, Verifier: "合规复核", VerifierUserID: 90006, Status: "已结案", ClosedAt: &closed}
	return db.Unscoped().Where("plant_id = ? AND claim_no = ?", p.ID, breach.ClaimNo).Attrs(breach).FirstOrCreate(&breach).Error
}
