// T25 P5A：仅检定台账落库。分表估算仍在查询时生成。
// T29-P5W：资源接口返回前改读磅单、化验、签收和沼气流量点，不再把波形推算的干重、含水、联单和产气量交给页面。
package handler

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const p5aCaliber = "演示口径，非考核"
const p5aMigKey = "t25_p5_wwtp_ck_seed"

type p5aInspection struct {
	ID      uint      `gorm:"primaryKey" json:"id"`
	PlantID uint      `gorm:"index" json:"plantId"`
	Asset   string    `gorm:"size:64" json:"asset"`
	Due     time.Time `json:"due"`
}

func (p5aInspection) TableName() string { return "p5_ww_inspections" }

func (h *H) p5aMigrate() error {
	if err := h.DB.AutoMigrate(&p5aInspection{}); err != nil {
		return err
	}
	_, err := h.migrateOnce(p5aMigKey, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&p5aInspection{}).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		var ids []uint
		if err := tx.Model(&model.Plant{}).Order("id").Limit(250).Pluck("id", &ids).Error; err != nil {
			return err
		}
		now := time.Now().In(ckCST)
		rows := make([]p5aInspection, 0, 2*len(ids))
		for _, id := range ids {
			for i, name := range []string{"压力容器 · 空压储气罐", "起重机械 · 泵房桥吊"} {
				rows = append(rows, p5aInspection{PlantID: id, Asset: name, Due: now.AddDate(0, 0, int(id%6)*7-9+i*80)})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 100).Error
	})
	return err
}

func p5aRound(v float64) float64 { return math.Round(v*1000) / 1000 }

// 固定分钟桶保证相同对象在相同采样窗口内跨页面、跨请求一致。
func p5aWave(id uint, t time.Time) float64 {
	return math.Sin(float64(t.Unix()/60)/19 + float64(id)*1.7)
}

// 先用 W11 分项电表，分表不齐才按期末日期与厂站分摊。保留总表与分表的差异供核查。
func p5aResource(p model.Plant, m map[string]any, end time.Time) gin.H {
	get := func(k string) float64 { v, _ := m[k].(float64); return v }
	flow, power, wet := get("inflow"), get("power"), get("sludge")
	digestion := strings.Contains(p.SludgeRoute, "厌氧消化") || strings.Contains(p.SludgeRoute, "沼气发电")
	row := gin.H{
		"plantId": p.ID, "name": p.ShortName, "digestion": digestion, "trips": []gin.H{},
		"inflow": m["inflow"], "power": m["power"], "sludge": m["sludge"],
		"pac": m["pac"], "carbon": m["carbon"], "pv_gen": m["pv_gen"],
	}
	// 含水、联单和沼气仍在此生成，只为直接调用的旧核算测试保留。
	// HTTP 资源行会经 t29p5wOverlayResources 改写，不把这些推算值当实测返回。
	wave := p5aWave(p.ID, end.Truncate(24*time.Hour))
	moisture := r1(77 + wave*2)
	dry := wet * (1 - moisture/100)
	gas, gen := 0., 0.
	if digestion {
		gas = p5aRound(dry * 260)
		gen = p5aRound(gas * 1.8)
	}
	if m["sludge"] != nil {
		row["moisture"], row["dry"] = moisture, p5aRound(dry)
		row["gas"], row["gen"], row["avoidedKg"] = gas, gen, p5aRound(gen*.5703)
		if flow > 0 {
			row["yield"] = p5aRound(dry * 1000 / flow)
		}
	}
	if m["power"] != nil {
		net := math.Max(0, power-get("pv_gen")-gen) * .5703
		row["grossKg"], row["netKg"] = p5aRound(power*.5703), p5aRound(net)
		if flow > 0 {
			row["intensity"] = p5aRound(net / flow)
		}
		blow, lift, dewater, dose := get("power_blower"), get("power_lift"), get("power_dewater"), get("power_dose")
		if m["power_blower"] == nil || m["power_lift"] == nil || m["power_dewater"] == nil || m["power_dose"] == nil {
			row["estimatedPower"] = true
			blow, lift, dewater, dose = p5aRound(power*(.51+.03*wave)), p5aRound(power*.21), p5aRound(power*.12), p5aRound(power*.08)
		}
		other := p5aRound(power - blow - lift - dewater - dose)
		row["electric"] = []float64{blow, lift, dewater, dose, math.Max(0, other)}
		if other < -.001 {
			row["exception"] = "分表合计超总表"
		} else if flow > 0 && power/flow > .33 {
			row["exception"] = "吨水电耗偏高"
		}
	}
	if flow > 0 {
		pac, carbon := get("pac")*1000/flow, get("carbon")*1000/flow
		pam, naclo := get("pam")*1000/flow, get("naclo")*1000/flow
		if m["pam"] == nil {
			pam = wet * 5.2 * 1000 / flow
			row["estimatedDrugs"] = true
		}
		if m["naclo"] == nil {
			naclo = 4 + .7*wave
			row["estimatedDrugs"] = true
		}
		row["drugs"] = []float64{p5aRound(pac), p5aRound(carbon), p5aRound(pam), p5aRound(naclo)}
		if row["exception"] == nil && pac+carbon+pam+naclo > 43 {
			row["exception"] = "吨水药耗偏高"
		}
	}
	if wet > 0 {
		scada := p5aRound(wet * (1 + .018*wave))
		row["scada"] = scada
		row["delta"] = p5aRound(wet - scada)
		var trips []gin.H
		closed := 0
		remaining := wet
		for i, dest := range []string{"园区热电厂 · 焚烧", "建材厂 · 协同处置", "园区热电厂 · 焚烧"} {
			weight := p5aRound(wet * []float64{.43, .35, 0}[i])
			if i == 2 {
				weight = p5aRound(remaining)
			}
			remaining -= weight
			state := "出厂 → 到厂 → 已签收"
			if i == 2 && (int(p.ID)+end.YearDay())%3 != 0 {
				state = "出厂 → 在途"
			} else {
				closed++
			}
			trips = append(trips, gin.H{
				"code":        fmt.Sprintf("LN-%d-%s-%d", p.ID, end.Format("060102"), i+1),
				"destination": dest, "weight": weight, "state": state,
				"time": end.Add(-time.Duration(9-i*4) * time.Hour).Format("01-02 15:04"),
			})
		}
		row["trips"] = trips
		row["closed"] = r1(float64(closed) * 100 / float64(len(trips)))
	}
	return row
}

func p5aProject(p CockpitProject, now time.Time) gin.H {
	end := now
	if p.ActEnd != nil {
		end = *p.ActEnd
	}
	done, lag := 0, 0
	var milestones []gin.H
	for i, label := range []string{"立项", "设计", "施工", "联调", "验收"} {
		threshold := []int{5, 20, 70, 90, 100}[i]
		date := p.Start.Add(p.PlanEnd.Sub(p.Start) / 100 * time.Duration(threshold))
		status := "待完成"
		if p.Progress >= float64(threshold) {
			status = "完成"
			done++
		} else if end.After(date) {
			status = "滞后"
			lag = max(lag, int(math.Ceil(end.Sub(date).Hours()/24)))
		}
		milestones = append(milestones, gin.H{"label": label, "due": date.In(ckCST).Format("2006-01-02"), "status": status})
	}
	if p.ActEnd != nil {
		lag = max(0, int(math.Ceil(end.Sub(p.PlanEnd).Hours()/24)))
	}
	var files []string
	for _, threshold := range []float64{20, 70, 90, 100} {
		switch {
		case p.Progress >= threshold:
			files = append(files, "已入库")
		case p.Progress >= threshold-10:
			files = append(files, "待验收")
		default:
			files = append(files, "未移交")
		}
	}
	return gin.H{"plantId": p.PlantID, "id": p.ID, "name": p.Name, "rate": done * 20, "lag": lag, "milestones": milestones, "files": files}
}

func p5aControl(id uint, now time.Time) []gin.H {
	wave := p5aWave(id, now)
	var rows []gin.H
	for _, loop := range []struct {
		name, unit            string
		lower, upper, suggest float64
	}{
		{"次氯酸钠投加", "mg/L", 1, 6, 3 + wave},
		{"紫外消毒剂量", "mJ/cm²", 20, 60, 40 + 6*wave},
		{"内回流比", "%", 100, 350, 220 + 30*wave},
		{"进水泵组合 · 并联台数", "台", 1, 4, math.Round(2 + wave)},
	} {
		rows = append(rows, gin.H{
			"name": loop.name, "unit": loop.unit, "lower": loop.lower, "upper": loop.upper,
			"suggest": r1(loop.suggest), "persisted": false, "caliber": p5aCaliber,
			"note": "控制日志草稿，仅供复核；不落库、不下发 PLC",
		})
	}
	return rows
}

// 沿用既有按效付费规则的示例系数。缺合同、水量或有效日时不以零元冒充结算。
func p5aBill(p model.Plant, rule CkSettlementRule, grade string, m map[string]any, measured, over int) gin.H {
	factor := map[string]float64{"优秀": 1.02, "良好": 1, "合格": .96, "不合格": .90}[grade]
	if factor == 0 {
		factor = 1
	}
	row := gin.H{"plantId": p.ID, "plantName": p.ShortName, "mode": rule.Mode, "contract": rule.ContractCode, "assessGrade": grade, "assessFactor": factor, "overDays": over, "measuredDays": measured}
	flow, _ := m["inflow"].(float64)
	if flow <= 0 || measured == 0 || rule.BasePrice <= 0 {
		return row
	}
	qualified := flow * float64(measured-over) / float64(measured)
	penalty := float64(over) * rule.PenaltyPerOverDay
	revenue := qualified*rule.BasePrice*factor - penalty
	switch rule.Mode {
	case "按污染物削减量":
		codIn, ok1 := m["cod_in"].(float64)
		codOut, ok2 := m["cod_out"].(float64)
		nIn, ok3 := m["nh3_in"].(float64)
		nOut, ok4 := m["nh3_out"].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return row
		}
		cod := flow * math.Max(0, codIn-codOut) / 1000
		nh := flow * math.Max(0, nIn-nOut) / 1000
		revenue = (qualified*rule.BasePrice*.7 + cod*rule.CodReducePrice*.25 + nh*rule.Nh3ReducePrice*.18) * factor
	case "基本水量+绩效考核":
		revenue = math.Max(qualified, rule.GuaranteedFlow*1e4*float64(measured)*.85)*rule.BasePrice*factor - penalty
	}
	base := r1(flow * 1.2)
	revenue = r1(math.Max(0, revenue))
	row["baseRevenue"], row["effectRevenue"], row["diff"] = base, revenue, r1(revenue-base)
	return row
}

// T29-P5W：污泥干重 = 磅单湿重 ×（1 − 化验含水率）。联单只列出实测发运，签收看签收时间或「已签收」。
// 沼气产气量只取 iot_point_latest 里 source=mqtt、q=0、未过期的产量点；没有流量点、或只有瞬时流量时不展示产气量。
// 演示种子、估算和过期值不回填到旧字段，也不进入干重、闭环率和沼气发电抵扣。

const t29p5wCaliber = "干重、含水率与联单只取实测磅单、化验和签收；无沼气流量点不展示产气量。缺测为 null，演示种子不进入干重、闭环率和碳排抵扣。"
const t29p5wGridKgPerKWh = 0.5703

var t29p5wMoistureCodes = []string{"sludge_moisture", "cake_moisture", "sludge_mc"}

var t29p5wMissingOrder = []string{
	"磅单", "磅单湿重", "部分磅单无湿重", "含水率化验", "干重", "工控秤", "部分磅单无工控秤",
	"联单", "签收", "部分联单未签收",
	"沼气流量点", "沼气流量点未达实测", "沼气产气量", "沼气发电量",
}

// t29p5wWeighTicket 磅单。本任务只建表和读取，不播种、不定时写入。
type t29p5wWeighTicket struct {
	ID        uint      `gorm:"primaryKey"`
	PlantID   uint      `gorm:"index:idx_t29p5w_weigh,priority:1"`
	TicketNo  string    `gorm:"size:64"`
	WeighedAt time.Time `gorm:"index:idx_t29p5w_weigh,priority:2"`
	WetT      *float64
	ScadaT    *float64
	Source    string `gorm:"size:16"`
}

func (t29p5wWeighTicket) TableName() string { return "t29p5w_weigh_tickets" }

// t29p5wManifest 污泥联单。已签收由 SignedAt 或状态文案表达，缺失时不合成在途轨迹。
type t29p5wManifest struct {
	ID          uint   `gorm:"primaryKey"`
	PlantID     uint   `gorm:"index:idx_t29p5w_manifest,priority:1"`
	Code        string `gorm:"size:64"`
	Destination string `gorm:"size:128"`
	WeightT     *float64
	ShippedAt   time.Time `gorm:"index:idx_t29p5w_manifest,priority:2"`
	State       string    `gorm:"size:64"`
	SignedAt    *time.Time
	Source      string `gorm:"size:16"`
}

func (t29p5wManifest) TableName() string { return "t29p5w_manifests" }

type t29p5wPlantFacts struct {
	hasWeigh     bool
	wet          float64
	wetN         int
	wetMissing   int
	wetAsOf      time.Time
	scada        float64
	scadaN       int
	ticketN      int
	moisture     float64
	moistureN    int
	moistureAsOf string
	trips        []gin.H
	manifestN    int
	signedN      int
	gas          *float64
	gasAt        time.Time
	gasCode      string
	gasN         int
	flow         *float64
	flowAt       time.Time
	flowCode     string
	gen          *float64
	genAt        time.Time
	genCode      string
	hasFlowPoint bool
	flowUsable   bool
	excluded     []string
}

func (h *H) t29p5wMigrate() {
	if h == nil || h.DB == nil {
		return
	}
	if err := h.DB.AutoMigrate(&t29p5wWeighTicket{}, &t29p5wManifest{}); err != nil {
		log.Printf("T29-P5W 磅单与联单表初始化失败: %v", err)
	}
}

func (h *H) t29p5wOverlayResources(q p5aQuery, rows []gin.H) {
	if len(rows) == 0 {
		return
	}
	loaded := h.t29p5wLoad(q)
	for _, row := range rows {
		facts := t29p5wPlantFacts{}
		if id, ok := t29p5wPlantID(row["plantId"]); ok {
			facts = loaded[id]
		}
		t29p5wApplyRow(row, facts)
	}
}

func (h *H) t29p5wLoad(q p5aQuery) map[uint]t29p5wPlantFacts {
	out := map[uint]t29p5wPlantFacts{}
	if h == nil || h.DB == nil || len(q.ids) == 0 {
		return out
	}
	h.t29p5wLoadWeigh(q, out)
	h.t29p5wLoadLabs(q, out)
	h.t29p5wLoadManifests(q, out)
	h.t29p5wLoadBiogas(q, out)
	return out
}

func (h *H) t29p5wLoadWeigh(q p5aQuery, out map[uint]t29p5wPlantFacts) {
	if !h.DB.Migrator().HasTable(&t29p5wWeighTicket{}) {
		return
	}
	var rows []t29p5wWeighTicket
	if err := h.DB.Where("plant_id IN ?", q.ids).Find(&rows).Error; err != nil {
		return
	}
	for _, row := range rows {
		if row.WeighedAt.Before(q.period.Start) || !row.WeighedAt.Before(q.period.End) {
			continue
		}
		f := out[row.PlantID]
		if t29p5wLedgerDemo(row.Source) {
			t29p5wAddItem(&f.excluded, "磅单")
			out[row.PlantID] = f
			continue
		}
		if !t29p5wLedgerMeasured(row.Source) || row.WeighedAt.IsZero() {
			out[row.PlantID] = f
			continue
		}
		f.hasWeigh = true
		f.ticketN++
		if row.WetT != nil && *row.WetT > 0 && !math.IsNaN(*row.WetT) {
			f.wet += *row.WetT
			f.wetN++
			if row.WeighedAt.After(f.wetAsOf) {
				f.wetAsOf = row.WeighedAt
			}
		} else {
			f.wetMissing++
		}
		if row.ScadaT != nil && *row.ScadaT >= 0 && !math.IsNaN(*row.ScadaT) {
			f.scada += *row.ScadaT
			f.scadaN++
		}
		out[row.PlantID] = f
	}
}

func (h *H) t29p5wLoadLabs(q p5aQuery, out map[uint]t29p5wPlantFacts) {
	if !h.DB.Migrator().HasTable(&BizLabRecord{}) {
		return
	}
	startDay := q.period.Start.In(ckCST).AddDate(0, 0, -1).Format("2006-01-02")
	endDay := q.period.End.In(ckCST).Format("2006-01-02")
	var rows []BizLabRecord
	if err := h.DB.Where("plant_id IN ? AND code IN ? AND day >= ? AND day <= ?", q.ids, t29p5wMoistureCodes, startDay, endDay).Find(&rows).Error; err != nil {
		return
	}
	type acc struct {
		sum float64
		n   int
		day string
	}
	got := map[uint]acc{}
	for _, row := range rows {
		if !t29p5wDayOverlap(row.Day, q.period.Start, q.period.End) {
			continue
		}
		if strings.TrimSpace(row.Operator) == "化验员" {
			f := out[row.PlantID]
			t29p5wAddItem(&f.excluded, "含水率化验")
			out[row.PlantID] = f
			continue
		}
		if row.Value < 0 || row.Value >= 100 || math.IsNaN(row.Value) {
			continue
		}
		a := got[row.PlantID]
		a.sum += row.Value
		a.n++
		if row.Day > a.day {
			a.day = row.Day
		}
		got[row.PlantID] = a
	}
	for id, a := range got {
		if a.n == 0 {
			continue
		}
		f := out[id]
		f.moisture = r1(a.sum / float64(a.n))
		f.moistureN = a.n
		f.moistureAsOf = a.day
		out[id] = f
	}
}

func (h *H) t29p5wLoadManifests(q p5aQuery, out map[uint]t29p5wPlantFacts) {
	if !h.DB.Migrator().HasTable(&t29p5wManifest{}) {
		return
	}
	var rows []t29p5wManifest
	if err := h.DB.Where("plant_id IN ?", q.ids).Find(&rows).Error; err != nil {
		return
	}
	grouped := map[uint][]t29p5wManifest{}
	for _, row := range rows {
		if row.ShippedAt.Before(q.period.Start) || !row.ShippedAt.Before(q.period.End) {
			continue
		}
		if t29p5wLedgerDemo(row.Source) {
			f := out[row.PlantID]
			t29p5wAddItem(&f.excluded, "联单")
			out[row.PlantID] = f
			continue
		}
		if !t29p5wLedgerMeasured(row.Source) || row.ShippedAt.IsZero() {
			continue
		}
		grouped[row.PlantID] = append(grouped[row.PlantID], row)
	}
	for id, list := range grouped {
		sort.Slice(list, func(i, j int) bool {
			if list[i].ShippedAt.Equal(list[j].ShippedAt) {
				return list[i].Code < list[j].Code
			}
			return list[i].ShippedAt.Before(list[j].ShippedAt)
		})
		f := out[id]
		for _, row := range list {
			signed := t29p5wSigned(row)
			state := strings.TrimSpace(row.State)
			if state == "" {
				if signed {
					state = "已签收"
				} else {
					state = "未签收"
				}
			}
			var weight any
			if row.WeightT != nil && !math.IsNaN(*row.WeightT) && *row.WeightT >= 0 {
				weight = p5aRound(*row.WeightT)
			}
			asOf := row.ShippedAt
			if signed && row.SignedAt != nil && !row.SignedAt.IsZero() {
				asOf = *row.SignedAt
			}
			f.trips = append(f.trips, gin.H{
				"code": row.Code, "destination": row.Destination, "weight": weight, "state": state,
				"time":   row.ShippedAt.In(ckCST).Format("01-02 15:04"),
				"source": "measured", "isDemo": false, "asOf": t29p5wStamp(asOf), "signed": signed,
			})
			f.manifestN++
			if signed {
				f.signedN++
			}
		}
		out[id] = f
	}
}

func (h *H) t29p5wLoadBiogas(q p5aQuery, out map[uint]t29p5wPlantFacts) {
	if !h.DB.Migrator().HasTable("iot_point_latest") {
		return
	}
	sample := map[uint]int{}
	if h.DB.Migrator().HasTable("iot_adapter") {
		if rows, err := t29p5wScanRows(h.DB, "SELECT plant_id, sample_sec FROM iot_adapter WHERE plant_id IN ?", q.ids); err == nil {
			for _, row := range rows {
				id, ok := t29p5wPlantID(row["plant_id"])
				sec, oks := t29p5wInt(row["sample_sec"])
				if ok && oks && sec > sample[id] {
					sample[id] = sec
				}
			}
		}
	}
	points, err := t29p5wScanRows(h.DB, "SELECT point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source FROM iot_point_latest WHERE plant_id IN ? AND LOWER(point_code) LIKE ?", q.ids, "%biogas%")
	if err != nil {
		return
	}
	type pick struct {
		id   int64
		code string
		v    float64
		at   time.Time
		n    int
	}
	volumes := map[uint]pick{}
	flows := map[uint]pick{}
	gens := map[uint]pick{}
	consider := func(dst map[uint]pick, id uint, pointID int64, code string, v float64, at time.Time) {
		cur := dst[id]
		cur.n++
		if cur.n == 1 || at.After(cur.at) || (at.Equal(cur.at) && (cur.id == 0 || pointID < cur.id)) {
			cur.id, cur.code, cur.v, cur.at = pointID, code, v, at
		}
		dst[id] = cur
	}
	for _, row := range points {
		code := t29p5wString(row["point_code"])
		kind := t29p5wPointKind(code)
		id, ok := t29p5wPlantID(row["plant_id"])
		if !ok || kind == "" || kind == "other" {
			continue
		}
		if kind == "flow" || kind == "volume" {
			f := out[id]
			f.hasFlowPoint = true
			out[id] = f
		}
		val, at, ok := t29p5wMeasuredPoint(row, q.now, sample[id])
		if !ok {
			continue
		}
		pointID, _ := t29p5wInt64(row["point_id"])
		switch kind {
		case "volume":
			consider(volumes, id, pointID, code, val, at)
		case "flow":
			consider(flows, id, pointID, code, val, at)
			f := out[id]
			f.flowUsable = true
			out[id] = f
		case "kwh":
			consider(gens, id, pointID, code, val, at)
		}
	}
	for id, p := range volumes {
		f := out[id]
		v := p.v
		f.gas, f.gasAt, f.gasCode, f.gasN = &v, p.at, p.code, p.n
		out[id] = f
	}
	for id, p := range flows {
		f := out[id]
		v := p.v
		f.flow, f.flowAt, f.flowCode = &v, p.at, p.code
		out[id] = f
	}
	for id, p := range gens {
		f := out[id]
		v := p.v
		f.gen, f.genAt, f.genCode = &v, p.at, p.code
		out[id] = f
	}
}

func t29p5wApplyRow(row gin.H, f t29p5wPlantFacts) {
	for _, key := range []string{"moisture", "dry", "yield", "scada", "delta", "closed", "gas", "gen", "avoidedKg", "weighWet", "gasFlow"} {
		row[key] = nil
	}
	row["trips"] = []gin.H{}
	row["showGas"] = false
	row["sludgeCaliber"] = t29p5wCaliber
	row["sludgeIsDemo"] = false
	miss := map[string]bool{}
	wetOK := f.wetN > 0 && f.wet > 0
	moistOK := f.moistureN > 0
	if !f.hasWeigh {
		miss["磅单"] = true
		miss["干重"] = true
		miss["工控秤"] = true
	} else if !wetOK {
		miss["磅单湿重"] = true
		miss["干重"] = true
		if f.scadaN == 0 {
			miss["工控秤"] = true
		}
	}
	if f.hasWeigh && f.scadaN == 0 && wetOK {
		miss["工控秤"] = true
	}
	if f.hasWeigh && f.scadaN > 0 && f.scadaN < f.ticketN {
		miss["部分磅单无工控秤"] = true
	}
	if wetOK && f.wetMissing > 0 {
		miss["部分磅单无湿重"] = true
	}
	if !moistOK {
		miss["含水率化验"] = true
		miss["干重"] = true
	}
	var dry *float64
	if wetOK && moistOK {
		v := p5aRound(f.wet * (1 - f.moisture/100))
		dry = &v
		delete(miss, "干重")
	}
	if wetOK {
		row["weighWet"] = p5aRound(f.wet)
	}
	if moistOK {
		row["moisture"] = f.moisture
	}
	if dry != nil {
		row["dry"] = *dry
		if flow, ok := row["inflow"].(float64); ok && flow > 0 {
			row["yield"] = p5aRound(*dry * 1000 / flow)
		}
	}
	if f.scadaN > 0 {
		row["scada"] = p5aRound(f.scada)
		if sludge, ok := row["sludge"].(float64); ok {
			row["delta"] = p5aRound(sludge - f.scada)
		}
	}
	if f.trips != nil {
		row["trips"] = f.trips
	}
	if f.manifestN == 0 {
		miss["联单"] = true
		miss["签收"] = true
	} else if f.signedN == 0 {
		miss["签收"] = true
		row["closed"] = r1(0)
	} else {
		row["closed"] = r1(float64(f.signedN) * 100 / float64(f.manifestN))
		if f.signedN < f.manifestN {
			miss["部分联单未签收"] = true
		}
	}
	if f.gas != nil {
		row["gas"] = p5aRound(*f.gas)
		row["showGas"] = true
	} else {
		miss["沼气产气量"] = true
	}
	if f.flow != nil {
		row["gasFlow"] = p5aRound(*f.flow)
	}
	if !f.hasFlowPoint {
		miss["沼气流量点"] = true
	} else if f.gas == nil && !f.flowUsable {
		miss["沼气流量点未达实测"] = true
	}
	if f.gen != nil {
		row["gen"] = p5aRound(*f.gen)
	} else {
		miss["沼气发电量"] = true
	}
	row["moistureFact"] = t29p5wFact(row["moisture"], t29p5wSourceOf(moistOK), f.moistureAsOf)
	row["dryFact"] = t29p5wFact(row["dry"], t29p5wSourceOf(dry != nil), t29p5wStamp(f.wetAsOf))
	row["weighFact"] = t29p5wFact(row["weighWet"], t29p5wSourceOf(wetOK), t29p5wStamp(f.wetAsOf))
	manifestAsOf := any(nil)
	if n := len(f.trips); n > 0 {
		manifestAsOf = f.trips[n-1]["asOf"]
	}
	row["manifestFact"] = t29p5wFact(row["closed"], t29p5wSourceOf(f.manifestN > 0), manifestAsOf)
	row["gasFact"] = t29p5wFact(row["gas"], t29p5wSourceOf(f.gas != nil), t29p5wStamp(f.gasAt))
	row["gasFlowFact"] = t29p5wFact(row["gasFlow"], t29p5wSourceOf(f.flow != nil), t29p5wStamp(f.flowAt))
	row["genFact"] = t29p5wFact(row["gen"], t29p5wSourceOf(f.gen != nil), t29p5wStamp(f.genAt))
	if f.gasCode != "" {
		row["gasPointCode"] = f.gasCode
		row["gasPointCount"] = f.gasN
	}
	if f.flowCode != "" {
		row["gasFlowPointCode"] = f.flowCode
	}
	if f.genCode != "" {
		row["genPointCode"] = f.genCode
	}
	if f.gasN > 1 {
		row["gasNote"] = "多个沼气产量点，只展示最新实测点，不把各点相加"
	}
	if row["gen"] == nil {
		row["biogasCredit"] = "未计入"
	} else {
		row["biogasCredit"] = "实测发电量"
	}
	row["missing"] = t29p5wMissingList(miss)
	if f.excluded == nil {
		f.excluded = []string{}
	}
	row["excludedDemo"] = f.excluded
	t29p5wApplyCarbon(row)
}

func t29p5wApplyCarbon(row gin.H) {
	power, ok := row["power"].(float64)
	if !ok || math.IsNaN(power) {
		return
	}
	pv, _ := row["pv_gen"].(float64)
	gen := 0.0
	if g, ok := row["gen"].(float64); ok {
		gen = g
		row["avoidedKg"] = p5aRound(gen * t29p5wGridKgPerKWh)
	}
	net := math.Max(0, power-pv-gen) * t29p5wGridKgPerKWh
	row["grossKg"] = p5aRound(power * t29p5wGridKgPerKWh)
	row["netKg"] = p5aRound(net)
	if flow, ok := row["inflow"].(float64); ok && flow > 0 {
		row["intensity"] = p5aRound(net / flow)
	} else {
		row["intensity"] = nil
	}
}

func t29p5wFact(value any, source string, asOf any) gin.H {
	if asOf == "" {
		asOf = nil
	}
	return gin.H{"value": value, "source": source, "isDemo": false, "asOf": asOf}
}

func t29p5wSourceOf(ok bool) string {
	if ok {
		return "measured"
	}
	return "missing"
}

func t29p5wMissingList(flags map[string]bool) []string {
	out := make([]string, 0)
	for _, item := range t29p5wMissingOrder {
		if flags[item] {
			out = append(out, item)
		}
	}
	return out
}

func t29p5wAddItem(dst *[]string, item string) {
	for _, have := range *dst {
		if have == item {
			return
		}
	}
	*dst = append(*dst, item)
}

func t29p5wLedgerMeasured(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "measured", "mqtt":
		return true
	default:
		return false
	}
}

func t29p5wLedgerDemo(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "seed", "estimated", "simulated", "demo", "demo_feed":
		return true
	default:
		return false
	}
}

func t29p5wSigned(row t29p5wManifest) bool {
	if row.SignedAt != nil && !row.SignedAt.IsZero() {
		return true
	}
	return strings.Contains(row.State, "已签收")
}

func t29p5wDayOverlap(day string, start, end time.Time) bool {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(day), ckCST)
	if err != nil {
		return false
	}
	return t.Before(end) && t.AddDate(0, 0, 1).After(start)
}

func t29p5wPointKind(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "" || !strings.Contains(c, "biogas") {
		return ""
	}
	switch {
	case t29p5wHasToken(c, "kwh") || t29p5wHasToken(c, "energy"):
		return "kwh"
	case t29p5wHasToken(c, "volume") || t29p5wHasToken(c, "prod") || t29p5wHasToken(c, "total"):
		return "volume"
	case t29p5wHasToken(c, "flow") || t29p5wHasToken(c, "rate"):
		return "flow"
	default:
		return "other"
	}
}

func t29p5wHasToken(code, token string) bool {
	return code == token || strings.HasPrefix(code, token+"_") || strings.HasSuffix(code, "_"+token) || strings.Contains(code, "_"+token+"_")
}

func t29p5wFresh(recv, now time.Time, sampleSec int) bool {
	if recv.IsZero() || now.IsZero() {
		return false
	}
	limit := 15 * time.Minute
	if sampleSec > 0 {
		if tri := time.Duration(sampleSec) * 3 * time.Second; tri > limit {
			limit = tri
		}
	}
	d := now.Sub(recv)
	if d < 0 {
		return -d <= 2*time.Minute
	}
	return d <= limit
}

func t29p5wMeasuredPoint(row map[string]any, now time.Time, sampleSec int) (float64, time.Time, bool) {
	if strings.ToLower(strings.TrimSpace(t29p5wString(row["source"]))) != "mqtt" {
		return 0, time.Time{}, false
	}
	q, ok := t29p5wInt(row["q"])
	if !ok || q != 0 {
		return 0, time.Time{}, false
	}
	val, ok := t29p5wFloat(row["value"])
	if !ok || val < 0 {
		return 0, time.Time{}, false
	}
	recv, ok := t29p5wTime(row["recv_ts"])
	if !ok || !t29p5wFresh(recv, now, sampleSec) {
		return 0, time.Time{}, false
	}
	return val, recv, true
}

func t29p5wStamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.In(ckCST).Format("2006-01-02 15:04")
}

func t29p5wPlantID(v any) (uint, bool) {
	switch n := v.(type) {
	case uint:
		return n, n > 0
	case uint64:
		return uint(n), n > 0
	case int:
		return uint(n), n > 0
	case int64:
		return uint(n), n > 0
	case float64:
		return uint(n), n > 0 && n == math.Trunc(n)
	case string:
		i, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		return uint(i), err == nil && i > 0
	case []byte:
		return t29p5wPlantID(string(n))
	default:
		return 0, false
	}
}

func t29p5wInt(v any) (int, bool) {
	n, ok := t29p5wInt64(v)
	return int(n), ok
}

func t29p5wInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case uint:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float64:
		return int64(n), n == math.Trunc(n)
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return i, err == nil
	case []byte:
		return t29p5wInt64(string(n))
	default:
		return 0, false
	}
}

func t29p5wFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case float32:
		return float64(n), !math.IsNaN(float64(n)) && !math.IsInf(float64(n), 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case []byte:
		return t29p5wFloat(string(n))
	default:
		return 0, false
	}
}

func t29p5wString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	default:
		return ""
	}
}

func t29p5wTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		if t.IsZero() {
			return time.Time{}, false
		}
		return t, true
	case string:
		return t29p5wParseTime(t)
	case []byte:
		return t29p5wParseTime(string(t))
	default:
		if t == nil {
			return time.Time{}, false
		}
		return t29p5wParseTime(fmt.Sprint(t))
	}
}

func t29p5wParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0001-01-01 00:00:00" {
		return time.Time{}, false
	}
	zoned := []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00"}
	for _, layout := range zoned {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	local := []string{"2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04"}
	for _, layout := range local {
		if t, err := time.ParseInLocation(layout, s, ckCST); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func t29p5wScanRows(db *gorm.DB, query string, args ...any) ([]map[string]any, error) {
	if db == nil {
		return nil, fmt.Errorf("no db")
	}
	rows, err := db.Raw(query, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		item := map[string]any{}
		for i, col := range cols {
			item[strings.ToLower(col)] = vals[i]
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
