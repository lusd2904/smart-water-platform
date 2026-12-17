// sw-seed：把苏州演示数据导入 MySQL。密码在终端提示输入，不经命令行参数、不落盘。
// 用法：./sw-seed -h 127.0.0.1 -P 13306 -u root -d sw_platform
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"swplatform/internal/config"
	"swplatform/internal/db"
	"swplatform/internal/seed"

	"golang.org/x/term"
)

func main() {
	host := flag.String("h", "127.0.0.1", "MySQL 地址")
	port := flag.Int("P", 3306, "端口")
	user := flag.String("u", "sw", "账号")
	name := flag.String("d", "sw", "库名")
	flag.Parse()
	pw := os.Getenv("SW_DB_PASSWORD")
	if pw == "" {
		fmt.Printf("请输入 %s@%s 的密码: ", *user, *host)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			log.Fatal(err)
		}
		pw = string(b)
	}
	cfg := config.Load()
	cfg.DBDriver = "mysql"
	cfg.DSN = fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local", *user, pw, *host, *port, *name)
	t := time.Now()
	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("连接/建表失败: %v", err)
	}
	log.Println("表结构已就绪，开始生成演示数据（约 123 万条）…")
	if err := seed.Run(g); err != nil {
		log.Fatalf("导入失败: %v", err)
	}
	log.Printf("完成，用时 %s", time.Since(t).Round(time.Second))
}
