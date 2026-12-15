// 演示数据续写（T23）：本地演示库的小时级时序只生成到种子运行时刻，之后无人写入，
// 驾驶舱 24h 曲线、「今日」电耗药耗、设备与管网监测随时间推移全部变空。
// 开启 SW_DEMO_FEED=true 且库为本地 Docker MySQL 时：启动后先把各时序表补到当前整点，之后每 5 分钟检查一次；
// 新数据使用有界日扰动的比值，抵消前一天扰动，保留日内形态且避免随机游走。
// 时间全部按库内墙钟（NOW() / MAX(ts) 字符串）计算，不依赖 DSN 的 loc 设置。
// 默认关闭；生产 / 云上库不要开启（DSN 不是本地库时自动跳过）。不改 seed、model、handler.go。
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

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		demoEnabled := os.Getenv("SW_DEMO_FEED") == "true"
		if !demoEnabled && !iotRetentionEnabled() {
			return
		}
		if os.Getenv("SW_DB_DRIVER") != "mysql" || !demoFeedLocalDB(os.Getenv("SW_DSN")) {
			fmt.Println("demo feed / IoT retention: 不是本地 Docker MySQL，已跳过")
			return
		}
		go func() {
			time.Sleep(15 * time.Second) // 等其余 ext 模块建表、补数完成
			if demoEnabled && iotEnabled() {
				// 物联网开启：等 iot_bind 种子就绪，已绑定的点位改由 MQTT 实时写入，续写跳过
				select {
				case <-iotReady:
				case <-time.After(2 * time.Minute):
					fmt.Println("demo feed: 等待物联网种子超时，按当前 iot_bind 过滤")
				}
				if mon, dev, met, err := IotDemoSkipCounts(h.DB); err == nil {
					fmt.Printf("demo feed: 物联网已开启，跳过监测点 %d 个、设备读数 %d 项、厂级指标 %d 项\n", mon, dev, met)
				} else {
					fmt.Println("demo feed: 统计物联网绑定失败:", err)
				}
			}
			if demoEnabled {
				h.demoFeed()
			}
			h.iotRetentionPruneFromDBClock()
			t := time.NewTicker(5 * time.Minute)
			defer t.Stop()
			for range t.C {
				if demoEnabled {
					h.demoFeed()
				}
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

func (h *H) demoFeed() {
	var nowS string
	clock := "SELECT DATE_FORMAT(NOW(), '%Y-%m-%d %H:00:00')"
	if h.DB.Dialector.Name() == "sqlite" {
		clock = "SELECT strftime('%Y-%m-%d %H:00:00', 'now')"
	}
	if err := h.DB.Raw(clock).Row().Scan(&nowS); err != nil {
		fmt.Println("demo feed now:", err)
		return
	}
	now, err := time.Parse(demoFeedLayout, nowS)
	if err != nil {
		fmt.Println("demo feed now:", err)
		return
	}
	for _, t := range demoFeedTables {
		n, err := h.demoFeedOne(t, now)
		if err != nil {
			fmt.Println("demo feed", t.name+":", err)
			continue
		}
		if n > 0 {
			fmt.Printf("demo feed %s: +%d rows\n", t.name, n)
		}
	}
	if _, err := h.demoFeedPrune(now); err != nil {
		fmt.Println("demo feed 清理:", err)
	}
}

// demoFeedOne 每轮把源窗口 (last-24h, min(last, now-24h)] 整体平移 +1 天写回，
// 新行落在 (last, now] 内，不重复也不写到未来；缺口超过 24h 时循环多轮。返回新增行数。
func (h *H) demoFeedOne(t demoFeedTable, now time.Time) (int64, error) {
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
	q := fmt.Sprintf("INSERT INTO %s (%s, ts, %s) SELECT %s, %s, %s FROM %s WHERE ts > ? AND ts <= ?",
		t.name, keys, strings.Join(t.nums, ", "), keys, next, strings.Join(vals, ", "), t.name)
	if dialect == "sqlite" {
		q = strings.Replace(q, "ts > ? AND ts <= ?", "ts >= ? AND ts < ?", 1)
	}
	if iot {
		q += demoFeedIotFilter[t.name]
	}
	return q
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
