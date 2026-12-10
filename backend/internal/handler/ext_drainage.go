package handler

// ext_drainage.go 排水板块扩展接口（T09）：片区聚合、监测点超限、按对象查监测点、
// 排水户/排口/泵站/农污统计、排水孪生总览（含降雨过程）。全部按 mw.Get(c).PlantIDs 过滤。

import (
	"fmt"
	"log"
	"math"
	"math/rand"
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

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/drainage")
		g.GET("/overview", h.drOverview)
		g.GET("/zones/agg", h.drZonesAgg)
		g.GET("/points/over", h.drPointsOver)
		g.GET("/points/target", h.drPointsTarget)
		g.GET("/rain/series", h.drRainSeries)
		g.GET("/households/stats", h.drHouseholdStats)
		g.GET("/outfalls/stats", h.drOutfallStats)
		g.GET("/pumps/stats", h.drPumpStats)
		g.GET("/rural/stats", h.drRuralStats)
		g.GET("/rural/geo", h.drRuralGeo)
		g.GET("/rural/:id", h.drRuralOne)
		// T09 续：管网健康/修复计划、排口溯源、防汛排涝、一体化调度
		g.GET("/network/health", h.drNetHealth)
		g.GET("/network/repair/candidates", h.drRepairCandidates)
		g.POST("/network/repair/plan", mw.RequirePerm(h.DB, "workorder.create"), h.drRepairPlan)
		g.GET("/outfalls/:id/trace", h.drOutfallTrace)
		g.GET("/households/:id/ai", h.drHouseholdAI)
		g.GET("/pumps/:id/ops", h.drPumpOps)
		g.GET("/pumps/energy/rank", h.drPumpEnergyRank)
		g.GET("/rivers/sections", h.drRiverSections)
		g.GET("/rivers/sections/:id/series", h.drRiverSeries)
		g.GET("/rural/:id/detail", h.drRuralDetail)
		g.GET("/rural/vendors", h.drRuralVendors)
		g.PATCH("/flood/launches/:batch", mw.RequirePerm(h.DB, "workorder.create"), h.drFloodLaunchUpdate)
		g.GET("/flood/overview", h.drFloodOverview)
		g.GET("/flood/replay", h.drFloodReplay)
		g.GET("/flood/points/:id/series", h.drFloodPointSeries)
		g.GET("/flood/predict", h.drFloodPredict)
		g.GET("/flood/launches", h.drFloodLaunches)
		g.POST("/flood/launches", mw.RequirePerm(h.DB, "workorder.create"), h.drFloodLaunch)
		g.GET("/dispatch/overview", h.drDispatchOverview)
		g.GET("/dispatch/orders", h.drDispatchOrders)
		g.POST("/dispatch/orders", mw.RequirePerm(h.DB, "workorder.create"), h.drDispatchCreate)
		g.PATCH("/dispatch/orders/:id", h.drDispatchUpdate)
		g.POST("/dispatch/simulate", h.drDispatchSimulate)
		g.GET("/dispatch/orders/:id/effect", h.drDispatchEffect)
		// T24-E：检查井按视窗查询（只读，高缩放叠加用）
		g.GET("/manholes/view", h.drManholesView)
		drMigrate(h)
	})
}

type drKV struct {
	K string  `json:"k"`
	N int64   `json:"n"`
	V float64 `json:"v"`
}

// drOverview 排水孪生总览：全部指标汇总
func (h *H) drOverview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	db := h.DB
	var segs, pumps, pumpStatus, outs, rural, points []drKV
	db.Model(&model.PipeSegment{}).Select("kind as k, count(*) as n, sum(length)/1000 as v").Where("plant_id IN ?", ids).Group("kind").Scan(&segs)
	db.Model(&model.PumpStation{}).Select("kind as k, count(*) as n, sum(capacity) as v").Where("plant_id IN ?", ids).Group("kind").Scan(&pumps)
	db.Model(&model.PumpStation{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&pumpStatus)
	db.Model(&model.Outfall{}).Select("kind as k, count(*) as n").Where("plant_id IN ?", ids).Group("kind").Scan(&outs)
	db.Model(&model.RuralStation{}).Select("status as k, count(*) as n, sum(capacity) as v").Where("plant_id IN ?", ids).Group("status").Scan(&rural)
	// 监测点按类型：n=总数，v=在线数
	db.Model(&model.MonitorPoint{}).Select("kind as k, count(*) as n, sum(case when online then 1 else 0 end) as v").Where("plant_id IN ?", ids).Group("kind").Scan(&points)

	cnt := func(m any, where string, args ...any) int64 {
		var n int64
		db.Model(m).Where("plant_id IN ?", ids).Where(where, args...).Count(&n)
		return n
	}
	var avgRisk struct{ V float64 }
	db.Model(&model.PipeSegment{}).Select("avg(risk) as v").Where("plant_id IN ?", ids).Scan(&avgRisk)
	var ruralCompliant, ruralTotal int64
	ruralTotal = cnt(&model.RuralStation{}, "1=1")
	ruralCompliant = cnt(&model.RuralStation{}, "compliant = ?", true)
	resp.OK(c, gin.H{
		"segments": segs, "pumps": pumps, "pumpStatus": pumpStatus, "outfalls": outs, "rural": rural, "points": points,
		"manholes":        cnt(&model.Manhole{}, "1=1"),
		"manholeAbnormal": cnt(&model.Manhole{}, "status <> ?", "normal"),
		"zones":           cnt(&model.DrainZone{}, "1=1"),
		"highRisk":        cnt(&model.PipeSegment{}, "risk >= ?", 70),
		"cctv34":          cnt(&model.PipeSegment{}, "cctv_grade >= ?", 3),
		"avgRisk":         avgRisk.V,
		"outfallDry":      cnt(&model.Outfall{}, "dry_flow = ?", true),
		"households":      cnt(&model.Household{}, "1=1"),
		"householdKey":    cnt(&model.Household{}, "level = ?", "重点"),
		"householdHigh":   cnt(&model.Household{}, "risk = ?", "高"),
		"permitBad":       cnt(&model.Household{}, "permit IN ?", []string{"临期", "过期", "未办"}),
		"pointsOver":      cnt(&model.MonitorPoint{}, h.drLimitCol()+" > 0 AND last > "+h.drLimitCol()),
		"ruralTotal":      ruralTotal, "ruralCompliant": ruralCompliant,
		"pumpDevices":  cnt(&model.Device{}, "station_type = ?", "pump"),
		"pumpDevFault": cnt(&model.Device{}, "station_type = ? AND status = ?", "pump", "fault"),
	})
}

// drZonesAgg 按汇水片区聚合：管段数/长度/高风险/平均风险、排水户、泵站、排口、井
func (h *H) drZonesAgg(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	type agg struct {
		Z  uint    `json:"z"`
		N  int64   `json:"n"`
		L  float64 `json:"l"`
		HR int64   `json:"hr"`
		R  float64 `json:"r"`
	}
	var sg []agg
	h.DB.Model(&model.PipeSegment{}).Select("zone_id as z, count(*) as n, sum(length)/1000 as l, sum(case when risk>=70 then 1 else 0 end) as hr, avg(risk) as r").
		Where("plant_id IN ?", ids).Group("zone_id").Scan(&sg)
	cntBy := func(m any) map[uint]int64 {
		var rows []struct {
			Z uint
			N int64
		}
		h.DB.Model(m).Select("zone_id as z, count(*) as n").Where("plant_id IN ?", ids).Group("zone_id").Scan(&rows)
		out := map[uint]int64{}
		for _, r := range rows {
			out[r.Z] = r.N
		}
		return out
	}
	hh, pu, of, mh := cntBy(&model.Household{}), cntBy(&model.PumpStation{}), cntBy(&model.Outfall{}), cntBy(&model.Manhole{})
	sm := map[uint]agg{}
	for _, s := range sg {
		sm[s.Z] = s
	}
	out := make([]gin.H, 0, len(zones))
	for _, z := range zones {
		s := sm[z.ID]
		out = append(out, gin.H{"id": z.ID, "plantId": z.PlantID, "code": z.Code, "name": z.Name, "district": z.District, "areaKm2": z.AreaKm2,
			"lng": z.Lng, "lat": z.Lat, "segments": s.N, "lengthKm": s.L, "highRisk": s.HR, "avgRisk": s.R,
			"households": hh[z.ID], "pumps": pu[z.ID], "outfalls": of[z.ID], "manholes": mh[z.ID]})
	}
	resp.OK(c, out)
}

// drPointsOver 监测点超限列表（last > limit），支持 kind/target 过滤与分页
func (h *H) drPointsOver(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	L := h.drLimitCol()
	q := h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ? AND "+L+" > 0 AND last > "+L, ids)
	if v := c.Query("kind"); v != "" {
		q = q.Where("kind = ?", v)
	}
	if v := c.Query("target"); v != "" {
		q = q.Where("target = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := drPageSize(c)
	var rows []model.MonitorPoint
	q.Order("last / " + L + " desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	resp.OK(c, resp.Page{List: rows, Total: total})
}

// drLimitCol limit 是保留字：MySQL 用反引号，sqlite 用双引号
func (h *H) drLimitCol() string {
	if strings.Contains(h.DB.Dialector.Name(), "mysql") {
		return "`limit`"
	}
	return `"limit"`
}

func drPageSize(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if size <= 0 || size > 500 {
		size = 20
	}
	if page < 1 {
		page = 1
	}
	return page, size
}

// drPointsTarget 按监测对象查监测点：?target=pump&targetId=1（targetId 可逗号分隔）
func (h *H) drPointsTarget(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var tids []uint
	for _, s := range strings.Split(c.Query("targetId"), ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			tids = append(tids, uint(v))
		}
	}
	var rows []model.MonitorPoint
	q := h.DB.Where("plant_id IN ? AND target = ? AND target_id IN ?", ids, c.Query("target"), tids)
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	q.Order("id").Limit(200).Find(&rows)
	resp.OK(c, rows)
}

// drRainSeries 降雨过程：所有雨量站逐时 平均/最大 雨强与累计
func (h *H) drRainSeries(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "72"))
	if hours <= 0 || hours > 24*30 {
		hours = 72
	}
	var pids []uint
	h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ? AND kind = ?", ids, "rain").Pluck("id", &pids)
	var rs []model.MonitorReading
	if len(pids) > 0 {
		h.DB.Where("point_id IN ? AND ts >= ?", pids, time.Now().Add(-time.Duration(hours)*time.Hour)).Order("ts").Find(&rs)
	}
	type acc struct {
		sum, max float64
		n        int
	}
	m := map[int64]*acc{}
	for _, r := range rs {
		k := r.TS.Truncate(time.Hour).Unix()
		a := m[k]
		if a == nil {
			a = &acc{}
			m[k] = a
		}
		a.sum += r.Value
		a.n++
		if r.Value > a.max {
			a.max = r.Value
		}
	}
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]gin.H, 0, len(keys))
	cum := 0.0
	for _, k := range keys {
		a := m[k]
		avg := a.sum / float64(a.n)
		cum += avg
		out = append(out, gin.H{"ts": time.Unix(k, 0), "avg": drRound2(avg), "max": drRound2(a.max), "cum": drRound2(cum)})
	}
	resp.OK(c, gin.H{"stations": len(pids), "series": out})
}

func drRound2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// drHouseholdStats 排水户统计：行业、许可证、风险、重点，及许可证到期月度分布（含已过期）
func (h *H) drHouseholdStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var ind, permit, risk, level []drKV
	h.DB.Model(&model.Household{}).Select("industry as k, count(*) as n, sum(daily_flow) as v").Where("plant_id IN ?", ids).Group("industry").Order("n desc").Scan(&ind)
	h.DB.Model(&model.Household{}).Select("permit as k, count(*) as n").Where("plant_id IN ?", ids).Group("permit").Scan(&permit)
	h.DB.Model(&model.Household{}).Select("risk as k, count(*) as n").Where("plant_id IN ?", ids).Group("risk").Scan(&risk)
	h.DB.Model(&model.Household{}).Select("level as k, count(*) as n").Where("plant_id IN ?", ids).Group("level").Scan(&level)
	// 到期分布：过去 6 个月 ~ 未来 12 个月，按月
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, -6, 0)
	end := start.AddDate(0, 19, 0)
	var tos []time.Time
	h.DB.Model(&model.Household{}).Where("plant_id IN ? AND permit_to IS NOT NULL AND permit_to >= ? AND permit_to < ?", ids, start, end).Pluck("permit_to", &tos)
	months := make([]gin.H, 0, 19)
	idx := map[string]int{}
	for i := 0; i < 19; i++ {
		k := start.AddDate(0, i, 0).Format("2006-01")
		idx[k] = i
		months = append(months, gin.H{"month": k, "n": 0, "past": i < 6})
	}
	for _, t := range tos {
		if i, ok := idx[t.In(time.Local).Format("2006-01")]; ok {
			months[i]["n"] = months[i]["n"].(int) + 1
		}
	}
	resp.OK(c, gin.H{"industry": ind, "permit": permit, "risk": risk, "level": level, "expiry": months})
}

// drOutfallStats 排口统计：按河道/类型/状态，晴天出流（疑似混接）
func (h *H) drOutfallStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var river, kind, status []drKV
	h.DB.Model(&model.Outfall{}).Select("river as k, count(*) as n, sum(case when dry_flow then 1 else 0 end) as v").Where("plant_id IN ?", ids).Group("river").Order("n desc").Scan(&river)
	h.DB.Model(&model.Outfall{}).Select("kind as k, count(*) as n, sum(case when dry_flow then 1 else 0 end) as v").Where("plant_id IN ?", ids).Group("kind").Scan(&kind)
	h.DB.Model(&model.Outfall{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&status)
	var total, dry, qOver int64
	h.DB.Model(&model.Outfall{}).Where("plant_id IN ?", ids).Count(&total)
	h.DB.Model(&model.Outfall{}).Where("plant_id IN ? AND dry_flow = ?", ids, true).Count(&dry)
	h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ? AND target = ? AND "+h.drLimitCol()+" > 0 AND last > "+h.drLimitCol(), ids, "outfall").Count(&qOver)
	resp.OK(c, gin.H{"river": river, "kind": kind, "status": status, "total": total, "dryFlow": dry, "qualityOver": qOver})
}

// drPumpStats 泵站统计：类型×状态、设备状态、液位高位站
func (h *H) drPumpStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var kind, status, dev []drKV
	h.DB.Model(&model.PumpStation{}).Select("kind as k, count(*) as n, sum(capacity) as v").Where("plant_id IN ?", ids).Group("kind").Scan(&kind)
	h.DB.Model(&model.PumpStation{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&status)
	h.DB.Model(&model.Device{}).Select("status as k, count(*) as n, avg(health) as v").Where("plant_id IN ? AND station_type = ?", ids, "pump").Group("status").Scan(&dev)
	var high []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("level desc").Limit(10).Find(&high)
	var unmanned int64
	h.DB.Model(&model.PumpStation{}).Where("plant_id IN ? AND unmanned = ?", ids, true).Count(&unmanned)
	resp.OK(c, gin.H{"kind": kind, "status": status, "devices": dev, "highLevel": high, "unmanned": unmanned})
}

// drRuralStats 农污统计：按镇街、状态、工艺，达标率与平均负荷率
func (h *H) drRuralStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	type townRow struct {
		K        string  `json:"k"`
		N        int64   `json:"n"`
		Running  int64   `json:"running"`
		Fault    int64   `json:"fault"`
		Offline  int64   `json:"offline"`
		Comp     int64   `json:"compliant"`
		Load     float64 `json:"load"`
		Capacity float64 `json:"capacity"`
	}
	var town []townRow
	h.DB.Model(&model.RuralStation{}).Select("town as k, count(*) as n, sum(case when status='running' then 1 else 0 end) as running, "+
		"sum(case when status='fault' then 1 else 0 end) as fault, sum(case when status='offline' then 1 else 0 end) as offline, "+
		"sum(case when compliant then 1 else 0 end) as comp, avg(load_rate) as `load`, sum(capacity) as capacity").
		Where("plant_id IN ?", ids).Group("town").Order("n desc").Scan(&town)
	var status, process []drKV
	h.DB.Model(&model.RuralStation{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&status)
	h.DB.Model(&model.RuralStation{}).Select("process as k, count(*) as n").Where("plant_id IN ?", ids).Group("process").Order("n desc").Scan(&process)
	var sum struct {
		N, Comp, HH int64
		Load, Cap   float64
	}
	h.DB.Model(&model.RuralStation{}).Select("count(*) as n, sum(case when compliant then 1 else 0 end) as comp, sum(households) as hh, avg(load_rate) as `load`, sum(capacity) as cap").
		Where("plant_id IN ?", ids).Scan(&sum)
	resp.OK(c, gin.H{"town": town, "status": status, "process": process, "total": sum.N, "compliant": sum.Comp,
		"households": sum.HH, "avgLoad": sum.Load, "capacity": sum.Cap})
}

// drRuralGeo 农污站点位（精简字段，一次下发 ~1200 点用于 canvas 渲染）
func (h *H) drRuralGeo(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var rows []struct {
		ID         uint
		Lng, Lat   float64
		Status     string
		Compliant  bool
		Name, Code string
	}
	h.DB.Model(&model.RuralStation{}).Select("id, lng, lat, status, compliant, name, code").Where("plant_id IN ?", ids).Scan(&rows)
	// [id,lng,lat,status,compliant,name,code]；name/code 追加在末尾供地图 hover 提示，前五位保持不变
	out := make([][7]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, [7]any{r.ID, r.Lng, r.Lat, r.Status, r.Compliant, r.Name, r.Code})
	}
	resp.OK(c, out)
}

// drRuralOne 单个农污站详情（地图点选）
func (h *H) drRuralOne(c *gin.Context) {
	var r model.RuralStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&r).Error != nil {
		resp.Fail(c, 404, "站点不存在")
		return
	}
	resp.OK(c, r)
}

// =====================================================================
// T09 续（2026-12-08）：管网健康评估与修复计划、排口溯源、防汛排涝、一体化调度
// 新表：dr_waterlog_points / dr_waterlog_readings / dr_flood_resources / dr_flood_launches / dr_dispatch_orders
// =====================================================================

// DrWaterlogPoint 易涝点（积水监测）
type DrWaterlogPoint struct {
	ID       uint    `gorm:"primaryKey" json:"id"`
	PlantID  uint    `gorm:"index" json:"plantId"`
	ZoneID   uint    `gorm:"index" json:"zoneId"`
	Code     string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string  `gorm:"size:64" json:"name"`
	Road     string  `gorm:"size:32" json:"road"`
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
	HistMax  float64 `json:"histMax"` // 历史最大积水深 cm
	PumpID   uint    `json:"pumpId"`  // 关联泵站
	PumpName string  `gorm:"size:64" json:"pumpName"`
	Imperv   float64 `json:"imperv"` // 汇水不透水率
	Sens     float64 `json:"-"`      // 积水敏感系数 cm/mm（演示用）
}

func (DrWaterlogPoint) TableName() string { return "dr_waterlog_points" }

// DrWaterlogReading 积水深度时序（cm，逐时）
type DrWaterlogReading struct {
	ID      uint      `gorm:"primaryKey" json:"-"`
	PointID uint      `gorm:"index:idx_dwr,priority:1" json:"pointId"`
	TS      time.Time `gorm:"index:idx_dwr,priority:2" json:"ts"`
	Depth   float64   `json:"depth"`
}

func (DrWaterlogReading) TableName() string { return "dr_waterlog_readings" }

// DrFloodResource 防汛应急资源
type DrFloodResource struct {
	ID      uint    `gorm:"primaryKey" json:"id"`
	PlantID uint    `gorm:"index" json:"plantId"`
	Kind    string  `gorm:"size:16" json:"kind"` // 移动泵车|抢险队伍|防汛物资|发电车
	Name    string  `gorm:"size:64" json:"name"`
	Qty     float64 `json:"qty"`
	Unit    string  `gorm:"size:8" json:"unit"`
	Status  string  `gorm:"size:8" json:"status"` // 待命|出动
	Lng     float64 `json:"lng"`
	Lat     float64 `json:"lat"`
}

func (DrFloodResource) TableName() string { return "dr_flood_resources" }

// DrFloodLaunch 预案启动记录（按厂站落库，便于数据权限过滤）
type DrFloodLaunch struct {
	model.Base
	Batch   string `gorm:"size:32;index" json:"batch"`
	PlantID uint   `gorm:"index" json:"plantId"`
	Level   int    `json:"level"` // 4..1 对应 Ⅳ..Ⅰ
	Reason  string `gorm:"size:255" json:"reason"`
	Issuer  string `gorm:"size:64" json:"issuer"`
	Status  string `gorm:"size:16" json:"status"` // draft 待确认
}

func (DrFloodLaunch) TableName() string { return "dr_flood_launches" }

// DrDispatchOrder 调度指令
type DrDispatchOrder struct {
	model.Base
	Code       string `gorm:"size:32;uniqueIndex" json:"code"`
	PlantID    uint   `gorm:"index" json:"plantId"`
	TargetType string `gorm:"size:16" json:"targetType"` // pump|storage|plant
	TargetID   uint   `json:"targetId"`
	TargetName string `gorm:"size:64" json:"targetName"`
	Command    string `gorm:"size:255" json:"command"`
	Reason     string `gorm:"size:255" json:"reason"`
	Issuer     string `gorm:"size:64" json:"issuer"`
	Status     string `gorm:"size:16" json:"status"` // draft|issued|executing|done|rejected
	FromAI     bool   `json:"fromAi"`
	PlantName  string `gorm:"-" json:"plantName,omitempty"`
}

func (DrDispatchOrder) TableName() string { return "dr_dispatch_orders" }

// drMigrate 建表并在空表时生成演示数据（易涝点、积水时序、应急资源、少量历史调度指令）
func drMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrWaterlogPoint{}, &DrWaterlogReading{}, &DrFloodResource{}, &DrFloodLaunch{}, &DrDispatchOrder{},
		&DrRiverSection{}, &DrRiverReading{}, &DrRuralSample{}, &DrRuralFault{}); err != nil {
		log.Printf("[drainage] automigrate: %v", err)
		return
	}
	drSeedExtra(h)
	drDispatchSimMigrate(h)
	var n int64
	h.DB.Model(&DrWaterlogPoint{}).Count(&n)
	if n > 0 {
		return
	}
	t0 := time.Now()
	r := rand.New(rand.NewSource(20261208))
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	var zones []model.DrainZone
	h.DB.Order("id").Find(&zones)
	if len(zones) == 0 {
		return
	}
	// 每厂雨量（逐时平均）
	rainOf := map[uint]map[int64]float64{}
	for _, p := range plants {
		var pids []uint
		h.DB.Model(&model.MonitorPoint{}).Where("plant_id = ? AND kind = ?", p.ID, "rain").Pluck("id", &pids)
		var rs []model.MonitorReading
		if len(pids) > 0 {
			h.DB.Where("point_id IN ?", pids).Find(&rs)
		}
		sum, cnt := map[int64]float64{}, map[int64]float64{}
		for _, x := range rs {
			k := x.TS.Truncate(time.Hour).Unix()
			sum[k] += x.Value
			cnt[k]++
		}
		for k := range sum {
			sum[k] /= cnt[k]
		}
		rainOf[p.ID] = sum
	}
	// 60 个易涝点按片区轮询分布
	names := []string{"下穿通道", "地道口", "低洼路段", "立交桥下", "老旧小区出入口", "学校门前", "农贸市场周边", "地铁站出入口"}
	var pts []DrWaterlogPoint
	for i := 0; i < 60; i++ {
		z := zones[(i*7)%len(zones)]
		var mh model.Manhole
		h.DB.Where("zone_id = ? AND kind IN ?", z.ID, []string{"YS", "HL"}).Offset(r.Intn(40)).Limit(1).Find(&mh)
		if mh.ID == 0 {
			h.DB.Where("zone_id = ?", z.ID).Limit(1).Find(&mh)
		}
		lng, lat, road := z.Lng+(r.Float64()-0.5)*0.02, z.Lat+(r.Float64()-0.5)*0.02, z.Name
		if mh.ID > 0 {
			lng, lat, road = mh.Lng, mh.Lat, mh.Road
		}
		var ps model.PumpStation
		h.DB.Where("zone_id = ? AND kind = ?", z.ID, "rain").Limit(1).Find(&ps)
		if ps.ID == 0 {
			h.DB.Where("plant_id = ?", z.PlantID).Order("abs(lng - " + strconv.FormatFloat(lng, 'f', 5, 64) + ") + abs(lat - " + strconv.FormatFloat(lat, 'f', 5, 64) + ")").Limit(1).Find(&ps)
		}
		pts = append(pts, DrWaterlogPoint{PlantID: z.PlantID, ZoneID: z.ID, Code: fmt.Sprintf("YL%03d", i+1),
			Name: road + names[r.Intn(len(names))], Road: road, Lng: lng, Lat: lat, HistMax: drRound2(18 + r.Float64()*42),
			PumpID: ps.ID, PumpName: ps.Name, Imperv: drRound2(0.5 + r.Float64()*0.4), Sens: 0.6 + r.Float64()*2.6})
	}
	h.DB.CreateInBatches(&pts, 100)
	end := time.Now().Truncate(time.Hour)
	var rd []DrWaterlogReading
	for _, p := range pts {
		rain := rainOf[p.PlantID]
		depth := 0.0
		for i := 7 * 24; i >= 1; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			eff := 0.0
			for j := 0; j < 6; j++ {
				eff += rain[ts.Add(-time.Duration(j)*time.Hour).Unix()] * float64(6-j) / 6
			}
			target := math.Max(0, (eff-6)*p.Sens*p.Imperv*1.4)
			// 积水上涨快、消退慢
			if target > depth {
				depth = target
			} else {
				depth = math.Max(target, depth*0.72-0.5)
			}
			depth = math.Min(depth, p.HistMax*1.15)
			rd = append(rd, DrWaterlogReading{PointID: p.ID, TS: ts, Depth: drRound2(math.Max(0, depth))})
		}
	}
	h.DB.CreateInBatches(&rd, 1000)
	// 应急资源
	var res []DrFloodResource
	for _, p := range plants {
		var zs []model.DrainZone
		h.DB.Where("plant_id = ?", p.ID).Find(&zs)
		if len(zs) == 0 {
			continue
		}
		at := func() (float64, float64) { z := zs[r.Intn(len(zs))]; return z.Lng, z.Lat }
		for k := 0; k < 2+r.Intn(3); k++ {
			x, y := at()
			res = append(res, DrFloodResource{PlantID: p.ID, Kind: "移动泵车", Name: fmt.Sprintf("%s移动泵车%02d（%d m³/h）", p.ShortName, k+1, []int{500, 1000, 3000}[r.Intn(3)]), Qty: 1, Unit: "台", Status: "待命", Lng: x, Lat: y})
		}
		for k := 0; k < 1+r.Intn(2); k++ {
			x, y := at()
			res = append(res, DrFloodResource{PlantID: p.ID, Kind: "抢险队伍", Name: fmt.Sprintf("%s防汛抢险%d队", p.ShortName, k+1), Qty: float64(12 + r.Intn(18)), Unit: "人", Status: "待命", Lng: x, Lat: y})
		}
		x, y := at()
		res = append(res, DrFloodResource{PlantID: p.ID, Kind: "防汛物资", Name: p.ShortName + "防汛仓库（沙袋）", Qty: float64(2000 + r.Intn(4000)), Unit: "袋", Status: "待命", Lng: x, Lat: y})
		if r.Float64() < 0.6 {
			x, y := at()
			res = append(res, DrFloodResource{PlantID: p.ID, Kind: "发电车", Name: p.ShortName + "应急发电车", Qty: 1, Unit: "台", Status: "待命", Lng: x, Lat: y})
		}
	}
	h.DB.CreateInBatches(&res, 100)
	// 历史调度指令（已完成），演示指令闭环
	for i, p := range plants {
		var ps []model.PumpStation
		h.DB.Where("plant_id = ? AND kind IN ?", p.ID, []string{"sewage", "storage"}).Limit(2).Find(&ps)
		for j, s := range ps {
			cmd := "前池液位降至 1.5m 运行"
			if s.Kind == "storage" {
				cmd = "雨前放空至 20% 库容"
			}
			o := DrDispatchOrder{Code: fmt.Sprintf("DD%s%02d%02d", time.Now().AddDate(0, 0, -3).Format("060102"), i+1, j+1), PlantID: p.ID, TargetType: map[bool]string{true: "storage", false: "pump"}[s.Kind == "storage"],
				TargetID: s.ID, TargetName: s.Name, Command: cmd, Reason: "降雨前预降液位", Issuer: "集团调度中心", Status: "done", FromAI: j == 0}
			o.CreatedAt = time.Now().AddDate(0, 0, -3).Add(time.Duration(i*13+j) * time.Minute)
			h.DB.Create(&o)
		}
	}
	log.Printf("[drainage] demo data: %d waterlog points, %d readings, %d resources (%s)", len(pts), len(rd), len(res), time.Since(t0).Round(time.Millisecond))
}

// drModelAcc 从模型仓库取模型准确率（作为 AI 结论置信度依据）
func (h *H) drModelAcc(name string, def float64) float64 {
	var m model.AIModel
	if h.DB.Where("name = ?", name).Limit(1).Find(&m); m.ID > 0 && m.Accuracy > 0 {
		return m.Accuracy
	}
	return def
}

func drUserName(h *H, c *gin.Context) string {
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	return u.Name
}

// ---------------- 管网健康评估 ----------------

func drHealthGrade(s float64) string {
	switch {
	case s >= 80:
		return "A"
	case s >= 70:
		return "B"
	case s >= 60:
		return "C"
	}
	return "D"
}

func (h *H) drNetHealth(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	year := time.Now().Year()
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	var rows []struct {
		Z                       uint
		N, C34, HR              int64
		L, R, Silt, Age, RepLen float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("zone_id as z, count(*) as n, sum(length)/1000 as l, avg(risk) as r, avg(silt_ratio) as silt, "+
		"avg(? - built_year) as age, sum(case when cctv_grade>=3 then 1 else 0 end) as c34, sum(case when risk>=70 then 1 else 0 end) as hr, "+
		"sum(case when risk>=70 or cctv_grade>=3 then length else 0 end)/1000 as rep_len", year).
		Where("plant_id IN ?", ids).Group("zone_id").Scan(&rows)
	rm := map[uint]int{}
	for i, x := range rows {
		rm[x.Z] = i
	}
	names := h.plantNames(ids)
	out := make([]gin.H, 0, len(zones))
	gradeN := map[string]int{}
	for _, z := range zones {
		i, ok := rm[z.ID]
		if !ok {
			continue
		}
		x := rows[i]
		dens := 0.0
		if x.L > 0 {
			dens = float64(x.C34) / x.L
		}
		// 健康指数：结构缺陷密度、风险、淤积、管龄综合扣分（演示规则，系数按本数据集标定）
		score := 306 - dens*48 - x.R*3.2 - x.Silt*0.3 - math.Max(0, x.Age-15)*0.5
		score = math.Max(20, math.Min(99, score))
		g := drHealthGrade(score)
		gradeN[g]++
		out = append(out, gin.H{"zoneId": z.ID, "zone": z.Name, "plantId": z.PlantID, "plant": names[z.PlantID], "lng": z.Lng, "lat": z.Lat,
			"segments": x.N, "lengthKm": drRound2(x.L), "cctv34": x.C34, "density": drRound2(dens), "avgRisk": drRound2(x.R), "silt": drRound2(x.Silt),
			"age": drRound2(x.Age), "highRisk": x.HR, "repairKm": drRound2(x.RepLen), "score": drRound2(score), "grade": g})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["score"].(float64) < out[j]["score"].(float64) })
	var mat []drKV
	h.DB.Model(&model.PipeSegment{}).Select("material as k, count(*) as n, sum(length)/1000 as v").Where("plant_id IN ?", ids).Group("material").Order("v desc").Scan(&mat)
	var ages []struct {
		B string
		V float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("case when ?-built_year<10 then '<10年' when ?-built_year<20 then '10-20年' when ?-built_year<30 then '20-30年' else '≥30年' end as b, sum(length)/1000 as v", year, year, year).
		Where("plant_id IN ?", ids).Group("b").Scan(&ages)
	ageMap := map[string]float64{}
	for _, a := range ages {
		ageMap[a.B] = drRound2(a.V)
	}
	ageOut := []gin.H{}
	for _, b := range []string{"<10年", "10-20年", "20-30年", "≥30年"} {
		ageOut = append(ageOut, gin.H{"k": b, "v": ageMap[b]})
	}
	// AI 结论：最差片区
	ai := gin.H{}
	if len(out) > 0 {
		w := out[0]
		dn := 0
		for _, z := range out {
			if z["grade"] == "D" || z["grade"] == "C" {
				dn++
			}
		}
		ai = gin.H{"model": "管网健康与修复优先级模型", "confidence": h.drModelAcc("管网健康与修复优先级模型", 86),
			"conclusion": fmt.Sprintf("%d 个片区健康等级为 C/D，最差为 %s（%s，得分 %.0f）", dn, w["zone"], w["plant"], w["score"]),
			"evidence":   fmt.Sprintf("%s：CCTV 3-4 级缺陷密度 %.2f 处/km，平均风险 %.0f，平均淤积 %.0f%%，平均管龄 %.0f 年", w["zone"], w["density"], w["avgRisk"], w["silt"], w["age"]),
			"action":     fmt.Sprintf("优先安排 %s 的 %.1f km 高风险管段修复，可在右侧生成修复计划（工单草稿，需人工确认）", w["zone"], w["repairKm"])}
	}
	resp.OK(c, gin.H{"zones": out, "grades": gradeN, "material": mat, "age": ageOut, "ai": ai})
}

// drRepairMethod 修复方式与估算单价（元/m，演示规则）
func drRepairMethod(s model.PipeSegment) (string, float64) {
	switch {
	case s.CCTVGrade >= 4:
		return "开挖更换", s.Length * (1800 + float64(s.Diameter)*2.2)
	case s.CCTVGrade == 3:
		return "非开挖内衬(CIPP)", s.Length * (1000 + float64(s.Diameter)*1.4)
	case s.SiltRatio >= 30:
		return "清淤疏通", s.Length * 80
	}
	return "局部点状修复", 25000
}

func drPriority(risk float64) string {
	if risk >= 98 {
		return "P1"
	} else if risk >= 90 {
		return "P2"
	}
	return "P3"
}

func (h *H) drRepairCandidates(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	q := h.DB.Model(&model.PipeSegment{}).Where("plant_id IN ? AND (risk >= 85 OR cctv_grade >= 4)", ids)
	if z := c.Query("zoneId"); z != "" {
		q = q.Where("zone_id = ?", z)
	}
	var sum struct {
		N int64
		L float64
	}
	q.Session(&gorm.Session{}).Select("count(*) as n, sum(length) as l").Scan(&sum)
	page, size := drPageSize(c)
	var segs []model.PipeSegment
	q.Session(&gorm.Session{}).Order("risk desc").Offset((page - 1) * size).Limit(size).Find(&segs)
	// 全量造价估算（按方式汇总）
	var all []model.PipeSegment
	q.Session(&gorm.Session{}).Select("cctv_grade, silt_ratio, length, diameter, risk").Find(&all)
	byM := map[string][2]float64{}
	prio := map[string]int{}
	totalCost := 0.0
	for _, s := range all {
		prio[drPriority(s.Risk)]++
		m, cost := drRepairMethod(s)
		v := byM[m]
		byM[m] = [2]float64{v[0] + 1, v[1] + cost}
		totalCost += cost
	}
	methods := []gin.H{}
	for k, v := range byM {
		methods = append(methods, gin.H{"k": k, "n": v[0], "cost": drRound2(v[1] / 10000)})
	}
	sort.Slice(methods, func(i, j int) bool { return methods[i]["cost"].(float64) > methods[j]["cost"].(float64) })
	list := make([]gin.H, 0, len(segs))
	for _, s := range segs {
		m, cost := drRepairMethod(s)
		list = append(list, gin.H{"id": s.ID, "code": s.Code, "plantId": s.PlantID, "zoneId": s.ZoneID, "kind": s.Kind, "road": s.Road, "diameter": s.Diameter,
			"length": s.Length, "material": s.Material, "builtYear": s.BuiltYear, "cctvGrade": s.CCTVGrade, "defect": s.Defect, "siltRatio": s.SiltRatio,
			"risk": s.Risk, "method": m, "cost": drRound2(cost / 10000), "priority": drPriority(s.Risk),
			"lat1": s.Lat1, "lng1": s.Lng1, "lat2": s.Lat2, "lng2": s.Lng2})
	}
	resp.OK(c, gin.H{"list": list, "total": sum.N, "lengthKm": drRound2(sum.L / 1000), "costWan": drRound2(totalCost / 10000), "methods": methods, "priority": prio})
}

// drRepairPlan 选中管段 → 按厂站生成修复工单草稿（需人工确认后流转）
func (h *H) drRepairPlan(c *gin.Context) {
	var in struct {
		SegmentIDs []uint `json:"segmentIds"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.SegmentIDs) == 0 {
		resp.Fail(c, 400, "请选择管段")
		return
	}
	if len(in.SegmentIDs) > 200 {
		resp.Fail(c, 400, "单次最多 200 段")
		return
	}
	ids := mw.Get(c).PlantIDs
	var segs []model.PipeSegment
	h.DB.Where("id IN ? AND plant_id IN ?", in.SegmentIDs, ids).Order("risk desc").Find(&segs)
	if len(segs) == 0 {
		resp.Fail(c, 403, "所选管段不在权限范围内")
		return
	}
	byPlant := map[uint][]model.PipeSegment{}
	order := []uint{}
	for _, s := range segs {
		if _, ok := byPlant[s.PlantID]; !ok {
			order = append(order, s.PlantID)
		}
		byPlant[s.PlantID] = append(byPlant[s.PlantID], s)
	}
	creator := drUserName(h, c)
	names := h.plantNames(ids)
	due := time.Now().AddDate(0, 0, 30)
	var created []model.WorkOrder
	for i, pid := range order {
		ss := byPlant[pid]
		var b strings.Builder
		cost, length, maxRisk := 0.0, 0.0, 0.0
		for _, s := range ss {
			m, cst := drRepairMethod(s)
			cost += cst
			length += s.Length
			maxRisk = math.Max(maxRisk, s.Risk)
			fmt.Fprintf(&b, "%s %s DN%d %.0fm｜CCTV %d级 %s｜风险 %.0f｜%s %s，估算 %.1f 万元\n", drPriority(s.Risk), s.Code, s.Diameter, s.Length, s.CCTVGrade, s.Defect, s.Risk, s.Road, m, cst/10000)
		}
		fmt.Fprintf(&b, "合计 %d 段 %.2f km，估算 %.1f 万元。由苏水智脑·水务大模型按“结构/功能缺陷+风险矩阵”生成，需人工确认后流转。", len(ss), length/1000, cost/10000)
		var o model.Org
		h.DB.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).First(&o)
		pri := 2
		if maxRisk >= 98 {
			pri = 1
		}
		w := model.WorkOrder{Code: fmt.Sprintf("WO%s%02d", time.Now().Format("060102150405"), i+1), PlantID: pid, OrgPath: o.Path, Type: "维修",
			Title: fmt.Sprintf("%s管网修复计划（%d 段，%.2f km）", names[pid], len(ss), length/1000), Content: b.String(), Priority: pri,
			Status: "draft", Creator: creator, FromAI: true, DueAt: &due}
		if err := h.DB.Create(&w).Error; err != nil {
			resp.Fail(c, 500, err.Error())
			return
		}
		w.PlantName = names[pid]
		created = append(created, w)
	}
	resp.OK(c, created)
}

// ---------------- 排口溯源 ----------------

var drIndW = map[string]float64{"工业": 30, "汽修": 22, "医疗": 22, "洗车": 20, "餐饮": 18, "农贸市场": 15, "宾馆": 10, "商场": 8, "小区": 5, "学校": 5}

func (h *H) drOutfallTrace(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var of model.Outfall
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&of).Error != nil {
		resp.Fail(c, 404, "排口不存在")
		return
	}
	seen := map[uint]bool{of.ManholeID: true}
	mhs := []uint{of.ManholeID}
	frontier := []uint{of.ManholeID}
	type seg struct {
		ID                     uint
		UpID                   uint
		Kind                   string
		Diameter               int
		Length                 float64
		Lng1, Lat1, Lng2, Lat2 float64
	}
	var lines [][5]any
	total, length := 0, 0.0
	for depth := 0; depth < 200 && len(frontier) > 0 && len(mhs) < 6000; depth++ {
		var ss []seg
		h.DB.Model(&model.PipeSegment{}).Select("id, up_id, kind, diameter, length, lng1, lat1, lng2, lat2").Where("down_id IN ? AND plant_id IN ?", frontier, ids).Scan(&ss)
		frontier = frontier[:0:0]
		for _, s := range ss {
			total++
			length += s.Length
			if len(lines) < 3000 {
				lines = append(lines, [5]any{s.ID, s.Kind, s.Diameter, depth, [4]float64{s.Lng1, s.Lat1, s.Lng2, s.Lat2}})
			}
			if !seen[s.UpID] {
				seen[s.UpID] = true
				mhs = append(mhs, s.UpID)
				frontier = append(frontier, s.UpID)
			}
		}
	}
	var hh []model.Household
	for i := 0; i < len(mhs); i += 900 {
		j := i + 900
		if j > len(mhs) {
			j = len(mhs)
		}
		var part []model.Household
		h.DB.Where("plant_id IN ? AND manhole_id IN ?", ids, mhs[i:j]).Find(&part)
		hh = append(hh, part...)
	}
	// 雨水/溢流排口：汇水管网周边 150m 内的排水户视为可能混接源（雨污混接、私接）
	near := map[uint]float64{}
	if of.Kind != "plant" && len(mhs) > 1 {
		var pts []struct{ Lng, Lat float64 }
		for i := 0; i < len(mhs); i += 900 {
			j := i + 900
			if j > len(mhs) {
				j = len(mhs)
			}
			var part []struct{ Lng, Lat float64 }
			h.DB.Model(&model.Manhole{}).Select("lng, lat").Where("id IN ?", mhs[i:j]).Scan(&part)
			pts = append(pts, part...)
		}
		if len(pts) > 0 {
			w, e, s2, n := pts[0].Lng, pts[0].Lng, pts[0].Lat, pts[0].Lat
			grid := map[[2]int][]int{}
			const cell = 0.002
			for i, p := range pts {
				w, e, s2, n = math.Min(w, p.Lng), math.Max(e, p.Lng), math.Min(s2, p.Lat), math.Max(n, p.Lat)
				k := [2]int{int(p.Lng / cell), int(p.Lat / cell)}
				grid[k] = append(grid[k], i)
			}
			have := map[uint]bool{}
			for _, x := range hh {
				have[x.ID] = true
			}
			var cand []model.Household
			h.DB.Where("plant_id IN ? AND lng BETWEEN ? AND ? AND lat BETWEEN ? AND ?", ids, w-0.002, e+0.002, s2-0.002, n+0.002).Find(&cand)
			for _, x := range cand {
				best := 1e9
				cx, cy := int(x.Lng/cell), int(x.Lat/cell)
				for dx := -1; dx <= 1; dx++ {
					for dy := -1; dy <= 1; dy++ {
						for _, i := range grid[[2]int{cx + dx, cy + dy}] {
							ddx := (pts[i].Lng - x.Lng) * 95000
							ddy := (pts[i].Lat - x.Lat) * 111000
							best = math.Min(best, math.Sqrt(ddx*ddx+ddy*ddy))
						}
					}
				}
				if best <= 150 && !have[x.ID] {
					near[x.ID] = best
					hh = append(hh, x)
				}
			}
		}
	}
	// 关联在线监测超限
	hids := make([]uint, 0, len(hh))
	for _, x := range hh {
		hids = append(hids, x.ID)
	}
	over := map[uint]float64{}
	if len(hids) > 0 {
		var mp []model.MonitorPoint
		h.DB.Where("plant_id IN ? AND target = ? AND target_id IN ?", ids, "household", hids).Find(&mp)
		for _, p := range mp {
			if p.Limit > 0 {
				over[p.TargetID] = math.Max(over[p.TargetID], p.Last/p.Limit)
			}
		}
	}
	type sus struct {
		H       model.Household `json:"h"`
		Score   float64         `json:"score"`
		Reasons []string        `json:"reasons"`
	}
	ss := []sus{}
	indN := map[string]int{}
	for _, x := range hh {
		indN[x.Industry]++
		s, rs := drIndW[x.Industry], []string{}
		if drIndW[x.Industry] >= 18 {
			rs = append(rs, x.Industry+"类高污染行业")
		}
		switch x.Risk {
		case "高":
			s += 28
			rs = append(rs, "画像风险高")
		case "中":
			s += 12
		}
		switch x.Permit {
		case "过期", "未办":
			s += 20
			rs = append(rs, "排水许可"+x.Permit)
		case "临期":
			s += 8
		}
		if x.Level == "重点" {
			s += 8
		}
		if r := over[x.ID]; r > 1 {
			s += 25
			rs = append(rs, fmt.Sprintf("出口COD超限 %.1f 倍", r))
		} else if r > 0.8 {
			s += 10
			rs = append(rs, "出口COD接近限值")
		}
		if d, ok := near[x.ID]; ok {
			s += 12 + (150-d)/15
			rs = append(rs, fmt.Sprintf("距汇水雨水管网 %.0fm，存在混接可能", d))
		} else {
			rs = append(rs, "直接接入上游管网")
		}
		if x.DailyFlow > 50 {
			s += 6
			rs = append(rs, fmt.Sprintf("日排水量大（%.0f m³/d）", x.DailyFlow))
		}
		ss = append(ss, sus{x, math.Min(99, s), rs})
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i].Score > ss[j].Score })
	if len(ss) > 15 {
		ss = ss[:15]
	}
	var qp []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = ? AND target_id = ?", ids, "outfall", of.ID).Find(&qp)
	qOver := false
	for _, p := range qp {
		qOver = qOver || (p.Limit > 0 && p.Last > p.Limit)
	}
	ind := []drKV{}
	for k, v := range indN {
		ind = append(ind, drKV{K: k, N: int64(v)})
	}
	sort.Slice(ind, func(i, j int) bool { return ind[i].N > ind[j].N })
	ai := gin.H{"model": "污染溯源模型", "confidence": h.drModelAcc("污染溯源模型", 82)}
	trig := "常规巡查"
	if of.DryFlow {
		trig = "晴天出流（疑似混接）"
	}
	if qOver {
		trig += "，排口水质超限"
	}
	if len(ss) > 0 {
		top := ss[0]
		ai["conclusion"] = fmt.Sprintf("最可疑源头：%s（%s，可疑度 %.0f）", top.H.Name, top.H.Industry, top.Score)
		ai["evidence"] = fmt.Sprintf("触发：%s；沿管网反向追溯 %d 段 %.2f km、%d 座检查井，关联排水户 %d 户（其中管网周边 150m 疑似混接 %d 户）；%s", trig, total, length/1000, len(mhs), len(hh), len(near), strings.Join(top.Reasons, "、"))
		ai["action"] = fmt.Sprintf("建议对前 %d 户开展现场排查与采样，必要时在上游关键井加装临时水质监测", int(math.Min(5, float64(len(ss)))))
	} else {
		ai["conclusion"] = "上游汇水范围内未发现登记排水户"
		ai["evidence"] = fmt.Sprintf("触发：%s；反向追溯 %d 段 %.2f km、%d 座检查井", trig, total, length/1000, len(mhs))
		ai["action"] = "建议排查管网混接点（雨污混接、私接），安排 CCTV 检测"
	}
	resp.OK(c, gin.H{"outfall": of, "segments": total, "lengthKm": drRound2(length / 1000), "manholes": len(mhs), "lines": lines, "truncated": total > len(lines),
		"households": len(hh), "nearHouseholds": len(near), "industry": ind, "suspects": ss, "qualityOver": qOver, "ai": ai})
}

// ---------------- 防汛排涝 ----------------

// 预案分级（配置）：1h 雨强阈值、积水点数阈值
var drPlans = []gin.H{
	{"level": 4, "name": "Ⅳ级（蓝色）", "rain": 20, "points": 3, "depth": 15, "action": "防汛值班到岗，巡查易涝点，泵站预降液位"},
	{"level": 3, "name": "Ⅲ级（黄色）", "rain": 30, "points": 3, "depth": 27, "action": "抢险队伍集结待命，移动泵车前置至高风险易涝点"},
	{"level": 2, "name": "Ⅱ级（橙色）", "rain": 50, "points": 8, "depth": 27, "action": "全部雨水泵站满负荷运行，调蓄池放空迎峰，交通管制联动"},
	{"level": 1, "name": "Ⅰ级（红色）", "rain": 70, "points": 15, "depth": 40, "action": "启动全市联动，集团总指挥坐镇，全员上岗"},
}

// drLevelOf 预案等级判定：雨强达到阈值，或积水深超过该级阈值的易涝点数达到阈值；取最高等级（数字最小）
func drLevelOf(rain1h float64, depths []float64) int {
	lv := 0
	for _, p := range drPlans {
		n := 0
		for _, d := range depths {
			if d > float64(p["depth"].(int)) {
				n++
			}
		}
		if rain1h >= float64(p["rain"].(int)) || n >= p["points"].(int) {
			if l := p["level"].(int); lv == 0 || l < lv {
				lv = l
			}
		}
	}
	return lv
}

func (h *H) drRainHourly(ids []uint, hours int) ([]int64, map[int64]float64, int) {
	var pids []uint
	h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ? AND kind = ?", ids, "rain").Pluck("id", &pids)
	var rs []model.MonitorReading
	if len(pids) > 0 {
		h.DB.Where("point_id IN ? AND ts >= ?", pids, time.Now().Add(-time.Duration(hours)*time.Hour)).Find(&rs)
	}
	sum, cnt := map[int64]float64{}, map[int64]float64{}
	for _, x := range rs {
		k := x.TS.Truncate(time.Hour).Unix()
		sum[k] += x.Value
		cnt[k]++
	}
	keys := []int64{}
	for k := range sum {
		sum[k] = drRound2(sum[k] / cnt[k])
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys, sum, len(pids)
}

func drDepthLevel(d float64) string {
	if d > 27 {
		return "red"
	} else if d > 15 {
		return "yellow"
	} else if d > 0.5 {
		return "blue"
	}
	return "none"
}

func (h *H) drFloodOverview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	keys, rain, stations := h.drRainHourly(ids, 7*24)
	var last1, cum24, cum72, peak float64
	var peakTs int64
	now := time.Now()
	for i, k := range keys {
		v := rain[k]
		if i == len(keys)-1 {
			last1 = v
		}
		t := time.Unix(k, 0)
		if now.Sub(t) <= 24*time.Hour {
			cum24 += v
		}
		if now.Sub(t) <= 72*time.Hour {
			cum72 += v
		}
		if v > peak {
			peak, peakTs = v, k
		}
	}
	var pts []DrWaterlogPoint
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&pts)
	pids := make([]uint, 0, len(pts))
	for _, p := range pts {
		pids = append(pids, p.ID)
	}
	// 当前深度 = 每点最新读数；7 日峰值
	var latestTs time.Time
	var cur []DrWaterlogReading
	if len(pids) > 0 {
		var mx time.Time
		var ts []time.Time
		h.DB.Model(&DrWaterlogReading{}).Where("point_id IN ?", pids).Order("ts desc").Limit(1).Pluck("ts", &ts)
		if len(ts) > 0 {
			mx = ts[0]
		}
		h.DB.Where("point_id IN ? AND ts = ?", pids, mx).Find(&cur)
		latestTs = mx
	}
	var maxes []struct {
		PointID uint
		M       float64
	}
	h.DB.Model(&DrWaterlogReading{}).Select("point_id, max(depth) as m").Where("point_id IN ?", pids).Group("point_id").Scan(&maxes)
	cm, mm := map[uint]float64{}, map[uint]float64{}
	for _, x := range cur {
		cm[x.PointID] = x.Depth
	}
	for _, x := range maxes {
		mm[x.PointID] = x.M
	}
	names := h.plantNames(ids)
	list := make([]gin.H, 0, len(pts))
	d15, d27 := 0, 0
	depths := []float64{}
	for _, p := range pts {
		d := cm[p.ID]
		depths = append(depths, d)
		if d > 15 {
			d15++
		}
		if d > 27 {
			d27++
		}
		list = append(list, gin.H{"id": p.ID, "code": p.Code, "name": p.Name, "road": p.Road, "plantId": p.PlantID, "plant": names[p.PlantID], "zoneId": p.ZoneID,
			"lng": p.Lng, "lat": p.Lat, "histMax": p.HistMax, "pumpId": p.PumpID, "pumpName": p.PumpName, "imperv": p.Imperv,
			"depth": d, "max7d": mm[p.ID], "level": drDepthLevel(d)})
	}
	var res []DrFloodResource
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, kind").Find(&res)
	resSum := map[string]float64{}
	for _, r := range res {
		if r.Kind == "抢险队伍" {
			resSum["抢险队伍"]++
			resSum["抢险人员"] += r.Qty
		} else {
			resSum[r.Kind] += r.Qty
		}
	}
	// 预警：积水点 >15cm、检查井液位超限、泵站前池高液位
	var mpOver []model.MonitorPoint
	L := h.drLimitCol()
	h.DB.Where("plant_id IN ? AND kind = ? AND "+L+" > 0 AND last > "+L, ids, "level").Order("last / " + L + " desc").Limit(30).Find(&mpOver)
	var rainPumps []drKV
	h.DB.Model(&model.PumpStation{}).Select("status as k, count(*) as n, sum(capacity) as v").Where("plant_id IN ? AND kind = ?", ids, "rain").Group("status").Scan(&rainPumps)
	resp.OK(c, gin.H{
		"rain":   gin.H{"stations": stations, "last1h": last1, "cum24h": drRound2(cum24), "cum72h": drRound2(cum72), "peak": peak, "peakTs": time.Unix(peakTs, 0), "asOf": latestTs},
		"points": list, "deep15": d15, "deep27": d27, "resources": res, "resSum": resSum, "levelOver": mpOver, "rainPumps": rainPumps,
		"plans": drPlans, "suggestLevel": drLevelOf(last1, depths),
	})
}

// drFloodReplay 降雨-积水过程回放：逐时面雨量 + 每个易涝点积水深
func (h *H) drFloodReplay(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "168"))
	if hours <= 0 || hours > 168 {
		hours = 168
	}
	keys, rain, _ := h.drRainHourly(ids, hours)
	var pids []uint
	h.DB.Model(&DrWaterlogPoint{}).Where("plant_id IN ?", ids).Order("id").Pluck("id", &pids)
	var rs []DrWaterlogReading
	if len(pids) > 0 {
		h.DB.Where("point_id IN ? AND ts >= ?", pids, time.Now().Add(-time.Duration(hours)*time.Hour)).Order("ts").Find(&rs)
	}
	tset := map[int64]bool{}
	for _, k := range keys {
		tset[k] = true
	}
	depth := map[uint]map[int64]float64{}
	for _, r := range rs {
		k := r.TS.Truncate(time.Hour).Unix()
		tset[k] = true
		if depth[r.PointID] == nil {
			depth[r.PointID] = map[int64]float64{}
		}
		depth[r.PointID][k] = r.Depth
	}
	ts := make([]int64, 0, len(tset))
	for k := range tset {
		ts = append(ts, k)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	rv := make([]float64, len(ts))
	for i, k := range ts {
		rv[i] = rain[k]
	}
	dm := map[uint][]float64{}
	for _, id := range pids {
		arr := make([]float64, len(ts))
		for i, k := range ts {
			arr[i] = depth[id][k]
		}
		dm[id] = arr
	}
	tt := make([]time.Time, len(ts))
	for i, k := range ts {
		tt[i] = time.Unix(k, 0)
	}
	resp.OK(c, gin.H{"ts": tt, "rain": rv, "depth": dm})
}

func (h *H) drFloodPointSeries(c *gin.Context) {
	var p DrWaterlogPoint
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&p).Error != nil {
		resp.Fail(c, 404, "易涝点不存在")
		return
	}
	var rs []DrWaterlogReading
	h.DB.Where("point_id = ?", p.ID).Order("ts").Find(&rs)
	resp.OK(c, gin.H{"point": p, "series": rs})
}

// drFloodPredict 内涝风险推演（规则代理模型）：降雨情景 × 片区不透水率 × 管网能力系数
func (h *H) drFloodPredict(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	rain, _ := strconv.ParseFloat(c.DefaultQuery("rain", "50"), 64)
	dur, _ := strconv.ParseFloat(c.DefaultQuery("hours", "2"), 64)
	if rain <= 0 || rain > 300 {
		rain = 50
	}
	if dur <= 0 || dur > 24 {
		dur = 2
	}
	intensity := rain / dur
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	var pa []struct {
		Z    uint
		R, S float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("zone_id as z, avg(risk) as r, avg(silt_ratio) as s").Where("plant_id IN ? AND kind IN ?", ids, []string{"YS", "HL"}).Group("zone_id").Scan(&pa)
	pam := map[uint][2]float64{}
	for _, x := range pa {
		pam[x.Z] = [2]float64{x.R, x.S}
	}
	var pc []struct {
		Z uint
		C float64
	}
	h.DB.Model(&model.PumpStation{}).Select("zone_id as z, sum(capacity) as c").Where("plant_id IN ? AND kind IN ? AND status <> ?", ids, []string{"rain", "storage"}, "fault").Group("zone_id").Scan(&pc)
	pcm := map[uint]float64{}
	for _, x := range pc {
		pcm[x.Z] = x.C
	}
	var wps []DrWaterlogPoint
	h.DB.Where("plant_id IN ?", ids).Find(&wps)
	imp := map[uint][]float64{}
	for _, w := range wps {
		imp[w.ZoneID] = append(imp[w.ZoneID], w.Imperv)
	}
	names := h.plantNames(ids)
	zout := []gin.H{}
	hi, mid := 0, 0
	for _, z := range zones {
		im := 0.55 + float64(z.ID%7)*0.04
		if v := imp[z.ID]; len(v) > 0 {
			s := 0.0
			for _, x := range v {
				s += x
			}
			im = s / float64(len(v))
		}
		p := pam[z.ID]
		// 管网能力（mm/h）：设计约 28mm/h（2-3 年重现期），按风险、淤积折减，按泵站/调蓄能力增益
		capacity := 28 * (1 - p[0]/250) * (1 - p[1]/200) * (1 + math.Min(0.4, pcm[z.ID]/60000))
		runoff := intensity * im
		ratio := runoff / capacity
		score := math.Max(0, math.Min(100, (ratio-0.3)*120))
		lv := "低"
		if score >= 70 {
			lv = "高"
			hi++
		} else if score >= 40 {
			lv = "中"
			mid++
		}
		zout = append(zout, gin.H{"zoneId": z.ID, "zone": z.Name, "plant": names[z.PlantID], "lng": z.Lng, "lat": z.Lat, "imperv": drRound2(im),
			"capacity": drRound2(capacity), "runoff": drRound2(runoff), "score": drRound2(score), "level": lv})
	}
	sort.Slice(zout, func(i, j int) bool { return zout[i]["score"].(float64) > zout[j]["score"].(float64) })
	// 易涝点积水推演：与历史响应同口径（有效雨量 × 敏感系数 × 不透水率）
	pout := []gin.H{}
	n27, n15 := 0, 0
	depths := []float64{}
	for _, w := range wps {
		d := math.Min(w.HistMax*1.3, math.Max(0, (intensity-6)*w.Sens*w.Imperv*1.1))
		if d > 27 {
			n27++
		} else if d > 15 {
			n15++
		}
		depths = append(depths, d)
		pout = append(pout, gin.H{"id": w.ID, "depth": drRound2(d), "level": drDepthLevel(d)})
	}
	lv := drLevelOf(intensity, depths)
	act := "保持常态值守"
	if lv > 0 {
		for _, p := range drPlans {
			if p["level"].(int) == lv {
				act = "建议启动" + p["name"].(string) + "预案：" + p["action"].(string)
			}
		}
	}
	top := ""
	if len(zout) > 0 {
		top = fmt.Sprintf("，风险最高片区 %s（%s）", zout[0]["zone"], zout[0]["plant"])
	}
	resp.OK(c, gin.H{"zones": zout, "points": pout, "suggestLevel": lv, "ai": gin.H{
		"model": "内涝风险预测模型", "confidence": h.drModelAcc("内涝风险预测模型", 84),
		"conclusion": fmt.Sprintf("%.0f mm / %.0f h 降雨情景下，预计 %d 个易涝点积水 >27cm、%d 个 15–27cm；高风险片区 %d 个、中风险 %d 个%s", rain, dur, n27, n15, hi, mid, top),
		"evidence":   fmt.Sprintf("雨强 %.1f mm/h × 片区不透水率 × 管网能力系数（按管段风险、淤积折减，泵站/调蓄能力增益）；易涝点按各点积水敏感系数（地势、汇水面积标定）推算", intensity),
		"action":     act,
	}})
}

func (h *H) drFloodLaunches(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var rows []DrFloodLaunch
	h.DB.Where("plant_id IN ?", ids).Order("id desc").Limit(200).Find(&rows)
	seen := map[string]bool{}
	out := []gin.H{}
	cnt := map[string]int{}
	for _, r := range rows {
		cnt[r.Batch]++
	}
	for _, r := range rows {
		if seen[r.Batch] {
			continue
		}
		seen[r.Batch] = true
		out = append(out, gin.H{"batch": r.Batch, "level": r.Level, "reason": r.Reason, "issuer": r.Issuer, "status": r.Status, "createdAt": r.CreatedAt, "plants": cnt[r.Batch]})
		if len(out) >= 20 {
			break
		}
	}
	resp.OK(c, out)
}

// drFloodLaunch 预案启动：只生成待确认记录（写操作人工确认）
func (h *H) drFloodLaunch(c *gin.Context) {
	var in struct {
		Level  int    `json:"level"`
		Reason string `json:"reason"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Level < 1 || in.Level > 4 {
		resp.Fail(c, 400, "预案等级非法")
		return
	}
	ids := mw.Get(c).PlantIDs
	batch := "YA" + time.Now().Format("060102150405")
	issuer := drUserName(h, c)
	for _, id := range ids {
		h.DB.Create(&DrFloodLaunch{Batch: batch, PlantID: id, Level: in.Level, Reason: in.Reason, Issuer: issuer, Status: "draft"})
	}
	resp.OK(c, gin.H{"batch": batch, "plants": len(ids)})
}

// ---------------- 一体化调度 ----------------

func (h *H) drDispatchOverview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	now := time.Now().Truncate(time.Hour)
	_, rain, _ := h.drRainHourly(ids, 6)
	recentRain := 0.0
	for _, v := range rain {
		recentRain += v
	}
	rainF := 1.0
	if recentRain > 3 {
		rainF = 1 + math.Min(0.3, recentRain/60)
	}
	plOut := []gin.H{}
	sugg := []gin.H{}
	var stAll []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("capacity desc").Find(&stAll)
	stBy := map[uint][]model.PumpStation{}
	for _, s := range stAll {
		stBy[s.PlantID] = append(stBy[s.PlantID], s)
	}
	nodes, links := []gin.H{}, []gin.H{}
	acc := h.drModelAcc("厂网河联合调度模型", 85)
	for _, p := range plants {
		capH := p.Capacity * 10000 / 24
		var ser []model.MetricPoint
		h.DB.Where("plant_id = ? AND code = ? AND ts >= ?", p.ID, "inflow", now.Add(-48*time.Hour)).Order("ts").Find(&ser)
		cur, load := 0.0, 0.0
		pts := []gin.H{}
		byTs := map[int64]float64{}
		for _, x := range ser {
			byTs[x.TS.Unix()] = x.Value
			if !x.TS.Before(now.Add(-24 * time.Hour)) {
				pts = append(pts, gin.H{"ts": x.TS, "v": drRound2(x.Value / capH * 100)})
			}
		}
		if len(ser) > 0 {
			cur = ser[len(ser)-1].Value
			load = cur / capH
		}
		// 预测：昨日同时段 × 近 3 小时趋势比 × 降雨系数
		lastT := now
		if len(ser) > 0 {
			lastT = ser[len(ser)-1].TS
		}
		trend, a, b := 1.0, 0.0, 0.0
		for i := 0; i < 3; i++ {
			t := lastT.Add(-time.Duration(i) * time.Hour)
			a += byTs[t.Unix()]
			b += byTs[t.Add(-24*time.Hour).Unix()]
		}
		if b > 0 {
			trend = a / b
		}
		fc := []gin.H{}
		peak, peakH := 0.0, 0
		for i := 1; i <= 6; i++ {
			t := lastT.Add(time.Duration(i) * time.Hour)
			y := byTs[t.Add(-24*time.Hour).Unix()]
			if y == 0 {
				y = cur
			}
			v := y * trend * rainF / capH
			if v > peak {
				peak, peakH = v, i
			}
			fc = append(fc, gin.H{"ts": t, "v": drRound2(v * 100)})
		}
		sts := stBy[p.ID]
		run, flow := 0, 0.0
		for _, s := range sts {
			if s.Kind != "rain" && s.Status == "running" {
				run++
				flow += s.Capacity * (0.45 + math.Min(0.4, s.Level/10))
			}
		}
		plOut = append(plOut, gin.H{"id": p.ID, "name": p.Name, "short": p.ShortName, "capacity": p.Capacity, "capH": drRound2(capH), "inflow": drRound2(cur),
			"load": drRound2(load * 100), "peak": drRound2(peak * 100), "peakH": peakH, "series": pts, "forecast": fc, "stations": len(sts), "running": run, "pumpFlow": drRound2(flow)})
		// 拓扑：厂节点 + 前 6 座中途泵站/调蓄池 + 其余汇总
		nodes = append(nodes, gin.H{"id": fmt.Sprintf("p%d", p.ID), "name": p.ShortName, "type": "plant", "load": drRound2(load * 100), "value": drRound2(cur)})
		shown := 0
		other, otherN := 0.0, 0
		var mids []model.PumpStation
		for _, s := range sts {
			if s.Kind == "rain" {
				continue
			}
			f := 0.0
			if s.Status == "running" {
				f = s.Capacity * (0.45 + math.Min(0.4, s.Level/10))
			}
			if shown < 6 {
				shown++
				nodes = append(nodes, gin.H{"id": fmt.Sprintf("s%d", s.ID), "name": s.Name, "type": s.Kind, "status": s.Status, "level": s.Level, "value": drRound2(s.Capacity), "plant": p.ID})
				links = append(links, gin.H{"source": fmt.Sprintf("s%d", s.ID), "target": fmt.Sprintf("p%d", p.ID), "value": drRound2(f)})
			} else {
				other += f
				otherN++
			}
			if s.Kind == "sewage" && s.Status == "running" && len(mids) < 3 {
				mids = append(mids, s)
			}
		}
		if otherN > 0 {
			nodes = append(nodes, gin.H{"id": fmt.Sprintf("o%d", p.ID), "name": fmt.Sprintf("其余%d座", otherN), "type": "group", "value": drRound2(other), "plant": p.ID})
			links = append(links, gin.H{"source": fmt.Sprintf("o%d", p.ID), "target": fmt.Sprintf("p%d", p.ID), "value": drRound2(other)})
		}
		// AI 调度建议
		if peak > 1.0 && len(mids) > 0 {
			tg := []gin.H{}
			nm := []string{}
			for _, s := range mids {
				tg = append(tg, gin.H{"type": "pump", "id": s.ID, "name": s.Name, "command": "降频 20% 运行，前池液位上限放宽至 3.5m"})
				nm = append(nm, s.Name)
			}
			sugg = append(sugg, gin.H{"plantId": p.ID, "kind": "overload", "level": "orange", "model": "厂网河联合调度模型", "confidence": acc,
				"conclusion": fmt.Sprintf("预计 %dh 后%s进水超负荷 %.0f%%，建议 %d 座中途泵站降频 20%%", peakH, p.ShortName, (peak-1)*100, len(mids)),
				"evidence":   fmt.Sprintf("当前负荷率 %.0f%%，近 3h 较昨日同期 %+.0f%%，近 6h 面雨量 %.1f mm；预测峰值 %.0f%%（设计 %.1f 万m³/d）", load*100, (trend-1)*100, recentRain, peak*100, p.Capacity),
				"action":     "利用管网在线调蓄削峰：" + strings.Join(nm, "、") + " 降频 20%", "targets": tg})
		} else if peak < 0.75 && len(sts) > 0 {
			sugg = append(sugg, gin.H{"plantId": p.ID, "kind": "low", "level": "blue", "model": "厂网河联合调度模型", "confidence": acc,
				"conclusion": fmt.Sprintf("%s未来 6h 负荷率不超过 %.0f%%，有富余处理能力", p.ShortName, peak*100),
				"evidence":   fmt.Sprintf("当前负荷率 %.0f%%，设计 %.1f 万m³/d", load*100, p.Capacity),
				"action":     "可承接相邻片区转输水量，或安排检修窗口", "targets": []gin.H{}})
		}
		// 高液位泵站 / 调蓄池：雨前预降
		var hl []model.PumpStation
		for _, s := range sts {
			if s.Kind != "rain" && s.Level >= 3.2 && len(hl) < 3 {
				hl = append(hl, s)
			}
		}
		if len(hl) > 0 {
			tg := []gin.H{}
			nm := []string{}
			for _, s := range hl {
				cmd := "前池液位降至 1.5m 运行"
				if s.Kind == "storage" {
					cmd = "雨前放空至 20% 库容"
				}
				tg = append(tg, gin.H{"type": map[bool]string{true: "storage", false: "pump"}[s.Kind == "storage"], "id": s.ID, "name": s.Name, "command": cmd})
				nm = append(nm, fmt.Sprintf("%s(%.1fm)", s.Name, s.Level))
			}
			sugg = append(sugg, gin.H{"plantId": p.ID, "kind": "prelower", "level": "yellow", "model": "溢流风险预测模型", "confidence": h.drModelAcc("溢流风险预测模型", 83),
				"conclusion": fmt.Sprintf("%s片区 %d 座站点前池高液位，降雨时溢流风险上升", p.ShortName, len(hl)),
				"evidence":   "前池液位 ≥3.2m（预警 4.2m）：" + strings.Join(nm, "、"),
				"action":     "建议雨前预降液位，腾出管网调蓄空间", "targets": tg})
		}
	}
	sort.SliceStable(sugg, func(i, j int) bool {
		o := map[string]int{"overload": 0, "prelower": 1, "low": 2}
		return o[sugg[i]["kind"].(string)] < o[sugg[j]["kind"].(string)]
	})
	var stor []model.PumpStation
	h.DB.Where("plant_id IN ? AND kind = ?", ids, "storage").Order("level desc").Limit(12).Find(&stor)
	resp.OK(c, gin.H{"plants": plOut, "nodes": nodes, "links": links, "suggestions": sugg, "storage": stor, "recentRain": drRound2(recentRain)})
}

var drDispFlow = map[string][]string{"draft": {"issued", "rejected"}, "issued": {"executing"}, "executing": {"done"}}

func (h *H) drDispatchOrders(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	q := h.DB.Model(&DrDispatchOrder{}).Where("plant_id IN ?", ids)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	var total int64
	q.Count(&total)
	page, size := drPageSize(c)
	var rows []DrDispatchOrder
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	names := h.plantNames(ids)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	var st []drKV
	h.DB.Model(&DrDispatchOrder{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&st)
	resp.OK(c, gin.H{"list": rows, "total": total, "status": st})
}

// drDispatchCreate AI 建议 → 调度指令草稿（需人工确认下发）
func (h *H) drDispatchCreate(c *gin.Context) {
	var in struct {
		Reason  string `json:"reason"`
		FromAI  bool   `json:"fromAi"`
		Targets []struct {
			Type    string `json:"type"`
			ID      uint   `json:"id"`
			Command string `json:"command"`
		} `json:"targets"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Targets) == 0 || len(in.Targets) > 20 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	ids := mw.Get(c).PlantIDs
	issuer := drUserName(h, c)
	var out []DrDispatchOrder
	for i, t := range in.Targets {
		var s model.PumpStation
		if h.DB.Where("id = ? AND plant_id IN ?", t.ID, ids).First(&s).Error != nil {
			resp.Fail(c, 403, "调度对象不在权限范围内")
			return
		}
		o := DrDispatchOrder{Code: fmt.Sprintf("DD%s%02d", time.Now().Format("060102150405"), i+1), PlantID: s.PlantID, TargetType: t.Type, TargetID: s.ID,
			TargetName: s.Name, Command: t.Command, Reason: in.Reason, Issuer: issuer, Status: "draft", FromAI: in.FromAI}
		if err := h.DB.Create(&o).Error; err != nil {
			resp.Fail(c, 500, err.Error())
			return
		}
		out = append(out, o)
	}
	resp.OK(c, out)
}

func (h *H) drDispatchUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	c.ShouldBindJSON(&in)
	var o DrDispatchOrder
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&o).Error != nil {
		resp.Fail(c, 404, "指令不存在")
		return
	}
	ok := false
	for _, s := range drDispFlow[o.Status] {
		ok = ok || s == in.Status
	}
	if !ok {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", o.Status, in.Status))
		return
	}
	o.Status = in.Status
	h.DB.Save(&o)
	resp.OK(c, o)
}

// drHouseholdAI 偷排漏排识别（规则代理）：夜间（0–5 时）COD 相对日间突增、超限时段、许可与行业画像综合研判
func (h *H) drHouseholdAI(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var hh model.Household
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&hh).Error != nil {
		resp.Fail(c, 404, "排水户不存在")
		return
	}
	var pts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = ? AND target_id = ?", ids, "household", hh.ID).Find(&pts)
	acc := h.drModelAcc("排水户偷排风险画像模型", 80)
	out := gin.H{"model": "排水户偷排风险画像模型", "confidence": acc, "monitored": len(pts) > 0}
	score := drIndW[hh.Industry]
	if hh.Permit == "过期" || hh.Permit == "未办" {
		score += 20
	}
	if hh.Risk == "高" {
		score += 20
	}
	if len(pts) == 0 {
		out["score"] = math.Min(99, score)
		out["conclusion"] = fmt.Sprintf("未安装在线监测，按行业与许可画像评估偷排风险 %.0f 分", math.Min(99, score))
		out["evidence"] = fmt.Sprintf("%s类、%s户、排水许可%s、画像风险%s、日排水量 %.0f m³/d", hh.Industry, hh.Level, hh.Permit, hh.Risk, hh.DailyFlow)
		out["action"] = "建议纳入夜间巡查，重点户可加装出口 COD/电导率在线监测"
		resp.OK(c, out)
		return
	}
	p := pts[0]
	var rs []model.MonitorReading
	h.DB.Where("point_id = ? AND ts >= ?", p.ID, time.Now().AddDate(0, 0, -7)).Order("ts").Find(&rs)
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	var ns, nn, ds, dn float64
	over := 0
	var peak model.MonitorReading
	for _, r := range rs {
		hr := r.TS.In(loc).Hour()
		if hr < 5 {
			ns += r.Value
			nn++
		} else if hr >= 8 && hr < 20 {
			ds += r.Value
			dn++
		}
		if p.Limit > 0 && r.Value > p.Limit {
			over++
		}
		if r.Value > peak.Value {
			peak = r
		}
	}
	ratio := 0.0
	if nn > 0 && dn > 0 && ds > 0 {
		ratio = (ns / nn) / (ds / dn)
	}
	if ratio > 1.2 {
		score += math.Min(30, (ratio-1)*40)
	}
	score += math.Min(25, float64(over)*3)
	score = math.Min(99, score)
	out["score"] = score
	out["nightRatio"] = drRound2(ratio)
	out["overHours"] = over
	lv := "低"
	if score >= 70 {
		lv = "高"
	} else if score >= 45 {
		lv = "中"
	}
	out["level"] = lv
	out["conclusion"] = fmt.Sprintf("偷排漏排嫌疑%s（%.0f 分）：近 7 日夜间 COD 为日间的 %.2f 倍，超限 %d 小时", lv, score, ratio, over)
	ev := fmt.Sprintf("监测点 %s（限值 %.0f %s）；夜间(0–5时)均值 %.0f、日间(8–20时)均值 %.0f", p.Name, p.Limit, p.Unit, ns/math.Max(1, nn), ds/math.Max(1, dn))
	if peak.Value > 0 {
		ev += fmt.Sprintf("；峰值 %.0f %s 出现在 %s", peak.Value, p.Unit, peak.TS.In(loc).Format("01-02 15:04"))
	}
	out["evidence"] = ev + fmt.Sprintf("；许可%s、行业%s", hh.Permit, hh.Industry)
	switch lv {
	case "高":
		out["action"] = "建议安排夜间突击检查并采样留证，核查预处理设施运行记录（执法处置需人工确认）"
	case "中":
		out["action"] = "建议加密夜间监测频次，下次巡查重点核查预处理设施"
	default:
		out["action"] = "排放规律正常，保持常规监管"
	}
	resp.OK(c, out)
}

// =====================================================================
// T09 补全（2026-12-08 下午）：泵站能效/调蓄池蓄放/启停建议、河道断面水质、农污设备/抽检/运维考核、预案确认
// 新表：dr_river_sections / dr_river_readings / dr_rural_samples / dr_rural_faults
// =====================================================================

// DrRiverSection 河道监测断面
type DrRiverSection struct {
	ID      uint    `gorm:"primaryKey" json:"id"`
	PlantID uint    `gorm:"index" json:"plantId"`
	Code    string  `gorm:"size:32;uniqueIndex" json:"code"`
	River   string  `gorm:"size:32" json:"river"`
	Name    string  `gorm:"size:64" json:"name"`
	Lng     float64 `json:"lng"`
	Lat     float64 `json:"lat"`
	Target  int     `json:"target"` // 水质目标类别 3=Ⅲ 4=Ⅳ
	Base    float64 `json:"-"`      // 本底污染系数（演示）
}

func (DrRiverSection) TableName() string { return "dr_river_sections" }

// DrRiverReading 断面水质逐时
type DrRiverReading struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	SectionID uint      `gorm:"index:idx_drr,priority:1" json:"sectionId"`
	TS        time.Time `gorm:"index:idx_drr,priority:2" json:"ts"`
	COD       float64   `json:"cod"`
	NH3       float64   `json:"nh3"`
	TP        float64   `json:"tp"`
	DO        float64   `json:"do"`
}

func (DrRiverReading) TableName() string { return "dr_river_readings" }

// DrRuralSample 农污站出水抽检
type DrRuralSample struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index" json:"plantId"`
	StationID uint      `gorm:"index" json:"stationId"`
	SampledAt time.Time `json:"sampledAt"`
	COD       float64   `json:"cod"`
	NH3       float64   `json:"nh3"`
	TP        float64   `json:"tp"`
	Pass      bool      `json:"pass"`
	Agency    string    `gorm:"size:32" json:"agency"`
}

func (DrRuralSample) TableName() string { return "dr_rural_samples" }

// DrRuralFault 农污站故障与响应记录（运维单位考核）
type DrRuralFault struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	StationID   uint       `gorm:"index" json:"stationId"`
	Vendor      string     `gorm:"size:32;index" json:"vendor"`
	Kind        string     `gorm:"size:16" json:"kind"`
	ReportedAt  time.Time  `json:"reportedAt"`
	RespondedAt *time.Time `json:"respondedAt"`
	FixedAt     *time.Time `json:"fixedAt"`
}

func (DrRuralFault) TableName() string { return "dr_rural_faults" }

var drVendors = []string{"苏水运维（演示）", "绿源环境（演示）", "清泉水务（演示）", "碧波环保（演示）"}

// drVendorOf 按镇街固定分配运维单位
func drVendorOf(town string) string {
	h := 0
	for _, r := range town {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return drVendors[h%len(drVendors)]
}

// GB3838 地表水类别（COD、氨氮、总磷取最差）
func drWaterClass(cod, nh3, tp float64) int {
	cls := func(v float64, th []float64) int {
		for i, t := range th {
			if v <= t {
				return i + 1
			}
		}
		return 6
	}
	c := cls(cod, []float64{15, 15, 20, 30, 40})
	if x := cls(nh3, []float64{0.15, 0.5, 1.0, 1.5, 2.0}); x > c {
		c = x
	}
	if x := cls(tp, []float64{0.02, 0.1, 0.2, 0.3, 0.4}); x > c {
		c = x
	}
	return c
}

var drClassName = []string{"", "Ⅰ类", "Ⅱ类", "Ⅲ类", "Ⅳ类", "Ⅴ类", "劣Ⅴ类"}

func drSeedExtra(h *H) {
	var n int64
	h.DB.Model(&DrRiverSection{}).Count(&n)
	if n > 0 {
		return
	}
	t0 := time.Now()
	r := rand.New(rand.NewSource(20261209))
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	// 河道断面：每厂按其排口所在河道各设 1–2 个断面
	var secs []DrRiverSection
	for _, p := range plants {
		var outs []model.Outfall
		h.DB.Where("plant_id = ?", p.ID).Order("id").Find(&outs)
		seen := map[string]int{}
		np := 0
		for _, o := range outs {
			if np >= 4 || seen[o.River] >= 2 || (seen[o.River] == 1 && r.Float64() < 0.6) {
				continue
			}
			np++
			seen[o.River]++
			tag := "上游"
			if seen[o.River] == 2 {
				tag = "下游"
			}
			tgt := 4
			if strings.Contains(o.River, "湖") {
				tgt = 3
			}
			secs = append(secs, DrRiverSection{PlantID: p.ID, Code: fmt.Sprintf("DM%02d%02d", p.ID, len(secs)+1), River: o.River,
				Name: fmt.Sprintf("%s·%s%s断面", o.River, p.ShortName, tag), Lng: o.Lng + (r.Float64()-0.5)*0.01, Lat: o.Lat + (r.Float64()-0.5)*0.01,
				Target: tgt, Base: 0.55 + r.Float64()*0.6})
		}
	}
	h.DB.CreateInBatches(&secs, 100)
	// 逐时水质：本底 + 日变化 + 降雨后溢流冲击（与各厂实测雨量一致）
	end := time.Now().Truncate(time.Hour)
	var rd []DrRiverReading
	for _, sct := range secs {
		var pids []uint
		h.DB.Model(&model.MonitorPoint{}).Where("plant_id = ? AND kind = ?", sct.PlantID, "rain").Pluck("id", &pids)
		rain := map[int64]float64{}
		if len(pids) > 0 {
			var rs []model.MonitorReading
			h.DB.Where("point_id IN ?", pids).Find(&rs)
			cnt := map[int64]float64{}
			for _, x := range rs {
				k := x.TS.Truncate(time.Hour).Unix()
				rain[k] += x.Value
				cnt[k]++
			}
			for k := range rain {
				rain[k] /= cnt[k]
			}
		}
		shock := 0.0
		for i := 7 * 24; i >= 1; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			shock = shock*0.93 + rain[ts.Unix()]*0.12
			diur := 1 + 0.08*math.Sin(float64(ts.Hour()-14)/24*2*math.Pi)
			f := sct.Base * diur * (1 + shock)
			rd = append(rd, DrRiverReading{SectionID: sct.ID, TS: ts, COD: drRound2(16 + 14*f + r.NormFloat64()), NH3: drRound2(math.Max(0.1, 0.35+0.95*f+r.NormFloat64()*0.05)),
				TP: drRound2(math.Max(0.02, 0.08+0.18*f+r.NormFloat64()*0.01)), DO: drRound2(math.Max(1.5, 7.2-2.6*f+r.NormFloat64()*0.2))})
		}
	}
	h.DB.CreateInBatches(&rd, 1000)
	// 农污抽检（近 6 个月每月 20% 站点）与故障记录（近 90 天）
	var st []model.RuralStation
	h.DB.Order("id").Find(&st)
	var smp []DrRuralSample
	var fl []DrRuralFault
	now := time.Now()
	for _, s := range st {
		for m := 0; m < 6; m++ {
			if r.Float64() > 0.25 {
				continue
			}
			bad := !s.Compliant && r.Float64() < 0.6 || r.Float64() < 0.06
			cod, nh3, tp := 25+r.Float64()*30, 1.5+r.Float64()*4.5, 0.3+r.Float64()*0.9
			if bad {
				cod, nh3, tp = 62+r.Float64()*40, 9+r.Float64()*8, 1.6+r.Float64()*1.5
			}
			smp = append(smp, DrRuralSample{PlantID: s.PlantID, StationID: s.ID, SampledAt: now.AddDate(0, -m, -r.Intn(25)), COD: drRound2(cod), NH3: drRound2(nh3),
				TP: drRound2(tp), Pass: cod <= 60 && nh3 <= 8 && tp <= 1.5, Agency: []string{"区环境监测站", "第三方检测（演示）"}[r.Intn(2)]})
		}
		nf := 0
		if s.Status == "fault" {
			nf = 1 + r.Intn(2)
		} else if r.Float64() < 0.18 {
			nf = 1
		}
		v := drVendorOf(s.Town)
		slow := map[string]float64{drVendors[0]: 1, drVendors[1]: 1.6, drVendors[2]: 0.8, drVendors[3]: 2.2}[v]
		for k := 0; k < nf; k++ {
			rep := now.Add(-time.Duration(r.Intn(90*24)) * time.Hour)
			f := DrRuralFault{PlantID: s.PlantID, StationID: s.ID, Vendor: v, Kind: []string{"提升泵故障", "风机故障", "电控故障", "通讯中断", "出水超标"}[r.Intn(5)], ReportedAt: rep}
			if !(s.Status == "fault" && k == 0) {
				ra := rep.Add(time.Duration((1 + r.Float64()*5) * slow * float64(time.Hour)))
				fx := ra.Add(time.Duration((4 + r.Float64()*30) * slow * float64(time.Hour)))
				f.RespondedAt, f.FixedAt = &ra, &fx
			}
			fl = append(fl, f)
		}
	}
	h.DB.CreateInBatches(&smp, 500)
	h.DB.CreateInBatches(&fl, 500)
	log.Printf("[drainage] extra demo data: %d river sections, %d readings, %d rural samples, %d faults (%s)", len(secs), len(rd), len(smp), len(fl), time.Since(t0).Round(time.Millisecond))
}

// ---------------- 泵站运行优化 ----------------

// 峰谷电价时段（江苏一般工商业，演示配置）
func drTariff(hr int) (string, float64) {
	switch {
	case (hr >= 8 && hr < 11) || (hr >= 17 && hr < 22):
		return "峰", 1.08
	case hr >= 0 && hr < 8:
		return "谷", 0.32
	}
	return "平", 0.65
}

// drPumpHead 泵站扬程（演示：按站点 id 稳定取 8–20m）；单位电耗 kWh/千m³ = 2.725×H/η（η 取泵组平均健康度折算 0.55–0.82）
func drPumpHead(id uint, kind string) float64 {
	base := map[string]float64{"sewage": 10, "integrated": 8, "rain": 6}[kind]
	if base == 0 {
		base = 8
	}
	return base + float64((id*37)%9)
}
func drPumpEta(avgHealth float64) float64 {
	if avgHealth <= 0 {
		avgHealth = 85
	}
	return math.Max(0.5, math.Min(0.82, 0.3+avgHealth/180))
}

func (h *H) drPumpOps(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var ps model.PumpStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&ps).Error != nil {
		resp.Fail(c, 404, "泵站不存在")
		return
	}
	var devs []model.Device
	h.DB.Where("plant_id IN ? AND station_type = ? AND station_id = ?", ids, "pump", ps.ID).Find(&devs)
	pumps, running := 0, 0
	powerRun, powerAll, hsum := 0.0, 0.0, 0.0
	for _, d := range devs {
		if d.Category != "水泵" {
			continue
		}
		pumps++
		hsum += d.Health
		powerAll += d.PowerKW
		if d.Status == "running" {
			running++
			powerRun += d.PowerKW
		}
	}
	if pumps == 0 {
		pumps = ps.PumpCount
	}
	var lp model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = ? AND target_id = ? AND kind = ?", ids, "pump", ps.ID, "level").Limit(1).Find(&lp)
	var rs []model.MonitorReading
	if lp.ID > 0 {
		h.DB.Where("point_id = ? AND ts >= ?", lp.ID, time.Now().Add(-72*time.Hour)).Order("ts").Find(&rs)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	// 逐时估算：流量 = 能力 × 运行比例 ×(0.55+液位/10)；电耗 = 流量 × 单位电耗（扬程/效率）
	head, eta := drPumpHead(ps.ID, ps.Kind), drPumpEta(hsum/math.Max(1, float64(pumps)))
	unitE := 2.725 * head / eta // kWh/千m³
	runRatio := float64(running) / math.Max(1, float64(pumps))
	intermittent := false
	if runRatio == 0 && ps.Kind != "storage" {
		// 无泵处于运行态：按液位启停间歇运行估算（演示）
		runRatio, intermittent = 0.35, true
		if powerRun == 0 && pumps > 0 {
			powerRun = powerAll / float64(pumps)
		}
	}
	series := []gin.H{}
	var kwh, vol, cost, peakKwh float64
	maxDepth := 4.5
	for _, x := range rs {
		lf := 0.55 + math.Min(0.4, x.Value/10)
		q := ps.Capacity * runRatio * lf
		e := q * unitE / 1000 * (1 + 0.15*(1-lf))
		if ps.Kind == "storage" {
			q, e = 0, powerRun*0.3
		}
		hr := x.TS.In(loc).Hour()
		tag, price := drTariff(hr)
		kwh += e
		vol += q
		cost += e * price
		if tag == "峰" {
			peakKwh += e
		}
		row := gin.H{"ts": x.TS, "level": x.Value, "flow": drRound2(q), "kwh": drRound2(e), "tariff": tag}
		if ps.Kind == "storage" {
			row["fill"] = drRound2(math.Min(100, x.Value/maxDepth*100))
		}
		series = append(series, row)
	}
	intensity := 0.0
	if vol > 0 {
		intensity = kwh / vol * 1000
	}
	bench := map[string]float64{"sewage": 50, "rain": 30, "integrated": 45, "storage": 0}[ps.Kind]
	ai := gin.H{"model": "泵站智能调度模型", "confidence": h.drModelAcc("泵站智能调度模型", 84)}
	acts := []string{}
	if ps.Level >= 3.2 && running < pumps {
		acts = append(acts, fmt.Sprintf("前池液位 %.2fm 偏高，建议增开 1 台泵（当前 %d/%d 台）", ps.Level, running, pumps))
	} else if ps.Level <= 1.2 && running > 1 {
		acts = append(acts, fmt.Sprintf("前池液位 %.2fm 偏低，建议停 1 台泵，避免频繁启停与气蚀", ps.Level))
	}
	peakShare := 0.0
	if kwh > 0 {
		peakShare = peakKwh / kwh
	}
	if peakShare > 0.35 && ps.Kind != "storage" {
		acts = append(acts, fmt.Sprintf("峰时段电量占 %.0f%%，建议谷电时段（0–8 时）预抽降液位至 1.2m、峰时段少开 1 台，预计电费降低约 %.0f%%", peakShare*100, math.Min(18, peakShare*30)))
	}
	if bench > 0 && intensity > bench*1.15 {
		acts = append(acts, fmt.Sprintf("单位电耗 %.1f kWh/千m³ 高于同类基准 %.0f，建议核查泵组效率与管路阻力", intensity, bench))
	}
	if ps.Kind == "storage" {
		fill := math.Min(100, ps.Level/maxDepth*100)
		if fill > 40 {
			acts = append(acts, fmt.Sprintf("调蓄池当前蓄水 %.0f%%（约 %.0f m³），建议晴天低谷时段放空至 20%% 以下，为下一场降雨腾出容量", fill, ps.Capacity*fill/100))
		} else {
			acts = append(acts, fmt.Sprintf("调蓄池当前蓄水 %.0f%%，可用调蓄容量约 %.0f m³", fill, ps.Capacity*(1-fill/100)))
		}
	}
	if len(acts) == 0 {
		acts = append(acts, "运行工况正常，维持当前启停策略")
	}
	ai["conclusion"] = acts[0]
	mode := ""
	if intermittent {
		mode = "（当前无泵运行，按液位启停间歇运行估算）"
	}
	ai["evidence"] = mode + fmt.Sprintf("近 72h：估算输送水量 %.0f m³、电耗 %.0f kWh、电费 %.0f 元；峰时段电量占 %.0f%%；运行泵 %d/%d 台（运行功率 %.0f kW）；扬程约 %.0f m、泵组效率约 %.0f%%", vol, kwh, cost, peakShare*100, running, pumps, powerRun, head, eta*100)
	ai["action"] = strings.Join(acts, "；")
	resp.OK(c, gin.H{"station": ps, "pumps": pumps, "running": running, "powerRun": powerRun, "powerAll": powerAll, "series": series,
		"kwh": drRound2(kwh), "volume": drRound2(vol), "cost": drRound2(cost), "intensity": drRound2(intensity), "bench": bench, "head": head, "eta": drRound2(eta * 100), "peakShare": drRound2(peakShare * 100), "ai": ai})
}

// drPumpEnergyRank 泵站单位电耗估算排行（kWh/千m³ = 2.725×扬程/效率，效率按泵组平均健康度折算）
func (h *H) drPumpEnergyRank(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var rows []struct {
		ID         uint
		Name, Kind string
		Hl         float64
		NRun, N    int64
	}
	h.DB.Raw(`SELECT s.id, s.name, s.kind, AVG(d.health) AS hl,
		SUM(CASE WHEN d.status='running' THEN 1 ELSE 0 END) AS n_run, COUNT(d.id) AS n
		FROM pump_stations s LEFT JOIN devices d ON d.station_type='pump' AND d.station_id=s.id AND d.category='水泵'
		WHERE s.plant_id IN ? AND s.kind IN ? GROUP BY s.id, s.name, s.kind`, ids, []string{"sewage", "integrated", "rain"}).Scan(&rows)
	out := []gin.H{}
	for _, x := range rows {
		head, eta := drPumpHead(x.ID, x.Kind), drPumpEta(x.Hl)
		bench := map[string]float64{"sewage": 50, "rain": 30, "integrated": 45}[x.Kind]
		ie := 2.725 * head / eta
		out = append(out, gin.H{"id": x.ID, "name": x.Name, "kind": x.Kind, "intensity": drRound2(ie), "bench": bench, "over": drRound2((ie/bench - 1) * 100),
			"eta": drRound2(eta * 100), "head": head, "running": x.NRun, "pumps": x.N})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["over"].(float64) > out[j]["over"].(float64) })
	if len(out) > 10 {
		out = out[:10]
	}
	resp.OK(c, out)
}

// ---------------- 河道断面水质 ----------------

func (h *H) drRiverSections(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var secs []DrRiverSection
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&secs)
	sids := make([]uint, 0, len(secs))
	for _, s := range secs {
		sids = append(sids, s.ID)
	}
	var ts []time.Time
	h.DB.Model(&DrRiverReading{}).Where("section_id IN ?", sids).Order("ts desc").Limit(1).Pluck("ts", &ts)
	last := map[uint]DrRiverReading{}
	if len(ts) > 0 {
		var rs []DrRiverReading
		h.DB.Where("section_id IN ? AND ts = ?", sids, ts[0]).Find(&rs)
		for _, x := range rs {
			last[x.SectionID] = x
		}
	}
	names := h.plantNames(ids)
	out := []gin.H{}
	cnt := map[string]int{}
	reach := 0
	for _, s := range secs {
		x := last[s.ID]
		cls := drWaterClass(x.COD, x.NH3, x.TP)
		cnt[drClassName[cls]]++
		ok := cls <= s.Target
		if ok {
			reach++
		}
		out = append(out, gin.H{"id": s.ID, "code": s.Code, "river": s.River, "name": s.Name, "plant": names[s.PlantID], "lng": s.Lng, "lat": s.Lat,
			"target": drClassName[s.Target], "cls": cls, "class": drClassName[cls], "reach": ok, "cod": x.COD, "nh3": x.NH3, "tp": x.TP, "do": x.DO, "ts": x.TS})
	}
	resp.OK(c, gin.H{"list": out, "classes": cnt, "reach": reach, "total": len(secs)})
}

func (h *H) drRiverSeries(c *gin.Context) {
	var s DrRiverSection
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&s).Error != nil {
		resp.Fail(c, 404, "断面不存在")
		return
	}
	var rs []DrRiverReading
	h.DB.Where("section_id = ?", s.ID).Order("ts").Find(&rs)
	out := make([]gin.H, 0, len(rs))
	worst := 0
	for _, x := range rs {
		cls := drWaterClass(x.COD, x.NH3, x.TP)
		if cls > worst {
			worst = cls
		}
		out = append(out, gin.H{"ts": x.TS, "cod": x.COD, "nh3": x.NH3, "tp": x.TP, "do": x.DO, "cls": cls})
	}
	resp.OK(c, gin.H{"section": s, "target": drClassName[s.Target], "worst": drClassName[worst], "series": out})
}

// ---------------- 农污站详情与运维考核 ----------------

func (h *H) drRuralDetail(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var st model.RuralStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&st).Error != nil {
		resp.Fail(c, 404, "站点不存在")
		return
	}
	var devs []model.Device
	h.DB.Where("plant_id IN ? AND station_type = ? AND station_id = ?", ids, "rural", st.ID).Order("id").Find(&devs)
	var smp []DrRuralSample
	h.DB.Where("station_id = ? AND plant_id IN ?", st.ID, ids).Order("sampled_at desc").Limit(12).Find(&smp)
	var fl []DrRuralFault
	h.DB.Where("station_id = ? AND plant_id IN ?", st.ID, ids).Order("reported_at desc").Limit(10).Find(&fl)
	resp.OK(c, gin.H{"station": st, "vendor": drVendorOf(st.Town), "devices": devs, "samples": smp, "faults": fl})
}

func (h *H) drRuralVendors(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var st []model.RuralStation
	h.DB.Select("id, town, status, compliant").Where("plant_id IN ?", ids).Find(&st)
	type agg struct {
		Stations, Online, Running, Fault, Comp int
		Faults, Open                           int
		RespH, FixH                            float64
		NResp, NFix                            int
		Samples, Pass                          int
		Towns                                  map[string]bool
	}
	m := map[string]*agg{}
	vOf := map[uint]string{}
	for _, s := range st {
		v := drVendorOf(s.Town)
		vOf[s.ID] = v
		a := m[v]
		if a == nil {
			a = &agg{Towns: map[string]bool{}}
			m[v] = a
		}
		a.Stations++
		a.Towns[s.Town] = true
		if s.Status != "offline" {
			a.Online++
		}
		if s.Status == "running" {
			a.Running++
		}
		if s.Status == "fault" {
			a.Fault++
		}
		if s.Compliant {
			a.Comp++
		}
	}
	var fl []DrRuralFault
	h.DB.Where("plant_id IN ?", ids).Find(&fl)
	for _, f := range fl {
		a := m[f.Vendor]
		if a == nil {
			continue
		}
		a.Faults++
		if f.FixedAt == nil {
			a.Open++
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
	var smp []DrRuralSample
	h.DB.Select("station_id, pass").Where("plant_id IN ?", ids).Find(&smp)
	for _, s := range smp {
		if a := m[vOf[s.StationID]]; a != nil {
			a.Samples++
			if s.Pass {
				a.Pass++
			}
		}
	}
	out := []gin.H{}
	for v, a := range m {
		online := float64(a.Online) / math.Max(1, float64(a.Stations)) * 100
		resp_ := a.RespH / math.Max(1, float64(a.NResp))
		fix := a.FixH / math.Max(1, float64(a.NFix))
		passR := float64(a.Pass) / math.Max(1, float64(a.Samples)) * 100
		// 综合得分：在线率 30 + 抽检达标 30 + 响应时效 20（≤2h 满分，≥8h 0 分）+ 修复时效 20（≤12h 满分，≥48h 0 分）
		score := online*0.3 + passR*0.3 + 20*math.Max(0, math.Min(1, (8-resp_)/6)) + 20*math.Max(0, math.Min(1, (48-fix)/36))
		grade := "优秀"
		if score < 70 {
			grade = "待改进"
		} else if score < 85 {
			grade = "合格"
		}
		out = append(out, gin.H{"vendor": v, "towns": len(a.Towns), "stations": a.Stations, "online": drRound2(online), "fault": a.Fault, "faults": a.Faults, "open": a.Open,
			"respH": drRound2(resp_), "fixH": drRound2(fix), "samples": a.Samples, "passRate": drRound2(passR), "score": drRound2(score), "grade": grade})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["score"].(float64) > out[j]["score"].(float64) })
	resp.OK(c, out)
}

// ---------------- 预案启动确认 ----------------

func (h *H) drFloodLaunchUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	c.ShouldBindJSON(&in)
	if in.Status != "confirmed" && in.Status != "cancelled" && in.Status != "closed" {
		resp.Fail(c, 400, "状态非法")
		return
	}
	ids := mw.Get(c).PlantIDs
	var rows []DrFloodLaunch
	h.DB.Where("batch = ? AND plant_id IN ?", c.Param("batch"), ids).Find(&rows)
	if len(rows) == 0 {
		resp.Fail(c, 404, "启动单不存在")
		return
	}
	cur := rows[0].Status
	ok := (cur == "draft" && (in.Status == "confirmed" || in.Status == "cancelled")) || (cur == "confirmed" && in.Status == "closed")
	if !ok {
		resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", cur, in.Status))
		return
	}
	h.DB.Model(&DrFloodLaunch{}).Where("batch = ? AND plant_id IN ?", c.Param("batch"), ids).Update("status", in.Status)
	resp.OK(c, gin.H{"batch": c.Param("batch"), "status": in.Status})
}

// ---------------- T24-E 检查井按视窗查询（只读，高缩放叠加用） ----------------

const (
	drManholeDefaultLimit = 3000
	drManholeMaxLimit     = 8000
)

// drParseBBox 解析并校验视窗参数：必须是有限数、经纬度范围合法且 w<e、s<n
func drParseBBox(ws, ss, es, ns string) (w, s, e, n float64, ok bool) {
	var err error
	vals := [4]float64{}
	for i, raw := range [4]string{ws, ss, es, ns} {
		if vals[i], err = strconv.ParseFloat(raw, 64); err != nil || math.IsNaN(vals[i]) || math.IsInf(vals[i], 0) {
			return 0, 0, 0, 0, false
		}
	}
	w, s, e, n = vals[0], vals[1], vals[2], vals[3]
	if w >= e || s >= n || w < -180 || e > 180 || s < -90 || n > 90 {
		return 0, 0, 0, 0, false
	}
	return w, s, e, n, true
}

// drManholeLimit 限量：缺省 3000，上限 8000，非法值回落缺省
func drManholeLimit(raw string) int {
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return drManholeDefaultLimit
	}
	if v > drManholeMaxLimit {
		return drManholeMaxLimit
	}
	return v
}

// drManholesView GET /api/drainage/manholes/view?w&s&e&n&kind&limit
// 返回 {list:[[id,code,kind,lng,lat,status,depth],...], truncated}；按 PlantIDs 过滤，异常井优先保留。
func (h *H) drManholesView(c *gin.Context) {
	w, s, e, n, ok := drParseBBox(c.Query("w"), c.Query("s"), c.Query("e"), c.Query("n"))
	if !ok {
		resp.Fail(c, 400, "视窗参数非法")
		return
	}
	ids := mw.Get(c).PlantIDs
	limit := drManholeLimit(c.Query("limit"))
	q := h.DB.Model(&model.Manhole{}).Where("plant_id IN ? AND lng BETWEEN ? AND ? AND lat BETWEEN ? AND ?", ids, w, e, s, n)
	if k := strings.TrimSpace(c.Query("kind")); k != "" {
		q = q.Where("kind = ?", k)
	}
	var rows []model.Manhole
	q.Order("CASE WHEN status = 'normal' THEN 1 ELSE 0 END, id").Limit(limit + 1).Find(&rows)
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	list := make([][7]any, 0, len(rows))
	for _, m := range rows {
		list = append(list, [7]any{m.ID, m.Code, m.Kind, m.Lng, m.Lat, m.Status, m.Depth})
	}
	resp.OK(c, gin.H{"list": list, "truncated": truncated})
}
