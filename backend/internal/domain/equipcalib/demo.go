package equipcalib

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等填充在线仪表比对校准、标液效期与复测解锁中文演示数据。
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
		now := time.Now()
		for i, p := range plants {
			idx := i + 1
			activeMeterSeed := OnlineMeter{
				PlantID:    p.ID,
				MeterCode:  fmt.Sprintf("EC-MT-%02dA", idx),
				MeterName:  []string{"出水总口浊度在线仪", "总进水COD在线监测仪"}[i],
				ParamType:  []string{"浊度", "COD"}[i],
				MaxErrPct:  []float64{5, 8}[i],
				CalibDueAt: timePtr(now.AddDate(0, 2, 0)),
				Status:     StatusMeterActive,
			}
			var activeMeter OnlineMeter
			if err := tx.Unscoped().Where("meter_code = ?", activeMeterSeed.MeterCode).Attrs(activeMeterSeed).FirstOrCreate(&activeMeter).Error; err != nil {
				return err
			}

			lockedMeterSeed := OnlineMeter{
				PlantID:    p.ID,
				MeterCode:  fmt.Sprintf("EC-MT-%02dB", idx),
				MeterName:  []string{"清水池出口余氯分析仪", "生化池出水氨氮分析仪"}[i],
				ParamType:  []string{"余氯", "氨氮"}[i],
				MaxErrPct:  5,
				CalibDueAt: timePtr(now.AddDate(0, 1, 15)),
				Status:     StatusMeterLocked,
			}
			var lockedMeter OnlineMeter
			if err := tx.Unscoped().Where("meter_code = ?", lockedMeterSeed.MeterCode).Attrs(lockedMeterSeed).FirstOrCreate(&lockedMeter).Error; err != nil {
				return err
			}

			solValidSeed := CalibSolution{
				PlantID:      p.ID,
				LotNo:        fmt.Sprintf("EC-LOT-%02dA", idx),
				SolutionName: []string{"福尔马肼浊度标液(400NTU)", "邻苯二甲酸氢钾COD标液(100mg/L)"}[i],
				ParamType:    []string{"浊度", "COD"}[i],
				StockMl:      500,
				ExpiryAt:     timePtr(now.AddDate(0, 6, 0)),
				Status:       StatusSolInStock,
			}
			var solValid CalibSolution
			if err := tx.Unscoped().Where("lot_no = ?", solValidSeed.LotNo).Attrs(solValidSeed).FirstOrCreate(&solValid).Error; err != nil {
				return err
			}

			solExpiredSeed := CalibSolution{
				PlantID:      p.ID,
				LotNo:        fmt.Sprintf("EC-LOT-%02dB", idx),
				SolutionName: []string{"游离余氯参比标液(2mg/L)", "氯化铵氨氮参比标液(50mg/L)"}[i],
				ParamType:    []string{"余氯", "氨氮"}[i],
				StockMl:      120,
				ExpiryAt:     timePtr(now.AddDate(0, 0, -10)),
				Status:       StatusSolExpired,
			}
			var solExpired CalibSolution
			if err := tx.Unscoped().Where("lot_no = ?", solExpiredSeed.LotNo).Attrs(solExpiredSeed).FirstOrCreate(&solExpired).Error; err != nil {
				return err
			}

			okCompareSeed := CompareRecord{
				PlantID:        p.ID,
				MeterID:        activeMeter.ID,
				CompareNo:      fmt.Sprintf("EC-CMP-%02dA", idx),
				OnlineVal:      []float64{0.31, 41.2}[i],
				LabVal:         []float64{0.30, 40.0}[i],
				ErrPct:         []float64{3.33, 3.0}[i],
				Passed:         true,
				ComparedAt:     timePtr(now.Add(-6 * time.Hour)),
				Operator:       "仪控技师陈明",
				OperatorUserID: uint(810 + i),
			}
			var okCompare CompareRecord
			if err := tx.Unscoped().Where("compare_no = ?", okCompareSeed.CompareNo).Attrs(okCompareSeed).FirstOrCreate(&okCompare).Error; err != nil {
				return err
			}

			lockAt := now.Add(-4 * time.Hour)
			badCompareSeed := CompareRecord{
				PlantID:        p.ID,
				MeterID:        lockedMeter.ID,
				CompareNo:      fmt.Sprintf("EC-CMP-%02dB", idx),
				OnlineVal:      []float64{0.68, 2.35}[i],
				LabVal:         []float64{0.55, 2.00}[i],
				ErrPct:         []float64{23.64, 17.5}[i],
				Passed:         false,
				ComparedAt:     timePtr(lockAt),
				Operator:       "仪控技师陈明",
				OperatorUserID: uint(810 + i),
			}
			var badCompare CompareRecord
			if err := tx.Unscoped().Where("compare_no = ?", badCompareSeed.CompareNo).Attrs(badCompareSeed).FirstOrCreate(&badCompare).Error; err != nil {
				return err
			}
			if lockedMeter.LastLockID == 0 || lockedMeter.LastLockAt == nil {
				if err := tx.Model(&OnlineMeter{}).Where("id = ?", lockedMeter.ID).Updates(map[string]any{
					"last_lock_id": badCompare.ID,
					"last_lock_at": badCompare.ComparedAt,
				}).Error; err != nil {
					return err
				}
			}

			retestSeed := CompareRecord{
				PlantID:        p.ID,
				MeterID:        lockedMeter.ID,
				CompareNo:      fmt.Sprintf("EC-CMP-%02dC", idx),
				OnlineVal:      []float64{0.56, 2.04}[i],
				LabVal:         []float64{0.55, 2.00}[i],
				ErrPct:         []float64{1.82, 2.0}[i],
				Passed:         true,
				ComparedAt:     timePtr(now.Add(-2 * time.Hour)),
				Operator:       "化验复测员赵敏",
				OperatorUserID: uint(820 + i),
			}
			var retest CompareRecord
			if err := tx.Unscoped().Where("compare_no = ?", retestSeed.CompareNo).Attrs(retestSeed).FirstOrCreate(&retest).Error; err != nil {
				return err
			}

			unlockSeed := MeterUnlock{
				PlantID:         p.ID,
				MeterID:         lockedMeter.ID,
				UnlockNo:        fmt.Sprintf("EC-ULK-%02d", idx),
				RectifyNote:     "已完成探头清洗、零点斜率两点校准并通过实验室盲样复测",
				Applicant:       "运行班长刘涛",
				ApplicantUserID: uint(830 + i),
				Status:          StatusUnlockPending,
			}
			var unlock MeterUnlock
			if err := tx.Unscoped().Where("unlock_no = ?", unlockSeed.UnlockNo).Attrs(unlockSeed).FirstOrCreate(&unlock).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
