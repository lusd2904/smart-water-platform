package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29hy2Near(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.001 {
		t.Fatalf("got %v want %v", got, want)
	}
}

func t29hy2Obj(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %#v", key, m[key])
	}
	return v
}

func t29hy2Num(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := m[key].(float64)
	if !ok {
		t.Fatalf("%s = %#v", key, m[key])
	}
	return v
}

func t29hy2Nil(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if _, ok := m[key]; !ok {
		t.Fatalf("missing %s", key)
	}
	if m[key] != nil {
		t.Fatalf("%s = %#v, want null", key, m[key])
	}
}

func t29hy2Call(t *testing.T, method, path string, plants []uint) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := &H{}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "admin", PlantIDs: append([]uint(nil), plants...)})
		c.Next()
	})
	r.GET("/api/hydro/flood/forecast", h.hydF2Forecast)
	r.GET("/api/hydro/flood/model-result", hydF2ReadModelResult)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("http %d body %s", w.Code, w.Body.String())
	}
	var payload struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json: %v body=%s", err, w.Body.String())
	}
	if payload.Code != 0 || payload.Data == nil {
		t.Fatalf("payload %#v", payload)
	}
	return payload.Data
}

func TestT29hy2HorizonUsesModelSection(t *testing.T) {
	at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.FixedZone("CST", 8*3600))
	result := &hydF2ModelResult{
		Source: "external", ModelName: "外部演进", Version: "1",
		ModelFamilyDescription: "外部水动力", CalculatedAt: at,
		Sections: []hydF2ModelSection{
			{PlantID: 7, ID: "low", Name: "低流量", River: "外河", Results: []hydF2ModelStep{
				{Hour: 0, At: at, WaterLevel: 1, Flow: 10},
				{Hour: 24, At: at.Add(24 * time.Hour), WaterLevel: 1.2, Flow: 10},
			}},
			{PlantID: 7, ID: "high", Name: "控制断面", River: "外河", Results: []hydF2ModelStep{
				{Hour: 0, At: at, WaterLevel: 1, Flow: 10},
				{Hour: 24, At: at.Add(24 * time.Hour), WaterLevel: 1.5, Flow: 30},
			}},
			{PlantID: 7, ID: "single", Name: "单步高流量", River: "外河", Results: []hydF2ModelStep{
				{Hour: 12, At: at.Add(12 * time.Hour), WaterLevel: 1.4, Flow: 50},
			}},
		},
	}
	t29hy2AnnotateModel(result)
	if result.DataSource != "estimated" || result.IsDemo || result.Degraded || result.PublishedAt == nil {
		t.Fatalf("annotate %+v", result)
	}
	block := t29hy2HorizonBlock(result, 24)
	// 洪量只积分有完整时间步的断面，峰值流量独立取最高断面，不能将断面流量相加。
	t29hy2Near(t, block["volume"].(float64), 172.8)
	t29hy2Near(t, block["peakFlow"].(float64), 50)
	t29hy2Near(t, block["peakLevel"].(float64), 1.5)
	if block["peakAt"] != "控制断面" || block["source"] != "estimated" || block["isDemo"] != false {
		t.Fatalf("%#v", block)
	}
	result.Source = "precomputed"
	t29hy2AnnotateModel(result)
	if result.DataSource != "seed" || !result.IsDemo {
		t.Fatalf("precomputed should be seed demo: %+v", result)
	}
}

func TestT29hy2ForecastKeepsModelAndDropsFormula(t *testing.T) {
	t.Setenv(hydF2ModelResultFileEnv, "")
	data := t29hy2Call(t, http.MethodGet, "/api/hydro/flood/forecast", []uint{1})
	h24 := t29hy2Obj(t, data, "h24")
	h72 := t29hy2Obj(t, data, "h72")
	t29hy2Near(t, t29hy2Num(t, h24, "volume"), 1060.2)
	t29hy2Near(t, t29hy2Num(t, h24, "peakFlow"), 147.6)
	t29hy2Near(t, t29hy2Num(t, h24, "peakLevel"), 2.83)
	if h24["peakAt"] != "示范河下游断面" || h24["source"] != "seed" || h24["isDemo"] != true {
		t.Fatalf("h24 %#v", h24)
	}
	t29hy2Near(t, t29hy2Num(t, h72, "volume"), 3072.1)
	t29hy2Near(t, t29hy2Num(t, h72, "peakFlow"), 147.6)
	meta := t29hy2Obj(t, data, "modelResult")
	if meta["modelName"] != "示范河道预计算演进结果" || meta["degraded"] != false || meta["dataSource"] != "seed" {
		t.Fatalf("meta %#v", meta)
	}
	if meta["calculatedAt"] == nil || meta["publishedAt"] == nil || meta["modelFamilyDescription"] == "" {
		t.Fatalf("publish/family %#v", meta)
	}
	if data["source"] != "seed" || data["isDemo"] != true || data["degraded"] != false {
		t.Fatalf("top %#v", data)
	}
	summary, _ := data["summary"].(string)
	if !strings.Contains(summary, "示范河下游断面") || !strings.Contains(summary, "不是公式外推") || strings.Contains(summary, "hydFuture") {
		t.Fatalf("summary %s", summary)
	}
	models, _ := data["models"].([]any)
	if len(models) != 3 || !strings.Contains(t29hy2MustJSON(t, models), "水动力") {
		t.Fatalf("models %#v", models)
	}
	warning := t29hy2Obj(t, data, "warning")
	t29hy2Nil(t, warning, "f24")
	t29hy2Nil(t, warning, "h24")
	t29hy2Nil(t, warning, "overLimit")
	if warning["level"] != float64(0) || warning["source"] != "missing" || warning["isDemo"] != false {
		t.Fatalf("warning %#v", warning)
	}
	triggers, _ := warning["triggers"].([]any)
	if len(triggers) != 0 {
		t.Fatalf("triggers %#v", triggers)
	}
}

func TestT29hy2ForecastMissingIsDegraded(t *testing.T) {
	t.Setenv(hydF2ModelResultFileEnv, filepath.Join(t.TempDir(), "missing.json"))
	data := t29hy2Call(t, http.MethodGet, "/api/hydro/flood/forecast", []uint{1})
	h24 := t29hy2Obj(t, data, "h24")
	h72 := t29hy2Obj(t, data, "h72")
	t29hy2Nil(t, h24, "volume")
	t29hy2Nil(t, h24, "peakFlow")
	t29hy2Nil(t, h24, "peakLevel")
	t29hy2Nil(t, h72, "volume")
	if h24["source"] != "missing" || h24["isDemo"] != false || t29hy2Num(t, h24, "hours") != 24 {
		t.Fatalf("h24 %#v", h24)
	}
	if data["degraded"] != true || data["source"] != "missing" || data["isDemo"] != false {
		t.Fatalf("top %#v", data)
	}
	summary, _ := data["summary"].(string)
	if !strings.Contains(summary, "降级") || !strings.Contains(summary, "未使用公式外推") || strings.Contains(summary, "万m³") {
		t.Fatalf("summary %s", summary)
	}
	meta := t29hy2Obj(t, data, "modelResult")
	t29hy2Nil(t, meta, "calculatedAt")
	t29hy2Nil(t, meta, "publishedAt")
	family, _ := meta["modelFamilyDescription"].(string)
	if !strings.Contains(family, "模型族") || !strings.Contains(family, "水动力") || meta["degraded"] != true {
		t.Fatalf("meta %#v", meta)
	}
	models, _ := data["models"].([]any)
	if len(models) != 3 {
		t.Fatal(models)
	}
	read := t29hy2Call(t, http.MethodGet, "/api/hydro/flood/model-result", []uint{1})
	if read["degraded"] != true || read["dataSource"] != "missing" {
		t.Fatalf("model-result %#v", read)
	}
	if desc, _ := read["modelFamilyDescription"].(string); !strings.Contains(desc, "模型族") {
		t.Fatalf("family %s", desc)
	}
}

func TestT29hy2ForecastOutOfScopeKeepsPublishTime(t *testing.T) {
	t.Setenv(hydF2ModelResultFileEnv, "")
	data := t29hy2Call(t, http.MethodGet, "/api/hydro/flood/forecast", []uint{99})
	h24 := t29hy2Obj(t, data, "h24")
	t29hy2Nil(t, h24, "volume")
	t29hy2Nil(t, h24, "peakFlow")
	if data["degraded"] != true || data["source"] != "missing" {
		t.Fatalf("%#v", data)
	}
	meta := t29hy2Obj(t, data, "modelResult")
	if meta["modelName"] != "示范河道预计算演进结果" || meta["calculatedAt"] == nil || meta["publishedAt"] == nil {
		t.Fatalf("should keep family publish time: %#v", meta)
	}
	if meta["degraded"] != true || meta["dataSource"] != "missing" {
		t.Fatalf("meta %#v", meta)
	}
	summary, _ := data["summary"].(string)
	if !strings.Contains(summary, "发布时间") || strings.Contains(summary, "万m³") {
		t.Fatalf("summary %s", summary)
	}
}

func TestT29hy2ExternalFileIsEstimatedForecast(t *testing.T) {
	at := time.Date(2026, 12, 16, 8, 0, 0, 0, time.FixedZone("CST", 8*3600))
	raw := map[string]any{
		"modelName": "外部演进", "version": "2",
		"modelFamilyDescription": "外部水动力求解",
		"uncertaintyDescription": "区间由求解器给出",
		"calculatedAt":           at.Format(time.RFC3339),
		"boundaryConditions":     []any{},
		"inputs": []any{map[string]any{
			"plantId": 7, "code": "inflow", "name": "来水", "value": 10, "unit": "m3/s",
			"source": "边界文件", "quality": "observed", "at": at.Format(time.RFC3339),
		}},
		"sections": []any{map[string]any{
			"plantId": 7, "id": "s1", "name": "控制断面", "river": "外河", "chainage": 1, "warn": 2, "crest": 3,
			"results": []any{
				map[string]any{"hour": 0, "at": at.Format(time.RFC3339), "waterLevel": 1, "flow": 10},
				map[string]any{"hour": 24, "at": at.Add(24 * time.Hour).Format(time.RFC3339), "waterLevel": 1.5, "flow": 30},
			},
		}},
		"gridResults": []any{},
	}
	buf, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "model.json")
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(hydF2ModelResultFileEnv, path)
	data := t29hy2Call(t, http.MethodGet, "/api/hydro/flood/forecast", []uint{7})
	h24 := t29hy2Obj(t, data, "h24")
	t29hy2Near(t, t29hy2Num(t, h24, "volume"), 172.8)
	if h24["source"] != "estimated" || h24["isDemo"] != false || data["isDemo"] != false || data["source"] != "estimated" {
		t.Fatalf("h24 %#v top %#v", h24, data)
	}
	meta := t29hy2Obj(t, data, "modelResult")
	if meta["source"] != "external" || meta["degraded"] != false || meta["calculatedAt"] == nil {
		t.Fatalf("meta %#v", meta)
	}
	warning := t29hy2Obj(t, data, "warning")
	if warning["level"] != float64(0) || warning["source"] != "missing" {
		t.Fatalf("estimated forecast must not become an alarm: %#v", warning)
	}
}

func TestT29hy2ConclusionGate(t *testing.T) {
	if !t29hy2AllowsConclusion("measured", false) || !t29hy2AllowsConclusion("estimated", true) {
		t.Fatal("measured and explicit degraded estimate should allow a conclusion")
	}
	for _, origin := range []string{"seed", "missing", "demo", "estimated"} {
		if origin == "estimated" {
			continue
		}
		if t29hy2AllowsConclusion(origin, false) {
			t.Fatalf("%s must not conclude", origin)
		}
	}
	if t29hy2AllowsConclusion("estimated", false) || t29hy2AllowsConclusion("measured", true) {
		t.Fatal("unmarked estimate and degraded measured must not pass as a clean measurement")
	}
	if !t29hy2CountBackpressure("measured", false, "backed") {
		t.Fatal("measured backed should count")
	}
	if t29hy2CountBackpressure("estimated", true, "backed") || t29hy2CountBackpressure("measured", false, "normal") {
		t.Fatal("degraded estimate and normal must stay out of the alarm summary")
	}
	risk, margin := t29hy2Backpressure(5.23, 3, 4)
	if risk != "backed" {
		t.Fatal(risk)
	}
	t29hy2Near(t, margin, dispR2(4-5.23))

	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	stop := 4.0
	base := hydY10Response{AsOf: now, Points: []hydY10Point{{
		ID: 1, Name: "甲", StopDrainLevelM: &stop,
		Sources:  map[string]hydY10FieldMeta{"depthCm": hydY10MissingMeta()},
		Forecast: []hydY10Forecast{{At: now, LevelM: 5, Meta: hydY10DemoMeta()}},
	}}}
	demo := hydY10BuildPreview(base)
	if len(demo.Points) != 0 || demo.Summary.Backed != 0 || demo.DataSource != "missing" || !demo.Degraded {
		t.Fatalf("demo forecast leaked: %+v", demo)
	}
	base.Points[0].Forecast[0].Meta = t29hy2DegradedMeta(now)
	degraded := hydY10BuildPreview(base)
	if len(degraded.Points) != 1 || degraded.Points[0].Risk != "backed" || degraded.Summary.Backed != 0 || degraded.DataSource != "estimated" {
		t.Fatalf("explicit degrade should show and not count: %+v", degraded)
	}
	base.Points[0].Forecast[0].Meta = hydY10MeasuredMeta(now)
	measured := hydY10BuildPreview(base)
	if len(measured.Points) != 1 || measured.Summary.Backed != 1 || measured.DataSource != "measured" || measured.Degraded {
		t.Fatalf("measured preview: %+v", measured)
	}
}

func TestT29hy2Freshness(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.Local)
	value := 1.2
	row := func(at time.Time, source string, q int8, val *float64) t29hy2LatestRow {
		recv := at
		return t29hy2LatestRow{PointID: 1, PlantID: 1, PointCode: "P", Value: val, Q: q, RecvTS: &recv, Source: source}
	}
	limit := t29hy2FreshLimit(0)
	if limit != 15*time.Minute || t29hy2FreshLimit(60) != 15*time.Minute || t29hy2FreshLimit(600) != 30*time.Minute {
		t.Fatalf("limits %s %s %s", limit, t29hy2FreshLimit(60), t29hy2FreshLimit(600))
	}
	if !t29hy2RowMeasured(row(now.Add(-15*time.Minute), "mqtt", 0, &value), now, limit) {
		t.Fatal("15 min is still fresh")
	}
	if t29hy2RowMeasured(row(now.Add(-15*time.Minute-time.Second), "mqtt", 0, &value), now, limit) {
		t.Fatal("older than 15 min is stale")
	}
	if t29hy2RowMeasured(row(now.Add(-time.Minute), "seed", 0, &value), now, limit) ||
		t29hy2RowMeasured(row(now.Add(-time.Minute), "simulated", 0, &value), now, limit) ||
		t29hy2RowMeasured(row(now.Add(-time.Minute), "demo_feed", 0, &value), now, limit) ||
		t29hy2RowMeasured(row(now.Add(-time.Minute), "mqtt", 2, &value), now, limit) ||
		t29hy2RowMeasured(row(now.Add(-time.Minute), "mqtt", 0, nil), now, limit) {
		t.Fatal("non-mqtt, bad q or null value must not be measured")
	}
	if !t29hy2RowMeasured(row(now.Add(time.Minute), "mqtt", 0, &value), now, limit) {
		t.Fatal("future recv is not expired")
	}
	long := t29hy2FreshLimit(600)
	if !t29hy2RowMeasured(row(now.Add(-20*time.Minute), "mqtt", 0, &value), now, long) {
		t.Fatal("20 min is inside 3x 600s")
	}
	if t29hy2RowMeasured(row(now.Add(-31*time.Minute), "mqtt", 0, &value), now, long) {
		t.Fatal("31 min exceeds 3x 600s")
	}
}

func t29hy2DB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t29hy2.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&DrWaterlogPoint{}, &DrWaterlogExt{}, &DrWaterlogReading{},
		&HydLevee{}, &HydStation{},
		&model.MonitorPoint{}, &IotBind{}, &IotProperty{},
		&model.PumpStation{}, &model.Device{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

type t29hy2Fixture struct {
	plant      uint
	point      DrWaterlogPoint
	levee      HydLevee
	pump       model.PumpStation
	device     model.Device
	levelPoint model.MonitorPoint
	depthPoint model.MonitorPoint
}

func t29hy2SeedJoint(t *testing.T, db *gorm.DB) t29hy2Fixture {
	t.Helper()
	plant := uint(1)
	station := HydStation{SupOrgRef: SupOrgRef{PlantID: plant}, Code: "ST", Name: "水文站", Kind: "水文站"}
	if err := db.Create(&station).Error; err != nil {
		t.Fatal(err)
	}
	levee := HydLevee{
		SupOrgRef: SupOrgRef{PlantID: plant}, Code: "LV", Name: "甲堤", River: "甲江",
		StationID: station.ID, BaseLv: 8.8, Rise: 1, Warn: 3, Lng: 120.1, Lat: 31.2,
	}
	if err := db.Create(&levee).Error; err != nil {
		t.Fatal(err)
	}
	pump := model.PumpStation{PlantID: plant, Code: "PU", Name: "甲泵", Status: "running", PumpCount: 2}
	if err := db.Create(&pump).Error; err != nil {
		t.Fatal(err)
	}
	device := model.Device{Base: model.Base{ID: 1001}, PlantID: plant, Code: "PU-1", Name: "1号泵", StationID: pump.ID, StationType: "pump", Category: "水泵", Status: "running"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	point := DrWaterlogPoint{PlantID: plant, Code: "WL", Name: "易涝甲", Lng: 120.1, Lat: 31.2, PumpID: pump.ID, PumpName: "甲泵"}
	if err := db.Create(&point).Error; err != nil {
		t.Fatal(err)
	}
	ext := DrWaterlogExt{PlantID: plant, PointID: point.ID, River: "甲江", StopDrainLevelM: 4}
	if err := db.Create(&ext).Error; err != nil {
		t.Fatal(err)
	}
	reading := DrWaterlogReading{PointID: point.ID, TS: time.Now(), Depth: 40}
	if err := db.Create(&reading).Error; err != nil {
		t.Fatal(err)
	}
	levelPoint := model.MonitorPoint{PlantID: plant, Code: "LV-LVL", Name: "外江", Target: "hyd_levee", TargetID: levee.ID}
	depthPoint := model.MonitorPoint{PlantID: plant, Code: "WL-DEP", Name: "积水", Target: "waterlog", TargetID: point.ID}
	if err := db.Create(&levelPoint).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&depthPoint).Error; err != nil {
		t.Fatal(err)
	}
	binds := []IotBind{
		{ProductKey: "hydro-test", PropCode: "level", Target: "monitor", TargetID: levelPoint.ID, TargetCode: levelPoint.Code, IotCode: "iot-lv"},
		{ProductKey: "hydro-test", PropCode: "depth", Target: "monitor", TargetID: depthPoint.ID, TargetCode: depthPoint.Code, IotCode: "iot-dp"},
		{ProductKey: "hydro-test", PropCode: "pump_run", Target: "device", TargetID: device.ID, TargetCode: "pump_run", IotCode: "iot-pu"},
	}
	if err := db.Create(&binds).Error; err != nil {
		t.Fatal(err)
	}
	properties := []IotProperty{
		{ProductKey: "hydro-test", Code: "level", SampleSec: 60},
		{ProductKey: "hydro-test", Code: "depth", SampleSec: 60},
		{ProductKey: "hydro-test", Code: "pump_run", SampleSec: 60},
	}
	if err := db.Create(&properties).Error; err != nil {
		t.Fatal(err)
	}
	return t29hy2Fixture{plant: plant, point: point, levee: levee, pump: pump, device: device, levelPoint: levelPoint, depthPoint: depthPoint}
}

func t29hy2CreateLatest(t *testing.T, db *gorm.DB) {
	t.Helper()
	err := db.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER,
		dev_ts DATETIME,
		recv_ts DATETIME,
		source TEXT
	)`).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29hy2InsertLatest(t *testing.T, db *gorm.DB, pointID, plantID uint, code string, value *float64, q int, at time.Time, source string) {
	t.Helper()
	err := db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pointID, plantID, code, value, q, at.UTC().Format("2006-01-02 15:04:05"), at.UTC().Format("2006-01-02 15:04:05"), source).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29hy2Assemble(t *testing.T, db *gorm.DB, now time.Time) hydY10Response {
	t.Helper()
	out, err := (&H{DB: db}).hydY10Assemble([]uint{1}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Points) != 1 {
		t.Fatalf("points %+v", out.Points)
	}
	return out
}

func TestT29hy2JointMissingStaysMissing(t *testing.T) {
	db := t29hy2DB(t)
	fx := t29hy2SeedJoint(t, db)
	now := time.Now()
	out := t29hy2Assemble(t, db, now)
	p := out.Points[0]
	if p.OuterLevelM != nil || p.DepthCm != nil || p.Backpressure != "unknown" || len(p.Forecast) != 0 {
		t.Fatalf("formula or seed leaked: %+v", p)
	}
	if p.Sources["outerLevelM"].DataSource != "missing" || p.Sources["depthCm"].DataSource != "missing" || p.Sources["forecast"].DataSource != "missing" {
		t.Fatalf("sources %+v", p.Sources)
	}
	if out.Summary.Backed != 0 || out.Summary.Near != 0 || out.Summary.Flooded != 0 || out.Summary.RiverWarning != 0 || out.Summary.Unlinked != 0 {
		t.Fatalf("summary %+v", out.Summary)
	}
	if p.Pump.State != "缺测" || p.Pump.Meta.DataSource != "missing" || strings.Contains(p.Pump.State, "运行") {
		t.Fatalf("pump %+v", p.Pump)
	}
	if p.LeveeName != fx.levee.Name {
		t.Fatalf("link %s", p.LeveeName)
	}
	wrongCode := t29hy2LatestRow{PlantID: fx.plant, PointID: fx.levelPoint.ID, PointCode: "another-point", Value: t29hy2F64(5)}
	bind := IotBind{TargetCode: fx.levelPoint.Code, IotCode: "iot-lv"}
	if t29hy2RowMatchesMonitor(wrongCode, fx.levelPoint, bind) {
		t.Fatal("latest row with a different point code must not satisfy the binding")
	}
	preview := hydY10BuildPreview(out)
	if len(preview.Points) != 0 || preview.DataSource != "missing" || !preview.Degraded || !strings.Contains(preview.Note, "不使用水位公式外推") {
		t.Fatalf("preview %+v", preview)
	}
	if strings.Contains(out.Note, "规则计算") {
		t.Fatal(out.Note)
	}
}

func TestT29hy2JointMeasuredBackpressure(t *testing.T) {
	db := t29hy2DB(t)
	fx := t29hy2SeedJoint(t, db)
	t29hy2CreateLatest(t, db)
	now := time.Now()
	level, depth, run := 5.23, 20.0, 1.0
	t29hy2InsertLatest(t, db, fx.levelPoint.ID, fx.plant, fx.levelPoint.Code, &level, 0, now.Add(-time.Minute), "mqtt")
	t29hy2InsertLatest(t, db, fx.depthPoint.ID, fx.plant, fx.depthPoint.Code, &depth, 0, now.Add(-time.Minute), "mqtt")
	t29hy2InsertLatest(t, db, fx.device.ID, fx.plant, "pump_run", &run, 0, now.Add(-time.Minute), "mqtt")
	out := t29hy2Assemble(t, db, now)
	p := out.Points[0]
	if p.OuterLevelM == nil || *p.OuterLevelM != 5.23 {
		t.Fatalf("outer %+v", p.OuterLevelM)
	}
	if p.Backpressure != "backed" || p.MarginM == nil || *p.MarginM >= 0 {
		t.Fatalf("backpressure %s margin %v", p.Backpressure, p.MarginM)
	}
	if p.Sources["outerLevelM"].DataSource != "measured" || p.Sources["outerLevelM"].Source != "iot" || p.Sources["outerLevelM"].IsDemo {
		t.Fatalf("outer meta %+v", p.Sources["outerLevelM"])
	}
	if p.Sources["backpressure"].DataSource != "measured" {
		t.Fatalf("conclusion meta %+v", p.Sources["backpressure"])
	}
	if p.DepthCm == nil || *p.DepthCm != 20 || p.DepthRisk != "yellow" {
		t.Fatalf("depth %v %s", p.DepthCm, p.DepthRisk)
	}
	if out.Summary.Backed != 1 || out.Summary.Flooded != 1 {
		t.Fatalf("summary %+v", out.Summary)
	}
	if !strings.Contains(p.Pump.State, "运行中") || p.Pump.Meta.DataSource != "measured" || p.Pump.Running != 1 {
		t.Fatalf("pump %+v", p.Pump)
	}
	if len(p.Forecast) != 0 {
		t.Fatalf("forecast %+v", p.Forecast)
	}
	preview := hydY10BuildPreview(out)
	if len(preview.Points) != 0 || preview.Summary.Backed != 0 {
		t.Fatalf("no forecast series, preview must stay empty: %+v", preview)
	}
}

func TestT29hy2LatestRejectsUnmeasured(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name   string
		source string
		q      int
		age    time.Duration
		value  *float64
	}{
		{name: "seed", source: "seed", q: 0, age: time.Minute, value: t29hy2F64(9.9)},
		{name: "simulated", source: "simulated", q: 0, age: time.Minute, value: t29hy2F64(9.9)},
		{name: "demo", source: "demo_feed", q: 0, age: time.Minute, value: t29hy2F64(9.9)},
		{name: "badq", source: "mqtt", q: 2, age: time.Minute, value: t29hy2F64(9.9)},
		{name: "stale", source: "mqtt", q: 0, age: 20 * time.Minute, value: t29hy2F64(9.9)},
		{name: "null", source: "mqtt", q: 0, age: time.Minute, value: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := t29hy2DB(t)
			fx := t29hy2SeedJoint(t, db)
			t29hy2CreateLatest(t, db)
			t29hy2InsertLatest(t, db, fx.levelPoint.ID, fx.plant, fx.levelPoint.Code, tc.value, tc.q, now.Add(-tc.age), tc.source)
			t29hy2InsertLatest(t, db, fx.depthPoint.ID, fx.plant, fx.depthPoint.Code, tc.value, tc.q, now.Add(-tc.age), tc.source)
			out := t29hy2Assemble(t, db, now)
			p := out.Points[0]
			if p.OuterLevelM != nil || p.DepthCm != nil || p.Backpressure != "unknown" || out.Summary.Backed != 0 || out.Summary.Flooded != 0 {
				t.Fatalf("%s leaked %+v summary %+v", tc.name, p, out.Summary)
			}
		})
	}
}

func TestT29hy2SamplePeriodExtendsFreshness(t *testing.T) {
	db := t29hy2DB(t)
	fx := t29hy2SeedJoint(t, db)
	t29hy2CreateLatest(t, db)
	if err := db.Model(&IotProperty{}).Where("product_key = ? AND code = ?", "hydro-test", "level").Update("sample_sec", 600).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	level := 3.85
	t29hy2InsertLatest(t, db, fx.levelPoint.ID, fx.plant, fx.levelPoint.Code, &level, 0, now.Add(-20*time.Minute), "mqtt")
	depth := 40.0
	t29hy2InsertLatest(t, db, fx.depthPoint.ID, fx.plant, fx.depthPoint.Code, &depth, 0, now.Add(-20*time.Minute), "mqtt")
	out := t29hy2Assemble(t, db, now)
	p := out.Points[0]
	if p.OuterLevelM == nil || *p.OuterLevelM != 3.85 || p.Backpressure != "near" {
		t.Fatalf("20 min should be fresh at 3x600s: %+v", p)
	}
	if p.DepthCm != nil || out.Summary.Flooded != 0 {
		t.Fatal("the slower level sample period must not extend depth freshness")
	}
	if err := db.Exec(`DELETE FROM iot_point_latest`).Error; err != nil {
		t.Fatal(err)
	}
	t29hy2InsertLatest(t, db, fx.levelPoint.ID, fx.plant, fx.levelPoint.Code, &level, 0, now.Add(-31*time.Minute), "mqtt")
	out = t29hy2Assemble(t, db, now)
	if out.Points[0].OuterLevelM != nil || out.Points[0].Backpressure != "unknown" {
		t.Fatalf("31 min should be stale: %+v", out.Points[0])
	}
}

func TestT29hy2LatestQueryErrorIsMissing(t *testing.T) {
	db := t29hy2DB(t)
	t29hy2SeedJoint(t, db)
	if err := db.Exec(`CREATE TABLE iot_point_latest (id INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	out, err := (&H{DB: db}).hydY10Assemble([]uint{1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Points) != 1 || out.Points[0].OuterLevelM != nil || out.Points[0].Backpressure != "unknown" {
		t.Fatalf("%+v", out.Points)
	}
}

func TestT29hy2PumpPartialMissing(t *testing.T) {
	db := t29hy2DB(t)
	fx := t29hy2SeedJoint(t, db)
	other := model.Device{PlantID: fx.plant, Code: "PU-2", Name: "2号泵", StationID: fx.pump.ID, StationType: "pump", Category: "水泵", Status: "running"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{PropCode: "pump_run", Target: "device", TargetID: other.ID, TargetCode: "pump_run", IotCode: "iot-pu-2"}).Error; err != nil {
		t.Fatal(err)
	}
	t29hy2CreateLatest(t, db)
	now := time.Now()
	run := 1.0
	t29hy2InsertLatest(t, db, fx.device.ID, fx.plant, "pump_run", &run, 0, now.Add(-time.Minute), "mqtt")
	out := t29hy2Assemble(t, db, now)
	pump := out.Points[0].Pump
	if pump.Meta.DataSource != "missing" || !strings.Contains(pump.State, "部分缺测") || pump.Running != 1 || pump.Total != 2 {
		t.Fatalf("%+v", pump)
	}
}

func t29hy2F64(v float64) *float64 { return &v }

func t29hy2MustJSON(t *testing.T, v any) string {
	t.Helper()
	buf, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(buf)
}
