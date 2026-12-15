package handler

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestT29P5WFreshnessAndPointKind(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	if !t29p5wFresh(now.Add(-15*time.Minute), now, 0) || t29p5wFresh(now.Add(-15*time.Minute-time.Second), now, 0) {
		t.Fatal("15 分钟边界")
	}
	if !t29p5wFresh(now.Add(-20*time.Minute), now, 600) || t29p5wFresh(now.Add(-31*time.Minute), now, 600) {
		t.Fatal("采集周期三倍应大于 15 分钟")
	}
	if t29p5wFresh(now.Add(3*time.Minute), now, 0) || !t29p5wFresh(now.Add(time.Minute), now, 0) {
		t.Fatal("时钟偏差")
	}
	if t29p5wPointKind("biogas_flow") != "flow" || t29p5wPointKind("wwtp_biogas_volume") != "volume" || t29p5wPointKind("biogas_prod") != "volume" {
		t.Fatal("流量与产量")
	}
	if t29p5wPointKind("biogas_kwh") != "kwh" || t29p5wPointKind("biogas_gen_kwh") != "kwh" || t29p5wPointKind("biogas_overflow") != "other" || t29p5wPointKind("inflow") != "" {
		t.Fatal("点名归类")
	}
	if t29p5wPointKind("biogas_flow_total") != "volume" {
		t.Fatal("累计流量应按产量")
	}
}

func TestT29P5WApplyMeasuredLedger(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	signed := now.Add(-time.Hour)
	wet := 10.0
	gas := 120.5
	gen := 12.0
	row := gin.H{
		"plantId": uint(4), "power": 3000.0, "pv_gen": 100.0, "inflow": 10000.0, "sludge": 7.0,
		"gas": 999.0, "gen": 80.0, "moisture": 77.0, "dry": 1.5, "trips": []gin.H{{"code": "公式批次"}},
		"digestion": true, "avoidedKg": 1.0,
	}
	t29p5wApplyRow(row, t29p5wPlantFacts{
		hasWeigh: true, wet: wet, wetN: 2, wetMissing: 1, wetAsOf: now.Add(-2 * time.Hour),
		scada: 8, scadaN: 1, ticketN: 2,
		moisture: 80, moistureN: 1, moistureAsOf: "2026-12-15",
		trips: []gin.H{
			{"code": "LN-1", "weight": 4.0, "state": "已签收", "source": "measured", "isDemo": false, "signed": true, "asOf": t29p5wStamp(signed)},
			{"code": "LN-2", "weight": 6.0, "state": "未签收", "source": "measured", "isDemo": false, "signed": false},
		},
		manifestN: 2, signedN: 1,
		gas: &gas, gasAt: now.Add(-time.Minute), gasCode: "biogas_volume", gasN: 2,
		gen: &gen, genAt: now.Add(-time.Minute), genCode: "biogas_kwh",
		hasFlowPoint: true, flowUsable: true,
		excluded: []string{"联单"},
	})
	if row["dry"] != 2.0 || row["moisture"] != 80.0 || row["weighWet"] != 10.0 || row["yield"] != 0.2 {
		t.Fatal(row["dry"], row["moisture"], row["weighWet"], row["yield"])
	}
	if row["scada"] != 8.0 || row["delta"] != -1.0 || row["closed"] != 50.0 {
		t.Fatal(row["scada"], row["delta"], row["closed"])
	}
	if row["gas"] != 120.5 || row["showGas"] != true || row["gen"] != 12.0 || row["biogasCredit"] != "实测发电量" {
		t.Fatal(row["gas"], row["showGas"], row["gen"], row["biogasCredit"])
	}
	if row["avoidedKg"] != p5aRound(12*t29p5wGridKgPerKWh) {
		t.Fatal(row["avoidedKg"])
	}
	wantNet := p5aRound((3000 - 100 - 12) * t29p5wGridKgPerKWh)
	if row["netKg"] != wantNet || row["sludgeIsDemo"] != false {
		t.Fatal(row["netKg"], wantNet)
	}
	trips := row["trips"].([]gin.H)
	if len(trips) != 2 || trips[0]["code"] != "LN-1" || trips[0]["isDemo"] != false {
		t.Fatal(trips)
	}
	missing := row["missing"].([]string)
	for _, item := range []string{"部分磅单无湿重", "部分磅单无工控秤", "部分联单未签收"} {
		if !t29p5wListHas(missing, item) {
			t.Fatal(missing)
		}
	}
	if t29p5wListHas(missing, "沼气发电量") {
		t.Fatal(missing)
	}
	for _, item := range []string{"磅单", "含水率化验", "干重", "联单", "签收", "沼气流量点", "沼气产气量"} {
		if t29p5wListHas(missing, item) {
			t.Fatal(item, missing)
		}
	}
	if row["gasNote"] != "多个沼气产量点，只展示最新实测点，不把各点相加" {
		t.Fatal(row["gasNote"])
	}
	fact := row["moistureFact"].(gin.H)
	if fact["source"] != "measured" || fact["isDemo"] != false || fact["value"] != 80.0 || fact["asOf"] != "2026-12-15" {
		t.Fatal(fact)
	}
}

func TestT29P5WApplyMissingDoesNotKeepFormula(t *testing.T) {
	row := gin.H{"plantId": uint(1), "power": 3033.1, "pv_gen": 230.0, "inflow": 10000.0, "sludge": 6.7, "gas": 400.0, "gen": 700.0, "moisture": 78.0, "dry": 1.2, "trips": []gin.H{{"code": "公式"}}, "closed": 66.7, "scada": 6.8, "avoidedKg": 9.0}
	t29p5wApplyRow(row, t29p5wPlantFacts{})
	for _, key := range []string{"moisture", "dry", "yield", "scada", "delta", "closed", "gas", "gen", "avoidedKg", "weighWet", "gasFlow"} {
		if row[key] != nil {
			t.Fatal(key, row[key])
		}
	}
	if row["showGas"] != false || row["biogasCredit"] != "未计入" || len(row["trips"].([]gin.H)) != 0 {
		t.Fatal(row["showGas"], row["trips"])
	}
	want := []string{"磅单", "含水率化验", "干重", "工控秤", "联单", "签收", "沼气流量点", "沼气产气量", "沼气发电量"}
	if got := row["missing"].([]string); !sameStrings(got, want) {
		t.Fatal(got)
	}
	fact := row["gasFact"].(gin.H)
	if fact["source"] != "missing" || fact["isDemo"] != false || fact["value"] != nil {
		t.Fatal(fact)
	}
	wantNet := p5aRound((3033.1 - 230) * t29p5wGridKgPerKWh)
	if row["netKg"] != wantNet {
		t.Fatal(row["netKg"], wantNet)
	}
}

func TestT29P5WResourcesReadLedgerAndBiogas(t *testing.T) {
	h := p5aTestDB(t)
	h.t29p5wMigrate()
	if err := h.DB.AutoMigrate(&BizLabRecord{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	start := now.Add(-7 * 24 * time.Hour)
	wet4, wet6 := 4.0, 6.0
	scada5, scada3 := 5.0, 3.0
	for _, row := range []t29p5wWeighTicket{
		{PlantID: 1, TicketNo: "W1", WeighedAt: now.Add(-2 * time.Hour), WetT: &wet6, ScadaT: &scada5, Source: "measured"},
		{PlantID: 1, TicketNo: "W2", WeighedAt: now.Add(-time.Hour), WetT: &wet4, ScadaT: &scada3, Source: "mqtt"},
		{PlantID: 1, TicketNo: "OLD", WeighedAt: start.Add(-time.Hour), WetT: &wet6, ScadaT: &scada5, Source: "measured"},
		{PlantID: 1, TicketNo: "SEED", WeighedAt: now.Add(-3 * time.Hour), WetT: &wet6, Source: "seed"},
		{PlantID: 2, TicketNo: "OTHER", WeighedAt: now.Add(-time.Hour), WetT: &wet6, ScadaT: &scada5, Source: "measured"},
	} {
		if err := h.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	signed := now.Add(-30 * time.Minute)
	w1, w2 := 4.0, 6.0
	for _, row := range []t29p5wManifest{
		{PlantID: 1, Code: "LN-2", Destination: "建材厂", WeightT: &w2, ShippedAt: now.Add(-2 * time.Hour), State: "未签收", Source: "measured"},
		{PlantID: 1, Code: "LN-1", Destination: "热电厂", WeightT: &w1, ShippedAt: now.Add(-4 * time.Hour), State: "出厂", SignedAt: &signed, Source: "measured"},
		{PlantID: 1, Code: "SEED", Destination: "演示", WeightT: &w2, ShippedAt: now.Add(-time.Hour), State: "已签收", Source: "seed"},
		{PlantID: 2, Code: "OTHER", Destination: "别处", WeightT: &w1, ShippedAt: now.Add(-time.Hour), State: "已签收", Source: "measured"},
	} {
		if err := h.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []BizLabRecord{
		{PlantID: 1, Day: "2026-12-15", Code: "sludge_moisture", Value: 80, Operator: "张三"},
		{PlantID: 1, Day: "2026-12-14", Code: "cake_moisture", Value: 76, Operator: "李四"},
		{PlantID: 1, Day: "2026-12-13", Code: "sludge_moisture", Value: 99, Operator: "化验员"},
		{PlantID: 1, Day: "2026-12-08", Code: "sludge_moisture", Value: 50, Operator: "张三"},
		{PlantID: 1, Day: "2026-12-15", Code: "cod_out", Value: 20, Operator: "张三"},
		{PlantID: 2, Day: "2026-12-15", Code: "sludge_moisture", Value: 70, Operator: "张三"},
	} {
		if err := h.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DB.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL,
		q INTEGER, dev_ts DATETIME, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec(`CREATE TABLE iot_adapter (id INTEGER PRIMARY KEY, plant_id INTEGER, sample_sec INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec(`INSERT INTO iot_adapter (id, plant_id, sample_sec) VALUES (1, 1, 60)`).Error; err != nil {
		t.Fatal(err)
	}
	recv := now.Add(-time.Minute)
	stale := now.Add(-16 * time.Minute)
	insertPoint := func(id int, plant uint, code string, value float64, q int, at time.Time, source string) {
		t.Helper()
		if err := h.DB.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, plant, code, value, q, at, at, source).Error; err != nil {
			t.Fatal(err)
		}
	}
	insertPoint(1, 1, "biogas_volume", 100, 0, recv.Add(-time.Minute), "mqtt")
	insertPoint(2, 1, "biogas_prod", 120.5, 0, recv, "mqtt")
	insertPoint(3, 1, "biogas_flow", 30, 0, recv, "mqtt")
	insertPoint(4, 1, "biogas_kwh", 18, 0, recv, "mqtt")
	insertPoint(5, 1, "biogas_volume", 999, 2, recv, "mqtt")
	insertPoint(6, 1, "biogas_volume", 888, 0, stale, "mqtt")
	insertPoint(7, 1, "biogas_volume", 777, 0, recv, "simulated")
	insertPoint(8, 2, "biogas_volume", 50, 0, recv, "mqtt")
	insertPoint(9, 1, "biogas_overflow", 12, 0, recv, "mqtt")

	rows := t29p5wRows(t, h, []model.Plant{
		{Base: model.Base{ID: 1}, ShortName: "甲厂", SludgeRoute: "厌氧消化"},
		{Base: model.Base{ID: 2}, ShortName: "乙厂"},
	}, now)
	a, b := rows[0], rows[1]
	if a["dry"] != p5aRound(10*(1-78.0/100)) || a["moisture"] != 78.0 || a["weighWet"] != 10.0 {
		t.Fatal(a["dry"], a["moisture"], a["weighWet"])
	}
	if a["scada"] != 8.0 || a["delta"] != -1.0 || a["closed"] != 50.0 {
		t.Fatal(a["scada"], a["delta"], a["closed"])
	}
	trips := a["trips"].([]gin.H)
	if len(trips) != 2 || trips[0]["code"] != "LN-1" || trips[1]["code"] != "LN-2" || trips[0]["signed"] != true {
		t.Fatal(trips)
	}
	if a["gas"] != 120.5 || a["showGas"] != true || a["gasPointCode"] != "biogas_prod" || a["gasFlow"] != 30.0 || a["gen"] != 18.0 {
		t.Fatal(a["gas"], a["gasPointCode"], a["gasFlow"], a["gen"], a["showGas"])
	}
	if a["gasFact"].(gin.H)["source"] != "measured" || a["gasFact"].(gin.H)["isDemo"] != false {
		t.Fatal(a["gasFact"])
	}
	if !t29p5wListHas(a["excludedDemo"].([]string), "磅单") || !t29p5wListHas(a["excludedDemo"].([]string), "含水率化验") || !t29p5wListHas(a["excludedDemo"].([]string), "联单") {
		t.Fatal(a["excludedDemo"])
	}
	for _, item := range []string{"磅单", "含水率化验", "干重", "沼气产气量", "沼气发电量", "沼气流量点"} {
		if t29p5wListHas(a["missing"].([]string), item) {
			t.Fatal(item, a["missing"])
		}
	}
	if b["gas"] != 50.0 || b["showGas"] != true || b["moisture"] != 70.0 || b["dry"] != p5aRound(6*(1-70.0/100)) || b["weighWet"] != 6.0 {
		t.Fatal(b["gas"], b["showGas"], b["moisture"], b["dry"], b["weighWet"], b["missing"])
	}
	if t29p5wListHas(b["missing"].([]string), "磅单") || t29p5wListHas(a["missing"].([]string), "沼气产气量") {
		t.Fatal(a["missing"], b["missing"])
	}
	if len(b["trips"].([]gin.H)) != 1 || b["trips"].([]gin.H)[0]["code"] != "OTHER" {
		t.Fatal(b["trips"])
	}
	raw := p5aResource(model.Plant{Base: model.Base{ID: 1}, SludgeRoute: "厌氧消化"}, map[string]any{"sludge": 7.0, "inflow": 10000.0, "power": 3000.0, "pv_gen": 100.0}, now)
	if raw["gas"].(float64) <= 0 || a["gas"] == raw["gas"] {
		t.Fatal(raw["gas"], a["gas"])
	}
	wantNet := p5aRound((3000 - 100 - 18) * t29p5wGridKgPerKWh)
	if a["netKg"] != wantNet || a["biogasCredit"] != "实测发电量" {
		t.Fatal(a["netKg"], wantNet, a["biogasCredit"])
	}
}

func TestT29P5WNoBiogasPointOmitsGas(t *testing.T) {
	h := p5aTestDB(t)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	row := t29p5wRows(t, h, []model.Plant{{Base: model.Base{ID: 3}, ShortName: "金湖厂", SludgeRoute: "THP+厌氧消化+沼气发电"}}, now)[0]
	if row["gas"] != nil || row["gen"] != nil || row["showGas"] != false || row["avoidedKg"] != nil {
		t.Fatal(row["gas"], row["gen"], row["showGas"], row["avoidedKg"])
	}
	missing := row["missing"].([]string)
	for _, item := range []string{"沼气流量点", "沼气产气量", "沼气发电量", "磅单", "含水率化验", "联单", "签收"} {
		if !t29p5wListHas(missing, item) {
			t.Fatal(missing)
		}
	}
	if t29p5wListHas(missing, "沼气流量点未达实测") {
		t.Fatal(missing)
	}
	wantNet := p5aRound((3000 - 300) * t29p5wGridKgPerKWh)
	if row["netKg"] != wantNet || row["biogasCredit"] != "未计入" {
		t.Fatal(row["netKg"], wantNet)
	}
	if len(row["trips"].([]gin.H)) != 0 {
		t.Fatal(row["trips"])
	}
}

func TestT29P5WBiogasQuality(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	cases := []struct {
		name     string
		code     string
		value    float64
		q        int
		age      time.Duration
		source   string
		sample   int
		show     bool
		wantGas  any
		wantFlow any
		miss     string
	}{
		{"过期", "biogas_volume", 10, 0, 16 * time.Minute, "mqtt", 0, false, nil, nil, "沼气流量点未达实测"},
		{"质量位", "biogas_volume", 10, 3, time.Minute, "mqtt", 0, false, nil, nil, "沼气流量点未达实测"},
		{"模拟", "biogas_volume", 10, 0, time.Minute, "simulated", 0, false, nil, nil, "沼气流量点未达实测"},
		{"种子", "biogas_volume", 10, 0, time.Minute, "seed", 0, false, nil, nil, "沼气流量点未达实测"},
		{"只有瞬时流量", "biogas_flow", 30, 0, time.Minute, "mqtt", 0, false, nil, 30.0, "沼气产气量"},
		{"长周期仍新鲜", "biogas_volume", 42, 0, 20 * time.Minute, "mqtt", 600, true, 42.0, nil, ""},
		{"长周期过期", "biogas_volume", 42, 0, 31 * time.Minute, "mqtt", 600, false, nil, nil, "沼气流量点未达实测"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := p5aTestDB(t)
			t29p5wInstallLatest(t, h)
			if tc.sample > 0 {
				if err := h.DB.Exec(`INSERT INTO iot_adapter (id, plant_id, sample_sec) VALUES (1, 1, ?)`, tc.sample).Error; err != nil {
					t.Fatal(err)
				}
			}
			at := now.Add(-tc.age)
			if err := h.DB.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (1, 1, ?, ?, ?, ?, ?, ?)`,
				tc.code, tc.value, tc.q, at, at, tc.source).Error; err != nil {
				t.Fatal(err)
			}
			row := t29p5wRows(t, h, []model.Plant{{Base: model.Base{ID: 1}, SludgeRoute: "厌氧消化"}}, now)[0]
			if row["showGas"] != tc.show || row["gas"] != tc.wantGas || row["gasFlow"] != tc.wantFlow {
				t.Fatal(row["showGas"], row["gas"], row["gasFlow"])
			}
			if tc.miss != "" && !t29p5wListHas(row["missing"].([]string), tc.miss) {
				t.Fatal(row["missing"])
			}
			if tc.show && t29p5wListHas(row["missing"].([]string), "沼气产气量") {
				t.Fatal(row["missing"])
			}
		})
	}
}

func TestT29P5WBrokenLatestIsMissing(t *testing.T) {
	h := p5aTestDB(t)
	if err := h.DB.Exec(`CREATE TABLE iot_point_latest (id INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	row := t29p5wRows(t, h, []model.Plant{{Base: model.Base{ID: 1}, SludgeRoute: "厌氧消化"}}, now)[0]
	if row["gas"] != nil || row["showGas"] != false || !t29p5wListHas(row["missing"].([]string), "沼气流量点") {
		t.Fatal(row["gas"], row["missing"])
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	var ids = []uint{1}
	g := r.Group("/api", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}) })
	p5aRoutes(h, g)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/p5/wwtp/sludge?plantId=1", nil))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var body struct {
		Code int
		Data struct {
			Rows []map[string]any
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != 0 || len(body.Data.Rows) != 1 || body.Data.Rows[0]["gas"] != nil || body.Data.Rows[0]["showGas"] != false {
		t.Fatal(w.Body.String())
	}
	trips, ok := body.Data.Rows[0]["trips"].([]any)
	if !ok || len(trips) != 0 {
		t.Fatal(body.Data.Rows[0]["trips"])
	}
}

func TestT29P5WMigrateTwice(t *testing.T) {
	h := p5aTestDB(t)
	h.t29p5wMigrate()
	h.t29p5wMigrate()
	if !h.DB.Migrator().HasTable(&t29p5wWeighTicket{}) || !h.DB.Migrator().HasTable(&t29p5wManifest{}) {
		t.Fatal("表未建")
	}
}

func t29p5wRows(t *testing.T, h *H, plants []model.Plant, now time.Time) []gin.H {
	t.Helper()
	ids := make([]uint, len(plants))
	for i, p := range plants {
		ids[i] = p.ID
	}
	rows, err := h.p5aResources(p5aQuery{ids: ids, plants: plants, now: now, period: dsl.TimeRange{Start: now.Add(-7 * 24 * time.Hour), End: now}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(plants) {
		t.Fatalf("rows %d", len(rows))
	}
	return rows
}

func t29p5wInstallLatest(t *testing.T, h *H) {
	t.Helper()
	if err := h.DB.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL,
		q INTEGER, dev_ts DATETIME, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec(`CREATE TABLE iot_adapter (id INTEGER PRIMARY KEY, plant_id INTEGER, sample_sec INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
}

func t29p5wListHas(list []string, item string) bool {
	for _, have := range list {
		if have == item {
			return true
		}
	}
	return false
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestT29P5WMoistureRejectsOutOfRange(t *testing.T) {
	h := p5aTestDB(t)
	h.t29p5wMigrate()
	if err := h.DB.AutoMigrate(&BizLabRecord{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, ckCST)
	wet := 10.0
	if err := h.DB.Create(&t29p5wWeighTicket{PlantID: 1, TicketNo: "W", WeighedAt: now.Add(-time.Hour), WetT: &wet, Source: "measured"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&BizLabRecord{PlantID: 1, Day: "2026-12-15", Code: "sludge_moisture", Value: 120, Operator: "张三"}).Error; err != nil {
		t.Fatal(err)
	}
	row := t29p5wRows(t, h, []model.Plant{{Base: model.Base{ID: 1}}}, now)[0]
	if row["moisture"] != nil || row["dry"] != nil || !t29p5wListHas(row["missing"].([]string), "含水率化验") || !t29p5wListHas(row["missing"].([]string), "干重") {
		t.Fatal(row["moisture"], row["dry"], row["missing"])
	}
	if math.Abs(row["weighWet"].(float64)-10) > 0.001 {
		t.Fatal(row["weighWet"])
	}
}
