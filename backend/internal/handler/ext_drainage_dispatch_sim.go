package handler

// 厂站网调度：模拟计算与指令效果（T25 §4.2 后两项、§4.3）。
//
// 本文件自包含新表、迁移、种子和两个只读接口。ext_drainage.go 只挂路由并调用 drDispatchSimMigrate。
// 不改 dr_dispatch_orders 以外的表结构；本文件也不给指令表加列，执行前后窗口用 CreatedAt 作锚点，
// 计划值从指令原文解析，实际值从 monitor_readings / metric_points 现算。
//
// POST /api/drainage/dispatch/simulate
// 只读，不写库。请求：
//
//	{
//	  "actions": [
//	    {
//	      "targetType": "pump",          // pump | storage | plant
//	      "targetId": 12,
//	      "action": "减泵",              // 减泵 | 分流 | 预降 | 调蓄
//	      "params": {
//	        "reducePct": 20,            // 减泵：能力削减 %
//	        "divertPct": 15,            // 分流：转出本厂进水 %
//	        "toPlantId": 3,             // 分流去向厂
//	        "targetLevelM": 1.5,        // 预降目标液位 m；调蓄也可给目标水位
//	        "releasePct": 40            // 调蓄：预放空已蓄水量的 %
//	      }
//	    }
//	  ]
//	}
//
// 返回（data 内，note 在首位）：
//
//	{
//	  "note": "……演示口径，非考核……",
//	  "caliber": "演示口径，非考核",
//	  "horizonH": 6,
//	  "rainForecast": [{"hour": 1, "ts": "RFC3339", "mm": 1.2}],
//	  "baseline": { "label": "不调度", "overflowCount": 0, "overflowVolume": 0,
//	                "pumpEnergyKwh": 0, "keyOverflowHours": 0,
//	                "plantPeaks": [{"plantId": 1, "name": "平江厂", "peakLoadPct": 80, "peakHour": 2}],
//	                "hourly": [{"hour": 1, "ts": "…", "rainMm": 0, "overflowVolume": 0,
//	                            "overflowObjects": 0,
//	                            "plants": [{"plantId": 1, "name": "平江厂", "inflow": 0, "loadPct": 0}]}] },
//	  "draft": { "label": "草稿方案", "…同上…" },
//	  "delta": { "overflowCount": 0, "overflowVolume": 0, "pumpEnergyKwh": 0,
//	             "peaks": [{"plantId": 1, "name": "平江厂", "peakLoadPct": 0}] },
//	  "applied": [{"action": "减泵", "targetType": "pump", "targetId": 12, "detail": "…"}],
//	  "warnings": [],
//	  "rules": {"x23": "…", "x24": "…", "x27": "…"},
//	  "linkCount": 0
//	}
//
// overflowCount 是未来 6 小时内的溢流次数（一段连续溢流计 1 次），不是逐小时次数之和。
//
// GET /api/drainage/dispatch/orders/:id/effect
// 返回（data 内）：
//
//	{
//	  "note": "……演示口径，非考核……",
//	  "caliber": "演示口径，非考核",
//	  "order": {"id": 1, "code": "DDH01", "plantId": 1, "plantName": "平江厂",
//	            "targetType": "pump", "targetId": 12, "targetName": "…",
//	            "command": "前池液位降至 1.5m 运行", "status": "done",
//	            "reason": "…", "issuer": "…", "fromAi": false, "createdAt": "…"},
//	  "anchor": "RFC3339，指令创建时间所在整点",
//	  "deviation": {
//	    "note": "…",
//	    "metric": "level",              // level | fill | reduce | none
//	    "plan": 1.5, "planUnit": "m",
//	    "actual": 1.8, "actualUnit": "m",
//	    "diff": 0.3, "diffPct": 20,
//	    "source": "monitor_readings"    // 或 metric_points / estimated / none
//	  },
//	  "before": {"from": "…", "to": "…",
//	             "series": [{"ts": "…", "level": 1.2, "flow": 300, "overflow": 0, "flowSource": "measured"}],
//	             "summary": {"avgLevel": 1.2, "avgFlow": 300, "overflowVolume": 0, "overflowCount": 0}},
//	  "after": {"…同 before，锚点之后 6 小时…"}
//	}
//
// 液位、流量、溢流没有测值时对应字段为 null。deviation.plan / actual / diff / diffPct 解析不到或没有实测时为 null。

import (
	"fmt"
	"log"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const (
	drSimCaliber    = "演示口径，非考核"
	drSimRunoff     = 0.55 // 径流系数，无片区不透水率字段时的统一取值
	drSimDryFactor  = 0.62 // 旱天基流 = 厂设计小时处理能力 × 该系数，再按片区面积分摊
	drSimEta        = 0.70 // 泵组效率，均衡磨损时各台同效率
	drSimMaxDepth   = 4.5  // 调蓄满池 / 前池参照水深 m，与泵站运行页一致
	drSimLevelAlarm = 4.2  // 前池高液位 m，超过则按排量差估算溢流
	drSimHours      = 6
	drSimHistDays   = 30
	drSimHistPrefix = "DDH"
)

// DrOverflowPriority 冒溢区域优先级（X24）。
// 对象是片区或 CSO 排口。查询按 plant_id 做数据权限。
type DrOverflowPriority struct {
	model.Base
	PlantID    uint   `gorm:"index" json:"plantId"`
	ObjectType string `gorm:"size:16;uniqueIndex:uk_dr_ovp,priority:1" json:"objectType"` // zone|cso
	ObjectID   uint   `gorm:"uniqueIndex:uk_dr_ovp,priority:2" json:"objectId"`
	Level      string `gorm:"size:8" json:"level"` // 重点|一般|次要
	PeriodRule string `gorm:"size:128" json:"periodRule"`
	Remark     string `gorm:"size:255" json:"remark"`
}

func (DrOverflowPriority) TableName() string { return "dr_overflow_priorities" }

// DrPlantLink 厂间互联（X25）。只有管段台账能推出的边才入库，推不出就保持空表。
type DrPlantLink struct {
	model.Base
	FromPlantID uint    `gorm:"uniqueIndex:uk_dr_pl,priority:1" json:"fromPlantId"`
	ToPlantID   uint    `gorm:"uniqueIndex:uk_dr_pl,priority:2" json:"toPlantId"`
	Diameter    int     `json:"diameter"` // mm，取该方向上最粗的跨厂管段
	Capacity    float64 `json:"capacity"` // m³/h，满管流速 1.0 m/s 估算
	Source      string  `gorm:"size:128" json:"source"`
}

func (DrPlantLink) TableName() string { return "dr_plant_links" }

// DrStorageCurve 调蓄容积曲线（X28）：水位 → 库容。Remark 固定为演示口径。
type DrStorageCurve struct {
	model.Base
	PlantID uint    `gorm:"index" json:"plantId"`
	PoolID  uint    `gorm:"uniqueIndex:uk_dr_sc,priority:1" json:"poolId"`
	Level   float64 `gorm:"type:decimal(8,2);uniqueIndex:uk_dr_sc,priority:2" json:"level"` // m
	Volume  float64 `json:"volume"`                                                         // m³
	Remark  string  `gorm:"size:32" json:"remark"`
}

func (DrStorageCurve) TableName() string { return "dr_storage_curves" }

// drDispatchSimMigrate 建三张新表并幂等补种子。由 drMigrate 在早退之前调用，已有库每次启动都会走到。
func drDispatchSimMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrOverflowPriority{}, &DrPlantLink{}, &DrStorageCurve{}); err != nil {
		log.Printf("[drainage] dispatch sim migrate: %v", err)
		return
	}
	if !h.DemoSeedEnabled() {
		return
	}
	drSeedOverflowPriority(h)
	drSeedPlantLinks(h)
	drSeedStorageCurves(h)
	drSeedDispatchHistory(h)
}

// ---------- 种子 ----------

// drSeedOverflowPriority 冒溢优先级种子规则（确定性，表中已有行则整表跳过）：
//
//  1. 片区：先看排水户行业。片区内至少一户行业为「学校」→ 等级「一般」，
//     时段规则「学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点」。
//     学校优先于面积规则。
//  2. 其余片区按本厂片区面积中位数：面积 ≥ 中位数 →「一般」，规则「汛期（6–9月）升为重点」；
//     面积 < 中位数 →「次要」，规则「允许间歇冒溢；汛期升为一般」。
//     只有一个片区时中位数就是它自己，落到「一般」。
//  3. CSO 排口（outfalls.kind=cso）另起一行，不覆盖片区行：
//     晴天有水（dry_flow）→「重点」，「全年重点，不允许冒溢」；
//     管径 ≥ 1000 mm →「一般」，「汛期升为重点」；
//     其余 →「次要」，「允许间歇溢流；汛期升为一般」。
//
// 模拟计算时，片区与其 CSO 同时存在则取更严的一档（重点 > 一般 > 次要）。
func drSeedOverflowPriority(h *H) {
	var n int64
	if err := h.DB.Model(&DrOverflowPriority{}).Count(&n).Error; err != nil || n > 0 {
		return
	}
	var zones []model.DrainZone
	if err := h.DB.Order("id").Find(&zones).Error; err != nil {
		log.Printf("[drainage] overflow priority zones: %v", err)
		return
	}
	schools := map[uint]bool{}
	var schoolRows []struct{ ZoneID uint }
	if err := h.DB.Model(&model.Household{}).Select("DISTINCT zone_id AS zone_id").Where("industry = ?", "学校").Scan(&schoolRows).Error; err != nil {
		log.Printf("[drainage] overflow priority schools: %v", err)
	}
	for _, r := range schoolRows {
		if r.ZoneID > 0 {
			schools[r.ZoneID] = true
		}
	}
	byPlant := map[uint][]model.DrainZone{}
	for _, z := range zones {
		byPlant[z.PlantID] = append(byPlant[z.PlantID], z)
	}
	median := map[uint]float64{}
	for pid, zs := range byPlant {
		areas := make([]float64, len(zs))
		for i, z := range zs {
			areas[i] = z.AreaKm2
		}
		sort.Float64s(areas)
		median[pid] = areas[len(areas)/2]
	}
	var rows []DrOverflowPriority
	for _, z := range zones {
		row := DrOverflowPriority{PlantID: z.PlantID, ObjectType: "zone", ObjectID: z.ID}
		switch {
		case schools[z.ID]:
			row.Level = "一般"
			row.PeriodRule = "学校假期（1月15日–2月底、7–8月）升为重点；汛期升为重点"
			row.Remark = "片区内有学校类排水户，学校假期优先"
		case z.AreaKm2 >= median[z.PlantID]:
			row.Level = "一般"
			row.PeriodRule = "汛期（6–9月）升为重点"
			row.Remark = "片区面积不低于本厂片区面积中位数"
		default:
			row.Level = "次要"
			row.PeriodRule = "允许间歇冒溢；汛期升为一般"
			row.Remark = "片区面积低于本厂片区面积中位数，允许间歇冒溢"
		}
		rows = append(rows, row)
	}
	var csos []model.Outfall
	if err := h.DB.Where("kind = ?", "cso").Order("id").Find(&csos).Error; err != nil {
		log.Printf("[drainage] overflow priority cso: %v", err)
	}
	for _, o := range csos {
		row := DrOverflowPriority{PlantID: o.PlantID, ObjectType: "cso", ObjectID: o.ID}
		switch {
		case o.DryFlow:
			row.Level = "重点"
			row.PeriodRule = "全年重点，不允许冒溢"
			row.Remark = "晴天有水（疑似混接），全年按重点"
		case o.Diameter >= 1000:
			row.Level = "一般"
			row.PeriodRule = "汛期升为重点"
			row.Remark = "管径≥1000mm"
		default:
			row.Level = "次要"
			row.PeriodRule = "允许间歇溢流；汛期升为一般"
			row.Remark = "管径<1000mm，允许间歇溢流"
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return
	}
	if err := h.DB.CreateInBatches(&rows, 200).Error; err != nil {
		log.Printf("[drainage] overflow priority insert: %v", err)
		return
	}
	log.Printf("[drainage] overflow priority: %d zones + cso rows", len(rows))
}

// drSeedPlantLinks 厂间互联只接受「管段两端检查井分属两座厂」这一种台账证据。
// netgeo 是按厂把 pipe_segments 串成链，本身不产生跨厂边；种子因此直接查 pipe_segments ⋈ manholes。
// 演示库的管网按厂独立生成，这条查询结果为空，表就保持为空，不按距离补边。
// 输送能力 = π×(管径/2)²×1.0m/s×3600，演示口径，非考核。
func drSeedPlantLinks(h *H) {
	var n int64
	if err := h.DB.Model(&DrPlantLink{}).Count(&n).Error; err != nil || n > 0 {
		return
	}
	type linkRow struct {
		FromID   uint `gorm:"column:from_id"`
		ToID     uint `gorm:"column:to_id"`
		Diameter int  `gorm:"column:diameter"`
		SegID    uint `gorm:"column:seg_id"`
	}
	var found []linkRow
	err := h.DB.Raw(`SELECT u.plant_id AS from_id, d.plant_id AS to_id,
		MAX(s.diameter) AS diameter, MIN(s.id) AS seg_id
		FROM pipe_segments s
		JOIN manholes u ON u.id = s.up_id
		JOIN manholes d ON d.id = s.down_id
		WHERE u.plant_id <> d.plant_id AND u.plant_id > 0 AND d.plant_id > 0
		GROUP BY u.plant_id, d.plant_id`).Scan(&found).Error
	if err != nil {
		log.Printf("[drainage] plant links: %v", err)
		return
	}
	if len(found) == 0 {
		log.Printf("[drainage] plant links: no cross-plant pipe segment, dr_plant_links left empty (X25)")
		return
	}
	rows := make([]DrPlantLink, 0, len(found))
	for _, r := range found {
		rows = append(rows, DrPlantLink{
			FromPlantID: r.FromID, ToPlantID: r.ToID, Diameter: r.Diameter,
			Capacity: drLinkCapacityM3h(r.Diameter),
			Source:   fmt.Sprintf("pipe_segments 跨厂连通，代表管段 #%d", r.SegID),
		})
	}
	if err := h.DB.CreateInBatches(&rows, 100).Error; err != nil {
		log.Printf("[drainage] plant links insert: %v", err)
		return
	}
	log.Printf("[drainage] plant links: %d edges from pipe_segments", len(rows))
}

// drLinkCapacityM3h 满管、流速 1.0 m/s 的输送能力（m³/h）。无台账管径时返回 0，不拿来造边。
func drLinkCapacityM3h(diameterMm int) float64 {
	if diameterMm <= 0 {
		return 0
	}
	r := float64(diameterMm) / 2000
	return math.Pi * r * r * 3600
}

// drSeedStorageCurves 调蓄容积曲线。
// 演示库每厂调蓄池座数是 1+int(设计规模万m³/d / 10)，八厂合计 13 座；这里不写死 13，
// 有几座 kind=storage 就为几座生成。水位 0–4.5 m 共 7 档，库容 V = 有效容积 × (h/4.5)^1.2，
// 末档等于 pump_stations.capacity（有效容积）。标注「演示口径，非考核」。表中已有行则跳过。
func drSeedStorageCurves(h *H) {
	var n int64
	if err := h.DB.Model(&DrStorageCurve{}).Count(&n).Error; err != nil || n > 0 {
		return
	}
	var pools []model.PumpStation
	if err := h.DB.Where("kind = ?", "storage").Order("id").Find(&pools).Error; err != nil {
		log.Printf("[drainage] storage curves: %v", err)
		return
	}
	var rows []DrStorageCurve
	for _, p := range pools {
		rows = append(rows, drStorageCurvePoints(p.ID, p.PlantID, p.Capacity)...)
	}
	if len(rows) == 0 {
		log.Printf("[drainage] storage curves: no storage station, table left empty")
		return
	}
	if err := h.DB.CreateInBatches(&rows, 200).Error; err != nil {
		log.Printf("[drainage] storage curves insert: %v", err)
		return
	}
	log.Printf("[drainage] storage curves: %d pools, %d points (%s)", len(rows)/7, len(rows), drSimCaliber)
}

// drStorageCurvePoints 一座池的 7 档水位—库容。容量 ≤0 的池不生成。
func drStorageCurvePoints(poolID, plantID uint, cap float64) []DrStorageCurve {
	if poolID == 0 || cap <= 0 {
		return nil
	}
	pts := make([]DrStorageCurve, 0, 7)
	for i := 0; i <= 6; i++ {
		lv := drRound2(float64(i) * 0.75)
		vol := 0.0
		if i == 6 {
			vol = drRound2(cap)
		} else if i > 0 {
			vol = drRound2(cap * math.Pow(lv/drSimMaxDepth, 1.2))
		}
		pts = append(pts, DrStorageCurve{PlantID: plantID, PoolID: poolID, Level: lv, Volume: vol, Remark: drSimCaliber})
	}
	return pts
}

// drDispatchPriorityAt 把等级和时段规则折成「此刻」的有效等级。
// 学校假期：1 月 15 日–2 月底、7–8 月。汛期：6–9 月。
// 规则文案含「学校假期」且当天在假期内 → 重点。
// 规则文案含「汛期」且当天在汛期：次要升为一般，除非文案写明「升为重点」；一般且写明「升为重点」则升为重点。
// 返回值 intermittent 仅在有效等级仍为「次要」时为 true（允许单小时冒溢不计次）。
func drDispatchPriorityAt(level, rule string, now time.Time) (string, bool) {
	lv := level
	switch lv {
	case "重点", "一般", "次要":
	default:
		lv = "一般"
	}
	if drSchoolHoliday(now) && strings.Contains(rule, "学校假期") {
		lv = "重点"
	}
	if now.Month() >= time.June && now.Month() <= time.September && strings.Contains(rule, "汛期") {
		switch lv {
		case "次要":
			if strings.Contains(rule, "升为重点") {
				lv = "重点"
			} else {
				lv = "一般"
			}
		case "一般":
			if strings.Contains(rule, "升为重点") {
				lv = "重点"
			}
		}
	}
	return lv, lv == "次要"
}

func drSchoolHoliday(t time.Time) bool {
	switch t.Month() {
	case time.January:
		return t.Day() >= 15
	case time.February, time.July, time.August:
		return true
	default:
		return false
	}
}

func drStricterPriority(a, b string) string {
	rank := map[string]int{"次要": 0, "一般": 1, "重点": 2}
	if rank[a] >= rank[b] {
		return a
	}
	return b
}

// drSeedDispatchHistory 补 30 天历史指令，不删除已有的 16 条。
// 编码 DDH01–DDH30，按编码逐条幂等。状态在 draft / issued / executing / done / rejected 间轮转，
// 厂站按 id 轮转（演示库 8 座都会覆盖）。目标在污水泵站、调蓄池、厂之间轮转，
// 指令原文带可解析的计划值（液位、库容、削减比例），执行前后由 effect 按 CreatedAt 现算。
func drSeedDispatchHistory(h *H) {
	var plants []model.Plant
	if err := h.DB.Order("id").Find(&plants).Error; err != nil || len(plants) == 0 {
		return
	}
	statuses := []string{"draft", "issued", "executing", "done", "rejected"}
	loc := time.FixedZone("CST", 8*3600)
	now := time.Now().In(loc)
	inserted := 0
	for i := 0; i < drSimHistDays; i++ {
		code := fmt.Sprintf("%s%02d", drSimHistPrefix, i+1)
		var n int64
		if err := h.DB.Model(&DrDispatchOrder{}).Where("code = ?", code).Count(&n).Error; err != nil {
			log.Printf("[drainage] dispatch history %s: %v", code, err)
			return
		}
		if n > 0 {
			continue
		}
		p := plants[i%len(plants)]
		typ, id, name, cmd := drHistTarget(h, p, i)
		when := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, loc).AddDate(0, 0, -(drSimHistDays - 1 - i))
		o := DrDispatchOrder{
			Code: code, PlantID: p.ID, TargetType: typ, TargetID: id, TargetName: name,
			Command: cmd, Reason: "历史调度补数，供执行偏差与前后效果演示（" + drSimCaliber + "）",
			Issuer: "集团调度中心", Status: statuses[i%len(statuses)], FromAI: i%4 == 0,
		}
		o.CreatedAt = when
		if err := h.DB.Create(&o).Error; err != nil {
			log.Printf("[drainage] dispatch history %s: %v", code, err)
			continue
		}
		inserted++
	}
	if inserted > 0 {
		log.Printf("[drainage] dispatch history: inserted %d orders over %d days", inserted, drSimHistDays)
	}
}

func drHistTarget(h *H, p model.Plant, i int) (typ string, id uint, name, cmd string) {
	switch i % 3 {
	case 0:
		var s model.PumpStation
		h.DB.Where("plant_id = ? AND kind IN ?", p.ID, []string{"sewage", "integrated"}).Order("id").Limit(1).Find(&s)
		if s.ID > 0 {
			cmd = "前池液位降至 1.5m 运行"
			if i%6 == 3 {
				cmd = "减泵 20%，前池液位上限放宽至 3.5m"
			}
			return "pump", s.ID, s.Name, cmd
		}
	case 1:
		var s model.PumpStation
		h.DB.Where("plant_id = ? AND kind = ?", p.ID, "storage").Order("id").Limit(1).Find(&s)
		if s.ID > 0 {
			cmd = "雨前放空至 20% 库容"
			if i%6 == 4 {
				cmd = "调蓄纳蓄至 70% 库容"
			}
			return "storage", s.ID, s.Name, cmd
		}
	}
	name = p.ShortName
	if name == "" {
		name = p.Name
	}
	return "plant", p.ID, name, "进水削减 15%（分流）"
}

// ---------- 水量模型 ----------

type drSimPlant struct {
	ID   uint
	Name string
	CapH float64
}

type drSimPump struct {
	ID             uint
	Kind           string
	Name           string
	Capacity       float64
	Level          float64
	PumpCount      int
	RuntimeHours   []float64
	RuntimeSource  string
	RuntimeQuality string
	SeriesKey      string
	KwhPerM3       float64
	Reduce         float64 // 0–100，优先从累计运行时长较高的泵组削减
}

type drSimPool struct {
	ID           uint
	Capacity     float64
	Stored       float64
	Level        float64
	Curve        []drCurvePt
	CurveSource  string
	LevelQuality string
}

type drSimCSO struct {
	ID       uint
	Diameter int
	Priority string
}

type drSimZone struct {
	ID           uint
	PlantID      uint
	Name         string
	AreaKm2      float64
	Priority     string
	Intermittent bool
	Dry          float64
	StorageAvail float64
	Pumps        []drSimPump
	Pools        []drSimPool
	CSOs         []drSimCSO
}

type drSimLink struct {
	From, To uint
	Capacity float64
	Source   string
}

type drSimStation struct {
	ID      uint
	PlantID uint
	Kind    string
	Name    string
}

type drSimWorld struct {
	Plants       []drSimPlant
	Zones        []drSimZone
	Links        []drSimLink
	Stations     map[uint]drSimStation
	PlantSet     map[uint]bool
	CurveSources []dispCurveSource
}

type drSimActionIn struct {
	TargetType string      `json:"targetType"`
	TargetID   uint        `json:"targetId"`
	Action     string      `json:"action"`
	Params     drSimParams `json:"params"`
}

type drSimParams struct {
	ReducePct    float64 `json:"reducePct"`
	DivertPct    float64 `json:"divertPct"`
	ToPlantID    uint    `json:"toPlantId"`
	TargetLevelM float64 `json:"targetLevelM"`
	ReleasePct   float64 `json:"releasePct"`
}

type drSimDivert struct {
	From, To uint
	Pct, Cap float64
}

type drSimApplied struct {
	Action     string `json:"action"`
	TargetType string `json:"targetType"`
	TargetID   uint   `json:"targetId"`
	Detail     string `json:"detail"`
}

type drSimPeak struct {
	PlantID     uint    `json:"plantId"`
	Name        string  `json:"name"`
	PeakLoadPct float64 `json:"peakLoadPct"`
	PeakHour    int     `json:"peakHour"`
}

type drSimHourPlant struct {
	PlantID uint    `json:"plantId"`
	Name    string  `json:"name"`
	Inflow  float64 `json:"inflow"`
	LoadPct float64 `json:"loadPct"`
}

type drSimHour struct {
	Hour            int              `json:"hour"`
	TS              time.Time        `json:"ts"`
	RainMm          float64          `json:"rainMm"`
	OverflowVolume  float64          `json:"overflowVolume"`
	OverflowObjects int              `json:"overflowObjects"`
	Plants          []drSimHourPlant `json:"plants"`
}

type drSimSide struct {
	Label            string      `json:"label"`
	OverflowCount    int         `json:"overflowCount"`
	OverflowVolume   float64     `json:"overflowVolume"`
	PumpEnergyKwh    float64     `json:"pumpEnergyKwh"`
	KeyOverflowHours int         `json:"keyOverflowHours"`
	PlantPeaks       []drSimPeak `json:"plantPeaks"`
	Hourly           []drSimHour `json:"hourly"`
}

type drSimPeakDelta struct {
	PlantID     uint    `json:"plantId"`
	Name        string  `json:"name"`
	PeakLoadPct float64 `json:"peakLoadPct"`
}

type drSimDelta struct {
	OverflowCount  int              `json:"overflowCount"`
	OverflowVolume float64          `json:"overflowVolume"`
	PumpEnergyKwh  float64          `json:"pumpEnergyKwh"`
	Peaks          []drSimPeakDelta `json:"peaks"`
}

type drSimRules struct {
	X23 string `json:"x23"`
	X24 string `json:"x24"`
	X27 string `json:"x27"`
}

type drSimRain struct {
	Hour int       `json:"hour"`
	TS   time.Time `json:"ts"`
	Mm   float64   `json:"mm"`
}

type drSimResp struct {
	Note         string            `json:"note"`
	Caliber      string            `json:"caliber"`
	HorizonH     int               `json:"horizonH"`
	RainForecast []drSimRain       `json:"rainForecast"`
	Baseline     drSimSide         `json:"baseline"`
	Draft        drSimSide         `json:"draft"`
	Delta        drSimDelta        `json:"delta"`
	Applied      []drSimApplied    `json:"applied"`
	Warnings     []string          `json:"warnings"`
	Rules        drSimRules        `json:"rules"`
	LinkCount    int               `json:"linkCount"`
	Source       string            `json:"source"`
	Quality      string            `json:"quality"`
	CurveSources []dispCurveSource `json:"curveSources"`
}

type dispCurveSource struct {
	PoolID       uint   `json:"poolId"`
	Source       string `json:"source"`
	Quality      string `json:"quality"`
	LevelSource  string `json:"levelSource"`
	LevelQuality string `json:"levelQuality"`
	LevelLinked  bool   `json:"levelLinked"`
}

func drSimRuleText() drSimRules {
	return drSimRules{
		X23: "仅按 pipe_segments 的 up_id→down_id 连通关系认定串联泵站；同一连通组同步执行减泵。单站泵组按累计运行时长从高到低优先减载，缺少运行时长时使用固定演示排序。雨水泵站不并入污水串联。",
		X24: "重点区出现溢流就记为一次连续过程，不允许间歇豁免；次要区连续不足 2 小时只累计溢流量、不计次数。厂级另按上下级排量差（进入厂的提升量 − 小时处理能力）计溢流，这段不享受次要豁免。片区与 CSO 同时有等级时取更严的一档。",
		X27: "初雨污染不单独建水质模型，溢流次数和溢流量已经覆盖。",
	}
}

// drSimCompute 简化水量：降雨×面积×径流系数 + 旱天基流 − 调蓄消纳 − 提升能力。
// 未来每个小时独立消纳，调蓄可用容积逐时扣减。厂级排量差在片区汇入之后、分流之后计算。
// 调用方传入的 zones 不会被改掉。
func drSimCompute(plants []drSimPlant, zones []drSimZone, rain []float64, diverts []drSimDivert, start time.Time) drSimSide {
	zones = drCloneZones(zones)
	acc := map[string]*drOvAcc{}
	for i := range zones {
		z := &zones[i]
		if len(z.CSOs) == 0 {
			acc["z"+fmt.Sprint(z.ID)] = &drOvAcc{intermittent: z.Intermittent, key: z.Priority == "重点"}
			continue
		}
		for _, c := range z.CSOs {
			prio := drStricterPriority(z.Priority, c.Priority)
			acc["c"+fmt.Sprint(c.ID)] = &drOvAcc{intermittent: prio == "次要", key: prio == "重点"}
		}
	}
	for _, p := range plants {
		acc["p"+fmt.Sprint(p.ID)] = &drOvAcc{}
	}
	side := drSimSide{Hourly: make([]drSimHour, 0, len(rain)), PlantPeaks: []drSimPeak{}}
	peakV := map[uint]float64{}
	peakH := map[uint]int{}
	for hi, mm := range rain {
		inflowP := map[uint]float64{}
		hit := map[string]float64{}
		for zi := range zones {
			z := &zones[zi]
			inflow := mm*z.AreaKm2*drSimRunoff*1000 + z.Dry
			lift, kwhNum := 0.0, 0.0
			for _, p := range z.Pumps {
				cap := drSimAvailablePumpCapacity(p)
				lift += cap
				kwhNum += cap * p.KwhPerM3
			}
			kwhPer := 0.0
			if lift > 0 {
				kwhPer = kwhNum / lift
			}
			excess := inflow - lift
			if excess < 0 {
				excess = 0
			}
			take := excess
			if take > z.StorageAvail {
				take = z.StorageAvail
			}
			if take < 0 {
				take = 0
			}
			z.StorageAvail -= take
			ov := excess - take
			pumped := inflow - take - ov
			if pumped < 0 {
				pumped = 0
			}
			side.PumpEnergyKwh += pumped * kwhPer
			inflowP[z.PlantID] += pumped
			if ov > 0 {
				drSimSplitOverflow(z, ov, hit)
			}
		}
		for _, d := range diverts {
			if d.Pct <= 0 || d.Cap <= 0 {
				continue
			}
			moved := inflowP[d.From] * d.Pct / 100
			if moved > d.Cap {
				moved = d.Cap
			}
			if moved < 0 {
				moved = 0
			}
			inflowP[d.From] -= moved
			inflowP[d.To] += moved
		}
		hourPlants := make([]drSimHourPlant, 0, len(plants))
		hourVol := 0.0
		for _, p := range plants {
			in := inflowP[p.ID]
			load := 0.0
			if p.CapH > 0 {
				load = in / p.CapH * 100
				if in > p.CapH {
					hit["p"+fmt.Sprint(p.ID)] += in - p.CapH
				}
			}
			if _, ok := peakH[p.ID]; !ok || load > peakV[p.ID] {
				peakV[p.ID] = load
				peakH[p.ID] = hi + 1
			}
			hourPlants = append(hourPlants, drSimHourPlant{PlantID: p.ID, Name: p.Name, Inflow: in, LoadPct: load})
		}
		hourObj := 0
		for k, a := range acc {
			v := hit[k]
			if v > 1e-6 {
				a.overflow(v)
				hourVol += v
				hourObj++
			} else {
				a.dry()
			}
		}
		side.Hourly = append(side.Hourly, drSimHour{
			Hour: hi + 1, TS: start.Add(time.Duration(hi+1) * time.Hour), RainMm: mm,
			OverflowVolume: hourVol, OverflowObjects: hourObj, Plants: hourPlants,
		})
	}
	for _, a := range acc {
		a.dry()
		side.OverflowCount += a.count
		side.OverflowVolume += a.vol
		if a.key {
			side.KeyOverflowHours += a.hours
		}
	}
	for _, p := range plants {
		h := peakH[p.ID]
		if h == 0 {
			h = 1
		}
		side.PlantPeaks = append(side.PlantPeaks, drSimPeak{PlantID: p.ID, Name: p.Name, PeakLoadPct: peakV[p.ID], PeakHour: h})
	}
	return side
}

type drSimPumpUnitCut struct {
	Index        int
	RuntimeHours float64
	Capacity     float64
	Reduced      float64
}

func drSimPumpUnitCuts(p drSimPump, reducePct float64) []drSimPumpUnitCut {
	count := p.PumpCount
	if count < 1 {
		count = 1
	}
	unitCapacity := p.Capacity / float64(count)
	runtimes := append([]float64(nil), p.RuntimeHours...)
	for len(runtimes) < count {
		runtimes = append(runtimes, float64(len(runtimes)))
	}
	order := drSimPumpRuntimeOrder(runtimes, count)
	remaining := p.Capacity * dispClamp(reducePct, 0, 100) / 100
	cuts := make([]drSimPumpUnitCut, 0, count)
	for _, index := range order {
		if index < 0 || index >= count {
			continue
		}
		cut := math.Min(unitCapacity, remaining)
		if cut > 0 {
			hours := 0.0
			if index < len(runtimes) {
				hours = runtimes[index]
			}
			cuts = append(cuts, drSimPumpUnitCut{Index: index, RuntimeHours: hours, Capacity: unitCapacity, Reduced: cut})
		}
		remaining -= cut
		if remaining <= 0 {
			break
		}
	}
	return cuts
}

func drSimAvailablePumpCapacity(p drSimPump) float64 {
	count := p.PumpCount
	if count < 1 {
		count = 1
	}
	if p.Reduce <= 0 {
		return p.Capacity
	}
	reduced := 0.0
	for _, cut := range drSimPumpUnitCuts(p, p.Reduce) {
		reduced += cut.Reduced
	}
	return math.Max(0, p.Capacity-reduced)
}

func drSimPumpRuntimeOrder(hours []float64, count int) []int {
	order := make([]int, count)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		left, right := order[i], order[j]
		leftHours, rightHours := 0.0, 0.0
		if left < len(hours) {
			leftHours = hours[left]
		}
		if right < len(hours) {
			rightHours = hours[right]
		}
		return leftHours > rightHours
	})
	return order
}

type drOvAcc struct {
	open, count, hours int
	vol                float64
	intermittent, key  bool
}

func (a *drOvAcc) overflow(v float64) {
	a.open++
	a.hours++
	a.vol += v
}

func (a *drOvAcc) dry() {
	if a.open == 0 {
		return
	}
	if !(a.intermittent && a.open < 2) {
		a.count++
	}
	a.open = 0
}

func drSimSplitOverflow(z *drSimZone, ov float64, hit map[string]float64) {
	if len(z.CSOs) == 0 {
		hit["z"+fmt.Sprint(z.ID)] += ov
		return
	}
	sum := 0
	for _, c := range z.CSOs {
		if c.Diameter > 0 {
			sum += c.Diameter
		}
	}
	if sum <= 0 {
		each := ov / float64(len(z.CSOs))
		for _, c := range z.CSOs {
			hit["c"+fmt.Sprint(c.ID)] += each
		}
		return
	}
	for _, c := range z.CSOs {
		w := c.Diameter
		if w < 0 {
			w = 0
		}
		hit["c"+fmt.Sprint(c.ID)] += ov * float64(w) / float64(sum)
	}
}

func drCloneZones(zones []drSimZone) []drSimZone {
	out := make([]drSimZone, len(zones))
	for i := range zones {
		out[i] = zones[i]
		out[i].Pumps = append([]drSimPump(nil), zones[i].Pumps...)
		out[i].Pools = append([]drSimPool(nil), zones[i].Pools...)
		out[i].CSOs = append([]drSimCSO(nil), zones[i].CSOs...)
	}
	return out
}

func drFindSimPump(zones []drSimZone, id uint) (zi, pi int, ok bool) {
	for i := range zones {
		for j := range zones[i].Pumps {
			if zones[i].Pumps[j].ID == id {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

func drFindSimPool(zones []drSimZone, id uint) (zi, pi int, ok bool) {
	for i := range zones {
		for j := range zones[i].Pools {
			if zones[i].Pools[j].ID == id {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

func drFindSimLink(links []drSimLink, from, to uint) (drSimLink, bool) {
	for _, l := range links {
		if l.From == from && l.To == to && l.Capacity > 0 {
			return l, true
		}
	}
	return drSimLink{}, false
}

// drApplySimActions 把草稿动作写进 zones 的削减比例和调蓄可用容积，并给出受台账约束的分流。
// 校验已在调用前完成。没有互联边的分流只进 warnings，不改变水量。
func drApplySimActions(zones []drSimZone, links []drSimLink, actions []drSimActionIn) (applied []drSimApplied, warns []string, diverts []drSimDivert) {
	applied = []drSimApplied{}
	warns = []string{}
	for _, a := range actions {
		switch a.Action {
		case "减泵":
			_, _, ok := drFindSimPump(zones, a.TargetID)
			if !ok {
				continue
			}
			pct := a.Params.ReducePct
			var target drSimPump
			for _, zone := range zones {
				for _, pump := range zone.Pumps {
					if pump.ID == a.TargetID {
						target = pump
					}
				}
			}
			selected := []string{}
			for zi := range zones {
				for pi := range zones[zi].Pumps {
					pump := &zones[zi].Pumps[pi]
					if pump.ID != target.ID && (target.SeriesKey == "" || pump.SeriesKey != target.SeriesKey) {
						continue
					}
					if pump.ID != target.ID && pump.Kind != "sewage" && pump.Kind != "integrated" {
						continue
					}
					if pump.Reduce < pct {
						pump.Reduce = pct
					}
					selected = append(selected, fmt.Sprint(pump.ID))
				}
			}
			groupNote := "仅本泵站"
			if target.SeriesKey != "" && len(selected) > 1 {
				groupNote = "按管段连通组同开"
			}
			runtimeNote := "按累计运行时长优先降载"
			unitCuts := drSimPumpUnitCuts(target, pct)
			priority := make([]string, 0, len(unitCuts))
			for _, cut := range unitCuts {
				priority = append(priority, fmt.Sprintf("#%d %.0fh降载%.0f%%", cut.Index+1, cut.RuntimeHours, cut.Reduced/cut.Capacity*100))
			}
			if len(priority) > 0 {
				runtimeNote += "：" + strings.Join(priority, " → ")
			}
			if target.RuntimeSource == "deterministic_demo" {
				runtimeNote += "（演示时长）"
			}
			if target.RuntimeQuality == "stale" {
				runtimeNote += "（上报过期）"
			}
			applied = append(applied, drSimApplied{Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID,
				Detail: fmt.Sprintf("X23 %s：泵站 %s 同步减载 %.0f%%；%s", groupNote, strings.Join(selected, ","), pct, runtimeNote)})
		case "分流":
			lk, ok := drFindSimLink(links, a.TargetID, a.Params.ToPlantID)
			if !ok {
				warns = append(warns, fmt.Sprintf("厂 %d → 厂 %d 没有台账互联边，分流未落地（X25 不硬造）", a.TargetID, a.Params.ToPlantID))
				continue
			}
			diverts = append(diverts, drSimDivert{From: a.TargetID, To: a.Params.ToPlantID, Pct: a.Params.DivertPct, Cap: lk.Capacity})
			applied = append(applied, drSimApplied{Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID,
				Detail: fmt.Sprintf("沿台账边转出 %.0f%%，输送能力上限 %.0f m³/h；依据 %s", a.Params.DivertPct, drRound2(lk.Capacity), lk.Source)})
		case "预降":
			if zi, pi, ok := drFindSimPump(zones, a.TargetID); ok {
				p := zones[zi].Pumps[pi]
				freed := math.Max(0, p.Level-a.Params.TargetLevelM) / drSimMaxDepth * p.Capacity * 0.5
				zones[zi].StorageAvail += freed
				applied = append(applied, drSimApplied{Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID,
					Detail: fmt.Sprintf("前池由 %.2fm 预降至 %.2fm，腾出管网容积约 %.0f m³（%s）", p.Level, a.Params.TargetLevelM, freed, drSimCaliber)})
				continue
			}
			if zi, pi, ok := drFindSimPool(zones, a.TargetID); ok {
				pool := &zones[zi].Pools[pi]
				if pool.LevelQuality == "missing" || pool.LevelQuality == "stale" {
					warns = append(warns, fmt.Sprintf("调蓄池 #%d 水位%s，预降模拟未应用", pool.ID, pool.LevelQuality))
					continue
				}
				targetStored := dispClamp(drCurveVolume(pool.Curve, a.Params.TargetLevelM, pool.Capacity), 0, pool.Capacity)
				freed := math.Max(0, pool.Stored-targetStored)
				pool.Stored = math.Max(0, pool.Stored-freed)
				pool.Level = a.Params.TargetLevelM
				zones[zi].StorageAvail += freed
				applied = append(applied, drSimApplied{Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID,
					Detail: fmt.Sprintf("按%s曲线预降至 %.2fm，腾出约 %.0f m³（%s）", pool.CurveSource, a.Params.TargetLevelM, freed, drSimCaliber)})
			}
		case "调蓄":
			zi, pi, ok := drFindSimPool(zones, a.TargetID)
			if !ok {
				continue
			}
			pool := &zones[zi].Pools[pi]
			if pool.LevelQuality == "missing" || pool.LevelQuality == "stale" {
				warns = append(warns, fmt.Sprintf("调蓄池 #%d 水位%s，调蓄模拟未应用", pool.ID, pool.LevelQuality))
				continue
			}
			rel := 0.0
			detail := ""
			if a.Params.ReleasePct > 0 {
				rel = pool.Stored * a.Params.ReleasePct / 100
				detail = fmt.Sprintf("预放空已蓄水量的 %.0f%%，约 %.0f m³（%s）", a.Params.ReleasePct, rel, drSimCaliber)
			} else {
				targetStored := dispClamp(drCurveVolume(pool.Curve, a.Params.TargetLevelM, pool.Capacity), 0, pool.Capacity)
				rel = math.Max(0, pool.Stored-targetStored)
				if rel > pool.Stored {
					rel = pool.Stored
				}
				detail = fmt.Sprintf("按%s曲线由 %.2fm 降至 %.2fm，腾出约 %.0f m³（%s）", pool.CurveSource, pool.Level, a.Params.TargetLevelM, rel, drSimCaliber)
			}
			pool.Stored = math.Max(0, pool.Stored-rel)
			if a.Params.ReleasePct > 0 {
				pool.Level = drCurveLevel(pool.Curve, pool.Stored, pool.Capacity)
			} else {
				pool.Level = a.Params.TargetLevelM
			}
			zones[zi].StorageAvail += rel
			applied = append(applied, drSimApplied{Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID, Detail: detail})
		}
	}
	return applied, warns, diverts
}

func drRoundSide(s drSimSide) drSimSide {
	s.OverflowVolume = drRound2(s.OverflowVolume)
	s.PumpEnergyKwh = drRound2(s.PumpEnergyKwh)
	for i := range s.PlantPeaks {
		s.PlantPeaks[i].PeakLoadPct = drRound2(s.PlantPeaks[i].PeakLoadPct)
	}
	for i := range s.Hourly {
		s.Hourly[i].RainMm = drRound2(s.Hourly[i].RainMm)
		s.Hourly[i].OverflowVolume = drRound2(s.Hourly[i].OverflowVolume)
		for j := range s.Hourly[i].Plants {
			s.Hourly[i].Plants[j].Inflow = drRound2(s.Hourly[i].Plants[j].Inflow)
			s.Hourly[i].Plants[j].LoadPct = drRound2(s.Hourly[i].Plants[j].LoadPct)
		}
	}
	return s
}

func drSimDeltaOf(base, draft drSimSide) drSimDelta {
	d := drSimDelta{
		OverflowCount:  draft.OverflowCount - base.OverflowCount,
		OverflowVolume: drRound2(draft.OverflowVolume - base.OverflowVolume),
		PumpEnergyKwh:  drRound2(draft.PumpEnergyKwh - base.PumpEnergyKwh),
		Peaks:          []drSimPeakDelta{},
	}
	bm := map[uint]float64{}
	for _, p := range base.PlantPeaks {
		bm[p.PlantID] = p.PeakLoadPct
	}
	for _, p := range draft.PlantPeaks {
		d.Peaks = append(d.Peaks, drSimPeakDelta{PlantID: p.PlantID, Name: p.Name, PeakLoadPct: drRound2(p.PeakLoadPct - bm[p.PlantID])})
	}
	return d
}

func drForecastRain(keys []int64, rain map[int64]float64, n int) []float64 {
	vals := make([]float64, 0, n)
	if len(keys) > n {
		keys = keys[len(keys)-n:]
	}
	for _, k := range keys {
		vals = append(vals, rain[k])
	}
	for len(vals) < n {
		vals = append([]float64{0}, vals...)
	}
	return vals
}

func (h *H) drPlantLinkNote(ids []uint) string {
	links := h.drPlantLedgerEdges(ids)
	if len(links) > 0 {
		return fmt.Sprintf("可见厂间互联 %d 条，仅由跨厂 pipe_segments 与两端 manholes 台账证实，分流不超过管径估算输送能力。", len(links))
	}
	return "当前权限范围内没有 pipe_segments 跨厂管段及两端 manholes 厂属关系；未生成互联边或调水路线（X25）。"
}

func (h *H) drSimSeriesGroups(ids []uint, stations []model.PumpStation) map[uint]string {
	groups := map[uint]string{}
	stationAt := map[uint][]model.PumpStation{}
	stationByID := map[uint]model.PumpStation{}
	for _, s := range stations {
		if (s.Kind == "sewage" || s.Kind == "integrated") && s.ManholeID > 0 {
			stationAt[s.ManholeID] = append(stationAt[s.ManholeID], s)
		}
	}
	if len(stationAt) < 2 {
		return groups
	}
	var manholes []model.Manhole
	h.DB.Where("plant_id IN ?", ids).Find(&manholes)
	manholeIDs := make([]uint, 0, len(manholes))
	for _, m := range manholes {
		manholeIDs = append(manholeIDs, m.ID)
	}
	var segments []model.PipeSegment
	h.DB.Where("up_id IN ? AND down_id IN ? AND up_id <> down_id", manholeIDs, manholeIDs).Order("id").Find(&segments)
	down := map[uint][]uint{}
	for _, seg := range segments {
		down[seg.UpID] = append(down[seg.UpID], seg.DownID)
	}
	parent := map[uint]uint{}
	for _, colocated := range stationAt {
		for _, s := range colocated {
			parent[s.ID] = s.ID
			stationByID[s.ID] = s
		}
	}
	var root func(uint) uint
	root = func(id uint) uint {
		if parent[id] != id {
			parent[id] = root(parent[id])
		}
		return parent[id]
	}
	union := func(a, b uint) {
		ra, rb := root(a), root(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	for _, colocated := range stationAt {
		for i := 1; i < len(colocated); i++ {
			union(colocated[0].ID, colocated[i].ID)
		}
	}
	for _, first := range stationByID {
		start := first.ManholeID
		seen, queue := map[uint]bool{start: true}, []uint{start}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, next := range down[cur] {
				if seen[next] {
					continue
				}
				seen[next] = true
				queue = append(queue, next)
				if next == start {
					continue
				}
				for _, last := range stationAt[next] {
					if first.ID != last.ID {
						union(first.ID, last.ID)
					}
				}
			}
		}
	}
	counts := map[uint]int{}
	for id := range stationByID {
		counts[root(id)]++
	}
	for id, s := range stationByID {
		if counts[root(id)] > 1 {
			groups[s.ID] = fmt.Sprintf("series-%d", root(id))
		}
	}
	return groups
}

func (h *H) drSimWorld(ids []uint, now time.Time) drSimWorld {
	w := drSimWorld{Stations: map[uint]drSimStation{}, PlantSet: map[uint]bool{}, CurveSources: []dispCurveSource{}}
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	var stations []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&stations)
	var csos []model.Outfall
	h.DB.Where("plant_id IN ? AND kind = ?", ids, "cso").Order("id").Find(&csos)
	var pris []DrOverflowPriority
	h.DB.Where("plant_id IN ?", ids).Find(&pris)
	curves := h.dispStorageCurves(ids)
	links := h.drPlantLedgerEdges(ids)
	levelPoints := h.dispLevelPoints(ids)
	_, rainHours, _ := h.drRainHourly(ids, 6)
	rain6 := 0.0
	for _, value := range rainHours {
		rain6 += value
	}
	pumpSignals := h.dispPumpSignals(stations, now, rain6)
	seriesGroups := h.drSimSeriesGroups(ids, stations)

	priKey := map[string]DrOverflowPriority{}
	for _, p := range pris {
		priKey[p.ObjectType+":"+fmt.Sprint(p.ObjectID)] = p
	}
	curveAt := map[uint][]drCurvePt{}
	for id, curve := range curves {
		curveAt[id] = curve.Points
	}
	areaOf := map[uint]float64{}
	for _, z := range zones {
		areaOf[z.PlantID] += z.AreaKm2
	}
	zoneIdx := map[uint]int{}
	for _, z := range zones {
		pr := priKey["zone:"+fmt.Sprint(z.ID)]
		lv, inter := drDispatchPriorityAt(pr.Level, pr.PeriodRule, now)
		if pr.ID == 0 {
			lv, inter = "一般", false
		}
		w.Zones = append(w.Zones, drSimZone{
			ID: z.ID, PlantID: z.PlantID, Name: z.Name, AreaKm2: z.AreaKm2,
			Priority: lv, Intermittent: inter,
		})
		zoneIdx[z.ID] = len(w.Zones) - 1
	}
	for _, p := range plants {
		name := p.ShortName
		if name == "" {
			name = p.Name
		}
		w.Plants = append(w.Plants, drSimPlant{ID: p.ID, Name: name, CapH: p.Capacity * 10000 / 24})
		w.PlantSet[p.ID] = true
	}
	plantCap := map[uint]float64{}
	for _, p := range w.Plants {
		plantCap[p.ID] = p.CapH
	}
	for i := range w.Zones {
		z := &w.Zones[i]
		share := 1.0
		if areaOf[z.PlantID] > 0 {
			share = z.AreaKm2 / areaOf[z.PlantID]
		} else {
			n := 0
			for _, q := range w.Zones {
				if q.PlantID == z.PlantID {
					n++
				}
			}
			if n > 0 {
				share = 1 / float64(n)
			}
		}
		z.Dry = plantCap[z.PlantID] * drSimDryFactor * share
	}
	for _, s := range stations {
		w.Stations[s.ID] = drSimStation{ID: s.ID, PlantID: s.PlantID, Kind: s.Kind, Name: s.Name}
		zi, ok := zoneIdx[s.ZoneID]
		if !ok {
			continue
		}
		if s.Kind == "storage" {
			levelSignal := h.dispStationLevelSignal(s, levelPoints, now)
			level := s.Level
			if levelSignal.Value != nil {
				level = *levelSignal.Value
			}
			stored := drCurveVolume(curveAt[s.ID], level, s.Capacity)
			if levelSignal.Quality == "missing" || levelSignal.Quality == "stale" {
				level = drSimMaxDepth
				stored = s.Capacity
			}
			if stored > s.Capacity {
				stored = s.Capacity
			}
			if stored < 0 {
				stored = 0
			}
			curve := curves[s.ID]
			if curve.Source == "" {
				curve.Source, curve.Quality = "formula", "estimated"
			}
			w.Zones[zi].Pools = append(w.Zones[zi].Pools, drSimPool{ID: s.ID, Capacity: s.Capacity, Stored: stored, Level: level, Curve: append([]drCurvePt(nil), curveAt[s.ID]...), CurveSource: curve.Source, LevelQuality: levelSignal.Quality})
			w.Zones[zi].StorageAvail += s.Capacity - stored
			w.CurveSources = append(w.CurveSources, dispCurveSource{PoolID: s.ID, Source: curve.Source, Quality: curve.Quality, LevelSource: levelSignal.Source, LevelQuality: levelSignal.Quality, LevelLinked: levelSignal.Linked})
			continue
		}
		levelSignal := h.dispStationLevelSignal(s, levelPoints, now)
		level := s.Level
		if levelSignal.Value != nil {
			level = *levelSignal.Value
		}
		signal := pumpSignals[s.ID]
		w.Zones[zi].Pumps = append(w.Zones[zi].Pumps, drSimPump{
			ID: s.ID, Kind: s.Kind, Name: s.Name, Capacity: s.Capacity, Level: level, PumpCount: s.PumpCount,
			RuntimeHours: signal.RuntimeHours, RuntimeSource: signal.RuntimeSource, RuntimeQuality: signal.RuntimeQuality, SeriesKey: seriesGroups[s.ID],
			KwhPerM3: drPumpKwhPerM3(s.ID, s.Kind),
		})
	}
	for _, o := range csos {
		zi, ok := zoneIdx[o.ZoneID]
		if !ok {
			continue
		}
		pr := priKey["cso:"+fmt.Sprint(o.ID)]
		lv, _ := drDispatchPriorityAt(pr.Level, pr.PeriodRule, now)
		if pr.ID == 0 {
			lv = "一般"
		}
		w.Zones[zi].CSOs = append(w.Zones[zi].CSOs, drSimCSO{ID: o.ID, Diameter: o.Diameter, Priority: lv})
	}
	for _, l := range links {
		w.Links = append(w.Links, drSimLink{From: l.From, To: l.To, Capacity: l.Capacity, Source: l.Source})
	}
	return w
}

func drPumpKwhPerM3(id uint, kind string) float64 {
	return 2.725 * drPumpHead(id, kind) / drSimEta / 1000
}

type drCurvePt struct {
	Level, Volume float64
}

// drCurveVolume 按水位在曲线上线性插值。没有曲线时退回 V = 容积 × 水位/4.5（同样是演示口径）。
func drCurveVolume(pts []drCurvePt, level, cap float64) float64 {
	if len(pts) == 0 {
		if cap <= 0 {
			return 0
		}
		r := level / drSimMaxDepth
		if r < 0 {
			r = 0
		}
		if r > 1 {
			r = 1
		}
		return cap * r
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].Level < pts[j].Level })
	if level <= pts[0].Level {
		return pts[0].Volume
	}
	last := pts[len(pts)-1]
	if level >= last.Level {
		return last.Volume
	}
	for i := 1; i < len(pts); i++ {
		if level <= pts[i].Level {
			a, b := pts[i-1], pts[i]
			if b.Level == a.Level {
				return b.Volume
			}
			t := (level - a.Level) / (b.Level - a.Level)
			return a.Volume + t*(b.Volume-a.Volume)
		}
	}
	return last.Volume
}

func drCurveLevel(pts []drCurvePt, volume, cap float64) float64 {
	if len(pts) == 0 {
		if cap <= 0 {
			return 0
		}
		return dispClamp(volume/cap*drSimMaxDepth, 0, drSimMaxDepth)
	}
	ordered := append([]drCurvePt(nil), pts...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Volume < ordered[j].Volume })
	if volume <= ordered[0].Volume {
		return ordered[0].Level
	}
	last := ordered[len(ordered)-1]
	if volume >= last.Volume {
		return last.Level
	}
	for i := 1; i < len(ordered); i++ {
		if volume <= ordered[i].Volume {
			a, b := ordered[i-1], ordered[i]
			if b.Volume <= a.Volume {
				return b.Level
			}
			ratio := (volume - a.Volume) / (b.Volume - a.Volume)
			return a.Level + ratio*(b.Level-a.Level)
		}
	}
	return last.Level
}

func drValidateSimActions(w drSimWorld, actions []drSimActionIn) (int, string) {
	if len(actions) > 20 {
		return 400, "参数错误"
	}
	for _, a := range actions {
		switch a.Action {
		case "减泵", "分流", "预降", "调蓄":
		default:
			return 400, "动作仅支持减泵、分流、预降、调蓄"
		}
		switch a.TargetType {
		case "pump", "storage", "plant":
		default:
			return 400, "调度对象类型仅支持 pump、storage、plant"
		}
		pctOK := func(v float64) bool { return v > 0 && v <= 100 }
		switch a.Action {
		case "减泵":
			if a.TargetType != "pump" {
				return 400, "减泵的对象类型应为 pump"
			}
			st, ok := w.Stations[a.TargetID]
			if !ok {
				return 403, "调度对象不在权限范围内"
			}
			if st.Kind == "storage" {
				return 400, "调蓄池不支持减泵"
			}
			if !pctOK(a.Params.ReducePct) {
				return 400, "减泵比例应在 0–100 之间"
			}
		case "分流":
			if a.TargetType != "plant" {
				return 400, "分流的对象类型应为 plant"
			}
			if !w.PlantSet[a.TargetID] || !w.PlantSet[a.Params.ToPlantID] {
				return 403, "调度对象不在权限范围内"
			}
			if a.TargetID == a.Params.ToPlantID {
				return 400, "分流去向不能是本厂"
			}
			if !pctOK(a.Params.DivertPct) {
				return 400, "分流比例应在 0–100 之间"
			}
		case "预降":
			if a.TargetType != "pump" && a.TargetType != "storage" {
				return 400, "预降的对象类型应为 pump 或 storage"
			}
			st, ok := w.Stations[a.TargetID]
			if !ok {
				return 403, "调度对象不在权限范围内"
			}
			if a.TargetType == "storage" && st.Kind != "storage" {
				return 400, "预降对象与类型不一致"
			}
			if a.TargetType == "pump" && st.Kind == "storage" {
				return 400, "调蓄池预降请使用 storage"
			}
			if a.Params.TargetLevelM < 0 || a.Params.TargetLevelM > 10 {
				return 400, "目标液位应在 0–10 m"
			}
		case "调蓄":
			if a.TargetType != "storage" {
				return 400, "调蓄的对象类型应为 storage"
			}
			st, ok := w.Stations[a.TargetID]
			if !ok {
				return 403, "调度对象不在权限范围内"
			}
			if st.Kind != "storage" {
				return 400, "调蓄对象不是调蓄池"
			}
			if a.Params.ReleasePct == 0 && a.Params.TargetLevelM == 0 {
				return 400, "请给出 releasePct 或 targetLevelM"
			}
			if a.Params.ReleasePct != 0 && !pctOK(a.Params.ReleasePct) {
				return 400, "放空比例应在 0–100 之间"
			}
			if a.Params.TargetLevelM < 0 || a.Params.TargetLevelM > 10 {
				return 400, "目标液位应在 0–10 m"
			}
		}
	}
	return 0, ""
}

func (h *H) drDispatchSimulate(c *gin.Context) {
	var in struct {
		Actions []drSimActionIn `json:"actions"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&in); err != nil {
			resp.Fail(c, 400, "参数错误")
			return
		}
	}
	if in.Actions == nil {
		in.Actions = []drSimActionIn{}
	}
	ids := mw.Get(c).PlantIDs
	now := time.Now()
	w := h.drSimWorld(ids, now)
	if code, msg := drValidateSimActions(w, in.Actions); code != 0 {
		resp.Fail(c, code, msg)
		return
	}
	keys, rainMap, _ := h.drRainHourly(ids, 24)
	rain := drForecastRain(keys, rainMap, drSimHours)
	start := now.Truncate(time.Hour)
	draftZones := drCloneZones(w.Zones)
	applied, warns, diverts := drApplySimActions(draftZones, w.Links, in.Actions)
	base := drRoundSide(drSimCompute(w.Plants, w.Zones, rain, nil, start))
	base.Label = "不调度"
	draft := drRoundSide(drSimCompute(w.Plants, draftZones, rain, diverts, start))
	draft.Label = "草稿方案"
	fc := make([]drSimRain, drSimHours)
	for i := 0; i < drSimHours; i++ {
		fc[i] = drSimRain{Hour: i + 1, TS: start.Add(time.Duration(i+1) * time.Hour), Mm: drRound2(rain[i])}
	}
	if applied == nil {
		applied = []drSimApplied{}
	}
	if warns == nil {
		warns = []string{}
	}
	note := "未来 6 小时对比为" + drSimCaliber + "。" +
		"水量 = 降雨(mm)×片区面积(km²)×1000×径流系数 0.55 + 旱天基流 − 本小时调蓄消纳 − 提升能力；" +
		"旱天基流按厂设计小时能力的 62% 再按片区面积分摊。厂级另计上下级排量差。" +
		"未来降雨没有预报源，用近 6 小时逐时面雨量顺延，不足 6 小时的前置补 0。" +
		"泵站电耗 = 提升水量 × 2.725×扬程/效率/1000，效率取 0.70；调蓄水位换算与总览共用 drCurveVolume，来源见 curveSources。" +
		drSimRuleText().X23 + drSimRuleText().X24 + drSimRuleText().X27 +
		h.drPlantLinkNote(ids)
	resp.OK(c, drSimResp{
		Note: note, Caliber: drSimCaliber, HorizonH: drSimHours, RainForecast: fc,
		Baseline: base, Draft: draft, Delta: drSimDeltaOf(base, draft),
		Applied: applied, Warnings: warns, Rules: drSimRuleText(), LinkCount: len(w.Links),
		Source: "pipe_segments+manholes+monitor_readings+dr_storage_curves+rain", Quality: "mixed", CurveSources: w.CurveSources,
	})
}

// ---------- 指令效果 ----------

var (
	drPlanReduceRe = regexp.MustCompile(`(?:减泵|降频|削减)\s*([0-9]+(?:\.[0-9]+)?)%`)
	drPlanFillRe   = regexp.MustCompile(`(?:放空至|纳蓄至)\s*([0-9]+(?:\.[0-9]+)?)%\s*库容`)
	drPlanLevelRe  = regexp.MustCompile(`液位(?:降至|目标|上限(?:放宽至)?)\s*([0-9]+(?:\.[0-9]+)?)\s*m`)
)

type drPlan struct {
	Metric string
	Value  float64
	Unit   string
	OK     bool
}

// drParseDispatchPlan 从指令原文取一个计划值。同时写了减泵和液位时，以减泵/削减为准。
func drParseDispatchPlan(cmd string) drPlan {
	if m := drPlanReduceRe.FindStringSubmatch(cmd); m != nil {
		return drPlan{Metric: "reduce", Value: drParseNum(m[1]), Unit: "%", OK: true}
	}
	if m := drPlanFillRe.FindStringSubmatch(cmd); m != nil {
		return drPlan{Metric: "fill", Value: drParseNum(m[1]), Unit: "%", OK: true}
	}
	if m := drPlanLevelRe.FindStringSubmatch(cmd); m != nil {
		return drPlan{Metric: "level", Value: drParseNum(m[1]), Unit: "m", OK: true}
	}
	return drPlan{Metric: "none"}
}

func drParseNum(s string) float64 {
	var v float64
	fmt.Sscanf(s, "%f", &v)
	return v
}

type drEffOrder struct {
	ID         uint      `json:"id"`
	Code       string    `json:"code"`
	PlantID    uint      `json:"plantId"`
	PlantName  string    `json:"plantName,omitempty"`
	TargetType string    `json:"targetType"`
	TargetID   uint      `json:"targetId"`
	TargetName string    `json:"targetName"`
	Command    string    `json:"command"`
	Status     string    `json:"status"`
	Reason     string    `json:"reason"`
	Issuer     string    `json:"issuer"`
	FromAI     bool      `json:"fromAi"`
	CreatedAt  time.Time `json:"createdAt"`
}

type drEffPoint struct {
	Source       string             `json:"source"`
	IsDemo       bool               `json:"isDemo"`
	AsOf         *time.Time         `json:"asOf"`
	LevelMeta    t29cmdReviewNumber `json:"levelMeta"`
	FlowMeta     t29cmdReviewNumber `json:"flowMeta"`
	OverflowMeta t29cmdReviewNumber `json:"overflowMeta"`
	TS           time.Time          `json:"ts"`
	Level        *float64           `json:"level"`
	Flow         *float64           `json:"flow"`
	Overflow     *float64           `json:"overflow"`
	FlowSource   string             `json:"flowSource,omitempty"`
}

type drEffSummary struct {
	AvgLevel       *float64           `json:"avgLevel"`
	AvgFlow        *float64           `json:"avgFlow"`
	OverflowVolume *float64           `json:"overflowVolume"`
	OverflowCount  *int               `json:"overflowCount"`
	OverflowMeta   t29cmdReviewNumber `json:"overflowMeta"`
	CountMeta      t29cmdReviewNumber `json:"overflowCountMeta"`
	Source         string             `json:"source"`
	IsDemo         bool               `json:"isDemo"`
	AsOf           *time.Time         `json:"asOf"`
}

type drEffWindow struct {
	From    time.Time    `json:"from"`
	To      time.Time    `json:"to"`
	Series  []drEffPoint `json:"series"`
	Summary drEffSummary `json:"summary"`
}

type drEffDev struct {
	IsDemo     bool       `json:"isDemo"`
	AsOf       *time.Time `json:"asOf"`
	Note       string     `json:"note"`
	Metric     string     `json:"metric"`
	Plan       *float64   `json:"plan"`
	PlanUnit   string     `json:"planUnit"`
	Actual     *float64   `json:"actual"`
	ActualUnit string     `json:"actualUnit"`
	Diff       *float64   `json:"diff"`
	DiffPct    *float64   `json:"diffPct"`
	Source     string     `json:"source"`
}

type drEffResp struct {
	Effects      t29cmdDispatchEffects `json:"effects"`
	AnchorSource string                `json:"anchorSource"`
	Note         string                `json:"note"`
	Caliber      string                `json:"caliber"`
	Order        drEffOrder            `json:"order"`
	Anchor       time.Time             `json:"anchor"`
	Deviation    drEffDev              `json:"deviation"`
	Before       drEffWindow           `json:"before"`
	After        drEffWindow           `json:"after"`
}

func drEffMean(series []drEffPoint, pick func(drEffPoint) *float64) *float64 {
	sum, n := 0.0, 0.0
	for _, p := range series {
		v := pick(p)
		if v == nil {
			continue
		}
		sum += *v
		n++
	}
	if n == 0 {
		return nil
	}
	r := drRound2(sum / n)
	return &r
}

func drEffSummarize(series []drEffPoint) drEffSummary {
	s := drEffSummary{AvgLevel: drEffMean(series, func(p drEffPoint) *float64 { return p.Level }), AvgFlow: drEffMean(series, func(p drEffPoint) *float64 { return p.Flow }), Source: "missing", OverflowMeta: t29cmdMissingNumber("m³"), CountMeta: t29cmdMissingNumber("event")}
	volume, count, coverage := 0.0, 0, 0
	ongoing := false
	for _, p := range series {
		if p.AsOf != nil && (s.AsOf == nil || p.AsOf.After(*s.AsOf)) {
			s.AsOf = p.AsOf
		}
		if p.Level != nil || p.Flow != nil {
			s.Source = "estimated"
			s.IsDemo = true
		}
		if p.Overflow == nil {
			ongoing = false
			continue
		}
		coverage++
		volume += *p.Overflow
		positive := *p.Overflow > 0
		if positive && !ongoing {
			count++
		}
		ongoing = positive
	}
	if coverage > 0 {
		volume = drRound2(volume)
		s.OverflowVolume = &volume
		s.OverflowCount = &count
		var asOf *time.Time
		for _, p := range series {
			if p.AsOf != nil && (asOf == nil || p.AsOf.After(*asOf)) {
				asOf = p.AsOf
			}
		}
		s.OverflowMeta = t29cmdReviewNumber{Value: &volume, Unit: "m³", Source: "estimated", IsDemo: true, AsOf: asOf}
		countValue := float64(count)
		s.CountMeta = t29cmdReviewNumber{Value: &countValue, Unit: "event", Source: "estimated", IsDemo: true, AsOf: asOf}
	}
	return s
}

// drEffDeviation D07：计划值对实际值。液位、库容看执行后窗口的均值；削减比例看前后流量均值之差。
func drEffDeviation(plan drPlan, before, after []drEffPoint, status, source string) drEffDev {
	d := drEffDev{Metric: plan.Metric, Source: source, IsDemo: source == "estimated" || source == "seed", PlanUnit: plan.Unit, ActualUnit: plan.Unit}
	for _, point := range after {
		if point.AsOf != nil && (d.AsOf == nil || point.AsOf.After(*d.AsOf)) {
			d.AsOf = point.AsOf
		}
	}
	if plan.OK {
		v := drRound2(plan.Value)
		d.Plan = &v
	} else {
		d.Metric = "none"
		d.Note = "指令原文没有可解析的计划值（液位、库容或削减比例）。"
	}
	switch {
	case status == "draft" || status == "issued" || status == "rejected":
		extra := "指令状态为 " + status + "，尚无已完成的执行；窗口数据仅作对照。"
		if d.Note == "" {
			d.Note = extra
		} else {
			d.Note += extra
		}
	default:
		if d.Note == "" {
			d.Note = "实际值取锚点之后 6 小时的均值。"
		}
	}
	if !plan.OK {
		return d
	}
	var actual *float64
	switch plan.Metric {
	case "level":
		actual = drEffMean(after, func(p drEffPoint) *float64 { return p.Level })
		d.ActualUnit = "m"
	case "fill":
		if lv := drEffMean(after, func(p drEffPoint) *float64 { return p.Level }); lv != nil {
			r := drRound2(*lv / drSimMaxDepth * 100)
			actual = &r
		}
		d.ActualUnit = "%"
	case "reduce":
		bf := drEffMean(before, func(p drEffPoint) *float64 { return p.Flow })
		af := drEffMean(after, func(p drEffPoint) *float64 { return p.Flow })
		if bf != nil && af != nil && *bf > 0 {
			r := drRound2((*bf - *af) / *bf * 100)
			actual = &r
		}
		d.ActualUnit = "%"
	}
	if actual == nil {
		d.Note += "执行窗口缺少可比较的数据，偏差为空。"
		if source == "" {
			d.Source = "missing"
		}
		return d
	}
	d.Actual = actual
	diff := drRound2(*actual - *d.Plan)
	d.Diff = &diff
	if *d.Plan != 0 {
		pct := drRound2(diff / *d.Plan * 100)
		d.DiffPct = &pct
	}
	return d
}

func (h *H) drEffectSeries(o DrDispatchOrder, cap float64, capH float64) (before, after []drEffPoint, source string) {
	anchor, _ := h.t29cmdExecutionAnchor("drainage", o.ID, o.CreatedAt)
	from, to := anchor.Add(-6*time.Hour), anchor.Add(6*time.Hour)
	levels, flows := map[int][]t29cmdReviewNumber{}, map[int][]t29cmdReviewNumber{}
	add := func(values map[int][]t29cmdReviewNumber, at time.Time, value float64, unit string) {
		if at.Before(from) || !at.Before(to) {
			return
		}
		k := int(math.Floor(at.Sub(anchor).Hours()))
		number := t29cmdNumber(value, unit, "estimated", at)
		if number.Value != nil {
			values[k] = append(values[k], number)
		}
	}
	if o.TargetType == "plant" {
		if h.DB.Migrator().HasTable(&model.MetricPoint{}) {
			var rows []model.MetricPoint
			h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", o.PlantID, "inflow", from, to).Order("ts,id").Find(&rows)
			for _, row := range rows {
				if row.Value >= 0 {
					add(flows, row.TS, row.Value, "m³/h")
				}
			}
		}
	} else if h.DB.Migrator().HasTable(&model.MonitorPoint{}) && h.DB.Migrator().HasTable(&model.MonitorReading{}) {
		var points []model.MonitorPoint
		h.DB.Where("plant_id = ? AND target = ? AND target_id = ? AND kind IN ?", o.PlantID, "pump", o.TargetID, []string{"level", "flow"}).Find(&points)
		ids := []uint{}
		kind := map[uint]string{}
		for _, point := range points {
			ids = append(ids, point.ID)
			kind[point.ID] = point.Kind
		}
		var rows []model.MonitorReading
		if len(ids) > 0 {
			h.DB.Where("point_id IN ? AND ts >= ? AND ts < ?", ids, from, to).Order("ts,id").Find(&rows)
		}
		for _, row := range rows {
			switch kind[row.PointID] {
			case "level":
				add(levels, row.TS, row.Value, "m")
			case "flow":
				if row.Value >= 0 {
					add(flows, row.TS, row.Value, "m³/h")
				}
			}
		}
	}
	mean := func(rows []t29cmdReviewNumber, unit string) t29cmdReviewNumber {
		if len(rows) == 0 {
			return t29cmdMissingNumber(unit)
		}
		sum := 0.0
		at := *rows[0].AsOf
		for _, row := range rows {
			sum += *row.Value
			if row.AsOf.After(at) {
				at = *row.AsOf
			}
		}
		return t29cmdNumber(drRound2(sum/float64(len(rows))), unit, "estimated", at)
	}
	source = "missing"
	build := func(start int) []drEffPoint {
		out := make([]drEffPoint, 0, 6)
		for i := start; i < start+6; i++ {
			l, f := mean(levels[i], "m"), mean(flows[i], "m³/h")
			p := drEffPoint{TS: anchor.Add(time.Duration(i) * time.Hour), Level: l.Value, Flow: f.Value, LevelMeta: l, FlowMeta: f, OverflowMeta: t29cmdMissingNumber("m³"), Source: "missing", FlowSource: f.Source}
			for _, v := range []t29cmdReviewNumber{l, f} {
				if v.Value != nil {
					p.Source = "estimated"
					p.IsDemo = true
					if p.AsOf == nil || v.AsOf.After(*p.AsOf) {
						p.AsOf = v.AsOf
					}
				}
			}
			capacity := cap
			if o.TargetType == "plant" {
				capacity = capH
			}
			if f.Value != nil && capacity > 0 && (o.TargetType == "plant" || l.Value != nil) {
				volume := 0.0
				if *f.Value > capacity && (o.TargetType == "plant" || *l.Value > drSimLevelAlarm) {
					volume = drRound2(*f.Value - capacity)
				}
				p.OverflowMeta = t29cmdNumber(volume, "m³", "estimated", *f.AsOf)
				p.Overflow = p.OverflowMeta.Value
			}
			out = append(out, p)
			if p.Source != "missing" {
				source = "estimated"
			}
		}
		return out
	}
	before = build(-6)
	after = build(0)
	return
}

func (h *H) drDispatchEffect(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var o DrDispatchOrder
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&o).Error != nil {
		resp.Fail(c, 404, "指令不存在")
		return
	}
	names := h.plantNames(ids)
	cap, capH := 0.0, 0.0
	if o.TargetType == "plant" {
		var p model.Plant
		if h.DB.Where("id = ? AND id IN ?", o.TargetID, ids).Limit(1).Find(&p); p.ID > 0 {
			capH = p.Capacity * 10000 / 24
		}
	} else {
		var s model.PumpStation
		if h.DB.Where("id = ? AND plant_id IN ?", o.TargetID, ids).Limit(1).Find(&s); s.ID > 0 {
			cap = s.Capacity
		}
	}
	anchor, anchorSource := h.t29cmdExecutionAnchor("drainage", o.ID, o.CreatedAt)
	before, after, source := h.drEffectSeries(o, cap, capH)
	bw := drEffWindow{From: anchor.Add(-drSimHours * time.Hour), To: anchor, Series: before, Summary: drEffSummarize(before)}
	aw := drEffWindow{From: anchor, To: anchor.Add(drSimHours * time.Hour), Series: after, Summary: drEffSummarize(after)}
	plan := drParseDispatchPlan(o.Command)
	note := "执行效果为" + drSimCaliber + "。效果窗口为执行时刻前后各 6 小时；无执行记录时显式使用创建时刻作对照，完成回执缺少开始回执时标为 completedAt。历史液位、流量缺少来源证明，均标为 estimated；缺测不补流量。溢流仅为有读数时的能力差估算，连续正值段计一次，不作为实测告警或考核。COD 负荷与易涝点水深见 effects，均附来源。"
	deviation := drEffDeviation(plan, before, after, o.Status, source)
	if anchorSource == "createdAt" {
		deviation.Actual = nil
		deviation.Diff = nil
		deviation.DiffPct = nil
		deviation.Note = "尚无执行时刻，暂不计算执行偏差。"
	}
	resp.OK(c, drEffResp{
		Note: note, Caliber: "执行前后 6h 来源分层对照", AnchorSource: anchorSource, Effects: t29cmdDispatchEffectsFor(h.DB, o.PlantID, o.TargetType, o.TargetID, anchor, anchorSource),
		Order: drEffOrder{
			ID: o.ID, Code: o.Code, PlantID: o.PlantID, PlantName: names[o.PlantID],
			TargetType: o.TargetType, TargetID: o.TargetID, TargetName: o.TargetName,
			Command: o.Command, Status: o.Status, Reason: o.Reason, Issuer: o.Issuer,
			FromAI: o.FromAI, CreatedAt: o.CreatedAt,
		},
		Anchor: anchor, Deviation: deviation,
		Before: bw, After: aw,
	})
}
