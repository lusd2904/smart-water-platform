package groupfinance

import (
	"gorm.io/gorm"
	"time"
)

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
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if e := tx.Model(&CapInstrument{}).Count(&count).Error; e != nil {
			return e
		}
		if count == 0 {
			caps := []CapInstrument{{PlantID: ids[0], InstrumentNo: "专项债二〇二六一期", Name: "污水处理提质增效专项债", InstrumentType: "专项债", TotalAmountWan: 12000, UsedAmountWan: 4200, CouponRatePct: 2.65, Status: "有效"}, {PlantID: ids[0], InstrumentNo: "公募REITs扩募一期", Name: "水务基础设施公募REITs", InstrumentType: "公募REITs", TotalAmountWan: 8000, UsedAmountWan: 8000, CouponRatePct: 3.1, Status: "已结清"}}
			if e := tx.Create(&caps).Error; e != nil {
				return e
			}
		}
		var caps []CapInstrument
		if e := tx.Order("id").Find(&caps).Error; e != nil {
			return e
		}
		if len(caps) == 0 {
			return nil
		}
		if err := tx.Model(&Drawdown{}).Where("status = '' OR status IS NULL").Update("status", "已拨付").Error; err != nil {
			return err
		}
		count = 0
		if e := tx.Model(&Drawdown{}).Count(&count).Error; e != nil {
			return e
		}
		if count == 0 {
			approvedAt := time.Now().AddDate(0, 0, -17)
			rows := []Drawdown{
				{PlantID: caps[0].PlantID, InstrumentID: caps[0].ID, DrawdownNo: "拨付审核二〇二六〇一", PurposeType: "管网改造", AmountWan: 4200, AuditDocNo: "财审二〇二六〇〇八", Applicant: "陈立", Approver: "周敏", Status: "已拨付", ApprovedAt: &approvedAt, CreatedAt: time.Now().AddDate(0, 0, -18)},
				{PlantID: caps[0].PlantID, InstrumentID: caps[0].ID, DrawdownNo: "拨付审核二〇二六〇二", PurposeType: "涉水工程", AmountWan: 800, AuditDocNo: "财审二〇二六〇一二", Applicant: "林志强", Status: "待审批", CreatedAt: time.Now().AddDate(0, 0, -2)},
			}
			if e := tx.Create(&rows).Error; e != nil {
				return e
			}
		}
		count = 0
		if e := tx.Model(&Repayment{}).Count(&count).Error; e != nil {
			return e
		}
		if count == 0 {
			now := time.Now()
			rows := []Repayment{{PlantID: caps[0].PlantID, InstrumentID: caps[0].ID, RepayNo: "还款计划二〇二六一期", DueDate: now.AddDate(0, 1, 0), PrincipalWan: 600, InterestWan: 88, TotalWan: 688, Payer: "", Status: "待划款"}, {PlantID: caps[0].PlantID, InstrumentID: caps[0].ID, RepayNo: "还款计划二〇二五四期", DueDate: now.AddDate(0, -3, 0), PrincipalWan: 500, InterestWan: 91, TotalWan: 591, Payer: "财务中心", Status: "已划款", PaidAt: &now}}
			if e := tx.Create(&rows).Error; e != nil {
				return e
			}
		}
		count = 0
		if e := tx.Model(&DscrTest{}).Count(&count).Error; e != nil {
			return e
		}
		if count == 0 {
			values := []float64{900, 1200, 1500}
			names := []string{"保守经营情景", "基准经营情景", "收入增长情景"}
			levels := []string{"红色预警", "黄色关注", "健康"}
			rows := make([]DscrTest, 3)
			for i := range rows {
				ratio, e := buildDscr(DscrTest{PlantID: caps[0].PlantID, InstrumentID: caps[0].ID, TestNo: "偿债压力测试二〇二六〇" + []string{"一", "二", "三"}[i], ScenarioName: names[i], EbitdaWan: values[i], DebtServiceWan: 1000})
				if e != nil {
					return e
				}
				ratio.RiskLevel = levels[i]
				rows[i] = ratio
			}
			if e := tx.Create(&rows).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
