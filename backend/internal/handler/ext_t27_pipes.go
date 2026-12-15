package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

const t27MigrationKey = "t27_real_municipal_pipes_v3"

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/t27/profile/drainage", h.t27DrainProfile)
		a.GET("/t27/profile/supply", h.t27SupplyProfile)
		t27Migrate(h)
	})
}

func t27Migrate(h *H) {
	if h.DB == nil || !h.DB.Migrator().HasTable(&SwMigration{}) || !h.DB.Migrator().HasTable(&model.PipeSegment{}) || !h.DB.Migrator().HasTable(&model.Manhole{}) || !h.DB.Migrator().HasTable(&SupPipe{}) {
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
		if err := t27BuildSupply(tx); err != nil {
			return err
		}
		return t27BuildDrainage(tx)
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
	// intersections meet; each stored path follows a clear, densified route.
	for ri, r := range t27Roads {
		for i := 0; i+1 < len(r.Points); i++ {
			a, b := r.Points[i], r.Points[i+1]
			route := t27RoadRoute(a, b)
			if len(route) < 2 || !t27RouteClear(route) {
				continue
			}
			points := t27DensifyRoute(route, 180)
			pathPoints := make([][2]float64, len(points))
			l := 0.0
			for j, point := range points {
				pathPoints[j] = [2]float64{point.Lng, point.Lat}
				if j > 0 {
					l += t27RoadDistance(points[j-1], point)
				}
			}
			path, _ := json.Marshal(pathPoints)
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
		if len(rp) < 2 || !t27RouteClear(rp) {
			continue
		}
		rp = t27DensifyRoute(rp, 180)
		path := make([][2]float64, len(rp))
		for j, p := range rp {
			path[j] = [2]float64{p.Lng, p.Lat}
		}
		add := func(name, nodeName, org string, dma uint) {
			bb, _ := json.Marshal(path)
			l := 0.0
			for j := 1; j < len(path); j++ {
				l += t27RoadDistance(t27RoadPoint{path[j-1][0], path[j-1][1]}, t27RoadPoint{path[j][0], path[j][1]})
			}
			pipes = append(pipes, SupPipe{Code: fmt.Sprintf("T27-B%04d", i+1), Name: name, SupOrgRef: SupOrgRef{PlantID: pl.PlantID, OrgPath: org}, SupPlantID: pl.ID, DmaID: dma, PressZone: "中压区", Diameter: 300, LengthM: l, BuiltYear: 2018, FromNode: t27NodeLabel(nodeName, dma), ToNode: pl.Name, FlowM3h: 90, PressMPa: .28, VelocityMs: .35, PathJSON: string(bb)})
		}
		orgPath := pl.OrgPath
		if orgPath == "" {
			orgPath = d.OrgPath
		}
		add(d.Name, d.Name, orgPath, d.ID)
	}
	for i, p := range pumps {
		pl := findSupPlantByPlantID(assets, p.PlantID, i)
		rp := t27RoadRoute(t27RoadPoint{p.Lng, p.Lat}, t27RoadPoint{pl.Lng, pl.Lat})
		if len(rp) < 2 || !t27RouteClear(rp) {
			continue
		}
		rp = t27DensifyRoute(rp, 180)
		pathPts := make([][2]float64, len(rp))
		l := 0.0
		for j, q := range rp {
			pathPts[j] = [2]float64{q.Lng, q.Lat}
			if j > 0 {
				l += t27RoadDistance(rp[j-1], q)
			}
		}
		path, _ := json.Marshal(pathPts)
		orgPath := pl.OrgPath
		if orgPath == "" {
			orgPath = p.OrgPath
		}
		pipes = append(pipes, SupPipe{Code: fmt.Sprintf("T27-P%04d", i+1), Name: p.Name, SupOrgRef: SupOrgRef{PlantID: pl.PlantID, OrgPath: orgPath}, SupPlantID: pl.ID, PressZone: "低压区", Diameter: 200, LengthM: l, BuiltYear: 2018, FromNode: t27NodeLabel(p.Name, p.ID), ToNode: pl.Name, FlowM3h: 25, PressMPa: .24, VelocityMs: .22, PathJSON: string(path)})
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
			if len(rp) < 2 || !t27RouteClear(rp) {
				continue
			}
			rp = t27DensifyRoute(rp, 180)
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

func t27BuildDrainage(tx *gorm.DB) error {
	var plants []model.Plant
	if err := tx.Order("id").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	var zones []model.DrainZone
	var pumps []model.PumpStation
	var outfalls []model.Outfall
	if tx.Migrator().HasTable(&model.DrainZone{}) {
		if err := tx.Order("id").Find(&zones).Error; err != nil {
			return err
		}
	}
	if tx.Migrator().HasTable(&model.PumpStation{}) {
		if err := tx.Order("id").Find(&pumps).Error; err != nil {
			return err
		}
	}
	if tx.Migrator().HasTable(&model.Outfall{}) {
		if err := tx.Order("id").Find(&outfalls).Error; err != nil {
			return err
		}
	}
	if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.PipeSegment{}).Error; err != nil {
		return err
	}
	if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Manhole{}).Error; err != nil {
		return err
	}
	orgs := map[uint]model.Org{}
	var allOrgs []model.Org
	if tx.Migrator().HasTable(&model.Org{}) {
		tx.Find(&allOrgs)
		for _, o := range allOrgs {
			orgs[o.ID] = o
		}
	}
	zonesBy := map[uint][]model.DrainZone{}
	for _, z := range zones {
		zonesBy[z.PlantID] = append(zonesBy[z.PlantID], z)
	}
	pumpsBy := map[uint][]model.PumpStation{}
	for _, p := range pumps {
		pumpsBy[p.PlantID] = append(pumpsBy[p.PlantID], p)
	}
	outsBy := map[uint][]model.Outfall{}
	for _, o := range outfalls {
		outsBy[o.PlantID] = append(outsBy[o.PlantID], o)
	}
	mhs := make([]model.Manhole, 0, 3000)
	segs := make([]model.PipeSegment, 0, 3000)
	rootBy := map[string]uint{}
	rootInvert := map[string]float64{}
	seq := 0
	for _, pl := range plants {
		org := orgs[pl.OrgID]
		plantPoint := t27RoadPoint{org.Lng, org.Lat}
		if plantPoint.Lng < 120.42 || plantPoint.Lng > 120.84 || plantPoint.Lat < 31.08 || plantPoint.Lat > 31.48 {
			if zs := zonesBy[pl.ID]; len(zs) > 0 {
				plantPoint = t27RoadPoint{zs[0].Lng, zs[0].Lat}
			} else {
				plantPoint = t27RoadPoint{120.62, 31.30}
			}
		}
		plantPoint = t27NearestRoad(plantPoint)
		for _, kind := range []string{"WS", "YS"} {
			rootPt := plantPoint
			rootRoad := t27RoadName(rootPt)
			if kind == "YS" {
				if os := outsBy[pl.ID]; len(os) > 0 {
					rootPt = t27NearestRoad(t27RoadPoint{os[0].Lng, os[0].Lat})
					rootRoad = t27RoadName(rootPt)
				} else {
					for _, p := range pumpsBy[pl.ID] {
						if p.Kind == "rain" {
							rootPt = t27NearestRoad(t27RoadPoint{p.Lng, p.Lat})
							rootRoad = t27RoadName(rootPt)
							break
						}
					}
				}
			}
			key := fmt.Sprintf("%d:%s", pl.ID, kind)
			seq++
			ground := t27Ground(rootPt)
			inv := ground - 2.5
			root := model.Manhole{PlantID: pl.ID, Kind: kind, Lng: rootPt.Lng, Lat: rootPt.Lat, GroundEl: ground, Depth: 2.5, Material: "钢筋混凝土", Road: rootRoad, Code: fmt.Sprintf("T27-%s-P%03d-R", kind, pl.ID), Status: "normal"}
			mhs = append(mhs, root)
			rootBy[key] = uint(len(mhs)) // resolved to persisted ID after batch insert
			rootInvert[key] = inv
			type target struct {
				point    t27RoadPoint
				zone     uint
				pressure bool
			}
			targets := make([]target, 0, len(zonesBy[pl.ID])+len(pumpsBy[pl.ID]))
			for _, z := range zonesBy[pl.ID] {
				targets = append(targets, target{point: t27RoadPoint{z.Lng, z.Lat}, zone: z.ID})
			}
			for _, p := range pumpsBy[pl.ID] {
				if kind == "WS" && p.Kind == "sewage" || kind == "YS" && p.Kind == "rain" {
					targets = append(targets, target{point: t27RoadPoint{p.Lng, p.Lat}, zone: p.ZoneID, pressure: true})
				}
			}
			if len(targets) == 0 {
				targets = append(targets, target{point: t27RoadPoint{plantPoint.Lng - 0.025, plantPoint.Lat - 0.015}})
			}
			for ti, t := range targets {
				start := t27NearestRoad(t.point)
				route := t27RoadRoute(start, rootPt)
				if len(route) < 2 || t27RoadDistance(route[0], route[len(route)-1]) < 100 || !t27RouteClear(route) {
					continue
				}
				points := t27DensifyRoute(route, 180)
				if len(points) < 2 {
					continue
				}
				if t27RoadDistance(points[len(points)-1], rootPt) > 1 {
					points = append(points, rootPt)
				}
				distToRoot := make([]float64, len(points))
				for i := len(points) - 2; i >= 0; i-- {
					distToRoot[i] = distToRoot[i+1] + t27RoadDistance(points[i], points[i+1])
				}
				ids := make([]uint, len(points))
				for i, p := range points {
					if i == len(points)-1 {
						ids[i] = rootBy[key]
						continue
					}
					seq++
					el := inv + distToRoot[i]*0.00065
					g := el + 2.5
					mh := model.Manhole{PlantID: pl.ID, ZoneID: t.zone, Kind: kind, Lng: p.Lng, Lat: p.Lat, GroundEl: g, Depth: 2.5, Material: "钢筋混凝土", Road: t27RoadName(p), Code: fmt.Sprintf("T27-%s-P%03d-%05d", kind, pl.ID, seq), Status: "normal"}
					mhs = append(mhs, mh)
					ids[i] = uint(len(mhs))
				}
				for i := 0; i+1 < len(points); i++ {
					up, down := ids[i], ids[i+1]
					if up == 0 || down == 0 {
						continue
					}
					a, b := points[i], points[i+1]
					length := t27RoadDistance(a, b)
					if length < .1 {
						continue
					}
					dtr := distToRoot[i+1]
					diam := t27DrainDiameter(kind, dtr)
					slope := 0.65
					if kind == "YS" {
						slope = .8
					}
					segs = append(segs, model.PipeSegment{PlantID: pl.ID, ZoneID: t.zone, Code: fmt.Sprintf("T27-%s-%06d-%06d-%06d", kind, pl.ID, ti+1, i+1), Kind: kind, UpID: up, DownID: down, Lng1: a.Lng, Lat1: a.Lat, Lng2: b.Lng, Lat2: b.Lat, Diameter: diam, Length: length, Slope: slope, Material: "钢筋混凝土", PressureMain: t.pressure, BuiltYear: 2018, Road: t27RoadName(a), Risk: 12})
				}
			}
		}
	}
	if len(mhs) == 0 {
		return nil
	}
	if err := tx.CreateInBatches(&mhs, 500).Error; err != nil {
		return err
	}
	// The IDs above were staged as one-based positions; replace them with the
	// IDs assigned by GORM, preserving the directed branch topology.
	for i := range segs {
		if segs[i].UpID > 0 && int(segs[i].UpID) <= len(mhs) {
			segs[i].UpID = mhs[segs[i].UpID-1].ID
		}
		if segs[i].DownID > 0 && int(segs[i].DownID) <= len(mhs) {
			segs[i].DownID = mhs[segs[i].DownID-1].ID
		}
	}
	if len(segs) > 0 {
		if err := tx.CreateInBatches(&segs, 500).Error; err != nil {
			return err
		}
	}
	// Reattach existing field assets to their nearest rebuilt inspection well.
	byPlant := map[uint][]model.Manhole{}
	for _, m := range mhs {
		byPlant[m.PlantID] = append(byPlant[m.PlantID], m)
	}
	nearest := func(pid uint, lng, lat float64) uint {
		best := math.Inf(1)
		var id uint
		for _, m := range byPlant[pid] {
			d := t27RoadDistance(t27RoadPoint{lng, lat}, t27RoadPoint{m.Lng, m.Lat})
			if d < best {
				best = d
				id = m.ID
			}
		}
		return id
	}
	for _, p := range pumps {
		if id := nearest(p.PlantID, p.Lng, p.Lat); id > 0 {
			if err := tx.Model(&model.PumpStation{}).Where("id = ?", p.ID).Update("manhole_id", id).Error; err != nil {
				return err
			}
		}
	}
	for _, o := range outfalls {
		if id := nearest(o.PlantID, o.Lng, o.Lat); id > 0 {
			if err := tx.Model(&model.Outfall{}).Where("id = ?", o.ID).Update("manhole_id", id).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable(&model.Household{}) {
		var hs []model.Household
		tx.Find(&hs)
		for _, x := range hs {
			if id := nearest(x.PlantID, x.Lng, x.Lat); id > 0 {
				if err := tx.Model(&model.Household{}).Where("id = ?", x.ID).Update("manhole_id", id).Error; err != nil {
					return err
				}
			}
		}
	}
	if tx.Migrator().HasTable(&model.MonitorPoint{}) {
		var ms []model.MonitorPoint
		tx.Find(&ms)
		for _, x := range ms {
			if id := nearest(x.PlantID, x.Lng, x.Lat); id > 0 && x.Target == "manhole" {
				if err := tx.Model(&model.MonitorPoint{}).Where("id = ?", x.ID).Update("target_id", id).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func t27RouteOnLand(route []t27RoadPoint) bool {
	for i := 0; i+1 < len(route); i++ {
		for _, poly := range t27WaterObstacles() {
			if t27SegmentHitsObstacle(route[i], route[i+1], poly) {
				return false
			}
		}
	}
	return true
}
func t27DensifyRoute(route []t27RoadPoint, maxM float64) []t27RoadPoint {
	if len(route) < 2 {
		return nil
	}
	out := []t27RoadPoint{route[0]}
	for i := 0; i+1 < len(route); i++ {
		a, b := route[i], route[i+1]
		dist := t27RoadDistance(a, b)
		if dist < 0.05 {
			continue
		}
		n := int(math.Ceil(dist / maxM))
		if n < 1 {
			n = 1
		}
		for j := 1; j <= n; j++ {
			f := float64(j) / float64(n)
			p := t27RoadPoint{a.Lng + (b.Lng-a.Lng)*f, a.Lat + (b.Lat-a.Lat)*f}
			if t27RoadDistance(out[len(out)-1], p) < 0.05 {
				continue
			}
			out = append(out, p)
		}
	}
	return out
}
func t27Ground(p t27RoadPoint) float64 { return 9.0 + (31.48-p.Lat)*8 + (120.84-p.Lng)*1.2 }
func t27DrainDiameter(kind string, dist float64) int {
	if kind == "YS" {
		switch {
		case dist > 6000:
			return 1000
		case dist > 3000:
			return 1400
		case dist > 1200:
			return 1800
		default:
			return 2200
		}
	}
	switch {
	case dist > 6000:
		return 300
	case dist > 3000:
		return 500
	case dist > 1200:
		return 800
	case dist > 500:
		return 1200
	default:
		return 1500
	}
}
func t27RoadName(p t27RoadPoint) string {
	best := math.Inf(1)
	name := "市政道路"
	for _, r := range t27Roads {
		for _, q := range r.Points {
			d := t27RoadDistance(p, q)
			if d < best {
				best = d
				name = r.Name
			}
		}
	}
	return name
}

func t27NearestRoad(p t27RoadPoint) t27RoadPoint {
	best := math.Inf(1)
	out := t27RoadPoint{120.62, 31.30}
	nodes, _, _ := t27RoadGraph()
	for _, q := range nodes {
		d := t27RoadDistance(p, q)
		if d < best {
			best = d
			out = q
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

func findSupPlantByPlantID(xs []SupPlant, plantID uint, fallbackIdx int) SupPlant {
	if plantID != 0 {
		for _, x := range xs {
			if x.PlantID == plantID {
				return x
			}
		}
	}
	if len(xs) > 0 {
		return xs[fallbackIdx%len(xs)]
	}
	return SupPlant{}
}

func t27NodeLabel(name string, id uint) string {
	suffix := fmt.Sprintf("#%d", id)
	runes := []rune(strings.TrimSpace(name))
	maxBase := 48 - len([]rune(suffix))
	if maxBase < 0 {
		maxBase = 0
	}
	if len(runes) > maxBase {
		runes = runes[:maxBase]
	}
	return string(runes) + suffix
}

func t27ProfilePlantScope(h *H, c *gin.Context) ([]uint, bool) {
	sc := mw.Get(c)
	ids := append([]uint(nil), sc.PlantIDs...)
	allowed := func(id uint) bool {
		for _, candidate := range ids {
			if candidate == id {
				return true
			}
		}
		return false
	}
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || !allowed(uint(id)) {
			resp.Fail(c, 404, "厂站不存在")
			return nil, false
		}
		ids = []uint{uint(id)}
	}
	orgRequests := []string{}
	if raw := c.Query("orgId"); raw != "" {
		orgRequests = append(orgRequests, raw)
	}
	if raw := c.Query("regionId"); raw != "" {
		orgRequests = append(orgRequests, raw)
	}
	if raw := c.GetHeader("X-Org-ID"); raw != "" {
		orgRequests = append(orgRequests, raw)
	}
	for _, orgRaw := range orgRequests {
		id, err := strconv.ParseUint(orgRaw, 10, 64)
		var org model.Org
		if err != nil || id == 0 || sc.Org.Path == "" {
			resp.Fail(c, 404, "组织不存在")
			return nil, false
		}
		if c.GetHeader("X-Org-ID") == orgRaw && sc.Org.ID != 0 && uint(id) != sc.Org.ID {
			resp.Fail(c, 404, "组织不存在")
			return nil, false
		}
		if err := h.DB.First(&org, uint(id)).Error; err != nil || !strings.HasPrefix(org.Path, sc.Org.Path) {
			resp.Fail(c, 404, "组织不存在")
			return nil, false
		}
		var scoped []uint
		if err := h.DB.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("plants.id IN ? AND orgs.path LIKE ?", ids, org.Path+"%").Pluck("plants.id", &scoped).Error; err != nil || len(scoped) == 0 {
			resp.Fail(c, 404, "组织无可访问厂站")
			return nil, false
		}
		ids = scoped
	}
	return ids, true
}

func t27ProfileID(c *gin.Context, keys ...string) (uint64, bool, bool) {
	var selected uint64
	found := false
	for _, key := range keys {
		raw := c.Query(key)
		if raw == "" {
			continue
		}
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			resp.Fail(c, 400, key+" 参数错误")
			return 0, true, false
		}
		if found && selected != id {
			resp.Fail(c, 400, "纵断面标识冲突")
			return 0, true, false
		}
		selected, found = id, true
	}
	return selected, found, true
}

func (h *H) t27DrainProfile(c *gin.Context) {
	plantIDs, ok := t27ProfilePlantScope(h, c)
	if !ok {
		return
	}
	id, hasID, ok := t27ProfileID(c, "segId", "segmentId", "pipeId", "id")
	if !ok {
		return
	}
	manholeID, hasManhole, ok := t27ProfileID(c, "manholeId")
	if !ok {
		return
	}
	var seg model.PipeSegment
	q := h.DB.Model(&model.PipeSegment{}).Where("plant_id IN ?", plantIDs)
	if hasID {
		q = q.Where("id = ?", id)
	}
	if hasManhole {
		q = q.Where("up_id = ? OR down_id = ?", manholeID, manholeID)
	}
	if q.Order("id").First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	dir := c.DefaultQuery("dir", "both")
	if dir != "both" && dir != "down" && dir != "up" {
		resp.Fail(c, 400, "dir 参数错误")
		return
	}
	var all []model.PipeSegment
	if err := h.DB.Where("plant_id = ? AND kind = ?", seg.PlantID, seg.Kind).Order("id").Find(&all).Error; err != nil {
		resp.Fail(c, 500, "管网拓扑查询失败")
		return
	}
	up := t27TraceDrain(all, seg.UpID, false, seg, 8)
	down := t27TraceDrain(all, seg.DownID, true, seg, 8)
	chain := make([]model.PipeSegment, 0, 17)
	if dir != "down" {
		for i := len(up) - 1; i >= 0; i-- {
			chain = append(chain, up[i])
		}
	}
	chain = append(chain, seg)
	if dir != "up" {
		chain = append(chain, down...)
	}
	if len(chain) > 17 {
		chain = chain[:17]
	}
	ids := make([]uint, 0, len(chain)+1)
	if len(chain) > 0 {
		ids = append(ids, chain[0].UpID)
		for _, s := range chain {
			ids = append(ids, s.DownID)
		}
	}
	var nodes []model.Manhole
	if err := h.DB.Where("id IN ? AND plant_id = ?", ids, seg.PlantID).Find(&nodes).Error; err != nil {
		resp.Fail(c, 500, "检查井查询失败")
		return
	}
	by := map[uint]model.Manhole{}
	for _, n := range nodes {
		by[n.ID] = n
	}
	if len(ids) < 2 || len(nodes) != len(ids) {
		resp.Fail(c, 404, "拓扑链检查井不存在")
		return
	}
	profile := make([]gin.H, 0, len(ids))
	dist := 0.0
	for i, id := range ids {
		m, ok := by[id]
		if !ok {
			resp.Fail(c, 404, "检查井不存在")
			return
		}
		var d model.PipeSegment
		if i < len(chain) {
			d = chain[i]
		} else if len(chain) > 0 {
			d = chain[len(chain)-1]
		}
		if i > 0 {
			prev := by[ids[i-1]]
			edge := chain[i-1]
			l := edge.Length
			if l <= 0 {
				l = t27RoadDistance(t27RoadPoint{prev.Lng, prev.Lat}, t27RoadPoint{m.Lng, m.Lat})
			}
			dist += l
		}
		invert := m.GroundEl - m.Depth
		diam := d.Diameter
		if diam <= 0 {
			diam = 300
		}
		profile = append(profile, gin.H{"manholeId": m.ID, "code": m.Code, "road": m.Road, "distM": dist, "groundEl": m.GroundEl, "invertEl": invert, "crownEl": invert + float64(diam)/1000, "waterEl": invert + float64(diam)*.0005, "depth": m.Depth, "diameter": diam, "slope": d.Slope, "fullnessPct": 50, "velocityMs": .7, "pressureMain": d.PressureMain})
	}
	resp.OK(c, gin.H{"segmentId": seg.ID, "kind": seg.Kind, "road": seg.Road, "source": "model_topology", "nodes": profile, "profile": profile})
}

func t27TraceDrain(all []model.PipeSegment, node uint, downstream bool, seed model.PipeSegment, max int) []model.PipeSegment {
	out := make([]model.PipeSegment, 0, max)
	seen := map[uint]bool{seed.ID: true}
	for len(out) < max {
		var best *model.PipeSegment
		for i := range all {
			s := &all[i]
			if seen[s.ID] || s.PlantID != seed.PlantID || s.Kind != seed.Kind || s.ZoneID != seed.ZoneID {
				continue
			}
			match := s.DownID == node
			if downstream {
				match = s.UpID == node
			}
			if !match {
				continue
			}
			if best == nil || s.Diameter > best.Diameter || s.Diameter == best.Diameter && s.ID < best.ID {
				best = s
			}
		}
		if best == nil {
			break
		}
		out = append(out, *best)
		seen[best.ID] = true
		if downstream {
			node = best.DownID
		} else {
			node = best.UpID
		}
	}
	return out
}

func (h *H) t27SupplyProfile(c *gin.Context) {
	plantIDs, ok := t27ProfilePlantScope(h, c)
	if !ok {
		return
	}
	var p SupPipe
	q := h.DB.Model(&SupPipe{}).Where("plant_id IN ?", plantIDs)
	if path := mw.Get(c).Org.Path; path != "" {
		q = q.Where("org_path LIKE ?", path+"%")
	}
	id, hasID, ok := t27ProfileID(c, "pipeId", "id")
	if !ok {
		return
	}
	if hasID {
		q = q.Where("id = ?", id)
	} else if dma, e := strconv.ParseUint(c.Query("dmaId"), 10, 64); e == nil && dma > 0 {
		q = q.Where("dma_id = ?", dma).Order("is_trunk desc, id")
	} else {
		if c.Query("dmaId") != "" {
			resp.Fail(c, 400, "dmaId 参数错误")
			return
		}
		q = q.Order("is_trunk desc, id")
	}
	if q.First(&p).Error != nil {
		resp.Fail(c, 404, "供水管段不存在")
		return
	}
	var pts [][2]float64
	_ = json.Unmarshal([]byte(p.PathJSON), &pts)
	if len(pts) < 2 {
		resp.Fail(c, 404, "供水管段轨迹不存在")
		return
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
	resp.OK(c, gin.H{"pipeId": p.ID, "name": p.Name, "pressZone": p.PressZone, "source": "hydraulic_est", "nodes": nodes, "profile": nodes})
}
