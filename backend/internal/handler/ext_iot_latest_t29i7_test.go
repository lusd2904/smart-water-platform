package handler

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29i7TestDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), fmt.Sprintf("%s.db", t.Name())) + "?cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestT29I7LatestBatchUpsertScopeAndFreshness(t *testing.T) {
	db := t29i7TestDB(t, &t29i7IotPointLatest{}, &IotBind{}, &IotProperty{})
	now := time.Now().Truncate(time.Second)
	if err := db.Create(&IotProperty{ProductKey: "meter", Code: "flow_in", SampleSec: 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "DEV-1", ProductKey: "meter", PropCode: "flow_in", Target: "monitor", TargetID: 10, TargetCode: "inflow"}).Error; err != nil {
		t.Fatal(err)
	}
	value := 123.5
	pointTS := now.Add(-20 * time.Minute)
	rows := []t29i7IotPointLatest{
		{PointID: 10, PlantID: 1, PointCode: "inflow", IotCode: "DEV-1", PropCode: "flow_in", Value: &value, Q: iotQOK, DevTS: &pointTS, RecvTS: pointTS, Source: "mqtt"},
		{PointID: 11, PlantID: 1, PointCode: "cod_out", IotCode: "DEV-2", PropCode: "cod", Value: &value, Q: iotQOK, DevTS: &pointTS, RecvTS: now.Add(-31 * time.Minute), Source: "mqtt"},
		{PointID: 20, PlantID: 2, PointCode: "inflow", IotCode: "DEV-3", PropCode: "flow_in", Value: &value, Q: iotQOK, DevTS: &pointTS, RecvTS: now, Source: "mqtt"},
	}
	if err := t29i7UpsertLatest(db, rows); err != nil {
		t.Fatal(err)
	}
	newValue := 999.0
	oldTS := now.Add(-time.Hour)
	if err := t29i7UpsertLatest(db, []t29i7IotPointLatest{{
		PointID: 10, PlantID: 1, PointCode: "wrong", IotCode: "OLD", PropCode: "old", Value: &newValue, Q: iotQRange, DevTS: &oldTS, RecvTS: now, Source: "seed",
	}}); err != nil {
		t.Fatal(err)
	}

	all, err := IotLatestByPlant(db, []uint{1})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("plant scope returned %d rows, want 2", len(all))
	}
	byID := map[uint]t29i7IotPointLatest{}
	for _, row := range all {
		byID[row.PointID] = row
	}
	if row := byID[10]; row.PointCode != "inflow" || row.IotCode != "DEV-1" || row.PropCode != "flow_in" || row.Value == nil || *row.Value != value {
		t.Fatalf("older upsert replaced latest mapping/value: %+v", row)
	}
	if !byID[10].Fresh || byID[11].Fresh {
		t.Fatalf("freshness did not use max(15m, 3*sample interval): %+v", all)
	}
	measured, err := IotLatestMeasuredByPlant(db, []uint{1})
	if err != nil || len(measured) != 1 || measured[0].PointID != 10 {
		t.Fatalf("measured filter = %+v, err=%v; want only fresh mqtt q=0 point", measured, err)
	}
	byPoint, err := IotLatestByPointIDs(db, []uint{1}, []uint{20})
	if err != nil || len(byPoint) != 0 {
		t.Fatalf("point lookup escaped plant scope: rows=%+v err=%v", byPoint, err)
	}
}

func TestT29I7LatestMissingTableIsMissingData(t *testing.T) {
	db := t29i7TestDB(t)
	rows, err := IotLatestByPlant(db, []uint{1})
	if err != nil || len(rows) != 0 {
		t.Fatalf("missing table should return empty data, rows=%+v err=%v", rows, err)
	}
}

func TestT29I7QualityAlarmClosesOnRecovery(t *testing.T) {
	db := t29i7TestDB(t, &model.Alarm{})
	g := &iotIngest{db: db}
	row := t29i7IotPointLatest{PointID: 7, PlantID: 3, PointCode: "inflow"}
	g.t29i7QualityAlarm(row, iotQRange)
	g.t29i7QualityAlarm(row, iotQRange)
	var count int64
	if err := db.Model(&model.Alarm{}).Where("source = ? AND status <> ?", "rule", "closed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("bad q should open one alarm, count=%d err=%v", count, err)
	}
	g.t29i7QualityAlarm(row, iotQOK)
	var alarm model.Alarm
	if err := db.Where("source = ? AND evidence = ?", "rule", "{\"kind\":\"iot_quality\",\"pointId\":7}").First(&alarm).Error; err != nil {
		t.Fatal(err)
	}
	if alarm.Status != "closed" || alarm.ClosedAt == nil {
		t.Fatalf("recovered quality alarm remains open: %+v", alarm)
	}
}

func TestT29I7OfflineAlarmsOpenAndClose(t *testing.T) {
	db := t29i7TestDB(t, &IotDevice{}, &IotAdapter{}, &model.Alarm{})
	created := time.Now().Add(-5 * time.Minute)
	last := created
	dev := IotDevice{Base: model.Base{CreatedAt: created}, IotCode: "DEV-OFF", PlantID: 4, LastSeen: &last, Online: true}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	adapter := IotAdapter{Base: model.Base{CreatedAt: created}, Name: "adapter-off", PlantID: 4, SampleSec: 60, LastHeartbeatAt: &last, Status: "online"}
	if err := db.Create(&adapter).Error; err != nil {
		t.Fatal(err)
	}
	g := &iotIngest{db: db, dev: map[string]*iotDevInfo{"DEV-OFF": {Secs: []int{60}}}}
	now := time.Now()
	g.checkAdapterOffline(now)
	var gotDev IotDevice
	var gotAdapter IotAdapter
	if err := db.First(&gotDev, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&gotAdapter, adapter.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotDev.Online || gotAdapter.Status != "offline" {
		t.Fatalf("offline state was not persisted: device=%+v adapter=%+v", gotDev, gotAdapter)
	}
	var open int64
	if err := db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&open).Error; err != nil || open != 2 {
		t.Fatalf("expected two offline alarms, count=%d err=%v", open, err)
	}

	recovered := now.Add(time.Second)
	if err := db.Model(&IotDevice{}).Where("id = ?", dev.ID).Update("last_seen", recovered).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&IotAdapter{}).Where("id = ?", adapter.ID).Update("last_heartbeat_at", recovered).Error; err != nil {
		t.Fatal(err)
	}
	g.checkAdapterOffline(now.Add(2 * time.Minute))
	if err := db.First(&gotDev, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&gotAdapter, adapter.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !gotDev.Online || gotAdapter.Status != "online" {
		t.Fatalf("recovery state was not persisted: device=%+v adapter=%+v", gotDev, gotAdapter)
	}
	if err := db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&open).Error; err != nil || open != 0 {
		t.Fatalf("offline alarms were not closed on recovery, count=%d err=%v", open, err)
	}
}

func TestT29I7AlarmLimitHookCanDisableLimit(t *testing.T) {
	previous := t29i7AlarmLimitHook
	t29i7AlarmLimitHook = func(_ *gorm.DB, iotCode, propCode string) (float64, bool) {
		if iotCode != "DEV-1" || propCode != "flow_in" {
			t.Errorf("hook received wrong binding: %s/%s", iotCode, propCode)
		}
		return 0, true
	}
	t.Cleanup(func() { t29i7AlarmLimitHook = previous })
	if got := t29i7ResolveAlarmLimit(nil, "DEV-1", "flow_in", 12.5); got != 0 {
		t.Fatalf("configured zero should disable the limit, got %v", got)
	}
	t29i7AlarmLimitHook = func(_ *gorm.DB, _, _ string) (float64, bool) { return 0, false }
	if got := t29i7ResolveAlarmLimit(nil, "DEV-1", "flow_in", 12.5); got != 12.5 {
		t.Fatalf("unconfigured hook should preserve the legacy limit, got %v", got)
	}
}

func t29i7TestIngest(t *testing.T, at time.Time) *iotIngest {
	t.Helper()
	db := t29i7TestDB(t, &t29i7IotPointLatest{}, &IotBind{}, &IotProperty{}, &IotDevice{}, &IotAdapter{}, &IotShadow{}, &IotStatsHour{}, &IotMonReading{}, &IotDevReading{}, &model.MetricPoint{}, &model.Alarm{})
	for _, query := range []string{
		"CREATE UNIQUE INDEX t29i7_monitor_unique ON monitor_readings(point_id, ts)",
		"CREATE UNIQUE INDEX t29i7_device_unique ON device_readings(device_id, code, ts)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&IotDevice{Base: model.Base{CreatedAt: at}, IotCode: "DEV-1", ProductKey: "meter", PlantID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	g := newIotIngest(db)
	g.dev = map[string]*iotDevInfo{"DEV-1": {Code: "DEV-1", Product: "meter", PlantID: 1, t29i7CreatedAt: at, Secs: []int{60, 300}}}
	g.binds = map[string][]iotBindInfo{"DEV-1": {
		{Prop: "flow_in", Target: "monitor", TargetCode: "IOT-PHYSICAL-FLOW", TargetID: 10, SampleSec: 60, Rule: iotPropRule{Kind: "analog", Lo: 0, Hi: 100, SampleSec: 60}},
		{Prop: "flow_in", Target: "metric", TargetCode: "inflow", TargetID: 1, SampleSec: 60, Agg: "avg"},
		{Prop: "cod", Target: "monitor", TargetCode: "IOT-PHYSICAL-COD", TargetID: 11, SampleSec: 300, Rule: iotPropRule{Kind: "analog", Lo: 0, Hi: 100, SampleSec: 300}},
		{Prop: "cod", Target: "metric", TargetCode: "cod_out", TargetID: 1, SampleSec: 300, Agg: "avg"},
	}}
	return g
}

func t29i7Send(t *testing.T, g *iotIngest, at, recv time.Time, props map[string]any, source string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"ts": at.UnixMilli(), "props": props, "source": source})
	if err != nil {
		t.Fatal(err)
	}
	g.handle(iotMsg{topic: "sw/v1/P01/meter/DEV-1/telemetry", body: body, recv: recv})
}

func TestT29I7PartialReportingUsesEachPropertyPeriod(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	g := t29i7TestIngest(t, base)
	t29i7Send(t, g, base, base, map[string]any{"flow_in": 10, "cod": 20}, "mqtt")
	g.Flush()
	for _, sec := range []int{181, 900} {
		at := base.Add(time.Duration(sec) * time.Second)
		t29i7Send(t, g, at, at, map[string]any{"flow_in": 11}, "mqtt")
		g.Flush()
		g.t29i7CheckPointMissing(at)
		var open int64
		if err := g.db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&open).Error; err != nil || open != 0 {
			t.Fatalf("premature missing alarm at %ds: %d, %v", sec, open, err)
		}
	}
	now := base.Add(901 * time.Second)
	g.t29i7CheckPointMissing(now)
	g.t29i7CheckPointMissing(now.Add(time.Second))
	var latest t29i7IotPointLatest
	if err := g.db.First(&latest, "point_id = ?", 11).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Q != iotQMissing || latest.Value != nil || !latest.RecvTS.Equal(base) {
		t.Fatalf("missing attribute still looks measured: %+v", latest)
	}
	if latest.PointCode != "cod_out" || latest.PlantID != 1 || latest.IotCode != "DEV-1" || latest.PropCode != "cod" {
		t.Fatalf("mapping lost: %+v", latest)
	}
	var alarms []model.Alarm
	if err := g.db.Where("status <> ?", "closed").Find(&alarms).Error; err != nil || len(alarms) != 1 || alarms[0].Evidence != t29i7MissingEvidence("DEV-1", "cod") {
		t.Fatalf("missing alarm should be per attribute and deduplicated: %+v, %v", alarms, err)
	}
	recovery := now.Add(2 * time.Second)
	t29i7Send(t, g, recovery, recovery, map[string]any{"cod": 20}, "mqtt")
	g.Flush()
	if err := g.db.First(&latest, "point_id = ?", 11).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Q != iotQOK || latest.Value == nil || latest.QualityRun != 1 {
		t.Fatalf("recovery did not restart quality history: %+v", latest)
	}
	if err := g.db.First(&alarms[0], alarms[0].ID).Error; err != nil || alarms[0].Status != "closed" || alarms[0].ClosedAt == nil {
		t.Fatalf("missing alarm not closed: %+v, %v", alarms, err)
	}
}

func TestT29I7NeverReportedAttributeGetsMissingAlarm(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	g := t29i7TestIngest(t, base)
	at := base.Add(901 * time.Second)
	t29i7Send(t, g, at, at, map[string]any{"flow_in": 10}, "mqtt")
	g.Flush()
	g.t29i7CheckPointMissing(at)
	var alarm model.Alarm
	if err := g.db.Where("evidence = ?", t29i7MissingEvidence("DEV-1", "cod")).First(&alarm).Error; err != nil || alarm.Status != "open" {
		t.Fatalf("never reported bound property was ignored: %+v %v", alarm, err)
	}
}

func TestT29I7DedupPrecedesFlatQualityAcrossRestart(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	g := t29i7TestIngest(t, base)
	for i := 0; i < iotFlatRun-1; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		t29i7Send(t, g, at, at, map[string]any{"flow_in": 10}, "mqtt")
		t29i7Send(t, g, at, at.Add(time.Second), map[string]any{"flow_in": 10}, "mqtt")
		for j := 1; j <= 8; j++ {
			resend := at.Add(time.Duration(j) * time.Second)
			t29i7Send(t, g, resend, resend, map[string]any{"flow_in": 10}, "mqtt")
		}
	}
	g.Flush()
	var latest t29i7IotPointLatest
	if err := g.db.First(&latest, "point_id = ?", 10).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Q != iotQOK || latest.QualityRun != iotFlatRun-1 {
		t.Fatalf("resends polluted flat state: %+v", latest)
	}
	var raw int64
	if err := g.db.Model(&IotMonReading{}).Count(&raw).Error; err != nil || raw != int64(iotFlatRun-1) {
		t.Fatalf("duplicate packets persisted, raw=%d err=%v", raw, err)
	}
	second := newIotIngest(g.db)
	second.dev, second.binds = g.dev, g.binds
	replay := base.Add(time.Duration(iotFlatRun-2) * time.Minute)
	t29i7Send(t, second, replay, replay.Add(20*time.Second), map[string]any{"flow_in": 10}, "mqtt")
	if got := second.t29i7QualityRun("DEV-1", "flow_in"); got != iotFlatRun-1 {
		t.Fatalf("persisted replay advanced run: %d", got)
	}
	at := base.Add(time.Duration(iotFlatRun-1) * time.Minute)
	t29i7Send(t, second, at, at, map[string]any{"flow_in": 10}, "mqtt")
	second.Flush()
	if err := g.db.First(&latest, "point_id = ?", 10).Error; err != nil || latest.Q != iotQFlat || latest.QualityRun != iotFlatRun {
		t.Fatalf("real acquisition periods did not trigger flat quality: %+v %v", latest, err)
	}
	// An older changed sample can be archived but cannot change current quality or close its alarm.
	older := replay.Add(30 * time.Second)
	t29i7Send(t, second, older, at.Add(time.Second), map[string]any{"flow_in": 11}, "mqtt")
	second.Flush()
	var open int64
	if err := g.db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&open).Error; err != nil || open != 1 {
		t.Fatalf("backfill closed live flat alarm: %d %v", open, err)
	}
}

func TestT29I7MappingIsExplicitAndPlantScoped(t *testing.T) {
	b := iotBindInfo{Prop: "flow_in", Target: "monitor", TargetCode: "IOT-physical", TargetID: 10}
	bindings := []iotBindInfo{b, {Prop: "flow_in", Target: "metric", TargetCode: "wrong", TargetID: 2}, {Prop: "other", Target: "metric", TargetCode: "wrong", TargetID: 1}}
	if got := t29i7PointCode(b, bindings, 1); got != b.TargetCode {
		t.Fatalf("foreign binding selected: %s", got)
	}
	bindings = append(bindings, iotBindInfo{Prop: "flow_in", Target: "metric", TargetCode: "inflow", TargetID: 1})
	if got := t29i7PointCode(b, bindings, 1); got != "inflow" {
		t.Fatalf("missing explicit metric mapping: %s", got)
	}
}

func TestT29I7DemoAndBadQualityDoNotEnterMeasuredFacts(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	g := t29i7TestIngest(t, base)
	for i, source := range []string{"simulated", "demo_feed", "seed"} {
		at := base.Add(time.Duration(i) * time.Minute)
		t29i7Send(t, g, at, at, map[string]any{"flow_in": 101}, source)
		g.Flush()
	}
	g.t29i7CheckDeviceOffline(base.Add(time.Hour))
	g.t29i7CheckPointMissing(base.Add(time.Hour))
	var count int64
	for _, target := range []any{&model.Alarm{}, &iotMetricSample{}} {
		if err := g.db.Model(target).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("demo entered alarm/metric facts: %T %d %v", target, count, err)
		}
	}
	rows, err := IotLatestMeasuredByPlant(g.db, []uint{1})
	if err != nil || len(rows) != 0 {
		t.Fatalf("demo latest became measured: %+v %v", rows, err)
	}
	at := base.Add(3 * time.Minute)
	t29i7Send(t, g, at, at, map[string]any{"flow_in": 101}, "mqtt")
	g.Flush()
	if err := g.db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("bad q did not independently raise an alarm: %d %v", count, err)
	}
	if err := g.db.Model(&iotMetricSample{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("bad q entered metric totals: %d %v", count, err)
	}
}

func TestT29I7AllBadQualityLevelsAndLimitRecovery(t *testing.T) {
	db := t29i7TestDB(t, &model.Alarm{})
	g := newIotIngest(nil)
	g.db = db
	row := t29i7IotPointLatest{PointID: 9, PlantID: 1, PointCode: "inflow"}
	for _, q := range []int8{iotQRange, iotQFlat, iotQSpike, iotQFault} {
		g.t29i7QualityAlarm(row, q)
		var alarm model.Alarm
		if err := db.Where("status <> ?", "closed").First(&alarm).Error; err != nil || alarm.Level != t29i7QualityAlarmLevels[q] {
			t.Fatalf("wrong alarm level for q=%d: %+v %v", q, alarm, err)
		}
	}
	g.t29i7QualityAlarm(row, iotQOK)
	at := time.Now()
	hit := iotAlarmHit{Point: 9, Plant: 1, Limit: 10, Value: 11, Q: iotQOK, At: at}
	g.noteAlarm(hit)
	hit.At = at.Add(iotAlarmSustain)
	g.noteAlarm(hit)
	hit.Value = 9
	hit.At = hit.At.Add(time.Second)
	g.noteAlarm(hit)
	var open int64
	if err := db.Model(&model.Alarm{}).Where("status <> ?", "closed").Count(&open).Error; err != nil || open != 0 {
		t.Fatalf("recovery left open alarms: %d %v", open, err)
	}
}

func TestT29I7RawOnlyReplayCannotAdvanceQuality(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	g := t29i7TestIngest(t, base)
	g.binds["DEV-1"] = []iotBindInfo{{Prop: "flow_in", Target: "device", TargetID: 90, TargetCode: "flow", Rule: iotPropRule{Kind: "analog", Lo: 0, Hi: 100, SampleSec: 60}}}
	for i := 0; i < 5; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		t29i7Send(t, g, at, at, map[string]any{"flow_in": 10}, "mqtt")
	}
	g.Flush()
	second := newIotIngest(g.db)
	second.dev, second.binds = g.dev, g.binds
	for i := 0; i < 5; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		t29i7Send(t, second, at, at, map[string]any{"flow_in": 10}, "mqtt")
	}
	if run := second.t29i7QualityRun("DEV-1", "flow_in"); run != 0 {
		t.Fatalf("persisted raw replays advanced quality: %d", run)
	}
	at := base.Add(5 * time.Minute)
	t29i7Send(t, second, at, at, map[string]any{"flow_in": 10}, "mqtt")
	second.Flush()
	if run := second.t29i7QualityRun("DEV-1", "flow_in"); run != 1 {
		t.Fatalf("new raw sample should start a fresh run: %d", run)
	}
}

func TestT29I7LatestUsesBatchesAndRejectsSameTimestampRefresh(t *testing.T) {
	db := t29i7TestDB(t, &t29i7IotPointLatest{})
	creates := 0
	if err := db.Callback().Create().Before("gorm:create").Register("t29i7_count_batches", func(tx *gorm.DB) {
		if tx.Statement.Table == "iot_point_latest" {
			creates++
		}
	}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(time.Second)
	value := 10.0
	rows := make([]t29i7IotPointLatest, 205)
	for i := range rows {
		rows[i] = t29i7IotPointLatest{PointID: uint(i + 1), PlantID: 1, PointCode: fmt.Sprintf("p-%d", i), Value: &value, DevTS: &at, RecvTS: at, Source: "mqtt"}
	}
	if err := t29i7UpsertLatest(db, rows); err != nil || creates != 3 {
		t.Fatalf("latest was not batched: batches=%d err=%v", creates, err)
	}
	rows = rows[:1]
	rows[0].RecvTS = at.Add(time.Hour)
	if err := t29i7UpsertLatest(db, rows); err != nil {
		t.Fatal(err)
	}
	var row t29i7IotPointLatest
	if err := db.First(&row, "point_id = ?", 1).Error; err != nil || !row.RecvTS.Equal(at) {
		t.Fatalf("same ts replay refreshed freshness: %+v %v", row, err)
	}
}

func TestT29I7MetricOnlyNullKeepsImmediateAccounting(t *testing.T) {
	g := newIotIngest(nil)
	g.dev = map[string]*iotDevInfo{"DEV-1": {Code: "DEV-1", Product: "meter", PlantID: 1}}
	g.binds = map[string][]iotBindInfo{"DEV-1": {{Prop: "flow_in", Target: "metric", TargetID: 1, TargetCode: "inflow"}}}
	at := time.Now()
	t29i7Send(t, g, at, at, map[string]any{"flow_in": nil}, "mqtt")
	var received, valid int
	for _, stat := range g.stat {
		received += stat.Received
		valid += stat.Valid
	}
	if received != 1 || valid != 0 || len(g.pending) != 0 {
		t.Fatalf("null metric accounting requires a flush: received=%d valid=%d pending=%d", received, valid, len(g.pending))
	}
}
