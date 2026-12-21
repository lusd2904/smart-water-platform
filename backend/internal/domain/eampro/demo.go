package eampro

import "gorm.io/gorm"

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return db.AutoMigrate(&CbmRecord{}, &SpareStock{}, &VMISettlement{}, &Supplier{}, &Bid{}, &LCCRecord{}, &ScrapApproval{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		var n int64
		var err error
		if err = db.Model(&CbmRecord{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			v, t, iron := 2.0, 49.0, 11.0
			h, r, s := CalculateCBM(&v, &t, &iron)
			if err = db.Create(&[]CbmRecord{{PlantID: id, AssetCode: "泵机-A", AssetName: "进水提升泵", Vibration: &v, Temperature: &t, IronPpm: &iron, Health: h, RULHours: r, Status: s}, {PlantID: id, AssetCode: "风机-A", AssetName: "曝气风机", Status: "待补测"}, {PlantID: id, AssetCode: "阀门-A", AssetName: "出水阀门", Status: "待检修"}}).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&SpareStock{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			rows := []SpareStock{{PlantID: id, Code: "轴承-6205", Name: "泵机轴承", OnHand: 8, DailyUse: 1, LeadDays: 5, SafetyDays: 3}, {PlantID: id, Code: "密封圈-01", Name: "机械密封圈", OnHand: 2, DailyUse: 1, LeadDays: 7, SafetyDays: 4}, {PlantID: id, Code: "滤芯-02", Name: "润滑油滤芯", OnHand: 20, DailyUse: 1, LeadDays: 3, SafetyDays: 2}}
			for j := range rows {
				rows[j].SafetyStock, rows[j].ReorderPoint, rows[j].Suggested = CalculateStock(rows[j].OnHand, rows[j].DailyUse, rows[j].LeadDays, rows[j].SafetyDays)
			}
			if err = db.Create(&rows).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&VMISettlement{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err = db.Create(&[]VMISettlement{{PlantID: id, Supplier: "华东机电", Item: "泵机轴承", Consumed: 12, Settled: 10, Status: "待结算"}, {PlantID: id, Supplier: "清源备件", Item: "机械密封圈", Status: "待登记消耗"}, {PlantID: id, Supplier: "华东机电", Item: "滤芯", Consumed: 5, Settled: 5, Status: "已结算"}}).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&Supplier{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err = db.Create(&[]Supplier{{PlantID: id, Name: "华东机电", CreditCode: "91320000DEMO0001", Status: "准入有效", Category: "设备备件"}, {PlantID: id, Name: "清源备件", CreditCode: "91320000DEMO0002", Status: "待年审", Category: "设备备件"}, {PlantID: id, Name: "失信供应商示例", CreditCode: "91320000DEMO0003", Status: "黑名单", Blacklisted: true, Category: "设备备件"}}).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&Bid{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			var s Supplier
			if err = db.Where("plant_id = ? AND blacklisted = ?", id, false).First(&s).Error; err != nil {
				return err
			}
			if err = db.Create(&[]Bid{{PlantID: id, Title: "泵机备件年度采购", SupplierID: s.ID, TechScore: 88, BizScore: 91, TechWeight: 60, BizWeight: 40, TotalScore: 89.2, Status: "评标中"}, {PlantID: id, Title: "仪表备件采购", SupplierID: s.ID, TechScore: 82, BizScore: 86, TechWeight: 60, BizWeight: 40, TotalScore: 83.6, Status: "待定标"}, {PlantID: id, Title: "检修工具采购", SupplierID: s.ID, Status: "已定标", Applicant: "张工", Approver: "李工"}}).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&LCCRecord{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err = db.Create(&[]LCCRecord{{PlantID: id, AssetCode: "泵机-A", Stage: "采购", Amount: 32}, {PlantID: id, AssetCode: "泵机-A", Stage: "维保", Amount: 3.8}, {PlantID: id, AssetCode: "风机-A", Stage: "大修", Amount: 8}}).Error; err != nil {
				return err
			}
		}
		if err = db.Model(&ScrapApproval{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err = db.Create(&[]ScrapApproval{{PlantID: id, AssetCode: "旧泵-01", NetResidual: 0.8, Status: "待审签"}, {PlantID: id, AssetCode: "旧电机-02", NetResidual: 0.2, FinanceSigner: "周会计", Status: "待设备签核"}, {PlantID: id, AssetCode: "旧阀门-03", Status: "待审批"}}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
