package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var netgeoPickDBSeq atomic.Uint64

func TestNetgeoPickSelectionFiltersAndPlantScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:netpick_%s_%d?mode=memory&cache=shared", name, netgeoPickDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err = db.AutoMigrate(&model.PipeSegment{}); err != nil {
		t.Fatal(err)
	}
	segments := []model.PipeSegment{
		{PlantID: 1, Code: "near", Kind: "YS", Diameter: 1000, Lng1: 120, Lat1: 30, Lng2: 120.001, Lat2: 30, Risk: 7},
		{PlantID: 1, Code: "far", Kind: "WS", Diameter: 300, Lng1: 120, Lat1: 30.00001, Lng2: 120.001, Lat2: 30.00001},
		{PlantID: 2, Code: "hidden", Kind: "YS", Diameter: 1200, Lng1: 120, Lat1: 30, Lng2: 120.001, Lat2: 30, Risk: 99},
	}
	for i := range segments {
		db.Create(&segments[i])
	}
	h := &H{DB: db}
	r := gin.New()
	r.GET("/pick", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); h.netgeoPick(c) })
	request := func(query string) map[string]any {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/pick?"+query, nil))
		if w.Code != 200 {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	data := request("lng=120.0005&lat=30&tol=10")
	segment, ok := data["segment"].(map[string]any)
	if !ok || segment["code"] != "near" {
		t.Fatalf("unexpected pick %#v", data)
	}
	if got := request("lng=120.0005&lat=30.001&tol=10")["segment"]; got != nil {
		t.Fatalf("expected no hit, got %#v", got)
	}
	data = request("lng=120.0005&lat=30&tol=10&kinds=WS&minDiameter=200")
	segment, ok = data["segment"].(map[string]any)
	if !ok || segment["code"] != "far" {
		t.Fatalf("filter failed: %#v", data)
	}
	data = request("lng=120.0005&lat=30&tol=10&minDiameter=900")
	segment, ok = data["segment"].(map[string]any)
	if !ok || segment["code"] != "near" {
		t.Fatalf("scope or diameter filter failed: %#v", data)
	}
}
