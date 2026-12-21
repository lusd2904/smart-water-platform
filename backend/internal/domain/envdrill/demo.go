package envdrill

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var ids []uint
	if e := db.Table("plants").Order("id").Limit(2).Pluck("id", &ids).Error; e != nil {
		return e
	}
	if len(ids) == 0 {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for _, pid := range ids {
			var p EnvContingencyPlan
			if tx.Where("plant_id = ? AND plan_code = ?", pid, "HJ-YJ-001").First(&p).Error == gorm.ErrRecordNotFound {
				due := now.AddDate(1, 0, 0)
				eff := now.AddDate(-1, 0, 0)
				p = EnvContingencyPlan{PlantID: pid, PlanCode: "HJ-YJ-001", PlanName: "突发原水污染应急预案", ScenarioType: "原水污染", FilingNo: "备案-环应-2026-001", EffectiveAt: &eff, ReviewDueAt: &due, Status: "有效备案"}
				if e := tx.Create(&p).Error; e != nil {
					return e
				}
			}
			var d DrillExercise
			if tx.Where("plant_id = ? AND drill_no = ?", pid, "HJ-YL-001").First(&d).Error == gorm.ErrRecordNotFound {
				d = DrillExercise{PlantID: pid, PlanID: p.ID, DrillNo: "HJ-YL-001", Topic: "原水污染跨厂联动处置演练", Participants: "运行班组、化验室、安环部", Commander: "陈海", Organizer: "王宁", OrganizerUserID: 700001, Evaluator: "赵敏", EvaluatorUserID: 700002, Score: 92, Status: "已归档", ArchivedAt: &now}
				if e := tx.Create(&d).Error; e != nil {
					return e
				}
			}
			var defect DrillDefect
			if tx.Where("plant_id = ? AND drill_id = ? AND defect_desc = ?", pid, d.ID, "应急围油栏领用登记不完整").First(&defect).Error == gorm.ErrRecordNotFound {
				closed := now.Add(-time.Hour)
				defect = DrillDefect{PlantID: pid, DrillID: d.ID, DefectDesc: "应急围油栏领用登记不完整", Severity: "一般", OwnerName: "孙强", OwnerUserID: 700003, RectifyAction: "补齐领用台账并开展班组复核", Verifier: "周洁", VerifierUserID: 700004, Status: "已销号", ClosedAt: &closed}
				if e := tx.Create(&defect).Error; e != nil {
					return e
				}
			}
			var rev PlanRevision
			if tx.Where("plant_id = ? AND plan_id = ? AND version_no = ?", pid, p.ID, "V2.0").First(&rev).Error == gorm.ErrRecordNotFound {
				approved := now.Add(-24 * time.Hour)
				rev = PlanRevision{PlantID: pid, PlanID: p.ID, VersionNo: "V2.0", Summary: "补充跨厂水质联动和应急物资调拨流程", Drafter: "刘芳", DrafterUserID: 700005, Approver: "郑凯", ApproverUserID: 700006, Status: "已生效", ApprovedAt: &approved}
				if e := tx.Create(&rev).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
