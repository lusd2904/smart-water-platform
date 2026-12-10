package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// 构造独立测试库（含 2 个厂及全部基础与 2b 扩展表），用于路由全覆盖与 PlantIDs 权限隔离验证
func dr2bTestDB(t *testing.T) (*H, uint, uint) {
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
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&DrWaterlogPoint{}, &DrWaterlogReading{}, &DrFloodResource{}, &DrFloodLaunch{},
		&DrDispatchOrder{}, &DrRiverSection{}, &DrRiverReading{}, &AICamera{},
		&DrOverflowPriority{}, &DrPlantLink{}, &DrStorageCurve{},
	); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Hour)
	o1 := model.Org{Code: "P1", Name: "平江厂", Type: "plant", Path: "/1/2/", Lng: 120.62, Lat: 31.32}
	o2 := model.Org{Code: "P2", Name: "阳澄厂", Type: "plant", Path: "/1/3/", Lng: 120.75, Lat: 31.38}
	db.Create(&o1)
	db.Create(&o2)
	p1 := model.Plant{OrgID: o1.ID, Name: "平江污水厂", ShortName: "平江", Capacity: 12, Process: "AAO_DEEP", District: "姑苏区"}
	p2 := model.Plant{OrgID: o2.ID, Name: "阳澄污水厂", ShortName: "阳澄", Capacity: 8, Process: "MBR", District: "工业园区"}
	db.Create(&p1)
	db.Create(&p2)

	z1 := model.DrainZone{PlantID: p1.ID, Code: "Z1", Name: "平江片区", District: "姑苏区", AreaKm2: 12, Lng: 120.62, Lat: 31.32}
	z2 := model.DrainZone{PlantID: p2.ID, Code: "Z2", Name: "阳澄片区", District: "工业园区", AreaKm2: 9, Lng: 120.75, Lat: 31.38}
	db.Create(&z1)
	db.Create(&z2)

	// 检查井与管段
	mh1 := model.Manhole{PlantID: p1.ID, ZoneID: z1.ID, Code: "MH1", Kind: "WS", Lng: 120.62, Lat: 31.32, GroundEl: 4.0, Depth: 3.0, Road: "干将路", Status: "normal"}
	mh2 := model.Manhole{PlantID: p1.ID, ZoneID: z1.ID, Code: "MH2", Kind: "WS", Lng: 120.63, Lat: 31.32, GroundEl: 4.0, Depth: 3.2, Road: "人民路", Status: "normal"}
	mh3 := model.Manhole{PlantID: p2.ID, ZoneID: z2.ID, Code: "MH3", Kind: "YS", Lng: 120.75, Lat: 31.38, GroundEl: 3.8, Depth: 2.5, Road: "星湖街", Status: "missing_cover"}
	db.Create(&mh1)
	db.Create(&mh2)
	db.Create(&mh3)

	seg1 := model.PipeSegment{PlantID: p1.ID, ZoneID: z1.ID, Code: "SEG1", Kind: "WS", UpID: mh1.ID, DownID: mh2.ID, Lng1: mh1.Lng, Lat1: mh1.Lat, Lng2: mh2.Lng, Lat2: mh2.Lat, Diameter: 800, Length: 120, Slope: 1.5, PressureMain: true, CCTVGrade: 3, Defect: "破裂", SiltRatio: 28, Risk: 82, Road: "干将路"}
	seg2 := model.PipeSegment{PlantID: p2.ID, ZoneID: z2.ID, Code: "SEG2", Kind: "YS", UpID: mh3.ID, DownID: mh3.ID, Lng1: mh3.Lng, Lat1: mh3.Lat, Lng2: mh3.Lng + 0.001, Lat2: mh3.Lat, Diameter: 600, Length: 90, Slope: 1.2, CCTVGrade: 4, Defect: "沉积", SiltRatio: 35, Risk: 90, Road: "星湖街"}
	db.Create(&seg1)
	db.Create(&seg2)

	// 泵站与调蓄池
	ps1 := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh1.ID, Code: "BZ1", Name: "干将路泵站", Kind: "sewage", Capacity: 2400, PumpCount: 2, Lng: 120.62, Lat: 31.32, Status: "running", Level: 2.8}
	st1 := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh2.ID, Code: "TX1", Name: "平江调蓄池", Kind: "storage", Capacity: 12000, PumpCount: 2, Lng: 120.625, Lat: 31.321, Status: "running", Level: 2.2}
	ps2 := model.PumpStation{PlantID: p2.ID, ZoneID: z2.ID, ManholeID: mh3.ID, Code: "BZ2", Name: "阳澄泵站", Kind: "rain", Capacity: 5000, PumpCount: 3, Lng: 120.75, Lat: 31.38, Status: "fault", Level: 3.6}
	db.Create(&ps1)
	db.Create(&st1)
	db.Create(&ps2)

	d1 := model.Device{PlantID: p1.ID, StationID: ps1.ID, StationType: "pump", Code: "BZ1-SB01", Name: "1#泵", Category: "水泵", PowerKW: 37, Status: "running", Health: 88, RunHours: 12000}
	d2 := model.Device{PlantID: p2.ID, StationID: ps2.ID, StationType: "pump", Code: "BZ2-SB01", Name: "2#泵", Category: "水泵", PowerKW: 55, Status: "fault", Health: 68, RunHours: 18000}
	db.Create(&d1)
	db.Create(&d2)

	// 排口与排水户
	of1 := model.Outfall{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh2.ID, Code: "PK1", Kind: "cso", River: "外城河", Diameter: 1000, Lng: 120.631, Lat: 31.321, DryFlow: true, Status: "normal"}
	of2 := model.Outfall{PlantID: p2.ID, ZoneID: z2.ID, ManholeID: mh3.ID, Code: "PK2", Kind: "rain", River: "娄江", Diameter: 800, Lng: 120.752, Lat: 31.382, DryFlow: true, Status: "silted"}
	db.Create(&of1)
	db.Create(&of2)

	exp := now.AddDate(0, 0, -5)
	soon := now.AddDate(0, 0, 12)
	hh1 := model.Household{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh1.ID, Code: "HH1", Name: "平江精密厂", Industry: "工业", Level: "重点", Permit: "临期", PermitTo: &soon, DailyFlow: 420, Lng: 120.621, Lat: 31.319, Risk: "高"}
	hh2 := model.Household{PlantID: p2.ID, ZoneID: z2.ID, ManholeID: mh3.ID, Code: "HH2", Name: "阳澄大酒店", Industry: "餐饮", Level: "重点", Permit: "过期", PermitTo: &exp, DailyFlow: 200, Lng: 120.751, Lat: 31.379, Risk: "高"}
	db.Create(&hh1)
	db.Create(&hh2)

	// 监测点与读数
	mpRain := model.MonitorPoint{PlantID: p1.ID, Code: "YLZ1", Name: "平江雨量站", Kind: "rain", Target: "river", TargetID: 1, Unit: "mm/h", Limit: 30, Lng: 120.62, Lat: 31.32, Online: true, Last: 12}
	mpMh := model.MonitorPoint{PlantID: p1.ID, Code: "JWY1", Name: "干将路井液位", Kind: "level", Target: "manhole", TargetID: mh1.ID, Unit: "m", Limit: 2.2, Lng: 120.62, Lat: 31.32, Online: true, Last: 2.5}
	mpPump := model.MonitorPoint{PlantID: p1.ID, Code: "BZY1", Name: "泵站前池液位", Kind: "level", Target: "pump", TargetID: ps1.ID, Unit: "m", Limit: 3.8, Lng: 120.62, Lat: 31.32, Online: true, Last: 2.8}
	mpRain2 := model.MonitorPoint{PlantID: p2.ID, Code: "YLZ2", Name: "阳澄雨量站", Kind: "rain", Target: "river", TargetID: 2, Unit: "mm/h", Limit: 30, Lng: 120.75, Lat: 31.38, Online: true, Last: 40}
	db.Create(&mpRain)
	db.Create(&mpMh)
	db.Create(&mpPump)
	db.Create(&mpRain2)
	for i := 0; i < 24; i++ {
		ts := now.Add(-time.Duration(i) * time.Hour)
		db.Create(&model.MonitorReading{PointID: mpRain.ID, TS: ts, Value: 1.5})
		db.Create(&model.MonitorReading{PointID: mpMh.ID, TS: ts, Value: 2.4})
		db.Create(&model.MonitorReading{PointID: mpPump.ID, TS: ts, Value: 2.8})
	}

	// 河道断面、易涝点与应急资源
	sec1 := DrRiverSection{PlantID: p1.ID, Code: "DM1", River: "外城河", Name: "外城河平江断面", Lng: 120.635, Lat: 31.323, Target: 3}
	sec2 := DrRiverSection{PlantID: p2.ID, Code: "DM2", River: "娄江", Name: "娄江阳澄断面", Lng: 120.755, Lat: 31.385, Target: 4}
	db.Create(&sec1)
	db.Create(&sec2)
	db.Create(&DrRiverReading{SectionID: sec1.ID, TS: now, COD: 22.0, NH3: 1.2, TP: 0.18, DO: 4.5})
	db.Create(&DrRiverReading{SectionID: sec2.ID, TS: now, COD: 28.0, NH3: 1.4, TP: 0.25, DO: 3.5})

	wp1 := DrWaterlogPoint{PlantID: p1.ID, ZoneID: z1.ID, Code: "YL1", Name: "干将路下穿", Road: "干将路", Lng: 120.6205, Lat: 31.3205, HistMax: 35, PumpID: ps1.ID, PumpName: ps1.Name, Imperv: 0.85, Sens: 1.5}
	wp2 := DrWaterlogPoint{PlantID: p2.ID, ZoneID: z2.ID, Code: "YL2", Name: "星湖街立交", Road: "星湖街", Lng: 120.7505, Lat: 31.3805, HistMax: 40, PumpID: ps2.ID, PumpName: ps2.Name, Imperv: 0.9, Sens: 1.8}
	db.Create(&wp1)
	db.Create(&wp2)
	db.Create(&DrWaterlogReading{PointID: wp1.ID, TS: now, Depth: 12.0})
	db.Create(&DrWaterlogReading{PointID: wp2.ID, TS: now, Depth: 31.0})

	db.Create(&DrFloodResource{PlantID: p1.ID, Kind: "移动泵车", Name: "平江泵车1号", Qty: 1, Unit: "台", Status: "待命", Lng: 120.62, Lat: 31.32})
	db.Create(&DrFloodResource{PlantID: p2.ID, Kind: "抢险队伍", Name: "阳澄抢险队", Qty: 15, Unit: "人", Status: "待命", Lng: 120.75, Lat: 31.38})

	h := &H{DB: db}
	drFloodExtMigrate(h)
	drNetExtMigrate(h)
	drPumpExtMigrate(h)
	drOutfallExtMigrate(h)
	drTwinMigrate(h)
	return h, p1.ID, p2.ID
}

// 1. 纯函数测试：X37 偷排三类规则独立与并存触发
func TestDrIllegalRulesX37(t *testing.T) {
	// 水质突变单独触发
	r1, s1, _ := drEvalIllegalRules(drIllegalEvalIn{
		COD: 200, CODLimit: 500, CODNightRatio: 1.45,
		Conductivity: 800, CondBase: 800, Flow: 10, FlowBase: 10, Industry: "餐饮",
	})
	if len(r1) != 1 || r1[0] != "quality_spike" || s1 <= 0 {
		t.Fatalf("应仅触发 quality_spike，实际=%v 分数=%.1f", r1, s1)
	}
	// 电导突变单独触发（COD 正常，验证不单看 COD）
	r2, _, _ := drEvalIllegalRules(drIllegalEvalIn{
		COD: 180, CODLimit: 500, CODNightRatio: 1.0,
		Conductivity: 1700, CondBase: 800, CondSpikePct: 112, Flow: 10, FlowBase: 10, Industry: "工业",
	})
	if len(r2) != 1 || r2[0] != "cond_spike" {
		t.Fatalf("应仅触发 cond_spike，实际=%v", r2)
	}
	// 水量异常单独触发
	r3, _, _ := drEvalIllegalRules(drIllegalEvalIn{
		COD: 180, CODLimit: 500, CODNightRatio: 1.0,
		Conductivity: 800, CondBase: 800, Flow: 18, FlowBase: 10, NightFlowRatio: 42, Industry: "洗车",
	})
	if len(r3) != 1 || r3[0] != "flow_anomaly" {
		t.Fatalf("应仅触发 flow_anomaly，实际=%v", r3)
	}
	// 三类并发
	rAll, sAll, _ := drEvalIllegalRules(drIllegalEvalIn{
		COD: 700, CODLimit: 500, CODNightRatio: 1.7,
		Conductivity: 2400, CondBase: 900, CondSpikePct: 166,
		Flow: 25, FlowBase: 10, NightFlowRatio: 52, Industry: "工业", Permit: "过期",
	})
	if len(rAll) != 3 || sAll < 90 {
		t.Fatalf("应同时命中三类规则，实际=%v 分数=%.1f", rAll, sAll)
	}
}

// 2. 纯函数测试：N01 + X35 结构诊断（含环状管段与流向异常）
func TestDrDiagnoseTopologyN01X35(t *testing.T) {
	mhs := map[uint]netDiagMH{
		1: {ID: 1, GroundEl: 4.0, Depth: 3.0}, // invert=1.0
		2: {ID: 2, GroundEl: 4.0, Depth: 2.8}, // invert=1.2 (+0.2m -> 逆坡)
		3: {ID: 3, GroundEl: 4.0, Depth: 2.0}, // invert=2.0 (+0.8m -> 流向异常)
		4: {ID: 4, GroundEl: 4.0, Depth: 0.4}, // depth<0.7 -> 埋深异常
		5: {ID: 5, GroundEl: 4.0, Depth: 3.5},
		6: {ID: 6, GroundEl: 4.0, Depth: 3.8},
	}
	segs := []netDiagSeg{
		{ID: 1, Kind: "WS", UpID: 1, DownID: 2, Diameter: 800, Slope: 1.0, Road: "A路"},  // 逆坡(invert 1.0->1.2)
		{ID: 2, Kind: "WS", UpID: 2, DownID: 3, Diameter: 500, Slope: 1.0, Road: "B路"},  // 大管接小管(800->500) + 流向异常(invert 1.2->2.0)
		{ID: 3, Kind: "WS", UpID: 3, DownID: 1, Diameter: 500, Slope: 1.0, Road: "C路"},  // 环状管段(1-2-3-1闭合)
		{ID: 4, Kind: "YS", UpID: 4, DownID: 5, Diameter: 400, Slope: -0.5, Road: "D路"}, // 埋深异常 + 负坡度 + 孤立段(2段以下不连特殊节点)
	}
	cnt, _ := drDiagnoseTopology(segs, mhs, map[uint]bool{})
	for _, k := range []string{"reverse_slope", "big_to_small", "depth_abnormal", "isolated", "loop_ring", "flow_anomaly"} {
		if cnt[k] < 1 {
			t.Fatalf("诊断类 %s 期望至少检出 1 条，实际 counts=%v", k, cnt)
		}
	}
}

// 3. 纯函数测试：N05 RI/MI、X39 水质指纹、O04 GB3838 含 DO、O05 黑臭分级
func TestDrPureMetricsN05X39O04O05(t *testing.T) {
	rm := drCalcRIMI(4, "破裂", 1000, 35)
	if rm.DefectCode != "PL" || rm.Category != "结构性" || rm.RIGrade != "IV" {
		t.Fatalf("CJJ181 RI/MI 结果异常：%+v", rm)
	}
	fps := []DrWaterFingerprint{
		{Code: "FP-IND-EP", Industry: "工业", Name: "电镀", COD: 380, NH3: 24, Conductivity: 2850, PH: 5.2, Turbidity: 45, ORP: 190, TP: 2.8, TN: 42},
		{Code: "FP-DOM", Industry: "小区", Name: "生活", COD: 310, NH3: 32, Conductivity: 780, PH: 7.2, Turbidity: 78, ORP: -40, TP: 4.2, TN: 44},
	}
	ms := drMatchFingerprints(drWaterVec{COD: 400, NH3: 22, Conductivity: 2700, PH: 5.4, Turbidity: 50, ORP: 175, TP: 3.0, TN: 40}, fps)
	if len(ms) != 2 || ms[0].Code != "FP-IND-EP" || ms[0].Similarity <= ms[1].Similarity {
		t.Fatalf("指纹匹配顺序异常：%+v", ms)
	}

	// O04：COD/NH3/TP 均满足Ⅲ类，但 DO=4.2 < 5.0 必须判为不达标且超标因子含 DO
	cls, reach, over := drWaterClassGB3838(3, 18, 0.8, 0.15, 4.2)
	if reach || cls < 4 || len(over) != 1 || !strings.Contains(over[0], "DO") {
		t.Fatalf("GB3838 DO 判定失败：cls=%d reach=%v over=%v", cls, reach, over)
	}

	// O05：黑臭四指标分级边界
	if g, _ := drBlackOdorGrade(9, 4.0, 60, 2); g != "severe" {
		t.Fatalf("透明度<10cm 应判重度黑臭，得到 %s", g)
	}
	if g, _ := drBlackOdorGrade(20, 3.0, 60, 2); g != "mild" {
		t.Fatalf("透明度20cm 应判轻度黑臭，得到 %s", g)
	}
	if g, _ := drBlackOdorGrade(40, 5.5, 120, 1.0); g != "none" {
		t.Fatalf("四项正常应判不黑臭，得到 %s", g)
	}
}

// 4. 路由全覆盖 + PlantIDs 数据权限隔离 + dr_flood_launches 幂等补齐 + Y10 易涝点结构验证
func TestDr2bRoutesAndPlantIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, p1, _ := dr2bTestDB(t)

	// 验证 dr_flood_launches 已自动补齐演示场次且二次调用幂等
	var launchCntBefore int64
	h.DB.Model(&DrFloodLaunch{}).Count(&launchCntBefore)
	if launchCntBefore == 0 {
		t.Fatal("dr_flood_launches 应自动补齐演示场次")
	}
	drFloodExtMigrate(h)
	var launchCntAfter int64
	h.DB.Model(&DrFloodLaunch{}).Count(&launchCntAfter)
	if launchCntBefore != launchCntAfter {
		t.Fatalf("种子迁移不幂等：%d -> %d", launchCntBefore, launchCntAfter)
	}

	var scopeIDs []uint = []uint{p1}
	rTest := gin.New()
	grp := rTest.Group("/api/drainage", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, PlantIDs: scopeIDs})
		c.Next()
	})
	// 先注册 ext_drainage.go 中全部同级路由桩，校验与第 2b 批 20 个新路由零冲突
	noop := func(c *gin.Context) { c.Status(204) }
	grp.GET("/households/stats", noop)
	grp.GET("/households/:id/ai", noop)
	grp.GET("/outfalls/stats", noop)
	grp.GET("/outfalls/:id/trace", noop)
	grp.GET("/pumps/stats", noop)
	grp.GET("/pumps/:id/ops", noop)
	grp.GET("/pumps/energy/rank", noop)
	grp.GET("/network/health", noop)
	grp.GET("/rivers/sections", noop)
	grp.GET("/rivers/sections/:id/series", noop)
	grp.GET("/flood/overview", noop)
	grp.GET("/flood/launches", noop)
	grp.PATCH("/flood/launches/:batch", noop)

	// 注册全部第 2b 批新路由
	grp.GET("/twin/situation", h.drTwinSituation)
	grp.GET("/households/situation", h.drHouseholdSituation)
	grp.GET("/households/geo", h.drHouseholdsGeo)
	grp.GET("/network/analysis", h.drNetAnalysis)
	grp.GET("/network/diagnose", h.drNetDiagnose)
	grp.GET("/network/sensors", h.drNetSensors)
	grp.GET("/network/trace-ext/:id", h.drNetTraceExt)
	grp.GET("/network/fingerprints", h.drNetFingerprints)
	grp.GET("/pumps/:id/scada", h.drPumpScada)
	grp.GET("/pumps/overview-ext", h.drPumpOverviewExt)
	grp.GET("/outfalls/overview-ext", h.drOutfallOverviewExt)
	grp.GET("/outfalls/:id/detail", h.drOutfallDetail)
	grp.GET("/rivers/sections/:id/trace", h.drRiverSectionTrace)
	grp.GET("/flood/waterlog", h.drFloodWaterlog)
	grp.GET("/flood/waterlog/:id/manhole-series", h.drFloodManholeSeries)
	grp.GET("/flood/rain-grade", h.drFloodRainGrade)
	grp.GET("/flood/inundation", h.drFloodInundation)
	grp.GET("/flood/radar", h.drFloodRadar)
	grp.GET("/flood/typhoon", h.drFloodTyphoon)
	grp.GET("/flood/ops", h.drFloodOps)

	getJSON := func(path string) map[string]any {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		rTest.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("GET %s 返回状态 %d body=%s", path, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("GET %s JSON 解析失败: %v", path, err)
		}
		if code, _ := out["code"].(float64); code != 0 {
			t.Fatalf("GET %s 返回业务错误: %v", path, out)
		}
		return out["data"].(map[string]any)
	}

	// 检查所有第 2b 批接口可用并验证 PlantIDs 隔离（禁止出现 p2 的 "阳澄" 设施）
	paths := []string{
		"/api/drainage/twin/situation",
		"/api/drainage/households/situation",
		"/api/drainage/households/geo",
		"/api/drainage/network/analysis",
		"/api/drainage/network/diagnose",
		"/api/drainage/network/sensors",
		"/api/drainage/network/trace-ext/1",
		"/api/drainage/network/fingerprints",
		"/api/drainage/pumps/1/scada",
		"/api/drainage/pumps/overview-ext",
		"/api/drainage/outfalls/overview-ext",
		"/api/drainage/outfalls/1/detail",
		"/api/drainage/rivers/sections/1/trace",
		"/api/drainage/flood/waterlog",
		"/api/drainage/flood/waterlog/1/manhole-series",
		"/api/drainage/flood/rain-grade",
		"/api/drainage/flood/inundation?rain=50&hours=2",
		"/api/drainage/flood/radar",
		"/api/drainage/flood/typhoon",
		"/api/drainage/flood/ops",
	}
	for _, p := range paths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		w := httptest.NewRecorder()
		rTest.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("GET %s 状态 %d: %s", p, w.Code, w.Body.String())
		}
		body := w.Body.String()
		if strings.Contains(body, "阳澄") || strings.Contains(body, "YL2") || strings.Contains(body, "PK2") || strings.Contains(body, "SEG2") {
			t.Fatalf("GET %s 越权泄露了 Plant2 数据: %s", p, body)
		}
	}

	// 校验供第 4 批水利联排使用的易涝点接口结构与 F01 国标字段
	wl := getJSON("/api/drainage/flood/waterlog")
	pts := wl["points"].([]any)
	if len(pts) != 1 {
		t.Fatalf("仅权限 Plant1 时易涝点应为 1 个，得到 %d", len(pts))
	}
	pt0 := pts[0].(map[string]any)
	if pt0["stopDrainLevelM"] == nil || pt0["river"] == nil || pt0["manhole"] == nil || pt0["camera"] == nil {
		t.Fatalf("易涝点快照缺少 Y10/X36/F02 必需字段: %v", pt0)
	}

	rg := getJSON("/api/drainage/flood/rain-grade")
	if rg["standard"] != hydRainStandard {
		t.Fatalf("降雨等级标准不符：%v", rg["standard"])
	}

	// 校验越权访问 Plant2 单项资源返回 404
	for _, forbid := range []string{"/api/drainage/pumps/3/scada", "/api/drainage/outfalls/2/detail", "/api/drainage/rivers/sections/2/trace", "/api/drainage/flood/waterlog/2/manhole-series"} {
		req := httptest.NewRequest(http.MethodGet, forbid, nil)
		w := httptest.NewRecorder()
		rTest.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if c, _ := out["code"].(float64); c == 0 {
			t.Fatalf("越权访问 %s 应被拦截，却返回成功", forbid)
		}
	}

	// 空 PlantIDs 不应产生 SQL IN () 语法错误
	scopeIDs = nil
	for _, p := range []string{
		"/api/drainage/twin/situation",
		"/api/drainage/households/situation",
		"/api/drainage/network/analysis",
		"/api/drainage/pumps/overview-ext",
		"/api/drainage/outfalls/overview-ext",
		"/api/drainage/flood/waterlog",
		"/api/drainage/flood/ops",
	} {
		getJSON(p)
	}
}
