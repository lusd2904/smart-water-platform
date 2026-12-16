package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t29b01BizlineTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func t29b01BizlineTestContext(plantIDs []uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("GET", "/api/bizline/overview", nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: plantIDs})
	return c, recorder
}

func TestT29B01OverviewFiltersPlantsAndMarksReadingSource(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	if err := db.AutoMigrate(&SupSource{}, &SupPlant{}, &model.MonitorPoint{}, &IotBind{}, &IotProperty{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&[]SupSource{
		{SupOrgRef: SupOrgRef{PlantID: 7}, Name: "授权水源"},
		{SupOrgRef: SupOrgRef{PlantID: 8}, Name: "其他水源"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupPlant{SupOrgRef: SupOrgRef{PlantID: 7}, Name: "授权净水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	insertLatest := func(plant uint, code, source string, quality int, received time.Time) model.MonitorPoint {
		t.Helper()
		point := model.MonitorPoint{PlantID: plant, Code: code, Target: "source"}
		if err := db.Create(&point).Error; err != nil {
			t.Fatal(err)
		}
		err := db.Exec("INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", point.ID, plant, code, 1.2, quality, received, received, source).Error
		if err != nil {
			t.Fatal(err)
		}
		return point
	}
	zeroPoint := insertLatest(7, "SRC-7", "mqtt", 0, now.Add(-time.Minute))
	if err := db.Exec("UPDATE iot_point_latest SET value = 0 WHERE point_id = ?", zeroPoint.ID).Error; err != nil {
		t.Fatal(err)
	}
	insertLatest(7, "BAD-7", "mqtt", 2, now.Add(-time.Minute))
	insertLatest(7, "SIM-7", "simulated", 0, now.Add(-time.Minute))
	insertLatest(7, "STALE-7", "mqtt", 0, now.Add(-16*time.Minute))
	insertLatest(7, "FUTURE-7", "mqtt", 0, now.Add(time.Minute))
	insertLatest(8, "SRC-8", "mqtt", 0, now.Add(-time.Minute))
	missingValue := insertLatest(7, "NULL-7", "mqtt", 0, now.Add(-time.Minute))
	if err := db.Exec("UPDATE iot_point_latest SET value = NULL WHERE point_id = ?", missingValue.ID).Error; err != nil {
		t.Fatal(err)
	}
	mismatch := insertLatest(7, "MISMATCH-7", "mqtt", 0, now.Add(-time.Minute))
	if err := db.Exec("UPDATE iot_point_latest SET point_code = ? WHERE point_id = ?", "SRC-7", mismatch.ID).Error; err != nil {
		t.Fatal(err)
	}
	slowPoint := insertLatest(7, "SLOW-7", "mqtt", 0, now.Add(-20*time.Minute))
	if err := db.Create(&IotProperty{ProductKey: "B01-period", Code: "level", SampleSec: 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "B01-SLOW", ProductKey: "B01-period", PropCode: "level", Target: "monitor", TargetID: slowPoint.ID, TargetCode: slowPoint.Code}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProperty{ProductKey: "B01-period", Code: "fast", SampleSec: 60}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotBind{IotCode: "B01-FAST", ProductKey: "B01-period", PropCode: "fast", Target: "monitor", TargetID: slowPoint.ID, TargetCode: slowPoint.Code}).Error; err != nil {
		t.Fatal(err)
	}

	c, recorder := t29b01BizlineTestContext([]uint{7})
	(&H{DB: db}).t29b01BizlineOverview(c)
	var envelope struct {
		Data struct {
			PhysicalStages []t29b01BizlineStage `json:"physicalStages"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	var source, treatment *t29b01BizlineStage
	for i := range envelope.Data.PhysicalStages {
		stage := &envelope.Data.PhysicalStages[i]
		if stage.Key == "source" {
			source = stage
		}
		if stage.Key == "treatment" {
			treatment = stage
		}
	}
	if source == nil || source.RecordCount == nil || *source.RecordCount != 1 {
		t.Fatalf("source count must include only PlantID 7: %#v", source)
	}
	if source.Status != "recent_samples" || source.RecentSampleCount == nil || *source.RecentSampleCount != 2 {
		t.Fatalf("only fresh, good, MQTT samples in scope should count, respecting a 600s period: %#v", source)
	}
	if source.Source != "measured" || source.IsDemo || source.AsOf == nil || len(source.SampleSources) != 1 || !strings.Contains(source.SampleSources[0], "mqtt/q=0") {
		t.Fatalf("measured sample provenance missing: %#v", source)
	}
	if source.RecordCountMeta.Source != "missing" || !source.RecordCountMeta.IsDemo || source.RecordCountMeta.AsOf == nil {
		t.Fatalf("inventory provenance must stay separate from measured samples: %#v", source)
	}
	if treatment == nil || treatment.RecordCount == nil || *treatment.RecordCount != 1 {
		t.Fatalf("treatment records missing: %#v", treatment)
	}
	if err := db.Exec("UPDATE iot_point_latest SET recv_ts = ?", now.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	c, recorder = t29b01BizlineTestContext([]uint{7})
	(&H{DB: db}).t29b01BizlineOverview(c)
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	for _, stage := range envelope.Data.PhysicalStages {
		if stage.Source == "measured" || stage.RecentSampleCount != nil {
			t.Fatalf("all-stale readings must be missing, not measured zero: %#v", stage)
		}
	}
}

func TestT29B01OverviewAndScenariosReturnEmptyScope(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	if err := db.AutoMigrate(&DrFloodLaunch{}, &SupLeakOrder{}, &model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	c, recorder := t29b01BizlineTestContext(nil)
	h.t29b01BizlineOverview(c)
	var overview struct {
		Data struct {
			PhysicalStages []t29b01BizlineStage      `json:"physicalStages"`
			EventLinkage   t29b01BizlineEventLinkage `json:"eventLinkage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Data.PhysicalStages) != len(t29b01BizlinePhysicalDefs) {
		t.Fatalf("expected topology without scoped counts: %d", len(overview.Data.PhysicalStages))
	}
	for _, stage := range overview.Data.PhysicalStages {
		if stage.Status != "scope_empty" || stage.RecordCount != nil {
			t.Fatalf("empty PlantIDs leaked or implied data: %#v", stage)
		}
	}
	if overview.Data.EventLinkage.Status != "scope_empty" || overview.Data.EventLinkage.AlarmCount != nil || overview.Data.EventLinkage.WorkOrderCount != nil {
		t.Fatalf("empty PlantIDs must not produce linkage counts: %#v", overview.Data.EventLinkage)
	}

	c, recorder = t29b01BizlineTestContext(nil)
	h.t29b01BizlineScenarios(c)
	var scenarios struct {
		Data struct {
			Scenarios []t29b01BizlineScenario `json:"scenarios"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &scenarios); err != nil {
		t.Fatal(err)
	}
	if len(scenarios.Data.Scenarios) != 3 {
		t.Fatalf("expected three scenarios, got %d", len(scenarios.Data.Scenarios))
	}
	for _, scenario := range scenarios.Data.Scenarios {
		if len(scenario.Events) != 0 || scenario.Status != "rehearsal" {
			t.Fatalf("empty scope must not include candidate events: %#v", scenario)
		}
	}
}

func TestT29B01EventLinkageCountsOnlyExplicitSamePlantLinks(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	if err := db.AutoMigrate(&model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	alarms := []model.Alarm{
		{PlantID: 7, Title: "授权厂告警", Status: "open"},
		{PlantID: 8, Title: "越权厂告警", Status: "open"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatal(err)
	}
	orders := []model.WorkOrder{
		{Code: "EV-WO-linked", PlantID: 7, AlarmID: alarms[0].ID, Title: "明确关联"},
		{Code: "EV-WO-unlinked", PlantID: 7, Title: "独立工单"},
		{Code: "EV-WO-cross", PlantID: 7, AlarmID: alarms[1].ID, Title: "跨厂告警引用"},
		{Code: "EV-WO-orphan", PlantID: 7, AlarmID: 9999, Title: "失效告警引用"},
		{Code: "EV-WO-outscope", PlantID: 8, AlarmID: alarms[1].ID, Title: "范围外工单"},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}

	c, recorder := t29b01BizlineTestContext([]uint{7})
	(&H{DB: db}).t29b01BizlineOverview(c)
	var response struct {
		Data struct {
			EventLinkage t29b01BizlineEventLinkage `json:"eventLinkage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	linkage := response.Data.EventLinkage
	assertCount := func(name string, got *int64, want int64) {
		t.Helper()
		if got == nil || *got != want {
			t.Fatalf("%s: want %d, got %#v", name, want, got)
		}
	}
	if linkage.Status != "available" {
		t.Fatalf("expected available linkage summary: %#v", linkage)
	}
	assertCount("alarm count", linkage.AlarmCount, 1)
	assertCount("work order count", linkage.WorkOrderCount, 4)
	assertCount("linked work orders", linkage.LinkedWorkOrderCount, 1)
	assertCount("unlinked work orders", linkage.UnlinkedWorkOrderCount, 3)
	assertCount("work orders without alarm_id", linkage.WorkOrdersWithoutAlarmIDCount, 1)
	assertCount("invalid alarm references", linkage.InvalidAlarmReferenceCount, 2)
	if !strings.Contains(linkage.AssociationRule, "同一厂站") || !strings.Contains(linkage.AssociationRule, "不按时间") {
		t.Fatalf("association rule must state the explicit same-plant key: %q", linkage.AssociationRule)
	}
}

func TestT29B01EventLinkageUnknownWhenTablesMissing(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	linkage := t29b01BizlineEventLinkageSummary(db, []uint{7})
	if linkage.Status != "unknown" || linkage.AlarmCount != nil || linkage.WorkOrderCount != nil || linkage.LinkedWorkOrderCount != nil {
		t.Fatalf("missing tables must not be represented as zero linkage: %#v", linkage)
	}
}

func TestT29B01ScenariosKeepEventRecordsInPlantScope(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	if err := db.AutoMigrate(&DrFloodLaunch{}, &SupLeakOrder{}, &model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]DrFloodLaunch{{PlantID: 7, Reason: "授权范围防汛启动"}, {PlantID: 8, Reason: "越权厂站启动"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]SupLeakOrder{{SupOrgRef: SupOrgRef{PlantID: 7}, Code: "B01-7", Kind: "爆管", Location: "甲路"}, {SupOrgRef: SupOrgRef{PlantID: 8}, Code: "B01-8", Kind: "爆管", Location: "乙路"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.Alarm{{PlantID: 7, Title: "污水厂进水负荷冲击", Status: "open"}, {PlantID: 8, Title: "污水厂进水冲击", Status: "open"}}).Error; err != nil {
		t.Fatal(err)
	}
	var scopedAlarm model.Alarm
	if err := db.Where("plant_id = ?", 7).First(&scopedAlarm).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "B01-WO-7", PlantID: 7, AlarmID: scopedAlarm.ID, Title: "授权告警工单"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "B01-WO-8", PlantID: 8, AlarmID: scopedAlarm.ID, Title: "其他厂关联工单"}).Error; err != nil {
		t.Fatal(err)
	}
	var otherAlarm model.Alarm
	if err := db.Where("plant_id = ?", 8).First(&otherAlarm).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "B01-WO-cross", PlantID: 7, AlarmID: otherAlarm.ID, Title: "引用越权告警"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&SupLeakOrder{SupOrgRef: SupOrgRef{PlantID: 7}, Code: "B01-unrelated", Kind: "例行巡检"}).Error; err != nil {
		t.Fatal(err)
	}

	scenarios := t29b01BizlineLoadScenarios(db, []uint{7})
	if len(scenarios) != 3 {
		t.Fatalf("expected three scenarios, got %d", len(scenarios))
	}
	for _, scenario := range scenarios {
		expected := 1
		if scenario.Key == "wwtp-shock-outfall" {
			expected = 2
		}
		if len(scenario.Events) != expected {
			t.Fatalf("%s leaked another plant or lost its event: %#v", scenario.Key, scenario.Events)
		}
		if scenario.Status != "associated_records" {
			t.Fatalf("associated record status missing: %#v", scenario)
		}
		for _, event := range scenario.Events {
			if event["plantId"] != uint(7) {
				t.Fatalf("out-of-scope plant leaked: %#v", event)
			}
		}
	}
	shock := scenarios[2].Events
	if len(shock) != 2 || shock[1]["source"] != "work_orders" || shock[1]["association"] != "work_orders.alarm_id 明确关联授权告警" {
		t.Fatalf("only explicit alarm_id may link the work order: %#v", shock)
	}
}

func TestT29B01MissingStaleFutureAndZeroAreDistinct(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	now := time.Now()
	defs := []t29b01BizlineStageDef{{key: "wwtp", line: "physical", refs: []t29b01BizlineTableRef{{&model.Plant{}, "plants", "id", nil}}, metricCodes: []string{"inflow"}}}
	stages := t29b01BizlineBuildStages(db, []uint{7}, now, defs)
	if stages[0].Status != "unconnected" || stages[0].RecordCount != nil {
		t.Fatalf("missing table must be unknown, not zero: %#v", stages[0])
	}
	if err := db.AutoMigrate(&model.Plant{}, &model.MetricPoint{}); err != nil {
		t.Fatal(err)
	}
	stages = t29b01BizlineBuildStages(db, []uint{7}, now, defs)
	if stages[0].Status != "no_records" || stages[0].RecordCount == nil || *stages[0].RecordCount != 0 {
		t.Fatalf("available empty table should return known zero: %#v", stages[0])
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 7}, Name: "测试厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.MetricPoint{
		{PlantID: 7, Code: "inflow", Value: 10, TS: now.Add(-time.Hour)},
		{PlantID: 7, Code: "inflow", Value: 20, TS: now.Add(time.Hour)},
		{PlantID: 8, Code: "inflow", Value: 30, TS: now.Add(-time.Minute)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	stages = t29b01BizlineBuildStages(db, []uint{7}, now, defs)
	if stages[0].Status != "asset_only" || stages[0].RecentSampleCount != nil || stages[0].Source != "missing" {
		t.Fatalf("unavailable latest table must remain missing, not an assumed zero: %#v", stages[0])
	}
	var count int64
	if err := db.Model(&model.MetricPoint{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("read aggregation must not create samples: %d", count)
	}
	if err := db.Create(&model.MetricPoint{PlantID: 7, Code: "inflow", Value: 15, TS: now.Add(-time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	stages = t29b01BizlineBuildStages(db, []uint{7}, now, defs)
	if stages[0].Source != "missing" || stages[0].RecentSampleCount != nil || stages[0].UnverifiedSampleCount == nil || *stages[0].UnverifiedSampleCount != 1 || !stages[0].UnverifiedSampleIsDemo {
		t.Fatalf("unverified metric_points must remain separate from measured facts: %#v", stages[0])
	}
}

func TestT29B01FreshWindowUsesLongerCollectionPeriod(t *testing.T) {
	if got := t29b01BizlineFreshWindow(0); got != 15*time.Minute {
		t.Fatalf("default freshness: %s", got)
	}
	if got := t29b01BizlineFreshWindow(60); got != 15*time.Minute {
		t.Fatalf("short-period freshness: %s", got)
	}
	if got := t29b01BizlineFreshWindow(600); got != 30*time.Minute {
		t.Fatalf("long-period freshness: %s", got)
	}
}

func TestT29B01LatestQueryErrorDegradesToMissing(t *testing.T) {
	db := t29b01BizlineTestDB(t)
	if err := db.AutoMigrate(&model.MonitorPoint{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	c, recorder := t29b01BizlineTestContext([]uint{7})
	(&H{DB: db}).t29b01BizlineOverview(c)
	if recorder.Code != 200 {
		t.Fatalf("latest-table query errors must not return 500: %d", recorder.Code)
	}
	var response struct {
		Data struct {
			PhysicalStages []t29b01BizlineStage `json:"physicalStages"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, stage := range response.Data.PhysicalStages {
		if stage.Source != "missing" || stage.RecentSampleCount != nil {
			t.Fatalf("broken latest table implied measured data: %#v", stage)
		}
	}
}
