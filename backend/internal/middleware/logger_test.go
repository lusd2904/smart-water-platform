package middleware

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSanitizeQueryPath(t *testing.T) {
	const sentinel = "SENSITIVE_TOKEN_SENTINEL"

	tests := []struct {
		name     string
		rawPath  string
		rawQuery string
		want     string
	}{
		{
			name:     "无query原样返回路径",
			rawPath:  "/api/healthz",
			rawQuery: "",
			want:     "/api/healthz",
		},
		{
			name:     "普通业务参数原样保留",
			rawPath:  "/api/biz/cockpit",
			rawQuery: "preset=this_month&groupBy=process",
			want:     "/api/biz/cockpit?preset=this_month&groupBy=process",
		},
		{
			name:     "大小写混合与前后空白键名脱敏且保留顺序",
			rawPath:  "/api/tiles/1/2/3.png",
			rawQuery: "preset=this_month&Token=" + sentinel + "&API_KEY=" + sentinel + "&%20Password%20=" + sentinel + "&groupBy=process",
			want:     "/api/tiles/1/2/3.png?preset=this_month&Token=[REDACTED]&API_KEY=[REDACTED]&%20Password%20=[REDACTED]&groupBy=process",
		},
		{
			name:     "同名多值全部脱敏",
			rawPath:  "/api/stream",
			rawQuery: "token=" + sentinel + "_1&token=" + sentinel + "_2&room=main",
			want:     "/api/stream?token=[REDACTED]&token=[REDACTED]&room=main",
		},
		{
			name:     "URL编码键名与值脱敏且不编码REDACTED",
			rawPath:  "/api/auth",
			rawQuery: "%74oken=" + sentinel + "%20abc&access_token=a%2Bb%3Dc&sig=dead%2Fbeef",
			want:     "/api/auth?%74oken=[REDACTED]&access_token=[REDACTED]&sig=[REDACTED]",
		},
		{
			name:     "畸形percent编码与分号分隔query正则兜底脱敏",
			rawPath:  "/api/malformed",
			rawQuery: "bad=%ZZ&token=" + sentinel + "&a=1;password=" + sentinel + ";secret=" + sentinel,
			want:     "/api/malformed?bad=%ZZ&token=[REDACTED]&a=1;password=[REDACTED];secret=[REDACTED]",
		},
		{
			name:     "无等号参数与空值敏感参数",
			rawPath:  "/api/edge",
			rawQuery: "flag&token=&secret",
			want:     "/api/edge?flag&token=[REDACTED]&secret",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeQueryPath(tc.rawPath, tc.rawQuery)
			if got != tc.want {
				t.Fatalf("SanitizeQueryPath(%q, %q) = %q, 期望 %q", tc.rawPath, tc.rawQuery, got, tc.want)
			}
			if strings.Contains(got, sentinel) {
				t.Fatalf("脱敏结果仍包含哨兵值 %q: %q", sentinel, got)
			}
			if strings.Contains(got, "%5BREDACTED%5D") {
				t.Fatalf("脱敏结果不得将 [REDACTED] URL 编码: %q", got)
			}
		})
	}
}

func TestSanitizeQueryPath_AllSensitiveKeys(t *testing.T) {
	const sentinel = "SENSITIVE_TOKEN_SENTINEL"
	keys := []string{
		"token", "access_token", "refresh_token", "id_token",
		"auth", "authorization", "password", "passwd", "pwd",
		"secret", "api_key", "apikey", "key", "cookie",
		"session", "sig", "signature",
	}
	for _, k := range keys {
		got := SanitizeQueryPath("/api/check", k+"="+sentinel+"&preset=this_month")
		want := "/api/check?" + k + "=[REDACTED]&preset=this_month"
		if got != want {
			t.Fatalf("键 %q 脱敏结果 = %q, 期望 %q", k, got, want)
		}
	}
}

func TestSanitizedLoggerWithWriter_GinRoute(t *testing.T) {
	const sentinel = "SENSITIVE_TOKEN_SENTINEL"
	gin.SetMode(gin.TestMode)

	var buf bytes.Buffer
	r := gin.New()
	r.Use(SanitizedLoggerWithWriter(&buf))
	r.GET("/api/test/resource", func(c *gin.Context) {
		_ = c.Error(errors.New("私有测试错误"))
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/test/resource?preset=this_month&token="+sentinel+"&api_key="+sentinel, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("期望状态码 200，实际 %d", rec.Code)
	}
	logOut := buf.String()
	if strings.Contains(logOut, sentinel) {
		t.Fatalf("访问日志泄漏哨兵值 %q: %s", sentinel, logOut)
	}
	if strings.Contains(logOut, "%5BREDACTED%5D") {
		t.Fatalf("访问日志不应 URL 编码 [REDACTED]: %s", logOut)
	}
	for _, want := range []string{"[GIN]", " | 200 | ", "GET", "preset=this_month", "token=[REDACTED]", "api_key=[REDACTED]", "私有测试错误"} {
		if !strings.Contains(logOut, want) {
			t.Fatalf("访问日志缺少期望内容 %q: %s", want, logOut)
		}
	}
}

func TestSanitizedLogger_DefaultNotNil(t *testing.T) {
	if h := SanitizedLogger(); h == nil {
		t.Fatal("SanitizedLogger() 不应返回 nil")
	}
	if h := SanitizedLoggerWithWriter(nil); h == nil {
		t.Fatal("SanitizedLoggerWithWriter(nil) 不应返回 nil")
	}
}
