// Package ai AI 中枢：自然语言 → 指标 DSL（大模型优先，规则解析兜底）。
// 大模型只负责“理解问题并输出 DSL JSON”，取数、权限、计算全部在 Go 侧完成。
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"swplatform/internal/config"
	"swplatform/internal/dsl"
)

type Catalog struct {
	Metrics []MetricDesc `json:"metrics"`
	Plants  []PlantDesc  `json:"plants"`
}
type MetricDesc struct{ Code, Name, Unit, Synonyms string }
type PlantDesc struct {
	ID    uint
	Name  string
	Short string
}

type Engine struct {
	cfg        config.Config
	allowNoKey bool
	client     *http.Client
}

func New(c config.Config) *Engine {
	return &Engine{
		cfg:        c,
		allowNoKey: c.LLMAllowNoKey,
		client:     &http.Client{Timeout: 40 * time.Second},
	}
}

func (e *Engine) LLMEnabled() bool {
	if e == nil {
		return false
	}
	baseURL := strings.TrimSpace(e.cfg.LLMBaseURL)
	model := strings.TrimSpace(e.cfg.LLMModel)
	apiKey := strings.TrimSpace(e.cfg.LLMAPIKey)
	return baseURL != "" && model != "" && (apiKey != "" || e.allowNoKey)
}

var (
	reLogBearer = regexp.MustCompile(`(?i)bearer\s+\S+`)
	reLogAuth   = regexp.MustCompile(`(?i)authorization\s*[:=]\s*[^\s,;]+`)
	reLogURL    = regexp.MustCompile(`https?://[^\s"']+`)
	reLogSecret = regexp.MustCompile(`(?i)(api[_-]?key|token|secret)\s*[:=]\s*[^\s,;]+`)
)

// sanitizeLogReason 对大模型降级日志原因进行严格脱敏，避免泄露密钥、认证头或完整请求地址。
func (e *Engine) sanitizeLogReason(raw string) string {
	s := raw
	if e != nil {
		if k := strings.TrimSpace(e.cfg.LLMAPIKey); k != "" {
			s = strings.ReplaceAll(s, k, "[已脱敏]")
		}
		if u := strings.TrimSpace(e.cfg.LLMBaseURL); u != "" {
			s = strings.ReplaceAll(s, u, "[LLM_URL]")
		}
	}
	s = reLogBearer.ReplaceAllString(s, "Bearer [已脱敏]")
	s = reLogAuth.ReplaceAllString(s, "Authorization:[已脱敏]")
	s = reLogURL.ReplaceAllString(s, "[URL]")
	s = reLogSecret.ReplaceAllString(s, "$1=[已脱敏]")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 240 {
		s = string(r[:240]) + "…"
	}
	if s == "" {
		return "未知错误"
	}
	return s
}

func (e *Engine) logFallback(op string, start time.Time, err error) {
	reason := "未知错误"
	if err != nil {
		reason = e.sanitizeLogReason(err.Error())
	}
	log.Printf("[ai] llm fallback op=%s elapsed=%s reason=%s", op, time.Since(start).Round(time.Millisecond), reason)
}

// DisplayName 对外统一的模型名称，与底层供应商解耦
func (e *Engine) DisplayName() string { return e.cfg.LLMDisplayName }

// Parse 返回 DSL 与解析方式（llm|rule）
func (e *Engine) Parse(ctx context.Context, question string, cat Catalog) (dsl.Query, string, error) {
	if e.LLMEnabled() {
		start := time.Now()
		q, err := e.llmParse(ctx, question, cat)
		if err == nil {
			return q, "llm", nil
		}
		e.logFallback("parse", start, err)
	}
	q, err := RuleParse(question, cat)
	return q, "rule", err
}

const sysPrompt = `你是智慧水务平台的指标查询解析器。只输出一个 JSON 对象，不要输出任何解释或 SQL。
JSON 字段：metrics(指标code数组,只能从目录中选), agg(可选 sum|avg|max|min), plantIds(厂站id数组,未指定则为空),
groupBy(none|plant|time), granularity(hour|day|month), timeRange.preset(today|yesterday|last_24h|last_7d|last_30d|this_month|last_month),
order({by,desc}), limit, chart(line|bar|table|kpi|rank), title(中文标题)。`

func (e *Engine) llmParse(ctx context.Context, question string, cat Catalog) (dsl.Query, error) {
	catJSON, _ := json.Marshal(cat)
	var q dsl.Query
	txt, err := e.chatJSON(ctx, sysPrompt+"\n目录："+string(catJSON), question)
	if err != nil {
		return q, err
	}
	if err := json.Unmarshal([]byte(txt), &q); err != nil {
		return q, errors.New("LLM 返回 DSL JSON 解析失败")
	}
	if len(q.Metrics) == 0 {
		return q, errors.New("LLM 未给出指标")
	}
	return q, nil
}

// ChatJSON 调用私有大模型（OpenAI 兼容接口）并返回 JSON 文本。
// 只用于“理解 → 结构化输出”（DSL / 页面配置 / 意图），从不让模型生成 SQL 或直接执行写操作。
func (e *Engine) ChatJSON(ctx context.Context, system, user string) (string, error) {
	start := time.Now()
	txt, err := e.chatJSON(ctx, system, user)
	if err != nil {
		e.logFallback("chat_json", start, err)
		return "", err
	}
	return txt, nil
}

func (e *Engine) chatJSON(ctx context.Context, system, user string) (string, error) {
	if !e.LLMEnabled() {
		return "", errors.New("未配置大模型")
	}
	body, _ := json.Marshal(map[string]any{
		"model":           e.cfg.LLMModel,
		"temperature":     0,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.cfg.LLMBaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", errors.New(e.sanitizeLogReason(err.Error()))
	}
	req.Header.Set("Content-Type", "application/json")
	if e.cfg.LLMAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.cfg.LLMAPIKey)
	}
	res, err := e.client.Do(req)
	if err != nil {
		return "", errors.New(e.sanitizeLogReason(err.Error()))
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("LLM 接口返回异常状态码 %d", res.StatusCode)
	}
	var out struct {
		Choices []struct{ Message struct{ Content string } } `json:"choices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("LLM 无有效返回")
	}
	return ExtractJSON(out.Choices[0].Message.Content), nil
}

// ExtractJSON 从模型输出中截取第一个 JSON 对象（兼容 ```json 代码块与前后说明文字）
func ExtractJSON(txt string) string {
	i := strings.Index(txt, "{")
	j := strings.LastIndex(txt, "}")
	if i < 0 || j < i {
		return txt
	}
	return txt[i : j+1]
}

var (
	reNum     = regexp.MustCompile(`(?i)(前|top)\s*(\d+)`)
	reLastN   = regexp.MustCompile(`(近|最近|过去)\s*(\d+)\s*(天|日|小时|个月|月)`)
	reCnNum   = map[string]int{"一": 1, "两": 2, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10}
	reLastCnN = regexp.MustCompile(`(近|最近|过去)\s*([一两二三四五六七八九十])\s*(天|日|周|个月|月)`)
)

// 未带“进水/出水”前缀的污染物名称：按语境补全，默认出水口径（考核口径）
var bareMetrics = []struct {
	words   []string
	in, out string
}{
	{[]string{"COD", "cod", "化学需氧量"}, "cod_in", "cod_out"},
	{[]string{"氨氮", "NH3-N"}, "nh3_in", "nh3_out"},
	{[]string{"总氮", "TN"}, "tn_in", "tn_out"},
	{[]string{"总磷", "TP"}, "tp_in", "tp_out"},
}

// 口语化同义词补充（语义层同义词之外）
var extraSyn = []struct {
	words []string
	codes []string
}{
	{[]string{"药耗", "加药量", "药剂"}, []string{"pac", "carbon"}},
	{[]string{"除磷剂", "聚合氯化铝"}, []string{"pac"}},
	{[]string{"污水量", "水量", "处理量"}, []string{"inflow"}},
	{[]string{"电量", "用电"}, []string{"power"}},
	{[]string{"污泥量", "产泥"}, []string{"sludge"}},
	{[]string{"溶氧", "DO"}, []string{"do_avg"}},
}

func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if w != "" && strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func hasCode(codes []string, target string) bool {
	for _, c := range codes {
		if c == target {
			return true
		}
	}
	return false
}

// isSupplyContext 判断是否处于供水/管网漏损语境，保护裸词“水量”不被误映射到污水 inflow
func isSupplyContext(s string) bool {
	ls := strings.ToLower(s)
	return containsAny(s, "供水", "出厂水", "自来水", "管网", "漏损", "压力合格率", "产销差", "余氯", "浑浊度") ||
		containsAny(ls, "cjj92", "mnf")
}

func addMetric(q *dsl.Query, code string) {
	for _, m := range q.Metrics {
		if m == code {
			return
		}
	}
	q.Metrics = append(q.Metrics, code)
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// RuleParse 规则解析兜底（无大模型时演示可用）
func RuleParse(s string, cat Catalog) (dsl.Query, error) { return RuleParseAt(s, cat, time.Now()) }

// RuleParseAt 以给定“当前时间”解析（便于单元测试固定日期）
func RuleParseAt(s string, cat Catalog, now time.Time) (dsl.Query, error) {
	raw := strings.TrimSpace(s)
	s = strings.ReplaceAll(raw, " ", "")
	q := dsl.Query{GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "last_7d"}}

	// ---- 指标 ----
	energyPerTon := containsAny(s, "吨水电耗", "单位电耗", "吨水能耗", "单耗")
	if energyPerTon {
		q.Metrics = []string{"power", "inflow"}
	} else {
		// 语义层：名称 / 同义词，目录已按名称长度降序，长词优先
		used := s
		supplyCtx := isSupplyContext(s)
		for _, m := range cat.Metrics {
			words := append([]string{m.Name}, strings.Split(m.Synonyms, ",")...)
			for _, w := range words {
				w = strings.TrimSpace(w)
				if w == "" {
					continue
				}
				if supplyCtx && m.Code == "inflow" && (w == "水量" || w == "处理量") {
					continue
				}
				if strings.Contains(used, w) {
					addMetric(&q, m.Code)
					used = strings.ReplaceAll(used, w, "□") // 消费掉，避免“出水氨氮”再命中裸“氨氮”
					break
				}
			}
		}
		for _, b := range bareMetrics {
			if containsAny(used, b.words...) {
				if strings.Contains(s, "进水") && !strings.Contains(s, "出水") {
					addMetric(&q, b.in)
				} else {
					addMetric(&q, b.out)
				}
			}
		}
		if len(q.Metrics) == 0 {
			for _, e := range extraSyn {
				for _, w := range e.words {
					if supplyCtx && hasCode(e.codes, "inflow") && (w == "水量" || w == "处理量") {
						continue
					}
					if w != "" && strings.Contains(used, w) {
						for _, c := range e.codes {
							addMetric(&q, c)
						}
						break
					}
				}
			}
		}
	}
	if len(q.Metrics) > 6 {
		q.Metrics = q.Metrics[:6]
	}
	if len(q.Metrics) == 0 {
		return q, errors.New("没识别到要查的指标。可以这样问：上周各厂处理水量排名 / 金湖厂近7天出水总氮趋势 / 本月吨水电耗最高的厂")
	}

	// ---- 厂站 ----
	for _, p := range cat.Plants {
		short := strings.TrimSuffix(p.Short, "厂")
		if strings.Contains(s, p.Name) || strings.Contains(s, p.Short) || (len([]rune(short)) >= 2 && strings.Contains(s, short)) {
			q.PlantIDs = append(q.PlantIDs, p.ID)
		}
	}

	// ---- 时间 ----
	today := dayStart(now)
	setRange := func(st, en time.Time) { q.TimeRange = dsl.TimeRange{Start: st, End: en} }
	presets := [][2]string{{"今天", "today"}, {"今日", "today"}, {"当天", "today"}, {"昨天", "yesterday"}, {"昨日", "yesterday"},
		{"24小时", "last_24h"}, {"一天内", "last_24h"},
		{"本月", "this_month"}, {"这个月", "this_month"}, {"当月", "this_month"}, {"上月", "last_month"}, {"上个月", "last_month"},
		{"近一个月", "last_30d"}, {"最近一个月", "last_30d"}, {"近一月", "last_30d"},
		{"一周", "last_7d"}, {"近7日", "last_7d"}}
	matched := false
	switch {
	case containsAny(s, "上周", "上星期", "上一周"):
		// 自然周：上周一 00:00 至本周一 00:00
		wd := (int(today.Weekday()) + 6) % 7 // 周一=0
		mon := today.AddDate(0, 0, -wd)
		setRange(mon.AddDate(0, 0, -7), mon)
		matched = true
	case containsAny(s, "本周", "这周", "这星期"):
		wd := (int(today.Weekday()) + 6) % 7
		setRange(today.AddDate(0, 0, -wd), now)
		matched = true
	case strings.Contains(s, "前天"):
		setRange(today.AddDate(0, 0, -2), today.AddDate(0, 0, -1))
		matched = true
	}
	if !matched {
		if m := reLastN.FindStringSubmatch(s); m != nil {
			var n int
			fmt.Sscan(m[2], &n)
			matched = applyLastN(&q, n, m[3], now)
		} else if m := reLastCnN.FindStringSubmatch(s); m != nil {
			n := reCnNum[m[2]]
			if m[3] == "周" {
				n, m[3] = n*7, "天"
			}
			matched = applyLastN(&q, n, m[3], now)
		}
	}
	if !matched {
		for _, p := range presets {
			if strings.Contains(s, p[0]) {
				q.TimeRange = dsl.TimeRange{Preset: p[1]}
				break
			}
		}
	}

	// ---- 聚合方式 ----
	switch {
	case containsAny(s, "平均", "均值"):
		q.Agg = "avg"
	case containsAny(s, "峰值", "最大值"):
		q.Agg = "max"
	case containsAny(s, "最小值", "谷值"):
		q.Agg = "min"
	case containsAny(s, "累计", "总量", "合计", "总共"):
		if !containsAny(s, "总氮", "总磷") || strings.Contains(s, "总量") || strings.Contains(s, "累计") {
			q.Agg = "sum"
		}
	}
	if q.Agg == "sum" {
		// 浓度类指标累加无意义，回退默认（均值）
		for _, m := range q.Metrics {
			if strings.HasSuffix(m, "_in") || strings.HasSuffix(m, "_out") || m == "do_avg" || m == "mlss" {
				q.Agg = ""
			}
		}
	}

	// ---- 维度与图表 ----
	isTrend := containsAny(s, "趋势", "每天", "逐日", "变化", "走势", "曲线", "每小时", "逐时", "波动", "每月", "逐月")
	isPlant := containsAny(s, "各厂", "排名", "哪个厂", "哪座厂", "哪家", "对比", "各个", "每个厂", "各水厂", "所有厂", "厂站排名", "排行", "最高的厂", "最低的厂", "最多的厂", "最少的厂")
	switch {
	case isTrend:
		q.GroupBy, q.Granularity, q.Chart = "time", "day", "line"
		if containsAny(s, "小时", "逐时") || q.TimeRange.Preset == "today" || q.TimeRange.Preset == "yesterday" || q.TimeRange.Preset == "last_24h" {
			q.Granularity = "hour"
		}
		if containsAny(s, "每月", "逐月") {
			q.Granularity = "month"
		}
	case isPlant || (len(q.PlantIDs) != 1 && containsAny(s, "最高", "最低", "最多", "最少", "最大", "最小")):
		q.GroupBy, q.Chart = "plant", "rank"
		if strings.Contains(s, "对比") && len(q.Metrics) > 1 {
			q.Chart = "bar"
		}
	case containsAny(s, "明细", "列表", "表格"):
		q.GroupBy, q.Chart = "plant", "table"
	default:
		q.Chart = "kpi"
	}

	// ---- 排序 / TopN ----
	orderBy := q.Metrics[0]
	if energyPerTon {
		orderBy = "" // 吨水电耗为派生指标，取数层无法按其排序，由结论生成与前端按 kwh_t 排序
	}
	if q.GroupBy == "plant" && orderBy != "" {
		switch {
		case containsAny(s, "最低", "最少", "最小", "倒数", "升序"):
			q.Order = &dsl.Order{By: orderBy}
		default:
			q.Order = &dsl.Order{By: orderBy, Desc: true}
		}
	}
	if m := reNum.FindStringSubmatch(s); m != nil {
		fmt.Sscan(m[2], &q.Limit)
	}
	q.Title = strings.TrimRight(raw, "？?。.！!")
	return q, nil
}

func applyLastN(q *dsl.Query, n int, unit string, now time.Time) bool {
	if n <= 0 {
		return false
	}
	today := dayStart(now)
	switch unit {
	case "小时":
		if n == 24 {
			q.TimeRange = dsl.TimeRange{Preset: "last_24h"}
		} else {
			q.TimeRange = dsl.TimeRange{Start: now.Add(-time.Duration(n) * time.Hour), End: now}
		}
	case "天", "日":
		switch n {
		case 7:
			q.TimeRange = dsl.TimeRange{Preset: "last_7d"}
		case 30:
			q.TimeRange = dsl.TimeRange{Preset: "last_30d"}
		case 1:
			q.TimeRange = dsl.TimeRange{Preset: "last_24h"}
		default:
			q.TimeRange = dsl.TimeRange{Start: today.AddDate(0, 0, -n), End: now}
		}
	case "个月", "月":
		if n == 1 {
			q.TimeRange = dsl.TimeRange{Preset: "last_30d"}
		} else {
			q.TimeRange = dsl.TimeRange{Start: today.AddDate(0, -n, 0), End: now}
		}
	default:
		return false
	}
	return true
}

// RangeLabel 时间范围的中文描述
func RangeLabel(tr dsl.TimeRange) string {
	if l, ok := map[string]string{"today": "今天", "yesterday": "昨天", "last_24h": "近24小时", "last_7d": "近7天", "last_30d": "近30天",
		"this_month": "本月", "last_month": "上月"}[tr.Preset]; ok {
		return l
	}
	if !tr.Start.IsZero() {
		return tr.Start.Format("01月02日") + "至" + tr.End.Add(-time.Second).Format("01月02日")
	}
	return "近7天"
}

// FmtNum 千分位 + 合理小数位
func FmtNum(v float64) string {
	a := math.Abs(v)
	var s string
	switch {
	case a >= 1000:
		s = fmt.Sprintf("%.0f", v)
	case a >= 100:
		s = fmt.Sprintf("%.1f", v)
	case a >= 1:
		s = fmt.Sprintf("%.2f", v)
	default:
		s = fmt.Sprintf("%.3f", v)
	}
	if a >= 1000 { // 千分位
		neg := strings.HasPrefix(s, "-")
		s = strings.TrimPrefix(s, "-")
		var b strings.Builder
		for i, r := range s {
			if i > 0 && (len(s)-i)%3 == 0 {
				b.WriteByte(',')
			}
			b.WriteRune(r)
		}
		s = b.String()
		if neg {
			s = "-" + s
		}
	} else if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func num(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// Narrate 根据结果生成结论（可替换为大模型生成，带证据引用）
func Narrate(r *dsl.Result) string { return limitNote(narrate(r), r, Limits) }

// Limits 指标排放限值（code→限值），由 handler 启动时从语义层加载
var Limits = map[string]float64{}

func narrate(r *dsl.Result) string {
	if r == nil || len(r.Rows) == 0 {
		return "该时间范围内没有数据。"
	}
	q := r.Query
	key := q.Metrics[0]
	for _, c := range r.Columns {
		if c.Key == "kwh_t" { // 派生指标优先作为结论口径
			key = c.Key
		}
	}
	var col dsl.Column
	for _, c := range r.Columns {
		if c.Key == key {
			col = c
		}
	}
	when := RangeLabel(q.TimeRange)
	aggWord := map[string]string{"avg": "平均", "max": "最大", "min": "最小", "sum": "累计"}[q.Agg]
	u := func(v float64) string { return FmtNum(v) + " " + col.Unit }

	type kv struct {
		dim string
		v   float64
	}
	var list []kv
	var sum float64
	for _, row := range r.Rows {
		if v, ok := num(row[key]); ok {
			list = append(list, kv{fmt.Sprint(row["dim"]), v})
			sum += v
		}
	}
	if len(list) == 0 {
		return when + "没有" + col.Name + "数据。"
	}
	avg := sum / float64(len(list))

	switch q.GroupBy {
	case "none":
		s := fmt.Sprintf("%s%s%s为 %s", when, aggWord, col.Name, u(list[0].v))
		var extra []string
		for _, c := range r.Columns {
			if c.Key == "dim" || c.Key == key {
				continue
			}
			if v, ok := num(r.Rows[0][c.Key]); ok {
				extra = append(extra, fmt.Sprintf("%s %s %s", c.Name, FmtNum(v), c.Unit))
			}
		}
		if len(extra) > 0 {
			s += "（" + strings.Join(extra, "，") + "）"
		}
		return s + "。"
	case "plant":
		sorted := append([]kv(nil), list...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].v > sorted[j].v })
		asc := q.Order != nil && !q.Order.Desc && q.Order.By == key
		top, bot := sorted[0], sorted[len(sorted)-1]
		hi, lo := "最高", "最低"
		if col.Unit == "kg" || col.Unit == "t" || col.Unit == "kWh" || col.Unit == "m³" {
			hi, lo = "最多", "最少"
		}
		if len(sorted) == 1 {
			return fmt.Sprintf("%s%s%s为 %s。", when, top.dim, col.Name, u(top.v))
		}
		var s string
		if asc {
			s = fmt.Sprintf("%s%s%s的是%s（%s），%s的是%s（%s）", when, col.Name, lo, bot.dim, u(bot.v), hi, top.dim, u(top.v))
		} else {
			s = fmt.Sprintf("%s%s%s的是%s（%s），%s的是%s（%s）", when, col.Name, hi, top.dim, u(top.v), lo, bot.dim, u(bot.v))
		}
		if bot.v > 0 && top.v/bot.v >= 1.5 {
			s += fmt.Sprintf("，两者相差 %.1f 倍", top.v/bot.v)
		}
		amount := (col.Unit == "kg" || col.Unit == "t" || col.Unit == "kWh" || col.Unit == "m³") && q.Agg == ""
		if amount {
			s += fmt.Sprintf("；%d 座厂站合计 %s", len(sorted), u(sum))
		} else {
			s += fmt.Sprintf("；%d 座厂站平均 %s", len(sorted), u(avg))
		}
		if len(sorted) >= 3 {
			s += fmt.Sprintf("，排名前三：%s、%s、%s", sorted[0].dim, sorted[1].dim, sorted[2].dim)
		}
		return s + "。"
	case "time":
		maxI, minI := 0, 0
		for i, e := range list {
			if e.v > list[maxI].v {
				maxI = i
			}
			if e.v < list[minI].v {
				minI = i
			}
		}
		first, last := list[0], list[len(list)-1]
		trend := "基本平稳"
		if first.v != 0 {
			ch := (last.v - first.v) / math.Abs(first.v) * 100
			switch {
			case ch > 5:
				trend = fmt.Sprintf("总体上升 %.1f%%", ch)
			case ch < -5:
				trend = fmt.Sprintf("总体下降 %.1f%%", -ch)
			default:
				trend = fmt.Sprintf("基本平稳（变化 %+.1f%%）", ch)
			}
		}
		who := ""
		s := fmt.Sprintf("%s%s%s%s，均值 %s；峰值出现在 %s（%s），低谷在 %s（%s）",
			when, who, col.Name, trend, u(avg), list[maxI].dim, u(list[maxI].v), list[minI].dim, u(list[minI].v))
		return s + "。"
	}
	return fmt.Sprintf("%s共 %d 条记录。", col.Name, len(r.Rows))
}

func isConcentrationLimitMetric(code, unit string) bool {
	switch unit {
	case "%", "kWh/m³", "‰", "m", "cm", "mm", "kWh", "m³", "万m³", "kg", "t", "次", "分", "无量纲", "个/L":
		return false
	case "mg/L":
		return true
	}
	return code == "cod_out" || code == "nh3_out" || code == "tn_out" || code == "tp_out" ||
		code == "ss_out" || code == "bod_out" || code == "cod_in" || code == "nh3_in" ||
		code == "tn_in" || code == "tp_in" || code == "bod_in" || code == "do_avg" || code == "mlss"
}

func formatLimitWithUnit(lim float64, unit string) string {
	v := FmtNum(lim)
	switch unit {
	case "", "无量纲":
		return v
	case "%", "‰":
		return v + unit
	default:
		return v + " " + unit
	}
}

// limitNote 若指标有标准限值，在结论后补充达标判断
func limitNote(answer string, r *dsl.Result, limits map[string]float64) string {
	if r == nil || len(r.Rows) == 0 || r.Query.Agg == "sum" {
		return answer
	}
	colUnit := map[string]string{}
	for _, c := range r.Columns {
		colUnit[c.Key] = c.Unit
	}
	for _, m := range r.Query.Metrics {
		lim := limits[m]
		if lim <= 0 {
			continue
		}
		var over []string
		mx := 0.0
		for _, row := range r.Rows {
			if v, ok := num(row[m]); ok {
				mx = math.Max(mx, v)
				if v > lim {
					over = append(over, fmt.Sprint(row["dim"]))
				}
			}
		}
		unit := colUnit[m]
		if isConcentrationLimitMetric(m, unit) {
			if len(over) == 0 {
				answer += fmt.Sprintf("对照排放限值 %s mg/L，均达标（最大值为限值的 %.0f%%）。", FmtNum(lim), mx/lim*100)
			} else {
				answer += fmt.Sprintf("对照排放限值 %s mg/L，%d 项超限：%s。", FmtNum(lim), len(over), strings.Join(over, "、"))
			}
		} else {
			limStr := formatLimitWithUnit(lim, unit)
			if len(over) == 0 {
				answer += fmt.Sprintf("对照标准限值 %s，均达标（最大值为限值的 %.0f%%）。", limStr, mx/lim*100)
			} else {
				answer += fmt.Sprintf("对照标准限值 %s，%d 项超限：%s。", limStr, len(over), strings.Join(over, "、"))
			}
		}
		break
	}
	return answer
}

// IsCarbonQuestion 判断自然语言问题是否涉及双碳排放核算、碳中和或绿电抵扣。
func IsCarbonQuestion(question string) bool {
	s := strings.ReplaceAll(strings.TrimSpace(question), " ", "")
	return containsAny(s, "双碳", "碳排放", "碳中和", "绿电抵扣", "碳盘查", "碳强度", "绿电")
}

// IncompleteDayNotice 生成昨日或指定单日小时采样不完整时的统一提示语。
func IncompleteDayNotice(hours int) string {
	if hours < 0 {
		hours = 0
	}
	if hours > 24 {
		hours = 24
	}
	return fmt.Sprintf("【数据完整性提示：该日期仅采集到 %d/24 小时数据，合计数为已采集时段累计，非完整日总量】", hours)
}
