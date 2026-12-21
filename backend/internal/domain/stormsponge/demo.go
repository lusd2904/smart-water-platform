package stormsponge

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
	projects := []SpongeProject{
		{PlantID: plants[0].ID, ProjectNo: "海绵改造-清源-01", ZoneName: "厂前区下沉式绿地", AreaHa: 2.8, TargetControlPct: 50, Status: "建设中"},
		{PlantID: plants[0].ID, ProjectNo: "海绵改造-清源-02", ZoneName: "北侧调蓄花园", AreaHa: 1.6, TargetControlPct: 80, Status: "建设中"},
		{PlantID: plants[min(1, len(plants)-1)].ID, ProjectNo: "海绵改造-滨河-03", ZoneName: "滨河厂区透水铺装", AreaHa: 3.4, TargetControlPct: 70, Status: "已归档", ArchivedAt: timePtr(now.Add(-72 * time.Hour))},
	}
	for _, row := range projects {
		var old SpongeProject
		if err := db.Where("plant_id = ? AND project_no = ?", row.PlantID, row.ProjectNo).First(&old).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			if err := db.Create(&row).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	var saved []SpongeProject
	if err := db.Where("project_no IN ?", []string{"海绵改造-清源-01", "海绵改造-清源-02", "海绵改造-滨河-03"}).Order("id").Find(&saved).Error; err != nil {
		return err
	}
	if len(saved) < 3 {
		return errors.New("海绵项目数据补种失败")
	}
	checks := []RunoffCheck{
		{PlantID: saved[0].PlantID, ProjectID: saved[0].ID, CheckNo: "年检-清源-2601", HardAreaHa: 1.4, GreenAreaHa: 1.4, HardCoeff: .82, GreenCoeff: .12, CheckedAt: now.Add(-48 * time.Hour)},
		{PlantID: saved[1].PlantID, ProjectID: saved[1].ID, CheckNo: "年检-清源-2602", HardAreaHa: 1.1, GreenAreaHa: .5, HardCoeff: .9, GreenCoeff: .42, CheckedAt: now.Add(-24 * time.Hour)},
		{PlantID: saved[2].PlantID, ProjectID: saved[2].ID, CheckNo: "年检-滨河-2603", HardAreaHa: 1.8, GreenAreaHa: 1.6, HardCoeff: .65, GreenCoeff: .08, CheckedAt: now.Add(-96 * time.Hour)},
	}
	for i := range checks {
		var old RunoffCheck
		if err := db.Where("plant_id = ? AND check_no = ?", checks[i].PlantID, checks[i].CheckNo).First(&old).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			if err := CreateRunoffCheck(db, &checks[i]); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	points := []WaterlogPoint{
		{PlantID: plants[0].ID, PointCode: "积水点-QY-01", LocationName: "清源厂东门低洼路段", RiskLevel: "高", Status: "整治中"},
		{PlantID: plants[min(1, len(plants)-1)].ID, PointCode: "积水点-BH-02", LocationName: "滨河厂南侧雨水口", RiskLevel: "中", Status: "整治中"},
	}
	for _, row := range points {
		var old WaterlogPoint
		if err := db.Where("plant_id = ? AND point_code = ?", row.PlantID, row.PointCode).First(&old).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			if err := db.Create(&row).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	var savedPoints []WaterlogPoint
	if err := db.Where("point_code IN ?", []string{"积水点-QY-01", "积水点-BH-02"}).Order("id").Find(&savedPoints).Error; err != nil {
		return err
	}
	if len(savedPoints) < 2 {
		return errors.New("积水点数据补种失败")
	}
	plans := []RectifyPlan{
		{PlantID: savedPoints[0].PlantID, PointID: savedPoints[0].ID, PlanNo: "一策-QY-01", MeasureDesc: "增设雨水篦并抬高道路边缘，纳入汛前巡检", Owner: "陈宁", Status: "整改中"},
		{PlantID: savedPoints[1].PlantID, PointID: savedPoints[1].ID, PlanNo: "一策-BH-02", MeasureDesc: "清掏雨水口并优化坡向，保留复核记录", Owner: "周敏", Status: "整改中"},
	}
	for _, row := range plans {
		var old RectifyPlan
		if err := db.Where("plant_id = ? AND plan_no = ?", row.PlantID, row.PlanNo).First(&old).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			if err := db.Create(&row).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

func timePtr(t time.Time) *time.Time { return &t }
