package piperehab

import (
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&RehabProject{}, &GasCheck{}, &EntryPermit{}, &RehabAcceptance{})
}

// PolishDemoData seeds a small, repeatable domain sample when real plants exist.
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 3").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&RehabProject{}).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		now := time.Now()
		projects := []RehabProject{{PlantID: ids[0], ProjectNo: "PR-2026-001", PipeSegmentCode: "DN800-A12", DefectLevel: 3, Method: "CIPP紫外光固化", LengthM: 120, Status: "施工中"}, {PlantID: ids[len(ids)-1], ProjectNo: "PR-2026-002", PipeSegmentCode: "DN500-B07", DefectLevel: 2, Method: "局部树脂固化", LengthM: 18, Status: "待开工"}}
		if err := tx.Create(&projects).Error; err != nil {
			return err
		}
		gas := []GasCheck{{PlantID: projects[0].PlantID, ProjectID: projects[0].ID, CheckNo: "GC-2026-001", O2Pct: 20.8, H2SPpm: 0, CH4LelPct: 0.1, COPpm: 2, Tester: "安全员甲", Passed: true, CheckedAt: now.Add(-time.Hour)}, {PlantID: projects[1].PlantID, ProjectID: projects[1].ID, CheckNo: "GC-2026-002", O2Pct: 20.9, H2SPpm: 1, CH4LelPct: 0.1, COPpm: 3, Tester: "安全员乙", Passed: true, CheckedAt: now}}
		if err := tx.Create(&gas).Error; err != nil {
			return err
		}
		if err := tx.Create(&EntryPermit{PlantID: projects[1].PlantID, ProjectID: projects[1].ID, PermitNo: "EP-2026-001", Applicant: "施工员乙", Status: "待签发"}).Error; err != nil {
			return err
		}
		return tx.Create(&RehabAcceptance{PlantID: projects[0].PlantID, ProjectID: projects[0].ID, AcceptNo: "AC-2026-001", WaterTightPassed: true, CctvPassed: true, Operator: "施工员甲", Status: "待复核"}).Error
	})
}
