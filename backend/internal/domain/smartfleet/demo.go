package smartfleet

import (
	"gorm.io/gorm"
	"time"
)

// PolishDemoData 仅在真实厂站存在时补齐空业务表，已有记录保持不变。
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
	pick := func(i int) uint { return ids[i%len(ids)] }
	now := time.Now()
	vehicles := []Vehicle{
		{PlantID: pick(0), PlateNo: "抢修车甲01", VehicleType: "工程抢修车", StdFuelPer100Km: 13.2, OdometerKm: 28640, InspectionDue: now.AddDate(0, 5, 0), InsuranceDue: now.AddDate(0, 8, 0), Status: "待命"},
		{PlantID: pick(1), PlateNo: "泵车乙02", VehicleType: "移动泵车", StdFuelPer100Km: 18.5, OdometerKm: 17320, InspectionDue: now.AddDate(0, 3, 0), InsuranceDue: now.AddDate(0, 7, 0), Status: "待命"},
		{PlantID: pick(2), PlateNo: "吸污车丙03", VehicleType: "吸污车", StdFuelPer100Km: 15.8, OdometerKm: 41200, InspectionDue: now.AddDate(0, 2, 0), InsuranceDue: now.AddDate(0, 6, 0), Status: "待命"},
	}
	var n int64
	if err := db.Model(&Vehicle{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		if err := db.Create(&vehicles).Error; err != nil {
			return err
		}
	}
	return nil
}
