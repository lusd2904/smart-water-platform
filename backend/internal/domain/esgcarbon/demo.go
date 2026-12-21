package esgcarbon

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
	if err := EnsureSchema(db); err != nil {
		return err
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
	p := ids[0]
	if err := seed(db, &EmissionFactor{}, []EmissionFactor{{PlantID: p, FactorCode: "燃烧-天然气", Name: "天然气燃烧排放因子", Scope: "范围一", Unit: "kgCO2e/m³", ValueKgCO2e: 2.162, SourceDoc: "生态环境部企业温室气体排放核算指南", Status: "启用"}, {PlantID: p, FactorCode: "电力-华东", Name: "外购电力排放因子", Scope: "范围二", Unit: "kgCO2e/kWh", ValueKgCO2e: .5366, SourceDoc: "区域电网基准排放因子公告", Status: "启用"}, {PlantID: p, FactorCode: "药剂-混凝剂", Name: "混凝剂供应链排放因子", Scope: "范围三", Unit: "kgCO2e/kg", ValueKgCO2e: 1.84, SourceDoc: "供应商产品碳足迹核查报告", Status: "启用"}}); err != nil {
		return err
	}
	inv2025 := CarbonInventory{PlantID: p, ReportYear: 2025, BatchNo: "碳盘查-2025-年度", CH4Ton: 2.4, N2OTon: .08, Scope2TCO2e: 862.4, Scope3TCO2e: 126.7, Compiler: "陈立", RecordedAt: time.Date(2026, 1, 12, 9, 0, 0, 0, time.UTC)}
	inv2026 := CarbonInventory{PlantID: p, ReportYear: 2026, BatchNo: "碳盘查-2026-一季度", CH4Ton: .52, N2OTon: .02, Scope2TCO2e: 211.3, Scope3TCO2e: 32.8, Compiler: "周宁", RecordedAt: time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)}
	_ = calculateInventory(&inv2025)
	_ = calculateInventory(&inv2026)
	if err := seed(db, &CarbonInventory{}, []CarbonInventory{inv2025, inv2026}); err != nil {
		return err
	}
	if err := seed(db, &OffsetVoucher{}, []OffsetVoucher{{PlantID: p, ReportYear: 2026, VoucherNo: "绿证-水务-26001", VoucherType: "绿证", OffsetTCO2e: 18.5, RegistryOrg: "国家可再生能源信息管理中心", Status: "可用"}, {PlantID: p, ReportYear: 2025, VoucherNo: "CCER-水务-25008", VoucherType: "CCER", OffsetTCO2e: 42, RegistryOrg: "国家自愿减排注册登记系统", Status: "已核销", RetiredBy: "陈立", RetiredAt: timePtr(2026, 2, 8)}}); err != nil {
		return err
	}
	return seed(db, &ReportLock{}, []ReportLock{{PlantID: p, ReportYear: 2026, ReportNo: "年报-2026-草案", Compiler: "周宁", Status: "草稿"}, {PlantID: p, ReportYear: 2025, ReportNo: "年报-2025-核证", Compiler: "陈立", Approver: "王敏", VerifierOrg: "华信低碳核查中心", CertNo: "HX-14064-2025-018", GrossTCO2e: 1077.90, OffsetTCO2e: 42, NetTCO2e: 1035.90, Status: "已锁定", LockedAt: timePtr(2026, 3, 3)}})
}
func seed[T any](db *gorm.DB, model any, rows []T) error {
	var n int64
	if err := db.Model(model).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return db.Create(&rows).Error
	}
	return nil
}
func timePtr(y int, m time.Month, d int) *time.Time {
	v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &v
}
