package contractorhse

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入承包商 HSE 门禁中文演示数据。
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
		now := time.Now().Truncate(time.Second)
		futureDue := now.AddDate(1, 0, 0)
		expiredDue := now.AddDate(0, -1, 0)
		trainValid := now.AddDate(0, 6, 0)
		testedAt := now.Add(-48 * time.Hour)
		occurredGeneral := now.Add(-36 * time.Hour)
		suspendAt := now.Add(-24 * time.Hour)
		resumeSubmitAt := now.Add(-2 * time.Hour)

		activeNames := []string{"华水机电安装工程有限公司", "长江给排水施工有限公司"}
		suspendNames := []string{"宏达市政管网工程有限公司", "安泰水工防腐工程有限公司"}
		expiredNames := []string{"顺通土石方工程队", "新联管道检维修服务部"}
		passWorkers := []string{"张建国", "李志强"}
		failWorkers := []string{"王海涛", "赵明远"}

		for i, p := range plants {
			idx := i % 2
			tag := fmt.Sprintf("P%03d", p.ID)

			cActive := ContractorProfile{}
			if err := tx.Unscoped().
				Where("unit_code = ?", "CH-UNIT-"+tag+"-01").
				Attrs(ContractorProfile{
					PlantID:      p.ID,
					UnitCode:     "CH-UNIT-" + tag + "-01",
					UnitName:     activeNames[idx],
					LicenseNo:    fmt.Sprintf("JZ安许证字[2025]%03d1", p.ID),
					LicenseDueAt: &futureDue,
					PointsTotal:  3,
					Status:       StatusContractorActive,
				}).
				FirstOrCreate(&cActive).Error; err != nil {
				return err
			}

			cSuspended := ContractorProfile{}
			if err := tx.Unscoped().
				Where("unit_code = ?", "CH-UNIT-"+tag+"-02").
				Attrs(ContractorProfile{
					PlantID:       p.ID,
					UnitCode:      "CH-UNIT-" + tag + "-02",
					UnitName:      suspendNames[idx],
					LicenseNo:     fmt.Sprintf("JZ安许证字[2025]%03d2", p.ID),
					LicenseDueAt:  &futureDue,
					PointsTotal:   12,
					LastSuspendAt: &suspendAt,
					Status:        StatusContractorSuspended,
				}).
				FirstOrCreate(&cSuspended).Error; err != nil {
				return err
			}

			cExpired := ContractorProfile{}
			if err := tx.Unscoped().
				Where("unit_code = ?", "CH-UNIT-"+tag+"-03").
				Attrs(ContractorProfile{
					PlantID:      p.ID,
					UnitCode:     "CH-UNIT-" + tag + "-03",
					UnitName:     expiredNames[idx],
					LicenseNo:    fmt.Sprintf("JZ安许证字[2022]%03d3", p.ID),
					LicenseDueAt: &expiredDue,
					PointsTotal:  0,
					Status:       StatusContractorExpired,
				}).
				FirstOrCreate(&cExpired).Error; err != nil {
				return err
			}

			tPass := SafetyTraining{}
			if err := tx.Unscoped().
				Where("train_no = ?", "CH-TRN-"+tag+"-01").
				Attrs(SafetyTraining{
					PlantID:       p.ID,
					ContractorID:  cActive.ID,
					TrainNo:       "CH-TRN-" + tag + "-01",
					WorkerName:    passWorkers[idx],
					Score:         92,
					Passed:        true,
					ValidUntil:    &trainValid,
					TestedAt:      &testedAt,
					Trainer:       "安全培训专员",
					TrainerUserID: 9761,
					PermitStatus:  PermitIssued,
				}).
				FirstOrCreate(&tPass).Error; err != nil {
				return err
			}

			tFail := SafetyTraining{}
			if err := tx.Unscoped().
				Where("train_no = ?", "CH-TRN-"+tag+"-02").
				Attrs(SafetyTraining{
					PlantID:       p.ID,
					ContractorID:  cActive.ID,
					TrainNo:       "CH-TRN-" + tag + "-02",
					WorkerName:    failWorkers[idx],
					Score:         72,
					Passed:        false,
					ValidUntil:    &trainValid,
					TestedAt:      &testedAt,
					Trainer:       "安全培训专员",
					TrainerUserID: 9761,
					PermitStatus:  PermitBlocked,
				}).
				FirstOrCreate(&tFail).Error; err != nil {
				return err
			}

			vGen := ViolationRecord{}
			if err := tx.Unscoped().
				Where("record_no = ?", "CH-VIO-"+tag+"-01").
				Attrs(ViolationRecord{
					PlantID:        p.ID,
					ContractorID:   cActive.ID,
					RecordNo:       "CH-VIO-" + tag + "-01",
					Category:       ViolationGeneral,
					Points:         3,
					Detail:         "泵房检修区域未按规定设置硬质警戒围栏",
					OccurredAt:     &occurredGeneral,
					Reporter:       "现场安全巡检员",
					ReporterUserID: 9762,
					Status:         ViolationScored,
				}).
				FirstOrCreate(&vGen).Error; err != nil {
				return err
			}

			vRed := ViolationRecord{}
			if err := tx.Unscoped().
				Where("record_no = ?", "CH-VIO-"+tag+"-02").
				Attrs(ViolationRecord{
					PlantID:        p.ID,
					ContractorID:   cSuspended.ID,
					RecordNo:       "CH-VIO-" + tag + "-02",
					Category:       ViolationRedline,
					Points:         12,
					Detail:         "有限空间作业未执行气体检测与作业票审批即擅自下井",
					OccurredAt:     &suspendAt,
					Reporter:       "安环监察专员",
					ReporterUserID: 9763,
					Status:         ViolationSuspended,
				}).
				FirstOrCreate(&vRed).Error; err != nil {
				return err
			}

			if cSuspended.LastSuspendID == 0 {
				if err := tx.Model(&ContractorProfile{}).
					Where("id = ? AND last_suspend_id = 0", cSuspended.ID).
					Updates(map[string]any{
						"last_suspend_id": vRed.ID,
						"last_suspend_at": suspendAt,
					}).Error; err != nil {
					return err
				}
			}

			res := ResumeApproval{}
			if err := tx.Unscoped().
				Where("resume_no = ?", "CH-RES-"+tag+"-01").
				Attrs(ResumeApproval{
					PlantID:            p.ID,
					ContractorID:       cSuspended.ID,
					ResumeNo:           "CH-RES-" + tag + "-01",
					RectifySummary:     "已完成全员有限空间作业红线复训，补齐四合一气体检测仪并经安全监理复验合格",
					RectifyPassed:      true,
					SuspendViolationID: vRed.ID,
					SubmittedAt:        &resumeSubmitAt,
					Applicant:          "项目整改负责人",
					ApplicantUserID:    9764,
					Status:             ResumePending,
				}).
				FirstOrCreate(&res).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
