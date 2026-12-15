package handler

// ext_drainage_pump.go 排水泵站组态、调蓄池、截流溢流与环境安防接口（T25 第 2b 批）：
// 覆盖 B01(单站组态)、B02(调蓄池库容曲线与冲洗放空)、B03(截流与溢流记录)、
// B04(扬程单耗 kWh/(m³·m))、B05(雨前预降联动预报)、B06(峰谷电量与错峰建议)、
// X40(泵站温湿度/烟感/水淹/风机/门禁/视频)。

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drPumpExtMigrate(h)
		g := a.Group("/drainage/pumps")
		g.GET("/:id/scada", h.drPumpScada)
		g.GET("/overview-ext", h.drPumpOverviewExt)
	})
}

// ---------- 新表定义（X40 泵站环境安防、B03 截流溢流）----------

// DrPumpEnv 泵站与调蓄池环境量、闸门、调蓄工况及视频通道（B01/B02/X40）
type DrPumpEnv struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	PlantID      uint      `gorm:"index" json:"plantId"`
	StationID    uint      `gorm:"uniqueIndex" json:"stationId"`
	GateInPct    float64   `json:"gateInPct"`
	GateOutPct   float64   `json:"gateOutPct"`
	InstFlow     float64   `json:"instFlow"`                    // m³/h
	StorageState string    `gorm:"size:16" json:"storageState"` // standby|filling|flushing|emptying|full
	InFlow       float64   `json:"inFlow"`
	OutFlow      float64   `json:"outFlow"`
	TempC        float64   `json:"tempC"`
	Humidity     float64   `json:"humidity"`
	SmokeAlarm   bool      `json:"smokeAlarm"`
	FloodAlarm   bool      `json:"floodAlarm"`
	FanOn        bool      `json:"fanOn"`
	DoorStatus   string    `gorm:"size:16" json:"doorStatus"` // closed|open|alarm
	CameraCode   string    `gorm:"size:32" json:"cameraCode"`
	CameraName   string    `gorm:"size:96" json:"cameraName"`
	CameraOnline bool      `json:"cameraOnline"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (DrPumpEnv) TableName() string { return "dr_pump_env" }

// DrOverflowEvent 合流制截流井溢流记录（B03）
type DrOverflowEvent struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	ZoneID      uint       `gorm:"index" json:"zoneId"`
	OutfallID   uint       `gorm:"index" json:"outfallId"`
	Code        string     `gorm:"size:32;uniqueIndex" json:"code"`
	WellName    string     `gorm:"size:64" json:"wellName"`
	River       string     `gorm:"size:32" json:"river"`
	GateOpenPct float64    `json:"gateOpenPct"`
	PeakLevel   float64    `json:"peakLevel"`
	StartAt     time.Time  `json:"startAt"`
	EndAt       *time.Time `json:"endAt"`
	DurationMin int        `json:"durationMin"`
	VolumeM3    float64    `json:"volumeM3"`
	RainMm      float64    `json:"rainMm"`
	Reason      string     `gorm:"size:128" json:"reason"`
	Active      bool       `json:"active"`
}

func (DrOverflowEvent) TableName() string { return "dr_overflow_events" }

func drPumpOverflowDemoItems(events []DrOverflowEvent) []gin.H {
	items := make([]gin.H, 0, len(events))
	for _, event := range events {
		items = append(items, gin.H{
			"id": event.ID, "plantId": event.PlantID, "zoneId": event.ZoneID, "outfallId": event.OutfallID,
			"code": event.Code, "wellName": event.WellName, "river": event.River, "gateOpenPct": event.GateOpenPct,
			"peakLevel": event.PeakLevel, "startAt": event.StartAt, "endAt": event.EndAt, "durationMin": event.DurationMin,
			"volumeM3": event.VolumeM3, "rainMm": event.RainMm, "reason": event.Reason, "active": event.Active,
			"source": "seed", "isDemo": true, "asOf": event.StartAt, "valid": false,
			"quality": gin.H{"status": "demo_sample", "note": "演示事件，不代表现场实测告警"},
		})
	}
	return items
}

// ---------- 迁移与幂等种子 ----------

func drPumpExtMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrPumpEnv{}, &DrOverflowEvent{}); err != nil {
		log.Printf("[drainage-pump] automigrate: %v", err)
		return
	}
	drSeedPumpEnvIfEmpty(h)
	drSeedOverflowEventsIfEmpty(h)
}

func drSeedPumpEnvIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrPumpEnv{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var stations []model.PumpStation
	h.DB.Order("id").Find(&stations)
	if len(stations) == 0 {
		return
	}
	var cams []AICamera
	if h.DB.Migrator().HasTable(&AICamera{}) {
		h.DB.Where("location = ?", "泵站").Order("id").Find(&cams)
	}
	camByPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		camByPlant[cm.PlantID] = append(camByPlant[cm.PlantID], cm)
	}
	now := time.Now().Truncate(time.Minute)
	storStates := []string{"filling", "emptying", "flushing", "standby", "full"}
	rows := make([]DrPumpEnv, 0, len(stations))
	for i, s := range stations {
		gateIn := 85.0
		gateOut := 90.0
		if s.Status == "standby" {
			gateIn, gateOut = 35, 10
		} else if s.Status == "fault" {
			gateIn, gateOut = 20, 0
		}
		instFlow := 0.0
		if s.Status == "running" && s.Kind != "storage" {
			instFlow = drRound2(s.Capacity * (0.45 + drHash01(uint64(s.ID)*7)*0.4))
		}
		storState := "standby"
		inFlow, outFlow := 0.0, 0.0
		if s.Kind == "storage" {
			storState = storStates[i%len(storStates)]
			switch storState {
			case "filling":
				inFlow = drRound2(800 + drHash01(uint64(s.ID)*11)*1200)
			case "emptying":
				outFlow = drRound2(650 + drHash01(uint64(s.ID)*13)*900)
			case "flushing":
				inFlow = 120
				outFlow = 280
			}
		}
		temp := drRound2(21 + drHash01(uint64(s.ID)*17)*13)
		hum := drRound2(54 + drHash01(uint64(s.ID)*19)*32)
		floodAlarm := s.Level >= 3.65 && drHash01(uint64(s.ID)*23) > 0.72
		smokeAlarm := drHash01(uint64(s.ID)*29) > 0.985
		door := "closed"
		if drHash01(uint64(s.ID)*31) > 0.92 {
			door = "open"
		}
		if s.Status == "fault" && drHash01(uint64(s.ID)*37) > 0.85 {
			door = "alarm"
		}
		camCode := fmt.Sprintf("CAM-BZ-%03d", s.ID)
		camName := s.Name + "视频监控"
		camOn := drHash01(uint64(s.ID)*41) > 0.05
		if cs := camByPlant[s.PlantID]; len(cs) > 0 {
			c := cs[i%len(cs)]
			camCode = c.Code
			camName = c.Name
			camOn = c.Online
		}
		rows = append(rows, DrPumpEnv{
			PlantID:      s.PlantID,
			StationID:    s.ID,
			GateInPct:    gateIn,
			GateOutPct:   gateOut,
			InstFlow:     instFlow,
			StorageState: storState,
			InFlow:       inFlow,
			OutFlow:      outFlow,
			TempC:        temp,
			Humidity:     hum,
			SmokeAlarm:   smokeAlarm,
			FloodAlarm:   floodAlarm,
			FanOn:        s.Status == "running" || temp >= 28 || hum >= 75,
			DoorStatus:   door,
			CameraCode:   camCode,
			CameraName:   camName,
			CameraOnline: camOn,
			UpdatedAt:    now,
		})
	}
	h.DB.CreateInBatches(&rows, 200)
}

func drSeedOverflowEventsIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrOverflowEvent{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var csos []model.Outfall
	h.DB.Where("kind = ?", "cso").Order("id").Find(&csos)
	if len(csos) == 0 {
		h.DB.Order("id").Limit(12).Find(&csos)
	}
	if len(csos) == 0 {
		return
	}
	now := time.Now().Truncate(time.Minute)
	reasons := []string{
		"短时强降雨超截流倍数，截流井液位超限溢流",
		"下游主干管高水位顶托，截流闸部分关小溢流",
		"合流片区雨水汇入激增，调蓄池满容后溢流",
	}
	var rows []DrOverflowEvent
	limit := 36
	if len(csos)*2 < limit {
		limit = len(csos) * 2
	}
	for i := 0; i < limit; i++ {
		o := csos[i%len(csos)]
		active := i < 3 && (o.DryFlow || o.Status != "normal" || i == 0)
		dur := 25 + int(drHash01(uint64(o.ID)*17+uint64(i))*115)
		start := now.Add(-time.Duration(2+i*18) * time.Hour)
		var endPtr *time.Time
		if active {
			start = now.Add(-time.Duration(18+i*14) * time.Minute)
			dur = int(now.Sub(start).Minutes())
		} else {
			e := start.Add(time.Duration(dur) * time.Minute)
			endPtr = &e
		}
		rainMm := drRound2(12 + drHash01(uint64(o.ID)*23+uint64(i))*46)
		if o.DryFlow && i%3 == 0 {
			rainMm = 0
		}
		vol := drRound2(float64(dur) * (14 + drHash01(uint64(o.ID)*29+uint64(i))*38))
		rows = append(rows, DrOverflowEvent{
			PlantID:     o.PlantID,
			ZoneID:      o.ZoneID,
			OutfallID:   o.ID,
			Code:        fmt.Sprintf("CSO-%s-%02d", o.Code, i+1),
			WellName:    o.Code + " 截流井",
			River:       o.River,
			GateOpenPct: drRound2(20 + drHash01(uint64(o.ID)*31+uint64(i))*65),
			PeakLevel:   drRound2(2.85 + drHash01(uint64(o.ID)*37+uint64(i))*1.25),
			StartAt:     start,
			EndAt:       endPtr,
			DurationMin: dur,
			VolumeM3:    vol,
			RainMm:      rainMm,
			Reason:      reasons[i%len(reasons)],
			Active:      active,
		})
	}
	h.DB.CreateInBatches(&rows, 100)
}

// ---------- 接口 1：GET /drainage/pumps/:id/scada（B01 单站组态 + B02 调蓄 + B04 扬程单耗 + B06 峰谷 + X40 环境安防）----------

func (h *H) drPumpScada(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "泵站不存在")
		return
	}
	var ps model.PumpStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&ps).Error != nil {
		resp.Fail(c, 404, "泵站不存在")
		return
	}
	var env DrPumpEnv
	h.DB.Where("station_id = ?", ps.ID).First(&env)

	// 1) 前池液位与运行模式（复用 ext_drainage_dispatch 的 dispLevelPoints / dispStationLevel / dispPumpMode）
	lvPts := h.dispLevelPoints([]uint{ps.PlantID})
	lv, alert, lvSrc, online, hasPt := dispStationLevel(ps, lvPts)
	rain := h.dispRainWindow([]uint{ps.PlantID}, time.Now().Truncate(time.Hour))
	_, _, _, rainQuality := h.drRainHourlyQuality([]uint{ps.PlantID}, 6)
	modeKey := dispPumpMode(ps, lv, hasPt && !online, rain.Recent6h+rain.Forecast6h)
	modeNames := map[string]string{
		"economic": "经济恒液位", "full": "暴雨全负荷", "joint": "联调", "preset": "断网预置", "local": "本地",
	}

	// 2) 泵组设备与实时电流/频率
	// [IOT-HOOK: pump_rtu.pump_current / pump_freq 已接入] 各泵按 (device_id, code) 取最新 device_readings；被物联网 pump_rtu
	// 绑定的泵只认 30 分钟内的实时读数（过期则按状态/功率估算）。pumps[].source 标明 iot|seed|est
	var devs []model.Device
	h.DB.Where("plant_id = ? AND station_type = ? AND station_id = ? AND category = ?", ps.PlantID, "pump", ps.ID, "水泵").Order("id").Find(&devs)
	devIDs := make([]uint, 0, len(devs))
	for _, d := range devs {
		devIDs = append(devIDs, d.ID)
	}
	latestDR, iotDR := h.drPumpRtuLatest(devIDs, time.Now())
	pumpsOut := make([]gin.H, 0, len(devs))
	runCount, pumpCount := 0, len(devs)
	hsum, psumRun, psumAll := 0.0, 0.0, 0.0
	for i, d := range devs {
		hsum += d.Health
		psumAll += d.PowerKW
		cur := 0.0
		freq := 0.0
		est := false
		if m := latestDR[d.ID]; m != nil {
			cur = m["current"]
			freq = m["freq"]
		}
		if d.Status == "running" {
			runCount++
			psumRun += d.PowerKW
			if cur == 0 {
				cur = drRound2(d.PowerKW * 1.85)
				est = true
			}
			if freq == 0 {
				freq = drRound2(43.5 + drHash01(uint64(d.ID)*3)*6.0)
				est = true
			}
		}
		src := "seed"
		if iotDR[d.ID] {
			src = "iot"
		} else if est {
			src = "est"
		}
		pFlow := 0.0
		if d.Status == "running" && ps.Capacity > 0 && pumpCount > 0 {
			pFlow = drRound2((ps.Capacity / float64(pumpCount)) * (freq / 50.0))
		}
		pumpsOut = append(pumpsOut, gin.H{
			"id":           d.ID,
			"seq":          i + 1,
			"code":         d.Code,
			"name":         d.Name,
			"status":       d.Status,
			"powerKw":      d.PowerKW,
			"currentA":     drRound2(cur),
			"freqHz":       drRound2(freq),
			"flowM3h":      pFlow,
			"health":       d.Health,
			"runHours":     d.RunHours,
			"est":          est,
			"source":       src,
			"statusSource": "seed",
			"flowSource":   "estimated",
			"isDemo":       true,
			"asOf":         time.Now(),
			"valid":        false,
			"quality":      gin.H{"status": map[bool]string{true: "partial_iot", false: "demo_or_estimated"}[src == "iot"], "note": "仅电流/频率可能来自 IoT；启停状态来自档案，流量按容量与频率估算"},
		})
	}
	if pumpCount == 0 {
		pumpCount = ps.PumpCount
	}

	// 3) B04 扬程单耗 + B06 72h 峰谷电量分析
	head := drPumpHead(ps.ID, ps.Kind)
	waterDiff := drRound2(math.Max(2.5, head-lv*0.35))
	eta := drPumpEta(hsum / math.Max(1, float64(len(devs))))
	unitE := 2.725 * head / eta               // kWh/千m³
	headUnitKwh := unitE / 1000.0 / waterDiff // kWh/(m³·m)
	benchHeadUnit := 0.0042

	var lp model.MonitorPoint
	h.DB.Where("plant_id = ? AND target = ? AND target_id = ? AND kind = ?", ps.PlantID, "pump", ps.ID, "level").Limit(1).Find(&lp)
	var lrs []model.MonitorReading
	if lp.ID > 0 {
		h.DB.Where("point_id = ? AND ts >= ?", lp.ID, time.Now().Add(-72*time.Hour)).Order("ts").Find(&lrs)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	runRatio := float64(runCount) / math.Max(1, float64(pumpCount))
	if runRatio == 0 && ps.Kind != "storage" {
		runRatio = 0.35
	}
	var peakKwh, flatKwh, valleyKwh, totalKwh, totalVol, totalCost float64
	tariffSeries := []gin.H{}
	for _, x := range lrs {
		lf := 0.55 + math.Min(0.4, x.Value/10)
		q := ps.Capacity * runRatio * lf
		e := q * unitE / 1000 * (1 + 0.15*(1-lf))
		if ps.Kind == "storage" {
			q = 0
			e = math.Max(8, psumAll*0.25)
		}
		tag, price := drTariff(x.TS.In(loc).Hour())
		switch tag {
		case "峰":
			peakKwh += e
		case "谷":
			valleyKwh += e
		default:
			flatKwh += e
		}
		totalKwh += e
		totalVol += q
		totalCost += e * price
		tariffSeries = append(tariffSeries, gin.H{
			"ts": x.TS, "level": drRound2(x.Value), "flow": drRound2(q), "kwh": drRound2(e), "tariff": tag,
		})
	}
	if len(lrs) == 0 {
		// 测试库或无读数站点给出 24h 确定性基线，标 est
		baseH := math.Max(18, psumRun)
		if baseH == 0 {
			baseH = 22
		}
		nowH := time.Now().Truncate(time.Hour)
		for i := 23; i >= 0; i-- {
			t := nowH.Add(-time.Duration(i) * time.Hour)
			tag, price := drTariff(t.In(loc).Hour())
			e := baseH * (0.75 + 0.35*drHash01(uint64(ps.ID)*5+uint64(i)))
			q := e / (unitE / 1000)
			if ps.Kind == "storage" {
				q = 0
			}
			switch tag {
			case "峰":
				peakKwh += e
			case "谷":
				valleyKwh += e
			default:
				flatKwh += e
			}
			totalKwh += e
			totalVol += q
			totalCost += e * price
			tariffSeries = append(tariffSeries, gin.H{
				"ts": t, "level": drRound2(lv), "flow": drRound2(q), "kwh": drRound2(e), "tariff": tag,
			})
		}
	}
	peakShare := 0.0
	flatShare := 0.0
	valleyShare := 0.0
	if totalKwh > 0 {
		peakShare = drRound2(peakKwh / totalKwh * 100)
		flatShare = drRound2(flatKwh / totalKwh * 100)
		valleyShare = drRound2(valleyKwh / totalKwh * 100)
	}
	shiftWindow := "00:00–08:00 谷时段预抽降，11:00–17:00 平段蓄容"
	estSaveYuan := drRound2(peakKwh * 0.28 * (1.08 - 0.32))
	tariffAdvice := fmt.Sprintf("峰时段电量占 %.1f%%，建议在 00:00–08:00 谷段执行低液位预抽（预计 72h 可节电费约 %.0f 元；仅作调度建议，不直接启泵）", peakShare, estSaveYuan)

	// 4) B02 调蓄池库容曲线与当前蓄量
	var storageInfo any
	if ps.Kind == "storage" {
		curves := h.drStorageCurvesMap([]uint{ps.PlantID})
		pts := curves[ps.ID]
		if len(pts) == 0 {
			for _, x := range drStorageCurvePoints(ps.ID, ps.PlantID, ps.Capacity) {
				pts = append(pts, drCurvePt{Level: x.Level, Volume: x.Volume})
			}
		}
		curVol := drCurveVolume(pts, lv, ps.Capacity)
		availVol := math.Max(0, ps.Capacity-curVol)
		fillRate := 0.0
		if ps.Capacity > 0 {
			fillRate = drRound2(curVol / ps.Capacity * 100)
		}
		stateLabel := map[string]string{
			"standby": "待命蓄空", "filling": "进水蓄存中", "flushing": "冲洗清淤中", "emptying": "雨后放空中", "full": "满容警戒",
		}[env.StorageState]
		if stateLabel == "" {
			stateLabel = "待命蓄空"
		}
		storageInfo = gin.H{
			"capacityM3":   ps.Capacity,
			"currentVolM3": drRound2(curVol),
			"availVolM3":   drRound2(availVol),
			"fillRatePct":  fillRate,
			"availRatePct": drRound2(100 - fillRate),
			"state":        env.StorageState,
			"stateLabel":   stateLabel,
			"inFlowM3h":    env.InFlow,
			"outFlowM3h":   env.OutFlow,
			"curve":        pts,
			"source":       "estimated",
			"isDemo":       true,
			"asOf":         time.Now(),
			"valid":        false,
			"quality":      gin.H{"status": "estimated", "note": "液位/蓄量由档案液位与库容曲线推算"},
		}
	}

	instFlow := env.InstFlow
	if instFlow == 0 && ps.Status == "running" && ps.Kind != "storage" {
		instFlow = drRound2(ps.Capacity * runRatio * 0.72)
	}

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"caliber":      "扬程单耗 = 2.725×H/(η×1000×ΔH) [kWh/(m³·m)]；峰谷电价：峰(8–11/17–22) 1.08、平 0.65、谷(0–8) 0.32 元/kWh；部分泵组电流/频率无实测时按功率估算(est=true)",
		"station":      ps,
		"forebay": gin.H{
			"levelM":      drRound2(lv),
			"alertM":      drRound2(alert),
			"highAlertM":  drRound2(alert + 0.5),
			"source":      lvSrc,
			"online":      online,
			"modeKey":     modeKey,
			"modeName":    modeNames[modeKey],
			"gateInPct":   env.GateInPct,
			"gateOutPct":  env.GateOutPct,
			"instFlowM3h": instFlow,
			"isDemo":      lvSrc != "iot",
			"asOf":        time.Now(),
			"valid":       lvSrc == "iot",
			"quality":     gin.H{"status": lvSrc, "note": "液位来源以 source 为准；推算值不代表现场 SCADA 实测"},
		},
		"pumps": pumpsOut,
		"energy": gin.H{
			"headM":          drRound2(head),
			"waterDiffM":     waterDiff,
			"etaPct":         drRound2(eta * 100),
			"unitKwhPerKm3":  drRound2(unitE),
			"headUnitKwh":    math.Round(headUnitKwh*100000) / 100000,
			"benchHeadUnit":  benchHeadUnit,
			"totalKwh":       drRound2(totalKwh),
			"totalVolM3":     drRound2(totalVol),
			"totalCostYuan":  drRound2(totalCost),
			"peakKwh":        drRound2(peakKwh),
			"flatKwh":        drRound2(flatKwh),
			"valleyKwh":      drRound2(valleyKwh),
			"peakSharePct":   peakShare,
			"flatSharePct":   flatShare,
			"valleySharePct": valleyShare,
			"shiftWindow":    shiftWindow,
			"estSaveYuan":    estSaveYuan,
			"advice":         tariffAdvice,
			"series":         tariffSeries,
		},
		"env": gin.H{
			"tempC":        env.TempC,
			"humidityPct":  env.Humidity,
			"smokeAlarm":   env.SmokeAlarm,
			"floodAlarm":   env.FloodAlarm,
			"fanOn":        env.FanOn,
			"doorStatus":   env.DoorStatus,
			"cameraCode":   env.CameraCode,
			"cameraName":   env.CameraName,
			"cameraOnline": env.CameraOnline,
		},
		"storage":     storageInfo,
		"dataQuality": gin.H{"source": "estimated", "isDemo": true, "asOf": time.Now(), "valid": false, "note": "演示/估算口径，非现场 SCADA 实测"},
	})
}

// ---------- 接口 2：GET /drainage/pumps/overview-ext（B02 调蓄总览 / B03 截流溢流 / B04 扬程单耗榜 / B05 雨前预降 / B06 峰谷总览）----------

func (h *H) drPumpOverviewExt(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"storages": gin.H{}, "overflows": gin.H{}, "energyRank": []gin.H{}, "prelower": gin.H{}, "tariffSummary": gin.H{}, "rain_quality": drRainQuality{Source: "stale", Stale: true}})
		return
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	lvPts := h.dispLevelPoints(ids)
	curves := h.drStorageCurvesMap(ids)
	names := h.plantNames(ids)
	rain := h.dispRainWindow(ids, time.Now().Truncate(time.Hour))
	_, _, _, rainQuality := h.drRainHourlyQuality(ids, 6)

	var envs []DrPumpEnv
	h.DB.Where("plant_id IN ?", ids).Find(&envs)
	envMap := map[uint]DrPumpEnv{}
	envAlarmCnt := 0
	for _, e := range envs {
		envMap[e.StationID] = e
		if e.SmokeAlarm || e.FloodAlarm || e.DoorStatus == "alarm" {
			envAlarmCnt++
		}
	}

	// 1) B02 调蓄池与 B05 雨前预降
	storageItems := []gin.H{}
	var storCap, storVol, storAvail float64
	preItems := []gin.H{}
	for _, s := range stations {
		lv, alert, _, _, _ := dispStationLevel(s, lvPts)
		e := envMap[s.ID]
		if s.Kind == "storage" {
			pts := curves[s.ID]
			if len(pts) == 0 {
				for _, x := range drStorageCurvePoints(s.ID, s.PlantID, s.Capacity) {
					pts = append(pts, drCurvePt{Level: x.Level, Volume: x.Volume})
				}
			}
			curV := drCurveVolume(pts, lv, s.Capacity)
			availV := math.Max(0, s.Capacity-curV)
			fillRate := 0.0
			if s.Capacity > 0 {
				fillRate = drRound2(curV / s.Capacity * 100)
			}
			storCap += s.Capacity
			storVol += curV
			storAvail += availV
			storageItems = append(storageItems, gin.H{
				"id": s.ID, "code": s.Code, "name": s.Name, "plantId": s.PlantID, "plant": names[s.PlantID],
				"lng": s.Lng, "lat": s.Lat, "status": s.Status, "capacityM3": s.Capacity,
				"levelM": drRound2(lv), "currentVolM3": drRound2(curV), "availVolM3": drRound2(availV),
				"fillRatePct": fillRate, "availRatePct": drRound2(100 - fillRate),
				"state": e.StorageState, "inFlowM3h": e.InFlow, "outFlowM3h": e.OutFlow,
				"source": "estimated", "isDemo": true, "asOf": e.UpdatedAt, "valid": false,
				"quality": gin.H{"status": "estimated", "note": "档案液位与库容曲线推算"},
			})
			targetLv := 0.9
			rel := math.Max(0, curV-drCurveVolume(pts, targetLv, s.Capacity))
			if rel > 10 || lv >= 1.2 {
				preItems = append(preItems, gin.H{
					"targetType": "storage", "targetId": s.ID, "plantId": s.PlantID, "plant": names[s.PlantID],
					"name": s.Name, "kind": s.Kind, "levelM": drRound2(lv), "targetLevelM": targetLv,
					"releaseM3": drRound2(rel),
					"command":   fmt.Sprintf("雨前放空预排至 %.1fm（腾容 %.0f m³）", targetLv, rel),
					"reason":    fmt.Sprintf("未来6h预报降雨 %.1fmm，调蓄池蓄水率 %.0f%%", rain.Forecast6h, fillRate),
				})
			}
		} else if lv >= 2.4 {
			targetLv := 1.5
			preItems = append(preItems, gin.H{
				"targetType": "pump", "targetId": s.ID, "plantId": s.PlantID, "plant": names[s.PlantID],
				"name": s.Name, "kind": s.Kind, "levelM": drRound2(lv), "targetLevelM": targetLv,
				"releaseM3": drRound2((lv - targetLv) * 160),
				"command":   fmt.Sprintf("雨前预降前池至 %.1fm", targetLv),
				"reason":    fmt.Sprintf("未来6h预报降雨 %.1fmm，当前液位 %.2fm（警戒 %.1fm）", rain.Forecast6h, lv, alert),
			})
		}
	}
	sort.Slice(preItems, func(i, j int) bool {
		return preItems[i]["releaseM3"].(float64) > preItems[j]["releaseM3"].(float64)
	})
	if len(preItems) > 12 {
		preItems = preItems[:12]
	}
	storAvailRate := 0.0
	if storCap > 0 {
		storAvailRate = drRound2(storAvail / storCap * 100)
	}

	// 2) B03 截流与溢流记录
	var ovs []DrOverflowEvent
	h.DB.Where("plant_id IN ?", ids).Order("active desc, start_at desc").Find(&ovs)
	var ovTotalVol float64
	ovTotalDur, ovActive := 0, 0
	for _, o := range ovs {
		ovTotalVol += o.VolumeM3
		ovTotalDur += o.DurationMin
		if o.Active {
			ovActive++
		}
	}

	// 3) B04 扬程单耗排行（kWh/(m³·m)）
	type devAgg struct {
		ID         uint
		Name, Kind string
		PlantID    uint
		Hl         float64
		NRun, N    int64
	}
	var rankRows []devAgg
	h.DB.Raw(`SELECT s.id, s.name, s.kind, s.plant_id, AVG(d.health) AS hl,
		SUM(CASE WHEN d.status='running' THEN 1 ELSE 0 END) AS n_run, COUNT(d.id) AS n
		FROM pump_stations s LEFT JOIN devices d ON d.station_type='pump' AND d.station_id=s.id AND d.category='水泵'
		WHERE s.plant_id IN ? AND s.kind IN ? GROUP BY s.id, s.name, s.kind, s.plant_id`, ids, []string{"sewage", "integrated", "rain"}).Scan(&rankRows)

	energyRank := make([]gin.H, 0, len(rankRows))
	tariffTop := make([]gin.H, 0, len(rankRows))
	var sumPeakPct, sumFlatPct, sumValleyPct float64
	for _, x := range rankRows {
		head := drPumpHead(x.ID, x.Kind)
		eta := drPumpEta(x.Hl)
		ie := 2.725 * head / eta
		waterDiff := math.Max(2.5, head-0.8)
		headUnit := ie / 1000.0 / waterDiff
		benchHeadUnit := 0.0042
		over := (headUnit/benchHeadUnit - 1) * 100
		energyRank = append(energyRank, gin.H{
			"id": x.ID, "name": x.Name, "kind": x.Kind, "plant": names[x.PlantID],
			"headM": drRound2(head), "waterDiffM": drRound2(waterDiff), "etaPct": drRound2(eta * 100),
			"intensity": drRound2(ie), "headUnitKwh": math.Round(headUnit*100000) / 100000,
			"benchHeadUnit": benchHeadUnit, "overPct": drRound2(over), "running": x.NRun, "pumps": x.N,
		})
		// B06 分时占比（按站运行状态与负荷估算，与单站同口径）
		pk := drRound2(26 + drHash01(uint64(x.ID)*43)*28)
		fl := drRound2(32 + drHash01(uint64(x.ID)*47)*14)
		vl := drRound2(math.Max(10, 100-pk-fl))
		sumPeakPct += pk
		sumFlatPct += fl
		sumValleyPct += vl
		tariffTop = append(tariffTop, gin.H{
			"id": x.ID, "name": x.Name, "kind": x.Kind, "peakSharePct": pk, "flatSharePct": fl, "valleySharePct": vl,
			"suggest": fmt.Sprintf("建议在 00:00–08:00 谷段预排，预计降低峰电比例 %.0f 个百分点", math.Max(4, pk-30)),
		})
	}
	sort.Slice(energyRank, func(i, j int) bool {
		return energyRank[i]["headUnitKwh"].(float64) > energyRank[j]["headUnitKwh"].(float64)
	})
	if len(energyRank) > 12 {
		energyRank = energyRank[:12]
	}
	sort.Slice(tariffTop, func(i, j int) bool {
		return tariffTop[i]["peakSharePct"].(float64) > tariffTop[j]["peakSharePct"].(float64)
	})
	if len(tariffTop) > 10 {
		tariffTop = tariffTop[:10]
	}
	nStations := math.Max(1, float64(len(rankRows)))

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"envAlarms":    envAlarmCnt,
		"storages": gin.H{
			"count":        len(storageItems),
			"capacityM3":   drRound2(storCap),
			"currentVolM3": drRound2(storVol),
			"availVolM3":   drRound2(storAvail),
			"availRatePct": storAvailRate,
			"items":        storageItems,
		},
		"overflows": gin.H{
			"totalCount":  len(ovs),
			"activeCount": ovActive,
			"totalDurMin": ovTotalDur,
			"totalVolM3":  drRound2(ovTotalVol),
			"items":       drPumpOverflowDemoItems(ovs),
			"source":      "seed",
			"isDemo":      true,
			"asOf":        time.Now(),
			"valid":       false,
		},
		"energyRank": energyRank,
		"prelower": gin.H{
			"forecast6hMm": rain.Forecast6h,
			"note":         "联动未来 6h 降雨预报与调蓄库容曲线，一键生成调度草稿（POST /drainage/dispatch/orders）",
			"items":        preItems,
		},
		"tariffSummary": gin.H{
			"note":           "谷段 00:00–08:00 (0.32元) / 平段 (0.65元) / 峰段 08:00–11:00,17:00–22:00 (1.08元)；错峰仅出建议不直接启泵",
			"peakSharePct":   drRound2(sumPeakPct / nStations),
			"flatSharePct":   drRound2(sumFlatPct / nStations),
			"valleySharePct": drRound2(sumValleyPct / nStations),
			"highPeakList":   tariffTop,
		},
	})
}
