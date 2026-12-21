package draincarbon

import (
	"errors"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"
)

func AreaWeightedRate(rows []LIDRecord) float64 {
	var area, total float64
	for _, r := range rows {
		area += r.AreaM2
		total += r.AreaM2 * r.ControlledRate
	}
	if area == 0 {
		return 0
	}
	return httputil.Round2(total / area)
}
func NetCarbon(s1, s2, pv, hp float64) float64 { return httputil.Round2(s1 + s2 - pv - hp) }

// FingerprintSimilarity 按各特征相对差异等权匹配，避免电导率量纲淹没重金属及油类。
func FingerprintSimilarity(v TraceCase) float64 {
	pairs := [][2]float64{{v.Metal, v.SampleMetal}, {v.Oil, v.SampleOil}, {v.Conductivity, v.SampleConductivity}}
	total := 0.0
	for _, p := range pairs {
		den := math.Max(p[0], p[1])
		if den == 0 {
			total += 1
		} else {
			total += 1 - math.Abs(p[0]-p[1])/den
		}
	}
	return httputil.Round2(total / 3 * 100)
}
func nonnegative(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
	}
	return true
}
func validLID(v *LIDRecord) error {
	if strings.TrimSpace(v.Name) == "" || !nonnegative(v.AreaM2, v.InflowM3, v.RetainedM3, v.ControlledRate, v.TargetRate) || v.ControlledRate > 100 || v.TargetRate > 100 || v.RetainedM3 > v.InflowM3 {
		return errors.New("设施名称、片区、年度及监测数值不正确")
	}
	if strings.TrimSpace(v.Area) == "" {
		v.Area = "全片区"
	}
	if v.Year == 0 {
		v.Year = time.Now().Year()
	}
	switch v.Kind {
	case "雨水花园", "透水铺装", "下沉绿地", "蓄水模块":
	default:
		return errors.New("请选择有效海绵设施类型")
	}
	if v.InflowM3 > 0 {
		v.ControlledRate = httputil.Round2(v.RetainedM3 / v.InflowM3 * 100)
	}
	if v.Status == "" {
		v.Status = "待汛前维护"
	}
	switch v.Status {
	case "待汛前维护", "正常", "已维护":
	default:
		return errors.New("设施维护状态不正确")
	}
	if v.Status == "已维护" && (v.MaintainedAt == nil || v.Maintainer == 0 || strings.TrimSpace(v.MaintenanceNote) == "") {
		return errors.New("汛前维护闭环需填写维护证据并完成维护登记")
	}
	return nil
}
func validTrace(v *TraceCase) error {
	if strings.TrimSpace(v.Household) == "" || !nonnegative(v.Metal, v.Oil, v.Conductivity, v.SampleMetal, v.SampleOil, v.SampleConductivity) {
		return errors.New("排水户及特征污染物数值不正确")
	}
	v.Similarity = FingerprintSimilarity(*v)
	switch v.Status {
	case "AI初筛", "实验室复核中", "已复核", "执法移交":
	default:
		return errors.New("污染溯源状态不正确")
	}
	if (v.Status == "已复核" || v.Status == "执法移交") && !ready(*v) {
		return errors.New("完成实验室采样及异人双签后方可移交执法")
	}
	return nil
}
func ready(v TraceCase) bool {
	return v.SampledAt != nil && !v.SampledAt.IsZero() && strings.TrimSpace(v.LabReport) != "" && v.ReviewerA != 0 && v.ReviewerB != 0 && v.ReviewerA != v.ReviewerB
}
func validMRV(v *MRVRecord) error {
	if _, e := time.Parse("2006-01", v.Period); e != nil {
		return errors.New("核算周期应为年月")
	}
	if !nonnegative(v.PVKWh, v.PVExportKWh, v.HeatKWh, v.CoolKWh, v.PumpKWh, v.GridKWh, v.GridFactor, v.HeatFactor, v.CoolFactor, v.Scope1, v.Credit) || v.PVExportKWh > v.PVKWh || v.PumpKWh > v.GridKWh || v.GridFactor > 5 || v.HeatFactor > 5 || v.CoolFactor > 5 {
		return errors.New("能碳监测数值或排放因子不正确")
	}
	v.Certificate = strings.ToUpper(strings.TrimSpace(v.Certificate))
	if v.Certificate != "" && (v.CertificateKind != "绿证" && v.CertificateKind != "CCER") {
		return errors.New("凭证类型应为绿证或CCER")
	}
	if v.Credit > 0 && (v.Certificate == "" || strings.TrimSpace(v.Evidence) == "") {
		return errors.New("抵扣需提供唯一凭证及核验依据")
	}
	*v = calculate(*v)
	return nil
}

// calculate 因子为 kgCO₂e/kWh，结果统一换算为 tCO₂e；热泵用电已包含在购电量。
func calculate(v MRVRecord) MRVRecord {
	v.PVAvoided = httputil.Round3(v.PVExportKWh * v.GridFactor / 1000)
	v.HeatAvoided = httputil.Round3(v.HeatKWh * v.HeatFactor / 1000)
	v.CoolAvoided = httputil.Round3(v.CoolKWh * v.CoolFactor / 1000)
	v.Scope2 = httputil.Round3(v.GridKWh * v.GridFactor / 1000)
	v.Net = httputil.Round3(v.Scope1 + v.Scope2 - v.PVAvoided - v.HeatAvoided - v.CoolAvoided - v.Credit)
	return v
}
