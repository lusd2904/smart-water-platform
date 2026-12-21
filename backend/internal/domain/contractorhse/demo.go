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
	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil {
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

	tx := db
	for i, p := range plants {
		tag := fmt.Sprintf("P%d", i+1)

		cActive := ContractorProfile{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND unit_code = ?", p.ID, "CH-UNIT-"+tag+"-01").
			Attrs(ContractorProfile{
				PlantID:      p.ID,
				UnitCode:     "CH-UNIT-" + tag + "-01",
				UnitName:     []string{"华水机电安装工程有限公司", "长江给排水施工有限公司"}[i],
				LicenseNo:    fmt.Sprintf("JZ安许证字[2025]00%d1", i+1),
				LicenseDueAt: &futureDue,
				PointsTotal:  3,
				Status:       StatusContractorActive,
			}).
			FirstOrCreate(&cActive).Error; err != nil {
			return err
		}

		cSuspended := ContractorProfile{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND unit_code = ?", p.ID, "CH-UNIT-"+tag+"-02").
			Attrs(ContractorProfile{
				PlantID:       p.ID,
				UnitCode:      "CH-UNIT-" + tag + "-02",
				UnitName:      []string{"宏达市政管网工程有限公司", "安泰水工防腐工程有限公司"}[i],
				LicenseNo:     fmt.Sprintf("JZ安许证字[2025]00%d2", i+1),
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
			Where("plant_id = ? AND unit_code = ?", p.ID, "CH-UNIT-"+tag+"-03").
			Attrs(ContractorProfile{
				PlantID:      p.ID,
				UnitCode:     "CH-UNIT-" + tag + "-03",
				UnitName:     []string{"顺通土石方工程队", "新联管道检维修服务部"}[i],
				LicenseNo:    fmt.Sprintf("JZ安许证字[2022]00%d3", i+1),
				LicenseDueAt: &expiredDue,
				PointsTotal:  0,
				Status:       StatusContractorExpired,
			}).
			FirstOrCreate(&cExpired).Error; err != nil {
			return err
		}

		tPass := SafetyTraining{}
		if err := tx.Unscoped().
			Where("plant_id = ? AND train_no = ?", p.ID, "CH-TRN-"+tag+"-01").
			Attrs(SafetyTraining{
				PlantID:       p.ID,
				ContractorID:  cActive.ID,
				TrainNo:       "CH-TRN-" + tag + "-01",
				WorkerName:    []string{"张建国", "李志强"}[i],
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
			Where("plant_id = ? AND train_no = ?", p.ID, "CH-TRN-"+tag+"-02").
			Attrs(SafetyTraining{
				PlantID:       p.ID,
				ContractorID:  cActive.ID,
				TrainNo:       "CH-TRN-" + tag + "-02",
				WorkerName:    []string{"王海涛", "赵明远"}[i],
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
			Where("plant_id = ? AND record_no = ?", p.ID, "CH-VIO-"+tag+"-01").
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
			Where("plant_id = ? AND record_no = ?", p.ID, "CH-VIO-"+tag+"-02").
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
			Where("plant_id = ? AND resume_no = ?", p.ID, "CH-RES-"+tag+"-01").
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
}
