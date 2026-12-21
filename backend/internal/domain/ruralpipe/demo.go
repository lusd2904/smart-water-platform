package ruralpipe

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil {
		return err
	}
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			code := []string{"RP-QH-001", "RP-NX-002"}[i]
			var seg RuralPipeSegment
			if err := tx.Unscoped().Where("plant_id = ? AND segment_code = ?", p.ID, code).Attrs(RuralPipeSegment{PlantID: p.ID, SegmentCode: code, TownName: []string{"清源镇", "南溪镇"}[i], VillageName: []string{"青禾村", "南溪村"}[i], Material: "PE100", BuryDepthM: 0.72, FreezeRisk: []string{"高", "中"}[i], Status: "防冻预警"}).FirstOrCreate(&seg).Error; err != nil {
				return err
			}
			var check FreezeCheck
			if err := tx.Unscoped().Where("plant_id = ? AND check_no = ?", p.ID, "FC-2026-"+code).Attrs(FreezeCheck{PlantID: p.ID, SegmentID: seg.ID, CheckNo: "FC-2026-" + code, MeasuredDepthM: 0.45, InsulationIntact: false, Passed: false, Inspector: "巡检员陈岚", InspectorUserID: uint(700 + i), Status: "待复核", CheckedAt: &now}).FirstOrCreate(&check).Error; err != nil {
				return err
			}
			var repair BurstRepair
			if err := tx.Unscoped().Where("plant_id = ? AND repair_no = ?", p.ID, "BR-2026-"+code).Attrs(BurstRepair{PlantID: p.ID, SegmentID: seg.ID, RepairNo: "BR-2026-" + code, FaultDesc: "寒潮冻裂接口，已开挖更换管件", Operator: "抢修员周宁", OperatorUserID: uint(710 + i), Status: "抢修中", StartedAt: &now}).FirstOrCreate(&repair).Error; err != nil {
				return err
			}
			var plan DroughtPlan
			if err := tx.Unscoped().Where("plant_id = ? AND plan_no = ?", p.ID, "DP-2026-"+code).Attrs(DroughtPlan{PlantID: p.ID, PlanNo: "DP-2026-" + code, VillageName: seg.VillageName, SupplySource: "邻近水厂联络管", PlannedM3: 120, Applicant: "村级供水员李梅", ApplicantUserID: uint(720 + i), Status: "待审批"}).FirstOrCreate(&plan).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
