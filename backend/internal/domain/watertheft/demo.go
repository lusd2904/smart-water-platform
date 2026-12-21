package watertheft

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入反窃水稽查全链路演示数据。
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
		now := time.Now()
		foundAt := now.Add(-48 * time.Hour)
		approvedAt := now.Add(-24 * time.Hour)

		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			suspects := []string{"盛达汽车精洗中心", "恒昌商混建材站"}
			methods := []string{"私接旁通", "盗用消火栓"}
			evidences := []string{
				"夜间 DMA 最小流量突增，现场开挖发现表前私接 DN80 旁通管道，已录像拍照取证。",
				"市政消火栓私自加装取水阀并连续装车取水，现场查获取水软管及水车记录。",
			}
			agencies := []string{"市水务综合行政执法支队", "区城市管理综合行政执法局"}
			bases := []string{
				"《城市供水条例》第三十五条及供水合同违约用水处置条款，涉案违约金额超过一万元。",
				"《城市供水条例》第三十五条，盗用公共消火栓供水且逾期拒不整改，提请行政处罚。",
			}

			caseNo := fmt.Sprintf("WT-CASE-T78-%s", tag)
			tc := TheftCase{}
			if err := tx.Unscoped().Where("case_no = ?", caseNo).Attrs(TheftCase{
				PlantID:         p.ID,
				CaseNo:          caseNo,
				AccountNo:       fmt.Sprintf("ACC-WT-2026%s", tag),
				SuspectName:     suspects[i],
				TheftMethod:     methods[i],
				EvidenceSummary: evidences[i],
				RefusedRectify:  i == 1,
				FoundAt:         &foundAt,
				Reporter:        "稽查专员李明",
				ReporterUserID:  9801 + uint(i),
				Status:          CaseStatusPending,
			}).FirstOrCreate(&tc).Error; err != nil {
				return err
			}

			vol, penalty, err := calcAssessmentMetrics(80, 1.5, 48, 4.5, 3)
			if err != nil {
				return err
			}
			assessNo := fmt.Sprintf("WT-ASSESS-T78-%s", tag)
			ta := TheftAssessment{}
			if err := tx.Unscoped().Where("assess_no = ?", assessNo).Attrs(TheftAssessment{
				PlantID:        p.ID,
				CaseID:         tc.ID,
				AssessNo:       assessNo,
				DiameterMm:     80,
				FlowVelocityMs: 1.5,
				DurationHours:  48,
				UnitPriceYuan:  4.5,
				PenaltyRate:    3,
				VolumeM3:       vol,
				PenaltyYuan:    penalty,
				Creator:        "计量核算员周敏",
				CreatorUserID:  9811 + uint(i),
				Reviewer:       "稽查复核长陈刚",
				ReviewerUserID: 9821 + uint(i),
				Status:         AssessStatusApproved,
				ApprovedAt:     &approvedAt,
			}).FirstOrCreate(&ta).Error; err != nil {
				return err
			}

			receiptNo := fmt.Sprintf("RCPT-T78-2026%s", tag)
			tr := TheftRecovery{}
			if err := tx.Unscoped().Where("bank_receipt_no = ?", receiptNo).Attrs(TheftRecovery{
				PlantID:       p.ID,
				CaseID:        tc.ID,
				AssessmentID:  ta.ID,
				BankReceiptNo: receiptNo,
				AmountYuan:    6000,
				Creator:       "财务出纳王芳",
				CreatorUserID: 9831 + uint(i),
				Status:        RecoveryStatusPending,
			}).FirstOrCreate(&tr).Error; err != nil {
				return err
			}

			refNo := fmt.Sprintf("WT-REF-T78-%s", tag)
			rf := TheftReferral{}
			if err := tx.Unscoped().Where("referral_no = ?", refNo).Attrs(TheftReferral{
				PlantID:        p.ID,
				CaseID:         tc.ID,
				ReferralNo:     refNo,
				AgencyName:     agencies[i],
				LegalBasis:     bases[i],
				AmountYuan:     penalty,
				Proposer:       "法务稽查员赵磊",
				ProposerUserID: 9841 + uint(i),
				Status:         ReferralStatusPending,
			}).FirstOrCreate(&rf).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
