package handler

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"
)

type dispPumpSignal struct {
	Mode           string
	ModeSource     string
	ModeQuality    string
	RuntimeHours   []float64
	RuntimeSource  string
	RuntimeQuality string
}

type dispLevelSignal struct {
	Value   *float64
	Alert   float64
	Source  string
	Quality string
	DataTS  *time.Time
	Linked  bool
}

func dispFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func dispFloat(v float64) *float64 { r := dispR2(v); return &r }

type dispCurve struct {
	Points  []drCurvePt
	Source  string
	Quality string
}

func dispCurveRowSource(row DrStorageCurve) (string, string) {
	remark := strings.ToLower(row.Remark)
	if strings.Contains(remark, "测量") || strings.Contains(remark, "measured") {
		return "measured", "measured"
	}
	if strings.Contains(remark, "设计") || strings.Contains(remark, "design") {
		return "design", "ledger"
	}
	return "formula", "estimated"
}

func (h *H) dispStorageCurves(ids []uint) map[uint]dispCurve {
	var rows []DrStorageCurve
	h.DB.Where("plant_id IN ?", ids).Order("pool_id, level").Find(&rows)
	out := map[uint]dispCurve{}
	for _, row := range rows {
		if !dispFinite(row.Level) || !dispFinite(row.Volume) || row.Level < 0 || row.Volume < 0 {
			continue
		}
		curve := out[row.PoolID]
		source, quality := dispCurveRowSource(row)
		if curve.Source == "" {
			curve.Source, curve.Quality = source, quality
		} else if curve.Source != source {
			curve.Source, curve.Quality = "mixed", "estimated"
		}
		curve.Points = append(curve.Points, drCurvePt{Level: row.Level, Volume: row.Volume})
		out[row.PoolID] = curve
	}
	for id, curve := range out {
		valid := len(curve.Points) >= 2
		for i := 1; i < len(curve.Points); i++ {
			if curve.Points[i].Level <= curve.Points[i-1].Level || curve.Points[i].Volume < curve.Points[i-1].Volume {
				valid = false
			}
		}
		if !valid {
			delete(out, id)
		}
	}
	return out
}

func dispStorageFor(s model.PumpStation, level dispLevelSignal, curve dispCurve) dispStorageItem {
	if curve.Source == "" {
		curve.Source, curve.Quality = "formula", "estimated"
	}
	capacity := s.Capacity
	if !dispFinite(capacity) || capacity < 0 {
		capacity = 0
	}
	curveDataSource := "dr_storage_curves"
	if len(curve.Points) == 0 {
		curveDataSource = "formula:capacity×level/4.5"
	}
	out := dispStorageItem{ID: s.ID, Name: s.Name, PlantID: s.PlantID, Capacity: capacity, Level: level.Value, Status: s.Status, CurveSource: curve.Source, Source: curveDataSource + "+" + level.Source, Quality: level.Quality, LevelLinked: level.Linked, LevelQuality: level.Quality, CurvePoints: []dispCurvePoint{}}
	for _, point := range curve.Points {
		out.CurvePoints = append(out.CurvePoints, dispCurvePoint{Level: point.Level, Volume: point.Volume})
	}
	if level.Value == nil || !dispFinite(*level.Value) || capacity <= 0 {
		out.Quality = "missing"
		return out
	}
	volume := dispClamp(drCurveVolume(curve.Points, *level.Value, capacity), 0, capacity)
	out.Volume, out.Available = dispFloat(volume), dispFloat(capacity-volume)
	out.FillRate, out.AvailRate = dispFloat(volume/capacity*100), dispFloat((capacity-volume)/capacity*100)
	if level.Quality == "stale" {
		out.Quality = "stale"
	} else if curve.Quality != "measured" || level.Quality != "measured" {
		out.Quality = "estimated"
	}
	return out
}

func (h *H) dispD01Checks(plants []dispPlantLoad, stations []model.PumpStation, lvPts map[uint]model.MonitorPoint, rain dispRain, curves map[uint]dispCurve, now time.Time) []dispD01Check {
	out := make([]dispD01Check, 0, len(plants))
	for _, p := range plants {
		load := dispD01Item{Key: "load", Name: "厂负荷", Limit: dispOverloadLoad, Unit: "%", Source: p.Source, Quality: p.Quality, DataTS: p.DataTS}
		if p.HasData {
			load.Value = dispFloat(p.Load)
		}
		level := dispD01Item{Key: "level", Name: "泵站最高前池液位", Limit: dispLevelWarn, Unit: "m", Source: "missing", Quality: "missing"}
		storage := dispD01Item{Key: "storage", Name: "调蓄可用容积率", Limit: 20, Unit: "%", Source: "dr_storage_curves", Quality: "missing"}
		capacity, available := 0.0, 0.0
		complete, storageEstimated, storageStale := true, false, false
		levelSources := map[string]bool{}
		levelMissing, levelStale, levelEstimated := false, false, false
		for _, s := range stations {
			if s.PlantID != p.ID || s.Kind == "rain" {
				continue
			}
			signal := h.dispStationLevelSignal(s, lvPts, now)
			if s.Kind == "storage" {
				item := dispStorageFor(s, signal, curves[s.ID])
				capacity += s.Capacity
				if item.Available == nil || item.Quality == "stale" {
					complete = false
					storageStale = storageStale || item.Quality == "stale"
				} else {
					available += *item.Available
				}
				storageEstimated = storageEstimated || item.Quality != "measured"
				continue
			}
			if signal.Quality == "missing" {
				levelMissing = true
			} else if signal.Quality == "stale" {
				levelStale = true
			} else if signal.Quality != "measured" {
				levelEstimated = true
			}
			if signal.Source != "" {
				levelSources[signal.Source] = true
			}
			if signal.Value != nil && (level.Value == nil || *signal.Value > *level.Value) {
				level.Value, level.DataTS = signal.Value, signal.DataTS
			}
		}
		if level.Value != nil {
			sources := make([]string, 0, len(levelSources))
			for source := range levelSources {
				sources = append(sources, source)
			}
			sort.Strings(sources)
			level.Source = strings.Join(sources, "+")
			switch {
			case levelMissing:
				level.Quality = "missing"
			case levelStale:
				level.Quality = "stale"
			case levelEstimated:
				level.Quality = "estimated"
			default:
				level.Quality = "measured"
			}
		}
		if capacity > 0 && complete {
			storage.Value, storage.Quality = dispFloat(available/capacity*100), "measured"
			if storageEstimated {
				storage.Quality = "estimated"
			}
		}
		if storageStale {
			storage.Quality = "stale"
		}
		rainItem := dispD01Item{Key: "rain", Name: "近6h+未来6h降雨", Limit: 5, Unit: "mm", Source: rain.Source, Quality: rain.Quality}
		if rain.Quality != "missing" {
			rainItem.Value = dispFloat(rain.Recent6h + rain.Forecast6h)
		}
		items := []dispD01Item{load, level, storage, rainItem}
		check := dispD01Check{PlantID: p.ID, PlantName: p.Short, Qualified: true, Items: items, Source: "D01:load>=85 AND level>=3.2 AND storage<=20 AND rain>=5", Quality: "measured"}
		for i := range check.Items {
			item := &check.Items[i]
			item.Status = "normal"
			if item.Value == nil || item.Quality == "missing" || item.Quality == "stale" {
				item.Status = item.Quality
				check.Qualified = false
				continue
			}
			item.Exceeded = *item.Value >= item.Limit
			if item.Key == "storage" {
				item.Exceeded = *item.Value <= item.Limit
			}
			if item.Exceeded {
				item.Status = "exceeded"
			} else {
				check.Qualified = false
			}
			if item.Quality != "measured" {
				check.Estimated = true
			}
		}
		if check.Estimated {
			check.Quality = "estimated"
		}
		out = append(out, check)
	}
	return out
}

func (h *H) dispStationLevelSignal(s model.PumpStation, points map[uint]model.MonitorPoint, now time.Time) dispLevelSignal {
	result := dispLevelSignal{Alert: dispLevelAlert, Source: "missing", Quality: "missing"}
	p, hasPoint := points[s.ID]
	result.Linked = hasPoint
	if hasPoint && p.Limit > 0 {
		result.Alert = p.Limit
	}
	if hasPoint && p.Online {
		if value, source, ts, ok := dispLatestMonitorSample(h, p, now); ok {
			result.Value, result.Source, result.DataTS = &value, source, ts
			if ts != nil && now.Sub(*ts) > 3*time.Hour {
				result.Quality = "stale"
			} else if source == "monitor_readings" {
				result.Quality = "measured"
			} else {
				result.Quality = "estimated"
			}
			return result
		}
		if dispFinite(p.Last) && p.Last > 0 {
			value := p.Last
			result.Value, result.Source, result.Quality = &value, "monitor_points_snapshot", "estimated"
			return result
		}
	}
	if dispFinite(s.Level) && s.Level > 0 {
		value := s.Level
		result.Value, result.Source, result.Quality = &value, "pump_station_archive", "estimated"
	}
	return result
}

func (h *H) dispStorageLevelCoverage(stations []model.PumpStation, levelPoints map[uint]model.MonitorPoint, from, to time.Time) map[uint]dispTimeCoverage {
	type stationPoint struct {
		plantID   uint
		stationID uint
	}
	pointOwners := map[uint]stationPoint{}
	stationCounts := map[uint]int{}
	for _, station := range stations {
		if station.Kind != "storage" {
			continue
		}
		stationCounts[station.PlantID]++
		if point, ok := levelPoints[station.ID]; ok {
			pointOwners[point.ID] = stationPoint{plantID: station.PlantID, stationID: station.ID}
		}
	}
	coverage := map[uint]dispTimeCoverage{}
	for plantID, count := range stationCounts {
		coverage[plantID] = dispTimeCoverage{Expected: count * dispBalHours, From: from, To: to}
	}
	pointIDs := make([]uint, 0, len(pointOwners))
	for id := range pointOwners {
		pointIDs = append(pointIDs, id)
	}
	if len(pointIDs) == 0 {
		return coverage
	}
	var readings []model.MonitorReading
	h.DB.Select("point_id, ts").Where("point_id IN ? AND ts > ? AND ts <= ?", pointIDs, from, to).Find(&readings)
	samplesByPlant := map[uint]int{}
	stationHour := map[string]bool{}
	for _, reading := range readings {
		owner := pointOwners[reading.PointID]
		hour := reading.TS.Truncate(time.Hour).Unix()
		key := fmt.Sprintf("%d:%d", owner.stationID, hour)
		if stationHour[key] {
			continue
		}
		stationHour[key] = true
		samplesByPlant[owner.plantID]++
	}
	for plantID, samples := range samplesByPlant {
		row := coverage[plantID]
		row.Samples = samples
		if row.Expected > 0 {
			row.Percent = dispR2(float64(row.Samples) / float64(row.Expected) * 100)
		}
		coverage[plantID] = row
	}
	return coverage
}

func (h *H) dispRiverAssociationCoverage(ids []uint, now time.Time) dispRiverCoverage {
	out := dispRiverCoverage{Source: "hyd_levees+river_name", Quality: "estimated"}
	groups := h.drJointLeveeGroups(now.Truncate(time.Hour))
	countRiver := func(river string) {
		if strings.TrimSpace(river) == "" {
			return
		}
		out.Total++
		if len(drJointLeveeGroup(groups, river)) > 0 {
			out.Linked++
		} else {
			out.Missing++
		}
	}
	var outs []model.Outfall
	h.DB.Select("id, plant_id, river").Where("plant_id IN ?", ids).Find(&outs)
	for _, row := range outs {
		countRiver(row.River)
	}
	waterlogs, _ := h.drWaterlogSnapshot(ids)
	for _, row := range waterlogs {
		countRiver(row.River)
	}
	if out.Total > 0 {
		out.Percent = dispR2(float64(out.Linked) / float64(out.Total) * 100)
	}
	return out
}

type dispRuntimePoint struct {
	index   int
	value   float64
	source  string
	quality string
}

func dispStringKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// dispPumpSignals reads optional mode/runtime points bound to pump stations.
// Unreported values use fixed ID-based demo runtimes and the existing rule inference.
func (h *H) dispPumpSignals(stations []model.PumpStation, now time.Time, rain6 float64) map[uint]dispPumpSignal {
	out := make(map[uint]dispPumpSignal, len(stations))
	if len(stations) == 0 {
		return out
	}
	plantIDs := make([]uint, 0, len(stations))
	plantSeen := map[uint]bool{}
	stationIDs := make([]uint, 0, len(stations))
	stationByID := make(map[uint]model.PumpStation, len(stations))
	for _, s := range stations {
		if s.Kind == "storage" {
			continue
		}
		stationIDs = append(stationIDs, s.ID)
		if !plantSeen[s.PlantID] {
			plantIDs = append(plantIDs, s.PlantID)
			plantSeen[s.PlantID] = true
		}
		stationByID[s.ID] = s
	}
	points := []model.MonitorPoint{}
	if len(stationIDs) > 0 {
		h.DB.Where("plant_id IN ? AND target = ? AND target_id IN ?", plantIDs, "pump", stationIDs).Order("target_id, id").Find(&points)
	}
	type signalValue struct {
		value   float64
		source  string
		quality string
	}
	modes := map[uint]signalValue{}
	runtimes := map[uint][]dispRuntimePoint{}
	for _, p := range points {
		key := strings.ToLower(strings.TrimSpace(p.Code + " " + p.Name))
		modePoint := strings.Contains(key, "mode") || strings.Contains(key, "模式") || strings.Contains(key, "运行方式")
		runtimePoint := strings.Contains(key, "runtime") || strings.Contains(key, "run_hours") || strings.Contains(key, "runhour") || strings.Contains(key, "运行时长") || strings.Contains(key, "累计运行")
		if !modePoint && !runtimePoint {
			continue
		}
		value, source, ts, ok := dispLatestMonitorSample(h, p, now)
		if !ok {
			continue
		}
		quality := "estimated"
		if source == "monitor_readings" {
			quality = "measured"
			if ts != nil && now.Sub(*ts) > 3*time.Hour {
				quality = "stale"
			}
		}
		if modePoint {
			modes[p.TargetID] = signalValue{value: value, source: source, quality: quality}
		}
		if runtimePoint && value >= 0 {
			runtimes[p.TargetID] = append(runtimes[p.TargetID], dispRuntimePoint{index: dispRuntimeIndex(key), value: value, source: source, quality: quality})
		}
	}
	levelPoints := h.dispLevelPoints(plantIDs)
	for id, s := range stationByID {
		count := s.PumpCount
		if count < 1 {
			count = 1
		}
		sig := dispPumpSignal{}
		if value, ok := modes[id]; ok {
			if mode := dispModeFromSignal(value.value); mode != "" {
				sig.Mode, sig.ModeSource, sig.ModeQuality = mode, value.source, value.quality
			}
		}
		if sig.Mode == "" {
			level := h.dispStationLevelSignal(s, levelPoints, now)
			levelValue := s.Level
			if level.Value != nil {
				levelValue = *level.Value
			}
			_, hasLevelPoint := levelPoints[id]
			offline := hasLevelPoint && !levelPoints[id].Online
			sig.Mode = dispPumpMode(s, levelValue, offline, rain6)
			sig.ModeSource, sig.ModeQuality = "rule:status+level+rain", "estimated"
		}
		rows := runtimes[id]
		uniqueIndexes := map[int]bool{}
		validIndexes := len(rows) >= count
		for _, row := range rows {
			if row.index < 1 || uniqueIndexes[row.index] {
				validIndexes = false
			}
			uniqueIndexes[row.index] = true
		}
		if validIndexes {
			sort.Slice(rows, func(i, j int) bool {
				if rows[i].index != rows[j].index {
					return rows[i].index < rows[j].index
				}
				return rows[i].value < rows[j].value
			})
			sig.RuntimeQuality = "measured"
			runtimeSources := map[string]bool{}
			for _, r := range rows[:count] {
				sig.RuntimeHours = append(sig.RuntimeHours, dispR2(r.value))
				runtimeSources[r.source] = true
				if r.quality != "measured" {
					sig.RuntimeQuality = r.quality
				}
			}
			sig.RuntimeSource = strings.Join(dispStringKeys(runtimeSources), "+")
		} else {
			sig.RuntimeHours = make([]float64, count)
			for i := 0; i < count; i++ {
				sig.RuntimeHours[i] = float64((uint64(id)*97 + uint64(i+1)*211) % 6000)
			}
			sig.RuntimeSource, sig.RuntimeQuality = "deterministic_demo", "demo"
		}
		out[id] = sig
	}
	return out
}

func dispLatestMonitorSample(h *H, p model.MonitorPoint, now time.Time) (float64, string, *time.Time, bool) {
	var reading model.MonitorReading
	if err := h.DB.Where("point_id = ? AND ts <= ?", p.ID, now).Order("ts DESC").First(&reading).Error; err == nil {
		if dispFinite(reading.Value) {
			ts := reading.TS
			return reading.Value, "monitor_readings", &ts, true
		}
	}
	if p.Online && dispFinite(p.Last) {
		return p.Last, "monitor_points_snapshot", nil, true
	}
	return 0, "", nil, false
}

func dispModeFromSignal(v float64) string {
	code := int(v)
	if float64(code) != v {
		return ""
	}
	return map[int]string{1: "economic", 2: "full", 3: "joint", 4: "preset", 5: "local"}[code]
}

func dispRuntimeIndex(key string) int {
	start := len(key)
	for start > 0 && key[start-1] >= '0' && key[start-1] <= '9' {
		start--
	}
	if start == len(key) {
		return 0
	}
	index, err := strconv.Atoi(key[start:])
	if err != nil {
		return 0
	}
	return index
}

type drPlantLedgerEdge struct {
	From      uint
	To        uint
	Diameter  int
	Capacity  float64
	Source    string
	SegmentID uint
	Coords    [][2]float64
}

// drPlantLedgerEdges derives only upstream-to-downstream edges whose actual pipe
// segment endpoints belong to different plants. A persisted link without a current
// pipe segment is ignored, so stale rows cannot create a route.
func (h *H) drPlantLedgerEdges(ids []uint) []drPlantLedgerEdge {
	if len(ids) == 0 {
		return []drPlantLedgerEdge{}
	}
	var manholes []model.Manhole
	if err := h.DB.Where("plant_id IN ?", ids).Find(&manholes).Error; err != nil {
		return []drPlantLedgerEdge{}
	}
	plantByManhole := make(map[uint]uint, len(manholes))
	manholeIDs := make([]uint, 0, len(manholes))
	for _, m := range manholes {
		plantByManhole[m.ID] = m.PlantID
		manholeIDs = append(manholeIDs, m.ID)
	}
	if len(manholeIDs) == 0 {
		return []drPlantLedgerEdge{}
	}
	var segs []model.PipeSegment
	if err := h.DB.Where("up_id IN ? AND down_id IN ? AND up_id <> down_id", manholeIDs, manholeIDs).Order("id").Find(&segs).Error; err != nil {
		return []drPlantLedgerEdge{}
	}
	pairs := map[string]drPlantLedgerEdge{}
	for _, s := range segs {
		from, to := plantByManhole[s.UpID], plantByManhole[s.DownID]
		if from == 0 || to == 0 || from == to {
			continue
		}
		key := fmt.Sprintf("%d:%d", from, to)
		row, ok := pairs[key]
		if !ok {
			row = drPlantLedgerEdge{From: from, To: to, SegmentID: s.ID, Source: fmt.Sprintf("pipe_segments #%d，manholes #%d→#%d", s.ID, s.UpID, s.DownID), Coords: [][2]float64{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}}}
		}
		if s.Diameter > row.Diameter {
			row.Diameter = s.Diameter
		}
		if !ok || s.ID < row.SegmentID {
			row.SegmentID = s.ID
			row.Coords = [][2]float64{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}}
		}
		pairs[key] = row
	}
	var saved []DrPlantLink
	h.DB.Where("from_plant_id IN ? AND to_plant_id IN ?", ids, ids).Find(&saved)
	savedByPair := map[string]DrPlantLink{}
	for _, l := range saved {
		savedByPair[fmt.Sprintf("%d:%d", l.FromPlantID, l.ToPlantID)] = l
	}
	out := make([]drPlantLedgerEdge, 0, len(pairs))
	for key, edge := range pairs {
		edge.Capacity = drLinkCapacityM3h(edge.Diameter)
		if saved, ok := savedByPair[key]; ok {
			if saved.Capacity > 0 {
				edge.Capacity = saved.Capacity
			}
			if saved.Source != "" {
				edge.Source += "；" + saved.Source
			}
		}
		out = append(out, edge)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}
