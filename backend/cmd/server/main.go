// 智慧水务 AI 综合管控平台 - 后端服务
package main

import (
	"log"
	"os"
	"strings"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/config"
	"swplatform/internal/db"
	"swplatform/internal/handler"
	"swplatform/internal/middleware"
	"swplatform/internal/seed"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()
	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("数据库连接失败: %v", err)
	}
	if cfg.SeedDemo {
		if err := seed.Run(g); err != nil {
			log.Fatalf("演示数据初始化失败: %v", err)
		}
	}
	r := gin.New()
	// 只信任本机与私有网段（Docker 内网的 nginx）转发的客户端 IP，防止伪造 X-Forwarded-For 绕过 /api/open 限流；可用 SW_TRUSTED_PROXIES 覆盖（逗号分隔）
	proxies := []string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	if v := strings.TrimSpace(os.Getenv("SW_TRUSTED_PROXIES")); v != "" {
		proxies = strings.Split(v, ",")
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		log.Fatalf("可信代理配置错误: %v", err)
	}
	r.Use(gin.Recovery(), gin.Logger(), middleware.CORS())
	h := &handler.H{DB: g, Signer: auth.NewSigner(cfg.JWTSecret), TS: ts.SQLStore{DB: g}, AI: ai.New(cfg)}
	h.Register(r)
	// 生产部署时可由后端托管前端静态文件
	if dir := os.Getenv("SW_WEB_DIR"); dir != "" {
		r.Static("/assets", dir+"/assets")
		r.NoRoute(func(c *gin.Context) { c.File(dir + "/index.html") })
	}
	log.Printf("sw-platform listening on %s (db=%s)", cfg.Addr, cfg.DBDriver)
	log.Fatal(r.Run(cfg.Addr))
}
