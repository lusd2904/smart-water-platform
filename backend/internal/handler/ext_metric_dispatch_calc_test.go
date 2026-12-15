package handler

import (
	"math"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29d4TestInput(value float64, source string) t29d4Input {
	return t29d4Input{Value: &value, Source: source}
}

func t29d4TestNear(t *testing.T, got t29d4Value, want float64) {
	t.Helper()
	if got.Value == nil {
		t.Fatalf("value=<nil> want=%v (source=%s)", want, got.Source)
	}
	if math.Abs(*got.Value-want) > 0.01 {
		t.Fatalf("value=%v want=%v (source=%s)", *got.Value, want, got.Source)
	}
}

func TestT29D4SourceNormalizationAndMissing(t *testing.T) {
	measured := t29d4TestInput(12, t29d4SourceMeasured)
	got, ok := t29d4Normalize(measured)
	if !ok || !got.Assessable || got.Source != t29d4SourceMeasured {
		t.Fatalf("measured value should be assessable: %+v, ok=%v", got, ok)
	}
	measured.IsDemo = true
	got, ok = t29d4Normalize(measured)
	if !ok || got.Assessable || !got.IsDemo || got.Source != t29d4SourceSeed {
		t.Fatalf("demo data must be excluded from assessment: %+v, ok=%v", got, ok)
	}
	missing, ok := t29d4Normalize(t29d4Input{})
	if ok || missing.Value != nil || missing.Source != t29d4SourceMissing {
		t.Fatalf("absent input must stay null/missing: %+v, ok=%v", missing, ok)
	}
}

func TestT29D4MetricDictionaryEntries(t *testing.T) {
	want := map[string]bool{
		"inlet_hourly": false, "load_rate": false, "overflow_count": false, "overflow_volume": false,
		"intercept_multiple": false, "intercept_rate": false, "pump_kwh_per_kt": false,
		"leak_rate_rwl": false, "leak_rate_rbl": false, "pressure_pass_rate": false, "quality_pass_rate": false,
	}
	for _, metric := range mdMetricSeeds {
		if _, ok := want[metric.code]; ok {
			want[metric.code] = true
		}
	}
	for code, found := range want {
		if !found {
			t.Errorf("missing T29-D4 metric dictionary entry %q", code)
		}
	}
}

func TestT29D4HourlyInflowAndLoadRate(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	hour := time.Date(2026, 12, 16, 10, 0, 0, 0, loc)
	first, second, seed := 10.0, 20.0, 999.0
	points := []t29d4FlowPoint{
		{PlantID: 1, TS: hour.Add(5 * time.Minute), Value: &first, Source: t29d4SourceMeasured},
		{PlantID: 1, TS: hour.Add(40 * time.Minute), Value: &second, Source: t29d4SourceMeasured},
		{PlantID: 1, TS: hour.Add(50 * time.Minute), Value: &seed, Source: t29d4SourceSeed},
	}
	rows := t29d4HourlyInflow(points, hour, []uint{1, 2}, loc)
	if len(rows) != 2 || rows[0].Samples != 2 {
		t.Fatalf("unexpected hourly rows: %+v", rows)
	}
	t29d4TestNear(t, rows[0].Value, 15)
	if rows[1].Value.Value != nil || rows[1].Value.Source != t29d4SourceMissing {
		t.Fatalf("missing plant must not be treated as zero: %+v", rows[1])
	}
	cap := t29d4TestInput(1, t29d4SourceMeasured)
	load := t29d4LoadPct(rows[0].Value, cap)
	t29d4TestNear(t, load, 3.6)
	if load.Source != t29d4SourceMeasured || !load.Assessable {
		t.Fatalf("load source/assessment lost: %+v", load)
	}
	if sum := t29d4SumHourly(rows); sum.Value != nil || sum.Source != t29d4SourceMissing {
		t.Fatalf("sum with missing plant must be null: %+v", sum)
	}
}

func TestT29D4InterceptAndPumpEnergy(t *testing.T) {
	n0 := t29d4InterceptMultiple(t29d4TestInput(15, t29d4SourceMeasured), t29d4TestInput(10, t29d4SourceMeasured))
	t29d4TestNear(t, n0, 0.5)
	if got := t29d4InterceptMultiple(t29d4TestInput(15, t29d4SourceMeasured), t29d4TestInput(0, t29d4SourceMeasured)); got.Value != nil || got.Source != t29d4SourceMissing {
		t.Fatalf("zero dry weather flow must be missing: %+v", got)
	}
	rate := t29d4InterceptRate(t29d4TestInput(80, t29d4SourceMeasured), t29d4TestInput(100, t29d4SourceMeasured), t29d4TestInput(25, t29d4SourceMeasured))
	t29d4TestNear(t, rate, 80)
	fallback := t29d4InterceptRate(t29d4TestInput(80, t29d4SourceMeasured), t29d4Input{}, t29d4TestInput(20, t29d4SourceMeasured))
	t29d4TestNear(t, fallback, 80)
	if got := t29d4InterceptRate(t29d4TestInput(0, t29d4SourceMeasured), t29d4Input{}, t29d4Input{}); got.Value != nil {
		t.Fatalf("unknown mixed flow must not be fabricated: %+v", got)
	}
	kwh := t29d4PumpKWhPerKt(t29d4TestInput(200, t29d4SourceMeasured), t29d4TestInput(1000, t29d4SourceMeasured))
	t29d4TestNear(t, kwh, 200)
	if got := t29d4PumpKWhPerKt(t29d4TestInput(200, t29d4SourceMeasured), t29d4TestInput(0, t29d4SourceMeasured)); got.Value != nil {
		t.Fatalf("zero pumped volume must be missing: %+v", got)
	}
}

func TestT29D4CJJ92RequiresMeasuredCorrectionInputs(t *testing.T) {
	result := t29d4Cjj92(t29d4Cjj92Input{
		Supply: t29d4TestInput(10000, t29d4SourceMeasured), Sales: t29d4TestInput(8600, t29d4SourceMeasured),
		FreeAuth: t29d4TestInput(200, t29d4SourceMeasured), CorrMeter: t29d4TestInput(1, t29d4SourceMeasured),
		CorrLen: t29d4TestInput(0.8, t29d4SourceMeasured), CorrPress: t29d4TestInput(0.6, t29d4SourceMeasured),
		CorrFrost: t29d4TestInput(0, t29d4SourceMeasured),
	})
	t29d4TestNear(t, result.RwlPct, 12)
	t29d4TestNear(t, result.RblPct, 9.6)
	if result.Grade != t29d4Grade1 || !result.RblPct.Assessable {
		t.Fatalf("expected assessed grade one, got %+v", result)
	}
	missingCorrection := t29d4Cjj92(t29d4Cjj92Input{
		Supply: t29d4TestInput(10000, t29d4SourceMeasured), Sales: t29d4TestInput(8600, t29d4SourceMeasured),
		FreeAuth: t29d4TestInput(200, t29d4SourceMeasured), CorrMeter: t29d4TestInput(1, t29d4SourceMeasured),
		CorrLen: t29d4TestInput(0.8, t29d4SourceMeasured), CorrPress: t29d4TestInput(0.6, t29d4SourceMeasured),
	})
	if missingCorrection.RwlPct.Value == nil || missingCorrection.RblPct.Value != nil || missingCorrection.Grade != "" {
		t.Fatalf("missing correction must not be filled with zero: %+v", missingCorrection)
	}
	belowZero := t29d4Cjj92(t29d4Cjj92Input{
		Supply: t29d4TestInput(100, t29d4SourceMeasured), Sales: t29d4TestInput(95, t29d4SourceMeasured), FreeAuth: t29d4TestInput(0, t29d4SourceMeasured),
		CorrMeter: t29d4TestInput(10, t29d4SourceMeasured), CorrLen: t29d4TestInput(0, t29d4SourceMeasured),
		CorrPress: t29d4TestInput(0, t29d4SourceMeasured), CorrFrost: t29d4TestInput(0, t29d4SourceMeasured),
	})
	t29d4TestNear(t, belowZero.RblPct, 0)
	if belowZero.Grade != t29d4Grade1 {
		t.Fatalf("zero-clamped assessed RBL should be grade one, got %+v", belowZero)
	}
}

func TestT29D4OverflowEventsSeparateMeasuredAndPredicted(t *testing.T) {
	base := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	flow1, flow2, predicted, seed := 0.0, 6.0, 9.0, 12.0
	result := t29d4OverflowSummaryOf([]t29d4OverflowSample{
		{PointID: 1, TS: base, FlowM3h: &flow1, Source: t29d4SourceMeasured},
		{PointID: 1, TS: base.Add(5 * time.Minute), FlowM3h: &flow2, Source: t29d4SourceMeasured},
		{PointID: 1, TS: base.Add(time.Hour), FlowM3h: &predicted, Source: t29d4SourceEstimated, Predicted: true},
		{PointID: 2, TS: base, FlowM3h: &seed, Source: t29d4SourceSeed},
	}, 15*time.Minute)
	t29d4TestNear(t, result.Count, 1)
	t29d4TestNear(t, result.VolumeM3, 0.25)
	t29d4TestNear(t, result.PredictedCount, 1)
	if result.Count.Source != t29d4SourceMeasured || result.PredictedCount.Source != t29d4SourceEstimated || len(result.Excluded) != 1 || result.Excluded[0].Assessable {
		t.Fatalf("source isolation failed: %+v", result)
	}
	if got := t29d4OverflowSummaryOf([]t29d4OverflowSample{{PointID: 1, TS: base, FlowM3h: &flow1, Source: t29d4SourceMeasured}}, time.Minute); got.Count.Value == nil || *got.Count.Value != 0 || got.VolumeM3.Value == nil || *got.VolumeM3.Value != 0 {
		t.Fatalf("measured zero flow should report zero event and volume: %+v", got)
	}
	if got := t29d4OverflowSummaryOf([]t29d4OverflowSample{{PointID: 1, TS: base, FlowM3h: &flow2, Source: t29d4SourceMeasured}}, time.Minute); got.Count.Value == nil || *got.Count.Value != 1 || got.VolumeM3.Value != nil || got.VolumeM3.Source != t29d4SourceMissing {
		t.Fatalf("single flow sample cannot support a volume integral: %+v", got)
	}
	if got := t29d4OverflowSummaryOf([]t29d4OverflowSample{{PointID: 1, TS: base, FlowM3h: &seed, Source: t29d4SourceSeed}}, time.Minute); got.Count.Value != nil || got.Count.Source != t29d4SourceMissing {
		t.Fatalf("seed-only overflow must not enter assessment: %+v", got)
	}
}

func TestT29D4PressureAndQualityRatesExcludeUnassessableSamples(t *testing.T) {
	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	limit, p1, p2, p3, p4 := 0.28, 0.3, 0.2, 0.5, 0.4
	pressure := t29d4PressurePassRate([]t29d4PressureSample{
		{PointID: 1, TS: base, PressureMPa: &p1, LimitMPa: &limit, Source: t29d4SourceMeasured},
		{PointID: 1, TS: base.Add(90 * time.Minute), PressureMPa: &p2, LimitMPa: &limit, Source: t29d4SourceMeasured},
		{PointID: 1, TS: base.Add(45 * time.Minute), PressureMPa: &p4, LimitMPa: &limit, Source: t29d4SourceMeasured},
		{PointID: 2, TS: base, PressureMPa: &p3, LimitMPa: &limit, Source: t29d4SourceSeed},
	}, t29d4Input{})
	t29d4TestNear(t, pressure.t29d4Value, 50)
	if pressure.Assessable != 2 || pressure.Excluded != 1 {
		t.Fatalf("pressure denominator must include measured points only: %+v", pressure)
	}
	if got := t29d4PressurePassRate(nil, t29d4Input{}); got.Value != nil || got.Source != t29d4SourceMissing {
		t.Fatalf("no pressure samples must be missing: %+v", got)
	}
	measured := func(v float64) t29d4Input { return t29d4TestInput(v, t29d4SourceMeasured) }
	good := t29d4Gb5749Sample("factory", measured(0.3), measured(30), measured(1), measured(7))
	bad := t29d4Gb5749Sample("factory", measured(0.3), measured(29), measured(1), measured(7))
	missingContact := t29d4Gb5749Sample("factory", measured(0.3), t29d4Input{}, measured(1), measured(7))
	seed := t29d4Gb5749Sample("network", t29d4Input{Value: &p3, Source: t29d4SourceSeed}, measured(0.5), measured(1), measured(7))
	quality := t29d4QualityPassRate([]t29d4QualitySample{good, bad, missingContact, seed})
	t29d4TestNear(t, quality.t29d4Value, 50)
	if quality.Assessable != 2 || quality.Excluded != 2 {
		t.Fatalf("quality denominator must omit missing and seed samples: %+v", quality)
	}
	if got := t29d4QualityPassRate(nil); got.Value != nil || got.Source != t29d4SourceMissing {
		t.Fatalf("no quality samples must not become 100%%: %+v", got)
	}
}

func TestT29D4IotFreshnessAndScopedLatestRead(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	value := 42.0
	row := t29d4IotLatestRow{Value: &value, Q: 0, Source: "mqtt", RecvTS: now.Add(-14 * time.Minute)}
	if got := t29d4ClassifyIot(row, now, time.Minute); got.Source != t29d4SourceMeasured || !got.Assessable {
		t.Fatalf("fresh mqtt row should be measured: %+v", got)
	}
	row.RecvTS = now.Add(-16 * time.Minute)
	if got := t29d4ClassifyIot(row, now, time.Minute); got.Value != nil || got.Source != t29d4SourceMissing {
		t.Fatalf("stale mqtt row should be missing: %+v", got)
	}
	row.RecvTS = now
	row.Source = "simulated"
	if got := t29d4ClassifyIot(row, now, time.Minute); got.Source != t29d4SourceEstimated || got.Assessable {
		t.Fatalf("simulation must be estimated and excluded: %+v", got)
	}
	row.Source = "demo_feed"
	if got := t29d4ClassifyIot(row, now, time.Minute); got.Source != t29d4SourceSeed || !got.IsDemo || got.Assessable {
		t.Fatalf("demo feed must be marked seed: %+v", got)
	}

	db, err := gorm.Open(sqlite.Open("file:t29d4_iot?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	missingTable := t29d4QueryIotLatest(db, []uint{7}, []string{"inflow"}, now, time.Minute)
	if missingTable.OK || missingTable.ByKey[t29d4IotKey(7, "inflow")].Value != nil {
		t.Fatalf("missing latest table must be non-error missing data: %+v", missingTable)
	}
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?), (?, ?, ?, ?, ?, ?, ?, ?)`,
		1, 7, "inflow", 10, 0, now, now, "mqtt", 2, 8, "inflow", 99, 0, now, now, "mqtt").Error; err != nil {
		t.Fatal(err)
	}
	read := t29d4QueryIotLatest(db, []uint{7}, []string{"inflow"}, now, time.Minute)
	if !read.OK || len(read.Rows) != 1 {
		t.Fatalf("latest query should enforce plant scope: %+v", read)
	}
	t29d4TestNear(t, read.ByKey[t29d4IotKey(7, "inflow")], 10)
}
