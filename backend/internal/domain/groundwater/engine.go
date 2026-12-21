package groundwater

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
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var wellMu sync.Mutex

func recordLevel(db *gorm.DB, r *LevelLog) error {
	wellMu.Lock()
	defer wellMu.Unlock()
	if !finite(r.MeasuredDepthM) || r.MeasuredDepthM < 0 {
		return invalid("水位埋深须为有限非负数")
	}
	if r.ObservedAt.IsZero() {
		r.ObservedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var well MonitorWell
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", r.PlantID).First(&well, r.WellID).Error; err != nil {
			return err
		}
		r.AlertLevel = "正常"
		if r.MeasuredDepthM > well.ControlDepthM {
			r.AlertLevel = "超采红警"
			if well.Status != "限采锁定" {
				res := tx.Model(&MonitorWell{}).Where("id = ? AND plant_id = ? AND status <> ?", well.ID, r.PlantID, "限采锁定").Updates(map[string]any{"status": "限采锁定", "locked_at": r.ObservedAt})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return requestError{409, "机井状态已变化，请重试"}
				}
			}
		}
		r.ID = 0
		return tx.Create(r).Error
	})
}

func recordExtraction(db *gorm.DB, r *ExtractQuota) error {
	wellMu.Lock()
	defer wellMu.Unlock()
	if !finite(r.ExtractM3) || r.ExtractM3 <= 0 {
		return invalid("取水量须为有限正数")
	}
	if r.RecordedAt.IsZero() {
		r.RecordedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var well MonitorWell
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", r.PlantID).First(&well, r.WellID).Error; err != nil {
			return err
		}
		if well.Status == "限采锁定" {
			return invalid("机井处于限采锁定状态，禁止取水")
		}
		if !finite(well.UsedQuotaM3) || !finite(well.AnnualQuotaM3) || well.UsedQuotaM3+r.ExtractM3 > well.AnnualQuotaM3 {
			return invalid("取水量将超过年度配额")
		}
		used := httputil.Round2(well.UsedQuotaM3 + r.ExtractM3)
		res := tx.Model(&MonitorWell{}).Where("id = ? AND plant_id = ? AND status = ? AND used_quota_m3 = ? AND annual_quota_m3 >= ?", well.ID, r.PlantID, "正常取水", well.UsedQuotaM3, used).Update("used_quota_m3", used)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return requestError{409, "年度配额或机井状态已变化，请重试"}
		}
		r.ID = 0
		return tx.Create(r).Error
	})
}

func recordRecharge(db *gorm.DB, r *RechargeLog) error {
	if !finite(r.RechargeM3) || r.RechargeM3 <= 0 || !finite(r.TurbidityNTU) || r.TurbidityNTU < 0 {
		return invalid("回灌量和浊度数据无效")
	}
	if r.TurbidityNTU > 1.0 || !r.QualityPassed {
		return invalid("回灌水质未达标，禁止回灌")
	}
	if r.RechargedAt.IsZero() {
		r.RechargedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var well MonitorWell
		if err := tx.Where("plant_id = ?", r.PlantID).First(&well, r.WellID).Error; err != nil {
			return err
		}
		r.BalanceRatePct = 100
		if well.UsedQuotaM3 > 0 {
			r.BalanceRatePct = httputil.Round2(r.RechargeM3 / well.UsedQuotaM3 * 100)
		}
		r.ID = 0
		return tx.Create(r).Error
	})
}

func unfreezeWell(db *gorm.DB, id uint, approver, operator string) error {
	wellMu.Lock()
	defer wellMu.Unlock()
	approver = strings.TrimSpace(approver)
	operator = strings.TrimSpace(operator)
	if approver == "" || strings.EqualFold(approver, operator) {
		return invalid("审批人须填写且不得与操作人为同一人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var well MonitorWell
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&well, id).Error; err != nil {
			return err
		}
		if well.Status != "限采锁定" {
			return requestError{409, "机井当前未锁定，不能重复解封"}
		}
		if well.LockedAt == nil {
			return invalid("锁定时间缺失，无法核验回升记录")
		}
		var count int64
		if err := tx.Model(&LevelLog{}).Where("plant_id = ? AND well_id = ? AND alert_level = ? AND observed_at > ?", well.PlantID, well.ID, "正常", *well.LockedAt).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return invalid("缺少锁定后水位回升达标记录，不能解封")
		}
		res := tx.Model(&MonitorWell{}).Where("id = ? AND status = ?", id, "限采锁定").Updates(map[string]any{"status": "正常取水", "locked_at": nil})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return requestError{409, "机井状态已变化，不能重复解封"}
		}
		return nil
	})
}
