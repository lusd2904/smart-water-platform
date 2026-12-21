package orgtraining

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func forbidden(s string) error       { return requestError{403, s} }
func conflict(s string) error        { return requestError{409, s} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func futureTime(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func oneOf(v string, allow ...string) bool {
	for _, a := range allow {
		if v == a {
			return true
		}
	}
	return false
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a := strings.TrimSpace(name)
	b := strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") ||
		strings.Contains(s, "duplicate entry") ||
		strings.Contains(s, "duplicate key") ||
		strings.Contains(s, "duplicated key") ||
		strings.Contains(s, "1062")
}

func createCourse(db *gorm.DB, plantIDs []uint, row *TrainCourse) error {
	if row == nil {
		return invalid("课程信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.CourseCode = strings.TrimSpace(row.CourseCode)
	row.CourseName = strings.TrimSpace(row.CourseName)
	row.Category = strings.TrimSpace(row.Category)
	if row.CourseCode == "" || len(row.CourseCode) > 64 {
		return invalid("课程编号不能为空且不超过64个字符")
	}
	if row.CourseName == "" || len(row.CourseName) > 128 {
		return invalid("课程名称不能为空且不超过128个字符")
	}
	if !oneOf(row.Category, "有限空间", "危化品", "电气高压", "工艺运维") {
		return invalid("课程类别仅支持：有限空间、危化品、电气高压、工艺运维")
	}
	if !finite(row.CreditHours) {
		return invalid("学时必须为大于 0 且不超过 500 的有效数值")
	}
	row.CreditHours = httputil.Round2(row.CreditHours)
	if row.CreditHours <= 0 || row.CreditHours > 500 {
		return invalid("学时必须为大于 0 且不超过 500 的有效数值")
	}
	if !finite(row.PassScore) {
		return invalid("及格分数必须在 60 到 100 之间")
	}
	row.PassScore = httputil.Round2(row.PassScore)
	if row.PassScore < 60 || row.PassScore > 100 {
		return invalid("及格分数必须在 60 到 100 之间")
	}
	row.ID = 0
	row.Status = "生效中"

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueErr(err) {
			return conflict("课程编号已存在")
		}
		return err
	}
	return nil
}

func createCert(db *gorm.DB, plantIDs []uint, row *PostCert) error {
	if row == nil {
		return invalid("岗位证书信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.CertNo = strings.TrimSpace(row.CertNo)
	row.StaffName = strings.TrimSpace(row.StaffName)
	row.StaffCode = strings.TrimSpace(row.StaffCode)
	if row.CertNo == "" || len(row.CertNo) > 64 {
		return invalid("证书编号不能为空且不超过64个字符")
	}
	if row.StaffName == "" || len(row.StaffName) > 64 {
		return invalid("持证人员姓名不能为空且不超过64个字符")
	}
	if row.StaffCode == "" || len(row.StaffCode) > 64 {
		return invalid("人员工号不能为空且不超过64个字符")
	}
	if row.CourseID == 0 {
		return invalid("必须关联实训课程")
	}
	if row.ValidUntil == nil || row.ValidUntil.IsZero() {
		return invalid("证书有效期截止时间不能为空")
	}

	now := time.Now()
	row.ID = 0
	row.LastLockID = 0
	row.LastLockAt = nil
	row.Locker = ""
	row.LockerUserID = 0
	row.Unlocker = ""
	row.UnlockerUserID = 0
	if !row.ValidUntil.After(now) {
		lockAt := now
		row.LastLockAt = &lockAt
		row.Status = "超期锁岗"
	} else {
		row.Status = "在岗有效"
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var course TrainCourse
		err := httputil.ApplyPlantScope(tx.Model(&TrainCourse{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ?", row.CourseID, row.PlantID).
			First(&course).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联实训课程不存在或不属于当前厂站")
			}
			return err
		}
		if course.Status != "生效中" {
			return invalid("关联实训课程已停用，无法核发证书")
		}
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("岗位证书编号已存在")
			}
			return err
		}
		return nil
	})
}

func lockCert(db *gorm.DB, id uint, plantIDs []uint, locker string, lockerID uint, now time.Time) (*PostCert, error) {
	if id == 0 {
		return nil, invalid("证书编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	locker = strings.TrimSpace(locker)
	if locker == "" || lockerID == 0 {
		return nil, invalid("无法识别当前锁岗操作人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated PostCert
	err := db.Transaction(func(tx *gorm.DB) error {
		var cert PostCert
		err := httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cert, id).Error
		if err != nil {
			return err
		}
		if cert.Status != "在岗有效" {
			return conflict("岗位证书未处于在岗有效状态，无法执行锁岗")
		}
		var maxExamID uint
		if err := httputil.ApplyPlantScope(tx.Model(&TrainExam{}), "plant_id", plantIDs).
			Where("cert_id = ? AND plant_id = ?", cert.ID, cert.PlantID).
			Select("COALESCE(MAX(id), 0)").
			Scan(&maxExamID).Error; err != nil {
			return err
		}
		nextLockID := maxExamID
		if nextLockID < cert.LastLockID {
			nextLockID = cert.LastLockID
		}
		lockAt := now
		if cert.LastLockAt != nil && cert.LastLockAt.After(lockAt) {
			lockAt = *cert.LastLockAt
		}
		res := httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", cert.ID, cert.PlantID, "在岗有效").
			Updates(map[string]any{
				"status":           "超期锁岗",
				"last_lock_id":     nextLockID,
				"last_lock_at":     lockAt,
				"locker":           locker,
				"locker_user_id":   lockerID,
				"unlocker":         "",
				"unlocker_user_id": 0,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("岗位证书状态已变化，无法重复锁岗")
		}
		return httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			First(&updated, cert.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func createExam(db *gorm.DB, plantIDs []uint, row *TrainExam, now time.Time) error {
	if row == nil {
		return invalid("考核记录不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ExamNo = strings.TrimSpace(row.ExamNo)
	row.Examiner = strings.TrimSpace(row.Examiner)
	if row.CertID == 0 {
		return invalid("必须关联岗位证书")
	}
	if row.ExamNo == "" || len(row.ExamNo) > 64 {
		return invalid("考核单号不能为空且不超过64个字符")
	}
	if row.Examiner == "" || row.ExaminerUserID == 0 {
		return invalid("无法识别当前考官身份")
	}
	if !finite(row.Score) || row.Score < 0 || row.Score > 100 {
		return invalid("考核成绩必须在 0 到 100 之间")
	}
	if row.TestedAt == nil {
		t := now
		row.TestedAt = &t
	} else if futureTime(row.TestedAt, now) {
		return invalid("考核时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var cert PostCert
		err := httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.CertID, row.PlantID).
			First(&cert).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联岗位证书不存在或不属于当前厂站")
			}
			return err
		}
		if cert.Status == "已注销" {
			return invalid("已注销岗位证书不允许登记考核")
		}
		if row.CourseID != 0 && row.CourseID != cert.CourseID {
			return invalid("考核课程必须与岗位证书对应课程一致")
		}
		var course TrainCourse
		err = httputil.ApplyPlantScope(tx.Model(&TrainCourse{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ?", cert.CourseID, row.PlantID).
			First(&course).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联实训课程不存在或不属于当前厂站")
			}
			return err
		}
		row.ID = 0
		row.CourseID = course.ID
		row.Score = math.Round(row.Score*100) / 100
		row.Passed = row.Score >= course.PassScore
		if row.Passed {
			row.Status = "合格"
		} else {
			row.Status = "不合格"
		}
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("考核单号已存在")
			}
			return err
		}
		return nil
	})
}

func unlockCert(db *gorm.DB, id uint, plantIDs []uint, unlocker string, unlockerID uint, now time.Time) (*PostCert, error) {
	if id == 0 {
		return nil, invalid("证书编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	unlocker = strings.TrimSpace(unlocker)
	if unlocker == "" || unlockerID == 0 {
		return nil, invalid("无法识别当前解锁复核人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated PostCert
	err := db.Transaction(func(tx *gorm.DB) error {
		var cert PostCert
		err := httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cert, id).Error
		if err != nil {
			return err
		}
		if cert.Status != "超期锁岗" {
			return conflict("岗位证书未处于超期锁岗状态，无法解锁")
		}
		if cert.LastLockAt == nil {
			return invalid("岗位证书缺少锁岗时间记录，无法校验复训时序")
		}
		if sameActor(unlockerID, cert.LockerUserID, unlocker, cert.Locker) {
			return invalid("解锁复核人与锁岗执行人必须为不同人员")
		}

		var latestExam TrainExam
		err = httputil.ApplyPlantScope(tx.Model(&TrainExam{}), "plant_id", plantIDs).
			Where("cert_id = ? AND plant_id = ? AND id > ? AND tested_at > ?", cert.ID, cert.PlantID, cert.LastLockID, *cert.LastLockAt).
			Order("tested_at DESC, id DESC").
			First(&latestExam).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少锁岗后的合格复训考核记录，禁止解锁")
			}
			return err
		}
		if latestExam.TestedAt == nil || !latestExam.TestedAt.After(*cert.LastLockAt) || latestExam.ID <= cert.LastLockID {
			return invalid("复训考核记录早于本次锁岗，禁止解锁")
		}
		if !latestExam.Passed {
			return invalid("锁岗后最新一次复训考核不合格，禁止解锁")
		}
		if sameActor(unlockerID, latestExam.ExaminerUserID, unlocker, latestExam.Examiner) {
			return invalid("解锁复核人与复训考官必须为不同人员")
		}

		base := now
		if cert.ValidUntil != nil && cert.ValidUntil.After(now) {
			base = *cert.ValidUntil
		}
		nextValid := base.AddDate(1, 0, 0)
		res := httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", cert.ID, cert.PlantID, "超期锁岗").
			Updates(map[string]any{
				"status":           "在岗有效",
				"valid_until":      nextValid,
				"unlocker":         unlocker,
				"unlocker_user_id": unlockerID,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("岗位证书状态已变化，无法重复解锁")
		}
		return httputil.ApplyPlantScope(tx.Model(&PostCert{}), "plant_id", plantIDs).
			First(&updated, cert.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func createFee(db *gorm.DB, plantIDs []uint, row *TeacherFee) error {
	if row == nil {
		return invalid("课时费申报信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.FeeNo = strings.TrimSpace(row.FeeNo)
	row.TeacherCode = strings.TrimSpace(row.TeacherCode)
	row.TeacherName = strings.TrimSpace(row.TeacherName)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.FeeNo == "" || len(row.FeeNo) > 64 {
		return invalid("课时费单号不能为空且不超过64个字符")
	}
	if row.TeacherCode == "" || len(row.TeacherCode) > 64 {
		return invalid("讲师工号不能为空且不超过64个字符")
	}
	if row.TeacherName == "" || len(row.TeacherName) > 64 {
		return invalid("讲师姓名不能为空且不超过64个字符")
	}
	if len(row.PeriodMonth) != 7 {
		return invalid("结算月份格式须为 YYYY-MM")
	}
	if _, err := time.Parse("2006-01", row.PeriodMonth); err != nil {
		return invalid("结算月份格式须为 YYYY-MM")
	}
	if !finite(row.Hours) {
		return invalid("授课课时必须为大于 0 且不超过 500 的有效数值")
	}
	row.Hours = httputil.Round2(row.Hours)
	if row.Hours <= 0 || row.Hours > 500 {
		return invalid("授课课时必须为大于 0 且不超过 500 的有效数值")
	}
	if !finite(row.HourlyRateYuan) {
		return invalid("课时单价必须为大于 0 且不超过 50000 元的有效数值")
	}
	row.HourlyRateYuan = httputil.Round2(row.HourlyRateYuan)
	if row.HourlyRateYuan <= 0 || row.HourlyRateYuan > 50000 {
		return invalid("课时单价必须为大于 0 且不超过 50000 元的有效数值")
	}
	if row.Applicant == "" || row.ApplicantUserID == 0 {
		return invalid("无法识别当前申报人身份")
	}

	row.ID = 0
	row.TotalYuan = httputil.Round2(row.Hours * row.HourlyRateYuan)
	if !finite(row.TotalYuan) || row.TotalYuan <= 0 {
		return invalid("课时费合计金额必须大于 0")
	}
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = "待审批"

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueErr(err) {
			return conflict("该讲师当月课时费已申报或单号已存在，禁止重复发薪")
		}
		return err
	}
	return nil
}

func approveFee(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*TeacherFee, error) {
	if id == 0 {
		return nil, invalid("课时费单据编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别当前审批人身份")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated TeacherFee
	err := db.Transaction(func(tx *gorm.DB) error {
		var fee TeacherFee
		err := httputil.ApplyPlantScope(tx.Model(&TeacherFee{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&fee, id).Error
		if err != nil {
			return err
		}
		if fee.Status != "待审批" {
			return conflict("课时费单据已拨付或状态已变化")
		}
		if sameActor(approverID, fee.ApplicantUserID, approver, fee.Applicant) {
			return invalid("审批人与申报人必须为不同人员")
		}
		approvedAt := now
		res := httputil.ApplyPlantScope(tx.Model(&TeacherFee{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", fee.ID, fee.PlantID, "待审批").
			Updates(map[string]any{
				"status":           "已拨付",
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("课时费单据状态已变化，无法重复拨付")
		}
		return httputil.ApplyPlantScope(tx.Model(&TeacherFee{}), "plant_id", plantIDs).
			First(&updated, fee.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
