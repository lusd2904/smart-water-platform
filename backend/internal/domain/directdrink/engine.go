package directdrink

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var unlockMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func judgeQuality(q *QualityTest) error {
	values := []float64{q.TurbidityNTU, q.BacteriaCFU, q.TotalColiform, q.PH, q.OxygenMgL}
	for _, v := range values {
		if !finite(v) || v < 0 {
			return invalid("水质指标须为有限非负数")
		}
	}
	if strings.TrimSpace(q.Tester) == "" {
		return invalid("化验员不能为空")
	}
	var failures []string
	if q.TurbidityNTU > 0.5 {
		failures = append(failures, "浑浊度超过0.5 NTU")
	}
	if q.BacteriaCFU > 50 {
		failures = append(failures, "细菌总数超过50 CFU")
	}
	if q.TotalColiform != 0 {
		failures = append(failures, "总大肠菌群不为零")
	}
	if q.PH < 6.5 || q.PH > 8.5 {
		failures = append(failures, "pH不在6.5至8.5范围")
	}
	if q.OxygenMgL > 2.0 {
		failures = append(failures, "耗氧量超过2.0 mg/L")
	}
	q.Passed = len(failures) == 0
	q.FailReason = strings.Join(failures, "；")
	if q.TestedAt.IsZero() {
		q.TestedAt = time.Now()
	}
	return nil
}

func recordQuality(db *gorm.DB, q *QualityTest) error {
	unlockMu.Lock()
	defer unlockMu.Unlock()
	if err := judgeQuality(q); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var s DrinkStation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", q.PlantID).First(&s, q.StationID).Error; err != nil {
			return err
		}
		q.ID = 0
		if err := tx.Create(q).Error; err != nil {
			return err
		}
		if q.Passed {
			return nil
		}
		return tx.Model(&DrinkStation{}).Where("id = ? AND plant_id = ?", s.ID, q.PlantID).Updates(map[string]any{"status": "停水冲洗锁定", "locked_at": q.TestedAt, "lock_reason": q.FailReason}).Error
	})
}

func normalizedName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func unlockStation(db *gorm.DB, id uint, approver string) error {
	unlockMu.Lock()
	defer unlockMu.Unlock()
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("复供审批人不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var s DrinkStation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; err != nil {
			return err
		}
		if s.Status != "停水冲洗锁定" {
			return requestError{409, "机房未处于停水锁定状态，不能重复解锁"}
		}
		if s.LockedAt == nil {
			return invalid("机房缺少停水锁定时间")
		}
		var lockTest QualityTest
		if err := tx.Where("plant_id = ? AND station_id = ? AND passed = ? AND tested_at = ?", s.PlantID, s.ID, false, *s.LockedAt).Order("id DESC").First(&lockTest).Error; err == nil {
			if strings.EqualFold(approver, strings.TrimSpace(lockTest.Tester)) {
				return invalid("复供审批人不得与触发停水锁定的化验员相同")
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var tests []QualityTest
		if err := tx.Where("plant_id = ? AND station_id = ? AND passed = ? AND tested_at > ?", s.PlantID, s.ID, true, *s.LockedAt).Order("tested_at ASC, id ASC").Find(&tests).Error; err != nil {
			return err
		}
		people := map[string]struct{}{}
		for _, t := range tests {
			if n := normalizedName(t.Tester); n != "" {
				people[n] = struct{}{}
			}
		}
		if len(people) < 2 {
			return invalid("停水后须有两名不同化验员完成合格复检")
		}
		for _, t := range tests {
			if strings.EqualFold(approver, strings.TrimSpace(t.Tester)) {
				return invalid("复供审批人不得与本次复检化验员相同")
			}
		}
		res := tx.Model(&DrinkStation{}).Where("id = ? AND status = ?", s.ID, "停水冲洗锁定").Updates(map[string]any{"status": "正常供水", "locked_at": nil, "lock_reason": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return requestError{409, "机房状态已变化，不能重复解锁"}
		}
		return nil
	})
}

func recordFilterChange(db *gorm.DB, f *FilterChange) error {
	f.FilterModel = strings.TrimSpace(f.FilterModel)
	f.HealthPermitNo = strings.TrimSpace(f.HealthPermitNo)
	if f.FilterModel == "" || f.HealthPermitNo == "" {
		return invalid("滤芯型号和涉水卫生批件号不能为空")
	}
	if f.ChangedAt.IsZero() {
		f.ChangedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var s DrinkStation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", f.PlantID).First(&s, f.StationID).Error; err != nil {
			return err
		}
		f.ID = 0
		if err := tx.Create(f).Error; err != nil {
			return err
		}
		return tx.Model(&DrinkStation{}).Where("id = ? AND plant_id = ?", s.ID, f.PlantID).Updates(map[string]any{"delta_p_bar": 0, "last_filter_date": f.ChangedAt}).Error
	})
}

func prepareCard(c *WaterCard) error {
	if !finite(c.BalanceYuan) || c.BalanceYuan < 0 {
		return invalid("水卡余额须为有限非负数")
	}
	if strings.TrimSpace(c.CardNo) == "" || strings.TrimSpace(c.HolderName) == "" {
		return invalid("水卡号和持卡人不能为空")
	}
	c.Status = "正常"
	c.ID = 0
	return nil
}
