package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29i13TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "dashboard.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.MetricDef{}, &model.MetricPoint{}, &model.Alarm{}, &model.WorkOrder{}, &IotProperty{}, &IotBind{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Code: "T29I13-PLANT-1", Path: "/1/1/", Type: "plant", Name: "授权厂站"},
		{Base: model.Base{ID: 2}, Code: "T29I13-PLANT-2", Path: "/1/2/", Type: "plant", Name: "未授权厂站"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 1, Name: "授权厂站", ShortName: "授权厂", Capacity: 1},
		{Base: model.Base{ID: 2}, OrgID: 2, Name: "未授权厂站", ShortName: "未授权厂", Capacity: 1},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"inflow", "power", "pac", "carbon", "sludge", "cod_out", "nh3_out", "tn_out", "tp_out"} {
		if err := db.Create(&model.MetricDef{Code: code, Name: code, Unit: "", Agg: "sum"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	today := time.Now()
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	points := []model.MetricPoint{
		{PlantID: 1, Code: "inflow", TS: today.Add(-12 * time.Hour), Value: 3000},
		{PlantID: 1, Code: "power", TS: today.Add(-12 * time.Hour), Value: 6},
	}
	if err := db.Create(&points).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func t29i13Request(db *gorm.DB, plants []uint) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/dashboard/group", nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: plants, Org: model.Org{Path: "/1/"}})
	(&H{DB: db, TS: ts.SQLStore{DB: db}}).groupDashboard(c)
	return response
}

func t29i13Data(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("dashboard returned %d: %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

func TestT29I13GroupDashboardLiveAndKwhCaliber(t *testing.T) {
	db := t29i13TestDB(t)
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&IotProperty{ProductKey: "slow-sample", Code: "slow", SampleSec: 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "DEV-SLOW", ProductKey: "slow-sample", PropCode: "slow", Target: "monitor", TargetID: 6, TargetCode: "tp_out"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,recv_ts,source) VALUES
		(1,1,'inflow',12.5,0,?,'mqtt'),
		(2,1,'cod_out',20,0,?,'mqtt'),
		(3,1,'nh3_out',3,0,?,'simulated'),
		(4,1,'tn_out',9,2,?,'mqtt'),
		(5,2,'tp_out',0.4,0,?,'mqtt'),
		(6,1,'tp_out',0.5,0,?,'mqtt'),
		(7,1,'stale_only',0.6,0,?,'mqtt')`, now, now, now, now, now, now.Add(-16*time.Minute), now.Add(-31*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	data := t29i13Data(t, t29i13Request(db, []uint{1}))
	for _, key := range []string{"yesterday", "byPlant", "trend", "openAlarms", "aiAlarms", "pendingWorkOrders", "plants", "plantOrgs", "live"} {
		if _, ok := data[key]; !ok {
			t.Errorf("response lost compatible field %q", key)
		}
	}
	yesterday := data["yesterday"].(map[string]any)
	row := yesterday["rows"].([]any)[0].(map[string]any)
	if got := row["kwh_t"]; got != 0.002 {
		t.Errorf("legacy kwh_t changed: got %v want 0.002 kWh/m³", got)
	}
	if got := row["kwhPerKt"]; got != float64(2) {
		t.Errorf("kwhPerKt = %v, want 2 kWh/千吨", got)
	}
	foundColumn := false
	for _, item := range yesterday["columns"].([]any) {
		column := item.(map[string]any)
		if column["key"] == "kwhPerKt" && column["unit"] == "kWh/千吨" {
			foundColumn = true
		}
	}
	if !foundColumn {
		t.Error("kwhPerKt column or kWh/千吨 unit missing")
	}
	live := data["live"].(map[string]any)
	if live["source"] != "measured" || live["isDemo"] != false || live["asOf"] == nil {
		t.Errorf("unexpected live provenance: %v", live)
	}
	inflow := live["inflow"].(map[string]any)
	if inflow["value"] != 12.5 || inflow["plantId"] != float64(1) || inflow["source"] != "measured" {
		t.Errorf("unexpected authorized inflow: %v", inflow)
	}
	cod := live["cod"].(map[string]any)
	if cod["value"] != float64(20) {
		t.Errorf("unexpected measured COD: %v", cod)
	}
	if tp := live["tp"].(map[string]any); tp["value"] != float64(0.5) || tp["source"] != "measured" {
		t.Errorf("the 3× sample interval should keep recent TP measured: %v", tp)
	}
	if points := live["points"].([]any); len(points) != 3 {
		t.Errorf("expected three fresh in-scope MQTT points, got %v", points)
	}
	for _, key := range []string{"nh3", "tn"} {
		metric := live[key].(map[string]any)
		if metric["value"] != nil || metric["source"] != "missing" {
			t.Errorf("%s must be missing for simulated, bad-quality, or out-of-scope rows: %v", key, metric)
		}
	}
}

func TestT29I13GroupDashboardIgnoresStaleLivePoint(t *testing.T) {
	db := t29i13TestDB(t)
	if err := db.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().Add(-16 * time.Minute)
	if err := db.Exec("INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,recv_ts,source) VALUES (1,1,'inflow',12.5,0,?,'mqtt')", staleAt).Error; err != nil {
		t.Fatal(err)
	}

	live := t29i13Data(t, t29i13Request(db, []uint{1}))["live"].(map[string]any)
	inflow := live["inflow"].(map[string]any)
	if inflow["value"] != nil || inflow["source"] != "missing" || inflow["asOf"] != nil {
		t.Errorf("stale inflow must be missing: %v", inflow)
	}
	if live["source"] != "missing" || live["asOf"] != nil {
		t.Errorf("stale point must not set live provenance: %v", live)
	}
	if points := live["points"].([]any); len(points) != 0 {
		t.Errorf("stale point must not appear in points: %v", points)
	}
}

func TestT29I13GroupDashboardUsesLargeSampleFreshnessWindow(t *testing.T) {
	db := t29i13TestDB(t)
	if err := db.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProperty{ProductKey: "slow-sample", Code: "slow", SampleSec: 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "DEV-SLOW", ProductKey: "slow-sample", PropCode: "slow", Target: "monitor", TargetID: 1, TargetCode: "inflow"}).Error; err != nil {
		t.Fatal(err)
	}
	oldAt := time.Now().Add(-20 * time.Minute)
	if err := db.Exec("INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,recv_ts,source) VALUES (1,1,'inflow',12.5,0,?,'mqtt')", oldAt).Error; err != nil {
		t.Fatal(err)
	}

	live := t29i13Data(t, t29i13Request(db, []uint{1}))["live"].(map[string]any)
	inflow := live["inflow"].(map[string]any)
	if inflow["value"] != 12.5 || inflow["source"] != "measured" {
		t.Errorf("20-minute-old point with 600-second sample should remain measured: %v", inflow)
	}
	if live["source"] != "measured" || live["asOf"] == nil || live["asOf"] != inflow["asOf"] {
		t.Errorf("live provenance must come from the fresh point: %v", live)
	}
	if points := live["points"].([]any); len(points) != 1 {
		t.Errorf("fresh point must appear in points: %v", points)
	}
}

func TestT29I13GroupDashboardMissingLatestTable(t *testing.T) {
	db := t29i13TestDB(t)
	data := t29i13Data(t, t29i13Request(db, []uint{1}))
	live := data["live"].(map[string]any)
	if live["source"] != "missing" || live["isDemo"] != false || live["asOf"] != nil {
		t.Fatalf("absent latest table must report missing without failing: %v", live)
	}
	for _, key := range []string{"inflow", "power", "cod", "nh3", "tn", "tp"} {
		metric := live[key].(map[string]any)
		if metric["value"] != nil || metric["source"] != "missing" {
			t.Errorf("missing table returned a value for %s: %v", key, metric)
		}
	}
}
