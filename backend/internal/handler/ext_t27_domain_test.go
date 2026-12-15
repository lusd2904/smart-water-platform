package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t27DomainDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "t27")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func t27DomainPut(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, r := range rows {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
}
func t27DomainRouter(db *gorm.DB, ids []uint, path string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Role: "admin", RootPath: "/1/", Org: model.Org{Base: model.Base{ID: 10}, Path: path}, PlantIDs: ids})
	})
	t27DomainRoutes(&H{DB: db}, r.Group("/api"))
	return r
}
func t27DomainGet(t *testing.T, r *gin.Engine, path string, status int) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/t27/domain/"+path, nil))
	if w.Code != status {
		t.Fatalf("GET %s: expected %d, got %d: %s", path, status, w.Code, w.Body.String())
	}
	var body struct {
		Code int
		Data map[string]any
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if status == 200 && body.Code != 0 {
		t.Fatalf("error envelope: %s", w.Body.String())
	}
	return body.Data
}
func t27DomainObject(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected object, got %#v", v)
	}
	return m
}
func t27DomainItem(t *testing.T, data map[string]any, key string) map[string]any {
	t.Helper()
	items, ok := data["items"].([]any)
	if !ok {
		t.Fatalf("missing indicators: %#v", data)
	}
	for _, raw := range items {
		x := t27DomainObject(t, raw)
		if x["key"] == key {
			return x
		}
	}
	t.Fatalf("missing item %s", key)
	return nil
}
func t27DomainNumber(t *testing.T, v any, want float64) {
	t.Helper()
	n, ok := v.(float64)
	if !ok || math.Abs(n-want) > .001 {
		t.Fatalf("expected %.5f, got %#v", want, v)
	}
}
func t27DomainFixture(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	db := t27DomainDB(t, &model.Plant{}, &model.ProcessUnit{}, &model.MetricPoint{}, &model.Outfall{}, &model.PumpStation{}, &model.PipeSegment{}, &model.Manhole{}, &model.Household{}, &SupPlant{}, &SupDma{}, &SupPumphouse{}, &WwUnitSensor{})
	// Deliberately different Plant.ID and OrgID catch the common scope-key mixup.
	t27DomainPut(t, db,
		&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "可见厂", Capacity: 2, Process: "AAO_DEEP"},
		&model.Plant{Base: model.Base{ID: 2}, OrgID: 202, Name: "秘密二厂", Capacity: 99, Process: "MBR"},
		&SupPlant{Base: model.Base{ID: 11}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Capacity: 1, Name: "供水厂"},
		&SupDma{Base: model.Base{ID: 12}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Legit: 1000, Leak: 10, Apparent: .02},
		&SupDma{Base: model.Base{ID: 13}, SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Legit: 900000, Leak: 99},
		&SupDma{Base: model.Base{ID: 14}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/3/20/"}, Legit: 800000, Leak: 99},
		&SupPumphouse{Base: model.Base{ID: 21}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Name: "供水泵房", Households: 1000, SetP: .4, InP: .1, Status: "running"},
		&SupPumphouse{Base: model.Base{ID: 22}, SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Name: "秘密二供"},
		&SupPumphouse{Base: model.Base{ID: 23}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/3/20/"}, Name: "同厂跨组织泵房"},
		&model.PumpStation{Base: model.Base{ID: 31}, PlantID: 1, ZoneID: 7, Code: "PS1", Capacity: 200, PumpCount: 2, Level: 2, Status: "running"},
		&model.PumpStation{Base: model.Base{ID: 32}, PlantID: 2, ZoneID: 7, Code: "PS2", Capacity: 9999, PumpCount: 4},
		&model.Outfall{Base: model.Base{ID: 41}, PlantID: 1, ZoneID: 7, ManholeID: 51, Code: "OF1", DryFlow: true, River: "测试河", Lng: 120, Lat: 31},
		&model.Outfall{Base: model.Base{ID: 42}, PlantID: 2, ZoneID: 7, Code: "OF2", DryFlow: true},
		&model.Manhole{ID: 51, PlantID: 1, ZoneID: 7, Kind: "YS", Status: "normal"},
		&model.Manhole{ID: 52, PlantID: 1, ZoneID: 7, Kind: "WS", Status: "silted"},
		&model.Manhole{ID: 53, PlantID: 2, ZoneID: 7, Status: "秘密检查井"},
		&model.Manhole{ID: 54, PlantID: 1, ZoneID: 8, Status: "越片区检查井"},
		&model.PipeSegment{ID: 61, PlantID: 1, ZoneID: 7, UpID: 52, DownID: 51, Code: "visible-segment", Risk: 85, Defect: "混接与淤堵", SiltRatio: 35},
		&model.PipeSegment{ID: 62, PlantID: 2, ZoneID: 7, UpID: 53, DownID: 51, Code: "secret-segment", Risk: 99},
		&model.PipeSegment{ID: 63, PlantID: 1, ZoneID: 8, UpID: 54, DownID: 51, Code: "other-zone-segment", Risk: 99},
		&model.Household{ID: 71, PlantID: 1, ZoneID: 7, ManholeID: 52, Name: "可见排水户", Risk: "高", DailyFlow: 50},
		&model.Household{ID: 72, PlantID: 2, ZoneID: 7, ManholeID: 52, Name: "秘密排水户", Risk: "高"},
		&model.Household{ID: 73, PlantID: 1, ZoneID: 8, Name: "越片区排水户", Risk: "高"},
		&model.ProcessUnit{Base: model.Base{ID: 81}, PlantID: 1, Name: "AAO生化池", Code: "BIO", Stage: "生物处理"},
		&model.ProcessUnit{Base: model.Base{ID: 82}, PlantID: 2, Name: "秘密工艺单元", Code: "SECRET"},
		&WwUnitSensor{PlantID: 1, UnitID: 81, Code: "do", Name: "溶解氧", Value: 2, Unit: "mg/L", Source: "ext_seed"},
		&WwUnitSensor{PlantID: 2, UnitID: 81, Code: "secret-sensor", Name: "秘密测点", Value: 999, Unit: "mg/L", Source: "real"},
	)
	now := time.Now()
	for _, id := range []uint{1, 2} {
		for code, value := range map[string]float64{"inflow": 1000, "treated": 980, "effluent": 900, "reuse": 80, "cod_in": 200, "cod_out": 20, "nh3_in": 20, "nh3_out": 1} {
			t27DomainPut(t, db, &model.MetricPoint{PlantID: id, Code: code, Value: value, TS: now.Add(-time.Hour)})
		}
	}
	// Concentrations are latest values; flow is summed, excluding old/future data.
	t27DomainPut(t, db, &model.MetricPoint{PlantID: 1, Code: "cod_in", Value: 400, TS: now.Add(-2 * time.Hour)}, &model.MetricPoint{PlantID: 1, Code: "inflow", Value: 99999, TS: now.Add(-25 * time.Hour)}, &model.MetricPoint{PlantID: 1, Code: "inflow", Value: 99999, TS: now.Add(time.Hour)})
	return db, t27DomainRouter(db, []uint{1}, "/1/2/")
}

func TestT27DomainWaterBalance(t *testing.T) {
	_, r := t27DomainFixture(t)
	d := t27DomainGet(t, r, "water-balance", 200)
	if d["source"] == nil {
		t.Fatalf("missing top-level source: %#v", d)
	}
	for _, x := range []struct {
		key    string
		value  float64
		source string
	}{{"supply", 1240, "estimated"}, {"sales", 980, "estimated"}, {"inflow", 1000, "demo"}, {"treated", 980, "demo"}, {"reuse", 80, "demo"}, {"tailwater", 900, "demo"}, {"nonRevenuePct", 20.9677, "estimated"}, {"sewageSupplyRatioPct", 80.6452, "demo"}} {
		item := t27DomainItem(t, d, x.key)
		t27DomainNumber(t, item["value"], x.value)
		if item["source"] != x.source {
			t.Fatalf("%s source: %#v", x.key, item)
		}
	}
	t27DomainNumber(t, t27DomainObject(t, t27DomainObject(t, d["balance"])["residual"])["value"], 20)
	t27DomainNumber(t, t27DomainObject(t, d["supplyCapacity"])["value"], 10000)
}
func TestT27DomainOutfallTrace(t *testing.T) {
	_, r := t27DomainFixture(t)
	d := t27DomainGet(t, r, "outfall-trace?outfallId=41", 200)
	if d["source"] != "real" || len(d["nodes"].([]any)) == 0 || len(d["paths"].([]any)) == 0 || len(d["trace"].([]any)) == 0 {
		t.Fatalf("incomplete trace contract: %#v", d)
	}
	score := t27DomainObject(t, d["score"])
	t27DomainNumber(t, score["value"], 56)
	if score["source"] != "model_est" {
		t.Fatal(score)
	}
	if len(d["upstreamSegments"].([]any)) != 1 || len(d["householdClues"].([]any)) != 1 || len(d["manholes"].([]any)) != 2 {
		t.Fatalf("wrong scope or clues: %#v", d)
	}
	s := t27DomainObject(t, d["upstreamSegments"].([]any)[0])
	if s["relation"] != "topology_upstream" || s["source"] != "real" {
		t.Fatal(s)
	}
	raw, _ := json.Marshal(d)
	for _, secret := range []string{"secret-segment", "other-zone-segment", "秘密", "越片区"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("leaked %s: %s", secret, raw)
		}
	}
}
func TestT27DomainPumpQH(t *testing.T) {
	_, r := t27DomainFixture(t)
	for _, path := range []string{"pump-qh?stationType=drainage&id=31", "pump-qh?stationType=supply&id=21"} {
		t.Run(path, func(t *testing.T) {
			d := t27DomainGet(t, r, path, 200)
			if d["source"] != "hydraulic_model" {
				t.Fatalf("missing source: %#v", d)
			}
			curve := d["curve"].([]any)
			if len(curve) != 7 || d["curveSource"] != "hydraulic_model" {
				t.Fatal(d)
			}
			prevQ, prevH := -1.0, math.MaxFloat64
			for _, raw := range curve {
				p := t27DomainObject(t, raw)
				q, h := p["q"].(float64), p["h"].(float64)
				if q <= prevQ || h > prevH || h < 0 {
					t.Fatal(curve)
				}
				prevQ, prevH = q, h
			}
			op := t27DomainObject(t, d["operatingPoint"])
			if op["source"] != "demo" {
				t.Fatal(op)
			}
			diag := t27DomainObject(t, d["diagnosis"])
			suggested := diag["suggestedRunningPumps"].(float64)
			if suggested < 0 || suggested > 2 {
				t.Fatal(diag)
			}
			if t27DomainObject(t, t27DomainObject(t, op["sources"])["efficiencyPct"])["source"] != "estimated" {
				t.Fatal(op)
			}
		})
	}
}
func TestT27DomainWWTPPID(t *testing.T) {
	_, r := t27DomainFixture(t)
	d := t27DomainGet(t, r, "wwtp-pid?plantId=1", 200)
	if d["source"] != "estimated" || len(d["edges"].([]any)) == 0 || len(d["links"].([]any)) == 0 {
		t.Fatalf("incomplete PID contract: %#v", d)
	}
	if t27DomainObject(t, d["plant"])["process"] != "AAO_DEEP" {
		t.Fatal(d)
	}
	nodes := d["nodes"].([]any)
	if len(nodes) != 9 {
		t.Fatal(nodes)
	}
	for i, raw := range nodes {
		n := t27DomainObject(t, raw)
		if i > 0 && n["upstream"] != t27DomainObject(t, nodes[i-1])["name"] {
			t.Fatal(n)
		}
		if i < 8 && n["downstream"] != t27DomainObject(t, nodes[i+1])["name"] {
			t.Fatal(n)
		}
	}
	t27DomainNumber(t, t27DomainObject(t, t27DomainObject(t, d["loads"])["codIn"])["value"], 200)
	t27DomainNumber(t, t27DomainObject(t, t27DomainObject(t, d["loads"])["codRemovalPct"])["value"], 90)
	bio := t27DomainObject(t, nodes[3])
	if bio["configured"] != true || len(bio["parameters"].([]any)) != 1 {
		t.Fatal(bio)
	}
	reading := t27DomainObject(t, t27DomainObject(t, bio["parameters"].([]any)[0])["reading"])
	if reading["source"] != "demo" {
		t.Fatal(reading)
	}
	raw, _ := json.Marshal(d)
	if strings.Contains(string(raw), "秘密") {
		t.Fatalf("cross-plant PID leak: %s", raw)
	}
}

func TestT27DomainDefaultsAndOrgIsolation(t *testing.T) {
	db, r := t27DomainFixture(t)
	if got := t27DomainGet(t, r, "outfall-trace", 200); t27DomainObject(t, got["outfall"])["id"] != float64(41) {
		t.Fatalf("wrong default outfall: %#v", got["outfall"])
	}
	if got := t27DomainGet(t, r, "pump-qh", 200); t27DomainObject(t, got["station"])["id"] != float64(31) {
		t.Fatalf("wrong default pump: %#v", got["station"])
	}
	if got := t27DomainGet(t, r, "pump-qh?stationType=supply&stationId=21", 200); got["source"] == nil {
		t.Fatal(got)
	}
	if got := t27DomainGet(t, r, "pump-qh?stationType=drainage&pumpId=31", 200); got["source"] == nil {
		t.Fatal(got)
	}
	if got := t27DomainGet(t, r, "wwtp-pid", 200); t27DomainObject(t, got["plant"])["id"] != float64(1) {
		t.Fatalf("wrong default plant: %#v", got["plant"])
	}
	for _, path := range []string{"water-balance?plantId=2", "water-balance?orgId=20", "outfall-trace?outfallId=42", "pump-qh?stationType=drainage&id=32", "wwtp-pid?plantId=2"} {
		t.Run(path, func(t *testing.T) { t27DomainGet(t, r, path, 404) })
	}
	for _, org := range []string{"20", "bogus"} {
		t.Run("header="+org, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/t27/domain/water-balance", nil)
			req.Header.Set("X-Org-ID", org)
			r.ServeHTTP(w, req)
			if w.Code != 403 {
				t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
	// A different authorized scope remains unable to select assets from this org.
	other := t27DomainRouter(db, []uint{2}, "/1/3/")
	for _, path := range []string{"outfall-trace?outfallId=41", "pump-qh?stationType=drainage&stationId=31", "wwtp-pid?plantId=1", "water-balance?plantId=1"} {
		t27DomainGet(t, other, path, 404)
	}
}

func TestT27DomainPermissionIsolation(t *testing.T) {
	db, r := t27DomainFixture(t)
	for _, path := range []string{"outfall-trace?outfallId=42", "pump-qh?stationType=drainage&id=32", "pump-qh?stationType=supply&id=22", "pump-qh?stationType=supply&id=23", "wwtp-pid?plantId=2"} {
		t.Run(path, func(t *testing.T) { t27DomainGet(t, r, path, 404) })
	}
	for _, path := range []string{"", "/1/20/", "/1/%/", "/9/"} {
		t.Run("org="+path, func(t *testing.T) {
			router := t27DomainRouter(db, []uint{1}, path)
			t27DomainGet(t, router, "pump-qh?stationType=supply&id=21", 404)
			d := t27DomainGet(t, router, "water-balance", 200)
			if t27DomainItem(t, d, "supply")["value"] != nil || d["dmaCount"] != float64(0) {
				t.Fatalf("cross-org supply aggregate: %#v", d)
			}
		})
	}
}
func TestT27DomainEmptyScope(t *testing.T) {
	db, _ := t27DomainFixture(t)
	r := t27DomainRouter(db, nil, "/1/")
	for _, path := range []string{"outfall-trace?outfallId=41", "pump-qh?stationType=drainage&id=31", "pump-qh?stationType=supply&id=21", "wwtp-pid?plantId=1"} {
		t27DomainGet(t, r, path, 404)
	}
	d := t27DomainGet(t, r, "water-balance", 200)
	for _, raw := range d["items"].([]any) {
		item := t27DomainObject(t, raw)
		if item["value"] != nil {
			t.Fatalf("empty scope returned flow: %#v", item)
		}
	}
}
func TestT27DomainMissingTables(t *testing.T) {
	for _, withTables := range []bool{false, true} {
		t.Run(strconv.FormatBool(withTables), func(t *testing.T) {
			db := t27DomainDB(t)
			if withTables {
				if err := db.AutoMigrate(&model.Plant{}, &model.MetricPoint{}, &model.Outfall{}, &model.PumpStation{}, &SupPumphouse{}, &SupPlant{}, &SupDma{}); err != nil {
					t.Fatal(err)
				}
			}
			r := t27DomainRouter(db, []uint{1}, "/1/2/")
			d := t27DomainGet(t, r, "water-balance", 200)
			for _, raw := range d["items"].([]any) {
				item := t27DomainObject(t, raw)
				if item["value"] != nil || item["source"] != "demo" {
					t.Fatalf("fabricated empty-table measurement: %#v", item)
				}
			}
			for _, path := range []string{"outfall-trace?outfallId=1", "pump-qh?stationType=drainage&id=1", "pump-qh?stationType=supply&id=1", "wwtp-pid?plantId=1"} {
				t27DomainGet(t, r, path, 404)
			}
		})
	}
}
func TestT27DomainSparseArchives(t *testing.T) {
	db := t27DomainDB(t, &model.Plant{}, &model.Outfall{}, &model.PumpStation{}, &SupPumphouse{}, &SupPlant{})
	t27DomainPut(t, db, &model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Capacity: 2, Process: "MBR"}, &model.Outfall{Base: model.Base{ID: 1}, PlantID: 1}, &model.PumpStation{Base: model.Base{ID: 1}, PlantID: 1}, &SupPumphouse{Base: model.Base{ID: 1}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}})
	r := t27DomainRouter(db, []uint{1}, "/1/2/")
	d := t27DomainGet(t, r, "water-balance", 200)
	in := t27DomainItem(t, d, "inflow")
	t27DomainNumber(t, in["value"], 17000)
	if in["source"] != "estimated" {
		t.Fatal(in)
	}
	trace := t27DomainGet(t, r, "outfall-trace?outfallId=1", 200)
	if len(trace["upstreamSegments"].([]any)) != 0 {
		t.Fatal(trace)
	}
	for _, path := range []string{"pump-qh?stationType=drainage&id=1", "pump-qh?stationType=supply&id=1"} {
		d := t27DomainGet(t, r, path, 200)
		if len(d["curve"].([]any)) != 7 || t27DomainObject(t, d["design"])["source"] != "demo" {
			t.Fatal(d)
		}
	}
	pid := t27DomainGet(t, r, "wwtp-pid?plantId=1", 200)
	if len(pid["nodes"].([]any)) != 9 {
		t.Fatal(pid)
	}
	for _, raw := range pid["nodes"].([]any) {
		n := t27DomainObject(t, raw)
		if n["configured"] != false || t27DomainObject(t, n["codRemovalPct"])["value"] != nil {
			t.Fatalf("invented process measurements: %#v", n)
		}
	}
}
func TestT27DomainBadParameters(t *testing.T) {
	_, r := t27DomainFixture(t)
	for _, path := range []string{"outfall-trace?outfallId=0", "outfall-trace?outfallId=-1", "outfall-trace?outfallId=1%20OR%201=1", "pump-qh?id=21&stationType=invalid", "pump-qh?id=abc&stationType=supply", "wwtp-pid?plantId=4294967296", "wwtp-pid?plantId=0"} {
		t.Run(path, func(t *testing.T) { t27DomainGet(t, r, path, 400) })
	}
}
func TestT27DomainLivePumpProvenance(t *testing.T) {
	db, r := t27DomainFixture(t)
	if err := db.AutoMigrate(&model.MonitorPoint{}, &IotBind{}, &IotMonReading{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, x := range []struct {
		prop, unit, target string
		targetID, plantID  uint
		value              float64
		q                  int8
		age                time.Duration
	}{
		{"pump_flow", "m³/h", "pump", 31, 1, 190, 0, time.Minute},
		{"pump_head", "m", "pump", 31, 1, 10, 0, time.Minute},
		{"pump_flow", "m³/h", "pump", 31, 2, 9999, 0, time.Minute}, // same station id, different plant
		{"pump_flow", "m³/h", "pumphouse", 21, 1, 55, 0, time.Minute},
		{"pump_head", "m", "pumphouse", 21, 1, 30, 0, time.Minute},
	} {
		p := model.MonitorPoint{Base: model.Base{ID: uint(100 + i)}, PlantID: x.plantID, Code: fmt.Sprintf("point-%d", i), Target: x.target, TargetID: x.targetID, Unit: x.unit, Online: true}
		t27DomainPut(t, db, &p, &IotBind{IotCode: fmt.Sprintf("iot-%d", i), PropCode: x.prop, Target: "monitor", TargetID: p.ID, TargetCode: p.Code}, &IotMonReading{PointID: p.ID, TS: now.Add(-x.age), Value: x.value, Q: x.q})
	}
	for _, path := range []string{"pump-qh?stationType=drainage&id=31", "pump-qh?stationType=supply&id=21"} {
		d := t27DomainGet(t, r, path, 200)
		op := t27DomainObject(t, d["operatingPoint"])
		if op["source"] != "real" {
			t.Fatal(op)
		}
		if op["q"].(float64) > 200 {
			t.Fatalf("cross-plant live point leaked: %#v", op)
		}
	}
	// Bad-quality, stale, future or unbound values cannot be asserted as real.
	for _, change := range []struct{ name, sql string }{
		{"bad-quality", "UPDATE monitor_readings SET q = 6"},
		{"stale", "UPDATE monitor_readings SET q = 0, ts = '2000-01-01 00:00:00'"},
		{"future", "UPDATE monitor_readings SET q = 0, ts = '2100-01-01 00:00:00'"},
		{"unbound", "DELETE FROM iot_bind"},
	} {
		t.Run(change.name, func(t *testing.T) {
			if err := db.Exec(change.sql).Error; err != nil {
				t.Fatal(err)
			}
			d := t27DomainGet(t, r, "pump-qh?stationType=drainage&id=31", 200)
			if t27DomainObject(t, d["operatingPoint"])["source"] != "demo" {
				t.Fatal(d)
			}
		})
	}
}
func TestT27DomainMetricProvenanceAndZero(t *testing.T) {
	db, r := t27DomainFixture(t)
	if err := db.Exec("ALTER TABLE metric_points ADD COLUMN source TEXT").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE metric_points SET source = 'real'").Error; err != nil {
		t.Fatal(err)
	}
	d := t27DomainGet(t, r, "water-balance", 200)
	if t27DomainItem(t, d, "inflow")["source"] != "real" {
		t.Fatal(d)
	}
	// An observed zero reuse is meaningful and must not trigger the 2.8% fallback.
	if err := db.Model(&model.MetricPoint{}).Where("plant_id = ? AND code = ?", 1, "reuse").Update("value", 0).Error; err != nil {
		t.Fatal(err)
	}
	d = t27DomainGet(t, r, "water-balance", 200)
	re := t27DomainItem(t, d, "reuse")
	t27DomainNumber(t, re["value"], 0)
	if re["source"] != "real" {
		t.Fatal(re)
	}
	if err := db.Where("plant_id = ? AND code = ?", 1, "cod_out").Delete(&model.MetricPoint{}).Error; err != nil {
		t.Fatal(err)
	}
	pid := t27DomainGet(t, r, "wwtp-pid?plantId=1", 200)
	if t27DomainObject(t, t27DomainObject(t, pid["loads"])["codRemovalPct"])["value"] != nil {
		t.Fatalf("missing outlet is not zero concentration: %#v", pid)
	}
}
func TestT27DomainReadOnlyRoutes(t *testing.T) {
	db, r := t27DomainFixture(t)
	changes := 0
	fail := func(tx *gorm.DB) { changes++; tx.AddError(fmt.Errorf("unexpected write")) }
	if err := db.Callback().Create().Before("gorm:create").Register("t27_readonly", fail); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("t27_readonly", fail); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("t27_readonly", fail); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("PRAGMA query_only = ON").Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"water-balance", "outfall-trace?outfallId=41", "pump-qh?stationType=drainage&id=31", "pump-qh?stationType=supply&id=21", "wwtp-pid?plantId=1"} {
		t27DomainGet(t, r, path, 200)
	}
	if changes != 0 {
		t.Fatalf("handlers attempted %d mutations", changes)
	}
	for _, route := range r.Routes() {
		if route.Method != http.MethodGet {
			t.Fatalf("non-readonly route: %#v", route)
		}
	}
	if len(r.Routes()) != 4 {
		t.Fatalf("expected four routes, got %d", len(r.Routes()))
	}
}
func TestT27DomainDomainTableNames(t *testing.T) {
	db := t27DomainDB(t)
	if err := db.Table("dr_outfalls").AutoMigrate(&model.Outfall{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("dr_pump_stations").AutoMigrate(&model.PumpStation{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("dr_outfalls").Create(&model.Outfall{Base: model.Base{ID: 1}, PlantID: 1, Code: "domain-outfall", DryFlow: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("dr_pump_stations").Create(&model.PumpStation{Base: model.Base{ID: 1}, PlantID: 1, Code: "domain-pump", Capacity: 100, PumpCount: 2}).Error; err != nil {
		t.Fatal(err)
	}
	r := t27DomainRouter(db, []uint{1}, "/1/2/")
	t27DomainGet(t, r, "outfall-trace?outfallId=1", 200)
	t27DomainGet(t, r, "pump-qh?stationType=drainage&id=1", 200)
	denied := t27DomainRouter(db, []uint{2}, "/1/3/")
	t27DomainGet(t, denied, "outfall-trace?outfallId=1", 404)
	t27DomainGet(t, denied, "pump-qh?stationType=drainage&id=1", 404)
}
