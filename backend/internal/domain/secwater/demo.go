package secwater

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&SecWaterTank{}, &WashOrder{}, &TankQualityCheck{}, &TankPublicSign{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(3).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	now := time.Now()
	last := now.Add(-30 * 24 * time.Hour)
	due := now.Add(150 * 24 * time.Hour)
	for i, p := range plants {
		var count int64
		if err := db.Model(&SecWaterTank{}).Count(&count).Error; err != nil {
			return err
		}
		if count < int64(i+1) {
			if err := db.Create(&SecWaterTank{PlantID: p.ID, TankCode: fmt.Sprintf("SW-TK-%02d", i+1), CommunityName: []string{"清源社区", "南溪社区", "白鹭社区"}[i%3], PumpRoomName: fmt.Sprintf("泵房-%02d", i+1), VolumeM3: 120 + float64(i)*30, CycleDays: 180, LastWashAt: timePtr(last.Add(time.Duration(-i) * 24 * time.Hour)), NextDueAt: timePtr(due.Add(time.Duration(i) * 24 * time.Hour)), Status: "正常"}).Error; err != nil {
				return err
			}
		}
	}
	var tanks []SecWaterTank
	if err := db.Order("id").Limit(3).Find(&tanks).Error; err != nil {
		return err
	}
	if len(tanks) == 0 {
		return errors.New("水箱演示记录不足")
	}
	var n int64
	if err := db.Model(&WashOrder{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		for i, t := range tanks {
			wd := now.Add(-45 * 24 * time.Hour)
			ex := now.Add(240 * 24 * time.Hour)
			vf := now.Add(-44 * 24 * time.Hour)
			if err := db.Create(&WashOrder{PlantID: t.PlantID, TankID: t.ID, OrderNo: fmt.Sprintf("SW-WO-2026-%02d", i+1), VendorName: "洁源涉水服务有限公司", HygieneLicenseNo: "浙卫水字2026-001", WorkerName: "洗消员李师傅", HealthCertNo: "健康证-HZ-2026-001", HealthCertExpiry: timePtr(ex), WashDate: timePtr(wd), Creator: "运维员陈宁", CreatorUserID: uint(100 + i), Verifier: "复核员赵峰", VerifierUserID: uint(200 + i), Status: "已验收公示", VerifiedAt: timePtr(vf)}).Error; err != nil {
				return err
			}
		}
	}
	var orders []WashOrder
	if err := db.Order("id").Limit(3).Find(&orders).Error; err != nil {
		return err
	}
	if err := db.Model(&TankQualityCheck{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		for i, o := range orders {
			if err := db.Create(&TankQualityCheck{PlantID: o.PlantID, TankID: o.TankID, OrderID: o.ID, ResidualChlorine: .25 + float64(i)*.1, TurbidityNTU: .42 + float64(i)*.1, ColonyCountCFU: 18 + float64(i)*8, LabName: "市供水水质检测中心", Analyst: "分析员王洁", AnalystUserID: uint(300 + i), Passed: true, SampledAt: timePtr(now.Add(-43 * 24 * time.Hour))}).Error; err != nil {
				return err
			}
		}
	}
	if err := db.Model(&TankPublicSign{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		for i, o := range orders {
			if err := db.Create(&TankPublicSign{PlantID: o.PlantID, TankID: o.TankID, OrderID: o.ID, Channel: "社区公告栏+供水平台", Publisher: "复核员赵峰", PublisherUserID: uint(200 + i), PublishedAt: timePtr(now.Add(-42 * 24 * time.Hour)), Status: "已公示"}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
