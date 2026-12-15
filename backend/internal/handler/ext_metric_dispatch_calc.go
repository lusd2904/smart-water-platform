// ext_metric_dispatch_calc.go T29-D4 调度指标口径。
//
// 只做纯计算和来源标记：缺测返回 value=null、source=missing，不用种子、哈希或理论扬程回填。
// source 为 seed / estimated，或 isDemo 的值，Assessable 为 false，不得进入达标率分母和考核等级。
// 物联网最新值只读 iot_point_latest；表不存在或查询失败时按缺测，不返回错误给上层。
package handler

import (
	"fmt"
	"math"
	"sort"
	"time"

	"gorm.io/gorm"
)

const (
	t29d4SourceMeasured  = "measured"
	t29d4SourceEstimated = "estimated"
	t29d4SourceSeed      = "seed"
	t29d4SourceMissing   = "missing"

	t29d4CodeInletHourly       = "inlet_hourly"
	t29d4CodeLoadRate          = "load_rate"
	t29d4CodeInterceptMultiple = "intercept_multiple"
	t29d4CodeInterceptRate     = "intercept_rate"
	t29d4CodePumpKWhPerKt      = "pump_kwh_per_kt"
	t29d4CodePressurePass      = "pressure_pass_rate"
	t29d4CodeQualityPass       = "quality_pass_rate"
	t29d4CodeLeakRwl           = "leak_rate_rwl"
	t29d4CodeLeakRbl           = "leak_rate_rbl"
	t29d4CodeOverflowCount     = "overflow_count"
	t29d4CodeOverflowVolume    = "overflow_volume"

	t29d4Grade1    = "一级"
	t29d4Grade2    = "二级"
	t29d4GradeFail = "未达标"

	// GB 5749-2022 出厂与管网末梢。接触时间不在本函数推断。
	t29d4ClFactoryMin = 0.30
	t29d4ClTapMin     = 0.05
	t29d4TurbMax      = 1.0
	t29d4PhMin        = 6.5
	t29d4PhMax        = 8.5

	t29d4IotFresh    = 15 * time.Minute
	t29d4OverflowGap = 15 * time.Minute
)

// t29d4Input 一次读数。Source 为空或不识别时视为缺测，不把裸数字当成实测。
type t29d4Input struct {
	Value  *float64
	Source string
	IsDemo bool
	AsOf   *time.Time
	Q      int
}

// t29d4Value 指标结果。Value 为空表示没有可公布的数。
type t29d4Value struct {
	Value      *float64   `json:"value"`
	Source     string     `json:"source"`
	IsDemo     bool       `json:"isDemo"`
	AsOf       *time.Time `json:"asOf"`
	Assessable bool       `json:"assessable"`
	Unit       string     `json:"unit,omitempty"`
	Code       string     `json:"code,omitempty"`
}

type t29d4RateDetail struct {
	t29d4Value
	Pass       int `json:"pass"`
	Assessable int `json:"assessable"`
	Excluded   int `json:"excluded"`
}

func t29d4CopyTime(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	c := *t
	return &c
}

func t29d4Later(a, b *time.Time) *time.Time {
	if b == nil || b.IsZero() {
		return a
	}
	if a == nil || b.After(*a) {
		return t29d4CopyTime(b)
	}
	return a
}

func t29d4Round(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t29d4Missing(asOf *time.Time) t29d4Value {
	return t29d4Value{Source: t29d4SourceMissing, AsOf: t29d4CopyTime(asOf)}
}

func t29d4MissingCoded(code, unit string, asOf *time.Time) t29d4Value {
	v := t29d4Missing(asOf)
	v.Code = code
	v.Unit = unit
	return v
}

func t29d4BadNumber(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
}

// t29d4Normalize 丢掉缺测、坏质量位和无法识别的来源。q 非 0 不算实测。
func t29d4Normalize(in t29d4Input) (t29d4Value, bool) {
	asOf := t29d4CopyTime(in.AsOf)
	if in.Value == nil || in.Q != 0 || t29d4BadNumber(*in.Value) {
		return t29d4Missing(asOf), false
	}
	src := in.Source
	isDemo := in.IsDemo
	switch src {
	case t29d4SourceMeasured, t29d4SourceEstimated, t29d4SourceSeed:
	default:
		return t29d4Missing(asOf), false
	}
	if isDemo && src == t29d4SourceMeasured {
		src = t29d4SourceSeed
	}
	if src == t29d4SourceSeed {
		isDemo = true
	}
	val := *in.Value
	return t29d4Value{
		Value:      &val,
		Source:     src,
		IsDemo:     isDemo,
		AsOf:       asOf,
		Assessable: src == t29d4SourceMeasured && !isDemo,
	}, true
}

// t29d4Finish 合成结果。任一输入缺测则整体缺测；种子或演示降为 seed，估算保留 estimated。
func t29d4Finish(v float64, unit, code string, parts ...t29d4Value) t29d4Value {
	if t29d4BadNumber(v) || len(parts) == 0 {
		return t29d4MissingCoded(code, unit, nil)
	}
	src := t29d4SourceMeasured
	isDemo := false
	var asOf *time.Time
	for _, p := range parts {
		asOf = t29d4Later(asOf, p.AsOf)
		if p.Value == nil || p.Source == t29d4SourceMissing || p.Source == "" {
			return t29d4MissingCoded(code, unit, asOf)
		}
		switch p.Source {
		case t29d4SourceMeasured, t29d4SourceEstimated, t29d4SourceSeed:
		default:
			return t29d4MissingCoded(code, unit, asOf)
		}
		if p.Source == t29d4SourceSeed || p.IsDemo {
			src = t29d4SourceSeed
			isDemo = true
		} else if p.Source == t29d4SourceEstimated && src != t29d4SourceSeed {
			src = t29d4SourceEstimated
		}
		if p.IsDemo {
			isDemo = true
		}
	}
	rounded := t29d4Round(v, 2)
	return t29d4Value{
		Value:      &rounded,
		Source:     src,
		IsDemo:     isDemo,
		AsOf:       asOf,
		Assessable: src == t29d4SourceMeasured && !isDemo,
		Unit:       unit,
		Code:       code,
	}
}

type t29d4FlowPoint struct {
	PlantID uint
	TS      time.Time
	Value   *float64
	Source  string
	IsDemo  bool
	Q       int
}

type t29d4HourlyPlant struct {
	PlantID uint
	Hour    time.Time
	Samples int
	Value   t29d4Value
}

func t29d4HourLoc(loc *time.Location) *time.Location {
	if loc != nil {
		return loc
	}
	l, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return l
}

// t29d4HourlyInflow 同一小时实测点取平均，单位 m³/h。plantIDs 为空时不计算。
// 有实测则不用估算或种子；都没有才按估算、种子的顺序标明来源。没有点就是缺测。
func t29d4HourlyInflow(points []t29d4FlowPoint, hour time.Time, plantIDs []uint, loc *time.Location) []t29d4HourlyPlant {
	if len(plantIDs) == 0 {
		return nil
	}
	loc = t29d4HourLoc(loc)
	h := hour.In(loc)
	start := time.Date(h.Year(), h.Month(), h.Day(), h.Hour(), 0, 0, 0, loc)
	end := start.Add(time.Hour)
	byPlant := map[uint][]t29d4Value{}
	for _, p := range points {
		ts := p.TS.In(loc)
		if ts.Before(start) || !ts.Before(end) {
			continue
		}
		v, ok := t29d4Normalize(t29d4Input{Value: p.Value, Source: p.Source, IsDemo: p.IsDemo, Q: p.Q, AsOf: &ts})
		if !ok || v.Value == nil || *v.Value < 0 {
			continue
		}
		byPlant[p.PlantID] = append(byPlant[p.PlantID], v)
	}
	out := make([]t29d4HourlyPlant, 0, len(plantIDs))
	for _, id := range plantIDs {
		row := t29d4HourlyPlant{PlantID: id, Hour: start, Value: t29d4MissingCoded(t29d4CodeInletHourly, "m³/h", &start)}
		chosen := t29d4PreferMeasured(byPlant[id])
		row.Samples = len(chosen)
		if len(chosen) > 0 {
			row.Value = t29d4Average(chosen, "m³/h", t29d4CodeInletHourly)
		}
		out = append(out, row)
	}
	return out
}

func t29d4PreferMeasured(vals []t29d4Value) []t29d4Value {
	var measured, estimated, seed []t29d4Value
	for _, v := range vals {
		if v.Value == nil {
			continue
		}
		switch v.Source {
		case t29d4SourceMeasured:
			if v.Assessable {
				measured = append(measured, v)
			}
		case t29d4SourceEstimated:
			estimated = append(estimated, v)
		case t29d4SourceSeed:
			seed = append(seed, v)
		}
	}
	if len(measured) > 0 {
		return measured
	}
	if len(estimated) > 0 {
		return estimated
	}
	return seed
}

func t29d4Average(vals []t29d4Value, unit, code string) t29d4Value {
	if len(vals) == 0 {
		return t29d4MissingCoded(code, unit, nil)
	}
	sum := 0.0
	for _, v := range vals {
		sum += *v.Value
	}
	return t29d4Finish(sum/float64(len(vals)), unit, code, vals...)
}

// t29d4SumHourly 只在每个请求厂都有数时加总。少一个厂就缺测，避免把缺测厂当成 0。
func t29d4SumHourly(rows []t29d4HourlyPlant) t29d4Value {
	if len(rows) == 0 {
		return t29d4MissingCoded(t29d4CodeInletHourly, "m³/h", nil)
	}
	parts := make([]t29d4Value, 0, len(rows))
	sum := 0.0
	for _, row := range rows {
		if row.Value.Value == nil || row.Value.Source == t29d4SourceMissing {
			return t29d4MissingCoded(t29d4CodeInletHourly, "m³/h", row.Value.AsOf)
		}
		sum += *row.Value.Value
		parts = append(parts, row.Value)
	}
	return t29d4Finish(sum, "m³/h", t29d4CodeInletHourly, parts...)
}

// t29d4LoadPct 负荷率 = 小时进水 / (设计规模万m³/d × 10⁴ / 24)。规模缺失或 ≤0 返回缺测，不返回 0。
func t29d4LoadPct(hourly t29d4Value, capWan t29d4Input) t29d4Value {
	cap, ok := t29d4Normalize(capWan)
	asOf := hourly.AsOf
	if ok {
		asOf = t29d4Later(asOf, cap.AsOf)
	}
	if hourly.Value == nil || hourly.Source == t29d4SourceMissing || !ok || cap.Value == nil || *cap.Value <= 0 {
		return t29d4MissingCoded(t29d4CodeLoadRate, "%", asOf)
	}
	capH := mdHourlyCap(*cap.Value)
	if capH <= 0 {
		return t29d4MissingCoded(t29d4CodeLoadRate, "%", asOf)
	}
	return t29d4Finish(*hourly.Value/capH*100, "%", t29d4CodeLoadRate, hourly, cap)
}

// t29d4InterceptMultiple GB 50014：n0 = (截流能力 − 旱流污水) / 旱流污水。旱流 ≤0 或缺测则为空。
func t29d4InterceptMultiple(capacity, dry t29d4Input) t29d4Value {
	cap, capOK := t29d4Normalize(capacity)
	dryV, dryOK := t29d4Normalize(dry)
	asOf := t29d4Later(nil, capacity.AsOf)
	asOf = t29d4Later(asOf, dry.AsOf)
	if !capOK || !dryOK || cap.Value == nil || dryV.Value == nil || *dryV.Value <= 0 || *cap.Value < 0 {
		return t29d4MissingCoded(t29d4CodeInterceptMultiple, "无量纲", asOf)
	}
	n0 := (*cap.Value - *dryV.Value) / *dryV.Value
	return t29d4Finish(n0, "无量纲", t29d4CodeInterceptMultiple, cap, dryV)
}

// t29d4InterceptRate 截流率 = 实际截流雨水量 / 雨天混流总量。
// 未给混流总量时，只用截流与溢流相加，不引入其他水量。截流大于混流视为口径不一致，返回缺测。
func t29d4InterceptRate(intercepted, wetMixed, overflow t29d4Input) t29d4Value {
	in, inOK := t29d4Normalize(intercepted)
	asOf := t29d4Later(nil, intercepted.AsOf)
	if !inOK || in.Value == nil || *in.Value < 0 {
		return t29d4MissingCoded(t29d4CodeInterceptRate, "%", asOf)
	}
	// 调用方给了混流总量（含 0）就只用它。0 或截流大于混流都是缺测，不再改用溢流相加。
	if mixed, ok := t29d4Normalize(wetMixed); ok && mixed.Value != nil {
		asOf = t29d4Later(asOf, mixed.AsOf)
		if *mixed.Value <= 0 || *in.Value > *mixed.Value {
			return t29d4MissingCoded(t29d4CodeInterceptRate, "%", asOf)
		}
		return t29d4Finish(*in.Value / *mixed.Value * 100, "%", t29d4CodeInterceptRate, in, mixed)
	}
	over, overOK := t29d4Normalize(overflow)
	if !overOK || over.Value == nil || *over.Value < 0 {
		return t29d4MissingCoded(t29d4CodeInterceptRate, "%", asOf)
	}
	total := *in.Value + *over.Value
	if total <= 0 {
		return t29d4MissingCoded(t29d4CodeInterceptRate, "%", t29d4Later(asOf, over.AsOf))
	}
	return t29d4Finish(*in.Value/total*100, "%", t29d4CodeInterceptRate, in, over)
}

// t29d4PumpKWhPerKt 电表电量 / 提升水量（千吨）。1 m³ 按 1 t。不用 2.725×H/η。
func t29d4PumpKWhPerKt(energyKWh, volumeM3 t29d4Input) t29d4Value {
	energy, eOK := t29d4Normalize(energyKWh)
	vol, vOK := t29d4Normalize(volumeM3)
	asOf := t29d4Later(energyKWh.AsOf, volumeM3.AsOf)
	if !eOK || !vOK || energy.Value == nil || vol.Value == nil || *energy.Value < 0 || *vol.Value <= 0 {
		return t29d4MissingCoded(t29d4CodePumpKWhPerKt, "kWh/千吨", asOf)
	}
	return t29d4Finish(*energy.Value*1000 / *vol.Value, "kWh/千吨", t29d4CodePumpKWhPerKt, energy, vol)
}

type t29d4Cjj92Input struct {
	Supply     t29d4Input
	Registered t29d4Input
	Sales      t29d4Input
	FreeAuth   t29d4Input
	CorrMeter  t29d4Input
	CorrLen    t29d4Input
	CorrPress  t29d4Input
	CorrFrost  t29d4Input
}

type t29d4Cjj92Result struct {
	Supply     t29d4Value
	Registered t29d4Value
	NrwPct     t29d4Value
	RwlPct     t29d4Value
	CorrPct    t29d4Value
	RblPct     t29d4Value
	Grade      string
}

// t29d4Cjj92 CJJ 92：RWL=(供水−注册用水)/供水，RBL=RWL−四项修正。产销差单独给出，不代替漏损率。
// 修正项缺一项则 RBL 缺测，不用 0 回填。注册用水大于供水时不夹成 0，整项缺测。等级只在 RBL 可考核时给出。
func t29d4Cjj92(in t29d4Cjj92Input) t29d4Cjj92Result {
	out := t29d4Cjj92Result{
		Supply:     t29d4MissingCoded("", "m³", in.Supply.AsOf),
		Registered: t29d4MissingCoded("", "m³", nil),
		NrwPct:     t29d4MissingCoded("", "%", nil),
		RwlPct:     t29d4MissingCoded(t29d4CodeLeakRwl, "%", nil),
		CorrPct:    t29d4MissingCoded("", "%", nil),
		RblPct:     t29d4MissingCoded(t29d4CodeLeakRbl, "%", nil),
	}
	sup, supOK := t29d4Normalize(in.Supply)
	if !supOK || sup.Value == nil || *sup.Value <= 0 {
		return out
	}
	sup.Unit = "m³"
	out.Supply = sup

	reg, regOK := t29d4Positive(in.Registered, "m³")
	if !regOK {
		sales, sOK := t29d4Positive(in.Sales, "m³")
		free, fOK := t29d4Positive(in.FreeAuth, "m³")
		if sOK && fOK {
			reg = t29d4Finish(*sales.Value+*free.Value, "m³", "", sales, free)
			regOK = reg.Value != nil
		}
	}
	if regOK {
		out.Registered = reg
		if *reg.Value <= *sup.Value {
			out.RwlPct = t29d4Finish((*sup.Value-*reg.Value) / *sup.Value * 100, "%", t29d4CodeLeakRwl, sup, reg)
		}
	}
	if sales, ok := t29d4Positive(in.Sales, "m³"); ok && *sales.Value <= *sup.Value {
		out.NrwPct = t29d4Finish((*sup.Value-*sales.Value) / *sup.Value * 100, "%", "", sup, sales)
	}
	meter, mOK := t29d4NonNeg(in.CorrMeter)
	length, lOK := t29d4NonNeg(in.CorrLen)
	press, pOK := t29d4NonNeg(in.CorrPress)
	frost, fOK := t29d4NonNeg(in.CorrFrost)
	if out.RwlPct.Value == nil || !mOK || !lOK || !pOK || !fOK {
		return out
	}
	corrRaw := *meter.Value + *length.Value + *press.Value + *frost.Value
	out.CorrPct = t29d4Finish(corrRaw, "%", "", meter, length, press, frost)
	if out.CorrPct.Value == nil || out.RwlPct.Value == nil {
		return out
	}
	out.RblPct = t29d4Finish(math.Max(0, *out.RwlPct.Value-*out.CorrPct.Value), "%", t29d4CodeLeakRbl, out.RwlPct, out.CorrPct)
	if out.RblPct.Assessable && out.RblPct.Value != nil {
		switch {
		case *out.RblPct.Value <= 10:
			out.Grade = t29d4Grade1
		case *out.RblPct.Value <= 12:
			out.Grade = t29d4Grade2
		default:
			out.Grade = t29d4GradeFail
		}
	}
	return out
}

func t29d4Positive(in t29d4Input, unit string) (t29d4Value, bool) {
	v, ok := t29d4Normalize(in)
	if !ok || v.Value == nil || *v.Value < 0 {
		return t29d4Missing(in.AsOf), false
	}
	v.Unit = unit
	return v, true
}

func t29d4NonNeg(in t29d4Input) (t29d4Value, bool) {
	v, ok := t29d4Normalize(in)
	if !ok || v.Value == nil || *v.Value < 0 {
		return t29d4Missing(in.AsOf), false
	}
	return v, true
}

type t29d4OverflowSample struct {
	PointID   uint
	TS        time.Time
	FlowM3h   *float64
	Source    string
	IsDemo    bool
	Q         int
	Predicted bool
}

type t29d4OverflowEvent struct {
	PointID    uint       `json:"pointId"`
	Start      time.Time  `json:"start"`
	End        time.Time  `json:"end"`
	VolumeM3   *float64   `json:"volumeM3"`
	Source     string     `json:"source"`
	IsDemo     bool       `json:"isDemo"`
	Assessable bool       `json:"assessable"`
	Predicted  bool       `json:"predicted"`
	AsOf       *time.Time `json:"asOf"`
}

type t29d4OverflowSummary struct {
	Count           t29d4Value           `json:"count"`
	VolumeM3        t29d4Value           `json:"volumeM3"`
	Events          []t29d4OverflowEvent `json:"events"`
	Excluded        []t29d4OverflowEvent `json:"excluded"`
	PredictedCount  t29d4Value           `json:"predictedCount"`
	PredictedVolume t29d4Value           `json:"predictedVolume"`
	PredictedEvents []t29d4OverflowEvent `json:"predictedEvents"`
}

// t29d4OverflowSummaryOf 连续溢流（流量 >0 且间隔不大于 maxGap）计一次。
// 体积只对相邻实测流量做梯形积分；断点、单点或坏质量不补流量。预演事件单独成组，不计入实测次数和体积。
func t29d4OverflowSummaryOf(samples []t29d4OverflowSample, maxGap time.Duration) t29d4OverflowSummary {
	if maxGap <= 0 {
		maxGap = t29d4OverflowGap
	}
	out := t29d4OverflowSummary{
		Count:           t29d4MissingCoded(t29d4CodeOverflowCount, "次", nil),
		VolumeM3:        t29d4MissingCoded(t29d4CodeOverflowVolume, "m³", nil),
		PredictedCount:  t29d4MissingCoded(t29d4CodeOverflowCount, "次", nil),
		PredictedVolume: t29d4MissingCoded(t29d4CodeOverflowVolume, "m³", nil),
	}
	var actual, predicted []t29d4OverflowSample
	for _, s := range samples {
		if s.Predicted {
			predicted = append(predicted, s)
		} else {
			actual = append(actual, s)
		}
	}
	out.Events, out.Excluded, out.Count, out.VolumeM3 = t29d4OverflowSide(actual, maxGap, false)
	predEvents, predExcluded, predCount, predVol := t29d4OverflowSide(predicted, maxGap, true)
	out.PredictedEvents = append(predEvents, predExcluded...)
	out.PredictedCount = t29d4MarkPredicted(predCount)
	out.PredictedVolume = t29d4MarkPredicted(predVol)
	for i := range out.PredictedEvents {
		out.PredictedEvents[i].Predicted = true
		out.PredictedEvents[i].Assessable = false
		if out.PredictedEvents[i].Source == t29d4SourceMeasured {
			out.PredictedEvents[i].Source = t29d4SourceEstimated
		}
	}
	return out
}

func t29d4MarkPredicted(v t29d4Value) t29d4Value {
	v.Assessable = false
	if v.Source == t29d4SourceMeasured {
		v.Source = t29d4SourceEstimated
	}
	if v.Source == t29d4SourceSeed {
		v.IsDemo = true
	}
	return v
}

func t29d4OverflowSide(samples []t29d4OverflowSample, maxGap time.Duration, predicted bool) (events, excluded []t29d4OverflowEvent, count, volume t29d4Value) {
	count = t29d4MissingCoded(t29d4CodeOverflowCount, "次", nil)
	volume = t29d4MissingCoded(t29d4CodeOverflowVolume, "m³", nil)
	byPoint := map[uint][]t29d4OverflowSample{}
	var order []uint
	sawMeasured := false
	for _, s := range samples {
		if _, ok := byPoint[s.PointID]; !ok {
			order = append(order, s.PointID)
		}
		byPoint[s.PointID] = append(byPoint[s.PointID], s)
		v, ok := t29d4Normalize(t29d4Input{Value: s.FlowM3h, Source: s.Source, IsDemo: s.IsDemo, Q: s.Q, AsOf: &s.TS})
		if ok && v.Assessable {
			sawMeasured = true
		}
	}
	var measuredEvents []t29d4OverflowEvent
	var allEvents []t29d4OverflowEvent
	for _, id := range order {
		evs := t29d4OverflowPoint(id, byPoint[id], maxGap, predicted)
		for _, ev := range evs {
			allEvents = append(allEvents, ev)
			if ev.Assessable && ev.Source == t29d4SourceMeasured {
				measuredEvents = append(measuredEvents, ev)
				events = append(events, ev)
			} else {
				excluded = append(excluded, ev)
			}
		}
	}
	countedEvents := measuredEvents
	countParts := []t29d4Value{t29d4MeasuredAnchor(samples)}
	if predicted {
		countedEvents = allEvents
		countParts = nil
		for _, s := range samples {
			ts := s.TS
			if v, ok := t29d4Normalize(t29d4Input{Value: s.FlowM3h, Source: s.Source, IsDemo: s.IsDemo, Q: s.Q, AsOf: &ts}); ok {
				countParts = append(countParts, v)
			}
		}
		if len(countParts) == 0 {
			return events, excluded, count, volume
		}
	} else if !sawMeasured {
		return events, excluded, count, volume
	}
	count = t29d4Finish(float64(len(countedEvents)), "次", t29d4CodeOverflowCount, countParts...)
	if len(countedEvents) == 0 {
		zero := 0.0
		volume = t29d4Finish(zero, "m³", t29d4CodeOverflowVolume, countParts...)
		return events, excluded, count, volume
	}
	sum := 0.0
	for _, ev := range countedEvents {
		if ev.VolumeM3 == nil {
			return events, excluded, count, volume
		}
		sum += *ev.VolumeM3
	}
	volume = t29d4Finish(sum, "m³", t29d4CodeOverflowVolume, countParts...)
	return events, excluded, count, volume
}

func t29d4MeasuredAnchor(samples []t29d4OverflowSample) t29d4Value {
	anchor := t29d4Value{Source: t29d4SourceMeasured, Assessable: true}
	one := 1.0
	anchor.Value = &one
	for _, s := range samples {
		ts := s.TS
		v, ok := t29d4Normalize(t29d4Input{Value: s.FlowM3h, Source: s.Source, IsDemo: s.IsDemo, Q: s.Q, AsOf: &ts})
		if ok && v.Assessable {
			anchor.AsOf = t29d4Later(anchor.AsOf, v.AsOf)
		}
	}
	return anchor
}

type t29d4OverflowRun struct {
	class    string
	rows     []t29d4OverflowSample
	vals     []t29d4Value
	positive bool
}

func t29d4OverflowPoint(id uint, samples []t29d4OverflowSample, maxGap time.Duration, predicted bool) []t29d4OverflowEvent {
	sorted := append([]t29d4OverflowSample(nil), samples...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TS.Before(sorted[j].TS)
	})
	var runs []t29d4OverflowRun
	var open *t29d4OverflowRun
	var prev time.Time
	for _, s := range sorted {
		ts := s.TS
		v, ok := t29d4Normalize(t29d4Input{Value: s.FlowM3h, Source: s.Source, IsDemo: s.IsDemo, Q: s.Q, AsOf: &ts})
		class := ""
		if ok && v.Value != nil && *v.Value >= 0 {
			class = v.Source
			if !v.Assessable && class == t29d4SourceMeasured {
				class = t29d4SourceSeed
			}
		}
		gap := !prev.IsZero() && s.TS.Sub(prev) > maxGap
		if class == "" || open == nil || open.class != class || gap {
			if open != nil && len(open.rows) > 0 {
				if open.positive {
					runs = append(runs, *open)
				}
			}
			open = nil
		}
		if class != "" {
			if open == nil {
				open = &t29d4OverflowRun{class: class}
			}
			open.rows = append(open.rows, s)
			open.vals = append(open.vals, v)
			if *v.Value > 0 {
				open.positive = true
			}
			if *v.Value == 0 && open.positive {
				runs = append(runs, *open)
				open = nil
			}
		}
		prev = s.TS
	}
	if open != nil && len(open.rows) > 0 && open.positive {
		runs = append(runs, *open)
	}
	events := make([]t29d4OverflowEvent, 0, len(runs))
	for _, run := range runs {
		events = append(events, t29d4OverflowEventFrom(id, run, predicted))
	}
	return events
}

func t29d4OverflowEventFrom(id uint, run t29d4OverflowRun, predicted bool) t29d4OverflowEvent {
	ev := t29d4OverflowEvent{
		PointID:    id,
		Source:     run.class,
		IsDemo:     run.class == t29d4SourceSeed,
		Assessable: run.class == t29d4SourceMeasured && !predicted,
		Predicted:  predicted,
	}
	firstPositive, lastPositive := -1, -1
	dtSum := 0.0
	vol := 0.0
	for i := 1; i < len(run.rows); i++ {
		if run.vals[i].Value != nil && *run.vals[i].Value > 0 {
			if firstPositive < 0 {
				firstPositive = i
			}
			lastPositive = i
		}
		dt := run.rows[i].TS.Sub(run.rows[i-1].TS).Hours()
		if dt <= 0 || run.vals[i-1].Value == nil || run.vals[i].Value == nil {
			continue
		}
		dtSum += dt
		vol += (*run.vals[i-1].Value + *run.vals[i].Value) / 2 * dt
	}
	if run.vals[0].Value != nil && *run.vals[0].Value > 0 {
		firstPositive = 0
		if lastPositive < 0 {
			lastPositive = 0
		}
	}
	if firstPositive >= 0 {
		ev.Start = run.rows[firstPositive].TS
		ev.End = run.rows[lastPositive].TS
	}
	if dtSum > 0 {
		rounded := t29d4Round(vol, 2)
		ev.VolumeM3 = &rounded
	}
	for _, v := range run.vals {
		ev.AsOf = t29d4Later(ev.AsOf, v.AsOf)
	}
	return ev
}

type t29d4PressureSample struct {
	PointID     uint
	TS          time.Time
	PressureMPa *float64
	LimitMPa    *float64
	Source      string
	IsDemo      bool
	Q           int
}

// t29d4PressurePassRate 合格时数 / 有效实测时数。种子、估算、缺测和坏质量不进分母。
// 下限优先用测点自带值；否则用 defaultLimit。没有下限不算合格，也不假设 0.28。
func t29d4PressurePassRate(samples []t29d4PressureSample, defaultLimit t29d4Input) t29d4RateDetail {
	fallback, fallbackOK := t29d4Normalize(defaultLimit)
	type t29d4PressureHour struct {
		values   []t29d4Value
		limit    float64
		limitTS  time.Time
		hasLimit bool
	}
	type t29d4PressureHourKey struct {
		pointID uint
		hour    time.Time
	}
	hours := map[t29d4PressureHourKey]*t29d4PressureHour{}
	for _, s := range samples {
		key := t29d4PressureHourKey{pointID: s.PointID, hour: s.TS.Truncate(time.Hour)}
		hour := hours[key]
		if hour == nil {
			hour = &t29d4PressureHour{}
			hours[key] = hour
		}
		ts := s.TS
		v, ok := t29d4Normalize(t29d4Input{Value: s.PressureMPa, Source: s.Source, IsDemo: s.IsDemo, Q: s.Q, AsOf: &ts})
		if !ok || !v.Assessable {
			continue
		}
		hour.values = append(hour.values, v)
		if limit, valid := t29d4PressureLimit(s, fallback, fallbackOK); valid && (!hour.hasLimit || !ts.Before(hour.limitTS)) {
			hour.limit, hour.limitTS, hour.hasLimit = limit, ts, true
		}
	}
	var parts []t29d4Value
	pass, excluded := 0, 0
	for _, hour := range hours {
		if len(hour.values) == 0 || !hour.hasLimit {
			excluded++
			continue
		}
		v := t29d4Average(hour.values, "MPa", t29d4CodePressurePass)
		parts = append(parts, v)
		if *v.Value >= hour.limit {
			pass++
		}
	}
	return t29d4Rate(pass, excluded, parts, t29d4CodePressurePass, "%")
}

func t29d4PressureLimit(s t29d4PressureSample, fallback t29d4Value, fallbackOK bool) (float64, bool) {
	if s.LimitMPa != nil && *s.LimitMPa > 0 && !t29d4BadNumber(*s.LimitMPa) {
		return *s.LimitMPa, true
	}
	if fallbackOK && fallback.Assessable && fallback.Value != nil && *fallback.Value > 0 {
		return *fallback.Value, true
	}
	return 0, false
}

func t29d4Rate(pass, excluded int, parts []t29d4Value, code, unit string) t29d4RateDetail {
	detail := t29d4RateDetail{Pass: pass, Assessable: len(parts), Excluded: excluded}
	if len(parts) == 0 {
		detail.t29d4Value = t29d4MissingCoded(code, unit, nil)
		return detail
	}
	detail.t29d4Value = t29d4Finish(float64(pass)/float64(len(parts))*100, unit, code, parts...)
	return detail
}

type t29d4QualityFactor struct {
	Code   string
	Value  *float64
	Limit  *float64
	Lower  bool
	Min    *float64
	Max    *float64
	Source string
	IsDemo bool
	Q      int
	AsOf   *time.Time
}

type t29d4QualitySample struct {
	Key     string
	Kind    string
	Factors []t29d4QualityFactor
}

// t29d4QualityPassRate 可考核样本全部因子合格才算合格。任一因子缺测则该样本不进分母。无样本返回缺测，不报 100% 或 0%。
func t29d4QualityPassRate(samples []t29d4QualitySample) t29d4RateDetail {
	return t29d4QualityFold(samples, false, t29d4CodeQualityPass, "%")
}

// t29d4QualityInstantExceed 瞬时超标次数。无可考核样本时为缺测，不把 0 次写成「没有超标」。
func t29d4QualityInstantExceed(samples []t29d4QualitySample) t29d4RateDetail {
	return t29d4QualityFold(samples, true, "", "次")
}

func t29d4QualityFold(samples []t29d4QualitySample, countFail bool, code, unit string) t29d4RateDetail {
	var parts []t29d4Value
	pass, excluded := 0, 0
	for _, s := range samples {
		ok, passed, part := t29d4QualitySampleOK(s)
		if !ok {
			excluded++
			continue
		}
		parts = append(parts, part)
		hit := passed
		if countFail {
			hit = !passed
		}
		if hit {
			pass++
		}
	}
	if countFail {
		detail := t29d4Rate(0, excluded, parts, code, unit)
		if len(parts) == 0 {
			return detail
		}
		// 次数不是百分比。用实测锚点公布超标条数，0 次表示这些样本都未超标。
		detail.t29d4Value = t29d4Finish(float64(pass), unit, code, parts...)
		detail.Pass = pass
		return detail
	}
	return t29d4Rate(pass, excluded, parts, code, unit)
}

func t29d4QualitySampleOK(s t29d4QualitySample) (bool, bool, t29d4Value) {
	if len(s.Factors) == 0 {
		return false, false, t29d4Value{}
	}
	var parts []t29d4Value
	passed := true
	for _, f := range s.Factors {
		v, ok := t29d4Normalize(t29d4Input{Value: f.Value, Source: f.Source, IsDemo: f.IsDemo, Q: f.Q, AsOf: f.AsOf})
		if !ok || !v.Assessable || !t29d4FactorBounded(f) {
			return false, false, t29d4Value{}
		}
		if !t29d4FactorPass(f, *v.Value) {
			passed = false
		}
		parts = append(parts, v)
	}
	anchor := t29d4Finish(1, "", "", parts...)
	if !anchor.Assessable {
		return false, false, t29d4Value{}
	}
	return true, passed, anchor
}

func t29d4FactorBounded(f t29d4QualityFactor) bool {
	if f.Min != nil {
		if t29d4BadNumber(*f.Min) {
			return false
		}
	}
	if f.Max != nil {
		if t29d4BadNumber(*f.Max) {
			return false
		}
	}
	if f.Min != nil && f.Max != nil {
		return *f.Min <= *f.Max
	}
	if f.Limit != nil && !t29d4BadNumber(*f.Limit) {
		return true
	}
	if f.Min != nil || f.Max != nil {
		return true
	}
	return false
}

func t29d4FactorPass(f t29d4QualityFactor, value float64) bool {
	if f.Min != nil && f.Max != nil {
		return value >= *f.Min && value <= *f.Max
	}
	if f.Min != nil && f.Max == nil {
		return value >= *f.Min
	}
	if f.Max != nil && f.Limit == nil {
		return value <= *f.Max
	}
	if f.Limit == nil {
		return false
	}
	if f.Lower {
		return value >= *f.Limit
	}
	return value <= *f.Limit
}

// t29d4Gb5749Sample 给出厂水和管网水套 GB 5749 关键控制值。出厂水接触时间缺测时整条样本不参与合格率。
func t29d4Gb5749Sample(kind string, cl, contactMin, turb, ph t29d4Input) t29d4QualitySample {
	clMin := t29d4ClFactoryMin
	switch kind {
	case "factory":
	case "tap", "network":
		clMin = t29d4ClTapMin
	default:
		return t29d4QualitySample{Kind: kind}
	}
	lo, hi := t29d4PhMin, t29d4PhMax
	turbMax := t29d4TurbMax
	sample := t29d4QualitySample{
		Kind: kind,
		Factors: []t29d4QualityFactor{
			{Code: "cl", Value: cl.Value, Limit: &clMin, Lower: true, Source: cl.Source, IsDemo: cl.IsDemo, Q: cl.Q, AsOf: cl.AsOf},
			{Code: "turb", Value: turb.Value, Limit: &turbMax, Source: turb.Source, IsDemo: turb.IsDemo, Q: turb.Q, AsOf: turb.AsOf},
			{Code: "ph", Value: ph.Value, Min: &lo, Max: &hi, Source: ph.Source, IsDemo: ph.IsDemo, Q: ph.Q, AsOf: ph.AsOf},
		},
	}
	if kind == "factory" {
		contactLimit := 30.0
		sample.Factors = append(sample.Factors, t29d4QualityFactor{Code: "contact_min", Value: contactMin.Value, Limit: &contactLimit, Lower: true, Source: contactMin.Source, IsDemo: contactMin.IsDemo, Q: contactMin.Q, AsOf: contactMin.AsOf})
	}
	return sample
}

type t29d4IotLatestRow struct {
	PointID   int64      `gorm:"column:point_id"`
	PlantID   int64      `gorm:"column:plant_id"`
	PointCode string     `gorm:"column:point_code"`
	Value     *float64   `gorm:"column:value"`
	Q         int        `gorm:"column:q"`
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    time.Time  `gorm:"column:recv_ts"`
	Source    string     `gorm:"column:source"`
}

type t29d4IotRead struct {
	OK    bool
	Rows  []t29d4IotLatestRow
	ByKey map[string]t29d4Value
}

func t29d4IotKey(plantID int64, code string) string {
	return fmt.Sprintf("%d|%s", plantID, code)
}

func t29d4FreshLimit(period time.Duration) time.Duration {
	if period > 0 && 3*period > t29d4IotFresh {
		return 3 * period
	}
	return t29d4IotFresh
}

// t29d4ClassifyIot 只有 source=mqtt、q=0、未过期且 value 非空才是 measured。
// 过期阈值是 max(15 分钟, 3 倍采集周期)。simulated 为估算，demo_feed 与 seed 为演示。
func t29d4ClassifyIot(row t29d4IotLatestRow, now time.Time, period time.Duration) t29d4Value {
	asOf := t29d4CopyTime(row.DevTS)
	if asOf == nil && !row.RecvTS.IsZero() {
		asOf = t29d4CopyTime(&row.RecvTS)
	}
	stale := row.RecvTS.IsZero() || now.Sub(row.RecvTS) > t29d4FreshLimit(period)
	if stale || row.Value == nil || row.Q != 0 || t29d4BadNumber(*row.Value) {
		return t29d4Missing(asOf)
	}
	in := t29d4Input{Value: row.Value, AsOf: asOf}
	switch row.Source {
	case "mqtt":
		in.Source = t29d4SourceMeasured
	case "simulated":
		in.Source = t29d4SourceEstimated
	case "demo_feed", "seed":
		in.Source = t29d4SourceSeed
		in.IsDemo = true
	default:
		return t29d4Missing(asOf)
	}
	v, ok := t29d4Normalize(in)
	if !ok {
		return t29d4Missing(asOf)
	}
	return v
}

// t29d4QueryIotLatest 按厂过滤读取 iot_point_latest。无厂范围、表不存在或查询失败都按缺测，不向上抛错。
func t29d4QueryIotLatest(db *gorm.DB, plantIDs []uint, pointCodes []string, now time.Time, period time.Duration) t29d4IotRead {
	miss := t29d4IotMissingRead(plantIDs, pointCodes)
	if db == nil || len(plantIDs) == 0 || !db.Migrator().HasTable("iot_point_latest") {
		return miss
	}
	q := "SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source FROM iot_point_latest WHERE plant_id IN ?"
	args := []any{plantIDs}
	if len(pointCodes) > 0 {
		q += " AND point_code IN ?"
		args = append(args, pointCodes)
	}
	var rows []t29d4IotLatestRow
	if err := db.Raw(q, args...).Scan(&rows).Error; err != nil {
		return miss
	}
	allowed := map[int64]bool{}
	for _, id := range plantIDs {
		allowed[int64(id)] = true
	}
	wanted := map[string]bool{}
	for _, code := range pointCodes {
		wanted[code] = true
	}
	best := map[string]t29d4IotLatestRow{}
	for _, row := range rows {
		if !allowed[row.PlantID] || row.PointCode == "" {
			continue
		}
		if len(wanted) > 0 && !wanted[row.PointCode] {
			continue
		}
		key := t29d4IotKey(row.PlantID, row.PointCode)
		if prev, ok := best[key]; ok && !row.RecvTS.After(prev.RecvTS) {
			continue
		}
		best[key] = row
	}
	out := t29d4IotRead{OK: true, ByKey: map[string]t29d4Value{}}
	for _, id := range plantIDs {
		for _, code := range pointCodes {
			out.ByKey[t29d4IotKey(int64(id), code)] = t29d4Missing(nil)
		}
	}
	keys := make([]string, 0, len(best))
	for key := range best {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		row := best[key]
		out.Rows = append(out.Rows, row)
		out.ByKey[key] = t29d4ClassifyIot(row, now, period)
	}
	return out
}

func t29d4IotMissingRead(plantIDs []uint, codes []string) t29d4IotRead {
	out := t29d4IotRead{ByKey: map[string]t29d4Value{}}
	for _, id := range plantIDs {
		for _, code := range codes {
			out.ByKey[t29d4IotKey(int64(id), code)] = t29d4Missing(nil)
		}
	}
	return out
}
