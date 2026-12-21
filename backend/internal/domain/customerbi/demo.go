package customerbi

import (
	"time"

	"gorm.io/gorm"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&Quota{}, &SurchargeBill{}, &BalanceTest{}, &SavingCert{})
}

// PolishDemoData 仅在厂站档案存在时幂等补齐重点用水户演示资料。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 3").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	seed := func(model any, rows any) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	quotas := []Quota{{PlantID: ids[0], CustomerCode: "KC-001", CustomerName: "滨江精密制造园", Industry: "装备制造", Period: "2026年Q4", PlanVolumeM3: 10000, BasePrice: 4.2, SupplyPromise: "高峰期保障连续供水", Status: "执行中"}}
	if err := seed(&Quota{}, &quotas); err != nil {
		return err
	}
	var quota Quota
	if err := db.Where("plant_id = ? AND customer_code = ? AND period = ?", ids[0], "KC-001", "2026年Q4").First(&quota).Error; err != nil {
		return err
	}
	bills := []SurchargeBill{{PlantID: ids[0], QuotaID: quota.ID, BillNo: "重点用水户核算单-001", CustomerName: quota.CustomerName, Period: "2026年Q4", PlanVolumeM3: quota.PlanVolumeM3, ActualVolumeM3: 13000, OverVolumeM3: 3000, OverRatePct: 30, BasePrice: quota.BasePrice, Tier1Fee: 4200, Tier2Fee: 4200, TotalSurcharge: 8400, Calculator: "张工", Reviewer: "李工", Status: "已核销"}}
	if err := seed(&SurchargeBill{}, &bills); err != nil {
		return err
	}
	testedAt := time.Now().AddDate(-1, 0, 0)
	balanceTests := []BalanceTest{{PlantID: ids[0], CustomerCode: quota.CustomerCode, CustomerName: quota.CustomerName, AgencyName: "城市节水检测中心", CertNo: "检测资质-示例001", TestedAt: testedAt, ReuseRatePct: 88, LeakageRatePct: 1.5, FirstReviewer: "王工", SecondReviewer: "赵工", Status: "已验收"}}
	if err := seed(&BalanceTest{}, &balanceTests); err != nil {
		return err
	}
	var balance BalanceTest
	if err := db.Where("plant_id = ? AND customer_code = ? AND status = ?", ids[0], quota.CustomerCode, "已验收").Order("id DESC").First(&balance).Error; err != nil {
		return err
	}
	issuedAt := time.Now()
	certs := []SavingCert{{PlantID: ids[0], CustomerCode: quota.CustomerCode, CustomerName: quota.CustomerName, CertNo: "节水企业授牌-示例001", BalanceTestID: balance.ID, Grade: "园区级", ValidUntil: issuedAt.AddDate(2, 0, 0), Issuer: "园区节水管理部门", Status: "已授牌", IssuedAt: &issuedAt}}
	return seed(&SavingCert{}, &certs)
}
