package supplymodel

import (
	"fmt"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

// PolishDemoData 幂等写入多厂站水力模型、拓扑计算和直饮水演示记录。
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	for i, p := range plants {
		code := fmt.Sprintf("SUP-%d", p.ID)
		var hm HydModel
		err := db.Where("plant_id = ? AND model_code = ?", p.ID, code).First(&hm).Error
		if err == gorm.ErrRecordNotFound {
			hm = HydModel{PlantID: p.ID, ModelCode: code, ModelName: p.Name + "在线供水模型", GISSnapshotVersion: fmt.Sprintf("GIS-%d-v1", p.ID), EngineType: "HAZEN-WILLIAMS", CalibrationStatus: "uncalibrated", RMSELimit: DefaultRMSELimit, OnlineStatus: "offline"}
			if err = db.Create(&hm).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var count int64
		db.Model(&HydNode{}).Where("hyd_model_id = ?", hm.ID).Count(&count)
		if count == 0 {
			observed1, observed2 := 30.0, 29.1
			nodes := []HydNode{{PlantID: p.ID, HydModelID: hm.ID, NodeCode: "SRC-" + code, NodeName: "原水泵站", ElevationM: 8, IsSource: true, ObservedHeadM: &observed1}, {PlantID: p.ID, HydModelID: hm.ID, NodeCode: "DMA-" + code, NodeName: "供水分区末梢", ElevationM: 12, BaseDemandM3S: 0.015, ObservedHeadM: &observed2}}
			if err = db.Create(&nodes).Error; err != nil {
				return err
			}
			pipe := HydPipe{PlantID: p.ID, HydModelID: hm.ID, PipeCode: "P-" + code, PipeName: "主干供水管", UpstreamNode: nodes[0].NodeCode, DownstreamNode: nodes[1].NodeCode, LengthM: 1200, DiameterMM: 400, FlowM3S: 0.015, Roughness: 130, Status: "open"}
			if err = db.Create(&pipe).Error; err != nil {
				return err
			}
		}
		netCode := fmt.Sprintf("DQ-%d", p.ID)
		var net DQNetwork
		err = db.Where("plant_id = ? AND network_code = ?", p.ID, netCode).First(&net).Error
		if err == gorm.ErrRecordNotFound {
			now := time.Now()
			net = DQNetwork{PlantID: p.ID, NetworkCode: netCode, NetworkName: p.Name + "管道直饮水段", PipeSegment: "厂区办公生活区", FlushCycleDays: 7, SampleCycleDays: 7, FlushCompleted: true, LastFlushAt: &now, QualityStatus: "qualified", PublishedStatus: "drinkable"}
			if err = db.Create(&net).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var sc int64
		db.Model(&DQSample{}).Where("network_id = ?", net.ID).Count(&sc)
		if sc == 0 {
			s := DQSample{PlantID: p.ID, NetworkID: net.ID, SampleCode: fmt.Sprintf("S-%d", p.ID), SampledAt: time.Now(), ColonyCFU: 12, TurbidityNTU: 0.12, OxygenDemandMgL: 1.1, ResidualChlorineMgL: 0.35, Pass: true, LabStatus: "qualified"}
			if err = db.Create(&s).Error; err != nil {
				return err
			}
		}
		if i >= 2 {
			break
		}
	}
	return nil
}
