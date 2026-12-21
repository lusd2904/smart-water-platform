package fixedasset

import (
	"swplatform/internal/model"
	"time"

	"gorm.io/gorm"
)

// PolishDemoData 按稳定业务编号幂等补齐固定资产示例业务数据。
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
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
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			no := []string{"FA-WS-001", "FA-WS-002"}[i]
			seed := AssetCard{PlantID: p.ID, AssetNo: no, AssetName: []string{"净水厂沉淀池", "在线浊度分析仪"}[i], Category: []string{"构筑物", "自控仪表"}[i], OriginalValue: []float64{820000, 68000}[i], AccumDepr: []float64{164000, 13600}[i], NetValue: []float64{656000, 54400}[i], EnabledAt: &now, UsefulYears: []int{30, 8}[i], Status: "待报废"}
			var card AssetCard
			if err := tx.Unscoped().Where("asset_no = ?", no).Attrs(seed).FirstOrCreate(&card).Error; err != nil {
				return err
			}
			transfer := AssetTransfer{PlantID: p.ID, ToPlantID: p.ID, AssetID: card.ID, TransferNo: no + "-TR", Reason: "优化集团设备配置", Applicant: "资产管理员", ApplicantUserID: uint(830 + i), Status: "已取消"}
			var t AssetTransfer
			if err := tx.Unscoped().Where("transfer_no = ?", transfer.TransferNo).Attrs(transfer).FirstOrCreate(&t).Error; err != nil {
				return err
			}
			scrap := AssetScrap{PlantID: p.ID, AssetID: card.ID, ScrapNo: no + "-SC", Reason: "更新资产处置资料", Applicant: "资产管理员", ApplicantUserID: uint(830 + i), Status: "待审批"}
			var s AssetScrap
			if err := tx.Unscoped().Where("scrap_no = ?", scrap.ScrapNo).Attrs(scrap).FirstOrCreate(&s).Error; err != nil {
				return err
			}
			if s.Status == "待审批" && card.Status == "在用" {
				if err := tx.Model(&AssetCard{}).Where("id = ?", card.ID).Update("status", "待报废").Error; err != nil {
					return err
				}
			}
			stock := AssetStocktake{PlantID: p.ID, AssetID: card.ID, StocktakeNo: no + "-ST", StocktakeYear: now.Year(), BookNetValue: card.NetValue, Result: "相符", Counter: "盘点员", CounterUserID: uint(840 + i), Status: "待复核"}
			var st AssetStocktake
			if err := tx.Unscoped().Where("stocktake_no = ?", stock.StocktakeNo).Attrs(stock).FirstOrCreate(&st).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
