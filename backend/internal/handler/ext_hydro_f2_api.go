package handler

// ext_hydro_f2_api.go F2 接口。草稿只计算返回，不写 hyd_flood_responses。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

type hydF2Bag struct {
	now      time.Time
	feats    []HydF2LeveeFeat
	sections []HydF2Section
	plans    []HydF2Plan
	clauses  []HydF2PlanClause
	ecos     []HydF2EcoLimit
	rs       []HydReservoir
	gs       []HydGate
	sts      []HydStation
	hz       []HydHazard
	stm      map[uint]HydStation
}

func (h *H) hydF2Load(c *gin.Context) *hydF2Bag {
	sc := hydF2Scope(c)
	x := &hydF2Bag{now: time.Now()}
	h.DB.Scopes(sc).Order("id").Find(&x.feats)
	h.DB.Scopes(sc).Order("id").Find(&x.sections)
	h.DB.Scopes(sc).Order("sort, id").Find(&x.plans)
	h.DB.Scopes(sc).Order("sort, id").Find(&x.clauses)
	h.DB.Scopes(sc).Order("id").Find(&x.ecos)
	h.DB.Scopes(sc).Order("id").Find(&x.rs)
	h.DB.Scopes(sc).Order("id").Find(&x.gs)
	h.DB.Scopes(sc).Order("id").Find(&x.sts)
	h.DB.Scopes(sc).Select("levee_id", "levee_name", "kind", "status").Find(&x.hz)
	ids := make([]uint, 0, len(x.feats)+len(x.sections)+len(x.ecos)+len(x.rs))
	for _, f := range x.feats {
		ids = append(ids, f.StationID)
	}
	for _, s := range x.sections {
		ids = append(ids, s.StationID)
	}
	for _, e := range x.ecos {
		ids = append(ids, e.StationID)
	}
	for _, r := range x.rs {
		ids = append(ids, r.StationID)
	}
	x.stm = h.hydScopedStationMap(c, ids)
	for _, s := range x.sts {
		x.stm[s.ID] = s
	}
	return x
}

type hydF2Assess struct {
	Level                          int
	F24, H24                       float64
	OverLimit, OverWarn, OverGuard int
	V24, V72, Q24, Q72, Z24, Z72   float64
	N24, N72                       string
	Triggers                       []gin.H
}

func hydF2RainMax(sts []HydStation, now time.Time, hours int, future bool) float64 {
	m := 0.0
	for _, s := range sts {
		v := hydPast(s, now, hours)
		if future {
			v = hydFuture(s, now, hours)
		}
		if v > m {
			m = v
		}
	}
	return supR(m, 1)
}

func hydF2DoAssess(x *hydF2Bag) hydF2Assess {
	a := hydF2Assess{}
	a.F24 = hydF2RainMax(x.sts, x.now, 24, true)
	a.H24 = hydF2RainMax(x.sts, x.now, 24, false)
	for _, r := range x.rs {
		st := x.stm[r.StationID]
		z0, _, _, _ := hydResAt(r, st, x.now)
		hit := z0 > r.FloodLimit
		for i := 1; i <= 72; i++ {
			z, q, _, _ := hydResAt(r, st, x.now.Add(time.Duration(i)*time.Hour))
			a.V72 += q * 0.36 // m³/s × 1 h = 0.36 万m³
			if q > a.Q72 {
				a.Q72 = q
			}
			if z > a.Z72 {
				a.Z72 = z
				a.N72 = r.Name
			}
			if z > r.FloodLimit {
				hit = true
			}
			if i <= 24 {
				a.V24 += q * 0.36
				if q > a.Q24 {
					a.Q24 = q
				}
				if z > a.Z24 {
					a.Z24 = z
					a.N24 = r.Name
				}
			}
		}
		if hit {
			a.OverLimit++
		}
	}
	a.V24, a.V72 = supR(a.V24, 1), supR(a.V72, 1)
	a.Q24, a.Q72 = supR(a.Q24, 1), supR(a.Q72, 1)
	a.Z24, a.Z72 = supR(a.Z24, 2), supR(a.Z72, 2)
	for _, f := range x.feats {
		st := x.stm[f.StationID]
		worst := hydF2LeveeLevel(f, st, x.now)
		for i := 1; i <= 24; i++ {
			lv := hydF2LeveeLevel(f, st, x.now.Add(time.Duration(i)*time.Hour))
			if lv > worst {
				worst = lv
			}
		}
		_, _, ow, og, _ := hydF2Margins(worst, f.Warn, f.Guard)
		if og {
			a.OverGuard++
		} else if ow {
			a.OverWarn++
		}
	}
	a.Level = hydSuggest(a.F24, a.H24, a.OverLimit, a.OverWarn, a.OverGuard)
	n := a.OverLimit + a.OverWarn
	a.Triggers = []gin.H{
		{"code": "I-rain", "level": 1, "text": fmt.Sprintf("未来 24 h 最大雨量 %.1f mm，阈值 ≥100 mm", a.F24), "hit": a.F24 >= 100},
		{"code": "I-guard", "level": 1, "text": fmt.Sprintf("超保证 %d 段，阈值 ≥2 段", a.OverGuard), "hit": a.OverGuard >= 2},
		{"code": "II-rain", "level": 2, "text": fmt.Sprintf("未来 24 h 最大雨量 %.1f mm 达暴雨且超限对象 %d 处，阈值雨量 ≥50 mm 且对象 ≥3", a.F24, n), "hit": a.F24 >= 50 && n >= 3},
		{"code": "II-guard", "level": 2, "text": fmt.Sprintf("超保证 %d 段，阈值 ≥1 段", a.OverGuard), "hit": a.OverGuard >= 1},
		{"code": "III-rain", "level": 3, "text": fmt.Sprintf("未来 24 h 最大雨量 %.1f mm，阈值 ≥50 mm", a.F24), "hit": a.F24 >= 50},
		{"code": "III-n", "level": 3, "text": fmt.Sprintf("超限对象 %d 处（水库超汛限 + 堤防超警戒，不含已计入超保证的堤段），阈值 ≥2", n), "hit": n >= 2},
		{"code": "IV-rain", "level": 4, "text": fmt.Sprintf("未来 24 h 最大雨量 %.1f mm，阈值 ≥25 mm", a.F24), "hit": a.F24 >= 25},
		{"code": "IV-n", "level": 4, "text": fmt.Sprintf("超限对象 %d 处，阈值 ≥1", n), "hit": n >= 1},
		{"code": "IV-h24", "level": 4, "text": fmt.Sprintf("近 24 h 最大雨量 %.1f mm，阈值 ≥50 mm", a.H24), "hit": a.H24 >= 50},
	}
	return a
}

func hydF2WinName(name string) string {
	if name == "" {
		return "范围内暂无水库"
	}
	return name
}

type hydF2SchemeHit struct {
	Plan          HydF2Plan
	MaxLevel      float64
	OverWarnHours int
	BelowKeep     float64
	Works         []string
	Clauses       []HydF2PlanClause
	Ready         bool
}

func hydF2Works(p HydF2Plan, rs []HydReservoir, gs []HydGate) []string {
	out := []string{}
	if strings.TrimSpace(p.Works) != "" {
		out = append(out, p.Works)
	}
	switch p.Code {
	case "pre":
		for _, r := range rs {
			if len(out) >= 6 {
				break
			}
			out = append(out, r.Name+"泄洪闸预泄")
		}
	case "store":
		if len(out) < 6 {
			out = append(out, "蓄滞洪区")
		}
		for _, g := range gs {
			if g.Kind != "节制闸" && g.Kind != "分洪闸" {
				continue
			}
			if len(out) >= 6 {
				break
			}
			out = append(out, g.Name+"分洪")
		}
	}
	if len(out) == 0 {
		return []string{"未配置启用工程"}
	}
	return out
}

func hydF2Rehearse(x *hydF2Bag, level int) (key gin.H, hits []hydF2SchemeHit, summary string) {
	plans := hydF2UniquePlans(x.plans)
	key = gin.H{}
	hits = []hydF2SchemeHit{}
	if len(plans) == 0 {
		return key, hits, "当前范围没有预演方案台账。"
	}
	var (
		best        HydF2Section
		nowLv, peak float64
		levels      []float64
		ready       bool
	)
	for _, s := range x.sections {
		nl, pk, lv := hydF2Window(s, x.stm[s.StationID], x.now, 24)
		if !ready || pk > peak || (pk == peak && (s.Chainage < best.Chainage || (s.Chainage == best.Chainage && s.ID < best.ID))) {
			ready = true
			best, nowLv, peak, levels = s, nl, pk, lv
		}
	}
	if ready {
		key = gin.H{
			"id": best.ID, "name": best.Name, "river": best.River, "chainage": best.Chainage,
			"leveeId": best.LeveeID, "warn": best.Warn, "crest": best.Crest, "levelNow": nowLv,
			"fcPeak": peak, "caliber": hydF2Caliber,
		}
	}
	for _, p := range plans {
		hit := hydF2SchemeHit{Plan: p, Works: hydF2Works(p, x.rs, x.gs), Clauses: hydF2MatchClauses(x.clauses, level, p.Code), Ready: ready}
		if ready {
			hit.MaxLevel, hit.OverWarnHours = hydF2EvalScheme(levels, best.Warn, p.Drop)
		}
		hits = append(hits, hit)
	}
	var keep float64
	hasKeep := false
	for _, h := range hits {
		if h.Plan.Code == "keep" {
			keep = h.MaxLevel
			hasKeep = true
		}
	}
	for i := range hits {
		if hasKeep && hits[i].Ready {
			hits[i].BelowKeep = supR(keep-hits[i].MaxLevel, 2)
		}
	}
	by := map[string]hydF2SchemeHit{}
	for _, h := range hits {
		by[h.Plan.Code] = h
	}
	k, okK := by["keep"]
	p, okP := by["pre"]
	s, okS := by["store"]
	if ready && okK && okP && okS {
		summary = fmt.Sprintf("关键断面 %s（%s K%.2f，警戒 %.2f m）：维持现状最高 %.2f m、超警 %d h；预泄腾库最高 %.2f m、超警 %d h；启用蓄滞最高 %.2f m、超警 %d h。预泄和蓄滞依次降低洪峰。",
			best.Name, best.River, best.Chainage, best.Warn, k.MaxLevel, k.OverWarnHours, p.MaxLevel, p.OverWarnHours, s.MaxLevel, s.OverWarnHours)
	} else if !ready {
		summary = "当前范围没有河道断面，无法比较关键断面水位。"
	} else {
		summary = "预演方案台账不完整，无法做三方案对比。"
	}
	return key, hits, summary
}

func hydF2SchemeViews(hits []hydF2SchemeHit) []gin.H {
	out := []gin.H{}
	for _, h := range hits {
		cs := []gin.H{}
		for _, c := range h.Clauses {
			cs = append(cs, gin.H{"no": c.No, "title": c.Title, "body": c.Body, "level": c.Level, "scheme": c.Scheme})
		}
		out = append(out, gin.H{
			"code": h.Plan.Code, "name": h.Plan.Name, "drop": h.Plan.Drop,
			"maxLevel": h.MaxLevel, "overWarnHours": h.OverWarnHours, "belowKeep": h.BelowKeep,
			"works": h.Works, "clauses": cs, "ready": h.Ready, "caliber": hydF2Caliber,
		})
	}
	return out
}

func (h *H) hydF2LeveeDefense(c *gin.Context) {
	x := h.hydF2Load(c)
	names := map[uint]string{}
	segs := []gin.H{}
	overW, overG := []gin.H{}, []gin.H{}
	for _, f := range x.feats {
		names[f.LeveeID] = f.Name
		lvl := hydF2LeveeLevel(f, x.stm[f.StationID], x.now)
		mw, mg, ow, og, state := hydF2Margins(lvl, f.Warn, f.Guard)
		row := gin.H{
			"id": f.ID, "leveeId": f.LeveeID, "code": f.Code, "name": f.Name, "river": f.River,
			"level": lvl, "warn": f.Warn, "guard": f.Guard, "crest": f.Crest,
			"marginWarn": mw, "marginGuard": mg, "overWarn": ow, "overGuard": og, "state": state,
			"caliber": hydF2Caliber,
		}
		segs = append(segs, row)
		if ow {
			overW = append(overW, row)
		}
		if og {
			overG = append(overG, row)
		}
	}
	sort.SliceStable(segs, func(i, j int) bool {
		return segs[i]["marginWarn"].(float64) < segs[j]["marginWarn"].(float64)
	})
	sort.SliceStable(overW, func(i, j int) bool {
		return overW[i]["marginWarn"].(float64) < overW[j]["marginWarn"].(float64)
	})
	sort.SliceStable(overG, func(i, j int) bool {
		return overG[i]["marginGuard"].(float64) < overG[j]["marginGuard"].(float64)
	})
	resp.OK(c, gin.H{
		"note": hydF2Note, "caliber": hydF2Caliber, "rule": hydF2DefRule,
		"segments": segs, "kinds": hydF2CountKinds(x.hz), "byLevee": hydF2ByLevee(x.hz, names),
		"overWarn": overW, "overGuard": overG,
	})
}

func (h *H) hydF2Forecast(c *gin.Context) {
	modelResult, modelErr := hydF2ScopedModelResult(c)
	resp.OK(c, t29hy2ForecastView(modelResult, modelErr))
}

func t29hy2ForecastView(result *hydF2ModelResult, loadErr error) gin.H {
	var meta gin.H
	inputs := []hydF2ModelInput{}
	if loadErr != nil || result == nil {
		meta = t29hy2UnavailableModel("模型结果不可用，未使用公式外推充当预报。")
		result = nil
	} else {
		meta = hydF2ModelMetadata(result)
		if result.Inputs != nil {
			inputs = result.Inputs
		}
	}
	degraded, _ := meta["degraded"].(bool)
	dataSource, _ := meta["dataSource"].(string)
	if dataSource == "" {
		dataSource = "missing"
	}
	isDemo, _ := meta["isDemo"].(bool)
	h24 := t29hy2HorizonBlock(result, 24)
	h72 := t29hy2HorizonBlock(result, 72)
	var asOf any
	if result != nil && result.PublishedAt != nil {
		asOf = *result.PublishedAt
	} else if result != nil && !result.CalculatedAt.IsZero() {
		asOf = result.CalculatedAt
	}
	return gin.H{
		"note":        hydF2Note + " 预报数字只来自模型断面结果；没有结果时为缺测，不用入库流量积分或雨量函数外推。",
		"caliber":     hydF2Caliber,
		"summary":     t29hy2ForecastSummary(result, h24, h72),
		"h24":         h24,
		"h72":         h72,
		"warning":     t29hy2SilentWarning(degraded),
		"models":      hydF2Models(),
		"modelResult": meta, "modelInputs": inputs,
		"degraded": degraded, "source": dataSource, "isDemo": isDemo, "asOf": asOf,
	}
}

func t29hy2ForecastSummary(result *hydF2ModelResult, h24, h72 gin.H) string {
	if result == nil || len(result.Sections) == 0 || result.Degraded {
		published := "发布时间缺测"
		if result != nil && result.PublishedAt != nil {
			published = "发布时间 " + result.PublishedAt.Format(time.RFC3339)
		} else if result != nil && !result.CalculatedAt.IsZero() {
			published = "发布时间 " + result.CalculatedAt.Format(time.RFC3339)
		}
		return "当前没有可用的洪水预报结果，状态为降级。" + published + "。模型族说明仍保留。未使用公式外推充当预报，预警不据此判定。"
	}
	kind := "外部模型结果"
	if result.IsDemo || result.DataSource == "seed" {
		kind = "预计算演示结果"
	}
	publishedAt := result.CalculatedAt
	if result.PublishedAt != nil {
		publishedAt = *result.PublishedAt
	}
	return fmt.Sprintf("%s（%s %s，发布于 %s）。未来 24 h 洪量 %s 万m³，峰值流量 %s m³/s、峰值水位 %s m（%s）；72 h 洪量 %s 万m³，峰值流量 %s m³/s、峰值水位 %s m（%s）。数字来自模型断面，不是公式外推，不进入考核和告警。",
		kind, result.ModelName, result.Version, publishedAt.Format(time.RFC3339),
		t29hy2FmtNum(h24["volume"], 1), t29hy2FmtNum(h24["peakFlow"], 1), t29hy2FmtNum(h24["peakLevel"], 2), t29hy2FmtName(h24["peakAt"]),
		t29hy2FmtNum(h72["volume"], 1), t29hy2FmtNum(h72["peakFlow"], 1), t29hy2FmtNum(h72["peakLevel"], 2), t29hy2FmtName(h72["peakAt"]))
}

func t29hy2FmtNum(v any, prec int) string {
	switch n := v.(type) {
	case float64:
		return strconv.FormatFloat(n, 'f', prec, 64)
	case float32:
		return strconv.FormatFloat(float64(n), 'f', prec, 64)
	default:
		return "缺测"
	}
}

func t29hy2FmtName(v any) string {
	name, _ := v.(string)
	if name == "" {
		return "缺测"
	}
	return name
}

func t29hy2SilentWarning(degraded bool) gin.H {
	return gin.H{
		"level": 0, "name": hydF2LvText(0),
		"f24": nil, "h24": nil,
		"overLimit": nil, "overWarn": nil, "overGuard": nil,
		"triggers": []gin.H{},
		"rule":     "预警不使用雨量函数或库水位公式外推。模型结果、演示种子和缺测都不进入告警事实与考核汇总。",
		"caliber":  hydF2Caliber,
		"source":   "missing", "isDemo": false, "asOf": nil, "degraded": degraded,
	}
}

func (h *H) hydF2Rehearsal(c *gin.Context) {
	x := h.hydF2Load(c)
	a := hydF2DoAssess(x)
	key, hits, summary := hydF2Rehearse(x, a.Level)
	resp.OK(c, gin.H{
		"note": hydF2Note, "caliber": hydF2Caliber, "summary": summary,
		"warningLevel": a.Level, "warningName": hydF2LvText(a.Level),
		"keySection": key, "schemes": hydF2SchemeViews(hits),
	})
}

func (h *H) hydF2Draft(c *gin.Context) {
	var in struct {
		Scheme string `json:"scheme"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	in.Scheme = strings.TrimSpace(in.Scheme)
	if in.Scheme == "" || len(in.Scheme) > 16 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	x := h.hydF2Load(c)
	var plan HydF2Plan
	found := false
	for _, p := range hydF2UniquePlans(x.plans) {
		if p.Code == in.Scheme {
			plan = p
			found = true
			break
		}
	}
	if !found {
		resp.Fail(c, 400, "当前范围没有该预演方案")
		return
	}
	a := hydF2DoAssess(x)
	_, hits, _ := hydF2Rehearse(x, a.Level)
	works := hydF2Works(plan, x.rs, x.gs)
	var clauses []HydF2PlanClause
	for _, hit := range hits {
		if hit.Plan.Code == plan.Code {
			works = hit.Works
			clauses = hit.Clauses
			break
		}
	}
	if clauses == nil {
		clauses = hydF2MatchClauses(x.clauses, a.Level, plan.Code)
	}
	cs := []gin.H{}
	for _, cl := range clauses {
		cs = append(cs, gin.H{"no": cl.No, "title": cl.Title, "body": cl.Body, "level": cl.Level, "scheme": cl.Scheme})
	}
	measures := []string{
		hydLvAction[a.Level],
		fmt.Sprintf("按预演方案「%s」执行：%s", plan.Name, strings.Join(works, "；")),
		"驾驶舱只生成草稿。确认启动走已有应急响应接口；险情上报、处置和销号仍在业务系统。",
	}
	reason := hydF2Clip(fmt.Sprintf("四预草稿·%s·%s", plan.Name, hydLvAction[a.Level]), 180)
	resp.OK(c, gin.H{
		"note": hydF2Note, "caliber": hydF2Caliber, "persisted": false,
		"draft": gin.H{
			"scheme": plan.Code, "schemeName": plan.Name, "level": a.Level, "levelName": hydF2LvText(a.Level),
			"reason": reason, "measures": measures, "works": works, "duty": h.hydF2Duty(c, x.feats),
			"clauses": cs, "caliber": hydF2Caliber,
		},
	})
}

func hydF2MainRiver(secs []HydF2Section) string {
	cnt := map[string]int{}
	for _, s := range secs {
		cnt[s.River]++
	}
	best, n := "", -1
	for k, v := range cnt {
		if v > n || (v == n && (best == "" || k < best)) {
			best, n = k, v
		}
	}
	return best
}

func (h *H) hydF2Profile(c *gin.Context) {
	raw := c.DefaultQuery("hour", "0")
	n, err := strconv.Atoi(raw)
	if raw != "0" && err != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if raw == "" {
		n = 0
	}
	hour := hydF2ClampHour(n)
	river := strings.TrimSpace(c.Query("river"))
	if len([]rune(river)) > 32 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	x := h.hydF2Load(c)
	seen := map[string]bool{}
	rivers := []string{}
	for _, s := range x.sections {
		if s.River == "" || seen[s.River] {
			continue
		}
		seen[s.River] = true
		rivers = append(rivers, s.River)
	}
	sort.Strings(rivers)
	use := river
	if use == "" {
		use = hydF2MainRiver(x.sections)
	}
	at := x.now.Truncate(time.Hour).Add(time.Duration(hour) * time.Hour)
	pick := []HydF2Section{}
	for _, s := range x.sections {
		if s.River == use {
			pick = append(pick, s)
		}
	}
	sort.SliceStable(pick, func(i, j int) bool {
		if pick[i].Chainage != pick[j].Chainage {
			return pick[i].Chainage < pick[j].Chainage
		}
		return pick[i].ID < pick[j].ID
	})
	rows := []gin.H{}
	for _, s := range pick {
		nowLv, peak, _ := hydF2Window(s, x.stm[s.StationID], at, 24)
		rows = append(rows, gin.H{
			"id": s.ID, "name": s.Name, "river": s.River, "chainage": s.Chainage, "leveeId": s.LeveeID,
			"level": nowLv, "fcPeak": peak, "warn": s.Warn, "crest": s.Crest, "caliber": hydF2Caliber,
		})
	}
	resp.OK(c, gin.H{
		"note": hydF2Note, "caliber": hydF2Caliber, "rule": hydF2ProfRule,
		"hour": hour, "at": at.Format(time.RFC3339), "river": use, "rivers": rivers, "sections": rows,
	})
}

func hydF2EcoSeries(e HydF2EcoLimit, st HydStation, now time.Time) (inst []gin.H, daily []gin.H, instRate, dayRate, instant, dayAvg float64) {
	end := now.Truncate(time.Hour)
	qs := make([]float64, 24)
	inst = []gin.H{}
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		q := hydF2FlowAt(e, st, t)
		qs[23-i] = q
		inst = append(inst, gin.H{"ts": t.UnixMilli(), "q": q, "ok": q+1e-9 >= e.LimitQ})
	}
	instRate = hydF2Rate(qs, e.LimitQ)
	instant = qs[len(qs)-1]
	today := supToday()
	dqs := make([]float64, 7)
	daily = []gin.H{}
	for i := 0; i < 7; i++ {
		day := today.AddDate(0, 0, -6+i)
		sum := 0.0
		for hr := 0; hr < 24; hr++ {
			sum += hydF2FlowAt(e, st, day.Add(time.Duration(hr)*time.Hour))
		}
		q := supR(sum/24, 2)
		dqs[i] = q
		daily = append(daily, gin.H{"date": day.Format("01-02"), "q": q, "ok": q+1e-9 >= e.LimitQ})
	}
	dayRate = hydF2Rate(dqs, e.LimitQ)
	dayAvg = dqs[len(dqs)-1]
	return
}

func (h *H) hydF2Eco(c *gin.Context) {
	var want uint64
	if raw := strings.TrimSpace(c.Query("id")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || n == 0 {
			resp.Fail(c, 400, "参数错误")
			return
		}
		want = n
	}
	x := h.hydF2Load(c)
	if want > 0 {
		ok := false
		for _, e := range x.ecos {
			if uint64(e.ID) == want {
				ok = true
				break
			}
		}
		if !ok {
			resp.Fail(c, 404, "控制断面不存在或无权访问")
			return
		}
	} else if len(x.ecos) > 0 {
		want = uint64(x.ecos[0].ID)
	}
	list := []gin.H{}
	var inst, daily []gin.H
	for _, e := range x.ecos {
		si, sd, ir, dr, cur, avg := hydF2EcoSeries(e, x.stm[e.StationID], x.now)
		list = append(list, gin.H{
			"id": e.ID, "sectionId": e.SectionID, "name": e.Name, "river": e.River, "chainage": e.Chainage,
			"limit": e.LimitQ, "instant": cur, "dayAvg": avg, "instRate": ir, "dayRate": dr, "caliber": hydF2Caliber,
		})
		if uint64(e.ID) == want {
			inst, daily = si, sd
		}
	}
	if inst == nil {
		inst = []gin.H{}
	}
	if daily == nil {
		daily = []gin.H{}
	}
	resp.OK(c, gin.H{
		"note": hydF2Note, "caliber": hydF2Caliber, "rule": hydF2EcoRule,
		"focusId": want, "sections": list, "instant": inst, "daily": daily,
	})
}
