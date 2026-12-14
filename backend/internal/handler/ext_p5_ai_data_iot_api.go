package handler

import (
	"fmt"
	"hash/fnv"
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
		if err := h.p5Install(); err != nil {
			return
		}
		ai := a.Group("/p5/ai")
		ai.GET("/models", h.p5Models)
		ai.GET("/cases", h.p5Cases)
		ai.GET("/vision", h.p5Vision)
		ai.GET("/spatial-search", h.p5Spatial)
		data := a.Group("/p5/data")
		data.GET("/metric", h.p5Metric)
		data.GET("/asset", h.p5Asset)
		data.GET("/ops", h.p5Ops)
		data.GET("/integration", h.p5Integration)
		iot := a.Group("/p5/iot")
		iot.GET("/video", h.p5Video)
	})
}
func p5Scope(c *gin.Context) []uint { return mw.Get(c).PlantIDs }
func (h *H) p5Models(c *gin.Context) {
	rows := []P5Model{}
	if len(p5Scope(c)) > 0 {
		h.DB.Order("id").Find(&rows)
	}
	resp.OK(c, gin.H{"items": rows, "persisted": false, "dispatchDraft": "智能派单仅生成草稿，人工复核后到 /biz/work/alarms 办理", "configPath": "/biz/config", "caliber": p5Caliber})
}
func (h *H) p5Cases(c *gin.Context) {
	rows := []P5Case{}
	var signed int64
	if len(p5Scope(c)) > 0 {
		h.DB.Order("id desc").Find(&rows)
		h.DB.Model(&AIAgentReport{}).Where("plant_id IN ? AND verdict IN ?", p5Scope(c), []string{"agree", "revise"}).Count(&signed)
	}
	cites := 0
	for _, r := range rows {
		cites += r.CiteCount
	}
	resp.OK(c, gin.H{"items": rows, "signedReports": signed, "citations": cites, "caliber": p5Caliber})
}
func (h *H) p5Vision(c *gin.Context) {
	rows := []P5Vision{}
	if len(p5Scope(c)) > 0 {
		h.DB.Order("id").Find(&rows)
	}
	resp.OK(c, gin.H{"items": rows, "reviewPath": "/biz/work/alarms", "persisted": false, "caliber": p5Caliber})
}
func (h *H) p5Spatial(c *gin.Context) {
	scope := p5Scope(c)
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
		pipeQ := h.DB.Where("plant_id IN ?", scope)
		if strings.Contains(q, "高风险") || strings.Contains(q, "风险") {
			pipeQ = pipeQ.Where("risk >= ?", 70)
		}
		pipeQ.Order("id").Find(&pipes)
		for _, p := range pipes {
			if (kind == "" || kind == "管段" || kind == "管网") && matches(p.Code+" "+p.Road+" "+p.Kind, p.Lng1, p.Lat1) {
				items = append(items, gin.H{"id": p.ID, "plantId": p.PlantID, "type": "管段", "name": p.Code, "location": p.Road, "path": "/biz/network"})
			}
		}
		var outs []model.Outfall
		h.DB.Where("plant_id IN ?", scope).Order("id").Find(&outs)
		for _, o := range outs {
			if (kind == "" || kind == "排口") && matches(o.Code+" "+o.River+" "+o.Kind, o.Lng, o.Lat) {
				items = append(items, gin.H{"id": o.ID, "plantId": o.PlantID, "type": "排口", "name": o.Code, "location": o.River, "path": "/biz/network"})
			}
		}
		var hs []model.Household
		h.DB.Where("plant_id IN ?", scope).Order("id").Find(&hs)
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
	resp.OK(c, gin.H{"query": q, "items": items, "total": total, "note": note, "caliber": p5Caliber})
}
func (h *H) p5Metric(c *gin.Context) {
	items := []gin.H{}
	logs := []DpJob{}
	if len(p5Scope(c)) > 0 {
		var defs []model.MetricDef
		var jobs []DpMetricJob
		h.DB.Order("category,code").Find(&defs)
		h.DB.Find(&jobs)
		byCode := map[string]DpMetricJob{}
		for _, j := range jobs {
			byCode[j.MetricCode] = j
		}
		h.DB.Where("plant_id IN ? AND kind = ? AND (msg LIKE ? OR name LIKE ?)", p5Scope(c), "计算", "%重算%", "%重算%").Order("start_at DESC,id DESC").Limit(100).Find(&logs)
		for _, d := range defs {
			j, ok := byCode[d.Code]
			var last model.MetricPoint
			h.DB.Where("plant_id IN ? AND code = ?", p5Scope(c), d.Code).Order("ts DESC").Limit(1).Find(&last)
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
			items = append(items, gin.H{"code": d.Code, "name": d.Name, "schedule": schedule, "lastComputedAt": p5Stamp(last.ID, last.TS), "recomputeRecords": records, "caliber": p5Caliber})
		}
	}
	resp.OK(c, gin.H{"items": items, "recomputeRecords": logs, "note": "最近计算为范围内 metric_points 最新落点；调度和版本读取 dp_metric_jobs；重算仅展示已有日志。", "caliber": p5Caliber})
}
func (h *H) p5Asset(c *gin.Context) {
	scope := p5Scope(c)
	out := gin.H{"lineage": []gin.H{}, "caliber": p5Caliber}
	if len(scope) == 0 {
		resp.OK(c, out)
		return
	}
	var pipes []model.PipeSegment
	h.DB.Where("plant_id IN ?", scope).Find(&pipes)
	var coord, connected int
	var nodes []model.Manhole
	h.DB.Where("plant_id IN ?", scope).Find(&nodes)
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
		return float64(a) * 100 / float64(b)
	}
	out["spatial"] = gin.H{"pipeCount": len(pipes), "nodeCount": len(nodes), "connectedRate": rate(connected, len(pipes)), "coordinateRate": rate(coord, len(pipes)), "isolatedCount": len(pipes) - connected, "coordinateBasis": "端点与同厂检查井坐标差小于0.0001度；现有数据无CRS元数据，此比例仅为代理检查。"}
	var devices []IotDevice
	h.DB.Where("plant_id IN ?", scope).Find(&devices)
	var binds []IotBind
	if len(devices) > 0 {
		codes := make([]string, 0, len(devices))
		for _, d := range devices {
			codes = append(codes, d.IotCode)
		}
		h.DB.Where("iot_code IN ?", codes).Find(&binds)
	}
	lineage := []gin.H{}
	for _, d := range devices {
		props := map[string][]IotBind{}
		order := []string{}
		for _, b := range binds {
			if b.IotCode != d.IotCode {
				continue
			}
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
					raw = append(raw, gin.H{"table": "monitor_readings", "targetId": b.TargetID, "code": b.TargetCode, "hasData": r.ID != 0, "latestAt": p5Stamp(r.ID, r.TS)})
				} else if b.Target == "device" {
					var n int64
					h.DB.Model(&model.Device{}).Where("id = ? AND plant_id = ?", b.TargetID, d.PlantID).Count(&n)
					if n == 0 {
						continue
					}
					var r model.DeviceReading
					h.DB.Where("device_id = ? AND code = ?", b.TargetID, b.TargetCode).Order("ts DESC").Limit(1).Find(&r)
					raw = append(raw, gin.H{"table": "device_readings", "targetId": b.TargetID, "code": b.TargetCode, "hasData": r.ID != 0, "latestAt": p5Stamp(r.ID, r.TS)})
				} else if b.Target == "metric" && b.TargetID == d.PlantID {
					var r model.MetricPoint
					h.DB.Where("plant_id = ? AND code = ?", d.PlantID, b.TargetCode).Order("ts DESC").Limit(1).Find(&r)
					var def model.MetricDef
					h.DB.Where("code = ?", b.TargetCode).Limit(1).Find(&def)
					metrics = append(metrics, gin.H{"table": "metric_points", "code": b.TargetCode, "name": def.Name, "aggregator": b.Agg, "period": "小时", "hasData": r.ID != 0, "latestAt": p5Stamp(r.ID, r.TS), "kpiRegistered": def.Code != "", "kpiPath": "/ai/ask", "queryAPI": "/api/metrics/query"})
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
func (h *H) p5Ops(c *gin.Context) {
	scope := p5Scope(c)
	rows := []P5Report{}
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
				at := p5At(c).Add(-time.Duration(n) * 24 * time.Hour)
				hash := p5Hash(fmt.Sprintf("report/%d/%s", pl.ID, r.Name), at)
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
				items = append(items, gin.H{"plantId": pl.ID, "plantName": pl.Name, "center": r.Center, "name": r.Name, "period": r.Period, "status": status, "delay": delay, "at": at, "persisted": false, "caliber": p5Caliber})
			}
		}
	}
	resp.OK(c, gin.H{"items": items, "stats": gin.H{"success": success, "failed": failed, "late": late}, "centers": []string{"住建", "环保", "水利"}, "caliber": p5Caliber})
}
func (h *H) p5Integration(c *gin.Context) {
	scope := p5Scope(c)
	types := []string{"气象", "水文", "环保", "12345 城管", "光纤", "无人机", "卫星", "声呐"}
	items := make([]gin.H, 0, len(types))
	if len(scope) > 0 {
		var plants []model.Plant
		h.DB.Where("id IN ?", scope).Order("id").Find(&plants)
		at := p5At(c)
		for _, pl := range plants {
			for _, n := range types {
				hash := p5Hash(fmt.Sprintf("source/%d/%s", pl.ID, n), at)
				delay := int(hash % 241)
				missing := hash%11 == 0
				status := "在线"
				if missing {
					status = "缺报"
				} else if delay > 180 {
					status = "延迟"
				}
				items = append(items, gin.H{"plantId": pl.ID, "plantName": pl.Name, "name": n, "delaySec": delay, "missing": missing, "status": status, "at": at, "caliber": p5Caliber})
			}
		}
	}
	resp.OK(c, gin.H{"items": items, "caliber": p5Caliber})
}
func (h *H) p5Video(c *gin.Context) {
	scope := p5Scope(c)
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
	resp.OK(c, gin.H{"items": items, "online": on, "expected": expected, "registeredGBChannels": len(items), "expectedBasis": "候选应接数按当前范围摄像点类设备计；目录仅展示产品协议明确为 GB/T 28181 的已登记通道", "standard": "GB/T 28181", "playback": "只读模拟画面，不连接视频流", "caliber": p5Caliber})
}

func p5Stamp(id uint, at time.Time) any {
	if id == 0 {
		return nil
	}
	return at
}
func p5Hash(key string, at time.Time) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key + at.UTC().Truncate(time.Hour).Format(time.RFC3339)))
	return h.Sum32()
}

func p5At(c *gin.Context) time.Time {
	if at, e := time.Parse(time.RFC3339, c.Query("at")); e == nil {
		return at.UTC().Truncate(time.Hour)
	}
	return time.Now().UTC().Truncate(time.Hour)
}
