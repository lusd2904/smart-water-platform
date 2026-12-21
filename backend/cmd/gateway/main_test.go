package main

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/micro"
)

func newTestDownstream(t *testing.T, name string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if strings.Contains(r.URL.Path, "/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "data: "+name+"\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		}
		w.Header().Set("X-Downstream", name)
		_, _ = io.WriteString(w, name+":"+r.Header.Get("Cookie")+":"+r.Header.Get("X-Request-ID"))
	}))
}

func TestGatewayRoutesHeadersSSEAndIsolation(t *testing.T) {
	supply := newTestDownstream(t, "supply")
	defer supply.Close()
	wwtp := newTestDownstream(t, "wwtp")
	defer wwtp.Close()
	g := NewGateway(map[micro.ServiceID]string{micro.ServiceSupply: supply.URL, micro.ServiceWWTP: wwtp.URL}, time.Hour, log.New(io.Discard, "", 0))
	server := httptest.NewServer(g)
	defer server.Close()

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/supply/overview", nil)
	req.Header.Set("Cookie", "sw_session=test")
	req.Header.Set("X-Request-ID", "request-123")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "supply:sw_session=test:request-123") {
		t.Fatalf("supply response: %d %s", resp.StatusCode, body)
	}

	resp, err = http.Get(server.URL + "/api/wwtp/stream")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" || !strings.Contains(string(body), "data: wwtp") {
		t.Fatalf("sse response: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}

	wwtp.Close()
	resp, err = http.Get(server.URL + "/api/wwtp/overview")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "wwtp") {
		t.Fatalf("isolated failure: %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get(server.URL + "/api/supply/overview")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("supply affected by wwtp failure: %d", resp.StatusCode)
	}
}

func TestGatewayServicesAndSanitizedLogging(t *testing.T) {
	supply := newTestDownstream(t, "supply")
	defer supply.Close()
	var logs strings.Builder
	g := NewGateway(map[micro.ServiceID]string{micro.ServiceSupply: supply.URL}, time.Hour, log.New(&logs, "", 0))
	g.refreshHealth(t.Context())
	server := httptest.NewServer(g)
	defer server.Close()
	resp, err := http.Get(server.URL + "/api/gateway/services")
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	services, ok := payload["services"].([]any)
	if !ok || len(services) != 13 {
		t.Fatalf("service topology count = %v", payload["services"])
	}
	resp, err = http.Get(server.URL + "/api/supply/overview?token=secret&safe=ok")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if strings.Contains(logs.String(), "secret") || !strings.Contains(logs.String(), "[REDACTED]") {
		t.Fatalf("sensitive query leaked in logs: %q", logs.String())
	}
}

func TestGatewayOverwritesUntrustedForwardingHeaders(t *testing.T) {
	got := make(chan http.Header, 1)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- r.Header.Clone(); w.WriteHeader(http.StatusOK) }))
	defer downstream.Close()
	g := NewGateway(map[micro.ServiceID]string{micro.ServiceSupply: downstream.URL}, time.Hour, log.New(io.Discard, "", 0))
	req := httptest.NewRequest(http.MethodGet, "http://gateway/api/supply/test", nil)
	req.RemoteAddr = net.JoinHostPort("2001:db8::1", "4567")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("X-Real-IP", "5.6.7.8")
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("网关状态=%d", w.Code)
	}
	forwarded := <-got
	if forwarded.Get("X-Forwarded-For") != "2001:db8::1" || forwarded.Get("X-Real-IP") != "2001:db8::1" || forwarded.Get("X-Forwarded-Proto") != "http" {
		t.Fatalf("转发头未按真实连接重写：%v", forwarded)
	}
}
