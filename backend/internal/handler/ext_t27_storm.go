package handler

import (
	"math"
	"net/http"
	"sort"
	"strconv"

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

type t27StormImpact struct {
	Rainfall      float64                `json:"rainMmH"`
	Duration      float64                `json:"durationH"`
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
	return out
}

func (h *H) t27StormImpact(c *gin.Context) {
	rainRaw, durationRaw := c.Query("rainMmH"), c.Query("durationH")
	rain, rainErr := strconv.ParseFloat(rainRaw, 64)
	duration, durationErr := strconv.ParseFloat(durationRaw, 64)
	if rainErr != nil || durationErr != nil || math.IsNaN(rain) || math.IsInf(rain, 0) || math.IsNaN(duration) || math.IsInf(duration, 0) || rain < 0 || rain > 1000 || duration <= 0 || duration > 72 {
		resp.Fail(c, http.StatusBadRequest, "rainMmH 应为 0-1000 的有限数值，durationH 应大于 0 且不超过 72")
		return
	}
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.OK(c, t27StormImpactFor(nil, nil, nil, nil, rain, duration))
		return
	}
	var pipes []model.PipeSegment
	var manholes []model.Manhole
	var pumps []model.PumpStation
	var plants []model.Plant
	if err := h.DB.Where("plant_id IN ?", ids).Find(&pipes).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "管段数据读取失败")
		return
	}
	if err := h.DB.Where("plant_id IN ?", ids).Find(&manholes).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查井数据读取失败")
		return
	}
	if err := h.DB.Where("plant_id IN ?", ids).Find(&pumps).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "泵站数据读取失败")
		return
	}
	if err := h.DB.Where("id IN ?", ids).Find(&plants).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "污水厂数据读取失败")
		return
	}
	resp.OK(c, t27StormImpactFor(pipes, manholes, pumps, plants, rain, duration))
}
