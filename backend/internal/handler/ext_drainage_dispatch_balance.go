package handler

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func dispMetricTotal(values map[int64]float64) float64 {
	var total float64
	for _, value := range values {
		total += value
	}
	return total
}

func dispEstimatedMeta(source string, coverage dispTimeCoverage, available bool) dispDataMeta {
	quality := "missing"
	if available {
		quality = "estimated"
	}
	return dispDataMeta{Source: source, Quality: quality, Coverage: coverage}
}

func dispCoverageIntersection(a, b dispTimeCoverage) dispTimeCoverage {
	percent := math.Min(a.Percent, b.Percent)
	expected := dispBalHours
	samples := int(math.Round(float64(expected) * percent / 100))
	return dispTimeCoverage{Samples: samples, Expected: expected, Percent: dispR2(percent), From: a.From, To: a.To}
}

type dispMatchedFlux struct {
	Flux   dispFlux
	Volume float64
}

func dispFluxFromMatchedSeries(concentrations, flow map[int64]float64, flowFactor float64, source string, expected int, from, to time.Time) dispMatchedFlux {
	var massKG, volumeM3 float64
	samples := 0
	for ts, rate := range flow {
		concentration, ok := concentrations[ts]
		if !ok || rate <= 0 || concentration < 0 || math.IsNaN(concentration) || math.IsInf(concentration, 0) {
			continue
		}
		volume := rate * flowFactor
		volumeM3 += volume
		massKG += concentration * volume * 0.001
		samples++
	}
	coverage := dispTimeCoverage{Samples: samples, Expected: expected, From: from, To: to}
	if expected > 0 {
		coverage.Percent = dispR2(float64(samples) / float64(expected) * 100)
	}
	quality := "missing"
	if samples > 0 {
		switch {
		case flowFactor != 1:
			quality = "estimated"
		case samples < expected:
			quality = "partial"
		default:
			quality = "measured"
		}
	}
	flux := dispFlux{Est: quality != "measured", Source: source, Quality: quality, Coverage: coverage}
	matchedVolume := volumeM3 / 1e4
	if samples > 0 && volumeM3 > 0 {
		flux.Conc = dispR2(massKG * 1000 / volumeM3)
		flux.Flux = dispR2(massKG)
	}
	return dispMatchedFlux{Flux: flux, Volume: matchedVolume}
}

func dispMissingFlux(source string, coverage dispTimeCoverage) dispFlux {
	return dispFlux{Est: true, Source: source, Quality: "missing", Coverage: coverage}
}

func dispMergeSources(sources map[string]bool) string {
	values := make([]string, 0, len(sources))
	for source := range sources {
		if source != "" {
			values = append(values, source)
		}
	}
	sort.Strings(values)
	if len(values) == 0 {
		return "missing"
	}
	return strings.Join(values, "+")
}

func (h *H) dispMeasuredOverflow(ids []uint, from, to time.Time) (map[uint]map[int64]float64, map[uint]dispDataMeta) {
	flows := map[uint]map[int64]float64{}
	metadata := map[uint]dispDataMeta{}
	var points []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND target = ? AND (kind = ? OR unit = ?)", ids, "outfall", "flow", "m³/h").Find(&points)
	pointByID := map[uint]model.MonitorPoint{}
	pointIDs := make([]uint, 0, len(points))
	for _, point := range points {
		key := strings.ToLower(point.Code + " " + point.Name)
		if !strings.Contains(key, "overflow_flow") && !strings.Contains(key, "溢流流量") {
			continue
		}
		pointByID[point.ID] = point
		pointIDs = append(pointIDs, point.ID)
	}
	if len(pointIDs) == 0 {
		return flows, metadata
	}
	var readings []model.MonitorReading
	h.DB.Where("point_id IN ? AND ts > ? AND ts <= ?", pointIDs, from, to).Order("ts").Find(&readings)
	sums, counts := map[uint]map[int64]float64{}, map[uint]map[int64]int{}
	for _, reading := range readings {
		if reading.Value < 0 || math.IsNaN(reading.Value) || math.IsInf(reading.Value, 0) {
			continue
		}
		if sums[reading.PointID] == nil {
			sums[reading.PointID], counts[reading.PointID] = map[int64]float64{}, map[int64]int{}
		}
		hour := reading.TS.Truncate(time.Hour).Unix()
		sums[reading.PointID][hour] += reading.Value
		counts[reading.PointID][hour]++
	}
	for pointID, values := range sums {
		point := pointByID[pointID]
		if flows[point.PlantID] == nil {
			flows[point.PlantID] = map[int64]float64{}
		}
		for hour, total := range values {
			flows[point.PlantID][hour] += total / float64(counts[pointID][hour])
		}
	}
	for plantID, values := range flows {
		metadata[plantID] = dispMeta("monitor_readings:outfall_overflow_flow", values, dispBalHours, from, to)
	}
	return flows, metadata
}

// drDispatchBalance builds a traceable measured/estimated balance. Water quality
// fluxes use only hours where concentration and flow match; unmonitored stages
// stay missing instead of inheriting an upstream concentration.
func (h *H) drDispatchBalance(c *gin.Context) {
	data, err := h.drDispatchBalanceData(mw.Get(c))
	if err != nil {
		crossDomainRespondErr(c, err)
		return
	}
	resp.OK(c, data)
}

func (h *H) drDispatchBalanceData(sc *mw.Scope) (map[string]any, error) {
	ids := sc.PlantIDs
	now := time.Now()
	from := now.Add(-dispBalHours * time.Hour)
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Find(&zones)
	area := map[uint]float64{}
	for _, zone := range zones {
		area[zone.PlantID] += zone.AreaKm2
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	levelPoints := h.dispLevelPoints(ids)
	curves := h.dispStorageCurves(ids)
	storageCoverage := h.dispStorageLevelCoverage(stations, levelPoints, from, now)
	liftCapacity := map[uint]float64{}
	storageAvailable := map[uint]float64{}
	storageSourceParts := map[uint]map[string]bool{}
	storageAssets, storageKnown := map[uint]int{}, map[uint]int{}
	for _, station := range stations {
		if station.Kind == "storage" {
			storageAssets[station.PlantID]++
			signal := h.dispStationLevelSignal(station, levelPoints, now)
			item := dispStorageFor(station, signal, curves[station.ID])
			if storageSourceParts[station.PlantID] == nil {
				storageSourceParts[station.PlantID] = map[string]bool{}
			}
			storageSourceParts[station.PlantID][item.Source] = true
			if item.Available != nil {
				storageAvailable[station.PlantID] += *item.Available / 1e4
				storageKnown[station.PlantID]++
			}
		} else if (station.Kind == "sewage" || station.Kind == "integrated") && station.Status == "running" {
			liftCapacity[station.PlantID] += station.Capacity * dispBalHours / 1e4
		}
	}

	codes := []string{"inflow", "outflow", "cod_in", "nh3_in", "cod_out", "nh3_out"}
	var points []model.MetricPoint
	h.DB.Where("plant_id IN ? AND code IN ? AND ts > ? AND ts <= ?", ids, codes, from, now).Find(&points)
	series := map[uint]map[string]map[int64]float64{}
	counts := map[uint]map[string]map[int64]int{}
	for _, point := range points {
		if math.IsNaN(point.Value) || math.IsInf(point.Value, 0) || point.Value < 0 {
			continue
		}
		if series[point.PlantID] == nil {
			series[point.PlantID] = map[string]map[int64]float64{}
			counts[point.PlantID] = map[string]map[int64]int{}
		}
		if series[point.PlantID][point.Code] == nil {
			series[point.PlantID][point.Code] = map[int64]float64{}
			counts[point.PlantID][point.Code] = map[int64]int{}
		}
		hour := point.TS.Truncate(time.Hour).Unix()
		series[point.PlantID][point.Code][hour] += point.Value
		counts[point.PlantID][point.Code][hour]++
	}
	for plantID, metrics := range series {
		for code, hours := range metrics {
			for hour, total := range hours {
				hours[hour] = total / float64(counts[plantID][code][hour])
			}
		}
	}
	overflowFlow, overflowMeta := h.dispMeasuredOverflow(ids, from, now)

	stages := []struct{ Key, Label string }{{"zone", "片区入流"}, {"lift", "泵站提升"}, {"plant_in", "进厂"}, {"plant_out", "出厂"}, {"river", "排河"}}
	var totalVolume, totalCOD, totalNH3 [5]float64
	var codMatchedVolume, nh3MatchedVolume [5]float64
	var volumeSamples, volumeExpected [5]int
	var volumeAvailable [5]int
	var volumeAllMeasured [5]bool
	var codSamples, nh3Samples [5]int
	var codAny, nh3Any [5]bool
	var codAllMeasured, nh3AllMeasured [5]bool
	codSources, nh3Sources := [5]map[string]bool{}, [5]map[string]bool{}
	for i := range volumeAllMeasured {
		volumeAllMeasured[i], codAllMeasured[i], nh3AllMeasured[i] = true, true, true
		codSources[i], nh3Sources[i] = map[string]bool{}, map[string]bool{}
	}
	nodes, links := []dispSankeyNode{}, []dispSankeyLink{}
	addNode := func(id, name, stage string, plantID uint, value float64, meta dispDataMeta) {
		if dispR2(value) > 0 {
			nodes = append(nodes, dispSankeyNode{ID: id, Name: name, Stage: stage, PlantID: plantID, Value: dispR2(value), Est: meta.Quality != "measured", Caliber: dispCaliber, Source: meta.Source, Quality: meta.Quality, Coverage: meta.Coverage})
		}
	}
	addLink := func(source, target string, value float64) {
		if dispR2(value) > 0 {
			links = append(links, dispSankeyLink{Source: source, Target: target, Value: dispR2(value), Est: true, Origin: "balance_model", Quality: "estimated"})
		}
	}
	out := []dispBalPlant{}
	var sumIn, sumOut, sumRiver float64
	closureSamples := 0
	for _, plant := range plants {
		values := series[plant.ID]
		inflow, outflow := values["inflow"], values["outflow"]
		inMeta := dispMeta("metric_points:inflow", inflow, dispBalHours, from, now)
		outMeta := dispMeta("metric_points:outflow", outflow, dispBalHours, from, now)
		closureSamples += inMeta.Coverage.Samples
		plantIn := dispMetricTotal(inflow) / 1e4
		if inMeta.Quality == "missing" {
			plantIn = 0
		}
		plantOut := 0.0
		plantOutMeta := outMeta
		if outMeta.Quality != "missing" {
			plantOut = dispMetricTotal(outflow) / 1e4
		} else if inMeta.Quality != "missing" {
			plantOut = plantIn * dispPlantOutRatio
			plantOutMeta = dispEstimatedMeta("balance_model:inflow×plant_out_ratio", inMeta.Coverage, true)
		}
		flowValues := make([]float64, 0, len(inflow))
		for _, value := range inflow {
			flowValues = append(flowValues, value)
		}
		dry := 0.0
		if len(flowValues) > 0 {
			sort.Float64s(flowValues)
			dry = flowValues[len(flowValues)/4] * dispBalHours / 1e4
		}
		_, rainHours, _ := h.drRainHourly([]uint{plant.ID}, dispBalHours)
		rain24 := dispMetricTotal(rainHours)
		rainCoverage := dispTimeCoverageFromValues(rainHours, dispBalHours, from, now)
		runoff := rain24 * area[plant.ID] * 1000 * dispRunoffCoef / 1e4
		zoneIn := dry + runoff
		zoneCoverage := dispTimeCoverage{Samples: inMeta.Coverage.Samples + rainCoverage.Samples, Expected: inMeta.Coverage.Expected + rainCoverage.Expected, From: from, To: now}
		if zoneCoverage.Expected > 0 {
			zoneCoverage.Percent = dispR2(float64(zoneCoverage.Samples) / float64(zoneCoverage.Expected) * 100)
		}
		zoneAvailable := inMeta.Quality != "missing" || rainCoverage.Samples > 0
		zoneMeta := dispEstimatedMeta("balance_model:inflow_P25+rainfall×area×runoff_coefficient", zoneCoverage, zoneAvailable)
		lift, gravity, stored, cso := dispBalanceSplit(zoneIn, plantIn, liftCapacity[plant.ID], storageAvailable[plant.ID])
		liftCoverage := dispTimeCoverage{Expected: dispBalHours, From: from, To: now}
		liftMeta := dispEstimatedMeta("pump_station.capacity+status", liftCoverage, liftCapacity[plant.ID] > 0)
		poolCoverage := storageCoverage[plant.ID]
		storageMeta := dispEstimatedMeta(dispMergeSources(storageSourceParts[plant.ID]), poolCoverage, storageKnown[plant.ID] > 0)
		if storageKnown[plant.ID] > 0 && storageKnown[plant.ID] < storageAssets[plant.ID] {
			storageMeta.Quality = "partial"
		}
		storageMeta.Quality = "estimated" // the 24-hour storage delta is allocated by the balance model
		if storageKnown[plant.ID] > 0 && storageKnown[plant.ID] < storageAssets[plant.ID] {
			storageMeta.Quality = "partial"
		}
		gravityCoverage := inMeta.Coverage
		gravityMeta := dispEstimatedMeta("balance_model:plant_in−lift", gravityCoverage, inMeta.Quality != "missing")
		csoAvailable := zoneMeta.Quality != "missing" && inMeta.Quality != "missing"
		csoMeta := dispEstimatedMeta("balance_model:zone_in−plant_in−storage", zoneCoverage, csoAvailable)
		if measured, ok := overflowMeta[plant.ID]; ok && measured.Coverage.Samples > 0 {
			cso = dispMetricTotal(overflowFlow[plant.ID]) / 1e4
			csoMeta = measured
			stored = math.Min(math.Max(0, zoneIn-plantIn-cso), storageAvailable[plant.ID])
		}
		river := plantOut + cso
		riverCoverage := dispCoverageIntersection(plantOutMeta.Coverage, csoMeta.Coverage)
		riverMeta := dispEstimatedMeta("balance_model:outflow+cso", riverCoverage, plantOutMeta.Quality != "missing" && csoMeta.Quality != "missing")
		if cso == 0 {
			riverMeta = plantOutMeta
		}
		measures := map[string]dispDataMeta{
			"zoneIn": zoneMeta, "lift": liftMeta, "gravity": gravityMeta, "plantIn": inMeta,
			"plantOut": plantOutMeta, "storage": storageMeta, "cso": csoMeta, "river": riverMeta,
		}
		codIn := dispFluxFromMatchedSeries(values["cod_in"], inflow, 1, "metric_points:cod_in+metric_points:inflow", dispBalHours, from, now)
		nh3In := dispFluxFromMatchedSeries(values["nh3_in"], inflow, 1, "metric_points:nh3_in+metric_points:inflow", dispBalHours, from, now)
		outFlow, outFlowFactor := outflow, 1.0
		outFlowCode := "metric_points:outflow"
		if outMeta.Quality == "missing" {
			outFlow, outFlowFactor = inflow, dispPlantOutRatio
			outFlowCode = "balance_model:inflow×plant_out_ratio"
		}
		codOut := dispFluxFromMatchedSeries(values["cod_out"], outFlow, outFlowFactor, "metric_points:cod_out+"+outFlowCode, dispBalHours, from, now)
		nh3Out := dispFluxFromMatchedSeries(values["nh3_out"], outFlow, outFlowFactor, "metric_points:nh3_out+"+outFlowCode, dispBalHours, from, now)
		codFlux := [5]dispFlux{
			dispMissingFlux("no_segment_cod_monitoring", zoneCoverage),
			dispMissingFlux("no_segment_cod_monitoring", liftCoverage),
			codIn.Flux, codOut.Flux,
			dispMissingFlux("no_river_cod_monitoring", riverCoverage),
		}
		codMatched := [5]float64{0, 0, codIn.Volume, codOut.Volume, 0}
		nh3Matched := [5]float64{0, 0, nh3In.Volume, nh3Out.Volume, 0}
		nh3Flux := [5]dispFlux{
			dispMissingFlux("no_segment_nh3_monitoring", zoneCoverage),
			dispMissingFlux("no_segment_nh3_monitoring", liftCoverage),
			nh3In.Flux, nh3Out.Flux,
			dispMissingFlux("no_river_nh3_monitoring", riverCoverage),
		}
		if cso == 0 {
			codFlux[4], nh3Flux[4] = codOut.Flux, nh3Out.Flux
		}
		volumes := [5]float64{zoneIn, lift, plantIn, plantOut, river}
		volumeMeta := [5]dispDataMeta{zoneMeta, liftMeta, inMeta, plantOutMeta, riverMeta}
		profile := make([]dispProfRow, 0, len(stages))
		for i, stage := range stages {
			profile = append(profile, dispProfRow{Stage: stage.Key, Label: stage.Label, Volume: dispR2(volumes[i]), VolumeSource: volumeMeta[i].Source, VolumeQuality: volumeMeta[i].Quality, Coverage: volumeMeta[i].Coverage, COD: codFlux[i], NH3: nh3Flux[i]})
			totalVolume[i] += volumes[i]
			volumeSamples[i] += volumeMeta[i].Coverage.Samples
			volumeExpected[i] += volumeMeta[i].Coverage.Expected
			if volumeMeta[i].Quality != "missing" {
				volumeAvailable[i]++
			}
			if volumeMeta[i].Quality != "measured" {
				volumeAllMeasured[i] = false
			}
			for _, item := range []struct {
				flux          dispFlux
				mass          *float64
				matchedVolume *float64
				volume        float64
				samples       *int
				any           *bool
				allMeasured   *bool
				sources       map[string]bool
			}{{codFlux[i], &totalCOD[i], &codMatchedVolume[i], codMatched[i], &codSamples[i], &codAny[i], &codAllMeasured[i], codSources[i]}, {nh3Flux[i], &totalNH3[i], &nh3MatchedVolume[i], nh3Matched[i], &nh3Samples[i], &nh3Any[i], &nh3AllMeasured[i], nh3Sources[i]}} {
				if item.flux.Quality == "missing" {
					*item.allMeasured = false
					continue
				}
				*item.any = true
				*item.mass += item.flux.Flux
				*item.matchedVolume += item.volume
				*item.samples += item.flux.Coverage.Samples
				item.sources[item.flux.Source] = true
				if item.flux.Quality != "measured" {
					*item.allMeasured = false
				}
			}
		}

		outSum := plantIn + stored + cso
		diff := zoneIn - outSum
		rate := 0.0
		if zoneIn > 0 {
			rate = diff / zoneIn * 100
		}
		sumIn += zoneIn
		sumOut += outSum
		sumRiver += river
		name := plant.ShortName
		if name == "" {
			name = plant.Name
		}
		out = append(out, dispBalPlant{ID: plant.ID, Name: name, Rain24h: dispR2(rain24), ZoneIn: dispR2(zoneIn), Lift: dispR2(lift), Gravity: dispR2(gravity), PlantIn: dispR2(plantIn), CSO: dispR2(cso), Storage: dispR2(stored), Out: dispR2(plantOut), ClosureDiff: dispR2(diff), ClosureRate: dispR2(rate), Measures: measures, Profile: profile})
		zoneID, liftID, gravityID := dispNodeID("zone", plant.ID), dispNodeID("lift", plant.ID), dispNodeID("gravity", plant.ID)
		plantID, storageID, csoID, outID := dispNodeID("plant", plant.ID), dispNodeID("storage", plant.ID), dispNodeID("cso", plant.ID), dispNodeID("out", plant.ID)
		addNode(zoneID, name+"片区", "zone", plant.ID, zoneIn, zoneMeta)
		addNode(liftID, name+"提升泵站", "lift", plant.ID, lift, liftMeta)
		addNode(gravityID, name+"重力直入", "gravity", plant.ID, gravity, gravityMeta)
		addNode(plantID, name+"进厂", "plant", plant.ID, plantIn, inMeta)
		addNode(storageID, name+"调蓄", "storage", plant.ID, stored, storageMeta)
		addNode(csoID, name+"溢流(CSO)", "cso", plant.ID, cso, csoMeta)
		addNode(outID, name+"出厂", "out", plant.ID, plantOut, plantOutMeta)
		addLink(zoneID, liftID, lift)
		addLink(liftID, plantID, lift)
		addLink(zoneID, gravityID, gravity)
		addLink(gravityID, plantID, gravity)
		addLink(zoneID, storageID, stored)
		addLink(zoneID, csoID, cso)
		addLink(plantID, outID, plantOut)
		addLink(outID, "river", plantOut)
		addLink(csoID, "river", cso)
	}
	riverCoverage := dispTimeCoverage{Samples: closureSamples, Expected: len(plants) * dispBalHours, From: from, To: now}
	if riverCoverage.Expected > 0 {
		riverCoverage.Percent = dispR2(float64(riverCoverage.Samples) / float64(riverCoverage.Expected) * 100)
	}
	riverMeta := dispEstimatedMeta("balance_model:plant_outflow+cso", riverCoverage, len(plants) > 0)
	addNode("river", "排河", "river", 0, sumRiver, riverMeta)
	profile := make([]dispProfRow, 0, len(stages))
	for i, stage := range stages {
		coverage := dispTimeCoverage{Samples: volumeSamples[i], Expected: volumeExpected[i], From: from, To: now}
		if coverage.Expected > 0 {
			coverage.Percent = dispR2(float64(coverage.Samples) / float64(coverage.Expected) * 100)
		}
		volumeQuality := "missing"
		if volumeAvailable[i] > 0 {
			volumeQuality = "estimated"
			if coverage.Samples > 0 && coverage.Percent < 100 {
				volumeQuality = "partial"
			}
			if volumeAllMeasured[i] && coverage.Percent >= 100 {
				volumeQuality = "measured"
			}
		}
		row := dispProfRow{Stage: stage.Key, Label: stage.Label, Volume: dispR2(totalVolume[i]), VolumeSource: "mixed_balance", VolumeQuality: volumeQuality, Coverage: coverage}
		codCoverage := dispTimeCoverage{Samples: codSamples[i], Expected: len(plants) * dispBalHours, From: from, To: now}
		nh3Coverage := dispTimeCoverage{Samples: nh3Samples[i], Expected: len(plants) * dispBalHours, From: from, To: now}
		if codCoverage.Expected > 0 {
			codCoverage.Percent = dispR2(float64(codCoverage.Samples) / float64(codCoverage.Expected) * 100)
		}
		if nh3Coverage.Expected > 0 {
			nh3Coverage.Percent = dispR2(float64(nh3Coverage.Samples) / float64(nh3Coverage.Expected) * 100)
		}
		row.COD = dispAggregateFlux(totalCOD[i], codMatchedVolume[i], codAny[i], codAllMeasured[i], codCoverage, codSources[i])
		row.NH3 = dispAggregateFlux(totalNH3[i], nh3MatchedVolume[i], nh3Any[i], nh3AllMeasured[i], nh3Coverage, nh3Sources[i])
		if row.COD.Quality != "missing" && codMatchedVolume[i] > 0 {
			row.COD.Conc = dispR2(totalCOD[i] / codMatchedVolume[i] / 10)
		}
		if row.NH3.Quality != "missing" && nh3MatchedVolume[i] > 0 {
			row.NH3.Conc = dispR2(totalNH3[i] / nh3MatchedVolume[i] / 10)
		}
		profile = append(profile, row)
	}
	diff := sumIn - sumOut
	rate := 0.0
	if sumIn > 0 {
		rate = diff / sumIn * 100
	}
	closureCoverage := dispTimeCoverage{Samples: closureSamples, Expected: len(plants) * dispBalHours, From: from, To: now}
	if closureCoverage.Expected > 0 {
		closureCoverage.Percent = dispR2(float64(closureCoverage.Samples) / float64(closureCoverage.Expected) * 100)
	}
	closure := dispClosure{In: dispR2(sumIn), Out: dispR2(sumOut), Diff: dispR2(diff), DiffRate: dispR2(rate), Caliber: dispCaliber, Source: "metric_points:inflow+rain+station_capacity+dr_storage_curves+balance_model", Quality: "estimated", Coverage: closureCoverage, Note: "闭合差使用片区入流估算与进厂、调蓄、溢流项混合计算；逐项来源与时间覆盖率见 plants[].measures，COD/氨氮缺测断面保留为缺测。"}
	inflow72 := h.dispInflow72(ids, plants, now)
	return crossDomainToMap(gin.H{
		"note":   fmt.Sprintf("近 %d h（万m³）：进厂量和有 outflow 点位时的出厂量取 metric_points 实测，有溢流流量点位时取监测读数；片区入流用 inflow P25 与雨量站降雨径流估算；泵站提升按运行站点额定能力估算；调蓄采用 drCurveVolume 共用曲线与水位读数，未测溢流按余额估算。逐项来源和时间覆盖率见 plants[].measures；COD/氨氮通量只累计浓度与流量同一小时匹配的片段，未监测断面显示缺测。", dispBalHours),
		"source": "metric_points+monitor_readings+dr_storage_curves+balance_model", "quality": "mixed", "asOf": now,
		"window": gin.H{"hours": dispBalHours, "from": from, "to": now, "unit": "万m³"},
		"sankey": gin.H{"nodes": nodes, "links": links}, "closure": closure, "plants": out, "profile": profile, "inflow72": inflow72,
	})
}

func dispAggregateFlux(mass, matchedVolume float64, any, allMeasured bool, coverage dispTimeCoverage, sources map[string]bool) dispFlux {
	quality := "missing"
	if any {
		quality = "estimated"
		if coverage.Samples > 0 && coverage.Percent < 100 {
			quality = "partial"
		}
		if allMeasured && coverage.Percent >= 100 {
			quality = "measured"
		}
	}
	conc := 0.0
	if matchedVolume > 0 {
		conc = dispR2(mass / matchedVolume / 10)
	}
	return dispFlux{Conc: conc, Flux: dispR2(mass), Est: quality != "measured", Source: dispMergeSources(sources), Quality: quality, Coverage: coverage}
}
