// 演示数据续写（T23）：本地演示库的小时级时序只生成到种子运行时刻，之后无人写入，
// 驾驶舱 24h 曲线、「今日」电耗药耗、设备与管网监测随时间推移全部变空。
// 开启 SW_DEMO_FEED=true 且库为本地 Docker MySQL 时：启动后先把各时序表补到当前整点，之后每 5 分钟检查一次；
// 新数据 = 前一天同一时刻的值 × (0.97~1.03) 随机扰动，保留日内曲线形态与超限点位。
// 时间全部按库内墙钟（NOW() / MAX(ts) 字符串）计算，不依赖 DSN 的 loc 设置。
// 默认关闭；生产 / 云上库不要开启（DSN 不是本地库时自动跳过）。不改 seed、model、handler.go。
package handler

import (
	"database/sql"
	"fmt"
	"os"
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
		if os.Getenv("SW_DEMO_FEED") != "true" {
			return
		}
		if os.Getenv("SW_DB_DRIVER") != "mysql" || !demoFeedLocalDB(os.Getenv("SW_DSN")) {
			fmt.Println("demo feed: 不是本地 Docker MySQL，已跳过")
			return
		}
		go func() {
			time.Sleep(15 * time.Second) // 等其余 ext 模块建表、补数完成
			if iotEnabled() {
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
			h.demoFeed()
			t := time.NewTicker(5 * time.Minute)
			defer t.Stop()
			for range t.C {
				h.demoFeed()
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
	if err := h.DB.Raw("SELECT DATE_FORMAT(NOW(), '%Y-%m-%d %H:00:00')").Row().Scan(&nowS); err != nil {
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
}

// demoFeedOne 每轮把源窗口 (last-24h, min(last, now-24h)] 整体平移 +1 天写回，
// 新行落在 (last, now] 内，不重复也不写到未来；缺口超过 24h 时循环多轮。返回新增行数。
func (h *H) demoFeedOne(t demoFeedTable, now time.Time) (int64, error) {
	keys := strings.Join(t.keys, ", ")
	vals := make([]string, len(t.nums))
	for i, c := range t.nums {
		vals[i] = "ROUND(" + c + " * (0.97 + RAND() * 0.06), 3)"
	}
	q := fmt.Sprintf("INSERT INTO %s (%s, ts, %s) SELECT %s, ts + INTERVAL 1 DAY, %s FROM %s WHERE ts > ? AND ts <= ?",
		t.name, keys, strings.Join(t.nums, ", "), keys, strings.Join(vals, ", "), t.name)
	if iotEnabled() {
		q += demoFeedIotFilter[t.name]
	}
	var total int64
	for round := 0; round < 60; round++ {
		var lastS sql.NullString
		if err := h.DB.Raw("SELECT DATE_FORMAT(MAX(ts), '%Y-%m-%d %H:%i:%s') FROM " + t.name).Row().Scan(&lastS); err != nil {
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
		r := h.DB.Exec(q, last.Add(-24*time.Hour).Format(demoFeedLayout), hi.Format(demoFeedLayout))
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
