package eamwarranty

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入水厂大型机电设备质保期锁赔、故障扣减质保金与期满双签解付演示数据。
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

		now := time.Now().UTC()
		inWarrantyStart := now.AddDate(0, -8, 0)
		inWarrantyExpire := now.AddDate(0, 4, 0)
		defectReportAt := now.Add(-72 * time.Hour)

		expiredStart := now.AddDate(-1, -2, 0)
		expiredEnd := now.AddDate(0, -1, 0)
		closedReportAt := now.AddDate(0, -5, 0)
		closedVerifyAt := now.AddDate(0, -4, -20)
		approvedDeductAt := now.AddDate(0, -4, -15)

		equipLocked := []string{"高压变频离心送水泵组（250kW）", "磁悬浮离心鼓风机组（185kW）"}
		vendorLocked := []string{"凯泉水泵机电制造有限公司", "天瑞流体动力装备有限公司"}
		equipExpired := []string{"全自动隔膜板框压滤成套机组", "高频电解次氯酸钠发生器成套装置"}
		vendorExpired := []string{"景津环保压滤装备股份有限公司", "蓝清消毒成套设备有限公司"}

		for i, p := range plants {
			// 1. 质保期内存在未闭环故障与待核定扣款的锁付合同
			lockedNo := fmt.Sprintf("EW-CON-P%d-01", p.ID)
			lockedContract := WarrantyContract{}
			if err := tx.Unscoped().Where("contract_no = ?", lockedNo).
				Attrs(WarrantyContract{
					ContractNo:    lockedNo,
					PlantID:       p.ID,
					EquipName:     equipLocked[i],
					VendorName:    vendorLocked[i],
					ContractYuan:  2400000,
					RetentionYuan: 120000,
					DeductedYuan:  0,
					RemainingYuan: 120000,
					StartAt:       &inWarrantyStart,
					ExpireAt:      &inWarrantyExpire,
					Status:        ContractStatusLocked,
					Creator:       "设备专工陈凯",
					CreatorUserID: 9841 + uint(i),
				}).FirstOrCreate(&lockedContract).Error; err != nil {
				return err
			}

			defect1No := fmt.Sprintf("EW-DEF-P%d-01", p.ID)
			defect1 := WarrantyDefect{}
			if err := tx.Unscoped().Where("defect_no = ?", defect1No).
				Attrs(WarrantyDefect{
					DefectNo:       defect1No,
					ContractID:     lockedContract.ID,
					PlantID:        p.ID,
					Severity:       SeverityMajor,
					FaultDesc:      "主轴机械密封端面渗漏且驱动端轴承温升超限，已通知厂商更换总成。",
					ReportedAt:     &defectReportAt,
					Status:         DefectStatusFixed,
					Reporter:       "机电班长周航",
					ReporterUserID: 9851 + uint(i),
				}).FirstOrCreate(&defect1).Error; err != nil {
				return err
			}

			deduct1No := fmt.Sprintf("EW-DED-P%d-01", p.ID)
			deduct1 := BondDeduction{}
			if err := tx.Unscoped().Where("deduct_no = ?", deduct1No).
				Attrs(BondDeduction{
					DeductNo:      deduct1No,
					ContractID:    lockedContract.ID,
					DefectID:      defect1.ID,
					PlantID:       p.ID,
					AmountYuan:    15000,
					Reason:        "厂商超 48 小时未到场处置，水厂委托第三方紧急代修及备件费用扣减质保金。",
					Status:        DeductStatusPending,
					Creator:       "机电班长周航",
					CreatorUserID: 9851 + uint(i),
				}).FirstOrCreate(&deduct1).Error; err != nil {
				return err
			}

			// 2. 质保期已届满、故障已闭环、违约扣款已核定的待双签解付合同
			expiredNo := fmt.Sprintf("EW-CON-P%d-02", p.ID)
			expiredContract := WarrantyContract{}
			if err := tx.Unscoped().Where("contract_no = ?", expiredNo).
				Attrs(WarrantyContract{
					ContractNo:    expiredNo,
					PlantID:       p.ID,
					EquipName:     equipExpired[i],
					VendorName:    vendorExpired[i],
					ContractYuan:  1800000,
					RetentionYuan: 90000,
					DeductedYuan:  8000,
					RemainingYuan: 82000,
					StartAt:       &expiredStart,
					ExpireAt:      &expiredEnd,
					Status:        ContractStatusActive,
					Creator:       "设备专工陈凯",
					CreatorUserID: 9841 + uint(i),
				}).FirstOrCreate(&expiredContract).Error; err != nil {
				return err
			}

			defect2No := fmt.Sprintf("EW-DEF-P%d-02", p.ID)
			defect2 := WarrantyDefect{}
			if err := tx.Unscoped().Where("defect_no = ?", defect2No).
				Attrs(WarrantyDefect{
					DefectNo:       defect2No,
					ContractID:     expiredContract.ID,
					PlantID:        p.ID,
					Severity:       SeverityNormal,
					FaultDesc:      "液压压紧系统比例溢流阀渗油，厂商已更换原厂阀组并完成保压试车。",
					ReportedAt:     &closedReportAt,
					Status:         DefectStatusVerified,
					Reporter:       "机电班长周航",
					ReporterUserID: 9851 + uint(i),
					Verifier:       "设备科长李明",
					VerifierUserID: 9861 + uint(i),
					VerifiedAt:     &closedVerifyAt,
				}).FirstOrCreate(&defect2).Error; err != nil {
				return err
			}

			deduct2No := fmt.Sprintf("EW-DED-P%d-02", p.ID)
			deduct2 := BondDeduction{}
			if err := tx.Unscoped().Where("deduct_no = ?", deduct2No).
				Attrs(BondDeduction{
					DeductNo:       deduct2No,
					ContractID:     expiredContract.ID,
					DefectID:       defect2.ID,
					PlantID:        p.ID,
					AmountYuan:     8000,
					Reason:         "质保期内原厂备件供应超期违约核扣质保金。",
					Status:         DeductStatusApproved,
					Creator:        "机电班长周航",
					CreatorUserID:  9851 + uint(i),
					Approver:       "财务复核长赵敏",
					ApproverUserID: 9871 + uint(i),
					ApprovedAt:     &approvedDeductAt,
				}).FirstOrCreate(&deduct2).Error; err != nil {
				return err
			}

			releaseNo := fmt.Sprintf("EW-REL-P%d-01", p.ID)
			voucherNo := fmt.Sprintf("BKV-EW-P%d-01", p.ID)
			release := BondReleaseReq{}
			if err := tx.Unscoped().Where("release_no = ?", releaseNo).
				Attrs(BondReleaseReq{
					ReleaseNo:     releaseNo,
					ContractID:    expiredContract.ID,
					PlantID:       p.ID,
					BankVoucher:   voucherNo,
					ReleaseYuan:   82000,
					Status:        ReleaseStatusPending,
					Creator:       "设备专工陈凯",
					CreatorUserID: 9841 + uint(i),
				}).FirstOrCreate(&release).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
