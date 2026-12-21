package customerbi

import (
	"gorm.io/gorm"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{status: 400, message: message} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// CalculateSurcharge 按三档累进规则计算超计划加价。
func CalculateSurcharge(plan, actual, basePrice float64) (over, rate, tier1, tier2, tier3, total float64, err error) {
	if !finite(plan) || !finite(actual) || !finite(basePrice) || plan <= 0 || actual < 0 || basePrice < 0 {
		return 0, 0, 0, 0, 0, 0, invalid("计划量须为正数，实际量和基础水价须为非负数")
	}
	over = math.Max(actual-plan, 0)
	rate = httputil.Round2(over / plan * 100)
	v1 := math.Min(over, plan*0.2)
	v2 := math.Min(math.Max(over-plan*0.2, 0), plan*0.2)
	v3 := math.Max(over-plan*0.4, 0)
	tier1 = httputil.Round2(v1 * basePrice * 0.5)
	tier2 = httputil.Round2(v2 * basePrice)
	tier3 = httputil.Round2(v3 * basePrice * 2)
	total = httputil.Round2(tier1 + tier2 + tier3)
	return
}

func normalizeQuota(q *Quota) error {
	q.CustomerCode, q.CustomerName, q.Industry, q.Period, q.SupplyPromise = strings.TrimSpace(q.CustomerCode), strings.TrimSpace(q.CustomerName), strings.TrimSpace(q.Industry), strings.TrimSpace(q.Period), strings.TrimSpace(q.SupplyPromise)
	if q.CustomerCode == "" || q.CustomerName == "" || q.Period == "" || !finite(q.PlanVolumeM3) || q.PlanVolumeM3 <= 0 || !finite(q.BasePrice) || q.BasePrice < 0 {
		return invalid("请填写客户、周期，计划量须为正数且基础水价须为非负数")
	}
	if q.Status == "" {
		q.Status = "执行中"
	}
	if q.Status != "执行中" && q.Status != "已停用" {
		return invalid("定额状态无效")
	}
	return nil
}
func normalizeBalance(b *BalanceTest) error {
	b.CustomerCode, b.CustomerName = strings.TrimSpace(b.CustomerCode), strings.TrimSpace(b.CustomerName)
	if b.CustomerCode == "" || b.CustomerName == "" || b.TestedAt.IsZero() || !finite(b.ReuseRatePct) || !finite(b.LeakageRatePct) || b.ReuseRatePct < 0 || b.ReuseRatePct > 100 || b.LeakageRatePct < 0 || b.LeakageRatePct > 100 {
		return invalid("请填写客户、测试日期及合法的复用率和漏失率")
	}
	if b.Status == "" {
		b.Status = "待验收"
	}
	if b.Status != "待验收" && b.Status != "已验收" && b.Status != "未通过" {
		return invalid("水平衡状态无效")
	}
	return nil
}
func normalizeSaving(s *SavingCert) error {
	s.CustomerCode, s.CustomerName, s.CertNo, s.Grade, s.Issuer = strings.TrimSpace(s.CustomerCode), strings.TrimSpace(s.CustomerName), strings.TrimSpace(s.CertNo), strings.TrimSpace(s.Grade), strings.TrimSpace(s.Issuer)
	if s.CustomerCode == "" || s.CustomerName == "" || s.CertNo == "" || s.Issuer == "" || s.ValidUntil.IsZero() {
		return invalid("请填写客户、证书编号、有效期和授牌机构")
	}
	if s.Grade != "省级" && s.Grade != "市级" && s.Grade != "园区级" {
		return invalid("授牌等级无效")
	}
	if s.Status == "" {
		s.Status = "申创中"
	}
	if s.Status != "申创中" && s.Status != "已授牌" && s.Status != "已撤销" {
		return invalid("授牌状态无效")
	}
	return nil
}

func findQuota(db *gorm.DB, id uint, plantIDs []uint) (Quota, error) {
	var q Quota
	if err := httputil.ApplyPlantScope(db.Model(&Quota{}), "plant_id", plantIDs).First(&q, id).Error; err != nil {
		return q, err
	}
	return q, nil
}
func savingGate(db *gorm.DB, s *SavingCert, now time.Time) (BalanceTest, error) {
	var rows []BalanceTest
	cutoff := now.AddDate(-3, 0, 0)
	if err := httputil.ApplyPlantScope(db.Model(&BalanceTest{}), "plant_id", []uint{s.PlantID}).Where("customer_code = ? AND status = ? AND tested_at >= ?", s.CustomerCode, "已验收", cutoff).Order("tested_at DESC").Find(&rows).Error; err != nil {
		return BalanceTest{}, err
	}
	if len(rows) == 0 {
		return BalanceTest{}, invalid("缺少近3年内已验收的水平衡报告")
	}
	for _, b := range rows {
		if b.ReuseRatePct >= 85 && b.LeakageRatePct <= 2 {
			return b, nil
		}
	}
	for _, b := range rows {
		if b.ReuseRatePct < 85 {
			return BalanceTest{}, invalid("水平衡报告重复利用率不足85%")
		}
		if b.LeakageRatePct > 2 {
			return BalanceTest{}, invalid("水平衡报告漏失率超过2%")
		}
	}
	return BalanceTest{}, invalid("缺少符合授牌标准的水平衡报告")
}
