package handler

import (
	"fmt"
	"hash/fnv"
	"log"
	"math"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		// 关闭演示数据开关时仅保留建表迁移，不调用 p5cInstall 以免写入演示种子与 sw_migrations 键。
		if h.DemoSeedEnabled() {
			if err := h.p5cInstall(); err != nil {
				log.Printf("[p5c] migration: %v", err)
			}
		} else {
			if err := h.DB.AutoMigrate(&P5CModel{}, &P5CCase{}, &P5CVision{}, &P5CReport{}, &SwMigration{}); err != nil {
				log.Printf("[p5c] automigrate: %v", err)
			}
		}
		ai := a.Group("/p5/ai")
		ai.GET("/models", h.p5cModels)
		ai.GET("/cases", h.p5cCases)
		ai.GET("/vision", h.p5cVision)
		ai.GET("/spatial-search", h.p5cSpatial)
		data := a.Group("/p5/data")
		data.GET("/metric", h.p5cMetric)
		data.GET("/asset", h.p5cAsset)
		data.GET("/ops", h.p5cOps)
		data.GET("/integration", h.p5cIntegration)
		iot := a.Group("/p5/iot")
		iot.GET("/video", h.p5cVideo)
	})
}
func p5cScope(c *gin.Context) []uint { return mw.Get(c).PlantIDs }
func (h *H) p5cModels(c *gin.Context) {
	rows := []P5CModel{}
	if len(p5cScope(c)) > 0 {
		h.DB.Order("id").Find(&rows)
	}
	resp.OK(c, gin.H{"items": rows, "persisted": false, "dispatchDraft": "智能派单仅生成草稿，人工复核后到 /biz/work/alarms 办理", "configPath": "/biz/config", "caliber": p5cCaliber})
}
func (h *H) p5cCases(c *gin.Context) {
	rows := []P5CCase{}
	var signed int64
	if len(p5cScope(c)) > 0 {
		h.DB.Order("id desc").Find(&rows)
		h.DB.Model(&AIAgentReport{}).Where("plant_id IN ? AND verdict IN ?", p5cScope(c), []string{"agree", "revise"}).Count(&signed)
	}
	cites := 0
	for _, r := range rows {
		cites += r.CiteCount
	}
	resp.OK(c, gin.H{"items": rows, "signedReports": signed, "citations": cites, "caliber": p5cCaliber})
}
func (h *H) p5cVision(c *gin.Context) {
	rows := []P5CVision{}
	if len(p5cScope(c)) > 0 {
		h.DB.Order("id").Find(&rows)
	}
	resp.OK(c, gin.H{"items": rows, "reviewPath": "/biz/work/alarms", "persisted": false, "caliber": p5cCaliber})
}
func (h *H) p5cSpatial(c *gin.Context) {
	scope := p5cScope(c)
	items := make([]gin.H, 0)
	q := strings.TrimSpace(c.Query("q"))
	key := q
	for _, w := range []string{"请帮我", "帮我", "请", "查询", "查找", "搜索", "显示", "看看", "有哪些", "所有", "附近", "地图", "空间", "高风险", "风险", "排水户", "管段", "排口", "企业", "管网", "的", "？", "?", "。"} {
		key = strings.ReplaceAll(key, w, " ")
	}
	words := strings.Fields(key)
	kind := ""
	for _, k := range []string{"排水户", "企业", "排口", "管段", "管网"} {
		if strings.Contains(q, k) {
			kind = k
			break
		}
	}
	var lng, lat float64
	_, _ = fmt.Sscan(c.Query("lng"), &lng)
	_, _ = fmt.Sscan(c.Query("lat"), &lat)
	near := strings.Contains(q, "附近")
	located := lng != 0 && lat != 0
	matches := func(text string, x, y float64) bool {
		for _, w := range words {
			if !strings.Contains(strings.ToLower(text), strings.ToLower(w)) {
				return false
			}
		}
		return !near || !located || math.Hypot((x-lng)*math.Cos(lat*math.Pi/180), y-lat)*111 <= 2
	}
	if len(scope) > 0 {
		var pipes []model.PipeSegment
		pipeQ := h.DB.Select("id, plant_id, code, road, kind, risk, lng1, lat1").Where("plant_id IN ?", scope)
		if strings.Contains(q, "高风险") || strings.Contains(q, "风险") {
			pipeQ = pipeQ.Where("risk >= ?", 70)
		}
		pipeQ.Order("id").Limit(3000).Find(&pipes)
		for _, p := range pipes {
			if (kind == "" || kind == "管段" || kind == "管网") && matches(p.Code+" "+p.Road+" "+p.Kind, p.Lng1, p.Lat1) {
				items = append(items, gin.H{"id": p.ID, "plantId": p.PlantID, "type": "管段", "name": p.Code, "location": p.Road, "path": "/biz/network"})
			}
		}
		var outs []model.Outfall
		h.DB.Where("plant_id IN ?", scope).Order("id").Limit(2000).Find(&outs)
		for _, o := range outs {
			if (kind == "" || kind == "排口") && matches(o.Code+" "+o.River+" "+o.Kind, o.Lng, o.Lat) {
				items = append(items, gin.H{"id": o.ID, "plantId": o.PlantID, "type": "排口", "name": o.Code, "location": o.River, "path": "/biz/network"})
			}
		}
		var hs []model.Household
		h.DB.Where("plant_id IN ?", scope).Order("id").Limit(2000).Find(&hs)
		for _, x := range hs {
			if (kind == "" || kind == "排水户" || kind == "企业") && matches(x.Name+" "+x.Code+" "+x.Industry, x.Lng, x.Lat) {
				items = append(items, gin.H{"id": x.ID, "plantId": x.PlantID, "type": "排水户", "name": x.Name, "location": x.Industry, "path": "/biz/network"})
			}
		}
	}
	total := len(items)
	if len(items) > 100 {
		items = items[:100]
	}
	note := "规则解析：类型+名称/道路/河流关键词；高风险≥70。"
	if near && !located {
		items = []gin.H{}
		total = 0
		note = "附近查询需填写中心经纬度，半径2公里。"
	}
	resp.OK(c, gin.H{"query": q, "items": items, "total": total, "note": note, "caliber": p5cCaliber})
}
func (h *H) p5cMetric(c *gin.Context) {
	items := []gin.H{}
	logs := []DpJob{}
	scope := p5cScope(c)
	if len(scope) > 0 {
		var defs []model.MetricDef
		var jobs []DpMetricJob
		h.DB.Order("category,code").Find(&defs)
		h.DB.Find(&jobs)
		byCode := map[string]DpMetricJob{}
		for _, j := range jobs {
			byCode[j.MetricCode] = j
		}
		h.DB.Where("plant_id IN ? AND kind = ? AND (msg LIKE ? OR name LIKE ?)", scope, "计算", "%重算%", "%重算%").Order("start_at DESC,id DESC").Limit(100).Find(&logs)
		lastByCode := map[string]any{}
		if rows, err := h.DB.Model(&model.MetricPoint{}).Select("code, MAX(ts)").Where("plant_id IN ?", scope).Group("code").Rows(); err == nil {
			defer rows.Close()
			for rows.Next() {
				var code string
				var tsVal any
				if rows.Scan(&code, &tsVal) == nil {
					if parsed := p5cParseTS(tsVal); parsed != nil {
						lastByCode[code] = parsed
					}
				}
			}
		}
		for _, d := range defs {
			j, ok := byCode[d.Code]
			var schedule any
			if ok {
				schedule = gin.H{"period": j.Mode, "cron": j.Cron, "version": j.Version, "published": j.Published}
			}
			records := []DpJob{}
			for _, r := range logs {
				if strings.Contains(r.Name+" "+r.Msg, d.Code) {
					records = append(records, r)
				}
			}
			items = append(items, gin.H{"code": d.Code, "name": d.Name, "schedule": schedule, "lastComputedAt": lastByCode[d.Code], "recomputeRecords": records, "caliber": p5cCaliber})
		}
	}
	resp.OK(c, gin.H{"items": items, "recomputeRecords": logs, "note": "最近计算为范围内 metric_points 最新落点；调度和版本读取 dp_metric_jobs；重算仅展示已有日志。", "caliber": p5cCaliber})
}
func (h *H) p5cAsset(c *gin.Context) {
	scope := p5cScope(c)
	out := gin.H{"lineage": []gin.H{}, "caliber": p5cCaliber}
	if len(scope) == 0 {
		resp.OK(c, out)
		return
	}
	var pipes []model.PipeSegment
	h.DB.Select("id, plant_id, up_id, down_id, lng1, lat1, lng2, lat2").Where("plant_id IN ?", scope).Find(&pipes)
	var coord, connected int
	var nodes []model.Manhole
	h.DB.Select("id, plant_id, lng, lat").Where("plant_id IN ?", scope).Find(&nodes)
	nodeMap := map[uint]model.Manhole{}
	for _, n := range nodes {
		nodeMap[n.ID] = n
	}
	for _, p := range pipes {
		up, hasUp := nodeMap[p.UpID]
		down, hasDown := nodeMap[p.DownID]
		if hasUp && hasDown && up.PlantID == p.PlantID && down.PlantID == p.PlantID && p.UpID != p.DownID {
			connected++
			if math.Abs(up.Lng-p.Lng1) < .0001 && math.Abs(up.Lat-p.Lat1) < .0001 && math.Abs(down.Lng-p.Lng2) < .0001 && math.Abs(down.Lat-p.Lat2) < .0001 && p.Lng1 != 0 && p.Lat1 != 0 {
				coord++
			}
		}
	}
	rate := func(a, b int) float64 {
		if b == 0 {
			return 0
		}
		return math.Round(float64(a)*1000/float64(b)) / 10
	}
	out["spatial"] = gin.H{"pipeCount": len(pipes), "nodeCount": len(nodes), "connectedRate": rate(connected, len(pipes)), "coordinateRate": rate(coord, len(pipes)), "isolatedCount": len(pipes) - connected, "coordinateBasis": "端点与同厂检查井坐标差小于0.0001度；现有数据无CRS元数据，此比例仅为代理检查。"}
	var devices []IotDevice
	h.DB.Select("iot_code, name, plant_id").Where("plant_id IN ?", scope).Order("id").Find(&devices)
	bindsByCode := map[string][]IotBind{}
	if len(devices) > 0 {
		codes := make([]string, 0, len(devices))
		for _, d := range devices {
			codes = append(codes, d.IotCode)
		}
		var binds []IotBind
		h.DB.Where("iot_code IN ?", codes).Find(&binds)
		for _, b := range binds {
			bindsByCode[b.IotCode] = append(bindsByCode[b.IotCode], b)
		}
	}
	defNames := map[string]string{}
	var allDefs []model.MetricDef
	h.DB.Select("code, name").Find(&allDefs)
	for _, df := range allDefs {
		defNames[df.Code] = df.Name
	}
	lineage := []gin.H{}
	for _, d := range devices {
		devBinds := bindsByCode[d.IotCode]
		if len(devBinds) == 0 {
			continue
		}
		props := map[string][]IotBind{}
		order := []string{}
		for _, b := range devBinds {
			if _, ok := props[b.PropCode]; !ok {
				order = append(order, b.PropCode)
			}
			props[b.PropCode] = append(props[b.PropCode], b)
		}
		for _, prop := range order {
			raw := []gin.H{}
			metrics := []gin.H{}
			for _, b := range props[prop] {
				if b.Target == "monitor" {
					var n int64
					h.DB.Model(&model.MonitorPoint{}).Where("id = ? AND plant_id = ?", b.TargetID, d.PlantID).Count(&n)
					if n == 0 {
						continue
					}
					var r model.MonitorReading
					h.DB.Where("point_id = ?", b.TargetID).Order("ts DESC").Limit(1).Find(&r)
					raw = append(raw, gin.H{"table": "monitor_readings", "targetId": b.TargetID, "code": b.TargetCode, "hasData": r.ID != 0, "latestAt": p5cStamp(r.ID, r.TS)})
				} else if b.Target == "device" {
					var n int64
					h.DB.Model(&model.Device{}).Where("id = ? AND plant_id = ?", b.TargetID, d.PlantID).Count(&n)
					if n == 0 {
						continue
					}
					var r model.DeviceReading
					h.DB.Where("device_id = ? AND code = ?", b.TargetID, b.TargetCode).Order("ts DESC").Limit(1).Find(&r)
					raw = append(raw, gin.H{"table": "device_readings", "targetId": b.TargetID, "code": b.TargetCode, "hasData": r.ID != 0, "latestAt": p5cStamp(r.ID, r.TS)})
				} else if b.Target == "metric" && b.TargetID == d.PlantID {
					var r model.MetricPoint
					h.DB.Where("plant_id = ? AND code = ?", d.PlantID, b.TargetCode).Order("ts DESC").Limit(1).Find(&r)
					defName, okDef := defNames[b.TargetCode]
					metrics = append(metrics, gin.H{"table": "metric_points", "code": b.TargetCode, "name": defName, "aggregator": b.Agg, "period": "小时", "hasData": r.ID != 0, "latestAt": p5cStamp(r.ID, r.TS), "kpiRegistered": okDef, "kpiPath": "/ai/ask", "queryAPI": "/api/metrics/query"})
				}
			}
			if len(raw)+len(metrics) > 0 {
				lineage = append(lineage, gin.H{"device": d.Name, "iotCode": d.IotCode, "property": prop, "plantId": d.PlantID, "origin": "iot_device → iot_bind", "raw": raw, "metrics": metrics, "detail": "同一设备属性按真实绑定并行进入原始读数与小时聚合；单侧绑定不推断另一侧。"})
			}
			if len(lineage) >= 100 {
				break
			}
		}
		if len(lineage) >= 100 {
			break
		}
	}
	out["lineage"] = lineage
	resp.OK(c, out)
}
func (h *H) p5cOps(c *gin.Context) {
	scope := p5cScope(c)
	rows := []P5CReport{}
	var plants []model.Plant
	if len(scope) > 0 {
		h.DB.Where("id IN ?", scope).Find(&plants)
		h.DB.Order("id").Find(&rows)
	}
	var success, failed, late int
	items := make([]gin.H, 0, len(rows)*len(plants))
	for _, r := range rows {
		for _, pl := range plants {
			for n := 0; n < 3; n++ {
				at := p5cAt(c).Add(-time.Duration(n) * 24 * time.Hour)
				hash := p5cHash(fmt.Sprintf("report/%d/%s", pl.ID, r.Name), at)
				status := "success"
				if hash%7 == 0 {
					status = "failed"
				}
				delay := hash%5 == 0
				if status == "success" {
					success++
				} else {
					failed++
				}
				if delay {
					late++
				}
				items = append(items, gin.H{"plantId": pl.ID, "plantName": pl.Name, "center": r.Center, "name": r.Name, "period": r.Period, "status": status, "delay": delay, "at": at, "persisted": false, "caliber": p5cCaliber})
			}
		}
	}
	resp.OK(c, gin.H{"items": items, "stats": gin.H{"success": success, "failed": failed, "late": late}, "centers": []string{"住建", "环保", "水利"}, "note": "监管回执按对象与小时确定性演示", "caliber": p5cCaliber})
}
func (h *H) p5cIntegration(c *gin.Context) {
	scope := p5cScope(c)
	types := []string{"气象", "水文", "环保", "12345 城管", "光纤", "无人机", "卫星", "声呐"}
	items := make([]gin.H, 0, len(types))
	if len(scope) > 0 {
		var plants []model.Plant
		h.DB.Where("id IN ?", scope).Order("id").Find(&plants)
		at := p5cAt(c)
		for _, pl := range plants {
			for _, n := range types {
				hash := p5cHash(fmt.Sprintf("source/%d/%s", pl.ID, n), at)
				delay := int(hash % 241)
				missing := hash%11 == 0
				status := "在线"
				if missing {
					status = "缺报"
				} else if delay > 180 {
					status = "延迟"
				}
				items = append(items, gin.H{"plantId": pl.ID, "plantName": pl.Name, "name": n, "delaySec": delay, "missing": missing, "status": status, "at": at, "caliber": p5cCaliber})
			}
		}
	}
	resp.OK(c, gin.H{"items": items, "caliber": p5cCaliber})
}
func (h *H) p5cVideo(c *gin.Context) {
	scope := p5cScope(c)
	items := make([]gin.H, 0)
	expected := 0
	if len(scope) > 0 {
		var n int64
		h.DB.Model(&IotDevice{}).Where("plant_id IN ?", scope).Where("target_type IN ?", []string{"camera", "waterlog", "outfall", "cso", "rural"}).Count(&n)
		expected = int(n)
		var devs []IotDevice
		h.DB.Where("plant_id IN ?", scope).Where("product_key IN (?)", h.DB.Model(&IotProduct{}).Select("`key`").Where("LOWER(protocol) = ?", "gb28181")).Order("plant_id,id").Find(&devs)
		for _, d := range devs {
			group := "厂区"
			switch d.TargetType {
			case "outfall", "cso":
				group = "排口"
			case "waterlog":
				group = "易涝"
			case "rural":
				group = "农污"
			default:
				if strings.Contains(d.Name, "排口") {
					group = "排口"
				} else if strings.Contains(d.Name, "易涝") || strings.Contains(d.Name, "积水") || strings.Contains(d.Name, "检查井") {
					group = "易涝"
				} else if strings.Contains(d.Name, "农污") || strings.Contains(d.Name, "村") {
					group = "农污"
				}
			}
			items = append(items, gin.H{"plantId": d.PlantID, "code": d.IotCode, "name": d.Name, "group": group, "online": d.Online, "simulation": "只读模拟画面"})
		}
	}
	on := 0
	for _, x := range items {
		if x["online"] == true {
			on++
		}
	}
	resp.OK(c, gin.H{"items": items, "online": on, "expected": expected, "registeredGBChannels": len(items), "expectedBasis": "候选应接数按当前范围摄像点类设备计；目录仅展示产品协议明确为 GB/T 28181 的已登记通道", "standard": "GB/T 28181", "playback": "只读模拟画面，不连接视频流", "caliber": p5cCaliber})
}

func p5cParseTS(v any) any {
	switch t := v.(type) {
	case time.Time:
		if t.IsZero() {
			return nil
		}
		return t
	case []byte:
		return p5cParseTS(string(t))
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed
			}
		}
	}
	return nil
}
func p5cStamp(id uint, at time.Time) any {
	if id == 0 {
		return nil
	}
	return at
}
func p5cHash(key string, at time.Time) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key + at.UTC().Truncate(time.Hour).Format(time.RFC3339)))
	return h.Sum32()
}

func p5cAt(c *gin.Context) time.Time {
	if at, e := time.Parse(time.RFC3339, c.Query("at")); e == nil {
		return at.UTC().Truncate(time.Hour)
	}
	return time.Now().UTC().Truncate(time.Hour)
}
