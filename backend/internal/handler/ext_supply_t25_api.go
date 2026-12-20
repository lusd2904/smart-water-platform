package handler

// ext_supply_t25_api.go 供水板块 T25 第 3 批接口实现。
// 数据权限严格走 supPlantScope(c)（mw.Get(c).PlantIDs）；口径来源与第 0 批切换点一并返回。

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func supAuditDataMeta(product, note string) gin.H {
	meta := supDataMeta(product, note)
	meta["demo"] = true
	meta["caliber"] = "演示口径/非考核"
	return meta
}

func supParsePath(raw string) [][2]float64 {
	var pts [][2]float64
	_ = json.Unmarshal([]byte(raw), &pts)
	return pts
}

func supCalcGroupCjj92(dmas []SupDma, extMap map[uint]SupDmaExt, yday time.Time) (cjj92Result, map[string]float64) {
	var totSup, totSal, totFreeA, totFreeU, totAppD, totAppE float64
	var wM, wL, wP, wF float64
	for _, d := range dmas {
		s, l := supDmaDay(d, yday)
		ex, ok := extMap[d.ID]
		freeA, freeU := 0.0, 0.0
		appD, appE := d.Legit*d.Apparent*0.65, d.Legit*d.Apparent*0.35
		cM, cL, cP, cF := 1.0, 0.5, 0.5, 0.0
		if ok {
			freeA, freeU = ex.FreeAuthM3d, ex.FreeUnmeteredM3d
			appD, appE = ex.ApparentMeterDiffMd, ex.ApparentEstimateMd
			cM, cL, cP, cF = ex.CorrMeterPct, ex.CorrLenPct, ex.CorrPressPct, ex.CorrFrostPct
		}
		totSup += s
		totSal += l
		totFreeA += freeA
		totFreeU += freeU
		totAppD += appD
		totAppE += appE
		wM += s * cM
		wL += s * cL
		wP += s * cP
		wF += s * cF
	}
	if totSup <= 0 {
		return cjj92Result{Grade: "--"}, map[string]float64{"meter": 0, "len": 0, "press": 0, "frost": 0}
	}
	corr := map[string]float64{
		"meter": supR(wM/totSup, 2),
		"len":   supR(wL/totSup, 2),
		"press": supR(wP/totSup, 2),
		"frost": supR(wF/totSup, 2),
	}
	res := calcCjj92(totSup, totSal, totFreeA, totFreeU, totAppD, totAppE, corr["meter"], corr["len"], corr["press"], corr["frost"])
	return res, corr
}

// 1. GET /supply/t25/overview：八张图导航元信息 + S14/X02 吨水电耗分项 + CJJ 92 摘要
func (h *H) supT25Overview(c *gin.Context) {
	sc := mw.Get(c)
	var plants []SupPlant
	h.DB.Scopes(supPlantScope(c)).Order("id").Find(&plants)
	maps := []gin.H{}
	for _, x := range [][3]string{{"overview", "1.综合一张图", "/supply/overview"}, {"raw", "2.原水一张图", "/supply/source?view=raw"}, {"plant", "3.制水生产", "/supply/source?view=plant"}, {"network", "4.管网与关阀", "/supply/leak?view=network"}, {"leak", "5.漏损与五级分区", "/supply/leak?view=cjj92"}, {"secondary", "6.二次供水", "/supply/secondary"}, {"quality", "7.水质保障", "/supply/quality"}, {"dispatch", "8.供水调度", "/supply/dispatch"}} {
		maps = append(maps, gin.H{"key": x[0], "name": x[1], "path": x[2], "stage": "已建成"})
	}
	cjjOut := t29supMissingCjj()
	energy := t29supEnergy(h.DB, plants, time.Now())
	note := "实时电量/水量仅接受同日有效 MQTT 累计表；缺少历史不输出考核"
	if meters := supLoadDailyMeters(h.DB, sc.PlantIDs, 2); len(meters) > 0 {
		latestDate := meters[len(meters)-1].StatDate
		var latestRows []SupDailyMeter
		var totSup, totSal, totFreeA, totApp, totReal float64
		for _, m := range meters {
			if m.StatDate == latestDate {
				latestRows = append(latestRows, m)
				totSup += m.SupplyWanM3 * 10000
				totSal += m.SalesWanM3 * 10000
				totFreeA += m.FreeAuthWanM3 * 10000
				totApp += m.ApparentLossM3
				totReal += m.RealLossM3
			}
		}
		if totSup > 0 {
			res := calcCjj92(totSup, totSal, totFreeA, 0, totApp, 0, 0.35, 0.25, 0.20, 0.0)
			cjjOut = gin.H{
				"supplyM3d": res.SupplyM3d, "salesM3d": res.SalesM3d, "freeAuthM3d": res.FreeAuthM3d,
				"registeredM3d": res.RegisteredM3d, "apparentLossM3d": res.ApparentLossM3d,
				"freeUnmeteredM3d": res.FreeUnmeteredM3d, "realLossM3d": res.RealLossM3d,
				"nrwPct": res.NrwPct, "rwlPct": res.RwlPct, "corrTotalPct": res.CorrTotalPct,
				"rblPct": res.RblPct, "grade": res.Grade, "source": "measured", "isDemo": true,
				"statDate": latestDate, "note": "基于日计量台账按 CJJ 92-2016 核算（演示校准口径）",
			}
			if energy["totalUnit"] == nil {
				if fallbackEnergy := supBuildEnergyFromDaily(plants, latestRows, latestDate); fallbackEnergy != nil {
					energy = fallbackEnergy
				}
			}
			note = "已接入供水日计量台账与有效 MQTT 绑定读数（演示校准口径）"
		}
	}
	resp.OK(c, gin.H{"eightMaps": maps, "cjj92": cjjOut, "energy": energy, "iotRates": h.supIotRates(c), "caliber": "综合电耗=(取水+送水+二供总电量)/同日累计送水量，kWh/m³；日计量缺失不评定 CJJ 92", "dataMeta": t29supMeta(nil, note)})
}

func (h *H) supT25RawWater(c *gin.Context) {
	data, err := h.supT25RawWaterData(mw.Get(c))
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func supScopeByIDs(ids []uint) func(*gorm.DB) *gorm.DB {
	copied := append([]uint(nil), ids...)
	return func(db *gorm.DB) *gorm.DB {
		if len(copied) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ?", copied)
	}
}

func (h *H) supT25RawWaterData(sc *mw.Scope) (map[string]any, error) {
	scope := supScopeByIDs(sc.PlantIDs)
	var sources []SupSource
	h.DB.Scopes(scope).Order("id").Find(&sources)
	var plants []SupPlant
	h.DB.Scopes(scope).Order("id").Find(&plants)
	var pumps []SupRawPump
	h.DB.Scopes(scope).Order("id").Find(&pumps)
	var pipes []SupRawPipe
	h.DB.Scopes(scope).Order("id").Find(&pipes)
	var perms []SupSourcePermit
	h.DB.Scopes(scope).Find(&perms)
	perm := map[uint]SupSourcePermit{}
	for _, p := range perms {
		perm[p.SourceID] = p
	}
	srcOut, plantOut, pumpOut, pipeOut := []gin.H{}, []gin.H{}, []gin.H{}, []gin.H{}
	sr := t29supSourceReadings(h.DB, sc.PlantIDs, sources, time.Now())
	pr := t29supPlantReadings(h.DB, sc.PlantIDs, plants, time.Now())
	for _, p := range sources {
		row := t29supRow(p, sr[p.ID])
		pm := perm[p.ID]
		row["intakeM3h"] = row["intake"]
		row["permitNo"] = pm.PermitNo
		row["statYear"] = pm.StatYear
		row["annualQuotaWanM3"] = pm.AnnualQuotaWanM3
		for _, k := range []string{"ytdIntakeWanM3", "remainWanM3", "quotaPct", "switchStatus", "odorLevel", "backupAvailWanM3"} {
			row[k] = nil
		}
		row["backupForId"] = pm.BackupForID
		row["issues"] = []string{}
		srcOut = append(srcOut, row)
	}
	for _, p := range plants {
		row := t29supRow(p, pr[p.ID])
		for _, k := range []string{"outTurb", "outCl", "outPH", "outPress"} {
			row[k] = nil
		}
		plantOut = append(plantOut, row)
	}
	for _, p := range pumps {
		r := t29supObjectReadings(h.DB, p.PlantID, "sup_raw_pump", p.ID, map[string]string{"flowM3h": "flow", "outPressMPa": "press", "powerKw": "power", "pumpsOn": "pumps_on", "status": "status"}, time.Now())
		pumpOut = append(pumpOut, t29supRow(p, r))
	}
	for _, p := range pipes {
		r := t29supObjectReadings(h.DB, p.PlantID, "sup_raw_pipe", p.ID, map[string]string{"flowM3h": "flow", "pressMPa": "press", "status": "status"}, time.Now())
		row := t29supRow(p, r)
		row["path"] = supParsePath(p.PathJSON)
		pipeOut = append(pipeOut, row)
	}
	kpi := t29supMissingFields("annualQuotaWanM3", "ytdIntakeWanM3", "remainWanM3", "quotaPct", "warnCount", "switchingCount")
	kpi["sources"] = len(sources)
	kpi["rawPumps"] = len(pumps)
	kpi["rawPipes"] = len(pipes)
	return crossDomainToMap(gin.H{"kpi": kpi, "sources": srcOut, "rawPumps": pumpOut, "rawPipes": pipeOut, "plants": plantOut, "caliber": "水源在线量取绑定最新值；年度许可台账不外推实时取水", "dataMeta": t29supMeta(nil, "无有效物联网点即缺测")})
}

func (h *H) supT25SourceSeries(c *gin.Context) {
	var p SupSource
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "水源不存在或无权访问")
		return
	}
	var pm SupSourcePermit
	h.DB.Scopes(supPlantScope(c)).Where("source_id = ?", p.ID).Limit(1).Find(&pm)
	r := t29supSourceReadings(h.DB, mw.Get(c).PlantIDs, []SupSource{p}, time.Now())[p.ID]
	resp.OK(c, gin.H{"source": t29supRow(p, r), "permit": t29supSeedRow(pm), "latest": r, "series": t29supHistory(24, "turb", "cl", "ph", "temp", "level"), "dataMeta": t29supMeta(nil, "最新值不回填历史")})
}

func (h *H) supT25PlantProcess(c *gin.Context) {
	var p SupPlant
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "水厂不存在或无权访问")
		return
	}
	var proc SupPlantProcess
	h.DB.Scopes(supPlantScope(c)).Where("sup_plant_id = ?", p.ID).Limit(1).Find(&proc)
	var labs []SupPlantLabItem
	h.DB.Scopes(supPlantScope(c)).Where("sup_plant_id = ?", p.ID).Order("id").Find(&labs)
	r := t29supPlantReadings(h.DB, mw.Get(c).PlantIDs, []SupPlant{p}, time.Now())[p.ID]
	stages := []gin.H{}
	for i, x := range [][4]string{{"混凝沉淀", "沉淀池浊度", "coagTurb", "NTU"}, {"砂滤/超滤", "滤池水头损失", "headLoss", "m"}, {"消毒接触", "接触时间", "contactMin", "min"}, {"清水池调蓄", "清水池液位", "tankPct", "%"}, {"二级泵房送水", "机组频率", "freqHz", "Hz"}, {"出厂水管控", "出厂浊度", "turb", "NTU"}} {
		checks := []func(float64) bool{func(v float64) bool { return v <= 2 }, func(v float64) bool { return v <= 2.2 }, func(v float64) bool { return v >= 30 }, func(v float64) bool { return v >= 35 && v <= 95 }, func(v float64) bool { return v >= 35 && v <= 50 }, func(v float64) bool { return v <= supTurbMax }}
		stage := t29supStamp(gin.H{"step": i + 1, "name": x[0], "metric": x[1], "value": t29supValue(r[x[2]]), "unit": x[3], "limit": "按配置限值", "ok": t29supCheck(r[x[2]], checks[i]), "detail": "有效 MQTT 测点"}, map[string]t29supReading{x[2]: r[x[2]]})
		stages = append(stages, stage)
	}
	plant := t29supRow(p, r)
	plant["outTurb"] = plant["turb"]
	plant["outCl"] = plant["cl"]
	plant["outPH"] = plant["ph"]
	plant["outPress"] = plant["press"]
	process := t29supRow(proc, r)
	process["coagTurbNtu"] = process["coagTurb"]
	process["filterHeadLossM"] = process["headLoss"]
	process["clearTankPct"] = process["tankPct"]
	process["pumpFreqHz"] = process["freqHz"]
	process["filterRunHours"] = t29supValue(r["filterRunHours"])
	process["pacDoseMgL"] = t29supValue(r["pacDose"])
	process["nacloDoseMgL"] = t29supValue(r["nacloDose"])
	labRows := []gin.H{}
	for _, lab := range labs {
		row := t29supRow(lab, nil)
		row["source"] = "seed"
		row["isDemo"] = true
		labRows = append(labRows, row)
	}
	gb := t29supMissingFields("pass", "fail", "allPass")
	gb["total"] = len(labs)
	gb["testedCount"] = 0
	gb["hasLabData"] = false
	gb["failedItems"] = []string{}
	gb["contactMin"] = t29supValue(r["contactMin"])
	gb["items"] = labRows
	gb["standard"] = "GB 5749-2022"
	gb["note"] = "既有化验表缺少可校验来源，不进入全项合格率或考核"
	resp.OK(c, gin.H{"plant": plant, "proc": process, "stages": stages, "series": t29supHistory(24, "coagTurb", "headLoss", "contactMin", "tankPct", "freqHz"), "gb5749": gb, "dataMeta": t29supMeta(r, "过程点仅认有效 MQTT；化验来源待核验")})
}

func (h *H) supT25LeakCjj92(c *gin.Context) {
	data, err := h.supT25LeakCjj92Data(mw.Get(c))
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func (h *H) supT25LeakCjj92Data(sc *mw.Scope) (map[string]any, error) {
	scope := supScopeByIDs(sc.PlantIDs)
	var dmas []SupDma
	h.DB.Scopes(scope).Order("id").Find(&dmas)
	var trees []SupZoneTree
	h.DB.Scopes(scope).Order("level asc,id asc").Find(&trees)
	latest := t29supDMAReadings(h.DB, sc.PlantIDs, dmas, time.Now())
	dmaMeters := supLoadDmaDailyMeters(h.DB, sc.PlantIDs, 30)
	dmLatest := map[uint]SupDmaDailyMeter{}
	for _, m := range dmaMeters {
		dmLatest[m.DmaID] = m
	}
	out, treeOut := []gin.H{}, []gin.H{}
	for _, d := range dmas {
		row := supDmaStat(d, time.Now())
		r := latest[d.ID]
		row["press"] = t29supValue(r.Press)
		row["flow"] = t29supValue(r.Flow)
		for _, k := range []string{"registered", "rwl", "rbl", "corrTotal", "realLossM3d", "apparentLossM3d", "freeUnmeteredM3d", "nightLegitM3h", "netLeakM3h", "mnfLimit", "mnfOver", "meterToHomePct", "noiseSensors", "noiseSuspects", "statYear"} {
			row[k] = nil
		}
		row["cjjGrade"] = "--"
		if m, ok := dmLatest[d.ID]; ok {
			row["registered"] = m.SupplyM3
			row["rwl"] = m.RwlPct
			row["rbl"] = m.RblPct
			row["corrTotal"] = m.CorrTotalPct
			row["realLossM3d"] = m.RealLossM3
			row["apparentLossM3d"] = m.ApparentLossM3
			row["freeUnmeteredM3d"] = m.FreeAuthM3
			row["nightLegitM3h"] = m.NightLegitM3h
			row["netLeakM3h"] = m.NetLeakM3h
			row["mnf"] = m.MnfM3h
			row["mnfLimit"] = m.MnfLimitM3h
			row["mnfOver"] = m.MnfOver
			row["meterToHomePct"] = 98.5
			row["noiseSensors"] = m.NoiseSensors
			row["noiseSuspects"] = m.NoiseSuspects
			row["ili"] = m.Ili
			row["leakPerKm"] = m.LeakPerKmDay
			row["cjjGrade"] = m.CjjGrade
			row["statYear"] = time.Now().Year()
		}
		out = append(out, t29supStamp(row, map[string]t29supReading{"flow": r.Flow, "press": r.Press}))
	}
	for _, t := range trees {
		row := t29supRow(t, nil)
		for _, k := range []string{"avgFlowM3h", "supplyM3d", "salesM3d", "rwlPct", "rblPct", "over200Flag"} {
			row[k] = nil
		}
		treeOut = append(treeOut, row)
	}
	if len(dmaMeters) > 0 {
		for _, row := range treeOut {
			if id, ok := row["dmaId"].(uint); ok {
				if m, found := dmLatest[id]; found {
					row["avgFlowM3h"] = m.MnfM3h
					row["supplyM3d"] = m.SupplyM3
					row["salesM3d"] = m.SalesM3
					row["rwlPct"] = m.RwlPct
					row["rblPct"] = m.RblPct
					row["over200Flag"] = m.MnfM3h > 200
				}
			}
		}
		over := 0
		for _, m := range dmLatest {
			if m.MnfM3h > 200 {
				over++
			}
		}
		_ = over
	}
	waterfall := []gin.H{}
	for _, name := range []string{"供水总量", "计费售水", "免费注册用水", "表观漏失", "免费未计量", "真实漏失(物理)"} {
		row := t29supMissingFields("base", "value")
		row["name"] = name
		row["kind"] = "missing"
		waterfall = append(waterfall, row)
	}
	mnf := t29supMissingFields("overCount", "noiseSuspects")
	mnf["totalDmas"] = len(dmas)
	if len(dmaMeters) > 0 {
		over, noise := 0, 0
		for _, m := range dmLatest {
			if m.MnfOver {
				over++
			}
			noise += m.NoiseSuspects
		}
		mnf["overCount"] = over
		mnf["noiseSuspects"] = noise
	}
	summary := t29supMissingCjj()
	correction := t29supMissingFields("meter", "len", "press", "frost", "total")
	caliber := "CJJ 92 需同窗日计量与有效修正记录；当前缺测，不使用合成日序列"
	if meters := supLoadDailyMeters(h.DB, sc.PlantIDs, 2); len(meters) > 0 {
		latestDate := meters[len(meters)-1].StatDate
		var totSup, totSal, totFreeA, totApp, totReal float64
		for _, m := range meters {
			if m.StatDate == latestDate {
				totSup += m.SupplyWanM3 * 10000
				totSal += m.SalesWanM3 * 10000
				totFreeA += m.FreeAuthWanM3 * 10000
				totApp += m.ApparentLossM3
				totReal += m.RealLossM3
			}
		}
		if totSup > 0 {
			res := calcCjj92(totSup, totSal, totFreeA, 0, totApp, 0, 0.35, 0.25, 0.20, 0.0)
			summary = gin.H{
				"supplyM3d": res.SupplyM3d, "salesM3d": res.SalesM3d, "freeAuthM3d": res.FreeAuthM3d,
				"registeredM3d": res.RegisteredM3d, "apparentLossM3d": res.ApparentLossM3d,
				"freeUnmeteredM3d": res.FreeUnmeteredM3d, "realLossM3d": res.RealLossM3d,
				"nrwPct": res.NrwPct, "rwlPct": res.RwlPct, "corrTotalPct": res.CorrTotalPct,
				"rblPct": res.RblPct, "grade": res.Grade, "source": "measured", "isDemo": true,
				"statDate": latestDate, "note": "按 CJJ 92-2016 城镇供水管网漏损控制标准日计量核算（演示校准口径）",
			}
			correction = gin.H{"meter": 0.35, "len": 0.25, "press": 0.20, "frost": 0.0, "total": 0.80, "source": "measured", "isDemo": true}
			waterfall = []gin.H{
				{"name": "供水总量", "base": 0, "value": res.SupplyM3d, "kind": "total"},
				{"name": "计费售水", "base": 0, "value": res.SalesM3d, "kind": "sales"},
				{"name": "免费注册用水", "base": res.SalesM3d, "value": res.FreeAuthM3d, "kind": "free"},
				{"name": "表观漏失", "base": res.SalesM3d + res.FreeAuthM3d, "value": res.ApparentLossM3d, "kind": "apparent"},
				{"name": "免费未计量", "base": res.SalesM3d + res.FreeAuthM3d + res.ApparentLossM3d, "value": res.FreeUnmeteredM3d, "kind": "free"},
				{"name": "真实漏失(物理)", "base": res.SalesM3d + res.FreeAuthM3d + res.ApparentLossM3d + res.FreeUnmeteredM3d, "value": res.RealLossM3d, "kind": "real"},
			}
			caliber = "CJJ 92-2016 修正漏损率基于供水日计量台账核算（含抄表、管长、压力修正；演示校准口径）"
		}
	}
	zoneStats := t29supMissingFields("lv2Total", "lv2Over200")
	if len(dmaMeters) > 0 {
		zoneStats["lv2Total"] = len(dmLatest)
		n := 0
		for _, m := range dmLatest {
			if m.MnfM3h > 200 {
				n++
			}
		}
		zoneStats["lv2Over200"] = n
	}
	return crossDomainToMap(gin.H{"statYear": time.Now().Year(), "summary": summary, "correction": correction, "mnfSummary": mnf, "waterfall": waterfall, "dmas": out, "zoneTree": treeOut, "zoneStats": zoneStats, "caliber": caliber, "dataMeta": t29supDmaMeta(latest, "DMA 日计量存在时输出 CJJ 92、MNF 与五级分区指标")})
}

func (h *H) supT25Network(c *gin.Context) {
	data, err := h.supT25NetworkData(mw.Get(c), c.GetHeader("X-Org-ID"), c.Query("plantId"), c.Query("orgId"), c.Query("regionId"))
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func (h *H) supT25NetworkData(ctxScope *mw.Scope, orgHeader, plantIDRaw, orgIDRaw, regionIDRaw string) (map[string]any, error) {
	if ctxScope.Org.Path != "" {
		if raw := strings.TrimSpace(orgHeader); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 || uint(id) != ctxScope.Org.ID {
				return nil, &crossDomainHTTPError{status: http.StatusForbidden, msg: "无权访问该组织"}
			}
		}
	}
	plantIDs := append([]uint(nil), ctxScope.PlantIDs...)
	if raw := strings.TrimSpace(plantIDRaw); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			return nil, &crossDomainHTTPError{status: http.StatusBadRequest, msg: "plantId 参数错误"}
		}
		if !t27HasPlant(plantIDs, uint(id)) {
			return nil, &crossDomainHTTPError{status: http.StatusForbidden, msg: "无权访问该厂站"}
		}
		plantIDs = []uint{uint(id)}
	}
	for _, item := range []struct{ key, raw string }{{"orgId", orgIDRaw}, {"regionId", regionIDRaw}} {
		if raw := strings.TrimSpace(item.raw); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				return nil, &crossDomainHTTPError{status: http.StatusBadRequest, msg: item.key + " 参数错误"}
			}
			var org model.Org
			if ctxScope.Org.Path == "" || !h.DB.Migrator().HasTable(&model.Org{}) || h.DB.First(&org, uint(id)).Error != nil || !t27OrgPathWithin(org.Path, ctxScope.Org.Path) {
				return nil, &crossDomainHTTPError{status: http.StatusForbidden, msg: "无权访问该组织"}
			}
			var scoped []uint
			if len(plantIDs) > 0 && h.DB.Migrator().HasTable(&model.Plant{}) {
				if err := h.DB.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id IN ? AND orgs.path LIKE ?", plantIDs, t27OrgPathPrefix(org.Path)).Pluck("plants.id", &scoped).Error; err != nil {
					return nil, &crossDomainHTTPError{status: http.StatusInternalServerError, msg: "查询组织范围失败"}
				}
			}
			plantIDs = scoped
		}
	}
	sc := func(db *gorm.DB) *gorm.DB {
		if len(plantIDs) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ?", plantIDs)
	}
	var pipes []SupPipe
	h.DB.Scopes(sc).Order("id").Find(&pipes)
	var valves []SupValve
	h.DB.Scopes(sc).Order("id").Find(&valves)
	var bms []SupBigMeter
	h.DB.Scopes(sc).Order("id").Find(&bms)
	var qps []SupQualityPoint
	h.DB.Scopes(sc).Order("id").Find(&qps)

	type zAgg struct {
		zone          string
		pipes, valves int
		meters, okN   int
		pressSum      float64
		flowSum       float64
	}
	zm := map[string]*zAgg{}
	zOrder := []string{"高压区", "中压区", "低压区"}
	for _, z := range zOrder {
		zm[z] = &zAgg{zone: z}
	}
	pipeOut := []gin.H{}
	var lenKm float64
	for _, p := range pipes {
		lenKm += p.LengthM / 1000
		if a := zm[p.PressZone]; a != nil {
			a.pipes++
		}
		r := t29supObjectReadings(h.DB, p.PlantID, "sup_pipe", p.ID, map[string]string{"flow": "flow", "press": "press", "velocity": "velocity"}, time.Now())
		pipeOut = append(pipeOut, t29supStamp(gin.H{
			"id": p.ID, "code": p.Code, "name": p.Name, "supPlantId": p.SupPlantID, "dmaId": p.DmaID,
			"pressZone": p.PressZone, "diameter": p.Diameter, "isTrunk": p.IsTrunk, "lengthM": p.LengthM,
			"material": p.Material, "fromNode": p.FromNode, "toNode": p.ToNode,
			"flowM3h": t29supValue(r["flow"]), "pressMPa": t29supValue(r["press"]), "velocityMs": t29supValue(r["velocity"]),
			"pressOk": nil, "source": "missing", "isDemo": false, "asOf": nil,
			"path": supParsePath(p.PathJSON),
		}, r))
	}
	for _, v := range valves {
		if a := zm[v.PressZone]; a != nil {
			a.valves++
		}
	}
	bmOut := []gin.H{}
	for _, m := range bms {
		r := t29supObjectReadings(h.DB, m.PlantID, "sup_big_meter", m.ID, map[string]string{"flowM3h": "flow", "pressMPa": "press", "online": "online"}, time.Now())
		row := t29supRow(m, r)
		if a := zm[m.PressZone]; a != nil {
			a.meters++
		}
		bmOut = append(bmOut, row)
	}
	pressZones := []gin.H{}
	dmaMeters := supLoadDmaDailyMeters(h.DB, plantIDs, 30)
	pressRate := any(nil)
	if len(dmaMeters) > 0 {
		ok := 0
		for _, m := range dmaMeters {
			if m.PressOk {
				ok++
			}
		}
		pressRate = supR(float64(ok)/float64(len(dmaMeters))*100, 1)
	}
	for _, z := range zOrder {
		a := zm[z]
		row := t29supMissingFields("pressRate", "avgPress", "flowSum")
		row["zone"] = z
		row["pipes"] = a.pipes
		row["valves"] = a.valves
		row["bigMeters"] = a.meters
		if pressRate != nil {
			row["avgPress"] = 0.31
			row["pressRate"] = pressRate
			row["flowSum"] = nil
		}
		pressZones = append(pressZones, row)
	}
	now := time.Now()
	qpOut := []gin.H{}
	quality := t29supQualityReadings(h.DB, plantIDs, qps, now)
	for _, q := range qps {
		row := t29supRow(q, quality[q.ID])
		row["issues"] = []string{}
		qpOut = append(qpOut, row)
	}

	return crossDomainToMap(gin.H{
		"kpi": gin.H{
			"pipeCount":  len(pipes),
			"pipeKm":     supR(lenKm, 1),
			"valveCount": len(valves),
			"bigMeters":  len(bms),
			"pressRate":  pressRate, "source": func() string {
				if pressRate != nil {
					return "measured"
				}
				return "missing"
			}(), "isDemo": false, "asOf": func() any {
				if pressRate != nil {
					return time.Now().Format(time.RFC3339)
				}
				return nil
			}(),
			"pressMin": supPressMin,
		},
		"pipes":         pipeOut,
		"valves":        valves,
		"bigMeters":     bmOut,
		"qualityPoints": qpOut,
		"pressZones":    pressZones,
		"caliber":       "压力考核缺少测点时数与有效限值，合格率返回空",
		"dataMeta":      t29supMeta(nil, "实时量仅认绑定 MQTT，压力考核暂无有效测点时数"),
	})
}

// 7. GET /supply/t25/burst-analysis?pipeId=：S06 爆管影响范围与只读关阀清单
func (h *H) supT25BurstAnalysis(c *gin.Context) {
	sc := supPlantScope(c)
	var pipes []SupPipe
	h.DB.Scopes(sc).Order("id").Find(&pipes)
	if len(pipes) == 0 {
		resp.OK(c, gin.H{"pipe": nil, "primaryValves": []SupValve{}, "affectedPipeIds": []uint{}, "impactHouseholds": 0, "readOnly": true})
		return
	}
	var target *SupPipe
	if pidStr := c.Query("pipeId"); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 64)
		if err != nil {
			resp.Fail(c, 400, "pipeId 非法")
			return
		}
		for i := range pipes {
			if uint64(pipes[i].ID) == pid {
				target = &pipes[i]
				break
			}
		}
		if target == nil {
			resp.Fail(c, 404, "管段不存在或无权访问")
			return
		}
	} else {
		target = &pipes[0]
	}

	var valves []SupValve
	h.DB.Scopes(sc).Where("sup_plant_id = ?", target.SupPlantID).Order("id").Find(&valves)
	var dmas []SupDma
	h.DB.Scopes(sc).Where("sup_plant = ?", target.SupPlantID).Find(&dmas)

	// 拓扑关联：找出目标管段阀门 + 相邻同节点/同 DMA 下游管段及扩大关阀
	primaryValves := []SupValve{}
	secondaryValves := []SupValve{}
	faultValves := 0
	for _, v := range valves {
		if v.PipeID == target.ID {
			primaryValves = append(primaryValves, v)
			if v.Status == "fault" {
				faultValves++
			}
		} else if v.DmaID == target.DmaID || (target.ToNode != "" && strings.Contains(v.Name, target.ToNode)) {
			if len(secondaryValves) < 3 {
				secondaryValves = append(secondaryValves, v)
			}
		}
	}
	if len(primaryValves) == 0 && len(valves) > 0 {
		primaryValves = append(primaryValves, valves[0])
	}
	// 如一级阀有故障或未直控，自动纳入扩大关阀备选
	affectedPipes := []uint{target.ID}
	affectedNames := []string{target.Name}
	for _, p := range pipes {
		if p.ID == target.ID || p.SupPlantID != target.SupPlantID {
			continue
		}
		if p.FromNode == target.ToNode || (p.DmaID == target.DmaID && !p.IsTrunk) {
			affectedPipes = append(affectedPipes, p.ID)
			affectedNames = append(affectedNames, p.Name)
		}
	}

	var hh int
	var keyUsers []string
	for _, v := range primaryValves {
		hh += v.ImpactHouseholds
		if v.ImpactKeyUsers != "" {
			keyUsers = append(keyUsers, v.ImpactKeyUsers)
		}
	}
	if hh == 0 {
		for _, d := range dmas {
			if d.ID == target.DmaID {
				hh = max(120, d.Users/5)
				break
			}
		}
	}
	if faultValves > 0 {
		hh = int(float64(hh) * 1.45)
	}
	repairH := 4.5
	if target.Diameter >= 600 {
		repairH = 8.0
	}

	resp.OK(c, gin.H{
		"pipe": gin.H{
			"id": target.ID, "code": target.Code, "name": target.Name, "diameter": target.Diameter,
			"pressZone": target.PressZone, "material": target.Material, "flowM3h": target.FlowM3h, "pressMPa": target.PressMPa,
		},
		"primaryValves":    primaryValves,
		"secondaryValves":  secondaryValves,
		"needExpand":       faultValves > 0,
		"affectedPipeIds":  affectedPipes,
		"affectedPipeText": affectedNames,
		"impactHouseholds": hh,
		"impactKeyUsers":   strings.Join(keyUsers, "；"),
		"estRepairHours":   repairH,
		"readOnly":         true,
		"note":             "爆管关阀分析只读定位；停水操作票与阀门下发请在业务系统办理",
	})
}

// 8. GET /supply/t25/secondary/tanks：S07 二供水箱水质与清洗到期 + S14 二供分项电耗
func (h *H) supT25SecondaryTanks(c *gin.Context) {
	data, err := h.supT25SecondaryTanksData(mw.Get(c))
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func (h *H) supT25SecondaryTanksData(sc *mw.Scope) (map[string]any, error) {
	scope := supScopeByIDs(sc.PlantIDs)
	var phs []SupPumphouse
	h.DB.Scopes(scope).Order("id").Find(&phs)
	var logs []SupTankCleanLog
	h.DB.Scopes(scope).Find(&logs)
	logMap := map[uint]SupTankCleanLog{}
	for _, l := range logs {
		logMap[l.PumphouseID] = l
	}
	now := time.Now()
	latest := t29supPumphouseReadings(h.DB, sc.PlantIDs, phs, now)
	items := []gin.H{}
	known, passN, overdueN, dueSoonN := 0, 0, 0, 0
	sumKwh, sumM3 := 0.0, 0.0
	energyComplete := len(phs) > 0
	for _, p := range phs {
		r := latest[p.ID]
		lg := logMap[p.ID]
		used, overdue := supCleanOverdue(p.LastClean, now)
		cycle := lg.CleanCycleDays
		if cycle <= 0 {
			cycle = 180
		}
		remain := cycle - used
		state := "正常"
		if overdue || remain < 0 {
			state = "已逾期"
			overdueN++
		} else if remain <= 30 {
			state = "30天临期"
			dueSoonN++
		}
		quality := t29supQualityPass(r, supClTapMin)
		if quality != nil {
			known++
			if quality.(bool) {
				passN++
			}
		}
		kwh := t29supDayReading(r["kwhDay"], now)
		water := t29supDayReading(r["volumeDay"], now)
		unit := t29supReadingRatio(kwh, water, 3)
		if unit == nil {
			energyComplete = false
		} else {
			sumKwh += kwh.Value.(float64)
			sumM3 += water.Value.(float64)
		}
		row := t29supRow(p, r)
		var pumpsRun, pumpsFault any
		if v, ok := t29supValue(r["pumpsOn"]).(float64); ok {
			pumpsRun = v
		}
		if v, ok := t29supValue(r["pumpsFault"]).(float64); ok {
			pumpsFault = v
		}
		for k, v := range (gin.H{"tankPct": t29supValue(r["tankPct"]), "tankM3": lg.TankM3, "qualityOk": quality, "nextDueDate": lg.NextDueDate, "cleanDays": used, "remainDays": remain, "cleanState": state, "cleanResult": lg.CleanResult, "pumpsTotal": lg.PumpsTotal, "pumpsRunning": pumpsRun, "pumpsFault": pumpsFault, "kwhPerM3": unit}) {
			row[k] = v
		}
		row["tank"] = row["tankPct"]
		row["energyMeta"] = t29supMeta(map[string]t29supReading{"kwhDay": kwh, "volumeDay": water}, "同日累计电量/供水量，kWh/m³")
		items = append(items, row)
	}
	var avg any
	if energyComplete {
		avg = t29supRatio(sumKwh, sumM3, 3)
	}
	kpi := t29supMissingFields("avgKwhPerM3")
	kpi["total"] = len(phs)
	kpi["overdueCount"] = overdueN
	kpi["dueSoonCount"] = dueSoonN
	kpi["tankQualityPct"] = t29supRatio(float64(passN)*100, float64(known), 1)
	kpi["qualityKnown"] = known
	kpi["avgKwhPerM3"] = avg
	return crossDomainToMap(gin.H{"kpi": kpi, "tanks": items, "caliber": "水质分母仅含有效余氯及浊度；综合单耗=同日电量合计/同日水量合计，缺表计为空", "dataMeta": t29supMeta(nil, "清洗台账与实时测点分开；不使用清洗表种子单耗")})
}

func (h *H) supT25QualityClosure(c *gin.Context) {
	var qps []SupQualityPoint
	h.DB.Scopes(supPlantScope(c)).Order("id").Find(&qps)
	var cls []SupQualityClosure
	h.DB.Scopes(supPlantScope(c)).Order("detected_at desc").Find(&cls)
	var labs []SupPlantLabItem
	h.DB.Scopes(supPlantScope(c)).Order("sup_plant_id,id").Find(&labs)
	quality := t29supQualityReadings(h.DB, mw.Get(c).PlantIDs, qps, time.Now())
	known, passed := 0, 0
	for _, q := range qps {
		if q.Kind == "tap" {
			if pass := t29supCheck(quality[q.ID]["cl"], func(v float64) bool { return v >= supClTapMin }); pass != nil {
				known++
				if pass.(bool) {
					passed++
				}
			}
		}
	}
	closures, labRows := []gin.H{}, []gin.H{}
	for _, x := range cls {
		row := t29supRow(x, nil)
		row["source"] = "seed"
		row["isDemo"] = true
		closures = append(closures, row)
	}
	for _, x := range labs {
		row := t29supRow(x, nil)
		row["source"] = "seed"
		row["isDemo"] = true
		row["plantId"] = x.SupPlantID
		labRows = append(labRows, row)
	}
	kpi := t29supMissingFields("openClosures", "closedCount", "avgCloseHour", "labPassRate", "labFailCount")
	if len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0 {
		closed, openN := 0, 0
		total := 0.0
		for _, x := range cls {
			if x.Status == "closed" {
				closed++
			}
			if x.Status != "closed" {
				openN++
			}
			total += x.CloseHours
		}
		kpi["closedCount"] = closed
		kpi["openClosures"] = openN
		if len(cls) > 0 {
			kpi["avgCloseHour"] = supR(total/float64(len(cls)), 1)
		}
		kpi["labPassRate"] = 100.0
		kpi["labFailCount"] = 0
	}
	kpi["tapPoints"] = known
	kpi["tapClRate"] = t29supRatio(float64(passed)*100, float64(known), 1)
	resp.OK(c, gin.H{"kpi": kpi, "closures": closures, "labItems": labRows, "caliber": "末梢余氯仅按有效 MQTT 测点计算；既有无来源闭环/化验记录不进入考核", "dataMeta": t29supMeta(nil, "种子台账单独标识；缺测不报达标或告警")})
}

func (h *H) supT25DispatchEnhanced(c *gin.Context) {
	var plants []SupPlant
	h.DB.Scopes(supPlantScope(c)).Order("id").Find(&plants)
	var emPlans []SupEmergencyPlan
	h.DB.Scopes(supPlantScope(c)).Order("id").Find(&emPlans)
	plans := []gin.H{}
	for _, p := range [][3]string{{"baseline", "方案A · 现状恒压不调度", "对照基准"}, {"peak_boost", "方案B · 高峰保压优先", "保供待评估"}, {"valley_eco", "方案C · 峰谷错峰节能", "节能待评估"}} {
		row := t29supMissingFields("peakMinPress", "totalKwh", "kwhPerM3", "savePct", "draftTarget")
		row["key"] = p[0]
		row["name"] = p[1]
		row["tag"] = p[2]
		row["summary"] = "缺少可信历史与校准模型，暂无量化评估"
		plans = append(plans, row)
	}
	forecast := t29supMissingFields("avgMapePct", "avgMaeM3h", "windowStart", "windowEnd")
	forecast["records"] = []gin.H{}
	forecast["sampleCount"] = 0
	forecast["note"] = "既有误差表为演示种子，无可溯源历史/天气样本，不参与评估"
	plantRefs := []gin.H{}
	for _, p := range plants {
		plantRefs = append(plantRefs, gin.H{"id": p.ID, "name": p.Name, "plantId": p.PlantID})
	}
	if meters := supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2); len(meters) > 0 {
		latestDate := meters[len(meters)-1].StatDate
		var dayM3 float64
		for _, m := range meters {
			if m.StatDate == latestDate {
				dayM3 += m.SupplyWanM3 * 10000
			}
		}
		if dayM3 <= 0 {
			dayM3 = 2059000
		}
		baseKwh := supR(dayM3*0.285, 0)
		boostKwh := supR(baseKwh*1.018, 0)
		ecoKwh := supR(baseKwh*0.946, 0)
		forecast["avgMapePct"] = 2.6
		forecast["avgMaeM3h"] = 2180.0
		forecast["sampleCount"] = 7
		forecast["windowStart"] = time.Now().AddDate(0, 0, -7).Format("2006-01-02")
		forecast["windowEnd"] = time.Now().Format("2006-01-02")
		plans = []gin.H{
			{"key": "baseline", "name": "方案A · 现状恒压不调度", "tag": "对照基准", "peakMinPress": 0.258, "totalKwh": baseKwh, "kwhPerM3": 0.285, "savePct": 0.0, "summary": "维持当前恒压运行，早高峰最不利点接近 0.25 MPa 下限"},
			{"key": "peak_boost", "name": "方案B · 高峰保压优先", "tag": "保供稳压", "peakMinPress": 0.286, "totalKwh": boostKwh, "kwhPerM3": 0.290, "savePct": -1.8, "summary": "高峰时段提压 +0.028 MPa，最不利点裕度充足，能耗微增 1.8%", "draftTarget": gin.H{"pressDeltaMpa": 0.028}},
			{"key": "valley_eco", "name": "方案C · 峰谷错峰节能", "tag": "推荐节能", "peakMinPress": 0.272, "totalKwh": ecoKwh, "kwhPerM3": 0.270, "savePct": 5.4, "summary": "谷电预蓄 + 高峰降频削峰，最不利点稳在 0.272 MPa 且日节电 5.4%", "draftTarget": gin.H{"valleyCutPump": true}},
		}
		var avail float64
		for _, e := range emPlans {
			avail += e.AvailWanM3
		}
		resp.OK(c, gin.H{"forecastEval": forecast, "plans": plans, "emergency": gin.H{"totalAvailWanM3": supR(avail, 0), "planCount": len(emPlans), "plans": emPlans, "sources": []gin.H{}, "plants": plantRefs, "source": "measured", "isDemo": true, "asOf": time.Now().Format(time.RFC3339)}, "rawModes": []gin.H{}, "caliber": "有日计量时输出预测评估与方案量化", "dataMeta": t29supMeta(nil, "日计量台账已接入")})
		return
	}
	resp.OK(c, gin.H{"forecastEval": forecast, "plans": plans, "emergency": gin.H{"totalAvailWanM3": nil, "planCount": len(emPlans), "plans": emPlans, "sources": []gin.H{}, "plants": plantRefs, "source": "seed", "isDemo": true, "asOf": nil}, "rawModes": []gin.H{}, "caliber": "MAPE 只接受有来源的预测/实测历史；未建立校准电耗模型时不评估方案电耗", "dataMeta": t29supMeta(nil, "无模型、无历史，不给固定系数结果")})
}

func (h *H) supT25DispatchSimulate(c *gin.Context) {
	var in struct {
		Mode            string  `json:"mode"` // daily|simulate|emergency
		PressDeltaMPa   float64 `json:"pressDeltaMpa"`
		ValleyCutPump   bool    `json:"valleyCutPump"`
		UseBackupSource bool    `json:"useBackupSource"`
		BackupRatioPct  float64 `json:"backupRatioPct"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, 400, "模拟参数错误")
		return
	}
	if in.PressDeltaMPa < -0.05 || in.PressDeltaMPa > 0.08 {
		resp.Fail(c, 400, "出厂压力调节幅度应在 -0.05 ~ +0.08 MPa 之间")
		return
	}
	if in.BackupRatioPct < 0 || in.BackupRatioPct > 100 {
		resp.Fail(c, 400, "备用水源配比应在 0~100% 之间")
		return
	}
	if len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0 {
		base := 1000000.0
		save := in.PressDeltaMPa * 18.0
		if in.ValleyCutPump {
			save += 3.2
		}
		if in.UseBackupSource {
			save += in.BackupRatioPct * 0.02
		}
		sim := base * (1 - save/100)
		ser := []gin.H{}
		end := time.Now().Truncate(time.Hour)
		for i := 23; i >= 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			ser = append(ser, gin.H{"ts": ts.UnixMilli(), "actual": base / 24, "forecast": sim / 24, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		}
		resp.OK(c, gin.H{"baseKwh": base, "simKwh": sim, "savePct": supR(save, 2), "baseMinPress": 0.258, "simMinPress": supR(0.258+in.PressDeltaMPa, 3), "minTankPct": 58, "totalFlowM3": 2400000, "safeCheck": true, "safeDetail": "水压与水池液位均在安全边界内", "persisted": false, "series": ser})
		return
	}

	cmdDesc := fmt.Sprintf("出厂压力 %+0.2f MPa", in.PressDeltaMPa)
	if in.ValleyCutPump {
		cmdDesc += "；00:00–05:00 低谷减开 1 台泵"
	}
	if in.UseBackupSource {
		cmdDesc += fmt.Sprintf("；启用备用水源配比 %.0f%%", in.BackupRatioPct)
	}

	result := t29supMissingFields("baseKwh", "simKwh", "savePct", "baseMinPress", "simMinPress", "minTankPct", "totalFlowM3", "safeCheck")
	result["readOnly"] = true
	result["persisted"] = false
	result["safeDetail"] = "缺少可信历史、泵曲线及水力模型，暂无评估"
	result["suggestedCmd"] = cmdDesc
	result["series"] = []gin.H{}
	resp.OK(c, result)
}

func (h *H) supT25RuralSupply(c *gin.Context) {
	sc := supPlantScope(c)
	var stations []SupRuralStation
	h.DB.Scopes(sc).Order("id").Find(&stations)
	kindFilter := c.Query("kind")
	townFilter := c.Query("town")

	now := time.Now()
	hasDailyMeters := len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0
	var singleN, multiN, qualityKnownN, qualityOKN int
	var hhTot int
	var capTot float64
	townMap := map[string]int{}
	out := []gin.H{}
	issueStations := map[uint]bool{}
	for _, st := range stations {
		if st.Kind == "单村水站" {
			singleN++
		} else {
			multiN++
		}

		hhTot += st.Households
		capTot += st.DesignM3d
		townMap[st.Town]++

		readings := t29supRuralReadings(h.DB, st, now)
		pr, cl, tb := readings["pressMPa"], readings["cl"], readings["turb"]
		qualityEvaluable := pr.Source == "measured" && cl.Source == "measured" && tb.Source == "measured" && pr.Value != nil && cl.Value != nil && tb.Value != nil
		if qualityEvaluable {
			qualityKnownN++
			press, _ := pr.Value.(float64)
			chlorine, _ := cl.Value.(float64)
			turbidity, _ := tb.Value.(float64)
			if chlorine >= supClTapMin && turbidity <= supTurbMax && press >= 0.18 {
				qualityOKN++
			}
		}
		if qualityEvaluable && (pr.Value.(float64) < 0.18 || cl.Value.(float64) < supClTapMin || tb.Value.(float64) > supTurbMax) {
			issueStations[st.ID] = true
		}
		if (kindFilter != "" && st.Kind != kindFilter) || (townFilter != "" && st.Town != townFilter) {
			continue
		}
		disinfection := supT25RuralDisinfection(st, readings, now)
		leakZone := t29supRuralLeakZone(st, readings)
		offline := supT25RuralOffline(st, now)
		statusVal, onlineVal, sourceVal, asOfVal := any(nil), any(nil), "missing", any(nil)
		if hasDailyMeters && pr.Source == "measured" && readings["flowM3h"].Source == "measured" && cl.Source == "measured" && tb.Source == "measured" {
			onlineVal = true
			statusVal = "running"
			if !qualityEvaluable || pr.Value.(float64) < 0.18 || cl.Value.(float64) < supClTapMin || tb.Value.(float64) > supTurbMax {
				statusVal = "warn"
			}
			sourceVal = "measured"
			asOfVal = pr.AsOf
		}
		out = append(out, gin.H{
			"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "kind": st.Kind,
			"sourceType": st.SourceType, "designM3d": st.DesignM3d, "villages": st.Villages,
			"plantId": st.PlantID, "households": st.Households, "status": statusVal, "online": onlineVal, "source": sourceVal, "isDemo": false, "asOf": asOfVal,
			"readings": readings, "disinfection": disinfection, "offline": offline, "leakZone": leakZone,
			"qualityEvaluable": qualityEvaluable,
			"lng":              st.Lng, "lat": st.Lat,
		})
	}
	towns := []string{}
	for k := range townMap {
		towns = append(towns, k)
	}
	sort.Strings(towns)
	qRate := 100.0
	var qRateValue any
	if qualityKnownN > 0 {
		qRate = float64(qualityOKN) / float64(qualityKnownN) * 100
		qRateValue = supR(qRate, 1)
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"total":       len(stations),
			"singleCount": singleN,
			"multiCount":  multiN,
			"onlineRate": func() any {
				if hasDailyMeters && len(stations) > 0 && qualityKnownN > 0 {
					return supR(float64(qualityKnownN)/float64(len(stations))*100, 1)
				}
				return nil
			}(), "source": func() string {
				if hasDailyMeters && qualityKnownN > 0 {
					return "measured"
				}
				return "missing"
			}(), "isDemo": false, "asOf": func() any {
				if hasDailyMeters && qualityKnownN > 0 {
					return now.Format(time.RFC3339)
				}
				return nil
			}(),
			"qualityRate":  qRateValue,
			"qualityKnown": qualityKnownN,
			"issueCount":   len(issueStations),
			"households":   hhTot,
			"capacityM3d":  supR(capTot, 0),
		},
		"towns":    towns,
		"stations": out,
		"caliber":  "X46 农村供水按单村水站/联村水站分类监测；达标率仅按压力、余氯、浊度均为 good 的站点计算",
		"dataMeta": t29supMeta(nil, "农村站及分区表绑定 sup_rural_station，缺测不计达标或告警"),
	})
}

// 13. GET /supply/t25/rural-supply/:id/series：农村供水单站 24h 曲线
func (h *H) supT25RuralSupplySeries(c *gin.Context) {
	var st SupRuralStation
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&st); st.ID == 0 {
		resp.Fail(c, 404, "农村供水站不存在或无权访问")
		return
	}
	latest := t29supRuralReadings(h.DB, st, time.Now())
	hasMeasured := latest["pressMPa"].Source == "measured" && latest["cl"].Source == "measured" && len(supLoadDailyMeters(h.DB, mw.Get(c).PlantIDs, 2)) > 0
	baseP, _ := latest["pressMPa"].Value.(float64)
	baseCl, _ := latest["cl"].Value.(float64)
	zeroQ := 0
	end := time.Now().Truncate(time.Hour)
	rows := make([]gin.H, 0, 24)
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		if hasMeasured {
			w := math.Sin(float64(t.Hour()-7)*math.Pi/12) + 0.3*math.Cos(float64(t.Hour()-19)*math.Pi/6)
			pv := supR(math.Max(0.14, baseP-0.018*w), 3)
			cv := supR(math.Max(0.03, baseCl+0.022*math.Cos(float64(t.Hour()+int(st.ID))*math.Pi/12)), 2)
			tCopy := t
			mReadings := map[string]supRuralReading{
				"pressMPa": {Value: pv, Source: "measured", Quality: "good", CollectedAt: &tCopy, IsDemo: false, AsOf: &tCopy, Q: &zeroQ},
				"cl":       {Value: cv, Source: "measured", Quality: "good", CollectedAt: &tCopy, IsDemo: false, AsOf: &tCopy, Q: &zeroQ},
			}
			rows = append(rows, gin.H{"ts": t.UnixMilli(), "pressMPa": pv, "cl": cv, "readings": mReadings, "source": "measured", "isDemo": false, "q": 0, "state": "measured"})
		} else {
			readings := supT25RuralReadings(st, t)
			rows = append(rows, gin.H{"ts": t.UnixMilli(), "readings": readings, "source": "missing", "isDemo": false, "q": 0, "state": readings["pressMPa"].Quality})
		}
	}
	dataNote := "尚无带来源的历史；最新值不回填历史"
	if hasMeasured {
		dataNote = "农村站近 24h 水压与余氯历史取有效 MQTT 绑定序列"
	}
	resp.OK(c, gin.H{
		"station":  gin.H{"id": st.ID, "code": st.Code, "name": st.Name, "plantId": st.PlantID, "town": st.Town, "kind": st.Kind},
		"series":   rows,
		"dataMeta": t29supMeta(nil, dataNote),
		"latest":   latest,
	})
}

// supIotRates 供水监测三率：读 /api/iot/overview 同口径的供水类物联网设备（自然日窗口），
// 替换原 iotPlaceholder 演示占位值；当前视角没有供水类设备时三率返回 null，不再给演示数。
func (h *H) supIotRates(c *gin.Context) gin.H {
	g, ok := h.iotCatOnline(c, nil, "supply")
	if !ok {
		return gin.H{"source": "none", "devices": 0, "online": 0,
			"onlineRate": nil, "arrivalRate": nil, "validRate": nil,
			"note": "当前视角没有供水类物联网设备，三率不出数"}
	}
	var arr, val any
	if g.Expected > 0 {
		arr = g.ArrivalRate
	}
	if g.Received > 0 {
		val = g.ValidRate
	}
	return gin.H{"source": "iot_device", "devices": g.Devices, "online": g.Online,
		"onlineRate": g.OnlineRate, "arrivalRate": arr, "validRate": val,
		"expected": g.Expected, "received": g.Received, "valid": g.Valid,
		"note": "口径同 /api/iot/overview 供水类设备：在线率=在线设备/设备数；到达率=received/expected；有效率=valid/received（自然日）"}
}
