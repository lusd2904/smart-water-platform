package handler

import (
	"container/heap"
	"math"
	"sort"
)

// t27 roads are centerline corridors in WGS84. Shared intersections form a
// routable graph; the lake polygons are deliberately kept out of the graph.
type t27RoadPoint struct{ Lng, Lat float64 }
type t27CityRoad struct {
	Name   string
	Points []t27RoadPoint
}

var t27Roads = []t27CityRoad{
	{"干将路", []t27RoadPoint{{120.52, 31.30}, {120.58, 31.30}, {120.64, 31.30}, {120.70, 31.30}}},
	{"现代大道", []t27RoadPoint{{120.59, 31.34}, {120.65, 31.34}, {120.71, 31.34}, {120.77, 31.34}}},
	{"金鸡湖大道", []t27RoadPoint{{120.58, 31.27}, {120.64, 31.27}, {120.70, 31.27}, {120.76, 31.27}}},
	{"独墅湖大道", []t27RoadPoint{{120.60, 31.22}, {120.66, 31.22}, {120.72, 31.22}, {120.78, 31.22}}},
	{"太湖大道", []t27RoadPoint{{120.42, 31.34}, {120.50, 31.34}, {120.58, 31.34}, {120.66, 31.34}}},
	{"苏福路", []t27RoadPoint{{120.45, 31.25}, {120.52, 31.25}, {120.59, 31.25}, {120.66, 31.25}}},
	{"吴江大道", []t27RoadPoint{{120.48, 31.12}, {120.56, 31.12}, {120.64, 31.12}, {120.72, 31.12}}},
	{"阳澄湖大道", []t27RoadPoint{{120.58, 31.40}, {120.65, 31.40}, {120.72, 31.40}, {120.80, 31.40}}},
	{"人民路", []t27RoadPoint{{120.62, 31.10}, {120.62, 31.18}, {120.62, 31.26}, {120.62, 31.34}, {120.62, 31.42}}},
	{"东环路", []t27RoadPoint{{120.70, 31.12}, {120.70, 31.20}, {120.70, 31.28}, {120.70, 31.36}, {120.70, 31.44}}},
	{"西环路", []t27RoadPoint{{120.54, 31.12}, {120.54, 31.20}, {120.54, 31.28}, {120.54, 31.36}, {120.54, 31.44}}},
	{"星港街", []t27RoadPoint{{120.67, 31.16}, {120.67, 31.24}, {120.67, 31.32}, {120.67, 31.40}}},
	{"星湖街", []t27RoadPoint{{120.74, 31.16}, {120.74, 31.24}, {120.74, 31.32}, {120.74, 31.40}}},
	{"莫邪路", []t27RoadPoint{{120.64, 31.18}, {120.64, 31.24}, {120.64, 31.30}, {120.64, 31.36}}},
	{"友新路", []t27RoadPoint{{120.50, 31.14}, {120.50, 31.22}, {120.50, 31.30}, {120.50, 31.38}}},
	{"苏州湾大道", []t27RoadPoint{{120.43, 31.10}, {120.43, 31.18}, {120.43, 31.26}, {120.43, 31.34}}},
}

// Named arterial crossings over the Grand Canal form the only allowed
// water-crossing corridors in this compact centerline graph.
var t27BridgeCrossings = []t27RoadPoint{{120.610, 31.34}, {120.610, 31.30}, {120.610, 31.27}, {120.610, 31.22}, {120.610, 31.25}, {120.610, 31.12}}

// t27LakeContains represents conservative water avoidance envelopes for the
// Taihu shore, Yangcheng, Jinji, Dushu, Shihu and Grand Canal corridors.
func t27LakeContains(lng, lat float64) bool {
	boxes := [][4]float64{{120.35, 31.07, 120.46, 31.49}, {120.73, 31.39, 120.83, 31.47}, {120.68, 31.28, 120.72, 31.33}, {120.69, 31.20, 120.73, 31.25}, {120.50, 31.17, 120.53, 31.21}, {120.608, 31.10, 120.612, 31.43}}
	for _, b := range boxes {
		if lng >= b[0] && lng <= b[2] && lat >= b[1] && lat <= b[3] {
			return true
		}
	}
	return false
}

func t27RoadDistance(a, b t27RoadPoint) float64 {
	x := (a.Lng - b.Lng) * math.Cos((a.Lat+b.Lat)*math.Pi/360)
	y := a.Lat - b.Lat
	return math.Hypot(x, y) * 111320
}

type t27QueueItem struct {
	node int
	cost float64
}
type t27Priority []t27QueueItem

func (p t27Priority) Len() int           { return len(p) }
func (p t27Priority) Less(i, j int) bool { return p[i].cost < p[j].cost }
func (p t27Priority) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
func (p *t27Priority) Push(x any)        { *p = append(*p, x.(t27QueueItem)) }
func (p *t27Priority) Pop() any          { o := *p; n := len(o); x := o[n-1]; *p = o[:n-1]; return x }

// t27RoadGraph builds a single routable municipal road graph by splitting roads
// at orthogonal intersections and keeping only land/bridge-compliant edges.
func t27RoadGraph() ([]t27RoadPoint, map[t27RoadPoint]int, [][][2]float64) {
	var segs [][2]t27RoadPoint
	for _, r := range t27Roads {
		for i := 0; i+1 < len(r.Points); i++ {
			segs = append(segs, [2]t27RoadPoint{r.Points[i], r.Points[i+1]})
		}
	}
	splits := make([][]t27RoadPoint, len(segs))
	for i, s := range segs {
		splits[i] = []t27RoadPoint{s[0], s[1]}
	}
	for i := 0; i < len(segs); i++ {
		a1, b1 := segs[i][0], segs[i][1]
		for j := i + 1; j < len(segs); j++ {
			a2, b2 := segs[j][0], segs[j][1]
			var p t27RoadPoint
			var hit bool
			if math.Abs(a1.Lat-b1.Lat) < 1e-9 && math.Abs(a2.Lng-b2.Lng) < 1e-9 {
				minX, maxX := math.Min(a1.Lng, b1.Lng), math.Max(a1.Lng, b1.Lng)
				minY, maxY := math.Min(a2.Lat, b2.Lat), math.Max(a2.Lat, b2.Lat)
				if a2.Lng >= minX-1e-9 && a2.Lng <= maxX+1e-9 && a1.Lat >= minY-1e-9 && a1.Lat <= maxY+1e-9 {
					p, hit = t27RoadPoint{Lng: a2.Lng, Lat: a1.Lat}, true
				}
			} else if math.Abs(a2.Lat-b2.Lat) < 1e-9 && math.Abs(a1.Lng-b1.Lng) < 1e-9 {
				minX, maxX := math.Min(a2.Lng, b2.Lng), math.Max(a2.Lng, b2.Lng)
				minY, maxY := math.Min(a1.Lat, b1.Lat), math.Max(a1.Lat, b1.Lat)
				if a1.Lng >= minX-1e-9 && a1.Lng <= maxX+1e-9 && a2.Lat >= minY-1e-9 && a2.Lat <= maxY+1e-9 {
					p, hit = t27RoadPoint{Lng: a1.Lng, Lat: a2.Lat}, true
				}
			}
			if hit && !t27LakeContains(p.Lng, p.Lat) {
				splits[i] = append(splits[i], p)
				splits[j] = append(splits[j], p)
			}
		}
	}
	nodes := []t27RoadPoint{}
	index := map[t27RoadPoint]int{}
	edges := [][][2]float64{}
	node := func(p t27RoadPoint) int {
		if i, ok := index[p]; ok {
			return i
		}
		i := len(nodes)
		index[p] = i
		nodes = append(nodes, p)
		edges = append(edges, nil)
		return i
	}
	for i, s := range segs {
		pts := splits[i]
		horiz := math.Abs(s[0].Lat-s[1].Lat) < 1e-9
		sort.Slice(pts, func(a, b int) bool {
			if horiz {
				return pts[a].Lng < pts[b].Lng
			}
			return pts[a].Lat < pts[b].Lat
		})
		uniq := make([]t27RoadPoint, 0, len(pts))
		for _, p := range pts {
			if len(uniq) == 0 || uniq[len(uniq)-1] != p {
				uniq = append(uniq, p)
			}
		}
		for k := 0; k+1 < len(uniq); k++ {
			a, b := uniq[k], uniq[k+1]
			if !t27RouteOnLand([]t27RoadPoint{a, b}) {
				continue
			}
			u, v := node(a), node(b)
			w := t27RoadDistance(a, b)
			edges[u] = append(edges[u], [2]float64{float64(v), w})
			edges[v] = append(edges[v], [2]float64{float64(u), w})
		}
	}
	return nodes, index, edges
}

// t27RoadRoute snaps both endpoints to the named road graph and computes its
// shortest walk. Edges touching mapped water are omitted; declared road
// centerlines form the permitted bridge/river crossing corridors.
func t27RoadRoute(from, to t27RoadPoint) []t27RoadPoint {
	nodes, index, edges := t27RoadGraph()
	s, e := t27NearestRoad(from), t27NearestRoad(to)
	si, sok := index[s]
	ei, eok := index[e]
	if !sok || !eok {
		return []t27RoadPoint{from, to}
	}
	dist := make([]float64, len(nodes))
	prev := make([]int, len(nodes))
	seen := make([]bool, len(nodes))
	for i := range dist {
		dist[i] = math.Inf(1)
		prev[i] = -1
	}
	dist[si] = 0
	q := &t27Priority{{si, 0}}
	heap.Init(q)
	for q.Len() > 0 {
		it := heap.Pop(q).(t27QueueItem)
		if seen[it.node] {
			continue
		}
		seen[it.node] = true
		if it.node == ei {
			break
		}
		for _, ed := range edges[it.node] {
			v := int(ed[0])
			nd := it.cost + ed[1]
			if nd < dist[v] {
				dist[v] = nd
				prev[v] = it.node
				heap.Push(q, t27QueueItem{v, nd})
			}
		}
	}
	if math.IsInf(dist[ei], 1) {
		return []t27RoadPoint{from, to}
	}
	rev := []t27RoadPoint{}
	for at := ei; at >= 0; at = prev[at] {
		rev = append(rev, nodes[at])
		if at == si {
			break
		}
	}
	out := []t27RoadPoint{from}
	push := func(p t27RoadPoint) {
		if len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	for i := len(rev) - 1; i >= 0; i-- {
		push(rev[i])
	}
	push(to)
	return out
}
