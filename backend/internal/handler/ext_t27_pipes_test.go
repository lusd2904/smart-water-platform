package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	for i := 0; i+1 < len(route); i++ {
		if route[i] == route[i+1] {
			t.Fatalf("duplicate consecutive vertex at %d: %+v", i, route[i])
		}
	}
	for _, p := range route[1 : len(route)-1] {
		if t27LakeContains(p.Lng, p.Lat) {
			t.Fatalf("route enters mapped water at %+v", p)
		}
	}
}

func TestT27WaterMask(t *testing.T) {
	if !t27LakeContains(120.68, 31.305) {
		t.Fatal("Jinji Lake should be masked")
	}
	if t27LakeContains(120.64, 31.30) {
		t.Fatal("urban road corridor should remain routable")
	}
	if t27RouteOnLand([]t27RoadPoint{{120.67, 31.305}, {120.72, 31.305}}) {
		t.Fatal("a line crossing the real Jinji Lake polygon should be rejected")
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
	t27Migrate(h)
	var first int64
	if err := db.Model(&model.PipeSegment{}).Count(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first == 0 {
		t.Fatal("迁移未生成排水管段")
	}
	t27Migrate(h)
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
	if got := len(t27WaterObstacles()); got != 10 {
		t.Fatalf("expected all 10 water polygons, got %d", got)
	}
	if got := len(t27BuildingObstacles()); got != 1400 {
		t.Fatalf("expected all 1,400 building polygons, got %d", got)
	}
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
	geometry := map[string]map[string]bool{}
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
		path := []t27RoadPoint{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}}
		if !t27RouteOnLand(path) {
			t.Fatalf("管段 %d 穿越水域", s.ID)
		}
		if !t27RouteClear(path) {
			t.Fatalf("管段 %d 穿越水体或建筑", s.ID)
		}
		if a.GroundEl-a.Depth <= b.GroundEl-b.Depth {
			t.Fatalf("管段 %d 逆坡", s.ID)
		}
		if s.Kind == "WS" && a.PlantID != b.PlantID {
			t.Fatalf("污水段跨厂")
		}
		outgoing[s.UpID] = append(outgoing[s.UpID], s.DownID)
		aKey := fmt.Sprintf("%.7f,%.7f", s.Lng1, s.Lat1)
		bKey := fmt.Sprintf("%.7f,%.7f", s.Lng2, s.Lat2)
		if geometry[aKey] == nil {
			geometry[aKey] = map[string]bool{}
		}
		if geometry[bKey] == nil {
			geometry[bKey] = map[string]bool{}
		}
		geometry[aKey][bKey], geometry[bKey][aKey] = true, true
	}
	components, unvisited := 0, map[string]bool{}
	for point := range geometry {
		unvisited[point] = true
	}
	for len(unvisited) > 0 {
		components++
		var start string
		for point := range unvisited {
			start = point
			break
		}
		delete(unvisited, start)
		queue := []string{start}
		for len(queue) > 0 {
			point := queue[0]
			queue = queue[1:]
			for next := range geometry[point] {
				if unvisited[next] {
					delete(unvisited, next)
					queue = append(queue, next)
				}
			}
		}
	}
	if components != 1 {
		t.Fatalf("audited pipe coordinates must form one connected component, got %d", components)
	}
	t.Logf("validated segments=%d water_crossings=0 building_crossings=0 coordinate_components=%d", len(segs), components)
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

func TestT27ProfilesDefaultSelectionAndStrictScope(t *testing.T) {
	db := t27PipesTestDB(t)
	p1, p2 := t27SeedDrainFixture(t, db)
	if err := t27BuildDrainage(db); err != nil {
		t.Fatal(err)
	}
	var orgs []model.Org
	if err := db.Order("id").Find(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	sources := []SupSource{
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "T27-PS1", Name: "测试水源一", Lng: 120.60, Lat: 31.34},
		{SupOrgRef: SupOrgRef{PlantID: p2, OrgPath: orgs[1].Path}, Code: "T27-PS2", Name: "测试水源二", Lng: 120.60, Lat: 31.25},
	}
	if err := db.Create(&sources).Error; err != nil {
		t.Fatal(err)
	}
	plants := []SupPlant{
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "T27-SP1", Name: "测试供水厂一", SourceID: sources[0].ID, Lng: 120.59, Lat: 31.34},
		{SupOrgRef: SupOrgRef{PlantID: p2, OrgPath: orgs[1].Path}, Code: "T27-SP2", Name: "测试供水厂二", SourceID: sources[1].ID, Lng: 120.59, Lat: 31.25},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	if err := t27BuildSupply(db); err != nil {
		t.Fatal(err)
	}
	var foreignDrain model.PipeSegment
	if err := db.Where("plant_id = ?", p2).First(&foreignDrain).Error; err != nil {
		t.Fatal(err)
	}
	var foreignManhole model.Manhole
	if err := db.Where("plant_id = ?", p2).First(&foreignManhole).Error; err != nil {
		t.Fatal(err)
	}
	var foreignSupply SupPipe
	if err := db.Where("plant_id = ?", p2).First(&foreignSupply).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	call := func(path string, plant uint, orgPath string, orgHeader string) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		if orgHeader != "" {
			c.Request.Header.Set("X-Org-ID", orgHeader)
		}
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{plant}, Org: model.Org{Path: orgPath}})
		if strings.Contains(path, "/drainage") {
			h.t27DrainProfile(c)
		} else {
			h.t27SupplyProfile(c)
		}
		return rec
	}
	for _, route := range []string{"/api/t27/profile/drainage", "/api/t27/profile/supply"} {
		rec := call(route, p1, orgs[0].Path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("缺省纵断面 %s status=%d body=%s", route, rec.Code, rec.Body.String())
		}
		var envelope map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		data, ok := envelope["data"].(map[string]any)
		if !ok {
			t.Fatalf("%s 响应缺少 data: %s", route, rec.Body.String())
		}
		if src, ok := data["source"].(string); !ok || src == "" {
			t.Fatalf("%s 缺少 data.source: %s", route, rec.Body.String())
		}
	}
	checks := []struct{ path, header string }{
		{fmt.Sprintf("/api/t27/profile/drainage?segId=%d", foreignDrain.ID), ""},
		{fmt.Sprintf("/api/t27/profile/drainage?manholeId=%d", foreignManhole.ID), ""},
		{fmt.Sprintf("/api/t27/profile/drainage?plantId=%d", p2), ""},
		{fmt.Sprintf("/api/t27/profile/supply?pipeId=%d", foreignSupply.ID), ""},
		{fmt.Sprintf("/api/t27/profile/supply?orgId=%d", orgs[1].ID), ""},
		{fmt.Sprintf("/api/t27/profile/supply?regionId=%d", orgs[1].ID), ""},
		{"/api/t27/profile/drainage", fmt.Sprint(orgs[1].ID)},
	}
	for _, check := range checks {
		rec := call(check.path, p1, orgs[0].Path, check.header)
		if rec.Code != http.StatusNotFound {
			t.Errorf("越权请求 %s X-Org-ID=%s 应为404，实际 %d: %s", check.path, check.header, rec.Code, rec.Body.String())
		}
	}
	if rec := call(fmt.Sprintf("/api/t27/profile/supply?regionId=%d", orgs[0].ID), p1, "/1/", ""); rec.Code != http.StatusOK {
		t.Fatalf("同域 regionId 查询供水纵断面失败: %d %s", rec.Code, rec.Body.String())
	}
}

func TestT27SupplyNoZeroHopsAndUniqueNodes(t *testing.T) {
	db := t27PipesTestDB(t)
	p1, p2 := t27SeedDrainFixture(t, db)
	var orgs []model.Org
	db.Order("id").Find(&orgs)
	sp1 := SupPlant{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "SP1", Name: "水厂甲", Lng: 120.59, Lat: 31.34}
	sp2 := SupPlant{SupOrgRef: SupOrgRef{PlantID: p2, OrgPath: orgs[1].Path}, Code: "SP2", Name: "水厂乙", Lng: 120.77, Lat: 31.34}
	if err := db.Create(&[]SupPlant{sp1, sp2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]SupDma{
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "D1", Name: "同区DMA", SupPlant: sp1.ID, Lng: 120.64, Lat: 31.30},
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "D2", Name: "同区DMA", SupPlant: sp1.ID, Lng: 120.70, Lat: 31.30},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]SupPumphouse{
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "PH1", Name: "重名二供泵房", Lng: 120.64, Lat: 31.30},
		{SupOrgRef: SupOrgRef{PlantID: p1, OrgPath: orgs[0].Path}, Code: "PH2", Name: "重名二供泵房", Lng: 120.75, Lat: 31.30},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := t27BuildSupply(db); err != nil {
		t.Fatal(err)
	}
	var pipes []SupPipe
	if err := db.Find(&pipes).Error; err != nil || len(pipes) == 0 {
		t.Fatalf("expected built supply pipes, err=%v len=%d", err, len(pipes))
	}
	seenNode := map[string][2]float64{}
	for _, pipe := range pipes {
		var pts [][2]float64
		if err := json.Unmarshal([]byte(pipe.PathJSON), &pts); err != nil || len(pts) < 2 {
			t.Fatalf("invalid pipe %s path: %v", pipe.Code, err)
		}
		for i := 0; i+1 < len(pts); i++ {
			if d := t27RoadDistance(t27RoadPoint{pts[i][0], pts[i][1]}, t27RoadPoint{pts[i+1][0], pts[i+1][1]}); d < 0.01 {
				t.Fatalf("pipe %s has zero hop at %d: %+v -> %+v", pipe.Code, i, pts[i], pts[i+1])
			}
		}
		for _, pair := range []struct {
			k  string
			pt [2]float64
		}{{pipe.FromNode, pts[0]}, {pipe.ToNode, pts[len(pts)-1]}} {
			if prev, ok := seenNode[fmt.Sprintf("%d:%s", pipe.SupPlantID, pair.k)]; ok {
				if d := t27RoadDistance(t27RoadPoint{prev[0], prev[1]}, t27RoadPoint{pair.pt[0], pair.pt[1]}); d > 2 {
					t.Fatalf("discontinuous node %s on plant %d: dist=%.2f", pair.k, pipe.SupPlantID, d)
				}
			} else {
				seenNode[fmt.Sprintf("%d:%s", pipe.SupPlantID, pair.k)] = pair.pt
			}
		}
	}
}
