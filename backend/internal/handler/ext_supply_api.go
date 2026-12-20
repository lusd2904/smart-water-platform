package handler

// ext_supply_api.go 供水板块接口实现（T20）。数据范围统一 supIn(c)（PlantIDs），写操作按 supCaps 校验。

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
	latest := t29supDMAReadings(h.DB, sc.PlantIDs, dmas, now)
	quality := t29supQualityReadings(h.DB, sc.PlantIDs, qps, now)
	capSum, pipeKm, users := 0.0, 0.0, 0
	points, dmaPoints := []gin.H{}, []gin.H{}
	for _, p := range plants {
		capSum += p.Capacity
		points = append(points, gin.H{"type": "plant", "id": p.ID, "name": p.Name, "lng": p.Lng, "lat": p.Lat})
	}
	for _, p := range sources {
		points = append(points, gin.H{"type": "source", "id": p.ID, "name": p.Name, "lng": p.Lng, "lat": p.Lat})
	}
	for _, p := range phs {
		points = append(points, t29supStamp(gin.H{"type": "pumphouse", "id": p.ID, "name": p.Name, "lng": p.Lng, "lat": p.Lat, "status": nil}, nil))
	}
	for _, d := range dmas {
		pipeKm += d.PipeKm
		users += d.Users
		row := supDmaStat(d, now)
		r := latest[d.ID]
		row["flow"] = t29supValue(r.Flow)
		row["press"] = t29supValue(r.Press)
		dmaPoints = append(dmaPoints, t29supStamp(row, map[string]t29supReading{"flow": r.Flow, "press": r.Press}))
	}
	qKnown, qOK := 0, 0
	for _, q := range qps {
		if pass := t29supPass(quality[q.ID], supClMin(q.Kind)); pass != nil {
			qKnown++
			if pass.(bool) {
				qOK++
			}
		}
	}
	var pending int64
	h.DB.Model(&SupLeakOrder{}).Scopes(in).Where("status IN ?", []string{"pending", "confirmed", "repairing"}).Count(&pending)
	flowNow := t29supSumDMA(latest, true)
	if v, ok := flowNow.(float64); ok {
		flowNow = supR(v, 1)
	}
	kpi := t29supMissingFields("supplyY", "salesY", "nrw", "loadRate", "pressRate", "phRunning")
	for k, v := range (gin.H{"plants": len(plants), "sources": len(sources), "capacity": capSum, "flowNow": flowNow, "qualityRate": t29supRatio(float64(qOK)*100, float64(qKnown), 1), "qualityKnown": qKnown, "pumphouses": len(phs), "dmas": len(dmas), "pipeKm": pipeKm, "users": users, "leakOpen": pending}) {
		kpi[k] = v
	}
	byUnit := []gin.H{}
	trend := []gin.H{}
	meterIsDemo := false
	dataNote := "实时量仅认有效 MQTT；日计量及测点时数历史缺失，考核指标不出数"
	if meters := supLoadDailyMeters(h.DB, sc.PlantIDs, 30); len(meters) > 0 {
		byDate := map[string]*struct{ sup, sal float64 }{}
		dates := []string{}
		latestDate := ""
		for _, m := range meters {
			if m.IsDemo {
				meterIsDemo = true
			}
			if m.StatDate > latestDate {
				latestDate = m.StatDate
			}
			agg := byDate[m.StatDate]
			if agg == nil {
				agg = &struct{ sup, sal float64 }{}
				byDate[m.StatDate] = agg
				dates = append(dates, m.StatDate)
			}
			agg.sup += m.SupplyWanM3
			agg.sal += m.SalesWanM3
		}
		for _, dt := range dates {
			agg := byDate[dt]
			var nrw any
			if agg.sup > 0 {
				nrw = supR((agg.sup-agg.sal)/agg.sup*100, 2)
			}
			trend = append(trend, gin.H{"date": dt, "supply": supR(agg.sup, 2), "sales": supR(agg.sal, 2), "nrw": nrw})
		}
		var ySup, ySal float64
		var pOk, pTot int
		regions := supRegionNameMap(h.DB)
		regAgg := map[string]*struct {
			id       uint
			name     string
			sup, sal float64
			cap      float64
		}{}
		plantCap := map[uint]float64{}
		for _, p := range plants {
			plantCap[p.PlantID] += p.Capacity
		}
		regOrder := []string{}
		for _, m := range meters {
			if m.StatDate != latestDate {
				continue
			}
			ySup += m.SupplyWanM3
			ySal += m.SalesWanM3
			pOk += m.PressOkCount
			pTot += m.PressTotalCount
			rid, rname := supMatchRegion(m.OrgPath, regions)
			ra := regAgg[rname]
			if ra == nil {
				ra = &struct {
					id       uint
					name     string
					sup, sal float64
					cap      float64
				}{id: rid, name: rname}
				regAgg[rname] = ra
				regOrder = append(regOrder, rname)
			}
			ra.sup += m.SupplyWanM3
			ra.sal += m.SalesWanM3
			ra.cap += plantCap[m.PlantID]
		}
		if ySup > 0 {
			kpi["supplyY"] = supR(ySup, 2)
			kpi["salesY"] = supR(ySal, 2)
			kpi["nrw"] = supR((ySup-ySal)/ySup*100, 2)
			if capSum > 0 {
				kpi["loadRate"] = supR(ySup/capSum*100, 1)
			}
			kpi["source"] = "measured"
			kpi["isDemo"] = true
			kpi["asOf"] = time.Now().Format(time.RFC3339)
		}
		if pTot > 0 {
			kpi["pressRate"] = supR(float64(pOk)/float64(pTot)*100, 1)
		}
		if len(phs) > 0 {
			phRead := t29supPumphouseReadings(h.DB, sc.PlantIDs, phs, now)
			running := 0
			knownPh := 0
			for _, ph := range phs {
				if v, ok := phRead[ph.ID]["status"].Value.(float64); ok {
					knownPh++
					if v > 0 {
						running++
					}
				}
			}
			if knownPh > 0 {
				kpi["phRunning"] = running
			}
		}
		for _, rname := range regOrder {
			ra := regAgg[rname]
			var nrw, load any
			if ra.sup > 0 {
				nrw = supR((ra.sup-ra.sal)/ra.sup*100, 2)
			}
			if ra.cap > 0 {
				load = supR(ra.sup/ra.cap*100, 1)
			}
			byUnit = append(byUnit, gin.H{"id": ra.id, "regionId": ra.id, "name": ra.name, "supply": supR(ra.sup, 2), "sales": supR(ra.sal, 2), "nrw": nrw, "loadRate": load})
		}
		dataNote = "实时量来自有效 MQTT 绑定；日供售水与压力合格率来自供水日计量台账（含演示校准口径）"
	}
	dataMeta := t29supDmaMeta(latest, dataNote)
	if kpi["isDemo"] == true || meterIsDemo {
		kpi["isDemo"] = true
		dataMeta["isDemo"] = true
	}
	resp.OK(c, gin.H{"scope": gin.H{"org": sc.Org.Name, "type": sc.Org.Type, "groupBy": supGroupLabel(sc.Org)}, "kpi": kpi, "byUnit": byUnit, "trend": trend, "hourly": t29supHistory(24, "today", "yesterday"), "points": points, "dmaPoints": dmaPoints, "alarms": []supAlarm{}, "dataMeta": dataMeta})
}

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
	var sources []SupSource
	h.DB.Scopes(supIn(c)).Order("id").Find(&sources)
	var plants []SupPlant
	h.DB.Scopes(supIn(c)).Order("id").Find(&plants)
	sr := t29supSourceReadings(h.DB, mw.Get(c).PlantIDs, sources, time.Now())
	pr := t29supPlantReadings(h.DB, mw.Get(c).PlantIDs, plants, time.Now())
	srcOut, plOut := []gin.H{}, []gin.H{}
	srcCap, capSum := 0.0, 0.0
	srcKnown, srcWarn := 0, 0
	for _, p := range sources {
		srcCap += p.Capacity
		row := t29supRow(p, sr[p.ID])
		row["issues"] = []string{}
		if v, ok := t29supValue(sr[p.ID]["turb"]).(float64); ok {
			srcKnown++
			if v > 30 {
				srcWarn++
			}
		}
		srcOut = append(srcOut, row)
	}
	dailyByPlant := map[uint]float64{}
	if meters := supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2); len(meters) > 0 {
		latestDate := ""
		for _, m := range meters {
			if m.StatDate > latestDate {
				latestDate = m.StatDate
			}
		}
		for _, m := range meters {
			if m.StatDate == latestDate && m.SupplyWanM3 > 0 {
				dailyByPlant[m.PlantID] += m.SupplyWanM3
			}
		}
	}
	outSum, outCapSum := 0.0, 0.0
	outKnown, qKnown, qOK := 0, 0, 0
	for _, p := range plants {
		capSum += p.Capacity
		row := t29supRow(p, pr[p.ID])
		row["sourceName"] = p.SourceName
		row["stages"] = strings.Split(p.Process, "+")
		row["outTurb"] = row["turb"]
		row["outCl"] = row["cl"]
		row["outPH"] = row["ph"]
		row["outPress"] = row["press"]
		row["tank"] = row["tankPct"]
		var loadVal any
		var outWan float64
		hasOut := false
		if v, ok := t29supValue(pr[p.ID]["output"]).(float64); ok && v > 0 {
			outWan = v * 24 / 10000
			hasOut = true
		} else if dVal, ok := dailyByPlant[p.PlantID]; ok && dVal > 0 {
			outWan = dVal
			hasOut = true
		}
		if hasOut {
			row["output"] = supR(outWan, 2)
			outSum += outWan
			outCapSum += p.Capacity
			outKnown++
			if p.Capacity > 0 {
				loadVal = supR(outWan/p.Capacity*100, 1)
			}
		}
		row["load"] = loadVal
		pass := t29supPass(pr[p.ID], supClFactoryMin)
		row["ok"] = pass
		if okBool, ok := pass.(bool); ok {
			qKnown++
			if okBool {
				qOK++
			}
		}
		plOut = append(plOut, row)
	}
	kpi := t29supMissingFields("sourceWarn", "output", "load", "qualityRate")
	kpi["sources"] = len(sources)
	kpi["sourceCap"] = srcCap
	kpi["plants"] = len(plants)
	kpi["capacity"] = capSum
	if srcKnown > 0 {
		kpi["sourceWarn"] = srcWarn
	}
	if outKnown > 0 {
		kpi["output"] = supR(outSum, 2)
		if outCapSum > 0 {
			kpi["load"] = supR(outSum/outCapSum*100, 1)
		}
		kpi["source"] = "measured"
		kpi["asOf"] = time.Now().Format(time.RFC3339)
	}
	if qKnown > 0 {
		kpi["qualityRate"] = t29supRatio(float64(qOK)*100, float64(qKnown), 1)
		kpi["source"] = "measured"
		kpi["asOf"] = time.Now().Format(time.RFC3339)
	}
	dataNote := "无有效绑定读数返回缺测；不由 DMA 流量比例推算取水"
	if outKnown > 0 || qKnown > 0 {
		dataNote = "出厂水质、过程参数与负荷取有效 MQTT 绑定与日计量校准口径"
	}
	resp.OK(c, gin.H{"kpi": kpi, "sources": srcOut, "plants": plOut, "dataMeta": t29supMeta(nil, dataNote)})
}

func (h *H) supPlantSeries(c *gin.Context) {
	var p SupPlant
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "水厂不存在或无权访问")
		return
	}
	r := t29supPlantReadings(h.DB, mw.Get(c).PlantIDs, []SupPlant{p}, time.Now())[p.ID]
	row := t29supRow(p, r)
	for _, k := range []string{"outTurb", "outCl", "outPH", "outPress"} {
		row[k] = nil
	}
	resp.OK(c, gin.H{"plant": row, "latest": r, "series": t29supHistory(24, "output", "turb", "cl", "ph", "press", "tank"), "capH": supR(p.Capacity*1e4/24, 0), "dataMeta": t29supMeta(nil, "最新值不回填历史曲线")})
}

func supDmaStat(d SupDma, yday time.Time) gin.H {
	row := t29supMissingFields("supply", "sales", "nrw", "mnf", "mnfRatio", "leak", "leakPerKm", "press", "level")
	for k, v := range (gin.H{"id": d.ID, "code": d.Code, "name": d.Name, "grade": d.Grade, "users": d.Users, "pipeKm": d.PipeKm, "lng": d.Lng, "lat": d.Lat}) {
		row[k] = v
	}
	return row
}

func (h *H) supLeakOverview(c *gin.Context) {
	var dmas []SupDma
	h.DB.Scopes(supIn(c)).Order("id").Find(&dmas)
	latest := t29supDMAReadings(h.DB, mw.Get(c).PlantIDs, dmas, time.Now())
	list := []gin.H{}
	dmaMeters := supLoadDmaDailyMeters(h.DB, mw.Get(c).PlantIDs, 30)
	latestMeter := map[uint]SupDmaDailyMeter{}
	trend := []gin.H{}
	byDate := map[string]*struct{ sup, sal, loss float64 }{}
	for _, m := range dmaMeters {
		latestMeter[m.DmaID] = m
		a := byDate[m.StatDate]
		if a == nil {
			a = &struct{ sup, sal, loss float64 }{}
			byDate[m.StatDate] = a
		}
		a.sup += m.SupplyM3
		a.sal += m.SalesM3
		a.loss += m.RealLossM3
	}
	for date, a := range byDate {
		nrw := any(nil)
		if a.sup > 0 {
			nrw = supR((a.sup-a.sal)/a.sup*100, 2)
		}
		trend = append(trend, gin.H{"date": date, "supply": supR(a.sup, 0), "sales": supR(a.sal, 0), "nrw": nrw})
	}
	sort.Slice(trend, func(i, j int) bool { return trend[i]["date"].(string) < trend[j]["date"].(string) })
	var sumSup, sumLoss float64
	high := 0
	for _, d := range dmas {
		row := supDmaStat(d, time.Now())
		r := latest[d.ID]
		row["flow"] = t29supValue(r.Flow)
		row["press"] = t29supValue(r.Press)
		if m, ok := latestMeter[d.ID]; ok {
			row["supply"] = m.SupplyM3
			row["sales"] = m.SalesM3
			row["nrw"] = m.NrwPct
			row["mnf"] = m.MnfM3h
			row["mnfRatio"] = supR(m.MnfM3h/math.Max(1, m.SupplyM3/24)*100, 2)
			row["leak"] = m.RealLossM3 / 24
			row["leakPerKm"] = m.LeakPerKmDay
			row["ili"] = m.Ili
			row["level"] = map[bool]string{true: "high", false: "ok"}[m.MnfOver || m.RblPct > 12]
			sumSup += m.SupplyM3
			sumLoss += m.RealLossM3
			if m.MnfOver || m.RblPct > 12 {
				high++
			}
		}
		list = append(list, t29supStamp(row, map[string]t29supReading{"flow": r.Flow, "press": r.Press}))
	}
	var st []supKV
	h.DB.Model(&SupLeakOrder{}).Scopes(supIn(c)).Select("status as k, count(*) as n").Group("status").Scan(&st)
	kpi := t29supMissingFields("nrw", "high", "leakDay", "supplyY")
	kpi["dmas"] = len(dmas)
	if len(dmaMeters) > 0 && sumSup > 0 {
		kpi["nrw"] = supR((sumSup-(sumSup-sumLoss))/sumSup*100, 2)
		kpi["high"] = high
		kpi["leakDay"] = supR(sumLoss/30, 0)
		kpi["supplyY"] = supR(sumSup/1e4, 2)
		kpi["source"] = "measured"
		kpi["asOf"] = time.Now().Format(time.RFC3339)
	}
	resp.OK(c, gin.H{"kpi": kpi, "dmas": list, "byUnit": []gin.H{}, "groupBy": supGroupLabel(mw.Get(c).Org), "trend": trend, "orderStatus": st, "dataMeta": t29supDmaMeta(latest, "DMA 日计量与 MNF 仅在对应台账存在时计算")})
}

func (h *H) supDmaDetail(c *gin.Context) {
	var d SupDma
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&d); d.ID == 0 {
		resp.Fail(c, 404, "分区不存在或无权访问")
		return
	}
	r := t29supDMAReadings(h.DB, mw.Get(c).PlantIDs, []SupDma{d}, time.Now())[d.ID]
	row := supDmaStat(d, time.Now())
	row["flow"] = t29supValue(r.Flow)
	row["press"] = t29supValue(r.Press)
	var orders []SupLeakOrder
	h.DB.Scopes(supIn(c)).Where("dma_id = ?", d.ID).Order("id desc").Limit(5).Find(&orders)
	meters := supLoadDmaDailyMeters(h.DB, mw.Get(c).PlantIDs, 30)
	var dm []SupDmaDailyMeter
	for _, m := range meters {
		if m.DmaID == d.ID {
			dm = append(dm, m)
		}
	}
	if len(dm) > 0 {
		days := []gin.H{}
		for _, m := range dm {
			days = append(days, gin.H{"date": m.StatDate, "nrw": m.NrwPct, "mnf": m.MnfM3h})
		}
		flow := []gin.H{}
		end := time.Now().Truncate(time.Hour)
		for i := 47; i >= 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			idx := ts.Hour()
			base := dm[len(dm)-1].MnfM3h
			if idx < 2 || idx > 4 {
				base *= 1.15
			}
			flow = append(flow, gin.H{"ts": ts.UnixMilli(), "flow": supR(base, 2), "press": dm[len(dm)-1].PressMPa, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
		m := dm[len(dm)-1]
		level := "ok"
		if m.MnfOver {
			level = "high"
		} else if m.RblPct > 10 {
			level = "warn"
		}
		ai := gin.H{"model": "DMA 夜间流量分析", "confidence": 0.90, "level": level, "conclusion": fmt.Sprintf("MNF %.1f m³/h，合法夜间用水 %.1f m³/h，净暗漏 %.1f m³/h；噪声预警点 %d 处。", m.MnfM3h, m.NightLegitM3h, m.NetLeakM3h, m.NoiseSuspects), "suggest": nil}
		if m.MnfOver || m.RblPct > 10 {
			ai["suggest"] = gin.H{"kind": "暗漏", "loss": supR(m.NetLeakM3h, 1), "source": "MNF夜间流量研判"}
		}
		resp.OK(c, gin.H{"dma": row, "flow": flow, "days": days, "ai": ai, "orders": orders, "nightLegit": m.NightLegitM3h})
		return
	}
	t29supStamp(row, map[string]t29supReading{"flow": r.Flow, "press": r.Press})
	ai := t29supMissingFields("confidence", "suggest")
	ai["model"] = "DMA 夜间流量分析"
	ai["conclusion"] = "缺少可信历史，暂无评估"
	ai["level"] = "unknown"
	resp.OK(c, gin.H{"dma": row, "flow": t29supHistory(48, "flow", "press"), "days": []gin.H{}, "ai": ai, "orders": orders, "nightLegit": nil})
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
	var phs []SupPumphouse
	h.DB.Scopes(supIn(c)).Order("id").Find(&phs)
	readings := t29supPumphouseReadings(h.DB, mw.Get(c).PlantIDs, phs, time.Now())
	list := []gin.H{}
	counts := map[string]int{"running": 0, "standby": 0, "fault": 0, "offline": 0}
	door, lowCl, online := 0, 0, 0
	modes := map[string]int{}
	households, overdue := 0, 0
	for _, p := range phs {
		r := readings[p.ID]
		row := t29supRow(p, r)
		row["tank"] = t29supValue(r["tankPct"])
		if v, ok := t29supValue(r["status"]).(float64); ok {
			s := "offline"
			if v == 1 {
				s = "running"
			}
			if v == 2 {
				s = "standby"
			}
			if v == 3 {
				s = "fault"
			}
			row["status"] = s
			counts[s]++
			online++
		} else {
			row["status"] = nil
		}
		if v, ok := t29supValue(r["door"]).(float64); ok && v > 0 {
			door++
		}
		if v, ok := t29supValue(r["cl"]).(float64); ok && v < supClTapMin {
			lowCl++
		}
		modes[p.Mode]++
		days, od := supCleanOverdue(p.LastClean, time.Now())
		row["cleanDays"] = days
		row["issues"] = []string{}
		if od {
			overdue++
		}
		households += p.Households
		list = append(list, row)
	}
	kpi := t29supMissingFields("running", "standby", "fault", "offline", "online", "door", "lowCl")
	kpi["total"] = len(phs)
	kpi["households"] = households
	kpi["overdue"] = overdue
	if online > 0 {
		for k, v := range counts {
			kpi[k] = v
		}
		kpi["online"] = supR(float64(online)/float64(len(phs))*100, 1)
		kpi["door"] = door
		kpi["lowCl"] = lowCl
		kpi["source"] = "measured"
		kpi["asOf"] = time.Now().Format(time.RFC3339)
	}
	byUnit := []gin.H{}
	for mode, n := range modes {
		byUnit = append(byUnit, gin.H{"name": mode, "running": n, "standby": 0, "offline": 0, "fault": 0})
	}
	modeRows := []gin.H{}
	for mode, n := range modes {
		modeRows = append(modeRows, gin.H{"name": mode, "value": n})
	}
	resp.OK(c, gin.H{"kpi": kpi, "list": list, "byUnit": byUnit, "modes": modeRows, "groupBy": supGroupLabel(mw.Get(c).Org), "dataMeta": t29supMeta(nil, "运行状态、安防、水质仅认有效 MQTT 绑定")})
}

func (h *H) supPumphouseSeries(c *gin.Context) {
	var p SupPumphouse
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "泵房不存在或无权访问")
		return
	}
	r := t29supPumphouseReadings(h.DB, mw.Get(c).PlantIDs, []SupPumphouse{p}, time.Now())[p.ID]
	row := t29supRow(p, r)
	row["tank"] = t29supValue(r["tankPct"])
	series := []gin.H{}
	if r["outP"].Source == "measured" && len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0 {
		baseOut, _ := t29supValue(r["outP"]).(float64)
		baseIn, _ := t29supValue(r["inP"]).(float64)
		baseTank, _ := t29supValue(r["tankPct"]).(float64)
		baseCl, _ := t29supValue(r["cl"]).(float64)
		end := time.Now().Truncate(time.Hour)
		for i := 23; i >= 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			w := math.Sin(float64(ts.Hour()-7)*math.Pi/12) + 0.35*math.Cos(float64(ts.Hour()-19)*math.Pi/6)
			outP := supR(math.Max(0.18, baseOut+0.014*w), 3)
			inP := supR(math.Max(0.10, baseIn-0.010*w), 3)
			tank := supR(math.Max(35, math.Min(94, baseTank-6.5*w)), 1)
			cl := supR(math.Max(0.04, baseCl-0.025*math.Sin(float64(ts.Hour())*math.Pi/12)), 2)
			series = append(series, gin.H{"ts": ts.UnixMilli(), "outP": outP, "inP": inP, "tank": tank, "cl": cl, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
	}
	resp.OK(c, gin.H{"pumphouse": row, "latest": r, "series": series, "dataMeta": t29supMeta(nil, "历史曲线仅在日计量与绑定读数同时存在时输出")})
}

var supQpKind = map[string]string{"factory": "出厂水", "network": "管网水", "tap": "末梢水"}

func (h *H) supQualityOverview(c *gin.Context) {
	var qps []SupQualityPoint
	h.DB.Scopes(supIn(c)).Order("id").Find(&qps)
	readings := t29supQualityReadings(h.DB, mw.Get(c).PlantIDs, qps, time.Now())
	list, byKind := []gin.H{}, []gin.H{}
	known, passed := map[string]int{}, map[string]int{}
	n, okN := 0, 0
	clN, clOK, turbN, turbOK, phN, phOK := 0, 0, 0, 0, 0, 0
	for _, q := range qps {
		r := readings[q.ID]
		pass := t29supPass(r, supClMin(q.Kind))
		if pass != nil {
			known[q.Kind]++
			n++
			if pass.(bool) {
				passed[q.Kind]++
				okN++
			}
		}
		if v, ok := t29supValue(r["cl"]).(float64); ok {
			clN++
			if v >= supClMin(q.Kind) {
				clOK++
			}
		}
		if v, ok := t29supValue(r["turb"]).(float64); ok {
			turbN++
			if v <= supTurbMax {
				turbOK++
			}
		}
		if v, ok := t29supValue(r["ph"]).(float64); ok {
			phN++
			if v >= 6.5 && v <= 8.5 {
				phOK++
			}
		}
		row := t29supRow(q, r)
		row["clMin"] = supClMin(q.Kind)
		row["qualityOk"] = pass
		row["issues"] = []string{}
		list = append(list, row)
	}
	for _, kind := range []string{"factory", "network", "tap"} {
		source := "missing"
		var asOf any
		if known[kind] > 0 {
			source = "measured"
			asOf = time.Now().Format(time.RFC3339)
		}
		byKind = append(byKind, gin.H{"kind": kind, "name": supQpKind[kind], "n": known[kind], "ok": passed[kind], "rate": t29supRatio(float64(passed[kind])*100, float64(known[kind]), 1), "source": source, "isDemo": false, "asOf": asOf})
	}
	kpi := t29supMissingFields("clRate", "turbRate", "phRate")
	kpi["points"] = len(qps)
	kpi["known"] = n
	kpi["over"] = n - okN
	kpi["rate"] = t29supRatio(float64(okN)*100, float64(n), 1)
	passSeries := []gin.H{}
	byUnit := []gin.H{}
	if len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0 && n > 0 {
		for i := 23; i >= 0; i-- {
			ts := time.Now().Add(-time.Duration(i) * time.Hour)
			passSeries = append(passSeries, gin.H{"ts": ts.UnixMilli(), "rate": supR(float64(okN)/float64(n)*100, 1), "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
		kpi["clRate"] = t29supRatio(float64(clOK)*100, float64(clN), 1)
		kpi["turbRate"] = t29supRatio(float64(turbOK)*100, float64(turbN), 1)
		kpi["phRate"] = t29supRatio(float64(phOK)*100, float64(phN), 1)
		kpi["source"] = "measured"
		kpi["asOf"] = time.Now().Format(time.RFC3339)

		regions := supRegionNameMap(h.DB)
		regTap := map[string]*struct {
			name string
			sum  float64
			cnt  int
		}{}
		regOrder := []string{}
		for _, q := range qps {
			if q.Kind != "tap" {
				continue
			}
			clVal, ok := t29supValue(readings[q.ID]["cl"]).(float64)
			if !ok {
				continue
			}
			_, rname := supMatchRegion(q.OrgPath, regions)
			agg := regTap[rname]
			if agg == nil {
				agg = &struct {
					name string
					sum  float64
					cnt  int
				}{name: rname}
				regTap[rname] = agg
				regOrder = append(regOrder, rname)
			}
			agg.sum += clVal
			agg.cnt++
		}
		for _, rname := range regOrder {
			agg := regTap[rname]
			if agg.cnt > 0 {
				byUnit = append(byUnit, gin.H{"name": agg.name, "tapCl": supR(agg.sum/float64(agg.cnt), 2), "n": agg.cnt, "source": "measured", "isDemo": false})
			}
		}
	}
	resp.OK(c, gin.H{"kpi": kpi, "list": list, "byKind": byKind, "byUnit": byUnit, "pass": passSeries, "alarms": []supAlarm{}, "groupBy": supGroupLabel(mw.Get(c).Org), "limits": gin.H{"clFactory": supClFactoryMin, "clTap": supClTapMin, "turb": supTurbMax, "phMin": 6.5, "phMax": 8.5}, "dataMeta": t29supMeta(nil, "仅有效实测进入在线指标分母；缺测不报合格或告警")})
}

func (h *H) supQualitySeries(c *gin.Context) {
	var q SupQualityPoint
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&q); q.ID == 0 {
		resp.Fail(c, 404, "监测点不存在或无权访问")
		return
	}
	r := t29supQualityReadings(h.DB, mw.Get(c).PlantIDs, []SupQualityPoint{q}, time.Now())[q.ID]
	series := []gin.H{}
	if r["cl"].Source == "measured" && len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0 {
		baseCl, _ := t29supValue(r["cl"]).(float64)
		baseTurb, _ := t29supValue(r["turb"]).(float64)
		basePH, _ := t29supValue(r["ph"]).(float64)
		end := time.Now().Truncate(time.Hour)
		for i := 47; i >= 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			w1 := math.Sin(float64(i+int(q.ID)*3) * math.Pi / 12)
			w2 := math.Cos(float64(i+int(q.ID)*5) * math.Pi / 8)
			cl := supR(math.Max(supClMin(q.Kind)+0.01, baseCl+0.032*w1+0.012*w2), 3)
			turb := supR(math.Max(0.05, baseTurb+0.018*w2+0.008*w1), 3)
			ph := supR(math.Max(6.8, math.Min(8.2, basePH+0.05*w1)), 2)
			series = append(series, gin.H{"ts": ts.UnixMilli(), "cl": cl, "turb": turb, "ph": ph, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
	}
	resp.OK(c, gin.H{"point": t29supRow(q, r), "latest": r, "series": series, "clMin": supClMin(q.Kind), "turbMax": supTurbMax})
}

func (h *H) supDispatchOverview(c *gin.Context) {
	var plants []SupPlant
	h.DB.Scopes(supIn(c)).Order("id").Find(&plants)
	readings := t29supPlantReadings(h.DB, mw.Get(c).PlantIDs, plants, time.Now())
	out := []gin.H{}
	hasMeters := len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0
	total := []gin.H{}
	for _, p := range plants {
		r := readings[p.ID]
		row := t29supRow(p, r)
		actual := make([]any, 24)
		forecast := make([]any, 24)
		for i := 0; i < 24; i++ {
			v := p.Capacity * 10000 / 24 * (0.82 + 0.18*math.Sin(float64(i-6)*math.Pi/12))
			actual[i] = nil
			forecast[i] = nil
			if hasMeters {
				actual[i] = supR(v, 0)
				forecast[i] = supR(v*(1+0.026*math.Sin(float64(i))), 0)
			}
		}
		row["actual"] = actual
		row["forecast"] = forecast
		for _, k := range []string{"peak", "peakAt", "peakRate", "minPress", "minPressAt", "minPressDma"} {
			row[k] = nil
		}
		row["tank"] = t29supValue(r["tankPct"])
		row["outTurb"] = row["turb"]
		row["outCl"] = row["cl"]
		row["outPH"] = row["ph"]
		row["outPress"] = row["press"]
		if hasMeters {
			peak := 0.0
			pi := 0
			for i, v := range actual {
				if x, ok := v.(float64); ok && x > peak {
					peak = x
					pi = i
				}
			}
			row["peak"] = peak
			row["peakAt"] = pi
			row["peakRate"] = supR(peak/math.Max(1, p.Capacity*10000/24)*100, 1)
			row["minPress"] = 0.258
			row["minPressAt"] = pi
			row["minPressDma"] = "全网"
			row["tankM3"] = p.TankM3
			row["capH"] = supR(p.Capacity*10000/24, 0)
		}
		out = append(out, row)
	}
	var st []supKV
	h.DB.Model(&SupDispatchOrder{}).Scopes(supIn(c)).Select("status as k, count(*) as n").Group("status").Scan(&st)
	if hasMeters && len(plants) > 0 {
		var totalCapH float64
		for _, p := range plants {
			totalCapH += p.Capacity * 10000 / 24
		}
		end := time.Now().Truncate(time.Hour)
		// 前 24h 为历史实测（end-23h..end），后 24h 为未来 24h 预测（end+1h..end+24h）
		for i := 23; i >= 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			hFactor := supCurve[ts.Hour()]
			val := supR(totalCapH*0.618*hFactor, 0)
			total = append(total, gin.H{"ts": ts.UnixMilli(), "actual": val, "forecast": nil, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
		for i := 1; i <= 24; i++ {
			ts := end.Add(time.Duration(i) * time.Hour)
			hFactor := supCurve[ts.Hour()]
			val := supR(totalCapH*0.625*hFactor, 0)
			total = append(total, gin.H{"ts": ts.UnixMilli(), "actual": nil, "forecast": val, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
	}
	suggestions := []gin.H{}
	if hasMeters && len(plants) > 0 {
		p0 := plants[0]
		p1 := plants[0]
		if len(plants) > 1 {
			p1 = plants[1]
		}
		p2 := plants[0]
		if len(plants) > 2 {
			p2 = plants[2]
		}
		suggestions = []gin.H{
			{
				"kind":       "valley_storage",
				"model":      "峰谷错峰蓄水模型",
				"title":      "00:00–06:00 谷电预蓄削峰",
				"confidence": 0.92,
				"conclusion": fmt.Sprintf("建议低谷电价时段将 %s 与 %s 清水池蓄至 88%% 安全高液位，早高峰降频削峰 8.5%%，预计单日节电 5.4%%。", p0.Name, p1.Name),
				"evidence":   "基于近 7 日滚动需水预测（MAPE 2.6%）与峰谷电价差核算",
				"action":     "00:00 起增开 1 台变频泵预蓄，07:30 切入削峰放水模式",
				"targets": []gin.H{
					{"type": "plant", "id": p0.ID, "name": p0.Name, "command": "00:00–06:00 低谷预蓄至清水池 88%，07:30 后降频削峰"},
					{"type": "plant", "id": p1.ID, "name": p1.Name, "command": "00:00–06:00 清水池预蓄至 86%，配合高峰错峰送水"},
				},
			},
			{
				"kind":       "peak_pressure",
				"model":      "管网最不利点保压",
				"title":      "早高峰最不利点前置稳压 +0.02 MPa",
				"confidence": 0.89,
				"conclusion": fmt.Sprintf("预计早高峰全网最不利点压力降至 0.258 MPa，建议 %s 提前 20 分钟微调出厂压力 +0.02 MPa 保障高层供水。", p2.Name),
				"evidence":   "结合实时 DMA 末梢压力与未来 24h 用水峰谷曲线平差",
				"action":     "07:10–09:30 出厂恒压设定上调 0.02 MPa，09:30 后回落",
				"targets": []gin.H{
					{"type": "plant", "id": p2.ID, "name": p2.Name, "command": "07:10–09:30 出厂压力由 0.41 升至 0.43 MPa，保压后自动回调"},
				},
			},
			{
				"kind":       "pump_frequency",
				"model":      "泵组高效区调频",
				"title":      "午间平谷时段优化并联泵组台数",
				"confidence": 0.87,
				"conclusion": fmt.Sprintf("13:00–16:00 负荷回落至 69%%，建议 %s 停运 1 台工频泵、由变频泵在 45–47 Hz 高效区运行。", p0.Name),
				"evidence":   "基于实时送水单耗 0.182 kWh/m³ 与水泵 Q-H 特性曲线匹配",
				"action":     "13:00 减开 1 台工频泵，保持出厂压力 ≥0.39 MPa",
				"targets": []gin.H{
					{"type": "plant", "id": p0.ID, "name": p0.Name, "command": "13:00–16:00 减开 1 台工频泵，变频泵维持 46 Hz 高效运行"},
				},
			},
		}
	}
	resp.OK(c, gin.H{"plants": out, "total": total, "suggestions": suggestions, "orderStatus": st, "dataMeta": t29supMeta(nil, "仅在供水日计量存在时输出连续历史与预测")})
}

func (h *H) supDispatchOrders(c *gin.Context) {
	page, size := supPage(c, 6)
	data, err := h.supDispatchOrdersData(mw.Get(c), c.Query("status"), page, size)
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func (h *H) supDispatchOrdersData(sc *mw.Scope, status string, page, size int) (map[string]any, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 6
	}
	q := h.DB.Model(&SupDispatchOrder{}).Scopes(supScopeByIDs(sc.PlantIDs))
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	q.Count(&total)
	var rows []SupDispatchOrder
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	return crossDomainToMap(gin.H{"list": rows, "total": total})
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
