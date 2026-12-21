package dataprivacy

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
	var n int64
	if err := db.Model(&DataCatalog{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	cat := DataCatalog{PlantID: plants[0].ID, CatalogCode: "WQ-DAILY", DatasetName: "日常水质监测指标", SecLevel: "一般数据", OwnerDept: "水质管理"}
	if err := db.Create(&cat).Error; err != nil {
		return err
	}
	approved := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	req := ShareRequest{PlantID: cat.PlantID, CatalogID: cat.ID, ReqNo: "SHARE-26001", ConsumerName: "区域分析平台", Purpose: "用于跨部门水质趋势分析", MaskRule: "移除样本编号并按日聚合", MaxCalls: 100, Applicant: "数据管理员", Approver: "安全审核员", Status: "已批准", ApprovedAt: &approved}
	if err := db.Create(&req).Error; err != nil {
		return err
	}
	tok := ShareToken{PlantID: cat.PlantID, ReqID: req.ID, TokenCode: "****26010001", MaxCalls: 100, WatermarkTag: "WM-2601-0001", Status: "生效中"}
	if err := db.Create(&tok).Error; err != nil {
		return err
	}
	return db.Create(&ShareAuditLog{PlantID: cat.PlantID, TokenID: tok.ID, ConsumerName: req.ConsumerName, WatermarkTag: tok.WatermarkTag, CalledBy: "安全审核员", CalledAt: approved}).Error
}
