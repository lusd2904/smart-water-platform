package rainoutfall

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入入河排污口/雨水排口晴天异常红牌、溯源封堵与复测销号中文演示数据。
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
	normalPatrolAt := now.Add(-36 * time.Hour)
	lockAt1 := now.Add(-18 * time.Hour)
	blockVerifiedAt := now.Add(-10 * time.Hour)
	retestAt := now.Add(-3 * time.Hour)
	lockAt2 := now.Add(-8 * time.Hour)

	riverNames := []string{"清溪河东岸干流段", "南浦河生态景观段", "滨江排涝主河道"}
	sourceUnits := []string{"兴旺餐饮街区雨污混接点", "城西汽修工业园偷排支管"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			pidTag := fmt.Sprintf("P%d", p.ID)
			baseUID := uint(9850 + int(p.ID)*20)
			riverA := riverNames[i%len(riverNames)]
			riverB := riverNames[(i+1)%len(riverNames)]
			riverC := riverNames[(i+2)%len(riverNames)]
			srcA := sourceUnits[i%len(sourceUnits)]
			srcB := sourceUnits[(i+1)%len(sourceUnits)]

			// 1. 正常受控雨水排口
			ofNormalNo := "RO-OF-" + pidTag + "-01"
			ofNormal := RiverOutfall{}
			if err := tx.Unscoped().
				Where("outfall_no = ?", ofNormalNo).
				Attrs(RiverOutfall{
					PlantID:       p.ID,
					OutfallNo:     ofNormalNo,
					RiverName:     riverA,
					OutfallType:   OutfallTypeRain,
					MaxCodMgL:     40.0,
					MaxNh3nMgL:    2.0,
					Status:        StatusOutfallNormal,
					Creator:       "排口建档员林志远",
					CreatorUserID: baseUID + 1,
				}).
				FirstOrCreate(&ofNormal).Error; err != nil {
				return err
			}

			// 2. 封堵整治中雨水排口（红牌锁定 -> 封堵工单已验收闭环 -> 晴天达标复测 -> 待第三人双签核准销号）
			ofBlockNo := "RO-OF-" + pidTag + "-02"
			ofBlock := RiverOutfall{}
			if err := tx.Unscoped().
				Where("outfall_no = ?", ofBlockNo).
				Attrs(RiverOutfall{
					PlantID:          p.ID,
					OutfallNo:        ofBlockNo,
					RiverName:        riverB,
					OutfallType:      OutfallTypeRain,
					MaxCodMgL:        40.0,
					MaxNh3nMgL:       2.0,
					Status:           StatusOutfallBlocking,
					LastLockAt:       timePtr(lockAt1),
					LastLocker:       "河道巡测员陈建国",
					LastLockerUserID: baseUID + 2,
					Creator:          "排口建档员林志远",
					CreatorUserID:    baseUID + 1,
				}).
				FirstOrCreate(&ofBlock).Error; err != nil {
				return err
			}

			// 3. 晴天异常红牌合流溢流口（含施工封堵中工单）
			ofRedNo := "RO-OF-" + pidTag + "-03"
			ofRed := RiverOutfall{}
			if err := tx.Unscoped().
				Where("outfall_no = ?", ofRedNo).
				Attrs(RiverOutfall{
					PlantID:          p.ID,
					OutfallNo:        ofRedNo,
					RiverName:        riverC,
					OutfallType:      OutfallTypeCSO,
					MaxCodMgL:        50.0,
					MaxNh3nMgL:       5.0,
					Status:           StatusOutfallRed,
					LastLockAt:       timePtr(lockAt2),
					LastLocker:       "河道巡测员周海燕",
					LastLockerUserID: baseUID + 3,
					Creator:          "排口建档员林志远",
					CreatorUserID:    baseUID + 1,
				}).
				FirstOrCreate(&ofRed).Error; err != nil {
				return err
			}

			// 巡测 1：正常排口晴天无流达标
			pt1No := "RO-PT-" + pidTag + "-01"
			pt1 := OutfallPatrol{}
			if err := tx.Unscoped().
				Where("patrol_no = ?", pt1No).
				Attrs(OutfallPatrol{
					PlantID:         p.ID,
					OutfallID:       ofNormal.ID,
					PatrolNo:        pt1No,
					Weather:         WeatherDry,
					IsFlowing:       false,
					CodMgL:          18.5,
					Nh3nMgL:         0.65,
					Abnormal:        false,
					PatrolledAt:     timePtr(normalPatrolAt),
					Inspector:       "河道巡测员陈建国",
					InspectorUserID: baseUID + 2,
				}).
				FirstOrCreate(&pt1).Error; err != nil {
				return err
			}

			// 巡测 2：排口 2 晴天流水+COD超标触发红牌
			pt2No := "RO-PT-" + pidTag + "-02"
			pt2 := OutfallPatrol{}
			if err := tx.Unscoped().
				Where("patrol_no = ?", pt2No).
				Attrs(OutfallPatrol{
					PlantID:         p.ID,
					OutfallID:       ofBlock.ID,
					PatrolNo:        pt2No,
					Weather:         WeatherDry,
					IsFlowing:       true,
					CodMgL:          112.4,
					Nh3nMgL:         6.8,
					Abnormal:        true,
					PatrolledAt:     timePtr(lockAt1),
					Inspector:       "河道巡测员陈建国",
					InspectorUserID: baseUID + 2,
				}).
				FirstOrCreate(&pt2).Error; err != nil {
				return err
			}
			if ofBlock.LastLockID == 0 {
				if err := tx.Unscoped().Model(&RiverOutfall{}).
					Where("id = ? AND last_lock_id = 0", ofBlock.ID).
					Updates(map[string]any{
						"last_lock_id":        pt2.ID,
						"last_lock_at":        lockAt1,
						"last_locker":         pt2.Inspector,
						"last_locker_user_id": pt2.InspectorUserID,
					}).Error; err != nil {
					return err
				}
			}

			// 巡测 3：排口 2 封堵验收后的晴天达标复测
			pt3No := "RO-PT-" + pidTag + "-03"
			pt3 := OutfallPatrol{}
			if err := tx.Unscoped().
				Where("patrol_no = ?", pt3No).
				Attrs(OutfallPatrol{
					PlantID:         p.ID,
					OutfallID:       ofBlock.ID,
					PatrolNo:        pt3No,
					Weather:         WeatherDry,
					IsFlowing:       false,
					CodMgL:          22.0,
					Nh3nMgL:         0.85,
					Abnormal:        false,
					PatrolledAt:     timePtr(retestAt),
					Inspector:       "水质快检复测员孙晓峰",
					InspectorUserID: baseUID + 4,
				}).
				FirstOrCreate(&pt3).Error; err != nil {
				return err
			}

			// 巡测 4：排口 3 合流溢流口氨氮超标红牌
			pt4No := "RO-PT-" + pidTag + "-04"
			pt4 := OutfallPatrol{}
			if err := tx.Unscoped().
				Where("patrol_no = ?", pt4No).
				Attrs(OutfallPatrol{
					PlantID:         p.ID,
					OutfallID:       ofRed.ID,
					PatrolNo:        pt4No,
					Weather:         WeatherDry,
					IsFlowing:       true,
					CodMgL:          68.5,
					Nh3nMgL:         9.4,
					Abnormal:        true,
					PatrolledAt:     timePtr(lockAt2),
					Inspector:       "河道巡测员周海燕",
					InspectorUserID: baseUID + 3,
				}).
				FirstOrCreate(&pt4).Error; err != nil {
				return err
			}
			if ofRed.LastLockID == 0 {
				if err := tx.Unscoped().Model(&RiverOutfall{}).
					Where("id = ? AND last_lock_id = 0", ofRed.ID).
					Updates(map[string]any{
						"last_lock_id":        pt4.ID,
						"last_lock_at":        lockAt2,
						"last_locker":         pt4.Inspector,
						"last_locker_user_id": pt4.InspectorUserID,
					}).Error; err != nil {
					return err
				}
			}

			// 封堵工单 1：排口 2 已验收闭环工单（晚于红牌锁定基线）
			bk1No := "RO-BK-" + pidTag + "-01"
			bk1 := OutfallBlockOrder{}
			if err := tx.Unscoped().
				Where("block_no = ?", bk1No).
				Attrs(OutfallBlockOrder{
					PlantID:        p.ID,
					OutfallID:      ofBlock.ID,
					BlockNo:        bk1No,
					SourceUnit:     srcA,
					BlockMethod:    BlockMethodRewire,
					CostYuan:       18600.0,
					Status:         StatusBlockVerified,
					Creator:        "溯源抢修队长赵明",
					CreatorUserID:  baseUID + 5,
					Verifier:       "管网工程验收员何芳",
					VerifierUserID: baseUID + 6,
					VerifiedAt:     timePtr(blockVerifiedAt),
				}).
				FirstOrCreate(&bk1).Error; err != nil {
				return err
			}

			// 封堵工单 2：排口 3 施工封堵中工单
			bk2No := "RO-BK-" + pidTag + "-02"
			bk2 := OutfallBlockOrder{}
			if err := tx.Unscoped().
				Where("block_no = ?", bk2No).
				Attrs(OutfallBlockOrder{
					PlantID:       p.ID,
					OutfallID:     ofRed.ID,
					BlockNo:       bk2No,
					SourceUnit:    srcB,
					BlockMethod:   BlockMethodAirbag,
					CostYuan:      6200.0,
					Status:        StatusBlockInProgress,
					Creator:       "溯源抢修队长赵明",
					CreatorUserID: baseUID + 5,
				}).
				FirstOrCreate(&bk2).Error; err != nil {
				return err
			}

			// 销号单：排口 2 待审批销号单（关联锁定后晴天达标复测，等待第三人双签核准）
			clrNo := "RO-CLR-" + pidTag + "-01"
			clr := OutfallClearReq{}
			if err := tx.Unscoped().
				Where("req_no = ?", clrNo).
				Attrs(OutfallClearReq{
					PlantID:        p.ID,
					OutfallID:      ofBlock.ID,
					ReqNo:          clrNo,
					RetestPatrolID: pt3.ID,
					Status:         StatusClearPending,
					Creator:        "排口整治专员吴桐",
					CreatorUserID:  baseUID + 7,
				}).
				FirstOrCreate(&clr).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
