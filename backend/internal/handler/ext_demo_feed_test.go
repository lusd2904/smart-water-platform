package handler

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"github.com/glebarez/sqlite"
	mysqlclient "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"os"
	"strings"
	"swplatform/internal/model"
	"testing"
	"time"
)

func demoFeedTestDB(t *testing.T) *H {
	t.Helper()
	var db *gorm.DB
	var err error
	if os.Getenv("SW_TEST_MYSQL_SOCKET") != "" {
		db = handlerMySQLTestDB(t)
	} else {
		db, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	}
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err := db.AutoMigrate(&model.MetricPoint{}, &model.DeviceReading{}, &model.MonitorReading{}, &DrRiverReading{}, &DrWaterlogReading{}, &WwGasReading{}, &IotBind{}); err != nil {
		t.Fatal(err)
	}
	return &H{DB: db}
}

func demoFeedSeedRow(t *testing.T, h *H, table demoFeedTable, at time.Time, id uint, code string, value float64) {
	t.Helper()
	row := map[string]any{"ts": at.Format(demoFeedLayout)}
	for _, key := range table.keys {
		switch key {
		case "code", "gas":
			row[key] = code
		default:
			row[key] = id
		}
	}
	for _, col := range table.nums {
		row[strings.Trim(col, string(rune(96)))] = value
	}
	if err := h.DB.Table(table.name).Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDemoFeedBoundedContinuation(t *testing.T) {
	t.Setenv("SW_IOT_ENABLE", "false")
	h := demoFeedTestDB(t)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, code := range []string{"online_rate", "arrival_rate", "valid_rate", "collection_rate", "compliance_rate", "load_rate", "reuse_rate", "pv_self_use_rate", "custom_rate"} {
		demoFeedSeedRow(t, h, demoFeedTables[0], start, 1, code, 105)
		demoFeedSeedRow(t, h, demoFeedTables[0], start, 2, code, -5)
	}
	// 没有下划线的 rate 不是百分比；六张表的普通量值只做温和扰动及非负钳制。
	for _, table := range demoFeedTables {
		demoFeedSeedRow(t, h, table, start, 3, "flowrate", 1000)
		demoFeedSeedRow(t, h, table, start, 4, "negative", -100)
	}
	for day := 1; day <= 365; day++ {
		for _, table := range demoFeedTables {
			if n, err := h.demoFeedOne(table, start.AddDate(0, 0, day)); err != nil || n == 0 {
				t.Fatalf("%s 第%d天 n=%d err=%v", table.name, day, n, err)
			}
		}
	}
	var bad int64
	if err := h.DB.Table("metric_points").Where("ts > ? AND SUBSTR(code,-5) = '_rate' AND (value < 0 OR value > 100)", start.Format(demoFeedLayout)).Count(&bad).Error; err != nil || bad != 0 {
		t.Fatalf("百分比越界%d: %v", bad, err)
	}
	for _, table := range demoFeedTables {
		for _, col := range table.nums {
			q := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE ts > ? AND (%s < 0 OR %s > 1020)", table.name, col, col)
			if err := h.DB.Raw(q, start.Format(demoFeedLayout)).Scan(&bad).Error; err != nil || bad != 0 {
				t.Fatalf("%s.%s 非负/限幅失败 n=%d err=%v", table.name, col, bad, err)
			}
		}
		// 执行计划验证时间窗确实走索引。
		if h.DB.Dialector.Name() == "mysql" {
			var plan []struct{ Key string }
			if err := h.DB.Raw("EXPLAIN SELECT * FROM "+table.name+" WHERE ts > ? AND ts <= ?", start.Format(demoFeedLayout), start.Add(time.Hour).Format(demoFeedLayout)).Scan(&plan).Error; err != nil {
				t.Fatal(err)
			}
			if len(plan) != 1 || !strings.Contains(plan[0].Key, "idx_demo_feed_") {
				t.Fatalf("MySQL时间窗未走索引: %+v", plan)
			}
		} else {
			var plan []struct{ Detail string }
			if err := h.DB.Raw("EXPLAIN QUERY PLAN SELECT * FROM "+table.name+" WHERE ts > ? AND ts <= ?", start.Format(demoFeedLayout), start.Add(time.Hour).Format(demoFeedLayout)).Scan(&plan).Error; err != nil {
				t.Fatal(err)
			}
			if len(plan) != 1 || !strings.Contains(plan[0].Detail, "idx_demo_feed_") {
				t.Fatalf("时间窗未走索引: %+v", plan)
			}
		}
	}
}

func TestDemoFeedCatchupAndEmpty(t *testing.T) {
	t.Setenv("SW_IOT_ENABLE", "false")
	h := demoFeedTestDB(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if n, err := h.demoFeedOne(demoFeedTables[0], at); n != 0 || err != nil {
		t.Fatalf("空表 n=%d err=%v", n, err)
	}
	// 使用真实 GORM 时间存储，验证时区文本与续写墙钟文本可混用。
	if err := h.DB.Create(&model.MetricPoint{PlantID: 1, Code: "flow", TS: at, Value: 100}).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := h.demoFeedOne(demoFeedTables[0], at.AddDate(0, 0, 3)); n != 3 || err != nil {
		t.Fatalf("补三天 n=%d err=%v", n, err)
	}
	if n, err := h.demoFeedOne(demoFeedTables[0], at.AddDate(0, 0, 3)); n != 0 || err != nil {
		t.Fatalf("续写幂等 n=%d err=%v", n, err)
	}
}

func TestDemoFeedPruneGuardsAndBaseline(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, enabled, host, keep string
		want                      int64
	}{
		{"默认45天", "true", "localhost", "", 1},
		{"无效配置默认45天", "true", "localhost", "错误", 1},
		{"至少14天", "true", "localhost", "1", 2},
		{"负数至少14天", "true", "localhost", "-100", 2},
		{"显式60天", "true", "localhost", "60", 0},
		{"极大配置不溢出", "true", "localhost", "9223372036854775807", 0},
		{"关闭不清理", "false", "localhost", "1", 0},
		{"远程库不清理", "true", "remote.invalid", "1", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SW_DEMO_FEED", tc.enabled)
			// 只有地址识别片段，不包含凭证或实际连接配置。
			t.Setenv("SW_DSN", "tcp("+tc.host+":")
			t.Setenv("SW_DEMO_FEED_KEEP_DAYS", tc.keep)
			h := demoFeedTestDB(t)
			for _, table := range demoFeedTables {
				for _, days := range []int{50, 20, 14, 7, 2, 1, 0} {
					demoFeedSeedRow(t, h, table, now.AddDate(0, 0, -days), 1, "flow", 100)
				}
			}
			if n, err := h.demoFeedPrune(now); err != nil || n != tc.want*6 {
				t.Fatalf("清理 n=%d want=%d err=%v", n, tc.want*6, err)
			}
			for _, table := range demoFeedTables {
				var n int64
				if err := h.DB.Table(table.name).Where("ts >= ?", now.AddDate(0, 0, -7).Format(demoFeedLayout)).Count(&n).Error; err != nil || n != 4 {
					t.Fatalf("%s 最近7天被删 n=%d err=%v", table.name, n, err)
				}
			}
		})
	}
}

func TestDemoFeedPruneLimitedAndStale(t *testing.T) {
	t.Setenv("SW_DEMO_FEED", "true")
	t.Setenv("SW_DSN", "tcp(localhost:")
	t.Setenv("SW_DEMO_FEED_KEEP_DAYS", "14")
	h := demoFeedTestDB(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var rows []model.MetricPoint
	for i := 0; i < 10005; i++ {
		rows = append(rows, model.MetricPoint{PlantID: 1, Code: "flow", TS: now.AddDate(0, 0, -30), Value: 100})
	}
	if err := h.DB.CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	demoFeedSeedRow(t, h, demoFeedTables[0], now, 1, "flow", 100)
	for _, want := range []int64{10000, 5, 0} {
		if n, err := h.demoFeedPrune(now); err != nil || n != want {
			t.Fatalf("分批清理 n=%d want=%d err=%v", n, want, err)
		}
	}
	// 滞后的表仍保留自身最后七天，避免清空续写来源。
	for _, day := range []int{90, 89, 88, 87, 86, 85, 84, 83} {
		demoFeedSeedRow(t, h, demoFeedTables[1], now.AddDate(0, 0, -day), 1, "flow", 100)
	}
	if n, err := h.demoFeedPrune(now); err != nil || n != 0 {
		t.Fatalf("滞后基线被删 n=%d err=%v", n, err)
	}
}

func TestDemoFeedIotFilters(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			t.Setenv("SW_IOT_ENABLE", fmt.Sprint(enabled))
			h := demoFeedTestDB(t)
			at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			for _, b := range []IotBind{
				{IotCode: "监测设备", PropCode: "flow", Target: "monitor", TargetID: 1},
				{IotCode: "设备读数", PropCode: "flow", Target: "device", TargetID: 1, TargetCode: "flow"},
				{IotCode: "厂级指标", PropCode: "flow", Target: "metric", TargetID: 1, TargetCode: "flow"},
			} {
				if err := h.DB.Create(&b).Error; err != nil {
					t.Fatal(err)
				}
			}
			for _, table := range demoFeedTables {
				for _, id := range []uint{1, 2} {
					demoFeedSeedRow(t, h, table, at, id, "flow", 100)
				}
				want := int64(2)
				if enabled && demoFeedIotFilter[table.name] != "" {
					want = 1
				}
				if n, err := h.demoFeedOne(table, at.AddDate(0, 0, 1)); err != nil || n != want {
					t.Fatalf("%s 过滤 n=%d want=%d err=%v", table.name, n, want, err)
				}
				mysql := demoFeedSQL(table, "mysql", enabled)
				if !strings.Contains(mysql, "GREATEST(0,") || strings.Contains(mysql, "RAND()") {
					t.Fatalf("MySQL 续写表达式不安全: %s", mysql)
				}
				if filter := demoFeedIotFilter[table.name]; filter != "" && strings.Contains(mysql, filter) != enabled {
					t.Fatalf("MySQL过滤开关错误: %s", mysql)
				}
			}
		})
	}
}

// handlerMySQLTestDB 仅连接显式提供的测试套接字；每个测试使用独立临时库并清理。
// 连接参数运行时构造，不写入任何凭证或连接串。
func handlerMySQLTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	socket := os.Getenv("SW_TEST_MYSQL_SOCKET")
	if socket == "" {
		t.Skip("未提供 MySQL 测试套接字")
	}
	cfg := mysqlclient.NewConfig()
	cfg.User = "root"
	cfg.Net = "unix"
	cfg.Addr = socket
	cfg.ParseTime = true
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(t.Name()))
	name := fmt.Sprintf("handler_test_%x", hash[:8])
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg.DBName = name
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		admin.Exec("DROP DATABASE " + name)
		admin.Close()
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close(); admin.Exec("DROP DATABASE " + name); admin.Close() })
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDemoFeedMySQLIndexedWindow(t *testing.T) {
	if os.Getenv("SW_TEST_MYSQL_SOCKET") == "" {
		t.Skip("未提供 MySQL 测试套接字")
	}
	t.Setenv("SW_IOT_ENABLE", "false")
	h := demoFeedTestDB(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// 135000 行覆盖 45 天，每天 3000 个指标，验证真实 MySQL 范围访问与续写耗时。
	var rows []model.MetricPoint
	for day := 0; day < 45; day++ {
		for code := 0; code < 3000; code++ {
			rows = append(rows, model.MetricPoint{PlantID: 1, Code: fmt.Sprintf("metric_%d_rate", code), TS: start.AddDate(0, 0, day), Value: 99.9})
		}
	}
	if err := h.DB.CreateInBatches(&rows, 1000).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.demoFeedEnsureIndex(demoFeedTables[0]); err != nil {
		t.Fatal(err)
	}
	last := start.AddDate(0, 0, 44)
	var plan string
	if err := h.DB.Raw("EXPLAIN ANALYZE SELECT plant_id, code, value FROM metric_points WHERE ts > ? AND ts <= ?", last.Add(-24*time.Hour), last).Row().Scan(&plan); err != nil {
		t.Fatal(err)
	}
	t.Logf("MySQL 135000行执行计划: %s", plan)
	if !strings.Contains(plan, "idx_demo_feed_metric_points_ts") || strings.Contains(strings.ToLower(plan), "table scan") {
		t.Fatalf("MySQL时间窗没有使用索引范围访问: %s", plan)
	}
	began := time.Now()
	if n, err := h.demoFeedOne(demoFeedTables[0], last.Add(24*time.Hour)); err != nil || n != 3000 {
		t.Fatalf("MySQL续写 n=%d err=%v", n, err)
	}
	elapsed := time.Since(began)
	t.Logf("MySQL 135000行续写3000行耗时: %s", elapsed)
	if elapsed > time.Second {
		t.Fatalf("MySQL续写超过1秒: %s", elapsed)
	}
}
