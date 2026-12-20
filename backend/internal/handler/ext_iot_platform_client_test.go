package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestIotPlatformClientStatusUnconfiguredFallback(t *testing.T) {
	t.Setenv("SW_IOT_PLATFORM_URL", "")
	t.Setenv("SW_IOT_INTERNAL_TOKEN", "")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{}
	r.GET("/api/iot/platform/status", h.iotPlatformStatus)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/iot/platform/status", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("未配置时应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data["mode"] != "embedded-go" || env.Data["connected"] != false {
		t.Fatalf("未配置返回字段不符: %+v", env.Data)
	}
}

func TestIotPlatformClientEndpointsAndToken(t *testing.T) {
	const wantToken = "internal-secret-token"
	var gotShadowToken, gotDesiredToken, gotCmdToken, gotStatusToken string
	var gotDesiredBody map[string]any
	var gotCmdBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/status":
			gotStatusToken = r.Header.Get("X-Internal-Token")
			_ = json.NewEncoder(w).Encode(map[string]any{"mode": "rust-iot", "version": "0.1.0"})
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/devices/DEV-01/shadow":
			gotShadowToken = r.Header.Get("X-Internal-Token")
			_ = json.NewEncoder(w).Encode(map[string]any{"reported": map[string]any{"flow": 12.5}})
		case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/devices/DEV-01/desired":
			gotDesiredToken = r.Header.Get("X-Internal-Token")
			_ = json.NewDecoder(r.Body).Decode(&gotDesiredBody)
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/commands":
			gotCmdToken = r.Header.Get("X-Internal-Token")
			_ = json.NewDecoder(r.Body).Decode(&gotCmdBody)
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("SW_IOT_PLATFORM_URL", srv.URL+"/")
	t.Setenv("SW_IOT_INTERNAL_TOKEN", wantToken)
	t.Setenv("SW_ENV", "dev")
	t.Setenv("SW_DISPATCH_CMD_SIMULATE", "false")

	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{}
	r.GET("/api/iot/platform/status", h.iotPlatformStatus)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/iot/platform/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status 返回异常: %d %s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data["connected"] != true || env.Data["mode"] != "rust-iot" || gotStatusToken != wantToken {
		t.Fatalf("status 透传或鉴权头不符: data=%+v token=%q", env.Data, gotStatusToken)
	}

	shadow, err := iotPlatformGetShadow("DEV-01")
	if err != nil || gotShadowToken != wantToken || shadow["reported"] == nil {
		t.Fatalf("shadow 调用失败: shadow=%+v token=%q err=%v", shadow, gotShadowToken, err)
	}

	if err := iotPlatformPutDesired("DEV-01", map[string]any{"sampleSec": 30}); err != nil {
		t.Fatalf("desired 调用失败: %v", err)
	}
	if gotDesiredToken != wantToken || gotDesiredBody["sampleSec"] != float64(30) {
		t.Fatalf("desired 请求不符: body=%+v token=%q", gotDesiredBody, gotDesiredToken)
	}

	now := time.Now()
	cmd := dispatchCommand{
		CommandID: "dc-rust-1", OrderID: "supply:1", Source: "supply",
		PlantID: 1, TargetType: "plant", TargetID: 1, ProductKey: "pump",
		DeviceCode: "DEV-01", PointCode: "start", Action: "dispatch",
		Parameters: map[string]any{"speed": 50}, IssuedBy: "值班员", IssuedAt: &now, TimeoutSeconds: 30,
	}
	if err := dispatchCmdPublish(cmd); err != nil {
		t.Fatalf("dispatchCmdPublish 应优先走 Rust 平台: %v", err)
	}
	if gotCmdToken != wantToken || gotCmdBody["command_id"] != "dc-rust-1" || gotCmdBody["device_code"] != "DEV-01" {
		t.Fatalf("command 请求不符: body=%+v token=%q", gotCmdBody, gotCmdToken)
	}
}

func TestIotPlatformClientUnreachableDegradesGracefully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := srv.URL
	srv.Close()

	t.Setenv("SW_IOT_PLATFORM_URL", deadURL)
	t.Setenv("SW_IOT_INTERNAL_TOKEN", "tok")

	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{}
	r.GET("/api/iot/platform/status", h.iotPlatformStatus)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/iot/platform/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("平台不可达时 status 应平滑降级返回 200，实际 %d", w.Code)
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data["mode"] != "embedded-go" || env.Data["connected"] != false || env.Data["error"] == "" {
		t.Fatalf("降级响应不符合预期: %+v", env.Data)
	}

	if _, err := iotPlatformGetShadow("DEV-01"); err == nil {
		t.Fatal("不可达时 iotPlatformGetShadow 应返回错误")
	}
	if err := iotPlatformPutDesired("DEV-01", map[string]any{"sampleSec": 10}); err == nil {
		t.Fatal("不可达时 iotPlatformPutDesired 应返回错误")
	}
	if err := iotPlatformPublishCommand(dispatchCommand{CommandID: "dc-dead"}); err == nil {
		t.Fatal("不可达时 iotPlatformPublishCommand 应返回错误")
	}
}

func TestIotDeviceDetailAndDesiredSyncWithPlatform(t *testing.T) {
	db := iotAPITestDB(t)
	if err := db.AutoMigrate(&IotDevice{}, &IotProduct{}, &IotProperty{}, &IotShadow{}, &IotStatsHour{}, &IotBind{}, &model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "测试水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProduct{Key: "pump", Name: "水泵", Category: "supply", Protocol: "mqtt"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotProperty{ProductKey: "pump", Code: "flow", Name: "流量", Unit: "m3/h", RangeLo: 0, RangeHi: 100, SampleSec: 60}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "DEV-SYNC", Name: "同步水泵", ProductKey: "pump", PlantID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotShadow{IotCode: "DEV-SYNC", Reported: `{"flow":5}`, Desired: `{}`, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}

	var synced bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/internal/v1/devices/DEV-SYNC/shadow" {
			_ = json.NewEncoder(w).Encode(map[string]any{"reported": map[string]any{"flow": 99}, "secretToken": "must-scrub"})
			return
		}
		if r.Method == http.MethodPut && r.URL.Path == "/internal/v1/devices/DEV-SYNC/desired" {
			synced = true
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	t.Setenv("SW_IOT_PLATFORM_URL", srv.URL)
	t.Setenv("SW_IOT_ENABLE", "false")
	h := &H{DB: db}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "admin", PlantIDs: []uint{1}})
		c.Next()
	})
	r.GET("/api/iot/devices/:code", h.iotDeviceDetail)
	r.PUT("/api/iot/devices/:code/desired", h.iotDesiredUpdate)

	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/api/iot/devices/DEV-SYNC", nil))
	if w1.Code != http.StatusOK {
		t.Fatalf("设备详情失败: %d %s", w1.Code, w1.Body.String())
	}
	if strings.Contains(w1.Body.String(), "must-scrub") {
		t.Fatal("platformShadow 中敏感字段应被脱敏剔除")
	}
	var detail struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Data["platformShadow"] == nil || detail.Data["shadow"] == nil {
		t.Fatalf("设备详情应保留原 shadow 并合并 platformShadow: %+v", detail.Data)
	}

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPut, "/api/iot/devices/DEV-SYNC/desired", strings.NewReader(`{"sampleSec":45}`))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK || !synced {
		t.Fatalf("期望值更新并同步至平台失败: code=%d synced=%v body=%s", w2.Code, synced, w2.Body.String())
	}
}
