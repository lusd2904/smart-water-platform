package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func t29dr3TestContext(method, path, body string, ids []uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Set("sw.scope", &mw.Scope{UserID: 1, PlantIDs: ids})
	return c, writer
}

func TestT29DR3EstimatedGridMetadata(t *testing.T) {
	asOf := time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC)
	grid := t29dr3EstimatedDemoGridResult(asOf, []gin.H{{"zoneId": 1}}, []gin.H{{"depthCm": 12.0}})
	encoded, err := json.Marshal(grid)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Source            string     `json:"source"`
		IsDemo            bool       `json:"isDemo"`
		AsOf              *time.Time `json:"asOf"`
		ResolutionM       *float64   `json:"resolutionM"`
		Degraded          bool       `json:"degraded"`
		DegradationReason string     `json:"degradationReason"`
		Cells             []gin.H    `json:"cells"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got.Source != "estimated" || !got.IsDemo || got.AsOf == nil || !got.AsOf.Equal(asOf) {
		t.Fatalf("demo grid source metadata mismatch: %+v", got)
	}
	if got.ResolutionM == nil || *got.ResolutionM != 120 || !got.Degraded || got.DegradationReason == "" {
		t.Fatalf("demo grid degradation metadata mismatch: %+v", got)
	}
	if len(got.Cells) != 1 {
		t.Fatalf("grid cells should remain available for display, got %d", len(got.Cells))
	}
}

func TestT29DR3MissingGridHasNoResolutionOrTimestamp(t *testing.T) {
	grid := t29dr3MissingGridResult()
	if grid.Source != "missing" || grid.IsDemo || !grid.Degraded || grid.AsOf != nil || grid.ResolutionM != nil {
		t.Fatalf("missing grid must stay explicit and unmeasured: %+v", grid)
	}
}

func TestT29DR3InundationLabelsRuleFallback(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	c, writer := t29dr3TestContext(http.MethodGet, "/api/drainage/flood/inundation?rain=50&hours=2", "", []uint{plantID})
	h.drFloodInundation(c)
	var body struct {
		Code int `json:"code"`
		Data struct {
			GridResult t29dr3GridResult `json:"gridResult"`
			Cells      []gin.H          `json:"cells"`
		} `json:"data"`
	}
	if err := json.Unmarshal(writer.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if writer.Code != http.StatusOK || body.Code != 0 || body.Data.GridResult.Source != "estimated" ||
		!body.Data.GridResult.IsDemo || !body.Data.GridResult.Degraded || len(body.Data.Cells) == 0 {
		t.Fatalf("rule fallback must remain visible and explicitly degraded: status=%d body=%+v", writer.Code, body)
	}
}

func TestT29DR3ReadGridValidatesMeasuredRun(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var zone model.DrainZone
	if err := h.DB.Where("plant_id = ?", plantID).Order("id").First(&zone).Error; err != nil {
		t.Fatal(err)
	}
	cells, err := json.Marshal([]map[string]any{{"zoneId": zone.ID, "lng": 120.62, "lat": 31.32, "depthCm": 20.0}})
	if err != nil {
		t.Fatal(err)
	}
	row := t29dr3GridRecord{PlantID: plantID, RunID: "run-t29dr3", RainMm: 50, Hours: 2,
		Source: "measured", AsOf: time.Now().Add(-time.Minute), ResolutionM: 120, Calibrated: true, CellsJSON: string(cells)}
	if err := h.DB.Table("dr_flood_grid_results_t29dr3").Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	got := h.t29dr3ReadGrid([]uint{plantID}, 50, 2, row.RunID)
	if !got.CanTriggerRealPlan || got.Source != "measured" || got.IsDemo || got.Degraded || got.ResolutionM == nil || *got.ResolutionM != 120 || len(got.Cells) != 1 {
		t.Fatalf("valid fresh calibrated run should be actionable: %+v", got)
	}
}

func TestT29DR3LatestWaterlogUsesOnlyFreshMqtt(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	if err := h.DB.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code VARCHAR(128), value DOUBLE NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source VARCHAR(16))").Error; err != nil {
		t.Fatal(err)
	}
	type expected struct {
		pointID uint
		depth   float64
		source  string
		quality int
		age     time.Duration
	}
	rows := []expected{}
	for i, item := range []struct {
		name   string
		depth  float64
		source string
		q      int
		age    time.Duration
	}{
		{"mqtt fresh", 18, "mqtt", 0, time.Minute}, {"mqtt stale", 22, "mqtt", 0, 16 * time.Minute},
		{"seed", 31, "seed", 0, time.Minute}, {"bad quality", 45, "mqtt", 2, time.Minute},
	} {
		point := DrWaterlogPoint{PlantID: plantID, Code: fmt.Sprintf("YL-T29DR3-%d", i), Name: item.name}
		if err := h.DB.Create(&point).Error; err != nil {
			t.Fatal(err)
		}
		mp := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", point.ID, "d"), Name: item.name, Kind: "iot", Target: "waterlog", TargetID: point.ID, Unit: "cm"}
		if err := h.DB.Create(&mp).Error; err != nil {
			t.Fatal(err)
		}
		rows = append(rows, expected{pointID: mp.ID, depth: item.depth, source: item.source, quality: item.q, age: item.age})
	}
	now := time.Now()
	for _, row := range rows {
		var point model.MonitorPoint
		if err := h.DB.Where("id = ?", row.pointID).First(&point).Error; err != nil {
			t.Fatal(err)
		}
		if err := h.DB.Exec("INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			row.pointID, plantID, point.Code, row.depth, row.quality, now.Add(-row.age), now.Add(-row.age), row.source).Error; err != nil {
			t.Fatal(err)
		}
	}
	var points []DrWaterlogPoint
	if err := h.DB.Where("plant_id = ? AND code LIKE ?", plantID, "YL-T29DR3-%").Find(&points).Error; err != nil {
		t.Fatal(err)
	}
	ids := make([]uint, 0, len(points))
	for _, point := range points {
		ids = append(ids, point.ID)
	}
	got := h.drWaterlogIotLatest(ids)
	if len(got) != 1 {
		t.Fatalf("only a fresh q=0 MQTT row should be present, got %+v", got)
	}
	var validPoint DrWaterlogPoint
	if err := h.DB.Where("plant_id = ? AND code = ?", plantID, "YL-T29DR3-0").First(&validPoint).Error; err != nil {
		t.Fatal(err)
	}
	if got[validPoint.ID].Depth != rows[0].depth {
		t.Fatalf("fresh MQTT depth should be %v, got %+v", rows[0].depth, got)
	}
}

func TestT29DR3BizPlanRequiresCalibratedGrid(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var before int64
	if err := h.DB.Model(&DrFloodLaunch{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	c, writer := t29dr3TestContext(http.MethodPost, "/api/biz/drainage/flood/launches", `{"level":4,"reason":"演示降雨建议","rainMm":50,"hours":2}`, []uint{plantID})
	h.t29dr3BizFloodLaunch(c)
	if writer.Code != http.StatusConflict {
		t.Fatalf("missing calibrated grid must block a real launch, got %d %s", writer.Code, writer.Body.String())
	}
	var after int64
	if err := h.DB.Model(&DrFloodLaunch{}).Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("blocked suggestion created a launch record: before=%d after=%d", before, after)
	}
}

func TestT29DR3LegacyLaunchWriteReturnsBizPath(t *testing.T) {
	c, writer := t29dr3TestContext(http.MethodPatch, "/api/drainage/flood/launches/YA", `{"status":"confirmed"}`, []uint{1})
	t29dr3LegacyLaunchNotice(c)
	if writer.Code != http.StatusGone || !strings.Contains(writer.Body.String(), "/api/biz/drainage/flood/launches") {
		t.Fatalf("legacy write route must provide the business path, got %d %s", writer.Code, writer.Body.String())
	}
}

func TestT29DR3CheckInStoresLocationAsEvent(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var deploy DrFloodDeploy
	if err := h.DB.Where("plant_id = ? AND assigned_qty > 0", plantID).Order("id").First(&deploy).Error; err != nil {
		t.Fatal(err)
	}
	var event DrFloodEvent
	if err := h.DB.Where("plant_id = ? AND waterlog_point_id = ? AND status != ?", plantID, deploy.WaterlogPointID, "drained").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	originalLng, originalLat := deploy.Lng, deploy.Lat
	body := fmt.Sprintf(`{"eventId":%d,"qty":1,"lng":120.62,"lat":31.32}`, event.ID)
	c, writer := t29dr3TestContext(http.MethodPost, "/api/biz/drainage/flood/deploys/1/check-in", body, []uint{plantID})
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(deploy.ID)}}
	h.t29dr3FloodCheckIn(c)
	if writer.Code != http.StatusOK {
		t.Fatalf("check-in event should be recorded, got %d %s", writer.Code, writer.Body.String())
	}
	var after DrFloodDeploy
	if err := h.DB.First(&after, deploy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Lng != originalLng || after.Lat != originalLat {
		t.Fatalf("team coordinates must live on the check-in event, deployment row changed: before=(%v,%v) after=(%v,%v)", originalLng, originalLat, after.Lng, after.Lat)
	}
	var checkIn t29dr3CheckIn
	if err := h.DB.Table("dr_flood_checkins_t29dr3").Where("deploy_id = ?", deploy.ID).First(&checkIn).Error; err != nil {
		t.Fatal(err)
	}
	if checkIn.EventID != event.ID || checkIn.Source != "measured" || !checkIn.IsDemo || checkIn.Lng == nil || *checkIn.Lng != 120.62 {
		t.Fatalf("check-in event should carry the reported location and event link: %+v", checkIn)
	}
}

func t29dr3TestJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func t29dr3TestGrid(t *testing.T, h *H, plantID uint, runID string) t29dr3GridRecord {
	t.Helper()
	var zone model.DrainZone
	if err := h.DB.Where("plant_id = ?", plantID).First(&zone).Error; err != nil {
		t.Fatal(err)
	}
	row := t29dr3GridRecord{PlantID: plantID, RunID: runID, RainMm: 50, Hours: 2, Source: "measured", AsOf: time.Now().Add(-time.Minute), ResolutionM: 120, Calibrated: true,
		CellsJSON: t29dr3TestJSON(t, []gin.H{{"zoneId": zone.ID, "lng": zone.Lng, "lat": zone.Lat, "depthCm": 28.0, "foreignLabel": "must not leak"}})}
	if err := h.DB.Table("dr_flood_grid_results_t29dr3").Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func t29dr3TestCall(t *testing.T, handler gin.HandlerFunc, method, path string, input any, ids []uint, buttons ...string) *httptest.ResponseRecorder {
	t.Helper()
	body := ""
	if input != nil {
		body = t29dr3TestJSON(t, input)
	}
	c, writer := t29dr3TestContext(method, path, body, ids)
	btns := map[string]bool{}
	for _, button := range buttons {
		btns[button] = true
	}
	c.Set(bizCtxKey, &bizCtx{sc: mw.Get(c), menus: map[string]bool{"safety": true}, btns: btns})
	// Direct handler tests preserve the same path parameters as the registered routes.
	parts := strings.Split(strings.Split(path, "?")[0], "/")
	if len(parts) > 0 {
		c.Params = gin.Params{{Key: "batch", Value: parts[len(parts)-1]}}
	}
	if strings.HasSuffix(path, "/check-in") {
		c.Params = gin.Params{{Key: "id", Value: parts[len(parts)-2]}}
	}
	handler(c)
	return writer
}

func t29dr3TestData(t *testing.T, writer *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct{ Data map[string]any }
	if err := json.Unmarshal(writer.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

func TestT29DR3GridRejectsUntrustedRuns(t *testing.T) {
	h, plantID, otherID := dr2bTestDB(t)
	good := t29dr3TestGrid(t, h, plantID, "grid-validation")
	tests := []struct {
		name    string
		change  func(*t29dr3GridRecord)
		missing bool
	}{
		{"estimated", func(r *t29dr3GridRecord) { r.Source = "estimated" }, false},
		{"seed", func(r *t29dr3GridRecord) { r.Source = "seed" }, false},
		{"unknown source", func(r *t29dr3GridRecord) { r.Source = "mqtt" }, true},
		{"demo", func(r *t29dr3GridRecord) { r.IsDemo = true }, false},
		{"degraded", func(r *t29dr3GridRecord) { r.Degraded = true }, false},
		{"uncalibrated", func(r *t29dr3GridRecord) { r.Calibrated = false }, false},
		{"stale", func(r *t29dr3GridRecord) { r.AsOf = time.Now().Add(-16 * time.Minute) }, false},
		{"future", func(r *t29dr3GridRecord) { r.AsOf = time.Now().Add(time.Minute) }, false},
		{"no resolution", func(r *t29dr3GridRecord) { r.ResolutionM = 0 }, true},
		{"scenario mismatch", func(r *t29dr3GridRecord) { r.Hours = 3 }, true},
		{"bad cells", func(r *t29dr3GridRecord) { r.CellsJSON = "invalid" }, true},
		{"empty cells", func(r *t29dr3GridRecord) { r.CellsJSON = "[]" }, true},
		{"negative depth", func(r *t29dr3GridRecord) { r.CellsJSON = strings.Replace(good.CellsJSON, ":28", ":-1", 1) }, true},
		{"invalid coordinate", func(r *t29dr3GridRecord) { r.CellsJSON = strings.Replace(good.CellsJSON, ":120.62", ":181", 1) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := good
			tt.change(&row)
			if err := h.DB.Table("dr_flood_grid_results_t29dr3").Save(&row).Error; err != nil {
				t.Fatal(err)
			}
			got := h.t29dr3ReadGrid([]uint{plantID}, 50, 2, row.RunID)
			if got.CanTriggerRealPlan || !got.Degraded || (tt.missing && got.Source != "missing") {
				t.Fatalf("unsafe grid accepted: %+v", got)
			}
		})
	}
	if err := h.DB.Table("dr_flood_grid_results_t29dr3").Save(&good).Error; err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]uint{nil, {otherID}, {plantID, otherID}} {
		if got := h.t29dr3ReadGrid(ids, 50, 2, good.RunID); got.Source != "missing" || got.CanTriggerRealPlan {
			t.Fatalf("incomplete or foreign scope accepted: %+v", got)
		}
	}
	got := h.t29dr3ReadGrid([]uint{plantID}, 50, 2, good.RunID)
	if _, leaked := got.Cells[0]["foreignLabel"]; leaked {
		t.Fatal("adapter extra fields leaked")
	}
	var foreignZone model.DrainZone
	if err := h.DB.Where("plant_id = ?", otherID).First(&foreignZone).Error; err != nil {
		t.Fatal(err)
	}
	good.CellsJSON = t29dr3TestJSON(t, []gin.H{{"zoneId": foreignZone.ID, "lng": 120.62, "lat": 31.32, "depthCm": 20}})
	if err := h.DB.Table("dr_flood_grid_results_t29dr3").Save(&good).Error; err != nil {
		t.Fatal(err)
	}
	if got := h.t29dr3ReadGrid([]uint{plantID}, 50, 2, good.RunID); got.Source != "missing" {
		t.Fatal("foreign zone escaped scope")
	}
	if err := h.DB.Migrator().DropTable("dr_flood_grid_results_t29dr3"); err != nil {
		t.Fatal(err)
	}
	if got := h.t29dr3ReadGrid([]uint{plantID}, 50, 2, ""); got.Source != "missing" {
		t.Fatal("missing table must degrade")
	}
}

func TestT29DR3BizPlanStateAndScope(t *testing.T) {
	h, plantID, otherID := dr2bTestDB(t)
	t29dr3TestGrid(t, h, plantID, "state-run")
	t29dr3TestGrid(t, h, otherID, "state-run")
	create := gin.H{"level": 4, "reason": "有效网格启动申请", "rainMm": 50, "hours": 2, "gridRunId": "state-run"}
	w := t29dr3TestCall(t, h.t29dr3BizFloodLaunch, http.MethodPost, "/api/biz/drainage/flood/launches", create, []uint{plantID, otherID})
	if w.Code != http.StatusOK {
		t.Fatalf("draft failed: %d %s", w.Code, w.Body.String())
	}
	batch := t29dr3TestData(t, w)["batch"].(string)
	path := "/api/biz/drainage/flood/launches/" + batch
	steps := []struct {
		status string
		ids    []uint
		button string
		want   int
	}{
		{"closed", []uint{plantID}, "safety.hazard.accept", 409},
		{"confirmed", []uint{plantID}, "safety.hazard.handle", 403},
		{"confirmed", nil, "safety.hazard.accept", 404},
		{"confirmed", []uint{plantID}, "safety.hazard.accept", 200},
		{"cancelled", []uint{plantID}, "safety.hazard.handle", 409},
		{"cancelled", []uint{otherID}, "safety.hazard.handle", 200},
		{"confirmed", []uint{otherID}, "safety.hazard.accept", 409},
		{"closed", []uint{plantID}, "safety.hazard.accept", 200},
		{"closed", []uint{plantID}, "safety.hazard.accept", 409},
	}
	for _, step := range steps {
		w = t29dr3TestCall(t, h.t29dr3BizFloodLaunchUpdate, http.MethodPatch, path, gin.H{"status": step.status}, step.ids, step.button)
		if w.Code != step.want {
			t.Fatalf("%s ids=%v: got=%d want=%d body=%s", step.status, step.ids, w.Code, step.want, w.Body.String())
		}
	}
	var rows []DrFloodLaunch
	if err := h.DB.Where("batch = ?", batch).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		want := "closed"
		if row.PlantID == otherID {
			want = "cancelled"
		}
		if row.Status != want {
			t.Fatalf("cross-plant state update: %+v", rows)
		}
	}
	w = t29dr3TestCall(t, h.t29dr3BizFloodLaunch, http.MethodPost, "/api/biz/drainage/flood/launches?plantId="+fmt.Sprint(otherID), create, []uint{plantID})
	if w.Code != 403 {
		t.Fatalf("foreign query scope allowed: %d", w.Code)
	}
	w = t29dr3TestCall(t, h.t29dr3BizFloodLaunches, http.MethodGet, "/api/biz/drainage/flood/launches?plantId="+fmt.Sprint(otherID), nil, []uint{plantID})
	var listed struct{ Data []gin.H }
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data) != 0 {
		t.Fatalf("foreign launch list leaked: %+v", listed)
	}
	// A new draft must recheck the evidence at confirmation time.
	w = t29dr3TestCall(t, h.t29dr3BizFloodLaunch, http.MethodPost, "/api/biz/drainage/flood/launches", create, []uint{plantID})
	second := t29dr3TestData(t, w)["batch"].(string)
	if err := h.DB.Table("dr_flood_grid_results_t29dr3").Where("plant_id = ?", plantID).Update("as_of", time.Now().Add(-16*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	w = t29dr3TestCall(t, h.t29dr3BizFloodLaunchUpdate, http.MethodPatch, "/api/biz/drainage/flood/launches/"+second, gin.H{"status": "confirmed"}, []uint{plantID}, "safety.hazard.accept")
	if w.Code != 409 {
		t.Fatalf("expired confirmation accepted: %d", w.Code)
	}
	legacy := DrFloodLaunch{PlantID: plantID, Batch: "legacy-draft", Status: "draft", Level: 4}
	if err := h.DB.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	w = t29dr3TestCall(t, h.t29dr3BizFloodLaunchUpdate, http.MethodPatch, "/api/biz/drainage/flood/launches/legacy-draft", gin.H{"status": "confirmed"}, []uint{plantID}, "safety.hazard.accept")
	if w.Code != 409 {
		t.Fatalf("seed confirmation accepted: %d", w.Code)
	}
}

func TestT29DR3BizRoutesEnforceLegalPermissions(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	if err := h.DB.AutoMigrate(&BizRolePerm{}, &BizAuditLog{}); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "operator", PlantIDs: []uint{plantID}})
	})
	h.t29dr3RegisterBizFlood(router.Group("/api"))
	for _, request := range []struct {
		method, path string
		body         gin.H
	}{
		{http.MethodPost, "/api/biz/drainage/flood/launches", gin.H{"level": 4, "reason": "申请", "rainMm": 50, "hours": 2}},
		{http.MethodPatch, "/api/biz/drainage/flood/launches/unknown", gin.H{"status": "confirmed"}},
		{http.MethodPost, "/api/biz/drainage/flood/deploys/1/check-in", gin.H{"eventId": 1, "qty": 1}},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(request.method, request.path, strings.NewReader(t29dr3TestJSON(t, request.body)))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		// Operator has handle but lacks accept; a missing calibrated grid blocks drafts.
		if request.method == http.MethodPatch && w.Code != 403 {
			t.Fatalf("confirmation lacks acceptance guard: %d %s", w.Code, w.Body.String())
		}
		if request.method == http.MethodPost && strings.HasSuffix(request.path, "/launches") && w.Code != 409 {
			t.Fatalf("legal handle code should pass permission guard: %d %s", w.Code, w.Body.String())
		}
	}
}

func TestT29DR3CheckInValidationAndPlantScope(t *testing.T) {
	h, plantID, otherID := dr2bTestDB(t)
	var point DrWaterlogPoint
	if err := h.DB.Where("plant_id = ?", plantID).First(&point).Error; err != nil {
		t.Fatal(err)
	}
	deploy := DrFloodDeploy{PlantID: plantID, WaterlogPointID: point.ID, AssignedQty: 5, Lng: 120.5, Lat: 31.2}
	event := DrFloodEvent{PlantID: plantID, WaterlogPointID: point.ID, Code: "T29DR3-EVENT", Status: "dispatched"}
	foreign := DrFloodEvent{PlantID: otherID, Code: "T29DR3-FOREIGN", Status: "pumping"}
	for _, row := range []any{&deploy, &event, &foreign} {
		if err := h.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/api/biz/drainage/flood/deploys/%d/check-in", deploy.ID)
	tests := []struct {
		name string
		body gin.H
		ids  []uint
		want int
	}{
		{"missing coordinate", gin.H{"eventId": event.ID, "qty": 1, "lng": 120.62}, []uint{plantID}, 400},
		{"longitude", gin.H{"eventId": event.ID, "qty": 1, "lng": 181, "lat": 31.3}, []uint{plantID}, 400},
		{"latitude", gin.H{"eventId": event.ID, "qty": 1, "lng": 120.6, "lat": 91}, []uint{plantID}, 400},
		{"zero qty", gin.H{"eventId": event.ID, "qty": 0}, []uint{plantID}, 400},
		{"excess qty", gin.H{"eventId": event.ID, "qty": 6}, []uint{plantID}, 409},
		{"foreign deploy", gin.H{"eventId": event.ID, "qty": 1}, []uint{otherID}, 404},
		{"foreign event", gin.H{"eventId": foreign.ID, "qty": 1}, []uint{plantID}, 404},
		{"no scope", gin.H{"eventId": event.ID, "qty": 1}, nil, 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := t29dr3TestCall(t, h.t29dr3FloodCheckIn, http.MethodPost, path, tt.body, tt.ids)
			if w.Code != tt.want {
				t.Fatalf("want=%d got=%d %s", tt.want, w.Code, w.Body.String())
			}
		})
	}
	var count int64
	h.DB.Table("dr_flood_checkins_t29dr3").Count(&count)
	if count != 0 {
		t.Fatalf("rejected check-in persisted: %d", count)
	}
	w := t29dr3TestCall(t, h.t29dr3FloodCheckIn, http.MethodPost, path, gin.H{"eventId": event.ID, "qty": 1}, []uint{plantID})
	if w.Code != 200 {
		t.Fatalf("coordinate-free attendance failed: %d %s", w.Code, w.Body.String())
	}
	data := t29dr3TestData(t, w)
	if data["lng"] != nil || data["lat"] != nil || data["source"] != "missing" || data["isDemo"] != true {
		t.Fatalf("missing coordinates fabricated: %+v", data)
	}
	if err := h.DB.Model(&event).Update("status", "drained").Error; err != nil {
		t.Fatal(err)
	}
	w = t29dr3TestCall(t, h.t29dr3FloodCheckIn, http.MethodPost, path, gin.H{"eventId": event.ID, "qty": 1}, []uint{plantID})
	if w.Code != 409 {
		t.Fatalf("closed event accepts attendance: %d", w.Code)
	}
}

func TestT29DR3LatestRejectsBadProvenanceAndExtendsCycle(t *testing.T) {
	h, plantID, otherID := dr2bTestDB(t)
	var point DrWaterlogPoint
	if err := h.DB.Where("plant_id = ?", plantID).First(&point).Error; err != nil {
		t.Fatal(err)
	}
	monitor := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", point.ID, "d"), Kind: "iot", Target: "waterlog", TargetID: point.ID, Unit: "cm"}
	if err := h.DB.Create(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	create := "CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code VARCHAR(128), value DOUBLE NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source VARCHAR(16))"
	if err := h.DB.Exec(create).Error; err != nil {
		t.Fatal(err)
	}
	type sample struct {
		plant  uint
		code   string
		value  any
		q      int
		source string
		at     time.Time
	}
	good := sample{plantID, monitor.Code, 18.0, 0, "mqtt", time.Now().Add(-time.Minute)}
	bad := []sample{
		{otherID, monitor.Code, 18.0, 0, "mqtt", good.at}, {plantID, "foreign-code", 18.0, 0, "mqtt", good.at},
		{plantID, monitor.Code, nil, 0, "mqtt", good.at}, {plantID, monitor.Code, -1.0, 0, "mqtt", good.at},
		{plantID, monitor.Code, math.Inf(1), 0, "mqtt", good.at}, {plantID, monitor.Code, 18.0, 0, "demo_feed", good.at},
		{plantID, monitor.Code, 18.0, 0, "simulated", good.at}, {plantID, monitor.Code, 18.0, 0, "mqtt", time.Now().Add(time.Minute)},
		{plantID, monitor.Code, 18.0, 0, "mqtt", time.Now().Add(-16 * time.Minute)},
	}
	for _, q := range []int{2, 3, 4, 6} {
		row := good
		row.q = q
		bad = append(bad, row)
	}
	for i, row := range append(bad, good) {
		if err := h.DB.Exec("INSERT OR REPLACE INTO iot_point_latest (point_id,plant_id,point_code,value,q,recv_ts,source) VALUES (?,?,?,?,?,?,?)", monitor.ID, row.plant, row.code, row.value, row.q, row.at, row.source).Error; err != nil {
			t.Fatal(err)
		}
		got := h.drWaterlogIotLatest([]uint{point.ID})
		if (len(got) == 1) != (i == len(bad)) {
			t.Fatalf("sample %d accepted=%v", i, got)
		}
	}
	for _, sql := range []string{
		"CREATE TABLE iot_bind (target_id INTEGER,target_code TEXT,iot_code TEXT,product_key TEXT,prop_code TEXT,target TEXT)",
		"CREATE TABLE iot_device (iot_code TEXT,plant_id INTEGER,product_key TEXT)",
		"CREATE TABLE iot_property (product_key TEXT,code TEXT,sample_sec INTEGER)",
	} {
		if err := h.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DB.Exec("INSERT INTO iot_bind VALUES (?,?,?,?,?,?)", monitor.ID, monitor.Code, "cycle-device", "cycle-product", "depth", "monitor").Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("INSERT INTO iot_device VALUES (?,?,?)", "cycle-device", plantID, "cycle-product").Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("INSERT INTO iot_property VALUES (?,?,?)", "cycle-product", "depth", 600).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("UPDATE iot_point_latest SET recv_ts = ?", time.Now().Add(-20*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if len(h.drWaterlogIotLatest([]uint{point.ID})) != 1 {
		t.Fatal("three-cycle freshness window not applied")
	}
	if err := h.DB.Exec("UPDATE iot_point_latest SET recv_ts = ?", time.Now().Add(-31*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if len(h.drWaterlogIotLatest([]uint{point.ID})) != 0 {
		t.Fatal("expired extended cycle accepted")
	}
	if err := h.DB.Migrator().DropTable("iot_point_latest"); err != nil {
		t.Fatal(err)
	}
	if len(h.drWaterlogIotLatest([]uint{point.ID})) != 0 {
		t.Fatal("missing latest table did not degrade")
	}
}

func TestT29DR3SnapshotDoesNotPromoteHistoryOrInventCoordinates(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var point DrWaterlogPoint
	if err := h.DB.Where("plant_id = ?", plantID).First(&point).Error; err != nil {
		t.Fatal(err)
	}
	monitor := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", point.ID, "d"), Kind: "iot", Target: "waterlog", TargetID: point.ID, Unit: "cm"}
	if err := h.DB.Create(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&model.MonitorReading{PointID: monitor.ID, TS: time.Now(), Value: 88}).Error; err != nil {
		t.Fatal(err)
	}
	snaps, _ := h.drWaterlogSnapshot([]uint{plantID})
	if len(snaps) != 1 || snaps[0].Source == drFloodSourceIoT || !snaps[0].IsDemo || snaps[0].DepthCm == 88 {
		t.Fatalf("unproven history promoted: %+v", snaps)
	}
	w := t29dr3TestCall(t, h.drFloodWaterlog, http.MethodGet, "/api/drainage/flood/waterlog", nil, []uint{plantID})
	data := t29dr3TestData(t, w)
	summary := data["summary"].(map[string]any)
	assessment := summary["assessment"].(map[string]any)
	if data["source"] != "seed" || data["isDemo"] != true || summary["policyDoneRate"] != nil || assessment["red"] != nil || assessment["source"] != "missing" {
		t.Fatalf("demo enters real assessment: %+v", data)
	}
	if err := h.DB.Where("point_id = ?", point.ID).Delete(&DrWaterlogReading{}).Error; err != nil {
		t.Fatal(err)
	}
	snaps, _ = h.drWaterlogSnapshot([]uint{plantID})
	if snaps[0].Observation["depthCm"] != nil || snaps[0].MeasurementSource != "missing" {
		t.Fatalf("missing depth fabricated: %+v", snaps[0])
	}
	w = t29dr3TestCall(t, h.drFloodOps, http.MethodGet, "/api/drainage/flood/ops", nil, []uint{plantID})
	deploy := t29dr3TestData(t, w)["deploy"].(map[string]any)
	if deploy["checkRatePct"] != nil {
		t.Fatal("demo deployment entered assessment")
	}
	for _, item := range deploy["items"].([]any) {
		row := item.(map[string]any)
		location := row["location"].(map[string]any)
		if row["lng"] != float64(0) || row["lat"] != float64(0) || location["lng"] != nil || location["source"] != "missing" {
			t.Fatalf("seed coordinate represented live location: %+v", row)
		}
	}
	// This handler reads the numeric id, rather than the launch batch.
	c, writer := t29dr3TestContext(http.MethodGet, "/", "", []uint{plantID})
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(point.ID)}}
	h.drFloodManholeSeries(c)
	seriesData := t29dr3TestData(t, writer)
	if seriesData["manhole"].(map[string]any)["lastM"] != nil {
		t.Fatal("unproven manhole last value presented as measured")
	}
	for _, item := range seriesData["series"].([]any) {
		row := item.(map[string]any)
		if row["source"] != "seed" || row["isDemo"] != true {
			t.Fatalf("unproven history has no demo label: %+v", row)
		}
	}
}
