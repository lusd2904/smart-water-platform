package smartmeter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
)

func 测试数据库(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sql.Close() })
	if err = db.Exec("CREATE TABLE plants (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO plants (id) VALUES (7), (8)").Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func 测试路由(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	role := "user"
	if ids == nil {
		role = "admin"
	}
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{Role: role, PlantIDs: ids}); c.Next() })
	Register(r.Group("/biz/t64-smart-meter"), db)
	return r
}

func 调用接口(t *testing.T, r *gin.Engine, method, path string, body any, want int) map[string]any {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, "/biz/t64-smart-meter"+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s 返回 %d，期望 %d：%s", method, path, w.Code, want, w.Body.String())
	}
	var out struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out.Data
}

func Test管理员空厂站范围全流程(t *testing.T) {
	db := 测试数据库(t)
	r := 测试路由(db, nil)
	device := 调用接口(t, r, "POST", "/devices", map[string]any{"plantId": 7, "meterCode": "东区水表一号", "protocol": "NB-IoT", "dnMM": 25, "batteryVolt": 3.15}, 200)
	meterID := uint(device["id"].(float64))
	alert := 调用接口(t, r, "POST", "/alerts", map[string]any{"plantId": 7, "meterId": meterID, "alertNo": "欠压告警一号", "alertType": "欠压", "readingVolt": 2.8, "severity": "提示"}, 200)
	if alert["severity"] != "严重" || alert["status"] != "待处置" {
		t.Fatalf("告警未按服务端规则定级：%v", alert)
	}
	stat := 调用接口(t, r, "POST", "/comm-stats", map[string]any{"plantId": 7, "areaName": "东片区", "period": "2026年十二月", "totalCount": 100, "onlineCount": 98, "commRatePct": 1, "targetMet": false}, 200)
	if stat["commRatePct"] != float64(98) || stat["targetMet"] != true {
		t.Fatalf("抄通率未由服务端重算：%v", stat)
	}
	order := 调用接口(t, r, "POST", "/replace-orders", map[string]any{"plantId": 7, "oldMeterId": meterID, "orderNo": "换表工单一号", "newMeterCode": "新表一号", "newVerifyCertNo": "检定证一号", "oldEndIndex": 125, "newStartIndex": 0, "installer": "维护班组"}, 200)
	if order["status"] != "已完成" || order["completedAt"] == nil {
		t.Fatalf("换表工单未原子完成：%v", order)
	}
	var retired MeterDevice
	if err := db.First(&retired, meterID).Error; err != nil || retired.Status != "已退役" {
		t.Fatalf("旧表未退役：%+v，错误：%v", retired, err)
	}
	second := MeterDevice{PlantID: 7, MeterCode: "东区水表二号", Protocol: "LoRa", DnMM: 20, Status: "在运"}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	pending := ReplaceOrder{PlantID: 7, OldMeterID: second.ID, OrderNo: "换表工单二号", NewMeterCode: "新表二号", NewVerifyCertNo: "检定证二号", OldEndIndex: 20, NewStartIndex: 0, Status: "待执行"}
	if err := db.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	调用接口(t, r, "PUT", fmt.Sprintf("/replace-orders/%d/complete", pending.ID), map[string]any{}, 200)
	调用接口(t, r, "PUT", fmt.Sprintf("/alerts/%d/close", uint(alert["id"].(float64))), map[string]any{}, 200)
	for _, path := range []string{"/devices?plantId=7", "/alerts?plantId=7", "/replace-orders?plantId=7", "/comm-stats?plantId=7"} {
		调用接口(t, r, "GET", path, nil, 200)
	}
}

func Test受限厂站范围拒绝越权(t *testing.T) {
	db := 测试数据库(t)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&MeterDevice{PlantID: 8, MeterCode: "西区水表", Protocol: "4G", DnMM: 20, Status: "在运"}).Error; err != nil {
		t.Fatal(err)
	}
	r := 测试路由(db, []uint{7})
	调用接口(t, r, "GET", "/devices?plantId=8", nil, 403)
	调用接口(t, r, "POST", "/devices", map[string]any{"plantId": 8, "meterCode": "越权水表", "protocol": "4G", "dnMM": 20}, 403)
	result := 调用接口(t, r, "GET", "/devices", nil, 200)
	if len(result["list"].([]any)) != 0 {
		t.Fatalf("受限厂站查询返回范围外数据：%v", result)
	}
	gin.SetMode(gin.TestMode)
	nilUser := gin.New()
	nilUser.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{Role: "user", PlantIDs: nil}); c.Next() })
	Register(nilUser.Group("/biz/t64-smart-meter"), db)
	nilRes := 调用接口(t, nilUser, "GET", "/devices", nil, 200)
	if len(nilRes["list"].([]any)) != 0 {
		t.Fatalf("普通角色空厂站范围不应返回数据：%v", nilRes)
	}
	调用接口(t, nilUser, "POST", "/devices", map[string]any{"plantId": 8, "meterCode": "越权水表二号", "protocol": "4G", "dnMM": 20}, 403)
}

func Test演示数据逐表幂等(t *testing.T) {
	db := 测试数据库(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	counts := make([]int64, 4)
	models := []any{&MeterDevice{}, &MeterAlert{}, &ReplaceOrder{}, &CommStat{}}
	for i, model := range models {
		if err := db.Model(model).Count(&counts[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, model := range models {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != counts[i] {
			t.Fatalf("第 %d 张表重复初始化：首次 %d，之后 %d", i+1, counts[i], count)
		}
	}
}

func Test告警分级边界与抄通率门禁(t *testing.T) {
	checks := []struct {
		alert MeterAlert
		want  string
	}{{MeterAlert{AlertType: "磁干扰"}, "严重"}, {MeterAlert{AlertType: "倒流"}, "严重"}, {MeterAlert{AlertType: "欠压", ReadingVolt: 2.99}, "严重"}, {MeterAlert{AlertType: "欠压", ReadingVolt: 3}, "一般"}, {MeterAlert{AlertType: "长期离线", OfflineHours: 71}, "一般"}, {MeterAlert{AlertType: "长期离线", OfflineHours: 72}, "严重"}}
	for _, check := range checks {
		if got, err := AlertSeverity(check.alert); err != nil || got != check.want {
			t.Fatalf("告警类型 %s 定级为 %s，期望 %s，错误：%v", check.alert.AlertType, got, check.want, err)
		}
	}
	stat := CommStat{TotalCount: 0, OnlineCount: 0}
	if NormalizeCommStat(&stat) == nil {
		t.Fatal("水表总数为零时仍接受抄通率考核")
	}
	stat = CommStat{TotalCount: 10, OnlineCount: 11}
	if NormalizeCommStat(&stat) == nil {
		t.Fatal("在线数超过总数时仍接受抄通率考核")
	}
}

func Test八协程抢换同一旧表仅一单成功(t *testing.T) {
	db := 测试数据库(t)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	meter := MeterDevice{PlantID: 7, MeterCode: "并发旧表", Protocol: "4G", DnMM: 25, Status: "在运"}
	if err := db.Create(&meter).Error; err != nil {
		t.Fatal(err)
	}
	var success atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			order := ReplaceOrder{PlantID: 7, OldMeterID: meter.ID, OrderNo: fmt.Sprintf("并发工单%d", i), NewMeterCode: fmt.Sprintf("并发新表%d", i), NewVerifyCertNo: "并发检定证", OldEndIndex: 15, NewStartIndex: 0, Installer: "维护班组"}
			if CreateReplaceOrder(db, &order) == nil {
				success.Add(1)
			}
		}(i)
	}
	group.Wait()
	if count := success.Load(); count != 1 {
		t.Fatalf("并发换表成功数为 %d，期望为 1", count)
	}
	var count int64
	if err := db.Model(&ReplaceOrder{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("并发后工单数为 %d，错误：%v", count, err)
	}
}
