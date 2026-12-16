package handler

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

const t29n01CacheTTL = 10 * time.Minute

type t29n01Line struct {
	ID          string       `json:"id"`
	PlantID     uint         `json:"plantId"`
	Kind        string       `json:"kind"`
	Level       string       `json:"level"`
	Diameter    int          `json:"diameter"`
	Length      float64      `json:"length"`
	Slope       float64      `json:"slope"`
	Material    string       `json:"material"`
	ZoneID      uint         `json:"zoneId"`
	UpID        string       `json:"upId"`
	DownID      string       `json:"downId"`
	Coordinates [][2]float64 `json:"coordinates"`
	FlowTo      string       `json:"flowTo"`
}
type t29n01Network struct {
	Lines    []t29n01Line        `json:"lines"`
	Manholes []gin.H             `json:"manholes"`
	Pumps    []model.PumpStation `json:"pumps"`
	Outfalls []model.Outfall     `json:"outfalls"`
	Plants   []gin.H             `json:"plants"`
	Quality  gin.H               `json:"quality"`
}
type t29n01CacheEntry struct {
	at    time.Time
	value t29n01Network
}

var t29n01CacheMu sync.RWMutex
var t29n01Cache = map[uint]t29n01CacheEntry{}

func init()                                    { AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29n01Register(a) }) }
func (h *H) t29n01Register(a *gin.RouterGroup) { a.GET("/netgeo/v2/lines", h.t29n01Lines) }

func t29n01CoordID(p t27RoadPoint) string { return fmt.Sprintf("N%.5f_%.5f", p.Lng, p.Lat) }
func t29n01Diameter(kind string, fraction float64) (string, int) {
	if fraction < .2 {
		return "service", 300
	}
	if fraction < .48 {
		return "branch", 400
	}
	if fraction < .76 {
		return "submain", 600
	}
	if kind == "YS" {
		return "trunk", 1000
	}
	return "trunk", 1200
}
func t29n01BuildPlant(h *H, pid uint) t29n01Network {
	out := t29n01Network{Lines: []t29n01Line{}, Manholes: []gin.H{}, Pumps: []model.PumpStation{}, Outfalls: []model.Outfall{}, Plants: []gin.H{}}
	var plant model.Plant
	if h.DB.First(&plant, pid).Error != nil {
		return out
	}
	var org model.Org
	h.DB.First(&org, plant.OrgID)
	root := t27NearestRoad(t27RoadPoint{org.Lng, org.Lat})
	if org.Lng == 0 || org.Lat == 0 {
		root = t27NearestRoad(t27RoadPoint{120.62, 31.30})
	}
	var pumps []model.PumpStation
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&pumps)
	var outs []model.Outfall
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&outs)
	out.Pumps, out.Outfalls = pumps, outs
	out.Plants = append(out.Plants, gin.H{"id": plant.ID, "name": plant.Name, "lng": org.Lng, "lat": org.Lat})
	var zones []model.DrainZone
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&zones)
	seenNodes := map[string]bool{}
	addRoute := func(kind string, source t27RoadPoint, sink t27RoadPoint, zone uint, flowTo string, routeID string) {
		route := t27RoadRoute(source, sink)
		if len(route) < 2 {
			return
		}
		// The route starts at the upstream collection area and ends at the asset.
		lengths := make([]float64, len(route))
		total := 0.0
		for i := 1; i < len(route); i++ {
			total += t27RoadDistance(route[i-1], route[i])
			lengths[i] = total
		}
		zoneID := zone
		for i := 0; i+1 < len(route); i++ {
			a, b := route[i], route[i+1]
			fraction := float64(i+1) / float64(len(route)-1)
			level, d := t29n01Diameter(kind, fraction)
			up, down := t29n01CoordID(a), t29n01CoordID(b)
			slope := 0.65
			if kind == "YS" {
				slope = 0.8
			}
			length := math.Max(lengths[i+1]-lengths[i], 1)
			out.Lines = append(out.Lines, t29n01Line{ID: fmt.Sprintf("T29-%d-%s-%s-%03d", pid, kind, routeID, i), PlantID: pid, Kind: kind, Level: level, Diameter: d, Length: length, Slope: slope, Material: "钢筋混凝土", ZoneID: zoneID, UpID: up, DownID: down, Coordinates: [][2]float64{{a.Lng, a.Lat}, {b.Lng, b.Lat}}, FlowTo: flowTo})
			for _, p := range []t27RoadPoint{a, b} {
				id := t29n01CoordID(p)
				nodeKey := kind + ":" + id
				if !seenNodes[nodeKey] {
					seenNodes[nodeKey] = true
					out.Manholes = append(out.Manholes, gin.H{"id": id, "code": fmt.Sprintf("MH-%d-%s", pid, strings.TrimPrefix(id, "N")), "kind": map[string]string{"WS": "污水井", "YS": "雨水井"}[kind], "plantId": pid, "lng": p.Lng, "lat": p.Lat, "depth": 2.5, "material": "钢筋混凝土"})
				}
			}
		}
	}
	for i, z := range zones {
		src := t27RoadPoint{z.Lng, z.Lat}
		if src.Lng == 0 || src.Lat == 0 {
			continue
		}
		addRoute("WS", src, root, z.ID, plant.Name, fmt.Sprintf("Z%d-WS", z.ID))
		if len(outs) > 0 {
			o := outs[i%len(outs)]
			addRoute("YS", src, t27RoadPoint{o.Lng, o.Lat}, z.ID, o.Code, fmt.Sprintf("Z%d-YS", z.ID))
		}
	}
	// Ensure both systems exist when no drainage zone rows are available. Use
	// actual plant/facility coordinates, snapped to the routable city skeleton.
	if len(zones) == 0 {
		var source t27RoadPoint
		if len(pumps) > 0 {
			source = t27RoadPoint{pumps[0].Lng, pumps[0].Lat}
		} else {
			source = t27RoadPoint{root.Lng - 0.025, root.Lat - 0.015}
		}
		addRoute("WS", source, root, 0, plant.Name, "PLANT")
		if len(outs) > 0 {
			o := outs[0]
			addRoute("YS", source, t27RoadPoint{o.Lng, o.Lat}, 0, o.Code, "OUTFALL")
		}
	}
	return out
}
func (h *H) t29n01Lines(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	allowed := map[uint]bool{}
	for _, id := range ids {
		allowed[id] = true
	}
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			resp.Fail(c, 400, "plantId 参数错误")
			return
		}
		if !allowed[uint(id)] {
			resp.Fail(c, 403, "无权访问该污水厂")
			return
		}
		ids = []uint{uint(id)}
	}
	ids = append([]uint(nil), ids...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	all := t29n01Network{Lines: []t29n01Line{}, Manholes: []gin.H{}, Pumps: []model.PumpStation{}, Outfalls: []model.Outfall{}, Plants: []gin.H{}}
	for _, id := range ids {
		t29n01CacheMu.RLock()
		cached, ok := t29n01Cache[id]
		t29n01CacheMu.RUnlock()
		if !ok || time.Since(cached.at) > t29n01CacheTTL {
			t29n01CacheMu.Lock()
			cached, ok = t29n01Cache[id]
			if !ok || time.Since(cached.at) > t29n01CacheTTL {
				cached = t29n01CacheEntry{time.Now(), t29n01BuildPlant(h, id)}
				t29n01Cache[id] = cached
			}
			t29n01CacheMu.Unlock()
		}
		v := cached.value
		all.Lines = append(all.Lines, v.Lines...)
		all.Manholes = append(all.Manholes, v.Manholes...)
		all.Pumps = append(all.Pumps, v.Pumps...)
		all.Outfalls = append(all.Outfalls, v.Outfalls...)
		all.Plants = append(all.Plants, v.Plants...)
	}
	adj := map[string][]int{}
	for i, l := range all.Lines {
		prefix := fmt.Sprintf("%d:%s:", l.PlantID, l.Kind)
		adj[prefix+l.UpID] = append(adj[prefix+l.UpID], i)
		adj[prefix+l.DownID] = append(adj[prefix+l.DownID], i)
	}
	visited := make([]bool, len(all.Lines))
	components, isolated := 0, 0
	for i := range all.Lines {
		if visited[i] {
			continue
		}
		components++
		queue, members := []int{i}, 0
		visited[i] = true
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			members++
			segment := all.Lines[current]
			prefix := fmt.Sprintf("%d:%s:", segment.PlantID, segment.Kind)
			for _, node := range []string{segment.UpID, segment.DownID} {
				for _, next := range adj[prefix+node] {
					if !visited[next] {
						visited[next] = true
						queue = append(queue, next)
					}
				}
			}
		}
		if members == 1 {
			isolated++
		}
	}
	counts := map[string]int{}
	length := 0.0
	for _, l := range all.Lines {
		counts[fmt.Sprintf("DN%d", l.Diameter)]++
		length += l.Length
	}
	isolatedRatio := 0.0
	if len(all.Lines) > 0 {
		isolatedRatio = float64(isolated) / float64(len(all.Lines))
	}
	all.Quality = gin.H{"connectedComponents": components, "segments": len(all.Lines), "totalLengthM": math.Round(length), "isolatedSegments": isolated, "isolatedRatio": isolatedRatio, "diameterDistribution": counts}
	resp.OK(c, gin.H{"lines": all.Lines, "manholes": all.Manholes, "pumps": all.Pumps, "outfalls": all.Outfalls, "plants": all.Plants, "quality": all.Quality, "source": "derived_topology", "isDemo": true})
}
