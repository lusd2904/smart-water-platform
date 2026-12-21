package indsewage

import (
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var p model.Plant
	if err := db.Order("id").First(&p).Error; err != nil {
		return nil
	}
	var n int64
	if err := db.Model(&IndEnterprise{}).Where("plant_id = ?", p.ID).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		e := IndEnterprise{PlantID: p.ID, EntCode: "工企纳管-001", EntName: "江滨精细化工有限公司", IndustryType: "精细化工", PermitNo: "排污许可-2026-001", CodLimit: 300, Nh3nLimit: 30, TpLimit: 5, Status: "正常纳管"}
		if err := tx.Create(&e).Error; err != nil {
			return err
		}
		m := DischargeMonitor{PlantID: p.ID, EnterpriseID: e.ID, MonitorNo: "排口监测-001", CodVal: 180, Nh3nVal: 12, TpVal: 2, FlowM3: 86, ExceedRatio: 0.6, Passed: true, Analyst: "化验员李明", AnalystUserID: 900001, SampledAt: &now}
		if err := tx.Create(&m).Error; err != nil {
			return err
		}
		settledAt := now
		if err := tx.Create(&SurchargeBill{PlantID: p.ID, EnterpriseID: e.ID, MonitorID: m.ID, BillNo: "加价核销-001", AmountYuan: 120, Calculator: "核算员周敏", CalculatorUserID: 900004, Settler: "核销员陈杰", SettlerUserID: 900005, Status: "已核销", SettledAt: &settledAt}).Error; err != nil {
			return err
		}
		return tx.Create(&ValveControlOrder{PlantID: p.ID, EnterpriseID: e.ID, OrderNo: "阀控巡查-001", ActionType: "关阀令", Reason: "例行阀门状态巡查", Proposer: "运行班组", ProposerUserID: 900002, Approver: "值班负责人", ApproverUserID: 900003, Status: "已执行", ExecutedAt: &now}).Error
	})
}
