package handler

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const t29d4rMetaPath = "/meta"

type t29d4rPlant struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short"`
}

type t29d4rRule struct {
	Version       *int       `json:"version"`
	EffectiveFrom *time.Time `json:"effectiveFrom"`
	Updater       *string    `json:"updater"`
	AppliedToCalc *bool      `json:"appliedToCalc"`
	Hits          []string   `json:"hits"`
	Source        string     `json:"source"`
	IsDemo        bool       `json:"isDemo"`
	AsOf          *time.Time `json:"asOf"`
}

type t29d4rMetric struct {
	Code   string     `json:"code"`
	Name   string     `json:"name"`
	Unit   string     `json:"unit"`
	Value  *float64   `json:"value"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Origin string     `json:"origin"`
}

type t29d4rMetaResponse struct {
	PlantID uint           `json:"plantId"`
	Plants  []t29d4rPlant  `json:"plants"`
	Rule    t29d4rRule     `json:"rule"`
	Metrics []t29d4rMetric `json:"metrics"`
}

type t29d4rIotRow struct {
	PointID   int64      `gorm:"column:point_id"`
	PlantID   int64      `gorm:"column:plant_id"`
	PointCode string     `gorm:"column:point_code"`
	Value     *float64   `gorm:"column:value"`
	Q         int        `gorm:"column:q"`
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    time.Time  `gorm:"column:recv_ts"`
	Source    string     `gorm:"column:source"`
	SampleSec int        `gorm:"column:sample_sec"`
}

type t29d4rPoint struct {
	Row   t29d4rIotRow
	Value t29d4Value
	TS    time.Time
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29d4rRegister(a) })
}

func (h *H) t29d4rRegister(a *gin.RouterGroup) {
	dr := a.Group("/drainage/dispatch")
	dr.GET(t29d4rMetaPath, h.t29d4rMeta)
}

func (h *H) t29d4rMeta(c *gin.Context) {
	scope := mw.Get(c)
	allowed := append([]uint(nil), scope.PlantIDs...)
	if len(allowed) == 0 {
		resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
		return
	}

	plants := h.t29d4rPlants(allowed)
	plantID := uint(0)
	if raw := c.Query("plantId"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || parsed == 0 || !t29d4rHasPlant(allowed, uint(parsed)) {
			resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
			return
		}
		plantID = uint(parsed)
	} else if len(plants) > 0 {
		plantID = plants[0].ID
	} else {
		resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
		return
	}

	now := time.Now()
	response := t29d4rMetaResponse{
		PlantID: plantID,
		Plants:  plants,
		Rule:    t29d4rMissingRule(),
		Metrics: h.t29d4rMetrics(plantID, now),
	}
	response.Rule = h.t29d4rRuleFor(plantID)
	resp.OK(c, response)
}

func t29d4rHasPlant(ids []uint, target uint) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func (h *H) t29d4rPlants(ids []uint) []t29d4rPlant {
	out := make([]t29d4rPlant, 0, len(ids))
	if h == nil || h.DB == nil || len(ids) == 0 {
		return out
	}
	var rows []model.Plant
	if err := h.DB.Select("id", "name", "short_name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return out
	}
	byID := make(map[uint]model.Plant, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, id := range ids {
		row, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, t29d4rPlant{ID: row.ID, Name: row.Name, ShortName: row.ShortName})
	}
	return out
}

func t29d4rMissingRule() t29d4rRule {
	return t29d4rRule{Hits: []string{}, Source: t29d4SourceMissing}
}

func (h *H) t29d4rRuleFor(plantID uint) t29d4rRule {
	missing := t29d4rMissingRule()
	if h == nil || h.DB == nil {
		return missing
	}
	var row t29d1RuleVersion
	err := h.DB.Where("plant_id = ? AND status = ?", plantID, t29d1StatusActive).Order("version DESC, id DESC").Limit(1).Find(&row).Error
	if err != nil || row.ID == 0 {
		return missing
	}
	version := row.Version
	updater := row.Updater
	applied := false
	_ = row.t29d1Decode()
	return t29d4rRule{
		Version:       &version,
		EffectiveFrom: t29d4CopyTime(row.EffectiveFrom),
		Updater:       &updater,
		AppliedToCalc: &applied,
		Hits:          []string{},
		Source:        row.Source,
		IsDemo:        row.IsDemo,
		AsOf:          t29d4CopyTime(row.AsOf),
	}
}

func (h *H) t29d4rReadPoints(plantID uint, now time.Time) []t29d4rPoint {
	if h == nil || h.DB == nil || plantID == 0 || !h.DB.Migrator().HasTable("iot_point_latest") {
		return nil
	}
	sampleColumn := "0 AS sample_sec"
	if h.DB.Migrator().HasColumn("iot_point_latest", "sample_sec") {
		sampleColumn = "sample_sec"
	}
	query := "SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source, " + sampleColumn + " FROM iot_point_latest WHERE plant_id = ?"
	var rows []t29d4rIotRow
	if err := h.DB.Raw(query, plantID).Scan(&rows).Error; err != nil {
		return nil
	}
	points := make([]t29d4rPoint, 0, len(rows))
	for _, row := range rows {
		if row.PlantID != int64(plantID) || row.PointCode == "" || row.RecvTS.After(now.Add(time.Minute)) {
			continue
		}
		period := time.Duration(row.SampleSec) * time.Second
		classified := t29d4ClassifyIot(t29d4IotLatestRow{
			PointID: row.PointID, PlantID: row.PlantID, PointCode: row.PointCode, Value: row.Value, Q: row.Q,
			DevTS: row.DevTS, RecvTS: row.RecvTS, Source: row.Source,
		}, now, period)
		ts := row.RecvTS
		if row.DevTS != nil && !row.DevTS.IsZero() && !row.DevTS.After(now.Add(time.Minute)) {
			ts = *row.DevTS
		}
		points = append(points, t29d4rPoint{Row: row, Value: classified, TS: ts})
	}
	sort.Slice(points, func(i, j int) bool {
		if points[i].Row.PointCode == points[j].Row.PointCode {
			return points[i].Row.PointID < points[j].Row.PointID
		}
		return points[i].Row.PointCode < points[j].Row.PointCode
	})
	return points
}

func t29d4rInput(points []t29d4rPoint, codes ...string) t29d4Input {
	for _, code := range codes {
		var match *t29d4rPoint
		for i := range points {
			if points[i].Row.PointCode != code {
				continue
			}
			if match != nil {
				return t29d4Input{}
			}
			match = &points[i]
		}
		if match != nil {
			return t29d4Input{Value: match.Value.Value, Source: match.Value.Source, IsDemo: match.Value.IsDemo, AsOf: t29d4CopyTime(match.Value.AsOf)}
		}
	}
	return t29d4Input{}
}

func t29d4rMetricFor(code string, value t29d4Value, origin string) t29d4rMetric {
	metric := t29d4rMetric{Code: code, Value: value.Value, Source: value.Source, IsDemo: value.IsDemo, AsOf: t29d4CopyTime(value.AsOf), Origin: origin}
	if metric.Source == "" || metric.Value == nil {
		metric.Value = nil
		metric.Source = t29d4SourceMissing
		metric.IsDemo = false
	}
	for _, definition := range mdMetricSeeds {
		if definition.code == code {
			metric.Name = definition.name
			metric.Unit = definition.unit
			break
		}
	}
	return metric
}

func (h *H) t29d4rMetrics(plantID uint, now time.Time) []t29d4rMetric {
	points := h.t29d4rReadPoints(plantID, now)
	missing := func(code, origin string) t29d4rMetric {
		return t29d4rMetricFor(code, t29d4MissingCoded(code, "", nil), origin)
	}
	values := map[string]t29d4rMetric{}
	put := func(code string, value t29d4Value, origin string) {
		values[code] = t29d4rMetricFor(code, value, origin)
	}

	flowPoints := make([]t29d4FlowPoint, 0)
	for _, point := range points {
		if point.Row.PointCode != "inflow" && point.Row.PointCode != "flow_in" {
			continue
		}
		ts := point.TS
		flowPoints = append(flowPoints, t29d4FlowPoint{PlantID: plantID, TS: ts, Value: point.Value.Value, Source: point.Value.Source, IsDemo: point.Value.IsDemo})
	}
	inletRows := t29d4HourlyInflow(flowPoints, now, []uint{plantID}, nil)
	inlet := t29d4MissingCoded(t29d4CodeInletHourly, "m³/h", nil)
	if len(inletRows) > 0 {
		inlet = inletRows[0].Value
	}
	put(t29d4CodeInletHourly, inlet, "iot_point_latest.inflow (current hour average)")

	var plant model.Plant
	capacity := t29d4Input{}
	if h != nil && h.DB != nil && h.DB.Select("id", "capacity").Where("id = ?", plantID).First(&plant).Error == nil && plant.Capacity > 0 {
		capacityValue := plant.Capacity
		capacity = t29d4Input{Value: &capacityValue, Source: t29d4SourceEstimated, AsOf: inlet.AsOf}
	}
	put(t29d4CodeLoadRate, t29d4LoadPct(inlet, capacity), "inflow / plant.capacity")

	put(t29d4CodeInterceptMultiple, t29d4InterceptMultiple(
		t29d4rInput(points, "intercept_capacity"), t29d4rInput(points, "dry_flow"),
	), "(intercept_capacity - dry_flow) / dry_flow")
	put(t29d4CodeInterceptRate, t29d4InterceptRate(
		t29d4rInput(points, "intercepted_flow"), t29d4rInput(points, "wet_mixed_flow"), t29d4rInput(points, "overflow_flow", "cso_flow"),
	), "intercepted_flow / wet_mixed_flow (or intercepted_flow + overflow_flow)")
	put(t29d4CodePumpKWhPerKt, t29d4PumpKWhPerKt(
		t29d4rInput(points, "pump_energy_kwh"), t29d4rInput(points, "pump_volume_m3"),
	), "pump_energy_kwh / pump_volume_m3")

	overflowSamples := make([]t29d4OverflowSample, 0)
	for _, point := range points {
		if point.Row.PointCode != "overflow_flow" && point.Row.PointCode != "cso_flow" {
			continue
		}
		overflowSamples = append(overflowSamples, t29d4OverflowSample{PointID: uint(point.Row.PointID), TS: point.TS, FlowM3h: point.Value.Value, Source: point.Value.Source, IsDemo: point.Value.IsDemo})
	}
	overflows := t29d4OverflowSummaryOf(overflowSamples, t29d4OverflowGap)
	put(t29d4CodeOverflowCount, overflows.Count, "iot_point_latest.overflow_flow (current active event snapshot)")
	put(t29d4CodeOverflowVolume, overflows.VolumeM3, "相邻实测 overflow_flow 样本梯形积分")

	leak := t29d4Cjj92(t29d4Cjj92Input{
		Supply:     t29d4rInput(points, "water_supply_m3", "supply_volume_m3"),
		Registered: t29d4rInput(points, "registered_use_m3", "registered_volume_m3"),
		Sales:      t29d4rInput(points, "sales_m3", "sales_volume_m3"),
		FreeAuth:   t29d4rInput(points, "free_authorized_m3", "authorized_unbilled_m3"),
		CorrMeter:  t29d4rInput(points, "corr_meter_pct"), CorrLen: t29d4rInput(points, "corr_length_pct"),
		CorrPress: t29d4rInput(points, "corr_pressure_pct"), CorrFrost: t29d4rInput(points, "corr_frost_pct"),
	})
	put(t29d4CodeLeakRwl, leak.RwlPct, "CJJ 92 (supply - registered) / supply")
	put(t29d4CodeLeakRbl, leak.RblPct, "CJJ 92 RWL - meter/length/pressure/frost correction")

	pressureSamples := make([]t29d4PressureSample, 0)
	for _, point := range points {
		if point.Row.PointCode != "pressure_mpa" && point.Row.PointCode != "pressure" {
			continue
		}
		var value *float64
		if point.Value.Value != nil {
			value = point.Value.Value
		}
		pressureSamples = append(pressureSamples, t29d4PressureSample{PointID: uint(point.Row.PointID), TS: point.TS, PressureMPa: value, Source: point.Value.Source, IsDemo: point.Value.IsDemo})
	}
	put(t29d4CodePressurePass, t29d4PressurePassRate(pressureSamples, t29d4rInput(points, "pressure_limit_mpa")).t29d4Value, "实测压力小时均值 / point limit")

	quality := t29d4QualityPassRate([]t29d4QualitySample{t29d4Gb5749Sample(
		"factory", t29d4rInput(points, "cl", "out_cl"), t29d4rInput(points, "contact_min"),
		t29d4rInput(points, "turb", "out_turb"), t29d4rInput(points, "ph", "out_ph"),
	)})
	put(t29d4CodeQualityPass, quality.t29d4Value, "GB 5749 factory factors: cl/contact_min/turb/ph")

	codes := []struct{ code, origin string }{
		{t29d4CodeInletHourly, "iot_point_latest.inflow (current hour average)"},
		{t29d4CodeLoadRate, "inflow / plant.capacity"},
		{t29d4CodeOverflowCount, "iot_point_latest.overflow_flow (current active event snapshot)"},
		{t29d4CodeOverflowVolume, "相邻实测 overflow_flow 样本梯形积分"},
		{t29d4CodeInterceptMultiple, "(intercept_capacity - dry_flow) / dry_flow"},
		{t29d4CodeInterceptRate, "intercepted_flow / wet_mixed_flow (or intercepted_flow + overflow_flow)"},
		{t29d4CodePumpKWhPerKt, "pump_energy_kwh / pump_volume_m3"},
		{t29d4CodeLeakRwl, "CJJ 92 (supply - registered) / supply"},
		{t29d4CodeLeakRbl, "CJJ 92 RWL - meter/length/pressure/frost correction"},
		{t29d4CodePressurePass, "实测压力小时均值 / point limit"},
		{t29d4CodeQualityPass, "GB 5749 factory factors: cl/contact_min/turb/ph"},
	}
	metrics := make([]t29d4rMetric, 0, len(codes))
	for _, item := range codes {
		if result, ok := values[item.code]; ok {
			metrics = append(metrics, result)
		} else {
			metrics = append(metrics, missing(item.code, item.origin))
		}
	}
	return metrics
}
