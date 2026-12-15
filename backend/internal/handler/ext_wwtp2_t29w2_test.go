package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29w2TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t29w2_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&WwStaff{}, &WwConfinedPermit{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func t29w2MustIOT(t *testing.T, db *gorm.DB) {
	t.Helper()
	err := db.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER,
		dev_ts TEXT,
		recv_ts TEXT,
		source TEXT
	)`).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29w2InsertPoint(t *testing.T, db *gorm.DB, id int, plant uint, code string, value float64, q int, dev, recv time.Time, source string) {
	t.Helper()
	loc := eqLoc()
	fmtTS := func(ts time.Time) any {
		if ts.IsZero() {
			return nil
		}
		return ts.In(loc).Format("2006-01-02 15:04:05")
	}
	err := db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?,?,?,?,?,?,?,?)`,
		id, plant, code, value, q, fmtTS(dev), fmtTS(recv), source).Error
	if err != nil {
		t.Fatal(err)
	}
}

func t29w2Ctx(plantID string, ids []uint) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/wwtp/safety/locations?plantId="+plantID, nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: ids})
	return c, w
}

func t29w2Decode(t *testing.T, w *httptest.ResponseRecorder) t29w2LocationPayload {
	t.Helper()
	var body struct {
		Code int                  `json:"code"`
		Data t29w2LocationPayload `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("status %d body %s err %v", w.Code, w.Body.String(), err)
	}
	if w.Code != http.StatusOK || body.Code != 0 {
		t.Fatalf("status %d code %d body %s", w.Code, body.Code, w.Body.String())
	}
	return body.Data
}

func t29w2Pt(v float64, q int, recv time.Time, source string) t29w2LocateReading {
	copied := v
	dev := recv
	return t29w2LocateReading{Value: &copied, Q: q, HasQ: true, RecvTS: recv, DevTS: &dev, Source: source}
}

func TestT29W2FreshWindow(t *testing.T) {
	if t29w2LocateFreshFor(0) != 15*time.Minute {
		t.Fatal(t29w2LocateFreshFor(0))
	}
	if t29w2LocateFreshFor(4*time.Minute) != 15*time.Minute {
		t.Fatal(t29w2LocateFreshFor(4 * time.Minute))
	}
	if t29w2LocateFreshFor(10*time.Minute) != 30*time.Minute {
		t.Fatal(t29w2LocateFreshFor(10 * time.Minute))
	}
}

func TestT29W2ParseLocateCode(t *testing.T) {
	staff, kind, ok := t29w2ParseLocateCode("ww.staff.P01001.lat")
	if !ok || staff != "P01001" || kind != "lat" {
		t.Fatalf("%s %s %v", staff, kind, ok)
	}
	staff, kind, ok = t29w2ParseLocateCode("ww.staff.P01.extra.lng")
	if !ok || staff != "P01.extra" || kind != "lng" {
		t.Fatalf("dotted %s %s %v", staff, kind, ok)
	}
	if _, _, ok := t29w2ParseLocateCode("ww.staff.P01001.zone"); ok {
		t.Fatal("unknown kind accepted")
	}
	if _, _, ok := t29w2ParseLocateCode("other.P01001.lat"); ok {
		t.Fatal("foreign prefix accepted")
	}
}

func TestT29W2NoPointIsLost(t *testing.T) {
	got := t29w2ClassifyLocate(t29w2Person{Name: "王五", PermitStatus: "待审批", Place: "入口等候区"}, nil, time.Now(), 0)
	if got.Locate != "失联" || got.Fence != "失联" || got.Reason != "no_point" || got.Zone != nil || got.AlarmFact || got.Lat != nil || got.Source != "missing" || got.IsDemo {
		t.Fatalf("%+v", got)
	}
}

func TestT29W2FenceWaveIsNotBreach(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, eqLoc())
	person := t29w2Person{Code: "P01001", Name: "张三", Place: "储泥池", PermitStatus: "作业中"}
	for _, v := range []float64{0.65, 0.2, 0.99, 2, -1, 0.5} {
		pts := map[string]t29w2LocateReading{
			"lat":   t29w2Pt(31.23, 0, now, "mqtt"),
			"lng":   t29w2Pt(121.47, 0, now, "mqtt"),
			"fence": t29w2Pt(v, 0, now.Add(-time.Minute), "mqtt"),
		}
		got := t29w2ClassifyLocate(person, pts, now, 0)
		if got.Fence == "越界" || got.AlarmFact {
			t.Fatalf("value %v produced breach: %+v", v, got)
		}
		if got.Locate != "已定位" || got.Fence != "未接入围栏" || got.Source != "measured" || got.IsDemo {
			t.Fatalf("value %v: %+v", v, got)
		}
		if got.Zone != nil {
			t.Fatalf("value %v invented zone %s", v, *got.Zone)
		}
	}
}

func TestT29W2FenceZeroAndOne(t *testing.T) {
	now := time.Now()
	person := t29w2Person{StaffID: 7, Code: "P01001", Name: "张三", Post: "安全", StaffStatus: "在岗", PermitCode: "YX01", PermitStatus: "作业中", Place: "储泥池"}
	base := map[string]t29w2LocateReading{
		"lat": t29w2Pt(31.2, 0, now, "mqtt"),
		"lng": t29w2Pt(121.5, 0, now, "mqtt"),
		"acc": t29w2Pt(3.5, 0, now, "mqtt"),
	}
	base["fence"] = t29w2Pt(0, 0, now, "mqtt")
	in := t29w2ClassifyLocate(person, base, now, 0)
	if in.Fence != "围栏内" || in.AlarmFact || in.Locate != "已定位" || in.Source != "measured" || in.IsDemo {
		t.Fatalf("inside: %+v", in)
	}
	if in.Zone == nil || *in.Zone != "储泥池" || in.AccuracyM == nil || *in.AccuracyM != 3.5 || in.AsOf == nil || in.Lat == nil || *in.Lat != 31.2 {
		t.Fatalf("inside fields: %+v", in)
	}
	base["fence"] = t29w2Pt(1, 0, now, "mqtt")
	base["acc"] = t29w2Pt(-1, 0, now, "mqtt")
	out := t29w2ClassifyLocate(person, base, now, 0)
	if out.Fence != "越界" || !out.AlarmFact || out.Zone != nil || out.Locate != "已定位" || out.Source != "measured" || out.AccuracyM != nil {
		t.Fatalf("breach: %+v", out)
	}
}

func TestT29W2FreshnessBoundary(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	person := t29w2Person{Code: "P01001", Name: "张三"}
	fresh := func(recv time.Time) t29w2Location {
		pts := map[string]t29w2LocateReading{
			"lat":   t29w2Pt(31, 0, recv, "mqtt"),
			"lng":   t29w2Pt(121, 0, recv, "mqtt"),
			"fence": t29w2Pt(1, 0, recv, "mqtt"),
		}
		return t29w2ClassifyLocate(person, pts, now, t29w2LocateFreshFor(0))
	}
	if got := fresh(now.Add(-15 * time.Minute)); got.Fence != "越界" || !got.AlarmFact {
		t.Fatalf("15 min still fresh: %+v", got)
	}
	got := fresh(now.Add(-15*time.Minute - time.Second))
	if got.Locate != "失联" || got.Fence != "失联" || got.AlarmFact || got.Lat != nil || got.Source != "missing" || got.Reason != "stale" {
		t.Fatalf("stale must be lost: %+v", got)
	}
}

func TestT29W2NonMeasuredNeverBreach(t *testing.T) {
	now := time.Now()
	person := t29w2Person{Code: "P1", Name: "李四", Place: "粗格栅", PermitStatus: "作业中"}
	for _, source := range []string{"seed", "simulated", "demo_feed", "estimated"} {
		pts := map[string]t29w2LocateReading{
			"lat":   t29w2Pt(31, 0, now, source),
			"lng":   t29w2Pt(121, 0, now, source),
			"fence": t29w2Pt(1, 0, now, source),
		}
		got := t29w2ClassifyLocate(person, pts, now, 0)
		if got.Locate != "失联" || got.AlarmFact || got.Lat != nil || got.Source != "missing" || got.IsDemo || got.Reason != "not_mqtt" {
			t.Fatalf("%s: %+v", source, got)
		}
	}
	for _, q := range []int{2, 3, 4, 6} {
		pts := map[string]t29w2LocateReading{
			"lat":   t29w2Pt(31, q, now, "mqtt"),
			"lng":   t29w2Pt(121, q, now, "mqtt"),
			"fence": t29w2Pt(1, q, now, "mqtt"),
		}
		got := t29w2ClassifyLocate(person, pts, now, 0)
		if got.Fence != "失联" || got.AlarmFact || got.Reason != "quality" || got.Lat != nil {
			t.Fatalf("q=%d: %+v", q, got)
		}
	}
}

func TestT29W2FenceWithoutFixIsLost(t *testing.T) {
	now := time.Now()
	pts := map[string]t29w2LocateReading{"fence": t29w2Pt(1, 0, now, "mqtt")}
	got := t29w2ClassifyLocate(t29w2Person{Code: "P1", Name: "赵六"}, pts, now, 0)
	if got.Locate != "失联" || got.AlarmFact || got.Reason != "no_point" || got.Lat != nil {
		t.Fatalf("%+v", got)
	}
}

func TestT29W2InvalidCoordIsLost(t *testing.T) {
	now := time.Now()
	pts := map[string]t29w2LocateReading{
		"lat":   t29w2Pt(999, 0, now, "mqtt"),
		"lng":   t29w2Pt(121, 0, now, "mqtt"),
		"fence": t29w2Pt(1, 0, now, "mqtt"),
	}
	got := t29w2ClassifyLocate(t29w2Person{Code: "P1"}, pts, now, 0)
	if got.Locate != "失联" || got.AlarmFact || got.Reason != "invalid_coord" || got.Lat != nil || got.Source != "missing" {
		t.Fatalf("%+v", got)
	}
}

func TestT29W2PartialCoordIsLost(t *testing.T) {
	now := time.Now()
	pts := map[string]t29w2LocateReading{
		"lat":   t29w2Pt(31, 0, now, "mqtt"),
		"fence": t29w2Pt(1, 0, now, "mqtt"),
	}
	got := t29w2ClassifyLocate(t29w2Person{Code: "P1"}, pts, now, 0)
	if got.Reason != "partial_coord" || got.AlarmFact || got.Lat != nil || got.Locate != "失联" {
		t.Fatalf("%+v", got)
	}
}

func TestT29W2AsOfUsesEarlierDeviceTime(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, eqLoc())
	early := now.Add(-2 * time.Minute)
	late := now.Add(-1 * time.Minute)
	lat := t29w2Pt(31, 0, now, "mqtt")
	lat.DevTS = &early
	lng := t29w2Pt(121, 0, now, "mqtt")
	lng.DevTS = &late
	got := t29w2ClassifyLocate(t29w2Person{Code: "P"}, map[string]t29w2LocateReading{
		"lat": lat, "lng": lng, "fence": t29w2Pt(0, 0, now, "mqtt"),
	}, now, 0)
	want := early.In(eqLoc()).Format(time.RFC3339)
	if got.AsOf == nil || *got.AsOf != want {
		t.Fatalf("asOf %v want %s", got.AsOf, want)
	}
}

func TestT29W2MissingTableIsLostNot500(t *testing.T) {
	db := t29w2TestDB(t)
	if err := db.Create(&WwStaff{PlantID: 1, Code: "P01001", Name: "张三", Post: "安全", Status: "在岗"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WwConfinedPermit{PlantID: 1, Code: "YX1", Place: "储泥池", Applicant: "张三", Guardian: "李四", Status: "作业中", StartAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	c, w := t29w2Ctx("1", []uint{1})
	h.t29w2SafetyLocations(c)
	data := t29w2Decode(t, w)
	if data.LocateStat.Breach != 0 || data.LocateStat.AlarmFact != 0 || data.LocateStat.Lost != 2 || data.LocateStat.Total != 2 {
		t.Fatalf("stat %+v rows %+v", data.LocateStat, data.Locations)
	}
	for _, row := range data.Locations {
		if row.Locate != "失联" || row.Source != "missing" || row.Reason != "unread" || row.Lat != nil || row.AlarmFact || row.IsDemo {
			t.Fatalf("%+v", row)
		}
	}
}

func TestT29W2QueryMeasuredAndPlantScope(t *testing.T) {
	db := t29w2TestDB(t)
	t29w2MustIOT(t, db)
	now := time.Now()
	if err := db.Create(&[]WwStaff{
		{PlantID: 1, Code: "P01001", Name: "张三", Post: "安全", Status: "在岗"},
		{PlantID: 1, Code: "P01002", Name: "李四", Post: "工艺", Status: "休假"},
		{PlantID: 2, Code: "P02001", Name: "王五", Post: "安全", Status: "在岗"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WwConfinedPermit{PlantID: 1, Code: "YX1", Place: "储泥池", Applicant: "张三", Status: "作业中", Workers: 2, StartAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	t29w2InsertPoint(t, db, 1, 1, "ww.staff.P01001.lat", 31.25, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 2, 1, "ww.staff.P01001.lng", 121.5, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 3, 1, "ww.staff.P01001.fence", 0, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 4, 1, "ww.staff.P01001.acc", 2.5, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 5, 2, "ww.staff.P01001.lat", 32, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 6, 2, "ww.staff.P01001.lng", 120, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 7, 2, "ww.staff.P01001.fence", 1, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 8, 1, "ww.staff.P01002.lat", 31, 0, now, now, "seed")
	t29w2InsertPoint(t, db, 9, 1, "ww.staff.P01002.lng", 121, 0, now, now, "seed")
	t29w2InsertPoint(t, db, 10, 1, "ww.staff.P01002.fence", 1, 0, now, now, "seed")

	h := &H{DB: db}
	c, w := t29w2Ctx("1", []uint{1, 2})
	h.t29w2SafetyLocations(c)
	data := t29w2Decode(t, w)
	if data.LocateStat.Total != 1 || data.LocateStat.Inside != 1 || data.LocateStat.Breach != 0 || data.LocateStat.AlarmFact != 0 {
		t.Fatalf("%+v %+v", data.LocateStat, data.Locations)
	}
	row := data.Locations[0]
	if row.Name != "张三" || row.Fence != "围栏内" || row.AlarmFact || row.Zone == nil || *row.Zone != "储泥池" || row.Source != "measured" || row.IsDemo {
		t.Fatalf("%+v", row)
	}
	if row.Lat == nil || *row.Lat != 31.25 || row.Lng == nil || *row.Lng != 121.5 || row.AccuracyM == nil || *row.AccuracyM != 2.5 || row.AsOf == nil {
		t.Fatalf("%+v", row)
	}
}

func TestT29W2QueryStaleAndSeed(t *testing.T) {
	db := t29w2TestDB(t)
	t29w2MustIOT(t, db)
	now := time.Now()
	if err := db.Create(&[]WwStaff{
		{PlantID: 1, Code: "P01001", Name: "张三", Status: "在岗"},
		{PlantID: 1, Code: "P01002", Name: "李四", Status: "在岗"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	old := now.Add(-16 * time.Minute)
	t29w2InsertPoint(t, db, 1, 1, "ww.staff.P01001.lat", 31.2, 0, old, old, "mqtt")
	t29w2InsertPoint(t, db, 2, 1, "ww.staff.P01001.lng", 121.4, 0, old, old, "mqtt")
	t29w2InsertPoint(t, db, 3, 1, "ww.staff.P01001.fence", 1, 0, old, old, "mqtt")
	t29w2InsertPoint(t, db, 4, 1, "ww.staff.P01002.lat", 31.2, 0, now, now, "seed")
	t29w2InsertPoint(t, db, 5, 1, "ww.staff.P01002.lng", 121.4, 0, now, now, "seed")
	t29w2InsertPoint(t, db, 6, 1, "ww.staff.P01002.fence", 1, 0, now, now, "seed")
	payload := t29w2BuildLocations(db, 1, now)
	if payload.LocateStat.Breach != 0 || payload.LocateStat.AlarmFact != 0 || payload.LocateStat.Lost != 2 {
		t.Fatalf("%+v %+v", payload.LocateStat, payload.Locations)
	}
	reasons := map[string]string{}
	for _, row := range payload.Locations {
		if row.Lat != nil || row.AlarmFact || row.Source != "missing" || row.Locate != "失联" {
			t.Fatalf("%+v", row)
		}
		reasons[row.Name] = row.Reason
	}
	if reasons["张三"] != "stale" || reasons["李四"] != "not_mqtt" {
		t.Fatalf("reasons %+v", reasons)
	}
}

func TestT29W2PreferActivePermit(t *testing.T) {
	db := t29w2TestDB(t)
	t29w2MustIOT(t, db)
	now := time.Now()
	if err := db.Create(&[]WwStaff{
		{PlantID: 1, Code: "P01001", Name: "张三", Status: "休假"},
		{PlantID: 1, Code: "P01002", Name: "钱七", Status: "培训"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]WwConfinedPermit{
		{PlantID: 1, Code: "WAIT", Place: "入口", Applicant: "张三", Status: "待审批", StartAt: now.Add(time.Hour)},
		{PlantID: 1, Code: "WORK", Place: "储泥池", Applicant: "张三", Guardian: "外协王", Status: "作业中", StartAt: now.Add(-time.Hour)},
		{PlantID: 1, Code: "OLD", Place: "检查井", Applicant: "张三", Status: "已关闭", StartAt: now.Add(-48 * time.Hour)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	t29w2InsertPoint(t, db, 1, 1, "ww.staff.P01001.lat", 31.1, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 2, 1, "ww.staff.P01001.lng", 121.2, 0, now, now, "mqtt")
	t29w2InsertPoint(t, db, 3, 1, "ww.staff.P01001.fence", 1, 0, now, now, "mqtt")
	payload := t29w2BuildLocations(db, 1, now)
	if payload.LocateStat.Total != 2 || payload.LocateStat.Breach != 1 || payload.LocateStat.Lost != 1 || payload.LocateStat.AlarmFact != 1 {
		t.Fatalf("%+v %+v", payload.LocateStat, payload.Locations)
	}
	byName := map[string]t29w2Location{}
	for _, row := range payload.Locations {
		byName[row.Name] = row
	}
	zhang := byName["张三"]
	if zhang.PermitCode != "WORK" || zhang.Fence != "越界" || !zhang.AlarmFact || zhang.Zone != nil || zhang.StaffStatus != "休假" {
		t.Fatalf("张三 %+v", zhang)
	}
	guest := byName["外协王"]
	if guest.Code != "" || guest.Locate != "失联" || guest.Reason != "no_point" || guest.AlarmFact || guest.PermitCode != "WORK" {
		t.Fatalf("外协 %+v", guest)
	}
	if _, ok := byName["钱七"]; ok {
		t.Fatal("off-duty staff without a permit was listed")
	}
}

func TestT29W2LocationForbidden(t *testing.T) {
	db := t29w2TestDB(t)
	h := &H{DB: db}
	c, w := t29w2Ctx("9", []uint{1})
	h.t29w2SafetyLocations(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
}

func TestT29W2SafetyKeepsLegacyFields(t *testing.T) {
	db := t29w2TestDB(t)
	if err := db.Create(&WwStaff{PlantID: 1, Code: "P01001", Name: "张三", Post: "安全", Status: "在岗"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	c, w := t29w2Ctx("1", []uint{1})
	h.w2Safety(c)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(body["data"], &data); err != nil {
		t.Fatalf("%v body %s", err, w.Body.String())
	}
	for _, key := range []string{"gas", "gasStat", "permits", "hazards", "plans", "drills", "stats", "gasLimits", "gasUnits", "gasSources", "locations", "locateStat"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("missing %s in %s", key, w.Body.String())
		}
	}
	var locs []t29w2Location
	if err := json.Unmarshal(data["locations"], &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Locate != "失联" || locs[0].AlarmFact || locs[0].Source != "missing" {
		t.Fatalf("%+v", locs)
	}
	var stat t29w2LocateStat
	if err := json.Unmarshal(data["locateStat"], &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Lost != 1 || stat.Breach != 0 || stat.AlarmFact != 0 {
		t.Fatalf("%+v", stat)
	}
}
