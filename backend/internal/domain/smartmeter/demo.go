package smartmeter

import (
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []struct{ ID uint }
	if err := db.Table("plants").Select("id").Order("id").Limit(3).Scan(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		seed := func(model any, rows any) error {
			var n int64
			if err := tx.Model(model).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return nil
			}
			return tx.Create(rows).Error
		}
		devices := []MeterDevice{}
		for i, p := range plants {
			devices = append(devices, MeterDevice{PlantID: p.ID, MeterCode: []string{"水表甲", "水表乙", "水表丙"}[i], Protocol: []string{"NB-IoT", "LoRa", "4G"}[i], DnMM: 25, BatteryVolt: []float64{3.18, 2.91, 3.4}[i], VerifyDue: time.Now().AddDate(1, 0, 0), LastSeenAt: time.Now().Add(-time.Duration(i*24) * time.Hour), Status: []string{"在运", "告警", "在运"}[i]})
		}
		if err := seed(&MeterDevice{}, &devices); err != nil {
			return err
		}
		var meters []MeterDevice
		if err := tx.Order("id").Limit(3).Find(&meters).Error; err != nil {
			return err
		}
		alerts := []MeterAlert{}
		for i, m := range meters {
			alerts = append(alerts, MeterAlert{PlantID: m.PlantID, MeterID: m.ID, AlertNo: []string{"告警甲", "告警乙", "告警丙"}[i], AlertType: []string{"欠压", "磁干扰", "长期离线"}[i], ReadingVolt: 2.91, OfflineHours: 72, Severity: []string{"严重", "严重", "严重"}[i], Status: []string{"待处置", "待处置", "已闭环"}[i], Remark: "现场核查记录"})
		}
		if err := seed(&MeterAlert{}, &alerts); err != nil {
			return err
		}
		orders := []ReplaceOrder{}
		for i, m := range meters[:min(len(meters), 1)] {
			orders = append(orders, ReplaceOrder{PlantID: m.PlantID, OldMeterID: m.ID, OrderNo: []string{"换表工单甲"}[i], NewMeterCode: "新表甲", NewVerifyCertNo: "检定证甲", OldEndIndex: 125, NewStartIndex: 0, Installer: "维护班组", Status: "待执行"})
		}
		if err := seed(&ReplaceOrder{}, &orders); err != nil {
			return err
		}
		stats := []CommStat{}
		for i, p := range plants {
			stats = append(stats, CommStat{PlantID: p.ID, AreaName: []string{"东片区", "西片区", "南片区"}[i], Period: "2026年", TotalCount: 100, OnlineCount: []int{99, 98, 96}[i]})
		}
		for i := range stats {
			if err := NormalizeCommStat(&stats[i]); err != nil {
				return err
			}
		}
		return seed(&CommStat{}, &stats)
	})
}
