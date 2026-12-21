package labaccr

import (
	"errors"
	"math"
	"net/http"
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

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func sameActor(uidA, uidB uint, nameA, nameB string) bool {
	if uidA > 0 && uidB > 0 && uidA == uidB {
		return true
	}
	a := strings.TrimSpace(nameA)
	b := strings.TrimSpace(nameB)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func calcVerdict(zScore float64) string {
	az := math.Abs(zScore)
	if az <= 2 {
		return VerdictSatisfactory
	}
	if az < 3 {
		return VerdictQuestionable
	}
	return VerdictUnsatisfactory
}

func validNotFuture(t time.Time) bool {
	return !t.IsZero() && !t.After(time.Now().Add(time.Minute))
}

// CreateScope 新增 CMA/CNAS 认可项目，强制初始状态为认可有效。
func CreateScope(db *gorm.DB, plantIDs []uint, row *AccrScope) error {
	if db == nil || row == nil {
		return invalid("认可项目信息无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ScopeCode = strings.TrimSpace(row.ScopeCode)
	row.ItemName = strings.TrimSpace(row.ItemName)
	row.MethodStd = strings.TrimSpace(row.MethodStd)
	if row.PlantID == 0 || row.ScopeCode == "" || row.ItemName == "" || row.MethodStd == "" {
		return invalid("认可项目编码、检测项目与方法标准不能为空")
	}
	row.ID = 0
	row.LastSuspendID = 0
	row.LastSuspendAt = nil
	row.Status = ScopeStatusValid
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateBlindTest 录入盲样考核记录；服务端自动判定结论，|Z|>=3 时事务内自动锁证暂停签发。
func CreateBlindTest(db *gorm.DB, plantIDs []uint, row *BlindTest) error {
	if db == nil || row == nil {
		return invalid("盲样考核信息无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.TestNo = strings.TrimSpace(row.TestNo)
	row.Tester = strings.TrimSpace(row.Tester)
	if row.PlantID == 0 || row.ScopeID == 0 || row.TestNo == "" || !finite(row.ZScore) || row.Tester == "" {
		return invalid("盲样考核参数无效")
	}
	if row.TestedAt == nil {
		now := time.Now()
		row.TestedAt = &now
	}
	if !validNotFuture(*row.TestedAt) {
		return invalid("盲样考核时间不得晚于当前时间")
	}
	row.ID = 0
	row.Verdict = calcVerdict(row.ZScore)

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var scope AccrScope
		if err := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&scope, "id = ? AND plant_id = ?", row.ScopeID, row.PlantID).Error; err != nil {
			return err
		}
		if scope.Status == ScopeStatusRevoked {
			return invalid("已注销认可项目禁止录入盲样考核")
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		if math.Abs(row.ZScore) >= 3 {
			suspendAt := *row.TestedAt
			if scope.LastSuspendAt != nil && scope.LastSuspendAt.After(suspendAt) {
				suspendAt = *scope.LastSuspendAt
			}
			suspendID := row.ID
			if scope.LastSuspendID > suspendID {
				suspendID = scope.LastSuspendID
			}
			res := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", scope.ID, row.PlantID, ScopeStatusRevoked).
				Updates(map[string]any{
					"status":          ScopeStatusSuspended,
					"last_suspend_id": suspendID,
					"last_suspend_at": &suspendAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("认可项目状态已变化，无法执行盲样暂停锁证")
			}
		}
		return nil
	})
}

// CreateDeviation 提交检测方法偏离申请。
func CreateDeviation(db *gorm.DB, plantIDs []uint, row *MethodDeviation) error {
	if db == nil || row == nil {
		return invalid("方法偏离申请无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.DevNo = strings.TrimSpace(row.DevNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.TempMeasure = strings.TrimSpace(row.TempMeasure)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.ScopeID == 0 || row.DevNo == "" || row.Reason == "" || row.TempMeasure == "" || row.Proposer == "" {
		return invalid("方法偏离编号、偏离原因、临时质控措施及申请人不能为空")
	}
	row.ID = 0
	row.Status = DeviationStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var scope AccrScope
		if err := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&scope, "id = ? AND plant_id = ?", row.ScopeID, row.PlantID).Error; err != nil {
			return err
		}
		if scope.Status == ScopeStatusRevoked {
			return invalid("已注销认可项目禁止发起方法偏离申请")
		}
		return tx.Create(row).Error
	})
}

// ApproveDeviation 审批方法偏离（默认批准生效，reject=true 时驳回）：暂停签发项目禁止审批，强制异人双签与条件更新。
func ApproveDeviation(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, reject bool, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("方法偏离编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前审批人")
	}
	if !validNotFuture(at) {
		return invalid("审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var dev MethodDeviation
		if err := httputil.ApplyPlantScope(tx.Model(&MethodDeviation{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&dev, id).Error; err != nil {
			return err
		}
		if dev.Status != DeviationStatusPending {
			return invalid("该方法偏离申请已处理")
		}
		if sameActor(approverID, dev.ProposerUserID, approver, dev.Proposer) {
			return invalid("审批人与申请人必须为不同人员")
		}
		var scope AccrScope
		if err := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&scope, "id = ? AND plant_id = ?", dev.ScopeID, dev.PlantID).Error; err != nil {
			return err
		}
		if !reject {
			if scope.Status == ScopeStatusSuspended {
				return invalid("盲样暂停签发项目禁止批准方法偏离生效")
			}
			if scope.Status != ScopeStatusValid {
				return invalid("仅认可有效项目允许批准方法偏离生效")
			}
		} else if scope.Status != ScopeStatusValid && scope.Status != ScopeStatusSuspended {
			return invalid("仅认可有效或暂停签发项目允许驳回待批方法偏离")
		}
		nextStatus := DeviationStatusActive
		if reject {
			nextStatus = DeviationStatusRejected
		}
		res := httputil.ApplyPlantScope(tx.Model(&MethodDeviation{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", dev.ID, dev.PlantID, DeviationStatusPending).
			Updates(map[string]any{
				"status":           nextStatus,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("方法偏离申请状态已变化")
		}
		return nil
	})
}

// CreateResume 提交盲样暂停后的复测恢复签发申请。
func CreateResume(db *gorm.DB, plantIDs []uint, row *ResumeRequest) error {
	if db == nil || row == nil {
		return invalid("恢复签发申请无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ResumeNo = strings.TrimSpace(row.ResumeNo)
	row.RectifyDesc = strings.TrimSpace(row.RectifyDesc)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.ScopeID == 0 || row.ResumeNo == "" || row.RectifyDesc == "" || row.Applicant == "" {
		return invalid("恢复申请编号、整改说明及申请人不能为空")
	}
	row.ID = 0
	row.Status = ResumeStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var scope AccrScope
		if err := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&scope, "id = ? AND plant_id = ?", row.ScopeID, row.PlantID).Error; err != nil {
			return err
		}
		if scope.Status != ScopeStatusSuspended {
			return invalid("仅盲样暂停签发项目可提交恢复签发申请")
		}
		return tx.Create(row).Error
	})
}

// ApproveResume 双签审批恢复签发：
// 1) 项目当前必须为盲样暂停签发；
// 2) 必须存在同 scope_id、同 plant_id 的盲样记录满足 verdict='满意' AND tested_at > last_suspend_at AND id > last_suspend_id；
// 3) 审批人不同于申请人且不同于该满意复测盲样检测人；
// 4) 事务内条件更新 resumes 与 scopes 并严格校验 RowsAffected == 1。
func ApproveResume(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("恢复签发申请编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前审批人")
	}
	if !validNotFuture(at) {
		return invalid("审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var req ResumeRequest
		if err := httputil.ApplyPlantScope(tx.Model(&ResumeRequest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, id).Error; err != nil {
			return err
		}
		if req.Status != ResumeStatusPending {
			return invalid("该恢复签发申请已处理")
		}
		if sameActor(approverID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("审批人与申请人必须为不同人员")
		}
		var scope AccrScope
		if err := httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&scope, "id = ? AND plant_id = ?", req.ScopeID, req.PlantID).Error; err != nil {
			return err
		}
		if scope.Status != ScopeStatusSuspended {
			return invalid("项目当前并非盲样暂停签发状态")
		}
		if scope.LastSuspendID == 0 || scope.LastSuspendAt == nil || scope.LastSuspendAt.IsZero() {
			return invalid("缺少有效的盲样暂停锁证基准，禁止恢复签发")
		}

		var latestRetest BlindTest
		err := httputil.ApplyPlantScope(tx.Model(&BlindTest{}), "plant_id", plantIDs).
			Where("scope_id = ? AND plant_id = ? AND tested_at > ? AND id > ?",
				scope.ID, req.PlantID, *scope.LastSuspendAt, scope.LastSuspendID).
			Order("tested_at DESC, id DESC").
			First(&latestRetest).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("未找到暂停后合格复测盲样记录，禁止恢复签发")
			}
			return err
		}
		if latestRetest.TestedAt == nil || !latestRetest.TestedAt.After(*scope.LastSuspendAt) || latestRetest.ID <= scope.LastSuspendID {
			return invalid("复测盲样不满足暂停后严格单调复测要求，禁止恢复签发")
		}
		if latestRetest.Verdict != VerdictSatisfactory {
			return invalid("暂停后最新一次盲样考核结论非满意，禁止恢复签发")
		}
		if sameActor(approverID, latestRetest.TesterUserID, approver, latestRetest.Tester) {
			return invalid("审批人与复测盲样检测人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ResumeRequest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, ResumeStatusPending).
			Updates(map[string]any{
				"status":           ResumeStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("恢复签发申请状态已变化")
		}

		res = httputil.ApplyPlantScope(tx.Model(&AccrScope{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", scope.ID, req.PlantID, ScopeStatusSuspended).
			Update("status", ScopeStatusValid)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("认可项目状态已变化，恢复签发失败")
		}
		return nil
	})
}
