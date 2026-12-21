package damtelemetry

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

func currentAndPrevQuarter(now time.Time) (string, string) {
	y := now.Year()
	q := (int(now.Month())-1)/3 + 1
	cur := fmt.Sprintf("%d-Q%d", y, q)
	if q == 1 {
		return cur, fmt.Sprintf("%d-Q4", y-1)
	}
	return cur, fmt.Sprintf("%d-Q%d", y, q-1)
}

// PolishDemoData 幂等写入水库大坝安全监测测点、读数、红警与季度归档全中文演示数据。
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
	if len(plants) == 0 {
		return nil
	}

	now := time.Now().UTC().Truncate(time.Second)
	curQ, prevQ := currentAndPrevQuarter(now)

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%d", i+1)

			// 1. 正常监测渗压测点
			sNormal := DamSensor{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND sensor_code = ?", p.ID, "DT-SNS-"+tag+"-01").
				Attrs(DamSensor{
					PlantID:       p.ID,
					SensorCode:    "DT-SNS-" + tag + "-01",
					SensorName:    []string{"主坝体0+120断面渗压计", "副坝左岸坝肩测压管"}[i],
					MetricType:    MetricSeepagePressure,
					WarnThreshold: 85.0,
					RedThreshold:  100.0,
					Status:        SensorStatusNormal,
				}).
				FirstOrCreate(&sNormal).Error; err != nil {
				return err
			}

			rNormal := SensorReading{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND reading_no = ?", p.ID, "DT-RD-"+tag+"-01").
				Attrs(SensorReading{
					PlantID:        p.ID,
					SensorID:       sNormal.ID,
					ReadingNo:      "DT-RD-" + tag + "-01",
					Value:          76.4,
					IsManualCheck:  false,
					Passed:         true,
					MeasuredAt:     timePtr(now.Add(-6 * time.Hour)),
					Operator:       "自动化遥测终端",
					OperatorUserID: uint(9791 + i*10),
				}).
				FirstOrCreate(&rNormal).Error; err != nil {
				return err
			}

			// 2. 红警锁定水平位移测点 + 超红线读数 + 红警待核单 + 锁后人工合格复测读数
			sLocked := DamSensor{}
			redAt := now.Add(-4 * time.Hour)
			if err := tx.Unscoped().
				Where("plant_id = ? AND sensor_code = ?", p.ID, "DT-SNS-"+tag+"-02").
				Attrs(DamSensor{
					PlantID:       p.ID,
					SensorCode:    "DT-SNS-" + tag + "-02",
					SensorName:    []string{"溢洪道左墩水平位移监测点", "坝顶0+280断面水平位移引张线"}[i],
					MetricType:    MetricHorizDisplacement,
					WarnThreshold: 12.0,
					RedThreshold:  18.0,
					LastAlarmAt:   &redAt,
					Status:        SensorStatusRedLocked,
				}).
				FirstOrCreate(&sLocked).Error; err != nil {
				return err
			}

			rRed := SensorReading{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND reading_no = ?", p.ID, "DT-RD-"+tag+"-02").
				Attrs(SensorReading{
					PlantID:        p.ID,
					SensorID:       sLocked.ID,
					ReadingNo:      "DT-RD-" + tag + "-02",
					Value:          21.6,
					IsManualCheck:  false,
					Passed:         false,
					MeasuredAt:     &redAt,
					Operator:       "监测值班员周明",
					OperatorUserID: uint(9792 + i*10),
				}).
				FirstOrCreate(&rRed).Error; err != nil {
				return err
			}

			if sLocked.LastAlarmID == 0 {
				if err := tx.Model(&DamSensor{}).
					Where("id = ? AND last_alarm_id = 0", sLocked.ID).
					Updates(map[string]any{
						"last_alarm_id": rRed.ID,
						"last_alarm_at": redAt,
					}).Error; err != nil {
					return err
				}
			}

			aOpen := DamAlarm{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND alarm_no = ?", p.ID, "DT-ALM-"+tag+"-01").
				Attrs(DamAlarm{
					PlantID:       p.ID,
					SensorID:      sLocked.ID,
					ReadingID:     rRed.ID,
					AlarmNo:       "DT-ALM-" + tag + "-01",
					PeakValue:     21.6,
					Creator:       "监测值班员周明",
					CreatorUserID: uint(9792 + i*10),
					Status:        AlarmStatusOpen,
				}).
				FirstOrCreate(&aOpen).Error; err != nil {
				return err
			}

			rManual := SensorReading{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND reading_no = ?", p.ID, "DT-RD-"+tag+"-03").
				Attrs(SensorReading{
					PlantID:        p.ID,
					SensorID:       sLocked.ID,
					ReadingNo:      "DT-RD-" + tag + "-03",
					Value:          14.2,
					IsManualCheck:  true,
					Passed:         true,
					MeasuredAt:     timePtr(now.Add(-1 * time.Hour)),
					Operator:       "大坝巡检工程师陈涛",
					OperatorUserID: uint(9793 + i*10),
				}).
				FirstOrCreate(&rManual).Error; err != nil {
				return err
			}

			// 3. 历史已销警闭环渗流量测点
			sHist := DamSensor{}
			histRedAt := now.Add(-48 * time.Hour)
			if err := tx.Unscoped().
				Where("plant_id = ? AND sensor_code = ?", p.ID, "DT-SNS-"+tag+"-03").
				Attrs(DamSensor{
					PlantID:       p.ID,
					SensorCode:    "DT-SNS-" + tag + "-03",
					SensorName:    []string{"主坝坝基量水堰渗流量测点", "右岸绕坝渗流监测点"}[i],
					MetricType:    MetricSeepageFlow,
					WarnThreshold: 30.0,
					RedThreshold:  45.0,
					LastAlarmAt:   &histRedAt,
					Status:        SensorStatusNormal,
				}).
				FirstOrCreate(&sHist).Error; err != nil {
				return err
			}

			rHistRed := SensorReading{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND reading_no = ?", p.ID, "DT-RD-"+tag+"-04").
				Attrs(SensorReading{
					PlantID:        p.ID,
					SensorID:       sHist.ID,
					ReadingNo:      "DT-RD-" + tag + "-04",
					Value:          48.5,
					IsManualCheck:  false,
					Passed:         false,
					MeasuredAt:     &histRedAt,
					Operator:       "监测值班员周明",
					OperatorUserID: uint(9792 + i*10),
				}).
				FirstOrCreate(&rHistRed).Error; err != nil {
				return err
			}

			if sHist.LastAlarmID == 0 {
				if err := tx.Model(&DamSensor{}).
					Where("id = ? AND last_alarm_id = 0", sHist.ID).
					Updates(map[string]any{
						"last_alarm_id": rHistRed.ID,
						"last_alarm_at": histRedAt,
					}).Error; err != nil {
					return err
				}
			}

			rHistManual := SensorReading{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND reading_no = ?", p.ID, "DT-RD-"+tag+"-05").
				Attrs(SensorReading{
					PlantID:        p.ID,
					SensorID:       sHist.ID,
					ReadingNo:      "DT-RD-" + tag + "-05",
					Value:          28.3,
					IsManualCheck:  true,
					Passed:         true,
					MeasuredAt:     timePtr(now.Add(-40 * time.Hour)),
					Operator:       "大坝巡检工程师陈涛",
					OperatorUserID: uint(9793 + i*10),
				}).
				FirstOrCreate(&rHistManual).Error; err != nil {
				return err
			}

			aClosed := DamAlarm{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND alarm_no = ?", p.ID, "DT-ALM-"+tag+"-02").
				Attrs(DamAlarm{
					PlantID:        p.ID,
					SensorID:       sHist.ID,
					ReadingID:      rHistRed.ID,
					AlarmNo:        "DT-ALM-" + tag + "-02",
					PeakValue:      48.5,
					CloseNote:      "人工量水堰复测渗流量回落至 28.3，低于红警阈值，双签销警恢复监测",
					Creator:        "监测值班员周明",
					CreatorUserID:  uint(9792 + i*10),
					Reviewer:       "水工安全主管林静",
					ReviewerUserID: uint(9794 + i*10),
					Status:         AlarmStatusClosed,
					ClosedAt:       timePtr(now.Add(-38 * time.Hour)),
				}).
				FirstOrCreate(&aClosed).Error; err != nil {
				return err
			}

			// 4. 当季待双签归档与上季已锁定归档
			archPending := QuarterArchive{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND quarter = ?", p.ID, curQ).
				Attrs(QuarterArchive{
					PlantID:        p.ID,
					Quarter:        curQ,
					ArchiveNo:      "DT-ARC-" + tag + "-" + curQ,
					ReadingCount:   5,
					OpenAlarmCount: 1,
					Creator:        "水工资料员吴敏",
					CreatorUserID:  uint(9795 + i*10),
					Status:         ArchiveStatusPending,
				}).
				FirstOrCreate(&archPending).Error; err != nil {
				return err
			}

			archLocked := QuarterArchive{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND quarter = ?", p.ID, prevQ).
				Attrs(QuarterArchive{
					PlantID:        p.ID,
					Quarter:        prevQ,
					ArchiveNo:      "DT-ARC-" + tag + "-" + prevQ,
					ReadingCount:   128,
					OpenAlarmCount: 0,
					Creator:        "水工资料员吴敏",
					CreatorUserID:  uint(9795 + i*10),
					Approver:       "水工安全主管林静",
					ApproverUserID: uint(9794 + i*10),
					Status:         ArchiveStatusLocked,
					LockedAt:       timePtr(now.AddDate(0, -1, 0)),
				}).
				FirstOrCreate(&archLocked).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
