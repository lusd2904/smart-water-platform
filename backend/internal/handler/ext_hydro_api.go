package handler

// ext_hydro_api.go 水利板块（T21）接口实现：水雨情、水库闸泵、堤防河湖（含险情上报/处置/销号）、
// 防汛调度（含应急响应启动/调整/解除）、工程运行。基础资产按 PlantIDs 与当前 org_path 共同过滤。

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------------- 工具 ----------------

// hydGroup 按下级单位分组累计（保持首次出现顺序）
type hydGroup struct {
	keys []string
	m    map[string]gin.H
}

func (g *hydGroup) add(k, f string, v float64) {
	if g.m == nil {
		g.m = map[string]gin.H{}
	}
	x, ok := g.m[k]
	if !ok {
		x = gin.H{"name": k}
		g.m[k] = x
		g.keys = append(g.keys, k)
	}
	cur, _ := x[f].(float64)
	x[f] = cur + v
}

// avg 将 f 字段除以 n 字段，写入 to
func (g *hydGroup) avg(f, n, to string) {
	for _, x := range g.m {
		v, _ := x[f].(float64)
		d, _ := x[n].(float64)
		if d > 0 {
			x[to] = v / d
		} else {
			x[to] = 0.0
		}
	}
}

func (g *hydGroup) list() []gin.H {
	out := []gin.H{}
	for _, k := range g.keys {
		x := g.m[k]
		for f, v := range x {
			if fv, ok := v.(float64); ok {
				x[f] = supR(fv, 2)
			}
		}
		out = append(out, x)
	}
	return out
}

func (h *H) hydStationMap(ids []uint) map[uint]HydStation {
	m := map[uint]HydStation{}
	if len(ids) == 0 {
		return m
	}
	var sts []HydStation
	h.DB.Where("id IN ?", ids).Find(&sts)
	for _, s := range sts {
		m[s.ID] = s
	}
	return m
}

func (h *H) hydScopedStationMap(c *gin.Context, ids []uint) map[uint]HydStation {
	m := map[uint]HydStation{}
	if len(ids) == 0 {
		return m
	}
	var sts []HydStation
	h.DB.Scopes(hydPlantScope(c)).Where("id IN ?", ids).Find(&sts)
	for _, s := range sts {
		m[s.ID] = s
	}
	return m
}

// hydPast 截至 now 所在小时的近 n 小时累计雨量
func hydPast(st HydStation, now time.Time, n int) float64 {
	s := 0.0
	for i := 0; i < n; i++ {
		s += hydRainAt(st, now.Add(-time.Duration(i)*time.Hour))
	}
	return supR(s, 1)
}

// hydFuture 未来 n 小时预报累计雨量
func hydFuture(st HydStation, now time.Time, n int) float64 {
	s := 0.0
	for i := 1; i <= n; i++ {
		s += hydRainAt(st, now.Add(time.Duration(i)*time.Hour))
	}
	return supR(s, 1)
}

// hydAncestors 路径及其全部上级路径：/1/3/12/ → /1/、/1/3/、/1/3/12/
func hydAncestors(path string) []string {
	seg := strings.Split(strings.Trim(path, "/"), "/")
	out := []string{}
	cur := "/"
	for _, s := range seg {
		if s == "" {
			continue
		}
		cur += s + "/"
		out = append(out, cur)
	}
	return out
}

func hydAppendRemark(old, add string) string {
	r := strings.TrimPrefix(strings.TrimSpace(old+"；"+add), "；")
	if len([]rune(r)) > 240 {
		r = string([]rune(r)[:240])
	}
	return r
}

// ---------------- 水雨情 ----------------

func (h *H) hydRainOverview(c *gin.Context) {
	sc := mw.Get(c)
	var sts []HydStation
	h.DB.Scopes(hydPlantScope(c)).Order("id").Find(&sts)
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	codes := make([]string, 0, len(sts)*5)
	plantIDs := make([]uint, 0, len(sts))
	seenPlant := map[uint]bool{}
	for _, s := range sts {
		codes = append(codes, t29hy1RainCodes(s.Code)...)
		if s.PlantID > 0 && !seenPlant[s.PlantID] {
			seenPlant[s.PlantID] = true
			plantIDs = append(plantIDs, s.PlantID)
		}
	}
	latest := t29hy1LoadLatest(h.DB, plantIDs, codes, now)
	order := []string{}
	units := map[string]*t29hy1UnitRain{}
	list := []gin.H{}
	cls := map[string]int{}
	cls12 := map[string]int{}
	raining, measured24, measuredH1 := 0, 0, 0
	sum24, max24 := 0.0, 0.0
	maxName := ""
	var latestAt time.Time
	alarms := []gin.H{}
	for _, s := range sts {
		h1, at1, ok1 := t29hy1Pick(latest, s.PlantID, s.Code, s.Code+":h1")
		h12, _, ok12 := t29hy1Pick(latest, s.PlantID, s.Code+":h12")
		h24, at24, ok24 := t29hy1Pick(latest, s.PlantID, s.Code+":h24")
		h72, _, ok72 := t29hy1Pick(latest, s.PlantID, s.Code+":h72")
		var h1v, h12v, h24v, h72v, f24v any
		if ok1 {
			h1v = supR(h1, 1)
			measuredH1++
			if h1 > 0 {
				raining++
			}
			if at1.After(latestAt) {
				latestAt = at1
			}
		}
		if ok12 {
			h12v = supR(h12, 1)
		}
		if ok24 {
			h24v = supR(h24, 1)
			sum24 += h24
			measured24++
			if maxName == "" || h24 > max24 {
				max24, maxName = h24, s.Name
			}
			if at24.After(latestAt) {
				latestAt = at24
			}
		}
		if ok72 {
			h72v = supR(h72, 1)
		}
		cl, cl12 := "缺测", "缺测"
		if ok24 {
			cl = hydRainClass24(h24)
			cls[cl]++
		}
		if ok12 {
			cl12 = hydRainClass12(h12)
			cls12[cl12]++
		}
		u := child(s.OrgPath)
		agg := units[u]
		if agg == nil {
			agg = &t29hy1UnitRain{}
			units[u] = agg
			order = append(order, u)
		}
		agg.n++
		if ok24 {
			agg.measured++
			agg.sum24 += h24
		}
		row := gin.H{"id": s.ID, "code": s.Code, "name": s.Name, "kind": s.Kind, "unit": u, "lng": s.Lng, "lat": s.Lat,
			"h1": h1v, "h12": h12v, "h24": h24v, "h72": h72v, "f24": f24v,
			"class": cl, "class12": cl12, "class24": cl,
			"color": hydRainColorOf(cl), "color12": hydRainColorOf(cl12), "color24": hydRainColorOf(cl)}
		if ok1 || ok12 || ok24 || ok72 {
			at := at1
			if ok24 {
				at = at24
			}
			t29hy1Mark(row, hydSourceMeasured, hydQualityGood, &at, false)
		} else {
			t29hy1Mark(row, t29hy1SourceMissing, hydQualityMissing, nil, false)
		}
		row["forecastSource"], row["forecastQuality"], row["forecastCollectedAt"] = t29hy1SourceMissing, hydQualityMissing, nil
		row["forecastDemo"], row["forecastAsOf"] = false, nil
		list = append(list, row)
		if ok24 && h24 >= 25 {
			level := "orange"
			if h24 >= 50 {
				level = "red"
			}
			alarm := gin.H{"level": level, "v": supR(h24, 1), "text": fmt.Sprintf("%s 24h 实测降雨 %.1f mm（%s）", s.Name, h24, cl)}
			t29hy1Mark(alarm, hydSourceMeasured, hydQualityGood, &at24, false)
			alarms = append(alarms, alarm)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return t29hy1RainDesc(list[i], list[j], "h24") })
	sort.SliceStable(alarms, func(i, j int) bool { return alarms[i]["v"].(float64) > alarms[j]["v"].(float64) })
	if len(alarms) > 8 {
		alarms = alarms[:8]
	}
	byUnit := make([]gin.H, 0, len(order))
	for _, name := range order {
		agg := units[name]
		item := gin.H{"name": name, "n": agg.n, "h24": nil, "f24": nil}
		if agg.measured > 0 {
			item["h24"] = supR(agg.sum24/float64(agg.measured), 2)
			t29hy1Mark(item, hydSourceMeasured, hydQualityGood, nil, false)
		} else {
			t29hy1Mark(item, t29hy1SourceMissing, hydQualityMissing, nil, false)
		}
		item["forecastSource"], item["forecastQuality"], item["forecastAsOf"], item["forecastDemo"] = t29hy1SourceMissing, hydQualityMissing, nil, false
		byUnit = append(byUnit, item)
	}
	end := now.Truncate(time.Hour)
	trend := make([]gin.H, 0, 72)
	for i := -47; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		point := gin.H{"ts": t.UnixMilli(), "fc": i > 0, "rain": nil, "cum": nil}
		t29hy1Mark(point, t29hy1SourceMissing, hydQualityMissing, nil, false)
		trend = append(trend, point)
	}
	classes := []gin.H{}
	classes12 := []gin.H{}
	for _, k := range hydRainClasses {
		classes = append(classes, gin.H{"k": k, "n": cls[k], "color": hydRainColorOf(k)})
		classes12 = append(classes12, gin.H{"k": k, "n": cls12[k], "color": hydRainColorOf(k)})
	}
	var avg24Value, max24Value, maxNameValue any
	quality := hydQualityMissing
	var collectedAt *time.Time
	src := t29hy1SourceMissing
	if measured24 > 0 {
		avg24Value = supR(sum24/float64(measured24), 1)
		max24Value = supR(max24, 1)
		maxNameValue = maxName
		quality = hydQualityGood
		collectedAt = &latestAt
		src = hydSourceMeasured
	}
	kpi := gin.H{"stations": len(sts), "raining": raining, "avg24": avg24Value, "max24": max24Value, "maxName": maxNameValue,
		"avgF24": nil, "maxF24": nil, "alarms": len(alarms),
		"rainSource": src, "forecastSource": t29hy1SourceMissing}
	if measuredH1 > 0 {
		kpi["rainingSource"] = hydSourceMeasured
	} else {
		kpi["rainingSource"] = t29hy1SourceMissing
	}
	t29hy1Mark(kpi, src, quality, collectedAt, false)
	out := gin.H{
		"kpi": kpi, "stations": list, "classes": classes, "classes12": classes12, "trend": trend, "alarms": alarms,
		"byUnit": byUnit, "groupBy": supGroupLabel(sc.Org), "rainStandard": hydRainStandard, "rainColors": hydRainColor,
	}
	t29hy1Mark(out, src, quality, collectedAt, false)
	hydDemoApplyRainOverview(h.DB, sts, now, out)
	resp.OK(c, out)
}

func (h *H) hydStationSeries(c *gin.Context) {
	var s HydStation
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&s); s.ID == 0 {
		resp.Fail(c, 404, "测站不存在或无权访问")
		return
	}
	end := time.Now().Truncate(time.Hour)
	latest := t29hy1LoadLatest(h.DB, []uint{s.PlantID}, t29hy1RainCodes(s.Code), end)
	h1, at, ok := t29hy1Pick(latest, s.PlantID, s.Code, s.Code+":h1")
	pts := []gin.H{}
	for i := -71; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		point := gin.H{"ts": t.UnixMilli(), "rain": nil, "cum": nil, "fc": i > 0}
		if ok && i == 0 {
			point["rain"] = supR(h1, 1)
			t29hy1Mark(point, hydSourceMeasured, hydQualityGood, &at, false)
		} else {
			t29hy1Mark(point, t29hy1SourceMissing, hydQualityMissing, nil, false)
		}
		pts = append(pts, point)
	}
	out := gin.H{"station": s, "series": pts}
	t29hy1Mark(out, t29hy1SourceMissing, hydQualityMissing, nil, false)
	resp.OK(c, out)
}

// ---------------- 水库闸泵 ----------------

func hydResState(r HydReservoir, lvl float64) string {
	switch {
	case lvl > r.Design:
		return "超设计"
	case lvl > r.FloodLimit:
		return "超汛限"
	case lvl > r.FloodLimit-0.3:
		return "临近汛限"
	}
	return "正常"
}

func hydGateState(g HydGate, on int) string {
	switch {
	case g.Status == "fault":
		return "故障"
	case on > 0:
		return "运行"
	case g.Status == "maint":
		return "检修"
	}
	return "备用"
}

func (h *H) hydReservoirOverview(c *gin.Context) {
	sc := mw.Get(c)
	in := hydPlantScope(c)
	var rs []HydReservoir
	h.DB.Scopes(in).Order("id").Find(&rs)
	var gs []HydGate
	h.DB.Scopes(in).Order("id").Find(&gs)
	ids := []uint{}
	for _, r := range rs {
		ids = append(ids, r.StationID)
	}
	for _, g := range gs {
		ids = append(ids, g.StationID)
	}
	stm := h.hydScopedStationMap(c, ids)
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	var grp hydGroup
	res := []gin.H{}
	capSum, stoSum, inSum, outSum := 0.0, 0.0, 0.0, 0.0
	over := 0
	scales := map[string]int{}
	for _, r := range rs {
		lvl, inf, outf, sto := hydResAt(r, stm[r.StationID], now)
		st := hydResState(r, lvl)
		if lvl > r.FloodLimit {
			over++
		}
		capSum += r.Capacity
		stoSum += sto
		inSum += inf
		outSum += outf
		scales[r.Scale]++
		u := child(r.OrgPath)
		grp.add(u, "capacity", r.Capacity)
		grp.add(u, "storage", sto)
		row := gin.H{"id": r.ID, "code": r.Code, "name": r.Name, "scale": r.Scale, "unit": u, "lng": r.Lng, "lat": r.Lat,
			"level": lvl, "floodLimit": r.FloodLimit, "normal": r.Normal, "design": r.Design, "inflow": inf, "outflow": outf,
			"storage": sto, "capacity": r.Capacity, "rate": supR(sto/math.Max(r.Capacity, 1)*100, 1), "gap": supR(lvl-r.FloodLimit, 2), "state": st}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		res = append(res, row)
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i]["gap"].(float64) > res[j]["gap"].(float64) })
	gates := []gin.H{}
	running, fault, units, unitsOn := 0, 0, 0, 0
	pump := 0.0
	for _, g := range gs {
		inner, outer, on, flow := hydGateAt(g, stm[g.StationID], now)
		st := hydGateState(g, on)
		if on > 0 {
			running++
		}
		if g.Status == "fault" {
			fault++
		}
		units += g.Units
		unitsOn += on
		pump += flow
		u := child(g.OrgPath)
		grp.add(u, "flow", flow)
		row := gin.H{"id": g.ID, "code": g.Code, "name": g.Name, "kind": g.Kind, "river": g.River, "unit": u, "lng": g.Lng, "lat": g.Lat,
			"units": g.Units, "on": on, "capFlow": g.CapFlow, "flow": flow, "inner": inner, "outer": outer, "target": g.Target, "state": st}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		gates = append(gates, row)
	}
	sort.SliceStable(gates, func(i, j int) bool { return gates[i]["flow"].(float64) > gates[j]["flow"].(float64) })
	// 合计入库/出库流量：过去 48h + 未来 24h 推演
	end := now.Truncate(time.Hour)
	trend := []gin.H{}
	for i := -47; i <= 24; i += 2 {
		t := end.Add(time.Duration(i) * time.Hour)
		a, b, s := 0.0, 0.0, 0.0
		for _, r := range rs {
			_, inf, outf, sto := hydResAt(r, stm[r.StationID], t)
			a += inf
			b += outf
			s += sto
		}
		point := gin.H{"ts": t.UnixMilli(), "fc": i > 0}
		if len(rs) == 0 {
			point["inflow"], point["outflow"], point["storage"] = nil, nil, nil
			source := hydSourceSimulated
			if i > 0 {
				source = hydSourceEstimated
			}
			hydSetQuality(point, source, hydQualityMissing, nil)
		} else {
			point["inflow"], point["outflow"], point["storage"] = supR(a, 1), supR(b, 1), supR(s/1e4, 3)
			hydSetPointQuality(point, i > 0, t, now)
		}
		trend = append(trend, point)
	}
	sc2 := []gin.H{}
	for _, k := range []string{"中型", "小(1)型", "小(2)型"} {
		sc2 = append(sc2, gin.H{"k": k, "n": scales[k]})
	}
	var capacityValue, storageValue, rateValue, inflowValue, outflowValue, pumpValue any = supR(capSum, 0), supR(stoSum, 0), supR(stoSum/math.Max(capSum, 1)*100, 1), supR(inSum, 1), supR(outSum, 1), supR(pump, 1)
	if len(rs) == 0 {
		capacityValue, storageValue, rateValue, inflowValue, outflowValue = nil, nil, nil, nil, nil
	}
	if len(gs) == 0 {
		pumpValue = nil
	}
	quality, collectedAt := hydQualityGood, &now
	if len(rs)+len(gs) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	kpi := gin.H{"reservoirs": len(rs), "capacity": capacityValue, "storage": storageValue, "rate": rateValue,
		"overLimit": over, "inflow": inflowValue, "outflow": outflowValue, "gates": len(gs), "running": running, "fault": fault,
		"units": units, "unitsOn": unitsOn, "pump": pumpValue}
	out := gin.H{
		"kpi": kpi, "reservoirs": res, "gates": gates, "scales": sc2, "trend": trend, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	demo := quality != hydQualityMissing
	t29hy1Stamp(out, demo, collectedAt)
	t29hy1Stamp(kpi, demo, collectedAt)
	for _, row := range res {
		t29hy1Stamp(row, true, &now)
	}
	for _, row := range gates {
		t29hy1Stamp(row, true, &now)
	}
	for _, point := range trend {
		if point["quality"] == hydQualityMissing {
			t29hy1Stamp(point, false, nil)
		} else {
			t29hy1Stamp(point, true, &now)
		}
	}
	hydDemoApplyReservoirOverview(h.DB, rs, gs, now, out)
	resp.OK(c, out)
}

func (h *H) hydReservoirSeries(c *gin.Context) {
	var r HydReservoir
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&r); r.ID == 0 {
		resp.Fail(c, 404, "水库不存在或无权访问")
		return
	}
	st := h.hydScopedStationMap(c, []uint{r.StationID})[r.StationID]
	end := time.Now().Truncate(time.Hour)
	pts := []gin.H{}
	for i := -71; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		lvl, inf, outf, sto := hydResAt(r, st, t)
		point := gin.H{"ts": t.UnixMilli(), "level": lvl, "inflow": inf, "outflow": outf, "storage": sto, "rain": nil, "fc": i > 0}
		hydSetQuality(point, hydSourceSimulated, hydQualityGood, &t)
		t29hy1Stamp(point, true, &t)
		point["rainSource"], point["rainQuality"], point["rainAsOf"], point["rainDemo"] = t29hy1SourceMissing, hydQualityMissing, nil, false
		pts = append(pts, point)
	}
	out := gin.H{"reservoir": r, "station": st.Name, "series": pts}
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &end)
	t29hy1Stamp(out, true, &end)
	resp.OK(c, out)
}

// ---------------- 堤防河湖 ----------------

func hydLeveeState(l HydLevee, lvl float64) string {
	switch {
	case lvl > l.Guard:
		return "超保证"
	case lvl > l.Warn:
		return "超警戒"
	case lvl > l.Warn-0.2:
		return "接近警戒"
	}
	return "正常"
}

func hydPatrolDays(date string, now time.Time) int {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return 99
	}
	return int(supToday().Sub(t).Hours() / 24)
}

func (h *H) hydLeveeOverview(c *gin.Context) {
	sc := mw.Get(c)
	in := hydPlantScope(c)
	var ls []HydLevee
	h.DB.Scopes(in).Order("id").Find(&ls)
	ids := []uint{}
	for _, l := range ls {
		ids = append(ids, l.StationID)
	}
	stm := h.hydScopedStationMap(c, ids)
	// 未销号险情按堤段计数
	var open []struct {
		LeveeID uint
		N       int64
	}
	h.DB.Model(&HydHazard{}).Scopes(in).Where("status <> ?", "closed").Select("levee_id, count(*) as n").Group("levee_id").Scan(&open)
	openBy := map[uint]int64{}
	openSum := int64(0)
	for _, o := range open {
		openBy[o.LeveeID] = o.N
		openSum += o.N
	}
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	var grp hydGroup
	list := []gin.H{}
	length, risk := 0.0, 0
	overWarn, overGuard, overdue := 0, 0, 0
	for _, l := range ls {
		st := stm[l.StationID]
		lvl := hydLeveeAt(l, st, now)
		state := hydLeveeState(l, lvl)
		if lvl > l.Guard {
			overGuard++
		} else if lvl > l.Warn {
			overWarn++
		}
		pd := hydPatrolDays(l.LastPatrol, now)
		if pd > 7 {
			overdue++
		}
		length += l.LengthKm
		risk += l.RiskPoints
		u := child(l.OrgPath)
		grp.add(u, "length", l.LengthKm)
		grp.add(u, "open", float64(openBy[l.ID]))
		grp.add(u, "risk", float64(l.RiskPoints))
		row := gin.H{"id": l.ID, "code": l.Code, "name": l.Name, "river": l.River, "grade": l.Grade, "lengthKm": l.LengthKm, "unit": u,
			"level": lvl, "f24": nil, "warn": l.Warn, "guard": l.Guard, "crest": l.Crest, "gap": supR(lvl-l.Warn, 2), "state": state,
			"riskPoints": l.RiskPoints, "open": openBy[l.ID], "lastPatrol": l.LastPatrol, "patrolDays": pd,
			"lng": l.Lng, "lat": l.Lat, "lng2": l.Lng2, "lat2": l.Lat2}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		t29hy1Stamp(row, true, &now)
		row["forecastSource"], row["forecastQuality"], row["forecastCollectedAt"] = t29hy1SourceMissing, hydQualityMissing, nil
		row["forecastDemo"], row["forecastAsOf"] = false, nil
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i]["gap"].(float64) > list[j]["gap"].(float64) })
	var kinds, status []supKV
	h.DB.Model(&HydHazard{}).Scopes(in).Select("kind as k, count(*) as n").Group("kind").Scan(&kinds)
	h.DB.Model(&HydHazard{}).Scopes(in).Select("status as k, count(*) as n").Group("status").Scan(&status)
	// 近 30 日险情发现数
	from := supToday().AddDate(0, 0, -29)
	var recent []HydHazard
	h.DB.Scopes(in).Where("created_at >= ?", from).Select("id", "created_at").Find(&recent)
	cnt := map[string]int{}
	for _, x := range recent {
		cnt[x.CreatedAt.In(time.Local).Format("01-02")]++
	}
	daily := []gin.H{}
	for k := 0; k < 30; k++ {
		d := from.AddDate(0, 0, k).Format("01-02")
		daily = append(daily, gin.H{"date": d, "n": cnt[d]})
	}
	var lengthValue any = supR(length, 1)
	quality, collectedAt := hydQualityGood, &now
	if len(ls) == 0 {
		lengthValue, quality, collectedAt = nil, hydQualityMissing, nil
	}
	kpi := gin.H{"levees": len(ls), "length": lengthValue, "overWarn": overWarn, "overGuard": overGuard, "risk": risk,
		"open": openSum, "overdue": overdue}
	out := gin.H{
		"kpi": kpi, "levees": list, "kinds": kinds, "status": status, "daily": daily, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
		"hazKinds": hydHazKinds, "hazGrades": hydGrades,
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	demo := quality != hydQualityMissing
	t29hy1Stamp(out, demo, collectedAt)
	t29hy1Stamp(kpi, demo, collectedAt)
	hydDemoApplyLeveeOverview(h.DB, ls, now, out)
	resp.OK(c, out)
}

func (h *H) hydLeveeSeries(c *gin.Context) {
	var l HydLevee
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&l); l.ID == 0 {
		resp.Fail(c, 404, "堤段不存在或无权访问")
		return
	}
	st := h.hydScopedStationMap(c, []uint{l.StationID})[l.StationID]
	end := time.Now().Truncate(time.Hour)
	pts := []gin.H{}
	for i := -71; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		point := gin.H{"ts": t.UnixMilli(), "level": hydLeveeAt(l, st, t), "rain": nil, "fc": i > 0}
		hydSetQuality(point, hydSourceSimulated, hydQualityGood, &t)
		t29hy1Stamp(point, true, &t)
		point["rainSource"], point["rainQuality"], point["rainAsOf"], point["rainDemo"] = t29hy1SourceMissing, hydQualityMissing, nil, false
		pts = append(pts, point)
	}
	var hz []HydHazard
	h.DB.Scopes(hydPlantScope(c)).Where("levee_id = ?", l.ID).Order("id desc").Limit(5).Find(&hz)
	out := gin.H{"levee": l, "station": st.Name, "series": pts, "hazards": hz}
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &end)
	t29hy1Stamp(out, true, &end)
	resp.OK(c, out)
}

func (h *H) hydHazards(c *gin.Context) {
	q := h.DB.Model(&HydHazard{}).Scopes(hydPlantScope(c))
	switch s := c.Query("status"); s {
	case "":
	case "open":
		q = q.Where("status IN ?", []string{"reported", "handling"})
	default:
		q = q.Where("status = ?", s)
	}
	if id := c.Query("leveeId"); id != "" {
		q = q.Where("levee_id = ?", id)
	}
	var total int64
	q.Count(&total)
	page, size := supPage(c, 8)
	var rows []HydHazard
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) hydHazardCreate(c *gin.Context) {
	if !hydCaps(h, c)["hazReport"] {
		resp.Fail(c, 403, "当前角色不能上报险情（"+supLevelName[supLevel(c)]+"）")
		return
	}
	var in struct {
		LeveeID  uint   `json:"leveeId"`
		Kind     string `json:"kind"`
		Location string `json:"location"`
		Grade    string `json:"grade"`
		Remark   string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || in.LeveeID == 0 || !hydIn(hydHazKinds, in.Kind) || len([]rune(in.Location)) > 32 || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.Grade == "" {
		in.Grade = "一般"
	}
	if !hydIn(hydGrades, in.Grade) {
		resp.Fail(c, 400, "险情等级错误")
		return
	}
	var l HydLevee
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", in.LeveeID).Limit(1).Find(&l); l.ID == 0 {
		resp.Fail(c, 403, "堤段不在权限范围内")
		return
	}
	if strings.TrimSpace(in.Location) == "" {
		in.Location = "待定位"
	}
	if strings.TrimSpace(in.Remark) == "" {
		in.Remark = "巡堤查险发现"
	}
	now := time.Now()
	user := supUserName(h, c)
	o := HydHazard{SupOrgRef: l.SupOrgRef, Code: supCode("XQ"), LeveeID: l.ID, LeveeName: l.Name, Kind: in.Kind, Location: in.Location,
		Grade: in.Grade, Status: "reported", Remark: in.Remark, Reporter: user, LastBy: user, LastAt: &now}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&o).Error; err != nil {
			return err
		}
		// 上报即视为一次巡查，刷新堤段最近巡查日期
		return tx.Model(&HydLevee{}).Scopes(hydPlantScope(c)).Where("id = ?", l.ID).Update("last_patrol", now.Format("2006-01-02")).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, o)
}

// hydHazFlow 险情流转：目标状态 → 所需能力
var hydHazFlow = map[string]map[string]string{
	"reported": {"handling": "hazHandle"},
	"handling": {"closed": "hazClose"},
}

func (h *H) hydHazardUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
		Remark string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	var o HydHazard
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, 404, "险情不存在或无权访问")
		return
	}
	cp, ok := hydHazFlow[o.Status][in.Status]
	if !ok {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", o.Status, in.Status))
		return
	}
	if !hydCaps(h, c)[cp] {
		resp.Fail(c, 403, "当前角色无此操作权限（"+supLevelName[supLevel(c)]+"）")
		return
	}
	now := time.Now()
	user := supUserName(h, c)
	upd := map[string]any{"status": in.Status, "last_by": user, "last_at": now}
	if in.Status == "handling" {
		upd["handler"] = user
	} else {
		upd["closer"] = user
	}
	if strings.TrimSpace(in.Remark) != "" {
		upd["remark"] = hydAppendRemark(o.Remark, in.Remark)
	}
	res := h.DB.Model(&HydHazard{}).Scopes(hydPlantScope(c)).Where("id = ? AND status = ?", o.ID, o.Status).Updates(upd)
	if res.Error != nil {
		resp.Fail(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, 409, "险情状态已变化，请刷新")
		return
	}
	h.DB.Model(&HydHazard{}).Scopes(hydPlantScope(c)).Limit(1).Find(&o, o.ID)
	resp.OK(c, o)
}

// ---------------- 防汛调度 ----------------

// hydFloodView 当前视角相关的应急响应：本级及上级（覆盖本视角）、下级（本视角子树内）
func (h *H) hydFloodView(c *gin.Context) []HydFloodResponse {
	var rs []HydFloodResponse
	h.DB.Model(&HydFloodResponse{}).Scopes(hydFloodResponseScope(h, c)).
		Order("status asc, id desc").Limit(30).Find(&rs)
	return rs
}

func (h *H) hydFloodOverview(c *gin.Context) {
	sc := mw.Get(c)
	in := hydPlantScope(c)
	lv := supLevel(c)
	caps := hydCaps(h, c)
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	var grp hydGroup

	// 雨情与水位只认 iot_point_latest 的合格实测。公式雨量和模拟水位不进入告警，也不能单独确认应急响应。
	var sts []HydStation
	h.DB.Scopes(in).Order("id").Find(&sts)
	var rs []HydReservoir
	h.DB.Scopes(in).Find(&rs)
	var ls []HydLevee
	h.DB.Scopes(in).Find(&ls)
	var gs []HydGate
	h.DB.Scopes(in).Find(&gs)
	ids := []uint{}
	plantSeen := map[uint]bool{}
	plantIDs := []uint{}
	addPlant := func(id uint) {
		if id > 0 && !plantSeen[id] {
			plantSeen[id] = true
			plantIDs = append(plantIDs, id)
		}
	}
	codes := []string{}
	for _, s := range sts {
		addPlant(s.PlantID)
		codes = append(codes, t29hy1RainCodes(s.Code)...)
	}
	for _, r := range rs {
		addPlant(r.PlantID)
		ids = append(ids, r.StationID)
	}
	for _, l := range ls {
		addPlant(l.PlantID)
		ids = append(ids, l.StationID)
	}
	for _, g := range gs {
		addPlant(g.PlantID)
		ids = append(ids, g.StationID)
	}
	stm := h.hydScopedStationMap(c, ids)
	for _, r := range rs {
		codes = append(codes, t29hy1LevelCodes(r.Code, stm[r.StationID].Code)...)
	}
	for _, l := range ls {
		codes = append(codes, t29hy1LevelCodes(l.Code, stm[l.StationID].Code)...)
	}
	latest := t29hy1LoadLatest(h.DB, plantIDs, codes, now)
	unitRain := map[string]*t29hy1UnitRain{}
	h24Max, h12Max := 0.0, 0.0
	h24N, h12N := 0, 0
	for _, s := range sts {
		u := child(s.OrgPath)
		grp.add(u, "n", 1)
		agg := unitRain[u]
		if agg == nil {
			agg = &t29hy1UnitRain{}
			unitRain[u] = agg
		}
		if h24, _, ok := t29hy1Pick(latest, s.PlantID, s.Code+":h24"); ok {
			h24Max = math.Max(h24Max, h24)
			h24N++
			agg.measured++
			agg.sum24 += h24
		}
		if h12, _, ok := t29hy1Pick(latest, s.PlantID, s.Code+":h12"); ok {
			h12Max = math.Max(h12Max, h12)
			h12N++
		}
	}
	overLimit, overWarn, overGuard := 0, 0, 0
	measuredRes, measuredLevee := 0, 0
	hot := []gin.H{}
	for _, r := range rs {
		st := stm[r.StationID]
		lvl, at, ok := t29hy1Pick(latest, r.PlantID, t29hy1LevelCodes(r.Code, st.Code)...)
		if !ok {
			continue
		}
		measuredRes++
		if lvl > r.FloodLimit {
			overLimit++
			grp.add(child(r.OrgPath), "risk", 1)
			row := gin.H{"kind": "水库", "name": r.Name, "v": supR(lvl, 2), "ref": r.FloodLimit, "gap": supR(lvl-r.FloodLimit, 2), "text": "超汛限"}
			t29hy1Mark(row, hydSourceMeasured, hydQualityGood, &at, false)
			hot = append(hot, row)
		}
	}
	for _, l := range ls {
		st := stm[l.StationID]
		lvl, at, ok := t29hy1Pick(latest, l.PlantID, t29hy1LevelCodes(l.Code, st.Code)...)
		if !ok {
			continue
		}
		measuredLevee++
		if lvl > l.Warn {
			text := "超警戒"
			if lvl > l.Guard {
				overGuard++
				text = "超保证"
			} else {
				overWarn++
			}
			grp.add(child(l.OrgPath), "risk", 1)
			row := gin.H{"kind": "堤防", "name": l.Name, "v": supR(lvl, 2), "ref": l.Warn, "gap": supR(lvl-l.Warn, 2), "text": text}
			t29hy1Mark(row, hydSourceMeasured, hydQualityGood, &at, false)
			hot = append(hot, row)
		}
	}
	sort.SliceStable(hot, func(i, j int) bool { return hot[i]["gap"].(float64) > hot[j]["gap"].(float64) })
	if len(hot) > 8 {
		hot = hot[:8]
	}
	pumpOn, pumpFlow := 0, 0.0
	for _, g := range gs {
		_, _, on, flow := hydGateAt(g, stm[g.StationID], now)
		if on > 0 {
			pumpOn++
		}
		pumpFlow += flow
	}
	sug := 0
	if h24N > 0 || overLimit+overWarn+overGuard > 0 {
		sug = hydSuggest(0, h24Max, overLimit, overWarn, overGuard)
	}
	cl12, cl24 := "缺测", "缺测"
	if h12N > 0 {
		cl12 = hydRainClass12(h12Max)
	}
	if h24N > 0 {
		cl24 = hydRainClass24(h24Max)
	}
	reasons := []string{"未来 24h 没有气象预报报文，预报雨量缺测，不用雨量函数外推。"}
	if h24N > 0 {
		reasons = append(reasons, fmt.Sprintf("近 24h 最大实测雨量 %.1f mm（%s）", h24Max, cl24))
	} else {
		reasons = append(reasons, "近 24h 雨量缺测。")
	}
	if measuredRes == 0 && measuredLevee == 0 {
		reasons = append(reasons, "水库与堤防水位缺测。模拟水位不能单独确认应急响应。")
	} else {
		reasons = append(reasons, fmt.Sprintf("实测水位超汛限 %d 座，超警戒 %d 段、超保证 %d 段。未接入实测的对象不计入。", overLimit, overWarn, overGuard))
	}
	reasons = append(reasons, fmt.Sprintf("闸站泵站运行按演示推算 %d/%d 座，抽排流量 %.1f m³/s，不作为应急确认依据。", pumpOn, len(gs), pumpFlow))
	sugName := "不启动"
	if sug > 0 {
		sugName = hydLvName[sug] + "应急响应"
	}
	byUnit := grp.list()
	for _, item := range byUnit {
		name, _ := item["name"].(string)
		agg := unitRain[name]
		item["f24"] = nil
		if agg != nil && agg.measured > 0 {
			item["h24"] = supR(agg.sum24/float64(agg.measured), 2)
			t29hy1Mark(item, hydSourceMeasured, hydQualityGood, &now, false)
		} else {
			item["h24"] = nil
			t29hy1Mark(item, t29hy1SourceMissing, hydQualityMissing, nil, false)
		}
		item["forecastSource"], item["forecastDemo"], item["forecastAsOf"] = t29hy1SourceMissing, false, nil
	}
	var h24MaxV, h12MaxV any
	if h24N > 0 {
		h24MaxV = supR(h24Max, 1)
	}
	if h12N > 0 {
		h12MaxV = supR(h12Max, 1)
	}
	var overLimitV, overWarnV, overGuardV any = 0, 0, 0
	if len(rs) > 0 && measuredRes == 0 {
		overLimitV = nil
	} else if len(rs) > 0 {
		overLimitV = overLimit
	}
	if len(ls) > 0 && measuredLevee == 0 {
		overWarnV, overGuardV = nil, nil
	} else if len(ls) > 0 {
		overWarnV, overGuardV = overWarn, overGuard
	}
	h12Row := gin.H{"mm": h12MaxV, "class": cl12, "color": hydRainColorOf(cl12)}
	h24Row := gin.H{"mm": h24MaxV, "class": cl24, "color": hydRainColorOf(cl24)}
	f24Row := gin.H{"mm": nil, "class": "缺测", "color": hydRainColorOf("缺测")}
	if h12N > 0 {
		t29hy1Mark(h12Row, hydSourceMeasured, hydQualityGood, &now, false)
	} else {
		t29hy1Mark(h12Row, t29hy1SourceMissing, hydQualityMissing, nil, false)
	}
	if h24N > 0 {
		t29hy1Mark(h24Row, hydSourceMeasured, hydQualityGood, &now, false)
	} else {
		t29hy1Mark(h24Row, t29hy1SourceMissing, hydQualityMissing, nil, false)
	}
	t29hy1Mark(f24Row, t29hy1SourceMissing, hydQualityMissing, nil, false)
	suggest := gin.H{"level": sug, "name": sugName, "reasons": reasons, "action": hydLvAction[sug]}
	if h24N == 0 && overLimit+overWarn+overGuard == 0 {
		t29hy1Mark(suggest, t29hy1SourceMissing, hydQualityMissing, nil, false)
	} else {
		t29hy1Mark(suggest, hydSourceMeasured, hydQualityGood, &now, false)
	}
	measuredLevel := measuredRes+measuredLevee > 0

	// 应急响应
	rsp := h.hydFloodView(c)
	curLv, lower := 0, 0
	var selfActive *HydFloodResponse
	respIDs := []uint{}
	list := []gin.H{}
	for i := range rsp {
		x := rsp[i]
		respIDs = append(respIDs, x.ID)
		rel := "lower"
		if x.OrgPath == sc.Org.Path {
			rel = "self"
		} else if strings.HasPrefix(sc.Org.Path, x.OrgPath) {
			rel = "upper"
		}
		active := x.Status == "active"
		if active && rel != "lower" && (curLv == 0 || x.Level < curLv) {
			curLv = x.Level
		}
		if active && rel == "lower" {
			lower++
		}
		if active && rel == "self" {
			selfActive = &rsp[i]
		}
		// 可调整：在用户权限根子树内、启动人级别不高于当前用户、具备审批能力；涉及Ⅱ/Ⅰ级须集团级
		canAdj := active && caps["floodLaunch"] && strings.HasPrefix(x.OrgPath, sc.RootPath) && lv >= x.LaunchLv && hydFloodCanWrite(h.DB, c, x.OrgPath)
		list = append(list, gin.H{"id": x.ID, "code": x.Code, "orgName": x.OrgName, "level": x.Level, "levelName": hydLvName[x.Level],
			"status": x.Status, "reason": x.Reason, "launcher": x.Launcher, "launchLv": x.LaunchLv, "liftedBy": x.LiftedBy, "liftedAt": x.LiftedAt,
			"createdAt": x.CreatedAt, "rel": rel, "canAdjust": canAdj, "canHigh": caps["floodHigh"]})
	}
	var logs []HydFloodLog
	if len(respIDs) > 0 {
		h.DB.Where("response_id IN ?", respIDs).Order("id desc").Limit(12).Find(&logs)
	}
	codeOf := map[uint]string{}
	for _, x := range rsp {
		codeOf[x.ID] = x.OrgName
	}
	logOut := []gin.H{}
	for _, l := range logs {
		logOut = append(logOut, gin.H{"id": l.ID, "org": codeOf[l.ResponseID], "action": l.Action, "fromLv": l.FromLv, "toLv": l.ToLv,
			"by": l.By, "reason": l.Reason, "at": l.CreatedAt})
	}

	// 队伍物资
	var rsc []supKV
	var qty []struct {
		Kind string
		Unit string
		Q    float64
	}
	h.DB.Model(&HydResource{}).Scopes(in).Select("kind, unit, sum(qty) as q").Group("kind, unit").Scan(&qty)
	h.DB.Model(&HydResource{}).Scopes(in).Select("kind as k, count(*) as n").Group("kind").Scan(&rsc)
	cntOf := map[string]int64{}
	for _, x := range rsc {
		cntOf[x.K] = x.N
	}
	res := []gin.H{}
	for _, x := range qty {
		res = append(res, gin.H{"kind": x.Kind, "unit": x.Unit, "qty": supR(x.Q, 1), "sites": cntOf[x.Kind]})
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i]["kind"].(string) < res[j]["kind"].(string) })
	var sites []HydResource
	h.DB.Scopes(in).Order("id").Limit(300).Find(&sites)

	end := now.Truncate(time.Hour)
	trend := []gin.H{}
	for i := -23; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		point := gin.H{"ts": t.UnixMilli(), "rain": nil, "fc": i > 0}
		t29hy1Mark(point, t29hy1SourceMissing, hydQualityMissing, nil, false)
		trend = append(trend, point)
	}

	canLaunch := caps["floodLaunch"] && sc.Org.Type != "plant" && selfActive == nil && hydFloodCanWrite(h.DB, c, sc.Org.Path)
	curName := "未启动"
	if curLv > 0 {
		curName = hydLvName[curLv] + "应急响应"
	}
	var pumpValue any = supR(pumpFlow, 1)
	if len(gs) == 0 {
		pumpValue = nil
	}
	kpi := gin.H{"curLv": curLv, "curName": curName, "lower": lower, "f24Max": nil, "f24Avg": nil, "h24Max": h24MaxV, "h12Max": h12MaxV,
		"overLimit": overLimitV, "overWarn": overWarnV, "overGuard": overGuardV, "pumpOn": pumpOn, "gates": len(gs), "pumpFlow": pumpValue}
	switch {
	case len(gs) > 0:
		t29hy1Stamp(kpi, true, &now)
	case h24N > 0 || measuredRes+measuredLevee > 0:
		t29hy1Stamp(kpi, false, &now)
	default:
		t29hy1Stamp(kpi, false, nil)
	}
	out := gin.H{
		"kpi":       kpi,
		"rainClass": gin.H{"standard": hydRainStandard, "h12": h12Row, "h24": h24Row, "f24": f24Row},
		"suggest":   suggest,
		"responses": list, "logs": logOut, "hot": hot, "resources": res, "sites": sites, "trend": trend,
		"byUnit": byUnit, "groupBy": supGroupLabel(sc.Org),
		"view": gin.H{"org": sc.Org.Name, "type": sc.Org.Type, "canLaunch": canLaunch && t29hy1CanConfirmEmergency(measuredLevel), "canExercise": caps["floodLaunch"] && sc.Org.Type != "plant",
			"launchBlockReason": hydEmergencyBlockReason, "triggerSources": hydEmergencyTriggerSources(), "canHigh": caps["floodHigh"], "selfActive": selfActive != nil,
			"simulatedLevelConfirms": false},
	}
	if len(sts)+len(rs)+len(ls)+len(gs) == 0 {
		hydSetQuality(out, t29hy1SourceMissing, hydQualityMissing, nil)
		t29hy1Stamp(out, false, nil)
	} else {
		hydSetQuality(out, hydSourceSimulated, hydQualityGood, &now)
		t29hy1Stamp(out, true, &now)
	}
	hydDemoApplyFlood(h.DB, sts, rs, ls, gs, now, child, out)
	resp.OK(c, out)
}

func (h *H) hydFloodLaunch(c *gin.Context) {
	caps := hydCaps(h, c)
	if !caps["floodLaunch"] {
		resp.Fail(c, 403, "启动应急响应须区域级及以上（当前："+supLevelName[supLevel(c)]+"）")
		return
	}
	sc := mw.Get(c)
	if sc.Org.Type == "plant" {
		resp.Fail(c, 400, "应急响应须在区域或集团视角启动")
		return
	}
	var in struct {
		Level    int    `json:"level"`
		Reason   string `json:"reason"`
		Mode     string `json:"mode"`
		Exercise bool   `json:"exercise"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Level < 1 || in.Level > 4 || len([]rune(in.Reason)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.Level <= 2 && !caps["floodHigh"] {
		resp.Fail(c, 403, "启动Ⅱ级及以上应急响应须集团级")
		return
	}
	if !hydFloodCanWrite(h.DB, c, sc.Org.Path) {
		resp.Fail(c, 403, "当前视角的厂站不全在权限范围内，不能启动应急响应")
		return
	}
	responseScope := hydFloodResponseScope(h, c)
	if strings.TrimSpace(in.Reason) == "" {
		in.Reason = "根据汛情综合研判启动"
	}
	exercise := in.Exercise || strings.EqualFold(strings.TrimSpace(in.Mode), "exercise") || strings.TrimSpace(in.Mode) == "演练"
	if out, blockReason := hydEmergencyConfirmation(exercise, in.Level, sc.Org.Name, in.Reason, time.Now()); out != nil {
		resp.OK(c, out)
		return
	} else if blockReason != "" {
		resp.Fail(c, 409, blockReason)
		return
	}
	user := supUserName(h, c)
	o := HydFloodResponse{SupOrgRef: SupOrgRef{OrgPath: sc.Org.Path}, Code: supCode("FX"), OrgName: sc.Org.Name, Level: in.Level,
		Status: "active", Reason: in.Reason, Launcher: user, LaunchLv: supLevel(c)}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var n int64
		tx.Model(&HydFloodResponse{}).Scopes(responseScope).Where("org_path = ? AND status = ?", sc.Org.Path, "active").Count(&n)
		if n > 0 {
			return errHydConflict
		}
		if err := tx.Create(&o).Error; err != nil {
			return err
		}
		return tx.Create(&HydFloodLog{ResponseID: o.ID, Action: "launch", ToLv: in.Level, By: user, Reason: in.Reason}).Error
	})
	if errors.Is(err, errHydConflict) {
		resp.Fail(c, 409, "本级已有生效的应急响应，请调整级别或解除后再启动")
		return
	}
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, o)
}

func (h *H) hydFloodUpdate(c *gin.Context) {
	var in struct {
		Action string `json:"action"` // adjust|lift
		Level  int    `json:"level"`
		Reason string `json:"reason"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Action != "adjust" && in.Action != "lift") || len([]rune(in.Reason)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	sc := mw.Get(c)
	responseScope := hydFloodResponseScope(h, c)
	var o HydFloodResponse
	if h.DB.Model(&HydFloodResponse{}).Scopes(responseScope).Where("id = ? AND org_path LIKE ?", c.Param("id"), sc.RootPath+"%").Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, 404, "应急响应不存在或不在权限范围内")
		return
	}
	if !hydFloodCanWrite(h.DB, c, o.OrgPath) {
		resp.Fail(c, 403, "应急响应覆盖的厂站不全在权限范围内")
		return
	}
	if o.Status != "active" {
		resp.Fail(c, 400, "该应急响应已解除")
		return
	}
	lv := supLevel(c)
	if lv < o.LaunchLv {
		resp.Fail(c, 403, "上级启动的应急响应，下级不可调整")
		return
	}
	caps := hydCaps(h, c)
	user := supUserName(h, c)
	now := time.Now()
	upd := map[string]any{}
	lg := HydFloodLog{ResponseID: o.ID, FromLv: o.Level, By: user, Reason: strings.TrimSpace(in.Reason)}
	switch in.Action {
	case "adjust":
		if !caps["floodLaunch"] {
			resp.Fail(c, 403, "当前角色无此操作权限（"+supLevelName[lv]+"）")
			return
		}
		if in.Level < 1 || in.Level > 4 || in.Level == o.Level {
			resp.Fail(c, 400, "响应级别错误")
			return
		}
		if (in.Level <= 2 || o.Level <= 2) && !caps["floodHigh"] {
			resp.Fail(c, 403, "调整Ⅱ级及以上应急响应须集团级")
			return
		}
		lg.Action, lg.ToLv = "downgrade", in.Level
		if in.Level < o.Level {
			lg.Action = "upgrade"
		}
		upd["level"] = in.Level
	case "lift":
		if !caps["floodLift"] {
			resp.Fail(c, 403, "当前角色无此操作权限（"+supLevelName[lv]+"）")
			return
		}
		if o.Level <= 2 && !caps["floodHigh"] {
			resp.Fail(c, 403, "解除Ⅱ级及以上应急响应须集团级")
			return
		}
		lg.Action = "lift"
		upd["status"], upd["lifted_by"], upd["lifted_at"] = "lifted", user, now
	}
	if lg.Reason == "" {
		lg.Reason = map[string]string{"upgrade": "汛情发展，提升响应级别", "downgrade": "汛情缓和，降低响应级别", "lift": "汛情解除"}[lg.Action]
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&HydFloodResponse{}).Scopes(responseScope).Where("id = ? AND org_path LIKE ? AND status = ? AND level = ?", o.ID, sc.RootPath+"%", "active", o.Level).Updates(upd)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errHydConflict
		}
		return tx.Create(&lg).Error
	})
	if errors.Is(err, errHydConflict) {
		resp.Fail(c, 409, "应急响应状态已变化，请刷新")
		return
	}
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Model(&HydFloodResponse{}).Scopes(responseScope).Limit(1).Find(&o, o.ID)
	resp.OK(c, o)
}

// ---------------- 工程运行 ----------------

func (h *H) hydProjectOverview(c *gin.Context) {
	sc := mw.Get(c)
	var ps []HydProject
	h.DB.Scopes(hydPlantScope(c)).Order("id").Find(&ps)
	year := time.Now().Year()
	child := h.supChildNamer(sc.Org)
	var grp hydGroup
	kinds := map[string]int{}
	safety := map[int]int{}
	ages := []int{0, 0, 0, 0}
	plan, done, defects, due := 0, 0, 0, 0
	budget, used := 0.0, 0.0
	list := []gin.H{}
	for _, p := range ps {
		kinds[p.Kind]++
		safety[p.SafetyClass]++
		age := year - p.BuiltYear
		switch {
		case age < 20:
			ages[0]++
		case age < 40:
			ages[1]++
		case age < 60:
			ages[2]++
		default:
			ages[3]++
		}
		// 安全鉴定到期：水库、水闸 6 年一次，泵站、堤防 10 年一次（演示口径）
		cycle := 10
		if p.Kind == "水库" || p.Kind == "水闸" {
			cycle = 6
		}
		isDue := year-p.AppraisalYear >= cycle
		if isDue {
			due++
		}
		plan += p.InspectPlan
		done += p.InspectDone
		defects += p.Defects
		budget += p.Budget
		used += p.Used
		u := child(p.OrgPath)
		grp.add(u, "n", 1)
		grp.add(u, "plan", float64(p.InspectPlan))
		grp.add(u, "done", float64(p.InspectDone))
		grp.add(u, "defects", float64(p.Defects))
		grp.add(u, "budget", p.Budget)
		grp.add(u, "used", p.Used)
		score := float64((p.SafetyClass-1)*10+p.Defects*2+(p.InspectPlan-p.InspectDone)) + float64(age)/20
		if isDue {
			score += 5
		}
		list = append(list, gin.H{"id": p.ID, "code": p.Code, "name": p.Name, "kind": p.Kind, "grade": p.Grade, "unit": u, "builtYear": p.BuiltYear,
			"age": age, "safetyClass": p.SafetyClass, "appraisalYear": p.AppraisalYear, "due": isDue, "inspectPlan": p.InspectPlan,
			"inspectDone": p.InspectDone, "defects": p.Defects, "budget": p.Budget, "used": p.Used,
			"useRate": supR(p.Used/math.Max(p.Budget, 0.1)*100, 1), "score": supR(score, 1), "lng": p.Lng, "lat": p.Lat})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i]["score"].(float64) > list[j]["score"].(float64) })
	if len(list) > 40 {
		list = list[:40]
	}
	grp.avg("done", "plan", "inspectRate")
	grp.avg("used", "budget", "useRate")
	for _, x := range grp.m {
		x["inspectRate"] = x["inspectRate"].(float64) * 100
		x["useRate"] = x["useRate"].(float64) * 100
	}
	kindList := []gin.H{}
	for _, k := range []string{"水库", "水闸", "泵站", "堤防"} {
		kindList = append(kindList, gin.H{"k": k, "n": kinds[k]})
	}
	safeList := []gin.H{}
	for i, k := range []string{"一类", "二类", "三类"} {
		safeList = append(safeList, gin.H{"k": k, "n": safety[i+1]})
	}
	ageList := []gin.H{}
	for i, k := range []string{"20 年内", "20–40 年", "40–60 年", "60 年以上"} {
		ageList = append(ageList, gin.H{"k": k, "n": ages[i]})
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{"projects": len(ps), "class3": safety[3], "class2": safety[2], "due": due, "inspectPlan": plan, "inspectDone": done,
			"inspectRate": supR(float64(done)/math.Max(float64(plan), 1)*100, 1), "defects": defects, "budget": supR(budget, 1), "used": supR(used, 1),
			"useRate": supR(used/math.Max(budget, 0.1)*100, 1)},
		"projects": list, "kinds": kindList, "safety": safeList, "ages": ageList, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
	})
}

// ---------------- T29-HY1 雨情来源 ----------------

const (
	t29hy1SourceMissing = "missing"
	t29hy1LatestTable   = "iot_point_latest"
	t29hy1FreshLimit    = 15 * time.Minute
)

// t29hy1Hit 是一条能当实测使用的最新值。不合格的行不会进入这个结果。
type t29hy1Hit struct {
	Value float64
	At    time.Time
}

type t29hy1UnitRain struct {
	n, measured int
	sum24       float64
}

type t29hy1LatestRow struct {
	PlantID   uint       `gorm:"column:plant_id"`
	PointCode string     `gorm:"column:point_code"`
	Value     *float64   `gorm:"column:value"`
	Q         int        `gorm:"column:q"`
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    *time.Time `gorm:"column:recv_ts"`
	Source    string     `gorm:"column:source"`
}

// t29hy1Stamp 给响应补上 demo / isDemo / asOf。不改已有 source、quality、collectedAt。
func t29hy1Stamp(dst gin.H, demo bool, asOf *time.Time) {
	if dst == nil {
		return
	}
	dst["demo"] = demo
	dst["isDemo"] = demo
	if asOf != nil && !asOf.IsZero() {
		dst["asOf"] = asOf.UTC().Format(time.RFC3339Nano)
	} else {
		dst["asOf"] = nil
	}
	if _, ok := dst["quality"]; !ok {
		if demo {
			dst["quality"] = hydQualityGood
		} else {
			dst["quality"] = hydQualityMissing
		}
	}
}

// t29hy1Mark 写入统一来源，并带上 demo / quality / asOf。
func t29hy1Mark(dst gin.H, source, quality string, asOf *time.Time, demo bool) {
	hydSetQuality(dst, source, quality, asOf)
	t29hy1Stamp(dst, demo, asOf)
}

func t29hy1Key(plantID uint, code string) string {
	return fmt.Sprintf("%d\x00%s", plantID, code)
}

func t29hy1RainCodes(code string) []string {
	if code == "" {
		return nil
	}
	return []string{code, code + ":h1", code + ":h12", code + ":h24", code + ":h72"}
}

func t29hy1LevelCodes(code, stationCode string) []string {
	out := []string{}
	if code != "" {
		out = append(out, code+":level")
	}
	if stationCode != "" && stationCode != code {
		out = append(out, stationCode+":level")
	}
	return out
}

// t29hy1Accept 只承认 source=mqtt、q=0、value 非空、recv_ts 未超过 15 分钟的行。
func t29hy1Accept(row t29hy1LatestRow, now time.Time) (t29hy1Hit, bool) {
	if row.Source != "mqtt" || row.Q != 0 || row.Value == nil || row.RecvTS == nil || row.RecvTS.IsZero() {
		return t29hy1Hit{}, false
	}
	if math.IsNaN(*row.Value) || math.IsInf(*row.Value, 0) {
		return t29hy1Hit{}, false
	}
	lag := now.Sub(row.RecvTS.UTC())
	if lag < -2*time.Minute || lag > t29hy1FreshLimit {
		return t29hy1Hit{}, false
	}
	at := row.RecvTS.UTC()
	if row.DevTS != nil && !row.DevTS.IsZero() {
		at = row.DevTS.UTC()
	}
	return t29hy1Hit{Value: *row.Value, At: at}, true
}

// t29hy1LoadLatest 只读 iot_point_latest。表不存在或查询失败时按缺测返回空表，不向上抛错。
func t29hy1LoadLatest(db *gorm.DB, plantIDs []uint, codes []string, now time.Time) map[string]t29hy1Hit {
	out := map[string]t29hy1Hit{}
	if db == nil || len(plantIDs) == 0 || len(codes) == 0 {
		return out
	}
	if !db.Migrator().HasTable(t29hy1LatestTable) {
		return out
	}
	var rows []t29hy1LatestRow
	err := db.Raw(
		"SELECT plant_id, point_code, value, q, dev_ts, recv_ts, source FROM "+t29hy1LatestTable+" WHERE plant_id IN ? AND point_code IN ?",
		plantIDs, codes,
	).Scan(&rows).Error
	if err != nil {
		return map[string]t29hy1Hit{}
	}
	for _, row := range rows {
		hit, ok := t29hy1Accept(row, now)
		if !ok {
			continue
		}
		key := t29hy1Key(row.PlantID, row.PointCode)
		if prev, exists := out[key]; exists && !hit.At.After(prev.At) {
			continue
		}
		out[key] = hit
	}
	return out
}

func t29hy1Pick(index map[string]t29hy1Hit, plantID uint, codes ...string) (float64, time.Time, bool) {
	var best t29hy1Hit
	found := false
	for _, code := range codes {
		if code == "" {
			continue
		}
		hit, ok := index[t29hy1Key(plantID, code)]
		if !ok {
			continue
		}
		if !found || hit.At.After(best.At) {
			best = hit
			found = true
		}
	}
	if !found {
		return 0, time.Time{}, false
	}
	return best.Value, best.At, true
}

func t29hy1RainDesc(a, b gin.H, key string) bool {
	av, aok := a[key].(float64)
	bv, bok := b[key].(float64)
	if aok != bok {
		return aok
	}
	if !aok {
		return false
	}
	return av > bv
}

// t29hy1CanConfirmEmergency 模拟水位不能单独确认。没有实测水位时直接拒绝；
// 有实测水位时仍服从既有 hydEmergencyHasMeasuredTrigger，本任务不放宽写入口。
func t29hy1CanConfirmEmergency(measuredLevel bool) bool {
	return measuredLevel && hydEmergencyHasMeasuredTrigger()
}
