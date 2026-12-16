package handler

import (
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/bizline/overview", h.t29b01BizlineOverview)
		a.GET("/bizline/scenarios", h.t29b01BizlineScenarios)
	})
}

type t29b01BizlineTableRef struct {
	model          any
	table          string
	scopeColumn    string
	activeStatuses []string
}

type t29b01BizlineStageDef struct {
	key            string
	line           string
	name           string
	route          string
	refs           []t29b01BizlineTableRef
	metricCodes    []string
	monitorTargets []string
	dataNote       string
}

type t29b01BizlineStage struct {
	Key                    string                `json:"key"`
	Line                   string                `json:"line"`
	Name                   string                `json:"name"`
	Route                  string                `json:"route"`
	Status                 string                `json:"status"`
	Source                 string                `json:"source"`
	IsDemo                 bool                  `json:"isDemo"`
	AsOf                   *time.Time            `json:"asOf"`
	RecordCount            *int64                `json:"recordCount"`
	RecordCountMeta        t29b01BizlineDataMeta `json:"recordCountMeta"`
	RecordsByTable         map[string]int64      `json:"recordsByTable"`
	RecordsByTableMeta     t29b01BizlineDataMeta `json:"recordsByTableMeta"`
	ActiveCount            *int64                `json:"activeCount"`
	ActiveCountMeta        t29b01BizlineDataMeta `json:"activeCountMeta"`
	RecentSampleCount      *int64                `json:"recentSampleCount"`
	LatestSampleAt         *time.Time            `json:"latestSampleAt"`
	UnverifiedSampleCount  *int64                `json:"unverifiedSampleCount"`
	UnverifiedSampleSource string                `json:"unverifiedSampleSource"`
	UnverifiedSampleIsDemo bool                  `json:"unverifiedSampleIsDemo"`
	UnverifiedSampleAsOf   *time.Time            `json:"unverifiedSampleAsOf"`
	Tables                 []string              `json:"tables"`
	SampleSources          []string              `json:"sampleSources"`
	DataNote               string                `json:"dataNote"`
}

type t29b01BizlineEventLinkage struct {
	Status                        string `json:"status"`
	AlarmCount                    *int64 `json:"alarmCount,omitempty"`
	WorkOrderCount                *int64 `json:"workOrderCount,omitempty"`
	LinkedWorkOrderCount          *int64 `json:"linkedWorkOrderCount,omitempty"`
	UnlinkedWorkOrderCount        *int64 `json:"unlinkedWorkOrderCount,omitempty"`
	WorkOrdersWithoutAlarmIDCount *int64 `json:"workOrdersWithoutAlarmIdCount,omitempty"`
	InvalidAlarmReferenceCount    *int64 `json:"invalidAlarmReferenceCount,omitempty"`
	AssociationRule               string `json:"associationRule"`
	DataNote                      string `json:"dataNote,omitempty"`
}

type t29b01BizlineDataMeta struct {
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
}

type t29b01BizlineSampleSummary struct {
	measuredCount   int64
	measuredAsOf    time.Time
	measuredMissing bool
	demoCount       int64
	demoAsOf        time.Time
	demoAvailable   bool
	tables          []string
	sources         []string
}

type t29b01BizlineLatestRow struct {
	PointID   uint
	RecvTS    time.Time
	SampleSec int
}

var t29b01BizlinePhysicalDefs = []t29b01BizlineStageDef{
	{key: "source", line: "physical", name: "水源与水库", route: "/hydro/reservoir", refs: []t29b01BizlineTableRef{{&HydReservoir{}, "hyd_reservoirs", "plant_id", nil}, {&SupSource{}, "sup_sources", "plant_id", nil}}, monitorTargets: []string{"source", "reservoir"}, dataNote: "水源/水库字段是资产台账或扩展演示值；仅新鲜监测读数可显示为有近期样本，设备来源仍需现场核验。"},
	{key: "raw", line: "physical", name: "取水与原水干管", route: "/supply/raw", refs: []t29b01BizlineTableRef{{&SupRawPump{}, "sup_raw_pumps", "plant_id", []string{"fault"}}, {&SupRawPipe{}, "sup_raw_pipes", "plant_id", []string{"warn"}}}, monitorTargets: []string{"raw", "source"}, dataNote: "管泵台账状态不等同设备回执；原水实体关联仍有缺口。"},
	{key: "treatment", line: "physical", name: "净水厂制水", route: "/supply/source", refs: []t29b01BizlineTableRef{{&SupPlant{}, "sup_plants", "plant_id", nil}, {&SupPlantProcess{}, "sup_plant_processes", "plant_id", nil}}, monitorTargets: []string{"plant", "process"}, dataNote: "工艺基数和扩展字段可能是种子；不代表实时 SCADA。"},
	{key: "distribution", line: "physical", name: "供水管网与 DMA", route: "/supply/leak", refs: []t29b01BizlineTableRef{{&SupPipe{}, "sup_pipes", "plant_id", nil}, {&SupDma{}, "sup_dmas", "plant_id", nil}, {&SupPumphouse{}, "sup_pumphouses", "plant_id", []string{"fault", "offline"}}}, monitorTargets: []string{"pipe", "dma", "pumphouse"}, dataNote: "供水管网和分区按台账汇总；在线状态必须结合近期测点，不能把台账状态当实时。"},
	{key: "users", line: "physical", name: "用户用水与排水户", route: "/biz/archive/household", refs: []t29b01BizlineTableRef{{&SupDma{}, "sup_dmas", "plant_id", nil}, {&model.Household{}, "households", "plant_id", nil}}, dataNote: "供水 DMA 与排水户按各自表分开列数；排水户不是供水用户主数据。"},
	{key: "drainage", line: "physical", name: "排水管网", route: "/drainage/network", refs: []t29b01BizlineTableRef{{&model.DrainZone{}, "drain_zones", "plant_id", nil}, {&model.PipeSegment{}, "pipe_segments", "plant_id", nil}}, monitorTargets: []string{"manhole", "pipe"}, dataNote: "管段拓扑来自台账；DMA 与纳污区缺统一映射，图上的跨域顺序不代表已核验物理连通。"},
	{key: "pump", line: "physical", name: "泵站与调蓄", route: "/drainage/dispatch", refs: []t29b01BizlineTableRef{{&model.PumpStation{}, "pump_stations", "plant_id", []string{"fault", "offline", "abnormal"}}}, monitorTargets: []string{"pump", "storage"}, dataNote: "泵站状态来自设备/站点记录；缺少逐台 SCADA 回执时不推断运行泵数。"},
	{key: "wwtp", line: "physical", name: "污水处理厂", route: "/wwtp/twin", refs: []t29b01BizlineTableRef{{&model.Plant{}, "plants", "id", nil}}, metricCodes: []string{"inflow", "cod_in", "nh3_in", "tn_in", "tp_in", "cod_out", "nh3_out", "tn_out", "tp_out"}, dataNote: "metric_points 是已存时序，可能含启动种子或聚合值；缺段估算不当作沿程实测，现场来源未验证。"},
	{key: "outfall", line: "physical", name: "尾水排放", route: "/drainage/outfall", refs: []t29b01BizlineTableRef{{&model.Outfall{}, "outfalls", "plant_id", []string{"abnormal", "fault"}}}, monitorTargets: []string{"outfall"}, dataNote: "尾水排口、雨水口与 CSO 口径需区分；排口到河道断面外键覆盖待核验。"},
	{key: "reuse", line: "physical", name: "再生回用", route: "/wwtp/quality", dataNote: "没有独立完整回用计量链，显示未接入；不补零、不估收益。"},
	{key: "river", line: "physical", name: "河道受纳水体", route: "/hydro/levee", refs: []t29b01BizlineTableRef{{&DrRiverSection{}, "dr_river_sections", "plant_id", nil}, {&HydLevee{}, "hyd_levees", "plant_id", nil}}, monitorTargets: []string{"river"}, dataNote: "断面和堤段是资产台账；排口到河道的关联关系覆盖仍需核验。"},
}

var t29b01BizlineOpsDefs = []t29b01BizlineStageDef{
	{key: "monitoring", line: "ops", name: "物联网监测", route: "/biz/iot/overview", refs: []t29b01BizlineTableRef{{&model.MonitorPoint{}, "monitor_points", "plant_id", nil}}, monitorTargets: []string{"manhole", "pump", "outfall", "river", "household", "waterlog"}, dataNote: "monitor_readings 不含质量码；近期样本不等于现场实时，须结合设备来源和质量链核验。"},
	{key: "alarm", line: "ops", name: "告警汇聚", route: "/biz/work/alarms", refs: []t29b01BizlineTableRef{{&model.Alarm{}, "alarms", "plant_id", []string{"open", "ack"}}, {&SupLeakOrder{}, "sup_leak_orders", "plant_id", []string{"pending", "confirmed", "repairing"}}, {&DrFloodLaunch{}, "dr_flood_launches", "plant_id", []string{"draft"}}}, dataNote: "当前没有跨域统一 event 表；告警、漏损单、预案启动是不同业务记录，不能按同厂自动拼成同一事件。"},
	{key: "analysis", line: "ops", name: "研判与预演", route: "/ai/ask", refs: []t29b01BizlineTableRef{{&model.Alarm{}, "alarms", "plant_id", []string{"open", "ack"}}}, dataNote: "AI 告警记录只能作为线索，不表示研判已完成；预演结果由对应模型接口产生。"},
	{key: "dispatch", line: "ops", name: "调度指令", route: "/drainage/dispatch", refs: []t29b01BizlineTableRef{{&SupDispatchOrder{}, "sup_dispatch_orders", "plant_id", []string{"draft", "issued", "executing"}}, {&DrDispatchOrder{}, "dr_dispatch_orders", "plant_id", []string{"draft", "issued", "executing"}}}, dataNote: "业务单据状态是人工流转记录，不等同设备 ACK；设备回执链尚未贯通。"},
	{key: "execution", line: "ops", name: "执行反馈", route: "/biz/order/workorders", refs: []t29b01BizlineTableRef{{&model.WorkOrder{}, "work_orders", "plant_id", []string{"draft", "pending", "processing", "review"}}, {&SupLeakOrder{}, "sup_leak_orders", "plant_id", []string{"pending", "confirmed", "repairing"}}}, dataNote: "work_orders.alarm_id 可验证告警与工单关系；供排水调度单到工单没有统一外键。"},
	{key: "review", line: "ops", name: "复盘与考核", route: "/cockpit/benchmark", refs: []t29b01BizlineTableRef{{&model.WorkOrder{}, "work_orders", "plant_id", []string{"done"}}, {&DrDispatchOrder{}, "dr_dispatch_orders", "plant_id", []string{"done"}}, {&SupDispatchOrder{}, "sup_dispatch_orders", "plant_id", []string{"done"}}}, dataNote: "完成工单/调度记录不等于完整场次复盘；影响窗口不代表实际设备执行窗口。"},
}

func (h *H) t29b01BizlineOverview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	now := time.Now()
	physical := t29b01BizlineBuildStages(h.DB, ids, now, t29b01BizlinePhysicalDefs)
	ops := t29b01BizlineBuildStages(h.DB, ids, now, t29b01BizlineOpsDefs)
	resp.OK(c, gin.H{
		"asOf": now, "scope": "mw.Get(c).PlantIDs", "scopePlantCount": len(ids),
		"sampleWindowMinutes": 15, "sampleWindowPolicy": "max(15 分钟, 3×物模型采集周期)", "physicalStages": physical, "opsStages": ops,
		"eventLinkage": t29b01BizlineEventLinkageSummary(h.DB, ids),
		"dataNote":     "统计只读既有表，缺表、无记录、只有台账和近期时序分开标示。种子/人工/设备来源按各节点说明；代码无法证明现场真实性。",
	})
}

func t29b01BizlineEventLinkageSummary(db *gorm.DB, plantIDs []uint) t29b01BizlineEventLinkage {
	result := t29b01BizlineEventLinkage{
		Status:          "unknown",
		AssociationRule: "仅按 work_orders.alarm_id 且工单与告警属于同一厂站计为关联；不按时间或厂站相同推断。",
	}
	if len(plantIDs) == 0 {
		result.Status = "scope_empty"
		result.DataNote = "当前没有授权厂站范围，无法统计告警与工单关联。"
		return result
	}
	if !db.Migrator().HasTable(&model.Alarm{}) || !db.Migrator().HasTable(&model.WorkOrder{}) {
		result.DataNote = "alarms 或 work_orders 表不可用，关联覆盖未知。"
		return result
	}

	var alarmCount, workOrderCount, linkedCount, withoutAlarmIDCount int64
	if err := db.Model(&model.Alarm{}).Where("plant_id IN ?", plantIDs).Count(&alarmCount).Error; err != nil {
		result.DataNote = "告警关联统计查询失败，覆盖未知。"
		return result
	}
	if err := db.Model(&model.WorkOrder{}).Where("plant_id IN ?", plantIDs).Count(&workOrderCount).Error; err != nil {
		result.DataNote = "工单关联统计查询失败，覆盖未知。"
		return result
	}
	if err := db.Model(&model.WorkOrder{}).Where("plant_id IN ? AND alarm_id = 0", plantIDs).Count(&withoutAlarmIDCount).Error; err != nil {
		result.DataNote = "未关联工单统计查询失败，覆盖未知。"
		return result
	}
	if err := db.Table("work_orders AS wo").
		Joins("JOIN alarms AS a ON a.id = wo.alarm_id AND a.plant_id = wo.plant_id").
		Where("wo.plant_id IN ?", plantIDs).
		Count(&linkedCount).Error; err != nil {
		result.DataNote = "显式关联工单统计查询失败，覆盖未知。"
		return result
	}
	if linkedCount > workOrderCount || withoutAlarmIDCount > workOrderCount-linkedCount {
		result.DataNote = "工单关联统计口径不一致，覆盖未知。"
		return result
	}

	unlinkedCount := workOrderCount - linkedCount
	invalidReferenceCount := unlinkedCount - withoutAlarmIDCount
	result.Status = "available"
	result.AlarmCount = &alarmCount
	result.WorkOrderCount = &workOrderCount
	result.LinkedWorkOrderCount = &linkedCount
	result.UnlinkedWorkOrderCount = &unlinkedCount
	result.WorkOrdersWithoutAlarmIDCount = &withoutAlarmIDCount
	result.InvalidAlarmReferenceCount = &invalidReferenceCount
	result.DataNote = "未关联数包括无 alarm_id 的独立工单，以及 alarm_id 无法匹配同厂站告警的工单；有效零值与缺失表分开表示。"
	return result
}

func t29b01BizlineBuildStages(db *gorm.DB, plantIDs []uint, now time.Time, defs []t29b01BizlineStageDef) []t29b01BizlineStage {
	stages := make([]t29b01BizlineStage, 0, len(defs))
	for _, def := range defs {
		stage := t29b01BizlineStage{Key: def.key, Line: def.line, Name: def.name, Route: def.route, Source: "missing", RecordCountMeta: t29b01BizlineDataMeta{Source: "missing"}, RecordsByTableMeta: t29b01BizlineDataMeta{Source: "missing"}, ActiveCountMeta: t29b01BizlineDataMeta{Source: "missing"}, UnverifiedSampleSource: "missing", Tables: []string{}, SampleSources: []string{}, DataNote: def.dataNote}
		if len(plantIDs) == 0 {
			stage.Status = "scope_empty"
			stage.DataNote = "当前 PlantIDs 为空，返回空统计。"
			stages = append(stages, stage)
			continue
		}
		var total, active int64
		recordsByTable := make(map[string]int64)
		available := 0
		queryFailed := false
		for _, ref := range def.refs {
			count, activeCount, exists, err := t29b01BizlineCountRef(db, plantIDs, ref)
			if err != nil {
				queryFailed = true
				continue
			}
			if !exists {
				continue
			}
			available++
			stage.Tables = append(stage.Tables, ref.table)
			total += count
			active += activeCount
			recordsByTable[ref.table] = count
		}
		stage.RecordsByTable = recordsByTable
		if available == 1 {
			stage.RecordCount = &total
		}
		if available > 0 {
			activeCount := active
			stage.ActiveCount = &activeCount
			asOf := now
			inventoryMeta := t29b01BizlineDataMeta{Source: "missing", IsDemo: true, AsOf: &asOf}
			stage.RecordCountMeta = inventoryMeta
			stage.RecordsByTableMeta = inventoryMeta
			stage.ActiveCountMeta = inventoryMeta
		}
		samples := t29b01BizlineRecentSamples(db, plantIDs, def.metricCodes, def.monitorTargets, now)
		stage.Tables = append(stage.Tables, samples.tables...)
		stage.SampleSources = append(stage.SampleSources, samples.sources...)
		if samples.measuredMissing {
			stage.DataNote += " iot_point_latest 或点位映射不可用，实测读数按缺测处理。"
		}
		if samples.measuredCount > 0 {
			stage.RecentSampleCount = &samples.measuredCount
			stage.Source = "measured"
			if !samples.measuredAsOf.IsZero() {
				asOf := samples.measuredAsOf
				stage.AsOf = &asOf
				stage.LatestSampleAt = &asOf
			}
		}
		if samples.demoAvailable {
			stage.UnverifiedSampleCount = &samples.demoCount
			stage.UnverifiedSampleSource = "missing"
			stage.UnverifiedSampleIsDemo = true
			if !samples.demoAsOf.IsZero() {
				asOf := samples.demoAsOf
				stage.UnverifiedSampleAsOf = &asOf
			}
		}
		switch {
		case queryFailed:
			stage.Status = "unknown"
			stage.DataNote += " 部分统计查询失败，数量可能不完整。"
		case samples.measuredCount > 0:
			stage.Status = "recent_samples"
		case samples.demoCount > 0:
			stage.Status = "unverified_samples"
		case available == 0 && len(samples.tables) == 0:
			stage.Status = "unconnected"
		case total > 0:
			stage.Status = "asset_only"
		case available > 0 || len(samples.tables) > 0:
			stage.Status = "no_records"
		default:
			stage.Status = "unconnected"
		}
		if active > 0 && stage.Status != "unknown" {
			stage.Status = "has_active_records"
		}
		if samples.demoCount > 0 {
			stage.DataNote += " metric_points 只作为未核验演示时序展示，不计入实测样本。"
		}
		if stage.Status == "recent_samples" {
			stage.DataNote += " 仅统计 source=mqtt、q=0、值非空且未超过 max(15 分钟, 3×采集周期) 的 iot_point_latest 行。"
		}
		stage.Tables = t29b01BizlineUnique(stage.Tables)
		stage.SampleSources = t29b01BizlineUnique(stage.SampleSources)
		stages = append(stages, stage)
	}
	return stages
}

func t29b01BizlineCountRef(db *gorm.DB, plantIDs []uint, ref t29b01BizlineTableRef) (int64, int64, bool, error) {
	if !db.Migrator().HasTable(ref.model) {
		return 0, 0, false, nil
	}
	column := ref.scopeColumn
	if column == "" {
		column = "plant_id"
	}
	query := db.Model(ref.model).Where(column+" IN ?", plantIDs)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return 0, 0, true, err
	}
	var active int64
	if len(ref.activeStatuses) > 0 {
		activeQuery := db.Model(ref.model).Where(column+" IN ?", plantIDs).Where("status IN ?", ref.activeStatuses)
		if err := activeQuery.Count(&active).Error; err != nil {
			return total, 0, true, err
		}
	}
	return total, active, true, nil
}

func t29b01BizlineRecentSamples(db *gorm.DB, plantIDs []uint, metricCodes, monitorTargets []string, now time.Time) t29b01BizlineSampleSummary {
	result := t29b01BizlineSampleSummary{tables: []string{}, sources: []string{}}
	if len(monitorTargets) > 0 {
		if !db.Migrator().HasTable("iot_point_latest") || !db.Migrator().HasTable(&model.MonitorPoint{}) {
			result.measuredMissing = true
		} else {
			result.tables = append(result.tables, "iot_point_latest")
			// 点位映射可用时读取物模型周期；缺少物模型表时保留 15 分钟基础窗口。
			selectPeriod, joinPeriod := "0 AS sample_sec", ""
			if db.Migrator().HasTable(&IotBind{}) && db.Migrator().HasTable(&IotProperty{}) {
				selectPeriod = "COALESCE(MAX(ip.sample_sec), 0) AS sample_sec"
				joinPeriod = " LEFT JOIN iot_bind AS ib ON ib.target = 'monitor' AND ib.target_id = mp.id AND ib.target_code = mp.code LEFT JOIN iot_property AS ip ON ip.product_key = ib.product_key AND ip.code = ib.prop_code"
			}
			querySQL := "SELECT il.point_id, il.recv_ts, " + selectPeriod + " FROM iot_point_latest AS il JOIN monitor_points AS mp ON mp.id = il.point_id AND mp.plant_id = il.plant_id AND mp.code = il.point_code" + joinPeriod + " WHERE il.plant_id IN ? AND mp.target IN ? AND il.source = ? AND il.q = ? AND il.value IS NOT NULL AND il.recv_ts <= ? GROUP BY il.point_id, il.recv_ts"
			var rows []t29b01BizlineLatestRow
			if err := db.Raw(querySQL, plantIDs, monitorTargets, "mqtt", 0, now).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					if row.RecvTS.IsZero() || now.Sub(row.RecvTS) > t29b01BizlineFreshWindow(row.SampleSec) {
						continue
					}
					result.measuredCount++
					if row.RecvTS.After(result.measuredAsOf) {
						result.measuredAsOf = row.RecvTS
					}
				}
				if result.measuredCount > 0 {
					result.sources = append(result.sources, "iot_point_latest:mqtt/q=0")
				}
			} else {
				result.measuredMissing = true
			}
		}
	}
	if len(metricCodes) > 0 && db.Migrator().HasTable(&model.MetricPoint{}) {
		result.tables = append(result.tables, "metric_points")
		cutoff := now.Add(-30 * time.Minute)
		query := db.Model(&model.MetricPoint{}).Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts <= ?", plantIDs, metricCodes, cutoff, now)
		if err := query.Count(&result.demoCount).Error; err == nil {
			result.demoAvailable = true
			if result.demoCount > 0 {
				var point model.MetricPoint
				if query.Order("ts DESC, id DESC").First(&point).Error == nil {
					result.demoAsOf = point.TS
				}
				result.sources = append(result.sources, "metric_points（来源未核验，按演示数据处理）")
			}
		}
	}
	return result
}

func t29b01BizlineFreshWindow(sampleSec int) time.Duration {
	window := 15 * time.Minute
	if sampleSec > 0 {
		periodWindow := 3 * time.Duration(sampleSec) * time.Second
		if periodWindow > window {
			window = periodWindow
		}
	}
	return window
}

func t29b01BizlineUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

type t29b01BizlineScenarioStep struct {
	Name     string `json:"name"`
	Route    string `json:"route"`
	StageKey string `json:"stageKey"`
}

type t29b01BizlineScenario struct {
	Key         string                      `json:"key"`
	Name        string                      `json:"name"`
	Description string                      `json:"description"`
	Association string                      `json:"association"`
	Status      string                      `json:"status"`
	Events      []gin.H                     `json:"events"`
	Steps       []t29b01BizlineScenarioStep `json:"steps"`
}

var t29b01BizlineScenarioSteps = []t29b01BizlineScenario{
	{Key: "storm", Name: "暴雨内涝厂站网河联排联调", Description: "从雨情和积水态势进入厂站网调度，关注污水厂进水冲击及尾水排放，最后回到场次复盘。", Association: "dr_flood_launches 是预案启动记录；雨量、厂负荷和调度单没有统一事件外键，只按当前 PlantIDs 展示可见启动记录。", Steps: []t29b01BizlineScenarioStep{{"雨情监测", "/hydro/rain", "river"}, {"内涝演进", "/drainage/flood", "drainage"}, {"厂站网联排调度", "/drainage/dispatch", "pump"}, {"污水厂进水冲击", "/wwtp/twin", "wwtp"}, {"工艺控制", "/wwtp/control", "wwtp"}, {"尾水排口", "/drainage/outfall", "outfall"}, {"处置指令台账", "/biz/order/dispatch", "dispatch"}, {"场次复盘", "/drainage/flood", "review"}}},
	{Key: "burst-repair", Name: "爆管抢修与停水影响", Description: "从分区漏损线索核查供水压力和关阀影响，经调压建议、调度与抢修后复核恢复。", Association: "只列 sup_leak_orders 中类型为爆管或抢修的记录；没有与调度单/工单建立统一外键时，不按厂站相同推断关联。", Steps: []t29b01BizlineScenarioStep{{"产销差态势", "/cockpit/overview", "users"}, {"DMA 漏损定位", "/supply/leak", "distribution"}, {"供水管网影响分析", "/supply/overview", "distribution"}, {"调压策略研判", "/ai/predict", "analysis"}, {"供水调度", "/supply/dispatch", "dispatch"}, {"抢修工单", "/biz/order/leak", "execution"}, {"恢复复核", "/supply/leak", "review"}}},
	{Key: "wwtp-shock-outfall", Name: "污水厂进水冲击负荷与排口异常溯源", Description: "核对进水量/水质告警和工艺响应，再检查尾水排口、上下游管网与周边监测，形成可追溯整改工单。", Association: "进水冲击事件按授权 alarms 标题/内容关键词筛选；work_orders 只在 alarm_id 明确匹配时关联。排口到管网关系仍按实体台账核验。", Steps: []t29b01BizlineScenarioStep{{"进水负荷态势", "/wwtp/twin", "wwtp"}, {"污水厂工艺控制", "/wwtp/control", "wwtp"}, {"尾水排口监测", "/drainage/outfall", "outfall"}, {"排水管网溯源", "/drainage/network", "drainage"}, {"AI 关联研判", "/ai/ask", "analysis"}, {"物联网点位核验", "/biz/iot/overview", "monitoring"}, {"整改工单", "/biz/order/workorders", "execution"}, {"安全闭环复核", "/cockpit/safety", "review"}}},
}

func (h *H) t29b01BizlineScenarios(c *gin.Context) {
	resp.OK(c, gin.H{
		"asOf": time.Now(), "scope": "mw.Get(c).PlantIDs", "scopePlantCount": len(mw.Get(c).PlantIDs),
		"scenarios": t29b01BizlineLoadScenarios(h.DB, mw.Get(c).PlantIDs),
		"dataNote":  "事件只从明确的数据表和关联键读取；没有统一 eventId 的场景以演练上下文回放，不自动创建或下发业务动作。",
	})
}

func t29b01BizlineLoadScenarios(db *gorm.DB, plantIDs []uint) []t29b01BizlineScenario {
	out := make([]t29b01BizlineScenario, 0, len(t29b01BizlineScenarioSteps))
	for _, spec := range t29b01BizlineScenarioSteps {
		scenario := spec
		scenario.Events = []gin.H{}
		if len(plantIDs) > 0 {
			switch scenario.Key {
			case "storm":
				scenario.Events = t29b01BizlineFloodEvents(db, plantIDs)
			case "burst-repair":
				scenario.Events = t29b01BizlineLeakEvents(db, plantIDs)
			case "wwtp-shock-outfall":
				scenario.Events = t29b01BizlineShockEvents(db, plantIDs)
			}
		}
		if len(scenario.Events) == 0 {
			scenario.Status = "rehearsal"
		} else {
			scenario.Status = "associated_records"
		}
		out = append(out, scenario)
	}
	return out
}

func t29b01BizlineFloodEvents(db *gorm.DB, plantIDs []uint) []gin.H {
	if !db.Migrator().HasTable(&DrFloodLaunch{}) {
		return []gin.H{}
	}
	var rows []DrFloodLaunch
	if db.Where("plant_id IN ?", plantIDs).Order("created_at DESC").Limit(10).Find(&rows).Error != nil {
		return []gin.H{}
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{"id": row.ID, "source": "dr_flood_launches", "plantId": row.PlantID, "title": row.Reason, "status": row.Status, "createdAt": row.CreatedAt, "association": "启动记录本身；与测点/调度单无统一外键"})
	}
	return items
}

func t29b01BizlineLeakEvents(db *gorm.DB, plantIDs []uint) []gin.H {
	if !db.Migrator().HasTable(&SupLeakOrder{}) {
		return []gin.H{}
	}
	var rows []SupLeakOrder
	if db.Where("plant_id IN ? AND (kind LIKE ? OR kind LIKE ?)", plantIDs, "%爆管%", "%抢修%").Order("created_at DESC").Limit(10).Find(&rows).Error != nil {
		return []gin.H{}
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{"id": row.ID, "source": "sup_leak_orders", "plantId": row.PlantID, "title": row.Kind + "：" + row.Location, "status": row.Status, "createdAt": row.CreatedAt, "association": "漏损/爆管工单记录；未与供水调度单建立统一外键"})
	}
	return items
}

func t29b01BizlineShockEvents(db *gorm.DB, plantIDs []uint) []gin.H {
	if !db.Migrator().HasTable(&model.Alarm{}) {
		return []gin.H{}
	}
	var alarms []model.Alarm
	query := db.Where("plant_id IN ? AND (title LIKE ? OR title LIKE ? OR title LIKE ? OR content LIKE ? OR content LIKE ?)", plantIDs, "%进水%", "%冲击%", "%负荷%", "%进水%", "%冲击%")
	if query.Order("created_at DESC").Limit(10).Find(&alarms).Error != nil {
		return []gin.H{}
	}
	items := make([]gin.H, 0, len(alarms))
	ids := make([]uint, 0, len(alarms))
	for _, row := range alarms {
		ids = append(ids, row.ID)
		items = append(items, gin.H{"id": row.ID, "source": "alarms", "plantId": row.PlantID, "title": row.Title, "status": row.Status, "createdAt": row.CreatedAt, "association": "按标题/内容关键词匹配，非统一事件关联"})
	}
	if len(ids) == 0 || !db.Migrator().HasTable(&model.WorkOrder{}) {
		return items
	}
	var orders []model.WorkOrder
	if db.Where("plant_id IN ? AND alarm_id IN ?", plantIDs, ids).Order("created_at DESC").Limit(10).Find(&orders).Error != nil {
		return items
	}
	for _, row := range orders {
		items = append(items, gin.H{"id": row.ID, "source": "work_orders", "plantId": row.PlantID, "title": row.Title, "status": row.Status, "createdAt": row.CreatedAt, "alarmId": row.AlarmID, "association": "work_orders.alarm_id 明确关联授权告警"})
	}
	return items
}
