// ext_metric_dict.go T25 第 0 批：指标字典补充与排污许可证限值（wwtp_permit_limits）。
//
// MetricDef 只有 code/name/unit/category/agg/synonyms/limit，没有单独的口径、限值来源列。
// 不改表结构，口径说明与限值来源写在 synonyms（varchar 255）里。
// 挂载：drMigrate 开头调用 mdMigrate，不改 handler.go / model / seed。
package handler

import (
	"log"
	"math"
	"strings"
	"time"

	"swplatform/internal/model"
)

// WwtpPermitLimit 污水厂排污许可证限值。日均、瞬时、冬季分列，不能再用一个限值同时判两种统计。
type WwtpPermitLimit struct {
	model.Base
	PlantID      uint      `gorm:"uniqueIndex:uk_wwtp_permit,priority:1" json:"plantId"`
	Factor       string    `gorm:"size:32;uniqueIndex:uk_wwtp_permit,priority:2" json:"factor"`
	DailyLimit   float64   `json:"dailyLimit"`
	InstantLimit float64   `json:"instantLimit"`
	WinterLimit  float64   `json:"winterLimit"` // 水温 ≤ WinterTempC 时的括号值；0 表示无冬季限值
	WinterTempC  float64   `json:"winterTempC"`
	Source       string    `gorm:"size:255" json:"source"`
	ValidFrom    time.Time `json:"validFrom"`
}

func (WwtpPermitLimit) TableName() string { return "wwtp_permit_limits" }

const (
	// mdPermitSourceTaihu 太湖流域/苏州特别排放限值合规依据。
	mdPermitSourceTaihu = "太湖流域 DB32/1072-2018 特别排放限值（经排污许可证核定）"
	// mdPermitSourceGradeA GB 18918-2002 一级A标准（含修改单）合规依据。
	mdPermitSourceGradeA = "GB 18918-2002 一级A标准（含修改单，经排污许可证核定）"
	// mdLoadBasis 设计规模是万 m³/d，和小时进水比较时先折成 m³/h。
	mdLoadBasis = "负荷率 = 小时进水(m³/h) ÷ (设计规模万m³/d × 10⁴ / 24)"
	// mdRateBasis 达标率按许可证日均值，不按小时值直接除以日均限值。
	mdRateBasis = "达标率 = 未超标日 / 应测日，按许可证日均值判定；瞬时超标次数另计"
	// mdBenchmarkCaliber 对标加权不能当考核结果。
	mdBenchmarkCaliber = "演示口径"
)

// wwtpStdProfile 统一定义污水厂排放标准与日均/瞬时/冬季氨氮限值，确保 wwtp_permit_limits 与 t45_env_permits 一本账对齐。
type wwtpStdProfile struct {
	isGradeA     bool
	stdName      string
	source       string
	codDaily     float64
	codInstant   float64
	nh3Daily     float64
	nh3Instant   float64
	nh3Winter    float64
	nh3WinterTmp float64
	tnDaily      float64
	tnInstant    float64
	tpDaily      float64
	tpInstant    float64
}

func resolveWwtpStdProfile(p model.Plant) wwtpStdProfile {
	std := strings.TrimSpace(p.Standard)
	isGradeA := false
	switch {
	case strings.Contains(std, "特别") || strings.Contains(std, "太湖") || strings.Contains(std, "DB32") || strings.Contains(std, "1072"):
		isGradeA = false
	case strings.Contains(std, "一级A") || strings.Contains(std, "18918"):
		isGradeA = true
	case std == "" && (strings.Contains(p.Name, "虎丘") || strings.Contains(p.Name, "运河南") || strings.Contains(p.ShortName, "虎丘") || strings.Contains(p.ShortName, "运河南")):
		isGradeA = true
	}
	if isGradeA {
		return wwtpStdProfile{
			isGradeA: true, stdName: "GB 18918-2002 一级A标准（含修改单）", source: mdPermitSourceGradeA,
			codDaily: 50, codInstant: 75,
			nh3Daily: 5, nh3Instant: 8, nh3Winter: 8, nh3WinterTmp: 12,
			tnDaily: 15, tnInstant: 20,
			tpDaily: 0.5, tpInstant: 0.8,
		}
	}
	return wwtpStdProfile{
		isGradeA: false, stdName: "DB32/1072-2018 太湖流域特别排放限值", source: mdPermitSourceTaihu,
		codDaily: 30, codInstant: 40,
		nh3Daily: 1.5, nh3Instant: 3.0, nh3Winter: 3.0, nh3WinterTmp: 12,
		tnDaily: 10, tnInstant: 12,
		tpDaily: 0.3, tpInstant: 0.5,
	}
}

var (
	mdPermitFrom = time.Date(2026, 3, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	mdGradeAFrom = time.Date(2003, 7, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
)

// mdMetricSeed 一条待补充的指标。已存在的 code 整行跳过。
type mdMetricSeed struct {
	code, name, unit, category, agg, synonyms string
	limit                                     float64
}

// mdMetricSeeds 口径与限值来源放在 synonyms。pac、carbon 若种子已写入则跳过。
var mdMetricSeeds = []mdMetricSeed{
	{"bod_in", "进水BOD5", "mg/L", "进水水质", "avg", "口径：日化验或在线折算的进水BOD5日均值。限值来源：进水无排放限值；收集率评价参考日均100mg/L（建城〔2019〕52号）。", 0},
	{"ss_out", "出水悬浮物", "mg/L", "出水水质", "avg", "口径：出水悬浮物日均值。限值来源：GB 18918-2002一级A日均10mg/L，更严时以许可证wwtp_permit_limits为准。", 10},
	{"ph_out", "出水pH", "无量纲", "出水水质", "avg", "口径：出水pH日均值，合格区间6–9。限值来源：GB 18918-2002一级A；limit字段记上限9。", 9},
	{"power_blower", "鼓风电量", "kWh", "能耗", "sum", "口径：曝气鼓风机分项电表电量，按小时累计。限值来源：无排放限值，用于分项电耗对标。", 0},
	{"power_lift", "提升电量", "kWh", "能耗", "sum", "口径：进水提升泵分项电表电量，按小时累计。限值来源：无排放限值，用于分项电耗对标。", 0},
	{"power_dewater", "脱水电量", "kWh", "能耗", "sum", "口径：污泥脱水机分项电表电量，按小时累计。限值来源：无排放限值，用于分项电耗对标。", 0},
	{"power_dose", "加药电量", "kWh", "能耗", "sum", "口径：加药系统分项电表电量，按小时累计。限值来源：无排放限值，用于分项电耗对标。", 0},
	{"pac", "除磷剂投加量", "kg", "药耗", "sum", "口径：PAC（除磷剂）投加量，按小时累计。限值来源：无排放限值，吨水单耗用于药耗对标。", 0},
	{"carbon", "碳源投加量", "kg", "药耗", "sum", "口径：外加碳源投加量，按小时累计。限值来源：无排放限值，吨水单耗用于药耗对标。", 0},
	{"pam", "PAM投加量", "kg", "药耗", "sum", "口径：PAM（聚丙烯酰胺）投加量，按小时累计。限值来源：无排放限值，吨水单耗用于药耗对标。", 0},
	{"naclo", "次氯酸钠投加量", "kg", "药耗", "sum", "口径：次氯酸钠投加量，按小时累计。限值来源：无排放限值，消毒药剂吨水单耗用于对标。", 0},
	{"collection_rate", "污水集中收集率", "%", "收集", "avg", "口径：年处理生活污水量/服务范围生活污水产生量。限值来源：政策目标2025年力争70%以上，非排放限值。", 0},
	{"foreign_water_ratio", "外水比例", "%", "管网", "avg", "口径：分区雨天与旱天流量差估算的外水占比。限值来源：无国标限值，用于提质增效评估。", 0},
	{"leak_rate_rwl", "综合漏损率", "%", "供水", "avg", "口径：CJJ 92综合漏损率RWL=(供水总量-注册用水量)/供水总量。限值来源：CJJ 92，本身不设单一限值。", 0},
	{"leak_rate_rbl", "漏损率", "%", "供水", "avg", "口径：CJJ 92漏损率RBL=RWL-修正值（抄表到户、管长、压力、冻土）。限值来源：建办城〔2022〕2号要求2025年控制在9%以内。", 9},
	{"fullness", "充满度", "无量纲", "管网", "avg", "口径：充满度=水深/管径，持续高于0.8视为高水位。限值来源：运行经验阈值0.8，非排放限值。", 0.8},
	{"dry_wet_ratio", "晴雨比", "无量纲", "管网", "avg", "口径：晴雨比=雨天日流量/旱天日流量。限值来源：无国标限值，用于入流入渗判断。", 0},
	{"overflow_count", "溢流次数", "次", "排水", "sum", "口径：合流制截流溢流事件次数。限值来源：无统一国标次数限值，按考核与许可证。", 0},
	{"overflow_volume", "溢流量", "m³", "排水", "sum", "口径：溢流流量对时间积分得到的溢流量。限值来源：无统一国标体积限值，按考核与许可证。", 0},
	{"online_rate", "在线率", "%", "物联网", "avg", "口径：在线监测点数/应在线监测点数×100%；设备在线须标记 online 且最近报文不超过 3 个采集周期。限值来源：运维考核，非排放限值。", 0},
	{"arrival_rate", "到报率", "%", "物联网", "avg", "口径：统计周期实收属性点数(received)/应收属性点数(expected)×100%；补传计入实收，重复报文不重复计。限值来源：HJ 212传输统计，非排放限值。", 0},
	{"valid_rate", "有效率", "%", "物联网", "avg", "口径：有效属性点数(valid，质量位q=0)/实收属性点数(received)×100%；缺测不补0。限值来源：HJ 356有效率。", 0},
	{"benchmark_score", "对标综合得分", "分", "对标", "avg", "演示口径。综合得分=电耗30+药耗20+出水水质40+负荷率10，仅供演示，不能作为考核结果。", 0},
	// T29-D4 调度口径。计算在 ext_metric_dispatch_calc.go，缺测不回填种子。
	{"inlet_hourly", "进厂小时水量", "m³/h", "水量", "avg", "口径：同一小时进厂inflow实测点取平均，单位m³/h。缺测返回空，不用种子或外推回填。限值来源：无排放限值。", 0},
	{"load_rate", "负荷率", "%", "调度", "avg", "口径：小时进水(m³/h)÷(设计规模万m³/d×10000/24)×100%。规模或水量缺测为空，不回0。限值来源：运行关注，非排放限值。", 0},
	{"intercept_multiple", "截流倍数", "无量纲", "排水", "avg", "口径：GB 50014，n0=(截流能力-旱流污水量)/旱流污水量。缺测为空，不回填种子。限值来源：设计截流倍数，非排放限值。", 0},
	{"intercept_rate", "截流率", "%", "排水", "avg", "口径：实际截流雨水量/雨天混流总量×100%。缺测为空；混流可由截流与溢流相加，不加种子。限值来源：设计与考核，非排放限值。", 0},
	{"pump_kwh_per_kt", "泵站千吨水电耗", "kWh/千吨", "能耗", "avg", "口径：电表kWh/提升水量(千吨)，1m³按1t。不用理论扬程2.725H/η。缺测为空。限值来源：无排放限值。", 0},
	{"pressure_pass_rate", "压力点合格率", "%", "供水", "avg", "口径：服务压力测点合格时数/有效实测时数×100%。种子、估算、缺测不进分母。限值来源：当地或CJJ服务压力下限，由输入给出。", 0},
	{"quality_pass_rate", "水质合格率", "%", "水质", "avg", "口径：合格实测样本/可考核样本×100%。污水厂按许可证日均，供水按GB 5749。无样本不报达标。限值来源：许可证或GB 5749。", 0},
}

// mdPermitSpec 一条许可证因子。FromMetric 非空时日均优先取 metric_defs.limit。
type mdPermitSpec struct {
	factor, source, fromMetric string
	daily, instant             float64
	winter, winterTemp         float64
	validFrom                  time.Time
}

// mdPermitSpecs 默认（苏州特别排放限值 DB32/1072-2018）的 8 项因子表。
// 一级 A 厂站通过 mdPermitSpecsForPlant 按厂站标准独立生成（COD 50/75、NH3-N 5/8 冬季≤12℃为8、TN 15/20、TP 0.5/0.8）。
var mdPermitSpecs = []mdPermitSpec{
	{"cod", mdPermitSourceTaihu, "cod_out", 30, 40, 0, 0, mdPermitFrom},
	{"nh3", mdPermitSourceTaihu, "nh3_out", 1.5, 3.0, 3.0, 12, mdPermitFrom},
	{"tn", mdPermitSourceTaihu, "tn_out", 10, 12, 0, 0, mdPermitFrom},
	{"tp", mdPermitSourceTaihu, "tp_out", 0.3, 0.5, 0, 0, mdPermitFrom},
	{"bod5", "GB 18918-2002 一级A日均", "", 10, 0, 0, 0, mdGradeAFrom},
	{"ss", "GB 18918-2002 一级A日均", "", 10, 0, 0, 0, mdGradeAFrom},
	{"ph", "GB 18918-2002 一级A日均；pH 6–9，daily_limit 为上限", "", 9, 0, 0, 0, mdGradeAFrom},
	{"fecal", "GB 18918-2002 一级A日均 1000个/L", "", 1000, 0, 0, 0, mdGradeAFrom},
}

// mdPermitSpecsForPlant 按厂站实际执行标准返回 8 项许可证限值（与 t45_env_permits 完全对齐）。
func mdPermitSpecsForPlant(p model.Plant) []mdPermitSpec {
	prof := resolveWwtpStdProfile(p)
	return []mdPermitSpec{
		{"cod", prof.source, "cod_out", prof.codDaily, prof.codInstant, 0, 0, mdPermitFrom},
		{"nh3", prof.source, "nh3_out", prof.nh3Daily, prof.nh3Instant, prof.nh3Winter, prof.nh3WinterTmp, mdPermitFrom},
		{"tn", prof.source, "tn_out", prof.tnDaily, prof.tnInstant, 0, 0, mdPermitFrom},
		{"tp", prof.source, "tp_out", prof.tpDaily, prof.tpInstant, 0, 0, mdPermitFrom},
		{"bod5", "GB 18918-2002 一级A日均", "", 10, 0, 0, 0, mdGradeAFrom},
		{"ss", "GB 18918-2002 一级A日均", "", 10, 0, 0, 0, mdGradeAFrom},
		{"ph", "GB 18918-2002 一级A日均；pH 6–9，daily_limit 为上限", "", 9, 0, 0, 0, mdGradeAFrom},
		{"fecal", "GB 18918-2002 一级A日均 1000个/L", "", 1000, 0, 0, 0, mdGradeAFrom},
	}
}

// 出水指标 code → 许可证因子。
var mdOutFactor = map[string]string{
	"cod_out": "cod", "nh3_out": "nh3", "tn_out": "tn", "tp_out": "tp",
	"ss_out": "ss", "ph_out": "ph", "bod_out": "bod5", "fecal_out": "fecal",
}

func mdMigrate(h *H) {
	if err := h.DB.AutoMigrate(&WwtpPermitLimit{}); err != nil {
		log.Printf("[metric-dict] automigrate: %v", err)
		return
	}
	if err := h.mdSeedMetrics(); err != nil {
		log.Printf("[metric-dict] metrics: %v", err)
	}
	// 排污许可限值默认演示行仅在启用演示数据时写入；静态指标口径定义 mdSeedMetrics 始终保留。
	if !h.DemoSeedEnabled() {
		return
	}
	if err := h.mdSeedPermits(); err != nil {
		log.Printf("[metric-dict] permits: %v", err)
	}
}

// mdSeedMetrics 按 code 幂等写入；三率说明须刷新以保持字典口径一致。
func (h *H) mdSeedMetrics() error {
	for _, m := range mdMetricSeeds {
		def := model.MetricDef{Code: m.code, Name: m.name, Unit: m.unit, Category: m.category, Agg: m.agg, Synonyms: m.synonyms, Limit: m.limit}
		if err := h.DB.Where("code = ?", m.code).Attrs(def).FirstOrCreate(&model.MetricDef{}).Error; err != nil {
			return err
		}
		if m.code == "leak_rate_rbl" {
			if err := h.DB.Model(&model.MetricDef{}).Where("code = ? AND `limit` = ?", m.code, 12).
				Updates(map[string]any{"limit": m.limit, "synonyms": m.synonyms}).Error; err != nil {
				return err
			}
		}
		if m.code == "online_rate" || m.code == "arrival_rate" || m.code == "valid_rate" ||
			m.code == "inlet_hourly" || m.code == "load_rate" || m.code == "intercept_multiple" ||
			m.code == "intercept_rate" || m.code == "pump_kwh_per_kt" || m.code == "pressure_pass_rate" ||
			m.code == "quality_pass_rate" {
			if err := h.DB.Model(&model.MetricDef{}).Where("code = ?", m.code).Update("synonyms", m.synonyms).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// mdSeedPermits 每座厂每个因子一行。已有 (plant_id, factor) 跳过，重复启动不覆盖。
func (h *H) mdSeedPermits() error {
	var plants []model.Plant
	if err := h.DB.Order("id").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	metricLimit := map[string]float64{}
	var defs []model.MetricDef
	h.DB.Where("code IN ?", []string{"cod_out", "nh3_out", "tn_out", "tp_out"}).Find(&defs)
	for _, d := range defs {
		metricLimit[d.Code] = d.Limit
	}
	for _, p := range plants {
		prof := resolveWwtpStdProfile(p)
		specs := mdPermitSpecsForPlant(p)
		for _, spec := range specs {
			var n int64
			if err := h.DB.Model(&WwtpPermitLimit{}).Where("plant_id = ? AND factor = ?", p.ID, spec.factor).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				continue
			}
			daily := spec.daily
			if !prof.isGradeA && spec.fromMetric != "" {
				if v := metricLimit[spec.fromMetric]; v > 0 {
					daily = v
				}
			}
			row := WwtpPermitLimit{
				PlantID: p.ID, Factor: spec.factor, DailyLimit: daily, InstantLimit: spec.instant,
				WinterLimit: spec.winter, WinterTempC: spec.winterTemp, Source: spec.source, ValidFrom: spec.validFrom,
			}
			if err := h.DB.Create(&row).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func mdFactorOf(code string) string { return mdOutFactor[code] }

// mdPermitDailyInstant 返回该厂该指标的日均、瞬时限值。没有许可证行时日均回退指标语义层，瞬时为 0。
func mdPermitDailyInstant(byPlant map[uint]map[string]WwtpPermitLimit, plant uint, code string, fallback float64) (daily, instant float64) {
	daily = fallback
	row, ok := byPlant[plant][mdFactorOf(code)]
	if !ok || row.DailyLimit <= 0 {
		return daily, 0
	}
	return row.DailyLimit, row.InstantLimit
}

// mdHourlyCap 万 m³/d × 10⁴ / 24，得到小时设计处理能力 m³/h。
func mdHourlyCap(capWan float64) float64 { return capWan * 10000 / 24 }

// mdLoadPct 小时进水（m³/h）相对小时设计能力的负荷率（%）。
func mdLoadPct(hourlyM3, capWan float64) float64 {
	capH := mdHourlyCap(capWan)
	if capH <= 0 {
		return 0
	}
	return hourlyM3 / capH * 100
}

// mdDayRate 未超标日 / 应测日，百分数，保留两位。应测日为 0 时返回 0。
func mdDayRate(passDays, measuredDays int) float64 {
	if measuredDays <= 0 {
		return 0
	}
	return math.Round(float64(passDays)/float64(measuredDays)*10000) / 100
}
