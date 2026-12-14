package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func p5DB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "p5.db")), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	return db
}
func p5Call(t *testing.T, h gin.HandlerFunc, ids []uint, path string) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	r.GET(path, h)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var out struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
		t.Fatal(e)
	}
	if out.Code != 0 {
		t.Fatalf("handler status %d: %s", out.Code, w.Body.String())
	}
	return out.Data
}
func TestP5MigrationIdempotent(t *testing.T) {
	db := p5DB(t)
	h := &H{DB: db}
	if e := h.p5Install(); e != nil {
		t.Fatal(e)
	}
	if e := h.p5Install(); e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		m    any
		want int64
	}{{&P5Model{}, 4}, {&P5Case{}, 3}, {&P5Vision{}, 9}, {&P5Report{}, 3}} {
		var n int64
		if e := db.Model(x.m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != x.want {
			t.Fatalf("%T count=%d want=%d", x.m, n, x.want)
		}
	}
	var marks int64
	db.Model(&SwMigration{}).Where("key = ?", p5MigKey).Count(&marks)
	if marks != 1 {
		t.Fatalf("migration markers=%d", marks)
	}
}
func TestP5PlantScope(t *testing.T) {
	db := p5DB(t)
	h := &H{DB: db}
	if e := h.p5Install(); e != nil {
		t.Fatal(e)
	}
	if e := db.AutoMigrate(&model.PipeSegment{}, &model.Manhole{}, &model.MetricDef{}, &model.MetricPoint{}, &model.MonitorPoint{}, &model.MonitorReading{}, &model.Device{}, &model.DeviceReading{}, &IotDevice{}, &IotBind{}, &IotProduct{}, &DpMetricJob{}, &DpJob{}, &AIAgentReport{}); e != nil {
		t.Fatal(e)
	}
	for _, n := range []model.Manhole{{ID: 1, PlantID: 1, Lng: 1, Lat: 1}, {ID: 2, PlantID: 1, Lng: 2, Lat: 2}, {ID: 3, PlantID: 2, Lng: 3, Lat: 3}, {ID: 4, PlantID: 2, Lng: 4, Lat: 4}} {
		if e := db.Create(&n).Error; e != nil {
			t.Fatal(e)
		}
	}
	for _, p := range []model.PipeSegment{{PlantID: 1, Code: "P1", UpID: 1, DownID: 2, Lng1: 1, Lng2: 2, Lat1: 1, Lat2: 2}, {PlantID: 2, Code: "P2", UpID: 3, DownID: 4, Lng1: 3, Lng2: 4, Lat1: 3, Lat2: 4}} {
		if e := db.Create(&p).Error; e != nil {
			t.Fatal(e)
		}
	}
	one := p5Call(t, h.p5Asset, []uint{1}, "/asset")
	sp := one["spatial"].(map[string]any)
	if sp["pipeCount"] != float64(1) || sp["connectedRate"] != float64(100) {
		t.Fatalf("wrong scoped asset: %+v", sp)
	}
	empty := p5Call(t, h.p5Asset, nil, "/asset")
	if _, ok := empty["spatial"]; ok {
		t.Fatalf("empty scope returned assets: %+v", empty)
	}
	for _, call := range []struct {
		name string
		fn   gin.HandlerFunc
		key  string
	}{{"models", h.p5Models, "items"}, {"cases", h.p5Cases, "items"}, {"vision", h.p5Vision, "items"}, {"metric", h.p5Metric, "items"}, {"asset", h.p5Asset, "lineage"}, {"ops", h.p5Ops, "items"}, {"integration", h.p5Integration, "items"}, {"video", h.p5Video, "items"}} {
		data := p5Call(t, call.fn, nil, "/"+call.name)
		if len(data[call.key].([]any)) != 0 {
			t.Errorf("%s leaked data into empty scope", call.name)
		}
	}
	scoped := p5Call(t, h.p5Asset, []uint{1}, "/asset")
	if len(scoped["lineage"].([]any)) != 0 {
		t.Errorf("expected empty lineage fixture")
	}

}

func TestP5MultiPlantIsolationAndVideoProtocol(t *testing.T) {
	db := p5DB(t)
	h := &H{DB: db}
	if err := h.p5Install(); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}, &IotProduct{}, &IotDevice{}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []model.Plant{{Base: model.Base{ID: 1}, OrgID: 1, Name: "厂一"}, {Base: model.Base{ID: 2}, OrgID: 2, Name: "厂二"}} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	products := []IotProduct{{Key: "gb", Protocol: "gb28181", Category: "video"}, {Key: "mqtt", Protocol: "mqtt", Category: "video"}}
	for i := range products {
		if err := db.Create(&products[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	devices := []IotDevice{{IotCode: "CAM-1", Name: "厂一视频", ProductKey: "gb", PlantID: 1, TargetType: "camera", Online: true}, {IotCode: "SENSOR-2", Name: "厂二传感器", ProductKey: "mqtt", PlantID: 2, TargetType: "camera", Online: true}}
	for i := range devices {
		if err := db.Create(&devices[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	one := p5Call(t, h.p5Video, []uint{1}, "/video")
	if one["expected"] != float64(1) || len(one["items"].([]any)) != 1 {
		t.Fatalf("GB channel scope mismatch: %+v", one)
	}
	all := p5Call(t, h.p5Video, []uint{1, 2}, "/video")
	if all["expected"] != float64(2) || len(all["items"].([]any)) != 1 {
		t.Fatalf("non-GB sensor leaked into video channel list: %+v", all)
	}
	integ1 := p5Call(t, h.p5Integration, []uint{1}, "/integration")
	integ2 := p5Call(t, h.p5Integration, []uint{2}, "/integration")
	if len(integ1["items"].([]any)) != 8 || len(integ2["items"].([]any)) != 8 {
		t.Fatalf("integration scope result counts mismatch")
	}
	for _, x := range integ1["items"].([]any) {
		if x.(map[string]any)["plantId"] != float64(1) {
			t.Fatalf("plant 2 source leaked: %+v", x)
		}
	}
}

func TestP5DeterministicDemoByTimeAndObject(t *testing.T) {
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	if p5Hash("source/1/气象", at) != p5Hash("source/1/气象", at) {
		t.Fatal("same object/time should be deterministic")
	}
	if p5Hash("source/1/气象", at) == p5Hash("source/2/气象", at) {
		t.Fatal("different objects should use distinct deterministic inputs")
	}
}
