package publicopen

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestSlidingLimiter_WindowExpireAndSweep(t *testing.T) {
	l := NewSlidingLimiter(2, time.Minute)
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	if !l.Allow("10.0.0.1", base) {
		t.Fatal("第 1 次请求应放行")
	}
	if !l.Allow("10.0.0.1", base.Add(10*time.Second)) {
		t.Fatal("第 2 次请求应放行")
	}
	if l.Allow("10.0.0.1", base.Add(20*time.Second)) {
		t.Fatal("窗口内第 3 次请求应被限流")
	}
	// 其他 IP 不受影响
	if !l.Allow("10.0.0.2", base.Add(20*time.Second)) {
		t.Fatal("不同 IP 不应相互干扰")
	}

	// 第 1 条记录满 1 分钟后过期，应恢复放行
	if !l.Allow("10.0.0.1", base.Add(time.Minute)) {
		t.Fatal("窗口滑动过期后应恢复放行")
	}
	if l.Allow("10.0.0.1", base.Add(time.Minute+time.Second)) {
		t.Fatal("第 2 条记录尚未过期时再次请求应被限流")
	}

	// 推进超过一个完整窗口，应触发过期 key 清理
	afterSweep := base.Add(3 * time.Minute)
	if !l.Allow("10.0.0.3", afterSweep) {
		t.Fatal("清理后新 IP 请求应放行")
	}
	l.mu.Lock()
	_, exists1 := l.m["10.0.0.1"]
	_, exists2 := l.m["10.0.0.2"]
	l.mu.Unlock()
	if exists1 || exists2 {
		t.Fatalf("过期 key 应被 sweep 清理: exists1=%v exists2=%v", exists1, exists2)
	}
}

func TestSlidingLimiter_Concurrent(t *testing.T) {
	l := NewSlidingLimiter(10, time.Minute)
	now := time.Now()
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Allow("concurrent-ip", now) {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Fatalf("并发 50 次请求限额 10，实际放行 %d", got)
	}
}

func TestRateLimitMiddleware_PerIPAndGlobal(t *testing.T) {
	t.Run("单 IP 限流返回 429 与 Retry-After", func(t *testing.T) {
		r := gin.New()
		r.GET("/q", RateLimitMiddleware(NewSlidingLimiter(2, time.Minute), nil, "查询过于频繁，请稍后再试"), func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		for i := 0; i < 2; i++ {
			req := httptest.NewRequest(http.MethodGet, "/q", nil)
			req.RemoteAddr = "192.0.2.1:12345"
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("第 %d 次请求期望 200，实际 %d", i+1, w.Code)
			}
		}

		req := httptest.NewRequest(http.MethodGet, "/q", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("超限请求期望 429，实际 %d", w.Code)
		}
		if got := w.Header().Get("Retry-After"); got != "60" {
			t.Fatalf("Retry-After 期望 60，实际 %q", got)
		}
		if !strings.Contains(w.Body.String(), "查询过于频繁，请稍后再试") {
			t.Fatalf("响应体未包含预期提示: %s", w.Body.String())
		}
	})

	t.Run("全局限流返回 429", func(t *testing.T) {
		r := gin.New()
		perIP := NewSlidingLimiter(5, time.Minute)
		global := NewSlidingLimiter(2, time.Minute)
		r.POST("/s", RateLimitMiddleware(perIP, global, "提交过于频繁，请稍后再试"), func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		ips := []string{"192.0.2.10:1", "192.0.2.11:1", "192.0.2.12:1"}
		for i, ip := range ips {
			req := httptest.NewRequest(http.MethodPost, "/s", nil)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			want := http.StatusOK
			if i == 2 {
				want = http.StatusTooManyRequests
			}
			if w.Code != want {
				t.Fatalf("IP %s 期望状态码 %d，实际 %d", ip, want, w.Code)
			}
			if i == 2 && !strings.Contains(w.Body.String(), "提交过于频繁，请稍后再试") {
				t.Fatalf("全局限流响应体未包含预期提示: %s", w.Body.String())
			}
		}
	})
}

func TestBodyLimitMiddleware(t *testing.T) {
	r := gin.New()
	r.POST("/upload", BodyLimitMiddleware(16), func(c *gin.Context) {
		b, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.String(http.StatusRequestEntityTooLarge, "read_limited")
			return
		}
		c.String(http.StatusOK, "%d", len(b))
	})

	// 正常大小
	reqOK := httptest.NewRequest(http.MethodPost, "/upload", bytes.NewBufferString("1234567890"))
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK || wOK.Body.String() != "10" {
		t.Fatalf("正常请求期望 200/10，实际 %d/%q", wOK.Code, wOK.Body.String())
	}

	// ContentLength 超限直接返回 413 与原提示
	reqBig := httptest.NewRequest(http.MethodPost, "/upload", bytes.NewBufferString(strings.Repeat("a", 32)))
	wBig := httptest.NewRecorder()
	r.ServeHTTP(wBig, reqBig)
	if wBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超限请求期望 413，实际 %d", wBig.Code)
	}
	if !strings.Contains(wBig.Body.String(), "请求内容过长") {
		t.Fatalf("响应体未包含预期提示: %s", wBig.Body.String())
	}

	// ContentLength 未知（-1）时依赖 MaxBytesReader 拦截读取
	reqChunked := httptest.NewRequest(http.MethodPost, "/upload", bytes.NewBufferString(strings.Repeat("b", 32)))
	reqChunked.ContentLength = -1
	wChunked := httptest.NewRecorder()
	r.ServeHTTP(wChunked, reqChunked)
	if wChunked.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("未知长度超限流期望 413，实际 %d", wChunked.Code)
	}
}

func TestMatchPhoneLast4(t *testing.T) {
	cases := []struct {
		name   string
		stored string
		input  string
		want   bool
	}{
		{"完全匹配", "13800138000", "8000", true},
		{"刚好四位匹配", "1234", "1234", true},
		{"不匹配", "13800138000", "8001", false},
		{"存储号码过短", "123", "0123", false},
		{"存储号码为空", "", "0000", false},
		{"输入少于四位", "13800138000", "800", false},
		{"输入多于四位", "13800138000", "38000", false},
		{"输入含非数字", "13800138000", "800a", false},
		{"输入为空", "13800138000", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchPhoneLast4(tc.stored, tc.input); got != tc.want {
				t.Fatalf("MatchPhoneLast4(%q, %q) = %v，期望 %v", tc.stored, tc.input, got, tc.want)
			}
		})
	}
}

func TestMaskPhone(t *testing.T) {
	cases := []struct {
		phone string
		want  string
	}{
		{"13800138000", "138****8000"},
		{"1234567", "123****4567"},
		{"123456", "****"},
		{"", "****"},
	}
	for _, tc := range cases {
		if got := MaskPhone(tc.phone); got != tc.want {
			t.Fatalf("MaskPhone(%q) = %q，期望 %q", tc.phone, got, tc.want)
		}
	}
}
