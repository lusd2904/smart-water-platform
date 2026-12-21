package hydrogate

import (
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var ps []struct{ ID uint }
	if e := db.Table("plants").Select("id").Limit(1).Find(&ps).Error; e != nil {
		return e
	}
	if len(ps) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := ps[0].ID
	var n int64
	if e := db.Model(&GateAsset{}).Where("plant_id = ?", p).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		if e := db.Create(&[]GateAsset{{PlantID: p, GateCode: "灌渠一号闸", GateName: "东干渠节制闸", WidthM: 4, MaxOpenM: 3, CurrentOpenM: 1.2, ControlMode: "远控", Status: "正常"}, {PlantID: p, GateCode: "排涝二号闸", GateName: "南片排涝闸", WidthM: 3.5, MaxOpenM: 2.5, ControlMode: "现地", Status: "检修锁定"}}).Error; e != nil {
			return e
		}
	}
	var gs []GateAsset
	if e := db.Where("plant_id = ?", p).Order("id").Limit(2).Find(&gs).Error; e != nil {
		return e
	}
	if len(gs) == 0 {
		return nil
	}
	now := time.Now()
	if e := db.Model(&GateOrder{}).Where("plant_id = ?", p).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		if e := db.Create(&[]GateOrder{{PlantID: p, GateID: gs[0].ID, OrderNo: "调度令-当班-01", TargetOpenM: 1.8, DeltaOpenM: .6, Reason: "灌区轮灌配水", Issuer: "值班调度", Status: "待执行"}, {PlantID: p, GateID: gs[0].ID, OrderNo: "调度令-昨日-02", TargetOpenM: 1.2, Reason: "日常水量调节", Issuer: "运行班长", Reviewer: "值班主任", Status: "已执行", ExecutedAt: &now}}).Error; e != nil {
			return e
		}
	}
	if e := db.Model(&FlowCalc{}).Where("plant_id = ?", p).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		f, _ := CalculateFlow(.62, gs[0].WidthM, 1.2, .85, gs[0].MaxOpenM)
		if e := db.Create(&FlowCalc{PlantID: p, GateID: gs[0].ID, CalcNo: "水力核算-本班-01", OpenM: 1.2, HeadDiffM: .85, DischargeCoeff: .62, CalcFlowM3S: f, CalcAt: now}).Error; e != nil {
			return e
		}
	}
	if e := db.Model(&GatePatrol{}).Where("plant_id = ?", p).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return db.Create(&[]GatePatrol{{PlantID: p, GateID: gs[0].ID, PatrolNo: "巡闸记录-本班-01", DefectLevel: "严重", Description: "启闭机电缆接线盒密封破损，需停机检查并更换密封件。", Inspector: "机电巡检员", Status: "待整改", PatrolledAt: now}, {PlantID: p, GateID: gs[len(gs)-1].ID, PatrolNo: "巡闸记录-昨日-02", DefectLevel: "无缺陷", Description: "闸门和限位装置运行正常。", Inspector: "运行巡检员", Status: "正常", PatrolledAt: now.Add(-24 * time.Hour)}}).Error
	}
	return nil
}
