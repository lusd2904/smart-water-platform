package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"swplatform/internal/dataplatform"
	"swplatform/internal/migrate"
)

func assertNoSensitiveRuntimeFields(t *testing.T, body string) {
	t.Helper()
	lower := strings.ToLower(body)
	for _, banned := range []string{"password", "dsn", "secret"} {
		if strings.Contains(lower, banned) {
			t.Fatalf("运行态诊断响应不得包含敏感关键字 %q: %s", banned, body)
		}
	}
}

func TestT57RuntimeHealthAPI(t *testing.T) {
	env := setupDpEltTestEnv(t, 0)

	// 1. 权限校验：未登录 401、无 data 菜单权限 403、有权限角色 200
	wNoAuth, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/runtime/health", "", nil)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("未登录期望 401，实际 %d", wNoAuth.Code)
	}
	wOp, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/runtime/health", env.operatorTk, nil)
	if wOp.Code != http.StatusForbidden {
		t.Fatalf("无 data 菜单权限角色期望 403，实际 %d", wOp.Code)
	}
	wViewer, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/runtime/health", env.limitedTk, nil)
	if wViewer.Code != http.StatusOK {
		t.Fatalf("拥有 data 菜单权限角色期望 200，实际 %d", wViewer.Code)
	}

	// 2. 冷库无 dp_elt_runs 与 sw_schema_migrations 时安全返回 latestElt: nil 且零建表
	if env.db.Migrator().HasTable("dp_elt_runs") {
		if err := env.db.Migrator().DropTable("dp_elt_runs"); err != nil {
			t.Fatalf("删除 dp_elt_runs 构造冷库场景失败: %v", err)
		}
	}
	if env.db.Migrator().HasTable(migrate.TableName) {
		t.Fatalf("Register 钩子不得预先创建 %s", migrate.TableName)
	}

	wCold, resCold := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/runtime/health", env.adminTok, nil)
	if wCold.Code != http.StatusOK {
		t.Fatalf("冷库查询期望 200，实际 %d: %v", wCold.Code, resCold)
	}
	assertNoSensitiveRuntimeFields(t, wCold.Body.String())

	if env.db.Migrator().HasTable("dp_elt_runs") {
		t.Fatal("只读诊断接口不得创建 dp_elt_runs 表")
	}
	if env.db.Migrator().HasTable(migrate.TableName) {
		t.Fatalf("只读诊断接口不得创建 %s 表", migrate.TableName)
	}

	coldData := resCold["data"].(map[string]any)
	if coldData["latestElt"] != nil {
		t.Fatalf("冷库期望 latestElt=nil，实际 %v", coldData["latestElt"])
	}
	if got, _ := coldData["schemaVersion"].(string); got != "" {
		t.Fatalf("冷库期望 schemaVersion 为空，实际 %q", got)
	}
	if got, _ := coldData["goVersion"].(string); got == "" {
		t.Fatal("goVersion 不应为空")
	}
	if got := int(coldData["goroutines"].(float64)); got <= 0 {
		t.Fatalf("goroutines 应大于 0，实际 %d", got)
	}
	if got, _ := coldData["cacheMode"].(string); got == "" {
		t.Fatal("cacheMode 不应为空")
	}
	dbInfo, ok := coldData["db"].(map[string]any)
	if !ok {
		t.Fatalf("db 字段结构异常: %v", coldData["db"])
	}
	if got, _ := dbInfo["dialect"].(string); got == "" {
		t.Fatal("db.dialect 不应为空")
	}
	for _, field := range []string{"openConns", "inUse", "idle", "waitCount", "waitDurationMs"} {
		if _, exists := dbInfo[field]; !exists {
			t.Fatalf("db 字段缺失 %q: %v", field, dbInfo)
		}
	}

	// 3. 写入迁移与 ELT 执行记录后验证摘要返回
	if err := env.db.AutoMigrate(&dataplatform.DpEltRun{}); err != nil {
		t.Fatalf("创建 dp_elt_runs 失败: %v", err)
	}
	started := time.Now().Add(-5 * time.Second).Truncate(time.Second)
	run := dataplatform.DpEltRun{
		RunID:          "ELT-T57-CHECK-001",
		TriggerMode:    "manual",
		Status:         "success",
		LookbackDays:   7,
		DwdRows:        120,
		DwsRows:        36,
		AdsRows:        6,
		RulesEvaluated: 14,
		DurationMs:     456,
		StartedAt:      started,
	}
	if err := env.db.Create(&run).Error; err != nil {
		t.Fatalf("写入测试 dp_elt_runs 失败: %v", err)
	}
	if _, err := migrate.Run(context.Background(), env.db); err != nil {
		t.Fatalf("执行 migrate.Run 失败: %v", err)
	}

	wWarm, resWarm := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/runtime/health", env.adminTok, nil)
	if wWarm.Code != http.StatusOK {
		t.Fatalf("热库查询期望 200，实际 %d: %v", wWarm.Code, resWarm)
	}
	assertNoSensitiveRuntimeFields(t, wWarm.Body.String())

	warmData := resWarm["data"].(map[string]any)
	if got, _ := warmData["schemaVersion"].(string); got != "0003" {
		t.Fatalf("期望 schemaVersion=0003，实际 %q", got)
	}
	elt, ok := warmData["latestElt"].(map[string]any)
	if !ok {
		t.Fatalf("期望返回 latestElt 摘要对象，实际 %v", warmData["latestElt"])
	}
	if got, _ := elt["runId"].(string); got != run.RunID {
		t.Fatalf("latestElt.runId=%q，期望 %q", got, run.RunID)
	}
	if got, _ := elt["status"].(string); got != run.Status {
		t.Fatalf("latestElt.status=%q，期望 %q", got, run.Status)
	}
	if got := int64(elt["durationMs"].(float64)); got != run.DurationMs {
		t.Fatalf("latestElt.durationMs=%d，期望 %d", got, run.DurationMs)
	}
	if got := int(elt["dwdRows"].(float64)); got != run.DwdRows {
		t.Fatalf("latestElt.dwdRows=%d，期望 %d", got, run.DwdRows)
	}
	if got := int(elt["dwsRows"].(float64)); got != run.DwsRows {
		t.Fatalf("latestElt.dwsRows=%d，期望 %d", got, run.DwsRows)
	}
	if got := int(elt["adsRows"].(float64)); got != run.AdsRows {
		t.Fatalf("latestElt.adsRows=%d，期望 %d", got, run.AdsRows)
	}
	if got := int(elt["rulesEvaluated"].(float64)); got != run.RulesEvaluated {
		t.Fatalf("latestElt.rulesEvaluated=%d，期望 %d", got, run.RulesEvaluated)
	}
	if got, _ := elt["startedAt"].(string); got == "" {
		t.Fatal("latestElt.startedAt 不应为空")
	}
}
