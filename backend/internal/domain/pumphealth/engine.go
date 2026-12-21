package pumphealth

import (
	"errors"
	"gorm.io/gorm"
	"math"
	"swplatform/internal/httputil"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库连接不可用")
	}
	return db.AutoMigrate(&PumpProfile{}, &VibSample{}, &EffAudit{}, &OverhaulOrder{})
}

func Round2(v float64) float64 { return httputil.Round2(v) }
func AssessVibration(rms, temp float64) (string, string) {
	if rms >= 7.1 || temp >= 85 {
		return "D", "危险停机"
	}
	if rms >= 4.5 {
		return "C", "报警"
	}
	if rms >= 1.8 {
		return "B", "关注"
	}
	return "A", "正常"
}
func CalculateEfficiency(flow, head, power, design float64) (actual, decay float64, recommend bool, err error) {
	if flow <= 0 || head <= 0 || power <= 0 || design <= 0 || math.IsNaN(flow) || math.IsNaN(head) || math.IsNaN(power) || math.IsNaN(design) || math.IsInf(flow, 0) || math.IsInf(head, 0) || math.IsInf(power, 0) || math.IsInf(design, 0) {
		return 0, 0, false, errors.New("流量、扬程、轴功率和设计效率须为有效正数")
	}
	actual = Round2(1000 * 9.81 * flow * head / (3600000 * power) * 100)
	decay = Round2(math.Max(0, design-actual))
	return actual, decay, decay >= 12, nil
}
func assessZone(rms float64) string { z, _ := AssessVibration(rms, 0); return z }
