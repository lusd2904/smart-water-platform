// ext_energy.go 污泥能源扩展：光伏发电指标 pv_gen（苏州地区 PVGIS-ERA5 逐时模型）。
//
// 规范：不改 seed/model/handler.go。指标语义层每次请求都从 metric_defs 表读取（见 handler.metricMap），
// 因此在注册时幂等写入一行 MetricDef，即可被 /api/metrics/defs 与 /api/metrics/query 同时识别。
// 时序数据写入 metric_points：与现有 power 时序同周期逐小时（每厂每小时 1 点，夜间为 0），
// 已存在的时间点跳过，重复启动不重复插入。
package handler

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------- 参数（苏州污水厂案例 + PVGIS-ERA5）

const (
	pvCode     = "pv_gen"
	pvName     = "光伏发电量"
	pvUnit     = "kWh"
	pvCategory = "能源"
	pvAgg      = "sum"
	pvSynonyms = "光伏,绿电"

	// pvH1 首年等效满发小时数 kWh/kWp（苏州及周边污水厂案例中位值 1050，已计入 PR≈0.80）
	pvH1 = 1050.0
	// pvKWpPerWanM3 未单独配置装机容量的厂按规模估算：每 1 万m³/d 对应 kWp（池面+屋顶充分覆盖）
	pvKWpPerWanM3 = 200.0
	// pvMaxPowerRatio 小时平均功率上限（相对装机容量的比值，防止短时尖峰）
	pvMaxPowerRatio = 0.85
	// pvPlantJitter 同一天各厂之间的微气候与组串差异幅度（±）
	pvPlantJitter = 0.05
	// pvRainCycle/pvRainDay 与 seed.go 演示时序的雨天规则对齐（YearDay()%9==3 为雨天）
	pvRainCycle = 9
	pvRainDay   = 3
)

type pvWeatherType int

const (
	pvSunny pvWeatherType = iota
	pvCloudy
	pvOvercast
	pvRain
)

// pvCapacityKWp 各厂光伏装机容量 kWp（按厂站组织编码；池面 + 屋顶分布式）
var pvCapacityKWp = map[string]float64{
	"P-PJ": 2400, // 平江 12 万m³/d
	"P-YC": 1300, // 阳澄 8 万m³/d，MBR 池面较少
	"P-HQ": 650,  // 虎丘 5 万m³/d
	"P-JH": 3600, // 金湖 20 万m³/d
	"P-DH": 1700, // 东湖 10 万m³/d
	"P-TH": 1100, // 太湖湾 6 万m³/d
	"P-YH": 1800, // 运河南 10 万m³/d
	"P-SS": 1250, // 狮山 8 万m³/d
}

// pvMonthShare PVGIS-ERA5 苏州（31.30°N, 120.62°E, 10° 倾角）1–12 月发电量份额（合计 = 1.0000）
var pvMonthShare = [12]float64{
	0.0664, 0.0659, 0.0930, 0.1030, 0.1035, 0.0859,
	0.0975, 0.0975, 0.0791, 0.0785, 0.0627, 0.0670,
}

// pvHourCoef PVGIS-ERA5 苏州 1–12 月典型日 24 小时（0–23 时）归一化曲线（峰值 = 1.00）
var pvHourCoef = [12][24]float64{
	{0, 0, 0, 0, 0, 0, 0, 0.12, 0.39, 0.67, 0.89, 1.00, 0.98, 0.88, 0.67, 0.42, 0.16, 0, 0, 0, 0, 0, 0, 0},             // 1 月
	{0, 0, 0, 0, 0, 0, 0, 0.16, 0.43, 0.69, 0.88, 0.99, 1.00, 0.91, 0.72, 0.49, 0.24, 0.03, 0, 0, 0, 0, 0, 0},          // 2 月
	{0, 0, 0, 0, 0, 0, 0.05, 0.25, 0.49, 0.73, 0.90, 0.99, 1.00, 0.92, 0.74, 0.52, 0.28, 0.07, 0, 0, 0, 0, 0, 0},       // 3 月
	{0, 0, 0, 0, 0, 0.01, 0.13, 0.34, 0.56, 0.77, 0.92, 1.00, 0.99, 0.91, 0.73, 0.53, 0.31, 0.11, 0, 0, 0, 0, 0, 0},    // 4 月
	{0, 0, 0, 0, 0, 0.03, 0.18, 0.39, 0.61, 0.80, 0.94, 1.00, 0.99, 0.90, 0.75, 0.56, 0.34, 0.15, 0.02, 0, 0, 0, 0, 0}, // 5 月
	{0, 0, 0, 0, 0, 0.04, 0.19, 0.39, 0.61, 0.79, 0.93, 1.00, 0.99, 0.91, 0.76, 0.58, 0.38, 0.18, 0.03, 0, 0, 0, 0, 0}, // 6 月
	{0, 0, 0, 0, 0, 0.03, 0.17, 0.38, 0.60, 0.79, 0.93, 1.00, 1.00, 0.92, 0.78, 0.59, 0.37, 0.18, 0.03, 0, 0, 0, 0, 0}, // 7 月
	{0, 0, 0, 0, 0, 0.01, 0.13, 0.34, 0.58, 0.79, 0.93, 1.00, 1.00, 0.91, 0.76, 0.56, 0.34, 0.14, 0.01, 0, 0, 0, 0, 0}, // 8 月
	{0, 0, 0, 0, 0, 0, 0.11, 0.33, 0.58, 0.80, 0.95, 1.00, 0.98, 0.87, 0.71, 0.50, 0.26, 0.06, 0, 0, 0, 0, 0, 0},       // 9 月
	{0, 0, 0, 0, 0, 0, 0.07, 0.29, 0.55, 0.79, 0.94, 1.00, 0.96, 0.82, 0.63, 0.39, 0.15, 0, 0, 0, 0, 0, 0, 0},          // 10 月
	{0, 0, 0, 0, 0, 0, 0.01, 0.22, 0.50, 0.76, 0.93, 1.00, 0.95, 0.81, 0.59, 0.33, 0.08, 0, 0, 0, 0, 0, 0, 0},          // 11 月
	{0, 0, 0, 0, 0, 0, 0, 0.15, 0.44, 0.70, 0.91, 1.00, 0.97, 0.84, 0.62, 0.35, 0.09, 0, 0, 0, 0, 0, 0, 0},             // 12 月
}

var (
	// 日电量相对晴天系数
	pvWeatherWeight = [4]float64{1.00, 0.55, 0.22, 0.12}
	// 小时内随机乘数区间（多云收窄到 0.60–1.10 贴合小时平均）
	pvHourURange = [4][2]float64{
		{0.95, 1.05}, // 晴
		{0.60, 1.10}, // 多云
		{0.85, 1.15}, // 阴
		{0.70, 1.10}, // 雨
	}
)

// ---------------------------------------------------------------- 注册

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if err := h.pvEnsureDef(); err != nil {
			fmt.Println("energy pv def:", err)
			return
		}
		if n, err := h.pvBackfill(); err != nil {
			fmt.Println("energy pv backfill:", err)
		} else if n > 0 {
			fmt.Printf("energy pv backfill: %d points\n", n)
		}
	})
}

// pvEnsureDef 幂等登记指标定义
func (h *H) pvEnsureDef() error {
	def := model.MetricDef{Code: pvCode, Name: pvName, Unit: pvUnit, Category: pvCategory, Agg: pvAgg, Synonyms: pvSynonyms}
	return h.DB.Where("code = ?", pvCode).Attrs(def).FirstOrCreate(&model.MetricDef{}).Error
}

// pvKWp 厂站装机容量（kWp）
func pvKWp(orgCode string, capWanM3 float64) float64 {
	if v, ok := pvCapacityKWp[orgCode]; ok {
		return v
	}
	return capWanM3 * pvKWpPerWanM3
}

func pvSeed(parts ...any) int64 {
	f := fnv.New64a()
	fmt.Fprint(f, parts...)
	return int64(f.Sum64() & math.MaxInt64)
}

func pvBetween(r *rand.Rand, b [2]float64) float64 { return b[0] + r.Float64()*(b[1]-b[0]) }

// pvDayWeather 决定某天的区域天气类型（包含梅雨窗口与雨天对齐）
func pvDayWeather(d time.Time) pvWeatherType {
	if d.YearDay()%pvRainCycle == pvRainDay {
		return pvRain
	}
	r := rand.New(rand.NewSource(pvSeed("pv-weather", d.Format("2006-01-02"))))
	p := r.Float64()
	m, day := d.Month(), d.Day()
	meiyu := (m == time.June && day >= 15) || (m == time.July && day <= 10)
	if meiyu {
		switch {
		case p < 0.15:
			return pvSunny
		case p < 0.45:
			return pvCloudy
		case p < 0.75:
			return pvOvercast
		default:
			return pvRain
		}
	}
	switch {
	case p < 0.35:
		return pvSunny
	case p < 0.70:
		return pvCloudy
	case p < 0.90:
		return pvOvercast
	default:
		return pvRain
	}
}

// pvMonthNorm 计算某年某月全部自然日的天气权重和（用于按月归一）
func pvMonthNorm(year int, month time.Month, loc *time.Location) float64 {
	first := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	next := first.AddDate(0, 1, 0)
	sum := 0.0
	for d := first; d.Before(next); d = d.AddDate(0, 0, 1) {
		sum += pvWeatherWeight[pvDayWeather(d)]
	}
	return sum
}

// pvDailyCurve 生成某厂在某日 0–23 时的逐时发电量（kWh）
func pvDailyCurve(plantID uint, kwp float64, d time.Time, monthWeightSum float64) [24]float64 {
	var out [24]float64
	if kwp <= 0 || monthWeightSum <= 0 {
		return out
	}
	m := int(d.Month()) - 1
	wt := pvDayWeather(d)
	r := rand.New(rand.NewSource(pvSeed("pv-plant", plantID, d.Format("2006-01-02"))))
	jit := 1 + (r.Float64()*2-1)*pvPlantJitter
	eDay := kwp * pvH1 * pvMonthShare[m] * (pvWeatherWeight[wt] / monthWeightSum) * jit

	var raw [24]float64
	sumW := 0.0
	for h := 0; h < 24; h++ {
		c := pvHourCoef[m][h]
		if c <= 0 {
			continue
		}
		u := pvBetween(r, pvHourURange[wt])
		raw[h] = c * u
		sumW += raw[h]
	}
	if sumW <= 0 {
		return out
	}
	capH := kwp * pvMaxPowerRatio
	for h := 0; h < 24; h++ {
		if raw[h] <= 0 {
			continue
		}
		v := eDay * raw[h] / sumW
		if v > capH {
			v = capH
		}
		out[h] = math.Round(v*100) / 100
	}
	return out
}

// pvBackfill 为每个厂按 power 同周期逐小时幂等补齐 pv_gen 数据，返回新插入点数
func (h *H) pvBackfill() (int, error) {
	var plants []model.Plant
	if err := h.DB.Order("id").Find(&plants).Error; err != nil {
		return 0, err
	}
	total := 0
	for _, pl := range plants {
		var first, last model.MetricPoint
		if h.DB.Where("plant_id = ? AND code = ?", pl.ID, "power").Order("ts").First(&first).Error != nil {
			continue // 该厂无基础时序，跳过
		}
		h.DB.Where("plant_id = ? AND code = ?", pl.ID, "power").Order("ts desc").First(&last)
		var org model.Org
		h.DB.Select("code").First(&org, pl.OrgID)
		kwp := pvKWp(org.Code, pl.Capacity)

		start := first.TS.Local().Truncate(time.Hour)
		end := last.TS.Local().Truncate(time.Hour)

		var have []time.Time
		h.DB.Model(&model.MetricPoint{}).
			Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", pl.ID, pvCode, start.Add(-time.Minute), end.Add(time.Minute)).
			Pluck("ts", &have)
		seen := make(map[string]bool, len(have))
		for _, t := range have {
			seen[t.Local().Truncate(time.Hour).Format("2006-01-02 15")] = true
		}

		monthSum := map[string]float64{}
		dayCurves := map[string][24]float64{}
		var batch []model.MetricPoint

		for ts := start; !ts.After(end); ts = ts.Add(time.Hour) {
			hk := ts.Format("2006-01-02 15")
			if seen[hk] {
				continue
			}
			dk := ts.Format("2006-01-02")
			curve, ok := dayCurves[dk]
			if !ok {
				mk := ts.Format("2006-01")
				ms, hasM := monthSum[mk]
				if !hasM {
					ms = pvMonthNorm(ts.Year(), ts.Month(), ts.Location())
					monthSum[mk] = ms
				}
				curve = pvDailyCurve(pl.ID, kwp, ts, ms)
				dayCurves[dk] = curve
			}
			batch = append(batch, model.MetricPoint{
				PlantID: pl.ID,
				Code:    pvCode,
				TS:      ts,
				Value:   curve[ts.Hour()],
			})
		}
		if len(batch) == 0 {
			continue
		}
		if err := h.DB.CreateInBatches(batch, 500).Error; err != nil {
			return total, err
		}
		total += len(batch)
	}
	return total, nil
}
