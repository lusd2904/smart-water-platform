package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestT27RoadRouteUsesRoadNetwork(t *testing.T) {
	a := t27RoadPoint{Lng: 120.59, Lat: 31.34}
	b := t27RoadPoint{Lng: 120.77, Lat: 31.34}
	route := t27RoadRoute(a, b)
	if len(route) < 4 {
		t.Fatalf("expected snapped multi-edge road route, got %d vertices", len(route))
	}
	if !t27RouteOnLand(route) {
		t.Fatal("declared canal bridge route should be water-safe")
	}
	if route[0] != a || route[len(route)-1] != b {
		t.Fatalf("route endpoints were not preserved: %#v", route)
	}
	for _, p := range route[1 : len(route)-1] {
		if t27LakeContains(p.Lng, p.Lat) {
			t.Fatalf("route enters mapped water at %+v", p)
		}
	}
}

func TestT27WaterMask(t *testing.T) {
	if !t27LakeContains(120.70, 31.30) {
		t.Fatal("Jinji Lake should be masked")
	}
	if t27LakeContains(120.64, 31.30) {
		t.Fatal("urban road corridor should remain routable")
	}
	if t27RouteOnLand([]t27RoadPoint{{120.60, 31.31}, {120.62, 31.31}}) {
		t.Fatal("undeclared Grand Canal crossing should be rejected")
	}
}

func TestT27MigrationIsIdempotent(t *testing.T) {
	db := t27PipesTestDB(t)
	p1, _ := t27SeedDrainFixture(t, db)
	src := SupSource{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: "/1/2/10/"}, Code: "T27-SRC", Name: "测试水源", Lng: 120.70, Lat: 31.34}
	if err := db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	sp := SupPlant{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: "/1/2/10/"}, Code: "T27-SP", Name: "测试水厂", SourceID: src.ID, Lng: 120.59, Lat: 31.34}
	if err := db.Create(&sp).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	h.t27Migrate()
	var first int64
	if err := db.Model(&model.PipeSegment{}).Count(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first == 0 {
		t.Fatal("迁移未生成排水管段")
	}
	h.t27Migrate()
	var second, marks int64
	db.Model(&model.PipeSegment{}).Count(&second)
	db.Model(&SwMigration{}).Where("key = ?", t27MigrationKey).Count(&marks)
	if first != second || marks != 1 {
		t.Fatalf("迁移不幂等: segments %d -> %d, marks=%d", first, second, marks)
	}
}

func t27PipesTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:t27_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.DrainZone{}, &model.Manhole{}, &model.PipeSegment{}, &model.PumpStation{}, &model.Outfall{}, &model.Household{}, &model.MonitorPoint{}, &SwMigration{}, &SupSource{}, &SupPlant{}, &SupDma{}, &SupPumphouse{}, &SupPipe{}, &SupRawPipe{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func t27SeedDrainFixture(t *testing.T, db *gorm.DB) (uint, uint) {
	t.Helper()
	o1 := model.Org{Path: "/1/2/10/", Code: "T27-O1", Name: "姑苏", Type: "plant", Lng: 120.77, Lat: 31.34}
	o2 := model.Org{Path: "/1/3/20/", Code: "T27-O2", Name: "吴中", Type: "plant", Lng: 120.45, Lat: 31.25}
	if err := db.Create(&[]model.Org{o1, o2}).Error; err != nil {
		t.Fatal(err)
	}
	var os []model.Org
	db.Order("id").Find(&os)
	p1 := model.Plant{OrgID: os[0].ID, Name: "姑苏污水厂"}
	p2 := model.Plant{OrgID: os[1].ID, Name: "吴中污水厂"}
	if err := db.Create(&[]model.Plant{p1, p2}).Error; err != nil {
		t.Fatal(err)
	}
	var ps []model.Plant
	db.Order("id").Find(&ps)
	zs := []model.DrainZone{{PlantID: ps[0].ID, Code: "T27-Z1", Name: "中心片区", Lng: 120.59, Lat: 31.34}, {PlantID: ps[1].ID, Code: "T27-Z2", Name: "吴中片区", Lng: 120.59, Lat: 31.25}}
	if err := db.Create(&zs).Error; err != nil {
		t.Fatal(err)
	}
	outs := []model.Outfall{{PlantID: ps[0].ID, ZoneID: zs[0].ID, Code: "T27-F1", Kind: "rain", River: "京杭运河", Lng: 120.77, Lat: 31.34}, {PlantID: ps[1].ID, ZoneID: zs[1].ID, Code: "T27-F2", Kind: "rain", River: "太湖东岸河道", Lng: 120.66, Lat: 31.25}}
	if err := db.Create(&outs).Error; err != nil {
		t.Fatal(err)
	}
	return ps[0].ID, ps[1].ID
}

func TestT27DrainageBuildConnectivitySlopeAndWaterAvoidance(t *testing.T) {
	db := t27PipesTestDB(t)
	p1, p2 := t27SeedDrainFixture(t, db)
	if err := t27BuildDrainage(db); err != nil {
		t.Fatal(err)
	}
	var mhs []model.Manhole
	var segs []model.PipeSegment
	if err := db.Order("id").Find(&mhs).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Order("id").Find(&segs).Error; err != nil {
		t.Fatal(err)
	}
	if len(mhs) < 20 || len(segs) < 18 {
		t.Fatalf("排水网生成不足: manholes=%d segments=%d", len(mhs), len(segs))
	}
	byID := map[uint]model.Manhole{}
	outgoing := map[uint][]uint{}
	for _, m := range mhs {
		if m.Road == "" {
			t.Fatalf("井 %d 缺少道路名", m.ID)
		}
		byID[m.ID] = m
	}
	for _, s := range segs {
		a, aok := byID[s.UpID]
		b, bok := byID[s.DownID]
		if !aok || !bok || a.PlantID != s.PlantID || b.PlantID != s.PlantID {
			t.Fatalf("管段 %d 拓扑或厂站归属断裂", s.ID)
		}
		if !t27RouteOnLand([]t27RoadPoint{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}}) {
			t.Fatalf("管段 %d 穿越水域", s.ID)
		}
		if a.GroundEl-a.Depth <= b.GroundEl-b.Depth {
			t.Fatalf("管段 %d 逆坡", s.ID)
		}
		if s.Kind == "WS" && a.PlantID != b.PlantID {
			t.Fatalf("污水段跨厂")
		}
		outgoing[s.UpID] = append(outgoing[s.UpID], s.DownID)
	}
	for _, s := range segs {
		if !drainReachesSink(s.UpID, outgoing, map[uint]bool{}) {
			t.Fatalf("管段 %d 未连通到下游根节点", s.ID)
		}
	}
	for _, pid := range []uint{p1, p2} {
		var n int64
		db.Model(&model.PipeSegment{}).Where("plant_id = ? AND kind = ?", pid, "WS").Count(&n)
		if n == 0 {
			t.Fatalf("plant %d 缺污水网", pid)
		}
		db.Model(&model.PipeSegment{}).Where("plant_id = ? AND kind = ?", pid, "YS").Count(&n)
		if n == 0 {
			t.Fatalf("plant %d 缺雨水网", pid)
		}
	}
}
func drainReachesSink(at uint, edges map[uint][]uint, seen map[uint]bool) bool {
	if seen[at] {
		return false
	}
	next := edges[at]
	if len(next) == 0 {
		return true
	}
	seen[at] = true
	for _, to := range next {
		if drainReachesSink(to, edges, seen) {
			delete(seen, at)
			return true
		}
	}
	delete(seen, at)
	return false
}

func TestT27DrainProfileMultiManholeAndPlantScope(t *testing.T) {
	db := t27PipesTestDB(t)
	p1, p2 := t27SeedDrainFixture(t, db)
	if err := t27BuildDrainage(db); err != nil {
		t.Fatal(err)
	}
	var seg model.PipeSegment
	if err := db.Where("plant_id = ? AND kind = ?", p1, "WS").Order("id").First(&seg).Error; err != nil {
		t.Fatal(err)
	}
	call := func(pid uint) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/t27/profile/drainage?segId=%d&dir=both", seg.ID), nil)
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{pid}})
		(&H{DB: db}).t27DrainProfile(c)
		return r
	}
	r := call(p1)
	if r.Code != http.StatusOK {
		t.Fatalf("profile status=%d body=%s", r.Code, r.Body.String())
	}
	var body struct {
		Data struct {
			Nodes []map[string]any `json:"nodes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Nodes) < 6 || len(body.Data.Nodes) > 18 {
		t.Fatalf("纵断面井数不在 6..18: %d", len(body.Data.Nodes))
	}
	for _, k := range []string{"manholeId", "code", "road", "distM", "groundEl", "invertEl", "crownEl", "waterEl", "depth", "diameter", "slope", "fullnessPct", "velocityMs", "pressureMain"} {
		if _, ok := body.Data.Nodes[0][k]; !ok {
			t.Fatalf("profile node missing %s", k)
		}
	}
	if r := call(p2); r.Code != http.StatusNotFound {
		t.Fatalf("跨厂访问应返回404, got %d", r.Code)
	}
}
