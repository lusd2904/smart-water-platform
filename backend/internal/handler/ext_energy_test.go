package handler

import (
	"math"
	"testing"
	"time"
)

func TestPVMonthShareSum(t *testing.T) {
	sum := 0.0
	for _, v := range pvMonthShare {
		sum += v
	}
	if math.Abs(sum-1.0) > 1e-6 {
		t.Fatalf("pvMonthShare 合计应为 1.0000，实际为 %f", sum)
	}
}

func TestPVAnnualAndHourlyCharacteristics(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	kwp := 1.0
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, loc)

	monthSum := map[time.Month]float64{}
	annualTotal := 0.0
	rainDaysSum, sunnyDaysSum := 0.0, 0.0
	rainDaysCnt, sunnyDaysCnt := 0, 0

	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		ms, ok := monthSum[d.Month()]
		if !ok {
			ms = pvMonthNorm(d.Year(), d.Month(), loc)
			monthSum[d.Month()] = ms
		}
		curve := pvDailyCurve(1, kwp, d, ms)
		dayTotal := 0.0
		for h, val := range curve {
			if (h <= 3 || h >= 20) && val != 0 {
				t.Fatalf("%s %d时应为夜间零出力，实际为 %f", d.Format("2006-01-02"), h, val)
			}
			if val > kwp*pvMaxPowerRatio+1e-6 {
				t.Fatalf("%s %d时超出功率上限 %.2f，实际为 %f", d.Format("2006-01-02"), h, kwp*pvMaxPowerRatio, val)
			}
			dayTotal += val
		}
		if d.YearDay()%pvRainCycle == pvRainDay {
			rainDaysSum += dayTotal
			rainDaysCnt++
		} else if pvDayWeather(d) == pvSunny {
			sunnyDaysSum += dayTotal
			sunnyDaysCnt++
		}
		annualTotal += dayTotal
	}

	if annualTotal < 1050-60 || annualTotal > 1050+60 {
		t.Fatalf("1 kWp 全年发电量应接近 H1=1050 kWh，实际为 %.2f", annualTotal)
	}
	avgRain := rainDaysSum / float64(rainDaysCnt)
	avgSunny := sunnyDaysSum / float64(sunnyDaysCnt)
	if avgRain >= avgSunny*0.3 {
		t.Fatalf("雨天日均出力(%.2f)应明显低于晴天(%.2f)", avgRain, avgSunny)
	}
}
