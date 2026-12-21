package ruralmeter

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

const nrwAlertThresholdPct = 25.0

var (
	writeMu          sync.Mutex
	periodMonthRegex = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func validPeriodMonth(m string) bool { return periodMonthRegex.MatchString(strings.TrimSpace(m)) }

func validEventTime(t *time.Time) bool {
	return t == nil || (!t.IsZero() && !t.After(time.Now().Add(time.Minute)))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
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

func createVillage(db *gorm.DB, row *VillageMeter) error {
	row.VillageCode = strings.TrimSpace(row.VillageCode)
	row.TownName = strings.TrimSpace(row.TownName)
	row.VillageName = strings.TrimSpace(row.VillageName)
	row.MasterMeterNo = strings.TrimSpace(row.MasterMeterNo)
	if row.PlantID == 0 || row.VillageCode == "" || row.TownName == "" || row.VillageName == "" || row.MasterMeterNo == "" || row.HouseholdCount < 0 {
		return invalid("村级供水总分表台账参数无效")
	}
	row.ID = 0
	row.Status = "在用"
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("村级总表编码已存在")
		}
		return err
	}
	return nil
}

func createNrwLog(db *gorm.DB, row *VillageNrwLog) error {
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.VillageID == 0 || row.LogNo == "" || !validPeriodMonth(row.PeriodMonth) || row.Operator == "" {
		return invalid("产销差核算参数无效")
	}
	if !finite(row.SupplyM3) || !finite(row.BilledM3) {
		return invalid("供水量须大于0，计费水量须介于0与供水量之间")
	}
	row.SupplyM3 = httputil.Round2(row.SupplyM3)
	row.BilledM3 = httputil.Round2(row.BilledM3)
	if row.SupplyM3 <= 0 || row.BilledM3 < 0 || row.BilledM3 > row.SupplyM3 {
		return invalid("供水量须大于0，计费水量须介于0与供水量之间")
	}
	if row.RecordedAt != nil && !validEventTime(row.RecordedAt) {
		return invalid("核算记录时间不得晚于当前时间")
	}
	if row.RecordedAt == nil {
		now := time.Now()
		row.RecordedAt = &now
	}

	row.ID = 0
	row.NrwPct = httputil.Round2((row.SupplyM3 - row.BilledM3) / row.SupplyM3 * 100)
	row.HighAlert = row.NrwPct > nrwAlertThresholdPct
	if row.HighAlert {
		row.Status = "超差待复核"
	} else {
		row.Status = "正常"
	}
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewNote = ""
	row.ReviewedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var village VillageMeter
		if err := httputil.ApplyPlantScope(tx.Model(&VillageMeter{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&village, "id = ? AND plant_id = ?", row.VillageID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属村级总表不存在或不属于当前厂站")
			}
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("产销差核算单号已存在")
			}
			return err
		}
		return nil
	})
}

func reviewNrwLog(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, reviewNote string, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	reviewNote = strings.TrimSpace(reviewNote)
	if reviewer == "" {
		return invalid("无法识别当前复核人")
	}
	if reviewNote == "" {
		return invalid("超差红牌复核必须填写归因说明")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("复核时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row VillageNrwLog
		if err := httputil.ApplyPlantScope(tx.Model(&VillageNrwLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.Status != "超差待复核" {
			return invalid("仅超差待复核记录支持复核归因")
		}
		if sameActor(reviewerID, row.OperatorUserID, reviewer, row.Operator) {
			return invalid("复核人与核算填报人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&VillageNrwLog{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "超差待复核").
			Updates(map[string]any{
				"status":           "已复核归因",
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"review_note":      reviewNote,
				"reviewed_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("产销差记录状态已变化")
		}
		return nil
	})
}

func createRelief(db *gorm.DB, row *HardshipRelief) error {
	row.ReliefNo = strings.TrimSpace(row.ReliefNo)
	row.HouseholdNo = strings.TrimSpace(row.HouseholdNo)
	row.HouseholdName = strings.TrimSpace(row.HouseholdName)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.ReliefType = strings.TrimSpace(row.ReliefType)
	row.Applicant = strings.TrimSpace(row.Applicant)

	if row.PlantID == 0 || row.ReliefNo == "" || row.HouseholdNo == "" || row.HouseholdName == "" || !validPeriodMonth(row.PeriodMonth) || row.Applicant == "" {
		return invalid("水费减免申请参数无效")
	}
	if row.ReliefType != "低保" && row.ReliefType != "特困" && row.ReliefType != "重残" {
		return invalid("减免类别仅支持低保、特困或重残")
	}
	if !finite(row.AmountYuan) {
		return invalid("减免金额必须大于0")
	}
	row.AmountYuan = httputil.Round2(row.AmountYuan)
	if row.AmountYuan <= 0 {
		return invalid("减免金额必须大于0")
	}

	row.ID = 0
	row.Status = "待核销"
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("该户当月已登记水费减免或减免单号重复")
		}
		return err
	}
	return nil
}

func verifyRelief(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前核销复核人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("核销时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row HardshipRelief
		if err := httputil.ApplyPlantScope(tx.Model(&HardshipRelief{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.Status != "待核销" {
			return invalid("减免单已核销或状态已变化")
		}
		if sameActor(reviewerID, row.ApplicantUserID, reviewer, row.Applicant) {
			return invalid("核销复核人与申请人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&HardshipRelief{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待核销").
			Updates(map[string]any{
				"status":           "已核销",
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"verified_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("减免单状态已变化")
		}
		return nil
	})
}

func createPowerSubsidy(db *gorm.DB, row *PowerSubsidy) error {
	row.SubNo = strings.TrimSpace(row.SubNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.PlantID == 0 || row.SubNo == "" || !validPeriodMonth(row.PeriodMonth) || row.Creator == "" {
		return invalid("优惠电价补贴申报参数无效")
	}
	if !finite(row.PowerKwh) || !finite(row.NormalFeeYuan) || !finite(row.SubsidyYuan) {
		return invalid("用电量、原电费须大于0，且补贴金额须大于0且不超过原电费")
	}
	row.PowerKwh = httputil.Round2(row.PowerKwh)
	row.NormalFeeYuan = httputil.Round2(row.NormalFeeYuan)
	row.SubsidyYuan = httputil.Round2(row.SubsidyYuan)
	if row.PowerKwh <= 0 || row.NormalFeeYuan <= 0 || row.SubsidyYuan <= 0 || row.SubsidyYuan > row.NormalFeeYuan {
		return invalid("用电量、原电费须大于0，且补贴金额须大于0且不超过原电费")
	}

	row.ID = 0
	row.Status = "待审批"
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var nrwCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&VillageNrwLog{}), "plant_id", []uint{row.PlantID}).
			Where("period_month = ?", row.PeriodMonth).
			Count(&nrwCount).Error; err != nil {
			return err
		}
		if nrwCount == 0 {
			return invalid("该厂站当月尚无村级产销差核算记录，禁止申报优惠电价补贴")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("优惠电价补贴单号已存在")
			}
			return err
		}
		return nil
	})
}

func approvePowerSubsidy(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, at time.Time) error {
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前审批拨付人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("拨付审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row PowerSubsidy
		if err := httputil.ApplyPlantScope(tx.Model(&PowerSubsidy{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.Status != "待审批" {
			return invalid("电价补贴单已拨付或状态已变化")
		}
		if sameActor(approverID, row.CreatorUserID, approver, row.Creator) {
			return invalid("审批拨付人与申报人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&PowerSubsidy{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待审批").
			Updates(map[string]any{
				"status":           "已拨付",
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("电价补贴单状态已变化")
		}
		return nil
	})
}
