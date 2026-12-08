package ai

import (
	"math"
	"sort"
	"strings"
	"time"
)

// ===== 预测：季节性朴素法（同时段历史均值 × 工况系数）+ 回测 =====
// 演示版轻量预测，接口结构与后续 LSTM/TCN 模型一致，替换算法不影响前端。

type TSPoint struct {
	T time.Time
	V float64
}

type FPoint struct {
	T    time.Time `json:"t"`
	Yhat float64   `json:"yhat"`
	Lo   float64   `json:"lo"`
	Hi   float64   `json:"hi"`
}

type BPoint struct {
	T      time.Time `json:"t"`
	Actual float64   `json:"actual"`
	Pred   float64   `json:"pred"`
}

type Forecast struct {
	Method   string    `json:"method"`
	Window   int       `json:"window"` // 同期取样天数
	Coef     float64   `json:"coef"`   // 工况系数
	MAPE     float64   `json:"mape"`
	Accuracy float64   `json:"accuracy"`
	Points   []FPoint  `json:"points"`
	Backtest []BPoint  `json:"backtest"`
	Last     time.Time `json:"last"`
}

// seasonalAt 用 t 之前 window 天同一时刻的均值预测 t（缺失的天跳过）
func seasonalAt(idx map[int64]float64, t time.Time, window int) (float64, bool) {
	sum, n := 0.0, 0
	for k := 1; k <= window; k++ {
		if v, ok := idx[t.Add(-time.Duration(k)*24*time.Hour).Unix()]; ok {
			sum += v
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// SeasonalForecast hist 为按小时的历史序列；horizon 预测小时数；window 同期取样天数；backtestH 回测小时数
func SeasonalForecast(hist []TSPoint, horizon, window, backtestH int) Forecast {
	f := Forecast{Method: "季节性朴素法（同时段均值×工况系数）", Window: window, Coef: 1}
	if len(hist) == 0 {
		return f
	}
	sort.Slice(hist, func(i, j int) bool { return hist[i].T.Before(hist[j].T) })
	idx := map[int64]float64{}
	for _, p := range hist {
		idx[p.T.Truncate(time.Hour).Unix()] = p.V
	}
	last := hist[len(hist)-1].T.Truncate(time.Hour)
	f.Last = last

	// 回测：最近 backtestH 小时，用各自之前 window 天同期均值预测
	var ape []float64
	var resid []float64
	var act24, pred24 float64
	for i := backtestH - 1; i >= 0; i-- {
		t := last.Add(-time.Duration(i) * time.Hour)
		a, ok := idx[t.Unix()]
		if !ok {
			continue
		}
		p, ok := seasonalAt(idx, t, window)
		if !ok {
			continue
		}
		f.Backtest = append(f.Backtest, BPoint{T: t, Actual: round3(a), Pred: round3(p)})
		if a != 0 {
			ape = append(ape, math.Abs(a-p)/math.Abs(a))
		}
		resid = append(resid, a-p)
		if i < 24 {
			act24 += a
			pred24 += p
		}
	}
	if len(ape) > 0 {
		s := 0.0
		for _, x := range ape {
			s += x
		}
		f.MAPE = round3(s / float64(len(ape)))
		f.Accuracy = round3(math.Max(0, 1-f.MAPE))
	}
	// 工况系数：最近 24h 实际 / 同期预测，限制在 0.85~1.15，反映近期负荷偏移（接入天气预报后叠加降雨系数）
	if pred24 > 0 {
		f.Coef = round3(math.Max(0.85, math.Min(1.15, act24/pred24)))
	}
	sd := 0.0
	if len(resid) > 1 {
		m := 0.0
		for _, r := range resid {
			m += r
		}
		m /= float64(len(resid))
		for _, r := range resid {
			sd += (r - m) * (r - m)
		}
		sd = math.Sqrt(sd / float64(len(resid)-1))
	}
	// 预测：未来 horizon 小时，逐步把预测值写回索引，支持超过 24h 的预测
	for h := 1; h <= horizon; h++ {
		t := last.Add(time.Duration(h) * time.Hour)
		p, ok := seasonalAt(idx, t, window)
		if !ok {
			continue
		}
		y := p * f.Coef
		w := 1.28 * sd * math.Sqrt(1+float64(h)/24) // 80% 区间，随预测步长放宽
		f.Points = append(f.Points, FPoint{T: t, Yhat: round3(y), Lo: round3(math.Max(0, y-w)), Hi: round3(y + w)})
		idx[t.Unix()] = y
	}
	return f
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// ===== 知识检索打分（RAG 二期接向量库前的关键词兜底）=====

var stopWords = []string{"怎么", "如何", "处理", "应该", "什么", "多少", "是否", "规程", "规范", "要求", "的", "了", "吗", "呢", "？", "?", "。", "，", "请问", "一下"}

// KnowledgeScore 中文二元组重叠打分：标题命中权重 3，正文命中权重 1，按查询长度归一
func KnowledgeScore(query, title, content string) float64 {
	q := query
	for _, w := range stopWords {
		q = strings.ReplaceAll(q, w, " ")
	}
	var grams []string
	for _, seg := range strings.Fields(q) {
		r := []rune(seg)
		if len(r) == 1 {
			continue
		}
		for i := 0; i+1 < len(r); i++ {
			grams = append(grams, string(r[i:i+2]))
		}
	}
	if len(grams) == 0 {
		return 0
	}
	score := 0.0
	up := strings.ToUpper
	for _, g := range grams {
		gu := up(g)
		if strings.Contains(up(title), gu) {
			score += 3
		}
		if strings.Contains(up(content), gu) {
			score += 1
		}
	}
	return round3(score / float64(len(grams)))
}
