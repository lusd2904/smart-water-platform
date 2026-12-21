package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"swplatform/internal/auth"
	"swplatform/internal/micro"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"

	"github.com/gin-gonic/gin"
)

func t62RouteSplitRouter(t *testing.T, menus string) (*gin.Engine, string) {
	t.Helper()
	mw.SetCache(nil)
	t.Cleanup(func() { mw.SetCache(nil) })
	db := testutil.OpenMemorySQLite(t)
	fixture := testutil.SeedBasicFixture(t, db)
	role := model.Role{Code: "t62_route_role", Name: "域路由核验角色"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: "t62_route_user", Name: "域路由核验用户", RoleID: role.ID, OrgID: fixture.RootOrg.ID}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&BizRolePerm{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&BizRolePerm{RoleCode: role.Code, Menus: menus, Buttons: "*", DataScope: "subtree"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db, Signer: auth.NewSigner("t62-route-split-test-secret")}
	r := gin.New()
	a := r.Group("/api", mw.Auth(h.Signer, db))
	h.registerT62RouteSplit(a)
	token, err := h.Signer.Sign(user.ID, fixture.RootOrg.ID, role.Code)
	if err != nil {
		t.Fatal(err)
	}
	return r, token
}

func TestT62RouteSplitRoutesOwnershipAndAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		path  string
		owner micro.ServiceID
	}{
		{"/api/biz/finance-budget/budgets", micro.ServiceFinanceProj},
		{"/api/biz/safety-tickets/two-tickets", micro.ServiceHSEEnv},
		{"/api/biz/drainage-maint/desilting", micro.ServiceDrainage},
		{"/api/biz/hydro-eco/eco-flows", micro.ServiceHydro},
		{"/api/biz/supply-plant/plant-logs", micro.ServiceSupply},
		{"/api/biz/rural-station/rural-stations", micro.ServiceRural},
		{"/api/biz/gov-report/gov-packages", micro.ServiceDataPlatform},
		{"/api/biz/hse-lec/risk-points", micro.ServiceHSEEnv},
		{"/api/biz/esg-carbon/carbon-assets", micro.ServiceDataPlatform},
	}
	for _, tc := range cases {
		if got := micro.RouteOwnership(tc.path).ID; got != tc.owner {
			t.Errorf("路由 %s 归属 %s，预期 %s", tc.path, got, tc.owner)
		}
	}
	r, token := t62RouteSplitRouter(t, "")
	for _, tc := range cases {
		unauthenticated := httptest.NewRecorder()
		r.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if unauthenticated.Code != http.StatusUnauthorized {
			t.Errorf("未登录访问 %s 返回 %d，预期 401", tc.path, unauthenticated.Code)
		}
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: "sw_session", Value: token})
		denied := httptest.NewRecorder()
		r.ServeHTTP(denied, req)
		if denied.Code != http.StatusForbidden {
			t.Errorf("无菜单权限访问 %s 返回 %d，预期 403：%s", tc.path, denied.Code, denied.Body.String())
		}
	}
}
