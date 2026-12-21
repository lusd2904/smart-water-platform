package smartvalve

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ValveAsset{}, &HammerEvent{}, &HydrantCheck{}, &ValveWorkOrder{})
}

func validFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func createHammerEvent(db *gorm.DB, event *HammerEvent) error {
	if db == nil || event == nil {
		return errors.New("提交数据不能为空")
	}
	event.EventNo, event.Operator = strings.TrimSpace(event.EventNo), strings.TrimSpace(event.Operator)
	if event.PlantID == 0 || event.AssetID == 0 || event.EventNo == "" || event.Operator == "" {
		return errors.New("厂站、资产、事件编号和操作人不能为空")
	}
	if event.PeakPressureMPa <= 0 || !validFinite(event.PeakPressureMPa) || event.DurationSec < 0 || !validFinite(event.DurationSec) {
		return errors.New("峰值压力必须大于零，持续时间必须为有效非负数")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var asset ValveAsset
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", event.AssetID, event.PlantID).First(&asset).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("资产不存在或不属于该厂站")
			}
			return err
		}
		if asset.DesignPressureMPa <= 0 || !validFinite(asset.DesignPressureMPa) {
			return errors.New("资产设计压力无效")
		}
		ratio := event.PeakPressureMPa / asset.DesignPressureMPa
		switch {
		case ratio > 1.35:
			event.AlertLevel = "水锤红警"
		case ratio >= 1.15:
			event.AlertLevel = "关注"
		default:
			event.AlertLevel = "正常"
		}
		if event.ObservedAt.IsZero() {
			event.ObservedAt = time.Now()
		}
		event.ID = 0
		if err := tx.Create(event).Error; err != nil {
			return err
		}
		if event.AlertLevel == "水锤红警" {
			if err := tx.Model(&ValveAsset{}).Where("id = ?", asset.ID).Update("status", "水锤保护锁定").Error; err != nil {
				return err
			}
			wo := ValveWorkOrder{PlantID: event.PlantID, AssetID: event.AssetID, OrderNo: "水锤检修-" + event.EventNo, OrderType: "水锤检修", TriggerRefNo: event.EventNo, Operator: event.Operator, Status: "待处置"}
			return tx.Create(&wo).Error
		}
		return nil
	})
}

func createHydrantCheck(db *gorm.DB, check *HydrantCheck) error {
	if db == nil || check == nil {
		return errors.New("提交数据不能为空")
	}
	check.CheckNo, check.Inspector = strings.TrimSpace(check.CheckNo), strings.TrimSpace(check.Inspector)
	if check.PlantID == 0 || check.AssetID == 0 || check.CheckNo == "" || check.Inspector == "" {
		return errors.New("厂站、资产、巡检编号和巡检人不能为空")
	}
	if check.StaticPressureMPa < 0 || !validFinite(check.StaticPressureMPa) {
		return errors.New("静压必须为有效非负数")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var asset ValveAsset
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", check.AssetID, check.PlantID).First(&asset).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("资产不存在或不属于该厂站")
			}
			return err
		}
		if asset.AssetType != "市政消火栓" {
			return errors.New("消火栓巡检仅允许市政消火栓资产")
		}
		reasons := make([]string, 0, 3)
		if check.StaticPressureMPa < 0.14 {
			reasons = append(reasons, "静压低于0.14MPa")
		}
		if check.HasLeak {
			reasons = append(reasons, "存在漏水")
		}
		if check.SuspectTheft {
			reasons = append(reasons, "疑似盗水")
		}
		check.Passed, check.FailReason = len(reasons) == 0, strings.Join(reasons, "；")
		if check.CheckedAt.IsZero() {
			check.CheckedAt = time.Now()
		}
		check.ID = 0
		if err := tx.Create(check).Error; err != nil {
			return err
		}
		if !check.Passed {
			if err := tx.Model(&ValveAsset{}).Where("id = ?", asset.ID).Update("status", "待检修").Error; err != nil {
				return err
			}
			orderType := "消火栓维保"
			if check.SuspectTheft {
				orderType = "防盗核查"
			}
			wo := ValveWorkOrder{PlantID: check.PlantID, AssetID: check.AssetID, OrderNo: orderType + "-" + check.CheckNo, OrderType: orderType, TriggerRefNo: check.CheckNo, Operator: check.Inspector, Status: "待处置"}
			return tx.Create(&wo).Error
		}
		return nil
	})
}

func closeWorkOrder(db *gorm.DB, id uint, checkNote, verifier string) error {
	if db == nil || id == 0 {
		return errors.New("工单编号不正确")
	}
	checkNote, verifier = strings.TrimSpace(checkNote), strings.TrimSpace(verifier)
	if checkNote == "" || verifier == "" {
		return errors.New("验收备注和验收人不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var order ValveWorkOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("工单不存在")
			}
			return err
		}
		if order.Status != "待处置" {
			return errors.New("工单已闭环")
		}
		if strings.EqualFold(strings.TrimSpace(order.Operator), verifier) {
			return errors.New("验收人不得与操作人相同")
		}
		now := time.Now()
		result := tx.Model(&ValveWorkOrder{}).Where("id = ? AND status = ?", id, "待处置").Updates(map[string]any{"check_note": checkNote, "verifier": verifier, "status": "已闭环", "closed_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("工单已闭环")
		}
		var pending int64
		if err := tx.Model(&ValveWorkOrder{}).Where("plant_id = ? AND asset_id = ? AND status = ?", order.PlantID, order.AssetID, "待处置").Count(&pending).Error; err != nil {
			return err
		}
		if pending == 0 {
			return tx.Model(&ValveAsset{}).Where("id = ? AND plant_id = ?", order.AssetID, order.PlantID).Update("status", "正常运行").Error
		}
		return nil
	})
}
