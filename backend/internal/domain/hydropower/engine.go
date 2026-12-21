package hydropower

import (
	"errors"
	"math"
	"net/http"
	"regexp"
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

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var (
	writeMu          sync.Mutex
	periodMonthRegex = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

// EnsureSchema 初始化生态水电与上网电费核销领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&HydroUnit{}, &EcoFlowCheck{}, &PowerGenBill{}, &UnitResumeReq{})
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func validPeriodMonth(m string) bool { return periodMonthRegex.MatchString(strings.TrimSpace(m)) }

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

const (
	maxGenKwh     = 1e12
	maxTariffYuan = 1e6
)

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "error 1062") ||
		strings.Contains(msg, "duplicate key")
}

// CreateUnit 登记水库小水电/生态机组台账。
func CreateUnit(db *gorm.DB, row *HydroUnit) error {
	if db == nil || row == nil {
		return invalid("机组参数无效")
	}
	row.UnitCode = strings.TrimSpace(row.UnitCode)
	row.UnitName = strings.TrimSpace(row.UnitName)
	if row.PlantID == 0 || row.UnitCode == "" || row.UnitName == "" {
		return invalid("归属厂站、机组编码与机组名称均为必填")
	}
	if !finite(row.RatedKw) || row.RatedKw <= 0 {
		return invalid("装机额定功率必须大于 0")
	}
	if !finite(row.MinEcoFlowM3s) || row.MinEcoFlowM3s <= 0 {
		return invalid("最小生态基流红线必须大于 0")
	}
	row.ID = 0
	row.LastLockID = 0
	row.LastLockAt = nil
	row.Status = StatusUnitNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("机组编码已存在")
		}
		return err
	}
	return nil
}

// CreateEcoCheck 登记生态基流实测记录，低于生态基流下限时事务内自动触发红线锁机。
func CreateEcoCheck(db *gorm.DB, row *EcoFlowCheck, now time.Time) error {
	if db == nil || row == nil {
		return invalid("生态基流检测参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	row.CheckNo = strings.TrimSpace(row.CheckNo)
	row.Checker = strings.TrimSpace(row.Checker)
	if row.PlantID == 0 || row.UnitID == 0 || row.CheckNo == "" {
		return invalid("归属厂站、机组与检测单号均为必填")
	}
	if row.CheckerUserID == 0 || row.Checker == "" {
		return invalid("无法识别当前检测人")
	}
	if !finite(row.ActualFlowM3s) || row.ActualFlowM3s < 0 {
		return invalid("实测下泄流量必须为大于等于 0 的有效数值")
	}
	if row.CheckedAt == nil || row.CheckedAt.IsZero() {
		t := now
		row.CheckedAt = &t
	} else {
		if isFuture(row.CheckedAt, now) {
			return invalid("生态基流检测时间不得晚于当前时间")
		}
		t := row.CheckedAt.UTC()
		row.CheckedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var unit HydroUnit
		if err := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", row.UnitID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.Passed = row.ActualFlowM3s >= unit.MinEcoFlowM3s
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("生态基流检测单号已存在")
			}
			return err
		}

		if !row.Passed {
			lockID := row.ID
			if unit.LastLockID > lockID {
				lockID = unit.LastLockID
			}
			lockAt := row.CheckedAt.UTC()
			if unit.LastLockAt != nil && unit.LastLockAt.UTC().After(lockAt) {
				lockAt = unit.LastLockAt.UTC()
			}
			up := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ?", unit.ID, row.PlantID).
				Updates(map[string]any{
					"status":       StatusUnitLocked,
					"last_lock_id": lockID,
					"last_lock_at": &lockAt,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return conflict("机组生态红线锁机状态更新冲突")
			}
		}
		return nil
	})
}

// CreateGeneration 登记月度上网发电量与电费结算记录（锁机/检修禁发，同厂同机组同月唯一防重）。
func CreateGeneration(db *gorm.DB, row *PowerGenBill) error {
	if db == nil || row == nil {
		return invalid("发电结算参数无效")
	}
	row.BillNo = strings.TrimSpace(row.BillNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.UnitID == 0 || row.BillNo == "" || !validPeriodMonth(row.PeriodMonth) {
		return invalid("归属厂站、机组、结算单号与结算月份（YYYY-MM）均为必填")
	}
	if row.OperatorUserID == 0 || row.Operator == "" {
		return invalid("无法识别当前结算经办人")
	}
	if !finite(row.GenKwh) || row.GenKwh <= 0 || row.GenKwh > maxGenKwh {
		return invalid("上网发电量必须大于 0 且不超过合理上限")
	}
	if !finite(row.TariffYuan) || row.TariffYuan <= 0 || row.TariffYuan > maxTariffYuan {
		return invalid("上网电价必须大于 0 且不超过合理上限")
	}
	rawSettle := row.GenKwh * row.TariffYuan
	if math.IsInf(rawSettle, 0) || math.IsNaN(rawSettle) {
		return invalid("结算电费计算溢出，请核对发电量与电价")
	}
	settleYuan := httputil.Round2(rawSettle)
	if !finite(settleYuan) || settleYuan <= 0 {
		return invalid("结算电费金额舍入后必须大于 0")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var unit HydroUnit
		if err := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", row.UnitID, row.PlantID).Error; err != nil {
			return err
		}
		switch unit.Status {
		case StatusUnitLocked:
			return invalid("机组处于生态红线锁机状态，禁止新增发电调度结算记录")
		case StatusUnitMaint:
			return invalid("机组处于检修停运状态，禁止新增发电调度结算记录")
		case StatusUnitNormal:
		default:
			return invalid("机组当前非正常发电状态，禁止新增发电调度结算记录")
		}

		row.ID = 0
		row.SettleYuan = settleYuan
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.Status = StatusBillPending
		row.VerifiedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该机组当月已存在上网发电结算记录或结算单号重复")
			}
			return err
		}
		return nil
	})
}

// VerifyGeneration 执行上网电费结算异人双签核销。
func VerifyGeneration(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewerID == 0 || reviewer == "" {
		return invalid("无法识别当前核销复核人")
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var bill PowerGenBill
		if err := httputil.ApplyPlantScope(tx.Model(&PowerGenBill{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, "id = ?", id).Error; err != nil {
			return err
		}
		if bill.Status != StatusBillPending {
			return invalid("发电结算单已核销或状态已变化")
		}
		if sameActor(reviewerID, bill.OperatorUserID, reviewer, bill.Operator) {
			return invalid("电费核销复核人与结算经办人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&PowerGenBill{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", bill.ID, bill.PlantID, StatusBillPending).
			Updates(map[string]any{
				"status":           StatusBillVerified,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"verified_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("发电结算单状态已变化，无法重复核销")
		}
		return nil
	})
}

// CreateResume 提交生态基流恢复复机申请。
func CreateResume(db *gorm.DB, row *UnitResumeReq) error {
	if db == nil || row == nil {
		return invalid("复机申请参数无效")
	}
	row.ResumeNo = strings.TrimSpace(row.ResumeNo)
	row.RectifyNote = strings.TrimSpace(row.RectifyNote)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.UnitID == 0 || row.ResumeNo == "" || row.RectifyNote == "" {
		return invalid("归属厂站、机组、复机单号与生态整改说明均为必填")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前复机申请人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var unit HydroUnit
		if err := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", row.UnitID, row.PlantID).Error; err != nil {
			return err
		}
		if unit.Status != StatusUnitLocked {
			return invalid("仅处于生态红线锁机状态的机组允许提交复机申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = StatusResumePending
		row.ApprovedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("复机申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveResume 执行生态基流恢复复机异人双签审批与原子解锁。
func ApproveResume(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前复机审批人")
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var req UnitResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&UnitResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ?", id).Error; err != nil {
			return err
		}
		if req.Status != StatusResumePending {
			return invalid("复机申请单已审批或状态已变化")
		}
		if sameActor(approverID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("复机审批人与复机申请人必须为不同人员")
		}

		var unit HydroUnit
		if err := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", req.UnitID, req.PlantID).Error; err != nil {
			return err
		}
		if unit.Status != StatusUnitLocked {
			return invalid("仅处于生态红线锁机状态的机组可办理复机审批")
		}
		if unit.LastLockID == 0 || unit.LastLockAt == nil || unit.LastLockAt.IsZero() {
			return invalid("缺少有效的生态红线锁机基线记录")
		}
		lockAt := unit.LastLockAt.UTC()

		var latestCheck EcoFlowCheck
		if err := httputil.ApplyPlantScope(tx.Model(&EcoFlowCheck{}), "plant_id", plantIDs).
			Where("plant_id = ? AND unit_id = ? AND checked_at > ? AND id > ?",
				req.PlantID, req.UnitID, lockAt, unit.LastLockID).
			Order("checked_at DESC, id DESC").
			First(&latestCheck).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("锁机后尚无合格的生态基流复核记录，禁止复机解锁")
			}
			return err
		}
		if latestCheck.CheckedAt == nil || !latestCheck.CheckedAt.UTC().After(lockAt) || latestCheck.ID <= unit.LastLockID {
			return invalid("锁机后尚无合格的生态基流复核记录，禁止复机解锁")
		}
		if isFuture(latestCheck.CheckedAt, now) {
			return invalid("生态基流复核记录时间异常晚于当前时间，禁止复机解锁")
		}
		if !latestCheck.Passed {
			return invalid("锁机后最新一次生态基流复核未达标，禁止复机解锁")
		}
		if sameActor(approverID, latestCheck.CheckerUserID, approver, latestCheck.Checker) {
			return invalid("复机审批人与生态基流合格复核检测人必须为不同人员")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&UnitResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(map[string]any{
				"status":           StatusResumeApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("复机申请单状态已变化，无法重复审批")
		}

		resUnit := httputil.ApplyPlantScope(tx.Model(&HydroUnit{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?", unit.ID, req.PlantID, StatusUnitLocked, unit.LastLockID).
			Updates(map[string]any{
				"status": StatusUnitNormal,
			})
		if resUnit.Error != nil {
			return resUnit.Error
		}
		if resUnit.RowsAffected != 1 {
			return conflict("机组复机状态更新冲突")
		}
		return nil
	})
}
