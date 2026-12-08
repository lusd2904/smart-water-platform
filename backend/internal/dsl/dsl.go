// Package dsl 指标查询 DSL。
//
// 设计原则：大模型永远不直接写 SQL。AI 只输出下面这个结构化 JSON，
// 由 Go 侧 Validate 校验（指标必须在语义层登记、厂站必须在用户数据权限内、
// 时间范围与粒度受限），再由 ts.Store 翻译为 MySQL/TDengine 查询执行。
package dsl

import (
	"errors"
	"fmt"
	"time"
)

type TimeRange struct {
	Preset string    `json:"preset,omitempty"` // today|yesterday|last_24h|last_7d|last_30d|this_month|last_month
	Start  time.Time `json:"start,omitempty"`
	End    time.Time `json:"end,omitempty"`
}

type Order struct {
	By   string `json:"by"` // 指标 code
	Desc bool   `json:"desc"`
}

type Query struct {
	Metrics     []string  `json:"metrics"`
	Agg         string    `json:"agg,omitempty"`      // 覆盖默认聚合：sum|avg|max|min
	PlantIDs    []uint    `json:"plantIds,omitempty"` // 空 = 当前视角全部厂站
	GroupBy     string    `json:"groupBy"`            // none|plant|time
	Granularity string    `json:"granularity"`        // hour|day|month（groupBy=time 时）
	TimeRange   TimeRange `json:"timeRange"`
	Order       *Order    `json:"order,omitempty"`
	Limit       int       `json:"limit,omitempty"`
	Chart       string    `json:"chart,omitempty"` // line|bar|table|kpi|rank
	Title       string    `json:"title,omitempty"`
}

type MetricInfo struct{ Code, Name, Unit, Agg string }

var (
	validGroup = map[string]bool{"none": true, "plant": true, "time": true}
	validGran  = map[string]bool{"hour": true, "day": true, "month": true}
	validAgg   = map[string]bool{"": true, "sum": true, "avg": true, "max": true, "min": true}
	validChart = map[string]bool{"": true, "line": true, "bar": true, "table": true, "kpi": true, "rank": true}
)

// Validate 校验并补全默认值。allowed 为语义层指标，scope 为用户可见厂站。
func (q *Query) Validate(allowed map[string]MetricInfo, scope []uint) error {
	if len(q.Metrics) == 0 || len(q.Metrics) > 6 {
		return errors.New("指标数量需在 1-6 个之间")
	}
	for _, m := range q.Metrics {
		if _, ok := allowed[m]; !ok {
			return fmt.Errorf("未登记的指标: %s", m)
		}
	}
	if q.GroupBy == "" {
		q.GroupBy = "none"
	}
	if !validGroup[q.GroupBy] || !validAgg[q.Agg] || !validChart[q.Chart] {
		return errors.New("groupBy/agg/chart 取值非法")
	}
	if q.GroupBy == "time" {
		if q.Granularity == "" {
			q.Granularity = "day"
		}
		if !validGran[q.Granularity] {
			return errors.New("粒度非法")
		}
	}
	in := map[uint]bool{}
	for _, id := range scope {
		in[id] = true
	}
	if len(q.PlantIDs) == 0 {
		q.PlantIDs = scope
	}
	for _, id := range q.PlantIDs {
		if !in[id] {
			return fmt.Errorf("无权查询厂站 %d", id)
		}
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 500
	}
	s, e, err := q.TimeRange.Resolve(time.Now())
	if err != nil {
		return err
	}
	if e.Sub(s) > 400*24*time.Hour {
		return errors.New("时间范围不能超过 400 天")
	}
	q.TimeRange.Start, q.TimeRange.End = s, e
	return nil
}

func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func (r TimeRange) Resolve(now time.Time) (time.Time, time.Time, error) {
	switch r.Preset {
	case "today":
		return day(now), now, nil
	case "yesterday":
		return day(now).AddDate(0, 0, -1), day(now), nil
	case "last_24h":
		return now.Add(-24 * time.Hour), now, nil
	case "", "last_7d":
		if r.Preset == "" && !r.Start.IsZero() && r.End.After(r.Start) {
			return r.Start, r.End, nil
		}
		return day(now).AddDate(0, 0, -7), now, nil
	case "last_30d":
		return day(now).AddDate(0, 0, -30), now, nil
	case "this_month":
		y, m, _ := now.Date()
		return time.Date(y, m, 1, 0, 0, 0, 0, now.Location()), now, nil
	case "last_month":
		y, m, _ := now.Date()
		e := time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
		return e.AddDate(0, -1, 0), e, nil
	}
	return time.Time{}, time.Time{}, fmt.Errorf("未知时间预设: %s", r.Preset)
}

// Result 统一结果：维度列 + 指标列
type Result struct {
	Query   Query            `json:"query"`
	Columns []Column         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
}

type Column struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Unit string `json:"unit,omitempty"`
}
