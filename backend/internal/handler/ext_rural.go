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
	"strings"
	"time"

	"swplatform/internal/httputil"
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

// ruralRound 为同包历史文件（ext_rural_quality.go）保留薄转发包装，统一委托 httputil.Round。
func ruralRound(v float64, n int) float64 {
	return httputil.Round(v, n)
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
	if !h.DemoSeedEnabled() {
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
				dailyKwh := httputil.Round(math.Max(4.5, st.Capacity*0.72*(0.85+r.Float64()*0.3)), 1)
				zeroDays := 0
				switch st.Status {
				case "offline":
					offH = httputil.Round(4+float64(i%9)*7.5, 1)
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
							Confidence: httputil.Round(0.84+r.Float64()*0.13, 2),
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
	flow = httputil.Round(baseFlow*f*(1+0.08*supNoise(uint64(st.ID)*23+1, hi)), 2)
	scale := 0.55
	if !st.Compliant {
		scale = 1.12
	}
	cod = httputil.Round(math.Max(12, codL*scale*(1+0.12*supNoise(uint64(st.ID)*23+2, hi))), 1)
	nh3 = httputil.Round(math.Max(0.6, nh3L*scale*(1+0.15*supNoise(uint64(st.ID)*23+3, hi))), 2)
	tp = httputil.Round(math.Max(0.12, tpL*scale*(1+0.12*supNoise(uint64(st.ID)*23+4, hi))), 2)
	kwh = httputil.Round(math.Max(0.1, flow*0.95*(1+0.05*supNoise(uint64(st.ID)*23+5, hi))), 2)
	if st.Status == "fault" {
		kwh = 0
		q = 6
	}
	return
}

// ruralReadSeries R05 优先叠加 rural_station 绑定的物联网最新实测，其余时段只读固定量表内种子；缺行、Q 异常和过期数据都不合成、不插值。
func (h *H) ruralReadSeries(st model.RuralStation) ([]gin.H, string) {
	var rows []RuralTelemetry
	h.DB.Where("station_id = ? AND plant_id = ?", st.ID, st.PlantID).Order("ts desc").Limit(72).Find(&rows)
	byHour := map[int64]RuralTelemetry{}
	for _, row := range rows {
		byHour[row.TS.Truncate(time.Hour).UnixMilli()] = row
	}
	now := time.Now()
	iotMap := t29rurLoadIotLatest(h.DB, []model.RuralStation{st}, now)
	stIot := iotMap[st.ID]
	var iotAsOf time.Time
	hasIotMeasured := false
	if stIot != nil {
		for _, prop := range []string{"cod", "nh3", "tp", "energy", "flow"} {
			if pv, ok := stIot.Points[prop]; ok && pv.Measured && pv.Value != nil {
				hasIotMeasured = true
				if pv.AsOf != nil && pv.AsOf.After(iotAsOf) {
					iotAsOf = *pv.AsOf
				}
			}
		}
	}

	end := now.UTC().Truncate(time.Hour)
	if len(rows) > 0 {
		end = rows[0].TS.Truncate(time.Hour)
	}
	if hasIotMeasured && !iotAsOf.IsZero() && iotAsOf.Truncate(time.Hour).After(end) {
		end = iotAsOf.Truncate(time.Hour)
	}
	iotHourMs := int64(-1)
	if hasIotMeasured && !iotAsOf.IsZero() {
		iotHourMs = iotAsOf.Truncate(time.Hour).UnixMilli()
	}

	out := make([]gin.H, 0, 72)
	for i := 71; i >= 0; i-- {
		t := end.Add(-time.Duration(i) * time.Hour)
		r, exists := byHour[t.UnixMilli()]
		point := gin.H{"ts": t.UnixMilli(), "flow": nil, "cod": nil, "nh3": nil, "tp": nil, "kwh": nil, "q": 1}
		meta := t29rurMeta("missing", time.Time{}, 0)
		if exists {
			meta = t29rurMeta("seed", r.TS, 72*time.Hour)
			point["q"] = r.Q
			if r.Q != 0 {
				meta = t29rurMeta("missing", r.TS, 0)
			}
			if meta["quality"] == "good" {
				point["flow"], point["cod"], point["nh3"], point["tp"], point["kwh"] = r.FlowM3h, r.CodOut, r.Nh3Out, r.TpOut, r.KwhHour
			}
		}
		if hasIotMeasured && t.UnixMilli() == iotHourMs {
			point["q"] = 0
			meta = t29rurMeta("measured", iotAsOf, 2*time.Hour)
			if pv, ok := stIot.Points["flow"]; ok && pv.Measured && pv.Value != nil {
				point["flow"] = *pv.Value
			}
			if pv, ok := stIot.Points["cod"]; ok && pv.Measured && pv.Value != nil {
				point["cod"] = *pv.Value
			}
			if pv, ok := stIot.Points["nh3"]; ok && pv.Measured && pv.Value != nil {
				point["nh3"] = *pv.Value
			}
			if pv, ok := stIot.Points["tp"]; ok && pv.Measured && pv.Value != nil {
				point["tp"] = *pv.Value
			}
			if pv, ok := stIot.Points["energy"]; ok && pv.Measured && pv.Value != nil {
				point["kwh"] = *pv.Value
			}
		}
		out = append(out, ruralAttachMeta(point, meta))
	}
	srcMode := "missing"
	if hasIotMeasured {
		srcMode = "measured"
	} else if len(rows) > 0 {
		srcMode = "seed"
	}
	return out, srcMode
}

// ---------------- T29-RUR 物联网最新值读取与达标口径辅助 ----------------

const t29rurDefaultFresh = 15 * time.Minute

type t29rurPointVal struct {
	PropCode  string     `json:"propCode"`
	PointID   int64      `json:"pointId,omitempty"`
	PointCode string     `json:"pointCode,omitempty"`
	Value     *float64   `json:"value"`
	Q         int        `json:"q"`
	Source    string     `json:"source"`
	IsDemo    bool       `json:"isDemo"`
	AsOf      *time.Time `json:"asOf"`
	Timestamp *time.Time `json:"timestamp"`
	Quality   string     `json:"quality"`
	Measured  bool       `json:"measured"`
	Expired   bool       `json:"expired"`
	RawSource string     `json:"rawSource,omitempty"`
}

type t29rurStationIot struct {
	BoundWQ map[string]bool
	Points  map[string]t29rurPointVal
}

type t29rurStationComp struct {
	Tested   bool
	Pass     bool
	Source   string // measured | missing
	IsDemo   bool
	AsOf     time.Time
	FromIoT  bool
	Cod      *float64
	Nh3      *float64
	Tp       *float64
	StdLevel string
	CodLimit float64
	Nh3Limit float64
	TpLimit  float64
}

func t29rurNormalizeSource(src string) string {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "measured", "mqtt":
		return "measured"
	case "estimated", "simulated", "推算":
		return "estimated"
	case "seed", "ext_seed", "demo_feed":
		return "seed"
	case "missing", "":
		return "missing"
	default:
		return src
	}
}

func t29rurMeta(source string, at time.Time, staleAfter time.Duration) gin.H {
	norm := t29rurNormalizeSource(source)
	if norm == "missing" || at.IsZero() {
		return gin.H{
			"source":    "missing",
			"isDemo":    false,
			"asOf":      nil,
			"quality":   "missing",
			"timestamp": nil,
		}
	}
	isDemo := norm == "seed" || norm == "estimated"
	quality := "good"
	if staleAfter > 0 && time.Since(at) > staleAfter {
		quality = "stale"
	}
	return gin.H{
		"source":    norm,
		"isDemo":    isDemo,
		"asOf":      at,
		"quality":   quality,
		"timestamp": at,
	}
}

func t29rurStatisticMeta(values gin.H, source string, at time.Time, available bool, staleAfter time.Duration) (gin.H, gin.H) {
	if !available {
		at = time.Time{}
		source = "missing"
	}
	meta := t29rurMeta(source, at, staleAfter)
	metrics := gin.H{}
	for key, value := range values {
		fieldMeta := meta
		if !available || value == nil {
			fieldMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		metrics[key] = fieldMeta
	}
	return values, metrics
}

func t29rurCanonProp(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "heartbeat", "hb":
		return "heartbeat"
	case "energy", "kwh":
		return "energy"
	case "cod":
		return "cod"
	case "nh3", "nh3_n":
		return "nh3"
	case "tp":
		return "tp"
	case "flow":
		return "flow"
	default:
		return strings.ToLower(strings.TrimSpace(code))
	}
}

func t29rurIsWQProp(canon string) bool {
	return canon == "cod" || canon == "nh3" || canon == "tp"
}

// t29rurLoadIotLatest 原生 SQL 读取 iot_point_latest 中 rural_station 绑定的最新值；
// 表不存在、查询报错或非 mqtt/q!=0/过期时一律按缺测处理，不返回 500。
func t29rurLoadIotLatest(db *gorm.DB, stations []model.RuralStation, now time.Time) map[uint]*t29rurStationIot {
	out := make(map[uint]*t29rurStationIot, len(stations))
	if db == nil || len(stations) == 0 {
		return out
	}
	mig := db.Migrator()
	if !mig.HasTable("iot_point_latest") || !mig.HasTable("iot_device") || !mig.HasTable("iot_bind") {
		return out
	}

	plantSeen := map[uint]bool{}
	plantIDs := make([]uint, 0, len(stations))
	stationIDs := make([]uint, 0, len(stations))
	stationByID := make(map[uint]model.RuralStation, len(stations))
	for _, st := range stations {
		stationIDs = append(stationIDs, st.ID)
		stationByID[st.ID] = st
		if st.PlantID > 0 && !plantSeen[st.PlantID] {
			plantSeen[st.PlantID] = true
			plantIDs = append(plantIDs, st.PlantID)
		}
	}
	if len(plantIDs) == 0 {
		return out
	}

	type bindRow struct {
		BindID     uint   `gorm:"column:bind_id"`
		StationID  uint   `gorm:"column:station_id"`
		PlantID    uint   `gorm:"column:plant_id"`
		IotCode    string `gorm:"column:iot_code"`
		ProductKey string `gorm:"column:product_key"`
		PropCode   string `gorm:"column:prop_code"`
		Target     string `gorm:"column:target"`
		TargetID   uint   `gorm:"column:target_id"`
		TargetCode string `gorm:"column:target_code"`
	}
	var binds []bindRow
	bindSQL := `SELECT b.id AS bind_id, d.target_id AS station_id, d.plant_id, d.iot_code, d.product_key,
		b.prop_code, b.target, b.target_id, b.target_code
		FROM iot_device d
		JOIN iot_bind b ON b.iot_code = d.iot_code
		WHERE d.plant_id IN ? AND (d.target_type = 'rural' OR d.product_key = 'rural_station')
		  AND d.target_id IN ?`
	if err := db.Raw(bindSQL, plantIDs, stationIDs).Scan(&binds).Error; err != nil || len(binds) == 0 {
		return out
	}

	sampleSecMap := map[string]int{}
	if mig.HasTable("iot_property") {
		prodSeen := map[string]bool{}
		var prods []string
		for _, b := range binds {
			if b.ProductKey != "" && !prodSeen[b.ProductKey] {
				prodSeen[b.ProductKey] = true
				prods = append(prods, b.ProductKey)
			}
		}
		if len(prods) > 0 {
			type propRow struct {
				ProductKey string `gorm:"column:product_key"`
				Code       string `gorm:"column:code"`
				SampleSec  int    `gorm:"column:sample_sec"`
			}
			var props []propRow
			if err := db.Raw("SELECT product_key, code, sample_sec FROM iot_property WHERE product_key IN ?", prods).Scan(&props).Error; err == nil {
				for _, p := range props {
					sampleSecMap[p.ProductKey+"\x00"+strings.ToLower(strings.TrimSpace(p.Code))] = p.SampleSec
				}
			}
		}
	}

	type latestRow struct {
		PointID   int64      `gorm:"column:point_id"`
		PlantID   uint       `gorm:"column:plant_id"`
		PointCode string     `gorm:"column:point_code"`
		Value     *float64   `gorm:"column:value"`
		Q         int        `gorm:"column:q"`
		DevTS     *time.Time `gorm:"column:dev_ts"`
		RecvTS    time.Time  `gorm:"column:recv_ts"`
		Source    string     `gorm:"column:source"`
	}
	var latestRows []latestRow
	latestSQL := `SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source
		FROM iot_point_latest
		WHERE plant_id IN ?`
	if err := db.Raw(latestSQL, plantIDs).Scan(&latestRows).Error; err != nil {
		return out
	}

	type plantCodeKey struct {
		PlantID   uint
		PointCode string
	}
	type plantIDKey struct {
		PlantID uint
		PointID int64
	}
	byCode := make(map[plantCodeKey]latestRow, len(latestRows))
	byID := make(map[plantIDKey]latestRow, len(latestRows))
	for _, r := range latestRows {
		if r.PointCode != "" {
			byCode[plantCodeKey{PlantID: r.PlantID, PointCode: r.PointCode}] = r
		}
		if r.PointID > 0 {
			byID[plantIDKey{PlantID: r.PlantID, PointID: r.PointID}] = r
		}
	}

	for _, b := range binds {
		stIot := out[b.StationID]
		if stIot == nil {
			stIot = &t29rurStationIot{
				BoundWQ: map[string]bool{},
				Points:  map[string]t29rurPointVal{},
			}
			out[b.StationID] = stIot
		}
		canon := t29rurCanonProp(b.PropCode)
		if t29rurIsWQProp(canon) {
			stIot.BoundWQ[canon] = true
		}

		var candidates []string
		for _, sep := range []string{":", ".", "/", "#", "_"} {
			candidates = append(candidates, b.IotCode+sep+b.PropCode)
			if b.TargetCode != "" && b.TargetCode != b.PropCode {
				candidates = append(candidates, b.IotCode+sep+b.TargetCode)
			}
		}
		if b.Target != "" && b.TargetID > 0 && b.TargetCode != "" {
			candidates = append(candidates,
				fmt.Sprintf("%s:%d:%s", b.Target, b.TargetID, b.TargetCode),
				fmt.Sprintf("dev:%d:%s", b.TargetID, b.TargetCode),
				fmt.Sprintf("device:%d:%s", b.TargetID, b.TargetCode),
			)
		}
		if st, ok := stationByID[b.StationID]; ok && st.Code != "" {
			for _, sep := range []string{":", ".", "/"} {
				candidates = append(candidates, st.Code+sep+b.PropCode)
				if b.TargetCode != "" && b.TargetCode != b.PropCode {
					candidates = append(candidates, st.Code+sep+b.TargetCode)
				}
			}
		}
		if b.Target == "monitor" && b.TargetCode != "" {
			candidates = append(candidates, b.TargetCode)
		}

		var matched latestRow
		found := false
		for _, cand := range candidates {
			if row, ok := byCode[plantCodeKey{PlantID: b.PlantID, PointCode: cand}]; ok {
				matched = row
				found = true
				break
			}
		}
		if !found && b.Target == "monitor" && b.TargetID > 0 {
			if row, ok := byID[plantIDKey{PlantID: b.PlantID, PointID: int64(b.TargetID)}]; ok {
				if row.PointCode == "" || row.PointCode == b.TargetCode || strings.Contains(row.PointCode, b.IotCode) {
					matched = row
					found = true
				}
			}
		}
		if !found && b.BindID > 0 {
			if row, ok := byID[plantIDKey{PlantID: b.PlantID, PointID: int64(b.BindID)}]; ok {
				if row.PointCode == "" || strings.Contains(row.PointCode, b.IotCode) || strings.HasSuffix(row.PointCode, b.PropCode) || (b.TargetCode != "" && strings.HasSuffix(row.PointCode, b.TargetCode)) {
					matched = row
					found = true
				}
			}
		}
		if !found {
			if _, exists := stIot.Points[canon]; !exists {
				stIot.Points[canon] = t29rurPointVal{
					PropCode: canon,
					Source:   "missing",
					IsDemo:   false,
					Quality:  "missing",
				}
			}
			continue
		}

		freshWindow := t29rurDefaultFresh
		if sec := sampleSecMap[b.ProductKey+"\x00"+strings.ToLower(strings.TrimSpace(b.PropCode))]; sec > 0 {
			if d := time.Duration(sec) * 3 * time.Second; d > freshWindow {
				freshWindow = d
			}
		}
		asOf := matched.RecvTS
		if matched.DevTS != nil && !matched.DevTS.IsZero() {
			asOf = *matched.DevTS
		}
		expired := matched.RecvTS.IsZero() || now.Sub(matched.RecvTS) > freshWindow
		isMqtt := strings.EqualFold(strings.TrimSpace(matched.Source), "mqtt")
		measured := isMqtt && matched.Q == 0 && !expired && matched.Value != nil

		var pv t29rurPointVal
		if measured {
			val := *matched.Value
			asOfCopy := asOf
			pv = t29rurPointVal{
				PropCode:  canon,
				PointID:   matched.PointID,
				PointCode: matched.PointCode,
				Value:     &val,
				Q:         0,
				Source:    "measured",
				IsDemo:    false,
				AsOf:      &asOfCopy,
				Timestamp: &asOfCopy,
				Quality:   "good",
				Measured:  true,
				RawSource: matched.Source,
			}
		} else if !isMqtt {
			normSrc := t29rurNormalizeSource(matched.Source)
			if normSrc == "measured" {
				normSrc = "missing"
			}
			var asOfPtr *time.Time
			if !asOf.IsZero() {
				asOfCopy := asOf
				asOfPtr = &asOfCopy
			}
			pv = t29rurPointVal{
				PropCode:  canon,
				PointID:   matched.PointID,
				PointCode: matched.PointCode,
				Value:     nil,
				Q:         matched.Q,
				Source:    normSrc,
				IsDemo:    normSrc == "seed" || normSrc == "estimated",
				AsOf:      asOfPtr,
				Timestamp: asOfPtr,
				Quality:   "missing",
				Measured:  false,
				Expired:   expired,
				RawSource: matched.Source,
			}
		} else {
			qLabel := "missing"
			if expired && matched.Q == 0 {
				qLabel = "stale"
			}
			var asOfPtr *time.Time
			if !asOf.IsZero() {
				asOfCopy := asOf
				asOfPtr = &asOfCopy
			}
			pv = t29rurPointVal{
				PropCode:  canon,
				PointID:   matched.PointID,
				PointCode: matched.PointCode,
				Value:     nil,
				Q:         matched.Q,
				Source:    "missing",
				IsDemo:    false,
				AsOf:      asOfPtr,
				Timestamp: asOfPtr,
				Quality:   qLabel,
				Measured:  false,
				Expired:   expired,
				RawSource: matched.Source,
			}
		}

		prev, exists := stIot.Points[canon]
		if !exists || (!prev.Measured && pv.Measured) || (prev.Measured == pv.Measured && pv.AsOf != nil && (prev.AsOf == nil || pv.AsOf.After(*prev.AsOf))) {
			stIot.Points[canon] = pv
		}
	}

	return out
}

func t29rurLatestSamplesMap(db *gorm.DB, plantIDs []uint) (map[uint]DrRuralSample, map[uint]int) {
	latest := map[uint]DrRuralSample{}
	counts := map[uint]int{}
	if db == nil || len(plantIDs) == 0 || !db.Migrator().HasTable(&DrRuralSample{}) {
		return latest, counts
	}
	var samples []DrRuralSample
	db.Where("plant_id IN ?", plantIDs).Order("sampled_at desc, id desc").Find(&samples)
	for _, s := range samples {
		counts[s.StationID]++
		if s.Source == "lab" {
			if _, exists := latest[s.StationID]; exists {
				continue
			}
			latest[s.StationID] = s
		}
	}
	return latest, counts
}

func t29rurResolveCompliance(st model.RuralStation, rs *RuralRunStat, iot *t29rurStationIot, sample *DrRuralSample) t29rurStationComp {
	lvl, codLim, nh3Lim, tpLim := ruralStdByCapacity(st.Capacity)
	if rs != nil && rs.ID > 0 && rs.CodLimit > 0 && rs.Nh3Limit > 0 && rs.TpLimit > 0 {
		lvl, codLim, nh3Lim, tpLim = rs.StdLevel, rs.CodLimit, rs.Nh3Limit, rs.TpLimit
	}
	res := t29rurStationComp{
		Source:   "missing",
		StdLevel: lvl,
		CodLimit: codLim,
		Nh3Limit: nh3Lim,
		TpLimit:  tpLim,
	}

	if iot != nil {
		var codVal, nh3Val, tpVal *float64
		var latestTS time.Time
		anyExceed := false
		measuredCount := 0

		check := func(prop string, limit float64, dst **float64) {
			if pv, ok := iot.Points[prop]; ok && pv.Measured && pv.Value != nil {
				v := *pv.Value
				*dst = &v
				measuredCount++
				if v > limit {
					anyExceed = true
				}
				if pv.AsOf != nil && pv.AsOf.After(latestTS) {
					latestTS = *pv.AsOf
				}
			}
		}
		check("cod", codLim, &codVal)
		check("nh3", nh3Lim, &nh3Val)
		check("tp", tpLim, &tpVal)

		allBoundMeasured := len(iot.BoundWQ) > 0
		for prop := range iot.BoundWQ {
			if pv, ok := iot.Points[prop]; !ok || !pv.Measured {
				allBoundMeasured = false
				break
			}
		}
		allThreeMeasured := codVal != nil && nh3Val != nil && tpVal != nil

		if anyExceed || (measuredCount > 0 && (allBoundMeasured || allThreeMeasured)) {
			res.Tested = true
			res.Pass = !anyExceed
			res.Source = "measured"
			res.IsDemo = false
			res.AsOf = latestTS
			res.FromIoT = true
			res.Cod = codVal
			res.Nh3 = nh3Val
			res.Tp = tpVal
			return res
		}
	}

	if sample != nil && sample.ID > 0 && sample.Source == "lab" {
		cod, nh3, tp := sample.COD, sample.NH3, sample.TP
		res.Tested = true
		res.Pass = sample.Pass
		res.Source = "measured"
		res.IsDemo = false
		res.AsOf = sample.SampledAt
		res.Cod = &cod
		res.Nh3 = &nh3
		res.Tp = &tp
		return res
	}

	return res
}

func t29rurcSamplePayload(s DrRuralSample) gin.H {
	source := t29rurcSampleSource(s.Source)
	quality := "good"
	isDemo := source == "seed"
	if source != "lab" && source != "seed" {
		quality = "missing"
	}
	return gin.H{
		"id": s.ID, "sampledAt": s.SampledAt, "source": source, "sampleSource": source, "isDemo": isDemo, "quality": quality, "asOf": s.SampledAt,
		"cod": s.COD, "nh3": s.NH3, "tp": s.TP, "pass": s.Pass, "agency": s.Agency,
	}
}

func t29rurcSampleSource(source string) string {
	switch source {
	case "lab", "seed", "unknown":
		return source
	default:
		return "unknown"
	}
}

func t29rurcSamplePayloads(samples []DrRuralSample) []gin.H {
	out := make([]gin.H, 0, len(samples))
	for _, sample := range samples {
		out = append(out, t29rurcSamplePayload(sample))
	}
	return out
}

func t29rurIotPayload(iot *t29rurStationIot) gin.H {
	out := gin.H{}
	if iot == nil {
		return out
	}
	for k, pv := range iot.Points {
		out[k] = gin.H{
			"propCode":  pv.PropCode,
			"pointId":   pv.PointID,
			"pointCode": pv.PointCode,
			"value":     pv.Value,
			"q":         pv.Q,
			"source":    pv.Source,
			"isDemo":    pv.IsDemo,
			"asOf":      pv.AsOf,
			"timestamp": pv.Timestamp,
			"quality":   pv.Quality,
			"measured":  pv.Measured,
			"expired":   pv.Expired,
		}
	}
	return out
}

// ---------------- 接口实现 ----------------

// 1. GET /rural/overview：R01 正常运行率与地方标准达标率 + R02 离线/电量 + R04 视频 + R06 修复时效
func (h *H) ruralT25Overview(c *gin.Context) {
	sc := ruralPlantScope(c)
	plantIDs := mw.Get(c).PlantIDs
	now := time.Now()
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

	iotMap := t29rurLoadIotLatest(h.DB, stations, now)
	latestSamples, _ := t29rurLatestSamplesMap(h.DB, plantIDs)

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
	statSource := "seed"
	for _, station := range stations {
		if _, ok := statByID[station.ID]; !ok {
			statSource = "missing"
			overviewAt = ruralOldestTime(overviewAt, station.UpdatedAt)
		}
	}
	if len(stations) == 0 {
		statSource = "missing"
	}
	statMeta := t29rurMeta(statSource, overviewAt, 15*time.Minute)
	if !runComplete {
		statMeta = t29rurMeta("missing", time.Time{}, 0)
	}
	faultMeta := t29rurMeta("estimated", faultAt, 90*24*time.Hour)
	if len(faults) == 0 {
		faultMeta = t29rurMeta("missing", time.Time{}, 0)
	}
	cameraMeta := t29rurMeta("seed", cameraAt, 15*time.Minute)
	if len(cams) == 0 {
		cameraMeta = t29rurMeta("missing", time.Time{}, 0)
	}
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
		Town         string    `json:"town"`
		Total        int       `json:"total"`
		Running      int       `json:"running"`
		Offline      int       `json:"offline"`
		Fault        int       `json:"fault"`
		Compliant    int       `json:"compliant"`
		Tested       int       `json:"testedCount"`
		Untested     int       `json:"untestedCount"`
		PowerAnom    int       `json:"powerAnomaly"`
		ExpDays      int       `json:"-"`
		NormDays     int       `json:"-"`
		FixSumH      float64   `json:"-"`
		FixCount     int       `json:"-"`
		MissingStats int       `json:"-"`
		RunAt        time.Time `json:"-"`
		CompAt       time.Time `json:"-"`
		CompAllIoT   bool      `json:"-"`
		RunRate      any       `json:"runRate"`
		PassRate     any       `json:"passRate"`
		AvgFixH      any       `json:"avgFixH"`
	}
	townMap := map[string]*townAgg{}
	var townOrder []string
	stTown := map[uint]string{}

	type stdAgg struct {
		Level      string    `json:"level"`
		Rule       string    `json:"rule"`
		Total      int       `json:"total"`
		Compliant  int       `json:"compliant"`
		Tested     int       `json:"testedCount"`
		Untested   int       `json:"untestedCount"`
		CompAt     time.Time `json:"-"`
		CompAllIoT bool      `json:"-"`
		PassRate   any       `json:"passRate"`
	}
	stdRule := map[string]string{
		"DB32-1A": "COD≤50 · NH₃-N≤5 · TP≤0.5",
		"DB32-1B": "COD≤60 · NH₃-N≤8 · TP≤1.5",
		"DB32-2":  "COD≤100 · NH₃-N≤15 · TP≤3.0",
	}
	stdMap := map[string]*stdAgg{}
	for _, lv := range []string{"DB32-1A", "DB32-1B", "DB32-2"} {
		stdMap[lv] = &stdAgg{Level: lv, Rule: stdRule[lv], CompAllIoT: true}
	}

	var totExp, totNorm, onlineN, runN, offN, off24N, faultN, compN, testedN, untestedN, pwrAnomN, hhSum int
	var capSum, loadSum float64
	var compAt, hbIotAt time.Time
	compAllIoT := true
	hbMeasuredCount := 0
	offlineList := []gin.H{}
	powerList := []gin.H{}

	for _, st := range stations {
		stTown[st.ID] = st.Town
		ta := townMap[st.Town]
		if ta == nil {
			ta = &townAgg{Town: st.Town, CompAllIoT: true}
			townMap[st.Town] = ta
			townOrder = append(townOrder, st.Town)
		}
		ta.Total++
		hhSum += st.Households
		capSum += st.Capacity
		loadSum += st.LoadRate

		stIot := iotMap[st.ID]
		hbMeasured := false
		hbOnline := false
		var hbAsOf time.Time
		if stIot != nil {
			if pv, ok := stIot.Points["heartbeat"]; ok && pv.Measured && pv.Value != nil {
				hbMeasured = true
				hbMeasuredCount++
				hbOnline = *pv.Value >= 1
				if pv.AsOf != nil {
					hbAsOf = *pv.AsOf
					hbIotAt = ruralOldestTime(hbIotAt, hbAsOf)
				}
			}
		}

		effStatus := st.Status
		if hbMeasured {
			if hbOnline && st.Status != "fault" {
				effStatus = "running"
			} else if !hbOnline {
				effStatus = "offline"
			}
		}
		switch effStatus {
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
			ta.RunAt = ruralOldestTime(ta.RunAt, rs.LastHeartbeat)
		}

		var rsPtr *RuralRunStat
		if ok {
			rsPtr = &rs
		}
		var smpPtr *DrRuralSample
		if smp, hasSmp := latestSamples[st.ID]; hasSmp {
			smpPtr = &smp
		}
		compRes := t29rurResolveCompliance(st, rsPtr, stIot, smpPtr)
		if compRes.Tested {
			testedN++
			ta.Tested++
			compAt = ruralOldestTime(compAt, compRes.AsOf)
			ta.CompAt = ruralOldestTime(ta.CompAt, compRes.AsOf)
			if !compRes.FromIoT {
				compAllIoT = false
				ta.CompAllIoT = false
			}
			if compRes.Pass {
				compN++
				ta.Compliant++
			}
		} else {
			untestedN++
			ta.Untested++
		}

		if sa := stdMap[stdLevel]; sa != nil {
			sa.Total++
			if compRes.Tested {
				sa.Tested++
				sa.CompAt = ruralOldestTime(sa.CompAt, compRes.AsOf)
				if !compRes.FromIoT {
					sa.CompAllIoT = false
				}
				if compRes.Pass {
					sa.Compliant++
				}
			} else {
				sa.Untested++
			}
		}

		if hbMeasured {
			if !hbOnline {
				offH := 0.0
				if !hbAsOf.IsZero() {
					offH = httputil.Round(math.Max(0, now.Sub(hbAsOf).Hours()), 1)
				}
				if offH > 24 {
					off24N++
				}
				if offH > 0 {
					offlineList = append(offlineList, ruralAttachMeta(gin.H{
						"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": effStatus,
						"offlineHours": offH, "zeroPowerDays": rs.ZeroPowerDays, "lng": st.Lng, "lat": st.Lat,
					}, t29rurMeta("measured", hbAsOf, 15*time.Minute)))
				}
			}
		} else if ok && !rs.LastHeartbeat.IsZero() {
			if rs.OfflineHours > 24 {
				off24N++
			}
			if rs.OfflineHours > 0 {
				offlineList = append(offlineList, ruralAttachMeta(gin.H{
					"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": effStatus,
					"offlineHours": rs.OfflineHours, "zeroPowerDays": rs.ZeroPowerDays, "lng": st.Lng, "lat": st.Lat,
				}, t29rurMeta("seed", rs.LastHeartbeat, 15*time.Minute)))
			}
		}

		energyPositive := false
		if stIot != nil {
			if ep, hasEp := stIot.Points["energy"]; hasEp && ep.Measured && ep.Value != nil && *ep.Value > 0 {
				energyPositive = true
			}
		}
		if !energyPositive && ok && !rs.LastHeartbeat.IsZero() && rs.PowerAnomaly {
			pwrAnomN++
			ta.PowerAnom++
			powerList = append(powerList, ruralAttachMeta(gin.H{
				"id": st.ID, "code": st.Code, "name": st.Name, "town": st.Town, "status": effStatus,
				"dailyKwh": rs.DailyKwh, "zeroPowerDays": rs.ZeroPowerDays, "offlineHours": rs.OfflineHours,
				"lng": st.Lng, "lat": st.Lat,
			}, t29rurMeta("seed", rs.LastHeartbeat, 15*time.Minute)))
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
		if ta.ExpDays > 0 && ta.MissingStats == 0 {
			ta.RunRate = httputil.Round(float64(ta.NormDays)/float64(ta.ExpDays)*100, 1)
		} else {
			ta.RunRate = nil
		}
		var passMeta gin.H
		if ta.Tested > 0 {
			ta.PassRate = httputil.Round(float64(ta.Compliant)/float64(ta.Tested)*100, 1)
			staleWin := 180 * 24 * time.Hour
			if ta.CompAllIoT {
				staleWin = 15 * time.Minute
			}
			passMeta = t29rurMeta("measured", ta.CompAt, staleWin)
		} else {
			ta.PassRate = nil
			passMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		if ta.FixCount > 0 {
			ta.AvgFixH = httputil.Round(ta.FixSumH/float64(ta.FixCount), 1)
		} else {
			ta.AvgFixH = nil
		}
		townMeta := t29rurMeta("seed", overviewAt, 15*time.Minute)
		if ta.MissingStats > 0 {
			townMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		runMeta := t29rurMeta("seed", ta.RunAt, 15*time.Minute)
		if ta.MissingStats > 0 || ta.ExpDays == 0 {
			ta.RunRate = nil
			runMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		fixMeta := t29rurMeta("estimated", faultAt, 90*24*time.Hour)
		if ta.FixCount == 0 {
			fixMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		towns = append(towns, ruralAttachMeta(gin.H{
			"town": ta.Town, "total": ta.Total, "running": ta.Running, "offline": ta.Offline, "fault": ta.Fault,
			"compliant": ta.Compliant, "testedCount": ta.Tested, "untestedCount": ta.Untested,
			"powerAnomaly": ta.PowerAnom, "runRate": ta.RunRate, "passRate": ta.PassRate, "avgFixH": ta.AvgFixH,
			"runMeta": runMeta, "passMeta": passMeta, "fixMeta": fixMeta,
			"metricMeta": gin.H{"runRate": runMeta, "passRate": passMeta, "avgFixH": fixMeta},
		}, townMeta))
	}
	sort.Slice(towns, func(i, j int) bool { return towns[i]["total"].(int) > towns[j]["total"].(int) })

	byStd := []gin.H{}
	for _, lv := range []string{"DB32-1A", "DB32-1B", "DB32-2"} {
		sa := stdMap[lv]
		var passMeta gin.H
		if sa.Tested > 0 {
			sa.PassRate = httputil.Round(float64(sa.Compliant)/float64(sa.Tested)*100, 1)
			staleWin := 180 * 24 * time.Hour
			if sa.CompAllIoT {
				staleWin = 15 * time.Minute
			}
			passMeta = t29rurMeta("measured", sa.CompAt, staleWin)
		} else {
			sa.PassRate = nil
			passMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		rowMeta := passMeta
		if sa.Total == 0 {
			rowMeta = t29rurMeta("missing", time.Time{}, 0)
		}
		byStd = append(byStd, ruralAttachMeta(gin.H{
			"level": sa.Level, "rule": sa.Rule, "total": sa.Total, "compliant": sa.Compliant,
			"testedCount": sa.Tested, "untestedCount": sa.Untested, "passRate": sa.PassRate,
			"passMeta": passMeta,
		}, rowMeta))
	}

	camOnline := 0
	for _, cm := range cams {
		if cm.Online {
			camOnline++
		}
	}

	nTot := float64(len(stations))
	var normalRunRate any
	if runComplete && totExp > 0 {
		normalRunRate = httputil.Round(float64(totNorm)/float64(totExp)*100, 1)
	}
	var avgRespH, avgFixH, fix24Rate any
	if fRespN > 0 {
		avgRespH = httputil.Round(sumRespH/float64(fRespN), 1)
	}
	if fFixN > 0 {
		avgFixH = httputil.Round(sumFixH/float64(fFixN), 1)
		fix24Rate = httputil.Round(float64(fFix24N)/float64(fFixN)*100, 1)
	}
	var camRate any
	if len(cams) > 0 {
		camRate = httputil.Round(float64(camOnline)/float64(len(cams))*100, 1)
	}
	var avgLoad any
	if nTot > 0 {
		avgLoad = httputil.Round(loadSum/nTot, 1)
	}
	instantRunRate := any(nil)
	compliantRate := any(nil)
	overallOnlineRate := any(nil)
	if nTot > 0 {
		instantRunRate = httputil.Round(float64(runN)/nTot*100, 1)
		overallOnlineRate = httputil.Round(float64(onlineN)/nTot*100, 1)
	}
	if testedN > 0 {
		compliantRate = httputil.Round(float64(compN)/float64(testedN)*100, 1)
	}

	compStaleWin := 180 * 24 * time.Hour
	if compAllIoT {
		compStaleWin = 15 * time.Minute
	}
	complianceMeta := t29rurMeta("missing", time.Time{}, 0)
	if testedN > 0 {
		complianceMeta = t29rurMeta("measured", compAt, compStaleWin)
	}

	kpi := gin.H{
		"total": len(stations), "capacity": httputil.Round(capSum, 0), "households": hhSum, "avgLoad": avgLoad,
		"runningCount": runN, "instantRunRate": instantRunRate, "normalRunRate": normalRunRate,
		"normalDays": totNorm, "expectedDays": totExp,
		"compliantCount": compN, "compliantRate": compliantRate,
		"testedCount": testedN, "untestedCount": untestedN, "complianceDenominator": testedN,
		"onlineCount": onlineN, "onlineRate": overallOnlineRate, "offlineCount": offN, "offlineOver24h": off24N,
		"faultCount": faultN, "powerAnomalyCount": pwrAnomN, "cameraTotal": len(cams), "cameraOnline": camOnline,
		"cameraOnlineRate": camRate, "videoPendingEvents": len(evs), "faultTotal": len(faults),
		"faultOpen": fOpen, "avgRespH": avgRespH, "avgFixH": avgFixH,
		"fix24hRate": fix24Rate, "overdue48hCount": fOver48N,
	}

	statFields := gin.H{}
	for _, key := range []string{"total", "capacity", "households", "avgLoad", "runningCount", "instantRunRate", "normalRunRate", "normalDays", "expectedDays", "onlineCount", "onlineRate", "offlineCount", "offlineOver24h", "faultCount", "powerAnomalyCount"} {
		statFields[key] = kpi[key]
	}
	_, statKpiMeta := t29rurStatisticMeta(statFields, "seed", overviewAt, len(stations) > 0, 15*time.Minute)
	if !runComplete {
		for _, key := range []string{"normalRunRate", "normalDays", "expectedDays", "offlineCount", "offlineOver24h", "powerAnomalyCount"} {
			statKpiMeta[key] = t29rurMeta("missing", time.Time{}, 0)
			kpi[key] = nil
		}
	}
	if len(stations) > 0 && hbMeasuredCount == len(stations) {
		hbMeta := t29rurMeta("measured", hbIotAt, 15*time.Minute)
		for _, key := range []string{"runningCount", "instantRunRate", "onlineCount", "onlineRate", "offlineCount", "offlineOver24h"} {
			statKpiMeta[key] = hbMeta
		}
		kpi["offlineCount"] = offN
		kpi["offlineOver24h"] = off24N
	}

	statKpiMeta["compliantRate"] = complianceMeta
	statKpiMeta["compliantCount"] = complianceMeta
	if testedN == 0 {
		kpi["compliantCount"] = nil
		kpi["compliantRate"] = nil
	}
	if len(stations) > 0 {
		countMetaAt := compAt
		if countMetaAt.IsZero() {
			countMetaAt = overviewAt
			if countMetaAt.IsZero() {
				countMetaAt = now
			}
		}
		countMeta := t29rurMeta("measured", countMetaAt, compStaleWin)
		statKpiMeta["testedCount"] = countMeta
		statKpiMeta["untestedCount"] = countMeta
		statKpiMeta["complianceDenominator"] = countMeta
	} else {
		missMeta := t29rurMeta("missing", time.Time{}, 0)
		statKpiMeta["testedCount"] = missMeta
		statKpiMeta["untestedCount"] = missMeta
		statKpiMeta["complianceDenominator"] = missMeta
	}

	faultFields := gin.H{"faultTotal": kpi["faultTotal"], "faultOpen": kpi["faultOpen"], "avgRespH": avgRespH, "avgFixH": avgFixH, "fix24hRate": fix24Rate, "overdue48hCount": kpi["overdue48hCount"]}
	_, faultKpiMeta := t29rurStatisticMeta(faultFields, "estimated", faultAt, len(faults) > 0, 90*24*time.Hour)
	videoFields := gin.H{"cameraTotal": kpi["cameraTotal"], "cameraOnline": kpi["cameraOnline"], "cameraOnlineRate": camRate}
	_, videoKpiMeta := t29rurStatisticMeta(videoFields, "seed", cameraAt, len(cams) > 0, 15*time.Minute)
	eventFields := gin.H{"videoPendingEvents": pendingEventN}
	_, eventKpiMeta := t29rurStatisticMeta(eventFields, "seed", eventAt, len(evs) > 0, 7*24*time.Hour)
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

	runRateSource := "missing"
	if runComplete && totExp > 0 {
		runRateSource = "seed"
	}

	resp.OK(c, gin.H{
		"kpi": kpi, "kpiMeta": kpiMeta,
		"byStd":                 byStd,
		"towns":                 towns,
		"offlineTop":            offlineList,
		"powerTop":              powerList,
		"testedCount":           testedN,
		"untestedCount":         untestedN,
		"complianceDenominator": testedN,
		"complianceMeta":        complianceMeta,
		"runRateSource":         runRateSource,
		"runRateMeta":           kpiMeta["normalRunRate"],
		"caliber":               "正常运行率来源于 rural_run_stats 近30日运行天数台账（seed 演示口径，非实时物联网累计）；出水达标率优先取 rural_station 绑定物联网最新实测（iot_point_latest，source=mqtt、q=0、未过期）其次取最新化验抽检（dr_rural_samples），无化验且无有效实测的未测站不进入分母并单列 untestedCount；连续≥2日0电量视为疑似停机",
		"dataMeta":              statMeta, "faultMeta": faultMeta, "videoMeta": cameraMeta,
		"eventMeta": t29rurMeta("seed", eventAt, 7*24*time.Hour),
	})
}

// 2. GET /rural/geo：全量农污站点与离线/电量/视频属性（供 Map3D 三态着色）
func (h *H) ruralT25Geo(c *gin.Context) {
	sc := ruralPlantScope(c)
	plantIDs := mw.Get(c).PlantIDs
	now := time.Now()
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, plant_id, lng, lat, status, compliant, name, code, town, capacity, updated_at").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, offline_hours, daily_kwh, zero_power_days, power_anomaly, std_level, last_heartbeat").Find(&stats)
	statMap := map[uint]RuralRunStat{}
	for _, s := range stats {
		statMap[s.StationID] = s
	}
	iotMap := t29rurLoadIotLatest(h.DB, stations, now)
	latestSamples, _ := t29rurLatestSamplesMap(h.DB, plantIDs)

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
		stIot := iotMap[st.ID]

		metaAt := rs.LastHeartbeat
		metaSrc := "seed"
		if metaAt.IsZero() && !hasStat {
			metaSrc = "missing"
		}
		meta := t29rurMeta(metaSrc, metaAt, 15*time.Minute)

		offlineHours, dailyKwh, zeroDays, powerAnom, stdLevel := any(rs.OfflineHours), any(rs.DailyKwh), any(rs.ZeroPowerDays), any(rs.PowerAnomaly), any(rs.StdLevel)
		if !hasStat || rs.LastHeartbeat.IsZero() {
			offlineHours, dailyKwh, zeroDays, powerAnom, stdLevel = nil, nil, nil, nil, nil
			meta = t29rurMeta("missing", time.Time{}, 0)
		}

		effStatus := st.Status
		iotLatestAt := time.Time{}
		hasIotLive := false
		if stIot != nil {
			if hb, ok := stIot.Points["heartbeat"]; ok && hb.Measured && hb.Value != nil {
				hasIotLive = true
				if hb.AsOf != nil && hb.AsOf.After(iotLatestAt) {
					iotLatestAt = *hb.AsOf
				}
				if *hb.Value >= 1 {
					if effStatus != "fault" {
						effStatus = "running"
					}
					offlineHours = 0.0
				} else {
					effStatus = "offline"
					if hb.AsOf != nil {
						offlineHours = httputil.Round(math.Max(0, now.Sub(*hb.AsOf).Hours()), 1)
					}
				}
			}
			if ep, ok := stIot.Points["energy"]; ok && ep.Measured && ep.Value != nil {
				hasIotLive = true
				if ep.AsOf != nil && ep.AsOf.After(iotLatestAt) {
					iotLatestAt = *ep.AsOf
				}
				dailyKwh = *ep.Value
				if *ep.Value > 0 {
					zeroDays = 0
					powerAnom = false
				}
			}
			for _, p := range []string{"cod", "nh3", "tp"} {
				if pv, ok := stIot.Points[p]; ok && pv.Measured && pv.AsOf != nil && pv.AsOf.After(iotLatestAt) {
					hasIotLive = true
					iotLatestAt = *pv.AsOf
				}
			}
		}
		if hasIotLive {
			meta = t29rurMeta("measured", iotLatestAt, 15*time.Minute)
		}

		var rsPtr *RuralRunStat
		if hasStat {
			rsPtr = &rs
		}
		var smpPtr *DrRuralSample
		if smp, hasSmp := latestSamples[st.ID]; hasSmp {
			smpPtr = &smp
		}
		compRes := t29rurResolveCompliance(st, rsPtr, stIot, smpPtr)
		compFlag := true
		compStatus := "untested"
		if compRes.Tested {
			compFlag = compRes.Pass
			if compRes.Pass {
				compStatus = "pass"
			} else {
				compStatus = "fail"
			}
		}

		out = append(out, ruralAttachMeta(gin.H{
			"id": st.ID, "lng": st.Lng, "lat": st.Lat, "st": effStatus, "comp": compFlag,
			"tested": compRes.Tested, "compStatus": compStatus, "compSource": compRes.Source,
			"name": st.Name, "code": st.Code, "town": st.Town, "cap": st.Capacity,
			"offlineH": offlineHours, "dailyKwh": dailyKwh, "zeroDays": zeroDays,
			"powerAnom": powerAnom, "stdLevel": stdLevel,
			"hasCam": hasCam, "camOn": camOn, "camPend": evCnt[st.ID],
			"iotLatest": t29rurIotPayload(stIot),
		}, meta))
	}
	resp.OK(c, out)
}

// 3. GET /rural/vendors：R03 运维单位合同三率（正常运行率 / 出水达标率 / 巡检到位率）
func (h *H) ruralT25Vendors(c *gin.Context) {
	sc := ruralPlantScope(c)
	plantIDs := mw.Get(c).PlantIDs
	now := time.Now()
	var stations []model.RuralStation
	h.DB.Scopes(sc).Select("id, plant_id, code, town, capacity, status, compliant, updated_at").Find(&stations)
	var stats []RuralRunStat
	h.DB.Scopes(sc).Select("station_id, expected_days, normal_days, power_anomaly, std_level, cod_limit, nh3_limit, tp_limit, last_heartbeat").Find(&stats)
	statMap := map[uint]RuralRunStat{}
	for _, s := range stats {
		statMap[s.StationID] = s
	}
	iotMap := t29rurLoadIotLatest(h.DB, stations, now)
	latestSamples, sampleCounts := t29rurLatestSamplesMap(h.DB, plantIDs)

	var cons []RuralVendorContract
	h.DB.Scopes(sc).Find(&cons)
	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(sc).Find(&faults)
	}

	type agg struct {
		Vendor                                string
		Towns                                 map[string]bool
		Stations                              int
		ExpDays                               int
		NormDays                              int
		TestedStations                        int
		UntestedStations                      int
		TestedPass                            int
		CompAllIoT                            bool
		Samples                               int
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
	ensure := func(v string) *agg {
		if m[v] == nil {
			m[v] = &agg{Vendor: v, Towns: map[string]bool{}, TargetRun: 95, TargetPass: 92, TargetInspect: 95, CompAllIoT: true}
		}
		return m[v]
	}

	for _, st := range stations {
		v := drVendorOf(st.Town)
		a := ensure(v)
		a.Stations++
		a.StationAt = ruralOldestTime(a.StationAt, st.UpdatedAt)
		a.Towns[st.Town] = true
		stIot := iotMap[st.ID]
		effStatus := st.Status
		if stIot != nil {
			if hb, ok := stIot.Points["heartbeat"]; ok && hb.Measured && hb.Value != nil {
				if *hb.Value >= 1 {
					if effStatus != "fault" {
						effStatus = "running"
					}
				} else {
					effStatus = "offline"
				}
			}
		}
		if effStatus != "offline" {
			a.Online++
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

		a.Samples += sampleCounts[st.ID]
		var rsPtr *RuralRunStat
		if ok {
			rsPtr = &rs
		}
		var smpPtr *DrRuralSample
		if smp, hasSmp := latestSamples[st.ID]; hasSmp {
			smpPtr = &smp
		}
		compRes := t29rurResolveCompliance(st, rsPtr, stIot, smpPtr)
		if compRes.Tested {
			a.TestedStations++
			a.SampleAt = ruralOldestTime(a.SampleAt, compRes.AsOf)
			if !compRes.FromIoT {
				a.CompAllIoT = false
			}
			if compRes.Pass {
				a.TestedPass++
			}
		} else {
			a.UntestedStations++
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
		var passValue any
		var compliantValue any
		passRate := 0.0
		if a.TestedStations > 0 {
			passRate = float64(a.TestedPass) / float64(a.TestedStations) * 100
			passValue = httputil.Round(passRate, 1)
			compliantValue = a.TestedPass
		}
		var inspectRate any
		if a.InspectPlan > 0 {
			inspectRate = httputil.Round(float64(a.InspectDone)/float64(a.InspectPlan)*100, 1)
		}
		var allMet any
		if inspectRate != nil && passValue != nil && a.Contracts > 0 && a.Stations > 0 && a.ExpDays > 0 && a.MissingStats == 0 {
			allMet = runRate >= a.TargetRun && passRate >= a.TargetPass && inspectRate.(float64) >= a.TargetInspect
		}
		var respH, fixH any
		if a.NResp > 0 {
			respH = httputil.Round(a.RespH/float64(a.NResp), 1)
		}
		if a.NFix > 0 {
			fixH = httputil.Round(a.FixH/float64(a.NFix), 1)
		}
		var runValue any
		if a.ExpDays > 0 && a.MissingStats == 0 {
			runValue = httputil.Round(runRate, 1)
		}
		var onlineRate any
		if a.Stations > 0 {
			onlineRate = httputil.Round(float64(a.Online)/float64(a.Stations)*100, 1)
		}
		row := gin.H{
			"vendor":            a.Vendor,
			"towns":             len(a.Towns),
			"stations":          a.Stations,
			"testedStations":    a.TestedStations,
			"untestedStations":  a.UntestedStations,
			"untestedCount":     a.UntestedStations,
			"compliant":         compliantValue,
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
		meta := t29rurMeta("seed", a.RunAt, 15*time.Minute)
		if a.Stations == 0 || a.MissingStats > 0 {
			meta = t29rurMeta("missing", time.Time{}, 0)
		}
		passMeta := t29rurMeta("missing", time.Time{}, 0)
		if a.TestedStations > 0 {
			staleWin := 180 * 24 * time.Hour
			if a.CompAllIoT {
				staleWin = 15 * time.Minute
			}
			passMeta = t29rurMeta("measured", a.SampleAt, staleWin)
		}
		metricMeta := gin.H{
			"runRate":     t29rurMeta("seed", a.RunAt, 15*time.Minute),
			"passRate":    passMeta,
			"compliant":   passMeta,
			"inspectRate": t29rurMeta("seed", a.InspectAt, 90*24*time.Hour),
			"avgRespH":    t29rurMeta("missing", time.Time{}, 0),
			"avgFixH":     t29rurMeta("missing", time.Time{}, 0),
		}
		if a.ExpDays == 0 || a.MissingStats > 0 {
			metricMeta["runRate"] = t29rurMeta("missing", time.Time{}, 0)
		}
		if a.InspectPlan == 0 {
			metricMeta["inspectRate"] = t29rurMeta("missing", time.Time{}, 0)
		}
		if a.NResp > 0 {
			metricMeta["avgRespH"] = t29rurMeta("estimated", faultAtByVendor[a.Vendor], 90*24*time.Hour)
		}
		if a.NFix > 0 {
			metricMeta["avgFixH"] = t29rurMeta("estimated", faultAtByVendor[a.Vendor], 90*24*time.Hour)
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
		"caliber": "R03 运维合同三率：正常运行率来源于 rural_run_stats 台账（seed 演示口径） / 出水达标率仅统计有实测或化验站点的达标占比（未测站不进分母并单列 untestedCount） / 巡检到位率来源于合同台账（seed）；正式考核打分见 /biz/assess",
	})
}

// 4. GET /rural/stations/:id/detail：单站完整详情（运行率、电量、设备、抽检、故障、视频摘要）
func (h *H) ruralT25StationDetail(c *gin.Context) {
	sc := ruralPlantScope(c)
	now := time.Now()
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
	runRateMeta := t29rurMeta("missing", time.Time{}, 0)
	if hasRunStat && rs.ExpectedDays > 0 {
		runPct = httputil.Round(float64(rs.NormalDays)/float64(rs.ExpectedDays)*100, 1)
		runRateMeta = t29rurMeta("seed", rs.LastHeartbeat, 15*time.Minute)
	}

	iotMap := t29rurLoadIotLatest(h.DB, []model.RuralStation{st}, now)
	stIot := iotMap[st.ID]

	runStat := gin.H{"stationId": st.ID, "plantId": st.PlantID, "expectedDays": nil, "normalDays": nil, "stdLevel": rs.StdLevel, "codLimit": rs.CodLimit, "nh3Limit": rs.Nh3Limit, "tpLimit": rs.TpLimit, "lastHeartbeat": nil, "offlineHours": nil, "dailyKwh": nil, "zeroPowerDays": nil, "powerAnomaly": nil}
	if hasRunStat {
		runStat["expectedDays"], runStat["normalDays"] = rs.ExpectedDays, rs.NormalDays
		runStat["lastHeartbeat"], runStat["offlineHours"] = rs.LastHeartbeat, rs.OfflineHours
		runStat["dailyKwh"], runStat["zeroPowerDays"], runStat["powerAnomaly"] = rs.DailyKwh, rs.ZeroPowerDays, rs.PowerAnomaly
	}
	statMeta := t29rurMeta("seed", rs.LastHeartbeat, 15*time.Minute)
	if !hasRunStat {
		statMeta = t29rurMeta("missing", time.Time{}, 0)
	}

	iotLiveAt := time.Time{}
	hasLiveRunStat := false
	if stIot != nil {
		if hb, ok := stIot.Points["heartbeat"]; ok && hb.Measured && hb.Value != nil {
			hasLiveRunStat = true
			if hb.AsOf != nil {
				iotLiveAt = *hb.AsOf
				runStat["lastHeartbeat"] = *hb.AsOf
			}
			if *hb.Value >= 1 {
				runStat["offlineHours"] = 0.0
				if st.Status != "fault" {
					st.Status = "running"
				}
			} else {
				st.Status = "offline"
				if hb.AsOf != nil {
					runStat["offlineHours"] = httputil.Round(math.Max(0, now.Sub(*hb.AsOf).Hours()), 1)
				}
			}
		}
		if ep, ok := stIot.Points["energy"]; ok && ep.Measured && ep.Value != nil {
			hasLiveRunStat = true
			if ep.AsOf != nil && ep.AsOf.After(iotLiveAt) {
				iotLiveAt = *ep.AsOf
			}
			runStat["dailyKwh"] = *ep.Value
			if *ep.Value > 0 {
				runStat["zeroPowerDays"] = 0
				runStat["powerAnomaly"] = false
			}
		}
	}
	if hasLiveRunStat {
		statMeta = t29rurMeta("measured", iotLiveAt, 15*time.Minute)
	}

	var devs []model.Device
	h.DB.Scopes(sc).Where("station_type = ? AND station_id = ?", "rural", st.ID).Order("id").Find(&devs)
	var samples []DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(sc).Where("station_id = ?", st.ID).Order("sampled_at desc, id desc").Limit(12).Find(&samples)
	}
	var smpPtr *DrRuralSample
	var latestLab DrRuralSample
	if h.DB.Migrator().HasTable(&DrRuralSample{}) {
		h.DB.Scopes(sc).Where("station_id = ? AND source = ?", st.ID, "lab").Order("sampled_at desc, id desc").Limit(1).Find(&latestLab)
	}
	if latestLab.ID > 0 {
		smpPtr = &latestLab
	}
	var rsPtr *RuralRunStat
	if hasRunStat {
		rsPtr = &rs
	}
	compRes := t29rurResolveCompliance(st, rsPtr, stIot, smpPtr)
	compStale := 180 * 24 * time.Hour
	if compRes.FromIoT {
		compStale = 15 * time.Minute
	}
	compMeta := t29rurMeta("missing", time.Time{}, 0)
	if compRes.Tested {
		compMeta = t29rurMeta(compRes.Source, compRes.AsOf, compStale)
	}
	var compliantVal any
	if compRes.Tested {
		compliantVal = compRes.Pass
		st.Compliant = compRes.Pass
	}
	complianceObj := ruralAttachMeta(gin.H{
		"tested":    compRes.Tested,
		"compliant": compliantVal,
		"stdLevel":  compRes.StdLevel,
		"cod":       compRes.Cod,
		"nh3":       compRes.Nh3,
		"tp":        compRes.Tp,
		"codLimit":  compRes.CodLimit,
		"nh3Limit":  compRes.Nh3Limit,
		"tpLimit":   compRes.TpLimit,
	}, compMeta)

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
		"runRateMeta":  runRateMeta,
		"compliance":   complianceObj,
		"iotLatest":    t29rurIotPayload(stIot),
		"devices":      devs,
		"samples":      t29rurcSamplePayloads(samples),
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
	iotMap := t29rurLoadIotLatest(h.DB, []model.RuralStation{st}, time.Now())
	stIot := iotMap[st.ID]
	seriesAt := time.Time{}
	for _, point := range series {
		if point["quality"] == "missing" {
			continue
		}
		if at, ok := point["timestamp"].(time.Time); ok && at.After(seriesAt) {
			seriesAt = at
		}
	}
	seriesMeta := t29rurMeta(srcMode, seriesAt, 2*time.Hour)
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
		payload := t29rurcSamplePayload(s)
		payload["ts"] = s.SampledAt.UnixMilli()
		sampleSource := t29rurcSampleSource(s.Source)
		source := "missing"
		if sampleSource == "lab" {
			source = "measured"
		} else if sampleSource == "seed" {
			source = "seed"
		}
		stale := time.Duration(0)
		if source != "missing" {
			stale = 180 * 24 * time.Hour
		}
		samplePts = append(samplePts, ruralAttachMeta(payload, t29rurMeta(source, s.SampledAt, stale)))
	}
	resp.OK(c, gin.H{
		"station": st,
		"limits": gin.H{
			"stdLevel": rs.StdLevel, "cod": rs.CodLimit, "nh3": rs.Nh3Limit, "tp": rs.TpLimit,
			"standard": "DB32/3462-2020 江苏省农村生活污水处理设施水污染物排放标准",
		},
		"series":    series,
		"samples":   samplePts,
		"iotLatest": t29rurIotPayload(stIot),
		"dataMeta":  seriesMeta,
		"caliber":   "优先读取 rural_station 绑定 iot_point_latest 实测值（source=mqtt、q=0、未过期），其余时段为固定演示样本；Q 异常、过期或缺失小时留空，不补点、不插值。",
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
			"dataMeta":  t29rurMeta("missing", time.Time{}, 0),
			"eventMeta": t29rurMeta("missing", time.Time{}, 0), "readOnly": true,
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
		}, t29rurMeta("seed", e.OccurredAt, 7*24*time.Hour)))
	}
	resp.OK(c, gin.H{
		"station": st, "camera": cam, "pending": pendN, "events": eventRows,
		"dataMeta":  t29rurMeta("seed", cam.UpdatedAt, 15*time.Minute),
		"eventMeta": t29rurMeta("seed", eventAt, 7*24*time.Hour), "readOnly": true,
	})
}

// Keep the previous handler name for internal callers while the router uses the expanded R06 contract.
func (h *H) ruralT25FaultsSLA(c *gin.Context) {
	h.ruralT26FaultsSLA(c)
}
