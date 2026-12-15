package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29d4rTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Plant{}, &t29d1RuleVersion{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 1, Name: "排水厂一", ShortName: "一厂", Capacity: 0.03},
		{Base: model.Base{ID: 2}, OrgID: 2, Name: "排水厂二", ShortName: "二厂", Capacity: 0.06},
	}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func t29d4rTestRouter(db *gorm.DB, plants ...uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: plants})
	})
	(&H{DB: db}).t29d4rRegister(a)
	return r
}

func t29d4rRequest(t *testing.T, r http.Handler, path string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("GET %s: status=%d want=%d body=%s", path, w.Code, status, w.Body.String())
	}
	return w
}

func t29d4rDecodeResponse(t *testing.T, w *httptest.ResponseRecorder) t29d4rMetaResponse {
	t.Helper()
	var envelope struct {
		Code int
		Data t29d4rMetaResponse
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 {
		t.Fatalf("unexpected response envelope: %s", w.Body.String())
	}
	return envelope.Data
}

func t29d4rMetricByCode(t *testing.T, data t29d4rMetaResponse, code string) t29d4rMetric {
	t.Helper()
	for _, metric := range data.Metrics {
		if metric.Code == code {
			return metric
		}
	}
	t.Fatalf("metric %q not returned", code)
	return t29d4rMetric{}
}

func TestT29D4RMetaMeasuredCalculationAndRuleSummary(t *testing.T) {
	db := t29d4rTestDB(t)
	if err := db.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT, sample_sec INTEGER)").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := db.Exec("INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source, sample_sec) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		1, 1, "inflow", 12.5, 0, now, now, "mqtt", 60).Error; err != nil {
		t.Fatal(err)
	}
	effective := now.Add(-time.Hour)
	if err := db.Create(&t29d1RuleVersion{PlantID: 1, Version: 4, Status: t29d1StatusActive, Source: "seed", IsDemo: true, Updater: "运行班组", EffectiveFrom: &effective, AsOf: &now, BodyJSON: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	data := t29d4rDecodeResponse(t, t29d4rRequest(t, t29d4rTestRouter(db, 1, 2), "/api/drainage/dispatch/meta", http.StatusOK))
	if data.PlantID != 1 || len(data.Plants) != 2 || data.Plants[0].ID != 1 || data.Plants[1].ID != 2 {
		t.Fatalf("default plant or authorized plant choices incorrect: %+v", data)
	}
	if data.Rule.Version == nil || *data.Rule.Version != 4 || data.Rule.EffectiveFrom == nil || !data.Rule.EffectiveFrom.Equal(effective) || data.Rule.Updater == nil || *data.Rule.Updater != "运行班组" || data.Rule.AppliedToCalc == nil || *data.Rule.AppliedToCalc || data.Rule.Source != "seed" || !data.Rule.IsDemo {
		t.Fatalf("active D1 rule summary incorrect: %+v", data.Rule)
	}
	inlet := t29d4rMetricByCode(t, data, t29d4CodeInletHourly)
	if inlet.Value == nil || *inlet.Value != 12.5 || inlet.Source != t29d4SourceMeasured || inlet.IsDemo || inlet.AsOf == nil {
		t.Fatalf("measured hourly inflow incorrect: %+v", inlet)
	}
	load := t29d4rMetricByCode(t, data, t29d4CodeLoadRate)
	if load.Value == nil || *load.Value != 100 || load.Source != t29d4SourceEstimated || load.IsDemo {
		t.Fatalf("load rate should use measured flow and plant capacity: %+v", load)
	}
	if len(data.Metrics) != 11 {
		t.Fatalf("expected all 11 D4 metrics, got %d", len(data.Metrics))
	}
}

func TestT29D4RMetaMissingDataAndNoActiveD1Rule(t *testing.T) {
	db := t29d4rTestDB(t)
	data := t29d4rDecodeResponse(t, t29d4rRequest(t, t29d4rTestRouter(db, 1), "/api/drainage/dispatch/meta?plantId=1", http.StatusOK))
	if data.Rule.Version != nil || data.Rule.EffectiveFrom != nil || data.Rule.Updater != nil || data.Rule.AppliedToCalc != nil || data.Rule.Source != t29d4SourceMissing || len(data.Rule.Hits) != 0 {
		t.Fatalf("absent active D1 version must be null/missing: %+v", data.Rule)
	}
	if len(data.Metrics) != 11 {
		t.Fatalf("expected all D4 metric definitions when data is missing, got %d", len(data.Metrics))
	}
	for _, metric := range data.Metrics {
		if metric.Value != nil || metric.Source != t29d4SourceMissing || metric.IsDemo {
			t.Errorf("absent iot table must not produce a value: %+v", metric)
		}
	}
}

func TestT29D4RMetaRejectsUnauthorizedAndEmptyScope(t *testing.T) {
	db := t29d4rTestDB(t)
	for _, test := range []struct {
		name   string
		plants []uint
		path   string
	}{
		{name: "cross plant", plants: []uint{1}, path: "/api/drainage/dispatch/meta?plantId=" + strconv.Itoa(2)},
		{name: "empty scope", plants: nil, path: "/api/drainage/dispatch/meta?plantId=1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := t29d4rRequest(t, t29d4rTestRouter(db, test.plants...), test.path, http.StatusForbidden)
			var envelope struct{ Code int }
			if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Code == 0 {
				t.Fatalf("forbidden request returned success: %s", w.Body.String())
			}
		})
	}
}
