package occhealth

import (
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func sameActor(a, b uint, an, bn string) bool {
	return (a > 0 && b > 0 && a == b) || (strings.TrimSpace(an) != "" && strings.TrimSpace(bn) != "" && strings.EqualFold(strings.TrimSpace(an), strings.TrimSpace(bn)))
}
func inScope(ids []uint, p uint) bool { return p > 0 && httputil.ContainsPlant(ids, p) }

func createMonitor(db *gorm.DB, ids []uint, r *EnvMonitor) error {
	if !inScope(ids, r.PlantID) {
		return requestError{403, "无权访问该厂站数据"}
	}
	if !finite(r.MeasuredVal) || r.MeasuredVal < 0 {
		return invalid("监测数值无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p HazardPost
		if e := httputil.ApplyPlantScope(tx.Model(&HazardPost{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", r.PostID, r.PlantID).Error; e != nil {
			return e
		}
		if p.LimitVal < 0 {
			return invalid("岗位法定限值无效")
		}
		now := time.Now()
		if r.SampledAt != nil && r.SampledAt.After(now.Add(time.Minute)) {
			return invalid("采样时间不得晚于当前时间")
		}
		r.ID = 0
		r.Passed = r.MeasuredVal <= p.LimitVal
		r.SampledAt = &now
		if e := tx.Create(r).Error; e != nil {
			return e
		}
		if !r.Passed {
			res := httputil.ApplyPlantScope(tx.Model(&HazardPost{}), "plant_id", ids).Where("id = ? AND plant_id = ?", p.ID, r.PlantID).Updates(map[string]any{"status": "超标整改", "last_exceed_at": now, "unlocker": "", "unlocker_user_id": 0, "unlocked_at": nil})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("岗位状态更新冲突")
			}
		}
		return nil
	})
}
func unlockPost(db *gorm.DB, ids []uint, id, actor uint, name string) error {
	if len(ids) == 0 {
		return requestError{403, "无权访问该厂站数据"}
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p HazardPost
		q := httputil.ApplyPlantScope(tx.Model(&HazardPost{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"})
		if e := q.First(&p, id).Error; e != nil {
			return e
		}
		if p.Status != "超标整改" {
			return invalid("岗位当前无需解锁")
		}
		var bad EnvMonitor
		if e := httputil.ApplyPlantScope(tx.Model(&EnvMonitor{}), "plant_id", ids).Where("plant_id = ? AND post_id = ? AND passed = ?", p.PlantID, p.ID, false).Order("sampled_at DESC, id DESC").First(&bad).Error; e != nil {
			return invalid("未找到不合格监测记录")
		}
		var good EnvMonitor
		if e := httputil.ApplyPlantScope(tx.Model(&EnvMonitor{}), "plant_id", ids).Where("plant_id = ? AND post_id = ? AND passed = ? AND id > ?", p.PlantID, p.ID, true, bad.ID).Order("sampled_at DESC, id DESC").First(&good).Error; e != nil {
			return invalid("缺少合格复测记录")
		}
		if bad.SampledAt == nil || good.SampledAt == nil || !good.SampledAt.After(*bad.SampledAt) || good.ID <= bad.ID {
			return invalid("合格复测时间必须晚于最近一次超标监测")
		}
		if sameActor(actor, good.MonitorUserID, name, good.Monitor) {
			return invalid("审批人与复测监测人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&HazardPost{}), "plant_id", ids).Where("id = ? AND status = ?", id, "超标整改").Updates(map[string]any{"status": "正常受控", "unlocker": name, "unlocker_user_id": actor, "unlocked_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("岗位状态已变化，请刷新后重试")
		}
		return nil
	})
}
func createExam(db *gorm.DB, ids []uint, r *MedicalExam) error {
	if !inScope(ids, r.PlantID) {
		return requestError{403, "无权访问该厂站数据"}
	}
	if strings.TrimSpace(r.EmployeeName) == "" || strings.TrimSpace(r.EmployeeCode) == "" || r.ExaminedAt == nil || r.ExaminedAt.IsZero() {
		return invalid("员工信息和检查日期不能为空")
	}
	if r.ExaminedAt.After(time.Now().Add(time.Minute)) {
		return invalid("体检日期不得晚于当前时间")
	}
	if r.ExamType != "上岗前" && r.ExamType != "在岗期间" && r.ExamType != "复查" {
		return invalid("体检类型不正确")
	}
	if r.Conclusion != "正常" && r.Conclusion != "职业禁忌症" && r.Conclusion != "疑似职业病" {
		return invalid("体检结论不正确")
	}
	r.ID = 0
	r.Unlocker = ""
	r.UnlockerUserID = 0
	r.UnlockedAt = nil
	r.Qualification = "允许上岗"
	if r.Conclusion != "正常" {
		r.Qualification = "锁定调离"
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var p HazardPost
		if e := httputil.ApplyPlantScope(tx.Model(&HazardPost{}), "plant_id", ids).First(&p, "id = ? AND plant_id = ?", r.PostID, r.PlantID).Error; e != nil {
			return e
		}
		return tx.Create(r).Error
	})
}
func unlockExam(db *gorm.DB, ids []uint, id, actor uint, name string) error {
	if len(ids) == 0 {
		return requestError{403, "无权访问该厂站数据"}
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var locked MedicalExam
		if e := httputil.ApplyPlantScope(tx.Model(&MedicalExam{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, id).Error; e != nil {
			return e
		}
		if locked.Qualification != "锁定调离" {
			return invalid("该体检档案未锁定作业资格")
		}
		var retest MedicalExam
		if e := httputil.ApplyPlantScope(tx.Model(&MedicalExam{}), "plant_id", ids).Where("plant_id = ? AND employee_code = ? AND exam_type = ? AND conclusion = ? AND examined_at > ? AND id > ?", locked.PlantID, locked.EmployeeCode, "复查", "正常", locked.ExaminedAt, locked.ID).Order("examined_at DESC, id DESC").First(&retest).Error; e != nil {
			return invalid("缺少锁定后正常复查记录")
		}
		if sameActor(actor, retest.RegistrarUserID, name, retest.Registrar) {
			return invalid("解禁审签人与复查登记人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&MedicalExam{}), "plant_id", ids).Where("id = ? AND qualification = ?", id, "锁定调离").Updates(map[string]any{"qualification": "允许上岗", "unlocker": name, "unlocker_user_id": actor, "unlocked_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("作业资格状态已变化")
		}
		return nil
	})
}
func replenishPPE(db *gorm.DB, ids []uint, r *PPEIssue) error {
	if !inScope(ids, r.PlantID) {
		return requestError{403, "无权访问该厂站数据"}
	}
	if r.StockQty < 0 || strings.TrimSpace(r.EquipmentCode) == "" || strings.TrimSpace(r.EquipmentName) == "" {
		return invalid("装备信息或库存数量无效")
	}
	now := time.Now()
	if r.ExpiryDate != nil && r.ExpiryDate.Before(now) {
		r.Status = "已过期"
	} else if r.StockQty == 0 {
		r.Status = "耗尽"
	} else {
		r.Status = "在库"
	}
	r.ID = 0
	return db.Transaction(func(tx *gorm.DB) error { return tx.Create(r).Error })
}
func issuePPE(db *gorm.DB, ids []uint, r *PPEIssueLog) error {
	if !inScope(ids, r.PlantID) {
		return requestError{403, "无权访问该厂站数据"}
	}
	if r.Qty <= 0 || strings.TrimSpace(r.EmployeeName) == "" {
		return invalid("领用数量和员工姓名无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var p PPEIssue
		if e := httputil.ApplyPlantScope(tx.Model(&PPEIssue{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", r.PPEIssueID, r.PlantID).Error; e != nil {
			return e
		}
		now := time.Now()
		if p.ExpiryDate != nil && p.ExpiryDate.Before(now) {
			if e := httputil.ApplyPlantScope(tx.Model(&PPEIssue{}), "plant_id", ids).Where("id = ?", p.ID).Update("status", "已过期").Error; e != nil {
				return e
			}
			blocked = invalid("装备已过期，禁止发放")
			return nil
		}
		res := httputil.ApplyPlantScope(tx.Model(&PPEIssue{}), "plant_id", ids).Where("id = ? AND stock_qty >= ?", p.ID, r.Qty).Update("stock_qty", gorm.Expr("stock_qty - ?", r.Qty))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("库存不足，无法发放")
		}
		r.ID = 0
		r.IssuedAt = &now
		if e := tx.Create(r).Error; e != nil {
			return e
		}
		return httputil.ApplyPlantScope(tx.Model(&PPEIssue{}), "plant_id", ids).Where("id = ?", p.ID).Update("status", gorm.Expr("CASE WHEN stock_qty = 0 THEN ? ELSE ? END", "耗尽", "在库")).Error
	})
	if err != nil {
		return err
	}
	return blocked
}
