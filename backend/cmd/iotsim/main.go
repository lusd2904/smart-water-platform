// 智慧水务物联网设备模拟器入口：连接只读数据库与 EMQX，默认发布一轮全板块遥测报文
package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"gorm.io/gorm"
)

func main() {
	cfg := LoadConfig()
	log.Printf("iot-sim starting: %s", cfg.Summary())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db := connectDBWithRetry(ctx, cfg)
	if db != nil {
		if sqlDB, err := db.DB(); err == nil {
			defer sqlDB.Close()
		}
	}

	var pub Publisher = DryRunPublisher{}
	if !cfg.DryRun {
		client, err := NewMQTTClient(cfg.MQTTURL, cfg.ClientID, cfg.MQTTUser, cfg.MQTTPassword)
		if err != nil {
			log.Fatalf("iot-sim MQTT 配置错误: %v", err)
		}
		if err := connectMQTTWithRetry(ctx, client); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Fatalf("iot-sim 连接 EMQX 失败: %v", err)
		}
		pub = client
	}
	defer pub.Close()

	runner, err := NewRunner(cfg, db, pub, time.Now().In(cstZone))
	if err != nil {
		log.Fatalf("iot-sim 初始化点表失败: %v", err)
	}
	snap := runner.Snapshot()
	log.Printf("iot-sim ready: source=%s products=%d devices=%d adapters=%d",
		snap.Source, len(snap.Products), len(snap.Devices), len(snap.Adapters))

	runner.Run(ctx)
	if cfg.t29i2OneShot && ctx.Err() == nil {
		runner.MaybeLogStats(time.Now().In(cstZone))
		log.Println("iot-sim 单轮发布完成，等待停止信号；设置 IOTSIM_ONESHOT=false 可启用周期发布")
		<-ctx.Done()
	}
	log.Println("iot-sim stopped")
}

func connectDBWithRetry(ctx context.Context, cfg Config) *gorm.DB {
	if cfg.DSN == "" && cfg.DBDriver != "sqlite" {
		if cfg.FallbackCatalog {
			log.Println("iot-sim 未配置 SW_DSN，直接使用内置物模型目录")
			return nil
		}
	}
	for attempt := 1; attempt <= 12; attempt++ {
		db, err := OpenReadOnlyDB(cfg.DBDriver, cfg.DSN)
		if err == nil {
			if db != nil {
				if sqlDB, pingErr := db.DB(); pingErr == nil {
					if err = sqlDB.PingContext(ctx); err == nil {
						return db
					}
					_ = sqlDB.Close()
				}
			} else {
				return nil
			}
		}
		if attempt == 12 {
			if cfg.FallbackCatalog {
				log.Printf("iot-sim 数据库暂不可用（%v），降级使用内置物模型目录", err)
				return nil
			}
			log.Fatalf("iot-sim 数据库连接失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(3 * time.Second):
		}
	}
	return nil
}

func connectMQTTWithRetry(ctx context.Context, client *MQTTClient) error {
	backoff := 1 * time.Second
	for {
		err := client.Connect()
		if err == nil {
			return nil
		}
		log.Printf("iot-sim 等待 EMQX 就绪: %v", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}
