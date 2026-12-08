package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"swplatform/internal/dsl"
)

// ===== 页面生成：一句话 → 页面配置 JSON（布局 + 组件，每个组件绑定一个指标 DSL）=====
// 大模型只输出页面 JSON，组件的数据口径仍是 DSL，由 Go 侧逐个校验（语义层 + 数据权限）后取数。

type PageComp struct {
	ID    string    `json:"id"`
	Type  string    `json:"type"` // kpi|line|bar|rank|table
	Title string    `json:"title"`
	X     int       `json:"x"` // 栅格列起点（0 起）
	Y     int       `json:"y"` // 栅格行起点
	W     int       `json:"w"`
	H     int       `json:"h"`
	DSL   dsl.Query `json:"dsl"`
}

type PageSpec struct {
	Title      string     `json:"title"`
	Desc       string     `json:"desc"`
	Cols       int        `json:"cols"`
	Rows       int        `json:"rows"`
	Components []PageComp `json:"components"`
}

var validComp = map[string]bool{"kpi": true, "line": true, "bar": true, "rank": true, "table": true}

type pageTopic struct {
	words   []string
	name    string
	metrics []string
	key     string // 主指标（趋势/排名口径）
}

// 关键词 → 主题模板（顺序即优先级）
var pageTopics = []pageTopic{
	{[]string{"出水", "水质", "达标", "排放", "合规"}, "出水水质", []string{"cod_out", "nh3_out", "tn_out", "tp_out"}, "tn_out"},
	{[]string{"进水", "来水", "冲击"}, "进水水质", []string{"cod_in", "nh3_in", "tn_in", "tp_in"}, "cod_in"},
	{[]string{"能耗", "电耗", "用电", "节能", "电量"}, "能耗", []string{"power", "inflow"}, "power"},
	{[]string{"药耗", "加药", "药剂", "碳源", "PAC", "除磷"}, "药耗", []string{"pac", "carbon"}, "pac"},
	{[]string{"污泥", "泥量"}, "污泥", []string{"sludge", "inflow"}, "sludge"},
	{[]string{"曝气", "溶解氧", "DO", "MLSS", "生化", "生物池"}, "生化运行", []string{"do_avg", "mlss"}, "do_avg"},
}

var defaultTopic = pageTopic{nil, "生产运行", []string{"inflow", "power", "cod_out", "tn_out"}, "inflow"}

func pageTopicOf(s string) pageTopic {
	for _, t := range pageTopics {
		if t.name == "出水水质" && strings.Contains(s, "进水") && (!strings.Contains(s, "出水") || strings.Index(s, "进水") < strings.Index(s, "出水")) {
			continue // “进水水质”归进水主题
		}
		if containsAny(s, t.words...) {
			return t
		}
	}
	return defaultTopic
}

// RulePage 规则兜底：识别厂名 + 主题关键词（+ 显式指标），套 2×2 模板
func RulePage(prompt string, cat Catalog) (PageSpec, error) {
	raw := strings.TrimSpace(prompt)
	s := strings.ReplaceAll(raw, " ", "")
	if s == "" {
		return PageSpec{}, errors.New("请描述要生成的页面，例如：做一个金湖厂出水水质监控页")
	}
	t := pageTopicOf(s)
	metrics := append([]string{}, t.metrics...)
	key := t.key
	// 显式提到的指标优先（如“总氮”“氨氮”），作为趋势/排名口径
	if q, err := RuleParse(s, cat); err == nil && len(q.Metrics) > 0 && !containsAny(s, "吨水电耗") {
		explicit := q.Metrics[0]
		for _, m := range metrics {
			if m == explicit {
				key = explicit
			}
		}
		if key != explicit && t.name == defaultTopic.name {
			metrics = q.Metrics
			key = explicit
		}
	}
	plants := MatchPlants(s, cat)
	multi := len(plants) != 1
	if containsAny(s, "对比", "各厂", "所有厂", "全部厂", "集团", "区域") {
		multi = true
	}
	who := "当前视角各厂"
	if len(plants) > 0 {
		var ns []string
		for _, p := range cat.Plants {
			for _, id := range plants {
				if id == p.ID {
					ns = append(ns, p.Short)
				}
			}
		}
		who = strings.Join(ns, "、")
	}
	keyName := metricName(cat, key)
	trendMetrics := metrics
	if t.name == "能耗" {
		trendMetrics = []string{"power"}
	}
	if t.name == "药耗" || t.name == "污泥" {
		trendMetrics = metrics[:1]
	}

	c1 := PageComp{ID: "c1", Type: "kpi", Title: "昨日" + t.name + "指标", X: 0, Y: 0, W: 1, H: 1,
		DSL: dsl.Query{Metrics: metrics, PlantIDs: plants, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "yesterday"}, Chart: "kpi"}}
	c2 := PageComp{ID: "c2", Type: "line", Title: "近24小时" + t.name + "趋势", X: 1, Y: 0, W: 1, H: 1,
		DSL: dsl.Query{Metrics: trendMetrics, PlantIDs: plants, GroupBy: "time", Granularity: "hour", TimeRange: dsl.TimeRange{Preset: "last_24h"}, Chart: "line"}}
	var c3, c4 PageComp
	if multi {
		c3 = PageComp{ID: "c3", Type: "rank", Title: "近7天各厂" + keyName + "排名", X: 0, Y: 1, W: 1, H: 1,
			DSL: dsl.Query{Metrics: []string{key}, PlantIDs: plants, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: key, Desc: true}, Chart: "rank"}}
		c4 = PageComp{ID: "c4", Type: "table", Title: "近7天各厂" + t.name + "明细", X: 1, Y: 1, W: 1, H: 1,
			DSL: dsl.Query{Metrics: metrics, PlantIDs: plants, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Chart: "table"}}
	} else {
		c3 = PageComp{ID: "c3", Type: "line", Title: "近30天" + keyName + "日趋势", X: 0, Y: 1, W: 1, H: 1,
			DSL: dsl.Query{Metrics: []string{key}, PlantIDs: plants, GroupBy: "time", Granularity: "day", TimeRange: dsl.TimeRange{Preset: "last_30d"}, Chart: "line"}}
		c4 = PageComp{ID: "c4", Type: "table", Title: "近7天" + t.name + "日报表", X: 1, Y: 1, W: 1, H: 1,
			DSL: dsl.Query{Metrics: metrics, PlantIDs: plants, GroupBy: "time", Granularity: "day", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Chart: "table"}}
	}
	title := strings.TrimRight(raw, "。.！!？?")
	for _, w := range []string{"帮我", "请", "做一个", "做个", "生成一个", "生成", "搭一个", "建一个", "创建一个"} {
		title = strings.TrimPrefix(title, w)
	}
	if title == "" {
		title = who + t.name + "监控"
	}
	return PageSpec{Title: title, Desc: fmt.Sprintf("%s · %s主题 · 2×2 模板（规则生成）", who, t.name), Cols: 2, Rows: 2,
		Components: []PageComp{c1, c2, c3, c4}}, nil
}

func metricName(cat Catalog, code string) string {
	for _, m := range cat.Metrics {
		if m.Code == code {
			return m.Name
		}
	}
	return code
}

const pagePrompt = `你是智慧水务平台的页面配置生成器。根据用户描述输出一个 JSON 对象（不要输出解释、代码或 SQL）：
{"title":"页面标题","desc":"一句话说明","cols":2,"rows":2,"components":[{"id":"c1","type":"kpi|line|bar|rank|table","title":"组件标题","x":0,"y":0,"w":1,"h":1,
"dsl":{"metrics":["指标code"],"agg":"可选 sum|avg|max|min","plantIds":[厂站id],"groupBy":"none|plant|time","granularity":"hour|day|month",
"timeRange":{"preset":"today|yesterday|last_24h|last_7d|last_30d|this_month|last_month"},"order":{"by":"指标code","desc":true},"chart":"同 type"}}]}
约束：cols≤4，rows≤3，组件 2～8 个且不重叠；指标只能从目录中选；kpi 用 groupBy=none，line 用 groupBy=time，rank/bar 用 groupBy=plant。`

// GenPage 生成页面配置：大模型优先，失败或未配置时规则兜底。返回 (配置, 方式 llm|rule, 错误)
func (e *Engine) GenPage(ctx context.Context, prompt string, cat Catalog) (PageSpec, string, error) {
	if e.LLMEnabled() {
		catJSON, _ := json.Marshal(cat)
		if txt, err := e.ChatJSON(ctx, pagePrompt+"\n目录："+string(catJSON), prompt); err == nil {
			var sp PageSpec
			if json.Unmarshal([]byte(txt), &sp) == nil && NormalizePage(&sp) == nil {
				return sp, "llm", nil
			}
		}
	}
	sp, err := RulePage(prompt, cat)
	return sp, "rule", err
}

// NormalizePage 结构校验（组件类型、栅格范围、数量）；DSL 的语义校验在 handler 中做
func NormalizePage(sp *PageSpec) error {
	if sp.Cols <= 0 || sp.Cols > 4 {
		sp.Cols = 2
	}
	if sp.Rows <= 0 || sp.Rows > 3 {
		sp.Rows = 2
	}
	var keep []PageComp
	for i, c := range sp.Components {
		if !validComp[c.Type] || len(c.DSL.Metrics) == 0 {
			continue
		}
		if c.W <= 0 {
			c.W = 1
		}
		if c.H <= 0 {
			c.H = 1
		}
		if c.X < 0 || c.Y < 0 || c.X+c.W > sp.Cols || c.Y+c.H > sp.Rows {
			continue
		}
		if c.ID == "" {
			c.ID = fmt.Sprintf("c%d", i+1)
		}
		if c.DSL.Chart == "" {
			c.DSL.Chart = c.Type
		}
		keep = append(keep, c)
	}
	if len(keep) == 0 {
		return errors.New("页面配置中没有有效组件")
	}
	if len(keep) > 8 {
		keep = keep[:8]
	}
	sp.Components = keep
	if sp.Title == "" {
		sp.Title = "AI 生成页面"
	}
	return nil
}
