package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/config"
	"swplatform/internal/dataplatform"
	"swplatform/internal/dsl"
	"swplatform/internal/handler"
	mw "swplatform/internal/middleware"
	"swplatform/internal/migrate"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type mysqlIndexRow struct {
	KeyName string `gorm:"column:Key_name"`
}

// mysqlHasIndex 通过 SHOW INDEX 检查真实 MySQL 表上是否存在指定索引名。
func mysqlHasIndex(t *testing.T, db *gorm.DB, table, indexName string) bool {
	t.Helper()
	var rows []mysqlIndexRow
	if err := db.Raw(fmt.Sprintf("SHOW INDEX FROM `%s`", table)).Scan(&rows).Error; err != nil {
		t.Fatalf("查询表 %s 索引失败: %v", table, err)
	}
	for _, r := range rows {
		if r.KeyName == indexName {
			return true
		}
	}
	return false
}

// mysqlDropIndexIfExists 仅在索引存在时执行 DROP INDEX，确保迁移验证可重复执行。
func mysqlDropIndexIfExists(t *testing.T, db *gorm.DB, table, indexName string) {
	t.Helper()
	if !db.Migrator().HasTable(table) {
		return
	}
	if mysqlHasIndex(t, db, table, indexName) {
		if err := db.Exec(fmt.Sprintf("DROP INDEX `%s` ON `%s`", indexName, table)).Error; err != nil {
			t.Fatalf("删除表 %s 索引 %s 失败: %v", table, indexName, err)
		}
	}
}

// clearTablesIfExists 按顺序清空存在的数据表，避免跨用例污染且兼容全新空库。
func clearTablesIfExists(t *testing.T, db *gorm.DB, tables ...string) {
	t.Helper()
	for _, tbl := range tables {
		if !db.Migrator().HasTable(tbl) {
			continue
		}
		if err := db.Exec(fmt.Sprintf("DELETE FROM `%s`", tbl)).Error; err != nil {
			t.Fatalf("清理表 %s 失败: %v", tbl, err)
		}
	}
}

func countTableRows(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var cnt int64
	if err := db.Table(table).Count(&cnt).Error; err != nil {
		t.Fatalf("统计表 %s 行数失败: %v", table, err)
	}
	return cnt
}

func findResponseCookie(resp *http.Response, name string) *http.Cookie {
	for _, ck := range resp.Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

// TestMySQLMigrateAndIndexes 验证真实 MySQL 8.0 下版本化 SQL 迁移的首次建索引、二次幂等与 Verify 校验。
func TestMySQLMigrateAndIndexes(t *testing.T) {
	db := testutil.OpenTestMySQL(t)
	ctx := context.Background()

	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("AutoMigrate model.All() 失败: %v", err)
	}
	if err := dataplatform.AutoMigrate(db); err != nil {
		t.Fatalf("dataplatform.AutoMigrate 失败: %v", err)
	}

	// 重置迁移记录表与目标复合索引，确保本用例实际验证 SQL 脚本建索引过程。
	wantIndexes := []struct {
		table string
		index string
	}{
		{table: "metric_points", index: "idx_mp_code_ts_plant"},
		{table: "alarms", index: "idx_alarms_plant_status_created"},
		{table: "work_orders", index: "idx_workorders_plant_status_created"},
		{table: "dws_wq_day", index: "idx_dws_wq_day_month_plant"},
	}
	if db.Migrator().HasTable(migrate.TableName) {
		if err := db.Exec(fmt.Sprintf("DELETE FROM `%s`", migrate.TableName)).Error; err != nil {
			t.Fatalf("重置迁移记录表失败: %v", err)
		}
	}
	for _, item := range wantIndexes {
		mysqlDropIndexIfExists(t, db, item.table, item.index)
	}

	// 首次迁移应成功应用全部脚本
	res1, err := migrate.Run(ctx, db)
	if err != nil {
		t.Fatalf("首次执行 migrate.Run 失败: %v", err)
	}
	if len(res1.Applied) == 0 {
		t.Fatalf("首次执行 migrate.Run 期望 Applied 非空，实际为空")
	}

	// 二次迁移必须完全幂等（Applied 为空）
	res2, err := migrate.Run(ctx, db)
	if err != nil {
		t.Fatalf("第二次执行 migrate.Run 失败: %v", err)
	}
	if len(res2.Applied) != 0 {
		t.Fatalf("第二次执行 migrate.Run 期望幂等（Applied 为空），实际 applied=%v", res2.Applied)
	}

	// 核对真实 MySQL 8.0 SHOW INDEX 输出
	for _, item := range wantIndexes {
		if !mysqlHasIndex(t, db, item.table, item.index) {
			t.Fatalf("表 %s 缺少预期复合索引 %s", item.table, item.index)
		}
	}

	// 校验已应用迁移脚本完整且校验和未被篡改
	if err := migrate.Verify(ctx, db); err != nil {
		t.Fatalf("migrate.Verify 失败: %v", err)
	}
}

// TestMySQLTimeSeriesSQLPushdownAndLatest 验证真实 MySQL 8.0 下 DATE_FORMAT 下推聚合、ROW_NUMBER() 窗口函数与 SeriesMulti 批查。
func TestMySQLTimeSeriesSQLPushdownAndLatest(t *testing.T) {
	db := testutil.OpenTestMySQL(t)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("AutoMigrate model.All() 失败: %v", err)
	}

	clean := func() {
		clearTablesIfExists(t, db, "metric_points", "plants", "orgs")
	}
	clean()
	t.Cleanup(clean)

	org := model.Org{Code: "TS_MYSQL_ORG", Name: "时序测试组织", Type: "plant", Path: "/1/"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatalf("创建测试组织失败: %v", err)
	}
	plant := model.Plant{
		OrgID:     org.ID,
		BizType:   "wwtp",
		Name:      "时序测试污水厂",
		ShortName: "时序厂",
		Capacity:  10,
		Process:   "AAO_DEEP",
		Status:    "running",
	}
	if err := db.Create(&plant).Error; err != nil {
		t.Fatalf("创建测试厂站失败: %v", err)
	}

	// 使用整秒本地时间，避免 MySQL DATETIME 零小数秒精度引起舍入差异。
	h10 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	h11 := h10.Add(time.Hour)
	h12 := h11.Add(time.Hour)

	pts := []model.MetricPoint{
		{PlantID: plant.ID, Code: "inflow", TS: h10.Add(5 * time.Minute), Value: 100},
		{PlantID: plant.ID, Code: "inflow", TS: h10.Add(35 * time.Minute), Value: 150},
		{PlantID: plant.ID, Code: "inflow", TS: h11.Add(10 * time.Minute), Value: 220},
		// 同时间戳写入两条 cod_out，验证 ROW_NUMBER() 按 id DESC 胜出规则。
		{PlantID: plant.ID, Code: "cod_out", TS: h10.Add(15 * time.Minute), Value: 18.0},
		{PlantID: plant.ID, Code: "cod_out", TS: h10.Add(45 * time.Minute), Value: 22.0},
		{PlantID: plant.ID, Code: "cod_out", TS: h11.Add(20 * time.Minute), Value: 15.5},
		{PlantID: plant.ID, Code: "cod_out", TS: h11.Add(20 * time.Minute), Value: 14.2},
	}
	for i := range pts {
		if err := db.Create(&pts[i]).Error; err != nil {
			t.Fatalf("写入测试时序点 %d 失败: %v", i, err)
		}
	}

	store := &ts.SQLStore{DB: db}
	metrics := map[string]dsl.MetricInfo{
		"inflow":  {Code: "inflow", Name: "进水量", Unit: "m³", Agg: "sum"},
		"cod_out": {Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"},
	}
	names := map[uint]string{plant.ID: plant.ShortName}

	// 1. 验证 DATE_FORMAT(ts, '%Y-%m-%d %H:00') SQL 下推小时聚合
	res, err := store.Execute(dsl.Query{
		Metrics:     []string{"inflow", "cod_out"},
		PlantIDs:    []uint{plant.ID},
		GroupBy:     "time",
		Granularity: "hour",
		TimeRange:   dsl.TimeRange{Start: h10, End: h12},
	}, metrics, names)
	if err != nil {
		t.Fatalf("SQLStore.Execute 失败: %v", err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("期望聚合返回 2 个小时桶，实际 %d: %+v", len(res.Rows), res.Rows)
	}
	rowByDim := make(map[string]map[string]any, len(res.Rows))
	for _, row := range res.Rows {
		rowByDim[fmt.Sprint(row["dim"])] = row
	}
	want10 := h10.Format("2006-01-02 15:00")
	want11 := h11.Format("2006-01-02 15:00")

	r10 := rowByDim[want10]
	if r10 == nil {
		t.Fatalf("缺少小时桶 %s，实际 %+v", want10, res.Rows)
	}
	if got, _ := r10["inflow"].(float64); math.Abs(got-250.0) > 0.001 {
		t.Fatalf("小时桶 %s inflow 期望 250.0，实际 %v", want10, got)
	}
	if got, _ := r10["cod_out"].(float64); math.Abs(got-20.0) > 0.001 {
		t.Fatalf("小时桶 %s cod_out 期望 20.0，实际 %v", want10, got)
	}

	r11 := rowByDim[want11]
	if r11 == nil {
		t.Fatalf("缺少小时桶 %s，实际 %+v", want11, res.Rows)
	}
	if got, _ := r11["inflow"].(float64); math.Abs(got-220.0) > 0.001 {
		t.Fatalf("小时桶 %s inflow 期望 220.0，实际 %v", want11, got)
	}
	if got, _ := r11["cod_out"].(float64); math.Abs(got-14.85) > 0.001 {
		t.Fatalf("小时桶 %s cod_out 期望 14.85，实际 %v", want11, got)
	}

	// 2. 验证 ROW_NUMBER() OVER (PARTITION BY code ORDER BY ts DESC, id DESC)
	latest, err := store.Latest(plant.ID, []string{"inflow", "cod_out"})
	if err != nil {
		t.Fatalf("SQLStore.Latest 失败: %v", err)
	}
	if math.Abs(latest["inflow"]-220.0) > 0.001 {
		t.Fatalf("Latest inflow 期望 220.0，实际 %v", latest["inflow"])
	}
	if math.Abs(latest["cod_out"]-14.2) > 0.001 {
		t.Fatalf("Latest cod_out 期望 14.2（同时间戳取更大 id），实际 %v", latest["cod_out"])
	}

	// 3. 验证 SeriesMulti 完整时间序列批查
	multi, err := store.SeriesMulti(plant.ID, []string{"inflow", "cod_out"}, h10, h12)
	if err != nil {
		t.Fatalf("SQLStore.SeriesMulti 失败: %v", err)
	}
	if len(multi["inflow"]) != 3 || len(multi["cod_out"]) != 4 {
		t.Fatalf("SeriesMulti 返回点数不符合预期: inflow=%d cod_out=%d", len(multi["inflow"]), len(multi["cod_out"]))
	}
	for code, series := range multi {
		for i := 1; i < len(series); i++ {
			if series[i].TS.Before(series[i-1].TS) {
				t.Fatalf("SeriesMulti 指标 %s 时间戳未按升序排列", code)
			}
		}
	}
}

// TestMySQLDataPlatformELTIdempotent 验证真实 MySQL 8.0 下 ODS→DWD→DWS→ADS 全链路 ELT 连续运行两次完全幂等（覆盖 ON DUPLICATE KEY UPDATE 分支）。
func TestMySQLDataPlatformELTIdempotent(t *testing.T) {
	db := testutil.OpenTestMySQL(t)
	ctx := context.Background()

	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("AutoMigrate model.All() 失败: %v", err)
	}
	if err := dataplatform.AutoMigrate(db); err != nil {
		t.Fatalf("dataplatform.AutoMigrate 失败: %v", err)
	}

	cleanTables := []string{
		"dp_elt_runs",
		"ads_assess_score",
		"ads_gov_report",
		"ads_cockpit_kpi",
		"dws_ops_day",
		"dws_energy_day",
		"dws_wq_day",
		"dwd_alarm_event",
		"dwd_energy_hour",
		"dwd_wq_hour",
		"work_orders",
		"alarms",
		"metric_points",
		"devices",
		"plants",
		"orgs",
	}
	clearTablesIfExists(t, db, cleanTables...)
	t.Cleanup(func() { clearTablesIfExists(t, db, cleanTables...) })

	org := model.Org{Code: "ELT_MYSQL_ORG", Name: "数仓测试组织", Type: "plant", Path: "/1/"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatalf("创建测试组织失败: %v", err)
	}
	plant := model.Plant{
		OrgID:     org.ID,
		BizType:   "wwtp",
		Name:      "数仓测试净化厂",
		ShortName: "数仓厂",
		Capacity:  10,
		Process:   "AAO_DEEP",
		Status:    "running",
	}
	if err := db.Create(&plant).Error; err != nil {
		t.Fatalf("创建测试厂站失败: %v", err)
	}

	devs := []model.Device{
		{PlantID: plant.ID, Code: "MYSQL-DEV-01", Name: "1#鼓风机", Status: "running"},
		{PlantID: plant.ID, Code: "MYSQL-DEV-02", Name: "2#提升泵", Status: "stopped"},
	}
	if err := db.Create(&devs).Error; err != nil {
		t.Fatalf("写入测试设备失败: %v", err)
	}

	baseDay := time.Date(2026, 12, 18, 0, 0, 0, 0, time.Local)
	var pts []model.MetricPoint
	for d := 0; d < 2; d++ {
		for _, hour := range []int{0, 12} {
			tsPoint := baseDay.AddDate(0, 0, d).Add(time.Duration(hour) * time.Hour)
			pts = append(pts,
				model.MetricPoint{PlantID: plant.ID, Code: "inflow", TS: tsPoint, Value: 4000},
				model.MetricPoint{PlantID: plant.ID, Code: "power", TS: tsPoint, Value: 1200},
				model.MetricPoint{PlantID: plant.ID, Code: "pac", TS: tsPoint, Value: 15},
				model.MetricPoint{PlantID: plant.ID, Code: "carbon", TS: tsPoint, Value: 20},
				model.MetricPoint{PlantID: plant.ID, Code: "sludge", TS: tsPoint, Value: 3.2},
				model.MetricPoint{PlantID: plant.ID, Code: "cod_in", TS: tsPoint, Value: 250},
				model.MetricPoint{PlantID: plant.ID, Code: "nh3_in", TS: tsPoint, Value: 28},
				model.MetricPoint{PlantID: plant.ID, Code: "tn_in", TS: tsPoint, Value: 35},
				model.MetricPoint{PlantID: plant.ID, Code: "tp_in", TS: tsPoint, Value: 4.1},
				model.MetricPoint{PlantID: plant.ID, Code: "cod_out", TS: tsPoint, Value: 18},
				model.MetricPoint{PlantID: plant.ID, Code: "nh3_out", TS: tsPoint, Value: 0.6},
				model.MetricPoint{PlantID: plant.ID, Code: "tn_out", TS: tsPoint, Value: 7.5},
				model.MetricPoint{PlantID: plant.ID, Code: "tp_out", TS: tsPoint, Value: 0.18},
				model.MetricPoint{PlantID: plant.ID, Code: "do_avg", TS: tsPoint, Value: 2.2},
				model.MetricPoint{PlantID: plant.ID, Code: "mlss", TS: tsPoint, Value: 3600},
			)
		}
	}
	if err := db.CreateInBatches(&pts, 200).Error; err != nil {
		t.Fatalf("写入测试时序点失败: %v", err)
	}

	alarms := []model.Alarm{
		{Base: model.Base{CreatedAt: baseDay.Add(8 * time.Hour)}, PlantID: plant.ID, Level: 1, Source: "ai", Title: "出水COD偏高", Status: "open"},
		{Base: model.Base{CreatedAt: baseDay.AddDate(0, 0, 1).Add(9 * time.Hour)}, PlantID: plant.ID, Level: 2, Source: "rule", Title: "液位波动", Status: "closed"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatalf("写入测试告警失败: %v", err)
	}
	wos := []model.WorkOrder{
		{Base: model.Base{CreatedAt: baseDay.Add(10 * time.Hour)}, Code: "MYSQL-WO-001", PlantID: plant.ID, Type: "维修", Title: "检修风机", Status: "pending"},
		{Base: model.Base{CreatedAt: baseDay.AddDate(0, 0, 1).Add(14 * time.Hour)}, Code: "MYSQL-WO-002", PlantID: plant.ID, Type: "巡检", Title: "例行巡检", Status: "done"},
	}
	if err := db.Create(&wos).Error; err != nil {
		t.Fatalf("写入测试工单失败: %v", err)
	}

	engine := &dataplatform.Engine{DB: db, Cache: cache.NewMemory()}
	run1, err := engine.Run(ctx, "manual", 35)
	if err != nil {
		t.Fatalf("首次 ELT 运行失败: %v", err)
	}
	if run1.Status != "success" {
		t.Fatalf("首次 ELT 状态期望 success，实际 %s (%s)", run1.Status, run1.ErrorMsg)
	}

	targetTables := []string{
		"dwd_wq_hour",
		"dwd_energy_hour",
		"dwd_alarm_event",
		"dws_wq_day",
		"dws_energy_day",
		"dws_ops_day",
		"ads_cockpit_kpi",
		"ads_gov_report",
		"ads_assess_score",
	}
	counts1 := make(map[string]int64, len(targetTables))
	for _, tbl := range targetTables {
		cnt := countTableRows(t, db, tbl)
		if cnt <= 0 {
			t.Fatalf("首次 ELT 后数仓表 %s 应有真实数据，实际行数 %d", tbl, cnt)
		}
		counts1[tbl] = cnt
	}

	run2, err := engine.Run(ctx, "scheduled", 35)
	if err != nil {
		t.Fatalf("第二次 ELT 运行失败: %v", err)
	}
	if run2.Status != "success" {
		t.Fatalf("第二次 ELT 状态期望 success，实际 %s (%s)", run2.Status, run2.ErrorMsg)
	}
	for _, tbl := range targetTables {
		cnt2 := countTableRows(t, db, tbl)
		if cnt2 != counts1[tbl] {
			t.Fatalf("数仓表 %s 幂等性校验失败：首轮 %d 行，次轮 %d 行", tbl, counts1[tbl], cnt2)
		}
	}
	if runs := countTableRows(t, db, "dp_elt_runs"); runs != 2 {
		t.Fatalf("期望 dp_elt_runs 记录 2 条流水，实际 %d", runs)
	}
}

// TestMySQLCookieAuthRevokeAndMaxBody 验证真实 MySQL 8.0 下 HttpOnly Cookie 登录/鉴权/登出吊销及 10MB 请求体上限。
func TestMySQLCookieAuthRevokeAndMaxBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SW_UPLOAD_DIR", t.TempDir())
	t.Setenv("SW_IOT_ENABLE", "false")

	db := testutil.OpenTestMySQL(t)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("AutoMigrate model.All() 失败: %v", err)
	}

	const (
		orgCode  = "MYSQL_AUTH_ORG"
		roleCode = "admin"
		username = "mysql_cookie_admin"
		testPass = "TestOnly#12345"
	)

	db.Where("username = ?", username).Delete(&model.User{})
	db.Where("code = ?", orgCode).Delete(&model.Org{})

	org := model.Org{Code: orgCode, Name: "认证测试组织", Type: "group", Path: "/1/"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatalf("创建认证测试组织失败: %v", err)
	}
	if err := db.Model(&org).Update("path", fmt.Sprintf("/%d/", org.ID)).Error; err != nil {
		t.Fatalf("更新测试组织路径失败: %v", err)
	}

	var role model.Role
	if err := db.Where("code = ?", roleCode).First(&role).Error; err != nil {
		role = model.Role{Code: roleCode, Name: "系统管理员", Perms: "*"}
		if err := db.Create(&role).Error; err != nil {
			t.Fatalf("创建管理员角色失败: %v", err)
		}
	}

	hashed, err := auth.HashErr(testPass)
	if err != nil {
		t.Fatalf("生成测试 bcrypt 哈希失败: %v", err)
	}
	user := model.User{
		Username:     username,
		Password:     hashed,
		Name:         "MySQL认证测试员",
		OrgID:        org.ID,
		RoleID:       role.ID,
		TokenVersion: 1,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("创建测试管理员用户失败: %v", err)
	}

	t.Cleanup(func() {
		db.Where("id = ?", user.ID).Delete(&model.User{})
		db.Where("id = ?", org.ID).Delete(&model.Org{})
		if db.Migrator().HasTable("biz_audit_logs") {
			db.Exec("DELETE FROM `biz_audit_logs` WHERE `username` = ?", username)
		}
	})

	mem := cache.NewMemory()
	mw.SetCache(mem)
	t.Cleanup(func() {
		mw.SetAllowTileQueryToken(false)
		mw.SetCache(nil)
	})

	seedOff := false
	cfg := config.Config{
		CookieSecureMode:    "auto",
		CookieSameSite:      "lax",
		AllowTileQueryToken: false,
		LoginMaxFails:       10,
		LoginLockMin:        10,
		LoginIPPer5Min:      30,
	}
	h := &handler.H{
		DB:       db,
		Signer:   auth.NewSigner("test-only-integration-secret"),
		TS:       ts.SQLStore{DB: db},
		AI:       ai.New(cfg),
		Cache:    mem,
		DemoSeed: &seedOff,
		Config:   &cfg,
	}

	r := gin.New()
	r.Use(mw.MaxBodySize(10<<20, 50<<20))
	h.Register(r)

	// 1. 登录并校验 HttpOnly + SameSite=Lax Cookie
	loginBody, _ := json.Marshal(map[string]string{
		"username": username,
		"password": testPass,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("登录应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	loginCookie := findResponseCookie(w.Result(), mw.AuthCookieName)
	if loginCookie == nil {
		t.Fatalf("登录响应缺少 %s Cookie", mw.AuthCookieName)
	}
	if !loginCookie.HttpOnly {
		t.Fatalf("会话 Cookie 必须设置 HttpOnly=true")
	}
	if loginCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("会话 Cookie SameSite 期望 Lax，实际 %v", loginCookie.SameSite)
	}

	// 2. 仅凭 Cookie 访问 /api/auth/me 应返回 200
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("仅凭 Cookie 访问 /api/auth/me 应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 3. 仅凭 Cookie 调用 /api/auth/logout 应清除 Cookie 并吊销 jti
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("仅凭 Cookie 登出应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	cleared := findResponseCookie(w.Result(), mw.AuthCookieName)
	if cleared == nil {
		t.Fatalf("登出响应缺少清除 Cookie")
	}
	if cleared.MaxAge > 0 {
		t.Fatalf("登出 Cookie MaxAge 应 <= 0，实际 %d", cleared.MaxAge)
	}

	// 4. 复用已吊销旧 Cookie 再次访问 /api/auth/me 必须返回 401
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: mw.AuthCookieName, Value: loginCookie.Value})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("复用已登出旧 Cookie 访问 /api/auth/me 应返回 401，实际 %d", w.Code)
	}

	// 5. 发送超过 10MB 请求体到非上传接口必须返回 413
	oversized := bytes.Repeat([]byte("a"), (10<<20)+1024)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超过 10MB 请求体应返回 413，实际 %d", w.Code)
	}
}

// TestMySQLZeroDemoSeedRegister 验证真实 MySQL 8.0 下关闭 DemoSeed 执行完整 h.Register 不写入任何演示数据（H1 闭环验证）。
func TestMySQLZeroDemoSeedRegister(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SW_UPLOAD_DIR", t.TempDir())
	t.Setenv("SW_IOT_ENABLE", "false")

	db := testutil.OpenTestMySQL(t)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("AutoMigrate model.All() 失败: %v", err)
	}
	if err := dataplatform.AutoMigrate(db); err != nil {
		t.Fatalf("dataplatform.AutoMigrate 失败: %v", err)
	}

	// 清理核心演示表并仅保留 1 个最小组织、1 个 admin 角色与 1 个管理员用户。
	tablesToClean := []string{
		"metric_points",
		"devices",
		"alarms",
		"work_orders",
		"plants",
		"dp_assets",
		"dp_sources",
		"ai_knowledge",
		"pub_appeals",
		"iot_device",
		"iot_product",
		"users",
		"roles",
		"orgs",
	}
	clearTablesIfExists(t, db, tablesToClean...)

	org := model.Org{Code: "ZERO_SEED_ORG", Name: "零演示测试组织", Type: "group", Path: "/1/"}
	if err := db.Create(&org).Error; err != nil {
		t.Fatalf("创建最小组织失败: %v", err)
	}
	if err := db.Model(&org).Update("path", fmt.Sprintf("/%d/", org.ID)).Error; err != nil {
		t.Fatalf("更新最小组织路径失败: %v", err)
	}
	role := model.Role{Code: "admin", Name: "系统管理员", Perms: "*"}
	if err := db.Create(&role).Error; err != nil {
		t.Fatalf("创建最小管理员角色失败: %v", err)
	}
	hashed, err := auth.HashErr("ZeroSeed#2026")
	if err != nil {
		t.Fatalf("生成测试管理员哈希失败: %v", err)
	}
	admin := model.User{
		Username:     "zero_seed_admin",
		Password:     hashed,
		Name:         "零演示管理员",
		OrgID:        org.ID,
		RoleID:       role.ID,
		TokenVersion: 1,
	}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatalf("创建最小管理员用户失败: %v", err)
	}

	mem := cache.NewMemory()
	mw.SetCache(mem)
	t.Cleanup(func() {
		mw.SetAllowTileQueryToken(false)
		mw.SetCache(nil)
		clearTablesIfExists(t, db, "users", "roles", "orgs")
	})

	seedOff := false
	cfg := config.Config{}
	h := &handler.H{
		DB:       db,
		Signer:   auth.NewSigner("test-only-zero-seed-secret"),
		TS:       ts.SQLStore{DB: db},
		AI:       ai.New(cfg),
		Cache:    mem,
		DemoSeed: &seedOff,
		Config:   &cfg,
	}

	r := gin.New()
	h.Register(r)

	// 核对核心演示表均为 0 行（ai_knowledge 为仓库实际表名）。
	zeroTables := []string{
		"plants",
		"metric_points",
		"devices",
		"dp_assets",
		"ai_knowledge",
		"dp_sources",
		"pub_appeals",
		"iot_product",
		"iot_device",
	}
	for _, tbl := range zeroTables {
		if !db.Migrator().HasTable(tbl) {
			continue
		}
		if cnt := countTableRows(t, db, tbl); cnt != 0 {
			t.Fatalf("DemoSeed=false 执行 h.Register 后表 %s 仍写入 %d 行演示数据", tbl, cnt)
		}
	}

	// users 表应仅保留预置的 1 个管理员，绝不自动写入 banzu 等演示账号。
	if userCnt := countTableRows(t, db, "users"); userCnt != 1 {
		t.Fatalf("DemoSeed=false 时 users 表应仅保留 1 个管理员，实际 %d", userCnt)
	}
	var banzuCnt int64
	if err := db.Model(&model.User{}).Where("username = ?", "banzu").Count(&banzuCnt).Error; err != nil {
		t.Fatalf("查询 banzu 账号失败: %v", err)
	}
	if banzuCnt != 0 {
		t.Fatalf("DemoSeed=false 时不应创建 banzu 演示账号，实际 %d", banzuCnt)
	}
}
