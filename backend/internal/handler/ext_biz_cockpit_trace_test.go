package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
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

type t29b5SQLRecorder struct {
	logger.Interface
	statements []string
}

func (r *t29b5SQLRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	r.statements = append(r.statements, strings.ToLower(sql))
}

func t29b5RecordSQL(db *gorm.DB) *t29b5SQLRecorder {
	recorder := &t29b5SQLRecorder{Interface: logger.Default}
	db.Config.Logger = recorder
	return recorder
}

func t29b5AssertNoSchemaQueries(t *testing.T, statements []string) {
	t.Helper()
	for _, sql := range statements {
		if strings.Contains(sql, "sqlite_master") || strings.Contains(sql, "information_schema") || strings.Contains(sql, "pragma") {
			t.Fatalf("request unexpectedly queried table metadata: %s", sql)
		}
	}
}

func TestT29B5GETsAreReadOnlyAndUseStartupSchema(t *testing.T) {
	r, db, pids, orgs := t29b5SetupTest(t, true)
	a := model.Alarm{PlantID: pids[0], OrgPath: orgs[2].Path, Status: "ack", Title: "历史已结案工单对应告警", Source: "rule"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	w := model.WorkOrder{PlantID: pids[0], OrgPath: orgs[2].Path, AlarmID: a.ID, Code: "WO-READ-ONLY", Status: "done"}
	if err := db.Create(&w).Error; err != nil {
		t.Fatal(err)
	}
	recorder := t29b5RecordSQL(db)
	for _, path := range []string{
		"/api/biz/work/alarms-enriched?status=all",
		"/api/biz/work/alarm-traces/" + strconv.Itoa(int(a.ID)),
		"/api/biz/work/cockpit-cmds/summary",
		"/api/biz/work/cockpit-cmds/controls",
		"/api/biz/work/cockpit-cmds/floods",
		"/api/biz/work/cockpit-cmds/vision",
	} {
		code, res := t29b5Req(t, r, http.MethodGet, path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s failed: status=%d body=%v", path, code, res)
		}
	}
	t29b5AssertNoSchemaQueries(t, recorder.statements)
	for _, sql := range recorder.statements {
		if !strings.HasPrefix(strings.TrimSpace(sql), "select") {
			t.Fatalf("GET performed non-read statement: %s", sql)
		}
	}
	var got model.Alarm
	db.First(&got, a.ID)
	var traces int64
	db.Model(&t29b5AlarmTrace{}).Count(&traces)
	if got.Status != "ack" || got.ClosedAt != nil || traces != 0 {
		t.Fatalf("GET mutated persisted alarm or trace: alarm=%+v traces=%d", got, traces)
	}
	if db.Callback().Update().Get("t29b5:work_order_auto_close_alarm") != nil || db.Callback().Create().Get("t29b5:wo_log_auto_close_alarm") != nil {
		t.Fatal("global work-order callbacks must not be installed")
	}
}

func TestT29B5CompletionOnlySyncsTheRequestedWorkOrder(t *testing.T) {
	for _, endpoint := range []string{"/api/biz/order/workorders/", "/api/biz/work/board/"} {
		t.Run(endpoint, func(t *testing.T) {
			r, db, pids, orgs := t29b5SetupTest(t, false)
			alarms := []model.Alarm{
				{PlantID: pids[0], OrgPath: orgs[2].Path, Status: "ack", Title: "本次结案"},
				{PlantID: pids[0], OrgPath: orgs[2].Path, Status: "ack", Title: "同厂历史结案"},
				{PlantID: pids[1], OrgPath: orgs[3].Path, Status: "ack", Title: "另一授权厂历史结案"},
			}
			if err := db.Create(&alarms).Error; err != nil {
				t.Fatal(err)
			}
			var target uint
			for i, alarm := range alarms {
				status := "done"
				if i == 0 {
					status = "review"
				}
				w := model.WorkOrder{Code: fmt.Sprintf("WO-PRECISE-%d", i), PlantID: alarm.PlantID, OrgPath: alarm.OrgPath, AlarmID: alarm.ID, Status: status, Creator: "张厂长", Assignee: "张厂长"}
				if err := db.Create(&w).Error; err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					target = w.ID
				}
			}
			recorder := t29b5RecordSQL(db)
			code, res := t29b5Req(t, r, http.MethodPost, endpoint+strconv.Itoa(int(target))+"/action", map[string]any{"action": "approve", "opinion": "本次验收合格"})
			if code != http.StatusOK {
				t.Fatalf("approve status=%d res=%v", code, res)
			}
			t29b5AssertNoSchemaQueries(t, recorder.statements)
			for i, alarm := range alarms {
				var got model.Alarm
				if err := db.First(&got, alarm.ID).Error; err != nil {
					t.Fatal(err)
				}
				if i == 0 && got.Status != "closed" {
					t.Fatalf("target alarm was not closed: %+v", got)
				}
				if i != 0 && got.Status != "ack" {
					t.Fatalf("unrelated historical alarm changed: %+v", got)
				}
			}
		})
	}
}

func TestT29B5AlarmToWoRollsBackEveryFailureStage(t *testing.T) {
	for _, stage := range []struct{ name, trigger string }{
		{"create-workorder", "BEFORE INSERT ON work_orders"},
		{"write-log", "BEFORE INSERT ON biz_wo_logs"},
		{"ack-alarm", "BEFORE UPDATE ON alarms"},
		{"create-trace", "BEFORE INSERT ON t29b5_alarm_traces"},
		{"link-trace", "BEFORE UPDATE ON t29b5_alarm_traces"},
	} {
		t.Run(stage.name, func(t *testing.T) {
			r, db, pids, orgs := t29b5SetupTest(t, false)
			a := model.Alarm{PlantID: pids[0], OrgPath: orgs[2].Path, Status: "open", Title: "原子转单", Level: 1}
			if err := db.Create(&a).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("CREATE TRIGGER t29b5_forced_failure " + stage.trigger + " BEGIN SELECT RAISE(ABORT, 'forced transfer failure'); END").Error; err != nil {
				t.Fatal(err)
			}
			code, res := t29b5Req(t, r, http.MethodPost, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a.ID))+"/towo", map[string]any{"assignee": "张厂长"})
			if code != http.StatusInternalServerError {
				t.Fatalf("stage %s status=%d res=%v", stage.name, code, res)
			}
			for _, entity := range []any{&model.WorkOrder{}, &BizWoLog{}, &t29b5AlarmTrace{}, &BizMessage{}} {
				var count int64
				if err := db.Model(entity).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatalf("stage %s left %d %T rows", stage.name, count, entity)
				}
			}
			var got model.Alarm
			db.First(&got, a.ID)
			if got.Status != "open" || got.ClosedAt != nil {
				t.Fatalf("alarm mutation survived rollback: %+v", got)
			}
		})
	}
}

func TestT29B5ExplicitSyncScopeAndRollback(t *testing.T) {
	r, db, pids, orgs := t29b5SetupTest(t, false)
	alarms := []model.Alarm{
		{PlantID: pids[0], OrgPath: orgs[2].Path, Status: "ack", Title: "可见"},
		{PlantID: pids[2], OrgPath: orgs[5].Path, Status: "ack", Title: "不可见"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatal(err)
	}
	orders := []model.WorkOrder{}
	for i, a := range alarms {
		orders = append(orders, model.WorkOrder{Code: fmt.Sprintf("WO-SYNC-%d", i), PlantID: a.PlantID, OrgPath: a.OrgPath, AlarmID: a.ID, Status: "done"})
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	path := func(id uint) string { return "/api/biz/work/workorders/" + strconv.Itoa(int(id)) + "/sync-alarm" }
	code, res := t29b5Req(t, r, http.MethodPost, path(orders[1].ID), nil)
	if code != http.StatusNotFound {
		t.Fatalf("foreign sync status=%d res=%v", code, res)
	}
	if err := db.Exec("CREATE TRIGGER t29b5_fail_close BEFORE INSERT ON t29b5_alarm_traces BEGIN SELECT RAISE(ABORT, 'forced close failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	code, res = t29b5Req(t, r, http.MethodPost, path(orders[0].ID), nil)
	if code != http.StatusInternalServerError {
		t.Fatalf("failed close status=%d res=%v", code, res)
	}
	var got model.Alarm
	db.First(&got, alarms[0].ID)
	if got.Status != "ack" || got.ClosedAt != nil {
		t.Fatalf("close did not rollback: %+v", got)
	}
	if err := db.Exec("DROP TRIGGER t29b5_fail_close").Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		code, res = t29b5Req(t, r, http.MethodPost, path(orders[0].ID), nil)
		if code != http.StatusOK {
			t.Fatalf("idempotent sync status=%d res=%v", code, res)
		}
	}
	var count int64
	db.Model(&t29b5AlarmTrace{}).Where("alarm_id = ?", alarms[0].ID).Count(&count)
	if count != 1 {
		t.Fatalf("idempotent sync created %d traces", count)
	}
}

func t29b5SetupTest(t *testing.T, migrateExtra bool) (*gin.Engine, *gorm.DB, []uint, []model.Org) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "t29b5.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })

	baseModels := []any{
		&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{},
		&model.Alarm{}, &model.WorkOrder{}, &model.MetricDef{}, &model.AIModel{},
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{}, &BizFlowDef{},
	}
	if err := db.AutoMigrate(baseModels...); err != nil {
		t.Fatal(err)
	}
	if migrateExtra {
		if err := db.AutoMigrate(&WwControlLog{}, &HydFloodResponse{}, &HydFloodLog{}, &AIVisionEvent{}); err != nil {
			t.Fatal(err)
		}
	}

	orgs := []model.Org{
		{Code: "G", Name: "水务集团", Type: "group", Path: "/1/"},
		{Code: "R1", Name: "一区", Type: "region", Path: "/1/2/"},
		{Code: "P1", Name: "一厂", Type: "plant", Path: "/1/2/5/"},
		{Code: "P2", Name: "二厂", Type: "plant", Path: "/1/2/6/"},
		{Code: "R2", Name: "外区", Type: "region", Path: "/1/3/"},
		{Code: "P3", Name: "三厂", Type: "plant", Path: "/1/3/8/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{OrgID: orgs[2].ID, Name: "一水厂", ShortName: "一厂"},
		{OrgID: orgs[3].ID, Name: "二水厂", ShortName: "二厂"},
		{OrgID: orgs[5].ID, Name: "三水厂", ShortName: "三厂"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	role := model.Role{Code: "plant_mgr", Name: "厂长", Perms: "*"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: "mgr1", Name: "张厂长", RoleID: role.ID, OrgID: orgs[1].ID}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	allowedPlants := []uint{plants[0].ID, plants[1].ID}
	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   user.ID,
			Role:     role.Code,
			RootPath: orgs[1].Path,
			Org:      orgs[1],
			PlantIDs: allowedPlants,
		})
		c.Next()
	})
	api.Use(h.t29b5WorkOrderTraceMiddleware())
	h.t29b5Register(api)
	t29b5CacheSchema(db)
	t.Cleanup(func() { t29b5SchemaCache.Delete(db) })
	api.POST("/biz/work/board/:id/action", h.bizAudit(), h.bizLoad(), bizMenuGuard("work"), h.bizWoAction)
	api.POST("/biz/order/workorders/:id/action", h.bizAudit(), h.bizLoad(), bizMenuGuard("order"), h.bizWoAction)
	return r, db, []uint{plants[0].ID, plants[1].ID, plants[2].ID}, orgs
}

func t29b5Req(t *testing.T, r http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json (%d): %s", w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT29B5AlarmTraceAckCloseAndDetail(t *testing.T) {
	r, db, pids, orgs := t29b5SetupTest(t, false)
	a1 := model.Alarm{PlantID: pids[0], OrgPath: orgs[2].Path, Level: 1, Category: "水质", Source: "ai", Title: "出水氨氮偏高", Content: "氨氮超过限值", Status: "open"}
	a2 := model.Alarm{PlantID: pids[2], OrgPath: orgs[5].Path, Level: 2, Category: "设备", Source: "rule", Title: "外区越权告警", Status: "open"}
	if err := db.Create(&a1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&a2).Error; err != nil {
		t.Fatal(err)
	}

	// 确认预警并校验持久化留痕
	code, res := t29b5Req(t, r, http.MethodPost, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a1.ID))+"/ack", nil)
	if code != http.StatusOK {
		t.Fatalf("ack status=%d res=%v", code, res)
	}
	data := res["data"].(map[string]any)
	if data["status"] != "ack" || data["ackBy"] != "张厂长" || data["ackAt"] == nil {
		t.Fatalf("ack trace missing: %v", data)
	}

	// 关闭预警并校验关闭原因与关闭人留痕
	code, res = t29b5Req(t, r, http.MethodPost, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a1.ID))+"/close", map[string]any{
		"reason": "现场已调大曝气风量并复核达标",
	})
	if code != http.StatusOK {
		t.Fatalf("close status=%d res=%v", code, res)
	}
	data = res["data"].(map[string]any)
	if data["status"] != "closed" || data["closer"] != "张厂长" || data["closeReason"] != "现场已调大曝气风量并复核达标" || data["closedAt"] == nil {
		t.Fatalf("close trace missing: %v", data)
	}

	// 列表与详情均携带完整留痕字段
	code, res = t29b5Req(t, r, http.MethodGet, "/api/biz/work/alarms-enriched?status=all", nil)
	if code != http.StatusOK {
		t.Fatalf("list status=%d res=%v", code, res)
	}
	list := res["data"].(map[string]any)["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected 1 authorized alarm, got %d", len(list))
	}
	row := list[0].(map[string]any)
	if row["ackBy"] != "张厂长" || row["closer"] != "张厂长" || row["closeReason"] != "现场已调大曝气风量并复核达标" {
		t.Fatalf("enriched row missing trace: %v", row)
	}

	code, res = t29b5Req(t, r, http.MethodGet, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a1.ID)), nil)
	if code != http.StatusOK {
		t.Fatalf("detail status=%d res=%v", code, res)
	}
	detAlarm := res["data"].(map[string]any)["alarm"].(map[string]any)
	if detAlarm["ackBy"] != "张厂长" || detAlarm["closer"] != "张厂长" || detAlarm["closeReason"] != "现场已调大曝气风量并复核达标" {
		t.Fatalf("detail alarm missing trace: %v", detAlarm)
	}

	// 越权厂站告警不可查看或操作
	code, _ = t29b5Req(t, r, http.MethodGet, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a2.ID)), nil)
	if code != http.StatusNotFound && code != http.StatusForbidden {
		t.Fatalf("foreign alarm detail should be rejected, got %d", code)
	}
}

func TestT29B5WorkOrderDoneSyncClosesAlarm(t *testing.T) {
	r, db, pids, orgs := t29b5SetupTest(t, false)
	a := model.Alarm{PlantID: pids[0], OrgPath: orgs[2].Path, Level: 1, Category: "设备", Source: "rule", Title: "鼓风机异常振动", Content: "振动超限", Status: "open"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}

	// 预警转工单：自动确认预警并记录留痕
	code, res := t29b5Req(t, r, http.MethodPost, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a.ID))+"/towo", map[string]any{
		"assignee": "张厂长",
	})
	if code != http.StatusOK {
		t.Fatalf("towo status=%d res=%v", code, res)
	}
	woID := int(res["data"].(map[string]any)["id"].(float64))

	var updatedAlarm model.Alarm
	db.First(&updatedAlarm, a.ID)
	if updatedAlarm.Status != "ack" {
		t.Fatalf("alarm should become ack after towo, got %s", updatedAlarm.Status)
	}

	// 工单流转：接单 -> 提交审核 -> 审核结案
	for _, step := range []struct {
		action  string
		opinion string
	}{
		{action: "accept", opinion: ""},
		{action: "submit", opinion: "更换轴承并紧固底座"},
		{action: "approve", opinion: "验收合格"},
	} {
		code, res = t29b5Req(t, r, http.MethodPost, "/api/biz/order/workorders/"+strconv.Itoa(woID)+"/action", map[string]any{
			"action":  step.action,
			"opinion": step.opinion,
		})
		if code != http.StatusOK {
			t.Fatalf("wo action %s failed status=%d res=%v", step.action, code, res)
		}
	}

	// 校验关联告警关闭及留痕
	db.First(&updatedAlarm, a.ID)
	if updatedAlarm.Status != "closed" || updatedAlarm.ClosedAt == nil {
		t.Fatalf("alarm should auto close on workorder done, got status=%s closedAt=%v", updatedAlarm.Status, updatedAlarm.ClosedAt)
	}
	var tr t29b5AlarmTrace
	db.Where("alarm_id = ?", a.ID).First(&tr)
	if !tr.AutoClosed || tr.Closer != "张厂长" || tr.ClosedAt == nil || tr.WoID != uint(woID) {
		t.Fatalf("unexpected auto-close trace: %+v", tr)
	}
	var doneLog BizWoLog
	if err := db.Where("work_order_id = ? AND to_status = ?", woID, "done").Order("id desc").First(&doneLog).Error; err != nil {
		t.Fatalf("expected BizWoLog to record workorder completion: %v", err)
	}
	if doneLog.ID == 0 {
		t.Fatal("expected BizWoLog with to_status=done")
	}
}

func TestT29B5AlarmToWoRollsBackAllWrites(t *testing.T) {
	r, db, pids, orgs := t29b5SetupTest(t, false)
	a := model.Alarm{PlantID: pids[0], OrgPath: orgs[2].Path, Level: 1, Category: "设备", Source: "rule", Title: "曝气风机故障", Status: "open"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER t29b5_fail_trace_link BEFORE UPDATE ON t29b5_alarm_traces
		WHEN NEW.wo_id > 0 BEGIN SELECT RAISE(ABORT, 'forced trace failure'); END`).Error; err != nil {
		t.Fatal(err)
	}

	code, res := t29b5Req(t, r, http.MethodPost, "/api/biz/work/alarm-traces/"+strconv.Itoa(int(a.ID))+"/towo", map[string]any{"assignee": "张厂长"})
	if code != http.StatusInternalServerError {
		t.Fatalf("expected transaction failure status 500, got %d res=%v", code, res)
	}
	var woCount, logCount, traceCount int64
	db.Model(&model.WorkOrder{}).Where("alarm_id = ?", a.ID).Count(&woCount)
	db.Model(&BizWoLog{}).Where("opinion LIKE ?", "%由预警生成工单%").Count(&logCount)
	db.Model(&t29b5AlarmTrace{}).Where("alarm_id = ?", a.ID).Count(&traceCount)
	var got model.Alarm
	db.First(&got, a.ID)
	if woCount != 0 || logCount != 0 || traceCount != 0 || got.Status != "open" {
		t.Fatalf("failed to rollback transfer writes: workorders=%d logs=%d traces=%d alarmStatus=%s", woCount, logCount, traceCount, got.Status)
	}
}

func TestT29B5UnrelatedWorkOrderUpdateDoesNotCloseAlarms(t *testing.T) {
	_, db, pids, orgs := t29b5SetupTest(t, false)
	alarms := []model.Alarm{
		{PlantID: pids[0], OrgPath: orgs[2].Path, Level: 1, Category: "设备", Source: "rule", Title: "一厂历史结案告警", Status: "ack"},
		{PlantID: pids[1], OrgPath: orgs[3].Path, Level: 2, Category: "工艺", Source: "rule", Title: "二厂历史结案告警", Status: "ack"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatal(err)
	}
	for i := range alarms {
		wo := model.WorkOrder{Code: "WO-HIST-" + strconv.Itoa(i), PlantID: alarms[i].PlantID, OrgPath: alarms[i].OrgPath, AlarmID: alarms[i].ID, Type: "维修", Title: "已结案工单", Status: "done"}
		if err := db.Create(&wo).Error; err != nil {
			t.Fatal(err)
		}
	}
	unrelated := model.WorkOrder{Code: "WO-UNRELATED", PlantID: pids[0], OrgPath: orgs[2].Path, Type: "维修", Title: "无关工单", Status: "pending"}
	if err := db.Create(&unrelated).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.WorkOrder{}).Where("id = ?", unrelated.ID).Update("title", "已更新的无关工单").Error; err != nil {
		t.Fatal(err)
	}
	for _, alarm := range alarms {
		var got model.Alarm
		if err := db.First(&got, alarm.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.Status != "ack" || got.ClosedAt != nil {
			t.Fatalf("unrelated A-plant update unexpectedly changed alarm %d: status=%s closedAt=%v", got.ID, got.Status, got.ClosedAt)
		}
	}
}

func TestT29B5CockpitCmdsScopeAndFilters(t *testing.T) {
	// 无驾驶舱表时返回 200 空结果，不报错
	rEmpty, _, _, _ := t29b5SetupTest(t, false)
	for _, ep := range []string{
		"/api/biz/work/cockpit-cmds/summary",
		"/api/biz/work/cockpit-cmds/controls",
		"/api/biz/work/cockpit-cmds/floods",
		"/api/biz/work/cockpit-cmds/vision",
	} {
		code, res := t29b5Req(t, rEmpty, http.MethodGet, ep, nil)
		if code != http.StatusOK {
			t.Fatalf("missing table %s status=%d res=%v", ep, code, res)
		}
	}

	r, db, pids, orgs := t29b5SetupTest(t, true)
	now := time.Now()
	db.Create(&WwControlLog{PlantID: pids[0], Loop: "aeration", LoopName: "精准曝气", Param: "DO", Unit: "mg/L", Before: 1.4, Suggest: 1.8, After: 1.8, SavingPct: 8.5, Confidence: 0.91, Mode: "采纳建议", User: "张厂长", Reason: "进水负荷上升", Status: "已记录"})
	db.Create(&WwControlLog{PlantID: pids[2], Loop: "pac", LoopName: "除磷加药", Param: "PAC", Unit: "mg/L", Before: 20, Suggest: 16, After: 17, Mode: "人工修改", User: "外区员", Status: "已记录"})

	fr1 := HydFloodResponse{SupOrgRef: SupOrgRef{OrgPath: orgs[1].Path}, Code: "FX-R1", OrgName: "一区", Level: 3, Status: "active", Reason: "强降雨预警", Launcher: "张厂长"}
	fr2 := HydFloodResponse{SupOrgRef: SupOrgRef{OrgPath: orgs[4].Path}, Code: "FX-R2", OrgName: "外区", Level: 2, Status: "active", Reason: "越权响应", Launcher: "外区员"}
	db.Create(&fr1)
	db.Create(&fr2)
	db.Create(&HydFloodLog{ResponseID: fr1.ID, Action: "launch", ToLv: 3, By: "张厂长", Reason: "启动Ⅲ级响应"})

	wo := model.WorkOrder{Code: "WO-VIS-1", PlantID: pids[0], OrgPath: orgs[2].Path, Type: "安全", Title: "安全帽未佩戴", Status: "pending"}
	db.Create(&wo)
	db.Create(&AIVisionEvent{GenKey: "k1", PlantID: pids[0], CameraID: 1, CameraName: "脱水机房东侧", Location: "厂区", Algo: "helmet", AlgoName: "安全帽佩戴识别", Level: 3, Confidence: 0.95, Status: "workorder", WoID: wo.ID, Reviewer: "张厂长"})
	db.Create(&AIVisionEvent{GenKey: "k2", PlantID: pids[2], CameraID: 2, CameraName: "外区大门", Location: "厂区", Algo: "fire", AlgoName: "烟火识别", Level: 1, Confidence: 0.92, Status: "pending"})
	_ = now

	code, res := t29b5Req(t, r, http.MethodGet, "/api/biz/work/cockpit-cmds/summary", nil)
	if code != http.StatusOK {
		t.Fatalf("summary status=%d res=%v", code, res)
	}
	sum := res["data"].(map[string]any)
	if sum["control"].(map[string]any)["total"].(float64) != 1 ||
		sum["flood"].(map[string]any)["total"].(float64) != 1 ||
		sum["vision"].(map[string]any)["total"].(float64) != 1 {
		t.Fatalf("unexpected summary scope counts: %v", sum)
	}

	code, res = t29b5Req(t, r, http.MethodGet, "/api/biz/work/cockpit-cmds/controls", nil)
	if code != http.StatusOK {
		t.Fatalf("controls status=%d res=%v", code, res)
	}
	ctrlList := res["data"].(map[string]any)["list"].([]any)
	if len(ctrlList) != 1 || ctrlList[0].(map[string]any)["plantName"] != "一厂" {
		t.Fatalf("unexpected controls list: %v", ctrlList)
	}

	code, res = t29b5Req(t, r, http.MethodGet, "/api/biz/work/cockpit-cmds/floods", nil)
	if code != http.StatusOK {
		t.Fatalf("floods status=%d res=%v", code, res)
	}
	floodList := res["data"].(map[string]any)["list"].([]any)
	if len(floodList) != 1 || len(floodList[0].(map[string]any)["logs"].([]any)) != 1 {
		t.Fatalf("unexpected floods list: %v", floodList)
	}

	code, res = t29b5Req(t, r, http.MethodGet, "/api/biz/work/cockpit-cmds/vision", nil)
	if code != http.StatusOK {
		t.Fatalf("vision status=%d res=%v", code, res)
	}
	visList := res["data"].(map[string]any)["list"].([]any)
	if len(visList) != 1 || visList[0].(map[string]any)["woCode"] != "WO-VIS-1" {
		t.Fatalf("unexpected vision list: %v", visList)
	}

	// 越权厂站参数过滤返回 403
	code, _ = t29b5Req(t, r, http.MethodGet, "/api/biz/work/cockpit-cmds/controls?plantId="+strconv.Itoa(int(pids[2])), nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign plantId, got %d", code)
	}
}
