// 智慧水务 AI 综合管控平台 - 版本化 SQL 迁移命令行工具
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"swplatform/internal/config"
	"swplatform/internal/db"
	"swplatform/internal/migrate"
)

func main() {
	action := flag.String("action", "status", "执行动作：up（应用待执行迁移）、status（只读查看状态）、verify（校验迁移完整性）")
	flag.Parse()

	mode := strings.ToLower(strings.TrimSpace(*action))
	switch mode {
	case "up", "status", "verify":
	default:
		log.Fatalf("[migrate] 不支持的操作参数 -action=%q，仅支持 up|status|verify", *action)
	}

	cfg := config.Load()
	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("[migrate] 数据库连接初始化失败（driver=%s）: %v", cfg.DBDriver, err)
	}
	if sqlDB, err := g.DB(); err == nil && sqlDB != nil {
		defer func() { _ = sqlDB.Close() }()
	}

	ctx := context.Background()
	switch mode {
	case "up":
		res, err := migrate.Run(ctx, g)
		if err != nil {
			log.Fatalf("[migrate] 执行 SQL 迁移失败（driver=%s）: %v", cfg.DBDriver, err)
		}
		fmt.Printf("SQL 迁移执行完成（driver=%s）\n", cfg.DBDriver)
		fmt.Printf("  最新版本: %s\n", displayVersion(res.LatestVersion))
		fmt.Printf("  本次应用: %s\n", displayList(res.Applied))
		fmt.Printf("  已跳过版本: %s\n", displayList(res.Skipped))
		fmt.Printf("  跳过语句数: %d\n", res.StatementsSkipped)
		fmt.Printf("  总耗时: %dms\n", res.DurationMs)

	case "status":
		report, err := migrate.Status(ctx, g)
		if err != nil {
			log.Fatalf("[migrate] 查询 SQL 迁移状态失败（driver=%s）: %v", cfg.DBDriver, err)
		}
		fmt.Printf("SQL 迁移状态报告（dialect=%s）\n", report.Dialect)
		fmt.Printf("  最新版本: %s\n", displayVersion(report.LatestVersion))
		fmt.Printf("  已应用: %d  待执行: %d\n", report.AppliedCount, report.PendingCount)
		for _, item := range report.Items {
			state := "待执行"
			extra := ""
			if item.Applied {
				if item.ChecksumOK {
					state = "已应用"
				} else {
					state = "校验异常"
				}
				if item.AppliedAt != nil {
					extra = fmt.Sprintf(" appliedAt=%s duration=%dms", item.AppliedAt.Format("2006-01-02 15:04:05"), item.DurationMs)
				}
			}
			fmt.Printf("  [%s] %s_%s (sha256=%.12s...)%s\n", state, item.Version, item.Name, item.Checksum, extra)
		}

	case "verify":
		if err := migrate.Verify(ctx, g); err != nil {
			fmt.Fprintf(os.Stderr, "[migrate] 迁移校验未通过（driver=%s）: %v\n", cfg.DBDriver, err)
			os.Exit(1)
		}
		fmt.Printf("SQL 迁移校验通过（driver=%s, latestVersion=%s）\n", cfg.DBDriver, displayVersion(migrate.LatestVersion(ctx, g)))
	}
}

func displayVersion(v string) string {
	if strings.TrimSpace(v) == "" {
		return "无"
	}
	return v
}

func displayList(items []string) string {
	if len(items) == 0 {
		return "无"
	}
	return strings.Join(items, ", ")
}
