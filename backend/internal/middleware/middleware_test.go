package middleware

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func middlewareDB(t *testing.T) *gorm.DB {
	t.Helper()
	SetCache(cache.NewMemory())
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func fullMiddlewareDB(t *testing.T) *gorm.DB {
	t.Helper()
	SetCache(cache.NewMemory())
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAuthScopeCacheAndInvalidate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := middlewareDB(t)
	org := model.Org{Path: "/1/", Name: "root"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSigner("test-only-secret")
	token, _ := signer.Sign(1, org.ID, "admin")
	r := gin.New()
	r.GET("/api/private", Auth(signer, db), func(c *gin.Context) { c.String(200, Get(c).RootPath) })
	request := func() string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/private", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := request(); got != "/1/" {
		t.Fatal(got)
	}
	if err := db.Model(&org).Update("path", "/changed/").Error; err != nil {
		t.Fatal(err)
	}
	if got := request(); got != "/1/" {
		t.Fatalf("cache miss: %s", got)
	}
	InvalidateScopeCache()
	if got := request(); got != "/changed/" {
		t.Fatalf("cache was not invalidated: %s", got)
	}
}

func TestAuthRejectsCrossOrgAndOnlyTileQueryToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	SetAllowTileQueryToken(false)
	defer SetAllowTileQueryToken(false)

	db := middlewareDB(t)
	root := model.Org{Path: "/1/"}
	other := model.Org{Path: "/2/"}
	db.Create(&root)
	db.Create(&other)
	signer := auth.NewSigner("test-only-secret")
	token, _ := signer.Sign(1, root.ID, "admin")
	r := gin.New()
	authMW := Auth(signer, db)
	r.GET("/api/private", authMW, func(c *gin.Context) { c.Status(204) })
	r.GET("/api/tiles/:z/:x/:y", authMW, func(c *gin.Context) { c.Status(204) })

	// 普通接口始终拒绝 URL query token
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/private?token="+token, nil)
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("普通接口 query token 应返回 401，实际 %d", w.Code)
	}

	// 默认情况下瓦片接口也拒绝 URL query token
	w = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/tiles/1/2/3?token="+token, nil)
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("默认瓦片接口 query token 应返回 401，实际 %d", w.Code)
	}

	// 显式开启瓦片 query token 兼容开关后应放行瓦片接口
	SetAllowTileQueryToken(true)
	w = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/tiles/1/2/3?token="+token, nil)
	r.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("开启开关后瓦片接口 query token 应返回 204，实际 %d", w.Code)
	}
	SetAllowTileQueryToken(false)

	// 携带 HttpOnly 会话 Cookie 访问普通接口和瓦片接口均放行
	for _, path := range []string{"/api/private", "/api/tiles/1/2/3"} {
		w = httptest.NewRecorder()
		req = httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: token})
		r.ServeHTTP(w, req)
		if w.Code != 204 {
			t.Fatalf("Cookie 访问 %s 应返回 204，实际 %d", path, w.Code)
		}
	}

	// 跨组织 X-Org-ID 返回 403
	w = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/private", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Org-ID", "2")
	r.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("cross org status=%d", w.Code)
	}
}

func TestAuthRevokeTokenAndTokenVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := fullMiddlewareDB(t)
	org := model.Org{Path: "/1/", Name: "root"}
	role := model.Role{Code: "operator", Name: "运行员", Perms: "alarm.ack"}
	db.Create(&org)
	db.Create(&role)
	user := model.User{Username: "u1", RoleID: role.ID, OrgID: org.ID, TokenVersion: 1}
	db.Create(&user)

	signer := auth.NewSigner("test-only-secret")
	tok, err := signer.SignWithVersion(user.ID, org.ID, role.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := signer.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}

	expectedJTI := cl.ID
	expectedTV := uint(1)

	r := gin.New()
	r.GET("/api/private", Auth(signer, db), func(c *gin.Context) {
		sc := Get(c)
		if sc.JTI != expectedJTI || sc.TokenVersion != expectedTV || sc.ExpiresAt.IsZero() {
			c.JSON(500, gin.H{"err": "scope meta mismatch"})
			return
		}
		c.Status(204)
	})

	do := func(bearer string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/private", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		r.ServeHTTP(w, req)
		return w.Code
	}

	if code := do(tok); code != 204 {
		t.Fatalf("有效令牌应放行，实际 %d", code)
	}

	// RevokeToken 后立刻 401
	if err := RevokeToken(context.Background(), cl.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if code := do(tok); code != 401 {
		t.Fatalf("吊销令牌后应返回 401，实际 %d", code)
	}

	// 新签发版本 1 令牌 -> 确认命中范围缓存时 JTI 未串用 -> DB 递增 TokenVersion + InvalidateUserCache -> 旧令牌立刻 401
	tokV1, err := signer.SignWithVersion(user.ID, org.ID, role.Code, 1)
	if err != nil {
		t.Fatal(err)
	}
	clV1, err := signer.Parse(tokV1)
	if err != nil {
		t.Fatal(err)
	}
	expectedJTI = clV1.ID
	if code := do(tokV1); code != 204 {
		t.Fatalf("新令牌应放行且 JTI 独立于缓存，实际 %d", code)
	}
	if err := db.Model(&user).Update("token_version", 2).Error; err != nil {
		t.Fatal(err)
	}
	InvalidateUserCache(user.ID)
	if code := do(tokV1); code != 401 {
		t.Fatalf("TokenVersion 递增并失效缓存后旧令牌应返回 401，实际 %d", code)
	}

	// 版本 2 令牌应恢复放行
	tokV2, err := signer.SignWithVersion(user.ID, org.ID, role.Code, 2)
	if err != nil {
		t.Fatal(err)
	}
	clV2, err := signer.Parse(tokV2)
	if err != nil {
		t.Fatal(err)
	}
	expectedJTI = clV2.ID
	expectedTV = 2
	if code := do(tokV2); code != 204 {
		t.Fatalf("最新版本号令牌应放行，实际 %d", code)
	}
}

func TestRoleCacheInvalidateAndRequireAnyPerm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := fullMiddlewareDB(t)
	org := model.Org{Path: "/1/", Name: "root"}
	role := model.Role{Code: "analyst", Name: "分析员", Perms: "report.view,report.save"}
	db.Create(&org)
	db.Create(&role)
	user := model.User{Username: "analyst1", RoleID: role.ID, OrgID: org.ID}
	db.Create(&user)

	signer := auth.NewSigner("test-only-secret")
	tok, _ := signer.Sign(user.ID, org.ID, role.Code)

	r := gin.New()
	r.GET("/api/save", Auth(signer, db), RequirePerm(db, "report.save"), func(c *gin.Context) { c.Status(204) })
	r.GET("/api/any", Auth(signer, db), RequireAnyPerm(db, "alarm.ack", "report.save"), func(c *gin.Context) { c.Status(204) })

	do := func(path string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		r.ServeHTTP(w, req)
		return w.Code
	}

	if code := do("/api/save"); code != 204 {
		t.Fatalf("预期放行 /api/save，实际 %d", code)
	}
	if code := do("/api/any"); code != 204 {
		t.Fatalf("预期放行 /api/any，实际 %d", code)
	}

	// 角色降权并清理角色缓存后应立刻 403
	if err := db.Model(&role).Update("perms", "report.view").Error; err != nil {
		t.Fatal(err)
	}
	InvalidateRoleCache(role.Code)
	if code := do("/api/save"); code != 403 {
		t.Fatalf("角色降权后 /api/save 应返回 403，实际 %d", code)
	}
	if code := do("/api/any"); code != 403 {
		t.Fatalf("角色降权后 /api/any 应返回 403，实际 %d", code)
	}
}

func TestCORSAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORSWithOrigins("https://one.example, https://two.example"))
	r.GET("/", func(c *gin.Context) { c.Status(200) })
	for _, tc := range []struct{ origin, want string }{{"https://one.example", "https://one.example"}, {"https://bad.example", ""}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Origin", tc.origin)
		r.ServeHTTP(w, req)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
			t.Fatalf("origin=%q got=%q", tc.origin, got)
		}
		if tc.want != "" && w.Header().Get("Vary") != "Origin" {
			t.Fatal("missing Vary: Origin")
		}
	}
}

func TestCORSAllowCredentialsOnlyForWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 白名单命中应回显 Origin 并设置 Access-Control-Allow-Credentials: true
	rw := gin.New()
	rw.Use(CORSWithOrigins("https://app.example.com, https://admin.example.com"))
	rw.GET("/", func(c *gin.Context) { c.Status(200) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rw.ServeHTTP(w, req)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("白名单命中未回显 Origin，实际 %q", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("白名单命中应设置 Access-Control-Allow-Credentials=true，实际 %q", got)
	}

	// 白名单未命中不应设置 Allow-Origin 与 Allow-Credentials
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	rw.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("非白名单来源不应返回 CORS 凭据头")
	}

	// 通配符模式绝不能返回 Access-Control-Allow-Credentials
	rWild := gin.New()
	rWild.Use(CORSWithOrigins("*"))
	rWild.GET("/", func(c *gin.Context) { c.Status(200) })

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rWild.ServeHTTP(w, req)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("通配符模式应返回 *，实际 %q", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("通配符模式禁止返回 Access-Control-Allow-Credentials，实际 %q", got)
	}
}

func TestMaxBodySize(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(MaxBodySize(0, 0)) // 验证默认兜底 10MB / 50MB

	handler := func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				c.String(http.StatusRequestEntityTooLarge, "max-bytes-error")
				return
			}
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.Status(http.StatusOK)
	}
	r.Any("/api/normal", handler)
	r.POST("/api/upload", handler)
	r.POST("/api/files/save", handler)
	r.POST("/api/attachments", handler)
	r.POST("/api/import", handler)

	// 只读方法直接放行
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/normal", nil)
		req.ContentLength = 100 << 20
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s 应直接放行，实际 %d", method, w.Code)
		}
	}

	// 普通路由超过 10MB 返回 413 中文 JSON
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/normal", bytes.NewReader([]byte("x")))
	req.ContentLength = (10 << 20) + 1
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("普通路由超限应返回 413，实际 %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"code":413`) || !strings.Contains(w.Body.String(), "请求体过大") {
		t.Fatalf("413 响应内容不符合预期: %s", w.Body.String())
	}

	// 普通路由恰好 10MB 放行（使用已知 ContentLength，空 body 仅测头部判定）
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/normal", http.NoBody)
	req.ContentLength = 10 << 20
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("普通路由未超限应放行，实际 %d", w.Code)
	}

	// 上传类路由放行至 50MB，超 50MB 拦截
	for _, path := range []string{"/api/upload", "/api/files/save", "/api/attachments", "/api/import"} {
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, path, http.NoBody)
		req.ContentLength = 12 << 20
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("上传路由 %s 12MB 应放行，实际 %d", path, w.Code)
		}

		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, path, http.NoBody)
		req.ContentLength = (50 << 20) + 1
		r.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("上传路由 %s 超过 50MB 应返回 413，实际 %d", path, w.Code)
		}
	}

	// chunked / 未知长度请求超限触发 *http.MaxBytesError
	rSmall := gin.New()
	rSmall.Use(MaxBodySize(8, 16))
	rSmall.POST("/api/normal", handler)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/normal", strings.NewReader("0123456789"))
	req.ContentLength = -1
	rSmall.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || w.Body.String() != "max-bytes-error" {
		t.Fatalf("chunked 超限应触发 *http.MaxBytesError，实际 code=%d body=%q", w.Code, w.Body.String())
	}
}
