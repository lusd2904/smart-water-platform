package pumphealth

import (
	"time"

	"gorm.io/gorm"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 3").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&PumpProfile{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			rows := make([]PumpProfile, 0, len(ids))
			for i, id := range ids {
				rows = append(rows, PumpProfile{PlantID: id, AssetCode: []string{"泵组一号", "泵组二号", "风机一号"}[i], AssetName: []string{"原水提升泵", "清水输送泵", "曝气鼓风机"}[i], EquipType: []string{"离心泵", "离心泵", "鼓风机"}[i], DesignEffPct: 78, RatedFlowM3H: 320, RatedHeadM: 28, Status: "在运"})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		var p PumpProfile
		if err := tx.Where("plant_id IN ?", ids).Order("id").First(&p).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return nil
			}
			return err
		}
		if err := tx.Model(&VibSample{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			z, a := AssessVibration(2.3, 61)
			if err := tx.Create(&VibSample{PlantID: p.PlantID, ProfileID: p.ID, SampleNo: "振动采样一号", RmsVelMmS: 2.3, BearingTempC: 61, IsoZone: z, AlertLevel: a, SampledAt: time.Now()}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&EffAudit{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			actual, decay, recommend, err := CalculateEfficiency(300, 26, 35, p.DesignEffPct)
			if err != nil {
				return err
			}
			if err = tx.Create(&EffAudit{PlantID: p.PlantID, ProfileID: p.ID, AuditNo: "效率核算一号", FlowM3H: 300, HeadM: 26, ShaftPowerKW: 35, ActualEffPct: actual, DesignEffPct: p.DesignEffPct, DecayPct: decay, RecommendOverhaul: recommend, AuditedAt: time.Now()}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&OverhaulOrder{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return tx.Create(&OverhaulOrder{PlantID: p.PlantID, ProfileID: p.ID, OrderNo: "预测检修一号", TriggerType: "效率衰减", Maintainer: "李工", Status: "待检修"}).Error
		}
		return nil
	})
}
