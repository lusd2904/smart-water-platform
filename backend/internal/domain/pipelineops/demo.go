package pipelineops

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
	var ids []uint
	if e := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; e != nil {
		return e
	}
	if len(ids) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	pick := func(i int) uint { return ids[i%len(ids)] }
	now := time.Now()
	permit := ExcavationPermit{PlantID: pick(0), PermitNo: "管网开挖-2026-01", ProjectName: "滨河路供排水管网改造", RoadSection: "滨河路东段", PipeBriefed: "已交底既有供水干管、燃气管线及通信光缆位置", Builder: "市政施工一队", Supervisor: "现场监理甲", StartDate: now.AddDate(0, 0, -2), EndDate: now.AddDate(0, 0, 14), Status: "已批准"}
	if e := seedOne(db, &permit, "permit_no", permit.PermitNo); e != nil {
		return e
	}
	var saved ExcavationPermit
	if e := db.Where("permit_no = ?", permit.PermitNo).First(&saved).Error; e != nil {
		return e
	}
	pressure := PressureTest{PlantID: saved.PlantID, ExcavationID: saved.ID, TestNo: "打压试验-2026-01", PipeSection: "滨河路东段 DN300", DesignPressureMPa: 0.6, TestPressureMPa: 0.9, Drop10MinMPa: 0.02, Passed: true, Tester: "试验员周工", TestedAt: now}
	if e := seedOne(db, &pressure, "test_no", pressure.TestNo); e != nil {
		return e
	}
	water := WatertightTest{PlantID: saved.PlantID, ExcavationID: saved.ID, TestNo: "闭水试验-2026-01", PipeSection: "滨河路东段 DN800", AllowedLeakM3: 0.2, MeasuredLeakM3: 0.12, Passed: true, Tester: "试验员吴工", TestedAt: now}
	if e := seedOne(db, &water, "test_no", water.TestNo); e != nil {
		return e
	}
	var p PressureTest
	if e := db.Where("test_no = ?", pressure.TestNo).First(&p).Error; e != nil {
		return e
	}
	var w WatertightTest
	if e := db.Where("test_no = ?", water.TestNo).First(&w).Error; e != nil {
		return e
	}
	rows := []GisIntake{{PlantID: p.PlantID, TestType: "打压", TestID: p.ID, SegmentCode: "GIS-BH-DN300", Builder: "市政施工一队", Supervisor: "现场监理甲", Status: "待入库"}, {PlantID: w.PlantID, TestType: "闭水", TestID: w.ID, SegmentCode: "GIS-BH-DN800", Builder: "市政施工一队", Supervisor: "现场监理乙", Status: "待入库"}}
	for i := range rows {
		if e := seedOne(db, &rows[i], "segment_code", rows[i].SegmentCode); e != nil {
			return e
		}
	}
	return nil
}
func seedOne(db *gorm.DB, row any, column, key string) error {
	var n int64
	if e := db.Model(row).Where(column+" = ?", key).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	return db.Create(row).Error
}
