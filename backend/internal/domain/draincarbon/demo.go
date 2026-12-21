package draincarbon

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
	return db.AutoMigrate(&LIDRecord{}, &TraceCase{}, &MRVRecord{}, &CredentialLock{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if e := db.Model(&model.Plant{}).Select("id").Order("id").Limit(4).Find(&ids).Error; e != nil {
		return e
	}
	if len(ids) == 0 {
		return nil
	}
	p := ids[0]
	if e := seedIfEmpty(db, &LIDRecord{}, []LIDRecord{{PlantID: p, Name: "东苑雨水花园", Kind: "雨水花园", Area: "东苑片区", Year: 2026, AreaM2: 860, ControlledRate: 82.5, TargetRate: 80, Status: "正常", MaintenanceNote: "汛前清掏完成", Maintainer: 101, MaintainedAt: ptrTime(2026, 5, 1)}, {PlantID: p, Name: "厂前透水铺装", Kind: "透水铺装", Area: "厂前片区", Year: 2026, AreaM2: 1240, ControlledRate: 76.8, TargetRate: 80, Status: "待汛前维护", MaintenanceNote: "计划清洗透水孔隙"}, {PlantID: p, Name: "西侧下沉绿地", Kind: "下沉绿地", Area: "西侧片区", Year: 2026, AreaM2: 540, ControlledRate: 88.3, TargetRate: 80, Status: "已维护", MaintenanceNote: "植被修剪完成"}, {PlantID: p, Name: "地下蓄水模块", Kind: "蓄水模块", Area: "北侧片区", Year: 2026, AreaM2: 320, ControlledRate: 91.2, TargetRate: 80, Status: "正常", MaintenanceNote: "液位监测正常"}}); e != nil {
		return e
	}
	if e := seedIfEmpty(db, &TraceCase{}, []TraceCase{{PlantID: p, Household: "宏达表面处理", Metal: .82, Oil: .63, Conductivity: 1.21, Similarity: 91.4, Status: "AI初筛"}, {PlantID: p, Household: "清源机械", Metal: .54, Oil: .88, Conductivity: .76, SampleMetal: .51, SampleOil: .85, SampleConductivity: .74, Similarity: 86.2, LabReport: "CMA-2026-0417", SampledAt: ptrTime(2026, 4, 17), ReviewerA: 101, Status: "实验室复核中"}, {PlantID: p, Household: "东港食品", Metal: .12, Oil: .46, Conductivity: .38, SampleMetal: .11, SampleOil: .44, SampleConductivity: .39, Similarity: 73.6, LabReport: "CMA-2026-0418", SampledAt: ptrTime(2026, 4, 18), ReviewerA: 101, ReviewerB: 102, Status: "已复核"}}); e != nil {
		return e
	}
	rows := []MRVRecord{{PlantID: p, Period: "2026-01", PVKWh: 23500, PVExportKWh: 18000, HeatKWh: 18200, CoolKWh: 7400, GridKWh: 31000, GridFactor: .57, HeatFactor: .22, CoolFactor: .18, Scope1: 42, Certificate: "绿证-DC-2601", CertificateKind: "绿证", Credit: 10.26}, {PlantID: p, Period: "2026-02", PVKWh: 25100, PVExportKWh: 19100, HeatKWh: 17400, CoolKWh: 6900, GridKWh: 29800, GridFactor: .57, HeatFactor: .22, CoolFactor: .18, Scope1: 39, Certificate: "CCER-DC-2602", CertificateKind: "CCER", Credit: 10.89, Locked: true}, {PlantID: p, Period: "2026-03", PVKWh: 26800, PVExportKWh: 20400, HeatKWh: 19000, CoolKWh: 8100, GridKWh: 28700, GridFactor: .57, HeatFactor: .22, CoolFactor: .18, Scope1: 37, Certificate: "绿证-DC-2603", CertificateKind: "绿证", Credit: 11.63}}
	for i := range rows {
		rows[i] = calculate(rows[i])
	}
	if e := seedIfEmpty(db, &MRVRecord{}, rows); e != nil {
		return e
	}
	var lockCount int64
	if e := db.Model(&CredentialLock{}).Count(&lockCount).Error; e != nil {
		return e
	}
	if lockCount == 0 {
		locks := make([]CredentialLock, 0, 3)
		for _, certificate := range []string{"绿证-DC-2601", "CCER-DC-2602", "绿证-DC-2603"} {
			var mrv MRVRecord
			if e := db.Where("plant_id = ? AND certificate = ?", p, certificate).First(&mrv).Error; e != nil {
				if errors.Is(e, gorm.ErrRecordNotFound) {
					continue
				}
				return e
			}
			locks = append(locks, CredentialLock{PlantID: p, Certificate: mrv.Certificate, MRVID: mrv.ID, Kind: mrv.CertificateKind, Credit: mrv.Credit})
		}
		if len(locks) > 0 {
			if e := db.Create(&locks).Error; e != nil {
				return e
			}
		}
	}
	return nil
}
func seedIfEmpty[T any](db *gorm.DB, m any, rows []T) error {
	var n int64
	if e := db.Model(m).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return db.Create(&rows).Error
	}
	return nil
}
func ptrTime(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}
