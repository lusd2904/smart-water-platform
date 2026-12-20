package dataplatform

import (
	"context"
	"math"
	"testing"
	"time"

	"swplatform/internal/cache"
	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openIsolatedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开独立内存 SQLite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func migrateAllTestTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&model.Plant{},
		&model.MetricPoint{},
		&model.Device{},
		&model.Alarm{},
		&model.WorkOrder{},
		&dpAssetRow{},
		&dpRuleRow{},
		&dpScoreRow{},
		&dpIssueRow{},
		&dpMetricJobRow{},
		&dpJobLogRow{},
	); err != nil {
		t.Fatalf("迁移基础与 dp_* 测试表失败: %v", err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatalf("迁移 dataplatform 数仓表失败: %v", err)
	}
}

func seedSampleWarehouseInput(t *testing.T, db *gorm.DB) (time.Time, []model.Plant) {
	t.Helper()
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "第一净化厂", Capacity: 10, Process: "AAO_DEEP", Status: "online"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "第二净化厂", Capacity: 6, Process: "MBR", Status: "online"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatalf("写入测试厂站失败: %v", err)
	}

	// 故意使用历史锚点时间（早于当前系统时间），验证窗口锚点自适应逻辑。
	baseDay := time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)
	var pts []model.MetricPoint
	for _, p := range plants {
		for d := 0; d < 3; d++ {
			for h := 0; h < 24; h += 6 {
				ts := baseDay.AddDate(0, 0, d).Add(time.Duration(h) * time.Hour)
				jitter := float64(d*2+h/6) * 0.3
				flow := 4000.0 * float64(p.Capacity) / 10.0
				pts = append(pts,
					model.MetricPoint{PlantID: p.ID, Code: "inflow", TS: ts, Value: flow + jitter*10},
					model.MetricPoint{PlantID: p.ID, Code: "power", TS: ts, Value: flow*0.32 + jitter*5},
					model.MetricPoint{PlantID: p.ID, Code: "pac", TS: ts, Value: 12.5 + jitter},
					model.MetricPoint{PlantID: p.ID, Code: "carbon", TS: ts, Value: 18.0 + jitter},
					model.MetricPoint{PlantID: p.ID, Code: "sludge", TS: ts, Value: 2.8 + jitter*0.1},
					model.MetricPoint{PlantID: p.ID, Code: "cod_in", TS: ts, Value: 260 + jitter*4},
					model.MetricPoint{PlantID: p.ID, Code: "nh3_in", TS: ts, Value: 28 + jitter},
					model.MetricPoint{PlantID: p.ID, Code: "tn_in", TS: ts, Value: 36 + jitter},
					model.MetricPoint{PlantID: p.ID, Code: "tp_in", TS: ts, Value: 4.2 + jitter*0.1},
					model.MetricPoint{PlantID: p.ID, Code: "cod_out", TS: ts, Value: 15.5 + jitter*0.5},
					model.MetricPoint{PlantID: p.ID, Code: "nh3_out", TS: ts, Value: 0.45 + jitter*0.05},
					model.MetricPoint{PlantID: p.ID, Code: "tn_out", TS: ts, Value: 6.2 + jitter*0.2},
					model.MetricPoint{PlantID: p.ID, Code: "tp_out", TS: ts, Value: 0.14 + jitter*0.01},
					model.MetricPoint{PlantID: p.ID, Code: "do_avg", TS: ts, Value: 2.1 + jitter*0.05},
					model.MetricPoint{PlantID: p.ID, Code: "mlss", TS: ts, Value: 3800 + jitter*20},
				)
			}
		}
	}
	if err := db.CreateInBatches(&pts, 200).Error; err != nil {
		t.Fatalf("写入测试时序点失败: %v", err)
	}

	devs := []model.Device{
		{PlantID: 1, Code: "DEV-101", Name: "1#鼓风机", Status: "running"},
		{PlantID: 1, Code: "DEV-102", Name: "2#鼓风机", Status: "stopped"},
		{PlantID: 2, Code: "DEV-201", Name: "1#MBR膜池泵", Status: "running"},
		{PlantID: 2, Code: "DEV-202", Name: "2#提升泵", Status: "running"},
	}
	if err := db.Create(&devs).Error; err != nil {
		t.Fatalf("写入测试设备失败: %v", err)
	}

	alarms := []model.Alarm{
		{Base: model.Base{CreatedAt: baseDay.Add(8 * time.Hour)}, PlantID: 1, Level: 1, Source: "ai", Title: "出水COD预警", Status: "open"},
		{Base: model.Base{CreatedAt: baseDay.AddDate(0, 0, 1).Add(10 * time.Hour)}, PlantID: 1, Level: 2, Source: "rule", Title: "液位波动", Status: "closed"},
		{Base: model.Base{CreatedAt: baseDay.AddDate(0, 0, 2).Add(14 * time.Hour)}, PlantID: 2, Level: 2, Source: "ai", Title: "曝气偏高", Status: "open"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatalf("写入测试告警失败: %v", err)
	}

	wos := []model.WorkOrder{
		{Base: model.Base{CreatedAt: baseDay.Add(9 * time.Hour)}, Code: "WO-001", PlantID: 1, Type: "维修", Title: "检查风机", Status: "pending"},
		{Base: model.Base{CreatedAt: baseDay.AddDate(0, 0, 2).Add(15 * time.Hour)}, Code: "WO-002", PlantID: 2, Type: "巡检", Title: "复核膜丝", Status: "done"},
	}
	if err := db.Create(&wos).Error; err != nil {
		t.Fatalf("写入测试工单失败: %v", err)
	}

	// 写入 dp_assets、dp_quality_rules 与 dp_metric_jobs
	assets := []dpAssetRow{
		{PlantID: 1, Tbl: "dwd_wq_hour", Fields: 16, Rows: 99999},
		{PlantID: 1, Tbl: "ads_cockpit_kpi", Fields: 24, Rows: 88888},
		{PlantID: 0, Tbl: "dws_ops_day", Fields: 18, Rows: 77777},
	}
	if err := db.Create(&assets).Error; err != nil {
		t.Fatalf("写入测试 dp_assets 失败: %v", err)
	}
	rules := defaultQualityRules()
	if err := db.Create(&rules).Error; err != nil {
		t.Fatalf("写入测试 dp_quality_rules 失败: %v", err)
	}
	job := dpMetricJobRow{MetricCode: "cod_out", Status: "pending"}
	if err := db.Create(&job).Error; err != nil {
		t.Fatalf("写入测试 dp_metric_jobs 失败: %v", err)
	}
	return baseDay, plants
}

func TestEltPipelineAndIdempotency(t *testing.T) {
	db := openIsolatedTestDB(t)
	migrateAllTestTables(t, db)
	seedSampleWarehouseInput(t, db)

	store := cache.NewMemory()
	// 预设缓存以验证 ELT 结束后是否自动失效
	_ = store.Set(context.Background(), "dp:ads:cockpit:1,2", "stale", time.Minute)
	_ = store.Set(context.Background(), "dash:summary", "stale", time.Minute)

	engine := &Engine{DB: db, Cache: store}
	run1, err := engine.Run(context.Background(), "manual", 35)
	if err != nil {
		t.Fatalf("首轮 ELT 执行失败: %v", err)
	}
	if run1.Status != "success" {
		t.Fatalf("首轮 ELT 状态期望 success，实际 %s (%s)", run1.Status, run1.ErrorMsg)
	}
	if run1.RulesEvaluated != 12 {
		t.Fatalf("期望执行 12 条质量规则，实际 %d", run1.RulesEvaluated)
	}

	counts1 := GetTableCounts(db)
	warehouseTables := []string{
		"dwd_wq_hour", "dwd_energy_hour", "dwd_alarm_event",
		"dws_wq_day", "dws_energy_day", "dws_ops_day",
		"ads_cockpit_kpi", "ads_gov_report", "ads_assess_score",
	}
	for _, tbl := range warehouseTables {
		if counts1[tbl] <= 0 {
			t.Fatalf("数仓物理表 %s 应有真实产出数据，实际行数 %d", tbl, counts1[tbl])
		}
	}

	// 验证缓存已被清理
	if _, ok, _ := store.Get(context.Background(), "dp:ads:cockpit:1,2"); ok {
		t.Fatalf("ELT 完成后未清理 dp:ads: 前缀缓存")
	}
	if _, ok, _ := store.Get(context.Background(), "dash:summary"); ok {
		t.Fatalf("ELT 完成后未清理 dash: 前缀缓存")
	}

	// 核对第二轮执行幂等性（行数绝不翻倍）
	run2, err := engine.Run(context.Background(), "scheduled", 35)
	if err != nil {
		t.Fatalf("次轮 ELT 执行失败: %v", err)
	}
	if run2.Status != "success" {
		t.Fatalf("次轮 ELT 状态期望 success，实际 %s", run2.Status)
	}
	counts2 := GetTableCounts(db)
	for _, tbl := range warehouseTables {
		if counts2[tbl] != counts1[tbl] {
			t.Fatalf("数仓表 %s 幂等性校验失败：首轮 %d 行，次轮 %d 行", tbl, counts1[tbl], counts2[tbl])
		}
	}
	if counts2["dp_elt_runs"] != 2 {
		t.Fatalf("期望 dp_elt_runs 记录 2 条流水，实际 %d", counts2["dp_elt_runs"])
	}

	// 核对碳排公式 PowerSum * 0.5703 / 1000
	var energy DwsEnergyDay
	if err := db.Where("plant_id = 1").Order("day DESC").First(&energy).Error; err != nil {
		t.Fatalf("查询 dws_energy_day 失败: %v", err)
	}
	wantCarbon := round3(energy.PowerSum * 0.5703 / 1000)
	if math.Abs(energy.CarbonEmissionT-wantCarbon) > 0.002 {
		t.Fatalf("碳排放量计算不准确：实际 %.4f，期望 %.4f", energy.CarbonEmissionT, wantCarbon)
	}

	// 核对 dp_assets.rows 与 dp_job_logs 真实回写
	var asset1 dpAssetRow
	if err := db.Where("plant_id = 1 AND tbl_name = 'dwd_wq_hour'").First(&asset1).Error; err != nil {
		t.Fatalf("查询 dp_assets 失败: %v", err)
	}
	if asset1.Rows != 12 {
		t.Fatalf("dp_assets.rows 回写错误：1 厂 3 天×4 时段期望 12 行，实际 %d", asset1.Rows)
	}
	var assetGroup dpAssetRow
	if err := db.Where("plant_id = 0 AND tbl_name = 'dws_ops_day'").First(&assetGroup).Error; err != nil {
		t.Fatalf("查询集团级 dp_assets 失败: %v", err)
	}
	if assetGroup.Rows != counts2["dws_ops_day"] {
		t.Fatalf("集团级 dp_assets.rows 回写错误：期望 %d，实际 %d", counts2["dws_ops_day"], assetGroup.Rows)
	}
	var jobLogCnt int64
	db.Model(&dpJobLogRow{}).Where("name = ? AND kind = ? AND status = ?", "数据中台ODS-DWD-DWS-ADS定时ELT", "计算", "success").Count(&jobLogCnt)
	if jobLogCnt != 2 {
		t.Fatalf("期望 dp_job_logs 追加 2 条计算日志，实际 %d", jobLogCnt)
	}
	var mJob dpMetricJobRow
	db.Where("metric_code = 'cod_out'").First(&mJob)
	if mJob.Status != "success" {
		t.Fatalf("期望 dp_metric_jobs 状态更新为 success，实际 %s", mJob.Status)
	}

	// 核对 LatestRun 返回最新流水
	latest, err := LatestRun(db)
	if err != nil || latest == nil || latest.RunID != run2.RunID {
		t.Fatalf("LatestRun 应返回次轮运行流水 %s，实际 %+v (err=%v)", run2.RunID, latest, err)
	}
}

func TestEltDistributedLockSkipped(t *testing.T) {
	db := openIsolatedTestDB(t)
	migrateAllTestTables(t, db)

	store := cache.NewMemory()
	ok, err := store.SetNX(context.Background(), EltLockKey, "other-worker", time.Minute)
	if err != nil || !ok {
		t.Fatalf("预占分布式锁失败: ok=%v err=%v", ok, err)
	}

	engine := &Engine{DB: db, Cache: store}
	run, err := engine.Run(context.Background(), "scheduled", 7)
	if err != nil {
		t.Fatalf("锁被占用时不应返回错误，实际: %v", err)
	}
	if run.Status != "skipped_lock" {
		t.Fatalf("期望状态 skipped_lock，实际 %s", run.Status)
	}

	// 确保未误删他人持有的锁
	val, exists, _ := store.Get(context.Background(), EltLockKey)
	if !exists || val != "other-worker" {
		t.Fatalf("不应释放其他持锁者的锁，实际 exists=%v val=%q", exists, val)
	}
}

func TestValidateReadOnlySQL(t *testing.T) {
	validCases := []string{
		"SELECT * FROM dwd_wq_hour LIMIT 10",
		"  select plant_id, avg(cod_out) from dwd_wq_hour group by plant_id ",
		"/* 统计查询 */\n-- 注释行\nSELECT COUNT(*) AS cnt FROM ads_cockpit_kpi",
		"SELECT id, updated_at FROM dws_ops_day WHERE day >= '2026-12-01'",
	}
	for _, s := range validCases {
		if err := ValidateReadOnlySQL(s); err != nil {
			t.Fatalf("合法只读 SQL 被误拦截: %q, err=%v", s, err)
		}
	}

	invalidCases := []string{
		"",
		"   -- 仅注释",
		"SELECT 1; DROP TABLE dwd_wq_hour",
		"SELECT * FROM dwd_wq_hour;",
		"INSERT INTO dwd_wq_hour VALUES (1)",
		"UPDATE dwd_wq_hour SET cod_out = 0",
		"DELETE FROM dwd_wq_hour",
		"DROP TABLE ads_cockpit_kpi",
		"ALTER TABLE dwd_wq_hour ADD COLUMN x INT",
		"TRUNCATE TABLE dws_ops_day",
		"SELECT * FROM dwd_wq_hour INTO OUTFILE '/tmp/x.csv'",
		"SELECT * FROM dwd_wq_hour INTO DUMPFILE '/tmp/x.bin'",
		"PRAGMA table_info(dwd_wq_hour)",
	}
	for _, s := range invalidCases {
		if err := ValidateReadOnlySQL(s); err == nil {
			t.Fatalf("危险 SQL 未被拦截: %q", s)
		}
	}
}

func TestEvaluateQualityRulesAndIssueLifecycle(t *testing.T) {
	db := openIsolatedTestDB(t)
	migrateAllTestTables(t, db)
	baseDay, _ := seedSampleWarehouseInput(t, db)

	// 注入大量超值域 COD 脏数据，使 1 厂 QR-03 得分跌破 85
	var dirty []model.MetricPoint
	for i := 0; i < 40; i++ {
		dirty = append(dirty, model.MetricPoint{
			PlantID: 1,
			Code:    "cod_out",
			TS:      baseDay.Add(time.Duration(i) * time.Minute),
			Value:   950,
		})
	}
	if err := db.Create(&dirty).Error; err != nil {
		t.Fatalf("注入脏数据失败: %v", err)
	}

	engine := &Engine{DB: db, Cache: cache.NewMemory()}
	if _, err := engine.Run(context.Background(), "manual", 35); err != nil {
		t.Fatalf("含脏数据 ELT 运行失败: %v", err)
	}

	var issue dpIssueRow
	if err := db.Where("code = ?", "QI-ELT-1-QR-03").First(&issue).Error; err != nil {
		t.Fatalf("未生成预期的 QR-03 质量问题记录: %v", err)
	}
	if issue.Status != "open" {
		t.Fatalf("脏数据下 QR-03 问题状态期望 open，实际 %s", issue.Status)
	}

	// 修正脏数据后重跑，问题应自动 closed
	if err := db.Model(&model.MetricPoint{}).Where("plant_id = 1 AND code = 'cod_out' AND value > 800").Update("value", 16.0).Error; err != nil {
		t.Fatalf("修正脏数据失败: %v", err)
	}
	if _, err := engine.Run(context.Background(), "manual", 35); err != nil {
		t.Fatalf("修正数据后 ELT 运行失败: %v", err)
	}
	var updated dpIssueRow
	if err := db.Where("code = ?", "QI-ELT-1-QR-03").First(&updated).Error; err != nil {
		t.Fatalf("查询闭环后问题失败: %v", err)
	}
	if updated.Status != "closed" || updated.ClosedAt == nil {
		t.Fatalf("修正脏数据后 QR-03 问题应自动 closed 并填充 closed_at，实际 status=%s closedAt=%v", updated.Status, updated.ClosedAt)
	}
}

func TestReaderScopeIsolationAndCache(t *testing.T) {
	db := openIsolatedTestDB(t)
	migrateAllTestTables(t, db)
	seedSampleWarehouseInput(t, db)

	store := cache.NewMemory()
	engine := &Engine{DB: db, Cache: store}
	if _, err := engine.Run(context.Background(), "manual", 35); err != nil {
		t.Fatalf("ELT 初始化数据失败: %v", err)
	}

	ctx := context.Background()
	// 空厂站切片必须直接返回空结果
	if empty, err := LoadAdsCockpit(ctx, db, store, nil); err != nil || len(empty) != 0 {
		t.Fatalf("空 plantIDs 期望返回空切片，实际 len=%d err=%v", len(empty), err)
	}

	// 单厂站严格隔离
	p1, err := LoadAdsCockpit(ctx, db, store, []uint{1})
	if err != nil || len(p1) != 1 || p1[0].PlantID != 1 {
		t.Fatalf("LoadAdsCockpit 隔离失败: len=%d err=%v data=%+v", len(p1), err, p1)
	}
	trend1, err := LoadAdsOpsTrend(ctx, db, store, []uint{1}, 7)
	if err != nil || len(trend1) != 3 {
		t.Fatalf("LoadAdsOpsTrend 期望 1 厂 3 天数据，实际 len=%d err=%v", len(trend1), err)
	}
	gov1, err := LoadAdsGovReport(ctx, db, store, []uint{1}, "2026-12")
	if err != nil || len(gov1) != 1 || gov1[0].PlantID != 1 {
		t.Fatalf("LoadAdsGovReport 隔离失败: len=%d err=%v", len(gov1), err)
	}
	assess1, err := LoadAdsAssess(ctx, db, store, []uint{1})
	if err != nil || len(assess1) != 1 || assess1[0].PlantID != 1 {
		t.Fatalf("LoadAdsAssess 隔离失败: len=%d err=%v", len(assess1), err)
	}

	// 验证缓存命中：删除底层表记录后仍可从缓存读取原值
	if err := db.Where("plant_id = 1").Delete(&AdsCockpitKpi{}).Error; err != nil {
		t.Fatalf("模拟删除底层数据失败: %v", err)
	}
	p1Cached, err := LoadAdsCockpit(ctx, db, store, []uint{1})
	if err != nil || len(p1Cached) != 1 || p1Cached[0].PlantID != 1 {
		t.Fatalf("期望命中 dp:ads:cockpit:1 缓存，实际 len=%d err=%v", len(p1Cached), err)
	}
	// 无缓存调用时应直接查库返回空
	p1NoCache, err := LoadAdsCockpit(ctx, db, nil, []uint{1})
	if err != nil || len(p1NoCache) != 0 {
		t.Fatalf("绕过缓存后期望返回空切片，实际 len=%d err=%v", len(p1NoCache), err)
	}
}
