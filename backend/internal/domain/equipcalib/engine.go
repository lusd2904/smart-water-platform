package equipcalib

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

const (
	StatusMeterActive   = "在用有效"
	StatusMeterLocked   = "偏差锁数"
	StatusMeterDisabled = "已停用"

	StatusSolInStock  = "在库"
	StatusSolExpired  = "过期冻结"
	StatusSolDepleted = "耗尽"

	StatusUnlockPending  = "待双签"
	StatusUnlockApproved = "已解锁"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: 400, message: msg} }
func forbidden(msg string) error { return requestError{code: 403, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 确保在线仪表比对校准领域数据表存在。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&OnlineMeter{}, &CalibSolution{}, &CompareRecord{}, &MeterUnlock{})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validParamType(s string) bool {
	switch strings.TrimSpace(s) {
	case "浊度", "余氯", "COD", "氨氮", "电磁流量":
		return true
	default:
		return false
	}
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func solutionInitialStatus(stockMl float64, expiryAt *time.Time, now time.Time) string {
	if expiryAt != nil && !expiryAt.IsZero() && !expiryAt.After(now) {
		return StatusSolExpired
	}
	if stockMl <= 1e-9 {
		return StatusSolDepleted
	}
	return StatusSolInStock
}

// CreateMeter 新增在线仪表档案（强制初始为在用有效，忽略伪造状态与锁定字段）。
func CreateMeter(db *gorm.DB, row *OnlineMeter) error {
	if db == nil || row == nil {
		return invalid("仪表参数无效")
	}
	row.MeterCode = strings.TrimSpace(row.MeterCode)
	row.MeterName = strings.TrimSpace(row.MeterName)
	row.ParamType = strings.TrimSpace(row.ParamType)
	if row.PlantID == 0 || row.MeterCode == "" || row.MeterName == "" || !validParamType(row.ParamType) {
		return invalid("在线仪表基础信息无效")
	}
	if !finite(row.MaxErrPct) || row.MaxErrPct <= 0 || row.MaxErrPct > 100 {
		return invalid("允许最大偏差百分比须在 (0, 100] 范围内")
	}
	if row.CalibDueAt != nil && row.CalibDueAt.IsZero() {
		row.CalibDueAt = nil
	}
	row.ID = 0
	row.LastLockID = 0
	row.LastLockAt = nil
	row.Status = StatusMeterActive
	return db.Create(row).Error
}

// CreateSolution 新增标液参比溶液台账。
func CreateSolution(db *gorm.DB, row *CalibSolution) error {
	if db == nil || row == nil {
		return invalid("标液参数无效")
	}
	row.LotNo = strings.TrimSpace(row.LotNo)
	row.SolutionName = strings.TrimSpace(row.SolutionName)
	row.ParamType = strings.TrimSpace(row.ParamType)
	if row.PlantID == 0 || row.LotNo == "" || row.SolutionName == "" || !validParamType(row.ParamType) {
		return invalid("标液参比溶液基础信息无效")
	}
	if !finite(row.StockMl) || row.StockMl < 0 {
		return invalid("标液库存量不能为负数")
	}
	if row.ExpiryAt == nil || row.ExpiryAt.IsZero() {
		return invalid("标液有效期截止时间不能为空")
	}
	row.ID = 0
	row.StockMl = httputil.Round3(row.StockMl)
	row.Status = solutionInitialStatus(row.StockMl, row.ExpiryAt, time.Now())
	return db.Create(row).Error
}

// ConsumeSolution 核销标液库存：过期先落库冻结并拒绝；有效标液通过条件原子更新防止负库存，归零置耗尽。
func ConsumeSolution(db *gorm.DB, id uint, plantIDs []uint, useMl float64) error {
	if db == nil || id == 0 {
		return invalid("标液编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	if !finite(useMl) || useMl <= 0 {
		return invalid("领用核销量必须大于 0")
	}
	useMl = httputil.Round3(useMl)
	if useMl <= 0 {
		return invalid("领用核销量必须大于 0")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var sol CalibSolution
		if e := httputil.ApplyPlantScope(tx.Model(&CalibSolution{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sol, "id = ?", id).Error; e != nil {
			return e
		}
		now := time.Now()
		if sol.ExpiryAt != nil && !sol.ExpiryAt.IsZero() && !sol.ExpiryAt.After(now) {
			if sol.Status != StatusSolExpired {
				if e := httputil.ApplyPlantScope(tx.Model(&CalibSolution{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ?", sol.ID, sol.PlantID).
					Update("status", StatusSolExpired).Error; e != nil {
					return e
				}
			}
			blocked = invalid("标液已超过有效期并冻结，禁止领用核销")
			return nil
		}
		if sol.Status == StatusSolExpired {
			return invalid("标液处于过期冻结状态，禁止领用核销")
		}
		if sol.Status != StatusSolInStock {
			return invalid("标液当前状态不可领用")
		}
		if sol.StockMl+1e-9 < useMl {
			return invalid("标液库存不足，禁止负库存核销")
		}
		newStock := httputil.Round3(sol.StockMl - useMl)
		nextStatus := StatusSolInStock
		if newStock <= 1e-9 {
			newStock = 0
			nextStatus = StatusSolDepleted
		}

		res := httputil.ApplyPlantScope(tx.Model(&CalibSolution{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND stock_ml + 1e-9 >= ?", sol.ID, sol.PlantID, StatusSolInStock, useMl).
			Updates(map[string]any{
				"stock_ml": newStock,
				"status":   nextStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("标液库存不足或状态已变化")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}

// CreateCompare 录入在线与实验室比对记录，服务端自动计算偏差并在超差时原子锁数。
func CreateCompare(db *gorm.DB, row *CompareRecord) error {
	if db == nil || row == nil {
		return invalid("比对记录参数无效")
	}
	row.CompareNo = strings.TrimSpace(row.CompareNo)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.MeterID == 0 || row.CompareNo == "" || row.Operator == "" {
		return invalid("比对记录基础信息不完整")
	}
	if !finite(row.OnlineVal) || !finite(row.LabVal) || row.OnlineVal < 0 || row.LabVal <= 0 {
		return invalid("实验室参比值必须大于 0 且在线读数不得为负")
	}
	now := time.Now()
	if row.ComparedAt == nil || row.ComparedAt.IsZero() {
		t := now
		row.ComparedAt = &t
	} else if row.ComparedAt.After(now.Add(time.Minute)) {
		return invalid("比对时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var meter OnlineMeter
		if e := httputil.ApplyPlantScope(tx.Model(&OnlineMeter{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&meter, "id = ? AND plant_id = ?", row.MeterID, row.PlantID).Error; e != nil {
			return e
		}
		if meter.Status == StatusMeterDisabled {
			return invalid("已停用仪表禁止录入比对记录")
		}

		errPct := httputil.Round2(math.Abs(row.OnlineVal-row.LabVal) / row.LabVal * 100)
		row.ID = 0
		row.ErrPct = errPct
		row.Passed = errPct <= meter.MaxErrPct

		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if !row.Passed {
			lockAt := *row.ComparedAt
			if meter.LastLockAt != nil && meter.LastLockAt.After(lockAt) {
				lockAt = *meter.LastLockAt
			}
			lockID := row.ID
			if meter.LastLockID > lockID {
				lockID = meter.LastLockID
			}
			res := httputil.ApplyPlantScope(tx.Model(&OnlineMeter{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status <> ?", meter.ID, row.PlantID, StatusMeterDisabled).
				Updates(map[string]any{
					"status":       StatusMeterLocked,
					"last_lock_id": lockID,
					"last_lock_at": &lockAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("仪表锁数状态更新冲突")
			}
		}
		return nil
	})
}

// CreateUnlock 发起偏差锁数仪表整改复测解锁申请。
func CreateUnlock(db *gorm.DB, row *MeterUnlock) error {
	if db == nil || row == nil {
		return invalid("解锁申请参数无效")
	}
	row.UnlockNo = strings.TrimSpace(row.UnlockNo)
	row.RectifyNote = strings.TrimSpace(row.RectifyNote)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.MeterID == 0 || row.UnlockNo == "" || row.RectifyNote == "" || row.Applicant == "" {
		return invalid("解锁申请单号、仪表、整改说明与申请人均不能为空")
	}
	row.ID = 0
	row.Status = StatusUnlockPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var meter OnlineMeter
		if e := httputil.ApplyPlantScope(tx.Model(&OnlineMeter{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&meter, "id = ? AND plant_id = ?", row.MeterID, row.PlantID).Error; e != nil {
			return e
		}
		if meter.Status != StatusMeterLocked {
			return invalid("仅偏差锁数状态的仪表允许发起复测解锁申请")
		}
		return tx.Create(row).Error
	})
}

// ApproveUnlock 异人双签审批解锁：校验偏差锁数状态、锁数后严格单调合格复测、异人三方约束与事务条件原子更新。
func ApproveUnlock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("解锁申请单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前审批人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var unlock MeterUnlock
		if e := httputil.ApplyPlantScope(tx.Model(&MeterUnlock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unlock, "id = ?", id).Error; e != nil {
			return e
		}
		if unlock.Status != StatusUnlockPending {
			return invalid("解锁单当前状态不可审批")
		}
		if sameActor(approverUserID, unlock.ApplicantUserID, approver, unlock.Applicant) {
			return invalid("双签审批人必须与解锁申请人不同")
		}

		var meter OnlineMeter
		if e := httputil.ApplyPlantScope(tx.Model(&OnlineMeter{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&meter, "id = ? AND plant_id = ?", unlock.MeterID, unlock.PlantID).Error; e != nil {
			return e
		}
		if meter.Status != StatusMeterLocked || meter.LastLockAt == nil || meter.LastLockID == 0 {
			return invalid("仪表当前非偏差锁数状态，禁止执行解锁")
		}

		var passCompare CompareRecord
		e := httputil.ApplyPlantScope(tx.Model(&CompareRecord{}), "plant_id", plantIDs).
			Where("plant_id = ? AND meter_id = ? AND passed = ? AND compared_at > ? AND id > ?",
				unlock.PlantID, unlock.MeterID, true, *meter.LastLockAt, meter.LastLockID).
			Order("id DESC").
			First(&passCompare).Error
		if e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return invalid("缺少锁数后的合格复测比对记录，禁止解锁")
			}
			return e
		}
		if sameActor(approverUserID, passCompare.OperatorUserID, approver, passCompare.Operator) {
			return invalid("双签审批人必须与合格复测比对操作人不同")
		}

		res := httputil.ApplyPlantScope(tx.Model(&MeterUnlock{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", unlock.ID, unlock.PlantID, StatusUnlockPending).
			Updates(map[string]any{
				"status":           StatusUnlockApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("解锁单状态已变化")
		}

		res = httputil.ApplyPlantScope(tx.Model(&OnlineMeter{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", meter.ID, unlock.PlantID, StatusMeterLocked).
			Update("status", StatusMeterActive)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("仪表状态已变化")
		}
		return nil
	})
}
