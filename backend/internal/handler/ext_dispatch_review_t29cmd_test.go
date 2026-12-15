package handler

import (
	"encoding/json"
	"errors"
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

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type t29cmdTestMQTTClient struct {
	mqtt.Client
	connected bool
}

func (c *t29cmdTestMQTTClient) IsConnected() bool { return c.connected }

func t29cmdTestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "command.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}, &model.Role{}, &model.Org{}, &BizRolePerm{}, &SupDispatchOrder{}, &DrDispatchOrder{}, &BizAuditLog{}, &t29cmdDispatchReviewEvent{}, &t29cmdReviewRecord{}, &model.MetricPoint{}, &model.MonitorPoint{}, &model.MonitorReading{}, &DrWaterlogPoint{}, &DrWaterlogReading{}, &IotDevice{}, &IotProperty{}, &IotBind{}, &model.PumpStation{}); err != nil {
		t.Fatal(err)
	}
	dispatchCmdState.Lock()
	oldCmd, oldOrder, oldClient := dispatchCmdState.commands, dispatchCmdState.byOrder, dispatchCmdState.client
	oldReady := dispatchCmdState.t29cmdReady
	dispatchCmdState.commands = map[string]dispatchCommand{}
	dispatchCmdState.byOrder = map[string]string{}
	dispatchCmdState.client = nil
	dispatchCmdState.t29cmdReady = false
	dispatchCmdState.Unlock()
	t.Cleanup(func() {
		dispatchCmdState.Lock()
		dispatchCmdState.commands = oldCmd
		dispatchCmdState.byOrder = oldOrder
		dispatchCmdState.client = oldClient
		dispatchCmdState.t29cmdReady = oldReady
		dispatchCmdState.Unlock()
	})
	t.Setenv("SW_DISPATCH_CMD_ENABLE", "false")
	t.Setenv("SW_DISPATCH_CMD_SIMULATE", "false")
	return &H{DB: db}
}
func t29cmdTestContext(method, url, body, source string, id uint, ids []uint, permissions ...string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, url, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "source", Value: source}, {Key: "id", Value: fmt.Sprint(id)}}
	sc := &mw.Scope{UserID: 7, PlantIDs: ids, Role: "operator"}
	c.Set("sw.scope", sc)
	btns := map[string]bool{}
	for _, p := range permissions {
		btns[p] = true
	}
	c.Set(bizCtxKey, &bizCtx{sc: sc, User: model.User{Base: model.Base{ID: 7}, Name: "值班员"}, btns: btns, menus: map[string]bool{"order": true}})
	return c, w
}
func t29cmdTestOrder(t *testing.T, h *H, source, status string, id, plant uint, at time.Time) {
	t.Helper()
	var err error
	if source == "supply" {
		err = h.DB.Create(&SupDispatchOrder{Base: model.Base{ID: id, CreatedAt: at}, SupOrgRef: SupOrgRef{PlantID: plant}, Code: fmt.Sprintf("S-%d", id), TargetType: "plant", TargetID: plant, TargetName: "水厂", Status: status, Command: "降低进水 10%"}).Error
	} else {
		err = h.DB.Create(&DrDispatchOrder{Base: model.Base{ID: id, CreatedAt: at}, PlantID: plant, Code: fmt.Sprintf("D-%d", id), TargetType: "plant", TargetID: plant, TargetName: "水厂", Status: status, Command: "降低进水 10%"}).Error
	}
	if err != nil {
		t.Fatal(err)
	}
}
func t29cmdTestStatus(t *testing.T, h *H, source string, id uint) string {
	t.Helper()
	o, err := dispatchCmdLoadOrder(h, source, fmt.Sprint(id), []uint{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	return o.Status
}
func t29cmdTestCommand(source string, id uint, at time.Time) dispatchCommand {
	deadline := at.Add(time.Hour)
	return dispatchCommand{CommandID: fmt.Sprintf("dc-%s-%d", source, id), OrderID: fmt.Sprintf("%s:%d", source, id), Source: source, PlantID: 1, TargetType: "plant", TargetID: 1, ProductKey: "plant", DeviceCode: "device-1", PointCode: "start", Status: "issued", IssuedAt: &at, UpdatedAt: at, DeadlineAt: &deadline, IssuedBy: "值班员", Remark: "先确认现场安全", actor: dispatchCmdActor{UserID: 7, Name: "值班员"}}
}
func t29cmdTestForget() {
	dispatchCmdState.Lock()
	dispatchCmdState.commands = map[string]dispatchCommand{}
	dispatchCmdState.byOrder = map[string]string{}
	dispatchCmdState.Unlock()
}
func t29cmdTestData(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	var envelope struct{ Data json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
}
func t29cmdTestValue(t *testing.T, n t29cmdReviewNumber, want float64, source string) {
	t.Helper()
	if n.Value == nil || math.Abs(*n.Value-want) > 1e-8 || n.Source != source || n.AsOf == nil {
		t.Fatalf("number=%+v want=%v/%s", n, want, source)
	}
}

func TestT29cmdChannelAndIssuePermission(t *testing.T) {
	h := t29cmdTestDB(t)
	t29cmdTestOrder(t, h, "drainage", "draft", 1, 1, time.Now())
	if available, sim := t29cmdChannelStatus(); available || sim {
		t.Fatal("disabled channel became available")
	}
	for _, tc := range []struct {
		permission string
		code       int
	}{{"order.dispatch.edit", 403}, {"order.dispatch.exec", 503}} {
		c, w := t29cmdTestContext("POST", "/", "{\"pointCode\":\"start\"}", "drainage", 1, []uint{1}, tc.permission)
		h.dispatchCmdIssue(c)
		if w.Code != tc.code {
			t.Fatalf("issue permission=%s got=%d", tc.permission, w.Code)
		}
	}
	t.Setenv("SW_DISPATCH_CMD_ENABLE", "true")
	if available, _ := t29cmdChannelStatus(); available {
		t.Fatal("disconnected channel available")
	}
	dispatchCmdState.Lock()
	dispatchCmdState.client = &t29cmdTestMQTTClient{connected: true}
	dispatchCmdState.Unlock()
	if available, _ := t29cmdChannelStatus(); available {
		t.Fatal("channel became available before ACK subscription")
	}
	dispatchCmdState.Lock()
	dispatchCmdState.t29cmdReady = true
	dispatchCmdState.Unlock()
	if available, sim := t29cmdChannelStatus(); !available || sim {
		t.Fatal("connected and subscribed channel unavailable")
	}
	dispatchCmdState.Lock()
	dispatchCmdState.client = nil
	dispatchCmdState.t29cmdReady = false
	dispatchCmdState.Unlock()
	t.Setenv("SW_DISPATCH_CMD_SIMULATE", "1")
	if available, _ := t29cmdChannelStatus(); available {
		t.Fatal("implicit simulation enabled")
	}
	t.Setenv("SW_DISPATCH_CMD_SIMULATE", "true")
	if available, sim := t29cmdChannelStatus(); !available || !sim {
		t.Fatal("explicit simulation unavailable")
	}
	if got := t29cmdTestStatus(t, h, "drainage", 1); got != "draft" {
		t.Fatal(got)
	}
	var count int64
	h.DB.Model(&t29cmdDispatchReviewEvent{}).Count(&count)
	if count != 0 || dispatchCmdOrderCommand("drainage:1") != "" {
		t.Fatal("disabled request created command")
	}
}

func TestT29cmdReviewKeepsOrderAndCommandStatus(t *testing.T) {
	h := t29cmdTestDB(t)
	at := time.Now().Add(-time.Minute)
	t29cmdTestOrder(t, h, "drainage", "draft", 1, 1, at)
	cmd := t29cmdTestCommand("drainage", 1, at)
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "下发", at); err != nil {
		t.Fatal(err)
	}
	dispatchCmdPut(cmd)
	dispatchCmdApply(h, cmd.CommandID, "acked", "device", "已接收", at.Add(time.Second))
	var record t29cmdReviewRecord
	if err := h.DB.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.Status != "issued" || record.CommandStatus != "acked" {
		t.Fatalf("ACK overwrote business status: %+v", record)
	}
	dispatchCmdApply(h, cmd.CommandID, "timeout", "system", "超时", at.Add(2*time.Second))
	if err := h.DB.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.Status != "issued" || record.CommandStatus != "timeout" {
		t.Fatalf("timeout overwrote business status: %+v", record)
	}
}

func TestT29cmdFailedRequestAudited(t *testing.T) {
	h := t29cmdTestDB(t)
	if err := h.DB.Create(&BizRolePerm{RoleCode: "operator", Menus: "order", Buttons: "order.dispatch.exec", DataScope: "subtree"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{UserID: 7, Role: "operator", PlantIDs: []uint{1}}) })
	h.dispatchCmdRegister(r.Group("/api"))
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/order/dispatch/drainage/1/command", strings.NewReader("{\"pointCode\":\"start\"}"))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("request=%d: %s", w.Code, w.Body.String())
	}
	var audit BizAuditLog
	if err := h.DB.First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	if audit.Status != 503 || audit.Method != "POST" {
		t.Fatalf("audit=%+v", audit)
	}
}

func TestT29cmdManualFeedbackPersistenceAndScope(t *testing.T) {
	for _, source := range []string{"supply", "drainage"} {
		t.Run(source, func(t *testing.T) {
			h := t29cmdTestDB(t)
			t29cmdTestOrder(t, h, source, "draft", 1, 1, time.Now())
			c, w := t29cmdTestContext("POST", "/", "{\"status\":\"rejected\",\"reason\":\"现场不具备条件\",\"remark\":\"需停水协调\"}", source, 1, []uint{1}, "order.dispatch.exec")
			h.bizDispStatus(c)
			if w.Code != 403 {
				t.Fatalf("wrong rejection permission=%d", w.Code)
			}
			c, w = t29cmdTestContext("POST", "/", "{\"status\":\"rejected\",\"reason\":\"现场不具备条件\",\"remark\":\"需停水协调\"}", source, 1, []uint{1}, "order.dispatch.edit")
			h.bizDispStatus(c)
			if w.Code != 200 {
				t.Fatalf("reject=%d %s", w.Code, w.Body.String())
			}
			restarted := &H{DB: h.DB}
			events := t29cmdReviewEvents(restarted.DB, source, 1, 1)
			if len(events) != 1 || events[0].Reason != "现场不具备条件" || events[0].Remark != "需停水协调" || events[0].ActorID != 7 || events[0].ActorName != "值班员" {
				t.Fatalf("feedback=%+v", events)
			}
			c, w = t29cmdTestContext("GET", "/", "", source, 1, []uint{2})
			restarted.t29cmdDispatchReviewDetail(c)
			if w.Code != 404 {
				t.Fatalf("cross-plant detail=%d", w.Code)
			}
			c, w = t29cmdTestContext("GET", "/?source="+source, "", source, 1, []uint{2})
			restarted.t29cmdDispatchReviewList(c)
			var page struct {
				Total int
				List  []t29cmdReviewSession
			}
			t29cmdTestData(t, w, &page)
			if page.Total != 0 || len(page.List) != 0 {
				t.Fatal("review scope leaked")
			}
		})
	}
}

func TestT29cmdManualInputAndRollback(t *testing.T) {
	h := t29cmdTestDB(t)
	t29cmdTestOrder(t, h, "drainage", "draft", 1, 1, time.Now())
	for _, body := range []string{"{\"status\":\"issued\"}", "{\"status\":\"rejected\"}", fmt.Sprintf("{\"status\":\"rejected\",\"remark\":%q}", strings.Repeat("字", 201))} {
		c, w := t29cmdTestContext("POST", "/", body, "drainage", 1, []uint{1}, "order.dispatch.edit", "order.dispatch.exec")
		h.bizDispStatus(c)
		if w.Code != 400 {
			t.Fatalf("bad input=%d", w.Code)
		}
	}
	for _, source := range []string{"supply", "drainage"} {
		t.Run(source, func(t *testing.T) {
			h := t29cmdTestDB(t)
			t29cmdTestOrder(t, h, source, "issued", 1, 1, time.Now())
			if err := h.DB.Callback().Create().Before("gorm:create").Register("t29cmd_fail_review", func(tx *gorm.DB) {
				if tx.Statement.Table == "t29cmd_dispatch_review_events" {
					tx.AddError(errors.New("injected review write failure"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			c, w := t29cmdTestContext("POST", "/", "{\"status\":\"executing\",\"note\":\"已到场\"}", source, 1, []uint{1}, "order.dispatch.exec")
			h.bizDispStatus(c)
			if w.Code != 409 || t29cmdTestStatus(t, h, source, 1) != "issued" {
				t.Fatalf("partial manual commit: %d", w.Code)
			}
			var count int64
			h.DB.Model(&t29cmdReviewRecord{}).Count(&count)
			if count != 0 {
				t.Fatal("session survived rollback")
			}
		})
	}
}

func TestT29cmdACKRestartDuplicateAndTopicScope(t *testing.T) {
	for _, source := range []string{"supply", "drainage"} {
		t.Run(source, func(t *testing.T) {
			h := t29cmdTestDB(t)
			at := time.Now().Add(-time.Minute)
			t29cmdTestOrder(t, h, source, "draft", 1, 1, at.Add(-time.Hour))
			cmd := t29cmdTestCommand(source, 1, at)
			if err := dispatchCmdSave(h, cmd, "issued", "manual", "确认下发", at); err != nil {
				t.Fatal(err)
			}
			dispatchCmdPut(cmd)
			payload := func(status string, sec int) []byte {
				raw, _ := json.Marshal(map[string]any{"command_id": cmd.CommandID, "status": status, "result": "现场反馈", "at": at.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano)})
				return raw
			}
			dispatchCmdHandleAck(h, "sw/v1/P02/plant/device-1/command/ack", payload("acked", 1))
			if got := dispatchCmdGet(cmd.CommandID).Status; got != "issued" {
				t.Fatal("foreign topic accepted")
			}
			for i, status := range []string{"acked", "executing", "done"} {
				t29cmdTestForget()
				dispatchCmdHandleAck(&H{DB: h.DB}, "sw/v1/P01/plant/device-1/command/ack", payload(status, i+1))
			}
			dispatchCmdHandleAck(h, "sw/v1/P01/plant/device-1/command/ack", payload("done", 3))
			events, latest, found := dispatchCmdEventsForOrder(h, cmd.OrderID)
			if !found || latest.Status != "done" || latest.AckSource != "device" || len(events) != 4 {
				t.Fatalf("restored=%+v events=%d", latest, len(events))
			}
			if t29cmdTestStatus(t, h, source, 1) != "done" {
				t.Fatal("ACK did not update order")
			}
			review := t29cmdReviewEvents(h.DB, source, 1, 1)
			if len(review) != 4 || review[0].Remark != cmd.Remark {
				t.Fatalf("review events=%+v", review)
			}
			anchor, src := h.t29cmdExecutionAnchor(source, 1, at.Add(-time.Hour))
			if !anchor.Equal(at.Add(2*time.Second)) || src != "executionAt" {
				t.Fatalf("anchor=%v/%s", anchor, src)
			}
		})
	}
}

func TestT29cmdCommandSaveRollbackAndTimeout(t *testing.T) {
	h := t29cmdTestDB(t)
	at := time.Now().Add(-time.Hour)
	t29cmdTestOrder(t, h, "drainage", "draft", 1, 1, at)
	cmd := t29cmdTestCommand("drainage", 1, at)
	if err := h.DB.Callback().Create().Before("gorm:create").Register("t29cmd_fail_ack", func(tx *gorm.DB) {
		if tx.Statement.Table == "t29cmd_dispatch_review_events" {
			tx.AddError(errors.New("injected event write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "下发", at); err == nil {
		t.Fatal("expected storage error")
	}
	if t29cmdTestStatus(t, h, "drainage", 1) != "draft" {
		t.Fatal("issue order changed without audit")
	}
	var count int64
	h.DB.Model(&BizAuditLog{}).Count(&count)
	if count != 0 {
		t.Fatal("partial command audit")
	}
	h.DB.Callback().Create().Remove("t29cmd_fail_ack")
	deadline := at.Add(time.Minute)
	cmd.DeadlineAt = &deadline
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "下发", at); err != nil {
		t.Fatal(err)
	}
	dispatchCmdPut(cmd)
	dispatchCmdApply(h, cmd.CommandID, "done", "device", "迟到回执", time.Now())
	t29cmdTestForget()
	_, latest, found := dispatchCmdEventsForOrder(h, cmd.OrderID)
	if !found || latest.Status != "timeout" {
		t.Fatal("timeout did not persist")
	}
	c, w := t29cmdTestContext("GET", "/", "", "drainage", 1, []uint{1})
	h.dispatchCmdTimeline(c)
	var timeline struct {
		Command dispatchCommand
		Events  []dispatchCmdTimelineEvent
	}
	t29cmdTestData(t, w, &timeline)
	timeoutN := 0
	for _, e := range timeline.Events {
		if e.Event == "timeout" {
			timeoutN++
		}
	}
	if timeoutN != 1 {
		t.Fatalf("timeout events=%d", timeoutN)
	}
}

func TestT29cmdExecutionWindowsCODAndMissing(t *testing.T) {
	h := t29cmdTestDB(t)
	anchor := time.Date(2026, 12, 16, 10, 37, 19, 123000000, time.UTC)
	t29cmdTestOrder(t, h, "drainage", "done", 1, 1, anchor.Add(-24*time.Hour))
	if err := h.DB.Create(&t29cmdDispatchReviewEvent{PlantID: 1, Source: "drainage", OrderID: 1, Status: "executing", Event: "manual_status", EventSource: "manual", OccurredAt: anchor}).Error; err != nil {
		t.Fatal(err)
	}
	// The sample immediately before execution must remain in the before window.
	put := func(at time.Time, q, ci, co float64) {
		rows := []model.MetricPoint{{PlantID: 1, Code: "inflow", TS: at, Value: q}, {PlantID: 1, Code: "cod_in", TS: at, Value: ci}, {PlantID: 1, Code: "cod_out", TS: at, Value: co}}
		if err := h.DB.Create(&rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	put(anchor.Add(-time.Second), 1000, 200, 20)
	put(anchor, 500, 100, 10)
	// Both edges are half-open; unrelated plants must not change this order's result.
	put(anchor.Add(6*time.Hour), 999999, 999999, 1)
	if err := h.DB.Create(&model.MetricPoint{PlantID: 2, Code: "inflow", TS: anchor, Value: 99999}).Error; err != nil {
		t.Fatal(err)
	}
	effect := t29cmdCodLoad(h.DB, 1, anchor)
	t29cmdTestValue(t, effect.Before.InKgH, 200, "estimated")
	t29cmdTestValue(t, effect.Before.OutKgH, 20, "estimated")
	t29cmdTestValue(t, effect.Before.RemovedKgH, 180, "estimated")
	t29cmdTestValue(t, effect.After.RemovedKgH, 45, "estimated")
	if !effect.Before.InKgH.IsDemo || effect.Before.CoverageH != 1 || effect.After.CoverageH != 1 {
		t.Fatal("provenance/coverage wrong")
	}
	missing := t29cmdCodLoad(h.DB, 2, anchor)
	if missing.After.InKgH.Value != nil || missing.After.InKgH.Source != "missing" {
		t.Fatal("incomplete COD triple became a load")
	}
	c, w := t29cmdTestContext(http.MethodGet, "/", "", "drainage", 1, []uint{1})
	h.drDispatchEffect(c)
	if w.Code != 200 {
		t.Fatalf("effect=%d", w.Code)
	}
	var response drEffResp
	t29cmdTestData(t, w, &response)
	if !response.Anchor.Equal(anchor) || response.AnchorSource != "executionAt" || !response.Before.From.Equal(anchor.Add(-6*time.Hour)) || !response.After.To.Equal(anchor.Add(6*time.Hour)) {
		t.Fatalf("window anchor=%v", response.Anchor)
	}
	if response.Before.Series[5].Flow == nil || *response.Before.Series[5].Flow != 1000 || response.After.Series[0].Flow == nil || *response.After.Series[0].Flow != 500 {
		t.Fatal("series rounded away execution time")
	}
	if response.After.Series[0].FlowSource == "measured" {
		t.Fatal("unknown legacy source promoted to measured")
	}
}

func TestT29cmdNoLevelRatioFallback(t *testing.T) {
	h := t29cmdTestDB(t)
	anchor := time.Now().Add(-time.Hour)
	order := DrDispatchOrder{Base: model.Base{ID: 1, CreatedAt: anchor}, PlantID: 1, TargetType: "pump", TargetID: 4}
	if err := h.DB.Create(&model.MonitorPoint{Base: model.Base{ID: 8}, PlantID: 1, Code: "level-4", Target: "pump", TargetID: 4, Kind: "level"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&model.MonitorReading{PointID: 8, TS: anchor, Value: 5}).Error; err != nil {
		t.Fatal(err)
	}
	before, after, source := h.drEffectSeries(order, 1000, 0)
	if source != "estimated" || after[0].Level == nil || after[0].Flow != nil || after[0].Overflow != nil || after[0].FlowMeta.Source != "missing" {
		t.Fatalf("fixed flow fallback returned: %+v", after[0])
	}
	summary := drEffSummarize(before)
	if summary.AvgLevel != nil || summary.AvgFlow != nil || summary.OverflowMeta.Value != nil || summary.Source != "missing" {
		t.Fatalf("missing summary=%+v", summary)
	}
	encodedSummary, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encodedSummary), "\"overflowVolume\":null") || !strings.Contains(string(encodedSummary), "\"overflowCount\":null") {
		t.Fatal("missing overflow summary serialized as a measured zero")
	}
	raw, err := json.Marshal(after[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\"flow\":null") {
		t.Fatal("missing flow not serialized null")
	}
}

func TestT29cmdWaterDepthAndLatestProvenance(t *testing.T) {
	h := t29cmdTestDB(t)
	now := time.Now().UTC()
	anchor := now.Add(-time.Hour)
	points := []DrWaterlogPoint{{ID: 1, PlantID: 1, Code: "W1", Name: "立交", PumpID: 4}, {ID: 2, PlantID: 2, Code: "W2", Name: "另一厂", PumpID: 4}, {ID: 3, PlantID: 1, Code: "W3", Name: "无测点", PumpID: 4}}
	if err := h.DB.Create(&points).Error; err != nil {
		t.Fatal(err)
	}
	readings := []DrWaterlogReading{{PointID: 1, TS: anchor.Add(-time.Second), Depth: 30}, {PointID: 1, TS: anchor, Depth: 10}, {PointID: 1, TS: anchor.Add(6 * time.Hour), Depth: 999}, {PointID: 2, TS: anchor, Depth: 999}}
	if err := h.DB.Create(&readings).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY,plant_id INTEGER,point_code TEXT,value REAL,q INTEGER,dev_ts DATETIME,recv_ts DATETIME,source TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	code := iotPtCode("W", 1, "d")
	if err := h.DB.Exec("INSERT INTO iot_point_latest(point_id,plant_id,point_code,value,q,dev_ts,recv_ts,source) VALUES(1,1,?,7,0,?,?,?)", code, now, now, "mqtt").Error; err != nil {
		t.Fatal(err)
	}
	effect := t29cmdWaterDepth(h.DB, 1, "pump", 4, anchor)
	if len(effect.Points) != 2 {
		t.Fatalf("point scope=%d", len(effect.Points))
	}
	p := effect.Points[0]
	t29cmdTestValue(t, p.Before, 30, "seed")
	t29cmdTestValue(t, p.After, 10, "seed")
	t29cmdTestValue(t, p.ChangeCm, -20, "seed")
	t29cmdTestValue(t, p.Current, 7, "measured")
	if p.Current.IsDemo || !p.Before.IsDemo || effect.Points[1].After.Value != nil {
		t.Fatal("depth source/missing wrong")
	}
	for _, tc := range []struct {
		source string
		q      int
		at     time.Time
		want   string
	}{{"simulated", 0, now, "seed"}, {"demo_feed", 0, now, "seed"}, {"mqtt", 2, now, "missing"}, {"mqtt", 0, now.Add(-16 * time.Minute), "missing"}, {"unknown", 0, now, "missing"}} {
		if err := h.DB.Exec("UPDATE iot_point_latest SET source=?,q=?,recv_ts=?", tc.source, tc.q, tc.at).Error; err != nil {
			t.Fatal(err)
		}
		got := t29cmdWaterDepth(h.DB, 1, "pump", 4, anchor).Points[0].Current
		if got.Source != tc.want {
			t.Fatalf("latest %s/%d => %s", tc.source, tc.q, got.Source)
		}
	}
	// A 10-minute configured interval allows three cycles (30 min) before staleness.
	if err := h.DB.Create(&IotDevice{IotCode: "depth", ProductKey: "depth", PlantID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotProperty{ProductKey: "depth", Code: "d", SampleSec: 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotBind{IotCode: "depth", ProductKey: "depth", PropCode: "d", Target: "monitor", TargetCode: code, TargetID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Exec("UPDATE iot_point_latest SET source=?,q=0,recv_ts=?", "mqtt", now.Add(-20*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if got := t29cmdWaterDepth(h.DB, 1, "pump", 4, anchor).Points[0].Current; got.Source != "measured" {
		t.Fatal("sampling freshness ignored")
	}
	if err := h.DB.Migrator().DropTable("iot_point_latest"); err != nil {
		t.Fatal(err)
	}
	if got := t29cmdWaterDepth(h.DB, 1, "pump", 4, anchor).Points[0].Current; got.Value != nil || got.Source != "missing" {
		t.Fatal("absent latest table was not missing")
	}
	if err := h.DB.Exec("CREATE TABLE iot_point_latest(point_id INTEGER)").Error; err != nil {
		t.Fatal(err)
	}
	if got := t29cmdWaterDepth(h.DB, 1, "pump", 4, anchor).Points[0].Current; got.Value != nil {
		t.Fatal("query failure was not missing")
	}
}

func TestT29cmdReviewPaginationArchiveAndFrozenEffects(t *testing.T) {
	h := t29cmdTestDB(t)
	anchor := time.Now().UTC().Add(-8 * time.Hour)
	for i := uint(1); i <= 4; i++ {
		plant := uint(1)
		if i == 4 {
			plant = 2
		}
		t29cmdTestOrder(t, h, "drainage", "done", i, plant, anchor.Add(-time.Hour))
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			return t29cmdAppendDispatchReviewEvent(tx, t29cmdDispatchReviewEvent{PlantID: plant, Source: "drainage", OrderID: i, Event: "manual_status", Status: "executing", EventSource: "manual", OccurredAt: anchor})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	c, w := t29cmdTestContext(http.MethodGet, "/?page=2&size=1", "", "drainage", 1, []uint{1})
	h.t29cmdDispatchReviewList(c)
	var page struct {
		Total int
		List  []t29cmdReviewSession
	}
	t29cmdTestData(t, w, &page)
	if page.Total != 3 || len(page.List) != 1 || page.List[0].OrderID != 2 {
		t.Fatalf("page total=%d list=%+v", page.Total, page.List)
	}
	c, w = t29cmdTestContext(http.MethodGet, "/?plantId=2", "", "drainage", 1, []uint{1})
	h.t29cmdDispatchReviewList(c)
	if w.Code != 403 {
		t.Fatalf("plant filter=%d", w.Code)
	}
	c, w = t29cmdTestContext(http.MethodGet, "/?from=broken", "", "drainage", 1, []uint{1})
	h.t29cmdDispatchReviewList(c)
	if w.Code != 400 {
		t.Fatalf("bad date=%d", w.Code)
	}
	c, w = t29cmdTestContext(http.MethodPost, "/", "{}", "drainage", 1, []uint{1}, "order.dispatch.edit")
	h.t29cmdDispatchReviewArchive(c)
	if w.Code != 403 {
		t.Fatalf("archive permission=%d", w.Code)
	}
	c, w = t29cmdTestContext(http.MethodPost, "/", "{}", "drainage", 1, []uint{1}, "order.dispatch.exec")
	h.t29cmdDispatchReviewArchive(c)
	if w.Code != 200 {
		t.Fatalf("archive=%d %s", w.Code, w.Body.String())
	}
	var archived t29cmdReviewSession
	t29cmdTestData(t, w, &archived)
	if archived.ArchivedAt == nil || archived.Effects.CodLoad.After.InKgH.Value != nil {
		t.Fatal("archive missing/snapshot wrong")
	}
	// New history arriving later must not rewrite the archived snapshot.
	for _, code := range []string{"inflow", "cod_in", "cod_out"} {
		if err := h.DB.Create(&model.MetricPoint{PlantID: 1, Code: code, TS: anchor, Value: 100}).Error; err != nil {
			t.Fatal(err)
		}
	}
	c, w = t29cmdTestContext(http.MethodGet, "/", "", "drainage", 1, []uint{1})
	h.t29cmdDispatchReviewDetail(c)
	var frozen t29cmdReviewSession
	t29cmdTestData(t, w, &frozen)
	if frozen.Effects.CodLoad.After.InKgH.Value != nil || !frozen.ArchivedAt.Equal(*archived.ArchivedAt) {
		t.Fatal("archive snapshot mutated")
	}
	// A recent completion cannot be archived before its future window closes.
	recent := time.Now().Add(-time.Hour)
	if err := h.DB.Model(&t29cmdDispatchReviewEvent{}).Where("order_id = ?", 2).Update("occurred_at", recent).Error; err != nil {
		t.Fatal(err)
	}
	c, w = t29cmdTestContext(http.MethodPost, "/", "{}", "drainage", 2, []uint{1}, "order.dispatch.exec")
	h.t29cmdDispatchReviewArchive(c)
	if w.Code != 409 {
		t.Fatalf("premature archive=%d", w.Code)
	}
}

func TestT29cmdACKFailureDoesNotAdvanceCache(t *testing.T) {
	h := t29cmdTestDB(t)
	at := time.Now().Add(-time.Minute)
	t29cmdTestOrder(t, h, "drainage", "draft", 1, 1, at)
	cmd := t29cmdTestCommand("drainage", 1, at)
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "下发", at); err != nil {
		t.Fatal(err)
	}
	dispatchCmdPut(cmd)
	h.DB.Callback().Create().Before("gorm:create").Register("t29cmd_ack_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "t29cmd_dispatch_review_events" {
			tx.AddError(errors.New("injected ACK failure"))
		}
	})
	dispatchCmdApply(h, cmd.CommandID, "acked", "device", "收到", at.Add(time.Second))
	if dispatchCmdGet(cmd.CommandID).Status != "issued" {
		t.Fatal("cache advanced before durable commit")
	}
	_, latest, _ := dispatchCmdEventsForOrder(h, cmd.OrderID)
	if latest.Status != "issued" {
		t.Fatal("partial ACK audit persisted")
	}
	h.DB.Callback().Create().Remove("t29cmd_ack_failure")
	dispatchCmdApply(h, cmd.CommandID, "acked", "simulated", "模拟确认", at.Add(time.Second))
	dispatchCmdApply(h, cmd.CommandID, "done", "simulated", "模拟完成", at.Add(2*time.Second))
	_, latest, _ = dispatchCmdEventsForOrder(h, cmd.OrderID)
	if latest.Status != "done" || latest.AckSource != "simulated" || t29cmdTestStatus(t, h, "drainage", 1) != "done" {
		t.Fatal("direct completion/simulation provenance failed")
	}
	_, source := h.t29cmdExecutionAnchor("drainage", 1, at)
	if source != "completedAt" {
		t.Fatal("completion fabricated execution start")
	}
}
