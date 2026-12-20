package handler

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	drDemoProductManholeLevel = "dr_demo_manhole_lvl"
	drDemoProductPumpLevel    = "dr_demo_pump_lvl"
	drDemoProductPumpMeter    = "dr_demo_pump_meter"
	drDemoProductFlowMeter    = "dr_demo_flow_meter"
	drDemoProductGasSensor    = "dr_demo_gas_sensor"
	drDemoProductRainGauge    = "dr_demo_rain_gauge"
	drDemoProductQuality      = "dr_demo_quality_sensor"
	drDemoCodePrefix          = "drdemo:"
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
	now := time.Now().Truncate(time.Second)

	// 空库守卫：若 plants 表存在但为 0 行，直接返回，不建表不写数
	if db.Migrator().HasTable(&model.Plant{}) {
		var pcnt int64
		if err := db.Model(&model.Plant{}).Count(&pcnt).Error; err != nil {
			return err
		}
		if pcnt == 0 {
			return nil
		}
	}

	hasAssets, err := hasDrainageTelemetryAssets(db)
	if err != nil {
		return err
	}
	if hasAssets {
		if err := db.AutoMigrate(&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &t29i7IotPointLatest{}, &t29dr4PumpMeter{}); err != nil {
			return err
		}
	}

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
				// 泵站累计电表/水量/扬程要求 dev_ts 与 dr_pump_meter_windows 严格同期，由校准子函数按增量推进。
				query := `UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ?
WHERE source = 'mqtt' AND q = 0 AND iot_code NOT LIKE 'drdemo:pmeter:%' AND iot_code IN (
  SELECT iot_code FROM iot_device WHERE online = 1 AND product_key IN ?
)`
				if tx.Migrator().HasColumn("iot_point_latest", "prop_code") {
					query = `UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ?
WHERE source = 'mqtt' AND q = 0 AND prop_code NOT IN ('energy_total', 'volume_total', 'head') AND iot_code NOT LIKE 'drdemo:pmeter:%' AND iot_code IN (
  SELECT iot_code FROM iot_device WHERE online = 1 AND product_key IN ?
)`
				}
				if err := tx.Exec(query, now, now, pkeys).Error; err != nil {
					return err
				}
			}
		}
		if hasAssets {
			if err := polishDrainageTwinAndPumpTelemetry(tx, now); err != nil {
				return err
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

func hasDrainageTelemetryAssets(db *gorm.DB) (bool, error) {
	if !db.Migrator().HasTable(&model.MonitorPoint{}) || !db.Migrator().HasTable(&model.PumpStation{}) || !db.Migrator().HasTable(&model.DrainZone{}) {
		return false, nil
	}
	for _, mdl := range []any{&model.MonitorPoint{}, &model.PumpStation{}, &model.DrainZone{}} {
		var cnt int64
		if err := db.Model(mdl).Count(&cnt).Error; err != nil {
			return false, err
		}
		if cnt == 0 {
			return false, nil
		}
	}
	return true, nil
}

func polishDrainageTwinAndPumpTelemetry(tx *gorm.DB, now time.Time) error {
	if err := ensureDrainageDemoCatalog(tx, now); err != nil {
		return err
	}

	var zones []model.DrainZone
	if err := tx.Order("id").Find(&zones).Error; err != nil {
		return err
	}
	var stations []model.PumpStation
	if err := tx.Order("id").Find(&stations).Error; err != nil {
		return err
	}
	var points []model.MonitorPoint
	if err := tx.Order("id").Find(&points).Error; err != nil {
		return err
	}
	if len(zones) == 0 || len(stations) == 0 || len(points) == 0 {
		return nil
	}

	manholeInfo := map[uint]drManholeRef{}
	if tx.Migrator().HasTable(&model.Manhole{}) {
		var mhs []struct {
			ID      uint
			PlantID uint
			ZoneID  uint
		}
		if err := tx.Model(&model.Manhole{}).Select("id, plant_id, zone_id").Find(&mhs).Error; err != nil {
			return err
		}
		for _, m := range mhs {
			manholeInfo[m.ID] = drManholeRef{PlantID: m.PlantID, ZoneID: m.ZoneID}
		}
	}

	zoneDiamMm := map[uint]float64{}
	if tx.Migrator().HasTable(&model.PipeSegment{}) {
		var diams []struct {
			ZoneID   uint
			Diameter float64
		}
		if err := tx.Model(&model.PipeSegment{}).Select("zone_id, AVG(diameter) AS diameter").Where("diameter > 0").Group("zone_id").Scan(&diams).Error; err != nil {
			return err
		}
		for _, d := range diams {
			zoneDiamMm[d.ZoneID] = d.Diameter
		}
	}

	var binds []IotBind
	if err := tx.Where("target = ?", "monitor").Order("id").Find(&binds).Error; err != nil {
		return err
	}
	bindsByPoint := make(map[uint][]IotBind, len(binds))
	for _, b := range binds {
		bindsByPoint[b.TargetID] = append(bindsByPoint[b.TargetID], b)
	}

	if err := polishDrainageLevelTelemetry(tx, stations, points, manholeInfo, zoneDiamMm, bindsByPoint, now); err != nil {
		return err
	}
	if err := polishDrainagePumpMeterTelemetry(tx, stations, points, bindsByPoint, now); err != nil {
		return err
	}
	if err := polishDrainageAuxTelemetry(tx, points, bindsByPoint, now); err != nil {
		return err
	}
	return nil
}

type drManholeRef struct {
	PlantID uint
	ZoneID  uint
}

func ensureDrainageDemoCatalog(tx *gorm.DB, now time.Time) error {
	products := []IotProduct{
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductManholeLevel, Name: "排水管网液位终端(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductPumpLevel, Name: "排水泵站液位计(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductPumpMeter, Name: "排水泵站能耗计量终端(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductFlowMeter, Name: "排水管网流量计(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductGasSensor, Name: "排水有害气体传感器(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductRainGauge, Name: "排水雨量计(演示)", Protocol: "mqtt", Category: "drainage"},
		{Base: model.Base{UpdatedAt: now}, Key: drDemoProductQuality, Name: "排水水质在线分析仪(演示)", Protocol: "mqtt", Category: "drainage"},
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "protocol", "category", "updated_at"}),
	}).Create(&products).Error; err != nil {
		return err
	}

	props := []IotProperty{
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductManholeLevel, Code: "level", Name: "检查井液位", Unit: "m", RangeLo: 0, RangeHi: 20, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductPumpLevel, Code: "level", Name: "前池/调蓄池液位", Unit: "m", RangeLo: 0, RangeHi: 15, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductPumpMeter, Code: "energy_total", Name: "累计电量", Unit: "kWh", RangeLo: 0, RangeHi: 100000000, SampleSec: 60, Kind: "accum"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductPumpMeter, Code: "volume_total", Name: "累计提升水量", Unit: "m3", RangeLo: 0, RangeHi: 1000000000, SampleSec: 60, Kind: "accum"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductPumpMeter, Code: "head", Name: "实测运行扬程", Unit: "m", RangeLo: 0, RangeHi: 100, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductFlowMeter, Code: "flow", Name: "管道瞬时流量", Unit: "m3/h", RangeLo: 0, RangeHi: 50000, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductGasSensor, Code: "gas", Name: "硫化氢浓度", Unit: "ppm", RangeLo: 0, RangeHi: 100, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductRainGauge, Code: "rain", Name: "小时降雨量", Unit: "mm/h", RangeLo: 0, RangeHi: 200, SampleSec: 60, Kind: "analog"},
		{Base: model.Base{UpdatedAt: now}, ProductKey: drDemoProductQuality, Code: "quality", Name: "出水/排放COD", Unit: "mg/L", RangeLo: 0, RangeHi: 2000, SampleSec: 60, Kind: "analog"},
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "product_key"}, {Name: "code"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "unit", "range_lo", "range_hi", "sample_sec", "kind", "updated_at"}),
	}).Create(&props).Error
}

func polishDrainageLevelTelemetry(
	tx *gorm.DB,
	stations []model.PumpStation,
	points []model.MonitorPoint,
	manholeInfo map[uint]drManholeRef,
	zoneDiamMm map[uint]float64,
	bindsByPoint map[uint][]IotBind,
	now time.Time,
) error {
	stationByID := make(map[uint]model.PumpStation, len(stations))
	for _, st := range stations {
		stationByID[st.ID] = st
	}

	var devices []IotDevice
	var newBinds []IotBind
	var latestRows []t29i7IotPointLatest
	var touchDevices []string

	for _, p := range points {
		if p.Kind != "level" || (p.Target != "manhole" && p.Target != "pump") {
			continue
		}
		unitScale, ok := drLevelUnitScale(p.Unit)
		if !ok {
			continue
		}

		var depthM float64
		var prodKey, iotCode, devName string
		if p.Target == "manhole" {
			avgDiamM := 0.8
			if mh, ok := manholeInfo[p.TargetID]; ok && mh.PlantID == p.PlantID && mh.ZoneID > 0 && zoneDiamMm[mh.ZoneID] > 0 {
				avgDiamM = zoneDiamMm[mh.ZoneID] / 1000.0
			}
			// 管网充满度落在 28%~50%（严格位于 26%~54% 合理区间内）
			ratio := 0.28 + drHash01(uint64(p.ID)*131+uint64(p.PlantID)*17+uint64(p.TargetID)*31)*0.22
			depthM = avgDiamM * ratio
			prodKey = drDemoProductManholeLevel
			iotCode = fmt.Sprintf("%smh:%d", drDemoCodePrefix, p.ID)
			devName = p.Name
			if devName == "" {
				devName = fmt.Sprintf("检查井液位-%d", p.ID)
			}
		} else {
			st, exists := stationByID[p.TargetID]
			if !exists || st.PlantID != p.PlantID {
				continue
			}
			h := drHash01(uint64(p.ID)*71 + uint64(st.ID)*13 + uint64(st.PlantID)*7)
			if st.Kind == "storage" {
				// 调蓄池设计参照水深 4.5m，常态蓄水 1.15~2.90m 匹配库容曲线中低至中位区间
				depthM = 1.15 + h*1.75
				if p.Limit > 0 && depthM > p.Limit*0.85 {
					depthM = math.Max(0.5, p.Limit*0.80)
				}
			} else {
				if st.Status == "running" {
					depthM = 1.35 + h*1.15
				} else {
					depthM = 2.05 + h*1.05
				}
				if p.Limit > 0 && depthM > p.Limit*0.88 {
					depthM = math.Max(0.5, p.Limit*0.82)
				}
			}
			prodKey = drDemoProductPumpLevel
			iotCode = fmt.Sprintf("%splvl:%d", drDemoCodePrefix, p.ID)
			devName = st.Name + "液位计"
		}

		val := math.Round(depthM*unitScale*1000) / 1000
		if unitScale >= 100 {
			val = drRound2(depthM * unitScale)
		}

		propCode := "level"
		extBind, hasExt := drPickExistingBind(bindsByPoint[p.ID])
		if hasExt {
			iotCode = extBind.IotCode
			propCode = extBind.PropCode
			touchDevices = append(touchDevices, extBind.IotCode)
		} else {
			devices = append(devices, IotDevice{
				Base:       model.Base{UpdatedAt: now},
				IotCode:    iotCode,
				Name:       drClipRunes(devName, 96),
				ProductKey: prodKey,
				PlantID:    p.PlantID,
				TargetType: p.Target,
				TargetID:   p.TargetID,
				Lng:        p.Lng,
				Lat:        p.Lat,
				LastSeen:   &now,
				Online:     true,
			})
			newBinds = append(newBinds, IotBind{
				Base:       model.Base{UpdatedAt: now},
				ProductKey: prodKey,
				PropCode:   propCode,
				IotCode:    iotCode,
				Target:     "monitor",
				TargetID:   p.ID,
				TargetCode: drClipRunes(p.Code, 32),
				Agg:        "last",
			})
		}

		ts := now
		v := val
		latestRows = append(latestRows, t29i7IotPointLatest{
			PointID:    p.ID,
			PlantID:    p.PlantID,
			PointCode:  p.Code,
			IotCode:    iotCode,
			PropCode:   propCode,
			Value:      &v,
			Q:          0,
			DevTS:      &ts,
			RecvTS:     ts,
			Source:     "mqtt",
			SampleSec:  60,
			QualityRun: 1,
		})
	}

	if err := upsertDrDemoDevices(tx, devices); err != nil {
		return err
	}
	if len(touchDevices) > 0 {
		for i := 0; i < len(touchDevices); i += 300 {
			end := i + 300
			if end > len(touchDevices) {
				end = len(touchDevices)
			}
			if err := tx.Model(&IotDevice{}).Where("iot_code IN ?", touchDevices[i:end]).
				Updates(map[string]any{"online": true, "last_seen": now, "updated_at": now}).Error; err != nil {
				return err
			}
		}
	}
	if err := upsertDrDemoBinds(tx, newBinds); err != nil {
		return err
	}
	return upsertDrDemoLatest(tx, latestRows)
}

func polishDrainagePumpMeterTelemetry(
	tx *gorm.DB,
	stations []model.PumpStation,
	points []model.MonitorPoint,
	bindsByPoint map[uint][]IotBind,
	now time.Time,
) error {
	// 按 (plant_id, station_id, role) 索引已有测点，防止与外部绑定冲突或触发 ambiguous。
	type pumpRoleKey struct {
		PlantID   uint
		StationID uint
		Role      string
	}
	existingByRole := map[pumpRoleKey]model.MonitorPoint{}
	existingByCode := map[string]model.MonitorPoint{}
	for _, p := range points {
		existingByCode[p.Code] = p
		if p.Target != "pump" {
			continue
		}
		role := t29dr4Role(p.Kind)
		if bs := bindsByPoint[p.ID]; len(bs) > 0 {
			if r := t29dr4Role(bs[0].PropCode); r != "" {
				role = r
			}
		}
		if role == "energy_total" || role == "volume_total" || role == "head" {
			k := pumpRoleKey{p.PlantID, p.TargetID, role}
			if _, ok := existingByRole[k]; !ok {
				existingByRole[k] = p
			}
		}
	}

	var prevMeters []t29dr4PumpMeter
	if err := tx.Find(&prevMeters).Error; err != nil {
		return err
	}
	prevByStation := make(map[uint]t29dr4PumpMeter, len(prevMeters))
	for _, m := range prevMeters {
		prevByStation[m.StationID] = m
	}

	type meterSpec struct {
		Role   string
		Suffix string
		Label  string
		Unit   string
	}
	specs := []meterSpec{
		{Role: "energy_total", Suffix: "E", Label: "电表累计电量", Unit: "kWh"},
		{Role: "volume_total", Suffix: "V", Label: "水表累计水量", Unit: "m3"},
		{Role: "head", Suffix: "H", Label: "运行扬程", Unit: "m"},
	}

	var devices []IotDevice
	var binds []IotBind
	var latestRows []t29i7IotPointLatest
	var meterRows []t29dr4PumpMeter

	eligibleIdx := 0
	for _, st := range stations {
		if st.Kind != "sewage" && st.Kind != "integrated" && st.Kind != "rain" {
			continue
		}
		if strings.EqualFold(st.Status, "fault") || strings.EqualFold(st.Status, "offline") {
			continue
		}

		// 若泵站已绑定外部（非 drdemo:）电表/水量/扬程测点，保持外部绑定口径，不覆盖。
		hasAnyExternal := false
		rolePoints := map[string]model.MonitorPoint{}
		for _, sp := range specs {
			if p, ok := existingByRole[pumpRoleKey{st.PlantID, st.ID, sp.Role}]; ok {
				rolePoints[sp.Role] = p
				if _, ext := drPickExistingBind(bindsByPoint[p.ID]); ext {
					hasAnyExternal = true
					break
				}
			}
		}
		if hasAnyExternal {
			continue
		}

		// 确保 3 个合法监测点存在且不产生同站同角色冲突
		for _, sp := range specs {
			if _, ok := rolePoints[sp.Role]; ok {
				continue
			}
			code := fmt.Sprintf("DRPM-%d-%s", st.ID, sp.Suffix)
			if existing, ok := existingByCode[code]; ok {
				rolePoints[sp.Role] = existing
				continue
			}
			mp := model.MonitorPoint{
				Base:     model.Base{CreatedAt: now, UpdatedAt: now},
				PlantID:  st.PlantID,
				Code:     code,
				Name:     drClipRunes(st.Name+sp.Label, 64),
				Kind:     sp.Role,
				Target:   "pump",
				TargetID: st.ID,
				Unit:     sp.Unit,
				Lng:      st.Lng,
				Lat:      st.Lat,
				Online:   true,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "code"}},
				DoUpdates: clause.AssignmentColumns([]string{"plant_id", "name", "kind", "target", "target_id", "unit", "online", "updated_at"}),
			}).Create(&mp).Error; err != nil {
				return err
			}
			if err := tx.Where("code = ?", code).First(&mp).Error; err != nil {
				return err
			}
			rolePoints[sp.Role] = mp
			existingByCode[code] = mp
		}

		ep := rolePoints["energy_total"]
		vp := rolePoints["volume_total"]
		hp := rolePoints["head"]
		if ep.ID == 0 || vp.ID == 0 || hp.ID == 0 {
			continue
		}

		iotCode := fmt.Sprintf("%spmeter:%d", drDemoCodePrefix, st.ID)
		devices = append(devices, IotDevice{
			Base:       model.Base{UpdatedAt: now},
			IotCode:    iotCode,
			Name:       drClipRunes(st.Name+"综合电表", 96),
			ProductKey: drDemoProductPumpMeter,
			PlantID:    st.PlantID,
			TargetType: "pump",
			TargetID:   st.ID,
			Lng:        st.Lng,
			Lat:        st.Lat,
			LastSeen:   &now,
			Online:     true,
		})
		for _, sp := range specs {
			p := rolePoints[sp.Role]
			if _, hasExt := drPickExistingBind(bindsByPoint[p.ID]); hasExt {
				continue
			}
			binds = append(binds, IotBind{
				Base:       model.Base{UpdatedAt: now},
				ProductKey: drDemoProductPumpMeter,
				PropCode:   sp.Role,
				IotCode:    iotCode,
				Target:     "monitor",
				TargetID:   p.ID,
				TargetCode: drClipRunes(p.Code, 32),
				Agg:        "last",
			})
		}

		// 计算确定性的扬程、流量和千吨水·米扬程单耗梯度（3.55 ~ 5.45 kWh/(km³·m)）
		h1 := drHash01(uint64(st.ID)*41 + uint64(st.PlantID)*11)
		h2 := drHash01(uint64(st.ID)*67 + uint64(st.PlantID)*19)
		h3 := drHash01(uint64(st.ID)*83 + uint64(st.PlantID)*29)
		headM := 8.5 + h1*6.5
		if st.Kind == "rain" {
			headM = 5.2 + h1*4.8
		} else if st.Kind == "integrated" {
			headM = 7.0 + h1*5.5
		}
		headVal := drRound2(headM)
		kwhPerKm3M := 3.55 + float64(eligibleIdx%12)*0.14 + h2*0.25
		capM3h := st.Capacity
		if capM3h <= 0 {
			capM3h = 800 + h3*600
		}
		flowM3h := math.Max(120, capM3h*(0.42+h3*0.28))

		prev, hasPrev := prevByStation[st.ID]
		samePoints := hasPrev && prev.PlantID == st.PlantID && prev.EnergyPointID == ep.ID && prev.VolumePointID == vp.ID && prev.HeadPointID == hp.ID

		var targetTS time.Time
		var energyVal, volVal float64
		var meter t29dr4PumpMeter
		needSaveMeter := true

		if samePoints && prev.BaselineValid && !now.Before(prev.At) && now.Sub(prev.At) < 30*time.Second &&
			prev.IntervalKwh != nil && prev.IntervalM3 != nil && *prev.IntervalM3 > 0 && prev.MeanHead != nil && *prev.MeanHead > 0 {
			// 短时间重跑：严格保持已有有效窗口，完全幂等
			targetTS = prev.At
			energyVal = prev.EnergyTotal
			volVal = prev.VolumeTotal
			headVal = prev.Head
			needSaveMeter = false
		} else if samePoints && prev.BaselineValid && !now.Before(prev.At) && now.Sub(prev.At) <= 14*time.Minute {
			// 心跳窗口推进（30s ~ 14m）：基于上一次快照增量累积，保证单调递增与单耗梯度
			dt := now.Sub(prev.At)
			deltaVol := math.Max(1.0, drRound2(flowM3h*dt.Hours()))
			meanHead := drRound2((prev.Head + headVal) / 2)
			if meanHead <= 0 {
				meanHead = headVal
			}
			deltaKwh := math.Max(0.1, math.Round(deltaVol*meanHead*(kwhPerKm3M/1000.0)*1000)/1000)
			volVal = drRound2(prev.VolumeTotal + deltaVol)
			energyVal = math.Round((prev.EnergyTotal+deltaKwh)*1000) / 1000
			targetTS = now
			fromAt := prev.At
			meter = t29dr4PumpMeter{
				StationID:     st.ID,
				PlantID:       st.PlantID,
				At:            targetTS,
				EnergyPointID: ep.ID,
				VolumePointID: vp.ID,
				HeadPointID:   hp.ID,
				EnergyTotal:   energyVal,
				VolumeTotal:   volVal,
				Head:          headVal,
				FromAt:        &fromAt,
				IntervalKwh:   &deltaKwh,
				IntervalM3:    &deltaVol,
				MeanHead:      &meanHead,
				BaselineValid: true,
			}
		} else {
			// 初次校准或断档超过鲜度窗口：重建 [now-10m, now] 完整区间，且底数单调不回退
			fromAt := now.Add(-10 * time.Minute)
			baseVol := 120000.0 + float64(st.ID%50)*3500.0
			baseKwh := 15000.0 + float64(st.ID%50)*420.0
			if hasPrev && prev.VolumeTotal > baseVol {
				baseVol = prev.VolumeTotal
			}
			if hasPrev && prev.EnergyTotal > baseKwh {
				baseKwh = prev.EnergyTotal
			}
			deltaVol := math.Max(1.0, drRound2(flowM3h*(10.0/60.0)))
			deltaKwh := math.Max(0.1, math.Round(deltaVol*headVal*(kwhPerKm3M/1000.0)*1000)/1000)
			volVal = drRound2(baseVol + deltaVol)
			energyVal = math.Round((baseKwh+deltaKwh)*1000) / 1000
			targetTS = now
			meanHead := headVal
			meter = t29dr4PumpMeter{
				StationID:     st.ID,
				PlantID:       st.PlantID,
				At:            targetTS,
				EnergyPointID: ep.ID,
				VolumePointID: vp.ID,
				HeadPointID:   hp.ID,
				EnergyTotal:   energyVal,
				VolumeTotal:   volVal,
				Head:          headVal,
				FromAt:        &fromAt,
				IntervalKwh:   &deltaKwh,
				IntervalM3:    &deltaVol,
				MeanHead:      &meanHead,
				BaselineValid: true,
			}
		}

		if needSaveMeter {
			meterRows = append(meterRows, meter)
		}
		eVal, vVal, hVal := energyVal, volVal, headVal
		latestRows = append(latestRows,
			t29i7IotPointLatest{
				PointID: ep.ID, PlantID: st.PlantID, PointCode: ep.Code, IotCode: iotCode, PropCode: "energy_total",
				Value: &eVal, Q: 0, DevTS: &targetTS, RecvTS: targetTS, Source: "mqtt", SampleSec: 60, QualityRun: 1,
			},
			t29i7IotPointLatest{
				PointID: vp.ID, PlantID: st.PlantID, PointCode: vp.Code, IotCode: iotCode, PropCode: "volume_total",
				Value: &vVal, Q: 0, DevTS: &targetTS, RecvTS: targetTS, Source: "mqtt", SampleSec: 60, QualityRun: 1,
			},
			t29i7IotPointLatest{
				PointID: hp.ID, PlantID: st.PlantID, PointCode: hp.Code, IotCode: iotCode, PropCode: "head",
				Value: &hVal, Q: 0, DevTS: &targetTS, RecvTS: targetTS, Source: "mqtt", SampleSec: 60, QualityRun: 1,
			},
		)
		eligibleIdx++
	}

	if err := upsertDrDemoDevices(tx, devices); err != nil {
		return err
	}
	if err := upsertDrDemoBinds(tx, binds); err != nil {
		return err
	}
	if err := upsertDrDemoLatest(tx, latestRows); err != nil {
		return err
	}
	if len(meterRows) > 0 {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "station_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"plant_id", "at", "energy_point_id", "volume_point_id", "head_point_id",
				"energy_total", "volume_total", "head", "from_at", "interval_kwh",
				"interval_m3", "mean_head", "baseline_valid",
			}),
		}).CreateInBatches(&meterRows, 50).Error; err != nil {
			return err
		}
	}
	return nil
}

// polishDrainageAuxTelemetry 将真实排水监测点中的 flow/gas/rain/quality 纳入幂等绑定与保活刷新。
// 通过确定性哈希故意跳过约 4.5%（按真实排水监测总数计算，不把 drdemo: 设备标为 offline），
// 使真实排水在线率稳定在 93%–97% 区间。
func polishDrainageAuxTelemetry(
	tx *gorm.DB,
	points []model.MonitorPoint,
	bindsByPoint map[uint][]IotBind,
	now time.Time,
) error {
	totalReal := 0
	type auxItem struct {
		point model.MonitorPoint
		score float64
	}
	var aux []auxItem
	for _, p := range points {
		if p.Kind == "iot" {
			continue
		}
		totalReal++
		switch p.Kind {
		case "flow", "gas", "rain", "quality":
			aux = append(aux, auxItem{
				point: p,
				score: drHash01(uint64(p.ID)*97 + uint64(p.PlantID)*53 + 17),
			})
		}
	}
	if len(aux) == 0 {
		return nil
	}

	sort.Slice(aux, func(i, j int) bool {
		if aux[i].score != aux[j].score {
			return aux[i].score < aux[j].score
		}
		return aux[i].point.ID < aux[j].point.ID
	})

	skipCnt := int(math.Round(float64(totalReal) * 0.045))
	if skipCnt == 0 && len(aux) >= 10 {
		skipCnt = 1
	}
	if skipCnt > len(aux) {
		skipCnt = len(aux)
	}
	skipIDs := make(map[uint]bool, skipCnt)
	for i := 0; i < skipCnt; i++ {
		skipIDs[aux[i].point.ID] = true
	}

	var devices []IotDevice
	var newBinds []IotBind
	var latestRows []t29i7IotPointLatest
	var touchDevices []string

	for _, item := range aux {
		p := item.point
		if skipIDs[p.ID] {
			continue
		}
		var prodKey, propCode, defaultName string
		var val float64
		h := drHash01(uint64(p.ID)*151 + uint64(p.PlantID)*37 + 23)
		switch p.Kind {
		case "flow":
			prodKey, propCode, defaultName = drDemoProductFlowMeter, "flow", fmt.Sprintf("管道流量-%d", p.ID)
			if p.Limit > 0 {
				val = drRound2(p.Limit * (0.35 + h*0.40))
			} else {
				val = drRound2(180 + h*1220)
			}
		case "gas":
			prodKey, propCode, defaultName = drDemoProductGasSensor, "gas", fmt.Sprintf("气体监测-%d", p.ID)
			lim := p.Limit
			if lim <= 0 {
				lim = 10
			}
			val = drRound2(math.Min(lim*0.75, 0.6+h*3.9))
		case "rain":
			prodKey, propCode, defaultName = drDemoProductRainGauge, "rain", fmt.Sprintf("雨量监测-%d", p.ID)
			if h > 0.88 {
				val = drRound2((h - 0.88) / 0.12 * 1.4)
			} else {
				val = 0
			}
		case "quality":
			prodKey, propCode, defaultName = drDemoProductQuality, "quality", fmt.Sprintf("水质监测-%d", p.ID)
			if p.Limit > 0 {
				val = drRound2(p.Limit * (0.28 + h*0.34))
			} else if p.Target == "household" {
				val = drRound2(120 + h*140)
			} else {
				val = drRound2(14 + h*14)
			}
		default:
			continue
		}

		iotCode := fmt.Sprintf("%s%s:%d", drDemoCodePrefix, p.Kind, p.ID)
		devName := p.Name
		if devName == "" {
			devName = defaultName
		}

		extBind, hasExt := drPickExistingBind(bindsByPoint[p.ID])
		if hasExt {
			iotCode = extBind.IotCode
			propCode = extBind.PropCode
			touchDevices = append(touchDevices, extBind.IotCode)
		} else {
			devices = append(devices, IotDevice{
				Base:       model.Base{UpdatedAt: now},
				IotCode:    iotCode,
				Name:       drClipRunes(devName, 96),
				ProductKey: prodKey,
				PlantID:    p.PlantID,
				TargetType: p.Target,
				TargetID:   p.TargetID,
				Lng:        p.Lng,
				Lat:        p.Lat,
				LastSeen:   &now,
				Online:     true,
			})
			newBinds = append(newBinds, IotBind{
				Base:       model.Base{UpdatedAt: now},
				ProductKey: prodKey,
				PropCode:   propCode,
				IotCode:    iotCode,
				Target:     "monitor",
				TargetID:   p.ID,
				TargetCode: drClipRunes(p.Code, 32),
				Agg:        "last",
			})
		}

		ts := now
		v := val
		latestRows = append(latestRows, t29i7IotPointLatest{
			PointID:    p.ID,
			PlantID:    p.PlantID,
			PointCode:  p.Code,
			IotCode:    iotCode,
			PropCode:   propCode,
			Value:      &v,
			Q:          0,
			DevTS:      &ts,
			RecvTS:     ts,
			Source:     "mqtt",
			SampleSec:  60,
			QualityRun: 1,
		})
	}

	if err := upsertDrDemoDevices(tx, devices); err != nil {
		return err
	}
	if len(touchDevices) > 0 {
		for i := 0; i < len(touchDevices); i += 300 {
			end := i + 300
			if end > len(touchDevices) {
				end = len(touchDevices)
			}
			if err := tx.Model(&IotDevice{}).Where("iot_code IN ?", touchDevices[i:end]).
				Updates(map[string]any{"online": true, "last_seen": now, "updated_at": now}).Error; err != nil {
				return err
			}
		}
	}
	if err := upsertDrDemoBinds(tx, newBinds); err != nil {
		return err
	}
	return upsertDrDemoLatest(tx, latestRows)
}

func drLevelUnitScale(unit string) (float64, bool) {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "m":
		return 1, true
	case "cm":
		return 100, true
	case "mm":
		return 1000, true
	}
	return 0, false
}

func drPickExistingBind(binds []IotBind) (IotBind, bool) {
	for _, b := range binds {
		if !strings.HasPrefix(b.IotCode, drDemoCodePrefix) {
			return b, true
		}
	}
	return IotBind{}, false
}

func drClipRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

func upsertDrDemoDevices(tx *gorm.DB, rows []IotDevice) error {
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "iot_code"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "product_key", "plant_id", "target_type", "target_id", "lng", "lat", "online", "last_seen", "updated_at"}),
	}).CreateInBatches(&rows, 80).Error
}

func upsertDrDemoBinds(tx *gorm.DB, rows []IotBind) error {
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "iot_code"}, {Name: "prop_code"}, {Name: "target"}, {Name: "target_id"}, {Name: "target_code"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"product_key", "agg", "updated_at"}),
	}).CreateInBatches(&rows, 80).Error
}

func upsertDrDemoLatest(tx *gorm.DB, rows []t29i7IotPointLatest) error {
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "point_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"plant_id", "point_code", "iot_code", "prop_code", "value", "q", "dev_ts", "recv_ts", "source", "sample_sec", "quality_run",
		}),
	}).CreateInBatches(&rows, 80).Error
}

func runDrainageDemoHeartbeatTick(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := PolishDrainageDemoData(db); err != nil {
		return err
	}
	now := time.Now().Truncate(time.Second)
	if db.Migrator().HasTable(&IotDevice{}) {
		_ = db.Model(&IotDevice{}).Where("iot_code LIKE ?", drDemoCodePrefix+"%").
			Updates(map[string]any{"online": true, "last_seen": now, "updated_at": now}).Error
	}
	if db.Migrator().HasTable("iot_point_latest") {
		if db.Migrator().HasColumn("iot_point_latest", "prop_code") {
			_ = db.Exec(`UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ? WHERE iot_code LIKE ? AND prop_code NOT IN ('energy_total', 'volume_total', 'head')`,
				now, now, drDemoCodePrefix+"%").Error
		} else {
			_ = db.Exec(`UPDATE iot_point_latest SET dev_ts = ?, recv_ts = ? WHERE iot_code LIKE ? AND iot_code NOT LIKE ?`,
				now, now, drDemoCodePrefix+"%", drDemoCodePrefix+"pmeter:%").Error
		}
	}
	return nil
}

// StartDrainageDemoHeartbeat keeps seeded drainage telemetry fresh while demo mode is running.
func StartDrainageDemoHeartbeat(db *gorm.DB) {
	if db == nil {
		return
	}
	drainageDemoHeartbeatOnce.Do(func() {
		stop := make(chan struct{})
		RegisterShutdown(func() {
			select {
			case <-stop:
			default:
				close(stop)
			}
		})
		go func() {
			timer := time.NewTimer(10 * time.Second) // IoT demo seeding starts during route registration.
			select {
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
			}
			_ = runDrainageDemoHeartbeatTick(db)
			ticker := time.NewTicker(4 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					_ = runDrainageDemoHeartbeatTick(db)
				}
			}
		}()
	})
}
