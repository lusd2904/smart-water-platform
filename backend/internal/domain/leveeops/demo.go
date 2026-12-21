package leveeops

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入演示数据；不在 AddRoutes 中调用，由上层按需手动触发。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if e := tx.Order("id").Limit(2).Find(&plants).Error; e != nil {
			return e
		}
		now := time.Now()
		for i, p := range plants {
			sfx := fmt.Sprintf("%02d", i+1)
			secOK := LeveeSection{PlantID: p.ID, SectionCode: "LV-SEC-" + sfx + "-A", RiverName: "淮河干流", StakeRange: "K12+300~K13+100", RiskLevel: "一般", CrestElevM: 28.5, WarnLevelM: 26.0, Status: "正常"}
			secRed := LeveeSection{PlantID: p.ID, SectionCode: "LV-SEC-" + sfx + "-B", RiverName: "沙颍河右岸", StakeRange: "K03+500~K04+200", RiskLevel: "极高", CrestElevM: 31.2, WarnLevelM: 29.0, Status: "红色预警"}
			var curOK, curRed LeveeSection
			if e := tx.Unscoped().Where("section_code = ?", secOK.SectionCode).Attrs(secOK).FirstOrCreate(&curOK).Error; e != nil {
				return e
			}
			if e := tx.Unscoped().Where("section_code = ?", secRed.SectionCode).Attrs(secRed).FirstOrCreate(&curRed).Error; e != nil {
				return e
			}
			pOK := LeveePatrol{PlantID: p.ID, SectionID: curOK.ID, PatrolNo: "LV-PT-" + sfx + "-01", WaterLevelM: 24.6, DefectType: "无异常", Note: "堤身完整，坡面无裂缝", Patroller: "巡堤员赵强", PatrollerUserID: uint(770 + i*2), PatrolledAt: timePtr(now.Add(-3 * time.Hour))}
			pRed := LeveePatrol{PlantID: p.ID, SectionID: curRed.ID, PatrolNo: "LV-PT-" + sfx + "-02", WaterLevelM: 29.4, DefectType: "渗漏", Note: "背水坡脚发现散浸，水位超警戒", Patroller: "巡堤员赵强", PatrollerUserID: uint(770 + i*2), PatrolledAt: timePtr(now.Add(-2 * time.Hour)), AlertTriggered: true}
			var curPOK, curPRed LeveePatrol
			if e := tx.Unscoped().Where("patrol_no = ?", pOK.PatrolNo).Attrs(pOK).FirstOrCreate(&curPOK).Error; e != nil {
				return e
			}
			if e := tx.Unscoped().Where("patrol_no = ?", pRed.PatrolNo).Attrs(pRed).FirstOrCreate(&curPRed).Error; e != nil {
				return e
			}
			hz := LeveeHazard{PlantID: p.ID, SectionID: curRed.ID, PatrolID: curPRed.ID, HazardNo: "HZ-" + pRed.PatrolNo, DefectType: "渗漏", Severity: "橙警", MeasureDesc: "背水坡导渗反滤，加密巡查频次", Creator: "巡堤员赵强", CreatorUserID: uint(770 + i*2), Status: "处置中"}
			var curHz LeveeHazard
			if e := tx.Unscoped().Where("hazard_no = ?", hz.HazardNo).Attrs(hz).FirstOrCreate(&curHz).Error; e != nil {
				return e
			}
			mats := []FloodMaterial{
				{PlantID: p.ID, ItemCode: "LV-MAT-" + sfx + "-SB", ItemName: "编织土袋", Unit: "条", StockQty: 8000, MinReserveQty: 5000, UpdatedBy: "仓库员孙敏", Status: "充足"},
				{PlantID: p.ID, ItemCode: "LV-MAT-" + sfx + "-SD", ItemName: "防汛沙石料", Unit: "立方米", StockQty: 120, MinReserveQty: 300, UpdatedBy: "仓库员孙敏", Status: "告急"},
			}
			for _, m := range mats {
				var cur FloodMaterial
				if e := tx.Unscoped().Where("item_code = ?", m.ItemCode).Attrs(m).FirstOrCreate(&cur).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}

func timePtr(t time.Time) *time.Time { return &t }
