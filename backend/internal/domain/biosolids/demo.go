package biosolids

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []struct{ ID uint }
	if err := db.Table("plants").Select("id").Limit(6).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var count int64
	if err := db.Model(&KilnUnit{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		for i, p := range plants {
			if err := db.Create(&KilnUnit{PlantID: p.ID, KilnCode: fmt.Sprintf("污泥窑-%02d", i+1), KilnName: []string{"污泥热干化焚烧窑一号", "污泥热干化焚烧窑二号"}[i%2], DryCapTPD: 36, Status: "正常运行"}).Error; err != nil {
				return err
			}
		}
	}
	var kilns []KilnUnit
	if err := db.Order("id").Find(&kilns).Error; err != nil {
		return err
	}
	db.Model(&FlueLog{}).Count(&count)
	if count == 0 {
		for i, k := range kilns {
			if err := db.Create(&FlueLog{PlantID: k.PlantID, KilnID: k.ID, LogNo: fmt.Sprintf("烟气检测-%04d", i+1), PmMgNm3: 18, So2MgNm3: 42, NoxMgNm3: 155, HclMgNm3: 12, FurnaceTempC: 910, Passed: true, Tester: "环保检测员", MonitoredAt: time.Now().Add(-time.Hour)}).Error; err != nil {
				return err
			}
		}
	}
	db.Model(&AshBatch{}).Count(&count)
	if count == 0 {
		for i, k := range kilns {
			if err := db.Create(&AshBatch{PlantID: k.PlantID, KilnID: k.ID, BatchNo: fmt.Sprintf("灰渣转运-%04d", i+1), AshType: "底渣", MassTon: 2.4, LeachPassed: true, DisposalWay: "建材利用", Operator: "固废管理员", Status: "待核销"}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
