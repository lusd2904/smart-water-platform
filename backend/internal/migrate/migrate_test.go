package migrate

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openTestSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	return openNamedSQLite(t, t.Name())
}

func openNamedSQLite(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := "file:migrate_" + strings.ReplaceAll(name, "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试 SQLite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	return db
}

func createFullSchema(t *testing.T, db *gorm.DB, withMonitorQ bool) {
	t.Helper()
	mrDDL := `CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY, point_id INTEGER, ts DATETIME, value REAL, q INTEGER)`
	if !withMonitorQ {
		mrDDL = `CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY, point_id INTEGER, ts DATETIME, value REAL)`
	}
	ddls := []string{
		mrDDL,
		`CREATE TABLE metric_points (id INTEGER PRIMARY KEY, plant_id INTEGER, code TEXT, ts DATETIME, value REAL)`,
		`CREATE TABLE alarms (id INTEGER PRIMARY KEY, plant_id INTEGER, status TEXT, created_at DATETIME)`,
		`CREATE TABLE work_orders (id INTEGER PRIMARY KEY, plant_id INTEGER, status TEXT, created_at DATETIME)`,
		`CREATE TABLE dws_wq_day (id INTEGER PRIMARY KEY, plant_id INTEGER, month TEXT)`,
		`CREATE TABLE dws_energy_day (id INTEGER PRIMARY KEY, plant_id INTEGER, month TEXT)`,
		`CREATE TABLE dws_ops_day (id INTEGER PRIMARY KEY, plant_id INTEGER, day TEXT)`,
		`CREATE TABLE ads_gov_report (id INTEGER PRIMARY KEY, plant_id INTEGER, month TEXT)`,
		`CREATE TABLE dp_elt_runs (id INTEGER PRIMARY KEY, status TEXT, started_at DATETIME)`,
	}
	for _, ddl := range ddls {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("初始化测试表失败 (%s): %v", ddl, err)
		}
	}
}

func sqliteIndexSet(t *testing.T, db *gorm.DB, table string) map[string]bool {
	t.Helper()
	var rows []struct {
		Name string `gorm:"column:name"`
	}
	if err := db.Raw("PRAGMA index_list(" + table + ")").Scan(&rows).Error; err != nil {
		t.Fatalf("查询表 %s 索引失败: %v", table, err)
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.Name] = true
	}
	return out
}

func TestRunFullAndIdempotentAndIndexes(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	createFullSchema(t, db, true)

	// 首次全量执行
	res, err := Run(ctx, db)
	if err != nil {
		t.Fatalf("首次迁移失败: %v", err)
	}
	if got := strings.Join(res.Applied, ","); got != "0001,0002,0003" {
		t.Fatalf("首次迁移 applied 期望 0001,0002,0003，实际 %q", got)
	}
	if res.StatementsSkipped != 0 {
		t.Fatalf("完整表结构下期望跳过语句数为 0，实际 %d", res.StatementsSkipped)
	}
	if res.LatestVersion != "0003" {
		t.Fatalf("期望 latestVersion=0003，实际 %q", res.LatestVersion)
	}

	// 验证真实 SQLite 索引落库
	wantIndexes := map[string]string{
		"monitor_readings": "idx_mr_point_ts_q",
		"metric_points":    "idx_mp_code_ts_plant",
		"alarms":           "idx_alarms_plant_status_created",
		"work_orders":      "idx_workorders_plant_status_created",
		"dws_wq_day":       "idx_dws_wq_day_month_plant",
		"dws_energy_day":   "idx_dws_energy_day_month_plant",
		"dws_ops_day":      "idx_dws_ops_day_day_plant",
		"ads_gov_report":   "idx_ads_gov_report_month_plant",
		"dp_elt_runs":      "idx_dp_elt_runs_status_started",
	}
	for tbl, idx := range wantIndexes {
		idxMap := sqliteIndexSet(t, db, tbl)
		if !idxMap[idx] {
			t.Errorf("表 %s 缺失预期索引 %s（实际: %v）", tbl, idx, idxMap)
		}
	}

	// 二次执行应幂等无新增
	res2, err := Run(ctx, db)
	if err != nil {
		t.Fatalf("二次迁移失败: %v", err)
	}
	if len(res2.Applied) != 0 {
		t.Fatalf("二次迁移期望 applied 为空，实际 %v", res2.Applied)
	}
	if got := strings.Join(res2.Skipped, ","); got != "0001,0002,0003" {
		t.Fatalf("二次迁移 skipped 期望 0001,0002,0003，实际 %q", got)
	}
	if err := Verify(ctx, db); err != nil {
		t.Fatalf("Verify 期望通过，实际报错: %v", err)
	}
}

func TestDuplicateIndexIgnoredIdempotently(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	createFullSchema(t, db, true)

	// 提前手动创建同名索引，模拟存量库已有索引
	if err := db.Exec("CREATE INDEX idx_alarms_plant_status_created ON alarms (plant_id, status, created_at)").Error; err != nil {
		t.Fatalf("预创建索引失败: %v", err)
	}

	res, err := Run(ctx, db)
	if err != nil {
		t.Fatalf("存在重复索引时迁移应幂等通过，实际报错: %v", err)
	}
	if got := strings.Join(res.Applied, ","); got != "0001,0002,0003" {
		t.Fatalf("期望应用 0001,0002,0003，实际 %q", got)
	}
}

func TestChecksumTamperBlocked(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	createFullSchema(t, db, true)

	if _, err := Run(ctx, db); err != nil {
		t.Fatalf("首次迁移失败: %v", err)
	}

	// 模拟脚本或记录校验和被篡改
	if err := db.Model(&SchemaMigration{}).Where("version = ?", "0002").Update("checksum", strings.Repeat("a", 64)).Error; err != nil {
		t.Fatalf("篡改测试校验和失败: %v", err)
	}

	if _, err := Run(ctx, db); err == nil {
		t.Fatal("校验和不一致时 Run 应阻断报错")
	}
	if err := Verify(ctx, db); err == nil {
		t.Fatal("校验和不一致时 Verify 应报错")
	}

	report, err := Status(ctx, db)
	if err != nil {
		t.Fatalf("Status 查询失败: %v", err)
	}
	foundBad := false
	for _, item := range report.Items {
		if item.Version == "0002" {
			foundBad = true
			if item.ChecksumOK {
				t.Fatal("0002 校验和已篡改，期望 checksumOk=false")
			}
		}
	}
	if !foundBad {
		t.Fatal("状态报告缺少 0002 条目")
	}
}

func TestRequireColumnSkip(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	// monitor_readings 缺少 q 列
	createFullSchema(t, db, false)

	res, err := Run(ctx, db)
	if err != nil {
		t.Fatalf("缺列迁移应安全跳过而非报错，实际: %v", err)
	}
	if res.StatementsSkipped != 1 {
		t.Fatalf("期望跳过 1 条缺列语句，实际 %d", res.StatementsSkipped)
	}
	if sqliteIndexSet(t, db, "monitor_readings")["idx_mr_point_ts_q"] {
		t.Fatal("缺列时不应创建 idx_mr_point_ts_q")
	}
	if !sqliteIndexSet(t, db, "metric_points")["idx_mp_code_ts_plant"] {
		t.Fatal("其它存在表上的索引 idx_mp_code_ts_plant 应正常创建")
	}

	// 单独测试全部语句均因缺列被跳过时，暂不标记版本已应用；补列后再次执行可成功建索引
	fsys := fstest.MapFS{
		"0001_add_later.sql": &fstest.MapFile{
			Data: []byte("-- @require-column monitor_readings.q\nCREATE INDEX idx_mr_point_ts_q ON monitor_readings (point_id, ts, q);\n"),
			Mode: 0o644,
		},
	}
	db2 := openNamedSQLite(t, t.Name()+"_all_skipped")
	if err := db2.Exec("CREATE TABLE monitor_readings (id INTEGER PRIMARY KEY, point_id INTEGER, ts DATETIME, value REAL)").Error; err != nil {
		t.Fatalf("创建测试表失败: %v", err)
	}
	r1, err := RunFS(ctx, db2, fsys)
	if err != nil {
		t.Fatalf("全跳过场景不应报错: %v", err)
	}
	if r1.StatementsSkipped != 1 || len(r1.Applied) != 0 {
		t.Fatalf("全跳过场景期望 skippedStmt=1 且 applied=[]，实际 %+v", r1)
	}
	if err := db2.Exec("ALTER TABLE monitor_readings ADD COLUMN q INTEGER").Error; err != nil {
		t.Fatalf("补充 q 列失败: %v", err)
	}
	r2, err := RunFS(ctx, db2, fsys)
	if err != nil {
		t.Fatalf("补列后重跑迁移失败: %v", err)
	}
	if got := strings.Join(r2.Applied, ","); got != "0001" {
		t.Fatalf("补列后重跑期望 applied=0001，实际 %q", got)
	}
	if !sqliteIndexSet(t, db2, "monitor_readings")["idx_mr_point_ts_q"] {
		t.Fatal("补列后重跑应创建 idx_mr_point_ts_q")
	}
}

func TestDialectFilter(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	fsys := fstest.MapFS{
		"0001_dialect.sql": &fstest.MapFile{
			Data: []byte(`
-- @dialect mysql
INVALID MYSQL ONLY SYNTAX THAT MUST BE SKIPPED;

-- @dialect sqlite
CREATE TABLE dialect_check (id INTEGER PRIMARY KEY, note TEXT, created_at DATETIME);
`),
			Mode:    0o644,
			ModTime: time.Now(),
		},
	}

	res, err := RunFS(ctx, db, fsys)
	if err != nil {
		t.Fatalf("方言过滤执行失败: %v", err)
	}
	if res.StatementsSkipped != 1 {
		t.Fatalf("期望跳过 1 条 mysql 方言语句，实际 %d", res.StatementsSkipped)
	}
	if !db.Migrator().HasTable("dialect_check") {
		t.Fatal("期望执行 sqlite 方言建表语句")
	}
	if err := VerifyFS(ctx, db, fsys); err != nil {
		t.Fatalf("VerifyFS 期望通过，实际: %v", err)
	}
}

func TestStatusReadOnlyOnColdDB(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)

	if db.Migrator().HasTable(TableName) {
		t.Fatalf("冷库不应预先存在 %s", TableName)
	}

	report, err := Status(ctx, db)
	if err != nil {
		t.Fatalf("冷库只读 Status 不应报错: %v", err)
	}
	if db.Migrator().HasTable(TableName) {
		t.Fatalf("Status 必须保持只读，不应创建 %s", TableName)
	}
	if report.AppliedCount != 0 || report.PendingCount != 3 || report.LatestVersion != "" {
		t.Fatalf("冷库状态报告异常: %+v", report)
	}
	for _, item := range report.Items {
		if item.Applied {
			t.Fatalf("冷库条目 %s 不应标记已应用", item.Version)
		}
	}
	if got := LatestVersion(ctx, db); got != "" {
		t.Fatalf("冷库 LatestVersion 期望空字符串，实际 %q", got)
	}
	if err := Verify(ctx, db); err == nil {
		t.Fatal("冷库存在待执行迁移时 Verify 应报错")
	}
}
