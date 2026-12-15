package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func t29d2TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err := t29d2EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := t29d2EnsureSchema(db); err != nil {
		t.Fatalf("schema must be repeatable: %v", err)
	}
	if err := db.AutoMigrate(&model.DrainZone{}); err != nil {
		t.Fatal(err)
	}
	for _, zone := range []model.DrainZone{
		{PlantID: 1, Code: "P1-Z1", Name: "一厂分区"},
		{PlantID: 2, Code: "P2-Z1", Name: "二厂分区"},
	} {
		if err := db.Create(&zone).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func t29d2TestRouter(db *gorm.DB, plants ...uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: plants})
	})
	t29d2Register(a, &H{DB: db})
	return r
}

func t29d2TestRequest(t *testing.T, r http.Handler, method, path string, body any, wantStatus int, out any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/api/drainage/dispatch/forecast/"+path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != wantStatus {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, w.Code, wantStatus, w.Body.String())
	}
	var envelope struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if wantStatus == http.StatusOK && envelope.Code != 0 {
		t.Fatalf("unexpected application status: %s", w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(envelope.Data, out); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func t29d2TestTime() time.Time {
	return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
}

func t29d2TestFloat(v float64) *float64 { return &v }

func t29d2TestPath(kind, product string, extra url.Values) string {
	if extra == nil {
		extra = url.Values{}
	}
	extra.Set("product", product)
	extra.Set("from", t29d2TestTime().Format(time.RFC3339))
	extra.Set("to", t29d2TestTime().Add(3*time.Hour).Format(time.RFC3339))
	return kind + "?" + extra.Encode()
}

func TestT29D2GridPushReadAndSources(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1, 1, 0)
	at := t29d2TestTime()
	for _, product := range []string{t29d2ProductMeasured, t29d2ProductNWP, t29d2ProductRadar} {
		t.Run(product, func(t *testing.T) {
			in := t29d2GridPush{
				RunID: "run-1", Product: product, Provider: "气象推送", IssuedAt: at,
				Cells: []t29d2GridIn{
					{PlantID: 1, ValidTime: at, I: 4, J: 8, Lng: 120.6, Lat: 31.3, Value: t29d2TestFloat(1)},
					{PlantID: 1, ValidTime: at, I: 4, J: 8, Lng: 120.6, Lat: 31.3, Value: t29d2TestFloat(0), Dbz: t29d2TestFloat(25)},
					{PlantID: 1, ValidTime: at.Add(2 * time.Hour), I: 4, J: 8, Lng: 120.6, Lat: 31.3},
					{PlantID: 2, ValidTime: at, Value: t29d2TestFloat(99)},
				},
			}
			var pushed t29d2PushResult
			t29d2TestRequest(t, r, http.MethodPost, "grids", in, 200, &pushed)
			if pushed.Accepted != 2 || pushed.Rejected != 1 || pushed.Missing != 1 || pushed.AsOf == nil {
				t.Fatalf("deduplication, scope or missing count: %+v", pushed)
			}
			// 重复推送按同一业务键更新，不能插入重复格点。
			t29d2TestRequest(t, r, http.MethodPost, "grids", in, 200, nil)
			var out t29d2GridResult
			w := t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("grids", product, url.Values{
				"plantId": {"1"}, "i": {"4"}, "j": {"8"}, "fillMissing": {"1"}, "stepMin": {"60"},
			}), nil, 200, &out)
			if out.Count != 3 || out.Missing != 2 || out.Valued != 1 || out.Assessable {
				t.Fatalf("missing values must not be assessed: %+v", out)
			}
			wantSource := t29d2SourceEstimated
			if product == t29d2ProductMeasured {
				wantSource = t29d2SourceMeasured
			}
			cell := out.Cells[0]
			if cell.Value == nil || *cell.Value != 0 || cell.Source != wantSource || cell.IsDemo || cell.AsOf == nil || !cell.AsOf.Equal(at) {
				t.Fatalf("zero rainfall must survive and retain provenance: %+v", cell)
			}
			if cell.Assessable != (product == t29d2ProductMeasured) || out.Source != wantSource {
				t.Fatalf("forecast was treated as measured: %+v", out)
			}
			if (cell.Dbz != nil) != (product == t29d2ProductRadar) {
				t.Fatalf("reflectivity belongs only to radar: %+v", cell)
			}
			for _, missing := range out.Cells[1:] {
				if missing.Value != nil || missing.Source != t29d2SourceMissing || missing.AsOf != nil || missing.Assessable || missing.PlantID != 1 {
					t.Fatalf("missing slot was backfilled: %+v", missing)
				}
			}
			if strings.Count(w.Body.String(), `"value":null`) != 2 {
				t.Fatalf("missing rainfall must serialize as null: %s", w.Body.String())
			}
			var count int64
			if err := db.Table(t29d2GridTable).Where("product = ?", product).Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("read or repeated push inserted rows: count=%d err=%v", count, err)
			}
		})
	}
}

func TestT29D2ArealScopeAndMissing(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1)
	at := t29d2TestTime()
	in := t29d2ArealPush{
		RunID: "areal-1", Product: t29d2ProductNWP, IssuedAt: at, StepMin: 60, Unit: "mm/h",
		Rows: []t29d2ArealIn{
			{PlantID: 1, ZoneID: 1, ZoneCode: "P1-Z1", ValidTime: at, Value: t29d2TestFloat(7)},
			{PlantID: 1, ZoneID: 1, ValidTime: at.Add(2 * time.Hour)},
			{PlantID: 2, ZoneID: 2, ValidTime: at, Value: t29d2TestFloat(99)},
			{PlantID: 1, ZoneID: 2, ValidTime: at, Value: t29d2TestFloat(98)},
			{PlantID: 1, ZoneID: 1, ZoneCode: "wrong-code", ValidTime: at, Value: t29d2TestFloat(97)},
		},
	}
	var pushed t29d2PushResult
	t29d2TestRequest(t, r, http.MethodPost, "areal", in, 200, &pushed)
	if pushed.Accepted != 2 || pushed.Rejected != 3 || pushed.Missing != 1 || pushed.Source != t29d2SourceEstimated {
		t.Fatalf("zone ownership must be checked: %+v", pushed)
	}
	t29d2TestRequest(t, r, http.MethodPost, "areal", in, 200, nil)
	// 脏数据将同一 zone_id 错挂到另一厂；不能参与一厂的分区补缺测。
	foreign := t29d2ArealRain{
		PlantID: 2, ZoneID: 1, ZoneCode: "foreign", RunID: "foreign-run", Product: t29d2ProductNWP,
		ValidUnix: at.Add(time.Hour).Unix(), ValidTime: at.Add(time.Hour), IssuedAt: at.Add(time.Hour),
		IssuedUnix: at.Add(time.Hour).Unix(), Source: t29d2SourceEstimated, Value: t29d2TestFloat(99), Unit: "mm/h",
	}
	if err := db.Table(t29d2ArealTable).Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	path := t29d2TestPath("areal", t29d2ProductNWP, url.Values{
		"plantId": {"1"}, "zoneId": {"1"}, "fillMissing": {"1"}, "stepMin": {"60"},
	})
	var out t29d2ArealResult
	t29d2TestRequest(t, t29d2TestRouter(db, 1, 2), http.MethodGet, path, nil, 200, &out)
	if len(out.Zones) != 1 || out.Zones[0].PlantID != 1 || out.Zones[0].ZoneCode != "P1-Z1" || out.Count != 3 || out.Missing != 2 {
		t.Fatalf("areal series mixed plants: %+v", out)
	}
	points := out.Zones[0].Points
	if points[0].Value == nil || *points[0].Value != 7 || points[1].Value != nil || points[2].Value != nil || out.Assessable {
		t.Fatalf("areal gaps must stay missing: %+v", points)
	}
	// 不补时次的分区查询也必须收窄至台账所属厂站。
	t29d2TestRequest(t, t29d2TestRouter(db, 1, 2), http.MethodGet, t29d2TestPath("areal", t29d2ProductNWP, url.Values{"zoneId": {"1"}}), nil, 200, &out)
	if out.Count != 2 || len(out.Zones) != 1 || out.Zones[0].PlantID != 1 {
		t.Fatalf("zone query mixed plants: %+v", out)
	}
	for _, values := range []url.Values{{"zoneId": {"2"}}, {"zoneId": {"1"}, "plantId": {"2"}}} {
		t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("areal", t29d2ProductNWP, values), nil, 200, &out)
		if out.Count != 0 || out.Source != t29d2SourceMissing || len(out.Zones) != 0 {
			t.Fatalf("unauthorized zone leaked: %+v", out)
		}
	}
	var count int64
	if err := db.Table(t29d2ArealTable).Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("read or repeated push inserted rows: count=%d err=%v", count, err)
	}
}

func TestT29D2FillRequiresSingleAuthorizedPlant(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1, 2)
	for _, kind := range []string{"grids", "areal"} {
		values := url.Values{"i": {"4"}, "j": {"8"}, "zoneId": {"1"}, "fillMissing": {"1"}, "stepMin": {"60"}}
		t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath(kind, t29d2ProductMeasured, values), nil, 400, nil)
		values.Set("plantId", "1")
		w := t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath(kind, t29d2ProductMeasured, values), nil, 200, nil)
		if strings.Count(w.Body.String(), `"value":null`) != 3 || !strings.Contains(w.Body.String(), `"source":"missing"`) {
			t.Fatalf("empty products must return only missing slots: %s", w.Body.String())
		}
		t29d2TestRequest(t, t29d2TestRouter(db), http.MethodPost, kind, map[string]any{}, 403, nil)
		values.Set("plantId", "3")
		w = t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath(kind, t29d2ProductMeasured, values), nil, 200, nil)
		if !strings.Contains(w.Body.String(), `"count":0`) || !strings.Contains(w.Body.String(), `"source":"missing"`) {
			t.Fatalf("unauthorized plant was used to fill gaps: %s", w.Body.String())
		}
	}
}

func TestT29D2ArealProductsKeepProvenance(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1)
	at := t29d2TestTime()
	for _, product := range []string{t29d2ProductMeasured, t29d2ProductNWP, t29d2ProductRadar} {
		for _, demo := range []bool{false, true} {
			run := product
			wantSource := t29d2SourceEstimated
			if product == t29d2ProductMeasured {
				wantSource = t29d2SourceMeasured
			}
			if demo {
				run += "-demo"
				wantSource = t29d2SourceSeed
			}
			t29d2TestRequest(t, r, http.MethodPost, "areal", t29d2ArealPush{
				RunID: run, Product: product, IssuedAt: at, IsDemo: demo, StepMin: 60,
				Rows: []t29d2ArealIn{{PlantID: 1, ZoneID: 1, ValidTime: at, Value: t29d2TestFloat(0)}},
			}, 200, nil)
			var out t29d2ArealResult
			t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("areal", product, url.Values{"zoneId": {"1"}, "runId": {run}}), nil, 200, &out)
			if out.Count != 1 || out.Source != wantSource || out.IsDemo != demo || out.Assessable != (product == t29d2ProductMeasured && !demo) {
				t.Fatalf("areal product provenance changed: %+v", out)
			}
			point := out.Zones[0].Points[0]
			if point.Value == nil || *point.Value != 0 || point.Product != product || point.AsOf == nil || !point.AsOf.Equal(at) {
				t.Fatalf("zero or issue time was lost: %+v", point)
			}
		}
	}
}

func TestT29D2NoOpUpdateAndErrors(t *testing.T) {
	db := t29d2TestDB(t)
	at := t29d2TestTime()
	grid := t29d2GridCell{PlantID: 1, RunID: "same", Product: t29d2ProductMeasured, ValidUnix: at.Unix(), ValidTime: at, Value: t29d2TestFloat(0), Unit: "mm"}
	areal := t29d2ArealRain{PlantID: 1, ZoneID: 1, RunID: "same", Product: t29d2ProductMeasured, ValidUnix: at.Unix(), ValidTime: at, Value: t29d2TestFloat(0), Unit: "mm"}
	if err := t29d2UpsertGrid(db, &grid); err != nil {
		t.Fatal(err)
	}
	if err := t29d2UpsertAreal(db, &areal); err != nil {
		t.Fatal(err)
	}
	// 在内存库执行 SQL，再模拟 MySQL 无变化 UPDATE 的零影响行结果，不连接 MySQL。
	updates := 0
	if err := db.Callback().Raw().After("gorm:raw").Register("t29d2_zero_changed_rows", func(tx *gorm.DB) {
		if strings.HasPrefix(tx.Statement.SQL.String(), "UPDATE t29d2_") {
			updates++
			tx.RowsAffected = 0
		}
	}); err != nil {
		t.Fatal(err)
	}
	grid.ID, areal.ID = 0, 0
	if err := t29d2UpsertGrid(db, &grid); err != nil {
		t.Fatalf("unchanged grid is still found: %v", err)
	}
	if err := t29d2UpsertAreal(db, &areal); err != nil {
		t.Fatalf("unchanged areal rain is still found: %v", err)
	}
	if updates != 2 {
		t.Fatalf("expected two zero-row updates, got %d", updates)
	}
	for _, table := range []string{t29d2GridTable, t29d2ArealTable} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("no-op update inserted duplicate in %s: count=%d err=%v", table, count, err)
		}
	}
	want := errors.New("injected update failure")
	if err := db.Callback().Raw().Before("gorm:raw").Register("t29d2_update_failure", func(tx *gorm.DB) {
		if strings.HasPrefix(tx.Statement.SQL.String(), "UPDATE t29d2_") {
			tx.AddError(want)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := t29d2UpsertGrid(db, &grid); !errors.Is(err, want) {
		t.Fatalf("grid update failure was hidden: %v", err)
	}
	if err := t29d2UpsertAreal(db, &areal); !errors.Is(err, want) {
		t.Fatalf("areal update failure was hidden: %v", err)
	}
}

func TestT29D2LatestRealRunAndDemoIsolation(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1, 2)
	at := t29d2TestTime()
	for _, input := range []struct {
		plant  uint
		run    string
		issued time.Time
		value  float64
		demo   bool
	}{
		{1, "old", at.Add(-time.Hour), 1, false},
		{1, "new", at, 2, false},
		{1, "demo", at.Add(time.Hour), 99, true},
		{2, "plant2", at, 3, false},
	} {
		t29d2TestRequest(t, r, http.MethodPost, "grids", t29d2GridPush{
			RunID: input.run, Product: t29d2ProductMeasured, IssuedAt: input.issued, IsDemo: input.demo,
			Cells: []t29d2GridIn{{PlantID: input.plant, ValidTime: at, Value: t29d2TestFloat(input.value)}},
		}, 200, nil)
	}
	var out t29d2GridResult
	t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("grids", t29d2ProductMeasured, nil), nil, 200, &out)
	if out.Count != 2 || out.IsDemo || !out.Assessable || out.Cells[0].RunID != "new" || *out.Cells[0].Value != 2 || out.Cells[1].PlantID != 2 {
		t.Fatalf("latest real run must be chosen per plant: %+v", out)
	}
	t29d2TestRequest(t, t29d2TestRouter(db, 1), http.MethodGet, t29d2TestPath("grids", t29d2ProductMeasured, nil), nil, 200, &out)
	if out.Count != 1 || out.Cells[0].PlantID != 1 {
		t.Fatalf("read exceeded PlantIDs: %+v", out)
	}
	t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("grids", t29d2ProductMeasured, url.Values{
		"plantId": {"1"}, "i": {"0"}, "j": {"0"}, "fillMissing": {"1"}, "stepMin": {"60"},
	}), nil, 200, &out)
	if out.Count != 3 || out.Valued != 1 || *out.Cells[0].Value != 2 || out.Cells[0].PlantID != 1 {
		t.Fatalf("grid fill mixed authorized plants: %+v", out)
	}
	t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("grids", t29d2ProductMeasured, url.Values{"runId": {"demo"}}), nil, 200, &out)
	if out.Count != 1 || !out.IsDemo || out.Source != t29d2SourceSeed || out.Assessable || out.Cells[0].Assessable {
		t.Fatalf("demo must remain isolated from assessments: %+v", out)
	}
	// 即使库内来源标错，预报也不能在读取时被升级成实测。
	for _, product := range []string{t29d2ProductNWP, t29d2ProductRadar} {
		meta := t29d2FromStored(product, t29d2SourceMeasured, false, t29d2TestFloat(1), at)
		if meta.Source != t29d2SourceEstimated || meta.Assessable {
			t.Fatalf("forecast promoted to measured: %+v", meta)
		}
	}
}

func TestT29D2FillRejectsForeignRows(t *testing.T) {
	at := t29d2TestTime()
	i, j, zone := 4, 8, uint(1)
	q := t29d2Query{Product: t29d2ProductNWP, From: at, To: at.Add(time.Hour), FromUnix: at.Unix(), ToUnix: at.Add(time.Hour).Unix(), Plants: []uint{1}, I: &i, J: &j, ZoneID: &zone, StepMin: 60, Fill: true}
	grids := t29d2FillGrid(q, []t29d2GridCell{
		{PlantID: 2, Product: q.Product, ValidUnix: at.Unix(), ValidTime: at, I: i, J: j, Value: t29d2TestFloat(99)},
		{PlantID: 1, Product: q.Product, ValidUnix: at.Unix(), ValidTime: at, I: i + 1, J: j, Value: t29d2TestFloat(98)},
	})
	if len(grids) != 1 || grids[0].Value != nil || grids[0].PlantID != 1 || grids[0].Lng != nil || grids[0].Source != t29d2SourceMissing {
		t.Fatalf("foreign grid contaminated missing slot: %+v", grids)
	}
	areal := t29d2FillAreal(q, []t29d2ArealRain{
		{PlantID: 2, ZoneID: 1, Product: q.Product, ValidUnix: at.Unix(), ValidTime: at, Value: t29d2TestFloat(99)},
		{PlantID: 1, ZoneID: 2, Product: q.Product, ValidUnix: at.Unix(), ValidTime: at, Value: t29d2TestFloat(98)},
	})
	if len(areal) != 1 || areal[0].Value != nil || areal[0].RunID != "" || areal[0].Source != t29d2SourceMissing {
		t.Fatalf("foreign areal rain contaminated missing slot: %+v", areal)
	}
	q.Plants = []uint{1, 2}
	if len(t29d2FillGrid(q, nil)) != 0 || len(t29d2FillAreal(q, nil)) != 0 {
		t.Fatal("multiple plants cannot share a time-slot map")
	}
}

func TestT29D2ValidationAndUnavailableStore(t *testing.T) {
	db := t29d2TestDB(t)
	r := t29d2TestRouter(db, 1)
	for _, values := range []url.Values{
		{"fillMissing": {"1"}, "stepMin": {"0"}, "i": {"4"}, "j": {"8"}},
		{"fillMissing": {"1"}, "stepMin": {"60"}, "i": {"4"}},
		{"plantId": {"invalid"}},
		{"i": {"invalid"}},
		{"runId": {"run with spaces"}},
	} {
		t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath("grids", t29d2ProductNWP, values), nil, 400, nil)
	}
	for _, kind := range []string{"grids", "areal"} {
		t29d2TestRequest(t, r, http.MethodGet, t29d2TestPath(kind, "unknown", nil), nil, 400, nil)
		t29d2TestRequest(t, r, http.MethodGet, kind+"?product=nwp&from=2026-12-16T00:00:00Z&to=2026-12-20T00:00:00Z", nil, 400, nil)
		t29d2TestRequest(t, t29d2TestRouter(nil, 1), http.MethodGet, t29d2TestPath(kind, t29d2ProductNWP, nil), nil, 503, nil)
	}
	at := t29d2TestTime()
	for _, value := range []float64{-1, math.NaN(), math.Inf(1)} {
		if _, msg := t29d2CleanValue(&value); msg == "" {
			t.Fatalf("invalid rainfall accepted: %v", value)
		}
	}
	batch, msg := t29d2NormalizeBatch("valid", t29d2ProductRadar, "provider", "mm", at, false, 60, true)
	if msg != "" {
		t.Fatal(msg)
	}
	if _, msg := t29d2BuildGrid(batch, t29d2GridIn{PlantID: 1, ValidTime: at, Lng: math.NaN()}, t29d2IDSet([]uint{1})); msg == "" {
		t.Fatal("nonfinite coordinates accepted")
	}
	if _, msg := t29d2CleanDbz(t29d2ProductRadar, t29d2TestFloat(101)); msg == "" {
		t.Fatal("invalid reflectivity accepted")
	}
	// UTC 归一化后必须查询同一有效时刻。
	local := at.In(time.FixedZone("UTC+8", 8*3600))
	row, msg := t29d2BuildGrid(batch, t29d2GridIn{PlantID: 1, ValidTime: local}, t29d2IDSet([]uint{1}))
	if msg != "" || row.ValidUnix != at.Unix() || !row.ValidTime.Equal(at) {
		t.Fatalf("timezone changed the validity instant: %+v %s", row, msg)
	}
}
