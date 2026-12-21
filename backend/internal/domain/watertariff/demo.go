package watertariff

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var count int64
	if err := db.Table("plants").Count(&count).Error; err != nil {
		return nil
	}
	if count == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plantIDs []uint
	if err := db.Table("plants").Order("id").Limit(2).Pluck("id", &plantIDs).Error; err != nil {
		return err
	}
	for i, pid := range plantIDs {
		var n int64
		if err := db.Model(&CostAudit{}).Where("plant_id = ?", pid).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			v := CostAudit{PlantID: pid, AuditNo: fmt.Sprintf("成本监审-%d-001", 2026+i), PeriodYear: 2026 + i, PermittedCostWan: 8200, EffectiveAssetWan: 15000, ReturnRatePct: 5.5, PermittedRevWan: 9025, Preparer: "成本核算科", Reviewer: "价格管理科", Status: "已审定", ReviewedAt: timePtr(time.Now())}
			if err := db.Create(&v).Error; err != nil {
				return err
			}
		}
		var a CostAudit
		if err := db.Where("plant_id = ?", pid).Order("id").First(&a).Error; err != nil {
			return err
		}
		if err := db.Model(&TariffPlan{}).Where("plant_id = ?", pid).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			p := TariffPlan{PlantID: pid, AuditID: a.ID, PlanNo: fmt.Sprintf("供水调价-%d-001", 2026+i), CustomerClass: "居民生活", CurrentPriceYuan: 2.8, ProposedPriceYuan: 3.1, Applicant: "价格管理科", Status: "草稿"}
			if err := db.Create(&p).Error; err != nil {
				return err
			}
			hr := HearingRecord{PlantID: pid, PlanID: p.ID, HearingNo: fmt.Sprintf("价格听证-%d-001", 2026+i), Venue: "厂站会议中心", AttendeeCount: 18, Summary: "围绕供水成本、服务质量与居民承受能力开展听证。", HeldAt: time.Now()}
			if err := db.Create(&hr).Error; err != nil {
				return err
			}
		}
		if err := db.Model(&SubsidyClaim{}).Where("plant_id = ?", pid).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			v := SubsidyClaim{PlantID: pid, ClaimNo: fmt.Sprintf("政策补贴-%d-001", 2026+i), PolicyBasis: "落实供水保障政策形成的政策性亏损补偿", AmountWan: 125, Applicant: "财务管理科", Status: "待拨付"}
			if err := db.Create(&v).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
func timePtr(t time.Time) *time.Time { return &t }
