package bimtwin

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil {
		return err
	}
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			code := []string{"BT-QY-001", "BT-NX-002"}[i]
			version := []string{"V1.0", "V2.1"}[i]
			seed := BimModel{PlantID: p.ID, ModelCode: code, VersionTag: version, ModelName: []string{"清源厂竣工CIM模型", "南溪厂综合竣工模型"}[i], Discipline: "综合CIM", FormatSpec: "IFC4", FileDigest: "sha256:8d45f1a6932a7e", Creator: "模型管理员", CreatorUserID: uint(810 + i), Status: "草稿"}
			var m BimModel
			if err := tx.Unscoped().Where("plant_id = ? AND model_code = ? AND version_tag = ?", p.ID, code, version).Attrs(seed).FirstOrCreate(&m).Error; err != nil {
				return err
			}
			checkSeed := HandoverCheck{PlantID: p.ID, ModelID: m.ID, CheckNo: "BT-CHECK-" + code, GeometryScore: 96, AttributeScore: 94, CodingScore: 95, TotalScore: 95.1, Passed: true, Remark: "竣工模型移交质量满足发布门槛", Checker: "质检员陈工", CheckerUserID: uint(820 + i), CheckedAt: &now}
			var check HandoverCheck
			if err := tx.Unscoped().Where("check_no = ?", checkSeed.CheckNo).Attrs(checkSeed).FirstOrCreate(&check).Error; err != nil {
				return err
			}
			linkSeed := AssetLink{PlantID: p.ID, ModelID: m.ID, ElementCode: "EL-" + code, AssetCode: "EQ-" + code, AssetType: "设备", Creator: "模型管理员", CreatorUserID: uint(810 + i), Status: "待复核"}
			var link AssetLink
			if err := tx.Unscoped().Where("plant_id = ? AND model_id = ? AND element_code = ?", p.ID, m.ID, linkSeed.ElementCode).Attrs(linkSeed).FirstOrCreate(&link).Error; err != nil {
				return err
			}
			releaseSeed := ChangeRelease{PlantID: p.ID, ModelID: m.ID, ReleaseNo: "BT-REL-" + code, ChangeNote: "竣工模型首次移交归档", Proposer: "模型管理员", ProposerUserID: uint(810 + i), Status: "待批准"}
			var release ChangeRelease
			if err := tx.Unscoped().Where("release_no = ?", releaseSeed.ReleaseNo).Attrs(releaseSeed).FirstOrCreate(&release).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
