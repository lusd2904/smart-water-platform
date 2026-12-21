package emergencycmd

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

func PolishDemoData(db *gorm.DB) error {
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
	if err := EnsureSchema(db); err != nil {
		return err
	}
	seed := func(model, rows any) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	pick := func(i int) uint { return ids[i%len(ids)] }
	now := time.Now()
	incidents := []Incident{{PlantID: pick(0), IncidentNo: fmt.Sprintf("应急-%s-01", now.Format("060102")), Title: "滨河片区强降雨内涝处置", Category: "防汛内涝", Level: "II", Reporter: "值班员周宁", Commander: "总指挥李明", Status: "处置中", Summary: "启动泵站联排，持续跟踪河道水位。", StartedAt: now.Add(-2 * time.Hour)}, {PlantID: pick(1), IncidentNo: fmt.Sprintf("应急-%s-02", now.Format("060102")), Title: "输水干管爆管抢修", Category: "爆管停水", Level: "III", Reporter: "调度员陈涛", Commander: "", Status: "处置中", Summary: "已完成阀门隔离并组织抢修。", StartedAt: now.Add(-time.Hour)}}
	if err := seed(&Incident{}, &incidents); err != nil {
		return err
	}
	warehouses := []WarehouseItem{{PlantID: pick(0), ItemCode: "防汛-泵车-01", ItemName: "移动泵车", Category: "移动泵车", Unit: "台", TotalQty: 6, AvailableQty: 6, Location: "一号防汛库", Status: "可用"}, {PlantID: pick(0), ItemCode: "防汛-沙袋-01", ItemName: "防汛沙袋", Category: "防汛沙袋", Unit: "袋", TotalQty: 500, AvailableQty: 500, Location: "一号防汛库", Status: "可用"}, {PlantID: pick(1), ItemCode: "应急-发电机-01", ItemName: "应急发电机", Category: "发电机", Unit: "台", TotalQty: 4, AvailableQty: 4, Location: "设备库", Status: "可用"}}
	if err := seed(&WarehouseItem{}, &warehouses); err != nil {
		return err
	}
	var incident Incident
	var item WarehouseItem
	if err := db.Order("id ASC").First(&incident).Error; err != nil {
		return err
	}
	if err := db.Order("id ASC").First(&item).Error; err != nil {
		return err
	}
	toPlantID := uint(0)
	for _, candidate := range ids {
		if candidate != item.PlantID {
			toPlantID = candidate
			break
		}
	}
	transfers := []TransferOrder{{PlantID: item.PlantID, ToPlantID: toPlantID, ItemID: item.ID, IncidentID: incident.ID, TransferNo: "应急调拨-物资支援-01", Qty: 1, Dispatcher: "应急调度中心", Receiver: "厂站抢险组", Status: "调拨中", DispatchedAt: now, Remark: "防汛抢险物资支援"}}
	var transferCount int64
	if err := db.Model(&TransferOrder{}).Count(&transferCount).Error; err != nil {
		return err
	}
	if transferCount == 0 && toPlantID != 0 {
		if err := db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&WarehouseItem{}).Where("id = ? AND available_qty >= ?", item.ID, 1).UpdateColumn("available_qty", gorm.Expr("available_qty - 1"))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return nil
			}
			return tx.Create(&transfers[0]).Error
		}); err != nil {
			return err
		}
	}
	actions := []AfterAction{{PlantID: incident.PlantID, IncidentID: incident.ID, Author: "抢险负责人周宁", Reviewer: "安全复核王敏", RootCause: "强降雨导致低洼片区积水增长较快。", Measures: "补充移动泵车前置点并完善夜间联络机制。", Archived: true, ArchivedAt: &now}}
	return seed(&AfterAction{}, &actions)
}
