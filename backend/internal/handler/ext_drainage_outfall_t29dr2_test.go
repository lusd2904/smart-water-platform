package handler

import (
	"fmt"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29dr2TestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:t29dr2_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.MonitorPoint{}, &IotProperty{}, &IotBind{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY, plant_id INTEGER NOT NULL, point_code VARCHAR(128) NOT NULL,
		value DOUBLE NULL, q INTEGER NOT NULL, dev_ts DATETIME NULL, recv_ts DATETIME NOT NULL, source VARCHAR(16) NOT NULL
	)`).Error; err != nil {
		t.Fatal(err)
	}
	return &H{DB: db}
}

func t29dr2AddLatest(t *testing.T, h *H, plantID, targetID uint, code, product, prop string, sampleSec int, value *float64, q int, source string, devTS, recvTS time.Time) {
	t.Helper()
	target := "outfall"
	kind := "flow"
	if product == "river_section" {
		target = "river"
		kind = "quality"
	}
	point := model.MonitorPoint{PlantID: plantID, Code: code, Kind: kind, Target: target, TargetID: targetID}
	if err := h.DB.Create(&point).Error; err != nil {
		t.Fatal(err)
	}
	property := IotProperty{ProductKey: product, Code: prop, SampleSec: sampleSec}
	if err := h.DB.Where("product_key = ? AND code = ?", product, prop).FirstOrCreate(&property).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotBind{ProductKey: product, PropCode: prop, Target: "monitor", TargetID: point.ID, TargetCode: code}).Error; err != nil {
		t.Fatal(err)
	}
	var nullable any
	if value != nil {
		nullable = *value
	}
	if err := h.DB.Exec(`INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,dev_ts,recv_ts,source) VALUES(?,?,?,?,?,?,?,?)`, point.ID, plantID, code, nullable, q, devTS, recvTS, source).Error; err != nil {
		t.Fatal(err)
	}
}

func TestT29DR2LatestRequiresMQTTQualityAndFreshness(t *testing.T) {
	h := t29dr2TestDB(t)
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	validValue := 12.5
	staleValue := 100.0
	seedValue := 90.0
	badQualityValue := 80.0
	t29dr2AddLatest(t, h, 1, 7, "bad-q", "outfall_monitor", "flow", 30, &badQualityValue, 6, "mqtt", now.Add(-time.Minute), now.Add(-time.Minute))
	t29dr2AddLatest(t, h, 1, 7, "seed", "outfall_monitor", "flow", 30, &seedValue, 0, "seed", now.Add(-time.Minute), now.Add(-time.Minute))
	t29dr2AddLatest(t, h, 1, 7, "stale", "outfall_monitor", "flow", 30, &staleValue, 0, "mqtt", now.Add(-16*time.Minute), now.Add(-16*time.Minute))
	t29dr2AddLatest(t, h, 1, 7, "valid", "outfall_monitor", "flow", 30, &validValue, 0, "mqtt", now.Add(-time.Minute), now.Add(-time.Minute))

	got := h.t29dr2ReadLatest([]uint{1}, []uint{7}, "outfall", "flow", "outfall_monitor", []string{"flow"}, now)
	value, ok := got[7]["flow"]
	if !ok || value.Value != validValue || !value.AsOf.Equal(now.Add(-time.Minute)) {
		t.Fatalf("latest=%+v found=%v, want valid MQTT value %v", value, ok, validValue)
	}
}

func TestT29DR2LatestUsesThreeSamplingPeriodsWhenLonger(t *testing.T) {
	h := t29dr2TestDB(t)
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	value := 3.2
	t29dr2AddLatest(t, h, 1, 9, "section-do", "river_section", "do", 600, &value, 0, "mqtt", now.Add(-20*time.Minute), now.Add(-20*time.Minute))

	got := h.t29dr2ReadLatest([]uint{1}, []uint{9}, "river", "quality", "river_section", []string{"do"}, now)
	if measurement, ok := got[9]["do"]; !ok || measurement.Value != value {
		t.Fatalf("latest=%+v found=%v, want value inside 3 sample periods", measurement, ok)
	}
}

func TestT29DR2LatestTreatsUnavailableSchemaAsMissing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t29dr2_missing?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	if got := h.t29dr2ReadLatest([]uint{1}, []uint{1}, "river", "quality", "river_section", []string{"cod"}, time.Now()); len(got) != 0 {
		t.Fatalf("missing schema returned readings: %+v", got)
	}
}

func TestT29DR2SectionNeedsAllQualityFactorsForCompliance(t *testing.T) {
	asOf := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	values := map[string]t29dr2LatestValue{
		"cod": {Value: 12, AsOf: asOf},
		"nh3": {Value: 0.2, AsOf: asOf},
		"tp":  {Value: 0.1, AsOf: asOf},
	}
	cod, nh3, tp, doVal, _, complete := t29dr2SectionMeasurement(values)
	if complete || cod == nil || nh3 == nil || tp == nil || doVal != nil {
		t.Fatalf("partial section readings cod=%v nh3=%v tp=%v do=%v complete=%v", cod, nh3, tp, doVal, complete)
	}
	if got := t29dr2ReachRate(0, 0); got != nil {
		t.Fatalf("reach rate without measured sections=%v, want null", got)
	}
	if got := t29dr2ReachRate(1, 2); got != 50.0 {
		t.Fatalf("reach rate=%v, want 50 from measured denominator", got)
	}
}

func TestT29DR2AlarmFactsIgnoreDemoDryFlowFlags(t *testing.T) {
	outs := []model.Outfall{
		{Base: model.Base{ID: 1}, DryFlow: true},
		{Base: model.Base{ID: 2}, DryFlow: false},
	}
	measured := map[uint]bool{2: true}
	real, demo := drOutfallAlarmCounts(outs, measured)
	if real != 1 || demo != 1 {
		t.Fatalf("real=%d demo=%d, want measured-only alarm and one demo sample", real, demo)
	}
}
