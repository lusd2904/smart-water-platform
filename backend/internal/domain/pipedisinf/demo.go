package pipedisinf

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 在单一事务内幂等写入供水管网试压消毒浸泡、连续两次水质化验与并网三方双签演示数据。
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

	now := time.Now().UTC()
	testFailAt := now.Add(-72 * time.Hour)
	testPassAt := now.Add(-36 * time.Hour)
	labFailAt := now.Add(-24 * time.Hour)
	labPass1At := now.Add(-12 * time.Hour)
	labPass2At := now.Add(-4 * time.Hour)
	sec2TestAt := now.Add(-20 * time.Hour)
	sec2LabAt := now.Add(-6 * time.Hour)

	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Where("biz_type IN ?", []string{"supply", "water_supply"}).Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		if len(plants) == 0 {
			if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
				return err
			}
		}
		if len(plants) == 0 {
			return nil
		}

		for _, p := range plants {
			plantLabel := strings.TrimSpace(p.ShortName)
			if plantLabel == "" {
				plantLabel = strings.TrimSpace(p.Name)
			}
			if plantLabel == "" {
				plantLabel = fmt.Sprintf("供水厂#%d", p.ID)
			}

			inspectorName := "试压检验员赵明"
			inspectorUID := 8601 + p.ID
			analystName := "水质化验员林芳"
			analystUID := 8611 + p.ID
			creatorName := "管网工程师陈伟"
			creatorUID := 8621 + p.ID

			// 1. 管段一（复检整改锁定 -> 已完成复检试压合格 + 连续两次末梢化验合格，待第四方核准并网）
			sec1Code := fmt.Sprintf("PD-SEC-T86-P%d-01", p.ID)
			sec1 := PipeSection{}
			if err := tx.Unscoped().
				Where("section_code = ?", sec1Code).
				Attrs(PipeSection{
					SectionCode:   sec1Code,
					PlantID:       p.ID,
					RoadName:      fmt.Sprintf("%s滨江大道DN600供水主干管大修段", plantLabel),
					DNMm:          600,
					LengthM:       850.00,
					WorkMpa:       0.60,
					Status:        SectionStatusLocked,
					Creator:       creatorName,
					CreatorUserID: creatorUID,
				}).
				FirstOrCreate(&sec1).Error; err != nil {
				return err
			}

			// 1.1 历史不合格试压记录（触发过试压失败基线）
			tFailNo := fmt.Sprintf("PD-TST-T86-P%d-F1", p.ID)
			tFail := PressureDisinf{}
			if err := tx.Unscoped().
				Where("test_no = ?", tFailNo).
				Attrs(PressureDisinf{
					TestNo:          tFailNo,
					SectionID:       sec1.ID,
					PlantID:         p.ID,
					TestMpa:         0.85,
					DropMpa:         0.08,
					SoakHours:       20.00,
					ChlorineMgL:     18.50,
					Passed:          false,
					TestedAt:        &testFailAt,
					Inspector:       inspectorName,
					InspectorUserID: inspectorUID,
					Remark:          "初检试验压力 0.85 MPa 低于 1.5 倍工作压力（0.90 MPa）且压降超标，系统自动锁定待返工复检。",
				}).
				FirstOrCreate(&tFail).Error; err != nil {
				return err
			}
			if sec1.LastTestFailID == 0 && tFail.ID > 0 {
				if err := tx.Model(&PipeSection{}).
					Where("id = ? AND plant_id = ? AND last_test_fail_id = 0", sec1.ID, p.ID).
					Updates(map[string]any{
						"last_test_fail_id": tFail.ID,
						"last_test_fail_at": &testFailAt,
					}).Error; err != nil {
					return err
				}
			}

			// 1.2 整改复检合格试压与高氯浸泡记录
			tPassNo := fmt.Sprintf("PD-TST-T86-P%d-P1", p.ID)
			tPass := PressureDisinf{}
			if err := tx.Unscoped().
				Where("test_no = ?", tPassNo).
				Attrs(PressureDisinf{
					TestNo:          tPassNo,
					SectionID:       sec1.ID,
					PlantID:         p.ID,
					TestMpa:         0.95,
					DropMpa:         0.02,
					SoakHours:       26.00,
					ChlorineMgL:     25.00,
					Passed:          true,
					TestedAt:        &testPassAt,
					Inspector:       inspectorName,
					InspectorUserID: inspectorUID,
					Remark:          "更换法兰胶圈后复检稳压 0.95 MPa（压降 0.02 MPa），高氯 25 mg/L 浸泡 26 小时达标。",
				}).
				FirstOrCreate(&tPass).Error; err != nil {
				return err
			}

			// 1.3 历史不合格冲洗水质化验单（触发过化验失败基线）
			lFailNo := fmt.Sprintf("PD-LAB-T86-P%d-F1", p.ID)
			lFail := FlushLabSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", lFailNo).
				Attrs(FlushLabSample{
					SampleNo:         lFailNo,
					SectionID:        sec1.ID,
					PlantID:          p.ID,
					TurbidityNtu:     1.45,
					ResidualClMgL:    0.55,
					ColiformDetected: false,
					Passed:           false,
					SampledAt:        &labFailAt,
					Analyst:          analystName,
					AnalystUserID:    analystUID,
					Remark:           "首次冲洗末梢浊度 1.45 NTU 超标，责令延长大流速冲洗并重新连检两次。",
				}).
				FirstOrCreate(&lFail).Error; err != nil {
				return err
			}
			if sec1.LastLabFailID == 0 && lFail.ID > 0 {
				if err := tx.Model(&PipeSection{}).
					Where("id = ? AND plant_id = ? AND last_lab_fail_id = 0", sec1.ID, p.ID).
					Updates(map[string]any{
						"last_lab_fail_id": lFail.ID,
						"last_lab_fail_at": &labFailAt,
					}).Error; err != nil {
					return err
				}
			}

			// 1.4 复冲洗后第 1 次合格末梢水质化验单
			lPass1No := fmt.Sprintf("PD-LAB-T86-P%d-P1", p.ID)
			lPass1 := FlushLabSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", lPass1No).
				Attrs(FlushLabSample{
					SampleNo:         lPass1No,
					SectionID:        sec1.ID,
					PlantID:          p.ID,
					TurbidityNtu:     0.42,
					ResidualClMgL:    0.85,
					ColiformDetected: false,
					Passed:           true,
					SampledAt:        &labPass1At,
					Analyst:          analystName,
					AnalystUserID:    analystUID,
					Remark:           "复冲洗后第一次末梢采样浊度 0.42 NTU、余氯 0.85 mg/L、大肠菌群未检出，合格。",
				}).
				FirstOrCreate(&lPass1).Error; err != nil {
				return err
			}

			// 1.5 复冲洗后第 2 次合格末梢水质化验单（满足连续两次合格门禁）
			lPass2No := fmt.Sprintf("PD-LAB-T86-P%d-P2", p.ID)
			lPass2 := FlushLabSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", lPass2No).
				Attrs(FlushLabSample{
					SampleNo:         lPass2No,
					SectionID:        sec1.ID,
					PlantID:          p.ID,
					TurbidityNtu:     0.35,
					ResidualClMgL:    0.78,
					ColiformDetected: false,
					Passed:           true,
					SampledAt:        &labPass2At,
					Analyst:          analystName,
					AnalystUserID:    analystUID,
					Remark:           "间隔 8 小时第二次末梢复测浊度 0.35 NTU、余氯 0.78 mg/L、大肠菌群未检出，连续双检合格。",
				}).
				FirstOrCreate(&lPass2).Error; err != nil {
				return err
			}

			// 1.6 待三方异人双签核准的并网通水许可单
			prmNo := fmt.Sprintf("PD-PRM-T86-P%d-01", p.ID)
			prm := TieInPermit{}
			if err := tx.Unscoped().
				Where("permit_no = ?", prmNo).
				Attrs(TieInPermit{
					PermitNo:      prmNo,
					SectionID:     sec1.ID,
					PlantID:       p.ID,
					TieInNote:     "已完成返工试压浸泡合格及冲洗后连续两次末梢水质化验达标，申请核准并网通水。",
					Status:        PermitStatusPending,
					Creator:       creatorName,
					CreatorUserID: creatorUID,
				}).
				FirstOrCreate(&prm).Error; err != nil {
				return err
			}

			// 2. 管段二（待试压消毒状态：已完成试压浸泡与 1 次化验，待补录第 2 次连续合格化验）
			sec2Code := fmt.Sprintf("PD-SEC-T86-P%d-02", p.ID)
			sec2 := PipeSection{}
			if err := tx.Unscoped().
				Where("section_code = ?", sec2Code).
				Attrs(PipeSection{
					SectionCode:   sec2Code,
					PlantID:       p.ID,
					RoadName:      fmt.Sprintf("%s高新二路DN800新建输水干管", plantLabel),
					DNMm:          800,
					LengthM:       1200.00,
					WorkMpa:       0.80,
					Status:        SectionStatusPending,
					Creator:       creatorName,
					CreatorUserID: creatorUID,
				}).
				FirstOrCreate(&sec2).Error; err != nil {
				return err
			}

			tSec2No := fmt.Sprintf("PD-TST-T86-P%d-S2", p.ID)
			tSec2 := PressureDisinf{}
			if err := tx.Unscoped().
				Where("test_no = ?", tSec2No).
				Attrs(PressureDisinf{
					TestNo:          tSec2No,
					SectionID:       sec2.ID,
					PlantID:         p.ID,
					TestMpa:         1.25,
					DropMpa:         0.03,
					SoakHours:       25.50,
					ChlorineMgL:     24.00,
					Passed:          true,
					TestedAt:        &sec2TestAt,
					Inspector:       inspectorName,
					InspectorUserID: inspectorUID,
					Remark:          "新建 DN800 输水干管一次试压 1.25 MPa 及高氯浸泡 25.5 小时达标。",
				}).
				FirstOrCreate(&tSec2).Error; err != nil {
				return err
			}

			lSec2No := fmt.Sprintf("PD-LAB-T86-P%d-S2", p.ID)
			lSec2 := FlushLabSample{}
			if err := tx.Unscoped().
				Where("sample_no = ?", lSec2No).
				Attrs(FlushLabSample{
					SampleNo:         lSec2No,
					SectionID:        sec2.ID,
					PlantID:          p.ID,
					TurbidityNtu:     0.52,
					ResidualClMgL:    0.92,
					ColiformDetected: false,
					Passed:           true,
					SampledAt:        &sec2LabAt,
					Analyst:          analystName,
					AnalystUserID:    analystUID,
					Remark:           "第一次冲洗末梢化验合格，尚需间隔取样完成第二次化验后方可核准并网。",
				}).
				FirstOrCreate(&lSec2).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
