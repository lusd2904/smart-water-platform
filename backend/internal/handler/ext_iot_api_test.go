package handler

import (
	"bytes"
	"encoding/json"
	"io"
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

const iotSecretLeak = "SECRET-HASH-SHOULD-NOT-LEAK"

func iotAPITestDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(
		&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotStatsHour{}, &IotAdapter{}, &IotBind{}, &IotShadow{},
		&BizAuditLog{}, &model.Plant{}, &DpSource{}, &DpArrival{}, &DpJob{}, &DpBackup{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func iotSeedRates(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Now().In(bizLoc)
	hour := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, bizLoc)
	old := hour.Add(-48 * time.Hour)
	if err := db.Create(&IotProduct{Key: "flow_meter", Name: "流量计", Protocol: "mqtt", Category: "drainage"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProperty{ProductKey: "flow_meter", Code: "flow", Name: "流量", Unit: "m3/h", SampleSec: 60, Kind: "analog"}).Error; err != nil {
		t.Fatal(err)
	}
	seen := now
	stale := now.Add(-time.Hour)
	devs := []IotDevice{
		{IotCode: "DEV-A", Name: "在线流量计", ProductKey: "flow_meter", PlantID: 1, SecretHash: iotSecretLeak, LastSeen: &seen, Online: true},
		{IotCode: "DEV-B", Name: "离线流量计", ProductKey: "flow_meter", PlantID: 1, SecretHash: iotSecretLeak, LastSeen: &stale, Online: true},
		{IotCode: "DEV-OTHER", Name: "他厂设备", ProductKey: "flow_meter", PlantID: 2, SecretHash: iotSecretLeak, LastSeen: &seen, Online: true},
	}
	for i := range devs {
		if err := db.Create(&devs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	stats := []IotStatsHour{
		{IotCode: "DEV-A", Hour: hour, Expected: 60, Received: 60, Valid: 54},
		{IotCode: "DEV-B", Hour: hour, Expected: 60, Received: 30, Valid: 30},
		{IotCode: "DEV-A", Hour: old, Expected: 9999, Received: 9999, Valid: 9999},
		{IotCode: "DEV-OTHER", Hour: hour, Expected: 500, Received: 500, Valid: 500},
	}
	for i := range stats {
		if err := db.Create(&stats[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 11, Name: "一厂", ShortName: "一厂", Status: "running"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 12, Name: "二厂", ShortName: "二厂", Status: "running"}).Error; err != nil {
		t.Fatal(err)
	}
	hb := now
	if err := db.Create(&IotAdapter{
		Name: "P01 MQTT", Protocol: "mqtt", PlantID: 1, ProductKey: "mqtt",
		PointCount: 4, SampleSec: 60, Status: "online", LastHeartbeatAt: &hb,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&DpSource{
		PlantID: 1, Code: "seed-src", Name: "随机种子源", Kind: "IoT", Protocol: "mqtt",
		Points: 100, Expected: 1, Received: 1, Status: "online",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&DpArrival{PlantID: 1, Day: now.Format("2006-01-02"), Kind: "IoT", Expected: 1, Received: 1}).Error; err != nil {
		t.Fatal(err)
	}
}

func iotAPIRouter(db *gorm.DB, role, orgType string, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 7, Role: role,
			Org:      model.Org{Base: model.Base{ID: 1}, Name: "测试", Type: orgType, Path: "/1/"},
			PlantIDs: plants,
		})
		c.Next()
	})
	h := &H{DB: db}
	api := r.Group("/api")
	g := api.Group("/iot")
	g.GET("/overview", h.iotOverview)
	g.GET("/products", h.iotProducts)
	g.GET("/devices", h.iotDevices)
	g.GET("/devices/:code", h.iotDeviceDetail)
	g.GET("/binds", h.iotBinds)
	g.GET("/adapters", h.iotAdapters)
	g.POST("/binds", h.iotBindCreate)
	g.PUT("/binds/:id", h.iotBindUpdate)
	g.DELETE("/binds/:id", h.iotBindDelete)
	g.PUT("/devices/:code/desired", h.iotDesiredUpdate)
	api.GET("/data/integration/overview", h.dataIntegration)
	api.GET("/data/integration/sources", h.dataSources)
	api.GET("/data/ops/overview", h.dataOpsOverview)
	return r
}

func iotDo(t *testing.T, h http.Handler, method, path, body string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func iotNoSecret(t *testing.T, raw []byte, where string) {
	t.Helper()
	if bytes.Contains(raw, []byte(iotSecretLeak)) || bytes.Contains(bytes.ToLower(raw), []byte("secrethash")) {
		t.Fatalf("%s 泄漏密钥摘要: %s", where, raw)
	}
}

func TestIotOverviewRatesScopeAndSecret(t *testing.T) {
	db := iotAPITestDB(t)
	iotSeedRates(t, db)
	r := iotAPIRouter(db, "admin", "plant", []uint{1})
	code, raw := iotDo(t, r, http.MethodGet, "/api/iot/overview", "")
	if code != 200 {
		t.Fatalf("overview %d %s", code, raw)
	}
	iotNoSecret(t, raw, "overview")
	if bytes.Contains(raw, []byte("DEV-OTHER")) {
		t.Fatalf("越权看见他厂设备: %s", raw)
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Devices     int     `json:"devices"`
			Online      int     `json:"online"`
			OnlineRate  float64 `json:"onlineRate"`
			ArrivalRate float64 `json:"arrivalRate"`
			ValidRate   float64 `json:"validRate"`
			Expected    int     `json:"expected"`
			Received    int     `json:"received"`
			Valid       int     `json:"valid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	d := body.Data
	if body.Code != 0 || d.Devices != 2 || d.Online != 1 || d.Expected != 120 || d.Received != 90 || d.Valid != 84 {
		t.Fatalf("计数不对 code=%d %+v body=%s", body.Code, d, raw)
	}
	if d.OnlineRate != 50 || d.ArrivalRate != 75 || d.ValidRate != 93.33 {
		t.Fatalf("三个率不对 online=%v arrival=%v valid=%v", d.OnlineRate, d.ArrivalRate, d.ValidRate)
	}

	_, listRaw := iotDo(t, r, http.MethodGet, "/api/iot/devices?size=100", "")
	iotNoSecret(t, listRaw, "设备列表")
	if bytes.Contains(listRaw, []byte("DEV-OTHER")) {
		t.Fatalf("设备列表越权: %s", listRaw)
	}
	_, det := iotDo(t, r, http.MethodGet, "/api/iot/devices/DEV-A", "")
	iotNoSecret(t, det, "设备详情")
	st, other := iotDo(t, r, http.MethodGet, "/api/iot/devices/DEV-OTHER", "")
	if st != http.StatusNotFound {
		t.Fatalf("他厂详情应 404，实际 %d %s", st, other)
	}
	iotNoSecret(t, other, "404")

	empty := iotAPIRouter(db, "admin", "plant", nil)
	_, eraw := iotDo(t, empty, http.MethodGet, "/api/iot/overview", "")
	var emptyBody struct {
		Data struct {
			Devices int `json:"devices"`
		} `json:"data"`
	}
	if err := json.Unmarshal(eraw, &emptyBody); err != nil {
		t.Fatal(err)
	}
	if emptyBody.Data.Devices != 0 || bytes.Contains(eraw, []byte("DEV-A")) {
		t.Fatalf("空厂站范围应看不到设备: %s", eraw)
	}
}

func TestIotBindWriteAuditsPermission(t *testing.T) {
	db := iotAPITestDB(t)
	iotSeedRates(t, db)
	if err := db.AutoMigrate(&model.MonitorPoint{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MonitorPoint{Base: model.Base{ID: 9}, PlantID: 1, Code: "MP-1"}).Error; err != nil {
		t.Fatal(err)
	}
	body := `{"iotCode":"DEV-A","propCode":"flow","target":"monitor","targetId":9,"targetCode":"MP-1","agg":"last"}`
	op := iotAPIRouter(db, "operator", "plant", []uint{1})
	st, raw := iotDo(t, op, http.MethodPost, "/api/iot/binds", body)
	if st != http.StatusForbidden {
		t.Fatalf("班组应 403，实际 %d %s", st, raw)
	}
	var logs []BizAuditLog
	if err := db.Order("id").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Status != http.StatusForbidden || logs[0].Action != "新增物联映射" {
		t.Fatalf("拒绝审计不对 %+v", logs)
	}
	adm := iotAPIRouter(db, "admin", "plant", []uint{1})
	st, raw = iotDo(t, adm, http.MethodPost, "/api/iot/binds", body)
	if st != http.StatusOK {
		t.Fatalf("管理员应 200，实际 %d %s", st, raw)
	}
	iotNoSecret(t, raw, "创建映射")
	if err := db.Order("id").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 || logs[1].Status != http.StatusOK {
		t.Fatalf("成功审计不对 %+v", logs)
	}
	var n int64
	db.Model(&IotBind{}).Count(&n)
	if n != 1 {
		t.Fatalf("映射条数 %d", n)
	}
}

func TestIotDataPlatformReadsIotTables(t *testing.T) {
	db := iotAPITestDB(t)
	iotSeedRates(t, db)
	r := iotAPIRouter(db, "plant_mgr", "plant", []uint{1})
	st, raw := iotDo(t, r, http.MethodGet, "/api/data/integration/overview", "")
	if st != http.StatusOK {
		t.Fatalf("集成总览 %d %s", st, raw)
	}
	if bytes.Contains(raw, []byte("随机种子源")) || !bytes.Contains(raw, []byte("iot_adapter")) {
		t.Fatalf("集成总览仍读种子或缺少口径: %s", raw)
	}
	var ov struct {
		Data struct {
			KPI struct {
				Sources  int     `json:"sources"`
				Expected int     `json:"expected"`
				Received int     `json:"received"`
				Rate     float64 `json:"rate"`
			} `json:"kpi"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Data.KPI.Sources != 1 || ov.Data.KPI.Expected != 120 || ov.Data.KPI.Received != 90 || ov.Data.KPI.Rate != 75 {
		t.Fatalf("集成 KPI 不对 %+v", ov.Data.KPI)
	}
	_, src := iotDo(t, r, http.MethodGet, "/api/data/integration/sources", "")
	if bytes.Contains(src, []byte("随机种子源")) || !bytes.Contains(src, []byte("P01 MQTT")) {
		t.Fatalf("接入源清单不对: %s", src)
	}
	st, ops := iotDo(t, r, http.MethodGet, "/api/data/ops/overview", "")
	if st != http.StatusOK {
		t.Fatalf("运维总览 %d %s", st, ops)
	}
	var op struct {
		Data struct {
			KPI struct {
				Devices    int     `json:"devices"`
				Online     int     `json:"online"`
				OnlineRate float64 `json:"onlineRate"`
				RunRate    float64 `json:"runRate"`
				Links      int     `json:"links"`
			} `json:"kpi"`
		} `json:"data"`
	}
	if err := json.Unmarshal(ops, &op); err != nil {
		t.Fatal(err)
	}
	k := op.Data.KPI
	if k.Devices != 2 || k.Online != 1 || k.OnlineRate != 50 || k.RunRate != 93.33 || k.Links != 1 {
		t.Fatalf("运维接入 KPI 不对 %+v", k)
	}
}

func TestIotAdapterHeartbeatFlushAndOffline(t *testing.T) {
	db := iotAPITestDB(t)
	if err := db.Create(&IotAdapter{
		Name: "P01 MQTT", Protocol: "mqtt", PlantID: 1, ProductKey: "mqtt",
		PointCount: 4, SampleSec: 60, Status: "idle",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotAdapter{
		Name: "P02 MQTT", Protocol: "mqtt", PlantID: 2, ProductKey: "mqtt",
		PointCount: 1, SampleSec: 60, Status: "idle",
	}).Error; err != nil {
		t.Fatal(err)
	}
	g := newIotIngest(db)
	recv := time.Now()
	g.handleAdapterHeartbeat("P01-MQTT", []byte(`{"ts":"2026-12-10T08:00:00+08:00","adapter":"P01 MQTT","protocol":"opcua","plant_id":0,"point_count":9,"sample_sec":30,"status":"online"}`), recv)
	g.handleAdapterHeartbeat("P02-MQTT", []byte(`{"ts":"2026-12-10T08:00:00+08:00","protocol":"mqtt","plant_id":0,"status":"online"}`), recv)
	g.flushAdapterHeartbeats()

	var row IotAdapter
	if err := db.Where("name = ?", "P01 MQTT").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.PlantID != 1 || row.Protocol != "mqtt" || row.PointCount != 4 || row.SampleSec != 60 || row.Status != "online" || row.LastHeartbeatAt == nil {
		t.Fatalf("心跳不应改厂站、协议和已有周期 %+v", row)
	}
	var alias IotAdapter
	if err := db.Where("name = ?", "P02 MQTT").First(&alias).Error; err != nil {
		t.Fatal(err)
	}
	if alias.PlantID != 2 || alias.Status != "online" || alias.LastHeartbeatAt == nil {
		t.Fatalf("空格名未按主题段匹配 %+v", alias)
	}

	g.handleAdapterHeartbeat("gw-opcua-wwtp", []byte(`{"ts":"2026-12-10T08:00:00+08:00","adapter":"gw-opcua-wwtp","protocol":"opcua","plant_id":0,"point_count":3,"sample_sec":60,"status":"online"}`), recv)
	g.flushAdapterHeartbeats()
	var created IotAdapter
	if err := db.Where("name = ?", "gw-opcua-wwtp").First(&created).Error; err != nil {
		t.Fatal(err)
	}
	if created.PlantID != 0 || created.Protocol != "opcua" || created.PointCount != 3 || created.Status != "online" {
		t.Fatalf("未按心跳新建 %+v", created)
	}

	now := time.Now()
	edge := now.Add(-180 * time.Second)
	over := now.Add(-181 * time.Second)
	if err := db.Create(&IotAdapter{Name: "edge", Protocol: "http", PlantID: 1, ProductKey: "http", SampleSec: 60, Status: "online", LastHeartbeatAt: &edge}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotAdapter{Name: "over", Protocol: "modbus", PlantID: 1, ProductKey: "modbus", SampleSec: 60, Status: "online", LastHeartbeatAt: &over}).Error; err != nil {
		t.Fatal(err)
	}
	g.checkAdapterOffline(now)
	var edgeRow, overRow IotAdapter
	db.Where("name = ?", "edge").First(&edgeRow)
	db.Where("name = ?", "over").First(&overRow)
	if edgeRow.Status != "online" {
		t.Fatalf("刚好 3 个周期应仍在线，实际 %s", edgeRow.Status)
	}
	if overRow.Status != "offline" {
		t.Fatalf("超过 3 个周期应离线，实际 %s", overRow.Status)
	}
}

func TestIotModeFieldsAcrossOverviews(t *testing.T) {
	for _, state := range []string{"false", "true"} {
		t.Run(state, func(t *testing.T) {
			t.Setenv("SW_IOT_ENABLE", state)
			db := iotAPITestDB(t)
			conn, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() })
			iotSeedRates(t, db)
			router := iotAPIRouter(db, "admin", "plant", []uint{1})
			for _, path := range []string{"/api/iot/overview", "/api/data/integration/overview", "/api/data/ops/overview"} {
				status, raw := iotDo(t, router, http.MethodGet, path, "")
				if status != http.StatusOK {
					t.Fatalf("%s 状态%d: %s", path, status, raw)
				}
				var body struct{ Data map[string]any }
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				enabled, ok := body.Data["iotEnabled"].(bool)
				if !ok || enabled != (state == "true") {
					t.Fatalf("%s 模式字段不对: %s", path, raw)
				}
				note, ok := body.Data["iotModeNote"].(string)
				want := ""
				if state != "true" {
					want = "实时物联网模拟链路未开启（轻量演示模式），当前展示静态台账与历史快照；需实时上报请启用 iot profile"
				}
				if !ok || note != want {
					t.Fatalf("%s 模式说明不对: %s", path, raw)
				}
			}
		})
	}
}
