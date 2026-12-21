package groundwater

import (
	"time"

	"gorm.io/gorm"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []uint
	if err := db.Table("plants").Order("id").Limit(2).Pluck("id", &plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var n int64
		if err := tx.Model(&MonitorWell{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			wells := []MonitorWell{
				{PlantID: plants[0], WellCode: "GW-东区-01", WellName: "东区浅层监测井", ControlDepthM: 18, AnnualQuotaM3: 120000, UsedQuotaM3: 42600, Status: "正常取水"},
				{PlantID: plants[0], WellCode: "GW-东区-02", WellName: "东区备用井", ControlDepthM: 20, AnnualQuotaM3: 90000, UsedQuotaM3: 61800, Status: "限采锁定"},
			}
			if len(plants) > 1 {
				wells = append(wells, MonitorWell{PlantID: plants[1], WellCode: "GW-南片-01", WellName: "南片生态补水井", ControlDepthM: 16, AnnualQuotaM3: 100000, UsedQuotaM3: 37500, Status: "正常取水"})
			}
			locked := now.Add(-36 * time.Hour)
			wells[1].LockedAt = &locked
			if err := tx.Create(&wells).Error; err != nil {
				return err
			}
		}
		var wells []MonitorWell
		if err := tx.Order("id").Find(&wells).Error; err != nil {
			return err
		}
		if err := tx.Model(&LevelLog{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			logs := make([]LevelLog, 0, len(wells)+1)
			for i, w := range wells {
				d := w.ControlDepthM - 1.25
				if w.Status == "限采锁定" {
					d = w.ControlDepthM + 1.4
				}
				logs = append(logs, LevelLog{PlantID: w.PlantID, WellID: w.ID, LogNo: []string{"水位监测-0618-A", "水位监测-0618-B", "水位监测-0618-C"}[i%3], MeasuredDepthM: d, AlertLevel: map[bool]string{true: "超采红警", false: "正常"}[d > w.ControlDepthM], ObservedAt: now.Add(-2 * time.Hour)})
			}
			if err := tx.Create(&logs).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&ExtractQuota{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 && len(wells) > 0 {
			rows := []ExtractQuota{{PlantID: wells[0].PlantID, WellID: wells[0].ID, RecordNo: "取水核销-0618-01", ExtractM3: 1260, Operator: "陈志远", RecordedAt: now.Add(-time.Hour)}}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&RechargeLog{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 && len(wells) > 0 {
			rows := []RechargeLog{{PlantID: wells[0].PlantID, WellID: wells[0].ID, RechargeNo: "生态回灌-0618-01", RechargeM3: 940, TurbidityNTU: .62, QualityPassed: true, BalanceRatePct: 2.21, Operator: "林晓梅", RechargedAt: now.Add(-30 * time.Minute)}}
			return tx.Create(&rows).Error
		}
		return nil
	})
}
