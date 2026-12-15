package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func t29fluHarness(t *testing.T) *t29b1TestHarness {
	t.Helper()
	db := t29b1TestDB(t)
	if err := db.AutoMigrate(&model.DrainZone{}, &DrFloodDeploy{}, &DrFloodEvent{}); err != nil {
		t.Fatal(err)
	}
	for table, row := range map[string]any{
		"dr_flood_grid_results_t29dr3":    &t29dr3GridRecord{},
		"dr_flood_launch_evidence_t29dr3": &t29dr3LaunchEvidence{},
		"dr_flood_checkins_t29dr3":        &t29dr3CheckIn{},
	} {
		if err := db.Table(table).AutoMigrate(row); err != nil {
			t.Fatal(err)
		}
	}
	th := t29b1NewHarness(t, db)
	a := th.router.Group("/api")
	a.Use(func(c *gin.Context) { c.Set("sw.scope", th.scope); c.Next() })
	th.h.t29dr3RegisterBizFlood(a)
	th.h.t29fluRegisterBizFlood(a)
	a.GET("/drainage/flood/launches", th.h.drFloodLaunches)
	a.POST("/drainage/flood/launches", t29dr3LegacyLaunchNotice)
	a.PATCH("/drainage/flood/launches/:batch", t29dr3LegacyLaunchNotice)
	return th
}

func t29fluScope(ids ...uint) *mw.Scope {
	return &mw.Scope{UserID: 3, Role: "plant_mgr", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: ids}
}

func t29fluGrid(t *testing.T, th *t29b1TestHarness, plantID uint) {
	t.Helper()
	zone := model.DrainZone{PlantID: plantID, Code: fmt.Sprintf("T29FLU-Z-%d", plantID), Name: "T29-FLU 网格片区"}
	if err := th.h.DB.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	cells, err := json.Marshal([]gin.H{{"zoneId": zone.ID, "lng": 120.62, "lat": 31.32, "depthCm": 20}})
	if err != nil {
		t.Fatal(err)
	}
	row := t29dr3GridRecord{PlantID: plantID, RunID: "t29flu-grid", RainMm: 50, Hours: 2,
		Source: "measured", AsOf: time.Now().Add(-time.Minute), ResolutionM: 120, Calibrated: true, CellsJSON: string(cells)}
	if err := th.h.DB.Table("dr_flood_grid_results_t29dr3").Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func t29fluRequire(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("got HTTP %d, want %d: %s", w.Code, want, w.Body.String())
	}
}

func t29fluDraft(t *testing.T, th *t29b1TestHarness, ids ...uint) string {
	t.Helper()
	w := th.do(http.MethodPost, "/api/biz/drainage/flood/launches", gin.H{
		"level": 4, "reason": strings.Repeat("防", 100), "gridRunId": "t29flu-grid", "rainMm": 50, "hours": 2,
	}, t29fluScope(ids...))
	t29fluRequire(t, w, 200)
	var body struct{ Data struct{ Batch string } }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Data.Batch == "" {
		t.Fatalf("invalid draft response: %s", w.Body.String())
	}
	return body.Data.Batch
}

func t29fluList(t *testing.T, th *t29b1TestHarness, path string, sc *mw.Scope) []map[string]any {
	t.Helper()
	w := th.do(http.MethodGet, path, nil, sc)
	t29fluRequire(t, w, 200)
	var body struct{ Data []map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

func TestT29fluLegacyAndNewShareEvidenceAndLifecycle(t *testing.T) {
	th := t29fluHarness(t)
	t29fluGrid(t, th, 1)
	batch := t29fluDraft(t, th, 1)
	oldPath := "/api/biz/safety/flood/launches/" + batch + "/status"
	newPath := "/api/biz/drainage/flood/launches/" + batch
	for _, step := range []struct {
		method, path, status string
		want                 int
	}{
		{http.MethodPost, oldPath, "closed", 409},
		{http.MethodPatch, newPath, "issued", 400},
		{http.MethodPost, oldPath, "confirmed", 200},
		{http.MethodPatch, newPath, "cancelled", 409},
		{http.MethodPatch, newPath, "closed", 200},
		{http.MethodPost, oldPath, "confirmed", 409},
	} {
		w := th.do(step.method, step.path, gin.H{"status": step.status}, t29fluScope(1))
		t29fluRequire(t, w, step.want)
		oldList := t29fluList(t, th, "/api/biz/safety/flood/launches", t29fluScope(1))
		newList := t29fluList(t, th, "/api/biz/drainage/flood/launches", t29fluScope(1))
		cockpitList := t29fluList(t, th, "/api/drainage/flood/launches", t29fluScope(1))
		if !reflect.DeepEqual(oldList, newList) || !reflect.DeepEqual(newList, cockpitList) {
			t.Fatal("compatibility and DR3 lists diverged")
		}
		if len(newList) != 1 || newList[0]["gridRunId"] != "t29flu-grid" || newList[0]["isDemo"] != false || len(newList[0]["evidence"].([]any)) != 1 {
			t.Fatalf("grid evidence missing: %+v", newList)
		}
	}
	var row DrFloodLaunch
	if err := th.h.DB.Where("batch = ?", batch).First(&row).Error; err != nil || row.Status != "closed" {
		t.Fatalf("shared launch table not updated: %+v %v", row, err)
	}
	var count int64
	th.h.DB.Table("dr_flood_launch_evidence_t29dr3").Where("batch = ?", batch).Count(&count)
	if count != 1 {
		t.Fatalf("expected one DR3 evidence row, got %d", count)
	}
}

func TestT29fluPlantIsolationAndQueryNarrowing(t *testing.T) {
	th := t29fluHarness(t)
	t29fluGrid(t, th, 1)
	t29fluGrid(t, th, 2)
	batch := t29fluDraft(t, th, 1, 2)
	for _, prefix := range []string{"/api/biz/safety", "/api/biz/drainage", "/api/drainage"} {
		path := prefix + "/flood/launches"
		list := t29fluList(t, th, path, t29fluScope(1))
		if len(list) != 1 || list[0]["plants"] != float64(1) {
			t.Fatalf("launch scope leaked: %+v", list)
		}
		evidence := list[0]["evidence"].([]any)
		if len(evidence) != 1 || evidence[0].(map[string]any)["plantId"] != float64(1) {
			t.Fatalf("evidence scope leaked: %+v", evidence)
		}
		if foreign := t29fluList(t, th, path+"?plantId=2", t29fluScope(1)); len(foreign) != 0 {
			t.Fatalf("foreign query escaped scope: %+v", foreign)
		}
	}
	w := th.do(http.MethodPost, "/api/biz/safety/flood/launches/"+batch+"/status", gin.H{"status": "cancelled"}, t29fluScope(1))
	t29fluRequire(t, w, 200)
	var rows []DrFloodLaunch
	th.h.DB.Where("batch = ?", batch).Order("plant_id").Find(&rows)
	if len(rows) != 2 || rows[0].Status != "cancelled" || rows[1].Status != "draft" {
		t.Fatalf("cross-plant state mutation: %+v", rows)
	}
	w = th.do(http.MethodPatch, "/api/biz/drainage/flood/launches/"+batch, gin.H{"status": "closed"}, t29fluScope())
	t29fluRequire(t, w, 404)
	w = th.do(http.MethodPost, "/api/biz/drainage/flood/launches?plantId=2", gin.H{"level": 4, "reason": "越权", "rainMm": 50, "hours": 2}, t29fluScope(1))
	t29fluRequire(t, w, 403)
	w = th.do(http.MethodGet, "/api/biz/drainage/flood/grid-result?rainMm=50&hours=2&plantId=2", nil, t29fluScope(1))
	t29fluRequire(t, w, 200)
	if !strings.Contains(w.Body.String(), "\"source\":\"missing\"") || strings.Contains(w.Body.String(), "t29flu-grid") {
		t.Fatal("foreign grid leaked")
	}
}

func TestT29fluLegacyCannotConfirmMissingOrExpiredGrid(t *testing.T) {
	th := t29fluHarness(t)
	legacy := DrFloodLaunch{Batch: "t29flu-legacy", PlantID: 1, Level: 4, Status: "draft"}
	if err := th.h.DB.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	w := th.do(http.MethodPost, "/api/biz/safety/flood/launches/t29flu-legacy/status", gin.H{"status": "confirmed"}, t29fluScope(1))
	t29fluRequire(t, w, 409)
	t29fluGrid(t, th, 1)
	batch := t29fluDraft(t, th, 1)
	if err := th.h.DB.Table("dr_flood_grid_results_t29dr3").Where("plant_id = ?", 1).Update("as_of", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	w = th.do(http.MethodPost, "/api/biz/safety/flood/launches/"+batch+"/status", gin.H{"status": "confirmed"}, t29fluScope(1))
	t29fluRequire(t, w, 409)
	for _, method := range []string{http.MethodPost, http.MethodPatch} {
		path := "/api/drainage/flood/launches"
		if method == http.MethodPatch {
			path += "/" + batch
		}
		w = th.do(method, path, gin.H{"status": "confirmed"}, t29fluScope(1))
		t29fluRequire(t, w, 410)
		if !strings.Contains(w.Body.String(), "/api/biz/drainage/flood/launches") {
			t.Fatal("migration target missing")
		}
	}
}

func TestT29fluUnifiedPermissionsAndCheckIn(t *testing.T) {
	th := t29fluHarness(t)
	t29fluGrid(t, th, 1)
	deploy := DrFloodDeploy{PlantID: 1, WaterlogPointID: 11, AssignedQty: 3}
	event := DrFloodEvent{PlantID: 1, WaterlogPointID: 11, Code: "t29flu-event", Status: "pumping"}
	for _, row := range []any{&deploy, &event} {
		if err := th.h.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/api/biz/drainage/flood/deploys/%d/check-in", deploy.ID)
	body := gin.H{"eventId": event.ID, "qty": 2, "lng": 120.62, "lat": 31.32}
	op := t29fluScope(1)
	op.Role, op.UserID = "operator", 5
	for _, request := range []struct {
		method, path string
		body         gin.H
	}{
		{http.MethodPost, "/api/biz/drainage/flood/launches", gin.H{"level": 4, "reason": "申请", "rainMm": 50, "hours": 2}},
		{http.MethodPatch, "/api/biz/drainage/flood/launches/unknown", gin.H{"status": "cancelled"}},
		{http.MethodPost, "/api/biz/safety/flood/launches/unknown/status", gin.H{"status": "cancelled"}},
		{http.MethodPost, path, body},
	} {
		t29fluRequire(t, th.do(request.method, request.path, request.body, op), 403)
	}
	t29fluRequire(t, th.do(http.MethodPost, path, body, t29fluScope(2)), 404)
	t29fluRequire(t, th.do(http.MethodPost, path, body, t29fluScope(1)), 200)
	var check t29dr3CheckIn
	if err := th.h.DB.Table("dr_flood_checkins_t29dr3").First(&check).Error; err != nil || check.PlantID != 1 || check.EventID != event.ID || check.DeployID != deploy.ID || !check.IsDemo || check.Lng == nil || check.Source != "measured" {
		t.Fatalf("wrong check-in evidence: %+v %v", check, err)
	}
	w := th.do(http.MethodGet, "/api/biz/drainage/flood/grid-result?rainMm=50&hours=2&gridRunId=t29flu-grid", nil, t29fluScope(1))
	t29fluRequire(t, w, 200)
	if !strings.Contains(w.Body.String(), "\"canTriggerRealPlan\":true") {
		t.Fatal("valid grid should be actionable")
	}
	w = th.do(http.MethodGet, "/api/biz/drainage/flood/grid-result?rainMm=NaN&hours=2", nil, t29fluScope(1))
	t29fluRequire(t, w, 400)
}
