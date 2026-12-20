// 驾驶舱扩展接口（T12）：城市数字孪生、经营成本、项目建设、安全监管
// 规范：只在本文件新增路由与表，所有查询按 mw.Get(c).PlantIDs 过滤；新表在注册时 AutoMigrate，
// 演示数据由 POST /cockpit/projects/init、/cockpit/safety/init 生成（GET 时表为空也会自动生成），不改 seed。
package handler

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"time"

	"swplatform/internal/dsl"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

// ===================== 新表 =====================

// CockpitProject 项目建设（表名 projects）
type CockpitProject struct {
	model.Base
	Code     string     `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string     `gorm:"size:128" json:"name"`
	Type     string     `gorm:"size:16;index" json:"type"` // 提标改造|管网修复|泵站|农污|信息化
	PlantID  uint       `gorm:"index" json:"plantId"`
	Budget   float64    `json:"budget"` // 万元
	Spent    float64    `json:"spent"`  // 万元
	Start    time.Time  `json:"start"`
	PlanEnd  time.Time  `json:"planEnd"`
	ActEnd   *time.Time `json:"actEnd"`
	Progress float64    `json:"progress"`                    // 实际进度 %
	Status   string     `gorm:"size:16;index" json:"status"` // 规划|招标|在建|验收|完工
	Owner    string     `gorm:"size:32" json:"owner"`
	Lng      float64    `json:"lng"`
	Lat      float64    `json:"lat"`
	Note     string     `gorm:"size:255" json:"note"`
	// 计算字段
	PlantName  string  `gorm:"-" json:"plantName"`
	PlanProg   float64 `gorm:"-" json:"planProgress"` // 按时间折算的计划进度 %
	Lag        float64 `gorm:"-" json:"lag"`          // 计划进度 - 实际进度
	DaysLeft   int     `gorm:"-" json:"daysLeft"`
	DelayRisk  float64 `gorm:"-" json:"delayRisk"` // 0-100
	RiskReason string  `gorm:"-" json:"riskReason"`
	SpendRate  float64 `gorm:"-" json:"spendRate"` // 投资完成率 %
	OnSchedule bool    `gorm:"-" json:"onSchedule"`
	Delayed    bool    `gorm:"-" json:"delayed"`
}

func (CockpitProject) TableName() string { return "projects" }

// SafetyHazard 隐患排查（表名 safety_hazards）
type SafetyHazard struct {
	model.Base
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	Category  string     `gorm:"size:16" json:"category"` // 有限空间|危化品|用电|机械|消防|高处作业|交通
	Level     string     `gorm:"size:8" json:"level"`     // 重大|较大|一般
	Location  string     `gorm:"size:64" json:"location"`
	Title     string     `gorm:"size:128" json:"title"`
	Finder    string     `gorm:"size:32" json:"finder"`
	Owner     string     `gorm:"size:32" json:"owner"`
	FoundAt   time.Time  `json:"foundAt"`
	Deadline  time.Time  `json:"deadline"`
	Status    string     `gorm:"size:16;index" json:"status"` // 待整改|整改中|待验收|已闭环
	Measure   string     `gorm:"size:255" json:"measure"`
	ClosedAt  *time.Time `json:"closedAt"`
	PlantName string     `gorm:"-" json:"plantName"`
	Overdue   bool       `gorm:"-" json:"overdue"`
}

func (SafetyHazard) TableName() string { return "safety_hazards" }

// SafetyPermit 有限空间/危险作业票（表名 safety_permits）
type SafetyPermit struct {
	model.Base
	Code      string    `gorm:"size:32;uniqueIndex" json:"code"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	Kind      string    `gorm:"size:16" json:"kind"` // 有限空间|动火|高处|临时用电|吊装
	Location  string    `gorm:"size:64" json:"location"`
	Leader    string    `gorm:"size:32" json:"leader"`
	Guardian  string    `gorm:"size:32" json:"guardian"`
	Workers   int       `json:"workers"`
	GasO2     float64   `json:"gasO2"`  // %VOL
	GasH2S    float64   `json:"gasH2S"` // ppm
	GasCH4    float64   `json:"gasCH4"` // %LEL
	StartAt   time.Time `json:"startAt"`
	EndAt     time.Time `json:"endAt"`
	Status    string    `gorm:"size:16" json:"status"` // 待审批|作业中|已完成|已作废
	PlantName string    `gorm:"-" json:"plantName"`
}

func (SafetyPermit) TableName() string { return "safety_permits" }

// SafetyChemical 危化品台账（表名 safety_chemicals）
type SafetyChemical struct {
	model.Base
	PlantID   uint      `gorm:"index" json:"plantId"`
	Name      string    `gorm:"size:32" json:"name"`
	Hazard    string    `gorm:"size:32" json:"hazard"` // 危险类别
	Unit      string    `gorm:"size:8" json:"unit"`
	Stock     float64   `json:"stock"`
	MaxStock  float64   `json:"maxStock"`
	Location  string    `gorm:"size:64" json:"location"`
	Keeper    string    `gorm:"size:32" json:"keeper"`
	CheckedAt time.Time `json:"checkedAt"`
	PlantName string    `gorm:"-" json:"plantName"`
}

func (SafetyChemical) TableName() string { return "safety_chemicals" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.DB.AutoMigrate(&CockpitProject{}, &SafetyHazard{}, &SafetyPermit{}, &SafetyChemical{})
		a.GET("/cockpit/twin/summary", h.ckTwinSummary)
		a.GET("/cockpit/twin/layer", h.ckTwinLayer)
		a.GET("/cockpit/twin/plant/:id", h.ckTwinPlant)
		a.GET("/cockpit/twin/replay", h.ckTwinReplay)
		a.GET("/cockpit/cost", h.ckCost)
		a.GET("/cockpit/projects", h.ckProjects)
		a.POST("/cockpit/projects/init", h.ckProjectsInit)
		a.GET("/cockpit/safety", h.ckSafety)
		a.POST("/cockpit/safety/init", h.ckSafetyInit)
		a.PATCH("/cockpit/safety/hazards/:id", h.ckHazardUpdate)
	})
}

func r1(v float64) float64 { return httputil.Round1(v) }
func r2(v float64) float64 { return httputil.Round2(v) }

// plantGeo 厂站坐标（取自组织树）
func (h *H) plantGeo(ids []uint) []gin.H {
	var ps []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&ps)
	out := []gin.H{}
	for _, p := range ps {
		var o model.Org
		h.DB.First(&o, p.OrgID)
		out = append(out, gin.H{"id": p.ID, "orgId": p.OrgID, "name": p.Name, "shortName": p.ShortName, "capacity": p.Capacity,
			"process": p.Process, "district": p.District, "lng": o.Lng, "lat": o.Lat})
	}
	return out
}

// ===================== 城市数字孪生 =====================

// ckTwinSummary 图层计数 + 片区内涝风险评分 + 厂站点位
// 片区风险 = 0.6×管段平均风险 + 0.25×高风险(≥70)管段占比×4(封顶100) + 0.15×近72h片区液位峰值占限值比×100(封顶100)
func (h *H) ckTwinSummary(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	cnt := func(m any, where string, args ...any) int64 {
		var n int64
		q := h.DB.Model(m).Where("plant_id IN ?", ids)
		if where != "" {
			q = q.Where(where, args...)
		}
		q.Count(&n)
		return n
	}
	var segLen []struct {
		Kind string
		L    float64
		N    int64
	}
	h.DB.Model(&model.PipeSegment{}).Select("kind, sum(length)/1000 as l, count(*) as n").Where("plant_id IN ?", ids).Group("kind").Scan(&segLen)
	lens := gin.H{}
	for _, s := range segLen {
		lens[s.Kind] = gin.H{"km": r1(s.L), "n": s.N}
	}
	counts := gin.H{
		"plant":     len(ids),
		"pump":      cnt(&model.PumpStation{}, "kind <> ?", "storage"),
		"storage":   cnt(&model.PumpStation{}, "kind = ?", "storage"),
		"outfall":   cnt(&model.Outfall{}, ""),
		"river":     cnt(&model.MonitorPoint{}, "kind = ? AND target = ?", "quality", "outfall"),
		"household": cnt(&model.Household{}, ""),
		"rural":     cnt(&model.RuralStation{}, ""),
		"monitor":   cnt(&model.MonitorPoint{}, ""),
		"online":    cnt(&model.MonitorPoint{}, "online = ?", true),
		"pipes":     lens,
	}

	// 片区风险
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	var agg []struct {
		ZoneID uint
		Avg    float64
		N      int64
		High   int64
		L      float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("zone_id, avg(risk) as avg, count(*) as n, sum(case when risk >= 70 then 1 else 0 end) as high, sum(length)/1000 as l").
		Where("plant_id IN ?", ids).Group("zone_id").Scan(&agg)
	am := map[uint]int{}
	for i, a := range agg {
		am[a.ZoneID] = i
	}
	// 近 72h 片区检查井液位峰值占限值比
	var pts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind = ? AND target = ?", ids, "level", "manhole").Find(&pts)
	mhZone := map[uint]uint{}
	if len(pts) > 0 {
		var mids []uint
		for _, p := range pts {
			mids = append(mids, p.TargetID)
		}
		var mhs []model.Manhole
		h.DB.Select("id, zone_id").Where("id IN ?", mids).Find(&mhs)
		for _, m := range mhs {
			mhZone[m.ID] = m.ZoneID
		}
	}
	peak := h.pointPeakRatio(pts, 72)
	zPeak := map[uint]float64{}
	for _, p := range pts {
		z := mhZone[p.TargetID]
		if v := peak[p.ID]; v > zPeak[z] {
			zPeak[z] = v
		}
	}
	type zr struct {
		model.DrainZone
		PlantName string  `json:"plantName"`
		AvgRisk   float64 `json:"avgRisk"`
		HighRisk  int64   `json:"highRisk"`
		Segments  int64   `json:"segments"`
		PipeKm    float64 `json:"pipeKm"`
		LevelPeak float64 `json:"levelPeak"` // 液位峰值占限值比
		Score     float64 `json:"score"`
		Heat      float64 `json:"heat"`
		Grade     string  `json:"grade"`
	}
	names := h.plantNames(ids)
	zout := []zr{}
	for _, z := range zones {
		x := zr{DrainZone: z, PlantName: names[z.PlantID], LevelPeak: r2(zPeak[z.ID])}
		if i, ok := am[z.ID]; ok {
			a := agg[i]
			x.AvgRisk, x.HighRisk, x.Segments, x.PipeKm = r1(a.Avg), a.High, a.N, r1(a.L)
			share := 0.0
			if a.N > 0 {
				share = float64(a.High) / float64(a.N) * 100
			}
			x.Score = r1(0.6*a.Avg + 0.25*math.Min(100, share*4) + 0.15*math.Min(100, zPeak[z.ID]*100))
		}
		zout = append(zout, x)
	}
	sort.Slice(zout, func(i, j int) bool { return zout[i].Score > zout[j].Score })
	// 热力值：片区评分在当前范围内归一化（0-100），等级按热力值划分
	if len(zout) > 0 {
		mx, mn := zout[0].Score, zout[len(zout)-1].Score
		for i := range zout {
			hv := 100.0
			if mx > mn {
				hv = (zout[i].Score - mn) / (mx - mn) * 100
			}
			zout[i].Heat = r1(hv)
			switch {
			case hv >= 75:
				zout[i].Grade = "高"
			case hv >= 45:
				zout[i].Grade = "中"
			case hv >= 20:
				zout[i].Grade = "低"
			default:
				zout[i].Grade = "正常"
			}
		}
	}
	resp.OK(c, gin.H{"counts": counts, "zones": zout, "plants": h.plantGeo(ids),
		"formula": "片区风险 = 0.6×管段平均风险 + 0.25×高风险管段占比×4 + 0.15×近72h液位峰值占限值比×100（各项封顶100）"})
}

// pointPeakRatio 监测点近 hours 小时峰值 / 限值
func (h *H) pointPeakRatio(pts []model.MonitorPoint, hours int) map[uint]float64 {
	out := map[uint]float64{}
	if len(pts) == 0 {
		return out
	}
	lim := map[uint]float64{}
	var pids []uint
	for _, p := range pts {
		if p.Limit > 0 {
			lim[p.ID] = p.Limit
			pids = append(pids, p.ID)
		}
	}
	var rows []struct {
		PointID uint
		Mx      float64
	}
	for i := 0; i < len(pids); i += 800 {
		j := i + 800
		if j > len(pids) {
			j = len(pids)
		}
		var part []struct {
			PointID uint
			Mx      float64
		}
		h.DB.Model(&model.MonitorReading{}).Select("point_id, max(value) as mx").
			Where("point_id IN ? AND ts >= ?", pids[i:j], time.Now().Add(-time.Duration(hours)*time.Hour)).Group("point_id").Scan(&part)
		rows = append(rows, part...)
	}
	for _, r := range rows {
		out[r.PointID] = r.Mx / lim[r.PointID]
	}
	return out
}

// ckTwinLayer 按图层 + 视窗返回精简要素（≤8000）
// layer=pipe(minDiameter、kind 可选，口径同 /network/geo)|pump|storage|outfall|river|household|rural|monitor
func (h *H) ckTwinLayer(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	f := func(k string, d float64) float64 {
		v, err := strconv.ParseFloat(c.Query(k), 64)
		if err != nil {
			return d
		}
		return v
	}
	w, s, e, n := f("w", 119.8), f("s", 30.6), f("e", 121.5), f("n", 32.0)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8000"))
	if limit <= 0 || limit > 8000 {
		limit = 8000
	}
	layer := c.Query("layer")
	type feat struct {
		ID     uint    `json:"id"`
		Lng    float64 `json:"lng"`
		Lat    float64 `json:"lat"`
		Name   string  `json:"name"`
		Kind   string  `json:"kind"`
		Status string  `json:"status"`
		Extra  float64 `json:"x"`
	}
	var out []feat
	bbox := "lng BETWEEN ? AND ? AND lat BETWEEN ? AND ?"
	switch layer {
	case "pipe":
		minD, _ := strconv.Atoi(c.DefaultQuery("minDiameter", "0"))
		kind := c.Query("kind")
		var segs []struct {
			ID                     uint
			Kind                   string
			Diameter               int
			Risk                   float64
			Lng1, Lat1, Lng2, Lat2 float64
		}
		q := h.DB.Model(&model.PipeSegment{}).Select("id, kind, diameter, risk, lng1, lat1, lng2, lat2").
			Where("plant_id IN ? AND lng1 BETWEEN ? AND ? AND lat1 BETWEEN ? AND ? AND diameter >= ?", ids, w, e, s, n, minD)
		if kind != "" {
			q = q.Where("kind = ?", kind)
		}
		q.Order("diameter desc").Limit(limit).Scan(&segs)
		lines := make([][5]any, 0, len(segs))
		for _, x := range segs {
			lines = append(lines, [5]any{x.ID, x.Kind, x.Diameter, x.Risk, [4]float64{x.Lng1, x.Lat1, x.Lng2, x.Lat2}})
		}
		resp.OK(c, gin.H{"lines": lines, "truncated": len(segs) == limit})
		return
	case "pump", "storage":
		q := h.DB.Model(&model.PumpStation{}).Select("id, lng, lat, name, kind, status, capacity as extra").Where("plant_id IN ? AND "+bbox, ids, w, e, s, n)
		if layer == "storage" {
			q = q.Where("kind = ?", "storage")
		} else {
			q = q.Where("kind <> ?", "storage")
		}
		q.Limit(limit).Scan(&out)
	case "outfall":
		h.DB.Model(&model.Outfall{}).Select("id, lng, lat, code as name, kind, status, case when dry_flow then 1 else 0 end as extra").
			Where("plant_id IN ? AND "+bbox, ids, w, e, s, n).Limit(limit).Scan(&out)
	case "household":
		h.DB.Model(&model.Household{}).Select("id, lng, lat, name, industry as kind, risk as status, daily_flow as extra").
			Where("plant_id IN ? AND "+bbox, ids, w, e, s, n).Order("id").Limit(limit).Scan(&out)
	case "rural":
		h.DB.Model(&model.RuralStation{}).Select("id, lng, lat, name, process as kind, status, capacity as extra").
			Where("plant_id IN ? AND "+bbox, ids, w, e, s, n).Limit(limit).Scan(&out)
	case "river", "monitor":
		q := h.DB.Model(&model.MonitorPoint{}).Select("id, lng, lat, name, kind, case when online then 'online' else 'offline' end as status, last as extra").
			Where("plant_id IN ? AND "+bbox, ids, w, e, s, n)
		if layer == "river" {
			q = q.Where("kind = ? AND target = ?", "quality", "outfall")
		} else {
			q = q.Where("NOT (kind = ? AND target = ?)", "quality", "outfall")
		}
		q.Limit(limit).Scan(&out)
	default:
		resp.Fail(c, 400, "未知图层")
		return
	}
	resp.OK(c, gin.H{"list": out, "truncated": len(out) == limit})
}

// ckTwinPlant 选中污水厂：汇水片区 + 上游主干管网（≥600mm）+ 设施统计 + 关联泵站/排口/重点排水户（G04）
func (h *H) ckTwinPlant(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var zones []model.DrainZone
	h.DB.Where("plant_id = ?", id).Find(&zones)
	var segs []struct {
		ID                     uint
		Kind                   string
		Diameter               int
		Lng1, Lat1, Lng2, Lat2 float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("id, kind, diameter, lng1, lat1, lng2, lat2").
		Where("plant_id = ? AND kind <> ? AND diameter >= ?", id, "YS", 600).Order("diameter desc").Limit(8000).Scan(&segs)
	lines := make([][3]any, 0, len(segs))
	for _, x := range segs {
		lines = append(lines, [3]any{x.ID, x.Diameter, [4]float64{x.Lng1, x.Lat1, x.Lng2, x.Lat2}})
	}
	var p model.Plant
	h.DB.First(&p, id)
	var pumps, outs, hh, rural, segN, keyHHCount int64
	var km float64
	h.DB.Model(&model.PumpStation{}).Where("plant_id = ?", id).Count(&pumps)
	h.DB.Model(&model.Outfall{}).Where("plant_id = ?", id).Count(&outs)
	h.DB.Model(&model.Household{}).Where("plant_id = ?", id).Count(&hh)
	h.DB.Model(&model.Household{}).Where("plant_id = ? AND (level = ? OR risk = ?)", id, "重点", "高").Count(&keyHHCount)
	h.DB.Model(&model.RuralStation{}).Where("plant_id = ?", id).Count(&rural)
	h.DB.Model(&model.PipeSegment{}).Where("plant_id = ?", id).Count(&segN)
	h.DB.Model(&model.PipeSegment{}).Select("coalesce(sum(length),0)/1000").Where("plant_id = ?", id).Scan(&km)
	latest, _ := h.TS.Latest(id, []string{"inflow", "cod_out", "nh3_out", "tn_out", "tp_out"})
	var openAlarms int64
	h.DB.Model(&model.Alarm{}).Where("plant_id = ? AND status <> 'closed'", id).Count(&openAlarms)

	// G04：关联泵站液位、排口、重点排水户及摄像头
	var pumpList []model.PumpStation
	h.DB.Where("plant_id = ?", id).Order("level desc, id").Limit(30).Find(&pumpList)
	var pumpPts []model.MonitorPoint
	h.DB.Where("plant_id = ? AND kind = ? AND target = ?", id, "level", "pump").Find(&pumpPts)
	pumpLim := map[uint]float64{}
	for _, pt := range pumpPts {
		if pt.Limit > 0 {
			pumpLim[pt.TargetID] = pt.Limit
		}
	}
	pumpOut := make([]gin.H, 0, len(pumpList))
	for _, pm := range pumpList {
		lim := pumpLim[pm.ID]
		if lim <= 0 {
			lim = 4.0
		}
		pumpOut = append(pumpOut, gin.H{
			"id": pm.ID, "name": pm.Name, "kind": pm.Kind, "status": pm.Status,
			"level": r2(pm.Level), "limit": lim, "warnRatio": r2(pm.Level / lim),
			"capacity": pm.Capacity, "lng": pm.Lng, "lat": pm.Lat,
		})
	}
	var outList []model.Outfall
	h.DB.Where("plant_id = ?", id).Order("dry_flow desc, id").Limit(40).Find(&outList)
	var hhList []model.Household
	h.DB.Where("plant_id = ? AND (level = ? OR risk = ?)", id, "重点", "高").Order("daily_flow desc, id").Limit(30).Find(&hhList)
	var cams []AICamera
	if h.DB.Migrator().HasTable(&AICamera{}) {
		h.DB.Where("plant_id = ?", id).Order("id").Limit(8).Find(&cams)
	}

	resp.OK(c, gin.H{
		"plant": p, "zones": zones, "lines": lines,
		"stats": gin.H{
			"pumps": pumps, "outfalls": outs, "households": hh, "keyHouseholds": keyHHCount,
			"rural": rural, "segments": segN, "pipeKm": r1(km), "openAlarms": openAlarms,
		},
		"latest": latest, "pumps": pumpOut, "outfalls": outList, "keyHouseholds": hhList, "cameras": cams,
	})
}

// ckTwinReplay 近 hours 小时回放：每小时降雨均值、监测点超限/预警（≥80%）索引
func (h *H) ckTwinReplay(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "72"))
	if hours <= 0 || hours > 168 {
		hours = 72
	}
	end := time.Now().Truncate(time.Hour)
	start := end.Add(-time.Duration(hours) * time.Hour)
	var pts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind IN ?", ids, []string{"level", "quality", "gas", "rain"}).Order("id").Find(&pts)
	idx := map[uint]int{}
	type pp struct {
		ID    uint    `json:"id"`
		Kind  string  `json:"kind"`
		Name  string  `json:"name"`
		Unit  string  `json:"unit"`
		Limit float64 `json:"limit"`
		Lng   float64 `json:"lng"`
		Lat   float64 `json:"lat"`
	}
	plist := []pp{}
	rainIDs := map[uint]bool{}
	var pids []uint
	for _, p := range pts {
		pids = append(pids, p.ID)
		if p.Kind == "rain" {
			rainIDs[p.ID] = true
			continue
		}
		if p.Limit <= 0 {
			continue
		}
		idx[p.ID] = len(plist)
		plist = append(plist, pp{p.ID, p.Kind, p.Name, p.Unit, p.Limit, p.Lng, p.Lat})
	}
	type frame struct {
		T     string  `json:"t"`
		Rain  float64 `json:"rain"`
		Over  []int   `json:"over"`
		Warn  []int   `json:"warn"`
		Level float64 `json:"level"` // 检查井液位平均占限值比
		rainN int
		lvN   int
	}
	frames := make([]*frame, hours)
	for i := range frames {
		frames[i] = &frame{T: start.Add(time.Duration(i+1) * time.Hour).Format("01-02 15:00"), Over: []int{}, Warn: []int{}}
	}
	for i := 0; i < len(pids); i += 600 {
		j := i + 600
		if j > len(pids) {
			j = len(pids)
		}
		var rs []model.MonitorReading
		h.DB.Where("point_id IN ? AND ts > ? AND ts <= ?", pids[i:j], start, end).Find(&rs)
		for _, r := range rs {
			k := int(r.TS.Sub(start).Hours()+0.5) - 1
			if k < 0 || k >= hours {
				continue
			}
			f := frames[k]
			if rainIDs[r.PointID] {
				f.Rain += r.Value
				f.rainN++
				continue
			}
			pi, ok := idx[r.PointID]
			if !ok {
				continue
			}
			ratio := r.Value / plist[pi].Limit
			if plist[pi].Kind == "level" {
				f.Level += ratio
				f.lvN++
			}
			if ratio >= 1 {
				f.Over = append(f.Over, pi)
			} else if ratio >= 0.8 {
				f.Warn = append(f.Warn, pi)
			}
		}
	}
	for _, f := range frames {
		if f.rainN > 0 {
			f.Rain = r2(f.Rain / float64(f.rainN))
		}
		if f.lvN > 0 {
			f.Level = r2(f.Level / float64(f.lvN))
		}
		sort.Ints(f.Over)
		sort.Ints(f.Warn)
	}
	resp.OK(c, gin.H{"points": plist, "frames": frames})
}

// ===================== 经营管理：维保/人工成本 =====================

// ckCost 维保记录费用按厂、按月聚合。preset 同 DSL 时间预设（默认 this_month）；另返回近 12 个月月度序列
// 口径：维修费 = 维修+大修；保养费（委外人工）= 保养；巡检次数用于人工工时折算（单价在前端 common.js 配置）
func (h *H) ckCost(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	st, en, err := dsl.TimeRange{Preset: c.DefaultQuery("preset", "this_month")}.Resolve(time.Now())
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	from := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, -11, 0)
	if st.Before(from) {
		from = st
	}
	var rs []model.MaintRecord
	h.DB.Select("plant_id, kind, cost, done_at").Where("plant_id IN ? AND done_at >= ?", ids, from).Find(&rs)
	type acc struct {
		PlantID   uint    `json:"plantId"`
		PlantName string  `json:"plantName,omitempty"`
		Month     string  `json:"month,omitempty"`
		Repair    float64 `json:"repair"`   // 维修+大修 元
		Overhaul  float64 `json:"overhaul"` // 其中大修
		Upkeep    float64 `json:"upkeep"`   // 保养 元
		Inspect   int     `json:"inspect"`  // 巡检次数
		Records   int     `json:"records"`
	}
	names := h.plantNames(ids)
	byPlant := map[uint]*acc{}
	for _, id := range ids {
		byPlant[id] = &acc{PlantID: id, PlantName: names[id]}
	}
	byMonth := map[string]*acc{}
	for i := 0; i < 12; i++ {
		m := from.AddDate(0, i, 0).Format("2006-01")
		byMonth[m] = &acc{Month: m}
	}
	add := func(a *acc, r model.MaintRecord) {
		a.Records++
		switch r.Kind {
		case "维修":
			a.Repair += r.Cost
		case "大修":
			a.Repair += r.Cost
			a.Overhaul += r.Cost
		case "保养":
			a.Upkeep += r.Cost
		case "巡检":
			a.Upkeep += r.Cost
			a.Inspect++
		}
	}
	for _, r := range rs {
		t := r.DoneAt.In(time.Local)
		if m := byMonth[t.Format("2006-01")]; m != nil {
			add(m, r)
		}
		if !t.Before(st) && t.Before(en) {
			add(byPlant[r.PlantID], r)
		}
	}
	pl := []*acc{}
	for _, id := range ids {
		pl = append(pl, byPlant[id])
	}
	ms := []*acc{}
	for _, a := range byMonth {
		ms = append(ms, a)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Month < ms[j].Month })
	resp.OK(c, gin.H{"start": st, "end": en, "days": en.Sub(st).Hours() / 24, "byPlant": pl, "monthly": ms})
}

// ===================== 项目建设 =====================

var projNames = map[string][]string{
	"提标改造": {"%s准Ⅳ类提标改造工程", "%s深度处理扩容工程", "%s除臭系统升级改造", "%s污泥干化改造工程", "%s精确曝气节能改造"},
	"管网修复": {"%s片区雨污分流改造", "%s老旧管网非开挖修复", "%s主干管CCTV检测及修复", "%s片区截污纳管工程", "%s检查井提升改造"},
	"泵站":   {"%s一体化提升泵站新建", "%s雨水泵站扩容改造", "%s调蓄池新建工程", "%s泵站智能化改造"},
	"农污":   {"%s农村污水设施提标", "%s农污站点运维升级", "%s农污管网延伸工程"},
	"信息化":  {"%s智慧水厂平台建设", "%s在线监测仪表补点", "%s视频AI安防系统", "%s数字孪生建模"},
}
var projOwners = []string{"王建国", "李明", "张卫东", "陈立", "周海峰", "吴晓", "徐斌", "孙涛", "朱敏", "胡强"}

func (h *H) genProjects() int {
	var ps []model.Plant
	h.DB.Order("id").Find(&ps)
	if len(ps) == 0 {
		return 0
	}
	r := rand.New(rand.NewSource(2026))
	now := time.Now()
	types := []string{"提标改造", "管网修复", "管网修复", "泵站", "农污", "信息化", "提标改造", "管网修复"}
	statuses := []string{"规划", "招标", "在建", "在建", "在建", "在建", "验收", "完工"}
	var list []CockpitProject
	used := map[string]bool{}
	for i := 0; i < 32; i++ {
		p := ps[i%len(ps)]
		var o model.Org
		h.DB.First(&o, p.OrgID)
		tp := types[r.Intn(len(types))]
		st := statuses[r.Intn(len(statuses))]
		nm := fmt.Sprintf(projNames[tp][r.Intn(len(projNames[tp]))], p.ShortName)
		if used[nm] {
			nm += "（二期）"
		}
		used[nm] = true
		budget := map[string]float64{"提标改造": 8000, "管网修复": 3000, "泵站": 2500, "农污": 900, "信息化": 600}[tp] * (0.4 + r.Float64()*1.6)
		dur := 120 + r.Intn(600)
		var start time.Time
		switch st {
		case "规划":
			start = now.AddDate(0, 0, 20+r.Intn(150))
		case "招标":
			start = now.AddDate(0, 0, -r.Intn(30)+10)
		case "在建":
			start = now.AddDate(0, 0, -(30 + r.Intn(dur)))
		case "验收":
			start = now.AddDate(0, 0, -(dur - 25 + r.Intn(40)))
		case "完工":
			start = now.AddDate(0, 0, -(dur + 30 + r.Intn(200)))
		}
		planEnd := start.AddDate(0, 0, dur)
		pr := 0.0
		var act *time.Time
		switch st {
		case "招标":
			pr = float64(r.Intn(5))
		case "在建":
			plan := now.Sub(start).Hours() / planEnd.Sub(start).Hours() * 100
			lag := r.NormFloat64()*4 + 1
			if r.Float64() < 0.2 {
				lag += 14 + r.Float64()*16 // 制造一部分滞后项目
			}
			pr = math.Max(3, math.Min(98, plan-lag))
		case "验收":
			pr = 95 + r.Float64()*4
		case "完工":
			pr = 100
			t := planEnd.AddDate(0, 0, r.Intn(50)-30)
			act = &t
		}
		spent := budget * math.Min(1.05, pr/100*(0.85+r.Float64()*0.3))
		lng, lat := o.Lng+(r.Float64()-0.5)*0.12, o.Lat+(r.Float64()-0.5)*0.1
		list = append(list, CockpitProject{Code: fmt.Sprintf("XM%d%03d", now.Year(), i+1), Name: nm, Type: tp, PlantID: p.ID,
			Budget: r1(budget), Spent: r1(spent), Start: start, PlanEnd: planEnd, ActEnd: act, Progress: r1(pr), Status: st,
			Owner: projOwners[r.Intn(len(projOwners))], Lng: lng, Lat: lat})
	}
	h.DB.CreateInBatches(&list, 100)
	return len(list)
}

func (h *H) ckProjectsInit(c *gin.Context) {
	force := c.Query("force") == "1"
	var n int64
	h.DB.Model(&CockpitProject{}).Count(&n)
	if n > 0 && !force {
		resp.OK(c, gin.H{"created": 0, "exists": n})
		return
	}
	if force {
		h.DB.Where("1 = 1").Delete(&CockpitProject{})
	}
	resp.OK(c, gin.H{"created": h.genProjects()})
}

// ckProjects 项目列表 + 统计（计划进度、滞后、延期风险在此计算）
// 延期风险 = 进度滞后 (计划-实际) × 1.6 + 临近完工(剩余 ≤60 天且未完成)加权 + 已超期 40
func (h *H) ckProjects(c *gin.Context) {
	var n int64
	h.DB.Model(&CockpitProject{}).Count(&n)
	if n == 0 {
		h.genProjects()
	}
	ids := mw.Get(c).PlantIDs
	var list []CockpitProject
	q := h.DB.Where("plant_id IN ?", ids)
	if t := c.Query("type"); t != "" {
		q = q.Where("type = ?", t)
	}
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	q.Order("start").Find(&list)
	names := h.plantNames(ids)
	now := time.Now()
	var budget, spent, active, onTime, delayed float64
	byType, byStatus := map[string]int{}, map[string]int{}
	typeBudget := map[string]float64{}
	for i := range list {
		p := &list[i]
		p.PlantName = names[p.PlantID]
		total := p.PlanEnd.Sub(p.Start).Hours()
		el := now.Sub(p.Start).Hours()
		if total > 0 {
			p.PlanProg = r1(math.Max(0, math.Min(100, el/total*100)))
		}
		if p.Status == "规划" || p.Status == "招标" {
			p.PlanProg = 0
		}
		p.Lag = r1(p.PlanProg - p.Progress)
		p.DaysLeft = int(math.Ceil(p.PlanEnd.Sub(now).Hours() / 24))
		if p.Budget > 0 {
			p.SpendRate = r1(p.Spent / p.Budget * 100)
		}
		risk, reason := 0.0, ""
		if p.Status == "在建" || p.Status == "验收" {
			risk = math.Max(0, p.Lag) * 1.6
			reason = fmt.Sprintf("进度滞后 %.1f 个百分点", math.Max(0, p.Lag))
			if p.DaysLeft <= 60 && p.Progress < 95 {
				w := (60 - float64(math.Max(0, float64(p.DaysLeft)))) / 60 * (100 - p.Progress) * 0.6
				risk += w
				reason += fmt.Sprintf("；距计划完工 %d 天，剩余工作量 %.0f%%", p.DaysLeft, 100-p.Progress)
			}
			if p.DaysLeft < 0 {
				risk += 40
				reason = fmt.Sprintf("已超计划完工 %d 天；", -p.DaysLeft) + reason
			}
			risk = math.Min(100, risk)
		}
		p.DelayRisk = r1(risk)
		p.RiskReason = reason
		p.Delayed = (p.Status == "在建" || p.Status == "验收") && (p.Lag > 10 || p.DaysLeft < 0)
		if p.Status == "完工" && p.ActEnd != nil && p.ActEnd.After(p.PlanEnd.AddDate(0, 0, 7)) {
			p.Delayed = true
		}
		p.OnSchedule = (p.Status == "在建" || p.Status == "验收" || p.Status == "完工") && !p.Delayed
		budget += p.Budget
		spent += p.Spent
		byType[p.Type]++
		typeBudget[p.Type] += p.Budget
		byStatus[p.Status]++
		if p.Status == "在建" || p.Status == "验收" || p.Status == "完工" {
			active++
			if p.OnSchedule {
				onTime++
			}
			if p.Delayed {
				delayed++
			}
		}
	}
	rate := 0.0
	if active > 0 {
		rate = r1(onTime / active * 100)
	}
	resp.OK(c, gin.H{"list": list, "stats": gin.H{"count": len(list), "budget": r1(budget), "spent": r1(spent), "onTimeRate": rate,
		"tracked": active, "delayed": delayed, "byType": byType, "typeBudget": typeBudget, "byStatus": byStatus},
		"formula": "按期率 = 在建/验收/完工项目中未滞后（计划-实际 ≤10 个百分点且未超期）的比例；延期风险 = 滞后×1.6 + 临近完工剩余工作量加权 + 超期 40"})
}

// ===================== 安全监管 =====================

func (h *H) genSafety() {
	var ps []model.Plant
	h.DB.Order("id").Find(&ps)
	if len(ps) == 0 {
		return
	}
	r := rand.New(rand.NewSource(1208))
	now := time.Now()
	type hz struct{ cat, lv, loc, t, m string }
	hzs := []hz{
		{"有限空间", "较大", "进水泵房集水井", "集水井入口警示标识缺失", "补设有限空间警示牌及作业告知牌"},
		{"有限空间", "重大", "污泥浓缩池", "浓缩池检修口未上锁，存在误入风险", "加装防护盖板及挂锁，纳入有限空间台账"},
		{"危化品", "较大", "加药间", "次氯酸钠储罐围堰破损", "修复围堰并做防腐处理"},
		{"危化品", "一般", "加药间", "PAC 储罐液位计读数不清", "更换液位计"},
		{"危化品", "较大", "化验室", "危化品柜双人双锁未落实", "落实双人双锁、出入库登记"},
		{"用电", "一般", "鼓风机房", "配电柜前绝缘垫老化", "更换绝缘垫"},
		{"用电", "较大", "脱水机房", "临时线缆拖地敷设", "规范架空敷设并加漏电保护"},
		{"机械", "一般", "细格栅间", "格栅机传动部位防护罩缺失", "加装防护罩"},
		{"机械", "较大", "二沉池", "刮泥机走道栏杆松动", "紧固并更换锈蚀栏杆"},
		{"消防", "一般", "中控室", "灭火器压力不足", "更换灭火器"},
		{"消防", "较大", "污泥料仓", "可燃气体探测器未校验", "委托校验并出具报告"},
		{"高处作业", "一般", "生物池走道", "防坠落安全网破损", "更换安全网"},
		{"交通", "一般", "厂区道路", "污泥运输车限速标识缺失", "增设限速、减速带"},
	}
	people := []string{"张工", "李班长", "王工", "陈工", "周师傅", "吴工", "安全员刘", "安全员赵"}
	st := []string{"待整改", "整改中", "整改中", "待验收", "已闭环", "已闭环", "已闭环", "已闭环", "已闭环", "已闭环"}
	var H []SafetyHazard
	for i, p := range ps {
		for k := 0; k < 10+r.Intn(8); k++ {
			x := hzs[r.Intn(len(hzs))]
			days := map[string]int{"重大": 7, "较大": 15, "一般": 30}[x.lv]
			s := st[r.Intn(len(st))]
			found := now.Add(-time.Duration(r.Intn(60*24)) * time.Hour)
			if s != "已闭环" { // 未闭环隐患多数仍在整改期限内，少量逾期
				found = now.Add(-time.Duration(r.Intn((days+3)*24)) * time.Hour)
			}
			var closed *time.Time
			if s == "已闭环" {
				t := found.AddDate(0, 0, 1+r.Intn(days+5))
				if t.After(now) {
					t = now.Add(-time.Hour)
				}
				closed = &t
			}
			H = append(H, SafetyHazard{Code: fmt.Sprintf("YH%02d%04d", i+1, k+1), PlantID: p.ID, Category: x.cat, Level: x.lv, Location: x.loc,
				Title: x.t, Finder: people[r.Intn(len(people))], Owner: people[r.Intn(len(people))], FoundAt: found,
				Deadline: found.AddDate(0, 0, days), Status: s, Measure: x.m, ClosedAt: closed})
		}
	}
	h.DB.CreateInBatches(&H, 200)

	locs := map[string][]string{"有限空间": {"进水泵房集水井", "污泥浓缩池", "厌氧池", "化粪池", "检查井 WS-0213", "调蓄池"}, "动火": {"脱水机房", "鼓风机房"},
		"高处": {"二沉池刮泥桥", "除臭塔"}, "临时用电": {"深床滤池", "加药间"}, "吊装": {"进水泵房", "鼓风机房"}}
	kinds := []string{"有限空间", "有限空间", "有限空间", "动火", "高处", "临时用电", "吊装"}
	var P []SafetyPermit
	n := 0
	for i, p := range ps {
		for k := 0; k < 4+r.Intn(4); k++ {
			kd := kinds[r.Intn(len(kinds))]
			sa := now.Add(time.Duration(r.Intn(96)-72) * time.Hour).Truncate(time.Hour)
			if k == 0 && i%3 == 0 { // 部分厂站当前有作业在进行
				sa = now.Add(-2 * time.Hour).Truncate(time.Hour)
			}
			ea := sa.Add(time.Duration(2+r.Intn(6)) * time.Hour)
			s := "已完成"
			switch {
			case sa.After(now):
				s = "待审批"
			case ea.After(now):
				s = "作业中"
			case r.Float64() < 0.08:
				s = "已作废"
			}
			n++
			pm := SafetyPermit{Code: fmt.Sprintf("ZYP%s%03d", now.Format("0102"), n), PlantID: p.ID, Kind: kd, Location: locs[kd][r.Intn(len(locs[kd]))],
				Leader: people[r.Intn(len(people))], Guardian: people[r.Intn(len(people))], Workers: 2 + r.Intn(4), StartAt: sa, EndAt: ea, Status: s}
			if kd == "有限空间" {
				pm.GasO2, pm.GasH2S, pm.GasCH4 = r1(19.8+r.Float64()*1.2), r1(r.Float64()*4), r1(r.Float64()*6)
			}
			P = append(P, pm)
		}
	}
	h.DB.CreateInBatches(&P, 200)

	chems := []struct {
		n, hz, u string
		max      float64
		loc      string
	}{{"次氯酸钠溶液(10%)", "腐蚀性 8类", "t", 30, "加药间储罐区"}, {"聚合氯化铝 PAC", "一般化学品", "t", 60, "加药间"},
		{"乙酸钠溶液(25%)", "一般化学品", "t", 80, "碳源储罐区"}, {"盐酸(31%)", "腐蚀性 8类", "t", 5, "化验室/加药间"},
		{"硫酸(98%)", "腐蚀性 8类", "L", 50, "化验室危化品柜"}, {"重铬酸钾", "氧化性 5.1类", "kg", 5, "化验室危化品柜"},
		{"柴油", "易燃液体 3类", "L", 800, "应急发电机房"}}
	var C []SafetyChemical
	for _, p := range ps {
		for _, x := range chems {
			if r.Float64() < 0.15 {
				continue
			}
			C = append(C, SafetyChemical{PlantID: p.ID, Name: x.n, Hazard: x.hz, Unit: x.u, MaxStock: x.max, Stock: r1(x.max * (0.15 + r.Float64()*0.8)),
				Location: x.loc, Keeper: people[r.Intn(len(people))], CheckedAt: now.Add(-time.Duration(r.Intn(36*24)) * time.Hour)})
		}
	}
	h.DB.CreateInBatches(&C, 200)
}

func (h *H) ckSafetyInit(c *gin.Context) {
	var n int64
	h.DB.Model(&SafetyHazard{}).Count(&n)
	if n > 0 && c.Query("force") != "1" {
		resp.OK(c, gin.H{"created": false, "exists": n})
		return
	}
	h.DB.Where("1 = 1").Delete(&SafetyHazard{})
	h.DB.Where("1 = 1").Delete(&SafetyPermit{})
	h.DB.Where("1 = 1").Delete(&SafetyChemical{})
	h.genSafety()
	resp.OK(c, gin.H{"created": true})
}

// ckSafety 安全监管汇总：隐患、作业票、危化品、气体监测、视频AI事件、安全类预警
func (h *H) ckSafety(c *gin.Context) {
	var n int64
	h.DB.Model(&SafetyHazard{}).Count(&n)
	if n == 0 {
		h.genSafety()
	}
	ids := mw.Get(c).PlantIDs
	names := h.plantNames(ids)
	now := time.Now()
	var hz []SafetyHazard
	h.DB.Where("plant_id IN ?", ids).Order("found_at desc").Find(&hz)
	for i := range hz {
		hz[i].PlantName = names[hz[i].PlantID]
		hz[i].Overdue = hz[i].Status != "已闭环" && now.After(hz[i].Deadline)
	}
	var pm []SafetyPermit
	h.DB.Where("plant_id IN ?", ids).Order("start_at desc").Find(&pm)
	for i := range pm {
		pm[i].PlantName = names[pm[i].PlantID]
	}
	var ch []SafetyChemical
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Find(&ch)
	for i := range ch {
		ch[i].PlantName = names[ch[i].PlantID]
	}
	// 有毒气体监测点
	var gas []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind = ?", ids, "gas").Order("last desc").Find(&gas)
	peak := h.pointPeakRatio(gas, 24)
	type g struct {
		model.MonitorPoint
		PlantName string  `json:"plantName"`
		Peak24    float64 `json:"peak24"`
	}
	gout := []g{}
	for _, x := range gas {
		gout = append(gout, g{x, names[x.PlantID], r2(peak[x.ID])})
	}
	sort.Slice(gout, func(i, j int) bool { return gout[i].Peak24 > gout[j].Peak24 })
	// 安全类预警 + 视频AI事件（不受 /alarms 200 条上限影响）
	var alarms []model.Alarm
	h.DB.Where("plant_id IN ? AND (category = ? OR source = ?)", ids, "安全", "video").Order("created_at desc").Find(&alarms)
	for i := range alarms {
		alarms[i].PlantName = names[alarms[i].PlantID]
	}
	resp.OK(c, gin.H{"hazards": hz, "permits": pm, "chemicals": ch, "gas": gout, "alarms": alarms,
		"gasNote": gin.H{
			"h2s":    gin.H{"unit": "ppm", "warn": 5, "alarm": 10, "source": w2GasSource["h2s"]},
			"ch4":    gin.H{"unit": "%LEL", "warn": 10, "alarm": 25, "source": w2GasSource["ch4"]},
			"nh3":    gin.H{"unit": "ppm", "warn": 15, "alarm": 25, "source": w2GasSource["nh3"]},
			"remark": "监测点 limit 沿用台账报警值。下表为探测器常用阈值，职业接触限值单位是 mg/m³，正式值以有限空间作业规程和厂内定值为准。",
		}})
}

var hazardFlow = map[string]string{"待整改": "整改中", "整改中": "待验收", "待验收": "已闭环"}

// ckHazardUpdate 隐患闭环流转：待整改 → 整改中 → 待验收 → 已闭环（待验收可退回整改中）
func (h *H) ckHazardUpdate(c *gin.Context) {
	var in struct{ Status, Measure string }
	c.ShouldBindJSON(&in)
	var x SafetyHazard
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&x).Error != nil {
		resp.Fail(c, 404, "隐患不存在")
		return
	}
	if hazardFlow[x.Status] != in.Status && !(x.Status == "待验收" && in.Status == "整改中") {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", x.Status, in.Status))
		return
	}
	x.Status = in.Status
	if in.Measure != "" {
		x.Measure = in.Measure
	}
	if in.Status == "已闭环" {
		t := time.Now()
		x.ClosedAt = &t
	}
	h.DB.Save(&x)
	resp.OK(c, x)
}
