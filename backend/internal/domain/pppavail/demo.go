package pppavail

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// PolishDemoData 在事务内幂等写入水务 PPP/特许经营可用性付费年度额度、季度考核扣款、红牌整改与财政双签演示数据。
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

		now := time.Now().UTC().Truncate(time.Second)
		spvNamesA := []string{"清源城北水务特许经营项目公司（SPV）", "滨江供排水一体化PPP项目公司（SPV）"}
		spvNamesB := []string{"城南再生水与管网PPP项目公司（SPV）", "高新区污水处理厂特许经营项目公司（SPV）"}

		for i, p := range plants {
			// 1. 履约考核中项目 A（年度上限 1200 万，Q1 已付 300 万，剩余 900 万）
			projACode := fmt.Sprintf("PPP-2026-%d-A", p.ID)
			projASeed := PppProjectCap{
				PlantID:       p.ID,
				ProjCode:      projACode,
				SpvName:       spvNamesA[i%len(spvNamesA)],
				Year:          2026,
				AnnualCapYuan: 12000000.00,
				PaidYuan:      3000000.00,
				RemainingYuan: 9000000.00,
				MinPassScore:  80.0,
				Status:        ProjStatusActive,
				Creator:       "项目财务专员林岚",
				CreatorUserID: uint(9851 + i*20),
			}
			var projA PppProjectCap
			if err := tx.Unscoped().
				Where("proj_code = ?", projACode).
				Attrs(projASeed).
				FirstOrCreate(&projA).Error; err != nil {
				return err
			}

			// 1.1 Q1 考评（92 分达标，无扣款，已定稿）+ 已核销拨付请款单（300 万，账实一致）
			evalQ1No := fmt.Sprintf("PA-EVAL-2026Q1-%d-A", p.ID)
			evalQ1Seed := QuarterKpiEval{
				PlantID:        p.ID,
				ProjID:         projA.ID,
				Quarter:        "2026-Q1",
				EvalNo:         evalQ1No,
				BaseFeeYuan:    3000000.00,
				KpiScore:       92.0,
				DeductYuan:     0,
				PayableYuan:    3000000.00,
				EvaluatedAt:    timePtr(now.AddDate(0, -3, -10)),
				Status:         EvalStatusFinalized,
				Creator:        "绩效考核专员周诚",
				CreatorUserID:  uint(9852 + i*20),
				Reviewer:       "运营监管主管郑明",
				ReviewerUserID: uint(9853 + i*20),
				ReviewedAt:     timePtr(now.AddDate(0, -3, -8)),
				Note:           "一季度出厂水质综合合格率100%，设施完好率达标，按全额基准可用性付费核定",
			}
			var evalQ1 QuarterKpiEval
			if err := tx.Unscoped().
				Where("eval_no = ? OR (plant_id = ? AND proj_id = ? AND quarter = ?)", evalQ1No, p.ID, projA.ID, "2026-Q1").
				Attrs(evalQ1Seed).
				FirstOrCreate(&evalQ1).Error; err != nil {
				return err
			}

			payQ1No := fmt.Sprintf("PA-PAY-2026Q1-%d-A", p.ID)
			payQ1Voucher := fmt.Sprintf("CZ-VCH-2026Q1-%d-A", p.ID)
			payQ1Key := activeEvalKey(evalQ1.ID)
			payQ1Seed := FiscalPayOrder{
				PlantID:        p.ID,
				PayNo:          payQ1No,
				ProjID:         projA.ID,
				EvalID:         evalQ1.ID,
				ActiveEvalKey:  payQ1Key,
				BankVoucher:    payQ1Voucher,
				AmountYuan:     3000000.00,
				Status:         PayStatusPaid,
				Creator:        "项目财务专员林岚",
				CreatorUserID:  uint(9851 + i*20),
				Approver:       "财政拨付总监吴涛",
				ApproverUserID: uint(9854 + i*20),
				ApprovedAt:     timePtr(now.AddDate(0, -3, -5)),
				ReviewNote:     "已核验季度定稿单与国库集中支付凭证，准予核销拨付",
			}
			var payQ1 FiscalPayOrder
			if err := tx.Unscoped().
				Where("pay_no = ? OR bank_voucher = ? OR active_eval_key = ?", payQ1No, payQ1Voucher, *payQ1Key).
				Attrs(payQ1Seed).
				FirstOrCreate(&payQ1).Error; err != nil {
				return err
			}

			// 1.2 Q2 考评（75 分，低于 80 分 5 分，扣 10% 即 30 万，应付 270 万，已定稿）+ 待拨付审批请款单
			evalQ2No := fmt.Sprintf("PA-EVAL-2026Q2-%d-A", p.ID)
			evalQ2Seed := QuarterKpiEval{
				PlantID:        p.ID,
				ProjID:         projA.ID,
				Quarter:        "2026-Q2",
				EvalNo:         evalQ2No,
				BaseFeeYuan:    3000000.00,
				KpiScore:       75.0,
				DeductYuan:     300000.00,
				PayableYuan:    2700000.00,
				EvaluatedAt:    timePtr(now.AddDate(0, -1, -12)),
				Status:         EvalStatusFinalized,
				Creator:        "绩效考核专员周诚",
				CreatorUserID:  uint(9852 + i*20),
				Reviewer:       "运营监管主管郑明",
				ReviewerUserID: uint(9853 + i*20),
				ReviewedAt:     timePtr(now.AddDate(0, -1, -10)),
				Note:           "二季度高峰供水压力波动扣5分，按每低1分扣2%核减可用性付费30万元",
			}
			var evalQ2 QuarterKpiEval
			if err := tx.Unscoped().
				Where("eval_no = ? OR (plant_id = ? AND proj_id = ? AND quarter = ?)", evalQ2No, p.ID, projA.ID, "2026-Q2").
				Attrs(evalQ2Seed).
				FirstOrCreate(&evalQ2).Error; err != nil {
				return err
			}

			payQ2No := fmt.Sprintf("PA-PAY-2026Q2-%d-A", p.ID)
			payQ2Voucher := fmt.Sprintf("CZ-VCH-2026Q2-%d-A", p.ID)
			payQ2Key := activeEvalKey(evalQ2.ID)
			payQ2Seed := FiscalPayOrder{
				PlantID:       p.ID,
				PayNo:         payQ2No,
				ProjID:        projA.ID,
				EvalID:        evalQ2.ID,
				ActiveEvalKey: payQ2Key,
				BankVoucher:   payQ2Voucher,
				AmountYuan:    2700000.00,
				Status:        PayStatusPending,
				Creator:       "项目财务专员林岚",
				CreatorUserID: uint(9851 + i*20),
			}
			var payQ2 FiscalPayOrder
			if err := tx.Unscoped().
				Where("pay_no = ? OR bank_voucher = ? OR active_eval_key = ?", payQ2No, payQ2Voucher, *payQ2Key).
				Attrs(payQ2Seed).
				FirstOrCreate(&payQ2).Error; err != nil {
				return err
			}

			// 1.3 Q3 考评（84 分，待复核，便于界面直接演示异人复核定稿）
			evalQ3No := fmt.Sprintf("PA-EVAL-2026Q3-%d-A", p.ID)
			evalQ3Seed := QuarterKpiEval{
				PlantID:       p.ID,
				ProjID:        projA.ID,
				Quarter:       "2026-Q3",
				EvalNo:        evalQ3No,
				BaseFeeYuan:   3000000.00,
				KpiScore:      84.0,
				DeductYuan:    0,
				PayableYuan:   3000000.00,
				EvaluatedAt:   timePtr(now.Add(-48 * time.Hour)),
				Status:        EvalStatusPending,
				Creator:       "绩效考核专员周诚",
				CreatorUserID: uint(9852 + i*20),
				Note:          "三季度产销差与水质在线监测均达标，待监管主管异人复核定稿",
			}
			var evalQ3 QuarterKpiEval
			if err := tx.Unscoped().
				Where("eval_no = ? OR (plant_id = ? AND proj_id = ? AND quarter = ?)", evalQ3No, p.ID, projA.ID, "2026-Q3").
				Attrs(evalQ3Seed).
				FirstOrCreate(&evalQ3).Error; err != nil {
				return err
			}

			// 2. 红牌暂停付费项目 B（Q1 得分 54 分触发红牌拒付，已挂待核验解红整改单）
			projBCode := fmt.Sprintf("PPP-2026-%d-B", p.ID)
			redCreator := "绩效考核专员周诚"
			redCreatorUID := uint(9852 + i*20)
			projBSeed := PppProjectCap{
				PlantID:           p.ID,
				ProjCode:          projBCode,
				SpvName:           spvNamesB[i%len(spvNamesB)],
				Year:              2026,
				AnnualCapYuan:     8000000.00,
				PaidYuan:          0,
				RemainingYuan:     8000000.00,
				MinPassScore:      80.0,
				Status:            ProjStatusRedPaused,
				LastRedCreator:    redCreator,
				LastRedCreatorUID: redCreatorUID,
				Creator:           "项目财务专员林岚",
				CreatorUserID:     uint(9851 + i*20),
			}
			var projB PppProjectCap
			if err := tx.Unscoped().
				Where("proj_code = ?", projBCode).
				Attrs(projBSeed).
				FirstOrCreate(&projB).Error; err != nil {
				return err
			}

			evalRedNo := fmt.Sprintf("PA-EVAL-2026Q1-%d-B", p.ID)
			evalRedSeed := QuarterKpiEval{
				PlantID:       p.ID,
				ProjID:        projB.ID,
				Quarter:       "2026-Q1",
				EvalNo:        evalRedNo,
				BaseFeeYuan:   2000000.00,
				KpiScore:      54.0,
				DeductYuan:    2000000.00,
				PayableYuan:   0,
				EvaluatedAt:   timePtr(now.Add(-96 * time.Hour)),
				Status:        EvalStatusRedRejected,
				Creator:       redCreator,
				CreatorUserID: redCreatorUID,
				Note:          "生化池氨氮连续超标且备用鼓风机检修滞后，绩效低于60分红线触发红牌拒付与项目暂停付费",
			}
			var evalRed QuarterKpiEval
			if err := tx.Unscoped().
				Where("eval_no = ? OR (plant_id = ? AND proj_id = ? AND quarter = ?)", evalRedNo, p.ID, projB.ID, "2026-Q1").
				Attrs(evalRedSeed).
				FirstOrCreate(&evalRed).Error; err != nil {
				return err
			}

			if projB.LastRedEvalID == 0 {
				if err := tx.Unscoped().Model(&PppProjectCap{}).
					Where("id = ?", projB.ID).
					Updates(map[string]any{
						"last_red_eval_id":     evalRed.ID,
						"last_red_creator":     redCreator,
						"last_red_creator_uid": redCreatorUID,
					}).Error; err != nil {
					return err
				}
			}

			recNo := fmt.Sprintf("PA-REC-2026-%d-B1", p.ID)
			recSeed := RectifyAppeal{
				PlantID:       p.ID,
				RectifyNo:     recNo,
				ProjID:        projB.ID,
				EvalID:        evalRed.ID,
				RectifyDesc:   "已完成鼓风机变频改造及生化曝气系统联调，近14日出水氨氮与COD连续100%达标，附第三方CMA复测报告申请验收解红",
				Status:        RectifyStatusPending,
				Creator:       "项目公司整改负责人孙毅",
				CreatorUserID: uint(9855 + i*20),
			}
			var rec RectifyAppeal
			if err := tx.Unscoped().
				Where("rectify_no = ?", recNo).
				Attrs(recSeed).
				FirstOrCreate(&rec).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
