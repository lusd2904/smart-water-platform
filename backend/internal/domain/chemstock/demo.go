package chemstock

import (
	"swplatform/internal/model"
	"time"

	"gorm.io/gorm"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if e := db.Order("id").Find(&plants).Error; e != nil {
		return e
	}
	if len(plants) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	p := plants[0]
	var n int64
	if e := db.Model(&StorageBay{}).Where("plant_id=?", p.ID).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		b1 := StorageBay{PlantID: p.ID, BayCode: "CHEM-A", BayName: "药剂库位A（一般）", HazardClass: "一般药剂", CapacityTon: 20, Status: "正常"}
		b2 := StorageBay{PlantID: p.ID, BayCode: "CHEM-ACID", BayName: "危化专库B（强酸）", HazardClass: "强酸", CapacityTon: 10, Status: "正常"}
		if e := tx.Create(&b1).Error; e != nil {
			return e
		}
		if e := tx.Create(&b2).Error; e != nil {
			return e
		}
		exp := time.Now().AddDate(1, 0, 0)
		l := ChemLot{PlantID: p.ID, BayID: b1.ID, LotNo: "LOT-2026-001", ChemName: "聚合氯化铝", HazardClass: "一般药剂", QtyTon: 2.5, ExpiryDate: &exp, Status: "在库"}
		if e := tx.Create(&l).Error; e != nil {
			return e
		}
		acidExp := time.Now().AddDate(0, 6, 0)
		la := ChemLot{PlantID: p.ID, BayID: b2.ID, LotNo: "LOT-2026-002", ChemName: "工业盐酸", HazardClass: "强酸", QtyTon: 1.2, ExpiryDate: &acidExp, Status: "在库"}
		if e := tx.Create(&la).Error; e != nil {
			return e
		}
		txn := ChemTxn{PlantID: p.ID, BayID: b1.ID, LotID: l.ID, TxnNo: "TXN-2026-001", TxnType: "出库", QtyTon: 0.3, Handler: "库管员甲", Status: "待复核"}
		if e := tx.Create(&txn).Error; e != nil {
			return e
		}
		audit := StocktakeAudit{PlantID: p.ID, LotID: l.ID, AuditNo: "ST-2026-001", BookQtyTon: 2.5, CountedQtyTon: 2.45, DiffTon: -0.05, Counter: "盘点员乙", Status: "待审核"}
		return tx.Create(&audit).Error
	})
}
