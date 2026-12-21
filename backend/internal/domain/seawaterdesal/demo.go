package seawaterdesal

import (
	"gorm.io/gorm"
	"time"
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
		if err := tx.Model(&SwroTrain{}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		now := time.Now()
		trains := []SwroTrain{{PlantID: plants[0], TrainCode: "RO-A", TrainName: "东湾一期反渗透膜列 A", CapacityM3Day: 12000, Status: "正常产水"}, {PlantID: plants[0], TrainCode: "RO-B", TrainName: "东湾一期反渗透膜列 B", CapacityM3Day: 12000, Status: "需化学清洗"}}
		if len(plants) > 1 {
			trains = append(trains, SwroTrain{PlantID: plants[1], TrainCode: "RO-C", TrainName: "南港净水反渗透膜列 C", CapacityM3Day: 8000, Status: "正常产水"})
		}
		if err := tx.Create(&trains).Error; err != nil {
			return err
		}
		logs := []RoLog{{PlantID: trains[0].PlantID, TrainID: trains[0].ID, LogNo: "运行记录-2026-0618-A", FeedFlowM3H: 520, PermeateFlowM3H: 218, FeedTdsMgL: 34700, PermeateTdsMgL: 92, PowerKW: 735, DeltaPBar: 2.35, RecoveryPct: 41.92, SaltRejPct: 99.73, SpecEnergyKwhM3: 3.37, LoggedAt: now.Add(-2 * time.Hour)}, {PlantID: trains[1].PlantID, TrainID: trains[1].ID, LogNo: "运行记录-2026-0618-B", FeedFlowM3H: 510, PermeateFlowM3H: 198, FeedTdsMgL: 35100, PermeateTdsMgL: 618, PowerKW: 742, DeltaPBar: 3.24, RecoveryPct: 38.82, SaltRejPct: 98.24, SpecEnergyKwhM3: 3.75, NeedCIP: true, LoggedAt: now.Add(-time.Hour)}}
		if err := tx.Create(&logs).Error; err != nil {
			return err
		}
		orders := []CipOrder{{PlantID: trains[1].PlantID, TrainID: trains[1].ID, RoLogID: logs[1].ID, OrderNo: "清洗工单-0618-B", ChemicalPlan: "先碱洗去除有机污染，再按膜厂要求低浓度酸洗", Operator: "周海宁", Status: "待清洗"}, {PlantID: trains[0].PlantID, TrainID: trains[0].ID, RoLogID: logs[0].ID, OrderNo: "清洗工单-0612-A", ChemicalPlan: "低浓度柠檬酸循环清洗，充分冲洗后复测", Operator: "陈志远", Verifier: "林晓梅", PostDeltaPBar: 1.62, Status: "已验收"}}
		verified := now.Add(-24 * time.Hour)
		orders[1].VerifiedAt = &verified
		if err := tx.Create(&orders).Error; err != nil {
			return err
		}
		brines := []BrineDischarge{{PlantID: trains[0].PlantID, TrainID: trains[0].ID, DischargeNo: "排放监测-0618-01", BrineFlowM3H: 302, ResidualClMgL: 0.018, TempRiseC: 2.7, SalinityG_L: 61.8, Operator: "陈志远", DischargedAt: now.Add(-30 * time.Minute)}, {PlantID: trains[0].PlantID, TrainID: trains[0].ID, DischargeNo: "排放监测-0617-03", BrineFlowM3H: 296, ResidualClMgL: 0.021, TempRiseC: 3.1, SalinityG_L: 62.2, Operator: "周海宁", DischargedAt: now.Add(-24 * time.Hour)}}
		return tx.Create(&brines).Error
	})
}
