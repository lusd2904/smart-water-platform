package handler

import (
	"strconv"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterNetwork 排水管网 / 泵站 / 排口 / 排水户 / 农污 / 监测 / 设备运维接口
func (h *H) RegisterNetwork(a *gin.RouterGroup) {
	a.GET("/network/stats", h.netStats)
	a.GET("/network/zones", h.list(func() any { return &[]model.DrainZone{} }, nil))
	a.GET("/network/geo", h.netGeo)
	a.GET("/network/segments", h.list(func() any { return &[]model.PipeSegment{} }, filt("kind", "zone_id", "cctv_grade", "road")))
	a.GET("/network/manholes", h.list(func() any { return &[]model.Manhole{} }, filt("kind", "zone_id", "status")))
	a.GET("/network/segments/:id/trace", h.trace)
	a.GET("/pumpstations", h.list(func() any { return &[]model.PumpStation{} }, filt("kind", "status")))
	a.GET("/outfalls", h.list(func() any { return &[]model.Outfall{} }, filt("kind", "status", "dry_flow")))
	a.GET("/households", h.list(func() any { return &[]model.Household{} }, filt("industry", "level", "permit", "risk")))
	a.GET("/rural", h.list(func() any { return &[]model.RuralStation{} }, filt("town", "status")))
	a.GET("/monitor/points", h.list(func() any { return &[]model.MonitorPoint{} }, filt("kind", "target", "online")))
	a.GET("/monitor/points/:id/series", h.pointSeries)
	a.GET("/devices", h.list(func() any { return &[]model.Device{} }, filt("station_type", "category", "status", "unit_id", "station_id", "critical")))
	a.GET("/devices/stats", h.deviceStats)
	a.GET("/devices/:id/telemetry", h.deviceTelemetry)
	a.GET("/devices/:id/maint", h.deviceMaint)
}

func filt(cols ...string) []string { return cols }

// list 通用分页列表：自动按用户数据权限过滤 plant_id，支持 ?plantId=&keyword=&page=&size=&sort=
func (h *H) list(newSlice func() any, cols []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := mw.Get(c)
		dst := newSlice()
		q := h.DB.Model(dst).Where("plant_id IN ?", sc.PlantIDs)
		if p := c.Query("plantId"); p != "" {
			q = q.Where("plant_id = ?", p)
		}
		for _, col := range cols {
			if v := c.Query(col); v != "" {
				q = q.Where(col+" = ?", v)
			}
		}
		if k := c.Query("keyword"); k != "" {
			q = q.Where("code LIKE ?", "%"+k+"%")
		}
		var total int64
		q.Count(&total)
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, _ := strconv.Atoi(c.DefaultQuery("size", "50"))
		if size <= 0 || size > 500 {
			size = 50
		}
		if page < 1 {
			page = 1
		}
		order := "id"
		switch c.Query("sort") {
		case "risk":
			order = "risk desc"
		case "health":
			order = "health"
		}
		q.Order(order).Offset((page - 1) * size).Limit(size).Find(dst)
		resp.OK(c, resp.Page{List: dst, Total: total})
	}
}

func (h *H) netStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	type kv struct {
		K string  `json:"k"`
		N int64   `json:"n"`
		L float64 `json:"len"`
	}
	var segs, grades, pumps, outs, hh, rural []kv
	h.DB.Model(&model.PipeSegment{}).Select("kind as k, count(*) as n, sum(length)/1000 as l").Where("plant_id IN ?", ids).Group("kind").Scan(&segs)
	h.DB.Model(&model.PipeSegment{}).Select("cctv_grade as k, count(*) as n, sum(length)/1000 as l").Where("plant_id IN ?", ids).Group("cctv_grade").Scan(&grades)
	h.DB.Model(&model.PumpStation{}).Select("kind as k, count(*) as n").Where("plant_id IN ?", ids).Group("kind").Scan(&pumps)
	h.DB.Model(&model.Outfall{}).Select("kind as k, count(*) as n").Where("plant_id IN ?", ids).Group("kind").Scan(&outs)
	h.DB.Model(&model.Household{}).Select("industry as k, count(*) as n").Where("plant_id IN ?", ids).Group("industry").Scan(&hh)
	h.DB.Model(&model.RuralStation{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&rural)
	var manholes, highRisk, points, online int64
	h.DB.Model(&model.Manhole{}).Where("plant_id IN ?", ids).Count(&manholes)
	h.DB.Model(&model.PipeSegment{}).Where("plant_id IN ? AND risk >= 70", ids).Count(&highRisk)
	h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ?", ids).Count(&points)
	h.DB.Model(&model.MonitorPoint{}).Where("plant_id IN ? AND online = ?", ids, true).Count(&online)
	resp.OK(c, gin.H{"segments": segs, "cctv": grades, "pumps": pumps, "outfalls": outs, "households": hh, "rural": rural,
		"manholes": manholes, "highRiskSegments": highRisk, "monitorPoints": points, "monitorOnline": online})
}

// netGeo 地图图层：按视窗 bbox 返回要素，避免一次下发 3 万段管线
func (h *H) netGeo(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	f := func(k string, d float64) float64 {
		v, err := strconv.ParseFloat(c.Query(k), 64)
		if err != nil {
			return d
		}
		return v
	}
	w, s, e, n := f("w", 120.3), f("s", 30.9), f("e", 121.1), f("n", 31.6)
	minD, _ := strconv.Atoi(c.DefaultQuery("minDiameter", "0"))
	limit := 8000
	var segs []struct {
		ID                     uint    `json:"id"`
		Kind                   string  `json:"kind"`
		Diameter               int     `json:"d"`
		Risk                   float64 `json:"risk"`
		Lng1, Lat1, Lng2, Lat2 float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("id, kind, diameter, risk, lng1, lat1, lng2, lat2").
		Where("plant_id IN ? AND lng1 BETWEEN ? AND ? AND lat1 BETWEEN ? AND ? AND diameter >= ?", ids, w, e, s, n, minD).
		Order("diameter desc").Limit(limit).Scan(&segs)
	lines := make([][5]any, 0, len(segs))
	for _, x := range segs {
		lines = append(lines, [5]any{x.ID, x.Kind, x.Diameter, x.Risk, [4]float64{x.Lng1, x.Lat1, x.Lng2, x.Lat2}})
	}
	var pumps []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Find(&pumps)
	var outs []model.Outfall
	h.DB.Where("plant_id IN ?", ids).Find(&outs)
	resp.OK(c, gin.H{"lines": lines, "truncated": len(segs) == limit, "pumps": pumps, "outfalls": outs})
}

// trace 上下游追溯：沿管段拓扑向下游找到排口/厂，向上游统计汇水的排水户
func (h *H) trace(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var seg model.PipeSegment
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	var down []model.PipeSegment
	cur := seg
	for i := 0; i < 400; i++ {
		var nx model.PipeSegment
		if h.DB.Where("up_id = ?", cur.DownID).First(&nx).Error != nil {
			break
		}
		down = append(down, nx)
		cur = nx
	}
	up := []uint{seg.UpID}
	frontier := []uint{seg.UpID}
	for depth := 0; depth < 60 && len(frontier) > 0 && len(up) < 5000; depth++ {
		var nx []uint
		h.DB.Model(&model.PipeSegment{}).Where("down_id IN ?", frontier).Pluck("up_id", &nx)
		up = append(up, nx...)
		frontier = nx
	}
	var hh int64
	h.DB.Model(&model.Household{}).Where("manhole_id IN ?", up).Count(&hh)
	var outfall model.Outfall
	h.DB.Where("manhole_id = ?", cur.DownID).Limit(1).Find(&outfall)
	resp.OK(c, gin.H{"segment": seg, "downstream": down, "upstreamManholes": len(up), "upstreamHouseholds": hh, "outfall": outfall})
}

func (h *H) pointSeries(c *gin.Context) {
	var p model.MonitorPoint
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&p).Error != nil {
		resp.Fail(c, 404, "监测点不存在")
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "72"))
	var rs []model.MonitorReading
	h.DB.Where("point_id = ? AND ts >= ?", p.ID, time.Now().Add(-time.Duration(hours)*time.Hour)).Order("ts").Find(&rs)
	resp.OK(c, gin.H{"point": p, "series": rs})
}

func (h *H) device(c *gin.Context) (*model.Device, bool) {
	var d model.Device
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&d).Error != nil {
		resp.Fail(c, 404, "设备不存在")
		return nil, false
	}
	return &d, true
}

func (h *H) deviceStats(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	type row struct {
		StationType string  `json:"stationType"`
		Status      string  `json:"status"`
		N           int64   `json:"n"`
		Health      float64 `json:"health"`
	}
	var rows []row
	h.DB.Model(&model.Device{}).Select("station_type, status, count(*) as n, avg(health) as health").Where("plant_id IN ?", ids).Group("station_type, status").Scan(&rows)
	var cats []struct {
		Category string `json:"category"`
		N        int64  `json:"n"`
	}
	h.DB.Model(&model.Device{}).Select("category, count(*) as n").Where("plant_id IN ?", ids).Group("category").Order("n desc").Scan(&cats)
	var worst []model.Device
	h.DB.Where("plant_id IN ? AND critical = ?", ids, true).Order("health").Limit(20).Find(&worst)
	resp.OK(c, gin.H{"byStatus": rows, "byCategory": cats, "lowestHealth": worst})
}

func (h *H) deviceTelemetry(c *gin.Context) {
	d, ok := h.device(c)
	if !ok {
		return
	}
	var rs []model.DeviceReading
	h.DB.Where("device_id = ?", d.ID).Order("ts").Find(&rs)
	out := map[string][][2]any{}
	for _, r := range rs {
		out[r.Code] = append(out[r.Code], [2]any{r.TS.Format("01-02 15:04"), r.Value})
	}
	resp.OK(c, gin.H{"device": d, "series": out})
}

func (h *H) deviceMaint(c *gin.Context) {
	d, ok := h.device(c)
	if !ok {
		return
	}
	var rs []model.MaintRecord
	h.DB.Where("device_id = ?", d.ID).Order("done_at desc").Find(&rs)
	resp.OK(c, rs)
}

var _ = gorm.ErrRecordNotFound
