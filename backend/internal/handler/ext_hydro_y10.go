package handler

// ext_hydro_y10.go 为水利防汛页提供外江顶托与城市内涝联排态势。
// 只读现有水利、排水与 iot_point_latest；缺测保持缺测，联合预演不写业务台账。

import (
	"fmt"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	hydY10NearMarginM = 0.3
	t29hy2FreshFloor  = 15 * time.Minute
)

type hydY10FieldMeta struct {
	Source      string     `json:"source"`
	Quality     string     `json:"quality"`
	CollectedAt *time.Time `json:"collectedAt,omitempty"`
	// DataSource 为统一口径：measured / estimated / seed / missing。Source 仍留给现有页面识别 iot、demo、none。
	DataSource string     `json:"dataSource,omitempty"`
	IsDemo     bool       `json:"isDemo"`
	AsOf       *time.Time `json:"asOf,omitempty"`
	Degraded   bool       `json:"degraded,omitempty"`
}

type hydY10Sample struct {
	Value    float64
	At       time.Time
	Origin   string
	Degraded bool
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
	Note       string               `json:"note"`
	AsOf       time.Time            `json:"asOf"`
	Source     string               `json:"source"`
	Quality    string               `json:"quality"`
	DataSource string               `json:"dataSource,omitempty"`
	IsDemo     bool                 `json:"isDemo"`
	Degraded   bool                 `json:"degraded"`
	Summary    hydY10Summary        `json:"summary"`
	Points     []hydY10PreviewPoint `json:"points"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/hydro")
		g.GET("/flood/joint", h.hydY10Joint)
		g.POST("/flood/joint/rehearsal", h.hydY10JointRehearsal)
	})
}

func hydY10DemoMeta() hydY10FieldMeta {
	return hydY10FieldMeta{Source: "demo", Quality: "demo", DataSource: "seed", IsDemo: true}
}

func hydY10MissingMeta() hydY10FieldMeta {
	return hydY10FieldMeta{Source: "none", Quality: "missing", DataSource: "missing", IsDemo: false}
}

func hydY10MeasuredMeta(at time.Time) hydY10FieldMeta {
	t := at
	return hydY10FieldMeta{Source: "iot", Quality: "good", CollectedAt: &t, DataSource: "measured", IsDemo: false, AsOf: &t}
}

func t29hy2DegradedMeta(at time.Time) hydY10FieldMeta {
	t := at
	return hydY10FieldMeta{Source: "mixed", Quality: "degraded", CollectedAt: &t, DataSource: "estimated", IsDemo: false, AsOf: &t, Degraded: true}
}

func hydY10DerivedMeta(a, b hydY10FieldMeta) hydY10FieldMeta {
	if a.DataSource == "measured" && b.DataSource == "measured" {
		meta := hydY10FieldMeta{Source: "iot", Quality: "derived", DataSource: "measured", IsDemo: false}
		if a.AsOf != nil {
			t := *a.AsOf
			meta.AsOf = &t
			meta.CollectedAt = &t
		}
		return meta
	}
	if t29hy2AllowsConclusion(a.DataSource, a.Degraded) && b.DataSource == "seed" {
		return a
	}
	if a.Source == "iot" && b.Source == "iot" {
		return hydY10FieldMeta{Source: "iot", Quality: "derived", DataSource: "measured", IsDemo: false}
	}
	return hydY10MissingMeta()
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
		Note: "易涝点、泵站与外江测站按当前 PlantIDs 过滤。外江水位和积水只认 iot_point_latest 中 source=mqtt、q=0 且未过期的绑定实测；没有则缺测，不用规则水位或种子水深回填。警戒与停排水位来自静态台账。顶托只对实测水位，或明确标记为降级的估计值出结论。预演没有预报序列时不外推，不写库。",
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
				"forecast": hydY10MissingMeta(),
			},
			Forecast: make([]hydY10Forecast, 0),
		}
		if ext.StopDrainLevelM > 0 {
			v := dispR2(ext.StopDrainLevelM)
			p.StopDrainLevelM = &v
			p.Sources["stopDrainLevelM"] = hydY10DemoMeta()
		}
		if hasDepth && depth.Meta.DataSource == "measured" && !depth.Meta.IsDemo {
			v := dispR2(depth.Value)
			p.DepthCm = &v
			p.DepthRisk = drDepthLevel(v)
			p.DepthRiskLabel = drDepthLabels[p.DepthRisk]
			p.Sources["depthCm"] = depth.Meta
		}

		lv, linked := drJointChoose(place.Lng, place.Lat, drJointLeveeGroup(groups, ext.River))
		if linked {
			p.LeveeName, p.StationName = lv.Levee.Name, lv.Station.Name
			if lv.Levee.Warn > 0 {
				w := dispR2(lv.Levee.Warn)
				p.WarningLevelM = &w
				p.Sources["warningLevelM"] = hydY10DemoMeta()
			}
			if sample, ok := leveeSamples[lv.Levee.ID]; ok && t29hy2AllowsConclusion(sample.Origin, sample.Degraded) {
				v := dispR2(sample.Value)
				p.OuterLevelM = &v
				meta := hydY10MeasuredMeta(sample.At)
				if sample.Degraded {
					meta = t29hy2DegradedMeta(sample.At)
				}
				p.Sources["outerLevelM"] = meta
				if ext.StopDrainLevelM > 0 {
					risk, margin := t29hy2Backpressure(v, lv.Levee.Warn, ext.StopDrainLevelM)
					p.MarginM = &margin
					p.Backpressure = risk
					p.Sources["backpressure"] = meta
				}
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
		if p.LeveeName == "" {
			out.Summary.Unlinked++
		}
		bp := p.Sources["backpressure"]
		if t29hy2CountBackpressure(bp.DataSource, bp.Degraded, p.Backpressure) {
			switch p.Backpressure {
			case "backed":
				out.Summary.Backed++
			case "near":
				out.Summary.Near++
			case "river_warning":
				out.Summary.RiverWarning++
			}
		}
		depthMeta := p.Sources["depthCm"]
		if (p.DepthRisk == "yellow" || p.DepthRisk == "red") && depthMeta.DataSource == "measured" && !depthMeta.IsDemo {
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
	actual := hydY10LoadMonitorSamples(h.DB, ids, "waterlog", pids, "depth", now)
	for _, p := range places {
		sample, ok := actual[p.ID]
		if !ok || sample.Origin != "measured" || sample.Degraded {
			continue
		}
		out[p.ID] = hydY10Depth{Value: sample.Value, Meta: hydY10MeasuredMeta(sample.At)}
	}
	return out
}

func hydY10LoadMonitorSamples(db *gorm.DB, ids []uint, target string, targetIDs []uint, prop string, now time.Time) map[uint]hydY10Sample {
	return t29hy2MeasuredSamples(db, ids, target, prop, targetIDs, now)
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
		key := drJointRiverKey(levee.River)
		groups[key] = append(groups[key], drJointLv{Levee: levee, Station: station})
	}
	for id, sample := range hydY10LoadMonitorSamples(h.DB, ids, "hyd_levee", leveeIDs, "level", now) {
		if sample.Origin != "measured" && !(sample.Origin == "estimated" && sample.Degraded) {
			continue
		}
		samples[id] = sample
		if sample.Origin != "measured" || sample.Degraded {
			continue
		}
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
	runSamples := t29hy2PumpRunSamples(h.DB, ids, devices, now)
	for _, station := range stations {
		units := devicesByStation[station.ID]
		state := hydY10PumpState{ID: station.ID, Name: station.Name, Meta: hydY10MissingMeta(), State: "缺测"}
		if len(units) == 0 {
			out[station.ID] = state
			continue
		}
		state.Total = len(units)
		measuredN := 0
		var latest time.Time
		for _, unit := range units {
			sample, ok := runSamples[unit.ID]
			if !ok || sample.Origin != "measured" || sample.Degraded {
				continue
			}
			measuredN++
			if sample.Value >= 0.5 {
				state.Running++
			}
			if sample.At.After(latest) {
				latest = sample.At
			}
		}
		switch {
		case measuredN == 0:
			state.Running = 0
			state.Meta = hydY10MissingMeta()
			state.State = "缺测"
		case measuredN == len(units):
			state.Meta = hydY10MeasuredMeta(latest)
			state.State = hydY10StationState("", state.Running, state.Total)
		default:
			state.Meta = hydY10MissingMeta()
			state.State = fmt.Sprintf("部分缺测 %d/%d 台有实测", measuredN, len(units))
		}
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
		Note: "没有外江预报序列。缺测保持缺测，不使用水位公式外推，也不据此给出顶托结论。本次预演未写入台账。",
		AsOf: data.AsOf, Source: "none", Quality: "missing", DataSource: "missing", IsDemo: false, Degraded: true,
		Points: make([]hydY10PreviewPoint, 0),
	}
	for _, p := range data.Points {
		if !t29hy2ForecastUsable(p.Forecast) {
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
		alarm := true
		for _, step := range row.Forecast {
			if step.Meta.DataSource != "measured" || step.Meta.Degraded || step.Meta.IsDemo {
				alarm = false
				break
			}
		}
		if alarm && t29hy2CountBackpressure("measured", false, row.Risk) {
			switch row.Risk {
			case "backed":
				out.Summary.Backed++
			case "near":
				out.Summary.Near++
			case "river_warning":
				out.Summary.RiverWarning++
			}
		}
		var depthMeta hydY10FieldMeta
		if p.Sources != nil {
			depthMeta = p.Sources["depthCm"]
		}
		if alarm && (row.DepthRisk == "yellow" || row.DepthRisk == "red") && depthMeta.DataSource == "measured" && !depthMeta.IsDemo {
			out.Summary.Flooded++
		}
	}
	if len(out.Points) > 0 {
		measured := true
		for _, row := range out.Points {
			for _, step := range row.Forecast {
				if step.Meta.DataSource != "measured" || step.Meta.Degraded || step.Meta.IsDemo {
					measured = false
				}
			}
		}
		if measured {
			out.Degraded = false
			out.Source = "iot"
			out.Quality = "good"
			out.DataSource = "measured"
			out.IsDemo = false
			out.Note = "预演只对照实测预报水位，未写入台账。"
		} else {
			out.Degraded = true
			out.Source = "mixed"
			out.Quality = "degraded"
			out.DataSource = "estimated"
			out.IsDemo = false
			out.Note = "预演含明确降级的估计水位，只作对照，不进入告警汇总，未写入台账。"
		}
	}
	return out
}

// t29hy2AllowsConclusion 顶托只接受实测，或明确标成降级的估计值。种子、演示和公式值不能出结论。
func t29hy2AllowsConclusion(dataSource string, degraded bool) bool {
	if dataSource == "measured" && !degraded {
		return true
	}
	return dataSource == "estimated" && degraded
}

// t29hy2CountBackpressure 告警汇总只计入实测结论。降级估计值可以展示，但不进汇总。
func t29hy2CountBackpressure(dataSource string, degraded bool, risk string) bool {
	if dataSource != "measured" || degraded {
		return false
	}
	switch risk {
	case "backed", "near", "river_warning":
		return true
	default:
		return false
	}
}

func t29hy2Backpressure(level, warning, stop float64) (string, float64) {
	return hydY10Backpressure(level, warning, stop), dispR2(stop - level)
}

func t29hy2ForecastUsable(steps []hydY10Forecast) bool {
	if len(steps) == 0 {
		return false
	}
	for _, step := range steps {
		if !t29hy2AllowsConclusion(step.Meta.DataSource, step.Meta.Degraded) {
			return false
		}
	}
	return true
}

func t29hy2FreshLimit(sampleSec int) time.Duration {
	limit := t29hy2FreshFloor
	if sampleSec > 0 {
		triple := time.Duration(sampleSec) * 3 * time.Second
		if triple > limit {
			limit = triple
		}
	}
	return limit
}

type t29hy2LatestRow struct {
	PointID   uint       `gorm:"column:point_id"`
	PlantID   uint       `gorm:"column:plant_id"`
	PointCode string     `gorm:"column:point_code"`
	Value     *float64   `gorm:"column:value"`
	Q         int8       `gorm:"column:q"`
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    *time.Time `gorm:"column:recv_ts"`
	Source    string     `gorm:"column:source"`
}

func t29hy2LoadLatest(db *gorm.DB, plantIDs []uint) []t29hy2LatestRow {
	if db == nil || len(plantIDs) == 0 || !db.Migrator().HasTable("iot_point_latest") {
		return nil
	}
	var rows []t29hy2LatestRow
	err := db.Raw(`SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source FROM iot_point_latest WHERE plant_id IN ?`, plantIDs).Scan(&rows).Error
	if err != nil {
		return nil
	}
	return rows
}

func t29hy2PropertySampleSeconds(db *gorm.DB, binds []IotBind) map[string]int {
	out := map[string]int{}
	if db == nil || len(binds) == 0 || !db.Migrator().HasTable(&IotProperty{}) {
		return out
	}
	products := make([]string, 0, len(binds))
	seen := map[string]bool{}
	for _, bind := range binds {
		if bind.ProductKey == "" || seen[bind.ProductKey] {
			continue
		}
		seen[bind.ProductKey] = true
		products = append(products, bind.ProductKey)
	}
	if len(products) == 0 {
		return out
	}
	var properties []IotProperty
	if db.Where("product_key IN ?", products).Find(&properties).Error != nil {
		return out
	}
	for _, property := range properties {
		out[property.ProductKey+":"+property.Code] = property.SampleSec
	}
	return out
}

func t29hy2RowMeasured(row t29hy2LatestRow, now time.Time, limit time.Duration) bool {
	if row.Value == nil || row.Q != 0 || strings.TrimSpace(row.Source) != "mqtt" || row.RecvTS == nil || limit <= 0 {
		return false
	}
	age := now.Sub(*row.RecvTS)
	if age < 0 {
		return true
	}
	return age <= limit
}

func t29hy2BestRow(rows []t29hy2LatestRow, match func(t29hy2LatestRow) bool, now time.Time, limit time.Duration) (t29hy2LatestRow, bool) {
	var best t29hy2LatestRow
	found := false
	for _, row := range rows {
		if !match(row) || !t29hy2RowMeasured(row, now, limit) || row.RecvTS == nil {
			continue
		}
		if !found || row.RecvTS.After(*best.RecvTS) {
			best = row
			found = true
		}
	}
	return best, found
}

func t29hy2SampleAt(row t29hy2LatestRow) time.Time {
	if row.DevTS != nil && !row.DevTS.IsZero() {
		return *row.DevTS
	}
	if row.RecvTS != nil {
		return *row.RecvTS
	}
	return time.Time{}
}

func t29hy2RowMatchesMonitor(row t29hy2LatestRow, point model.MonitorPoint, bind IotBind) bool {
	if row.PlantID != point.PlantID || row.Value == nil {
		return false
	}
	code := strings.TrimSpace(row.PointCode)
	if code == "" {
		return false
	}
	return code == point.Code || code == strings.TrimSpace(bind.IotCode) || code == strings.TrimSpace(bind.TargetCode)
}

func t29hy2MeasuredSamples(db *gorm.DB, plantIDs []uint, target, prop string, targetIDs []uint, now time.Time) map[uint]hydY10Sample {
	out := map[uint]hydY10Sample{}
	if db == nil || len(plantIDs) == 0 || len(targetIDs) == 0 {
		return out
	}
	if !db.Migrator().HasTable(&model.MonitorPoint{}) || !db.Migrator().HasTable(&IotBind{}) {
		return out
	}
	var points []model.MonitorPoint
	if db.Where("plant_id IN ? AND target = ? AND target_id IN ?", plantIDs, target, targetIDs).Find(&points).Error != nil || len(points) == 0 {
		return out
	}
	ids := make([]uint, 0, len(points))
	for _, point := range points {
		ids = append(ids, point.ID)
	}
	var binds []IotBind
	if db.Where("target = ? AND target_id IN ? AND prop_code = ?", "monitor", ids, prop).Find(&binds).Error != nil {
		return out
	}
	bindByPoint := map[uint]IotBind{}
	for _, bind := range binds {
		if _, ok := bindByPoint[bind.TargetID]; !ok {
			bindByPoint[bind.TargetID] = bind
		}
	}
	rows := t29hy2LoadLatest(db, plantIDs)
	sampleSecs := t29hy2PropertySampleSeconds(db, binds)
	for _, point := range points {
		bind, ok := bindByPoint[point.ID]
		if !ok || bind.TargetCode != point.Code {
			continue
		}
		limit := t29hy2FreshLimit(sampleSecs[bind.ProductKey+":"+bind.PropCode])
		row, found := t29hy2BestRow(rows, func(row t29hy2LatestRow) bool {
			return t29hy2RowMatchesMonitor(row, point, bind)
		}, now, limit)
		if !found {
			continue
		}
		out[point.TargetID] = hydY10Sample{Value: *row.Value, At: t29hy2SampleAt(row), Origin: "measured"}
	}
	return out
}

func t29hy2PumpRunSamples(db *gorm.DB, plantIDs []uint, devices []model.Device, now time.Time) map[uint]hydY10Sample {
	out := map[uint]hydY10Sample{}
	if db == nil || len(devices) == 0 || len(plantIDs) == 0 || !db.Migrator().HasTable(&IotBind{}) {
		return out
	}
	deviceIDs := make([]uint, 0, len(devices))
	deviceByID := map[uint]model.Device{}
	for _, device := range devices {
		deviceIDs = append(deviceIDs, device.ID)
		deviceByID[device.ID] = device
	}
	var binds []IotBind
	if db.Where("target = ? AND target_id IN ? AND prop_code = ?", "device", deviceIDs, "pump_run").Find(&binds).Error != nil {
		return out
	}
	bindByDevice := map[uint]IotBind{}
	for _, bind := range binds {
		if strings.TrimSpace(bind.TargetCode) == "" {
			continue
		}
		if _, ok := deviceByID[bind.TargetID]; ok {
			bindByDevice[bind.TargetID] = bind
		}
	}
	if len(bindByDevice) == 0 {
		return out
	}
	rows := t29hy2LoadLatest(db, plantIDs)
	sampleSecs := t29hy2PropertySampleSeconds(db, binds)
	for _, device := range devices {
		bind, ok := bindByDevice[device.ID]
		if !ok {
			continue
		}
		limit := t29hy2FreshLimit(sampleSecs[bind.ProductKey+":"+bind.PropCode])
		row, found := t29hy2BestRow(rows, func(row t29hy2LatestRow) bool {
			return t29hy2RowMatchesDevice(row, device, bind)
		}, now, limit)
		if !found {
			continue
		}
		out[device.ID] = hydY10Sample{Value: *row.Value, At: t29hy2SampleAt(row), Origin: "measured"}
	}
	return out
}

func t29hy2RowMatchesDevice(row t29hy2LatestRow, device model.Device, bind IotBind) bool {
	if row.PlantID != device.PlantID || row.Value == nil {
		return false
	}
	code := strings.TrimSpace(row.PointCode)
	if code == "" {
		return false
	}
	if row.PointID == device.ID && (code == bind.TargetCode || code == device.Code || code == strings.TrimSpace(bind.IotCode)) {
		return true
	}
	return code == strings.TrimSpace(bind.IotCode) || code == device.Code
}
