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
//   "riverLevel": { "available": false, "note": "第 4 批 Y10 补齐" }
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
//   "unlinked": [{ "id","type","name","plantId", "reason": "no_coord|no_manhole|manhole_not_in_network|no_downstream_target" }],
//   "interplant": { "available": false, "note": "厂间互联台账未建（X25），不画边" },
//   "stats": { "nodes","edges","verified","unlinked" }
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
//               "cod": { "conc": mg/L, "flux": kg, "est": bool }, "nh3": { 同 cod } }]
// }

import (
	"fmt"
	"math"
	"sort"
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
	Note       string          `json:"note"`
	AsOf       time.Time       `json:"asOf"`
	Plants     []dispPlantLoad `json:"plants"`
	LevelTop   []dispLevelRow  `json:"levelTop"`
	Storage    dispStorage     `json:"storage"`
	Rain       dispRain        `json:"rain"`
	CSO        dispCSO         `json:"cso"`
	Modes      dispModes       `json:"modes"`
	RiverLevel dispNA          `json:"riverLevel"`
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
			"未来 6h 降雨、泵站运行模式、溢流风险点的推断规则见各自 note/rule；河道水位约束第 4 批 Y10 补齐",
		AsOf: now, Plants: plOut, LevelTop: levelRows, Storage: storage, Rain: rain, CSO: cso, Modes: modes,
		RiverLevel: dispNA{Available: false, Note: "第 4 批 Y10 补齐"},
	})
}
