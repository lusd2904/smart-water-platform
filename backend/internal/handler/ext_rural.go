package handler

// ext_rural.go 农污板块 T25 第 3 批扩展（不改 ext_drainage.go）。
// 覆盖缺口：R01（正常运行率与地方标准达标率）、R02（离线时长与零电量停机）、R03（运维单位三率）、
//           R04（关键站视频与满溢/离岗事件）、R05（72h 进出水过程曲线）、R06（故障响应/修复时效）。
// 数据权限：严格按 mw.Get(c).PlantIDs 过滤。
// 第 0 批衔接：ruralReadSeries 集中封装遥测读取层，当前读 ext 种子 + 确定性曲线，合入后可切换读取 monitor_readings / iot_stats_hour。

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
		g.GET("/faults/sla", h.ruralT25FaultsSLA)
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

		// 4. RuralTelemetry（为前 40 座重点站落库 72h 样本；其余站由读取层确定性生成）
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

// ruralReadSeries R05 过程曲线读取适配层：优先读表内种子，缺失时确定性补齐；第 0 批接入后切 monitor_readings
func (h *H) ruralReadSeries(st model.RuralStation, stat RuralRunStat) ([]gin.H, string) {
	var rows []RuralTelemetry
	h.DB.Where("station_id = ?", st.ID).Order("ts asc").Find(&rows)
	if len(rows) > 0 {
		out := make([]gin.H, 0, len(rows))
		for _, r := range rows {
			out = append(out, gin.H{
				"ts": r.TS.UnixMilli(), "flow": r.FlowM3h, "cod": r.CodOut, "nh3": r.Nh3Out, "tp": r.TpOut, "kwh": r.KwhHour, "q": r.Q,
			})
		}
		return out, "ext_seed_table"
	}
	end := time.Now().Truncate(time.Hour)
	out := make([]gin.H, 0, 72)
	for i := 71; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		fl, cod, nh3, tp, kwh, q := ruralSynthPoint(st, stat.CodLimit, stat.Nh3Limit, stat.TpLimit, t)
		out = append(out, gin.H{
			"ts": t.UnixMilli(), "flow": fl, "cod": cod, "nh3": nh3, "tp": tp, "kwh": kwh, "q": q,
		})
	}
	return out, "ext_seed_synth"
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
	for _, s := range stats {
		statByID[s.StationID] = s
	}

	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Find(&faults)
	}
	var cams []RuralCamera
	h.DB.Scopes(sc).Find(&cams)
	var evs []RuralVideoEvent
	h.DB.Scopes(sc).Where("status = ?", "pending").Find(&evs)

	type townAgg struct {
		Town      string  `json:"town"`
		Total     int     `json:"total"`
		Running   int     `json:"running"`
		Offline   int     `json:"offline"`
		Fault     int     `json:"fault"`
		Compliant int     `json:"compliant"`
		PowerAnom int     `json:"powerAnomaly"`
		ExpDays   int     `json:"-"`
		NormDays  int     `json:"-"`
		FixSumH   float64 `json:"-"`
		FixCount  int     `json:"-"`
		RunRate   float64 `json:"runRate"`
		PassRate  float64 `json:"passRate"`
		AvgFixH   float64 `json:"avgFixH"`
	}
	townMap := map[string]*townAgg{}
	var townOrder []string
	stTown := map[uint]string{}

	type stdAgg struct {
		Level     string  `json:"level"`
		Rule      string  `json:"rule"`
		Total     int     `json:"total"`
		Compliant int     `json:"compliant"`
		PassRate  float64 `json:"passRate"`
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
		if !ok {
			lv, cL, nL, tL := ruralStdByCapacity(st.Capacity)
			rs = RuralRunStat{ExpectedDays: 30, NormalDays: 30, StdLevel: lv, CodLimit: cL, Nh3Limit: nL, TpLimit: tL, DailyKwh: st.Capacity * 0.7}
			if st.Status != "running" {
				rs.NormalDays = 22
			}
		}
		totExp += rs.ExpectedDays
		totNorm += rs.NormalDays
		ta.ExpDays += rs.ExpectedDays
		ta.NormDays += rs.NormalDays

		if sa := stdMap[rs.StdLevel]; sa != nil {
			sa.Total++
			if st.Compliant {
				sa.Compliant++
			}
		}
		if rs.OfflineHours > 24 {
			off24N++
		}
		if rs.OfflineHours > 0 {
			offlineList = append(offlineList, gin.H{
				"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": st.Status,
				"offlineHours": rs.OfflineHours, "zeroPowerDays": rs.ZeroPowerDays, "lng": st.Lng, "lat": st.Lat,
			})
		}
		if rs.PowerAnomaly {
			pwrAnomN++
			ta.PowerAnom++
			powerList = append(powerList, gin.H{
				"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": st.Status,
				"dailyKwh": rs.DailyKwh, "zeroPowerDays": rs.ZeroPowerDays, "offlineHours": rs.OfflineHours,
				"lng": st.Lng, "lat": st.Lat,
			})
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

	towns := make([]*townAgg, 0, len(townOrder))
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
		}
		towns = append(towns, ta)
	}
	sort.Slice(towns, func(i, j int) bool { return towns[i].Total > towns[j].Total })

	byStd := []stdAgg{}
	for _, lv := range []string{"DB32-1A", "DB32-1B", "DB32-2"} {
		sa := stdMap[lv]
		if sa.Total > 0 {
			sa.PassRate = ruralRound(float64(sa.Compliant)/float64(sa.Total)*100, 1)
		}
		byStd = append(byStd, *sa)
	}

	camOnline := 0
	for _, cm := range cams {
		if cm.Online {
			camOnline++
		}
	}

	nTot := float64(max(1, len(stations)))
	normalRunRate := 0.0
	if totExp > 0 {
		normalRunRate = float64(totNorm) / float64(totExp) * 100
	}
	avgRespH, avgFixH, fix24Rate := 0.0, 0.0, 100.0
	if fRespN > 0 {
		avgRespH = sumRespH / float64(fRespN)
	}
	if fFixN > 0 {
		avgFixH = sumFixH / float64(fFixN)
		fix24Rate = float64(fFix24N) / float64(fFixN) * 100
	}
	camRate := 100.0
	if len(cams) > 0 {
		camRate = float64(camOnline) / float64(len(cams)) * 100
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"total":              len(stations),
			"capacity":           ruralRound(capSum, 0),
			"households":         hhSum,
			"avgLoad":            ruralRound(loadSum/nTot, 1),
			"runningCount":       runN,
			"instantRunRate":     ruralRound(float64(runN)/nTot*100, 1),
			"normalRunRate":      ruralRound(normalRunRate, 1),
			"normalDays":         totNorm,
			"expectedDays":       totExp,
			"compliantCount":     compN,
			"compliantRate":      ruralRound(float64(compN)/nTot*100, 1),
			"onlineCount":        onlineN,
			"onlineRate":         ruralRound(float64(onlineN)/nTot*100, 1),
			"offlineCount":       offN,
			"offlineOver24h":     off24N,
			"faultCount":         faultN,
			"powerAnomalyCount":  pwrAnomN,
			"cameraTotal":        len(cams),
			"cameraOnline":       camOnline,
			"cameraOnlineRate":   ruralRound(camRate, 1),
			"videoPendingEvents": len(evs),
			"faultTotal":         len(faults),
			"faultOpen":          fOpen,
			"avgRespH":           ruralRound(avgRespH, 1),
			"avgFixH":            ruralRound(avgFixH, 1),
			"fix24hRate":         ruralRound(fix24Rate, 1),
			"overdue48hCount":    fOver48N,
		},
		"byStd":      byStd,
		"towns":      towns,
		"offlineTop": offlineList,
		"powerTop":   powerList,
		"caliber":    "正常运行率=近30日正常运行天数÷应运行天数；达标率按 DB32/3462-2020 分档判定；连续≥2日0电量视为疑似停机",
		"dataMeta":   supDataMeta("rural_station", "农污站心跳、日电量与过程曲线当前读 ext 种子，第0批合入后切入"),
	})
}

// 2. GET /rural/geo：全量农污站点与离线/电量/视频属性（供 Map3D 三态着色）
func (h *H) ruralT25Geo(c *gin.Context) {
	sc := ruralPlantScope(c)
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, lng, lat, status, compliant, name, code, town, capacity").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, offline_hours, daily_kwh, zero_power_days, power_anomaly, std_level").Find(&stats)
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
		rs := statMap[st.ID]
		camOn, hasCam := camMap[st.ID]
		out = append(out, gin.H{
			"id": st.ID, "lng": st.Lng, "lat": st.Lat, "st": st.Status, "comp": st.Compliant,
			"name": st.Name, "code": st.Code, "town": st.Town, "cap": st.Capacity,
			"offlineH": rs.OfflineHours, "dailyKwh": rs.DailyKwh, "zeroDays": rs.ZeroPowerDays,
			"powerAnom": rs.PowerAnomaly, "stdLevel": rs.StdLevel,
			"hasCam": hasCam, "camOn": camOn, "camPend": evCnt[st.ID],
		})
	}
	resp.OK(c, out)
}

// 3. GET /rural/vendors：R03 运维单位合同三率（正常运行率 / 出水达标率 / 巡检到位率）
func (h *H) ruralT25Vendors(c *gin.Context) {
	sc := ruralPlantScope(c)
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, town, status, compliant").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, expected_days, normal_days, power_anomaly").Find(&stats)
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
		h.DB.Scopes(sc).Select("station_id, pass").Find(&samples)
	}

	type agg struct {
		Vendor        string
		Towns         map[string]bool
		Stations      int
		ExpDays       int
		NormDays      int
		CompStations  int
		Samples       int
		SamplePass    int
		Online        int
		PowerAnom     int
		InspectPlan   int
		InspectDone   int
		TargetRun     float64
		TargetPass    float64
		TargetInspect float64
		Faults        int
		OpenFaults    int
		RespH, FixH   float64
		NResp, NFix   int
		Contracts     int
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
		a.Towns[st.Town] = true
		if st.Status != "offline" {
			a.Online++
		}
		if st.Compliant {
			a.CompStations++
		}
		rs, ok := statMap[st.ID]
		if ok {
			a.ExpDays += rs.ExpectedDays
			a.NormDays += rs.NormalDays
			if rs.PowerAnomaly {
				a.PowerAnom++
			}
		} else {
			a.ExpDays += 30
			if st.Status == "running" {
				a.NormDays += 30
			} else {
				a.NormDays += 22
			}
		}
	}
	for _, ct := range cons {
		a := ensure(ct.Vendor)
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
			a.Samples++
			if s.Pass {
				a.SamplePass++
			}
		}
	}
	for _, f := range faults {
		if a := m[f.Vendor]; a != nil {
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
		inspectRate := 95.0
		if a.InspectPlan > 0 {
			inspectRate = float64(a.InspectDone) / float64(a.InspectPlan) * 100
		}
		allMet := runRate >= a.TargetRun && passRate >= a.TargetPass && inspectRate >= a.TargetInspect
		respH := 0.0
		if a.NResp > 0 {
			respH = a.RespH / float64(a.NResp)
		}
		fixH := 0.0
		if a.NFix > 0 {
			fixH = a.FixH / float64(a.NFix)
		}
		out = append(out, gin.H{
			"vendor":            a.Vendor,
			"towns":             len(a.Towns),
			"stations":          a.Stations,
			"runRate":           ruralRound(runRate, 1),
			"passRate":          ruralRound(passRate, 1),
			"inspectRate":       ruralRound(inspectRate, 1),
			"targetRunRate":     a.TargetRun,
			"targetPassRate":    a.TargetPass,
			"targetInspectRate": a.TargetInspect,
			"inspectDone":       a.InspectDone,
			"inspectPlanned":    a.InspectPlan,
			"allMet":            allMet,
			"onlineRate":        ruralRound(float64(a.Online)/math.Max(1, float64(a.Stations))*100, 1),
			"powerAnomaly":      a.PowerAnom,
			"faults":            a.Faults,
			"openFaults":        a.OpenFaults,
			"avgRespH":          ruralRound(respH, 1),
			"avgFixH":           ruralRound(fixH, 1),
			"samples":           a.Samples,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		si := out[i]["runRate"].(float64) + out[i]["passRate"].(float64) + out[i]["inspectRate"].(float64)
		sj := out[j]["runRate"].(float64) + out[j]["passRate"].(float64) + out[j]["inspectRate"].(float64)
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
	h.DB.Where("station_id = ?", st.ID).Limit(1).Find(&rs)
	if rs.ID == 0 {
		lv, cL, nL, tL := ruralStdByCapacity(st.Capacity)
		rs = RuralRunStat{StationID: st.ID, PlantID: st.PlantID, ExpectedDays: 30, NormalDays: 29, StdLevel: lv, CodLimit: cL, Nh3Limit: nL, TpLimit: tL, DailyKwh: ruralRound(st.Capacity*0.7, 1)}
	}
	runPct := 0.0
	if rs.ExpectedDays > 0 {
		runPct = ruralRound(float64(rs.NormalDays)/float64(rs.ExpectedDays)*100, 1)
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
	h.DB.Where("station_id = ?", st.ID).Limit(1).Find(&cam)
	var camPtr *RuralCamera
	var vPending int64
	if cam.ID > 0 {
		camPtr = &cam
		h.DB.Model(&RuralVideoEvent{}).Where("camera_id = ? AND status = ?", cam.ID, "pending").Count(&vPending)
	}

	resp.OK(c, gin.H{
		"station":      st,
		"vendor":       drVendorOf(st.Town),
		"runStat":      rs,
		"normalRunPct": runPct,
		"devices":      devs,
		"samples":      samples,
		"faults":       faults,
		"camera":       camPtr,
		"videoPending": vPending,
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
	h.DB.Where("station_id = ?", st.ID).Limit(1).Find(&rs)
	if rs.ID == 0 {
		rs.StdLevel, rs.CodLimit, rs.Nh3Limit, rs.TpLimit = ruralStdByCapacity(st.Capacity)
	}
	series, srcMode := h.ruralReadSeries(st, rs)
	var samples []DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(ruralPlantScope(c)).Where("station_id = ?", st.ID).Order("sampled_at asc").Limit(12).Find(&samples)
	}
	samplePts := make([]gin.H, 0, len(samples))
	for _, s := range samples {
		samplePts = append(samplePts, gin.H{
			"ts": s.SampledAt.UnixMilli(), "cod": s.COD, "nh3": s.NH3, "tp": s.TP, "pass": s.Pass, "agency": s.Agency,
		})
	}
	resp.OK(c, gin.H{
		"station": st,
		"limits": gin.H{
			"stdLevel": rs.StdLevel, "cod": rs.CodLimit, "nh3": rs.Nh3Limit, "tp": rs.TpLimit,
			"standard": "DB32/3462-2020 江苏省农村生活污水处理设施水污染物排放标准",
		},
		"series":   series,
		"samples":  samplePts,
		"dataMeta": supDataMeta("rural_station", "读取方式："+srcMode+"，第0批合入后切 monitor_readings"),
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
	if h.DB.Where("station_id = ?", st.ID).Limit(1).Find(&cam); cam.ID == 0 {
		resp.Fail(c, 404, "该站点暂未接入视频监控通道")
		return
	}
	var evs []RuralVideoEvent
	h.DB.Where("camera_id = ?", cam.ID).Order("occurred_at desc").Limit(10).Find(&evs)
	pendN := 0
	for _, e := range evs {
		if e.Status == "pending" {
			pendN++
		}
	}
	resp.OK(c, gin.H{
		"station":  st,
		"camera":   cam,
		"pending":  pendN,
		"events":   evs,
		"readOnly": true,
	})
}

// 7. GET /rural/faults/sla：R06 故障响应与修复时效专题
func (h *H) ruralT25FaultsSLA(c *gin.Context) {
	sc := ruralPlantScope(c)
	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Order("reported_at desc").Find(&faults)
	}
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, code, name, town").Find(&stations)
	stMap := map[uint]model.RuralStation{}
	for _, st := range stations {
		stMap[st.ID] = st
	}

	type kAgg struct {
		Kind              string  `json:"kind"`
		Total             int     `json:"total"`
		Open              int     `json:"open"`
		SumRespH, SumFixH float64 `json:"-"`
		NResp, NFix       int     `json:"-"`
		AvgRespH          float64 `json:"avgRespH"`
		AvgFixH           float64 `json:"avgFixH"`
	}
	byKind := map[string]*kAgg{}
	var kindOrder []string
	var openN, fix24N, over48N, nResp, nFix int
	var sumRespH, sumFixH float64
	overdueList := []gin.H{}

	for _, f := range faults {
		ka := byKind[f.Kind]
		if ka == nil {
			ka = &kAgg{Kind: f.Kind}
			byKind[f.Kind] = ka
			kindOrder = append(kindOrder, f.Kind)
		}
		ka.Total++
		if f.FixedAt == nil {
			ka.Open++
			openN++
		}
		var respH, fixH float64
		if f.RespondedAt != nil {
			respH = f.RespondedAt.Sub(f.ReportedAt).Hours()
			sumRespH += respH
			nResp++
			ka.SumRespH += respH
			ka.NResp++
		}
		if f.FixedAt != nil {
			fixH = f.FixedAt.Sub(f.ReportedAt).Hours()
			sumFixH += fixH
			nFix++
			ka.SumFixH += fixH
			ka.NFix++
			if fixH <= 24 {
				fix24N++
			}
			if fixH > 48 {
				over48N++
			}
		} else {
			waitH := time.Since(f.ReportedAt).Hours()
			if waitH > 48 {
				over48N++
			}
			st := stMap[f.StationID]
			overdueList = append(overdueList, gin.H{
				"id": f.ID, "stationId": f.StationID, "stationName": st.Name, "town": st.Town,
				"vendor": f.Vendor, "kind": f.Kind, "reportedAt": f.ReportedAt,
				"elapsedH": ruralRound(waitH, 1), "responded": f.RespondedAt != nil,
			})
		}
	}

	kinds := make([]*kAgg, 0, len(kindOrder))
	for _, k := range kindOrder {
		ka := byKind[k]
		if ka.NResp > 0 {
			ka.AvgRespH = ruralRound(ka.SumRespH/float64(ka.NResp), 1)
		}
		if ka.NFix > 0 {
			ka.AvgFixH = ruralRound(ka.SumFixH/float64(ka.NFix), 1)
		}
		kinds = append(kinds, ka)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i].Total > kinds[j].Total })
	if len(overdueList) > 15 {
		overdueList = overdueList[:15]
	}

	avgRespH, avgFixH, fix24Rate := 0.0, 0.0, 100.0
	if nResp > 0 {
		avgRespH = sumRespH / float64(nResp)
	}
	if nFix > 0 {
		avgFixH = sumFixH / float64(nFix)
		fix24Rate = float64(fix24N) / float64(nFix) * 100
	}

	resp.OK(c, gin.H{
		"kpi": gin.H{
			"total":      len(faults),
			"open":       openN,
			"avgRespH":   ruralRound(avgRespH, 1),
			"avgFixH":    ruralRound(avgFixH, 1),
			"fix24hRate": ruralRound(fix24Rate, 1),
			"overdue48h": over48N,
		},
		"byKind":   kinds,
		"openList": overdueList,
		"caliber":  "R06 故障响应=接报至到场耗时，修复时效=接报至修复闭环耗时（目标 ≤24h，超 48h 预警）",
	})
}
