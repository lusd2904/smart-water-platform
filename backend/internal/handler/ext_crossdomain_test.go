package handler

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func TestCrossDomainCallPreservesScopeAndQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parent, _ := gin.CreateTestContext(httptest.NewRecorder())
	parent.Request = httptest.NewRequest("GET", "/api/orders?status=draft", nil)
	parent.Set("sw.scope", &mw.Scope{PlantIDs: []uint{7, 11}})

	data, err := crossDomainCall(parent, func(c *gin.Context) {
		resp.OK(c, gin.H{"plantIds": mw.Get(c).PlantIDs, "status": c.Query("status")})
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := crossDomainList(data["plantIds"])
	if len(ids) != 2 || crossDomainNumber(ids[0]) != 7 || crossDomainString(data["status"]) != "draft" {
		t.Fatalf("scope/query not preserved: %#v", data)
	}
}

func TestCrossDomainAggregateBuildsScopedDashboardData(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	data := map[string]map[string]any{
		"supplyRawWater": {
			"sources":  []any{map[string]any{"id": float64(1), "name": "水源", "lng": float64(120.1), "lat": float64(31.1), "level": float64(3), "intakeM3h": float64(100), "issues": []any{}}},
			"rawPipes": []any{map[string]any{"id": float64(8), "path": []any{[]any{float64(120.1), float64(31.1)}, []any{float64(120.2), float64(31.2)}}}},
			"rawPumps": []any{},
			"plants":   []any{map[string]any{"id": float64(2), "name": "供水厂", "capacity": float64(10), "output": float64(100), "lng": float64(120.2), "lat": float64(31.2)}},
			"dataMeta": map[string]any{"source": "ext_seed"},
		},
		"supplyNetwork": {"pipes": []any{}},
		"supplyLeak":    {"dmas": []any{map[string]any{"id": float64(3), "name": "用户分区", "lng": float64(120.3), "lat": float64(31.3), "supply": float64(900), "nrw": float64(8), "mnf": float64(40), "mnfRatio": float64(30), "mnfLimit": float64(25), "mnfOver": true, "users": float64(400)}}},
		"supplyTanks":   {"tanks": []any{map[string]any{"id": float64(4), "name": "二供泵房", "lng": float64(120.35), "lat": float64(31.35), "status": "running", "qualityOk": true, "tankPct": float64(80), "cl": float64(0.2)}}},
		"supplyOrders":  {"list": []any{map[string]any{"id": float64(4), "targetName": "供水厂", "status": "draft", "command": "调压"}}, "total": float64(1)},
		"drainageTopology": {
			"nodes": []any{
				map[string]any{"id": "plant-9", "type": "plant", "name": "污水厂", "plantId": float64(9), "lng": float64(120.4), "lat": float64(31.4), "status": "normal"},
				map[string]any{"id": "pump-6", "type": "pump", "name": "提升泵", "plantId": float64(9), "lng": float64(120.5), "lat": float64(31.5), "status": "running", "level": float64(2.2)},
			},
			"edges": []any{map[string]any{"from": "plant-9", "to": "pump-6", "kind": "pipe", "verified": true}},
		},
		"drainageOverview": {
			"plants": []any{map[string]any{"id": float64(9), "name": "污水厂", "capH": float64(200), "inflow": float64(150), "load": float64(75), "status": "warn", "hasData": true, "dataTs": now}},
			"cso":    map[string]any{"items": []any{map[string]any{"code": "CSO-1", "reason": "高液位"}}},
		},
		"drainageBalance": {"closure": map[string]any{"diff": float64(2), "caliber": "演示口径"}},
		"drainageOrders":  {"list": []any{map[string]any{"id": float64(5), "targetName": "提升泵", "status": "executing", "command": "启泵"}}, "total": float64(1)},
	}

	out := crossDomainAggregate(data, now)
	nodes := crossDomainList(out["nodes"])
	if len(nodes) != 6 {
		t.Fatalf("expected source, water plant, pump house, user zone, WWTP and pump nodes, got %d", len(nodes))
	}
	lines := crossDomainList(out["lines"])
	if len(lines) != 2 {
		t.Fatalf("expected one supply pipe and one drainage topology edge, got %d", len(lines))
	}
	balance := crossDomainObject(out["balance"])
	if crossDomainNumber(balance["supplyM3h"]) != 100 || crossDomainNumber(balance["wastewaterM3h"]) != 150 || crossDomainNumber(balance["wastewaterSupplyRatioPct"]) != 150 {
		t.Fatalf("cross-domain balance summary mismatch: %#v", balance)
	}
	alerts := crossDomainList(out["alerts"])
	orders := crossDomainList(out["dispatchOrders"])
	if len(alerts) != 3 || len(orders) != 2 {
		t.Fatalf("expected combined supply/drainage alerts and orders, alerts=%d orders=%d", len(alerts), len(orders))
	}
	meta := crossDomainObject(out["dataMeta"])
	if crossDomainObject(meta["supply"])["mode"] != "demo" || crossDomainObject(meta["drainage"])["mode"] != "mixed" {
		t.Fatalf("expected data-source labels, got %#v", meta)
	}
}

func TestCrossDomainFilterPlantOrders(t *testing.T) {
	data := map[string]any{"list": []any{
		map[string]any{"id": float64(1), "plantId": float64(7)},
		map[string]any{"id": float64(2), "plantId": float64(8)},
	}}
	crossDomainFilterPlantOrders(data, []uint{7})
	orders := crossDomainList(data["list"])
	if len(orders) != 1 || crossDomainNumber(crossDomainObject(orders[0])["plantId"]) != 7 {
		t.Fatalf("orders outside PlantIDs must be removed: %#v", orders)
	}
}

func TestCrossDomainRealtimeFlowsUsesScopedMeasurements(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, ddl := range []string{
		`CREATE TABLE iot_device (iot_code TEXT PRIMARY KEY, plant_id INTEGER, target_type TEXT, target_id INTEGER)`,
		`CREATE TABLE iot_shadow (iot_code TEXT PRIMARY KEY, reported TEXT, updated_at DATETIME)`,
		`CREATE TABLE metric_points (id INTEGER PRIMARY KEY, plant_id INTEGER, code TEXT, ts DATETIME, value REAL)`,
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO iot_device (iot_code, plant_id, target_type, target_id) VALUES (?,?,?,?), (?,?,?,?)`, "w7", 7, "sup_plant", 70, "w8", 8, "sup_plant", 80).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO iot_shadow (iot_code, reported, updated_at) VALUES (?,?,?), (?,?,?)`, "w7", `{"out_flow":12000}`, now, "w8", `{"out_flow":99000}`, now).Error; err != nil {
		t.Fatal(err)
	}
	for i, value := range []float64{28000, 29600} {
		if err := db.Exec(`INSERT INTO metric_points (plant_id, code, ts, value) VALUES (?,?,?,?)`, 7, "inflow", now.Add(-time.Duration(i)*time.Hour), value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO metric_points (plant_id, code, ts, value) VALUES (?,?,?,?)`, 8, "inflow", now, 99000).Error; err != nil {
		t.Fatal(err)
	}
	flows := crossDomainLoadRealtimeFlows(db, []uint{7}, now)
	if crossDomainNumber(flows["supplyM3h"]) != 12000 || crossDomainNumber(flows["drainM3h"]) != 28800 {
		t.Fatalf("scoped realtime flow mismatch: %#v", flows)
	}
}

func TestCrossDomainRealtimeFlowsNoOptionalTablesKeepsZero(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	flows := crossDomainLoadRealtimeFlows(db, []uint{7}, time.Now())
	if len(flows) != 0 {
		t.Fatalf("missing optional tables must keep zero data: %#v", flows)
	}
}
