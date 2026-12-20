package handler

// ext_map.go 底图瓦片代理（公共）：浏览器只访问本系统 /api/tiles，由后端拉取高德瓦片并落盘缓存。
// 作用：①内网/受限网络下浏览器无法直连互联网时仍可显示底图；②缓存后可离线演示。
// 配置：SW_TILE_URL（上游模板，含 {s}{x}{y}{z}），SW_TILE_CACHE（缓存目录，默认 ./tile_cache），
// SW_TILE_CACHE_MAX_MB（磁盘缓存上限，默认 256MB，超限按最旧修改时间淘汰至 80% 水位）。

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	tileMaxConcurrent     = 12
	tileSemTimeout        = 3 * time.Second
	tilePruneInterval     = 64
	tileDefaultCacheMaxMB = 256
)

var (
	tileClient = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConnsPerHost: 16}}
	tileSem    = make(chan struct{}, tileMaxConcurrent)

	tileSF         = &tileGroup{calls: make(map[string]*tileCall)}
	tileWriteCount atomic.Uint64
	tilePruneMu    sync.Mutex
)

type tileResult struct {
	data   []byte
	ct     string
	status int
	msg    string
}

type tileCall struct {
	done chan struct{}
	res  tileResult
}

type tileGroup struct {
	mu    sync.Mutex
	calls map[string]*tileCall
}

// startOrJoin 合并同一瓦片键的并发回源请求，返回飞行中调用句柄与是否为首个发起者。
func (g *tileGroup) startOrJoin(key string) (*tileCall, bool) {
	g.mu.Lock()
	if existing, ok := g.calls[key]; ok {
		g.mu.Unlock()
		return existing, false
	}
	call := &tileCall{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()
	return call, true
}

func (g *tileGroup) finish(key string, call *tileCall, res tileResult) {
	call.res = res
	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()
	close(call.done)
}

func tileCacheMaxBytes() int64 {
	raw := strings.TrimSpace(os.Getenv("SW_TILE_CACHE_MAX_MB"))
	if raw == "" {
		return int64(tileDefaultCacheMaxMB) << 20
	}
	mb, err := strconv.Atoi(raw)
	if err != nil || mb <= 0 {
		return int64(tileDefaultCacheMaxMB) << 20
	}
	return int64(mb) << 20
}

func writeTileAtomic(fp string, data []byte) error {
	dir := filepath.Dir(fp)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tile-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, fp); err != nil {
		return err
	}
	cleanup = false
	return nil
}

type cachedTileFile struct {
	path    string
	size    int64
	modTime time.Time
}

// pruneTileCache 按文件修改时间从旧到新清理瓦片缓存至 maxBytes 的 80% 水位；互斥锁防重入。
func pruneTileCache(dir string, maxBytes int64) {
	if maxBytes <= 0 || dir == "" {
		return
	}
	if !tilePruneMu.TryLock() {
		return
	}
	defer tilePruneMu.Unlock()

	var files []cachedTileFile
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".tile-") && strings.HasSuffix(name, ".tmp") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		sz := info.Size()
		total += sz
		files = append(files, cachedTileFile{path: path, size: sz, modTime: info.ModTime()})
		return nil
	})
	if err != nil || total <= maxBytes {
		return
	}

	target := maxBytes * 80 / 100
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.Before(files[j].modTime)
		}
		return files[i].path < files[j].path
	})
	for _, f := range files {
		if total <= target {
			break
		}
		if rmErr := os.Remove(f.path); rmErr == nil {
			total -= f.size
		}
	}
}

func fetchAndCacheTile(dir, fp, u string) tileResult {
	timer := time.NewTimer(tileSemTimeout)
	select {
	case tileSem <- struct{}{}:
		timer.Stop()
		defer func() { <-tileSem }()
	case <-timer.C:
		return tileResult{status: http.StatusServiceUnavailable, msg: "瓦片上游并发繁忙，请稍后重试"}
	}

	resp, err := tileClient.Get(u)
	if err != nil {
		return tileResult{status: http.StatusBadGateway, msg: "瓦片上游请求失败"}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || resp.StatusCode != http.StatusOK || len(b) == 0 {
		return tileResult{status: http.StatusBadGateway, msg: fmt.Sprintf("tile upstream %d", resp.StatusCode)}
	}
	if err := writeTileAtomic(fp, b); err == nil {
		if tileWriteCount.Add(1)%tilePruneInterval == 0 {
			maxBytes := tileCacheMaxBytes()
			go pruneTileCache(dir, maxBytes)
		}
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/png"
	}
	return tileResult{data: b, ct: ct, status: http.StatusOK}
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/tiles/:z/:x/:y", h.tile)
	})
}

func (h *H) tile(c *gin.Context) {
	z, e1 := strconv.Atoi(c.Param("z"))
	x, e2 := strconv.Atoi(c.Param("x"))
	y, e3 := strconv.Atoi(strings.TrimSuffix(c.Param("y"), ".png"))
	if e1 != nil || e2 != nil || e3 != nil || z < 3 || z > 18 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		c.Status(http.StatusBadRequest)
		return
	}
	dir := os.Getenv("SW_TILE_CACHE")
	if dir == "" {
		dir = "./tile_cache"
	}
	fp := filepath.Join(dir, strconv.Itoa(z), strconv.Itoa(x), strconv.Itoa(y)+".png")
	c.Header("Cache-Control", "public, max-age=604800")
	if b, err := os.ReadFile(fp); err == nil && len(b) > 0 {
		c.Data(http.StatusOK, "image/png", b)
		return
	}
	tpl := os.Getenv("SW_TILE_URL")
	if tpl == "" {
		tpl = "https://webrd0{s}.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x={x}&y={y}&z={z}"
	}
	u := strings.NewReplacer("{s}", strconv.Itoa(1+(x+y)%4), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y), "{z}", strconv.Itoa(z)).Replace(tpl)

	sfKey := fmt.Sprintf("%s|%d/%d/%d", dir, z, x, y)
	call, leader := tileSF.startOrJoin(sfKey)
	if leader {
		go func() {
			res := tileResult{status: http.StatusBadGateway, msg: "瓦片拉取异常"}
			defer func() {
				tileSF.finish(sfKey, call, res)
			}()
			res = fetchAndCacheTile(dir, fp, u)
		}()
	}

	select {
	case <-call.done:
	case <-c.Request.Context().Done():
		c.Status(http.StatusRequestTimeout)
		return
	}

	res := call.res
	if res.status != http.StatusOK {
		if res.msg != "" {
			c.String(res.status, res.msg)
		} else {
			c.Status(res.status)
		}
		return
	}
	c.Data(http.StatusOK, res.ct, res.data)
}
