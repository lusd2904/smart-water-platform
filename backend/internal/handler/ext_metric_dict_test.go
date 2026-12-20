package handler

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMdMetricSeedFitsColumns(t *testing.T) {
	seen := map[string]bool{}
	want := []string{
		"bod_in", "ss_out", "ph_out",
		"power_blower", "power_lift", "power_dewater", "power_dose",
		"pac", "carbon", "pam", "naclo",
		"collection_rate", "foreign_water_ratio", "leak_rate_rwl", "leak_rate_rbl",
		"fullness", "dry_wet_ratio", "overflow_count", "overflow_volume",
		"online_rate", "arrival_rate", "valid_rate", "benchmark_score",
	}
	for _, m := range mdMetricSeeds {
		if seen[m.code] {
			t.Fatalf("重复 code %s", m.code)
		}
		seen[m.code] = true
		if m.unit == "" || m.agg == "" || m.name == "" {
			t.Fatalf("%s 缺单位、聚合或名称", m.code)
		}
		if !strings.Contains(m.synonyms, "口径") && !strings.Contains(m.synonyms, mdBenchmarkCaliber) {
			t.Fatalf("%s 未写口径说明：%s", m.code, m.synonyms)
		}
		if m.code != "benchmark_score" && !strings.Contains(m.synonyms, "限值来源") {
			t.Fatalf("%s 未写限值来源", m.code)
		}
		if utf8.RuneCountInString(m.synonyms) > 255 || len(m.unit) > 16 || utf8.RuneCountInString(m.name) > 64 {
			t.Fatalf("%s 超出 metric_defs 字段长度 synonyms=%d unit=%d name=%d", m.code, utf8.RuneCountInString(m.synonyms), len(m.unit), utf8.RuneCountInString(m.name))
		}
	}
	for _, c := range want {
		if !seen[c] {
			t.Fatalf("缺少指标 %s", c)
		}
	}
	if !strings.Contains(mdBenchmarkSynonym(), mdBenchmarkCaliber) {
		t.Fatal("对标得分未标演示口径")
	}
	for _, m := range mdMetricSeeds {
		if m.code == "leak_rate_rbl" && m.limit != 9 {
			t.Fatalf("leak_rate_rbl 控制上限应按建办城〔2022〕2号为 9%%，实际 %v", m.limit)
		}
	}
}

func mdBenchmarkSynonym() string {
	for _, m := range mdMetricSeeds {
		if m.code == "benchmark_score" {
			return m.synonyms
		}
	}
	return ""
}

func TestMdPermitSeedRules(t *testing.T) {
	if len(mdPermitSpecs) != 8 {
		t.Fatalf("因子应为 8 项，实际 %d", len(mdPermitSpecs))
	}
	got := map[string]mdPermitSpec{}
	for _, s := range mdPermitSpecs {
		got[s.factor] = s
	}
	four := map[string][2]float64{"cod": {30, 40}, "nh3": {1.5, 3.0}, "tn": {10, 12}, "tp": {0.3, 0.5}}
	for f, lim := range four {
		s, ok := got[f]
		if !ok {
			t.Fatalf("缺少 %s", f)
		}
		if s.daily != lim[0] || s.instant != lim[1] || s.source != mdPermitSourceTaihu || !s.validFrom.Equal(mdPermitFrom) {
			t.Fatalf("%s 苏州特标日均/瞬时/来源/生效日不符：%+v", f, s)
		}
	}
	nh3 := got["nh3"]
	if nh3.winter != 3.0 || nh3.winterTemp != 12 {
		t.Fatalf("苏州特标氨氮冬季括号值应为 3.0 mg/L、12℃，实际 winter=%v temp=%v", nh3.winter, nh3.winterTemp)
	}
	grade := map[string]float64{"bod5": 10, "ss": 10, "ph": 9, "fecal": 1000}
	for f, daily := range grade {
		s := got[f]
		if s.daily != daily || s.instant != 0 || strings.Contains(s.source, "待许可证核对") || !s.validFrom.Equal(mdGradeAFrom) {
			t.Fatalf("%s 一级A日均补齐不符：%+v", f, s)
		}
	}
	if !strings.Contains(got["ph"].source, "6") || !strings.Contains(got["fecal"].source, "1000") {
		t.Fatal("pH 或粪大肠菌群来源未注明一级A口径")
	}
}

func TestMdLoadPctUsesHourlyCapacity(t *testing.T) {
	// 12 万 m³/d → 120000/24 = 5000 m³/h
	if cap := mdHourlyCap(12); cap != 5000 {
		t.Fatalf("小时能力应为 5000，实际 %v", cap)
	}
	if v := mdLoadPct(5000, 12); v != 100 {
		t.Fatalf("满负荷应为 100，实际 %v", v)
	}
	if v := mdLoadPct(2500, 12); v != 50 {
		t.Fatalf("半负荷应为 50，实际 %v", v)
	}
	if mdLoadPct(100, 0) != 0 {
		t.Fatal("规模为 0 时负荷率应为 0")
	}
}

func TestMdDayRate(t *testing.T) {
	if mdDayRate(0, 0) != 0 {
		t.Fatal("无应测日时达标率应为 0")
	}
	if mdDayRate(9, 10) != 90 {
		t.Fatalf("9/10 应为 90，实际 %v", mdDayRate(9, 10))
	}
	if mdDayRate(1, 3) != 33.33 {
		t.Fatalf("1/3 应保留两位，实际 %v", mdDayRate(1, 3))
	}
}

func TestMdPermitFallback(t *testing.T) {
	by := map[uint]map[string]WwtpPermitLimit{
		7: {"cod": {DailyLimit: 30, InstantLimit: 75}},
	}
	d, inst := mdPermitDailyInstant(by, 7, "cod_out", 50)
	if d != 30 || inst != 75 {
		t.Fatalf("应读许可证日均 30、瞬时 75，实际 %v %v", d, inst)
	}
	d, inst = mdPermitDailyInstant(by, 7, "tn_out", 10)
	if d != 10 || inst != 0 {
		t.Fatalf("无许可证行应回退日均并令瞬时为 0，实际 %v %v", d, inst)
	}
}
