package handler

// ext_supply_common.go 供水（T20）/水利（T21）两个板块共用的后端工具：
//   - 数据范围：业务对象均带 org_path（属地厂站的组织路径），按当前视角 org_path 前缀过滤
//     （当前视角由中间件校验必在用户权限根 RootPath 子树内，故范围 ⊆ RootPath）
//   - 角色分级：admin=9；其余按权限根深度：集团=3、区域=2、厂站=1；运行班组=0（只读）
//   - 确定性演示时序：按对象 ID + 时间哈希生成，随当前时间滚动，不存大量读数
// 水利（ext_hydro*.go）直接复用这里的 sup* 工具。

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// t29supLatestRow is one row from the ingestion-owned latest-value table.
type t29supLatestRow struct {
	PlantID   uint            `gorm:"column:plant_id"`
	PointCode string          `gorm:"column:point_code"`
	Value     sql.NullFloat64 `gorm:"column:value"`
	Q         int             `gorm:"column:q"`
	DevTS     *time.Time      `gorm:"column:dev_ts"`
	RecvTS    time.Time       `gorm:"column:recv_ts"`
	Source    string          `gorm:"column:source"`
}

type t29supReading struct {
	Value  any        `json:"value"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Q      *int       `json:"q"`
	Origin string     `json:"origin,omitempty"`
	State  string     `json:"state"`
}

// t29supReadLatest reads only fresh, quality-good MQTT rows. A missing table or
// any query error is deliberately represented as missing data.
func t29supReadLatest(db *gorm.DB, plantIDs []uint, codes []string, now time.Time) map[string]t29supReading {
	out := make(map[string]t29supReading, len(codes))
	for _, code := range codes {
		out[code] = t29supMissingReading("missing", nil, "")
	}
	if db == nil || len(plantIDs) == 0 || len(codes) == 0 {
		return out
	}
	var rows []t29supLatestRow
	if err := db.Raw(`SELECT plant_id, point_code, value, q, dev_ts, recv_ts, source
		FROM iot_point_latest WHERE plant_id IN ? AND point_code IN ?`, plantIDs, codes).Scan(&rows).Error; err != nil {
		return out
	}
	cycleByCode := map[string]int{}
	var cycles []struct {
		PointCode string `gorm:"column:point_code"`
		SampleSec int    `gorm:"column:sample_sec"`
	}
	if err := db.Raw(`SELECT ib.target_code AS point_code, MAX(ip.sample_sec) AS sample_sec
		FROM iot_bind ib
		JOIN iot_device d ON d.iot_code = ib.iot_code
		JOIN iot_property ip ON ip.product_key = d.product_key AND ip.code = ib.prop_code
		WHERE ib.target = 'monitor' AND d.plant_id IN ? AND ib.target_code IN ?
		GROUP BY ib.target_code`, plantIDs, codes).Scan(&cycles).Error; err == nil {
		for _, cycle := range cycles {
			if cycle.SampleSec > cycleByCode[cycle.PointCode] {
				cycleByCode[cycle.PointCode] = cycle.SampleSec
			}
		}
	}
	codeCounts := map[string]int{}
	for _, row := range rows {
		codeCounts[row.PointCode]++
	}
	for _, row := range rows {
		if codeCounts[row.PointCode] != 1 {
			out[row.PointCode] = t29supMissingReading("ambiguous", nil, "")
			continue
		}
		var asOf *time.Time
		if row.DevTS != nil && !row.DevTS.IsZero() {
			t := *row.DevTS
			asOf = &t
		} else if !row.RecvTS.IsZero() {
			t := row.RecvTS
			asOf = &t
		}
		q := row.Q
		origin := row.Source
		state := "missing"
		maxAge := 15 * time.Minute
		if cycle := cycleByCode[row.PointCode]; cycle > 0 && time.Duration(cycle)*3*time.Second > maxAge {
			maxAge = time.Duration(cycle) * 3 * time.Second
		}
		switch {
		case row.Q != 0:
			state = "quality_error"
		case row.Source != "mqtt":
			state = "non_measured"
		case row.RecvTS.IsZero() || now.Sub(row.RecvTS) > maxAge || row.RecvTS.After(now.Add(time.Minute)):
			state = "stale"
		case !row.Value.Valid || math.IsNaN(row.Value.Float64) || math.IsInf(row.Value.Float64, 0):
			state = "missing"
		default:
			state = "measured"
		}
		if state != "measured" {
			out[row.PointCode] = t29supMissingReading(state, &q, origin)
			out[row.PointCode] = t29supWithAsOf(out[row.PointCode], asOf)
			continue
		}
		out[row.PointCode] = t29supReading{Value: row.Value.Float64, Source: "measured", IsDemo: false, AsOf: asOf, Q: &q, Origin: origin, State: state}
	}
	return out
}

func t29supMissingReading(state string, q *int, origin string) t29supReading {
	return t29supReading{Value: nil, Source: "missing", IsDemo: false, Q: q, Origin: origin, State: state}
}

func t29supWithAsOf(reading t29supReading, asOf *time.Time) t29supReading {
	reading.AsOf = asOf
	return reading
}

type t29supDmaReadings struct {
	Flow  t29supReading
	Press t29supReading
}

func t29supHasPlant(ids []uint, id uint) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func t29supDMAReadings(db *gorm.DB, plantIDs []uint, dmas []SupDma, now time.Time) map[uint]t29supDmaReadings {
	out := map[uint]t29supDmaReadings{}
	for _, d := range dmas {
		if !t29supHasPlant(plantIDs, d.PlantID) {
			continue
		}
		r := t29supObjectReadings(db, d.PlantID, "sup_dma", d.ID, map[string]string{"flow": "flow", "press": "press"}, now)
		out[d.ID] = t29supDmaReadings{Flow: r["flow"], Press: r["press"]}
	}
	return out
}
func t29supQualityReadings(db *gorm.DB, plantIDs []uint, points []SupQualityPoint, now time.Time) map[uint]map[string]t29supReading {
	out := map[uint]map[string]t29supReading{}
	for _, p := range points {
		if !t29supHasPlant(plantIDs, p.PlantID) {
			continue
		}
		out[p.ID] = t29supObjectReadings(db, p.PlantID, "sup_quality", p.ID, map[string]string{"cl": "cl", "turb": "turb", "ph": "ph"}, now)
	}
	return out
}
func t29supSourceReadings(db *gorm.DB, plantIDs []uint, sources []SupSource, now time.Time) map[uint]map[string]t29supReading {
	out := map[uint]map[string]t29supReading{}
	for _, p := range sources {
		if !t29supHasPlant(plantIDs, p.PlantID) {
			continue
		}
		out[p.ID] = t29supObjectReadings(db, p.PlantID, "sup_source", p.ID, map[string]string{"turb": "turb", "cl": "cl", "ph": "ph", "temp": "temp", "level": "level", "intake": "flow", "nh3": "nh3", "codMn": "codMn", "algae": "algae"}, now)
	}
	return out
}
func t29supPlantReadings(db *gorm.DB, plantIDs []uint, plants []SupPlant, now time.Time) map[uint]map[string]t29supReading {
	out := map[uint]map[string]t29supReading{}
	for _, p := range plants {
		if !t29supHasPlant(plantIDs, p.PlantID) {
			continue
		}
		out[p.ID] = t29supObjectReadings(db, p.PlantID, "sup_plant", p.ID, map[string]string{"coagTurb": "sed_turb", "headLoss": "headloss", "contactMin": "contact_min", "tankPct": "clear_level", "freqHz": "pump_freq", "kwh": "kwh", "turb": "out_turb", "cl": "out_cl", "ph": "out_ph", "press": "out_press", "output": "out_flow", "pumpsOn": "pumps_on", "pacDose": "pac_dose", "nacloDose": "naclo_dose", "filterRunHours": "filter_run_h"}, now)
	}
	return out
}
func t29supPumphouseReadings(db *gorm.DB, plantIDs []uint, houses []SupPumphouse, now time.Time) map[uint]map[string]t29supReading {
	out := map[uint]map[string]t29supReading{}
	for _, p := range houses {
		if !t29supHasPlant(plantIDs, p.PlantID) {
			continue
		}
		out[p.ID] = t29supObjectReadings(db, p.PlantID, "sup_pumphouse", p.ID, map[string]string{"tankPct": "level", "cl": "cl", "turb": "turb", "outP": "out_press", "inP": "in_press", "door": "door", "status": "status", "pumpsOn": "pumps_on", "pumpsFault": "pumps_fault", "flow": "flow_m3h", "head": "head_m", "flood": "flood", "smoke": "smoke", "kwhDay": "kwh_day", "volumeDay": "volume_day"}, now)
	}
	return out
}

// t29supObjectReadings uses the configured property bindings, including points
// added after seeding. Both the device and latest row must belong to the asset.
func t29supObjectReadings(db *gorm.DB, plantID uint, target string, id uint, props map[string]string, now time.Time) map[string]t29supReading {
	out := map[string]t29supReading{}
	for name := range props {
		out[name] = t29supMissingReading("unbound", nil, "")
	}
	if db == nil || plantID == 0 {
		return out
	}
	var bindings []struct {
		PropCode  string
		PointCode string
	}
	if err := db.Raw(`SELECT b.prop_code, l.point_code FROM iot_bind b
		JOIN iot_device d ON d.iot_code = b.iot_code
		JOIN iot_point_latest l ON l.point_id = b.target_id AND l.point_code = b.target_code AND l.plant_id = d.plant_id
		WHERE d.plant_id = ? AND d.target_type = ? AND d.target_id = ? AND b.target = 'monitor'`, plantID, target, id).Scan(&bindings).Error; err != nil {
		return out
	}
	codes := []string{}
	for _, binding := range bindings {
		codes = append(codes, binding.PointCode)
	}
	latest := t29supReadLatest(db, []uint{plantID}, codes, now)
	for name, prop := range props {
		count := 0
		for _, binding := range bindings {
			if binding.PropCode == prop {
				count++
				out[name] = latest[binding.PointCode]
			}
		}
		if count > 1 {
			out[name] = t29supMissingReading("ambiguous_binding", nil, "")
		}
	}
	return out
}

func t29supMeta(readings map[string]t29supReading, note string) gin.H {
	meta := gin.H{"source": "missing", "isDemo": false, "asOf": nil, "note": note}
	complete := len(readings) > 0
	var asOf *time.Time
	for _, reading := range readings {
		if reading.Source != "measured" || reading.Value == nil {
			complete = false
		}
		if reading.AsOf != nil && (asOf == nil || reading.AsOf.Before(*asOf)) {
			asOf = reading.AsOf
		}
	}
	if complete {
		meta["source"] = "measured"
		meta["asOf"] = asOf
	}
	return meta
}

func t29supDmaMeta(readings map[uint]t29supDmaReadings, note string) gin.H {
	flat := make(map[string]t29supReading, len(readings)*2)
	for id, row := range readings {
		flat[fmt.Sprintf("%d:flow", id)] = row.Flow
		flat[fmt.Sprintf("%d:press", id)] = row.Press
	}
	return t29supMeta(flat, note)
}

func t29supValue(reading t29supReading) any {
	if reading.Source != "measured" {
		return nil
	}
	return reading.Value
}

func t29supSumDMA(readings map[uint]t29supDmaReadings, flow bool) any {
	if len(readings) == 0 {
		return nil
	}
	total := 0.0
	for _, row := range readings {
		reading := row.Press
		if flow {
			reading = row.Flow
		}
		value, ok := reading.Value.(float64)
		if !ok || reading.Source != "measured" {
			return nil
		}
		total += value
	}
	return total
}

func t29supStamp(row gin.H, readings map[string]t29supReading) gin.H {
	for key, value := range t29supMeta(readings, "") {
		if key != "note" {
			row[key] = value
		}
	}
	row["readings"] = readings
	return row
}

func t29supMissingFields(keys ...string) gin.H {
	row := gin.H{"source": "missing", "isDemo": false, "asOf": nil}
	for _, key := range keys {
		row[key] = nil
	}
	return row
}

func t29supRatio(numerator, denominator float64, digits int) any {
	if denominator <= 0 || math.IsNaN(numerator) || math.IsInf(numerator, 0) || math.IsNaN(denominator) || math.IsInf(denominator, 0) {
		return nil
	}
	return supR(numerator/denominator, digits)
}

func t29supQualityPass(readings map[string]t29supReading, minCl float64) any {
	cl, clOK := readings["cl"].Value.(float64)
	turb, turbOK := readings["turb"].Value.(float64)
	if !clOK || !turbOK || readings["cl"].Source != "measured" || readings["turb"].Source != "measured" {
		return nil
	}
	return cl >= minCl && turb <= supTurbMax
}

// t29supRow keeps asset fields and adds per-reading provenance.
func t29supRow(asset any, readings map[string]t29supReading) gin.H {
	row := gin.H{}
	raw, _ := json.Marshal(asset)
	_ = json.Unmarshal(raw, &row)
	for key, r := range readings {
		row[key] = t29supValue(r)
	}
	return t29supStamp(row, readings)
}
func t29supCheck(r t29supReading, check func(float64) bool) any {
	v, ok := r.Value.(float64)
	if !ok || r.Source != "measured" {
		return nil
	}
	return check(v)
}
func t29supPass(readings map[string]t29supReading, minCl float64) any {
	q := t29supQualityPass(readings, minCl)
	ph, ok := readings["ph"].Value.(float64)
	if q == nil || !ok || readings["ph"].Source != "measured" {
		return nil
	}
	return q.(bool) && ph >= 6.5 && ph <= 8.5
}
func t29supHistory(hours int, keys ...string) []gin.H {
	rows := make([]gin.H, 0, hours)
	end := time.Now().Truncate(time.Hour)
	for i := hours - 1; i >= 0; i-- {
		row := t29supMissingFields(keys...)
		row["ts"] = end.Add(-time.Duration(i) * time.Hour).UnixMilli()
		rows = append(rows, row)
	}
	return rows
}
func t29supMissingCjj() gin.H {
	row := t29supMissingFields("supplyM3d", "salesM3d", "freeAuthM3d", "registeredM3d", "apparentLossM3d", "freeUnmeteredM3d", "realLossM3d", "nrwPct", "rwlPct", "corrTotalPct", "rblPct")
	row["grade"] = "--"
	row["note"] = "缺少带来源与统计窗口的日计量及修正记录，不以瞬时流量外推日水量"
	return row
}

// t29supEnergy uses same-day metered counters, never a sum of unit ratios.
func t29supEnergy(db *gorm.DB, plants []SupPlant, now time.Time) gin.H {
	props := map[string]string{"intakeKwh": "intake_kwh_day", "intakeM3": "intake_m3_day", "deliveryKwh": "delivery_kwh_day", "deliveryM3": "delivery_m3_day", "secondaryKwh": "secondary_kwh_day", "secondaryM3": "secondary_m3_day"}
	all := map[string]t29supReading{}
	totals := map[string]float64{}
	byPlant := []gin.H{}
	for _, p := range plants {
		r := t29supObjectReadings(db, p.PlantID, "sup_plant", p.ID, props, now)
		for k, v := range r {
			r[k] = t29supDayReading(v, now)
			all[fmt.Sprintf("%d:%s", p.ID, k)] = r[k]
			if n, ok := r[k].Value.(float64); ok {
				totals[k] += n
			}
		}
		row := t29supEnergyUnits(r)
		row["plantId"] = p.ID
		row["name"] = p.Name
		byPlant = append(byPlant, row)
	}
	agg := map[string]t29supReading{}
	for k := range props {
		subset := map[string]t29supReading{}
		for _, p := range plants {
			subset[fmt.Sprint(p.ID)] = all[fmt.Sprintf("%d:%s", p.ID, k)]
		}
		r := t29supMissingReading("missing", nil, "")
		meta := t29supMeta(subset, "")
		if meta["source"] == "measured" {
			r = t29supReading{Value: totals[k], Source: "measured", State: "measured"}
			r.AsOf, _ = meta["asOf"].(*time.Time)
		}
		agg[k] = r
	}
	row := t29supEnergyUnits(agg)
	row["trend"] = []gin.H{}
	row["byPlant"] = byPlant
	row["statDate"] = now.Format("2006-01-02")
	row["waterBasis"] = "当日累计送水量 delivery_m3_day（m³）"
	row["unit"] = "kWh/m³"
	return row
}
func t29supDayReading(r t29supReading, now time.Time) t29supReading {
	v, ok := r.Value.(float64)
	if !ok || v < 0 || r.AsOf == nil || r.AsOf.In(now.Location()).Format("2006-01-02") != now.Format("2006-01-02") {
		return t29supWithAsOf(t29supMissingReading("missing_daily_counter", r.Q, r.Origin), r.AsOf)
	}
	return r
}
func t29supReadingRatio(a, b t29supReading, digits int) any {
	x, xok := a.Value.(float64)
	y, yok := b.Value.(float64)
	if !xok || !yok || x < 0 || a.Source != "measured" || b.Source != "measured" {
		return nil
	}
	return t29supRatio(x, y, digits)
}
func t29supEnergyUnits(r map[string]t29supReading) gin.H {
	row := t29supStamp(gin.H{"intakeUnit": t29supReadingRatio(r["intakeKwh"], r["intakeM3"], 3), "deliveryUnit": t29supReadingRatio(r["deliveryKwh"], r["deliveryM3"], 3), "secUnit": t29supReadingRatio(r["secondaryKwh"], r["secondaryM3"], 3), "totalUnit": nil, "kwhTotal": nil}, r)
	a, aok := r["intakeKwh"].Value.(float64)
	b, bok := r["deliveryKwh"].Value.(float64)
	c, cok := r["secondaryKwh"].Value.(float64)
	if aok && bok && cok && a >= 0 && b >= 0 && c >= 0 && r["intakeKwh"].Source == "measured" && r["deliveryKwh"].Source == "measured" && r["secondaryKwh"].Source == "measured" {
		row["kwhTotal"] = a + b + c
		row["totalUnit"] = t29supReadingRatio(t29supReading{Value: a + b + c, Source: "measured"}, r["deliveryM3"], 3)
	}
	return row
}
func t29supRuralReadings(db *gorm.DB, st SupRuralStation, now time.Time) map[string]supRuralReading {
	latest := t29supObjectReadings(db, st.PlantID, "sup_rural_station", st.ID, map[string]string{"pressMPa": "press", "flowM3h": "flow", "cl": "cl", "turb": "turb", "equipmentStatus": "disinfection_status", "doseMgL": "dose", "inputM3d": "input_m3_day", "outputM3d": "output_m3_day", "nightMinFlowM3h": "night_min_flow"}, now)
	out := map[string]supRuralReading{}
	for k, r := range latest {
		if k == "inputM3d" || k == "outputM3d" {
			r = t29supDayReading(r, now)
		}
		quality := r.State
		if r.Source == "measured" {
			quality = "good"
		}
		out[k] = supRuralReading{Value: t29supValue(r), Source: r.Source, Quality: quality, CollectedAt: r.AsOf, AsOf: r.AsOf, IsDemo: r.IsDemo, Q: r.Q}
	}
	return out
}
func t29supRuralLeakZone(st SupRuralStation, r map[string]supRuralReading) gin.H {
	loss := supT25RuralReading(nil, "missing", "missing", time.Time{})
	var abnormal any
	input, iok := r["inputM3d"].Value.(float64)
	output, ook := r["outputM3d"].Value.(float64)
	if iok && ook && input > 0 && output >= 0 && output <= input && r["inputM3d"].Source == "measured" && r["outputM3d"].Source == "measured" {
		loss = r["inputM3d"]
		loss.Value = supR((input-output)/input*100, 1)
		if r["outputM3d"].AsOf != nil && (loss.AsOf == nil || r["outputM3d"].AsOf.Before(*loss.AsOf)) {
			loss.AsOf = r["outputM3d"].AsOf
			loss.CollectedAt = loss.AsOf
		}
		abnormal = loss.Value.(float64) >= 10
	}
	return gin.H{"code": st.Code, "name": st.Name + "供水分区", "inputM3d": r["inputM3d"], "outputM3d": r["outputM3d"], "lossRatePct": loss, "nightMinFlowM3h": r["nightMinFlowM3h"], "abnormal": abnormal, "source": loss.Source, "isDemo": false, "asOf": loss.AsOf, "caliber": "农村站绑定的同日进出水累计表差；无有效表计不计算，不复用城市 DMA"}
}

func t29supSeedRow(asset any) gin.H {
	row := t29supRow(asset, nil)
	row["source"] = "seed"
	row["isDemo"] = true
	return row
}

// SupOrgRef 业务对象公共字段：属地厂站 + 组织路径（数据权限按 org_path 前缀过滤）
type SupOrgRef struct {
	PlantID uint   `gorm:"index" json:"plantId"`
	OrgPath string `gorm:"size:255;index" json:"orgPath"`
}

// 角色级别
const (
	supLvOp     = 0
	supLvPlant  = 1
	supLvRegion = 2
	supLvGroup  = 3
	supLvAdmin  = 9
)

var supLevelName = map[int]string{supLvOp: "运行班组（只读）", supLvPlant: "厂站级", supLvRegion: "区域级", supLvGroup: "集团级", supLvAdmin: "系统管理员"}

// supIn 与 T25 共用授权 PlantIDs 范围；空 PlantIDs 返回空集。
func supIn(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	ids := append([]uint(nil), sc.PlantIDs...)
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ?", ids)
	}
}

// supLevel 角色级别：admin 最高；其余按权限根深度（/1/ 集团、/1/3/ 区域、/1/3/12/ 厂站）
func supLevel(c *gin.Context) int {
	sc := mw.Get(c)
	if sc.Role == "admin" {
		return supLvAdmin
	}
	if sc.Role == "operator" {
		return supLvOp
	}
	switch len(strings.Split(strings.Trim(sc.RootPath, "/"), "/")) {
	case 1:
		return supLvGroup
	case 2:
		return supLvRegion
	default:
		return supLvPlant
	}
}

// supHasPerm 角色操作权限码（与 mw.RequirePerm 同规则）
func supHasPerm(h *H, c *gin.Context, perm string) bool {
	var r model.Role
	h.DB.Where("code = ?", mw.Get(c).Role).Limit(1).Find(&r)
	return r.Perms == "*" || strings.Contains(","+r.Perms+",", ","+perm+",")
}

func supUserName(h *H, c *gin.Context) string {
	var u model.User
	h.DB.Limit(1).Find(&u, mw.Get(c).UserID)
	return u.Name
}

// supPermBase 权限说明公共部分
func supPermBase(c *gin.Context, lv int) gin.H {
	sc := mw.Get(c)
	return gin.H{"level": lv, "levelName": supLevelName[lv], "role": sc.Role, "org": sc.Org.Name, "orgType": sc.Org.Type}
}

// ---------- 确定性伪随机 ----------

func supHash(a, b uint64) uint64 {
	x := a*0x9E3779B97F4A7C15 ^ (b + 0x632BE59BD9B4E019)
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

// supNoise 返回 [-1,1)
func supNoise(a, b uint64) float64 { return float64(supHash(a, b)>>11)/float64(uint64(1)<<53)*2 - 1 }

// supU01 返回 [0,1)
func supU01(a, b uint64) float64 { return (supNoise(a, b) + 1) / 2 }

func supR(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// supHourIdx 小时序号（本地时区整点）
func supHourIdx(t time.Time) int64 { return t.Truncate(time.Hour).Unix() / 3600 }

// supDayIdx 本地日序号
func supDayIdx(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local).Unix() / 86400
}

func supToday() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// ---------- 组织与属地单元 ----------

// supUnit 属地单元（一个厂站组织节点），演示数据按单元生成
type supUnit struct {
	Idx      int
	PlantID  uint
	Path     string
	Short    string // 金湖
	Code     string // JH
	District string
	Region   string
	Lng, Lat float64
}

func (h *H) supUnits() []supUnit {
	var ps []model.Plant
	h.DB.Order("id").Find(&ps)
	var os []model.Org
	h.DB.Find(&os)
	m := map[uint]model.Org{}
	for _, o := range os {
		m[o.ID] = o
	}
	var out []supUnit
	for i, p := range ps {
		o, ok := m[p.OrgID]
		if !ok || o.Path == "" {
			continue
		}
		code := strings.TrimPrefix(o.Code, "P-")
		if code == "" {
			code = fmt.Sprintf("U%d", p.ID)
		}
		out = append(out, supUnit{Idx: i, PlantID: p.ID, Path: o.Path, Short: strings.TrimSuffix(p.ShortName, "厂"), Code: code,
			District: p.District, Region: m[o.ParentID].Name, Lng: o.Lng, Lat: o.Lat})
	}
	return out
}

// supChildNamer 返回 org_path → 下级单位名：集团视角归到区域，区域视角归到厂站，厂站视角为本单位
func (h *H) supChildNamer(cur model.Org) func(string) string {
	var os []model.Org
	h.DB.Where("path LIKE ?", cur.Path+"%").Find(&os)
	var ps []model.Plant
	h.DB.Find(&ps)
	short := map[uint]string{}
	for _, p := range ps {
		short[p.OrgID] = strings.TrimSuffix(p.ShortName, "厂")
	}
	name := map[string]string{}
	for _, o := range os {
		n := strings.TrimSuffix(o.Name, "区域")
		if s, ok := short[o.ID]; ok && s != "" {
			n = s
		}
		name[strconv.FormatUint(uint64(o.ID), 10)] = n
	}
	self := name[strconv.FormatUint(uint64(cur.ID), 10)]
	if self == "" {
		self = cur.Name
	}
	return func(path string) string {
		rest := strings.Trim(strings.TrimPrefix(path, cur.Path), "/")
		if rest == "" {
			return self
		}
		seg := strings.SplitN(rest, "/", 2)[0]
		if n, ok := name[seg]; ok {
			return n
		}
		return self
	}
}

// supGroupLabel 当前视角下“下级单位”的称呼
func supGroupLabel(cur model.Org) string {
	switch cur.Type {
	case "group":
		return "区域"
	case "region":
		return "厂站"
	default:
		return "本单位"
	}
}

// supPage 分页参数
func supPage(c *gin.Context, def int) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", strconv.Itoa(def)))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = def
	}
	return page, size
}

// supCode 生成单号：前缀 + 年月日时分秒 + 毫秒
func supCode(prefix string) string {
	n := time.Now()
	return fmt.Sprintf("%s%s%03d", prefix, n.Format("060102150405"), n.Nanosecond()/1e6)
}

// supKV 分组计数
type supKV struct {
	K string `json:"k"`
	N int64  `json:"n"`
}
