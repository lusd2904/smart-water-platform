package handler

// ext_netgeo.go 管网拓扑串链接口：GET /api/netgeo/lines
//
// 背景：/api/network/geo 逐段按管径过滤、视窗只看起点、limit 按管径截断，导致干管沿程管径变化处断开、地图上「管网不连贯」。
// 本接口按 up_id/down_id 把同 kind、度为 2 的节点处的管段串成连续的「链」：
//   - 分叉点（度>=3）、端点（度==1）、kind 变化处断链；
//   - 链上坐标去掉重复的衔接点；
//   - 链等级 = 链上最大管径，按链等级与 minDiameter 比较过滤，干管不会因局部管径变小而断开；
//   - 视窗判断用整条链的外包框是否与视窗相交；
//   - 截断按顶点总数（默认 60000）控制，按链等级从大到小保留。
//
// 拓扑按厂站在内存中缓存（懒加载，带 TTL），请求时按当前用户 PlantIDs 过滤。

import (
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

const (
	netgeoDefaultMaxVertices = 60000
	netgeoHardMaxVertices    = 200000
	netgeoCacheTTL           = 10 * time.Minute
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/netgeo/lines", h.netgeoLines)
		a.GET("/netgeo/pick", h.netgeoPick)
	})
}

// netSeg 串链所需的管段最小字段
type netSeg struct {
	ID                     uint
	Kind                   string
	UpID, DownID           uint
	Diameter               int
	Risk                   float64
	Lng1, Lat1, Lng2, Lat2 float64
}

// netChain 一条连续的链
type netChain struct {
	ID             uint // 链内最小管段 ID，稳定
	Kind           string
	MaxD           int
	MaxRisk        float64
	Pts            [][2]float64
	MinLng, MinLat float64
	MaxLng, MaxLat float64
	SegCount       int
}

type netNodeKey struct {
	kind string
	node uint
}

// buildNetChains 纯函数：把管段按拓扑串成链。
func buildNetChains(segs []netSeg) []netChain {
	// 1) 统计每个 (kind,node) 上的管段；自环与无节点（0）的管段不参与衔接
	joinable := func(s *netSeg) bool { return s.UpID != 0 && s.DownID != 0 && s.UpID != s.DownID }
	at := map[netNodeKey][]int{}
	for i := range segs {
		s := &segs[i]
		if !joinable(s) {
			continue
		}
		k1, k2 := netNodeKey{s.Kind, s.UpID}, netNodeKey{s.Kind, s.DownID}
		at[k1] = append(at[k1], i)
		at[k2] = append(at[k2], i)
	}
	// 度恰为 2 且来自两条不同管段的节点才是衔接点
	joint := func(kind string, node uint) (a, b int, ok bool) {
		l := at[netNodeKey{kind, node}]
		if len(l) == 2 && l[0] != l[1] {
			return l[0], l[1], true
		}
		return 0, 0, false
	}
	isJoint := func(kind string, node uint) bool { _, _, ok := joint(kind, node); return ok }

	visited := make([]bool, len(segs))
	var out []netChain

	walk := func(start int, from uint) {
		c := netChain{Kind: segs[start].Kind, MinLng: math.Inf(1), MinLat: math.Inf(1), MaxLng: math.Inf(-1), MaxLat: math.Inf(-1)}
		push := func(p [2]float64) {
			if n := len(c.Pts); n > 0 && c.Pts[n-1] == p {
				return // 去掉衔接点重复
			}
			c.Pts = append(c.Pts, p)
			c.MinLng, c.MaxLng = math.Min(c.MinLng, p[0]), math.Max(c.MaxLng, p[0])
			c.MinLat, c.MaxLat = math.Min(c.MinLat, p[1]), math.Max(c.MaxLat, p[1])
		}
		cur, in := start, from
		for {
			s := &segs[cur]
			visited[cur] = true
			p1, p2 := [2]float64{s.Lng1, s.Lat1}, [2]float64{s.Lng2, s.Lat2}
			out2 := s.DownID
			if in == s.UpID {
				push(p1)
				push(p2)
			} else {
				push(p2)
				push(p1)
				out2 = s.UpID
			}
			if c.ID == 0 || s.ID < c.ID {
				c.ID = s.ID
			}
			if s.Diameter > c.MaxD {
				c.MaxD = s.Diameter
			}
			if s.Risk > c.MaxRisk {
				c.MaxRisk = s.Risk
			}
			c.SegCount++
			a, b, ok := joint(s.Kind, out2)
			if !ok {
				break
			}
			nx := a
			if a == cur {
				nx = b
			}
			if visited[nx] {
				break
			}
			cur, in = nx, out2
		}
		out = append(out, c)
	}

	// 2) 先从端点/分叉点出发，保证链从头走到尾
	for i := range segs {
		s := &segs[i]
		if visited[i] || !joinable(s) {
			continue
		}
		switch {
		case !isJoint(s.Kind, s.UpID):
			walk(i, s.UpID)
		case !isJoint(s.Kind, s.DownID):
			walk(i, s.DownID)
		}
	}
	// 3) 环（所有节点均为衔接点）：任选一段起走
	for i := range segs {
		if !visited[i] && joinable(&segs[i]) {
			walk(i, segs[i].UpID)
		}
	}
	// 4) 自环 / 无节点管段：单独成链
	for i := range segs {
		if visited[i] {
			continue
		}
		s := &segs[i]
		visited[i] = true
		c := netChain{ID: s.ID, Kind: s.Kind, MaxD: s.Diameter, MaxRisk: s.Risk, SegCount: 1,
			Pts: [][2]float64{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}}}
		c.MinLng, c.MaxLng = math.Min(s.Lng1, s.Lng2), math.Max(s.Lng1, s.Lng2)
		c.MinLat, c.MaxLat = math.Min(s.Lat1, s.Lat2), math.Max(s.Lat1, s.Lat2)
		out = append(out, c)
	}
	return out
}

// selectNetChains 纯函数：按视窗/等级/kind 过滤并按顶点数截断，返回 (入选链, 是否截断, 顶点数)
func selectNetChains(all []netChain, w, s, e, n float64, minD int, kinds map[string]bool, maxVertices int) ([]netChain, bool, int) {
	var hit []netChain
	for _, c := range all {
		if c.MaxD < minD || (len(kinds) > 0 && !kinds[c.Kind]) {
			continue
		}
		if c.MaxLng < w || c.MinLng > e || c.MaxLat < s || c.MinLat > n {
			continue // 外包框与视窗不相交
		}
		hit = append(hit, c)
	}
	sort.Slice(hit, func(i, j int) bool {
		if hit[i].MaxD != hit[j].MaxD {
			return hit[i].MaxD > hit[j].MaxD
		}
		return hit[i].ID < hit[j].ID
	})
	verts, truncated := 0, false
	for i, c := range hit {
		if verts+len(c.Pts) > maxVertices {
			truncated = true
			hit = hit[:i]
			break
		}
		verts += len(c.Pts)
	}
	return hit, truncated, verts
}

// ---- 按厂站缓存 ----

type plantNet struct {
	loadedAt time.Time
	chains   []netChain
}

var (
	netgeoMu     sync.RWMutex
	netgeoLoadMu sync.Mutex
	netgeoCache  = map[uint]*plantNet{}
)

func (h *H) netgeoPlant(pid uint) []netChain {
	fresh := func() []netChain {
		netgeoMu.RLock()
		defer netgeoMu.RUnlock()
		if p := netgeoCache[pid]; p != nil && time.Since(p.loadedAt) < netgeoCacheTTL {
			return p.chains
		}
		return nil
	}
	if c := fresh(); c != nil {
		return c
	}
	netgeoLoadMu.Lock() // 并发请求只加载一次
	defer netgeoLoadMu.Unlock()
	if c := fresh(); c != nil {
		return c
	}
	var segs []netSeg
	h.DB.Model(&model.PipeSegment{}).
		Select("id, kind, up_id, down_id, diameter, risk, lng1, lat1, lng2, lat2").
		Where("plant_id = ? AND NOT (lng1 = 0 AND lat1 = 0) AND NOT (lng2 = 0 AND lat2 = 0)", pid).
		Order("id").Scan(&segs)
	chains := buildNetChains(segs)
	if chains == nil {
		chains = []netChain{}
	}
	netgeoMu.Lock()
	netgeoCache[pid] = &plantNet{loadedAt: time.Now(), chains: chains}
	netgeoMu.Unlock()
	return chains
}

// netgeoLines GET /api/netgeo/lines?w&s&e&n&minDiameter&kind&maxVertices
// 返回 {lines:[[链id,kind,最大管径,最大风险,[[lng,lat],...]],...], truncated, vertices, pumps, outfalls}
func (h *H) netgeoLines(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	f := func(k string, d float64) float64 {
		v, err := strconv.ParseFloat(c.Query(k), 64)
		if err != nil {
			return d
		}
		return v
	}
	w, s, e, n := f("w", 120.3), f("s", 30.9), f("e", 121.1), f("n", 31.6)
	minD, _ := strconv.Atoi(c.DefaultQuery("minDiameter", "0"))
	maxV, _ := strconv.Atoi(c.DefaultQuery("maxVertices", strconv.Itoa(netgeoDefaultMaxVertices)))
	if maxV <= 0 {
		maxV = netgeoDefaultMaxVertices
	}
	if maxV > netgeoHardMaxVertices {
		maxV = netgeoHardMaxVertices
	}
	kinds := map[string]bool{}
	for _, k := range strings.Split(c.Query("kind"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			kinds[k] = true
		}
	}

	var all []netChain
	for _, pid := range ids {
		all = append(all, h.netgeoPlant(pid)...)
	}
	hit, truncated, verts := selectNetChains(all, w, s, e, n, minD, kinds, maxV)
	lines := make([][5]any, 0, len(hit))
	for _, ch := range hit {
		lines = append(lines, [5]any{ch.ID, ch.Kind, ch.MaxD, ch.MaxRisk, ch.Pts})
	}

	// pumps / outfalls 口径与 /network/geo 一致（按用户厂站全量返回）
	var pumps []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Find(&pumps)
	var outs []model.Outfall
	h.DB.Where("plant_id IN ?", ids).Find(&outs)
	resp.OK(c, gin.H{"lines": lines, "truncated": truncated, "vertices": verts, "pumps": pumps, "outfalls": outs})
}

// netgeoPick 返回请求点容差范围内最近的一条管段，距离单位为米。
func (h *H) netgeoPick(c *gin.Context) {
	parse := func(key string) (float64, bool) { v, err := strconv.ParseFloat(c.Query(key), 64); return v, err == nil }
	lng, okLng := parse("lng")
	lat, okLat := parse("lat")
	if !okLng || !okLat || lng < -180 || lng > 180 || lat < -90 || lat > 90 {
		resp.Fail(c, 400, "坐标参数错误")
		return
	}
	tol, ok := parse("tol")
	if !ok || tol < 0 {
		tol = 30
	}
	minDiameter, _ := strconv.Atoi(c.DefaultQuery("minDiameter", "0"))
	kinds := map[string]bool{}
	for _, kind := range strings.Split(c.Query("kinds"), ",") {
		if kind = strings.TrimSpace(kind); kind != "" {
			kinds[kind] = true
		}
	}
	latDelta := tol / 111320.0
	cosLat := math.Cos(lat * math.Pi / 180)
	if cosLat < 0.01 {
		cosLat = 0.01
	}
	lngDelta := tol / (111320.0 * cosLat)
	var candidates []model.PipeSegment
	q := h.DB.Model(&model.PipeSegment{}).Select("id, code, kind, diameter, risk, plant_id, lng1, lat1, lng2, lat2").Where("plant_id IN ?", mw.Get(c).PlantIDs).
		Where("diameter >= ?", minDiameter).
		Where("(lng1 BETWEEN ? AND ? OR lng2 BETWEEN ? AND ? OR (CASE WHEN lng1 < lng2 THEN lng1 ELSE lng2 END <= ? AND CASE WHEN lng1 > lng2 THEN lng1 ELSE lng2 END >= ?))", lng-lngDelta, lng+lngDelta, lng-lngDelta, lng+lngDelta, lng+lngDelta, lng-lngDelta).
		Where("(lat1 BETWEEN ? AND ? OR lat2 BETWEEN ? AND ? OR (CASE WHEN lat1 < lat2 THEN lat1 ELSE lat2 END <= ? AND CASE WHEN lat1 > lat2 THEN lat1 ELSE lat2 END >= ?))", lat-latDelta, lat+latDelta, lat-latDelta, lat+latDelta, lat+latDelta, lat-latDelta)
	if len(kinds) > 0 {
		values := make([]string, 0, len(kinds))
		for kind := range kinds {
			values = append(values, kind)
		}
		q = q.Where("kind IN ?", values)
	}
	if err := q.Find(&candidates).Error; err != nil {
		resp.Fail(c, 500, "管段查询失败")
		return
	}
	best := math.Inf(1)
	var selected *model.PipeSegment
	for i := range candidates {
		s := &candidates[i]
		x1, x2 := (s.Lng1-lng)*cosLat, (s.Lng2-lng)*cosLat
		y1, y2 := s.Lat1-lat, s.Lat2-lat
		dx, dy := x2-x1, y2-y1
		t := 0.0
		denom := dx*dx + dy*dy
		if denom > 0 {
			t = -(x1*dx + y1*dy) / denom
		}
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		distance := math.Hypot(x1+t*dx, y1+t*dy) * 111320.0
		if distance < best {
			best, selected = distance, s
		}
	}
	if selected == nil || best > tol {
		resp.OK(c, gin.H{"segment": nil})
		return
	}
	resp.OK(c, gin.H{"segment": gin.H{"id": selected.ID, "code": selected.Code, "kind": selected.Kind, "diameter": selected.Diameter, "risk": selected.Risk, "plantId": selected.PlantID, "lng1": selected.Lng1, "lat1": selected.Lat1, "lng2": selected.Lng2, "lat2": selected.Lat2}})
}
