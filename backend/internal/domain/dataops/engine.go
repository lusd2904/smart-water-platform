package dataops

import (
	"errors"
	"fmt"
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
func forbidden(s string) error       { return requestError{403, s} }

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&DataPipelineSla{}, &QualityCheckRun{}, &QualityIncident{}, &PipelineRelease{})
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func scoreRun(r *QualityCheckRun, p DataPipelineSla) error {
	r.RunNo = strings.TrimSpace(r.RunNo)
	if r.RunNo == "" {
		return invalid("运行批次编号必填")
	}
	if r.RowCount < 0 || r.DupKeyCount < 0 || !finite(r.NullRatePct) || !finite(r.OnTimePct) || r.NullRatePct < 0 || r.NullRatePct > 100 || r.OnTimePct < 0 || r.OnTimePct > 100 {
		return invalid("质量指标数值无效")
	}
	s := 100 - r.NullRatePct*2 - float64(r.DupKeyCount)*5 - (100 - r.OnTimePct)
	s = math.Max(0, math.Min(100, s))
	r.Score = math.Round(s*100) / 100
	r.Passed = r.Score >= p.MinScore && r.DupKeyCount == 0
	now := time.Now()
	if r.ExecutedAt == nil || r.ExecutedAt.IsZero() {
		r.ExecutedAt = &now
	} else if r.ExecutedAt.After(now.Add(time.Minute)) {
		return invalid("批次执行时间不得晚于当前时间")
	}
	return nil
}
func createRun(tx *gorm.DB, r *QualityCheckRun) error {
	var p DataPipelineSla
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", r.PipelineID, r.PlantID).Error; e != nil {
		return e
	}
	if e := scoreRun(r, p); e != nil {
		return e
	}
	r.ID = 0
	if e := tx.Create(r).Error; e != nil {
		return e
	}
	if !r.Passed {
		if e := tx.Model(&DataPipelineSla{}).Where("id = ? AND plant_id = ?", p.ID, p.PlantID).Update("status", "质量熔断").Error; e != nil {
			return e
		}
		cause := "采集断流"
		if r.DupKeyCount > 0 {
			cause = "主键冲突"
		} else if r.NullRatePct > 5 {
			cause = "空值超标"
		}
		inc := QualityIncident{PlantID: r.PlantID, PipelineID: p.ID, RunID: r.ID, IncidentNo: fmt.Sprintf("DQI-%d-%d", p.ID, r.ID), RootCause: cause, Status: "待整改"}
		if e := tx.Create(&inc).Error; e != nil {
			return e
		}
	}
	return nil
}
func createPipeline(tx *gorm.DB, p *DataPipelineSla) error {
	p.ID = 0
	p.PipelineCode = strings.TrimSpace(p.PipelineCode)
	p.PipelineName = strings.TrimSpace(p.PipelineName)
	if p.PlantID == 0 || p.PipelineCode == "" || p.PipelineName == "" || p.SlaMinutes <= 0 {
		return invalid("请填写有效数仓管道信息")
	}
	switch p.Layer {
	case "ODS", "DWD", "DWS", "ADS":
	default:
		return invalid("数仓分层无效")
	}
	if !finite(p.MinScore) {
		return invalid("质量阈值无效")
	}
	if p.MinScore <= 0 {
		p.MinScore = 90
	}
	if p.MinScore > 100 {
		return invalid("质量阈值不能超过 100")
	}
	p.Status = "运行正常"
	return tx.Create(p).Error
}
func closeIncident(tx *gorm.DB, id uint, plantIDs []uint, action, verifier string, verifierID, ownerID uint, ownerName string) error {
	if strings.TrimSpace(action) == "" {
		return invalid("整改措施必填")
	}
	if verifierID == 0 || strings.TrimSpace(verifier) == "" {
		return invalid("核验人身份无效")
	}
	if verifierID == ownerID && ownerID > 0 || strings.TrimSpace(ownerName) != "" && strings.EqualFold(strings.TrimSpace(verifier), strings.TrimSpace(ownerName)) {
		return invalid("核验人不得与责任人相同")
	}
	var inc QualityIncident
	q := httputil.ApplyPlantScope(tx.Model(&QualityIncident{}), "plant_id", plantIDs)
	if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&inc, id).Error; e != nil {
		return e
	}
	if inc.Status != "待整改" {
		return invalid("事件已处理")
	}
	if verifierID == inc.OwnerUserID && inc.OwnerUserID > 0 || inc.OwnerName != "" && strings.EqualFold(strings.TrimSpace(verifier), strings.TrimSpace(inc.OwnerName)) {
		return invalid("核验人不得与责任人相同")
	}
	now := time.Now()
	res := httputil.ApplyPlantScope(tx.Model(&QualityIncident{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待整改").Updates(map[string]any{"rectify_action": strings.TrimSpace(action), "verifier": strings.TrimSpace(verifier), "verifier_user_id": verifierID, "status": "已闭环", "closed_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return invalid("整改事件状态已变化")
	}
	return nil
}
func createRelease(tx *gorm.DB, r *PipelineRelease) error {
	var p DataPipelineSla
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", r.PipelineID, r.PlantID).Error; e != nil {
		return e
	}
	if p.Status != "质量熔断" {
		return invalid("仅质量熔断管道可申请解封")
	}
	if strings.TrimSpace(r.Reason) == "" {
		return invalid("解封原因必填")
	}
	r.ID = 0
	r.Status = "待审批"
	if r.ApplicantUserID == 0 || strings.TrimSpace(r.Applicant) == "" {
		return invalid("申请人身份无效")
	}
	r.ApproverUserID = 0
	r.Approver = ""
	r.ApprovedAt = nil
	r.ReleaseNo = fmt.Sprintf("DQR-%d-%d", p.ID, time.Now().UnixNano())
	return tx.Create(r).Error
}
func approveRelease(tx *gorm.DB, id uint, plantIDs []uint, actor httputil.Actor) error {
	var rel PipelineRelease
	q := httputil.ApplyPlantScope(tx.Model(&PipelineRelease{}), "plant_id", plantIDs)
	if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rel, id).Error; e != nil {
		return e
	}
	if rel.Status != "待审批" {
		return invalid("解封申请已处理")
	}
	var p DataPipelineSla
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", rel.PipelineID, rel.PlantID).Error; e != nil {
		return e
	}
	if p.Status != "质量熔断" {
		return invalid("管道不处于质量熔断状态")
	}
	if actor.UserID == 0 || rel.ApplicantUserID == 0 || actor.UserID == rel.ApplicantUserID || strings.TrimSpace(actor.Name) == "" || strings.EqualFold(strings.TrimSpace(actor.Name), strings.TrimSpace(rel.Applicant)) {
		return invalid("审批人与申请人必须为不同用户")
	}
	var pending int64
	if e := tx.Model(&QualityIncident{}).Where("pipeline_id = ? AND plant_id = ? AND status <> ?", p.ID, p.PlantID, "已闭环").Count(&pending).Error; e != nil {
		return e
	}
	if pending > 0 {
		return invalid("仍有未闭环整改事件")
	}
	var lastFail QualityCheckRun
	if e := tx.Where("pipeline_id = ? AND plant_id = ? AND passed = ?", p.ID, p.PlantID, false).Order("executed_at DESC, id DESC").First(&lastFail).Error; e != nil {
		return invalid("没有失败批次，无法校验重跑")
	}
	var good int64
	if e := tx.Model(&QualityCheckRun{}).Where("pipeline_id = ? AND plant_id = ? AND passed = ? AND executed_at > ? AND id > ?", p.ID, p.PlantID, true, lastFail.ExecutedAt, lastFail.ID).Count(&good).Error; e != nil {
		return e
	}
	if good == 0 {
		return invalid("最近失败批次后没有合格重跑")
	}
	now := time.Now()
	res := httputil.ApplyPlantScope(tx.Model(&PipelineRelease{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待审批").Updates(map[string]any{"status": "已解封", "approver": actor.Name, "approver_user_id": actor.UserID, "approved_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return invalid("解封申请状态已变化")
	}
	res = tx.Model(&DataPipelineSla{}).Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, "质量熔断").Update("status", "运行正常")
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("管道状态已变化")
	}
	return nil
}
