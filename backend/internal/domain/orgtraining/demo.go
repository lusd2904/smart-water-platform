package orgtraining

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等填充水务全员安全实训、持证锁岗与师资课时费中文演示数据。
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
	return polishDemoDataAt(db, time.Now())
}

func polishDemoDataAt(db *gorm.DB, now time.Time) error {
	periodMonth := now.Format("2006-01")
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			c1 := TrainCourse{}
			if err := tx.Unscoped().
				Where("course_code = ?", "OT-CS-"+tag+"-01").
				Attrs(TrainCourse{
					PlantID:     p.ID,
					CourseCode:  "OT-CS-" + tag + "-01",
					CourseName:  []string{"有限空间下井气体检测与应急救援实训", "泵站集水池有限空间监护实训"}[i],
					Category:    "有限空间",
					CreditHours: 8,
					PassScore:   80,
					Status:      "生效中",
				}).FirstOrCreate(&c1).Error; err != nil {
				return err
			}

			c2 := TrainCourse{}
			if err := tx.Unscoped().
				Where("course_code = ?", "OT-CS-"+tag+"-02").
				Attrs(TrainCourse{
					PlantID:     p.ID,
					CourseCode:  "OT-CS-" + tag + "-02",
					CourseName:  []string{"次氯酸钠与酸碱药剂投加安全实训", "配电室高压倒闸操作规范实训"}[i],
					Category:    []string{"危化品", "电气高压"}[i],
					CreditHours: 6,
					PassScore:   85,
					Status:      "生效中",
				}).FirstOrCreate(&c2).Error; err != nil {
				return err
			}

			validFuture := now.AddDate(0, 8, 0)
			cert1 := PostCert{}
			if err := tx.Unscoped().
				Where("cert_no = ?", "OT-CERT-"+tag+"-01").
				Attrs(PostCert{
					PlantID:    p.ID,
					CertNo:     "OT-CERT-" + tag + "-01",
					StaffName:  []string{"陈志强", "周文涛"}[i],
					StaffCode:  fmt.Sprintf("SW-OP-%03d", i*2+1),
					CourseID:   c1.ID,
					ValidUntil: &validFuture,
					Status:     "在岗有效",
				}).FirstOrCreate(&cert1).Error; err != nil {
				return err
			}

			expiredAt := now.AddDate(0, 0, -5)
			lockedAt := now.Add(-2 * time.Hour)
			cert2 := PostCert{}
			if err := tx.Unscoped().
				Where("cert_no = ?", "OT-CERT-"+tag+"-02").
				Attrs(PostCert{
					PlantID:      p.ID,
					CertNo:       "OT-CERT-" + tag + "-02",
					StaffName:    []string{"林海燕", "赵明宇"}[i],
					StaffCode:    fmt.Sprintf("SW-OP-%03d", i*2+2),
					CourseID:     c2.ID,
					ValidUntil:   &expiredAt,
					LastLockID:   0,
					LastLockAt:   &lockedAt,
					Locker:       "安全主管",
					LockerUserID: 7801,
					Status:       "超期锁岗",
				}).FirstOrCreate(&cert2).Error; err != nil {
				return err
			}

			testedAt := now.Add(-30 * time.Minute)
			exam := TrainExam{}
			if err := tx.Unscoped().
				Where("exam_no = ?", "OT-EX-"+tag+"-01").
				Attrs(TrainExam{
					PlantID:        p.ID,
					CertID:         cert2.ID,
					CourseID:       c2.ID,
					ExamNo:         "OT-EX-" + tag + "-01",
					Score:          92,
					Passed:         true,
					TestedAt:       &testedAt,
					Examiner:       "实训考官",
					ExaminerUserID: 7802,
					Status:         "合格",
				}).FirstOrCreate(&exam).Error; err != nil {
				return err
			}

			fee := TeacherFee{}
			teacherCode := fmt.Sprintf("SW-TCH-%03d", i+1)
			feeNo := "OT-FEE-" + tag + "-" + periodMonth
			if err := tx.Unscoped().
				Where("plant_id = ? AND teacher_code = ? AND period_month = ?", p.ID, teacherCode, periodMonth).
				Attrs(TeacherFee{
					PlantID:         p.ID,
					FeeNo:           feeNo,
					TeacherCode:     teacherCode,
					TeacherName:     []string{"王建国高工", "李秀兰讲师"}[i],
					PeriodMonth:     periodMonth,
					Hours:           12,
					HourlyRateYuan:  320,
					TotalYuan:       3840,
					Applicant:       "培训管理员",
					ApplicantUserID: 7803,
					Status:          "待审批",
				}).FirstOrCreate(&fee).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
