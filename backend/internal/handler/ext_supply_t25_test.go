package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func supT25TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	all := append([]any{
		&SupSource{}, &SupPlant{}, &SupDma{}, &SupLeakOrder{}, &SupPumphouse{}, &SupQualityPoint{}, &SupDispatchOrder{},
	}, supT25Models...)
	if err := db.AutoMigrate(all...); err != nil {
		t.Fatal(err)
	}

	// 造两个不同 PlantID 的基础供水资产以验证 PlantIDs 过滤隔离
	s1 := SupSource{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SY-1", Name: "阳澄湖水源", Kind: "湖库", Capacity: 30, Level: 3.2, LowLevel: 2.2, WaterClass: 2, NH3: 0.12, CODMn: 3.1, Algae: 900, Lng: 120.72, Lat: 31.42}
	s1b := SupSource{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SY-1B", Name: "阳澄备用水源", Kind: "应急备用", Capacity: 10, Level: 3.0, LowLevel: 2.0, WaterClass: 3, NH3: 0.25, CODMn: 3.8, Algae: 1200, Lng: 120.75, Lat: 31.40}
	s2 := SupSource{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "SY-2", Name: "太湖水源", Kind: "湖库", Capacity: 40, Level: 3.4, LowLevel: 2.2, WaterClass: 2, NH3: 0.10, CODMn: 2.9, Algae: 1800, Lng: 120.48, Lat: 31.22}
	db.Create(&s1)
	db.Create(&s1b)
	db.Create(&s2)

	p1 := SupPlant{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SC-1", Name: "相城水厂", SourceID: s1.ID, SourceName: s1.Name, Capacity: 20, Process: "常规+臭氧活性炭", OutTurb: 0.12, OutCl: 0.62, OutPH: 7.3, OutPress: 0.40, TankM3: 24000, Pumps: 5, PumpsOn: 4, Lng: 120.66, Lat: 31.38}
	p2 := SupPlant{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "SC-2", Name: "太湖水厂", SourceID: s2.ID, SourceName: s2.Name, Capacity: 25, Process: "常规+超滤", OutTurb: 0.15, OutCl: 0.58, OutPH: 7.4, OutPress: 0.42, TankM3: 30000, Pumps: 6, PumpsOn: 4, Lng: 120.52, Lat: 31.26}
	db.Create(&p1)
	db.Create(&p2)

	d1 := SupDma{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "DMA-1-1", Name: "相城老城", Grade: 2, SupPlant: p1.ID, Users: 12000, PipeKm: 42, Legit: 18000, Leak: 85, Apparent: 0.02, Press: 0.32, Lng: 120.64, Lat: 31.36}
	d2 := SupDma{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "DMA-1-2", Name: "相城高铁", Grade: 3, SupPlant: p1.ID, Users: 9500, PipeKm: 35, Legit: 14000, Leak: 38, Apparent: 0.018, Press: 0.34, Lng: 120.69, Lat: 31.40}
	d3 := SupDma{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "DMA-2-1", Name: "木渎中心", Grade: 2, SupPlant: p2.ID, Users: 15000, PipeKm: 56, Legit: 22000, Leak: 110, Apparent: 0.025, Press: 0.30, Lng: 120.54, Lat: 31.25}
	db.Create(&d1)
	db.Create(&d2)
	db.Create(&d3)

	ph1 := SupPumphouse{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "EG-1", Name: "相城花苑二供", Mode: "水箱+变频", Households: 1200, Status: "running", InP: 0.22, SetP: 0.46, Tank: 76, Cl: 0.18, Turb: 0.22, LastClean: "2026-04-01", Door: "closed", Lng: 120.65, Lat: 31.37}
	ph2 := SupPumphouse{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "EG-2", Name: "木渎名邸二供", Mode: "变频", Households: 900, Status: "fault", InP: 0.20, SetP: 0.44, Tank: 72, Cl: 0.03, Turb: 0.28, LastClean: "2026-11-15", Door: "open", Lng: 120.53, Lat: 31.24}
	db.Create(&ph1)
	db.Create(&ph2)

	q1 := SupQualityPoint{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/10/"}, Code: "SZ-1", Name: "相城末梢1", Kind: "tap", Cl: 0.035, Turb: 0.25, PH: 7.3, Lng: 120.63, Lat: 31.35}
	q2 := SupQualityPoint{SupOrgRef: SupOrgRef{PlantID: 2, OrgPath: "/1/3/20/"}, Code: "SZ-2", Name: "木渎末梢2", Kind: "tap", Cl: 0.15, Turb: 0.21, PH: 7.4, Lng: 120.55, Lat: 31.27}
	db.Create(&q1)
	db.Create(&q2)

	if err := supT25Seed(db); err != nil {
		t.Fatal(err)
	}
	// 幂等性校验：再调用一次不得报错或翻倍
	var before int64
	db.Model(&SupPipe{}).Count(&before)
	if err := supT25Seed(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&SupPipe{}).Count(&after)
	if before != after || before == 0 {
		t.Fatalf("supT25Seed 幂等或造数失败: before=%d after=%d", before, after)
	}
	return db
}

func supT25TestRouter(db *gorm.DB, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   1,
			Role:     "admin",
			RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: 1}, Name: "测试组织", Type: "group", Path: "/1/"},
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h := &H{DB: db}
	g := r.Group("/api/supply/t25")
	g.GET("/overview", h.supT25Overview)
	g.GET("/raw-water", h.supT25RawWater)
	g.GET("/sources/:id/series", h.supT25SourceSeries)
	g.GET("/plants/:id/process", h.supT25PlantProcess)
	g.GET("/leak/cjj92", h.supT25LeakCjj92)
	g.GET("/network", h.supT25Network)
	g.GET("/burst-analysis", h.supT25BurstAnalysis)
	g.GET("/secondary/tanks", h.supT25SecondaryTanks)
	g.GET("/quality/closure", h.supT25QualityClosure)
	g.GET("/dispatch/enhanced", h.supT25DispatchEnhanced)
	g.POST("/dispatch/simulate", h.supT25DispatchSimulate)
	g.GET("/rural-supply", h.supT25RuralSupply)
	g.GET("/rural-supply/:id/series", h.supT25RuralSupplySeries)
	return r
}

func supReqJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 响应非 JSON: %v (%s)", method, url, err, w.Body.String())
	}
	return w.Code, out
}

func TestSupCalcCjj92AndGb5749(t *testing.T) {
	// CJJ 92-2016: 供水 10000，售水 8600，免费注册 200（注册=8800 → RWL=12%）
	// 修正合计 2.4%（RBL=9.6% ≤10% 一级），水平衡分量闭合校验
	res := calcCjj92(10000, 8600, 200, 150, 180, 70, 1.0, 0.8, 0.6, 0.0)
	if math.Abs(res.NrwPct-14.0) > 0.01 {
		t.Fatalf("产销差应为 14.0%%，实际 %v", res.NrwPct)
	}
	if math.Abs(res.RwlPct-12.0) > 0.01 {
		t.Fatalf("RWL 应为 12.0%%，实际 %v", res.RwlPct)
	}
	if math.Abs(res.RblPct-9.6) > 0.01 || res.Grade != "一级" {
		t.Fatalf("RBL 应为 9.6%% 且一级，实际 %v (%s)", res.RblPct, res.Grade)
	}
	sum := res.SalesM3d + res.FreeAuthM3d + res.ApparentLossM3d + res.FreeUnmeteredM3d + res.RealLossM3d
	if math.Abs(sum-res.SupplyM3d) > 0.2 {
		t.Fatalf("水平衡不闭合：sum=%v supply=%v", sum, res.SupplyM3d)
	}

	// 二级与未达标边界
	r2 := calcCjj92(10000, 8400, 200, 100, 200, 100, 1.0, 0.8, 0.7, 0)
	if r2.Grade != "二级" {
		t.Fatalf("RBL=%v 应为二级，实际 %s", r2.RblPct, r2.Grade)
	}
	r3 := calcCjj92(10000, 8000, 100, 100, 200, 100, 0.5, 0.5, 0.5, 0)
	if r3.Grade != "未达标" {
		t.Fatalf("RBL=%v 应为未达标，实际 %s", r3.RblPct, r3.Grade)
	}

	// GB 5749 出厂判定
	if !isGb5749FactoryPass(0.35, 32, 0.15, 7.2) {
		t.Fatal("合格出厂水不应判定失败")
	}
	if isGb5749FactoryPass(0.25, 35, 0.15, 7.2) {
		t.Fatal("出厂游离氯 <0.30 应判定不合格")
	}
	if isGb5749FactoryPass(0.50, 25, 0.15, 7.2) {
		t.Fatal("接触时间 <30min 应判定不合格")
	}
}

func TestSupT25EndpointsAndPlantScope(t *testing.T) {
	db := supT25TestDB(t)
	rAll := supT25TestRouter(db, []uint{1, 2})

	endpoints := []string{
		"/api/supply/t25/overview",
		"/api/supply/t25/raw-water",
		"/api/supply/t25/sources/1/series",
		"/api/supply/t25/plants/1/process",
		"/api/supply/t25/leak/cjj92",
		"/api/supply/t25/network",
		"/api/supply/t25/burst-analysis",
		"/api/supply/t25/secondary/tanks",
		"/api/supply/t25/quality/closure",
		"/api/supply/t25/dispatch/enhanced",
		"/api/supply/t25/rural-supply",
	}
	for _, ep := range endpoints {
		code, out := supReqJSON(t, rAll, "GET", ep, nil)
		if code != http.StatusOK || out["code"].(float64) != 0 {
			t.Fatalf("%s 失败: http=%d body=%v", ep, code, out)
		}
	}

	// 验证农村供水曲线、爆管指定 pipeId、只读调度模拟
	var rs SupRuralStation
	db.Where("plant_id = ?", 1).First(&rs)
	code, rsOut := supReqJSON(t, rAll, "GET", "/api/supply/t25/rural-supply/"+uintStr(rs.ID)+"/series", nil)
	if code != 200 || rsOut["code"].(float64) != 0 {
		t.Fatalf("rural-supply series 失败: %v", rsOut)
	}

	var pipe1 SupPipe
	db.Where("plant_id = ?", 1).First(&pipe1)
	code, ba := supReqJSON(t, rAll, "GET", "/api/supply/t25/burst-analysis?pipeId="+uintStr(pipe1.ID), nil)
	if code != 200 || ba["code"].(float64) != 0 {
		t.Fatalf("burst-analysis 失败: %v", ba)
	}
	baData := ba["data"].(map[string]any)
	if baData["readOnly"] != true {
		t.Fatal("爆管分析必须标记 readOnly")
	}

	code, sim := supReqJSON(t, rAll, "POST", "/api/supply/t25/dispatch/simulate", map[string]any{
		"mode": "simulate", "pressDeltaMpa": 0.02, "valleyCutPump": true, "useBackupSource": true, "backupRatioPct": 20,
	})
	if code != 200 || sim["code"].(float64) != 0 {
		t.Fatalf("dispatch/simulate 失败: %v", sim)
	}
	simData := sim["data"].(map[string]any)
	if simData["readOnly"] != true || simData["persisted"] != false {
		t.Fatal("dispatch/simulate 必须为只读且不落库")
	}

	// 数据权限隔离验证：仅 PlantID=1 时绝不返回 PlantID=2 的对象，且越权单点返回 404
	rP1 := supT25TestRouter(db, []uint{1})
	_, rawP1 := supReqJSON(t, rP1, "GET", "/api/supply/t25/raw-water", nil)
	srcs := rawP1["data"].(map[string]any)["sources"].([]any)
	for _, it := range srcs {
		if it.(map[string]any)["name"] == "太湖水源" {
			t.Fatal("PlantID=1 视角泄露了 PlantID=2 的太湖水源")
		}
	}
	_, leakP1 := supReqJSON(t, rP1, "GET", "/api/supply/t25/leak/cjj92", nil)
	for _, it := range leakP1["data"].(map[string]any)["dmas"].([]any) {
		if it.(map[string]any)["name"] == "木渎中心" {
			t.Fatal("PlantID=1 视角泄露了 PlantID=2 的 DMA")
		}
	}
	// Plant 1 试图查询 Plant 2 的水厂(id=2)、农村水站或管段，均应被拒
	var p2 SupPlant
	db.Where("plant_id = ?", 2).First(&p2)
	_, denyPlant := supReqJSON(t, rP1, "GET", "/api/supply/t25/plants/"+uintStr(p2.ID)+"/process", nil)
	if denyPlant["code"].(float64) == 0 {
		t.Fatal("PlantID=1 不应访问 PlantID=2 水厂工艺")
	}

	// 空 PlantIDs 返回空集合不报错
	rEmpty := supT25TestRouter(db, []uint{})
	code, ovEmpty := supReqJSON(t, rEmpty, "GET", "/api/supply/t25/network", nil)
	if code != 200 || ovEmpty["code"].(float64) != 0 {
		t.Fatalf("空 PlantIDs 请求失败: %v", ovEmpty)
	}
	if len(ovEmpty["data"].(map[string]any)["pipes"].([]any)) != 0 {
		t.Fatal("空 PlantIDs 应返回 0 条管段")
	}
}

func uintStr(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
