package rainstorage

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"sync"
	"time"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var engineMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func tankScope(tx *gorm.DB, id, plant uint) (StorageTank, error) {
	var t StorageTank
	e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", id, plant).First(&t).Error
	return t, e
}
func capture(db *gorm.DB, x *CaptureEvent, now time.Time) error {
	if x.InflowM3 < 0 || !finite(x.InflowM3) || x.RainMM < 0 || !finite(x.RainMM) {
		return invalid("降雨量与来水量无效")
	}
	engineMu.Lock()
	defer engineMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		t, e := tankScope(tx, x.TankID, x.PlantID)
		if e != nil {
			return e
		}
		if t.CapacityM3 <= 0 || t.CurrentVolM3 < 0 || t.CurrentVolM3 > t.CapacityM3 {
			return invalid("调蓄池库容状态无效")
		}
		c := math.Min(x.InflowM3, t.CapacityM3-t.CurrentVolM3)
		o := x.InflowM3 - c
		x.ID = 0
		x.CapturedM3 = c
		x.OverflowM3 = o
		x.ReducedCODKg = httputil.Round2(x.CapturedM3 * t.InflowCODMgL / 1000)
		x.ReducedSSKg = httputil.Round2(x.CapturedM3 * t.InflowSSMgL / 1000)
		at := now
		x.OccurredAt = &at
		t.CurrentVolM3 = t.CurrentVolM3 + c
		t.LevelPct = httputil.Round2(t.CurrentVolM3 / t.CapacityM3 * 100)
		if o > 0 {
			t.Status = "超容警戒"
		} else {
			t.Status = "蓄水中"
		}
		if e = tx.Model(&StorageTank{}).Where("id = ? AND plant_id = ?", t.ID, t.PlantID).Updates(map[string]any{"current_vol_m3": t.CurrentVolM3, "level_pct": t.LevelPct, "status": t.Status}).Error; e != nil {
			return e
		}
		return tx.Create(x).Error
	})
}
func createDrain(db *gorm.DB, d *DrainOrder) error {
	if d.DrainVolM3 <= 0 || !finite(d.DrainVolM3) || d.PlantMarginM3 < 0 || !finite(d.PlantMarginM3) || d.DrainVolM3 > d.PlantMarginM3 {
		return invalid("放空量不得超过污水厂接纳裕量")
	}
	engineMu.Lock()
	defer engineMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		t, e := tankScope(tx, d.TankID, d.PlantID)
		if e != nil {
			return e
		}
		if d.DrainVolM3 > t.CurrentVolM3 {
			return invalid("申请放空量超过调蓄池当前蓄水量")
		}
		d.ID = 0
		d.Status = "待执行"
		d.Reviewer = ""
		d.ReviewerUserID = 0
		d.ExecutedAt = nil
		return tx.Create(d).Error
	})
}
func executeDrain(db *gorm.DB, id, plant uint, a httputil.Actor, now time.Time) error {
	engineMu.Lock()
	defer engineMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var d DrainOrder
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ? AND status = ?", id, plant, "待执行").First(&d).Error; e != nil {
			return e
		}
		name := a.Name
		if strings.TrimSpace(name) == "" {
			name = a.Username
		}
		name = strings.TrimSpace(name)
		if a.UserID == 0 || name == "" {
			return invalid("无法识别当前复核人")
		}
		if a.UserID == d.DispatcherUserID || strings.EqualFold(name, d.Dispatcher) {
			return invalid("调度人与复核人必须为不同人员")
		}
		if d.DrainVolM3 > d.PlantMarginM3 {
			return invalid("放空量超过污水厂接纳裕量")
		}
		t, e := tankScope(tx, d.TankID, plant)
		if e != nil {
			return e
		}
		if t.CapacityM3 <= 0 || !finite(t.CapacityM3) {
			return invalid("调蓄池设计库容无效")
		}
		if t.CurrentVolM3 < d.DrainVolM3 {
			return invalid("调蓄池当前库容不足，无法放空")
		}
		n := t.CurrentVolM3 - d.DrainVolM3
		level := httputil.Round2(100 * n / t.CapacityM3)
		r := tx.Model(&StorageTank{}).Where("id = ? AND plant_id = ? AND current_vol_m3 >= ?", t.ID, plant, d.DrainVolM3).Updates(map[string]any{"current_vol_m3": n, "level_pct": level})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("调蓄池当前库容不足，无法放空")
		}
		at := now
		r = tx.Model(&DrainOrder{}).Where("id = ? AND plant_id = ? AND status = ?", id, plant, "待执行").Updates(map[string]any{"status": "已放空", "reviewer": name, "reviewer_user_id": a.UserID, "executed_at": &at})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("调度单状态已变化")
		}
		return nil
	})
}
func acceptFlush(db *gorm.DB, id, plant uint, a httputil.Actor, now time.Time) error {
	engineMu.Lock()
	defer engineMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var f FlushRecord
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ? AND status = ?", id, plant, "待复核").First(&f).Error; e != nil {
			return e
		}
		name := a.Name
		if strings.TrimSpace(name) == "" {
			name = a.Username
		}
		name = strings.TrimSpace(name)
		if a.UserID == 0 || name == "" {
			return invalid("无法识别当前复核人")
		}
		if a.UserID == f.ExecutorUserID || strings.EqualFold(name, f.Executor) {
			return invalid("执行人与复核人必须为不同人员")
		}
		t, e := tankScope(tx, f.TankID, plant)
		if e != nil {
			return e
		}
		if t.CapacityM3 <= 0 || t.CurrentVolM3/t.CapacityM3*100 >= 20 {
			return invalid("调蓄池液位须低于20%方可验收")
		}
		at := now
		r := tx.Model(&FlushRecord{}).Where("id = ? AND plant_id = ? AND status = ?", id, plant, "待复核").Updates(map[string]any{"status": "已验收", "reviewer": name, "reviewer_user_id": a.UserID, "accepted_at": &at})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("清淤单状态已变化")
		}
		return tx.Model(&StorageTank{}).Where("id = ? AND plant_id = ?", t.ID, plant).Updates(map[string]any{"status": "汛前就绪", "last_vacated_at": &at}).Error
	})
}
func setReady(db *gorm.DB, id, plant uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		t, e := tankScope(tx, id, plant)
		if e != nil {
			return e
		}
		if t.CapacityM3 <= 0 || t.CurrentVolM3/t.CapacityM3*100 >= 20 {
			return invalid("调蓄池液位须低于20%方可标记汛前就绪")
		}
		at := time.Now()
		return tx.Model(&StorageTank{}).Where("id = ? AND plant_id = ?", id, plant).Updates(map[string]any{"status": "汛前就绪", "level_pct": httputil.Round2(100 * t.CurrentVolM3 / t.CapacityM3), "last_vacated_at": &at}).Error
	})
}
func scopeIDs(db *gorm.DB, sc *mw.Scope) []uint {
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || !db.Migrator().HasTable("plants") {
		return nil
	}
	var n int64
	if db.Table("plants").Count(&n).Error != nil || n == 0 {
		return nil
	}
	var ids []uint
	if db.Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
