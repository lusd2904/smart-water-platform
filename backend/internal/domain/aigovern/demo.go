package aigovern

import (
	"fmt"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Limit(3).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	now := time.Now()
	for i, p := range plants {
		var m AiModelRegistry
		if err := db.Unscoped().Where("plant_id = ? AND model_code = ?", p.ID, fmt.Sprintf("SWAI-%02d", i+1)).First(&m).Error; err == gorm.ErrRecordNotFound {
			m = AiModelRegistry{PlantID: p.ID, ModelCode: fmt.Sprintf("SWAI-%02d", i+1), ModelName: []string{"曝气优化模型", "管网漏损识别模型", "短期需水预测模型"}[i], Scenario: []string{"精准曝气", "漏损定位", "需水预测"}[i], VersionNo: fmt.Sprintf("2.%d.0", i+1), FilingNo: fmt.Sprintf("水智备2026%04d", i+1), Status: "已灰度"}
			if err := db.Create(&m).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var n int64
		if err := db.Model(&ModelEvalReport{}).Where("plant_id = ? AND model_id = ?", p.ID, m.ID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			t := now.Add(-time.Duration(i+2) * time.Hour)
			e := ModelEvalReport{PlantID: p.ID, ModelID: m.ID, EvalNo: fmt.Sprintf("回测报告2026%04d", i+1), MapePct: 5.1 + float64(i), RecallPct: 91 - float64(i), RedTeamPassed: true, Passed: true, Evaluator: "模型评审员", EvaluatedAt: &t}
			if err := db.Create(&e).Error; err != nil {
				return err
			}
		}
		if err := db.Unscoped().Where("plant_id = ? AND model_id = ? AND decision_no = ?", p.ID, m.ID, fmt.Sprintf("灰度决策2026%04d", i+1)).Attrs(RolloutDecision{PlantID: p.ID, ModelID: m.ID, DecisionNo: fmt.Sprintf("灰度决策2026%04d", i+1), TrafficPct: 10 + 10*i, Applicant: "水务算法负责人", Approver: "运行安全负责人", Status: "已生效", ApprovedAt: &now}).FirstOrCreate(&RolloutDecision{}).Error; err != nil {
			return err
		}
		if i == 0 {
			if err := db.Unscoped().Where("plant_id = ? AND model_id = ? AND event_no = ?", p.ID, m.ID, "漂移监控事件20260001").Attrs(CircuitBreakEvent{PlantID: p.ID, ModelID: m.ID, EventNo: "漂移监控事件20260001", DriftMetric: .08, Reason: "输入分布漂移进入观察区间", Operator: "值班工程师", RollbackVersion: "1.9.0", Status: "已恢复", TriggeredAt: &now}).FirstOrCreate(&CircuitBreakEvent{}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
