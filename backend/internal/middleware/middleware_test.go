package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/private?token="+token, nil)
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("query token status=%d", w.Code)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/tiles/1/2/3?token="+token, nil)
	r.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("tile status=%d", w.Code)
	}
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
