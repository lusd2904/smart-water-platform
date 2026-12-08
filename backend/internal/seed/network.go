package seed

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

// 管网演示数据：以各污水厂为根，按树状生长生成污水主干/支管网；以排口为根生成雨水分片管网。
// 规模约：检查井 3.4 万、管段 3.4 万、泵站 ~250、排口 ~520、排水户 ~1.2 万、农污站 1200、监测点 ~1200。

const (
	mPerLat = 111000.0
	mPerLng = 94800.0 // cos(31.3°)*111km
)

var roads = []string{"干将路", "人民路", "东环路", "西环路", "南环路", "北环路", "星湖街", "现代大道", "金鸡湖大道", "苏州大道", "狮山路", "长江路",
	"竹园路", "运河路", "宝带路", "友新路", "吴中大道", "东吴北路", "太湖东路", "阳澄湖大道", "相城大道", "春申湖路", "中环快速路", "通园路",
	"星港街", "旺墩路", "松涛街", "湖东路", "仁爱路", "独墅湖大道", "淞泽路", "江兴路", "中山南路", "鲈乡路", "滨湖大道", "塔园路", "金山路",
	"横山路", "玉山路", "华山路", "珠江路", "何山路", "濠江路", "长浒路", "通达路", "万盛街", "苏虹路", "钟园路"}
var rivers = []string{"京杭运河", "外城河", "娄江", "金鸡湖", "独墅湖", "胥江", "元和塘", "西塘河", "斜塘河", "吴淞江", "苏申外港", "太湖", "澄湖", "大龙港", "阳澄湖", "顿塘河"}
var materials = []string{"HDPE", "钢筋混凝土", "球墨铸铁", "PVC-U", "玻璃钢夹砂"}
var defects = []string{"破裂", "错口", "渗漏", "脱节", "变形", "腐蚀", "树根", "沉积", "结垢", "障碍物", "支管暗接"}

type node struct {
	lng, lat, dir float64
	depth, diam   int
	idx           int
}

type netCtx struct {
	tx     *gorm.DB
	r      *rand.Rand
	pl     model.Plant
	zones  []model.DrainZone
	mh     []model.Manhole
	seg    []model.PipeSegment
	segUp  []int // seg 的上游井下标
	segDn  []int
	leaves []int
}

func (c *netCtx) zoneOf(lng, lat float64) uint {
	best, bd := c.zones[0].ID, 1e9
	for _, z := range c.zones {
		d := math.Hypot(lng-z.Lng, lat-z.Lat)
		if d < bd {
			best, bd = z.ID, d
		}
	}
	return best
}

func (c *netCtx) addManhole(kind string, lng, lat float64, depth float64, road string) int {
	st := "normal"
	switch x := c.r.Float64(); {
	case x < 0.015:
		st = "damaged"
	case x < 0.022:
		st = "missing_cover"
	case x < 0.06:
		st = "silted"
	}
	c.mh = append(c.mh, model.Manhole{PlantID: c.pl.ID, Kind: kind, Lng: lng, Lat: lat, GroundEl: round2(2.2 + c.r.Float64()*2.4),
		Depth: round2(depth), Material: []string{"砖砌", "钢筋混凝土", "塑料检查井"}[c.r.Intn(3)], Road: road, Status: st})
	return len(c.mh) - 1
}

// grow 从根节点向外生长一棵管网树，返回节点数
func (c *netCtx) grow(kind string, rootLng, rootLat float64, rootDiam, target int, maxR float64, trunks int) {
	road := roads[c.r.Intn(len(roads))]
	root := c.addManhole(kind, rootLng, rootLat, 5.5, road)
	front := []node{}
	for k := 0; k < trunks; k++ {
		dir := float64(k)/float64(trunks)*2*math.Pi + c.r.Float64()*0.6
		front = append(front, node{rootLng, rootLat, dir, 0, rootDiam, root})
	}
	made := 1
	for made < target && len(front) > 0 {
		i := c.r.Intn(len(front))
		if c.r.Float64() < 0.55 { // 偏向沿主干延伸，形成长主干
			i = len(front) - 1
		}
		n := front[i]
		front = append(front[:i], front[i+1:]...)
		step := 60 + c.r.Float64()*80
		dir := n.dir + c.r.NormFloat64()*0.18
		lng := n.lng + math.Cos(dir)*step/mPerLng
		lat := n.lat + math.Sin(dir)*step/mPerLat
		if math.Hypot((lng-rootLng)*mPerLng, (lat-rootLat)*mPerLat) > maxR {
			continue
		}
		if c.r.Float64() < 0.04 {
			road = roads[c.r.Intn(len(roads))]
		}
		diam := n.diam
		if c.r.Float64() < 0.08 {
			diam = stepDown(diam)
		}
		depth := math.Max(1.5, 5.5-float64(n.depth)*0.03+c.r.Float64()*0.6)
		id := c.addManhole(kind, lng, lat, depth, road)
		c.segUp = append(c.segUp, id)
		c.segDn = append(c.segDn, n.idx)
		c.seg = append(c.seg, c.newSeg(kind, step, diam, road))
		made++
		child := node{lng, lat, dir, n.depth + 1, diam, id}
		front = append(front, child)
		if c.r.Float64() < 0.14 && diam > 400 { // 分支
			side := math.Pi / 2
			if c.r.Intn(2) == 0 {
				side = -side
			}
			front = append(front, node{lng, lat, dir + side, n.depth + 1, stepDown(stepDown(diam)), id})
		}
		if n.depth > 6 && c.r.Float64() < 0.08 {
			c.leaves = append(c.leaves, id)
		}
	}
	for _, f := range front {
		c.leaves = append(c.leaves, f.idx)
	}
}

var diams = []int{300, 400, 500, 600, 800, 1000, 1200, 1400, 1600, 1800, 2000}

func stepDown(d int) int {
	for i := len(diams) - 1; i > 0; i-- {
		if diams[i] <= d {
			return diams[i-1]
		}
	}
	return 300
}

func (c *netCtx) newSeg(kind string, length float64, diam int, road string) model.PipeSegment {
	yr := 1995 + c.r.Intn(31)
	g := 0
	switch x := c.r.Float64() + float64(2026-yr)/120; {
	case x > 1.02:
		g = 4
	case x > 0.94:
		g = 3
	case x > 0.82:
		g = 2
	case x > 0.62:
		g = 1
	}
	def := ""
	if g > 0 {
		def = defects[c.r.Intn(len(defects))]
	}
	silt := math.Max(0, c.r.NormFloat64()*8+6)
	if kind == "YS" {
		silt += 4
	}
	risk := math.Min(100, float64(g)*18+silt*0.9+float64(2026-yr)*0.6+float64(diam)/200+c.r.Float64()*8)
	var insp *time.Time
	if c.r.Float64() < 0.45 {
		t := time.Now().Add(-time.Duration(c.r.Intn(3*365*24)) * time.Hour)
		insp = &t
	}
	return model.PipeSegment{PlantID: c.pl.ID, Kind: kind, Diameter: diam, Length: round2(length), Slope: round2(0.8 + c.r.Float64()*2.5),
		Material: materials[c.r.Intn(len(materials))], BuiltYear: yr, Road: road, CCTVGrade: g, Defect: def, SiltRatio: round2(silt),
		Risk: round2(risk), InspectedAt: insp, PressureMain: diam >= 800 && c.r.Float64() < 0.05}
}

func genNetwork(tx *gorm.DB, pl model.Plant, ps plantSeed, seq *int, r *rand.Rand) error {
	c := &netCtx{tx: tx, r: r, pl: pl}
	pc := fmt.Sprintf("P%02d", pl.ID)
	// 汇水分区：每厂 3-4 个
	nz := 3 + int(pl.Capacity/10)
	for k := 0; k < nz; k++ {
		a := float64(k) / float64(nz) * 2 * math.Pi
		z := model.DrainZone{PlantID: pl.ID, Code: fmt.Sprintf("%s-Z%02d", pc, k+1), Name: fmt.Sprintf("%s%s片区", short(ps.short), []string{"东", "南", "西", "北", "中", "新城", "老城"}[k%7]),
			District: ps.district, AreaKm2: round2(6 + r.Float64()*10*pl.Capacity/10), Lng: ps.lng + math.Cos(a)*3500/mPerLng, Lat: ps.lat + math.Sin(a)*3500/mPerLat}
		if err := tx.Create(&z).Error; err != nil {
			return err
		}
		c.zones = append(c.zones, z)
	}
	scale := pl.Capacity / 10
	maxR := 4500 * math.Sqrt(scale+0.3)
	// 污水管网
	c.grow("WS", ps.lng, ps.lat, 1800, int(2600*scale), maxR, 4)
	wsLeaves := append([]int(nil), c.leaves...)
	wsCount := len(c.mh)
	// 雨水管网（以排口为根的分片树）
	nRain := int(1500 * scale / 25)
	type ofPos struct {
		idx     int
		lng, lt float64
	}
	var rainRoots []ofPos
	for k := 0; k < nRain; k++ {
		a, d := r.Float64()*2*math.Pi, math.Sqrt(r.Float64())*maxR*0.95
		lng, lat := ps.lng+math.Cos(a)*d/mPerLng, ps.lat+math.Sin(a)*d/mPerLat
		start := len(c.mh)
		c.grow("YS", lng, lat, []int{800, 1000, 1200, 1500}[r.Intn(4)], 15+r.Intn(20), 1500, 2)
		rainRoots = append(rainRoots, ofPos{start, lng, lat})
	}
	// 写检查井
	for i := range c.mh {
		*seq++
		c.mh[i].Code = fmt.Sprintf("%s%s%06d", c.mh[i].Kind, pc, *seq)
		c.mh[i].ZoneID = c.zoneOf(c.mh[i].Lng, c.mh[i].Lat)
	}
	if err := tx.CreateInBatches(&c.mh, 1000).Error; err != nil {
		return err
	}
	for i := range c.seg {
		u, d := c.mh[c.segUp[i]], c.mh[c.segDn[i]]
		s := &c.seg[i]
		s.UpID, s.DownID = u.ID, d.ID
		s.Lng1, s.Lat1, s.Lng2, s.Lat2 = u.Lng, u.Lat, d.Lng, d.Lat
		s.ZoneID = u.ZoneID
		s.Code = fmt.Sprintf("%sGD%s%06d", s.Kind, pc, i+1)
	}
	if err := tx.CreateInBatches(&c.seg, 1000).Error; err != nil {
		return err
	}
	// 排口
	var outs []model.Outfall
	outs = append(outs, model.Outfall{PlantID: pl.ID, ZoneID: c.zones[0].ID, Code: pc + "-PK00", Kind: "plant", River: rivers[r.Intn(len(rivers))],
		Diameter: 1800, Lng: ps.lng + 0.004, Lat: ps.lat - 0.002, Status: "normal"})
	for k, rr := range rainRoots {
		kind := "rain"
		if r.Float64() < 0.08 {
			kind = "cso"
		}
		outs = append(outs, model.Outfall{PlantID: pl.ID, ZoneID: c.mh[rr.idx].ZoneID, ManholeID: c.mh[rr.idx].ID, Code: fmt.Sprintf("%s-PK%03d", pc, k+1),
			Kind: kind, River: rivers[r.Intn(len(rivers))], Diameter: []int{600, 800, 1000, 1200}[r.Intn(4)], Lng: rr.lng, Lat: rr.lt,
			DryFlow: r.Float64() < 0.12, Status: []string{"normal", "normal", "normal", "normal", "silted"}[r.Intn(5)]})
	}
	if err := tx.CreateInBatches(&outs, 500).Error; err != nil {
		return err
	}
	// 泵站 + 泵站设备
	var stations []model.PumpStation
	for i := 0; i < wsCount; i += 110 + r.Intn(40) {
		if i == 0 {
			continue
		}
		m := c.mh[i]
		stations = append(stations, model.PumpStation{PlantID: pl.ID, ZoneID: m.ZoneID, ManholeID: m.ID, Kind: "sewage", Capacity: float64(300 + r.Intn(4000)),
			PumpCount: 2 + r.Intn(4), Lng: m.Lng, Lat: m.Lat, Unmanned: true})
	}
	for _, o := range outs[1:] {
		if r.Float64() < 0.13 {
			stations = append(stations, model.PumpStation{PlantID: pl.ID, ZoneID: o.ZoneID, ManholeID: o.ManholeID, Kind: "rain", Capacity: float64(2000 + r.Intn(20000)),
				PumpCount: 3 + r.Intn(4), Lng: o.Lng, Lat: o.Lat, Unmanned: r.Float64() < 0.7})
		}
	}
	for k := 0; k < 1+int(scale); k++ {
		m := c.mh[r.Intn(wsCount)]
		stations = append(stations, model.PumpStation{PlantID: pl.ID, ZoneID: m.ZoneID, ManholeID: m.ID, Kind: "storage", Capacity: float64(5000 + r.Intn(25000)),
			PumpCount: 3, Lng: m.Lng, Lat: m.Lat, Unmanned: false})
	}
	kn := map[string]string{"sewage": "污水泵站", "rain": "雨水泵站", "storage": "调蓄池"}
	for k := range stations {
		s := &stations[k]
		s.Code = fmt.Sprintf("%s-BZ%03d", pc, k+1)
		s.Name = fmt.Sprintf("%s%s", short(roads[r.Intn(len(roads))]), kn[s.Kind])
		s.Status = []string{"running", "running", "running", "standby", "standby", "fault"}[r.Intn(6)]
		s.Level = round2(1 + r.Float64()*3)
	}
	if err := tx.CreateInBatches(&stations, 500).Error; err != nil {
		return err
	}
	var sdev []model.Device
	for _, s := range stations {
		add := func(code, cat, name string, kw float64, crit bool, mk []string) {
			h := 72 + r.Float64()*27
			st := "running"
			if h < 76 {
				st = "fault"
			} else if s.Status == "standby" {
				st = "stopped"
			}
			sdev = append(sdev, model.Device{PlantID: pl.ID, StationID: s.ID, StationType: "pump", Code: s.Code + "-" + code, Name: s.Name + name,
				Category: cat, Maker: mk[r.Intn(len(mk))], Model: fmt.Sprintf("%s-%d", code, 100+r.Intn(900)), PowerKW: kw, InstallYear: 2005 + r.Intn(21),
				Critical: crit, Status: st, Health: round2(h), RunHours: float64(5000 + r.Intn(60000))})
		}
		for j := 0; j < s.PumpCount; j++ {
			add(fmt.Sprintf("SB%02d", j+1), "水泵", fmt.Sprintf("%d#潜污泵", j+1), []float64{15, 22, 37, 55, 90}[r.Intn(5)], true, mkPump)
		}
		add("GS01", "格栅机", "格栅", 1.5, false, mkMech)
		add("YW01", "仪表", "前池液位计", 0, true, mkInst)
		add("LL01", "仪表", "出水流量计", 0, false, mkInst)
		add("ZM01", "阀门", "进水闸门", 3, false, mkValve)
		add("QT01", "气体检测", "H2S检测仪", 0, false, mkInst)
		if s.Kind != "rain" {
			add("PLC1", "控制柜", "PLC控制柜", 0, true, []string{"西门子", "施耐德", "罗克韦尔"})
		}
	}
	if err := tx.CreateInBatches(&sdev, 500).Error; err != nil {
		return err
	}
	// 排水户
	inds := []struct {
		n, lv string
		w     float64
		flow  float64
	}{{"餐饮", "一般", 0.30, 8}, {"小区", "一般", 0.25, 300}, {"洗车", "一般", 0.08, 15}, {"汽修", "一般", 0.06, 6}, {"医疗", "重点", 0.04, 120},
		{"工业", "重点", 0.10, 450}, {"学校", "一般", 0.04, 180}, {"农贸市场", "重点", 0.03, 60}, {"宾馆", "一般", 0.05, 90}, {"商场", "一般", 0.05, 150}}
	pick := func() int {
		x, acc := r.Float64(), 0.0
		for i, d := range inds {
			acc += d.w
			if x < acc {
				return i
			}
		}
		return 0
	}
	var hh []model.Household
	nh := int(1550 * scale)
	for k := 0; k < nh; k++ {
		m := c.mh[r.Intn(wsCount)]
		if len(wsLeaves) > 0 && r.Float64() < 0.4 {
			m = c.mh[wsLeaves[r.Intn(len(wsLeaves))]]
		}
		d := inds[pick()]
		per, to := "有效", time.Now().AddDate(0, r.Intn(48), 0)
		switch x := r.Float64(); {
		case x < 0.07:
			per, to = "过期", time.Now().AddDate(0, -1-r.Intn(18), 0)
		case x < 0.15:
			per, to = "临期", time.Now().AddDate(0, 0, 5+r.Intn(55))
		case x < 0.2:
			per = "未办"
		}
		risk := "低"
		if d.lv == "重点" || per == "过期" || per == "未办" {
			risk = "中"
			if r.Float64() < 0.35 {
				risk = "高"
			}
		}
		h := model.Household{PlantID: pl.ID, ZoneID: m.ZoneID, ManholeID: m.ID, Code: fmt.Sprintf("%s-PS%05d", pc, k+1),
			Name:     fmt.Sprintf("%s%s%s", short(m.Road), []string{"一号", "二号", "东方", "金盛", "华润", "新城", "博雅", "永和", "鑫源", "恒通", "天成", "汇德"}[r.Intn(12)], hhSuffix(d.n)),
			Industry: d.n, Level: d.lv, Permit: per, DailyFlow: round2(d.flow * (0.4 + r.Float64()*1.4)), Risk: risk,
			Lng: m.Lng + (r.Float64()-0.5)*80/mPerLng, Lat: m.Lat + (r.Float64()-0.5)*80/mPerLat}
		if per != "未办" {
			h.PermitTo = &to
		}
		hh = append(hh, h)
	}
	if err := tx.CreateInBatches(&hh, 1000).Error; err != nil {
		return err
	}
	return genMonitors(tx, pl, c, outs, stations, hh, r)
}

func hhSuffix(ind string) string {
	return map[string]string{"餐饮": "餐厅", "小区": "花园", "洗车": "洗车店", "汽修": "汽修厂", "医疗": "医院", "工业": "精密制造有限公司",
		"学校": "实验学校", "农贸市场": "农贸市场", "宾馆": "酒店", "商场": "广场"}[ind]
}

// genMonitors 在线监测点及 7 天小时级读数
func genMonitors(tx *gorm.DB, pl model.Plant, c *netCtx, outs []model.Outfall, st []model.PumpStation, hh []model.Household, r *rand.Rand) error {
	pc := fmt.Sprintf("P%02d", pl.ID)
	var pts []model.MonitorPoint
	add := func(kind, target string, tid uint, name, unit string, lim, lng, lat float64) {
		pts = append(pts, model.MonitorPoint{PlantID: pl.ID, Code: fmt.Sprintf("%s-JC%04d", pc, len(pts)+1), Name: name, Kind: kind, Target: target,
			TargetID: tid, Unit: unit, Limit: lim, Lng: lng, Lat: lat, Online: r.Float64() > 0.06})
	}
	scale := pl.Capacity / 10
	for k := 0; k < int(70*scale); k++ {
		m := c.mh[r.Intn(len(c.mh))]
		add("level", "manhole", m.ID, m.Road+"检查井液位", "m", round2(m.Depth*0.8), m.Lng, m.Lat)
	}
	for k := 0; k < int(18*scale); k++ {
		m := c.mh[r.Intn(len(c.mh)/3)]
		add("flow", "manhole", m.ID, m.Road+"管道流量", "m³/h", 0, m.Lng, m.Lat)
	}
	for _, s := range st {
		add("level", "pump", s.ID, s.Name+"前池液位", "m", 4.2, s.Lng, s.Lat)
		if r.Float64() < 0.4 {
			add("gas", "pump", s.ID, s.Name+"H2S浓度", "ppm", 10, s.Lng, s.Lat)
		}
	}
	for _, o := range outs {
		if o.Kind != "rain" || r.Float64() < 0.2 {
			add("quality", "outfall", o.ID, o.River+"排口COD", "mg/L", 40, o.Lng, o.Lat)
		}
	}
	for _, h := range hh {
		if h.Level == "重点" && r.Float64() < 0.5 {
			add("quality", "household", h.ID, h.Name+"出口COD", "mg/L", 500, h.Lng, h.Lat)
		}
	}
	for k := 0; k < 4+int(scale*2); k++ {
		z := c.zones[k%len(c.zones)]
		add("rain", "river", z.ID, z.Name+"雨量站", "mm/h", 0, z.Lng, z.Lat)
	}
	if err := tx.CreateInBatches(&pts, 500).Error; err != nil {
		return err
	}
	// 读数：雨量驱动液位/流量；部分点位制造超限，供预警演示
	end := time.Now().Truncate(time.Hour)
	const hours = 7 * 24
	rain := make([]float64, hours)
	for i := range rain {
		if i > 60 && i < 72 {
			rain[i] = math.Max(0, 6+r.NormFloat64()*4) // 一场降雨
		} else if r.Float64() < 0.03 {
			rain[i] = r.Float64() * 2
		}
	}
	var buf []model.MonitorReading
	for pi := range pts {
		p := &pts[pi]
		hot := r.Float64() < 0.04
		base := map[string]float64{"level": 1.2 + r.Float64(), "flow": 200 + r.Float64()*1500, "quality": 0, "gas": 1 + r.Float64()*2}[p.Kind]
		if p.Kind == "quality" {
			base = p.Limit * (0.3 + r.Float64()*0.35)
		}
		var v float64
		for i := 0; i < hours; i++ {
			ts := end.Add(-time.Duration(hours-i) * time.Hour)
			diur := 1 + 0.18*math.Sin(float64(ts.Hour()-9)/24*2*math.Pi)
			acc := 0.0
			for j := i; j >= 0 && j > i-6; j-- {
				acc += rain[j] * float64(6-(i-j)) / 6
			}
			switch p.Kind {
			case "rain":
				v = round2(rain[i] * (0.8 + r.Float64()*0.4))
			case "level":
				v = round2(base*diur + acc*0.12 + r.NormFloat64()*0.05)
			case "flow":
				v = round2(base*diur*(1+acc*0.05) + r.NormFloat64()*base*0.03)
			case "quality":
				v = round2(base*diur + r.NormFloat64()*base*0.08)
				if hot && i > hours-20 {
					v = round2(p.Limit * (1.05 + r.Float64()*0.5))
				}
			case "gas":
				v = round2(math.Max(0, base+r.NormFloat64()*0.6))
				if hot && i > hours-10 {
					v = round2(p.Limit * (1.1 + r.Float64()))
				}
			}
			if !p.Online && i > hours-30 {
				continue // 离线：最近无数据
			}
			buf = append(buf, model.MonitorReading{PointID: p.ID, TS: ts, Value: v})
		}
		p.Last = v
	}
	if err := tx.CreateInBatches(&buf, 2000).Error; err != nil {
		return err
	}
	for _, p := range pts {
		if err := tx.Model(&model.MonitorPoint{}).Where("id = ?", p.ID).Update("last", p.Last).Error; err != nil {
			return err
		}
	}
	return nil
}

// genRural 农村污水设施：分布在各厂外围乡镇
func genRural(tx *gorm.DB, pls []model.Plant, r *rand.Rand) error {
	towns := []string{"东山镇", "金庭镇", "光福镇", "临湖镇", "甪直镇", "胜浦街道", "阳澄湖镇", "望亭镇", "黄埭镇", "渭塘镇", "北桥街道", "通安镇",
		"东渚街道", "同里镇", "黎里镇", "震泽镇", "七都镇", "桃源镇", "平望镇", "盛泽镇", "横泾街道", "越溪街道", "唯亭街道"}
	procs := []string{"A/O+人工湿地", "MBR一体化", "生物接触氧化", "A²/O一体化", "生物滤池", "SBR一体化"}
	var out []model.RuralStation
	for k := 0; k < 1200; k++ {
		pl := pls[r.Intn(len(pls))]
		var ps plantSeed
		for _, x := range plants {
			if x.name == pl.Name {
				ps = x
			}
		}
		a, d := r.Float64()*2*math.Pi, 9000+r.Float64()*16000
		cap := []float64{5, 10, 20, 30, 50, 100, 200}[r.Intn(7)]
		st := "running"
		if x := r.Float64(); x < 0.05 {
			st = "offline"
		} else if x < 0.09 {
			st = "fault"
		}
		town := towns[r.Intn(len(towns))]
		out = append(out, model.RuralStation{PlantID: pl.ID, Code: fmt.Sprintf("NW%05d", k+1), Name: fmt.Sprintf("%s%s村%d组站", short(town),
			[]string{"东", "西", "南", "北", "新", "长", "庙", "湖", "港", "桥"}[r.Intn(10)], 1+r.Intn(12)), Town: town, Process: procs[r.Intn(len(procs))],
			Capacity: cap, Households: int(cap * (2 + r.Float64()*2)), Lng: ps.lng + math.Cos(a)*d/mPerLng, Lat: ps.lat + math.Sin(a)*d/mPerLat,
			Status: st, LoadRate: round2(35 + r.Float64()*70), Compliant: r.Float64() > 0.08})
	}
	if err := tx.CreateInBatches(&out, 500).Error; err != nil {
		return err
	}
	var dev []model.Device
	for _, s := range out {
		for _, d := range []struct {
			c, cat, n string
			kw        float64
		}{{"SB01", "水泵", "提升泵", 1.5}, {"SB02", "水泵", "备用提升泵", 1.5}, {"FJ01", "风机", "曝气风机", 2.2}, {"YB01", "仪表", "出水在线监测", 0}} {
			h := 65 + r.Float64()*34
			st := "running"
			if s.Status != "running" || h < 70 {
				st = "fault"
			}
			dev = append(dev, model.Device{PlantID: s.PlantID, StationID: s.ID, StationType: "rural", Code: s.Code + "-" + d.c, Name: s.Name + d.n,
				Category: d.cat, PowerKW: d.kw, InstallYear: 2016 + r.Intn(10), Status: st, Health: round2(h), RunHours: float64(3000 + r.Intn(40000))})
		}
	}
	return tx.CreateInBatches(&dev, 1000).Error
}

// short 去掉“路/街/大道/镇/街道/厂”等后缀，用于拼接演示名称
func short(x string) string {
	for _, suf := range []string{"大道", "街道", "路", "街", "镇", "厂"} {
		if strings.HasSuffix(x, suf) {
			return strings.TrimSuffix(x, suf)
		}
	}
	return x
}
