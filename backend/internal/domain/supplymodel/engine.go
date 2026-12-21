package supplymodel

import (
	"fmt"
	"math"
	"sort"
	"swplatform/internal/httputil"
	"time"
)

const DefaultRMSELimit = 1.0

type HydraulicResult struct {
	Pressures map[string]float64
	RMSE      float64
	DropM     float64
	Affected  int
}

func HazenWilliamsHeadLoss(lengthM, flowM3S, diameterMM, roughness float64) float64 {
	if lengthM <= 0 || diameterMM <= 0 || roughness <= 0 {
		return 0
	}
	q, d := math.Abs(flowM3S), diameterMM/1000
	if q == 0 || d == 0 {
		return 0
	}
	loss := 10.67 * lengthM * math.Pow(q, 1.852) / (math.Pow(roughness, 1.852) * math.Pow(d, 4.87))
	return httputil.Round3(httputil.Clamp(loss, 0, 1e6))
}

func CalculateHydraulic(m HydModel, nodes []HydNode, pipes []HydPipe, runType string) HydraulicResult {
	pressures := make(map[string]float64, len(nodes))
	known := make(map[string]bool, len(nodes))
	hasSource := false
	for _, n := range nodes {
		if n.IsSource {
			hasSource = true
			if n.ObservedHeadM != nil {
				pressures[n.NodeCode] = *n.ObservedHeadM
			} else {
				pressures[n.NodeCode] = 30
			}
			known[n.NodeCode] = true
		}
	}
	if !hasSource {
		for _, n := range nodes {
			if n.ObservedHeadM != nil {
				pressures[n.NodeCode] = *n.ObservedHeadM
				known[n.NodeCode] = true
				break
			}
		}
	}
	ordered := append([]HydPipe(nil), pipes...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	for pass := 0; pass < len(ordered)+1; pass++ {
		changed := false
		for _, p := range ordered {
			if p.Status == "closed" {
				continue
			}
			loss := HazenWilliamsHeadLoss(p.LengthM, p.FlowM3S, p.DiameterMM, p.Roughness)
			if runType == "burst" {
				loss = httputil.Round3(loss * 1.2)
			}
			if known[p.UpstreamNode] && !known[p.DownstreamNode] {
				pressures[p.DownstreamNode] = httputil.Round2(pressures[p.UpstreamNode] - loss)
				known[p.DownstreamNode] = true
				changed = true
			} else if known[p.DownstreamNode] && !known[p.UpstreamNode] {
				pressures[p.UpstreamNode] = httputil.Round2(pressures[p.DownstreamNode] + loss)
				known[p.UpstreamNode] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	var sq, count, maxDrop float64
	for _, n := range nodes {
		if known[n.NodeCode] && n.ObservedHeadM != nil {
			d := pressures[n.NodeCode] - *n.ObservedHeadM
			sq += d * d
			count++
		}
	}
	for _, p := range ordered {
		if p.Status != "closed" && known[p.UpstreamNode] && known[p.DownstreamNode] {
			d := pressures[p.UpstreamNode] - pressures[p.DownstreamNode]
			if d > maxDrop {
				maxDrop = d
			}
		}
	}
	rmse := 0.0
	if count > 0 {
		rmse = httputil.Round4(math.Sqrt(sq / count))
	}
	return HydraulicResult{Pressures: pressures, RMSE: rmse, DropM: httputil.Round2(maxDrop), Affected: len(pressures)}
}

func OnlineEligible(m HydModel) bool {
	limit := m.RMSELimit
	if limit <= 0 {
		limit = DefaultRMSELimit
	}
	return m.GISSnapshotVersion != "" && m.CalibrationStatus == "qualified" && m.CalibrationRMSE <= limit
}

func sampleGateReason(n DQNetwork, samples []DQSample, now time.Time) string {
	if !n.FlushCompleted {
		return "冲洗未完成，禁止发布可饮用状态和新增计费订阅"
	}
	if n.LastFlushAt == nil || now.Sub(*n.LastFlushAt) > time.Duration(maxInt(n.FlushCycleDays, 1))*24*time.Hour {
		return "冲洗周期已超期，禁止发布可饮用状态和新增计费订阅"
	}
	if len(samples) == 0 {
		return "尚无水质采样记录，禁止发布可饮用状态和新增计费订阅"
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].SampledAt.After(samples[j].SampledAt) })
	s := samples[0]
	if now.Sub(s.SampledAt) > time.Duration(maxInt(n.SampleCycleDays, 1))*24*time.Hour {
		return "水质采样已超期，禁止发布可饮用状态和新增计费订阅"
	}
	if !s.Pass || s.LabStatus != "qualified" {
		return "最近一次水质检验不合格，禁止发布可饮用状态和新增计费订阅"
	}
	return ""
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func gateError(n DQNetwork, s []DQSample) error {
	if r := sampleGateReason(n, s, time.Now()); r != "" {
		return fmt.Errorf("%s", r)
	}
	return nil
}
