package handler

// ext_rural.go 农污板块 T25 第 3 批扩展（不改 ext_drainage.go）。
// 覆盖缺口：R01（正常运行率与地方标准达标率）、R02（离线时长与零电量停机）、R03（运维单位三率）、
//           R04（关键站视频与满溢/离岗事件）、R05（72h 进出水过程曲线）、R06（故障响应/修复时效）。
// 数据权限：严格按 mw.Get(c).PlantIDs 过滤。
// 第 0 批衔接：ruralReadSeries 只读既有 ext 种子，缺测保留空值；真实点位适配另行接入。

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"sort"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/rural")
		g.GET("/overview", h.ruralT25Overview)
		g.GET("/geo", h.ruralT25Geo)
		g.GET("/vendors", h.ruralT25Vendors)
		g.GET("/stations/:id/detail", h.ruralT25StationDetail)
		g.GET("/stations/:id/series", h.ruralT25StationSeries)
		g.GET("/stations/:id/video", h.ruralT25StationVideo)
		g.GET("/faults/sla", h.ruralT26FaultsSLA)
		ruralT25Migrate(h)
	})
}

func ruralPlantScope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	ids := mw.Get(c).PlantIDs
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ?", ids)
	}
}

func ruralRound(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// ---------------- R01-R05 扩展数据表（5 张表） ----------------

// RuralRunStat R01/R02 农污站近 30 日运行天数、执行地方标准、心跳离线时长与日电量
type RuralRunStat struct {
	model.Base
	StationID     uint      `gorm:"uniqueIndex" json:"stationId"`
	PlantID       uint      `gorm:"index" json:"plantId"`
	StatMonth     string    `gorm:"size:7" json:"statMonth"`
	ExpectedDays  int       `json:"expectedDays"`
	NormalDays    int       `json:"normalDays"`
	StdLevel      string    `gorm:"size:16" json:"stdLevel"` // DB32-1A|DB32-1B|DB32-2
	CodLimit      float64   `json:"codLimit"`
	Nh3Limit      float64   `json:"nh3Limit"`
	TpLimit       float64   `json:"tpLimit"`
	LastHeartbeat time.Time `json:"lastHeartbeat"`
	OfflineHours  float64   `json:"offlineHours"`
	DailyKwh      float64   `json:"dailyKwh"`
	ZeroPowerDays int       `json:"zeroPowerDays"`
	PowerAnomaly  bool      `json:"powerAnomaly"` // 连续 >=2 天零电量视为疑似停机
}

func (RuralRunStat) TableName() string { return "rural_run_stats" }

// RuralVendorContract R03 农污外委运维合同目标与巡检打卡统计
type RuralVendorContract struct {
	model.Base
	PlantID           uint    `gorm:"index" json:"plantId"`
	Vendor            string  `gorm:"size:32;index" json:"vendor"`
	ContractNo        string  `gorm:"size:48" json:"contractNo"`
	TargetRunRate     float64 `json:"targetRunRate"`     // 合同目标正常运行率 %
	TargetPassRate    float64 `json:"targetPassRate"`    // 合同目标出水达标率 %
	TargetInspectRate float64 `json:"targetInspectRate"` // 合同目标巡检到位率 %
	InspectPlanned    int     `json:"inspectPlanned"`    // 应巡检站次
	InspectDone       int     `json:"inspectDone"`       // 实际打卡站次
}

func (RuralVendorContract) TableName() string { return "rural_vendor_contracts" }

// RuralCamera R04 农污关键站视频通道
type RuralCamera struct {
	model.Base
	StationID uint   `gorm:"uniqueIndex" json:"stationId"`
	PlantID   uint   `gorm:"index" json:"plantId"`
	Code      string `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string `gorm:"size:64" json:"name"`
	Online    bool   `json:"online"`
	StreamURL string `gorm:"size:255" json:"streamUrl"`
}

func (RuralCamera) TableName() string { return "rural_cameras" }

// RuralVideoEvent R04 农污视频识别事件（满溢/运维离岗/围栏闯入）
type RuralVideoEvent struct {
	model.Base
	CameraID   uint      `gorm:"index" json:"cameraId"`
	StationID  uint      `gorm:"index" json:"stationId"`
	PlantID    uint      `gorm:"index" json:"plantId"`
	Kind       string    `gorm:"size:24" json:"kind"` // 满溢|运维离岗|围栏闯入
	Level      int       `json:"level"`               // 1|2|3
	Confidence float64   `json:"confidence"`
	BBox       string    `gorm:"size:64" json:"bbox"`
	Status     string    `gorm:"size:16" json:"status"` // pending|confirmed|false
	OccurredAt time.Time `json:"occurredAt"`
}

func (RuralVideoEvent) TableName() string { return "rural_video_events" }

// RuralTelemetry R05 农污站 72h 进出水过程与日电量种子
type RuralTelemetry struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	StationID uint      `gorm:"index:idx_rtel,priority:1" json:"stationId"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	TS        time.Time `gorm:"index:idx_rtel,priority:2" json:"ts"`
	FlowM3h   float64   `json:"flowM3h"`
	CodOut    float64   `json:"codOut"`
	Nh3Out    float64   `json:"nh3Out"`
	TpOut     float64   `json:"tpOut"`
	KwhHour   float64   `json:"kwhHour"`
	Q         int       `json:"q"` // 0正常 1缺测 6故障
}

func (RuralTelemetry) TableName() string { return "rural_telemetries" }

var ruralT25Models = []any{
	&RuralRunStat{}, &RuralVendorContract{}, &RuralCamera{}, &RuralVideoEvent{}, &RuralTelemetry{},
}

// ruralStdByCapacity 按 DB32/3462-2020 规模档匹配执行地方排放标准
func ruralStdByCapacity(cap float64) (level string, cod, nh3, tp float64) {
	if cap >= 50 {
		return "DB32-1A", 50, 5, 0.5
	}
	if cap >= 20 {
		return "DB32-1B", 60, 8, 1.5
	}
	return "DB32-2", 100, 15, 3.0
}

func ruralT25Migrate(h *H) {
	if err := h.DB.AutoMigrate(ruralT25Models...); err != nil {
		log.Printf("[rural-t25] automigrate: %v", err)
		return
	}
	var stN int64
	h.DB.Model(&model.RuralStation{}).Count(&stN)
	if stN == 0 {
		return
	}
	if err := ruralT25Seed(h.DB); err != nil {
		log.Printf("[rural-t25] seed: %v", err)
	}
}

func ruralT25Seed(db *gorm.DB) error {
	var stations []model.RuralStation
	db.Order("id").Find(&stations)
	if len(stations) == 0 {
		return nil
	}
	r := rand.New(rand.NewSource(20261211))
	now := time.Now()
	month := now.Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. RuralRunStat
		var cnt int64
		tx.Model(&RuralRunStat{}).Count(&cnt)
		if cnt == 0 {
			stats := make([]RuralRunStat, 0, len(stations))
			for i, st := range stations {
				lvl, codL, nh3L, tpL := ruralStdByCapacity(st.Capacity)
				expDays := 30
				normDays := 28 + i%3
				if normDays > expDays {
					normDays = expDays
				}
				hb := now.Add(-time.Duration(i%5) * time.Minute)
				offH := 0.0
				dailyKwh := ruralRound(math.Max(4.5, st.Capacity*0.72*(0.85+r.Float64()*0.3)), 1)
				zeroDays := 0
				switch st.Status {
				case "offline":
					offH = ruralRound(4+float64(i%9)*7.5, 1)
					hb = now.Add(-time.Duration(offH * float64(time.Hour)))
					normDays = 20 + i%7
					if offH > 24 {
						zeroDays = 2 + i%3
						dailyKwh = 0
					}
				case "fault":
					normDays = 18 + i%6
					if i%2 == 0 {
						zeroDays = 2
						dailyKwh = 0
					}
				default:
					// 少数状态仍为 running 但电表连续 0 电量，体现 R02 异常识别价值
					if i%47 == 0 {
						zeroDays = 3
						dailyKwh = 0
					}
				}
				stats = append(stats, RuralRunStat{
					StationID: st.ID, PlantID: st.PlantID, StatMonth: month,
					ExpectedDays: expDays, NormalDays: normDays,
					StdLevel: lvl, CodLimit: codL, Nh3Limit: nh3L, TpLimit: tpL,
					LastHeartbeat: hb, OfflineHours: offH,
					DailyKwh: dailyKwh, ZeroPowerDays: zeroDays, PowerAnomaly: zeroDays >= 2,
				})
			}
			if err := tx.CreateInBatches(&stats, 200).Error; err != nil {
				return err
			}
		}

		// 2. RuralVendorContract
		tx.Model(&RuralVendorContract{}).Count(&cnt)
		if cnt == 0 {
			type key struct {
				pid uint
				v   string
			}
			groupCnt := map[key]int{}
			var order []key
			for _, st := range stations {
				k := key{pid: st.PlantID, v: drVendorOf(st.Town)}
				if groupCnt[k] == 0 {
					order = append(order, k)
				}
				groupCnt[k]++
			}
			var cons []RuralVendorContract
			for i, k := range order {
				planned := groupCnt[k] * 4
				done := int(float64(planned) * (0.91 + float64(i%4)*0.025))
				if done > planned {
					done = planned
				}
				cons = append(cons, RuralVendorContract{
					PlantID: k.pid, Vendor: k.v,
					ContractNo:        fmt.Sprintf("NW-HT-%d-%02d", k.pid, i+1),
					TargetRunRate:     95.0,
					TargetPassRate:    92.0,
					TargetInspectRate: 95.0,
					InspectPlanned:    planned,
					InspectDone:       done,
				})
			}
			if len(cons) > 0 {
				if err := tx.CreateInBatches(&cons, 100).Error; err != nil {
					return err
				}
			}
		}

		// 3. RuralCamera & RuralVideoEvent（按处理规模挑选关键站点布设视频）
		tx.Model(&RuralCamera{}).Count(&cnt)
		if cnt == 0 {
			byPlant := map[uint][]model.RuralStation{}
			for _, st := range stations {
				byPlant[st.PlantID] = append(byPlant[st.PlantID], st)
			}
			var cams []RuralCamera
			cIdx := 0
			for _, list := range byPlant {
				sort.Slice(list, func(i, j int) bool { return list[i].Capacity > list[j].Capacity })
				limit := min(8, len(list))
				for i := 0; i < limit; i++ {
					st := list[i]
					cIdx++
					online := st.Status != "offline" && cIdx%14 != 0
					cams = append(cams, RuralCamera{
						StationID: st.ID, PlantID: st.PlantID,
						Code:   fmt.Sprintf("NW-CAM-%03d", cIdx),
						Name:   st.Name + "站点全景",
						Online: online,
					})
				}
			}
			if len(cams) > 0 {
				if err := tx.CreateInBatches(&cams, 100).Error; err != nil {
					return err
				}
				var evCnt int64
				tx.Model(&RuralVideoEvent{}).Count(&evCnt)
				if evCnt == 0 {
					var evs []RuralVideoEvent
					kinds := []string{"满溢", "运维离岗", "围栏闯入"}
					for i, cm := range cams {
						if i%3 != 0 && cm.Online {
							continue
						}
						st := "pending"
						if i%2 == 1 {
							st = "confirmed"
						}
						evs = append(evs, RuralVideoEvent{
							CameraID: cm.ID, StationID: cm.StationID, PlantID: cm.PlantID,
							Kind: kinds[i%len(kinds)], Level: 1 + i%2,
							Confidence: ruralRound(0.84+r.Float64()*0.13, 2),
							BBox:       "[0.24,0.32,0.36,0.42]",
							Status:     st,
							OccurredAt: now.Add(-time.Duration(2+i*5) * time.Hour),
						})
					}
					if len(evs) > 0 {
						if err := tx.CreateInBatches(&evs, 100).Error; err != nil {
							return err
						}
					}
				}
			}
		}

		// 4. RuralTelemetry（一次性为前 40 座重点站落库固定 72h 演示样本；读取层不补点、不续写）
		tx.Model(&RuralTelemetry{}).Count(&cnt)
		if cnt == 0 {
			limit := min(40, len(stations))
			end := now.Truncate(time.Hour)
			rows := make([]RuralTelemetry, 0, limit*72)
			for i := 0; i < limit; i++ {
				st := stations[i]
				_, codL, nh3L, tpL := ruralStdByCapacity(st.Capacity)
				for h := 71; h >= 0; h-- {
					t := end.Add(-time.Duration(h) * time.Hour)
					fl, cod, nh3, tp, kwh, q := ruralSynthPoint(st, codL, nh3L, tpL, t)
					rows = append(rows, RuralTelemetry{
						StationID: st.ID, PlantID: st.PlantID, TS: t,
						FlowM3h: fl, CodOut: cod, Nh3Out: nh3, TpOut: tp, KwhHour: kwh, Q: q,
					})
				}
			}
			if len(rows) > 0 {
				if err := tx.CreateInBatches(&rows, 400).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func ruralSynthPoint(st model.RuralStation, codL, nh3L, tpL float64, t time.Time) (flow, cod, nh3, tp, kwh float64, q int) {
	if st.Status == "offline" {
		return 0, 0, 0, 0, 0, 1
	}
	hi := uint64(supHourIdx(t))
	f := supCurve[t.Hour()]
	baseFlow := math.Max(0.2, st.Capacity/24*(st.LoadRate/100))
	flow = ruralRound(baseFlow*f*(1+0.08*supNoise(uint64(st.ID)*23+1, hi)), 2)
	scale := 0.55
	if !st.Compliant {
		scale = 1.12
	}
	cod = ruralRound(math.Max(12, codL*scale*(1+0.12*supNoise(uint64(st.ID)*23+2, hi))), 1)
	nh3 = ruralRound(math.Max(0.6, nh3L*scale*(1+0.15*supNoise(uint64(st.ID)*23+3, hi))), 2)
	tp = ruralRound(math.Max(0.12, tpL*scale*(1+0.12*supNoise(uint64(st.ID)*23+4, hi))), 2)
	kwh = ruralRound(math.Max(0.1, flow*0.95*(1+0.05*supNoise(uint64(st.ID)*23+5, hi))), 2)
	if st.Status == "fault" {
		kwh = 0
		q = 6
	}
	return
}

// ruralReadSeries R05 只读固定量的表内种子；缺行、Q 异常和过期数据都不合成、不插值。
func (h *H) ruralReadSeries(st model.RuralStation) ([]gin.H, string) {
	var rows []RuralTelemetry
	h.DB.Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Order("ts desc").Limit(72).Find(&rows)
	byHour := map[int64]RuralTelemetry{}
	for _, row := range rows {
		byHour[row.TS.Truncate(time.Hour).UnixMilli()] = row
	}
	end := time.Now().UTC().Truncate(time.Hour)
	if len(rows) > 0 {
		end = rows[0].TS.Truncate(time.Hour)
	}
	out := make([]gin.H, 0, 72)
	for i := 71; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		r, exists := byHour[t.UnixMilli()]
		point := gin.H{"ts": t.UnixMilli(), "flow": nil, "cod": nil, "nh3": nil, "tp": nil, "kwh": nil, "q": 1}
		meta := ruralDataMeta("ext_seed", time.Time{}, 0)
		if exists {
			meta = ruralDataMeta("ext_seed", r.TS, 72*time.Hour)
			point["q"] = r.Q
			if r.Q != 0 {
				meta["quality"] = "missing"
			}
			if meta["quality"] == "good" {
				point["flow"], point["cod"], point["nh3"], point["tp"], point["kwh"] = r.FlowM3h, r.CodOut, r.Nh3Out, r.TpOut, r.KwhHour
			}
		}
		out = append(out, ruralAttachMeta(point, meta))
	}
	return out, "ext_seed"
}

// ---------------- 接口实现 ----------------

// 1. GET /rural/overview：R01 正常运行率与地方标准达标率 + R02 离线/电量 + R04 视频 + R06 修复时效
func (h *H) ruralT25Overview(c *gin.Context) {
	sc := ruralPlantScope(c)
	var stations []model.RuralStation
	h.DB.Scopes(sc).Order("id").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Find(&stats)
	statByID := map[uint]RuralRunStat{}
	statAt := time.Time{}
	for _, s := range stats {
		statByID[s.StationID] = s
		if !s.LastHeartbeat.IsZero() {
			statAt = ruralOldestTime(statAt, s.LastHeartbeat)
		}
	}
	statCount := 0
	for _, station := range stations {
		if stat, ok := statByID[station.ID]; ok && !stat.LastHeartbeat.IsZero() {
			statCount++
		}
	}
	runComplete := len(stations) > 0 && statCount == len(stations)

	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Find(&faults)
	}
	var cams []RuralCamera
	h.DB.Scopes(sc).Find(&cams)
	faultAt, cameraAt := time.Time{}, time.Time{}
	for _, fault := range faults {
		for _, at := range []time.Time{fault.ReportedAt, ruralTimeValue(fault.RespondedAt), ruralTimeValue(fault.FixedAt)} {
			if at.After(faultAt) {
				faultAt = at
			}
		}
	}
	for _, camera := range cams {
		if camera.UpdatedAt.After(cameraAt) {
			cameraAt = camera.UpdatedAt
		}
	}
	overviewAt := statAt
	statSource := "ext_seed"
	for _, station := range stations {
		if _, ok := statByID[station.ID]; !ok {
			statSource = "推算"
			overviewAt = ruralOldestTime(overviewAt, station.UpdatedAt)
		}
	}
	statMeta := ruralDataMeta(statSource, overviewAt, 15*time.Minute)
	if !runComplete {
		statMeta["quality"] = "missing"
	}
	faultMeta := ruralDataMeta("推算", faultAt, 90*24*time.Hour)
	cameraMeta := ruralDataMeta("ext_seed", cameraAt, 15*time.Minute)
	var evs []RuralVideoEvent
	if h.DB.Migrator().HasTable(&RuralVideoEvent{}) {
		h.DB.Scopes(sc).Find(&evs)
	}
	eventAt, pendingEventN := time.Time{}, 0
	for _, event := range evs {
		if event.Status == "pending" {
			pendingEventN++
		}
		if event.OccurredAt.After(eventAt) {
			eventAt = event.OccurredAt
		}
	}

	type townAgg struct {
		Town         string  `json:"town"`
		Total        int     `json:"total"`
		Running      int     `json:"running"`
		Offline      int     `json:"offline"`
		Fault        int     `json:"fault"`
		Compliant    int     `json:"compliant"`
		PowerAnom    int     `json:"powerAnomaly"`
		ExpDays      int     `json:"-"`
		NormDays     int     `json:"-"`
		FixSumH      float64 `json:"-"`
		FixCount     int     `json:"-"`
		MissingStats int     `json:"-"`
		RunRate      any     `json:"runRate"`
		PassRate     float64 `json:"passRate"`
		AvgFixH      any     `json:"avgFixH"`
	}
	townMap := map[string]*townAgg{}
	var townOrder []string
	stTown := map[uint]string{}

	type stdAgg struct {
		Level     string `json:"level"`
		Rule      string `json:"rule"`
		Total     int    `json:"total"`
		Compliant int    `json:"compliant"`
		PassRate  any    `json:"passRate"`
	}
	stdRule := map[string]string{
		"DB32-1A": "COD≤50 · NH₃-N≤5 · TP≤0.5",
		"DB32-1B": "COD≤60 · NH₃-N≤8 · TP≤1.5",
		"DB32-2":  "COD≤100 · NH₃-N≤15 · TP≤3.0",
	}
	stdMap := map[string]*stdAgg{}
	for _, lv := range []string{"DB32-1A", "DB32-1B", "DB32-2"} {
		stdMap[lv] = &stdAgg{Level: lv, Rule: stdRule[lv]}
	}

	var totExp, totNorm, onlineN, runN, offN, off24N, faultN, compN, pwrAnomN, hhSum int
	var capSum, loadSum float64
	offlineList := []gin.H{}
	powerList := []gin.H{}

	for _, st := range stations {
		stTown[st.ID] = st.Town
		ta := townMap[st.Town]
		if ta == nil {
			ta = &townAgg{Town: st.Town}
			townMap[st.Town] = ta
			townOrder = append(townOrder, st.Town)
		}
		ta.Total++
		hhSum += st.Households
		capSum += st.Capacity
		loadSum += st.LoadRate
		switch st.Status {
		case "running":
			runN++
			onlineN++
			ta.Running++
		case "offline":
			offN++
			ta.Offline++
		case "fault":
			faultN++
			onlineN++
			ta.Fault++
		}
		if st.Compliant {
			compN++
			ta.Compliant++
		}

		rs, ok := statByID[st.ID]
		stdLevel := rs.StdLevel
		if !ok || rs.LastHeartbeat.IsZero() {
			stdLevel, _, _, _ = ruralStdByCapacity(st.Capacity)
			ta.MissingStats++
		} else {
			totExp += rs.ExpectedDays
			totNorm += rs.NormalDays
			ta.ExpDays += rs.ExpectedDays
			ta.NormDays += rs.NormalDays
		}

		if sa := stdMap[stdLevel]; sa != nil {
			sa.Total++
			if st.Compliant {
				sa.Compliant++
			}
		}
		if ok && !rs.LastHeartbeat.IsZero() && rs.OfflineHours > 24 {
			off24N++
		}
		if ok && !rs.LastHeartbeat.IsZero() && rs.OfflineHours > 0 {
			offlineList = append(offlineList, ruralAttachMeta(gin.H{
				"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": st.Status,
				"offlineHours": rs.OfflineHours, "zeroPowerDays": rs.ZeroPowerDays, "lng": st.Lng, "lat": st.Lat,
			}, ruralDataMeta("ext_seed", rs.LastHeartbeat, 15*time.Minute)))
		}
		if ok && !rs.LastHeartbeat.IsZero() && rs.PowerAnomaly {
			pwrAnomN++
			ta.PowerAnom++
			powerList = append(powerList, ruralAttachMeta(gin.H{
				"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": st.Status,
				"dailyKwh": rs.DailyKwh, "zeroPowerDays": rs.ZeroPowerDays, "offlineHours": rs.OfflineHours,
				"lng": st.Lng, "lat": st.Lat,
			}, ruralDataMeta("ext_seed", rs.LastHeartbeat, 15*time.Minute)))
		}
	}

	sort.Slice(offlineList, func(i, j int) bool {
		return offlineList[i]["offlineHours"].(float64) > offlineList[j]["offlineHours"].(float64)
	})
	if len(offlineList) > 10 {
		offlineList = offlineList[:10]
	}
	sort.Slice(powerList, func(i, j int) bool {
		return powerList[i]["zeroPowerDays"].(int) > powerList[j]["zeroPowerDays"].(int)
	})
	if len(powerList) > 10 {
		powerList = powerList[:10]
	}

	var fOpen, fRespN, fFixN, fFix24N, fOver48N int
	var sumRespH, sumFixH float64
	for _, f := range faults {
		if f.FixedAt == nil {
			fOpen++
		}
		if f.RespondedAt != nil {
			sumRespH += f.RespondedAt.Sub(f.ReportedAt).Hours()
			fRespN++
		}
		if f.FixedAt != nil {
			h := f.FixedAt.Sub(f.ReportedAt).Hours()
			sumFixH += h
			fFixN++
			if h <= 24 {
				fFix24N++
			}
			if h > 48 {
				fOver48N++
			}
			if ta := townMap[stTown[f.StationID]]; ta != nil {
				ta.FixSumH += h
				ta.FixCount++
			}
		} else if time.Since(f.ReportedAt).Hours() > 48 {
			fOver48N++
		}
	}

	towns := make([]gin.H, 0, len(townOrder))
	for _, t := range townOrder {
		ta := townMap[t]
		if ta.ExpDays > 0 {
			ta.RunRate = ruralRound(float64(ta.NormDays)/float64(ta.ExpDays)*100, 1)
		}
		if ta.Total > 0 {
			ta.PassRate = ruralRound(float64(ta.Compliant)/float64(ta.Total)*100, 1)
		}
		if ta.FixCount > 0 {
			ta.AvgFixH = ruralRound(ta.FixSumH/float64(ta.FixCount), 1)
		} else {
			ta.AvgFixH = nil
		}
		townMeta := ruralDataMeta("推算", overviewAt, 15*time.Minute)
		if ta.MissingStats > 0 {
			townMeta["quality"] = "missing"
		}
		runMeta := townMeta
		if ta.MissingStats > 0 {
			runMeta = ruralDataMeta("ext_seed", time.Time{}, 0)
		}
		if ta.MissingStats > 0 || ta.ExpDays == 0 {
			ta.RunRate = nil
			runMeta = ruralDataMeta("推算", time.Time{}, 0)
		}
		fixMeta := ruralDataMeta("推算", faultAt, 90*24*time.Hour)
		if ta.FixCount == 0 {
			fixMeta = ruralDataMeta("推算", time.Time{}, 0)
		}
		towns = append(towns, ruralAttachMeta(gin.H{
			"town": ta.Town, "total": ta.Total, "running": ta.Running, "offline": ta.Offline, "fault": ta.Fault,
			"compliant": ta.Compliant, "powerAnomaly": ta.PowerAnom, "runRate": ta.RunRate, "passRate": ta.PassRate, "avgFixH": ta.AvgFixH,
			"runMeta": runMeta, "fixMeta": fixMeta,
		}, townMeta))
	}
	sort.Slice(towns, func(i, j int) bool { return towns[i]["total"].(int) > towns[j]["total"].(int) })

	byStd := []gin.H{}
	for _, lv := range []string{"DB32-1A", "DB32-1B", "DB32-2"} {
		sa := stdMap[lv]
		if sa.Total > 0 {
			sa.PassRate = ruralRound(float64(sa.Compliant)/float64(sa.Total)*100, 1)
		} else {
			sa.PassRate = nil
		}
		passMeta := ruralDataMeta("推算", overviewAt, 15*time.Minute)
		if sa.Total == 0 {
			passMeta = ruralDataMeta("推算", time.Time{}, 0)
		}
		byStd = append(byStd, ruralAttachMeta(gin.H{
			"level": sa.Level, "rule": sa.Rule, "total": sa.Total, "compliant": sa.Compliant, "passRate": sa.PassRate,
			"passMeta": passMeta,
		}, ruralDataMeta("推算", overviewAt, 15*time.Minute)))
	}

	camOnline := 0
	for _, cm := range cams {
		if cm.Online {
			camOnline++
		}
	}

	nTot := float64(len(stations))
	var normalRunRate any
	if totExp > 0 {
		normalRunRate = ruralRound(float64(totNorm)/float64(totExp)*100, 1)
	}
	var avgRespH, avgFixH, fix24Rate any
	if fRespN > 0 {
		avgRespH = ruralRound(sumRespH/float64(fRespN), 1)
	}
	if fFixN > 0 {
		avgFixH = ruralRound(sumFixH/float64(fFixN), 1)
		fix24Rate = ruralRound(float64(fFix24N)/float64(fFixN)*100, 1)
	}
	var camRate any
	if len(cams) > 0 {
		camRate = ruralRound(float64(camOnline)/float64(len(cams))*100, 1)
	}
	var avgLoad any
	if nTot > 0 {
		avgLoad = ruralRound(loadSum/nTot, 1)
	}
	instantRunRate := any(nil)
	compliantRate := any(nil)
	overallOnlineRate := any(nil)
	if nTot > 0 {
		instantRunRate = ruralRound(float64(runN)/nTot*100, 1)
		compliantRate = ruralRound(float64(compN)/nTot*100, 1)
		overallOnlineRate = ruralRound(float64(onlineN)/nTot*100, 1)
	}
	kpi := gin.H{
		"total": len(stations), "capacity": ruralRound(capSum, 0), "households": hhSum, "avgLoad": avgLoad,
		"runningCount": runN, "instantRunRate": instantRunRate, "normalRunRate": normalRunRate,
		"normalDays": totNorm, "expectedDays": totExp, "compliantCount": compN, "compliantRate": compliantRate,
		"onlineCount": onlineN, "onlineRate": overallOnlineRate, "offlineCount": offN, "offlineOver24h": off24N,
		"faultCount": faultN, "powerAnomalyCount": pwrAnomN, "cameraTotal": len(cams), "cameraOnline": camOnline,
		"cameraOnlineRate": camRate, "videoPendingEvents": len(evs), "faultTotal": len(faults),
		"faultOpen": fOpen, "avgRespH": avgRespH, "avgFixH": avgFixH,
		"fix24hRate": fix24Rate, "overdue48hCount": fOver48N,
	}
	statFields := gin.H{}
	for _, key := range []string{"total", "capacity", "households", "avgLoad", "runningCount", "instantRunRate", "normalRunRate", "normalDays", "expectedDays", "compliantCount", "compliantRate", "onlineCount", "onlineRate", "offlineCount", "offlineOver24h", "faultCount", "powerAnomalyCount"} {
		statFields[key] = kpi[key]
	}
	_, statKpiMeta := ruralStatisticMeta(statFields, "推算", overviewAt, len(stations) > 0)
	if !runComplete {
		for _, key := range []string{"normalRunRate", "normalDays", "expectedDays", "offlineCount", "offlineOver24h", "powerAnomalyCount"} {
			statKpiMeta[key] = ruralDataMeta("ext_seed", time.Time{}, 0)
			kpi[key] = nil
		}
	}
	faultFields := gin.H{"faultTotal": kpi["faultTotal"], "faultOpen": kpi["faultOpen"], "avgRespH": avgRespH, "avgFixH": avgFixH, "fix24hRate": fix24Rate, "overdue48hCount": kpi["overdue48hCount"]}
	_, faultKpiMeta := ruralStatisticMeta(faultFields, "推算", faultAt, len(faults) > 0)
	videoFields := gin.H{"cameraTotal": kpi["cameraTotal"], "cameraOnline": kpi["cameraOnline"], "cameraOnlineRate": camRate}
	_, videoKpiMeta := ruralStatisticMeta(videoFields, "ext_seed", cameraAt, len(cams) > 0)
	eventFields := gin.H{"videoPendingEvents": pendingEventN}
	_, eventKpiMeta := ruralStatisticMeta(eventFields, "ext_seed", eventAt, len(evs) > 0)
	kpiMeta := gin.H{}
	for key, meta := range statKpiMeta {
		kpiMeta[key] = meta
	}
	for key, meta := range faultKpiMeta {
		kpiMeta[key] = meta
	}
	for key, meta := range videoKpiMeta {
		kpiMeta[key] = meta
	}
	for key, meta := range eventKpiMeta {
		kpiMeta[key] = meta
	}
	kpi["videoPendingEvents"] = pendingEventN
	for key, value := range kpiMeta {
		if value.(gin.H)["quality"] == "missing" {
			kpi[key] = nil
		}
	}

	resp.OK(c, gin.H{
		"kpi": kpi, "kpiMeta": kpiMeta,
		"byStd":      byStd,
		"towns":      towns,
		"offlineTop": offlineList,
		"powerTop":   powerList,
		"caliber":    "正常运行率=近30日正常运行天数÷应运行天数；达标率按 DB32/3462-2020 分档判定；连续≥2日0电量视为疑似停机",
		"dataMeta":   statMeta, "faultMeta": faultMeta, "videoMeta": cameraMeta,
		"eventMeta": ruralDataMeta("ext_seed", eventAt, 7*24*time.Hour),
	})
}

// 2. GET /rural/geo：全量农污站点与离线/电量/视频属性（供 Map3D 三态着色）
func (h *H) ruralT25Geo(c *gin.Context) {
	sc := ruralPlantScope(c)
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, lng, lat, status, compliant, name, code, town, capacity, updated_at").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, offline_hours, daily_kwh, zero_power_days, power_anomaly, std_level, last_heartbeat").Find(&stats)
	statMap := map[uint]RuralRunStat{}
	for _, s := range stats {
		statMap[s.StationID] = s
	}
	var cams []RuralCamera
	h.DB.Scopes(sc).Select("station_id, online").Find(&cams)
	camMap := map[uint]bool{}
	for _, cm := range cams {
		camMap[cm.StationID] = cm.Online
	}
	var evs []RuralVideoEvent
	h.DB.Scopes(sc).Select("station_id").Where("status = ?", "pending").Find(&evs)
	evCnt := map[uint]int{}
	for _, ev := range evs {
		evCnt[ev.StationID]++
	}

	out := make([]gin.H, 0, len(stations))
	for _, st := range stations {
		rs, hasStat := statMap[st.ID]
		camOn, hasCam := camMap[st.ID]
		metaAt := rs.LastHeartbeat
		if metaAt.IsZero() && !hasStat {
			metaAt = st.UpdatedAt
		}
		meta := ruralDataMeta("ext_seed", metaAt, 15*time.Minute)
		offlineHours, dailyKwh, zeroDays, powerAnom, stdLevel := any(rs.OfflineHours), any(rs.DailyKwh), any(rs.ZeroPowerDays), any(rs.PowerAnomaly), any(rs.StdLevel)
		if !hasStat || rs.LastHeartbeat.IsZero() {
			offlineHours, dailyKwh, zeroDays, powerAnom, stdLevel = nil, nil, nil, nil, nil
			meta = ruralDataMeta("ext_seed", time.Time{}, 0)
		}
		out = append(out, ruralAttachMeta(gin.H{
			"id": st.ID, "lng": st.Lng, "lat": st.Lat, "st": st.Status, "comp": st.Compliant,
			"name": st.Name, "code": st.Code, "town": st.Town, "cap": st.Capacity,
			"offlineH": offlineHours, "dailyKwh": dailyKwh, "zeroDays": zeroDays,
			"powerAnom": powerAnom, "stdLevel": stdLevel,
			"hasCam": hasCam, "camOn": camOn, "camPend": evCnt[st.ID],
		}, meta))
	}
	resp.OK(c, out)
}

// 3. GET /rural/vendors：R03 运维单位合同三率（正常运行率 / 出水达标率 / 巡检到位率）
func (h *H) ruralT25Vendors(c *gin.Context) {
	sc := ruralPlantScope(c)
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, town, status, compliant, updated_at").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, expected_days, normal_days, power_anomaly, last_heartbeat").Find(&stats)
	statMap := map[uint]RuralRunStat{}
	for _, s := range stats {
		statMap[s.StationID] = s
	}
	var cons []RuralVendorContract
	h.DB.Scopes(sc).Find(&cons)
	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Find(&faults)
	}
	var samples []DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(sc).Select("station_id, pass, sampled_at").Find(&samples)
	}

	type agg struct {
		Vendor                                string
		Towns                                 map[string]bool
		Stations                              int
		ExpDays                               int
		NormDays                              int
		CompStations                          int
		Samples                               int
		SamplePass                            int
		Online                                int
		PowerAnom                             int
		InspectPlan                           int
		InspectDone                           int
		TargetRun                             float64
		TargetPass                            float64
		TargetInspect                         float64
		Faults                                int
		OpenFaults                            int
		RespH, FixH                           float64
		NResp, NFix                           int
		Contracts                             int
		MissingStats                          int
		RunAt, StationAt, InspectAt, SampleAt time.Time
	}
	m := map[string]*agg{}
	vOf := map[uint]string{}
	ensure := func(v string) *agg {
		if m[v] == nil {
			m[v] = &agg{Vendor: v, Towns: map[string]bool{}, TargetRun: 95, TargetPass: 92, TargetInspect: 95}
		}
		return m[v]
	}

	for _, st := range stations {
		v := drVendorOf(st.Town)
		vOf[st.ID] = v
		a := ensure(v)
		a.Stations++
		a.StationAt = ruralOldestTime(a.StationAt, st.UpdatedAt)
		a.Towns[st.Town] = true
		if st.Status != "offline" {
			a.Online++
		}
		if st.Compliant {
			a.CompStations++
		}
		rs, ok := statMap[st.ID]
		if ok && !rs.LastHeartbeat.IsZero() {
			a.RunAt = ruralOldestTime(a.RunAt, rs.LastHeartbeat)
			a.ExpDays += rs.ExpectedDays
			a.NormDays += rs.NormalDays
			if rs.PowerAnomaly {
				a.PowerAnom++
			}
		} else {
			a.MissingStats++
		}
	}
	for _, ct := range cons {
		a := ensure(ct.Vendor)
		a.InspectAt = ruralOldestTime(a.InspectAt, ct.UpdatedAt)
		a.InspectPlan += ct.InspectPlanned
		a.InspectDone += ct.InspectDone
		a.TargetRun = ct.TargetRunRate
		a.TargetPass = ct.TargetPassRate
		a.TargetInspect = ct.TargetInspectRate
		a.Contracts++
	}
	for _, s := range samples {
		if v := vOf[s.StationID]; v != "" {
			a := ensure(v)
			a.SampleAt = ruralOldestTime(a.SampleAt, s.SampledAt)
			a.Samples++
			if s.Pass {
				a.SamplePass++
			}
		}
	}
	faultAtByVendor := map[string]time.Time{}
	for _, f := range faults {
		if a := m[f.Vendor]; a != nil {
			at := f.ReportedAt
			if f.FixedAt != nil && f.FixedAt.After(at) {
				at = *f.FixedAt
			}
			if f.RespondedAt != nil && f.RespondedAt.After(at) {
				at = *f.RespondedAt
			}
			if at.After(faultAtByVendor[f.Vendor]) {
				faultAtByVendor[f.Vendor] = at
			}
			a.Faults++
			if f.FixedAt == nil {
				a.OpenFaults++
			}
			if f.RespondedAt != nil {
				a.RespH += f.RespondedAt.Sub(f.ReportedAt).Hours()
				a.NResp++
			}
			if f.FixedAt != nil {
				a.FixH += f.FixedAt.Sub(f.ReportedAt).Hours()
				a.NFix++
			}
		}
	}

	out := []gin.H{}
	for _, a := range m {
		runRate := 0.0
		if a.ExpDays > 0 {
			runRate = float64(a.NormDays) / float64(a.ExpDays) * 100
		}
		// 出水达标率优先结合抽检通过率与站点地方标准达标状态
		passRate := float64(a.CompStations) / math.Max(1, float64(a.Stations)) * 100
		if a.Samples > 0 {
			passRate = float64(a.SamplePass) / float64(a.Samples) * 100
		}
		var inspectRate any
		if a.InspectPlan > 0 {
			inspectRate = ruralRound(float64(a.InspectDone)/float64(a.InspectPlan)*100, 1)
		}
		var allMet any
		if inspectRate != nil && a.Contracts > 0 && a.Stations > 0 {
			allMet = runRate >= a.TargetRun && passRate >= a.TargetPass && inspectRate.(float64) >= a.TargetInspect
		}
		var respH, fixH any
		if a.NResp > 0 {
			respH = ruralRound(a.RespH/float64(a.NResp), 1)
		}
		if a.NFix > 0 {
			fixH = ruralRound(a.FixH/float64(a.NFix), 1)
		}
		var passValue any
		if a.Stations > 0 {
			passValue = ruralRound(passRate, 1)
		}
		var runValue any
		if a.ExpDays > 0 {
			runValue = ruralRound(runRate, 1)
		}
		var onlineRate any
		if a.Stations > 0 {
			onlineRate = ruralRound(float64(a.Online)/float64(a.Stations)*100, 1)
		}
		row := gin.H{
			"vendor":            a.Vendor,
			"towns":             len(a.Towns),
			"stations":          a.Stations,
			"runRate":           runValue,
			"passRate":          passValue,
			"inspectRate":       inspectRate,
			"targetRunRate":     a.TargetRun,
			"targetPassRate":    a.TargetPass,
			"targetInspectRate": a.TargetInspect,
			"inspectDone":       a.InspectDone,
			"inspectPlanned":    a.InspectPlan,
			"allMet":            allMet,
			"onlineRate":        onlineRate,
			"powerAnomaly":      a.PowerAnom,
			"faults":            a.Faults,
			"openFaults":        a.OpenFaults,
			"avgRespH":          respH,
			"avgFixH":           fixH,
			"samples":           a.Samples,
		}
		meta := ruralDataMeta("推算", a.RunAt, 15*time.Minute)
		if a.Stations == 0 || a.MissingStats > 0 {
			meta = ruralDataMeta("ext_seed", time.Time{}, 0)
		}
		metricMeta := gin.H{
			"runRate":     ruralDataMeta("推算", a.RunAt, 15*time.Minute),
			"passRate":    ruralDataMeta("推算", a.StationAt, 15*time.Minute),
			"inspectRate": ruralDataMeta("推算", a.InspectAt, 90*24*time.Hour),
			"avgRespH":    ruralDataMeta("推算", time.Time{}, 0),
			"avgFixH":     ruralDataMeta("推算", time.Time{}, 0),
		}
		if a.Samples > 0 {
			metricMeta["passRate"] = ruralDataMeta("推算", a.SampleAt, 180*24*time.Hour)
		}
		if a.ExpDays == 0 || a.MissingStats > 0 {
			metricMeta["runRate"] = ruralDataMeta("推算", time.Time{}, 0)
		}
		if a.Stations == 0 {
			metricMeta["passRate"] = ruralDataMeta("ext_seed", time.Time{}, 0)
		}
		if a.InspectPlan == 0 {
			metricMeta["inspectRate"] = ruralDataMeta("ext_seed", time.Time{}, 0)
		}
		if a.NResp > 0 {
			metricMeta["avgRespH"] = ruralDataMeta("推算", faultAtByVendor[a.Vendor], 90*24*time.Hour)
		}
		if a.NFix > 0 {
			metricMeta["avgFixH"] = ruralDataMeta("推算", faultAtByVendor[a.Vendor], 90*24*time.Hour)
		}
		row["metricMeta"] = metricMeta
		for key, value := range metricMeta {
			if value.(gin.H)["quality"] == "missing" {
				row[key] = nil
			}
		}
		if a.Contracts == 0 || a.MissingStats > 0 {
			row["allMet"] = nil
		}
		if row["runRate"] == nil || row["passRate"] == nil || row["inspectRate"] == nil {
			row["allMet"] = nil
		}
		if a.Contracts == 0 {
			row["targetRunRate"], row["targetPassRate"], row["targetInspectRate"] = nil, nil, nil
		}
		row["missingStats"] = a.MissingStats
		out = append(out, ruralAttachMeta(row, meta))
	}
	sort.Slice(out, func(i, j int) bool {
		number := func(value any) float64 {
			if n, ok := value.(float64); ok {
				return n
			}
			return 0
		}
		si := number(out[i]["runRate"]) + number(out[i]["passRate"]) + number(out[i]["inspectRate"])
		sj := number(out[j]["runRate"]) + number(out[j]["passRate"]) + number(out[j]["inspectRate"])
		return si > sj
	})
	resp.OK(c, gin.H{
		"list":    out,
		"caliber": "R03 运维合同三率：正常运行率（天数比） / 出水达标率（地方标准） / 巡检到位率（打卡比）；正式考核打分见 /biz/assess",
	})
}

// 4. GET /rural/stations/:id/detail：单站完整详情（运行率、电量、设备、抽检、故障、视频摘要）
func (h *H) ruralT25StationDetail(c *gin.Context) {
	sc := ruralPlantScope(c)
	var st model.RuralStation
	if h.DB.Scopes(sc).Where("id = ?", c.Param("id")).Limit(1).Find(&st); st.ID == 0 {
		resp.Fail(c, 404, "农污站点不存在或无权访问")
		return
	}
	var rs RuralRunStat
	h.DB.Scopes(sc).Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Limit(1).Find(&rs)
	hasRunStat := rs.ID > 0 && !rs.LastHeartbeat.IsZero()
	if rs.ID == 0 {
		rs.StdLevel, rs.CodLimit, rs.Nh3Limit, rs.TpLimit = ruralStdByCapacity(st.Capacity)
	}
	var runPct any
	if hasRunStat && rs.ExpectedDays > 0 {
		runPct = ruralRound(float64(rs.NormalDays)/float64(rs.ExpectedDays)*100, 1)
	}
	runStat := gin.H{"stationId": st.ID, "plantId": st.PlantID, "expectedDays": nil, "normalDays": nil, "stdLevel": rs.StdLevel, "codLimit": rs.CodLimit, "nh3Limit": rs.Nh3Limit, "tpLimit": rs.TpLimit, "lastHeartbeat": nil, "offlineHours": nil, "dailyKwh": nil, "zeroPowerDays": nil, "powerAnomaly": nil}
	if hasRunStat {
		runStat["expectedDays"], runStat["normalDays"] = rs.ExpectedDays, rs.NormalDays
		runStat["lastHeartbeat"], runStat["offlineHours"] = rs.LastHeartbeat, rs.OfflineHours
		runStat["dailyKwh"], runStat["zeroPowerDays"], runStat["powerAnomaly"] = rs.DailyKwh, rs.ZeroPowerDays, rs.PowerAnomaly
	}
	statMeta := ruralDataMeta("ext_seed", rs.LastHeartbeat, 15*time.Minute)
	if !hasRunStat {
		statMeta = ruralDataMeta("ext_seed", time.Time{}, 0)
	}

	var devs []model.Device
	h.DB.Scopes(sc).Where("station_type = ? AND station_id = ?", "rural", st.ID).Order("id").Find(&devs)
	var samples []DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(sc).Where("station_id = ?", st.ID).Order("sampled_at desc").Limit(12).Find(&samples)
	}
	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Where("station_id = ?", st.ID).Order("reported_at desc").Limit(12).Find(&faults)
	}
	var cam RuralCamera
	h.DB.Scopes(sc).Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Limit(1).Find(&cam)
	var camPtr *RuralCamera
	var vPending int64
	if cam.ID > 0 {
		camPtr = &cam
		h.DB.Model(&RuralVideoEvent{}).Scopes(sc).Where("camera_id = ? AND plant_id = ? AND status = ?", cam.ID, st.PlantID, "pending").Count(&vPending)
	}

	resp.OK(c, gin.H{
		"station": st, "vendor": drVendorOf(st.Town),
		"runStat": ruralAttachMeta(runStat, statMeta), "normalRunPct": runPct,
		"devices":      devs,
		"samples":      samples,
		"faults":       faults,
		"camera":       camPtr,
		"videoPending": vPending,
		"dataMeta":     statMeta,
	})
}

// 5. GET /rural/stations/:id/series：R05 单站 72h 进出水过程曲线与地方标准限值
func (h *H) ruralT25StationSeries(c *gin.Context) {
	var st model.RuralStation
	if h.DB.Scopes(ruralPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&st); st.ID == 0 {
		resp.Fail(c, 404, "农污站点不存在或无权访问")
		return
	}
	var rs RuralRunStat
	h.DB.Scopes(ruralPlantScope(c)).Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Limit(1).Find(&rs)
	if rs.ID == 0 {
		rs.StdLevel, rs.CodLimit, rs.Nh3Limit, rs.TpLimit = ruralStdByCapacity(st.Capacity)
	}
	series, srcMode := h.ruralReadSeries(st)
	seriesAt := time.Time{}
	for _, point := range series {
		if point["quality"] == "missing" {
			continue
		}
		if at, ok := point["timestamp"].(time.Time); ok && at.After(seriesAt) {
			seriesAt = at
		}
	}
	seriesMeta := ruralDataMeta(srcMode, seriesAt, 2*time.Hour)
	if seriesMeta["quality"] == "stale" {
		for _, point := range series {
			if point["quality"] != "missing" {
				point["quality"] = "stale"
			}
			for _, key := range []string{"flow", "cod", "nh3", "tp", "kwh"} {
				point[key] = nil
			}
		}
	}
	var samples []DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(ruralPlantScope(c)).Where("station_id = ?", st.ID).Order("sampled_at asc").Limit(12).Find(&samples)
	}
	samplePts := make([]gin.H, 0, len(samples))
	for _, s := range samples {
		samplePts = append(samplePts, ruralAttachMeta(gin.H{
			"ts": s.SampledAt.UnixMilli(), "cod": s.COD, "nh3": s.NH3, "tp": s.TP, "pass": s.Pass, "agency": s.Agency,
		}, ruralDataMeta("ext_seed", s.SampledAt, 180*24*time.Hour)))
	}
	resp.OK(c, gin.H{
		"station": st,
		"limits": gin.H{
			"stdLevel": rs.StdLevel, "cod": rs.CodLimit, "nh3": rs.Nh3Limit, "tp": rs.TpLimit,
			"standard": "DB32/3462-2020 江苏省农村生活污水处理设施水污染物排放标准",
		},
		"series":   series,
		"samples":  samplePts,
		"dataMeta": seriesMeta,
		"caliber":  "固定演示样本只读展示；Q 异常或缺失小时留空，不补点、不插值。",
	})
}

// 6. GET /rural/stations/:id/video：R04 关键站视频通道与满溢/离岗识别事件
func (h *H) ruralT25StationVideo(c *gin.Context) {
	var st model.RuralStation
	if h.DB.Scopes(ruralPlantScope(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&st); st.ID == 0 {
		resp.Fail(c, 404, "农污站点不存在或无权访问")
		return
	}
	var cam RuralCamera
	if h.DB.Scopes(ruralPlantScope(c)).Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Limit(1).Find(&cam); cam.ID == 0 {
		resp.OK(c, gin.H{
			"station": st, "camera": nil, "pending": nil, "events": []gin.H{},
			"dataMeta":  ruralDataMeta("ext_seed", time.Time{}, 0),
			"eventMeta": ruralDataMeta("ext_seed", time.Time{}, 0), "readOnly": true,
		})
		return
	}
	var evs []RuralVideoEvent
	h.DB.Scopes(ruralPlantScope(c)).Where("camera_id = ? AND plant_id = ?", cam.ID, st.PlantID).Order("occurred_at desc").Limit(10).Find(&evs)
	pendN := 0
	eventAt := time.Time{}
	eventRows := make([]gin.H, 0, len(evs))
	for _, e := range evs {
		if e.Status == "pending" {
			pendN++
		}
		if e.OccurredAt.After(eventAt) {
			eventAt = e.OccurredAt
		}
		eventRows = append(eventRows, ruralAttachMeta(gin.H{
			"id": e.ID, "cameraId": e.CameraID, "stationId": e.StationID, "plantId": e.PlantID,
			"kind": e.Kind, "level": e.Level, "confidence": e.Confidence, "bbox": e.BBox,
			"status": e.Status, "occurredAt": e.OccurredAt,
		}, ruralDataMeta("ext_seed", e.OccurredAt, 7*24*time.Hour)))
	}
	resp.OK(c, gin.H{
		"station": st, "camera": cam, "pending": pendN, "events": eventRows,
		"dataMeta":  ruralDataMeta("ext_seed", cam.UpdatedAt, 15*time.Minute),
		"eventMeta": ruralDataMeta("ext_seed", eventAt, 7*24*time.Hour), "readOnly": true,
	})
}

// Keep the previous handler name for internal callers while the router uses the expanded R06 contract.
func (h *H) ruralT25FaultsSLA(c *gin.Context) {
	h.ruralT26FaultsSLA(c)
}
