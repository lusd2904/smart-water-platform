package handler

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"math"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
	"time"
)

func t29wwTestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err = db.AutoMigrate(&model.Plant{}, &model.ProcessUnit{}, &model.MonitorPoint{}, &model.MetricPoint{}, &IotBind{}, &IotDevice{}, &IotProperty{}, &t29i7IotPointLatest{}, &WwUnitSensor{}, &WwQualityFlag{}, &WwControlLog{}, &BizLabRecord{}, &WwtpPermitLimit{}); err != nil {
		t.Fatal(err)
	}
	t29wwExec(t, db, "CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY,point_id INTEGER,ts DATETIME,value REAL,q INTEGER,source TEXT,recv_ts DATETIME)")
	return &H{DB: db}
}
func t29wwExec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}
func t29wwCreate(t *testing.T, db *gorm.DB, row any) {
	t.Helper()
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
}
func t29wwTestBinding(t *testing.T, h *H, pid, unitID uint, product, prop, code, unit, kind string, sec int, value float64, q int8, source string, recv time.Time) t29wwBinding {
	t.Helper()
	device := IotDevice{IotCode: code, PlantID: pid, TargetType: "plant", TargetID: pid, ProductKey: product}
	if unitID > 0 {
		device.TargetType = "plant_unit"
		device.TargetID = unitID
	}
	t29wwCreate(t, h.DB, &device)
	t29wwCreate(t, h.DB, &IotProperty{ProductKey: product, Code: prop, Unit: unit, Kind: kind, SampleSec: sec})
	point := model.MonitorPoint{PlantID: pid, Code: code, Kind: "quality", Target: device.TargetType, TargetID: device.TargetID}
	t29wwCreate(t, h.DB, &point)
	t29wwCreate(t, h.DB, &IotBind{IotCode: code, ProductKey: product, PropCode: prop, Target: "monitor", TargetID: point.ID, TargetCode: code})
	if kind == "accum" {
		t29wwCreate(t, h.DB, &IotBind{IotCode: code, ProductKey: product, PropCode: prop, Target: "metric", TargetID: pid, TargetCode: prop, Agg: "sum"})
	}
	devTS := recv
	t29wwCreate(t, h.DB, &t29i7IotPointLatest{PointID: point.ID, PlantID: pid, PointCode: code, IotCode: code, PropCode: prop, Value: &value, Q: q, DevTS: &devTS, RecvTS: recv, Source: source, SampleSec: sec})
	return t29wwBinding{PointID: point.ID, PointCode: code, IotCode: code, PropCode: prop, ProductKey: product, TargetType: device.TargetType, TargetID: device.TargetID, SampleSec: sec, Unit: unit, Kind: kind, Agg: "sum"}
}
func t29wwHistory(t *testing.T, h *H, b t29wwBinding, start time.Time, n int, value float64) {
	t.Helper()
	for i := 0; i < n; i++ {
		at := start.Add(time.Duration(i*b.SampleSec) * time.Second)
		t29wwExec(t, h.DB, "INSERT INTO monitor_readings(point_id,ts,value,q,source,recv_ts) VALUES(?,?,?,?,?,?)", b.PointID, at, value, iotQOK, "mqtt", at)
	}
}
func t29wwRequest(t *testing.T, h *H, path string, ids []uint) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}) })
	router.GET("/production/:id", h.wwProductionDetail)
	router.GET("/quality", h.wwQualityDetail)
	router.GET("/eval/:id", h.wwControlEval)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v %s", err, rec.Body.String())
	}
	data, _ := body["data"].(map[string]any)
	return rec.Code, data
}
func TestT29WWLatestContractAndZero(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	zero := 0.0
	for _, tc := range []struct {
		name, source string
		q            int8
		age          time.Duration
		sec          int
		missing      bool
	}{
		{"zero", "mqtt", iotQOK, time.Minute, 60, false}, {"seed", "seed", iotQOK, time.Minute, 60, true}, {"simulated", "simulated", iotQOK, time.Minute, 60, true}, {"demo", "demo_feed", iotQOK, time.Minute, 60, true}, {"stale", "mqtt", iotQOK, 16 * time.Minute, 60, true}, {"period", "mqtt", iotQOK, 20 * time.Minute, 600, false}, {"boundary", "mqtt", iotQOK, 15 * time.Minute, 60, false}, {"future", "mqtt", iotQOK, -time.Second, 60, true}, {"fault", "mqtt", iotQFault, time.Minute, 60, true}, {"flat", "mqtt", iotQFlat, time.Minute, 60, true}, {"range", "mqtt", iotQRange, time.Minute, 60, true}, {"spike", "mqtt", iotQSpike, time.Minute, 60, true}, {"maintenance", "mqtt", iotQMaint, time.Minute, 60, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := t29i7IotPointLatest{Value: &zero, Source: tc.source, Q: tc.q, RecvTS: now.Add(-tc.age)}
			r := t29wwLatest(row, t29wwBinding{SampleSec: tc.sec}, now)
			if (r.Value == nil) != tc.missing {
				t.Fatalf("reading %+v", r)
			}
			if !tc.missing && (*r.Value != 0 || r.Source != "measured" || r.IsDemo) {
				t.Fatalf("zero lost: %+v", r)
			}
			if tc.missing && r.Source != "missing" {
				t.Fatalf("bad source: %+v", r)
			}
		})
	}
	for _, value := range []*float64{nil, func() *float64 { v := math.NaN(); return &v }(), func() *float64 { v := math.Inf(1); return &v }()} {
		r := t29wwLatest(t29i7IotPointLatest{Value: value, Source: "mqtt", RecvTS: now}, t29wwBinding{}, now)
		if r.Value != nil || r.Source != "missing" {
			t.Fatal(r)
		}
	}
}
func TestT29WWMatrixRequiresExactUnitBinding(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	t29wwTestBinding(t, h, 1, 10, "wwtp_unit", "do", "custom-do", "mg/L", "analog", 60, 2.4, iotQOK, "mqtt", now.Add(-time.Minute))
	sensor := WwUnitSensor{PlantID: 1, UnitID: 10, Code: "do_aerobic_1", IotPropHint: "wwtp_unit.do_aerobic_1", Source: "ext_seed", Value: 99}
	v, q, src, at, ok := h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour))
	if ok {
		t.Fatal("generic DO cannot populate zone 1")
	}
	// Explicit point code supplies the missing zonal identity.
	t29wwExec(t, h.DB, "UPDATE monitor_points SET code=?", "do_aerobic_1")
	t29wwExec(t, h.DB, "UPDATE iot_bind SET target_code=?, prop_code=? WHERE target='monitor'", "do_aerobic_1", "do_aerobic_1")
	t29wwExec(t, h.DB, "UPDATE iot_property SET code=?", "do_aerobic_1")
	t29wwExec(t, h.DB, "UPDATE iot_point_latest SET point_code=?, prop_code=?", "do_aerobic_1", "do_aerobic_1")
	v, q, src, at, ok = h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour))
	if !ok || v != 2.4 || q != 0 || src != "measured" {
		t.Fatalf("exact point: %v %v %s %v", v, q, src, ok)
	}
	data := t29wwLoad(h.DB, 1, now.Add(-time.Hour), now)
	b, bound := t29wwUnitBinding(data, sensor)
	view := t29wwSensorView(sensor, t29wwRead(data, b, bound, now))
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	json.Unmarshal(raw, &decoded)
	if decoded["value"] != 2.4 || decoded["isDemo"] != false || decoded["asOf"] == nil {
		t.Fatal(string(raw))
	}
	t29wwExec(t, h.DB, "UPDATE iot_point_latest SET q=?", iotQFault)
	v, q, src, at, ok = h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour))
	wwApplyUnitReading(&sensor, v, q, src, at, ok)
	raw, _ = json.Marshal(t29wwSensorView(sensor, t29wwMissing("fault")))
	json.Unmarshal(raw, &decoded)
	if decoded["value"] != nil || sensor.Status != "offline" || sensor.Source != "missing" {
		t.Fatal(string(raw))
	}
	sensor.UnitID = 11
	if _, _, _, _, ok = h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour)); ok {
		t.Fatal("unit leak")
	}
	if _, _, _, _, ok = h.wwBoundUnitReading(2, sensor, now.Add(-time.Hour)); ok {
		t.Fatal("plant leak")
	}
}
func TestT29WWLegacySeedsNeverBecomeMeasured(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	b := t29wwTestBinding(t, h, 1, 0, "wwtp_inout", "flow_in", "flow", "m³/h", "analog", 3600, 100, iotQOK, "mqtt", now.Add(-time.Minute))
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	t29wwHistory(t, h, b, day, 24, 100)
	t29wwExec(t, h.DB, "UPDATE monitor_readings SET source=NULL,recv_ts=NULL")
	t29wwCreate(t, h.DB, &model.MetricPoint{PlantID: 1, Code: "inflow", TS: day, Value: 99999})
	data := t29wwLoad(h.DB, 1, day, now)
	r := t29wwTotal(data, 1, []string{"inflow"}, day, day.AddDate(0, 0, 1))
	if r.Value != nil || r.Source != "missing" {
		t.Fatal("legacy history was certified by latest", r)
	}
	balance := t29wwWaterBalance(data, 1, day, now)
	if balance["inflow"].(*float64) != nil || balance["residualM3"].(*float64) != nil {
		t.Fatal(balance)
	}
	v, source := wwWaterTerm(0, "missing", 1000, .95)
	if v != 0 || source != "missing" {
		t.Fatal("ratio fallback", v, source)
	}
	ratio, source := h.wwMeasuredBlowerRatio(1)
	if ratio != 0 || source != "missing" {
		t.Fatal("blower fallback", ratio, source)
	}
}
func TestT29WWDailyLoadUsesWholeDayAndRejectsGaps(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	b := t29wwTestBinding(t, h, 1, 0, "wwtp_inout", "flow_in", "flow", "m³/h", "analog", 3600, 100, iotQOK, "mqtt", now.Add(-time.Minute))
	t29wwHistory(t, h, b, day, 24, 100)
	data := t29wwLoad(h.DB, 1, day, now)
	load := t29wwDailyLoad(data, model.Plant{Base: model.Base{ID: 1}, Capacity: 1}, now)
	if load["inflowM3"].(*float64) == nil || *load["inflowM3"].(*float64) != 2400 || *load["loadPct"].(*float64) != 24 {
		t.Fatal(load)
	}
	t29wwExec(t, h.DB, "DELETE FROM monitor_readings WHERE ts=?", day.Add(12*time.Hour))
	data = t29wwLoad(h.DB, 1, day, now)
	load = t29wwDailyLoad(data, model.Plant{Base: model.Base{ID: 1}, Capacity: 1}, now)
	if load["loadPct"].(*float64) != nil {
		t.Fatal("partial day projected", load)
	}
}
func TestT29WWIntervalQuantitiesRequireSumBasis(t *testing.T) {
	start := time.Now().Truncate(time.Hour)
	v := 0.0
	b := t29wwBinding{PointID: 1, SampleSec: 3600, Unit: "kWh", Kind: "accum", Agg: "sum"}
	data := t29wwData{History: map[uint][]t29wwSample{1: {{TS: start, RecvTS: start, Value: &v, Source: "mqtt"}}}}
	r := t29wwQuantity(data, b, true, start, start.Add(time.Hour))
	if r.Value == nil || *r.Value != 0 {
		t.Fatal(r)
	}
	b.Agg = "last"
	r = t29wwQuantity(data, b, true, start, start.Add(time.Hour))
	if r.Value != nil {
		t.Fatal("cumulative counter summed", r)
	}
}
func TestT29WWPermitSeparatesLimitsFrequencyAndNoData(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	b := t29wwTestBinding(t, h, 1, 0, "wwtp_inout", "cod_out", "exact-cod", "mg/L", "analog", 3600, 12, iotQOK, "mqtt", now.Add(-time.Minute))
	t29wwHistory(t, h, b, day, 24, 12)
	data := t29wwLoad(h.DB, 1, day, now)
	limit := WwtpPermitLimit{PlantID: 1, Factor: "cod", DailyLimit: 10, InstantLimit: 20, Source: "正式排污许可证副本"}
	row := t29wwPermitRow(data, 1, limit, t29wwPermitRule{SamplesPerDay: 24}, day, now, 1)
	if row["compliance"] != "non_compliant" || row["expectedDays"] != 1 || *row["overDaily"].(*int) != 1 || *row["instantOver"].(*int) != 0 || row["instantCompliance"] != "compliant" {
		t.Fatal(row)
	}
	row = t29wwPermitRow(data, 1, limit, t29wwPermitRule{}, day, now, 1)
	if row["compliance"] != "no_data" || row["selfMonitorRate"].(*float64) != nil || row["expectedSamples"].(*int) != nil {
		t.Fatal("missing frequency passed", row)
	}
	limit.Source = "待许可证核对"
	row = t29wwPermitRow(data, 1, limit, t29wwPermitRule{SamplesPerDay: 24}, day, now, 1)
	if row["compliance"] != "no_data" || row["instantCompliance"] != "no_data" {
		t.Fatal(row)
	}
	for _, factor := range []string{"bod5", "fecal"} {
		limit.Factor = factor
		row = t29wwPermitRow(data, 1, limit, t29wwPermitRule{SamplesPerDay: 1}, day, now, 1)
		if row["compliance"] != "no_data" || row["avgVal"].(*float64) != nil {
			t.Fatal(row)
		}
	}
	if wwPermitMetric("bod5") != "bod_out" || wwPermitMetric("fecal") != "fecal_out" {
		t.Fatal("factor mapping")
	}
	t.Setenv("SW_WW_PERMIT_FREQUENCY_JSON", `{"1":{"cod":{"samplesPerDay":24}},"2":{"cod":{"samplesPerDay":1}}}`)
	if t29wwPermitRules(1)["cod"].SamplesPerDay != 24 {
		t.Fatal("plant-specific configuration")
	}
}
func TestT29WWQualityExactFactorAndRealLabOnly(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	cod := t29wwTestBinding(t, h, 1, 0, "wwtp_inout", "cod_out", "point-cod_out-not-substring", "mg/L", "analog", 3600, 10, iotQOK, "mqtt", now.Add(-time.Minute))
	t29wwHistory(t, h, cod, day, 24, 10)
	t29wwTestBinding(t, h, 1, 0, "wwtp_unit", "cod_out_bad", "not-cod", "mg/L", "analog", 60, 999, iotQFault, "mqtt", now.Add(-time.Minute))
	t29wwCreate(t, h.DB, &BizLabRecord{PlantID: 1, Day: day.Format("2006-01-02"), Code: "cod_out", Value: 10, OperatorID: 3, Operator: "认证人员"})
	t29wwCreate(t, h.DB, &BizLabRecord{PlantID: 1, Day: day.Format("2006-01-02"), Code: "nh3_out", Value: 1, Operator: "化验员"})
	status, data := t29wwRequest(t, h, "/quality?plantId=1&days=1", []uint{1})
	if status != 200 {
		t.Fatal(status)
	}
	compare := data["labCompare"].(map[string]any)
	if compare["totalPairs"] != float64(1) || compare["demoCount"] != float64(1) || data["compliance"] != "no_data" {
		t.Fatal(data)
	}
	t29wwExec(t, h.DB, "UPDATE monitor_readings SET source='seed'")
	status, data = t29wwRequest(t, h, "/quality?plantId=1&days=1", []uint{1})
	if status != 200 || data["labCompare"].(map[string]any)["totalPairs"] != float64(0) {
		t.Fatal("seed history paired", data)
	}
}
func TestT29WWMissingTablesScopeAndReadOnly(t *testing.T) {
	h := t29wwTestDB(t)
	t29wwCreate(t, h.DB, &model.Plant{Base: model.Base{ID: 1}, Name: "测试厂", Capacity: 10})
	now := time.Now().In(wwLoc())
	t29wwCreate(t, h.DB, &WwControlLog{Base: model.Base{CreatedAt: now}, PlantID: 1, Loop: "aeration", Mode: "采纳建议", Before: 3, Suggest: 2, After: 2, SavingPct: 95})
	t29wwCreate(t, h.DB, &model.MetricPoint{PlantID: 1, Code: "power", TS: now.Add(-time.Hour), Value: 10000})
	for _, path := range []string{"/quality?plantId=1", "/production/1", "/eval/1"} {
		status, data := t29wwRequest(t, h, path, []uint{1})
		if status != 200 || data["compliance"] != "no_data" {
			t.Fatalf("%s: %v %v", path, status, data)
		}
		if path == "/eval/1" {
			summary := data["summary"].(map[string]any)
			for _, key := range []string{"savedPowerKwh", "savedMoneyWan", "savedPacKg", "avgFollowRate"} {
				if summary[key] != nil {
					t.Fatal("invented effect", summary)
				}
			}
		}
	}
	for _, model := range []any{&BizLabRecord{}, &WwUnitSensor{}, &WwQualityFlag{}} {
		var count int64
		h.DB.Model(model).Count(&count)
		if count != 0 {
			t.Fatalf("GET seeded %T: %d", model, count)
		}
	}
	for _, path := range []string{"/quality?plantId=2", "/production/2", "/eval/2"} {
		status, _ := t29wwRequest(t, h, path, []uint{1})
		if status != 403 {
			t.Fatalf("scope %s %d", path, status)
		}
	}
	for _, path := range []string{"/quality", "/production/1", "/eval/1"} {
		status, _ := t29wwRequest(t, h, path, nil)
		if status != 403 {
			t.Fatalf("empty scope %s %d", path, status)
		}
	}
	t29wwExec(t, h.DB, "DROP TABLE iot_point_latest")
	for _, path := range []string{"/quality", "/production/1"} {
		status, data := t29wwRequest(t, h, path, []uint{1})
		if status != 200 || data["source"] != "missing" {
			t.Fatal("missing table returned failure", status, data)
		}
	}
	t29wwExec(t, h.DB, "CREATE TABLE iot_point_latest (broken TEXT)")
	data := t29wwLoad(h.DB, 1, now.Add(-time.Hour), now)
	if len(data.Latest) != 0 {
		t.Fatal("query error not missing", data)
	}
}
func TestT29WWTariffConfigKeepsDemoDistinct(t *testing.T) {
	for _, key := range []string{"PEAK", "FLAT", "VALLEY"} {
		t.Setenv("SW_WW_TARIFF_"+key, "")
	}
	if cfg := t29wwTariffConfig(); !cfg.IsDemo || cfg.Source != "seed" {
		t.Fatal(cfg)
	}
	for i, key := range []string{"PEAK", "FLAT", "VALLEY"} {
		t.Setenv("SW_WW_TARIFF_"+key, fmt.Sprint(float64(i)/10))
	}
	cfg := t29wwTariffConfig()
	if cfg.IsDemo || cfg.Source != "estimated" || cfg.Peak != 0 {
		t.Fatal(cfg)
	}
	t.Setenv("SW_WW_TARIFF_PEAK", "NaN")
	if cfg = t29wwTariffConfig(); !cfg.IsDemo {
		t.Fatal(cfg)
	}
}

func TestT29WWMinimalI7TableAndBindingIdentity(t *testing.T) {
	h := t29wwTestDB(t)
	now := time.Now()
	b := t29wwTestBinding(t, h, 1, 10, "wwtp_unit", "mbr_tmp", "custom-tmp", "kPa", "analog", 600, 18, iotQOK, "mqtt", now.Add(-20*time.Minute))
	t29wwExec(t, h.DB, "DROP TABLE iot_point_latest")
	t29wwExec(t, h.DB, "CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY,plant_id INTEGER,point_code TEXT,value REAL,q INTEGER,dev_ts DATETIME,recv_ts DATETIME,source TEXT)")
	t29wwExec(t, h.DB, "INSERT INTO iot_point_latest VALUES(?,?,?,?,?,?,?,?)", b.PointID, 1, b.PointCode, 18, 0, now.Add(-20*time.Minute), now.Add(-20*time.Minute), "mqtt")
	sensor := WwUnitSensor{PlantID: 1, UnitID: 10, Code: "mbr_tmp", IotPropHint: "wwtp_unit.mbr_tmp"}
	v, _, src, _, ok := h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour))
	if !ok || v != 18 || src != "measured" {
		t.Fatal(v, src, ok)
	}
	t29wwExec(t, h.DB, "UPDATE monitor_points SET plant_id=2")
	if _, _, _, _, ok = h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour)); ok {
		t.Fatal("cross-plant point binding accepted")
	}
	t29wwExec(t, h.DB, "UPDATE monitor_points SET plant_id=1")
	t29wwExec(t, h.DB, "UPDATE iot_point_latest SET point_code='wrong'")
	if _, _, _, _, ok = h.wwBoundUnitReading(1, sensor, now.Add(-time.Hour)); ok {
		t.Fatal("point identity mismatch accepted")
	}
}
