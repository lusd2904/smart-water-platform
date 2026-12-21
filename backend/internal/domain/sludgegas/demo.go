package sludgegas

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入厌氧消化沼气脱硫与 CHP 热电核销中文演示数据。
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
	now := time.Now().Truncate(time.Second)
	checkNormalAt := now.Add(-36 * time.Hour)
	tripAt := now.Add(-18 * time.Hour)
	recheckAt := now.Add(-2 * time.Hour)
	verifiedAt := now.Add(-12 * time.Hour)
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")

	tx := db
	for i, p := range plants {
		tag := fmt.Sprintf("P%d", i+1)

		dNormal := BiogasDigester{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND digester_code = ?", p.ID, "SG-DIG-"+tag+"-01").
			Attrs(BiogasDigester{
				PlantID:      p.ID,
				DigesterCode: "SG-DIG-" + tag + "-01",
				DigesterName: []string{"1号中温厌氧消化池及双膜气柜", "东区1号蛋形厌氧消化池"}[i],
				MaxH2sPpm:    200,
				MinCh4Pct:    55,
				Status:       StatusDigesterNormal,
			}).
			FirstOrCreate(&dNormal).Error; err != nil {
			return err
		}

		dFlared := BiogasDigester{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND digester_code = ?", p.ID, "SG-DIG-"+tag+"-02").
			Attrs(BiogasDigester{
				PlantID:      p.ID,
				DigesterCode: "SG-DIG-" + tag + "-02",
				DigesterName: []string{"2号高温厌氧消化池及干式脱硫塔", "东区2号高温厌氧消化池"}[i],
				MaxH2sPpm:    200,
				MinCh4Pct:    55,
				LastTripAt:   &tripAt,
				Status:       StatusDigesterFlared,
			}).
			FirstOrCreate(&dFlared).Error; err != nil {
			return err
		}

		dMaint := BiogasDigester{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND digester_code = ?", p.ID, "SG-DIG-"+tag+"-03").
			Attrs(BiogasDigester{
				PlantID:      p.ID,
				DigesterCode: "SG-DIG-" + tag + "-03",
				DigesterName: []string{"3号备勤厌氧消化池（检修）", "东区3号污泥浓缩消化罐"}[i],
				MaxH2sPpm:    180,
				MinCh4Pct:    58,
				Status:       StatusDigesterMaint,
			}).
			FirstOrCreate(&dMaint).Error; err != nil {
			return err
		}

		chkNormal := GasQualityCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "SG-CHK-"+tag+"-01").
			Attrs(GasQualityCheck{
				PlantID:       p.ID,
				DigesterID:    dNormal.ID,
				CheckNo:       "SG-CHK-" + tag + "-01",
				H2sPpm:        86,
				Ch4Pct:        62.4,
				Passed:        true,
				CheckedAt:     &checkNormalAt,
				Checker:       "脱硫化验员甲",
				CheckerUserID: 9791,
			}).
			FirstOrCreate(&chkNormal).Error; err != nil {
			return err
		}

		chkTrip := GasQualityCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "SG-CHK-"+tag+"-02").
			Attrs(GasQualityCheck{
				PlantID:       p.ID,
				DigesterID:    dFlared.ID,
				CheckNo:       "SG-CHK-" + tag + "-02",
				H2sPpm:        325,
				Ch4Pct:        57.8,
				Passed:        false,
				CheckedAt:     &tripAt,
				Checker:       "脱硫化验员乙",
				CheckerUserID: 9792,
			}).
			FirstOrCreate(&chkTrip).Error; err != nil {
			return err
		}

		if dFlared.LastTripID == 0 {
			if err := tx.Model(&BiogasDigester{}).
				Where("id = ? AND last_trip_id = 0", dFlared.ID).
				Updates(map[string]any{
					"last_trip_id": chkTrip.ID,
					"last_trip_at": tripAt,
				}).Error; err != nil {
				return err
			}
		}

		chkRecheck := GasQualityCheck{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND check_no = ?", p.ID, "SG-CHK-"+tag+"-03").
			Attrs(GasQualityCheck{
				PlantID:       p.ID,
				DigesterID:    dFlared.ID,
				CheckNo:       "SG-CHK-" + tag + "-03",
				H2sPpm:        64,
				Ch4Pct:        63.6,
				Passed:        true,
				CheckedAt:     &recheckAt,
				Checker:       "脱硫复测专员",
				CheckerUserID: 9793,
			}).
			FirstOrCreate(&chkRecheck).Error; err != nil {
			return err
		}

		chpDone := ChpRunLog{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND run_no = ?", p.ID, "SG-CHP-"+tag+"-01").
			Attrs(ChpRunLog{
				PlantID:        p.ID,
				DigesterID:     dNormal.ID,
				RunNo:          "SG-CHP-" + tag + "-01",
				PeriodMonth:    prevMonth,
				BiogasNm3:      48600,
				PowerKwh:       94280,
				HeatGj:         412.5,
				Operator:       "CHP值班主操",
				OperatorUserID: 9794,
				Reviewer:       "能源计量复核员",
				ReviewerUserID: 9795,
				Status:         StatusChpVerified,
				VerifiedAt:     &verifiedAt,
			}).
			FirstOrCreate(&chpDone).Error; err != nil {
			return err
		}

		chpPending := ChpRunLog{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND run_no = ?", p.ID, "SG-CHP-"+tag+"-02").
			Attrs(ChpRunLog{
				PlantID:        p.ID,
				DigesterID:     dNormal.ID,
				RunNo:          "SG-CHP-" + tag + "-02",
				PeriodMonth:    curMonth,
				BiogasNm3:      26400,
				PowerKwh:       51420,
				HeatGj:         226.8,
				Operator:       "CHP值班主操",
				OperatorUserID: 9794,
				Status:         StatusChpPending,
			}).
			FirstOrCreate(&chpPending).Error; err != nil {
			return err
		}

		resReq := GasResumeReq{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND resume_no = ?", p.ID, "SG-RES-"+tag+"-01").
			Attrs(GasResumeReq{
				PlantID:         p.ID,
				DigesterID:      dFlared.ID,
				ResumeNo:        "SG-RES-" + tag + "-01",
				RectifyNote:     "已完成2号干式脱硫塔氧化铁脱硫剂全量更换，排查并清洗沼气凝水排液阀，复测硫化氢降至64ppm、甲烷63.6%",
				Applicant:       "污泥车间整改负责人",
				ApplicantUserID: 9796,
				Status:          StatusResumePending,
			}).
			FirstOrCreate(&resReq).Error; err != nil {
			return err
		}
	}
	return nil
}
