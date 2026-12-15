package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29dr1TestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Plant{}, &model.Org{}, &model.DrainZone{}, &model.Manhole{}, &model.PipeSegment{}, &model.Household{}, &model.PumpStation{}, &model.MonitorPoint{}, &DrCrossConnect{}, &DrPipeSensor{}, &DrWaterFingerprint{}, &DrOverflowEvent{}, &DrStorageCurve{}, &IotBind{}, &IotProperty{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY,point_id INTEGER,ts DATETIME,value DOUBLE NULL,q INTEGER NULL,source VARCHAR(16))",
		"CREATE TABLE device_readings (id INTEGER PRIMARY KEY,device_id INTEGER,code VARCHAR(16),ts DATETIME,value DOUBLE NULL,q INTEGER NULL,source VARCHAR(16))",
		"CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY,plant_id INTEGER,point_code VARCHAR(128),value DOUBLE NULL,q INTEGER NULL,dev_ts DATETIME NULL,recv_ts DATETIME,source VARCHAR(16),sample_sec INTEGER)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &H{DB: db}
}

func t29dr1Point(t *testing.T, h *H, plant uint, code, kind, target string, targetID uint, unit string) model.MonitorPoint {
	t.Helper()
	p := model.MonitorPoint{PlantID: plant, Code: code, Kind: kind, Target: target, TargetID: targetID, Unit: unit, Last: 999, Online: true}
	if err := h.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

func t29dr1PutLatest(t *testing.T, h *H, p model.MonitorPoint, value any, source string, q any, at time.Time, period int) {
	t.Helper()
	if err := h.DB.Exec("INSERT OR REPLACE INTO iot_point_latest(point_id,plant_id,point_code,value,q,recv_ts,source,sample_sec) VALUES(?,?,?,?,?,?,?,?)", p.ID, p.PlantID, p.Code, value, q, at, source, period).Error; err != nil {
		t.Fatal(err)
	}
}

func t29dr1PutHistory(t *testing.T, h *H, p model.MonitorPoint, value any, source string, q any, at time.Time) {
	t.Helper()
	if err := h.DB.Exec("INSERT INTO monitor_readings(point_id,value,source,q,ts) VALUES(?,?,?,?,?)", p.ID, value, source, q, at).Error; err != nil {
		t.Fatal(err)
	}
}

func t29dr1Request(t *testing.T, handle func(*gin.Context), ids []uint, path string) gin.H {
	t.Helper()
	gin.SetMode(gin.TestMode)
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest("GET", path, nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: ids})
	handle(c)
	var body struct {
		Code int
		Data gin.H
	}
	if err := json.Unmarshal(writer.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if writer.Code != 200 || body.Code != 0 {
		t.Fatalf("unexpected response: status %d code %d", writer.Code, body.Code)
	}
	return body.Data
}

func TestT29DR1LatestContract(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		name, source string
		q            any
		value        any
		age          time.Duration
		period       int
		want         bool
	}{
		{"mqtt", "mqtt", 0, 12.0, time.Minute, 0, true},
		{"floor boundary", "mqtt", 0, 12.0, 15 * time.Minute, 0, true},
		{"over floor", "mqtt", 0, 12.0, 15*time.Minute + time.Nanosecond, 0, false},
		{"long cadence", "mqtt", 0, 12.0, 59 * time.Minute, 1200, true},
		{"over cadence", "mqtt", 0, 12.0, 61 * time.Minute, 1200, false},
		{"seed", "seed", 0, 12.0, time.Minute, 0, false},
		{"demo feed", "demo_feed", 0, 12.0, time.Minute, 0, false},
		{"simulated", "simulated", 0, 12.0, time.Minute, 0, false},
		{"null quality", "mqtt", nil, 12.0, time.Minute, 0, false},
		{"bad quality 2", "mqtt", 2, 12.0, time.Minute, 0, false},
		{"bad quality 3", "mqtt", 3, 12.0, time.Minute, 0, false},
		{"bad quality 4", "mqtt", 4, 12.0, time.Minute, 0, false},
		{"bad quality 6", "mqtt", 6, 12.0, time.Minute, 0, false},
		{"null value", "mqtt", 0, nil, time.Minute, 0, false},
		{"future received", "mqtt", 0, 12.0, -time.Minute, 0, false},
	}
	points := []model.MonitorPoint{}
	want := map[uint]bool{}
	for i, tc := range tests {
		p := t29dr1Point(t, h, 1, fmt.Sprintf("latest-%d", i), "flow", "manhole", 1, "m³/h")
		points = append(points, p)
		want[p.ID] = tc.want
		t29dr1PutLatest(t, h, p, tc.value, tc.source, tc.q, now.Add(-tc.age), tc.period)
	}
	// An older normal history row must never replace a rejected latest row.
	t29dr1PutHistory(t, h, points[6], 98.0, "mqtt", 0, now.Add(-2*time.Minute))
	got := h.t29dr1Latest(points, now)
	for i, p := range points {
		_, ok := got[p.ID]
		if ok != want[p.ID] {
			t.Errorf("%s: measured=%v, want %v", tests[i].name, ok, want[p.ID])
		}
	}
	p := points[0]
	for _, update := range []string{"plant_id=2", "point_code='mismatch'", "dev_ts='2099-01-01 00:00:00'"} {
		t29dr1PutLatest(t, h, p, 12.0, "mqtt", 0, now.Add(-time.Minute), 0)
		if err := h.DB.Exec("UPDATE iot_point_latest SET "+update+" WHERE point_id=?", p.ID).Error; err != nil {
			t.Fatal(err)
		}
		if len(h.t29dr1Latest([]model.MonitorPoint{p}, now)) != 0 {
			t.Fatalf("invalid latest identity/time accepted: %s", update)
		}
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		q := int8(0)
		if t29dr1Valid(t29dr1Sample{Value: &value, Q: &q, Source: "mqtt"}) {
			t.Fatal("nonfinite accepted")
		}
	}
}

func TestT29DR1LatestConfiguredCadenceAndMissingTables(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Now()
	p := t29dr1Point(t, h, 1, "cadence", "flow", "manhole", 1, "m³/h")
	if err := h.DB.Create(&IotProperty{ProductKey: "slow", Code: "flow", SampleSec: 1200}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotBind{ProductKey: "slow", PropCode: "flow", IotCode: "slow-1", Target: "monitor", TargetID: p.ID}).Error; err != nil {
		t.Fatal(err)
	}
	t29dr1PutLatest(t, h, p, 20.0, "mqtt", 0, now.Add(-40*time.Minute), 1)
	if len(h.t29dr1Latest([]model.MonitorPoint{p}, now)) != 1 {
		t.Fatal("configured 3x cadence must override persisted cadence")
	}
	if err := h.DB.Exec("DROP TABLE iot_point_latest").Error; err != nil {
		t.Fatal(err)
	}
	if len(h.t29dr1Latest([]model.MonitorPoint{p}, now)) != 0 {
		t.Fatal("absent latest should be missing")
	}
	if err := h.DB.Exec("CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if len(h.t29dr1Latest([]model.MonitorPoint{p}, now)) != 0 {
		t.Fatal("broken latest schema should be missing")
	}
}

func TestT29DR1HistoryRequiresProvenanceAndUnambiguousSamples(t *testing.T) {
	h := t29dr1TestDB(t)
	p := t29dr1Point(t, h, 1, "history", "flow", "manhole", 1, "m³/h")
	now := time.Now().Truncate(time.Hour)
	t29dr1PutHistory(t, h, p, 10.0, "mqtt", 0, now.Add(-time.Hour))
	t29dr1PutHistory(t, h, p, 10.0, "mqtt", 0, now.Add(-time.Hour))
	t29dr1PutHistory(t, h, p, 20.0, "mqtt", 0, now.Add(-2*time.Hour))
	t29dr1PutHistory(t, h, p, 25.0, "mqtt", 0, now.Add(-2*time.Hour))
	t29dr1PutHistory(t, h, p, 30.0, "mqtt", 0, now.Add(-3*time.Hour))
	t29dr1PutHistory(t, h, p, 30.0, "demo_feed", 0, now.Add(-3*time.Hour))
	t29dr1PutHistory(t, h, p, 1000.0, "mqtt", 6, now.Add(-4*time.Hour))
	t29dr1PutHistory(t, h, p, 1000.0, "seed", 0, now.Add(-5*time.Hour))
	t29dr1PutHistory(t, h, p, 1000.0, "mqtt", 0, now.Add(time.Hour))
	samples := h.t29dr1History([]model.MonitorPoint{p}, now.Add(-7*time.Hour), now)
	if len(samples) != 1 || *samples[0].Value != 10 {
		t.Fatalf("only one deduplicated measured sample expected, got %d", len(samples))
	}
	if err := h.DB.Exec("DROP TABLE monitor_readings").Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("CREATE TABLE monitor_readings(id INTEGER PRIMARY KEY,point_id INTEGER,ts DATETIME,value DOUBLE)").Error; err != nil {
		t.Fatal(err)
	}
	if len(h.t29dr1History([]model.MonitorPoint{p}, now.Add(-7*time.Hour), now)) != 0 {
		t.Fatal("legacy history cannot prove measured provenance")
	}
}

func TestT29DR1SensorFactorsNeverRetainSeedOrCrossPlantValues(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Now()
	p := t29dr1Point(t, h, 1, iotPtCode("Q", 7, "cod"), "quality", "manhole", 7, "mg/L")
	t29dr1PutLatest(t, h, p, 750.0, "mqtt", 0, now.Add(-time.Minute), 0)
	rows := []DrPipeSensor{{ID: 1, PlantID: 1, ManholeID: 7, Kind: "quality", MetricsJSON: "{\"cod\":1,\"nh3\":999,\"series\":[999]}", Online: true, Alarm: true}, {ID: 2, PlantID: 2, ManholeID: 7, Kind: "quality", MetricsJSON: "{\"cod\":999,\"nh3\":999}", Alarm: true}}
	got := h.drPipeSensorIot(rows, now)
	if !got[1] || got[2] || !rows[0].Alarm || rows[1].Alarm || rows[1].Online {
		t.Fatal("sensor read must require same plant and measured factor")
	}
	var metrics gin.H
	if err := json.Unmarshal([]byte(rows[0].MetricsJSON), &metrics); err != nil {
		t.Fatal(err)
	}
	if metrics["cod"] != 750.0 || metrics["nh3"] != nil || metrics["series"] != nil {
		t.Fatalf("partial telemetry retained seed metrics: %+v", metrics)
	}
	meta := metrics["dataMeta"].(map[string]any)
	if meta["cod"].(map[string]any)["asOf"] == nil || meta["nh3"].(map[string]any)["source"] != "missing" {
		t.Fatal("per-factor metadata required")
	}
	t29dr1PutLatest(t, h, p, 750.0, "demo_feed", 0, now.Add(-time.Minute), 0)
	if len(h.drPipeSensorIot(rows, now)) != 0 || rows[0].Alarm || rows[0].Online {
		t.Fatal("demo feed must clear alarm and online flags")
	}
}

func TestT29DR1DeviceHookRejectsNewerBadAndDemoRows(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Now()
	for _, r := range []struct {
		ID     uint
		Source string
		Q      int
		Age    time.Duration
	}{{1, "mqtt", 0, 2 * time.Minute}, {1, "demo_feed", 0, time.Minute}, {2, "mqtt", 0, time.Minute}, {3, "mqtt", 6, time.Minute}, {4, "mqtt", 0, 16 * time.Minute}} {
		if err := h.DB.Exec("INSERT INTO device_readings(device_id,code,value,q,source,ts) VALUES(?,'current',23,?,?,?)", r.ID, r.Q, r.Source, now.Add(-r.Age)).Error; err != nil {
			t.Fatal(err)
		}
	}
	vals, hit := h.drPumpRtuLatest([]uint{1, 2, 3, 4}, now)
	if len(vals) != 1 || !hit[2] || vals[2]["current"] != 23 {
		t.Fatalf("only fresh MQTT current is eligible: %+v", vals)
	}
}

func TestT29DR1HouseholdRulesUseIndependentFactors(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Now().Truncate(time.Minute)
	hh := model.Household{PlantID: 1, Code: "HH-T29DR1", Name: "企业", Industry: "工业", Permit: "有效"}
	if err := h.DB.Create(&hh).Error; err != nil {
		t.Fatal(err)
	}
	points := []model.MonitorPoint{}
	for _, factor := range []string{"cod", "nh3", "cond", "flow"} {
		p := t29dr1Point(t, h, 1, "household-"+factor, "quality", "household", hh.ID, "mg/L")
		p.Limit = 100
		h.DB.Model(&p).Update("limit", 100)
		points = append(points, p)
		if err := h.DB.Create(&IotBind{IotCode: "device-" + factor, ProductKey: "household", PropCode: factor, Target: "monitor", TargetID: p.ID}).Error; err != nil {
			t.Fatal(err)
		}
		t29dr1PutLatest(t, h, p, 200.0, "mqtt", 0, now.Add(-time.Minute), 0)
		t29dr1PutHistory(t, h, p, 100.0, "mqtt", 0, now.Add(-2*time.Hour))
		t29dr1PutHistory(t, h, p, 9999.0, "demo_feed", 0, now.Add(-3*time.Hour))
	}
	fs := h.t29dr1HouseholdFactors(points, now)
	item := t29dr1HouseholdEval(hh, fs[hh.ID])
	if len(item["rules"].([]string)) != 3 {
		t.Fatalf("all three measured rules must coexist: %+v", item["rules"])
	}
	if item["condBase"] != 100.0 || item["flowBase"] != 100.0 {
		t.Fatal("baseline must exclude demonstration rows")
	}
	t29dr1PutLatest(t, h, points[2], 200.0, "seed", 0, now.Add(-time.Minute), 0)
	t29dr1PutLatest(t, h, points[3], 200.0, "mqtt", 6, now.Add(-time.Minute), 0)
	fs = h.t29dr1HouseholdFactors(points, now)
	item = t29dr1HouseholdEval(hh, fs[hh.ID])
	states := item["ruleStates"].(gin.H)
	if len(item["rules"].([]string)) != 1 || item["conductivity"] != nil || item["flow"] != nil || states["cond_spike"].(gin.H)["status"] != "未监测" || states["flow_anomaly"].(gin.H)["hit"] != nil {
		t.Fatal("COD must not activate conductivity or flow rules")
	}
	missing := t29dr1HouseholdEval(hh, nil)
	if missing["source"] != "missing" || missing["score"] != nil || missing["cod"] != nil {
		t.Fatal("unmonitored household must remain missing")
	}
	body := t29dr1Request(t, h.drHouseholdSituation, []uint{1}, "/api/drainage/households/situation")
	if len(body["observations"].([]any)) != 1 || body["overDischarge"].(map[string]any)["monitoredCount"] != 1.0 {
		t.Fatal("measured households must not depend on seeded telemetry table")
	}
	body = t29dr1Request(t, h.drHouseholdSituation, []uint{2}, "/api/drainage/households/situation")
	if len(body["observations"].([]any)) != 0 {
		t.Fatal("household scope leaked")
	}
}

func TestT29DR1RainDryFlowUsesPairedMeasuredHours(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	zones := []model.DrainZone{{PlantID: 1, Code: "zone-1", Name: "片区", AreaKm2: 100}, {PlantID: 1, Code: "zone-2", Name: "无点片区", AreaKm2: 999}}
	for i := range zones {
		if err := h.DB.Create(&zones[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	mh := model.Manhole{PlantID: 1, ZoneID: zones[0].ID, Code: "flow-manhole"}
	if err := h.DB.Create(&mh).Error; err != nil {
		t.Fatal(err)
	}
	flow := t29dr1Point(t, h, 1, "paired-flow", "flow", "manhole", mh.ID, "m³/h")
	rain := t29dr1Point(t, h, 1, "paired-rain", "rain", "river", 1, "mm/h")
	for i, v := range []float64{10, 20, 30, 50} {
		at := now.Add(-time.Duration(4-i) * time.Hour)
		t29dr1PutHistory(t, h, flow, v, "mqtt", 0, at)
		r := 0.0
		if i > 1 {
			r = 1
		}
		t29dr1PutHistory(t, h, rain, r, "mqtt", 0, at)
	}
	t29dr1PutHistory(t, h, flow, 9999.0, "seed", 0, now.Add(-5*time.Hour))
	t29dr1PutHistory(t, h, rain, 1.0, "mqtt", 0, now.Add(-5*time.Hour))
	t29dr1PutHistory(t, h, flow, 9999.0, "mqtt", 0, now.Add(-6*time.Hour))
	t29dr1PutHistory(t, h, rain, 1.0, "demo_feed", 0, now.Add(-6*time.Hour))
	out := h.t29dr1Infiltration([]uint{1}, zones, map[uint]string{}, now)
	rows := out["zones"].([]gin.H)
	row := rows[0]
	if row["dryFlowM3d"] != 360.0 || row["rainFlowM3d"] != 960.0 || row["infiltrationM3d"] != 600.0 || row["dryHours"] != 2 || row["rainHours"] != 2 {
		t.Fatalf("unexpected paired-hour result: %+v", row)
	}
	if row["source"] != "estimated" || row["dataMeta"].(gin.H)["dryFlowM3d"].(gin.H)["source"] != "measured" || rows[1]["dryFlowM3d"] != nil || rows[1]["source"] != "missing" {
		t.Fatal("measured flow and estimated infiltration need separate provenance")
	}
	zones[0].AreaKm2 = 100000
	after := h.t29dr1Infiltration([]uint{1}, zones, map[uint]string{}, now)
	if after["totalInfilM3d"] != out["totalInfilM3d"] {
		t.Fatal("area must not affect measured flow")
	}
	if err := h.DB.Exec("DELETE FROM monitor_readings WHERE point_id=?", rain.ID).Error; err != nil {
		t.Fatal(err)
	}
	missing := h.t29dr1Infiltration([]uint{1}, zones, map[uint]string{}, now)
	if missing["totalInfilM3d"] != nil || missing["source"] != "missing" {
		t.Fatal("missing rain must not count as dry weather")
	}
}

func TestT29DR1TwinUsesLatestAndScope(t *testing.T) {
	h := t29dr1TestDB(t)
	now := time.Now()
	z := model.DrainZone{PlantID: 1, Code: "twin-zone", Name: "片区"}
	h.DB.Create(&z)
	mh := model.Manhole{PlantID: 1, ZoneID: z.ID, Code: "twin-mh"}
	h.DB.Create(&mh)
	seg := model.PipeSegment{PlantID: 1, ZoneID: z.ID, Code: "twin-pipe", Diameter: 1000}
	h.DB.Create(&seg)
	level := t29dr1Point(t, h, 1, "twin-level", "level", "manhole", mh.ID, "m")
	station := model.PumpStation{PlantID: 1, ZoneID: z.ID, Code: "twin-pump", Level: 999}
	h.DB.Create(&station)
	pump := t29dr1Point(t, h, 1, "twin-pump-level", "level", "pump", station.ID, "m")
	missing := t29dr1Request(t, h.drTwinSituation, []uint{1}, "/api/drainage/twin/situation")
	if missing["fullness"].(map[string]any)["avg"] != nil || missing["pumps3d"].([]any)[0].(map[string]any)["level"] != nil {
		t.Fatal("twin must not use registry Last or pump Level as telemetry")
	}
	t29dr1PutLatest(t, h, level, 0.9, "mqtt", 0, now.Add(-time.Minute), 0)
	t29dr1PutLatest(t, h, pump, 2.1, "mqtt", 0, now.Add(-time.Minute), 0)
	measured := t29dr1Request(t, h.drTwinSituation, []uint{1}, "/api/drainage/twin/situation")
	if measured["fullness"].(map[string]any)["avg"] != 0.9 || measured["pumps3d"].([]any)[0].(map[string]any)["level"] != 2.1 {
		t.Fatal("twin should use valid latest values")
	}
	scoped := t29dr1Request(t, h.drTwinSituation, []uint{2}, "/api/drainage/twin/situation")
	if len(scoped["pumps3d"].([]any)) != 0 || scoped["fullness"].(map[string]any)["avg"] != nil {
		t.Fatal("twin scope leaked")
	}
	// A query failure is still a successful missing-data response.
	if err := h.DB.Exec("DROP TABLE iot_point_latest").Error; err != nil {
		t.Fatal(err)
	}
	body := t29dr1Request(t, h.drTwinSituation, []uint{1}, "/api/drainage/twin/situation")
	if body["source"] != "missing" {
		t.Fatal("missing latest table must degrade without HTTP 500")
	}
}

func TestT29DR1AnalysisAndSensorMissingResponses(t *testing.T) {
	h := t29dr1TestDB(t)
	z := model.DrainZone{PlantID: 1, Code: "api-zone", Name: "无点片区", AreaKm2: 500}
	if err := h.DB.Create(&z).Error; err != nil {
		t.Fatal(err)
	}
	sensor := DrPipeSensor{PlantID: 1, ZoneID: z.ID, ManholeID: 7, Code: "api-sensor", Kind: "quality", Online: true, Alarm: true, AlarmReason: "seed", MetricsJSON: "{\"cod\":999}"}
	if err := h.DB.Create(&sensor).Error; err != nil {
		t.Fatal(err)
	}
	body := t29dr1Request(t, h.drNetAnalysis, []uint{1}, "/api/drainage/network/analysis")
	inf := body["infiltration"].(map[string]any)
	if inf["totalInfilM3d"] != nil || inf["source"] != "missing" {
		t.Fatal("area-only zone must have missing infiltration")
	}
	body = t29dr1Request(t, h.drNetSensors, []uint{1}, "/api/drainage/network/sensors")
	row := body["items"].([]any)[0].(map[string]any)
	if row["source"] != "missing" || row["asOf"] != nil || row["alarm"] != false || row["metrics"].(map[string]any)["cod"] != nil {
		t.Fatal("API must scrub missing sensor facts")
	}
	for _, handler := range []func(*gin.Context){h.drNetAnalysis, h.drTwinSituation, h.drHouseholdSituation} {
		// Explicit plantId cannot expand the middleware scope.
		data := t29dr1Request(t, handler, []uint{1}, "/api/drainage?plantId=2")
		if full, ok := data["fullness"].(map[string]any); ok && full["avg"] != nil {
			t.Fatal("requested plant expanded scope")
		}
	}
}
