package projsettle

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&CapitalProject{}, &DesignChangeOrder{}, &FinalSettlement{}, &SettlePayment{})
}
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func ApproveChange(db *gorm.DB, id uint, resolution string, actor httputil.Actor, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var ch DesignChangeOrder
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ch, id).Error; e != nil {
			return e
		}
		var p CapitalProject
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", ch.PlantID).First(&p, ch.ProjectID).Error; e != nil {
			return e
		}
		if ch.Status != "待审定" {
			return invalid("变更单状态已变化，无法审定")
		}
		if p.Status == "已决算归档" {
			return invalid("已决算归档项目不能新增变更")
		}
		name := strings.TrimSpace(actor.Name)
		if name == "" {
			name = strings.TrimSpace(actor.Username)
		}
		if actor.UserID == 0 || name == "" {
			return invalid("无法解析已认证审定人")
		}
		if sameActor(actor.UserID, ch.ProposerUserID, name, ch.Proposer) {
			return invalid("变更发起人与审定人不能为同一人")
		}
		if p.ApprovedChangeWan+ch.ChangeAmountWan > p.ApprovedBudgetWan*0.10+1e-9 && strings.TrimSpace(resolution) == "" && strings.TrimSpace(ch.BoardResolutionNo) == "" {
			return invalid("累计变更超过批复概算10%，须提供三重一大决议号")
		}
		if strings.TrimSpace(resolution) == "" {
			resolution = ch.BoardResolutionNo
		}
		res := tx.Model(&DesignChangeOrder{}).Where("id = ? AND status = ?", ch.ID, "待审定").Updates(map[string]any{"status": "已审定", "approver": name, "approver_user_id": actor.UserID, "board_resolution_no": strings.TrimSpace(resolution), "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("变更单状态已变化，无法重复审定")
		}
		res = tx.Model(&CapitalProject{}).Where("id = ? AND plant_id = ?", p.ID, p.PlantID).UpdateColumn("approved_change_wan", gorm.Expr("approved_change_wan + ?", ch.ChangeAmountWan))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("项目状态已变化")
		}
		return nil
	})
}
func ApproveSettlement(db *gorm.DB, id uint, actor httputil.Actor, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var s FinalSettlement
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; e != nil {
			return e
		}
		var p CapitalProject
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", s.PlantID).First(&p, s.ProjectID).Error; e != nil {
			return e
		}
		if s.Status != "待终审" || p.Status != "已竣工待决算" {
			return invalid("仅已竣工待决算项目的待终审决算单可审定")
		}
		name := strings.TrimSpace(actor.Name)
		if name == "" {
			name = strings.TrimSpace(actor.Username)
		}
		if actor.UserID == 0 || name == "" {
			return invalid("无法解析已认证终审人")
		}
		if sameActor(actor.UserID, s.SubmitterUserID, name, s.Submitter) {
			return invalid("送审人与终审人不能为同一人")
		}
		rate := math.Round((s.SubmittedWan-s.AuditedWan)/s.SubmittedWan*100*100) / 100
		res := tx.Model(&FinalSettlement{}).Where("id = ? AND status = ?", s.ID, "待终审").Updates(map[string]any{"status": "已审定", "reduction_rate_pct": rate, "final_approver": name, "final_approver_user_id": actor.UserID, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("决算单状态已变化，无法重复审定")
		}
		res = tx.Model(&CapitalProject{}).Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, "已竣工待决算").Update("status", "已决算归档")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("项目状态已变化，无法归档")
		}
		return nil
	})
}
func CreatePayment(db *gorm.DB, pay *SettlePayment, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if strings.TrimSpace(pay.IdempotencyKey) == "" || len(strings.TrimSpace(pay.IdempotencyKey)) > 96 {
		return invalid("幂等键必填且不超过96个字符")
	}
	if !finite(pay.PayAmountWan) || pay.PayAmountWan <= 0 {
		return invalid("拨付金额须为有限正数")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var p CapitalProject
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", pay.PlantID).First(&p, pay.ProjectID).Error; e != nil {
			return e
		}
		var s FinalSettlement
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND project_id = ?", pay.PlantID, p.ID).First(&s, pay.SettlementID).Error; e != nil {
			return e
		}
		if s.Status != "已审定" {
			return invalid("竣工决算尚未终审")
		}
		if sameActor(pay.HandlerUserID, pay.ApproverUserID, pay.Handler, pay.Approver) {
			return invalid("付款经办人与审批人必须为不同人员")
		}
		if pay.HandlerUserID == 0 || pay.ApproverUserID == 0 || strings.TrimSpace(pay.Handler) == "" || strings.TrimSpace(pay.Approver) == "" {
			return invalid("付款经办人与审批人须为已认证的不同人员")
		}
		if p.PaidWan+pay.PayAmountWan > s.AuditedWan+1e-9 {
			return invalid("累计拨付金额不能超过审定决算金额")
		}
		pay.ID = 0
		pay.Status = "已拨付"
		pay.PaidAt = &now
		if e := tx.Create(pay).Error; e != nil {
			if errors.Is(e, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(e.Error()), "unique constraint") || strings.Contains(strings.ToLower(e.Error()), "duplicate") {
				return invalid("幂等键已使用，不能重复拨付")
			}
			return e
		}
		res := tx.Model(&CapitalProject{}).Where("id = ? AND plant_id = ?", p.ID, p.PlantID).UpdateColumn("paid_wan", gorm.Expr("paid_wan + ?", pay.PayAmountWan))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("项目状态已变化")
		}
		return nil
	})
}
