package watershedbio

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var count int64
	if db.Table("plants").Count(&count).Error != nil || count == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plantIDs []uint
	if err := db.Table("plants").Order("id").Limit(2).Pluck("id", &plantIDs).Error; err != nil {
		return err
	}
	for i, plantID := range plantIDs {
		var station BioStation
		if err := db.Where("plant_id = ?", plantID).Order("id").First(&station).Error; err != nil {
			if err != gorm.ErrRecordNotFound {
				return err
			}
			station = BioStation{PlantID: plantID, StationCode: fmt.Sprintf("断面-%02d", i+1), WaterbodyName: []string{"青岚湖", "清源河"}[i%2], TargetLevelM: 3.2, Status: "在运"}
			if err := db.Create(&station).Error; err != nil {
				return err
			}
		}
		if i != 0 {
			continue
		}
		var n int64
		if err := db.Model(&BloomAlert{}).Where("plant_id = ?", plantID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			alert := BloomAlert{PlantID: plantID, StationID: station.ID, AlertNo: "水华预警-2026-001", ChlAUgL: 32, AlgaeDensityWanL: 5200, Severity: "重度水华", ObservedAt: time.Now().Add(-2 * time.Hour)}
			if err := db.Create(&alert).Error; err != nil {
				return err
			}
		}
		var alert BloomAlert
		if err := db.Where("plant_id = ?", plantID).Order("id").First(&alert).Error; err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err := db.Model(&SalvageTask{}).Where("plant_id = ?", plantID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 && alert.ID != 0 {
			for _, task := range []SalvageTask{{PlantID: plantID, AlertID: alert.ID, TaskNo: "打捞任务-001", Operator: "遥感值守系统", Status: "待处置"}, {PlantID: plantID, AlertID: alert.ID, TaskNo: "打捞任务-002", Operator: "巡护班组", Verifier: "生态专员", WetWeightT: 2.8, DisposalWay: "藻泥资源化", Status: "已核销"}} {
				if err := db.Create(&task).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&EcoReplenish{}).Where("plant_id = ?", plantID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, plan := range []EcoReplenish{{PlantID: plantID, StationID: station.ID, PlanNo: "生态补水-001", FlowM3S: 1.2, TargetLevelM: 3.3, Issuer: "水调中心", Status: "待审批"}, {PlantID: plantID, StationID: station.ID, PlanNo: "生态补水-002", FlowM3S: 0.8, TargetLevelM: 3.2, Issuer: "水调中心", Approver: "生态平台主管", Status: "已批复"}} {
				if err := db.Create(&plan).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}
