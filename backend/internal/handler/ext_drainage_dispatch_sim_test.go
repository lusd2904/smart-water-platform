package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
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

func drSimDB(t *testing.T) *gorm.DB {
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
	err = db.AutoMigrate(
		&model.Plant{}, &model.DrainZone{}, &model.Outfall{}, &model.PumpStation{},
		&model.Household{}, &model.Manhole{}, &model.PipeSegment{}, &model.MonitorPoint{},
		&model.MonitorReading{}, &model.MetricPoint{}, &DrDispatchOrder{},
		&DrOverflowPriority{}, &DrPlantLink{}, &DrStorageCurve{},
	)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDrStorageCurveAndPriorityRules(t *testing.T) {
	pts := drStorageCurvePoints(7, 1, 10000)
	if len(pts) != 7 {
		t.Fatalf("档数 %d", len(pts))
	}
	if pts[0].Volume != 0 || pts[len(pts)-1].Volume != 10000 {
		t.Fatalf("端点库容 %v → %v", pts[0].Volume, pts[len(pts)-1].Volume)
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].Volume <= pts[i-1].Volume || pts[i].Remark != drSimCaliber {
			t.Fatalf("曲线未严格递增或缺少口径标注：%+v", pts[i])
		}
	}
	if drStorageCurvePoints(1, 1, 0) != nil {
		t.Fatal("零容积不应生成曲线")
	}
	dec := time.Date(2026, 12, 10, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))
	lv, inter := drDispatchPriorityAt("次要", "允许间歇冒溢；汛期升为一般", dec)
	if lv != "次要" || !inter {
		t.Fatalf("12 月次要区应为次要且允许间歇，得到 %s %v", lv, inter)
	}
	jul := time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC)
	lv, inter = drDispatchPriorityAt("次要", "允许间歇冒溢；汛期升为一般", jul)
	if lv != "一般" || inter {
		t.Fatalf("汛期次要区应升为一般，得到 %s %v", lv, inter)
	}
	lv, _ = drDispatchPriorityAt("一般", "汛期（6–9月）升为重点", jul)
	if lv != "重点" {
		t.Fatalf("汛期一般区应升为重点，得到 %s", lv)
	}
	win := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	lv, _ = drDispatchPriorityAt("一般", "学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点", win)
	if lv != "重点" {
		t.Fatalf("学校假期应升为重点，得到 %s", lv)
	}
	lv, _ = drDispatchPriorityAt("一般", "学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点", dec)
	if lv != "一般" {
		t.Fatalf("非假期学校片区保持一般，得到 %s", lv)
	}
	if math.Abs(drLinkCapacityM3h(1000)-math.Pi*0.5*0.5*3600) > 1e-6 {
		t.Fatalf("管径 1000mm 输送能力不符：%v", drLinkCapacityM3h(1000))
	}
	if drLinkCapacityM3h(0) != 0 {
		t.Fatal("无管径不应给出能力")
	}
}

func TestDrSimOverflowCountsAndPumpCut(t *testing.T) {
	plant := []drSimPlant{{ID: 1, Name: "平江厂", CapH: 1e9}}
	rain := []float64{10, 10, 10, 10, 10, 10}
	zone := func(prio string, inter bool) drSimZone {
		return drSimZone{ID: 1, PlantID: 1, AreaKm2: 1, Priority: prio, Intermittent: inter}
	}
	start := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	key := drSimCompute(plant, []drSimZone{zone("重点", false)}, rain, nil, start)
	minor := drSimCompute(plant, []drSimZone{zone("次要", true)}, rain, nil, start)
	wantVol := 10 * 1 * drSimRunoff * 1000 * 6
	if math.Abs(key.OverflowVolume-wantVol) > 1e-6 || math.Abs(minor.OverflowVolume-wantVol) > 1e-6 {
		t.Fatalf("溢流量 重点 %v 次要 %v，期望 %v", key.OverflowVolume, minor.OverflowVolume, wantVol)
	}
	if key.OverflowCount != 1 || minor.OverflowCount != 1 {
		t.Fatalf("连续 6 小时应各计 1 次，重点 %d 次要 %d", key.OverflowCount, minor.OverflowCount)
	}
	if key.KeyOverflowHours != 6 || minor.KeyOverflowHours != 0 {
		t.Fatalf("重点小时 %d，次要不应计入重点小时 %d", key.KeyOverflowHours, minor.KeyOverflowHours)
	}
	alt := []float64{10, 0, 10, 0, 10, 0}
	key = drSimCompute(plant, []drSimZone{zone("重点", false)}, alt, nil, start)
	minor = drSimCompute(plant, []drSimZone{zone("次要", true)}, alt, nil, start)
	if key.OverflowCount != 3 || minor.OverflowCount != 0 {
		t.Fatalf("间歇：重点应计 3 次、次要计 0 次，得到 %d / %d", key.OverflowCount, minor.OverflowCount)
	}
	if minor.OverflowVolume <= 0 {
		t.Fatal("次要区间歇溢流仍应累计溢流量")
	}

	z := drSimZone{ID: 2, PlantID: 1, Dry: 100, Pumps: []drSimPump{{ID: 9, Kind: "sewage", Capacity: 100, KwhPerM3: 0.1}}}
	base := drSimCompute(plant, []drSimZone{z}, make([]float64, 6), nil, start)
	cut := z
	cut.Pumps = []drSimPump{{ID: 9, Kind: "sewage", Capacity: 100, KwhPerM3: 0.1, Reduce: 50}}
	draft := drSimCompute(plant, []drSimZone{cut}, make([]float64, 6), nil, start)
	if base.OverflowVolume != 0 || draft.OverflowVolume <= 0 {
		t.Fatalf("减泵应产生溢流，不调度 %v 草稿 %v", base.OverflowVolume, draft.OverflowVolume)
	}
	if !(draft.PumpEnergyKwh < base.PumpEnergyKwh) || math.Abs(base.PumpEnergyKwh-60) > 1e-6 {
		t.Fatalf("电耗 不调度 %v 草稿 %v，期望不调度 60", base.PumpEnergyKwh, draft.PumpEnergyKwh)
	}
}

func TestDrApplySeriesAndMissingLink(t *testing.T) {
	zones := []drSimZone{{
		ID: 1, PlantID: 1,
		Pumps: []drSimPump{
			{ID: 1, Kind: "sewage", Capacity: 100, Level: 3, SeriesKey: "series:1"},
			{ID: 2, Kind: "sewage", Capacity: 80, Level: 2, SeriesKey: "series:1"},
			{ID: 3, Kind: "rain", Capacity: 50, Level: 1, SeriesKey: "series:1"},
			{ID: 4, Kind: "sewage", Capacity: 60, Level: 2},
		},
		Pools: []drSimPool{{ID: 8, Capacity: 1000, Stored: 400, Level: 2}},
	}}
	applied, warns, diverts := drApplySimActions(zones, nil, []drSimActionIn{
		{TargetType: "pump", TargetID: 1, Action: "减泵", Params: drSimParams{ReducePct: 20}},
		{TargetType: "plant", TargetID: 1, Action: "分流", Params: drSimParams{DivertPct: 15, ToPlantID: 2}},
	})
	if zones[0].Pumps[0].Reduce != 20 || zones[0].Pumps[1].Reduce != 20 {
		t.Fatalf("同管段连通组串联泵站应同步减泵，得到 %v %v", zones[0].Pumps[0].Reduce, zones[0].Pumps[1].Reduce)
	}
	if zones[0].Pumps[2].Reduce != 0 {
		t.Fatal("雨水泵站不应被污水串联带上")
	}
	if zones[0].Pumps[3].Reduce != 0 {
		t.Fatalf("无管段连通证据的孤立污水泵不应被错误串联，得到 %v", zones[0].Pumps[3].Reduce)
	}
	if len(diverts) != 0 || len(warns) != 1 || !strings.Contains(warns[0], "X25") {
		t.Fatalf("无互联边时分流不得落地：%v %v", warns, diverts)
	}
	if len(applied) != 1 || !strings.Contains(applied[0].Detail, "X23") {
		t.Fatalf("应记录串联同开：%+v", applied)
	}
	_, _, diverts = drApplySimActions(zones, []drSimLink{{From: 1, To: 2, Capacity: 50}}, []drSimActionIn{
		{TargetType: "plant", TargetID: 1, Action: "分流", Params: drSimParams{DivertPct: 15, ToPlantID: 2}},
	})
	if len(diverts) != 1 || diverts[0].Cap != 50 {
		t.Fatalf("有台账边时应落地分流：%+v", diverts)
	}
}

func TestDrParsePlanAndDeviation(t *testing.T) {
	cases := []struct {
		cmd, metric string
		value       float64
	}{
		{"前池液位降至 1.5m 运行", "level", 1.5},
		{"雨前放空至 20% 库容", "fill", 20},
		{"减泵 20%，前池液位上限放宽至 3.5m", "reduce", 20},
		{"进水削减 15%（分流）", "reduce", 15},
		{"调蓄纳蓄至 70% 库容", "fill", 70},
		{"维持运行", "none", 0},
	}
	for _, c := range cases {
		p := drParseDispatchPlan(c.cmd)
		if p.Metric != c.metric || (c.metric != "none" && math.Abs(p.Value-c.value) > 1e-6) {
			t.Fatalf("%s → %+v", c.cmd, p)
		}
	}
	lv := func(v float64) *float64 { x := v; return &x }
	pt := func(level, flow float64) drEffPoint {
		return drEffPoint{Level: lv(level), Flow: lv(flow)}
	}
	before := []drEffPoint{pt(2, 100), pt(2, 100)}
	after := []drEffPoint{pt(1.8, 80), pt(2.0, 80)}
	d := drEffDeviation(drPlan{Metric: "level", Value: 1.5, Unit: "m", OK: true}, before, after, "done", "monitor_readings")
	if d.Actual == nil || math.Abs(*d.Actual-1.9) > 1e-6 || d.Diff == nil || math.Abs(*d.Diff-0.4) > 1e-6 {
		t.Fatalf("液位偏差 %+v", d)
	}
	d = drEffDeviation(drPlan{Metric: "reduce", Value: 20, Unit: "%", OK: true}, before, after, "executing", "estimated")
	if d.Actual == nil || math.Abs(*d.Actual-20) > 1e-6 {
		t.Fatalf("削减偏差 %+v", d)
	}
	d = drEffDeviation(drPlan{Metric: "level", Value: 1.5, Unit: "m", OK: true}, nil, nil, "draft", "none")
	if d.Actual != nil || !strings.Contains(d.Note, "draft") {
		t.Fatalf("无实测的草稿不应给出实际值：%+v", d)
	}
}

func TestDrDispatchSeedIdempotentAndLinks(t *testing.T) {
	db := drSimDB(t)
	db.Create(&model.Plant{OrgID: 1, Name: "平江水质净化厂", ShortName: "平江厂", Capacity: 10})
	db.Create(&model.Plant{OrgID: 2, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8})
	db.Create(&model.DrainZone{PlantID: 1, Code: "Z1", Name: "东片区", AreaKm2: 5})
	db.Create(&model.DrainZone{PlantID: 1, Code: "Z2", Name: "西片区", AreaKm2: 12})
	db.Create(&model.Household{PlantID: 1, ZoneID: 2, Code: "HH1", Name: "实验学校", Industry: "学校"})
	db.Create(&model.Outfall{PlantID: 1, ZoneID: 1, Code: "CSO1", Kind: "cso", Diameter: 800, DryFlow: true})
	db.Create(&model.PumpStation{PlantID: 1, ZoneID: 1, Code: "ST1", Name: "东调蓄池", Kind: "storage", Capacity: 8000, Level: 2})
	db.Create(&model.Manhole{PlantID: 1, Code: "M1", Kind: "WS"})
	db.Create(&model.Manhole{PlantID: 1, Code: "M2", Kind: "WS"})
	db.Create(&model.PipeSegment{PlantID: 1, Code: "S1", Kind: "WS", UpID: 1, DownID: 2, Diameter: 800})
	kept := DrDispatchOrder{Code: "DD-KEEP", PlantID: 1, TargetType: "plant", TargetID: 1, TargetName: "平江厂", Command: "保持", Status: "done", Issuer: "原种子"}
	db.Create(&kept)

	h := &H{DB: db}
	drDispatchSimMigrate(h)
	drDispatchSimMigrate(h)

	var links, curves, pri, hist, keptN int64
	db.Model(&DrPlantLink{}).Count(&links)
	db.Model(&DrStorageCurve{}).Count(&curves)
	db.Model(&DrOverflowPriority{}).Count(&pri)
	db.Model(&DrDispatchOrder{}).Where("code LIKE ?", "DDH%").Count(&hist)
	db.Model(&DrDispatchOrder{}).Where("code = ?", "DD-KEEP").Count(&keptN)
	if links != 0 {
		t.Fatalf("同厂管段不应生成互联，得到 %d", links)
	}
	if curves != 7 {
		t.Fatalf("一座调蓄池应有 7 档曲线，得到 %d", curves)
	}
	if pri != 3 {
		t.Fatalf("2 个片区 + 1 个 CSO 应有 3 行优先级，得到 %d", pri)
	}
	if hist != 30 || keptN != 1 {
		t.Fatalf("应补 30 条且保留原指令，历史 %d 保留 %d", hist, keptN)
	}
	var school DrOverflowPriority
	db.Where("object_type = ? AND object_id = ?", "zone", 2).First(&school)
	if !strings.Contains(school.PeriodRule, "学校假期") || school.Level != "一般" {
		t.Fatalf("学校片区规则不符：%+v", school)
	}
	var small DrOverflowPriority
	db.Where("object_type = ? AND object_id = ?", "zone", 1).First(&small)
	if small.Level != "次要" {
		t.Fatalf("较小片区应为次要，得到 %s", small.Level)
	}
	var cso DrOverflowPriority
	db.Where("object_type = ?", "cso").First(&cso)
	if cso.Level != "重点" {
		t.Fatalf("晴天有水的 CSO 应为重点，得到 %s", cso.Level)
	}
	var curve DrStorageCurve
	db.Where("pool_id = ?", 1).Order("level desc").First(&curve)
	if curve.Volume != 8000 || curve.Remark != drSimCaliber || curve.Level != 4.5 {
		t.Fatalf("满池库容应等于有效容积：%+v", curve)
	}
	var statuses []string
	db.Model(&DrDispatchOrder{}).Where("code LIKE ?", "DDH%").Distinct("status").Pluck("status", &statuses)
	got := map[string]bool{}
	for _, s := range statuses {
		got[s] = true
	}
	for _, s := range []string{"draft", "issued", "executing", "done", "rejected"} {
		if !got[s] {
			t.Fatalf("历史指令缺状态 %s：%v", s, statuses)
		}
	}
	var plantIDs []uint
	db.Model(&DrDispatchOrder{}).Where("code LIKE ?", "DDH%").Distinct("plant_id").Pluck("plant_id", &plantIDs)
	if len(plantIDs) != 2 {
		t.Fatalf("两座厂都应出现在历史指令里，得到 %v", plantIDs)
	}
	var old DrDispatchOrder
	db.Where("code = ?", "DDH01").First(&old)
	if time.Since(old.CreatedAt) < 20*24*time.Hour {
		t.Fatalf("DDH01 应落在约 29 天前，实际 %s", old.CreatedAt)
	}
}

func TestDrPlantLinkSeedFromCrossSegment(t *testing.T) {
	db := drSimDB(t)
	db.Create(&model.Plant{OrgID: 11, Name: "甲厂", ShortName: "甲", Capacity: 5})
	db.Create(&model.Plant{OrgID: 12, Name: "乙厂", ShortName: "乙", Capacity: 5})
	db.Create(&model.Manhole{PlantID: 1, Code: "A", Kind: "WS"})
	db.Create(&model.Manhole{PlantID: 2, Code: "B", Kind: "WS"})
	db.Create(&model.PipeSegment{PlantID: 1, Code: "X", Kind: "WS", UpID: 1, DownID: 2, Diameter: 1000})
	h := &H{DB: db}
	drSeedPlantLinks(h)
	drSeedPlantLinks(h)
	var rows []DrPlantLink
	db.Find(&rows)
	if len(rows) != 1 || rows[0].FromPlantID != 1 || rows[0].ToPlantID != 2 || rows[0].Diameter != 1000 {
		t.Fatalf("应只留下一条跨厂边：%+v", rows)
	}
	if math.Abs(rows[0].Capacity-drLinkCapacityM3h(1000)) > 1e-6 || !strings.Contains(rows[0].Source, "pipe_segments") {
		t.Fatalf("能力或来源不符：%+v", rows[0])
	}
}

func drSimScope(c *gin.Context, ids []uint) {
	c.Set("sw.scope", &mw.Scope{PlantIDs: ids})
}

func TestDrDispatchSimulateReadonlyAndEffectScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := drSimDB(t)
	db.Create(&model.Plant{OrgID: 21, Name: "平江水质净化厂", ShortName: "平江厂", Capacity: 10})
	db.Create(&model.Plant{OrgID: 22, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8})
	db.Create(&model.DrainZone{PlantID: 1, Code: "Z1", Name: "东片区", AreaKm2: 10})
	db.Create(&model.PumpStation{PlantID: 1, ZoneID: 1, Code: "P1", Name: "东污水泵站", Kind: "sewage", Capacity: 3000, Level: 2, PumpCount: 3})
	h := &H{DB: db}
	drDispatchSimMigrate(h)
	var before int64
	db.Model(&DrDispatchOrder{}).Count(&before)

	r := gin.New()
	r.POST("/simulate", func(c *gin.Context) {
		drSimScope(c, []uint{1})
		h.drDispatchSimulate(c)
	})
	r.GET("/orders/:id/effect", func(c *gin.Context) {
		drSimScope(c, []uint{1})
		h.drDispatchEffect(c)
	})
	body := []byte(`{"actions":[{"targetType":"pump","targetId":1,"action":"减泵","params":{"reducePct":80}}]}`)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/simulate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("simulate %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Code int       `json:"code"`
		Data drSimResp `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code != 0 || !strings.Contains(out.Data.Note, drSimCaliber) || !strings.Contains(out.Data.Note, "X25") {
		t.Fatalf("返回缺少 note 或口径：%s", w.Body.String())
	}
	if out.Data.Baseline.Label != "不调度" || out.Data.Draft.Label != "草稿方案" {
		t.Fatalf("对比标签不符：%s / %s", out.Data.Baseline.Label, out.Data.Draft.Label)
	}
	if !(out.Data.Draft.PumpEnergyKwh < out.Data.Baseline.PumpEnergyKwh) || !(out.Data.Draft.OverflowVolume > out.Data.Baseline.OverflowVolume) {
		t.Fatalf("减泵后电耗应下降、溢流应上升：base %+v draft %+v", out.Data.Baseline, out.Data.Draft)
	}
	if len(out.Data.Applied) != 1 || !strings.Contains(out.Data.Applied[0].Detail, "X23") {
		t.Fatalf("未体现串联同开：%+v", out.Data.Applied)
	}
	var after int64
	db.Model(&DrDispatchOrder{}).Count(&after)
	var curveN int64
	db.Model(&DrStorageCurve{}).Count(&curveN)
	if after != before || curveN != 0 {
		t.Fatalf("simulate 不应写库，指令 %d→%d，曲线 %d", before, after, curveN)
	}

	var mine, other DrDispatchOrder
	db.Where("plant_id = ? AND code LIKE ?", 1, "DDH%").Order("id").First(&mine)
	db.Where("plant_id = ? AND code LIKE ?", 2, "DDH%").Order("id").First(&other)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/orders/99/effect", nil))
	if w.Code != 404 {
		t.Fatalf("不存在的指令应 404，得到 %d", w.Code)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/orders/%d/effect", other.ID), nil))
	if w.Code != 404 {
		t.Fatalf("他厂指令应 404，得到 %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/orders/%d/effect", mine.ID), nil))
	if w.Code != 200 {
		t.Fatalf("本厂指令 effect %d %s", w.Code, w.Body.String())
	}
	var eff struct {
		Data drEffResp `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &eff); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(eff.Data.Note, drSimCaliber) || len(eff.Data.Before.Series) != 6 || len(eff.Data.After.Series) != 6 {
		t.Fatalf("效果窗口应为前后各 6 小时：%s", w.Body.String())
	}
	if eff.Data.Order.PlantID != 1 {
		t.Fatalf("返回了别的厂：%+v", eff.Data.Order)
	}
}
