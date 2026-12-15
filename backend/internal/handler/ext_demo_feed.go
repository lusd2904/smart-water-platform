// 演示数据续写已停用（T29-I1）：种子数据保持一次性生成，启动时不再向时序表补写或定时续写。
// 下方续写计算函数仅为既有测试保留，不由服务启动路径调用。
// IoT 时序保留策略独立运行；不改 seed、model、handler.go。
package handler

import (
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// demoFeedTable 一张小时级时序表：keys 为原样复制的维度列，nums 为加扰动的数值列（ts 列另行处理）
type demoFeedTable struct {
	name string
	keys []string
	nums []string
}

var demoFeedTables = []demoFeedTable{
	{"metric_points", []string{"plant_id", "code"}, []string{"value"}},                  // 厂站指标（水量、水质、电耗、药耗…）
	{"device_readings", []string{"device_id", "code"}, []string{"value"}},               // 关键设备运行数据
	{"monitor_readings", []string{"point_id"}, []string{"value"}},                       // 管网 / 泵站 / 排口监测
	{"dr_river_readings", []string{"section_id"}, []string{"cod", "nh3", "tp", "`do`"}}, // 河道断面水质
	{"dr_waterlog_readings", []string{"point_id"}, []string{"depth"}},                   // 易涝点积水
	{"ww_gas_readings", []string{"device_id", "gas", "plant_id"}, []string{"value"}},    // 有毒有害气体
}

const demoFeedLayout = "2006-01-02 15:04:05"

// t29i1DemoQuality 使用维护质量位，防止演示补写被 q=0 的实时查询接受。
const t29i1DemoQuality = 5

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if !iotRetentionEnabled() {
			return
		}
		if os.Getenv("SW_DB_DRIVER") != "mysql" || !demoFeedLocalDB(os.Getenv("SW_DSN")) {
			fmt.Println("IoT retention: 不是本地 Docker MySQL，已跳过")
			return
		}
		go func() {
			time.Sleep(15 * time.Second) // 等其余 ext 模块建表、补数完成
			h.iotRetentionPruneFromDBClock()
			// 此定时器只保留 IoT 历史清理，不再补写任何演示读数。
			t := time.NewTicker(5 * time.Minute)
			defer t.Stop()
			for range t.C {
				h.iotRetentionPruneFromDBClock()
			}
		}()
	})
}

// demoFeedLocalDB 只认 compose 内置 mysql 服务或本机回环地址
func demoFeedLocalDB(dsn string) bool {
	if i := strings.LastIndex(dsn, "@"); i >= 0 {
		dsn = dsn[i+1:]
	}
	for _, p := range []string{"tcp(mysql:", "tcp(127.0.0.1:", "tcp(localhost:"} {
		if strings.HasPrefix(dsn, p) {
			return true
		}
	}
	return false
}

// demoFeed 保留已有调用签名，但停用补写；SW_DEMO_FEED=true 也不会重新开启。
func (h *H) demoFeed() {
	fmt.Println("demo feed: 演示续写已停用，保留一次性种子")
}

// demoFeedOne 每轮把源窗口 (last-24h, min(last, now-24h)] 整体平移 +1 天写回，
// 仅供既有离线测试；防御性保留的低层写入会明确标为 demo_feed、q=5。
// 新行落在 (last, now] 内，不重复也不写到未来；缺口超过 24h 时循环多轮。返回新增行数。
func (h *H) demoFeedOne(t demoFeedTable, now time.Time) (int64, error) {
	if err := h.t29i1EnsureDemoProvenance(t); err != nil {
		return 0, err
	}
	if err := h.demoFeedEnsureIndex(t); err != nil {
		return 0, err
	}
	q := demoFeedSQL(t, h.DB.Dialector.Name(), iotEnabled())
	lastSQL := "SELECT DATE_FORMAT(MAX(ts), '%Y-%m-%d %H:%i:%s') FROM " + t.name
	if h.DB.Dialector.Name() == "sqlite" {
		lastSQL = "SELECT strftime('%Y-%m-%d %H:%M:%S', MAX(ts)) FROM " + t.name
	}
	var total int64
	for round := 0; round < 60; round++ {
		var lastS sql.NullString
		if err := h.DB.Raw(lastSQL).Row().Scan(&lastS); err != nil {
			return total, err
		}
		if !lastS.Valid {
			return total, nil // 空表：没有可参照的前一天数据
		}
		last, err := time.Parse(demoFeedLayout, lastS.String)
		if err != nil {
			return total, err
		}
		if !last.Before(now) {
			return total, nil
		}
		hi := now.Add(-24 * time.Hour)
		if last.Before(hi) {
			hi = last
		}
		lo := last.Add(-24 * time.Hour)
		if h.DB.Dialector.Name() == "sqlite" {
			// 小时级数据使用下一秒的半开边界，兼容带时区的 GORM 时间文本。
			lo, hi = lo.Add(time.Second), hi.Add(time.Second)
		}
		r := h.DB.Exec(q, lo.Format(demoFeedLayout), hi.Format(demoFeedLayout))
		if r.Error != nil {
			return total, r.Error
		}
		if r.RowsAffected == 0 {
			return total, nil // 源窗口无数据（缺口内有整天断档），不再空转
		}
		total += r.RowsAffected
	}
	return total, nil
}

// demoFeedIotFilter 物联网开启时追加到续写 SELECT 的条件：已绑定物联网的点位不再造数，
// 河道、易涝、气体表暂未接物联网，不过滤。
var demoFeedIotFilter = map[string]string{
	"monitor_readings": " AND point_id NOT IN (SELECT target_id FROM iot_bind WHERE target = 'monitor' AND target_id > 0)",
	"device_readings":  " AND (device_id, code) NOT IN (SELECT target_id, target_code FROM iot_bind WHERE target = 'device')",
	"metric_points":    " AND (plant_id, code) NOT IN (SELECT target_id, target_code FROM iot_bind WHERE target = 'metric')",
}

// demoFeedSQL 只在已有 ts 索引限定的一天窗口内运算，不额外查询历史基准。
// 相邻两天使用同一有界因子的比值，连续续写时中间因子抵消；长期幅度约为 ±1%，
// 而非把每日随机乘数不断累乘。保留三位小数，百分比另钳制到 [0, 100]。
func demoFeedSQL(t demoFeedTable, dialect string, iot bool) string {
	day, next, lo, hi := "TO_DAYS(ts)", "ts + INTERVAL 1 DAY", "GREATEST", "LEAST"
	if dialect == "sqlite" {
		day, next, lo, hi = "CAST(julianday(date(ts)) AS INTEGER)", "datetime(ts, '+1 day')", "MAX", "MIN"
	}
	factor := func(offset int) string {
		return fmt.Sprintf("(9950.0 + ((%s + %d) * 37 + %s * 17) %% 101)", day, offset, t.keys[0])
	}
	vals := make([]string, len(t.nums))
	for i, c := range t.nums {
		v := fmt.Sprintf("ROUND(%s * %s / %s, 3)", c, factor(1), factor(0))
		if t.name == "metric_points" {
			// SUBSTR 的精确后缀匹配覆盖所有 *_rate，包括字典中的八项百分比。
			v = fmt.Sprintf("CASE WHEN SUBSTR(code, -5) = '_rate' THEN %s(100, %s) ELSE %s END", hi, v, v)
		}
		vals[i] = fmt.Sprintf("%s(0, %s)", lo, v)
	}
	keys := strings.Join(t.keys, ", ")
	q := fmt.Sprintf("INSERT INTO %s (%s, ts, %s, q, source) SELECT %s, %s, %s, %d, 'demo_feed' FROM %s WHERE ts > ? AND ts <= ?",
		t.name, keys, strings.Join(t.nums, ", "), keys, next, strings.Join(vals, ", "), t29i1DemoQuality, t.name)
	if dialect == "sqlite" {
		q = strings.Replace(q, "ts > ? AND ts <= ?", "ts >= ? AND ts < ?", 1)
	}
	if iot {
		q += demoFeedIotFilter[t.name]
	}
	return q
}

// t29i1EnsureDemoProvenance 只在显式调用低层补写函数时补齐来源列；服务启动不执行。
// 旧表没有质量位时按缺测迁移，已有 q 列和旧读数不改写。迁移失败就拒绝补写。
func (h *H) t29i1EnsureDemoProvenance(t demoFeedTable) error {
	for _, column := range []struct{ name, definition string }{
		{"q", "TINYINT NOT NULL DEFAULT 1"},
		{"source", "VARCHAR(16) NOT NULL DEFAULT 'seed'"},
	} {
		if h.DB.Migrator().HasColumn(t.name, column.name) {
			continue
		}
		if err := h.DB.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", t.name, column.name, column.definition)).Error; err != nil {
			return err
		}
	}
	return nil
}

// demoFeedEnsureIndex 原模型只有维度在前的联合索引，不能支持跨维度时间窗口。
// 仅演示续写路径补建时间索引；首次建索引后，MAX、续写和清理均走窄范围索引。
func (h *H) demoFeedEnsureIndex(t demoFeedTable) error {
	name := "idx_demo_feed_" + t.name + "_ts"
	if h.DB.Migrator().HasIndex(t.name, name) {
		return nil
	}
	return h.DB.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (ts)", name, t.name)).Error
}

// demoFeedPrune 每表每轮最多删除一万行，每条语句独立提交，避免长事务。
// 环境开关与本地库双重保护；至少保留十四天，并显式限制截止点早于七天基线。
func (h *H) demoFeedPrune(now time.Time) (int64, error) {
	if os.Getenv("SW_DEMO_FEED") != "true" || !demoFeedLocalDB(os.Getenv("SW_DSN")) {
		return 0, nil
	}
	keep := 45
	if n, err := strconv.Atoi(os.Getenv("SW_DEMO_FEED_KEEP_DAYS")); err == nil {
		keep = n
	}
	if keep < 14 {
		keep = 14
	}
	// 使用日历运算，避免外部配置乘 time.Duration 后溢出而误删近期数据。
	if keep > 36500 {
		keep = 36500
	}
	cut := now.AddDate(0, 0, -keep)
	if baseline := now.AddDate(0, 0, -7); cut.After(baseline) {
		cut = baseline
	}
	var total int64
	for _, t := range demoFeedTables {
		if err := h.demoFeedEnsureIndex(t); err != nil {
			return total, err
		}
		// 续写暂时落后于墙钟时，仍保留表内最后七天，避免清空续写基线。
		var lastS sql.NullString
		lastSQL := "SELECT DATE_FORMAT(MAX(ts), '%Y-%m-%d %H:%i:%s') FROM " + t.name
		if h.DB.Dialector.Name() == "sqlite" {
			lastSQL = "SELECT strftime('%Y-%m-%d %H:%M:%S', MAX(ts)) FROM " + t.name
		}
		if err := h.DB.Raw(lastSQL).Row().Scan(&lastS); err != nil {
			return total, err
		}
		if !lastS.Valid {
			continue
		}
		last, err := time.Parse(demoFeedLayout, lastS.String)
		if err != nil {
			return total, err
		}
		tableCut := cut
		if baseline := last.AddDate(0, 0, -7); tableCut.After(baseline) {
			tableCut = baseline
		}
		q := "DELETE FROM " + t.name + " WHERE ts < ?"
		if h.DB.Migrator().HasTable("iot_bind") {
			q += demoFeedNonIotRows(t.name)
		}
		q += " ORDER BY ts ASC LIMIT 10000"
		if h.DB.Dialector.Name() == "sqlite" {
			// SQLite 默认不编译 DELETE ORDER BY LIMIT，使用等价的主键子查询。
			inner := "SELECT id FROM " + t.name + " WHERE ts < ?"
			if h.DB.Migrator().HasTable("iot_bind") {
				inner += demoFeedNonIotRows(t.name)
			}
			q = "DELETE FROM " + t.name + " WHERE id IN (" + inner + " ORDER BY ts ASC LIMIT 10000)"
		}
		r := h.DB.Exec(q, tableCut.Format(demoFeedLayout))
		if r.Error != nil {
			return total, r.Error
		}
		total += r.RowsAffected
	}
	return total, nil
}

// Generic demo pruning must leave IoT-bound points to SW_IOT_KEEP_DAYS and its
// independent enable switch. Unbound demo rows retain the existing policy.
func demoFeedNonIotRows(table string) string {
	switch table {
	case "device_readings":
		return " AND NOT EXISTS (SELECT 1 FROM iot_bind b WHERE b.target = 'device' AND b.target_id = device_readings.device_id AND b.target_code = device_readings.code)"
	case "monitor_readings":
		return " AND NOT EXISTS (SELECT 1 FROM iot_bind b WHERE b.target = 'monitor' AND b.target_id = monitor_readings.point_id)"
	case "metric_points":
		return " AND NOT EXISTS (SELECT 1 FROM iot_bind b WHERE b.target = 'metric' AND b.target_id = metric_points.plant_id AND b.target_code = metric_points.code)"
	default:
		return ""
	}
}

// IoT retention defaults to the demo-feed switch for compatibility; setting it
// to true runs retention independently when demo continuation is disabled.
func iotRetentionEnabled() bool {
	v := strings.TrimSpace(os.Getenv("SW_IOT_RETENTION_ENABLE"))
	if v == "" {
		return os.Getenv("SW_DEMO_FEED") == "true"
	}
	return strings.EqualFold(v, "true") || v == "1"
}

func iotRetentionKeepDays() int {
	keep := 45
	if n, err := strconv.Atoi(os.Getenv("SW_IOT_KEEP_DAYS")); err == nil {
		keep = n
	}
	if keep < 14 {
		keep = 14
	}
	if keep > 36500 {
		keep = 36500
	}
	return keep
}

// iotRetentionPruneFromDBClock uses the database wall clock, matching the
// timestamp storage convention used by the IoT reading tables.
func (h *H) iotRetentionPruneFromDBClock() {
	clock := "SELECT NOW()"
	if h.DB.Dialector.Name() == "sqlite" {
		clock = "SELECT datetime('now')"
	}
	var now time.Time
	if err := h.DB.Raw(clock).Scan(&now).Error; err != nil {
		fmt.Println("IoT retention clock:", err)
		return
	}
	if _, err := h.iotRetentionPrune(now); err != nil {
		fmt.Println("IoT retention 清理:", err)
	}
}

// iotRetentionPrune deletes expired IoT readings and hourly counters in
// bounded batches. The strict hour cutoff leaves the current hour untouched.
func (h *H) iotRetentionPrune(now time.Time) (int64, error) {
	if !iotRetentionEnabled() || os.Getenv("SW_DB_DRIVER") != "mysql" || !demoFeedLocalDB(os.Getenv("SW_DSN")) {
		return 0, nil
	}
	cut := now.AddDate(0, 0, -iotRetentionKeepDays())
	tables := []struct {
		name, column string
	}{
		{"device_readings", "ts"},
		{"monitor_readings", "ts"},
		{"iot_stats_hour", "hour"},
	}
	var total int64
	for _, table := range tables {
		if !h.DB.Migrator().HasTable(table.name) {
			continue
		}
		if table.name == "iot_stats_hour" && !h.DB.Migrator().HasIndex(table.name, "idx_iot_retention_hour") {
			if err := h.DB.Exec("CREATE INDEX idx_iot_retention_hour ON iot_stats_hour (hour)").Error; err != nil {
				return total, err
			}
		}
		q := fmt.Sprintf("DELETE FROM %s WHERE %s < ? ORDER BY %s ASC LIMIT 10000", table.name, table.column, table.column)
		if h.DB.Dialector.Name() == "sqlite" {
			q = fmt.Sprintf("DELETE FROM %s WHERE id IN (SELECT id FROM %s WHERE %s < ? ORDER BY %s ASC LIMIT 10000)", table.name, table.name, table.column, table.column)
		}
		r := h.DB.Exec(q, cut.Format(demoFeedLayout))
		if r.Error != nil {
			return total, r.Error
		}
		total += r.RowsAffected
	}
	return total, nil
}
