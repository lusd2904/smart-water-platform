package handler

import (
	"testing"

	"swplatform/internal/cache"
	"swplatform/internal/middleware"
	"swplatform/internal/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func t58CkTestRouter(db *gorm.DB, store *cache.Store, ids *[]uint) *gin.Engine {
	r := gin.New()
	h := &H{DB: db, Cache: store}
	a := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &middleware.Scope{PlantIDs: append([]uint(nil), (*ids)...)})
		c.Next()
	})
	h.registerT58CockpitPanorama(a)
	return r
}

func TestT58CockpitPanoramaEmptyDatabase(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	ids := []uint{1}
	r := t58CkTestRouter(db, nil, &ids)
	for _, path := range []string{"/api/cockpit/panorama/business", "/api/cockpit/panorama/safety", "/api/cockpit/panorama/project", "/api/cockpit/panorama/governance"} {
		rec, body := testutil.DoJSON(t, r, "GET", path, nil, nil)
		if rec.Code != 200 || body["code"] != float64(0) {
			t.Fatalf("%s status=%d body=%v", path, rec.Code, body)
		}
		data := body["data"].(map[string]any)
		if data["hasData"] != false {
			t.Fatalf("%s expected hasData=false, got %v", path, data)
		}
		switch path {
		case "/api/cockpit/panorama/business":
			if data["budget"] != nil || data["actual"] != nil {
				t.Fatalf("business metrics should be null without source rows: %v", data)
			}
		case "/api/cockpit/panorama/safety":
			if data["risks"].(map[string]any)["red"] != nil {
				t.Fatalf("safety metrics should be null without source rows: %v", data)
			}
		case "/api/cockpit/panorama/project":
			if data["waterProjects"].(map[string]any)["building"] != nil {
				t.Fatalf("project metrics should be null without source rows: %v", data)
			}
		case "/api/cockpit/panorama/governance":
			if data["esg"].(map[string]any)["latest"] != nil {
				t.Fatalf("governance metrics should be null without source rows: %v", data)
			}
		}
	}
}

func TestT58CockpitPanoramaBusinessAggregationIsolationAndCache(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	models := []any{&T48AnnualBudget{}, &T48UnitWaterCost{}, &T48ArAgingLedger{}}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48AnnualBudget{BudgetCode: "B-1", PlantID: 1, BudgetYear: 2026, Category: "电费", AnnualBudgetWan: 100, ExecutedWan: 40, Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48AnnualBudget{BudgetCode: "B-2", PlantID: 2, BudgetYear: 2026, Category: "电费", AnnualBudgetWan: 900, ExecutedWan: 800, Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48UnitWaterCost{PlantID: 1, Period: "2026-12", PowerCostWan: 10, ChemCostWan: 5, LaborCostWan: 3, DeprecAdminCostWan: 2, TotalCostWan: 20, Status: "confirmed"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48ArAgingLedger{PlantID: 1, AgingBucket: "91-180", OutstandingWan: 7}).Error; err != nil {
		t.Fatal(err)
	}
	store := cache.NewMemory()
	ids := []uint{1}
	r := t58CkTestRouter(db, store, &ids)
	rec, body := testutil.DoJSON(t, r, "GET", "/api/cockpit/panorama/business", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%v", rec.Code, body)
	}
	data := body["data"].(map[string]any)
	if data["budget"] != float64(100) || data["actual"] != float64(40) || data["executionPct"] != float64(40) {
		t.Fatalf("budget aggregate incorrect: %v", data)
	}
	unitCost := data["unitCost"].(map[string]any)
	if unitCost["totalWan"] != float64(20) || unitCost["depreciationWan"] != float64(2) {
		t.Fatalf("unit cost aggregate incorrect: %v", unitCost)
	}
	cis := data["cis"].(map[string]any)
	if cis["over90DaysWan"] != float64(7) {
		t.Fatalf("aging aggregate incorrect: %v", cis)
	}
	if err := db.Where("plant_id = ?", 1).Delete(&T48AnnualBudget{}).Error; err != nil {
		t.Fatal(err)
	}
	_, cached := testutil.DoJSON(t, r, "GET", "/api/cockpit/panorama/business", nil, nil)
	if cached["data"].(map[string]any)["budget"] != float64(100) {
		t.Fatalf("expected cached response, got %v", cached)
	}
}

func TestT58CockpitPanoramaPlantScopeFailsClosed(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	if err := db.AutoMigrate(&T48AnnualBudget{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48AnnualBudget{PlantID: 2, AnnualBudgetWan: 777, ExecutedWan: 300}).Error; err != nil {
		t.Fatal(err)
	}
	ids := []uint{1}
	r := t58CkTestRouter(db, nil, &ids)
	_, body := testutil.DoJSON(t, r, "GET", "/api/cockpit/panorama/business", nil, nil)
	data := body["data"].(map[string]any)
	if data["hasData"] != false || data["budget"] != nil || data["actual"] != nil {
		t.Fatalf("cross plant data leaked: %v", data)
	}
	ids = nil
	_, body = testutil.DoJSON(t, r, "GET", "/api/cockpit/panorama/business", nil, nil)
	if body["data"].(map[string]any)["hasData"] != false {
		t.Fatalf("empty plant scope did not fail closed: %v", body)
	}
}

func TestT58CockpitPanoramaProjectChangesFollowProjectPlant(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	if err := db.AutoMigrate(&T41WaterProject{}, &T41ProjectChange{}); err != nil {
		t.Fatal(err)
	}
	projects := []T41WaterProject{
		{ProjCode: "WP-1", PlantID: 1, ProjName: "一厂项目", Status: "building", BudgetWan: 100},
		{ProjCode: "WP-2", PlantID: 2, ProjName: "二厂项目", Status: "building", BudgetWan: 900},
	}
	if err := db.Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	changes := []T41ProjectChange{
		{ProjectID: projects[0].ID, ChangeCode: "PC-1", Status: "approved"},
		{ProjectID: projects[1].ID, ChangeCode: "PC-2", Status: "approved"},
	}
	if err := db.Create(&changes).Error; err != nil {
		t.Fatal(err)
	}
	ids := []uint{1}
	r := t58CkTestRouter(db, nil, &ids)
	_, body := testutil.DoJSON(t, r, "GET", "/api/cockpit/panorama/project", nil, nil)
	water := body["data"].(map[string]any)["waterProjects"].(map[string]any)
	if water["approvedChanges"] != float64(1) || water["budgetWan"] != float64(100) {
		t.Fatalf("project change scope mismatch: %v", water)
	}
}
