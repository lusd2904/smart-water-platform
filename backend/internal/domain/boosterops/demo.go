package boosterops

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
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		now := time.Now()
		for i, p := range plants {
			code := []string{"BP-RM-001", "BP-RM-002"}[i]
			roomSeed := BoosterRoom{
				PlantID:           p.ID,
				RoomCode:          code,
				RoomName:          []string{"东城高区无负压加压泵房", "城南箱式调蓄加压泵房"}[i],
				BoostMode:         []string{"无负压", "箱式加压"}[i],
				BenchmarkKwh:      []float64{0.38, 0.42}[i],
				DesignPressureMpa: []float64{0.55, 0.48}[i],
				BackflowDueAt:     timePtr(now.AddDate(0, []int{6, -1}[i], 0)),
				Status:            []string{"运行中", "已锁停"}[i],
			}
			var room BoosterRoom
			if err := tx.Unscoped().Where("plant_id = ? AND room_code = ?", p.ID, code).Attrs(roomSeed).FirstOrCreate(&room).Error; err != nil {
				return err
			}

			logNo := "BP-EN-" + code
			logSeed := BoosterEnergyLog{
				PlantID:        p.ID,
				RoomID:         room.ID,
				LogNo:          logNo,
				SupplyM3:       1200,
				PowerKwh:       []float64{280, 210}[i],
				LiftMpa:        0.5,
				UnitKwh:        []float64{0.4667, 0.35}[i],
				OverBenchmark:  i == 0,
				RecordedAt:     timePtr(now.Add(-2 * time.Hour)),
				Operator:       []string{"巡检员周凯", "巡检员林航"}[i],
				OperatorUserID: uint(7701 + i),
				Status:         []string{"超基准红牌", "正常"}[i],
			}
			var energyLog BoosterEnergyLog
			if err := tx.Unscoped().Where("plant_id = ? AND log_no = ?", p.ID, logNo).Attrs(logSeed).FirstOrCreate(&energyLog).Error; err != nil {
				return err
			}

			testNo := "BP-BF-" + code
			testSeed := BackflowTest{
				PlantID:          p.ID,
				RoomID:           room.ID,
				TestNo:           testNo,
				CheckPressureMpa: []float64{0.055, 0.012}[i],
				Passed:           i == 0,
				TestedAt:         timePtr(now.Add(-4 * time.Hour)),
				Inspector:        []string{"检定员陈默", "检定员韩宇"}[i],
				InspectorUserID:  uint(7721 + i),
				Status:           []string{"合格", "不合格锁停"}[i],
			}
			var bfTest BackflowTest
			if err := tx.Unscoped().Where("plant_id = ? AND test_no = ?", p.ID, testNo).Attrs(testSeed).FirstOrCreate(&bfTest).Error; err != nil {
				return err
			}

			if i == 1 {
				retestNo := "BP-BF-RE-" + code
				retestSeed := BackflowTest{
					PlantID:          p.ID,
					RoomID:           room.ID,
					TestNo:           retestNo,
					CheckPressureMpa: 0.058,
					Passed:           true,
					TestedAt:         timePtr(now.Add(-1 * time.Hour)),
					Inspector:        "复检员许清",
					InspectorUserID:  7739,
					Status:           "合格",
				}
				var retest BackflowTest
				if err := tx.Unscoped().Where("plant_id = ? AND test_no = ?", p.ID, retestNo).Attrs(retestSeed).FirstOrCreate(&retest).Error; err != nil {
					return err
				}
			}

			planNo := "BP-FQ-" + code
			planSeed := FreqSavePlan{
				PlantID:           p.ID,
				RoomID:            room.ID,
				PlanNo:            planNo,
				PeakStart:         "07:30",
				PeakEnd:           "21:00",
				TargetPressureMpa: []float64{0.46, 0.42}[i],
				ExpectedSavePct:   []float64{12.5, 10.0}[i],
				Proposer:          []string{"调度员沈洁", "调度员顾远"}[i],
				ProposerUserID:    uint(7741 + i),
				Status:            "待批准",
			}
			var plan FreqSavePlan
			if err := tx.Unscoped().Where("plant_id = ? AND plan_no = ?", p.ID, planNo).Attrs(planSeed).FirstOrCreate(&plan).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func timePtr(t time.Time) *time.Time { return &t }
