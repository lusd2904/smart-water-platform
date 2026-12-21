package smartvalve

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(1).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := plants[0].ID
	var count int64
	if err := db.Model(&ValveAsset{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		assets := []ValveAsset{
			{PlantID: p, AssetCode: "供水阀-001", AssetName: "北区调流调压阀", AssetType: "调流调压阀", Location: "北区一号井", DesignPressureMPa: 0.80, Status: "正常运行"},
			{PlantID: p, AssetCode: "空气阀-001", AssetName: "高点复合空气阀", AssetType: "空气阀", Location: "主干管高点", DesignPressureMPa: 0.60, Status: "正常运行"},
			{PlantID: p, AssetCode: "消火栓-001", AssetName: "南门市政消火栓", AssetType: "市政消火栓", Location: "南门道路东侧", DesignPressureMPa: 0.60, Status: "正常运行"},
		}
		if err := db.Create(&assets).Error; err != nil {
			return err
		}
	}
	var assets []ValveAsset
	if err := db.Order("id").Find(&assets).Error; err != nil || len(assets) == 0 {
		return err
	}
	now := time.Now()
	if err := db.Model(&HammerEvent{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		if err := db.Create(&HammerEvent{PlantID: assets[0].PlantID, AssetID: assets[0].ID, EventNo: "水锤-北区-001", PeakPressureMPa: 0.96, DurationSec: 4.5, AlertLevel: "关注", Operator: "值守员陈明", ObservedAt: now.Add(-2 * time.Hour)}).Error; err != nil {
			return err
		}
	}
	hydrant := assets[0]
	for _, a := range assets {
		if a.AssetType == "市政消火栓" {
			hydrant = a
			break
		}
	}
	if err := db.Model(&HydrantCheck{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 && hydrant.AssetType == "市政消火栓" {
		if err := db.Create(&HydrantCheck{PlantID: hydrant.PlantID, AssetID: hydrant.ID, CheckNo: "消检-南门-001", StaticPressureMPa: 0.28, HasLeak: false, SuspectTheft: false, Inspector: "巡检员林涛", Passed: true, CheckedAt: now.Add(-time.Hour)}).Error; err != nil {
			return err
		}
	}
	if err := db.Model(&ValveWorkOrder{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		if err := db.Create(&ValveWorkOrder{PlantID: assets[0].PlantID, AssetID: assets[0].ID, OrderNo: "水锤核查-北区-001", OrderType: "水锤检修", TriggerRefNo: "水锤-北区-001", Operator: "值守员陈明", Status: "待处置"}).Error; err != nil {
			return err
		}
	}
	return nil
}
