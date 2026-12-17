package handler

import (
	"fmt"
	"sync"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

var drainageDemoHeartbeatOnce sync.Once
var drainageDemoPolishMu sync.Mutex

// PolishDrainageDemoData refreshes existing drainage demo telemetry and its explicit demo ledgers.
// It deliberately leaves absent tables and absent records absent so read APIs retain their missing-data contract.
func PolishDrainageDemoData(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	drainageDemoPolishMu.Lock()
	defer drainageDemoPolishMu.Unlock()
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasTable(&IotDevice{}) && tx.Migrator().HasTable(&IotProduct{}) {
			var pkeys []string
			if err := tx.Model(&IotProduct{}).Where("category IN ?", []string{"drainage", "rural", "hydro", "wwtp"}).Pluck("`key`", &pkeys).Error; err != nil {
				return err
			}
			if len(pkeys) > 0 {
				if err := tx.Model(&IotDevice{}).
					Where("online = ? AND product_key IN ?", true, pkeys).
					Update("last_seen", now).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable(&model.MonitorPoint{}) {
			limitCol := "`limit`"
			if tx.Dialector.Name() != "mysql" {
				limitCol = "\"limit\""
			}
			if err := tx.Model(&model.MonitorPoint{}).Where("online = ? AND ("+limitCol+" <= 0 OR last <= "+limitCol+")", true).
				Update("updated_at", now).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable("iot_point_latest") && tx.Migrator().HasTable("iot_device") && tx.Migrator().HasTable("iot_product") {
			var pkeys []string
			if err := tx.Model(&IotProduct{}).Where("category IN ?", []string{"drainage", "rural", "hydro", "wwtp"}).Pluck("`key`", &pkeys).Error; err != nil {
				return err
			}
			if len(pkeys) > 0 {
				if err := tx.Exec(`UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ?
WHERE source = 'mqtt' AND q = 0 AND iot_code IN (
  SELECT iot_code FROM iot_device WHERE online = 1 AND product_key IN ?
)`, now, now, pkeys).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable(&DrRiverReading{}) {
			// Preserve the seven-day curve and measured values while moving its newest point to now.
			var newest DrRiverReading
			if err := tx.Order("ts DESC").First(&newest).Error; err == nil {
				delta := now.Sub(newest.TS)
				if delta > time.Minute {
					if tx.Dialector.Name() == "mysql" {
						if err := tx.Exec(`UPDATE dr_river_readings SET ts = DATE_ADD(ts, INTERVAL ? SECOND)`, int64(delta.Seconds())).Error; err != nil {
							return err
						}
					} else {
						var rows []DrRiverReading
						if err := tx.Find(&rows).Error; err != nil {
							return err
						}
						for i := range rows {
							rows[i].TS = rows[i].TS.Add(delta)
						}
						for start := 0; start < len(rows); start += 200 {
							end := start + 200
							if end > len(rows) {
								end = len(rows)
							}
							batch := rows[start:end]
							if err := tx.Save(&batch).Error; err != nil {
								return err
							}
						}
					}
				}
			}
		}
		if tx.Migrator().HasTable(&DrWaterlogReading{}) {
			var newest DrWaterlogReading
			if err := tx.Order("ts DESC").First(&newest).Error; err == nil {
				delta := now.Sub(newest.TS)
				if delta > time.Minute {
					if tx.Dialector.Name() == "mysql" {
						if err := tx.Exec(`UPDATE dr_waterlog_readings SET ts = DATE_ADD(ts, INTERVAL ? SECOND)`, int64(delta.Seconds())).Error; err != nil {
							return err
						}
					} else {
						var rows []DrWaterlogReading
						if err := tx.Find(&rows).Error; err != nil {
							return err
						}
						for i := range rows {
							rows[i].TS = rows[i].TS.Add(delta)
						}
						for start := 0; start < len(rows); start += 200 {
							end := start + 200
							if end > len(rows) {
								end = len(rows)
							}
							batch := rows[start:end]
							if err := tx.Save(&batch).Error; err != nil {
								return err
							}
						}
					}
				}
			}
		}
		if tx.Migrator().HasTable(&DrPumpEnv{}) && tx.Migrator().HasTable(&model.PumpStation{}) {
			if err := tx.Model(&DrPumpEnv{}).Where("station_id IN (SELECT id FROM pump_stations)").Update("updated_at", now).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&RuralRunStat{}) {
			if err := tx.Model(&RuralRunStat{}).Where("station_id IN (SELECT id FROM rural_stations WHERE status = ?)", "running").
				Updates(map[string]any{"last_heartbeat": now, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&DrRuralSample{}) && tx.Migrator().HasTable(&model.RuralStation{}) {
			var stations []model.RuralStation
			if err := tx.Order("id").Find(&stations).Error; err != nil {
				return err
			}
			var old []DrRuralSample
			if err := tx.Where("source = ?", "seed").Order("sampled_at DESC, id DESC").Find(&old).Error; err != nil {
				return err
			}
			latest := make(map[uint]int, len(old))
			for i := range old {
				if _, ok := latest[old[i].StationID]; !ok {
					latest[old[i].StationID] = i
				}
			}
			rows := make([]DrRuralSample, 0, len(stations))
			for i, st := range stations {
				pass := st.Compliant || i%80 != 0
				cod, nh3, tp := 38.0, 3.0, 0.45
				if !pass {
					cod, nh3, tp = 68, 9.2, 1.7
				}
				row := DrRuralSample{PlantID: st.PlantID, StationID: st.ID, SampledAt: now, Source: "seed", COD: cod, NH3: nh3, TP: tp, Pass: pass, Agency: "演示抽检"}
				if idx, ok := latest[st.ID]; ok {
					row.ID = old[idx].ID
				}
				rows = append(rows, row)
			}
			if len(rows) > 0 {
				if err := tx.Save(&rows).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// StartDrainageDemoHeartbeat keeps seeded drainage telemetry fresh while demo mode is running.
func StartDrainageDemoHeartbeat(db *gorm.DB) {
	if db == nil {
		return
	}
	drainageDemoHeartbeatOnce.Do(func() {
		go func() {
			time.Sleep(10 * time.Second) // IoT demo seeding starts during route registration.
			_ = PolishDrainageDemoData(db)
			ticker := time.NewTicker(4 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				_ = PolishDrainageDemoData(db)
			}
		}()
	})
}
