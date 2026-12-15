package handler

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/logger"
	"net/http"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestT29supLatestReadingsRequireFreshMQTTQualityGoodRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t29sup_latest_readings?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER PRIMARY KEY, plant_id INTEGER, point_code TEXT, value REAL NULL, q INTEGER, dev_ts DATETIME NULL, recv_ts DATETIME, source TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	rows := []struct {
		plant  uint
		code   string
		value  float64
		q      int
		source string
		recv   time.Time
	}{
		{1, "fresh", 1.25, 0, "mqtt", now.Add(-time.Minute)},
		{1, "bad_quality", 2.5, 3, "mqtt", now.Add(-time.Minute)},
		{1, "seeded", 3.75, 0, "seed", now.Add(-time.Minute)},
		{1, "stale", 4.5, 0, "mqtt", now.Add(-20 * time.Minute)},
		{2, "foreign", 5.5, 0, "mqtt", now.Add(-time.Minute)},
	}
	for i, row := range rows {
		if err := db.Exec(`INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,dev_ts,recv_ts,source) VALUES(?,?,?,?,?,?,?,?)`, i+1, row.plant, row.code, row.value, row.q, row.recv, row.recv, row.source).Error; err != nil {
			t.Fatal(err)
		}
	}
	got := t29supReadLatest(db, []uint{1}, []string{"fresh", "bad_quality", "seeded", "stale", "absent", "foreign"}, now)
	if got["fresh"].Value != 1.25 || got["fresh"].Source != "measured" || got["fresh"].IsDemo {
		t.Fatalf("fresh MQTT value should be measured: %+v", got["fresh"])
	}
	for code, state := range map[string]string{"bad_quality": "quality_error", "seeded": "non_measured", "stale": "stale", "absent": "missing", "foreign": "missing"} {
		if got[code].Value != nil || got[code].Source != "missing" || got[code].State != state {
			t.Errorf("%s should be missing (%s): %+v", code, state, got[code])
		}
	}
}

func TestT29supLatestMissingTableReturnsMissing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t29sup_latest_missing?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	got := t29supReadLatest(db, []uint{1}, []string{"point"}, time.Now())
	if got["point"].Value != nil || got["point"].Source != "missing" {
		t.Fatalf("missing latest table must be represented as missing: %+v", got["point"])
	}
}

func t29supTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	models := append([]any{&SupSource{}, &SupPlant{}, &SupDma{}, &SupPumphouse{}, &SupQualityPoint{}, &SupLeakOrder{}, &SupDispatchOrder{}}, supT25Models...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY AUTOINCREMENT,plant_id INTEGER,point_code TEXT,value REAL NULL,q INTEGER,dev_ts DATETIME NULL,recv_ts DATETIME,source TEXT)",
		"CREATE TABLE iot_device(iot_code TEXT,plant_id INTEGER,target_type TEXT,target_id INTEGER,product_key TEXT)",
		"CREATE TABLE iot_bind(iot_code TEXT,prop_code TEXT,target TEXT,target_id INTEGER,target_code TEXT)",
		"CREATE TABLE iot_property(product_key TEXT,code TEXT,sample_sec INTEGER)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func t29supBind(t *testing.T, db *gorm.DB, plant uint, target string, id uint, prop string, value any, source string, q int, recv time.Time, cycle int) string {
	t.Helper()
	code := fmt.Sprintf("custom-%d-%s-%d-%s", plant, target, id, prop)
	if err := db.Exec("INSERT INTO iot_point_latest(plant_id,point_code,value,q,dev_ts,recv_ts,source) VALUES(?,?,?,?,?,?,?)", plant, code, value, q, recv, recv, source).Error; err != nil {
		t.Fatal(err)
	}
	var point uint
	db.Raw("SELECT point_id FROM iot_point_latest WHERE point_code = ?", code).Scan(&point)
	for _, args := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO iot_device(iot_code,plant_id,target_type,target_id,product_key) VALUES(?,?,?,?,?)", []any{code, plant, target, id, code}},
		{"INSERT INTO iot_bind(iot_code,prop_code,target,target_id,target_code) VALUES(?,?,?,?,?)", []any{code, prop, "monitor", point, code}},
		{"INSERT INTO iot_property(product_key,code,sample_sec) VALUES(?,?,?)", []any{code, prop, cycle}},
	} {
		if err := db.Exec(args.sql, args.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	return code
}
func t29supRouter(db *gorm.DB, ids []uint) *gin.Engine {
	r := supT25TestRouter(db, ids)
	h := &H{DB: db}
	r.GET("/api/supply/overview", h.supOverview)
	r.GET("/api/supply/source/overview", h.supSourceOverview)
	r.GET("/api/supply/source/plants/:id/series", h.supPlantSeries)
	r.GET("/api/supply/leak/overview", h.supLeakOverview)
	r.GET("/api/supply/leak/dmas/:id", h.supDmaDetail)
	r.GET("/api/supply/secondary/overview", h.supSecondaryOverview)
	r.GET("/api/supply/secondary/pumphouses/:id/series", h.supPumphouseSeries)
	r.GET("/api/supply/quality/overview", h.supQualityOverview)
	r.GET("/api/supply/quality/points/:id/series", h.supQualitySeries)
	r.GET("/api/supply/dispatch/overview", h.supDispatchOverview)
	return r
}
func t29supGet(t *testing.T, r *gin.Engine, path string) map[string]any {
	t.Helper()
	status, body := supReqJSON(t, r, http.MethodGet, path, nil)
	if status != 200 || body["code"] != float64(0) {
		t.Fatalf("%s status=%d body=%v", path, status, body)
	}
	return body["data"].(map[string]any)
}
func TestT29supFreshnessCycleAndInvalidSources(t *testing.T) {
	db := t29supTestDB(t)
	now := time.Now().Truncate(time.Second)
	t29supBind(t, db, 1, "sup_dma", 1, "flow", 12.0, "mqtt", 0, now.Add(-20*time.Minute), 600)
	got := t29supObjectReadings(db, 1, "sup_dma", 1, map[string]string{"flow": "flow"}, now)
	if got["flow"].Value != 12.0 || got["flow"].Source != "measured" {
		t.Fatalf("3 sample cycles should permit 20min reading: %+v", got)
	}
	for i, source := range []string{"simulated", "demo_feed", "seed"} {
		code := t29supBind(t, db, 1, "sup_dma", uint(i+2), "flow", 20.0, source, 0, now, 60)
		row := t29supReadLatest(db, []uint{1}, []string{code}, now)[code]
		if row.Value != nil || row.Source != "missing" {
			t.Errorf("%s must not enter measured metrics: %+v", source, row)
		}
	}
	code := t29supBind(t, db, 1, "sup_dma", 10, "flow", nil, "mqtt", 0, now, 60)
	if got := t29supReadLatest(db, []uint{1}, []string{code}, now)[code]; got.Value != nil || got.Source != "missing" {
		t.Fatalf("null MQTT value: %+v", got)
	}
	if got := t29supReadLatest(db, nil, []string{code}, now)[code]; got.Value != nil {
		t.Fatal("empty permissions leaked")
	}
}
func TestT29supObjectBindingsRespectAssetAndPlant(t *testing.T) {
	db := t29supTestDB(t)
	now := time.Now()
	t29supBind(t, db, 1, "sup_dma", 1, "flow", 10.0, "mqtt", 0, now, 60)
	t29supBind(t, db, 2, "sup_dma", 1, "press", 0.45, "mqtt", 0, now, 60)
	got := t29supObjectReadings(db, 1, "sup_dma", 1, map[string]string{"flow": "flow", "press": "press"}, now)
	if got["flow"].Value != 10.0 || got["press"].Value != nil {
		t.Fatalf("asset/plant binding isolation: %+v", got)
	}
	db.Exec("UPDATE iot_bind SET target_id=9999 WHERE prop_code='flow'")
	if got := t29supObjectReadings(db, 1, "sup_dma", 1, map[string]string{"flow": "flow"}, now); got["flow"].Value != nil {
		t.Fatalf("point ID must match binding: %+v", got)
	}
}
func TestT29supEnergyUsesTotalKwhOverDeliveryVolume(t *testing.T) {
	r := map[string]t29supReading{}
	for k, v := range map[string]float64{"intakeKwh": 100, "intakeM3": 1000, "deliveryKwh": 200, "deliveryM3": 2000, "secondaryKwh": 300, "secondaryM3": 500} {
		r[k] = t29supReading{Value: v, Source: "measured"}
	}
	got := t29supEnergyUnits(r)
	if got["totalUnit"] != 0.3 || got["kwhTotal"] != 600.0 {
		t.Fatalf("must divide 600/2000, never add unit ratios: %+v", got)
	}
	r["deliveryM3"] = t29supReading{Value: 0.0, Source: "measured"}
	if got := t29supEnergyUnits(r); got["totalUnit"] != nil {
		t.Fatalf("zero volume must be missing: %+v", got)
	}
	r["intakeKwh"] = t29supReading{Value: 100.0, Source: "seed"}
	if got := t29supEnergyUnits(r); got["kwhTotal"] != nil {
		t.Fatalf("seed energy cannot enter aggregate: %+v", got)
	}
}
func TestT29supOverviewScopesAndMissingHistoricalKPIs(t *testing.T) {
	db := t29supTestDB(t)
	now := time.Now()
	p := SupPlant{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/foreign/"}, Name: "A", Capacity: 10}
	db.Create(&p)
	d := SupDma{SupOrgRef: p.SupOrgRef, Name: "D", SupPlant: p.ID, Legit: 99999, Press: 0.5, Leak: 88}
	db.Create(&d)
	db.Create(&SupPlant{SupOrgRef: SupOrgRef{PlantID: 2}, Name: "Denied"})
	t29supBind(t, db, 1, "sup_dma", d.ID, "flow", 123.0, "mqtt", 0, now, 60)
	t29supBind(t, db, 1, "sup_dma", d.ID, "press", 0.32, "mqtt", 0, now, 60)
	r := t29supRouter(db, []uint{1})
	old := t29supGet(t, r, "/api/supply/overview")
	kpi := old["kpi"].(map[string]any)
	if kpi["plants"] != float64(1) || kpi["flowNow"] != 123.0 {
		t.Fatalf("PlantIDs should include foreign org path assets: %+v", kpi)
	}
	for _, k := range []string{"supplyY", "salesY", "nrw", "pressRate", "loadRate", "qualityRate"} {
		if kpi[k] != nil {
			t.Errorf("%s must be missing: %+v", k, kpi)
		}
	}
	t25 := t29supGet(t, r, "/api/supply/t25/overview")
	energy := t25["energy"].(map[string]any)
	if len(energy["byPlant"].([]any)) != 1 || energy["totalUnit"] != nil || t25["cjj92"].(map[string]any)["rblPct"] != nil {
		t.Fatalf("T25 scope/missing metrics: %+v", t25)
	}
	empty := t29supGet(t, t29supRouter(db, nil), "/api/supply/overview")["kpi"].(map[string]any)
	if empty["plants"] != float64(0) || empty["flowNow"] != nil {
		t.Fatalf("empty scope: %+v", empty)
	}
	leak := t29supGet(t, r, "/api/supply/t25/leak/cjj92")
	if leak["summary"].(map[string]any)["supplyM3d"] != nil {
		t.Fatal("synthetic daily quantity leaked")
	}
}
func TestT29supSecondaryDoesNotUseSeedUnitOrUnmeasuredQuality(t *testing.T) {
	db := t29supTestDB(t)
	now := time.Now()
	p := SupPumphouse{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "P", Status: "running", Cl: 0.5, Turb: 0.2}
	db.Create(&p)
	db.Create(&SupTankCleanLog{SupOrgRef: p.SupOrgRef, PumphouseID: p.ID, KwhPerM3: 0.21})
	r := t29supRouter(db, []uint{1})
	data := t29supGet(t, r, "/api/supply/t25/secondary/tanks")
	row := data["tanks"].([]any)[0].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	if row["kwhPerM3"] != nil || row["qualityOk"] != nil || kpi["tankQualityPct"] != nil || kpi["avgKwhPerM3"] != nil {
		t.Fatalf("seed status/unit/water quality must not be used: %+v", data)
	}
	for prop, v := range map[string]float64{"level": 70, "cl": 0.1, "turb": 0.3, "kwh_day": 40, "volume_day": 200} {
		t29supBind(t, db, 1, "sup_pumphouse", p.ID, prop, v, "mqtt", 0, now, 60)
	}
	data = t29supGet(t, r, "/api/supply/t25/secondary/tanks")
	row = data["tanks"].([]any)[0].(map[string]any)
	kpi = data["kpi"].(map[string]any)
	if row["qualityOk"] != true || row["kwhPerM3"] != 0.2 || kpi["tankQualityPct"] != 100.0 || kpi["avgKwhPerM3"] != 0.2 {
		t.Fatalf("real bound counters should be used: %+v", data)
	}
}
func TestT29supPlantProcessAndHistoryNeverUseSeedReadings(t *testing.T) {
	db := t29supTestDB(t)
	p := SupPlant{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "P", OutTurb: .1, OutCl: .5, OutPH: 7}
	db.Create(&p)
	db.Create(&SupPlantProcess{SupOrgRef: p.SupOrgRef, SupPlantID: p.ID, CoagTurbNTU: .5, ContactMin: 40})
	t29supBind(t, db, 1, "sup_plant", p.ID, "contact_min", 35.0, "mqtt", 0, time.Now(), 60)
	data := t29supGet(t, t29supRouter(db, []uint{1}), fmt.Sprintf("/api/supply/t25/plants/%d/process", p.ID))
	stages := data["stages"].([]any)
	if stages[0].(map[string]any)["value"] != nil || stages[0].(map[string]any)["ok"] != nil || stages[2].(map[string]any)["value"] != 35.0 {
		t.Fatalf("process should use only MQTT: %+v", stages)
	}
	for _, raw := range data["series"].([]any) {
		if raw.(map[string]any)["contactMin"] != nil {
			t.Fatal("latest value repeated into history")
		}
	}
}
func TestT29supDispatchWithoutTrustedHistoryHasNoEvaluation(t *testing.T) {
	db := t29supTestDB(t)
	db.Create(&SupForecastEval{SupOrgRef: SupOrgRef{PlantID: 1}, ForecastM3d: 100, ActualM3d: 99, MapePct: 1})
	r := t29supRouter(db, []uint{1})
	data := t29supGet(t, r, "/api/supply/t25/dispatch/enhanced")
	forecast := data["forecastEval"].(map[string]any)
	if forecast["avgMapePct"] != nil || forecast["sampleCount"] != float64(0) {
		t.Fatalf("seed forecast is no evaluation: %+v", forecast)
	}
	for _, raw := range data["plans"].([]any) {
		row := raw.(map[string]any)
		for _, k := range []string{"totalKwh", "kwhPerM3", "savePct", "peakMinPress"} {
			if row[k] != nil {
				t.Fatalf("no model should return missing %s: %+v", k, row)
			}
		}
	}
	code, body := supReqJSON(t, r, http.MethodPost, "/api/supply/t25/dispatch/simulate", map[string]any{"mode": "daily", "pressDeltaMpa": 0.02})
	if code != 200 {
		t.Fatalf("simulate: %d %+v", code, body)
	}
	sim := body["data"].(map[string]any)
	if sim["simKwh"] != nil || sim["safeCheck"] != nil || sim["persisted"] != false {
		t.Fatalf("no constant-factor evaluation: %+v", sim)
	}
}
func TestT29supRuralRequiresBoundFeedbackAndBothDailyMeters(t *testing.T) {
	db := t29supTestDB(t)
	st := SupRuralStation{SupOrgRef: SupOrgRef{PlantID: 1}, Code: "R1", Name: "R", Online: true, Status: "running", ClMgL: .5, TurbNTU: .1, PressMPa: .3}
	db.Create(&st)
	r := t29supRouter(db, []uint{1})
	data := t29supGet(t, r, "/api/supply/t25/rural-supply")
	if data["kpi"].(map[string]any)["qualityRate"] != nil {
		t.Fatal("seed rural readings entered compliance")
	}
	for prop, value := range map[string]float64{"press": .3, "flow": 12, "cl": .1, "turb": .2, "input_m3_day": 100, "output_m3_day": 90, "disinfection_status": 1, "dose": .5} {
		t29supBind(t, db, 1, "sup_rural_station", st.ID, prop, value, "mqtt", 0, time.Now(), 60)
	}
	data = t29supGet(t, r, "/api/supply/t25/rural-supply")
	row := data["stations"].([]any)[0].(map[string]any)
	zone := row["leakZone"].(map[string]any)
	dis := row["disinfection"].(map[string]any)
	if data["kpi"].(map[string]any)["qualityRate"] != 100.0 || zone["lossRatePct"].(map[string]any)["value"] != 10.0 || dis["equipmentStatus"].(map[string]any)["source"] != "measured" {
		t.Fatalf("bound rural feedback: %+v", data)
	}
	db.Exec("UPDATE iot_point_latest SET q=3 WHERE point_code LIKE '%output_m3_day'")
	data = t29supGet(t, r, "/api/supply/t25/rural-supply")
	zone = data["stations"].([]any)[0].(map[string]any)["leakZone"].(map[string]any)
	if zone["lossRatePct"].(map[string]any)["value"] != nil || zone["abnormal"] != nil {
		t.Fatalf("bad output meter must invalidate loss: %+v", zone)
	}
}
func TestT29supRoutesMissingLatestTableRemainSuccessful(t *testing.T) {
	db := t29supTestDB(t)
	ref := SupOrgRef{PlantID: 1}
	p := SupPlant{SupOrgRef: ref}
	db.Create(&p)
	src := SupSource{SupOrgRef: ref}
	db.Create(&src)
	dma := SupDma{SupOrgRef: ref}
	db.Create(&dma)
	ph := SupPumphouse{SupOrgRef: ref}
	db.Create(&ph)
	qp := SupQualityPoint{SupOrgRef: ref}
	db.Create(&qp)
	st := SupRuralStation{SupOrgRef: ref, Code: "R"}
	db.Create(&st)
	db.Exec("DROP TABLE iot_point_latest")
	r := t29supRouter(db, []uint{1})
	for _, path := range []string{"/api/supply/overview", "/api/supply/source/overview", "/api/supply/source/plants/1/series", "/api/supply/leak/overview", "/api/supply/leak/dmas/1", "/api/supply/secondary/overview", "/api/supply/secondary/pumphouses/1/series", "/api/supply/quality/overview", "/api/supply/quality/points/1/series", "/api/supply/dispatch/overview", "/api/supply/t25/overview", "/api/supply/t25/raw-water", "/api/supply/t25/sources/1/series", "/api/supply/t25/plants/1/process", "/api/supply/t25/leak/cjj92", "/api/supply/t25/network", "/api/supply/t25/secondary/tanks", "/api/supply/t25/quality/closure", "/api/supply/t25/dispatch/enhanced", "/api/supply/t25/rural-supply", "/api/supply/t25/rural-supply/1/series"} {
		t.Run(path, func(t *testing.T) { t29supGet(t, r, path) })
	}
}
