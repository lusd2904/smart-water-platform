package ruralmeter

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
		period := now.Format("2006-01")
		towns := []string{"青山镇", "绿水镇"}
		villages := []string{"溪口行政村", "南坪行政村"}
		codes := []string{"RM-V-001", "RM-V-002"}
		meters := []string{"ZM-2026-001", "ZM-2026-002"}
		households := []int{328, 264}
		supplies := []float64{4200, 3800}
		billeds := []float64{3654, 2660}
		nrws := []float64{13, 30}
		alerts := []bool{false, true}
		nrwStatuses := []string{"正常", "超差待复核"}
		operators := []string{"抄表员陈建国", "抄表员刘春梅"}
		reliefNos := []string{"RM-RL-001", "RM-RL-002"}
		hhNos := []string{"HH-330101", "HH-330202"}
		hhNames := []string{"陈德顺", "周桂芳"}
		reliefTypes := []string{"低保", "特困"}
		reliefAmts := []float64{36, 48}
		applicants := []string{"农水专员赵明", "农水专员孙霞"}
		subNos := []string{"RM-PS-001", "RM-PS-002"}
		kwhs := []float64{18600, 14200}
		normalFees := []float64{14880, 11360}
		subYuans := []float64{3720, 2840}
		creators := []string{"财务核算员吴涛", "财务核算员钱芳"}

		for i, p := range plants {
			vSeed := VillageMeter{
				PlantID:        p.ID,
				VillageCode:    codes[i],
				TownName:       towns[i],
				VillageName:    villages[i],
				MasterMeterNo:  meters[i],
				HouseholdCount: households[i],
				Status:         "在用",
			}
			var village VillageMeter
			if err := tx.Unscoped().Where("village_code = ?", vSeed.VillageCode).Attrs(vSeed).FirstOrCreate(&village).Error; err != nil {
				return err
			}

			nrwSeed := VillageNrwLog{
				PlantID:        p.ID,
				VillageID:      village.ID,
				LogNo:          "RM-NRW-" + codes[i],
				PeriodMonth:    period,
				SupplyM3:       supplies[i],
				BilledM3:       billeds[i],
				NrwPct:         nrws[i],
				HighAlert:      alerts[i],
				RecordedAt:     timePtr(now.Add(-2 * time.Hour)),
				Operator:       operators[i],
				OperatorUserID: uint(7601 + i),
				Status:         nrwStatuses[i],
			}
			var nrw VillageNrwLog
			if err := tx.Unscoped().Where("log_no = ?", nrwSeed.LogNo).Attrs(nrwSeed).FirstOrCreate(&nrw).Error; err != nil {
				return err
			}

			relSeed := HardshipRelief{
				PlantID:         p.ID,
				HouseholdNo:     hhNos[i],
				PeriodMonth:     period,
				ReliefNo:        reliefNos[i],
				HouseholdName:   hhNames[i],
				ReliefType:      reliefTypes[i],
				AmountYuan:      reliefAmts[i],
				Applicant:       applicants[i],
				ApplicantUserID: uint(7621 + i),
				Status:          "待核销",
			}
			var rel HardshipRelief
			if err := tx.Unscoped().Where("plant_id = ? AND household_no = ? AND period_month = ?", p.ID, relSeed.HouseholdNo, relSeed.PeriodMonth).Attrs(relSeed).FirstOrCreate(&rel).Error; err != nil {
				return err
			}

			subSeed := PowerSubsidy{
				PlantID:       p.ID,
				SubNo:         subNos[i],
				PeriodMonth:   period,
				PowerKwh:      kwhs[i],
				NormalFeeYuan: normalFees[i],
				SubsidyYuan:   subYuans[i],
				Creator:       creators[i],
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
