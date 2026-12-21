package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"swplatform/internal/micro"
	"swplatform/internal/microboot"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := microboot.RunDomainService(ctx, micro.ServiceDataPlatform); err != nil {
		log.Printf("微服务 %s 启动失败: %v", micro.ServiceDataPlatform, err)
		os.Exit(1)
	}
}
