package supplychem

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等灌入水厂混凝剂/消毒剂投加红线锁线、高浊应急提量双签与月度药耗定稿中文演示数据。
func PolishDemoData(db *gorm.DB) error {
	return polishDemoDataAt(db, time.Now().UTC())
}

func polishDemoDataAt(db *gorm.DB, now time.Time) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Where("biz_type IN ?", []string{"supply", "water_supply"}).Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		if len(plants) == 0 {
			if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
				return err
			}
		}
		if len(plants) == 0 {
			return nil
		}

		curMonth := now.Format("2006-01")
		prevTime := time.Date(now.Year(), now.Month(), 1, 8, 0, 0, 0, time.UTC).AddDate(0, -1, 14)
		prevMonth := prevTime.Format("2006-01")
		curTag := strings.ReplaceAll(curMonth, "-", "")
		prevTag := strings.ReplaceAll(prevMonth, "-", "")

		for i, p := range plants {
			baseUID := uint(8300 + i*20)
			plantLabel := strings.TrimSpace(p.ShortName)
			if plantLabel == "" {
				plantLabel = strings.TrimSpace(p.Name)
			}
			if plantLabel == "" {
				plantLabel = fmt.Sprintf("水厂#%d", p.ID)
			}

			// 1. 投加线 1：聚合氯化铝PAC（正常投加 + 生效高浊应急提量单）
			pacCode := fmt.Sprintf("SC-LN-P%d-01", p.ID)
			var pacLine DoseLine
			if err := tx.Unscoped().
				Where("line_code = ?", pacCode).
				Attrs(DoseLine{
					PlantID:    p.ID,
					LineCode:   pacCode,
					LineName:   fmt.Sprintf("%s一车间PAC主投加线", plantLabel),
					ChemType:   ChemTypePAC,
					StdDoseMgL: 22.0,
					MaxDoseMgL: 35.0,
					Status:     LineStatusNormal,
				}).
				FirstOrCreate(&pacLine).Error; err != nil {
				return err
			}

			// 2. 投加线 2：次氯酸钠（超红线锁线，关联锁线记录 + 待审批高浊应急提量单）
			clCode := fmt.Sprintf("SC-LN-P%d-02", p.ID)
			lockAt := now.Add(-2 * time.Hour)
			var clLine DoseLine
			if err := tx.Unscoped().
				Where("line_code = ?", clCode).
				Attrs(DoseLine{
					PlantID:          p.ID,
					LineCode:         clCode,
					LineName:         fmt.Sprintf("%s清水池次氯酸钠消毒线", plantLabel),
					ChemType:         ChemTypeNaClO,
					StdDoseMgL:       2.0,
					MaxDoseMgL:       3.2,
					Status:           LineStatusLocked,
					LastLockAt:       ptrTime(lockAt),
					LastLocker:       "运行班长周明",
					LastLockerUserID: baseUID + 1,
				}).
				FirstOrCreate(&clLine).Error; err != nil {
				return err
			}

			// 3. 投加运行记录（单号含 p.ID 与动态月份后缀，仅按唯一键 log_no 查重，跨自然月幂等）
			logNormalNo := fmt.Sprintf("SC-LOG-P%d-%s-01", p.ID, curTag)
			var logNormal DoseLog
			if err := tx.Unscoped().
				Where("log_no = ?", logNormalNo).
				Attrs(DoseLog{
					PlantID:           p.ID,
					LineID:            pacLine.ID,
					LogNo:             logNormalNo,
					PeriodMonth:       curMonth,
					InflowM3:          30000,
					ActualKg:          720,
					ActualDoseMgL:     24.0,
					StdDoseMgL:        22.0,
					MaxDoseMgL:        35.0,
					EffectiveLimitMgL: 35.0,
					DeviationPct:      9.09,
					OverRedline:       false,
					DosedAt:           ptrTime(now.Add(-6 * time.Hour)),
					Operator:          "加药操作员陈峰",
					OperatorUserID:    baseUID + 2,
					Status:            LogStatusNormal,
				}).
				FirstOrCreate(&logNormal).Error; err != nil {
				return err
			}

			logLockNo := fmt.Sprintf("SC-LOG-P%d-%s-02", p.ID, curTag)
			var logLock DoseLog
			if err := tx.Unscoped().
				Where("log_no = ?", logLockNo).
				Attrs(DoseLog{
					PlantID:           p.ID,
					LineID:            clLine.ID,
					LogNo:             logLockNo,
					PeriodMonth:       curMonth,
					InflowM3:          20000,
					ActualKg:          80,
					ActualDoseMgL:     4.0,
					StdDoseMgL:        2.0,
					MaxDoseMgL:        3.2,
					EffectiveLimitMgL: 3.2,
					DeviationPct:      100.0,
					OverRedline:       true,
					DosedAt:           ptrTime(lockAt),
					Operator:          "运行班长周明",
					OperatorUserID:    baseUID + 1,
					Status:            LogStatusOverRedline,
				}).
				FirstOrCreate(&logLock).Error; err != nil {
				return err
			}

			// 若次氯酸钠线刚初始化尚未绑定 last_lock_id，则补齐指向锁线记录的 ID（仅当 LastLockID == 0）
			if clLine.LastLockID == 0 && logLock.ID > 0 {
				if err := tx.Model(&DoseLine{}).
					Where("id = ? AND last_lock_id = 0", clLine.ID).
					Updates(map[string]any{
						"last_lock_id": logLock.ID,
						"last_lock_at": ptrTime(lockAt),
					}).Error; err != nil {
					return err
				}
			}

			logPrevNo := fmt.Sprintf("SC-LOG-P%d-%s-01", p.ID, prevTag)
			var logPrev DoseLog
			if err := tx.Unscoped().
				Where("log_no = ?", logPrevNo).
				Attrs(DoseLog{
					PlantID:           p.ID,
					LineID:            pacLine.ID,
					LogNo:             logPrevNo,
					PeriodMonth:       prevMonth,
					InflowM3:          25000,
					ActualKg:          575,
					ActualDoseMgL:     23.0,
					StdDoseMgL:        22.0,
					MaxDoseMgL:        35.0,
					EffectiveLimitMgL: 35.0,
					DeviationPct:      4.55,
					OverRedline:       false,
					DosedAt:           ptrTime(prevTime),
					Operator:          "加药操作员陈峰",
					OperatorUserID:    baseUID + 2,
					Status:            LogStatusNormal,
				}).
				FirstOrCreate(&logPrev).Error; err != nil {
				return err
			}

			// 4. 高浊应急提量单（1 条已生效 + 1 条待审批，单号含 p.ID 与动态月份后缀）
			activeBoostNo := fmt.Sprintf("SC-BST-P%d-%s-01", p.ID, curTag)
			var activeBoost EmergencyBoost
			if err := tx.Unscoped().
				Where("boost_no = ?", activeBoostNo).
				Attrs(EmergencyBoost{
					PlantID:          p.ID,
					LineID:           pacLine.ID,
					BoostNo:          activeBoostNo,
					TurbidityNtu:     185.6,
					RequestedDoseMgL: 48.0,
					MaxDoseMgL:       35.0,
					Reason:           "上游强降雨导致原水浊度突升至 185 NTU，申请 PAC 阶段性应急提量至 48 mg/L（常规红线 137%）",
					ValidUntil:       ptrTime(now.Add(12 * time.Hour)),
					Status:           BoostStatusActive,
					Creator:          "工艺工程师林涛",
					CreatorUserID:    baseUID + 3,
					Approver:         "生产副厂长沈晴",
					ApproverUserID:   baseUID + 4,
					ApprovedAt:       ptrTime(now.Add(-4 * time.Hour)),
					ReviewNote:       "经烧杯试验与滤后浊度复核同意提量，每小时复测沉后水浊度",
				}).
				FirstOrCreate(&activeBoost).Error; err != nil {
				return err
			}

			pendingBoostNo := fmt.Sprintf("SC-BST-P%d-%s-02", p.ID, curTag)
			var pendingBoost EmergencyBoost
			if err := tx.Unscoped().
				Where("boost_no = ?", pendingBoostNo).
				Attrs(EmergencyBoost{
					PlantID:          p.ID,
					LineID:           clLine.ID,
					BoostNo:          pendingBoostNo,
					TurbidityNtu:     92.4,
					RequestedDoseMgL: 4.5,
					MaxDoseMgL:       3.2,
					Reason:           "原水氨氮短时波动影响折点加氯，申请次氯酸钠应急提量至 4.5 mg/L（常规红线 140.6%）",
					ValidUntil:       ptrTime(now.Add(8 * time.Hour)),
					Status:           BoostStatusPending,
					Creator:          "化验主管孙悦",
					CreatorUserID:    baseUID + 5,
				}).
				FirstOrCreate(&pendingBoost).Error; err != nil {
				return err
			}

			// 5. 月度药耗考核定稿锁（当月待定稿 + 上月已定稿）
			var curLock MonthChemLock
			if err := tx.Unscoped().
				Where("plant_id = ? AND period_month = ?", p.ID, curMonth).
				Attrs(MonthChemLock{
					PlantID:           p.ID,
					PeriodMonth:       curMonth,
					TotalKg:           800.0,
					AvgDeviationPct:   54.55,
					OpenLockCount:     1,
					PendingBoostCount: 1,
					Status:            MonthLockStatusDraft,
					Creator:           "工艺统计员赵雷",
					CreatorUserID:     baseUID + 6,
				}).
				FirstOrCreate(&curLock).Error; err != nil {
				return err
			}

			var prevLock MonthChemLock
			if err := tx.Unscoped().
				Where("plant_id = ? AND period_month = ?", p.ID, prevMonth).
				Attrs(MonthChemLock{
					PlantID:           p.ID,
					PeriodMonth:       prevMonth,
					TotalKg:           575.0,
					AvgDeviationPct:   4.55,
					OpenLockCount:     0,
					PendingBoostCount: 0,
					Status:            MonthLockStatusLocked,
					Creator:           "工艺统计员赵雷",
					CreatorUserID:     baseUID + 6,
					Approver:          "水厂厂长吴浩",
					ApproverUserID:    baseUID + 7,
					LockedAt:          ptrTime(time.Date(now.Year(), now.Month(), 1, 9, 0, 0, 0, time.UTC)),
				}).
				FirstOrCreate(&prevLock).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func ptrTime(t time.Time) *time.Time { return &t }
