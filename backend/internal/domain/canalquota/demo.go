package canalquota

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 在单一事务内幂等写入数字灌区干支渠定额核销、超流红牌锁闸解闸与节水回购补贴中文演示数据。
// 所有全局唯一单号均编入水厂 p.ID 并按唯一键 Unscoped 查重，确保跨水厂零冲突且多次执行完全幂等。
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
	year := now.Year()
	if !validYear(year) {
		year = 2026
	}

	normalCanalNames := []string{"东干渠一分干灌区", "北干渠清泉骨干支渠"}
	lockedCanalNames := []string{"西干渠红旗高灌支渠", "南岭干渠跃进支渠"}
	exhaustCanalNames := []string{"南坡高扬程节水支渠", "丘陵滴灌示范支渠"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			pidTag := fmt.Sprintf("P%d", p.ID)
			uidBase := uint(9860 + i*20)

			// 1. 正常配水干渠：含正常放水核销、已核销发放节水补贴与待审批节水补贴
			normalCode := fmt.Sprintf("CQ-CNL-%s-01", pidTag)
			var qNormal CanalQuota
			if err := tx.Unscoped().
				Where("canal_code = ?", normalCode).
				Attrs(CanalQuota{
					PlantID:          p.ID,
					CanalCode:        normalCode,
					CanalName:        normalCanalNames[i%len(normalCanalNames)],
					Year:             year,
					AnnualQuotaWanM3: 180.0,
					UsedWanM3:        36.5,
					RemainingWanM3:   123.5,
					MaxFlowM3s:       12.5,
					Status:           QuotaStatusNormal,
					Creator:          "灌区配水专员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&qNormal).Error; err != nil {
				return err
			}

			relNormalNo := fmt.Sprintf("CQ-REL-%s-01", pidTag)
			var relNormal GateReleaseLog
			if err := tx.Unscoped().
				Where("release_no = ?", relNormalNo).
				Attrs(GateReleaseLog{
					PlantID:        p.ID,
					QuotaID:        qNormal.ID,
					ReleaseNo:      relNormalNo,
					FlowM3s:        8.6,
					VolumeWanM3:    36.5,
					OverFlow:       false,
					Remark:         "春灌首轮按定额平稳开闸放水，过流流量低于安全上限。",
					ReleasedAt:     timePtr(now.Add(-48 * time.Hour)),
					Operator:       "渠首闸门员周明",
					OperatorUserID: uidBase + 2,
				}).
				FirstOrCreate(&relNormal).Error; err != nil {
				return err
			}

			rebatePaidNo := fmt.Sprintf("CQ-RBT-%s-01", pidTag)
			rebatePaidVoucher := fmt.Sprintf("BV-CQ-%s-01", pidTag)
			var rebatePaid SavingRebateOrder
			if err := tx.Unscoped().
				Where("rebate_no = ? OR bank_voucher = ?", rebatePaidNo, rebatePaidVoucher).
				Attrs(SavingRebateOrder{
					PlantID:        p.ID,
					QuotaID:        qNormal.ID,
					RebateNo:       rebatePaidNo,
					BankVoucher:    rebatePaidVoucher,
					SavedWanM3:     20.0,
					UnitYuanPerWan: 1500.0,
					RebateYuan:     30000.0,
					Remark:         "渠道防渗衬砌后节余定额水权回购精准补贴，已双签核销扣减剩余可回购水量。",
					Status:         RebateStatusPaid,
					Creator:        "节水核算员林静",
					CreatorUserID:  uidBase + 3,
					Approver:       "灌区管理处总工孙海涛",
					ApproverUserID: uidBase + 4,
					ApprovedAt:     timePtr(now.Add(-24 * time.Hour)),
					ReviewNote:     "核对银行回单及节余水权台账无误，准予发放。",
				}).
				FirstOrCreate(&rebatePaid).Error; err != nil {
				return err
			}

			rebatePendingNo := fmt.Sprintf("CQ-RBT-%s-02", pidTag)
			rebatePendingVoucher := fmt.Sprintf("BV-CQ-%s-02", pidTag)
			var rebatePending SavingRebateOrder
			if err := tx.Unscoped().
				Where("rebate_no = ? OR bank_voucher = ?", rebatePendingNo, rebatePendingVoucher).
				Attrs(SavingRebateOrder{
					PlantID:        p.ID,
					QuotaID:        qNormal.ID,
					RebateNo:       rebatePendingNo,
					BankVoucher:    rebatePendingVoucher,
					SavedWanM3:     15.0,
					UnitYuanPerWan: 1500.0,
					RebateYuan:     22500.0,
					Remark:         "高效滴灌改造节水指标回购补贴申请，待异人双签核销发放。",
					Status:         RebateStatusPending,
					Creator:        "节水核算员林静",
					CreatorUserID:  uidBase + 3,
				}).
				FirstOrCreate(&rebatePending).Error; err != nil {
				return err
			}

			// 2. 超流红牌锁闸支渠：含正常放水 + 超流红牌落库记录 + 待审批三方解闸单
			lockAt := now.Add(-6 * time.Hour)
			lockedCode := fmt.Sprintf("CQ-CNL-%s-02", pidTag)
			var qLocked CanalQuota
			if err := tx.Unscoped().
				Where("canal_code = ?", lockedCode).
				Attrs(CanalQuota{
					PlantID:          p.ID,
					CanalCode:        lockedCode,
					CanalName:        lockedCanalNames[i%len(lockedCanalNames)],
					Year:             year,
					AnnualQuotaWanM3: 120.0,
					UsedWanM3:        24.0,
					RemainingWanM3:   96.0,
					MaxFlowM3s:       6.5,
					Status:           QuotaStatusRedLocked,
					LastLockAt:       timePtr(lockAt),
					LastLocker:       "渠首闸门员周明",
					LastLockerUserID: uidBase + 2,
					Creator:          "灌区配水专员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&qLocked).Error; err != nil {
				return err
			}

			relPreNo := fmt.Sprintf("CQ-REL-%s-02", pidTag)
			var relPre GateReleaseLog
			if err := tx.Unscoped().
				Where("release_no = ?", relPreNo).
				Attrs(GateReleaseLog{
					PlantID:        p.ID,
					QuotaID:        qLocked.ID,
					ReleaseNo:      relPreNo,
					FlowM3s:        5.2,
					VolumeWanM3:    24.0,
					OverFlow:       false,
					Remark:         "轮灌前期合规放水核销。",
					ReleasedAt:     timePtr(now.Add(-30 * time.Hour)),
					Operator:       "渠首闸门员周明",
					OperatorUserID: uidBase + 2,
				}).
				FirstOrCreate(&relPre).Error; err != nil {
				return err
			}

			relOverNo := fmt.Sprintf("CQ-REL-%s-03", pidTag)
			var relOver GateReleaseLog
			if err := tx.Unscoped().
				Where("release_no = ?", relOverNo).
				Attrs(GateReleaseLog{
					PlantID:        p.ID,
					QuotaID:        qLocked.ID,
					ReleaseNo:      relOverNo,
					FlowM3s:        8.4,
					VolumeWanM3:    6.2,
					OverFlow:       true,
					Remark:         "渠首实测流量 8.40 m³/s 突破安全上限 6.50 m³/s，自动触发超流红牌锁闸。",
					ReleasedAt:     timePtr(lockAt),
					Operator:       "渠首闸门员周明",
					OperatorUserID: uidBase + 2,
				}).
				FirstOrCreate(&relOver).Error; err != nil {
				return err
			}

			if qLocked.LastLockID == 0 {
				if err := tx.Model(&CanalQuota{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", qLocked.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id":        relOver.ID,
						"last_lock_at":        timePtr(lockAt),
						"last_locker":         relOver.Operator,
						"last_locker_user_id": relOver.OperatorUserID,
					}).Error; err != nil {
					return err
				}
			}

			unlockPendingNo := fmt.Sprintf("CQ-UNL-%s-01", pidTag)
			var unlockPending GateUnlockReq
			if err := tx.Unscoped().
				Where("req_no = ?", unlockPendingNo).
				Attrs(GateUnlockReq{
					PlantID:       p.ID,
					QuotaID:       qLocked.ID,
					ReqNo:         unlockPendingNo,
					CheckNote:     "已完成渠首启闭机限位标定、渠道护坡巡检与上游水位联调，具备恢复配水条件，申请三方异人双签解闸。",
					Status:        UnlockStatusPending,
					Creator:       "灌区巡检长赵磊",
					CreatorUserID: uidBase + 5,
				}).
				FirstOrCreate(&unlockPending).Error; err != nil {
				return err
			}

			// 3. 定额耗尽支渠：年度配水指标已全额核销归零
			exhaustCode := fmt.Sprintf("CQ-CNL-%s-03", pidTag)
			var qExhaust CanalQuota
			if err := tx.Unscoped().
				Where("canal_code = ?", exhaustCode).
				Attrs(CanalQuota{
					PlantID:          p.ID,
					CanalCode:        exhaustCode,
					CanalName:        exhaustCanalNames[i%len(exhaustCanalNames)],
					Year:             year,
					AnnualQuotaWanM3: 45.0,
					UsedWanM3:        45.0,
					RemainingWanM3:   0,
					MaxFlowM3s:       4.0,
					Status:           QuotaStatusExhausted,
					Creator:          "灌区配水专员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&qExhaust).Error; err != nil {
				return err
			}

			relExhaustNo := fmt.Sprintf("CQ-REL-%s-04", pidTag)
			var relExhaust GateReleaseLog
			if err := tx.Unscoped().
				Where("release_no = ?", relExhaustNo).
				Attrs(GateReleaseLog{
					PlantID:        p.ID,
					QuotaID:        qExhaust.ID,
					ReleaseNo:      relExhaustNo,
					FlowM3s:        3.6,
					VolumeWanM3:    45.0,
					OverFlow:       false,
					Remark:         "年度末轮灌溉定额全额核销完毕，渠段自动转入定额耗尽状态。",
					ReleasedAt:     timePtr(now.Add(-72 * time.Hour)),
					Operator:       "渠首闸门员周明",
					OperatorUserID: uidBase + 2,
				}).
				FirstOrCreate(&relExhaust).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
