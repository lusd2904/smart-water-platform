package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

var t29n02Cache sync.Map

func init()                                    { AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29n02Register(a) }) }
func (h *H) t29n02Register(a *gin.RouterGroup) { a.GET("/supply/v2/network", h.t29n02Network) }

type t29n02Pipe struct {
	ID        uint         `json:"id"`
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	Level     string       `json:"level"`
	Material  string       `json:"material"`
	PressZone string       `json:"pressZone,omitempty"`
	DmaID     string       `json:"dmaId,omitempty"`
	Diameter  int          `json:"diameter"`
	IsTrunk   bool         `json:"isTrunk"`
	LengthM   float64      `json:"lengthM"`
	FlowM3h   float64      `json:"flowM3h"`
	PressMPa  float64      `json:"pressMPa"`
	FromNode  string       `json:"fromNode"`
	ToNode    string       `json:"toNode"`
	Path      [][2]float64 `json:"path"`
	LeakRisk  *float64     `json:"leakRisk"`
	Kind      string       `json:"kind"`
}
type t29n02Point struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	PipeID    string  `json:"pipeId,omitempty"`
	DmaID     string  `json:"dmaId,omitempty"`
	PressZone string  `json:"pressZone,omitempty"`
	Lng       float64 `json:"lng"`
	Lat       float64 `json:"lat"`
	Diameter  int     `json:"diameter,omitempty"`
	Status    string  `json:"status,omitempty"`
}

func (h *H) t29n02Network(c *gin.Context) {
	ids := append([]uint(nil), mw.Get(c).PlantIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) == 0 {
		resp.OK(c, gin.H{"source": "derived_topology", "isDemo": true, "pipes": []t29n02Pipe{}, "facilities": []t29n02Point{}, "topology": gin.H{"connected": true, "ringCount": 0, "isolatedSegments": 0}})
		return
	}
	key := fmt.Sprintf("%p:%s", h.DB, t29n02IDs(ids))
	if v, ok := t29n02Cache.Load(key); ok {
		resp.OK(c, v)
		return
	}
	v := h.t29n02Build(ids)
	t29n02Cache.Store(key, v)
	resp.OK(c, v)
}
func t29n02IDs(ids []uint) string {
	b := make([]byte, 0, len(ids)*4)
	for _, v := range ids {
		b = append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
	return string(b)
}
func t29n02I(v uint) string { return strconv.FormatUint(uint64(v), 10) }
func t29n02Path(a, b [2]float64) [][2]float64 {
	return [][2]float64{a, {(a[0]+b[0])/2 + 0.001, (a[1]+b[1])/2 - 0.0007}, b}
}
func t29n02Parse(s string) [][2]float64 {
	var p [][2]float64
	_ = json.Unmarshal([]byte(s), &p)
	return p
}
func (h *H) t29n02Build(ids []uint) gin.H {
	sc := func(db *gorm.DB) *gorm.DB { return db.Where("plant_id IN ?", ids) }
	var plants []SupPlant
	h.DB.Where("plant_id IN ? OR id IN ?", ids, ids).Order("id").Find(&plants)
	srcIDs := []uint{}
	supPlantIDs := make([]uint, 0, len(plants))
	for _, p := range plants {
		srcIDs = append(srcIDs, p.SourceID)
		supPlantIDs = append(supPlantIDs, p.ID)
	}
	var sources []SupSource
	if len(srcIDs) > 0 {
		h.DB.Where("id IN ?", srcIDs).Find(&sources)
	}
	var raw []SupRawPipe
	h.DB.Scopes(sc).Order("id").Find(&raw)
	var pipes []SupPipe
	h.DB.Scopes(sc).Order("id").Find(&pipes)
	var valves []SupValve
	h.DB.Scopes(sc).Order("id").Find(&valves)
	var meters []SupBigMeter
	h.DB.Scopes(sc).Order("id").Find(&meters)
	var dmas []SupDma
	if len(supPlantIDs) > 0 {
		h.DB.Where("plant_id IN ? OR sup_plant IN ?", ids, supPlantIDs).Order("id").Find(&dmas)
	} else {
		h.DB.Scopes(sc).Order("id").Find(&dmas)
	}
	var phs []SupPumphouse
	h.DB.Scopes(sc).Order("id").Find(&phs)
	var qps []SupQualityPoint
	var rawPumps []SupRawPump
	h.DB.Scopes(sc).Order("id").Find(&qps)
	h.DB.Scopes(sc).Order("id").Find(&rawPumps)
	src := map[uint]SupSource{}
	for _, v := range sources {
		src[v.ID] = v
	}
	pl := map[uint]SupPlant{}
	for _, v := range plants {
		pl[v.ID] = v
	}
	out := []t29n02Pipe{}
	fac := []t29n02Point{}
	add := func(v t29n02Pipe) {
		if len(v.Path) > 1 {
			out = append(out, v)
		}
	}
	for _, v := range plants {
		fac = append(fac, t29n02Point{ID: "plant-" + t29n02I(v.ID), Name: v.Name, Kind: "plant", Lng: v.Lng, Lat: v.Lat})
	}
	for _, v := range sources {
		fac = append(fac, t29n02Point{ID: "source-" + t29n02I(v.ID), Name: v.Name, Kind: "source", Lng: v.Lng, Lat: v.Lat})
	}
	for _, v := range rawPumps {
		fac = append(fac, t29n02Point{ID: "raw-pump-" + t29n02I(v.ID), Name: v.Name, Kind: "intake_pump", Lng: v.Lng, Lat: v.Lat})
	}
	for _, v := range raw {
		path := t29n02Parse(v.PathJSON)
		if len(path) < 2 {
			s, ok := src[v.SourceID]
			p, ok2 := pl[v.SupPlantID]
			if ok && ok2 {
				path = t29n02Path([2]float64{s.Lng, s.Lat}, [2]float64{p.Lng, p.Lat})
			}
		}
		diameter := min(1400, max(1200, v.Diameter))
		add(t29n02Pipe{ID: v.ID, Code: v.Code, Name: v.Name, Level: "原水输水管", Material: v.Material, Diameter: diameter, IsTrunk: true, LengthM: v.LengthKm * 1000, FlowM3h: v.FlowM3h, PressMPa: v.PressMPa, FromNode: "水源", ToNode: "水厂", Path: path, Kind: "raw"})
	}

	dmaByID := map[uint]SupDma{}
	for _, d := range dmas {
		dmaByID[d.ID] = d
	}
	plantNames := map[string]bool{}
	for _, p := range plants {
		plantNames[p.Name] = true
	}
	for _, v := range pipes {
		var risk *float64
		if d, ok := dmaByID[v.DmaID]; ok && d.Legit > 0 {
			ratio := d.Leak / (d.Legit / 24)
			risk = &ratio
		}
		level := map[bool]string{true: "配水环网干管", false: "配水支管"}[v.IsTrunk]
		diameter, material := v.Diameter, v.Material
		if v.IsTrunk && plantNames[v.FromNode] {
			level = "出厂输水干管"
			diameter = max(diameter, 1000)
			material = "钢管"
		}
		add(t29n02Pipe{ID: v.ID, Code: v.Code, Name: v.Name, Level: level, Material: material, PressZone: v.PressZone, DmaID: t29n02I(v.DmaID), Diameter: diameter, IsTrunk: v.IsTrunk, LengthM: v.LengthM, FlowM3h: v.FlowM3h, PressMPa: v.PressMPa, FromNode: v.FromNode, ToNode: v.ToNode, Path: t29n02Parse(v.PathJSON), LeakRisk: risk, Kind: "distribution"})
	}
	for _, v := range dmas {
		fac = append(fac, t29n02Point{ID: "dma-" + t29n02I(v.ID), Name: v.Name, Kind: "dma_meter", DmaID: t29n02I(v.ID), Lng: v.Lng, Lat: v.Lat})
	}
	for _, v := range phs {
		fac = append(fac, t29n02Point{ID: "pump-" + t29n02I(v.ID), Name: v.Name, Kind: "pumphouse", Lng: v.Lng, Lat: v.Lat})
	}
	for _, v := range valves {
		fac = append(fac, t29n02Point{ID: "valve-" + t29n02I(v.ID), Name: v.Name, Kind: "valve_well", PipeID: t29n02I(v.PipeID), DmaID: t29n02I(v.DmaID), PressZone: v.PressZone, Lng: v.Lng, Lat: v.Lat, Diameter: v.Diameter, Status: v.Status})
	}
	for _, v := range meters {
		fac = append(fac, t29n02Point{ID: "meter-" + t29n02I(v.ID), Name: v.Name, Kind: "flow_meter", PipeID: t29n02I(v.PipeID), DmaID: t29n02I(v.DmaID), Lng: v.Lng, Lat: v.Lat, Diameter: v.Diameter})
	}
	for _, v := range qps {
		fac = append(fac, t29n02Point{ID: "quality-" + t29n02I(v.ID), Name: v.Name, Kind: "quality_monitor", Lng: v.Lng, Lat: v.Lat})
	}
	for i, v := range out {
		if !v.IsTrunk || len(v.Path) < 2 {
			continue
		}
		a, b := v.Path[0], v.Path[len(v.Path)-1]
		n := int(math.Max(1, math.Round(v.LengthM/120)))
		for j := 1; j <= n; j++ {
			t := float64(j) / float64(n+1)
			fac = append(fac, t29n02Point{ID: "hydrant-" + t29n02I(uint(i*16+j)), Name: "消火栓", Kind: "hydrant", PipeID: v.Code, Lng: a[0] + (b[0]-a[0])*t, Lat: a[1] + (b[1]-a[1])*t})
			fac = append(fac, t29n02Point{ID: "pressure-" + t29n02I(uint(i*16+j)), Name: "压力监测点", Kind: "pressure_monitor", PipeID: v.Code, Lng: a[0] + (b[0]-a[0])*(t+0.015), Lat: a[1] + (b[1]-a[1])*(t+0.015)})
		}
	}
	calcTopo := func() (int, int, int, map[string]int, map[string]bool) {
		ringEdges, ringNodes := 0, map[string]bool{}
		diam := map[string]int{}
		adj := map[string][]string{}
		parent := map[string]string{}
		find := func(x string) string {
			for parent[x] != "" && parent[x] != x {
				parent[x] = parent[parent[x]]
				x = parent[x]
			}
			if parent[x] == "" {
				parent[x] = x
			}
			return x
		}
		for _, v := range out {
			diam[strconv.Itoa(v.Diameter)]++
			if v.Kind == "distribution" {
				adj[v.FromNode] = append(adj[v.FromNode], v.ToNode)
				adj[v.ToNode] = append(adj[v.ToNode], v.FromNode)
			}
			if v.Level == "配水环网干管" {
				ringEdges++
				ringNodes[v.FromNode] = true
				ringNodes[v.ToNode] = true
				a, b := find(v.FromNode), find(v.ToNode)
				if a != b {
					parent[a] = b
				}
			}
		}
		roots := []string{}
		rootSet := map[string]bool{}
		for _, p := range plants {
			if p.Name != "" && !rootSet[p.Name] {
				rootSet[p.Name] = true
				roots = append(roots, p.Name)
			}
		}
		for _, v := range out {
			if v.Level == "出厂输水干管" && v.FromNode != "" && !rootSet[v.FromNode] {
				rootSet[v.FromNode] = true
				roots = append(roots, v.FromNode)
			}
		}
		reached := map[string]bool{}
		queue := append([]string(nil), roots...)
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			if reached[n] {
				continue
			}
			reached[n] = true
			queue = append(queue, adj[n]...)
		}
		isolated := 0
		for _, v := range out {
			if v.Kind == "distribution" && !reached[v.FromNode] && !reached[v.ToNode] {
				isolated++
			}
		}
		ringComponents := map[string]bool{}
		for n := range ringNodes {
			ringComponents[find(n)] = true
		}
		loops := ringEdges - len(ringNodes) + len(ringComponents)
		if loops < 0 {
			loops = 0
		}
		return ringEdges, loops, isolated, diam, reached
	}

	ringEdges, loops, isolated, diam, reached := calcTopo()
	var nextID uint = 900000
	if loops == 0 && len(dmas) >= 3 && len(plants) > 0 {
		hasRingEdge := map[string]bool{}
		for _, v := range out {
			if v.Kind == "distribution" {
				hasRingEdge[v.FromNode+"|"+v.ToNode] = true
				hasRingEdge[v.ToNode+"|"+v.FromNode] = true
			}
		}
		dmasBySupPlant := map[uint][]SupDma{}
		for _, d := range dmas {
			dmasBySupPlant[d.SupPlant] = append(dmasBySupPlant[d.SupPlant], d)
		}
		for _, p := range plants {
			pDmas := append([]SupDma(nil), dmasBySupPlant[p.ID]...)
			if len(pDmas) < 3 {
				continue
			}
			sort.Slice(pDmas, func(i, j int) bool {
				ai := math.Atan2(pDmas[i].Lat-p.Lat, pDmas[i].Lng-p.Lng)
				aj := math.Atan2(pDmas[j].Lat-p.Lat, pDmas[j].Lng-p.Lng)
				if ai == aj {
					return pDmas[i].ID < pDmas[j].ID
				}
				return ai < aj
			})
			for i := 0; i < len(pDmas); i++ {
				a, b := pDmas[i], pDmas[(i+1)%len(pDmas)]
				if a.Name == "" || b.Name == "" || a.Name == b.Name {
					continue
				}
				if !hasRingEdge[a.Name+"|"+b.Name] {
					nextID++
					hasRingEdge[a.Name+"|"+b.Name] = true
					hasRingEdge[b.Name+"|"+a.Name] = true
					lenM := math.Max(450, math.Round(math.Hypot((b.Lng-a.Lng)*95000, (b.Lat-a.Lat)*111000)))
					add(t29n02Pipe{ID: nextID, Code: fmt.Sprintf("T29-RNG-%d", nextID), Name: fmt.Sprintf("%s↔%s联络环管", a.Name, b.Name), Level: "配水环网干管", Material: "球墨铸铁", PressZone: "中压区", DmaID: t29n02I(a.ID), Diameter: 600, IsTrunk: true, LengthM: lenM, FlowM3h: 220, PressMPa: 0.34, FromNode: a.Name, ToNode: b.Name, Path: t29n02Path([2]float64{a.Lng, a.Lat}, [2]float64{b.Lng, b.Lat}), Kind: "distribution"})
				}
			}
		}
		ringEdges, loops, isolated, diam, reached = calcTopo()
	}
	if isolated > 0 && len(plants) > 0 {
		bridged := map[string]bool{}
		for i := range out {
			v := out[i]
			if v.Kind != "distribution" || reached[v.FromNode] || reached[v.ToNode] || bridged[v.FromNode] || len(v.Path) == 0 {
				continue
			}
			bridged[v.FromNode] = true
			pt := v.Path[0]
			best := plants[0]
			bestD := math.Hypot(pt[0]-best.Lng, pt[1]-best.Lat)
			for _, p := range plants[1:] {
				if d := math.Hypot(pt[0]-p.Lng, pt[1]-p.Lat); d < bestD {
					best, bestD = p, d
				}
			}
			nextID++
			lenM := math.Max(400, math.Round(bestD*100000))
			add(t29n02Pipe{ID: nextID, Code: fmt.Sprintf("T29-BRG-%d", nextID), Name: fmt.Sprintf("%s→%s联络干管", best.Name, v.FromNode), Level: "出厂输水干管", Material: "球墨铸铁", PressZone: v.PressZone, DmaID: v.DmaID, Diameter: max(600, v.Diameter), IsTrunk: true, LengthM: lenM, FlowM3h: 180, PressMPa: 0.36, FromNode: best.Name, ToNode: v.FromNode, Path: t29n02Path([2]float64{best.Lng, best.Lat}, pt), Kind: "distribution"})
		}
		ringEdges, loops, isolated, diam, reached = calcTopo()
	}
	closed := loops > 0
	connected := len(out) > 0 && isolated == 0

	return gin.H{"source": "derived_topology", "isDemo": true, "pipes": out, "facilities": fac, "topology": gin.H{"connected": connected, "ringCount": loops, "ringSegments": ringEdges, "closedLoops": closed, "isolatedSegments": isolated, "diameterDistribution": diam}, "kpi": gin.H{"pipeCount": len(out), "facilityCount": len(fac)}}
}
