package ruralpipe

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
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func validateTime(t *time.Time) error {
	if t != nil && !t.IsZero() && t.After(time.Now().Add(time.Minute)) {
		return invalid("业务时间不得晚于当前时间")
	}
	return nil
}

func createSegment(db *gorm.DB, row *RuralPipeSegment) error {
	if strings.TrimSpace(row.SegmentCode) == "" || row.BuryDepthM < 0 || !finite(row.BuryDepthM) || (row.FreezeRisk != "高" && row.FreezeRisk != "中" && row.FreezeRisk != "低") {
		return invalid("管段信息无效")
	}
	row.Status = "正常"
	return db.Create(row).Error
}
func createFreezeCheck(db *gorm.DB, row *FreezeCheck) error {
	if strings.TrimSpace(row.CheckNo) == "" {
		return invalid("排查单号不能为空")
	}
	if !finite(row.MeasuredDepthM) || row.MeasuredDepthM < 0 {
		return invalid("排查埋深无效")
	}
	if e := validateTime(row.CheckedAt); e != nil {
		return e
	}
	row.Passed = row.MeasuredDepthM >= 0.6 && row.InsulationIntact
	row.RectifyMeasure = ""
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var seg RuralPipeSegment
		if e := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&seg, "id = ? AND plant_id = ?", row.SegmentID, row.PlantID).Error; e != nil {
			return e
		}
		if !row.Passed {
			row.Status = "待复核"
		} else {
			row.Status = "正常归档"
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if !row.Passed && seg.Status == "正常" {
			res := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ? AND status = ?", seg.ID, row.PlantID, "正常").Update("status", "防冻预警")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("管段状态更新冲突")
			}
		}
		return nil
	})
}
func reviewFreeze(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, measure string) error {
	if strings.TrimSpace(measure) == "" {
		return invalid("整改措施不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row FreezeCheck
		if e := httputil.ApplyPlantScope(tx.Model(&FreezeCheck{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待复核" {
			return invalid("排查单状态已变化")
		}
		if sameActor(actorID, row.InspectorUserID, reviewer, row.Inspector) {
			return invalid("复核人与排查人必须不同")
		}
		var seg RuralPipeSegment
		if e := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&seg, "id = ? AND plant_id = ?", row.SegmentID, row.PlantID).Error; e != nil {
			return e
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&FreezeCheck{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待复核").Updates(map[string]any{"reviewer": reviewer, "reviewer_user_id": actorID, "rectify_measure": strings.TrimSpace(measure), "status": "已解除", "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("排查单状态已变化")
		}
		var pending int64
		if e := httputil.ApplyPlantScope(tx.Model(&FreezeCheck{}), "plant_id", plantIDs).Where("segment_id = ? AND plant_id = ? AND status = ? AND id <> ?", seg.ID, row.PlantID, "待复核", id).Count(&pending).Error; e != nil {
			return e
		}
		if pending == 0 && seg.Status == "防冻预警" {
			res = httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", seg.ID, row.PlantID, "防冻预警").Update("status", "正常")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("管段状态已变化，无法解除预警")
			}
		}
		return nil
	})
}
func createBurstRepair(db *gorm.DB, row *BurstRepair) error {
	if strings.TrimSpace(row.RepairNo) == "" {
		return invalid("抢修单号不能为空")
	}
	if strings.TrimSpace(row.FaultDesc) == "" {
		return invalid("故障描述不能为空")
	}
	if e := validateTime(row.StartedAt); e != nil {
		return e
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var seg RuralPipeSegment
		if e := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&seg, "id = ? AND plant_id = ?", row.SegmentID, row.PlantID).Error; e != nil {
			return e
		}
		if seg.Status == "冻裂停水" {
			return invalid("该管段已有抢修单")
		}
		row.Status = "抢修中"
		row.PressureTestMpa = 0
		row.PressurePassed = false
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		res := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ? AND status = ?", seg.ID, row.PlantID, seg.Status).Update("status", "冻裂停水")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("管段状态已变化，无法创建抢修单")
		}
		return nil
	})
}
func restoreBurstRepair(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, pressure float64) error {
	if !finite(pressure) || pressure < 0 {
		return invalid("试压值无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row BurstRepair
		if e := httputil.ApplyPlantScope(tx.Model(&BurstRepair{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "抢修中" {
			return invalid("抢修单状态已变化")
		}
		if pressure < 0.6 {
			return invalid("试压值不得低于 0.6 MPa")
		}
		if sameActor(actorID, row.OperatorUserID, reviewer, row.Operator) {
			return invalid("复核人与抢修操作人必须不同")
		}
		var seg RuralPipeSegment
		if e := httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&seg, "id = ? AND plant_id = ?", row.SegmentID, row.PlantID).Error; e != nil {
			return e
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&BurstRepair{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "抢修中").Updates(map[string]any{"pressure_test_mpa": pressure, "pressure_passed": true, "reviewer": reviewer, "reviewer_user_id": actorID, "status": "已复供", "restored_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("抢修单状态已变化")
		}
		var pendingChecks int64
		if e := httputil.ApplyPlantScope(tx.Model(&FreezeCheck{}), "plant_id", plantIDs).Where("segment_id = ? AND plant_id = ? AND status = ?", seg.ID, row.PlantID, "待复核").Count(&pendingChecks).Error; e != nil {
			return e
		}
		nextStatus := "正常"
		if pendingChecks > 0 {
			nextStatus = "防冻预警"
		}
		res = httputil.ApplyPlantScope(tx.Model(&RuralPipeSegment{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", seg.ID, row.PlantID, "冻裂停水").Update("status", nextStatus)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("管段状态已变化，无法复供")
		}
		return nil
	})
}
func createDroughtPlan(db *gorm.DB, row *DroughtPlan) error {
	if strings.TrimSpace(row.PlanNo) == "" || strings.TrimSpace(row.VillageName) == "" || strings.TrimSpace(row.SupplySource) == "" || !finite(row.PlannedM3) || row.PlannedM3 <= 0 {
		return invalid("调水保供计划信息无效")
	}
	row.Status = "待审批"
	row.ActualM3 = 0
	return db.Create(row).Error
}
func approveDrought(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var row DroughtPlan
		if e := httputil.ApplyPlantScope(tx.Model(&DroughtPlan{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待审批" {
			return invalid("计划状态已变化")
		}
		if sameActor(actorID, row.ApplicantUserID, approver, row.Applicant) {
			return invalid("审批人与申请人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&DroughtPlan{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待审批").Updates(map[string]any{"approver": approver, "approver_user_id": actorID, "status": "执行中", "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("计划状态已变化")
		}
		return nil
	})
}
func closeDrought(db *gorm.DB, id uint, plantIDs []uint, closer string, actorID uint, actual float64) error {
	if !finite(actual) || actual <= 0 {
		return invalid("实际调水量必须大于零")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var row DroughtPlan
		if e := httputil.ApplyPlantScope(tx.Model(&DroughtPlan{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "执行中" {
			return invalid("计划状态已变化")
		}
		if sameActor(actorID, row.ApplicantUserID, closer, row.Applicant) || sameActor(actorID, row.ApproverUserID, closer, row.Approver) {
			return invalid("核销人须与申请人和审批人不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&DroughtPlan{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "执行中").Updates(map[string]any{"actual_m3": actual, "closer": closer, "closer_user_id": actorID, "status": "已结案", "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("计划状态已变化")
		}
		return nil
	})
}
