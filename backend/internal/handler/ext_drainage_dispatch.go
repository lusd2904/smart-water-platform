package handler

// ext_drainage_dispatch.go 厂站网调度（T25 第 2a 批）：约束总览 / 连通拓扑 / 全链水量平衡。
// 三个接口均为只读，按 mw.Get(c).PlantIDs 过滤，返回体顶部都有 note 说明数据口径。
// 统一响应外壳为 {code,msg,data}，下面描述的是 data 的结构。
// 凡标注「演示口径，非考核」(caliber) 的字段都是演示估算，不得用于考核。
//
// ===== 1. GET /drainage/dispatch/overview （D01 约束总览）=====
// {
//   "note":   "数据口径说明",
//   "asOf":   "生成时间",
//   "plants": [{ "id","name","short",
//               "capacity": 设计规模 万m³/d, "capH": 设计小时水量 m³/h,
//               "inflow": 当前小时进厂水量 m³/h, "load": 负荷率 %,
//               "remain": 剩余能力 万m³/d（可为负）, "status": "ok|warn|over|nodata",
//               "hasData": bool, "dataTs": 最近数据时间, "stale": 超过 3h 未更新 }],
//   "levelTop": [{ "id","name","plantId","kind","status","level": 前池液位 m,
//               "alert": 警戒液位 m, "margin": 距警戒 m, "source": "monitor|station" }],  // 距警戒升序 Top10
//   "storage": { "count", "capacity": 总容积 m³, "available": 可用容积 m³, "availRate": 可用容积率 %,
//               "caliber", "items": [{ "id","name","plantId","capacity","level","fillRate","availRate","status" }] },
//   "rain":    { "note", "stations": 雨量站数, "recent": [{ "ts","v" }]（过去 6h，mm/h）,
//               "forecast": [{ "ts","v","source": "data|persistence" }]（未来 6h）, "recent6h", "forecast6h" },
//   "cso":     { "total": CSO 总数, "risk": 溢流风险点数, "rule": 判定规则,
//               "items": [{ "id","code","plantId","river","status","dryFlow","lng","lat","reason" }] }（最多 20 条）,
//   "modes":   { "note", "total", "items": [{ "key": economic|full|joint|preset|local, "name", "n", "pumps": 运行泵数, "ratio": % }] },
//   "suggestions": [{ "id","plantId","kind": "overload|prelower|low","level","model","confidence",
//               "conclusion","evidence","action","caliber","triggers": [{ "name","value","limit","unit" }],
//               "targets": [{ "type": "pump|storage","id","name","command" }]（可直接作 POST orders 的 targets）,
//               "actions": [{ "targetType","targetId","action","params" }]（可直接作 POST simulate 的 actions） }],
//   "riverLevel": { "available": bool, "note": "口径", "value": 最不利受纳河道外江水位 m,
//               "limit": 对应停排水位 m, "margin": 余量 m（停排水位−外江水位，负值表示已顶托）,
//               "river": 受纳河道, "caliber": "演示口径，非考核", "backed": 是否已顶托,
//               "levee": 就近堤段, "station": 外江测站 }
// }
//
// ===== 2. GET /drainage/dispatch/topology[?plantId=] （厂—泵站—调蓄—CSO—排口连通关系）=====
// {
//   "note":  "数据口径说明",
//   "nodes": [{ "id": "plant-1|zone-3|pump-12|storage-5|cso-7|outfall-9", "type": "plant|zone|pump|storage|cso|outfall",
//               "subtype": 泵站/排口的 kind, "code","name","lng","lat","plantId","zoneId","manholeId","status",
//               "capacity", "level": 前池液位 m（泵站/调蓄池）, "river": 受纳水体（排口）, "coordOk": bool }],
//   "edges": [{ "from","to", "kind": "pipe|colocated|plant_outfall|ledger|catchment",
//               "source": 依据说明, "verified": 是否由管线/同井位实际推出, "hops": 管段跳数（仅 pipe） }],
//   "unlinked": [{ "id","type","name","plantId", "reason": "no_coord|no_manhole|manhole_not_in_network|no_downstream_target|no_upstream" }],
//   "interplant": { "available": false, "note": "厂间互联台账未建（X25），不画边" },
//   "stats": { "nodes","edges","verified","unlinked","rainOutfallNoEdge": 无真实上游而未入图的雨水排口数 }
// }
//
// ===== 3. GET /drainage/dispatch/balance （D04 全链水量平衡 + D05 COD/氨氮通量剖面）=====
// {
//   "note":   "数据口径说明",
//   "asOf":   "生成时间",
//   "window": { "hours": 24, "from", "to", "unit": "万m³" },
//   "sankey": { "nodes": [{ "id","name","stage": "zone|lift|plant|cso|storage|out|river","plantId","value","est": bool,"caliber" }],
//               "links": [{ "source","target","value","est": bool }] },
//   "closure": { "in","out","diff","diffRate", "caliber", "note" },
//   "plants":  [{ "id","name","rain24h": mm, "zoneIn","lift","plantIn","cso","storage","out","closureDiff","closureRate", "profile": [...] }],
//   "profile": [{ "stage": "zone|lift|plant_in|plant_out|river", "label", "volume": 万m³,
//               "cod": { "conc": mg/L, "flux": kg, "est": bool }, "nh3": { 同 cod } }],
//   "inflow72": { "plants": [{ "id","name","short",
//               "series": [{ "ts", "actual": 前 48 h 实测 m³/h, "forecast": 后 24 h 预测 m³/h }] }],
//               "anchor": 实测末小时（inflow 未覆盖当前小时时，改为最后有数据的小时）,
//               "note": 算法说明，数据未覆盖当前时间时含「数据截至」, "caliber": "演示口径，非考核" }
// }

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const (
	dispCaliber    = "演示口径，非考核"
	dispLevelAlert = 4.2  // 泵站前池预警液位 m（与种子监测点 limit 一致）
	dispLevelWarn  = 3.2  // 前池高液位关注线 m（沿用旧调度总览的雨前预降线）
	dispRunoffCoef = 0.55 // 综合径流系数（balance 用）
)

func dispR2(v float64) float64 { return math.Round(v*100) / 100 }

func dispClamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

type dispNA struct {
	Available bool   `json:"available"`
	Note      string `json:"note"`
}

type dispPlantLoad struct {
	ID       uint       `json:"id"`
	Name     string     `json:"name"`
	Short    string     `json:"short"`
	Capacity float64    `json:"capacity"`
	CapH     float64    `json:"capH"`
	Inflow   float64    `json:"inflow"`
	Load     float64    `json:"load"`
	Remain   float64    `json:"remain"`
	Status   string     `json:"status"`
	HasData  bool       `json:"hasData"`
	DataTS   *time.Time `json:"dataTs"`
	Stale    bool       `json:"stale"`
}

type dispLevelRow struct {
	ID      uint    `json:"id"`
	Name    string  `json:"name"`
	PlantID uint    `json:"plantId"`
	Kind    string  `json:"kind"`
	Status  string  `json:"status"`
	Level   float64 `json:"level"`
	Alert   float64 `json:"alert"`
	Margin  float64 `json:"margin"`
	Source  string  `json:"source"`
}

type dispStorageItem struct {
	ID        uint    `json:"id"`
	Name      string  `json:"name"`
	PlantID   uint    `json:"plantId"`
	Capacity  float64 `json:"capacity"`
	Level     float64 `json:"level"`
	FillRate  float64 `json:"fillRate"`
	AvailRate float64 `json:"availRate"`
	Status    string  `json:"status"`
}

type dispStorage struct {
	Count     int               `json:"count"`
	Capacity  float64           `json:"capacity"`
	Available float64           `json:"available"`
	AvailRate float64           `json:"availRate"`
	Caliber   string            `json:"caliber"`
	Items     []dispStorageItem `json:"items"`
}

type dispRainPoint struct {
	TS     time.Time `json:"ts"`
	V      float64   `json:"v"`
	Source string    `json:"source,omitempty"`
}

type dispRain struct {
	Note       string          `json:"note"`
	Stations   int             `json:"stations"`
	Recent     []dispRainPoint `json:"recent"`
	Forecast   []dispRainPoint `json:"forecast"`
	Recent6h   float64         `json:"recent6h"`
	Forecast6h float64         `json:"forecast6h"`
}

type dispCSORow struct {
	ID      uint    `json:"id"`
	Code    string  `json:"code"`
	PlantID uint    `json:"plantId"`
	River   string  `json:"river"`
	Status  string  `json:"status"`
	DryFlow bool    `json:"dryFlow"`
	Lng     float64 `json:"lng"`
	Lat     float64 `json:"lat"`
	Reason  string  `json:"reason"`
}

type dispCSO struct {
	Total int          `json:"total"`
	Risk  int          `json:"risk"`
	Rule  string       `json:"rule"`
	Items []dispCSORow `json:"items"`
}

type dispModeRow struct {
	Key   string  `json:"key"`
	Name  string  `json:"name"`
	N     int     `json:"n"`
	Pumps int     `json:"pumps"`
	Ratio float64 `json:"ratio"`
}

type dispModes struct {
	Note  string        `json:"note"`
	Total int           `json:"total"`
	Items []dispModeRow `json:"items"`
}

type dispOverviewResp struct {
	Note        string           `json:"note"`
	AsOf        time.Time        `json:"asOf"`
	Plants      []dispPlantLoad  `json:"plants"`
	LevelTop    []dispLevelRow   `json:"levelTop"`
	Storage     dispStorage      `json:"storage"`
	Rain        dispRain         `json:"rain"`
	CSO         dispCSO          `json:"cso"`
	Modes       dispModes        `json:"modes"`
	RiverLevel  dispRiverLevel   `json:"riverLevel"`
	Suggestions []dispSuggestion `json:"suggestions"`
}

// dispLatest 取每厂在 (since, until] 内某指标最近的一个点。
func (h *H) dispLatest(ids []uint, code string, since, until time.Time) map[uint]model.MetricPoint {
	var pts []model.MetricPoint
	h.DB.Where("plant_id IN ? AND code = ? AND ts >= ? AND ts <= ?", ids, code, since, until).Order("ts").Find(&pts)
	out := map[uint]model.MetricPoint{}
	for _, p := range pts {
		out[p.PlantID] = p
	}
	return out
}

// dispLevelPoints 泵站前池液位监测点，按泵站 ID 索引。
func (h *H) dispLevelPoints(ids []uint) map[uint]model.MonitorPoint {
	var pts []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind = ? AND target = ?", ids, "level", "pump").Order("id").Find(&pts)
	out := map[uint]model.MonitorPoint{}
	for _, p := range pts {
		out[p.TargetID] = p
	}
	return out
}

// dispStationLevel 前池液位：监测点在线取最近值，否则取泵站档案液位；警戒值取监测点 limit，缺省 4.2 m。
func dispStationLevel(s model.PumpStation, pts map[uint]model.MonitorPoint) (lv, alert float64, src string, online, hasPt bool) {
	lv, alert, src = s.Level, dispLevelAlert, "station"
	p, ok := pts[s.ID]
	if !ok {
		return lv, alert, src, true, false
	}
	if p.Limit > 0 {
		alert = p.Limit
	}
	if p.Online {
		lv, src = p.Last, "monitor"
	}
	return lv, alert, src, p.Online, true
}

// dispPumpMode 泵站运行模式推断（库内无模式字段）。
func dispPumpMode(s model.PumpStation, lv float64, offline bool, rain6 float64) string {
	switch {
	case offline:
		return "preset"
	case s.Status != "running":
		return "local"
	case rain6 >= 5 || lv >= dispLevelWarn:
		return "full"
	case lv < 2.5 && rain6 < 1:
		return "economic"
	}
	return "joint"
}

// dispRainWindow 过去 6h 实况 + 未来 6h 降雨；数据来源同 drRainHourly（雨量站监测点读数）。
// 库内若有未来时刻读数则直接采用，否则按最近一小时雨量以 0.6 衰减外推。
func (h *H) dispRainWindow(ids []uint, hourNow time.Time) dispRain {
	_, hourly, n := h.drRainHourly(ids, 6)
	out := dispRain{Stations: n, Recent: []dispRainPoint{}, Forecast: []dispRainPoint{},
		Note: "过去 6h 为雨量站小时均值（mm/h）；未来 6h 优先取库内未来时刻读数，没有时按最近一小时雨量以 0.6 衰减外推（演示口径，非考核）"}
	for i := -5; i <= 0; i++ {
		ts := hourNow.Add(time.Duration(i) * time.Hour)
		v := hourly[ts.Unix()]
		out.Recent = append(out.Recent, dispRainPoint{TS: ts, V: dispR2(v)})
		out.Recent6h += v
	}
	base := hourly[hourNow.Unix()]
	if base == 0 {
		base = hourly[hourNow.Add(-time.Hour).Unix()]
	}
	for i := 1; i <= 6; i++ {
		ts := hourNow.Add(time.Duration(i) * time.Hour)
		v, src := base*math.Pow(0.6, float64(i)), "persistence"
		if x, ok := hourly[ts.Unix()]; ok {
			v, src = x, "data"
		}
		out.Forecast = append(out.Forecast, dispRainPoint{TS: ts, V: dispR2(v), Source: src})
		out.Forecast6h += v
	}
	out.Recent6h, out.Forecast6h = dispR2(out.Recent6h), dispR2(out.Forecast6h)
	return out
}

var dispModeDefs = []struct{ Key, Name string }{
	{"economic", "经济恒液位"}, {"full", "暴雨全负荷"}, {"joint", "联调"}, {"preset", "断网预置"}, {"local", "本地"},
}

// drDispatchOverview GET /drainage/dispatch/overview（D01 约束总览）
func (h *H) drDispatchOverview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	now := time.Now()
	hourNow := now.Truncate(time.Hour)

	// 1) 各厂当前小时负荷率与剩余能力
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	latest := h.dispLatest(ids, "inflow", hourNow.Add(-6*time.Hour), now)
	plOut := make([]dispPlantLoad, 0, len(plants))
	for _, p := range plants {
		capH := p.Capacity * 10000 / 24
		row := dispPlantLoad{ID: p.ID, Name: p.Name, Short: p.ShortName, Capacity: p.Capacity, CapH: dispR2(capH), Remain: p.Capacity, Status: "nodata"}
		if pt, ok := latest[p.ID]; ok && capH > 0 {
			ts := pt.TS
			row.HasData, row.DataTS = true, &ts
			row.Inflow = dispR2(pt.Value)
			row.Load = dispR2(pt.Value / capH * 100)
			row.Remain = dispR2(p.Capacity - pt.Value*24/10000)
			row.Stale = now.Sub(pt.TS) > 3*time.Hour
			switch {
			case row.Load >= 100:
				row.Status = "over"
			case row.Load >= 85:
				row.Status = "warn"
			default:
				row.Status = "ok"
			}
		}
		plOut = append(plOut, row)
	}

	// 2) 降雨（复用 drRainHourly 的数据来源）
	rain := h.dispRainWindow(ids, hourNow)
	rain6 := rain.Recent6h + rain.Forecast6h

	// 3) 泵站前池液位 / 调蓄池可用容积 / 运行模式
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	lvPts := h.dispLevelPoints(ids)
	levelRows := []dispLevelRow{}
	storage := dispStorage{Caliber: dispCaliber, Items: []dispStorageItem{}}
	zoneMax := map[uint]float64{} // 片区内非雨水泵站/调蓄池的最高前池液位，供 CSO 风险判定
	modeBy := map[string]*dispModeRow{}
	modes := dispModes{Items: []dispModeRow{}}
	for _, d := range dispModeDefs {
		modeBy[d.Key] = &dispModeRow{Key: d.Key, Name: d.Name}
	}
	for _, s := range stations {
		lv, alert, src, online, hasPt := dispStationLevel(s, lvPts)
		if s.Kind != "rain" && lv > zoneMax[s.ZoneID] {
			zoneMax[s.ZoneID] = lv
		}
		if s.Kind == "storage" {
			fill := dispClamp(lv/dispLevelAlert, 0, 1)
			storage.Count++
			storage.Capacity += s.Capacity
			storage.Available += s.Capacity * (1 - fill)
			storage.Items = append(storage.Items, dispStorageItem{ID: s.ID, Name: s.Name, PlantID: s.PlantID, Capacity: s.Capacity,
				Level: dispR2(lv), FillRate: dispR2(fill * 100), AvailRate: dispR2((1 - fill) * 100), Status: s.Status})
			continue
		}
		levelRows = append(levelRows, dispLevelRow{ID: s.ID, Name: s.Name, PlantID: s.PlantID, Kind: s.Kind, Status: s.Status,
			Level: dispR2(lv), Alert: dispR2(alert), Margin: dispR2(alert - lv), Source: src})
		m := modeBy[dispPumpMode(s, lv, hasPt && !online, rain6)]
		m.N++
		if s.Status == "running" {
			m.Pumps += s.PumpCount
		}
		modes.Total++
	}
	sort.SliceStable(levelRows, func(i, j int) bool {
		if levelRows[i].Margin != levelRows[j].Margin {
			return levelRows[i].Margin < levelRows[j].Margin
		}
		return levelRows[i].ID < levelRows[j].ID
	})
	if len(levelRows) > 10 {
		levelRows = levelRows[:10]
	}
	if storage.Capacity > 0 {
		storage.AvailRate = dispR2(storage.Available / storage.Capacity * 100)
	}
	storage.Capacity, storage.Available = dispR2(storage.Capacity), dispR2(storage.Available)
	for _, d := range dispModeDefs {
		m := modeBy[d.Key]
		if modes.Total > 0 {
			m.Ratio = dispR2(float64(m.N) / float64(modes.Total) * 100)
		}
		modes.Items = append(modes.Items, *m)
	}
	modes.Note = "库内无运行模式字段，按规则从运行泵数、前池液位、降雨推断（演示口径，非考核）：" +
		"监测点离线→断网预置；未处于 running→本地；运行中且(近 6h+未来 6h 降雨≥5 mm 或前池液位≥3.2 m)→暴雨全负荷；" +
		"运行中且液位<2.5 m 且降雨<1 mm→经济恒液位；其余→联调。统计对象为污水/雨水/一体化泵站，不含调蓄池"

	// 4) 溢流（CSO）风险点
	var outs []model.Outfall
	h.DB.Where("plant_id IN ? AND kind = ?", ids, "cso").Order("id").Find(&outs)
	cso := dispCSO{Total: len(outs), Items: []dispCSORow{},
		Rule: "CSO 排口满足任一条即计风险点：①同片区泵站/调蓄池前池液位≥3.2 m；②近 6h+未来 6h 降雨≥5 mm 且排口状态非 normal 或晴天有水（演示口径，非考核）"}
	for _, o := range outs {
		reason := ""
		if z := zoneMax[o.ZoneID]; o.ZoneID != 0 && z >= dispLevelWarn {
			reason = fmt.Sprintf("同片区泵站/调蓄池前池液位 %.1f m ≥ %.1f m", z, dispLevelWarn)
		} else if rain6 >= 5 && (o.Status != "normal" || o.DryFlow) {
			reason = fmt.Sprintf("近 6h+未来 6h 降雨 %.1f mm，排口淤堵或晴天有水", rain6)
		}
		if reason == "" {
			continue
		}
		cso.Risk++
		if len(cso.Items) < 20 {
			cso.Items = append(cso.Items, dispCSORow{ID: o.ID, Code: o.Code, PlantID: o.PlantID, River: o.River, Status: o.Status,
				DryFlow: o.DryFlow, Lng: o.Lng, Lat: o.Lat, Reason: reason})
		}
	}

	resp.OK(c, dispOverviewResp{
		Note: "约束总览口径：负荷率=各厂 inflow 指标最近一个小时点 ÷ 设计小时水量（设计规模万m³/d×10000/24），剩余能力=设计规模−当前小时水量×24/10000；" +
			"前池液位优先取在线监测点最近值，否则取泵站档案液位，警戒值取监测点 limit（缺省 4.2 m）；" +
			"调蓄池可用容积率按前池液位/警戒液位线性估算（水位—库容曲线 X28 未建，演示口径，非考核）；" +
			"未来 6h 降雨、泵站运行模式、溢流风险点的推断规则见各自 note/rule；河道水位约束见 riverLevel（外江水位按河道名关联堤防测站读时计算，取本厂排口与易涝点中余量最小的一条）；调度建议 suggestions 为规则推断（负荷率≥85% 减泵/分流，前池液位≥3.2 m 预降/预放空，负荷率<60% 提示富余；演示口径，非考核）",
		AsOf: now, Plants: plOut, LevelTop: levelRows, Storage: storage, Rain: rain, CSO: cso, Modes: modes,
		RiverLevel:  h.drJointRiverLevel(ids, now),
		Suggestions: h.dispSuggestions(plOut, stations, lvPts, rain),
	})
}

// ---------------- 1b. 调度建议：规则推断（演示口径，非考核）----------------

const (
	dispOverloadLoad = 85.0 // 负荷率关注线 %，与 plants[].status=warn 一致
	dispLowLoad      = 60.0 // 富余提示线 %
	dispSpareLoad    = 75.0 // 可承接分流的厂负荷率上限 %
	dispReducePct    = 20.0 // 中途泵站降频 %
	dispDivertPct    = 10.0 // 厂间分流 %
	dispPreLevelM    = 1.5  // 雨前预降目标液位 m
	dispStorKeepPct  = 20.0 // 调蓄池雨前放空后保留库容 %
)

type dispSuggTarget struct {
	Type    string `json:"type"`
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
}

type dispTrigger struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Limit float64 `json:"limit,omitempty"`
	Unit  string  `json:"unit"`
}

type dispSuggestion struct {
	ID         string           `json:"id"`
	PlantID    uint             `json:"plantId"`
	Kind       string           `json:"kind"`
	Level      string           `json:"level"`
	Model      string           `json:"model"`
	Confidence float64          `json:"confidence"`
	Conclusion string           `json:"conclusion"`
	Evidence   string           `json:"evidence"`
	Action     string           `json:"action"`
	Caliber    string           `json:"caliber"`
	Triggers   []dispTrigger    `json:"triggers"`
	Targets    []dispSuggTarget `json:"targets"`
	Actions    []drSimActionIn  `json:"actions"`
}

type dispHLRow struct {
	s  model.PumpStation
	lv float64
}

// dispSuggestions 按当前负荷率、前池液位、调蓄状态和降雨给出调度建议，顺序为 overload → prelower → low。
// targets 只含泵站/调蓄池，可直接作 POST /drainage/dispatch/orders 的 targets；
// actions 含厂间分流，可直接作 POST /drainage/dispatch/simulate 的 actions。
func (h *H) dispSuggestions(plants []dispPlantLoad, stations []model.PumpStation, lvPts map[uint]model.MonitorPoint, rain dispRain) []dispSuggestion {
	accNet := h.drModelAcc("厂网河联合调度模型", 85)
	accCSO := h.drModelAcc("溢流风险预测模型", 83)
	rain12 := dispR2(rain.Recent6h + rain.Forecast6h)
	byPlant := map[uint][]model.PumpStation{}
	for _, s := range stations {
		byPlant[s.PlantID] = append(byPlant[s.PlantID], s)
	}
	short := func(p dispPlantLoad) string {
		if p.Short != "" {
			return p.Short
		}
		return p.Name
	}
	spareOf := func(self uint) (dispPlantLoad, bool) {
		var best dispPlantLoad
		found := false
		for _, p := range plants {
			if p.ID == self || !p.HasData || p.Stale || p.Load >= dispSpareLoad || p.Remain <= 0 {
				continue
			}
			if !found || p.Load < best.Load {
				best, found = p, true
			}
		}
		return best, found
	}
	rainTrig := dispTrigger{Name: "近 6h+未来 6h 降雨", Value: rain12, Unit: "mm"}

	var over, pre, low []dispSuggestion
	for _, p := range plants {
		sts := byPlant[p.ID]
		if p.HasData && p.Load >= dispOverloadLoad {
			mids := []model.PumpStation{}
			for _, s := range sts {
				if (s.Kind == "sewage" || s.Kind == "integrated") && s.Status == "running" {
					mids = append(mids, s)
				}
			}
			sort.SliceStable(mids, func(i, j int) bool { return mids[i].Capacity > mids[j].Capacity })
			if len(mids) > 3 {
				mids = mids[:3]
			}
			sg := dispSuggestion{ID: fmt.Sprintf("overload-%d", p.ID), PlantID: p.ID, Kind: "overload", Level: "orange",
				Model: "厂网河联合调度模型", Confidence: accNet, Caliber: dispCaliber,
				Triggers: []dispTrigger{{Name: "负荷率", Value: p.Load, Limit: dispOverloadLoad, Unit: "%"}, rainTrig},
				Targets:  []dispSuggTarget{}, Actions: []drSimActionIn{}}
			if p.Load >= 100 {
				sg.Level = "red"
			}
			acts, names := []string{}, []string{}
			for _, s := range mids {
				sg.Targets = append(sg.Targets, dispSuggTarget{Type: "pump", ID: s.ID, Name: s.Name,
					Command: fmt.Sprintf("降频 %.0f%% 运行，前池液位上限放宽至 3.5m", dispReducePct)})
				sg.Actions = append(sg.Actions, drSimActionIn{TargetType: "pump", TargetID: s.ID, Action: "减泵", Params: drSimParams{ReducePct: dispReducePct}})
				names = append(names, s.Name)
			}
			if len(names) > 0 {
				acts = append(acts, fmt.Sprintf("利用管网在线调蓄削峰：%s 降频 %.0f%%", strings.Join(names, "、"), dispReducePct))
			}
			if o, ok := spareOf(p.ID); ok {
				sg.Actions = append(sg.Actions, drSimActionIn{TargetType: "plant", TargetID: p.ID, Action: "分流", Params: drSimParams{DivertPct: dispDivertPct, ToPlantID: o.ID}})
				acts = append(acts, fmt.Sprintf("经厂间互联向%s分流 %.0f%%（该厂负荷率 %.0f%%，余 %.2f 万m³/d；互联能力以模拟结果为准）", short(o), dispDivertPct, o.Load, o.Remain))
			}
			if len(acts) == 0 {
				acts = append(acts, "片区内无运行中的污水/一体化中途泵站，也无可承接分流的厂，建议厂内启用应急处理能力")
			}
			sg.Conclusion = fmt.Sprintf("%s当前负荷率 %.0f%%，超过 %.0f%% 关注线", short(p), p.Load, dispOverloadLoad)
			sg.Evidence = fmt.Sprintf("进厂 %.0f m³/h，设计 %.0f m³/h，剩余能力 %.2f 万m³/d；近 6h+未来 6h 降雨 %.1f mm", p.Inflow, p.CapH, p.Remain, rain12)
			sg.Action = strings.Join(acts, "；")
			over = append(over, sg)
		} else if p.HasData && !p.Stale && p.Load < dispLowLoad {
			low = append(low, dispSuggestion{ID: fmt.Sprintf("low-%d", p.ID), PlantID: p.ID, Kind: "low", Level: "blue",
				Model: "厂网河联合调度模型", Confidence: accNet, Caliber: dispCaliber,
				Conclusion: fmt.Sprintf("%s当前负荷率 %.0f%%，有富余处理能力", short(p), p.Load),
				Evidence:   fmt.Sprintf("剩余能力 %.2f 万m³/d，设计 %.1f 万m³/d", p.Remain, p.Capacity),
				Action:     "可承接相邻片区转输水量，或安排检修窗口",
				Triggers:   []dispTrigger{{Name: "负荷率", Value: p.Load, Limit: dispLowLoad, Unit: "%"}},
				Targets:    []dispSuggTarget{}, Actions: []drSimActionIn{}})
		}

		hl := []dispHLRow{}
		for _, s := range sts {
			if s.Kind == "rain" {
				continue
			}
			if lv, _, _, _, _ := dispStationLevel(s, lvPts); lv >= dispLevelWarn {
				hl = append(hl, dispHLRow{s: s, lv: lv})
			}
		}
		if len(hl) == 0 {
			continue
		}
		sort.SliceStable(hl, func(i, j int) bool { return hl[i].lv > hl[j].lv })
		if len(hl) > 3 {
			hl = hl[:3]
		}
		sg := dispSuggestion{ID: fmt.Sprintf("prelower-%d", p.ID), PlantID: p.ID, Kind: "prelower", Level: "yellow",
			Model: "溢流风险预测模型", Confidence: accCSO, Caliber: dispCaliber,
			Triggers: []dispTrigger{{Name: "前池最高液位", Value: dispR2(hl[0].lv), Limit: dispLevelWarn, Unit: "m"}, rainTrig},
			Targets:  []dispSuggTarget{}, Actions: []drSimActionIn{}}
		if rain12 >= 5 {
			sg.Level = "orange"
		}
		names := []string{}
		for _, x := range hl {
			if x.s.Kind == "storage" {
				fill := dispClamp(x.lv/dispLevelAlert, 0.01, 1)
				rel := dispClamp((fill-dispStorKeepPct/100)/fill*100, 1, 100)
				sg.Targets = append(sg.Targets, dispSuggTarget{Type: "storage", ID: x.s.ID, Name: x.s.Name,
					Command: fmt.Sprintf("雨前放空至 %.0f%% 库容", dispStorKeepPct)})
				sg.Actions = append(sg.Actions, drSimActionIn{TargetType: "storage", TargetID: x.s.ID, Action: "调蓄", Params: drSimParams{ReleasePct: dispR2(rel)}})
			} else {
				sg.Targets = append(sg.Targets, dispSuggTarget{Type: "pump", ID: x.s.ID, Name: x.s.Name,
					Command: fmt.Sprintf("前池液位降至 %.1fm 运行", dispPreLevelM)})
				sg.Actions = append(sg.Actions, drSimActionIn{TargetType: "pump", TargetID: x.s.ID, Action: "预降", Params: drSimParams{TargetLevelM: dispPreLevelM}})
			}
			names = append(names, fmt.Sprintf("%s(%.1fm)", x.s.Name, x.lv))
		}
		sg.Conclusion = fmt.Sprintf("%s片区 %d 座站点前池高液位，降雨时溢流风险上升", short(p), len(hl))
		sg.Evidence = fmt.Sprintf("前池液位 ≥%.1fm（预警 %.1fm）：%s；近 6h+未来 6h 降雨 %.1f mm", dispLevelWarn, dispLevelAlert, strings.Join(names, "、"), rain12)
		sg.Action = "建议雨前预降液位、调蓄池预放空，腾出管网调蓄空间"
		pre = append(pre, sg)
	}
	out := make([]dispSuggestion, 0, len(over)+len(pre)+len(low))
	out = append(out, over...)
	out = append(out, pre...)
	return append(out, low...)
}

// ---------------- 2. topology：厂—泵站—调蓄—CSO—排口连通关系 ----------------

const (
	dispPipeNetTTL       = 10 * time.Minute
	dispMaxHops          = 400 // 沿管线下游追溯的最大管段跳数
	dispMaxHitsPerSource = 3   // 每个泵站/调蓄池最多保留的最近下游设施数
)

// dispPipeNet 单厂管网的井级邻接（上游井 → 下游井，不分管种，含压力管）。
type dispPipeNet struct {
	loadedAt time.Time
	down     map[uint][]uint
	inNet    map[uint]bool
}

var (
	dispNetMu     sync.RWMutex
	dispNetLoadMu sync.Mutex
	dispNetCache  = map[uint]*dispPipeNet{}
)

type dispSegEnd struct {
	UpID   uint
	DownID uint
}

// dispPipeNetOf 按厂站懒加载并缓存井级邻接（带 TTL）。
func (h *H) dispPipeNetOf(pid uint) *dispPipeNet {
	fresh := func() *dispPipeNet {
		dispNetMu.RLock()
		defer dispNetMu.RUnlock()
		if n := dispNetCache[pid]; n != nil && time.Since(n.loadedAt) < dispPipeNetTTL {
			return n
		}
		return nil
	}
	if n := fresh(); n != nil {
		return n
	}
	dispNetLoadMu.Lock()
	defer dispNetLoadMu.Unlock()
	if n := fresh(); n != nil {
		return n
	}
	var segs []dispSegEnd
	h.DB.Model(&model.PipeSegment{}).Select("up_id, down_id").
		Where("plant_id = ? AND up_id <> 0 AND down_id <> 0 AND up_id <> down_id", pid).Order("id").Scan(&segs)
	net := &dispPipeNet{loadedAt: time.Now(), down: map[uint][]uint{}, inNet: map[uint]bool{}}
	for _, s := range segs {
		net.down[s.UpID] = append(net.down[s.UpID], s.DownID)
		net.inNet[s.UpID], net.inNet[s.DownID] = true, true
	}
	dispNetMu.Lock()
	dispNetCache[pid] = net
	dispNetMu.Unlock()
	return net
}

type dispHit struct {
	Manhole uint
	Hops    int
}

// dispTrace 纯函数：从 start 井沿下游 BFS，遇到 hosts 中的井即命中，命中后不再穿过该井继续向下。
// 最多返回 maxHits 个命中（按跳数从近到远），跳数不超过 maxHops。
func dispTrace(down map[uint][]uint, hosts map[uint]bool, start uint, maxHops, maxHits int) []dispHit {
	visited := map[uint]bool{start: true}
	frontier := []uint{start}
	var hits []dispHit
	for hops := 1; hops <= maxHops && len(frontier) > 0; hops++ {
		var next []uint
		for _, m := range frontier {
			for _, d := range down[m] {
				if visited[d] {
					continue
				}
				visited[d] = true
				if hosts[d] {
					hits = append(hits, dispHit{Manhole: d, Hops: hops})
					if len(hits) >= maxHits {
						return hits
					}
					continue
				}
				next = append(next, d)
			}
		}
		frontier = next
	}
	return hits
}

type dispTopoNode struct {
	ID       string   `json:"id"`
	RawID    uint     `json:"rawId"`
	Type     string   `json:"type"`
	Subtype  string   `json:"subtype,omitempty"`
	Code     string   `json:"code,omitempty"`
	Name     string   `json:"name"`
	Lng      float64  `json:"lng"`
	Lat      float64  `json:"lat"`
	PlantID  uint     `json:"plantId"`
	ZoneID   uint     `json:"zoneId,omitempty"`
	Manhole  uint     `json:"manholeId,omitempty"`
	Status   string   `json:"status,omitempty"`
	Capacity float64  `json:"capacity,omitempty"`
	Level    *float64 `json:"level,omitempty"`
	River    string   `json:"river,omitempty"`
	CoordOk  bool     `json:"coordOk"`
}

type dispTopoEdge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Verified bool   `json:"verified"`
	Hops     int    `json:"hops,omitempty"`
}

type dispUnlinked struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	PlantID uint   `json:"plantId"`
	Reason  string `json:"reason"`
}

type dispTopoStats struct {
	Nodes             int `json:"nodes"`
	Edges             int `json:"edges"`
	Verified          int `json:"verified"`
	Unlinked          int `json:"unlinked"`
	RainOutfallNoEdge int `json:"rainOutfallNoEdge"`
}

type dispTopoResp struct {
	Note       string         `json:"note"`
	Nodes      []dispTopoNode `json:"nodes"`
	Edges      []dispTopoEdge `json:"edges"`
	Unlinked   []dispUnlinked `json:"unlinked"`
	Interplant dispNA         `json:"interplant"`
	Stats      dispTopoStats  `json:"stats"`
}

func dispNodeID(typ string, id uint) string { return fmt.Sprintf("%s-%d", typ, id) }

func dispCoordOk(lng, lat float64) bool { return lng != 0 && lat != 0 }

// dispFilterIDs 把 ids 限定到 pid（pid 不在权限内则返回空，不越权）。
func dispFilterIDs(ids []uint, pid uint) []uint {
	for _, id := range ids {
		if id == pid {
			return []uint{pid}
		}
	}
	return []uint{}
}

type dispHost struct {
	id      string
	outfall bool
}

// drDispatchTopology GET /drainage/dispatch/topology[?plantId=]
func (h *H) drDispatchTopology(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if q := c.Query("plantId"); q != "" {
		pid, err := strconv.ParseUint(q, 10, 64)
		if err != nil {
			resp.Fail(c, 400, "plantId 无效")
			return
		}
		ids = dispFilterIDs(ids, uint(pid))
	}

	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	orgBy := map[uint]model.Org{}
	if len(plants) > 0 {
		orgIDs := make([]uint, 0, len(plants))
		for _, p := range plants {
			orgIDs = append(orgIDs, p.OrgID)
		}
		var orgs []model.Org
		h.DB.Where("id IN ?", orgIDs).Find(&orgs)
		for _, o := range orgs {
			orgBy[o.ID] = o
		}
	}
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	zoneBy := map[uint]model.DrainZone{}
	for _, z := range zones {
		zoneBy[z.ID] = z
	}
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	var outs []model.Outfall
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&outs)
	lvPts := h.dispLevelPoints(ids)

	nodes := []dispTopoNode{}
	edges := []dispTopoEdge{}
	unl := []dispUnlinked{}
	edgeSeen, unlSeen := map[string]bool{}, map[string]bool{}
	addEdge := func(from, to, kind, source string, verified bool, hops int) {
		k := from + "|" + to + "|" + kind
		if edgeSeen[k] {
			return
		}
		edgeSeen[k] = true
		edges = append(edges, dispTopoEdge{From: from, To: to, Kind: kind, Source: source, Verified: verified, Hops: hops})
	}
	addUnl := func(id, typ, name string, pid uint, reason string) {
		if unlSeen[id] {
			return
		}
		unlSeen[id] = true
		unl = append(unl, dispUnlinked{ID: id, Type: typ, Name: name, PlantID: pid, Reason: reason})
	}

	// 厂节点（坐标取组织树 orgs 上的厂站坐标）
	for _, p := range plants {
		o := orgBy[p.OrgID]
		nd := dispTopoNode{ID: dispNodeID("plant", p.ID), RawID: p.ID, Type: "plant", Name: p.Name, Lng: o.Lng, Lat: o.Lat, PlantID: p.ID,
			Status: p.Status, CoordOk: dispCoordOk(o.Lng, o.Lat)}
		nodes = append(nodes, nd)
		if !nd.CoordOk {
			addUnl(nd.ID, "plant", p.Name, p.ID, "no_coord")
		}
	}

	// 泵站/调蓄池/排口所在井 → 设施（用于同井位与管线下游追溯）
	hosts := map[uint][]dispHost{}
	hostSet := map[uint]bool{}
	stType := func(s model.PumpStation) string {
		if s.Kind == "storage" {
			return "storage"
		}
		return "pump"
	}
	ofType := func(o model.Outfall) string {
		if o.Kind == "cso" {
			return "cso"
		}
		return "outfall"
	}
	for _, s := range stations {
		if s.ManholeID != 0 {
			hosts[s.ManholeID] = append(hosts[s.ManholeID], dispHost{id: dispNodeID(stType(s), s.ID)})
			hostSet[s.ManholeID] = true
		}
	}
	for _, o := range outs {
		if o.ManholeID != 0 {
			hosts[o.ManholeID] = append(hosts[o.ManholeID], dispHost{id: dispNodeID(ofType(o), o.ID), outfall: true})
			hostSet[o.ManholeID] = true
		}
	}

	nets := map[uint]*dispPipeNet{}
	netOf := func(pid uint) *dispPipeNet {
		if n, ok := nets[pid]; ok {
			return n
		}
		n := h.dispPipeNetOf(pid)
		nets[pid] = n
		return n
	}

	zoneUsed := map[uint]bool{}
	hasUp := map[string]bool{} // 排口是否有经管线/同井位推出的上游
	zoneEdge := func(zid uint, to string) {
		if z, ok := zoneBy[zid]; ok && zid != 0 {
			zoneUsed[z.ID] = true
			addEdge(dispNodeID("zone", z.ID), to, "catchment", "设施 zone_id 归属的汇水片区（库内归属字段，未经管线验证）", false, 0)
		}
	}

	// 泵站 / 调蓄池
	for _, s := range stations {
		typ := stType(s)
		id := dispNodeID(typ, s.ID)
		lv, _, _, _, _ := dispStationLevel(s, lvPts)
		lvv := dispR2(lv)
		nd := dispTopoNode{ID: id, Type: typ, Subtype: s.Kind, RawID: s.ID, Code: s.Code, Name: s.Name, Lng: s.Lng, Lat: s.Lat, PlantID: s.PlantID,
			ZoneID: s.ZoneID, Manhole: s.ManholeID, Status: s.Status, Capacity: s.Capacity, Level: &lvv, CoordOk: dispCoordOk(s.Lng, s.Lat)}
		nodes = append(nodes, nd)
		zoneEdge(s.ZoneID, id)

		linked := false
		if s.ManholeID != 0 {
			for _, t := range hosts[s.ManholeID] { // 同井位排口
				if t.outfall {
					addEdge(id, t.id, "colocated", "泵站与排口位于同一检查井（manhole_id 相同）", true, 0)
					hasUp[t.id], linked = true, true
				}
			}
		}
		inNet := false
		if s.ManholeID != 0 {
			net := netOf(s.PlantID)
			inNet = net.inNet[s.ManholeID]
			if inNet {
				for _, hit := range dispTrace(net.down, hostSet, s.ManholeID, dispMaxHops, dispMaxHitsPerSource) {
					for _, t := range hosts[hit.Manhole] {
						if t.id == id {
							continue
						}
						addEdge(id, t.id, "pipe", fmt.Sprintf("管线下游追溯：自所在井沿 up_id→down_id 经 %d 段管段到达该设施所在井", hit.Hops), true, hit.Hops)
						if t.outfall {
							hasUp[t.id] = true
						}
						linked = true
					}
				}
			}
		}
		switch {
		case !nd.CoordOk:
			addUnl(id, typ, s.Name, s.PlantID, "no_coord")
		case s.ManholeID == 0:
			addUnl(id, typ, s.Name, s.PlantID, "no_manhole")
		case !inNet && !linked:
			addUnl(id, typ, s.Name, s.PlantID, "manhole_not_in_network")
		case !linked && s.Kind == "rain":
			addUnl(id, typ, s.Name, s.PlantID, "no_downstream_target")
		case !linked:
			// 管线追溯到末端未遇到其他设施：按 plant_id 归属画服务厂（未验证）
			addEdge(id, dispNodeID("plant", s.PlantID), "catchment", "管线追溯未遇到其他设施，按泵站 plant_id 归属服务厂（未经管线验证）", false, 0)
		}
	}

	// 排口：CSO 全部入图；出厂排口挂在厂下；雨水排口只有真实上游才入图
	rainNoEdge := 0
	for _, o := range outs {
		typ := ofType(o)
		id := dispNodeID(typ, o.ID)
		if o.Kind == "plant" {
			addEdge(dispNodeID("plant", o.PlantID), id, "plant_outfall", "排口 kind=plant（出厂排口），按 plant_id 归属（库内归属字段）", false, 0)
			hasUp[id] = true
		}
		if typ == "cso" {
			zoneEdge(o.ZoneID, id)
		}
		if typ != "cso" && !hasUp[id] {
			rainNoEdge++
			continue
		}
		nd := dispTopoNode{ID: id, Type: typ, Subtype: o.Kind, RawID: o.ID, Code: o.Code, Name: o.Code, Lng: o.Lng, Lat: o.Lat, PlantID: o.PlantID,
			ZoneID: o.ZoneID, Manhole: o.ManholeID, Status: o.Status, River: o.River, CoordOk: dispCoordOk(o.Lng, o.Lat)}
		nodes = append(nodes, nd)
		switch {
		case !nd.CoordOk:
			addUnl(id, typ, nd.Name, o.PlantID, "no_coord")
		case typ == "cso" && o.ManholeID == 0:
			addUnl(id, typ, nd.Name, o.PlantID, "no_manhole")
		case typ == "cso" && !hasUp[id]:
			addUnl(id, typ, nd.Name, o.PlantID, "no_upstream")
		}
	}

	// 被引用到的汇水片区节点
	for _, z := range zones {
		if !zoneUsed[z.ID] {
			continue
		}
		nd := dispTopoNode{ID: dispNodeID("zone", z.ID), RawID: z.ID, Type: "zone", Code: z.Code, Name: z.Name, Lng: z.Lng, Lat: z.Lat, PlantID: z.PlantID,
			CoordOk: dispCoordOk(z.Lng, z.Lat)}
		nodes = append(nodes, nd)
		if !nd.CoordOk {
			addUnl(nd.ID, "zone", z.Name, z.PlantID, "no_coord")
		}
	}

	verified := 0
	for _, e := range edges {
		if e.Verified {
			verified++
		}
	}
	resp.OK(c, dispTopoResp{
		Note: "连通关系口径：①管线边（pipe）：自泵站/调蓄池所在检查井沿管段 up_id→down_id 向下游广度优先追溯，遇到的首批泵站/调蓄池/排口所在井即为下游设施" +
			"（最多 3 个、400 跳，命中后不再穿过）；②同井位边（colocated）：泵站与排口 manhole_id 相同；③catchment/plant_outfall 为库内归属字段（zone_id、plant_id），verified=false；" +
			"④关联不到的进 unlinked，不造边；⑤雨水排口仅在有真实上游时入图，其余只计入 stats.rainOutfallNoEdge；厂间互联台账未建（X25），不画厂间边；" +
			"前池液位优先取在线监测点最近值，否则取泵站档案液位；管线缓存 10 分钟（" + dispCaliber + "）",
		Nodes: nodes, Edges: edges, Unlinked: unl,
		Interplant: dispNA{Available: false, Note: "厂间互联台账未建（X25），不画边"},
		Stats:      dispTopoStats{Nodes: len(nodes), Edges: len(edges), Verified: verified, Unlinked: len(unl), RainOutfallNoEdge: rainNoEdge},
	})
}

// ---------------- 3. balance：全链水量平衡（D04）+ COD/氨氮通量沿程剖面（D05）----------------

const (
	dispBalHours      = 24    // 平衡窗口（小时）
	dispPlantOutRatio = 0.985 // 出厂水量 / 进厂水量（污泥带水与损耗，演示口径）
	dispCSOConcRatio  = 0.3   // 溢流水浓度 / 进厂浓度（雨水稀释，演示口径）
)

type dispFlux struct {
	Conc float64 `json:"conc"` // mg/L
	Flux float64 `json:"flux"` // kg
	Est  bool    `json:"est"`
}

type dispProfRow struct {
	Stage  string   `json:"stage"`
	Label  string   `json:"label"`
	Volume float64  `json:"volume"` // 万m³
	COD    dispFlux `json:"cod"`
	NH3    dispFlux `json:"nh3"`
}

type dispSankeyNode struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Stage   string  `json:"stage"`
	PlantID uint    `json:"plantId,omitempty"`
	Value   float64 `json:"value"`
	Est     bool    `json:"est"`
	Caliber string  `json:"caliber,omitempty"`
}

type dispSankeyLink struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Value  float64 `json:"value"`
	Est    bool    `json:"est"`
}

type dispClosure struct {
	In       float64 `json:"in"`
	Out      float64 `json:"out"`
	Diff     float64 `json:"diff"`
	DiffRate float64 `json:"diffRate"`
	Caliber  string  `json:"caliber"`
	Note     string  `json:"note"`
}

type dispBalPlant struct {
	ID          uint          `json:"id"`
	Name        string        `json:"name"`
	Rain24h     float64       `json:"rain24h"`
	ZoneIn      float64       `json:"zoneIn"`
	Lift        float64       `json:"lift"`
	PlantIn     float64       `json:"plantIn"`
	CSO         float64       `json:"cso"`
	Storage     float64       `json:"storage"`
	Out         float64       `json:"out"`
	ClosureDiff float64       `json:"closureDiff"`
	ClosureRate float64       `json:"closureRate"`
	Profile     []dispProfRow `json:"profile"`
}

// dispBalanceSplit 纯函数：片区入流 zoneIn 按"进厂实测优先"拆成 泵站提升 / 重力直入 / 调蓄 / 溢流（均为万m³）。
// 进厂量取 min(入流, 实测进厂)；提升量不超过提升能力；超出进厂的部分先进调蓄（不超过可用容积），再溢流。
func dispBalanceSplit(zoneIn, plantIn, liftCap, storAvail float64) (lift, gravity, stor, cso float64) {
	toPlant := math.Max(0, math.Min(zoneIn, plantIn))
	lift = math.Min(math.Max(0, liftCap), toPlant)
	gravity = toPlant - lift
	rem := math.Max(0, zoneIn-toPlant)
	stor = math.Min(rem, math.Max(0, storAvail))
	cso = rem - stor
	return
}

// dispWeighted 以 q 为权重对同一时刻的浓度求加权平均；没有可匹配的点返回 false。
func dispWeighted(conc, q map[int64]float64) (float64, bool) {
	var s, w float64
	for ts, qv := range q {
		if c, ok := conc[ts]; ok && qv > 0 {
			s += c * qv
			w += qv
		}
	}
	if w == 0 {
		return 0, false
	}
	return s / w, true
}

// dispMkFlux 浓度 mg/L × 水量 万m³ → 通量 kg（1 mg/L × 1 万m³ = 10 kg）。
func dispMkFlux(conc, vol float64, est bool) dispFlux {
	return dispFlux{Conc: dispR2(conc), Flux: dispR2(conc * vol * 10), Est: est}
}

// drDispatchBalance GET /drainage/dispatch/balance
func (h *H) drDispatchBalance(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	now := time.Now()
	from := now.Add(-dispBalHours * time.Hour)

	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Find(&zones)
	area := map[uint]float64{}
	for _, z := range zones {
		area[z.PlantID] += z.AreaKm2
	}

	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	lvPts := h.dispLevelPoints(ids)
	liftCap := map[uint]float64{}   // 万m³/d
	storAvail := map[uint]float64{} // 万m³
	for _, s := range stations {
		switch {
		case s.Kind == "storage":
			lv, _, _, _, _ := dispStationLevel(s, lvPts)
			storAvail[s.PlantID] += s.Capacity * (1 - dispClamp(lv/dispLevelAlert, 0, 1)) / 1e4
		case (s.Kind == "sewage" || s.Kind == "integrated") && s.Status == "running":
			liftCap[s.PlantID] += s.Capacity * dispBalHours / 1e4
		}
	}

	codes := []string{"inflow", "cod_in", "nh3_in", "cod_out", "nh3_out"}
	var pts []model.MetricPoint
	h.DB.Where("plant_id IN ? AND code IN ? AND ts > ? AND ts <= ?", ids, codes, from, now).Find(&pts)
	ser := map[uint]map[string]map[int64]float64{}
	for _, p := range pts {
		if ser[p.PlantID] == nil {
			ser[p.PlantID] = map[string]map[int64]float64{}
		}
		if ser[p.PlantID][p.Code] == nil {
			ser[p.PlantID][p.Code] = map[int64]float64{}
		}
		ser[p.PlantID][p.Code][p.TS.Unix()] = p.Value
	}

	stages := []struct{ Key, Label string }{
		{"zone", "片区入流"}, {"lift", "泵站提升"}, {"plant_in", "进厂"}, {"plant_out", "出厂"}, {"river", "排河"},
	}
	var totVol, totCOD, totNH3 [5]float64
	var totEst [5]bool

	sNodes := []dispSankeyNode{}
	sLinks := []dispSankeyLink{}
	addNode := func(id, name, stage string, pid uint, v float64, est bool) {
		if dispR2(v) > 0 {
			sNodes = append(sNodes, dispSankeyNode{ID: id, Name: name, Stage: stage, PlantID: pid, Value: dispR2(v), Est: est})
		}
	}
	addLink := func(src, tgt string, v float64) {
		if dispR2(v) > 0 {
			sLinks = append(sLinks, dispSankeyLink{Source: src, Target: tgt, Value: dispR2(v), Est: true})
		}
	}

	out := []dispBalPlant{}
	var sumIn, sumOut, sumRiver float64
	for _, p := range plants {
		sr := ser[p.ID]
		qm := sr["inflow"]
		plantIn := 0.0
		vals := make([]float64, 0, len(qm))
		for _, v := range qm {
			plantIn += v
			vals = append(vals, v)
		}
		plantIn /= 1e4
		// 旱天基流：窗口内小时进水量 P25 × 24 h（有降雨时 P25 仍接近旱天水平）
		dry := 0.0
		if len(vals) > 0 {
			sort.Float64s(vals)
			dry = vals[len(vals)/4] * dispBalHours / 1e4
		}
		_, hr, _ := h.drRainHourly([]uint{p.ID}, dispBalHours)
		rain24 := 0.0
		for _, v := range hr {
			rain24 += v
		}
		// 降雨径流：mm × km² × 1000 m³ × 径流系数 → 万m³
		runoff := rain24 * area[p.ID] * 1000 * dispRunoffCoef / 1e4
		zoneIn := dry + runoff
		lift, gravity, stor, cso := dispBalanceSplit(zoneIn, plantIn, liftCap[p.ID], storAvail[p.ID])
		_ = gravity
		plantOut := plantIn * dispPlantOutRatio
		river := plantOut + cso

		codIn, okIn := dispWeighted(sr["cod_in"], qm)
		nhIn, _ := dispWeighted(sr["nh3_in"], qm)
		codOut, _ := dispWeighted(sr["cod_out"], qm)
		nhOut, _ := dispWeighted(sr["nh3_out"], qm)
		riverCOD, riverNH := 0.0, 0.0
		if river > 0 {
			riverCOD = (plantOut*codOut + cso*codIn*dispCSOConcRatio) / river
			riverNH = (plantOut*nhOut + cso*nhIn*dispCSOConcRatio) / river
		}

		vols := [5]float64{zoneIn, lift, plantIn, plantOut, river}
		codC := [5]float64{codIn, codIn, codIn, codOut, riverCOD}
		nhC := [5]float64{nhIn, nhIn, nhIn, nhOut, riverNH}
		ests := [5]bool{true, true, !okIn, true, true}
		prof := make([]dispProfRow, 0, 5)
		for i, st := range stages {
			row := dispProfRow{Stage: st.Key, Label: st.Label, Volume: dispR2(vols[i]),
				COD: dispMkFlux(codC[i], vols[i], ests[i]), NH3: dispMkFlux(nhC[i], vols[i], ests[i])}
			prof = append(prof, row)
			totVol[i] += vols[i]
			totCOD[i] += codC[i] * vols[i] * 10
			totNH3[i] += nhC[i] * vols[i] * 10
			totEst[i] = totEst[i] || ests[i]
		}

		outSum := plantIn + stor + cso
		diff := zoneIn - outSum
		rate := 0.0
		if zoneIn > 0 {
			rate = diff / zoneIn * 100
		}
		sumIn += zoneIn
		sumOut += outSum
		sumRiver += river
		out = append(out, dispBalPlant{ID: p.ID, Name: p.ShortName, Rain24h: dispR2(rain24), ZoneIn: dispR2(zoneIn), Lift: dispR2(lift),
			PlantIn: dispR2(plantIn), CSO: dispR2(cso), Storage: dispR2(stor), Out: dispR2(plantOut),
			ClosureDiff: dispR2(diff), ClosureRate: dispR2(rate), Profile: prof})

		// sankey：片区 → (提升 | 重力直入 | 调蓄 | 溢流)；提升/重力 → 进厂 → 出厂 → 排河；溢流 → 排河
		zid, lid, pid := dispNodeID("zone", p.ID), dispNodeID("lift", p.ID), dispNodeID("plant", p.ID)
		sid, cid, oid := dispNodeID("storage", p.ID), dispNodeID("cso", p.ID), dispNodeID("out", p.ID)
		addNode(zid, p.ShortName+"片区", "zone", p.ID, zoneIn, true)
		addNode(lid, p.ShortName+"提升泵站", "lift", p.ID, lift, true)
		addNode(pid, p.ShortName+"进厂", "plant", p.ID, plantIn, false)
		addNode(sid, p.ShortName+"调蓄", "storage", p.ID, stor, true)
		addNode(cid, p.ShortName+"溢流(CSO)", "cso", p.ID, cso, true)
		addNode(oid, p.ShortName+"出厂", "out", p.ID, plantOut, true)
		addLink(zid, lid, lift)
		addLink(lid, pid, lift)
		addLink(zid, pid, gravity)
		addLink(zid, sid, stor)
		addLink(zid, cid, cso)
		addLink(pid, oid, plantOut)
		addLink(oid, "river", plantOut)
		addLink(cid, "river", cso)
	}
	addNode("river", "排河", "river", 0, sumRiver, true)

	profile := make([]dispProfRow, 0, 5)
	for i, st := range stages {
		row := dispProfRow{Stage: st.Key, Label: st.Label, Volume: dispR2(totVol[i])}
		if totVol[i] > 0 {
			row.COD = dispFlux{Conc: dispR2(totCOD[i] / totVol[i] / 10), Flux: dispR2(totCOD[i]), Est: totEst[i]}
			row.NH3 = dispFlux{Conc: dispR2(totNH3[i] / totVol[i] / 10), Flux: dispR2(totNH3[i]), Est: totEst[i]}
		} else {
			row.COD, row.NH3 = dispFlux{Est: true}, dispFlux{Est: true}
		}
		profile = append(profile, row)
	}

	diff := sumIn - sumOut
	rate := 0.0
	if sumIn > 0 {
		rate = diff / sumIn * 100
	}
	closure := dispClosure{In: dispR2(sumIn), Out: dispR2(sumOut), Diff: dispR2(diff), DiffRate: dispR2(rate), Caliber: dispCaliber,
		Note: "入=估算片区入流；出=实测进厂+调蓄+溢流；进厂实测大于估算入流时闭合差为负，说明简化水量模型低估入流，不是漏水量"}

	inflow72 := h.dispInflow72(ids, plants, now)
	resp.OK(c, gin.H{
		"note": fmt.Sprintf("水量平衡口径（近 %d h，万m³）：片区入流=旱天基流（窗口内小时进厂水量 P25×24 h）+降雨径流（雨量站近 %d h 累计 mm×片区面积×径流系数 %.2f）；", dispBalHours, dispBalHours, dispRunoffCoef) +
			"进厂=inflow 指标实测累计；提升=min(运行中污水/一体化泵站能力×24 h, 进厂量)，其余为重力直入；进厂不足部分先进调蓄（按水位线性估算可用容积）再溢流；" +
			"出厂=进厂×" + fmt.Sprintf("%.3f", dispPlantOutRatio) + "，排河=出厂+溢流；COD/氨氮通量=浓度×水量，溢流浓度按进厂浓度×" + fmt.Sprintf("%.1f", dispCSOConcRatio) +
			"，浓度按进厂水量加权；标 est 的均为估算（" + dispCaliber + "）；管网沿程浓度衰减未建模，片区/提升段浓度取进厂值",
		"asOf":     now,
		"window":   gin.H{"hours": dispBalHours, "from": from, "to": now, "unit": "万m³"},
		"sankey":   gin.H{"nodes": sNodes, "links": sLinks},
		"closure":  closure,
		"plants":   out,
		"profile":  profile,
		"inflow72": inflow72,
	})
}
