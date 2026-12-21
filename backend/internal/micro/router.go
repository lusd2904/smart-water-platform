package micro

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

func RouteOwnership(path string) ServiceSpec {
	best := DefaultFallbackService()
	bestLen := -1
	for _, spec := range serviceCatalog {
		for _, prefix := range spec.Prefixes {
			if pathBoundaryMatch(path, prefix) && len(prefix) > bestLen {
				best, bestLen = spec, len(prefix)
			}
		}
	}
	return best
}

func pathBoundaryMatch(path, prefix string) bool {
	if prefix == "" || path == prefix {
		return prefix != ""
	}
	return strings.HasPrefix(path, prefix) && strings.HasPrefix(path[len(prefix):], "/")
}

// ServiceHealth 是服务探活快照。
type ServiceHealth struct {
	ID          ServiceID `json:"id"`
	Name        string    `json:"name"`
	Target      string    `json:"target"`
	Status      string    `json:"status"` // up|degraded|down|unconfigured
	HTTPStatus  int       `json:"httpStatus"`
	LatencyMs   int64     `json:"latencyMs"`
	Ready       bool      `json:"ready"`
	LastChecked time.Time `json:"lastChecked"`
	Error       string    `json:"error,omitempty"`
}

// HealthRegistry 以服务 ID 保存线程安全的最新健康快照。
type HealthRegistry struct {
	mu      sync.RWMutex
	entries map[ServiceID]ServiceHealth
}

func NewHealthRegistry() *HealthRegistry {
	return &HealthRegistry{entries: make(map[ServiceID]ServiceHealth)}
}

func (r *HealthRegistry) Set(health ServiceHealth) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.entries == nil {
		r.entries = make(map[ServiceID]ServiceHealth)
	}
	r.entries[health.ID] = health
	r.mu.Unlock()
}

func (r *HealthRegistry) Get(id ServiceID) (ServiceHealth, bool) {
	if r == nil {
		return ServiceHealth{}, false
	}
	r.mu.RLock()
	h, ok := r.entries[id]
	r.mu.RUnlock()
	return h, ok
}

func (r *HealthRegistry) Snapshot() []ServiceHealth {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	out := make([]ServiceHealth, 0, len(r.entries))
	for _, spec := range serviceCatalog {
		if h, ok := r.entries[spec.ID]; ok {
			out = append(out, h)
		}
	}
	r.mu.RUnlock()
	return out
}

// RunServiceHTTP 启动一个带统一探针和优雅停机语义的服务 HTTP 运行器。
func RunServiceHTTP(ctx context.Context, spec ServiceSpec, addr string, handler http.Handler) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "up", "service": spec.ID})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ready", "service": spec.ID})
	})
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(spec)
	})
	mux.Handle("/", handler)
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	case <-stop:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return err
	}
	err := <-serveErr
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
