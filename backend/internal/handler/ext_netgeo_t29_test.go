package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29n01TestDB(t *testing.T) (*gorm.DB, uint) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:t29n01_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.DrainZone{}, &model.PumpStation{}, &model.Outfall{}); err != nil {
		t.Fatal(err)
	}
	org := model.Org{Code: "org-t29n01", Name: "测试片区", Lng: 120.70, Lat: 31.30}
	if err = db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	plant := model.Plant{OrgID: org.ID, Name: "测试污水厂"}
	if err = db.Create(&plant).Error; err != nil {
		t.Fatal(err)
	}
	zone := model.DrainZone{PlantID: plant.ID, Code: "Z-T29N01", Name: "测试汇水区", Lng: 120.52, Lat: 31.30}
	if err = db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.Outfall{PlantID: plant.ID, ZoneID: zone.ID, Code: "OF-T29N01", Kind: "rain", River: "测试河", Lng: 120.70, Lat: 31.34}).Error; err != nil {
		t.Fatal(err)
	}
	return db, plant.ID
}
func t29n01Request(h *H, ids []uint, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("GET", "/api/netgeo/v2/lines"+query, nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: ids})
	h.t29n01Lines(c)
	return rec
}
func TestT29N01AuthorizationAndTopology(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, pid := t29n01TestDB(t)
	h := &H{DB: db}
	denied := t29n01Request(h, []uint{pid + 100}, "?plantId="+t29n01JSONNumber(pid))
	if denied.Code != 403 {
		t.Fatalf("越权 plantId 应拒绝，状态码=%d", denied.Code)
	}
	allowed := t29n01Request(h, []uint{pid}, "?plantId="+t29n01JSONNumber(pid))
	if allowed.Code != 200 {
		t.Fatalf("授权请求失败：%d %s", allowed.Code, allowed.Body.String())
	}
	var envelope struct {
		Data struct {
			Lines    []t29n01Line    `json:"lines"`
			Quality  map[string]any  `json:"quality"`
			Outfalls []model.Outfall `json:"outfalls"`
			Source   string          `json:"source"`
			IsDemo   bool            `json:"isDemo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(allowed.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	data := envelope.Data
	if len(data.Lines) < 2 {
		t.Fatalf("预期有连续路网管段，实际 %d", len(data.Lines))
	}
	if data.Source != "derived_topology" || !data.IsDemo {
		t.Fatalf("来源标记错误：%+v", data)
	}
	byRoute := map[string][]t29n01Line{}
	for _, line := range data.Lines {
		key := line.Kind + ":" + fmt.Sprint(line.ZoneID)
		byRoute[key] = append(byRoute[key], line)
	}
	for route, lines := range byRoute {
		for i, line := range lines {
			if i > 0 {
				prev := lines[i-1]
				if prev.DownID != line.UpID || prev.Coordinates[1] != line.Coordinates[0] {
					t.Fatalf("%s 管段首尾不连续：%+v %+v", route, prev, line)
				}
				if line.Diameter < prev.Diameter {
					t.Fatalf("%s 管径沿流向下降：%d < %d", route, line.Diameter, prev.Diameter)
				}
			}
		}
	}
	var zone model.DrainZone
	var outfall model.Outfall
	var plant model.Plant
	var org model.Org
	db.Where("plant_id = ?", pid).First(&zone)
	db.Where("plant_id = ?", pid).First(&outfall)
	db.First(&plant, pid)
	db.First(&org, plant.OrgID)
	ws := byRoute[fmt.Sprintf("WS:%d", zone.ID)]
	ys := byRoute[fmt.Sprintf("YS:%d", zone.ID)]
	if len(ws) == 0 || ws[0].Coordinates[0] != [2]float64{zone.Lng, zone.Lat} || ws[len(ws)-1].Coordinates[1] != [2]float64{t27NearestRoad(t27RoadPoint{org.Lng, org.Lat}).Lng, t27NearestRoad(t27RoadPoint{org.Lng, org.Lat}).Lat} {
		t.Fatal("污水管网未从汇水区连续接入污水厂")
	}
	if len(ys) == 0 || ys[0].Coordinates[0] != [2]float64{zone.Lng, zone.Lat} || ys[len(ys)-1].Coordinates[1] != [2]float64{t27NearestRoad(t27RoadPoint{outfall.Lng, outfall.Lat}).Lng, t27NearestRoad(t27RoadPoint{outfall.Lng, outfall.Lat}).Lat} {
		t.Fatal("雨水管网未从汇水区连续接入排口")
	}
	if len(data.Outfalls) != 1 {
		t.Fatalf("雨水终点排口缺失：%d", len(data.Outfalls))
	}
	for _, line := range data.Lines {
		if line.Kind == "WS" && line.FlowTo != "测试污水厂" {
			t.Fatalf("污水未汇入污水厂：%+v", line)
		}
		if line.Kind == "YS" && line.FlowTo != "OF-T29N01" {
			t.Fatalf("雨水未汇入排口：%+v", line)
		}
	}
	if data.Quality["isolatedRatio"] != float64(0) {
		t.Fatalf("孤立链比例应为 0：%v", data.Quality)
	}
	t.Logf("T29-N01 topology: components=%v segments=%v isolated=%v isolatedRatio=%v diameters=%v", data.Quality["connectedComponents"], data.Quality["segments"], data.Quality["isolatedSegments"], data.Quality["isolatedRatio"], data.Quality["diameterDistribution"])
	second := t29n01Request(h, []uint{pid}, "?plantId="+t29n01JSONNumber(pid))
	if !bytes.Equal(allowed.Body.Bytes(), second.Body.Bytes()) {
		t.Fatal("相同权限范围的响应不具备确定性幂等")
	}
}
func t29n01JSONNumber(v uint) string { return fmt.Sprintf("%d", v) }
