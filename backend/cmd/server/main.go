// 智慧水务 AI 综合管控平台 - 后端服务
package main

import (
	"log"
	"os"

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
