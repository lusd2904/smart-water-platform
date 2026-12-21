package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"swplatform/internal/auth"
	"swplatform/internal/micro"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

func t59MicroRouter(t *testing.T, menus string) (*gin.Engine, string) {
	t.Helper()
	mw.SetCache(nil)
	t.Cleanup(func() { mw.SetCache(nil) })
	db := testutil.OpenMemorySQLite(t)
	fx := testutil.SeedBasicFixture(t, db)
	role := model.Role{Code: "t59_reader", Name: "拓扑测试角色"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: "t59_reader", Name: "拓扑测试用户", RoleID: role.ID, OrgID: fx.RootOrg.ID}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db, Signer: auth.NewSigner("t59-micro-topology-test-secret")}
	if err := db.AutoMigrate(&BizRolePerm{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&BizRolePerm{RoleCode: role.Code, Menus: menus, Buttons: "*", DataScope: "subtree"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	a := r.Group("/api", mw.Auth(h.Signer, db))
	h.t59MicroRegisterTopology(a)
	token, err := h.Signer.Sign(user.ID, fx.RootOrg.ID, role.Code)
	if err != nil {
		t.Fatal(err)
	}
	return r, token
}

func t59MicroRequest(t *testing.T, r http.Handler, token, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: "sw_session", Value: token})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestT59MicroTopologyPermissionAndMonolith(t *testing.T) {
	r, token := t59MicroRouter(t, "work")
	if w := t59MicroRequest(t, r, token, "/api/biz/system/microservices"); w.Code != http.StatusForbidden {
		t.Fatalf("无 system 权限应返回 403，得到 %d: %s", w.Code, w.Body.String())
	}
	r, token = t59MicroRouter(t, "system")
	t.Setenv("SW_GATEWAY_URL", "")
	w := t59MicroRequest(t, r, token, "/api/biz/system/microservices")
	if w.Code != http.StatusOK {
		t.Fatalf("拓扑请求失败: %d %s", w.Code, w.Body.String())
	}
	var payload struct {
		Data struct {
			Mode     string                `json:"mode"`
			Services []t59MicroServiceView `json:"services"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Mode != "monolith" || len(payload.Data.Services) != 13 {
		t.Fatalf("单体响应不符: mode=%q services=%d", payload.Data.Mode, len(payload.Data.Services))
	}
	for _, service := range payload.Data.Services {
		if service.LatencyMs != nil {
			t.Fatalf("无探测时不应伪造延迟: %+v", service)
		}
	}
}

func TestT59MicroTopologyMergesGatewayHealth(t *testing.T) {
	r, token := t59MicroRouter(t, "system")
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"services":[{"id":"supply","health":{"status":"up","latencyMs":17,"ready":true}}]}`))
	}))
	defer gateway.Close()
	t.Setenv("SW_GATEWAY_URL", gateway.URL)
	w := t59MicroRequest(t, r, token, "/api/biz/system/microservices")
	var payload struct {
		Data struct {
			Mode     string                `json:"mode"`
			Services []t59MicroServiceView `json:"services"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Mode != "microservices" {
		t.Fatalf("mode=%q", payload.Data.Mode)
	}
	found := false
	for _, service := range payload.Data.Services {
		if service.ID == micro.ServiceSupply {
			found = true
			if service.Status != "up" || service.LatencyMs == nil || *service.LatencyMs != 17 || !service.Ready {
				t.Fatalf("健康状态未合并: %+v", service)
			}
		}
	}
	if !found {
		t.Fatal("响应缺少供水服务")
	}
}

func TestT59MicroResolveOwnership(t *testing.T) {
	r, token := t59MicroRouter(t, "system")
	for _, tc := range []struct {
		path string
		id   micro.ServiceID
	}{{"/api/supply/overview", micro.ServiceSupply}, {"/api/open/quality", micro.ServiceAIPublic}, {"/api/iot/devices", micro.ServiceIOTPlatform}} {
		w := t59MicroRequest(t, r, token, "/api/biz/system/microservices/resolve?path="+tc.path)
		var payload struct {
			Data struct {
				ID      micro.ServiceID `json:"id"`
				Matched bool            `json:"matchedPrefix"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || payload.Data.ID != tc.id || !payload.Data.Matched {
			t.Fatalf("path=%s 响应=%s", tc.path, w.Body.String())
		}
	}
}
