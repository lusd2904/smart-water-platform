package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPolishAIDemoDataEmptyDatabaseSkipsSeeds(t *testing.T) {
	db := aiDemoTestDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishAIDemoData(db); err != nil {
		t.Fatal(err)
	}
	var pages, reports int64
	db.Model(&AIGenPage{}).Count(&pages)
	db.Model(&AIAgentReport{}).Count(&reports)
	if pages != 0 || reports != 0 {
		t.Fatalf("empty database was seeded: pages=%d reports=%d", pages, reports)
	}
}

func TestPolishAIDemoDataIdempotentAndRouteReadable(t *testing.T) {
	db := aiDemoTestDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.Alarm{}); err != nil {
		t.Fatal(err)
	}
	p := model.Plant{Base: model.Base{ID: 7}, Name: "演示污水厂", ShortName: "演示厂", Status: "running"}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	alarm := model.Alarm{PlantID: p.ID, Category: "水质", Source: "ai", Title: "出水总氮预警", Status: "open"}
	if err := db.Create(&alarm).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishAIDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	var pages, reports int64
	db.Model(&AIGenPage{}).Count(&pages)
	db.Model(&AIAgentReport{}).Count(&reports)
	if pages != 4 || reports != 6 {
		t.Fatalf("unexpected seed counts: pages=%d reports=%d", pages, reports)
	}
	var page AIGenPage
	if err := db.First(&page).Error; err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal([]byte(page.Spec), &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec["components"].([]any)) != 4 {
		t.Fatalf("page spec components missing: %s", page.Spec)
	}
	var report AIAgentReport
	if err := db.Where("alarm_id = ?", alarm.ID).First(&report).Error; err != nil {
		t.Fatal(err)
	}
	if report.PlantID != p.ID || report.AlarmID != alarm.ID || report.Confidence <= 0 || report.Conclusion == "" || report.Opinion == "" || report.Verdict == "" {
		t.Fatalf("incomplete report: %+v", report)
	}

	h := &H{DB: db}
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{p.ID}, Org: model.Org{Path: "/1/"}})
	h.aiPageList(c)
	if rec.Code != 200 {
		t.Fatalf("page route status=%d", rec.Code)
	}
	var pageBody struct {
		Data []AIGenPage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pageBody); err != nil {
		t.Fatal(err)
	}
	if len(pageBody.Data) != 4 || pageBody.Data[0].Spec == "" {
		t.Fatalf("page route data incomplete: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{p.ID}})
	h.aiAgentReports(c)
	if rec.Code != 200 {
		t.Fatalf("report route status=%d", rec.Code)
	}
	var reportBody struct {
		Data []AIAgentReport `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reportBody); err != nil {
		t.Fatal(err)
	}
	if len(reportBody.Data) != 6 || reportBody.Data[0].PlantName == "" || reportBody.Data[0].Conclusion == "" {
		t.Fatalf("report route data incomplete: %s", rec.Body.String())
	}
}

func aiDemoTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:ai_demo_polish_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
