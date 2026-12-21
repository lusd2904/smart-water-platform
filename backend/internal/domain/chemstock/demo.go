package chemstock

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if e := db.Find(&plants).Error; e != nil {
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
	b := StorageBay{PlantID: p.ID, BayCode: "CHEM-A", BayName: "药剂库位A", HazardClass: "一般药剂", CapacityTon: 20, Status: "正常"}
	if e := db.Create(&b).Error; e != nil {
		return e
	}
	return db.Create(&ChemLot{PlantID: p.ID, BayID: b.ID, LotNo: "LOT-2026-001", ChemName: "聚合氯化铝", HazardClass: "一般药剂", QtyTon: 2, ExpiryDate: time.Now().AddDate(1, 0, 0), Status: "在库"}).Error
}
