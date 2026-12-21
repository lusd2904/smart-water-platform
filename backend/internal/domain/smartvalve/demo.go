package smartvalve

import (
	"errors"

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
	return nil
}
