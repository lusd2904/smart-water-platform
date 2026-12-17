package handler

import (
	"fmt"
	"log"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// HydDemoRainHourly stores hourly observed precipitation used only by the
// explicit hydro demo integration. Values are millimeters for that hour.
type HydDemoRainHourly struct {
	ID        uint      `gorm:"primaryKey"`
	PlantID   uint      `gorm:"uniqueIndex:ux_hyd_demo_rain_hour"`
	StationID uint      `gorm:"uniqueIndex:ux_hyd_demo_rain_hour"`
	At        time.Time `gorm:"uniqueIndex:ux_hyd_demo_rain_hour"`
	MM        float64
	UpdatedAt time.Time
}

func (HydDemoRainHourly) TableName() string { return "hyd_demo_rain_hourly" }

// HydDemoForecast24h stores hourly meteorological forecast precipitation.
type HydDemoForecast24h struct {
	ID        uint      `gorm:"primaryKey"`
	PlantID   uint      `gorm:"uniqueIndex:ux_hyd_demo_forecast_hour"`
	StationID uint      `gorm:"uniqueIndex:ux_hyd_demo_forecast_hour"`
	At        time.Time `gorm:"uniqueIndex:ux_hyd_demo_forecast_hour"`
	MM        float64
	UpdatedAt time.Time
}

func (HydDemoForecast24h) TableName() string { return "hyd_demo_forecast_24h" }

// HydDemoHeartbeat records freshness for station and engineering-monitor
// objects. Kind is station or safety_point.
type HydDemoHeartbeat struct {
	ID        uint   `gorm:"primaryKey"`
	Kind      string `gorm:"size:32;uniqueIndex:ux_hyd_demo_heartbeat"`
	ObjectID  uint   `gorm:"uniqueIndex:ux_hyd_demo_heartbeat"`
	PlantID   uint   `gorm:"index"`
	OrgPath   string `gorm:"size:128;index"`
	Active    bool   `gorm:"index"`
	LastSeen  time.Time
	UpdatedAt time.Time
}

func (HydDemoHeartbeat) TableName() string { return "hyd_demo_heartbeats" }

type HydDemoAssetReading struct {
	ID        uint   `gorm:"primaryKey"`
	Kind      string `gorm:"size:32;uniqueIndex:ux_hyd_demo_asset"`
	ObjectID  uint   `gorm:"uniqueIndex:ux_hyd_demo_asset"`
	PlantID   uint   `gorm:"index"`
	OrgPath   string `gorm:"size:128;index"`
	Value     float64
	FlowM3s   float64
	Running   bool
	UpdatedAt time.Time
}

func (HydDemoAssetReading) TableName() string { return "hyd_demo_asset_readings" }

// PolishHydroDemoData creates idempotent demo observations for the current
// hydro asset ledger. Empty databases remain empty: callers may run this
// after the regular hydro seed has completed.
func PolishHydroDemoData(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("hydro demo: nil database")
	}
	if err := db.AutoMigrate(&HydDemoRainHourly{}, &HydDemoForecast24h{}, &HydDemoHeartbeat{}, &HydDemoAssetReading{}); err != nil {
		return err
	}
	if !db.Migrator().HasTable(&HydStation{}) {
		return nil
	}
	var stations []HydStation
	if err := db.Order("id").Find(&stations).Error; err != nil {
		return err
	}
	var points []HydSafetyPoint
	if db.Migrator().HasTable(&HydSafetyPoint{}) {
		if err := db.Order("id").Find(&points).Error; err != nil {
			return err
		}
	}
	var reservoirs []HydReservoir
	var levees []HydLevee
	var gates []HydGate
	if db.Migrator().HasTable(&HydReservoir{}) {
		if err := db.Order("id").Find(&reservoirs).Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable(&HydLevee{}) {
		if err := db.Order("id").Find(&levees).Error; err != nil {
			return err
		}
	}
	if db.Migrator().HasTable(&HydGate{}) {
		if err := db.Order("id").Find(&gates).Error; err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	end := now.Truncate(time.Hour)
	err := db.Transaction(func(tx *gorm.DB) error {
		for i, s := range stations {
			active := i < 37
			hb := HydDemoHeartbeat{Kind: "station", ObjectID: s.ID, PlantID: s.PlantID, OrgPath: s.OrgPath, Active: active, LastSeen: now}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "object_id"}}, DoUpdates: clause.AssignmentColumns([]string{"plant_id", "org_path", "active", "last_seen", "updated_at"})}).Create(&hb).Error; err != nil {
				return err
			}
			for hour := 0; active && hour < 24; hour++ {
				at := end.Add(-time.Duration(23-hour) * time.Hour)
				mm := 0.0
				if active {
					// Scattered showers affect a subset of sites; the area average stays mild.
					total := 0.0
					if i%3 == 0 {
						total = 5.5
					}
					if i == 0 {
						total = 5.8
					}
					// Four late-hour light-shower samples leave a mostly dry day.
					if hour >= 20 {
						mm = total / 4
					}
				}
				row := HydDemoRainHourly{PlantID: s.PlantID, StationID: s.ID, At: at, MM: mm, UpdatedAt: now}
				if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plant_id"}, {Name: "station_id"}, {Name: "at"}}, DoUpdates: clause.AssignmentColumns([]string{"mm", "updated_at"})}).Create(&row).Error; err != nil {
					return err
				}
			}
			for hour := 1; active && hour <= 24; hour++ {
				mm := 0.0
				if active {
					total := (3.6*37 - 8.4) / 36
					if i == 0 {
						total = 8.4
					}
					mm = total / 24
				}
				row := HydDemoForecast24h{PlantID: s.PlantID, StationID: s.ID, At: end.Add(time.Duration(hour) * time.Hour), MM: mm, UpdatedAt: now}
				if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plant_id"}, {Name: "station_id"}, {Name: "at"}}, DoUpdates: clause.AssignmentColumns([]string{"mm", "updated_at"})}).Create(&row).Error; err != nil {
					return err
				}
			}
		}
		for i, p := range points {
			hb := HydDemoHeartbeat{Kind: "safety_point", ObjectID: p.ID, PlantID: p.PlantID, OrgPath: p.OrgPath, Active: i < 50, LastSeen: now}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "object_id"}}, DoUpdates: clause.AssignmentColumns([]string{"plant_id", "org_path", "active", "last_seen", "updated_at"})}).Create(&hb).Error; err != nil {
				return err
			}
		}
		for i, r := range reservoirs {
			level := r.FloodLimit - 0.35 - float64(i%5)*0.04
			if i >= 10 && i < 12 {
				level = r.FloodLimit + 0.08 + float64(i-10)*0.03
			}
			row := HydDemoAssetReading{Kind: "reservoir", ObjectID: r.ID, PlantID: r.PlantID, OrgPath: r.OrgPath, Value: level, UpdatedAt: now}
			if err := hydDemoUpsertAsset(tx, &row); err != nil {
				return err
			}
		}
		for i, l := range levees {
			level := l.Warn - 0.25
			if i == 0 {
				level = l.Warn + 0.06
			}
			row := HydDemoAssetReading{Kind: "levee", ObjectID: l.ID, PlantID: l.PlantID, OrgPath: l.OrgPath, Value: level, UpdatedAt: now}
			if err := hydDemoUpsertAsset(tx, &row); err != nil {
				return err
			}
		}
		for i, g := range gates {
			running := i < 4
			flow := 0.0
			if running {
				flow = 18.5 / 4
			}
			row := HydDemoAssetReading{Kind: "gate", ObjectID: g.ID, PlantID: g.PlantID, OrgPath: g.OrgPath, FlowM3s: flow, Running: running, UpdatedAt: now}
			if err := hydDemoUpsertAsset(tx, &row); err != nil {
				return err
			}
		}
		if err := tx.Where("at < ?", end.Add(-23*time.Hour)).Delete(&HydDemoRainHourly{}).Error; err != nil {
			return err
		}
		if err := tx.Where("at <= ? OR at > ?", end, end.Add(24*time.Hour)).Delete(&HydDemoForecast24h{}).Error; err != nil {
			return err
		}
		return nil
	})
	return err
}

func hydDemoUpsertAsset(tx *gorm.DB, row *HydDemoAssetReading) error {
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "object_id"}}, DoUpdates: clause.AssignmentColumns([]string{"plant_id", "org_path", "value", "flow_m3s", "running", "updated_at"})}).Create(row).Error
}

var hydDemoStarted sync.Map

// StartHydroDemoHeartbeat refreshes active demo records every four minutes.
func StartHydroDemoHeartbeat(db *gorm.DB) {
	if db == nil {
		return
	}
	sqlDB, err := db.DB()
	if err != nil {
		return
	}
	if _, loaded := hydDemoStarted.LoadOrStore(sqlDB, true); loaded {
		return
	}
	go func() {
		defer hydDemoStarted.Delete(sqlDB)
		ticker := time.NewTicker(4 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if sqlDB.Ping() != nil {
				return
			}
			if err := PolishHydroDemoData(db); err != nil {
				log.Printf("[hydro-demo] refresh: %v", err)
			}
		}
	}()
}

func hydDemoRainData(db *gorm.DB, stations []HydStation, forecast bool) (map[uint][]HydDemoRainHourly, map[uint][]HydDemoForecast24h, bool) {
	rains := map[uint][]HydDemoRainHourly{}
	forecasts := map[uint][]HydDemoForecast24h{}
	if db == nil || len(stations) == 0 || !db.Migrator().HasTable(&HydDemoRainHourly{}) {
		return rains, forecasts, false
	}
	now := time.Now().UTC()
	end := now.Truncate(time.Hour)
	ids, plants := []uint{}, []uint{}
	refs := map[uint]uint{}
	for _, s := range stations {
		ids = append(ids, s.ID)
		plants = append(plants, s.PlantID)
		refs[s.ID] = s.PlantID
	}
	var rows []HydDemoRainHourly
	if db.Where("station_id IN ? AND plant_id IN ? AND at >= ? AND at <= ?", ids, plants, end.Add(-23*time.Hour), end).Order("at").Find(&rows).Error != nil {
		return rains, forecasts, false
	}
	for _, r := range rows {
		if refs[r.StationID] == r.PlantID && hydDemoFresh(r.UpdatedAt, now) && hydDemoValidMM(r.MM) && r.At.Equal(r.At.Truncate(time.Hour)) {
			rains[r.StationID] = append(rains[r.StationID], r)
		}
	}
	for id, rows := range rains {
		if len(rows) != 24 {
			delete(rains, id)
		}
	}
	if forecast && db.Migrator().HasTable(&HydDemoForecast24h{}) {
		var rows []HydDemoForecast24h
		if db.Where("station_id IN ? AND plant_id IN ? AND at > ? AND at <= ?", ids, plants, end, end.Add(24*time.Hour)).Order("at").Find(&rows).Error == nil {
			for _, r := range rows {
				if refs[r.StationID] == r.PlantID && hydDemoFresh(r.UpdatedAt, now) && hydDemoValidMM(r.MM) && r.At.Equal(r.At.Truncate(time.Hour)) {
					forecasts[r.StationID] = append(forecasts[r.StationID], r)
				}
			}
		}
		for id, rows := range forecasts {
			if len(rows) != 24 {
				delete(forecasts, id)
			}
		}
	}
	return rains, forecasts, len(rains)+len(forecasts) > 0
}
func hydDemoFresh(at, now time.Time) bool {
	return !at.IsZero() && !at.After(now.Add(2*time.Minute)) && now.Sub(at) <= 15*time.Minute
}
func hydDemoValidMM(v float64) bool { return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

func hydDemoApplyRainOverview(db *gorm.DB, stations []HydStation, now time.Time, out gin.H) bool {
	rains, forecasts, ok := hydDemoRainData(db, stations, true)
	if !ok {
		return false
	}
	measured, forecasted, raining := len(rains), len(forecasts), 0
	sum24, max24, sumF, maxF := 0.0, -1.0, 0.0, -1.0
	var maxName any
	unitSum, unitN, unitFSum, unitFN := map[string]float64{}, map[string]int{}, map[string]float64{}, map[string]int{}
	classes, classes12 := map[string]int{}, map[string]int{}
	var latest time.Time
	track := func(at time.Time) {
		if at.After(latest) {
			latest = at
		}
	}
	rows := out["stations"].([]gin.H)
	for _, row := range rows {
		id := row["id"].(uint)
		unit := row["unit"].(string)
		row["h1"], row["h12"], row["h24"], row["h72"], row["f24"] = nil, nil, nil, nil, nil
		row["class"], row["class12"], row["class24"] = "缺测", "缺测", "缺测"
		t29hy1Mark(row, t29hy1SourceMissing, hydQualityMissing, nil, false)
		hydDemoSetForecast(row, time.Time{})
		if records := rains[id]; len(records) == 24 {
			daily, h12 := 0.0, 0.0
			for i, r := range records {
				daily += r.MM
				if i >= 12 {
					h12 += r.MM
				}
				track(r.UpdatedAt)
			}
			at := records[23].UpdatedAt
			row["h1"], row["h12"], row["h24"] = supR(records[23].MM, 1), supR(h12, 1), supR(daily, 1)
			row["class"], row["class12"], row["class24"] = hydRainClass24(daily), hydRainClass12(h12), hydRainClass24(daily)
			classes[hydRainClass24(daily)]++
			classes12[hydRainClass12(h12)]++
			if records[23].MM > 0 {
				raining++
			}
			sum24 += daily
			if daily > max24 {
				max24, maxName = daily, row["name"]
			}
			unitSum[unit] += daily
			unitN[unit]++
			t29hy1Mark(row, "demo_observation", hydQualityGood, &at, true)
		}
		if records := forecasts[id]; len(records) == 24 {
			daily := 0.0
			for _, r := range records {
				daily += r.MM
				track(r.UpdatedAt)
			}
			row["f24"] = supR(daily, 1)
			hydDemoSetForecast(row, records[23].UpdatedAt)
			sumF += daily
			if daily > maxF {
				maxF = daily
			}
			unitFSum[unit] += daily
			unitFN[unit]++
		}
		row["color"], row["color24"], row["color12"] = hydRainColorOf(row["class"].(string)), hydRainColorOf(row["class24"].(string)), hydRainColorOf(row["class12"].(string))
	}
	sort.SliceStable(rows, func(i, j int) bool { return t29hy1RainDesc(rows[i], rows[j], "h24") })
	kpi := out["kpi"].(gin.H)
	kpi["avg24"], kpi["max24"], kpi["maxName"], kpi["avgF24"], kpi["maxF24"] = nil, nil, nil, nil, nil
	kpi["rainSource"], kpi["forecastSource"], kpi["rainingSource"] = t29hy1SourceMissing, t29hy1SourceMissing, t29hy1SourceMissing
	if measured > 0 {
		kpi["avg24"], kpi["max24"], kpi["maxName"] = supR(sum24/float64(measured), 1), supR(max24, 1), maxName
		kpi["rainSource"], kpi["rainingSource"] = "demo_observation", "demo_observation"
	}
	if forecasted > 0 {
		kpi["avgF24"], kpi["maxF24"], kpi["forecastSource"] = supR(sumF/float64(forecasted), 1), supR(maxF, 1), "demo_meteorological_forecast"
	}
	kpi["raining"], kpi["arrived"], kpi["reportRate"], kpi["alarms"] = raining, measured, hydF1Rate(measured, len(stations)), 0
	out["alarms"] = []gin.H{}
	out["trend"] = hydDemoRainTrend(rains, forecasts, now)
	c24, c12 := []gin.H{}, []gin.H{}
	for _, name := range hydRainClasses {
		c24 = append(c24, gin.H{"k": name, "n": classes[name], "color": hydRainColorOf(name)})
		c12 = append(c12, gin.H{"k": name, "n": classes12[name], "color": hydRainColorOf(name)})
	}
	out["classes"], out["classes12"] = c24, c12
	for _, group := range out["byUnit"].([]gin.H) {
		name := group["name"].(string)
		group["h24"], group["f24"] = nil, nil
		t29hy1Mark(group, t29hy1SourceMissing, hydQualityMissing, nil, false)
		hydDemoSetForecast(group, time.Time{})
		if unitN[name] > 0 {
			group["h24"] = supR(unitSum[name]/float64(unitN[name]), 2)
			t29hy1Mark(group, "demo_observation", hydQualityGood, &latest, true)
		}
		if unitFN[name] > 0 {
			group["f24"] = supR(unitFSum[name]/float64(unitFN[name]), 2)
			hydDemoSetForecast(group, latest)
		}
	}
	t29hy1Mark(kpi, hydSourceSimulated, hydQualityGood, &latest, true)
	t29hy1Mark(out, hydSourceSimulated, hydQualityGood, &latest, true)
	out["note"] = "实况与气象数值预报为持久化演示数据，不触发真实应急响应。"
	return true
}

func hydDemoSetForecast(row gin.H, at time.Time) {
	row["forecastSource"], row["forecastQuality"], row["forecastAsOf"], row["forecastCollectedAt"], row["forecastDemo"] = t29hy1SourceMissing, hydQualityMissing, nil, nil, false
	if !at.IsZero() {
		row["forecastSource"], row["forecastQuality"], row["forecastAsOf"], row["forecastCollectedAt"], row["forecastDemo"] = "demo_meteorological_forecast", hydQualityGood, at.UTC().Format(time.RFC3339Nano), at.UTC().Format(time.RFC3339Nano), true
	}
}
func hydDemoRainTrend(rains map[uint][]HydDemoRainHourly, forecasts map[uint][]HydDemoForecast24h, now time.Time) []gin.H {
	series := make([]gin.H, 0, 48)
	end := now.UTC().Truncate(time.Hour)
	for i := -23; i <= 24; i++ {
		value, cum := 0.0, 0.0
		n := 0
		source := "demo_observation"
		var at time.Time
		if i <= 0 {
			for _, rows := range rains {
				if len(rows) != 24 {
					continue
				}
				n++
				value += rows[i+23].MM
				for j := 0; j <= i+23; j++ {
					cum += rows[j].MM
				}
				if rows[23].UpdatedAt.After(at) {
					at = rows[23].UpdatedAt
				}
			}
		} else {
			source = "demo_meteorological_forecast"
			for _, rows := range forecasts {
				if len(rows) != 24 {
					continue
				}
				n++
				value += rows[i-1].MM
				for j := 0; j < i; j++ {
					cum += rows[j].MM
				}
				if rows[23].UpdatedAt.After(at) {
					at = rows[23].UpdatedAt
				}
			}
		}
		row := gin.H{"ts": end.Add(time.Duration(i) * time.Hour).UnixMilli(), "fc": i > 0, "rain": nil, "cum": nil}
		t29hy1Mark(row, t29hy1SourceMissing, hydQualityMissing, nil, false)
		if n > 0 {
			row["rain"], row["cum"] = supR(value/float64(n), 3), supR(cum/float64(n), 3)
			t29hy1Mark(row, source, hydQualityGood, &at, true)
		}
		series = append(series, row)
	}
	return series
}

func hydDemoHeartbeatRows(db *gorm.DB, ids []uint, path string, kind string) ([]HydDemoHeartbeat, bool) {
	if db == nil || !db.Migrator().HasTable(&HydDemoHeartbeat{}) || len(ids) == 0 {
		return nil, false
	}
	q := db.Where("kind = ? AND plant_id IN ?", kind, ids)
	if path != "" {
		q = q.Where("org_path LIKE ?", path+"%")
	}
	var rows []HydDemoHeartbeat
	if q.Order("object_id").Find(&rows).Error != nil || len(rows) == 0 {
		return nil, false
	}
	return rows, true
}

func hydDemoApplyFlood(db *gorm.DB, stations []HydStation, reservoirs []HydReservoir, levees []HydLevee, gates []HydGate, now time.Time, child func(string) string, out gin.H) bool {
	_, _, ok := hydDemoRainData(db, stations, true)
	if !ok {
		return false
	}
	stationRows, groups := []gin.H{}, []gin.H{}
	seen := map[string]bool{}
	for _, station := range stations {
		unit := child(station.OrgPath)
		stationRows = append(stationRows, gin.H{"id": station.ID, "name": station.Name, "unit": unit})
		if !seen[unit] {
			seen[unit] = true
			groups = append(groups, gin.H{"name": unit})
		}
	}
	rainOut := gin.H{"kpi": gin.H{}, "stations": stationRows, "byUnit": groups}
	if !hydDemoApplyRainOverview(db, stations, now, rainOut) {
		return false
	}
	rainKPI := rainOut["kpi"].(gin.H)
	kpi := out["kpi"].(gin.H)
	kpi["h24Avg"], kpi["h24Max"], kpi["f24Avg"], kpi["f24Max"] = rainKPI["avg24"], rainKPI["max24"], rainKPI["avgF24"], rainKPI["maxF24"]
	out["trend"], out["byUnit"] = rainOut["trend"], rainOut["byUnit"]
	var max12 any
	for _, row := range stationRows {
		if v, ok := row["h12"].(float64); ok {
			if max12 == nil || v > max12.(float64) {
				max12 = v
			}
		}
	}
	kpi["h12Max"] = max12
	rainClass := out["rainClass"].(gin.H)
	for _, item := range []struct {
		key      string
		value    any
		forecast bool
	}{{"h12", max12, false}, {"h24", rainKPI["max24"], false}, {"f24", rainKPI["maxF24"], true}} {
		row := gin.H{"mm": item.value, "class": "缺测", "color": hydRainColorOf("缺测")}
		t29hy1Mark(row, t29hy1SourceMissing, hydQualityMissing, nil, false)
		if v, ok := item.value.(float64); ok {
			cl := hydRainClass24(v)
			if item.key == "h12" {
				cl = hydRainClass12(v)
			}
			row["class"], row["color"] = cl, hydRainColorOf(cl)
			source := "demo_observation"
			if item.forecast {
				source = "demo_meteorological_forecast"
			}
			t29hy1Mark(row, source, hydQualityGood, &now, true)
		}
		rainClass[item.key] = row
	}
	riskByUnit := map[string][]gin.H{}
	resIDs := make([]uint, 0, len(reservoirs))
	for _, a := range reservoirs {
		resIDs = append(resIDs, a.ID)
	}
	levIDs := make([]uint, 0, len(levees))
	for _, a := range levees {
		levIDs = append(levIDs, a.ID)
	}
	gateIDs := make([]uint, 0, len(gates))
	for _, a := range gates {
		gateIDs = append(gateIDs, a.ID)
	}
	resRows, hasRes := hydDemoAssetRows(db, "reservoir", resIDs)
	levRows, hasLev := hydDemoAssetRows(db, "levee", levIDs)
	gateRows, hasGate := hydDemoAssetRows(db, "gate", gateIDs)
	if hasRes || hasLev || hasGate {
		overLimit, overWarn, overGuard := 0, 0, 0
		hot := make([]gin.H, 0, 3)
		if hasRes {
			for _, a := range reservoirs {
				if r, ok := resRows[a.ID]; ok && r.Value > a.FloodLimit {
					overLimit++
					item := gin.H{"kind": "水库", "name": a.Name, "v": supR(r.Value, 2), "ref": a.FloodLimit, "gap": supR(r.Value-a.FloodLimit, 2), "text": "超汛限", "demo": true}
					t29hy1Mark(item, "demo_telemetry", hydQualityGood, &r.UpdatedAt, true)
					hot = append(hot, item)
					riskByUnit[child(a.OrgPath)] = append(riskByUnit[child(a.OrgPath)], item)
				}
			}
		}
		if hasLev {
			for _, a := range levees {
				if r, ok := levRows[a.ID]; ok && r.Value > a.Warn {
					overWarn++
					if r.Value > a.Guard {
						overWarn--
						overGuard++
					}
					item := gin.H{"kind": "堤防", "name": a.Name, "v": supR(r.Value, 2), "ref": a.Warn, "gap": supR(r.Value-a.Warn, 2), "text": hydLeveeState(a, r.Value), "demo": true}
					t29hy1Mark(item, "demo_telemetry", hydQualityGood, &r.UpdatedAt, true)
					hot = append(hot, item)
					riskByUnit[child(a.OrgPath)] = append(riskByUnit[child(a.OrgPath)], item)
				}
			}
		}
		pumpOn, pumpFlow := 0, 0.0
		if hasGate {
			for _, g := range gates {
				if r, ok := gateRows[g.ID]; ok {
					if r.Running {
						pumpOn++
					}
					pumpFlow += r.FlowM3s
				}
			}
		}
		if kpi, ok := out["kpi"].(gin.H); ok {
			if hasRes {
				kpi["overLimit"] = overLimit
			}
			if hasLev {
				kpi["overWarn"], kpi["overGuard"] = overWarn, overGuard
			}
			if hasGate {
				kpi["pumpOn"], kpi["pumpFlow"], kpi["ecologicalFlow"], kpi["drainageFlow"] = pumpOn, supR(pumpFlow, 1), supR(pumpFlow, 1), 0.0
			}
		}
		if hasRes || hasLev {
			out["hot"] = hot
		}
	}
	for _, group := range out["byUnit"].([]gin.H) {
		name := group["name"].(string)
		objects := riskByUnit[name]
		if objects == nil {
			objects = []gin.H{}
		}
		group["risk"], group["riskObjects"] = len(objects), objects
	}
	out["suggest"] = gin.H{"level": 0, "name": "不启动", "action": hydLvAction[0], "reasons": []string{"晴转局部小阵雨，保持日常巡查和生态调度。", "实况、预报与水位为持久化演示数据，不触发真实应急响应。"}}
	t29hy1Mark(out["suggest"].(gin.H), hydSourceSimulated, hydQualityGood, &now, true)
	if view, ok := out["view"].(gin.H); ok {
		view["canLaunch"] = false
		view["launchBlockReason"] = "晴天演示数据不触发应急响应"
	}
	t29hy1Mark(out, "demo_observation", hydQualityGood, &now, true)
	return true
}

func hydDemoAssetRows(db *gorm.DB, kind string, ids []uint) (map[uint]HydDemoAssetReading, bool) {
	rows := map[uint]HydDemoAssetReading{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&HydDemoAssetReading{}) {
		return rows, false
	}
	var list []HydDemoAssetReading
	if db.Where("kind = ? AND object_id IN ?", kind, ids).Find(&list).Error != nil || len(list) == 0 {
		return rows, false
	}
	now := time.Now().UTC()
	for _, row := range list {
		if hydDemoFresh(row.UpdatedAt, now) && hydDemoValidMM(row.Value) && hydDemoValidMM(row.FlowM3s) {
			rows[row.ObjectID] = row
		}
	}
	return rows, len(rows) > 0
}

func hydDemoApplyReservoirOverview(db *gorm.DB, assets []HydReservoir, gates []HydGate, now time.Time, out gin.H) bool {
	ids := make([]uint, 0, len(assets))
	for _, a := range assets {
		ids = append(ids, a.ID)
	}
	readings, hasReservoirs := hydDemoAssetRows(db, "reservoir", ids)
	gateIDs := make([]uint, 0, len(gates))
	for _, gate := range gates {
		gateIDs = append(gateIDs, gate.ID)
	}
	gateRows, hasGates := hydDemoAssetRows(db, "gate", gateIDs)
	if !hasReservoirs && !hasGates {
		return false
	}
	rows := map[uint]gin.H{}
	for _, row := range out["reservoirs"].([]gin.H) {
		rows[row["id"].(uint)] = row
	}
	over := 0
	for _, asset := range assets {
		reading, exists := readings[asset.ID]
		row := rows[asset.ID]
		if !exists || row == nil {
			continue
		}
		level := reading.Value
		state := hydResState(asset, level)
		gap := supR(level-asset.FloodLimit, 2)
		if level > asset.FloodLimit {
			over++
		}
		row["level"], row["gap"], row["state"], row["demo"] = level, gap, state, true
		row["collectedAt"], row["asOf"] = reading.UpdatedAt, reading.UpdatedAt
	}
	if kpi, ok := out["kpi"].(gin.H); ok && hasReservoirs {
		kpi["overLimit"] = over
	}
	if hasGates {
		on, unitsOn, flow := 0, 0, 0.0
		for _, row := range out["gates"].([]gin.H) {
			reading, exists := gateRows[row["id"].(uint)]
			if exists {
				running := 0
				state := "备用"
				if reading.Running {
					running, state = 1, "运行"
					on++
				}
				row["on"], row["flow"], row["state"] = running, reading.FlowM3s, state
				t29hy1Mark(row, "demo_telemetry", hydQualityGood, &reading.UpdatedAt, true)
			}
			n, _ := row["on"].(int)
			unitsOn += n
			flow += row["flow"].(float64)
		}
		kpi := out["kpi"].(gin.H)
		kpi["running"], kpi["unitsOn"], kpi["pump"] = on, unitsOn, supR(flow, 1)
	}
	t29hy1Stamp(out, true, &now)
	return true
}

func hydDemoApplyLeveeOverview(db *gorm.DB, assets []HydLevee, now time.Time, out gin.H) bool {
	ids := make([]uint, 0, len(assets))
	for _, a := range assets {
		ids = append(ids, a.ID)
	}
	readings, ok := hydDemoAssetRows(db, "levee", ids)
	if !ok {
		return false
	}
	rows := map[uint]gin.H{}
	for _, row := range out["levees"].([]gin.H) {
		rows[row["id"].(uint)] = row
	}
	over := 0
	for _, asset := range assets {
		reading, exists := readings[asset.ID]
		row := rows[asset.ID]
		if !exists || row == nil {
			continue
		}
		level := reading.Value
		state := hydLeveeState(asset, level)
		gap := supR(level-asset.Warn, 2)
		if level > asset.Warn {
			over++
		}
		row["level"], row["gap"], row["state"], row["demo"] = level, gap, state, true
		row["collectedAt"], row["asOf"] = reading.UpdatedAt, reading.UpdatedAt
	}
	if kpi, ok := out["kpi"].(gin.H); ok {
		kpi["overWarn"], kpi["overGuard"] = over, 0
	}
	t29hy1Stamp(out, true, &now)
	return true
}

// Only records matching both the scoped asset and its plant may override F1.
func hydDemoF1Seen(db *gorm.DB, kind string, refs map[uint]SupOrgRef, now time.Time) map[uint]time.Time {
	if len(refs) == 0 || !db.Migrator().HasTable(&HydDemoHeartbeat{}) {
		return nil
	}
	ids, plants := []uint{}, []uint{}
	for id, ref := range refs {
		ids = append(ids, id)
		plants = append(plants, ref.PlantID)
	}
	var rows []HydDemoHeartbeat
	if db.Where("kind = ? AND object_id IN ? AND plant_id IN ?", kind, ids, plants).Find(&rows).Error != nil {
		return nil
	}
	result := map[uint]time.Time{}
	for _, row := range rows {
		ref, ok := refs[row.ObjectID]
		if !ok || ref.PlantID != row.PlantID || ref.OrgPath != row.OrgPath || !hydDemoFresh(row.UpdatedAt, now) {
			continue
		}
		last := time.Time{}
		if row.Active && !row.LastSeen.After(now.Add(2*time.Minute)) {
			last = row.LastSeen
		}
		result[row.ObjectID] = last
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
func hydDemoApplyF1(db *gorm.DB, stations []HydStation, points []HydSafetyPoint, now time.Time, out gin.H) bool {
	stationRefs, pointRefs := map[uint]SupOrgRef{}, map[uint]SupOrgRef{}
	for _, s := range stations {
		stationRefs[s.ID] = s.SupOrgRef
	}
	for _, p := range points {
		pointRefs[p.ID] = p.SupOrgRef
	}
	stationSeen := hydDemoF1Seen(db, "station", stationRefs, now)
	pointSeen := hydDemoF1Seen(db, "safety_point", pointRefs, now)
	if stationSeen != nil {
		out["hydro"] = hydF1StationReport(stations, now, stationSeen)
	}
	if pointSeen != nil {
		out["eng"] = hydF1PointReport(points, now, pointSeen)
	}
	_, forecasts, _ := hydDemoRainData(db, stations, true)
	if len(forecasts) > 0 {
		maxHour, max24, sum := 0.0, -1.0, 0.0
		var at time.Time
		maxID := uint(0)
		for id, rows := range forecasts {
			daily := 0.0
			for _, row := range rows {
				daily += row.MM
				maxHour = math.Max(maxHour, row.MM)
				if row.UpdatedAt.After(at) {
					at = row.UpdatedAt
				}
			}
			sum += daily
			if daily > max24 {
				max24, maxID = daily, id
			}
		}
		maxName := ""
		for _, s := range stations {
			if s.ID == maxID {
				maxName = s.Name
			}
		}
		meteo := hydF1Meteo(stations, now)
		meteo["radar"], meteo["coverPct"], meteo["maxHourMm"], meteo["maxStation"] = "已接入气象数值预报演示报文（逐时24点）", hydF1Rate(len(forecasts), len(stations)), supR(maxHour, 3), maxName
		meteo["avg24Mm"], meteo["max24Mm"] = supR(sum/float64(len(forecasts)), 1), supR(max24, 1)
		for _, row := range meteo["forecast"].([]gin.H) {
			hours := row["hours"].(int)
			total := 0.0
			for _, records := range forecasts {
				for i := 0; i < hours; i++ {
					total += records[i].MM
				}
			}
			row["mm"] = supR(total/float64(len(forecasts)), 1)
			t29hy1Mark(row, "demo_meteorological_forecast", hydQualityGood, &at, true)
		}
		t29hy1Mark(meteo, "demo_meteorological_forecast", hydQualityGood, &at, true)
		out["meteo"] = meteo
	}
	enabled := stationSeen != nil || pointSeen != nil || len(forecasts) > 0
	if enabled {
		out["note"] = "气象预报、测站与工程监测到报采用持久化演示记录，缺报点保留维护状态。"
	}
	return enabled
}
