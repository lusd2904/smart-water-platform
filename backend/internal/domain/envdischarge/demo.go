package envdischarge

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 在单一事务内幂等写入厂站排污许可总量核销、超标红牌锁排与复测待解锁演示数据。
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

	now := time.Now().UTC()
	year := now.Year()
	if !validYear(year) {
		year = 2026
	}
	validUntil := now.AddDate(1, 0, 0)
	normalSampleAt := now.Add(-12 * time.Hour)
	exceedSampleAt := now.Add(-8 * time.Hour)
	rectifyVerifiedAt := now.Add(-4 * time.Hour)
	retestSampleAt := now.Add(-2 * time.Hour)

	rootCauses := []string{
		"二沉池回流污泥泵变频器短时故障，导致好氧池溶解氧下降、硝化负荷波动引起出水氨氮瞬时超标。",
		"进水工业园区偷排高氨氮冲击负荷叠加曝气鼓风机滤网堵塞，造成总排口在线氨氮超红线。",
	}
	actionPlans := []string{
		"已切换备用回流泵并提高鼓风机曝气量至 DO 2.8 mg/L，同步投加应急硝化菌剂强化氨氮去除，连续 4 小时加密监测稳定达标。",
		"已启用事故调节池分流削峰、清洗鼓风机进风滤网并调整内回流比至 260%，排口出水氨氮稳定回落至红线以下。",
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			// 全局唯一单号编入 p.ID 并仅按唯一键查重，确保跨厂站及重复执行完全幂等。
			// 1. 正常受控 COD 配额
			qNormalNo := fmt.Sprintf("ED-PM-T84-P%d-COD", p.ID)
			qNormal := PermitQuota{}
			if err := tx.Unscoped().
				Where("permit_no = ?", qNormalNo).
				Attrs(PermitQuota{
					PermitNo:     qNormalNo,
					PlantID:      p.ID,
					Pollutant:    PollutantCOD,
					Year:         year,
					LimitTon:     120.0000,
					UsedTon:      42.4200,
					RemainingTon: 77.5800,
					ConcLimitMgL: 50.0000,
					Status:       QuotaStatusNormal,
					ValidUntil:   &validUntil,
				}).
				FirstOrCreate(&qNormal).Error; err != nil {
				return err
			}

			// 2. 超标红牌锁排 氨氮 配额
			qLockedNo := fmt.Sprintf("ED-PM-T84-P%d-NH3", p.ID)
			lockerName := "在线监测员陈涛"
			lockerUID := 9401 + p.ID
			qLocked := PermitQuota{}
			if err := tx.Unscoped().
				Where("permit_no = ?", qLockedNo).
				Attrs(PermitQuota{
					PermitNo:         qLockedNo,
					PlantID:          p.ID,
					Pollutant:        PollutantNH3,
					Year:             year,
					LimitTon:         18.0000,
					UsedTon:          6.1180,
					RemainingTon:     11.8820,
					ConcLimitMgL:     5.0000,
					Status:           QuotaStatusLocked,
					LastLockAt:       &exceedSampleAt,
					LastLocker:       lockerName,
					LastLockerUserID: lockerUID,
					ValidUntil:       &validUntil,
				}).
				FirstOrCreate(&qLocked).Error; err != nil {
				return err
			}

			// 3. 正常配额合规排放核销记录
			spNormalNo := fmt.Sprintf("ED-SP-T84-P%d-N1", p.ID)
			spNormal := DischargeSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", spNormalNo).
				Attrs(DischargeSample{
					SampleNo:      spNormalNo,
					QuotaID:       qNormal.ID,
					PlantID:       p.ID,
					FlowM3:        15000.0000,
					ConcMgL:       28.0000,
					LoadTon:       0.4200,
					Exceeded:      false,
					SampledAt:     &normalSampleAt,
					Sampler:       "在线监测员陈涛",
					SamplerUserID: lockerUID,
					Remark:        "总排口在线 COD 常规监测稳定达标并完成总量原子核销。",
				}).
				FirstOrCreate(&spNormal).Error; err != nil {
				return err
			}

			// 4. 触发红牌锁排的超标监测记录
			spExceedNo := fmt.Sprintf("ED-SP-T84-P%d-E1", p.ID)
			spExceed := DischargeSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", spExceedNo).
				Attrs(DischargeSample{
					SampleNo:      spExceedNo,
					QuotaID:       qLocked.ID,
					PlantID:       p.ID,
					FlowM3:        12000.0000,
					ConcMgL:       7.5000,
					LoadTon:       0.0900,
					Exceeded:      true,
					SampledAt:     &exceedSampleAt,
					Sampler:       lockerName,
					SamplerUserID: lockerUID,
					Remark:        "排口在线氨氮实测 7.50 mg/L 超过 5.00 mg/L 红线，系统已留证落库并自动红牌锁排。",
				}).
				FirstOrCreate(&spExceed).Error; err != nil {
				return err
			}

			// 幂等回填锁排基线 ID（仅在 LastLockID == 0 时生效）
			if qLocked.LastLockID == 0 {
				if err := tx.Model(&PermitQuota{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", qLocked.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id":        spExceed.ID,
						"last_lock_at":        &exceedSampleAt,
						"last_locker":         lockerName,
						"last_locker_user_id": lockerUID,
					}).Error; err != nil {
					return err
				}
			}

			// 5. 锁排后已完成异人验收闭环的整改单
			rectNo := fmt.Sprintf("ED-RC-T84-P%d-01", p.ID)
			rect := RectifyOrder{}
			if err := tx.Unscoped().
				Where("order_no = ?", rectNo).
				Attrs(RectifyOrder{
					OrderNo:        rectNo,
					QuotaID:        qLocked.ID,
					PlantID:        p.ID,
					RootCause:      rootCauses[i%len(rootCauses)],
					ActionPlan:     actionPlans[i%len(actionPlans)],
					Status:         RectifyStatusClosed,
					Creator:        "工艺工程师林峰",
					CreatorUserID:  9411 + p.ID,
					Verifier:       "环保专工许静",
					VerifierUserID: 9421 + p.ID,
					VerifiedAt:     &rectifyVerifiedAt,
				}).
				FirstOrCreate(&rect).Error; err != nil {
				return err
			}

			// 6. 整改闭环后的合规复测监测记录
			spRetestNo := fmt.Sprintf("ED-SP-T84-P%d-R1", p.ID)
			spRetest := DischargeSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", spRetestNo).
				Attrs(DischargeSample{
					SampleNo:      spRetestNo,
					QuotaID:       qLocked.ID,
					PlantID:       p.ID,
					FlowM3:        10000.0000,
					ConcMgL:       2.8000,
					LoadTon:       0.0280,
					Exceeded:      false,
					SampledAt:     &retestSampleAt,
					Sampler:       "复测采样员周凯",
					SamplerUserID: 9431 + p.ID,
					Remark:        "整改闭环后总排口人工比对复测氨氮 2.80 mg/L，稳定达标。",
				}).
				FirstOrCreate(&spRetest).Error; err != nil {
				return err
			}

			// 7. 待三方异人双签核准的排口复测解锁申请单
			ulkNo := fmt.Sprintf("ED-ULK-T84-P%d-01", p.ID)
			ulk := UnlockPermitReq{}
			if err := tx.Unscoped().
				Where("req_no = ?", ulkNo).
				Attrs(UnlockPermitReq{
					ReqNo:          ulkNo,
					QuotaID:        qLocked.ID,
					PlantID:        p.ID,
					RetestSampleID: spRetest.ID,
					Status:         UnlockStatusPending,
					Creator:        "工艺工程师林峰",
					CreatorUserID:  9411 + p.ID,
					Remark:         "已完成工艺溯源整改验收与第三方复测达标，申请三方异人核准解锁排口。",
				}).
				FirstOrCreate(&ulk).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
