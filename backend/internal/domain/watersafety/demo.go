package watersafety

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Model(&model.Plant{}).Select("id").Order("id").Limit(1).Find(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	p := ids[0]
	if err := seedIfEmpty(db, &SecurityCheck{}, []SecurityCheck{{PlantID: p, CheckNo: "安巡-001", AreaName: "加氯间周界", DualLockOK: true, FenceOK: true, CameraOK: true, Inspector: "值守员甲", Status: "合格"}, {PlantID: p, CheckNo: "安巡-002", AreaName: "危化品库入口", DualLockOK: false, FenceOK: true, CameraOK: true, Inspector: "值守员乙", Status: "待整改"}}); err != nil {
		return err
	}
	if err := seedIfEmpty(db, &HazwasteManifest{}, []HazwasteManifest{{PlantID: p, ManifestNo: "危废联单-001", WasteName: "化验废液", WasteCode: "900-047-49", ReceiverName: "清源环保", SendWeightKg: 120, RecvWeightKg: 119.2, Creator: "化验员甲", Status: "待签收"}, {PlantID: p, ManifestNo: "危废联单-002", WasteName: "废机油", WasteCode: "900-249-08", ReceiverName: "清源环保", LicenseNo: "苏危废经字2026018号", SendWeightKg: 80, RecvWeightKg: 82.5, Creator: "机修员甲", Status: "待签收"}}); err != nil {
		return err
	}
	if err := seedIfEmpty(db, &SentimentEvent{}, []SentimentEvent{{PlantID: p, EventNo: "舆情-001", Title: "供水服务咨询集中反馈", Level: "蓝色", Channel: "服务热线", Handler: "客服值班员", Status: "处置中"}, {PlantID: p, EventNo: "舆情-002", Title: "区域性供水异常网络关注", Level: "橙色", Channel: "网络平台", Handler: "值班负责人", Status: "处置中"}}); err != nil {
		return err
	}
	return seedIfEmpty(db, &AntiTerrorDrill{}, []AntiTerrorDrill{{PlantID: p, DrillNo: "反恐演练-001", Scenario: "厂区重点部位可疑人员处置演练", Participants: 18, Score: 92, Assessor: "安全主管", Summary: "双人巡查、报警联动及现场处置流程完整", Status: "已归档"}})
}
func seedIfEmpty[T any](db *gorm.DB, model any, rows []T) error {
	var count int64
	if err := db.Model(model).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return db.Create(&rows).Error
}
