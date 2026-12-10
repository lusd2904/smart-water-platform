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
	drSeedHouseholdTelemetryIfEmpty(h)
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
		resp.OK(c, gin.H{"fullness": gin.H{}, "overflows": gin.H{}, "pumps3d": []gin.H{}, "onlineRate": gin.H{}})
		return
	}
	now := time.Now()
	names := h.plantNames(ids)

	// 1) 片区充满度（复用 monitor_points + pipe_segments 管径计算）
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	var segAgg []struct {
		Z                uint
		AvgD, AvgSilt, R float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("zone_id as z, avg(diameter) as avg_d, avg(silt_ratio) as avg_silt, avg(risk) as r").
		Where("plant_id IN ?", ids).Group("zone_id").Scan(&segAgg)
	zSeg := map[uint]struct{ AvgD, AvgSilt, R float64 }{}
	for _, s := range segAgg {
		zSeg[s.Z] = struct{ AvgD, AvgSilt, R float64 }{s.AvgD, s.AvgSilt, s.R}
	}
	var lvPts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind = ? AND target = ?", ids, "level", "manhole").Find(&lvPts)
	mhZone := map[uint]uint{}
	if len(lvPts) > 0 {
		var mhIDs []uint
		for _, p := range lvPts {
			if p.TargetID > 0 {
				mhIDs = append(mhIDs, p.TargetID)
			}
		}
		for i := 0; i < len(mhIDs); i += 900 {
			j := i + 900
			if j > len(mhIDs) {
				j = len(mhIDs)
			}
			var part []struct{ ID, ZoneID uint }
			h.DB.Model(&model.Manhole{}).Select("id, zone_id").Where("id IN ?", mhIDs[i:j]).Scan(&part)
			for _, m := range part {
				mhZone[m.ID] = m.ZoneID
			}
		}
	}
	zLvSum, zLvCnt := map[uint]float64{}, map[uint]int{}
	for _, p := range lvPts {
		if zid := mhZone[p.TargetID]; zid > 0 {
			zLvSum[zid] += p.Last
			zLvCnt[zid]++
		}
	}
	fullZones := make([]gin.H, 0, len(zones))
	over80 := 0
	var sumFull float64
	for _, z := range zones {
		sa := zSeg[z.ID]
		diamM := sa.AvgD / 1000.0
		if diamM <= 0 {
			diamM = 0.6
		}
		depth := 0.25 + sa.AvgSilt/100*0.35 + sa.R/100*0.30
		est := true
		if cnt := zLvCnt[z.ID]; cnt > 0 {
			depth = zLvSum[z.ID] / float64(cnt)
			est = false
		}
		fullness := math.Min(1.0, depth/diamM)
		if fullness >= 0.8 {
			over80++
		}
		sumFull += fullness
		fullZones = append(fullZones, gin.H{
			"zoneId": z.ID, "zoneName": z.Name, "plant": names[z.PlantID], "lng": z.Lng, "lat": z.Lat,
			"fullness": drRound2(fullness), "over80": fullness >= 0.8, "est": est,
		})
	}
	sort.Slice(fullZones, func(i, j int) bool { return fullZones[i]["fullness"].(float64) > fullZones[j]["fullness"].(float64) })
	avgFull := 0.0
	if len(fullZones) > 0 {
		avgFull = drRound2(sumFull / float64(len(fullZones)))
	}

	// 2) 泵站与调蓄池 3D 柱体数据
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	pumpLvPts := h.dispLevelPoints(ids)
	curves := h.drStorageCurvesMap(ids)
	// 查运行泵数
	var devRun []struct {
		StationID uint
		NRun      int64
	}
	h.DB.Model(&model.Device{}).Select("station_id, sum(case when status='running' then 1 else 0 end) as n_run").
		Where("plant_id IN ? AND station_type = ? AND category = ?", ids, "pump", "水泵").Group("station_id").Scan(&devRun)
	runMap := map[uint]int64{}
	for _, r := range devRun {
		runMap[r.StationID] = r.NRun
	}
	pumps3d := make([]gin.H, 0, len(stations))
	for _, s := range stations {
		lv, alert, _, _, _ := dispStationLevel(s, pumpLvPts)
		fillRate := drRound2(math.Min(100, lv/math.Max(1, alert)*100))
		if s.Kind == "storage" {
			pts := curves[s.ID]
			if s.Capacity > 0 && len(pts) > 0 {
				fillRate = drRound2(drCurveVolume(pts, lv, s.Capacity) / s.Capacity * 100)
			}
		}
		// 柱体高度因子（Map3D scale 使用）：按液位/蓄水率与类型缩放
		height := 18 + lv*26
		if s.Kind == "storage" {
			height = 25 + fillRate*1.2
		}
		pumps3d = append(pumps3d, gin.H{
			"id": s.ID, "code": s.Code, "name": s.Name, "kind": s.Kind, "status": s.Status,
			"plantId": s.PlantID, "plant": names[s.PlantID], "lng": s.Lng, "lat": s.Lat,
			"capacity": s.Capacity, "level": drRound2(lv), "alert": drRound2(alert),
			"fillRate": fillRate, "pumpCount": s.PumpCount, "runningPumps": runMap[s.ID],
			"height": drRound2(height),
		})
	}

	// 3) 溢流点实时状态（结合 DrOverflowEvent 与 CSO/晴天出流排口）
	activeByOutfall := map[uint]DrOverflowEvent{}
	if h.DB.Migrator().HasTable(&DrOverflowEvent{}) {
		var ovs []DrOverflowEvent
		h.DB.Where("plant_id IN ? AND active = ?", ids, true).Find(&ovs)
		for _, ov := range ovs {
			activeByOutfall[ov.OutfallID] = ov
		}
	}
	var csoOuts []model.Outfall
	h.DB.Where("plant_id IN ? AND (kind = ? OR dry_flow = ?)", ids, "cso", true).Order("id").Find(&csoOuts)
	ovItems := make([]gin.H, 0, len(csoOuts))
	activeCnt, riskCnt := 0, 0
	for _, o := range csoOuts {
		ev, isAct := activeByOutfall[o.ID]
		if isAct {
			activeCnt++
		} else if o.DryFlow || o.Status != "normal" {
			riskCnt++
		}
		ovItems = append(ovItems, gin.H{
			"id": o.ID, "code": o.Code, "kind": o.Kind, "river": o.River,
			"lng": o.Lng, "lat": o.Lat, "dryFlow": o.DryFlow, "status": o.Status,
			"active": isAct, "volumeM3": ev.VolumeM3, "durationMin": ev.DurationMin,
		})
	}

	// 4) 监测点在线率：优先读物联网排水类设备（与 /api/iot/overview 同口径），无设备时回退 monitor_points.online
	// [IOT-HOOK: iot.overview 已接入] byKind 分项仍按 monitor_points
	var ptAgg []drKV
	h.DB.Model(&model.MonitorPoint{}).
		Select("kind as k, count(*) as n, sum(case when online then 1 else 0 end) as v").
		Where("plant_id IN ?", ids).Group("kind").Scan(&ptAgg)
	var ptTotal, ptOn int64
	for _, x := range ptAgg {
		ptTotal += x.N
		ptOn += int64(x.V)
	}
	onRate := 0.0
	if ptTotal > 0 {
		onRate = drRound2(float64(ptOn) / float64(ptTotal) * 100)
	}
	rateNote, rateSrc := "当前视角没有排水类物联网设备，回退 monitor_points.online", "monitor_points"
	rateTotal, rateOn := ptTotal, ptOn
	if g, ok := h.iotCatOnline(c, ids, "drainage"); ok {
		rateTotal, rateOn, onRate = int64(g.Devices), int64(g.Online), g.OnlineRate
		rateNote, rateSrc = "总在线率读 /api/iot/overview 的排水类设备（超过 3 个采集周期无报文记离线）；byKind 分项仍按 monitor_points.online", "iot_device"
	}

	resp.OK(c, gin.H{
		"caliber":    "充满度=水深/管径（阈值0.8）；泵站三维柱高按前池液位/调蓄蓄水率映射；监测点在线率优先读 /api/iot/overview 排水类设备，无设备时回退 monitor_points.online",
		"dataSource": "iot_device + monitor_points + pump_stations + outfalls + dr_overflow_events",
		"asOf":       now,
		"fullness": gin.H{
			"avg":         avgFull,
			"over80Zones": over80,
			"zones":       fullZones,
		},
		"overflows": gin.H{
			"total":       len(ovItems),
			"activeCount": activeCnt,
			"riskCount":   riskCnt,
			"items":       ovItems,
		},
		"pumps3d": pumps3d,
		"onlineRate": gin.H{
			"note": rateNote, "source": rateSrc,
			"total":  rateTotal,
			"online": rateOn,
			"rate":   onRate,
			"byKind": ptAgg,
		},
	})
}

// ---------- 接口 2：GET /drainage/households/situation（H01 许可到期 / H02 在线超排 / H03+X37 偷排三类规则）----------

func (h *H) drHouseholdSituation(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"permit": gin.H{}, "overDischarge": gin.H{}, "illegalHotspots": gin.H{}})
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

	// 2) H02 在线超排 + H03/X37 偷排三类规则热点
	// [IOT-HOOK: household_outlet.cod 已接入] 排口 COD 监测点已被物联网 cod 属性绑定（iot_bind target=monitor）且 30 分钟内有读数的，
	// COD 改读 monitor_readings 最新值并据此判定超排；nh3 / conductivity / flow 物联网侧暂未绑定，沿用 dr_household_telemetry 种子
	var tels []DrHouseholdTelemetry
	h.DB.Where("plant_id IN ?", ids).Order("score desc").Find(&tels)
	hhIot := h.drHouseholdIot(tels, now)
	hhIDs := make([]uint, 0, len(tels))
	for _, t := range tels {
		hhIDs = append(hhIDs, t.HouseholdID)
	}
	hhMap := map[uint]model.Household{}
	for i := 0; i < len(hhIDs); i += 900 {
		j := i + 900
		if j > len(hhIDs) {
			j = len(hhIDs)
		}
		var part []model.Household
		h.DB.Where("id IN ?", hhIDs[i:j]).Find(&part)
		for _, x := range part {
			hhMap[x.ID] = x
		}
	}

	overItems := []gin.H{}
	totalOverHours := 0
	hotItems := []gin.H{}
	byRule := map[string]int{"quality_spike": 0, "cond_spike": 0, "flow_anomaly": 0}
	hotTotal := 0

	for _, t := range tels {
		hh, ok := hhMap[t.HouseholdID]
		if !ok {
			continue
		}
		codOver := t.CODLimit > 0 && t.COD > t.CODLimit
		nh3Over := t.NH3Limit > 0 && t.NH3 > t.NH3Limit
		if codOver || nh3Over || t.CODOverHours > 0 || t.NH3OverHours > 0 {
			totalOverHours += t.CODOverHours + t.NH3OverHours
			if len(overItems) < 30 {
				factors := []string{}
				if codOver {
					factors = append(factors, fmt.Sprintf("COD %.0f/%.0f", t.COD, t.CODLimit))
				}
				if nh3Over {
					factors = append(factors, fmt.Sprintf("氨氮 %.1f/%.1f", t.NH3, t.NH3Limit))
				}
				overItems = append(overItems, gin.H{
					"householdId": hh.ID, "code": hh.Code, "name": hh.Name, "industry": hh.Industry,
					"cod": t.COD, "codLimit": t.CODLimit, "codOverHours": t.CODOverHours,
					"nh3": t.NH3, "nh3Limit": t.NH3Limit, "nh3OverHours": t.NH3OverHours,
					"flow": t.Flow, "overFactors": strings.Join(factors, "、"), "source": drSensorSrc(hhIot[t.HouseholdID]),
					"lng": hh.Lng, "lat": hh.Lat,
				})
			}
		}

		if t.RulesHit != "" {
			hotTotal++
			rs := strings.Split(t.RulesHit, ",")
			hitFilter := ruleFilt == "" || ruleFilt == "all"
			labels := make([]string, 0, len(rs))
			for _, rk := range rs {
				byRule[rk]++
				if lbl := drRuleLabelMap[rk]; lbl != "" {
					labels = append(labels, lbl)
				}
				if rk == ruleFilt {
					hitFilter = true
				}
			}
			if hitFilter && len(hotItems) < 40 {
				hotItems = append(hotItems, gin.H{
					"householdId": hh.ID, "code": hh.Code, "name": hh.Name, "industry": hh.Industry,
					"level": hh.Level, "permit": hh.Permit, "lng": hh.Lng, "lat": hh.Lat,
					"rules": rs, "ruleLabels": labels, "score": t.Score, "evidence": t.Evidence,
					"cod": t.COD, "codNightRatio": t.CODNightRatio, "conductivity": t.Conductivity,
					"condSpikePct": t.CondSpikePct, "flow": t.Flow, "nightFlowRatio": t.NightFlowRatio,
					"flowAnomalyPct": t.FlowAnomalyPct, "source": drSensorSrc(hhIot[t.HouseholdID]),
				})
			}
		}
	}

	resp.OK(c, gin.H{
		"dataSource": "households + dr_household_telemetry + monitor_readings（排口 COD 已绑定物联网且 30 分钟内有读数的改读实时值，其余指标沿用种子）",
		"permit": gin.H{
			"total":      hhTotal,
			"valid":      pMap["有效"],
			"expiring":   pMap["临期"],
			"expired":    pMap["过期"],
			"unlicensed": pMap["未办"],
			"due30Count": due30Cnt,
			"due30List":  dueList,
		},
		"overDischarge": gin.H{
			"monitoredCount": len(tels), "iotCount": len(hhIot),
			"overCount":      len(overItems),
			"totalOverHours": totalOverHours,
			"items":          overItems,
		},
		"illegalHotspots": gin.H{
			"total":  hotTotal,
			"byRule": byRule,
			"rulesDesc": []gin.H{
				{"key": "quality_spike", "name": "水质突变", "rule": "夜间(0–5时)COD/日间≥1.35 或 COD/氨氮超限×1.25"},
				{"key": "cond_spike", "name": "电导突变", "rule": "电导率突增≥50% 或 实测/基线≥1.60"},
				{"key": "flow_anomaly", "name": "水量异常", "rule": "夜间0–5时流量占比≥35% 或 偏离核定基线≥45%"},
			},
			"items": hotItems,
		},
	})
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
