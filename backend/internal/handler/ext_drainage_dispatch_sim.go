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
	"sort"
	"strings"
	"time"

	"swplatform/internal/model"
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
	drSeedOverflowPriority(h)
	drSeedPlantLinks(h)
	drSeedStorageCurves(h)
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

// drSeedDispatchHistory 补

// 中间提交引用尚未在本提交使用的常量，避免未使用声明。最终提交没有这段。
var _ = []any{drSimRunoff, drSimDryFactor, drSimEta, drSimLevelAlarm, drSimHours, drSimHistDays, drSimHistPrefix}
