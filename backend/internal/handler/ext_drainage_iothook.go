package handler

// ext_drainage_iothook.go 排水板块 IOT-HOOK 接入：有物联网实时数据就优先用，没有就回退 ext 种子。

import (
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
