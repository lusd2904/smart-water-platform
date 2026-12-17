package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func opsBriefTestDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:ops_briefing_"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func opsBriefTestServe(h *H, sc *mw.Scope, path string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", sc); c.Next() })
	r.GET("/api/cockpit/briefing", h.opsBriefing)
	r.GET("/api/system/health-metrics", h.opsHealthMetrics)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

type opsBriefTestResp struct {
	Code int `json:"code"`
	Msg  string
	Data json.RawMessage `json:"data"`
}

func opsBriefTestParse(t *testing.T, w *httptest.ResponseRecorder) opsBriefing {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var env opsBriefTestResp
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	var out opsBriefing
	if err := json.Unmarshal(env.Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func opsBriefTestMetric(t *testing.T, b opsBriefing, key string) opsBriefMetric {
	t.Helper()
	for _, s := range b.Sections {
		for _, m := range s.Metrics {
			if m.Key == key {
				return m
			}
		}
	}
	t.Fatalf("metric %s not found", key)
	return opsBriefMetric{}
}

func opsBriefTestSection(t *testing.T, b opsBriefing, key string) opsBriefSection {
	t.Helper()
	for _, s := range b.Sections {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("section %s not found", key)
	return opsBriefSection{}
}

func TestOpsBriefingEmptyDBReturnsNullAndMissing(t *testing.T) {
	db := opsBriefTestDB(t) // 空库：任何业务表都不存在
	h := &H{DB: db}
	sc := &mw.Scope{Role: "admin", Org: model.Org{Name: "水务集团", Type: "group"}, PlantIDs: []uint{1, 2, 3}}
	w := opsBriefTestServe(h, sc, "/api/cockpit/briefing")
	b := opsBriefTestParse(t, w)
	if b.OrgName != "水务集团" || b.OrgType != "group" || b.ScopePlantCount != 3 {
		t.Fatalf("header wrong: %+v", b)
	}
	if len(b.Sections) != 6 {
		t.Fatalf("sections=%d", len(b.Sections))
	}
	for _, key := range []string{"wwtp", "supply", "drainage", "hydro", "safety", "workorder"} {
		s := opsBriefTestSection(t, b, key)
		if s.Status != "missing" {
			t.Fatalf("section %s status=%s, want missing", key, s.Status)
		}
		for _, m := range s.Metrics {
			if m.Value != nil || m.Status != "missing" {
				t.Fatalf("metric %s must be null/missing: %+v", m.Key, m)
			}
		}
	}
	if len(b.Highlights) != 0 {
		t.Fatalf("missing data must not generate highlights: %v", b.Highlights)
	}
	if !strings.Contains(b.MarkdownSummary, "缺测") {
		t.Fatalf("markdown should mark missing: %s", b.MarkdownSummary)
	}
	// 原始 JSON 里必须是 null 而不是 0 或缺字段
	if !strings.Contains(w.Body.String(), `"value":null`) {
		t.Fatalf("value should serialize as null: %s", w.Body.String())
	}
}

func TestOpsBriefingEmptyTablesAndEmptyScopeStayMissing(t *testing.T) {
	db := opsBriefTestDB(t, &model.Alarm{}, &model.WorkOrder{}, &model.Device{}, &model.MetricPoint{}, &SafetyHazard{}, &SafetyPermit{})
	h := &H{DB: db}
	// 表存在但无记录
	b := opsBriefTestParse(t, opsBriefTestServe(h, &mw.Scope{Role: "admin", PlantIDs: []uint{1}}, "/api/cockpit/briefing"))
	for _, key := range []string{"alarmUnclosed", "workorderTodo", "hazardOpen", "permitActive", "inflow24h", "onlineDevices"} {
		if m := opsBriefTestMetric(t, b, key); m.Value != nil {
			t.Fatalf("%s should be null with empty table, got %v", key, *m.Value)
		}
	}
	// 范围内没有任何厂站
	if err := db.Create(&model.Alarm{PlantID: 9, Status: "open"}).Error; err != nil {
		t.Fatal(err)
	}
	b = opsBriefTestParse(t, opsBriefTestServe(h, &mw.Scope{Role: "operator", PlantIDs: nil}, "/api/cockpit/briefing"))
	if b.ScopePlantCount != 0 {
		t.Fatalf("scope count=%d", b.ScopePlantCount)
	}
	if m := opsBriefTestMetric(t, b, "alarmUnclosed"); m.Value != nil {
		t.Fatalf("empty scope must not see other plants' alarms: %v", *m.Value)
	}
}

func TestOpsBriefingPlantIDsIsolation(t *testing.T) {
	db := opsBriefTestDB(t, &model.Alarm{}, &model.WorkOrder{}, &model.Device{}, &model.MetricPoint{},
		&SafetyHazard{}, &SafetyPermit{}, &SupDailyMeter{}, &SupDmaDailyMeter{}, &model.Household{}, &model.MonitorPoint{})
	now := time.Now()
	past := now.Add(-48 * time.Hour)
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	mk := func(plant uint, n int, f func(i int)) {
		for i := 0; i < n; i++ {
			f(i)
		}
		_ = plant
	}
	// 厂 1：2 条未关闭告警、1 逾期隐患；厂 2：5 条未关闭告警、3 逾期隐患
	mk(1, 2, func(i int) { db.Create(&model.Alarm{PlantID: 1, Status: "open"}) })
	mk(2, 5, func(i int) { db.Create(&model.Alarm{PlantID: 2, Status: "ack"}) })
	db.Create(&model.Alarm{PlantID: 1, Status: "closed"})
	db.Create(&SafetyHazard{Code: "H1", PlantID: 1, Status: "整改中", Deadline: past})
	for _, code := range []string{"H2", "H3", "H4"} {
		db.Create(&SafetyHazard{Code: code, PlantID: 2, Status: "待整改", Deadline: past})
	}
	db.Create(&SafetyHazard{Code: "H5", PlantID: 2, Status: "已闭环", Deadline: past})
	db.Create(&SupDailyMeter{PlantID: 1, StatDate: yesterday, SupplyWanM3: 100, SalesWanM3: 85})
	db.Create(&SupDailyMeter{PlantID: 2, StatDate: yesterday, SupplyWanM3: 900, SalesWanM3: 400})
	db.Create(&model.Household{PlantID: 1, Permit: "临期"})
	db.Create(&model.Household{PlantID: 1, Permit: "有效"})
	db.Create(&model.Household{PlantID: 2, Permit: "过期"})
	// 厂 1 污水：24h 内 inflow=50000m³，power=15000kWh
	db.Create(&model.MetricPoint{PlantID: 1, Code: "inflow", TS: now.Add(-2 * time.Hour), Value: 50000})
	db.Create(&model.MetricPoint{PlantID: 1, Code: "power", TS: now.Add(-2 * time.Hour), Value: 15000})
	db.Create(&model.MetricPoint{PlantID: 1, Code: "cod_out", TS: now.Add(-2 * time.Hour), Value: 12})
	db.Create(&model.MetricPoint{PlantID: 1, Code: "nh3_out", TS: now.Add(-2 * time.Hour), Value: 0.4})
	db.Create(&model.MetricPoint{PlantID: 1, Code: "cod_out", TS: now.Add(-3 * time.Hour), Value: 45}) // 超限时点
	db.Create(&model.MetricPoint{PlantID: 2, Code: "inflow", TS: now.Add(-2 * time.Hour), Value: 990000})

	h := &H{DB: db}
	one := opsBriefTestParse(t, opsBriefTestServe(h, &mw.Scope{Role: "operator", PlantIDs: []uint{1}}, "/api/cockpit/briefing"))
	two := opsBriefTestParse(t, opsBriefTestServe(h, &mw.Scope{Role: "operator", PlantIDs: []uint{2}}, "/api/cockpit/briefing"))
	both := opsBriefTestParse(t, opsBriefTestServe(h, &mw.Scope{Role: "admin", PlantIDs: []uint{1, 2}}, "/api/cockpit/briefing"))

	val := func(b opsBriefing, key string) float64 {
		m := opsBriefTestMetric(t, b, key)
		if m.Value == nil {
			t.Fatalf("%s unexpectedly null", key)
		}
		return *m.Value
	}
	cases := []struct {
		key       string
		a, b, all float64
	}{
		{"alarmUnclosed", 2, 5, 7},
		{"hazardOpen", 1, 3, 4},
		{"hazardOverdue", 1, 3, 4},
		{"permitExpiring", 1, 1, 2},
		{"supplyYesterday", 100, 900, 1000},
	}
	for _, c := range cases {
		if got := val(one, c.key); got != c.a {
			t.Fatalf("plant1 %s=%v want %v", c.key, got, c.a)
		}
		if got := val(two, c.key); got != c.b {
			t.Fatalf("plant2 %s=%v want %v", c.key, got, c.b)
		}
		if got := val(both, c.key); got != c.all {
			t.Fatalf("both %s=%v want %v", c.key, got, c.all)
		}
	}
	if got := val(one, "nrwPct"); got != 15 {
		t.Fatalf("plant1 nrw=%v want 15", got)
	}
	if got := val(one, "inflow24h"); got != 5 {
		t.Fatalf("plant1 inflow24h=%v want 5 万m³", got)
	}
	if got := val(one, "kwhPerTon"); got != 0.3 {
		t.Fatalf("plant1 kwhPerTon=%v want 0.3", got)
	}
	if got := val(one, "effluentComplianceRate"); got != 50 {
		t.Fatalf("plant1 compliance=%v want 50", got)
	}
	// 厂 1 范围不应含厂 2 的 99 万 m³
	if val(one, "inflow24h") >= 90 {
		t.Fatal("PlantIDs isolation broken for metric_points")
	}
	// 无 DMA 台账 → RBL 缺测而不是 0
	if m := opsBriefTestMetric(t, one, "rblPct"); m.Value != nil {
		t.Fatalf("rbl should be null without dma rows: %v", *m.Value)
	}
	if opsBriefTestSection(t, one, "hydro").Status != "missing" {
		t.Fatal("hydro tables absent: section must be missing")
	}
	if len(one.Highlights) == 0 || !strings.Contains(one.MarkdownSummary, "未关闭告警") {
		t.Fatalf("highlights/markdown not generated: %v", one.Highlights)
	}
}

func TestOpsBriefingHydroAndDrainageMeasured(t *testing.T) {
	db := opsBriefTestDB(t, &HydStation{}, &HydReservoir{}, &HydDemoHeartbeat{}, &HydDemoAssetReading{},
		&DrWaterlogPoint{}, &DrWaterlogReading{}, &model.MonitorPoint{})
	now := time.Now()
	for i := 1; i <= 4; i++ {
		db.Create(&HydStation{SupOrgRef: SupOrgRef{PlantID: 1}, Kind: "水文站", Code: "S"})
	}
	db.Create(&HydStation{SupOrgRef: SupOrgRef{PlantID: 2}, Kind: "水文站", Code: "X"})
	var stations []HydStation
	db.Where("plant_id = ?", 1).Find(&stations)
	for i, s := range stations {
		db.Create(&HydDemoHeartbeat{Kind: "station", ObjectID: s.ID, PlantID: 1, Active: i < 3, LastSeen: now.UTC()})
	}
	db.Create(&HydReservoir{SupOrgRef: SupOrgRef{PlantID: 1}, FloodLimit: 5})
	db.Create(&HydReservoir{SupOrgRef: SupOrgRef{PlantID: 1}, FloodLimit: 5})
	db.Create(&HydDemoAssetReading{Kind: "reservoir", ObjectID: 1, PlantID: 1, Value: 5.5})
	db.Create(&HydDemoAssetReading{Kind: "reservoir", ObjectID: 2, PlantID: 1, Value: 4.5})
	db.Create(&DrWaterlogPoint{PlantID: 1, Code: "W1"})
	db.Create(&DrWaterlogPoint{PlantID: 1, Code: "W2"})
	db.Create(&DrWaterlogReading{PointID: 1, TS: now.Add(-2 * time.Hour), Depth: 40}) // 旧读数，不应采用
	db.Create(&DrWaterlogReading{PointID: 1, TS: now.Add(-time.Hour), Depth: 3})
	db.Create(&DrWaterlogReading{PointID: 2, TS: now.Add(-time.Hour), Depth: 22})
	db.Create(&model.MonitorPoint{PlantID: 1, Code: "M1", Online: true})
	db.Create(&model.MonitorPoint{PlantID: 1, Code: "M2", Online: false})

	b := opsBriefTestParse(t, opsBriefTestServe(&H{DB: db}, &mw.Scope{Role: "operator", PlantIDs: []uint{1}}, "/api/cockpit/briefing"))
	get := func(k string) float64 {
		m := opsBriefTestMetric(t, b, k)
		if m.Value == nil {
			t.Fatalf("%s null", k)
		}
		return *m.Value
	}
	if get("stationArrivalRate") != 75 {
		t.Fatalf("arrival=%v", get("stationArrivalRate"))
	}
	if get("reservoirOverFloodLimit") != 1 {
		t.Fatalf("reservoir over=%v", get("reservoirOverFloodLimit"))
	}
	if get("waterlogOver") != 1 {
		t.Fatalf("waterlogOver=%v", get("waterlogOver"))
	}
	if get("monitorTotal") != 2 || get("monitorOnline") != 1 {
		t.Fatalf("monitor total/online wrong")
	}
	if opsBriefTestSection(t, b, "hydro").Status != "measured" || opsBriefTestSection(t, b, "drainage").Status != "measured" {
		t.Fatal("sections should be measured")
	}
}

func TestOpsHealthMetricsAdminAndForbidden(t *testing.T) {
	db := opsBriefTestDB(t, &model.Plant{}, &supPointLatestRecord{})
	db.Create(&model.Plant{OrgID: 1, Name: "测试厂"})
	now := time.Now()
	db.Create(&supPointLatestRecord{PointID: 1, PlantID: 1, Q: 0, Source: "mqtt", RecvTS: now})
	db.Create(&supPointLatestRecord{PointID: 2, PlantID: 1, Q: 0, Source: "mqtt", RecvTS: now.Add(-time.Hour)})
	db.Create(&supPointLatestRecord{PointID: 3, PlantID: 1, Q: 1, Source: "mqtt", RecvTS: now})
	db.Create(&supPointLatestRecord{PointID: 4, PlantID: 1, Q: 0, Source: "sim", RecvTS: now})
	h := &H{DB: db}

	// 管理员 200
	w := opsBriefTestServe(h, &mw.Scope{Role: "admin", PlantIDs: []uint{1}}, "/api/system/health-metrics")
	if w.Code != http.StatusOK {
		t.Fatalf("admin status=%d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"uptimeSec", "goVersion", "numGoroutine", "memAllocMB", "numGC", "dbDriver", "dbStats", "iotFresh15mCount", "coreTables"} {
		if _, ok := env.Data[k]; !ok {
			t.Fatalf("missing key %s: %v", k, env.Data)
		}
	}
	if env.Data["dbDriver"] != "sqlite" {
		t.Fatalf("dbDriver=%v", env.Data["dbDriver"])
	}
	if n, _ := env.Data["iotFresh15mCount"].(float64); n != 1 {
		t.Fatalf("iotFresh15mCount=%v want 1", env.Data["iotFresh15mCount"])
	}
	stats, _ := env.Data["dbStats"].(map[string]any)
	for _, k := range []string{"openConnections", "inUse", "idle"} {
		if _, ok := stats[k]; !ok {
			t.Fatalf("dbStats missing %s: %v", k, stats)
		}
	}
	tables, _ := env.Data["coreTables"].([]any)
	found := map[string]float64{}
	for _, it := range tables {
		m := it.(map[string]any)
		found[m["table"].(string)] = m["rows"].(float64)
	}
	if found["plants"] != 1 || found["iot_point_latest"] != 4 {
		t.Fatalf("coreTables wrong: %v", found)
	}
	if _, ok := found["alarms"]; ok {
		t.Fatal("non-existing tables must be skipped")
	}

	// 非管理员 403
	for _, role := range []string{"operator", "group_manager", ""} {
		w = opsBriefTestServe(h, &mw.Scope{Role: role, PlantIDs: []uint{1}}, "/api/system/health-metrics")
		if w.Code != http.StatusForbidden {
			t.Fatalf("role %q status=%d want 403", role, w.Code)
		}
		if !strings.Contains(w.Body.String(), "仅系统管理员可查看系统运行指标") {
			t.Fatalf("role %q body=%s", role, w.Body.String())
		}
	}
}

func TestOpsHealthMetricsEmptyDBStillOK(t *testing.T) {
	h := &H{DB: opsBriefTestDB(t)}
	w := opsBriefTestServe(h, &mw.Scope{Role: "admin"}, "/api/system/health-metrics")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if v, ok := env.Data["iotFresh15mCount"]; !ok || v != nil {
		t.Fatalf("iotFresh15mCount should be null without table: %v", v)
	}
}
