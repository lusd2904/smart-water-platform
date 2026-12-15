package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestDrFloodObservationSourceCutoff(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		hasIoT     bool
		age        time.Duration
		wantSource string
	}{
		{name: "seed fallback", wantSource: drFloodSourceSeed},
		{name: "at freshness boundary", hasIoT: true, age: drFloodIoTFreshAfter, wantSource: drFloodSourceIoT},
		{name: "past freshness boundary", hasIoT: true, age: drFloodIoTFreshAfter + time.Second, wantSource: drFloodSourceStale},
		{name: "future timestamp", hasIoT: true, age: -time.Minute, wantSource: drFloodSourceStale},
	}
	if got := drFloodObservationSource(true, time.Time{}, now); got != drFloodSourceStale {
		t.Fatalf("missing observation timestamp must not be realtime, got %q", got)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := drFloodObservationSource(tt.hasIoT, now.Add(-tt.age), now)
			if got != tt.wantSource {
				t.Fatalf("source=%q, want %q", got, tt.wantSource)
			}
		})
	}
}

// drFloodTestLatest 按 T29-I7/DR3 契约写入 iot_point_latest：实时水深只认该表的同厂同点 MQTT 读数。
func drFloodTestLatest(t *testing.T, h *H, mp model.MonitorPoint, value float64, q int8, recv time.Time) {
	t.Helper()
	if err := h.DB.AutoMigrate(&t29i7IotPointLatest{}); err != nil {
		t.Fatal(err)
	}
	v := value
	row := t29i7IotPointLatest{PointID: mp.ID, PlantID: mp.PlantID, PointCode: mp.Code, IotCode: "TEST-DEV", PropCode: "d", Value: &v, Q: q, RecvTS: recv, Source: "mqtt"}
	if err := h.DB.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDrFloodSnapshotMetadataAndSeedIsolation(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var seeded DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL1").First(&seeded).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&DrWaterlogPoint{PlantID: plantID, Code: "YL-NO-SEED", Name: "无种子点", Road: "测试路"}).Error; err != nil {
		t.Fatal(err)
	}
	var stalePoint DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL-NO-SEED").First(&stalePoint).Error; err != nil {
		t.Fatal(err)
	}
	mp := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", stalePoint.ID, "d"), Name: "过期易涝点水深", Kind: "iot", Target: "waterlog", TargetID: stalePoint.ID, Unit: "cm"}
	if err := h.DB.Create(&mp).Error; err != nil {
		t.Fatal(err)
	}
	// 过期最新值与历史读数都不能成为实时依据。
	observedAt := time.Now().Add(-drFloodIoTFreshAfter - time.Minute)
	if err := h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: observedAt, Value: 38}).Error; err != nil {
		t.Fatal(err)
	}
	drFloodTestLatest(t, h, mp, 38, iotQOK, observedAt)

	snaps, _ := h.drWaterlogSnapshot([]uint{plantID})
	byCode := make(map[string]DrWaterlogSnap, len(snaps))
	for _, snap := range snaps {
		byCode[snap.Code] = snap
	}
	seed := byCode[seeded.Code]
	if seed.Source != drFloodSourceSeed || seed.Freshness != "demo" || seed.ObservedAt == nil || seed.Manhole.WarnAhead {
		t.Fatalf("seed metadata should be explicit, got source=%q freshness=%q observedAt=%v", seed.Source, seed.Freshness, seed.ObservedAt)
	}
	stale := byCode[stalePoint.Code]
	if stale.Source != "missing" || stale.Freshness != "missing" || stale.DepthCm != 0 || stale.ObservedAt != nil || stale.Level != "missing" || stale.Manhole.WarnAhead {
		t.Fatalf("stale latest value must degrade to explicit missing and stay non-alerting, got %+v", stale)
	}
}

func drFloodTestData(t *testing.T, handler gin.HandlerFunc, ids []uint) map[string]json.RawMessage {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &mw.Scope{UserID: 1, PlantIDs: ids})
	handler(c)
	var out struct {
		Code int
		Data map[string]json.RawMessage
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || out.Code != 0 {
		t.Fatalf("unexpected HTTP status=%d business code=%d", w.Code, out.Code)
	}
	return out.Data
}

func TestDrFloodSummaryExcludesSeedAndStale(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var seed DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL1").First(&seed).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Model(&DrWaterlogReading{}).Where("point_id = ?", seed.ID).Update("depth", 38).Error; err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		code string
		age  time.Duration
	}{{"YL-LIVE", time.Minute}, {"YL-STALE", time.Hour}} {
		p := DrWaterlogPoint{PlantID: plantID, Code: item.code, Name: item.code}
		if err := h.DB.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		mp := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", p.ID, "d"), Kind: "iot", Target: "waterlog", TargetID: p.ID, Unit: "cm"}
		if err := h.DB.Create(&mp).Error; err != nil {
			t.Fatal(err)
		}
		drFloodTestLatest(t, h, mp, 38, iotQOK, time.Now().Add(-item.age))
	}
	data := drFloodTestData(t, h.drFloodWaterlog, []uint{plantID})
	var summary struct {
		Total         int
		Red           int
		DisplayCounts map[string]int
		SourceCounts  map[string]int
	}
	if err := json.Unmarshal(data["summary"], &summary); err != nil {
		t.Fatal(err)
	}
	// 仅新鲜 MQTT 计入实时红色；种子只做展示，过期实测降为缺测。
	if summary.Total != 3 || summary.Red != 1 || summary.DisplayCounts["red"] != 2 || summary.DisplayCounts["missing"] != 1 {
		t.Fatalf("only fresh IoT may count as realtime red, got %+v", summary)
	}
	if summary.SourceCounts[drFloodSourceIoT] != 1 || summary.SourceCounts[drFloodSourceSeed] != 1 || summary.SourceCounts["missing"] != 1 || summary.SourceCounts[drFloodSourceStale] != 0 {
		t.Fatalf("unexpected source counts, got %+v", summary.SourceCounts)
	}
}

func TestDrFloodLatestFiltersQualityTies(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	var p DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL1").First(&p).Error; err != nil {
		t.Fatal(err)
	}
	mp := model.MonitorPoint{PlantID: plantID, Code: iotPtCode("W", p.ID, "d"), Kind: "iot", Target: "waterlog", TargetID: p.ID, Unit: "cm"}
	if err := h.DB.Create(&mp).Error; err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-time.Minute)
	drFloodTestLatest(t, h, mp, 90, iotQFault, ts)
	snaps, _ := h.drWaterlogSnapshot([]uint{plantID})
	if len(snaps) != 1 || snaps[0].Source == drFloodSourceIoT || snaps[0].DepthCm == 90 {
		t.Fatalf("bad quality latest value must not become realtime depth, got %+v", snaps)
	}
	drFloodTestLatest(t, h, mp, 21, iotQOK, ts)
	snaps, _ = h.drWaterlogSnapshot([]uint{plantID})
	if len(snaps) != 1 || snaps[0].DepthCm != 21 || snaps[0].Source != drFloodSourceIoT {
		t.Fatalf("fresh good-quality MQTT latest value should be realtime depth, got %+v", snaps)
	}
}

func TestDrFloodOpsExplicitDemoSources(t *testing.T) {
	h, plantID, _ := dr2bTestDB(t)
	for _, ids := range [][]uint{{plantID}, {}} {
		data := drFloodTestData(t, h.drFloodOps, ids)
		for _, key := range []string{"deploy", "events"} {
			var group struct {
				Source string
				Items  []struct {
					Source  string
					PlantID uint
				}
			}
			if err := json.Unmarshal(data[key], &group); err != nil {
				t.Fatal(err)
			}
			if group.Source != "demo" || (len(ids) > 0 && len(group.Items) == 0) {
				t.Fatalf("%s must expose demo collection and expected records, got %+v", key, group)
			}
			for _, item := range group.Items {
				if item.Source != "demo" || item.PlantID != plantID {
					t.Fatalf("%s record source or scope mismatch: %+v", key, item)
				}
			}
		}
	}
}

func TestDrFloodDepthThresholds(t *testing.T) {
	for _, test := range []struct {
		depth float64
		level string
	}{
		{0.5, "none"}, {0.51, "blue"}, {15, "blue"}, {15.01, "yellow"}, {27, "yellow"}, {27.01, "red"},
	} {
		if got := drFloodDepthLevel(test.depth); got != test.level || got != drDepthLevel(test.depth) {
			t.Fatalf("depth %v must classify as %s, got %s", test.depth, test.level, got)
		}
	}
}

func TestDrFloodFreshnessMinutesRoundsUp(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if got := drFloodFreshnessMinutes(now.Add(-time.Second), now); got != 1 {
		t.Fatalf("one-second-old read should report 1 minute, got %d", got)
	}
	if got := drFloodFreshnessMinutes(now.Add(time.Minute), now); got != 0 {
		t.Fatalf("future timestamp should not report negative age, got %d", got)
	}
}
