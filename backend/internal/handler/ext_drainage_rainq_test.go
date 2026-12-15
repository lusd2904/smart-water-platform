package handler

import (
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestDrRainFilterSamples(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		readings   []drRainSample
		seeds      []drRainSample
		iotPoints  map[uint]bool
		wantCount  int
		wantRate   float64
		wantStale  bool
		wantSource string
		wantValues []float64
		wantLatest *time.Time
	}{
		{
			name:     "invalid q values are excluded",
			readings: []drRainSample{{PointID: 1, TS: now, Value: 90, Q: iotQRange}, {PointID: 1, TS: now, Value: 70, Q: iotQSpike}},
			seeds:    []drRainSample{{TS: now, Value: 2, Q: iotQOK}}, wantCount: 1, wantRate: 0, wantStale: true, wantSource: "seed",
			wantValues: []float64{2},
		},
		{
			name:     "all invalid falls back to stale seed",
			readings: []drRainSample{{TS: now, Value: 10, Q: iotQMissing}, {TS: now, Value: 20, Q: iotQRange}, {TS: now, Value: 30, Q: iotQFlat}, {TS: now, Value: 40, Q: iotQSpike}, {TS: now, Value: 50, Q: iotQMaint}, {TS: now, Value: 60, Q: iotQFault}},
			seeds:    []drRainSample{{TS: now, Value: 1.5, Q: iotQOK}}, wantCount: 1, wantRate: 0, wantStale: true, wantSource: "seed",
			wantValues: []float64{1.5},
		},
		{
			name:      "mixed readings retain normal samples",
			readings:  []drRainSample{{PointID: 1, TS: now.Add(-5 * time.Minute), Value: 4, Q: iotQOK}, {PointID: 1, TS: now, Value: 80, Q: iotQMaint}},
			iotPoints: map[uint]bool{1: true}, seeds: []drRainSample{{TS: now, Value: 1, Q: iotQOK}}, wantCount: 1, wantRate: 50, wantStale: false, wantSource: "iot",
			wantValues: []float64{4},
			wantLatest: drRainTestTime(now.Add(-5 * time.Minute)),
		},
		{
			name:      "old normal readings are stale",
			readings:  []drRainSample{{PointID: 1, TS: now.Add(-drRainFreshness - time.Minute), Value: 4, Q: iotQOK}},
			iotPoints: map[uint]bool{1: true},
			wantCount: 1, wantRate: 100, wantStale: true, wantSource: "stale",
			wantValues: []float64{4},
			wantLatest: drRainTestTime(now.Add(-drRainFreshness - time.Minute)),
		},
		{
			name:      "future normal reading is excluded and seed stays seed-sourced",
			readings:  []drRainSample{{PointID: 1, TS: now.Add(time.Minute), Value: 99, Q: iotQOK}},
			seeds:     []drRainSample{{PointID: 1, TS: now.Truncate(time.Hour), Value: 2, Q: iotQOK}},
			iotPoints: map[uint]bool{1: true}, wantCount: 1, wantRate: 0, wantStale: true, wantSource: "seed",
			wantValues: []float64{2},
		},
		{
			name:      "fresh unbound rows do not claim IoT provenance",
			readings:  []drRainSample{{PointID: 1, TS: now, Value: 2, Q: iotQOK}},
			wantCount: 1, wantRate: 100, wantSource: "seed", wantValues: []float64{2}, wantLatest: &now,
		},
		{
			name:      "mixed bound and seed rows do not claim pure IoT provenance",
			readings:  []drRainSample{{PointID: 1, TS: now, Value: 2, Q: iotQOK}, {PointID: 2, TS: now.Add(-time.Minute), Value: 1, Q: iotQOK}},
			iotPoints: map[uint]bool{1: true}, wantCount: 2, wantRate: 100, wantSource: "seed",
			wantValues: []float64{1, 2}, wantLatest: &now,
		},
		{
			name:      "freshness threshold is inclusive",
			readings:  []drRainSample{{PointID: 1, TS: now.Add(-drRainFreshness), Value: 4, Q: iotQOK}},
			iotPoints: map[uint]bool{1: true}, wantCount: 1, wantRate: 100, wantSource: "iot",
			wantValues: []float64{4}, wantLatest: drRainTestTime(now.Add(-drRainFreshness)),
		},
		{
			name: "no readings and no seeds stays stale", wantStale: true, wantSource: "stale",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, quality := drRainFilterSamples(tt.readings, tt.seeds, tt.iotPoints, now)
			if len(got) != tt.wantCount || quality.ValidRate != tt.wantRate || quality.Stale != tt.wantStale || quality.Source != tt.wantSource {
				t.Fatalf("samples=%d quality=%+v, want samples=%d rate=%v stale=%v source=%s", len(got), quality, tt.wantCount, tt.wantRate, tt.wantStale, tt.wantSource)
			}
			for i, want := range tt.wantValues {
				if got[i].Value != want {
					t.Fatalf("sample %d value=%v, want %v", i, got[i].Value, want)
				}
			}
			if tt.wantLatest == nil && quality.LatestValidAt != nil {
				t.Fatalf("latest valid at=%s, want nil", quality.LatestValidAt)
			}
			if tt.wantLatest != nil && (quality.LatestValidAt == nil || !quality.LatestValidAt.Equal(*tt.wantLatest)) {
				t.Fatalf("latest valid at=%v, want %s", quality.LatestValidAt, tt.wantLatest)
			}
		})
	}
}

func drRainTestTime(t time.Time) *time.Time { return &t }

func TestDrRainReadFiltersQualityAndFutureRows(t *testing.T) {
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&model.MonitorPoint{}, &model.MonitorReading{}, &IotBind{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE monitor_readings ADD COLUMN q INTEGER").Error; err != nil {
		t.Fatal(err)
	}
	point := model.MonitorPoint{PlantID: 1, Code: "RAIN-Q", Name: "雨量站", Kind: "rain", Last: 2}
	if err := db.Create(&point).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "RAIN-IOT", PropCode: "rain", Target: "monitor", TargetID: point.ID}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rows := []model.MonitorReading{
		{PointID: point.ID, TS: now.Add(-10 * time.Minute), Value: 5},
		{PointID: point.ID, TS: now.Add(-5 * time.Minute), Value: 99},
		{PointID: point.ID, TS: now.Add(time.Minute), Value: 1000},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, q := range []int8{iotQOK, iotQRange, iotQOK} {
		if err := db.Exec("UPDATE monitor_readings SET q = ? WHERE id = ?", q, rows[i].ID).Error; err != nil {
			t.Fatal(err)
		}
	}

	h := &H{DB: db}
	keys, rain, stations, quality := h.drRainHourlyQualityAt([]uint{1}, 6, now)
	if stations != 1 || len(keys) != 1 || rain[keys[0]] != 5 {
		t.Fatalf("quality-filtered rainfall=%v keys=%v stations=%d, want only 5mm from the good row", rain, keys, stations)
	}
	if quality.ValidRate != 50 || quality.Source != "iot" || quality.Stale || quality.LatestValidAt == nil || !quality.LatestValidAt.Equal(now.Add(-10*time.Minute)) {
		t.Fatalf("rain quality=%+v, want 50%% fresh IoT with latest valid timestamp", quality)
	}
	if level := drLevelOf(rain[keys[0]], nil); level != 0 {
		t.Fatalf("invalid readings changed response grade to %d", level)
	}
	joint := h.drJointRainByPlant([]uint{1}, now.Add(time.Hour))
	if !joint[1].Available || !joint[1].Has1h || joint[1].Rain1h != 1000 {
		// At this later evaluation time the formerly future q=0 observation
		// is historical and may be used, even though it is now stale.
		t.Fatalf("joint warning should retain stale q=0 history: %+v", joint)
	}

	if err := db.Exec("UPDATE monitor_readings SET q = ?", iotQFault).Error; err != nil {
		t.Fatal(err)
	}
	_, fallback, _, quality := h.drRainHourlyQualityAt([]uint{1}, 6, now)
	if fallback[now.Truncate(time.Hour).Unix()] != 2 || quality.ValidRate != 0 || quality.Source != "seed" || !quality.Stale || quality.LatestValidAt != nil {
		t.Fatalf("all invalid must use stale Last fallback: rain=%v quality=%+v", fallback, quality)
	}
	if err := db.Exec("UPDATE monitor_readings SET q = NULL").Error; err != nil {
		t.Fatal(err)
	}
	_, _, _, quality = h.drRainHourlyQualityAt([]uint{1}, 6, now)
	if quality.ValidRate != 0 || !quality.Stale {
		t.Fatalf("NULL q must not become normal: %+v", quality)
	}
	if err := db.Exec("UPDATE monitor_readings SET q = ?", iotQOK).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM iot_bind").Error; err != nil {
		t.Fatal(err)
	}
	_, _, _, quality = h.drRainHourlyQualityAt([]uint{1}, 6, now)
	if quality.Source != "seed" {
		t.Fatalf("unbound rows must not claim IoT provenance: %+v", quality)
	}
}
