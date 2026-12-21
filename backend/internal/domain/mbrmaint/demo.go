package mbrmaint

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema 幂等初始化 T86-02 污水厂 MBR/UF 膜组维护与双签管控四张核心表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&MbrTrain{}, &TmpFluxLog{}, &MbrCipOrder{}, &MbrResumeReq{})
}

// PolishDemoData 幂等灌入污水厂 MBR/UF 膜列、TMP/通量监测、离线 CIP 清洗核验与复运/报废双签中文演示数据。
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
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			baseUID := uint(8600 + i*10)

			// 1. 膜列台账：正常膜列 + TMP超限锁列(待复运) + TMP超限锁列(不可逆衰减待报废)
			install1 := now.AddDate(-2, -3, 0)
			tr1Seed := MbrTrain{
				PlantID:            p.ID,
				TrainCode:          fmt.Sprintf("MM-TR-%s-01", tag),
				TrainName:          "一期A列PVDF中空纤维膜组",
				MembraneType:       MembranePvdfHollow,
				DesignFluxLmh:      20.00,
				MaxTmpKpa:          35.00,
				MinFluxRecoveryPct: 85.00,
				InstallAt:          &install1,
				Status:             StatusTrainNormal,
				Creator:            "膜系统专工李航",
				CreatorUserID:      baseUID + 1,
			}
			var tr1 MbrTrain
			if err := tx.Unscoped().
				Where("train_code = ?", tr1Seed.TrainCode).
				Attrs(tr1Seed).
				FirstOrCreate(&tr1).Error; err != nil {
				return err
			}

			install2 := now.AddDate(-3, -1, 0)
			lockAt2 := now.Add(-12 * time.Hour)
			tr2Seed := MbrTrain{
				PlantID:            p.ID,
				TrainCode:          fmt.Sprintf("MM-TR-%s-02", tag),
				TrainName:          "一期B列PTFE平板膜组",
				MembraneType:       MembranePtfeFlat,
				DesignFluxLmh:      18.00,
				MaxTmpKpa:          32.00,
				MinFluxRecoveryPct: 85.00,
				InstallAt:          &install2,
				Status:             StatusTrainLocked,
				LastLockAt:         &lockAt2,
				LastLocker:         "运行班长周明",
				LastLockerUserID:   baseUID + 2,
				Creator:            "膜系统专工李航",
				CreatorUserID:      baseUID + 1,
			}
			var tr2 MbrTrain
			if err := tx.Unscoped().
				Where("train_code = ?", tr2Seed.TrainCode).
				Attrs(tr2Seed).
				FirstOrCreate(&tr2).Error; err != nil {
				return err
			}

			install3 := now.AddDate(-6, -4, 0)
			lockAt3 := now.Add(-18 * time.Hour)
			tr3Seed := MbrTrain{
				PlantID:            p.ID,
				TrainCode:          fmt.Sprintf("MM-TR-%s-03", tag),
				TrainName:          "二期C列陶瓷超滤膜组",
				MembraneType:       MembraneCeramicUf,
				DesignFluxLmh:      25.00,
				MaxTmpKpa:          40.00,
				MinFluxRecoveryPct: 85.00,
				InstallAt:          &install3,
				Status:             StatusTrainLocked,
				LastLockAt:         &lockAt3,
				LastLocker:         "运行班长周明",
				LastLockerUserID:   baseUID + 2,
				Creator:            "膜系统专工李航",
				CreatorUserID:      baseUID + 1,
			}
			var tr3 MbrTrain
			if err := tx.Unscoped().
				Where("train_code = ?", tr3Seed.TrainCode).
				Attrs(tr3Seed).
				FirstOrCreate(&tr3).Error; err != nil {
				return err
			}

			// 2. TMP/通量/浊度监测记录
			logNormalAt := now.Add(-4 * time.Hour)
			logNormalSeed := TmpFluxLog{
				PlantID:         p.ID,
				TrainID:         tr1.ID,
				LogNo:           fmt.Sprintf("MM-LOG-%s-001", tag),
				TmpKpa:          22.40,
				FluxLmh:         18.60,
				PermeateTurbNtu: 0.16,
				Abnormal:        false,
				LoggedAt:        &logNormalAt,
				Operator:        "巡检员陈磊",
				OperatorUserID:  baseUID + 3,
				Remark:          "产水浊度与跨膜压差运行平稳",
			}
			var logNormal TmpFluxLog
			if err := tx.Unscoped().
				Where("log_no = ?", logNormalSeed.LogNo).
				Attrs(logNormalSeed).
				FirstOrCreate(&logNormal).Error; err != nil {
				return err
			}

			logLock2Seed := TmpFluxLog{
				PlantID:         p.ID,
				TrainID:         tr2.ID,
				LogNo:           fmt.Sprintf("MM-LOG-%s-002", tag),
				TmpKpa:          38.50,
				FluxLmh:         11.20,
				PermeateTurbNtu: 0.24,
				Abnormal:        true,
				LoggedAt:        &lockAt2,
				Operator:        "运行班长周明",
				OperatorUserID:  baseUID + 2,
				Remark:          "跨膜压差超过 32 kPa 红线触发自动锁列，安排离线 CIP 清洗",
			}
			var logLock2 TmpFluxLog
			if err := tx.Unscoped().
				Where("log_no = ?", logLock2Seed.LogNo).
				Attrs(logLock2Seed).
				FirstOrCreate(&logLock2).Error; err != nil {
				return err
			}
			if tr2.LastLockID == 0 && logLock2.ID > 0 {
				if err := tx.Unscoped().Model(&MbrTrain{}).
					Where("id = ?", tr2.ID).
					Update("last_lock_id", logLock2.ID).Error; err != nil {
					return err
				}
			}

			retestAt2 := now.Add(-2 * time.Hour)
			logRetest2Seed := TmpFluxLog{
				PlantID:         p.ID,
				TrainID:         tr2.ID,
				LogNo:           fmt.Sprintf("MM-LOG-%s-003", tag),
				TmpKpa:          21.80,
				FluxLmh:         16.90,
				PermeateTurbNtu: 0.14,
				Abnormal:        false,
				LoggedAt:        &retestAt2,
				Operator:        "化验复测员孙雪",
				OperatorUserID:  baseUID + 4,
				Remark:          "CIP 清洗后复测跨膜压差与产水浊度均已恢复达标",
			}
			var logRetest2 TmpFluxLog
			if err := tx.Unscoped().
				Where("log_no = ?", logRetest2Seed.LogNo).
				Attrs(logRetest2Seed).
				FirstOrCreate(&logRetest2).Error; err != nil {
				return err
			}

			logLock3Seed := TmpFluxLog{
				PlantID:         p.ID,
				TrainID:         tr3.ID,
				LogNo:           fmt.Sprintf("MM-LOG-%s-004", tag),
				TmpKpa:          45.20,
				FluxLmh:         10.50,
				PermeateTurbNtu: 0.68,
				Abnormal:        true,
				LoggedAt:        &lockAt3,
				Operator:        "运行班长周明",
				OperatorUserID:  baseUID + 2,
				Remark:          "跨膜压差与产水浊度双超标，膜丝疑似断丝与重度不可逆污堵",
			}
			var logLock3 TmpFluxLog
			if err := tx.Unscoped().
				Where("log_no = ?", logLock3Seed.LogNo).
				Attrs(logLock3Seed).
				FirstOrCreate(&logLock3).Error; err != nil {
				return err
			}
			if tr3.LastLockID == 0 && logLock3.ID > 0 {
				if err := tx.Unscoped().Model(&MbrTrain{}).
					Where("id = ?", tr3.ID).
					Update("last_lock_id", logLock3.ID).Error; err != nil {
					return err
				}
			}

			// 3. 离线 CIP 化学清洗核验单（清洗达标 + 通量不可逆衰减 + 待核验维护洗）
			cleanedAt1 := now.Add(-6 * time.Hour)
			verifiedAt1 := now.Add(-4 * time.Hour)
			cip1Seed := MbrCipOrder{
				PlantID:        p.ID,
				TrainID:        tr2.ID,
				CipNo:          fmt.Sprintf("MM-CIP-%s-001", tag),
				ChemFormula:    ChemNaClOCitric,
				PreFluxLmh:     11.20,
				PostFluxLmh:    16.56,
				RecoveryPct:    92.00,
				Passed:         true,
				CleanedAt:      &cleanedAt1,
				Status:         StatusCipPassed,
				Creator:        "清洗技师赵强",
				CreatorUserID:  baseUID + 5,
				Verifier:       "工艺主管林岚",
				VerifierUserID: baseUID + 6,
				VerifiedAt:     &verifiedAt1,
				VerifyNote:     "通量恢复率 92.00% 满足 85% 达标线，允许转入复运复测流程",
			}
			var cip1 MbrCipOrder
			if err := tx.Unscoped().
				Where("cip_no = ?", cip1Seed.CipNo).
				Attrs(cip1Seed).
				FirstOrCreate(&cip1).Error; err != nil {
				return err
			}

			cleanedAt2 := now.Add(-10 * time.Hour)
			verifiedAt2 := now.Add(-8 * time.Hour)
			cip2Seed := MbrCipOrder{
				PlantID:        p.ID,
				TrainID:        tr3.ID,
				CipNo:          fmt.Sprintf("MM-CIP-%s-002", tag),
				ChemFormula:    ChemOxalicAlkali,
				PreFluxLmh:     10.50,
				PostFluxLmh:    17.00,
				RecoveryPct:    68.00,
				Passed:         false,
				CleanedAt:      &cleanedAt2,
				Status:         StatusCipIrreversible,
				Creator:        "清洗技师赵强",
				CreatorUserID:  baseUID + 5,
				Verifier:       "工艺主管林岚",
				VerifierUserID: baseUID + 6,
				VerifiedAt:     &verifiedAt2,
				VerifyNote:     "强化酸碱浸泡后通量恢复率仅 68.00%，判定不可逆衰减建议报废更换",
			}
			var cip2 MbrCipOrder
			if err := tx.Unscoped().
				Where("cip_no = ?", cip2Seed.CipNo).
				Attrs(cip2Seed).
				FirstOrCreate(&cip2).Error; err != nil {
				return err
			}

			cleanedAt3 := now.Add(-3 * time.Hour)
			cip3Seed := MbrCipOrder{
				PlantID:       p.ID,
				TrainID:       tr1.ID,
				CipNo:         fmt.Sprintf("MM-CIP-%s-003", tag),
				ChemFormula:   ChemNaClOMaint,
				PreFluxLmh:    17.50,
				PostFluxLmh:   19.20,
				RecoveryPct:   96.00,
				Passed:        true,
				CleanedAt:     &cleanedAt3,
				Status:        StatusCipPending,
				Creator:       "清洗技师赵强",
				CreatorUserID: baseUID + 5,
			}
			var cip3 MbrCipOrder
			if err := tx.Unscoped().
				Where("cip_no = ?", cip3Seed.CipNo).
				Attrs(cip3Seed).
				FirstOrCreate(&cip3).Error; err != nil {
				return err
			}

			// 4. 复运解锁与报废更换双签审批单
			req1Seed := MbrResumeReq{
				PlantID:       p.ID,
				TrainID:       tr2.ID,
				ReqNo:         fmt.Sprintf("MM-REQ-%s-001", tag),
				DecisionType:  DecisionResume,
				Reason:        "离线次氯酸钠+柠檬酸清洗恢复率达 92%，复测 TMP 21.8 kPa 与浊度 0.14 NTU 均合格，申请复运解锁",
				Status:        StatusResumePending,
				Creator:       "膜系统专工李航",
				CreatorUserID: baseUID + 1,
			}
			var req1 MbrResumeReq
			if err := tx.Unscoped().
				Where("req_no = ?", req1Seed.ReqNo).
				Attrs(req1Seed).
				FirstOrCreate(&req1).Error; err != nil {
				return err
			}

			req2Seed := MbrResumeReq{
				PlantID:       p.ID,
				TrainID:       tr3.ID,
				ReqNo:         fmt.Sprintf("MM-REQ-%s-002", tag),
				DecisionType:  DecisionScrap,
				Reason:        "膜龄超 6 年且草酸+碱洗后通量不可逆衰减至 68%，申请转入报废更换采购流程",
				Status:        StatusResumePending,
				Creator:       "膜系统专工李航",
				CreatorUserID: baseUID + 1,
			}
			var req2 MbrResumeReq
			if err := tx.Unscoped().
				Where("req_no = ?", req2Seed.ReqNo).
				Attrs(req2Seed).
				FirstOrCreate(&req2).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
