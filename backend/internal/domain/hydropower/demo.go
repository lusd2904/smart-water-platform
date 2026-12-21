package hydropower

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入生态电站下泄红线锁机与上网电费核销中文演示数据。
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

	now := time.Now().UTC().Truncate(time.Second)
	tCheckNormal := now.Add(-36 * time.Hour)
	tLock := now.Add(-24 * time.Hour)
	tReCheck := now.Add(-4 * time.Hour)
	tVerified := now.Add(-72 * time.Hour)
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	currMonth := now.Format("2006-01")

	tx := db
	for i, p := range plants {
		tag := fmt.Sprintf("P%d", i+1)

		uNormal := HydroUnit{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND unit_code = ?", p.ID, "HP-UNIT-"+tag+"-01").
			Attrs(HydroUnit{
				PlantID:       p.ID,
				UnitCode:      "HP-UNIT-" + tag + "-01",
				UnitName:      []string{"青龙水库1号生态机组", "碧溪水库1号生态机组"}[i],
				RatedKw:       1250,
				MinEcoFlowM3s: 1.8,
				Status:        StatusUnitNormal,
			}).
			FirstOrCreate(&uNormal).Error; err != nil {
			return err
		}

		uLocked := HydroUnit{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND unit_code = ?", p.ID, "HP-UNIT-"+tag+"-02").
			Attrs(HydroUnit{
				PlantID:       p.ID,
				UnitCode:      "HP-UNIT-" + tag + "-02",
				UnitName:      []string{"青龙水库2号坝后小水电机组", "碧溪水库2号坝后小水电机组"}[i],
				RatedKw:       800,
				MinEcoFlowM3s: 1.5,
				LastLockAt:    &tLock,
				Status:        StatusUnitLocked,
			}).
			FirstOrCreate(&uLocked).Error; err != nil {
			return err
		}

		uMaint := HydroUnit{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND unit_code = ?", p.ID, "HP-UNIT-"+tag+"-03").
			Attrs(HydroUnit{
				PlantID:       p.ID,
				UnitCode:      "HP-UNIT-" + tag + "-03",
				UnitName:      []string{"青龙水库3号引水备用机组", "碧溪水库3号引水备用机组"}[i],
				RatedKw:       600,
				MinEcoFlowM3s: 1.2,
				Status:        StatusUnitMaint,
			}).
			FirstOrCreate(&uMaint).Error; err != nil {
			return err
		}

		chkNormal := EcoFlowCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "HP-CHK-"+tag+"-01").
			Attrs(EcoFlowCheck{
				PlantID:       p.ID,
				UnitID:        uNormal.ID,
				CheckNo:       "HP-CHK-" + tag + "-01",
				ActualFlowM3s: 2.35,
				Passed:        true,
				CheckedAt:     &tCheckNormal,
				Checker:       "水文巡测员",
				CheckerUserID: 9791,
			}).
			FirstOrCreate(&chkNormal).Error; err != nil {
			return err
		}

		chkLock := EcoFlowCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "HP-CHK-"+tag+"-02").
			Attrs(EcoFlowCheck{
				PlantID:       p.ID,
				UnitID:        uLocked.ID,
				CheckNo:       "HP-CHK-" + tag + "-02",
				ActualFlowM3s: 1.12,
				Passed:        false,
				CheckedAt:     &tLock,
				Checker:       "生态流量值班员",
				CheckerUserID: 9792,
			}).
			FirstOrCreate(&chkLock).Error; err != nil {
			return err
		}

		if uLocked.LastLockID == 0 {
			if err := tx.Model(&HydroUnit{}).
				Where("id = ? AND last_lock_id = 0", uLocked.ID).
				Updates(map[string]any{
					"last_lock_id": chkLock.ID,
					"last_lock_at": tLock,
				}).Error; err != nil {
				return err
			}
		}

		chkReCheck := EcoFlowCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "HP-CHK-"+tag+"-03").
			Attrs(EcoFlowCheck{
				PlantID:       p.ID,
				UnitID:        uLocked.ID,
				CheckNo:       "HP-CHK-" + tag + "-03",
				ActualFlowM3s: 1.96,
				Passed:        true,
				CheckedAt:     &tReCheck,
				Checker:       "水资源复核专员",
				CheckerUserID: 9793,
			}).
			FirstOrCreate(&chkReCheck).Error; err != nil {
			return err
		}

		billVerified := PowerGenBill{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND bill_no = ?", p.ID, "HP-GEN-"+tag+"-01").
			Attrs(PowerGenBill{
				PlantID:        p.ID,
				UnitID:         uNormal.ID,
				PeriodMonth:    prevMonth,
				BillNo:         "HP-GEN-" + tag + "-01",
				GenKwh:         386400,
				TariffYuan:     0.32,
				SettleYuan:     123648,
				Operator:       "发电运行班长",
				OperatorUserID: 9795,
				Reviewer:       "财务电费复核员",
				ReviewerUserID: 9796,
				Status:         StatusBillVerified,
				VerifiedAt:     &tVerified,
			}).
			FirstOrCreate(&billVerified).Error; err != nil {
			return err
		}

		billPending := PowerGenBill{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND bill_no = ?", p.ID, "HP-GEN-"+tag+"-02").
			Attrs(PowerGenBill{
				PlantID:        p.ID,
				UnitID:         uNormal.ID,
				PeriodMonth:    currMonth,
				BillNo:         "HP-GEN-" + tag + "-02",
				GenKwh:         412500,
				TariffYuan:     0.32,
				SettleYuan:     132000,
				Operator:       "发电运行班长",
				OperatorUserID: 9795,
				Status:         StatusBillPending,
			}).
			FirstOrCreate(&billPending).Error; err != nil {
			return err
		}

		resumeReq := UnitResumeReq{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND resume_no = ?", p.ID, "HP-RES-"+tag+"-01").
			Attrs(UnitResumeReq{
				PlantID:         p.ID,
				UnitID:          uLocked.ID,
				ResumeNo:        "HP-RES-" + tag + "-01",
				RectifyNote:     "已完成生态泄流闸门开度校准与流量计比对，实测下泄流量恢复至1.96 m³/s，满足生态基流红线要求",
				Applicant:       "电站运维班长",
				ApplicantUserID: 9794,
				Status:          StatusResumePending,
			}).
			FirstOrCreate(&resumeReq).Error; err != nil {
			return err
		}
	}
	return nil
}
