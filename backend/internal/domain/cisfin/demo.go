package cisfin

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData is safe to call repeatedly and never creates data before plants exist.
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plant model.Plant
	if db.Order("id").First(&plant).Error != nil {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var user KeyUser
	if err := db.Where("plant_id = ? AND account_no = ?", plant.ID, "DEMO-CIS-001").First(&user).Error; err != nil {
		user = KeyUser{PlantID: plant.ID, AccountNo: "DEMO-CIS-001", UserName: "示例重点用户", SeasonalBaseline: 1200, NightMinFlow: 1.8, RecentUsage: 1980, Status: "active"}
		if err := db.Create(&user).Error; err != nil {
			return err
		}
	}
	var rule ClearingRule
	if db.Where("plant_id = ? AND version = ? AND channel = ?", plant.ID, "V1", "银行托收").First(&rule).Error != nil {
		if err := db.Create(&ClearingRule{PlantID: plant.ID, Version: "V1", Channel: "银行托收", FeeRate: .001, Locked: true}).Error; err != nil {
			return err
		}
	}
	return nil
}
