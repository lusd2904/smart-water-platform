package floodreservoir

import "gorm.io/gorm"

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []uint
	if err := db.Table("plants").Order("id").Limit(2).Pluck("id", &plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var count int64
	if err := db.Model(&ReservoirAsset{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		assets := []ReservoirAsset{{PlantID: plants[0], ResCode: "SK-XY-01", ResName: "新源水库", FloodLimitM: 156.5, CurrentLevelM: 154.2, TotalCapWanM3: 8600, Status: "汛限预警"}}
		if len(plants) > 1 {
			assets = append(assets, ReservoirAsset{PlantID: plants[1], ResCode: "SK-HS-02", ResName: "河山水库", FloodLimitM: 121.8, CurrentLevelM: 119.6, TotalCapWanM3: 5200, Status: "正常蓄水"})
		}
		return tx.Create(&assets).Error
	})
}
