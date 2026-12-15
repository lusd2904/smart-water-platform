package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/t27/chain")
		g.GET("/topology", h.t27ChainTopology)
		g.GET("/trace", h.t27ChainTrace)
	})
}

type t27Entity struct {
	ID      uint   `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Route   string `json:"route"`
	PlantID uint   `json:"plantId"`
	OrgPath string `json:"orgPath"`
	Online  bool   `json:"online"`
}

func t27InScope(sc *mw.Scope, plantID uint, orgPath string) bool {
	if plantID > 0 {
		for _, id := range sc.PlantIDs {
			if id == plantID {
				return true
			}
		}
		return false
	}
	return orgPath != "" && strings.HasPrefix(orgPath, sc.Org.Path) && strings.HasPrefix(orgPath, sc.RootPath)
}

func t27PathScope(db *gorm.DB, sc *mw.Scope) *gorm.DB {
	if len(sc.PlantIDs) == 0 {
		return db.Where("1 = 0")
	}
	return db.Where("plant_id IN ?", sc.PlantIDs).Where("org_path LIKE ?", sc.Org.Path+"%").Where("org_path LIKE ?", sc.RootPath+"%")
}

func t27RejectOutOfScopeSelectors(c *gin.Context, db *gorm.DB, sc *mw.Scope) bool {
	for _, key := range []string{"plantId"} {
		if raw := c.Query(key); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 64)
			allowed := false
			for _, pid := range sc.PlantIDs {
				allowed = allowed || uint64(pid) == id
			}
			if err != nil || id == 0 || !allowed {
				resp.Fail(c, http.StatusForbidden, "无权访问指定厂站")
				return true
			}
		}
	}
	orgValues := []string{c.Query("orgId"), c.GetHeader("X-Org-Id")}
	for _, raw := range orgValues {
		if raw == "" {
			continue
		}
		id, err := strconv.ParseUint(raw, 10, 64)
		var org model.Org
		valid := err == nil && id > 0 && db.First(&org, uint(id)).Error == nil
		if valid {
			valid = strings.HasPrefix(org.Path, sc.Org.Path) && strings.HasPrefix(org.Path, sc.RootPath)
		}
		if !valid {
			resp.Fail(c, http.StatusForbidden, "无权访问指定组织")
			return true
		}
	}
	return false
}

func t27EntityIDInScope(db *gorm.DB, sc *mw.Scope, id uint64) bool {
	checks := []struct {
		model any
		idCol string
		query func(*gorm.DB) *gorm.DB
	}{
		{&HydReservoir{}, "id", func(q *gorm.DB) *gorm.DB { return t27PathScope(q, sc) }},
		{&SupSource{}, "id", func(q *gorm.DB) *gorm.DB { return t27PathScope(q, sc) }},
		{&SupPlant{}, "id", func(q *gorm.DB) *gorm.DB { return t27PathScope(q, sc) }},
		{&SupDma{}, "id", func(q *gorm.DB) *gorm.DB { return t27PathScope(q, sc) }},
		{&HydLevee{}, "id", func(q *gorm.DB) *gorm.DB { return t27PathScope(q, sc) }},
		{&model.PumpStation{}, "id", func(q *gorm.DB) *gorm.DB { return q.Where("plant_id IN ?", sc.PlantIDs) }},
		{&model.Outfall{}, "id", func(q *gorm.DB) *gorm.DB { return q.Where("plant_id IN ?", sc.PlantIDs) }},
		{&model.PipeSegment{}, "id", func(q *gorm.DB) *gorm.DB { return q.Where("plant_id IN ?", sc.PlantIDs) }},
		{&model.Plant{}, "plants.id", func(q *gorm.DB) *gorm.DB {
			return q.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id IN ?", sc.PlantIDs).Where("orgs.path LIKE ?", sc.Org.Path+"%").Where("orgs.path LIKE ?", sc.RootPath+"%")
		}},
	}
	for _, check := range checks {
		if db.Migrator().HasTable(check.model) {
			var count int64
			q := check.query(db.Model(check.model)).Where(check.idCol+" = ?", id)
			if q.Count(&count).Error == nil && count > 0 {
				return true
			}
		}
	}
	return false
}

func (h *H) t27ChainTopology(c *gin.Context) {
	sc := mw.Get(c)
	if t27RejectOutOfScopeSelectors(c, h.DB, sc) {
		return
	}
	if raw := c.Query("entityId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || !t27EntityIDInScope(h.DB, sc, id) {
			resp.Fail(c, http.StatusForbidden, "无权访问指定实体")
			return
		}
	}
	counts := map[string]int{}
	entities := map[string][]t27Entity{}
	add := func(key, typ, name, route string, id, pid uint, path string, online bool) {
		if !t27InScope(sc, pid, path) {
			return
		}
		counts[key]++
		entities[key] = append(entities[key], t27Entity{id, typ, name, route, pid, path, online})
	}
	if h.DB.Migrator().HasTable(&HydReservoir{}) {
		var xs []HydReservoir
		t27PathScope(h.DB.Model(&HydReservoir{}), sc).Find(&xs)
		for _, x := range xs {
			add("reservoir", "reservoir", x.Name, "/hydro/reservoir", x.ID, x.PlantID, x.OrgPath, true)
		}
	}
	if h.DB.Migrator().HasTable(&SupSource{}) {
		var xs []SupSource
		t27PathScope(h.DB.Model(&SupSource{}), sc).Find(&xs)
		for _, x := range xs {
			add("source", "source", x.Name, "/supply/source", x.ID, x.PlantID, x.OrgPath, true)
		}
	}
	if h.DB.Migrator().HasTable(&SupPlant{}) {
		var xs []SupPlant
		t27PathScope(h.DB.Model(&SupPlant{}), sc).Find(&xs)
		for _, x := range xs {
			add("waterplant", "sup_plant", x.Name, "/supply/overview", x.ID, x.PlantID, x.OrgPath, x.PumpsOn > 0)
		}
	}
	if h.DB.Migrator().HasTable(&SupDma{}) {
		var xs []SupDma
		t27PathScope(h.DB.Model(&SupDma{}), sc).Find(&xs)
		for _, x := range xs {
			add("dma", "dma", x.Name, "/supply/leak", x.ID, x.PlantID, x.OrgPath, true)
		}
	}
	if h.DB.Migrator().HasTable(&model.PumpStation{}) {
		var xs []model.PumpStation
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&xs)
		for _, x := range xs {
			add("pump", "pump", x.Name, "/drainage/pump", x.ID, x.PlantID, "", x.Status == "normal" || x.Status == "running")
		}
	}
	if h.DB.Migrator().HasTable(&model.Plant{}) {
		var xs []model.Plant
		h.DB.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id IN ?", sc.PlantIDs).Where("orgs.path LIKE ?", sc.Org.Path+"%").Where("orgs.path LIKE ?", sc.RootPath+"%").Find(&xs)
		for _, x := range xs {
			var org model.Org
			h.DB.First(&org, x.OrgID)
			if t27InScope(sc, x.ID, org.Path) {
				add("wwtp", "wwtp", x.Name, fmt.Sprintf("/cockpit/overview?plantId=%d", x.ID), x.ID, x.ID, org.Path, x.Status != "offline")
			}
		}
	}
	if h.DB.Migrator().HasTable(&model.Outfall{}) {
		var xs []model.Outfall
		h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&xs)
		for _, x := range xs {
			name := x.Code
			if name == "" {
				name = fmt.Sprintf("排口 #%d", x.ID)
			}
			add("outfall", "outfall", name, "/drainage/outfall", x.ID, x.PlantID, "", x.Status == "normal")
		}
	}
	if h.DB.Migrator().HasTable(&model.PipeSegment{}) {
		var n int64
		h.DB.Model(&model.PipeSegment{}).Where("plant_id IN ?", sc.PlantIDs).Count(&n)
		counts["pipe"] = int(n)
	}
	if h.DB.Migrator().HasTable(&HydLevee{}) {
		var xs []HydLevee
		t27PathScope(h.DB.Model(&HydLevee{}), sc).Find(&xs)
		for _, x := range xs {
			add("levee", "levee", x.Name, "/hydro/levee", x.ID, x.PlantID, x.OrgPath, true)
		}
	}
	var alarms, work int64
	if h.DB.Migrator().HasTable(&model.Alarm{}) {
		t27PathScope(h.DB.Model(&model.Alarm{}), sc).Where("status <> ?", "closed").Count(&alarms)
	}
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		t27PathScope(h.DB.Model(&model.WorkOrder{}), sc).Where("status <> ?", "done").Count(&work)
	}
	stages := []gin.H{}
	defs := []struct {
		k, n, r, m string
		members    []string
	}{{"source", "水利原水与水库", "/hydro/reservoir", "座", []string{"reservoir", "source"}}, {"intake", "取水与原水干管", "/supply/source", "处", []string{"source"}}, {"treatment", "净水厂制水", "/supply/overview", "座", []string{"waterplant"}}, {"distribution", "供水环网与 DMA", "/supply/leak", "区", []string{"dma"}}, {"drainage", "排水管网与泵站", "/drainage/network", "座", []string{"pump", "outfall"}}, {"reuse", "污水处理、再生与河湖", "/cockpit/overview", "项", []string{"wwtp", "outfall", "levee"}}}
	for _, d := range defs {
		n, on := 0, 0
		var sample t27Entity
		for _, k := range d.members {
			for _, e := range entities[k] {
				n++
				if e.Online {
					on++
				}
				if sample.ID == 0 {
					sample = e
				}
			}
		}
		if d.k == "drainage" {
			n += counts["pipe"]
		}
		stages = append(stages, gin.H{"key": d.k, "name": d.n, "route": d.r, "count": n, "onlineCount": on, "alarmCount": int(alarms), "metricLabel": d.m, "metricValue": n, "sampleEntityId": sample.ID, "sampleEntityType": sample.Type})
	}
	var iotCount, onlineIot, aiAlarms, dispatchCount int64
	if h.DB.Migrator().HasTable(&IotDevice{}) {
		h.DB.Model(&IotDevice{}).Where("plant_id IN ?", sc.PlantIDs).Count(&iotCount)
		h.DB.Model(&IotDevice{}).Where("plant_id IN ? AND online = ?", sc.PlantIDs, true).Count(&onlineIot)
	}
	if h.DB.Migrator().HasTable(&model.Alarm{}) {
		t27PathScope(h.DB.Model(&model.Alarm{}), sc).Where("source = ? AND status <> ?", "ai", "closed").Count(&aiAlarms)
	}
	if h.DB.Migrator().HasTable(&DrDispatchOrder{}) {
		h.DB.Model(&DrDispatchOrder{}).Where("plant_id IN ?", sc.PlantIDs).Where("status <> ?", "done").Count(&dispatchCount)
	}
	if h.DB.Migrator().HasTable(&SupDispatchOrder{}) {
		var supplyDispatch int64
		h.DB.Model(&SupDispatchOrder{}).Where("plant_id IN ?", sc.PlantIDs).Where("status <> ?", "done").Count(&supplyDispatch)
		dispatchCount += supplyDispatch
	}
	ops := []gin.H{{"key": "iot", "name": "IoT 采集监测", "route": "/biz/iot/overview", "count": iotCount, "onlineCount": onlineIot}, {"key": "alarm", "name": "异常预警汇聚", "route": "/biz/work/alarms", "count": alarms}, {"key": "ai", "name": "AI 根因研判与预演", "route": "/ai/ask", "count": aiAlarms}, {"key": "dispatch", "name": "驾驶舱辅助调度", "route": "/drainage/dispatch", "alternateRoute": "/supply/dispatch", "count": dispatchCount}, {"key": "workorder", "name": "工单办理", "route": "/biz/order/workorders", "count": work}, {"key": "review", "name": "集团复盘与经营考核", "route": "/cockpit/benchmark", "count": len(sc.PlantIDs)}}
	scenarios := []gin.H{{"key": "leak", "name": "供水漏损与爆管关阀闭环", "description": "从 DMA 夜间流量异常定位漏点，调度关阀并派单修复，复核恢复供水。", "steps": []gin.H{{"name": "DMA 漏损监测", "route": "/supply/leak"}, {"name": "AI 漏损研判", "route": "/ai/ask"}, {"name": "供水调度关阀", "route": "/supply/dispatch"}, {"name": "抢修工单", "route": "/biz/order/workorders"}, {"name": "漏损复盘", "route": "/cockpit/benchmark"}}}, {"key": "flood", "name": "暴雨内涝厂站网河联排闭环", "description": "汇聚雨情水情与泵站状态，预演调度并联排，事后复盘。", "steps": []gin.H{{"name": "IoT 雨情", "route": "/biz/iot/overview"}, {"name": "内涝预警", "route": "/biz/work/alarms"}, {"name": "AI 洪涝预演", "route": "/ai/ask"}, {"name": "排水调度", "route": "/drainage/dispatch"}, {"name": "处置复盘", "route": "/cockpit/benchmark"}}}, {"key": "outfall", "name": "排口异常溯源与工单销号闭环", "description": "发现排口异常后逐级溯源至排水户，整改工单办理并核验销号。", "steps": []gin.H{{"name": "排口监测", "route": "/drainage/outfall"}, {"name": "异常预警", "route": "/biz/work/alarms"}, {"name": "排口溯源", "route": "/drainage/outfall"}, {"name": "整改工单", "route": "/biz/order/workorders"}, {"name": "销号复核", "route": "/cockpit/benchmark"}}}}
	nodes, edges := []gin.H{}, []gin.H{}
	for _, group := range entities {
		for _, entity := range group {
			nodes = append(nodes, gin.H{"id": entity.ID, "type": entity.Type, "name": entity.Name, "plantId": entity.PlantID})
		}
	}
	resp.OK(c, gin.H{"source": "database", "nodes": nodes, "edges": edges, "physicalStages": stages, "opsLoop": ops, "scenarios": scenarios, "pendingAlarms": alarms, "pendingWorkOrders": work})
}

func (h *H) t27ChainTrace(c *gin.Context) {
	sc := mw.Get(c)
	if t27RejectOutOfScopeSelectors(c, h.DB, sc) {
		return
	}
	typ := c.Query("entityType")
	idText := ""
	for _, key := range []string{"entityId", "id", "pipeId", "plantId"} {
		if c.Query(key) != "" {
			idText = c.Query(key)
			if typ == "" {
				switch key {
				case "pipeId":
					typ = "pipe"
				case "plantId":
					typ = "wwtp"
				default:
					typ = "sup_plant"
				}
			}
			break
		}
	}
	if typ == "" {
		typ = "sup_plant"
	}
	if idText == "" {
		if typ == "sup_plant" {
			var first SupPlant
			if h.DB.Migrator().HasTable(&first) && t27PathScope(h.DB.Model(&first), sc).Order("id").First(&first).Error == nil {
				idText = strconv.FormatUint(uint64(first.ID), 10)
			}
		}
	}
	id, err := strconv.ParseUint(idText, 10, 64)
	if err != nil || id == 0 {
		resp.Fail(c, http.StatusNotFound, "当前权限范围内没有可追溯实体")
		return
	}
	var e t27Entity
	found := false
	switch typ {
	case "reservoir":
		var x HydReservoir
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).First(&x, uint(id)).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/hydro/reservoir", x.PlantID, x.OrgPath, true}
			found = true
		}
	case "source":
		var x SupSource
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).First(&x, uint(id)).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/supply/source", x.PlantID, x.OrgPath, true}
			found = true
		}
	case "sup_plant":
		var x SupPlant
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).First(&x, uint(id)).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/supply/overview", x.PlantID, x.OrgPath, x.PumpsOn > 0}
			found = true
		}
	case "dma":
		var x SupDma
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).First(&x, uint(id)).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/supply/leak", x.PlantID, x.OrgPath, true}
			found = true
		}
	case "pump":
		var x model.PumpStation
		if h.DB.Migrator().HasTable(&x) && h.DB.Where("id = ? AND plant_id IN ?", id, sc.PlantIDs).First(&x).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/drainage/pump", x.PlantID, "", x.Status == "normal" || x.Status == "running"}
			found = true
		}
	case "wwtp":
		var x model.Plant
		if h.DB.Migrator().HasTable(&x) && h.DB.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id = ?", id).Where("plants.id IN ?", sc.PlantIDs).Where("orgs.path LIKE ?", sc.Org.Path+"%").Where("orgs.path LIKE ?", sc.RootPath+"%").First(&x).Error == nil {
			var o model.Org
			h.DB.First(&o, x.OrgID)
			if t27InScope(sc, x.ID, o.Path) {
				e = t27Entity{x.ID, typ, x.Name, fmt.Sprintf("/cockpit/overview?plantId=%d", x.ID), x.ID, o.Path, x.Status != "offline"}
				found = true
			}
		}
	case "outfall":
		var x model.Outfall
		if h.DB.Migrator().HasTable(&x) && h.DB.Where("plant_id IN ?", sc.PlantIDs).First(&x, uint(id)).Error == nil {
			name := x.Code
			if name == "" {
				name = fmt.Sprintf("排口 #%d", x.ID)
			}
			e = t27Entity{x.ID, typ, name, "/drainage/outfall", x.PlantID, "", x.Status == "normal"}
			found = true
		}
	case "pipe", "pipe_segment":
		var x model.PipeSegment
		if h.DB.Migrator().HasTable(&x) && h.DB.Where("id = ? AND plant_id IN ?", id, sc.PlantIDs).First(&x).Error == nil {
			name := x.Code
			if name == "" {
				name = fmt.Sprintf("管段 #%d", x.ID)
			}
			e = t27Entity{x.ID, "pipe", name, "/drainage/network", x.PlantID, "", true}
			found = true
		}
	case "levee":
		var x HydLevee
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).First(&x, uint(id)).Error == nil {
			e = t27Entity{x.ID, typ, x.Name, "/hydro/levee", x.PlantID, x.OrgPath, true}
			found = true
		}
	default:
		resp.Fail(c, http.StatusBadRequest, "实体类型无效")
		return
	}
	if !found {
		resp.Fail(c, http.StatusNotFound, "实体不存在或无权访问")
		return
	}
	ups := []gin.H{}
	downs := []gin.H{}
	addNode := func(dst *[]gin.H, t, n, r string, i uint) {
		if i > 0 {
			r = fmt.Sprintf("%s?entityType=%s&entityId=%d", r, t, i)
			*dst = append(*dst, gin.H{"entityType": t, "entityId": i, "name": n, "route": r})
		}
	}
	switch typ {
	case "source":
		var x SupPlant
		if h.DB.Migrator().HasTable(&x) {
			var xs []SupPlant
			t27PathScope(h.DB.Model(&x), sc).Where("source_id = ?", id).Find(&xs)
			for _, v := range xs {
				addNode(&downs, "sup_plant", v.Name, "/supply/overview", v.ID)
			}
		}
	case "sup_plant":
		var x SupPlant
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).Where("id = ?", id).First(&x).Error == nil {
			var source SupSource
			if x.SourceID > 0 && t27PathScope(h.DB.Model(&SupSource{}), sc).First(&source, x.SourceID).Error == nil {
				addNode(&ups, "source", source.Name, "/supply/source", source.ID)
			}
			var ds []SupDma
			t27PathScope(h.DB.Model(&SupDma{}), sc).Where("sup_plant = ?", id).Find(&ds)
			for _, v := range ds {
				addNode(&downs, "dma", v.Name, "/supply/leak", v.ID)
			}
		}
	case "dma":
		var x SupDma
		if h.DB.Migrator().HasTable(&x) && t27PathScope(h.DB.Model(&x), sc).Where("id = ?", id).First(&x).Error == nil {
			var p SupPlant
			if t27PathScope(h.DB.Model(&p), sc).First(&p, x.SupPlant).Error == nil {
				addNode(&ups, "sup_plant", p.Name, "/supply/overview", p.ID)
			}
		}
	case "pump":
		addNode(&ups, "wwtp", "污水处理厂", "/cockpit/overview", 0)
	case "outfall":
		addNode(&ups, "pump", "排水泵站", "/drainage/pump", 0)
		addNode(&downs, "wwtp", "污水处理厂", "/cockpit/overview", 0)
	case "wwtp":
		addNode(&ups, "outfall", "尾水排口", "/drainage/outfall", 0)
	case "levee":
		addNode(&ups, "outfall", "河湖排口", "/drainage/outfall", 0)
	}
	nodes := make([]gin.H, 0, 1+len(ups)+len(downs))
	nodes = append(nodes, gin.H{"entityType": e.Type, "entityId": e.ID, "name": e.Name, "route": e.Route, "direction": "self"})
	for _, u := range ups {
		nodes = append(nodes, gin.H{"entityType": u["entityType"], "entityId": u["entityId"], "name": u["name"], "route": u["route"], "direction": "upstream"})
	}
	for _, d := range downs {
		nodes = append(nodes, gin.H{"entityType": d["entityType"], "entityId": d["entityId"], "name": d["name"], "route": d["route"], "direction": "downstream"})
	}
	resp.OK(c, gin.H{"source": "database", "entity": e, "nodes": nodes, "upstream": ups, "downstream": downs, "actions": []gin.H{{"name": "关联预警", "route": "/biz/work/alarms"}, {"name": "处置工单", "route": "/biz/order/workorders"}}})
}
