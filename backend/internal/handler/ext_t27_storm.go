package handler

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const t27StormSource = "storm_hydraulic_model"

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/t27/drainage/storm-impact", h.t27StormImpact)
	})
}

type t27StormPipeRisk struct {
	PipeID     uint    `json:"pipeId"`
	Code       string  `json:"code"`
	PlantID    uint    `json:"plantId"`
	Kind       string  `json:"kind"`
	DiameterMM int     `json:"diameterMm"`
	Rainfall   float64 `json:"rainMmH"`
	Capacity   float64 `json:"capacityM3H"`
	Estimated  float64 `json:"estimatedFlowM3H"`
	FillRatio  float64 `json:"fillRatio"`
	Risk       float64 `json:"risk"`
	FullPipe   bool    `json:"fullPipeRisk"`
}

type t27StormManholeRisk struct {
	ManholeID uint    `json:"manholeId"`
	Code      string  `json:"code"`
	PlantID   uint    `json:"plantId"`
	Kind      string  `json:"kind"`
	Risk      float64 `json:"risk"`
	Reason    string  `json:"reason"`
}

type t27StormPumpWindow struct {
	PumpStationID uint    `json:"pumpStationId"`
	PlantID       uint    `json:"plantId"`
	Name          string  `json:"name"`
	DesignM3H     float64 `json:"designM3H"`
	PreDrawMin    int     `json:"preDrawMin"`
}

type t27StormPlantReserve struct {
	PlantID        uint    `json:"plantId"`
	PlantName      string  `json:"plantName"`
	DesignCapacity float64 `json:"designCapacityWanM3D"`
	ReserveM3      float64 `json:"reserveM3"`
	PeakShavingM3  float64 `json:"peakShavingM3"`
	Source         string  `json:"source"`
}

type t27StormSummary struct {
	Rainfall      float64 `json:"rainMmH"`
	Duration      float64 `json:"durationH"`
	Tier          string  `json:"tier"`
	PipeCount     int     `json:"pipeCount"`
	FullPipeCount int     `json:"fullPipeRiskCount"`
}

type t27StormImpact struct {
	Rainfall      float64                `json:"rainMmH"`
	Duration      float64                `json:"durationH"`
	ReturnPeriod  float64                `json:"returnPeriod"`
	Impact        t27StormSummary        `json:"impact"`
	Tier          string                 `json:"tier"`
	PipeCount     int                    `json:"pipeCount"`
	FullPipeCount int                    `json:"fullPipeRiskCount"`
	Pipes         []t27StormPipeRisk     `json:"pipes"`
	Manholes      []t27StormManholeRisk  `json:"overflowHighRiskTop10"`
	Pumps         []t27StormPumpWindow   `json:"pumpPreDrawWindows"`
	Plants        []t27StormPlantReserve `json:"plantReserve"`
	Source        string                 `json:"source"`
}

func t27StormTier(mmH float64) string {
	switch {
	case mmH < 10:
		return "low"
	case mmH < 25:
		return "moderate"
	case mmH < 50:
		return "high"
	default:
		return "extreme"
	}
}

func t27StormManning(diameterMM int, slopePermille float64, roughness float64) float64 {
	if diameterMM <= 0 || slopePermille <= 0 {
		return 0
	}
	d := float64(diameterMM) / 1000
	area := math.Pi * d * d / 4
	hydraulicRadius := d / 4
	return (1 / roughness) * area * math.Pow(hydraulicRadius, 2.0/3.0) * math.Sqrt(slopePermille/1000) * 3600
}

func t27StormImpactFor(pipes []model.PipeSegment, manholes []model.Manhole, pumps []model.PumpStation, plants []model.Plant, rain, duration float64) t27StormImpact {
	out := t27StormImpact{Rainfall: rain, Duration: duration, Tier: t27StormTier(rain), Pipes: []t27StormPipeRisk{}, Manholes: []t27StormManholeRisk{}, Pumps: []t27StormPumpWindow{}, Plants: []t27StormPlantReserve{}, Source: t27StormSource}
	pipeRiskByWell := make(map[uint]float64)
	pipeByPlant := make(map[uint][]t27StormPipeRisk)
	for _, p := range pipes {
		kind := p.Kind
		if kind != "YS" && kind != "HL" {
			continue
		}
		capacity := t27StormManning(p.Diameter, p.Slope, 0.013)
		// Pipe length with a nominal 100 m drainage strip estimates the contributing area.
		areaM2 := math.Max(p.Length, 1) * 100
		estimated := rain / 1000 * areaM2 * 0.85
		ratio := math.Inf(1)
		if capacity > 0 {
			ratio = estimated / capacity
		}
		risk := math.Min(100, math.Max(0, p.Risk)*0.35+math.Min(ratio, 3)*25)
		row := t27StormPipeRisk{PipeID: p.ID, Code: p.Code, PlantID: p.PlantID, Kind: kind, DiameterMM: p.Diameter, Rainfall: out.Rainfall, Capacity: math.Round(capacity*100) / 100, Estimated: math.Round(estimated*100) / 100, FillRatio: math.Round(math.Min(ratio, 10)*100) / 100, Risk: math.Round(risk*100) / 100, FullPipe: ratio >= 1}
		out.Pipes = append(out.Pipes, row)
		pipeByPlant[p.PlantID] = append(pipeByPlant[p.PlantID], row)
		for _, id := range []uint{p.UpID, p.DownID} {
			if id != 0 && risk > pipeRiskByWell[id] {
				pipeRiskByWell[id] = risk
			}
		}
		if row.FullPipe {
			out.FullPipeCount++
		}
	}
	out.PipeCount = len(out.Pipes)
	for _, m := range manholes {
		if risk, ok := pipeRiskByWell[m.ID]; ok && risk >= 60 {
			out.Manholes = append(out.Manholes, t27StormManholeRisk{ManholeID: m.ID, Code: m.Code, PlantID: m.PlantID, Kind: m.Kind, Risk: math.Round(risk*100) / 100, Reason: "关联管段预计满管或结构风险较高"})
		}
	}
	sort.Slice(out.Manholes, func(i, j int) bool {
		if out.Manholes[i].Risk == out.Manholes[j].Risk {
			return out.Manholes[i].ManholeID < out.Manholes[j].ManholeID
		}
		return out.Manholes[i].Risk > out.Manholes[j].Risk
	})
	if len(out.Manholes) > 10 {
		out.Manholes = out.Manholes[:10]
	}
	pumpCapacity := make(map[uint]float64)
	for _, p := range pumps {
		if p.Kind == "rain" || p.Kind == "integrated" {
			pumpCapacity[p.PlantID] += math.Max(0, p.Capacity)
		}
	}
	for _, pump := range pumps {
		if pump.Kind != "rain" && pump.Kind != "integrated" {
			continue
		}
		capacity := math.Max(0, pump.Capacity)
		window := 0
		if capacity > 0 {
			var estimatedVolume float64
			for _, pipe := range pipeByPlant[pump.PlantID] {
				estimatedVolume += pipe.Estimated * duration
			}
			if estimatedVolume > capacity*duration {
				window = int(math.Ceil(math.Min(duration*60, 60*estimatedVolume/capacity)))
			}
		}
		out.Pumps = append(out.Pumps, t27StormPumpWindow{PumpStationID: pump.ID, PlantID: pump.PlantID, Name: pump.Name, DesignM3H: capacity, PreDrawMin: window})
	}
	for _, plant := range plants {
		var runoff float64
		for _, pipe := range pipeByPlant[plant.ID] {
			runoff += pipe.Estimated * duration
		}
		capacityM3H := pumpCapacity[plant.ID]
		// Plant capacity is stored in 10,000 m³/day; use a 5% event reserve as a planning allowance.
		reserve := math.Max(0, plant.Capacity) * 10000 * duration / 24 * 0.05
		need := math.Max(0, runoff-capacityM3H*duration)
		out.Plants = append(out.Plants, t27StormPlantReserve{PlantID: plant.ID, PlantName: plant.Name, DesignCapacity: plant.Capacity, ReserveM3: math.Round(reserve*100) / 100, PeakShavingM3: math.Round(need*100) / 100, Source: t27StormSource})
	}
	out.Impact = t27StormSummary{Rainfall: out.Rainfall, Duration: out.Duration, Tier: out.Tier, PipeCount: out.PipeCount, FullPipeCount: out.FullPipeCount}
	return out
}

func (h *H) t27StormImpact(c *gin.Context) {
	returnPeriod, rain, duration := 5.0, 55.0, 3.0
	if raw := c.Query("returnPeriod"); raw != "" {
		period, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(period) || math.IsInf(period, 0) || period < 1 || period > 100 {
			resp.Fail(c, http.StatusBadRequest, "returnPeriod 应为 1-100 的有限数值")
			return
		}
		returnPeriod = period
		rain = 55 * math.Pow(returnPeriod/5, 0.25)
	}
	if raw := c.Query("rainMmH"); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1000 {
			resp.Fail(c, http.StatusBadRequest, "rainMmH 应为 0-1000 的有限数值")
			return
		}
		rain = value
	}
	if raw := c.Query("durationH"); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > 72 {
			resp.Fail(c, http.StatusBadRequest, "durationH 应大于 0 且不超过 72")
			return
		}
		duration = value
	}
	scope := mw.Get(c)
	if raw := c.GetHeader("X-Org-Id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || uint(id) != scope.Org.ID {
			resp.Fail(c, http.StatusForbidden, "无权访问该组织")
			return
		}
	}
	ids := append([]uint(nil), scope.PlantIDs...)
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || !t27StormHasPlant(ids, uint(id)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该污水厂")
			return
		}
		ids = []uint{uint(id)}
	}
	if raw := c.Query("orgId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		var org model.Org
		if err != nil || id == 0 || h.DB.First(&org, uint(id)).Error != nil || scope.Org.ID == 0 || !strings.HasPrefix(org.Path, scope.Org.Path) {
			resp.Fail(c, http.StatusForbidden, "无权访问该组织")
			return
		}
		var orgs []model.Org
		if err := h.DB.Where("path LIKE ?", org.Path+"%").Find(&orgs).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "组织数据读取失败")
			return
		}
		orgIDs := make([]uint, 0, len(orgs))
		for _, item := range orgs {
			orgIDs = append(orgIDs, item.ID)
		}
		var orgPlants []uint
		if err := h.DB.Model(&model.Plant{}).Where("org_id IN ?", orgIDs).Pluck("id", &orgPlants).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "污水厂数据读取失败")
			return
		}
		ids = t27StormIntersectPlants(ids, orgPlants)
	}
	var zoneID uint
	if raw := c.Query("zoneId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		var zone model.DrainZone
		if err != nil || id == 0 || h.DB.First(&zone, uint(id)).Error != nil || !t27StormHasPlant(ids, zone.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权访问该排水分区")
			return
		}
		zoneID = zone.ID
	}
	if len(ids) == 0 {
		impact := t27StormImpactFor(nil, nil, nil, nil, rain, duration)
		impact.ReturnPeriod = returnPeriod
		resp.OK(c, impact)
		return
	}
	var pipes []model.PipeSegment
	var manholes []model.Manhole
	var pumps []model.PumpStation
	var plants []model.Plant
	pipeQuery := h.DB.Where("plant_id IN ?", ids)
	if zoneID != 0 {
		pipeQuery = pipeQuery.Where("zone_id = ?", zoneID)
	}
	if err := pipeQuery.Find(&pipes).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "管段数据读取失败")
		return
	}
	manholeQuery := h.DB.Where("plant_id IN ?", ids)
	if zoneID != 0 {
		manholeQuery = manholeQuery.Where("zone_id = ?", zoneID)
	}
	if err := manholeQuery.Find(&manholes).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查井数据读取失败")
		return
	}
	pumpQuery := h.DB.Where("plant_id IN ?", ids)
	if zoneID != 0 {
		pumpQuery = pumpQuery.Where("zone_id = ?", zoneID)
	}
	if err := pumpQuery.Find(&pumps).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "泵站数据读取失败")
		return
	}
	if err := h.DB.Where("id IN ?", ids).Find(&plants).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "污水厂数据读取失败")
		return
	}
	impact := t27StormImpactFor(pipes, manholes, pumps, plants, rain, duration)
	impact.ReturnPeriod = returnPeriod
	resp.OK(c, impact)
}

func t27StormHasPlant(ids []uint, id uint) bool {
	for _, allowed := range ids {
		if allowed == id {
			return true
		}
	}
	return false
}

func t27StormIntersectPlants(left, right []uint) []uint {
	allowed := make(map[uint]bool, len(right))
	for _, id := range right {
		allowed[id] = true
	}
	out := make([]uint, 0, len(left))
	for _, id := range left {
		if allowed[id] {
			out = append(out, id)
		}
	}
	return out
}
