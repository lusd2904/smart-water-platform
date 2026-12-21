package reclaimnet

import (
	"errors"
	"math"
	"strings"

	"gorm.io/gorm"
	"swplatform/internal/httputil"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ReclaimContract{}, &QualityLog{}, &ReturnEvent{}, &CoolingStat{})
}
func finiteNonnegative(values ...float64) bool {
	for _, v := range values {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
func judgeQuality(v *QualityLog) {
	r := []string{}
	if v.TurbidityNTU > 5 {
		r = append(r, "浊度超过5.0 NTU")
	}
	if v.ConductivityUS > 1500 {
		r = append(r, "电导率超过1500 μS/cm")
	}
	if v.ResidualClMgL < 0.05 {
		r = append(r, "余氯低于0.05 mg/L")
	}
	v.Passed = len(r) == 0
	v.FailReason = strings.Join(r, "；")
}
func calculateCooling(v *CoolingStat) error {
	if !finiteNonnegative(v.TotalCoolingM3, v.FreshSavedM3, v.TargetRatePct) || v.TotalCoolingM3 <= 0 || v.FreshSavedM3 > v.TotalCoolingM3 || v.TargetRatePct <= 0 || v.TargetRatePct > 100 {
		return errors.New("冷却水量或置换目标不正确")
	}
	v.ReplaceRatePct = httputil.Round2(v.FreshSavedM3 / v.TotalCoolingM3 * 100)
	v.TargetMet = v.ReplaceRatePct >= v.TargetRatePct
	return nil
}
