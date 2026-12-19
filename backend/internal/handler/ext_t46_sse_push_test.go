package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/config"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t46OpenTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("automigrate model.All: %v", err)
	}
	if err := db.AutoMigrate(&BizRolePerm{}, &BizMessage{}, &BizAuditLog{}); err != nil {
		t.Fatalf("automigrate biz base: %v", err)
	}
	return db
}

func TestT46SseSnapshotAndMenuGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t46OpenTestDB(t)
	if err := db.AutoMigrate(&T45FenceSosEvent{}); err != nil {
		t.Fatalf("migrate sos: %v", err)
	}
	org := model.Org{Name: "集团", Code: "G1", Type: "group", Path: "/1/"}
	db.Create(&org)
	plant := model.Plant{OrgID: org.ID, Name: "金湖厂", ShortName: "金湖厂"}
	db.Create(&plant)
	roleAdmin := model.Role{Code: "admin", Name: "管理员", Perms: "*"}
	roleLimited := model.Role{Code: "limited_no_work", Name: "受限角色", Perms: ""}
	db.Create(&roleAdmin)
	db.Create(&roleLimited)
	db.Create(&BizRolePerm{RoleCode: "limited_no_work", Menus: "report", Buttons: "", DataScope: "subtree"})

	adminUser := model.User{Username: "adm", Name: "管理员", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: roleAdmin.ID}
	limUser := model.User{Username: "lim", Name: "受限用户", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: roleLimited.ID}
	db.Create(&adminUser)
	db.Create(&limUser)
	db.Create(&BizMessage{UserID: adminUser.ID, Kind: "alarm", Title: "SOS紧急告警", Sender: "系统", Link: "/biz/safety/protect?tab=sos"})
	db.Create(&T45FenceSosEvent{EventCode: "SOS-SSE-01", PlantID: plant.ID, EventType: "sos_help", ZoneName: "臭氧间", PersonName: "张三", TriggeredAt: time.Now(), Status: "open"})

	h := &H{DB: db}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		uid := adminUser.ID
		rc := "admin"
		if c.GetHeader("X-Test-Limited") == "1" {
			uid = limUser.ID
			rc = "limited_no_work"
		}
		c.Set("sw.scope", &mw.Scope{UserID: uid, Role: rc, RootPath: "/1/", Org: org, PlantIDs: []uint{plant.ID}})
		c.Next()
	})
	h.registerT46SsePush(r.Group("/api"))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/biz/work/stream?once=1", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %s", ct)
	}
	body := w.Body.String()
	if !strings.Contains(body, "event: snapshot") || !strings.Contains(body, `"unread":1`) || !strings.Contains(body, `"redlineCount":1`) || !strings.Contains(body, "SOS紧急告警") {
		t.Fatalf("unexpected snapshot body: %s", body)
	}

	wForb := httptest.NewRecorder()
	reqForb := httptest.NewRequest(http.MethodGet, "/api/biz/work/stream?once=1", nil)
	reqForb.Header.Set("X-Test-Limited", "1")
	r.ServeHTTP(wForb, reqForb)
	if wForb.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for user without work menu, got %d", wForb.Code)
	}
}

func TestT46SsePublishAndDisconnectCleanup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t46OpenTestDB(t)
	org := model.Org{Name: "集团", Code: "G2", Type: "group", Path: "/1/"}
	db.Create(&org)
	role := model.Role{Code: "admin", Name: "管理员", Perms: "*"}
	db.Create(&role)
	user := model.User{Username: "liveadm", Name: "值班长", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: role.ID}
	db.Create(&user)

	h := &H{DB: db}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: user.ID, Role: "admin", RootPath: "/1/", Org: org, PlantIDs: []uint{}})
		c.Next()
	})
	h.registerT46SsePush(r.Group("/api"))

	srv := httptest.NewServer(r)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/biz/work/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer resp.Body.Close()

	sc := bufio.NewScanner(resp.Body)
	if !sc.Scan() || sc.Text() != "event: snapshot" {
		t.Fatalf("expected initial snapshot event, got %q", sc.Text())
	}
	// consume snapshot data line and empty line
	sc.Scan()
	sc.Scan()

	// ensure subscriber registered
	deadline := time.Now().Add(2 * time.Second)
	for t46SseHub.count(user.ID) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := t46SseHub.count(user.ID); got != 1 {
		t.Fatalf("expected 1 subscriber, got %d", got)
	}

	db.Create(&BizMessage{UserID: user.ID, Kind: "alarm", Title: "实时红线推送测试", Sender: "调度中心", Link: "/biz/work/command-hub"})
	t46SsePublish([]uint{user.ID}, map[string]any{"title": "实时红线推送测试", "kind": "alarm"})

	gotAlert := false
	for sc.Scan() {
		line := sc.Text()
		if line == "event: alert" {
			gotAlert = true
			break
		}
	}
	if !gotAlert {
		t.Fatal("did not receive event: alert after publish")
	}

	cancel()
	_ = resp.Body.Close()
	cleanupDeadline := time.Now().Add(2 * time.Second)
	for t46SseHub.count(user.ID) > 0 && time.Now().Before(cleanupDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := t46SseHub.count(user.ID); got != 0 {
		t.Fatalf("expected subscriber cleanup to 0, got %d", got)
	}
}

// TestT46ProductionColdStartEmptyDB 模拟 SW_SEED_DEMO=false 生产纯空库冷启动：仅迁移 model.All() + 创建 1 个管理员。
func TestT46ProductionColdStartEmptyDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:t46_cold_start?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sqlDB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	org := model.Org{Name: "生产集团", Code: "PROD-G", Type: "group", Path: "/1/"}
	db.Create(&org)
	role := model.Role{Code: "admin", Name: "管理员", Perms: "*"}
	db.Create(&role)
	user := model.User{Username: "prodadmin", Name: "生产管理员", Password: auth.Hash("Prod@2026"), OrgID: org.ID, RoleID: role.ID}
	db.Create(&user)

	signer := auth.NewSigner("t46-cold-start-test-secret-0123456789")
	h := &H{DB: db, Signer: signer, TS: ts.SQLStore{DB: db}, AI: ai.New(config.Config{LLMDisplayName: "测试智脑"})}
	r := gin.New()
	h.Register(r)

	tok, err := signer.Sign(user.ID, user.OrgID, role.Code)
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}

	paths := []string{
		"/api/health",
		"/api/dashboard/group",
		"/api/biz/me",
		"/api/biz/work/home",
		"/api/biz/t44-hub/summary",
		"/api/biz/t45-env/overview",
		"/api/biz/t45-carbon/overview",
		"/api/biz/t45-mobile/summary",
		"/api/biz/t45-safety-doc/overview",
		"/api/biz/work/stream?once=1",
	}

	for _, p := range paths {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		if p != "/api/health" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("cold start %s expected HTTP 200, got %d body=%s", p, w.Code, w.Body.String())
		}
		if p != "/api/biz/work/stream?once=1" {
			var env struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Code != 0 {
				t.Fatalf("cold start %s invalid envelope: %s", p, w.Body.String())
			}
		} else if !strings.Contains(w.Body.String(), "event: snapshot") {
			t.Fatalf("cold start SSE missing snapshot: %s", w.Body.String())
		}
	}
}
