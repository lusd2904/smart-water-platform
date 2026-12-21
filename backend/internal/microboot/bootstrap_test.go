package microboot

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"swplatform/internal/micro"

	"github.com/gin-gonic/gin"
)

func TestDomainIsolationMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{name: "owned", path: "/api/auth/login", wantStatus: http.StatusOK},
		{name: "cross domain", path: "/api/supply/orders", wantStatus: http.StatusNotFound, wantBody: "service\":\"auth-work"},
		{name: "healthz", path: "/healthz", wantStatus: http.StatusOK},
		{name: "readyz", path: "/readyz", wantStatus: http.StatusOK},
		{name: "api healthz", path: "/api/healthz", wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			r.Use(DomainIsolationMiddleware(micro.ServiceAuthWork))
			r.Any("/*path", func(c *gin.Context) { c.Status(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			res := httptest.NewRecorder()
			r.ServeHTTP(res, req)
			if res.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", res.Code, tt.wantStatus, res.Body.String())
			}
			if tt.wantBody != "" && !strings.Contains(res.Body.String(), tt.wantBody) {
				t.Fatalf("body %q does not contain %q", res.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestGoServiceSpecs(t *testing.T) {
	count := 0
	for _, spec := range micro.AllServices() {
		if spec.TechStack != "go" {
			continue
		}
		count++
		if spec.DefaultPort < 1 || spec.DefaultPort > 65535 {
			t.Fatalf("service %s has invalid port %d", spec.ID, spec.DefaultPort)
		}
		if got, ok := micro.GetService(spec.ID); !ok || got.DefaultPort != spec.DefaultPort {
			t.Fatalf("service %s cannot be resolved", spec.ID)
		}
	}
	if count != 12 {
		t.Fatalf("Go service count = %d, want 12", count)
	}
}
