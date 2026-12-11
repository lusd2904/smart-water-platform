package handler

// 厂站网调度底栏「72 h 进厂水量」。只读：前 48 h 用 inflow 小时实测，后 24 h 用近 7 天同一小时均值做持续性外推。
// 库内数据盖不住当前小时时，以最后有数据的小时为锚点。不补造、不写库。

import (
	"fmt"
	"time"

	"swplatform/internal/model"
)

const (
	dispInflowPast     = 48
	dispInflowAhead    = 24
	dispInflowDays     = 7
	dispInflowLookback = 8 * 24 * time.Hour
	dispInflowLayout   = "2006-01-02 15:04"
)

// dispInflowPt 一个小时。实测小时只填 actual，预测小时只填 forecast。
type dispInflowPt struct {
	TS       time.Time `json:"ts"`
	Actual   *float64  `json:"actual,omitempty"`
	Forecast *float64  `json:"forecast,omitempty"`
}

type dispInflowPlant struct {
	ID     uint           `json:"id"`
	Name   string         `json:"name"`
	Short  string         `json:"short"`
	Series []dispInflowPt `json:"series"`
}

type dispInflow72 struct {
	Plants  []dispInflowPlant `json:"plants"`
	Anchor  *time.Time        `json:"anchor,omitempty"`
	Note    string            `json:"note"`
	Caliber string            `json:"caliber"`
}

// dispInflowMeta 参与计算的厂。Short 对应档案短名。
type dispInflowMeta struct {
	ID    uint
	Name  string
	Short string
}

type dispInflowAcc struct {
	sum float64
	n   int
}

// dispInflowHour 落到 loc 的整点。小时边界按当地钟点，不按 UTC 截断。
func dispInflowHour(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
}

func dispF64(v float64) *float64 {
	p := v
	return &p
}

func dispInflowNote(anchor, now time.Time, fellBack bool) string {
	ts := anchor.In(now.Location()).Format(dispInflowLayout)
	algo := fmt.Sprintf("前 %d h 为各厂 inflow 指标实测小时水量（m³/h，同一小时多个点取平均）；后 %d h 为持续性外推，取近 %d 天同一小时的均值",
		dispInflowPast, dispInflowAhead, dispInflowDays)
	if fellBack {
		return fmt.Sprintf("数据截至 %s。%s。库内 inflow 未覆盖当前小时，以最后有数据的小时为锚点。%s", ts, algo, dispCaliber)
	}
	return fmt.Sprintf("数据截至 %s。%s。%s", ts, algo, dispCaliber)
}

// dispInflowSameHour 锚点及之前近 7 天、同一钟点的小时均值。含锚点所在小时，不含整 7 天前的那个点。
func dispInflowSameHour(buckets map[int64]dispInflowAcc, anchor time.Time, hour int) (float64, bool) {
	loc := anchor.Location()
	cutoff := anchor.Add(-time.Duration(dispInflowDays) * 24 * time.Hour)
	day0 := time.Date(anchor.Year(), anchor.Month(), anchor.Day(), hour, 0, 0, 0, loc)
	var sum float64
	var n int
	for d := 0; d <= dispInflowDays; d++ {
		ts := day0.AddDate(0, 0, -d)
		if ts.After(anchor) || !ts.After(cutoff) {
			continue
		}
		c, ok := buckets[ts.Unix()]
		if !ok || c.n == 0 {
			continue
		}
		sum += c.sum / float64(c.n)
		n++
	}
	if n == 0 {
		return 0, false
	}
	return dispR2(sum / float64(n)), true
}

// dispBuildInflow72 纯函数。allow 为当前视角的厂（mw.PlantIDs），不在其中的厂和点都丢掉。
// 没有任何不超过当前小时的 inflow 点时，不造序列。
func dispBuildInflow72(plants []dispInflowMeta, points []model.MetricPoint, allow []uint, now time.Time) dispInflow72 {
	allowSet := make(map[uint]struct{}, len(allow))
	for _, id := range allow {
		allowSet[id] = struct{}{}
	}
	loc := now.Location()
	cur := dispInflowHour(now, loc)
	byPlant := map[uint]map[int64]dispInflowAcc{}
	var last time.Time
	has := false
	for _, p := range points {
		if _, ok := allowSet[p.PlantID]; !ok {
			continue
		}
		if p.Code != "" && p.Code != "inflow" {
			continue
		}
		b := dispInflowHour(p.TS, loc)
		if b.After(cur) {
			continue
		}
		if !has || b.After(last) {
			last, has = b, true
		}
		m := byPlant[p.PlantID]
		if m == nil {
			m = map[int64]dispInflowAcc{}
			byPlant[p.PlantID] = m
		}
		c := m[b.Unix()]
		c.sum += p.Value
		c.n++
		m[b.Unix()] = c
	}

	out := dispInflow72{Plants: []dispInflowPlant{}, Caliber: dispCaliber}
	if !has {
		out.Note = "范围内没有 inflow 小时数据，无法给出 72 h 进厂水量。" + dispCaliber
		for _, p := range plants {
			if _, ok := allowSet[p.ID]; !ok {
				continue
			}
			out.Plants = append(out.Plants, dispInflowPlant{ID: p.ID, Name: p.Name, Short: p.Short, Series: []dispInflowPt{}})
		}
		return out
	}

	anchor := cur
	fellBack := false
	if last.Before(cur) {
		anchor = last
		fellBack = true
	}
	a := anchor
	out.Anchor = &a
	out.Note = dispInflowNote(anchor, now, fellBack)
	for _, p := range plants {
		if _, ok := allowSet[p.ID]; !ok {
			continue
		}
		buckets := byPlant[p.ID]
		series := make([]dispInflowPt, 0, dispInflowPast+dispInflowAhead)
		for i := dispInflowPast - 1; i >= 0; i-- {
			ts := anchor.Add(-time.Duration(i) * time.Hour)
			c, ok := buckets[ts.Unix()]
			if !ok || c.n == 0 {
				continue
			}
			series = append(series, dispInflowPt{TS: ts, Actual: dispF64(dispR2(c.sum / float64(c.n)))})
		}
		for i := 1; i <= dispInflowAhead; i++ {
			ts := anchor.Add(time.Duration(i) * time.Hour)
			v, ok := dispInflowSameHour(buckets, anchor, ts.Hour())
			if !ok {
				continue
			}
			series = append(series, dispInflowPt{TS: ts, Forecast: dispF64(v)})
		}
		out.Plants = append(out.Plants, dispInflowPlant{ID: p.ID, Name: p.Name, Short: p.Short, Series: series})
	}
	return out
}

// dispLoadInflow 先按 dispLatest 的方式定位最后一条不超过 now 的 inflow，再向前取 8 天。
// 优先 h.TS.Series（与指标查询同一条路径）；没有 TS 或序列为空时退回 metric_points。
func (h *H) dispLoadInflow(ids []uint, now time.Time) []model.MetricPoint {
	if h == nil || h.DB == nil || len(ids) == 0 {
		return nil
	}
	var last model.MetricPoint
	err := h.DB.Where("plant_id IN ? AND code = ? AND ts <= ?", ids, "inflow", now).Order("ts desc").First(&last).Error
	if err != nil {
		return nil
	}
	start := last.TS.Add(-dispInflowLookback)
	end := last.TS.Add(time.Hour) // Series 右开，多取 1 h 以含上最后一点
	if h.TS != nil {
		var all []model.MetricPoint
		ok := true
		for _, id := range ids {
			part, e := h.TS.Series(id, "inflow", start, end)
			if e != nil {
				ok = false
				break
			}
			all = append(all, part...)
		}
		if ok && len(all) > 0 {
			return all
		}
	}
	var pts []model.MetricPoint
	h.DB.Where("plant_id IN ? AND code = ? AND ts >= ? AND ts < ?", ids, "inflow", start, end).Order("ts").Find(&pts)
	return pts
}

// dispInflow72 组装 balance 的 inflow72。plants 通常已按 PlantIDs 过滤，这里再用 ids 收一道。
func (h *H) dispInflow72(ids []uint, plants []model.Plant, now time.Time) dispInflow72 {
	meta := make([]dispInflowMeta, 0, len(plants))
	for _, p := range plants {
		meta = append(meta, dispInflowMeta{ID: p.ID, Name: p.Name, Short: p.ShortName})
	}
	return dispBuildInflow72(meta, h.dispLoadInflow(ids, now), ids, now)
}
