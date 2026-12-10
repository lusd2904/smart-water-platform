package handler

// ext_drainage_iothook.go 排水板块 IOT-HOOK 接入：有物联网实时数据就优先用，没有就回退 ext 种子。

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"swplatform/internal/model"
)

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
	if len(wids) == 0 || !h.DB.Migrator().HasTable("monitor_readings") {
		return out
	}
	code2w := make(map[string]uint, len(wids))
	codes := make([]string, 0, len(wids))
	for _, id := range wids {
		c := iotPtCode("W", id, "d")
		code2w[c] = id
		codes = append(codes, c)
	}
	var mps []model.MonitorPoint
	h.DB.Select("id, code").Where("code IN ?", codes).Find(&mps)
	if len(mps) == 0 {
		return out
	}
	mp2w := make(map[uint]uint, len(mps))
	mpIDs := make([]uint, 0, len(mps))
	for _, m := range mps {
		if w, ok := code2w[m.Code]; ok {
			mp2w[m.ID] = w
			mpIDs = append(mpIDs, m.ID)
		}
	}
	if len(mpIDs) == 0 {
		return out
	}
	since := now.Add(-7 * 24 * time.Hour)
	cond := "point_id IN ? AND ts >= ?"
	args := []any{mpIDs, since}
	if h.DB.Migrator().HasColumn("monitor_readings", "q") {
		cond += " AND q = ?"
		args = append(args, iotQOK)
	}
	type tsRow struct {
		PointID uint
		Value   float64
		TS      time.Time
	}
	// 取每点满足条件的最后一行；用 JOIN 回原表拿 ts 列，避免聚合表达式在不同驱动下的时间解析差异
	lastOf := func(extra string) map[uint]tsRow {
		c := cond + extra
		var rows []tsRow
		h.DB.Raw("SELECT r.point_id, r.value, r.ts FROM monitor_readings r JOIN (SELECT point_id, MAX(ts) AS mt FROM monitor_readings WHERE "+
			c+" GROUP BY point_id) m ON m.point_id = r.point_id AND m.mt = r.ts", args...).Scan(&rows)
		m := make(map[uint]tsRow, len(rows))
		for _, r := range rows {
			if o, ok := m[r.PointID]; !ok || r.Value > o.Value {
				m[r.PointID] = r
			}
		}
		return m
	}
	last := lastOf("")
	if len(last) == 0 {
		return out
	}
	dry := lastOf(" AND value <= 0.5")
	type mxRow struct {
		PointID uint
		Mx      float64
	}
	var mxs []mxRow
	h.DB.Raw("SELECT point_id, MAX(value) AS mx FROM monitor_readings WHERE "+cond+" GROUP BY point_id", args...).Scan(&mxs)
	mx := make(map[uint]float64, len(mxs))
	for _, r := range mxs {
		mx[r.PointID] = r.Mx
	}
	for pid, l := range last {
		if now.Sub(l.TS) > drWlIotFresh {
			continue
		}
		v := drWlIot{Depth: l.Value, Max7d: mx[pid], At: l.TS}
		if v.Max7d < v.Depth {
			v.Max7d = v.Depth
		}
		if l.Value > drWlWetCm {
			from := since
			if d, ok := dry[pid]; ok {
				from = d.TS
			}
			if l.TS.After(from) {
				v.DurMin = int(l.TS.Sub(from) / time.Minute)
			}
		}
		out[mp2w[pid]] = v
	}
	return out
}

// drIotOverlayLast 已被物联网绑定（iot_bind target=monitor）的监测点，若 drWlIotFresh 内有读数，
// 用最新读数覆盖 Last，返回覆盖的点数。物联网入库只写 monitor_readings，不回写 monitor_points.last；
// demo feed 又会跳过已绑定点，所以已绑定点的 Last 会停在开启物联网前的值，需要在读侧覆盖。
func (h *H) drIotOverlayLast(pts []model.MonitorPoint, now time.Time) int {
	if len(pts) == 0 || !h.DB.Migrator().HasTable("iot_bind") || !h.DB.Migrator().HasTable("monitor_readings") {
		return 0
	}
	ids := make([]uint, 0, len(pts))
	for _, p := range pts {
		ids = append(ids, p.ID)
	}
	var bound []uint
	for i := 0; i < len(ids); i += 900 {
		j := min(i+900, len(ids))
		var part []uint
		h.DB.Raw("SELECT DISTINCT target_id FROM iot_bind WHERE target = 'monitor' AND target_id IN ?", ids[i:j]).Scan(&part)
		bound = append(bound, part...)
	}
	if len(bound) == 0 {
		return 0
	}
	latest := h.drMonLatest(bound, now.Add(-drWlIotFresh))
	n := 0
	for i := range pts {
		if v, ok := latest[pts[i].ID]; ok {
			pts[i].Last = v
			n++
		}
	}
	return n
}

// drMonLatest 取各监测点 since 之后的最新一条读数（有 q 列时只取质量正常的读数）。
func (h *H) drMonLatest(pids []uint, since time.Time) map[uint]float64 {
	out := map[uint]float64{}
	qok := h.DB.Migrator().HasColumn("monitor_readings", "q")
	for i := 0; i < len(pids); i += 900 {
		j := min(i+900, len(pids))
		cond := "point_id IN ? AND ts >= ?"
		args := []any{pids[i:j], since}
		if qok {
			cond += " AND q = ?"
			args = append(args, iotQOK)
		}
		var rows []struct {
			PointID uint
			Value   float64
		}
		h.DB.Raw("SELECT r.point_id, r.value FROM monitor_readings r JOIN (SELECT point_id, MAX(ts) AS mt FROM monitor_readings WHERE "+
			cond+" GROUP BY point_id) m ON m.point_id = r.point_id AND m.mt = r.ts", args...).Scan(&rows)
		for _, r := range rows {
			out[r.PointID] = r.Value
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
		return "iot"
	}
	return "seed"
}

// drPipeSensorIot 井盖/气体/水质传感器：同一检查井的物联网监测点（IOTC/G/Q{井id}{属性}）在 drWlIotFresh 内有读数时，
// 原地改写 rows 的 MetricsJSON、Online、Alarm、AlarmReason，返回改读实时值的传感器 id。
// 水质节点的 24h series 仍为种子曲线；压力节点没有对应物联网点位，不改。
func (h *H) drPipeSensorIot(rows []DrPipeSensor, now time.Time) map[uint]bool {
	out := map[uint]bool{}
	if len(rows) == 0 || !h.DB.Migrator().HasTable("monitor_readings") {
		return out
	}
	type ref struct {
		row  int
		prop string
	}
	refs := map[string][]ref{}
	codes := []string{}
	for i, r := range rows {
		spec, ok := drPipeSensorProps[r.Kind]
		if !ok || r.ManholeID == 0 {
			continue
		}
		for _, p := range spec.Props {
			c := iotPtCode(spec.Prefix, r.ManholeID, p[0])
			if _, seen := refs[c]; !seen {
				codes = append(codes, c)
			}
			refs[c] = append(refs[c], ref{i, p[0]})
		}
	}
	if len(codes) == 0 {
		return out
	}
	pid2code := map[uint]string{}
	pids := []uint{}
	for i := 0; i < len(codes); i += 900 {
		j := min(i+900, len(codes))
		var mps []model.MonitorPoint
		h.DB.Select("id, code").Where("code IN ?", codes[i:j]).Find(&mps)
		for _, m := range mps {
			pid2code[m.ID] = m.Code
			pids = append(pids, m.ID)
		}
	}
	if len(pids) == 0 {
		return out
	}
	vals := map[int]map[string]float64{}
	for pid, v := range h.drMonLatest(pids, now.Add(-drWlIotFresh)) {
		for _, rf := range refs[pid2code[pid]] {
			if vals[rf.row] == nil {
				vals[rf.row] = map[string]float64{}
			}
			vals[rf.row][rf.prop] = v
		}
	}
	for ri, pv := range vals {
		r := &rows[ri]
		m := map[string]any{}
		_ = json.Unmarshal([]byte(r.MetricsJSON), &m)
		if m == nil {
			m = map[string]any{}
		}
		for _, p := range drPipeSensorProps[r.Kind].Props {
			v, ok := pv[p[0]]
			if !ok {
				continue
			}
			if p[1] == "overflow" {
				m[p[1]] = v >= 0.5
			} else {
				m[p[1]] = drRound2(v)
			}
		}
		b, err := json.Marshal(m)
		if err != nil {
			continue
		}
		r.MetricsJSON = string(b)
		r.AlarmReason = drPipeSensorAlarm(r.Kind, pv)
		r.Alarm = r.AlarmReason != ""
		r.Online = true
		r.UpdatedAt = now
		out[r.ID] = true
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

// drHouseholdIot 重点排水户排口 COD：排水户的水质监测点（target=household, kind=quality）若被物联网
// household_outlet 设备的 cod 属性绑定（iot_bind target=monitor prop_code=cod），且 drWlIotFresh 内有读数，
// 用最新读数覆盖 tels[].COD，返回改读实时值的 household_id。其余指标物联网侧未绑定，不改。
func (h *H) drHouseholdIot(tels []DrHouseholdTelemetry, now time.Time) map[uint]bool {
	out := map[uint]bool{}
	if len(tels) == 0 || !h.DB.Migrator().HasTable("iot_bind") || !h.DB.Migrator().HasTable("monitor_readings") {
		return out
	}
	hids := make([]uint, 0, len(tels))
	for _, t := range tels {
		hids = append(hids, t.HouseholdID)
	}
	pt2hh := map[uint]uint{}
	pids := []uint{}
	for i := 0; i < len(hids); i += 900 {
		j := min(i+900, len(hids))
		var mps []model.MonitorPoint
		h.DB.Select("id, target_id").Where("target = ? AND kind = ? AND target_id IN ?", "household", "quality", hids[i:j]).Order("id").Find(&mps)
		for _, m := range mps {
			pt2hh[m.ID] = m.TargetID
			pids = append(pids, m.ID)
		}
	}
	if len(pids) == 0 {
		return out
	}
	var bound []uint
	for i := 0; i < len(pids); i += 900 {
		j := min(i+900, len(pids))
		var part []uint
		h.DB.Raw("SELECT DISTINCT target_id FROM iot_bind WHERE target = 'monitor' AND prop_code = 'cod' AND target_id IN ?", pids[i:j]).Scan(&part)
		bound = append(bound, part...)
	}
	if len(bound) == 0 {
		return out
	}
	cod := map[uint]float64{}
	for pid, v := range h.drMonLatest(bound, now.Add(-drWlIotFresh)) {
		cod[pt2hh[pid]] = v
	}
	for i := range tels {
		if v, ok := cod[tels[i].HouseholdID]; ok {
			tels[i].COD = drRound2(v)
			out[tels[i].HouseholdID] = true
		}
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

// drDevLatest 按 (device_id, code) 取最新一条 device_readings。since 非零时只看其后的读数；
// qFilter 且表上有 q 列时只取质量正常的读数。每批 900 个设备。
func (h *H) drDevLatest(devIDs []uint, codes []string, since time.Time, qFilter bool) []drDevVal {
	var out []drDevVal
	qok := qFilter && h.DB.Migrator().HasColumn("device_readings", "q")
	for i := 0; i < len(devIDs); i += 900 {
		j := min(i+900, len(devIDs))
		cond := "device_id IN ? AND code IN ?"
		args := []any{devIDs[i:j], codes}
		if !since.IsZero() {
			cond += " AND ts >= ?"
			args = append(args, since)
		}
		if qok {
			cond += " AND q = ?"
			args = append(args, iotQOK)
		}
		var rows []drDevVal
		h.DB.Raw("SELECT r.device_id, r.code, r.value FROM device_readings r JOIN (SELECT device_id, code, MAX(ts) AS mt FROM device_readings WHERE "+
			cond+" GROUP BY device_id, code) m ON m.device_id = r.device_id AND m.code = r.code AND m.mt = r.ts", args...).Scan(&rows)
		out = append(out, rows...)
	}
	return out
}

// drPumpRtuLatest 泵组电流/频率：先按 (device_id, code) 取各泵最新 device_readings（替代原 ts desc + limit 写法，
// 避免高频上报的泵挤掉其他泵的读数）；被物联网绑定（iot_bind target=device）的泵 + 编码只认 drWlIotFresh 内
// 质量正常的读数，过期则清空交由调用方按状态/功率估算。返回值的第二项标记读到物联网实时值的泵。
func (h *H) drPumpRtuLatest(devIDs []uint, now time.Time) (map[uint]map[string]float64, map[uint]bool) {
	vals := map[uint]map[string]float64{}
	iot := map[uint]bool{}
	if len(devIDs) == 0 || !h.DB.Migrator().HasTable("device_readings") {
		return vals, iot
	}
	put := func(id uint, code string, v float64) {
		if vals[id] == nil {
			vals[id] = map[string]float64{}
		}
		vals[id][code] = v
	}
	for _, r := range h.drDevLatest(devIDs, drPumpRtuCodes, time.Time{}, false) {
		put(r.DeviceID, r.Code, r.Value)
	}
	if !h.DB.Migrator().HasTable("iot_bind") {
		return vals, iot
	}
	bound := map[drDevKey]bool{}
	var boundIDs []uint
	for i := 0; i < len(devIDs); i += 900 {
		j := min(i+900, len(devIDs))
		var part []struct {
			TargetID   uint
			TargetCode string
		}
		h.DB.Raw("SELECT DISTINCT target_id, target_code FROM iot_bind WHERE target = 'device' AND target_id IN ? AND target_code IN ?",
			devIDs[i:j], drPumpRtuCodes).Scan(&part)
		for _, b := range part {
			k := drDevKey{b.TargetID, b.TargetCode}
			if bound[k] {
				continue
			}
			bound[k] = true
			if m := vals[k.ID]; m != nil {
				delete(m, k.Code)
			}
			if len(boundIDs) == 0 || boundIDs[len(boundIDs)-1] != k.ID {
				boundIDs = append(boundIDs, k.ID)
			}
		}
	}
	if len(boundIDs) == 0 {
		return vals, iot
	}
	for _, r := range h.drDevLatest(boundIDs, drPumpRtuCodes, now.Add(-drWlIotFresh), true) {
		if !bound[drDevKey{r.DeviceID, r.Code}] {
			continue
		}
		put(r.DeviceID, r.Code, r.Value)
		iot[r.DeviceID] = true
	}
	return vals, iot
}
