package energymgt

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
)

// PolishDemoData 仅在对应业务表为空时建立能源管理样例台账。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []uint
	if err := db.Table("plants").Select("id").Order("id asc").Limit(4).Scan(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	plant := func(i int) uint { return plants[i%len(plants)] }
	seed := func(model, rows any, label string) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if err := db.Create(rows).Error; err != nil {
			return fmt.Errorf("写入%s记录失败: %w", label, err)
		}
		return nil
	}
	pumps := []PumpPlan{{PlantID: plant(0), Name: "清水池夜间错峰补水", PeakPrice: 1.12, FlatPrice: .72, ValleyPrice: .38, PlannedVolume: 1800, PredictedMinLevel: 3.4, SafetyLevel: 2.8, WorstPressure: .19, SavingEstimate: 730, Status: "已发布"}, {PlantID: plant(1), Name: "东区泵站谷段蓄水计划", PeakPrice: 1.08, FlatPrice: .69, ValleyPrice: .34, PlannedVolume: 1250, PredictedMinLevel: 3.1, SafetyLevel: 2.6, WorstPressure: .17, SavingEstimate: 586, Status: "已编计划"}, {PlantID: plant(2), Name: "工业园供水调峰计划", PeakPrice: 1.16, FlatPrice: .73, ValleyPrice: .36, PlannedVolume: 2100, PredictedMinLevel: 3.8, SafetyLevel: 3.0, WorstPressure: .21, SavingEstimate: 1008, Status: "已发布"}}
	if err := seed(&PumpPlan{}, &pumps, "错峰抽水"); err != nil {
		return err
	}
	demands := []DemandRecord{{PlantID: plant(0), Period: "2026年12月", ContractKW: 1200, MeasuredKW: 1010, LoadRate: 84.17, Status: "normal"}, {PlantID: plant(1), Period: "2026年12月", ContractKW: 900, MeasuredKW: 828, LoadRate: 92, Status: "yellow", PeakShaving: "已调整反冲洗时段"}, {PlantID: plant(2), Period: "2026年12月", ContractKW: 1500, MeasuredKW: 1458, LoadRate: 97.2, Status: "red"}}
	if err := seed(&DemandRecord{}, &demands, "最大需量"); err != nil {
		return err
	}
	vpps := []VPPResponse{{PlantID: plant(0), EventName: "迎峰度冬负荷响应", DeclaredKW: 300, DurationHours: 2, SubsidyRate: .8, MeasuredKW: 285, AchievementRate: 95, SubsidyAmount: 456, Status: "已结算"}, {PlantID: plant(1), EventName: "晚高峰柔性负荷响应", DeclaredKW: 240, DurationHours: 1.5, SubsidyRate: .75, MeasuredKW: 180, AchievementRate: 75, SubsidyAmount: 202.5, Status: "待核准"}, {PlantID: plant(2), EventName: "园区泵组短时调节", DeclaredKW: 180, DurationHours: 1, SubsidyRate: .7, MeasuredKW: 72, AchievementRate: 40, SubsidyAmount: 0, Status: "未达标"}}
	if err := seed(&VPPResponse{}, &vpps, "需求响应"); err != nil {
		return err
	}
	enpi := []EnPIReview{{PlantID: plant(0), ProcessSection: "生化曝气段", Baseline: .42, Measured: .39, DeviationRate: -7.14, Status: "已批准", Improvement: "优化曝气分时控制"}, {PlantID: plant(1), ProcessSection: "提升泵房", Baseline: .31, Measured: .34, DeviationRate: 9.68, Cause: "进水高峰导致泵组频繁切换", Improvement: "制定机组轮换与调度策略", Status: "待改进审批"}, {PlantID: plant(2), ProcessSection: "污泥脱水段", Baseline: .18, Measured: .18, DeviationRate: 0, Status: "待评审"}}
	return seed(&EnPIReview{}, &enpi, "工艺能效评审")
}
