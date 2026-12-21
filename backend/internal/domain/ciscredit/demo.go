package ciscredit

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }
func strPtr(s string) *string        { return &s }

// PolishDemoData 幂等写入供水欠费催缴、保供禁停红线锁、停水令双签与缴费复水中文演示数据。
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
	sentFirst := now.Add(-120 * time.Hour)
	sentSecond := now.Add(-48 * time.Hour)
	shutApprovedAt := now.Add(-24 * time.Hour)

	hospitals := []string{"市第一人民医院（急诊供水总表）", "市中心妇幼保健院（住院部总表）"}
	commercials := []string{"金鼎餐饮广场商业综合体", "鸿运汽车美容洗车连锁店"}
	residents := []string{"碧水苑小区3栋2单元801室", "翠湖雅居6栋1单元1202室"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			// 1. 医院保供户（IsLifeline 强制为 true，用于演示禁停红线硬拦截）
			hospAccNo := "CC-HOSP-" + tag + "-01"
			var hospAcc ArrearsAccount
			if err := tx.Unscoped().
				Where("account_no = ?", hospAccNo).
				Attrs(ArrearsAccount{
					PlantID:      p.ID,
					AccountNo:    hospAccNo,
					CustomerName: hospitals[i%len(hospitals)],
					CustomerType: CustomerTypeLifeline,
					IsLifeline:   true,
					ArrearsYuan:  28650.00,
					LateFeeYuan:  1420.50,
					OverdueDays:  45,
					NoticeCount:  2,
					Status:       AccountStatusArrears,
				}).FirstOrCreate(&hospAcc).Error; err != nil {
				return err
			}

			hospNoticeNo := "CC-NT-" + tag + "-01"
			var hospNotice DunningNotice
			if err := tx.Unscoped().
				Where("notice_no = ?", hospNoticeNo).
				Attrs(DunningNotice{
					PlantID:        p.ID,
					AccountID:      hospAcc.ID,
					NoticeNo:       hospNoticeNo,
					Channel:        ChannelRegistered,
					SentAt:         timePtr(sentFirst),
					Operator:       "营业催收专员林峰",
					OperatorUserID: uint(8101 + i*10),
				}).FirstOrCreate(&hospNotice).Error; err != nil {
				return err
			}

			// 2. 满次催缴待停水工商户（满2次催缴、逾期38天，含待双签停水令与待双签违约金减免单）
			commAccNo := "CC-BIZ-" + tag + "-02"
			var commAcc ArrearsAccount
			if err := tx.Unscoped().
				Where("account_no = ?", commAccNo).
				Attrs(ArrearsAccount{
					PlantID:      p.ID,
					AccountNo:    commAccNo,
					CustomerName: commercials[i%len(commercials)],
					CustomerType: CustomerTypeCommercial,
					IsLifeline:   false,
					ArrearsYuan:  16800.00,
					LateFeeYuan:  840.00,
					OverdueDays:  38,
					NoticeCount:  2,
					Status:       AccountStatusArrears,
				}).FirstOrCreate(&commAcc).Error; err != nil {
				return err
			}

			commNotice1No := "CC-NT-" + tag + "-02"
			var commNotice1 DunningNotice
			if err := tx.Unscoped().
				Where("notice_no = ?", commNotice1No).
				Attrs(DunningNotice{
					PlantID:        p.ID,
					AccountID:      commAcc.ID,
					NoticeNo:       commNotice1No,
					Channel:        ChannelSMS,
					SentAt:         timePtr(sentFirst),
					Operator:       "营业催收专员林峰",
					OperatorUserID: uint(8101 + i*10),
				}).FirstOrCreate(&commNotice1).Error; err != nil {
				return err
			}

			commNotice2No := "CC-NT-" + tag + "-03"
			var commNotice2 DunningNotice
			if err := tx.Unscoped().
				Where("notice_no = ?", commNotice2No).
				Attrs(DunningNotice{
					PlantID:        p.ID,
					AccountID:      commAcc.ID,
					NoticeNo:       commNotice2No,
					Channel:        ChannelDoorToDoor,
					SentAt:         timePtr(sentSecond),
					Operator:       "片区抄表员周强",
					OperatorUserID: uint(8102 + i*10),
				}).FirstOrCreate(&commNotice2).Error; err != nil {
				return err
			}

			pendingOrderNo := "CC-SO-" + tag + "-01"
			var pendingOrder ShutoffOrder
			if err := tx.Unscoped().
				Where("order_no = ?", pendingOrderNo).
				Attrs(ShutoffOrder{
					PlantID:        p.ID,
					AccountID:      commAcc.ID,
					OrderNo:        pendingOrderNo,
					Reason:         "已连续两次正式催缴且逾期满38天仍未结清工商水费，提请双签执行停水",
					Proposer:       "营业催收专员林峰",
					ProposerUserID: uint(8101 + i*10),
					Status:         ShutoffStatusPending,
				}).FirstOrCreate(&pendingOrder).Error; err != nil {
				return err
			}

			waiveNo := "CC-WV-" + tag + "-01"
			var waiveRec FeeWaiverRestore
			if err := tx.Unscoped().
				Where("record_no = ?", waiveNo).
				Attrs(FeeWaiverRestore{
					PlantID:        p.ID,
					AccountID:      commAcc.ID,
					RecordNo:       waiveNo,
					ActionType:     ActionTypeWaive,
					WaiveYuan:      240.00,
					PaidYuan:       0,
					BankReceiptNo:  nil,
					Proposer:       "客服受理员沈静",
					ProposerUserID: uint(8103 + i*10),
					Status:         WaiverStatusPending,
				}).FirstOrCreate(&waiveRec).Error; err != nil {
				return err
			}

			// 3. 已停水待复水户（已执行停水令 + 待双签足额缴费复水申请单）
			shutAccNo := "CC-RES-" + tag + "-03"
			var shutAcc ArrearsAccount
			if err := tx.Unscoped().
				Where("account_no = ?", shutAccNo).
				Attrs(ArrearsAccount{
					PlantID:      p.ID,
					AccountNo:    shutAccNo,
					CustomerName: residents[i%len(residents)],
					CustomerType: CustomerTypeResident,
					IsLifeline:   false,
					ArrearsYuan:  1260.00,
					LateFeeYuan:  63.00,
					OverdueDays:  52,
					NoticeCount:  2,
					Status:       AccountStatusShutoff,
				}).FirstOrCreate(&shutAcc).Error; err != nil {
				return err
			}

			execOrderNo := "CC-SO-" + tag + "-02"
			var execOrder ShutoffOrder
			if err := tx.Unscoped().
				Where("order_no = ?", execOrderNo).
				Attrs(ShutoffOrder{
					PlantID:        p.ID,
					AccountID:      shutAcc.ID,
					OrderNo:        execOrderNo,
					Reason:         "居民户逾期52天经短信及上门送达两次催缴未果，已双签批准关阀停水",
					Proposer:       "营业催收专员林峰",
					ProposerUserID: uint(8101 + i*10),
					Approver:       "营业所长陈海涛",
					ApproverUserID: uint(8104 + i*10),
					Status:         ShutoffStatusExecuted,
					ApprovedAt:     timePtr(shutApprovedAt),
				}).FirstOrCreate(&execOrder).Error; err != nil {
				return err
			}

			restoreNo := "CC-RS-" + tag + "-02"
			var restoreRec FeeWaiverRestore
			if err := tx.Unscoped().
				Where("record_no = ?", restoreNo).
				Attrs(FeeWaiverRestore{
					PlantID:        p.ID,
					AccountID:      shutAcc.ID,
					RecordNo:       restoreNo,
					ActionType:     ActionTypeRestore,
					WaiveYuan:      0,
					PaidYuan:       1323.00,
					BankReceiptNo:  strPtr(fmt.Sprintf("BNK-T81-2026-%s-001", tag)),
					Proposer:       "财务出纳王芳",
					ProposerUserID: uint(8105 + i*10),
					Status:         WaiverStatusPending,
				}).FirstOrCreate(&restoreRec).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
