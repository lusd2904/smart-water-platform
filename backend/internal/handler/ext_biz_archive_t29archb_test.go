package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29archbTestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:t29archb_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Household{}, &model.MonitorPoint{}, &model.Plant{}, &t29i7IotPointLatest{}); err != nil {
		t.Fatal(err)
	}
	return &H{DB: db}
}

func t29archbRequest(t *testing.T, h *H, handle gin.HandlerFunc, method, path string, params gin.Params) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, nil)
	c.Params = params
	c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}})
	handle(c)
	if w.Code != 200 {
		t.Fatalf("unexpected status %d: %s", w.Code, w.Body.String())
	}
	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 {
		t.Fatalf("unexpected response code %d: %s", envelope.Code, w.Body.String())
	}
	return envelope.Data
}

func TestT29ARCHBArchiveNullAndZeroValues(t *testing.T) {
	h := t29archbTestDB(t)
	nullHH := model.Household{PlantID: 1, Code: "HH-NULL", Name: "缺测户", Industry: "餐饮", Permit: "有效", Level: "一般", Risk: "低"}
	zero := 0.0
	zeroHH := model.Household{PlantID: 1, Code: "HH-ZERO", Name: "零值户", Industry: "餐饮", Permit: "有效", Level: "一般", Risk: "低", DailyFlow: zero, Lng: zero, Lat: zero}
	if err := h.DB.Create(&nullHH).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&zeroHH).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Model(&model.Household{}).Where("id = ?", nullHH.ID).Updates(map[string]any{"daily_flow": nil, "lng": nil, "lat": nil}).Error; err != nil {
		t.Fatal(err)
	}
	data := t29archbRequest(t, h, h.bizHhList, "GET", "/api/biz/archive/households?size=20", nil)
	rows, ok := data["list"].([]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("expected two archive rows, got %#v", data["list"])
	}
	byCode := map[string]map[string]any{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("unexpected archive row %#v", raw)
		}
		byCode[row["code"].(string)] = row
	}
	missing := byCode["HH-NULL"]
	if missing["dailyFlow"] != nil || missing["lng"] != nil || missing["lat"] != nil {
		t.Errorf("database NULL must remain JSON null: %#v", missing)
	}
	if missing["approvedDailyFlow"] != nil || missing["measuredDailyFlow"] != nil || missing["pretreatment"] != nil || missing["source"] != "missing" || missing["isDemo"] != false || missing["asOf"] != nil {
		t.Errorf("missing archive provenance must be explicit: %#v", missing)
	}
	actualZero := byCode["HH-ZERO"]
	if actualZero["dailyFlow"] != float64(0) || actualZero["lng"] != float64(0) || actualZero["lat"] != float64(0) {
		t.Errorf("real zero must remain zero: %#v", actualZero)
	}
}

func TestT29ARCHBMonitorMeasuredContract(t *testing.T) {
	h := t29archbTestDB(t)
	hh := model.Household{PlantID: 1, Code: "HH-MON", Name: "监测户", Permit: "有效", Level: "重点", Risk: "中"}
	if err := h.DB.Create(&hh).Error; err != nil {
		t.Fatal(err)
	}
	measured := model.MonitorPoint{PlantID: 1, Code: "MP-MEASURED", Name: "实测点", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Last: 99, Online: true}
	badQuality := model.MonitorPoint{PlantID: 1, Code: "MP-BAD", Name: "质量异常", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Last: 88, Online: true}
	seed := model.MonitorPoint{PlantID: 1, Code: "MP-SEED", Name: "种子点", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Last: 77, Online: true}
	stale := model.MonitorPoint{PlantID: 1, Code: "MP-STALE", Name: "过期实测", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Last: 66, Online: true}
	estimated := model.MonitorPoint{PlantID: 1, Code: "MP-ESTIMATED", Name: "模拟点", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Last: 55, Online: true}
	noSource := model.MonitorPoint{PlantID: 1, Code: "MP-MISSING", Name: "无来源点", Target: "household", TargetID: hh.ID, Kind: "flow", Unit: "m3/d", Online: false}
	for _, point := range []*model.MonitorPoint{&measured, &badQuality, &seed, &stale, &estimated, &noSource} {
		if err := h.DB.Create(point).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DB.Model(&model.MonitorPoint{}).Where("id IN ?", []uint{measured.ID, badQuality.ID, stale.ID, noSource.ID}).Update("last", nil).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Model(&model.MonitorPoint{}).Where("id = ?", measured.ID).Update("limit", nil).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	zeroValue := 0.0
	badValue := 8.0
	seedValue := 0.0
	staleValue := 12.0
	estimatedValue := 4.5
	if err := h.DB.Create(&[]t29i7IotPointLatest{
		{PointID: measured.ID, PlantID: 1, PointCode: measured.Code, IotCode: "I-M", PropCode: "flow", Value: &zeroValue, Q: 0, RecvTS: now, Source: "mqtt"},
		{PointID: badQuality.ID, PlantID: 1, PointCode: badQuality.Code, IotCode: "I-B", PropCode: "flow", Value: &badValue, Q: 2, RecvTS: now, Source: "mqtt"},
		{PointID: seed.ID, PlantID: 1, PointCode: seed.Code, IotCode: "I-S", PropCode: "flow", Value: &seedValue, Q: 0, RecvTS: now, Source: "seed"},
		{PointID: stale.ID, PlantID: 1, PointCode: stale.Code, IotCode: "I-T", PropCode: "flow", Value: &staleValue, Q: 0, RecvTS: now.Add(-16 * time.Minute), Source: "mqtt"},
		{PointID: estimated.ID, PlantID: 1, PointCode: estimated.Code, IotCode: "I-E", PropCode: "flow", Value: &estimatedValue, Q: 0, RecvTS: now, Source: "simulated"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	data := t29archbRequest(t, h, h.bizHhDetail, "GET", "/api/biz/archive/households/"+fmt.Sprint(hh.ID), gin.Params{{Key: "id", Value: fmt.Sprint(hh.ID)}})
	points, ok := data["points"].([]any)
	if !ok || len(points) != 6 {
		t.Fatalf("expected six monitor points, got %#v", data["points"])
	}
	byCode := map[string]map[string]any{}
	for _, raw := range points {
		point, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("unexpected monitor point %#v", raw)
		}
		byCode[point["code"].(string)] = point
	}
	gotMeasured := byCode[measured.Code]
	if gotMeasured["source"] != "measured" || gotMeasured["isDemo"] != false || gotMeasured["last"] != float64(0) || gotMeasured["limit"] != nil || gotMeasured["asOf"] == nil {
		t.Errorf("only fresh MQTT q=0 point is measured and preserves zero/null: %#v", gotMeasured)
	}
	gotBad := byCode[badQuality.Code]
	if gotBad["source"] != "missing" || gotBad["last"] != nil || gotBad["asOf"] != nil {
		t.Errorf("bad quality MQTT point must be missing: %#v", gotBad)
	}
	gotSeed := byCode[seed.Code]
	if gotSeed["source"] != "seed" || gotSeed["isDemo"] != true || gotSeed["last"] != float64(0) {
		t.Errorf("seed point provenance or zero value lost: %#v", gotSeed)
	}
	gotStale := byCode[stale.Code]
	if gotStale["source"] != "missing" || gotStale["last"] != nil || gotStale["asOf"] != nil {
		t.Errorf("stale MQTT point must be missing: %#v", gotStale)
	}
	gotEstimated := byCode[estimated.Code]
	if gotEstimated["source"] != "estimated" || gotEstimated["isDemo"] != true || gotEstimated["last"] != float64(4.5) {
		t.Errorf("simulated point must be marked as demo estimate: %#v", gotEstimated)
	}
	gotMissing := byCode[noSource.Code]
	if gotMissing["source"] != "missing" || gotMissing["last"] != nil || gotMissing["asOf"] != nil {
		t.Errorf("point without a latest source must be missing: %#v", gotMissing)
	}
}
