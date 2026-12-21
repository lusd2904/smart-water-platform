package budgetcap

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

const (
	LineStatusActive = "执行中"
	LineStatusLocked = "已锁账"

	SpendStatusPending = "待双签支付"
	SpendStatusPaid    = "已扣款支付"

	AddendumStatusPending  = "待三重一大双签"
	AddendumStatusApproved = "已追加生效"

	LockStatusPending = "待双签封账"
	LockStatusLocked  = "已年度封账"

	MinFiscalYear      = 2020
	MaxFiscalYear      = 2100
	MajorAddendumRatio = 0.10
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 自动迁移 T82-04 全面预算封顶管控领域四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&BudgetLine{}, &BudgetSpendReq{}, &BudgetAddendum{}, &BudgetCloseLock{})
}

func validPositive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func validFiscalYear(y int) bool {
	return y >= MinFiscalYear && y <= MaxFiscalYear
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func validateDualSign(approverID, actorID uint, approverName, actorName string) error {
	approverName = strings.TrimSpace(approverName)
	actorName = strings.TrimSpace(actorName)
	if approverID == 0 || approverName == "" {
		return invalid("无法识别当前审批人身份")
	}
	if actorID > 0 && approverID == actorID {
		return invalid("审批人与发起人不得为同一人员")
	}
	if actorName != "" && strings.EqualFold(approverName, actorName) {
		return invalid("审批人与发起人不得为同一人员")
	}
	return nil
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "error 1062")
}

func hasAnnualCloseLock(tx *gorm.DB, plantIDs []uint, plantID uint, fiscalYear int) (bool, error) {
	var cnt int64
	if err := httputil.ApplyPlantScope(tx.Model(&BudgetCloseLock{}), "plant_id", plantIDs).
		Where("plant_id = ? AND fiscal_year = ? AND status = ?", plantID, fiscalYear, LockStatusLocked).
		Count(&cnt).Error; err != nil {
		return false, err
	}
	return cnt > 0, nil
}

func summarizeLines(lines []BudgetLine) (totalCap, totalSpent, execRate float64) {
	var capSum, remSum float64
	for _, ln := range lines {
		capSum += ln.CapYuan
		remSum += ln.RemainingYuan
	}
	totalCap = httputil.Round2(capSum)
	totalSpent = httputil.Round2(capSum - remSum)
	if totalSpent < 0 {
		totalSpent = 0
	}
	execRate = httputil.Pct(totalSpent, totalCap)
	return totalCap, totalSpent, execRate
}

// CreateLine 登记厂站年度全面预算封顶科目。
func CreateLine(db *gorm.DB, row *BudgetLine, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("预算科目参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	if !validFiscalYear(row.FiscalYear) {
		return invalid("预算年度必须在 2020 至 2100 之间")
	}
	row.SubjectCode = strings.TrimSpace(row.SubjectCode)
	row.SubjectName = strings.TrimSpace(row.SubjectName)
	if row.SubjectCode == "" || row.SubjectName == "" {
		return invalid("科目编码与科目名称均不能为空")
	}
	if !validPositive(row.CapYuan) {
		return invalid("预算封顶额度必须大于 0")
	}
	capYuan := httputil.Round2(row.CapYuan)
	row.ID = 0
	row.CapYuan = capYuan
	row.RemainingYuan = capYuan
	row.Status = LineStatusActive

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		locked, err := hasAnnualCloseLock(tx, plantIDs, row.PlantID, row.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止新增预算科目")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("同厂站同年度预算科目编码已存在")
			}
			return err
		}
		return nil
	})
}

// CreateSpend 提交预算支付申请单（校验同厂站执行中科目、正金额及非未来时间）。
func CreateSpend(db *gorm.DB, row *BudgetSpendReq, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("支付申请参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.SpendNo = strings.TrimSpace(row.SpendNo)
	row.PayeeName = strings.TrimSpace(row.PayeeName)
	row.Purpose = strings.TrimSpace(row.Purpose)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.LineID == 0 || row.SpendNo == "" || row.PayeeName == "" {
		return invalid("关联预算科目、支付单号与收款单位均不能为空")
	}
	if !validPositive(row.AmountYuan) {
		return invalid("申请支付金额必须大于 0")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前支付申请人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.RequestedAt == nil || row.RequestedAt.IsZero() {
		ts := now
		row.RequestedAt = &ts
	} else if isFuture(row.RequestedAt, now) {
		return invalid("支付申请时间不得晚于当前时间")
	}

	row.ID = 0
	row.AmountYuan = httputil.Round2(row.AmountYuan)
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = SpendStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}
		if line.Status != LineStatusActive {
			return invalid("仅执行中状态的预算科目允许发起支付申请")
		}
		locked, err := hasAnnualCloseLock(tx, plantIDs, line.PlantID, line.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止发起支付申请")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("支付申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveSpend 异人双签审批支付申请，并在事务内执行科目余额刚性条件原子扣减。
func ApproveSpend(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前支付审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var sp BudgetSpendReq
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetSpendReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sp, "id = ?", id).Error; err != nil {
			return err
		}
		if sp.Status != SpendStatusPending {
			return invalid("支付申请单当前状态不可审批扣款")
		}
		if err := validateDualSign(approverID, sp.ApplicantUserID, approver, sp.Applicant); err != nil {
			return err
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", sp.LineID, sp.PlantID).Error; err != nil {
			return err
		}
		locked, err := hasAnnualCloseLock(tx, plantIDs, line.PlantID, line.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止审批支付扣款")
		}
		if line.Status != LineStatusActive {
			return invalid("关联预算科目已锁账，禁止支付扣款")
		}

		amt := httputil.Round2(sp.AmountYuan)
		resLine := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_yuan >= ?", line.ID, line.PlantID, LineStatusActive, amt).
			Update("remaining_yuan", gorm.Expr("ROUND(remaining_yuan - ?, 2)", amt))
		if resLine.Error != nil {
			return resLine.Error
		}
		if resLine.RowsAffected != 1 {
			return conflict("预算科目可用余额不足或状态已变化，拒绝支付扣款")
		}

		resSpend := httputil.ApplyPlantScope(tx.Model(&BudgetSpendReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", sp.ID, sp.PlantID, SpendStatusPending).
			Updates(map[string]any{
				"status":           SpendStatusPaid,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resSpend.Error != nil {
			return resSpend.Error
		}
		if resSpend.RowsAffected != 1 {
			return conflict("支付申请单状态已变化，请刷新后重试")
		}
		return nil
	})
}

// CreateAddendum 提交预算追加申请；追加额度超过原预算 10% 红线时强制要求三重一大决议号。
func CreateAddendum(db *gorm.DB, row *BudgetAddendum, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("预算追加参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.AddNo = strings.TrimSpace(row.AddNo)
	row.MeetingResNo = strings.TrimSpace(row.MeetingResNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.LineID == 0 || row.AddNo == "" || row.Reason == "" {
		return invalid("关联预算科目、追加单号与追加事由均不能为空")
	}
	if !validPositive(row.AddYuan) {
		return invalid("预算追加金额必须大于 0")
	}
	if row.ProposerUserID == 0 || row.Proposer == "" {
		return invalid("无法识别当前追加提请人")
	}

	row.ID = 0
	row.AddYuan = httputil.Round2(row.AddYuan)
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = AddendumStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}
		if line.Status != LineStatusActive {
			return invalid("仅执行中状态的预算科目允许申请预算追加")
		}
		locked, err := hasAnnualCloseLock(tx, plantIDs, line.PlantID, line.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止申请预算追加")
		}
		threshold := httputil.Round2(line.CapYuan * MajorAddendumRatio)
		if row.AddYuan > threshold && row.MeetingResNo == "" {
			return invalid("预算追加金额超过原预算额度 10% 红线，必须填写三重一大决议号")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("预算追加单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveAddendum 异人双签审批预算追加单，并原子递增预算科目封顶额度与可用余额。
func ApproveAddendum(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前追加审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var ad BudgetAddendum
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetAddendum{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ad, "id = ?", id).Error; err != nil {
			return err
		}
		if ad.Status != AddendumStatusPending {
			return invalid("预算追加单当前状态不可审批")
		}
		if err := validateDualSign(approverID, ad.ProposerUserID, approver, ad.Proposer); err != nil {
			return err
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", ad.LineID, ad.PlantID).Error; err != nil {
			return err
		}
		locked, err := hasAnnualCloseLock(tx, plantIDs, line.PlantID, line.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止审批预算追加")
		}
		if line.Status != LineStatusActive {
			return invalid("关联预算科目已锁账，无法追加预算额度")
		}
		threshold := httputil.Round2(line.CapYuan * MajorAddendumRatio)
		if httputil.Round2(ad.AddYuan) > threshold && strings.TrimSpace(ad.MeetingResNo) == "" {
			return invalid("追加金额超过预算 10% 红线且缺少三重一大决议号，禁止审批通过")
		}

		addAmt := httputil.Round2(ad.AddYuan)
		resLine := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", line.ID, line.PlantID, LineStatusActive).
			Updates(map[string]any{
				"cap_yuan":       gorm.Expr("ROUND(cap_yuan + ?, 2)", addAmt),
				"remaining_yuan": gorm.Expr("ROUND(remaining_yuan + ?, 2)", addAmt),
			})
		if resLine.Error != nil {
			return resLine.Error
		}
		if resLine.RowsAffected != 1 {
			return conflict("预算科目状态已变化，无法完成额度追加")
		}

		resAd := httputil.ApplyPlantScope(tx.Model(&BudgetAddendum{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ad.ID, ad.PlantID, AddendumStatusPending).
			Updates(map[string]any{
				"status":           AddendumStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resAd.Error != nil {
			return resAd.Error
		}
		if resAd.RowsAffected != 1 {
			return conflict("预算追加单状态已变化，请刷新后重试")
		}
		return nil
	})
}

// CreateLock 创建厂站年度预算执行封账审计单，汇总全部科目预算额度与执行率（防除零）。
func CreateLock(db *gorm.DB, row *BudgetCloseLock, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("封账审计单参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	if !validFiscalYear(row.FiscalYear) {
		return invalid("封账年度必须在 2020 至 2100 之间")
	}
	row.LockNo = strings.TrimSpace(row.LockNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.LockNo == "" {
		return invalid("封账审计单号不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前封账发起人")
	}

	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.LockedAt = nil
	row.Status = LockStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var lines []BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Where("plant_id = ? AND fiscal_year = ?", row.PlantID, row.FiscalYear).
			Find(&lines).Error; err != nil {
			return err
		}
		row.TotalCapYuan, row.TotalSpentYuan, row.ExecRatePct = summarizeLines(lines)
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该厂站该年度封账单或封账单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveLock 异人双签执行年度预算封账：行锁全部科目、拦截待审支付与追加单，并将同年度科目原子置为已锁账。
func ApproveLock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前封账审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var lk BudgetCloseLock
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetCloseLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&lk, "id = ?", id).Error; err != nil {
			return err
		}
		if lk.Status != LockStatusPending {
			return invalid("年度封账单当前状态不可重复封账")
		}
		if err := validateDualSign(approverID, lk.CreatorUserID, approver, lk.Creator); err != nil {
			return err
		}

		var lines []BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND fiscal_year = ?", lk.PlantID, lk.FiscalYear).
			Order("id ASC").
			Find(&lines).Error; err != nil {
			return err
		}

		var pendingSpends int64
		if err := httputil.ApplyPlantScope(
			tx.Table("t82_bc_spends").
				Joins("JOIN t82_bc_lines ON t82_bc_lines.id = t82_bc_spends.line_id AND t82_bc_lines.plant_id = t82_bc_spends.plant_id"),
			"t82_bc_spends.plant_id", plantIDs,
		).Where(
			"t82_bc_spends.plant_id = ? AND t82_bc_lines.fiscal_year = ? AND t82_bc_spends.status = ?",
			lk.PlantID, lk.FiscalYear, SpendStatusPending,
		).Count(&pendingSpends).Error; err != nil {
			return err
		}
		if pendingSpends > 0 {
			return invalid("该厂站该年度存在未审批的待双签支付单，禁止年度封账")
		}

		var pendingAddenda int64
		if err := httputil.ApplyPlantScope(
			tx.Table("t82_bc_addenda").
				Joins("JOIN t82_bc_lines ON t82_bc_lines.id = t82_bc_addenda.line_id AND t82_bc_lines.plant_id = t82_bc_addenda.plant_id"),
			"t82_bc_addenda.plant_id", plantIDs,
		).Where(
			"t82_bc_addenda.plant_id = ? AND t82_bc_lines.fiscal_year = ? AND t82_bc_addenda.status = ?",
			lk.PlantID, lk.FiscalYear, AddendumStatusPending,
		).Count(&pendingAddenda).Error; err != nil {
			return err
		}
		if pendingAddenda > 0 {
			return invalid("该厂站该年度存在未审批的预算追加单，禁止年度封账")
		}

		totalCap, totalSpent, execRate := summarizeLines(lines)
		resLock := httputil.ApplyPlantScope(tx.Model(&BudgetCloseLock{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", lk.ID, lk.PlantID, LockStatusPending).
			Updates(map[string]any{
				"total_cap_yuan":   totalCap,
				"total_spent_yuan": totalSpent,
				"exec_rate_pct":    execRate,
				"status":           LockStatusLocked,
				"approver":         approver,
				"approver_user_id": approverID,
				"locked_at":        now,
			})
		if resLock.Error != nil {
			return resLock.Error
		}
		if resLock.RowsAffected != 1 {
			return conflict("年度封账单状态已变化，请刷新后重试")
		}

		var activeCnt int64
		for _, ln := range lines {
			if ln.Status == LineStatusActive {
				activeCnt++
			}
		}
		if activeCnt > 0 {
			resLines := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
				Where("plant_id = ? AND fiscal_year = ? AND status = ?", lk.PlantID, lk.FiscalYear, LineStatusActive).
				Update("status", LineStatusLocked)
			if resLines.Error != nil {
				return resLines.Error
			}
			if resLines.RowsAffected != activeCnt {
				return conflict("年度预算科目状态发生并发变化，封账已回滚")
			}
		}
		return nil
	})
}
