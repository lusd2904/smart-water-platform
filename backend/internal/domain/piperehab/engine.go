package piperehab

import (
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func lock(db *gorm.DB) *gorm.DB      { return db.Clauses(clause.Locking{Strength: "UPDATE"}) }

func evaluateGas(g *GasCheck) {
	var reasons []string
	if !finite(g.O2Pct) || !finite(g.H2SPpm) || !finite(g.CH4LelPct) || !finite(g.COPpm) || g.O2Pct < 0 || g.H2SPpm < 0 || g.CH4LelPct < 0 || g.COPpm < 0 {
		reasons = append(reasons, "气体检测数值须为非负有限数")
	}
	if finite(g.O2Pct) && (g.O2Pct < 19.5 || g.O2Pct > 23.5) {
		reasons = append(reasons, "氧气浓度须在19.5%至23.5%之间")
	}
	if finite(g.H2SPpm) && g.H2SPpm > 10 {
		reasons = append(reasons, "硫化氢浓度不得超过10ppm")
	}
	if finite(g.CH4LelPct) && g.CH4LelPct >= 0.5 {
		reasons = append(reasons, "甲烷爆炸下限浓度须低于0.5%")
	}
	if finite(g.COPpm) && g.COPpm > 24 {
		reasons = append(reasons, "一氧化碳浓度不得超过24ppm")
	}
	g.Passed = len(reasons) == 0
	g.FailReason = strings.Join(reasons, "；")
}

func issuePermit(db *gorm.DB, permit *EntryPermit, project *RehabProject, approver string, now time.Time) error {
	return issuePermitByActor(db, permit, project, approver, 0, now)
}

func issuePermitByActor(db *gorm.DB, permit *EntryPermit, project *RehabProject, approver string, approverUserID uint, now time.Time) error {
	if permit.Status != "待签发" {
		return invalid("仅待签发许可可签发")
	}
	if project.Status != "待开工" {
		return invalid("项目状态不允许签发下井许可")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || (approverUserID > 0 && permit.ApplicantUserID > 0 && approverUserID == permit.ApplicantUserID) || strings.EqualFold(approver, strings.TrimSpace(permit.Applicant)) {
		return invalid("审批人须填写且不得与申请人相同")
	}
	var gas GasCheck
	err := db.Where("plant_id = ? AND project_id = ?", permit.PlantID, permit.ProjectID).Order("checked_at DESC, id DESC").First(&gas).Error
	if err != nil || !gas.Passed {
		return invalid("缺少最新合格的有限空间气体检测，禁止签发")
	}
	res := db.Model(&EntryPermit{}).Where("id = ? AND status = ?", permit.ID, "待签发").Updates(map[string]any{"approver": approver, "approver_user_id": approverUserID, "status": "已签发", "issued_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return invalid("许可状态已变化，请刷新后重试")
	}
	return db.Model(&RehabProject{}).Where("id = ? AND plant_id = ? AND status = ?", project.ID, project.PlantID, "待开工").Update("status", "施工中").Error
}

func closeAcceptance(db *gorm.DB, a *RehabAcceptance, p *RehabProject, verifier, note string, now time.Time) error {
	return closeAcceptanceByActor(db, a, p, verifier, 0, note, now)
}

func closeAcceptanceByActor(db *gorm.DB, a *RehabAcceptance, p *RehabProject, verifier string, verifierUserID uint, note string, now time.Time) error {
	if a.Status != "待复核" {
		return invalid("仅待复核验收可销号")
	}
	if p.Status != "施工中" {
		return invalid("项目状态不允许验收销号")
	}
	if !a.WaterTightPassed || !a.CctvPassed {
		return invalid("闭水与CCTV复检均通过后方可销号")
	}
	verifier, note = strings.TrimSpace(verifier), strings.TrimSpace(note)
	if note == "" {
		return invalid("销号复核说明不能为空")
	}
	if verifier == "" || (verifierUserID > 0 && a.OperatorUserID > 0 && verifierUserID == a.OperatorUserID) || strings.EqualFold(verifier, strings.TrimSpace(a.Operator)) {
		return invalid("复核人须填写且不得与施工操作人相同")
	}
	res := db.Model(&RehabAcceptance{}).Where("id = ? AND status = ?", a.ID, "待复核").Updates(map[string]any{"verifier": verifier, "verifier_user_id": verifierUserID, "note": note, "status": "已销号", "closed_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return invalid("验收状态已变化，请刷新后重试")
	}
	return db.Model(&RehabProject{}).Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, "施工中").Update("status", "已验收销号").Error
}
