package handler

// ext_hydro_f1.go 水利 T25 第 4 批 F1（Y01–Y03、Y07、Y08、X50）。
// 静态台账一次性种子（sw_migrations: t25_hydro_f1_seed）；水位、流量、开度、渗压位移扬压力、到报心跳、闸门操作记录读时按对象与时间计算，不落库。
// 路由在 init 中自注册，不改 ext_hydro.go。

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"sort"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

const (
	hydF1MigKey  = "t25_hydro_f1_seed"
	hydF1MaxRows = 1000
	hydF1Caliber = "演示口径，非考核"
	hydF1Note    = "演示口径，非考核。特征水位、库容曲线、泄流曲线、监测点与鉴定结论为固定种子台账；水位、入出库、开度、渗压、位移、扬压力、到报心跳与闸门操作记录按对象和时间确定性计算，不写入时序库。不做考核。"
	// 纳雨：1 mm 铺在 1 km² 上等于 1000 m³ = 0.1 万m³，故 mm = 万m³差 × 10 / km²。
	hydF1RainCapRule = "纳雨能力 mm =（防洪高水位对应库容 − 当前库容）万m³ × 10 / 集雨面积 km²。库容由水位—库容曲线线性插值，曲线外取端点。已高于防洪高库容时公式为负，可纳雨量按 0。"
	hydF1HydroRule   = "水文到报：雨量站、水文站心跳 1 小时；最近一条数据时刻距现在 ≤ 2 小时（允许丢失 1 个心跳）记为到报，否则未到报。到报率 = 到报站数 / 应到站数。"
	hydF1EngRule     = "工程到报：渗压、位移、扬压力测点心跳 6 小时；最近一条数据时刻距现在 ≤ 6 小时记为到报，否则未到报。到报率 = 到报测点数 / 应到测点数。"
	hydF1RadarRule   = "气象层只采用气象部门雷达或数值预报。没有报文时未来 1/3/6/24 小时面雨量缺测，不用雨量函数向未来小时外推充当预报。"
	hydF1SafetyRule  = "近 72 小时逐时过程由测点基数与时间确定性计算。历史极大、极小来自种子台账。任一小时值大于历史极大值即超历史极值。"
	hydF1GateRule    = "节制闸泄量由泄流曲线按开度×上游水位双线性插值。开度由闸孔开启折算，实际开度相对指令滞后。远控只读，不下发。"
	hydF1DamStd      = "《水库大坝安全鉴定办法》：大坝安全状况分为一类坝、二类坝、三类坝。运行中大坝首次安全鉴定后每隔 6～10 年鉴定一次。本页取办法规定区间下限 6 年：已隔年数 = 当前年 − 最近鉴定年；已隔年数 ≥ 6 为期满；超期年数 = max(0, 已隔年数 − 6)。"
	hydF1Readonly    = "远控只读，不下发"
	hydF1DamCycle    = 6
)

const (
	hydF1HydroLimit = 2 * time.Hour
	hydF1EngLimit   = 6 * time.Hour
	hydF1StaSalt    = 101
	hydF1PtSalt     = 303
)

// HydReservoirFeat 水库防洪特征（不含对已有水库表加列）
type HydReservoirFeat struct {
	model.Base
	SupOrgRef
	ReservoirID uint    `gorm:"uniqueIndex" json:"reservoirId"`
	Name        string  `gorm:"size:64" json:"name"`
	Code        string  `gorm:"size:32" json:"code"`
	Scale       string  `gorm:"size:16" json:"scale"`
	AreaKm2     float64 `json:"areaKm2"`
	DeadLv      float64 `json:"deadLv"`
	FloodLimit  float64 `json:"floodLimit"`
	NormalLv    float64 `json:"normalLv"`
	DesignLv    float64 `json:"designLv"`
	CheckLv     float64 `json:"checkLv"`
	FloodHigh   float64 `json:"floodHigh"`
}

func (HydReservoirFeat) TableName() string { return "hyd_reservoir_feats" }

// HydStorageCurve 水位—库容节点（水位 m，库容 万m³）
type HydStorageCurve struct {
	model.Base
	SupOrgRef
	ReservoirID uint    `gorm:"index" json:"reservoirId"`
	LevelM      float64 `json:"levelM"`
	StorageWan  float64 `json:"storageWan"`
}

func (HydStorageCurve) TableName() string { return "hyd_storage_curves" }

// HydGateCurve 闸门泄流节点：开度 % × 上游水位 m → 流量 m³/s
type HydGateCurve struct {
	model.Base
	SupOrgRef
	GateID     uint    `gorm:"index" json:"gateId"`
	OpeningPct float64 `json:"openingPct"`
	UpLevelM   float64 `json:"upLevelM"`
	FlowM3s    float64 `json:"flowM3s"`
}

func (HydGateCurve) TableName() string { return "hyd_gate_curves" }

// HydSafetyPoint 工程安全监测点台账（过程值不入库）
type HydSafetyPoint struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Kind       string  `gorm:"size:16" json:"kind"` // 渗压|位移|扬压力
	Unit       string  `gorm:"size:8" json:"unit"`
	ObjectKind string  `gorm:"size:16" json:"objectKind"`
	ObjectID   uint    `gorm:"index" json:"objectId"`
	ObjectName string  `gorm:"size:64" json:"objectName"`
	BaseVal    float64 `json:"baseVal"`
	Amp        float64 `json:"amp"`
	HistMax    float64 `json:"histMax"`
	HistMin    float64 `json:"histMin"`
	HistYear   int     `json:"histYear"`
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (HydSafetyPoint) TableName() string { return "hyd_safety_points" }

// HydAppraisal 水库大坝安全鉴定台账
type HydAppraisal struct {
	model.Base
	SupOrgRef
	ReservoirID   uint   `gorm:"uniqueIndex" json:"reservoirId"`
	Name          string `gorm:"size:64" json:"name"`
	Class         int    `json:"class"`
	ClassName     string `gorm:"size:16" json:"className"`
	Meaning       string `gorm:"size:255" json:"meaning"`
	AppraisalYear int    `json:"appraisalYear"`
	CycleYears    int    `json:"cycleYears"`
	Conclusion    string `gorm:"size:255" json:"conclusion"`
}

func (HydAppraisal) TableName() string { return "hyd_appraisals" }

type hydF1XY struct{ X, Y float64 }

// hydF1InterpXY 一维线性插值。x 超出两端时取端点，空序列返回 0。
func hydF1InterpXY(pts []hydF1XY, x float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	s := append([]hydF1XY(nil), pts...)
	sort.Slice(s, func(i, j int) bool {
		if s[i].X == s[j].X {
			return s[i].Y < s[j].Y
		}
		return s[i].X < s[j].X
	})
	if x <= s[0].X {
		return s[0].Y
	}
	last := s[len(s)-1]
	if x >= last.X {
		return last.Y
	}
	for i := 1; i < len(s); i++ {
		if x <= s[i].X || i == len(s)-1 {
			dx := s[i].X - s[i-1].X
			if dx == 0 {
				return s[i].Y
			}
			t := (x - s[i-1].X) / dx
			return s[i-1].Y + t*(s[i].Y-s[i-1].Y)
		}
	}
	return last.Y
}

// hydF1InterpStorage 水位—库容线性插值，库容单位与曲线一致（万m³）。
func hydF1InterpStorage(levels, stores []float64, level float64) float64 {
	if len(levels) == 0 || len(levels) != len(stores) {
		return 0
	}
	pts := make([]hydF1XY, len(levels))
	for i := range levels {
		pts[i] = hydF1XY{levels[i], stores[i]}
	}
	return hydF1InterpXY(pts, level)
}

// hydF1RainCapMm 纳雨能力。面积非正时返回 0；库容倒挂时结果为负。
func hydF1RainCapMm(floodHighWan, currentWan, areaKm2 float64) float64 {
	if areaKm2 <= 0 || math.IsNaN(areaKm2) || math.IsNaN(floodHighWan) || math.IsNaN(currentWan) {
		return 0
	}
	return (floodHighWan - currentWan) * 10 / areaKm2
}

// hydF1GateSample 泄流曲线一个节点
type hydF1GateSample struct {
	Opening float64
	UpLevel float64
	Flow    float64
}

// hydF1InterpDischarge 开度 × 上游水位双线性插值，得到泄量 m³/s。
func hydF1InterpDischarge(pts []hydF1GateSample, opening, up float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	groups := map[float64][]hydF1XY{}
	var opens []float64
	for _, p := range pts {
		op := supR(p.Opening, 2)
		if _, ok := groups[op]; !ok {
			opens = append(opens, op)
		}
		groups[op] = append(groups[op], hydF1XY{p.UpLevel, p.Flow})
	}
	sort.Float64s(opens)
	flows := make([]hydF1XY, len(opens))
	for i, op := range opens {
		flows[i] = hydF1XY{op, hydF1InterpXY(groups[op], up)}
	}
	return hydF1InterpXY(flows, opening)
}

// hydF1Arrived 最近数据时刻落在心跳时限内即为到报。last 不早于 now 视为刚到。
func hydF1Arrived(last, now time.Time, limit time.Duration) bool {
	if limit < 0 {
		return false
	}
	if !last.Before(now) {
		return true
	}
	return now.Sub(last) <= limit
}

// hydF1ExceedHist 严格大于历史极大值才算超历史极值。
func hydF1ExceedHist(v, histMax float64) bool { return v > histMax }

// hydF1AppraisalClock 期满与超期年数。cycle 取鉴定办法区间下限。
func hydF1AppraisalClock(appraisalYear, cycleYears, nowYear int) (due bool, overdueYears int) {
	if cycleYears <= 0 {
		cycleYears = hydF1DamCycle
	}
	elapsed := nowYear - appraisalYear
	if elapsed < 0 {
		return false, 0
	}
	due = elapsed >= cycleYears
	overdueYears = elapsed - cycleYears
	if overdueYears < 0 {
		overdueYears = 0
	}
	return due, overdueYears
}

func hydF1KindSalt(kind string) uint64 {
	switch kind {
	case "渗压":
		return 11
	case "位移":
		return 23
	case "扬压力":
		return 37
	default:
		return 41
	}
}

// hydF1SafetyAt 监测值。理论范围在 (base−amp, base+amp) 内。
func hydF1SafetyAt(id uint, kind string, base, amp float64, t time.Time) float64 {
	if amp < 0 {
		amp = 0
	}
	t = t.Truncate(time.Hour)
	// 用小时序号而不是钟点，保证任意 72 小时都扫过完整波形，超历史极值判定不随相位偶然落空。
	wave := math.Sin(float64(supHourIdx(t))*0.27 + float64(id%23))
	noise := supNoise(uint64(id)+hydF1KindSalt(kind), uint64(supHourIdx(t)))
	return supR(base+amp*0.65*wave+amp*0.35*noise, 3)
}

// hydF1LastSeen 最近一条数据的演示时刻。同一对象、同一天内稳定；约 16% 落在 2h 与 6h 之间，约 14% 超过 6h。
func hydF1LastSeen(id uint, salt uint64, now time.Time, persisted ...map[uint]time.Time) time.Time {
	// An explicitly supplied scoped snapshot also preserves absent/maintenance
	// records as missing; without it retain the legacy deterministic behavior.
	if len(persisted) > 0 && persisted[0] != nil {
		return persisted[0][id]
	}
	t := now.Truncate(time.Hour)
	day := uint64(supDayIdx(t))
	u := supU01(uint64(id)+salt, day)
	var lagMin float64
	switch {
	case u < 0.70:
		lagMin = 6 + supU01(uint64(id)+salt+3, uint64(supHourIdx(t)))*84
	case u < 0.86:
		lagMin = 150 + supU01(uint64(id)+salt+4, day)*180
	default:
		lagMin = 480 + supU01(uint64(id)+salt+6, day)*1680
	}
	return t.Add(-time.Duration(lagMin * float64(time.Minute)))
}

func hydF1DamClass(class int) (name, meaning string) {
	switch class {
	case 3:
		return "三类坝", "实际抗御洪水标准达不到规定的防洪标准，且大坝工作状态异常；或存在影响安全的缺陷，不能正常运行"
	case 2:
		return "二类坝", "实际抗御洪水标准达不到规定的防洪标准，但大坝工作状态基本正常；或工作状态异常，但大坝安全和运行未受根本影响"
	default:
		return "一类坝", "实际抗御洪水标准达到规定的防洪标准，大坝工作状态正常"
	}
}

func hydF1FloodHigh(r HydReservoir) float64 {
	fh := r.Normal + (r.Design-r.Normal)*0.55
	if r.Design <= r.Normal {
		fh = r.Normal + 0.8
	}
	if fh <= r.FloodLimit {
		fh = r.FloodLimit + math.Max(0.4, (r.Design-r.FloodLimit)*0.5)
	}
	if r.Check > r.Normal && fh >= r.Check {
		fh = r.Normal + (r.Check-r.Normal)*0.7
	}
	return supR(fh, 2)
}

func hydF1CurveLevels(r HydReservoir, fh float64) []float64 {
	raw := []float64{r.Dead, r.BaseLv, r.FloodLimit, r.Normal, fh, r.Design, r.Check, r.Check + 0.5}
	sort.Float64s(raw)
	out := make([]float64, 0, len(raw))
	for _, v := range raw {
		v = supR(v, 2)
		if len(out) == 0 || v > out[len(out)-1]+0.02 {
			out = append(out, v)
		}
	}
	if len(out) < 2 {
		base := supR(r.Dead, 2)
		out = []float64{base, supR(base+1, 2)}
	}
	return out
}

func hydF1StorageOf(level, dead, normal, cap, alpha float64) float64 {
	span := normal - dead
	if span < 0.3 {
		span = 0.3
	}
	if cap <= 0 {
		cap = 1
	}
	if alpha < 1 {
		alpha = 1
	}
	x := (level - dead) / span
	if x < 0 {
		x = 0
	}
	return supR(cap*math.Pow(x, alpha), 2)
}

func hydF1CurveFlow(cap, openingPct, up, outer float64) float64 {
	if openingPct <= 0 || cap <= 0 {
		return 0
	}
	head := up - outer
	if head < 0.15 {
		head = 0.15
	}
	q := cap * math.Pow(openingPct/100, 1.4) * math.Sqrt(head/1.2)
	if q > cap*1.3 {
		q = cap * 1.3
	}
	return supR(q, 2)
}

type hydF1Sample struct {
	Ts int64
	V  float64
}

// hydF1ScanSafety 近 72 小时逐时过程。超历史极值看峰值是否高于台账历史极大。
func hydF1ScanSafety(p HydSafetyPoint, now time.Time) (cur, peak, trough float64, peakAt time.Time, exceeded bool, hourly []hydF1Sample) {
	end := now.Truncate(time.Hour)
	peak, trough = -1e300, 1e300
	for i := -72; i <= 0; i++ {
		t := end.Add(time.Duration(i) * time.Hour)
		v := hydF1SafetyAt(p.ID, p.Kind, p.BaseVal, p.Amp, t)
		if v > peak {
			peak, peakAt = v, t
		}
		if v < trough {
			trough = v
		}
		if i == 0 {
			cur = v
		}
		hourly = append(hourly, hydF1Sample{Ts: t.UnixMilli(), V: v})
	}
	exceeded = hydF1ExceedHist(peak, p.HistMax)
	return cur, peak, trough, peakAt, exceeded, hourly
}

// hydF1OpenAt 指令开度与实际开度（%）。故障时实际为 0，指令仍按水情计算。
func hydF1OpenAt(g HydGate, st HydStation, t time.Time) (actual, cmd, diff float64) {
	_, _, on, _ := hydGateAt(g, st, t)
	units := g.Units
	if units < 1 {
		units = 1
	}
	cmd = supR(float64(on)/float64(units)*100, 1)
	lag := supR(supU01(uint64(g.ID)+17, uint64(supHourIdx(t.Truncate(time.Hour))))*8, 1)
	switch {
	case g.Status == "fault":
		actual = 0
	case cmd <= 0:
		actual = 0
	default:
		actual = supR(math.Max(0, cmd-lag), 1)
	}
	diff = supR(cmd-actual, 1)
	return actual, cmd, diff
}

type hydF1Budget struct{ n int }

func (b *hydF1Budget) allow(n int) bool {
	if n <= 0 {
		return true
	}
	if b.n+n > hydF1MaxRows {
		return false
	}
	b.n += n
	return true
}

func hydF1Migrate(h *H) error {
	if err := h.DB.AutoMigrate(&SwMigration{}, &HydReservoirFeat{}, &HydStorageCurve{}, &HydGateCurve{}, &HydSafetyPoint{}, &HydAppraisal{}); err != nil {
		return err
	}
	// 关闭演示数据开关时跳过播种，且不写入 sw_migrations 键。
	if !h.DemoSeedEnabled() {
		return nil
	}
	var n int64
	if err := h.DB.Model(&HydReservoir{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	ran, err := h.migrateOnce(hydF1MigKey, hydF1Seed)
	if err != nil {
		return err
	}
	if ran {
		var rows int64
		rows = hydF1Count(h.DB)
		log.Printf("[hydro-f1] seeded %d rows (key %s)", rows, hydF1MigKey)
	}
	return nil
}

func hydF1Count(db *gorm.DB) int64 {
	var n int64
	for _, m := range []any{&HydReservoirFeat{}, &HydStorageCurve{}, &HydGateCurve{}, &HydSafetyPoint{}, &HydAppraisal{}} {
		var c int64
		db.Model(m).Count(&c)
		n += c
	}
	return n
}

func hydF1Seed(tx *gorm.DB) error {
	var exist int64
	if err := tx.Model(&HydReservoirFeat{}).Count(&exist).Error; err != nil {
		return err
	}
	if exist > 0 {
		return nil
	}
	var rs []HydReservoir
	if err := tx.Order("id").Find(&rs).Error; err != nil {
		return err
	}
	var gs []HydGate
	if err := tx.Order("id").Find(&gs).Error; err != nil {
		return err
	}
	r := rand.New(rand.NewSource(20261211))
	b := &hydF1Budget{}
	for i := range rs {
		res := rs[i]
		if !b.allow(1 + 8) {
			log.Printf("[hydro-f1] row budget %d reached, stop reservoirs", hydF1MaxRows)
			break
		}
		if err := hydF1SeedReservoir(tx, r, res); err != nil {
			return err
		}
	}
	for i := range gs {
		g := gs[i]
		if g.Kind != "节制闸" {
			continue
		}
		if !b.allow(20) {
			log.Printf("[hydro-f1] row budget %d reached, stop gate curves", hydF1MaxRows)
			break
		}
		if err := hydF1SeedGateCurve(tx, g); err != nil {
			return err
		}
	}
	if err := hydF1SeedPoints(tx, r, rs, gs, b); err != nil {
		return err
	}
	for i := range rs {
		res := rs[i]
		if !b.allow(1) {
			log.Printf("[hydro-f1] row budget %d reached, stop appraisals", hydF1MaxRows)
			break
		}
		if err := hydF1SeedAppraisal(tx, r, res); err != nil {
			return err
		}
	}
	if b.n > hydF1MaxRows {
		return fmt.Errorf("hydro f1 seed rows %d exceed %d", b.n, hydF1MaxRows)
	}
	return nil
}

func hydF1SeedReservoir(tx *gorm.DB, r *rand.Rand, res HydReservoir) error {
	fh := hydF1FloodHigh(res)
	area := res.Area
	if area <= 0 {
		area = 1
	}
	feat := HydReservoirFeat{
		SupOrgRef: res.SupOrgRef, ReservoirID: res.ID, Name: res.Name, Code: res.Code, Scale: res.Scale,
		AreaKm2: supR(area, 2), DeadLv: res.Dead, FloodLimit: res.FloodLimit, NormalLv: res.Normal,
		DesignLv: res.Design, CheckLv: res.Check, FloodHigh: fh,
	}
	if err := tx.Create(&feat).Error; err != nil {
		return err
	}
	alpha := 1.15 + r.Float64()*0.55
	levels := hydF1CurveLevels(res, fh)
	rows := make([]HydStorageCurve, 0, len(levels))
	prev := -1.0
	for _, lv := range levels {
		sto := hydF1StorageOf(lv, res.Dead, res.Normal, res.Capacity, alpha)
		if sto <= prev {
			sto = supR(prev+0.1, 2)
		}
		prev = sto
		rows = append(rows, HydStorageCurve{SupOrgRef: res.SupOrgRef, ReservoirID: res.ID, LevelM: lv, StorageWan: sto})
	}
	return tx.Create(&rows).Error
}

func hydF1SeedGateCurve(tx *gorm.DB, g HydGate) error {
	opens := []float64{0, 25, 50, 75, 100}
	levels := []float64{g.OuterBase, g.InnerBase, g.Target, g.InnerBase + 0.6}
	sort.Float64s(levels)
	uniq := make([]float64, 0, len(levels))
	for _, lv := range levels {
		lv = supR(lv, 2)
		if len(uniq) == 0 || lv > uniq[len(uniq)-1]+0.02 {
			uniq = append(uniq, lv)
		}
	}
	if len(uniq) < 2 {
		uniq = []float64{supR(g.OuterBase, 2), supR(g.OuterBase+0.4, 2)}
	}
	rows := make([]HydGateCurve, 0, len(opens)*len(uniq))
	for _, op := range opens {
		for _, lv := range uniq {
			rows = append(rows, HydGateCurve{
				SupOrgRef: g.SupOrgRef, GateID: g.ID, OpeningPct: op, UpLevelM: lv,
				FlowM3s: hydF1CurveFlow(g.CapFlow, op, lv, g.OuterBase),
			})
		}
	}
	return tx.Create(&rows).Error
}

func hydF1SeedPoints(tx *gorm.DB, r *rand.Rand, rs []HydReservoir, gs []HydGate, b *hydF1Budget) error {
	type spec struct{ kind, unit string }
	damSpecs := []spec{{"渗压", "kPa"}, {"位移", "mm"}, {"扬压力", "kPa"}}
	gateSpecs := []spec{{"位移", "mm"}, {"扬压力", "kPa"}}
	add := func(ref SupOrgRef, objectKind string, objectID uint, objectName string, lng, lat float64, sp spec) error {
		if !b.allow(1) {
			return nil
		}
		base, amp := 40.0, 8.0
		switch sp.kind {
		case "渗压":
			base, amp = 48+r.Float64()*28, 6+r.Float64()*4
		case "位移":
			base, amp = 2.5+r.Float64()*5, 1.2+r.Float64()*1.4
		default:
			base, amp = 22+r.Float64()*18, 4+r.Float64()*3
		}
		base, amp = supR(base, 3), supR(amp, 3)
		hot := r.Float64() < 0.25
		histMax := supR(base+amp*1.08, 3)
		if hot {
			histMax = supR(base+amp*0.15, 3)
		}
		histMin := supR(base-amp*1.08, 3)
		label := map[string]string{"渗压": "坝体渗压", "位移": "坝顶位移", "扬压力": "坝基扬压力"}[sp.kind]
		prefix := "R"
		if objectKind == "水闸" {
			prefix = "G"
			label = map[string]string{"位移": "闸顶位移", "扬压力": "闸基扬压力"}[sp.kind]
		}
		p := HydSafetyPoint{
			SupOrgRef: ref, Code: fmt.Sprintf("SP-%s%d-%s", prefix, objectID, sp.kind),
			Name: objectName + label, Kind: sp.kind, Unit: sp.unit, ObjectKind: objectKind, ObjectID: objectID, ObjectName: objectName,
			BaseVal: base, Amp: amp, HistMax: histMax, HistMin: histMin, HistYear: 2014 + r.Intn(10), Lng: lng, Lat: lat,
		}
		return tx.Create(&p).Error
	}
	for i := range rs {
		res := rs[i]
		for _, sp := range damSpecs {
			if b.n >= hydF1MaxRows {
				return nil
			}
			if err := add(res.SupOrgRef, "水库", res.ID, res.Name, res.Lng, res.Lat, sp); err != nil {
				return err
			}
		}
	}
	for i := range gs {
		g := gs[i]
		if g.Kind != "节制闸" {
			continue
		}
		for _, sp := range gateSpecs {
			if b.n >= hydF1MaxRows {
				return nil
			}
			if err := add(g.SupOrgRef, "水闸", g.ID, g.Name, g.Lng, g.Lat, sp); err != nil {
				return err
			}
		}
	}
	return nil
}

func hydF1SeedAppraisal(tx *gorm.DB, r *rand.Rand, res HydReservoir) error {
	class := 1
	if x := r.Float64(); x < 0.08 {
		class = 3
	} else if x < 0.30 {
		class = 2
	}
	name, meaning := hydF1DamClass(class)
	year := 2015 + r.Intn(11) // 2015–2025
	row := HydAppraisal{
		SupOrgRef: res.SupOrgRef, ReservoirID: res.ID, Name: res.Name, Class: class, ClassName: name, Meaning: meaning,
		AppraisalYear: year, CycleYears: hydF1DamCycle,
		Conclusion: fmt.Sprintf("%s。%s", name, meaning),
	}
	return tx.Create(&row).Error
}
