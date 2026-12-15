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
	sc := supPlantScope(c)
	var plants []SupPlant
	h.DB.Scopes(sc).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(sc).Order("id").Find(&dmas)
	var exts []SupDmaExt
	h.DB.Scopes(sc).Find(&exts)
	extMap := map[uint]SupDmaExt{}
	for _, x := range exts {
		extMap[x.DmaID] = x
	}
	yday := supToday().AddDate(0, 0, -1)
	cjj, _ := supCalcGroupCjj92(dmas, extMap, yday)

	var eStats []SupEnergyStat
	h.DB.Scopes(sc).Order("stat_date asc, sup_plant_id asc").Find(&eStats)
	type dayAgg struct {
		inKwh, inM3, delKwh, delM3, secKwh, secM3 float64
	}
	byDate := map[string]*dayAgg{}
	var dateOrder []string
	byPlant := map[uint]*dayAgg{}
	for _, e := range eStats {
		d := byDate[e.StatDate]
		if d == nil {
			d = &dayAgg{}
			byDate[e.StatDate] = d
			dateOrder = append(dateOrder, e.StatDate)
		}
		d.inKwh += e.IntakeKwh
		d.inM3 += e.IntakeM3
		d.delKwh += e.DeliveryKwh
		d.delM3 += e.DeliveryM3
		d.secKwh += e.SecondaryKwh
		d.secM3 += e.SecondaryM3

		pa := byPlant[e.SupPlantID]
		if pa == nil {
			pa = &dayAgg{}
			byPlant[e.SupPlantID] = pa
		}
		pa.inKwh += e.IntakeKwh
		pa.inM3 += e.IntakeM3
		pa.delKwh += e.DeliveryKwh
		pa.delM3 += e.DeliveryM3
		pa.secKwh += e.SecondaryKwh
		pa.secM3 += e.SecondaryM3
	}

	trend := []gin.H{}
	var totInKwh, totInM3, totDelKwh, totDelM3, totSecKwh, totSecM3 float64
	for _, dt := range dateOrder {
		d := byDate[dt]
		totInKwh += d.inKwh
		totInM3 += d.inM3
		totDelKwh += d.delKwh
		totDelM3 += d.delM3
		totSecKwh += d.secKwh
		totSecM3 += d.secM3
		inU := d.inKwh / math.Max(1, d.inM3)
		delU := d.delKwh / math.Max(1, d.delM3)
		secU := d.secKwh / math.Max(1, d.secM3)
		label := dt
		if len(dt) >= 10 {
			label = dt[5:]
		}
		trend = append(trend, gin.H{
			"date":         label,
			"intakeUnit":   supR(inU, 3),
			"deliveryUnit": supR(delU, 3),
			"secUnit":      supR(secU, 3),
			"totalUnit":    supR(inU+delU+secU, 3),
		})
	}
	plantRank := []gin.H{}
	for _, p := range plants {
		pa := byPlant[p.ID]
		if pa == nil {
			continue
		}
		inU := pa.inKwh / math.Max(1, pa.inM3)
		delU := pa.delKwh / math.Max(1, pa.delM3)
		secU := pa.secKwh / math.Max(1, pa.secM3)
		plantRank = append(plantRank, gin.H{
			"plantId":      p.ID,
			"name":         p.Name,
			"intakeUnit":   supR(inU, 3),
			"deliveryUnit": supR(delU, 3),
			"secUnit":      supR(secU, 3),
			"totalUnit":    supR(inU+delU+secU, 3),
			"kwhTotal":     supR(pa.inKwh+pa.delKwh+pa.secKwh, 0),
		})
	}
	sort.SliceStable(plantRank, func(i, j int) bool {
		return plantRank[i]["totalUnit"].(float64) > plantRank[j]["totalUnit"].(float64)
	})

	inAvg := totInKwh / math.Max(1, totInM3)
	delAvg := totDelKwh / math.Max(1, totDelM3)
	secAvg := totSecKwh / math.Max(1, totSecM3)

	eightMaps := []gin.H{
		{"key": "overview", "name": "1.综合一张图", "path": "/supply/overview", "stage": "已建成"},
		{"key": "raw", "name": "2.原水一张图", "path": "/supply/source?view=raw", "stage": "已建成"},
		{"key": "plant", "name": "3.制水生产", "path": "/supply/source?view=plant", "stage": "已建成"},
		{"key": "network", "name": "4.管网与关阀", "path": "/supply/leak?view=network", "stage": "已建成"},
		{"key": "leak", "name": "5.漏损与五级分区", "path": "/supply/leak?view=cjj92", "stage": "已建成"},
		{"key": "secondary", "name": "6.二次供水", "path": "/supply/secondary", "stage": "已建成"},
		{"key": "quality", "name": "7.水质保障", "path": "/supply/quality", "stage": "已建成"},
		{"key": "dispatch", "name": "8.供水调度", "path": "/supply/dispatch", "stage": "已建成"},
	}

	resp.OK(c, gin.H{
		"eightMaps": eightMaps,
		"cjj92":     cjj,
		"energy": gin.H{
			"intakeUnit":   supR(inAvg, 3),
			"deliveryUnit": supR(delAvg, 3),
			"secUnit":      supR(secAvg, 3),
			"totalUnit":    supR(inAvg+delAvg+secAvg, 3),
			"trend":        trend,
			"byPlant":      plantRank,
		},
		"iotRates": h.supIotRates(c),
		"caliber":  "CJJ 92-2016（漏损评定）；分项电耗=取水/送水/二供各自电量÷各自水量（kWh/m³）",
		"dataMeta": supAuditDataMeta("supply_energy", "取水/送水/二供分项电耗当前读 ext 种子，第0批合入后切分项电表"),
	})
}

// 2. GET /supply/t25/raw-water：X42 原水一张图 + S01 取水许可 + X43 水源在线四项
func (h *H) supT25RawWater(c *gin.Context) {
	sc := supPlantScope(c)
	var sources []SupSource
	h.DB.Scopes(sc).Order("id").Find(&sources)
	var perms []SupSourcePermit
	h.DB.Scopes(sc).Order("id").Find(&perms)
	var pumps []SupRawPump
	h.DB.Scopes(sc).Order("id").Find(&pumps)
	var pipes []SupRawPipe
	h.DB.Scopes(sc).Order("id").Find(&pipes)
	var plants []SupPlant
	h.DB.Scopes(sc).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(sc).Find(&dmas)

	permBySrc := map[uint]SupSourcePermit{}
	for _, p := range perms {
		permBySrc[p.SourceID] = p
	}
	now := time.Now()
	flowByPlant := map[uint]float64{}
	for _, d := range dmas {
		flowByPlant[d.SupPlant] += supDmaFlow(d, now)
	}
	intakeBySrc := map[uint]float64{}
	plantOut := []gin.H{}
	for _, p := range plants {
		o := flowByPlant[p.ID]
		intakeBySrc[p.SourceID] += o * 1.03
		plantOut = append(plantOut, gin.H{
			"id": p.ID, "code": p.Code, "name": p.Name, "sourceId": p.SourceID,
			"capacity": p.Capacity, "output": supR(o, 0), "lng": p.Lng, "lat": p.Lat,
		})
	}

	var totQuota, totYtd float64
	var warnN, switchingN int
	srcOut := []gin.H{}
	for _, s := range sources {
		pm := permBySrc[s.ID]
		turb, cl, ph, temp, lv := supT25SourceLive(s, pm, now)
		rem := math.Max(0, pm.AnnualQuotaWanM3-pm.YtdIntakeWanM3)
		pct := 0.0
		if pm.AnnualQuotaWanM3 > 0 {
			pct = pm.YtdIntakeWanM3 / pm.AnnualQuotaWanM3 * 100
		}
		totQuota += pm.AnnualQuotaWanM3
		totYtd += pm.YtdIntakeWanM3
		var issues []string
		if s.Algae > 1500 {
			issues = append(issues, "藻密度偏高")
		}
		if s.WaterClass > 3 {
			issues = append(issues, "超Ⅲ类")
		}
		if lv < s.LowLevel+0.3 {
			issues = append(issues, "近最低运行水位")
		}
		if pct >= 85 {
			issues = append(issues, "许可余量紧张")
		}
		if len(issues) > 0 {
			warnN++
		}
		if pm.SwitchStatus != "主供" && pm.SwitchStatus != "待命" {
			switchingN++
		}
		srcOut = append(srcOut, gin.H{
			"id": s.ID, "code": s.Code, "name": s.Name, "kind": s.Kind,
			"capacity": s.Capacity, "level": lv, "lowLevel": s.LowLevel, "waterClass": s.WaterClass,
			"nh3": s.NH3, "codMn": s.CODMn, "algae": s.Algae, "protectKm2": s.ProtectKm2,
			"intakeM3h": supR(intakeBySrc[s.ID], 0), "lng": s.Lng, "lat": s.Lat,
			"permitNo": pm.PermitNo, "statYear": pm.StatYear,
			"annualQuotaWanM3": pm.AnnualQuotaWanM3, "ytdIntakeWanM3": pm.YtdIntakeWanM3,
			"remainWanM3": supR(rem, 1), "quotaPct": supR(pct, 1),
			"switchStatus": pm.SwitchStatus, "odorLevel": pm.OdorLevel,
			"turb": turb, "cl": cl, "ph": ph, "temp": temp,
			"backupForId": pm.BackupForID, "backupAvailWanM3": pm.BackupAvailWanM3,
			"issues": issues,
		})
	}

	pipeOut := []gin.H{}
	for _, pp := range pipes {
		pipeOut = append(pipeOut, gin.H{
			"id": pp.ID, "code": pp.Code, "name": pp.Name,
			"sourceId": pp.SourceID, "rawPumpId": pp.RawPumpID, "supPlantId": pp.SupPlantID,
			"diameter": pp.Diameter, "lengthKm": pp.LengthKm, "material": pp.Material,
			"flowM3h": pp.FlowM3h, "pressMPa": pp.PressMPa, "status": pp.Status,
			"path": supParsePath(pp.PathJSON),
		})
	}

	remTotal := math.Max(0, totQuota-totYtd)
	quotaUsePct := 0.0
	if totQuota > 0 {
		quotaUsePct = totYtd / totQuota * 100
	}
	resp.OK(c, gin.H{
		"kpi": gin.H{
			"sources":          len(sources),
			"rawPumps":         len(pumps),
			"rawPipes":         len(pipes),
			"annualQuotaWanM3": supR(totQuota, 1),
			"ytdIntakeWanM3":   supR(totYtd, 1),
			"remainWanM3":      supR(remTotal, 1),
			"quotaPct":         supR(quotaUsePct, 1),
			"warnCount":        warnN,
			"switchingCount":   switchingN,
		},
		"sources":  srcOut,
		"rawPumps": pumps,
		"rawPipes": pipeOut,
		"plants":   plantOut,
		"caliber":  "S01 取水许可按年累计取水量/年许可指标统计；X43 在线四项为浊度/余氯/pH/水温",
		"dataMeta": supAuditDataMeta("supply_source", "水源在线四项与原水泵站实时量当前读 ext 种子，第0批接入后切换"),
	})
}

// 3. GET /supply/t25/sources/:id/series：水源在线四项（X43）+ 水位 24h 曲线
func (h *H) supT25SourceSeries(c *gin.Context) {
	var s SupSource
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&s); s.ID == 0 {
		resp.Fail(c, 404, "水源不存在或无权访问")
		return
	}
	var pm SupSourcePermit
	h.DB.Where("source_id = ?", s.ID).Limit(1).Find(&pm)
	end := time.Now().Truncate(time.Hour)
	rows := make([]gin.H, 0, 24)
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		turb, cl, ph, temp, lv := supT25SourceLive(s, pm, t)
		rows = append(rows, gin.H{"ts": t.UnixMilli(), "turb": turb, "cl": cl, "ph": ph, "temp": temp, "level": lv})
	}
	resp.OK(c, gin.H{"source": s, "permit": pm, "series": rows, "dataMeta": supAuditDataMeta("supply_source", "")})
}

// 4. GET /supply/t25/plants/:id/process：S02 水厂工艺过程 + S03/X44 GB 5749 出厂全项
func (h *H) supT25PlantProcess(c *gin.Context) {
	var p SupPlant
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&p); p.ID == 0 {
		resp.Fail(c, 404, "水厂不存在或无权访问")
		return
	}
	var proc SupPlantProcess
	h.DB.Where("sup_plant_id = ?", p.ID).Limit(1).Find(&proc)
	var labs []SupPlantLabItem
	h.DB.Where("sup_plant_id = ?", p.ID).Order("id").Find(&labs)

	now := time.Now()
	coagTurb, headLoss, contactMin, tankPct, freqHz := supT25PlantProcLive(p, proc, now)
	outTurb, outCl, outPH, outPress, _ := supPlantNow(p, now)

	stages := []gin.H{
		{"step": 1, "name": "混凝沉淀", "metric": "沉淀池浊度", "value": coagTurb, "unit": "NTU", "limit": "≤ 2.0", "ok": coagTurb <= 2.0, "detail": fmt.Sprintf("PAC 投加 %.1f mg/L", proc.PacDoseMgL)},
		{"step": 2, "name": "砂滤/超滤", "metric": "滤池水头损失", "value": headLoss, "unit": "m", "limit": "≤ 2.2", "ok": headLoss <= 2.2, "detail": fmt.Sprintf("连续过滤 %.1f h", proc.FilterRunHours)},
		{"step": 3, "name": "消毒接触", "metric": "接触时间", "value": contactMin, "unit": "min", "limit": "≥ 30", "ok": contactMin >= 30.0, "detail": fmt.Sprintf("%s · 余氯 %.2f mg/L", proc.Disinfectant, outCl)},
		{"step": 4, "name": "清水池调蓄", "metric": "清水池液位", "value": tankPct, "unit": "%", "limit": "35~95%", "ok": tankPct >= 35 && tankPct <= 95, "detail": fmt.Sprintf("总容积 %.0f m³", p.TankM3)},
		{"step": 5, "name": "二级泵房送水", "metric": "机组频率", "value": freqHz, "unit": "Hz", "limit": "35~50", "ok": freqHz >= 35 && freqHz <= 50, "detail": fmt.Sprintf("运行 %d/%d 台 · %.3f MPa", p.PumpsOn, p.Pumps, outPress)},
		{"step": 6, "name": "出厂水管控", "metric": "出厂浊度/pH", "value": outTurb, "unit": "NTU", "limit": "≤ 1.0", "ok": isGb5749FactoryPass(outCl, contactMin, outTurb, outPH), "detail": fmt.Sprintf("pH %.2f · GB 5749-2022", outPH)},
	}

	end := now.Truncate(time.Hour)
	series := make([]gin.H, 0, 24)
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		ct, hl, cm, tk, fr := supT25PlantProcLive(p, proc, t)
		series = append(series, gin.H{"ts": t.UnixMilli(), "coagTurb": ct, "headLoss": hl, "contactMin": cm, "tankPct": tk, "freqHz": fr})
	}

	passN, failN := 0, 0
	var failed []string
	for _, it := range labs {
		if it.Pass {
			passN++
		} else {
			failN++
			failed = append(failed, it.ItemName)
		}
	}

	resp.OK(c, gin.H{
		"plant":  p,
		"proc":   proc,
		"stages": stages,
		"series": series,
		"gb5749": gin.H{
			"total":       len(labs),
			"testedCount": len(labs),
			"hasLabData":  len(labs) > 0,
			"pass":        passN,
			"fail":        failN,
			"allPass":     len(labs) > 0 && failN == 0 && isGb5749FactoryPass(outCl, contactMin, outTurb, outPH),
			"failedItems": failed,
			"contactMin":  contactMin,
			"items":       labs,
			"standard":    "GB 5749-2022《生活饮用水卫生标准》表1及表4（游离氯接触 ≥30 min 且出厂 ≥0.3 mg/L）",
		},
		"dataMeta": supAuditDataMeta("supply_plant", "水厂过程测点与化验全项当前读 ext 种子，第0批合入后切 supply_* 实时点"),
	})
}

// 5. GET /supply/t25/leak/cjj92：S04 CJJ 92 评定 + S05 MNF 合法扣减 + S11/X03 水平衡瀑布图 + X45 五级分区
func (h *H) supT25LeakCjj92(c *gin.Context) {
	sc := supPlantScope(c)
	var dmas []SupDma
	h.DB.Scopes(sc).Order("id").Find(&dmas)
	var exts []SupDmaExt
	h.DB.Scopes(sc).Find(&exts)
	var trees []SupZoneTree
	h.DB.Scopes(sc).Order("level asc, id asc").Find(&trees)

	extMap := map[uint]SupDmaExt{}
	for _, x := range exts {
		extMap[x.DmaID] = x
	}
	yday := supToday().AddDate(0, 0, -1)
	groupRes, groupCorr := supCalcGroupCjj92(dmas, extMap, yday)

	dmaList := []gin.H{}
	var mnfOverN, noiseSuspectTot int
	for _, d := range dmas {
		s, l := supDmaDay(d, yday)
		mnf := supDmaMnf(d, yday)
		ex := extMap[d.ID]
		res := calcCjj92(s, l, ex.FreeAuthM3d, ex.FreeUnmeteredM3d, ex.ApparentMeterDiffMd, ex.ApparentEstimateMd,
			ex.CorrMeterPct, ex.CorrLenPct, ex.CorrPressPct, ex.CorrFrostPct)
		legitNight := ex.NightLegitM3h + ex.NightBigUserM3h
		if legitNight <= 0 {
			legitNight = d.Legit / 24 * supCurve[3]
		}
		netLeakH := math.Max(0, mnf-legitNight)
		mnfRatio := mnf / math.Max(0.1, s/24) * 100
		lim := ex.MnfRatioLimit
		if lim <= 0 {
			lim = 25.0
		}
		overMnf := mnfRatio > lim
		if overMnf {
			mnfOverN++
		}
		noiseSuspectTot += ex.NoiseSuspects
		dmaList = append(dmaList, gin.H{
			"id": d.ID, "code": d.Code, "name": d.Name, "users": d.Users, "pipeKm": d.PipeKm, "press": d.Press,
			"lng": d.Lng, "lat": d.Lat, "statYear": ex.StatYear,
			"supply": res.SupplyM3d, "sales": res.SalesM3d, "registered": res.RegisteredM3d,
			"nrw": res.NrwPct, "rwl": res.RwlPct, "rbl": res.RblPct, "corrTotal": res.CorrTotalPct, "cjjGrade": res.Grade,
			"realLossM3d": res.RealLossM3d, "apparentLossM3d": res.ApparentLossM3d, "freeUnmeteredM3d": res.FreeUnmeteredM3d,
			"mnf": supR(mnf, 1), "nightLegitM3h": supR(legitNight, 1), "netLeakM3h": supR(netLeakH, 1),
			"mnfRatio": supR(mnfRatio, 1), "mnfLimit": lim, "mnfOver": overMnf,
			"meterToHomePct": ex.MeterToHomePct, "noiseSensors": ex.NoiseSensors, "noiseSuspects": ex.NoiseSuspects,
		})
	}
	sort.SliceStable(dmaList, func(i, j int) bool {
		return dmaList[i]["rbl"].(float64) > dmaList[j]["rbl"].(float64)
	})

	// S11/X03 水平衡瀑布图分量（单位：m³/d）
	waterfall := []gin.H{
		{"name": "供水总量", "kind": "total", "base": 0, "value": groupRes.SupplyM3d},
		{"name": "计费售水", "kind": "sub", "base": supR(groupRes.SupplyM3d-groupRes.SalesM3d, 1), "value": groupRes.SalesM3d},
		{"name": "免费注册用水", "kind": "sub", "base": supR(groupRes.SupplyM3d-groupRes.RegisteredM3d, 1), "value": groupRes.FreeAuthM3d},
		{"name": "表观漏失", "kind": "sub", "base": supR(groupRes.FreeUnmeteredM3d+groupRes.RealLossM3d, 1), "value": groupRes.ApparentLossM3d},
		{"name": "免费未计量", "kind": "sub", "base": groupRes.RealLossM3d, "value": groupRes.FreeUnmeteredM3d},
		{"name": "真实漏失(物理)", "kind": "remain", "base": 0, "value": groupRes.RealLossM3d},
	}

	// X45 五级分区二级 > 200 m³/h 统计
	var lv2Total, lv2Over200 int
	for _, t := range trees {
		if t.Level == 2 {
			lv2Total++
			if t.Over200Flag {
				lv2Over200++
			}
		}
	}

	statYear := time.Now().Year()
	if len(exts) > 0 && exts[0].StatYear > 0 {
		statYear = exts[0].StatYear
	}

	resp.OK(c, gin.H{
		"statYear": statYear,
		"summary":  groupRes,
		"correction": gin.H{
			"meter": groupCorr["meter"],
			"len":   groupCorr["len"],
			"press": groupCorr["press"],
			"frost": groupCorr["frost"],
			"total": groupRes.CorrTotalPct,
		},
		"mnfSummary": gin.H{
			"overCount":     mnfOverN,
			"totalDmas":     len(dmas),
			"noiseSuspects": noiseSuspectTot,
		},
		"waterfall": waterfall,
		"dmas":      dmaList,
		"zoneTree":  trees,
		"zoneStats": gin.H{"lv2Total": lv2Total, "lv2Over200": lv2Over200, "lv2Rule": "二级骨干分区平均供水宜小于 200 m³/h"},
		"caliber":   "CJJ 92-2016：RWL=(供水总量−注册用水)/供水总量，RBL=RWL−修正值（一级≤10%，二级≤12%）；产销差≠漏损率",
		"dataMeta":  supAuditDataMeta("supply_dma", "DMA 流量/压力/噪声监测当前读 ext 种子，第0批合入后切入"),
	})
}

// 6. GET /supply/t25/network：S06/X48 连贯三维供水管网 + 阀门 + 大口径监测点 + 压力分区合格率
func (h *H) supT25Network(c *gin.Context) {
	ctxScope := mw.Get(c)
	if ctxScope.Org.Path != "" && t27RequestOrgMismatch(c, ctxScope) {
		resp.Fail(c, http.StatusForbidden, "无权访问该组织")
		return
	}
	plantIDs := append([]uint(nil), ctxScope.PlantIDs...)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, http.StatusBadRequest, "plantId 参数错误")
			return
		}
		if !t27HasPlant(plantIDs, uint(id)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		plantIDs = []uint{uint(id)}
	}
	for _, key := range []string{"orgId", "regionId"} {
		if raw := strings.TrimSpace(c.Query(key)); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				resp.Fail(c, http.StatusBadRequest, key+" 参数错误")
				return
			}
			var org model.Org
			if ctxScope.Org.Path == "" || !h.DB.Migrator().HasTable(&model.Org{}) || h.DB.First(&org, uint(id)).Error != nil || !t27OrgPathWithin(org.Path, ctxScope.Org.Path) {
				resp.Fail(c, http.StatusForbidden, "无权访问该组织")
				return
			}
			var scoped []uint
			if len(plantIDs) > 0 && h.DB.Migrator().HasTable(&model.Plant{}) {
				if err := h.DB.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id IN ? AND orgs.path LIKE ?", plantIDs, t27OrgPathPrefix(org.Path)).Pluck("plants.id", &scoped).Error; err != nil {
					resp.Fail(c, http.StatusInternalServerError, "查询组织范围失败")
					return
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
		pipeOut = append(pipeOut, gin.H{
			"id": p.ID, "code": p.Code, "name": p.Name, "supPlantId": p.SupPlantID, "dmaId": p.DmaID,
			"pressZone": p.PressZone, "diameter": p.Diameter, "isTrunk": p.IsTrunk, "lengthM": p.LengthM,
			"material": p.Material, "fromNode": p.FromNode, "toNode": p.ToNode,
			"flowM3h": p.FlowM3h, "pressMPa": p.PressMPa, "velocityMs": p.VelocityMs,
			"pressOk": p.PressMPa >= supPressMin,
			"path":    supParsePath(p.PathJSON),
		})
	}
	for _, v := range valves {
		if a := zm[v.PressZone]; a != nil {
			a.valves++
		}
	}
	bmOk := 0
	for _, m := range bms {
		ok := m.PressMPa >= m.PressMinMPa
		if ok {
			bmOk++
		}
		if a := zm[m.PressZone]; a != nil {
			a.meters++
			if ok {
				a.okN++
			}
			a.pressSum += m.PressMPa
			a.flowSum += m.FlowM3h
		}
	}
	pressZones := []gin.H{}
	for _, z := range zOrder {
		a := zm[z]
		rate := 100.0
		avgP := 0.34
		if a.meters > 0 {
			rate = float64(a.okN) / float64(a.meters) * 100
			avgP = a.pressSum / float64(a.meters)
		}
		pressZones = append(pressZones, gin.H{
			"zone": z, "pipes": a.pipes, "valves": a.valves, "bigMeters": a.meters,
			"pressRate": supR(rate, 1), "avgPress": supR(avgP, 3), "flowSum": supR(a.flowSum, 0),
		})
	}
	pressRate := 100.0
	if len(bms) > 0 {
		pressRate = float64(bmOk) / float64(len(bms)) * 100
	}

	now := time.Now()
	qpOut := []gin.H{}
	for _, q := range qps {
		cl, turb, ph := supQpAt(q, now)
		qpOut = append(qpOut, gin.H{
			"id": q.ID, "code": q.Code, "name": q.Name, "kind": q.Kind,
			"cl": cl, "turb": turb, "ph": ph, "issues": supQpIssues(q.Kind, cl, turb, ph),
			"lng": q.Lng, "lat": q.Lat,
		})
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"pipeCount":  len(pipes),
			"pipeKm":     supR(lenKm, 1),
			"valveCount": len(valves),
			"bigMeters":  len(bms),
			"pressRate":  supR(pressRate, 1),
			"pressMin":   supPressMin,
		},
		"pipes":         pipeOut,
		"valves":        valves,
		"bigMeters":     bms,
		"qualityPoints": qpOut,
		"pressZones":    pressZones,
		"caliber":       fmt.Sprintf("服务压力合格下限 %.2f MPa（演示口径）；大口径流量压力点覆盖 DN500 及以上主干管", supPressMin),
		"dataMeta":      supAuditDataMeta("supply_network", "管网阀门拓扑与大口径压力流量点当前读 ext 种子，第0批切入"),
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
	sc := supPlantScope(c)
	var phs []SupPumphouse
	h.DB.Scopes(sc).Order("id").Find(&phs)
	var logs []SupTankCleanLog
	h.DB.Scopes(sc).Find(&logs)
	logMap := map[uint]SupTankCleanLog{}
	for _, l := range logs {
		logMap[l.PumphouseID] = l
	}

	now := time.Now()
	items := []gin.H{}
	var overdueN, dueSoonN, qualityOkN, kwhSum float64
	for _, p := range phs {
		outP, tank, cl := supPhAt(p, now)
		lg := logMap[p.ID]
		daysUsed, overdue := supCleanOverdue(p.LastClean, now)
		cycle := lg.CleanCycleDays
		if cycle <= 0 {
			cycle = 180
		}
		remainDays := cycle - daysUsed
		cleanState := "正常"
		if overdue || remainDays < 0 {
			cleanState = "已逾期"
			overdueN++
		} else if remainDays <= 30 {
			cleanState = "30天临期"
			dueSoonN++
		}
		qOk := p.Status != "offline" && cl >= supClTapMin && p.Turb <= supTurbMax
		if qOk {
			qualityOkN++
		}
		kwhPerM3 := lg.KwhPerM3
		if kwhPerM3 <= 0 {
			kwhPerM3 = 0.21
		}
		kwhSum += kwhPerM3
		items = append(items, gin.H{
			"id": p.ID, "code": p.Code, "name": p.Name, "mode": p.Mode, "status": p.Status,
			"households": p.Households, "tankPct": tank, "tankM3": lg.TankM3,
			"cl": cl, "turb": p.Turb, "outP": outP, "qualityOk": qOk,
			"lastClean": p.LastClean, "nextDueDate": lg.NextDueDate,
			"cleanDays": daysUsed, "remainDays": remainDays, "cleanState": cleanState,
			"cleanResult": lg.CleanResult,
			"pumpsTotal":  lg.PumpsTotal, "pumpsRunning": lg.PumpsRunning, "pumpsFault": lg.PumpsFault,
			"kwhPerM3": kwhPerM3, "lng": p.Lng, "lat": p.Lat,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i]["remainDays"].(int) < items[j]["remainDays"].(int)
	})

	qRate := 100.0
	avgKwh := 0.0
	if len(phs) > 0 {
		qRate = qualityOkN / float64(len(phs)) * 100
		avgKwh = kwhSum / float64(len(phs))
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"total":          len(phs),
			"overdueCount":   int(overdueN),
			"dueSoonCount":   int(dueSoonN),
			"tankQualityPct": supR(qRate, 1),
			"avgKwhPerM3":    supR(avgKwh, 3),
		},
		"tanks":    items,
		"caliber":  "清洗周期按 180 天计，剩余 ≤30 天标临期、<0 天标逾期；水箱水质按余氯≥0.05 mg/L、浊度≤1.0 NTU 判定",
		"dataMeta": supAuditDataMeta("supply_secondary", "水箱余氯/浊度/液位及清洗台账当前读 ext 种子，第0批合入后切入"),
	})
}

// 9. GET /supply/t25/quality/closure：S08 末梢不合格闭环 + S03/X44 出厂水全项汇总
func (h *H) supT25QualityClosure(c *gin.Context) {
	sc := supPlantScope(c)
	var qps []SupQualityPoint
	h.DB.Scopes(sc).Order("id").Find(&qps)
	var cls []SupQualityClosure
	h.DB.Scopes(sc).Order("detected_at desc").Find(&cls)
	var plants []SupPlant
	h.DB.Scopes(sc).Order("id").Find(&plants)
	var labs []SupPlantLabItem
	h.DB.Scopes(sc).Order("sup_plant_id, id").Find(&labs)

	now := time.Now()
	var tapTotal, tapOk int
	for _, q := range qps {
		if q.Kind == "tap" {
			tapTotal++
			cl, _, _ := supQpAt(q, now)
			if cl >= supClTapMin {
				tapOk++
			}
		}
	}
	tapClRate := 100.0
	if tapTotal > 0 {
		tapClRate = float64(tapOk) / float64(tapTotal) * 100
	}

	var openN, closedN int
	var sumHours float64
	for _, x := range cls {
		if x.Status == "closed" {
			closedN++
			sumHours += x.CloseHours
		} else {
			openN++
		}
	}
	avgCloseH := 0.0
	if closedN > 0 {
		avgCloseH = sumHours / float64(closedN)
	}

	plantName := map[uint]string{}
	for _, p := range plants {
		plantName[p.ID] = p.Name
	}
	labSummary := []gin.H{}
	labPass := 0
	for _, it := range labs {
		if it.Pass {
			labPass++
		}
		labSummary = append(labSummary, gin.H{
			"id": it.ID, "plantId": it.SupPlantID, "plantName": plantName[it.SupPlantID],
			"itemCode": it.ItemCode, "itemName": it.ItemName, "category": it.Category,
			"sourceType": it.SourceType, "value": it.Value, "unit": it.Unit,
			"limitText": it.LimitText, "pass": it.Pass, "standardRef": it.StandardRef,
		})
	}
	labPassRate := 100.0
	if len(labs) > 0 {
		labPassRate = float64(labPass) / float64(len(labs)) * 100
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"tapPoints":    tapTotal,
			"tapClRate":    supR(tapClRate, 1),
			"openClosures": openN,
			"closedCount":  closedN,
			"avgCloseHour": supR(avgCloseH, 1),
			"labPassRate":  supR(labPassRate, 1),
			"labFailCount": len(labs) - labPass,
		},
		"closures": cls,
		"labItems": labSummary,
		"caliber":  "S08 末梢游离氯 ≥0.05 mg/L（GB 5749-2022 表4），复测闭环时长=发现至复测合格耗时；出厂全项按 GB 5749-2022 表1/表4 判定",
		"dataMeta": supAuditDataMeta("supply_quality", "出厂化验与末梢闭环当前读 ext 种子，第0批合入后在线指标切换"),
	})
}

// 10. GET /supply/t25/dispatch/enhanced：S09 需水误差与方案对比 + S10 应急与备用水源 + X49 原水四类调度
func (h *H) supT25DispatchEnhanced(c *gin.Context) {
	sc := supPlantScope(c)
	var plants []SupPlant
	h.DB.Scopes(sc).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(sc).Find(&dmas)
	var evals []SupForecastEval
	h.DB.Scopes(sc).Order("stat_date desc, sup_plant_id asc").Find(&evals)
	var emPlans []SupEmergencyPlan
	h.DB.Scopes(sc).Order("id").Find(&emPlans)
	var sources []SupSource
	h.DB.Scopes(sc).Order("id").Find(&sources)
	var perms []SupSourcePermit
	h.DB.Scopes(sc).Find(&perms)

	byPlant := map[uint][]SupDma{}
	for _, d := range dmas {
		byPlant[d.SupPlant] = append(byPlant[d.SupPlant], d)
	}
	now := time.Now().Truncate(time.Hour)
	var basePeakP, baseKwh, baseSupplyM3 float64
	basePeakP = 999.0
	for _, p := range plants {
		for i := 1; i <= 24; i++ {
			t := now.Add(time.Duration(i) * time.Hour)
			var flow float64
			for _, d := range byPlant[p.ID] {
				flow += supDmaFlow(d, t)
				if pr := supDmaPress(d, t); pr < basePeakP {
					basePeakP = pr
				}
			}
			baseSupplyM3 += flow
			baseKwh += flow * 0.295
		}
	}
	if basePeakP == 999.0 {
		basePeakP = 0.28
	}

	var firstPlantID uint
	var firstPlantName string
	if len(plants) > 0 {
		firstPlantID = plants[0].ID
		firstPlantName = plants[0].Name
	}

	plans := []gin.H{
		{
			"key": "baseline", "name": "方案A · 现状恒压不调度", "tag": "对照基准",
			"peakMinPress": supR(basePeakP, 3), "totalKwh": supR(baseKwh, 0),
			"kwhPerM3": supR(baseKwh/math.Max(1, baseSupplyM3), 3), "savePct": 0.0,
			"summary": "按当前固定设定运行，早高峰局部末梢压降偏大",
		},
		{
			"key": "peak_boost", "name": "方案B · 高峰保压优先", "tag": "推荐保供",
			"peakMinPress": supR(math.Max(supPressMin+0.015, basePeakP+0.025), 3),
			"totalKwh":     supR(baseKwh*1.018, 0),
			"kwhPerM3":     supR(baseKwh*1.018/math.Max(1, baseSupplyM3), 3), "savePct": -1.8,
			"summary":     "早晚高峰出厂设定 +0.02 MPa，保障最不利点压力 ≥0.295 MPa",
			"draftTarget": gin.H{"type": "plant", "id": firstPlantID, "name": firstPlantName, "command": "早晚高峰出厂压力设定临时提升 +0.02 MPa，清水池高峰前蓄水 ≥88%"},
		},
		{
			"key": "valley_eco", "name": "方案C · 峰谷错峰节能", "tag": "经济降耗",
			"peakMinPress": supR(math.Max(supPressMin, basePeakP+0.012), 3),
			"totalKwh":     supR(baseKwh*0.924, 0),
			"kwhPerM3":     supR(baseKwh*0.924/math.Max(1, baseSupplyM3), 3), "savePct": 7.6,
			"summary":     "00:00–05:00 低谷减泵 1 台并利用清水池调蓄，高峰前预蓄水",
			"draftTarget": gin.H{"type": "plant", "id": firstPlantID, "name": firstPlantName, "command": "00:00–05:00 减开 1 台送水泵利用低谷电价调蓄，06:00 前恢复加压"},
		},
	}

	var sumMape, sumMae float64
	for _, ev := range evals {
		sumMape += ev.MapePct
		sumMae += ev.MaeM3h
	}
	avgMape, avgMae := 0.0, 0.0
	if len(evals) > 0 {
		avgMape = sumMape / float64(len(evals))
		avgMae = sumMae / float64(len(evals))
	}

	var backupAvail float64
	for _, em := range emPlans {
		backupAvail += em.AvailWanM3
	}

	permBySrc := map[uint]SupSourcePermit{}
	for _, pm := range perms {
		permBySrc[pm.SourceID] = pm
	}
	rawSources := []gin.H{}
	for _, s := range sources {
		pm := permBySrc[s.ID]
		rawSources = append(rawSources, gin.H{
			"id": s.ID, "name": s.Name, "kind": s.Kind, "capacity": s.Capacity,
			"switchStatus": pm.SwitchStatus, "quotaWanM3": pm.AnnualQuotaWanM3,
			"remainWanM3": supR(math.Max(0, pm.AnnualQuotaWanM3-pm.YtdIntakeWanM3), 1),
			"lng":         s.Lng, "lat": s.Lat,
		})
	}

	rawModes := []gin.H{
		{"key": "command", "name": "调度指挥", "desc": "全域供需监测、AI 调度建议与指令草稿下发"},
		{"key": "daily", "name": "日常调度", "desc": "单厂需水预测误差校核、清水池调蓄与峰谷方案比选"},
		{"key": "simulate", "name": "模拟调度", "desc": "只读水力/电耗模拟沙盘，预演压力调整与原水备源配比"},
		{"key": "emergency", "name": "紧急调度", "desc": "原水污染/断管事故下的备用水源切换与应急加压部署"},
	}

	resp.OK(c, gin.H{
		"forecastEval": gin.H{
			"avgMapePct": supR(avgMape, 2),
			"avgMaeM3h":  supR(avgMae, 1),
			"records":    evals,
		},
		"plans": plans,
		"emergency": gin.H{
			"totalAvailWanM3": supR(backupAvail, 0),
			"planCount":       len(emPlans),
			"plans":           emPlans,
			"sources":         rawSources,
			"plants":          plants,
		},
		"rawModes": rawModes,
		"caliber":  "S09 需水误差 MAPE=|(预测−实际)/实际|×100%；X49 仅做只读方案对比与草稿生成，不直接写 PLC",
		"dataMeta": supAuditDataMeta("supply_dispatch", "调度模拟基于现有 DMA/水厂模型，第0批接入后自动切实时测点"),
	})
}

// 11. POST /supply/t25/dispatch/simulate：S09/X49 只读调度方案模拟（不写库）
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

	sc := supPlantScope(c)
	var plants []SupPlant
	h.DB.Scopes(sc).Order("id").Find(&plants)
	var dmas []SupDma
	h.DB.Scopes(sc).Find(&dmas)

	byPlant := map[uint][]SupDma{}
	for _, d := range dmas {
		byPlant[d.SupPlant] = append(byPlant[d.SupPlant], d)
	}
	now := time.Now().Truncate(time.Hour)
	series := make([]gin.H, 0, 24)
	var baseKwh, simKwh, totFlow float64
	baseMinP, simMinP := 9.9, 9.9
	minTank := 100.0

	for i := 1; i <= 24; i++ {
		t := now.Add(time.Duration(i) * time.Hour)
		hr := t.Hour()
		var hFlow, bMinP, sMinP, avgTank float64
		bMinP, sMinP = 9.9, 9.9
		for _, p := range plants {
			_, _, _, _, tk := supPlantNow(p, t)
			avgTank += tk
			for _, d := range byPlant[p.ID] {
				f := supDmaFlow(d, t)
				hFlow += f
				bp := supDmaPress(d, t)
				if bp < bMinP {
					bMinP = bp
				}
				sp := bp + in.PressDeltaMPa*0.85
				if in.ValleyCutPump && hr >= 0 && hr <= 5 {
					sp -= 0.015
				}
				if sp < sMinP {
					sMinP = sp
				}
			}
		}
		if len(plants) > 0 {
			avgTank /= float64(len(plants))
		} else {
			avgTank = 72
		}
		if in.ValleyCutPump && hr >= 0 && hr <= 5 {
			avgTank = math.Max(38, avgTank-6)
		}
		if avgTank < minTank {
			minTank = avgTank
		}
		if bMinP == 9.9 {
			bMinP, sMinP = 0.30, 0.30+in.PressDeltaMPa*0.85
		}
		if bMinP < baseMinP {
			baseMinP = bMinP
		}
		if sMinP < simMinP {
			simMinP = sMinP
		}
		bk := hFlow * 0.295
		factor := 1.0 + in.PressDeltaMPa*1.8
		if in.ValleyCutPump && hr >= 0 && hr <= 5 {
			factor *= 0.84
		}
		if in.UseBackupSource {
			factor *= (1.0 + in.BackupRatioPct/100*0.04)
		}
		sk := bk * factor
		baseKwh += bk
		simKwh += sk
		totFlow += hFlow
		series = append(series, gin.H{
			"ts": t.UnixMilli(), "flow": supR(hFlow, 0),
			"basePress": supR(bMinP, 3), "simPress": supR(sMinP, 3),
			"baseKwh": supR(bk, 0), "simKwh": supR(sk, 0),
		})
	}
	savePct := 0.0
	if baseKwh > 0 {
		savePct = (baseKwh - simKwh) / baseKwh * 100
	}
	safePress := simMinP >= supPressMin
	safeTank := minTank >= 35.0
	cmdDesc := fmt.Sprintf("出厂压力 %+0.2f MPa", in.PressDeltaMPa)
	if in.ValleyCutPump {
		cmdDesc += "；00:00–05:00 低谷减开 1 台泵"
	}
	if in.UseBackupSource {
		cmdDesc += fmt.Sprintf("；启用备用水源配比 %.0f%%", in.BackupRatioPct)
	}

	resp.OK(c, gin.H{
		"readOnly":     true,
		"persisted":    false,
		"baseKwh":      supR(baseKwh, 0),
		"simKwh":       supR(simKwh, 0),
		"savePct":      supR(savePct, 2),
		"baseMinPress": supR(baseMinP, 3),
		"simMinPress":  supR(simMinP, 3),
		"minTankPct":   supR(minTank, 1),
		"totalFlowM3":  supR(totFlow, 0),
		"safeCheck":    safePress && safeTank,
		"safeDetail":   fmt.Sprintf("最不利压力 %.3f MPa（下限 %.2f），清水池最低 %.1f%%（下限 35%%）", simMinP, supPressMin, minTank),
		"suggestedCmd": cmdDesc,
		"series":       series,
	})
}

// 12. GET /supply/t25/rural-supply：X46 农村供水（单村、联村水站）
func (h *H) supT25RuralSupply(c *gin.Context) {
	sc := supPlantScope(c)
	var stations []SupRuralStation
	h.DB.Scopes(sc).Order("id").Find(&stations)
	kindFilter := c.Query("kind")
	townFilter := c.Query("town")

	now := time.Now()
	var singleN, multiN, onlineN, qualityKnownN, qualityOKN int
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
		if st.Online {
			onlineN++
		}
		hhTot += st.Households
		capTot += st.DesignM3d
		townMap[st.Town]++

		readings := supT25RuralReadings(st, now)
		pr, fl, cl, tb := readings["pressMPa"], readings["flowM3h"], readings["cl"], readings["turb"]
		qualityEvaluable := pr.Quality == "good" && cl.Quality == "good" && tb.Quality == "good"
		if qualityEvaluable {
			qualityKnownN++
			press, _ := pr.Value.(float64)
			chlorine, _ := cl.Value.(float64)
			turbidity, _ := tb.Value.(float64)
			if chlorine >= supClTapMin && turbidity <= supTurbMax && press >= 0.18 {
				qualityOKN++
			}
		}
		if st.Status == "warn" || st.Status == "fault" || st.Status == "offline" || pr.Quality != "good" || fl.Quality != "good" || cl.Quality != "good" || tb.Quality != "good" {
			issueStations[st.ID] = true
		}
		if (kindFilter != "" && st.Kind != kindFilter) || (townFilter != "" && st.Town != townFilter) {
			continue
		}
		disinfection := supT25RuralDisinfection(st, readings, now)
		leakZone := supT25RuralLeakZone(st, now)
		offline := supT25RuralOffline(st, now)
		out = append(out, gin.H{
			"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "kind": st.Kind,
			"sourceType": st.SourceType, "designM3d": st.DesignM3d, "villages": st.Villages,
			"plantId": st.PlantID, "households": st.Households, "status": st.Status, "online": st.Online,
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
	onRate := 100.0
	var qRateValue any = nil
	if len(stations) > 0 {
		onRate = float64(onlineN) / float64(len(stations)) * 100
	}
	if qualityKnownN > 0 {
		qRate = float64(qualityOKN) / float64(qualityKnownN) * 100
		qRateValue = supR(qRate, 1)
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"total":        len(stations),
			"singleCount":  singleN,
			"multiCount":   multiN,
			"onlineRate":   supR(onRate, 1),
			"qualityRate":  qRateValue,
			"qualityKnown": qualityKnownN,
			"issueCount":   len(issueStations),
			"households":   hhTot,
			"capacityM3d":  supR(capTot, 0),
		},
		"towns":    towns,
		"stations": out,
		"caliber":  "X46 农村供水按单村水站/联村水站分类监测；达标率仅按压力、余氯、浊度均为 good 的站点计算",
		"dataMeta": gin.H{"source": "ext_seed", "demo": true, "note": "演示数据；采集时间、质量状态逐读数返回，真实农村物联网点位待接入"},
	})
}

// 13. GET /supply/t25/rural-supply/:id/series：农村供水单站 24h 曲线
func (h *H) supT25RuralSupplySeries(c *gin.Context) {
	var st SupRuralStation
	if h.DB.Scopes(supPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&st); st.ID == 0 {
		resp.Fail(c, 404, "农村供水站不存在或无权访问")
		return
	}
	end := time.Now().Truncate(time.Hour)
	rows := make([]gin.H, 0, 24)
	for i := 23; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		readings := supT25RuralReadings(st, t)
		rows = append(rows, gin.H{
			"ts": t.UnixMilli(), "readings": readings,
		})
	}
	resp.OK(c, gin.H{
		"station":  gin.H{"id": st.ID, "code": st.Code, "name": st.Name, "plantId": st.PlantID, "town": st.Town, "kind": st.Kind},
		"series":   rows,
		"dataMeta": gin.H{"source": "ext_seed", "demo": true, "note": "演示序列；每个指标点包含来源、质量与采集时间，缺测点为空值"},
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
