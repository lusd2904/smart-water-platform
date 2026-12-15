package handler

// ext_drainage_iothook.go 排水只读钩子：实时值只认 MQTT 正常且新鲜的最新值。

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

type t29dr1Sample struct {
	PointID   uint
	PlantID   uint
	PointCode string
	Value     *float64
	Q         *int8
	SampleSec int
	DevTS     *time.Time `gorm:"column:dev_ts"`
	RecvTS    time.Time  `gorm:"column:recv_ts"`
	Source    string
	TS        time.Time
}

func t29dr1Valid(s t29dr1Sample) bool {
	return s.Source == "mqtt" && s.Q != nil && *s.Q == 0 && s.Value != nil && !math.IsNaN(*s.Value) && !math.IsInf(*s.Value, 0)
}

func t29dr1Meta(at time.Time) gin.H {
	if at.IsZero() {
		return gin.H{"source": "missing", "isDemo": false, "asOf": nil}
	}
	return gin.H{"source": "measured", "isDemo": false, "asOf": at}
}

// Cadence metadata is optional; absent metadata keeps the contract's 15 minute floor.
func (h *H) t29dr1Freshness(pids []uint) map[uint]time.Duration {
	out := map[uint]time.Duration{}
	if h.DB == nil || len(pids) == 0 || !h.DB.Migrator().HasTable("iot_bind") || !h.DB.Migrator().HasTable("iot_property") {
		return out
	}
	for i := 0; i < len(pids); i += 800 {
		var rows []struct {
			PointID   uint
			SampleSec int
		}
		err := h.DB.Raw(`SELECT b.target_id AS point_id, MAX(p.sample_sec) AS sample_sec
			FROM iot_bind b JOIN iot_property p ON p.product_key = b.product_key AND p.code = b.prop_code
			WHERE b.target = 'monitor' AND b.target_id IN ? GROUP BY b.target_id`, pids[i:min(i+800, len(pids))]).Scan(&rows).Error
		if err != nil {
			continue
		}
		for _, r := range rows {
			if r.SampleSec > 0 {
				out[r.PointID] = max(15*time.Minute, time.Duration(r.SampleSec)*3*time.Second)
			}
		}
	}
	return out
}

// Raw SQL reads the latest row, never an older good row hidden by a newer bad row.
// Missing/broken tables are ordinary missing telemetry, not API errors.
func (h *H) t29dr1Latest(points []model.MonitorPoint, now time.Time) map[uint]t29dr1Sample {
	out := map[uint]t29dr1Sample{}
	if h.DB == nil || len(points) == 0 || !h.DB.Migrator().HasTable("iot_point_latest") {
		return out
	}
	pids := make([]uint, 0, len(points))
	byID := map[uint]model.MonitorPoint{}
	for _, p := range points {
		pids = append(pids, p.ID)
		byID[p.ID] = p
	}
	ages := h.t29dr1Freshness(pids)
	for i := 0; i < len(pids); i += 800 {
		var rows []t29dr1Sample
		period := "0 AS sample_sec"
		if h.DB.Migrator().HasColumn("iot_point_latest", "sample_sec") {
			period = "l.sample_sec"
		}
		err := h.DB.Raw(`SELECT `+period+`, l.point_id, l.plant_id, l.point_code, l.value, l.q, l.dev_ts, l.recv_ts, l.source
			FROM iot_point_latest l JOIN monitor_points p ON p.id=l.point_id AND p.plant_id=l.plant_id AND p.code=l.point_code
			WHERE p.id IN ?`, pids[i:min(i+800, len(pids))]).Scan(&rows).Error
		if err != nil {
			return map[uint]t29dr1Sample{}
		}
		for _, r := range rows {
			p, ok := byID[r.PointID]
			age := max(15*time.Minute, ages[r.PointID])
			if ages[r.PointID] == 0 && r.SampleSec > 0 {
				age = max(age, time.Duration(r.SampleSec)*3*time.Second)
			}
			if !ok || p.PlantID != r.PlantID || !t29dr1Valid(r) || r.RecvTS.IsZero() || r.RecvTS.After(now) || now.Sub(r.RecvTS) > age || (r.DevTS != nil && r.DevTS.After(now)) {
				continue
			}
			r.TS = r.RecvTS
			out[r.PointID] = r
		}
	}
	return out
}

// Historical calculations require explicit per-row provenance and quality.
// A legacy table lacking either column cannot prove that a seed row is measured.
func (h *H) t29dr1History(points []model.MonitorPoint, since, until time.Time) []t29dr1Sample {
	if h.DB == nil || len(points) == 0 || !h.DB.Migrator().HasColumn("monitor_readings", "source") || !h.DB.Migrator().HasColumn("monitor_readings", "q") {
		return nil
	}
	pids := make([]uint, 0, len(points))
	for _, p := range points {
		pids = append(pids, p.ID)
	}
	out := []t29dr1Sample{}
	for i := 0; i < len(pids); i += 800 {
		var rows []t29dr1Sample
		err := h.DB.Raw(`SELECT point_id, value, q, source, ts FROM monitor_readings
			WHERE point_id IN ? AND ts >= ? AND ts <= ? ORDER BY point_id, ts, id`, pids[i:min(i+800, len(pids))], since, until).Scan(&rows).Error
		if err != nil {
			return nil
		}
		for j := 0; j < len(rows); {
			k := j + 1
			valid := t29dr1Valid(rows[j])
			for k < len(rows) && rows[k].PointID == rows[j].PointID && rows[k].TS.Equal(rows[j].TS) {
				valid = valid && t29dr1Valid(rows[k]) && rows[k].Value != nil && rows[j].Value != nil && *rows[k].Value == *rows[j].Value
				k++
			}
			if valid {
				out = append(out, rows[j])
			}
			j = k
		}
	}
	return out
}

// drWlIotFresh 易涝点物联网读数的新鲜度：最新一条超过该时长视为无实时数据，回退种子。
const drWlIotFresh = 30 * time.Minute

// drWlWetCm 视为“有积水”的水深下限（cm），与种子口径一致。
const drWlWetCm = 0.5

type drWlIot struct {
	Depth  float64
	Max7d  float64
	DurMin int
	At     time.Time
}

// drWaterlogIot 读易涝点绑定的物联网监测点（编码 IOTW{id}d，由 iot_bind target=monitor 写入 monitor_readings）。
// 返回 key 为 dr_waterlog_points.id。只统计近 7 日、质量码正常（若有 q 列）的读数；
// 当前水深取最新一条，持续时长=最新时刻减去最近一次无积水读数的时刻，7 日峰值取 MAX。
func (h *H) drWaterlogIot(wids []uint, now time.Time) map[uint]drWlIot {
	out := map[uint]drWlIot{}
	if len(wids) == 0 {
		return out
	}
	code2w := map[string]uint{}
	codes := []string{}
	for _, id := range wids {
		code := iotPtCode("W", id, "d")
		codes = append(codes, code)
		code2w[code] = id
	}
	var points []model.MonitorPoint
	h.DB.Where("code IN ? AND target_id IN ?", codes, wids).Find(&points)
	latest := h.t29dr1Latest(points, now)
	history := h.t29dr1History(points, now.Add(-7*24*time.Hour), now)
	for _, p := range points {
		cur, ok := latest[p.ID]
		if !ok {
			continue
		}
		v := drWlIot{Depth: *cur.Value, Max7d: *cur.Value, At: cur.TS}
		var lastDry time.Time
		for _, r := range history {
			if r.PointID != p.ID {
				continue
			}
			v.Max7d = math.Max(v.Max7d, *r.Value)
			if *r.Value <= drWlWetCm {
				lastDry = r.TS
			}
		}
		if v.Depth > drWlWetCm && !lastDry.IsZero() && cur.TS.After(lastDry) {
			v.DurMin = int(cur.TS.Sub(lastDry) / time.Minute)
		}
		out[code2w[p.Code]] = v
	}
	return out
}

// drIotOverlayLast 保留旧签名；接口使用独立的可空观测值表达缺测。
func (h *H) drIotOverlayLast(pts []model.MonitorPoint, now time.Time) int {
	latest := h.t29dr1Latest(pts, now)
	for i := range pts {
		pts[i].Last = 0
		if r, ok := latest[pts[i].ID]; ok {
			pts[i].Last = *r.Value
		}
	}
	return len(latest)
}

// drMonLatest 只读同厂、同编码、正常且新鲜的 MQTT 最新值。
func (h *H) drMonLatest(pids []uint, since time.Time) map[uint]float64 {
	out := map[uint]float64{}
	if h.DB == nil || len(pids) == 0 {
		return out
	}
	var points []model.MonitorPoint
	if h.DB.Where("id IN ?", pids).Find(&points).Error != nil {
		return out
	}
	for pid, r := range h.t29dr1Latest(points, time.Now()) {
		if !r.TS.Before(since) {
			out[pid] = *r.Value
		}
	}
	return out
}

// drPipeSensorProps 管网传感器种类对应的物联网监测点前缀与属性（属性码 → metrics 键），编码同 iot seed 的 iotPtCode。
var drPipeSensorProps = map[string]struct {
	Prefix string
	Props  [][2]string
}{
	"cover": {"C", [][2]string{{"disp", "dispMm"}, {"full", "overflow"}}},
	"gas":   {"G", [][2]string{{"h2s", "h2s"}, {"ch4", "ch4"}, {"co", "co"}, {"o2", "o2"}, {"tvoc", "tvoc"}}},
	"quality": {"Q", [][2]string{{"cod", "cod"}, {"nh3", "nh3"}, {"cond", "conductivity"}, {"ph", "ph"}, {"do", "do"},
		{"turb", "turbidity"}, {"orp", "orp"}, {"tss", "tss"}, {"tn", "tn"}, {"tp", "tp"}}},
}

func drSensorSrc(iot bool) string {
	if iot {
		return "measured"
	}
	return "missing"
}

// drPipeSensorIot 清除演示指标，只在同厂同井点位有有效最新值时填入对应因子。
func (h *H) drPipeSensorIot(rows []DrPipeSensor, now time.Time) map[uint]bool {
	out := map[uint]bool{}
	codes, plants := []string{}, []uint{}
	for _, r := range rows {
		plants = append(plants, r.PlantID)
		for _, prop := range drPipeSensorProps[r.Kind].Props {
			codes = append(codes, iotPtCode(drPipeSensorProps[r.Kind].Prefix, r.ManholeID, prop[0]))
		}
	}
	var points []model.MonitorPoint
	if h.DB != nil && len(codes) > 0 {
		h.DB.Where("plant_id IN ? AND code IN ?", plants, codes).Find(&points)
	}
	latest := h.t29dr1Latest(points, now)
	byCode := map[string]t29dr1Sample{}
	for _, p := range points {
		if r, ok := latest[p.ID]; ok && p.Target == "manhole" {
			byCode[fmt.Sprintf("%d/%d/%s", p.PlantID, p.TargetID, p.Code)] = r
		}
	}
	for i := range rows {
		r := &rows[i]
		metrics, meta, values := gin.H{}, gin.H{}, map[string]float64{}
		var old map[string]any
		_ = json.Unmarshal([]byte(r.MetricsJSON), &old)
		for k := range old {
			metrics[k] = nil
		}
		r.Online, r.Alarm, r.AlarmReason, r.UpdatedAt = false, false, "", time.Time{}
		for _, prop := range drPipeSensorProps[r.Kind].Props {
			metrics[prop[1]], meta[prop[1]] = nil, t29dr1Meta(time.Time{})
			code := iotPtCode(drPipeSensorProps[r.Kind].Prefix, r.ManholeID, prop[0])
			sample, ok := byCode[fmt.Sprintf("%d/%d/%s", r.PlantID, r.ManholeID, code)]
			if !ok {
				continue
			}
			values[prop[0]] = *sample.Value
			metrics[prop[1]], meta[prop[1]] = drRound2(*sample.Value), t29dr1Meta(sample.TS)
			if prop[1] == "overflow" {
				metrics[prop[1]] = *sample.Value >= 0.5
			}
			if r.UpdatedAt.IsZero() || sample.TS.Before(r.UpdatedAt) {
				r.UpdatedAt = sample.TS
			}
			r.Online, out[r.ID] = true, true
		}
		r.AlarmReason = drPipeSensorAlarm(r.Kind, values)
		r.Alarm = r.AlarmReason != ""
		metrics["dataMeta"] = meta
		b, _ := json.Marshal(metrics)
		r.MetricsJSON = string(b)
	}
	return out
}

// drPipeSensorAlarm 按物联网实时值重算告警。阈值：井盖位移 50 mm、满溢标志；气体 H2S 10 ppm、CH4 25 %LEL、
// CO 35 ppm、O2 19.5–23.5%；水质 COD 500、氨氮 45、总氮 70、总磷 8、TSS 500 mg/L（同 iot seed 的点位上限）。
func drPipeSensorAlarm(kind string, v map[string]float64) string {
	var hit []string
	chk := func(code, label, unit string, lim float64) {
		if x, ok := v[code]; ok && x > lim {
			hit = append(hit, fmt.Sprintf("%s %.1f%s 超阈(%g)", label, x, unit, lim))
		}
	}
	switch kind {
	case "cover":
		chk("disp", "井盖位移", " mm", 50)
		if x, ok := v["full"]; ok && x >= 0.5 {
			hit = append(hit, "井口满溢告警")
		}
	case "gas":
		chk("h2s", "H2S", " ppm", 10)
		chk("ch4", "CH4", " %LEL", 25)
		chk("co", "CO", " ppm", 35)
		if x, ok := v["o2"]; ok && (x < 19.5 || x > 23.5) {
			hit = append(hit, fmt.Sprintf("O2 %.1f%% 超出 19.5–23.5%%", x))
		}
	case "quality":
		chk("cod", "COD", " mg/L", 500)
		chk("nh3", "氨氮", " mg/L", 45)
		chk("tn", "总氮", " mg/L", 70)
		chk("tp", "总磷", " mg/L", 8)
		chk("tss", "TSS", " mg/L", 500)
	}
	return strings.Join(hit, " / ")
}

type t29dr1Factor struct {
	Point   model.MonitorPoint
	Current t29dr1Sample
	History []t29dr1Sample
}

// 不以 quality 类型猜测 COD，属性绑定提供因子身份。
func t29dr1FactorCode(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "cod":
		return "cod"
	case "nh3", "nh3n", "nh3-n", "ammonia":
		return "nh3"
	case "cond", "conductivity":
		return "cond"
	case "flow":
		return "flow"
	}
	return ""
}

func (h *H) t29dr1HouseholdFactors(points []model.MonitorPoint, now time.Time) map[uint]map[string]t29dr1Factor {
	out := map[uint]map[string]t29dr1Factor{}
	if h.DB == nil || len(points) == 0 {
		return out
	}
	pids, codes := []uint{}, map[uint]string{}
	for _, p := range points {
		pids = append(pids, p.ID)
		codes[p.ID] = t29dr1FactorCode(p.Kind)
	}
	if h.DB.Migrator().HasTable("iot_bind") {
		var binds []struct {
			TargetID uint
			PropCode string
		}
		if h.DB.Raw("SELECT target_id, prop_code FROM iot_bind WHERE target = 'monitor' AND target_id IN ? ORDER BY id", pids).Scan(&binds).Error == nil {
			ambiguous := map[uint]bool{}
			for _, b := range binds {
				if code := t29dr1FactorCode(b.PropCode); code != "" {
					if old := codes[b.TargetID]; old != "" && old != code {
						ambiguous[b.TargetID] = true
					}
					codes[b.TargetID] = code
				}
			}
			for id := range ambiguous {
				codes[id] = ""
			}
		}
	}
	latest := h.t29dr1Latest(points, now)
	history := map[uint][]t29dr1Sample{}
	for _, r := range h.t29dr1History(points, now.Add(-7*24*time.Hour), now) {
		history[r.PointID] = append(history[r.PointID], r)
	}
	for _, p := range points {
		key, sample := codes[p.ID], latest[p.ID]
		if p.Target != "household" || key == "" || sample.Value == nil || *sample.Value < 0 {
			continue
		}
		if out[p.TargetID] == nil {
			out[p.TargetID] = map[string]t29dr1Factor{}
		}
		old, exists := out[p.TargetID][key]
		if exists && (old.Current.TS.After(sample.TS) || (old.Current.TS.Equal(sample.TS) && old.Point.ID < p.ID)) {
			continue
		}
		out[p.TargetID][key] = t29dr1Factor{p, sample, history[p.ID]}
	}
	return out
}

// 同一小时只计一次，避免采样频率影响基线；当前小时不进入历史基线。
func t29dr1FactorHours(f t29dr1Factor) map[int64]float64 {
	sums, counts := map[int64]float64{}, map[int64]int{}
	for _, r := range f.History {
		if t29dr1Valid(r) && *r.Value >= 0 {
			k := r.TS.Truncate(time.Hour).Unix()
			sums[k] += *r.Value
			counts[k]++
		}
	}
	for k := range sums {
		sums[k] /= float64(counts[k])
	}
	return sums
}

func t29dr1Baseline(f t29dr1Factor) (float64, bool) {
	var total float64
	var n int
	for k, v := range t29dr1FactorHours(f) {
		if time.Unix(k, 0).Before(f.Current.TS.Truncate(time.Hour)) {
			total += v
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return total / float64(n), true
}

func t29dr1HouseholdEval(hh model.Household, factors map[string]t29dr1Factor) gin.H {
	item := t29dr1Meta(time.Time{})
	for _, key := range []string{"cod", "codLimit", "nh3", "nh3Limit", "conductivity", "condBase", "condSpikePct", "flow", "flowBase", "flowAnomalyPct", "codNightRatio", "nightFlowRatio", "codOverHours", "nh3OverHours", "score"} {
		item[key] = nil
	}
	item["householdId"], item["code"], item["name"], item["industry"] = hh.ID, hh.Code, hh.Name, hh.Industry
	item["plantId"], item["level"], item["permit"], item["lng"], item["lat"] = hh.PlantID, hh.Level, hh.Permit, hh.Lng, hh.Lat
	meta, states := gin.H{}, gin.H{}
	rules, labels, evidence, over := []string{}, []string{}, []string{}, []string{}
	var asOf time.Time
	for _, key := range []string{"cod", "nh3", "cond", "flow"} {
		field := map[string]string{"cod": "cod", "nh3": "nh3", "cond": "conductivity", "flow": "flow"}[key]
		meta[field] = t29dr1Meta(time.Time{})
		if f, ok := factors[key]; ok {
			item[field], meta[field] = drRound2(*f.Current.Value), t29dr1Meta(f.Current.TS)
			if asOf.IsZero() || f.Current.TS.Before(asOf) {
				asOf = f.Current.TS
			}
			if key == "cod" || key == "nh3" {
				if f.Point.Limit > 0 {
					item[key+"Limit"] = f.Point.Limit
					if *f.Current.Value > f.Point.Limit {
						over = append(over, strings.ToUpper(key))
					}
				}
			}
		}
	}
	state := func(key string, ready, hit bool, at time.Time, detail string) {
		v := t29dr1Meta(time.Time{})
		v["status"], v["hit"] = "未监测", nil
		if ready {
			v = t29dr1Meta(at)
			v["status"], v["hit"] = "已监测", hit
		}
		states[key] = v
		if hit {
			rules = append(rules, key)
			labels = append(labels, drRuleLabelMap[key])
			evidence = append(evidence, detail)
		}
	}
	qualityReady, qualityHit := false, false
	var qualityAt time.Time
	for _, key := range []string{"cod", "nh3"} {
		if f, ok := factors[key]; ok && f.Point.Limit > 0 {
			qualityReady = true
			if qualityAt.IsZero() || f.Current.TS.Before(qualityAt) {
				qualityAt = f.Current.TS
			}
			qualityHit = qualityHit || *f.Current.Value > f.Point.Limit*1.25
		}
	}
	// 夜/日比值只用同一测点实际收到的小时均值。
	if f, ok := factors["cod"]; ok {
		var night, day float64
		var nn, nd int
		for k, v := range t29dr1FactorHours(f) {
			if time.Unix(k, 0).In(f.Current.TS.Location()).Hour() < 6 {
				night += v
				nn++
			} else {
				day += v
				nd++
			}
		}
		if nn > 0 && nd > 0 && day > 0 {
			ratio := (night / float64(nn)) / (day / float64(nd))
			item["codNightRatio"] = drRound2(ratio)
			qualityReady = true
			qualityHit = qualityHit || ratio >= 1.35
			qualityAt = f.Current.TS
		}
	}
	state("quality_spike", qualityReady, qualityHit, qualityAt, "COD/氨氮有效实测超限或 COD 实测夜日比异常")
	for _, rule := range []struct {
		Key, Factor, Base, Change string
		Threshold                 float64
	}{{"cond_spike", "cond", "condBase", "condSpikePct", 50}, {"flow_anomaly", "flow", "flowBase", "flowAnomalyPct", 45}} {
		f, ok := factors[rule.Factor]
		baseline, ready := t29dr1Baseline(f)
		ready = ok && ready && baseline > 0
		hit := false
		if ready {
			change := (*f.Current.Value - baseline) / baseline * 100
			if rule.Factor == "flow" {
				change = math.Abs(change)
			}
			item[rule.Base], item[rule.Change] = drRound2(baseline), drRound2(change)
			hit = change >= rule.Threshold
		}
		if rule.Factor == "flow" && ok {
			days := map[string]map[int]float64{}
			for k, v := range t29dr1FactorHours(f) {
				at := time.Unix(k, 0).In(f.Current.TS.Location())
				day := at.Format("2006-01-02")
				if days[day] == nil {
					days[day] = map[int]float64{}
				}
				days[day][at.Hour()] = v
			}
			var night, total float64
			for _, hours := range days {
				if len(hours) != 24 {
					continue
				}
				for hour, v := range hours {
					total += v
					if hour < 6 {
						night += v
					}
				}
			}
			if total > 0 {
				ratio := night / total * 100
				item["nightFlowRatio"] = drRound2(ratio)
				ready = true
				hit = hit || ratio >= 35
			}
		}
		state(rule.Key, ready, hit, f.Current.TS, drRuleLabelMap[rule.Key]+"（同点实测历史；夜间占比要求完整24小时）")
	}
	if !asOf.IsZero() {
		item["source"], item["asOf"] = "measured", asOf
	}
	if qualityReady || states["cond_spike"].(gin.H)["source"] == "measured" || states["flow_anomaly"].(gin.H)["source"] == "measured" {
		item["score"] = float64(0)
		if len(rules) > 0 {
			item["score"] = drRound2(math.Min(99, drIndW[hh.Industry]+float64(len(rules))*26))
		}
	}
	item["factors"], item["ruleStates"], item["rules"], item["ruleLabels"], item["evidence"], item["overFactors"] = meta, states, rules, labels, strings.Join(evidence, "；"), strings.Join(over, "、")
	return item
}

// drHouseholdIot 保留旧签名，清除演示字段；生产接口用可空因子对象表达缺测。
func (h *H) drHouseholdIot(tels []DrHouseholdTelemetry, now time.Time) map[uint]bool {
	out, hids, plants := map[uint]bool{}, []uint{}, []uint{}
	for _, t := range tels {
		hids = append(hids, t.HouseholdID)
		plants = append(plants, t.PlantID)
	}
	var points []model.MonitorPoint
	if h.DB != nil && len(hids) > 0 {
		h.DB.Where("plant_id IN ? AND target = 'household' AND target_id IN ?", plants, hids).Find(&points)
	}
	factors := h.t29dr1HouseholdFactors(points, now)
	for i, old := range tels {
		t := DrHouseholdTelemetry{ID: old.ID, PlantID: old.PlantID, HouseholdID: old.HouseholdID, ZoneID: old.ZoneID}
		item := t29dr1HouseholdEval(model.Household{}, factors[old.HouseholdID])
		for key, f := range factors[old.HouseholdID] {
			switch key {
			case "cod":
				t.COD = *f.Current.Value
				t.CODLimit = f.Point.Limit
			case "nh3":
				t.NH3 = *f.Current.Value
				t.NH3Limit = f.Point.Limit
			case "cond":
				t.Conductivity = *f.Current.Value
			case "flow":
				t.Flow = *f.Current.Value
			}
			if f.Current.TS.After(t.SampledAt) {
				t.SampledAt = f.Current.TS
			}
			out[t.HouseholdID] = true
		}
		t.RulesHit = strings.Join(item["rules"].([]string), ",")
		t.Evidence = item["evidence"].(string)
		tels[i] = t
	}
	return out
}

// drPumpRtuCodes 泵站 RTU 读取的 device_readings 编码（pump_rtu devBind：current→current、freq→freq）。
var drPumpRtuCodes = []string{"current", "freq"}

type drDevVal struct {
	DeviceID uint
	Code     string
	Value    float64
}

type drDevKey struct {
	ID   uint
	Code string
}

// drDevLatest 保留旧签名。先选实际最新行，再判断来源和质量，避免回溯旧正常值。
func (h *H) drDevLatest(devIDs []uint, codes []string, since time.Time, qFilter bool) []drDevVal {
	out := []drDevVal{}
	if h.DB == nil || len(devIDs) == 0 || len(codes) == 0 || !h.DB.Migrator().HasColumn("device_readings", "q") || !h.DB.Migrator().HasColumn("device_readings", "source") {
		return out
	}
	now := time.Now()
	cutoff := now.Add(-15 * time.Minute)
	if since.After(cutoff) {
		cutoff = since
	}
	for i := 0; i < len(devIDs); i += 800 {
		var rows []struct {
			DeviceID uint
			Code     string
			Value    *float64
			Q        *int8
			Source   string
			TS       time.Time
		}
		err := h.DB.Raw("SELECT r.device_id,r.code,r.value,r.q,r.source,r.ts FROM device_readings r JOIN (SELECT device_id,code,MAX(ts) AS mt FROM device_readings WHERE device_id IN ? AND code IN ? GROUP BY device_id,code) m ON r.device_id=m.device_id AND r.code=m.code AND r.ts=m.mt", devIDs[i:min(i+800, len(devIDs))], codes).Scan(&rows).Error
		if err != nil {
			return nil
		}
		grouped := map[drDevKey][]int{}
		for j, r := range rows {
			grouped[drDevKey{r.DeviceID, r.Code}] = append(grouped[drDevKey{r.DeviceID, r.Code}], j)
		}
		for _, indices := range grouped {
			r := rows[indices[0]]
			valid := !r.TS.Before(cutoff) && !r.TS.After(now)
			for _, j := range indices {
				v := rows[j]
				valid = valid && t29dr1Valid(t29dr1Sample{Value: v.Value, Q: v.Q, Source: v.Source}) && r.Value != nil && v.Value != nil && *r.Value == *v.Value
			}
			if valid {
				out = append(out, drDevVal{r.DeviceID, r.Code, *r.Value})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DeviceID != out[j].DeviceID {
			return out[i].DeviceID < out[j].DeviceID
		}
		return out[i].Code < out[j].Code
	})
	return out
}

func (h *H) drPumpRtuLatest(devIDs []uint, now time.Time) (map[uint]map[string]float64, map[uint]bool) {
	vals, iot := map[uint]map[string]float64{}, map[uint]bool{}
	for _, r := range h.drDevLatest(devIDs, drPumpRtuCodes, now.Add(-15*time.Minute), true) {
		if vals[r.DeviceID] == nil {
			vals[r.DeviceID] = map[string]float64{}
		}
		vals[r.DeviceID][r.Code] = r.Value
		iot[r.DeviceID] = true
	}
	return vals, iot
}
