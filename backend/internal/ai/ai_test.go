package ai

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"swplatform/internal/config"
	"swplatform/internal/dsl"
)

// testCatalog 与演示库语义层 / 厂站一致
func testCatalog() Catalog {
	ms := []MetricDesc{
		{"inflow", "处理水量", "m³", "进水量,处理量,水量"}, {"cod_in", "进水COD", "mg/L", "进水化学需氧量"},
		{"nh3_in", "进水氨氮", "mg/L", "进水NH3-N"}, {"tn_in", "进水总氮", "mg/L", "进水TN"}, {"tp_in", "进水总磷", "mg/L", "进水TP"},
		{"cod_out", "出水COD", "mg/L", "出水化学需氧量"}, {"nh3_out", "出水氨氮", "mg/L", "出水NH3-N"},
		{"tn_out", "出水总氮", "mg/L", "出水TN"}, {"tp_out", "出水总磷", "mg/L", "出水TP"}, {"do_avg", "生物池平均DO", "mg/L", "溶解氧,DO"},
		{"mlss", "MLSS", "mg/L", "污泥浓度"}, {"power", "用电量", "kWh", "电耗,耗电量"}, {"pac", "除磷剂投加量", "kg", "PAC,除磷药剂"},
		{"carbon", "碳源投加量", "kg", "乙酸钠,碳源"}, {"sludge", "污泥产量", "t", "泥量,泥饼"},
	}
	sort.Slice(ms, func(i, j int) bool { return len(ms[i].Name) > len(ms[j].Name) })
	ps := []PlantDesc{{1, "平江水质净化厂", "平江厂"}, {2, "阳澄水质净化厂", "阳澄厂"}, {3, "虎丘净水厂", "虎丘厂"}, {4, "金湖水质净化厂", "金湖厂"},
		{5, "东湖水质净化厂", "东湖厂"}, {6, "太湖湾净水厂", "太湖湾厂"}, {7, "运河南水质净化厂", "运河南厂"}, {8, "狮山净水厂", "狮山厂"}}
	return Catalog{Metrics: ms, Plants: ps}
}

// 2026-12-08 是周二
var testNow = time.Date(2026, 12, 8, 14, 0, 0, 0, time.Local)

type want struct {
	metrics     []string
	plants      []uint
	groupBy     string
	granularity string
	preset      string
	start, end  string // 自定义时间范围（preset 为空时）
	orderBy     string
	desc        bool
	agg         string
	chart       string
}

func TestRuleParseDemoQuestions(t *testing.T) {
	cases := map[string]want{
		"上周各厂处理水量排名":     {metrics: []string{"inflow"}, groupBy: "plant", start: "2026-11-30", end: "2026-12-07", orderBy: "inflow", desc: true, chart: "rank"},
		"金湖厂近7天出水总氮趋势":   {metrics: []string{"tn_out"}, plants: []uint{4}, groupBy: "time", granularity: "day", preset: "last_7d", chart: "line"},
		"本月吨水电耗最高的厂":     {metrics: []string{"power", "inflow"}, groupBy: "plant", preset: "this_month", chart: "rank"},
		"昨天各厂出水COD平均值":   {metrics: []string{"cod_out"}, groupBy: "plant", preset: "yesterday", agg: "avg", orderBy: "cod_out", desc: true, chart: "rank"},
		"近30天哪个厂PAC用量最多": {metrics: []string{"pac"}, groupBy: "plant", preset: "last_30d", orderBy: "pac", desc: true, chart: "rank"},
		"今天平江厂进水氨氮变化":    {metrics: []string{"nh3_in"}, plants: []uint{1}, groupBy: "time", granularity: "hour", preset: "today", chart: "line"},
		"东湖厂昨天出水氨氮":      {metrics: []string{"nh3_out"}, plants: []uint{5}, groupBy: "none", preset: "yesterday", chart: "kpi"},
		"近14天各厂药耗对比":     {metrics: []string{"pac", "carbon"}, groupBy: "plant", start: "2026-11-24", end: "", orderBy: "pac", desc: true, chart: "bar"},
		"本周狮山厂进水COD每天变化": {metrics: []string{"cod_in"}, plants: []uint{8}, groupBy: "time", granularity: "day", start: "2026-12-07", chart: "line"},
		"上个月出水总磷最低的厂":    {metrics: []string{"tp_out"}, groupBy: "plant", preset: "last_month", orderBy: "tp_out", desc: false, chart: "rank"},
	}
	cat := testCatalog()
	for qs, w := range cases {
		q, err := RuleParseAt(qs, cat, testNow)
		if err != nil {
			t.Errorf("%s: 解析失败 %v", qs, err)
			continue
		}
		if strings.Join(q.Metrics, ",") != strings.Join(w.metrics, ",") {
			t.Errorf("%s: metrics=%v want %v", qs, q.Metrics, w.metrics)
		}
		if len(q.PlantIDs) != len(w.plants) || (len(w.plants) > 0 && q.PlantIDs[0] != w.plants[0]) {
			t.Errorf("%s: plants=%v want %v", qs, q.PlantIDs, w.plants)
		}
		if q.GroupBy != w.groupBy || q.Chart != w.chart || q.Agg != w.agg {
			t.Errorf("%s: groupBy/chart/agg=%s/%s/%s want %s/%s/%s", qs, q.GroupBy, q.Chart, q.Agg, w.groupBy, w.chart, w.agg)
		}
		if w.granularity != "" && q.Granularity != w.granularity {
			t.Errorf("%s: granularity=%s want %s", qs, q.Granularity, w.granularity)
		}
		if w.preset != "" && q.TimeRange.Preset != w.preset {
			t.Errorf("%s: preset=%s want %s", qs, q.TimeRange.Preset, w.preset)
		}
		if w.start != "" {
			if q.TimeRange.Preset != "" || q.TimeRange.Start.Format("2006-01-02") != w.start {
				t.Errorf("%s: start=%v preset=%s want %s", qs, q.TimeRange.Start, q.TimeRange.Preset, w.start)
			}
			if w.end != "" && q.TimeRange.End.Format("2006-01-02") != w.end {
				t.Errorf("%s: end=%v want %s", qs, q.TimeRange.End, w.end)
			}
		}
		if w.orderBy == "" && q.Order != nil {
			t.Errorf("%s: 不应排序，得到 %+v", qs, q.Order)
		}
		if w.orderBy != "" && (q.Order == nil || q.Order.By != w.orderBy || q.Order.Desc != w.desc) {
			t.Errorf("%s: order=%+v want %s desc=%v", qs, q.Order, w.orderBy, w.desc)
		}
		// 解析结果必须能通过 DSL 校验
		allowed := map[string]dsl.MetricInfo{}
		for _, m := range cat.Metrics {
			allowed[m.Code] = dsl.MetricInfo{Code: m.Code, Name: m.Name}
		}
		if err := q.Validate(allowed, []uint{1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
			t.Errorf("%s: 校验失败 %v", qs, err)
		}
	}
}

func TestRuleParseUnknown(t *testing.T) {
	if _, err := RuleParseAt("今天天气怎么样", testCatalog(), testNow); err == nil {
		t.Fatal("无指标的问题应返回提示")
	}
}

func TestNarrate(t *testing.T) {
	// 吨水电耗最高的厂：按派生列 kwh_t 给出结论
	r := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"power", "inflow"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "this_month"}},
		Columns: []dsl.Column{{Key: "dim", Name: "厂站"}, {Key: "power", Name: "用电量", Unit: "kWh"}, {Key: "inflow", Name: "处理水量", Unit: "m³"}, {Key: "kwh_t", Name: "吨水电耗", Unit: "kWh/m³"}},
		Rows: []map[string]any{
			{"dim": "平江厂", "power": 1000.0, "inflow": 4000.0, "kwh_t": 0.25},
			{"dim": "金湖厂", "power": 3000.0, "inflow": 9000.0, "kwh_t": 0.333},
			{"dim": "虎丘厂", "power": 500.0, "inflow": 2500.0, "kwh_t": 0.2},
		},
	}
	s := Narrate(r)
	if !strings.Contains(s, "本月吨水电耗最高的是金湖厂") || !strings.Contains(s, "0.333") {
		t.Errorf("吨水电耗结论不正确: %s", s)
	}
	// 处理水量千分位
	r2 := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"inflow"}, GroupBy: "plant", Order: &dsl.Order{By: "inflow", Desc: true}, TimeRange: dsl.TimeRange{Preset: "last_7d"}},
		Columns: []dsl.Column{{Key: "dim"}, {Key: "inflow", Name: "处理水量", Unit: "m³"}},
		Rows:    []map[string]any{{"dim": "金湖厂", "inflow": 1324910.174}, {"dim": "虎丘厂", "inflow": 329449.19}},
	}
	if s := Narrate(r2); !strings.Contains(s, "1,324,910 m³") || !strings.Contains(s, "最多的是金湖厂") {
		t.Errorf("水量结论不正确: %s", s)
	}
	// 趋势 + 达标
	Limits = map[string]float64{"tn_out": 10}
	r3 := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"tn_out"}, GroupBy: "time", PlantIDs: []uint{4}, TimeRange: dsl.TimeRange{Preset: "last_7d"}},
		Columns: []dsl.Column{{Key: "dim"}, {Key: "tn_out", Name: "出水总氮", Unit: "mg/L"}},
		Rows:    []map[string]any{{"dim": "2026-12-01", "tn_out": 7.0}, {"dim": "2026-12-02", "tn_out": 7.6}, {"dim": "2026-12-03", "tn_out": 6.1}},
	}
	if s := Narrate(r3); !strings.Contains(s, "峰值出现在 2026-12-02") || !strings.Contains(s, "均达标") {
		t.Errorf("趋势结论不正确: %s", s)
	}
}

func TestLLMEnabledKeyPolicy(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{
			name: "无Key且未允许免Key时禁用",
			cfg:  config.Config{LLMBaseURL: "https://llm.example.com/v1", LLMModel: "qwen", LLMAPIKey: "", LLMAllowNoKey: false},
			want: false,
		},
		{
			name: "空白Key且未允许免Key时禁用",
			cfg:  config.Config{LLMBaseURL: "https://llm.example.com/v1", LLMModel: "qwen", LLMAPIKey: "   ", LLMAllowNoKey: false},
			want: false,
		},
		{
			name: "无Key但显式允许免Key时启用",
			cfg:  config.Config{LLMBaseURL: "http://127.0.0.1:11434/v1", LLMModel: "qwen", LLMAPIKey: "", LLMAllowNoKey: true},
			want: true,
		},
		{
			name: "有Key时启用",
			cfg:  config.Config{LLMBaseURL: "https://llm.example.com/v1", LLMModel: "qwen", LLMAPIKey: "sk-test-secret", LLMAllowNoKey: false},
			want: true,
		},
		{
			name: "缺少BaseURL或Model时禁用",
			cfg:  config.Config{LLMBaseURL: "https://llm.example.com/v1", LLMModel: "", LLMAPIKey: "sk-test-secret", LLMAllowNoKey: true},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := New(tc.cfg).LLMEnabled()
			if got != tc.want {
				t.Fatalf("LLMEnabled() = %v, 期望 %v", got, tc.want)
			}
		})
	}
}

func TestLLMFallbackLogSanitized(t *testing.T) {
	const secretKey = "sk-super-secret-value-987654"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(oldOut)

	eng := New(config.Config{
		LLMBaseURL: srv.URL + "/v1",
		LLMModel:   "test-model",
		LLMAPIKey:  secretKey,
	})

	// 1. 直接验证敏感信息脱敏函数
	raw := "Post \"" + srv.URL + "/v1/chat/completions\": Authorization: Bearer " + secretKey + " api_key=abc123"
	sanitized := eng.sanitizeLogReason(raw)
	for _, leak := range []string{secretKey, srv.URL, "abc123"} {
		if strings.Contains(sanitized, leak) {
			t.Fatalf("脱敏日志仍包含敏感信息 %q: %s", leak, sanitized)
		}
	}

	// 2. 验证 Parse 调用失败降级规则引擎时打印结构化脱敏日志
	_, mode, err := eng.Parse(context.Background(), "上周各厂处理水量排名", testCatalog())
	if err != nil {
		t.Fatalf("规则兜底解析应成功，实际错误: %v", err)
	}
	if mode != "rule" {
		t.Fatalf("失败后应降级为 rule 模式，实际: %s", mode)
	}
	out := buf.String()
	if !strings.Contains(out, "[ai] llm fallback op=parse") || !strings.Contains(out, "elapsed=") || !strings.Contains(out, "reason=") {
		t.Fatalf("未输出预期的结构化降级日志，实际: %s", out)
	}
	for _, leak := range []string{secretKey, srv.URL, "Bearer " + secretKey} {
		if strings.Contains(out, leak) {
			t.Fatalf("降级日志泄露敏感内容 %q: %s", leak, out)
		}
	}

	// 3. 验证直接调用 ChatJSON 失败也会输出脱敏降级日志
	buf.Reset()
	eng.logFallback("chat_json", time.Now(), errors.New("Authorization: Bearer "+secretKey+" url="+srv.URL+"/secret"))
	out = buf.String()
	if !strings.Contains(out, "[ai] llm fallback op=chat_json") {
		t.Fatalf("未输出 chat_json 降级日志，实际: %s", out)
	}
	if strings.Contains(out, secretKey) || strings.Contains(out, srv.URL) {
		t.Fatalf("chat_json 降级日志泄露敏感内容: %s", out)
	}
}
