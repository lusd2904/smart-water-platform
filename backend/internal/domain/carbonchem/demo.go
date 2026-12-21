package carbonchem

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema 幂等初始化 T77-04 外加碳源与除磷药剂管控四张核心数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ChemBatch{}, &ChemDosage{}, &ChemBenchmark{}, &ChemMonthAudit{})
}

// PolishDemoData 幂等灌入污水厂碳源/除磷药剂化验锁批、精准投加超耗与月度单耗考核中文演示数据。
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
		if len(plants) == 0 {
			return nil
		}
		now := time.Now()
		curMonth := now.Format("2006-01")
		prevMonth := now.AddDate(0, -1, 0).Format("2006-01")

		for i, p := range plants {
			tag := fmt.Sprintf("P%d", i+1)

			// 1. 单耗基准配置
			bmSeeds := []ChemBenchmark{
				{
					PlantID:    p.ID,
					ChemType:   ChemTypeSodiumAcetate,
					StdDoseMgL: 50.0,
					MaxOverPct: 15.0,
					UpdatedBy:  "工艺工程师周明",
					Status:     StatusBenchmarkActive,
				},
				{
					PlantID:    p.ID,
					ChemType:   ChemTypePAC,
					StdDoseMgL: 28.0,
					MaxOverPct: 15.0,
					UpdatedBy:  "工艺工程师周明",
					Status:     StatusBenchmarkActive,
				},
			}
			for _, seed := range bmSeeds {
				var row ChemBenchmark
				if err := tx.Unscoped().
					Where("plant_id = ? AND chem_type = ?", seed.PlantID, seed.ChemType).
					Attrs(seed).
					FirstOrCreate(&row).Error; err != nil {
					return err
				}
			}

			// 2. 到厂药剂批次（合格在库 + 拒收锁批 + 除磷剂在库）
			batchQualifiedSeed := ChemBatch{
				PlantID:         p.ID,
				BatchNo:         fmt.Sprintf("CC-BT-%s-001", tag),
				ChemType:        ChemTypeSodiumAcetate,
				MinPurityPct:    25.0,
				ActualPurityPct: 26.8,
				StockTon:        18.5,
				Inspector:       "化验员陈敏",
				InspectorUserID: uint(7701 + i*10),
				TestedAt:        ptrTime(now.Add(-48 * time.Hour)),
				Status:          StatusBatchQualified,
			}
			var batchQualified ChemBatch
			if err := tx.Unscoped().
				Where("plant_id = ? AND batch_no = ?", p.ID, batchQualifiedSeed.BatchNo).
				Attrs(batchQualifiedSeed).
				FirstOrCreate(&batchQualified).Error; err != nil {
				return err
			}

			batchRejectedSeed := ChemBatch{
				PlantID:         p.ID,
				BatchNo:         fmt.Sprintf("CC-BT-%s-002", tag),
				ChemType:        ChemTypeGlucose,
				MinPurityPct:    60.0,
				ActualPurityPct: 52.4,
				StockTon:        12.0,
				Inspector:       "化验员陈敏",
				InspectorUserID: uint(7701 + i*10),
				TestedAt:        ptrTime(now.Add(-36 * time.Hour)),
				Status:          StatusBatchRejected,
			}
			var batchRejected ChemBatch
			if err := tx.Unscoped().
				Where("plant_id = ? AND batch_no = ?", p.ID, batchRejectedSeed.BatchNo).
				Attrs(batchRejectedSeed).
				FirstOrCreate(&batchRejected).Error; err != nil {
				return err
			}

			batchPacSeed := ChemBatch{
				PlantID:         p.ID,
				BatchNo:         fmt.Sprintf("CC-BT-%s-003", tag),
				ChemType:        ChemTypePAC,
				MinPurityPct:    10.0,
				ActualPurityPct: 10.6,
				StockTon:        14.2,
				Inspector:       "化验员刘涛",
				InspectorUserID: uint(7702 + i*10),
				TestedAt:        ptrTime(now.Add(-24 * time.Hour)),
				Status:          StatusBatchQualified,
			}
			var batchPac ChemBatch
			if err := tx.Unscoped().
				Where("plant_id = ? AND batch_no = ?", p.ID, batchPacSeed.BatchNo).
				Attrs(batchPacSeed).
				FirstOrCreate(&batchPac).Error; err != nil {
				return err
			}

			// 3. 精准投加与超耗告警样例
			dosageSeeds := []ChemDosage{
				{
					PlantID:        p.ID,
					BatchID:        batchQualified.ID,
					DosageNo:       fmt.Sprintf("CC-DS-%s-001", tag),
					PeriodMonth:    curMonth,
					InflowM3:       20000,
					TargetDoseMgL:  50.0,
					ActualKg:       1040,
					ActualDoseMgL:  52.0,
					DeviationPct:   4.0,
					OverAlert:      false,
					DosedAt:        ptrTime(now.Add(-18 * time.Hour)),
					Operator:       "中控操作员赵雷",
					OperatorUserID: uint(7703 + i*10),
					Status:         StatusDosageNormal,
				},
				{
					PlantID:        p.ID,
					BatchID:        batchQualified.ID,
					DosageNo:       fmt.Sprintf("CC-DS-%s-002", tag),
					PeriodMonth:    curMonth,
					InflowM3:       20000,
					TargetDoseMgL:  50.0,
					ActualKg:       1240,
					ActualDoseMgL:  62.0,
					DeviationPct:   24.0,
					OverAlert:      true,
					DosedAt:        ptrTime(now.Add(-6 * time.Hour)),
					Operator:       "中控操作员赵雷",
					OperatorUserID: uint(7703 + i*10),
					Status:         StatusDosagePendingReview,
				},
				{
					PlantID:        p.ID,
					BatchID:        batchPac.ID,
					DosageNo:       fmt.Sprintf("CC-DS-%s-003", tag),
					PeriodMonth:    prevMonth,
					InflowM3:       18000,
					TargetDoseMgL:  28.0,
					ActualKg:       612,
					ActualDoseMgL:  34.0,
					DeviationPct:   21.43,
					OverAlert:      true,
					DosedAt:        ptrTime(now.AddDate(0, -1, 0)),
					Operator:       "中控操作员赵雷",
					OperatorUserID: uint(7703 + i*10),
					Reviewer:       "工艺主管孙悦",
					ReviewerUserID: uint(7704 + i*10),
					ReviewNote:     "雨季进水总磷瞬时冲击，经生化池在线仪表核验后临时上调除磷剂投加量",
					Status:         StatusDosageReviewed,
				},
			}
			for _, seed := range dosageSeeds {
				var row ChemDosage
				if err := tx.Unscoped().
					Where("plant_id = ? AND dosage_no = ?", seed.PlantID, seed.DosageNo).
					Attrs(seed).
					FirstOrCreate(&row).Error; err != nil {
					return err
				}
			}

			// 4. 月度单耗考核（当月待定稿 + 上月已锁定）
			auditSeeds := []ChemMonthAudit{
				{
					PlantID:         p.ID,
					PeriodMonth:     curMonth,
					TotalTon:        2.28,
					AvgDeviationPct: 14.0,
					OpenAlertCount:  1,
					Creator:         "中控班长赵雷",
					CreatorUserID:   uint(7703 + i*10),
					Status:          StatusAuditDraft,
				},
				{
					PlantID:         p.ID,
					PeriodMonth:     prevMonth,
					TotalTon:        0.612,
					AvgDeviationPct: 21.43,
					OpenAlertCount:  0,
					Creator:         "中控班长赵雷",
					CreatorUserID:   uint(7703 + i*10),
					Approver:        "厂长助理吴浩",
					ApproverUserID:  uint(7705 + i*10),
					Status:          StatusAuditLocked,
					LockedAt:        ptrTime(now.AddDate(0, 0, -5)),
				},
			}
			for _, seed := range auditSeeds {
				var row ChemMonthAudit
				if err := tx.Unscoped().
					Where("plant_id = ? AND period_month = ?", seed.PlantID, seed.PeriodMonth).
					Attrs(seed).
					FirstOrCreate(&row).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func ptrTime(t time.Time) *time.Time { return &t }
