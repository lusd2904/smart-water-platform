package waterinsure

import (
	"errors"
	"fmt"
	"swplatform/internal/model"
	"time"

	"gorm.io/gorm"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入水务资产/责任保单、出险理赔、银行回单与续保审批全中文演示数据。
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

		now := time.Now().Truncate(time.Second)
		insurers := []string{"中国人民财产保险股份有限公司水务支公司", "中国平安财产保险股份有限公司市政业务部"}
		types := []string{PolicyTypeProperty, PolicyTypeMachinery}
		coverages := []float64{2000000, 1200000}
		deductibles := []float64{10000, 5000}

		for i, p := range plants {
			tag := fmt.Sprintf("P%03d", p.ID)
			cov := coverages[i%len(coverages)]
			ded := deductibles[i%len(deductibles)]
			payableApproved := 45000.0
			if i%2 == 1 {
				payableApproved = 35000.0
			}

			polNo := "WI-POL-2026-" + tag
			var pol InsurePolicy
			polSeed := InsurePolicy{
				PlantID:        p.ID,
				PolicyNo:       polNo,
				InsurerName:    insurers[i%len(insurers)],
				PolicyType:     types[i%len(types)],
				CoverageYuan:   cov,
				RemainingYuan:  cov - payableApproved,
				DeductibleYuan: ded,
				StartAt:        timePtr(now.AddDate(0, -2, 0)),
				EndAt:          timePtr(now.AddDate(0, 10, 0)),
				Status:         StatusPolicyActive,
			}
			if err := tx.Unscoped().Where("policy_no = ?", polNo).Attrs(polSeed).FirstOrCreate(&pol).Error; err != nil {
				return err
			}

			// 待理赔样例（便于现场演示异人核赔扣减）
			claimPendingNo := "WI-CLM-2026-" + tag + "-01"
			var claimPending InsureClaim
			claimPendingSeed := InsureClaim{
				PlantID:           p.ID,
				PolicyID:          pol.ID,
				ClaimNo:           claimPendingNo,
				IncidentDesc:      "强降雨导致加压泵房变频柜进水受损",
				AssessedLossYuan:  38000,
				DeductibleApplied: ded,
				PayableYuan:       38000 - ded,
				OccurredAt:        timePtr(now.Add(-48 * time.Hour)),
				Reporter:          "设备运维专员陈明",
				ReporterUserID:    uint(9761 + i*10),
				Status:            StatusClaimPending,
			}
			if err := tx.Unscoped().Where("claim_no = ?", claimPendingNo).Attrs(claimPendingSeed).FirstOrCreate(&claimPending).Error; err != nil {
				return err
			}

			// 已核赔待打款样例（关联待复核银行回单）
			claimApprovedNo := "WI-CLM-2026-" + tag + "-02"
			var claimApproved InsureClaim
			claimApprovedSeed := InsureClaim{
				PlantID:           p.ID,
				PolicyID:          pol.ID,
				ClaimNo:           claimApprovedNo,
				IncidentDesc:      "主供水DN600阀门井爆管引起路基抢修赔付",
				AssessedLossYuan:  payableApproved + ded,
				DeductibleApplied: ded,
				PayableYuan:       payableApproved,
				OccurredAt:        timePtr(now.Add(-96 * time.Hour)),
				Reporter:          "管网巡检班长周涛",
				ReporterUserID:    uint(9762 + i*10),
				Approver:          "财务风控审核员林静",
				ApproverUserID:    uint(9763 + i*10),
				ApprovedAt:        timePtr(now.Add(-72 * time.Hour)),
				Status:            StatusClaimApproved,
			}
			if err := tx.Unscoped().Where("claim_no = ?", claimApprovedNo).Attrs(claimApprovedSeed).FirstOrCreate(&claimApproved).Error; err != nil {
				return err
			}

			// 待复核银行回单样例（便于现场演示异人双签核销）
			receiptNo := "BANK-WI-2026-" + tag + "-01"
			var payout InsurePayout
			payoutSeed := InsurePayout{
				PlantID:       p.ID,
				ClaimID:       claimApproved.ID,
				BankReceiptNo: receiptNo,
				AmountYuan:    payableApproved,
				Creator:       "出纳专员赵敏",
				CreatorUserID: uint(9764 + i*10),
				Status:        StatusPayoutPending,
			}
			if err := tx.Unscoped().Where("bank_receipt_no = ?", receiptNo).Attrs(payoutSeed).FirstOrCreate(&payout).Error; err != nil {
				return err
			}

			// 待审批续保单样例（便于现场演示异人审批与新旧保单原子切换）
			newPolNo := "WI-POL-2027-" + tag
			var renewal PolicyRenewal
			renewalSeed := PolicyRenewal{
				PlantID:           p.ID,
				OldPolicyID:       pol.ID,
				NewPolicyNo:       newPolNo,
				NewCoverageYuan:   cov + 300000,
				NewDeductibleYuan: ded,
				NewEndAt:          timePtr(now.AddDate(1, 10, 0)),
				Proposer:          "资产管理专员吴凯",
				ProposerUserID:    uint(9765 + i*10),
				Status:            StatusRenewalPending,
			}
			if err := tx.Unscoped().Where("new_policy_no = ?", newPolNo).Attrs(renewalSeed).FirstOrCreate(&renewal).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
