package waterlab

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ProtectionZone{}, &PatrolIssue{}, &PollutionIncident{}, &TraceSample{})
}
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable("plants") {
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
	zones := []ProtectionZone{
		{PlantID: plants[0].ID, Name: "青源水库一级保护区", Level: "一级", IntakeStatus: "正常取水", AreaMu: 1280, Address: "取水口上游岸线及汇水缓冲带"},
		{PlantID: plants[min(1, len(plants)-1)].ID, Name: "南溪河饮用水源二级保护区", Level: "二级", IntakeStatus: "正常取水", AreaMu: 860, Address: "南溪桥至石门湾河段"},
		{PlantID: plants[min(2, len(plants)-1)].ID, Name: "白鹭湖准保护区", Level: "准保护区", IntakeStatus: "正常取水", AreaMu: 2140, Address: "白鹭湖东岸生态缓冲区"},
	}
	if err := seedMinimum(db, &ProtectionZone{}, zones); err != nil {
		return err
	}
	var savedZones []ProtectionZone
	if err := db.Order("id").Limit(3).Find(&savedZones).Error; err != nil {
		return err
	}
	if len(savedZones) < 3 {
		return errors.New("保护区演示记录不足")
	}
	patrols := []PatrolIssue{
		{PlantID: savedZones[0].PlantID, ZoneID: savedZones[0].ID, IssueNo: "巡查-青源-2601", Finding: "一级保护区边界发现临时堆放建筑材料", Violation: true, Rectification: "已清运材料并恢复岸线植被", Status: "待核查", ReportedAt: now.Add(-72 * time.Hour)},
		{PlantID: savedZones[1].PlantID, ZoneID: savedZones[1].ID, IssueNo: "巡查-南溪-2602", Finding: "河岸排口标识牌破损，需补设警示标志", Violation: true, Rectification: "已更换标识牌并复核坐标", Status: "已销号", ReportedAt: now.Add(-48 * time.Hour)},
		{PlantID: savedZones[2].PlantID, ZoneID: savedZones[2].ID, IssueNo: "巡查-白鹭-2603", Finding: "生态缓冲带发现少量生活垃圾", Violation: false, Rectification: "已组织清理并纳入周巡查", Status: "已销号", ReportedAt: now.Add(-24 * time.Hour)},
	}
	if err := seedMinimum(db, &PatrolIssue{}, patrols); err != nil {
		return err
	}
	pollutions := []PollutionIncident{
		{PlantID: savedZones[0].PlantID, ZoneID: savedZones[0].ID, IncidentNo: "应急-青源-2601", Pollutant: "浊度", MeasuredVal: 2.8, LimitVal: 1, ExceedRatio: 2.8, FlowM3H: 120, Chemical: "活性炭", SuggestedDoseKgH: 4.32, RiskLevel: "高", Status: "处置中", ReportedBy: "值班员陈宁", ReportedAt: now.Add(-3 * time.Hour)},
		{PlantID: savedZones[1].PlantID, ZoneID: savedZones[1].ID, IncidentNo: "应急-南溪-2602", Pollutant: "高锰酸盐指数", MeasuredVal: 1.35, LimitVal: 1, FlowM3H: 90, Chemical: "高锰酸钾", SuggestedDoseKgH: .32, RiskLevel: "中", Status: "已解封", ReportedBy: "值班员周敏", ReleasedBy: "负责人赵峰", ReportedAt: now.Add(-48 * time.Hour)},
		{PlantID: savedZones[2].PlantID, ZoneID: savedZones[2].ID, IncidentNo: "应急-白鹭-2603", Pollutant: "总磷", MeasuredVal: .12, LimitVal: .1, FlowM3H: 75, Chemical: "聚合氯化铝", SuggestedDoseKgH: .23, RiskLevel: "低", Status: "处置中", ReportedBy: "值班员林涛", ReportedAt: now.Add(-6 * time.Hour)},
	}
	if err := seedMinimum(db, &PollutionIncident{}, pollutions); err != nil {
		return err
	}
	var savedPollutions []PollutionIncident
	if err := db.Order("id").Limit(3).Find(&savedPollutions).Error; err != nil {
		return err
	}
	samples := []TraceSample{
		{PlantID: savedPollutions[0].PlantID, IncidentID: savedPollutions[0].ID, SampleNo: "溯源-青源-2601甲", Tester: "化验员林青", MeasuredVal: 1.1, LimitVal: 1.0, Passed: false, SampledAt: now.Add(-2 * time.Hour)},
		{PlantID: savedPollutions[1].PlantID, IncidentID: savedPollutions[1].ID, SampleNo: "复检-南溪-2602甲", Tester: "化验员吴洁", MeasuredVal: .82, LimitVal: 1, Passed: true, SampledAt: now.Add(-24 * time.Hour)},
		{PlantID: savedPollutions[1].PlantID, IncidentID: savedPollutions[1].ID, SampleNo: "复检-南溪-2602乙", Tester: "化验员宋怡", MeasuredVal: .79, LimitVal: 1, Passed: true, SampledAt: now.Add(-23 * time.Hour)},
	}
	return seedMinimum(db, &TraceSample{}, samples)
}
func seedMinimum[T any](db *gorm.DB, model any, rows []T) error {
	var count int64
	if err := db.Model(model).Count(&count).Error; err != nil {
		return err
	}
	if count >= int64(len(rows)) {
		return nil
	}
	return db.Create(rows[count:]).Error
}
