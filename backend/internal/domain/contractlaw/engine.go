package contractlaw

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type Actor = httputil.Actor
type opError struct{ message string }

func (e opError) Error() string { return e.message }
func bad(s string) error        { return opError{s} }
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&ContractDraft{}, &LegalReviewRecord{}, &SealApproval{}, &BreachClaim{})
}
func validAmount(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func actorName(a Actor) string {
	n := strings.TrimSpace(a.Name)
	if n == "" {
		n = strings.TrimSpace(a.Username)
	}
	return n
}
func sameActor(id1 uint, name1 string, id2 uint, name2 string) bool {
	return (id1 > 0 && id1 == id2) || (strings.TrimSpace(name1) != "" && strings.TrimSpace(name2) != "" && strings.EqualFold(strings.TrimSpace(name1), strings.TrimSpace(name2)))
}

var gate sync.Mutex

func CreateDraft(db *gorm.DB, row *ContractDraft, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if row.PlantID == 0 || strings.TrimSpace(row.ContractNo) == "" || strings.TrimSpace(row.ContractName) == "" || strings.TrimSpace(row.Counterparty) == "" || !validAmount(row.AmountWan) {
		return bad("合同信息不完整或金额无效")
	}
	if row.Category != "特许经营" && row.Category != "工程总包" && row.Category != "运维托管" && row.Category != "大宗采购" {
		return bad("合同类别无效")
	}
	if a.UserID == 0 || actorName(a) == "" {
		return bad("无法识别当前起草人")
	}
	row.ID = 0
	row.DrafterUserID = a.UserID
	row.Drafter = actorName(a)
	row.Status = "法务待审"
	return db.Create(row).Error
}
func CreateReview(db *gorm.DB, row *LegalReviewRecord, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if row.ContractID == 0 || (row.RiskLevel != "低风险" && row.RiskLevel != "中风险" && row.RiskLevel != "红线否决") {
		return bad("审查信息无效")
	}
	if a.UserID == 0 || actorName(a) == "" {
		return bad("无法识别当前审查人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var c ContractDraft
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.ContractID, row.PlantID).First(&c).Error; e != nil {
			return bad("合同不存在或厂站不匹配")
		}
		if c.Status != "法务待审" && c.Status != "红线退回" {
			return bad("当前合同状态不可审查")
		}
		if sameActor(c.DrafterUserID, c.Drafter, a.UserID, actorName(a)) {
			return bad("审查人不得与起草人相同")
		}
		now := time.Now()
		row.ID = 0
		row.PlantID = c.PlantID
		if strings.TrimSpace(row.ReviewNo) == "" {
			row.ReviewNo = nextNo("FL", 0)
		}
		row.Reviewer = actorName(a)
		row.ReviewerUserID = a.UserID
		row.ReviewedAt = &now
		row.Approved = row.RiskLevel != "红线否决"
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		status := "待用印"
		if !row.Approved {
			status = "红线退回"
		}
		res := tx.Model(&ContractDraft{}).Where("id = ? AND plant_id = ? AND status = ?", c.ID, c.PlantID, c.Status).Update("status", status)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("合同状态已变化")
		}
		return nil
	})
}
func CreateSeal(db *gorm.DB, row *SealApproval, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if row.SealType != "公章" && row.SealType != "合同专用章" {
		return bad("用印类型无效")
	}
	if a.UserID == 0 || actorName(a) == "" {
		return bad("无法识别申请人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var c ContractDraft
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.ContractID, row.PlantID).First(&c).Error; e != nil {
			return bad("合同不存在或厂站不匹配")
		}
		if c.Status != "待用印" {
			return bad("合同尚未通过法务审查")
		}
		row.ID = 0
		row.PlantID = c.PlantID
		if strings.TrimSpace(row.SealNo) == "" {
			row.SealNo = nextNo("YY", 0)
		}
		row.Applicant = actorName(a)
		row.ApplicantUserID = a.UserID
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = "待用印审批"
		row.SealedAt = nil
		return tx.Create(row).Error
	})
}
func ApproveSeal(db *gorm.DB, id uint, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if id == 0 || a.UserID == 0 || actorName(a) == "" {
		return bad("审批信息无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var s SealApproval
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; e != nil {
			return bad("用印单不存在")
		}
		if s.Status != "待用印审批" {
			return bad("用印单状态已变化")
		}
		var c ContractDraft
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", s.ContractID, s.PlantID).First(&c).Error; e != nil {
			return bad("合同不存在")
		}
		var latest LegalReviewRecord
		if e := tx.Where("contract_id = ? AND plant_id = ?", s.ContractID, s.PlantID).Order("id DESC").First(&latest).Error; e != nil || !latest.Approved || latest.RiskLevel == "红线否决" {
			return bad("最新法务审查未通过，禁止用印")
		}
		if c.Status != "待用印" || sameActor(s.ApplicantUserID, s.Applicant, a.UserID, actorName(a)) || sameActor(c.DrafterUserID, c.Drafter, a.UserID, actorName(a)) {
			return bad("审批人必须与申请人、起草人不同且合同处于待用印")
		}
		now := time.Now()
		res := tx.Model(&SealApproval{}).Where("id = ? AND status = ?", id, "待用印审批").Updates(map[string]any{"status": "已用印生效", "approver": actorName(a), "approver_user_id": a.UserID, "sealed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("用印单状态已变化")
		}
		res = tx.Model(&ContractDraft{}).Where("id = ? AND status = ?", c.ID, "待用印").Update("status", "生效履约")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("合同状态已变化")
		}
		return nil
	})
}
func CreateBreach(db *gorm.DB, row *BreachClaim, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if !validAmount(row.PenaltyWan) || strings.TrimSpace(row.BreachDesc) == "" || a.UserID == 0 || actorName(a) == "" {
		return bad("违约信息无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var c ContractDraft
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.ContractID, row.PlantID).First(&c).Error; e != nil {
			return bad("合同不存在或厂站不匹配")
		}
		if c.Status != "生效履约" && c.Status != "违约冻结" {
			return bad("合同当前不可登记违约")
		}
		row.ID = 0
		row.PlantID = c.PlantID
		if strings.TrimSpace(row.ClaimNo) == "" {
			row.ClaimNo = nextNo("WY", 0)
		}
		row.Proposer = actorName(a)
		row.ProposerUserID = a.UserID
		row.Verifier = ""
		row.VerifierUserID = 0
		row.Status = "追责中"
		row.ClosedAt = nil
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		res := tx.Model(&ContractDraft{}).Where("id = ? AND plant_id = ? AND status IN ?", c.ID, c.PlantID, []string{"生效履约", "违约冻结"}).Update("status", "违约冻结")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("合同状态已变化")
		}
		return nil
	})
}
func CloseBreach(db *gorm.DB, id uint, a Actor) error {
	gate.Lock()
	defer gate.Unlock()
	if a.UserID == 0 || actorName(a) == "" {
		return bad("无法识别核验人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var b BreachClaim
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, id).Error; e != nil {
			return bad("违约追责单不存在")
		}
		if b.Status != "追责中" {
			return bad("违约追责单已结案")
		}
		var c ContractDraft
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", b.ContractID, b.PlantID).First(&c).Error; e != nil {
			return bad("合同不存在")
		}
		if sameActor(b.ProposerUserID, b.Proposer, a.UserID, actorName(a)) {
			return bad("核验人不得与发起人相同")
		}
		now := time.Now()
		res := tx.Model(&BreachClaim{}).Where("id = ? AND status = ?", id, "追责中").Updates(map[string]any{"status": "已结案", "verifier": actorName(a), "verifier_user_id": a.UserID, "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("违约追责单状态已变化")
		}
		var n int64
		if e := tx.Model(&BreachClaim{}).Where("plant_id = ? AND contract_id = ? AND status = ?", b.PlantID, b.ContractID, "追责中").Count(&n).Error; e != nil {
			return e
		}
		if n == 0 {
			res = tx.Model(&ContractDraft{}).Where("id = ? AND status = ?", c.ID, "违约冻结").Update("status", "生效履约")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return bad("合同状态已变化")
			}
		}
		return nil
	})
}
func nextNo(prefix string, id uint) string {
	return fmt.Sprintf("%s-%06d-%d", prefix, id, time.Now().UnixNano())
}
