package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func wwtpFix19aDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:wwtp_fix19a_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.MetricPoint{}, &model.MonitorPoint{}, &IotBind{}, &IotDevice{}, &IotProperty{}, &t29i7IotPointLatest{}, &WwQualityFlag{}, &WwUnitSensor{}, &WwControlLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func wwtpFix19aBoundMonitor(t *testing.T, db *gorm.DB, plantID, targetID uint, product, code, targetType string, value float64, q int8, source string, at time.Time) model.MonitorPoint {
	t.Helper()
	device := IotDevice{IotCode: "dev-" + code, PlantID: plantID, ProductKey: product, TargetType: targetType, TargetID: targetID}
	prop := IotProperty{ProductKey: product, Code: code, Unit: "mg/L", Kind: "analog", SampleSec: 60}
	point := model.MonitorPoint{PlantID: plantID, Code: code, Kind: "quality", Target: targetType, TargetID: targetID}
	for _, row := range []any{&device, &prop, &point} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	bind := IotBind{IotCode: device.IotCode, ProductKey: product, PropCode: code, Target: "monitor", TargetID: point.ID, TargetCode: code}
	if err := db.Create(&bind).Error; err != nil {
		t.Fatal(err)
	}
	devTS := at
	latest := t29i7IotPointLatest{PointID: point.ID, PlantID: plantID, PointCode: code, IotCode: device.IotCode, PropCode: code, Value: &value, Q: q, DevTS: &devTS, RecvTS: at, Source: source, SampleSec: prop.SampleSec}
	if err := db.Create(&latest).Error; err != nil {
		t.Fatal(err)
	}
	return point
}

func TestWwtpFix19aUnitSensorUsesBoundReadingAndDemoFallback(t *testing.T) {
	db := wwtpFix19aDB(t)
	ts := time.Now().Add(-time.Minute)
	wwtpFix19aBoundMonitor(t, db, 1, 2, "wwtp_unit", "do_aerobic_1", "plant_unit", 2.4, iotQOK, "mqtt", ts)
	h := &H{DB: db}
	s := WwUnitSensor{PlantID: 1, UnitID: 2, Code: "do_aerobic_1", IotPropHint: "wwtp_unit.do_aerobic_1"}
	v, q, source, _, ok := h.wwBoundUnitReading(1, s, time.Now().Add(-time.Hour))
	if !ok || v != 2.4 || q != int(iotQOK) || source != "measured" {
		t.Fatalf("bound read = %v %v %s %v", v, q, source, ok)
	}
	// Despite the legacy test name, a missing bound reading now stays missing instead of using a demo seed.
	wwApplyUnitReading(&s, 0, 0, "", time.Time{}, false)
	if s.Source != "missing" || s.Status != "offline" {
		t.Fatal("missing bound reading must stay missing")
	}
}

func TestWwtpFix19aQualityFlagsAreFactorBound(t *testing.T) {
	db := wwtpFix19aDB(t)
	if err := db.Exec("CREATE TABLE monitor_readings (id integer primary key, point_id integer, ts datetime, value real, q integer, source text, recv_ts datetime)").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Minute)
	for _, code := range []string{"cod_out", "nh3_out"} {
		p := wwtpFix19aBoundMonitor(t, db, 1, 1, "wwtp_inout", code, "plant", 1, iotQMaint, "mqtt", now)
		if err := db.Exec("INSERT INTO monitor_readings(point_id,ts,value,q,source,recv_ts) VALUES(?,?,?,?,?,?)", p.ID, now, 1, iotQMaint, "mqtt", now).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := &H{DB: db}
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	flags, src := h.wwQualityFlagsFor(1, "cod_out", start, end)
	if src != "measured" || len(flags) != 1 {
		t.Fatalf("expected only matching live flag, got %s %d", src, len(flags))
	}
	for _, flag := range flags {
		if flag.Code != "cod_out" || flag.Q != int(iotQMaint) || flag.FlagCode != "M" {
			t.Fatalf("unexpected bound quality flag: %+v", flag)
		}
	}
}

func TestWwtpFix19aWaterBalanceMissingItemsStayMissing(t *testing.T) {
	db := wwtpFix19aDB(t)
	h := &H{DB: db}
	start, end := time.Now().Add(-time.Hour), time.Now()
	for _, codes := range [][]string{{"effluent"}, {"reuse_flow"}, {"self_use"}, {"sludge_waste_flow"}} {
		_, src := h.wwMetricTotal(1, codes, start, end)
		if src != "missing" {
			t.Fatalf("empty telemetry must stay missing, got source %s", src)
		}
	}
	value, source := wwWaterTerm(0, "", 1000, .95)
	if source != "missing" || value != 0 {
		t.Fatalf("water term = %v %s", value, source)
	}
	value, source = wwWaterTerm(950, "measured", 1000, .95)
	if source != "measured" || value != 950 {
		t.Fatalf("measured water term = %v %s", value, source)
	}
	_, pct := wwBalanceResidual(1000, 900, 30, 20, 10)
	if pct != 4 {
		t.Fatalf("closure residual pct = %v", pct)
	}
}

func TestWwtpFix19aControlEvalEmptyDoesNotSeedLogsAndHonorsPlantIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := wwtpFix19aDB(t)
	h := &H{DB: db}
	r := gin.New()
	r.GET("/eval/:id", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); h.wwControlEval(c) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/eval/1", nil))
	if w.Code != 200 {
		t.Fatalf("empty eval status %d", w.Code)
	}
	var count int64
	db.Model(&WwControlLog{}).Count(&count)
	if count != 0 {
		t.Fatalf("evaluation inserted %d fake logs", count)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/eval/2", nil))
	if w.Code != 403 {
		t.Fatalf("out-of-scope plant status %d", w.Code)
	}
}

func TestWwtpFix19aPermitBOD5UsesEffluentCodeAndNoFixedCompletion(t *testing.T) {
	// bod_in is intentionally absent from the outfall metric mapping; only bod5_out can supply BOD5.
	if wwPermitMetric("bod5") != "bod_out" {
		t.Fatal("BOD5 must not use influent bod_in")
	}
	if wwMonitorRate(0, 7) == 100 {
		t.Fatal("missing self-monitoring data cannot report 100% completion")
	}
}

func TestWwtpFix19aQualityDetailDoesNotCallReportSeeder(t *testing.T) {
	// Run the actual quality handler and verify an empty LIMS table remains empty.
	db := wwtpFix19aDB(t)
	if err := db.AutoMigrate(&BizLabRecord{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "test plant"})
	db.Create(&BizLabRecord{PlantID: 1, Day: time.Now().AddDate(0, 0, -1).Format("2006-01-02"), Code: "cod_out", Value: 15, Operator: "化验员"})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{DB: db}
	r.GET("/quality", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); h.wwQualityDetail(c) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/quality?plantId=1&days=7", nil))
	if w.Code != 200 {
		t.Fatalf("quality detail status %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Data struct {
			LabCompare struct {
				DemoCount float64 `json:"demoCount"`
				Pairs     []any   `json:"pairs"`
			} `json:"labCompare"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.LabCompare.DemoCount != 1 || len(body.Data.LabCompare.Pairs) != 0 {
		t.Fatalf("demo lab row was not isolated: %+v", body.Data.LabCompare)
	}
	var n int64
	db.Model(&BizLabRecord{}).Count(&n)
	if n != 1 {
		t.Fatalf("quality detail changed lab library: %d rows", n)
	}
}
