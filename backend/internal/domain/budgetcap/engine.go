package budgetcap

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
	MaxAmountYuan      = 1e12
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

func requireText(label, v string, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid(label + "不能为空")
	}
	if utf8.RuneCountInString(v) > maxLen {
		return "", invalid(label + "长度超出限制")
	}
	return v, nil
}

func optionalText(label, v string, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > maxLen {
		return "", invalid(label + "长度超出限制")
	}
	return v, nil
}

func validateDualSign(approverID, actorID uint, approverName, actorName string) error {
	approverName = strings.TrimSpace(approverName)
	actorName = strings.TrimSpace(actorName)
	if approverID == 0 || actorID == 0 || approverName == "" {
		return invalid("无法识别当前审批人或发起人身份")
	}
	if approverID == actorID {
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
		strings.Contains(msg, "duplicated key") ||
		strings.Contains(msg, "error 1062")
}

// hasAnnualCloseLock 对同厂站同年度封账审计单执行 FOR UPDATE 当前读，保证与年度封账严格互斥。
func hasAnnualCloseLock(tx *gorm.DB, plantIDs []uint, plantID uint, fiscalYear int) (bool, error) {
	var locks []BudgetCloseLock
	if err := httputil.ApplyPlantScope(tx.Model(&BudgetCloseLock{}), "plant_id", plantIDs).
		Select("id", "status").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND fiscal_year = ?", plantID, fiscalYear).
		Order("id ASC").
		Find(&locks).Error; err != nil {
		return false, err
	}
	for _, lk := range locks {
		if lk.Status == LockStatusLocked {
			return true, nil
		}
	}
	return false, nil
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
	var err error
	if row.SubjectCode, err = requireText("科目编码", row.SubjectCode, 64); err != nil {
		return err
	}
	if row.SubjectName, err = requireText("科目名称", row.SubjectName, 128); err != nil {
		return err
	}
	if !validPositive(row.CapYuan) || row.CapYuan > MaxAmountYuan {
		return invalid("预算封顶额度必须大于 0 且不超过合理金额上限")
	}
	capYuan := httputil.Round2(row.CapYuan)
	if capYuan <= 0 || capYuan > MaxAmountYuan {
		return invalid("预算封顶额度必须大于 0 且不超过合理金额上限")
	}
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
	if row.LineID == 0 {
		return invalid("关联预算科目不能为空")
	}
	var err error
	if row.SpendNo, err = requireText("支付单号", row.SpendNo, 64); err != nil {
		return err
	}
	if row.PayeeName, err = requireText("收款单位", row.PayeeName, 128); err != nil {
		return err
	}
	if row.Purpose, err = optionalText("支付事由", row.Purpose, 2000); err != nil {
		return err
	}
	if row.Applicant, err = requireText("支付申请人", row.Applicant, 64); err != nil {
		return err
	}
	if !validPositive(row.AmountYuan) || row.AmountYuan > MaxAmountYuan {
		return invalid("申请支付金额必须大于 0 且不超过合理金额上限")
	}
	amtYuan := httputil.Round2(row.AmountYuan)
	if amtYuan <= 0 || amtYuan > MaxAmountYuan {
		return invalid("申请支付金额必须大于 0 且不超过合理金额上限")
	}
	if row.ApplicantUserID == 0 {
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
	row.AmountYuan = amtYuan
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = SpendStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外预查科目年度，事务内严格按全局统一锁序：BudgetCloseLock -> BudgetLine。
	var lineMeta BudgetLine
	if err = httputil.ApplyPlantScope(db.Model(&BudgetLine{}), "plant_id", plantIDs).
		Select("id", "plant_id", "fiscal_year").
		First(&lineMeta, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		locked, err := hasAnnualCloseLock(tx, plantIDs, lineMeta.PlantID, lineMeta.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止发起支付申请")
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}
		if line.FiscalYear != lineMeta.FiscalYear {
			return invalid("预算科目年度信息发生异常变更，请重试")
		}
		if line.Status != LineStatusActive {
			return invalid("仅执行中状态的预算科目允许发起支付申请")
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
	var err error
	if approver, err = requireText("支付审批人", approver, 64); err != nil {
		return err
	}
	if approverID == 0 {
		return invalid("无法识别当前支付审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外预查父键，事务内严格统一锁序：BudgetCloseLock -> BudgetLine -> BudgetSpendReq。
	var spMeta BudgetSpendReq
	if err = httputil.ApplyPlantScope(db.Model(&BudgetSpendReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "line_id").
		First(&spMeta, "id = ?", id).Error; err != nil {
		return err
	}
	var lineMeta BudgetLine
	if err = httputil.ApplyPlantScope(db.Model(&BudgetLine{}), "plant_id", plantIDs).
		Select("id", "plant_id", "fiscal_year").
		First(&lineMeta, "id = ? AND plant_id = ?", spMeta.LineID, spMeta.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		locked, err := hasAnnualCloseLock(tx, plantIDs, lineMeta.PlantID, lineMeta.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止审批支付扣款")
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", lineMeta.ID, lineMeta.PlantID).Error; err != nil {
			return err
		}
		if line.FiscalYear != lineMeta.FiscalYear {
			return invalid("预算科目年度信息发生异常变更，请重试")
		}

		var sp BudgetSpendReq
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetSpendReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sp, "id = ? AND plant_id = ?", spMeta.ID, spMeta.PlantID).Error; err != nil {
			return err
		}
		if sp.LineID != line.ID {
			return invalid("支付单关联预算科目已变化，禁止审批")
		}
		if sp.Status != SpendStatusPending {
			return invalid("支付申请单当前状态不可审批扣款")
		}
		if err := validateDualSign(approverID, sp.ApplicantUserID, approver, sp.Applicant); err != nil {
			return err
		}
		if line.Status != LineStatusActive {
			return invalid("关联预算科目已锁账，禁止支付扣款")
		}

		amt := httputil.Round2(sp.AmountYuan)
		if !validPositive(sp.AmountYuan) || amt <= 0 || amt > MaxAmountYuan {
			return invalid("支付金额无效或超出合理上限")
		}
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
	if row.LineID == 0 {
		return invalid("关联预算科目不能为空")
	}
	var err error
	if row.AddNo, err = requireText("追加单号", row.AddNo, 64); err != nil {
		return err
	}
	if row.MeetingResNo, err = optionalText("三重一大决议号", row.MeetingResNo, 64); err != nil {
		return err
	}
	if row.Reason, err = requireText("追加事由", row.Reason, 2000); err != nil {
		return err
	}
	if row.Proposer, err = requireText("追加提请人", row.Proposer, 64); err != nil {
		return err
	}
	if !validPositive(row.AddYuan) || row.AddYuan > MaxAmountYuan {
		return invalid("预算追加金额必须大于 0 且不超过合理金额上限")
	}
	addYuan := httputil.Round2(row.AddYuan)
	if addYuan <= 0 || addYuan > MaxAmountYuan {
		return invalid("预算追加金额必须大于 0 且不超过合理金额上限")
	}
	if row.ProposerUserID == 0 {
		return invalid("无法识别当前追加提请人")
	}

	row.ID = 0
	row.AddYuan = addYuan
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = AddendumStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外预查科目年度，事务内严格统一锁序：BudgetCloseLock -> BudgetLine。
	var lineMeta BudgetLine
	if err = httputil.ApplyPlantScope(db.Model(&BudgetLine{}), "plant_id", plantIDs).
		Select("id", "plant_id", "fiscal_year").
		First(&lineMeta, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		locked, err := hasAnnualCloseLock(tx, plantIDs, lineMeta.PlantID, lineMeta.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止申请预算追加")
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}
		if line.FiscalYear != lineMeta.FiscalYear {
			return invalid("预算科目年度信息发生异常变更，请重试")
		}
		if line.Status != LineStatusActive {
			return invalid("仅执行中状态的预算科目允许申请预算追加")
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
	var err error
	if approver, err = requireText("追加审批人", approver, 64); err != nil {
		return err
	}
	if approverID == 0 {
		return invalid("无法识别当前追加审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外预查父键，事务内严格统一锁序：BudgetCloseLock -> BudgetLine -> BudgetAddendum。
	var adMeta BudgetAddendum
	if err = httputil.ApplyPlantScope(db.Model(&BudgetAddendum{}), "plant_id", plantIDs).
		Select("id", "plant_id", "line_id").
		First(&adMeta, "id = ?", id).Error; err != nil {
		return err
	}
	var lineMeta BudgetLine
	if err = httputil.ApplyPlantScope(db.Model(&BudgetLine{}), "plant_id", plantIDs).
		Select("id", "plant_id", "fiscal_year").
		First(&lineMeta, "id = ? AND plant_id = ?", adMeta.LineID, adMeta.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		locked, err := hasAnnualCloseLock(tx, plantIDs, lineMeta.PlantID, lineMeta.FiscalYear)
		if err != nil {
			return err
		}
		if locked {
			return invalid("该厂站该年度已完成封账，禁止审批预算追加")
		}

		var line BudgetLine
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", lineMeta.ID, lineMeta.PlantID).Error; err != nil {
			return err
		}
		if line.FiscalYear != lineMeta.FiscalYear {
			return invalid("预算科目年度信息发生异常变更，请重试")
		}

		var ad BudgetAddendum
		if err := httputil.ApplyPlantScope(tx.Model(&BudgetAddendum{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ad, "id = ? AND plant_id = ?", adMeta.ID, adMeta.PlantID).Error; err != nil {
			return err
		}
		if ad.LineID != line.ID {
			return invalid("预算追加单关联预算科目已变化，禁止审批")
		}
		if ad.Status != AddendumStatusPending {
			return invalid("预算追加单当前状态不可审批")
		}
		if err := validateDualSign(approverID, ad.ProposerUserID, approver, ad.Proposer); err != nil {
			return err
		}
		if line.Status != LineStatusActive {
			return invalid("关联预算科目已锁账，无法追加预算额度")
		}
		addAmt := httputil.Round2(ad.AddYuan)
		if !validPositive(ad.AddYuan) || addAmt <= 0 || addAmt > MaxAmountYuan {
			return invalid("预算追加金额无效或超出合理上限")
		}
		if math.IsInf(line.CapYuan+addAmt, 0) || line.CapYuan+addAmt > MaxAmountYuan {
			return invalid("追加后预算总额超出合理上限")
		}
		threshold := httputil.Round2(line.CapYuan * MajorAddendumRatio)
		if addAmt > threshold && strings.TrimSpace(ad.MeetingResNo) == "" {
			return invalid("追加金额超过预算 10% 红线且缺少三重一大决议号，禁止审批通过")
		}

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
	var err error
	if row.LockNo, err = requireText("封账审计单号", row.LockNo, 64); err != nil {
		return err
	}
	if row.Creator, err = requireText("封账发起人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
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
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND fiscal_year = ?", row.PlantID, row.FiscalYear).
			Order("id ASC").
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
	var err error
	if approver, err = requireText("封账审批人", approver, 64); err != nil {
		return err
	}
	if approverID == 0 {
		return invalid("无法识别当前封账审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：BudgetCloseLock -> BudgetLine (Order id ASC) -> BudgetSpendReq / BudgetAddendum (FOR UPDATE)。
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

		lineIDs := make([]uint, 0, len(lines))
		for _, ln := range lines {
			lineIDs = append(lineIDs, ln.ID)
		}
		if len(lineIDs) > 0 {
			// 使用 GORM Model 查询自动带 deleted_at IS NULL，并加 FOR UPDATE 当前读防止并发漏检。
			var pendingSpends []BudgetSpendReq
			if err := httputil.ApplyPlantScope(tx.Model(&BudgetSpendReq{}), "plant_id", plantIDs).
				Select("id").
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("plant_id = ? AND line_id IN ? AND status = ?", lk.PlantID, lineIDs, SpendStatusPending).
				Find(&pendingSpends).Error; err != nil {
				return err
			}
			if len(pendingSpends) > 0 {
				return invalid("该厂站该年度存在未审批的待双签支付单，禁止年度封账")
			}

			var pendingAddenda []BudgetAddendum
			if err := httputil.ApplyPlantScope(tx.Model(&BudgetAddendum{}), "plant_id", plantIDs).
				Select("id").
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("plant_id = ? AND line_id IN ? AND status = ?", lk.PlantID, lineIDs, AddendumStatusPending).
				Find(&pendingAddenda).Error; err != nil {
				return err
			}
			if len(pendingAddenda) > 0 {
				return invalid("该厂站该年度存在未审批的预算追加单，禁止年度封账")
			}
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
