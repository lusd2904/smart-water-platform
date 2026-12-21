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
	if len(plants) == 0 {
		return nil
	}
	now := time.Now().Truncate(time.Second)
	checkNormalAt := now.Add(-36 * time.Hour)
	tripAt := now.Add(-18 * time.Hour)
	recheckAt := now.Add(-2 * time.Hour)
	verifiedAt := now.Add(-12 * time.Hour)
	curMonth := now.Format("2006-01")
	prevMonth := now.AddDate(0, -1, 0).Format("2006-01")

	normalNames := []string{"1号中温厌氧消化池及双膜气柜", "东区1号蛋形厌氧消化池"}
	flaredNames := []string{"2号高温厌氧消化池及干式脱硫塔", "东区2号高温厌氧消化池"}
	maintNames := []string{"3号备勤厌氧消化池（检修）", "东区3号污泥浓缩消化罐"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			dNormalCode := "SG-DIG-" + tag + "-01"
			dNormal := BiogasDigester{}
			if err := tx.Unscoped().
				Where("digester_code = ?", dNormalCode).
				Attrs(BiogasDigester{
					PlantID:      p.ID,
					DigesterCode: dNormalCode,
					DigesterName: normalNames[i%len(normalNames)],
					MaxH2sPpm:    200,
					MinCh4Pct:    55,
					Status:       StatusDigesterNormal,
				}).
				FirstOrCreate(&dNormal).Error; err != nil {
				return err
			}

			dFlaredCode := "SG-DIG-" + tag + "-02"
			dFlared := BiogasDigester{}
			if err := tx.Unscoped().
				Where("digester_code = ?", dFlaredCode).
				Attrs(BiogasDigester{
					PlantID:      p.ID,
					DigesterCode: dFlaredCode,
					DigesterName: flaredNames[i%len(flaredNames)],
					MaxH2sPpm:    200,
					MinCh4Pct:    55,
					LastTripAt:   &tripAt,
					Status:       StatusDigesterFlared,
				}).
				FirstOrCreate(&dFlared).Error; err != nil {
				return err
			}

			dMaintCode := "SG-DIG-" + tag + "-03"
			dMaint := BiogasDigester{}
			if err := tx.Unscoped().
				Where("digester_code = ?", dMaintCode).
				Attrs(BiogasDigester{
					PlantID:      p.ID,
					DigesterCode: dMaintCode,
					DigesterName: maintNames[i%len(maintNames)],
					MaxH2sPpm:    180,
					MinCh4Pct:    58,
					Status:       StatusDigesterMaint,
				}).
				FirstOrCreate(&dMaint).Error; err != nil {
				return err
			}

			chkNormalNo := "SG-CHK-" + tag + "-01"
			chkNormal := GasQualityCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkNormalNo).
				Attrs(GasQualityCheck{
					PlantID:       p.ID,
					DigesterID:    dNormal.ID,
					CheckNo:       chkNormalNo,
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

			chkTripNo := "SG-CHK-" + tag + "-02"
			chkTrip := GasQualityCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkTripNo).
				Attrs(GasQualityCheck{
					PlantID:       p.ID,
					DigesterID:    dFlared.ID,
					CheckNo:       chkTripNo,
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
				if err := tx.Unscoped().Model(&BiogasDigester{}).
					Where("id = ? AND last_trip_id = 0", dFlared.ID).
					Updates(map[string]any{
						"last_trip_id": chkTrip.ID,
						"last_trip_at": tripAt,
					}).Error; err != nil {
					return err
				}
			}

			chkRecheckNo := "SG-CHK-" + tag + "-03"
			chkRecheck := GasQualityCheck{}
			if err := tx.Unscoped().
				Where("check_no = ?", chkRecheckNo).
				Attrs(GasQualityCheck{
					PlantID:       p.ID,
					DigesterID:    dFlared.ID,
					CheckNo:       chkRecheckNo,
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

			chpDoneNo := "SG-CHP-" + tag + "-01"
			chpDone := ChpRunLog{}
			if err := tx.Unscoped().
				Where("run_no = ?", chpDoneNo).
				Attrs(ChpRunLog{
					PlantID:        p.ID,
					DigesterID:     dNormal.ID,
					RunNo:          chpDoneNo,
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

			chpPendingNo := "SG-CHP-" + tag + "-02"
			chpPending := ChpRunLog{}
			if err := tx.Unscoped().
				Where("run_no = ?", chpPendingNo).
				Attrs(ChpRunLog{
					PlantID:        p.ID,
					DigesterID:     dNormal.ID,
					RunNo:          chpPendingNo,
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

			resReqNo := "SG-RES-" + tag + "-01"
			resReq := GasResumeReq{}
			if err := tx.Unscoped().
				Where("resume_no = ?", resReqNo).
				Attrs(GasResumeReq{
					PlantID:         p.ID,
					DigesterID:      dFlared.ID,
					ResumeNo:        resReqNo,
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
	})
}
