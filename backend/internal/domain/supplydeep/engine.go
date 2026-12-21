package supplydeep

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"swplatform/internal/httputil"
)

func ptr(v float64) *float64 { return &v }
func EstimateResidual(initial, decay, age float64) float64 {
	return httputil.Round3(initial * math.Exp(-decay*age))
}
func ValidateDosing(v, min, max float64) error {
	if min < 0 || max <= min || v < min || v > max {
		return errors.New("建议值超出安全上下限，禁止审批下发")
	}
	return nil
}
func CalculateDMA(input, billed, night *float64) (*float64, *float64) {
	if input == nil || billed == nil {
		return nil, nil
	}
	return ptr(httputil.Round2(*input - *billed)), nil
}
func CanTransfer(a, b, c, d bool) bool { return a && b && c && d }
func decode(s string, v any) error {
	if json.Unmarshal([]byte(s), v) != nil {
		return errors.New("业务明细必须为有效的 JSON 数据")
	}
	return nil
}
func encode(v any) string { b, _ := json.Marshal(v); return string(b) }

// evaluate 由服务器重算所有派生结果，不接受客户端伪造结论。
func evaluate(row any) error {
	switch r := row.(type) {
	case *RawWater:
		var sources []Source
		if err := decode(r.Sources, &sources); err != nil {
			return err
		}
		if r.Demand <= 0 || len(sources) == 0 {
			return errors.New("需求量须为正数且至少提供一个水源")
		}
		remaining := r.Demand
		r.Allocated = 0
		r.Status = "正常"
		for i := range sources {
			s := &sources[i]
			s.Allocation = 0
			if s.Name == "" || s.Quota < 0 || s.Used < 0 || s.Chloride < 0 || s.Ammonia < 0 || s.Odor < 0 {
				return errors.New("水源名称、预测值和取水许可参数无效")
			}
			if s.Chloride > 250 || s.Ammonia > .5 || s.Odor > 3 {
				r.Status = "风险预警"
				continue
			}
			cap := math.Max(0, s.Quota-s.Used)
			s.Allocation = math.Min(remaining, cap)
			remaining -= s.Allocation
			r.Allocated += s.Allocation
		}
		r.Sources = encode(sources)
		r.Allocated = httputil.Round2(r.Allocated)
		if remaining > 1e-8 {
			r.Status = "超限拦截"
			if r.Allocate {
				return errors.New("安全水源或取水许可剩余额度不足，禁止自动分配")
			}
		}
	case *Residual:
		if r.Initial < 0 || r.Decay < 0 || r.Age < 0 {
			return errors.New("余氯、衰减系数与水龄不得为负")
		}
		actual := r.Initial * math.Exp(-r.Decay*r.Age)
		r.Residual = EstimateResidual(r.Initial, r.Decay, r.Age)
		r.Status = "达标"
		r.Task = ""
		if actual < .05 {
			r.Status = "低余氯预警"
			if r.Conclude {
				return errors.New("末梢余氯低于 0.05 mg/L，禁止达标结论")
			}
			if r.Dispatch {
				r.Task = "冲洗与补氯任务已派发"
			}
		}
	case *Burst:
		var edges []Link
		var users []Customer
		var roots, closed []string
		if decode(r.Topology, &edges) != nil || decode(r.Customers, &users) != nil || decode(r.Roots, &roots) != nil || decode(r.Closed, &closed) != nil || len(roots) == 0 || r.Broken == "" {
			return errors.New("须提供完整供水拓扑、水源节点、爆管节点和用户清单")
		}
		found := false
		cut := map[string]bool{}
		for _, v := range closed {
			cut[v] = true
		}
		for _, e := range edges {
			if e.To == r.Broken || e.From == r.Broken {
				found = true
				if e.Valve == "" {
					return errors.New("爆管相邻管段缺少可隔离阀门")
				}
				cut[e.Valve] = true
			}
		}
		if !found {
			return errors.New("爆管节点不在供水拓扑中")
		}
		reachable := func(block map[string]bool) map[string]bool {
			seen := map[string]bool{}
			queue := append([]string{}, roots...)
			for _, s := range roots {
				seen[s] = true
			}
			for len(queue) > 0 {
				n := queue[0]
				queue = queue[1:]
				for _, e := range edges {
					if e.From == n && !block[e.Valve] && !seen[e.To] {
						seen[e.To] = true
						queue = append(queue, e.To)
					}
				}
			}
			return seen
		}
		before, after := reachable(map[string]bool{}), reachable(cut)
		affected := []Customer{}
		for _, u := range users {
			if before[u.Node] && !after[u.Node] && (u.Kind == "医院" || u.Kind == "学校" || u.Kind == "高层") {
				affected = append(affected, u)
			}
		}
		valves := []string{}
		for _, e := range edges {
			if cut[e.Valve] && !strings.Contains(","+strings.Join(valves, ",")+",", ","+e.Valve+",") {
				valves = append(valves, e.Valve)
			}
		}
		for _, v := range closed {
			known := false
			for _, e := range edges {
				if e.Valve == v {
					known = true
				}
			}
			if !known {
				return errors.New("关闭阀门不在拓扑中")
			}
		}
		r.Valves = encode(valves)
		r.Critical = encode(affected)
		if r.Notified && !r.Reviewed {
			return errors.New("关阀方案未复核，禁止下发停水通知")
		}
	case *DMA:
		if r.Level < 1 || r.Level > 5 {
			return errors.New("DMA 层级必须为一至五级")
		}
		for _, v := range []*float64{r.Input, r.Billed, r.NightFlow, r.NightUse, r.Hours} {
			if v != nil && *v < 0 {
				return errors.New("漏损计量参数不得为负")
			}
		}
		if r.Input != nil && r.Billed != nil && *r.Billed > *r.Input {
			return errors.New("计费量不得超过进水量")
		}
		r.NRW, r.RBL = CalculateDMA(r.Input, r.Billed, r.NightUse)
		r.Task = ""
		if r.NightFlow != nil && r.NightUse != nil && r.Hours != nil && *r.Hours > 0 {
			if *r.NightUse > *r.NightFlow {
				return errors.New("合法夜间用水不得超过夜间进水")
			}
			r.RBL = ptr(httputil.Round2((*r.NightFlow - *r.NightUse) * *r.Hours))
		}
		if r.Dispatch {
			if r.RBL == nil {
				return errors.New("夜间流量、合法夜间用水或时长缺测，禁止派查漏单")
			}
			r.Task = "DMA 真实漏损查漏任务已派发"
		}
	case *Dosing:
		if r.Turbidity < 0 || r.Ammonia < 0 || r.HeadLoss < 0 {
			return errors.New("前馈监测参数不得为负")
		}
		switch r.Process {
		case "混凝加药":
			r.Minimum = 5
			r.Maximum = 50
			r.Suggested = httputil.Round2(10 + r.Turbidity*.15)
		case "加氯消毒":
			r.Minimum = .3
			r.Maximum = 4
			r.Suggested = httputil.Round3(.5 + r.Ammonia*7.6)
		case "滤池反冲洗":
			r.Minimum = 5
			r.Maximum = 15
			r.Suggested = httputil.Round2(5 + r.HeadLoss*4)
		default:
			return errors.New("请选择混凝加药、加氯消毒或滤池反冲洗")
		}
		if r.Approved {
			if e := ValidateDosing(r.Suggested, r.Minimum, r.Maximum); e != nil {
				return e
			}
		}
	case *Takeover:
		if r.Cost < 0 || r.Years < 0 || r.Life <= 0 || r.Fee < 0 || r.PropertyShare < 0 || r.PropertyShare > 1 {
			return errors.New("估值、使用年限或物业分摊比例无效")
		}
		r.Value = httputil.Round2(r.Cost * math.Max(0, 1-r.Years/r.Life))
		r.PropertyFee = httputil.Round2(r.Fee * r.PropertyShare)
		r.UtilityFee = httputil.Round2(r.Fee - r.PropertyFee)
		if r.Transferred && !CanTransfer(r.Drawing, r.Quality, r.Equipment, r.Agreement) {
			return errors.New("竣工图、水质报告、设备台账、运维协议未齐全，禁止移交")
		}
	}
	return nil
}
