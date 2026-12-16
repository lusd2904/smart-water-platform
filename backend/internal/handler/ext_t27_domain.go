package handler

// T27 read-only engineering views. No migration, seeding or persistence occurs here.
import (
	"math"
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

func init() { AddRoutes(t27DomainRoutes) }

func t27DomainRoutes(h *H, a *gin.RouterGroup) {
	g := a.Group("/t27/domain")
	g.GET("/water-balance", h.t27WaterBalance)
	g.GET("/outfall-trace", h.t27OutfallTrace)
	g.GET("/pump-qh", h.t27PumpQH)
	g.GET("/wwtp-pid", h.t27WWTPPID)
}

// A nil value is missing, never a measured zero. Source describes provenance,
// including metric_points, whose unqualified rows are seeded demo data.
type t27Value struct {
	Value  *float64 `json:"value"`
	Unit   string   `json:"unit"`
	Source string   `json:"source"`
	Basis  string   `json:"basis"`
}

func t27Number(v float64, unit, source, basis string) t27Value {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return t27Missing(unit)
	}
	v = math.Round(v*10000) / 10000
	return t27Value{Value: &v, Unit: unit, Source: source, Basis: basis}
}
func t27Missing(unit string) t27Value {
	return t27Value{Unit: unit, Source: "demo", Basis: "无可用读数"}
}
func t27Has(db *gorm.DB, table any) bool { return db != nil && db.Migrator().HasTable(table) }
func t27Combined(a, b string) string {
	if a == "demo" || b == "demo" {
		return "demo"
	}
	if a == "estimated" || b == "estimated" {
		return "estimated"
	}
	return "real"
}
func t27Add(a, b t27Value) t27Value {
	if a.Value == nil && b.Value == nil {
		return t27Missing(a.Unit)
	}
	if a.Value == nil {
		return b
	}
	if b.Value == nil {
		return a
	}
	return t27Number(*a.Value+*b.Value, a.Unit, t27Combined(a.Source, b.Source), a.Basis)
}
func t27ID(c *gin.Context, key string) (uint, bool) {
	id, err := strconv.ParseUint(c.Query(key), 10, 32)
	if err != nil || id == 0 {
		resp.Fail(c, http.StatusBadRequest, key+" 参数错误")
		return 0, false
	}
	return uint(id), true
}
func t27Allowed(ids []uint, id uint) bool {
	for _, v := range ids {
		if id == v {
			return true
		}
	}
	return false
}

// Reject caller supplied scope overrides unless they stay inside the authenticated scope.
func t27ScopeRequestAllowed(c *gin.Context, db *gorm.DB) bool {
	sc := mw.Get(c)
	if raw := c.GetHeader("X-Org-ID"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || uint(id) != sc.Org.ID {
			resp.Fail(c, http.StatusForbidden, "无权访问该组织")
			return false
		}
	}
	for _, key := range []string{"orgId", "regionId", "plantId"} {
		raw := c.Query(key)
		if raw == "" {
			continue
		}
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, http.StatusBadRequest, key+" 参数错误")
			return false
		}
		if key == "plantId" && !t27Allowed(sc.PlantIDs, uint(id)) {
			resp.Fail(c, http.StatusNotFound, "厂站不存在或无权访问")
			return false
		}
		if key == "orgId" || key == "regionId" {
			var org model.Org
			if db.Where("id = ?", id).Take(&org).Error != nil || !strings.HasPrefix(org.Path, sc.Org.Path) {
				resp.Fail(c, http.StatusNotFound, "组织不存在或无权访问")
				return false
			}
		}
	}
	return true
}

// Require both a nonempty plant scope and a canonical, authorized org prefix.
// This also prevents empty paths or SQL LIKE wildcard characters broadening access.
func t27SupplyScope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	path := sc.Org.Path
	valid := len(sc.PlantIDs) > 0 && len(path) > 1 && strings.HasPrefix(path, "/") && strings.HasSuffix(path, "/")
	for _, r := range path {
		if r != '/' && (r < '0' || r > '9') {
			valid = false
		}
	}
	if sc.RootPath != "" && !strings.HasPrefix(path, sc.RootPath) {
		valid = false
	}
	return func(db *gorm.DB) *gorm.DB {
		if !valid {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ? AND org_path LIKE ?", sc.PlantIDs, path+"%")
	}
}

// Current schema uses outfalls/pump_stations; prefer the domain-specific table
// when deployed. Identifiers come only from these fixed strings, never queries.
func t27Table(db *gorm.DB, preferred, fallback string) string {
	if t27Has(db, preferred) {
		return preferred
	}
	if t27Has(db, fallback) {
		return fallback
	}
	return ""
}

// Volumes are interval m³ sums for the last 24h; concentrations use latest
// samples, so adding hours of COD or NH3 cannot inflate removal efficiency.
func t27Metrics(db *gorm.DB, ids []uint, now time.Time) map[uint]map[string]t27Value {
	out := map[uint]map[string]t27Value{}
	if len(ids) == 0 || !t27Has(db, &model.MetricPoint{}) {
		return out
	}
	var rows []struct {
		model.MetricPoint
		Source string
	}
	selectSQL := "id, plant_id, code, ts, value"
	if db.Migrator().HasColumn(&model.MetricPoint{}, "source") {
		selectSQL += ", source"
	}
	codes := []string{"inflow", "treated", "effluent", "outflow", "reuse", "cod_in", "cod_out", "nh3_in", "nh3_out"}
	if db.Model(&model.MetricPoint{}).Select(selectSQL).Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts <= ?", ids, codes, now.Add(-24*time.Hour), now).Order("ts ASC, id ASC").Find(&rows).Error != nil {
		return out
	}
	for _, r := range rows {
		if r.Value < 0 || math.IsNaN(r.Value) || math.IsInf(r.Value, 0) {
			continue
		}
		source := r.Source
		if source != "real" && source != "estimated" {
			source = "demo"
		}
		unit := "m³/d"
		quality := strings.HasPrefix(r.Code, "cod_") || strings.HasPrefix(r.Code, "nh3_")
		if quality {
			unit = "mg/L"
		}
		v := t27Number(r.Value, unit, source, "metric_points: "+r.Code)
		if out[r.PlantID] == nil {
			out[r.PlantID] = map[string]t27Value{}
		}
		if quality {
			out[r.PlantID][r.Code] = v
		} else {
			out[r.PlantID][r.Code] = t27Add(out[r.PlantID][r.Code], v)
		}
	}
	return out
}

func (h *H) t27WaterBalance(c *gin.Context) {
	if !t27ScopeRequestAllowed(c, h.DB) {
		return
	}
	ids := mw.Get(c).PlantIDs
	now := time.Now()
	scope := t27SupplyScope(c)
	// 支持在已授权范围内按 regionId / orgId / plantId 收窄水量平衡汇总口径
	if regionRaw := strings.TrimSpace(c.Query("regionId")); regionRaw != "" || strings.TrimSpace(c.Query("orgId")) != "" {
		raw := regionRaw
		if raw == "" {
			raw = strings.TrimSpace(c.Query("orgId"))
		}
		if orgID, err := strconv.ParseUint(raw, 10, 32); err == nil && orgID > 0 {
			var targetOrg model.Org
			if h.DB.Where("id = ?", uint(orgID)).Take(&targetOrg).Error == nil && strings.HasPrefix(targetOrg.Path, mw.Get(c).Org.Path) {
				var subOrgs []model.Org
				h.DB.Select("id").Where("path LIKE ?", targetOrg.Path+"%").Find(&subOrgs)
				orgSet := make([]uint, 0, len(subOrgs))
				for _, o := range subOrgs {
					orgSet = append(orgSet, o.ID)
				}
				if len(orgSet) > 0 && len(ids) > 0 && t27Has(h.DB, &model.Plant{}) {
					var scopedPlants []model.Plant
					h.DB.Select("id").Where("id IN ? AND org_id IN ?", ids, orgSet).Order("id").Find(&scopedPlants)
					narrow := make([]uint, 0, len(scopedPlants))
					for _, p := range scopedPlants {
						narrow = append(narrow, p.ID)
					}
					ids = narrow
				} else {
					ids = nil
				}
				targetPath := targetOrg.Path
				narrowIDs := ids
				baseScope := scope
				scope = func(db *gorm.DB) *gorm.DB {
					if len(narrowIDs) == 0 {
						return db.Where("1 = 0")
					}
					return baseScope(db).Where("plant_id IN ? AND org_path LIKE ?", narrowIDs, targetPath+"%")
				}
			}
		}
	}
	if plantRaw := strings.TrimSpace(c.Query("plantId")); plantRaw != "" {
		if pid, err := strconv.ParseUint(plantRaw, 10, 32); err == nil && pid > 0 && t27Allowed(ids, uint(pid)) {
			ids = []uint{uint(pid)}
			baseScope := scope
			scope = func(db *gorm.DB) *gorm.DB {
				return baseScope(db).Where("plant_id = ?", uint(pid))
			}
		}
	}
	supply, sales := t27Missing("m³/d"), t27Missing("m³/d")
	supplyCapacity := t27Missing("m³/d")
	var supPlants []SupPlant
	if t27Has(h.DB, &SupPlant{}) {
		h.DB.Scopes(scope).Order("id").Find(&supPlants)
	}
	for _, p := range supPlants {
		supplyCapacity = t27Add(supplyCapacity, t27Number(p.Capacity*10000, "m³/d", "real", "sup_plants.capacity；设计能力，不是实供水量"))
	}
	var dmas []SupDma
	if t27Has(h.DB, &SupDma{}) {
		h.DB.Scopes(scope).Order("id").Find(&dmas)
	}
	for _, d := range dmas {
		// DMA archive parameters have no live meter provenance. Do not call them real.
		supply = t27Add(supply, t27Number(math.Max(0, d.Legit)+math.Max(0, d.Leak)*24, "m³/d", "estimated", "sup_dmas: legit + leak × 24"))
		sales = t27Add(sales, t27Number(math.Max(0, d.Legit)*(1-math.Max(0, math.Min(1, d.Apparent))), "m³/d", "estimated", "sup_dmas: legit × (1 − apparent)"))
	}
	metrics := t27Metrics(h.DB, ids, now)
	inflow, treated, reuse, tailwater := t27Missing("m³/d"), t27Missing("m³/d"), t27Missing("m³/d"), t27Missing("m³/d")
	var plants []model.Plant
	if len(ids) > 0 && t27Has(h.DB, &model.Plant{}) {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	// Only scoped plant archives can supply a capacity fallback for missing readings.
	capacities := map[uint]float64{}
	for _, p := range plants {
		capacities[p.ID] = p.Capacity * 10000
	}
	missingPlants := []uint{}
	for _, id := range ids {
		m := metrics[id]
		in := m["inflow"]
		if in.Value == nil && capacities[id] > 0 {
			in = t27Number(capacities[id]*0.85, "m³/d", "estimated", "plants.capacity × 85%；非实测")
		}
		if in.Value == nil {
			missingPlants = append(missingPlants, id)
		}
		tr := m["treated"]
		if tr.Value == nil && in.Value != nil {
			tr = t27Number(*in.Value, "m³/d", t27Combined(in.Source, "estimated"), "以进水量估算处理量")
		}
		re := m["reuse"]
		if re.Value == nil && tr.Value != nil {
			re = t27Number(*tr.Value*0.028, "m³/d", t27Combined(tr.Source, "estimated"), "处理量 × 2.8% 假设回用率")
		}
		tail := m["effluent"]
		if tail.Value == nil {
			tail = m["outflow"]
		}
		if tail.Value == nil && tr.Value != nil && re.Value != nil {
			tail = t27Number(math.Max(0, *tr.Value-*re.Value), "m³/d", t27Combined(t27Combined(tr.Source, re.Source), "estimated"), "处理量 − 回用量；未扣厂内损耗")
		}
		inflow = t27Add(inflow, in)
		treated = t27Add(treated, tr)
		reuse = t27Add(reuse, re)
		tailwater = t27Add(tailwater, tail)
	}
	nrw, ratio, residual := t27Missing("%"), t27Missing("%"), t27Missing("m³/d")
	if supply.Value != nil && sales.Value != nil && *supply.Value > 0 {
		nrw = t27Number((*supply.Value-*sales.Value) / *supply.Value * 100, "%", t27Combined(supply.Source, sales.Source), "(供水 − 售水) / 供水")
	}
	if supply.Value != nil && inflow.Value != nil && *supply.Value > 0 {
		ratio = t27Number(*inflow.Value / *supply.Value * 100, "%", t27Combined(inflow.Source, supply.Source), "污水进水 / 供水；24小时口径，档案估算除外")
	}
	if inflow.Value != nil && tailwater.Value != nil && reuse.Value != nil {
		residual = t27Number(*inflow.Value-*tailwater.Value-*reuse.Value, "m³/d", t27Combined(t27Combined(inflow.Source, tailwater.Source), reuse.Source), "进水 − 尾水 − 回用；含厂内自用和损耗")
	}
	items := []gin.H{}
	for _, x := range []struct {
		key, name string
		v         t27Value
	}{{"supply", "总供水量", supply}, {"sales", "有效售水量", sales}, {"nonRevenuePct", "产销差率", nrw}, {"inflow", "污水进水量", inflow}, {"treated", "污水处理量", treated}, {"reuse", "再生水回用量", reuse}, {"tailwater", "尾水排江量", tailwater}, {"sewageSupplyRatioPct", "污供比", ratio}} {
		items = append(items, gin.H{"key": x.key, "name": x.name, "value": x.v.Value, "unit": x.v.Unit, "source": x.v.Source, "basis": x.v.Basis})
	}
	resp.OK(c, gin.H{"source": "estimated", "items": items, "balance": gin.H{"supply": supply, "sales": sales, "inflow": inflow, "treated": treated, "reuse": reuse, "tailwater": tailwater, "residual": residual}, "supplyCapacity": supplyCapacity, "plantCount": len(plants), "supplyPlantCount": len(supPlants), "dmaCount": len(dmas), "missingPlantIds": missingPlants, "period": gin.H{"from": now.Add(-24 * time.Hour), "to": now}, "note": "指标读数未携带实测来源时标为 demo；设计能力及 DMA 参数推算标 estimated；容量不是实供水量。"})
}

func (h *H) t27OutfallTrace(c *gin.Context) {
	if !t27ScopeRequestAllowed(c, h.DB) {
		return
	}
	ids := mw.Get(c).PlantIDs
	table := t27Table(h.DB, "dr_outfalls", "outfalls")
	if len(ids) == 0 || table == "" {
		resp.Fail(c, 404, "排口不存在或无权访问")
		return
	}
	id := uint(0)
	if c.Query("outfallId") != "" {
		var ok bool
		id, ok = t27ID(c, "outfallId")
		if !ok {
			return
		}
	}
	if id == 0 {
		var first model.Outfall
		if h.DB.Table(table).Where("plant_id IN ?", ids).Order("id").Take(&first).Error != nil {
			resp.Fail(c, 404, "排口不存在或无权访问")
			return
		}
		id = first.ID
	}
	var of model.Outfall
	if h.DB.Table(table).Where("id = ? AND plant_id IN ?", id, ids).Take(&of).Error != nil {
		resp.Fail(c, 404, "排口不存在或无权访问")
		return
	}
	segs := []model.PipeSegment{}
	holes := []model.Manhole{}
	households := []model.Household{}
	if t27Has(h.DB, &model.PipeSegment{}) {
		h.DB.Where("plant_id IN ? AND plant_id = ? AND zone_id = ?", ids, of.PlantID, of.ZoneID).Order("risk DESC, id ASC").Find(&segs)
	}
	if t27Has(h.DB, &model.Manhole{}) {
		h.DB.Where("plant_id IN ? AND plant_id = ? AND zone_id = ?", ids, of.PlantID, of.ZoneID).Order("id").Find(&holes)
	}
	if t27Has(h.DB, &model.Household{}) {
		h.DB.Where("plant_id IN ? AND plant_id = ? AND zone_id = ?", ids, of.PlantID, of.ZoneID).Order("id").Find(&households)
	}
	// Reverse traversal from the outlet's manhole supplies topology evidence.
	// Assets merely sharing a zone are labeled area clues rather than proven upstream.
	reached := map[uint]bool{}
	if of.ManholeID != 0 {
		reached[of.ManholeID] = true
	}
	for changed := true; changed; {
		changed = false
		for _, s := range segs {
			if s.UpID != 0 && reached[s.DownID] && !reached[s.UpID] {
				reached[s.UpID] = true
				changed = true
			}
		}
	}
	segmentClues := []gin.H{}
	householdClues := []gin.H{}
	holeClues := []model.Manhole{}
	high, mixed, silted := 0, 0, 0
	for _, s := range segs {
		mix := strings.Contains(s.Defect, "混接") || strings.Contains(strings.ToLower(s.Defect), "cross")
		silt := s.SiltRatio >= 30 || strings.Contains(s.Defect, "淤") || strings.Contains(strings.ToLower(s.Defect), "silt")
		risk := s.Risk >= 70 || s.CCTVGrade >= 3
		if !mix && !silt && !risk {
			continue
		}
		relation := "same_zone_clue"
		if reached[s.DownID] {
			relation = "topology_upstream"
		}
		segmentClues = append(segmentClues, gin.H{"id": s.ID, "code": s.Code, "plantId": s.PlantID, "zoneId": s.ZoneID, "upId": s.UpID, "downId": s.DownID, "risk": s.Risk, "defect": s.Defect, "siltRatio": s.SiltRatio, "cctvGrade": s.CCTVGrade, "relation": relation, "source": "real"})
		if risk {
			high++
		}
		if mix {
			mixed++
		}
		if silt {
			silted++
		}
	}
	for _, m := range holes {
		if m.Status != "normal" || reached[m.ID] {
			holeClues = append(holeClues, m)
		}
	}
	for _, x := range households {
		if x.Risk != "高" && !reached[x.ManholeID] && x.Permit != "过期" && x.Permit != "未办" {
			continue
		}
		relation := "same_zone_clue"
		if reached[x.ManholeID] {
			relation = "topology_upstream"
		}
		householdClues = append(householdClues, gin.H{"id": x.ID, "name": x.Name, "code": x.Code, "risk": x.Risk, "permit": x.Permit, "dailyFlowM3d": x.DailyFlow, "manholeId": x.ManholeID, "relation": relation, "source": "real"})
	}
	score := math.Min(30, float64(high)*6) + math.Min(20, float64(mixed)*10) + math.Min(15, float64(silted)*5)
	if of.DryFlow {
		score += 35
	}
	resp.OK(c, gin.H{"outfall": of, "source": "real", "nodes": holeClues, "paths": segmentClues, "trace": segmentClues, "score": t27Number(math.Min(100, score), "score", "model_est", "晴天出流35 + 高风险管段最多30 + 混接标记最多20 + 淤堵最多15；非污染责任判定"), "upstreamSegments": segmentClues, "householdClues": householdClues, "manholes": holeClues, "statistics": gin.H{"segments": len(segs), "highRiskSegments": high, "mixingSegments": mixed, "siltedSegments": silted, "manholes": len(holes), "households": len(households)}, "note": "仅同厂同片区；topology_upstream 有管网拓扑关联，其余为片区排查线索。"})
}

// Bound and quality-checked monitor readings are the real-time source. Archives
// and generated metric/demo rows never acquire real provenance by being in SQL.
func t27PumpLive(db *gorm.DB, ids []uint, target string, id uint, now time.Time) map[string]t27Value {
	out := map[string]t27Value{}
	if len(ids) == 0 || !t27Has(db, &model.MonitorPoint{}) || !t27Has(db, &IotBind{}) || !t27Has(db, "monitor_readings") || !db.Migrator().HasColumn("monitor_readings", "q") {
		return out
	}
	var points []model.MonitorPoint
	if db.Where("plant_id IN ? AND target = ? AND target_id = ? AND online = ?", ids, target, id, true).Order("id").Find(&points).Error != nil {
		return out
	}
	for _, p := range points {
		var binds []IotBind
		if db.Where("target = ? AND target_id = ? AND target_code = ?", "monitor", p.ID, p.Code).Find(&binds).Error != nil {
			continue
		}
		if len(binds) == 0 {
			continue
		}
		var r IotMonReading
		if db.Where("point_id = ? AND q = ? AND ts >= ? AND ts <= ?", p.ID, 0, now.Add(-30*time.Minute), now).Order("ts DESC, id DESC").Take(&r).Error != nil || r.Value < 0 || math.IsNaN(r.Value) || math.IsInf(r.Value, 0) {
			continue
		}
		for _, b := range binds {
			out[b.PropCode] = t27Number(r.Value, p.Unit, "real", "质量码0、30分钟内的已绑定 monitor_readings；"+r.TS.UTC().Format(time.RFC3339))
		}
	}
	return out
}
func t27FirstValue(m map[string]t27Value, keys ...string) t27Value {
	for _, k := range keys {
		if v := m[k]; v.Value != nil {
			return v
		}
	}
	return t27Value{}
}

func (h *H) t27PumpQH(c *gin.Context) {
	if !t27ScopeRequestAllowed(c, h.DB) {
		return
	}
	id := uint(0)
	for _, key := range []string{"pumpId", "stationId", "id"} {
		if c.Query(key) != "" {
			var ok bool
			id, ok = t27ID(c, key)
			if !ok {
				return
			}
			break
		}
	}
	typ := c.Query("stationType")
	if typ == "" {
		typ = "drainage"
	}
	if typ != "supply" && typ != "drainage" {
		resp.Fail(c, 400, "stationType 必须为 supply 或 drainage")
		return
	}
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "泵站不存在或无权访问")
		return
	}
	var name, status, target string
	var plantID uint
	var totalQ, designH float64
	count := 0
	if typ == "supply" {
		if !t27Has(h.DB, &SupPumphouse{}) {
			resp.Fail(c, 404, "泵站不存在或无权访问")
			return
		}
		var p SupPumphouse
		q := h.DB.Scopes(t27SupplyScope(c))
		if id == 0 {
			q = q.Order("id")
		} else {
			q = q.Where("id = ?", id)
		}
		if q.Take(&p).Error != nil {
			resp.Fail(c, 404, "泵站不存在或无权访问")
			return
		}
		name, status, target = p.Name, p.Status, "pumphouse"
		id = p.ID
		plantID = p.PlantID
		count = 2
		totalQ = float64(p.Households) * 0.06
		designH = math.Max(0, p.SetP-p.InP) * 101.9716
	} else {
		table := t27Table(h.DB, "dr_pump_stations", "pump_stations")
		if table == "" {
			resp.Fail(c, 404, "泵站不存在或无权访问")
			return
		}
		var p model.PumpStation
		q := h.DB.Table(table).Where("plant_id IN ?", ids)
		if id == 0 {
			q = q.Order("id")
		} else {
			q = q.Where("id = ?", id)
		}
		if q.Take(&p).Error != nil {
			resp.Fail(c, 404, "泵站不存在或无权访问")
			return
		}
		name, status, target = p.Name, p.Status, "pump"
		id = p.ID
		plantID = p.PlantID
		count = p.PumpCount
		totalQ = p.Capacity
		designH = math.Max(0, p.Level) + 8
	}
	// Missing design parameters get visible demo defaults, not asserted nameplate data.
	designSource := "estimated"
	if totalQ <= 0 {
		totalQ = 100
		designSource = "demo"
	}
	if designH <= 0 {
		designH = 20
		designSource = "demo"
	}
	if count <= 0 {
		count = 1
		designSource = "demo"
	}
	perPumpQ := totalQ / float64(count)
	q, hv := t27Number(totalQ*0.7, "m³/h", "demo", "无实时流量时的演示工作点"), t27Number(designH, "m", "demo", "无实时扬程时的演示工作点")
	running := count
	if status != "running" {
		running = 0
		q = t27Number(0, "m³/h", "demo", "档案状态非运行；待遥测确认")
	}
	live := t27PumpLive(h.DB, []uint{plantID}, target, id, time.Now())
	if v := t27FirstValue(live, "pump_flow", "flow_m3h", "flow"); v.Value != nil && (v.Unit == "m³/h" || v.Unit == "m3/h") {
		q = v
	}
	if q.Value != nil && *q.Value == 0 && q.Source == "demo" {
		if v := t27FirstValue(live, "pump_flow", "flow_m3h", "flow"); v.Value != nil && (v.Unit == "m³/h" || v.Unit == "m3/h") {
			q = v
		}
	}
	if v := t27FirstValue(live, "pump_head", "head_m", "head"); v.Value != nil && v.Unit == "m" {
		hv = v
	}
	if v := t27FirstValue(live, "pump_running_count", "running_pumps"); v.Value != nil {
		running = int(math.Max(0, math.Min(float64(count), *v.Value)))
	}
	active := running
	if active < 1 {
		active = 1
	}
	perQ := *q.Value / float64(active)
	ratio := perQ / perPumpQ
	eta := math.Max(0, 82-45*math.Pow(ratio-1, 2))
	if *q.Value == 0 {
		eta = 0
	}
	suggested := int(math.Ceil(*q.Value / (perPumpQ * 1.05)))
	if suggested > count {
		suggested = count
	}
	if suggested < 0 {
		suggested = 0
	}
	curve := make([]gin.H, 0, 7)
	for i := 0; i < 7; i++ {
		x := float64(i) * 0.2
		curve = append(curve, gin.H{"q": math.Round(perPumpQ*x*100) / 100, "h": math.Round(designH*(1.25-0.25*x*x)*100) / 100})
	}
	deviation := math.Max(0, math.Max(0.8-ratio, ratio-1.1)) * 100
	advice := "工作点处于参考高效区"
	if ratio < 0.8 {
		advice = "低流量偏离高效区，可评估减少运行台数或变频降速"
	}
	if ratio > 1.1 {
		advice = "大流量偏离高效区，可评估增加运行台数"
	}
	if *q.Value == 0 {
		advice = "当前无流量，建议停机状态核验"
	}
	resp.OK(c, gin.H{"source": "hydraulic_model", "station": gin.H{"id": id, "stationType": typ, "name": name, "status": status}, "curve": curve, "curveSource": "hydraulic_model", "design": gin.H{"q": perPumpQ, "h": designH, "pumpCount": count, "source": designSource, "basis": "单泵参考设计；供水按户数和压差估算，排水按容量及前池液位估算，非厂家认证曲线"}, "operatingPoint": gin.H{"q": *q.Value, "h": *hv.Value, "efficiencyPct": math.Round(eta*100) / 100, "source": t27Combined(q.Source, hv.Source), "sources": gin.H{"q": q, "h": hv, "efficiencyPct": t27Number(eta, "%", "estimated", "由相对单泵流量计算，非实测效率")}}, "diagnosis": gin.H{"source": "hydraulic_model", "perPumpFlowM3h": perQ, "highEfficiencyRange": []float64{perPumpQ * 0.8, perPumpQ * 1.1}, "deviationPct": math.Round(deviation*100) / 100, "inHighEfficiencyZone": deviation == 0 && *q.Value > 0, "suggestedRunningPumps": suggested, "currentRunningPumps": running, "advice": advice, "operationalAction": "只读建议，不触发控制"}})
}

func t27Removal(in, out t27Value) t27Value {
	if in.Value == nil || out.Value == nil || *in.Value <= 0 {
		return t27Missing("%")
	}
	return t27Number((*in.Value-*out.Value) / *in.Value * 100, "%", t27Combined(in.Source, out.Source), "(进水浓度 − 出水浓度) / 进水浓度；不掩盖负去除率")
}
func t27Interpolate(in, out t27Value, remaining float64) t27Value {
	if in.Value == nil || out.Value == nil {
		return t27Missing("mg/L")
	}
	return t27Number(*out.Value+(*in.Value-*out.Value)*remaining, "mg/L", t27Combined(t27Combined(in.Source, out.Source), "estimated"), "端点浓度间按参考工艺分配，仅为沿程模型")
}

func (h *H) t27WWTPPID(c *gin.Context) {
	if !t27ScopeRequestAllowed(c, h.DB) {
		return
	}
	ids := mw.Get(c).PlantIDs
	id := uint(0)
	if c.Query("plantId") != "" {
		var ok bool
		id, ok = t27ID(c, "plantId")
		if !ok {
			return
		}
	}
	if id == 0 {
		if len(ids) == 0 {
			resp.Fail(c, 404, "厂站不存在或无权访问")
			return
		}
		id = ids[0]
	}
	if !t27Allowed(ids, id) || !t27Has(h.DB, &model.Plant{}) {
		resp.Fail(c, 404, "厂站不存在或无权访问")
		return
	}
	var plant model.Plant
	if h.DB.Where("id IN ? AND id = ?", ids, id).Take(&plant).Error != nil {
		resp.Fail(c, 404, "厂站不存在或无权访问")
		return
	}
	units := []model.ProcessUnit{}
	if t27Has(h.DB, &model.ProcessUnit{}) {
		h.DB.Where("plant_id IN ? AND plant_id = ?", ids, id).Order("sort ASC, id ASC").Find(&units)
	}
	sensors := []WwUnitSensor{}
	if t27Has(h.DB, &WwUnitSensor{}) {
		h.DB.Where("plant_id IN ? AND plant_id = ?", ids, id).Order("id").Find(&sensors)
	}
	now := time.Now()
	m := t27Metrics(h.DB, []uint{id}, now)[id]
	flow := m["inflow"]
	if flow.Value == nil && plant.Capacity > 0 {
		flow = t27Number(plant.Capacity*10000*0.85, "m³/d", "estimated", "plants.capacity × 85%；非实测")
	}
	if flow.Value == nil {
		flow = t27Missing("m³/d")
	}
	codIn, codOut, nhIn, nhOut := m["cod_in"], m["cod_out"], m["nh3_in"], m["nh3_out"]
	for _, v := range []*t27Value{&codIn, &codOut, &nhIn, &nhOut} {
		if v.Value == nil {
			*v = t27Missing("mg/L")
		}
	}
	names := []string{"粗格栅", "沉砂", "初沉", "生化池", "二沉", "高密池", "深床滤池", "消毒", "排放/回用"}
	// Node names are a reference line. Unit registration determines configured=true.
	aliases := [][]string{{"粗格栅", "格栅"}, {"沉砂"}, {"初沉"}, {"生化", "生物", "AAO", "MBR", "MBBR", "AGS", "氧化沟"}, {"二沉"}, {"高密", "高效沉淀"}, {"深床", "滤池"}, {"消毒"}, {"排放", "回用", "出水"}}
	codRemaining := []float64{1, .98, .70, .16, .08, .04, .02, .01, 0}
	nhRemaining := []float64{1, 1, .95, .12, .06, .03, .015, .01, 0}
	nodes := make([]gin.H, 0, 9)
	for i, name := range names {
		nodeUnits := []model.ProcessUnit{}
		unitSet := map[uint]bool{}
		for _, u := range units {
			for _, alias := range aliases[i] {
				if strings.Contains(u.Name, alias) {
					nodeUnits = append(nodeUnits, u)
					unitSet[u.ID] = true
					break
				}
			}
		}
		parameters := []gin.H{}
		for _, s := range sensors {
			if !unitSet[s.UnitID] {
				continue
			}
			source := s.Source
			if source != "real" && source != "estimated" {
				source = "demo"
			}
			parameters = append(parameters, gin.H{"id": s.ID, "code": s.Code, "name": s.Name, "reading": t27Number(s.Value, s.Unit, source, "ww_unit_sensors"), "status": s.Status})
		}
		cod, nh := t27Interpolate(codIn, codOut, codRemaining[i]), t27Interpolate(nhIn, nhOut, nhRemaining[i])
		if i == 0 {
			cod, nh = codIn, nhIn
		}
		if i == 8 {
			cod, nh = codOut, nhOut
		}
		upstream, downstream := "进水总管", "排放/回用终端"
		if i > 0 {
			upstream = names[i-1]
		}
		if i < 8 {
			downstream = names[i+1]
		}
		nodes = append(nodes, gin.H{"id": i + 1, "name": name, "configured": len(nodeUnits) > 0, "units": nodeUnits, "parameters": parameters, "flow": flow, "cod": cod, "ammonia": nh, "codRemovalPct": t27Removal(codIn, cod), "ammoniaRemovalPct": t27Removal(nhIn, nh), "upstream": upstream, "downstream": downstream, "source": "estimated"})
	}
	edges := make([]gin.H, 0, len(nodes)-1)
	for i := 0; i < len(nodes)-1; i++ {
		edges = append(edges, gin.H{"source": i + 1, "target": i + 2, "from": i + 1, "to": i + 2})
	}
	resp.OK(c, gin.H{"plant": plant, "nodes": nodes, "edges": edges, "links": edges, "loads": gin.H{"inflow": flow, "effluent": func() t27Value {
		v := m["effluent"]
		if v.Value == nil {
			v = m["outflow"]
		}
		if v.Value == nil {
			v = t27Missing("m³/d")
		}
		return v
	}(), "reuse": func() t27Value {
		v := m["reuse"]
		if v.Value == nil {
			v = t27Missing("m³/d")
		}
		return v
	}(), "codIn": codIn, "codOut": codOut, "ammoniaIn": nhIn, "ammoniaOut": nhOut, "codRemovalPct": t27Removal(codIn, codOut), "ammoniaRemovalPct": t27Removal(nhIn, nhOut)}, "unitCount": len(units), "source": "estimated", "note": "9节点为参考工艺示意；configured 与 units 取实际台账。MBR/AGS 等按厂工艺识别单元，不假定所有参考节点实际存在；沿程浓度为模型分配，端点为最新指标读数。"})
}
