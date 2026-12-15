package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t27TestDB(t *testing.T, migrate bool) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "t27.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if migrate {
		if err := db.AutoMigrate(&SupPipe{}, &SupValve{}, &SupDma{}, &SupPumphouse{}); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func t27Call(t *testing.T, db *gorm.DB, path string, scope *mw.Scope) (int, map[string]any) {
	return t27CallHeaders(t, db, path, scope, nil)
}

func t27CallHeaders(t *testing.T, db *gorm.DB, path string, scope *mw.Scope, headers map[string]string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", scope); c.Next() })
	r.GET("/api/t27/supply/valve-isolation", (&H{DB: db}).t27ValveIsolation)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	r.ServeHTTP(w, req)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v: %s", err, w.Body.String())
	}
	data, _ := body["data"].(map[string]any)
	return w.Code, data
}

func t27Scope() *mw.Scope {
	return &mw.Scope{Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/"}, PlantIDs: []uint{1}}
}

func TestT27ValveIsolationPrimaryMinimumCut(t *testing.T) {
	db := t27TestDB(t, true)
	target := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "P-1", FromNode: "A", ToNode: "B", DmaID: 1}
	neighbor := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "P-2", FromNode: "B", ToNode: "C", DmaID: 1}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&neighbor).Error; err != nil {
		t.Fatal(err)
	}
	for _, v := range []SupValve{
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "V-1A", Name: "上游阀", PipeID: target.ID, DmaID: 1, Status: "open", ImpactHouseholds: 12},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "V-1B", Name: "下游阀", PipeID: target.ID, DmaID: 1, Status: "open"},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "V-2", PipeID: neighbor.ID, Status: "open"},
	} {
		if err := db.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&SupDma{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "D-1", Name: "DMA-1", Users: 50}).Error; err != nil {
		t.Fatal(err)
	}
	status, data := t27Call(t, db, "/api/t27/supply/valve-isolation?pipeId=1", t27Scope())
	if status != http.StatusOK {
		t.Fatalf("status=%d data=%v", status, data)
	}
	if got := len(data["primaryValves"].([]any)); got != 2 {
		t.Fatalf("minimum isolation cut should close both target-pipe valves, got %d", got)
	}
	if data["affectedPipeCount"].(float64) != 2 {
		t.Fatalf("BFS pipe reachability=%v", data["affectedPipeCount"])
	}
	if data["estimatedHouseholds"].(float64) != 50 {
		t.Fatalf("households estimate=%v", data["estimatedHouseholds"])
	}
	if data["source"] != "graph_isolation_model" {
		t.Fatalf("source=%v", data["source"])
	}
	if valves, ok := data["valves"].([]any); !ok || len(valves) != 2 {
		t.Fatalf("valves contract=%#v", data["valves"])
	}
	if aff, ok := data["affected"].(map[string]any); !ok || aff["pipeCount"] != float64(2) {
		t.Fatalf("affected contract=%#v", data["affected"])
	}
}

func TestT27ValveIsolationFaultExpansion(t *testing.T) {
	db := t27TestDB(t, true)
	target := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "P-1", FromNode: "A", ToNode: "B"}
	neighbor := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "P-2", FromNode: "B", ToNode: "C"}
	db.Create(&target)
	db.Create(&neighbor)
	db.Create(&SupValve{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "V-BROKEN", PipeID: target.ID, Status: "fault", SecondaryValves: "V-BACKUP"})
	db.Create(&SupValve{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "V-BACKUP", PipeID: neighbor.ID, Status: "open"})
	status, data := t27Call(t, db, "/api/t27/supply/valve-isolation?pipeId=1", t27Scope())
	if status != http.StatusOK {
		t.Fatalf("status=%d data=%v", status, data)
	}
	expansion := data["expansionValves"].([]any)
	if len(expansion) != 1 {
		t.Fatalf("expected secondary backup valve: %#v", expansion)
	}
	if expansion[0].(map[string]any)["code"] != "V-BACKUP" {
		t.Fatalf("wrong expansion valve: %#v", expansion[0])
	}
}

func TestT27ValveIsolationEmptyDatabaseFallback(t *testing.T) {
	status, _ := t27Call(t, t27TestDB(t, false), "/api/t27/supply/valve-isolation?pipeId=1", t27Scope())
	if status != http.StatusNotFound {
		t.Fatalf("empty database status=%d, want 404", status)
	}
}

func TestT27ValveIsolationCrossOrganizationDenied(t *testing.T) {
	db := t27TestDB(t, true)
	db.Create(&SupPipe{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/"}, Code: "OTHER", FromNode: "A", ToNode: "B"})
	scope := &mw.Scope{Org: model.Org{Path: "/1/2/"}, PlantIDs: []uint{1}}
	status, _ := t27Call(t, db, "/api/t27/supply/valve-isolation?pipeId=1", scope)
	if status != http.StatusForbidden {
		t.Fatalf("cross-organization status=%d, want 403", status)
	}
}

func TestT27ValveIsolationParameterAliases(t *testing.T) {
	db := t27TestDB(t, true)
	pipe := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "P-1", FromNode: "A", ToNode: "B"}
	if err := db.Create(&pipe).Error; err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"pipeId", "segmentId", "id", "targetId"} {
		t.Run(key, func(t *testing.T) {
			status, data := t27Call(t, db, "/api/t27/supply/valve-isolation?"+key+"=1", t27Scope())
			if status != http.StatusOK || data["pipeId"] != float64(pipe.ID) {
				t.Fatalf("status=%d data=%v", status, data)
			}
		})
	}
}

func TestT27ValveIsolationDefaultsToFirstVisiblePipe(t *testing.T) {
	db := t27TestDB(t, true)
	foreign := SupPipe{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/"}, Code: "FOREIGN"}
	sibling := SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/20/"}, Code: "SIBLING-PREFIX"}
	visibleLater := SupPipe{Base: model.Base{ID: 7}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "VISIBLE-7"}
	visibleFirst := SupPipe{Base: model.Base{ID: 3}, SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: "VISIBLE-3"}
	for _, p := range []SupPipe{foreign, sibling, visibleLater, visibleFirst} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	status, data := t27Call(t, db, "/api/t27/supply/valve-isolation", t27Scope())
	if status != http.StatusOK || data["pipeId"] != float64(visibleFirst.ID) {
		t.Fatalf("status=%d fallback data=%v", status, data)
	}
	if data["source"] != "graph_isolation_model" || data["primaryValves"] == nil || data["affectedPipeCount"] == nil {
		t.Fatalf("missing contract fields: %v", data)
	}
}

func TestT27ValveIsolationRejectsForeignPlantAndOrgHeader(t *testing.T) {
	db := t27TestDB(t, true)
	foreign := SupPipe{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/"}, Code: "FOREIGN"}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		headers    map[string]string
	}{
		{name: "foreign pipe", path: "/api/t27/supply/valve-isolation?pipeId=" + strconv.FormatUint(uint64(foreign.ID), 10)},
		{name: "foreign plant", path: "/api/t27/supply/valve-isolation?plantId=2"},
		{name: "foreign region", path: "/api/t27/supply/valve-isolation?regionId=3"},
		{name: "foreign org header", path: "/api/t27/supply/valve-isolation?pipeId=1", headers: map[string]string{"X-Org-ID": "99"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := t27CallHeaders(t, db, tc.path, t27Scope(), tc.headers)
			if status != http.StatusForbidden && status != http.StatusNotFound {
				t.Fatalf("status=%d, want 403 or 404", status)
			}
		})
	}
}
