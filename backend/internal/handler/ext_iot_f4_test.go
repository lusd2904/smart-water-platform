package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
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

func f4DB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "f4.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func f4Router(db *gorm.DB, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", PlantIDs: plants,
			Org: model.Org{Type: "plant", Name: "测试"},
		})
		c.Next()
	})
	h := &H{DB: db}
	g := r.Group("/api/iot")
	g.GET("/ts/status", h.iotF4TSStatus)
	g.GET("/devices/:code/shadow", h.iotF4Shadow)
	g.GET("/shadows/latest", h.iotF4ShadowsLatest)
	g.GET("/alarms/linkage-stats", h.iotF4LinkageStats)
	g.GET("/alarms/:id/linkage", h.iotF4AlarmLinkage)
	return r
}

func f4Do(h http.Handler, path string) (int, []byte) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func f4Body(t *testing.T, status int, raw []byte) map[string]any {
	t.Helper()
	var body struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("json: %v %s", err, raw)
	}
	if status != http.StatusOK {
		if body.Code != status {
			t.Fatalf("code %d msg %s", body.Code, body.Msg)
		}
		return nil
	}
	if body.Code != 0 {
		t.Fatalf("code %d msg %s", body.Code, body.Msg)
	}
	return body.Data
}

func f4Count(t *testing.T, db *gorm.DB, m any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(m).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestF4Judge(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	th := f4Judge([]f4Sample{{t0.Add(time.Minute), 40}, {t0, 10}}, 30, 0, 0, "high")
	if !th.ThresholdHit || th.ThresholdActual == nil || *th.ThresholdActual != 40 {
		t.Fatalf("阈值 %+v", th)
	}
	if th.RateArmed || th.SustainArmed {
		t.Fatalf("未设的判定不应武装 %+v", th)
	}
	low := f4Judge([]f4Sample{{t0, 0.8}}, 1.5, 0, 0, "low")
	if !low.ThresholdHit {
		t.Fatal("低于阈值应命中")
	}
	if f4Judge([]f4Sample{{t0, 2}}, 1.5, 0, 0, "low").ThresholdHit {
		t.Fatal("高于下限不应命中")
	}
	rt := f4Judge([]f4Sample{{t0, 10}, {t0.Add(time.Minute), 16}}, 0, 0.5, 0, "high")
	if !rt.RateHit || rt.RateActual == nil || math.Abs(*rt.RateActual-0.6) > 0.001 {
		t.Fatalf("变化率 %+v", rt)
	}
	if rt.ThresholdHit {
		t.Fatal("未设阈值不应命中")
	}
	var sus []f4Sample
	sus = append(sus, f4Sample{t0, 5})
	for i := 1; i <= 4; i++ {
		sus = append(sus, f4Sample{t0.Add(time.Duration(i*10) * time.Minute), 12})
	}
	du := f4Judge(sus, 10, 0.9, 30, "high")
	if !du.SustainHit || du.SustainActualMin != 30 {
		t.Fatalf("持续时长 %+v", du)
	}
	if du.RateHit {
		t.Fatal("相邻相等时变化率不应命中")
	}
}

func TestF4SeedIdempotent(t *testing.T) {
	db := f4DB(t)
	h := &H{DB: db}
	if err := h.iotF4Install(); err != nil {
		t.Fatal(err)
	}
	n1 := f4Count(t, db, &IotF4AlarmRule{})
	if n1 == 0 || n1 > 300 {
		t.Fatalf("种子行数 %d", n1)
	}
	if err := h.iotF4Install(); err != nil {
		t.Fatal(err)
	}
	n2 := f4Count(t, db, &IotF4AlarmRule{})
	if n1 != n2 {
		t.Fatalf("第二次种子行数变化 %d -> %d", n1, n2)
	}
	var keys int64
	if err := db.Model(&SwMigration{}).Where("`key` = ?", iotF4MigKey).Count(&keys).Error; err != nil {
		t.Fatal(err)
	}
	if keys != 1 {
		t.Fatalf("迁移标记 %d", keys)
	}
}

func TestF4ShadowAckDiffOfflinePlant(t *testing.T) {
	db := f4DB(t)
	if err := db.AutoMigrate(&IotDevice{}, &IotShadow{}, &IotProperty{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	recent := now.Add(-time.Minute)
	old := now.Add(-2 * time.Hour)
	devs := []IotDevice{
		{IotCode: "ACKED", Name: "已回执", ProductKey: "meter", PlantID: 1, Online: true, LastSeen: &recent, SecretHash: "should-not-leak-hash"},
		{IotCode: "PEND", Name: "待回执", ProductKey: "meter", PlantID: 1, Online: true, LastSeen: &recent, SecretHash: "should-not-leak-hash"},
		{IotCode: "TIMEOUT", Name: "离线", ProductKey: "meter", PlantID: 1, Online: false, LastSeen: &old, SecretHash: "should-not-leak-hash"},
		{IotCode: "DIFF", Name: "有差异", ProductKey: "meter", PlantID: 1, Online: true, LastSeen: &recent, SecretHash: "should-not-leak-hash"},
		{IotCode: "OTHER", Name: "他厂", ProductKey: "meter", PlantID: 2, Online: true, LastSeen: &recent, SecretHash: "should-not-leak-hash"},
	}
	for i := range devs {
		if err := db.Create(&devs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	shadows := []IotShadow{
		{IotCode: "ACKED", Reported: `{"ts":1765330800000,"cfgVersion":2,"props":{"level":1.1,"password":"should-not-leak"}}`, Desired: `{"sampleSec":60}`, Version: 2, UpdatedAt: now},
		{IotCode: "PEND", Reported: `{"props":{"level":1}}`, Desired: `{"sampleSec":60}`, Version: 3, UpdatedAt: now},
		{IotCode: "TIMEOUT", Reported: `{"props":{"level":3.25}}`, Desired: `{"sampleSec":60}`, Version: 3, UpdatedAt: old},
		{IotCode: "DIFF", Reported: `{"props":{"sampleSec":60,"level":2}}`, Desired: `{"sampleSec":30,"alarmLimit":{"level":1}}`, Version: 1, UpdatedAt: now},
		{IotCode: "OTHER", Reported: `{"props":{"level":99991.5}}`, Desired: `{}`, Version: 1, UpdatedAt: now},
	}
	for i := range shadows {
		if err := db.Create(&shadows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := f4Router(db, []uint{1})
	check := func(code string) map[string]any {
		t.Helper()
		st, raw := f4Do(r, "/api/iot/devices/"+code+"/shadow")
		if st != http.StatusOK {
			t.Fatalf("%s status %d %s", code, st, raw)
		}
		if strings.Contains(string(raw), "should-not-leak") {
			t.Fatalf("%s 响应泄漏了敏感字段", code)
		}
		return f4Body(t, http.StatusOK, raw)
	}
	acked := check("ACKED")
	if acked["ack"] != "acked" || acked["ackText"] != "已回执" {
		t.Fatalf("acked %+v", acked["ack"])
	}
	if acked["caliber"] != iotF4Caliber {
		t.Fatal("缺少口径")
	}
	pend := check("PEND")
	if pend["ack"] != "pending" || pend["ackText"] != "待回执" {
		t.Fatalf("pending %+v", pend["ack"])
	}
	off := check("TIMEOUT")
	if off["ack"] != "timeout" || off["ackText"] != "回执超时" {
		t.Fatalf("timeout %+v", off["ack"])
	}
	if off["online"] != false {
		t.Fatal("离线设备应返回 online=false")
	}
	if !f4RowHas(t, off["rows"], "level", 3.25) {
		t.Fatalf("离线仍应返回最后值 %+v", off["rows"])
	}
	diff := check("DIFF")
	if !f4RowDiff(t, diff["rows"], "sampleSec") || !f4RowDiff(t, diff["rows"], "level") {
		t.Fatalf("差异未标出 %+v", diff["rows"])
	}
	st, raw := f4Do(r, "/api/iot/devices/OTHER/shadow")
	if st != http.StatusNotFound {
		t.Fatalf("他厂设备应 404，实际 %d %s", st, raw)
	}
	if strings.Contains(string(raw), "99991.5") {
		t.Fatal("越权响应带出了他厂数值")
	}
	st, raw = f4Do(r, "/api/iot/shadows/latest?codes=ACKED,OTHER,TIMEOUT,NOPE")
	data := f4Body(t, http.StatusOK, raw)
	list, _ := data["list"].([]any)
	if len(list) != 2 {
		t.Fatalf("批量应只返回本厂 2 台，实际 %d", len(list))
	}
	seen := map[string]bool{}
	for _, it := range list {
		m := it.(map[string]any)
		seen[m["iotCode"].(string)] = true
		if m["iotCode"] == "TIMEOUT" {
			if m["online"] != false {
				t.Fatal("批量里的离线状态不对")
			}
			vals := m["values"].(map[string]any)
			if vals["level"] != 3.25 {
				t.Fatalf("批量最后值 %v", vals["level"])
			}
		}
	}
	if seen["OTHER"] || !seen["ACKED"] || !seen["TIMEOUT"] {
		t.Fatalf("批量过滤失败 %v", seen)
	}
	codes, trunc := f4SplitCodes(f4ManyCodes(201), 200)
	if !trunc || len(codes) != 200 {
		t.Fatalf("截断 %v %d", trunc, len(codes))
	}
}

func f4ManyCodes(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "D%d", i)
	}
	return b.String()
}

func f4Rows(t *testing.T, raw any) []any {
	t.Helper()
	rows, ok := raw.([]any)
	if !ok {
		t.Fatalf("rows 类型 %T", raw)
	}
	return rows
}

func f4RowHas(t *testing.T, raw any, key string, val float64) bool {
	t.Helper()
	for _, it := range f4Rows(t, raw) {
		m := it.(map[string]any)
		if m["key"] != key {
			continue
		}
		n, ok := m["reported"].(float64)
		return ok && n == val
	}
	return false
}

func f4RowDiff(t *testing.T, raw any, key string) bool {
	t.Helper()
	for _, it := range f4Rows(t, raw) {
		m := it.(map[string]any)
		if m["key"] == key {
			return m["diff"] == true
		}
	}
	return false
}

func TestF4LinkageNoVideoNoWritePlant(t *testing.T) {
	db := f4DB(t)
	h := &H{DB: db}
	if err := db.AutoMigrate(&model.Alarm{}, &model.WorkOrder{}, &model.MetricPoint{}, &IotDevice{}, &IotProduct{}); err != nil {
		t.Fatal(err)
	}
	if err := h.iotF4Install(); err != nil {
		t.Fatal(err)
	}
	var rule IotF4AlarmRule
	if err := db.Where("code = ?", "cod_out").First(&rule).Error; err != nil {
		t.Fatal(err)
	}
	a := model.Alarm{PlantID: 1, Level: 2, Category: "水质", Source: "rule", Title: "出水COD超标", Content: "出水COD升高", Status: "open",
		Evidence: `[{"type":"metric","ref":"cod_out","desc":"出水COD"}]`}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	other := model.Alarm{PlantID: 2, Level: 2, Category: "水质", Title: "出水COD超标", Status: "open"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MetricPoint{PlantID: 1, Code: "cod_out", TS: time.Now().Add(-time.Minute), Value: rule.Threshold + 5}).Error; err != nil {
		t.Fatal(err)
	}
	rulesN := f4Count(t, db, &IotF4AlarmRule{})
	alarmN := f4Count(t, db, &model.Alarm{})
	woN := f4Count(t, db, &model.WorkOrder{})
	r := f4Router(db, []uint{1})
	st, raw := f4Do(r, fmt.Sprintf("/api/iot/alarms/%d/linkage", a.ID))
	data := f4Body(t, http.StatusOK, raw)
	if data["caliber"] != iotF4Caliber || data["matched"] != true {
		t.Fatalf("matched %+v", data["matched"])
	}
	basis := data["basis"].(map[string]any)
	th := basis["threshold"].(map[string]any)
	if th["hit"] != true {
		t.Fatalf("阈值应命中 %+v", th)
	}
	if basis["seriesFrom"] != "metric_points" {
		t.Fatalf("曲线来源 %v", basis["seriesFrom"])
	}
	video := data["video"].(map[string]any)
	if video["available"] != false || video["text"] != "无可用视频通道" || video["iotCode"] != "" || video["name"] != "" {
		t.Fatalf("无视频通道却编了值 %+v", video)
	}
	draft := data["draft"].(map[string]any)
	if draft["type"] != "工艺调整" || draft["team"] == "" || !strings.Contains(fmt.Sprint(draft["title"]), "出水COD") {
		t.Fatalf("草稿 %+v", draft)
	}
	if f4Count(t, db, &IotF4AlarmRule{}) != rulesN || f4Count(t, db, &model.Alarm{}) != alarmN || f4Count(t, db, &model.WorkOrder{}) != woN {
		t.Fatal("联动接口写了库")
	}
	if err := db.Create(&IotProduct{Key: "video_status", Name: "视频通道", Protocol: "gb28181", Category: "video"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&IotDevice{IotCode: "CAM-1", Name: "厂区摄像机", ProductKey: "video_status", PlantID: 1, TargetType: "camera", Online: true}).Error; err != nil {
		t.Fatal(err)
	}
	_, raw = f4Do(r, fmt.Sprintf("/api/iot/alarms/%d/linkage", a.ID))
	data = f4Body(t, http.StatusOK, raw)
	video = data["video"].(map[string]any)
	if video["available"] != true || video["iotCode"] != "CAM-1" || video["name"] != "厂区摄像机" {
		t.Fatalf("应返回同厂摄像机 %+v", video)
	}
	if f4Count(t, db, &model.WorkOrder{}) != woN {
		t.Fatal("第二次调用写了工单")
	}
	st, raw = f4Do(r, fmt.Sprintf("/api/iot/alarms/%d/linkage", other.ID))
	if st != http.StatusNotFound {
		t.Fatalf("他厂告警应 404，实际 %d %s", st, raw)
	}
}

func TestF4LinkageStatsPlant(t *testing.T) {
	db := f4DB(t)
	h := &H{DB: db}
	if err := db.AutoMigrate(&model.Alarm{}, &model.WorkOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := h.iotF4Install(); err != nil {
		t.Fatal(err)
	}
	recent := model.Alarm{PlantID: 1, Level: 2, Category: "水质", Title: "出水COD超标", Status: "open"}
	if err := db.Create(&recent).Error; err != nil {
		t.Fatal(err)
	}
	old := model.Alarm{PlantID: 1, Level: 2, Category: "水质", Title: "出水COD超标", Status: "closed"}
	old.CreatedAt = time.Now().Add(-8 * 24 * time.Hour)
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	other := model.Alarm{PlantID: 2, Level: 1, Category: "水质", Title: "出水COD超标", Status: "open"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "WO-F4-1", PlantID: 1, AlarmID: recent.ID, Type: "工艺调整", Title: "已有单", Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	data := f4Body(t, http.StatusOK, mustOK(t, f4Router(db, []uint{1}), "/api/iot/alarms/linkage-stats"))
	if data["alarmTotal"] != float64(1) || data["matched"] != float64(1) {
		t.Fatalf("统计范围不对 %+v %+v", data["alarmTotal"], data["matched"])
	}
	if data["workOrderRate"] != float64(1) || data["videoRate"] != float64(0) {
		t.Fatalf("比例不对 video %v wo %v", data["videoRate"], data["workOrderRate"])
	}
	by, _ := data["byRule"].([]any)
	if len(by) != 1 || by[0].(map[string]any)["code"] != "cod_out" {
		t.Fatalf("规则维度 %+v", by)
	}
}

func TestF4TSStatusMySQLLag(t *testing.T) {
	db := f4DB(t)
	if err := db.AutoMigrate(&model.MonitorPoint{}, &model.MonitorReading{}); err != nil {
		t.Fatal(err)
	}
	p1 := model.MonitorPoint{PlantID: 1, Code: "lvl-1", Name: "液位", Kind: "level"}
	p2 := model.MonitorPoint{PlantID: 2, Code: "lvl-2", Name: "他厂", Kind: "level"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Minute)
	if err := db.Create(&model.MonitorReading{PointID: p1.ID, TS: old, Value: 1.2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MonitorReading{PointID: p2.ID, TS: time.Now(), Value: 9}).Error; err != nil {
		t.Fatal(err)
	}
	data := f4Body(t, http.StatusOK, mustOK(t, f4Router(db, []uint{1}), "/api/iot/ts/status"))
	if data["backend"] != "mysql" || data["fallback"] != false {
		t.Fatalf("后端 %+v %+v", data["backend"], data["fallback"])
	}
	note := fmt.Sprint(data["note"])
	if !strings.Contains(note, "MySQL") || !strings.Contains(note, "写入") {
		t.Fatalf("时序说明应讲后端和写入: %s", note)
	}
	if strings.Contains(note, "影子") || strings.Contains(note, "告警联动") || strings.Contains(note, "演示口径") {
		t.Fatalf("时序说明不应再讲影子、联动或演示口径: %s", note)
	}
	if data["caliber"] != iotF4Caliber {
		t.Fatalf("口径字段 %v", data["caliber"])
	}
	if !strings.Contains(fmt.Sprint(data["writeLagCaliber"]), "monitor_readings") {
		t.Fatalf("口径 %v", data["writeLagCaliber"])
	}
	lag, ok := data["writeLagSec"].(float64)
	if !ok || lag < 540 || lag > 700 {
		t.Fatalf("写入延迟应接近 10 分钟，实际 %v", data["writeLagSec"])
	}
	ret, _ := data["retention"].([]any)
	if len(ret) < 3 {
		t.Fatalf("保留策略 %v", data["retention"])
	}
}

func TestF4TsStatusNote(t *testing.T) {
	mysql := f4TsStatusNote("mysql", "mysql", false, "")
	if !strings.Contains(mysql, "MySQL") || !strings.Contains(mysql, "没有连接 TDengine") || !strings.Contains(mysql, "写入与查询") {
		t.Fatalf("MySQL 说明 %s", mysql)
	}
	if strings.Contains(mysql, "影子") || strings.Contains(mysql, "演示口径") {
		t.Fatalf("不应夹带影子或演示口径 %s", mysql)
	}
	fb := f4TsStatusNote("mysql", "tdengine", true, "TDengine 连不上，已回退 SQLStore")
	if !strings.Contains(fb, "没有连通") || !strings.Contains(fb, "已回退到 MySQL") || !strings.Contains(fb, "TDengine 连不上") {
		t.Fatalf("回退说明 %s", fb)
	}
	td := f4TsStatusNote("tdengine", "tdengine", false, "")
	if !strings.Contains(td, "TDengine，已连通") || !strings.Contains(td, "REST 写入耗时") {
		t.Fatalf("连通说明 %s", td)
	}
}

func mustOK(t *testing.T, h http.Handler, path string) []byte {
	t.Helper()
	st, raw := f4Do(h, path)
	if st != http.StatusOK {
		t.Fatalf("%s %d %s", path, st, raw)
	}
	return raw
}
