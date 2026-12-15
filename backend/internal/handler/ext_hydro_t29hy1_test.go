package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29hy1DB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &HydStation{}, &HydReservoir{}, &HydLevee{}, &HydGate{}, &HydResource{}, &HydFloodResponse{}, &HydFloodLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Role{Code: "admin", Name: "管理员", Perms: "*"}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func t29hy1CreateLatest(t *testing.T, db *gorm.DB) {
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

func t29hy1PutLatest(t *testing.T, db *gorm.DB, pointID, plantID uint, code string, value any, q int, at time.Time, source string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pointID, plantID, code, value, q, at, at, source).Error; err != nil {
		t.Fatal(err)
	}
}

func t29hy1Scope(db *gorm.DB, org model.Org, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/",
			Org: org, PlantIDs: plants,
		})
		c.Next()
	})
	h := &H{DB: db}
	r.GET("/rain/overview", h.hydRainOverview)
	r.GET("/flood/overview", h.hydFloodOverview)
	r.POST("/flood/responses", h.hydFloodLaunch)
	return r
}

func t29hy1Call(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &payload)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s 非 JSON: %v (%s)", path, err, w.Body.String())
	}
	return w.Code, out
}

func t29hy1At(t time.Time) *time.Time { return &t }

func TestT29HY1AcceptLatest(t *testing.T) {
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	value := 12.5
	okRow := t29hy1LatestRow{PlantID: 1, PointCode: "ST", Value: &value, Q: 0, RecvTS: t29hy1At(now.Add(-time.Minute)), Source: "mqtt"}
	hit, ok := t29hy1Accept(okRow, now)
	if !ok || hit.Value != 12.5 {
		t.Fatalf("合格实测应采纳，得到 %+v %v", hit, ok)
	}
	dev := now.Add(-2 * time.Minute)
	okRow.DevTS = &dev
	hit, ok = t29hy1Accept(okRow, now)
	if !ok || !hit.At.Equal(dev.UTC()) {
		t.Fatalf("asOf 应优先用 dev_ts，得到 %v", hit.At)
	}
	edge := okRow
	edge.DevTS = nil
	edge.RecvTS = t29hy1At(now.Add(-t29hy1FreshLimit))
	if _, ok := t29hy1Accept(edge, now); !ok {
		t.Fatal("恰好 15 分钟仍算新鲜")
	}
	stale := edge
	stale.RecvTS = t29hy1At(now.Add(-t29hy1FreshLimit - time.Second))
	if _, ok := t29hy1Accept(stale, now); ok {
		t.Fatal("超过 15 分钟应缺测")
	}
	badQ := okRow
	badQ.Q = 2
	if _, ok := t29hy1Accept(badQ, now); ok {
		t.Fatal("质量问题不能当实测")
	}
	for _, source := range []string{"seed", "simulated", "demo_feed", ""} {
		row := okRow
		row.Source = source
		if _, ok := t29hy1Accept(row, now); ok {
			t.Fatalf("来源 %s 不能当实测", source)
		}
	}
	empty := okRow
	empty.Value = nil
	if _, ok := t29hy1Accept(empty, now); ok {
		t.Fatal("空值应缺测")
	}
}

func TestT29HY1LoadLatestMissingOrBroken(t *testing.T) {
	db := t29hy1DB(t)
	now := time.Now()
	if got := t29hy1LoadLatest(db, []uint{1}, []string{"ST"}, now); len(got) != 0 {
		t.Fatalf("表不存在时应按缺测返回空结果，得到 %v", got)
	}
	if err := db.Exec(`CREATE TABLE iot_point_latest (point_id INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	if got := t29hy1LoadLatest(db, []uint{1}, []string{"ST"}, now); len(got) != 0 {
		t.Fatalf("查询失败时应按缺测返回空结果，得到 %v", got)
	}
}

func TestT29HY1RainOverviewMissingAndMeasured(t *testing.T) {
	db := t29hy1DB(t)
	orgs := []model.Org{
		{Code: "G", Name: "集团", Type: "group", Path: "/1/"},
		{Code: "R", Name: "甲区", Type: "region", Path: "/1/2/"},
		{Code: "P", Name: "甲厂", Type: "plant", Path: "/1/2/5/"},
		{Code: "Q", Name: "乙厂", Type: "plant", Path: "/1/2/6/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{{OrgID: orgs[2].ID, Name: "甲厂"}, {OrgID: orgs[3].ID, Name: "乙厂"}}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	ref := SupOrgRef{PlantID: plants[0].ID, OrgPath: orgs[2].Path}
	stations := []HydStation{
		{SupOrgRef: ref, Code: "ST-H1", Name: "时雨", Kind: "雨量站", Factor: 1.4},
		{SupOrgRef: ref, Code: "ST-H24", Name: "日雨", Kind: "雨量站", Factor: 1.4},
		{SupOrgRef: ref, Code: "ST-SEED", Name: "种子雨", Kind: "雨量站", Factor: 1.4},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: orgs[3].Path}, Code: "ST-OTHER", Name: "乙站", Kind: "雨量站", Factor: 1.4},
	}
	if err := db.Create(&stations).Error; err != nil {
		t.Fatal(err)
	}
	r := t29hy1Scope(db, orgs[1], []uint{plants[0].ID})
	status, out := t29hy1Call(t, r, http.MethodGet, "/rain/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("缺测总览 HTTP %d: %v", status, out)
	}
	data := out["data"].(map[string]any)
	if data["source"] != t29hy1SourceMissing || data["quality"] != hydQualityMissing || data["demo"] != false || data["isDemo"] != false || data["asOf"] != nil {
		t.Fatalf("没有实测时总览应缺测: %+v", data)
	}
	kpi := data["kpi"].(map[string]any)
	if kpi["avg24"] != nil || kpi["max24"] != nil || kpi["avgF24"] != nil || kpi["maxF24"] != nil || kpi["alarms"].(float64) != 0 {
		t.Fatalf("公式雨量不应回填 KPI: %+v", kpi)
	}
	if len(data["alarms"].([]any)) != 0 {
		t.Fatal("缺测不能生成暴雨告警")
	}
	for _, row := range data["stations"].([]any) {
		item := row.(map[string]any)
		if item["h1"] != nil || item["h24"] != nil || item["f24"] != nil || item["source"] != t29hy1SourceMissing {
			t.Fatalf("测站雨量应缺测: %+v", item)
		}
	}
	for _, point := range data["trend"].([]any) {
		item := point.(map[string]any)
		if item["rain"] != nil || item["source"] != t29hy1SourceMissing {
			t.Fatalf("过程线不能用雨量函数: %+v", item)
		}
	}

	t29hy1CreateLatest(t, db)
	now := time.Now()
	t29hy1PutLatest(t, db, 1, plants[0].ID, "ST-H1", 3.2, 0, now, "mqtt")
	t29hy1PutLatest(t, db, 2, plants[0].ID, "ST-H24:h24", 60, 0, now, "mqtt")
	t29hy1PutLatest(t, db, 3, plants[0].ID, "ST-SEED:h24", 90, 0, now, "seed")
	t29hy1PutLatest(t, db, 4, plants[0].ID, "ST-H24:h24-badq", 80, 3, now, "mqtt")
	t29hy1PutLatest(t, db, 5, plants[1].ID, "ST-OTHER:h24", 100, 0, now, "mqtt")
	t29hy1PutLatest(t, db, 6, plants[0].ID, "ST-H1:h24", 70, 0, now.Add(-20*time.Minute), "mqtt")
	status, out = t29hy1Call(t, r, http.MethodGet, "/rain/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("实测总览 HTTP %d: %v", status, out)
	}
	data = out["data"].(map[string]any)
	if data["source"] != hydSourceMeasured || data["demo"] != false || data["isDemo"] != false || data["asOf"] == nil {
		t.Fatalf("有 24h 实测时总览应标明实测: %+v", data)
	}
	kpi = data["kpi"].(map[string]any)
	if kpi["avg24"].(float64) != 60 || kpi["max24"].(float64) != 60 || kpi["maxName"] != "日雨" || kpi["alarms"].(float64) != 1 {
		t.Fatalf("考核只应统计合格实测: %+v", kpi)
	}
	if kpi["avgF24"] != nil || kpi["maxF24"] != nil {
		t.Fatal("预报不能用函数外推")
	}
	alarms := data["alarms"].([]any)
	if len(alarms) != 1 || alarms[0].(map[string]any)["level"] != "red" || alarms[0].(map[string]any)["demo"] != false {
		t.Fatalf("只应有一条实测暴雨告警: %+v", alarms)
	}
	seen := map[string]map[string]any{}
	for _, row := range data["stations"].([]any) {
		item := row.(map[string]any)
		seen[item["code"].(string)] = item
		if item["code"] == "ST-OTHER" {
			t.Fatal("未授权厂站不应出现")
		}
	}
	if seen["ST-H1"]["h1"].(float64) != 3.2 || seen["ST-H1"]["h24"] != nil || seen["ST-H1"]["source"] != hydSourceMeasured {
		t.Fatalf("小时实测不能被写成 24h 或被过期值覆盖: %+v", seen["ST-H1"])
	}
	if seen["ST-H24"]["h24"].(float64) != 60 || seen["ST-H24"]["f24"] != nil {
		t.Fatalf("24h 实测: %+v", seen["ST-H24"])
	}
	if seen["ST-SEED"]["h24"] != nil || seen["ST-SEED"]["source"] != t29hy1SourceMissing || seen["ST-SEED"]["demo"] != false {
		t.Fatalf("种子雨量应缺测: %+v", seen["ST-SEED"])
	}
}

func TestT29HY1FloodSimulatedLevelDoesNotConfirm(t *testing.T) {
	db := t29hy1DB(t)
	orgs := []model.Org{
		{Code: "G", Name: "集团", Type: "group", Path: "/1/"},
		{Code: "R", Name: "甲区", Type: "region", Path: "/1/2/"},
		{Code: "P", Name: "甲厂", Type: "plant", Path: "/1/2/5/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plant := model.Plant{OrgID: orgs[2].ID, Name: "甲厂"}
	if err := db.Create(&plant).Error; err != nil {
		t.Fatal(err)
	}
	ref := SupOrgRef{PlantID: plant.ID, OrgPath: orgs[2].Path}
	station := HydStation{SupOrgRef: ref, Code: "ST", Name: "甲站", Kind: "水文站", Factor: 1}
	if err := db.Create(&station).Error; err != nil {
		t.Fatal(err)
	}
	reservoir := HydReservoir{SupOrgRef: ref, Code: "RSV", Name: "甲库", Scale: "小(1)型", StationID: station.ID,
		BaseLv: 30, FloodLimit: 1, Normal: 40, Dead: 5, Design: 50, Capacity: 100, Area: 8, Rise: 0.2}
	if err := db.Create(&reservoir).Error; err != nil {
		t.Fatal(err)
	}
	r := t29hy1Scope(db, orgs[1], []uint{plant.ID})
	status, out := t29hy1Call(t, r, http.MethodGet, "/flood/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("总览 HTTP %d: %v", status, out)
	}
	data := out["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	suggest := data["suggest"].(map[string]any)
	view := data["view"].(map[string]any)
	if kpi["overLimit"] != nil || kpi["h24Max"] != nil || kpi["f24Max"] != nil {
		t.Fatalf("模拟水位和公式雨量不能进入考核: %+v", kpi)
	}
	if len(data["hot"].([]any)) != 0 {
		t.Fatalf("模拟超汛限不能成为告警: %+v", data["hot"])
	}
	if suggest["level"].(float64) != 0 || suggest["source"] != t29hy1SourceMissing || suggest["demo"] != false {
		t.Fatalf("没有实测时不应给出响应级别: %+v", suggest)
	}
	reasons := ""
	for _, item := range suggest["reasons"].([]any) {
		reasons += item.(string)
	}
	if !strings.Contains(reasons, "模拟水位不能单独确认应急响应") {
		t.Fatalf("研判依据: %s", reasons)
	}
	if view["canLaunch"] != false || view["simulatedLevelConfirms"] != false {
		t.Fatalf("模拟水位不能确认启动: %+v", view)
	}
	status, out = t29hy1Call(t, r, http.MethodPost, "/flood/responses", map[string]any{"level": 4, "reason": "按模拟水位启动"})
	if status != http.StatusConflict || !strings.Contains(out["msg"].(string), "不能确认") {
		t.Fatalf("真实启动应被拒绝，HTTP %d: %v", status, out)
	}
	status, out = t29hy1Call(t, r, http.MethodPost, "/flood/responses", map[string]any{"level": 4, "exercise": true, "reason": "演练"})
	if status != http.StatusOK {
		t.Fatalf("演练 HTTP %d: %v", status, out)
	}
	drill := out["data"].(map[string]any)
	if drill["exercise"] != true || drill["persisted"] != false {
		t.Fatalf("演练不应落库: %+v", drill)
	}

	t29hy1CreateLatest(t, db)
	t29hy1PutLatest(t, db, 1, plant.ID, "RSV:level", 40, 0, time.Now(), "mqtt")
	status, out = t29hy1Call(t, r, http.MethodGet, "/flood/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("实测水位总览 HTTP %d: %v", status, out)
	}
	data = out["data"].(map[string]any)
	kpi = data["kpi"].(map[string]any)
	suggest = data["suggest"].(map[string]any)
	view = data["view"].(map[string]any)
	if kpi["overLimit"].(float64) != 1 || len(data["hot"].([]any)) != 1 {
		t.Fatalf("合格实测超汛限应计入: kpi=%+v hot=%v", kpi, data["hot"])
	}
	if data["hot"].([]any)[0].(map[string]any)["demo"] != false || data["hot"].([]any)[0].(map[string]any)["source"] != hydSourceMeasured {
		t.Fatal(data["hot"])
	}
	if suggest["level"].(float64) == 0 || suggest["demo"] != false {
		t.Fatalf("实测超限可以形成建议，但不是演示数: %+v", suggest)
	}
	if view["canLaunch"] != false || view["simulatedLevelConfirms"] != false {
		t.Fatalf("建议不能单独落成应急响应: %+v", view)
	}
	if t29hy1CanConfirmEmergency(false) {
		t.Fatal("没有实测水位不能确认")
	}
	if t29hy1CanConfirmEmergency(true) != hydEmergencyHasMeasuredTrigger() {
		t.Fatal("有实测水位时确认必须与既有闸门一致")
	}
}

func TestT29HY1RadarDoesNotExtrapolate(t *testing.T) {
	st := HydStation{Code: "R1", Name: "甲站", Factor: 2}
	st.ID = 9
	out := hydF1Meteo([]HydStation{st}, time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local))
	if out["source"] != t29hy1SourceMissing || out["quality"] != hydQualityMissing || out["demo"] != false || out["isDemo"] != false || out["asOf"] != nil {
		t.Fatalf("雷达来源: %+v", out)
	}
	if out["coverPct"] != nil || out["maxHourMm"] != nil || out["maxStation"] != nil || out["direction"] != nil {
		t.Fatalf("外推字段应为空: %+v", out)
	}
	radar, _ := out["radar"].(string)
	if !strings.Contains(radar, "缺测") || strings.Contains(radar, "回波覆盖") || strings.Contains(radar, "雨强") {
		t.Fatalf("雷达文案: %s", radar)
	}
	if !strings.Contains(hydF1RadarRule, "缺测") || strings.Contains(hydF1RadarRule, "算术平均") {
		t.Fatal(hydF1RadarRule)
	}
	forecast, ok := out["forecast"].([]gin.H)
	if !ok || len(forecast) != 4 {
		t.Fatalf("预报档: %#v", out["forecast"])
	}
	for _, row := range forecast {
		if row["mm"] != nil || row["source"] != t29hy1SourceMissing || row["demo"] != false || row["quality"] != hydQualityMissing {
			t.Fatalf("预报应缺测: %+v", row)
		}
	}
}
