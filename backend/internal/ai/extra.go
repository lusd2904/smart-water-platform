package ai

import (
	"fmt"
	"math"
	"strings"

	"swplatform/internal/dsl"
)

// MatchPlants 识别问题中提到的厂站（全称 / 简称 / 去“厂”的简称）
func MatchPlants(s string, cat Catalog) []uint {
	s = strings.ReplaceAll(s, " ", "")
	var ids []uint
	for _, p := range cat.Plants {
		short := strings.TrimSuffix(p.Short, "厂")
		if strings.Contains(s, p.Name) || (p.Short != "" && strings.Contains(s, p.Short)) || (len([]rune(short)) >= 2 && strings.Contains(s, short)) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// OutOfScope 返回问题中提到、但不在当前数据权限内的厂站名称
func OutOfScope(ids []uint, scope []uint, cat Catalog) []string {
	in := map[uint]bool{}
	for _, id := range scope {
		in[id] = true
	}
	name := map[uint]string{}
	for _, p := range cat.Plants {
		name[p.ID] = p.Short
	}
	var out []string
	for _, id := range ids {
		if !in[id] {
			out = append(out, name[id])
		}
	}
	return out
}

// ScopeCatalog 只保留权限内厂站
func ScopeCatalog(cat Catalog, scope []uint) Catalog {
	in := map[uint]bool{}
	for _, id := range scope {
		in[id] = true
	}
	out := Catalog{Metrics: cat.Metrics}
	for _, p := range cat.Plants {
		if in[p.ID] {
			out.Plants = append(out.Plants, p)
		}
	}
	return out
}

// ParseConfidence 解析置信度：问题中显式给出的要素越多（指标、时间、厂站/维度），口径越确定。
// 大模型解析以 0.92 为基准，规则解析以 0.9 为基准。
func ParseConfidence(question string, q dsl.Query, mode string) float64 {
	s := strings.ReplaceAll(question, " ", "")
	c := 0.9
	if mode == "llm" {
		c = 0.92
	}
	timeWords := []string{"今天", "今日", "昨天", "昨日", "前天", "本周", "这周", "上周", "本月", "上月", "上个月", "这个月", "近", "最近", "过去", "小时", "当天", "一周"}
	if !containsAny(s, timeWords...) {
		c -= 0.08 // 未说时间，按默认近7天
	}
	if len(q.Metrics) > 2 {
		c -= 0.04 // 多指标口径相对宽泛
	}
	if len(q.PlantIDs) == 0 && q.GroupBy == "none" {
		c -= 0.03 // 未指定厂站，按视角汇总
	}
	if q.Order == nil && q.GroupBy == "plant" && !containsAny(s, "对比", "各厂", "明细") {
		c -= 0.02
	}
	return math.Round(math.Max(0.6, math.Min(0.98, c))*100) / 100
}

// FollowUps 追问建议（多轮追问 / 下钻 / 换维度）
func FollowUps(q dsl.Query, r *dsl.Result, names map[uint]string) []string {
	if r == nil || len(r.Rows) == 0 || len(q.Metrics) == 0 {
		return nil
	}
	metricName := ""
	for _, c := range r.Columns {
		if c.Key == q.Metrics[0] {
			metricName = c.Name
		}
		if c.Key == "kwh_t" {
			metricName = "吨水电耗"
		}
	}
	if metricName == "" {
		return nil
	}
	when := RangeLabel(q.TimeRange)
	var out []string
	switch q.GroupBy {
	case "plant":
		// 下钻：排名第一的厂看趋势
		key := q.Metrics[0]
		for _, c := range r.Columns {
			if c.Key == "kwh_t" {
				key = "kwh_t"
			}
		}
		top, best := "", -math.MaxFloat64
		asc := q.Order != nil && !q.Order.Desc
		for _, row := range r.Rows {
			if v, ok := num(row[key]); ok {
				if asc {
					v = -v
				}
				if v > best {
					best, top = v, fmt.Sprint(row["dim"])
				}
			}
		}
		if top != "" {
			out = append(out, fmt.Sprintf("%s近7天%s趋势", top, metricName))
		}
		out = append(out, fmt.Sprintf("近30天各厂%s对比", metricName))
	case "time":
		out = append(out, fmt.Sprintf("%s各厂%s排名", when, metricName))
		if q.Granularity != "hour" {
			out = append(out, fmt.Sprintf("今天%s%s每小时变化", plantWord(q, names), metricName))
		}
	default:
		out = append(out, fmt.Sprintf("%s%s近7天趋势", plantWord(q, names), metricName))
		out = append(out, fmt.Sprintf("%s各厂%s排名", when, metricName))
	}
	return out
}

func plantWord(q dsl.Query, names map[uint]string) string {
	if len(q.PlantIDs) == 1 {
		return names[q.PlantIDs[0]]
	}
	return ""
}

// AskAdvice 问数结论后的建议动作：超限 / 逼近限值 → 研判或建单（仅草稿），否则沉淀为报表
func AskAdvice(r *dsl.Result, limits map[string]float64) []string {
	if r == nil || len(r.Rows) == 0 {
		return []string{"调整时间范围或厂站后重试"}
	}
	var adv []string
	for _, m := range r.Query.Metrics {
		lim := limits[m]
		if lim <= 0 {
			continue
		}
		mx, at := 0.0, ""
		for _, row := range r.Rows {
			if v, ok := num(row[m]); ok && v > mx {
				mx, at = v, fmt.Sprint(row["dim"])
			}
		}
		name := m
		for _, c := range r.Columns {
			if c.Key == m {
				name = c.Name
			}
		}
		switch {
		case mx > lim:
			adv = append(adv, fmt.Sprintf("%s %s 超过限值，建议到“智能体研判”分析原因，并生成处置工单草稿（需人工确认）", at, name))
		case mx >= lim*0.8:
			adv = append(adv, fmt.Sprintf("%s %s 达到限值的 %.0f%%，进入预警区间，建议关注碳源/曝气调控并查看预测优化", at, name, mx/lim*100))
		}
	}
	adv = append(adv, "如需每日/每周查看，可“保存为报表”，运行时按数据权限自动取数")
	return adv
}
