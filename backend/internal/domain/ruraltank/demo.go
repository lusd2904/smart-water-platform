package ruraltank

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// PolishDemoData 幂等填充农村高位水池液位防干烧、投氯余氯巡测、洗消验收与复供双签中文演示数据。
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
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			normalTankSeed := HighTank{
				PlantID:     p.ID,
				TankCode:    fmt.Sprintf("RT-TK-%sA", tag),
				TankName:    []string{"青山村东坡高位蓄水池", "柳岸村北山高位水池"}[i],
				VillageName: []string{"青山村", "柳岸村"}[i],
				CapacityM3:  []float64{300, 240}[i],
				MinLevelM:   0.8,
				MaxLevelM:   3.5,
				Status:      StatusTankNormal,
			}
			var normalTank HighTank
			if err := tx.Unscoped().Where("tank_code = ?", normalTankSeed.TankCode).Attrs(normalTankSeed).FirstOrCreate(&normalTank).Error; err != nil {
				return err
			}

			lockedTankSeed := HighTank{
				PlantID:     p.ID,
				TankCode:    fmt.Sprintf("RT-TK-%sB", tag),
				TankName:    []string{"绿溪村高位调节池", "竹林村二次加压蓄水池"}[i],
				VillageName: []string{"绿溪村", "竹林村"}[i],
				CapacityM3:  []float64{200, 180}[i],
				MinLevelM:   0.8,
				MaxLevelM:   3.2,
				Status:      StatusTankLocked,
			}
			var lockedTank HighTank
			if err := tx.Unscoped().Where("tank_code = ?", lockedTankSeed.TankCode).Attrs(lockedTankSeed).FirstOrCreate(&lockedTank).Error; err != nil {
				return err
			}

			normalLogSeed := ChlorineLog{
				PlantID:        p.ID,
				TankID:         normalTank.ID,
				LogNo:          fmt.Sprintf("RT-CL-%sA", tag),
				LevelM:         []float64{2.35, 2.18}[i],
				ResidualClMgL:  []float64{0.48, 0.56}[i],
				TurbidityNtu:   []float64{0.31, 0.27}[i],
				Passed:         true,
				FailReason:     "",
				SampledAt:      timePtr(now.Add(-6 * time.Hour)),
				Operator:       "村级管水员周强",
				OperatorUserID: uint(910 + i),
			}
			var normalLog ChlorineLog
			if err := tx.Unscoped().Where("log_no = ?", normalLogSeed.LogNo).Attrs(normalLogSeed).FirstOrCreate(&normalLog).Error; err != nil {
				return err
			}

			lockAt := now.Add(-4 * time.Hour)
			lockLogSeed := ChlorineLog{
				PlantID:        p.ID,
				TankID:         lockedTank.ID,
				LogNo:          fmt.Sprintf("RT-CL-%sB", tag),
				LevelM:         []float64{0.52, 0.61}[i],
				ResidualClMgL:  []float64{0.02, 2.35}[i],
				TurbidityNtu:   []float64{0.45, 1.28}[i],
				Passed:         false,
				FailReason:     []string{"液位低于防干烧下限；游离余氯低于0.05mg/L", "液位低于防干烧下限；游离余氯高于2.0mg/L；出水浊度高于1.0NTU"}[i],
				SampledAt:      timePtr(lockAt),
				Operator:       "村级管水员周强",
				OperatorUserID: uint(910 + i),
			}
			var lockLog ChlorineLog
			if err := tx.Unscoped().Where("log_no = ?", lockLogSeed.LogNo).Attrs(lockLogSeed).FirstOrCreate(&lockLog).Error; err != nil {
				return err
			}
			if lockedTank.LastLockID == 0 || lockedTank.LastLockAt == nil {
				if err := tx.Unscoped().Model(&HighTank{}).Where("id = ?", lockedTank.ID).Updates(map[string]any{
					"last_lock_id": lockLog.ID,
					"last_lock_at": lockLog.SampledAt,
				}).Error; err != nil {
					return err
				}
			}

			cleanSeed := TankCleanOrder{
				Base:           model.Base{CreatedAt: now.Add(-3 * time.Hour)},
				PlantID:        p.ID,
				TankID:         lockedTank.ID,
				OrderNo:        fmt.Sprintf("RT-CLN-%s", tag),
				Disinfectant:   []string{"次氯酸钠溶液(有效氯10%)", "食品级二氧化氯泡腾片"}[i],
				CleanTeam:      []string{"农饮运维一班", "片区消杀保障组"}[i],
				Creator:        "运维班长马涛",
				CreatorUserID:  uint(930 + i),
				Verifier:       "水厂质检员林芳",
				VerifierUserID: uint(940 + i),
				Status:         StatusCleanVerified,
				VerifiedAt:     timePtr(now.Add(-2 * time.Hour)),
			}
			var cleanOrder TankCleanOrder
			if err := tx.Unscoped().Where("order_no = ?", cleanSeed.OrderNo).Attrs(cleanSeed).FirstOrCreate(&cleanOrder).Error; err != nil {
				return err
			}

			retestLogSeed := ChlorineLog{
				PlantID:        p.ID,
				TankID:         lockedTank.ID,
				LogNo:          fmt.Sprintf("RT-CL-%sC", tag),
				LevelM:         []float64{2.10, 2.05}[i],
				ResidualClMgL:  []float64{0.52, 0.46}[i],
				TurbidityNtu:   []float64{0.28, 0.30}[i],
				Passed:         true,
				FailReason:     "",
				SampledAt:      timePtr(now.Add(-1 * time.Hour)),
				Operator:       "片区水质巡检员孙梅",
				OperatorUserID: uint(920 + i),
			}
			var retestLog ChlorineLog
			if err := tx.Unscoped().Where("log_no = ?", retestLogSeed.LogNo).Attrs(retestLogSeed).FirstOrCreate(&retestLog).Error; err != nil {
				return err
			}

			restoreSeed := TankRestoreReq{
				PlantID:         p.ID,
				TankID:          lockedTank.ID,
				RestoreNo:       fmt.Sprintf("RT-RST-%s", tag),
				RectifyNote:     "已完成补水防干烧液位恢复、池体清洗消毒验收及余氯浊度现场复检合格",
				Applicant:       "站长吴刚",
				ApplicantUserID: uint(950 + i),
				Status:          StatusRestorePending,
			}
			var restoreReq TankRestoreReq
			if err := tx.Unscoped().Where("restore_no = ?", restoreSeed.RestoreNo).Attrs(restoreSeed).FirstOrCreate(&restoreReq).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
