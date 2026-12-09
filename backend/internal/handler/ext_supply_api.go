package handler

// ext_supply_api.go 供水板块接口实现（T20）。数据范围统一 supIn(c)（org_path 前缀），写操作按 supCaps 校验。

import (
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

// supAgg 按下级单位聚合
type supAgg struct {
	Name   string  `json:"name"`
	Supply float64 `json:"supply"`
	Sales  float64 `json:"sales"`
	Nrw    float64 `json:"nrw"`
	Plants int     `json:"plants"`
	Dmas   int     `json:"dmas"`
}

type supAggs struct {
	m     map[string]*supAgg
	order []string
}

func (a *supAggs) get(name string) *supAgg {
	if a.m == nil {
		a.m = map[string]*supAgg{}
	}
	if x, ok := a.m[name]; ok {
		return x
	}
	x := &supAgg{Name: name}
	a.m[name] = x
	a.order = append(a.order, name)
	return x
}

func (a *supAggs) list() []*supAgg {
	out := []*supAgg{}
	for _, k := range a.order {
		x := a.m[k]
		if x.Supply > 0 {
			x.Nrw = supR((x.Supply-x.Sales)/x.Supply*100, 2)
		}
		x.Supply, x.Sales = supR(x.Supply/1e4, 2), supR(x.Sales/1e4, 2)
		out = append(out, x)
	}
	return out
}

// supAlarm 运行告警（由当前读数推算）
type supAlarm struct {
	Level  int    `json:"level"` // 1 严重 2 一般 3 提示
	Kind   string `json:"kind"`
	Object string `json:"object"`
	Text   string `json:"text"`
	Unit   string `json:"unit"`
}

func supSortAlarms(a []supAlarm, max int) []supAlarm {
	sort.SliceStable(a, func(i, j int) bool { return a[i].Level < a[j].Level })
	if len(a) > max {
		a = a[:max]
	}
	if a == nil {
		a = []supAlarm{}
	}
	return a
}

func supCleanOverdue(date string, now time.Time) (int, bool) {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return 0, false
	}
	d := int(now.Sub(t).Hours() / 24)
	return d, d > 180
}

// ---------------- 供水总览 ----------------

func (h *H) supOverview(c *gin.Context) {
	sc := mw.Get(c)
	in := supIn(c)
	var plants []SupPlant
	h.DB.Scopes(in).Order("id").Find(&plants)
	var sources []SupSource
	h.DB.Scopes(in).Order("id").Find(&sources)
	var dmas []SupDma
	h.DB.Scopes(in).Order("id").Find(&dmas)
	var phs []SupPumphouse
	h.DB.Scopes(in).Order("id").Find(&phs)
	var qps []SupQualityPoint
	h.DB.Scopes(in).Order("id").Find(&qps)
	now := time.Now()
	today := supToday()
	yday := today.AddDate(0, 0, -1)
	child := h.supChildNamer(sc.Org)

	var aggs supAggs
	capSum, ySup, ySal, flowNow := 0.0, 0.0, 0.0, 0.0
	for _, p := range plants {
		capSum += p.Capacity
		aggs.get(child(p.OrgPath)).Plants++
	}
	for _, d := range dmas {
		s, l := supDmaDay(d, yday)
		ySup += s
		ySal += l
		g := aggs.get(child(d.OrgPath))
		g.Supply += s
		g.Sales += l
		g.Dmas++
		flowNow += supDmaFlow(d, now)
	}
	// 30 日供水/售水/产销差
	trend := []gin.H{}
	for k := 30; k >= 1; k-- {
		day := today.AddDate(0, 0, -k)
		s, l := 0.0, 0.0
		for _, d := range dmas {
			a, b := supDmaDay(d, day)
			s += a
			l += b
		}
		nrw := 0.0
		if s > 0 {
			nrw = (s - l) / s * 100
		}
		trend = append(trend, gin.H{"date": day.Format("01-02"), "supply": supR(s/1e4, 2), "sales": supR(l/1e4, 2), "nrw": supR(nrw, 2)})
	}
	// 今日/昨日逐时流量
	hourly := []gin.H{}
	pressOK, pressN := 0, 0
	for hr := 0; hr < 24; hr++ {
		y, t := 0.0, 0.0
		ty, tt := yday.Add(time.Duration(hr)*time.Hour), today.Add(time.Duration(hr)*time.Hour)
		for _, d := range dmas {
			y += supDmaFlow(d, ty)
			if !tt.After(now) {
				t += supDmaFlow(d, tt)
			}
			if p := supDmaPress(d, ty); p >= supPressMin {
				pressOK++
			}
			pressN++
		}
		row := gin.H{"hour": hr, "yesterday": supR(y, 0)}
		if !tt.After(now) {
			row["today"] = supR(t, 0)
		}
		hourly = append(hourly, row)
	}
	// 告警
	var alarms []supAlarm
	qOK := 0
	for _, q := range qps {
		cl, turb, ph := supQpAt(q, now)
		if is := supQpIssues(q.Kind, cl, turb, ph); len(is) > 0 {
			alarms = append(alarms, supAlarm{Level: 2, Kind: "水质", Object: q.Name, Text: strings.Join(is, "、") + fmt.Sprintf("（余氯 %.2f mg/L，浊度 %.2f NTU）", cl, turb), Unit: child(q.OrgPath)})
		} else {
			qOK++
		}
	}
	phRun := 0
	for _, p := range phs {
		switch p.Status {
		case "running":
			phRun++
		case "fault":
			alarms = append(alarms, supAlarm{Level: 1, Kind: "二供", Object: p.Name, Text: "泵组故障停机，影响 " + fmt.Sprint(p.Households) + " 户", Unit: child(p.OrgPath)})
		case "offline":
			alarms = append(alarms, supAlarm{Level: 2, Kind: "二供", Object: p.Name, Text: "通讯离线", Unit: child(p.OrgPath)})
		}
		if p.Door == "open" {
			alarms = append(alarms, supAlarm{Level: 2, Kind: "安防", Object: p.Name, Text: "泵房门禁异常开启", Unit: child(p.OrgPath)})
		}
	}
	for _, s := range sources {
		if s.Algae > 1500 {
			alarms = append(alarms, supAlarm{Level: 3, Kind: "水源", Object: s.Name, Text: fmt.Sprintf("藻密度 %.0f 万个/L，关注藻类水华", s.Algae), Unit: child(s.OrgPath)})
		}
	}
	for _, d := range dmas {
		s, l := supDmaDay(d, yday)
		if n := (s - l) / s * 100; n > 15 {
			alarms = append(alarms, supAlarm{Level: 3, Kind: "漏损", Object: d.Name, Text: fmt.Sprintf("昨日产销差 %.1f%%", n), Unit: child(d.OrgPath)})
		}
	}
	var pending int64
	h.DB.Model(&SupLeakOrder{}).Scopes(in).Where("status IN ?", []string{"pending", "confirmed", "repairing"}).Count(&pending)
	// 地图点位
	pts := []gin.H{}
	for _, s := range sources {
		pts = append(pts, gin.H{"type": "source", "id": s.ID, "name": s.Name, "lng": s.Lng, "lat": s.Lat, "info": fmt.Sprintf("%s · 取水规模 %.0f 万m³/d · Ⅱ~Ⅲ类 %d 类", s.Kind, s.Capacity, s.WaterClass)})
	}
	for _, p := range plants {
		pts = append(pts, gin.H{"type": "plant", "id": p.ID, "name": p.Name, "lng": p.Lng, "lat": p.Lat, "info": fmt.Sprintf("规模 %.0f 万m³/d · %s", p.Capacity, p.Process)})
	}
	for _, p := range phs {
		pts = append(pts, gin.H{"type": "pumphouse", "id": p.ID, "name": p.Name, "lng": p.Lng, "lat": p.Lat, "status": p.Status, "info": fmt.Sprintf("%s · %d 户", p.Mode, p.Households)})
	}
	dmaPts := []gin.H{}
	for _, d := range dmas {
		s, l := supDmaDay(d, yday)
		dmaPts = append(dmaPts, gin.H{"id": d.ID, "name": d.Name, "lng": d.Lng, "lat": d.Lat, "supply": supR(s, 0), "nrw": supR((s-l)/s*100, 2), "users": d.Users})
	}
	pressRate, qRate, nrw := 0.0, 0.0, 0.0
	if pressN > 0 {
		pressRate = float64(pressOK) / float64(pressN) * 100
	}
	if len(qps) > 0 {
		qRate = float64(qOK) / float64(len(qps)) * 100
	}
	if ySup > 0 {
		nrw = (ySup - ySal) / ySup * 100
	}
	pipeKm, users := 0.0, 0
	for _, d := range dmas {
		pipeKm += d.PipeKm
		users += d.Users
	}
	resp.OK(c, gin.H{
		"scope": gin.H{"org": sc.Org.Name, "type": sc.Org.Type, "groupBy": supGroupLabel(sc.Org)},
		"kpi": gin.H{"plants": len(plants), "sources": len(sources), "capacity": supR(capSum, 0), "supplyY": supR(ySup/1e4, 2), "salesY": supR(ySal/1e4, 2),
			"nrw": supR(nrw, 2), "flowNow": supR(flowNow, 0), "loadRate": supR(ySup/math.Max(1, capSum*1e4)*100, 1), "pressRate": supR(pressRate, 1), "qualityRate": supR(qRate, 1),
			"pumphouses": len(phs), "phRunning": phRun, "dmas": len(dmas), "pipeKm": supR(pipeKm, 0), "users": users, "leakOpen": pending},
		"byUnit": aggs.list(), "trend": trend, "hourly": hourly, "points": pts, "dmaPoints": dmaPts, "alarms": supSortAlarms(alarms, 30),
	})
}

// ---------------- 水源水厂 ----------------

func supPlantNow(p SupPlant, t time.Time) (turb, cl, ph, press, tank float64) {
	hi := uint64(supHourIdx(t))
	turb = supR(math.Max(0.03, p.OutTurb*(1+0.15*supNoise(uint64(p.ID)*7+1, hi))), 3)
	cl = supR(p.OutCl*(1+0.05*supNoise(uint64(p.ID)*7+2, hi)), 3)
	ph = supR(p.OutPH+0.04*supNoise(uint64(p.ID)*7+3, hi), 2)
	press = supR(p.OutPress+0.01*(supCurve[t.Hour()]-1)+0.003*supNoise(uint64(p.ID)*7+4, hi), 3)
	tank = supR(math.Max(30, math.Min(96, 78-14*(supCurve[t.Hour()]-1)+4*supNoise(uint64(p.ID)*7+5, hi))), 0)
	return
}

func (h *H) supSourceOverview(c *gin.Context) {
	in := supIn(c)
	var sources []SupSource
	h.DB.Scopes(in).Order("id").Find(&sources)
	var plants []SupPlant
	h.DB.Scopes(in).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(in).Find(&dmas)
	now := time.Now()
	out := map[uint]float64{}
	for _, d := range dmas {
		out[d.SupPlant] += supDmaFlow(d, now)
	}
	intake := map[uint]float64{}
	plOut := []gin.H{}
	capSum, outSum, okN := 0.0, 0.0, 0
	for _, p := range plants {
		turb, cl, ph, press, tank := supPlantNow(p, now)
		o := out[p.ID]
		intake[p.SourceID] += o * 1.03
		capSum += p.Capacity
		outSum += o
		ok := turb <= supTurbMax && cl >= supClFactoryMin && ph >= 6.5 && ph <= 8.5
		if ok {
			okN++
		}
		plOut = append(plOut, gin.H{"id": p.ID, "code": p.Code, "name": p.Name, "source": p.SourceName, "capacity": p.Capacity, "process": p.Process,
			"stages": strings.Split(p.Process, "+"), "output": supR(o, 0), "load": supR(o*24/(p.Capacity*1e4)*100, 1), "turb": turb, "cl": cl, "ph": ph, "press": press,
			"tank": tank, "tankM3": p.TankM3, "pumps": p.Pumps, "pumpsOn": p.PumpsOn, "ok": ok})
	}
	srcOut := []gin.H{}
	srcCap, warn := 0.0, 0
	for _, s := range sources {
		hi := uint64(supHourIdx(now))
		lv := supR(s.Level+0.05*math.Sin(2*math.Pi*float64(now.Hour())/24)+0.02*supNoise(uint64(s.ID), hi), 2)
		var issues []string
		if s.Algae > 1500 {
			issues = append(issues, "藻密度偏高")
		}
		if s.WaterClass > 3 {
			issues = append(issues, "水质类别超Ⅲ类")
		}
		if lv < s.LowLevel+0.3 {
			issues = append(issues, "水位接近取水下限")
		}
		if len(issues) > 0 {
			warn++
		}
		srcCap += s.Capacity
		srcOut = append(srcOut, gin.H{"id": s.ID, "code": s.Code, "name": s.Name, "kind": s.Kind, "capacity": s.Capacity, "level": lv, "lowLevel": s.LowLevel,
			"waterClass": s.WaterClass, "nh3": s.NH3, "codMn": s.CODMn, "algae": s.Algae, "protectKm2": s.ProtectKm2, "intake": supR(intake[s.ID], 0),
			"issues": issues})
	}
	qRate := 0.0
	if len(plants) > 0 {
		qRate = float64(okN) / float64(len(plants)) * 100
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{"sources": len(sources), "sourceCap": supR(srcCap, 0), "sourceWarn": warn, "plants": len(plants), "capacity": supR(capSum, 0),
			"output": supR(outSum*24/1e4, 2), "load": supR(outSum*24/math.Max(1, capSum*1e4)*100, 1), "qualityRate": supR(qRate, 1)},
		"sources": srcOut, "plants": plOut,
	})
}

func (h *H) supPlantSeries(c *gin.Context) {
	var p SupPlant
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "水厂不存在或无权访问")
		return
	}
	var dmas []SupDma
	h.DB.Where("sup_plant = ?", p.ID).Find(&dmas)
	end := time.Now().Truncate(time.Hour)
	rows := []gin.H{}
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		o := 0.0
		for _, d := range dmas {
			o += supDmaFlow(d, t)
		}
		turb, cl, ph, press, tank := supPlantNow(p, t)
		rows = append(rows, gin.H{"ts": t.UnixMilli(), "output": supR(o, 0), "turb": turb, "cl": cl, "ph": ph, "press": press, "tank": tank})
	}
	resp.OK(c, gin.H{"plant": p, "series": rows, "capH": supR(p.Capacity*1e4/24, 0)})
}

// ---------------- 管网漏损 ----------------

// supDmaStat DMA 昨日指标
func supDmaStat(d SupDma, yday time.Time) gin.H {
	s, l := supDmaDay(d, yday)
	mnf := supDmaMnf(d, yday)
	nrw := (s - l) / s * 100
	grade := "green"
	if nrw > 18 {
		grade = "red"
	} else if nrw > 12 {
		grade = "yellow"
	}
	return gin.H{"id": d.ID, "code": d.Code, "name": d.Name, "grade": d.Grade, "users": d.Users, "pipeKm": d.PipeKm, "supply": supR(s, 0), "sales": supR(l, 0),
		"nrw": supR(nrw, 2), "mnf": supR(mnf, 1), "mnfRatio": supR(mnf/(s/24)*100, 1), "leak": d.Leak, "leakPerKm": supR(d.Leak*24/math.Max(0.1, d.PipeKm), 1),
		"press": d.Press, "level": grade, "lng": d.Lng, "lat": d.Lat}
}

func (h *H) supLeakOverview(c *gin.Context) {
	sc := mw.Get(c)
	in := supIn(c)
	var dmas []SupDma
	h.DB.Scopes(in).Order("id").Find(&dmas)
	today := supToday()
	yday := today.AddDate(0, 0, -1)
	child := h.supChildNamer(sc.Org)
	var aggs supAggs
	list := []gin.H{}
	ySup, ySal, leakDay, high := 0.0, 0.0, 0.0, 0
	for _, d := range dmas {
		st := supDmaStat(d, yday)
		st["unit"] = child(d.OrgPath)
		list = append(list, st)
		s, l := supDmaDay(d, yday)
		ySup += s
		ySal += l
		leakDay += d.Leak * 24
		if st["nrw"].(float64) > 15 {
			high++
		}
		g := aggs.get(child(d.OrgPath))
		g.Supply += s
		g.Sales += l
		g.Dmas++
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i]["nrw"].(float64) > list[j]["nrw"].(float64) })
	trend := []gin.H{}
	for k := 30; k >= 1; k-- {
		day := today.AddDate(0, 0, -k)
		s, l, mnf := 0.0, 0.0, 0.0
		for _, d := range dmas {
			a, b := supDmaDay(d, day)
			s += a
			l += b
			mnf += supDmaMnf(d, day)
		}
		n := 0.0
		if s > 0 {
			n = (s - l) / s * 100
		}
		trend = append(trend, gin.H{"date": day.Format("01-02"), "nrw": supR(n, 2), "mnf": supR(mnf, 0)})
	}
	var st []supKV
	h.DB.Model(&SupLeakOrder{}).Scopes(in).Select("status as k, count(*) as n").Group("status").Scan(&st)
	nrw := 0.0
	if ySup > 0 {
		nrw = (ySup - ySal) / ySup * 100
	}
	resp.OK(c, gin.H{
		"kpi":  gin.H{"nrw": supR(nrw, 2), "dmas": len(dmas), "high": high, "leakDay": supR(leakDay, 0), "supplyY": supR(ySup/1e4, 2)},
		"dmas": list, "byUnit": aggs.list(), "groupBy": supGroupLabel(sc.Org), "trend": trend, "orderStatus": st,
	})
}

func (h *H) supDmaDetail(c *gin.Context) {
	var d SupDma
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&d); d.ID == 0 {
		resp.Fail(c, 404, "分区不存在或无权访问")
		return
	}
	now := time.Now()
	today := supToday()
	yday := today.AddDate(0, 0, -1)
	end := now.Truncate(time.Hour)
	flow := []gin.H{}
	for i := 47; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		flow = append(flow, gin.H{"ts": t.UnixMilli(), "flow": supR(supDmaFlow(d, t), 1), "press": supR(supDmaPress(d, t), 3)})
	}
	days := []gin.H{}
	for k := 30; k >= 1; k-- {
		day := today.AddDate(0, 0, -k)
		s, l := supDmaDay(d, day)
		days = append(days, gin.H{"date": day.Format("01-02"), "nrw": supR((s-l)/s*100, 2), "mnf": supR(supDmaMnf(d, day), 1)})
	}
	st := supDmaStat(d, yday)
	// 夜间最小流量研判：合法夜间用水按基数×最低用水系数估算，超出部分视为疑似漏失
	nightLegit := d.Legit * supDayFactor(d.ID, supDayIdx(yday)) / 24 * supCurve[3]
	excess := st["mnf"].(float64) - nightLegit
	ai := gin.H{"model": "DMA 夜间流量分析", "confidence": supR(math.Min(95, 60+excess/math.Max(1, nightLegit)*40), 0)}
	if excess/math.Max(1, nightLegit) > 0.25 {
		ai["conclusion"] = fmt.Sprintf("%s 夜间最小流量 %.1f m³/h，高于合法夜间用水估算 %.1f m³/h，疑似存在暗漏", d.Name, st["mnf"], nightLegit)
		ai["evidence"] = fmt.Sprintf("MNF 占日均流量 %.1f%%，单位管长漏失 %.1f m³/km·d，昨日产销差 %.1f%%", st["mnfRatio"], st["leakPerKm"], st["nrw"])
		ai["action"] = "建议发起听漏排查工单，重点排查 DN300 以上主管与老旧小区入户管"
		ai["suggest"] = gin.H{"kind": "暗漏", "loss": supR(excess*0.6, 1), "source": "夜间流量分析"}
		ai["level"] = "orange"
	} else {
		ai["conclusion"] = fmt.Sprintf("%s 夜间最小流量与合法夜间用水基本吻合，未见明显新增漏失", d.Name)
		ai["evidence"] = fmt.Sprintf("MNF %.1f m³/h，估算合法夜间用水 %.1f m³/h", st["mnf"], nightLegit)
		ai["level"] = "blue"
	}
	var orders []SupLeakOrder
	h.DB.Where("dma_id = ?", d.ID).Order("id desc").Limit(5).Find(&orders)
	resp.OK(c, gin.H{"dma": st, "flow": flow, "days": days, "ai": ai, "orders": orders, "nightLegit": supR(nightLegit, 1)})
}

func (h *H) supLeakOrders(c *gin.Context) {
	q := h.DB.Model(&SupLeakOrder{}).Scopes(supIn(c))
	if s := c.Query("status"); s != "" {
		if s == "open" {
			q = q.Where("status IN ?", []string{"pending", "confirmed", "repairing", "done"})
		} else {
			q = q.Where("status = ?", s)
		}
	}
	var total int64
	q.Count(&total)
	page, size := supPage(c, 8)
	var rows []SupLeakOrder
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) supLeakCreate(c *gin.Context) {
	if !supCaps(h, c)["leakCreate"] {
		resp.Fail(c, 403, "当前角色不能发起漏损工单")
		return
	}
	var in struct {
		DmaID    uint    `json:"dmaId"`
		Kind     string  `json:"kind"`
		Location string  `json:"location"`
		Loss     float64 `json:"loss"`
		Source   string  `json:"source"`
		Remark   string  `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || in.DmaID == 0 || in.Loss < 0 || in.Loss > 1000 || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	var d SupDma
	if h.DB.Scopes(supIn(c)).Where("id = ?", in.DmaID).Limit(1).Find(&d); d.ID == 0 {
		resp.Fail(c, 403, "分区不在权限范围内")
		return
	}
	if in.Kind == "" {
		in.Kind = "暗漏"
	}
	if in.Source == "" {
		in.Source = "夜间流量分析"
	}
	if in.Location == "" {
		in.Location = d.Name + " 分区内（待听漏定位）"
	}
	now := time.Now()
	user := supUserName(h, c)
	o := SupLeakOrder{SupOrgRef: d.SupOrgRef, Code: supCode("LK"), DmaID: d.ID, DmaName: d.Name, Location: in.Location, Kind: in.Kind, Loss: supR(in.Loss, 1),
		Source: in.Source, Status: "pending", Finder: user, Remark: in.Remark, LastBy: user, LastAt: &now}
	if err := h.DB.Create(&o).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, o)
}

// supLeakFlow 漏损工单流转：目标状态 → 所需能力
var supLeakFlow = map[string]map[string]string{
	"pending":   {"confirmed": "leakConfirm", "rejected": "leakConfirm"},
	"confirmed": {"repairing": "leakRepair"},
	"repairing": {"done": "leakRepair"},
	"done":      {"closed": "leakVerify"},
}

func (h *H) supLeakUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
		Remark string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	var o SupLeakOrder
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, 404, "工单不存在或无权访问")
		return
	}
	cap, ok := supLeakFlow[o.Status][in.Status]
	if !ok {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", o.Status, in.Status))
		return
	}
	if !supCaps(h, c)[cap] {
		resp.Fail(c, 403, "当前角色无此操作权限（"+supLevelName[supLevel(c)]+"）")
		return
	}
	if err := h.supLeakApply(&o, in.Status, in.Remark, supUserName(h, c)); err != nil {
		resp.Fail(c, 409, err.Error())
		return
	}
	resp.OK(c, o)
}

// supLeakApply 漏损工单状态流转落库（乐观并发；核销时扣减 DMA 漏失），驾驶舱与业务系统（/api/biz/order/leak）共用。
// 调用方负责数据范围、流转合法性（supLeakFlow）与操作权限校验；成功后 o 为最新记录。
func (h *H) supLeakApply(o *SupLeakOrder, status, remark, user string) error {
	in := struct{ Status, Remark string }{status, remark}
	now := time.Now()
	upd := map[string]any{"status": in.Status, "last_by": user, "last_at": now}
	if in.Status == "repairing" {
		upd["handler"] = user
	}
	if in.Remark != "" {
		r := strings.TrimSpace(o.Remark + "；" + in.Remark)
		if len([]rune(r)) > 480 {
			r = string([]rune(r)[:480])
		}
		upd["remark"] = strings.TrimPrefix(r, "；")
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		// 乐观并发：仅当状态未被他人修改时更新
		res := tx.Model(&SupLeakOrder{}).Where("id = ? AND status = ?", o.ID, o.Status).Updates(upd)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("工单状态已变化，请刷新")
		}
		// 核销：修复后的漏失流量从分区模型中扣减（保留 0.5 m³/h 背景漏失）
		if in.Status == "closed" && o.Loss > 0 {
			var d SupDma
			if tx.Limit(1).Find(&d, o.DmaID); d.ID > 0 {
				leak := supR(math.Max(0.5, d.Leak-o.Loss), 1)
				if err := tx.Model(&SupDma{}).Where("id = ?", d.ID).Update("leak", leak).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	h.DB.Limit(1).Find(o, o.ID)
	return nil
}

// ---------------- 二次供水 ----------------

func (h *H) supSecondaryOverview(c *gin.Context) {
	sc := mw.Get(c)
	var phs []SupPumphouse
	h.DB.Scopes(supIn(c)).Order("id").Find(&phs)
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	list := []gin.H{}
	cnt := map[string]int{}
	mode := map[string]int{}
	unit := map[string]map[string]int{}
	var unitOrder []string
	households, overdue, door, lowCl := 0, 0, 0, 0
	for _, p := range phs {
		outP, tank, cl := supPhAt(p, now)
		var issues []string
		switch p.Status {
		case "fault":
			issues = append(issues, "泵组故障")
		case "offline":
			issues = append(issues, "通讯离线")
		}
		if p.Door == "open" {
			issues = append(issues, "门禁开启")
			door++
		}
		if p.Status != "offline" && cl < supClTapMin {
			issues = append(issues, "余氯偏低")
			lowCl++
		}
		days, od := supCleanOverdue(p.LastClean, now)
		if od {
			issues = append(issues, "水箱清洗逾期")
			overdue++
		}
		cnt[p.Status]++
		mode[p.Mode]++
		households += p.Households
		u := child(p.OrgPath)
		if unit[u] == nil {
			unit[u] = map[string]int{}
			unitOrder = append(unitOrder, u)
		}
		unit[u][p.Status]++
		list = append(list, gin.H{"id": p.ID, "code": p.Code, "name": p.Name, "mode": p.Mode, "households": p.Households, "status": p.Status, "inP": p.InP,
			"outP": outP, "setP": p.SetP, "tank": tank, "cl": cl, "turb": p.Turb, "lastClean": p.LastClean, "cleanDays": days, "door": p.Door,
			"issues": issues, "unit": u, "lng": p.Lng, "lat": p.Lat})
	}
	sort.SliceStable(list, func(i, j int) bool { return len(list[i]["issues"].([]string)) > len(list[j]["issues"].([]string)) })
	byUnit := []gin.H{}
	for _, u := range unitOrder {
		byUnit = append(byUnit, gin.H{"name": u, "running": unit[u]["running"], "standby": unit[u]["standby"], "fault": unit[u]["fault"], "offline": unit[u]["offline"]})
	}
	modes := []gin.H{}
	for _, k := range []string{"变频", "叠压", "水箱+变频"} {
		if mode[k] > 0 {
			modes = append(modes, gin.H{"name": k, "value": mode[k]})
		}
	}
	online := 0.0
	if len(phs) > 0 {
		online = float64(len(phs)-cnt["offline"]) / float64(len(phs)) * 100
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{"total": len(phs), "running": cnt["running"], "standby": cnt["standby"], "fault": cnt["fault"], "offline": cnt["offline"], "online": supR(online, 1),
			"households": households, "overdue": overdue, "door": door, "lowCl": lowCl},
		"list": list, "byUnit": byUnit, "modes": modes, "groupBy": supGroupLabel(sc.Org),
	})
}

func (h *H) supPumphouseSeries(c *gin.Context) {
	var p SupPumphouse
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "泵房不存在或无权访问")
		return
	}
	end := time.Now().Truncate(time.Hour)
	rows := []gin.H{}
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		outP, tank, cl := supPhAt(p, t)
		rows = append(rows, gin.H{"ts": t.UnixMilli(), "outP": outP, "inP": supR(p.InP+0.008*supNoise(uint64(p.ID)*5+4, uint64(supHourIdx(t))), 3), "tank": tank, "cl": cl})
	}
	resp.OK(c, gin.H{"pumphouse": p, "series": rows})
}

// ---------------- 水质保障 ----------------

var supQpKind = map[string]string{"factory": "出厂水", "network": "管网水", "tap": "末梢水"}

func (h *H) supQualityOverview(c *gin.Context) {
	sc := mw.Get(c)
	var qps []SupQualityPoint
	h.DB.Scopes(supIn(c)).Order("id").Find(&qps)
	now := time.Now()
	child := h.supChildNamer(sc.Org)
	list := []gin.H{}
	type kAgg struct{ n, ok int }
	kinds := map[string]*kAgg{"factory": {}, "network": {}, "tap": {}}
	clOK, turbOK, phOK, allOK := 0, 0, 0, 0
	var alarms []supAlarm
	unitCl := map[string][2]float64{}
	var unitOrder []string
	for _, q := range qps {
		cl, turb, ph := supQpAt(q, now)
		is := supQpIssues(q.Kind, cl, turb, ph)
		k := kinds[q.Kind]
		if k == nil {
			k = &kAgg{}
			kinds[q.Kind] = k
		}
		k.n++
		if len(is) == 0 {
			k.ok++
			allOK++
		}
		if cl >= supClMin(q.Kind) {
			clOK++
		}
		if turb <= supTurbMax {
			turbOK++
		}
		if ph >= 6.5 && ph <= 8.5 {
			phOK++
		}
		u := child(q.OrgPath)
		if _, ok := unitCl[u]; !ok {
			unitOrder = append(unitOrder, u)
		}
		x := unitCl[u]
		if q.Kind == "tap" {
			x[0] += cl
			x[1]++
		}
		unitCl[u] = x
		if len(is) > 0 {
			alarms = append(alarms, supAlarm{Level: 2, Kind: supQpKind[q.Kind], Object: q.Name, Text: strings.Join(is, "、"), Unit: u})
		}
		list = append(list, gin.H{"id": q.ID, "code": q.Code, "name": q.Name, "kind": q.Kind, "cl": cl, "turb": turb, "ph": ph, "clMin": supClMin(q.Kind),
			"issues": is, "unit": u, "lng": q.Lng, "lat": q.Lat})
	}
	sort.SliceStable(list, func(i, j int) bool { return len(list[i]["issues"].([]string)) > len(list[j]["issues"].([]string)) })
	// 近 24h 综合合格率
	pass := []gin.H{}
	end := now.Truncate(time.Hour)
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		ok := 0
		for _, q := range qps {
			cl, turb, ph := supQpAt(q, t)
			if len(supQpIssues(q.Kind, cl, turb, ph)) == 0 {
				ok++
			}
		}
		r := 100.0
		if len(qps) > 0 {
			r = float64(ok) / float64(len(qps)) * 100
		}
		pass = append(pass, gin.H{"ts": t.UnixMilli(), "rate": supR(r, 1)})
	}
	byKind := []gin.H{}
	for _, k := range []string{"factory", "network", "tap"} {
		a := kinds[k]
		r := 100.0
		if a.n > 0 {
			r = float64(a.ok) / float64(a.n) * 100
		}
		byKind = append(byKind, gin.H{"kind": k, "name": supQpKind[k], "n": a.n, "ok": a.ok, "rate": supR(r, 1)})
	}
	byUnit := []gin.H{}
	for _, u := range unitOrder {
		x := unitCl[u]
		v := 0.0
		if x[1] > 0 {
			v = x[0] / x[1]
		}
		byUnit = append(byUnit, gin.H{"name": u, "tapCl": supR(v, 3)})
	}
	rate := func(n int) float64 {
		if len(qps) == 0 {
			return 100
		}
		return supR(float64(n)/float64(len(qps))*100, 1)
	}
	resp.OK(c, gin.H{
		"kpi":  gin.H{"points": len(qps), "rate": rate(allOK), "clRate": rate(clOK), "turbRate": rate(turbOK), "phRate": rate(phOK), "over": len(qps) - allOK},
		"list": list, "byKind": byKind, "byUnit": byUnit, "pass": pass, "alarms": supSortAlarms(alarms, 20), "groupBy": supGroupLabel(sc.Org),
		"limits": gin.H{"clFactory": supClFactoryMin, "clTap": supClTapMin, "turb": supTurbMax, "phMin": 6.5, "phMax": 8.5},
	})
}

func (h *H) supQualitySeries(c *gin.Context) {
	var q SupQualityPoint
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&q); q.ID == 0 {
		resp.Fail(c, 404, "监测点不存在或无权访问")
		return
	}
	end := time.Now().Truncate(time.Hour)
	rows := []gin.H{}
	for i := 47; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		cl, turb, ph := supQpAt(q, t)
		rows = append(rows, gin.H{"ts": t.UnixMilli(), "cl": cl, "turb": turb, "ph": ph})
	}
	resp.OK(c, gin.H{"point": q, "series": rows, "clMin": supClMin(q.Kind), "turbMax": supTurbMax})
}

// ---------------- 供水调度 ----------------

func (h *H) supDispatchOverview(c *gin.Context) {
	in := supIn(c)
	var plants []SupPlant
	h.DB.Scopes(in).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(in).Find(&dmas)
	var phs []SupPumphouse
	h.DB.Scopes(in).Where("status = ?", "fault").Find(&phs)
	byPlant := map[uint][]SupDma{}
	for _, d := range dmas {
		byPlant[d.SupPlant] = append(byPlant[d.SupPlant], d)
	}
	now := time.Now().Truncate(time.Hour)
	total := make([]gin.H, 0, 48)
	totA, totF := make([]float64, 24), make([]float64, 24)
	plOut := []gin.H{}
	sugg := []gin.H{}
	for _, p := range plants {
		capH := p.Capacity * 1e4 / 24
		ds := byPlant[p.ID]
		var act, fc []float64
		peak, peakAt, low, lowAt := 0.0, now, math.MaxFloat64, now
		minP, minPAt, minPDma := math.MaxFloat64, now, ""
		for i := 23; i >= 0; i-- {
			t := now.Add(-time.Duration(i) * time.Hour)
			o := 0.0
			for _, d := range ds {
				o += supDmaFlow(d, t)
			}
			act = append(act, supR(o, 0))
			totA[23-i] += o
		}
		for i := 1; i <= 24; i++ {
			t := now.Add(time.Duration(i) * time.Hour)
			o := 0.0
			for _, d := range ds {
				o += supDmaFlow(d, t)
				if pr := supDmaPress(d, t); pr < minP {
					minP, minPAt, minPDma = pr, t, d.Name
				}
			}
			o *= 1 + 0.02*supNoise(uint64(p.ID)+99, uint64(supHourIdx(t)))
			fc = append(fc, supR(o, 0))
			totF[i-1] += o
			if o > peak {
				peak, peakAt = o, t
			}
			if o < low {
				low, lowAt = o, t
			}
		}
		_, _, _, press, tank := supPlantNow(p, time.Now())
		peakRate := peak / capH * 100
		plOut = append(plOut, gin.H{"id": p.ID, "name": p.Name, "capacity": p.Capacity, "capH": supR(capH, 0), "actual": act, "forecast": fc,
			"peak": supR(peak, 0), "peakAt": peakAt.Format("15:04"), "peakRate": supR(peakRate, 1), "press": press, "tank": tank,
			"pumps": p.Pumps, "pumpsOn": p.PumpsOn, "minPress": supR(minP, 3), "minPressAt": minPAt.Format("15:04"), "minPressDma": minPDma})
		if peakRate > 88 && p.PumpsOn < p.Pumps {
			sugg = append(sugg, gin.H{"level": "orange", "conclusion": fmt.Sprintf("%s 预计 %s 出水 %.0f m³/h，达设计能力 %.0f%%", p.Name, peakAt.Format("15:04"), peak, peakRate),
				"evidence": fmt.Sprintf("送水泵运行 %d/%d 台，清水池液位 %.0f%%", p.PumpsOn, p.Pumps, tank), "action": "高峰前 1 小时增开 1 台送水泵，清水池预蓄至 90%",
				"targets": []gin.H{{"type": "plant", "id": p.ID, "name": p.Name, "command": fmt.Sprintf("%s 前增开 1 台送水泵，清水池预蓄至 90%%", peakAt.Add(-time.Hour).Format("15:04"))}}})
		}
		if minP < supPressMin && minPDma != "" {
			sugg = append(sugg, gin.H{"level": "yellow", "conclusion": fmt.Sprintf("预计 %s %s 平均压力 %.3f MPa，低于服务下限 %.2f MPa", minPAt.Format("15:04"), minPDma, minP, supPressMin),
				"evidence": fmt.Sprintf("%s 当前出厂压力 %.3f MPa", p.Name, press), "action": fmt.Sprintf("%s 出厂压力提升 0.02 MPa（高峰时段）", p.Name),
				"targets": []gin.H{{"type": "plant", "id": p.ID, "name": p.Name, "command": fmt.Sprintf("%s–%s 出厂压力由 %.2f 提升至 %.2f MPa", minPAt.Add(-time.Hour).Format("15:04"), minPAt.Add(time.Hour).Format("15:04"), p.OutPress, p.OutPress+0.02)}}})
		}
		if low/capH < 0.45 && p.PumpsOn > 2 {
			sugg = append(sugg, gin.H{"level": "blue", "conclusion": fmt.Sprintf("%s 预计 %s 低谷出水 %.0f m³/h，仅为设计能力 %.0f%%", p.Name, lowAt.Format("15:04"), low, low/capH*100),
				"evidence": "夜间低谷电价时段，送水泵效率偏离高效区", "action": "低谷时段减开 1 台送水泵，利用清水池调蓄",
				"targets": []gin.H{{"type": "plant", "id": p.ID, "name": p.Name, "command": "00:00–05:00 减开 1 台送水泵，清水池液位不低于 50%"}}})
		}
	}
	for _, p := range phs {
		sugg = append(sugg, gin.H{"level": "orange", "conclusion": fmt.Sprintf("%s 泵组故障，%d 户供水受影响", p.Name, p.Households),
			"evidence": fmt.Sprintf("进水压力 %.2f MPa，出水设定 %.2f MPa", p.InP, p.SetP), "action": "切换备用泵并派运维抢修，必要时启用应急供水车",
			"targets": []gin.H{{"type": "pumphouse", "id": p.ID, "name": p.Name, "command": "切换备用泵组运行，2 小时内到场抢修"}}})
	}
	for i := 0; i < 24; i++ {
		total = append(total, gin.H{"ts": now.Add(-time.Duration(23-i) * time.Hour).UnixMilli(), "actual": supR(totA[i], 0)})
	}
	for i := 0; i < 24; i++ {
		total = append(total, gin.H{"ts": now.Add(time.Duration(i+1) * time.Hour).UnixMilli(), "forecast": supR(totF[i], 0)})
	}
	var st []supKV
	h.DB.Model(&SupDispatchOrder{}).Scopes(in).Select("status as k, count(*) as n").Group("status").Scan(&st)
	resp.OK(c, gin.H{"plants": plOut, "total": total, "suggestions": sugg, "orderStatus": st})
}

func (h *H) supDispatchOrders(c *gin.Context) {
	q := h.DB.Model(&SupDispatchOrder{}).Scopes(supIn(c))
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	var total int64
	q.Count(&total)
	page, size := supPage(c, 6)
	var rows []SupDispatchOrder
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	resp.OK(c, gin.H{"list": rows, "total": total})
}

func (h *H) supDispatchCreate(c *gin.Context) {
	if !supCaps(h, c)["dispCreate"] {
		resp.Fail(c, 403, "调度指令需区域级及以上起草")
		return
	}
	var in struct {
		Reason  string `json:"reason"`
		FromAI  bool   `json:"fromAi"`
		Targets []struct {
			Type    string `json:"type"`
			ID      uint   `json:"id"`
			Command string `json:"command"`
		} `json:"targets"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Targets) == 0 || len(in.Targets) > 10 || len([]rune(in.Reason)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	issuer := supUserName(h, c)
	var out []SupDispatchOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, t := range in.Targets {
			if t.Command == "" || len([]rune(t.Command)) > 120 {
				return fmt.Errorf("指令内容非法")
			}
			var ref SupOrgRef
			name := ""
			switch t.Type {
			case "plant":
				var p SupPlant
				tx.Scopes(supIn(c)).Where("id = ?", t.ID).Limit(1).Find(&p)
				ref, name = p.SupOrgRef, p.Name
			case "pumphouse":
				var p SupPumphouse
				tx.Scopes(supIn(c)).Where("id = ?", t.ID).Limit(1).Find(&p)
				ref, name = p.SupOrgRef, p.Name
			}
			if name == "" {
				return fmt.Errorf("调度对象不在权限范围内")
			}
			o := SupDispatchOrder{SupOrgRef: ref, Code: supCode("GD"), TargetType: t.Type, TargetID: t.ID, TargetName: name, Command: t.Command,
				Reason: in.Reason, Issuer: issuer, Status: "draft", FromAI: in.FromAI}
			if err := tx.Create(&o).Error; err != nil {
				return err
			}
			out = append(out, o)
			time.Sleep(2 * time.Millisecond) // 保证单号毫秒位不重复
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, out)
}

var supDispFlow = map[string]map[string]string{
	"draft":     {"issued": "dispIssue", "rejected": "dispIssue"},
	"issued":    {"executing": "dispExec"},
	"executing": {"done": "dispExec"},
}

func (h *H) supDispatchUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	c.ShouldBindJSON(&in)
	var o SupDispatchOrder
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, 404, "指令不存在或无权访问")
		return
	}
	cap, ok := supDispFlow[o.Status][in.Status]
	if !ok {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", o.Status, in.Status))
		return
	}
	if !supCaps(h, c)[cap] {
		resp.Fail(c, 403, "当前角色无此操作权限（"+supLevelName[supLevel(c)]+"）")
		return
	}
	if err := h.supDispApply(&o, in.Status, cap, supUserName(h, c)); err != nil {
		resp.Fail(c, 409, err.Error())
		return
	}
	resp.OK(c, o)
}

// supDispApply 供水调度指令状态流转落库（乐观并发），驾驶舱与业务系统（/api/biz/order/dispatch）共用。
// cap 为 supDispFlow 给出的能力：dispIssue 记审核人，其余记执行人；调用方负责权限校验。
func (h *H) supDispApply(o *SupDispatchOrder, status, cap, user string) error {
	upd := map[string]any{"status": status}
	if cap == "dispIssue" {
		upd["approver"] = user
	} else {
		upd["executor"] = user
	}
	res := h.DB.Model(&SupDispatchOrder{}).Where("id = ? AND status = ?", o.ID, o.Status).Updates(upd)
	if res.Error != nil || res.RowsAffected == 0 {
		return fmt.Errorf("指令状态已变化，请刷新")
	}
	h.DB.Limit(1).Find(o, o.ID)
	return nil
}
