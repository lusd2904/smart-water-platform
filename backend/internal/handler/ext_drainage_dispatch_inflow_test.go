package handler

import (
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"
	"swplatform/internal/ts"
)

func inflowLoc() *time.Location { return time.FixedZone("CST", 8*3600) }

func inflowHours(plant uint, from, to time.Time, f func(time.Time) []float64) []model.MetricPoint {
	var pts []model.MetricPoint
	for ts := from; !ts.After(to); ts = ts.Add(time.Hour) {
		for _, v := range f(ts) {
			pts = append(pts, model.MetricPoint{PlantID: plant, Code: "inflow", TS: ts, Value: v})
		}
	}
	return pts
}

func mustInflow(t *testing.T, series []dispInflowPt, ts time.Time) dispInflowPt {
	t.Helper()
	for _, p := range series {
		if p.TS.Equal(ts) {
			return p
		}
	}
	t.Fatalf("缺少 %s", ts.Format(time.RFC3339))
	return dispInflowPt{}
}

func assertActual(t *testing.T, p dispInflowPt, want float64) {
	t.Helper()
	if p.Actual == nil || p.Forecast != nil || *p.Actual != want {
		t.Fatalf("%s 实测=%v 预测=%v，期望实测 %v", p.TS.Format(time.RFC3339), p.Actual, p.Forecast, want)
	}
}

func assertForecast(t *testing.T, p dispInflowPt, want float64) {
	t.Helper()
	if p.Forecast == nil || p.Actual != nil || *p.Forecast != want {
		t.Fatalf("%s 实测=%v 预测=%v，期望预测 %v", p.TS.Format(time.RFC3339), p.Actual, p.Forecast, want)
	}
}

// 近 7 天同一小时取均值；同小时多点先平均；整 7 天前的点不进均值；实测小时不被预测值替换。
func TestDispInflow72Persistence(t *testing.T) {
	loc := inflowLoc()
	now := time.Date(2026, 12, 11, 16, 30, 0, 0, loc)
	anchor := time.Date(2026, 12, 11, 16, 0, 0, 0, loc)
	day0 := time.Date(anchor.Year(), anchor.Month(), anchor.Day(), 0, 0, 0, 0, loc)
	pts := inflowHours(1, anchor.Add(-8*24*time.Hour), anchor, func(ts time.Time) []float64 {
		d := int(day0.Sub(time.Date(ts.Year(), ts.Month(), ts.Day(), 0, 0, 0, 0, loc)).Hours() / 24)
		switch ts.Hour() {
		case 15:
			if d == 7 {
				return []float64{999}
			}
			if d >= 0 && d <= 6 {
				return []float64{float64(70 - d*10)}
			}
		case 16:
			if ts.Equal(anchor.Add(-7 * 24 * time.Hour)) {
				return []float64{999}
			}
			if ts.Equal(anchor) {
				return []float64{10, 30}
			}
			return []float64{20}
		}
		return []float64{100}
	})
	// 别的厂的点不能混进来。
	pts = append(pts, model.MetricPoint{PlantID: 9, Code: "inflow", TS: anchor, Value: 1})

	got := dispBuildInflow72([]dispInflowMeta{{ID: 1, Name: "平江厂", Short: "平江"}}, pts, []uint{1}, now)
	if len(got.Plants) != 1 || got.Plants[0].Name != "平江厂" || got.Plants[0].Short != "平江" {
		t.Fatalf("厂 %+v", got.Plants)
	}
	if got.Anchor == nil || !got.Anchor.Equal(anchor) {
		t.Fatalf("锚点 %v，期望 %s", got.Anchor, anchor)
	}
	if got.Caliber != dispCaliber || !strings.Contains(got.Note, "数据截至 2026-12-11 16:00") || !strings.Contains(got.Note, "持续性") || !strings.Contains(got.Note, "7 天") {
		t.Fatalf("note/caliber: %s / %s", got.Note, got.Caliber)
	}
	if strings.Contains(got.Note, "未覆盖") {
		t.Fatalf("当前小时有数，不应回退: %s", got.Note)
	}
	series := got.Plants[0].Series
	if len(series) != dispInflowPast+dispInflowAhead {
		t.Fatalf("序列长度 %d，期望 %d", len(series), dispInflowPast+dispInflowAhead)
	}
	if !series[0].TS.Equal(anchor.Add(-47*time.Hour)) || !series[len(series)-1].TS.Equal(anchor.Add(24*time.Hour)) {
		t.Fatalf("序列端点 %s … %s", series[0].TS, series[len(series)-1].TS)
	}
	// 锚点前 1 h 是当天 15 点实测 70，不是 7 日均值 40。
	assertActual(t, mustInflow(t, series, anchor.Add(-time.Hour)), 70)
	// 锚点小时两个点 10、30，取平均 20，不是相加。
	assertActual(t, mustInflow(t, series, anchor), 20)
	assertForecast(t, mustInflow(t, series, anchor.Add(time.Hour)), 100)
	assertForecast(t, mustInflow(t, series, anchor.Add(2*time.Hour)), 100)
	// 12-12 15:00 在后 24 h 内。7 日均值为 40；若只看前 48 h 会得到 65，若带上整 7 天前的 999 也会偏离。
	assertForecast(t, mustInflow(t, series, anchor.Add(23*time.Hour)), 40)
	assertForecast(t, mustInflow(t, series, anchor.Add(24*time.Hour)), 20)
}

// 种子时间偏旧：锚点退到最后有数据的小时，未来点不把锚点拉到当前。
func TestDispInflow72AnchorFallback(t *testing.T) {
	loc := inflowLoc()
	now := time.Date(2026, 12, 11, 11, 20, 0, 0, loc)
	anchor := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	pts := inflowHours(1, anchor.Add(-8*24*time.Hour), anchor, func(ts time.Time) []float64 {
		if ts.Hour() == 10 {
			if ts.Equal(anchor.Add(-7 * 24 * time.Hour)) {
				return []float64{999}
			}
			return []float64{80}
		}
		return []float64{50}
	})
	pts = append(pts, model.MetricPoint{PlantID: 1, Code: "inflow", TS: now.Add(48 * time.Hour), Value: 12345})

	got := dispBuildInflow72([]dispInflowMeta{{ID: 1, Name: "平江厂", Short: "平江"}}, pts, []uint{1}, now)
	if got.Anchor == nil || !got.Anchor.Equal(anchor) {
		t.Fatalf("锚点 %v，期望 %s", got.Anchor, anchor)
	}
	if !strings.Contains(got.Note, "数据截至 2026-12-01 10:00") || !strings.Contains(got.Note, "未覆盖当前小时") {
		t.Fatalf("note: %s", got.Note)
	}
	series := got.Plants[0].Series
	assertActual(t, mustInflow(t, series, anchor), 80)
	assertForecast(t, mustInflow(t, series, anchor.Add(time.Hour)), 50)
	assertForecast(t, mustInflow(t, series, anchor.Add(24*time.Hour)), 80)
	if p := mustInflowMaybe(series, dispInflowHour(now, loc)); p != nil {
		t.Fatalf("不应出现当前小时 %s", p.TS)
	}
}

func mustInflowMaybe(series []dispInflowPt, ts time.Time) *dispInflowPt {
	for i := range series {
		if series[i].TS.Equal(ts) {
			return &series[i]
		}
	}
	return nil
}

func TestDispInflow72Empty(t *testing.T) {
	now := time.Date(2026, 12, 11, 11, 0, 0, 0, inflowLoc())
	got := dispBuildInflow72([]dispInflowMeta{{ID: 1, Name: "平江厂", Short: "平江"}}, nil, []uint{1}, now)
	if got.Anchor != nil {
		t.Fatalf("空数据不应有锚点 %v", got.Anchor)
	}
	if len(got.Plants) != 1 || len(got.Plants[0].Series) != 0 {
		t.Fatalf("空序列 %+v", got.Plants)
	}
	if !strings.Contains(got.Note, "没有 inflow") || got.Caliber != dispCaliber {
		t.Fatalf("note/caliber: %s / %s", got.Note, got.Caliber)
	}
	// 非 inflow 指标不能当成进厂水量。
	other := []model.MetricPoint{{PlantID: 1, Code: "cod_in", TS: now, Value: 30}}
	got = dispBuildInflow72([]dispInflowMeta{{ID: 1, Name: "平江厂", Short: "平江"}}, other, []uint{1}, now)
	if got.Anchor != nil || len(got.Plants[0].Series) != 0 {
		t.Fatalf("非 inflow 点不应出数 %+v", got)
	}
}

func TestDispInflow72PlantFilter(t *testing.T) {
	loc := inflowLoc()
	now := time.Date(2026, 12, 11, 16, 30, 0, 0, loc)
	anchor := time.Date(2026, 12, 11, 16, 0, 0, 0, loc)
	from := anchor.Add(-8 * 24 * time.Hour)
	pts := append(inflowHours(1, from, anchor, func(time.Time) []float64 { return []float64{11} }),
		inflowHours(2, from, anchor, func(time.Time) []float64 { return []float64{22} })...)
	pts = append(pts, model.MetricPoint{PlantID: 9, Code: "inflow", TS: anchor, Value: 77})
	metas := []dispInflowMeta{{ID: 1, Name: "平江厂", Short: "平江"}, {ID: 2, Name: "虎丘厂", Short: "虎丘"}}

	got := dispBuildInflow72(metas, pts, []uint{2}, now)
	if len(got.Plants) != 1 || got.Plants[0].ID != 2 || got.Plants[0].Name != "虎丘厂" {
		t.Fatalf("应只剩虎丘厂 %+v", got.Plants)
	}
	series := got.Plants[0].Series
	assertActual(t, mustInflow(t, series, anchor), 22)
	assertForecast(t, mustInflow(t, series, anchor.Add(time.Hour)), 22)

	none := dispBuildInflow72(metas, pts, nil, now)
	if len(none.Plants) != 0 || none.Anchor != nil {
		t.Fatalf("空 PlantIDs 应无厂 %+v anchor %v", none.Plants, none.Anchor)
	}
}

// 库内最后一点远早于 now 时，查询窗要跟着那个点走，而不是 now 往前 7 天（那样会查空）。
func TestDispInflow72DBOldAnchor(t *testing.T) {
	db := drSimDB(t)
	now := time.Date(2026, 12, 11, 11, 20, 0, 0, time.UTC)
	anchor := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	p1 := model.Plant{OrgID: 1, Name: "平江厂", ShortName: "平江", Status: "running"}
	p2 := model.Plant{OrgID: 2, Name: "虎丘厂", ShortName: "虎丘", Status: "running"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	var pts []model.MetricPoint
	for i := 0; i < 48; i++ {
		pts = append(pts, model.MetricPoint{PlantID: p1.ID, Code: "inflow", TS: anchor.Add(-time.Duration(i) * time.Hour), Value: 123})
	}
	pts = append(pts, model.MetricPoint{PlantID: p2.ID, Code: "inflow", TS: anchor.Add(10 * 24 * time.Hour), Value: 999})
	if err := db.Create(&pts).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db, TS: ts.SQLStore{DB: db}}
	got := h.dispInflow72([]uint{p1.ID}, []model.Plant{p1, p2}, now)
	if len(got.Plants) != 1 || got.Plants[0].ID != p1.ID || got.Plants[0].Short != "平江" {
		t.Fatalf("应只返回平江厂 %+v", got.Plants)
	}
	if got.Anchor == nil || !got.Anchor.Before(now.Add(-24*time.Hour)) {
		t.Fatalf("锚点应落在旧数据上，得到 %v", got.Anchor)
	}
	if got.Anchor.Sub(anchor).Abs() > time.Hour {
		t.Fatalf("锚点 %s，期望接近 %s", got.Anchor, anchor)
	}
	wantAsOf := got.Anchor.In(now.Location()).Format(dispInflowLayout)
	if !strings.Contains(got.Note, "数据截至 "+wantAsOf) || !strings.Contains(got.Note, "未覆盖") {
		t.Fatalf("note: %s", got.Note)
	}
	var sawF bool
	for _, pt := range got.Plants[0].Series {
		if pt.Actual != nil && *pt.Actual != 123 {
			t.Fatalf("实测被串厂或算错 %v @ %s", *pt.Actual, pt.TS)
		}
		if pt.Forecast != nil {
			sawF = true
			if *pt.Forecast != 123 {
				t.Fatalf("预测 %v", *pt.Forecast)
			}
		}
	}
	if !sawF {
		t.Fatal("旧数据应仍能外推")
	}
}
