package ruralfee

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/httputil"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }
func strPtr(s string) *string        { return &s }

// PolishDemoData 幂等写入县域农村供水联户分摊水费、特困减免与财政转移支付中文演示数据。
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
	billedAt := now.Add(-72 * time.Hour)
	verifiedAt := now.Add(-48 * time.Hour)
	approvedAt := now.Add(-36 * time.Hour)

	villageGroups1 := []string{"青山村一组集中供水联户", "绿水村二组集中供水联户"}
	villageGroups2 := []string{"溪口村三组联户水表片区", "松林村四组联户水表片区"}
	destituteNames1 := []string{"王德福", "周桂英"}
	destituteNames2 := []string{"陈老栓", "刘玉梅"}
	unitPrices := []float64{2.60, 2.80}
	grants := []float64{18500.00, 21600.00}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			baseUID := uint(9821 + p.ID*10)
			price := unitPrices[i%len(unitPrices)]

			// 1. 两个正常收缴村级联户台账
			cluCode1 := "RF-CLU-" + tag + "-01"
			var clu1 VillageCluster
			if err := tx.Unscoped().
				Where("cluster_code = ?", cluCode1).
				Attrs(VillageCluster{
					PlantID:        p.ID,
					ClusterCode:    cluCode1,
					VillageName:    villageGroups1[i%len(villageGroups1)],
					HouseholdCount: 48 + i*8,
					UnitPriceYuan:  price,
					Status:         ClusterStatusNormal,
				}).
				FirstOrCreate(&clu1).Error; err != nil {
				return err
			}

			cluCode2 := "RF-CLU-" + tag + "-02"
			var clu2 VillageCluster
			if err := tx.Unscoped().
				Where("cluster_code = ?", cluCode2).
				Attrs(VillageCluster{
					PlantID:        p.ID,
					ClusterCode:    cluCode2,
					VillageName:    villageGroups2[i%len(villageGroups2)],
					HouseholdCount: 32 + i*6,
					UnitPriceYuan:  price,
					Status:         ClusterStatusNormal,
				}).
				FirstOrCreate(&clu2).Error; err != nil {
				return err
			}

			// 2. 2026-04 联户水费账单（一笔已核销 + 一笔待收缴，未核销 BankReceiptNo 为 nil）
			vol1 := 620.0 + float64(i*40)
			recv1 := httputil.Round2(vol1 * price)
			bill1No := "RF-BILL-" + tag + "-202604-01"
			rcpt1No := "RF-RCPT-" + tag + "-202604-01"
			var bill1 ClusterWaterBill
			if err := tx.Unscoped().
				Where("bill_no = ? OR bank_receipt_no = ? OR (plant_id = ? AND cluster_id = ? AND period_month = ?)", bill1No, rcpt1No, p.ID, clu1.ID, "2026-04").
				Attrs(ClusterWaterBill{
					PlantID:        p.ID,
					ClusterID:      clu1.ID,
					PeriodMonth:    "2026-04",
					BillNo:         bill1No,
					VolumeM3:       vol1,
					ReceivableYuan: recv1,
					PaidYuan:       recv1,
					BankReceiptNo:  strPtr(rcpt1No),
					BilledAt:       timePtr(billedAt),
					Creator:        "村级抄表员张建军",
					CreatorUserID:  baseUID,
					Reviewer:       "乡供水站会计李秀兰",
					ReviewerUserID: baseUID + 1,
					Status:         BillStatusVerified,
					VerifiedAt:     timePtr(verifiedAt),
				}).
				FirstOrCreate(&bill1).Error; err != nil {
				return err
			}

			vol2 := 450.0 + float64(i*30)
			recv2 := httputil.Round2(vol2 * price)
			bill2No := "RF-BILL-" + tag + "-202604-02"
			var bill2 ClusterWaterBill
			if err := tx.Unscoped().
				Where("bill_no = ? OR (plant_id = ? AND cluster_id = ? AND period_month = ?)", bill2No, p.ID, clu2.ID, "2026-04").
				Attrs(ClusterWaterBill{
					PlantID:        p.ID,
					ClusterID:      clu2.ID,
					PeriodMonth:    "2026-04",
					BillNo:         bill2No,
					VolumeM3:       vol2,
					ReceivableYuan: recv2,
					PaidYuan:       0,
					BankReceiptNo:  nil,
					BilledAt:       timePtr(billedAt),
					Creator:        "村级抄表员张建军",
					CreatorUserID:  baseUID,
					Status:         BillStatusPending,
				}).
				FirstOrCreate(&bill2).Error; err != nil {
				return err
			}

			// 3. 特困/五保户兜底减免（2026-04 已减免闭环；2026-05 待双签便于演示）
			hhCode1 := "HH-TK-" + tag + "-01"
			ex1No := "RF-EX-" + tag + "-202604-01"
			var ex1 DestituteExemption
			if err := tx.Unscoped().
				Where("exempt_no = ? OR (plant_id = ? AND household_code = ? AND period_month = ?)", ex1No, p.ID, hhCode1, "2026-04").
				Attrs(DestituteExemption{
					PlantID:         p.ID,
					ClusterID:       clu1.ID,
					HouseholdCode:   hhCode1,
					PeriodMonth:     "2026-04",
					ExemptNo:        ex1No,
					HouseholdName:   destituteNames1[i%len(destituteNames1)],
					ExemptYuan:      120.00,
					Applicant:       "村级民政联络员赵刚",
					ApplicantUserID: baseUID + 2,
					Approver:        "乡镇水务所长孙海涛",
					ApproverUserID:  baseUID + 3,
					Status:          ExemptStatusApproved,
					ApprovedAt:      timePtr(approvedAt),
				}).
				FirstOrCreate(&ex1).Error; err != nil {
				return err
			}

			hhCode2 := "HH-WB-" + tag + "-02"
			ex2No := "RF-EX-" + tag + "-202605-02"
			var ex2 DestituteExemption
			if err := tx.Unscoped().
				Where("exempt_no = ? OR (plant_id = ? AND household_code = ? AND period_month = ?)", ex2No, p.ID, hhCode2, "2026-05").
				Attrs(DestituteExemption{
					PlantID:         p.ID,
					ClusterID:       clu2.ID,
					HouseholdCode:   hhCode2,
					PeriodMonth:     "2026-05",
					ExemptNo:        ex2No,
					HouseholdName:   destituteNames2[i%len(destituteNames2)],
					ExemptYuan:      150.00,
					Applicant:       "村级民政联络员赵刚",
					ApplicantUserID: baseUID + 2,
					Status:          ExemptStatusPending,
				}).
				FirstOrCreate(&ex2).Error; err != nil {
				return err
			}

			// 4. 县财政运维转移支付（2026-04 当月特困减免均已闭环，可直接演示异人双签拨付）
			trNo := "RF-TR-" + tag + "-202604"
			voucherNo := "CZ-ZY-" + tag + "-202604"
			var tr FiscalTransfer
			if err := tx.Unscoped().
				Where("transfer_no = ? OR voucher_no = ? OR (plant_id = ? AND period_month = ?)", trNo, voucherNo, p.ID, "2026-04").
				Attrs(FiscalTransfer{
					PlantID:        p.ID,
					PeriodMonth:    "2026-04",
					TransferNo:     trNo,
					GrantYuan:      grants[i%len(grants)],
					VoucherNo:      voucherNo,
					Proposer:       "县农水中心专干周敏",
					ProposerUserID: baseUID + 4,
					Status:         TransferStatusPending,
				}).
				FirstOrCreate(&tr).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
