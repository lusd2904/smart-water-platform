package drainmpc

import (
	"errors"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema initializes the isolated drainage and WWTP MPC domain tables.
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	return db.AutoMigrate(&GasInterlock{}, &CSOSchedule{}, &MPCRun{}, &InfluentShock{}, &CHPBalance{})
}

// PolishDemoData seeds each empty domain table independently, using only existing plants.
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	models := []any{&GasInterlock{}, &CSOSchedule{}, &MPCRun{}, &InfluentShock{}, &CHPBalance{}}
	for _, row := range models {
		if !db.Migrator().HasTable(row) {
			return nil
		}
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plantIDs []uint
	if err := db.Model(&model.Plant{}).Select("id").Order("id").Limit(4).Pluck("id", &plantIDs).Error; err != nil {
		return err
	}
	if len(plantIDs) == 0 {
		return nil
	}
	plantAt := func(i int) uint { return plantIDs[i%len(plantIDs)] }
	return db.Transaction(func(tx *gorm.DB) error {
		if err := seedIfEmpty(tx, &GasInterlock{}, []any{
			&GasInterlock{PlantID: plantAt(0), PointName: "北区检查井 G-07", H2S: 2, CH4: .2, CO: 3, O2: 20.8, MeasurementValid: true, Retested: true, VentConfirmed: true, EvacuationCounted: true, Status: "normal"},
			&GasInterlock{PlantID: plantAt(1), PointName: "南湖调蓄前池 J-12", H2S: 6, CH4: 1.2, CO: 30, O2: 19.8, MeasurementValid: true, Status: "warning"},
			&GasInterlock{PlantID: plantAt(2), PointName: "高新截流井 K-03", H2S: 14, CH4: 1.1, CO: 35, O2: 20.2, MeasurementValid: true, Status: "emergency"},
			&GasInterlock{PlantID: plantAt(3), PointName: "泵站集水井 B-02", H2S: 1, CH4: .1, CO: 2, O2: 20.9, MeasurementValid: true, Retested: true, VentConfirmed: true, EvacuationCounted: true, Status: "released"},
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &CSOSchedule{}, []any{
			&CSOSchedule{PlantID: plantAt(0), RainForecastMM: 28, StorageCapacityM3: 4000, StorageAvailableM3: 2500, RiverLevelM: 1.2, InfluentWeight: .7, SensorsComplete: true, DiversionM3: 686, OverflowReductionPct: 100, InputsValid: true, Status: "proposed"},
			&CSOSchedule{PlantID: plantAt(1), RainForecastMM: 45, StorageCapacityM3: 6000, StorageAvailableM3: 4100, RiverLevelM: 1.4, InfluentWeight: .8, SensorsComplete: true, Approved: true, DiversionM3: 1260, OverflowReductionPct: 100, InputsValid: true, Status: "ready"},
			&CSOSchedule{PlantID: plantAt(2), RainForecastMM: 60, StorageCapacityM3: 3500, StorageAvailableM3: 0, RiverLevelM: 2.4, InfluentWeight: 1.2, SensorsComplete: false, InputsValid: true, Status: "blocked"},
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &MPCRun{}, []any{
			&MPCRun{PlantID: plantAt(0), COD: 280, NH3N: 22, TN: 35, TP: 3, DO: 2.1, MLSS: 3200, BaselineAir: 1000, TargetAir: 930, ChemicalKg: 10.5, ReturnRatio: .555, EnergySavingPct: 7, InputValid: true, WithinBounds: true, Status: "simulated"},
			&MPCRun{PlantID: plantAt(1), COD: 250, NH3N: 20, TN: 31, TP: 2.6, DO: 2.2, MLSS: 3500, BaselineAir: 1050, TargetAir: 990, ChemicalKg: 9.1, ReturnRatio: .543, EnergySavingPct: 5.7, InputValid: true, WithinBounds: true, Approved: true, Status: "approved"},
			&MPCRun{PlantID: plantAt(2), COD: 680, NH3N: 48, TN: 65, TP: 8, DO: 1.1, MLSS: 2400, BaselineAir: 950, TargetAir: 950, InputValid: true, Status: "rejected"},
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &InfluentShock{}, []any{
			&InfluentShock{PlantID: plantAt(0), FlowM3D: 11000, COD: 460, ToxicityFactor: .6, SensorValid: true, InputValid: true, BufferAvailableM3: 1800, DiversionHours: 3.93, Status: "manual_review"},
			&InfluentShock{PlantID: plantAt(1), FlowM3D: 14000, COD: 800, ToxicityFactor: 1.8, SensorValid: true, InputValid: true, BufferAvailableM3: 2400, DiversionHours: 4.11, Status: "emergency_dual_approval"},
			&InfluentShock{PlantID: plantAt(2), FlowM3D: 9500, COD: 610, ToxicityFactor: 1.3, SensorValid: false, InputValid: false, BufferAvailableM3: 1200, DiversionHours: 3.03, ApproverOne: "值班长甲", ApproverTwo: "工艺主管乙", Status: "manual_dual_approved"},
		}); err != nil {
			return err
		}
		return seedIfEmpty(tx, &CHPBalance{}, []any{
			drainMPCSeedCHP(CHPBalance{PlantID: plantAt(0), WetSludgeT: 12, MoisturePct: 78, HeatingValueMJkg: 9, BiogasM3: 1800, BiogasUsedM3: 1200, PowerKWh: 2100, HeatMJ: 12000, DryingHeatMJ: 6000, MetersComplete: true}),
			drainMPCSeedCHP(CHPBalance{PlantID: plantAt(1), WetSludgeT: 10, MoisturePct: 75, HeatingValueMJkg: 8.5, BiogasM3: 2000, BiogasUsedM3: 1300, PowerKWh: 3000, HeatMJ: 10000, DryingHeatMJ: 7000, MetersComplete: true, Confirmed: true}),
			drainMPCSeedCHP(CHPBalance{PlantID: plantAt(2), WetSludgeT: 9, MoisturePct: 77, HeatingValueMJkg: 8.2, BiogasM3: 1200, BiogasUsedM3: 1000, PowerKWh: 100, HeatMJ: 500, DryingHeatMJ: 1000, MetersComplete: true}),
		})
	})
}

func drainMPCSeedCHP(row CHPBalance) *CHPBalance {
	balanced := BalanceCHP(row)
	return &balanced
}

func seedIfEmpty(db *gorm.DB, model any, rows []any) error {
	var count int64
	if err := db.Model(model).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			return err
		}
	}
	return nil
}
