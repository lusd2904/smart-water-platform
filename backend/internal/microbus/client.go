package microbus

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	InternalSignHeader  = "X-SW-Internal-Sign"
	InternalTsHeader    = "X-SW-Internal-Ts"
	InternalNonceHeader = "X-SW-Internal-Nonce"
	InternalTimeWindow  = 60 * time.Second
	maxInternalBody     = 4 << 20
)

// InternalToken 返回内部调用签名密钥。
func InternalToken() string { return strings.TrimSpace(os.Getenv("SW_INTERNAL_TOKEN")) }

// SignRequest 对方法、完整请求目标、时间戳、随机编号和正文摘要签名。
// 未传显式密钥时读取环境配置，不提供任何默认密钥。
func SignRequest(req *http.Request, body []byte, tokens ...string) error {
	if req == nil || req.URL == nil {
		return errors.New("内部请求不能为空")
	}
	token := requestToken(tokens)
	if token == "" {
		return errors.New("未配置内部调用密钥")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("生成内部请求编号失败: %w", err)
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set(InternalTsHeader, strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set(InternalNonceHeader, hex.EncodeToString(nonce))
	req.Header.Set(InternalSignHeader, signature(req, body, token))
	return nil
}

var internalReplay = struct {
	sync.Mutex
	entries map[string]int64
}{entries: make(map[string]int64)}

// VerifyRequest 校验时间窗与常量时间签名，成功后消费随机编号防止窗口内重放。
// 重放缓存满时拒绝请求，不驱逐仍在有效期内的记录。
func VerifyRequest(req *http.Request, body []byte, tokens ...string) error {
	if req == nil || req.URL == nil {
		return errors.New("内部请求不能为空")
	}
	token := requestToken(tokens)
	if token == "" {
		return errors.New("未配置内部调用密钥")
	}
	timestamp, err := strconv.ParseInt(req.Header.Get(InternalTsHeader), 10, 64)
	now := time.Now().Unix()
	if err != nil || timestamp < now-60 || timestamp > now+60 {
		return errors.New("内部请求时间戳无效或已超出允许时间窗")
	}
	nonce := req.Header.Get(InternalNonceHeader)
	decoded, err := hex.DecodeString(nonce)
	if err != nil || len(decoded) != 16 {
		return errors.New("内部请求编号无效")
	}
	provided, err := hex.DecodeString(req.Header.Get(InternalSignHeader))
	if err != nil {
		return errors.New("内部请求签名格式无效")
	}
	expected, _ := hex.DecodeString(signature(req, body, token))
	if !hmac.Equal(provided, expected) {
		return errors.New("内部请求签名校验失败")
	}
	internalReplay.Lock()
	defer internalReplay.Unlock()
	for key, expires := range internalReplay.entries {
		if expires < now {
			delete(internalReplay.entries, key)
		}
	}
	// 将密钥和编号一起摘要，隔离密钥轮换后的重放记录。
	keyHash := sha256.Sum256([]byte(token + "\n" + nonce))
	key := hex.EncodeToString(keyHash[:])
	if _, exists := internalReplay.entries[key]; exists {
		return errors.New("内部请求已处理，拒绝重复请求")
	}
	if len(internalReplay.entries) >= 65536 {
		return errors.New("内部请求校验容量已满，请稍后重试")
	}
	internalReplay.entries[key] = timestamp + 60
	return nil
}

func requestToken(tokens []string) string {
	if len(tokens) > 0 {
		return strings.TrimSpace(tokens[0])
	}
	return InternalToken()
}
func signature(req *http.Request, body []byte, token string) string {
	digest := sha256.Sum256(body)
	message := strings.Join([]string{req.Method, req.URL.RequestURI(), req.Header.Get(InternalTsHeader), req.Header.Get(InternalNonceHeader), hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

// ServiceError 携带明确的降级服务，不生成任何业务响应。
type ServiceError struct {
	DegradedServices []string `json:"degradedServices"`
	Reason           string   `json:"reason"`
}

func (e *ServiceError) Error() string { return e.Reason }

type circuitState struct {
	failures  int
	openUntil time.Time
	probing   bool
}

// InternalClient 的公开配置应在并发使用之前设置。
type InternalClient struct {
	HTTPClient   *http.Client
	Token        string
	Timeout      time.Duration
	FailureLimit int
	OpenFor      time.Duration
	mu           sync.Mutex
	states       map[string]*circuitState
}

// NewInternalClient 创建带独立超时和连续失败熔断的内部客户端。
func NewInternalClient(timeout time.Duration) *InternalClient {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &InternalClient{HTTPClient: &http.Client{Timeout: timeout}, Token: InternalToken(), Timeout: timeout, FailureLimit: 3, OpenFor: 5 * time.Second, states: make(map[string]*circuitState)}
}

// Configured 表示调用方已配置签名密钥。
func (c *InternalClient) Configured() bool { return c != nil && strings.TrimSpace(c.Token) != "" }

// Call 执行有界内部请求；熔断恢复阶段仅允许一个探测请求。
func (c *InternalClient) Call(ctx context.Context, service, method, endpoint string, body []byte) ([]byte, error) {
	fail := func(reason string) ([]byte, error) {
		return nil, &ServiceError{DegradedServices: []string{service}, Reason: reason}
	}
	if !c.Configured() {
		return fail("内部调用密钥未配置")
	}
	if strings.TrimSpace(service) == "" {
		return fail("内部服务名称不能为空")
	}
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodPut {
		return fail("内部请求方法不受支持")
	}
	if !c.acquire(service) {
		return fail("内部服务熔断中：" + service)
	}
	success := false
	defer func() { c.complete(service, success) }()
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return fail("内部服务请求地址无效：" + service)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fail("内部服务请求协议无效：" + service)
	}
	if err = SignRequest(req, body, c.Token); err != nil {
		return fail(err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	// 禁止自动跳转，防止内部认证头被转发至其他服务。
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return fail("内部服务不可达或请求超时：" + service)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fail(fmt.Sprintf("内部服务 %s 返回状态码 %d", service, res.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxInternalBody+1))
	if err != nil || len(raw) > maxInternalBody {
		return fail("内部服务响应读取失败或超出大小限制：" + service)
	}
	success = true
	return raw, nil
}

func (c *InternalClient) acquire(service string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.states == nil {
		c.states = make(map[string]*circuitState)
	}
	s := c.states[service]
	if s == nil {
		return true
	}
	if time.Now().Before(s.openUntil) || s.probing {
		return false
	}
	if !s.openUntil.IsZero() {
		s.probing = true
	}
	return true
}
func (c *InternalClient) complete(service string, success bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if success {
		delete(c.states, service)
		return
	}
	s := c.states[service]
	if s == nil {
		s = &circuitState{}
		c.states[service] = s
	}
	s.failures++
	s.probing = false
	limit := c.FailureLimit
	if limit <= 0 {
		limit = 3
	}
	interval := c.OpenFor
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if s.failures >= limit {
		s.openUntil = time.Now().Add(interval)
	}
}

// DegradedServices 返回已发生连续失败或处于熔断恢复阶段的服务。
func (c *InternalClient) DegradedServices() []string {
	out := make([]string, 0)
	if c == nil {
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for name := range c.states {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
