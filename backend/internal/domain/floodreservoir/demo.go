package floodreservoir

import (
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
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&ReservoirAsset{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			assets := []ReservoirAsset{{PlantID: plants[0], ResCode: "SK-XY-01", ResName: "新源水库", FloodLimitM: 156.5, CurrentLevelM: 154.2, TotalCapWanM3: 8600, Status: "汛限预警"}}
			if len(plants) > 1 {
				assets = append(assets, ReservoirAsset{PlantID: plants[1], ResCode: "SK-HS-02", ResName: "河山水库", FloodLimitM: 121.8, CurrentLevelM: 119.6, TotalCapWanM3: 5200, Status: "正常蓄水"})
			}
			if err := tx.Create(&assets).Error; err != nil {
				return err
			}
		}
		var reservoirs []ReservoirAsset
		if err := tx.Order("id").Find(&reservoirs).Error; err != nil || len(reservoirs) == 0 {
			return err
		}
		now := time.Now()
		if err := tx.Model(&PreReleaseCalc{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := tx.Create(&PreReleaseCalc{PlantID: reservoirs[0].PlantID, ReservoirID: reservoirs[0].ID, CalcNo: "预泄演算-新源-001", InflowM3S: 120, OutflowM3S: 210, DurationHours: 6, VacatedWanM3: 194.4, Operator: "防汛调度科", CalculatedAt: now.Add(-2 * time.Hour)}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&DispatchOrder{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := tx.Create(&DispatchOrder{PlantID: reservoirs[0].PlantID, ReservoirID: reservoirs[0].ID, OrderNo: "泄洪令-新源-001", TargetOutflowM3S: 240, Reason: "汛期来水偏大，提前预泄腾库保障下游安全", Drafter: "值班调度员", Status: "待双签"}).Error; err != nil {
				return err
			}
		}
		var orders []DispatchOrder
		if err := tx.Order("id").Find(&orders).Error; err != nil || len(orders) == 0 {
			return err
		}
		if err := tx.Model(&DownstreamAck{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return tx.Create(&DownstreamAck{PlantID: orders[0].PlantID, OrderID: orders[0].ID, AckNo: "乡镇叫应-新源-001", TownName: "溪口镇", ContactPerson: "镇防办主任周华", Status: "待叫应"}).Error
		}
		return nil
	})
}
