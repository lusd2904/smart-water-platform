package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

const t27MigrationKey = "t27_real_municipal_pipes_v1"

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/t27/profile/drainage", h.t27DrainProfile)
		a.GET("/t27/profile/supply", h.t27SupplyProfile)
		t27Migrate(h)
	})
}

func t27Migrate(h *H) {
	if h.DB == nil || !h.DB.Migrator().HasTable(&SwMigration{}) || !h.DB.Migrator().HasTable(&model.PipeSegment{}) || !h.DB.Migrator().HasTable(&SupPipe{}) {
		return
	}
	var np, ns int64
	h.DB.Model(&model.Plant{}).Count(&np)
	h.DB.Model(&SupPlant{}).Count(&ns)
	if np == 0 || ns == 0 {
		return
	}
	_, err := h.migrateOnce(t27MigrationKey, func(tx *gorm.DB) error {
		// The migration uses the existing seeded assets as its ownership source.
		return t27BuildSupply(tx)
	})
	if err != nil {
		fmt.Printf("[t27] migration: %v\n", err)
	}
}

func t27BuildSupply(tx *gorm.DB) error {
	var assets []SupPlant
	if err := tx.Order("id").Find(&assets).Error; err != nil {
		return err
	}
	if len(assets) == 0 {
		return nil
	}
	var sources []SupSource
	tx.Order("id").Find(&sources)
	var dmas []SupDma
	tx.Order("id").Find(&dmas)
	var pumps []SupPumphouse
	tx.Order("id").Find(&pumps)
	if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&SupPipe{}).Error; err != nil {
		return err
	}
	if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&SupRawPipe{}).Error; err != nil {
		return err
	}
	var pipes []SupPipe
	var raw []SupRawPipe
	// Named arterial centerlines create closed ring corridors where their
	// intersections meet; every stored segment retains its road vertices.
	for ri, r := range t27Roads {
		for i := 0; i+1 < len(r.Points); i++ {
			a, b := r.Points[i], r.Points[i+1]
			if t27LakeContains(a.Lng, a.Lat) || t27LakeContains(b.Lng, b.Lat) {
				continue
			}
			path, _ := json.Marshal([][2]float64{{a.Lng, a.Lat}, {b.Lng, b.Lat}})
			l := t27RoadDistance(a, b)
			pipes = append(pipes, SupPipe{Code: fmt.Sprintf("T27-R%02d-%02d", ri, i), Name: r.Name, SupOrgRef: SupOrgRef{PlantID: assets[ri%len(assets)].PlantID, OrgPath: assets[ri%len(assets)].OrgPath}, SupPlantID: assets[ri%len(assets)].ID, PressZone: "中压区", Diameter: 800, IsTrunk: true, LengthM: l, BuiltYear: 2018, FromNode: fmt.Sprintf("%s-%d", r.Name, i), ToNode: fmt.Sprintf("%s-%d", r.Name, i+1), FlowM3h: 650, PressMPa: .35, VelocityMs: .36, PathJSON: string(path)})
		}
	}
	// Link each DMA and secondary pump to its owning water plant by a routed
	// arterial sequence; paths consist of road centerline vertices.
	for i, d := range dmas {
		pl := findSupPlant(assets, d.SupPlant)
		if pl.ID == 0 {
			continue
		}
		rp := t27RoadRoute(t27RoadPoint{d.Lng, d.Lat}, t27RoadPoint{pl.Lng, pl.Lat})
		path := make([][2]float64, len(rp))
		for j, p := range rp {
			path[j] = [2]float64{p.Lng, p.Lat}
		}
		add := func(name string, dma uint, org string) {
			bb, _ := json.Marshal(path)
			l := 0.0
			for j := 1; j < len(path); j++ {
				l += t27RoadDistance(t27RoadPoint{path[j-1][0], path[j-1][1]}, t27RoadPoint{path[j][0], path[j][1]})
			}
			pipes = append(pipes, SupPipe{Code: fmt.Sprintf("T27-B%04d", i+1), Name: name, SupOrgRef: SupOrgRef{PlantID: pl.PlantID, OrgPath: org}, SupPlantID: pl.ID, DmaID: dma, PressZone: "中压区", Diameter: 300, LengthM: l, BuiltYear: 2018, FromNode: name, ToNode: pl.Name, FlowM3h: 90, PressMPa: .28, VelocityMs: .35, PathJSON: string(bb)})
		}
		add(d.Name, d.ID, d.OrgPath)
	}
	for i, p := range pumps {
		pl := assets[i%len(assets)]
		rp := t27RoadRoute(t27RoadPoint{p.Lng, p.Lat}, t27RoadPoint{pl.Lng, pl.Lat})
		pathPts := make([][2]float64, len(rp))
		l := 0.0
		for j, q := range rp {
			pathPts[j] = [2]float64{q.Lng, q.Lat}
			if j > 0 {
				l += t27RoadDistance(rp[j-1], q)
			}
		}
		path, _ := json.Marshal(pathPts)
		pipes = append(pipes, SupPipe{Code: fmt.Sprintf("T27-P%04d", i+1), Name: p.Name, SupOrgRef: SupOrgRef{PlantID: pl.PlantID, OrgPath: p.OrgPath}, SupPlantID: pl.ID, PressZone: "低压区", Diameter: 200, LengthM: l, BuiltYear: 2018, FromNode: p.Name, ToNode: pl.Name, FlowM3h: 25, PressMPa: .24, VelocityMs: .22, PathJSON: string(path)})
	}
	if len(pipes) > 0 {
		if err := tx.CreateInBatches(&pipes, 300).Error; err != nil {
			return err
		}
	}
	for i, s := range sources {
		for j, pl := range assets {
			if s.ID != pl.SourceID {
				continue
			}
			rp := t27RoadRoute(t27RoadPoint{s.Lng, s.Lat}, t27RoadPoint{pl.Lng, pl.Lat})
			pts := make([][2]float64, len(rp))
			l := 0.0
			for n, q := range rp {
				pts[n] = [2]float64{q.Lng, q.Lat}
				if n > 0 {
					l += t27RoadDistance(rp[n-1], q)
				}
			}
			bb, _ := json.Marshal(pts)
			for k := 0; k < 2; k++ {
				raw = append(raw, SupRawPipe{Code: fmt.Sprintf("T27-RAW-%02d-%02d-%d", i, j, k), Name: s.Name + "-" + pl.Name, SupOrgRef: SupOrgRef{PlantID: pl.PlantID, OrgPath: pl.OrgPath}, SourceID: s.ID, SupPlantID: pl.ID, Diameter: 1600, LengthKm: l / 1000, Material: "球墨铸铁", FlowM3h: 10000, PressMPa: .55, Status: []string{"normal", "backup"}[k], PathJSON: string(bb)})
			}
		}
	}
	if len(raw) > 0 {
		return tx.CreateInBatches(&raw, 100).Error
	}
	return nil
}

func t27NearestRoad(p t27RoadPoint) t27RoadPoint {
	best := math.Inf(1)
	out := t27RoadPoint{120.62, 31.30}
	for _, r := range t27Roads {
		for _, q := range r.Points {
			d := t27RoadDistance(p, q)
			if d < best {
				best = d
				out = q
			}
		}
	}
	return out
}
func findSupPlant(xs []SupPlant, id uint) SupPlant {
	for _, x := range xs {
		if x.ID == id {
			return x
		}
	}
	if len(xs) > 0 {
		return xs[0]
	}
	return SupPlant{}
}

func (h *H) t27DrainProfile(c *gin.Context) {
	id, e := strconv.ParseUint(c.Query("segId"), 10, 64)
	if e != nil || id == 0 {
		resp.Fail(c, 400, "segId 参数错误")
		return
	}
	var seg model.PipeSegment
	if h.DB.Where("id = ? AND plant_id IN ?", id, mw.Get(c).PlantIDs).First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	var nodes []model.Manhole
	h.DB.Where("id IN ? AND plant_id IN ?", []uint{seg.UpID, seg.DownID}, mw.Get(c).PlantIDs).Find(&nodes)
	if len(nodes) != 2 {
		resp.Fail(c, 404, "上下游节点不存在")
		return
	}
	by := map[uint]model.Manhole{}
	for _, n := range nodes {
		by[n.ID] = n
	}
	a, b := by[seg.UpID], by[seg.DownID]
	l := seg.Length
	if l <= 0 {
		l = t27RoadDistance(t27RoadPoint{seg.Lng1, seg.Lat1}, t27RoadPoint{seg.Lng2, seg.Lat2})
	}
	invA := a.GroundEl - a.Depth
	invB := b.GroundEl - b.Depth
	resp.OK(c, gin.H{"segmentId": seg.ID, "kind": seg.Kind, "road": seg.Road, "source": "model_topology", "nodes": []gin.H{{"manholeId": a.ID, "code": a.Code, "road": a.Road, "distM": 0, "groundEl": a.GroundEl, "invertEl": invA, "crownEl": invA + float64(seg.Diameter)/1000, "waterEl": invA + float64(seg.Diameter)/2000, "depth": a.Depth, "diameter": seg.Diameter, "slope": seg.Slope, "fullnessPct": 50, "velocityMs": .7, "pressureMain": seg.PressureMain}, {"manholeId": b.ID, "code": b.Code, "road": b.Road, "distM": l, "groundEl": b.GroundEl, "invertEl": invB, "crownEl": invB + float64(seg.Diameter)/1000, "waterEl": invB + float64(seg.Diameter)/2000, "depth": b.Depth, "diameter": seg.Diameter, "slope": seg.Slope, "fullnessPct": 50, "velocityMs": .7, "pressureMain": seg.PressureMain}}})
}

func (h *H) t27SupplyProfile(c *gin.Context) {
	var p SupPipe
	q := h.DB.Model(&SupPipe{}).Where("org_path LIKE ? AND plant_id IN ?", mw.Get(c).Org.Path+"%", mw.Get(c).PlantIDs)
	if id, e := strconv.ParseUint(c.Query("pipeId"), 10, 64); e == nil && id > 0 {
		q = q.Where("id = ?", id)
	} else if dma, e := strconv.ParseUint(c.Query("dmaId"), 10, 64); e == nil && dma > 0 {
		q = q.Where("dma_id = ?", dma).Order("is_trunk desc, id")
	} else {
		resp.Fail(c, 400, "pipeId 或 dmaId 参数错误")
		return
	}
	if q.First(&p).Error != nil {
		resp.Fail(c, 404, "供水管段不存在")
		return
	}
	var pts [][2]float64
	_ = json.Unmarshal([]byte(p.PathJSON), &pts)
	if len(pts) < 2 {
		pts = [][2]float64{{120.62, 31.30}, {120.64, 31.30}}
	}
	var nodes []gin.H
	dist := 0.0
	for i, pt := range pts {
		if i > 0 {
			dist += t27RoadDistance(t27RoadPoint{pts[i-1][0], pts[i-1][1]}, t27RoadPoint{pt[0], pt[1]})
		}
		el := 10.0
		nodes = append(nodes, gin.H{"name": fmt.Sprintf("%s-%d", p.Name, i+1), "distM": dist, "groundEl": el, "hglEl": el + math.Max(1, p.PressMPa*100), "freePressMPa": p.PressMPa, "velocityMs": p.VelocityMs, "ageHours": dist / 1000, "chlorineMgL": math.Max(.05, 1.0-dist/100000), "diameter": p.Diameter})
	}
	resp.OK(c, gin.H{"pipeId": p.ID, "name": p.Name, "pressZone": p.PressZone, "source": "hydraulic_est", "nodes": nodes})
}
