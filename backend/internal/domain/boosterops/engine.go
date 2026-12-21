package boosterops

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

var writeMu sync.Mutex

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique") || strings.Contains(s, "duplicate")
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a := strings.TrimSpace(name)
	b := strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validEventTime(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && !t.After(now.Add(time.Minute))
}

func validBoostMode(mode string) bool {
	return mode == "无负压" || mode == "箱式加压" || mode == "叠压调蓄"
}

func CreateRoom(db *gorm.DB, row *BoosterRoom) error {
	row.RoomCode = strings.TrimSpace(row.RoomCode)
	row.RoomName = strings.TrimSpace(row.RoomName)
	row.BoostMode = strings.TrimSpace(row.BoostMode)
	if row.PlantID == 0 || row.RoomCode == "" || row.RoomName == "" || !validBoostMode(row.BoostMode) {
		return invalid("加压泵房基础信息无效")
	}
	if !finite(row.BenchmarkKwh) || row.BenchmarkKwh <= 0 || !finite(row.DesignPressureMpa) || row.DesignPressureMpa <= 0 {
		return invalid("能耗基准与设计压力必须大于 0")
	}
	if row.BackflowDueAt != nil && row.BackflowDueAt.IsZero() {
		row.BackflowDueAt = nil
	}
	row.ID = 0
	row.Status = "运行中"
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

func CreateEnergyLog(db *gorm.DB, row *BoosterEnergyLog) error {
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.RoomID == 0 || row.LogNo == "" || row.Operator == "" {
		return invalid("能耗记录信息不完整")
	}
	if !finite(row.SupplyM3) || row.SupplyM3 <= 0 || !finite(row.PowerKwh) || row.PowerKwh < 0 || !finite(row.LiftMpa) || row.LiftMpa <= 0 {
		return invalid("供水量、耗电量或增压扬程参数无效")
	}
	now := time.Now()
	if row.RecordedAt == nil {
		t := now
		row.RecordedAt = &t
	}
	if !validEventTime(row.RecordedAt, now) {
		return invalid("记录时间不得晚于当前时间")
	}
	row.ID = 0
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewNote = ""
	row.ReviewedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var room BoosterRoom
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoomID, row.PlantID).
			First(&room).Error; err != nil {
			return err
		}
		rawUnit := row.PowerKwh / (row.SupplyM3 * row.LiftMpa)
		if !finite(rawUnit) {
			return invalid("单位能耗计算结果异常")
		}
		row.UnitKwh = math.Round(rawUnit*10000) / 10000
		row.OverBenchmark = rawUnit > room.BenchmarkKwh
		if row.OverBenchmark {
			row.Status = "超基准红牌"
		} else {
			row.Status = "正常"
		}
		return tx.Create(row).Error
	})
}

func ReviewEnergyLog(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, note string, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	note = strings.TrimSpace(note)
	if reviewer == "" {
		return invalid("无法识别当前复核人")
	}
	if note == "" {
		return invalid("复核归因说明不能为空")
	}
	if !validEventTime(&at, time.Now()) {
		return invalid("复核时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row BoosterEnergyLog
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterEnergyLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "超基准红牌" {
			return invalid("仅超基准红牌记录可复核归因")
		}
		if sameActor(actorID, row.OperatorUserID, reviewer, row.Operator) {
			return invalid("复核人与记录人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&BoosterEnergyLog{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "超基准红牌").
			Updates(map[string]any{
				"status":           "已复核归因",
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"review_note":      note,
				"reviewed_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("能耗记录状态已变化")
		}
		return nil
	})
}

func CreateBackflowTest(db *gorm.DB, row *BackflowTest) error {
	row.TestNo = strings.TrimSpace(row.TestNo)
	row.Inspector = strings.TrimSpace(row.Inspector)
	if row.PlantID == 0 || row.RoomID == 0 || row.TestNo == "" || row.Inspector == "" {
		return invalid("倒流防止器检测信息不完整")
	}
	if !finite(row.CheckPressureMpa) || row.CheckPressureMpa < 0 {
		return invalid("校验压差参数无效")
	}
	now := time.Now()
	if row.TestedAt == nil {
		t := now
		row.TestedAt = &t
	}
	if !validEventTime(row.TestedAt, now) {
		return invalid("检测时间不得晚于当前时间")
	}
	row.ID = 0
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewedAt = nil
	if row.Passed {
		row.Status = "合格"
	} else {
		row.Status = "不合格锁停"
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var room BoosterRoom
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoomID, row.PlantID).
			First(&room).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		if !row.Passed {
			res := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ?", room.ID, row.PlantID).
				Update("status", "已锁停")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("泵房锁停状态更新失败")
			}
		}
		return nil
	})
}

func UnlockBackflowTest(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前复核人")
	}
	now := time.Now()
	if !validEventTime(&at, now) {
		return invalid("复核时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var target BackflowTest
		if err := httputil.ApplyPlantScope(tx.Model(&BackflowTest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&target, id).Error; err != nil {
			return err
		}
		if target.Status != "不合格锁停" {
			return invalid("仅不合格锁停记录可发起复核解锁")
		}

		var room BoosterRoom
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", target.RoomID, target.PlantID).
			First(&room).Error; err != nil {
			return err
		}
		if room.Status != "已锁停" {
			return invalid("当前泵房未处于已锁停状态")
		}

		var lastFail BackflowTest
		if err := httputil.ApplyPlantScope(tx.Model(&BackflowTest{}), "plant_id", plantIDs).
			Where("plant_id = ? AND room_id = ? AND passed = ?", target.PlantID, target.RoomID, false).
			Order("tested_at DESC, id DESC").
			First(&lastFail).Error; err != nil {
			return err
		}
		if lastFail.ID != target.ID {
			return invalid("存在更新的不合格检测记录，请基于最新锁停记录复核解锁")
		}
		if lastFail.TestedAt == nil || lastFail.TestedAt.IsZero() {
			return invalid("不合格检测时间异常，无法复核解锁")
		}

		var retest BackflowTest
		err := httputil.ApplyPlantScope(tx.Model(&BackflowTest{}), "plant_id", plantIDs).
			Where("plant_id = ? AND room_id = ? AND passed = ? AND status = ? AND tested_at IS NOT NULL AND tested_at > ? AND tested_at <= ? AND id > ?",
				target.PlantID, target.RoomID, true, "合格", *lastFail.TestedAt, now.Add(time.Minute), lastFail.ID).
			Order("tested_at DESC, id DESC").
			First(&retest).Error
		if err != nil {
			if err == gorm.ErrRecordNotFound {
				return invalid("缺少晚于最近不合格记录的有效合格复检记录，禁止解锁")
			}
			return err
		}

		if sameActor(actorID, target.InspectorUserID, reviewer, target.Inspector) {
			return invalid("复核人与不合格检测人必须为不同人员")
		}
		if sameActor(actorID, retest.InspectorUserID, reviewer, retest.Inspector) {
			return invalid("复核人与合格复检检测人必须为不同人员")
		}

		nextDue := at.AddDate(1, 0, 0)
		roomRes := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", room.ID, target.PlantID, "已锁停").
			Updates(map[string]any{
				"status":          "运行中",
				"backflow_due_at": nextDue,
			})
		if roomRes.Error != nil {
			return roomRes.Error
		}
		if roomRes.RowsAffected != 1 {
			return invalid("泵房锁停状态已变化")
		}

		testRes := httputil.ApplyPlantScope(tx.Model(&BackflowTest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", target.ID, target.PlantID, "不合格锁停").
			Updates(map[string]any{
				"status":           "已复核解锁",
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"reviewed_at":      at,
			})
		if testRes.Error != nil {
			return testRes.Error
		}
		if testRes.RowsAffected != 1 {
			return invalid("锁停记录状态已变化")
		}
		return nil
	})
}

func CreateFreqPlan(db *gorm.DB, row *FreqSavePlan) error {
	row.PlanNo = strings.TrimSpace(row.PlanNo)
	row.PeakStart = strings.TrimSpace(row.PeakStart)
	row.PeakEnd = strings.TrimSpace(row.PeakEnd)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.RoomID == 0 || row.PlanNo == "" || row.PeakStart == "" || row.PeakEnd == "" || row.Proposer == "" {
		return invalid("错峰变频方案信息不完整")
	}
	if row.PeakStart == row.PeakEnd {
		return invalid("高峰开始与结束时段不能相同")
	}
	if !finite(row.TargetPressureMpa) || row.TargetPressureMpa <= 0 || !finite(row.ExpectedSavePct) || row.ExpectedSavePct <= 0 || row.ExpectedSavePct > 100 {
		return invalid("目标压力或预计节能率参数无效")
	}
	row.ID = 0
	row.Status = "待批准"
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var room BoosterRoom
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoomID, row.PlantID).
			First(&room).Error; err != nil {
			return err
		}
		return tx.Create(row).Error
	})
}

func ApproveFreqPlan(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前批准人")
	}
	if !validEventTime(&at, time.Now()) {
		return invalid("批准时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var plan FreqSavePlan
		if err := httputil.ApplyPlantScope(tx.Model(&FreqSavePlan{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, id).Error; err != nil {
			return err
		}
		if plan.Status != "待批准" {
			return invalid("仅待批准方案可执行双签启用")
		}
		if sameActor(actorID, plan.ProposerUserID, approver, plan.Proposer) {
			return invalid("批准人与提议人必须为不同人员")
		}

		var room BoosterRoom
		if err := httputil.ApplyPlantScope(tx.Model(&BoosterRoom{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", plan.RoomID, plan.PlantID).
			First(&room).Error; err != nil {
			return err
		}
		if room.Status == "已锁停" {
			return invalid("已锁停泵房禁止启用错峰变频节能方案")
		}
		if room.BackflowDueAt != nil && (room.BackflowDueAt.Before(time.Now()) || room.BackflowDueAt.Before(at)) {
			return invalid("该泵房倒流防止器年检已超期，禁止启用错峰变频节能方案")
		}

		res := httputil.ApplyPlantScope(tx.Model(&FreqSavePlan{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, plan.PlantID, "待批准").
			Updates(map[string]any{
				"status":           "已启用",
				"approver":         approver,
				"approver_user_id": actorID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("错峰变频方案状态已变化")
		}
		return nil
	})
}
