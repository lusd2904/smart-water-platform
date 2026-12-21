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
	if len(plants) == 0 {
		return nil
	}

	now := time.Now().UTC().Truncate(time.Second)
	tCheckNormal := now.Add(-36 * time.Hour)
	tLock := now.Add(-24 * time.Hour)
	tReCheck := now.Add(-4 * time.Hour)
	tVerified := now.Add(-72 * time.Hour)
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
	currMonth := now.Format("2006-01")

	normalNames := []string{"青龙水库1号生态机组", "碧溪水库1号生态机组"}
	lockedNames := []string{"青龙水库2号坝后小水电机组", "碧溪水库2号坝后小水电机组"}
	maintNames := []string{"青龙水库3号引水备用机组", "碧溪水库3号引水备用机组"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			uNormalCode := "HP-UNIT-" + tag + "-01"
			uNormal := HydroUnit{}
			if err := tx.Unscoped().
				Where("unit_code = ?", uNormalCode).
				Attrs(HydroUnit{
					PlantID:       p.ID,
					UnitCode:      uNormalCode,
					UnitName:      normalNames[i%len(normalNames)],
					RatedKw:       1250,
					MinEcoFlowM3s: 1.8,
					Status:        StatusUnitNormal,
				}).
				FirstOrCreate(&uNormal).Error; err != nil {
				return err
			}

			uLockedCode := "HP-UNIT-" + tag + "-02"
			uLocked := HydroUnit{}
			if err := tx.Unscoped().
				Where("unit_code = ?", uLockedCode).
				Attrs(HydroUnit{
					PlantID:       p.ID,
					UnitCode:      uLockedCode,
					UnitName:      lockedNames[i%len(lockedNames)],
					RatedKw:       800,
					MinEcoFlowM3s: 1.5,
					LastLockAt:    &tLock,
					Status:        StatusUnitLocked,
				}).
				FirstOrCreate(&uLocked).Error; err != nil {
				return err
			}

			uMaintCode := "HP-UNIT-" + tag + "-03"
			uMaint := HydroUnit{}
			if err := tx.Unscoped().
				Where("unit_code = ?", uMaintCode).
				Attrs(HydroUnit{
					PlantID:       p.ID,
					UnitCode:      uMaintCode,
					UnitName:      maintNames[i%len(maintNames)],
					RatedKw:       600,
					MinEcoFlowM3s: 1.2,
					Status:        StatusUnitMaint,
				}).
				FirstOrCreate(&uMaint).Error; err != nil {
				return err
			}

			chkNormalNo := "HP-CHK-" + tag + "-01"
			chkNormal := EcoFlowCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkNormalNo).
				Attrs(EcoFlowCheck{
					PlantID:       p.ID,
					UnitID:        uNormal.ID,
					CheckNo:       chkNormalNo,
					ActualFlowM3s: 2.35,
					Passed:        true,
					CheckedAt:     &tCheckNormal,
					Checker:       "水文巡测员",
					CheckerUserID: 9791,
				}).
				FirstOrCreate(&chkNormal).Error; err != nil {
				return err
			}

			chkLockNo := "HP-CHK-" + tag + "-02"
			chkLock := EcoFlowCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkLockNo).
				Attrs(EcoFlowCheck{
					PlantID:       p.ID,
					UnitID:        uLocked.ID,
					CheckNo:       chkLockNo,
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
				if err := tx.Unscoped().Model(&HydroUnit{}).
					Where("id = ? AND last_lock_id = 0", uLocked.ID).
					Updates(map[string]any{
						"last_lock_id": chkLock.ID,
						"last_lock_at": tLock,
					}).Error; err != nil {
					return err
				}
			}

			chkReCheckNo := "HP-CHK-" + tag + "-03"
			chkReCheck := EcoFlowCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkReCheckNo).
				Attrs(EcoFlowCheck{
					PlantID:       p.ID,
					UnitID:        uLocked.ID,
					CheckNo:       chkReCheckNo,
					ActualFlowM3s: 1.96,
					Passed:        true,
					CheckedAt:     &tReCheck,
					Checker:       "水资源复核专员",
					CheckerUserID: 9793,
				}).
				FirstOrCreate(&chkReCheck).Error; err != nil {
				return err
			}

			billVerifiedNo := "HP-GEN-" + tag + "-01"
			var billVerified PowerGenBill
			if err := tx.Unscoped().
				Where("bill_no = ? OR (plant_id = ? AND unit_id = ? AND period_month = ?)",
					billVerifiedNo, p.ID, uNormal.ID, prevMonth).
				First(&billVerified).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				billVerified = PowerGenBill{
					PlantID:        p.ID,
					UnitID:         uNormal.ID,
					PeriodMonth:    prevMonth,
					BillNo:         billVerifiedNo,
					GenKwh:         386400,
					TariffYuan:     0.32,
					SettleYuan:     123648,
					Operator:       "发电运行班长",
					OperatorUserID: 9795,
					Reviewer:       "财务电费复核员",
					ReviewerUserID: 9796,
					Status:         StatusBillVerified,
					VerifiedAt:     &tVerified,
				}
				if err := tx.Create(&billVerified).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}

			billPendingNo := "HP-GEN-" + tag + "-02"
			var billPending PowerGenBill
			if err := tx.Unscoped().
				Where("bill_no = ? OR (plant_id = ? AND unit_id = ? AND period_month = ?)",
					billPendingNo, p.ID, uNormal.ID, currMonth).
				First(&billPending).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				billPending = PowerGenBill{
					PlantID:        p.ID,
					UnitID:         uNormal.ID,
					PeriodMonth:    currMonth,
					BillNo:         billPendingNo,
					GenKwh:         412500,
					TariffYuan:     0.32,
					SettleYuan:     132000,
					Operator:       "发电运行班长",
					OperatorUserID: 9795,
					Status:         StatusBillPending,
				}
				if err := tx.Create(&billPending).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}

			resumeNo := "HP-RES-" + tag + "-01"
			resumeReq := UnitResumeReq{}
			if err := tx.Unscoped().
				Where("resume_no = ?", resumeNo).
				Attrs(UnitResumeReq{
					PlantID:         p.ID,
					UnitID:          uLocked.ID,
					ResumeNo:        resumeNo,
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
	})
}
