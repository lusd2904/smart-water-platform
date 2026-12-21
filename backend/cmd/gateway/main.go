package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"swplatform/internal/micro"
	"swplatform/internal/middleware"
)

const unavailableMessage = "微服务暂时不可用，请稍后重试"

// Gateway 是统一 API 网关及其下游健康探针。
type Gateway struct {
	mu       sync.RWMutex
	targets  map[micro.ServiceID]string
	proxies  map[micro.ServiceID]*httputil.ReverseProxy
	streams  map[micro.ServiceID]*httputil.ReverseProxy
	health   *micro.HealthRegistry
	client   *http.Client
	interval time.Duration
	logger   *log.Logger
}

func NewGateway(targets map[micro.ServiceID]string, interval time.Duration, logger *log.Logger) *Gateway {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	if logger == nil {
		logger = log.New(os.Stderr, "[gateway] ", log.LstdFlags)
	}
	g := &Gateway{targets: make(map[micro.ServiceID]string), proxies: make(map[micro.ServiceID]*httputil.ReverseProxy), streams: make(map[micro.ServiceID]*httputil.ReverseProxy), health: micro.NewHealthRegistry(), client: &http.Client{Timeout: 3 * time.Second}, interval: interval, logger: logger}
	for _, spec := range micro.AllServices() {
		target := strings.TrimRight(targets[spec.ID], "/")
		g.targets[spec.ID] = target
		g.health.Set(micro.ServiceHealth{ID: spec.ID, Name: spec.Name, Target: target, Status: statusForTarget(target)})
		if target != "" {
			if proxy, err := g.newProxy(spec, target); err == nil {
				g.proxies[spec.ID] = proxy
			}
			if stream, err := g.newProxy(spec, target); err == nil {
				stream.FlushInterval = -1
				g.streams[spec.ID] = stream
			}
		}
	}
	return g
}

func statusForTarget(target string) string {
	if strings.TrimSpace(target) == "" {
		return "unconfigured"
	}
	return "degraded"
}

func (g *Gateway) newProxy(spec micro.ServiceSpec, rawTarget string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(rawTarget)
	if err != nil || target.Scheme == "" || target.Host == "" {
		if err == nil {
			err = errors.New("target must include scheme and host")
		}
		return nil, err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	originalDirector := proxy.Director
	proxy.Director = func(r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = newRequestID()
		}
		originalDirector(r)
		r.Header.Set("X-Request-ID", requestID)
		r.Header.Set("X-Forwarded-Proto", forwardedProto(r))
		r.Header.Set("X-Real-IP", realIP(r))
		if prior := r.Header.Get("X-Forwarded-For"); prior != "" {
			r.Header.Set("X-Forwarded-For", prior+", "+realIP(r))
		} else {
			r.Header.Set("X-Forwarded-For", realIP(r))
		}
		if cookie := r.Header.Get("Cookie"); cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if auth := r.Header.Get("Authorization"); auth != "" {
			r.Header.Set("Authorization", auth)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		g.logger.Printf("service=%s proxy error: %v", spec.ID, err)
		writeUnavailable(w, spec.ID)
	}
	return proxy, nil
}

func newRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

func forwardedProto(r *http.Request) string {
	if value := r.Header.Get("X-Forwarded-Proto"); value != "" {
		return value
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

func realIP(r *http.Request) string {
	if host, _, ok := strings.Cut(r.RemoteAddr, ":"); ok && strings.Count(r.RemoteAddr, ":") == 1 {
		return host
	}
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	return r.RemoteAddr
}

func writeUnavailable(w http.ResponseWriter, id micro.ServiceID) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 503, "msg": unavailableMessage, "data": map[string]string{"service": string(id)}})
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" || r.URL.Path == "/api/healthz" {
		g.writeHealth(w)
		return
	}
	if r.URL.Path == "/api/gateway/services" {
		g.writeServices(w)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/internal/v1/") {
		spec := micro.RouteOwnership(r.URL.Path)
		g.proxyRequest(w, r, spec)
		return
	}
	g.proxyRequest(w, r, micro.DefaultFallbackService())
}

func (g *Gateway) proxyRequest(w http.ResponseWriter, r *http.Request, spec micro.ServiceSpec) {
	g.mu.RLock()
	proxy := g.proxies[spec.ID]
	if strings.Contains(r.URL.Path, "/stream") || strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream") {
		proxy = g.streams[spec.ID]
	}
	g.mu.RUnlock()
	if proxy == nil {
		writeUnavailable(w, spec.ID)
		return
	}
	g.logger.Printf("%s %s service=%s", r.Method, middleware.SanitizeQueryPath(r.URL.Path, r.URL.RawQuery), spec.ID)
	proxy.ServeHTTP(w, r)
}

func (g *Gateway) writeHealth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "up", "service": "gateway"})
}

func (g *Gateway) writeServices(w http.ResponseWriter) {
	type serviceView struct {
		micro.ServiceSpec
		Target string              `json:"target"`
		Health micro.ServiceHealth `json:"health"`
	}
	views := make([]serviceView, 0, len(micro.AllServices()))
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, spec := range micro.AllServices() {
		h, _ := g.health.Get(spec.ID)
		views = append(views, serviceView{ServiceSpec: spec, Target: g.targets[spec.ID], Health: h})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"services": views})
}

func (g *Gateway) refreshHealth(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, spec := range micro.AllServices() {
		g.mu.RLock()
		target := g.targets[spec.ID]
		g.mu.RUnlock()
		health := micro.ServiceHealth{ID: spec.ID, Name: spec.Name, Target: target, LastChecked: time.Now()}
		if target == "" {
			health.Status = "unconfigured"
			g.health.Set(health)
			continue
		}
		start := time.Now()
		requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target+spec.HealthPath, nil)
		if err == nil {
			resp, requestErr := g.client.Do(req)
			if requestErr == nil {
				health.HTTPStatus = resp.StatusCode
				health.LatencyMs = time.Since(start).Milliseconds()
				health.Status = "down"
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					health.Status = "up"
					health.Ready = true
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			} else {
				health.Status = "down"
				health.Error = requestErr.Error()
				health.LatencyMs = time.Since(start).Milliseconds()
			}
		} else {
			health.Status = "down"
			health.Error = err.Error()
		}
		cancel()
		readyReq, readyErr := http.NewRequestWithContext(ctx, http.MethodGet, target+spec.ReadyPath, nil)
		if readyErr == nil {
			readyResp, requestErr := g.client.Do(readyReq)
			if requestErr == nil {
				health.Ready = readyResp.StatusCode >= 200 && readyResp.StatusCode < 300
				if !health.Ready && health.Status == "up" {
					health.Status = "degraded"
				}
				_, _ = io.Copy(io.Discard, readyResp.Body)
				_ = readyResp.Body.Close()
			}
		}
		g.health.Set(health)
	}
}

func (g *Gateway) startHealthLoop(ctx context.Context) {
	g.refreshHealth(ctx)
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.refreshHealth(ctx)
		}
	}
}

func gatewayInterval() time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SW_GATEWAY_HEALTH_INTERVAL_SECONDS")))
	if err != nil || seconds <= 0 {
		return 15 * time.Second
	}
	return time.Duration(seconds) * time.Second
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	targets := micro.LoadTargetsFromEnv(nil)
	if len(targets) == 0 {
		// 网关可在无下游配置时启动，以便健康检查和配置发现仍可用。
		targets = make(map[micro.ServiceID]string)
	}
	gateway := NewGateway(targets, gatewayInterval(), nil)
	go gateway.startHealthLoop(ctx)
	addr := strings.TrimSpace(os.Getenv("SW_GATEWAY_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	server := &http.Server{Addr: addr, Handler: gateway, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 0, IdleTimeout: 120 * time.Second}
	gateway.logger.Printf("listening on %s", addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		gateway.logger.Printf("server stopped: %v", err)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
}
