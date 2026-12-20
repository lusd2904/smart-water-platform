package middleware

import (
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const redactedValue = "[REDACTED]"

var sensitiveQueryKeys = map[string]struct{}{
	"token":         {},
	"access_token":  {},
	"refresh_token": {},
	"id_token":      {},
	"auth":          {},
	"authorization": {},
	"password":      {},
	"passwd":        {},
	"pwd":           {},
	"secret":        {},
	"api_key":       {},
	"apikey":        {},
	"key":           {},
	"cookie":        {},
	"session":       {},
	"sig":           {},
	"signature":     {},
}

var sensitiveQueryFallbackRe = regexp.MustCompile(`(?i)(^|[&;\s])(\s*(?:token|access_token|refresh_token|id_token|auth|authorization|password|passwd|pwd|secret|api_key|apikey|key|cookie|session|sig|signature)\s*=)([^&;]*)`)

func isSensitiveQueryKey(rawKey string) bool {
	if _, ok := sensitiveQueryKeys[strings.ToLower(strings.TrimSpace(rawKey))]; ok {
		return true
	}
	if decoded, err := url.QueryUnescape(rawKey); err == nil {
		if _, ok := sensitiveQueryKeys[strings.ToLower(strings.TrimSpace(decoded))]; ok {
			return true
		}
	}
	return false
}

// SanitizeQueryPath 对请求路径中的敏感查询参数值进行脱敏，保留原始参数顺序与键名，
// 并直接输出 [REDACTED]（不做 URL 编码），避免凭证泄露至访问日志。
func SanitizeQueryPath(rawPath, rawQuery string) string {
	if rawQuery == "" {
		return rawPath
	}
	parts := strings.Split(rawQuery, "&")
	out := make([]string, len(parts))
	for i, seg := range parts {
		if seg == "" {
			out[i] = ""
			continue
		}
		rawKey, rawVal, hasEq := strings.Cut(seg, "=")
		if !hasEq {
			out[i] = seg
			continue
		}
		if isSensitiveQueryKey(rawKey) {
			out[i] = rawKey + "=" + redactedValue
			continue
		}
		// 兼容异常分号分隔参数（如 a=1;token=xxx），避免 url.ParseQuery 报错时漏脱敏。
		if strings.Contains(rawVal, ";") {
			out[i] = sensitiveQueryFallbackRe.ReplaceAllString(seg, "${1}${2}"+redactedValue)
			continue
		}
		out[i] = seg
	}
	sanitized := strings.Join(out, "&")
	if _, err := url.ParseQuery(rawQuery); err != nil {
		sanitized = sensitiveQueryFallbackRe.ReplaceAllString(sanitized, "${1}${2}"+redactedValue)
	}
	return rawPath + "?" + sanitized
}

// SanitizedLogger 返回输出到 gin.DefaultWriter 的敏感参数脱敏访问日志中间件。
func SanitizedLogger() gin.HandlerFunc {
	return SanitizedLoggerWithWriter(gin.DefaultWriter)
}

// SanitizedLoggerWithWriter 返回输出到指定 Writer 的敏感参数脱敏访问日志中间件。
// 日志格式对齐 Gin 标准访问日志格式，并在存在私有错误时追加错误详情。
func SanitizedLoggerWithWriter(out io.Writer) gin.HandlerFunc {
	if out == nil {
		out = gin.DefaultWriter
	}
	return func(c *gin.Context) {
		start := time.Now()
		rawPath := c.Request.URL.Path
		rawQuery := c.Request.URL.RawQuery

		c.Next()

		end := time.Now()
		latency := end.Sub(start)
		if latency > time.Minute {
			latency = latency.Truncate(time.Second)
		}
		clientIP := c.ClientIP()
		method := c.Request.Method
		statusCode := c.Writer.Status()
		sanitizedPath := SanitizeQueryPath(rawPath, rawQuery)
		errorMessage := c.Errors.ByType(gin.ErrorTypePrivate).String()

		_, _ = fmt.Fprintf(out, "[GIN] %s | %3d | %13v | %15s | %-7s %q\n%s",
			end.Format("2006/01/02 - 15:04:05"),
			statusCode,
			latency,
			clientIP,
			method,
			sanitizedPath,
			errorMessage,
		)
	}
}
