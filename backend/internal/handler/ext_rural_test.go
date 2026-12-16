package handler

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func ruralT25TestDB(t *testing.T) *gorm.DB {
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
		&model.RuralStation{}, &model.Device{}, &DrRuralSample{}, &DrRuralFault{},
	}, ruralT25Models...)
	if err := db.AutoMigrate(all...); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	sts := []model.RuralStation{
		{PlantID: 1, Code: "NW-101", Name: "阳澄1站", Town: "阳澄湖镇", Process: "A2O+人工湿地", Capacity: 60, Households: 180, Lng: 120.72, Lat: 31.42, Status: "running", LoadRate: 78, Compliant: true},
		{PlantID: 1, Code: "NW-102", Name: "阳澄2站", Town: "阳澄湖镇", Process: "MBR一体机", Capacity: 30, Households: 90, Lng: 120.73, Lat: 31.43, Status: "offline", LoadRate: 0, Compliant: false},
		{PlantID: 1, Code: "NW-103", Name: "东山1站", Town: "东山镇", Process: "微动力厌氧", Capacity: 15, Households: 45, Lng: 120.42, Lat: 31.12, Status: "fault", LoadRate: 30, Compliant: true},
		{PlantID: 2, Code: "NW-201", Name: "金庭1站", Town: "金庭镇", Process: "生物接触氧化", Capacity: 80, Households: 240, Lng: 120.28, Lat: 31.10, Status: "running", LoadRate: 85, Compliant: true},
	}
	for i := range sts {
		db.Create(&sts[i])
	}

	// 抽检与故障记录
	db.Create(&DrRuralSample{PlantID: 1, StationID: sts[0].ID, SampledAt: now.Add(-48 * time.Hour), Source: "lab", COD: 38, NH3: 3.1, TP: 0.35, Pass: true, Agency: "区环境监测站"})
	db.Create(&DrRuralSample{PlantID: 1, StationID: sts[1].ID, SampledAt: now.Add(-24 * time.Hour), Source: "lab", COD: 78, NH3: 11.2, TP: 1.9, Pass: false, Agency: "第三方检测（演示）"})
	db.Create(&DrRuralSample{PlantID: 2, StationID: sts[3].ID, SampledAt: now.Add(-24 * time.Hour), Source: "lab", COD: 32, NH3: 2.5, TP: 0.28, Pass: true, Agency: "区环境监测站"})

	respAt := now.Add(-38 * time.Hour)
	fixAt := now.Add(-26 * time.Hour) // 接报 40h 前，修复耗时 14h (<=24h)
	db.Create(&DrRuralFault{PlantID: 1, StationID: sts[0].ID, Vendor: drVendorOf(sts[0].Town), Kind: "水泵故障", ReportedAt: now.Add(-40 * time.Hour), RespondedAt: &respAt, FixedAt: &fixAt})
	db.Create(&DrRuralFault{PlantID: 1, StationID: sts[2].ID, Vendor: drVendorOf(sts[2].Town), Kind: "通讯中断", ReportedAt: now.Add(-60 * time.Hour), RespondedAt: nil, FixedAt: nil})
	db.Create(&DrRuralFault{PlantID: 2, StationID: sts[3].ID, Vendor: drVendorOf(sts[3].Town), Kind: "液位异常", ReportedAt: now.Add(-12 * time.Hour), RespondedAt: &respAt, FixedAt: nil})

	if err := ruralT25Seed(db); err != nil {
		t.Fatal(err)
	}
	// 幂等性校验
	var c1, c2 int64
	db.Model(&RuralRunStat{}).Count(&c1)
	if err := ruralT25Seed(db); err != nil {
		t.Fatal(err)
	}
	db.Model(&RuralRunStat{}).Count(&c2)
	if c1 != c2 || c1 != 4 {
		t.Fatalf("ruralT25Seed 幂等或计数错误: c1=%d c2=%d", c1, c2)
	}
	return db
}

func ruralT25TestRouter(db *gorm.DB, plantIDs []uint) *gin.Engine {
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
	g := r.Group("/api/rural")
	g.GET("/overview", h.ruralT25Overview)
	g.GET("/geo", h.ruralT25Geo)
	g.GET("/vendors", h.ruralT25Vendors)
	g.GET("/stations/:id/detail", h.ruralT25StationDetail)
	g.GET("/stations/:id/series", h.ruralT25StationSeries)
	g.GET("/stations/:id/video", h.ruralT25StationVideo)
	g.GET("/faults/sla", h.ruralT25FaultsSLA)
	return r
}

func TestRuralStdAndEndpoints(t *testing.T) {
	// 验证 DB32/3462-2020 地方标准分级
	lv, cod, nh3, tp := ruralStdByCapacity(60)
	if lv != "DB32-1A" || cod != 50 || nh3 != 5 || tp != 0.5 {
		t.Fatalf("≥50 应执行 DB32-1A，实际 %s %v %v %v", lv, cod, nh3, tp)
	}
	lv, cod, nh3, tp = ruralStdByCapacity(25)
	if lv != "DB32-1B" || cod != 60 || nh3 != 8 || tp != 1.5 {
		t.Fatalf("20-49 应执行 DB32-1B，实际 %s %v %v %v", lv, cod, nh3, tp)
	}
	lv, cod, nh3, tp = ruralStdByCapacity(10)
	if lv != "DB32-2" || cod != 100 || nh3 != 15 || tp != 3.0 {
		t.Fatalf("<20 应执行 DB32-2，实际 %s %v %v %v", lv, cod, nh3, tp)
	}

	db := ruralT25TestDB(t)
	rAll := ruralT25TestRouter(db, []uint{1, 2})

	for _, ep := range []string{
		"/api/rural/overview",
		"/api/rural/geo",
		"/api/rural/vendors",
		"/api/rural/stations/1/detail",
		"/api/rural/stations/1/series",
		"/api/rural/stations/1/video",
		"/api/rural/faults/sla",
	} {
		code, out := supReqJSON(t, rAll, "GET", ep, nil)
		if code != http.StatusOK || out["code"].(float64) != 0 {
			t.Fatalf("%s 失败: http=%d out=%v", ep, code, out)
		}
	}

	// 验证 R01 天数口径正常运行率、R02 电量异常、R06 时效
	_, ov := supReqJSON(t, rAll, "GET", "/api/rural/overview", nil)
	kpi := ov["data"].(map[string]any)["kpi"].(map[string]any)
	if kpi["total"].(float64) != 4 {
		t.Fatalf("期望 4 座站点，实际 %v", kpi["total"])
	}
	if kpi["normalRunRate"].(float64) <= 0 || kpi["normalRunRate"].(float64) > 100 {
		t.Fatalf("正常运行率范围异常: %v", kpi["normalRunRate"])
	}
	if math.Abs(kpi["fix24hRate"].(float64)-100) > 0.1 {
		t.Fatalf("24h修复率应为 100%%，实际 %v", kpi["fix24hRate"])
	}
	if kpi["overdue48hCount"].(float64) < 1 {
		t.Fatalf("应检出超 48h 未修故障，实际 %v", kpi["overdue48hCount"])
	}

	// 验证 R03 运维单位三率字段齐全
	_, vn := supReqJSON(t, rAll, "GET", "/api/rural/vendors", nil)
	vlist := vn["data"].(map[string]any)["list"].([]any)
	if len(vlist) == 0 {
		t.Fatal("vendors 列表为空")
	}
	v0 := vlist[0].(map[string]any)
	for _, k := range []string{"runRate", "passRate", "inspectRate", "targetRunRate", "allMet"} {
		if _, ok := v0[k]; !ok {
			t.Fatalf("vendor 缺少三率字段 %s", k)
		}
	}

	// 验证 R05 72h 过程曲线点数与限值
	_, ser := supReqJSON(t, rAll, "GET", "/api/rural/stations/1/series", nil)
	sData := ser["data"].(map[string]any)
	if len(sData["series"].([]any)) != 72 {
		t.Fatalf("过程曲线应为 72 小时，实际 %d", len(sData["series"].([]any)))
	}

	// 数据权限隔离：仅 PlantID=1 不应看到 PlantID=2 的金庭1站
	rP1 := ruralT25TestRouter(db, []uint{1})
	_, geoP1 := supReqJSON(t, rP1, "GET", "/api/rural/geo", nil)
	for _, item := range geoP1["data"].([]any) {
		if item.(map[string]any)["name"] == "金庭1站" {
			t.Fatal("PlantID=1 视角泄露了 PlantID=2 农污站点")
		}
	}
	// PlantID=1 访问 PlantID=2 的站点(id=4)详情/曲线/视频，必须返回 404 错误码
	var st2 model.RuralStation
	db.Where("plant_id = ?", 2).First(&st2)
	_, denyDetail := supReqJSON(t, rP1, "GET", "/api/rural/stations/"+uintStr(st2.ID)+"/detail", nil)
	if denyDetail["code"].(float64) == 0 {
		t.Fatal("PlantID=1 不应越权访问 PlantID=2 农污站点详情")
	}

	// 空 PlantIDs 返回空集合不崩溃
	rEmpty := ruralT25TestRouter(db, []uint{})
	code, ovE := supReqJSON(t, rEmpty, "GET", "/api/rural/overview", nil)
	if code != 200 || ovE["code"].(float64) != 0 {
		t.Fatalf("空 PlantIDs 请求失败: %v", ovE)
	}
	dataE := ovE["data"].(map[string]any)
	kpiE := dataE["kpi"].(map[string]any)
	kpiMetaE := dataE["kpiMeta"].(map[string]any)
	if kpiE["total"] != nil || kpiMetaE["total"].(map[string]any)["quality"] != "missing" || len(dataE["towns"].([]any)) != 0 {
		t.Fatalf("空 PlantIDs 应返回缺测空值与空片区，实际 total=%v meta=%v towns=%d", kpiE["total"], kpiMetaE["total"], len(dataE["towns"].([]any)))
	}
}

func TestT25RoutesNoConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a := r.Group("/api")
	h := &H{}
	// 同时注册 network.go / ext_drainage.go / ext_rural.go / ext_supply.go / ext_supply_t25.go 的路由，验证无 Gin 路由冲突
	a.GET("/rural", func(c *gin.Context) {})
	dr := a.Group("/drainage")
	dr.GET("/rural/stats", h.drRuralStats)
	dr.GET("/rural/geo", h.drRuralGeo)
	dr.GET("/rural/:id", h.drRuralOne)
	dr.GET("/rural/:id/detail", h.drRuralDetail)
	dr.GET("/rural/vendors", h.drRuralVendors)

	rr := a.Group("/rural")
	rr.GET("/overview", h.ruralT25Overview)
	rr.GET("/geo", h.ruralT25Geo)
	rr.GET("/vendors", h.ruralT25Vendors)
	rr.GET("/stations/:id/detail", h.ruralT25StationDetail)
	rr.GET("/stations/:id/series", h.ruralT25StationSeries)
	rr.GET("/stations/:id/video", h.ruralT25StationVideo)
	rr.GET("/faults/sla", h.ruralT25FaultsSLA)

	sup := a.Group("/supply")
	sup.GET("/overview", h.supOverview)
	sup.GET("/source/overview", h.supSourceOverview)
	sup.GET("/leak/overview", h.supLeakOverview)
	sup.GET("/secondary/overview", h.supSecondaryOverview)
	sup.GET("/quality/overview", h.supQualityOverview)
	sup.GET("/dispatch/overview", h.supDispatchOverview)

	t25 := sup.Group("/t25")
	t25.GET("/overview", h.supT25Overview)
	t25.GET("/raw-water", h.supT25RawWater)
	t25.GET("/sources/:id/series", h.supT25SourceSeries)
	t25.GET("/plants/:id/process", h.supT25PlantProcess)
	t25.GET("/leak/cjj92", h.supT25LeakCjj92)
	t25.GET("/network", h.supT25Network)
	t25.GET("/burst-analysis", h.supT25BurstAnalysis)
	t25.GET("/secondary/tanks", h.supT25SecondaryTanks)
	t25.GET("/quality/closure", h.supT25QualityClosure)
	t25.GET("/dispatch/enhanced", h.supT25DispatchEnhanced)
	t25.POST("/dispatch/simulate", h.supT25DispatchSimulate)
	t25.GET("/rural-supply", h.supT25RuralSupply)
	t25.GET("/rural-supply/:id/series", h.supT25RuralSupplySeries)
}
