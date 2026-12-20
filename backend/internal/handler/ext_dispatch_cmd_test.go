package handler

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDispatchCmdTransitionFlow(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	cmd := dispatchCommand{Status: "drafted"}
	for _, status := range []string{"issued", "acked", "executing", "done"} {
		if !dispatchCmdTransition(&cmd, status, "device", now, "") {
			t.Fatalf("expected transition to %q from prior state", status)
		}
	}
	if dispatchCmdTransition(&cmd, "executing", "device", now, "duplicate") {
		t.Fatal("completed command must not transition again")
	}
}

func TestDispatchCmdTransitionTimeoutAndReject(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, terminal := range []string{"timeout", "rejected"} {
		cmd := dispatchCommand{Status: "drafted"}
		if !dispatchCmdTransition(&cmd, "issued", "manual", now, "") {
			t.Fatal("drafted → issued should be valid")
		}
		if !dispatchCmdTransition(&cmd, terminal, "device", now.Add(time.Second), "") {
			t.Fatalf("issued → %s should be valid", terminal)
		}
		if dispatchCmdTransition(&cmd, "done", "device", now.Add(2*time.Second), "") {
			t.Fatalf("terminal %s command must not transition to done", terminal)
		}
	}
}

func TestDispatchCmdPersistAndRecoverAfterRestart(t *testing.T) {
	h := t29cmdTestDB(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h.dispatchCmdRegister(r.Group("/api"))
	if !h.DB.Migrator().HasTable(&DispatchCommandRecord{}) {
		t.Fatal("dispatchCmdRegister 应自动迁移 dispatch_commands 表")
	}

	now := time.Now().Truncate(time.Second)
	t29cmdTestOrder(t, h, "supply", "draft", 101, 1, now)
	cmd := t29cmdTestCommand("supply", 101, now)
	cmd.Parameters = map[string]any{"valve": "open", "target": 80}
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "测试下发", now); err != nil {
		t.Fatalf("下发持久化失败: %v", err)
	}
	dispatchCmdPut(cmd)

	// 模拟进程重启：清空内存命令表。
	t29cmdTestForget()

	var rec DispatchCommandRecord
	if err := h.DB.Where("command_id = ?", cmd.CommandID).First(&rec).Error; err != nil {
		t.Fatalf("未在 dispatch_commands 找到持久化记录: %v", err)
	}
	if rec.Status != "issued" || rec.OrderID != cmd.OrderID {
		t.Fatalf("持久化字段不符合预期: %+v", rec)
	}

	// 重启后时间线自动从数据库恢复。
	c, w := t29cmdTestContext(http.MethodGet, "/api/biz/order/dispatch/supply/101/commands", "", "supply", 101, []uint{1})
	h.dispatchCmdTimeline(c)
	if w.Code != http.StatusOK {
		t.Fatalf("时间线查询失败: %d %s", w.Code, w.Body.String())
	}
	var data struct {
		Command dispatchCommand            `json:"command"`
		Events  []dispatchCmdTimelineEvent `json:"events"`
	}
	t29cmdTestData(t, w, &data)
	if data.Command.CommandID != cmd.CommandID || data.Command.Status != "issued" {
		t.Fatalf("时间线未正确恢复持久化命令: %+v", data.Command)
	}
	if !dispatchCmdHasEvent(data.Events, cmd.CommandID, "issued") {
		t.Fatalf("时间线缺少 issued 事件: %+v", data.Events)
	}

	// 再次清空内存并模拟 ACK 到达：应自动恢复并 upsert 更新 dispatch_commands。
	t29cmdTestForget()
	ackAt := now.Add(2 * time.Second)
	dispatchCmdApply(h, cmd.CommandID, "acked", "device", "设备已确认", ackAt)
	var updated DispatchCommandRecord
	if err := h.DB.Where("command_id = ?", cmd.CommandID).First(&updated).Error; err != nil {
		t.Fatalf("读取更新后的持久化命令失败: %v", err)
	}
	if updated.Status != "acked" || updated.AckSource != "device" || updated.AckAt == nil {
		t.Fatalf("ACK 后未 upsert 更新 dispatch_commands: %+v", updated)
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(updated.ParametersJSON), &params); err != nil || params["valve"] != "open" {
		t.Fatalf("持久化参数丢失: %s %v", updated.ParametersJSON, err)
	}
}

func TestDispatchCmdProdDisablesSimulatedAck(t *testing.T) {
	t.Setenv("SW_DISPATCH_CMD_ENABLE", "false")
	t.Setenv("SW_DISPATCH_CMD_SIMULATE", "true")

	for _, env := range []string{"prod", "production", " PROD "} {
		t.Setenv("SW_ENV", env)
		if dispatchCmdSimulated() {
			t.Fatalf("SW_ENV=%q 下必须强制禁用模拟 ACK", env)
		}
		if available, simulated := t29cmdChannelStatus(); available || simulated {
			t.Fatalf("SW_ENV=%q 下通道状态不得启用模拟: available=%v simulated=%v", env, available, simulated)
		}
	}

	t.Setenv("SW_ENV", "dev")
	if !dispatchCmdSimulated() {
		t.Fatal("非生产环境显式开启 SW_DISPATCH_CMD_SIMULATE=true 时应允许模拟")
	}
}
