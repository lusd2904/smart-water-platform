package cisinvoice

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 在事务内幂等写入水费数电开票、红冲双签与月度税控结账中文演示数据。
func PolishDemoData(db *gorm.DB) error {
	return polishDemoDataAt(db, time.Now().UTC())
}

func polishDemoDataAt(db *gorm.DB, now time.Time) error {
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

	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Second)
	curMonth := now.Format("2006-01")
	curTag := now.Format("200601")
	prevBase := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	prevMonth := prevBase.Format("2006-01")
	prevTag := prevBase.Format("200601")

	issuedCur1 := now.Add(-48 * time.Hour)
	issuedCur2 := now.Add(-24 * time.Hour)
	issuedPrev := prevBase.Add(15 * 24 * time.Hour)
	closedPrev := prevBase.Add(27 * 24 * time.Hour)

	customers1 := []string{"城建置业集团商业广场", "高新产业园精密制造有限公司"}
	customers2 := []string{"市第一人民医院后勤中心", "滨江现代物流冷链有限公司"}
	customersPrev := []string{"清源食品饮料加工厂", "轨道交通运营维保基地"}
	taxNos1 := []string{"91320100MA1X840101", "91320100MA1X840202"}
	taxNos2 := []string{"123201004258084103", "91320100MA1X840204"}
	taxNosPrev := []string{"91320100MA1X840105", "91320100MA1X840206"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			pTag := fmt.Sprintf("P%d", p.ID)
			uidBase := uint(9840 + p.ID*10)

			// 1. 当月可开票水费账单①（实收 18000，已开 10000，剩余 8000，可演示防超开续开）
			bill1No := fmt.Sprintf("CI-BILL-%s-%s-01", pTag, curTag)
			var bill1 WaterBillQuota
			if err := tx.Unscoped().
				Where("bill_no = ?", bill1No).
				Attrs(WaterBillQuota{
					BillNo:        bill1No,
					PlantID:       p.ID,
					CustomerName:  customers1[i%len(customers1)],
					TaxNo:         taxNos1[i%len(taxNos1)],
					PeriodMonth:   curMonth,
					PaidYuan:      18000,
					InvoicedYuan:  10000,
					RemainingYuan: 8000,
					Status:        BillStatusOpen,
					Creator:       "营业核算员周琳",
					CreatorUserID: uidBase + 1,
				}).
				FirstOrCreate(&bill1).Error; err != nil {
				return err
			}

			// 2. 当月已开足水费账单②（实收 9600，已开 9600，剩余 0）
			bill2No := fmt.Sprintf("CI-BILL-%s-%s-02", pTag, curTag)
			var bill2 WaterBillQuota
			if err := tx.Unscoped().
				Where("bill_no = ?", bill2No).
				Attrs(WaterBillQuota{
					BillNo:        bill2No,
					PlantID:       p.ID,
					CustomerName:  customers2[i%len(customers2)],
					TaxNo:         taxNos2[i%len(taxNos2)],
					PeriodMonth:   curMonth,
					PaidYuan:      9600,
					InvoicedYuan:  9600,
					RemainingYuan: 0,
					Status:        BillStatusFull,
					Creator:       "营业核算员周琳",
					CreatorUserID: uidBase + 1,
				}).
				FirstOrCreate(&bill2).Error; err != nil {
				return err
			}

			// 3. 账单①对应的正常有效数电专票（10000 元）
			inv1No := fmt.Sprintf("CI-INV-%s-%s-01", pTag, curTag)
			var inv1 WaterInvoice
			if err := tx.Unscoped().
				Where("invoice_no = ?", inv1No).
				Attrs(WaterInvoice{
					InvoiceNo:    inv1No,
					BillID:       bill1.ID,
					PlantID:      p.ID,
					InvoiceType:  InvoiceTypeSpecial,
					AmountYuan:   10000,
					Status:       InvoiceStatusValid,
					Issuer:       "开票专员陈晓",
					IssuerUserID: uidBase + 2,
					IssuedAt:     timePtr(issuedCur1),
				}).
				FirstOrCreate(&inv1).Error; err != nil {
				return err
			}

			// 4. 账单②对应的红冲待审数电普票（9600 元）
			inv2No := fmt.Sprintf("CI-INV-%s-%s-02", pTag, curTag)
			var inv2 WaterInvoice
			if err := tx.Unscoped().
				Where("invoice_no = ?", inv2No).
				Attrs(WaterInvoice{
					InvoiceNo:    inv2No,
					BillID:       bill2.ID,
					PlantID:      p.ID,
					InvoiceType:  InvoiceTypeNormal,
					AmountYuan:   9600,
					Status:       InvoiceStatusRedPending,
					Issuer:       "开票专员陈晓",
					IssuerUserID: uidBase + 2,
					IssuedAt:     timePtr(issuedCur2),
				}).
				FirstOrCreate(&inv2).Error; err != nil {
				return err
			}

			// 5. 待审核红字冲销单（便于界面直接演示异人双签核准或驳回）
			red1No := fmt.Sprintf("CI-RED-%s-%s-01", pTag, curTag)
			var red1 RedCreditNote
			if err := tx.Unscoped().
				Where("red_no = ?", red1No).
				Attrs(RedCreditNote{
					RedNo:         red1No,
					InvoiceID:     inv2.ID,
					BillID:        bill2.ID,
					PlantID:       p.ID,
					Reason:        "购方单位申请由数电普票换开增值税数电专票，需先全额红字冲销原发票。",
					AmountYuan:    9600,
					Status:        RedStatusPending,
					Creator:       "客服受理员林涛",
					CreatorUserID: uidBase + 3,
				}).
				FirstOrCreate(&red1).Error; err != nil {
				return err
			}

			// 6. 当月税控结账草稿（存在 1 笔待审核红冲单，用于演示未闭环红冲阻断结账）
			var closeCur TaxMonthClose
			if err := tx.Unscoped().
				Where("plant_id = ? AND period_month = ?", p.ID, curMonth).
				Attrs(TaxMonthClose{
					PlantID:         p.ID,
					PeriodMonth:     curMonth,
					TotalIssuedYuan: 19600,
					TotalRedYuan:    0,
					OpenRedCount:    1,
					Status:          CloseStatusDraft,
					Creator:         "税务专员赵敏",
					CreatorUserID:   uidBase + 4,
				}).
				FirstOrCreate(&closeCur).Error; err != nil {
				return err
			}

			// 7. 上月已月结锁定水费账单 + 历史发票 + 已结账月度税控锁
			billPrevNo := fmt.Sprintf("CI-BILL-%s-%s-03", pTag, prevTag)
			var billPrev WaterBillQuota
			if err := tx.Unscoped().
				Where("bill_no = ?", billPrevNo).
				Attrs(WaterBillQuota{
					BillNo:        billPrevNo,
					PlantID:       p.ID,
					CustomerName:  customersPrev[i%len(customersPrev)],
					TaxNo:         taxNosPrev[i%len(taxNosPrev)],
					PeriodMonth:   prevMonth,
					PaidYuan:      12500,
					InvoicedYuan:  12500,
					RemainingYuan: 0,
					Status:        BillStatusClosed,
					Creator:       "营业核算员周琳",
					CreatorUserID: uidBase + 1,
				}).
				FirstOrCreate(&billPrev).Error; err != nil {
				return err
			}

			invPrevNo := fmt.Sprintf("CI-INV-%s-%s-03", pTag, prevTag)
			var invPrev WaterInvoice
			if err := tx.Unscoped().
				Where("invoice_no = ?", invPrevNo).
				Attrs(WaterInvoice{
					InvoiceNo:    invPrevNo,
					BillID:       billPrev.ID,
					PlantID:      p.ID,
					InvoiceType:  InvoiceTypeSpecial,
					AmountYuan:   12500,
					Status:       InvoiceStatusValid,
					Issuer:       "开票专员陈晓",
					IssuerUserID: uidBase + 2,
					IssuedAt:     timePtr(issuedPrev),
				}).
				FirstOrCreate(&invPrev).Error; err != nil {
				return err
			}

			var closePrev TaxMonthClose
			if err := tx.Unscoped().
				Where("plant_id = ? AND period_month = ?", p.ID, prevMonth).
				Attrs(TaxMonthClose{
					PlantID:         p.ID,
					PeriodMonth:     prevMonth,
					TotalIssuedYuan: 12500,
					TotalRedYuan:    0,
					OpenRedCount:    0,
					Status:          CloseStatusClosed,
					Creator:         "税务专员赵敏",
					CreatorUserID:   uidBase + 4,
					Approver:        "财务主管吴峰",
					ApproverUserID:  uidBase + 5,
					ClosedAt:        timePtr(closedPrev),
				}).
				FirstOrCreate(&closePrev).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
