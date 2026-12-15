package handler

import (
	"math"
	"sort"
	"time"

	"swplatform/internal/model"
)

// A rain gauge reports every 5 minutes; 30 minutes allows several missed samples
// while still marking an old observation before it can look current.
const drRainFreshness = 30 * time.Minute

type drRainSample = IotMonReading

type drRainQuality struct {
	ValidRate     float64    `json:"valid_rate"` // Percent of received readings with q=0.
	Stale         bool       `json:"stale"`
	Source        string     `json:"source"`
	LatestValidAt *time.Time `json:"latest_valid_at,omitempty"`
}

// drRainFilterSamples follows the IoT quality convention: q=0 is normal; all
// other q values (missing, over-range, flat, spike, maintenance, fault) are
// excluded. If no normal readings remain, it returns monitor-point seed values
// and marks them stale so consumers can identify the fallback.
func drRainFilterSamples(readings, seeds []drRainSample, iotPoints map[uint]bool, now time.Time) ([]drRainSample, drRainQuality) {
	quality := drRainQuality{Source: "stale", Stale: true}
	valid := make([]drRainSample, 0, len(readings))
	considered := 0
	allIot := true
	for _, sample := range readings {
		if sample.TS.After(now) {
			continue
		}
		considered++
		if sample.Q != iotQOK {
			continue
		}
		valid = append(valid, sample)
		allIot = allIot && iotPoints[sample.PointID]
	}
	if considered > 0 {
		quality.ValidRate = math.Round(float64(len(valid))*10000/float64(considered)) / 100
	}
	if len(valid) > 0 {
		sort.Slice(valid, func(i, j int) bool {
			if valid[i].TS.Equal(valid[j].TS) {
				return valid[i].PointID < valid[j].PointID
			}
			return valid[i].TS.Before(valid[j].TS)
		})
		latest := valid[len(valid)-1]
		quality.LatestValidAt = &latest.TS
		quality.Stale = now.Sub(latest.TS) > drRainFreshness
		quality.Source = "seed"
		// Mixed or unbound observations stay seed-sourced; q=0 alone is not
		// evidence that a reading came from a live IoT binding.
		if allIot {
			quality.Source = "iot"
		}
		if quality.Stale {
			quality.Source = "stale"
		}
		return valid, quality
	}
	if len(seeds) > 0 {
		quality.Source = "seed"
		return seeds, quality
	}
	return valid, quality
}

// drRainRead loads quality-tagged readings for rain points. Legacy schemas with
// no q column retain the old q=0 behavior, but are reported as seed-sourced.
func (h *H) drRainRead(ids []uint, since, now time.Time) ([]drRainSample, int, drRainQuality) {
	quality := drRainQuality{Source: "stale", Stale: true}
	if len(ids) == 0 || !h.DB.Migrator().HasTable(&model.MonitorPoint{}) {
		return nil, 0, quality
	}
	var points []model.MonitorPoint
	h.DB.Select("id, plant_id, last").Where("plant_id IN ? AND kind = ?", ids, "rain").Order("id").Find(&points)
	if len(points) == 0 {
		return nil, 0, quality
	}
	pids := make([]uint, 0, len(points))
	seeds := make([]drRainSample, 0, len(points))
	seedAt := now.Truncate(time.Hour)
	for _, point := range points {
		pids = append(pids, point.ID)
		seeds = append(seeds, drRainSample{PointID: point.ID, TS: seedAt, Value: point.Last, Q: iotQOK})
	}
	var readings []drRainSample
	iotPoints := map[uint]bool{}
	if h.DB.Migrator().HasTable(&model.MonitorReading{}) {
		selectSQL := "SELECT point_id, ts, value"
		hasQuality := h.DB.Migrator().HasColumn("monitor_readings", "q")
		if hasQuality {
			selectSQL += ", CASE WHEN q IS NULL THEN 1 ELSE q END AS q"
			if h.DB.Migrator().HasTable("iot_bind") {
				var bound []uint
				h.DB.Raw("SELECT DISTINCT target_id FROM iot_bind WHERE target = 'monitor' AND target_id IN ?", pids).Scan(&bound)
				for _, id := range bound {
					iotPoints[id] = true
				}
			}
		}
		selectSQL += " FROM monitor_readings WHERE point_id IN ? AND ts >= ? AND ts <= ? ORDER BY ts"
		h.DB.Raw(selectSQL, pids, since, now).Scan(&readings)
	}
	filtered, quality := drRainFilterSamples(readings, seeds, iotPoints, now)
	return filtered, len(points), quality
}

// drRainHourlyQuality shares q filtering and freshness across drainage rainfall
// consumers, while returning hourly station means for existing calculations.
func (h *H) drRainHourlyQuality(ids []uint, hours int) ([]int64, map[int64]float64, int, drRainQuality) {
	return h.drRainHourlyQualityAt(ids, hours, time.Now())
}

func (h *H) drRainHourlyQualityAt(ids []uint, hours int, now time.Time) ([]int64, map[int64]float64, int, drRainQuality) {
	if hours <= 0 {
		hours = 1
	}
	samples, stations, quality := h.drRainRead(ids, now.Add(-time.Duration(hours)*time.Hour), now)
	sum, count := map[int64]float64{}, map[int64]float64{}
	for _, sample := range samples {
		k := sample.TS.Truncate(time.Hour).Unix()
		sum[k] += sample.Value
		count[k]++
	}
	keys := make([]int64, 0, len(sum))
	for k := range sum {
		sum[k] = drRound2(sum[k] / count[k])
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys, sum, stations, quality
}
