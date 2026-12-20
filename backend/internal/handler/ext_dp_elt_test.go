package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/config"
	"swplatform/internal/dataplatform"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type dpTestEnv struct {
	h          *H
	r          *gin.Engine
	db         *gorm.DB
	cache      *cache.Store
	signer     *auth.Signer
	adminTok   string
	plant1Tok  string
	operatorTk string
	limitedTk  string
}

func setupDpEltTestEnv(t *testing.T, intervalMin int) *dpTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("SW_UPLOAD_DIR", t.TempDir())
	t.Setenv("SW_IOT_ENABLE", "false")

	dsn := "file:dp_elt_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试 SQLite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("迁移 model.All() 失败: %v", err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Code: "G-SZ", Name: "苏州水务集团", Type: "group", Path: "/1/", Sort: 1},
		{Base: model.Base{ID: 2}, ParentID: 1, Code: "P-1", Name: "城南净水厂", Type: "plant", Path: "/1/2/", Sort: 1},
		{Base: model.Base{ID: 3}, ParentID: 1, Code: "P-2", Name: "城北污水厂", Type: "plant", Path: "/1/3/", Sort: 2},
	}
	for i := range orgs {
		if err := db.Create(&orgs[i]).Error; err != nil {
			t.Fatalf("写入组织失败: %v", err)
		}
	}

	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, BizType: "wwtp", Name: "城南净水厂", ShortName: "城南厂", Capacity: 10, Status: "running"},
		{Base: model.Base{ID: 2}, OrgID: 3, BizType: "wwtp", Name: "城北污水厂", ShortName: "城北厂", Capacity: 15, Status: "running"},
	}
	for i := range plants {
		if err := db.Create(&plants[i]).Error; err != nil {
			t.Fatalf("写入厂站失败: %v", err)
		}
	}

	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "系统管理员", Perms: "*"},
		{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂长", Perms: "dashboard,plant,work,alarm,report"},
		{Base: model.Base{ID: 3}, Code: "operator", Name: "运行班组", Perms: "dashboard,plant,work,alarm"},
		{Base: model.Base{ID: 4}, Code: "data_viewer", Name: "数据只读员", Perms: "dashboard,plant"},
	}
	for i := range roles {
		if err := db.Create(&roles[i]).Error; err != nil {
			t.Fatalf("写入角色失败: %v", err)
		}
	}

	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Password: auth.Hash("DpTest!2026"), Name: "管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "pm1", Password: auth.Hash("DpTest!2026"), Name: "城南厂长", RoleID: 2, OrgID: 2},
		{Base: model.Base{ID: 3}, Username: "op1", Password: auth.Hash("DpTest!2026"), Name: "城南操作员", RoleID: 3, OrgID: 2},
		{Base: model.Base{ID: 4}, Username: "dv1", Password: auth.Hash("DpTest!2026"), Name: "城南只读员", RoleID: 4, OrgID: 2},
	}
	for i := range users {
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatalf("写入用户失败: %v", err)
		}
	}

	// 准备两厂真实的 ODS 时序与告警、工单、设备数据
	now := time.Now().Truncate(time.Hour)
	for _, pid := range []uint{1, 2} {
		mul := float64(pid)
		pts := []model.MetricPoint{
			{PlantID: pid, Code: "inflow", TS: now.Add(-2 * time.Hour), Value: 1000 * mul},
			{PlantID: pid, Code: "power", TS: now.Add(-2 * time.Hour), Value: 280 * mul},
			{PlantID: pid, Code: "pac", TS: now.Add(-2 * time.Hour), Value: 12 * mul},
			{PlantID: pid, Code: "carbon", TS: now.Add(-2 * time.Hour), Value: 8 * mul},
			{PlantID: pid, Code: "sludge", TS: now.Add(-2 * time.Hour), Value: 1.5 * mul},
			{PlantID: pid, Code: "cod_in", TS: now.Add(-2 * time.Hour), Value: 220},
			{PlantID: pid, Code: "nh3_in", TS: now.Add(-2 * time.Hour), Value: 28},
			{PlantID: pid, Code: "tn_in", TS: now.Add(-2 * time.Hour), Value: 36},
			{PlantID: pid, Code: "tp_in", TS: now.Add(-2 * time.Hour), Value: 3.5},
			{PlantID: pid, Code: "cod_out", TS: now.Add(-2 * time.Hour), Value: 16 + mul},
			{PlantID: pid, Code: "nh3_out", TS: now.Add(-2 * time.Hour), Value: 0.6},
			{PlantID: pid, Code: "tn_out", TS: now.Add(-2 * time.Hour), Value: 7.2},
			{PlantID: pid, Code: "tp_out", TS: now.Add(-2 * time.Hour), Value: 0.15},
			{PlantID: pid, Code: "inflow", TS: now.Add(-1 * time.Hour), Value: 1100 * mul},
			{PlantID: pid, Code: "power", TS: now.Add(-1 * time.Hour), Value: 300 * mul},
			{PlantID: pid, Code: "cod_out", TS: now.Add(-1 * time.Hour), Value: 18 + mul},
			{PlantID: pid, Code: "nh3_out", TS: now.Add(-1 * time.Hour), Value: 0.7},
			{PlantID: pid, Code: "tn_out", TS: now.Add(-1 * time.Hour), Value: 7.5},
			{PlantID: pid, Code: "tp_out", TS: now.Add(-1 * time.Hour), Value: 0.18},
		}
		if err := db.Create(&pts).Error; err != nil {
			t.Fatalf("写入点位失败: %v", err)
		}
		db.Create(&model.Device{PlantID: pid, Code: "DEV-" + string(rune('0'+pid)), Name: "主提升泵", Status: "running"})
		db.Create(&model.Alarm{Base: model.Base{CreatedAt: now}, PlantID: pid, Title: "溶解氧低预警", Level: 2, Source: "ai", Status: "open"})
		db.Create(&model.WorkOrder{Base: model.Base{CreatedAt: now}, Code: "WO-DP-" + string(rune('0'+pid)), PlantID: pid, Title: "仪表巡检", Status: "pending"})
	}

	seedOff := false
	memCache := cache.NewMemory()
	signer := auth.NewSigner("dp-elt-test-secret")
	cfg := config.Config{DPELTIntervalMin: intervalMin}
	h := &H{
		DB:       db,
		Signer:   signer,
		AI:       ai.New(cfg),
		Cache:    memCache,
		DemoSeed: &seedOff,
		Config:   &cfg,
	}

	r := gin.New()
	h.Register(r)

	// 赋予只读角色 data 菜单权限但不授 data.quality.fix 按钮，测试按钮级 403
	if err := db.Create(&BizRolePerm{
		RoleCode:  "data_viewer",
		Menus:     "data",
		Buttons:   "",
		DataScope: "subtree",
	}).Error; err != nil {
		t.Fatalf("写入只读角色业务权限失败: %v", err)
	}

	sign := func(uid, oid uint, role string) string {
		tok, err := signer.Sign(uid, oid, role)
		if err != nil {
			t.Fatalf("签发 token 失败: %v", err)
		}
		return tok
	}

	return &dpTestEnv{
		h:          h,
		r:          r,
		db:         db,
		cache:      memCache,
		signer:     signer,
		adminTok:   sign(1, 1, "admin"),
		plant1Tok:  sign(2, 2, "plant_mgr"),
		operatorTk: sign(3, 2, "operator"),
		limitedTk:  sign(4, 2, "data_viewer"),
	}
}

func dpDoReq(t *testing.T, r *gin.Engine, method, path, tok string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 响应不是合法 JSON (%d): %s", method, path, w.Code, w.Body.String())
	}
	return w, out
}

func TestConfigDPELTIntervalMin(t *testing.T) {
	// 默认 15
	t.Setenv("SW_DP_ELT_INTERVAL_MIN", "")
	if got := config.Load().DPELTIntervalMin; got != 15 {
		t.Fatalf("空环境变量期望默认 15，实际 %d", got)
	}
	// 显式 0 保留为 0（关闭周期调度）
	t.Setenv("SW_DP_ELT_INTERVAL_MIN", "0")
	if got := config.Load().DPELTIntervalMin; got != 0 {
		t.Fatalf("SW_DP_ELT_INTERVAL_MIN=0 期望保留为 0，实际 %d", got)
	}
	// 合法正数
	t.Setenv("SW_DP_ELT_INTERVAL_MIN", "30")
	if got := config.Load().DPELTIntervalMin; got != 30 {
		t.Fatalf("SW_DP_ELT_INTERVAL_MIN=30 期望 30，实际 %d", got)
	}
	// 负数与非法字符串回退 15
	t.Setenv("SW_DP_ELT_INTERVAL_MIN", "-5")
	if got := config.Load().DPELTIntervalMin; got != 15 {
		t.Fatalf("SW_DP_ELT_INTERVAL_MIN=-5 期望回退 15，实际 %d", got)
	}
	t.Setenv("SW_DP_ELT_INTERVAL_MIN", "abc")
	if got := config.Load().DPELTIntervalMin; got != 15 {
		t.Fatalf("SW_DP_ELT_INTERVAL_MIN=abc 期望回退 15，实际 %d", got)
	}
}

func TestDpEltStatusAndDeprecatedRoute(t *testing.T) {
	env := setupDpEltTestEnv(t, 0)

	// 1. /api/biz/data/elt/status（显式 0 应原样返回 0）
	w, res := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/elt/status", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %v", w.Code, res)
	}
	data := res["data"].(map[string]any)
	if data["lockKey"].(string) != dataplatform.EltLockKey {
		t.Fatalf("lockKey 异常: %v", data["lockKey"])
	}
	if locked, _ := data["locked"].(bool); locked {
		t.Fatalf("未加锁时期望 locked=false")
	}
	if got := int(data["intervalMin"].(float64)); got != 0 {
		t.Fatalf("显式关闭调度时期望 intervalMin=0，实际 %d", got)
	}
	tables := data["warehouseTables"].(map[string]any)
	if len(tables) != 10 {
		t.Fatalf("期望返回 10 张数仓表统计，实际 %d: %v", len(tables), tables)
	}

	// 2. 模拟加锁后查询 locked=true
	if err := env.cache.Set(context.Background(), dataplatform.EltLockKey, "test-lock", time.Minute); err != nil {
		t.Fatalf("设置测试锁失败: %v", err)
	}
	w, res = dpDoReq(t, env.r, http.MethodGet, "/api/data/elt/status", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("兼容路由期望 200，实际 %d: %v", w.Code, res)
	}
	if dep := w.Header().Get("X-SW-Deprecated-Route"); dep != "/api/biz/data/*" {
		t.Fatalf("兼容路由缺少废弃响应头，实际 %q", dep)
	}
	data = res["data"].(map[string]any)
	if locked, _ := data["locked"].(bool); !locked {
		t.Fatalf("加锁时期望 locked=true")
	}
	_ = env.cache.Del(context.Background(), dataplatform.EltLockKey)
}

func TestDpEltRunPermissionsAndQualityExecute(t *testing.T) {
	env := setupDpEltTestEnv(t, 15)

	// 1. operator 无 data 菜单 -> 403
	w, _ := dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/elt/run", env.operatorTk, map[string]any{"lookbackDays": 7})
	if w.Code != http.StatusForbidden {
		t.Fatalf("operator 触发 ELT 期望 403，实际 %d", w.Code)
	}

	// 2. data_viewer 有 data 菜单但无 data.quality.fix -> 403
	w, _ = dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/elt/run", env.limitedTk, map[string]any{"lookbackDays": 7})
	if w.Code != http.StatusForbidden {
		t.Fatalf("无 data.quality.fix 角色触发 ELT 期望 403，实际 %d", w.Code)
	}
	w, _ = dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/quality/execute", env.limitedTk, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("无 data.quality.fix 角色执行质量引擎期望 403，实际 %d", w.Code)
	}

	// 3. 预埋 dash: 缓存键，验证 ELT 成功后自动失效
	_ = env.cache.Set(context.Background(), "dash:group:1:1,2", "stale", time.Minute)

	// 4. 管理员手动触发 ELT 成功
	w, res := dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/elt/run", env.adminTok, map[string]any{"lookbackDays": 7})
	if w.Code != http.StatusOK {
		t.Fatalf("管理员触发 ELT 期望 200，实际 %d: %v", w.Code, res)
	}
	run := res["data"].(map[string]any)
	if run["status"].(string) != "success" {
		t.Fatalf("ELT 执行状态异常: %+v", run)
	}
	if _, exists, _ := env.cache.Get(context.Background(), "dash:group:1:1,2"); exists {
		t.Fatalf("ELT 完成后应失效 dash: 缓存")
	}

	// 5. 空请求体触发 ELT 也应使用默认 lookbackDays=35 正常成功
	w, res = dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/elt/run", env.plant1Tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("空 body 触发 ELT 期望 200，实际 %d: %v", w.Code, res)
	}
	run = res["data"].(map[string]any)
	if int(run["lookbackDays"].(float64)) != 35 {
		t.Fatalf("空 body 默认 lookbackDays 期望 35，实际 %v", run["lookbackDays"])
	}

	// 6. 手动执行质量规则引擎
	w, res = dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/quality/execute", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("执行质量规则引擎期望 200，实际 %d: %v", w.Code, res)
	}
	qData := res["data"].(map[string]any)
	if int(qData["rulesEvaluated"].(float64)) != 12 {
		t.Fatalf("期望执行 12 条内置质量规则，实际 %v", qData["rulesEvaluated"])
	}
	plantAvg := qData["plantAvg"].(map[string]any)
	if len(plantAvg) != 2 {
		t.Fatalf("期望返回 2 座厂站质量均值，实际 %v", plantAvg)
	}
}

func TestDpAdsIsolationAndAiSummaryFallbackAndHit(t *testing.T) {
	env := setupDpEltTestEnv(t, 15)

	// 1. ELT 未执行前，/api/ai/ads/summary 应回退 ods_fallback 且严格按 PlantIDs 隔离
	w, res := dpDoReq(t, env.r, http.MethodGet, "/api/ai/ads/summary", env.plant1Tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("AI 摘要回退路径期望 200，实际 %d: %v", w.Code, res)
	}
	sum := res["data"].(map[string]any)
	if sum["dataSource"].(string) != "ods_fallback" {
		t.Fatalf("ELT 前期望 dataSource=ods_fallback，实际 %v", sum["dataSource"])
	}
	cockpit := sum["cockpit"].([]any)
	if len(cockpit) != 1 || int(cockpit[0].(map[string]any)["plantId"].(float64)) != 1 {
		t.Fatalf("厂站 1 回退摘要应仅包含 plantId=1，实际 %v", cockpit)
	}

	// 2. 执行 ELT 生成真实 ADS 宽表
	w, _ = dpDoReq(t, env.r, http.MethodPost, "/api/biz/data/elt/run", env.adminTok, map[string]any{"lookbackDays": 35})
	if w.Code != http.StatusOK {
		t.Fatalf("执行 ELT 失败: %d", w.Code)
	}

	// 3. 验证 /api/biz/data/ads/{cockpit,gov-report,assess} 厂站隔离
	for _, ep := range []string{
		"/api/biz/data/ads/cockpit",
		"/api/biz/data/ads/gov-report",
		"/api/biz/data/ads/assess",
	} {
		// 厂长 1 仅见厂站 1
		w, res = dpDoReq(t, env.r, http.MethodGet, ep, env.plant1Tok, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s 厂站 1 查询期望 200，实际 %d: %v", ep, w.Code, res)
		}
		rows := res["data"].([]any)
		if len(rows) == 0 {
			t.Fatalf("%s 厂站 1 应有 ADS 数据", ep)
		}
		for _, item := range rows {
			if pid := int(item.(map[string]any)["plantId"].(float64)); pid != 1 {
				t.Fatalf("%s 厂站隔离失败：plant1Tok 读取到了 plantId=%d", ep, pid)
			}
		}

		// 管理员可见厂站 1 与 2
		w, res = dpDoReq(t, env.r, http.MethodGet, ep, env.adminTok, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s 管理员查询期望 200，实际 %d: %v", ep, w.Code, res)
		}
		adminRows := res["data"].([]any)
		if len(adminRows) < 2 {
			t.Fatalf("%s 管理员期望至少 2 条跨厂站记录，实际 %d", ep, len(adminRows))
		}
	}

	// 4. ELT 执行后，/api/ai/ads/summary 应命中 ads
	w, res = dpDoReq(t, env.r, http.MethodGet, "/api/ai/ads/summary", env.plant1Tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("AI 摘要命中路径期望 200，实际 %d: %v", w.Code, res)
	}
	sum = res["data"].(map[string]any)
	if sum["dataSource"].(string) != "ads" {
		t.Fatalf("ELT 后期望 dataSource=ads，实际 %v", sum["dataSource"])
	}
	if sum["asOf"] == nil || sum["asOf"].(string) == "" {
		t.Fatalf("ADS 命中摘要应返回非空 asOf")
	}
	cockpit = sum["cockpit"].([]any)
	if len(cockpit) != 1 || int(cockpit[0].(map[string]any)["plantId"].(float64)) != 1 {
		t.Fatalf("厂站 1 ADS 摘要应仅包含 plantId=1，实际 %v", cockpit)
	}

	// 5. dataQualityOverview 与 dataOpsOverview 均补充 eltLatest 和 warehouseTables，且保留既有字段
	w, res = dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/quality/overview", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("quality/overview 期望 200，实际 %d: %v", w.Code, res)
	}
	qOver := res["data"].(map[string]any)
	for _, k := range []string{"kpi", "dims", "trend", "plants", "rules", "issueDims", "eltLatest", "warehouseTables"} {
		if _, ok := qOver[k]; !ok {
			t.Fatalf("quality/overview 缺少字段 %q", k)
		}
	}
	if qOver["eltLatest"] == nil {
		t.Fatalf("ELT 执行后 quality/overview 的 eltLatest 不应为 nil")
	}

	w, res = dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/ops/overview", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ops/overview 期望 200，实际 %d: %v", w.Code, res)
	}
	oOver := res["data"].(map[string]any)
	for _, k := range []string{"kpi", "links", "deviceTypes", "devicePlants", "deviceStatus", "jobKinds", "jobs", "backups", "caliber", "eltLatest", "warehouseTables"} {
		if _, ok := oOver[k]; !ok {
			t.Fatalf("ops/overview 缺少字段 %q", k)
		}
	}
	if oOver["eltLatest"] == nil {
		t.Fatalf("ELT 执行后 ops/overview 的 eltLatest 不应为 nil")
	}
}

func TestStartDataPlatformSchedulerGuard(t *testing.T) {
	env := setupDpEltTestEnv(t, 0)
	// intervalMin=0 直接返回，不执行
	StartDataPlatformScheduler(context.Background(), env.db, env.cache, 0)
	// 已取消的 ctx 立即退出，不执行
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	StartDataPlatformScheduler(ctx, env.db, env.cache, 15)
	time.Sleep(50 * time.Millisecond)

	var cnt int64
	if err := env.db.Model(&dataplatform.DpEltRun{}).Count(&cnt).Error; err != nil {
		t.Fatalf("统计 dp_elt_runs 失败: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("调度关闭或已取消时不应写入 ELT 流水，实际 count=%d", cnt)
	}
}
