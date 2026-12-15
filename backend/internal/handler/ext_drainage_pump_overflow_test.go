package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29dr4TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&DrOverflowEvent{}, &t29dr4PumpMeter{}, &model.Outfall{}, &model.MonitorPoint{}, &IotBind{}, &IotDevice{}, &IotProperty{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestT29DR4OverflowFlowIntegralAndContinuousCount(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	outfall := model.Outfall{Base: model.Base{ID: 7}, PlantID: 2, ZoneID: 3, Code: "CSO7", River: "河道"}
	flowPoint := model.MonitorPoint{Base: model.Base{ID: 11}, PlantID: 2, Code: "P7-F", Kind: "flow", Unit: "m³/h", Target: "outfall", TargetID: 7}
	baseAt := now.Add(-time.Hour)
	points := map[string]t29dr4Point{"overflow_flow": {Point: flowPoint, At: baseAt, Value: 0, MaxGap: 15 * time.Minute}}
	var event DrOverflowEvent
	if t29dr4AdvanceEvent(&event, outfall, points) || event.ID != 0 || event.Active {
		t.Fatal("zero flow must not create a new event")
	}
	points["overflow_flow"] = t29dr4Point{Point: flowPoint, At: baseAt.Add(time.Minute), Value: 10, MaxGap: 15 * time.Minute}
	if !t29dr4AdvanceEvent(&event, outfall, points) || !event.Active || event.StartAt != baseAt.Add(time.Minute) {
		t.Fatalf("positive flow must open an event: %+v", event)
	}
	// Simulate the ID assigned by the database before advancing the persisted event.
	event.ID = 1
	firstID, firstStart := event.ID, event.StartAt
	points["overflow_flow"] = t29dr4Point{Point: flowPoint, At: baseAt.Add(2 * time.Minute), Value: 20, MaxGap: 15 * time.Minute}
	t29dr4AdvanceEvent(&event, outfall, points)
	if event.ID != firstID || event.StartAt != firstStart || math.Abs(event.VolumeM3-15.0/60) > 1e-9 || !event.Valid {
		t.Fatalf("continuous event should trapezoid-integrate once: %+v", event)
	}
	if t29dr4AdvanceEvent(&event, outfall, points) {
		t.Fatal("replayed point must not double count")
	}
	points["overflow_flow"] = t29dr4Point{Point: flowPoint, At: baseAt.Add(3 * time.Minute), Value: 0, MaxGap: 15 * time.Minute}
	t29dr4AdvanceEvent(&event, outfall, points)
	if event.Active || event.EndAt == nil || !event.VolumeKnown {
		t.Fatalf("zero flow should close the complete measured event: %+v", event)
	}
	points["overflow_flow"] = t29dr4Point{Point: flowPoint, At: baseAt.Add(4 * time.Minute), Value: 5, MaxGap: 15 * time.Minute}
	t29dr4AdvanceEvent(&event, outfall, points)
	if !event.Active || event.StartAt != baseAt.Add(4*time.Minute) {
		t.Fatalf("new continuous process should create a new event: %+v", event)
	}
}

func TestT29DR4WeirAndObservationGapClearValidity(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	outfall := model.Outfall{Base: model.Base{ID: 8}, PlantID: 2, Code: "CSO8"}
	level := model.MonitorPoint{Base: model.Base{ID: 12}, PlantID: 2, Code: "P8-L", Kind: "level", Unit: "m", Limit: 3.4, Target: "outfall", TargetID: 8}
	gate := model.MonitorPoint{Base: model.Base{ID: 13}, PlantID: 2, Code: "P8-G", Kind: "gate_open", Unit: "%", Target: "outfall", TargetID: 8}
	points := map[string]t29dr4Point{"level": {Point: level, At: now, Value: 3.5, MaxGap: 15 * time.Minute}, "gate_open": {Point: gate, At: now, Value: 47, MaxGap: 15 * time.Minute}}
	var event DrOverflowEvent
	t29dr4AdvanceEvent(&event, outfall, points)
	if !event.Active || event.Valid || event.VolumeKnown || event.GateOpenPct != 47 || event.PeakLevel != 3.5 {
		t.Fatalf("weir exceedance starts a count-only event with no flow volume: %+v", event)
	}
	event.ID = 1
	t29dr4AdvanceEvent(&event, outfall, nil)
	if !event.HasGap || event.Valid || event.VolumeKnown {
		t.Fatal("an observation gap must invalidate the active event and its volume")
	}
	if got := drPumpOverflowDemoItems([]DrOverflowEvent{event})[0]["alarmGrade"]; got != "" {
		t.Fatalf("invalid count-only event must not alarm: %v", got)
	}
	points["level"] = t29dr4Point{Point: level, At: now.Add(time.Minute), Value: 3.4, MaxGap: 15 * time.Minute}
	t29dr4AdvanceEvent(&event, outfall, points)
	if event.Active || event.EndAt == nil || event.Valid || event.VolumeKnown {
		t.Fatalf("液位恢复至堰顶应关闭计次事件且保持体积缺测: %+v", event)
	}
}

func TestT29DR4SyncIsIdempotentAndExcludesLegacySeeds(t *testing.T) {
	db := t29dr4TestDB(t)
	h := &H{DB: db}
	outfall := model.Outfall{Base: model.Base{ID: 17}, PlantID: 2, ZoneID: 4, Code: "CSO17", Kind: "cso", River: "河道"}
	if err := db.Create(&outfall).Error; err != nil {
		t.Fatal(err)
	}
	foreign := model.Outfall{Base: model.Base{ID: 18}, PlantID: 3, Code: "CSO18", Kind: "cso"}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	flowPoint := model.MonitorPoint{Base: model.Base{ID: 71}, PlantID: 2, Code: "CSO17-F", Kind: "overflow_flow", Unit: "m³/h", Target: "outfall", TargetID: outfall.ID}
	baseAt := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	pointAt := func(at time.Time, value float64) t29dr4Points {
		return t29dr4Points{
			t29dr4Target{2, "outfall", outfall.ID}: {"overflow_flow": {Point: flowPoint, At: at, Value: value, MaxGap: 15 * time.Minute}},
			t29dr4Target{3, "outfall", foreign.ID}: {"overflow_flow": {Point: flowPoint, At: at, Value: value, MaxGap: 15 * time.Minute}},
		}
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt, 5)); err != nil {
		t.Fatal(err)
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt, 5)); err != nil {
		t.Fatal(err)
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt.Add(time.Minute), 5)); err != nil {
		t.Fatal(err)
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt.Add(2*time.Minute), 0)); err != nil {
		t.Fatal(err)
	}
	var measured []DrOverflowEvent
	if err := db.Where("source = ?", "measured").Find(&measured).Error; err != nil {
		t.Fatal(err)
	}
	if len(measured) != 1 || measured[0].PlantID != 2 || measured[0].Active || !measured[0].Valid || !measured[0].VolumeKnown || math.Abs(measured[0].VolumeM3-0.125) > 1e-9 {
		t.Fatalf("同期写入必须幂等并关闭有效事件: %+v", measured)
	}
	seed := DrOverflowEvent{PlantID: 2, OutfallID: outfall.ID, Code: "legacy-seed", StartAt: baseAt.Add(-time.Hour), DurationMin: 60, VolumeM3: 9999}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	summary := h.t29dr4OverflowSummary([]uint{2}, pointAt(baseAt.Add(2*time.Minute), 0), true)
	if summary["totalCount"] != 1 || summary["totalVolM3"] == nil {
		t.Fatalf("历史种子不得进入实测汇总: %v", summary)
	}
	items, ok := summary["items"].([]gin.H)
	if !ok || len(items) != 1 || items[0]["source"] != "measured" {
		t.Fatalf("汇总明细必须只保留实测事件: %v", summary["items"])
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt.Add(3*time.Minute), 5)); err != nil {
		t.Fatal(err)
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt.Add(4*time.Minute), 5)); err != nil {
		t.Fatal(err)
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, pointAt(baseAt.Add(3*time.Minute), 15)); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&DrOverflowEvent{}).Where("source = ?", "measured").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("第二次连续过程应新增一条，乱序快照不能新增: count=%d err=%v", count, err)
	}
	gateOnly := t29dr4Points{t29dr4Target{2, "outfall", outfall.ID}: {"gate_open": {At: baseAt.Add(5 * time.Minute), Value: 50}}}
	summary = h.t29dr4OverflowSummary([]uint{2}, gateOnly, true)
	if summary["valid"] != false || summary["alarmGrade"] != "" || summary["totalVolM3"] != nil {
		t.Fatalf("仅剩闸门观测不能保留溢流有效性: %v", summary)
	}
	items = summary["items"].([]gin.H)
	if items[0]["active"] != true || items[0]["valid"] != false || items[0]["alarmGrade"] != "" {
		t.Fatalf("活动事件缺测时明细不得报警: %v", items[0])
	}
	if err := h.t29dr4SyncOverflows([]uint{2}, nil); err != nil {
		t.Fatal(err)
	}
	var active DrOverflowEvent
	if err := db.Where("plant_id = ? AND active = ? AND source = ?", 2, true, "measured").First(&active).Error; err != nil || !active.HasGap || active.Valid || active.VolumeKnown {
		t.Fatalf("缺测断档必须持久化: %+v err=%v", active, err)
	}
}

func TestT29DR4MeasuredSnapshotCriteriaAndMissingTable(t *testing.T) {
	db := t29dr4TestDB(t)
	h := &H{DB: db}
	if got := h.t29dr4ReadPoints([]uint{2}, time.Now()); len(got) != 0 {
		t.Fatalf("missing latest-value table must be treated as missing, got %v", got)
	}
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL, q INTEGER, dev_ts DATETIME, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	point := model.MonitorPoint{Base: model.Base{ID: 21}, PlantID: 2, Code: "CSO-F", Name: "overflow_flow", Kind: "overflow_flow", Unit: "m³/h", Target: "outfall", TargetID: 7}
	if err := db.Create(&point).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, source string
		q            int
		fresh        bool
		want         bool
	}{{"mqtt-good", "mqtt", 0, true, true}, {"simulated", "simulated", 0, true, false}, {"demo-feed", "demo_feed", 0, true, false}, {"seed", "seed", 0, true, false}, {"quality", "mqtt", 3, true, false}, {"stale", "mqtt", 0, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			recv := now.Add(-20 * time.Minute)
			if tc.fresh {
				recv = now.Add(-time.Minute)
			}
			if err := db.Exec(`DELETE FROM iot_point_latest`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,dev_ts,recv_ts,source) VALUES (?,?,?,?,?,?,?,?)`, point.ID, 2, point.Code, 12.0, tc.q, recv, recv, tc.source).Error; err != nil {
				t.Fatal(err)
			}
			got := h.t29dr4ReadPoints([]uint{2}, now)[t29dr4Target{2, "outfall", 7}]
			if _, ok := got["overflow_flow"]; ok != tc.want {
				t.Fatalf("measured source filter mismatch: got=%v want=%v", got, tc.want)
			}
		})
	}
	now := time.Now().UTC()
	at := now.Add(-time.Minute)
	for _, tc := range []struct {
		name string
		bad  map[string]any
	}{
		{"foreign-plant", map[string]any{"plant_id": 3}},
		{"wrong-code", map[string]any{"point_code": "other"}},
		{"null-quality", map[string]any{"q": nil}},
		{"null-value", map[string]any{"value": nil}},
		{"negative", map[string]any{"value": -1}},
		{"future-device-time", map[string]any{"dev_ts": now.Add(time.Minute)}},
		{"future-receive-time", map[string]any{"recv_ts": now.Add(time.Minute)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := db.Table("iot_point_latest").Where("point_id = ?", point.ID).Updates(map[string]any{"plant_id": 2, "point_code": point.Code, "source": "mqtt", "q": 0, "value": 12, "dev_ts": at, "recv_ts": at}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Table("iot_point_latest").Where("point_id = ?", point.ID).Updates(tc.bad).Error; err != nil {
				t.Fatal(err)
			}
			if p := h.t29dr4ReadPoints([]uint{2}, now)[t29dr4Target{2, "outfall", 7}]; len(p) != 0 {
				t.Fatalf("无效最新值不得成为实测: %v", p)
			}
		})
	}
	if err := db.Model(&point).Updates(map[string]any{"kind": "flow", "unit": "L/s"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("iot_point_latest").Where("point_id = ?", point.ID).Updates(map[string]any{"source": "mqtt", "q": 0, "value": 1, "dev_ts": at, "recv_ts": at}).Error; err != nil {
		t.Fatal(err)
	}
	p := h.t29dr4ReadPoints([]uint{2}, now)[t29dr4Target{2, "outfall", 7}]
	if _, ok := p["overflow_flow"]; ok || math.Abs(p["flow"].Value-3.6) > 1e-9 {
		t.Fatalf("普通流量须换算但不得自动当作溢流: %v", p)
	}
	device := IotDevice{IotCode: "DR4-DEVICE", ProductKey: "dr4", PlantID: 2, TargetType: "cso", TargetID: 7}
	property := IotProperty{ProductKey: "dr4", Code: "overflow_flow", SampleSec: 600}
	bind := IotBind{ProductKey: "dr4", PropCode: "overflow_flow", IotCode: device.IotCode, Target: "monitor", TargetID: point.ID, TargetCode: point.Code}
	for _, row := range []any{&device, &property, &bind} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	at = now.Add(-20 * time.Minute)
	if err := db.Table("iot_point_latest").Where("point_id = ?", point.ID).Updates(map[string]any{"dev_ts": at, "recv_ts": at}).Error; err != nil {
		t.Fatal(err)
	}
	p = h.t29dr4ReadPoints([]uint{2}, now)[t29dr4Target{2, "outfall", 7}]
	if math.Abs(p["overflow_flow"].Value-3.6) > 1e-9 || p["overflow_flow"].MaxGap != 30*time.Minute {
		t.Fatalf("明确绑定及三倍周期应支持实测溢流: %v", p)
	}
	if err := db.Model(&device).Update("plant_id", 3).Error; err != nil {
		t.Fatal(err)
	}
	if p := h.t29dr4ReadPoints([]uint{2}, now)[t29dr4Target{2, "outfall", 7}]; len(p) != 0 {
		t.Fatalf("不得从跨厂设备获取角色和采样周期: %v", p)
	}
}

func TestT29DR4InterceptionRateRequiresSynchronousMeasuredFlows(t *testing.T) {
	now := time.Now().UTC()
	o := model.Outfall{Base: model.Base{ID: 7}, PlantID: 2}
	interceptPoint := model.MonitorPoint{Base: model.Base{ID: 31}, PlantID: 2, Code: "I", Kind: "flow", Unit: "m³/h"}
	overflowPoint := model.MonitorPoint{Base: model.Base{ID: 32}, PlantID: 2, Code: "O", Kind: "flow", Unit: "m³/h"}
	points := t29dr4Points{t29dr4Target{2, "outfall", 7}: {"intercept_flow": {Point: interceptPoint, At: now, Value: 30}, "overflow_flow": {Point: overflowPoint, At: now, Value: 10}}}
	got := t29dr4Interception([]model.Outfall{o}, points)
	if got["ratePct"] != float64(75) || got["source"] != "measured" {
		t.Fatalf("截流率应按同期流量计算为75%%: %v", got)
	}
	points[t29dr4Target{2, "outfall", 7}]["intercept_flow"] = t29dr4Point{Point: interceptPoint, At: now.Add(-time.Minute), Value: 30}
	got = t29dr4Interception([]model.Outfall{o}, points)
	if got["ratePct"] != nil || got["source"] != "missing" {
		t.Fatalf("不同步流量不能计算截流率: %v", got)
	}
	points[t29dr4Target{2, "outfall", 7}] = map[string]t29dr4Point{"intercept_flow": {At: now, Value: 0}, "overflow_flow": {At: now, Value: 0}}
	got = t29dr4Interception([]model.Outfall{o}, points)
	if got["ratePct"] != nil || got["valid"] != false {
		t.Fatalf("零分母不能生成截流率: %v", got)
	}
	got = t29dr4Interception([]model.Outfall{o, {Base: model.Base{ID: 8}, PlantID: 2}}, points)
	if got["ratePct"] != nil || got["source"] != "missing" {
		t.Fatalf("范围内缺少一个排口时不能生成全范围截流率: %v", got)
	}
}

func TestT29DR4PumpMeterWindowAndNoMeterRank(t *testing.T) {
	db := t29dr4TestDB(t)
	h := &H{DB: db}
	station := model.PumpStation{Base: model.Base{ID: 4}, PlantID: 2, Kind: "sewage"}
	now := time.Now().UTC()
	mk := func(id uint, code, kind, unit string, value float64) t29dr4Point {
		p := model.MonitorPoint{Base: model.Base{ID: id}, PlantID: 2, Code: code, Kind: kind, Unit: unit}
		return t29dr4Point{Point: p, At: now, Value: value, MaxGap: 15 * time.Minute}
	}
	points := map[string]t29dr4Point{"energy_total": mk(41, "E", "energy_total", "kWh", 120), "volume_total": mk(42, "V", "volume_total", "m3", 1000), "head": mk(43, "H", "head", "m", 10)}
	if got := h.t29dr4PumpEnergy(station, points); got["source"] != "missing" {
		t.Fatalf("first cumulative snapshot only establishes baseline: %v", got)
	}
	for _, key := range []string{"energy_total", "volume_total", "head"} {
		p := points[key]
		p.At = now.Add(5 * time.Minute)
		p.Value += map[string]float64{"energy_total": 10, "volume_total": 500, "head": 2}[key]
		points[key] = p
	}
	got := h.t29dr4PumpEnergy(station, points)
	if got["source"] != "measured" || got["unitKwhPerKm3"] != drRound2(10.0/500*1000) {
		t.Fatalf("complete synchronized interval should compute measured intensity: %v", got)
	}
	if math.Abs(got["headUnitKwh"].(float64)-10.0/(500*11)) > 1e-12 {
		t.Fatalf("扬程单耗须使用区间平均实测扬程: %v", got)
	}
	if replay := h.t29dr4PumpEnergy(station, points); replay["totalKwh"] != got["totalKwh"] || replay["totalVolM3"] != got["totalVolM3"] {
		t.Fatalf("重复快照不得重复累积: %v", replay)
	}
	if got := h.t29dr4PumpEnergy(station, nil); got["source"] != "missing" || got["totalKwh"] != nil {
		t.Fatalf("no meter must report missing, not rank: %v", got)
	}
	for n := 1; n <= 2; n++ {
		for key, p := range points {
			p.At = p.At.Add(time.Minute)
			if key != "head" {
				p.Value += 10
			}
			points[key] = p
		}
		got := h.t29dr4PumpEnergy(station, points)
		want := "missing"
		if n == 2 {
			want = "measured"
		}
		if got["source"] != want {
			t.Fatalf("缺测后必须先重建基线再计算完整窗口: n=%d got=%v", n, got)
		}
	}
}

func TestT29DR4PumpMeterRejectsIncompleteWindows(t *testing.T) {
	for _, name := range []string{"energy-reset", "water-reset", "no-water-increase", "head-zero", "meter-replaced", "gap", "different-times"} {
		t.Run(name, func(t *testing.T) {
			h := &H{DB: t29dr4TestDB(t)}
			station := model.PumpStation{Base: model.Base{ID: 4}, PlantID: 2}
			now := time.Now().UTC()
			points := map[string]t29dr4Point{}
			for i, role := range []string{"energy_total", "volume_total", "head"} {
				points[role] = t29dr4Point{Point: model.MonitorPoint{Base: model.Base{ID: uint(i + 1)}}, At: now, Value: 100, MaxGap: 15 * time.Minute}
			}
			h.t29dr4PumpEnergy(station, points)
			for role, p := range points {
				p.At = now.Add(time.Minute)
				p.Value += 10
				switch {
				case name == "energy-reset" && role == "energy_total", name == "water-reset" && role == "volume_total", name == "head-zero" && role == "head":
					p.Value = 0
				case name == "no-water-increase" && role == "volume_total":
					p.Value = 100
				case name == "meter-replaced" && role == "energy_total":
					p.Point.ID = 99
				case name == "gap":
					p.At = now.Add(16 * time.Minute)
				case name == "different-times" && role == "energy_total":
					p.At = now.Add(2 * time.Minute)
				}
				points[role] = p
			}
			if got := h.t29dr4PumpEnergy(station, points); got["source"] != "missing" || got["valid"] != false || got["headUnitKwh"] != nil {
				t.Fatalf("不完整计量窗口不得生成单耗: %v", got)
			}
		})
	}
}

func TestT29DR4PumpRoutesNoMeterAndScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, plantID, foreignPlantID := dr2bTestDB(t)
	var station model.PumpStation
	if err := h.DB.Where("plant_id = ? AND kind = ?", plantID, "sewage").First(&station).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	group := router.Group("/api/drainage/pumps", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{plantID}})
		c.Next()
	})
	group.GET("/overview-ext", h.drPumpOverviewExt)
	group.GET("/:id/scada", h.drPumpScada)
	get := func(path string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var response struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK || response.Code != 0 {
			t.Fatalf("GET %s failed: http=%d body=%s err=%v", path, w.Code, w.Body.String(), err)
		}
		return response.Data
	}
	data := get("/api/drainage/pumps/overview-ext")
	if rank, ok := data["energyRank"].([]any); !ok || len(rank) != 0 {
		t.Fatalf("无电表泵站不得入榜: %v", data["energyRank"])
	}
	overflows := data["overflows"].(map[string]any)
	if overflows["source"] != "missing" || overflows["totalVolM3"] != nil || overflows["totalCount"] != nil || overflows["alarmGrade"] != "" || data["interceptionRatePct"] != nil {
		t.Fatalf("缺测不得生成溢流KPI或告警: %v", overflows)
	}
	var count int64
	if err := h.DB.Model(&DrOverflowEvent{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("启动和缺测请求不得补溢流种子: count=%d err=%v", count, err)
	}
	data = get("/api/drainage/pumps/" + strconv.FormatUint(uint64(station.ID), 10) + "/scada")
	energy := data["energy"].(map[string]any)
	if energy["source"] != "missing" || energy["valid"] != false || energy["totalKwh"] != nil || energy["headUnitKwh"] != nil || energy["peakSharePct"] != nil {
		t.Fatalf("单站无表时须返回兼容空值及缺测来源: %v", energy)
	}
	data = get("/api/drainage/pumps/overview-ext?plantId=" + strconv.FormatUint(uint64(foreignPlantID), 10))
	if rank := data["energyRank"].([]any); len(rank) != 0 || data["interceptionRatePct"] != nil {
		t.Fatalf("越权范围不能返回排行或截流率: %v", data)
	}
}
