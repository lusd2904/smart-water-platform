package hrtalent

import (
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&Certificate{}, &Shift{}, &SkillAssessment{}, &PieceworkAllowance{})
}

// PolishDemoData 按表独立幂等写入人力业务档案，已有记录不会被覆盖。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	pick := func(i int) uint { return ids[i%len(ids)] }
	seed := func(model any, rows any) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	now := time.Now()
	certificates := []Certificate{
		{PlantID: pick(0), PersonName: "李强", CertificateType: "电工", CertificateNo: "D20260118001", IssuingAuthority: "省应急管理厅", ValidUntil: now.AddDate(1, 0, 0), Status: "有效"},
		{PlantID: pick(1), PersonName: "周敏", CertificateType: "焊工", CertificateNo: "H20260118002", IssuingAuthority: "市应急管理局", ValidUntil: now.AddDate(0, 0, 20), Status: "即将到期"},
		{PlantID: pick(2), PersonName: "王海", CertificateType: "有限空间监护", CertificateNo: "K20240118003", IssuingAuthority: "省安全培训中心", ValidUntil: now.AddDate(0, 0, -8), Status: "已过期"},
		{PlantID: pick(3), PersonName: "赵宁", CertificateType: "压力容器", CertificateNo: "R20260118004", IssuingAuthority: "特种设备检验院", ValidUntil: now.AddDate(1, 2, 0), Status: "已吊销"},
	}
	if err := seed(&Certificate{}, &certificates); err != nil {
		return err
	}
	shifts := []Shift{
		{PlantID: pick(0), PersonName: "李强", JobName: "高压配电值守", IsSpecial: true, StartAt: now.Add(-2 * time.Hour), EndAt: now.Add(6 * time.Hour), Hours: 8, Status: "已排班"},
		{PlantID: pick(1), PersonName: "周敏", JobName: "焊接检修", IsSpecial: true, StartAt: now.Add(-26 * time.Hour), EndAt: now.Add(-18 * time.Hour), Hours: 8, Status: "已完成"},
		{PlantID: pick(2), PersonName: "王海", JobName: "普通巡检", IsSpecial: false, StartAt: now.Add(-10 * time.Hour), EndAt: now.Add(-2 * time.Hour), Hours: 8, Status: "已完成"},
	}
	if err := seed(&Shift{}, &shifts); err != nil {
		return err
	}
	skills := []SkillAssessment{
		{PlantID: pick(0), PersonName: "陈涛", CurrentLevel: "初级", AppliedLevel: "中级", PracticalScore: 88, Assessor: "刘工", PromotionResult: "评定通过", Status: "已评定"},
		{PlantID: pick(1), PersonName: "孙丽", CurrentLevel: "中级", AppliedLevel: "高级", PracticalScore: 76, Assessor: "张工", PromotionResult: "未晋级", Status: "已评定"},
		{PlantID: pick(2), PersonName: "吴刚", CurrentLevel: "初级", AppliedLevel: "中级", PracticalScore: 92, Assessor: "赵工", PromotionResult: "评定通过", Status: "已评定"},
	}
	if err := seed(&SkillAssessment{}, &skills); err != nil {
		return err
	}
	allowances := []PieceworkAllowance{
		{PlantID: pick(0), WorkOrderNo: "工单-2601-001", WorkerName: "陈涛", Quantity: 18, UnitPrice: 35, Amount: 630, Preparer: "周宁", Reviewer: "刘芳", Status: "已发放"},
		{PlantID: pick(1), WorkOrderNo: "工单-2601-002", WorkerName: "孙丽", Quantity: 12.5, UnitPrice: 42, Amount: 525, Preparer: "周宁", Reviewer: "张伟", Status: "待发放"},
		{PlantID: pick(2), WorkOrderNo: "工单-2601-003", WorkerName: "吴刚", Quantity: 26, UnitPrice: 28.5, Amount: 741, Preparer: "李芳", Reviewer: "王平", Status: "已发放"},
	}
	return seed(&PieceworkAllowance{}, &allowances)
}
