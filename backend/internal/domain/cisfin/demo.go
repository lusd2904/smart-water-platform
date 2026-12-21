package cisfin

import (
	"fmt"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData seeds a compact, idempotent lifecycle sample after real plants exist.
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		plantID := func(i int) uint { return plants[i%len(plants)].ID }
		var count int64
		if err := tx.Model(&EInvoice{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			rows := []EInvoice{
				{PlantID: plantID(0), AccountNo: "示例户号-001", BillNo: "水费账单-2026-01-001", IdempotencyKey: "演示开票申请-001", Amount: 128.50, TaxAmount: 7.71, Status: "applied"},
				{PlantID: plantID(1), AccountNo: "示例户号-002", BillNo: "水费账单-2026-01-002", IdempotencyKey: "演示已签发-002", InvoiceNo: "演示发票-202601-002", Amount: 680.00, TaxAmount: 40.80, Status: "issued"},
				{PlantID: plantID(2), AccountNo: "示例户号-003", BillNo: "水费账单-2026-01-003", IdempotencyKey: "演示蓝字已作废-003", InvoiceNo: "演示蓝字发票-202601-003", Amount: 255.00, TaxAmount: 15.30, Status: "voided", Reason: "错开票据红冲"},
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
			red := EInvoice{PlantID: rows[2].PlantID, AccountNo: rows[2].AccountNo, BillNo: rows[2].BillNo, IdempotencyKey: "演示红字发票-003", InvoiceNo: "演示红字发票-202601-003", Amount: rows[2].Amount, TaxAmount: rows[2].TaxAmount, Status: "red", OriginalID: rows[2].ID, Reason: "错开票据红冲"}
			if err := tx.Create(&red).Error; err != nil {
				return err
			}
		}
		var batches []CollectionBatch
		if err := tx.Model(&CollectionBatch{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			batches = []CollectionBatch{
				{PlantID: plantID(0), BatchNo: "演示对账批次-001", BankName: "示例城市商业银行", Status: "reconciled", TotalAmount: 128.50},
				{PlantID: plantID(1), BatchNo: "演示对账批次-002", BankName: "示例城市商业银行", Status: "exception", TotalAmount: 680.00},
				{PlantID: plantID(2), BatchNo: "演示对账批次-003", BankName: "示例农村商业银行", Status: "reconciled", TotalAmount: 255.00},
				{PlantID: plantID(3), BatchNo: "演示对账批次-004", BankName: "示例农村商业银行", Status: "pending", TotalAmount: 92.00},
			}
			if err := tx.Create(&batches).Error; err != nil {
				return err
			}
		} else if err := tx.Order("id").Limit(4).Find(&batches).Error; err != nil {
			return err
		}
		if len(batches) == 0 {
			return fmt.Errorf("演示清分批次无法读取")
		}
		if err := tx.Model(&CollectionDetail{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			rows := []CollectionDetail{
				{PlantID: plantID(0), BatchID: batches[0%len(batches)].ID, ChannelTxnNo: "演示渠道交易-001", BillNo: "水费账单-2026-01-001", AccountNo: "示例户号-001", Amount: 128.50, BankAmount: 128.50, Status: "matched"},
				{PlantID: plantID(1), BatchID: batches[1%len(batches)].ID, ChannelTxnNo: "演示渠道交易-002", BillNo: "水费账单-2026-01-002", AccountNo: "示例户号-002", Amount: 680.00, BankAmount: 678.00, Status: "exception", Exception: "金额短款 2.00 元"},
				{PlantID: plantID(2), BatchID: batches[2%len(batches)].ID, ChannelTxnNo: "演示渠道交易-003", BillNo: "水费账单-2026-01-003", AccountNo: "示例户号-003", Amount: 255.00, BankAmount: 255.00, Status: "pending", Applicant: "渠道操作员甲"},
				{PlantID: plantID(3), BatchID: batches[3%len(batches)].ID, ChannelTxnNo: "演示渠道交易-004", BillNo: "水费账单-2026-01-004", AccountNo: "示例户号-004", Amount: 92.00, BankAmount: 93.00, Status: "exception", Exception: "金额长款 1.00 元"},
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&ClearingRule{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			rows := []ClearingRule{
				{PlantID: plantID(0), Version: "演示清分规则-V1", Channel: "银行托收", FeeRate: .001, Locked: true},
				{PlantID: plantID(1), Version: "演示清分规则-V2", Channel: "微信支付", FeeRate: .002, Locked: true},
				{PlantID: plantID(2), Version: "演示清分规则-V3", Channel: "支付宝", FeeRate: .002, Locked: false},
				{PlantID: plantID(3), Version: "演示清分规则-V4", Channel: "柜面缴费", FeeRate: 0, Locked: false},
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&TariffHearing{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			rows := []TariffHearing{
				{PlantID: plantID(0), Version: "演示阶梯水价-草案", Status: "draft", OldRate: 2.20, NewRate: 2.35},
				{PlantID: plantID(1), Version: "演示阶梯水价-听证", Status: "hearing", OldRate: 2.20, NewRate: 2.40, HearingRecord: "居民代表、人大代表及价格主管部门参加听证"},
				{PlantID: plantID(2), Version: "演示阶梯水价-公示", Status: "public", OldRate: 2.20, NewRate: 2.45, HearingRecord: "已完成居民代表听证并形成纪要", PublicDays: 10},
				{PlantID: plantID(3), Version: "演示阶梯水价-生效", Status: "active", OldRate: 2.10, NewRate: 2.30, HearingRecord: "听证、公示及审批手续齐全", PublicDays: 14, ApprovedBy: "价格主管部门审批人"},
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		var users []KeyUser
		if err := tx.Model(&KeyUser{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			users = []KeyUser{
				{PlantID: plantID(0), AccountNo: "重点用户-餐饮-001", UserName: "清源餐饮中心", SeasonalBaseline: 1200, NightMinFlow: 1.8, RecentUsage: 1980, Status: "active"},
				{PlantID: plantID(1), AccountNo: "重点用户-制造-002", UserName: "江湾精密制造厂", SeasonalBaseline: 5300, NightMinFlow: 4.2, RecentUsage: 6100, Status: "active"},
				{PlantID: plantID(2), AccountNo: "重点用户-酒店-003", UserName: "滨河商务酒店", SeasonalBaseline: 2800, NightMinFlow: .4, RecentUsage: 1160, Status: "watch"},
				{PlantID: plantID(3), AccountNo: "重点用户-物流-004", UserName: "东城冷链物流园", SeasonalBaseline: 7600, NightMinFlow: 6.1, RecentUsage: 10400, Status: "active"},
			}
			if err := tx.Create(&users).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&AuditSignal{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if len(users) == 0 {
				if err := tx.Where("plant_id IN ?", plantIDs(plants)).Order("id").Limit(4).Find(&users).Error; err != nil {
					return err
				}
			}
			rows := make([]AuditSignal, 0, len(users))
			for i, user := range users {
				status := "ai_review"
				fieldChecked, reviewer, recovery := false, "", float64(0)
				if i == 1 {
					status, fieldChecked, reviewer, recovery = "recovery_confirmed", true, "现场复核员李工", 426.80
				}
				rows = append(rows, AuditSignal{PlantID: user.PlantID, KeyUserID: user.ID, Score: float64(72 + i*6), Evidence: fmt.Sprintf("季节基线 %.1f，近期用水 %.1f，夜间最小流量 %.1f；需结合现场表计与管线巡查核实", user.SeasonalBaseline, user.RecentUsage, user.NightMinFlow), Status: status, FieldChecked: fieldChecked, Reviewer: reviewer, RecoveryAmount: recovery})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func plantIDs(plants []model.Plant) []uint {
	ids := make([]uint, 0, len(plants))
	for _, plant := range plants {
		ids = append(ids, plant.ID)
	}
	return ids
}
