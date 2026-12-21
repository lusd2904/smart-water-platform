package limsqc

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&Instrument{}, &CalibrationCurve{}, &AnalysisBatch{}, &MaterialLedger{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := plants[0].ID
	d1 := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2027, 2, 20, 0, 0, 0, 0, time.UTC)
	d3 := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if err := seedIfEmpty(db, &Instrument{}, []Instrument{{PlantID: p, Code: "UV-2601", Name: "紫外可见分光光度计", VerificationCycleDay: 365, NextDueAt: &d1, Status: "在用"}, {PlantID: p, Code: "ICP-2602", Name: "电感耦合等离子体质谱仪", VerificationCycleDay: 365, NextDueAt: &d2, Status: "在用"}, {PlantID: p, Code: "COD-2603", Name: "消解测定仪", VerificationCycleDay: 180, NextDueAt: &d3, Status: "停用"}}); err != nil {
		return err
	}
	if err := seedIfEmpty(db, &CalibrationCurve{}, []CalibrationCurve{{PlantID: p, Name: "氨氮日常曲线", MethodCode: "HJ535", PointsJSON: "[{\"x\":0,\"y\":0.001},{\"x\":1,\"y\":0.101},{\"x\":2,\"y\":0.201}]", Slope: .1, Intercept: .001, R2: 1, Active: true, Status: "有效"}, {PlantID: p, Name: "总磷复核曲线", MethodCode: "GB11893", PointsJSON: "[{\"x\":0,\"y\":0.002},{\"x\":1,\"y\":0.098},{\"x\":2,\"y\":0.197}]", Slope: .0975, Intercept: .0015, R2: .9992, Status: "待激活"}, {PlantID: p, Name: "高盐样品曲线", MethodCode: "HJ700", PointsJSON: "[{\"x\":0,\"y\":0.01},{\"x\":1,\"y\":0.11},{\"x\":2,\"y\":0.18}]", Slope: .085, Intercept: .015, R2: .986, Status: "拟合不合格"}}); err != nil {
		return err
	}
	if err := seedIfEmpty(db, &AnalysisBatch{}, []AnalysisBatch{{PlantID: p, BatchNo: "LQ-2026-1201", MethodCode: "HJ535", InstrumentID: 1, CurveID: 1, Status: "已签发", BlankValue: .002, DetectionLimit: .01, ParallelA: 1.01, ParallelB: 1.03, RPDPercent: 1.96, BaseValue: 2.1, SpikedValue: 3.1, AddedValue: 1, RecoveryPercent: 100, CMAReportNo: "CMA-2026-1201"}, {PlantID: p, BatchNo: "LQ-2026-1202", MethodCode: "GB11893", InstrumentID: 2, CurveID: 2, Status: "待签发", BlankValue: .004, DetectionLimit: .01, ParallelA: .82, ParallelB: .91, RPDPercent: 10.99, BaseValue: .4, SpikedValue: 1.15, AddedValue: .8, RecoveryPercent: 93.75}, {PlantID: p, BatchNo: "LQ-2026-1203", MethodCode: "HJ700", InstrumentID: 3, CurveID: 3, Status: "质控失控", BlankValue: .02, DetectionLimit: .01, ParallelA: 1.2, ParallelB: 1.4, RPDPercent: 15.38, BaseValue: 1, SpikedValue: 1.5, AddedValue: .5, RecoveryPercent: 100}}); err != nil {
		return err
	}
	return seedIfEmpty(db, &MaterialLedger{}, []MaterialLedger{{PlantID: p, MaterialType: "标准物质", BatchNo: "STD-2026-11", Name: "氨氮标准溶液", Concentration: 100, Unit: "mg/L", ExpiresAt: &d1, RemainingQty: 480, Status: "有效"}, {PlantID: p, MaterialType: "危化试剂", BatchNo: "CHEM-2026-08", Name: "过硫酸钾", Unit: "g", ExpiresAt: &d2, RemainingQty: 1250, Status: "有效"}, {PlantID: p, MaterialType: "标准物质", BatchNo: "STD-2026-05", Name: "总磷标准溶液", Concentration: 50, Unit: "mg/L", ExpiresAt: &d3, RemainingQty: 80, Status: "临期"}})
}
func seedIfEmpty[T any](db *gorm.DB, m any, rows []T) error {
	var n int64
	if err := db.Model(m).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return db.Create(&rows).Error
	}
	return nil
}
