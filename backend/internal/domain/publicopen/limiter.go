// Package publicopen 封装免登录公众服务域（/api/open/*）的滑动窗口限流、请求体限制、
// 手机号后四位常量时间核验与手机号脱敏等纯领域安全原语。
package publicopen

import (
	"crypto/subtle"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

var phone4Re = regexp.MustCompile(`^\d{4}$`)

// SlidingLimiter 并发安全的滑动窗口内存限流器（单实例部署足够；多实例需换成共享存储）。
type SlidingLimiter struct {
	mu    sync.Mutex
	n     int
	win   time.Duration
	m     map[string][]time.Time
	sweep time.Time
}

// NewSlidingLimiter 创建一个在 win 时间窗口内最多允许 n 次请求的限流器。
func NewSlidingLimiter(n int, win time.Duration) *SlidingLimiter {
	return &SlidingLimiter{
		n:   n,
		win: win,
		m:   make(map[string][]time.Time),
	}
}

// Allow 判断给定 key 在 now 时刻是否允许通过；若允许则记录当前时间戳并返回 true。
func (l *SlidingLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.sweep) > l.win {
		for k, ts := range l.m {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= l.win {
				delete(l.m, k)
			}
		}
		l.sweep = now
	}
	ts := l.m[key]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= l.win {
		i++
	}
	ts = ts[i:]
	if len(ts) >= l.n {
		l.m[key] = ts
		return false
	}
	l.m[key] = append(ts, now)
	return true
}

// RateLimitMiddleware 返回结合单 IP 与全局双维度限流的 Gin 中间件；超限返回 HTTP 429 与 Retry-After 头。
func RateLimitMiddleware(perIP, global *SlidingLimiter, msg string) gin.HandlerFunc {
	return func(c *gin.Context) {
		now := time.Now()
		if !perIP.Allow(c.ClientIP(), now) || (global != nil && !global.Allow("*", now)) {
			c.Header("Retry-After", strconv.Itoa(int(perIP.win.Seconds())))
			resp.Fail(c, http.StatusTooManyRequests, msg)
			return
		}
		c.Next()
	}
}

// BodyLimitMiddleware 返回限制请求体字节数的 Gin 中间件；超限返回 HTTP 413。
func BodyLimitMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > maxBytes {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "请求内容过长")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}

// MatchPhoneLast4 使用常量时间算法校验存储手机号后 4 位与用户输入是否一致。
func MatchPhoneLast4(storedPhone, inputLast4 string) bool {
	if len(storedPhone) < 4 || !phone4Re.MatchString(inputLast4) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(storedPhone[len(storedPhone)-4:]), []byte(inputLast4)) == 1
}

// MaskPhone 对手机号进行脱敏展示，保留前 3 位与后 4 位；长度不足 7 位统一返回 "****"。
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return "****"
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
