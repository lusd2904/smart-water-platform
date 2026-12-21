package reclaimnet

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
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(1).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := plants[0].ID
	var n int64
	if err := db.Model(&ReclaimContract{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		cs := []ReclaimContract{{PlantID: p, ContractNo: "SW-2026-018", EnterpriseName: "滨江精密制造有限公司", UsageType: "循环冷却", UnitPrice: 1.85, QuotaM3Day: 420, SupplyStatus: "正常供水", Status: "履约中"}, {PlantID: p, ContractNo: "SW-2026-024", EnterpriseName: "东港新材料有限公司", UsageType: "工艺冲洗", UnitPrice: 2.10, QuotaM3Day: 180, SupplyStatus: "退水停供", Status: "履约中"}}
		if err := db.Create(&cs).Error; err != nil {
			return err
		}
	}
	var cs []ReclaimContract
	if err := db.Order("id").Limit(2).Find(&cs).Error; err != nil {
		return err
	}
	if len(cs) < 2 {
		return nil
	}
	var qn int64
	if err := db.Model(&QualityLog{}).Count(&qn).Error; err != nil {
		return err
	}
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if qn == 0 {
		qs := []QualityLog{{PlantID: p, ContractID: cs[0].ID, SampleNo: "Q-261201-A", TurbidityNTU: 2.1, ConductivityUS: 820, ResidualClMgL: .18, Passed: true, SampledAt: base}, {PlantID: p, ContractID: cs[1].ID, SampleNo: "Q-261201-B", TurbidityNTU: 7.3, ConductivityUS: 1730, ResidualClMgL: .02, Passed: false, FailReason: "浊度超过5.0 NTU；电导率超过1500 μS/cm；余氯低于0.05 mg/L", SampledAt: base.Add(time.Hour)}}
		if err := db.Create(&qs).Error; err != nil {
			return err
		}
	}
	var rn int64
	if err := db.Model(&ReturnEvent{}).Count(&rn).Error; err != nil {
		return err
	}
	if rn == 0 {
		var qs []QualityLog
		if err := db.Order("id").Find(&qs).Error; err != nil {
			return err
		}
		events := []ReturnEvent{{PlantID: p, ContractID: cs[1].ID, QualityLogID: qs[len(qs)-1].ID, EventNo: "RT-261201-02", TriggerReason: "工业冷却水在线水质不合格", DivertedM3: 36, Operator: "运行班长李工", Status: "待退水处置", TriggeredAt: base.Add(time.Hour)}, {PlantID: p, ContractID: cs[0].ID, EventNo: "RT-261115-01", TriggerReason: "在线浊度预警处置完成", DivertedM3: 12, Operator: "运行班长王工", Approver: "水务主管陈工", ResumeNote: "复测合格后恢复供水", Status: "已恢复供水", TriggeredAt: base.Add(-16 * 24 * time.Hour)}}
		done := base.Add(-15 * 24 * time.Hour)
		events[1].ResumedAt = &done
		if err := db.Create(&events).Error; err != nil {
			return err
		}
	}
	var cn int64
	if err := db.Model(&CoolingStat{}).Count(&cn).Error; err != nil {
		return err
	}
	if cn == 0 {
		rows := []CoolingStat{{PlantID: p, ContractID: cs[0].ID, Period: "2026-11", FreshSavedM3: 8200, TotalCoolingM3: 12000, ReplaceRatePct: 68.33, TargetRatePct: 65, TargetMet: true}, {PlantID: p, ContractID: cs[0].ID, Period: "2026-10", FreshSavedM3: 6200, TotalCoolingM3: 11000, ReplaceRatePct: 56.36, TargetRatePct: 65, TargetMet: false}}
		if err := db.Create(&rows).Error; err != nil {
			return err
		}
	}
	return nil
}
