package publicnotice

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&QualityReport{}, &OutageNotice{}, &RestoreLog{}, &PublicFeedback{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(1).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := plants[0].ID
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	start := now.Add(48 * time.Hour)
	end := start.Add(4 * time.Hour)
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&QualityReport{}).Where("plant_id = ?", p).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			q := QualityReport{PlantID: p, ReportNo: "WP-Q-202612", PeriodMonth: "2026-11", WaterType: "出厂水", TotalCount: 30, PassedCount: 30, PassRatePct: 100, Preparer: "水质编制", Status: "草稿"}
			if err := tx.Create(&q).Error; err != nil {
				return err
			}
		}
		var notices int64
		if err := tx.Model(&OutageNotice{}).Where("plant_id = ?", p).Count(&notices).Error; err != nil {
			return err
		}
		if notices == 0 {
			o := OutageNotice{PlantID: p, NoticeNo: "WP-O-202612", NoticeType: "计划性停水", AffectedArea: "东区供水片区", NotifyAt: now, StartAt: start, EndAt: end, Publisher: "供水调度", Status: "公示中"}
			if err := tx.Create(&o).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
