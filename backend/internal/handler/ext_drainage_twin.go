package handler

// ext_drainage_twin.go 排水孪生三维态势与排水户态势卡接口（T25 第 2b 批）：
// 覆盖 /drainage/twin(三维充满度/泵站3D/溢流点/在线率) 与排水户态势(H01 许可到期、
// H02 在线超排、H03+X37 三类并存偷排规则：水质突变/电导突变/水量异常)，以及按许可状态着色的排水户地理接口。

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drTwinMigrate(h)
		g := a.Group("/drainage")
		g.GET("/twin/situation", h.drTwinSituation)
		g.GET("/households/situation", h.drHouseholdSituation)
		g.GET("/households/geo", h.drHouseholdsGeo)
	})
}

// ---------- 新表定义（H02 在线超排 / H03+X37 偷排研判）----------

// DrHouseholdTelemetry 重点排水户纳管出口监测与偷排三类规则研判（H02/H03/X37）
type DrHouseholdTelemetry struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	PlantID        uint      `gorm:"index" json:"plantId"`
	HouseholdID    uint      `gorm:"uniqueIndex" json:"householdId"`
	ZoneID         uint      `gorm:"index" json:"zoneId"`
	COD            float64   `json:"cod"`
	CODLimit       float64   `json:"codLimit"`
	CODNightRatio  float64   `json:"codNightRatio"`
	CODOverHours   int       `json:"codOverHours"`
	NH3            float64   `json:"nh3"`
	NH3Limit       float64   `json:"nh3Limit"`
	NH3OverHours   int       `json:"nh3OverHours"`
	Conductivity   float64   `json:"conductivity"`
	CondBase       float64   `json:"condBase"`
	CondSpikePct   float64   `json:"condSpikePct"`
	Flow           float64   `json:"flow"`     // 当前瞬时排水 m³/h
	FlowBase       float64   `json:"flowBase"` // 核定基线 m³/h
	NightFlowRatio float64   `json:"nightFlowRatio"`
	FlowAnomalyPct float64   `json:"flowAnomalyPct"`
	RulesHit       string    `gorm:"size:96" json:"rulesHit"` // 逗号分隔: quality_spike,cond_spike,flow_anomaly
	Score          float64   `json:"score"`
	Evidence       string    `gorm:"size:255" json:"evidence"`
	SampledAt      time.Time `json:"sampledAt"`
}

func (DrHouseholdTelemetry) TableName() string { return "dr_household_telemetry" }

// ---------- 纯函数：X37 三类偷排规则并存判定 ----------

type drIllegalEvalIn struct {
	COD, CODLimit, CODNightRatio   float64
	NH3, NH3Limit                  float64
	Conductivity, CondBase         float64
	CondSpikePct                   float64
	Flow, FlowBase, NightFlowRatio float64
	FlowAnomalyPct                 float64
	Industry, Permit               string
}

var drRuleLabelMap = map[string]string{
	"quality_spike": "水质突变",
	"cond_spike":    "电导突变",
	"flow_anomaly":  "水量异常",
}

// drEvalIllegalRules X37 偷排三类规则并存评估（不单看夜间 COD）：
// 1) quality_spike：夜间/日间 COD ≥ 1.35 或 COD > 限值×1.25 或 氨氮 > 限值×1.25
// 2) cond_spike：电导率突增 ≥ 50% 或 实测/基线 ≥ 1.60
// 3) flow_anomaly：夜间 0–5 时水量占比 ≥ 35% 或 瞬时流量偏离核定基线 ≥ 45%
func drEvalIllegalRules(in drIllegalEvalIn) (rules []string, score float64, evidence string) {
	evParts := []string{}
	baseScore := drIndW[in.Industry]
	if in.Permit == "过期" || in.Permit == "未办" {
		baseScore += 14
	}
	if in.CODNightRatio >= 1.35 || (in.CODLimit > 0 && in.COD > in.CODLimit*1.25) || (in.NH3Limit > 0 && in.NH3 > in.NH3Limit*1.25) {
		rules = append(rules, "quality_spike")
		baseScore += 28
		evParts = append(evParts, fmt.Sprintf("COD %.0f(限%.0f)/夜日比%.2f", in.COD, in.CODLimit, in.CODNightRatio))
	}
	condRatio := 0.0
	if in.CondBase > 0 {
		condRatio = in.Conductivity / in.CondBase
	}
	if in.CondSpikePct >= 50 || condRatio >= 1.60 {
		rules = append(rules, "cond_spike")
		baseScore += 26
		evParts = append(evParts, fmt.Sprintf("电导 %.0fμS/cm(+%.0f%%)", in.Conductivity, math.Max(in.CondSpikePct, (condRatio-1)*100)))
	}
	flowDiff := 0.0
	if in.FlowBase > 0 {
		flowDiff = math.Abs(in.Flow-in.FlowBase) / in.FlowBase * 100
	}
	if in.NightFlowRatio >= 35 || in.FlowAnomalyPct >= 45 || flowDiff >= 45 {
		rules = append(rules, "flow_anomaly")
		baseScore += 24
		evParts = append(evParts, fmt.Sprintf("夜间流量占比 %.0f%% / 偏离 %.0f%%", in.NightFlowRatio, math.Max(in.FlowAnomalyPct, flowDiff)))
	}
	if len(rules) > 1 {
		baseScore += float64(len(rules)-1) * 10
	}
	score = drRound2(math.Min(99, baseScore))
	evidence = strings.Join(evParts, "；")
	return rules, score, evidence
}

// ---------- 迁移与幂等种子 ----------

func drTwinMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrHouseholdTelemetry{}); err != nil {
		log.Printf("[drainage-twin] automigrate: %v", err)
		return
	}
	if h.DemoSeedEnabled() {
		drSeedHouseholdTelemetryIfEmpty(h)
	}
}

func drSeedHouseholdTelemetryIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrHouseholdTelemetry{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	// 读取已挂在线监测点的排水户，优先把真实读数也汇总进来
	var hPts []model.MonitorPoint
	h.DB.Where("target = ?", "household").Find(&hPts)
	ptByHH := map[uint]model.MonitorPoint{}
	for _, p := range hPts {
		if _, ok := ptByHH[p.TargetID]; !ok {
			ptByHH[p.TargetID] = p
		}
	}

	now := time.Now().Truncate(time.Minute)
	var rows []DrHouseholdTelemetry
	for _, pl := range plants {
		var hhs []model.Household
		h.DB.Where("plant_id = ?", pl.ID).Order("case when level='重点' then 0 else 1 end, case when risk='高' then 0 else 1 end, daily_flow desc, id").
			Limit(50).Find(&hhs)
		for i, hh := range hhs {
			codLim := 500.0
			nh3Lim := 45.0
			if hh.Industry == "工业" || hh.Industry == "医疗" {
				codLim = 300.0
				nh3Lim = 35.0
			}
			cod := drRound2(codLim * (0.45 + drHash01(uint64(hh.ID)*3)*0.45))
			codNightRatio := drRound2(0.85 + drHash01(uint64(hh.ID)*5)*0.4)
			codOverH := 0
			if mp, ok := ptByHH[hh.ID]; ok {
				if mp.Limit > 0 {
					codLim = mp.Limit
				}
				if mp.Last > 0 {
					cod = drRound2(mp.Last)
				}
			}
			nh3 := drRound2(nh3Lim * (0.4 + drHash01(uint64(hh.ID)*7)*0.48))
			nh3OverH := 0
			condBase := 820.0
			if hh.Industry == "工业" {
				condBase = 1350.0
			}
			condSpike := drRound2(drHash01(uint64(hh.ID)*11) * 30)
			cond := drRound2(condBase * (1 + condSpike/100))
			flowBase := math.Max(1.0, hh.DailyFlow/24.0)
			nightFlowRatio := drRound2(10 + drHash01(uint64(hh.ID)*13)*18)
			flowAnomaly := drRound2(drHash01(uint64(hh.ID)*17) * 25)
			flow := drRound2(flowBase * (1 + flowAnomaly/100))

			// 确定性注入三类偷排及超排案例（保证每厂覆盖单类与复合规则）
			switch i % 10 {
			case 0: // 复合：水质突变 + 电导突变
				cod = drRound2(codLim * 1.48)
				codNightRatio = 1.82
				codOverH = 6 + i%5
				condSpike = 128
				cond = drRound2(condBase * 2.28)
			case 1: // 纯电导突变（COD 正常，只有 X37 能捕获）
				condSpike = 95
				cond = drRound2(condBase * 1.95)
			case 2: // 纯水量异常（夜间偷排稀释水，COD 正常）
				nightFlowRatio = 48
				flowAnomaly = 72
				flow = drRound2(flowBase * 1.72)
			case 3: // 水质+水量复合异常
				cod = drRound2(codLim * 1.32)
				nh3 = drRound2(nh3Lim * 1.38)
				codNightRatio = 1.56
				codOverH = 4
				nh3OverH = 5
				nightFlowRatio = 41
				flowAnomaly = 58
				flow = drRound2(flowBase * 1.58)
			case 4: // 轻度超排（H02）
				cod = drRound2(codLim * 1.12)
				codOverH = 3
				nh3 = drRound2(nh3Lim * 1.08)
				nh3OverH = 2
			}
			if cod > codLim && codOverH == 0 {
				codOverH = 2 + i%4
			}
			if nh3 > nh3Lim && nh3OverH == 0 {
				nh3OverH = 1 + i%3
			}

			rules, score, ev := drEvalIllegalRules(drIllegalEvalIn{
				COD: cod, CODLimit: codLim, CODNightRatio: codNightRatio,
				NH3: nh3, NH3Limit: nh3Lim,
				Conductivity: cond, CondBase: condBase, CondSpikePct: condSpike,
				Flow: flow, FlowBase: flowBase, NightFlowRatio: nightFlowRatio, FlowAnomalyPct: flowAnomaly,
				Industry: hh.Industry, Permit: hh.Permit,
			})
			rows = append(rows, DrHouseholdTelemetry{
				PlantID: pl.ID, HouseholdID: hh.ID, ZoneID: hh.ZoneID,
				COD: cod, CODLimit: codLim, CODNightRatio: codNightRatio, CODOverHours: codOverH,
				NH3: nh3, NH3Limit: nh3Lim, NH3OverHours: nh3OverH,
				Conductivity: cond, CondBase: condBase, CondSpikePct: condSpike,
				Flow: flow, FlowBase: drRound2(flowBase), NightFlowRatio: nightFlowRatio, FlowAnomalyPct: flowAnomaly,
				RulesHit: strings.Join(rules, ","), Score: score, Evidence: ev, SampledAt: now,
			})
		}
	}
	if len(rows) > 0 {
		h.DB.CreateInBatches(&rows, 200)
	}
}

// ---------- 接口 1：GET /drainage/twin/situation（/drainage/twin 三维态势：充满度 / 泵站3D / 溢流 / 在线率）----------

func (h *H) drTwinSituation(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"fullness": gin.H{"avg": nil, "zones": []gin.H{}, "source": "missing", "isDemo": false, "asOf": nil}, "overflows": gin.H{}, "pumps3d": []gin.H{}, "onlineRate": t29dr1Meta(time.Time{})})
		return
	}
	now := time.Now()
	names := h.plantNames(ids)
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	fullness := h.t29dr1Fullness(ids, zones, now)
	var points []model.MonitorPoint
	h.DB.Where("plant_id IN ?", ids).Find(&points)
	latest := h.t29dr1Latest(points, now)
	stationPoints := map[uint]t29dr1Sample{}
	byKind := map[string]gin.H{}
	excludedPlaceholder := 0
	realTotal := 0
	realOnline := 0
	var asOf time.Time
	for _, p := range points {
		if p.Kind == "iot" {
			excludedPlaceholder++
			continue
		}
		realTotal++
		group := byKind[p.Kind]
		if group == nil {
			group = gin.H{"k": p.Kind, "n": 0, "v": 0, "source": "missing", "isDemo": false, "asOf": nil}
			byKind[p.Kind] = group
		}
		group["n"] = group["n"].(int) + 1
		sample, ok := latest[p.ID]
		if !ok {
			continue
		}
		realOnline++
		group["v"] = group["v"].(int) + 1
		group["source"], group["asOf"] = "measured", sample.TS
		if asOf.IsZero() || sample.TS.Before(asOf) {
			asOf = sample.TS
		}
		if p.Target == "pump" && p.Kind == "level" {
			if v, valid := t29dr1LevelM(p, sample); valid {
				old, exists := stationPoints[p.TargetID]
				if !exists || sample.TS.After(old.TS) {
					value := v
					sample.Value = &value
					stationPoints[p.TargetID] = sample
				}
			}
		}
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	curves := h.drStorageCurvesMap(ids)
	pumps := []gin.H{}
	for _, station := range stations {
		row := t29dr1Meta(time.Time{})
		row["id"], row["code"], row["name"], row["kind"], row["status"] = station.ID, station.Code, station.Name, station.Kind, station.Status
		row["plantId"], row["plant"], row["lng"], row["lat"], row["capacity"], row["pumpCount"] = station.PlantID, names[station.PlantID], station.Lng, station.Lat, station.Capacity, station.PumpCount
		row["level"], row["alert"], row["fillRate"], row["height"], row["runningPumps"] = nil, nil, nil, nil, nil
		if sample, ok := stationPoints[station.ID]; ok && sample.PlantID == station.PlantID {
			lv := *sample.Value
			row["level"], row["source"], row["asOf"] = drRound2(lv), "measured", sample.TS
			row["height"] = drRound2(18 + lv*26)
			if station.Kind == "storage" && station.Capacity > 0 && len(curves[station.ID]) > 0 {
				fill := drRound2(drCurveVolume(curves[station.ID], lv, station.Capacity) / station.Capacity * 100)
				row["fillRate"], row["height"] = fill, drRound2(25+fill*1.2)
				row["fillRateMeta"] = gin.H{"source": "estimated", "isDemo": true, "asOf": sample.TS}
			}
		}
		pumps = append(pumps, row)
	}
	// 旧溢流事件表没有逐行来源，保持可浏览的演示记录，事实计数为空。
	var outs []model.Outfall
	h.DB.Where("plant_id IN ? AND (kind = 'cso' OR dry_flow = ?)", ids, true).Order("id").Find(&outs)
	var events []DrOverflowEvent
	if h.DB.Migrator().HasTable(&DrOverflowEvent{}) {
		h.DB.Where("plant_id IN ? AND active = ?", ids, true).Find(&events)
	}
	eventOf := map[uint]DrOverflowEvent{}
	for _, ev := range events {
		eventOf[ev.OutfallID] = ev
	}
	overflowItems := []gin.H{}
	for _, o := range outs {
		ev, ok := eventOf[o.ID]
		overflowItems = append(overflowItems, gin.H{"id": o.ID, "code": o.Code, "kind": o.Kind, "river": o.River, "lng": o.Lng, "lat": o.Lat, "dryFlow": o.DryFlow, "status": o.Status, "active": ok, "volumeM3": ev.VolumeM3, "durationMin": ev.DurationMin, "source": "seed", "isDemo": true, "asOf": nil})
	}
	online := t29dr1Meta(time.Time{})
	online["total"], online["online"], online["rate"], online["byKind"] = realTotal, nil, nil, []gin.H{}
	online["excludedPlaceholder"] = excludedPlaceholder
	kinds := []string{}
	for kind := range byKind {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	groups := []gin.H{}
	for _, kind := range kinds {
		groups = append(groups, byKind[kind])
	}
	online["byKind"] = groups
	online["note"] = "有效 MQTT 最新值点位数/真实排水监测点位数（已排除 kind='iot' 未纳管占位点），缺测与演示均不算在线；不使用台账 online 位"
	if realTotal > 0 && realOnline > 0 {
		online["online"], online["rate"], online["source"], online["asOf"] = realOnline, drRound2(float64(realOnline)/float64(realTotal)*100), "measured", asOf
	}
	resp.OK(c, gin.H{"caliber": "充满度和泵站液位只读有效 MQTT 最新值；溢流旧表为演示记录；调蓄库容曲线为演示估算", "dataSource": "iot_point_latest + 设施登记；dr_overflow_events(seed)", "source": online["source"], "isDemo": false, "asOf": online["asOf"], "fullness": fullness, "pumps3d": pumps, "onlineRate": online, "overflows": gin.H{"total": len(overflowItems), "activeCount": nil, "riskCount": nil, "items": overflowItems, "source": "seed", "isDemo": true, "asOf": nil, "assessment": gin.H{"source": "missing", "isDemo": false, "asOf": nil, "activeCount": nil, "riskCount": nil}}})
}

// ---------- 接口 2：GET /drainage/households/situation（H01 许可到期 / H02 在线超排 / H03+X37 偷排三类规则）----------

func (h *H) drHouseholdSituation(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		over, hot := t29dr1Meta(time.Time{}), t29dr1Meta(time.Time{})
		over["overCount"], over["totalOverHours"], over["items"] = nil, nil, []gin.H{}
		hot["total"], hot["items"], hot["byRule"] = nil, []gin.H{}, gin.H{"quality_spike": nil, "cond_spike": nil, "flow_anomaly": nil}
		resp.OK(c, gin.H{"permit": gin.H{}, "overDischarge": over, "illegalHotspots": hot, "observations": []gin.H{}, "source": "missing", "isDemo": false, "asOf": nil})
		return
	}
	ruleFilt := strings.TrimSpace(c.Query("rule"))
	now := time.Now()
	in30 := now.AddDate(0, 0, 30)

	// 1) H01 许可到期统计与 30 日临期/过期重点户清单
	var pCounts []drKV
	h.DB.Model(&model.Household{}).Select("permit as k, count(*) as n").Where("plant_id IN ?", ids).Group("permit").Scan(&pCounts)
	pMap := map[string]int64{}
	var hhTotal int64
	for _, x := range pCounts {
		pMap[x.K] = x.N
		hhTotal += x.N
	}
	var dueHH []model.Household
	h.DB.Where("plant_id IN ? AND (permit IN ? OR (permit_to IS NOT NULL AND permit_to <= ?))",
		ids, []string{"临期", "过期", "未办"}, in30).
		Order("case when permit='过期' then 0 when permit='未办' then 1 when permit='临期' then 2 else 3 end, daily_flow desc").
		Limit(30).Find(&dueHH)
	var due30Cnt int64
	h.DB.Model(&model.Household{}).
		Where("plant_id IN ? AND permit = ? AND permit_to IS NOT NULL AND permit_to <= ?", ids, "临期", in30).
		Count(&due30Cnt)

	dueList := make([]gin.H, 0, len(dueHH))
	for _, hh := range dueHH {
		daysLeft := 0
		if hh.PermitTo != nil {
			daysLeft = int(hh.PermitTo.Sub(now).Hours() / 24)
		}
		dueList = append(dueList, gin.H{
			"id": hh.ID, "code": hh.Code, "name": hh.Name, "industry": hh.Industry, "level": hh.Level,
			"permit": hh.Permit, "permitTo": hh.PermitTo, "daysLeft": daysLeft, "dailyFlow": hh.DailyFlow,
			"lng": hh.Lng, "lat": hh.Lat,
		})
	}

	// 2) 不依赖演示遥测表：有登记户即可显示未监测及逐因子缺测。
	var households []model.Household
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&households)
	var points []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = 'household'", ids).Find(&points)
	factors := h.t29dr1HouseholdFactors(points, now)
	overItems, hotItems, observations := []gin.H{}, []gin.H{}, []gin.H{}
	byRule := map[string]int{"quality_spike": 0, "cond_spike": 0, "flow_anomaly": 0}
	monitoredByRule := map[string]int{"quality_spike": 0, "cond_spike": 0, "flow_anomaly": 0}
	monitored, qualityMonitored, overCount, hotTotal := 0, 0, 0, 0
	var latestAt time.Time
	for _, hh := range households {
		safe := map[string]t29dr1Factor{}
		for key, f := range factors[hh.ID] {
			if f.Point.PlantID == hh.PlantID {
				safe[key] = f
			}
		}
		item := t29dr1HouseholdEval(hh, safe)
		observations = append(observations, item)
		if item["source"] == "measured" {
			monitored++
			at := item["asOf"].(time.Time)
			if latestAt.IsZero() || at.Before(latestAt) {
				latestAt = at
			}
		}
		cod, codOK := safe["cod"]
		nh3, nh3OK := safe["nh3"]
		if (codOK && cod.Point.Limit > 0) || (nh3OK && nh3.Point.Limit > 0) {
			qualityMonitored++
		}
		if item["overFactors"] != "" {
			overCount++
			overItems = append(overItems, item)
		}
		states := item["ruleStates"].(gin.H)
		for key, state := range states {
			if state.(gin.H)["source"] == "measured" {
				monitoredByRule[key]++
			}
		}
		rules := item["rules"].([]string)
		if len(rules) == 0 {
			continue
		}
		hotTotal++
		include := ruleFilt == "" || ruleFilt == "all"
		for _, key := range rules {
			byRule[key]++
			if key == ruleFilt {
				include = true
			}
		}
		if include {
			hotItems = append(hotItems, item)
		}
	}
	t29dr1SortRows(hotItems, "score")
	if len(hotItems) > 40 {
		hotItems = hotItems[:40]
	}
	if len(overItems) > 30 {
		overItems = overItems[:30]
	}
	overSummary := t29dr1Meta(time.Time{})
	overSummary["monitoredCount"], overSummary["iotCount"], overSummary["overCount"], overSummary["totalOverHours"], overSummary["items"] = qualityMonitored, monitored, nil, nil, overItems
	if qualityMonitored > 0 {
		overSummary["overCount"], overSummary["source"], overSummary["asOf"] = overCount, "measured", latestAt
	}
	ruleCounts := gin.H{}
	for key, count := range byRule {
		ruleCounts[key] = nil
		if monitoredByRule[key] > 0 {
			ruleCounts[key] = count
		}
	}
	hotspotSummary := t29dr1Meta(time.Time{})
	hotspotSummary["total"], hotspotSummary["byRule"], hotspotSummary["monitoredByRule"], hotspotSummary["items"] = nil, ruleCounts, monitoredByRule, hotItems
	if monitoredByRule["quality_spike"]+monitoredByRule["cond_spike"]+monitoredByRule["flow_anomaly"] > 0 {
		hotspotSummary["total"], hotspotSummary["source"], hotspotSummary["asOf"] = hotTotal, "measured", latestAt
	}
	hotspotSummary["rulesDesc"] = []gin.H{{"key": "quality_spike", "name": "水质突变", "rule": "有效COD/氨氮>登记限值×1.25，或同点实测COD夜日比≥1.35"}, {"key": "cond_spike", "name": "电导突变", "rule": "有效电导比同点历史小时均值基线升高≥50%"}, {"key": "flow_anomaly", "name": "水量异常", "rule": "有效流量偏离同点历史小时均值基线≥45%，或完整24小时样本夜间占比≥35%"}}
	resp.OK(c, gin.H{"dataSource": "iot_point_latest（同厂同点MQTT/q=0/新鲜）；monitor_readings（逐行MQTT/q=0）提供历史基线；缺因子未监测", "source": drSensorSrc(monitored > 0), "isDemo": false, "asOf": t29dr1Meta(latestAt)["asOf"], "observations": observations, "permit": gin.H{"total": hhTotal, "valid": pMap["有效"], "expiring": pMap["临期"], "expired": pMap["过期"], "unlicensed": pMap["未办"], "due30Count": due30Cnt, "due30List": dueList}, "overDischarge": overSummary, "illegalHotspots": hotspotSummary})
}

// ---------- 接口 3：GET /drainage/households/geo（按许可状态着色排水户地图图层，供 Twin 与 CityTwin 使用）----------

func (h *H) drHouseholdsGeo(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []gin.H{}, "total": 0})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "2500"))
	if limit <= 0 || limit > 3000 {
		limit = 2500
	}
	q := h.DB.Model(&model.Household{}).
		Select("id, code, name, industry, level, permit, permit_to, daily_flow, risk, lng, lat").
		Where("plant_id IN ? AND lng <> 0 AND lat <> 0", ids)
	if p := strings.TrimSpace(c.Query("permit")); p != "" {
		q = q.Where("permit = ?", p)
	}
	if w, s, e, n, ok := drParseBBox(c.Query("w"), c.Query("s"), c.Query("e"), c.Query("n")); ok {
		q = q.Where("lng BETWEEN ? AND ? AND lat BETWEEN ? AND ?", w, e, s, n)
	}
	var rows []struct {
		ID        uint
		Code      string
		Name      string
		Industry  string
		Level     string
		Permit    string
		PermitTo  *time.Time
		DailyFlow float64
		Risk      string
		Lng, Lat  float64
	}
	// 优先返回临期/过期/未办和重点户，确保重点风险对象在截断限制内优先显示
	q.Order("case when permit IN ('过期','未办','临期') then 0 else 1 end, case when level='重点' then 0 else 1 end, id").
		Limit(limit).Scan(&rows)
	colorOf := map[string]string{"有效": "#2ee6a6", "临期": "#ffc53d", "过期": "#ff4d4f", "未办": "#ff8a3d"}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		col := colorOf[r.Permit]
		if col == "" {
			col = "#7a9ab8"
		}
		out = append(out, gin.H{
			"id": r.ID, "code": r.Code, "name": r.Name, "industry": r.Industry, "level": r.Level,
			"permit": r.Permit, "permitTo": r.PermitTo, "dailyFlow": r.DailyFlow, "risk": r.Risk,
			"lng": r.Lng, "lat": r.Lat, "color": col,
		})
	}
	resp.OK(c, gin.H{
		"colorRule": colorOf,
		"total":     len(out),
		"truncated": len(out) == limit,
		"list":      out,
	})
}
