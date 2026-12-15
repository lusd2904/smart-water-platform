package handler

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func t29p5hFindKPI(t *testing.T, data map[string]any, label string) map[string]any {
	t.Helper()
	for _, raw := range data["kpis"].([]any) {
		kpi := raw.(map[string]any)
		if kpi["label"] == label {
			return kpi
		}
	}
	t.Fatalf("missing kpi %s", label)
	return nil
}

func t29p5hGroupItems(data map[string]any, key string) []any {
	for _, raw := range data["groups"].([]any) {
		group := raw.(map[string]any)
		if group["key"] == key {
			return group["items"].([]any)
		}
	}
	return nil
}

func t29p5hLoadIrrigation(t *testing.T, db *gorm.DB, plantIDs []uint) []P5BCatalog {
	t.Helper()
	var rows []P5BCatalog
	q := db.Table("p5_hyd_catalogs").Where("kind = ?", "irrigation").Order("id")
	if len(plantIDs) > 0 {
		q = q.Where("plant_id IN ?", plantIDs)
	}
	if err := q.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("missing irrigation catalogs")
	}
	return rows
}

func t29p5hCatalogGin(rows []P5BCatalog) []gin.H {
	out := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		out = append(out, p5bBase(row))
	}
	return out
}

func t29p5hCreateLatest(t *testing.T, db *gorm.DB) {
	t.Helper()
	err := db.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER,
		dev_ts DATETIME,
		recv_ts DATETIME,
		source TEXT
	)`).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29p5hInsert(t *testing.T, db *gorm.DB, id, plant int, code string, value any, q int, recv string, source string) {
	t.Helper()
	err := db.Exec(`INSERT INTO iot_point_latest
		(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source)
		VALUES (?, ?, ?, ?, ?, NULL, ?, ?)`, id, plant, code, value, q, recv, source).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29p5hStamp(at time.Time) string {
	return at.UTC().Format("2006-01-02 15:04:05")
}

func t29p5hFlood(t *testing.T, db *gorm.DB, ids []uint) map[string]any {
	t.Helper()
	return p5bData(t, p5bRouter(db, ids), "/api/p5/hydro/flood?at=2026-12-14T00:00:00Z")
}

func t29p5hAssertMissing(t *testing.T, kpi map[string]any) {
	t.Helper()
	if kpi["value"] != nil || kpi["source"] != "missing" || kpi["isDemo"] != false || kpi["asOf"] != nil {
		t.Fatalf("expected missing kpi, got %#v", kpi)
	}
	meta := kpi["provenance"].(map[string]any)
	if meta["source"] != "missing" || meta["isDemo"] != false || meta["quality"] != "缺测" {
		t.Fatalf("expected missing provenance, got %#v", meta)
	}
}

func TestT29P5HMissingWithoutCanalMeter(t *testing.T) {
	db := p5bTestDB(t)
	data := t29p5hFlood(t, db, []uint{1, 2})
	if !strings.Contains(data["note"].(string), "缺测") || strings.Contains(data["note"].(string), "确定性演示值") {
		t.Fatalf("note = %v", data["note"])
	}
	for _, label := range []string{"来水", "需水", "配水", "墒情", "NDVI", "水资源费"} {
		t29p5hAssertMissing(t, t29p5hFindKPI(t, data, label))
	}
	if len(t29p5hGroupItems(data, "irrigation")) != 0 || len(t29p5hGroupItems(data, "agriculture")) != 0 {
		t.Fatal("unmetered irrigation rows must stay empty")
	}
	if len(t29p5hGroupItems(data, "sediment")) == 0 {
		t.Fatal("sediment rows should remain")
	}
	rows := t29p5hLoadIrrigation(t, db, []uint{1, 2})
	at, _ := time.Parse(time.RFC3339, "2026-12-14T00:00:00Z")
	sum := 0.0
	for _, row := range rows {
		w := p5bWave(row.ID, at)
		sum += p5bRound(8 + w*6)
	}
	if sum == 0 {
		t.Fatal("formula fixture collapsed")
	}
	raw, _ := json.Marshal(data)
	if strings.Contains(string(raw), "冬小麦") {
		t.Fatal("crop formula still present")
	}
}

func TestT29P5HQueryErrorIsMissing(t *testing.T) {
	db := p5bTestDB(t)
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	data := t29p5hFlood(t, db, []uint{1})
	t29p5hAssertMissing(t, t29p5hFindKPI(t, data, "来水"))
	t29p5hAssertMissing(t, t29p5hFindKPI(t, data, "需水"))
	t29p5hAssertMissing(t, t29p5hFindKPI(t, data, "墒情"))
}

func TestT29P5HMeasuredCanalAndIgnoresUnqualified(t *testing.T) {
	db := p5bTestDB(t)
	t29p5hCreateLatest(t, db)
	rows := t29p5hLoadIrrigation(t, db, []uint{1})
	other := t29p5hLoadIrrigation(t, db, []uint{2})
	now := time.Now().UTC()
	fresh := t29p5hStamp(now.Add(-time.Minute))
	stale := t29p5hStamp(now.Add(-16 * time.Minute))
	t29p5hInsert(t, db, 1, 1, "canal.incoming."+rows[0].Code, 1.25, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 2, 1, "canal.incoming."+rows[1].Code, 2.75, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 3, 1, "canal.incoming", 80, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 4, 1, "canal.incoming.NOT-A-CANAL", 50, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 5, 2, "canal.incoming."+other[0].Code, 40, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 6, 1, "canal.incoming."+rows[2].Code, 9, 2, fresh, "mqtt")
	t29p5hInsert(t, db, 7, 1, "canal.demand."+rows[0].Code, 3, 0, fresh, "simulated")
	t29p5hInsert(t, db, 8, 1, "canal.demand."+rows[0].Code+"-x", 7, 0, stale, "mqtt")
	t29p5hInsert(t, db, 9, 1, "canal.demand", nil, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 10, 1, "canal.demand."+rows[1].Code, 6.5, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 11, 1, "canal.demand."+strconv.FormatUint(uint64(rows[0].ID), 10), 1.5, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 12, 1, "canal.moisture."+rows[0].Code, 20, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 13, 1, "canal.moisture."+rows[1].Code, 40, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 14, 1, "canal.moisture", 99, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 15, 1, "canal.moisture."+rows[2].Code, 1, 0, fresh, "demo_feed")
	t29p5hInsert(t, db, 16, 1, "canal.incoming."+rows[0].Code+".extra", 5, 0, fresh, "seed")

	data := t29p5hFlood(t, db, []uint{1})
	in := t29p5hFindKPI(t, data, "来水")
	dem := t29p5hFindKPI(t, data, "需水")
	alloc := t29p5hFindKPI(t, data, "配水")
	gap := t29p5hFindKPI(t, data, "墒情")
	if in["value"] != 4.0 || in["source"] != "measured" || in["isDemo"] != false || in["asOf"] == nil {
		t.Fatalf("incoming %#v", in)
	}
	if dem["value"] != 8.0 || dem["source"] != "measured" || dem["isDemo"] != false {
		t.Fatalf("demand %#v", dem)
	}
	if alloc["value"] != 4.0 || alloc["source"] != "estimated" || alloc["isDemo"] != false {
		t.Fatalf("allocated %#v", alloc)
	}
	if gap["value"] != 30.0 || gap["source"] != "measured" {
		t.Fatalf("moisture %#v", gap)
	}
	t29p5hAssertMissing(t, t29p5hFindKPI(t, data, "NDVI"))
	t29p5hAssertMissing(t, t29p5hFindKPI(t, data, "水资源费"))
	items := t29p5hGroupItems(data, "irrigation")
	if len(items) != 1 {
		t.Fatalf("rows = %d", len(items))
	}
	row := items[0].(map[string]any)
	if row["incoming"].(float64) != 4 || row["demand"].(float64) != 8 || row["allocated"].(float64) != 4 {
		t.Fatalf("row %#v", row)
	}
	if row["allocated"].(float64) > row["incoming"].(float64) || row["allocated"].(float64) > row["demand"].(float64) {
		t.Fatal("allocation exceeds measured water")
	}
	if row["plantId"].(float64) != 1 || row["moisturePct"].(float64) != 30 {
		t.Fatalf("row scope %#v", row)
	}
	again := t29p5hFlood(t, db, []uint{1})
	if again["kpis"] == nil {
		t.Fatal("second read dropped kpis")
	}
	if t29p5hFindKPI(t, again, "来水")["value"] != in["value"] {
		t.Fatal("meter read changed between calls")
	}
}

func TestT29P5HScopeAndZero(t *testing.T) {
	db := p5bTestDB(t)
	t29p5hCreateLatest(t, db)
	fresh := t29p5hStamp(time.Now().UTC().Add(-time.Minute))
	t29p5hInsert(t, db, 1, 1, "canal.incoming", 0, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 2, 1, "canal.demand", 12345.67, 0, fresh, "mqtt")
	t29p5hInsert(t, db, 3, 2, "canal.incoming", 12345.67, 0, fresh, "mqtt")
	data := t29p5hFlood(t, db, []uint{1})
	if t29p5hFindKPI(t, data, "来水")["value"] != 0.0 {
		t.Fatalf("zero meter %#v", t29p5hFindKPI(t, data, "来水"))
	}
	if t29p5hFindKPI(t, data, "需水")["value"] != 12345.67 {
		t.Fatal("in-scope demand missing")
	}
	blocked := t29p5hFlood(t, db, nil)
	raw, _ := json.Marshal(blocked)
	if strings.Contains(string(raw), "12345.67") {
		t.Fatal("empty scope leaked a meter")
	}
}

func TestT29P5HFreshnessBoundary(t *testing.T) {
	db := p5bTestDB(t)
	t29p5hCreateLatest(t, db)
	rows := t29p5hLoadIrrigation(t, db, []uint{1})
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	t29p5hInsert(t, db, 1, 1, "canal.incoming."+rows[0].Code, 1.5, 0, t29p5hStamp(now.Add(-t29p5hStaleAfter)), "mqtt")
	t29p5hInsert(t, db, 2, 1, "canal.demand", 2, 0, t29p5hStamp(now.Add(-t29p5hStaleAfter-time.Second)), "mqtt")
	t29p5hInsert(t, db, 3, 1, "canal.moisture", 33, 0, t29p5hStamp(now.Add(-t29p5hStaleAfter)), "MQTT")
	metrics := (&H{DB: db}).t29p5hCanalMetrics([]uint{1}, t29p5hCatalogGin(rows), now)
	if metrics.Incoming.Value == nil || *metrics.Incoming.Value != 1.5 || metrics.Incoming.Source != "measured" {
		t.Fatalf("boundary incoming %+v", metrics.Incoming)
	}
	if metrics.Demand.Value != nil || metrics.Demand.Source != "missing" {
		t.Fatalf("stale demand %+v", metrics.Demand)
	}
	if metrics.Moisture.Value != nil || metrics.Moisture.Source != "missing" {
		t.Fatalf("uppercase source %+v", metrics.Moisture)
	}
	if metrics.Allocated.Value != nil || metrics.Gap.Value != nil {
		t.Fatal("partial meters must not estimate allocation")
	}
}
