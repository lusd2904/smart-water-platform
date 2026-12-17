package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPolishDrainageDemoDataIdempotentAndFresh(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:polish_drainage_idempotent?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&IotProduct{}, &IotDevice{}, &t29i7IotPointLatest{}, &model.MonitorPoint{}, &model.RuralStation{}, &DrRuralSample{}); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := db.Create(&IotProduct{Key: "dr-demo", Category: "drainage"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "dr-demo-1", ProductKey: "dr-demo", Online: true, LastSeen: &stale}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "dr-demo-offline", ProductKey: "dr-demo", Online: false, LastSeen: &stale}).Error; err != nil {
		t.Fatal(err)
	}
	value := 12.0
	if err := db.Create(&t29i7IotPointLatest{PointID: 4, PlantID: 1, PointCode: "dr-point", IotCode: "dr-demo-1", PropCode: "level", Value: &value, Q: 0, DevTS: &stale, RecvTS: stale, Source: "mqtt"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RuralStation{Base: model.Base{ID: 9}, PlantID: 1, Code: "rural-9", Status: "running", Compliant: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&DrRuralSample{PlantID: 1, StationID: 9, SampledAt: stale, Source: "seed", COD: 33, NH3: 2, TP: 0.3, Pass: true}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := PolishDrainageDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	var online, offline IotDevice
	if err := db.Where("iot_code = ?", "dr-demo-1").First(&online).Error; err != nil {
		t.Fatal(err)
	}
	if online.LastSeen == nil || time.Since(*online.LastSeen) > time.Minute {
		t.Fatalf("online device timestamp not refreshed: %+v", online.LastSeen)
	}
	if err := db.Where("iot_code = ?", "dr-demo-offline").First(&offline).Error; err != nil {
		t.Fatal(err)
	}
	if offline.Online || offline.LastSeen == nil || !offline.LastSeen.Equal(stale) {
		t.Fatalf("offline device changed: %+v", offline)
	}
	var latest t29i7IotPointLatest
	if err := db.First(&latest, "point_id = ?", 4).Error; err != nil {
		t.Fatal(err)
	}
	if latest.DevTS == nil || time.Since(*latest.DevTS) > time.Minute || time.Since(latest.RecvTS) > time.Minute {
		t.Fatalf("latest point not refreshed: %+v", latest)
	}
	var samples int64
	if err := db.Model(&DrRuralSample{}).Where("station_id = ?", 9).Count(&samples).Error; err != nil {
		t.Fatal(err)
	}
	if samples != 1 {
		t.Fatalf("expected one idempotently refreshed sample, got %d", samples)
	}
	var sample DrRuralSample
	if err := db.First(&sample, "station_id = ?", 9).Error; err != nil {
		t.Fatal(err)
	}
	if time.Since(sample.SampledAt) > time.Minute {
		t.Fatalf("sample timestamp not refreshed: %v", sample.SampledAt)
	}
}

func TestPolishDrainageDemoDataConcurrent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:polish_drainage_concurrent?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.RuralStation{}, &DrRuralSample{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RuralStation{Base: model.Base{ID: 21}, PlantID: 1, Code: "rural-21", Status: "running", Compliant: true}).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := 0; i < cap(errCh); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errCh <- PolishDrainageDemoData(db) }()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Model(&DrRuralSample{}).Where("station_id = ?", 21).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("concurrent polish inserted duplicate samples: %d", count)
	}
}

func polishDrainageFullTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&DrPumpEnv{}, &DrOverflowEvent{}, &DrStorageCurve{}, &DrCrossConnect{}, &DrPipeSensor{}, &DrWaterFingerprint{},
		&t29dr4PumpMeter{}, &IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &t29i7IotPointLatest{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func polishDrainageGet(t *testing.T, plantIDs []uint, handlerFn func(*gin.Context), path string) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, path, nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: plantIDs})
	handlerFn(c)
	var body struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || body.Code != 0 {
		t.Fatalf("GET %s failed: http=%d body=%s err=%v", path, w.Code, w.Body.String(), err)
	}
	return body.Data
}

func TestPolishDrainageDemoDataEmptyDBPreservesMissingSemantics(t *testing.T) {
	db := polishDrainageFullTestDB(t)

	for i := 0; i < 2; i++ {
		if err := PolishDrainageDemoData(db); err != nil {
			t.Fatalf("PolishDrainageDemoData on empty DB failed: %v", err)
		}
	}

	for _, check := range []struct {
		name string
		mdl  any
	}{
		{"iot_product", &IotProduct{}},
		{"iot_property", &IotProperty{}},
		{"iot_device", &IotDevice{}},
		{"iot_bind", &IotBind{}},
		{"iot_point_latest", &t29i7IotPointLatest{}},
		{"monitor_points", &model.MonitorPoint{}},
		{"pump_stations", &model.PumpStation{}},
		{"drain_zones", &model.DrainZone{}},
		{"dr_pump_meter_windows", &t29dr4PumpMeter{}},
	} {
		var cnt int64
		if err := db.Model(check.mdl).Count(&cnt).Error; err != nil {
			t.Fatalf("count %s: %v", check.name, err)
		}
		if cnt != 0 {
			t.Fatalf("empty DB must stay empty for %s, got %d", check.name, cnt)
		}
	}

	h := &H{DB: db}
	twin := polishDrainageGet(t, []uint{1}, h.drTwinSituation, "/api/drainage/twin/situation")
	fullness := twin["fullness"].(map[string]any)
	if fullness["source"] != "missing" || fullness["isDemo"] != false || fullness["avg"] != nil {
		t.Fatalf("empty DB twin fullness must stay missing: %+v", fullness)
	}
	if pumps, ok := twin["pumps3d"].([]any); !ok || len(pumps) != 0 {
		t.Fatalf("empty DB twin pumps3d must stay empty: %+v", twin["pumps3d"])
	}

	ov := polishDrainageGet(t, []uint{1}, h.drPumpOverviewExt, "/api/drainage/pumps/overview-ext")
	if rank, ok := ov["energyRank"].([]any); !ok || len(rank) != 0 {
		t.Fatalf("empty DB energyRank must stay empty: %+v", ov["energyRank"])
	}
	cov := ov["energyCoverage"].(map[string]any)
	if cov["source"] != "missing" {
		t.Fatalf("empty DB energyCoverage source must stay missing: %+v", cov)
	}
}

func TestPolishDrainageDemoDataCalibratesTwinAndPumpEnergyIdempotently(t *testing.T) {
	db := polishDrainageFullTestDB(t)

	o1 := model.Org{Code: "P1", Name: "平江厂", Type: "plant", Path: "/1/2/", Lng: 120.62, Lat: 31.32}
	o2 := model.Org{Code: "P2", Name: "阳澄厂", Type: "plant", Path: "/1/3/", Lng: 120.75, Lat: 31.38}
	if err := db.Create(&o1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&o2).Error; err != nil {
		t.Fatal(err)
	}
	p1 := model.Plant{OrgID: o1.ID, Name: "平江污水厂", ShortName: "平江", Capacity: 12, Process: "AAO_DEEP", District: "姑苏区"}
	p2 := model.Plant{OrgID: o2.ID, Name: "阳澄污水厂", ShortName: "阳澄", Capacity: 8, Process: "MBR", District: "工业园区"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}

	z1 := model.DrainZone{PlantID: p1.ID, Code: "Z1", Name: "平江片区", District: "姑苏区", AreaKm2: 12, Lng: 120.62, Lat: 31.32}
	z2 := model.DrainZone{PlantID: p2.ID, Code: "Z2", Name: "阳澄片区", District: "工业园区", AreaKm2: 9, Lng: 120.75, Lat: 31.38}
	db.Create(&z1)
	db.Create(&z2)

	mh1 := model.Manhole{PlantID: p1.ID, ZoneID: z1.ID, Code: "MH1", Kind: "WS", Lng: 120.62, Lat: 31.32, GroundEl: 4.0, Depth: 3.0, Road: "干将路", Status: "normal"}
	mh2 := model.Manhole{PlantID: p1.ID, ZoneID: z1.ID, Code: "MH2", Kind: "WS", Lng: 120.63, Lat: 31.32, GroundEl: 4.0, Depth: 3.2, Road: "人民路", Status: "normal"}
	mh3 := model.Manhole{PlantID: p2.ID, ZoneID: z2.ID, Code: "MH3", Kind: "YS", Lng: 120.75, Lat: 31.38, GroundEl: 3.8, Depth: 2.5, Road: "星湖街", Status: "normal"}
	db.Create(&mh1)
	db.Create(&mh2)
	db.Create(&mh3)

	db.Create(&model.PipeSegment{PlantID: p1.ID, ZoneID: z1.ID, Code: "SEG1", Kind: "WS", UpID: mh1.ID, DownID: mh2.ID, Diameter: 800, Length: 120, Slope: 1.5, Road: "干将路"})
	db.Create(&model.PipeSegment{PlantID: p2.ID, ZoneID: z2.ID, Code: "SEG2", Kind: "YS", UpID: mh3.ID, DownID: mh3.ID, Diameter: 1000, Length: 90, Slope: 1.2, Road: "星湖街"})

	ps1 := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh1.ID, Code: "BZ1", Name: "干将路污水泵站", Kind: "sewage", Capacity: 2400, PumpCount: 2, Lng: 120.62, Lat: 31.32, Status: "running", Level: 2.8}
	ps2 := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh2.ID, Code: "BZ2", Name: "人民路一体化泵站", Kind: "integrated", Capacity: 3600, PumpCount: 3, Lng: 120.63, Lat: 31.32, Status: "standby", Level: 2.4}
	ps3 := model.PumpStation{PlantID: p2.ID, ZoneID: z2.ID, ManholeID: mh3.ID, Code: "BZ3", Name: "阳澄雨水泵站", Kind: "rain", Capacity: 5200, PumpCount: 3, Lng: 120.75, Lat: 31.38, Status: "running", Level: 2.1}
	psFault := model.PumpStation{PlantID: p2.ID, ZoneID: z2.ID, ManholeID: mh3.ID, Code: "BZ4", Name: "阳澄故障泵站", Kind: "rain", Capacity: 4000, PumpCount: 2, Lng: 120.76, Lat: 31.38, Status: "fault", Level: 3.6}
	st1 := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, ManholeID: mh2.ID, Code: "TX1", Name: "平江调蓄池", Kind: "storage", Capacity: 12000, PumpCount: 2, Lng: 120.625, Lat: 31.321, Status: "running", Level: 2.2}
	for _, s := range []*model.PumpStation{&ps1, &ps2, &ps3, &psFault, &st1} {
		if err := db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.CreateInBatches(drStorageCurvePoints(st1.ID, st1.PlantID, st1.Capacity), 20)

	mpMh1 := model.MonitorPoint{PlantID: p1.ID, Code: "JWY1", Name: "干将路井液位", Kind: "level", Target: "manhole", TargetID: mh1.ID, Unit: "m", Limit: 2.2, Online: true}
	mpMh2 := model.MonitorPoint{PlantID: p2.ID, Code: "JWY2", Name: "星湖街井液位", Kind: "level", Target: "manhole", TargetID: mh3.ID, Unit: "cm", Limit: 220, Online: true}
	mpPs1 := model.MonitorPoint{PlantID: p1.ID, Code: "BZY1", Name: "干将路泵站液位", Kind: "level", Target: "pump", TargetID: ps1.ID, Unit: "m", Limit: 4.2, Online: true}
	mpSt1 := model.MonitorPoint{PlantID: p1.ID, Code: "TXY1", Name: "平江调蓄池液位", Kind: "level", Target: "pump", TargetID: st1.ID, Unit: "m", Limit: 4.5, Online: true}
	for _, mp := range []*model.MonitorPoint{&mpMh1, &mpMh2, &mpPs1, &mpSt1} {
		if err := db.Create(mp).Error; err != nil {
			t.Fatal(err)
		}
	}

	h := &H{DB: db}
	ids := []uint{p1.ID, p2.ID}

	// 1. 校准前保持缺测契约
	beforeTwin := polishDrainageGet(t, ids, h.drTwinSituation, "/api/drainage/twin/situation")
	if beforeTwin["fullness"].(map[string]any)["source"] != "missing" {
		t.Fatalf("expected missing fullness before polish, got %+v", beforeTwin["fullness"])
	}
	beforeOv := polishDrainageGet(t, ids, h.drPumpOverviewExt, "/api/drainage/pumps/overview-ext")
	if rank := beforeOv["energyRank"].([]any); len(rank) != 0 {
		t.Fatalf("expected empty energyRank before polish, got %+v", rank)
	}

	// 2. 多次重跑 PolishDrainageDemoData 保持完全幂等
	if err := PolishDrainageDemoData(db); err != nil {
		t.Fatal(err)
	}
	snapCounts := func() [6]int64 {
		var out [6]int64
		db.Model(&IotProduct{}).Count(&out[0])
		db.Model(&IotProperty{}).Count(&out[1])
		db.Model(&IotDevice{}).Count(&out[2])
		db.Model(&IotBind{}).Count(&out[3])
		db.Model(&t29i7IotPointLatest{}).Count(&out[4])
		db.Model(&t29dr4PumpMeter{}).Count(&out[5])
		return out
	}
	firstCounts := snapCounts()
	var firstLatest []t29i7IotPointLatest
	db.Order("point_id").Find(&firstLatest)

	for i := 0; i < 2; i++ {
		if err := PolishDrainageDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	secondCounts := snapCounts()
	if firstCounts != secondCounts {
		t.Fatalf("PolishDrainageDemoData is not idempotent on counts: %v -> %v", firstCounts, secondCounts)
	}
	var secondLatest []t29i7IotPointLatest
	db.Order("point_id").Find(&secondLatest)
	if len(firstLatest) != len(secondLatest) {
		t.Fatalf("latest rows mismatch: %d vs %d", len(firstLatest), len(secondLatest))
	}
	for i := range firstLatest {
		if firstLatest[i].PointID != secondLatest[i].PointID || *firstLatest[i].Value != *secondLatest[i].Value ||
			!firstLatest[i].RecvTS.Equal(secondLatest[i].RecvTS) || firstLatest[i].Source != "mqtt" || firstLatest[i].Q != 0 || firstLatest[i].SampleSec != 60 {
			t.Fatalf("latest row not idempotent or invalid: %+v vs %+v", firstLatest[i], secondLatest[i])
		}
	}

	var demoDevCnt, demoOfflineCnt int64
	db.Model(&IotDevice{}).Where("iot_code LIKE ?", "drdemo:%").Count(&demoDevCnt)
	db.Model(&IotDevice{}).Where("iot_code LIKE ? AND online = ?", "drdemo:%", false).Count(&demoOfflineCnt)
	if demoDevCnt == 0 || demoOfflineCnt != 0 {
		t.Fatalf("expected all drdemo devices online, total=%d offline=%d", demoDevCnt, demoOfflineCnt)
	}

	// 3. 验证 drTwinSituation 充满度与 3D 泵站/调蓄池液位
	twin := polishDrainageGet(t, ids, h.drTwinSituation, "/api/drainage/twin/situation")
	fullness := twin["fullness"].(map[string]any)
	if fullness["source"] != "measured" || fullness["isDemo"] != false {
		t.Fatalf("expected measured fullness, got %+v", fullness)
	}
	avgFull := fullness["avg"].(float64)
	if avgFull < 0.26 || avgFull > 0.54 {
		t.Fatalf("expected fullness avg in [0.26, 0.54], got %v", avgFull)
	}
	for _, zRaw := range fullness["zones"].([]any) {
		zMap := zRaw.(map[string]any)
		val := zMap["fullness"].(float64)
		if val < 0.26 || val > 0.54 || zMap["source"] != "measured" {
			t.Fatalf("zone fullness out of range or not measured: %+v", zMap)
		}
	}

	pumps3d := map[uint]map[string]any{}
	for _, pRaw := range twin["pumps3d"].([]any) {
		pm := pRaw.(map[string]any)
		pumps3d[uint(pm["id"].(float64))] = pm
	}
	if pumps3d[ps1.ID]["source"] != "measured" || pumps3d[ps1.ID]["level"] == nil {
		t.Fatalf("expected ps1 measured level in pumps3d: %+v", pumps3d[ps1.ID])
	}
	if pumps3d[st1.ID]["source"] != "measured" || pumps3d[st1.ID]["fillRate"] == nil {
		t.Fatalf("expected storage tank measured level & fillRate: %+v", pumps3d[st1.ID])
	}
	fillRate := pumps3d[st1.ID]["fillRate"].(float64)
	if fillRate <= 0 || fillRate >= 100 {
		t.Fatalf("unexpected storage fillRate: %v", fillRate)
	}

	// 4. 验证 drPumpOverviewExt energyRank 非空、单耗梯度与无电表故障站不入榜
	ov := polishDrainageGet(t, ids, h.drPumpOverviewExt, "/api/drainage/pumps/overview-ext")
	rank := ov["energyRank"].([]any)
	if len(rank) != 3 {
		t.Fatalf("expected 3 eligible stations in energyRank (excluding storage & fault), got %d: %+v", len(rank), rank)
	}
	headUnits := map[float64]bool{}
	for _, itemRaw := range rank {
		item := itemRaw.(map[string]any)
		id := uint(item["id"].(float64))
		if id == psFault.ID || id == st1.ID {
			t.Fatalf("fault or storage station must not enter energyRank: %+v", item)
		}
		if item["source"] != "measured" || item["valid"] != true || item["isDemo"] != false {
			t.Fatalf("energyRank item must be measured & valid: %+v", item)
		}
		hu := item["headUnitKwh"].(float64)
		if hu <= 0 {
			t.Fatalf("expected positive headUnitKwh, got %v", hu)
		}
		headUnits[hu] = true
	}
	if len(headUnits) < 2 {
		t.Fatalf("expected distinct headUnitKwh gradient across stations, got %+v", headUnits)
	}
	cov := ov["energyCoverage"].(map[string]any)
	if cov["rankedCount"].(float64) != 3 || cov["missingCount"].(float64) != 1 {
		t.Fatalf("unexpected energyCoverage counts: %+v", cov)
	}

	// 5. 模拟 4 分钟心跳推进，累计表递增且排行榜保持有效
	past := time.Now().Truncate(time.Second).Add(-4 * time.Minute)
	if err := db.Model(&t29dr4PumpMeter{}).Where("1 = 1").Updates(map[string]any{"at": past}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&t29i7IotPointLatest{}).Where("iot_code LIKE ?", "drdemo:%").
		Updates(map[string]any{"dev_ts": past, "recv_ts": past}).Error; err != nil {
		t.Fatal(err)
	}
	if err := runDrainageDemoHeartbeatTick(db); err != nil {
		t.Fatal(err)
	}
	var afterLatest []t29i7IotPointLatest
	db.Order("point_id").Find(&afterLatest)
	for i := range afterLatest {
		if afterLatest[i].RecvTS.Before(past.Add(time.Minute)) {
			t.Fatalf("heartbeat failed to refresh timestamp: %+v", afterLatest[i])
		}
		if afterLatest[i].PropCode == "energy_total" || afterLatest[i].PropCode == "volume_total" {
			if *afterLatest[i].Value <= *firstLatest[i].Value {
				t.Fatalf("expected meter cumulative value to advance on heartbeat: %v -> %v", *firstLatest[i].Value, *afterLatest[i].Value)
			}
		}
	}
	ovAfterHB := polishDrainageGet(t, ids, h.drPumpOverviewExt, "/api/drainage/pumps/overview-ext")
	if len(ovAfterHB["energyRank"].([]any)) != 3 {
		t.Fatalf("expected energyRank to remain valid after heartbeat: %+v", ovAfterHB["energyRank"])
	}
}

func TestPolishDrainageDemoDataRespectsExistingBinds(t *testing.T) {
	db := polishDrainageFullTestDB(t)

	o1 := model.Org{Code: "P1", Name: "平江厂", Type: "plant", Path: "/1/2/"}
	db.Create(&o1)
	p1 := model.Plant{OrgID: o1.ID, Name: "平江厂", Capacity: 10}
	db.Create(&p1)
	z1 := model.DrainZone{PlantID: p1.ID, Code: "Z1", Name: "片区1"}
	db.Create(&z1)
	mh := model.Manhole{PlantID: p1.ID, ZoneID: z1.ID, Code: "MH1"}
	db.Create(&mh)
	db.Create(&model.PipeSegment{PlantID: p1.ID, ZoneID: z1.ID, Code: "SEG1", Diameter: 800})

	psExt := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, Code: "PS-EXT", Name: "外部不完整电表站", Kind: "sewage", Capacity: 1500, Status: "running"}
	psDemo := model.PumpStation{PlantID: p1.ID, ZoneID: z1.ID, Code: "PS-DEMO", Name: "演示校准站", Kind: "sewage", Capacity: 2000, Status: "running"}
	db.Create(&psExt)
	db.Create(&psDemo)

	mpMh := model.MonitorPoint{PlantID: p1.ID, Code: "MH-L1", Name: "井液位", Kind: "level", Target: "manhole", TargetID: mh.ID, Unit: "m", Online: true}
	mpPump := model.MonitorPoint{PlantID: p1.ID, Code: "PS-L1", Name: "泵液位", Kind: "level", Target: "pump", TargetID: psDemo.ID, Unit: "m", Online: true}
	mpExtEnergy := model.MonitorPoint{PlantID: p1.ID, Code: "EXT-E", Name: "外部电表", Kind: "energy_total", Target: "pump", TargetID: psExt.ID, Unit: "kWh", Online: true}
	for _, mp := range []*model.MonitorPoint{&mpMh, &mpPump, &mpExtEnergy} {
		db.Create(mp)
	}

	// 预先存在 iotSeed 风格的绑定
	db.Create(&IotProduct{Key: "manhole_level", Name: "窨井液位", Protocol: "mqtt", Category: "drainage"})
	db.Create(&IotProperty{ProductKey: "manhole_level", Code: "level", Name: "液位", Unit: "m", SampleSec: 60, Kind: "analog"})
	db.Create(&IotDevice{IotCode: "P01-ML-1", ProductKey: "manhole_level", PlantID: p1.ID, TargetType: "manhole", TargetID: mh.ID, Online: false})
	db.Create(&IotBind{ProductKey: "manhole_level", PropCode: "level", IotCode: "P01-ML-1", Target: "monitor", TargetID: mpMh.ID, TargetCode: mpMh.Code, Agg: "last"})

	db.Create(&IotDevice{IotCode: "EXT-METER-1", ProductKey: "ext_meter", PlantID: p1.ID, TargetType: "pump", TargetID: psExt.ID, Online: true})
	db.Create(&IotBind{ProductKey: "ext_meter", PropCode: "energy_total", IotCode: "EXT-METER-1", Target: "monitor", TargetID: mpExtEnergy.ID, TargetCode: mpExtEnergy.Code, Agg: "last"})

	for i := 0; i < 2; i++ {
		if err := PolishDrainageDemoData(db); err != nil {
			t.Fatal(err)
		}
	}

	var mhBinds int64
	db.Model(&IotBind{}).Where("target = ? AND target_id = ?", "monitor", mpMh.ID).Count(&mhBinds)
	if mhBinds != 1 {
		t.Fatalf("must reuse existing bind without adding duplicate bind, got %d", mhBinds)
	}

	h := &H{DB: db}
	twin := polishDrainageGet(t, []uint{p1.ID}, h.drTwinSituation, "/api/drainage/twin/situation")
	if twin["fullness"].(map[string]any)["source"] != "measured" {
		t.Fatalf("expected measured fullness with existing bind: %+v", twin["fullness"])
	}
	ov := polishDrainageGet(t, []uint{p1.ID}, h.drPumpOverviewExt, "/api/drainage/pumps/overview-ext")
	rank := ov["energyRank"].([]any)
	if len(rank) != 1 || uint(rank[0].(map[string]any)["id"].(float64)) != psDemo.ID {
		t.Fatalf("expected only psDemo in energyRank and psExt excluded, got %+v", rank)
	}
}
