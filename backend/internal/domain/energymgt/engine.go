package energymgt

import (
	"errors"
	"math"
	"swplatform/internal/httputil"
)

func PumpSaving(peak, flat, valley, volume float64) float64 {
	return httputil.Round2(volume*(peak-valley)*0.7 + volume*(flat-valley)*0.3)
}

func ValidatePump(p PumpPlan) error {
	if p.Name == "" || p.PeakPrice < 0 || p.FlatPrice < 0 || p.ValleyPrice < 0 || p.PlannedVolume <= 0 || p.PredictedMinLevel < 0 || p.SafetyLevel < 0 || p.WorstPressure < 0 || math.IsNaN(p.PlannedVolume) || math.IsInf(p.PlannedVolume, 0) {
		return errors.New("抽水计划参数无效")
	}
	if p.PredictedMinLevel < p.SafetyLevel {
		return errors.New("预测最低液位低于安全液位红线，禁止发布")
	}
	if p.WorstPressure < 0.16 {
		return errors.New("最不利点压力低于0.16 MPa，禁止发布")
	}
	return nil
}

func AssessDemand(contract, measured float64) (float64, string, error) {
	if contract <= 0 || measured < 0 || math.IsNaN(contract) || math.IsNaN(measured) || math.IsInf(contract, 0) || math.IsInf(measured, 0) {
		return 0, "", errors.New("合同需量或实测需量无效")
	}
	rate := httputil.Round2(measured / contract * 100)
	switch {
	case rate >= 95:
		return rate, "red", nil
	case rate >= 90:
		return rate, "yellow", nil
	default:
		return rate, "normal", nil
	}
}

func AssessVPP(declared, duration, price, measured float64) (float64, float64, error) {
	if declared <= 0 || duration <= 0 || price < 0 || measured < 0 || math.IsNaN(declared+duration+price+measured) || math.IsInf(declared+duration+price+measured, 0) {
		return 0, 0, errors.New("需求响应参数无效")
	}
	rate := httputil.Round2(measured / declared * 100)
	factor := 0.0
	if rate >= 80 {
		factor = 1
	} else if rate >= 50 {
		factor = rate / 100
	}
	amount := httputil.Round2(declared * duration * price * factor)
	return rate, amount, nil
}

func EnPIDeviation(baseline, measured float64) (float64, error) {
	if baseline <= 0 || measured < 0 || math.IsNaN(baseline+measured) || math.IsInf(baseline+measured, 0) {
		return 0, errors.New("能耗基线或实测单耗无效")
	}
	return httputil.Round2((measured - baseline) / baseline * 100), nil
}
