package ruralwq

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
func createSample(db *gorm.DB, row *DisinfectSample) error {
	if !finite(row.ResidualChlorine) || !finite(row.TurbidityNTU) || !finite(row.ColiformMPN) || row.ResidualChlorine < 0 || row.TurbidityNTU < 0 || row.ColiformMPN < 0 {
		return invalid("检测数值无效")
	}
	row.Passed = row.ResidualChlorine >= 0.05 && row.TurbidityNTU <= 1 && row.ColiformMPN == 0
	now := time.Now()
	if row.SampledAt == nil || row.SampledAt.IsZero() {
		row.SampledAt = &now
	} else if row.SampledAt.After(now.Add(time.Minute)) {
		return invalid("采样时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var works RuralWaterWorks
		if err := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&works, "id = ? AND plant_id = ?", row.WorksID, row.PlantID).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		if !row.Passed {
			res := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ?", works.ID, row.PlantID).Update("status", "超标停供")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("水厂状态更新冲突")
			}
		}
		return nil
	})
}
func createTruck(db *gorm.DB, row *EmergencyTruckOrder) error {
	if !finite(row.WaterTon) || row.WaterTon <= 0 || row.AffectedPop < 0 {
		return invalid("送水吨数或受影响人口无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var works RuralWaterWorks
		if err := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&works, "id = ? AND plant_id = ?", row.WorksID, row.PlantID).Error; err != nil {
			return err
		}
		if works.Status != "超标停供" && works.Status != "应急保障中" {
			return invalid("正常供水水厂不得派发应急送水")
		}
		row.Status = "已派车"
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		res := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ? AND status IN ?", works.ID, row.PlantID, []string{"超标停供", "应急保障中"}).Update("status", "应急保障中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("水厂状态更新冲突")
		}
		return nil
	})
}
func receiveTruck(db *gorm.DB, id uint, plantIDs []uint, receiver string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row EmergencyTruckOrder
		q := httputil.ApplyPlantScope(tx.Model(&EmergencyTruckOrder{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "已派车" {
			return invalid("该送水单已签收或状态已变化")
		}
		if sameActor(actorID, row.DispatcherUserID, receiver, row.Dispatcher) {
			return invalid("村干签收人与调度人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&EmergencyTruckOrder{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "已派车").Updates(map[string]any{"receiver": receiver, "receiver_user_id": actorID, "status": "已送达签收", "received_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("送水单状态已变化，请刷新后重试")
		}
		return nil
	})
}
func approveRestore(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row WorksRestoreReview
		q := httputil.ApplyPlantScope(tx.Model(&WorksRestoreReview{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待复核" {
			return invalid("复供申请已处理")
		}
		if sameActor(actorID, row.ApplicantUserID, approver, row.Applicant) {
			return invalid("批准人不得与申请人相同")
		}
		var works RuralWaterWorks
		if err := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&works, "id = ? AND plant_id = ?", row.WorksID, row.PlantID).Error; err != nil {
			return err
		}
		var latestFail DisinfectSample
		failQ := tx.Where("works_id = ? AND plant_id = ? AND passed = ?", row.WorksID, row.PlantID, false).Order("sampled_at DESC, id DESC")
		if err := failQ.First(&latestFail).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var retest DisinfectSample
		retestQ := tx.Where("works_id = ? AND plant_id = ? AND passed = ?", row.WorksID, row.PlantID, true)
		if row.RetestSampleID > 0 {
			retestQ = retestQ.Where("id = ?", row.RetestSampleID)
		} else {
			retestQ = retestQ.Order("sampled_at DESC, id DESC")
		}
		if err := retestQ.First(&retest).Error; err != nil {
			return invalid("缺少合格复检记录")
		}
		if latestFail.ID > 0 && (retest.SampledAt == nil || latestFail.SampledAt == nil || !retest.SampledAt.After(*latestFail.SampledAt)) {
			return invalid("复检时间必须晚于最近一次不合格抽检")
		}
		if sameActor(actorID, retest.AnalystUserID, approver, retest.Analyst) {
			return invalid("批准人不得与复检分析人相同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&WorksRestoreReview{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待复核").Updates(map[string]any{"status": "已准予复供", "approver": approver, "approver_user_id": actorID, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("复供申请状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status IN ?", works.ID, row.PlantID, []string{"超标停供", "应急保障中"}).Update("status", "正常供水")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("水厂状态已变化，无法复供")
		}
		return nil
	})
}
