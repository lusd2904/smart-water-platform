package handler

// ext_hydro_y10.go 为水利防汛页提供外江顶托与城市内涝联排态势。
// 只读现有水利、排水与 IoT 数据；联合预演按规则计算返回，不写业务台账。

import (
	"fmt"
	"sort"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	hydY10NearMarginM = 0.3
	hydY10IoTFresh    = 30 * time.Minute
)

type hydY10FieldMeta struct {
	Source      string     `json:"source"`
	Quality     string     `json:"quality"`
	CollectedAt *time.Time `json:"collectedAt,omitempty"`
}

type hydY10Sample struct {
	Value float64
	At    time.Time
}

type hydY10Depth struct {
	Value float64
	Meta  hydY10FieldMeta
}

type hydY10PumpState struct {
	ID      uint            `json:"id"`
	Name    string          `json:"name"`
	State   string          `json:"state"`
	Running int             `json:"running"`
	Total   int             `json:"total"`
	Meta    hydY10FieldMeta `json:"meta"`
}

type hydY10Forecast struct {
	At      time.Time       `json:"at"`
	LevelM  float64         `json:"levelM"`
	MarginM *float64        `json:"marginM,omitempty"`
	Risk    string          `json:"risk"`
	Meta    hydY10FieldMeta `json:"meta"`
}

type hydY10Point struct {
	ID              uint                       `json:"id"`
	Code            string                     `json:"code"`
	Name            string                     `json:"name"`
	Plant           string                     `json:"plant"`
	River           string                     `json:"river"`
	LeveeName       string                     `json:"leveeName,omitempty"`
	StationName     string                     `json:"stationName,omitempty"`
	OuterLevelM     *float64                   `json:"outerLevelM,omitempty"`
	WarningLevelM   *float64                   `json:"warningLevelM,omitempty"`
	StopDrainLevelM *float64                   `json:"stopDrainLevelM,omitempty"`
	MarginM         *float64                   `json:"marginM,omitempty"`
	Backpressure    string                     `json:"backpressure"`
	DepthCm         *float64                   `json:"depthCm,omitempty"`
	DepthRisk       string                     `json:"depthRisk"`
	DepthRiskLabel  string                     `json:"depthRiskLabel"`
	Pump            hydY10PumpState            `json:"pump"`
	Sources         map[string]hydY10FieldMeta `json:"sources"`
	Forecast        []hydY10Forecast           `json:"forecast"`
}

type hydY10Summary struct {
	Points       int `json:"points"`
	Linked       int `json:"linked"`
	Unlinked     int `json:"unlinked"`
	Backed       int `json:"backed"`
	Near         int `json:"near"`
	RiverWarning int `json:"riverWarning"`
	Flooded      int `json:"flooded"`
}

type hydY10Response struct {
	Note       string        `json:"note"`
	AsOf       time.Time     `json:"asOf"`
	NearMargin float64       `json:"nearMarginM"`
	Summary    hydY10Summary `json:"summary"`
	Points     []hydY10Point `json:"points"`
}

type hydY10PreviewPoint struct {
	ID                uint             `json:"id"`
	Name              string           `json:"name"`
	River             string           `json:"river"`
	PumpState         string           `json:"pumpState"`
	DepthRisk         string           `json:"depthRisk"`
	MaxForecastLevelM float64          `json:"maxForecastLevelM"`
	WarningLevelM     *float64         `json:"warningLevelM,omitempty"`
	StopDrainLevelM   *float64         `json:"stopDrainLevelM,omitempty"`
	MarginM           *float64         `json:"marginM,omitempty"`
	Risk              string           `json:"risk"`
	FirstRiskAt       *time.Time       `json:"firstRiskAt,omitempty"`
	Forecast          []hydY10Forecast `json:"forecast"`
}

type hydY10Preview struct {
	Note    string               `json:"note"`
	AsOf    time.Time            `json:"asOf"`
	Source  string               `json:"source"`
	Quality string               `json:"quality"`
	Summary hydY10Summary        `json:"summary"`
	Points  []hydY10PreviewPoint `json:"points"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/hydro")
		g.GET("/flood/joint", h.hydY10Joint)
		g.POST("/flood/joint/rehearsal", h.hydY10JointRehearsal)
	})
}

func hydY10DemoMeta() hydY10FieldMeta {
	return hydY10FieldMeta{Source: "demo", Quality: "demo"}
}

func hydY10MissingMeta() hydY10FieldMeta {
	return hydY10FieldMeta{Source: "none", Quality: "missing"}
}

func hydY10MeasuredMeta(at time.Time) hydY10FieldMeta {
	t := at
	return hydY10FieldMeta{Source: "iot", Quality: "good", CollectedAt: &t}
}

func hydY10DerivedMeta(a, b hydY10FieldMeta) hydY10FieldMeta {
	if a.Source == "iot" && b.Source == "iot" {
		return hydY10FieldMeta{Source: "iot", Quality: "derived"}
	}
	if a.Source == "iot" || b.Source == "iot" {
		return hydY10FieldMeta{Source: "mixed", Quality: "demo"}
	}
	return hydY10DemoMeta()
}

func (h *H) hydY10Joint(c *gin.Context) {
	ids := append([]uint(nil), mw.Get(c).PlantIDs...)
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前视角无可访问厂站")
		return
	}
	out, err := h.hydY10Assemble(ids, time.Now())
	if err != nil {
		resp.Fail(c, 500, "联排态势查询失败")
		return
	}
	resp.OK(c, out)
}

func (h *H) hydY10JointRehearsal(c *gin.Context) {
	ids := append([]uint(nil), mw.Get(c).PlantIDs...)
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前视角无可访问厂站")
		return
	}
	out, err := h.hydY10Assemble(ids, time.Now())
	if err != nil {
		resp.Fail(c, 500, "联合预演计算失败")
		return
	}
	resp.OK(c, hydY10BuildPreview(out))
}

func (h *H) hydY10Assemble(ids []uint, now time.Time) (hydY10Response, error) {
	out := hydY10Response{
		Note: "易涝点、泵站与外江测站按当前 PlantIDs 过滤。外江水位优先使用 30 分钟内质量码正常且有 iot_bind 绑定的实测，否则返回规则计算演示值；警戒与停排水位来自静态台账。余量=停排水位−外江水位，≤0 为已顶托，0–0.30m 为临近顶托。预演只对未来 6 小时规则水位与当前积水、泵站状态作对照，不写库。",
		AsOf: now, NearMargin: hydY10NearMarginM, Points: make([]hydY10Point, 0),
	}
	if h.DB == nil {
		return out, fmt.Errorf("database is unavailable")
	}
	if !h.DB.Migrator().HasTable(&DrWaterlogPoint{}) {
		return out, nil
	}
	var places []DrWaterlogPoint
	if err := h.DB.Where("plant_id IN ?", ids).Order("id").Find(&places).Error; err != nil {
		return out, err
	}
	if len(places) == 0 {
		return out, nil
	}
	pids := make([]uint, 0, len(places))
	pumpIDs := make([]uint, 0, len(places))
	for _, p := range places {
		pids = append(pids, p.ID)
		if p.PumpID > 0 {
			pumpIDs = append(pumpIDs, p.PumpID)
		}
	}
	extByPoint := hydY10LoadWaterlogExt(h.DB, ids, pids)
	depthByPoint := hydY10LoadDepths(h, ids, places, now)
	pumps := h.hydY10PumpStates(ids, pumpIDs, now)
	groups, leveeSamples := h.hydY10LeveeGroups(ids, now)
	plantNames := h.plantNames(ids)

	for _, place := range places {
		ext := extByPoint[place.ID]
		depth, hasDepth := depthByPoint[place.ID]
		pump := pumps[place.PumpID]
		if pump.ID == 0 {
			pump = hydY10PumpState{ID: place.PumpID, Name: place.PumpName, State: "未关联泵站", Meta: hydY10MissingMeta()}
		}
		p := hydY10Point{
			ID: place.ID, Code: place.Code, Name: place.Name, Plant: plantNames[place.PlantID], River: ext.River,
			Backpressure: "unknown", DepthRisk: "unknown", DepthRiskLabel: "暂无水深", Pump: pump,
			Sources: map[string]hydY10FieldMeta{
				"outerLevelM": hydY10MissingMeta(), "warningLevelM": hydY10MissingMeta(),
				"stopDrainLevelM": hydY10MissingMeta(), "depthCm": hydY10MissingMeta(),
				"pumpStatus": pump.Meta, "backpressure": hydY10MissingMeta(),
			},
			Forecast: make([]hydY10Forecast, 0),
		}
		if ext.StopDrainLevelM > 0 {
			v := dispR2(ext.StopDrainLevelM)
			p.StopDrainLevelM = &v
			p.Sources["stopDrainLevelM"] = hydY10DemoMeta()
		}
		if hasDepth {
			v := dispR2(depth.Value)
			p.DepthCm = &v
			p.DepthRisk = drDepthLevel(v)
			p.DepthRiskLabel = drDepthLabels[p.DepthRisk]
			p.Sources["depthCm"] = depth.Meta
		}

		lv, linked := drJointChoose(place.Lng, place.Lat, drJointLeveeGroup(groups, ext.River))
		if linked {
			p.LeveeName, p.StationName = lv.Levee.Name, lv.Station.Name
			p.Sources["outerLevelM"] = hydY10DemoMeta()
			if sample, ok := leveeSamples[lv.Levee.ID]; ok {
				lv.Level = sample.Value
				p.Sources["outerLevelM"] = hydY10MeasuredMeta(sample.At)
			}
			v := dispR2(lv.Level)
			p.OuterLevelM = &v
			if lv.Levee.Warn > 0 {
				w := dispR2(lv.Levee.Warn)
				p.WarningLevelM = &w
				p.Sources["warningLevelM"] = hydY10DemoMeta()
			}
			if ext.StopDrainLevelM > 0 {
				margin := dispR2(ext.StopDrainLevelM - lv.Level)
				p.MarginM = &margin
				p.Backpressure = hydY10Backpressure(lv.Level, lv.Levee.Warn, ext.StopDrainLevelM)
				p.Sources["backpressure"] = hydY10DerivedMeta(p.Sources["outerLevelM"], p.Sources["stopDrainLevelM"])
			}
			for _, f := range lv.Forecast {
				var margin *float64
				risk := "unknown"
				if ext.StopDrainLevelM > 0 {
					m := dispR2(ext.StopDrainLevelM - f.LevelM)
					margin = &m
					risk = hydY10Backpressure(f.LevelM, lv.Levee.Warn, ext.StopDrainLevelM)
				}
				p.Forecast = append(p.Forecast, hydY10Forecast{At: f.TS, LevelM: dispR2(f.LevelM), MarginM: margin, Risk: risk, Meta: hydY10DemoMeta()})
			}
		}
		out.Points = append(out.Points, p)
	}

	sort.SliceStable(out.Points, func(i, j int) bool {
		a, b := hydY10RiskOrder(out.Points[i].Backpressure), hydY10RiskOrder(out.Points[j].Backpressure)
		if a != b {
			return a < b
		}
		if out.Points[i].DepthRisk != out.Points[j].DepthRisk {
			return hydY10DepthOrder(out.Points[i].DepthRisk) > hydY10DepthOrder(out.Points[j].DepthRisk)
		}
		return out.Points[i].ID < out.Points[j].ID
	})
	for _, p := range out.Points {
		out.Summary.Points++
		if p.OuterLevelM != nil && p.StopDrainLevelM != nil {
			out.Summary.Linked++
		}
		if p.Backpressure == "unknown" {
			out.Summary.Unlinked++
		}
		if p.Backpressure == "backed" {
			out.Summary.Backed++
		}
		if p.Backpressure == "near" {
			out.Summary.Near++
		}
		if p.Backpressure == "river_warning" {
			out.Summary.RiverWarning++
		}
		if p.DepthRisk == "yellow" || p.DepthRisk == "red" {
			out.Summary.Flooded++
		}
	}
	return out, nil
}

func hydY10LoadWaterlogExt(db *gorm.DB, ids, pids []uint) map[uint]DrWaterlogExt {
	out := map[uint]DrWaterlogExt{}
	if len(pids) == 0 || !db.Migrator().HasTable(&DrWaterlogExt{}) {
		return out
	}
	var rows []DrWaterlogExt
	if db.Where("plant_id IN ? AND point_id IN ?", ids, pids).Find(&rows).Error != nil {
		return out
	}
	for _, row := range rows {
		out[row.PointID] = row
	}
	return out
}

func hydY10LoadDepths(h *H, ids []uint, places []DrWaterlogPoint, now time.Time) map[uint]hydY10Depth {
	out := map[uint]hydY10Depth{}
	pids := make([]uint, 0, len(places))
	for _, p := range places {
		pids = append(pids, p.ID)
	}
	seed := map[uint]hydY10Sample{}
	if h.DB.Migrator().HasTable(&DrWaterlogReading{}) {
		var rows []DrWaterlogReading
		h.DB.Where("point_id IN ?", pids).Order("point_id, ts DESC").Find(&rows)
		for _, row := range rows {
			if _, ok := seed[row.PointID]; !ok {
				seed[row.PointID] = hydY10Sample{Value: row.Depth, At: row.TS}
			}
		}
	}
	actual := hydY10LoadMonitorSamples(h.DB, ids, "waterlog", pids, "depth", now)
	for _, p := range places {
		if sample, ok := actual[p.ID]; ok {
			out[p.ID] = hydY10Depth{Value: sample.Value, Meta: hydY10MeasuredMeta(sample.At)}
		} else if sample, ok := seed[p.ID]; ok {
			t := sample.At
			out[p.ID] = hydY10Depth{Value: sample.Value, Meta: hydY10FieldMeta{Source: "demo", Quality: "demo", CollectedAt: &t}}
		}
	}
	return out
}

func hydY10LoadMonitorSamples(db *gorm.DB, ids []uint, target string, targetIDs []uint, prop string, now time.Time) map[uint]hydY10Sample {
	out := map[uint]hydY10Sample{}
	if len(targetIDs) == 0 || !db.Migrator().HasTable(&model.MonitorPoint{}) ||
		!db.Migrator().HasTable(&IotBind{}) || !db.Migrator().HasTable("monitor_readings") ||
		!db.Migrator().HasColumn("monitor_readings", "q") {
		return out
	}
	var points []model.MonitorPoint
	if db.Where("plant_id IN ? AND target = ? AND target_id IN ?", ids, target, targetIDs).Find(&points).Error != nil || len(points) == 0 {
		return out
	}
	pointCodes := map[uint]string{}
	pids := make([]uint, 0, len(points))
	for _, p := range points {
		pointCodes[p.ID] = p.Code
		pids = append(pids, p.ID)
	}
	var binds []IotBind
	if db.Where("target = ? AND target_id IN ? AND prop_code = ?", "monitor", pids, prop).Find(&binds).Error != nil {
		return out
	}
	bound := map[uint]string{}
	for _, b := range binds {
		if pointCodes[b.TargetID] == b.TargetCode {
			bound[b.TargetID] = b.TargetCode
		}
	}
	if len(bound) == 0 {
		return out
	}
	boundIDs := make([]uint, 0, len(bound))
	for id := range bound {
		boundIDs = append(boundIDs, id)
	}
	var rows []IotMonReading
	if db.Where("point_id IN ? AND ts >= ? AND ts <= ? AND q = ?", boundIDs, now.Add(-hydY10IoTFresh), now, iotQOK).
		Order("ts DESC").Find(&rows).Error != nil {
		return out
	}
	for _, row := range rows {
		if bound[row.PointID] != pointCodes[row.PointID] || now.Sub(row.TS) > hydY10IoTFresh {
			continue
		}
		if _, exists := out[row.PointID]; !exists {
			out[row.PointID] = hydY10Sample{Value: row.Value, At: row.TS}
		}
	}
	return out
}

func (h *H) hydY10LeveeGroups(ids []uint, now time.Time) (map[string][]drJointLv, map[uint]hydY10Sample) {
	groups := map[string][]drJointLv{}
	samples := map[uint]hydY10Sample{}
	if h.DB == nil || !h.DB.Migrator().HasTable(&HydLevee{}) || !h.DB.Migrator().HasTable(&HydStation{}) {
		return groups, samples
	}
	var levees []HydLevee
	if h.DB.Where("plant_id IN ?", ids).Order("id").Find(&levees).Error != nil || len(levees) == 0 {
		return groups, samples
	}
	stationIDs := make([]uint, 0, len(levees))
	leveeIDs := make([]uint, 0, len(levees))
	seen := map[uint]bool{}
	for _, levee := range levees {
		leveeIDs = append(leveeIDs, levee.ID)
		if levee.StationID > 0 && !seen[levee.StationID] {
			seen[levee.StationID] = true
			stationIDs = append(stationIDs, levee.StationID)
		}
	}
	var stations []HydStation
	h.DB.Where("plant_id IN ? AND id IN ?", ids, stationIDs).Find(&stations)
	stationByID := map[uint]HydStation{}
	for _, station := range stations {
		stationByID[station.ID] = station
	}
	for _, levee := range levees {
		station, ok := stationByID[levee.StationID]
		if !ok || drJointRiverKey(levee.River) == "" {
			continue
		}
		level, forecast := drJointSeries(levee, station, now.Truncate(time.Hour))
		key := drJointRiverKey(levee.River)
		groups[key] = append(groups[key], drJointLv{Levee: levee, Station: station, Level: level, Forecast: forecast})
	}
	for id, sample := range hydY10LoadMonitorSamples(h.DB, ids, "hyd_levee", leveeIDs, "level", now) {
		samples[id] = sample
		for key := range groups {
			for i := range groups[key] {
				if groups[key][i].Levee.ID == id {
					groups[key][i].Level = sample.Value
				}
			}
		}
	}
	return groups, samples
}

func (h *H) hydY10PumpStates(ids, pumpIDs []uint, now time.Time) map[uint]hydY10PumpState {
	out := map[uint]hydY10PumpState{}
	if h.DB == nil || len(pumpIDs) == 0 || !h.DB.Migrator().HasTable(&model.PumpStation{}) {
		return out
	}
	var stations []model.PumpStation
	if h.DB.Where("plant_id IN ? AND id IN ?", ids, pumpIDs).Find(&stations).Error != nil {
		return out
	}
	devicesByStation := map[uint][]model.Device{}
	devices := []model.Device{}
	if h.DB.Migrator().HasTable(&model.Device{}) {
		h.DB.Where("plant_id IN ? AND station_type = ? AND station_id IN ? AND category = ?", ids, "pump", pumpIDs, "水泵").Find(&devices)
		for _, d := range devices {
			devicesByStation[d.StationID] = append(devicesByStation[d.StationID], d)
		}
	}
	runSamples := map[uint]hydY10Sample{}
	if len(devices) > 0 && h.DB.Migrator().HasTable(&IotBind{}) && h.DB.Migrator().HasTable("device_readings") && h.DB.Migrator().HasColumn("device_readings", "q") {
		deviceIDs := make([]uint, 0, len(devices))
		for _, d := range devices {
			deviceIDs = append(deviceIDs, d.ID)
		}
		var binds []IotBind
		h.DB.Where("target = ? AND target_id IN ? AND prop_code = ?", "device", deviceIDs, "pump_run").Find(&binds)
		boundCodes := map[uint]string{}
		for _, b := range binds {
			boundCodes[b.TargetID] = b.TargetCode
		}
		codes := make([]string, 0, len(boundCodes))
		for _, code := range boundCodes {
			codes = append(codes, code)
		}
		if len(codes) > 0 {
			var rows []IotDevReading
			h.DB.Where("device_id IN ? AND code IN ? AND ts >= ? AND ts <= ? AND q = ?", deviceIDs, codes, now.Add(-hydY10IoTFresh), now, iotQOK).
				Order("ts DESC").Find(&rows)
			for _, row := range rows {
				if boundCodes[row.DeviceID] != row.Code || now.Sub(row.TS) > hydY10IoTFresh {
					continue
				}
				if _, exists := runSamples[row.DeviceID]; !exists {
					runSamples[row.DeviceID] = hydY10Sample{Value: row.Value, At: row.TS}
				}
			}
		}
	}
	for _, station := range stations {
		units := devicesByStation[station.ID]
		state := hydY10PumpState{ID: station.ID, Name: station.Name, Meta: hydY10DemoMeta()}
		if len(units) == 0 {
			state.Total = station.PumpCount
			if station.Status == "running" {
				state.Running = state.Total
			}
			state.State = hydY10StationState(station.Status, state.Running, state.Total)
			out[station.ID] = state
			continue
		}
		state.Total = len(units)
		iotCount := 0
		var latest time.Time
		for _, unit := range units {
			if sample, ok := runSamples[unit.ID]; ok {
				iotCount++
				if sample.Value >= 0.5 {
					state.Running++
				}
				if sample.At.After(latest) {
					latest = sample.At
				}
			} else if unit.Status == "running" {
				state.Running++
			}
		}
		switch {
		case iotCount == 0:
			state.Meta = hydY10DemoMeta()
		case iotCount == len(units):
			state.Meta = hydY10MeasuredMeta(latest)
		default:
			state.Meta = hydY10FieldMeta{Source: "mixed", Quality: "demo"}
			if !latest.IsZero() {
				t := latest
				state.Meta.CollectedAt = &t
			}
		}
		state.State = hydY10StationState(station.Status, state.Running, state.Total)
		out[station.ID] = state
	}
	return out
}

func hydY10StationState(status string, running, total int) string {
	if total > 0 {
		switch {
		case running == total:
			return fmt.Sprintf("运行中 %d/%d 台", running, total)
		case running > 0:
			return fmt.Sprintf("部分运行 %d/%d 台", running, total)
		default:
			return fmt.Sprintf("停运 0/%d 台", total)
		}
	}
	switch status {
	case "running":
		return "运行中"
	case "fault":
		return "故障"
	case "maintain":
		return "检修"
	case "stopped":
		return "停运"
	default:
		return "状态未登记"
	}
}

func hydY10Backpressure(level, warning, stop float64) string {
	margin := stop - level
	switch {
	case margin <= 0:
		return "backed"
	case margin <= hydY10NearMarginM:
		return "near"
	case warning > 0 && level >= warning:
		return "river_warning"
	default:
		return "normal"
	}
}

func hydY10RiskOrder(risk string) int {
	switch risk {
	case "backed":
		return 0
	case "near":
		return 1
	case "river_warning":
		return 2
	case "normal":
		return 3
	default:
		return 4
	}
}

func hydY10DepthOrder(risk string) int {
	switch risk {
	case "red":
		return 3
	case "yellow":
		return 2
	case "blue":
		return 1
	default:
		return 0
	}
}

func hydY10BuildPreview(data hydY10Response) hydY10Preview {
	out := hydY10Preview{
		Note: "6 小时规则预演：逐时对照外江水位、警戒水位与停排水位，并带入当前易涝点风险和泵站状态。预报水位为演示计算，不是水动力模型结果；本次预演未写入台账。",
		AsOf: data.AsOf, Source: "demo", Quality: "demo", Points: make([]hydY10PreviewPoint, 0),
	}
	for _, p := range data.Points {
		if len(p.Forecast) == 0 {
			continue
		}
		row := hydY10PreviewPoint{
			ID: p.ID, Name: p.Name, River: p.River, PumpState: p.Pump.State, DepthRisk: p.DepthRisk,
			WarningLevelM: p.WarningLevelM, StopDrainLevelM: p.StopDrainLevelM,
			Risk: "normal", Forecast: p.Forecast,
		}
		for _, f := range p.Forecast {
			if f.LevelM > row.MaxForecastLevelM {
				row.MaxForecastLevelM = f.LevelM
			}
			if row.FirstRiskAt == nil && (f.Risk == "backed" || f.Risk == "near" || f.Risk == "river_warning") {
				t := f.At
				row.FirstRiskAt = &t
			}
		}
		if p.StopDrainLevelM != nil {
			m := dispR2(*p.StopDrainLevelM - row.MaxForecastLevelM)
			row.MarginM = &m
			warning := 0.0
			if p.WarningLevelM != nil {
				warning = *p.WarningLevelM
			}
			row.Risk = hydY10Backpressure(row.MaxForecastLevelM, warning, *p.StopDrainLevelM)
		}
		out.Points = append(out.Points, row)
		out.Summary.Points++
		if row.StopDrainLevelM != nil && row.WarningLevelM != nil {
			out.Summary.Linked++
		}
		if row.Risk == "backed" {
			out.Summary.Backed++
		}
		if row.Risk == "near" {
			out.Summary.Near++
		}
		if row.Risk == "river_warning" {
			out.Summary.RiverWarning++
		}
		if row.DepthRisk == "yellow" || row.DepthRisk == "red" {
			out.Summary.Flooded++
		}
	}
	return out
}
