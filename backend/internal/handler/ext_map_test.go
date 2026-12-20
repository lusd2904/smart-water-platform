package handler

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newTileTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{}
	r.GET("/api/tiles/:z/:x/:y", h.tile)
	return r
}

func TestTileInvalidParams(t *testing.T) {
	r := newTileTestRouter()
	cases := []string{
		"/api/tiles/2/0/0.png",     // z < 3
		"/api/tiles/19/0/0.png",    // z > 18
		"/api/tiles/abc/0/0.png",   // z 非法
		"/api/tiles/3/-1/0.png",    // x < 0
		"/api/tiles/3/0/-1.png",    // y < 0
		"/api/tiles/3/8/0.png",     // x >= 2^3
		"/api/tiles/3/0/8.png",     // y >= 2^3
		"/api/tiles/3/1/notnumpng", // y 非法
	}
	for _, path := range cases {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("路径 %s 预期返回 400，实际返回 %d", path, w.Code)
		}
	}
}

func TestTileCacheHitNoUpstream(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("unexpected-upstream"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	cached := []byte("cached-png-bytes")
	fp := filepath.Join(dir, "10", "5", "6.png")
	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fp, cached, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SW_TILE_CACHE", dir)
	t.Setenv("SW_TILE_URL", srv.URL+"/{z}/{x}/{y}.png")

	r := newTileTestRouter()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/tiles/10/5/6.png", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("缓存命中预期 200，实际 %d", w.Code)
	}
	if !bytes.Equal(w.Body.Bytes(), cached) {
		t.Fatalf("缓存命中返回内容不符: got=%q want=%q", w.Body.Bytes(), cached)
	}
	if hits.Load() != 0 {
		t.Fatalf("缓存命中不应回源上游，实际回源次数=%d", hits.Load())
	}
}

func TestTileSingleflightCoalesce(t *testing.T) {
	var hits atomic.Int64
	payload := []byte("coalesced-tile-png")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(80 * time.Millisecond)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv("SW_TILE_CACHE", dir)
	t.Setenv("SW_TILE_URL", srv.URL+"/{z}/{x}/{y}.png")

	r := newTileTestRouter()
	const concurrency = 10
	var wg sync.WaitGroup
	wg.Add(concurrency)
	errs := make(chan error, concurrency)

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/tiles/11/100/200.png", nil)
			r.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				errs <- fmt.Errorf("状态码异常: %d body=%s", w.Code, w.Body.String())
				return
			}
			if !bytes.Equal(w.Body.Bytes(), payload) {
				errs <- fmt.Errorf("响应内容异常: got=%q", w.Body.Bytes())
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("10 个并发同瓦片请求应合并为 1 次上游回源，实际=%d", got)
	}
	fp := filepath.Join(dir, "11", "100", "200.png")
	diskBytes, err := os.ReadFile(fp)
	if err != nil {
		t.Fatalf("原子落盘文件不存在: %v", err)
	}
	if !bytes.Equal(diskBytes, payload) {
		t.Fatalf("落盘内容不符: got=%q", diskBytes)
	}
}

func TestTilePruneCache(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-10 * time.Minute)
	// 创建 5 个各 100 字节的瓦片（共 500 字节），上限设 300 字节，目标水位 80% = 240 字节。
	// 应按修改时间从旧到新删除 0、1、2，保留最新的 3、4（共 200 字节）。
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, "12", "1", fmt.Sprintf("%d.png", i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte{byte('a' + i)}, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	pruneTileCache(dir, 300)

	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, "12", "1", fmt.Sprintf("%d.png", i))
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("较旧瓦片 %d.png 应被淘汰，实际 err=%v", i, err)
		}
	}
	for i := 3; i < 5; i++ {
		p := filepath.Join(dir, "12", "1", fmt.Sprintf("%d.png", i))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("最新瓦片 %d.png 应被保留，实际 err=%v", i, err)
		}
	}
}
