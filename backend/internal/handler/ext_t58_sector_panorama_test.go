package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"swplatform/internal/cache"
	"swplatform/internal/middleware"
	"swplatform/internal/testutil"

	"github.com/gin-gonic/gin"
)

func TestT58SectorPanoramaNumericDriverValues(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  float64
		ok    bool
	}{{[]byte(" 12.75 "), 12.75, true}, {int(2), 2, true}, {int32(3), 3, true}, {int64(4), 4, true}, {uint64(5), 5, true}, {float32(6.5), 6.5, true}, {float64(7.5), 7.5, true}, {[]byte("not-a-number"), 0, false}} {
		got, ok := t58SecNumeric(tc.value)
		if got != tc.want || ok != tc.ok {
			t.Errorf("t58SecNumeric(%T(%v)) = %v, %v; want %v, %v", tc.value, tc.value, got, ok, tc.want, tc.ok)
		}
	}
	one, oneOK := t58SecNumeric([]byte("1"))
	zero, zeroOK := t58SecNumeric([]byte("0"))
	if one != 1 || !oneOK || zero != 0 || !zeroOK {
		t.Fatal("byte encoded boolean flags must parse as numeric flags")
	}
}

func TestT58SectorPanoramaEmptyScopeAndEmptyDatabase(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	h := &H{DB: db, Cache: cache.NewMemory()}
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		sector string
		ids    []uint
	}{{"supply", []uint{1}}, {"wwtp", []uint{1}}, {"drainage", []uint{1}}, {"hydro", []uint{1}}, {"supply", nil}} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Set("sw.scope", &middleware.Scope{PlantIDs: tc.ids})
		h.t58SecPanorama(c, tc.sector)
		var envelope struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if envelope.Data["hasData"] != false {
			t.Fatalf("empty %s scope/database hasData = %v", tc.sector, envelope.Data["hasData"])
		}
	}
}

func TestT58SectorPanoramaAggregationScopeAndCache(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	h := &H{DB: db, Cache: cache.NewMemory()}
	if err := db.Migrator().CreateTable(&T49SupplyFilterDisinfect{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []T49SupplyFilterDisinfect{{RecordCode: "F1", PlantID: 1, CtValue: 18, CtRequired: 15, CtPass: true, RecordDate: "2026-12-01"}, {RecordCode: "F2", PlantID: 2, CtValue: 9, CtRequired: 15, CtPass: false, RecordDate: "2026-12-02"}} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	gin.SetMode(gin.TestMode)
	call := func() map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}})
		h.t58SecPanorama(c, "supply")
		var envelope struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return envelope.Data
	}
	first := call()
	if first["hasData"] != true {
		t.Fatalf("expected scoped data, got %#v", first)
	}
	metrics := first["metrics"].(map[string]any)
	filter := metrics["filterDisinfect"].(map[string]any)
	if filter["count"] != float64(1) || filter["avg_ct_value"] != float64(18) || filter["sum_ct_value"] != float64(18) || filter["passed_ct_pass"] != float64(1) {
		t.Fatalf("incorrect CT aggregation: %#v", filter)
	}
	if err := db.Create(&T49SupplyFilterDisinfect{RecordCode: "F3", PlantID: 1, CtValue: 30, CtRequired: 15, CtPass: true}).Error; err != nil {
		t.Fatal(err)
	}
	second := call()
	secondFilter := second["metrics"].(map[string]any)["filterDisinfect"].(map[string]any)
	if secondFilter["count"] != float64(1) {
		t.Fatalf("expected 30s cache hit, got %#v", secondFilter)
	}
	uncached := httptest.NewRecorder()
	uncachedContext, _ := gin.CreateTestContext(uncached)
	uncachedContext.Request = httptest.NewRequest("GET", "/", nil)
	uncachedContext.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}})
	(&H{DB: db}).t58SecPanorama(uncachedContext, "supply")
	var uncachedEnvelope map[string]any
	if err := json.Unmarshal(uncached.Body.Bytes(), &uncachedEnvelope); err != nil {
		t.Fatal(err)
	}
	uncachedData := uncachedEnvelope["data"].(map[string]any)
	uncachedFilter := uncachedData["metrics"].(map[string]any)["filterDisinfect"].(map[string]any)
	if uncachedFilter["count"] != float64(2) {
		t.Fatalf("without an injected dataCacheStore the query must see current database rows: %#v", uncachedFilter)
	}
	other := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(other)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{2}})
	h.t58SecPanorama(c, "supply")
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(other.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	otherFilter := envelope.Data["metrics"].(map[string]any)["filterDisinfect"].(map[string]any)
	if otherFilter["count"] != float64(1) || otherFilter["avg_ct_value"] != float64(9) {
		t.Fatalf("cross-plant isolation failed: %#v", otherFilter)
	}
}

func TestT58SectorPanoramaIrrigationPlanStageCounts(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	h := &H{DB: db}
	if err := db.Exec("CREATE TABLE t49_hydro_irrigation_plans (plant_id integer, quota_wan_m3 real, terminal_deliv_wan_m3 real, plan_stage blob)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO t49_hydro_irrigation_plans (plant_id, quota_wan_m3, terminal_deliv_wan_m3, plan_stage) VALUES (?, ?, ?, ?), (?, ?, ?, ?)", 1, 10, 8, []byte("planned"), 1, 12, 11, []byte("settled")).Error; err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}})
	h.t58SecPanorama(c, "hydro")
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	plans := envelope.Data["metrics"].(map[string]any)["irrigationPlans"].(map[string]any)
	counts := plans["plan_stageCounts"].(map[string]any)
	if plans["count"] != float64(2) || counts["planned"] != float64(1) || counts["settled"] != float64(1) {
		t.Fatalf("incorrect irrigation plan stage counts for byte values: %#v", plans)
	}
}
