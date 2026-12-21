package budgetcap

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 在事务内幂等写入集团年度全面预算封顶管控全中文演示数据。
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
	reqPaidAt := now.Add(-72 * time.Hour)
	appPaidAt := now.Add(-48 * time.Hour)
	reqPendingAt := now.Add(-12 * time.Hour)
	lockedPrevAt := now.Add(-30 * 24 * time.Hour)

	payees := []string{"华清环保药剂股份有限公司", "中水机电成套设备工程有限公司"}
	purposes := []string{
		"2026年一季度聚合氯化铝与次氯酸钠集中采购结算款",
		"二泵房高压变频柜与清水池电动蝶阀备品备件采购预付款",
	}
	addReasons := []string{
		"夏季汛期原水浊度骤升，应急增购高分子絮凝剂与活性炭，追加金额超原预算10%红线，已经党委会三重一大审议通过。",
		"老旧供水泵组能效改造新增高效叶轮与在线监测仪表采购，追加金额超10%红线，已报集团董事会三重一大决议批准。",
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", i+1)

			// 1. 2026 年度执行中科目①（水处理药剂费，已扣款 80000，剩余 420000）
			chemCode := "BC-2026-CHEM-" + tag
			var lineChem BudgetLine
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ? AND subject_code = ?", p.ID, 2026, chemCode).
				Attrs(BudgetLine{
					PlantID:       p.ID,
					FiscalYear:    2026,
					SubjectCode:   chemCode,
					SubjectName:   "生产水处理药剂采购费",
					CapYuan:       500000,
					RemainingYuan: 420000,
					Status:        LineStatusActive,
				}).
				FirstOrCreate(&lineChem).Error; err != nil {
				return err
			}

			// 2. 2026 年度执行中科目②（机电大修备件费，尚未扣款）
			maintCode := "BC-2026-MAINT-" + tag
			var lineMaint BudgetLine
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ? AND subject_code = ?", p.ID, 2026, maintCode).
				Attrs(BudgetLine{
					PlantID:       p.ID,
					FiscalYear:    2026,
					SubjectCode:   maintCode,
					SubjectName:   "机电设备大修与备件费",
					CapYuan:       300000,
					RemainingYuan: 300000,
					Status:        LineStatusActive,
				}).
				FirstOrCreate(&lineMaint).Error; err != nil {
				return err
			}

			// 3. 已扣款支付单（与科目①已消耗 80000 元账实一致）
			paidSpendNo := "BC-PAY-2026-" + tag + "-01"
			var spPaid BudgetSpendReq
			if err := tx.Unscoped().
				Where("plant_id = ? AND spend_no = ?", p.ID, paidSpendNo).
				Attrs(BudgetSpendReq{
					PlantID:         p.ID,
					LineID:          lineChem.ID,
					SpendNo:         paidSpendNo,
					PayeeName:       payees[0],
					AmountYuan:      80000,
					Purpose:         purposes[0],
					RequestedAt:     timePtr(reqPaidAt),
					Applicant:       "预算专员林静",
					ApplicantUserID: uint(9821 + i*10),
					Approver:        "财务总监周正",
					ApproverUserID:  uint(9822 + i*10),
					Status:          SpendStatusPaid,
					ApprovedAt:      timePtr(appPaidAt),
				}).
				FirstOrCreate(&spPaid).Error; err != nil {
				return err
			}

			// 4. 待双签支付单（便于界面演示刚性锁付异人审批）
			pendingSpendNo := "BC-PAY-2026-" + tag + "-02"
			var spPending BudgetSpendReq
			if err := tx.Unscoped().
				Where("plant_id = ? AND spend_no = ?", p.ID, pendingSpendNo).
				Attrs(BudgetSpendReq{
					PlantID:         p.ID,
					LineID:          lineMaint.ID,
					SpendNo:         pendingSpendNo,
					PayeeName:       payees[1],
					AmountYuan:      45000,
					Purpose:         purposes[1],
					RequestedAt:     timePtr(reqPendingAt),
					Applicant:       "设备科经办人赵磊",
					ApplicantUserID: uint(9823 + i*10),
					Status:          SpendStatusPending,
				}).
				FirstOrCreate(&spPending).Error; err != nil {
				return err
			}

			// 5. 待三重一大双签预算追加单（追加 60000 > 500000 * 10%，附三重一大决议号）
			addNo := "BC-ADD-2026-" + tag + "-01"
			var ad BudgetAddendum
			if err := tx.Unscoped().
				Where("plant_id = ? AND add_no = ?", p.ID, addNo).
				Attrs(BudgetAddendum{
					PlantID:        p.ID,
					LineID:         lineChem.ID,
					AddNo:          addNo,
					AddYuan:        60000,
					MeetingResNo:   fmt.Sprintf("SWJT-SYD-2026-%03d", 18+i),
					Reason:         addReasons[i%len(addReasons)],
					Proposer:       "生产运行部经理孙涛",
					ProposerUserID: uint(9824 + i*10),
					Status:         AddendumStatusPending,
				}).
				FirstOrCreate(&ad).Error; err != nil {
				return err
			}

			// 6. 2025 年度已清账科目 + 待双签封账审计单（可直接演示一键双签年度封账）
			prevCode := "BC-2025-PWR-" + tag
			var linePrev BudgetLine
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ? AND subject_code = ?", p.ID, 2025, prevCode).
				Attrs(BudgetLine{
					PlantID:       p.ID,
					FiscalYear:    2025,
					SubjectCode:   prevCode,
					SubjectName:   "2025年度生产动力电费预算",
					CapYuan:       600000,
					RemainingYuan: 48000,
					Status:        LineStatusActive,
				}).
				FirstOrCreate(&linePrev).Error; err != nil {
				return err
			}

			lock2025No := "BC-LOCK-2025-" + tag
			var lk2025 BudgetCloseLock
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ?", p.ID, 2025).
				Attrs(BudgetCloseLock{
					PlantID:        p.ID,
					FiscalYear:     2025,
					LockNo:         lock2025No,
					TotalCapYuan:   600000,
					TotalSpentYuan: 552000,
					ExecRatePct:    92.0,
					Creator:        "财务核算主管陈敏",
					CreatorUserID:  uint(9825 + i*10),
					Status:         LockStatusPending,
				}).
				FirstOrCreate(&lk2025).Error; err != nil {
				return err
			}

			// 7. 2024 年度已锁账科目 + 已年度封账审计单（用于历史年度封账审计展示）
			histCode := "BC-2024-OPS-" + tag
			var lineHist BudgetLine
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ? AND subject_code = ?", p.ID, 2024, histCode).
				Attrs(BudgetLine{
					PlantID:       p.ID,
					FiscalYear:    2024,
					SubjectCode:   histCode,
					SubjectName:   "2024年度厂站综合运维经费",
					CapYuan:       400000,
					RemainingYuan: 24000,
					Status:        LineStatusLocked,
				}).
				FirstOrCreate(&lineHist).Error; err != nil {
				return err
			}

			lock2024No := "BC-LOCK-2024-" + tag
			var lk2024 BudgetCloseLock
			if err := tx.Unscoped().
				Where("plant_id = ? AND fiscal_year = ?", p.ID, 2024).
				Attrs(BudgetCloseLock{
					PlantID:        p.ID,
					FiscalYear:     2024,
					LockNo:         lock2024No,
					TotalCapYuan:   400000,
					TotalSpentYuan: 376000,
					ExecRatePct:    94.0,
					Creator:        "财务核算主管陈敏",
					CreatorUserID:  uint(9825 + i*10),
					Approver:       "总会计师吴强",
					ApproverUserID: uint(9826 + i*10),
					Status:         LockStatusLocked,
					LockedAt:       timePtr(lockedPrevAt),
				}).
				FirstOrCreate(&lk2024).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
