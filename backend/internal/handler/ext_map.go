package handler

// ext_map.go 底图瓦片代理（公共）：浏览器只访问本系统 /api/tiles，由后端拉取高德瓦片并落盘缓存。
// 作用：①内网/受限网络下浏览器无法直连互联网时仍可显示底图；②缓存后可离线演示。
// 配置：SW_TILE_URL（上游模板，含 {s}{x}{y}{z}），SW_TILE_CACHE（缓存目录，默认 ./tile_cache）。

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var tileClient = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConnsPerHost: 16}}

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
	resp, err := tileClient.Get(u)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || resp.StatusCode != 200 || len(b) == 0 {
		c.String(http.StatusBadGateway, fmt.Sprintf("tile upstream %d", resp.StatusCode))
		return
	}
	if os.MkdirAll(filepath.Dir(fp), 0o755) == nil {
		_ = os.WriteFile(fp, b, 0o644)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/png"
	}
	c.Data(http.StatusOK, ct, b)
}
