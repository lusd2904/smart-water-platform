package hydrodrought

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入流域抗旱水源死水位锁、分档配额放水、应急拉水双签与旱警复核解除中文演示数据。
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

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%d", p.ID)
			baseUID := uint(9830) + p.ID*10
			idx := i % 2

			// 1. 常态水源（水位高于死水位 + 3.0m）
			sNormal := DroughtSource{}
			if err := tx.Unscoped().
				Where("source_code = ?", "HD-SRC-"+tag+"-01").
				Attrs(DroughtSource{
					PlantID:        p.ID,
					SourceCode:     "HD-SRC-" + tag + "-01",
					SourceName:     []string{"青龙湖饮用水源水库", "清溪河主供水水库"}[idx],
					DeadLevelM:     120.0,
					CurrentLevelM:  127.8,
					AvailableWanM3: 485.6,
					DroughtGrade:   GradeNormal,
				}).
				FirstOrCreate(&sNormal).Error; err != nil {
				return err
			}

			// 2. 黄色抗旱水源（死水位 + 1.0m < 水位 <= 死水位 + 3.0m）
			sYellow := DroughtSource{}
			if err := tx.Unscoped().
				Where("source_code = ?", "HD-SRC-"+tag+"-02").
				Attrs(DroughtSource{
					PlantID:        p.ID,
					SourceCode:     "HD-SRC-" + tag + "-02",
					SourceName:     []string{"翠屏山灌区调蓄水库", "南岭灌区骨干水库"}[idx],
					DeadLevelM:     95.0,
					CurrentLevelM:  97.2,
					AvailableWanM3: 92.4,
					DroughtGrade:   GradeYellowDrought,
				}).
				FirstOrCreate(&sYellow).Error; err != nil {
				return err
			}

			// 3. 红色特旱锁工业水源（水位 <= 死水位 + 1.0m）
			sRed := DroughtSource{}
			if err := tx.Unscoped().
				Where("source_code = ?", "HD-SRC-"+tag+"-03").
				Attrs(DroughtSource{
					PlantID:        p.ID,
					SourceCode:     "HD-SRC-" + tag + "-03",
					SourceName:     []string{"凤鸣岭应急备用水库", "石门冲山区保供水库"}[idx],
					DeadLevelM:     142.0,
					CurrentLevelM:  142.6,
					AvailableWanM3: 24.5,
					DroughtGrade:   GradeRedLockIndustry,
				}).
				FirstOrCreate(&sRed).Error; err != nil {
				return err
			}

			// 分档配额核销放水记录：常态工业、黄色农业、红色特旱仅保供城乡生活
			allocInd := WaterQuotaAlloc{}
			if err := tx.Unscoped().
				Where("alloc_no = ?", "HD-ALC-"+tag+"-01").
				Attrs(WaterQuotaAlloc{
					PlantID:        p.ID,
					SourceID:       sNormal.ID,
					AllocNo:        "HD-ALC-" + tag + "-01",
					UseCategory:    UseCategoryIndustry,
					RequestWanM3:   18.5,
					AllocatedAt:    timePtr(now.Add(-36 * time.Hour)),
					Operator:       "调度值班长陈凯",
					OperatorUserID: baseUID + 1,
					Status:         StatusAllocDone,
				}).
				FirstOrCreate(&allocInd).Error; err != nil {
				return err
			}

			allocAgri := WaterQuotaAlloc{}
			if err := tx.Unscoped().
				Where("alloc_no = ?", "HD-ALC-"+tag+"-02").
				Attrs(WaterQuotaAlloc{
					PlantID:        p.ID,
					SourceID:       sYellow.ID,
					AllocNo:        "HD-ALC-" + tag + "-02",
					UseCategory:    UseCategoryAgriculture,
					RequestWanM3:   12.0,
					AllocatedAt:    timePtr(now.Add(-18 * time.Hour)),
					Operator:       "水资源科专员李娜",
					OperatorUserID: baseUID + 2,
					Status:         StatusAllocDone,
				}).
				FirstOrCreate(&allocAgri).Error; err != nil {
				return err
			}

			allocDom := WaterQuotaAlloc{}
			if err := tx.Unscoped().
				Where("alloc_no = ?", "HD-ALC-"+tag+"-03").
				Attrs(WaterQuotaAlloc{
					PlantID:        p.ID,
					SourceID:       sRed.ID,
					AllocNo:        "HD-ALC-" + tag + "-03",
					UseCategory:    UseCategoryDomestic,
					RequestWanM3:   4.2,
					AllocatedAt:    timePtr(now.Add(-6 * time.Hour)),
					Operator:       "抗旱保供调度员周明",
					OperatorUserID: baseUID + 3,
					Status:         StatusAllocDone,
				}).
				FirstOrCreate(&allocDom).Error; err != nil {
				return err
			}

			// 应急拉水车队派遣单：黄色抗旱水源历史已完成送水，红色特旱水源待双签派遣
			tankerDone := DroughtTankerOrder{}
			if err := tx.Unscoped().
				Where("order_no = ?", "HD-TNK-"+tag+"-01").
				Attrs(DroughtTankerOrder{
					PlantID:        p.ID,
					SourceID:       sYellow.ID,
					OrderNo:        "HD-TNK-" + tag + "-01",
					TargetTown:     []string{"白沙镇高坪村集中供水点", "东山乡石桥片区饮水点"}[idx],
					TruckCount:     6,
					VolumeM3:       120.0,
					Proposer:       "应急供水队长赵磊",
					ProposerUserID: baseUID + 4,
					Approver:       "抗旱指挥部副总工林静",
					ApproverUserID: baseUID + 5,
					Status:         StatusTankerDone,
					ApprovedAt:     timePtr(now.Add(-20 * time.Hour)),
				}).
				FirstOrCreate(&tankerDone).Error; err != nil {
				return err
			}

			tankerPending := DroughtTankerOrder{}
			if err := tx.Unscoped().
				Where("order_no = ?", "HD-TNK-"+tag+"-02").
				Attrs(DroughtTankerOrder{
					PlantID:        p.ID,
					SourceID:       sRed.ID,
					OrderNo:        "HD-TNK-" + tag + "-02",
					TargetTown:     []string{"青云乡高山自然村保供点", "龙泉镇西坡饮水困难片区"}[idx],
					TruckCount:     8,
					VolumeM3:       160.0,
					Proposer:       "应急供水队长赵磊",
					ProposerUserID: baseUID + 4,
					Status:         StatusTankerPending,
				}).
				FirstOrCreate(&tankerPending).Error; err != nil {
				return err
			}

			// 旱情解除复核申请：黄色抗旱水源（无待派遣拉水单且观测水位超过死水位 + 3.0m）待双签解警；常态水源历史已解警
			liftPending := DroughtLiftReq{}
			if err := tx.Unscoped().
				Where("lift_no = ?", "HD-LFT-"+tag+"-01").
				Attrs(DroughtLiftReq{
					PlantID:         p.ID,
					SourceID:        sYellow.ID,
					LiftNo:          "HD-LFT-" + tag + "-01",
					ObservedLevelM:  99.4,
					ReplenishNote:   "上游跨流域应急补水及降雨入库合计回升 2.2m，现测水位 99.4m 已高于死水位以上 3.0m 安全线，应急拉水任务均已闭环",
					ObservedAt:      timePtr(now.Add(-2 * time.Hour)),
					Applicant:       "水文观测工程师吴敏",
					ApplicantUserID: baseUID + 6,
					Status:          StatusLiftPending,
				}).
				FirstOrCreate(&liftPending).Error; err != nil {
				return err
			}

			liftApproved := DroughtLiftReq{}
			if err := tx.Unscoped().
				Where("lift_no = ?", "HD-LFT-"+tag+"-02").
				Attrs(DroughtLiftReq{
					PlantID:         p.ID,
					SourceID:        sNormal.ID,
					LiftNo:          "HD-LFT-" + tag + "-02",
					ObservedLevelM:  127.8,
					ReplenishNote:   "汛前蓄水补库完成，实测水位稳定恢复至 127.8m，经抗旱会商双签解除预警",
					ObservedAt:      timePtr(now.Add(-72 * time.Hour)),
					Applicant:       "水文观测工程师吴敏",
					ApplicantUserID: baseUID + 6,
					Approver:        "抗旱指挥部副总工林静",
					ApproverUserID:  baseUID + 5,
					Status:          StatusLiftApproved,
					ApprovedAt:      timePtr(now.Add(-70 * time.Hour)),
				}).
				FirstOrCreate(&liftApproved).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
