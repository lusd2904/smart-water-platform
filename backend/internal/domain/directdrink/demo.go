package directdrink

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
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		locked := now.Add(-2 * time.Hour)
		var stationCount int64
		if err := tx.Model(&DrinkStation{}).Count(&stationCount).Error; err != nil {
			return err
		}
		if stationCount == 0 {
			seed := []DrinkStation{
				{PlantID: plants[0], StationCode: "ZJ-东湾-01", StationName: "东湾社区直饮水站", CommunityName: "东湾社区", DeltaPBar: 0.42, LastFilterDate: ptrTime(now.Add(-45 * 24 * time.Hour)), Status: "正常供水"},
				{PlantID: plants[0], StationCode: "ZJ-东湾-02", StationName: "滨河花园直饮水站", CommunityName: "滨河花园", DeltaPBar: 1.86, LastFilterDate: ptrTime(now.Add(-120 * 24 * time.Hour)), Status: "停水冲洗锁定", LockedAt: &locked, LockReason: "浑浊度超过0.5 NTU"},
			}
			if len(plants) > 1 {
				seed = append(seed, DrinkStation{PlantID: plants[1], StationCode: "ZJ-南港-01", StationName: "南港邻里中心直饮水站", CommunityName: "南港社区", DeltaPBar: 0.68, LastFilterDate: ptrTime(now.Add(-30 * 24 * time.Hour)), Status: "正常供水"})
			}
			if err := tx.Create(&seed).Error; err != nil {
				return err
			}
		}
		var stations []DrinkStation
		if err := tx.Order("id").Limit(3).Find(&stations).Error; err != nil {
			return err
		}
		var testCount int64
		if err := tx.Model(&QualityTest{}).Count(&testCount).Error; err != nil {
			return err
		}
		if testCount == 0 && len(stations) >= 2 {
			tests := []QualityTest{
				{PlantID: stations[0].PlantID, StationID: stations[0].ID, TestNo: "日检-东湾-0618-01", TurbidityNTU: 0.22, BacteriaCFU: 8, TotalColiform: 0, PH: 7.2, OxygenMgL: 0.7, Tester: "陈晓梅", Passed: true, TestedAt: now.Add(-time.Hour)},
				{PlantID: stations[1].PlantID, StationID: stations[1].ID, TestNo: "日检-滨河-0618-01", TurbidityNTU: 0.73, BacteriaCFU: 62, TotalColiform: 1, PH: 7.8, OxygenMgL: 2.2, Tester: "周海宁", Passed: false, FailReason: "浑浊度超过0.5 NTU；细菌总数超过50 CFU；总大肠菌群不为零；耗氧量超过2.0 mg/L", TestedAt: locked},
			}
			if len(stations) > 2 {
				tests = append(tests, QualityTest{PlantID: stations[2].PlantID, StationID: stations[2].ID, TestNo: "日检-南港-0618-01", TurbidityNTU: 0.31, BacteriaCFU: 12, TotalColiform: 0, PH: 7.0, OxygenMgL: 0.9, Tester: "林晓梅", Passed: true, TestedAt: now.Add(-90 * time.Minute)})
			}
			if err := tx.Create(&tests).Error; err != nil {
				return err
			}
		}
		var filterCount int64
		if err := tx.Model(&FilterChange{}).Count(&filterCount).Error; err != nil {
			return err
		}
		if filterCount == 0 && len(stations) > 0 {
			filters := []FilterChange{{PlantID: stations[0].PlantID, StationID: stations[0].ID, ChangeNo: "换芯-东湾-260601", FilterModel: "RO-1812-75G复合膜芯", HealthPermitNo: "粤卫水字〔2025〕第0186号", Operator: "赵建国", ChangedAt: now.Add(-17 * 24 * time.Hour)}}
			if len(stations) > 2 {
				filters = append(filters, FilterChange{PlantID: stations[2].PlantID, StationID: stations[2].ID, ChangeNo: "换芯-南港-260610", FilterModel: "UF-10寸中空纤维滤芯", HealthPermitNo: "沪卫水字〔2025〕第0312号", Operator: "孙志强", ChangedAt: now.Add(-8 * 24 * time.Hour)})
			}
			if err := tx.Create(&filters).Error; err != nil {
				return err
			}
		}
		var cardCount int64
		if err := tx.Model(&WaterCard{}).Count(&cardCount).Error; err != nil {
			return err
		}
		if cardCount == 0 && len(stations) > 0 {
			cards := []WaterCard{{PlantID: stations[0].PlantID, StationID: stations[0].ID, CardNo: "DW2026001831", HolderName: "王阿姨", BalanceYuan: 26.5, Status: "正常"}}
			if len(stations) > 1 {
				cards = append(cards, WaterCard{PlantID: stations[1].PlantID, StationID: stations[1].ID, CardNo: "BH2026000642", HolderName: "李先生", BalanceYuan: 8, Status: "挂失"})
			}
			return tx.Create(&cards).Error
		}
		return nil
	})
}
func ptrTime(t time.Time) *time.Time { return &t }
