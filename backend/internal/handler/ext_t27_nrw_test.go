package handler

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t27NrwTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "t27.db") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&SupDma{}, &SupDmaExt{}, &SupLeakOrder{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func t27TestRouter(db *gorm.DB, plantIDs []uint, path string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: 1}, Name: "测试组织", Type: "group", Path: path},
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	r.GET("/api/t27/supply/nrw-audit", (&H{DB: db}).t27NrwAudit)
	return r
}

func t27Response(t *testing.T, r *gin.Engine) (int, map[string]any) {
	return t27NRWAuditRequest(t, r, "/api/t27/supply/nrw-audit?date=2026-12-14", "")
}

func t27NRWAuditRequest(t *testing.T, r *gin.Engine, path, orgHeader string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	wreq := httptest.NewRequest("GET", path, nil)
	if orgHeader != "" {
		wreq.Header.Set("X-Org-ID", orgHeader)
	}
	r.ServeHTTP(w, wreq)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid response JSON: %v (%s)", err, w.Body.String())
	}
	return w.Code, body
}

func TestT27NrwBalanceAndOrgScope(t *testing.T) {
	db := t27NrwTestDB(t)
	visible := SupDma{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "DMA-V", Name: "可见 DMA",
		Legit: 18000, Leak: 85, Apparent: 0.02,
	}
	hidden := SupDma{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/3/20/"}, Code: "DMA-H", Name: "不可见 DMA",
		Legit: 22000, Leak: 110, Apparent: 0.025,
	}
	if err := db.Create(&visible).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&hidden).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupDmaExt{SupOrgRef: visible.SupOrgRef, DmaID: visible.ID, FreeAuthM3d: 120, FreeUnmeteredM3d: 80, ApparentMeterDiffMd: 100, ApparentEstimateMd: 60, NightLegitM3h: 18}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupLeakOrder{SupOrgRef: visible.SupOrgRef, Code: "LK-VISIBLE", DmaID: visible.ID, Status: "pending", Loss: 5}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupLeakOrder{SupOrgRef: hidden.SupOrgRef, Code: "LK-HIDDEN", DmaID: hidden.ID, Status: "pending", Loss: 10}).Error; err != nil {
		t.Fatal(err)
	}
	code, body := t27Response(t, t27TestRouter(db, []uint{1}, "/1/2/"))
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("unexpected response: status=%d body=%v", code, body)
	}
	data := body["data"].(map[string]any)
	if source, ok := data["source"].(map[string]any); !ok || source["balance"] == nil || source["type"] != "estimated_iwa_balance" {
		t.Fatalf("missing top-level source contract: %v", data["source"])
	}
	rows := data["dmas"].([]any)
	if len(rows) != 1 {
		t.Fatalf("organization scope should expose one DMA; got %d", len(rows))
	}
	row := rows[0].(map[string]any)
	if row["code"] != "DMA-V" || row["openLeakOrders"].(float64) != 1 {
		t.Fatalf("unexpected visible DMA or order scope: %v", row)
	}
	supply := row["registeredSupplyM3d"].(float64)
	components := row["legalBilledM3d"].(float64) + row["freePublicM3d"].(float64) + row["apparentLossM3d"].(float64) + row["freeUnmeteredM3d"].(float64) + row["physicalLossM3d"].(float64)
	if math.Abs(supply-components) > 0.11 || math.Abs(row["closureDiffM3d"].(float64)) > 0.1 {
		t.Fatalf("balance does not close: supply=%v components=%v gap=%v", supply, components, row["closureDiffM3d"])
	}
	if _, ok := row["source"].(map[string]any); !ok {
		t.Fatalf("missing source metadata: %v", row["source"])
	}
}

func TestT27NrwEmptyDBAndDeniedScope(t *testing.T) {
	t.Run("empty database", func(t *testing.T) {
		code, body := t27Response(t, t27TestRouter(t27NrwTestDB(t), []uint{1}, "/1/"))
		data := body["data"].(map[string]any)
		if code != 200 || body["code"].(float64) != 0 || len(data["dmas"].([]any)) != 0 {
			t.Fatalf("empty database should return an empty audit: status=%d body=%v", code, body)
		}
	})
	t.Run("missing scope", func(t *testing.T) {
		db := t27NrwTestDB(t)
		dma := SupDma{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "DMA-1", Name: "DMA", Legit: 1000, Leak: 2}
		if err := db.Create(&dma).Error; err != nil {
			t.Fatal(err)
		}
		code, body := t27Response(t, t27TestRouter(db, nil, "/1/"))
		rows := body["data"].(map[string]any)["dmas"].([]any)
		if code != 200 || len(rows) != 0 {
			t.Fatalf("missing plant scope must deny access: status=%d rows=%s", code, strings.TrimSpace(wrapJSON(rows)))
		}
	})
}

func TestT27NrwRejectsCrossOrganizationSelectors(t *testing.T) {
	db := t27NrwTestDB(t)
	dma := SupDma{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "FOREIGN", Name: "越权分区", Legit: 1000, Leak: 20}
	if err := db.Create(&dma).Error; err != nil {
		t.Fatal(err)
	}
	router := t27TestRouter(db, []uint{1}, "/1/2/")
	for _, tc := range []struct {
		name, path, header string
	}{{"dmaId", "/api/t27/supply/nrw-audit?dmaId=1", ""},
		{"plantId", "/api/t27/supply/nrw-audit?plantId=2", ""},
		{"orgId", "/api/t27/supply/nrw-audit?orgId=3", ""},
		{"X-Org-ID", "/api/t27/supply/nrw-audit", "3"}} {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := t27NRWAuditRequest(t, router, tc.path, tc.header)
			if code != 403 && code != 404 {
				t.Fatalf("cross-organization selector must be denied, got HTTP %d", code)
			}
		})
	}
}

func TestT27NrwEconomicPriorityAndReadOnly(t *testing.T) {
	db := t27NrwTestDB(t)
	for _, d := range []SupDma{
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "LOW", Legit: 10000, Leak: 4, Apparent: .02},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "HIGH", Legit: 10000, Leak: 80, Apparent: .02},
		{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/2/20/"}, Code: "DENIED-PLANT", Legit: 10000, Leak: 800},
	} {
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("PRAGMA query_only = ON").Error; err != nil {
		t.Fatal(err)
	}
	code, body := t27Response(t, t27TestRouter(db, []uint{1}, "/1/2/"))
	if code != 200 {
		t.Fatalf("read-only audit failed: %v", body)
	}
	data := body["data"].(map[string]any)
	queue := data["dispatchPriority"].([]any)
	if len(queue) != 2 || queue[0].(map[string]any)["code"] != "HIGH" || queue[1].(map[string]any)["code"] != "LOW" {
		t.Fatalf("unexpected economic priority: %v", queue)
	}
	for _, raw := range data["dmas"].([]any) {
		row := raw.(map[string]any)
		if math.Abs(row["dailyEconomicLossYuan"].(float64)-row["physicalLossM3d"].(float64)*t27WaterValueYuanM3) > .16 {
			t.Fatalf("economic loss does not match physical loss valuation: %v", row)
		}
		if row["physicalLossM3d"].(float64) > row["mnfPhysicalEstimateM3d"].(float64)+.1 {
			t.Fatalf("physical loss exceeds MNF estimate: %v", row)
		}
	}
}

func TestT27NrwMetricAndOrderIsolation(t *testing.T) {
	db := t27NrwTestDB(t)
	ref := SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}
	dma := SupDma{SupOrgRef: ref, Code: "VISIBLE", Legit: 1000, Leak: 10, Apparent: .02}
	if err := db.Create(&dma).Error; err != nil {
		t.Fatal(err)
	}
	foreign := SupOrgRef{PlantID: 1, OrgPath: "/1/3/10/"}
	if err := db.Create(&SupDmaExt{SupOrgRef: foreign, DmaID: dma.ID, FreeAuthM3d: 99999, NightLegitM3h: 99999}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupLeakOrder{SupOrgRef: foreign, Code: "FOREIGN", DmaID: dma.ID, Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	code, body := t27Response(t, t27TestRouter(db, []uint{1}, "/1/2/"))
	if code != 200 {
		t.Fatalf("audit failed: %v", body)
	}
	row := body["data"].(map[string]any)["dmas"].([]any)[0].(map[string]any)
	if row["openLeakOrders"].(float64) != 0 || row["freePublicM3d"].(float64) != 0 {
		t.Fatalf("foreign metrics or orders leaked into visible DMA: %v", row)
	}
	for _, path := range []string{"", "/1/2", "/1/%/"} {
		_, denied := t27Response(t, t27TestRouter(db, []uint{1}, path))
		if len(denied["data"].(map[string]any)["dmas"].([]any)) != 0 {
			t.Fatalf("malformed organization path must deny access: %q", path)
		}
	}
}

func wrapJSON(value any) string {
	b, _ := json.Marshal(value)
	return string(b)
}
