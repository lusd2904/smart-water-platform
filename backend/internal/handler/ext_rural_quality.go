package handler

import (
	"math"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

func ruralDataMeta(source string, at time.Time, staleAfter time.Duration) gin.H {
	if at.IsZero() {
		return gin.H{"source": source, "quality": "missing", "timestamp": nil}
	}
	quality := "good"
	if staleAfter > 0 && time.Since(at) > staleAfter {
		quality = "stale"
	}
	return gin.H{"source": source, "quality": quality, "timestamp": at}
}

func ruralAttachMeta(row gin.H, meta gin.H) gin.H {
	for key, value := range meta {
		row[key] = value
	}
	return row
}

// ruralStatisticMeta keeps the scalar API compatible while attaching provenance to every metric.
// A missing input must never turn into a zero, an assumed contract target or a synthetic value.
func ruralStatisticMeta(values gin.H, source string, at time.Time, available bool) (gin.H, gin.H) {
	if !available {
		at = time.Time{}
	}
	meta := ruralDataMeta(source, at, 15*time.Minute)
	metrics := gin.H{}
	for key, value := range values {
		fieldMeta := meta
		if !available || value == nil {
			fieldMeta = ruralDataMeta(source, time.Time{}, 0)
		}
		metrics[key] = fieldMeta
	}
	return values, metrics
}

func ruralOldestTime(current, candidate time.Time) time.Time {
	if current.IsZero() || (!candidate.IsZero() && candidate.Before(current)) {
		return candidate
	}
	return current
}

func ruralTimeValue(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}

func ruralDurationPercentile(values []float64, p float64) any {
	if len(values) == 0 {
		return nil
	}
	ordered := append([]float64(nil), values...)
	sort.Float64s(ordered)
	if p <= 0 {
		return ruralRound(ordered[0], 1)
	}
	if p >= 1 {
		return ruralRound(ordered[len(ordered)-1], 1)
	}
	position := p * float64(len(ordered)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return ruralRound(ordered[lower], 1)
	}
	return ruralRound(ordered[lower]+(ordered[upper]-ordered[lower])*(position-float64(lower)), 1)
}

func ruralDurationMean(values []float64) any {
	if len(values) == 0 {
		return nil
	}
	total := 0.0
	for _, value := range values {
		total += value
	}
	return ruralRound(total/float64(len(values)), 1)
}

type ruralSLAPeriod struct {
	Total, Open int
	Durations   []float64
	Latest      time.Time
}

type ruralSLAAggregate struct {
	Total, Open int
	Durations   []float64
	Latest      time.Time
	Trend       map[string]*ruralSLAPeriod
}

func (a *ruralSLAAggregate) add(month string, reportedAt time.Time, fixedAt *time.Time) {
	a.Total++
	if a.Latest.IsZero() || reportedAt.After(a.Latest) {
		a.Latest = reportedAt
	}
	period := a.Trend[month]
	if period == nil {
		period = &ruralSLAPeriod{}
		a.Trend[month] = period
	}
	period.Total++
	if period.Latest.IsZero() || reportedAt.After(period.Latest) {
		period.Latest = reportedAt
	}
	if fixedAt == nil {
		a.Open++
		period.Open++
		return
	}
	if fixedAt.After(a.Latest) {
		a.Latest = *fixedAt
	}
	if fixedAt.After(period.Latest) {
		period.Latest = *fixedAt
	}
	duration := math.Max(0, fixedAt.Sub(reportedAt).Hours())
	a.Durations = append(a.Durations, duration)
	period.Durations = append(period.Durations, duration)
}

func ruralSLAMetrics(durations []float64, at time.Time) gin.H {
	meta := ruralDataMeta("推算", at, 90*24*time.Hour)
	fixMeta := meta
	if len(durations) == 0 {
		fixMeta = ruralDataMeta("推算", time.Time{}, 0)
	}
	return gin.H{
		"completed":  len(durations),
		"avgFixH":    ruralDurationMean(durations),
		"medianFixH": ruralDurationPercentile(durations, 0.5),
		"p90FixH":    ruralDurationPercentile(durations, 0.9),
		"fixMeta":    gin.H{"source": fixMeta["source"], "quality": fixMeta["quality"], "timestamp": fixMeta["timestamp"]},
	}
}

func ruralSLATrendRow(period string, a *ruralSLAPeriod) gin.H {
	meta := ruralDataMeta("推算", a.Latest, 90*24*time.Hour)
	metrics := ruralSLAMetrics(a.Durations, a.Latest)
	return ruralAttachMeta(gin.H{
		"period": period, "total": a.Total, "openExcluded": a.Open,
		"completed": len(a.Durations), "avgFixH": metrics["avgFixH"],
		"medianFixH": metrics["medianFixH"], "p90FixH": metrics["p90FixH"],
		"fixMeta": metrics["fixMeta"],
	}, meta)
}

func ruralSLAGroupRows(groups map[string]*ruralSLAAggregate, key string) []gin.H {
	rows := make([]gin.H, 0, len(groups))
	for name, a := range groups {
		meta := ruralDataMeta("推算", a.Latest, 90*24*time.Hour)
		metrics := ruralSLAMetrics(a.Durations, a.Latest)
		months := make([]string, 0, len(a.Trend))
		for month := range a.Trend {
			months = append(months, month)
		}
		sort.Strings(months)
		trend := make([]gin.H, 0, len(months))
		for _, month := range months {
			trend = append(trend, ruralSLATrendRow(month, a.Trend[month]))
		}
		row := gin.H{
			key: name, "total": a.Total, "completed": len(a.Durations), "openExcluded": a.Open,
			"avgFixH": metrics["avgFixH"], "medianFixH": metrics["medianFixH"],
			"p90FixH": metrics["p90FixH"], "fixMeta": metrics["fixMeta"], "trend": trend,
		}
		rows = append(rows, ruralAttachMeta(row, meta))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["completed"].(int) == rows[j]["completed"].(int) {
			return rows[i][key].(string) < rows[j][key].(string)
		}
		return rows[i]["completed"].(int) > rows[j]["completed"].(int)
	})
	return rows
}

func (h *H) ruralT26FaultsSLA(c *gin.Context) {
	scope := ruralPlantScope(c)
	var faults []DrRuralFault
	if h.DB.Migrator().HasTable(&DrRuralFault{}) {
		h.DB.Scopes(scope).Order("reported_at desc").Find(&faults)
	}
	var stations []model.RuralStation
	h.DB.Scopes(scope).Select("id, code, name, town").Find(&stations)
	stationByID := make(map[uint]model.RuralStation, len(stations))
	for _, station := range stations {
		stationByID[station.ID] = station
	}
	byKind := map[string]*ruralSLAAggregate{}
	byVendor := map[string]*ruralSLAAggregate{}
	all := &ruralSLAAggregate{Trend: map[string]*ruralSLAPeriod{}}
	globalPeriods := map[string]*ruralSLAPeriod{}
	var responseDurations []float64
	var openList []gin.H
	var fix24Count, over48Count int
	latest := time.Time{}
	for _, fault := range faults {
		month := fault.ReportedAt.Format("2006-01")
		kind := fault.Kind
		if kind == "" {
			kind = "未分类"
		}
		vendor := fault.Vendor
		if vendor == "" {
			vendor = "未分配"
		}
		if byKind[kind] == nil {
			byKind[kind] = &ruralSLAAggregate{Trend: map[string]*ruralSLAPeriod{}}
		}
		if byVendor[vendor] == nil {
			byVendor[vendor] = &ruralSLAAggregate{Trend: map[string]*ruralSLAPeriod{}}
		}
		if globalPeriods[month] == nil {
			globalPeriods[month] = &ruralSLAPeriod{}
		}
		byKind[kind].add(month, fault.ReportedAt, fault.FixedAt)
		byVendor[vendor].add(month, fault.ReportedAt, fault.FixedAt)
		period := globalPeriods[month]
		period.Total++
		if period.Latest.IsZero() || fault.ReportedAt.After(period.Latest) {
			period.Latest = fault.ReportedAt
		}
		if fault.FixedAt == nil {
			period.Open++
			waitH := math.Max(0, time.Since(fault.ReportedAt).Hours())
			if waitH > 48 {
				over48Count++
			}
			station := stationByID[fault.StationID]
			openList = append(openList, ruralAttachMeta(gin.H{
				"id": fault.ID, "stationId": fault.StationID, "stationName": station.Name, "town": station.Town,
				"vendor": vendor, "kind": kind, "reportedAt": fault.ReportedAt,
				"elapsedH": ruralRound(waitH, 1), "responded": fault.RespondedAt != nil,
			}, ruralDataMeta("推算", fault.ReportedAt, 90*24*time.Hour)))
		} else {
			fixH := math.Max(0, fault.FixedAt.Sub(fault.ReportedAt).Hours())
			period.Durations = append(period.Durations, fixH)
			if fault.FixedAt.After(period.Latest) {
				period.Latest = *fault.FixedAt
			}
			if fixH <= 24 {
				fix24Count++
			}
			if fixH > 48 {
				over48Count++
			}
		}
		if fault.RespondedAt != nil {
			responseDurations = append(responseDurations, math.Max(0, fault.RespondedAt.Sub(fault.ReportedAt).Hours()))
		}
		if fault.ReportedAt.After(latest) {
			latest = fault.ReportedAt
		}
		if fault.FixedAt != nil && fault.FixedAt.After(latest) {
			latest = *fault.FixedAt
		}
		if fault.RespondedAt != nil && fault.RespondedAt.After(latest) {
			latest = *fault.RespondedAt
		}
	}
	for _, aggregate := range byKind {
		for _, p := range aggregate.Trend {
			all.Total += p.Total
			all.Open += p.Open
			all.Durations = append(all.Durations, p.Durations...)
		}
		if aggregate.Latest.After(all.Latest) {
			all.Latest = aggregate.Latest
		}
	}
	months := make([]string, 0, len(globalPeriods))
	trend := make([]gin.H, 0, len(globalPeriods))
	for month := range globalPeriods {
		months = append(months, month)
	}
	sort.Strings(months)
	for _, month := range months {
		trend = append(trend, ruralSLATrendRow(month, globalPeriods[month]))
	}
	sort.Slice(openList, func(i, j int) bool { return openList[i]["elapsedH"].(float64) > openList[j]["elapsedH"].(float64) })
	if len(openList) > 15 {
		openList = openList[:15]
	}
	fix24Rate := any(nil)
	if len(all.Durations) > 0 {
		fix24Rate = ruralRound(float64(fix24Count)/float64(len(all.Durations))*100, 1)
	}
	overallMeta := ruralDataMeta("推算", latest, 90*24*time.Hour)
	if len(faults) == 0 {
		overallMeta = ruralDataMeta("推算", time.Time{}, 0)
	}
	fixMeta := ruralDataMeta("推算", latest, 90*24*time.Hour)
	if len(all.Durations) == 0 {
		fixMeta = ruralDataMeta("推算", time.Time{}, 0)
	}
	responseMeta := ruralDataMeta("推算", latest, 90*24*time.Hour)
	if len(responseDurations) == 0 {
		responseMeta = ruralDataMeta("推算", time.Time{}, 0)
	}
	fixMetrics := ruralSLAMetrics(all.Durations, latest)
	respMeta := responseMeta
	kpi := gin.H{
		"total": len(faults), "completed": len(all.Durations), "openExcluded": all.Open,
		"avgRespH": ruralDurationMean(responseDurations), "avgFixH": ruralDurationMean(all.Durations),
		"medianFixH": fixMetrics["medianFixH"], "p90FixH": fixMetrics["p90FixH"],
		"fix24hRate": fix24Rate, "overdue48h": over48Count,
	}
	kpiMeta := gin.H{}
	for _, key := range []string{"total", "completed", "openExcluded", "overdue48h"} {
		kpiMeta[key] = overallMeta
	}
	kpiMeta["avgRespH"] = respMeta
	for _, key := range []string{"avgFixH", "medianFixH", "p90FixH", "fix24hRate"} {
		kpiMeta[key] = fixMeta
	}
	resp.OK(c, gin.H{
		"kpi": kpi, "kpiMeta": kpiMeta,
		"byKind":   ruralSLAGroupRows(byKind, "kind"),
		"byVendor": ruralSLAGroupRows(byVendor, "vendor"),
		"trend":    trend, "openList": openList,
		"dataMeta": overallMeta,
		"caliber":  "基于演示故障单推算；修复时长=接报至修复闭环；P50/P90仅含已修复工单，未恢复工单剔除并单列计数；月趋势按接报月份归组。",
	})
}
