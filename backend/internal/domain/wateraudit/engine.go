package wateraudit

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
func invalid(msg string) error       { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error     { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error      { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 初始化城市供水水平衡测试与节水评定领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&BalancePlan{}, &BalanceRecord{}, &LeakRectify{}, &SavingCert{})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

const maxWaterVolumeM3 = 1e13

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a := strings.TrimSpace(name)
	b := strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validPeriodMonth(s string) bool {
	if len(s) != 7 || s[4] != '-' {
		return false
	}
	_, err := time.Parse("2006-01", s)
	return err == nil
}

func validLeakType(t string) bool {
	switch t {
	case LeakTypePhysical, LeakTypeBurst, LeakTypeApparent:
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
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") ||
		strings.Contains(s, "duplicate entry") ||
		strings.Contains(s, "error 1062")
}

// CreatePlan 登记城市供水水平衡测试计划。
func CreatePlan(db *gorm.DB, row *BalancePlan) error {
	if db == nil || row == nil {
		return invalid("水平衡测试计划参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.PlanCode = strings.TrimSpace(row.PlanCode)
	row.PlanName = strings.TrimSpace(row.PlanName)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlanCode == "" || row.PlanName == "" {
		return invalid("计划编码与计划名称不能为空")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("测试月份格式必须为 YYYY-MM")
	}
	if !finite(row.MaxLeakPct) || row.MaxLeakPct <= 0 || row.MaxLeakPct > 100 {
		return invalid("控制漏损率上限必须在 (0, 100] 区间内")
	}
	maxLeakPct := httputil.Round2(row.MaxLeakPct)
	if !finite(maxLeakPct) || maxLeakPct <= 0 || maxLeakPct > 100 {
		return invalid("控制漏损率上限舍入后必须在 (0, 100] 区间内")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前计划制单人")
	}

	row.ID = 0
	row.MaxLeakPct = maxLeakPct
	row.Status = PlanStatusTesting

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("计划编码已存在，请勿重复登记")
		}
		return err
	}
	return nil
}

// CreateBalance 登记供售水水平衡测试记录，自动核算漏损率并在事务内原子联动计划状态。
func CreateBalance(db *gorm.DB, row *BalanceRecord, now time.Time) error {
	if db == nil || row == nil {
		return invalid("水平衡测试记录参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.PlantID == 0 || row.PlanID == 0 {
		return invalid("厂站编号或测试计划编号无效")
	}
	row.RecordNo = strings.TrimSpace(row.RecordNo)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.RecordNo == "" {
		return invalid("测试核算单号不能为空")
	}
	if row.OperatorUserID == 0 || row.Operator == "" {
		return invalid("无法识别当前测试操作人")
	}
	if !finite(row.SupplyM3) || !finite(row.BilledM3) {
		return invalid("供水量与售水量必须为有效数值")
	}
	if row.SupplyM3 <= 0 || row.SupplyM3 > maxWaterVolumeM3 || row.BilledM3 < 0 || row.BilledM3 > row.SupplyM3 {
		return invalid("需满足供水量大于 0 且不超过合理上限，且 0 <= 售水量 <= 供水量")
	}
	supplyM3 := httputil.Round2(row.SupplyM3)
	billedM3 := httputil.Round2(row.BilledM3)
	if !finite(supplyM3) || !finite(billedM3) || supplyM3 <= 0 || billedM3 < 0 || billedM3 > supplyM3 {
		return invalid("供水量舍入后必须大于 0 且满足 0 <= 售水量 <= 供水量")
	}
	if row.TestedAt == nil || row.TestedAt.IsZero() {
		t := now
		row.TestedAt = &t
	} else if isFuture(row.TestedAt, now) {
		return invalid("测试时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var plan BalancePlan
		if err := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, "id = ? AND plant_id = ?", row.PlanID, row.PlantID).Error; err != nil {
			return err
		}
		if plan.Status == PlanStatusCompliant {
			return invalid("该测试计划已达标授牌，禁止继续录入测试记录")
		}

		rawLeakPct := (supplyM3 - billedM3) / supplyM3 * 100
		if !finite(rawLeakPct) {
			return invalid("漏损率计算异常，请核对供售水量")
		}
		leakPct := httputil.Round2(rawLeakPct)
		passed := leakPct <= plan.MaxLeakPct

		row.ID = 0
		row.SupplyM3 = supplyM3
		row.BilledM3 = billedM3
		row.LeakPct = leakPct
		row.Passed = passed

		nextPlanStatus := PlanStatusPending
		if passed {
			row.Status = BalanceStatusPassed
		} else {
			row.Status = BalanceStatusExceeded
			nextPlanStatus = PlanStatusRectifying
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("测试核算单号已存在，请勿重复提交")
			}
			return err
		}

		res := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status <> ?", plan.ID, row.PlantID, PlanStatusCompliant).
			Update("status", nextPlanStatus)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("测试计划状态联动更新冲突")
		}
		return nil
	})
}

// CreateLeak 登记供水管网漏点整改单。
func CreateLeak(db *gorm.DB, row *LeakRectify) error {
	if db == nil || row == nil {
		return invalid("漏点整改单参数无效")
	}
	if row.PlantID == 0 || row.PlanID == 0 {
		return invalid("厂站编号或测试计划编号无效")
	}
	row.LeakNo = strings.TrimSpace(row.LeakNo)
	row.LeakType = strings.TrimSpace(row.LeakType)
	row.Location = strings.TrimSpace(row.Location)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.LeakNo == "" || row.Location == "" {
		return invalid("漏点单号与漏点位置不能为空")
	}
	if !validLeakType(row.LeakType) {
		return invalid("漏损类型必须为物理暗漏、明漏爆管或表观误差")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前漏点登记人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var plan BalancePlan
		if err := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, "id = ? AND plant_id = ?", row.PlanID, row.PlantID).Error; err != nil {
			return err
		}
		if plan.Status == PlanStatusCompliant {
			return invalid("该测试计划已达标授牌，禁止继续登记漏点整改单")
		}

		row.ID = 0
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.ReviewNote = ""
		row.ClosedAt = nil
		row.Status = LeakStatusOpen
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("漏点整改单号已存在，请勿重复登记")
			}
			return err
		}
		return nil
	})
}

// CloseLeak 执行漏点整改异人复核销号。
func CloseLeak(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, reviewNote string, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	reviewNote = strings.TrimSpace(reviewNote)
	if reviewerID == 0 || reviewer == "" {
		return invalid("无法识别当前复核销号人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var leak LeakRectify
		if err := httputil.ApplyPlantScope(tx.Model(&LeakRectify{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&leak, id).Error; err != nil {
			return err
		}
		if leak.Status != LeakStatusOpen {
			return invalid("该漏点整改单已销号或状态已变化，无法重复销号")
		}
		if sameActor(reviewerID, leak.CreatorUserID, reviewer, leak.Creator) {
			return invalid("漏点复核销号人与登记人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&LeakRectify{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", leak.ID, leak.PlantID, LeakStatusOpen).
			Updates(map[string]any{
				"status":           LeakStatusClosed,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"review_note":      reviewNote,
				"closed_at":        now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("漏点销号状态更新冲突")
		}
		return nil
	})
}

// CreateCert 提交节水型水厂评定授牌申请。
func CreateCert(db *gorm.DB, row *SavingCert) error {
	if db == nil || row == nil {
		return invalid("节水评定申请参数无效")
	}
	if row.PlantID == 0 || row.PlanID == 0 {
		return invalid("厂站编号或测试计划编号无效")
	}
	row.CertNo = strings.TrimSpace(row.CertNo)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.CertNo == "" {
		return invalid("节水评定单号不能为空")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前评定申请人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var plan BalancePlan
		if err := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, "id = ? AND plant_id = ?", row.PlanID, row.PlantID).Error; err != nil {
			return err
		}
		if plan.Status == PlanStatusCompliant {
			return invalid("该测试计划已达标授牌，请勿重复发起评定申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = CertStatusPending
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("节水评定单号已存在，请勿重复提交")
			}
			return err
		}
		return nil
	})
}

// ApproveCert 审批节水型水厂授牌，事务内锁定计划并执行漏点闭环、最新核算合格与三方异人双签门禁。
func ApproveCert(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前评定审批人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var cert SavingCert
		if err := httputil.ApplyPlantScope(tx.Model(&SavingCert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cert, id).Error; err != nil {
			return err
		}
		if cert.Status != CertStatusPending {
			return invalid("该节水评定单已授牌或状态已变化，无法重复审批")
		}
		if sameActor(approverID, cert.ApplicantUserID, approver, cert.Applicant) {
			return invalid("节水评定审批人与申请人必须为不同人员")
		}

		var plan BalancePlan
		if err := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, "id = ? AND plant_id = ?", cert.PlanID, cert.PlantID).Error; err != nil {
			return err
		}
		if plan.Status == PlanStatusCompliant {
			return invalid("该测试计划已完成达标授牌，无法重复授牌")
		}

		// 门禁①：同计划无“整改中”漏点
		var openLeaks int64
		if err := httputil.ApplyPlantScope(tx.Model(&LeakRectify{}), "plant_id", []uint{cert.PlantID}).
			Where("plan_id = ? AND plant_id = ? AND status = ?", plan.ID, cert.PlantID, LeakStatusOpen).
			Count(&openLeaks).Error; err != nil {
			return err
		}
		if openLeaks > 0 {
			return invalid("该测试计划仍存在未销号漏点整改单，禁止审批授牌")
		}

		// 门禁②：同计划最新一条 BalanceRecord（按 tested_at DESC, id DESC）必须为“合格”
		var latest BalanceRecord
		err := httputil.ApplyPlantScope(tx.Model(&BalanceRecord{}), "plant_id", []uint{cert.PlantID}).
			Where("plan_id = ? AND plant_id = ?", plan.ID, cert.PlantID).
			Order("tested_at DESC, id DESC").
			First(&latest).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("该测试计划尚无水平衡测试核算记录，禁止审批授牌")
		}
		if err != nil {
			return err
		}
		if latest.TestedAt == nil || isFuture(latest.TestedAt, now) {
			return invalid("该测试计划最新一次水平衡测试时间异常，禁止审批授牌")
		}
		if !latest.Passed || latest.Status != BalanceStatusPassed {
			return invalid("该测试计划最新一次水平衡测试未合格，禁止审批授牌")
		}

		// 门禁③：审批人不同于该最新合格测试操作人
		if sameActor(approverID, latest.OperatorUserID, approver, latest.Operator) {
			return invalid("节水评定审批人不得与最新合格水平衡测试操作人为同一人")
		}

		// 门禁④：条件更新 certs（待评定->已授牌）与 plans（->已达标），均校验 RowsAffected == 1
		resCert := httputil.ApplyPlantScope(tx.Model(&SavingCert{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", cert.ID, cert.PlantID, CertStatusPending).
			Updates(map[string]any{
				"status":           CertStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resCert.Error != nil {
			return resCert.Error
		}
		if resCert.RowsAffected != 1 {
			return conflict("节水评定单状态更新冲突")
		}

		resPlan := httputil.ApplyPlantScope(tx.Model(&BalancePlan{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", plan.ID, cert.PlantID, PlanStatusCompliant).
			Update("status", PlanStatusCompliant)
		if resPlan.Error != nil {
			return resPlan.Error
		}
		if resPlan.RowsAffected != 1 {
			return conflict("测试计划达标状态更新冲突")
		}
		return nil
	})
}
