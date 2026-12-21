package ruralmeter

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func PolishDemoData(db *gorm.DB) error {
	return polishDemoDataAt(db, time.Now())
}

func polishDemoDataAt(db *gorm.DB, now time.Time) error {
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
		period := now.Format("2006-01")
		towns := []string{"青山镇", "绿水镇"}
		villages := []string{"溪口行政村", "南坪行政村"}
		meters := []string{"ZM-2026-001", "ZM-2026-002"}
		households := []int{328, 264}
		supplies := []float64{4200, 3800}
		billeds := []float64{3654, 2660}
		nrws := []float64{13, 30}
		alerts := []bool{false, true}
		nrwStatuses := []string{"正常", "超差待复核"}
		operators := []string{"抄表员陈建国", "抄表员刘春梅"}
		hhNos := []string{"HH-330101", "HH-330202"}
		hhNames := []string{"陈德顺", "周桂芳"}
		reliefTypes := []string{"低保", "特困"}
		reliefAmts := []float64{36, 48}
		applicants := []string{"农水专员赵明", "农水专员孙霞"}
		kwhs := []float64{18600, 14200}
		normalFees := []float64{14880, 11360}
		subYuans := []float64{3720, 2840}
		creators := []string{"财务核算员吴涛", "财务核算员钱芳"}

		for i, p := range plants {
			idx := i % 2
			villageCode := fmt.Sprintf("RM-V-%03d", p.ID)
			vSeed := VillageMeter{
				PlantID:        p.ID,
				VillageCode:    villageCode,
				TownName:       towns[idx],
				VillageName:    villages[idx],
				MasterMeterNo:  meters[idx],
				HouseholdCount: households[idx],
				Status:         "在用",
			}
			var village VillageMeter
			if err := tx.Unscoped().Where("village_code = ?", vSeed.VillageCode).Attrs(vSeed).FirstOrCreate(&village).Error; err != nil {
				return err
			}

			logNo := fmt.Sprintf("RM-NRW-%s-%03d", period, p.ID)
			nrwSeed := VillageNrwLog{
				PlantID:        p.ID,
				VillageID:      village.ID,
				LogNo:          logNo,
				PeriodMonth:    period,
				SupplyM3:       supplies[idx],
				BilledM3:       billeds[idx],
				NrwPct:         nrws[idx],
				HighAlert:      alerts[idx],
				RecordedAt:     timePtr(now.Add(-2 * time.Hour)),
				Operator:       operators[idx],
				OperatorUserID: uint(7601 + i),
				Status:         nrwStatuses[idx],
			}
			var nrw VillageNrwLog
			if err := tx.Unscoped().Where("log_no = ?", nrwSeed.LogNo).Attrs(nrwSeed).FirstOrCreate(&nrw).Error; err != nil {
				return err
			}

			reliefNo := fmt.Sprintf("RM-RL-%s-%03d", period, p.ID)
			relSeed := HardshipRelief{
				PlantID:         p.ID,
				HouseholdNo:     hhNos[idx],
				PeriodMonth:     period,
				ReliefNo:        reliefNo,
				HouseholdName:   hhNames[idx],
				ReliefType:      reliefTypes[idx],
				AmountYuan:      reliefAmts[idx],
				Applicant:       applicants[idx],
				ApplicantUserID: uint(7621 + i),
				Status:          "待核销",
			}
			var rel HardshipRelief
			if err := tx.Unscoped().Where("plant_id = ? AND household_no = ? AND period_month = ?", p.ID, relSeed.HouseholdNo, relSeed.PeriodMonth).Attrs(relSeed).FirstOrCreate(&rel).Error; err != nil {
				return err
			}

			subNo := fmt.Sprintf("RM-PS-%s-%03d", period, p.ID)
			subSeed := PowerSubsidy{
				PlantID:       p.ID,
				SubNo:         subNo,
				PeriodMonth:   period,
				PowerKwh:      kwhs[idx],
				NormalFeeYuan: normalFees[idx],
				SubsidyYuan:   subYuans[idx],
				Creator:       creators[idx],
				CreatorUserID: uint(7641 + i),
				Status:        "待审批",
			}
			var sub PowerSubsidy
			if err := tx.Unscoped().Where("sub_no = ?", subSeed.SubNo).Attrs(subSeed).FirstOrCreate(&sub).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func timePtr(t time.Time) *time.Time { return &t }
