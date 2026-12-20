package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/config"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t52Env struct {
	db     *gorm.DB
	h      *H
	r      *gin.Engine
	mem    *cache.Store
	signer *auth.Signer
	cfg    config.Config
	admin  model.User
	mgrA   model.User
	mgrB   model.User
	opA    model.User
	noAI   model.User
	roleOp model.Role
	rolePM model.Role
	roleNA model.Role
	plantA model.Plant
	plantB model.Plant
}

func setupT52Env(t *testing.T, mutateCfg func(*config.Config)) *t52Env {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := "file:t52_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{},
		&AIGenPage{}, &aiReportTemplate{}, &AIKnowledge{}, &AIVisionAlgo{}, &AICamera{}, &AIVisionEvent{}, &AIAgentReport{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgGrp := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"}
	orgA := model.Org{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "PA", Name: "厂站A", Type: "plant"}
	orgB := model.Org{Base: model.Base{ID: 3}, ParentID: 1, Path: "/1/3/", Code: "PB", Name: "厂站B", Type: "plant"}
	for _, o := range []model.Org{orgGrp, orgA, orgB} {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}

	plantA := model.Plant{Base: model.Base{ID: 1}, OrgID: orgA.ID, Name: "金湖厂", ShortName: "金湖厂", Capacity: 10}
	plantB := model.Plant{Base: model.Base{ID: 2}, OrgID: orgB.ID, Name: "东湖厂", ShortName: "东湖厂", Capacity: 12}
	if err := db.Create(&plantA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&plantB).Error; err != nil {
		t.Fatal(err)
	}

	roleAdmin := model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "系统管理员", Perms: "*"}
	rolePM := model.Role{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂长", Perms: "nav.*,workorder.create,workorder.approve,control.issue,ai.use,report.save"}
	roleOp := model.Role{Base: model.Base{ID: 3}, Code: "operator", Name: "运行班组", Perms: "nav.wwtp,workorder.create,workorder.handle,ai.use"}
	roleNA := model.Role{Base: model.Base{ID: 4}, Code: "viewer_no_ai", Name: "只读访客", Perms: "nav.wwtp"}
	for _, r := range []model.Role{roleAdmin, rolePM, roleOp, roleNA} {
		if err := db.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}

	pwHash, err := auth.HashErr("Pass1234")
	if err != nil {
		t.Fatal(err)
	}
	admin := model.User{Base: model.Base{ID: 1}, Username: "admin", Password: pwHash, Name: "管理员", RoleID: roleAdmin.ID, OrgID: orgGrp.ID}
	mgrA := model.User{Base: model.Base{ID: 2}, Username: "mgr_a", Password: pwHash, Name: "甲厂厂长", RoleID: rolePM.ID, OrgID: orgA.ID}
	mgrB := model.User{Base: model.Base{ID: 3}, Username: "mgr_b", Password: pwHash, Name: "乙厂厂长", RoleID: rolePM.ID, OrgID: orgB.ID}
	opA := model.User{Base: model.Base{ID: 4}, Username: "op_a", Password: pwHash, Name: "甲厂班长", RoleID: roleOp.ID, OrgID: orgA.ID}
	noAI := model.User{Base: model.Base{ID: 5}, Username: "no_ai", Password: pwHash, Name: "无AI访客", RoleID: roleNA.ID, OrgID: orgA.ID}
	for _, u := range []model.User{admin, mgrA, mgrB, opA, noAI} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}

	mem := cache.NewMemory()
	mw.SetCache(mem)
	t.Cleanup(func() { mw.SetCache(nil) })

	cfg := config.Config{
		JWTSecret:      "t52-test-secret-key-0123456789",
		SeedDemo:       false,
		LLMDisplayName: "test-rule-engine",
		LoginMaxFails:  10,
		LoginLockMin:   10,
		LoginIPPer5Min: 30,
		AIRatePerMin:   30,
		AIRatePerHour:  300,
	}
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	seedDemo := false
	signer := auth.NewSigner(cfg.JWTSecret)
	h := &H{
		DB:       db,
		Signer:   signer,
		TS:       ts.SQLStore{DB: db},
		AI:       ai.New(cfg),
		Cache:    mem,
		DemoSeed: &seedDemo,
		Config:   &cfg,
	}

	r := gin.New()
	api := r.Group("/api")
	api.POST("/auth/login", h.login)
	a := api.Group("", mw.Auth(h.Signer, h.DB))
	a.GET("/auth/me", h.me)
	a.POST("/auth/logout", h.logout)
	a.PATCH("/alarms/:id", h.alarmUpdate)
	a.POST("/workorders", mw.RequirePerm(h.DB, "workorder.create"), h.workorderCreate)
	a.PATCH("/workorders/:id", h.workorderUpdate)
	a.POST("/ai/ask", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiAsk)
	a.GET("/ai/reports", h.reportList)
	a.POST("/ai/reports", mw.RequirePerm(h.DB, "report.save"), h.reportSave)
	a.POST("/ai/reports/:id/run", h.reportRun)
	a.POST("/ai/reports/init", mw.RequirePerm(h.DB, "report.save"), h.aiReportInit)
	a.POST("/ai/reports/:id/exec", h.aiReportExec)
	a.DELETE("/ai/reports/:id", mw.RequirePerm(h.DB, "report.save"), h.aiReportDelete)
	a.POST("/ai/agent/alarms/:id/sign", mw.RequirePerm(h.DB, "workorder.approve"), h.aiAgentSign)
	a.POST("/ai/pages", mw.RequirePerm(h.DB, "report.save"), h.aiPageSave)
	a.DELETE("/ai/pages/:id", mw.RequirePerm(h.DB, "report.save"), h.aiPageDelete)
	a.PATCH("/ai/vision/events/:id", mw.RequireAnyPerm(h.DB, "workorder.approve", "workorder.handle"), h.aiVisionEventUpdate)

	if h.DemoSeedEnabled() {
		h.aiSeedStatic()
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	bizR(b, "GET", "/me", "业务端身份", h.bizMe)
	bizR(b.Group("/report", bizMenuGuard("report")), "GET", "/lab", "化验录入列表", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"code": 0})
	})
	s := b.Group("/system", bizMenuGuard("system"))
	bizR(s, "POST", "/users", "新增用户", bizNeed("system.user.edit"), h.bizUserCreate)
	bizR(s, "PUT", "/users/:id", "修改用户", bizNeed("system.user.edit"), h.bizUserUpdate)
	bizR(s, "PUT", "/roles/:code", "修改角色权限", bizNeed("system.role.edit"), h.bizRoleUpdate)
	h.bizSeedCommon()

	return &t52Env{
		db:     db,
		h:      h,
		r:      r,
		mem:    mem,
		signer: signer,
		cfg:    cfg,
		admin:  admin,
		mgrA:   mgrA,
		mgrB:   mgrB,
		opA:    opA,
		noAI:   noAI,
		roleOp: roleOp,
		rolePM: rolePM,
		roleNA: roleNA,
		plantA: plantA,
		plantB: plantB,
	}
}

func (e *t52Env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

func (e *t52Env) loginOK(t *testing.T, username, password string) string {
	t.Helper()
	w := e.do(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": username,
		"password": password,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("登录 %s 失败: status=%d body=%s", username, w.Code, w.Body.String())
	}
	var out struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Data.Token == "" {
		t.Fatalf("解析登录令牌失败: err=%v body=%s", err, w.Body.String())
	}
	return out.Data.Token
}

func TestT52LoginBruteForceAndClear(t *testing.T) {
	env := setupT52Env(t, nil)
	const badPass = "WrongPass-SuperSecret-999"

	// 1. 前 9 次失败返回 401，第 10 次达到阈值仍返回 401 并写入锁定键
	for i := 1; i <= 10; i++ {
		w := env.do(http.MethodPost, "/api/auth/login", "", map[string]string{
			"username": "op_a",
			"password": badPass,
		})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次错误密码期望 401，实际 %d: %s", i, w.Code, w.Body.String())
		}
	}

	// 2. 第 11 次（即使传正确密码）应被锁定返回 429
	w := env.do(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "op_a",
		"password": "Pass1234",
	})
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("锁定后第 11 次登录期望 429，实际 %d: %s", w.Code, w.Body.String())
	}

	// 3. 另一账号失败 3 次后成功登录，应清零失败计数
	for i := 1; i <= 3; i++ {
		w = env.do(http.MethodPost, "/api/auth/login", "", map[string]string{
			"username": "mgr_a",
			"password": badPass,
		})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("mgr_a 第 %d 次失败期望 401，实际 %d", i, w.Code)
		}
	}
	_ = env.loginOK(t, "mgr_a", "Pass1234")
	// 确认失败计数键已被清零
	if _, ok, _ := env.mem.Get(t.Context(), "auth:fail:192.0.2.1:mgr_a"); ok {
		t.Fatalf("成功登录后失败计数键应被清除")
	}

	// 4. 审计日志落地且不包含任何明文密码
	var logs []BizAuditLog
	if err := env.db.Where("action LIKE ?", "auth.login.%").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 {
		t.Fatalf("未记录登录审计日志")
	}
	for _, l := range logs {
		if strings.Contains(l.Body, badPass) || strings.Contains(l.Body, "Pass1234") {
			t.Fatalf("审计日志泄露了明文密码: %+v", l)
		}
	}
}

func TestT52LoginDisabledAndLogoutRevoke(t *testing.T) {
	env := setupT52Env(t, nil)
	tok := env.loginOK(t, "op_a", "Pass1234")

	// 正常访问 /api/auth/me
	if w := env.do(http.MethodGet, "/api/auth/me", tok, nil); w.Code != http.StatusOK {
		t.Fatalf("登出前 /api/auth/me 期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 主动登出吊销
	if w := env.do(http.MethodPost, "/api/auth/logout", tok, nil); w.Code != http.StatusOK {
		t.Fatalf("登出期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 立即使用原令牌应返回 401
	if w := env.do(http.MethodGet, "/api/auth/me", tok, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("登出后原令牌访问 /api/auth/me 期望 401，实际 %d: %s", w.Code, w.Body.String())
	}

	// 存在 disabled 列且账号被禁用时返回 403
	if err := env.db.Exec("ALTER TABLE users ADD COLUMN disabled INTEGER DEFAULT 0").Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Exec("UPDATE users SET disabled = 1 WHERE id = ?", env.opA.ID).Error; err != nil {
		t.Fatal(err)
	}
	if w := env.do(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "op_a",
		"password": "Pass1234",
	}); w.Code != http.StatusForbidden {
		t.Fatalf("禁用账号登录期望 403，实际 %d: %s", w.Code, w.Body.String())
	}

	var logoutCnt int64
	env.db.Model(&BizAuditLog{}).Where("action = ?", "auth.logout").Count(&logoutCnt)
	if logoutCnt == 0 {
		t.Fatalf("未记录 auth.logout 审计日志")
	}
}

func TestT52UserUpdateInvalidatesOldToken(t *testing.T) {
	env := setupT52Env(t, nil)
	adminTok := env.loginOK(t, "admin", "Pass1234")
	opTok1 := env.loginOK(t, "op_a", "Pass1234")

	// 1. 修改密码后旧 token 立即失效（401）
	w := env.do(http.MethodPut, fmt.Sprintf("/api/biz/system/users/%d", env.opA.ID), adminTok, map[string]any{
		"password": "NewPassword123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("修改密码期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodGet, "/api/auth/me", opTok1, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("改密后旧令牌访问 /api/auth/me 期望 401，实际 %d: %s", w.Code, w.Body.String())
	}

	// 2. 新密码登录拿到新 token，再修改角色后旧 token 立即失效（401）
	opTok2 := env.loginOK(t, "op_a", "NewPassword123")
	if w := env.do(http.MethodGet, "/api/auth/me", opTok2, nil); w.Code != http.StatusOK {
		t.Fatalf("新密码令牌访问 /api/auth/me 期望 200，实际 %d", w.Code)
	}
	w = env.do(http.MethodPut, fmt.Sprintf("/api/biz/system/users/%d", env.opA.ID), adminTok, map[string]any{
		"roleId": env.rolePM.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("修改角色期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodGet, "/api/auth/me", opTok2, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("改角色后旧令牌访问 /api/auth/me 期望 401，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestT52RoleDowngradeTakesEffectImmediately(t *testing.T) {
	env := setupT52Env(t, nil)
	adminTok := env.loginOK(t, "admin", "Pass1234")
	pmTok := env.loginOK(t, "mgr_a", "Pass1234")

	// 预热 /api/biz/config/ai/reports 与 /api/workorders 角色缓存
	if w := env.do(http.MethodGet, "/api/biz/me", pmTok, nil); w.Code != http.StatusOK {
		t.Fatalf("预热 /api/biz/me 失败: %d %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPost, "/api/workorders", pmTok, map[string]any{
		"plantId": env.plantA.ID, "title": "预热工单", "type": "巡检", "priority": 2,
	}); w.Code != http.StatusOK {
		t.Fatalf("降权前创建工单期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 1. 调用 bizRoleUpdate 移除 plant_mgr 的 report 菜单及全部按钮权限
	w := env.do(http.MethodPut, "/api/biz/system/roles/plant_mgr", adminTok, map[string]any{
		"menus":     []string{"work"},
		"buttons":   []string{},
		"dataScope": "subtree",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("修改角色权限期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodGet, "/api/biz/report/lab", pmTok, nil); w.Code != http.StatusForbidden {
		t.Fatalf("bizRoleUpdate 移除 report 菜单后旧令牌访问期望 403，实际 %d: %s", w.Code, w.Body.String())
	}

	// 2. 更新系统角色 perms 并调用 InvalidateRoleCache，旧 token 访问受保护接口立即返回 403
	if err := env.db.Model(&model.Role{}).Where("code = ?", "plant_mgr").Update("perms", "nav.*").Error; err != nil {
		t.Fatal(err)
	}
	mw.InvalidateRoleCache("plant_mgr")
	if w := env.do(http.MethodPost, "/api/workorders", pmTok, map[string]any{
		"plantId": env.plantA.ID, "title": "降权后工单", "type": "巡检", "priority": 2,
	}); w.Code != http.StatusForbidden {
		t.Fatalf("系统角色降权后旧令牌创建工单期望 403，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestT52CockpitWriteRBACAndAudit(t *testing.T) {
	env := setupT52Env(t, nil)
	mgrTok := env.loginOK(t, "mgr_a", "Pass1234")
	opTok := env.loginOK(t, "op_a", "Pass1234")

	al1 := model.Alarm{PlantID: env.plantA.ID, OrgPath: "/1/2/", Level: 2, Category: "水质", Source: "ai", Title: "总氮偏高", Status: "open"}
	al2 := model.Alarm{PlantID: env.plantA.ID, OrgPath: "/1/2/", Level: 2, Category: "设备", Source: "rule", Title: "振动偏高", Status: "open"}
	env.db.Create(&al1)
	env.db.Create(&al2)

	wo := model.WorkOrder{Code: "WO-T52-1", PlantID: env.plantA.ID, OrgPath: "/1/2/", Title: "待办工单", Status: "processing", Priority: 2}
	env.db.Create(&wo)
	woRev := model.WorkOrder{Code: "WO-T52-2", PlantID: env.plantA.ID, OrgPath: "/1/2/", Title: "待审工单", Status: "review", Priority: 2}
	env.db.Create(&woRev)

	pg := AIGenPage{Name: "甲厂看板", Creator: env.mgrA.Name, CreatorID: env.mgrA.ID, OrgID: env.mgrA.OrgID, Spec: `{"components":[]}`}
	env.db.Create(&pg)

	// operator 越权操作全部 403
	if w := env.do(http.MethodPatch, "/api/alarms/"+strconv.Itoa(int(al1.ID)), opTok, map[string]string{"status": "closed"}); w.Code != http.StatusForbidden {
		t.Fatalf("operator 关闭预警期望 403，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPatch, "/api/workorders/"+strconv.Itoa(int(woRev.ID)), opTok, map[string]string{"status": "done"}); w.Code != http.StatusForbidden {
		t.Fatalf("operator 审核结案工单期望 403，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPost, "/api/ai/agent/alarms/"+strconv.Itoa(int(al1.ID))+"/sign", opTok, map[string]any{"verdict": "agree"}); w.Code != http.StatusForbidden {
		t.Fatalf("operator 签发研判期望 403，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPost, "/api/ai/reports/init", opTok, nil); w.Code != http.StatusForbidden {
		t.Fatalf("operator 初始化报表期望 403，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodDelete, "/api/ai/pages/"+strconv.Itoa(int(pg.ID)), opTok, nil); w.Code != http.StatusForbidden {
		t.Fatalf("operator 删除 AI 页面期望 403，实际 %d: %s", w.Code, w.Body.String())
	}

	// operator 仍可确认预警与流转未完结工单（processing -> review）
	if w := env.do(http.MethodPatch, "/api/alarms/"+strconv.Itoa(int(al2.ID)), opTok, map[string]string{"status": "ack"}); w.Code != http.StatusOK {
		t.Fatalf("operator 确认预警期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPatch, "/api/workorders/"+strconv.Itoa(int(wo.ID)), opTok, map[string]string{"status": "review"}); w.Code != http.StatusOK {
		t.Fatalf("operator 更新未完结工单期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// plant_mgr 在范围内允许执行
	if w := env.do(http.MethodPost, "/api/ai/agent/alarms/"+strconv.Itoa(int(al1.ID))+"/sign", mgrTok, map[string]any{"agent": "水质智能体", "verdict": "agree", "conclusion": "同意"}); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 签发研判期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPatch, "/api/alarms/"+strconv.Itoa(int(al1.ID)), mgrTok, map[string]string{"status": "closed"}); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 关闭预警期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPatch, "/api/workorders/"+strconv.Itoa(int(woRev.ID)), mgrTok, map[string]string{"status": "done"}); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 结案工单期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodPost, "/api/ai/reports/init", mgrTok, nil); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 初始化报表期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := env.do(http.MethodDelete, "/api/ai/pages/"+strconv.Itoa(int(pg.ID)), mgrTok, nil); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 删除本人页面期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 审计日志验证
	for _, action := range []string{"cockpit.alarm.update", "cockpit.workorder.update", "ai.agent.sign", "ai.report.init", "ai.page.delete"} {
		var cnt int64
		env.db.Model(&BizAuditLog{}).Where("action = ?", action).Count(&cnt)
		if cnt == 0 {
			t.Fatalf("缺少审计日志记录 action=%s", action)
		}
	}
}

func TestT52ReportTemplateOrgIsolation(t *testing.T) {
	env := setupT52Env(t, nil)
	env.db.Create(&model.MetricDef{Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"})

	adminTok := env.loginOK(t, "admin", "Pass1234")
	mgrATok := env.loginOK(t, "mgr_a", "Pass1234")
	mgrBTok := env.loginOK(t, "mgr_b", "Pass1234")

	tplSys := model.ReportTemplate{Name: "系统预置模板", Prompt: "COD", DSL: `{"metrics":["cod_out"],"timeRange":{"preset":"last_7d"}}`, Creator: "系统初始化"}
	tplA := model.ReportTemplate{Name: "甲厂私有模板", Prompt: "COD", DSL: `{"metrics":["cod_out"],"timeRange":{"preset":"last_7d"}}`, Creator: env.mgrA.Name}
	env.db.Create(&tplSys)
	env.db.Create(&tplA)

	// 厂站 B 看不到甲厂私有模板，但能看到系统模板
	w := env.do(http.MethodGet, "/api/ai/reports", mgrBTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("mgr_b GET /api/ai/reports 失败: %d %s", w.Code, w.Body.String())
	}
	var listB struct {
		Data []model.ReportTemplate `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listB); err != nil {
		t.Fatal(err)
	}
	if len(listB.Data) != 1 || listB.Data[0].Name != "系统预置模板" {
		t.Fatalf("厂站 B 应仅看到系统模板，实际: %+v", listB.Data)
	}

	// 厂站 B 运行甲厂私有模板返回 403
	if w := env.do(http.MethodPost, "/api/ai/reports/"+strconv.Itoa(int(tplA.ID))+"/run", mgrBTok, nil); w.Code != http.StatusForbidden {
		t.Fatalf("厂站 B 越权运行甲厂模板期望 403，实际 %d: %s", w.Code, w.Body.String())
	}

	// 厂站 A 与 admin 均可见两个模板
	for name, tok := range map[string]string{"mgr_a": mgrATok, "admin": adminTok} {
		w = env.do(http.MethodGet, "/api/ai/reports", tok, nil)
		var out struct {
			Data []model.ReportTemplate `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Data) != 2 {
			t.Fatalf("%s 应看到 2 个模板，实际 %d: %+v", name, len(out.Data), out.Data)
		}
	}
}

func TestT52AIPermAndRateLimit(t *testing.T) {
	env := setupT52Env(t, func(cfg *config.Config) {
		cfg.AIRatePerMin = 2
		cfg.AIRatePerHour = 10
	})
	noAITok := env.loginOK(t, "no_ai", "Pass1234")
	opTok := env.loginOK(t, "op_a", "Pass1234")

	// 无 ai.use 角色调用 /api/ai/ask 返回 403
	if w := env.do(http.MethodPost, "/api/ai/ask", noAITok, map[string]string{"question": "昨天水量"}); w.Code != http.StatusForbidden {
		t.Fatalf("无 ai.use 角色调 /api/ai/ask 期望 403，实际 %d: %s", w.Code, w.Body.String())
	}

	// 低配额下前 2 次放行，第 3 次返回 429
	for i := 1; i <= 2; i++ {
		if w := env.do(http.MethodPost, "/api/ai/ask", opTok, map[string]string{"question": "昨天水量"}); w.Code != http.StatusOK {
			t.Fatalf("限流阈值内第 %d 次期望 200，实际 %d: %s", i, w.Code, w.Body.String())
		}
	}
	if w := env.do(http.MethodPost, "/api/ai/ask", opTok, map[string]string{"question": "昨天水量"}); w.Code != http.StatusTooManyRequests {
		t.Fatalf("超出每分钟配额后期望 429，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestT52DemoSeedDisabledSkipsMockData(t *testing.T) {
	env := setupT52Env(t, nil)
	var algoCnt, kbCnt, msgCnt, auditCnt int64
	env.db.Model(&AIVisionAlgo{}).Count(&algoCnt)
	env.db.Model(&AIKnowledge{}).Count(&kbCnt)
	env.db.Model(&BizMessage{}).Count(&msgCnt)
	env.db.Model(&BizAuditLog{}).Count(&auditCnt)
	if algoCnt != 0 || kbCnt != 0 {
		t.Fatalf("关闭演示种子后不应写入静态演示数据: algos=%d kb=%d", algoCnt, kbCnt)
	}
	if msgCnt != 0 || auditCnt != 0 {
		t.Fatalf("关闭演示种子后不应写入演示消息/审计: msgs=%d audits=%d", msgCnt, auditCnt)
	}
	var rolePermCnt int64
	env.db.Model(&BizRolePerm{}).Count(&rolePermCnt)
	if rolePermCnt == 0 {
		t.Fatalf("关闭演示种子后仍应保留默认角色权限矩阵")
	}
}
