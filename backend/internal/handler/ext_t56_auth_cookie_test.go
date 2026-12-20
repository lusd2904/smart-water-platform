package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

type t56CookieEnv struct {
	r      *gin.Engine
	cfg    *config.Config
	signer *auth.Signer
}

func setupT56CookieEnv(t *testing.T, mutateCfg func(*config.Config)) *t56CookieEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := "file:t56_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}, &BizAuditLog{}); err != nil {
		t.Fatal(err)
	}

	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "测试水务集团", Type: "group"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	role := model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "系统管理员", Perms: "*"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	hashed := auth.Hash("UnitTest#2026")
	user := model.User{
		Base:         model.Base{ID: 1},
		Username:     "cookie_tester",
		Password:     hashed,
		Name:         "会话测试员",
		OrgID:        org.ID,
		RoleID:       role.ID,
		TokenVersion: 1,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	mem := cache.NewMemory()
	mw.SetCache(mem)
	t.Cleanup(func() {
		mw.SetAllowTileQueryToken(false)
		mw.SetCache(nil)
	})

	cfg := config.Config{
		CookieSecureMode:    "auto",
		CookieSameSite:      "lax",
		AllowTileQueryToken: false,
		LoginMaxFails:       10,
		LoginLockMin:        10,
		LoginIPPer5Min:      30,
	}
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	signer := auth.NewSigner("t56-unit-test-only-signer")
	h := &H{
		DB:     db,
		Signer: signer,
		TS:     ts.SQLStore{DB: db},
		AI:     ai.New(cfg),
		Cache:  mem,
		Config: &cfg,
	}
	r := gin.New()
	h.Register(r)
	return &t56CookieEnv{r: r, cfg: &cfg, signer: signer}
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, ck := range resp.Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

func doT56Login(t *testing.T, r *gin.Engine, extraHeaders map[string]string) (*httptest.ResponseRecorder, *http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"username": "cookie_tester",
		"password": "UnitTest#2026",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("登录应返回 200，实际 %d", w.Code)
	}
	ck := findCookie(w.Result(), mw.AuthCookieName)
	if ck == nil {
		t.Fatalf("登录响应缺少 %s Cookie", mw.AuthCookieName)
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析登录响应失败: %v", err)
	}
	if payload.Code != 0 || payload.Data.Token == "" {
		t.Fatalf("登录 JSON 应向后兼容返回非空 token 字段")
	}
	return w, ck, payload.Data.Token
}

func TestT56AuthCookieLifecycle(t *testing.T) {
	env := setupT56CookieEnv(t, nil)

	// 1. 登录下发 HttpOnly + SameSite=Lax + Path=/ Cookie
	_, loginCookie, rawToken := doT56Login(t, env.r, nil)
	if !loginCookie.HttpOnly {
		t.Fatalf("会话 Cookie 必须设置 HttpOnly")
	}
	if loginCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("会话 Cookie 默认 SameSite 应为 Lax，实际 %v", loginCookie.SameSite)
	}
	if loginCookie.Path != "/" {
		t.Fatalf("会话 Cookie Path 应为 /，实际 %q", loginCookie.Path)
	}
	if loginCookie.MaxAge != 43200 {
		t.Fatalf("会话 Cookie MaxAge 应为 43200，实际 %d", loginCookie.MaxAge)
	}
	if loginCookie.Secure {
		t.Fatalf("auto 模式下非 HTTPS 请求不应强制设置 Secure")
	}

	// 2. 仅凭 Cookie 访问 /api/auth/me 应返回 200
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	env.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("仅凭 Cookie 访问 /api/auth/me 应返回 200，实际 %d", w.Code)
	}

	// 3. 仅凭 Cookie 访问 /api/tiles/1/2/3 应通过鉴权（非 401；参数 z=1 会触发 400 参数校验且不访问外网）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/tiles/1/2/3", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	env.r.ServeHTTP(w, req)
	if w.Code == http.StatusUnauthorized {
		t.Fatalf("仅凭 Cookie 访问 /api/tiles/1/2/3 不应返回 401")
	}

	// 4. 默认关闭 query token 时，/api/tiles/1/2/3?token=... 应返回 401
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/tiles/1/2/3?token="+rawToken, nil)
	env.r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("默认关闭瓦片 query token 时应返回 401，实际 %d", w.Code)
	}

	// 5. 仅凭 Cookie 调用 /api/auth/logout 应清除 Cookie 并吊销 jti
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	env.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("仅凭 Cookie 登出应返回 200，实际 %d", w.Code)
	}
	cleared := findCookie(w.Result(), mw.AuthCookieName)
	if cleared == nil {
		t.Fatalf("登出响应必须回写清除 Cookie")
	}
	if cleared.MaxAge != 0 && cleared.MaxAge != -1 {
		t.Fatalf("登出 Cookie 应立即过期（Max-Age=0 或 -1），实际 %d", cleared.MaxAge)
	}
	if !cleared.HttpOnly || cleared.Path != "/" {
		t.Fatalf("登出清除 Cookie 必须保留 HttpOnly 与 Path=/")
	}
	if !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("Set-Cookie 应包含 Max-Age=0，实际 %q", w.Header().Get("Set-Cookie"))
	}

	// 6. 复用已登出旧 Cookie 访问 /api/auth/me 必须返回 401
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	env.r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("登出后复用旧 Cookie 访问 /api/auth/me 应返回 401，实际 %d", w.Code)
	}
}

func TestT56AuthCookieSecureAndSameSitePolicies(t *testing.T) {
	t.Run("CookieSecureMode为true时强制Secure", func(t *testing.T) {
		env := setupT56CookieEnv(t, func(c *config.Config) {
			c.CookieSecureMode = "true"
		})
		_, ck, _ := doT56Login(t, env.r, nil)
		if !ck.Secure {
			t.Fatalf("CookieSecureMode=true 时 Cookie 必须设置 Secure")
		}
	})

	t.Run("auto模式识别X-Forwarded-Proto为https", func(t *testing.T) {
		env := setupT56CookieEnv(t, func(c *config.Config) {
			c.CookieSecureMode = "auto"
		})
		_, ck, _ := doT56Login(t, env.r, map[string]string{"X-Forwarded-Proto": "https"})
		if !ck.Secure {
			t.Fatalf("X-Forwarded-Proto=https 时 Cookie 必须设置 Secure")
		}
	})

	t.Run("SameSite为none时强制Secure", func(t *testing.T) {
		env := setupT56CookieEnv(t, func(c *config.Config) {
			c.CookieSecureMode = "false"
			c.CookieSameSite = "none"
		})
		_, ck, _ := doT56Login(t, env.r, nil)
		if ck.SameSite != http.SameSiteNoneMode || !ck.Secure {
			t.Fatalf("SameSite=none 时必须同时设置 Secure=true，实际 SameSite=%v Secure=%v", ck.SameSite, ck.Secure)
		}
	})

	t.Run("Register同步AllowTileQueryToken开关", func(t *testing.T) {
		env := setupT56CookieEnv(t, func(c *config.Config) {
			c.AllowTileQueryToken = true
		})
		_, _, rawToken := doT56Login(t, env.r, nil)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/tiles/1/2/3?token="+rawToken, nil)
		env.r.ServeHTTP(w, req)
		if w.Code == http.StatusUnauthorized {
			t.Fatalf("AllowTileQueryToken=true 时瓦片 query token 不应返回 401")
		}
	})
}
