package wwtpenergy

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema 幂等初始化 T83-02 污水厂吨水电耗红牌审计、错峰曝气双签与月度能效定稿锁四张核心表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&EnergyUnit{}, &UnitPowerLog{}, &PeakShiftPlan{}, &EnergyMonthLock{})
}

// PolishDemoData 幂等灌入污水厂高耗能单元、吨水电耗超耗红牌、低谷错峰曝气方案与月度能效定稿中文演示数据。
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
		if err := tx.Where("biz_type = ?", "wwtp").Order("id").Limit(2).Find(&plants).Error; err != nil {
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

		now := time.Now().UTC()
		curMonth := now.Format("2006-01")
		prevMonth := now.AddDate(0, -1, 0).Format("2006-01")
		curTag := strings.ReplaceAll(curMonth, "-", "")
		prevTag := strings.ReplaceAll(prevMonth, "-", "")

		for _, p := range plants {
			tag := fmt.Sprintf("P%d", p.ID)
			baseUID := uint(8300) + p.ID*10

			// 1. 高耗能工艺单元台账（鼓风曝气运行监控 + 进水提升运行监控 + 污泥脱水检修停运）
			unitAerSeed := EnergyUnit{
				PlantID:       p.ID,
				UnitCode:      fmt.Sprintf("WE-UNIT-%s-01", tag),
				UnitName:      "一期生物池磁悬浮鼓风曝气系统",
				ProcessStage:  StageAeration,
				BenchKwhPerM3: 0.1600,
				Status:        StatusUnitMonitoring,
			}
			var unitAer EnergyUnit
			if err := tx.Unscoped().
				Where("unit_code = ?", unitAerSeed.UnitCode).
				Attrs(unitAerSeed).
				FirstOrCreate(&unitAer).Error; err != nil {
				return err
			}

			unitLiftSeed := EnergyUnit{
				PlantID:       p.ID,
				UnitCode:      fmt.Sprintf("WE-UNIT-%s-02", tag),
				UnitName:      "粗格栅与进水提升变频泵组",
				ProcessStage:  StageInflowLift,
				BenchKwhPerM3: 0.0800,
				Status:        StatusUnitMonitoring,
			}
			var unitLift EnergyUnit
			if err := tx.Unscoped().
				Where("unit_code = ?", unitLiftSeed.UnitCode).
				Attrs(unitLiftSeed).
				FirstOrCreate(&unitLift).Error; err != nil {
				return err
			}

			unitDewaterSeed := EnergyUnit{
				PlantID:       p.ID,
				UnitCode:      fmt.Sprintf("WE-UNIT-%s-03", tag),
				UnitName:      "二期板框污泥脱水主机组",
				ProcessStage:  StageSludgeDewater,
				BenchKwhPerM3: 0.0450,
				Status:        StatusUnitMaint,
			}
			var unitDewater EnergyUnit
			if err := tx.Unscoped().
				Where("unit_code = ?", unitDewaterSeed.UnitCode).
				Attrs(unitDewaterSeed).
				FirstOrCreate(&unitDewater).Error; err != nil {
				return err
			}

			// 2. 吨水电耗监测与红牌超耗归因样例（单号含真实 p.ID + 动态月份后缀，跨月/删厂重跑均幂等）
			logSeeds := []UnitPowerLog{
				{
					PlantID:        p.ID,
					UnitID:         unitLift.ID,
					LogNo:          fmt.Sprintf("WE-LOG-%s-%s-001", tag, curTag),
					PeriodMonth:    curMonth,
					TreatedM3:      25000.00,
					PowerKwh:       2100.00,
					UnitKwhPerM3:   0.0840,
					OverPct:        5.00,
					OverAlert:      false,
					LoggedAt:       ptrTime(now.Add(-18 * time.Hour)),
					Operator:       "运行值长陈凯",
					OperatorUserID: baseUID + 1,
					Status:         StatusLogNormal,
				},
				{
					PlantID:        p.ID,
					UnitID:         unitAer.ID,
					LogNo:          fmt.Sprintf("WE-LOG-%s-%s-002", tag, curTag),
					PeriodMonth:    curMonth,
					TreatedM3:      20000.00,
					PowerKwh:       3920.00,
					UnitKwhPerM3:   0.1960,
					OverPct:        22.50,
					OverAlert:      true,
					LoggedAt:       ptrTime(now.Add(-6 * time.Hour)),
					Operator:       "运行值长陈凯",
					OperatorUserID: baseUID + 1,
					Status:         StatusLogOverPending,
				},
				{
					PlantID:        p.ID,
					UnitID:         unitAer.ID,
					LogNo:          fmt.Sprintf("WE-LOG-%s-%s-003", tag, prevTag),
					PeriodMonth:    prevMonth,
					TreatedM3:      30000.00,
					PowerKwh:       5760.00,
					UnitKwhPerM3:   0.1920,
					OverPct:        20.00,
					OverAlert:      true,
					LoggedAt:       ptrTime(now.AddDate(0, -1, 0)),
					Operator:       "运行值长陈凯",
					OperatorUserID: baseUID + 1,
					Reviewer:       "工艺主管林岚",
					ReviewerUserID: baseUID + 2,
					ReviewNote:     "工业园区夜间高氨氮来水冲击，经溶解氧在线仪表校核后上调鼓风机风量以保出水氨氮稳定达标",
					Status:         StatusLogReviewed,
					ReviewedAt:     ptrTime(now.AddDate(0, -1, 1)),
				},
			}
			for _, seed := range logSeeds {
				var row UnitPowerLog
				if err := tx.Unscoped().
					Where("log_no = ?", seed.LogNo).
					Attrs(seed).
					FirstOrCreate(&row).Error; err != nil {
					return err
				}
			}

			// 3. 低谷错峰曝气优化方案（已启用 + 待双签，DO 下限严格 >= 1.5 mg/L）
			planSeeds := []PeakShiftPlan{
				{
					PlantID:         p.ID,
					UnitID:          unitAer.ID,
					PlanNo:          fmt.Sprintf("WE-PLAN-%s-001", tag),
					TargetSavePct:   18.50,
					DoLowerBoundMgL: 2.00,
					StrategyDesc:    "23:00-07:00 低谷电价时段提高好氧池 DO 至 2.8 mg/L 蓄存硝化余量，高峰电价时段按 DO 下限 2.0 mg/L 闭环降频供风",
					Proposer:        "能效专工周航",
					ProposerUserID:  baseUID + 3,
					Approver:        "总工程师许明",
					ApproverUserID:  baseUID + 4,
					Status:          StatusPlanEnabled,
					ApprovedAt:      ptrTime(now.Add(-72 * time.Hour)),
				},
				{
					PlantID:         p.ID,
					UnitID:          unitLift.ID,
					PlanNo:          fmt.Sprintf("WE-PLAN-%s-002", tag),
					TargetSavePct:   12.00,
					DoLowerBoundMgL: 1.80,
					StrategyDesc:    "结合进水调蓄池安全液位实施峰谷错峰抽升，保障后端生化池溶解氧不低于 1.8 mg/L 红线",
					Proposer:        "能效专工周航",
					ProposerUserID:  baseUID + 3,
					Status:          StatusPlanPending,
				},
			}
			for _, seed := range planSeeds {
				var row PeakShiftPlan
				if err := tx.Unscoped().
					Where("plan_no = ?", seed.PlanNo).
					Attrs(seed).
					FirstOrCreate(&row).Error; err != nil {
					return err
				}
			}

			// 4. 月度能效定稿锁（当月待双签锁定 + 上月已定稿锁定；同时检查 lock_no 与 (plant_id, period_month) 双唯一键防撞 1062）
			lockSeeds := []EnergyMonthLock{
				{
					PlantID:        p.ID,
					PeriodMonth:    curMonth,
					LockNo:         fmt.Sprintf("WE-LOCK-%s-%s", tag, curMonth),
					TotalTreatedM3: 45000.00,
					TotalPowerKwh:  6020.00,
					AvgKwhPerM3:    0.1338,
					Creator:        "运行值长陈凯",
					CreatorUserID:  baseUID + 1,
					Status:         StatusLockPending,
				},
				{
					PlantID:        p.ID,
					PeriodMonth:    prevMonth,
					LockNo:         fmt.Sprintf("WE-LOCK-%s-%s", tag, prevMonth),
					TotalTreatedM3: 30000.00,
					TotalPowerKwh:  5760.00,
					AvgKwhPerM3:    0.1920,
					Creator:        "运行值长陈凯",
					CreatorUserID:  baseUID + 1,
					Approver:       "厂长助理吴浩",
					ApproverUserID: baseUID + 5,
					Status:         StatusLockFinalized,
					LockedAt:       ptrTime(now.AddDate(0, 0, -5)),
				},
			}
			for _, seed := range lockSeeds {
				var existing EnergyMonthLock
				findErr := tx.Unscoped().
					Where("lock_no = ? OR (plant_id = ? AND period_month = ?)", seed.LockNo, seed.PlantID, seed.PeriodMonth).
					First(&existing).Error
				if findErr == nil {
					continue
				}
				if !errors.Is(findErr, gorm.ErrRecordNotFound) {
					return findErr
				}
				toCreate := seed
				if err := tx.Create(&toCreate).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func ptrTime(t time.Time) *time.Time { return &t }
