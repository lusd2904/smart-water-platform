package ruralsewage

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func finite(v float64) bool    { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func createInspect(db *gorm.DB, row *SiteInspectLog) error {
	if !finite(row.EffluentCod) || !finite(row.EffluentNh3n) || row.EffluentCod < 0 || row.EffluentNh3n < 0 {
		return invalid("出水检测数值无效")
	}
	row.Passed = row.PowerOnline && row.EffluentCod <= 60 && row.EffluentNh3n <= 15
	now := time.Now()
	if row.InspectedAt == nil || row.InspectedAt.IsZero() {
		row.InspectedAt = &now
	} else if row.InspectedAt.After(now.Add(time.Minute)) {
		return invalid("巡检时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var site RuralSewageSite
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&site, "id = ? AND plant_id = ?", row.SiteID, row.PlantID).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		if !row.Passed {
			res := httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ?", site.ID, row.PlantID).Update("status", "停运整改")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("站点状态更新冲突")
			}
		}
		return nil
	})
}
func createDeduction(db *gorm.DB, row *VendorDeduction) error {
	month, err := time.Parse("2006-01", row.PeriodMonth)
	if err != nil || month.Format("2006-01") != row.PeriodMonth {
		return invalid("结算月份格式应为 YYYY-MM")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var site RuralSewageSite
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&site, "id = ? AND plant_id = ?", row.SiteID, row.PlantID).Error; err != nil {
			return err
		}
		start, end := month, month.AddDate(0, 1, 0)
		var count int64
		if err := tx.Model(&SiteInspectLog{}).Where("plant_id = ? AND site_id = ? AND passed = ? AND inspected_at >= ? AND inspected_at < ?", row.PlantID, row.SiteID, false, start, end).Count(&count).Error; err != nil {
			return err
		}
		row.BaseFeeYuan = site.MonthlyFeeYuan
		row.FailCount = int(count)
		row.DeductYuan = math.Min(site.MonthlyFeeYuan, round2(float64(count)*site.MonthlyFeeYuan*0.15))
		row.PayableYuan = round2(site.MonthlyFeeYuan - row.DeductYuan)
		row.Status = "待复核"
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.SettledAt = nil
		return tx.Create(row).Error
	})
}
func settleDeduction(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row VendorDeduction
		if err := httputil.ApplyPlantScope(tx.Model(&VendorDeduction{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待复核" {
			return invalid("扣款记录已处理")
		}
		if sameActor(actorID, row.CalculatorUserID, reviewer, row.Calculator) {
			return invalid("复核人与核算人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&VendorDeduction{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待复核").Updates(map[string]any{"status": "已结算", "reviewer": reviewer, "reviewer_user_id": actorID, "settled_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("扣款记录状态已变化，请刷新后重试")
		}
		return nil
	})
}
func createResume(db *gorm.DB, row *SiteResumeOrder) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var site RuralSewageSite
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&site, "id = ? AND plant_id = ?", row.SiteID, row.PlantID).Error; err != nil {
			return err
		}
		if site.Status != "停运整改" {
			return invalid("仅停运整改站点可申请复运")
		}
		row.Status = "待复核"
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		return tx.Create(row).Error
	})
}
func approveResume(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row SiteResumeOrder
		if err := httputil.ApplyPlantScope(tx.Model(&SiteResumeOrder{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待复核" {
			return invalid("复运申请已处理")
		}
		if sameActor(actorID, row.ApplicantUserID, approver, row.Applicant) {
			return invalid("审批人与申请人必须不同")
		}
		var site RuralSewageSite
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&site, "id = ? AND plant_id = ?", row.SiteID, row.PlantID).Error; err != nil {
			return err
		}
		if site.Status != "停运整改" {
			return invalid("站点状态已变化，无法复运")
		}
		var latestFail SiteInspectLog
		q := tx.Where("plant_id = ? AND site_id = ? AND passed = ? AND inspected_at IS NOT NULL", row.PlantID, row.SiteID, false).Order("inspected_at DESC, id DESC")
		if err := q.First(&latestFail).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var retest SiteInspectLog
		if err := tx.Where("plant_id = ? AND site_id = ? AND passed = ? AND inspected_at IS NOT NULL", row.PlantID, row.SiteID, true).Order("inspected_at DESC, id DESC").First(&retest).Error; err != nil {
			return invalid("缺少合格复检记录")
		}
		if latestFail.ID == 0 || latestFail.InspectedAt == nil || retest.InspectedAt == nil || !retest.InspectedAt.After(*latestFail.InspectedAt) {
			return invalid("复检时间必须晚于最近一次不合格巡检")
		}
		if sameActor(actorID, retest.InspectorUserID, approver, retest.Inspector) {
			return invalid("审批人与通过复检巡检人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&SiteResumeOrder{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待复核").Updates(map[string]any{"status": "已复运", "approver": approver, "approver_user_id": actorID, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("复运申请状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&RuralSewageSite{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", site.ID, row.PlantID, "停运整改").Update("status", "正常运行")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("站点状态已变化，无法复运")
		}
		return nil
	})
}
