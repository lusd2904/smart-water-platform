package envdrill

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func sameActor(a string, aid uint, b string, bid uint) bool {
	return (aid > 0 && bid > 0 && aid == bid) || (strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)))
}
func archive(db *gorm.DB, id uint, actor httputil.Actor, name string, score float64, now time.Time) error {
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 100 {
		return invalid("评估分数须为0至100的有限数值")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var d DrillExercise
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, id).Error; e != nil {
			return e
		}
		if d.Status == "已归档" {
			return invalid("演练已归档")
		}
		if sameActor(d.Organizer, d.OrganizerUserID, name, actor.UserID) {
			return invalid("评估人与组织人必须为不同人员")
		}
		var n int64
		if e := tx.Model(&DrillDefect{}).Where("plant_id = ? AND drill_id = ? AND status <> ?", d.PlantID, d.ID, "已销号").Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return invalid("仍有未销号隐患，不能归档")
		}
		res := tx.Model(&DrillExercise{}).Where("id = ? AND status <> ?", id, "已归档").Updates(map[string]any{"score": score, "evaluator": name, "evaluator_user_id": actor.UserID, "status": "已归档", "archived_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("演练状态已变化")
		}
		return nil
	})
}
func closeDefect(db *gorm.DB, id uint, actor httputil.Actor, name, action string, now time.Time) error {
	action = strings.TrimSpace(action)
	if action == "" {
		return invalid("整改措施不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var d DrillDefect
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, id).Error; e != nil {
			return e
		}
		if sameActor(d.OwnerName, d.OwnerUserID, name, actor.UserID) {
			return invalid("责任人与核验人必须为不同人员")
		}
		r := tx.Model(&DrillDefect{}).Where("id = ? AND status = ?", id, "待整改").Updates(map[string]any{"rectify_action": action, "verifier": name, "verifier_user_id": actor.UserID, "status": "已销号", "closed_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("隐患状态已变化")
		}
		return nil
	})
}
func approve(db *gorm.DB, id uint, actor httputil.Actor, name string, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r PlanRevision
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; e != nil {
			return e
		}
		var p EnvContingencyPlan
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", r.PlantID).First(&p, r.PlanID).Error; e != nil {
			return e
		}
		if r.Status != "待审批" {
			return invalid("修订状态已变化")
		}
		if sameActor(r.Drafter, r.DrafterUserID, name, actor.UserID) {
			return invalid("起草人与批准人必须为不同人员")
		}
		until := now.AddDate(3, 0, 0)
		x := tx.Model(&PlanRevision{}).Where("id = ? AND status = ?", id, "待审批").Updates(map[string]any{"status": "已生效", "approver": name, "approver_user_id": actor.UserID, "approved_at": now})
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return invalid("修订状态已变化")
		}
		planUpdate := tx.Model(&EnvContingencyPlan{}).Where("id = ? AND plant_id = ?", p.ID, p.PlantID).Updates(map[string]any{"status": "有效备案", "review_due_at": until})
		if planUpdate.Error != nil {
			return planUpdate.Error
		}
		if planUpdate.RowsAffected != 1 {
			return invalid("预案状态已变化")
		}
		return nil
	})
}
