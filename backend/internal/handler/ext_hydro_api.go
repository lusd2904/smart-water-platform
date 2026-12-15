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
	var grp hydGroup
	list := []gin.H{}
	cls := map[string]int{}
	cls12 := map[string]int{}
	raining, sum24, sumF, max24, maxF := 0, 0.0, 0.0, 0.0, 0.0
	maxName := ""
	alarms := []gin.H{}
	for _, s := range sts {
		h1 := hydRainAt(s, now)
		h12 := hydPast(s, now, 12)
		h24, h72, f24 := hydPast(s, now, 24), hydPast(s, now, 72), hydFuture(s, now, 24)
		cl := hydRainClass24(h24)
		cl12 := hydRainClass12(h12)
		cls[cl]++
		cls12[cl12]++
		if h1 > 0 {
			raining++
		}
		sum24 += h24
		sumF += f24
		if maxName == "" || h24 > max24 {
			max24, maxName = h24, s.Name
		}
		maxF = math.Max(maxF, f24)
		u := child(s.OrgPath)
		grp.add(u, "n", 1)
		grp.add(u, "h24", h24)
		grp.add(u, "f24", f24)
		row := gin.H{"id": s.ID, "code": s.Code, "name": s.Name, "kind": s.Kind, "unit": u, "lng": s.Lng, "lat": s.Lat,
			"h1": h1, "h12": h12, "h24": h24, "h72": h72, "f24": f24,
			"class": cl, "class12": cl12, "class24": cl,
			"color": hydRainColorOf(cl), "color12": hydRainColorOf(cl12), "color24": hydRainColorOf(cl)}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		row["forecastSource"], row["forecastQuality"], row["forecastCollectedAt"] = hydSourceEstimated, hydQualityGood, now.UTC().Format(time.RFC3339Nano)
		list = append(list, row)
		switch {
		case h24 >= 50:
			alarm := gin.H{"level": "red", "v": h24, "text": fmt.Sprintf("%s 24h 降雨 %.1f mm（%s）", s.Name, h24, cl)}
			hydSetQuality(alarm, hydSourceSimulated, hydQualityGood, &now)
			alarms = append(alarms, alarm)
		case h24 >= 25:
			alarm := gin.H{"level": "orange", "v": h24, "text": fmt.Sprintf("%s 24h 降雨 %.1f mm（%s）", s.Name, h24, cl)}
			hydSetQuality(alarm, hydSourceSimulated, hydQualityGood, &now)
			alarms = append(alarms, alarm)
		case f24 >= 25:
			alarm := gin.H{"level": "blue", "v": f24, "text": fmt.Sprintf("%s 未来 24h 预报降雨 %.1f mm", s.Name, f24)}
			hydSetQuality(alarm, hydSourceEstimated, hydQualityGood, &now)
			alarms = append(alarms, alarm)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i]["h24"].(float64) > list[j]["h24"].(float64) })
	sort.SliceStable(alarms, func(i, j int) bool { return alarms[i]["v"].(float64) > alarms[j]["v"].(float64) })
	if len(alarms) > 8 {
		alarms = alarms[:8]
	}
	grp.avg("h24", "n", "h24")
	grp.avg("f24", "n", "f24")
	// 面雨量逐时：过去 48h 实况 + 未来 24h 预报
	end := now.Truncate(time.Hour)
	trend := []gin.H{}
	cum := 0.0
	for i := -47; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		v := 0.0
		for _, s := range sts {
			v += hydRainAt(s, t)
		}
		if len(sts) > 0 {
			v /= float64(len(sts))
		}
		cum += v
		point := gin.H{"ts": t.UnixMilli(), "fc": i > 0}
		if len(sts) == 0 {
			point["rain"], point["cum"] = nil, nil
			source := hydSourceSimulated
			if i > 0 {
				source = hydSourceEstimated
			}
			hydSetQuality(point, source, hydQualityMissing, nil)
		} else {
			point["rain"], point["cum"] = supR(v, 2), supR(cum, 1)
			hydSetPointQuality(point, i > 0, t, now)
		}
		trend = append(trend, point)
	}
	classes := []gin.H{}
	classes12 := []gin.H{}
	for _, k := range hydRainClasses {
		classes = append(classes, gin.H{"k": k, "n": cls[k], "color": hydRainColorOf(k)})
		classes12 = append(classes12, gin.H{"k": k, "n": cls12[k], "color": hydRainColorOf(k)})
	}
	avg24, avgF := 0.0, 0.0
	if len(sts) > 0 {
		avg24, avgF = sum24/float64(len(sts)), sumF/float64(len(sts))
	}
	var avg24Value, max24Value, maxNameValue, avgFValue, maxFValue any = supR(avg24, 1), max24, maxName, supR(avgF, 1), supR(maxF, 1)
	quality, collectedAt := hydQualityGood, &now
	if len(sts) == 0 {
		avg24Value, max24Value, maxNameValue, avgFValue, maxFValue = nil, nil, nil, nil, nil
		quality, collectedAt = hydQualityMissing, nil
	}
	out := gin.H{
		"kpi": gin.H{"stations": len(sts), "raining": raining, "avg24": avg24Value, "max24": max24Value, "maxName": maxNameValue,
			"avgF24": avgFValue, "maxF24": maxFValue, "alarms": len(alarms)},
		"stations": list, "classes": classes, "classes12": classes12, "trend": trend, "alarms": alarms, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
		"rainStandard": hydRainStandard, "rainColors": hydRainColor,
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	resp.OK(c, out)
}

func (h *H) hydStationSeries(c *gin.Context) {
	var s HydStation
	if h.DB.Scopes(hydPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&s); s.ID == 0 {
		resp.Fail(c, 404, "测站不存在或无权访问")
		return
	}
	end := time.Now().Truncate(time.Hour)
	pts := []gin.H{}
	cum := 0.0
	for i := -71; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		v := hydRainAt(s, t)
		cum += v
		point := gin.H{"ts": t.UnixMilli(), "rain": v, "cum": supR(cum, 1), "fc": i > 0}
		hydSetPointQuality(point, i > 0, t, end)
		pts = append(pts, point)
	}
	out := gin.H{"station": s, "series": pts}
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &end)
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
	out := gin.H{
		"kpi": gin.H{"reservoirs": len(rs), "capacity": capacityValue, "storage": storageValue, "rate": rateValue,
			"overLimit": over, "inflow": inflowValue, "outflow": outflowValue, "gates": len(gs), "running": running, "fault": fault,
			"units": units, "unitsOn": unitsOn, "pump": pumpValue},
		"reservoirs": res, "gates": gates, "scales": sc2, "trend": trend, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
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
		point := gin.H{"ts": t.UnixMilli(), "level": lvl, "inflow": inf, "outflow": outf, "storage": sto, "rain": hydRainAt(st, t), "fc": i > 0}
		hydSetPointQuality(point, i > 0, t, end)
		pts = append(pts, point)
	}
	out := gin.H{"reservoir": r, "station": st.Name, "series": pts}
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &end)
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
		f24 := hydLeveeAt(l, st, now.Add(24*time.Hour))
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
			"level": lvl, "f24": f24, "warn": l.Warn, "guard": l.Guard, "crest": l.Crest, "gap": supR(lvl-l.Warn, 2), "state": state,
			"riskPoints": l.RiskPoints, "open": openBy[l.ID], "lastPatrol": l.LastPatrol, "patrolDays": pd,
			"lng": l.Lng, "lat": l.Lat, "lng2": l.Lng2, "lat2": l.Lat2}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		row["forecastSource"], row["forecastQuality"], row["forecastCollectedAt"] = hydSourceEstimated, hydQualityGood, now.UTC().Format(time.RFC3339Nano)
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
	out := gin.H{
		"kpi": gin.H{"levees": len(ls), "length": lengthValue, "overWarn": overWarn, "overGuard": overGuard, "risk": risk,
			"open": openSum, "overdue": overdue},
		"levees": list, "kinds": kinds, "status": status, "daily": daily, "byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
		"hazKinds": hydHazKinds, "hazGrades": hydGrades,
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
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
		point := gin.H{"ts": t.UnixMilli(), "level": hydLeveeAt(l, st, t), "rain": hydRainAt(st, t), "fc": i > 0}
		hydSetPointQuality(point, i > 0, t, end)
		pts = append(pts, point)
	}
	var hz []HydHazard
	h.DB.Scopes(hydPlantScope(c)).Where("levee_id = ?", l.ID).Order("id desc").Limit(5).Find(&hz)
	out := gin.H{"levee": l, "station": st.Name, "series": pts, "hazards": hz}
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &end)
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

	// 雨情：实况 24h / 预报 24h
	var sts []HydStation
	h.DB.Scopes(in).Order("id").Find(&sts)
	h24Max, h12Max, f24Max, f24Sum := 0.0, 0.0, 0.0, 0.0
	for _, s := range sts {
		a, b := hydPast(s, now, 24), hydFuture(s, now, 24)
		h12 := hydPast(s, now, 12)
		h24Max = math.Max(h24Max, a)
		h12Max = math.Max(h12Max, h12)
		f24Max = math.Max(f24Max, b)
		f24Sum += b
		u := child(s.OrgPath)
		grp.add(u, "n", 1)
		grp.add(u, "f24", b)
	}
	grp.avg("f24", "n", "f24")

	// 工情：水库超汛限、堤防超警/超保、泵站运行
	var rs []HydReservoir
	h.DB.Scopes(in).Find(&rs)
	var ls []HydLevee
	h.DB.Scopes(in).Find(&ls)
	var gs []HydGate
	h.DB.Scopes(in).Find(&gs)
	ids := []uint{}
	for _, r := range rs {
		ids = append(ids, r.StationID)
	}
	for _, l := range ls {
		ids = append(ids, l.StationID)
	}
	for _, g := range gs {
		ids = append(ids, g.StationID)
	}
	stm := h.hydScopedStationMap(c, ids)
	overLimit, overWarn, overGuard := 0, 0, 0
	hot := []gin.H{}
	for _, r := range rs {
		lvl, _, _, _ := hydResAt(r, stm[r.StationID], now)
		if lvl > r.FloodLimit {
			overLimit++
			grp.add(child(r.OrgPath), "risk", 1)
			hot = append(hot, gin.H{"kind": "水库", "name": r.Name, "v": lvl, "ref": r.FloodLimit, "gap": supR(lvl-r.FloodLimit, 2), "text": "超汛限"})
		}
	}
	for _, l := range ls {
		lvl := hydLeveeAt(l, stm[l.StationID], now)
		if lvl > l.Warn {
			t := "超警戒"
			if lvl > l.Guard {
				overGuard++
				t = "超保证"
			} else {
				overWarn++
			}
			grp.add(child(l.OrgPath), "risk", 1)
			hot = append(hot, gin.H{"kind": "堤防", "name": l.Name, "v": lvl, "ref": l.Warn, "gap": supR(lvl-l.Warn, 2), "text": t})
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
	sug := hydSuggest(f24Max, h24Max, overLimit, overWarn, overGuard)
	cl12, cl24, clf := hydRainClass12(h12Max), hydRainClass24(h24Max), hydRainClass24(f24Max)
	reasons := []string{
		fmt.Sprintf("未来 24h 最大预报雨量 %.1f mm（%s），近 24h 最大实况 %.1f mm", f24Max, hydRainClass(f24Max), h24Max),
		fmt.Sprintf("水库超汛限 %d 座，堤防超警戒 %d 段、超保证 %d 段", overLimit, overWarn, overGuard),
		fmt.Sprintf("闸站泵站运行 %d/%d 座，抽排流量 %.1f m³/s", pumpOn, len(gs), pumpFlow),
		fmt.Sprintf("近 12h 最大实况 %.1f mm（%s）。着色按 %s，12 h 与 24 h 两套等级", h12Max, cl12, hydRainStandard),
	}
	sugName := "不启动"
	if sug > 0 {
		sugName = hydLvName[sug] + "应急响应"
	}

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

	// 面雨量：过去 24h + 未来 24h
	end := now.Truncate(time.Hour)
	trend := []gin.H{}
	for i := -23; i <= 24; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		v := 0.0
		for _, s := range sts {
			v += hydRainAt(s, t)
		}
		if len(sts) > 0 {
			v /= float64(len(sts))
		}
		point := gin.H{"ts": t.UnixMilli(), "rain": supR(v, 2), "fc": i > 0}
		hydSetPointQuality(point, i > 0, t, now)
		if len(sts) == 0 {
			point["rain"], point["quality"], point["collectedAt"] = nil, hydQualityMissing, nil
		}
		trend = append(trend, point)
	}

	canLaunch := caps["floodLaunch"] && sc.Org.Type != "plant" && selfActive == nil && hydFloodCanWrite(h.DB, c, sc.Org.Path)
	curName := "未启动"
	if curLv > 0 {
		curName = hydLvName[curLv] + "应急响应"
	}
	f24Avg := 0.0
	if len(sts) > 0 {
		f24Avg = f24Sum / float64(len(sts))
	}
	out := gin.H{
		"kpi": gin.H{"curLv": curLv, "curName": curName, "lower": lower, "f24Max": supR(f24Max, 1), "f24Avg": supR(f24Avg, 1), "h24Max": supR(h24Max, 1), "h12Max": supR(h12Max, 1),
			"overLimit": overLimit, "overWarn": overWarn, "overGuard": overGuard, "pumpOn": pumpOn, "gates": len(gs), "pumpFlow": supR(pumpFlow, 1)},
		"rainClass": gin.H{"standard": hydRainStandard,
			"h12": gin.H{"mm": supR(h12Max, 1), "class": cl12, "color": hydRainColorOf(cl12)},
			"h24": gin.H{"mm": supR(h24Max, 1), "class": cl24, "color": hydRainColorOf(cl24)},
			"f24": gin.H{"mm": supR(f24Max, 1), "class": clf, "color": hydRainColorOf(clf)}},
		"suggest":   gin.H{"level": sug, "name": sugName, "reasons": reasons, "action": hydLvAction[sug]},
		"responses": list, "logs": logOut, "hot": hot, "resources": res, "sites": sites, "trend": trend,
		"byUnit": grp.list(), "groupBy": supGroupLabel(sc.Org),
		"view": gin.H{"org": sc.Org.Name, "type": sc.Org.Type, "canLaunch": canLaunch && hydEmergencyHasMeasuredTrigger(), "canExercise": caps["floodLaunch"] && sc.Org.Type != "plant",
			"launchBlockReason": hydEmergencyBlockReason, "triggerSources": hydEmergencyTriggerSources(), "canHigh": caps["floodHigh"], "selfActive": selfActive != nil},
	}
	quality, collectedAt := hydQualityGood, &now
	if len(sts)+len(rs)+len(ls)+len(gs) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	kpi := out["kpi"].(gin.H)
	if len(sts) == 0 {
		for _, key := range []string{"f24Max", "f24Avg", "h24Max", "h12Max"} {
			kpi[key] = nil
		}
		for _, key := range []string{"h12", "h24", "f24"} {
			row := out["rainClass"].(gin.H)[key].(gin.H)
			row["mm"], row["class"] = nil, "缺测"
			hydSetQuality(row, hydSourceSimulated, hydQualityMissing, nil)
		}
	}
	if len(gs) == 0 {
		kpi["pumpFlow"] = nil
	}
	for _, row := range hot {
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
	}
	hydSetQuality(out["suggest"].(gin.H), hydSourceEstimated, quality, collectedAt)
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
