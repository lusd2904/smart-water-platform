package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/crossdomain/overview", h.crossDomainOverview)
	})
}

const crossDomainCacheTTL = 15 * time.Second

// crossDomainHTTPError 供抽取出的内部只读数据方法携带精确 HTTP 状态码与中文错误信息，
// 保证原 HTTP 路由的状态码与响应消息不变。
type crossDomainHTTPError struct {
	status int
	msg    string
}

func (e *crossDomainHTTPError) Error() string { return e.msg }

func crossDomainRespondErr(c *gin.Context, err error) {
	var httpErr *crossDomainHTTPError
	if errors.As(err, &httpErr) {
		resp.Fail(c, httpErr.status, httpErr.msg)
		return
	}
	resp.Fail(c, http.StatusInternalServerError, "查询失败")
}

// crossDomainToMap 将内部数据载荷转换为与 JSON 解码等价的 map[string]any。
func crossDomainToMap(v any) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func crossDomainCacheKey(plantIDs []uint) string {
	ids := append([]uint(nil), plantIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return "dash:crossdomain:" + strings.Join(parts, ",")
}

func (h *H) crossDomainOverview(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, crossDomainAggregate(map[string]map[string]any{}, time.Now()))
		return
	}
	cacheKey := crossDomainCacheKey(sc.PlantIDs)
	var cached map[string]any
	if ok, err := h.cacheStore().GetJSON(c.Request.Context(), cacheKey, &cached); err == nil && ok {
		resp.OK(c, cached)
		return
	}
	reads := []struct {
		name string
		fn   func() (map[string]any, error)
	}{
		{"supplyRawWater", func() (map[string]any, error) { return h.supT25RawWaterData(sc) }},
		{"supplyNetwork", func() (map[string]any, error) { return h.supT25NetworkData(sc, "", "", "", "") }},
		{"supplyLeak", func() (map[string]any, error) { return h.supT25LeakCjj92Data(sc) }},
		{"supplyTanks", func() (map[string]any, error) { return h.supT25SecondaryTanksData(sc) }},
		{"supplyOrders", func() (map[string]any, error) { return h.supDispatchOrdersData(sc, "", 1, 6) }},
		{"drainageTopology", func() (map[string]any, error) { return h.drDispatchTopologyData(sc, "") }},
		{"drainageOverview", func() (map[string]any, error) { return h.drDispatchOverviewData(sc) }},
		{"drainageBalance", func() (map[string]any, error) { return h.drDispatchBalanceData(sc) }},
		{"drainageOrders", func() (map[string]any, error) { return h.drDispatchOrdersData(sc, "", 1, 20) }},
	}
	data := make(map[string]map[string]any, len(reads))
	for _, read := range reads {
		value, err := read.fn()
		if err != nil {
			resp.Fail(c, http.StatusBadGateway, "跨域态势数据暂不可用")
			return
		}
		data[read.name] = value
		if read.name == "supplyOrders" {
			crossDomainFilterPlantOrders(value, sc.PlantIDs)
		}
	}
	now := time.Now()
	data["realtimeFlows"] = crossDomainLoadRealtimeFlows(h.DB, sc.PlantIDs, now)
	levels := make(map[string]any)
	for id, point := range h.dispLevelPoints(sc.PlantIDs) {
		levels[fmt.Sprint(id)] = gin.H{"online": point.Online, "source": "monitor_points", "dataTs": nil}
	}
	data["drainageLevels"] = levels
	out := crossDomainAggregate(data, now)
	_ = h.cacheStore().SetJSON(c.Request.Context(), cacheKey, out, crossDomainCacheTTL)
	resp.OK(c, out)
}

// crossDomainLoadRealtimeFlows supplements the dashboard handlers with the
// latest plant-level measurements. Every query is scoped by PlantIDs and every
// optional table is treated as absent data, so a test or deployment without a
// T34-A table keeps the existing zero-value contract.
func crossDomainLoadRealtimeFlows(db *gorm.DB, plantIDs []uint, now time.Time) map[string]any {
	out := map[string]any{}
	if db == nil || len(plantIDs) == 0 {
		return out
	}
	type shadowRow struct {
		PlantID    uint      `gorm:"column:plant_id"`
		TargetType string    `gorm:"column:target_type"`
		TargetID   uint      `gorm:"column:target_id"`
		IotCode    string    `gorm:"column:iot_code"`
		Reported   string    `gorm:"column:reported"`
		UpdatedAt  time.Time `gorm:"column:updated_at"`
	}
	var shadows []shadowRow
	if db.Migrator().HasTable("iot_shadow") && db.Migrator().HasTable("iot_device") {
		_ = db.Raw(`SELECT d.plant_id, d.target_type, d.target_id, s.iot_code, s.reported, s.updated_at
			FROM iot_shadow s JOIN iot_device d ON d.iot_code = s.iot_code
			WHERE d.plant_id IN ? AND s.updated_at >= ?`, plantIDs, now.Add(-24*time.Hour)).Scan(&shadows).Error
	}
	seenTargets := map[string]bool{}
	var shadowSupply float64
	for _, row := range shadows {
		if row.TargetType != "sup_plant" {
			continue
		}
		flow, ok := crossDomainShadowFlow(row.Reported)
		if !ok || flow < 0 {
			continue
		}
		key := fmt.Sprintf("%d:%d", row.PlantID, row.TargetID)
		if row.TargetID == 0 {
			key = fmt.Sprintf("%d:%s", row.PlantID, row.IotCode)
		}
		if seenTargets[key] {
			continue
		}
		seenTargets[key] = true
		shadowSupply += flow
	}
	if shadowSupply > 0 {
		out["supplyM3h"] = shadowSupply
		out["supplySource"] = "iot_shadow"
	}
	if _, ok := out["supplyM3h"]; !ok && db.Migrator().HasTable("sup_daily_meters") {
		if flow, ok := crossDomainLatestDailySupply(db, plantIDs); ok {
			out["supplyM3h"] = flow
			out["supplySource"] = "sup_daily_meters"
		}
	}
	if db.Migrator().HasTable("metric_points") {
		type inflowRow struct {
			PlantID uint      `gorm:"column:plant_id"`
			Value   float64   `gorm:"column:value"`
			TS      time.Time `gorm:"column:ts"`
		}
		var rows []inflowRow
		if err := db.Table("metric_points").Select("plant_id, value, ts").Where("plant_id IN ? AND code = ? AND ts >= ? AND ts <= ?", plantIDs, "inflow", now.Add(-24*time.Hour), now).Order("ts DESC").Find(&rows).Error; err == nil {
			byPlant := map[uint]struct {
				total float64
				count int
			}{}
			latest := time.Time{}
			for _, row := range rows {
				point := byPlant[row.PlantID]
				point.total += row.Value
				point.count++
				byPlant[row.PlantID] = point
				if row.TS.After(latest) {
					latest = row.TS
				}
			}
			if len(rows) > 0 {
				var total float64
				for _, point := range byPlant {
					total += point.total / float64(point.count)
				}
				out["drainM3h"] = total
				out["drainSource"] = "metric_points:inflow"
				out["drainDataTs"] = latest
			}
		}
	}
	return out
}

func crossDomainShadowFlow(raw string) (float64, bool) {
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return 0, false
	}
	keys := []string{"out_flow", "flow_m3h", "flowM3h", "output_m3h", "outputM3h", "supply_m3h", "supplyM3h", "flow", "output", "supply"}
	var find func(map[string]any) (float64, bool)
	find = func(values map[string]any) (float64, bool) {
		for _, key := range keys {
			for actual, rawValue := range values {
				if strings.EqualFold(actual, key) {
					if n, ok := crossDomainFlowNumber(rawValue); ok {
						return n, true
					}
					if nested, ok := rawValue.(map[string]any); ok {
						if n, ok := crossDomainFlowNumber(nested["value"]); ok {
							return n, true
						}
						if n, ok := find(nested); ok {
							return n, true
						}
					}
				}
			}
		}
		return 0, false
	}
	return find(payload)
}

func crossDomainLatestDailySupply(db *gorm.DB, plantIDs []uint) (float64, bool) {
	columns, err := db.Migrator().ColumnTypes("sup_daily_meters")
	if err != nil {
		return 0, false
	}
	available := map[string]string{}
	for _, column := range columns {
		available[strings.ToLower(column.Name())] = column.Name()
	}
	plantColumn := available["plant_id"]
	valueColumn := ""
	for _, candidate := range []string{"supply_wan_m3", "supplywanm3", "supply_m3", "supply"} {
		if name := available[candidate]; name != "" {
			valueColumn = name
			break
		}
	}
	if plantColumn == "" || valueColumn == "" {
		return 0, false
	}
	orderColumn := ""
	for _, candidate := range []string{"meter_date", "date", "day", "stat_date", "created_at", "id"} {
		if name := available[candidate]; name != "" {
			orderColumn = name
			break
		}
	}
	selectSQL := fmt.Sprintf("%s AS plant_id, %s AS supply_wan_m3", plantColumn, valueColumn)
	query := db.Table("sup_daily_meters").Select(selectSQL).Where(fmt.Sprintf("%s IN ?", plantColumn), plantIDs)
	if orderColumn != "" {
		query = query.Order(orderColumn + " DESC")
	}
	var rows []struct {
		PlantID     uint    `gorm:"column:plant_id"`
		SupplyWanM3 float64 `gorm:"column:supply_wan_m3"`
	}
	if query.Find(&rows).Error != nil {
		return 0, false
	}
	seen := map[uint]bool{}
	var total float64
	for _, row := range rows {
		if seen[row.PlantID] || row.SupplyWanM3 < 0 {
			continue
		}
		seen[row.PlantID] = true
		total += row.SupplyWanM3 * 10000 / 24
	}
	return total, total > 0
}

func crossDomainObject(value any) map[string]any {
	switch out := value.(type) {
	case map[string]any:
		return out
	case gin.H:
		return map[string]any(out)
	}
	return map[string]any{}
}

func crossDomainFilterPlantOrders(data map[string]any, plantIDs []uint) {
	allowed := make(map[uint]bool, len(plantIDs))
	for _, id := range plantIDs {
		allowed[id] = true
	}
	filtered := []any{}
	for _, row := range crossDomainList(data["list"]) {
		order := crossDomainObject(row)
		if allowed[uint(crossDomainNumber(order["plantId"]))] {
			filtered = append(filtered, order)
		}
	}
	data["list"] = filtered
}

func crossDomainList(value any) []any {
	if out, ok := value.([]any); ok {
		return out
	}
	if out, ok := value.([]gin.H); ok {
		items := make([]any, len(out))
		for i := range out {
			items[i] = out[i]
		}
		return items
	}
	return []any{}
}

func crossDomainNumber(value any) float64 {
	switch number := value.(type) {
	case float64:
		return number
	case float32:
		return float64(number)
	case int:
		return float64(number)
	case int64:
		return float64(number)
	case uint:
		return float64(number)
	default:
		return 0
	}
}

func crossDomainString(value any) string {
	text, _ := value.(string)
	return text
}

func crossDomainBool(value any) bool {
	flag, _ := value.(bool)
	return flag
}

func crossDomainAppendNode(nodes *[]gin.H, domain, kind, id string, raw map[string]any, source string) {
	nodeID := domain + "-" + id
	if domain == "supply" {
		nodeID = domain + "-" + kind + "-" + id
	}
	node := gin.H{
		"id": nodeID, "sourceId": raw["id"], "domain": domain, "type": kind,
		"name": raw["name"], "lng": raw["lng"], "lat": raw["lat"],
		"status": raw["status"], "online": raw["online"], "metrics": gin.H{}, "dataSource": source, "dataTs": raw["dataTs"],
	}
	if metrics, ok := raw["metrics"]; ok {
		node["metrics"] = metrics
	}
	if raw["dataTs"] != nil {
		node["dataTs"] = raw["dataTs"]
	}
	if raw["coordinateSource"] != nil {
		node["coordinateSource"] = raw["coordinateSource"]
	}
	for _, key := range []string{"plantId", "zoneId", "manholeId", "coordOk", "subtype", "code"} {
		if raw[key] != nil {
			node[key] = raw[key]
		}
	}
	*nodes = append(*nodes, node)
}

func crossDomainCoordinate(value any) (float64, float64) {
	switch path := value.(type) {
	case []any:
		if len(path) >= 2 {
			return crossDomainNumber(path[0]), crossDomainNumber(path[1])
		}
	case []float64:
		if len(path) >= 2 {
			return path[0], path[1]
		}
	}
	return 0, 0
}

func crossDomainAggregate(data map[string]map[string]any, now time.Time) gin.H {
	supplyRaw := data["supplyRawWater"]
	supplyNetwork := data["supplyNetwork"]
	supplyLeak := data["supplyLeak"]
	supplyTanks := data["supplyTanks"]
	drainOverview := data["drainageOverview"]
	drainTopology := data["drainageTopology"]
	drainBalance := data["drainageBalance"]

	nodes := []gin.H{}
	for _, sourceValue := range crossDomainList(supplyRaw["sources"]) {
		source := crossDomainObject(sourceValue)
		issues := crossDomainList(source["issues"])
		status := "normal"
		if len(issues) > 0 {
			status = "warning"
		}
		crossDomainAppendNode(&nodes, "supply", "source", fmt.Sprint(source["id"]), map[string]any{
			"id": source["id"], "name": source["name"], "lng": source["lng"], "lat": source["lat"],
			"status": status, "online": nil, "metrics": gin.H{"intakeM3h": source["intakeM3h"], "levelM": source["level"], "waterClass": source["waterClass"], "turbidityNTU": source["turb"]},
			"coordinateSource": "sup_sources",
		}, "demo")
	}
	for _, plantValue := range crossDomainList(supplyRaw["plants"]) {
		plant := crossDomainObject(plantValue)
		capacity := crossDomainNumber(plant["capacity"]) * 10000 / 24
		load := 0.0
		if capacity > 0 {
			load = crossDomainNumber(plant["output"]) / capacity * 100
		}
		crossDomainAppendNode(&nodes, "supply", "water_plant", fmt.Sprint(plant["id"]), map[string]any{
			"id": plant["id"], "name": plant["name"], "lng": plant["lng"], "lat": plant["lat"], "status": "unknown", "online": nil,
			"metrics": gin.H{"outputM3h": plant["output"], "capacityM3h": capacity, "loadPct": load}, "coordinateSource": "sup_plants",
		}, "demo")
	}
	for _, tankValue := range crossDomainList(supplyTanks["tanks"]) {
		tank := crossDomainObject(tankValue)
		status := crossDomainString(tank["status"])
		online := any(nil)
		if status == "running" || status == "standby" || status == "fault" {
			online = true
		} else if status == "offline" {
			online = false
		}
		crossDomainAppendNode(&nodes, "supply", "pumphouse", fmt.Sprint(tank["id"]), map[string]any{
			"id": tank["id"], "name": tank["name"], "lng": tank["lng"], "lat": tank["lat"], "status": status, "online": online,
			"metrics":          gin.H{"tankPct": tank["tankPct"], "chlorineMgL": tank["cl"], "turbidityNTU": tank["turb"], "outputPressureMPa": tank["outP"], "pumpsRunning": tank["pumpsRunning"]},
			"coordinateSource": "sup_pumphouses",
		}, "demo")
	}
	for _, dmaValue := range crossDomainList(supplyLeak["dmas"]) {
		dma := crossDomainObject(dmaValue)
		status := "unknown"
		if crossDomainBool(dma["mnfOver"]) {
			status = "warning"
		}
		crossDomainAppendNode(&nodes, "supply", "user_zone", fmt.Sprint(dma["id"]), map[string]any{
			"id": dma["id"], "name": dma["name"], "lng": dma["lng"], "lat": dma["lat"],
			"status": status, "online": nil, "metrics": gin.H{"supplyM3d": dma["supply"], "lossRatePct": dma["nrw"], "nightFlowM3h": dma["mnf"], "users": dma["users"]},
			"coordinateSource": "sup_dmas",
		}, "demo")
	}
	for _, pumpValue := range crossDomainList(supplyRaw["rawPumps"]) {
		pump := crossDomainObject(pumpValue)
		crossDomainAppendNode(&nodes, "supply", "raw_pump", fmt.Sprint(pump["id"]), map[string]any{
			"id": pump["id"], "name": pump["name"], "lng": pump["lng"], "lat": pump["lat"],
			"status": pump["status"], "online": nil, "metrics": gin.H{"flowM3h": pump["flowM3h"], "pressureMPa": pump["outPressMPa"]},
			"coordinateSource": "sup_raw_pumps",
		}, "demo")
	}
	for _, nodeValue := range crossDomainList(drainTopology["nodes"]) {
		raw := crossDomainObject(nodeValue)
		id := crossDomainString(raw["id"])
		typ := crossDomainString(raw["type"])
		status := crossDomainString(raw["status"])
		metrics := gin.H{}
		source := "demo"
		online := any(nil)
		if typ == "plant" {
			for _, plantValue := range crossDomainList(drainOverview["plants"]) {
				plant := crossDomainObject(plantValue)
				if fmt.Sprint(plant["id"]) == fmt.Sprint(raw["plantId"]) {
					metrics = gin.H{"inflowM3h": plant["inflow"], "loadPct": plant["load"], "capacityM3h": plant["capH"]}
					if crossDomainBool(plant["hasData"]) {
						source = "real"
						raw["dataTs"] = plant["dataTs"]
					}
					if plant["status"] != nil {
						status = crossDomainString(plant["status"])
					}
					break
				}
			}
		} else {
			metrics = gin.H{"levelM": raw["level"], "capacityM3h": raw["capacity"], "river": raw["river"]}
			levelMeta := crossDomainObject(data["drainageLevels"][fmt.Sprint(raw["rawId"])])
			if typ == "pump" || typ == "storage" {
				online = levelMeta["online"]
			}
			if (typ == "pump" || typ == "storage") && crossDomainBool(online) {
				source = "real"
				metrics["levelSource"] = "monitor_points"
			} else if typ == "pump" || typ == "storage" {
				metrics["levelSource"] = "station_ledger"
			}
		}
		crossDomainAppendNode(&nodes, "drainage", typ, id, map[string]any{
			"id": id, "name": raw["name"], "lng": raw["lng"], "lat": raw["lat"],
			"status": status, "online": online, "metrics": metrics, "dataTs": raw["dataTs"], "plantId": raw["plantId"], "coordOk": raw["coordOk"],
			"coordinateSource": "drainage_topology",
		}, source)
	}

	lines := []gin.H{}
	edges := []gin.H{}
	for _, pipeValue := range crossDomainList(supplyRaw["rawPipes"]) {
		pipe := crossDomainObject(pipeValue)
		path := crossDomainList(pipe["path"])
		coordinates := [][]float64{}
		for _, point := range path {
			lng, lat := crossDomainCoordinate(point)
			if lng != 0 && lat != 0 {
				coordinates = append(coordinates, []float64{lng, lat})
			}
		}
		if len(coordinates) > 1 {
			lines = append(lines, gin.H{"id": "supply-raw-" + fmt.Sprint(pipe["id"]), "domain": "supply", "kind": "raw", "verified": false, "coordinates": coordinates})
		}
		sourceID, pumpID, plantID := crossDomainNumber(pipe["sourceId"]), crossDomainNumber(pipe["rawPumpId"]), crossDomainNumber(pipe["supPlantId"])
		if pumpID > 0 {
			if sourceID > 0 {
				edges = append(edges, gin.H{"from": fmt.Sprintf("supply-source-%.0f", sourceID), "to": fmt.Sprintf("supply-raw_pump-%.0f", pumpID), "domain": "supply", "kind": "raw", "verified": false, "source": "sup_raw_pipes"})
			}
			if plantID > 0 {
				edges = append(edges, gin.H{"from": fmt.Sprintf("supply-raw_pump-%.0f", pumpID), "to": fmt.Sprintf("supply-water_plant-%.0f", plantID), "domain": "supply", "kind": "raw", "verified": false, "source": "sup_raw_pipes"})
			}
		} else if sourceID > 0 && plantID > 0 {
			edges = append(edges, gin.H{"from": fmt.Sprintf("supply-source-%.0f", sourceID), "to": fmt.Sprintf("supply-water_plant-%.0f", plantID), "domain": "supply", "kind": "raw", "verified": false, "source": "sup_raw_pipes"})
		}
	}
	for _, pipeValue := range crossDomainList(supplyNetwork["pipes"]) {
		pipe := crossDomainObject(pipeValue)
		coordinates := [][]float64{}
		for _, point := range crossDomainList(pipe["path"]) {
			lng, lat := crossDomainCoordinate(point)
			if lng != 0 && lat != 0 {
				coordinates = append(coordinates, []float64{lng, lat})
			}
		}
		if len(coordinates) > 1 {
			lines = append(lines, gin.H{"id": "supply-network-" + fmt.Sprint(pipe["id"]), "domain": "supply", "kind": "network", "verified": false, "coordinates": coordinates})
		}
		plantID, dmaID := crossDomainNumber(pipe["supPlantId"]), crossDomainNumber(pipe["dmaId"])
		if plantID > 0 && dmaID > 0 {
			edges = append(edges, gin.H{"from": fmt.Sprintf("supply-water_plant-%.0f", plantID), "to": fmt.Sprintf("supply-user_zone-%.0f", dmaID), "domain": "supply", "kind": "network", "verified": false, "source": "sup_pipes ledger"})
		}
	}
	byID := map[string]map[string]any{}
	for _, node := range nodes {
		byID[crossDomainString(node["id"])] = map[string]any{"lng": node["lng"], "lat": node["lat"]}
	}
	for _, nodeValue := range crossDomainList(drainTopology["nodes"]) {
		base := crossDomainObject(nodeValue)
		byID["drainage-"+crossDomainString(base["id"])] = map[string]any{"lng": base["lng"], "lat": base["lat"]}
	}
	for _, edgeValue := range crossDomainList(drainTopology["edges"]) {
		edge := crossDomainObject(edgeValue)
		fromID, toID := "drainage-"+crossDomainString(edge["from"]), "drainage-"+crossDomainString(edge["to"])
		from, fromOK := byID[fromID]
		to, toOK := byID[toID]
		if !fromOK || !toOK {
			continue
		}
		fromLng, fromLat := crossDomainNumber(from["lng"]), crossDomainNumber(from["lat"])
		toLng, toLat := crossDomainNumber(to["lng"]), crossDomainNumber(to["lat"])
		if fromLng == 0 || fromLat == 0 || toLng == 0 || toLat == 0 {
			continue
		}
		lines = append(lines, gin.H{"id": fromID + "-" + toID, "domain": "drainage", "kind": edge["kind"], "verified": crossDomainBool(edge["verified"]), "coordinates": [][]float64{{fromLng, fromLat}, {toLng, toLat}}})
		edges = append(edges, gin.H{"from": fromID, "to": toID, "domain": "drainage", "kind": edge["kind"], "verified": crossDomainBool(edge["verified"]), "source": edge["source"]})
	}

	alerts := []gin.H{}
	for _, sourceValue := range crossDomainList(supplyRaw["sources"]) {
		source := crossDomainObject(sourceValue)
		for _, issue := range crossDomainList(source["issues"]) {
			alerts = append(alerts, gin.H{"domain": "supply", "level": "warning", "kind": "水源", "object": source["name"], "text": issue, "source": "demo", "path": "/supply/source"})
		}
	}
	for _, dmaValue := range crossDomainList(supplyLeak["dmas"]) {
		dma := crossDomainObject(dmaValue)
		if crossDomainBool(dma["mnfOver"]) {
			alerts = append(alerts, gin.H{"domain": "supply", "level": "warning", "kind": "漏损关注", "object": dma["name"], "text": fmt.Sprintf("夜间最小流量占比 %.1f%%，关注线 %.1f%%", crossDomainNumber(dma["mnfRatio"]), crossDomainNumber(dma["mnfLimit"])), "source": "demo", "path": "/supply/leak"})
		}
	}
	for _, tankValue := range crossDomainList(supplyTanks["tanks"]) {
		tank := crossDomainObject(tankValue)
		if !crossDomainBool(tank["qualityOk"]) || crossDomainString(tank["status"]) == "offline" || crossDomainString(tank["status"]) == "fault" {
			alerts = append(alerts, gin.H{"domain": "supply", "level": "warning", "kind": "二供泵房", "object": tank["name"], "text": "泵房状态或水质需要关注", "source": "demo", "path": "/supply/secondary"})
		}
	}
	for _, plantValue := range crossDomainList(drainOverview["plants"]) {
		plant := crossDomainObject(plantValue)
		if crossDomainString(plant["status"]) == "warn" || crossDomainString(plant["status"]) == "over" {
			alerts = append(alerts, gin.H{"domain": "drainage", "level": crossDomainString(plant["status"]), "kind": "厂站负荷", "object": plant["name"], "text": fmt.Sprintf("当前进水负荷 %.1f%%", crossDomainNumber(plant["load"])), "source": crossDomainSource(plant), "path": "/drainage/dispatch"})
		}
	}
	cso := crossDomainObject(drainOverview["cso"])
	for _, itemValue := range crossDomainList(cso["items"]) {
		item := crossDomainObject(itemValue)
		alerts = append(alerts, gin.H{"domain": "drainage", "level": "warning", "kind": "溢流风险", "object": item["code"], "text": item["reason"], "source": "demo", "path": "/drainage/dispatch"})
	}
	if len(alerts) > 30 {
		alerts = alerts[:30]
	}

	supplyOrderData, drainageOrderData := data["supplyOrders"], data["drainageOrders"]
	dispatchOrders := []gin.H{}
	for _, orderValue := range crossDomainList(supplyOrderData["list"]) {
		order := crossDomainObject(orderValue)
		dispatchOrders = append(dispatchOrders, gin.H{"id": order["id"], "code": order["code"], "domain": "supply", "name": order["targetName"], "status": order["status"], "command": order["command"]})
	}
	for _, orderValue := range crossDomainList(drainageOrderData["list"]) {
		order := crossDomainObject(orderValue)
		dispatchOrders = append(dispatchOrders, gin.H{"id": order["id"], "code": order["code"], "domain": "drainage", "name": order["targetName"], "status": order["status"], "command": order["command"]})
	}
	if len(dispatchOrders) > 12 {
		dispatchOrders = dispatchOrders[:12]
	}

	supplyCapacity, supplyOutput := 0.0, 0.0
	for _, plantValue := range crossDomainList(supplyRaw["plants"]) {
		plant := crossDomainObject(plantValue)
		supplyCapacity += crossDomainNumber(plant["capacity"]) * 10000 / 24
		supplyOutput += crossDomainNumber(plant["output"])
	}
	supplyFlow := supplyOutput
	realtime := data["realtimeFlows"]
	if measured := crossDomainNumber(realtime["supplyM3h"]); measured > 0 {
		supplyFlow = measured
	}
	drainFlow, drainCapacity := 0.0, 0.0
	var latestDrainTS any
	for _, plantValue := range crossDomainList(drainOverview["plants"]) {
		plant := crossDomainObject(plantValue)
		drainCapacity += crossDomainNumber(plant["capH"])
		if crossDomainBool(plant["hasData"]) {
			drainFlow += crossDomainNumber(plant["inflow"])
			latestDrainTS = plant["dataTs"]
		}
	}
	if measured := crossDomainNumber(realtime["drainM3h"]); measured > 0 {
		drainFlow = measured
		if realtime["drainDataTs"] != nil {
			latestDrainTS = realtime["drainDataTs"]
		}
	}
	supplyLoad, drainLoad, recoveryRate := 0.0, 0.0, 0.0
	if supplyCapacity > 0 {
		supplyLoad = supplyFlow / supplyCapacity * 100
	}
	if drainCapacity > 0 {
		drainLoad = drainFlow / drainCapacity * 100
	}
	if supplyFlow > 0 {
		recoveryRate = drainFlow / supplyFlow * 100
	}
	closure := crossDomainObject(drainBalance["closure"])
	supplyMetaMode, supplyMetaNote := "demo", "供水驾驶舱当前使用扩展种子和确定性曲线。"
	if crossDomainString(realtime["supplySource"]) != "" {
		supplyMetaMode, supplyMetaNote = "measured", "供水量优先采用水厂实时影子或最新日计量折算小时量。"
	}
	return gin.H{
		"asOf":  now,
		"nodes": nodes,
		"lines": lines,
		"edges": edges,
		"balance": gin.H{
			"supplyM3h": supplyFlow, "supplyCapacityM3h": supplyCapacity, "supplyLoadPct": supplyLoad,
			"wastewaterM3h": drainFlow, "wastewaterCapacityM3h": drainCapacity, "wastewaterLoadPct": drainLoad,
			"wastewaterSupplyRatioPct": recoveryRate, "wastewaterDataTs": latestDrainTS,
			"dispatchClosure": closure, "window": "供水实时影子或最新日计量折算小时量 / 污水近24小时 inflow 均值或最新小时量",
			"note": "供水与污水统计边界及时间覆盖不同；跨域比例用于态势参考，不是闭合水量平衡。排水平衡中的估算项沿用调度接口口径。",
		},
		"alerts":         alerts,
		"dispatchOrders": dispatchOrders,
		"dataMeta": gin.H{
			"asOf":     now,
			"supply":   gin.H{"mode": supplyMetaMode, "source": crossDomainObject(supplyRaw["dataMeta"])["source"], "realtimeSource": realtime["supplySource"], "note": supplyMetaNote},
			"drainage": gin.H{"mode": "mixed", "measuredSource": "metric_points / monitor_points", "estimatedSource": "调度规则与模型估算", "note": "数据库监测读数的现场来源未在本接口链路核实；估算字段沿用既有接口口径。"},
			"scope":    "当前登录视角 mw.Get(c).PlantIDs",
		},
		"links": gin.H{"supplyDashboard": "/supply/dispatch", "drainageDashboard": "/drainage/dispatch"},
	}
}

func crossDomainSource(plant map[string]any) string {
	if crossDomainBool(plant["hasData"]) {
		return "real"
	}
	return "demo"
}
func crossDomainFlowNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, number >= 0
	case float32:
		return float64(number), number >= 0
	case int:
		return float64(number), number >= 0
	case int64:
		return float64(number), number >= 0
	case uint:
		return float64(number), true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return n, err == nil && n >= 0
	default:
		return 0, false
	}
}
