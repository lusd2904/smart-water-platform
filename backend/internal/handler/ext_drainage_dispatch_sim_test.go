package handler

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"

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
			{ID: 1, Kind: "sewage", Capacity: 100, Level: 3},
			{ID: 2, Kind: "sewage", Capacity: 80, Level: 2},
			{ID: 3, Kind: "rain", Capacity: 50, Level: 1},
		},
		Pools: []drSimPool{{ID: 8, Capacity: 1000, Stored: 400, Level: 2}},
	}}
	applied, warns, diverts := drApplySimActions(zones, nil, []drSimActionIn{
		{TargetType: "pump", TargetID: 1, Action: "减泵", Params: drSimParams{ReducePct: 20}},
		{TargetType: "plant", TargetID: 1, Action: "分流", Params: drSimParams{DivertPct: 15, ToPlantID: 2}},
	})
	if zones[0].Pumps[0].Reduce != 20 || zones[0].Pumps[1].Reduce != 20 {
		t.Fatalf("串联泵站应同步减泵，得到 %v %v", zones[0].Pumps[0].Reduce, zones[0].Pumps[1].Reduce)
	}
	if zones[0].Pumps[2].Reduce != 0 {
		t.Fatal("雨水泵站不应被污水串联带上")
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
