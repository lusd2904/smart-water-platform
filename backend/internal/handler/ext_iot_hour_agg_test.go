package handler

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"swplatform/internal/model"
)

func TestIotHourAggRestartPreservesSamples(t *testing.T) {
	db := iotAPITestDB(t)
	if err := db.AutoMigrate(&model.MetricPoint{}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(time.Hour).Add(10 * time.Minute)
	hour := at.Truncate(time.Hour)
	const deviceCode = "DEV-HOUR-AGG"
	const metricCode = "hourly_flow"

	first := newIotIngest(db)
	first.dev = map[string]*iotDevInfo{}
	first.binds = map[string][]iotBindInfo{}
	first.dev[deviceCode] = &iotDevInfo{Code: deviceCode, Product: "meter", PlantID: 1}
	first.binds[deviceCode] = []iotBindInfo{{
		Prop: "flow", Target: "metric", TargetCode: metricCode, Agg: "avg", SampleSec: 60,
		Rule: iotPropRule{Kind: "state", Lo: -10000, Hi: 10000, SampleSec: 60},
	}}
	first.handle(iotHourAggMessage(t, deviceCode, at, 10))
	first.handle(iotHourAggMessage(t, deviceCode, at.Add(time.Minute), 20))
	first.handle(iotHourAggMessage(t, deviceCode, at.Add(2*time.Minute), 30))
	first.Flush()
	first.rollMetrics(at.Add(time.Hour))

	var before model.MetricPoint
	if err := db.Where("plant_id = ? AND code = ? AND ts = ?", 1, metricCode, hour).First(&before).Error; err != nil {
		t.Fatalf("first instance did not persist the closed hour: %v", err)
	}
	if before.Value != 20 {
		t.Fatalf("first instance average = %v, want 20", before.Value)
	}

	// A fresh ingest has no process-local samples; the persistent hour state must
	// retain the first three readings and safely include the new one.
	second := newIotIngest(db)
	second.dev = map[string]*iotDevInfo{}
	second.binds = map[string][]iotBindInfo{}
	second.dev[deviceCode] = &iotDevInfo{Code: deviceCode, Product: "meter", PlantID: 1}
	second.binds[deviceCode] = first.binds[deviceCode]
	second.handle(iotHourAggMessage(t, deviceCode, at.Add(3*time.Minute), 40))
	second.Flush()
	second.rollMetrics(at.Add(time.Hour))

	var after model.MetricPoint
	if err := db.Where("plant_id = ? AND code = ? AND ts = ?", 1, metricCode, hour).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if math.Abs(after.Value-25) > 1e-9 {
		t.Fatalf("restarted hour average = %v, want 25 for all four samples", after.Value)
	}

	// A replay of the last source timestamp after another restart is idempotent.
	third := newIotIngest(db)
	third.dev = map[string]*iotDevInfo{}
	third.binds = map[string][]iotBindInfo{}
	third.dev[deviceCode] = &iotDevInfo{Code: deviceCode, Product: "meter", PlantID: 1}
	third.binds[deviceCode] = first.binds[deviceCode]
	third.handle(iotHourAggMessage(t, deviceCode, at.Add(3*time.Minute), 40))
	third.Flush()
	third.rollMetrics(at.Add(time.Hour))
	if err := db.Where("plant_id = ? AND code = ? AND ts = ?", 1, metricCode, hour).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if math.Abs(after.Value-25) > 1e-9 {
		t.Fatalf("duplicate replay changed average to %v, want 25", after.Value)
	}
}

func iotHourAggMessage(t *testing.T, code string, at time.Time, value float64) iotMsg {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"ts":    at.UnixMilli(),
		"props": map[string]float64{"flow": value},
	})
	if err != nil {
		t.Fatal(err)
	}
	return iotMsg{topic: "sw/v1/P01/meter/" + code + "/telemetry", body: body, recv: at}
}
