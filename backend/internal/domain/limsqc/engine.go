package limsqc

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"
)

type StandardPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func FitLeastSquares(points []StandardPoint) (float64, float64, float64, error) {
	if len(points) < 3 {
		return 0, 0, 0, errors.New("标准曲线至少需要三个标准点")
	}
	var sx, sy float64
	for _, p := range points {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
			return 0, 0, 0, errors.New("标准点数值不正确")
		}
		sx += p.X
		sy += p.Y
	}
	n := float64(len(points))
	mx, my := sx/n, sy/n
	var num, den, yy float64
	for _, p := range points {
		dx, dy := p.X-mx, p.Y-my
		num += dx * dy
		den += dx * dx
		yy += dy * dy
	}
	if den == 0 || yy == 0 {
		return 0, 0, 0, errors.New("标准点无法形成有效线性关系")
	}
	slope := num / den
	return slope, my - slope*mx, (num * num) / (den * yy), nil
}
func ParsePoints(raw string) ([]StandardPoint, error) {
	var p []StandardPoint
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, errors.New("标准点格式应为 JSON 数组")
	}
	return p, nil
}
func CalculateRPD(a, b float64) (float64, error) {
	if a < 0 || b < 0 || math.IsNaN(a) || math.IsNaN(b) {
		return 0, errors.New("平行测定值不正确")
	}
	avg := (a + b) / 2
	if avg == 0 {
		if a == b {
			return 0, nil
		}
		return 100, nil
	}
	return httputil.Round2(math.Abs(a-b) / avg * 100), nil
}
func CalculateRecovery(base, spiked, added float64) (float64, error) {
	if base < 0 || spiked < 0 || added <= 0 || math.IsNaN(base) || math.IsNaN(spiked) {
		return 0, errors.New("加标质控数值不正确")
	}
	return httputil.Round2((spiked - base) / added * 100), nil
}
func instrumentLocked(v Instrument, now time.Time) bool {
	if v.Status != "在用" || v.NextDueAt == nil {
		return true
	}
	due := v.NextDueAt.In(now.Location())
	dueDay := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return dueDay.Before(today)
}
func validInstrument(v *Instrument) error {
	if v.PlantID == 0 || strings.TrimSpace(v.Code) == "" || strings.TrimSpace(v.Name) == "" || v.VerificationCycleDay <= 0 {
		return errors.New("仪器编号、名称和检定周期不能为空")
	}
	if v.Status == "" {
		v.Status = "在用"
	}
	switch v.Status {
	case "在用", "停用", "报废":
	default:
		return errors.New("仪器状态不正确")
	}
	if v.NextDueAt == nil {
		return errors.New("请填写下次检定到期日")
	}
	return nil
}
func validMaterial(v *MaterialLedger) error {
	if v.PlantID == 0 || strings.TrimSpace(v.BatchNo) == "" || strings.TrimSpace(v.Name) == "" || v.ExpiresAt == nil || v.RemainingQty < 0 {
		return errors.New("物料批号、名称、有效期和剩余量不正确")
	}
	if v.MaterialType == "" {
		v.MaterialType = "标准物质"
	}
	if v.MaterialType != "标准物质" && v.MaterialType != "危化试剂" {
		return errors.New("物料类型不正确")
	}
	v.Status = materialStatus(v.ExpiresAt, time.Now())
	return nil
}
func materialStatus(exp *time.Time, now time.Time) string {
	if exp == nil {
		return "待补录"
	}
	if exp.Before(now) {
		return "已过期"
	}
	if exp.Before(now.AddDate(0, 0, 30)) {
		return "临期"
	}
	return "有效"
}
