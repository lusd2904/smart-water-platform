// Package httputil 提供跨业务域复用的数值计算、数据范围过滤、分页解析与操作者解析工具。
package httputil

import "math"

// Round 将浮点数四舍五入至指定小数位；对 NaN/Inf 返回 0，places <= 0 时按整数取整。
func Round(v float64, places int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if places <= 0 {
		r := math.Round(v)
		if r == 0 {
			return 0
		}
		return r
	}
	p := math.Pow10(places)
	if math.IsInf(p, 0) || p == 0 {
		return v
	}
	r := math.Round(v*p) / p
	if math.IsNaN(r) || math.IsInf(r, 0) {
		return v
	}
	if r == 0 {
		return 0
	}
	return r
}

// Round1 保留 1 位小数。
func Round1(v float64) float64 { return Round(v, 1) }

// Round2 保留 2 位小数。
func Round2(v float64) float64 { return Round(v, 2) }

// Round3 保留 3 位小数。
func Round3(v float64) float64 { return Round(v, 3) }

// Round4 保留 4 位小数。
func Round4(v float64) float64 { return Round(v, 4) }

// Clamp 将数值限制在 [min, max] 闭区间内；若 v 为 NaN 返回 min，若 min > max 则自动交换边界。
func Clamp(v, min, max float64) float64 {
	if min > max {
		min, max = max, min
	}
	if math.IsNaN(v) {
		return min
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// SafeDiv 安全除法：除数为零或任意操作数/结果为非有限数（NaN/Inf）时返回 0。
func SafeDiv(num, den float64) float64 {
	if den == 0 || math.IsNaN(num) || math.IsNaN(den) || math.IsInf(num, 0) || math.IsInf(den, 0) {
		return 0
	}
	r := num / den
	if math.IsNaN(r) || math.IsInf(r, 0) || r == 0 {
		return 0
	}
	return r
}

// Pct 计算百分比（num / den * 100）并保留 2 位小数；异常值安全返回 0。
func Pct(num, den float64) float64 {
	return Round2(SafeDiv(num, den) * 100)
}
