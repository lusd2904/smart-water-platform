package hydromodel

import (
	"errors"
	"gorm.io/gorm"
)

// PolishDemoData only fills an entirely empty domain database; repeated calls are idempotent.
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var count int64
	for _, model := range []any{&ThreeLineRun{}, &XAJScenario{}, &WaterQuota{}, &WaterTaxAssessment{}, &WaterTrade{}, &TermiteHazard{}, &RuralServiceArea{}, &RuralOutageCase{}, &ReuseBatch{}} {
		if err := db.Model(model).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ThreeLineRun{PlantID: 1, Name: "演示防线融合预报", RadarCoverage: .96, RainGaugeOnline: .94, HydroQC: .98, Threshold: .8, RainMM: 42, RunoffMM: 12.6, Status: "ready"}).Error; err != nil {
			return err
		}
		if err := tx.Create(&XAJScenario{PlantID: 1, Name: "演示新安江场景", AreaKM2: 12, InitialRainMM: 85, EvapMM: 3, StorageMM: 18, RunoffCoefficient: .65, PeakM3S: 28.89, VolumeM3: 499200, InundationKM2: .5, Population: 120}).Error; err != nil {
			return err
		}
		if err := tx.Create(&WaterQuota{PlantID: 1, Name: "演示水资源户", QuotaM3: 10000, BalanceM3: 10000}).Error; err != nil {
			return err
		}
		return tx.Create(&RuralServiceArea{PlantID: 1, County: "示范县", Name: "县域统管服务区", Assets: "泵站、管网、消毒设备"}).Error
	})
}
