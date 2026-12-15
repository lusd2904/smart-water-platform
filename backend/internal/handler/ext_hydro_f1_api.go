package handler

// ext_hydro_f1_api.go 水利 T25 第 4 批 F1 接口。
// 数据范围：plant_id IN mw.Get(c).PlantIDs，并套用与 supIn 相同的 org_path 前缀。PlantIDs 为空时返回空集。

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/hydro")
		g.GET("/rain/defense", h.hydF1RainDefense)
		g.GET("/reservoir/features", h.hydF1ResFeatures)
		g.GET("/reservoir/gates", h.hydF1Gates)
		g.GET("/project/safety", h.hydF1Safety)
		g.GET("/project/safety/points/:id/series", h.hydF1SafetySeries)
		if err := hydF1Migrate(h); err != nil {
			log.Printf("[hydro-f1] migrate: %v", err)
		}
	})
}

func hydF1Calibers() gin.H {
	return gin.H{
		"rainCapMm": hydF1Caliber, "storageWan": hydF1Caliber, "remainToLimitWan": hydF1Caliber,
		"remainToHighWan": hydF1Caliber, "flow": hydF1Caliber, "actualPct": hydF1Caliber,
		"cmdPct": hydF1Caliber, "diffPct": hydF1Caliber, "reportRate": hydF1Caliber,
		"value": hydF1Caliber, "forecastMm": hydF1Caliber, "overdueYears": hydF1Caliber,
		"level": hydF1Caliber, "inflow": hydF1Caliber, "outflow": hydF1Caliber,
	}
}

func hydF1Meta() gin.H {
	return gin.H{"note": hydF1Note, "caliber": hydF1Caliber, "calibers": hydF1Calibers()}
}

// hydF1Scope 厂站名单 + 组织路径前缀。空 PlantIDs 不返回行。
func hydF1Scope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	ids := append([]uint(nil), sc.PlantIDs...)
	path := sc.Org.Path
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 {
			return db.Where("1 = 0")
		}
		q := db.Where("plant_id IN ?", ids)
		if path != "" {
			q = q.Where("org_path LIKE ?", path+"%")
		}
		return q
	}
}

func hydF1Rate(arrived, total int) any {
	if total <= 0 {
		return nil
	}
	return supR(float64(arrived)/float64(total)*100, 1)
}

func hydF1LagMin(last, now time.Time) int {
	if !last.Before(now) {
		return 0
	}
	return int(now.Sub(last).Minutes())
}

func hydF1Operator(id uint) string {
	if len(supStaff) == 0 {
		return "值班员"
	}
	return supStaff[int(id)%len(supStaff)]
}

func (h *H) hydF1RainDefense(c *gin.Context) {
	var sts []HydStation
	h.DB.Scopes(hydF1Scope(c)).Order("id").Find(&sts)
	var pts []HydSafetyPoint
	h.DB.Scopes(hydF1Scope(c)).Order("id").Find(&pts)
	now := time.Now()
	out := hydF1Meta()
	out["meteo"] = hydF1Meteo(sts, now)
	out["hydro"] = hydF1StationReport(sts, now)
	out["eng"] = hydF1PointReport(pts, now)
	quality, collectedAt := hydQualityGood, &now
	if len(sts)+len(pts) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	hydSetQuality(out, hydSourceEstimated, quality, collectedAt)
	resp.OK(c, out)
}

func hydF1Meteo(sts []HydStation, now time.Time) gin.H {
	now = now.Truncate(time.Hour)
	f1, f3, f6, f24 := 0.0, 0.0, 0.0, 0.0
	cover, maxH, maxName := 0, 0.0, ""
	if n := len(sts); n > 0 {
		avg := func(hours int) float64 {
			s := 0.0
			for _, st := range sts {
				s += hydFuture(st, now, hours)
			}
			return supR(s/float64(n), 1)
		}
		f1, f3, f6, f24 = avg(1), avg(3), avg(6), avg(24)
		for _, st := range sts {
			wet, peak := false, 0.0
			for i := 1; i <= 6; i++ {
				v := hydRainAt(st, now.Add(time.Duration(i)*time.Hour))
				if i <= 3 && v > 0 {
					wet = true
				}
				if v > peak {
					peak = v
				}
			}
			if wet {
				cover++
			}
			if maxName == "" || peak > maxH {
				maxH, maxName = peak, st.Name
			}
		}
	}
	dirs := []string{"东北", "偏东", "东南", "偏南", "西南", "偏西", "西北", "偏北"}
	dir := dirs[int(supU01(uint64(supDayIdx(now)), 91)*float64(len(dirs)))%len(dirs)]
	pct := 0
	if len(sts) > 0 {
		pct = int(math.Round(float64(cover) / float64(len(sts)) * 100))
	}
	radar := "当前范围没有雨量站或水文站，演示雷达无法落在测站上。"
	if len(sts) > 0 {
		radar = fmt.Sprintf("演示雷达说明：未来 3 小时回波覆盖约 %d%% 测站（%d/%d），未来 6 小时最大小时雨强 %.1f mm（%s），回波整体向%s移动。预报由雨量函数向未来小时外推，不是气象部门报文。", pct, cover, len(sts), maxH, maxName, dir)
	}
	var coverPct, maxHour any = pct, supR(maxH, 1)
	var maxStation any = maxName
	quality, collectedAt := hydQualityGood, &now
	forecast := []gin.H{
		{"hours": 1, "mm": f1, "caliber": hydF1Caliber},
		{"hours": 3, "mm": f3, "caliber": hydF1Caliber},
		{"hours": 6, "mm": f6, "caliber": hydF1Caliber},
		{"hours": 24, "mm": f24, "caliber": hydF1Caliber},
	}
	if len(sts) == 0 {
		coverPct, maxHour, maxStation = nil, nil, nil
		quality, collectedAt = hydQualityMissing, nil
		for _, row := range forecast {
			row["mm"] = nil
			hydSetQuality(row, hydSourceEstimated, hydQualityMissing, nil)
		}
	} else {
		for _, row := range forecast {
			hydSetQuality(row, hydSourceEstimated, hydQualityGood, &now)
		}
	}
	out := gin.H{
		"caliber": hydF1Caliber, "rule": hydF1RadarRule, "radar": radar,
		"coverPct": coverPct, "maxHourMm": maxHour, "maxStation": maxStation, "direction": dir, "forecast": forecast,
	}
	hydSetQuality(out, hydSourceEstimated, quality, collectedAt)
	return out
}

func hydF1StationReport(sts []HydStation, now time.Time) gin.H {
	items := make([]gin.H, 0, len(sts))
	misses := make([]gin.H, 0)
	arrived := 0
	stale, missing := 0, 0
	var latest time.Time
	for _, s := range sts {
		last := hydF1LastSeen(s.ID, hydF1StaSalt, now)
		ok := hydF1Arrived(last, now, hydF1HydroLimit)
		if ok {
			arrived++
		}
		if last.After(latest) {
			latest = last
		}
		row := gin.H{
			"id": s.ID, "name": s.Name, "code": s.Code, "kind": s.Kind, "plantId": s.PlantID,
			"lastTs": last.UnixMilli(), "lagMin": hydF1LagMin(last, now), "arrived": ok, "caliber": hydF1Caliber,
		}
		meta := hydArrivalQuality(last, now, hydF1HydroLimit)
		if meta["quality"] == hydQualityStale {
			stale++
		}
		if meta["quality"] == hydQualityMissing {
			missing++
		}
		for key, value := range meta {
			row[key] = value
		}
		items = append(items, row)
		if !ok {
			misses = append(misses, row)
		}
	}
	sort.SliceStable(misses, func(i, j int) bool { return misses[i]["lagMin"].(int) > misses[j]["lagMin"].(int) })
	out := gin.H{
		"caliber": hydF1Caliber, "rule": hydF1HydroRule,
		"heartbeat": "1 小时", "limitHours": 2,
		"total": len(sts), "arrived": arrived, "miss": len(sts) - arrived, "rate": hydF1Rate(arrived, len(sts)),
		"items": items, "misses": misses,
	}
	for key, value := range hydReportQuality(len(sts), stale, missing, latest) {
		out[key] = value
	}
	return out
}

func hydF1PointReport(pts []HydSafetyPoint, now time.Time) gin.H {
	items := make([]gin.H, 0, len(pts))
	misses := make([]gin.H, 0)
	arrived := 0
	stale, missing := 0, 0
	var latest time.Time
	for _, p := range pts {
		last := hydF1LastSeen(p.ID, hydF1PtSalt, now)
		ok := hydF1Arrived(last, now, hydF1EngLimit)
		if ok {
			arrived++
		}
		if last.After(latest) {
			latest = last
		}
		row := gin.H{
			"id": p.ID, "name": p.Name, "kind": p.Kind, "unit": p.Unit, "objectName": p.ObjectName,
			"plantId": p.PlantID, "lastTs": last.UnixMilli(), "lagMin": hydF1LagMin(last, now),
			"arrived": ok, "caliber": hydF1Caliber,
		}
		meta := hydArrivalQuality(last, now, hydF1EngLimit)
		if meta["quality"] == hydQualityStale {
			stale++
		}
		if meta["quality"] == hydQualityMissing {
			missing++
		}
		for key, value := range meta {
			row[key] = value
		}
		items = append(items, row)
		if !ok {
			misses = append(misses, row)
		}
	}
	sort.SliceStable(misses, func(i, j int) bool { return misses[i]["lagMin"].(int) > misses[j]["lagMin"].(int) })
	out := gin.H{
		"caliber": hydF1Caliber, "rule": hydF1EngRule,
		"heartbeat": "6 小时", "limitHours": 6,
		"total": len(pts), "arrived": arrived, "miss": len(pts) - arrived, "rate": hydF1Rate(arrived, len(pts)),
		"items": items, "misses": misses,
	}
	for key, value := range hydReportQuality(len(pts), stale, missing, latest) {
		out[key] = value
	}
	return out
}

func (h *H) hydF1ResFeatures(c *gin.Context) {
	scope := hydF1Scope(c)
	var rs []HydReservoir
	h.DB.Scopes(scope).Order("id").Find(&rs)
	var feats []HydReservoirFeat
	h.DB.Scopes(scope).Find(&feats)
	fm := map[uint]HydReservoirFeat{}
	ids := make([]uint, 0, len(rs))
	stIDs := make([]uint, 0, len(rs))
	for _, f := range feats {
		fm[f.ReservoirID] = f
	}
	for _, r := range rs {
		if _, ok := fm[r.ID]; !ok {
			continue
		}
		ids = append(ids, r.ID)
		stIDs = append(stIDs, r.StationID)
	}
	curves := map[uint][]HydStorageCurve{}
	if len(ids) > 0 {
		var rows []HydStorageCurve
		h.DB.Scopes(scope).Where("reservoir_id IN ?", ids).Order("level_m").Find(&rows)
		for _, row := range rows {
			curves[row.ReservoirID] = append(curves[row.ReservoirID], row)
		}
	}
	stm := h.hydScopedStationMap(c, stIDs)
	child := h.supChildNamer(mw.Get(c).Org)
	now := time.Now()
	list := make([]gin.H, 0, len(ids))
	for _, r := range rs {
		f, ok := fm[r.ID]
		if !ok {
			continue
		}
		levels, stores := hydF1SplitCurve(curves[r.ID])
		lvl, inf, outf, _ := hydResAt(r, stm[r.StationID], now)
		curSto := hydF1InterpStorage(levels, stores, lvl)
		hiSto := hydF1InterpStorage(levels, stores, f.FloodHigh)
		limSto := hydF1InterpStorage(levels, stores, f.FloodLimit)
		area := f.AreaKm2
		rain := hydF1RainCapMm(hiSto, curSto, area)
		pts := make([]gin.H, 0, len(levels))
		for i := range levels {
			point := gin.H{"level": levels[i], "storageWan": stores[i]}
			hydSetQuality(point, hydSourceExtSeed, hydQualityGood, nil)
			pts = append(pts, point)
		}
		row := gin.H{
			"id": r.ID, "name": r.Name, "code": r.Code, "scale": r.Scale, "unit": child(r.OrgPath),
			"plantId": r.PlantID, "lng": r.Lng, "lat": r.Lat, "caliber": hydF1Caliber,
			"areaKm2": area,
			"levels": gin.H{
				"dead": f.DeadLv, "floodLimit": f.FloodLimit, "normal": f.NormalLv,
				"design": f.DesignLv, "check": f.CheckLv, "floodHigh": f.FloodHigh,
			},
			"level": lvl, "inflow": inf, "outflow": outf,
			"storageWan": supR(curSto, 2), "floodLimitStorageWan": supR(limSto, 2), "floodHighStorageWan": supR(hiSto, 2),
			"remainToLimitWan": supR(limSto-curSto, 2), "remainToHighWan": supR(hiSto-curSto, 2),
			"rainCapMm": supR(rain, 2), "rainCapAvailMm": supR(math.Max(0, rain), 2),
			"curve": pts, "curveSource": hydSourceExtSeed, "curveQuality": hydQualityGood, "curveCollectedAt": nil,
			"featureSource": hydSourceExtSeed, "featureQuality": hydQualityGood, "featureCollectedAt": nil,
		}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		storageQuality, rainQuality := hydQualityGood, hydQualityGood
		if len(levels) == 0 || len(levels) != len(stores) {
			storageQuality, rainQuality = hydQualityMissing, hydQualityMissing
			row["curveQuality"] = hydQualityMissing
			for _, key := range []string{"storageWan", "floodLimitStorageWan", "floodHighStorageWan", "remainToLimitWan", "remainToHighWan"} {
				row[key] = nil
			}
		}
		if area <= 0 || math.IsNaN(area) {
			rainQuality = hydQualityMissing
		}
		if rainQuality == hydQualityMissing {
			row["rainCapMm"], row["rainCapAvailMm"] = nil, nil
		}
		row["storageMeta"] = hydQualityMeta(hydSourceEstimated, storageQuality, nil)
		row["rainCapMeta"] = hydQualityMeta(hydSourceEstimated, rainQuality, nil)
		if storageQuality == hydQualityGood {
			row["storageMeta"] = hydQualityMeta(hydSourceEstimated, storageQuality, &now)
		}
		if rainQuality == hydQualityGood {
			row["rainCapMeta"] = hydQualityMeta(hydSourceEstimated, rainQuality, &now)
		}
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, aOK := list[i]["rainCapMm"].(float64)
		b, bOK := list[j]["rainCapMm"].(float64)
		if aOK != bOK {
			return aOK
		}
		return aOK && a < b
	})
	out := hydF1Meta()
	out["rule"] = hydF1RainCapRule
	out["reservoirs"] = list
	quality, collectedAt := hydQualityGood, &now
	if len(list) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	resp.OK(c, out)
}

func hydF1SplitCurve(rows []HydStorageCurve) (levels, stores []float64) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].LevelM < rows[j].LevelM })
	for _, row := range rows {
		levels = append(levels, row.LevelM)
		stores = append(stores, row.StorageWan)
	}
	return levels, stores
}

func (h *H) hydF1Gates(c *gin.Context) {
	scope := hydF1Scope(c)
	var gs []HydGate
	h.DB.Scopes(scope).Order("id").Find(&gs)
	ids := make([]uint, 0, len(gs))
	stIDs := make([]uint, 0, len(gs))
	for _, g := range gs {
		ids = append(ids, g.ID)
		stIDs = append(stIDs, g.StationID)
	}
	curves := map[uint][]hydF1GateSample{}
	rawCurves := map[uint][]gin.H{}
	if len(ids) > 0 {
		var rows []HydGateCurve
		h.DB.Scopes(scope).Where("gate_id IN ?", ids).Order("opening_pct, up_level_m").Find(&rows)
		for _, row := range rows {
			curves[row.GateID] = append(curves[row.GateID], hydF1GateSample{Opening: row.OpeningPct, UpLevel: row.UpLevelM, Flow: row.FlowM3s})
			point := gin.H{"opening": row.OpeningPct, "upLevel": row.UpLevelM, "flow": row.FlowM3s}
			hydSetQuality(point, hydSourceExtSeed, hydQualityGood, nil)
			rawCurves[row.GateID] = append(rawCurves[row.GateID], point)
		}
	}
	stm := h.hydScopedStationMap(c, stIDs)
	child := h.supChildNamer(mw.Get(c).Org)
	now := time.Now()
	list := make([]gin.H, 0, len(gs))
	for _, g := range gs {
		st := stm[g.StationID]
		inner, outer, on, unitFlow := hydGateAt(g, st, now)
		actual, cmd, diff := hydF1OpenAt(g, st, now)
		samples := curves[g.ID]
		flow := unitFlow
		source := "机组流量（泵站无孔流曲线）"
		if len(samples) > 0 {
			flow = supR(hydF1InterpDischarge(samples, actual, inner), 2)
			source = "泄流曲线插值"
		}
		cv := rawCurves[g.ID]
		if cv == nil {
			cv = []gin.H{}
		}
		row := gin.H{
			"id": g.ID, "name": g.Name, "code": g.Code, "kind": g.Kind, "river": g.River,
			"unit": child(g.OrgPath), "plantId": g.PlantID, "lng": g.Lng, "lat": g.Lat,
			"status": g.Status, "state": hydGateState(g, on), "units": g.Units, "on": on,
			"inner": inner, "outer": outer, "target": g.Target, "upLevel": inner,
			"actualPct": actual, "cmdPct": cmd, "diffPct": diff,
			"flow": flow, "unitFlow": unitFlow, "flowSource": source, "capFlow": g.CapFlow,
			"curves": cv, "ops": hydF1GateOps(g, st, now),
			"readonly": true, "readonlyText": hydF1Readonly, "caliber": hydF1Caliber,
		}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		row["flowMeta"] = hydQualityMeta(hydSourceEstimated, hydQualityGood, &now)
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool {
		return math.Abs(list[i]["diffPct"].(float64)) > math.Abs(list[j]["diffPct"].(float64))
	})
	out := hydF1Meta()
	out["rule"] = hydF1GateRule
	out["readonly"] = true
	out["readonlyText"] = hydF1Readonly
	out["gates"] = list
	quality, collectedAt := hydQualityGood, &now
	if len(list) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	resp.OK(c, out)
}

func hydF1GateOps(g HydGate, st HydStation, now time.Time) []gin.H {
	end := now.Truncate(time.Hour)
	prev := -1.0
	ops := make([]gin.H, 0, 8)
	for i := 48; i >= 0; i -= 2 {
		t := end.Add(-time.Duration(i) * time.Hour)
		actual, cmd, diff := hydF1OpenAt(g, st, t)
		if prev >= 0 && math.Abs(cmd-prev) >= 0.5 {
			action := "调整开度"
			switch {
			case prev <= 0 && cmd > 0:
				action = "开启"
			case cmd <= 0 && prev > 0:
				action = "关闭"
			case cmd > prev:
				action = "加大开度"
			default:
				action = "减小开度"
			}
			row := gin.H{
				"ts": t.UnixMilli(), "action": action, "cmdPct": cmd, "actualPct": actual, "diffPct": diff,
				"by": hydF1Operator(g.ID), "result": "记录在案", "caliber": hydF1Caliber,
			}
			hydSetQuality(row, hydSourceSimulated, hydQualityGood, &t)
			ops = append(ops, row)
		}
		prev = cmd
	}
	if len(ops) > 8 {
		ops = ops[len(ops)-8:]
	}
	if len(ops) == 0 {
		actual, cmd, diff := hydF1OpenAt(g, st, end)
		row := gin.H{
			"ts": end.UnixMilli(), "action": "维持当前开度", "cmdPct": cmd, "actualPct": actual, "diffPct": diff,
			"by": hydF1Operator(g.ID), "result": "无新指令", "caliber": hydF1Caliber,
		}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &end)
		ops = append(ops, row)
	}
	return ops
}

func (h *H) hydF1Safety(c *gin.Context) {
	var pts []HydSafetyPoint
	h.DB.Scopes(hydF1Scope(c)).Order("id").Find(&pts)
	var aps []HydAppraisal
	h.DB.Scopes(hydF1Scope(c)).Order("id").Find(&aps)
	now := time.Now()
	year := now.Year()
	list := make([]gin.H, 0, len(pts))
	exceeded := make([]gin.H, 0)
	for _, p := range pts {
		cur, peak, _, peakAt, over, _ := hydF1ScanSafety(p, now)
		row := gin.H{
			"id": p.ID, "code": p.Code, "name": p.Name, "kind": p.Kind, "unit": p.Unit,
			"objectKind": p.ObjectKind, "objectId": p.ObjectID, "objectName": p.ObjectName,
			"plantId": p.PlantID, "lng": p.Lng, "lat": p.Lat, "histYear": p.HistYear,
			"value": cur, "histMax": p.HistMax, "histMin": p.HistMin,
			"peak": peak, "peakTs": peakAt.UnixMilli(), "exceeded": over,
			"exceedBy": supR(peak-p.HistMax, 3), "caliber": hydF1Caliber,
			"historySource": hydSourceExtSeed, "historyQuality": hydQualityGood, "historyCollectedAt": nil,
		}
		hydSetQuality(row, hydSourceSimulated, hydQualityGood, &now)
		list = append(list, row)
		if over {
			exceeded = append(exceeded, row)
		}
	}
	sort.SliceStable(exceeded, func(i, j int) bool { return exceeded[i]["exceedBy"].(float64) > exceeded[j]["exceedBy"].(float64) })
	out := hydF1Meta()
	out["rule"] = hydF1SafetyRule
	out["points"] = list
	out["exceeded"] = exceeded
	out["appraisal"] = hydF1AppraisalView(aps, year)
	quality, collectedAt := hydQualityGood, &now
	if len(list) == 0 {
		quality, collectedAt = hydQualityMissing, nil
	}
	hydSetQuality(out, hydSourceSimulated, quality, collectedAt)
	resp.OK(c, out)
}

func hydF1AppraisalView(aps []HydAppraisal, year int) gin.H {
	c1, c2, c3, overdueN, dueN := 0, 0, 0, 0, 0
	list := make([]gin.H, 0, len(aps))
	for _, a := range aps {
		due, od := hydF1AppraisalClock(a.AppraisalYear, a.CycleYears, year)
		switch a.Class {
		case 3:
			c3++
		case 2:
			c2++
		default:
			c1++
		}
		if due {
			dueN++
		}
		if od > 0 {
			overdueN++
		}
		yearsToDue := 0
		if !due {
			yearsToDue = a.AppraisalYear + a.CycleYears - year
		}
		row := gin.H{
			"id": a.ID, "reservoirId": a.ReservoirID, "name": a.Name, "plantId": a.PlantID,
			"class": a.Class, "className": a.ClassName, "meaning": a.Meaning,
			"appraisalYear": a.AppraisalYear, "cycleYears": a.CycleYears,
			"due": due, "overdueYears": od, "yearsToDue": yearsToDue,
			"conclusion": a.Conclusion, "caliber": hydF1Caliber,
		}
		hydSetQuality(row, hydSourceExtSeed, hydQualityGood, nil)
		list = append(list, row)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i]["overdueYears"].(int) != list[j]["overdueYears"].(int) {
			return list[i]["overdueYears"].(int) > list[j]["overdueYears"].(int)
		}
		di, dj := 0, 0
		if list[i]["due"].(bool) {
			di = 1
		}
		if list[j]["due"].(bool) {
			dj = 1
		}
		if di != dj {
			return di > dj
		}
		return list[i]["class"].(int) > list[j]["class"].(int)
	})
	_, m1 := hydF1DamClass(1)
	_, m2 := hydF1DamClass(2)
	_, m3 := hydF1DamClass(3)
	out := gin.H{
		"caliber": hydF1Caliber, "standard": hydF1DamStd, "standardName": "水库大坝安全鉴定办法",
		"cycleYears": hydF1DamCycle, "year": year,
		"total": len(aps), "class1": c1, "class2": c2, "class3": c3, "overdue": overdueN, "due": dueN,
		"classes": []gin.H{
			{"k": "一类坝", "n": c1, "meaning": m1},
			{"k": "二类坝", "n": c2, "meaning": m2},
			{"k": "三类坝", "n": c3, "meaning": m3},
		},
		"list": list,
	}
	hydSetQuality(out, hydSourceExtSeed, hydQualityGood, nil)
	return out
}

func (h *H) hydF1SafetySeries(c *gin.Context) {
	var p HydSafetyPoint
	if h.DB.Scopes(hydF1Scope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "测点不存在或无权访问")
		return
	}
	now := time.Now()
	cur, peak, trough, peakAt, over, hourly := hydF1ScanSafety(p, now)
	series := make([]gin.H, 0, len(hourly))
	for _, s := range hourly {
		point := gin.H{"ts": s.Ts, "value": s.V}
		collectedAt := time.UnixMilli(s.Ts)
		hydSetQuality(point, hydSourceSimulated, hydQualityGood, &collectedAt)
		series = append(series, point)
	}
	out := hydF1Meta()
	out["rule"] = hydF1SafetyRule
	out["point"] = gin.H{
		"id": p.ID, "name": p.Name, "kind": p.Kind, "unit": p.Unit, "objectName": p.ObjectName,
		"plantId": p.PlantID, "histMax": p.HistMax, "histMin": p.HistMin, "histYear": p.HistYear,
		"value": cur, "peak": peak, "trough": trough, "peakTs": peakAt.UnixMilli(),
		"historySource": hydSourceExtSeed, "historyQuality": hydQualityGood, "historyCollectedAt": nil,
		"exceeded": over, "caliber": hydF1Caliber,
	}
	if point, ok := out["point"].(gin.H); ok {
		hydSetQuality(point, hydSourceSimulated, hydQualityGood, &now)
	}
	out["series"] = series
	out["exceeded"] = over
	hydSetQuality(out, hydSourceSimulated, hydQualityGood, &now)
	resp.OK(c, out)
}
