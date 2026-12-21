package handler

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

func t58RequireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func t58OpenRequest(t *testing.T, h *H, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if path == "/calc" {
		r.POST(path, h.t58OpenTariffCalc)
	}
	if strings.HasPrefix(path, "/clean") {
		r.GET("/clean", h.t58OpenSecClean)
	}
	if strings.HasPrefix(path, "/progress") {
		r.GET("/progress", h.t44OpenInstallQuery)
	}
	if path == "/apply" {
		r.POST(path, h.t58OpenInstallApply)
	}
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestT58OpenTariffCalcAndInputValidation(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	t58RequireNoError(t, db.AutoMigrate(&T48CisTariffPlan{}))
	plan := T48CisTariffPlan{PlanCode: "RES", PlanName: "居民", UserCategory: "resident", PeriodUnit: "month", Tier1LimitM3: 10, Tier2LimitM3: 20, Tier1BasePrice: 2, Tier2BasePrice: 3, Tier3BasePrice: 4, SewageFeeRate: 1, ResourceFeeRate: .2, Status: "active"}
	t58RequireNoError(t, db.Create(&plan).Error)
	h := &H{DB: db}
	w := t58OpenRequest(t, h, "POST", "/calc", map[string]any{"planCode": "RES", "userCategory": "resident", "volumeM3": 35, "householdSize": 6})
	if w.Code != 200 {
		t.Fatalf("unexpected status %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "tier3M3") || !strings.Contains(w.Body.String(), `"tier1M3":20`) || !strings.Contains(w.Body.String(), `"tier3M3":5`) {
		t.Fatal("missing tier output")
	}
	w = t58OpenRequest(t, h, "POST", "/calc", map[string]any{"planCode": "RES", "volumeM3": -1})
	if w.Code != 400 {
		t.Fatalf("unexpected status %d", w.Code)
	}
}

func TestT58OpenCleanRedactsAndFilters(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	t58RequireNoError(t, db.AutoMigrate(&T50SecPumpHandover{}, &T50SecCleanRecord{}))
	t58RequireNoError(t, db.Create(&T50SecPumpHandover{PlantID: 1, RoomCode: "R-1", CommunityName: "河畔小区", MaintLeader: "private"}).Error)
	t58RequireNoError(t, db.Create(&T50SecCleanRecord{CleanCode: "CL-1", PlantID: 1, RoomCode: "R-1", CleanDate: "2026-12-01", CleanStatus: "qualified", ColiformPass: true, ExecutorName: "private", Note: "private"}).Error)
	h := &H{DB: db}
	w := t58OpenRequest(t, h, "GET", "/clean?keyword=河畔", nil)
	if w.Code != 200 {
		t.Fatalf("unexpected status %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "河畔小区") || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("unexpected clean output %s", w.Body.String())
	}
	w = t58OpenRequest(t, h, "GET", "/clean?keyword=missing", nil)
	if !strings.Contains(w.Body.String(), "[]") {
		t.Fatalf("expected empty list: %s", w.Body.String())
	}
}

func TestT58OpenInstallApplyAndUnavailable(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	t58RequireNoError(t, db.AutoMigrate(&T42CisInstallApp{}))
	p := model.Plant{Name: "供水厂", BizType: "water_supply", Status: "active"}
	t58RequireNoError(t, db.Create(&p).Error)
	h := &H{DB: db}
	w := t58OpenRequest(t, h, "POST", "/apply", map[string]any{"name": "张三", "phone": "13800001234", "address": "苏州市测试路一号", "userCategory": "resident", "pipeDnMm": 20, "expectedFlowTpd": 2})
	if w.Code != 200 {
		t.Fatalf("unexpected status %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "T58-BZ-") {
		t.Fatal("missing application code")
	}
	var app T42CisInstallApp
	t58RequireNoError(t, db.Where("status = ?", "applied").First(&app).Error)
	if app.AppliedAt == nil || time.Since(*app.AppliedAt) > time.Minute {
		t.Fatal("invalid appliedAt")
	}
	w = t58OpenRequest(t, h, "GET", "/progress?code="+app.AppCode+"&phone4=1234", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "报装申请") {
		t.Fatalf("progress query did not accept application: %d %s", w.Code, w.Body.String())
	}
	empty := testutil.OpenMemorySQLite(t)
	w = t58OpenRequest(t, &H{DB: empty}, "POST", "/apply", map[string]any{"name": "张三", "phone": "13800001234", "address": "苏州市测试路一号", "userCategory": "resident", "pipeDnMm": 20, "expectedFlowTpd": 2})
	if w.Code != 503 {
		t.Fatalf("unexpected status %d", w.Code)
	}
}
