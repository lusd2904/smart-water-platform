package projbid

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入涉水工程招投标保证金托管、退付双签与质疑冻结演示数据。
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
		now := time.Now().UTC()
		paidAt := now.Add(-72 * time.Hour)
		filedAt := now.Add(-36 * time.Hour)
		resolvedAt := now.Add(-12 * time.Hour)

		tenderNames := []string{
			"东区净水厂深度处理工艺改造工程",
			"西区智慧管网分区计量及漏控提升工程",
		}
		budgets := []float64{8000000, 5000000}
		rates := []float64{1.8, 2.0}
		bidders := []string{"华润市政建设集团有限公司", "中铁水务环境建设有限公司"}
		bondAmounts := []float64{120000, 95000}
		protestBidders := []string{"宏远水务工程有限公司", "泽源机电安装工程有限公司"}
		protestReasons := []string{
			"对评标办法中类似深度处理业绩折算口径提出书面澄清质疑。",
			"对分区计量电磁流量计核心参数要求及工期节点提出异议，申请核查。",
		}

		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			isFrozen := i == 1

			tenderCode := fmt.Sprintf("PB-TND-T80-%s", tag)
			tenderAttrs := WaterTender{
				PlantID:     p.ID,
				TenderCode:  tenderCode,
				TenderName:  tenderNames[i],
				BudgetYuan:  budgets[i],
				BondRatePct: rates[i],
				PrevStatus:  "",
				Status:      TenderStatusBidding,
			}
			if isFrozen {
				tenderAttrs.PrevStatus = TenderStatusBidding
				tenderAttrs.Status = TenderStatusFrozen
			}
			tender := WaterTender{}
			if err := tx.Unscoped().Where("tender_code = ?", tenderCode).
				Attrs(tenderAttrs).FirstOrCreate(&tender).Error; err != nil {
				return err
			}

			bondNo := fmt.Sprintf("PB-BND-T80-%s", tag)
			bidderCode := fmt.Sprintf("BID-T80-%s", tag)
			receiptNo := fmt.Sprintf("RCPT-PB-T80-%s", tag)
			bond := BidBond{}
			if err := tx.Unscoped().Where("bond_no = ?", bondNo).
				Attrs(BidBond{
					PlantID:       p.ID,
					TenderID:      tender.ID,
					BidderCode:    bidderCode,
					BondNo:        bondNo,
					BidderName:    bidders[i],
					AmountYuan:    bondAmounts[i],
					BankReceiptNo: receiptNo,
					IsWinner:      i == 0,
					PaidAt:        &paidAt,
					Creator:       "招采专员林浩",
					CreatorUserID: 9901 + uint(i),
					Status:        BondStatusEscrowed,
				}).FirstOrCreate(&bond).Error; err != nil {
				return err
			}

			refundNo := fmt.Sprintf("PB-RFD-T80-%s", tag)
			refundType := RefundTypeToPerf
			if i == 1 {
				refundType = RefundTypeNonWinner
			}
			refund := BondRefund{}
			if err := tx.Unscoped().Where("refund_no = ?", refundNo).
				Attrs(BondRefund{
					PlantID:        p.ID,
					BondID:         bond.ID,
					TenderID:       tender.ID,
					RefundNo:       refundNo,
					RefundType:     refundType,
					RefundYuan:     bond.AmountYuan,
					Proposer:       "招采专员林浩",
					ProposerUserID: 9901 + uint(i),
					Status:         RefundStatusPending,
				}).FirstOrCreate(&refund).Error; err != nil {
				return err
			}

			protestNo := fmt.Sprintf("PB-PRT-T80-%s", tag)
			protestAttrs := TenderProtest{
				PlantID:        p.ID,
				TenderID:       tender.ID,
				ProtestNo:      protestNo,
				BidderName:     protestBidders[i],
				Reason:         protestReasons[i],
				FiledAt:        &filedAt,
				Reporter:       "纪检监督员宋薇",
				ReporterUserID: 9911 + uint(i),
				Status:         ProtestStatusOpen,
			}
			if !isFrozen {
				protestAttrs.Resolver = "招采复核长许强"
				protestAttrs.ResolverUserID = 9921 + uint(i)
				protestAttrs.ResolutionNote = "已复核招标文件评审细则并书面澄清，业绩折算口径公开透明无歧视条款。"
				protestAttrs.Status = ProtestStatusResolved
				protestAttrs.ResolvedAt = &resolvedAt
			}
			protest := TenderProtest{}
			if err := tx.Unscoped().Where("protest_no = ?", protestNo).
				Attrs(protestAttrs).FirstOrCreate(&protest).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
