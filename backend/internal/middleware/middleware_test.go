package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"swplatform/internal/auth"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func middlewareDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}); err != nil {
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
