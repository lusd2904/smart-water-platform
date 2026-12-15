package handler

// T27-37 only reads existing tables. Registration deliberately runs no migration
// or seed; missing dependencies are reported rather than installed by a GET.
import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(t27HealthRoutes)
}

func t27HealthRoutes(h *H, a *gin.RouterGroup) {
	a.GET("/t27/data/quality-audit", h.t27QualityAudit)
}

type t27Topology struct {
	Total        int     `json:"total"`
	WithRoad     int     `json:"withRoad"`
	RoadRate     float64 `json:"roadRate"`
	Isolated     int     `json:"suspectedIsolated"`
	IsolatedRate float64 `json:"suspectedIsolatedRate"`
	Missing      int     `json:"missingAssociation"`
	MissingRate  float64 `json:"missingAssociationRate"`
	Suspect      int     `json:"suspected"`
	SuspectRate  float64 `json:"suspectedRate"`
	RoadBasis    string  `json:"roadBasis"`
}

func (v *t27Topology) add(road, isolated, missing bool) {
	v.Total++
	if road {
		v.WithRoad++
	}
	if isolated {
		v.Isolated++
	}
	if missing {
		v.Missing++
	}
	if isolated || missing {
		v.Suspect++
	}
	v.RoadRate = iotRate(int64(v.WithRoad), int64(v.Total), true)
	v.IsolatedRate = iotRate(int64(v.Isolated), int64(v.Total), true)
	v.MissingRate = iotRate(int64(v.Missing), int64(v.Total), true)
	v.SuspectRate = iotRate(int64(v.Suspect), int64(v.Total), true)
}

type t27Sensors struct {
	Devices          int     `json:"devices"`
	Online           int     `json:"online"`
	OnlineRate       float64 `json:"onlineRate"`
	LatestSamples    int     `json:"latestSamples"`
	NormalSamples    int     `json:"normalSamples"`
	NormalRate       float64 `json:"normalRate"`
	UnknownSamples   int     `json:"unknownSamples"`
	CompleteBindings int     `json:"completeBindings"`
	BindingRate      float64 `json:"bindingRate"`
}

type t27Trust struct {
	Sector            string  `json:"sector"`
	Name              string  `json:"name"`
	Total             int     `json:"total"`
	Measured          int     `json:"measured"`
	EstimatedDemo     int     `json:"estimatedDemo"`
	MeasuredRate      float64 `json:"measuredRate"`
	EstimatedDemoRate float64 `json:"estimatedDemoRate"`
}

type t27HealthResult struct {
	Source        string                 `json:"source"`
	Summary       map[string]any         `json:"summary"`
	Checks        []map[string]any       `json:"checks"`
	Issues        []map[string]any       `json:"issues"`
	AsOf          time.Time              `json:"asOf"`
	Topology      map[string]t27Topology `json:"topology"`
	Sensors       t27Sensors             `json:"sensors"`
	Trust         []t27Trust             `json:"trust"`
	MissingTables []string               `json:"missingTables"`
	Notes         []string               `json:"notes"`
}

type t27Asset struct {
	ID      uint
	PlantID uint
	Code    string
	Name    string
	Sector  string `gorm:"-"`
}

type t27Catalog struct {
	target, table, sector string
	org                   bool
}

// The denominator is monitored business objects, deduplicated by type and ID,
// not a mixture of historical reading counts and static inventory row counts.
var t27HealthCatalog = []t27Catalog{
	{"plant", "plants", "wwtp", false},
	{"plant_device", "devices", "wwtp", false},
	{"plant_unit", "process_units", "wwtp", false},
	{"pump", "pump_stations", "drainage", false},
	{"manhole", "manholes", "drainage", false},
	{"pipe", "pipe_segments", "drainage", false},
	{"outfall", "outfalls", "drainage", false},
	{"household", "households", "drainage", false},
	{"rural", "rural_stations", "drainage", false},
	{"waterlog", "dr_waterlog_points", "drainage", false},
	{"river", "dr_river_sections", "drainage", false},
	{"sup_source", "sup_sources", "supply", true},
	{"sup_plant", "sup_plants", "supply", true},
	{"sup_dma", "sup_dmas", "supply", true},
	{"sup_pipe", "sup_pipes", "supply", true},
	{"sup_pumphouse", "sup_pumphouses", "supply", true},
	{"sup_quality", "sup_quality_points", "supply", true},
	{"sup_rural", "sup_rural_stations", "rural", true},
	{"hyd_station", "hyd_stations", "hydro", true},
	{"hyd_reservoir", "hyd_reservoirs", "hydro", true},
	{"hyd_gate", "hyd_gates", "hydro", true},
	{"hyd_levee", "hyd_levees", "hydro", true},
}

type t27HealthReader struct {
	db       *gorm.DB
	ids      []uint
	path     string
	tables   map[string]bool
	qColumns map[string]bool
	missing  []string
	err      error
}

func (r *t27HealthReader) has(table string) bool {
	if v, ok := r.tables[table]; ok {
		return v
	}
	v := r.db.Migrator().HasTable(table)
	r.tables[table] = v
	if !v {
		r.missing = append(r.missing, table)
	}
	return v
}

func (r *t27HealthReader) read(table string, org bool, dest any) {
	if !r.has(table) || r.err != nil || len(r.ids) == 0 {
		return
	}
	q := r.db.Table(table).Where("plant_id IN ?", r.ids)
	if table == "plants" {
		q = r.db.Table(table).Where("id IN ?", r.ids)
	}
	if org {
		q = q.Where("org_path LIKE ?", r.path+"%")
	}
	r.err = q.Find(dest).Error
}

// Restrict PlantIDs using the organization tree even for legacy tables without
// org_path. Missing organization metadata denies access instead of widening it.
func (r *t27HealthReader) scope(sc *mw.Scope) {
	if len(sc.PlantIDs) == 0 || !t27OrgPath(sc.Org.Path) {
		return
	}
	r.path = sc.Org.Path
	if !r.has("plants") || !r.has("orgs") {
		return
	}
	r.err = r.db.Table("plants").Select("plants.id").
		Joins("JOIN orgs ON orgs.id = plants.org_id").
		Where("plants.id IN ? AND orgs.path LIKE ?", sc.PlantIDs, r.path+"%").
		Order("plants.id").Pluck("plants.id", &r.ids).Error
}

func t27OrgPath(path string) bool {
	if !strings.HasPrefix(path, "/") || !strings.HasSuffix(path, "/") || len(path) < 3 {
		return false
	}
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		if _, err := strconv.ParseUint(part, 10, 64); err != nil || part == "0" {
			return false
		}
	}
	return !strings.Contains(path, "//")
}

func t27Key(kind string, id uint) string { return fmt.Sprintf("%s:%d", kind, id) }

func t27Road(s string) bool {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "-", "--", "未知", "无", "未命名", "未知道路", "无名路", "未命名道路", "null", "n/a":
		return false
	}
	return true
}

func (h *H) t27QualityAudit(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusServiceUnavailable, "体检数据库不可用")
		return
	}
	// Query filters may narrow the authenticated scope, but may never broaden it.
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || !t27HealthHasPlant(sc.PlantIDs, uint(id)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
	}
	if raw := c.Query("orgId"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		var org model.Org
		if err != nil || id == 0 || sc.Org.ID == 0 || !t27OrgPath(sc.Org.Path) || h.DB.First(&org, uint(id)).Error != nil ||
			!t27OrgPath(org.Path) || !strings.HasPrefix(org.Path, sc.Org.Path) {
			resp.Fail(c, http.StatusForbidden, "无权访问该组织")
			return
		}
	}
	if raw := c.GetHeader("X-Org-ID"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || sc.Org.ID == 0 || uint(id) != sc.Org.ID {
			resp.Fail(c, http.StatusForbidden, "无权访问该组织")
			return
		}
	}
	r := &t27HealthReader{db: h.DB.WithContext(c.Request.Context()), tables: map[string]bool{}, missing: []string{}}
	r.scope(mw.Get(c))
	if raw := c.Query("plantId"); raw != "" {
		id, _ := strconv.ParseUint(raw, 10, 64) // validated above
		if !t27HealthHasPlant(r.ids, uint(id)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
			return
		}
		r.ids = []uint{uint(id)}
	}
	out := t27HealthResult{Source: "T27业务库实测数据与接入健康状态；模拟器或演示数据无法据此识别为真实现场数据", AsOf: time.Now(), Topology: map[string]t27Topology{}, Trust: []t27Trust{}, Notes: []string{
		"所有比例单位为%，分母为0时返回0；缺表不建表、不补种子，查询错误返回失败。",
		"疑似孤立指同厂站管段两端均无其他管段连接；缺失关联含空端点、自环及关联对象缺失，suspected为二者并集，属于筛查线索。",
		"在线率=online且last_seen在产品最短采集周期的3倍内的设备/设备总数，缺省周期60秒。",
		"正常率=每个有效绑定属性的最新读数中q=N（入库q=0）的条数/有质量码的最新属性数；不以旧正常值覆盖最新异常值，缺报或无q列计unknownSamples。",
		"绑定完整率=全部产品属性均有同厂站有效目标绑定的设备/设备总数，自检公共产品不计；无产品属性视为不完整。",
		"可信度按监测业务对象去重；存在有效绑定且30分钟内最新正常读数的对象计实测接入，其余归推算/演示；这是接入覆盖口径，IoT模拟器也能产生读数，不证明真实现场来源。农水指农村供水，农污归排水。",
	}}
	assets := map[string]t27Asset{}
	for _, spec := range t27HealthCatalog {
		var rows []t27Asset
		r.read(spec.table, spec.org, &rows)
		for _, row := range rows {
			if spec.table == "plants" {
				row.PlantID = row.ID
			}
			row.Sector = spec.sector
			assets[t27Key(spec.target, row.ID)] = row
		}
	}
	out.Topology["supply"], out.Topology["drainage"] = r.topology(assets)
	measured := r.sensors(&out, assets)
	for _, sector := range []struct{ key, name string }{{"supply", "供水"}, {"drainage", "排水"}, {"wwtp", "污水"}, {"hydro", "水利"}, {"rural", "农水"}} {
		v := t27Trust{Sector: sector.key, Name: sector.name}
		for key, a := range assets {
			if a.Sector == sector.key {
				v.Total++
				if measured[key] {
					v.Measured++
				}
			}
		}
		v.EstimatedDemo = v.Total - v.Measured
		v.MeasuredRate = iotRate(int64(v.Measured), int64(v.Total), true)
		v.EstimatedDemoRate = iotRate(int64(v.EstimatedDemo), int64(v.Total), true)
		out.Trust = append(out.Trust, v)
	}
	if r.err != nil {
		resp.Fail(c, http.StatusInternalServerError, "健康体检查询失败")
		return
	}
	out.MissingTables = r.missing
	out.Summary = map[string]any{"devices": out.Sensors.Devices, "online": out.Sensors.Online, "assets": len(assets), "measuredAssets": len(measured), "estimatedDemoAssets": len(assets) - len(measured)}
	out.Checks = []map[string]any{
		{"name": "sensor_online", "status": "measured", "value": out.Sensors.Online, "total": out.Sensors.Devices, "basis": "设备在线字段及最近上报时间实测"},
		{"name": "sensor_quality", "status": "measured", "value": out.Sensors.NormalSamples, "total": out.Sensors.LatestSamples, "basis": "最新读数质量码实测；缺失质量码计入unknownSamples"},
		{"name": "asset_trust", "status": "estimated_or_connected", "value": len(measured), "total": len(assets), "basis": "有效绑定与30分钟内最新正常读数的接入覆盖估算，不代表现场来源真实性"},
	}
	out.Issues = []map[string]any{}
	if len(r.missing) > 0 {
		out.Issues = append(out.Issues, map[string]any{"code": "missing_tables", "severity": "warning", "tables": r.missing, "message": "依赖表缺失，相关指标可能不完整"})
	}
	resp.OK(c, out)
}

func t27HealthHasPlant(ids []uint, target uint) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func (r *t27HealthReader) topology(assets map[string]t27Asset) (t27Topology, t27Topology) {
	sup := t27Topology{RoadBasis: "sup_pipes.name含路/街/巷，缺少独立road列时为名称推断"}
	drain := t27Topology{RoadBasis: "pipe_segments.road非空且非占位名"}
	var pipes []SupPipe
	r.read("sup_pipes", true, &pipes)
	degree := map[string]int{}
	for _, p := range pipes {
		for _, node := range []string{p.FromNode, p.ToNode} {
			if strings.TrimSpace(node) != "" {
				degree[t27Key(strings.TrimSpace(node), p.PlantID)]++
			}
		}
	}
	for _, p := range pipes {
		a, b := strings.TrimSpace(p.FromNode), strings.TrimSpace(p.ToNode)
		missing := a == "" || b == "" || a == b || assets[t27Key("sup_plant", p.SupPlantID)].PlantID != p.PlantID || assets[t27Key("sup_dma", p.DmaID)].PlantID != p.PlantID
		isolated := a != "" && b != "" && a != b && degree[t27Key(a, p.PlantID)] == 1 && degree[t27Key(b, p.PlantID)] == 1
		road := t27Road(p.Name) && strings.ContainsAny(p.Name, "路街巷")
		sup.add(road, isolated, missing)
	}
	var segments []model.PipeSegment
	var holes []model.Manhole
	var zones []model.DrainZone
	r.read("pipe_segments", false, &segments)
	r.read("manholes", false, &holes)
	r.read("drain_zones", false, &zones)
	holeOf, zoneOf := map[uint]model.Manhole{}, map[uint]uint{}
	for _, v := range holes {
		holeOf[v.ID] = v
	}
	for _, v := range zones {
		zoneOf[v.ID] = v.PlantID
	}
	degree = map[string]int{}
	for _, p := range segments {
		for _, node := range []uint{p.UpID, p.DownID} {
			if node != 0 {
				degree[t27Key(t27Key("node", node), p.PlantID)]++
			}
		}
	}
	for _, p := range segments {
		u, d := holeOf[p.UpID], holeOf[p.DownID]
		missing := p.UpID == 0 || p.DownID == 0 || p.UpID == p.DownID || u.PlantID != p.PlantID || d.PlantID != p.PlantID || zoneOf[p.ZoneID] != p.PlantID || u.ZoneID != p.ZoneID || d.ZoneID != p.ZoneID
		isolated := p.UpID != 0 && p.DownID != 0 && p.UpID != p.DownID && degree[t27Key(t27Key("node", p.UpID), p.PlantID)] == 1 && degree[t27Key(t27Key("node", p.DownID), p.PlantID)] == 1
		drain.add(t27Road(p.Road), isolated, missing)
	}
	return sup, drain
}

type t27Latest struct {
	ID uint
	TS time.Time
	Q  *int8
}

func (r *t27HealthReader) latest(b IotBind) t27Latest {
	var v t27Latest
	table, cond := "monitor_readings", "point_id = ?"
	args := []any{b.TargetID}
	if b.Target == "device" {
		table, cond = "device_readings", "device_id = ? AND code = ?"
		args = append(args, b.TargetCode)
	}
	if b.Target == "metric" || !r.has(table) || r.err != nil {
		return v
	}
	if r.qColumns == nil {
		r.qColumns = map[string]bool{}
	}
	hasQ, checked := r.qColumns[table]
	if !checked {
		hasQ = r.db.Migrator().HasColumn(table, "q")
		r.qColumns[table] = hasQ
	}
	if !hasQ {
		return v
	}
	r.err = r.db.Table(table).Select("id, ts, q").Where(cond, args...).Order("ts DESC, id DESC").Limit(1).Find(&v).Error
	return v
}

func (r *t27HealthReader) sensors(out *t27HealthResult, assets map[string]t27Asset) map[string]bool {
	measured := map[string]bool{}
	var devs []IotDevice
	if r.has("iot_device") && len(r.ids) > 0 && r.err == nil {
		r.err = r.db.Model(&IotDevice{}).Omit("SecretHash").Where("plant_id IN ?", r.ids).Find(&devs).Error
	}
	var points []model.MonitorPoint
	r.read("monitor_points", false, &points)
	pointOf := map[uint]model.MonitorPoint{}
	for _, p := range points {
		pointOf[p.ID] = p
	}
	var props []IotProperty
	if r.has("iot_property") && r.err == nil {
		r.err = r.db.Find(&props).Error
	}
	propOf := map[string]map[string]int{}
	for _, p := range props {
		if p.ProductKey == "device_selfcheck" {
			continue
		}
		if propOf[p.ProductKey] == nil {
			propOf[p.ProductKey] = map[string]int{}
		}
		propOf[p.ProductKey][p.Code] = p.SampleSec
	}
	codes := make([]string, 0, len(devs))
	for _, d := range devs {
		codes = append(codes, d.IotCode)
	}
	var binds []IotBind
	if r.has("iot_bind") && len(codes) > 0 && r.err == nil {
		r.err = r.db.Where("iot_code IN ?", codes).Find(&binds).Error
	}
	bindOf := map[string][]IotBind{}
	for _, b := range binds {
		bindOf[b.IotCode] = append(bindOf[b.IotCode], b)
	}
	latest := map[string]t27Latest{}
	for _, d := range devs {
		out.Sensors.Devices++
		sec := 0
		for _, s := range propOf[d.ProductKey] {
			if s > 0 && (sec == 0 || s < sec) {
				sec = s
			}
		}
		if iotDeviceOnline(d, sec, out.AsOf) && !d.LastSeen.After(out.AsOf) {
			out.Sensors.Online++
		}
		bound := map[string]bool{}
		samples := map[string]t27Latest{}
		for _, b := range bindOf[d.IotCode] {
			if _, ok := propOf[d.ProductKey][b.PropCode]; !ok || b.ProductKey != d.ProductKey || b.TargetID == 0 || strings.TrimSpace(b.TargetCode) == "" {
				continue
			}
			valid := false
			switch b.Target {
			case "monitor":
				p := pointOf[b.TargetID]
				valid = p.ID != 0 && p.PlantID == d.PlantID && p.Code == b.TargetCode
			case "device":
				a := assets[t27Key("plant_device", b.TargetID)]
				valid = a.ID != 0 && a.PlantID == d.PlantID
			case "metric":
				valid = b.TargetID == d.PlantID && (b.Agg == "avg" || b.Agg == "sum" || b.Agg == "last" || b.Agg == "integral")
			}
			if !valid {
				continue
			}
			bound[b.PropCode] = true
			key := t27Key(b.Target+":"+b.TargetCode, b.TargetID)
			v, ok := latest[key]
			if !ok {
				v = r.latest(b)
				latest[key] = v
			}
			old := samples[b.PropCode]
			if v.TS.After(old.TS) || (v.TS.Equal(old.TS) && v.ID > old.ID) {
				samples[b.PropCode] = v
			}
		}
		if len(propOf[d.ProductKey]) > 0 && len(bound) == len(propOf[d.ProductKey]) {
			out.Sensors.CompleteBindings++
		}
		for prop := range propOf[d.ProductKey] {
			v := samples[prop]
			if v.Q == nil || v.TS.IsZero() || v.TS.After(out.AsOf) {
				out.Sensors.UnknownSamples++
				continue
			}
			out.Sensors.LatestSamples++
			if *v.Q != iotQOK {
				continue
			}
			out.Sensors.NormalSamples++
			key := t27Key(d.TargetType, d.TargetID)
			if a, ok := assets[key]; ok && a.PlantID == d.PlantID && out.AsOf.Sub(v.TS) <= 30*time.Minute {
				measured[key] = true
			}
		}
	}
	out.Sensors.OnlineRate = iotRate(int64(out.Sensors.Online), int64(out.Sensors.Devices), true)
	out.Sensors.NormalRate = iotRate(int64(out.Sensors.NormalSamples), int64(out.Sensors.LatestSamples), true)
	out.Sensors.BindingRate = iotRate(int64(out.Sensors.CompleteBindings), int64(out.Sensors.Devices), true)
	return measured
}
