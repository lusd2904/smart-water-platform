package eamlease

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等填充集团特检与抢修专用共享装备池、跨厂借用、归还验收及损坏定责演示数据。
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
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			peerPlantID := p.ID
			if len(plants) > 1 {
				peerPlantID = plants[(i+1)%len(plants)].ID
			}

			gearAvailSeed := SharedGear{
				PlantID:      p.ID,
				GearCode:     fmt.Sprintf("EL-GR-%sA", tag),
				GearName:     []string{"1200m³/h移动式大流量抢险泵车", "800m³/h液压子母式防汛泵车"}[i%2],
				Category:     "大流量泵车",
				InspectDueAt: timePtr(now.AddDate(0, 4, 0)),
				Status:       GearStatusAvailable,
			}
			var gearAvail SharedGear
			if err := tx.Unscoped().Where("gear_code = ?", gearAvailSeed.GearCode).Attrs(gearAvailSeed).FirstOrCreate(&gearAvail).Error; err != nil {
				return err
			}

			gearLoanedSeed := SharedGear{
				PlantID:      p.ID,
				GearCode:     fmt.Sprintf("EL-GR-%sB", tag),
				GearName:     []string{"四合一防爆复合气体检测仪", "泵房有限空间红外气测仪"}[i%2],
				Category:     "气测仪",
				InspectDueAt: timePtr(now.AddDate(0, 3, 15)),
				Status:       GearStatusLoaned,
			}
			var gearLoaned SharedGear
			if err := tx.Unscoped().Where("gear_code = ?", gearLoanedSeed.GearCode).Attrs(gearLoanedSeed).FirstOrCreate(&gearLoaned).Error; err != nil {
				return err
			}

			gearExpiredSeed := SharedGear{
				PlantID:      p.ID,
				GearCode:     fmt.Sprintf("EL-GR-%sC", tag),
				GearName:     []string{"多通道数字管网漏点相关仪", "高精度声学听漏相关分析仪"}[i%2],
				Category:     "漏点相关仪",
				InspectDueAt: timePtr(now.AddDate(0, 0, -12)),
				Status:       GearStatusInspectLocked,
			}
			var gearExpired SharedGear
			if err := tx.Unscoped().Where("gear_code = ?", gearExpiredSeed.GearCode).Attrs(gearExpiredSeed).FirstOrCreate(&gearExpired).Error; err != nil {
				return err
			}

			gearRepairSeed := SharedGear{
				PlantID:      p.ID,
				GearCode:     fmt.Sprintf("EL-GR-%sD", tag),
				GearName:     []string{"5吨电动葫芦与防坠吊装组具", "10吨门式抢修起重吊装工器具"}[i%2],
				Category:     "吊装工器具",
				InspectDueAt: timePtr(now.AddDate(0, 5, 0)),
				Status:       GearStatusRepairDisabled,
			}
			var gearRepair SharedGear
			if err := tx.Unscoped().Where("gear_code = ?", gearRepairSeed.GearCode).Attrs(gearRepairSeed).FirstOrCreate(&gearRepair).Error; err != nil {
				return err
			}

			loanPendingSeed := GearLoanOrder{
				PlantID:         p.ID,
				GearID:          gearAvail.ID,
				LoanNo:          fmt.Sprintf("EL-LN-%sA", tag),
				BorrowerPlantID: peerPlantID,
				Purpose:         "主干管爆管应急抽排支援调拨",
				DueReturnAt:     timePtr(now.Add(48 * time.Hour)),
				Borrower:        "抢修班长周明",
				BorrowerUserID:  uint(910 + i),
				Status:          LoanStatusPending,
			}
			var loanPending GearLoanOrder
			if err := tx.Unscoped().Where("loan_no = ?", loanPendingSeed.LoanNo).Attrs(loanPendingSeed).FirstOrCreate(&loanPending).Error; err != nil {
				return err
			}

			loanActiveSeed := GearLoanOrder{
				PlantID:         p.ID,
				GearID:          gearLoaned.ID,
				LoanNo:          fmt.Sprintf("EL-LN-%sB", tag),
				BorrowerPlantID: peerPlantID,
				Purpose:         "深井阀门井清淤有限空间入井气体监测",
				DueReturnAt:     timePtr(now.Add(24 * time.Hour)),
				Borrower:        "安全员林晓",
				BorrowerUserID:  uint(920 + i),
				Approver:        "装备主管吴刚",
				ApproverUserID:  uint(930 + i),
				Status:          LoanStatusActive,
				ApprovedAt:      timePtr(now.Add(-8 * time.Hour)),
			}
			var loanActive GearLoanOrder
			if err := tx.Unscoped().Where("loan_no = ?", loanActiveSeed.LoanNo).Attrs(loanActiveSeed).FirstOrCreate(&loanActive).Error; err != nil {
				return err
			}

			loanReturnedSeed := GearLoanOrder{
				PlantID:         p.ID,
				GearID:          gearRepair.ID,
				LoanNo:          fmt.Sprintf("EL-LN-%sC", tag),
				BorrowerPlantID: peerPlantID,
				Purpose:         "二沉池刮泥机减速箱跨厂吊装更换",
				DueReturnAt:     timePtr(now.Add(-12 * time.Hour)),
				Borrower:        "机修工赵峰",
				BorrowerUserID:  uint(940 + i),
				Approver:        "装备主管吴刚",
				ApproverUserID:  uint(930 + i),
				Status:          LoanStatusReturned,
				ApprovedAt:      timePtr(now.Add(-72 * time.Hour)),
				ReturnedAt:      timePtr(now.Add(-18 * time.Hour)),
			}
			var loanReturned GearLoanOrder
			if err := tx.Unscoped().Where("loan_no = ?", loanReturnedSeed.LoanNo).Attrs(loanReturnedSeed).FirstOrCreate(&loanReturned).Error; err != nil {
				return err
			}

			retPendingSeed := GearReturnCheck{
				PlantID:         p.ID,
				GearID:          gearLoaned.ID,
				LoanID:          loanActive.ID,
				CheckNo:         fmt.Sprintf("EL-RT-%sA", tag),
				Intact:          true,
				DamageNote:      "",
				CheckedAt:       timePtr(now.Add(-1 * time.Hour)),
				Inspector:       "库管员郑洁",
				InspectorUserID: uint(950 + i),
				Status:          ReturnStatusPending,
			}
			var retPending GearReturnCheck
			if err := tx.Unscoped().Where("check_no = ?", retPendingSeed.CheckNo).Attrs(retPendingSeed).FirstOrCreate(&retPending).Error; err != nil {
				return err
			}

			retDamagedSeed := GearReturnCheck{
				PlantID:         p.ID,
				GearID:          gearRepair.ID,
				LoanID:          loanReturned.ID,
				CheckNo:         fmt.Sprintf("EL-RT-%sB", tag),
				Intact:          false,
				DamageNote:      "起升钢丝绳外层断丝超标且限位开关护罩碰撞变形，需更换总成并复检",
				CheckedAt:       timePtr(now.Add(-20 * time.Hour)),
				Inspector:       "库管员郑洁",
				InspectorUserID: uint(950 + i),
				Reviewer:        "特检工程师孙博",
				ReviewerUserID:  uint(960 + i),
				Status:          ReturnStatusDone,
				VerifiedAt:      timePtr(now.Add(-18 * time.Hour)),
			}
			var retDamaged GearReturnCheck
			if err := tx.Unscoped().Where("check_no = ?", retDamagedSeed.CheckNo).Attrs(retDamagedSeed).FirstOrCreate(&retDamaged).Error; err != nil {
				return err
			}

			claimSeed := GearDamageClaim{
				PlantID:        p.ID,
				GearID:         gearRepair.ID,
				ReturnCheckID:  retDamaged.ID,
				ClaimNo:        fmt.Sprintf("EL-CL-%sA", tag),
				RepairYuan:     []float64{3850.0, 4200.0}[i%2],
				LiableUnit:     []string{"城东片区抢修维护中心", "城北污水运维分公司"}[i%2],
				Proposer:       "装备核算员陈雪",
				ProposerUserID: uint(970 + i),
				Status:         ClaimStatusPending,
			}
			var claim GearDamageClaim
			if err := tx.Unscoped().Where("claim_no = ?", claimSeed.ClaimNo).Attrs(claimSeed).FirstOrCreate(&claim).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
