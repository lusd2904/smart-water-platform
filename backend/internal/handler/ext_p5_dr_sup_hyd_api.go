package handler

import (
	"database/sql/driver"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

func p5bRound(v float64) float64 { return math.Round(v*100) / 100 }

// Stable within an hour; same object + timestamp always produces the same result.
func p5bWave(id uint, t time.Time) float64 {
	return (1 + math.Sin(float64(t.Unix()/3600)/9+float64(id)*1.73)) / 2
}
func p5bMetric(label string, value any, unit string, provenance ...gin.H) gin.H {
	metric := gin.H{"label": label, "value": value, "unit": unit, "caliber": p5bCaliber}
	if len(provenance) > 0 {
		metric["provenance"] = provenance[0]
	}
	return metric
}
func p5bGroup(key, title string, cols [][2]string, rows []gin.H) gin.H {
	return gin.H{"key": key, "title": title, "columns": cols, "items": rows, "caliber": p5bCaliber}
}
func p5bBase(r P5BCatalog) gin.H {
	return gin.H{"id": r.ID, "plantId": r.PlantID, "sourceId": r.SourceID, "name": r.Name, "code": r.Code, "lng": r.Lng, "lat": r.Lat, "caliber": p5bCaliber}
}
func p5bSum(rows []gin.H, key string) float64 {
	var n float64
	for _, r := range rows {
		switch v := r[key].(type) {
		case float64:
			n += v
		case int:
			n += float64(v)
		}
	}
	return p5bRound(n)
}
func p5bCount(rows []gin.H, key string) int {
	n := 0
	for _, r := range rows {
		if r[key] == true {
			n++
		}
	}
	return n
}
func p5bRate(n, d float64) float64 {
	if d == 0 {
		return 0
	}
	return p5bRound(n / d * 100)
}

func p5bProvenance(source, quality string, at time.Time, reference string) gin.H {
	return gin.H{"source": source, "quality": quality, "observedAt": at.UTC().Format(time.RFC3339), "reference": reference}
}

func p5bEmergencyMaterialText(values ...string) bool {
	keywords := []string{"防汛", "防洪", "抢险", "应急", "救生", "沙袋", "编织袋", "挡水", "抽水泵", "移动泵", "防水"}
	for _, value := range values {
		for _, keyword := range keywords {
			if strings.Contains(value, keyword) {
				return true
			}
		}
	}
	return false
}

// p5bHydroMaterialSummary reads the same scoped purchase and stock-movement
// records used by /biz/material. It excludes the known PRB/zero-operator demo
// rows and only counts records explicitly related to flood response.
func (h *H) p5bHydroMaterialSummary(plantIDs []uint, now time.Time) (gin.H, []gin.H, error) {
	stats := gin.H{"recordCount": 0, "requestCount": 0, "awaitingInbound": 0, "arrived": 0, "outbound": 0, "latestEventAt": ""}
	if len(plantIDs) == 0 {
		return stats, []gin.H{}, nil
	}
	if !h.DB.Migrator().HasTable(&BizPurchaseReq{}) && !h.DB.Migrator().HasTable(&BizMaterialTxn{}) {
		return stats, []gin.H{}, nil
	}

	var requests []BizPurchaseReq
	if h.DB.Migrator().HasTable(&BizPurchaseReq{}) {
		if err := h.DB.Where("plant_id IN ?", plantIDs).Order("created_at DESC, id DESC").Limit(2000).Find(&requests).Error; err != nil {
			return stats, nil, err
		}
	}
	eligible := make([]BizPurchaseReq, 0, len(requests))
	requestIDs := make([]uint, 0, len(requests))
	for _, request := range requests {
		if request.ApplicantID == 0 || strings.HasPrefix(request.Code, "PRB") {
			continue
		}
		eligible = append(eligible, request)
		requestIDs = append(requestIDs, request.ID)
	}

	itemsByRequest := map[uint][]BizPurchaseItem{}
	if len(requestIDs) > 0 && h.DB.Migrator().HasTable(&BizPurchaseItem{}) {
		var purchaseItems []BizPurchaseItem
		if err := h.DB.Where("req_id IN ?", requestIDs).Order("id").Find(&purchaseItems).Error; err != nil {
			return stats, nil, err
		}
		for _, item := range purchaseItems {
			itemsByRequest[item.ReqID] = append(itemsByRequest[item.ReqID], item)
		}
	}

	selected := make([]BizPurchaseReq, 0, len(eligible))
	selectedIDs := make([]uint, 0, len(eligible))
	itemsForRequest := map[uint][]BizPurchaseItem{}
	for _, request := range eligible {
		requestRelevant := p5bEmergencyMaterialText(request.Title, request.Reason)
		for _, item := range itemsByRequest[request.ID] {
			if requestRelevant || p5bEmergencyMaterialText(item.Name, item.Spec) {
				itemsForRequest[request.ID] = append(itemsForRequest[request.ID], item)
			}
		}
		if len(itemsForRequest[request.ID]) == 0 {
			continue
		}
		selected = append(selected, request)
		selectedIDs = append(selectedIDs, request.ID)
	}

	flowsByRequest := map[uint][]BizPurchaseFlow{}
	if len(selectedIDs) > 0 && h.DB.Migrator().HasTable(&BizPurchaseFlow{}) {
		var flows []BizPurchaseFlow
		if err := h.DB.Where("req_id IN ?", selectedIDs).Order("created_at, id").Find(&flows).Error; err != nil {
			return stats, nil, err
		}
		for _, flow := range flows {
			if flow.Result == "pass" {
				flowsByRequest[flow.ReqID] = append(flowsByRequest[flow.ReqID], flow)
			}
		}
	}

	var transactions []BizMaterialTxn
	if h.DB.Migrator().HasTable(&BizMaterialTxn{}) {
		query := h.DB.Where("plant_id IN ? AND operator_id > 0", plantIDs)
		if err := query.Order("created_at DESC, id DESC").Limit(2000).Find(&transactions).Error; err != nil {
			return stats, nil, err
		}
	}
	inboundByRequest := map[uint]time.Time{}
	manualInbound, manualOutbound := []BizMaterialTxn{}, []BizMaterialTxn{}
	for _, transaction := range transactions {
		if transaction.PurchaseID > 0 {
			if transaction.Kind == "in" && transaction.PurchaseID > 0 {
				if previous := inboundByRequest[transaction.PurchaseID]; transaction.CreatedAt.After(previous) {
					inboundByRequest[transaction.PurchaseID] = transaction.CreatedAt
				}
			}
			continue
		}
		if !p5bEmergencyMaterialText(transaction.Name, transaction.Purpose) {
			continue
		}
		if transaction.Kind == "in" {
			manualInbound = append(manualInbound, transaction)
		} else if transaction.Kind == "out" {
			manualOutbound = append(manualOutbound, transaction)
		}
	}

	var matchedPlantIDs []uint
	seenPlantID := map[uint]bool{}
	addMatchedPlant := func(pid uint) {
		if pid > 0 && !seenPlantID[pid] {
			seenPlantID[pid] = true
			matchedPlantIDs = append(matchedPlantIDs, pid)
		}
	}
	var latest time.Time
	for _, request := range selected {
		addMatchedPlant(request.PlantID)
		stats["requestCount"] = stats["requestCount"].(int) + 1
		if request.UpdatedAt.After(latest) {
			latest = request.UpdatedAt
		}
		for _, flow := range flowsByRequest[request.ID] {
			if flow.CreatedAt.After(latest) {
				latest = flow.CreatedAt
			}
		}
		if request.Status == "approved" {
			stats["awaitingInbound"] = stats["awaitingInbound"].(int) + 1
		}
		if request.Status == "received" {
			stats["arrived"] = stats["arrived"].(int) + 1
			if arrivedAt := inboundByRequest[request.ID]; arrivedAt.After(latest) {
				latest = arrivedAt
			}
		}
	}
	stats["arrived"] = stats["arrived"].(int) + len(manualInbound)
	stats["outbound"] = len(manualOutbound)
	stats["recordCount"] = len(selected) + len(manualInbound) + len(manualOutbound)
	for _, transaction := range append(manualInbound, manualOutbound...) {
		addMatchedPlant(transaction.PlantID)
		if transaction.CreatedAt.After(latest) {
			latest = transaction.CreatedAt
		}
	}
	if !latest.IsZero() {
		stats["latestEventAt"] = latest.UTC().Format(time.RFC3339)
	}
	if stats["recordCount"].(int) == 0 {
		return stats, []gin.H{}, nil
	}

	meta := func(reference string) gin.H {
		at := latest
		if at.IsZero() {
			at = now
		}
		return p5bProvenance("business", "已登记业务记录；排除初始化演示记录", at, reference)
	}
	stats["provenance"] = meta("防汛相关物资业务记录汇总")
	row := gin.H{"id": "flood-material-summary", "name": "防汛相关物资业务态势", "requestCount": stats["requestCount"],
		"awaitingInbound": stats["awaitingInbound"], "arrived": stats["arrived"], "outbound": stats["outbound"], "latestEventAt": stats["latestEventAt"]}
	if len(matchedPlantIDs) > 0 {
		row["plantId"] = matchedPlantIDs[0]
		row["plantIds"] = matchedPlantIDs
	} else if len(plantIDs) > 0 {
		row["plantId"] = plantIDs[0]
		row["plantIds"] = plantIDs
	}
	row["provenance"] = gin.H{
		"requestCount": meta("业务采购申请及其明细"), "awaitingInbound": meta("已批准、尚未入库的业务申请"),
		"arrived": meta("采购入库或手工入库流水"), "outbound": meta("手工出库流水"), "latestEventAt": meta("最近业务记录时间"),
	}
	return stats, []gin.H{row}, nil
}

func (h *H) p5bRead(c *gin.Context, domain, topic string) {
	at := time.Now().UTC().Truncate(time.Hour)
	if raw := c.Query("at"); raw != "" {
		v, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			resp.Fail(c, 400, "at 必须为 RFC3339 时间")
			return
		}
		at = v.UTC().Truncate(time.Hour)
	}
	period := 1
	if raw := c.Query("period"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || (v != 1 && v != 3 && v != 5 && v != 10) {
			resp.Fail(c, 400, "设计雨重现期仅支持 1/3/5/10 年")
			return
		}
		period = v
	}
	var selected uint64
	if raw := c.Query("objectId"); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || v == 0 {
			resp.Fail(c, 400, "objectId 无效")
			return
		}
		selected = v
	}
	rows := []P5BCatalog{}
	ids := mw.Get(c).PlantIDs
	kinds := []string{topic}
	if domain == "hydro" && topic == "flood" {
		kinds = []string{"allocation", "irrigation", "sediment"}
	}
	if len(ids) > 0 {
		if err := h.DB.Table(p5bTables[domain]).Where("plant_id IN ? AND kind IN ?", ids, kinds).Order("id").Find(&rows).Error; err != nil {
			resp.Fail(c, 500, "深度态势目录读取失败")
			return
		}
	}
	options := []gin.H{}
	for _, r := range rows {
		options = append(options, p5bBase(r))
	}
	if selected == 0 && domain == "drainage" && topic == "flood" && len(rows) > 0 {
		selected = uint64(rows[0].ID)
	}
	if selected > 0 && len(ids) > 0 {
		found := []P5BCatalog{}
		for _, r := range rows {
			id := r.ID
			if topic == "reservoir" {
				id = r.SourceID
			}
			if uint64(id) == selected {
				found = append(found, r)
			}
		}
		if len(found) == 0 {
			resp.Fail(c, 404, "对象不存在或无权访问")
			return
		}
		rows = found
	}
	groups := []gin.H{}
	kpis := []gin.H{}
	series := []gin.H{}
	lines := []gin.H{}
	items := []gin.H{}
	businessLinks := map[string]string{}
	note := "静态演示目录；所有过程值按对象 ID 与时间读时推算；只读，不生成业务工单、不下发设备指令。"
	link := "/biz/equip/ledger"
	for _, r := range rows {
		if domain == "hydro" && topic == "flood" && r.Kind == "allocation" {
			continue
		}
		x := p5bBase(r)
		w := p5bWave(r.ID, at)
		i := int(r.ID % 7)
		switch domain + "/" + topic {
		case "drainage/network":
			plan := float64(12 + i*3)
			done := p5bRound(plan * (0.55 + 0.4*w))
			depth := p5bRound(math.Max(0, float64(period)*0.065+float64(i)*0.024-0.09))
			x["node"] = r.Code + "-J01"
			x["rainMm"] = float64(32 + period*11)
			x["depthM"] = depth
			x["overflowM3"] = p5bRound(depth * float64(380+i*35))
			x["planKm"] = plan
			x["doneKm"] = done
			x["siltM3"] = p5bRound(done * (8 + float64(i)))
			x["completionPct"] = p5bRate(done, plan)
		case "drainage/pump":
			x["videoTotal"] = 4
			x["videoOnline"] = 3 + int(w*1.9)
			x["doorAlarm"] = w > .73
			x["online"] = w > .12
			x["fault"] = w > .82
			x["cleanCycleDays"] = 14
			x["daysSinceClean"] = int(at.Unix()/86400+int64(r.ID)) % 22
			x["status"] = "运行"
			if x["daysSinceClean"].(int) > 14 {
				x["status"] = "待清渣"
			}
			if x["fault"] == true {
				x["status"] = "故障待检"
			}
			if x["online"] == false {
				x["status"] = "离线待核查"
			}
		case "drainage/household":
			use := float64(180 + i*55)
			coef := 0.8
			measured := p5bRound(use * coef * (.7 + w*.6))
			deviation := p5bRound((measured - use*coef) / (use * coef) * 100)
			x["facility"] = []string{"隔油池", "化粪池"}[r.ID%2]
			x["cleanCycleDays"] = 30
			x["daysSinceClean"] = 20 + int(w*35)
			x["overdue"] = 20+int(w*35) > 30
			x["waterM3"] = use
			x["coefficient"] = coef
			x["assessedM3"] = p5bRound(use * coef)
			x["measuredM3"] = measured
			x["deviationPct"] = deviation
			x["credit"] = p5bRound(100 - math.Abs(deviation)*.8 - float64(i))
			x["creditRule"] = "100 − |核定偏差%|×0.8 − 演示巡查扣分；非正式信用评价"
		case "drainage/outfall":
			x["replenishM3"] = p5bRound(800 + float64(i)*90 + w*240)
			x["issues"] = 2 + i
			x["overdue"] = i % 3
			x["doBefore"] = p5bRound(3 + w)
			x["doAfter"] = p5bRound(4.5 + w)
			x["nhBefore"] = p5bRound(.8 + w*.3)
			x["nhAfter"] = p5bRound(.35 + w*.2)
		case "drainage/flood":
			eventAt, _ := time.Parse("2006-01-02", r.ReferenceDate)
			ew := p5bWave(r.ID, eventAt)
			x["date"] = r.ReferenceDate
			x["rainMm"] = p5bRound(40 + ew*110)
			x["maxDepthM"] = p5bRound(.12 + ew*.7)
			x["pumpHours"] = p5bRound(3 + ew*11)
			x["overflowM3"] = p5bRound(180 + ew*1200)
		case "supply/secondary":
			x["doorOnline"] = w > .08
			x["waterOnline"] = w > .12
			x["smokeOnline"] = w > .18
			x["alarm"] = []string{"无", "门禁异常", "水浸", "烟感"}[int(w*3.99)]
			x["alarmPoint"] = r.Code + "-" + []string{"NORMAL", "DOOR", "WATER", "SMOKE"}[int(w*3.99)]
		case "supply/quality":
			hh := float64(1200 + i*260)
			complaints := 1 + int(w*12)
			cl := p5bRound(.025 + w*.13)
			x["households"] = hh
			x["complaints"] = complaints
			x["per10k"] = p5bRound(float64(complaints) / hh * 10000)
			x["chlorine"] = cl
			x["lowChlorine"] = cl < .05
		case "supply/overview":
			x["hydrants"] = 18 + i
			x["hydrantFaults"] = i % 3
			x["zeroMeters"] = int(w * 15)
			x["meterTotal"] = 300 + i*100
			x["alarms"] = int(w * 8)
			x["safety"] = []string{"正常", "入侵待核查", "设备离线待核查"}[int(w*2.99)]
		case "supply/source":
			x["doseMgL"] = p5bRound(12 + w*6)
			x["backwashMin"] = p5bRound(8 + w*5)
			x["sludgeM3"] = p5bRound(24 + w*18)
			x["flocScore"] = p5bRound(76 + w*22)
			x["floc"] = []string{"均匀密实", "偏细待复核", "絮团沉降良好"}[i%3]
		case "supply/leak":
			x["ageYears"] = 8 + i*4
			x["material"] = []string{"球墨铸铁", "钢管", "PE"}[i%3]
			x["pipeHealth"] = p5bRound(98 - float64(i)*5 - w*8)
			x["pumpHealth"] = p5bRound(96 - w*21)
			x["vibrationMmS"] = p5bRound(1.2 + w*3)
			x["maintenance"] = []string{"常规巡检", "复核振动", "计划检修"}[int(w*2.99)]
		case "supply/dispatch":
			x["waterM3"] = p5bRound(1800 + w*2600)
			x["revenueWan"] = p5bRound((1800 + w*2600) * 3.2 / 10000)
			x["costWan"] = p5bRound((1800 + w*2600) * 2.1 / 10000)
			x["benefitWan"] = p5bRound((1800 + w*2600) * 1.1 / 10000)
			x["hotline"] = int(w * 15)
			x["sentiment"] = []string{"平稳", "水压咨询集中", "水质诉求待回访"}[int(w*2.99)]
		case "hydro/project":
			x["kind"] = []string{"四乱·乱占", "河长巡查问题", "视觉事件·漂浮物"}[r.ID%3]
			x["status"] = []string{"发现", "派发", "处置", "复核", "销号", "归档"}[int(w*5.99)]
			x["overdue"] = w > .7 && w < .84
			x["owner"] = r.Category + "河长办"
			x["document"] = fmt.Sprintf("会商纪要 P5-%06d", r.ID)
			x["documentSummary"] = "核查现场 → 责任单位处置 → 河长复核 → 归档；只读演示文书"
			x["closure"] = "发现 → 派发 → 处置 → 复核 → 销号 → 归档"
		case "hydro/flood":
			x["kind"] = r.Kind
			if r.Kind == "irrigation" {
				// 数字由 t29p5hCanalMetrics 按渠系计量重写；这里不写公式值。
				x["channel"] = "未接入渠系计量"
				x["schedule"] = "无渠系计量，不生成配水方案"
				x["crop"] = "未接入农业业务"
				x["aqueduct"] = "未接入渡槽巡查台账"
				x["incoming"] = nil
				x["demand"] = nil
				x["allocated"] = nil
				x["gap"] = nil
				x["moisturePct"] = nil
				x["ndvi"] = nil
				x["feeWan"] = nil
			}
			if r.Kind == "sediment" {
				x["sedimentKgM3"] = p5bRound(.4 + w*2)
				x["flowM3s"] = p5bRound(120 + w*85)
				x["draftM"] = p5bRound(2.1 + w*.8)
				x["minDraftM"] = 2.5
				x["navigation"] = w < .5
				x["constraint"] = "演示控制：通航水深≥2.5m；排沙窗口避开通航高峰，生态下泄优先；不替代正式调度令"
			}
		case "hydro/reservoir":
			x["archiveCode"] = r.Code
			x["mapRef"] = fmt.Sprintf("档案定位 %.5f, %.5f", r.Lng, r.Lat)
			x["inspection"] = []string{"今日已巡", "巡查待复核", "隐患跟踪中"}[i%3]
			x["inspectionAt"] = at.Add(-time.Duration(i+1) * time.Hour).Format(time.RFC3339)
			x["fourAll"] = "全覆盖：已建档；全要素：待复核；全过程：留痕；全周期：跟踪"
			x["fourManage"] = "管工程：巡检；管运行：监视；管安全：复核；管责任：到岗"
			x["sixInOne"] = "责任体系 / 工程档案 / 监测预警 / 巡查养护 / 应急预案 / 监督评价"
			x["archiveNote"] = "四全四管、六位一体为演示总览壳，术语待主管部门口径映射"
			x["fileLink"] = "/biz/equip/ledger?code=" + r.Code
		}
		items = append(items, x)
	}
	baseCols := [][2]string{{"name", "对象"}}
	add := func(key, title string, cols [][2]string, data []gin.H) {
		groups = append(groups, p5bGroup(key, title, append(append([][2]string{}, baseCols...), cols...), data))
	}
	switch domain + "/" + topic {
	case "drainage/network":
		add("model", "N09 · 设计雨水力情景", [][2]string{{"node", "溢流节点"}, {"rainMm", "设计雨 mm"}, {"depthM", "积水 m"}, {"overflowM3", "溢流 m³"}}, items)
		add("maintenance", "N10 · 管网养护", [][2]string{{"planKm", "计划 km"}, {"doneKm", "完成 km"}, {"completionPct", "完成率 %"}, {"siltM3", "淤泥 m³"}}, items)
		kpis = []gin.H{p5bMetric("计划里程", p5bSum(items, "planKm"), "km"), p5bMetric("完成里程", p5bSum(items, "doneKm"), "km"), p5bMetric("养护完成率", p5bRate(p5bSum(items, "doneKm"), p5bSum(items, "planKm")), "%"), p5bMetric("淤泥量", p5bSum(items, "siltM3"), "m³")}
		note += " 设计雨为简化演示情景，非经校准水动力模型；溢流节点与深度仅用于对比。"
	case "drainage/pump":
		add("security", "B07 · 无人值守安防", [][2]string{{"videoOnline", "视频在线"}, {"videoTotal", "视频总数"}, {"doorAlarm", "门禁告警"}}, items)
		add("prefab", "B08 · 一体化预制泵站", [][2]string{{"online", "在线"}, {"fault", "故障"}, {"cleanCycleDays", "清渣周期 天"}, {"daysSinceClean", "距清渣 天"}, {"status", "状态"}}, items)
		kpis = []gin.H{p5bMetric("视频在线率", p5bRate(p5bSum(items, "videoOnline"), p5bSum(items, "videoTotal")), "%"), p5bMetric("门禁告警", p5bCount(items, "doorAlarm"), "处"), p5bMetric("预制泵站在线率", p5bRate(float64(p5bCount(items, "online")), float64(len(items))), "%"), p5bMetric("故障", p5bCount(items, "fault"), "座")}
	case "drainage/household":
		add("clean", "H04 · 清掏超期", [][2]string{{"facility", "设施"}, {"cleanCycleDays", "周期 天"}, {"daysSinceClean", "距清掏 天"}, {"overdue", "超期"}}, items)
		deviations := append([]gin.H{}, items...)
		sort.Slice(deviations, func(i, j int) bool {
			return math.Abs(deviations[i]["deviationPct"].(float64)) > math.Abs(deviations[j]["deviationPct"].(float64))
		})
		add("deviation", "H05 / X05 · 核定偏差榜", [][2]string{{"waterM3", "用水 m³/d"}, {"coefficient", "核定系数"}, {"assessedM3", "核定 m³/d"}, {"measuredM3", "实测演示 m³/d"}, {"deviationPct", "偏差 %"}}, deviations)
		credits := append([]gin.H{}, items...)
		sort.Slice(credits, func(i, j int) bool { return credits[i]["credit"].(float64) > credits[j]["credit"].(float64) })
		add("credit", "H06 / X06 · 信用画像排行", [][2]string{{"credit", "画像分"}, {"creditRule", "计算说明"}}, credits)
		kpis = []gin.H{p5bMetric("清掏超期", p5bCount(items, "overdue"), "户"), p5bMetric("核定排水量", p5bSum(items, "assessedM3"), "m³/d"), p5bMetric("实测演示量", p5bSum(items, "measuredM3"), "m³/d")}
		link = "/biz/archive/household"
		note += " 核定=用水×0.8；偏差=(实测演示−核定)/核定。信用分仅作画像演示。"
	case "drainage/outfall":
		add("ecology", "O07 · 生态补水效果", [][2]string{{"replenishM3", "再生水补水 m³/d"}, {"doBefore", "补前 DO mg/L"}, {"doAfter", "补后 DO mg/L"}, {"nhBefore", "补前氨氮 mg/L"}, {"nhAfter", "补后氨氮 mg/L"}}, items)
		add("patrol", "O08 · 巡查问题热力", [][2]string{{"issues", "问题数"}, {"overdue", "逾期数"}}, items)
		kpis = []gin.H{p5bMetric("再生水补水", p5bSum(items, "replenishM3"), "m³/d"), p5bMetric("巡查问题", p5bSum(items, "issues"), "件"), p5bMetric("逾期", p5bSum(items, "overdue"), "件")}
		link = "/biz/safety/hazards"
		lines = []gin.H{{"key": "doBefore", "name": "补前 DO", "axis": 0}, {"key": "doAfter", "name": "补后 DO", "axis": 0}, {"key": "nhBefore", "name": "补前氨氮", "axis": 1}, {"key": "nhAfter", "name": "补后氨氮", "axis": 1}}
		if len(rows) > 0 {
			for h := 23; h >= 0; h-- {
				t := at.Add(-time.Duration(h) * time.Hour)
				w := p5bWave(rows[0].ID, t)
				series = append(series, gin.H{"ts": t.Format(time.RFC3339), "doBefore": p5bRound(3 + w), "doAfter": p5bRound(4.5 + w), "nhBefore": p5bRound(.8 + w*.3), "nhAfter": p5bRound(.35 + w*.2)})
			}
		}
		note += " 双轴曲线对应所选河段，补前/后为同时间窗对照演示，不推断因果。"
	case "drainage/flood":
		add("review", "F08 / X07 · 场次复盘", [][2]string{{"date", "场次日期"}, {"rainMm", "雨量 mm"}, {"maxDepthM", "最大积水 m"}, {"pumpHours", "开泵 h"}, {"overflowM3", "溢流 m³"}}, items)
		maxDepth := 0.0
		for _, x := range items {
			maxDepth = math.Max(maxDepth, x["maxDepthM"].(float64))
		}
		kpis = []gin.H{p5bMetric("场次雨量", p5bSum(items, "rainMm"), "mm"), p5bMetric("最大积水", maxDepth, "m"), p5bMetric("开泵时长", p5bSum(items, "pumpHours"), "h"), p5bMetric("溢流汇总", p5bSum(items, "overflowM3"), "m³")}
		link = "/biz/report/daily"
		if len(rows) > 0 {
			link += "?p5Event=" + rows[0].Code
		}
		note += " 历史场次按档案日期计算，不随当前时间漂移；报告在业务系统查看。"
	case "supply/secondary":
		add("security", "S12 · 二供无人值守安防", [][2]string{{"doorOnline", "门禁在线"}, {"waterOnline", "水浸在线"}, {"smokeOnline", "烟感在线"}, {"alarm", "告警"}, {"alarmPoint", "告警点"}}, items)
		for _, a := range [][2]string{{"doorOnline", "门禁"}, {"waterOnline", "水浸"}, {"smokeOnline", "烟感"}} {
			kpis = append(kpis, p5bMetric(a[1]+"在线率", p5bRate(float64(p5bCount(items, a[0])), float64(len(items))), "%"))
		}
	case "supply/quality":
		add("complaints", "S13 · 水质投诉与低余氯对照", [][2]string{{"households", "户数"}, {"complaints", "投诉数"}, {"per10k", "投诉 / 万户"}, {"chlorine", "余氯 mg/L"}, {"lowChlorine", "低余氯"}}, items)
		kpis = []gin.H{p5bMetric("投诉数", p5bSum(items, "complaints"), "件"), p5bMetric("投诉密度", p5bRound(p5bSum(items, "complaints")/math.Max(1, p5bSum(items, "households"))*10000), "件/万户"), p5bMetric("低余氯区", p5bCount(items, "lowChlorine"), "处")}
		note += " 低余氯演示阈值为 0.05 mg/L；空间对照不代表投诉原因。"
	case "supply/overview":
		add("safety", "X57 · 消火栓 / 表务 / 报警安全", [][2]string{{"hydrants", "消火栓"}, {"hydrantFaults", "故障栓"}, {"zeroMeters", "零度表"}, {"meterTotal", "表总数"}, {"alarms", "报警数"}, {"safety", "安全态势"}}, items)
		kpis = []gin.H{p5bMetric("消火栓", p5bSum(items, "hydrants"), "座"), p5bMetric("零度表", p5bSum(items, "zeroMeters"), "只"), p5bMetric("报警", p5bSum(items, "alarms"), "条")}
	case "supply/source":
		add("process", "X57 · 加药 / 反冲洗 / 排泥 / 矾花", [][2]string{{"doseMgL", "加药 mg/L"}, {"backwashMin", "反冲洗 min"}, {"sludgeM3", "排泥 m³/d"}, {"flocScore", "矾花评分"}, {"floc", "矾花摘要"}}, items)
	case "supply/leak":
		add("health", "X57 · 管龄材质与水泵健康", [][2]string{{"ageYears", "管龄 年"}, {"material", "材质"}, {"pipeHealth", "管道健康分"}, {"pumpHealth", "水泵健康分"}, {"vibrationMmS", "振动 mm/s"}, {"maintenance", "养护摘要"}}, items)
	case "supply/dispatch":
		add("business", "X57 · 用水大户与经营效益", [][2]string{{"waterM3", "用水 m³/d"}, {"revenueWan", "收入 万元/d"}, {"costWan", "成本 万元/d"}, {"benefitWan", "效益 万元/d"}}, items)
		add("hotline", "X57 · 热线与舆情", [][2]string{{"hotline", "热线件数"}, {"sentiment", "舆情摘要"}}, items)
		kpis = []gin.H{p5bMetric("大户用水", p5bSum(items, "waterM3"), "m³/d"), p5bMetric("经营效益", p5bSum(items, "benefitWan"), "万元/d"), p5bMetric("热线", p5bSum(items, "hotline"), "件")}
		note += " 演示收入按3.2元/m³、成本按2.1元/m³计算，无计费或财务效力。"
	case "hydro/project":
		add("closure", "Y11 / X55 · 四乱、河长与视觉闭环", [][2]string{{"kind", "问题类别"}, {"status", "闭环状态"}, {"overdue", "逾期"}, {"owner", "责任单位"}, {"closure", "流程"}}, items)
		add("documents", "X55 · 会商文书只读清单", [][2]string{{"document", "文书编号"}, {"documentSummary", "文书摘要"}, {"status", "当前阶段"}}, items)
		kpis = []gin.H{p5bMetric("问题总量", len(items), "件"), p5bMetric("逾期", p5bCount(items, "overdue"), "件")}
		link = "/biz/safety/hazards"
	case "hydro/flood":
		subsets := map[string][]gin.H{"allocation": {}, "irrigation": {}, "sediment": {}}
		for _, x := range items {
			key := x["kind"].(string)
			subsets[key] = append(subsets[key], x)
		}
		materialStats, materialRows, err := h.p5bHydroMaterialSummary(ids, at)
		if err != nil {
			resp.Fail(c, 500, "防汛物资业务记录读取失败")
			return
		}
		subsets["allocation"] = materialRows
		add("allocation", "Y12 · 防汛物资业务态势", [][2]string{{"requestCount", "业务申请"}, {"awaitingInbound", "已批准待入库"}, {"arrived", "已到位入库"}, {"outbound", "出库领用"}, {"latestEventAt", "最近业务记录"}}, subsets["allocation"])
		var irrMetrics t29p5hCanal
		hasIrr := false
		if demoRows := subsets["irrigation"]; len(demoRows) > 0 {
			hasIrr = true
			irrMetrics = h.t29p5hCanalMetrics(ids, demoRows, time.Now().UTC())
			if row := t29p5hIrrigationRow(demoRows, irrMetrics); row != nil {
				subsets["irrigation"] = []gin.H{row}
			} else {
				subsets["irrigation"] = []gin.H{}
			}
		}
		add("irrigation", "X52 · 来水—需水—配水与渠系联调", [][2]string{{"incoming", "来水 m³/s"}, {"demand", "需水 m³/s"}, {"allocated", "配水 m³/s"}, {"gap", "缺口 m³/s"}, {"channel", "渠系"}, {"schedule", "联调方案"}}, subsets["irrigation"])
		add("agriculture", "X52 · 墒情、遥感、资源费与渡槽", [][2]string{{"moisturePct", "相对墒情 %"}, {"crop", "作物"}, {"ndvi", "遥感 NDVI"}, {"feeWan", "资源费 万元/d"}, {"aqueduct", "渡槽"}}, subsets["irrigation"])
		add("sediment", "X53 · 泥沙调度与航运约束", [][2]string{{"sedimentKgM3", "含沙 kg/m³"}, {"flowM3s", "流量 m³/s"}, {"draftM", "通航水深 m"}, {"minDraftM", "水深约束 m"}, {"navigation", "通航受限"}, {"constraint", "调度约束"}}, subsets["sediment"])
		if len(subsets["allocation"]) > 0 {
			kpis = append(kpis, p5bMetric("防汛物资业务记录", materialStats["recordCount"], "条", materialStats["provenance"].(gin.H)))
		}
		if hasIrr {
			kpis = append(kpis,
				t29p5hKPI("来水", irrMetrics.Incoming, "m³/s"),
				t29p5hKPI("需水", irrMetrics.Demand, "m³/s"),
				t29p5hKPI("配水", irrMetrics.Allocated, "m³/s"),
				t29p5hKPI("墒情", irrMetrics.Moisture, "%"),
				t29p5hKPI("NDVI", irrMetrics.NDVI, ""),
				t29p5hKPI("水资源费", irrMetrics.Fee, "万元/d"),
			)
		}

		businessLinks = map[string]string{"allocation": "/biz/material/stock", "irrigation": "/biz", "agriculture": "/biz", "sediment": "/biz"}
		link = "/biz/material/stock"
		note += " 灌区来水、需水、墒情只认渠系计量（iot_point_latest 中 source=mqtt、q=0、recv_ts 未超过 15 分钟）；没有计量则这些 KPI 为空并标缺测，不用公式、比例或常量回填。配水与缺口仅当来水、需水都是实测时才计算，否则缺测。NDVI 与水资源费没有计量或业务来源时缺测。物资态势只统计 PlantIDs 范围内明确关联防汛/抢险的非初始化业务记录；现有物资表没有单独运输节点，已批准待入库不代表已发运，详细台账留在 /biz。"
	case "hydro/reservoir":
		add("archive", "X54 · 一库一档一图一码", [][2]string{{"archiveCode", "完整档案码"}, {"mapRef", "档案图定位"}, {"inspection", "巡查状态"}, {"inspectionAt", "最近巡查"}}, items)
		add("management", "X54 · 四全四管 / 六位一体", [][2]string{{"fourAll", "四全"}, {"fourManage", "四管"}, {"sixInOne", "六位一体"}, {"archiveNote", "口径"}}, items)
		kpis = []gin.H{p5bMetric("已建档水库", len(items), "座"), p5bMetric("档案码", len(items), "个")}
		note += " 档案关联现有水库 ID；演示档案码不是主管部门正式编码。"
	}
	resp.OK(c, gin.H{"caliber": p5bCaliber, "readOnly": true, "persisted": false, "at": at.Format(time.RFC3339), "period": period, "selectedObjectId": selected, "groups": groups, "kpis": kpis, "options": options, "series": series, "lines": lines, "note": note, "businessLink": link, "businessLinks": businessLinks})
}

// 渠系计量只读 iot_point_latest。点编码：
// canal.incoming / canal.demand / canal.moisture 为厂站合计；
// canal.incoming.<档案编码或目录ID> 等同名后缀为单条渠系。
// 同一指标同时有合计和分渠时只加总（墒情取平均）分渠，避免重复计入。
const t29p5hLatestTable = "iot_point_latest"
const t29p5hStaleAfter = 15 * time.Minute

const (
	t29p5hCodeIncoming = "canal.incoming"
	t29p5hCodeDemand   = "canal.demand"
	t29p5hCodeMoisture = "canal.moisture"
)

type t29p5hMetric struct {
	Value     *float64
	AsOf      *time.Time
	Source    string
	IsDemo    bool
	Quality   string
	Reference string
}

type t29p5hCanal struct {
	Incoming  t29p5hMetric
	Demand    t29p5hMetric
	Moisture  t29p5hMetric
	Allocated t29p5hMetric
	Gap       t29p5hMetric
	NDVI      t29p5hMetric
	Fee       t29p5hMetric
}

type t29p5hClock struct {
	Time  time.Time
	Valid bool
}

func (c *t29p5hClock) Value() (driver.Value, error) {
	if c == nil || !c.Valid {
		return nil, nil
	}
	return c.Time, nil
}

func (c *t29p5hClock) Scan(src any) error {
	c.Time = time.Time{}
	c.Valid = false
	switch v := src.(type) {
	case nil:
	case time.Time:
		if !v.IsZero() {
			c.Time = v.UTC()
			c.Valid = true
		}
	case string:
		c.parse(v)
	case []byte:
		c.parse(string(v))
	}
	return nil
}

func (c *t29p5hClock) parse(raw string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, s); err == nil {
			c.Time = parsed.UTC()
			c.Valid = true
			return
		}
	}
}

type t29p5hValue struct {
	V     float64
	Valid bool
}

func (v *t29p5hValue) Value() (driver.Value, error) {
	if v == nil || !v.Valid {
		return nil, nil
	}
	return v.V, nil
}

func (v *t29p5hValue) Scan(src any) error {
	v.V = 0
	v.Valid = false
	switch n := src.(type) {
	case nil:
	case float64:
		v.V, v.Valid = n, true
	case float32:
		v.V, v.Valid = float64(n), true
	case int64:
		v.V, v.Valid = float64(n), true
	case int:
		v.V, v.Valid = float64(n), true
	case []byte:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(string(n)), 64)
		if err == nil {
			v.V, v.Valid = parsed, true
		}
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err == nil {
			v.V, v.Valid = parsed, true
		}
	}
	return nil
}

type t29p5hLatestRow struct {
	PointCode string      `gorm:"column:point_code"`
	Value     t29p5hValue `gorm:"column:value"`
	Q         int64       `gorm:"column:q"`
	RecvTS    t29p5hClock `gorm:"column:recv_ts"`
	DevTS     t29p5hClock `gorm:"column:dev_ts"`
	Source    string      `gorm:"column:source"`
	PlantID   int64       `gorm:"column:plant_id"`
}

type t29p5hHit struct {
	Value     float64
	AsOf      time.Time
	Component bool
}

func t29p5hMissing(reference string) t29p5hMetric {
	return t29p5hMetric{Source: "missing", IsDemo: false, Quality: "缺测", Reference: reference}
}

func t29p5hMeasured(value float64, asOf time.Time, quality, reference string) t29p5hMetric {
	v := p5bRound(value)
	stamp := asOf.UTC()
	return t29p5hMetric{Value: &v, AsOf: &stamp, Source: "measured", IsDemo: false, Quality: quality, Reference: reference}
}

func t29p5hProvenance(m t29p5hMetric) gin.H {
	out := gin.H{
		"source": m.Source, "quality": m.Quality, "reference": m.Reference,
		"isDemo": m.IsDemo, "asOf": nil, "observedAt": nil,
	}
	if m.AsOf != nil {
		text := m.AsOf.UTC().Format(time.RFC3339)
		out["asOf"] = text
		out["observedAt"] = text
	}
	return out
}

func t29p5hKPI(label string, m t29p5hMetric, unit string) gin.H {
	var value any
	if m.Value != nil {
		value = *m.Value
	}
	metric := p5bMetric(label, value, unit, t29p5hProvenance(m))
	metric["source"] = m.Source
	metric["isDemo"] = m.IsDemo
	if m.AsOf != nil {
		metric["asOf"] = m.AsOf.UTC().Format(time.RFC3339)
	} else {
		metric["asOf"] = nil
	}
	return metric
}

func t29p5hAllowedSuffixes(rows []gin.H) map[string]struct{} {
	out := map[string]struct{}{}
	for _, row := range rows {
		if code, ok := row["code"].(string); ok && code != "" {
			out[code] = struct{}{}
		}
		switch id := row["id"].(type) {
		case uint:
			if id > 0 {
				out[strconv.FormatUint(uint64(id), 10)] = struct{}{}
			}
		case int:
			if id > 0 {
				out[strconv.Itoa(id)] = struct{}{}
			}
		case int64:
			if id > 0 {
				out[strconv.FormatInt(id, 10)] = struct{}{}
			}
		case float64:
			if id > 0 {
				out[strconv.FormatInt(int64(id), 10)] = struct{}{}
			}
		}
	}
	return out
}

func t29p5hSplitCode(code, root string, allowed map[string]struct{}) (ok, component bool) {
	if code == root {
		return true, false
	}
	prefix := root + "."
	if !strings.HasPrefix(code, prefix) {
		return false, false
	}
	suffix := code[len(prefix):]
	if suffix == "" || strings.Contains(suffix, ".") {
		return false, false
	}
	if _, hit := allowed[suffix]; !hit {
		return false, false
	}
	return true, true
}

func t29p5hReduce(hits []t29p5hHit, average bool, quality, reference string) t29p5hMetric {
	hasComponent := false
	for _, hit := range hits {
		if hit.Component {
			hasComponent = true
			break
		}
	}
	chosen := make([]t29p5hHit, 0, len(hits))
	for _, hit := range hits {
		if hit.Component == hasComponent {
			chosen = append(chosen, hit)
		}
	}
	if len(chosen) == 0 {
		return t29p5hMissing(reference)
	}
	sum := 0.0
	asOf := chosen[0].AsOf
	for _, hit := range chosen {
		sum += hit.Value
		if hit.AsOf.Before(asOf) {
			asOf = hit.AsOf
		}
	}
	if average {
		sum /= float64(len(chosen))
	}
	return t29p5hMeasured(sum, asOf, quality, reference)
}

func t29p5hDeriveBalance(in, dem t29p5hMetric) (t29p5hMetric, t29p5hMetric) {
	ref := "无渠系来水或需水计量，不估算配水"
	if in.Value == nil || dem.Value == nil || in.Source != "measured" || dem.Source != "measured" {
		return t29p5hMissing(ref), t29p5hMissing(ref)
	}
	alloc := *in.Value
	if *dem.Value < alloc {
		alloc = *dem.Value
	}
	gap := p5bRound(*dem.Value - alloc)
	asOf := in.AsOf
	if dem.AsOf != nil && (asOf == nil || dem.AsOf.Before(*asOf)) {
		asOf = dem.AsOf
	}
	stamp := time.Time{}
	if asOf != nil {
		stamp = *asOf
	}
	allocMetric := t29p5hMetric{
		Value: &alloc, AsOf: nil, Source: "estimated", IsDemo: false,
		Quality: "实测来水与需水的较小值，不是独立计量点", Reference: "iot_point_latest",
	}
	gapMetric := t29p5hMetric{
		Value: &gap, AsOf: nil, Source: "estimated", IsDemo: false,
		Quality: "实测需水减配水，不是独立计量点", Reference: "iot_point_latest",
	}
	if asOf != nil {
		allocMetric.AsOf = &stamp
		gapStamp := stamp
		gapMetric.AsOf = &gapStamp
	}
	return allocMetric, gapMetric
}

// t29p5hCanalMetrics 只读渠系最新值。表不存在或查询失败时按缺测返回，不把错误抛成 500。
func (h *H) t29p5hCanalMetrics(plantIDs []uint, catalogs []gin.H, now time.Time) t29p5hCanal {
	ref := "无渠系计量"
	out := t29p5hCanal{
		Incoming: t29p5hMissing(ref), Demand: t29p5hMissing(ref), Moisture: t29p5hMissing(ref),
		NDVI: t29p5hMissing("无遥感计量"), Fee: t29p5hMissing("无水资源费计量或业务来源"),
	}
	out.Allocated, out.Gap = t29p5hDeriveBalance(out.Incoming, out.Demand)
	if h == nil || h.DB == nil || len(plantIDs) == 0 || len(catalogs) == 0 {
		return out
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !h.DB.Migrator().HasTable(t29p5hLatestTable) {
		return out
	}
	var rows []t29p5hLatestRow
	err := h.DB.Raw(`
		SELECT point_code, value, q, recv_ts, dev_ts, source, plant_id
		FROM iot_point_latest
		WHERE plant_id IN ?
		  AND (
		    point_code IN (?, ?, ?)
		    OR point_code LIKE ?
		    OR point_code LIKE ?
		    OR point_code LIKE ?
		  )`,
		plantIDs,
		t29p5hCodeIncoming, t29p5hCodeDemand, t29p5hCodeMoisture,
		t29p5hCodeIncoming+".%", t29p5hCodeDemand+".%", t29p5hCodeMoisture+".%",
	).Scan(&rows).Error
	if err != nil {
		return out
	}
	allowed := t29p5hAllowedSuffixes(catalogs)
	plants := map[int64]struct{}{}
	for _, id := range plantIDs {
		plants[int64(id)] = struct{}{}
	}
	incoming, demand, moisture := []t29p5hHit{}, []t29p5hHit{}, []t29p5hHit{}
	for _, row := range rows {
		if _, ok := plants[row.PlantID]; !ok {
			continue
		}
		if !row.Value.Valid || row.Q != 0 || strings.TrimSpace(row.Source) != "mqtt" || !row.RecvTS.Valid {
			continue
		}
		if now.Sub(row.RecvTS.Time) > t29p5hStaleAfter {
			continue
		}
		asOf := row.RecvTS.Time
		if row.DevTS.Valid {
			asOf = row.DevTS.Time
		}
		code := strings.TrimSpace(row.PointCode)
		hit := func(component bool) t29p5hHit {
			return t29p5hHit{Value: row.Value.V, AsOf: asOf, Component: component}
		}
		if ok, component := t29p5hSplitCode(code, t29p5hCodeIncoming, allowed); ok {
			incoming = append(incoming, hit(component))
			continue
		}
		if ok, component := t29p5hSplitCode(code, t29p5hCodeDemand, allowed); ok {
			demand = append(demand, hit(component))
			continue
		}
		if ok, component := t29p5hSplitCode(code, t29p5hCodeMoisture, allowed); ok {
			moisture = append(moisture, hit(component))
		}
	}
	meterRef := "iot_point_latest"
	out.Incoming = t29p5hReduce(incoming, false, "渠系来水计量", meterRef)
	out.Demand = t29p5hReduce(demand, false, "渠系需水计量", meterRef)
	out.Moisture = t29p5hReduce(moisture, true, "渠系墒情计量", meterRef)
	out.Allocated, out.Gap = t29p5hDeriveBalance(out.Incoming, out.Demand)
	return out
}

func t29p5hPlantIDs(rows []gin.H) []uint {
	seen := map[uint]bool{}
	out := []uint{}
	for _, row := range rows {
		var pid uint
		switch v := row["plantId"].(type) {
		case uint:
			pid = v
		case int:
			if v > 0 {
				pid = uint(v)
			}
		case int64:
			if v > 0 {
				pid = uint(v)
			}
		case float64:
			if v > 0 {
				pid = uint(v)
			}
		}
		if pid == 0 || seen[pid] {
			continue
		}
		seen[pid] = true
		out = append(out, pid)
	}
	return out
}

func t29p5hPut(row gin.H, key string, m t29p5hMetric) {
	if m.Value == nil {
		row[key] = nil
		return
	}
	row[key] = *m.Value
}

// t29p5hIrrigationRow 仅在来水和需水都是实测时返回明细，配水等于二者较小值。
// 只有墒情、或完全缺测时不放明细行，避免空配水被当成 0。
func t29p5hIrrigationRow(catalogs []gin.H, metrics t29p5hCanal) gin.H {
	if metrics.Incoming.Value == nil || metrics.Demand.Value == nil {
		return nil
	}
	row := gin.H{
		"id": "irrigation-summary", "name": "灌区综合态势",
		"channel": "渠系计量", "schedule": "按实测来水与需水取较小值",
		"crop": "未接入农业业务", "aqueduct": "未接入渡槽巡查台账",
		"ndvi": nil, "feeWan": nil, "isDemo": false,
	}
	t29p5hPut(row, "incoming", metrics.Incoming)
	t29p5hPut(row, "demand", metrics.Demand)
	t29p5hPut(row, "allocated", metrics.Allocated)
	t29p5hPut(row, "gap", metrics.Gap)
	t29p5hPut(row, "moisturePct", metrics.Moisture)
	row["provenance"] = gin.H{
		"incoming":    t29p5hProvenance(metrics.Incoming),
		"demand":      t29p5hProvenance(metrics.Demand),
		"allocated":   t29p5hProvenance(metrics.Allocated),
		"gap":         t29p5hProvenance(metrics.Gap),
		"moisturePct": t29p5hProvenance(metrics.Moisture),
		"ndvi":        t29p5hProvenance(metrics.NDVI),
		"feeWan":      t29p5hProvenance(metrics.Fee),
	}
	if ids := t29p5hPlantIDs(catalogs); len(ids) > 0 {
		row["plantId"] = ids[0]
		row["plantIds"] = ids
	}
	return row
}
