package handler

// ext_drainage_joint.go 排水防汛与水利联排（T25 第 4 批 F3 / Y10）以及调度河道水位约束（X26）。
//
// GET /drainage/flood/joint
// 易涝点按所属河道名关联水利堤防测站，外江水位与未来 6h 预报用 hydLeveeAt 读时计算，不落库。
// 对不上堤防的点标「未关联外江测站」，不编水位。停排水位取 DrWaterlogExt.StopDrainLevelM。
// 顶托 = 外江水位 ≥ 停排水位；积水超阈 = 水深 > 15cm；降雨超阈 = 本厂近 1h ≥ 20mm 或近 6h ≥ 15mm。
// 三条件同时成立的点在 simultaneous；每个点给出顶托余量（停排水位 − 外江水位）和预计开始顶托的整点。
// drafts 只是联排建议草稿（预降外江、提前强排），没有写库接口。
// 易涝点、排口、雨量按 mw.Get(c).PlantIDs 过滤。外江测站按河道名关联，不按测站所属厂截断。
//
// 调度总览 riverLevel 由 drJointRiverLevel 填充：本厂排口与易涝点里余量最小的一条（最不利）。

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const (
	drJointCaliber       = "演示口径，非考核"
	drJointUnlinked      = "未关联外江测站"
	drJointDepthLimitCm  = 15.0 // 黄色中度积水下限，与易涝分级一致
	drJointRain1hMm      = 20.0 // 与防汛Ⅳ级预案 1h 雨强阈值一致
	drJointRain6hMm      = 15.0 // 近 6h 累计借用 GB/T 28592-2012 的 12h 大雨下限
	drJointStartAlready  = "already"
	drJointStartForecast = "forecast"
	drJointStartNone     = "none"
	drJointStartUnlinked = "unlinked"
	drJointStartNoStop   = "no_stop"

	drJointNote = "外江水位按易涝点与排口的河道名关联水利堤防测站，调用 hydLeveeAt 在当前整点及未来 6 小时读时计算，不落库、不写监测表。河道名先去掉空白并把全角字母数字折成半角；精确名没有堤防时，再按去掉或互换「河」「港」后缀认一次。仍然对不上的点标「未关联外江测站」，不编水位与余量。停排水位取易涝点扩展档案 stop_drain_level_m。顶托判定：外江水位≥停排水位。积水超阈：水深>15cm（黄色中度下限）。降雨超阈：本厂雨量站近 1h≥20mm（与防汛Ⅳ级预案雨强一致）或近 6h 累计≥15mm（借用 GB/T 28592-2012 的 12h 大雨下限，窗口改为 6h）。无雨量读数不算超阈、不编雨量。顶托余量=停排水位−外江水位，负值表示已经顶托、城市雨水排不出。预计开始顶托时刻取未来 6h 预报里首次达到停排水位的整点；当前已达则为当前整点。调度河道水位约束取本厂排口与易涝点中余量最小的一条（最不利）。联排建议只生成草稿，不写库。演示口径，非考核。数据范围按当前登录 PlantIDs 过滤易涝点、排口与雨量站；外江测站按河道名关联，不按测站所属厂截断。"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/drainage/flood/joint", h.drFloodJoint)
	})
}

// dispRiverLevel 调度总览的河道水位约束（X26）。定义在本文件，供 drDispatchOverview 引用。
type dispRiverLevel struct {
	Available bool     `json:"available"`
	Note      string   `json:"note"`
	Value     *float64 `json:"value,omitempty"`
	Limit     *float64 `json:"limit,omitempty"`
	Margin    *float64 `json:"margin,omitempty"`
	River     string   `json:"river,omitempty"`
	Caliber   string   `json:"caliber,omitempty"`
	Levee     string   `json:"levee,omitempty"`
	Station   string   `json:"station,omitempty"`
	Backed    bool     `json:"backed"`
}

type drJointForecastPt struct {
	TS      time.Time `json:"ts"`
	LevelM  float64   `json:"levelM"`
	Caliber string    `json:"caliber"`
}

type drJointPoint struct {
	ID              uint                `json:"id"`
	Code            string              `json:"code"`
	Name            string              `json:"name"`
	PlantID         uint                `json:"plantId"`
	Plant           string              `json:"plant"`
	Lng             float64             `json:"lng"`
	Lat             float64             `json:"lat"`
	River           string              `json:"river"`
	Linked          bool                `json:"linked"`
	LinkNote        string              `json:"linkNote"`
	LeveeID         uint                `json:"leveeId,omitempty"`
	LeveeName       string              `json:"leveeName,omitempty"`
	StationID       uint                `json:"stationId,omitempty"`
	StationName     string              `json:"stationName,omitempty"`
	OuterLevelM     *float64            `json:"outerLevelM,omitempty"`
	StopDrainLevelM float64             `json:"stopDrainLevelM"`
	MarginM         *float64            `json:"marginM,omitempty"`
	Backed          bool                `json:"backed"`
	StartAt         *time.Time          `json:"startAt,omitempty"`
	StartStatus     string              `json:"startStatus"`
	Forecast        []drJointForecastPt `json:"forecast,omitempty"`
	DepthCm         float64             `json:"depthCm"`
	DepthOver       bool                `json:"depthOver"`
	DepthLimitCm    float64             `json:"depthLimitCm"`
	Rain1hMm        *float64            `json:"rain1hMm,omitempty"`
	Rain6hMm        *float64            `json:"rain6hMm,omitempty"`
	RainOver        bool                `json:"rainOver"`
	RainAvailable   bool                `json:"rainAvailable"`
	Simultaneous    bool                `json:"simultaneous"`
	Caliber         string              `json:"caliber"`
}

type drJointDraft struct {
	ID      string `json:"id"`
	PointID uint   `json:"pointId"`
	PlantID uint   `json:"plantId"`
	Kind    string `json:"kind"` // joint|prelower|advance
	Title   string `json:"title"`
	Text    string `json:"text"`
	Caliber string `json:"caliber"`
}

type drJointThresholds struct {
	DepthCm  float64 `json:"depthCm"`
	Rain1hMm float64 `json:"rain1hMm"`
	Rain6hMm float64 `json:"rain6hMm"`
	Rule     string  `json:"rule"`
}

type drJointSummary struct {
	Points       int `json:"points"`
	Linked       int `json:"linked"`
	Unlinked     int `json:"unlinked"`
	Backed       int `json:"backed"`
	DepthOver    int `json:"depthOver"`
	RainOver     int `json:"rainOver"`
	Simultaneous int `json:"simultaneous"`
}

type drJointResp struct {
	Note         string            `json:"note"`
	Caliber      string            `json:"caliber"`
	AsOf         time.Time         `json:"asOf"`
	RainQuality  drRainQuality     `json:"rain_quality"`
	Thresholds   drJointThresholds `json:"thresholds"`
	Summary      drJointSummary    `json:"summary"`
	Simultaneous []drJointPoint    `json:"simultaneous"`
	Points       []drJointPoint    `json:"points"`
	Drafts       []drJointDraft    `json:"drafts"`
}

type drJointJudgeIn struct {
	Linked        bool
	Level         float64
	Stop          float64
	DepthCm       float64
	Rain1h        float64
	Rain6h        float64
	RainAvailable bool
	Now           time.Time
	Forecast      []drJointForecastPt
}

type drJointJudgeOut struct {
	Backed       bool
	Margin       float64
	MarginOK     bool
	DepthOver    bool
	RainOver     bool
	Simultaneous bool
	StartAt      time.Time
	StartOK      bool
	StartStatus  string
}

type drJointLv struct {
	Levee    HydLevee
	Station  HydStation
	Level    float64
	Forecast []drJointForecastPt
}

type drJointRain struct {
	Available bool
	Has1h     bool
	Rain1h    float64
	Rain6h    float64
}

type drJointCand struct {
	River   string
	Level   float64
	Stop    float64
	Levee   string
	Station string
}

func drJointPtr(v float64) *float64 { return &v }

func drJointHasCoord(lng, lat float64) bool { return lng != 0 || lat != 0 }

func drJointFmt(p *float64) string {
	if p == nil {
		return "--"
	}
	return fmt.Sprintf("%.2f", *p)
}

// drJointJudge 顶托、余量、预计开始时刻和三条件同时超阈。未关联或不给停排水位时不使用传入水位。
func drJointJudge(in drJointJudgeIn) drJointJudgeOut {
	out := drJointJudgeOut{StartStatus: drJointStartUnlinked}
	out.DepthOver = in.DepthCm > drJointDepthLimitCm
	out.RainOver = in.RainAvailable && (in.Rain1h >= drJointRain1hMm || in.Rain6h >= drJointRain6hMm)
	if !in.Linked {
		return out
	}
	if in.Stop <= 0 {
		out.StartStatus = drJointStartNoStop
		return out
	}
	level, stop := dispR2(in.Level), dispR2(in.Stop)
	out.Margin = dispR2(stop - level)
	out.MarginOK = true
	out.Backed = level >= stop
	if out.Backed {
		out.StartAt = in.Now
		out.StartOK = true
		out.StartStatus = drJointStartAlready
	} else if t, ok := drJointFirstHit(in.Forecast, stop); ok {
		out.StartAt = t
		out.StartOK = true
		out.StartStatus = drJointStartForecast
	} else {
		out.StartStatus = drJointStartNone
	}
	out.Simultaneous = out.Backed && out.DepthOver && out.RainOver
	return out
}

func drJointFirstHit(fc []drJointForecastPt, stop float64) (time.Time, bool) {
	var best time.Time
	found := false
	for _, f := range fc {
		if dispR2(f.LevelM) < stop {
			continue
		}
		if !found || f.TS.Before(best) {
			best = f.TS
			found = true
		}
	}
	return best, found
}

// drJointChoose 同一河道多段堤防时，有坐标取离点位最近的一段；否则取当前水位最高的一段。
func drJointChoose(lng, lat float64, group []drJointLv) (drJointLv, bool) {
	if len(group) == 0 {
		return drJointLv{}, false
	}
	if drJointHasCoord(lng, lat) {
		best := -1
		bestD := 0.0
		for i := range group {
			if !drJointHasCoord(group[i].Levee.Lng, group[i].Levee.Lat) {
				continue
			}
			d := drHaversineM(lng, lat, group[i].Levee.Lng, group[i].Levee.Lat)
			if best < 0 || d < bestD || (d == bestD && group[i].Levee.ID < group[best].Levee.ID) {
				best = i
				bestD = d
			}
		}
		if best >= 0 {
			return group[best], true
		}
	}
	best := 0
	for i := 1; i < len(group); i++ {
		if group[i].Level > group[best].Level || (group[i].Level == group[best].Level && group[i].Levee.ID < group[best].Levee.ID) {
			best = i
		}
	}
	return group[best], true
}

// drJointWorst 余量最小为最不利；余量相同则水位更高者优先。
func drJointWorst(cands []drJointCand) dispRiverLevel {
	best := -1
	for i, c := range cands {
		if c.Stop <= 0 || strings.TrimSpace(c.River) == "" {
			continue
		}
		if best < 0 || drJointMoreAdverse(c, cands[best]) {
			best = i
		}
	}
	if best < 0 {
		return dispRiverLevel{Available: false, Note: drJointUnlinked, Caliber: drJointCaliber}
	}
	c := cands[best]
	level, stop := dispR2(c.Level), dispR2(c.Stop)
	margin := dispR2(stop - level)
	return dispRiverLevel{
		Available: true,
		Note:      fmt.Sprintf("最不利受纳河道「%s」外江水位与停排水位（就近堤段；余量=停排水位−外江水位）", c.River),
		Value:     drJointPtr(level),
		Limit:     drJointPtr(stop),
		Margin:    drJointPtr(margin),
		River:     c.River,
		Caliber:   drJointCaliber,
		Levee:     c.Levee,
		Station:   c.Station,
		Backed:    level >= stop,
	}
}

func drJointMoreAdverse(a, b drJointCand) bool {
	ma, mb := dispR2(a.Stop-a.Level), dispR2(b.Stop-b.Level)
	if ma != mb {
		return ma < mb
	}
	if a.Level != b.Level {
		return a.Level > b.Level
	}
	return a.River < b.River
}

func drJointThresholdsNow() drJointThresholds {
	return drJointThresholds{
		DepthCm: drJointDepthLimitCm, Rain1hMm: drJointRain1hMm, Rain6hMm: drJointRain6hMm,
		Rule: "顶托：外江水位≥停排水位；积水：水深>15cm；降雨：近1h≥20mm 或近6h≥15mm。三条件同时成立才列入 simultaneous。",
	}
}

func drJointEmpty(now time.Time, note string) drJointResp {
	if note == "" {
		note = drJointNote
	}
	return drJointResp{
		Note: note, Caliber: drJointCaliber, AsOf: now, Thresholds: drJointThresholdsNow(),
		RainQuality:  drRainQuality{Source: "stale", Stale: true},
		Simultaneous: []drJointPoint{}, Points: []drJointPoint{}, Drafts: []drJointDraft{},
	}
}

// drJointRiverKey 去掉空白（含全角空格），并把全角 ASCII 折成半角。
func drJointRiverKey(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u3000':
			continue
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// drJointRiverCandidates 精确名优先，对不上再试去掉或互换「河」「港」后缀。
func drJointRiverCandidates(s string) []string {
	k := drJointRiverKey(s)
	if k == "" {
		return nil
	}
	raw := []string{k}
	stem, other := k, ""
	switch {
	case strings.HasSuffix(k, "河"):
		stem = strings.TrimSuffix(k, "河")
		other = "港"
	case strings.HasSuffix(k, "港"):
		stem = strings.TrimSuffix(k, "港")
		other = "河"
	default:
		raw = append(raw, k+"河", k+"港")
	}
	if stem != "" && stem != k {
		raw = append(raw, stem)
		if other != "" {
			raw = append(raw, stem+other)
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

func drJointRiverMatch(a, b string) bool {
	kb := drJointRiverKey(b)
	if kb == "" {
		return false
	}
	for _, k := range drJointRiverCandidates(a) {
		if k == kb {
			return true
		}
	}
	return false
}

func drJointLeveeGroup(groups map[string][]drJointLv, river string) []drJointLv {
	for _, k := range drJointRiverCandidates(river) {
		if g := groups[k]; len(g) > 0 {
			return g
		}
	}
	return nil
}

func drJointSeries(l HydLevee, st HydStation, hour time.Time) (float64, []drJointForecastPt) {
	fc := make([]drJointForecastPt, 0, 6)
	for i := 1; i <= 6; i++ {
		t := hour.Add(time.Duration(i) * time.Hour)
		fc = append(fc, drJointForecastPt{TS: t, LevelM: hydLeveeAt(l, st, t), Caliber: drJointCaliber})
	}
	return hydLeveeAt(l, st, hour), fc
}

func (h *H) drJointLeveeGroups(hour time.Time) map[string][]drJointLv {
	out := map[string][]drJointLv{}
	if h.DB == nil || !h.DB.Migrator().HasTable(&HydLevee{}) || !h.DB.Migrator().HasTable(&HydStation{}) {
		return out
	}
	var lvs []HydLevee
	h.DB.Order("id").Find(&lvs)
	if len(lvs) == 0 {
		return out
	}
	seen := map[uint]bool{}
	sids := make([]uint, 0, len(lvs))
	for _, l := range lvs {
		if l.StationID > 0 && !seen[l.StationID] {
			seen[l.StationID] = true
			sids = append(sids, l.StationID)
		}
	}
	stMap := map[uint]HydStation{}
	if len(sids) > 0 {
		var sts []HydStation
		h.DB.Where("id IN ?", sids).Find(&sts)
		for _, s := range sts {
			stMap[s.ID] = s
		}
	}
	for _, l := range lvs {
		river := drJointRiverKey(l.River)
		st, ok := stMap[l.StationID]
		if river == "" || l.StationID == 0 || !ok {
			continue
		}
		level, fc := drJointSeries(l, st, hour)
		out[river] = append(out[river], drJointLv{Levee: l, Station: st, Level: level, Forecast: fc})
	}
	return out
}

func (h *H) drJointRainByPlant(ids []uint, now time.Time) map[uint]drJointRain {
	out := map[uint]drJointRain{}
	if len(ids) == 0 || !h.DB.Migrator().HasTable(&model.MonitorPoint{}) || !h.DB.Migrator().HasTable(&model.MonitorReading{}) {
		return out
	}
	var pts []model.MonitorPoint
	h.DB.Select("id, plant_id").Where("plant_id IN ? AND kind = ?", ids, "rain").Find(&pts)
	if len(pts) == 0 {
		return out
	}
	plantOf := map[uint]uint{}
	for _, p := range pts {
		plantOf[p.ID] = p.PlantID
	}
	hourNow := now.Truncate(time.Hour)
	since := hourNow.Add(-5 * time.Hour)
	rs, _, _ := h.drRainRead(ids, since, now)
	type acc struct{ sum, n float64 }
	bucket := map[uint]map[int64]*acc{}
	for _, r := range rs {
		pid := plantOf[r.PointID]
		if pid == 0 {
			continue
		}
		k := r.TS.Truncate(time.Hour).Unix()
		if bucket[pid] == nil {
			bucket[pid] = map[int64]*acc{}
		}
		a := bucket[pid][k]
		if a == nil {
			a = &acc{}
			bucket[pid][k] = a
		}
		a.sum += r.Value
		a.n++
	}
	for pid, hours := range bucket {
		var rain6 float64
		nHours := 0
		for i := 0; i <= 5; i++ {
			k := hourNow.Add(-time.Duration(i) * time.Hour).Unix()
			a := hours[k]
			if a == nil || a.n == 0 {
				continue
			}
			rain6 += a.sum / a.n
			nHours++
		}
		if nHours == 0 {
			continue
		}
		row := drJointRain{Available: true, Rain6h: dispR2(rain6)}
		if a := hours[hourNow.Unix()]; a != nil && a.n > 0 {
			row.Has1h = true
			row.Rain1h = dispR2(a.sum / a.n)
		} else if a := hours[hourNow.Add(-time.Hour).Unix()]; a != nil && a.n > 0 {
			row.Has1h = true
			row.Rain1h = dispR2(a.sum / a.n)
		}
		out[pid] = row
	}
	return out
}

func drJointBuildPoint(s DrWaterlogSnap, group []drJointLv, rain drJointRain, hour time.Time) drJointPoint {
	river := strings.TrimSpace(s.River)
	p := drJointPoint{
		ID: s.ID, Code: s.Code, Name: s.Name, PlantID: s.PlantID, Plant: s.Plant,
		Lng: s.Lng, Lat: s.Lat, River: river,
		StopDrainLevelM: dispR2(s.StopDrainLevelM),
		DepthCm:         s.DepthCm,
		DepthLimitCm:    drJointDepthLimitCm,
		Caliber:         drJointCaliber,
		LinkNote:        drJointUnlinked,
		StartStatus:     drJointStartUnlinked,
	}
	if rain.Available {
		p.RainAvailable = true
		p.Rain6hMm = drJointPtr(rain.Rain6h)
		if rain.Has1h {
			p.Rain1hMm = drJointPtr(rain.Rain1h)
		}
	}
	lv, ok := drJointChoose(s.Lng, s.Lat, group)
	in := drJointJudgeIn{
		Linked: ok, Level: lv.Level, Stop: p.StopDrainLevelM, DepthCm: s.DepthCm,
		RainAvailable: rain.Available, Rain1h: rain.Rain1h, Rain6h: rain.Rain6h,
		Now: hour, Forecast: lv.Forecast,
	}
	j := drJointJudge(in)
	p.DepthOver = j.DepthOver
	p.RainOver = j.RainOver
	p.StartStatus = j.StartStatus
	if !ok {
		return p
	}
	p.Linked = true
	p.LeveeID = lv.Levee.ID
	p.LeveeName = lv.Levee.Name
	p.StationID = lv.Station.ID
	p.StationName = lv.Station.Name
	p.OuterLevelM = drJointPtr(dispR2(lv.Level))
	p.Forecast = lv.Forecast
	if p.StopDrainLevelM <= 0 {
		p.LinkNote = "已关联外江测站，但未登记停排水位"
		return p
	}
	p.LinkNote = "已关联外江测站"
	if j.MarginOK {
		p.MarginM = drJointPtr(j.Margin)
	}
	p.Backed = j.Backed
	p.Simultaneous = j.Simultaneous
	if j.StartOK {
		t := j.StartAt
		p.StartAt = &t
	}
	return p
}

func drJointSort(points []drJointPoint) {
	sort.SliceStable(points, func(i, j int) bool {
		if points[i].Simultaneous != points[j].Simultaneous {
			return points[i].Simultaneous
		}
		if (points[i].MarginM == nil) != (points[j].MarginM == nil) {
			return points[i].MarginM != nil
		}
		if points[i].MarginM != nil && points[j].MarginM != nil && *points[i].MarginM != *points[j].MarginM {
			return *points[i].MarginM < *points[j].MarginM
		}
		return points[i].ID < points[j].ID
	})
}

func drJointDrafts(points []drJointPoint) []drJointDraft {
	out := make([]drJointDraft, 0)
	for _, p := range points {
		switch {
		case p.Simultaneous:
			out = append(out, drJointDraft{
				ID: fmt.Sprintf("joint-%d", p.ID), PointID: p.ID, PlantID: p.PlantID, Kind: "joint",
				Title: "提请预降外江并提前强排", Caliber: drJointCaliber,
				Text: fmt.Sprintf("联排建议草稿：%s（%s）三条件同时超阈。%s外江水位 %s m ≥ 停排水位 %.2f m（余量 %s m），积水 %.1f cm > %.0f cm，近1h雨量 %s mm、近6h %s mm。提请水利侧预降该外江水位，并提前开启该易涝点强排。本草稿不写库。",
					p.Name, p.Plant, p.River, drJointFmt(p.OuterLevelM), p.StopDrainLevelM, drJointFmt(p.MarginM), p.DepthCm, drJointDepthLimitCm, drJointFmt(p.Rain1hMm), drJointFmt(p.Rain6hMm)),
			})
		case p.Backed:
			out = append(out, drJointDraft{
				ID: fmt.Sprintf("prelower-%d", p.ID), PointID: p.ID, PlantID: p.PlantID, Kind: "prelower",
				Title: "提请水利侧预降外江水位", Caliber: drJointCaliber,
				Text: fmt.Sprintf("联排建议草稿：%s（%s）外江已顶托，%s水位 %s m ≥ 停排水位 %.2f m（余量 %s m）。提请水利侧预降外江水位。积水或降雨未同时超阈，强排视现场再定。本草稿不写库。",
					p.Name, p.Plant, p.River, drJointFmt(p.OuterLevelM), p.StopDrainLevelM, drJointFmt(p.MarginM)),
			})
		case p.StartStatus == drJointStartForecast && p.StartAt != nil && (p.DepthOver || p.RainOver):
			out = append(out, drJointDraft{
				ID: fmt.Sprintf("advance-%d", p.ID), PointID: p.ID, PlantID: p.PlantID, Kind: "advance",
				Title: "预计顶托前提前强排", Caliber: drJointCaliber,
				Text: fmt.Sprintf("联排建议草稿：%s（%s）预计 %s 起%s顶托停排（当前余量 %s m）。提请水利侧提前预降外江水位，并提前开启该点强排。本草稿不写库。",
					p.Name, p.Plant, p.StartAt.Format("01-02 15:04"), p.River, drJointFmt(p.MarginM)),
			})
		}
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func drJointSummarize(points []drJointPoint) drJointSummary {
	var s drJointSummary
	s.Points = len(points)
	for _, p := range points {
		if p.Linked {
			s.Linked++
		} else {
			s.Unlinked++
		}
		if p.Backed {
			s.Backed++
		}
		if p.DepthOver {
			s.DepthOver++
		}
		if p.RainOver {
			s.RainOver++
		}
		if p.Simultaneous {
			s.Simultaneous++
		}
	}
	return s
}

func (h *H) drJointAssemble(ids []uint, now time.Time) drJointResp {
	if len(ids) == 0 {
		return drJointEmpty(now, drJointNote)
	}
	hour := now.Truncate(time.Hour)
	groups := h.drJointLeveeGroups(hour)
	snaps, _ := h.drWaterlogSnapshot(ids)
	rainBy := h.drJointRainByPlant(ids, now)
	_, _, _, rainQuality := h.drRainHourlyQualityAt(ids, 6, now)
	points := make([]drJointPoint, 0, len(snaps))
	for _, s := range snaps {
		points = append(points, drJointBuildPoint(s, drJointLeveeGroup(groups, s.River), rainBy[s.PlantID], hour))
	}
	drJointSort(points)
	sim := make([]drJointPoint, 0)
	for _, p := range points {
		if p.Simultaneous {
			sim = append(sim, p)
		}
	}
	return drJointResp{
		Note: drJointNote, Caliber: drJointCaliber, AsOf: now, RainQuality: rainQuality, Thresholds: drJointThresholdsNow(),
		Summary: drJointSummarize(points), Simultaneous: sim, Points: points, Drafts: drJointDrafts(points),
	}
}

// drFloodJoint GET /drainage/flood/joint
func (h *H) drFloodJoint(c *gin.Context) {
	now := time.Now()
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, drJointEmpty(now, drJointNote))
		return
	}
	resp.OK(c, h.drJointAssemble(ids, now))
}

// drJointRiverLevel 调度总览河道水位约束：本厂排口与易涝点中余量最小的受纳河道。
func (h *H) drJointRiverLevel(ids []uint, now time.Time) dispRiverLevel {
	if len(ids) == 0 {
		return dispRiverLevel{Available: false, Note: "当前视角无厂站", Caliber: drJointCaliber}
	}
	hour := now.Truncate(time.Hour)
	groups := h.drJointLeveeGroups(hour)
	snaps, _ := h.drWaterlogSnapshot(ids)
	stops := map[string]float64{}
	stopOK := map[string]bool{}
	cands := make([]drJointCand, 0)
	linked := 0
	for _, s := range snaps {
		river := strings.TrimSpace(s.River)
		if river == "" {
			continue
		}
		if s.StopDrainLevelM > 0 {
			st := dispR2(s.StopDrainLevelM)
			if !stopOK[river] || st < stops[river] {
				stops[river] = st
				stopOK[river] = true
			}
		}
		lv, ok := drJointChoose(s.Lng, s.Lat, drJointLeveeGroup(groups, river))
		if !ok || s.StopDrainLevelM <= 0 {
			if ok {
				linked++
			}
			continue
		}
		linked++
		cands = append(cands, drJointCand{
			River: river, Level: lv.Level, Stop: dispR2(s.StopDrainLevelM),
			Levee: lv.Levee.Name, Station: lv.Station.Name,
		})
	}
	var outs []model.Outfall
	if h.DB.Migrator().HasTable(&model.Outfall{}) {
		h.DB.Select("id, plant_id, river, lng, lat").Where("plant_id IN ?", ids).Find(&outs)
	}
	for _, o := range outs {
		river := strings.TrimSpace(o.River)
		if river == "" {
			continue
		}
		lv, ok := drJointChoose(o.Lng, o.Lat, drJointLeveeGroup(groups, river))
		if !ok {
			continue
		}
		linked++
		if !stopOK[river] {
			continue
		}
		cands = append(cands, drJointCand{
			River: river, Level: lv.Level, Stop: stops[river],
			Levee: lv.Levee.Name, Station: lv.Station.Name,
		})
	}
	if len(cands) == 0 {
		note := drJointUnlinked
		if linked > 0 {
			note = "已关联外江测站，但无停排水位，不编余量"
		}
		return dispRiverLevel{Available: false, Note: note, Caliber: drJointCaliber}
	}
	return drJointWorst(cands)
}
