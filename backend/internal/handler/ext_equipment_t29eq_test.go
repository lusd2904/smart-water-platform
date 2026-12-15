package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestT29eqProfileUsesMachineStandard(t *testing.T) {
	pump := model.Device{Category: "水泵", Name: "中型水泵", PowerKW: 90}
	blower := model.Device{Category: "鼓风机", Name: "大型鼓风机", PowerKW: 400}
	edge := model.Device{Category: "离心机", Name: "边界离心机", PowerKW: 300}
	small := model.Device{Category: "加药泵", Name: "碳源投加泵", PowerKW: 1.5}
	meter := model.Device{Category: "仪表", Name: "溶解氧仪", PowerKW: 0}
	lowMixer := model.Device{Category: "搅拌器", Name: "潜水推流器", PowerKW: 4}

	p := deviceVibrationProfile(&pump)
	if !p.t29eqConfigured || !strings.Contains(p.machineGroup, "Group 2") || p.standardCode != t29eqStdCode {
		t.Fatalf("90 kW pump profile: %+v", p)
	}
	if p.zoneThresholds["aMax"] != 1.4 || p.zoneThresholds["bMax"] != 2.8 || p.zoneThresholds["cMax"] != 4.5 || p.tripThreshold != 4.5 || p.t29eqAlarm != 2.8 {
		t.Fatalf("group 2 bounds: %+v", p)
	}
	if !strings.Contains(p.t29eqCitation, "ISO 10816-3:2009") || !strings.Contains(p.t29eqCitation, "GB/T 6075.3-2011") || !strings.Contains(p.t29eqCitation, "第2组") {
		t.Fatalf("group 2 citation: %s", p.t29eqCitation)
	}
	if vibrationZoneFor(1.4, p) != "A" || vibrationZoneFor(2.0, p) != "B" || vibrationZoneFor(3.0, p) != "C" || vibrationZoneFor(4.5, p) != "C" || vibrationZoneFor(4.6, p) != "D" {
		t.Fatal("group 2 zones drifted")
	}

	g1 := deviceVibrationProfile(&blower)
	if !g1.t29eqConfigured || !strings.Contains(g1.machineGroup, "Group 1") || g1.tripThreshold != 7.1 || g1.t29eqAlarm != 4.5 {
		t.Fatalf("group 1 profile: %+v", g1)
	}
	if g1.zoneThresholds["aMax"] != 2.3 || g1.zoneThresholds["bMax"] != 4.5 || g1.zoneThresholds["cMax"] != 7.1 {
		t.Fatalf("group 1 bounds: %+v", g1.zoneThresholds)
	}
	if !strings.Contains(g1.t29eqCitation, "第1组") || !strings.Contains(g1.t29eqCitation, "柔性支承未配置") {
		t.Fatalf("group 1 citation: %s", g1.t29eqCitation)
	}

	// 标准第 2 组含 300 kW，大于 300 kW 才是第 1 组。
	if got := deviceVibrationProfile(&edge); !strings.Contains(got.machineGroup, "Group 2") || got.tripThreshold != 4.5 {
		t.Fatalf("300 kW should stay group 2: %+v", got)
	}

	for _, d := range []model.Device{small, meter, lowMixer} {
		got := deviceVibrationProfile(&d)
		if got.t29eqConfigured || got.tripThreshold != 0 || got.standardCode != "" {
			t.Fatalf("unconfigured device got a standard: %+v %+v", d, got)
		}
		if got.zoneThresholds["aMax"] != nil || got.zoneThresholds["bMax"] != nil || got.zoneThresholds["cMax"] != nil {
			t.Fatalf("example bounds were filled for %+v: %+v", d, got.zoneThresholds)
		}
	}
}

func TestT29eqUnconfiguredStayOutOfRank(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _, _, _ := ckTestEnv(t)
	devices := []model.Device{
		{PlantID: 1, Category: "水泵", Name: "回流泵", PowerKW: 90, Code: "P-90", Health: 88},
		{PlantID: 1, Category: "仪表", Name: "溶解氧仪", PowerKW: 0, Code: "M-1", Health: 80},
		{PlantID: 1, Category: "加药泵", Name: "碳源投加泵", PowerKW: 1.5, Code: "D-1", Health: 70},
		{PlantID: 2, Category: "鼓风机", Name: "大型鼓风机", PowerKW: 400, Code: "B-2", Health: 90},
	}
	if err := h.DB.Create(&devices).Error; err != nil {
		t.Fatal(err)
	}
	t29eqSeedVib(t, h, devices[0].ID, 1.2, 0.01)
	t29eqSeedVib(t, h, devices[1].ID, 12, 0.2)
	t29eqSeedVib(t, h, devices[2].ID, 9, 0.3)
	t29eqSeedVib(t, h, devices[3].ID, 8, 0.4)

	r := gin.New()
	r.GET("/rank", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		h.devicePHMRank(c)
	})
	r.GET("/profiles", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		h.deviceVibrationProfiles(c)
	})
	r.GET("/phm/:id", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		h.devicePHM(c)
	})

	rank := t29eqGet(t, r, "/rank")
	if rank["rankBasis"] != "iso10816_configured_only" {
		t.Fatalf("rank basis: %v", rank["rankBasis"])
	}
	if rank["excludedUnconfigured"].(float64) != 2 {
		t.Fatalf("excluded count: %v", rank["excludedUnconfigured"])
	}
	list := rank["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("rank leaked unconfigured or out-of-scope devices: %d", len(list))
	}
	row := list[0].(map[string]any)
	if row["deviceId"].(float64) != float64(devices[0].ID) {
		t.Fatalf("ranked device: %v", row["deviceId"])
	}
	if row["source"] != "seed" || row["isDemo"] != true || row["countsAsAlarm"] != false || row["configured"] != true {
		t.Fatalf("series provenance: %v", row)
	}
	if row["asOf"] == nil || row["asOf"] == "" {
		t.Fatalf("asOf missing: %v", row["asOf"])
	}
	if !strings.Contains(row["standardCitation"].(string), "GB/T 6075.3-2011") || !strings.Contains(row["conclusion"].(string), "不作为告警事实") {
		t.Fatalf("citation or demo note missing: %v", row)
	}
	if row["zone"] == nil || row["machineGroup"] == nil || !strings.Contains(row["machineGroup"].(string), "Group 2") {
		t.Fatalf("configured rank row lost its standard: %v", row)
	}

	ids := strconv.Itoa(int(devices[0].ID)) + "," + strconv.Itoa(int(devices[1].ID)) + "," + strconv.Itoa(int(devices[2].ID)) + "," + strconv.Itoa(int(devices[3].ID))
	profiles := t29eqGet(t, r, "/profiles?ids="+ids)
	listed := profiles["list"].([]any)
	if len(listed) != 1 {
		t.Fatalf("profile list should only contain the configured pump, got %d", len(listed))
	}
	view := listed[0].(map[string]any)
	if view["thresholdSource"] != "standard_profile" || view["isDemo"] != false || view["gbStandard"] != t29eqStdGB {
		t.Fatalf("profile view: %v", view)
	}
	zones := view["zoneThresholds"].(map[string]any)
	if zones["aMax"].(float64) != 1.4 || zones["cMax"].(float64) != 4.5 {
		t.Fatalf("profile zones: %v", zones)
	}
	skipped := profiles["unconfigured"].([]any)
	if len(skipped) != 2 {
		t.Fatalf("unconfigured profile rows: %d", len(skipped))
	}
	for _, item := range skipped {
		got := item.(map[string]any)
		if got["source"] != "missing" || got["configured"] != false || got["thresholdSource"] != "missing" || got["isDemo"] != false {
			t.Fatalf("unconfigured view: %v", got)
		}
		bounds := got["zoneThresholds"].(map[string]any)
		if bounds["aMax"] != nil || bounds["bMax"] != nil || bounds["cMax"] != nil {
			t.Fatalf("unconfigured view still has example bounds: %v", bounds)
		}
	}

	phm := t29eqGet(t, r, "/phm/"+strconv.Itoa(int(devices[1].ID)))
	if phm["hasData"] != false || phm["source"] != "missing" || phm["configured"] != false || phm["countsAsAlarm"] != false {
		t.Fatalf("unconfigured phm: %v", phm)
	}
	if phm["zone"] != nil || phm["alarmThreshold"] != nil || phm["tripThreshold"] != nil {
		t.Fatalf("unconfigured phm applied example thresholds: zone=%v alarm=%v trip=%v", phm["zone"], phm["alarmThreshold"], phm["tripThreshold"])
	}
	if !strings.Contains(phm["conclusion"].(string), "不参与全厂排序") {
		t.Fatalf("conclusion: %v", phm["conclusion"])
	}
	if phm["samples"].(float64) < 24 {
		t.Fatalf("samples were not read: %v", phm["samples"])
	}
}

func TestT29eqLatestMeasuredDoesNotInventZones(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _, _, _ := ckTestEnv(t)
	devices := []model.Device{
		{PlantID: 1, Category: "水泵", Name: "回流泵", PowerKW: 90, Code: "P-90"},
		{PlantID: 1, Category: "仪表", Name: "流量计", Code: "F-1"},
	}
	if err := h.DB.Create(&devices).Error; err != nil {
		t.Fatal(err)
	}
	pump, meter := devices[0], devices[1]
	// 表不存在时按缺测处理，不能 500。
	bare := h.phmCalc(&meter)
	if _, ok := bare["latest"]; ok {
		t.Fatal("missing iot_point_latest still attached a latest value")
	}
	if bare["source"] != "missing" {
		t.Fatalf("bare source: %v", bare["source"])
	}

	if err := h.DB.Exec(`CREATE TABLE iot_bind (
		id INTEGER PRIMARY KEY,
		target TEXT,
		target_id INTEGER,
		target_code TEXT,
		prop_code TEXT,
		iot_code TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER,
		dev_ts TEXT,
		recv_ts TEXT,
		source TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	stale := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if err := h.DB.Exec(`INSERT INTO iot_bind (id, target, target_id, target_code, prop_code, iot_code) VALUES
		(11, 'device', ?, 'vibration', 'vib-pump', 'iot-pump'),
		(12, 'device', ?, 'vibration', 'vib-meter', 'iot-meter')`, pump.ID, meter.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES
		(11, 1, 'vib-pump', 1.8, 0, ?, ?, 'mqtt'),
		(12, 1, 'vib-meter', 6.2, 0, ?, ?, 'mqtt'),
		(13, 1, 'vib-pump-stale', 9.9, 0, ?, ?, 'mqtt'),
		(14, 1, 'vib-pump-badq', 9.9, 2, ?, ?, 'mqtt'),
		(15, 1, 'vib-pump-sim', 9.9, 0, ?, ?, 'simulated')`,
		now, now, now, now, stale, stale, now, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	// 过期、坏质量和模拟源没有绑定到上面的 prop_code，不会被选中。
	// 再插一条绑定到同一泵、但是坏质量的点，确认它不会覆盖正常 mqtt。
	if err := h.DB.Exec(`INSERT INTO iot_bind (id, target, target_id, target_code, prop_code, iot_code) VALUES
		(13, 'device', ?, 'vibration', 'vib-pump-badq', 'iot-bad')`, pump.ID).Error; err != nil {
		t.Fatal(err)
	}

	got := h.phmCalc(&pump)
	latest, ok := got["latest"].(gin.H)
	if !ok {
		t.Fatalf("fresh mqtt latest missing: %#v", got["latest"])
	}
	if latest["source"] != "measured" || latest["isDemo"] != false || latest["value"].(float64) != 1.8 || latest["q"] != 0 {
		t.Fatalf("latest: %#v", latest)
	}
	if got["hasData"] != false || got["source"] != "missing" {
		t.Fatalf("latest must not become a zoned series: hasData=%v source=%v", got["hasData"], got["source"])
	}

	meterPHM := h.phmCalc(&meter)
	meterLatest := meterPHM["latest"].(gin.H)
	if meterLatest["value"].(float64) != 6.2 || meterPHM["zone"] != nil || meterPHM["configured"] != false {
		t.Fatalf("meter latest was zoned: %#v", meterPHM)
	}

	// 只剩过期 mqtt 时不标实测。
	if err := h.DB.Exec(`DELETE FROM iot_point_latest WHERE point_id = 11`).Error; err != nil {
		t.Fatal(err)
	}
	if _, ok := h.phmCalc(&pump)["latest"]; ok {
		t.Fatal("stale or bad-quality rows were treated as measured")
	}
}

func TestT29eqEmptyScopeRank(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _, _, _ := ckTestEnv(t)
	r := gin.New()
	r.GET("/rank", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{}})
		h.devicePHMRank(c)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rank", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("empty scope status %d body %s", w.Code, w.Body.String())
	}
}

func t29eqSeedVib(t *testing.T, h *H, deviceID uint, start, step float64) {
	t.Helper()
	base := time.Now().Add(-30 * time.Hour).Truncate(time.Hour)
	rows := make([]model.DeviceReading, 0, 30)
	for i := 0; i < 30; i++ {
		rows = append(rows, model.DeviceReading{
			DeviceID: deviceID, Code: "vibration",
			TS: base.Add(time.Duration(i) * time.Hour), Value: start + step*float64(i),
		})
	}
	if err := h.DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
}

func t29eqGet(t *testing.T, r http.Handler, url string) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("%s status %d body %s", url, w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("%s data: %v", url, body)
	}
	return data
}
