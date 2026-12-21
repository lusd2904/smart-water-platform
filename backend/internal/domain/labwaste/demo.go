package labwaste

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if e := tx.Order("id").Limit(2).Find(&plants).Error; e != nil {
			return e
		}
		now := time.Now()
		for i, p := range plants {
			code := []string{"LW-RE-001", "LW-RE-002"}[i]
			reagentSeed := LabReagent{PlantID: p.ID, ReagentCode: code, Name: []string{"氰化钾标准试剂", "过氧化氢试剂"}[i], Category: []string{"剧毒", "易制爆"}[i], StockGram: []float64{120, 500}[i], Unit: "g", ExpiryDate: ptr(now.AddDate(1, 0, 0)), Status: "在库"}
			var reagent LabReagent
			if e := tx.Unscoped().Where("plant_id = ? AND reagent_code = ?", p.ID, code).Attrs(reagentSeed).FirstOrCreate(&reagent).Error; e != nil {
				return e
			}
			txnSeed := ReagentTxn{PlantID: p.ID, ReagentID: reagent.ID, TxnNo: "LW-TX-" + code, TxnType: "领用", QtyGram: 2, Purpose: "水样分析", Applicant: "化验员林晓", ApplicantUserID: uint(700 + i), Status: "待复核", RequestedAt: ptr(now)}
			var txn ReagentTxn
			if e := tx.Unscoped().Where("plant_id = ? AND txn_no = ?", p.ID, txnSeed.TxnNo).Attrs(txnSeed).FirstOrCreate(&txn).Error; e != nil {
				return e
			}
			drumSeed := WasteDrum{
				PlantID:     p.ID,
				DrumCode:    "LW-DR-" + code,
				WasteCode:   "HW49",
				CapacityKg:  100,
				CurrentKg:   100,
				FirstFillAt: ptr(now.Add([]time.Duration{-95 * 24 * time.Hour, -30 * 24 * time.Hour}[i])),
				Status:      []string{"超期待转", "满容待转"}[i],
			}
			var drum WasteDrum
			if e := tx.Unscoped().Where("plant_id = ? AND drum_code = ?", p.ID, drumSeed.DrumCode).Attrs(drumSeed).FirstOrCreate(&drum).Error; e != nil {
				return e
			}
			manifestSeed := WasteManifest{PlantID: p.ID, DrumID: drum.ID, ManifestNo: "LW-MF-" + code, Carrier: "合规转运单位", OutWeightKg: 100, RecvWeightKg: []float64{98, 90}[i], DeviationPct: []float64{2, 10}[i], Creator: "危废管理员周宁", CreatorUserID: uint(900 + i), Status: []string{"待复核", "偏差拦截"}[i]}
			var manifest WasteManifest
			if e := tx.Unscoped().Where("plant_id = ? AND manifest_no = ?", p.ID, manifestSeed.ManifestNo).Attrs(manifestSeed).FirstOrCreate(&manifest).Error; e != nil {
				return e
			}
			if (manifest.Status == "待复核" || manifest.Status == "偏差拦截") && drum.Status == "暂存中" {
				if e := tx.Model(&WasteDrum{}).Where("id = ? AND plant_id = ?", drum.ID, p.ID).Updates(map[string]any{"current_kg": 100, "status": drumSeed.Status}).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func ptr(t time.Time) *time.Time { return &t }
