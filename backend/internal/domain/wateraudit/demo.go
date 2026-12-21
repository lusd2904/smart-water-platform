package wateraudit

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入城市供水水平衡测试、漏损核算、漏点整改与节水评定中文演示数据。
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

	now := time.Now().Truncate(time.Second)
	testedPassAt := now.Add(-48 * time.Hour)
	testedFailAt := now.Add(-24 * time.Hour)
	closedAt := now.Add(-18 * time.Hour)

	planNamesReady := []string{"2026年春季主城区全厂水平衡测试计划", "2026年城南片区管网水平衡测试计划"}
	planNamesRectify := []string{"2026年老旧小区供水支线漏损核查计划", "2026年工业园区供水管网水平衡核查计划"}
	leakLocsClosed := []string{"清水池出厂DN800总管北侧阀门井", "二泵房出水母管DN600排气阀法兰"}
	leakLocsOpen := []string{"人民中路DN300球墨铸铁支管三通处", "经开区纬二路DN400过河管段伸缩节"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", i+1)

			// 1. 待评定计划：最新测试合格 + 关联漏点已销号 + 待双签授牌评定单
			planReadyCode := "WA-PLAN-" + tag + "-01"
			var planReady BalancePlan
			if err := tx.Unscoped().
				Where("plant_id = ? AND plan_code = ?", p.ID, planReadyCode).
				Attrs(BalancePlan{
					PlantID:       p.ID,
					PlanCode:      planReadyCode,
					PlanName:      planNamesReady[i%len(planNamesReady)],
					PeriodMonth:   "2026-04",
					MaxLeakPct:    10.0,
					Creator:       "管网科工程师陈明",
					CreatorUserID: uint(9791 + i*10),
					Status:        PlanStatusPending,
				}).
				FirstOrCreate(&planReady).Error; err != nil {
				return err
			}

			balPassNo := "WA-BAL-" + tag + "-01"
			var balPass BalanceRecord
			if err := tx.Unscoped().
				Where("plant_id = ? AND record_no = ?", p.ID, balPassNo).
				Attrs(BalanceRecord{
					PlantID:        p.ID,
					PlanID:         planReady.ID,
					RecordNo:       balPassNo,
					SupplyM3:       120000,
					BilledM3:       110400,
					LeakPct:        8.0,
					Passed:         true,
					TestedAt:       timePtr(testedPassAt),
					Operator:       "计量检测专员刘畅",
					OperatorUserID: uint(9792 + i*10),
					Status:         BalanceStatusPassed,
				}).
				FirstOrCreate(&balPass).Error; err != nil {
				return err
			}

			leakClosedNo := "WA-LEAK-" + tag + "-01"
			var leakClosed LeakRectify
			if err := tx.Unscoped().
				Where("plant_id = ? AND leak_no = ?", p.ID, leakClosedNo).
				Attrs(LeakRectify{
					PlantID:        p.ID,
					PlanID:         planReady.ID,
					LeakNo:         leakClosedNo,
					LeakType:       LeakTypePhysical,
					Location:       leakLocsClosed[i%len(leakLocsClosed)],
					Creator:        "听漏巡检员孙明",
					CreatorUserID:  uint(9793 + i*10),
					Reviewer:       "检漏班长马力",
					ReviewerUserID: uint(9794 + i*10),
					ReviewNote:     "已更换耐压密封垫圈并完成夜间最小流量复测，无渗漏异常",
					Status:         LeakStatusClosed,
					ClosedAt:       timePtr(closedAt),
				}).
				FirstOrCreate(&leakClosed).Error; err != nil {
				return err
			}

			certNo := "WA-CERT-" + tag + "-01"
			var cert SavingCert
			if err := tx.Unscoped().
				Where("plant_id = ? AND cert_no = ?", p.ID, certNo).
				Attrs(SavingCert{
					PlantID:         p.ID,
					PlanID:          planReady.ID,
					CertNo:          certNo,
					Applicant:       "节水办专干周楠",
					ApplicantUserID: uint(9795 + i*10),
					Status:          CertStatusPending,
				}).
				FirstOrCreate(&cert).Error; err != nil {
				return err
			}

			// 2. 需整改计划：最新测试超标待整改 + 整改中漏点（便于现场演示异人复核销号）
			planRectCode := "WA-PLAN-" + tag + "-02"
			var planRect BalancePlan
			if err := tx.Unscoped().
				Where("plant_id = ? AND plan_code = ?", p.ID, planRectCode).
				Attrs(BalancePlan{
					PlantID:       p.ID,
					PlanCode:      planRectCode,
					PlanName:      planNamesRectify[i%len(planNamesRectify)],
					PeriodMonth:   "2026-05",
					MaxLeakPct:    9.0,
					Creator:       "管网科工程师陈明",
					CreatorUserID: uint(9791 + i*10),
					Status:        PlanStatusRectifying,
				}).
				FirstOrCreate(&planRect).Error; err != nil {
				return err
			}

			balFailNo := "WA-BAL-" + tag + "-02"
			var balFail BalanceRecord
			if err := tx.Unscoped().
				Where("plant_id = ? AND record_no = ?", p.ID, balFailNo).
				Attrs(BalanceRecord{
					PlantID:        p.ID,
					PlanID:         planRect.ID,
					RecordNo:       balFailNo,
					SupplyM3:       80000,
					BilledM3:       69600,
					LeakPct:        13.0,
					Passed:         false,
					TestedAt:       timePtr(testedFailAt),
					Operator:       "计量检测专员刘畅",
					OperatorUserID: uint(9792 + i*10),
					Status:         BalanceStatusExceeded,
				}).
				FirstOrCreate(&balFail).Error; err != nil {
				return err
			}

			leakOpenNo := "WA-LEAK-" + tag + "-02"
			var leakOpen LeakRectify
			if err := tx.Unscoped().
				Where("plant_id = ? AND leak_no = ?", p.ID, leakOpenNo).
				Attrs(LeakRectify{
					PlantID:       p.ID,
					PlanID:        planRect.ID,
					LeakNo:        leakOpenNo,
					LeakType:      LeakTypeBurst,
					Location:      leakLocsOpen[i%len(leakLocsOpen)],
					Creator:       "抢修巡检员钱峰",
					CreatorUserID: uint(9796 + i*10),
					Status:        LeakStatusOpen,
				}).
				FirstOrCreate(&leakOpen).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
