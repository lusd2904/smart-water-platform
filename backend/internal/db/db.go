// Package db 数据库连接：MySQL 为主库，sqlite 仅用于无依赖本地演示
package db

import (
	"context"
	"net"
	"os"
	"time"

	"swplatform/internal/config"
	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	gomysql "github.com/go-sql-driver/mysql"
	"golang.org/x/net/proxy"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(c config.Config) (*gorm.DB, error) {
	var d gorm.Dialector
	if c.DBDriver == "mysql" {
		// 开发环境经 Tailscale userspace SOCKS5 访问云上数据库（生产直连，不设置此变量）
		if s := os.Getenv("SW_DB_SOCKS5"); s != "" {
			dialer, err := proxy.SOCKS5("tcp", s, nil, proxy.Direct)
			if err != nil {
				return nil, err
			}
			gomysql.RegisterDialContext("tcp", func(ctx context.Context, addr string) (net.Conn, error) {
				return dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
			})
		}
		d = mysql.Open(c.DSN)
	} else {
		d = sqlite.Open(c.DSN)
	}
	g, err := gorm.Open(d, &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
	if err != nil {
		return nil, err
	}
	// 只限制 MySQL 连接池。sqlite 演示库保持驱动默认值，避免单连接写入被卡住。
	if c.DBDriver == "mysql" {
		sqlDB, err := g.DB()
		if err != nil {
			return nil, err
		}
		sqlDB.SetMaxOpenConns(20)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
	}
	return g, g.AutoMigrate(model.All()...)
}
