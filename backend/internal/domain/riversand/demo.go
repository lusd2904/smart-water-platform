package riversand

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func nowUTC() time.Time { return time.Now().UTC() }
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var p model.Plant
	if e := db.Order("id").First(&p).Error; e != nil {
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		return e
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	to := now.AddDate(1, 0, 0)
	return db.Transaction(func(tx *gorm.DB) error {
		var permit SandPermit
		if e := tx.Unscoped().Where("permit_no = ?", "河砂许可-2026-0038").Attrs(SandPermit{PlantID: p.ID, Station: "东湾采砂管理站", PermitNo: "河砂许可-2026-0038", RiverSection: "东湾河段", VesselNo: "采砂船苏河038", ApprovedM3: 3200, ValidFrom: &from, ValidTo: &to, ClosedStart: "06-01", ClosedEnd: "08-31", Status: "生效中"}).FirstOrCreate(&permit).Error; e != nil {
			return e
		}
		var project ShorelineProject
		if e := tx.Unscoped().Where("project_no = ?", "岸线工程-2026-021").Attrs(ShorelineProject{PlantID: p.ID, ProjectNo: "岸线工程-2026-021", ProjectName: "东湾防洪堤加固工程", RiverSection: "东湾河段", ShorelineMeters: 680, FloodEvalDocNo: "洪评审〔2026〕118号", Status: "待审查"}).FirstOrCreate(&project).Error; e != nil {
			return e
		}
		var seizure PatrolSeizure
		if e := tx.Unscoped().Where("case_no = ?", "执法查扣-2026-014").Attrs(PatrolSeizure{PlantID: p.ID, CaseNo: "执法查扣-2026-014", Vessel: "无证采砂船皖采014", Party: "河道采砂作业人", RiverLocation: "东湾河下游", SeizedM3: 86, FineAmount: 24000, Officer: "河道执法员", Status: "已查扣"}).FirstOrCreate(&seizure).Error; e != nil {
			return e
		}
		return nil
	})
}
