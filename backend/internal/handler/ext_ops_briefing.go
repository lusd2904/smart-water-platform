package handler

// ext_ops_briefing.go T37-09：水务集团日度运营简报引擎与系统运行健康可观测接口（全部只读）。
//
//	GET /api/cockpit/briefing        登录用户按自身 PlantIDs 数据范围读取；聚合污水/供水/排水/水利/安全/闭环六个板块
//	GET /api/system/health-metrics   仅 admin；进程与数据库连接池、物联网实时鲜度、核心表行数概览
//
// 口径铁律：先用 Migrator().HasTable 判表存在；表不存在、当前 PlantIDs 范围内无记录或查询失败时，
// 对应 metric.value 为 null、metric.status 为 missing，绝不编造数值，也不向前端抛 SQL 错误。

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var opsBriefingStartedAt = time.Now()

const (
	opsBriefWaterlogCm       = 15.0 // 积水深度超阈值（cm），与排水防汛预警口径一致
	opsBriefHydroHeartbeatH  = 2    // 水文到报时限（小时），与水利到报规则一致
	opsBriefMissingText      = "暂无数据（缺测）"
	opsBriefStatusMeasured   = "measured"
	opsBriefStatusMissing    = "missing"
	opsBriefRblWarnPct       = 10.0 // CJJ 92 一级漏损控制线
	opsBriefWwtpCompliantMsg = "出水COD/氨氮/总氮/总磷任一时点超出一级A限值即判该时点不达标"
)

// 出水达标限值（与 metric_defs 种子一致；监测时点内任一指标超限即不达标）
var opsBriefEffluentLimits = map[string]float64{"cod_out": 30, "nh3_out": 1.5, "tn_out": 10, "tp_out": 0.3}

type opsBriefMetric struct {
	Key    string   `json:"key"`
	Label  string   `json:"label"`
	Value  *float64 `json:"value"`
	Unit   string   `json:"unit"`
	Status string   `json:"status"`
	Note   string   `json:"note,omitempty"`
}

type opsBriefSection struct {
	Key     string           `json:"key"`
	Title   string           `json:"title"`
	Status  string           `json:"status"`
	Metrics []opsBriefMetric `json:"metrics"`
}

type opsBriefing struct {
	GeneratedAt     string            `json:"generatedAt"`
	OrgName         string            `json:"orgName"`
	OrgType         string            `json:"orgType"`
	ScopePlantCount int               `json:"scopePlantCount"`
	Sections        []opsBriefSection `json:"sections"`
	Highlights      []string          `json:"highlights"`
	MarkdownSummary string            `json:"markdownSummary"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/cockpit/briefing", h.opsBriefing)
		a.GET("/system/health-metrics", h.opsHealthMetrics)
	})
}

func opsBriefRound(v float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(v*p) / p
}

func opsBriefVal(v float64, n int) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	r := opsBriefRound(v, n)
	return &r
}

func opsBriefIntVal(n int64) *float64 {
	f := float64(n)
	return &f
}

func opsBriefMk(key, label, unit string, v *float64, note string) opsBriefMetric {
	st := opsBriefStatusMeasured
	if v == nil {
		st = opsBriefStatusMissing
	}
	return opsBriefMetric{Key: key, Label: label, Value: v, Unit: unit, Status: st, Note: note}
}

func opsBriefSec(key, title string, ms ...opsBriefMetric) opsBriefSection {
	st := opsBriefStatusMissing
	for _, m := range ms {
		if m.Value != nil {
			st = opsBriefStatusMeasured
			break
		}
	}
	return opsBriefSection{Key: key, Title: title, Status: st, Metrics: ms}
}

// opsBriefBuilder 持有数据库与 PlantIDs 范围，所有查询只读且防御性处理。
type opsBriefBuilder struct {
	db  *gorm.DB
	ids []uint
	now time.Time
}

func (b *opsBriefBuilder) has(table string) bool {
	return b.db != nil && len(b.ids) > 0 && b.db.Migrator().HasTable(table)
}

// scopedCount 返回范围内总记录数与满足条件的记录数；表缺失、范围内无记录或查询失败时 ok=false。
func (b *opsBriefBuilder) scopedCount(table, cond string, args ...any) (total, match int64, ok bool) {
	if !b.has(table) {
		return 0, 0, false
	}
	if err := b.db.Table(table).Where("plant_id IN ?", b.ids).Count(&total).Error; err != nil || total == 0 {
		return 0, 0, false
	}
	q := b.db.Table(table).Where("plant_id IN ?", b.ids)
	if cond != "" {
		q = q.Where(cond, args...)
	}
	if err := q.Count(&match).Error; err != nil {
		return 0, 0, false
	}
	return total, match, true
}

func (b *opsBriefBuilder) countMetric(key, label, unit, table, cond, note string, args ...any) opsBriefMetric {
	_, match, ok := b.scopedCount(table, cond, args...)
	if !ok {
		return opsBriefMk(key, label, unit, nil, note)
	}
	return opsBriefMk(key, label, unit, opsBriefIntVal(match), note)
}

// ---------- 污水厂 ----------
func (b *opsBriefBuilder) wwtp() opsBriefSection {
	var vol, eng, rate, online *float64
	since := b.now.Add(-24 * time.Hour)
	mpTable := "metric_points"
	if b.has(mpTable) {
		type agg struct {
			Code string
			N    int64
			S    float64
		}
		var rows []agg
		if err := b.db.Table(mpTable).Select("code, COUNT(*) AS n, COALESCE(SUM(value),0) AS s").
			Where("plant_id IN ? AND ts >= ? AND ts <= ? AND code IN ?", b.ids, since, b.now, []string{"inflow", "power"}).
			Group("code").Scan(&rows).Error; err == nil {
			var inflow, power float64
			var inN, pwN int64
			for _, r := range rows {
				switch r.Code {
				case "inflow":
					inflow, inN = r.S, r.N
				case "power":
					power, pwN = r.S, r.N
				}
			}
			if inN > 0 && inflow > 0 {
				vol = opsBriefVal(inflow/10000, 2)
				if pwN > 0 {
					eng = opsBriefVal(power/inflow, 3)
				}
			}
		}
		// 出水达标率：按 (厂, 时点) 判定，任一出水指标超限即不达标
		type pt struct {
			PlantID uint
			TS      time.Time
			Code    string
			Value   float64
		}
		var pts []pt
		codes := []string{"cod_out", "nh3_out", "tn_out", "tp_out"}
		if err := b.db.Table(mpTable).Select("plant_id, ts, code, value").
			Where("plant_id IN ? AND ts >= ? AND ts <= ? AND code IN ?", b.ids, since, b.now, codes).Scan(&pts).Error; err == nil && len(pts) > 0 {
			slots := map[string]bool{} // key -> 是否达标
			for _, p := range pts {
				k := fmt.Sprintf("%d|%d", p.PlantID, p.TS.Unix())
				ok, seen := slots[k]
				if !seen {
					ok = true
				}
				if lim, has := opsBriefEffluentLimits[p.Code]; has && p.Value > lim {
					ok = false
				}
				slots[k] = ok
			}
			good := 0
			for _, ok := range slots {
				if ok {
					good++
				}
			}
			rate = opsBriefVal(float64(good)/float64(len(slots))*100, 1)
		}
	}
	if _, match, ok := b.scopedCount("devices", "status = ?", "running"); ok {
		online = opsBriefIntVal(match)
	}
	return opsBriefSec("wwtp", "污水处理运行",
		opsBriefMk("inflow24h", "近24h累计处理水量", "万m³", vol, "metric_points.inflow 近24小时累计"),
		opsBriefMk("kwhPerTon", "平均吨水电耗", "kWh/m³", eng, "近24h用电量/处理水量"),
		opsBriefMk("effluentComplianceRate", "出水达标率", "%", rate, opsBriefWwtpCompliantMsg),
		opsBriefMk("onlineDevices", "在线设备数", "台", online, "devices.status=running"),
	)
}

// ---------- 供水 ----------
func (b *opsBriefBuilder) supply() opsBriefSection {
	var vol, nrw, rbl *float64
	yesterday := b.now.AddDate(0, 0, -1).Format("2006-01-02")
	if b.has("sup_daily_meters") {
		var r struct {
			N      int64
			Supply float64
			Sales  float64
		}
		if err := b.db.Table("sup_daily_meters").Select("COUNT(*) AS n, COALESCE(SUM(supply_wan_m3),0) AS supply, COALESCE(SUM(sales_wan_m3),0) AS sales").
			Where("plant_id IN ? AND stat_date = ?", b.ids, yesterday).Scan(&r).Error; err == nil && r.N > 0 && r.Supply > 0 {
			vol = opsBriefVal(r.Supply, 2)
			nrw = opsBriefVal((r.Supply-r.Sales)/r.Supply*100, 2)
		}
	}
	if b.has("sup_dma_daily_meters") {
		var latest struct{ D string }
		if err := b.db.Table("sup_dma_daily_meters").Select("MAX(stat_date) AS d").Where("plant_id IN ?", b.ids).Scan(&latest).Error; err == nil && latest.D != "" {
			var r struct {
				N   int64
				Avg float64
			}
			if err := b.db.Table("sup_dma_daily_meters").Select("COUNT(*) AS n, COALESCE(AVG(rbl_pct),0) AS avg").
				Where("plant_id IN ? AND stat_date = ?", b.ids, latest.D).Scan(&r).Error; err == nil && r.N > 0 {
				rbl = opsBriefVal(r.Avg, 2)
			}
		}
	}
	return opsBriefSec("supply", "城乡供水与漏损",
		opsBriefMk("supplyYesterday", "昨日总供水量", "万m³", vol, "sup_daily_meters 昨日合计"),
		opsBriefMk("nrwPct", "综合产销差", "%", nrw, "(供水量-售水量)/供水量"),
		opsBriefMk("rblPct", "CJJ 92 平均修正漏损率 RBL", "%", rbl, "sup_dma_daily_meters 最新统计日各 DMA 平均"),
	)
}

// ---------- 排水 ----------
func (b *opsBriefBuilder) drainage() opsBriefSection {
	var total, online, waterlog, permit *float64
	if t, m, ok := b.scopedCount("monitor_points", "online = ?", true); ok {
		total, online = opsBriefIntVal(t), opsBriefIntVal(m)
	}
	if b.has("dr_waterlog_points") && b.has("dr_waterlog_readings") {
		var n, over int64
		base := func() *gorm.DB {
			return b.db.Table("dr_waterlog_points p").
				Joins("JOIN dr_waterlog_readings r ON r.point_id = p.id AND r.ts = (SELECT MAX(r2.ts) FROM dr_waterlog_readings r2 WHERE r2.point_id = p.id)").
				Where("p.plant_id IN ?", b.ids)
		}
		if err := base().Count(&n).Error; err == nil && n > 0 {
			if err := base().Where("r.depth > ?", opsBriefWaterlogCm).Count(&over).Error; err == nil {
				waterlog = opsBriefIntVal(over)
			}
		}
	}
	if _, m, ok := b.scopedCount("households", "permit IN ?", []string{"临期", "过期"}); ok {
		permit = opsBriefIntVal(m)
	}
	return opsBriefSec("drainage", "排水防汛与管网",
		opsBriefMk("monitorTotal", "监测点总数", "个", total, "monitor_points"),
		opsBriefMk("monitorOnline", "监测点在线数", "个", online, "monitor_points.online=true"),
		opsBriefMk("waterlogOver", "积水超阈值点位数", "个", waterlog, fmt.Sprintf("最新积水深度 > %.0f cm", opsBriefWaterlogCm)),
		opsBriefMk("permitExpiring", "排污许可临期/过期排水户数", "户", permit, "households.permit 为临期或过期"),
	)
}

// ---------- 水利 ----------
func (b *opsBriefBuilder) hydro() opsBriefSection {
	var arrival, overFlood *float64
	if b.has("hyd_stations") && b.has("hyd_demo_heartbeats") {
		var stations int64
		if err := b.db.Table("hyd_stations").Where("plant_id IN ? AND kind = ?", b.ids, "水文站").Count(&stations).Error; err == nil && stations > 0 {
			sub := b.db.Table("hyd_stations").Select("id").Where("plant_id IN ? AND kind = ?", b.ids, "水文站")
			var hb, arrived int64
			if err := b.db.Table("hyd_demo_heartbeats").Where("kind = ? AND object_id IN (?)", "station", sub).Count(&hb).Error; err == nil && hb > 0 {
				limit := b.now.UTC().Add(-time.Duration(opsBriefHydroHeartbeatH) * time.Hour)
				if err := b.db.Table("hyd_demo_heartbeats").Where("kind = ? AND object_id IN (?) AND active = ? AND last_seen >= ?", "station", sub, true, limit).Count(&arrived).Error; err == nil {
					arrival = opsBriefVal(float64(arrived)/float64(stations)*100, 1)
				}
			}
		}
	}
	if b.has("hyd_reservoirs") && b.has("hyd_demo_asset_readings") {
		var n, over int64
		base := func() *gorm.DB {
			return b.db.Table("hyd_reservoirs r").
				Joins("JOIN hyd_demo_asset_readings a ON a.kind = 'reservoir' AND a.object_id = r.id").
				Where("r.plant_id IN ?", b.ids)
		}
		if err := base().Count(&n).Error; err == nil && n > 0 {
			if err := base().Where("a.value > r.flood_limit").Count(&over).Error; err == nil {
				overFlood = opsBriefIntVal(over)
			}
		}
	}
	return opsBriefSec("hydro", "水利水雨情与防汛",
		opsBriefMk("stationArrivalRate", "水文站点到报率", "%", arrival, fmt.Sprintf("心跳活跃且最近数据 ≤ %d 小时记为到报", opsBriefHydroHeartbeatH)),
		opsBriefMk("reservoirOverFloodLimit", "超汛限水库座数", "座", overFlood, "hyd_demo_asset_readings 水位 > hyd_reservoirs.flood_limit"),
	)
}

// ---------- 安全 ----------
func (b *opsBriefBuilder) safety() opsBriefSection {
	open := []string{"待整改", "整改中", "待验收"}
	hz := b.countMetric("hazardOpen", "待整改隐患数", "项", "safety_hazards", "status IN ?", "未闭环（待整改/整改中/待验收）", open)
	od := b.countMetric("hazardOverdue", "逾期督办数", "项", "safety_hazards", "status IN ? AND deadline < ?", "未闭环且已超整改期限", open, b.now)
	pm := b.countMetric("permitActive", "有效高危作业票数", "张", "safety_permits", "status = ?", "状态为作业中", "作业中")
	return opsBriefSec("safety", "安全生产与隐患", hz, od, pm)
}

// ---------- 闭环 ----------
func (b *opsBriefBuilder) workorder() opsBriefSection {
	al := b.countMetric("alarmUnclosed", "未关闭告警数", "条", "alarms", "status IN ?", "状态 open/ack", []string{"open", "ack"})
	wo := b.countMetric("workorderTodo", "待办工单数", "单", "work_orders", "status IN ?", "状态 pending/processing", []string{"pending", "processing"})
	return opsBriefSec("workorder", "预警与工单闭环", al, wo)
}

func (b *opsBriefBuilder) build(sc *mw.Scope) opsBriefing {
	sections := []opsBriefSection{b.wwtp(), b.supply(), b.drainage(), b.hydro(), b.safety(), b.workorder()}
	out := opsBriefing{
		GeneratedAt:     b.now.Format(time.RFC3339),
		OrgName:         sc.Org.Name,
		OrgType:         sc.Org.Type,
		ScopePlantCount: len(b.ids),
		Sections:        sections,
	}
	out.Highlights = opsBriefHighlights(sections)
	out.MarkdownSummary = opsBriefMarkdown(out)
	return out
}

func opsBriefMetricOf(sections []opsBriefSection, key string) *float64 {
	for _, s := range sections {
		for _, m := range s.Metrics {
			if m.Key == key {
				return m.Value
			}
		}
	}
	return nil
}

// opsBriefHighlights 仅依据已测得的数值生成重点关注项；缺测不产生任何摘要。
func opsBriefHighlights(sections []opsBriefSection) []string {
	hl := []string{}
	g := func(k string) *float64 { return opsBriefMetricOf(sections, k) }
	if v := g("effluentComplianceRate"); v != nil && *v < 100 {
		hl = append(hl, fmt.Sprintf("近24h出水达标率 %.1f%%，存在超限时点，需复核出水水质", *v))
	}
	if v := g("nrwPct"); v != nil && *v > opsBriefRblWarnPct {
		hl = append(hl, fmt.Sprintf("昨日综合产销差 %.2f%%，高于 %.0f%% 控制线", *v, opsBriefRblWarnPct))
	}
	if v := g("rblPct"); v != nil && *v > opsBriefRblWarnPct {
		hl = append(hl, fmt.Sprintf("CJJ 92 平均修正漏损率 %.2f%%，超过一级 %.0f%% 标准", *v, opsBriefRblWarnPct))
	}
	if v := g("waterlogOver"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("%d 个积水点位深度超过 %.0f cm 阈值", int64(*v), opsBriefWaterlogCm))
	}
	if v := g("permitExpiring"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("%d 户排水户排污许可临期或过期，需督促续办", int64(*v)))
	}
	if t, o := g("monitorTotal"), g("monitorOnline"); t != nil && o != nil && *o < *t {
		hl = append(hl, fmt.Sprintf("监测点离线 %d 个（在线 %d / 共 %d）", int64(*t-*o), int64(*o), int64(*t)))
	}
	if v := g("reservoirOverFloodLimit"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("%d 座水库水位超汛限，需落实防汛调度", int64(*v)))
	}
	if v := g("stationArrivalRate"); v != nil && *v < 100 {
		hl = append(hl, fmt.Sprintf("水文站点到报率 %.1f%%，存在未到报站点", *v))
	}
	if v := g("hazardOverdue"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("%d 项安全隐患已逾期未闭环，需加强督办", int64(*v)))
	}
	if v := g("alarmUnclosed"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("当前未关闭告警 %d 条", int64(*v)))
	}
	if v := g("workorderTodo"); v != nil && *v > 0 {
		hl = append(hl, fmt.Sprintf("待办工单 %d 单待处理", int64(*v)))
	}
	return hl
}

func opsBriefFmt(m opsBriefMetric) string {
	if m.Value == nil {
		return opsBriefMissingText
	}
	v := *m.Value
	s := ""
	if v == math.Trunc(v) && math.Abs(v) < 1e12 {
		s = fmt.Sprintf("%d", int64(v))
	} else {
		s = strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
	}
	return strings.TrimSpace(s + " " + m.Unit)
}

func opsBriefMarkdown(b opsBriefing) string {
	var sb strings.Builder
	name := b.OrgName
	if name == "" {
		name = "水务集团"
	}
	fmt.Fprintf(&sb, "# %s日度运营简报\n\n", name)
	fmt.Fprintf(&sb, "- 生成时间：%s\n- 数据范围：%d 座厂站\n\n", b.GeneratedAt, b.ScopePlantCount)
	sb.WriteString("## 重点关注\n\n")
	if len(b.Highlights) == 0 {
		sb.WriteString("- 当前已测得指标中未发现需要重点关注的异常或超限项（缺测板块不作判断）。\n")
	}
	for _, h := range b.Highlights {
		fmt.Fprintf(&sb, "- %s\n", h)
	}
	for i, s := range b.Sections {
		fmt.Fprintf(&sb, "\n## %d. %s", i+1, s.Title)
		if s.Status == opsBriefStatusMissing {
			sb.WriteString("（缺测）")
		}
		sb.WriteString("\n\n")
		for _, m := range s.Metrics {
			fmt.Fprintf(&sb, "- %s：%s\n", m.Label, opsBriefFmt(m))
		}
	}
	sb.WriteString("\n> 说明：缺测指标不做估算与补数，以实际接入数据为准。\n")
	return sb.String()
}

// opsBriefing GET /api/cockpit/briefing
func (h *H) opsBriefing(c *gin.Context) {
	sc := mw.Get(c)
	b := &opsBriefBuilder{db: h.DB, ids: sc.PlantIDs, now: time.Now()}
	resp.OK(c, b.build(sc))
}

// ---------- 系统健康可观测 ----------

var opsHealthCoreTables = []string{
	"orgs", "plants", "devices", "users", "metric_points", "alarms", "work_orders",
	"monitor_points", "households", "iot_device", "iot_point_latest",
	"sup_daily_meters", "sup_dma_daily_meters", "dr_waterlog_points", "hyd_stations", "hyd_reservoirs",
	"safety_hazards", "safety_permits",
}

// opsHealthMetrics GET /api/system/health-metrics（仅 admin）
func (h *H) opsHealthMetrics(c *gin.Context) {
	sc := mw.Get(c)
	if sc.Role != "admin" {
		resp.Fail(c, 403, "仅系统管理员可查看系统运行指标")
		return
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	out := gin.H{
		"uptimeSec":    int64(time.Since(opsBriefingStartedAt).Seconds()),
		"goVersion":    runtime.Version(),
		"numGoroutine": runtime.NumGoroutine(),
		"memAllocMB":   opsBriefRound(float64(ms.Alloc)/1024/1024, 2),
		"numGC":        ms.NumGC,
		"dbDriver":     nil,
		"dbStats":      nil,
	}
	if h.DB != nil {
		out["dbDriver"] = h.DB.Dialector.Name()
		if sqlDB, err := h.DB.DB(); err == nil && sqlDB != nil {
			st := sqlDB.Stats()
			out["dbStats"] = gin.H{"openConnections": st.OpenConnections, "inUse": st.InUse, "idle": st.Idle}
		}
	}
	out["iotFresh15mCount"] = nil
	tables := []gin.H{}
	if h.DB != nil {
		if h.DB.Migrator().HasTable("iot_point_latest") {
			var n int64
			since := time.Now().Add(-15 * time.Minute)
			if err := h.DB.Table("iot_point_latest").Where("q = ? AND source = ? AND recv_ts >= ?", 0, "mqtt", since).Count(&n).Error; err == nil {
				out["iotFresh15mCount"] = n
			}
		}
		for _, t := range opsHealthCoreTables {
			if !h.DB.Migrator().HasTable(t) {
				continue
			}
			var n int64
			if err := h.DB.Table(t).Count(&n).Error; err != nil {
				continue
			}
			tables = append(tables, gin.H{"table": t, "rows": n})
		}
	}
	out["coreTables"] = tables
	resp.OK(c, out)
}
