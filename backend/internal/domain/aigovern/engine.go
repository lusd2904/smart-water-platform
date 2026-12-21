package aigovern

import (
	"errors"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrGate = errors.New("AI模型治理门禁未通过")

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&AiModelRegistry{}, &ModelEvalReport{}, &RolloutDecision{}, &CircuitBreakEvent{})
}
func lock(db *gorm.DB) *gorm.DB { return db.Clauses(clause.Locking{Strength: "UPDATE"}) }
func finite(v float64) bool     { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func evalPassed(mape, recall float64, red bool) bool {
	return finite(mape) && finite(recall) && mape >= 0 && mape <= 10 && recall >= 85 && recall <= 100 && red
}
func sameActor(name string, uid uint, other string, otherID uint) bool {
	return (uid > 0 && otherID > 0 && uid == otherID) || (strings.TrimSpace(name) != "" && strings.TrimSpace(other) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(other)))
}
func approveRollout(tx *gorm.DB, r *RolloutDecision, m *AiModelRegistry, actorName string, actorID uint, at time.Time) error {
	if r.Status != "待审批" || r.TrafficPct < 1 || r.TrafficPct > 100 {
		return ErrGate
	}
	var e ModelEvalReport
	if err := lock(tx).Where("plant_id = ? AND model_id = ? AND passed = ?", r.PlantID, r.ModelID, true).Order("evaluated_at DESC, id DESC").First(&e).Error; err != nil {
		return ErrGate
	}
	actorName = strings.TrimSpace(actorName)
	if actorID == 0 || actorName == "" || sameActor(actorName, actorID, r.Applicant, r.ApplicantUserID) || sameActor(actorName, actorID, e.Evaluator, e.EvaluatorUserID) {
		return ErrGate
	}
	if m.Status != "已灰度" && m.Status != "全量运行" && r.TrafficPct > 20 {
		return ErrGate
	}
	res := tx.Model(&RolloutDecision{}).Where("id = ? AND status = ?", r.ID, "待审批").Updates(map[string]any{"approver": actorName, "approver_user_id": actorID, "status": "已生效", "approved_at": at})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrGate
	}
	status := "已灰度"
	if r.TrafficPct == 100 {
		status = "全量运行"
	}
	res = tx.Model(&AiModelRegistry{}).Where("id = ? AND plant_id = ?", m.ID, m.PlantID).Update("status", status)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrGate
	}
	m.Status = status
	return nil
}
func tripCircuit(tx *gorm.DB, m *AiModelRegistry, e *CircuitBreakEvent) error {
	if !finite(e.DriftMetric) {
		return ErrGate
	}
	e.Status = "已熔断"
	res := tx.Model(&AiModelRegistry{}).Where("id = ? AND plant_id = ?", m.ID, m.PlantID).Update("status", "已熔断")
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrGate
	}
	if err := tx.Model(&RolloutDecision{}).Where("plant_id = ? AND model_id = ? AND status = ?", m.PlantID, m.ID, "已生效").Update("status", "已回滚").Error; err != nil {
		return err
	}
	return tx.Create(e).Error
}
