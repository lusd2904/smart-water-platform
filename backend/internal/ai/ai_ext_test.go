package ai

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"swplatform/internal/config"
	"swplatform/internal/dsl"
)

// ---------- 页面生成规则 ----------

func TestRulePageSinglePlantQuality(t *testing.T) {
	sp, err := RulePage("做一个金湖厂出水水质监控页", testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if sp.Cols != 2 || sp.Rows != 2 || len(sp.Components) != 4 {
		t.Fatalf("应为 2×2 模板，得到 %d×%d / %d 个组件", sp.Cols, sp.Rows, len(sp.Components))
	}
	kpi := sp.Components[0]
	if kpi.Type != "kpi" || strings.Join(kpi.DSL.Metrics, ",") != "cod_out,nh3_out,tn_out,tp_out" {
		t.Fatalf("KPI 组件口径错误: %+v", kpi)
	}
	for _, c := range sp.Components {
		if len(c.DSL.PlantIDs) != 1 || c.DSL.PlantIDs[0] != 4 {
			t.Fatalf("组件 %s 未绑定金湖厂: %v", c.ID, c.DSL.PlantIDs)
		}
	}
	if sp.Components[2].Type != "line" || sp.Components[2].DSL.Granularity != "day" {
		t.Fatalf("单厂第三个组件应为日趋势: %+v", sp.Components[2])
	}
	if sp.Title != "金湖厂出水水质监控页" {
		t.Fatalf("标题: %s", sp.Title)
	}
	if err := NormalizePage(&sp); err != nil {
		t.Fatal(err)
	}
}

func TestRulePageMultiPlantEnergy(t *testing.T) {
	sp, err := RulePage("各厂能耗对比看板", testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	c3 := sp.Components[2]
	if c3.Type != "rank" || c3.DSL.GroupBy != "plant" || c3.DSL.Metrics[0] != "power" {
		t.Fatalf("多厂应为排名组件: %+v", c3)
	}
	if len(c3.DSL.PlantIDs) != 0 {
		t.Fatal("未指定厂站时应按当前视角全部厂站")
	}
	if strings.Join(sp.Components[1].DSL.Metrics, ",") != "power" {
		t.Fatalf("能耗趋势只画用电量: %v", sp.Components[1].DSL.Metrics)
	}
}

func TestRulePageExplicitMetricAndInflow(t *testing.T) {
	sp, _ := RulePage("平江厂出水总氮监控", testCatalog())
	if sp.Components[2].DSL.Metrics[0] != "tn_out" {
		t.Fatalf("显式指标应作为趋势口径: %v", sp.Components[2].DSL.Metrics)
	}
	sp2, _ := RulePage("东湖厂进水水质大屏", testCatalog())
	if sp2.Components[0].DSL.Metrics[0] != "cod_in" || sp2.Components[0].DSL.PlantIDs[0] != 5 {
		t.Fatalf("进水主题识别错误: %+v", sp2.Components[0].DSL)
	}
	sp3, _ := RulePage("狮山厂药耗", testCatalog())
	if sp3.Components[0].DSL.Metrics[0] != "pac" {
		t.Fatalf("药耗主题识别错误: %v", sp3.Components[0].DSL.Metrics)
	}
	if _, err := RulePage("  ", testCatalog()); err == nil {
		t.Fatal("空描述应报错")
	}
}

func TestNormalizePageDropsInvalid(t *testing.T) {
	sp := PageSpec{Cols: 9, Rows: 0, Components: []PageComp{
		{Type: "pie", DSL: dsl.Query{Metrics: []string{"inflow"}}},
		{Type: "kpi", X: 3, Y: 0, W: 1, H: 1, DSL: dsl.Query{Metrics: []string{"inflow"}}},
		{Type: "line", X: 0, Y: 0, DSL: dsl.Query{Metrics: []string{"inflow"}}},
	}}
	if err := NormalizePage(&sp); err != nil {
		t.Fatal(err)
	}
	if sp.Cols != 2 || sp.Rows != 2 || len(sp.Components) != 1 || sp.Components[0].DSL.Chart != "line" {
		t.Fatalf("规范化结果错误: %+v", sp)
	}
	empty := PageSpec{Components: []PageComp{{Type: "kpi"}}}
	if NormalizePage(&empty) == nil {
		t.Fatal("无有效组件应报错")
	}
}

func TestGenPageFallsBackToRule(t *testing.T) {
	e := New(config.Config{LLMDisplayName: "苏水智脑·水务大模型"})
	sp, mode, err := e.GenPage(context.Background(), "金湖厂出水水质", testCatalog())
	if err != nil || mode != "rule" || len(sp.Components) != 4 {
		t.Fatalf("未配置模型应走规则兜底: mode=%s err=%v", mode, err)
	}
	if e.LLMEnabled() {
		t.Fatal("未配置 SW_LLM_BASE_URL 时不应启用大模型")
	}
}

// ---------- 助手意图 ----------

func TestRouteIntent(t *testing.T) {
	cat := testCatalog()
	cases := []struct {
		msg, kind, kw, no string
		plant             uint
	}{
		{"金湖厂 2 号鼓风机状态", "device", "鼓风机", "2#", 4},
		{"平江厂3#进水泵怎么样", "device", "进水潜污泵", "3#", 1},
		{"东湖厂三号离心机健康度", "device", "离心机", "3#", 5},
		{"金湖厂有哪些未处理的预警", "alarm", "", "", 4},
		{"帮我给金湖厂2#鼓风机生成维修工单", "workorder_draft", "鼓风机", "2#", 4},
		{"我的待办工单有哪些", "workorder_list", "", "", 0},
		{"出水总氮超标怎么处理", "knowledge", "", "", 0},
		{"上周各厂处理水量排名", "ask", "", "", 0},
		{"本月吨水电耗最高的厂", "ask", "", "", 0},
		{"打开智能问数", "nav", "智能问数", "", 0},
		{"你能做什么", "help", "", "", 0},
	}
	for _, c := range cases {
		it := RouteIntent(c.msg, cat)
		if it.Kind != c.kind {
			t.Errorf("%s: kind=%s, want %s", c.msg, it.Kind, c.kind)
			continue
		}
		if c.kw != "" && it.Keyword != c.kw {
			t.Errorf("%s: keyword=%s, want %s", c.msg, it.Keyword, c.kw)
		}
		if it.No != c.no {
			t.Errorf("%s: no=%s, want %s", c.msg, it.No, c.no)
		}
		if c.plant > 0 && (len(it.PlantIDs) != 1 || it.PlantIDs[0] != c.plant) {
			t.Errorf("%s: plants=%v, want %d", c.msg, it.PlantIDs, c.plant)
		}
	}
	if it := RouteIntent("金湖厂鼓风机故障紧急报修", cat); it.Kind != "workorder_draft" || it.Priority != 1 || it.WoType != "维修" {
		t.Errorf("紧急报修: %+v", it)
	}
	if it := RouteIntent("给太湖湾厂开个巡检工单", cat); it.WoType != "巡检" || it.Priority != 2 {
		t.Errorf("巡检工单: %+v", it)
	}
	if it := RouteIntent("现在有哪些安全预警", cat); it.Category != "安全" || it.Status != "active" {
		t.Errorf("安全预警: %+v", it)
	}
}

// ---------- 数据权限识别 ----------

func TestOutOfScopeAndConfidence(t *testing.T) {
	cat := testCatalog()
	ids := MatchPlants("今天平江厂和金湖厂进水氨氮", cat)
	if len(ids) != 2 {
		t.Fatalf("应识别两座厂: %v", ids)
	}
	out := OutOfScope(ids, []uint{4}, cat)
	if len(out) != 1 || out[0] != "平江厂" {
		t.Fatalf("越权厂站识别错误: %v", out)
	}
	if sc := ScopeCatalog(cat, []uint{4, 5}); len(sc.Plants) != 2 {
		t.Fatalf("ScopeCatalog: %v", sc.Plants)
	}
	q1, _ := RuleParseAt("金湖厂近7天出水总氮趋势", cat, testNow)
	q2, _ := RuleParseAt("出水总氮", cat, testNow)
	c1, c2 := ParseConfidence("金湖厂近7天出水总氮趋势", q1, "rule"), ParseConfidence("出水总氮", q2, "rule")
	if !(c1 > c2) || c1 > 0.98 || c2 < 0.6 {
		t.Fatalf("置信度应随口径明确程度变化: %v vs %v", c1, c2)
	}
}

func TestFollowUpsAndAdvice(t *testing.T) {
	r := &dsl.Result{
		Query:   dsl.Query{Metrics: []string{"tn_out"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: "tn_out", Desc: true}},
		Columns: []dsl.Column{{Key: "dim", Name: "厂站"}, {Key: "tn_out", Name: "出水总氮", Unit: "mg/L"}},
		Rows:    []map[string]any{{"dim": "金湖厂", "tn_out": 8.6}, {"dim": "东湖厂", "tn_out": 6.1}},
	}
	fu := FollowUps(r.Query, r, nil)
	if len(fu) == 0 || !strings.HasPrefix(fu[0], "金湖厂近7天出水总氮趋势") {
		t.Fatalf("追问建议应下钻排名第一的厂: %v", fu)
	}
	adv := AskAdvice(r, map[string]float64{"tn_out": 10})
	if len(adv) < 2 || !strings.Contains(adv[0], "86%") {
		t.Fatalf("逼近限值应给出预警建议: %v", adv)
	}
	r.Rows[0]["tn_out"] = 11.0
	if adv := AskAdvice(r, map[string]float64{"tn_out": 10}); !strings.Contains(adv[0], "超过限值") || !strings.Contains(adv[0], "需人工确认") {
		t.Fatalf("超限建议: %v", adv)
	}
}

func TestExtractJSON(t *testing.T) {
	if got := ExtractJSON("好的：```json\n{\"a\":{\"b\":1}}\n```"); got != `{"a":{"b":1}}` {
		t.Fatalf("ExtractJSON: %s", got)
	}
}

// ---------- 预测 ----------

func TestSeasonalForecast(t *testing.T) {
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var hist []TSPoint
	for i := 0; i < 24*14; i++ {
		ts := start.Add(time.Duration(i) * time.Hour)
		v := 100 + 20*math.Sin(float64(ts.Hour())/24*2*math.Pi)
		hist = append(hist, TSPoint{ts, v})
	}
	f := SeasonalForecast(hist, 24, 7, 72)
	if len(f.Points) != 24 || len(f.Backtest) != 72 {
		t.Fatalf("预测/回测点数: %d / %d", len(f.Points), len(f.Backtest))
	}
	if f.MAPE > 0.001 || f.Accuracy < 0.999 || f.Coef != 1 {
		t.Fatalf("纯周期序列应完美预测: mape=%v acc=%v coef=%v", f.MAPE, f.Accuracy, f.Coef)
	}
	want := 100 + 20*math.Sin(float64(f.Points[0].T.Hour())/24*2*math.Pi)
	if math.Abs(f.Points[0].Yhat-want) > 0.01 {
		t.Fatalf("预测值 %v, want %v", f.Points[0].Yhat, want)
	}
	// 近期整体抬升 10% → 工况系数 > 1
	for i := len(hist) - 24; i < len(hist); i++ {
		hist[i].V *= 1.1
	}
	f2 := SeasonalForecast(hist, 24, 7, 72)
	if f2.Coef < 1.09 || f2.Coef > 1.11 || f2.MAPE <= 0 {
		t.Fatalf("工况系数应约 1.1: %v, mape %v", f2.Coef, f2.MAPE)
	}
	if f2.Points[0].Hi <= f2.Points[0].Lo {
		t.Fatal("预测区间应有宽度")
	}
	if f3 := SeasonalForecast(nil, 24, 7, 72); len(f3.Points) != 0 {
		t.Fatal("空序列不应有预测")
	}
}

func TestKnowledgeScore(t *testing.T) {
	a := KnowledgeScore("出水总氮超标怎么处理", "出水总氮超标应急处置预案", "碳源投加、内回流调整")
	b := KnowledgeScore("出水总氮超标怎么处理", "鼓风机维护保养规程", "轴承润滑、振动检测")
	if !(a > b) || b != 0 {
		t.Fatalf("相关文档应得分更高: %v vs %v", a, b)
	}
	if KnowledgeScore("怎么处理", "任意", "任意") != 0 {
		t.Fatal("纯停用词查询应为 0 分")
	}
}

// 模拟私有大模型（OpenAI 兼容接口）：问数返回 DSL → 走 llm；页面返回非法 JSON → 回落规则
func TestLLMPathAndFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		content := "抱歉，无法生成"
		if strings.Contains(body.Messages[0].Content, "指标查询解析器") {
			content = "```json\n{\"metrics\":[\"tn_out\"],\"plantIds\":[4],\"groupBy\":\"time\",\"granularity\":\"day\",\"timeRange\":{\"preset\":\"last_7d\"},\"chart\":\"line\"}\n```"
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
	}))
	defer srv.Close()
	e := New(config.Config{LLMBaseURL: srv.URL, LLMModel: "private-model", LLMAllowNoKey: true, LLMDisplayName: "苏水智脑·水务大模型"})
	q, mode, err := e.Parse(context.Background(), "金湖厂近7天出水总氮趋势", testCatalog())
	if err != nil || mode != "llm" || q.Metrics[0] != "tn_out" || q.PlantIDs[0] != 4 {
		t.Fatalf("应走大模型解析: mode=%s q=%+v err=%v", mode, q, err)
	}
	sp, mode, err := e.GenPage(context.Background(), "金湖厂出水水质", testCatalog())
	if err != nil || mode != "rule" || len(sp.Components) != 4 {
		t.Fatalf("模型输出非法时页面生成应回落规则: mode=%s err=%v", mode, err)
	}
	it, mode := e.Route(context.Background(), "金湖厂2号鼓风机状态", testCatalog())
	if mode != "rule" || it.Kind != "device" {
		t.Fatalf("意图识别应回落规则: %s %+v", mode, it)
	}
	if e.DisplayName() != "苏水智脑·水务大模型" {
		t.Fatal("对外名称只用 SW_LLM_DISPLAY_NAME")
	}
}
