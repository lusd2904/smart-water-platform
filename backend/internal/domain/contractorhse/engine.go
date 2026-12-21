package contractorhse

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
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }

var writeMu sync.Mutex

// EnsureSchema 初始化承包商 HSE 门禁领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ContractorProfile{}, &SafetyTraining{}, &ViolationRecord{}, &ResumeApproval{})
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validCategory(cat string) bool {
	switch cat {
	case ViolationGeneral, ViolationSerious, ViolationRedline:
		return true
	default:
		return false
	}
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "error 1062") ||
		strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key")
}

func isLicenseValid(c *ContractorProfile, now time.Time) bool {
	return c != nil && c.LicenseDueAt != nil && c.LicenseDueAt.After(now)
}

// CreateContractor 登记承包商档案并按安许有效期自动判定准入或过期锁定状态。
func CreateContractor(db *gorm.DB, row *ContractorProfile, now time.Time) error {
	if db == nil || row == nil {
		return invalid("承包商参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.UnitCode = strings.TrimSpace(row.UnitCode)
	row.UnitName = strings.TrimSpace(row.UnitName)
	row.LicenseNo = strings.TrimSpace(row.LicenseNo)
	if row.UnitCode == "" || row.UnitName == "" || row.LicenseNo == "" {
		return invalid("承包商编码、名称与安全生产许可证号均为必填")
	}
	if row.LicenseDueAt == nil || row.LicenseDueAt.IsZero() {
		return invalid("安全生产许可证有效期不能为空")
	}
	if now.IsZero() {
		now = time.Now()
	}
	row.ID = 0
	row.PointsTotal = 0
	row.LastSuspendID = 0
	row.LastSuspendAt = nil
	if row.LicenseDueAt.After(now) {
		row.Status = StatusContractorActive
	} else {
		row.Status = StatusContractorExpired
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateTraining 办理人员三级安全教育考试并执行承包商资质/熔断门禁与成绩准入判定。
func CreateTraining(db *gorm.DB, row *SafetyTraining, now time.Time) error {
	if db == nil || row == nil {
		return invalid("培训记录参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.PlantID == 0 || row.ContractorID == 0 {
		return invalid("厂站或承包商编号无效")
	}
	row.TrainNo = strings.TrimSpace(row.TrainNo)
	row.WorkerName = strings.TrimSpace(row.WorkerName)
	row.Trainer = strings.TrimSpace(row.Trainer)
	if row.TrainNo == "" || row.WorkerName == "" {
		return invalid("培训单号与受训人员姓名不能为空")
	}
	if row.Trainer == "" {
		return invalid("无法识别当前培训登记人")
	}
	if math.IsNaN(row.Score) || math.IsInf(row.Score, 0) || row.Score < 0 || row.Score > 100 {
		return invalid("安全教育考试成绩必须在 0 到 100 之间")
	}
	if row.ValidUntil == nil || row.ValidUntil.IsZero() {
		return invalid("入场证有效期不能为空")
	}
	if row.TestedAt == nil || row.TestedAt.IsZero() {
		t := now
		row.TestedAt = &t
	} else if isFuture(row.TestedAt, now) {
		return invalid("考试时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	expiredLocked := false
	err := db.Transaction(func(tx *gorm.DB) error {
		var contractor ContractorProfile
		if err := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contractor, "id = ? AND plant_id = ?", row.ContractorID, row.PlantID).Error; err != nil {
			return err
		}
		if contractor.Status == StatusContractorSuspended {
			return invalid("承包商处于熔断停工状态，禁止办理三级教育入场证")
		}
		if contractor.Status == StatusContractorExpired {
			return invalid("承包商资质或安全生产许可证已过期锁定，禁止签发入场证")
		}
		if !isLicenseValid(&contractor, now) {
			res := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ?", contractor.ID, contractor.PlantID, StatusContractorActive).
				Update("status", StatusContractorExpired)
			if res.Error != nil {
				return res.Error
			}
			expiredLocked = true
			return nil
		}

		row.ID = 0
		row.Passed = row.Score >= trainingPassScore
		switch {
		case !row.Passed:
			row.PermitStatus = PermitBlocked
		case !row.ValidUntil.After(now):
			row.PermitStatus = PermitExpired
		default:
			row.PermitStatus = PermitIssued
		}
		return tx.Create(row).Error
	})
	if err != nil {
		return err
	}
	if expiredLocked {
		return invalid("承包商安全生产许可证已过期，已自动锁定为资质过期状态，禁止签发入场证")
	}
	return nil
}

// CreateViolation 登记违章记分并在事务内原子累加，累计满 12 分自动熔断停工。
func CreateViolation(db *gorm.DB, row *ViolationRecord, now time.Time) error {
	if db == nil || row == nil {
		return invalid("违章记录参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.PlantID == 0 || row.ContractorID == 0 {
		return invalid("厂站或承包商编号无效")
	}
	row.RecordNo = strings.TrimSpace(row.RecordNo)
	row.Category = strings.TrimSpace(row.Category)
	row.Detail = strings.TrimSpace(row.Detail)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.RecordNo == "" || row.Detail == "" {
		return invalid("违章单号与违章事实描述不能为空")
	}
	if !validCategory(row.Category) {
		return invalid("违章级别必须为一般违章、严重违章或红线违章")
	}
	if row.Points <= 0 || row.Points > suspendThreshold {
		return invalid("单次违章记分必须在 1 到 12 分之间")
	}
	if row.Category == ViolationRedline && row.Points != suspendThreshold {
		return invalid("红线违章记分必须固定为 12 分")
	}
	if row.Reporter == "" {
		return invalid("无法识别当前违章登记人")
	}
	if row.OccurredAt == nil || row.OccurredAt.IsZero() {
		t := now
		row.OccurredAt = &t
	} else if isFuture(row.OccurredAt, now) {
		return invalid("违章发生时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var contractor ContractorProfile
		if err := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contractor, "id = ? AND plant_id = ?", row.ContractorID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.Status = ViolationScored
		if err := tx.Create(row).Error; err != nil {
			return err
		}

		res := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ?", contractor.ID, row.PlantID).
			Update("points_total", gorm.Expr("points_total + ?", row.Points))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("承包商违章记分累加冲突")
		}

		var refreshed ContractorProfile
		if err := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
			First(&refreshed, "id = ? AND plant_id = ?", contractor.ID, row.PlantID).Error; err != nil {
			return err
		}
		if refreshed.PointsTotal >= suspendThreshold {
			suspendAt := now
			up := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ?", contractor.ID, row.PlantID).
				Updates(map[string]any{
					"status":          StatusContractorSuspended,
					"last_suspend_id": row.ID,
					"last_suspend_at": suspendAt,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("承包商熔断状态更新冲突")
			}
			vUp := httputil.ApplyPlantScope(tx.Model(&ViolationRecord{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ?", row.ID, row.PlantID).
				Update("status", ViolationSuspended)
			if vUp.Error != nil {
				return vUp.Error
			}
			if vUp.RowsAffected != 1 {
				return invalid("违章熔断状态更新冲突")
			}
			row.Status = ViolationSuspended
		}
		return nil
	})
}

// CreateResume 提交停工整改复工申请，自动绑定服务端提交时间与当前最新熔断快照。
func CreateResume(db *gorm.DB, row *ResumeApproval, now time.Time) error {
	if db == nil || row == nil {
		return invalid("复工申请参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.PlantID == 0 || row.ContractorID == 0 {
		return invalid("厂站或承包商编号无效")
	}
	row.ResumeNo = strings.TrimSpace(row.ResumeNo)
	row.RectifySummary = strings.TrimSpace(row.RectifySummary)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.ResumeNo == "" || row.RectifySummary == "" {
		return invalid("复工单号与整改情况说明不能为空")
	}
	if row.Applicant == "" {
		return invalid("无法识别当前复工申请人")
	}
	if row.SubmittedAt == nil || row.SubmittedAt.IsZero() {
		t := now
		row.SubmittedAt = &t
	} else if isFuture(row.SubmittedAt, now) {
		return invalid("整改提交时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var contractor ContractorProfile
		if err := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contractor, "id = ? AND plant_id = ?", row.ContractorID, row.PlantID).Error; err != nil {
			return err
		}
		row.ID = 0
		row.SuspendViolationID = contractor.LastSuspendID
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = ResumePending
		return tx.Create(row).Error
	})
}

// ApproveResume 执行停工复工异人双签审批（支持批准复工解锁或驳回）。
func ApproveResume(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, reject bool, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前审批人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ResumeApproval
		if err := httputil.ApplyPlantScope(tx.Model(&ResumeApproval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&r, id).Error; err != nil {
			return err
		}
		if r.Status != ResumePending {
			return invalid("复工申请单状态已变化，无法重复审批")
		}
		if sameActor(approverID, r.ApplicantUserID, approver, r.Applicant) {
			return invalid("复工审批人与整改申请人必须为不同人员")
		}

		if reject {
			res := httputil.ApplyPlantScope(tx.Model(&ResumeApproval{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, ResumePending).
				Updates(map[string]any{
					"status":           ResumeRejected,
					"approver":         approver,
					"approver_user_id": approverID,
					"approved_at":      now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("复工申请单状态更新冲突")
			}
			return nil
		}

		var contractor ContractorProfile
		if err := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&contractor, "id = ? AND plant_id = ?", r.ContractorID, r.PlantID).Error; err != nil {
			return err
		}
		if contractor.Status != StatusContractorSuspended {
			return invalid("仅处于熔断停工状态的承包商可办理复工解锁")
		}
		if !isLicenseValid(&contractor, now) {
			return invalid("承包商安全生产许可证已过期，无法复工解锁")
		}
		if !r.RectifyPassed {
			return invalid("整改验收未通过，禁止复工解锁")
		}
		if contractor.LastSuspendID == 0 || contractor.LastSuspendAt == nil {
			return invalid("缺少有效的熔断停工基线记录")
		}
		if r.SubmittedAt == nil || !r.SubmittedAt.After(*contractor.LastSuspendAt) {
			return invalid("整改申请提交时间早于或等于最近熔断时间，不得用于本次复工")
		}
		if r.SuspendViolationID == 0 || r.SuspendViolationID != contractor.LastSuspendID {
			return invalid("整改申请未关联最近一次熔断记录，不得用于本次复工")
		}

		resResume := httputil.ApplyPlantScope(tx.Model(&ResumeApproval{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, ResumePending).
			Updates(map[string]any{
				"status":           ResumeApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resResume.Error != nil {
			return resResume.Error
		}
		if resResume.RowsAffected != 1 {
			return invalid("复工申请单状态更新冲突")
		}

		resContractor := httputil.ApplyPlantScope(tx.Model(&ContractorProfile{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_suspend_id = ?", contractor.ID, r.PlantID, StatusContractorSuspended, contractor.LastSuspendID).
			Updates(map[string]any{
				"status":       StatusContractorActive,
				"points_total": 0,
			})
		if resContractor.Error != nil {
			return resContractor.Error
		}
		if resContractor.RowsAffected != 1 {
			return invalid("承包商复工状态更新冲突")
		}
		return nil
	})
}
