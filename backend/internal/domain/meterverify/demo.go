package meterverify

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	var plant model.Plant
	if e := db.Order("id").First(&plant).Error; e != nil {
		return nil
	}
	now := time.Now()
	due := now.AddDate(1, 0, 0)
	m := TradeMeter{PlantID: plant.ID, MeterCode: "贸易总表-001", CustomerName: "滨江制造有限公司", CaliberDN: 80, InstallAt: &now, NextVerifyDue: &due, Status: "拆检中"}
	if e := db.Unscoped().Where("meter_code = ?", m.MeterCode).Attrs(m).FirstOrCreate(&m).Error; e != nil {
		return e
	}
	o := VerifyOrder{PlantID: plant.ID, MeterID: m.ID, OrderNo: "检定工单-2026-001", VerifyAgency: "市计量检定中心", OldReadingM3: 128860, Creator: "计量管理员", Status: "待核定"}
	if e := db.Unscoped().Where("order_no = ?", o.OrderNo).Attrs(o).FirstOrCreate(&o).Error; e != nil {
		return e
	}
	c := VerifyCert{PlantID: plant.ID, MeterID: m.ID, OrderID: o.ID, CertNo: "检定证书-2026-001", ErrorPct: 2.35, Passed: false, Tester: "检定工程师", VerifiedAt: &now}
	if e := db.Unscoped().Where("cert_no = ?", c.CertNo).Attrs(c).FirstOrCreate(&c).Error; e != nil {
		return e
	}
	b := FeeAdjustBill{PlantID: plant.ID, MeterID: m.ID, CertID: c.ID, BillNo: "退补单-2026-001", DisputeM3: 1200, UnitPrice: 4.2, AdjustYuan: Round2(1200 * 2.35 / 100 * 4.2), Direction: "退费", Calculator: "计费复核员", Status: "待审定"}
	return db.Unscoped().Where("bill_no = ?", b.BillNo).Attrs(b).FirstOrCreate(&b).Error
}
