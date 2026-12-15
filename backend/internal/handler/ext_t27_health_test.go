package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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

func t27HealthDB(t *testing.T, models ...any) *gorm.DB {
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
	t.Cleanup(func() { _ = conn.Close() })
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func t27HealthCreate(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func t27HealthRequest(t *testing.T, db *gorm.DB, ids []uint, path string) (int, t27HealthResult, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: ids, Org: model.Org{Base: model.Base{ID: 1}, Path: path, Type: "group"}})
	})
	t27HealthRoutes(&H{DB: db}, r.Group("/api"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/t27/data/quality-audit", nil))
	var body struct {
		Code int
		Data t27HealthResult
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code == http.StatusOK && body.Code != 0 {
		t.Fatalf("unexpected response: %s", w.Body)
	}
	return w.Code, body.Data, w.Body.String()
}

func t27HealthFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db := t27HealthDB(t, &model.Org{}, &model.Plant{}, &model.Device{},
		&SupPlant{}, &SupDma{}, &SupPipe{}, &SupRuralStation{}, &HydStation{},
		&model.DrainZone{}, &model.Manhole{}, &model.PipeSegment{}, &model.PumpStation{},
		&IotDevice{}, &IotProperty{}, &IotBind{}, &model.MonitorPoint{}, &IotMonReading{}, &IotDevReading{})
	t27HealthCreate(t, db,
		&model.Org{Base: model.Base{ID: 11}, Path: "/1/11/", Code: "p1"},
		&model.Org{Base: model.Base{ID: 12}, Path: "/1/12/", Code: "p2"},
		&model.Org{Base: model.Base{ID: 13}, Path: "/9/13/", Code: "p3"},
		&model.Plant{Base: model.Base{ID: 1}, OrgID: 11},
		&model.Plant{Base: model.Base{ID: 2}, OrgID: 12},
		&model.Plant{Base: model.Base{ID: 3}, OrgID: 13})
	ref := SupOrgRef{PlantID: 1, OrgPath: "/1/11/"}
	t27HealthCreate(t, db,
		&SupPlant{Base: model.Base{ID: 1}, SupOrgRef: ref, Code: "SP1"},
		&SupDma{Base: model.Base{ID: 1}, SupOrgRef: ref, Code: "DMA1"},
		&SupRuralStation{Base: model.Base{ID: 1}, SupOrgRef: ref, Code: "RS1"},
		&HydStation{Base: model.Base{ID: 1}, SupOrgRef: ref, Code: "HY1"},
		&SupPipe{Base: model.Base{ID: 1}, SupOrgRef: ref, Code: "SP-A", Name: "人民路主干管", SupPlantID: 1, DmaID: 1, FromNode: "A", ToNode: "B"},
		&SupPipe{Base: model.Base{ID: 2}, SupOrgRef: ref, Code: "SP-B", Name: "迎宾路支管", SupPlantID: 1, DmaID: 1, FromNode: "B", ToNode: "C"},
		&SupPipe{Base: model.Base{ID: 3}, SupOrgRef: ref, Code: "SP-C", Name: "未知", SupPlantID: 999, DmaID: 1, FromNode: "X", ToNode: "Y"},
		&model.DrainZone{Base: model.Base{ID: 1}, PlantID: 1, Code: "Z1"},
		&model.PumpStation{Base: model.Base{ID: 1}, PlantID: 1, ZoneID: 1, Code: "PU1"})
	for i := uint(1); i <= 5; i++ {
		t27HealthCreate(t, db, &model.Manhole{ID: i, PlantID: 1, ZoneID: 1})
	}
	t27HealthCreate(t, db,
		&model.PipeSegment{ID: 1, PlantID: 1, ZoneID: 1, UpID: 1, DownID: 2, Road: "人民路"},
		&model.PipeSegment{ID: 2, PlantID: 1, ZoneID: 1, UpID: 2, DownID: 3, Road: "迎宾路"},
		&model.PipeSegment{ID: 3, PlantID: 1, ZoneID: 1, UpID: 4, DownID: 999, Road: " 未命名 "},
		&IotProperty{ProductKey: "meter", Code: "flow", SampleSec: 60})
	now := time.Now().Add(-time.Minute)
	stale := now.Add(-time.Hour)
	targets := []string{"sup_plant", "pump", "plant", "hyd_station", "sup_rural", "sup_dma"}
	for i, target := range targets {
		id := uint(i + 1)
		code := fmt.Sprintf("D%d", id)
		seen, online := &now, true
		if i == 1 || i == 5 {
			seen, online = &stale, false
		}
		t27HealthCreate(t, db, &IotDevice{IotCode: code, PlantID: 1, ProductKey: "meter", TargetType: target, TargetID: 1, LastSeen: seen, Online: online, SecretHash: "t27-secret-do-not-leak"})
		if i == 5 {
			continue
		}
		pointCode := fmt.Sprintf("MP%d", id)
		t27HealthCreate(t, db, &model.MonitorPoint{Base: model.Base{ID: id}, PlantID: 1, Code: pointCode},
			&IotBind{IotCode: code, ProductKey: "meter", PropCode: "flow", Target: "monitor", TargetID: id, TargetCode: pointCode})
		at := now
		if i == 1 {
			at = stale
		}
		t27HealthCreate(t, db, &IotMonReading{PointID: id, TS: at, Q: iotQOK, Value: 2})
		if i == 2 {
			// Same timestamp: the larger ID wins, so an earlier normal row must
			// never hide the latest abnormal reading.
			t27HealthCreate(t, db, &IotMonReading{PointID: id, TS: at, Q: iotQFault, Value: 3})
		}
	}
	// Out-of-scope rows must not change either counts or topology degrees.
	for _, plant := range []uint{2, 3} {
		path := "/1/12/"
		if plant == 3 {
			path = "/9/13/"
		}
		t27HealthCreate(t, db,
			&SupPipe{SupOrgRef: SupOrgRef{PlantID: plant, OrgPath: path}, Code: fmt.Sprintf("OTHER%d", plant), Name: "域外路", FromNode: "X", ToNode: "Y"},
			&model.PipeSegment{PlantID: plant, UpID: 4, DownID: 999, Road: "域外路"},
			&IotDevice{IotCode: fmt.Sprintf("OTHER%d", plant), ProductKey: "meter", PlantID: plant, Online: true, LastSeen: &now})
	}
	return db
}

func TestT27HealthAuditReadOnly(t *testing.T) {
	db := t27HealthFixture(t)
	// A database-enforced read-only connection also covers accidental migrations,
	// audit-log writes and seed creation during route registration.
	if err := db.Exec("PRAGMA query_only = ON").Error; err != nil {
		t.Fatal(err)
	}
	status, got, raw := t27HealthRequest(t, db, []uint{1}, "/1/")
	if status != http.StatusOK {
		t.Fatalf("status=%d %s", status, raw)
	}
	for _, sector := range []string{"supply", "drainage"} {
		v := got.Topology[sector]
		if v.Total != 3 || v.WithRoad != 2 || v.RoadRate != 66.67 || v.Isolated != 1 || v.IsolatedRate != 33.33 || v.Missing != 1 || v.MissingRate != 33.33 || v.Suspect != 1 || v.SuspectRate != 33.33 {
			t.Fatalf("%s topology: %+v", sector, v)
		}
	}
	want := t27Sensors{Devices: 6, Online: 4, OnlineRate: 66.67, LatestSamples: 5, NormalSamples: 4, NormalRate: 80, UnknownSamples: 1, CompleteBindings: 5, BindingRate: 83.33}
	if got.Sensors != want {
		t.Fatalf("sensors got=%+v want=%+v", got.Sensors, want)
	}
	if len(got.Trust) != 5 {
		t.Fatalf("trust: %+v", got.Trust)
	}
	for _, row := range got.Trust {
		wantMeasured := 0
		if row.Sector == "supply" || row.Sector == "hydro" || row.Sector == "rural" {
			wantMeasured = 1
		}
		if row.Total == 0 || row.Measured != wantMeasured || row.Measured+row.EstimatedDemo != row.Total {
			t.Fatalf("trust: %+v", row)
		}
		if row.MeasuredRate != iotRate(int64(wantMeasured), int64(row.Total), true) {
			t.Fatalf("trust rate: %+v", row)
		}
	}
	if strings.Contains(raw, "t27-secret-do-not-leak") || strings.Contains(raw, "OTHER") {
		t.Fatalf("leaked data: %s", raw)
	}
	if got.AsOf.IsZero() || len(got.Notes) < 5 {
		t.Fatalf("missing basis: %s", raw)
	}
	var contract struct {
		Source  string           `json:"source"`
		Summary map[string]any   `json:"summary"`
		Checks  []map[string]any `json:"checks"`
		Issues  []map[string]any `json:"issues"`
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil || json.Unmarshal(envelope.Data, &contract) != nil {
		t.Fatalf("invalid compatibility contract: %s", raw)
	}
	if contract.Source == "" || len(contract.Summary) == 0 || len(contract.Checks) == 0 || contract.Issues == nil {
		t.Fatalf("missing contract fields/source basis: %s", raw)
	}
}

func TestT27HealthRejectsForeignScopeFilters(t *testing.T) {
	db := t27HealthFixture(t)
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, query, orgHeader string }{
		{"foreign plant query", "?plantId=2", ""},
		{"foreign organization query", "?orgId=13", ""},
		{"foreign organization header", "", "11"},
		{"malformed plant query", "?plantId=bogus", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}, Org: model.Org{Base: model.Base{ID: 1}, Path: "/1/", Type: "group"}})
			})
			t27HealthRoutes(&H{DB: db}, r.Group("/api"))
			req := httptest.NewRequest(http.MethodGet, "/api/t27/data/quality-audit"+tc.query, nil)
			if tc.orgHeader != "" {
				req.Header.Set("X-Org-ID", tc.orgHeader)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {
				t.Fatalf("expected scope denial, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestT27HealthMissingTables(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint(partial), func(t *testing.T) {
			db := t27HealthDB(t)
			if partial {
				if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.PipeSegment{}); err != nil {
					t.Fatal(err)
				}
				t27HealthCreate(t, db, &model.Org{Base: model.Base{ID: 11}, Path: "/1/11/"}, &model.Plant{Base: model.Base{ID: 1}, OrgID: 11}, &model.PipeSegment{PlantID: 1, UpID: 1, DownID: 2})
			}
			if err := db.Exec("PRAGMA query_only = ON").Error; err != nil {
				t.Fatal(err)
			}
			status, got, raw := t27HealthRequest(t, db, []uint{1}, "/1/")
			if status != http.StatusOK || len(got.MissingTables) == 0 {
				t.Fatalf("fallback: %d %s", status, raw)
			}
			if got.Sensors != (t27Sensors{}) {
				t.Fatalf("invented sensor data: %+v", got.Sensors)
			}
			want := 0
			if partial {
				want = 1
			}
			if got.Topology["drainage"].Total != want || got.Topology["drainage"].Missing != want {
				t.Fatalf("partial topology: %+v", got.Topology)
			}
			if db.Migrator().HasTable("iot_device") || db.Migrator().HasTable("sup_pipes") {
				t.Fatal("GET created tables")
			}
		})
	}
}

func TestT27HealthPlantAndOrgScope(t *testing.T) {
	db := t27HealthFixture(t)
	// A forged row with an authorized PlantID but an unrelated organization is
	// excluded even though the corresponding plant belongs to the current tree.
	t27HealthCreate(t, db, &SupPipe{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/9/"}, Code: "BAD-PATH", Name: "域外路"})
	for _, tc := range []struct {
		name           string
		ids            []uint
		path           string
		total, devices int
	}{
		{"one plant", []uint{1}, "/1/", 3, 6},
		{"org intersects ids", []uint{1, 2, 3}, "/1/11/", 3, 6},
		{"no plants", nil, "/1/", 0, 0},
		{"empty org", []uint{1}, "", 0, 0},
		{"outside org", []uint{1}, "/9/", 0, 0},
		{"wildcard org", []uint{1}, "/%/", 0, 0},
		{"missing plant", []uint{999}, "/1/", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, got, raw := t27HealthRequest(t, db, tc.ids, tc.path)
			if status != 200 || got.Topology["supply"].Total != tc.total || got.Sensors.Devices != tc.devices {
				t.Fatalf("scope: %d %s", status, raw)
			}
		})
	}
	// Even a supplied PlantID cannot authorize legacy plant-only rows when the
	// organization mapping is absent.
	if err := db.Migrator().DropTable(&model.Org{}); err != nil {
		t.Fatal(err)
	}
	_, got, _ := t27HealthRequest(t, db, []uint{1}, "/1/")
	if got.Sensors.Devices != 0 || got.Topology["drainage"].Total != 0 {
		t.Fatalf("missing org widened scope: %+v", got)
	}
}

func TestT27HealthBindingsAndMissingQuality(t *testing.T) {
	db := t27HealthFixture(t)
	// A registered but unbound property makes every device incomplete. A binding
	// into another plant never completes the source device or contributes q=0.
	t27HealthCreate(t, db, &IotProperty{ProductKey: "meter", Code: "press", SampleSec: 60},
		&model.MonitorPoint{Base: model.Base{ID: 99}, PlantID: 2, Code: "MP99"},
		&IotBind{IotCode: "D6", ProductKey: "meter", PropCode: "flow", Target: "monitor", TargetID: 99, TargetCode: "MP99"},
		&IotMonReading{PointID: 99, TS: time.Now().Add(-time.Minute), Q: iotQOK})
	_, got, _ := t27HealthRequest(t, db, []uint{1}, "/1/")
	if got.Sensors.CompleteBindings != 0 || got.Sensors.LatestSamples != 5 || got.Sensors.UnknownSamples != 7 {
		t.Fatalf("binding checks: %+v", got.Sensors)
	}
	// Legacy readings without q remain unknown rather than silently becoming
	// normal, even if the binding exists and the value is fresh.
	if err := db.Migrator().DropTable(&IotMonReading{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.MonitorReading{}); err != nil {
		t.Fatal(err)
	}
	t27HealthCreate(t, db, &model.MonitorReading{PointID: 1, TS: time.Now().Add(-time.Minute), Value: 4})
	status, got, raw := t27HealthRequest(t, db, []uint{1}, "/1/")
	if status != 200 || got.Sensors.LatestSamples != 0 || got.Sensors.NormalRate != 0 || got.Sensors.UnknownSamples != 12 {
		t.Fatalf("legacy q: %d %s", status, raw)
	}
	for _, row := range got.Trust {
		if row.Measured != 0 {
			t.Fatalf("legacy q invented measured data: %+v", row)
		}
	}
}

func TestT27HealthRegistrationAndErrors(t *testing.T) {
	registered := false
	for _, f := range extRoutes {
		if reflect.ValueOf(f).Pointer() == reflect.ValueOf(t27HealthRoutes).Pointer() {
			registered = true
		}
	}
	if !registered {
		t.Fatal("route was not registered by init")
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	t27HealthRoutes(&H{}, router.Group("/api"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/t27/data/quality-audit", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", w.Code)
	}
	status, _, _ := t27HealthRequest(t, nil, []uint{1}, "/1/")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("database unavailable: %d", status)
	}
	db := t27HealthFixture(t)
	if err := db.Callback().Query().Before("gorm:query").Register("t27_fail_read", func(tx *gorm.DB) {
		if tx.Statement.Table == "sup_pipes" {
			tx.AddError(errors.New("forced query failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	status, _, raw := t27HealthRequest(t, db, []uint{1}, "/1/")
	if status != http.StatusInternalServerError || strings.Contains(raw, "forced query failure") {
		t.Fatalf("query failure was hidden or leaked: %d %s", status, raw)
	}
}

func TestT27HealthDeviceMetricAndDuplicateBindings(t *testing.T) {
	db := t27HealthFixture(t)
	now, future := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	t27HealthCreate(t, db, &model.Device{Base: model.Base{ID: 1}, PlantID: 1},
		&IotProperty{ProductKey: "device_selfcheck", Code: "batt_v", SampleSec: 1},
		&IotBind{IotCode: "D1", ProductKey: "meter", PropCode: "flow", Target: "metric", TargetID: 1, TargetCode: "inflow", Agg: "sum"},
		&IotBind{IotCode: "D6", ProductKey: "meter", PropCode: "flow", Target: "device", TargetID: 1, TargetCode: "pressure"},
		&IotDevReading{DeviceID: 1, Code: "pressure", TS: now, Q: iotQOK},
		&IotDevReading{DeviceID: 1, Code: "vibration", TS: future, Q: iotQFault})
	if err := db.Model(&IotDevice{}).Where("iot_code = ?", "D6").Updates(map[string]any{"last_seen": future, "online": true}).Error; err != nil {
		t.Fatal(err)
	}
	status, got, raw := t27HealthRequest(t, db, []uint{1}, "/1/")
	if status != http.StatusOK || got.Sensors.Devices != 6 || got.Sensors.Online != 4 || got.Sensors.LatestSamples != 6 || got.Sensors.NormalSamples != 5 || got.Sensors.CompleteBindings != 6 || got.Sensors.UnknownSamples != 0 {
		t.Fatalf("device bindings: %d %s", status, raw)
	}
	// A metric-only target is a complete binding but has no raw quality code;
	// hourly aggregates must not be presented as a latest normal message.
	if err := db.Where("iot_code = ?", "D6").Delete(&IotBind{}).Error; err != nil {
		t.Fatal(err)
	}
	t27HealthCreate(t, db, &IotBind{IotCode: "D6", ProductKey: "meter", PropCode: "flow", Target: "metric", TargetID: 1, TargetCode: "inflow", Agg: "sum"})
	_, got, _ = t27HealthRequest(t, db, []uint{1}, "/1/")
	if got.Sensors.CompleteBindings != 6 || got.Sensors.LatestSamples != 5 || got.Sensors.UnknownSamples != 1 {
		t.Fatalf("metric-only quality: %+v", got.Sensors)
	}
}
