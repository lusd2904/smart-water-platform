package handler

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/dsl"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// aiTryCrossDomainAsk 处理跨域（集团/供水/排水/水利/AI中心）及非单表15项指标的自然语言问数。
// 所有查询严格按 mw.Get(c).PlantIDs 过滤，表缺失或无记录时诚实返回缺测/无记录，不编造数值。
// 返回 map 中若含 "result"，类型严格为 *dsl.Result。
func (h *H) aiTryCrossDomainAsk(c *gin.Context, msg string) (gin.H, bool) {
	if out, ok := h.aiTryEnterpriseAsk(c, msg); ok {
		return out, true
	}
	topic := aiCrossTopic(msg)
	if topic == "" {
		return nil, false
	}
	sc := mw.Get(c)
	if h.DB == nil {
		return h.aiCrossResp(msg, "数据库未初始化，当前暂无可查询数据。", nil, 0.5, nil, nil), true
	}
	if len(sc.PlantIDs) == 0 {
		return h.aiCrossResp(msg, "当前组织视角未关联授权厂站，无法查询业务数据。", nil, 1.0, nil, nil), true
	}
	switch topic {
	case "briefing":
		return h.aiAskBriefing(sc, msg), true
	case "ai_false_rate":
		return h.aiAskVisionFalseRate(sc, msg), true
	case "ai_vision":
		return h.aiAskVisionEvents(sc, msg), true
	case "ai_energy_adopt":
		return h.aiAskEnergyAdopt(sc, msg), true
	case "ai_model_calls":
		return h.aiAskModelCalls(sc, msg), true
	case "ai_predict":
		return h.aiAskPredictTrend(sc, msg), true
	case "supply_pumphouse":
		return h.aiAskSupplyPumphouse(sc, msg), true
	case "supply_leak":
		return h.aiAskSupplyLeak(sc, msg), true
	case "supply_quality":
		return h.aiAskSupplyQuality(sc, msg), true
	case "supply_overview":
		return h.aiAskSupplyOverview(sc, msg), true
	case "drainage_outfall":
		return h.aiAskDrainageOutfall(sc, msg), true
	case "drainage_pump":
		return h.aiAskDrainagePump(sc, msg), true
	case "drainage_waterlog":
		return h.aiAskDrainageWaterlog(sc, msg), true
	case "hydro_overlimit":
		return h.aiAskHydroOverLimit(sc, msg), true
	case "hydro_rain":
		return h.aiAskHydroRain(sc, msg), true
	case "hydro_project":
		return h.aiAskHydroProjectLevee(sc, msg), true
	case "wwtp_compliance":
		return h.aiAskEffluentCompliance(sc, msg), true
	case "wwtp_yoy":
		return h.aiAskInflowYoY(sc, msg), true
	case "alarms":
		return h.aiAskAlarms(sc, msg), true
	case "fault_devices":
		return h.aiAskFaultDevices(sc, msg), true
	}
	return nil, false
}

// aiCrossTopic 识别跨域与非单表问数主题（优先级从专指到泛指）。
func aiCrossTopic(msg string) string {
	s := strings.ReplaceAll(strings.TrimSpace(msg), " ", "")
	ls := strings.ToLower(s)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	hasLow := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(ls, w) {
				return true
			}
		}
		return false
	}

	switch {
	case has("交接班", "简报", "早报", "晚报"):
		return "briefing"
	case has("误报率", "误报"):
		return "ai_false_rate"
	case has("视觉识别", "识别事件", "识别告警") || (has("视觉") && has("告警", "事件")):
		return "ai_vision"
	case has("采纳率", "节能推荐") || (has("控制") && has("采纳")):
		return "ai_energy_adopt"
	case has("模型调用", "调用次数"):
		return "ai_model_calls"
	case has("预测") && (has("氨氮", "总氮", "总磷", "进水", "水量", "电耗", "趋势") || hasLow("cod")):
		return "ai_predict"
	case has("二次供水", "二供", "泵房"):
		return "supply_pumphouse"
	case has("漏损", "产销差") || hasLow("cjj92", "mnf"):
		return "supply_leak"
	case has("水质超标") || (has("供水", "出厂水", "自来水", "末梢") && has("水质")) || has("余氯", "浑浊度"):
		return "supply_quality"
	case has("供水", "压力合格率", "自来水", "出厂水"):
		return "supply_overview"
	case has("排口"):
		return "drainage_outfall"
	case (has("泵站") && has("运行时长", "运行", "溢流", "排水", "排涝")) || has("溢流风险", "溢流"):
		return "drainage_pump"
	case has("积水点", "积水", "管网点", "超警戒液位") || (has("液位") && has("超警戒", "超限")):
		return "drainage_waterlog"
	case has("超汛限", "水库") || (has("超警戒") && has("水位", "站点", "堤防", "河")):
		return "hydro_overlimit"
	case has("24小时降雨", "面雨量", "降雨预报", "未来24小时"):
		return "hydro_rain"
	case has("水利工程", "在建", "堤防") || (has("隐患") && has("水利", "堤防", "安全监测")):
		return "hydro_project"
	case has("达标率"):
		return "wwtp_compliance"
	case has("同比") && has("水量", "处理量", "进水"):
		return "wwtp_yoy"
	case has("预警", "告警", "报警") && has("未处理", "未关闭", "未确认", "几条", "有哪些", "多少"):
		return "alarms"
	case has("故障设备") || (has("故障") && has("设备")):
		return "fault_devices"
	}
	return ""
}

// aiAssistantShouldCrossDomain 判断 AI 助手是否应将意图覆盖为跨域问数（如误被“预警/告警”吞掉的误报率/视觉告警）。
func aiAssistantShouldCrossDomain(msg, routedKind string) bool {
	if routedKind == "help" || routedKind == "nav" || routedKind == "workorder_draft" || routedKind == "workorder_list" {
		return false
	}
	topic := aiCrossTopic(msg)
	if topic == "" {
		return false
	}
	// 原生 alarms / device 在助手里已有专属卡片，保留；其余（含误报率、视觉告警、跨域主题）统一走跨域问数
	if (routedKind == "alarm" && topic == "alarms") || (routedKind == "device" && topic == "fault_devices") {
		return false
	}
	return true
}

func (h *H) aiCrossHas(table string) bool {
	return h.DB != nil && h.DB.Migrator().HasTable(table)
}

func (h *H) aiCrossScopeLabel(sc *mw.Scope) string {
	if sc != nil && sc.Org.Name != "" {
		return sc.Org.Name
	}
	if sc == nil || len(sc.PlantIDs) == 0 {
		return "当前视角"
	}
	return aiScopeNames(h, sc.PlantIDs)
}

func (h *H) aiCrossResp(title, answer string, res *dsl.Result, conf float64, followUps, advice []string) gin.H {
	out := gin.H{
		"answer":     answer,
		"engine":     h.AI.DisplayName(),
		"mode":       "crossdomain",
		"confidence": math.Round(conf*100) / 100,
	}
	if res != nil {
		if res.Query.Title == "" {
			res.Query.Title = strings.TrimRight(strings.TrimSpace(title), "？?。.！!")
		}
		out["dsl"] = res.Query
		out["result"] = res
	}
	if len(followUps) > 0 {
		out["followUps"] = followUps
	}
	if len(advice) > 0 {
		out["advice"] = advice
	}
	return out
}

// =====================================================================
// 1. 集团综合 / 交接班简报 / 达标率 / 同比 / 告警 / 故障设备
// =====================================================================

func (h *H) aiAskBriefing(sc *mw.Scope, msg string) gin.H {
	now := time.Now()
	b := &opsBriefBuilder{db: h.DB, ids: sc.PlantIDs, now: now}
	br := b.build(sc)

	var majorCount int64
	hasMajor := false
	if h.aiCrossHas("ck_major_hazards") {
		var cnt int64
		if err := h.DB.Table("ck_major_hazards").Where("plant_id IN ?", sc.PlantIDs).Count(&cnt).Error; err == nil {
			hasMajor = true
			majorCount = cnt
		}
	}

	measuredSections := 0
	var summaryParts []string
	var missingSections []string
	for _, sec := range br.Sections {
		if sec.Status == opsBriefStatusMissing {
			missingSections = append(missingSections, sec.Title)
			continue
		}
		measuredSections++
		var ms []string
		for _, m := range sec.Metrics {
			ms = append(ms, fmt.Sprintf("%s %s", m.Label, opsBriefFmt(m)))
		}
		summaryParts = append(summaryParts, fmt.Sprintf("%s：%s", sec.Title, strings.Join(ms, "，")))
	}
	if hasMajor {
		summaryParts = append(summaryParts, fmt.Sprintf("重大危险源：%d 处", majorCount))
		measuredSections++
	}

	scopeName := h.aiCrossScopeLabel(sc)
	if measuredSections == 0 {
		return h.aiCrossResp(msg,
			fmt.Sprintf("%s（%d 座厂站）当前数据库暂无交接班简报所需的运行实测数据（污水、供水、排水、水利、安全及告警工单表均为空或缺测）。", scopeName, len(sc.PlantIDs)),
			nil, 0.85,
			[]string{"最近未关闭告警有几条", "当前故障设备有哪些"},
			[]string{"请先接入或初始化各板块运行数据后再生成简报"},
		)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "【%s今日交接班简报】（范围：%d 座厂站）\n", scopeName, len(sc.PlantIDs))
	for _, p := range summaryParts {
		fmt.Fprintf(&sb, "• %s\n", p)
	}
	if len(br.Highlights) > 0 {
		fmt.Fprintf(&sb, "重点关注：%s。\n", strings.Join(br.Highlights, "；"))
	} else {
		sb.WriteString("重点关注：已测得指标暂未发现超限异常。\n")
	}
	if len(missingSections) > 0 {
		fmt.Fprintf(&sb, "缺测板块（不估算补数）：%s。", strings.Join(missingSections, "、"))
	}

	row := map[string]any{"dim": scopeName}
	cols := []dsl.Column{{Key: "dim", Name: "组织范围"}}
	metrics := []string{}
	addVal := func(key, name, unit string, v *float64) {
		if v == nil {
			return
		}
		cols = append(cols, dsl.Column{Key: key, Name: name, Unit: unit})
		row[key] = *v
		metrics = append(metrics, key)
	}
	addVal("inflow24h", "近24h处理水量", "万m³", opsBriefMetricOf(br.Sections, "inflow24h"))
	addVal("effluentComplianceRate", "出水达标率", "%", opsBriefMetricOf(br.Sections, "effluentComplianceRate"))
	addVal("supplyYesterday", "供水量", "万m³", opsBriefMetricOf(br.Sections, "supplyYesterday"))
	addVal("rblPct", "CJJ92漏损率RBL", "%", opsBriefMetricOf(br.Sections, "rblPct"))
	addVal("reservoirOverFloodLimit", "超汛限水库", "座", opsBriefMetricOf(br.Sections, "reservoirOverFloodLimit"))
	addVal("alarmUnclosed", "未关闭告警", "条", opsBriefMetricOf(br.Sections, "alarmUnclosed"))
	addVal("workorderTodo", "待办工单", "单", opsBriefMetricOf(br.Sections, "workorderTodo"))
	if hasMajor {
		v := float64(majorCount)
		addVal("majorHazards", "重大危险源", "处", &v)
	}

	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   metrics,
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Preset: "today"},
			Chart:     "kpi",
			Title:     "今日交接班简报",
		},
		Columns: cols,
		Rows:    []map[string]any{row},
	}
	return h.aiCrossResp(msg, strings.TrimSpace(sb.String()), res, 0.94,
		[]string{"最近未关闭告警有几条", "各厂总处理水量和达标率", "当前超汛限水库有哪些"},
		br.Highlights,
	)
}

func (h *H) aiAskEffluentCompliance(sc *mw.Scope, msg string) gin.H {
	if !h.aiCrossHas("metric_points") {
		return h.aiCrossResp(msg, "当前数据库暂无污水厂监测时序表（metric_points），无法核算处理水量与出水达标率。", nil, 0.85, nil, nil)
	}
	now := time.Now()
	s := strings.ReplaceAll(msg, " ", "")
	preset := "last_7d"
	whenLabel := "近7天"
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -7)
	switch {
	case strings.Contains(s, "本月") || strings.Contains(s, "当月"):
		preset = "this_month"
		whenLabel = "本月"
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	case strings.Contains(s, "今日") || strings.Contains(s, "今天"):
		preset = "today"
		whenLabel = "今日"
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case strings.Contains(s, "本周"):
		preset = "last_7d"
		whenLabel = "本周"
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		wd := (int(today.Weekday()) + 6) % 7
		start = today.AddDate(0, 0, -wd)
	}

	var pts []model.MetricPoint
	codes := []string{"inflow", "cod_out", "nh3_out", "tn_out", "tp_out"}
	if err := h.DB.Where("plant_id IN ? AND ts >= ? AND ts <= ? AND code IN ?", sc.PlantIDs, start, now, codes).
		Find(&pts).Error; err != nil || len(pts) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s%s暂无污水厂处理水量与出水水质实测记录。", h.aiCrossScopeLabel(sc), whenLabel), nil, 0.88,
			[]string{"上周各厂处理水量排名", "今日出水 COD 和氨氮均值"}, nil)
	}

	// 读取许可证日均限值（无许可证记录则回退一级 A 默认限值）
	plantLimits := map[uint]map[string]float64{}
	if h.aiCrossHas("wwtp_permit_limits") {
		var pls []WwtpPermitLimit
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&pls)
		factorToCode := map[string]string{"cod": "cod_out", "nh3": "nh3_out", "tn": "tn_out", "tp": "tp_out"}
		for _, pl := range pls {
			if code, ok := factorToCode[pl.Factor]; ok && pl.DailyLimit > 0 {
				if plantLimits[pl.PlantID] == nil {
					plantLimits[pl.PlantID] = map[string]float64{}
				}
				plantLimits[pl.PlantID][code] = pl.DailyLimit
			}
		}
	}

	names := h.plantNames(sc.PlantIDs)
	inflowByPlant := map[uint]float64{}
	slotsByPlant := map[uint]map[int64]bool{}
	for _, p := range pts {
		if p.Code == "inflow" {
			inflowByPlant[p.PlantID] += p.Value
			continue
		}
		lim := opsBriefEffluentLimits[p.Code]
		if pm := plantLimits[p.PlantID]; pm != nil && pm[p.Code] > 0 {
			lim = pm[p.Code]
		}
		if slotsByPlant[p.PlantID] == nil {
			slotsByPlant[p.PlantID] = map[int64]bool{}
		}
		tsKey := p.TS.Unix()
		ok, seen := slotsByPlant[p.PlantID][tsKey]
		if !seen {
			ok = true
		}
		if lim > 0 && p.Value > lim {
			ok = false
		}
		slotsByPlant[p.PlantID][tsKey] = ok
	}

	type plantRow struct {
		id     uint
		name   string
		rate   float64
		inflow float64
		slots  int
		good   int
	}
	var rows []plantRow
	totalInflow := 0.0
	totalSlots, totalGood := 0, 0
	for _, pid := range sc.PlantIDs {
		inf := inflowByPlant[pid]
		slots := slotsByPlant[pid]
		if inf == 0 && len(slots) == 0 {
			continue
		}
		good := 0
		for _, ok := range slots {
			if ok {
				good++
			}
		}
		rate := 0.0
		if len(slots) > 0 {
			rate = httputil.Round(float64(good)/float64(len(slots))*100, 1)
		}
		name := names[pid]
		if name == "" {
			name = fmt.Sprintf("厂站#%d", pid)
		}
		rows = append(rows, plantRow{id: pid, name: name, rate: rate, inflow: httputil.Round(inf, 1), slots: len(slots), good: good})
		totalInflow += inf
		totalSlots += len(slots)
		totalGood += good
	}
	if len(rows) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s%s暂无污水厂处理水量与出水水质实测记录。", h.aiCrossScopeLabel(sc), whenLabel), nil, 0.88, nil, nil)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].rate != rows[j].rate {
			return rows[i].rate > rows[j].rate
		}
		return rows[i].inflow > rows[j].inflow
	})

	overallRate := 0.0
	if totalSlots > 0 {
		overallRate = httputil.Round(float64(totalGood)/float64(totalSlots)*100, 1)
	}

	var details []string
	dslRows := make([]map[string]any, 0, len(rows))
	for i, r := range rows {
		if i < 5 {
			if r.slots > 0 {
				details = append(details, fmt.Sprintf("%s %.1f%%（水量 %s m³）", r.name, r.rate, ai.FmtNum(r.inflow)))
			} else {
				details = append(details, fmt.Sprintf("%s 缺水质样本（水量 %s m³）", r.name, ai.FmtNum(r.inflow)))
			}
		}
		dslRows = append(dslRows, map[string]any{
			"dim":             r.name,
			"plantId":         r.id,
			"compliance_rate": r.rate,
			"inflow":          r.inflow,
		})
	}
	answer := fmt.Sprintf("%s%s共统计 %d 座污水厂，累计处理水量 %s m³（%.2f 万m³），整体出水时点达标率 %.1f%%（%d/%d 时点达标）；各厂排名：%s。",
		h.aiCrossScopeLabel(sc), whenLabel, len(rows), ai.FmtNum(totalInflow), totalInflow/10000, overallRate, totalGood, totalSlots, strings.Join(details, "、"))

	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"compliance_rate", "inflow"},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: preset},
			Order:     &dsl.Order{By: "compliance_rate", Desc: true},
			Chart:     "rank",
			Title:     whenLabel + "各厂出水达标率与处理水量",
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "厂站"},
			{Key: "compliance_rate", Name: "出水达标率", Unit: "%"},
			{Key: "inflow", Name: "处理水量", Unit: "m³"},
		},
		Rows: dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.94,
		[]string{"本月处理水量同比", "今日出水 COD 和氨氮均值"},
		[]string{"达标率按出水 COD/氨氮/总氮/总磷对照许可证日均限值（缺省按一级A）逐时点判定"},
	)
}

func (h *H) aiAskInflowYoY(sc *mw.Scope, msg string) gin.H {
	if !h.aiCrossHas("metric_points") {
		return h.aiCrossResp(msg, "当前数据库暂无监测时序表（metric_points），无法核算本月处理水量同比。", nil, 0.85, nil, nil)
	}
	now := time.Now()
	curStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	prevYearStart := curStart.AddDate(-1, 0, 0)
	prevYearEnd := now.AddDate(-1, 0, 0)
	prevMonthStart := curStart.AddDate(0, -1, 0)

	sumInflow := func(s, e time.Time) (int64, float64) {
		var r struct {
			N int64
			S float64
		}
		h.DB.Table("metric_points").Select("COUNT(*) AS n, COALESCE(SUM(value),0) AS s").
			Where("plant_id IN ? AND code = ? AND ts >= ? AND ts < ?", sc.PlantIDs, "inflow", s, e).
			Scan(&r)
		return r.N, r.S
	}

	curN, curSum := sumInflow(curStart, now)
	yoyN, yoySum := sumInflow(prevYearStart, prevYearEnd)
	momN, momSum := sumInflow(prevMonthStart, curStart)

	if curN == 0 && yoyN == 0 && momN == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s本月及对比期均暂无处理水量（inflow）实测记录。", h.aiCrossScopeLabel(sc)), nil, 0.85,
			[]string{"本月各厂出水达标率排名"}, nil)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s本月至今（%s 起）累计处理水量 %s m³（%.2f 万m³，%d 条小时记录）。",
		h.aiCrossScopeLabel(sc), curStart.Format("01-02"), ai.FmtNum(curSum), curSum/10000, curN)

	cols := []dsl.Column{
		{Key: "dim", Name: "范围"},
		{Key: "inflow", Name: "本月处理水量", Unit: "m³"},
	}
	row := map[string]any{"dim": h.aiCrossScopeLabel(sc), "inflow": httputil.Round(curSum, 1)}
	metrics := []string{"inflow"}

	if yoyN > 0 && yoySum > 0 {
		yoyPct := httputil.Round((curSum-yoySum)/yoySum*100, 2)
		fmt.Fprintf(&sb, "去年同期为 %s m³，同比变化 %+.2f%%。", ai.FmtNum(yoySum), yoyPct)
		cols = append(cols, dsl.Column{Key: "yoy_pct", Name: "同比增长率", Unit: "%"})
		row["yoy_pct"] = yoyPct
		metrics = append(metrics, "yoy_pct")
	} else {
		sb.WriteString("去年同期暂无实测记录（缺测），无法计算同比。")
		if momN > 0 && momSum > 0 {
			momPct := httputil.Round((curSum-momSum)/momSum*100, 2)
			fmt.Fprintf(&sb, "上月全月累计为 %s m³（环比参考 %+.2f%%，非同比口径）。", ai.FmtNum(momSum), momPct)
		}
	}

	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   metrics,
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Preset: "this_month"},
			Chart:     "kpi",
			Title:     "本月处理水量同比",
		},
		Columns: cols,
		Rows:    []map[string]any{row},
	}
	return h.aiCrossResp(msg, sb.String(), res, 0.91,
		[]string{"本月各厂出水达标率排名", "上周各厂处理水量排名"}, nil)
}

func (h *H) aiAskAlarms(sc *mw.Scope, msg string) gin.H {
	if !h.aiCrossHas("alarms") {
		return h.aiCrossResp(msg, "当前数据库暂无预警记录表（alarms）。", nil, 0.85, nil, nil)
	}
	s := strings.ReplaceAll(msg, " ", "")
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", sc.PlantIDs)
	statusDesc := "未关闭"
	if strings.Contains(s, "未处理") || strings.Contains(s, "未确认") {
		q = q.Where("status = ?", "open")
		statusDesc = "未处理"
	} else {
		q = q.Where("status <> ?", "closed")
	}
	todayOnly := strings.Contains(s, "今日") || strings.Contains(s, "今天")
	var totalAll int64
	q.Session(&gorm.Session{}).Count(&totalAll)
	if todayOnly {
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		q = q.Where("created_at >= ?", today)
	}
	var total int64
	q.Count(&total)
	if total == 0 {
		if todayOnly && totalAll > 0 {
			return h.aiCrossResp(msg, fmt.Sprintf("%s今日暂无新增%s预警（历史累计仍有 %d 条%s预警待处置）。", h.aiCrossScopeLabel(sc), statusDesc, totalAll, statusDesc), nil, 0.92,
				[]string{"最近未关闭告警有几条"}, nil)
		}
		return h.aiCrossResp(msg, fmt.Sprintf("%s当前暂无%s预警记录。", h.aiCrossScopeLabel(sc), statusDesc), nil, 0.92, nil, nil)
	}

	var list []model.Alarm
	q.Order("level asc, created_at desc").Limit(10).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	byPlant := map[string]int{}
	lvCnt := map[int]int{}
	for _, a := range list {
		pn := names[a.PlantID]
		if pn == "" {
			pn = fmt.Sprintf("厂站#%d", a.PlantID)
		}
		byPlant[pn]++
		lvCnt[a.Level]++
	}
	var topTxt []string
	for i, a := range list {
		if i >= 3 {
			break
		}
		lvName := map[int]string{1: "紧急", 2: "重要", 3: "一般"}[a.Level]
		topTxt = append(topTxt, fmt.Sprintf("%s·%s（%s/%s）", names[a.PlantID], a.Title, lvName, a.Category))
	}

	var plantRows []struct {
		PlantID uint
		N       int64
	}
	q.Session(&gorm.Session{}).Select("plant_id, count(*) as n").Group("plant_id").Order("n desc").Scan(&plantRows)
	dslRows := make([]map[string]any, 0, len(plantRows))
	for _, pr := range plantRows {
		pn := names[pr.PlantID]
		if pn == "" {
			pn = fmt.Sprintf("厂站#%d", pr.PlantID)
		}
		dslRows = append(dslRows, map[string]any{"dim": pn, "plantId": pr.PlantID, "alarm_count": float64(pr.N)})
	}
	prefix := ""
	if todayOnly {
		prefix = "今日"
	}
	answer := fmt.Sprintf("%s%s%s预警/告警共 %d 条；重点关注：%s。",
		h.aiCrossScopeLabel(sc), prefix, statusDesc, total, strings.Join(topTxt, "；"))
	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"alarm_count"},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: "today"},
			Order:     &dsl.Order{By: "alarm_count", Desc: true},
			Chart:     "rank",
			Title:     prefix + statusDesc + "预警统计",
		},
		Columns: []dsl.Column{{Key: "dim", Name: "厂站"}, {Key: "alarm_count", Name: statusDesc + "告警数", Unit: "条"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.95, []string{"帮我生成今日交接班简报", "当前故障设备有哪些"}, nil)
}

func (h *H) aiAskFaultDevices(sc *mw.Scope, msg string) gin.H {
	if !h.aiCrossHas("devices") {
		return h.aiCrossResp(msg, "当前数据库暂无设备台账表（devices）。", nil, 0.85, nil, nil)
	}
	var totalAll int64
	h.DB.Model(&model.Device{}).Where("plant_id IN ?", sc.PlantIDs).Count(&totalAll)
	if totalAll == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s当前数据库暂无设备台账记录。", h.aiCrossScopeLabel(sc)), nil, 0.88, nil, nil)
	}
	var faults []model.Device
	h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "fault").Order("health asc, id asc").Limit(20).Find(&faults)
	if len(faults) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s共有 %d 台设备在册，当前无故障设备。", h.aiCrossScopeLabel(sc), totalAll), nil, 0.95, nil, nil)
	}
	names := h.plantNames(sc.PlantIDs)
	var items []string
	dslRows := make([]map[string]any, 0, len(faults))
	for i, d := range faults {
		pn := names[d.PlantID]
		if i < 5 {
			items = append(items, fmt.Sprintf("%s·%s（%s，健康度 %.1f）", pn, d.Name, d.Category, d.Health))
		}
		dslRows = append(dslRows, map[string]any{
			"dim":       pn + "·" + d.Name,
			"plantId":   d.PlantID,
			"health":    httputil.Round(d.Health, 1),
			"run_hours": httputil.Round(d.RunHours, 1),
		})
	}
	answer := fmt.Sprintf("%s当前共有 %d 台故障设备（总台账 %d 台）：%s。",
		h.aiCrossScopeLabel(sc), len(faults), totalAll, strings.Join(items, "；"))
	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"health", "run_hours"},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: "today"},
			Order:     &dsl.Order{By: "health", Desc: false},
			Chart:     "rank",
			Title:     "当前故障设备健康度排序",
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "设备"},
			{Key: "health", Name: "健康度", Unit: "分"},
			{Key: "run_hours", Name: "累计运行", Unit: "h"},
		},
		Rows: dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.95, []string{"最近未关闭告警有几条"}, []string{"建议尽快安排故障设备检修并切换备用机组"})
}

// =====================================================================
// 2. 供水领域（严禁误映射污水 inflow，严禁将 NRW 替代 CJJ92 RBL，严禁拼接 mg/L）
// =====================================================================

func (h *H) aiAskSupplyOverview(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasDaily := h.aiCrossHas("sup_daily_meters")
	hasDma := h.aiCrossHas("sup_dma_daily_meters")
	if !hasDaily && !hasDma {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无供水日计量台账（sup_daily_meters / sup_dma_daily_meters），供水量与压力合格率缺测。", nil, 0.85,
			[]string{"本月漏损率", "二次供水泵房运行情况"}, nil)
	}

	now := time.Now()
	todayStr := now.Format("2006-01-02")
	var usedDate string
	var rows []SupDailyMeter
	if hasDaily {
		h.DB.Where("plant_id IN ? AND stat_date = ?", sc.PlantIDs, todayStr).Find(&rows)
		if len(rows) > 0 {
			usedDate = todayStr
		} else {
			var maxDate *string
			h.DB.Model(&SupDailyMeter{}).Select("MAX(stat_date)").Where("plant_id IN ?", sc.PlantIDs).Scan(&maxDate)
			if maxDate != nil && *maxDate != "" {
				usedDate = *maxDate
				h.DB.Where("plant_id IN ? AND stat_date = ?", sc.PlantIDs, *maxDate).Find(&rows)
			}
		}
	}

	var supplySum, salesSum float64
	var pOk, pTot int
	for _, r := range rows {
		supplySum += r.SupplyWanM3
		salesSum += r.SalesWanM3
		pOk += r.PressOkCount
		pTot += r.PressTotalCount
	}

	var pressFromDmaOK, pressFromDmaTot int
	var dmaDate *string
	if pTot == 0 && hasDma {
		h.DB.Model(&SupDmaDailyMeter{}).Select("MAX(stat_date)").Where("plant_id IN ?", sc.PlantIDs).Scan(&dmaDate)
		if dmaDate != nil && *dmaDate != "" {
			var dmas []SupDmaDailyMeter
			h.DB.Where("plant_id IN ? AND stat_date = ?", sc.PlantIDs, *dmaDate).Find(&dmas)
			for _, d := range dmas {
				pressFromDmaTot++
				if d.PressOk {
					pressFromDmaOK++
				}
				if len(rows) == 0 {
					supplySum += d.SupplyM3 / 10000
					salesSum += d.SalesM3 / 10000
				}
			}
			if usedDate == "" {
				usedDate = *dmaDate
			}
		}
	}

	if len(rows) == 0 && pressFromDmaTot == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无供水量与管网压力合格率实测/日计量记录（缺测）。", nil, 0.88,
			[]string{"本月漏损率", "二次供水泵房运行情况"}, nil)
	}

	dateNote := fmt.Sprintf("今日（%s）", todayStr)
	if usedDate != todayStr {
		dateNote = fmt.Sprintf("今日日计量尚未结账，最近统计日（%s）", usedDate)
	}

	cols := []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "supply_wan_m3", Name: "供水量", Unit: "万m³"}}
	rowMap := map[string]any{"dim": scopeName, "supply_wan_m3": httputil.Round(supplySum, 2)}
	metrics := []string{"supply_wan_m3"}

	pressText := "管网压力合格率缺测"
	var pressRate *float64
	if pTot > 0 {
		v := httputil.Round(float64(pOk)/float64(pTot)*100, 1)
		pressRate = &v
		pressText = fmt.Sprintf("管网压力合格率 %.1f%%（%d/%d 点次合格）", v, pOk, pTot)
	} else if pressFromDmaTot > 0 {
		v := httputil.Round(float64(pressFromDmaOK)/float64(pressFromDmaTot)*100, 1)
		pressRate = &v
		pressText = fmt.Sprintf("DMA 测点压力合格率 %.1f%%（%d/%d 分区达标）", v, pressFromDmaOK, pressFromDmaTot)
	}
	if pressRate != nil {
		cols = append(cols, dsl.Column{Key: "press_pass_rate", Name: "压力合格率", Unit: "%"})
		rowMap["press_pass_rate"] = *pressRate
		metrics = append(metrics, "press_pass_rate")
	}

	nrwText := ""
	if supplySum > 0 && salesSum > 0 {
		nrw := httputil.Round((supplySum-salesSum)/supplySum*100, 2)
		nrwText = fmt.Sprintf("，综合产销差率 %.2f%%", nrw)
	}
	answer := fmt.Sprintf("%s%s供水量为 %.2f 万m³，%s%s。", scopeName, dateNote, httputil.Round(supplySum, 2), pressText, nrwText)

	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   metrics,
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Preset: "today"},
			Chart:     "kpi",
			Title:     "供水量与压力合格率",
		},
		Columns: cols,
		Rows:    []map[string]any{rowMap},
	}
	return h.aiCrossResp(msg, answer, res, 0.94,
		[]string{"供水CJJ92漏损和MNF情况", "二次供水泵房运行情况", "水质超标监测点"}, nil)
}

func (h *H) aiAskSupplyLeak(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasDma := h.aiCrossHas("sup_dma_daily_meters")
	hasDaily := h.aiCrossHas("sup_daily_meters")
	if !hasDma && !hasDaily {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无供水漏损计量台账（sup_dma_daily_meters / sup_daily_meters），CJJ 92 漏损率与 MNF 数据缺测。", nil, 0.85, nil, nil)
	}

	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	isMonth := strings.Contains(strings.ReplaceAll(msg, " ", ""), "本月")

	var dmaMeters []SupDmaDailyMeter
	usedNote := "本月"
	if hasDma {
		q := h.DB.Where("plant_id IN ?", sc.PlantIDs)
		if isMonth {
			q.Where("stat_date >= ?", monthStart).Find(&dmaMeters)
		}
		if len(dmaMeters) == 0 {
			var latestDate *string
			h.DB.Model(&SupDmaDailyMeter{}).Select("MAX(stat_date)").Where("plant_id IN ?", sc.PlantIDs).Scan(&latestDate)
			if latestDate != nil && *latestDate != "" {
				h.DB.Where("plant_id IN ? AND stat_date = ?", sc.PlantIDs, *latestDate).Find(&dmaMeters)
				usedNote = fmt.Sprintf("最新统计日（%s）", *latestDate)
			}
		}
	}

	// 单独计算日计量 NRW（仅作产销差参考，严禁代替 CJJ 92 RBL）
	var dailyNRW *float64
	var dailySupply float64
	if hasDaily {
		var dRows []SupDailyMeter
		q := h.DB.Where("plant_id IN ?", sc.PlantIDs)
		if isMonth {
			q = q.Where("stat_date >= ?", monthStart)
		}
		q.Find(&dRows)
		var sup, sal float64
		for _, r := range dRows {
			sup += r.SupplyWanM3
			sal += r.SalesWanM3
		}
		if sup > 0 {
			dailySupply = sup
			v := httputil.Round((sup-sal)/sup*100, 2)
			dailyNRW = &v
		}
	}

	if len(dmaMeters) == 0 {
		if dailyNRW != nil {
			answer := fmt.Sprintf("%s%s综合产销差（NRW）为 %.2f%%（供水量 %.2f 万m³）；但 DMA 分区修正台账（sup_dma_daily_meters）缺测，无法核算 CJJ 92 修正漏损率（RBL）及夜间最小流量（MNF），不以产销差替代漏损率。",
				scopeName, usedNote, *dailyNRW, httputil.Round(dailySupply, 2))
			res := &dsl.Result{
				Query: dsl.Query{
					Metrics:   []string{"nrw_pct"},
					PlantIDs:  sc.PlantIDs,
					GroupBy:   "none",
					TimeRange: dsl.TimeRange{Preset: "this_month"},
					Chart:     "kpi",
					Title:     "供水产销差（CJJ92 RBL 缺测）",
				},
				Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "nrw_pct", Name: "综合产销差(NRW)", Unit: "%"}},
				Rows:    []map[string]any{{"dim": scopeName, "nrw_pct": *dailyNRW}},
			}
			return h.aiCrossResp(msg, answer, res, 0.88, []string{"今日供水量与压力合格率"}, nil)
		}
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无 DMA 漏损与 MNF 实测记录（缺测）。", nil, 0.88, nil, nil)
	}

	dmaNames := map[uint]string{}
	if h.aiCrossHas("sup_dmas") {
		var dmas []SupDma
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&dmas)
		for _, d := range dmas {
			dmaNames[d.ID] = d.Name
		}
	}

	type agg struct {
		name               string
		n                  int
		rblSum, rwlSum     float64
		nrwSum, mnfSum     float64
		netLeakSum         float64
		mnfOver            bool
		noiseSuspects      int
		hasRbl             bool
		latestDate         string
		latestRbl, latestM float64
	}
	byDma := map[uint]*agg{}
	for _, m := range dmaMeters {
		a := byDma[m.DmaID]
		if a == nil {
			dn := dmaNames[m.DmaID]
			if dn == "" {
				dn = fmt.Sprintf("DMA#%d", m.DmaID)
			}
			a = &agg{name: dn}
			byDma[m.DmaID] = a
		}
		a.n++
		a.rwlSum += m.RwlPct
		a.nrwSum += m.NrwPct
		a.mnfSum += m.MnfM3h
		a.netLeakSum += m.NetLeakM3h
		if m.RblPct > 0 || m.CorrTotalPct > 0 {
			a.hasRbl = true
			a.rblSum += m.RblPct
		}
		if m.StatDate >= a.latestDate {
			a.latestDate = m.StatDate
			a.latestRbl = m.RblPct
			a.latestM = m.MnfM3h
			a.mnfOver = m.MnfOver
			a.noiseSuspects = m.NoiseSuspects
		}
	}

	var list []*agg
	var rblTot, rwlTot, nrwTot, mnfTot, netLeakTot float64
	rblCnt, mnfOverCnt, suspectsTot := 0, 0, 0
	var overNames []string
	for _, a := range byDma {
		list = append(list, a)
		rwlTot += a.rwlSum / float64(a.n)
		nrwTot += a.nrwSum / float64(a.n)
		mnfTot += a.mnfSum / float64(a.n)
		netLeakTot += a.netLeakSum / float64(a.n)
		if a.hasRbl {
			rblTot += a.rblSum / float64(a.n)
			rblCnt++
		}
		if a.mnfOver {
			mnfOverCnt++
			overNames = append(overNames, a.name)
		}
		suspectsTot += a.noiseSuspects
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri := list[i].rblSum / float64(list[i].n)
		rj := list[j].rblSum / float64(list[j].n)
		return ri > rj
	})

	nDma := float64(len(list))
	avgRWL := httputil.Round(rwlTot/nDma, 2)
	avgNRW := httputil.Round(nrwTot/nDma, 2)
	if dailyNRW != nil {
		avgNRW = *dailyNRW
	}
	avgMNF := httputil.Round(mnfTot/nDma, 2)
	avgNetLeak := httputil.Round(netLeakTot/nDma, 2)

	var sb strings.Builder
	if rblCnt > 0 {
		avgRBL := httputil.Round(rblTot/float64(rblCnt), 2)
		grade := "一级（≤10%）"
		if avgRBL > 12 {
			grade = "未达标（>12%）"
		} else if avgRBL > 10 {
			grade = "二级（10%~12%）"
		}
		fmt.Fprintf(&sb, "%s%s共统计 %d 个 DMA 分区：CJJ 92 平均修正漏损率（RBL）为 %.2f%%（%s），综合漏损率（RWL）%.2f%%；",
			scopeName, usedNote, len(list), avgRBL, grade, avgRWL)
	} else {
		fmt.Fprintf(&sb, "%s%s共统计 %d 个 DMA 分区：CJJ 92 修正漏损率（RBL）修正项缺测，综合漏损率（RWL）为 %.2f%%；",
			scopeName, usedNote, len(list), avgRWL)
	}
	fmt.Fprintf(&sb, "综合产销差（NRW）%.2f%%（与 RBL 独立核算）。", avgNRW)
	fmt.Fprintf(&sb, "夜间最小流量（MNF）均值 %.1f m³/h（净漏失均值 %.1f m³/h），MNF 超阈值分区 %d 个",
		avgMNF, avgNetLeak, mnfOverCnt)
	if len(overNames) > 0 {
		if len(overNames) > 4 {
			overNames = overNames[:4]
		}
		fmt.Fprintf(&sb, "（%s）", strings.Join(overNames, "、"))
	}
	if suspectsTot > 0 {
		fmt.Fprintf(&sb, "，声学监测疑似漏点 %d 处", suspectsTot)
	}
	sb.WriteString("。")

	dslRows := make([]map[string]any, 0, len(list))
	for _, a := range list {
		rblVal := httputil.Round(a.rblSum/float64(a.n), 2)
		nrwVal := httputil.Round(a.nrwSum/float64(a.n), 2)
		mnfVal := httputil.Round(a.mnfSum/float64(a.n), 2)
		netVal := httputil.Round(a.netLeakSum/float64(a.n), 2)
		dslRows = append(dslRows, map[string]any{
			"dim":          a.name,
			"rbl_pct":      rblVal,
			"nrw_pct":      nrwVal,
			"mnf_m3h":      mnfVal,
			"net_leak_m3h": netVal,
		})
	}
	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"rbl_pct", "nrw_pct", "mnf_m3h"},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: "this_month"},
			Order:     &dsl.Order{By: "rbl_pct", Desc: true},
			Chart:     "rank",
			Title:     "供水 CJJ 92 漏损率与 MNF 分析",
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "DMA 分区"},
			{Key: "rbl_pct", Name: "修正漏损率(RBL)", Unit: "%"},
			{Key: "nrw_pct", Name: "产销差(NRW)", Unit: "%"},
			{Key: "mnf_m3h", Name: "夜间最小流量(MNF)", Unit: "m³/h"},
			{Key: "net_leak_m3h", Name: "夜间净漏失", Unit: "m³/h"},
		},
		Rows: dslRows,
	}
	var advice []string
	if mnfOverCnt > 0 {
		advice = append(advice, "建议优先排查 MNF 超阈值 DMA 分区的管网暗漏与边界阀门状态，并核验声学疑似漏点")
	}
	return h.aiCrossResp(msg, sb.String(), res, 0.95,
		[]string{"今日供水量与压力合格率", "二次供水泵房运行情况"}, advice)
}

func (h *H) aiAskSupplyQuality(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	var qps []SupQualityPoint
	if h.aiCrossHas("sup_quality_points") {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&qps)
	}
	var mps []model.MonitorPoint
	if h.aiCrossHas("monitor_points") {
		h.DB.Where("plant_id IN ? AND kind = ?", sc.PlantIDs, "quality").Find(&mps)
	}
	if len(qps) == 0 && len(mps) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无供水/在线水质监测点记录。", nil, 0.85, nil, nil)
	}

	now := time.Now()
	measuredCount := 0
	type exceedRow struct {
		name   string
		issues []string
		val    float64
	}
	var exceeds []exceedRow
	if len(qps) > 0 && h.aiCrossHas("iot_point_latest") && h.aiCrossHas("iot_bind") && h.aiCrossHas("iot_device") {
		readings := t29supQualityReadings(h.DB, sc.PlantIDs, qps, now)
		for _, q := range qps {
			r := readings[q.ID]
			pass := t29supPass(r, supClMin(q.Kind))
			if pass == nil {
				continue
			}
			measuredCount++
			if !pass.(bool) {
				var iss []string
				cl, _ := r["cl"].Value.(float64)
				turb, _ := r["turb"].Value.(float64)
				if r["cl"].Source == "measured" && cl < supClMin(q.Kind) {
					iss = append(iss, fmt.Sprintf("余氯 %.3f < %.2f mg/L", cl, supClMin(q.Kind)))
				}
				if r["turb"].Source == "measured" && turb > supTurbMax {
					iss = append(iss, fmt.Sprintf("浊度 %.2f > %.1f NTU", turb, supTurbMax))
				}
				if ph, ok := r["ph"].Value.(float64); ok && r["ph"].Source == "measured" && (ph < 6.5 || ph > 8.5) {
					iss = append(iss, fmt.Sprintf("pH %.2f 超限", ph))
				}
				exceeds = append(exceeds, exceedRow{name: q.Name, issues: iss, val: turb})
			}
		}
	}
	for _, mp := range mps {
		if !mp.Online {
			continue
		}
		measuredCount++
		if mp.Limit > 0 && mp.Last > mp.Limit {
			exceeds = append(exceeds, exceedRow{
				name:   mp.Name,
				issues: []string{fmt.Sprintf("%.2f > 限值 %.2f %s", mp.Last, mp.Limit, mp.Unit)},
				val:    mp.Last,
			})
		}
	}

	if measuredCount == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s共有 %d 个水质监测点在册，但当前均无有效在线 MQTT 实测读数（缺测），无法判定在线水质超标。", scopeName, len(qps)+len(mps)), nil, 0.88,
			[]string{"今日供水量与压力合格率"}, nil)
	}
	if len(exceeds) == 0 {
		res := &dsl.Result{
			Query:   dsl.Query{Metrics: []string{"measured_points"}, PlantIDs: sc.PlantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "kpi", Title: "水质监测点达标概况"},
			Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "measured_points", Name: "有效实测点位数", Unit: "个"}, {Key: "exceed_count", Name: "超标点位数", Unit: "个"}},
			Rows:    []map[string]any{{"dim": scopeName, "measured_points": float64(measuredCount), "exceed_count": 0.0}},
		}
		return h.aiCrossResp(msg, fmt.Sprintf("%s已接入有效实测的 %d 个水质监测点均符合 GB 5749-2022 标准，当前无超标点位。", scopeName, measuredCount), res, 0.94,
			[]string{"二次供水泵房运行情况", "今日供水量与压力合格率"}, nil)
	}

	var descs []string
	dslRows := make([]map[string]any, 0, len(exceeds))
	for i, e := range exceeds {
		if i < 5 {
			descs = append(descs, fmt.Sprintf("%s（%s）", e.name, strings.Join(e.issues, "，")))
		}
		dslRows = append(dslRows, map[string]any{"dim": e.name, "exceed_items": float64(len(e.issues)), "value": httputil.Round(e.val, 3)})
	}
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"exceed_items"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "rank", Title: "水质超标监测点"},
		Columns: []dsl.Column{{Key: "dim", Name: "监测点"}, {Key: "exceed_items", Name: "超标因子数", Unit: "项"}, {Key: "value", Name: "关键测值", Unit: ""}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, fmt.Sprintf("%s在 %d 个有效实测水质监测点中发现 %d 个超标点：%s。", scopeName, measuredCount, len(exceeds), strings.Join(descs, "；")), res, 0.95,
		[]string{"二次供水泵房运行情况"}, []string{"建议核验超标点位余氯投加与管网末梢冲洗情况"})
}

func (h *H) aiAskSupplyPumphouse(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("sup_pumphouses") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无二次供水泵房台账（sup_pumphouses）。", nil, 0.85, nil, nil)
	}
	var phs []SupPumphouse
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&phs)
	if len(phs) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前暂无二次供水泵房记录。", nil, 0.88, nil, nil)
	}

	now := time.Now()
	households, overdueCount := 0, 0
	var overdueNames []string
	for _, p := range phs {
		households += p.Households
		if _, od := supCleanOverdue(p.LastClean, now); od {
			overdueCount++
			if len(overdueNames) < 4 {
				overdueNames = append(overdueNames, p.Name)
			}
		}
	}

	running, standby, fault, offline, online, lowCl, doorOpen := 0, 0, 0, 0, 0, 0, 0
	if h.aiCrossHas("iot_point_latest") && h.aiCrossHas("iot_bind") && h.aiCrossHas("iot_device") {
		readings := t29supPumphouseReadings(h.DB, sc.PlantIDs, phs, now)
		for _, p := range phs {
			r := readings[p.ID]
			if v, ok := t29supValue(r["status"]).(float64); ok {
				online++
				switch int(v) {
				case 1:
					running++
				case 2:
					standby++
				case 3:
					fault++
				default:
					offline++
				}
			}
			if v, ok := t29supValue(r["cl"]).(float64); ok && v < supClTapMin {
				lowCl++
			}
			if v, ok := t29supValue(r["door"]).(float64); ok && v > 0 {
				doorOpen++
			}
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s共有 %d 座二次供水泵房（服务 %d 户），水箱清洗超期（>180天）%d 座", scopeName, len(phs), households, overdueCount)
	if len(overdueNames) > 0 {
		fmt.Fprintf(&sb, "（如 %s）", strings.Join(overdueNames, "、"))
	}
	if online > 0 {
		fmt.Fprintf(&sb, "；在线遥测 %d 座中：运行 %d 座、备用 %d 座、故障 %d 座、离线 %d 座，低余氯 %d 座、门禁异常 %d 座。",
			online, running, standby, fault, offline, lowCl, doorOpen)
	} else {
		sb.WriteString("；实时状态/压力/余氯 MQTT 遥测暂缺测（仅台账记录）。")
	}

	cols := []dsl.Column{
		{Key: "dim", Name: "范围"},
		{Key: "pumphouses", Name: "泵房总数", Unit: "座"},
		{Key: "clean_overdue", Name: "清洗超期", Unit: "座"},
	}
	row := map[string]any{"dim": scopeName, "pumphouses": float64(len(phs)), "clean_overdue": float64(overdueCount)}
	metrics := []string{"pumphouses", "clean_overdue"}
	if online > 0 {
		cols = append(cols, dsl.Column{Key: "running", Name: "在线运行", Unit: "座"}, dsl.Column{Key: "fault", Name: "故障", Unit: "座"})
		row["running"], row["fault"] = float64(running), float64(fault)
		metrics = append(metrics, "running", "fault")
	}
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: metrics, PlantIDs: sc.PlantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "kpi", Title: "二次供水泵房运行情况"},
		Columns: cols,
		Rows:    []map[string]any{row},
	}
	return h.aiCrossResp(msg, sb.String(), res, 0.93, []string{"水质超标监测点", "供水CJJ92漏损和MNF情况"}, nil)
}

// =====================================================================
// 3. 排水防涝（积水 / 超警戒液位 / 泵站运行时长与溢流 / 排口水质）
// =====================================================================

func (h *H) aiAskDrainageWaterlog(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	s := strings.ReplaceAll(msg, " ", "")
	wantWaterlog := strings.Contains(s, "积水")
	wantLevel := strings.Contains(s, "液位") || strings.Contains(s, "管网") || strings.Contains(s, "超警戒")
	if !wantWaterlog && !wantLevel {
		wantWaterlog = true
	}

	var wlTexts []string
	var lvTexts []string
	dslRows := []map[string]any{}
	wlMeasured := 0
	wlOver := 0
	lvChecked := 0
	lvOver := 0

	if wantWaterlog && h.aiCrossHas("dr_waterlog_points") && h.aiCrossHas("dr_waterlog_readings") {
		var pts []DrWaterlogPoint
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&pts)
		if len(pts) > 0 {
			pids := make([]uint, 0, len(pts))
			ptMap := make(map[uint]DrWaterlogPoint, len(pts))
			for _, p := range pts {
				pids = append(pids, p.ID)
				ptMap[p.ID] = p
			}
			type latestWl struct {
				PointID uint
				Depth   float64
			}
			var rds []latestWl
			h.DB.Raw(`SELECT r.point_id, r.depth FROM dr_waterlog_readings r
				WHERE r.point_id IN ? AND r.ts = (SELECT MAX(r2.ts) FROM dr_waterlog_readings r2 WHERE r2.point_id = r.point_id)
				ORDER BY r.depth DESC`, pids).Scan(&rds)
			wlMeasured = len(rds)
			for _, r := range rds {
				p := ptMap[r.PointID]
				if r.Depth > opsBriefWaterlogCm {
					wlOver++
				}
				if r.Depth > 0 && len(wlTexts) < 5 {
					tag := ""
					if r.Depth > opsBriefWaterlogCm {
						tag = "·超15cm警戒"
					}
					wlTexts = append(wlTexts, fmt.Sprintf("%s（%.1f cm%s）", p.Name, r.Depth, tag))
				}
				if r.Depth > 0 || len(dslRows) < 10 {
					dslRows = append(dslRows, map[string]any{"dim": p.Name, "depth_cm": httputil.Round(r.Depth, 1)})
				}
			}
		}
	}

	if wantLevel && h.aiCrossHas("monitor_points") {
		var mps []model.MonitorPoint
		h.DB.Where("plant_id IN ? AND kind = ?", sc.PlantIDs, "level").Find(&mps)
		for _, mp := range mps {
			lvChecked++
			if mp.Limit > 0 && mp.Last > mp.Limit {
				lvOver++
				if len(lvTexts) < 5 {
					lvTexts = append(lvTexts, fmt.Sprintf("%s（%.2f / 警戒 %.2f %s）", mp.Name, mp.Last, mp.Limit, mp.Unit))
				}
				if !wantWaterlog {
					dslRows = append(dslRows, map[string]any{"dim": mp.Name, "level": httputil.Round(mp.Last, 2), "limit": httputil.Round(mp.Limit, 2)})
				}
			}
		}
	}

	if wlMeasured == 0 && lvChecked == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无易涝积水点或管网液位监测实测记录（缺测）。", nil, 0.86, nil, nil)
	}

	var parts []string
	if wantWaterlog {
		if wlMeasured == 0 {
			parts = append(parts, "易涝积水点暂无最新实测读数（缺测）")
		} else if len(wlTexts) == 0 {
			parts = append(parts, fmt.Sprintf("已监测 %d 个易涝点，当前均无积水（0 cm）", wlMeasured))
		} else {
			parts = append(parts, fmt.Sprintf("已监测 %d 个易涝点，超 15 cm 警戒阈值 %d 处，主要积水点：%s", wlMeasured, wlOver, strings.Join(wlTexts, "、")))
		}
	}
	if wantLevel {
		if lvChecked == 0 {
			parts = append(parts, "管网液位点暂无记录")
		} else if lvOver == 0 {
			parts = append(parts, fmt.Sprintf("已核查 %d 个管网液位监测点，当前无超警戒液位点", lvChecked))
		} else {
			parts = append(parts, fmt.Sprintf("已核查 %d 个管网液位点，超警戒 %d 处：%s", lvChecked, lvOver, strings.Join(lvTexts, "、")))
		}
	}

	var res *dsl.Result
	if len(dslRows) > 0 {
		if wantWaterlog && dslRows[0]["depth_cm"] != nil {
			res = &dsl.Result{
				Query:   dsl.Query{Metrics: []string{"depth_cm"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "today"}, Order: &dsl.Order{By: "depth_cm", Desc: true}, Chart: "rank", Title: "积水点深度监测"},
				Columns: []dsl.Column{{Key: "dim", Name: "监测点"}, {Key: "depth_cm", Name: "积水深度", Unit: "cm"}},
				Rows:    dslRows,
			}
		} else if dslRows[0]["level"] != nil {
			res = &dsl.Result{
				Query:   dsl.Query{Metrics: []string{"level"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "today"}, Order: &dsl.Order{By: "level", Desc: true}, Chart: "rank", Title: "超警戒液位管网点"},
				Columns: []dsl.Column{{Key: "dim", Name: "管网点"}, {Key: "level", Name: "当前液位", Unit: "m"}, {Key: "limit", Name: "警戒值", Unit: "m"}},
				Rows:    dslRows,
			}
		}
	} else {
		// 全部正常无超限时给出汇总 KPI 卡
		res = &dsl.Result{
			Query:   dsl.Query{Metrics: []string{"checked_points"}, PlantIDs: sc.PlantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "kpi", Title: "积水与管网液位监测概况"},
			Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "checked_points", Name: "监测点数", Unit: "个"}, {Key: "over_points", Name: "超警戒数", Unit: "个"}},
			Rows:    []map[string]any{{"dim": scopeName, "checked_points": float64(wlMeasured + lvChecked), "over_points": float64(wlOver + lvOver)}},
		}
	}
	return h.aiCrossResp(msg, scopeName+"："+strings.Join(parts, "；")+"。", res, 0.94,
		[]string{"排水泵站运行和溢流风险", "排口水质达标情况"}, nil)
}

func (h *H) aiAskDrainagePump(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("pump_stations") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无排水泵站台账（pump_stations）。", nil, 0.85, nil, nil)
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&stations)
	if len(stations) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前暂无排水泵站记录。", nil, 0.88, nil, nil)
	}

	statusCnt := map[string]int{}
	stByID := map[uint]model.PumpStation{}
	stIDs := make([]uint, 0, len(stations))
	for _, st := range stations {
		statusCnt[st.Status]++
		stByID[st.ID] = st
		stIDs = append(stIDs, st.ID)
	}

	// 泵站关联水泵累计运行时长
	runHoursByStation := map[uint]float64{}
	if h.aiCrossHas("devices") {
		var devs []model.Device
		h.DB.Where("plant_id IN ? AND (station_id IN ? OR station_type = ?)", sc.PlantIDs, stIDs, "pump").Find(&devs)
		for _, d := range devs {
			runHoursByStation[d.StationID] += d.RunHours
		}
	}

	// 溢流事件与高液位风险
	activeOverflow := 0
	var overflowNames []string
	if h.aiCrossHas("dr_overflow_events") {
		var evs []DrOverflowEvent
		h.DB.Where("plant_id IN ? AND active = ?", sc.PlantIDs, true).Find(&evs)
		activeOverflow = len(evs)
		for i, ev := range evs {
			if i < 3 {
				overflowNames = append(overflowNames, ev.WellName)
			}
		}
	}
	highRiskPumps := 0
	if h.aiCrossHas("dr_pump_env") {
		var envs []DrPumpEnv
		h.DB.Where("plant_id IN ? AND (flood_alarm = ? OR storage_state = ?)", sc.PlantIDs, true, "full").Find(&envs)
		highRiskPumps = len(envs)
	}

	dslRows := make([]map[string]any, 0, len(stations))
	var topRun []string
	for _, st := range stations {
		rh := httputil.Round(runHoursByStation[st.ID], 1)
		dslRows = append(dslRows, map[string]any{
			"dim":       st.Name,
			"run_hours": rh,
			"level":     httputil.Round(st.Level, 2),
		})
	}
	sort.SliceStable(dslRows, func(i, j int) bool {
		return dslRows[i]["run_hours"].(float64) > dslRows[j]["run_hours"].(float64)
	})
	for i, r := range dslRows {
		if i >= 4 {
			break
		}
		if r["run_hours"].(float64) > 0 {
			topRun = append(topRun, fmt.Sprintf("%s（累计 %.1f h，液位 %.2f m）", r["dim"], r["run_hours"], r["level"]))
		} else {
			topRun = append(topRun, fmt.Sprintf("%s（液位 %.2f m）", r["dim"], r["level"]))
		}
	}

	s := strings.ReplaceAll(msg, " ", "")
	runNote := ""
	if strings.Contains(s, "本周") && strings.Contains(s, "运行时长") {
		runNote = "（注：台账为设备累计运行时长，分泵周增量需对接累计电表窗口）"
	}
	answer := fmt.Sprintf("%s共有 %d 座泵站/调蓄设施（运行 %d 座、停机/备用 %d 座、故障 %d 座）；活动溢流事件 %d 起",
		scopeName, len(stations), statusCnt["running"]+statusCnt["normal"], statusCnt["stopped"]+statusCnt["standby"], statusCnt["fault"], activeOverflow)
	if len(overflowNames) > 0 {
		answer += fmt.Sprintf("（%s）", strings.Join(overflowNames, "、"))
	}
	if highRiskPumps > 0 {
		answer += fmt.Sprintf("，高水位/满容风险泵站 %d 座", highRiskPumps)
	}
	if len(topRun) > 0 {
		answer += "；重点站运行：" + strings.Join(topRun, "、")
	}
	answer += runNote + "。"

	metricKey := "run_hours"
	metricName := "泵组累计运行时长"
	metricUnit := "h"
	hasRunHours := false
	for _, r := range dslRows {
		if r["run_hours"].(float64) > 0 {
			hasRunHours = true
			break
		}
	}
	if !hasRunHours {
		metricKey = "level"
		metricName = "前池液位"
		metricUnit = "m"
	}
	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{metricKey},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: "last_7d"},
			Order:     &dsl.Order{By: metricKey, Desc: true},
			Chart:     "rank",
			Title:     "排水泵站运行与溢流风险",
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "泵站"},
			{Key: metricKey, Name: metricName, Unit: metricUnit},
		},
		Rows: dslRows,
	}
	if metricKey == "run_hours" {
		res.Columns = append(res.Columns, dsl.Column{Key: "level", Name: "前池液位", Unit: "m"})
	}
	return h.aiCrossResp(msg, answer, res, 0.92, []string{"当前积水点与超警戒液位", "排口水质达标情况"}, nil)
}

func (h *H) aiAskDrainageOutfall(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasOutfall := h.aiCrossHas("outfalls")
	hasBlack := h.aiCrossHas("dr_black_odor")
	hasSec := h.aiCrossHas("dr_river_sections")
	if !hasOutfall && !hasBlack && !hasSec {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无排口及受纳水体断面记录（缺测）。", nil, 0.85, nil, nil)
	}

	var outs []model.Outfall
	if hasOutfall {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&outs)
	}
	dryCnt := 0
	for _, o := range outs {
		if o.DryFlow {
			dryCnt++
		}
	}
	closedCnt := 0
	if h.aiCrossHas("dr_outfall_meta") && len(outs) > 0 {
		var cnt int64
		h.DB.Table("dr_outfall_meta").Where("plant_id IN ? AND stage = ?", sc.PlantIDs, "closed").Count(&cnt)
		closedCnt = int(cnt)
	}

	// 在线水质测点（排口或河道）
	var qMPs []model.MonitorPoint
	if h.aiCrossHas("monitor_points") {
		h.DB.Where("plant_id IN ? AND kind = ? AND target IN ?", sc.PlantIDs, "quality", []string{"outfall", "river"}).Find(&qMPs)
	}
	mpOk, mpFail := 0, 0
	for _, mp := range qMPs {
		if !mp.Online {
			continue
		}
		if mp.Limit > 0 && mp.Last > mp.Limit {
			mpFail++
		} else {
			mpOk++
		}
	}

	// 黑臭水体样本
	var boTotal, boRisk int
	var boNames []string
	if hasBlack {
		var bos []DrBlackOdor
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&bos)
		boTotal = len(bos)
		for _, b := range bos {
			if b.Grade == "mild" || b.Grade == "severe" {
				boRisk++
				if len(boNames) < 3 {
					boNames = append(boNames, fmt.Sprintf("%s(%s)", b.WaterName, b.Grade))
				}
			}
		}
	}

	if len(outs) == 0 && len(qMPs) == 0 && boTotal == 0 {
		return h.aiCrossResp(msg, scopeName+"当前暂无排口及水质监测实测记录（缺测）。", nil, 0.88, nil, nil)
	}

	var parts []string
	if len(outs) > 0 {
		parts = append(parts, fmt.Sprintf("共有排口 %d 个（旱天有水 %d 个，已销号 %d 个）", len(outs), dryCnt, closedCnt))
	}
	if mpOk+mpFail > 0 {
		rate := httputil.Round(float64(mpOk)/float64(mpOk+mpFail)*100, 1)
		parts = append(parts, fmt.Sprintf("在线水质监测点达标率 %.1f%%（%d/%d 达标）", rate, mpOk, mpOk+mpFail))
	} else {
		parts = append(parts, "排口在线水质传感器暂未接入实测（缺测）")
	}
	if boTotal > 0 {
		boDesc := fmt.Sprintf("关联河道黑臭监测 %d 处，异常 %d 处", boTotal, boRisk)
		if len(boNames) > 0 {
			boDesc += "（" + strings.Join(boNames, "、") + "）"
		}
		parts = append(parts, boDesc)
	}

	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"outfalls", "dry_flow"},
			PlantIDs:  sc.PlantIDs,
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Preset: "today"},
			Chart:     "kpi",
			Title:     "排口与受纳水体水质情况",
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "范围"},
			{Key: "outfalls", Name: "排口总数", Unit: "个"},
			{Key: "dry_flow", Name: "旱天出流", Unit: "个"},
			{Key: "quality_ok", Name: "水质达标点", Unit: "个"},
		},
		Rows: []map[string]any{{"dim": scopeName, "outfalls": float64(len(outs)), "dry_flow": float64(dryCnt), "quality_ok": float64(mpOk)}},
	}
	return h.aiCrossResp(msg, scopeName+"："+strings.Join(parts, "；")+"。", res, 0.91,
		[]string{"排水泵站运行和溢流风险", "当前积水点与超警戒液位"}, nil)
}

// =====================================================================
// 4. 水利工程（超汛限水库 / 超警戒站点 / 面雨量与24h预报 / 堤防安全监测与工程进度）
// =====================================================================

func (h *H) aiAskHydroOverLimit(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasRes := h.aiCrossHas("hyd_reservoirs")
	hasLev := h.aiCrossHas("hyd_levees")
	hasDemoRead := h.aiCrossHas("hyd_demo_asset_readings")
	hasMP := h.aiCrossHas("monitor_points")
	if !hasRes && !hasLev && !hasMP {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无水库与堤防防汛监测表（缺测）。", nil, 0.85, nil, nil)
	}

	var reservoirs []HydReservoir
	if hasRes {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&reservoirs)
	}
	var levees []HydLevee
	if hasLev {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&levees)
	}

	// 读取实时水位读数（hyd_demo_asset_readings 与 iot_point_latest）
	resReadings := map[uint]float64{}
	levReadings := map[uint]float64{}
	if hasDemoRead {
		var ars []HydDemoAssetReading
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&ars)
		for _, a := range ars {
			switch a.Kind {
			case "reservoir":
				resReadings[a.ObjectID] = a.Value
			case "levee":
				levReadings[a.ObjectID] = a.Value
			}
		}
	}

	type overItem struct {
		name  string
		kind  string
		level float64
		limit float64
		over  float64
	}
	var overRes, overLev []overItem
	measuredRes, measuredLev := 0, 0
	for _, r := range reservoirs {
		lvl, ok := resReadings[r.ID]
		if !ok {
			continue
		}
		measuredRes++
		if r.FloodLimit > 0 && lvl > r.FloodLimit {
			overRes = append(overRes, overItem{name: r.Name, kind: "水库(汛限)", level: lvl, limit: r.FloodLimit, over: lvl - r.FloodLimit})
		}
	}
	for _, l := range levees {
		lvl, ok := levReadings[l.ID]
		if !ok {
			continue
		}
		measuredLev++
		if l.Warn > 0 && lvl > l.Warn {
			overLev = append(overLev, overItem{name: l.Name, kind: "堤防(警戒)", level: lvl, limit: l.Warn, over: lvl - l.Warn})
		}
	}

	// 若问“站点”且无水库专指，也检查在线水位监测点
	var overSites []overItem
	if strings.Contains(msg, "站点") && hasMP {
		var mps []model.MonitorPoint
		h.DB.Where("plant_id IN ? AND kind = ?", sc.PlantIDs, "level").Find(&mps)
		for _, mp := range mps {
			if mp.Limit > 0 && mp.Last > mp.Limit {
				overSites = append(overSites, overItem{name: mp.Name, kind: "液位站(警戒)", level: mp.Last, limit: mp.Limit, over: mp.Last - mp.Limit})
			}
		}
	}

	if len(reservoirs) == 0 && len(levees) == 0 && len(overSites) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无水库及堤防水位监测台账（缺测）。", nil, 0.88, nil, nil)
	}
	if measuredRes == 0 && measuredLev == 0 && len(overSites) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s共有 %d 座水库、%d 段堤防在册，但当前均无实时水位读数（缺测），无法判定超汛限或超警戒水位。", scopeName, len(reservoirs), len(levees)), nil, 0.88,
			[]string{"面雨量和未来24小时预报", "堤防安全监测和隐患数量"}, nil)
	}

	allOver := append(append([]overItem{}, overRes...), overLev...)
	allOver = append(allOver, overSites...)
	sort.SliceStable(allOver, func(i, j int) bool { return allOver[i].over > allOver[j].over })

	if len(allOver) == 0 {
		res := &dsl.Result{
			Query:   dsl.Query{Metrics: []string{"measured_count", "over_count"}, PlantIDs: sc.PlantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "kpi", Title: "水库与堤防汛限警戒核查"},
			Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "measured_count", Name: "实测座/段数", Unit: "处"}, {Key: "over_count", Name: "超限数", Unit: "处"}},
			Rows:    []map[string]any{{"dim": scopeName, "measured_count": float64(measuredRes + measuredLev), "over_count": 0.0}},
		}
		return h.aiCrossResp(msg, fmt.Sprintf("%s已监测 %d 座水库、%d 段堤防，当前水位均在汛限/警戒水位以下。", scopeName, measuredRes, measuredLev), res, 0.95,
			[]string{"面雨量和未来24小时预报", "堤防安全监测和隐患数量"}, nil)
	}

	var texts []string
	dslRows := make([]map[string]any, 0, len(allOver))
	for i, o := range allOver {
		if i < 6 {
			texts = append(texts, fmt.Sprintf("%s（%s，水位 %.2f m，超限 +%.2f m）", o.name, o.kind, o.level, o.over))
		}
		dslRows = append(dslRows, map[string]any{
			"dim":     o.name,
			"over_m":  httputil.Round(o.over, 2),
			"level_m": httputil.Round(o.level, 2),
			"limit_m": httputil.Round(o.limit, 2),
		})
	}
	answer := fmt.Sprintf("%s当前共有 %d 处水位超汛限/超警戒（其中超汛限水库 %d 座、超警戒堤防 %d 段）：%s。",
		scopeName, len(allOver), len(overRes), len(overLev), strings.Join(texts, "；"))
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"over_m", "level_m"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "today"}, Order: &dsl.Order{By: "over_m", Desc: true}, Chart: "rank", Title: "超汛限/超警戒站点清单"},
		Columns: []dsl.Column{{Key: "dim", Name: "站点/工程"}, {Key: "over_m", Name: "超限值", Unit: "m"}, {Key: "level_m", Name: "当前水位", Unit: "m"}, {Key: "limit_m", Name: "控制水位", Unit: "m"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.96, []string{"面雨量和未来24小时预报", "堤防安全监测和隐患数量"}, []string{"请核实超限水库泄洪闸门调度方案并加强巡查"})
}

func (h *H) aiAskHydroRain(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasSt := h.aiCrossHas("hyd_stations")
	hasRain := h.aiCrossHas("hyd_demo_rain_hourly")
	hasFc := h.aiCrossHas("hyd_demo_forecast_24h")
	if !hasSt || (!hasRain && !hasFc) {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无雨量观测或未来24小时降雨预报数据（缺测）。", nil, 0.85, nil, nil)
	}
	var stations []HydStation
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&stations)
	if len(stations) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前暂无雨量/水文站台账记录。", nil, 0.88, nil, nil)
	}
	stIDs := make([]uint, 0, len(stations))
	for _, s := range stations {
		stIDs = append(stIDs, s.ID)
	}
	now := time.Now().UTC()
	end := now.Truncate(time.Hour)

	var rains []HydDemoRainHourly
	if hasRain {
		h.DB.Where("plant_id IN ? AND station_id IN ? AND at >= ? AND at <= ?", sc.PlantIDs, stIDs, end.Add(-23*time.Hour), end).Order("at asc").Find(&rains)
	}
	var fcs []HydDemoForecast24h
	if hasFc {
		h.DB.Where("plant_id IN ? AND station_id IN ? AND at > ? AND at <= ?", sc.PlantIDs, stIDs, end, end.Add(24*time.Hour)).Order("at asc").Find(&fcs)
	}
	if len(rains) == 0 && len(fcs) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s共有 %d 座测站，但当前无近24小时面雨量实测与未来24小时降雨预报记录（缺测）。", scopeName, len(stations)), nil, 0.88, nil, nil)
	}

	// 计算站均（面雨量）过去24h与未来24h累计值及逐时曲线
	obsByHour := map[time.Time][]float64{}
	obsStSum := map[uint]float64{}
	for _, r := range rains {
		obsByHour[r.At] = append(obsByHour[r.At], r.MM)
		obsStSum[r.StationID] += r.MM
	}
	fcByHour := map[time.Time][]float64{}
	fcStSum := map[uint]float64{}
	for _, f := range fcs {
		fcByHour[f.At] = append(fcByHour[f.At], f.MM)
		fcStSum[f.StationID] += f.MM
	}

	obsArea24 := 0.0
	if len(obsStSum) > 0 {
		for _, v := range obsStSum {
			obsArea24 += v
		}
		obsArea24 = httputil.Round(obsArea24/float64(len(obsStSum)), 1)
	}
	fcArea24 := 0.0
	if len(fcStSum) > 0 {
		for _, v := range fcStSum {
			fcArea24 += v
		}
		fcArea24 = httputil.Round(fcArea24/float64(len(fcStSum)), 1)
	}

	var times []time.Time
	dslRows := []map[string]any{}
	for t := range obsByHour {
		times = append(times, t)
	}
	for t := range fcByHour {
		if _, ok := obsByHour[t]; !ok {
			times = append(times, t)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	peakFcMM, peakFcTime := 0.0, ""
	for _, t := range times {
		vals := fcByHour[t]
		isFc := len(vals) > 0
		if !isFc {
			vals = obsByHour[t]
		}
		sum := 0.0
		for _, v := range vals {
			sum += v
		}
		avg := httputil.Round(sum/math.Max(1, float64(len(vals))), 2)
		if isFc && avg > peakFcMM {
			peakFcMM = avg
			peakFcTime = t.In(aiCST).Format("01-02 15:04")
		}
		dslRows = append(dslRows, map[string]any{"dim": t.In(aiCST).Format("2006-01-02 15:00"), "rain_mm": avg})
	}

	var parts []string
	if len(obsStSum) > 0 {
		parts = append(parts, fmt.Sprintf("近 24 小时实测面雨量 %.1f mm（%s，%d 站均值）", obsArea24, hydRainClass24(obsArea24), len(obsStSum)))
	} else {
		parts = append(parts, "近 24 小时实测面雨量缺测")
	}
	if len(fcStSum) > 0 {
		fcText := fmt.Sprintf("未来 24 小时预报面雨量 %.1f mm（%s）", fcArea24, hydRainClass24(fcArea24))
		if peakFcMM > 0 {
			fcText += fmt.Sprintf("，小时峰值 %.2f mm 出现在 %s", peakFcMM, peakFcTime)
		}
		parts = append(parts, fcText)
	} else {
		parts = append(parts, "未来 24 小时气象预报报文缺测")
	}

	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"rain_mm"}, PlantIDs: sc.PlantIDs, GroupBy: "time", Granularity: "hour", TimeRange: dsl.TimeRange{Preset: "last_24h"}, Chart: "line", Title: "面雨量实测与未来24小时预报"},
		Columns: []dsl.Column{{Key: "dim", Name: "时间"}, {Key: "rain_mm", Name: "小时面雨量", Unit: "mm"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, scopeName+"："+strings.Join(parts, "；")+"。", res, 0.93,
		[]string{"当前超汛限水库有哪些", "当前积水点与超警戒液位"}, nil)
}

func (h *H) aiAskHydroProjectLevee(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	hasHP := h.aiCrossHas("hyd_projects")
	hasCP := h.aiCrossHas("projects")
	hasLevee := h.aiCrossHas("hyd_levees")
	hasHazard := h.aiCrossHas("hyd_hazards")
	hasSafetyPt := h.aiCrossHas("hyd_safety_points")

	var hps []HydProject
	if hasHP {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&hps)
	}
	var cps []CockpitProject
	if hasCP {
		h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "在建").Order("id").Find(&cps)
	}
	var levees []HydLevee
	if hasLevee {
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("id").Find(&levees)
	}
	var openHazards []HydHazard
	var totalHazards int64
	if hasHazard {
		h.DB.Model(&HydHazard{}).Where("plant_id IN ?", sc.PlantIDs).Count(&totalHazards)
		h.DB.Where("plant_id IN ? AND status <> ?", sc.PlantIDs, "closed").Find(&openHazards)
	}
	var safetyPtCount int64
	if hasSafetyPt {
		h.DB.Table("hyd_safety_points").Where("plant_id IN ?", sc.PlantIDs).Count(&safetyPtCount)
	}

	if len(hps) == 0 && len(cps) == 0 && len(levees) == 0 && totalHazards == 0 && safetyPtCount == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无水利工程、堤防安全监测及隐患记录（缺测）。", nil, 0.85, nil, nil)
	}

	var parts []string
	dslRows := []map[string]any{}
	s := strings.ReplaceAll(msg, " ", "")
	if strings.Contains(s, "在建") || strings.Contains(s, "进度") {
		if len(cps) > 0 {
			progSum := 0.0
			for _, cp := range cps {
				progSum += cp.Progress
				dslRows = append(dslRows, map[string]any{"dim": cp.Name, "progress_pct": httputil.Round(cp.Progress, 1), "budget_wan": httputil.Round(cp.Budget, 1)})
			}
			parts = append(parts, fmt.Sprintf("在建工程 %d 项，平均进度 %.1f%%", len(cps), progSum/float64(len(cps))))
		}
		if len(hps) > 0 {
			plan, done, defects := 0, 0, 0
			for _, hp := range hps {
				plan += hp.InspectPlan
				done += hp.InspectDone
				defects += hp.Defects
				if len(cps) == 0 {
					rate := 0.0
					if hp.InspectPlan > 0 {
						rate = httputil.Round(float64(hp.InspectDone)/float64(hp.InspectPlan)*100, 1)
					}
					dslRows = append(dslRows, map[string]any{"dim": hp.Name, "progress_pct": rate, "defects": float64(hp.Defects)})
				}
			}
			rate := 0.0
			if plan > 0 {
				rate = httputil.Round(float64(done)/float64(plan)*100, 1)
			}
			parts = append(parts, fmt.Sprintf("水利工程台账 %d 座，本月巡检完成率 %.1f%%（%d/%d），未消缺陷 %d 项", len(hps), rate, done, plan, defects))
		}
	}

	if len(levees) > 0 || safetyPtCount > 0 || totalHazards > 0 {
		lenKm, riskPts := 0.0, 0
		for _, l := range levees {
			lenKm += l.LengthKm
			riskPts += l.RiskPoints
		}
		hazGrade := map[string]int{}
		for _, hz := range openHazards {
			hazGrade[hz.Grade]++
		}
		if len(levees) > 0 {
			parts = append(parts, fmt.Sprintf("堤防 %d 段（总长 %.1f km，险工险段 %d 处）", len(levees), lenKm, riskPts))
		}
		if safetyPtCount > 0 {
			parts = append(parts, fmt.Sprintf("工程安全监测点 %d 个", safetyPtCount))
		}
		parts = append(parts, fmt.Sprintf("堤防隐患累计 %d 处，当前未销号 %d 处（重大 %d、较大 %d、一般 %d）",
			totalHazards, len(openHazards), hazGrade["重大"], hazGrade["较大"], hazGrade["一般"]))
	}

	var res *dsl.Result
	if len(dslRows) > 0 {
		res = &dsl.Result{
			Query:   dsl.Query{Metrics: []string{"progress_pct"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "this_month"}, Order: &dsl.Order{By: "progress_pct", Desc: true}, Chart: "rank", Title: "水利工程建设与运维进度"},
			Columns: []dsl.Column{{Key: "dim", Name: "工程名称"}, {Key: "progress_pct", Name: "完成进度", Unit: "%"}},
			Rows:    dslRows,
		}
	} else {
		res = &dsl.Result{
			Query:   dsl.Query{Metrics: []string{"safety_points", "open_hazards"}, PlantIDs: sc.PlantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "today"}, Chart: "kpi", Title: "堤防安全监测与隐患概况"},
			Columns: []dsl.Column{{Key: "dim", Name: "范围"}, {Key: "safety_points", Name: "安全监测点", Unit: "个"}, {Key: "open_hazards", Name: "未闭环隐患", Unit: "处"}},
			Rows:    []map[string]any{{"dim": scopeName, "safety_points": float64(safetyPtCount), "open_hazards": float64(len(openHazards))}},
		}
	}
	return h.aiCrossResp(msg, scopeName+"："+strings.Join(parts, "；")+"。", res, 0.93,
		[]string{"当前超汛限水库有哪些", "面雨量和未来24小时预报"}, nil)
}

// =====================================================================
// 5. AI 算法中心（识别事件 / 误报率 / 模型调用 / 节能推荐采纳率 / 氨氮预测趋势）
// =====================================================================

func (h *H) aiAskVisionEvents(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("ai_vision_events") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无 AI 视觉识别事件表（ai_vision_events）。", nil, 0.85, nil, nil)
	}
	s := strings.ReplaceAll(msg, " ", "")
	now := time.Now().In(aiCST)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, aiCST)

	var evs []AIVisionEvent
	q := h.DB.Where("plant_id IN ?", sc.PlantIDs)
	modeLabel := "当前"
	if strings.Contains(s, "今日") || strings.Contains(s, "今天") {
		q = q.Where("created_at >= ?", today)
		modeLabel = "今日"
	} else if strings.Contains(s, "告警") {
		q = q.Where("status = ?", "pending")
		modeLabel = "当前待复核视觉告警"
	}
	q.Order("level asc, created_at desc").Find(&evs)

	if len(evs) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s%s暂无 AI 视觉识别事件记录。", scopeName, modeLabel), nil, 0.90,
			[]string{"本周预警误报率", "本周AI节能推荐采纳率"}, nil)
	}

	byAlgo := map[string]int{}
	byStatus := map[string]int{}
	for _, e := range evs {
		name := e.AlgoName
		if name == "" {
			name = e.Algo
		}
		byAlgo[name]++
		byStatus[e.Status]++
	}
	type kv struct {
		name string
		cnt  int
	}
	var algoList []kv
	for k, v := range byAlgo {
		algoList = append(algoList, kv{k, v})
	}
	sort.Slice(algoList, func(i, j int) bool { return algoList[i].cnt > algoList[j].cnt })

	var algoParts []string
	dslRows := make([]map[string]any, 0, len(algoList))
	for i, a := range algoList {
		if i < 5 {
			algoParts = append(algoParts, fmt.Sprintf("%s %d 起", a.name, a.cnt))
		}
		dslRows = append(dslRows, map[string]any{"dim": a.name, "event_count": float64(a.cnt)})
	}
	answer := fmt.Sprintf("%s%s共识别 %d 起事件（待复核 %d 起、已确认/转单 %d 起、误报 %d 起）；按算法分布：%s。",
		scopeName, modeLabel, len(evs), byStatus["pending"], byStatus["confirmed"]+byStatus["workorder"], byStatus["false"], strings.Join(algoParts, "、"))
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"event_count"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "today"}, Order: &dsl.Order{By: "event_count", Desc: true}, Chart: "rank", Title: modeLabel + " AI 视觉识别事件分布"},
		Columns: []dsl.Column{{Key: "dim", Name: "视觉算法"}, {Key: "event_count", Name: "识别事件数", Unit: "起"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.95, []string{"本周预警误报率", "模型调用次数排名"}, nil)
}

func (h *H) aiAskVisionFalseRate(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("ai_vision_events") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无 AI 视觉识别事件表（ai_vision_events），本周预警误报率缺测。", nil, 0.85, nil, nil)
	}
	now := time.Now().In(aiCST)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, aiCST)
	wd := (int(today.Weekday()) + 6) % 7
	weekStart := today.AddDate(0, 0, -wd)

	var evs []AIVisionEvent
	h.DB.Where("plant_id IN ? AND created_at >= ?", sc.PlantIDs, weekStart).Find(&evs)
	if len(evs) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s本周暂无 AI 视觉识别预警事件，误报率暂无实测样本。", scopeName), nil, 0.88,
			[]string{"今日 AI 识别事件汇总"}, nil)
	}

	type stat struct {
		name                            string
		total, confirmed, fals, pending int
	}
	byAlgo := map[string]*stat{}
	totConfirmed, totFalse, totPending := 0, 0, 0
	for _, e := range evs {
		nm := e.AlgoName
		if nm == "" {
			nm = e.Algo
		}
		st := byAlgo[nm]
		if st == nil {
			st = &stat{name: nm}
			byAlgo[nm] = st
		}
		st.total++
		switch e.Status {
		case "confirmed", "workorder":
			st.confirmed++
			totConfirmed++
		case "false":
			st.fals++
			totFalse++
		case "pending":
			st.pending++
			totPending++
		}
	}

	reviewed := totConfirmed + totFalse
	if reviewed == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s本周共有 %d 条 AI 识别预警，均处于待人工复核状态（已复核 0 条），暂无法计算实测误报率。", scopeName, len(evs)), nil, 0.88,
			[]string{"当前视觉识别告警有哪些"}, nil)
	}

	overallRate := httputil.Round(float64(totFalse)/float64(reviewed)*100, 1)
	dslRows := make([]map[string]any, 0, len(byAlgo))
	for _, st := range byAlgo {
		rev := st.confirmed + st.fals
		if rev == 0 {
			continue
		}
		fr := httputil.Round(float64(st.fals)/float64(rev)*100, 1)
		dslRows = append(dslRows, map[string]any{"dim": st.name, "false_rate": fr, "reviewed": float64(rev)})
	}
	sort.SliceStable(dslRows, func(i, j int) bool {
		return dslRows[i]["false_rate"].(float64) > dslRows[j]["false_rate"].(float64)
	})

	answer := fmt.Sprintf("%s本周 AI 识别预警共 %d 条，已人工复核 %d 条（属实 %d 条、误报 %d 条、待复核 %d 条），本周实测预警误报率为 %.1f%%。",
		scopeName, len(evs), reviewed, totConfirmed, totFalse, totPending, overallRate)
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"false_rate"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: "false_rate", Desc: true}, Chart: "rank", Title: "本周各算法预警误报率"},
		Columns: []dsl.Column{{Key: "dim", Name: "视觉算法"}, {Key: "false_rate", Name: "误报率", Unit: "%"}, {Key: "reviewed", Name: "已复核数", Unit: "条"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.95, []string{"今日 AI 识别事件汇总", "模型调用次数排名"}, nil)
}

func (h *H) aiAskModelCalls(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	type rankItem struct {
		name  string
		kind  string
		count int64
	}
	var items []rankItem

	if h.aiCrossHas("ai_vision_events") {
		var rows []struct {
			AlgoName string
			N        int64
		}
		h.DB.Table("ai_vision_events").Select("COALESCE(NULLIF(algo_name,''), algo) AS algo_name, COUNT(*) AS n").
			Where("plant_id IN ?", sc.PlantIDs).Group("algo_name").Order("n desc").Scan(&rows)
		for _, r := range rows {
			if r.N > 0 {
				items = append(items, rankItem{name: r.AlgoName, kind: "视觉模型", count: r.N})
			}
		}
	}
	if h.aiCrossHas("ww_control_logs") {
		var rows []struct {
			LoopName string
			N        int64
		}
		h.DB.Table("ww_control_logs").Select("COALESCE(NULLIF(loop_name,''), ctrl_loop) AS loop_name, COUNT(*) AS n").
			Where("plant_id IN ?", sc.PlantIDs).Group("loop_name").Order("n desc").Scan(&rows)
		for _, r := range rows {
			if r.N > 0 {
				items = append(items, rankItem{name: r.LoopName, kind: "智能控制模型", count: r.N})
			}
		}
	}
	if h.aiCrossHas("ai_agent_reports") {
		var rows []struct {
			Agent string
			N     int64
		}
		h.DB.Table("ai_agent_reports").Select("agent, COUNT(*) AS n").
			Where("plant_id IN ?", sc.PlantIDs).Group("agent").Order("n desc").Scan(&rows)
		for _, r := range rows {
			if r.N > 0 {
				items = append(items, rankItem{name: r.Agent, kind: "研判智能体", count: r.N})
			}
		}
	}

	if len(items) == 0 {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无模型推理/触发记录（视觉识别事件、智能控制建议、智能体研判报告表均为空；且平台未单独落库底层 LLM API 调用流水）。", nil, 0.85, nil, nil)
	}

	sort.SliceStable(items, func(i, j int) bool { return items[i].count > items[j].count })
	var tops []string
	dslRows := make([]map[string]any, 0, len(items))
	for i, it := range items {
		if i < 5 {
			tops = append(tops, fmt.Sprintf("%s（%s，%d 次）", it.name, it.kind, it.count))
		}
		dslRows = append(dslRows, map[string]any{"dim": it.name, "call_count": float64(it.count)})
	}
	answer := fmt.Sprintf("%s按平台已落库的各 AI 场景模型业务触发/产出记录数排名（说明：不含未落库的纯文本 API 流水）：%s。", scopeName, strings.Join(tops, "、"))
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"call_count"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: "call_count", Desc: true}, Chart: "rank", Title: "AI 模型业务触发次数排名"},
		Columns: []dsl.Column{{Key: "dim", Name: "AI 模型/能力"}, {Key: "call_count", Name: "记录次数", Unit: "次"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.90, []string{"本周AI节能推荐采纳率", "本周预警误报率"}, nil)
}

func (h *H) aiAskEnergyAdopt(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("ww_control_logs") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无智能控制推荐记录表（ww_control_logs），采纳率缺测。", nil, 0.85, nil, nil)
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	wd := (int(today.Weekday()) + 6) % 7
	weekStart := today.AddDate(0, 0, -wd)

	var logs []WwControlLog
	h.DB.Where("plant_id IN ? AND created_at >= ?", sc.PlantIDs, weekStart).Find(&logs)
	periodLabel := "本周"
	if len(logs) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s本周暂无 AI 节能/控制推荐日志（缺测）。", scopeName), nil, 0.88,
			[]string{"本周电耗最高的厂站"}, nil)
	}

	type loopStat struct {
		name              string
		total, adopt      int
		savingSum, savCnt float64
	}
	byLoop := map[string]*loopStat{}
	total, adopted := 0, 0
	savingSum, savCnt := 0.0, 0
	for _, lg := range logs {
		nm := lg.LoopName
		if nm == "" {
			nm = lg.Loop
		}
		ls := byLoop[nm]
		if ls == nil {
			ls = &loopStat{name: nm}
			byLoop[nm] = ls
		}
		ls.total++
		total++
		if lg.Mode == "采纳建议" {
			ls.adopt++
			adopted++
			if lg.SavingPct > 0 {
				ls.savingSum += lg.SavingPct
				ls.savCnt++
				savingSum += lg.SavingPct
				savCnt++
			}
		}
	}
	rate := httputil.Round(float64(adopted)/float64(total)*100, 1)
	avgSav := 0.0
	if savCnt > 0 {
		avgSav = httputil.Round(savingSum/float64(savCnt), 1)
	}

	var parts []string
	dslRows := make([]map[string]any, 0, len(byLoop))
	for _, ls := range byLoop {
		lr := httputil.Round(float64(ls.adopt)/float64(ls.total)*100, 1)
		parts = append(parts, fmt.Sprintf("%s %.1f%%（%d/%d）", ls.name, lr, ls.adopt, ls.total))
		dslRows = append(dslRows, map[string]any{"dim": ls.name, "adopt_rate": lr, "total_count": float64(ls.total)})
	}
	sort.SliceStable(dslRows, func(i, j int) bool { return dslRows[i]["adopt_rate"].(float64) > dslRows[j]["adopt_rate"].(float64) })

	answer := fmt.Sprintf("%s%s AI 节能推荐共 %d 次，采纳 %d 次，采纳率 %.1f%%", scopeName, periodLabel, total, adopted, rate)
	if savCnt > 0 {
		answer += fmt.Sprintf("，已采纳建议平均预计节能 %.1f%%", avgSav)
	}
	answer += "；分回路：" + strings.Join(parts, "、") + "。"
	res := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"adopt_rate", "total_count"}, PlantIDs: sc.PlantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: "adopt_rate", Desc: true}, Chart: "rank", Title: "本周 AI 节能推荐采纳率"},
		Columns: []dsl.Column{{Key: "dim", Name: "控制回路"}, {Key: "adopt_rate", Name: "采纳率", Unit: "%"}, {Key: "total_count", Name: "推荐次数", Unit: "次"}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, 0.95, []string{"本周电耗最高的厂站", "模型调用次数排名"}, nil)
}

func (h *H) aiAskPredictTrend(sc *mw.Scope, msg string) gin.H {
	scopeName := h.aiCrossScopeLabel(sc)
	if !h.aiCrossHas("metric_points") {
		return h.aiCrossResp(msg, scopeName+"当前数据库暂无历史监测时序表（metric_points），无法生成预测趋势。", nil, 0.85, nil, nil)
	}
	s := strings.ReplaceAll(msg, " ", "")
	ls := strings.ToLower(s)
	target, label, unit := "nh3_out", "出水氨氮", "mg/L"
	switch {
	case strings.Contains(s, "进水氨氮"):
		target, label, unit = "nh3_in", "进水氨氮", "mg/L"
	case strings.Contains(ls, "cod"):
		target, label, unit = "cod_out", "出水COD", "mg/L"
	case strings.Contains(s, "总氮"):
		target, label, unit = "tn_out", "出水总氮", "mg/L"
	case strings.Contains(s, "总磷"):
		target, label, unit = "tp_out", "出水总磷", "mg/L"
	case strings.Contains(s, "电耗"):
		target, label, unit = "power", "用电量", "kWh"
	case strings.Contains(s, "进水") || strings.Contains(s, "水量"):
		target, label, unit = "inflow", "进水量", "m³"
	}

	names := h.plantNames(sc.PlantIDs)
	end := time.Now().Add(time.Hour)
	start := end.Add(-15 * 24 * time.Hour)
	// 取第一座有足够历史点的厂站，或汇总均值预测
	var bestPlant uint
	var bestFC ai.Forecast
	for _, pid := range sc.PlantIDs {
		var pts []model.MetricPoint
		h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", pid, target, start, end).Order("ts asc").Find(&pts)
		if len(pts) == 0 {
			continue
		}
		hist := make([]ai.TSPoint, 0, len(pts))
		for _, p := range pts {
			hist = append(hist, ai.TSPoint{T: p.TS, V: p.Value})
		}
		f := ai.SeasonalForecast(hist, 24, 7, 72)
		if len(f.Points) > 0 {
			bestPlant = pid
			bestFC = f
			break
		}
	}

	if bestPlant == 0 || len(bestFC.Points) == 0 {
		return h.aiCrossResp(msg, fmt.Sprintf("%s历史 %s 监测点数据不足，暂无法生成未来 24 小时预测趋势。", scopeName, label), nil, 0.86, nil, nil)
	}

	sum, peak, low := 0.0, -math.MaxFloat64, math.MaxFloat64
	peakT := ""
	dslRows := make([]map[string]any, 0, len(bestFC.Points))
	for _, pt := range bestFC.Points {
		sum += pt.Yhat
		if pt.Yhat > peak {
			peak = pt.Yhat
			peakT = pt.T.In(aiCST).Format("01-02 15:04")
		}
		if pt.Yhat < low {
			low = pt.Yhat
		}
		dslRows = append(dslRows, map[string]any{
			"dim":  pt.T.In(aiCST).Format("2006-01-02 15:00"),
			target: httputil.Round(pt.Yhat, 3),
		})
	}
	avg := sum / float64(len(bestFC.Points))
	pName := names[bestPlant]
	if pName == "" {
		pName = fmt.Sprintf("厂站#%d", bestPlant)
	}

	limitNote := ""
	if lim := ai.Limits[target]; lim > 0 && unit == "mg/L" {
		if peak > lim {
			limitNote = fmt.Sprintf("，峰值超过排放限值 %s mg/L", ai.FmtNum(lim))
		} else {
			limitNote = fmt.Sprintf("，均低于排放限值 %s mg/L（峰值占限值 %.0f%%）", ai.FmtNum(lim), peak/lim*100)
		}
	}
	answer := fmt.Sprintf("【%s · 未来24小时%s预测】均值 %s %s，峰值 %s %s（%s），谷值 %s %s%s；回测准确率 %.1f%%。",
		pName, label, ai.FmtNum(avg), unit, ai.FmtNum(peak), unit, peakT, ai.FmtNum(low), unit, limitNote, bestFC.Accuracy*100)
	res := &dsl.Result{
		Query: dsl.Query{
			Metrics:     []string{target},
			PlantIDs:    []uint{bestPlant},
			GroupBy:     "time",
			Granularity: "hour",
			TimeRange:   dsl.TimeRange{Preset: "last_24h"},
			Chart:       "line",
			Title:       pName + "未来24小时" + label + "预测趋势",
		},
		Columns: []dsl.Column{{Key: "dim", Name: "预测时间"}, {Key: target, Name: label + "预测", Unit: unit}},
		Rows:    dslRows,
	}
	return h.aiCrossResp(msg, answer, res, math.Max(0.75, bestFC.Accuracy),
		[]string{"本周AI节能推荐采纳率", "本月各厂出水达标率排名"}, nil)
}
