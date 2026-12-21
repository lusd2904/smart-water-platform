package waterloss

import (
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&PmzZone{}, &PrvSchedule{}, &MnfAlert{}, &LeakRepair{})
}

// PolishDemoData 在已有厂站时按表独立补充业务样例，保留已有业务数据。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plantIDs []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 3").Scan(&plantIDs).Error; err != nil {
		return err
	}
	if len(plantIDs) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		empty := func(value any) (bool, error) {
			var count int64
			err := tx.Model(value).Count(&count).Error
			return count == 0, err
		}
		missing, err := empty(&PmzZone{})
		if err != nil {
			return err
		}
		if missing {
			rows := make([]PmzZone, 0, len(plantIDs))
			names := []string{"城东高区", "滨江生活区", "老城居民区"}
			codes := []string{"分区一号", "分区二号", "分区三号"}
			for i, id := range plantIDs {
				rows = append(rows, PmzZone{PlantID: id, ZoneCode: codes[i], ZoneName: names[i], BasePressureMPa: 0.4, BaseLeakM3D: 240, FavadN1: 0.5 + float64(i)*0.5, WorstPointDesc: "分区末端六层住宅入户点", Status: "运行中"})
			}
			if err = tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		var zone PmzZone
		if err = tx.Where("plant_id IN ?", plantIDs).Order("id").First(&zone).Error; err != nil {
			return err
		}
		missing, err = empty(&PrvSchedule{})
		if err != nil {
			return err
		}
		if missing {
			row := PrvSchedule{PlantID: zone.PlantID, ZoneID: zone.ID, ScheduleNo: "调压方案一号", WindowLabel: "夜间00:00-05:00", TargetPressureMPa: zone.BasePressureMPa * 0.8, WorstPointPressureMPa: 0.18, Status: "草稿"}
			if err = normalizeSchedule(&row, zone); err != nil {
				return err
			}
			if err = tx.Create(&row).Error; err != nil {
				return err
			}
		}
		missing, err = empty(&MnfAlert{})
		if err != nil {
			return err
		}
		if missing {
			rows := []MnfAlert{
				{PlantID: zone.PlantID, ZoneID: zone.ID, AlertNo: "夜流告警一号", MonitorDate: time.Now().Format("2006-01-02"), GrossMnfM3H: 18.5, LegalNightM3H: 4.2, ThresholdM3H: 8, Remark: "夜间连续监测异常，请听漏核实"},
				{PlantID: zone.PlantID, ZoneID: zone.ID, AlertNo: "夜流告警二号", MonitorDate: time.Now().AddDate(0, 0, -1).Format("2006-01-02"), GrossMnfM3H: 16, LegalNightM3H: 4, ThresholdM3H: 8, Remark: "居民区支管漏点已定位"},
			}
			for i := range rows {
				if err = normalizeAlert(&rows[i]); err != nil {
					return err
				}
			}
			if err = tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		missing, err = empty(&LeakRepair{})
		if err != nil || !missing {
			return err
		}
		var alert MnfAlert
		if err = tx.Where("plant_id IN ? AND status IN ?", plantIDs, []string{"待处置", "已转修复"}).Order("id DESC").First(&alert).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return nil
			}
			return err
		}
		row := LeakRepair{PlantID: alert.PlantID, ZoneID: alert.ZoneID, AlertID: alert.ID, RepairNo: "漏点修复一号", Location: "居民区支管三号阀井旁", PipeDn: "一百毫米", Repairer: "李强", BeforeLeakM3H: 12, BeforePressureMPa: 0.3, Status: "修复中"}
		if err = tx.Create(&row).Error; err != nil {
			return err
		}
		after, pressure := 2.0, 0.28
		if err = verifyRepair(tx, &row, verifyInput{Verifier: "周敏", AfterLeakM3H: &after, AfterPressureMPa: &pressure}); err != nil {
			return err
		}
		return tx.Model(&MnfAlert{}).Where("id = ?", alert.ID).Update("status", "已转修复").Error
	})
}
