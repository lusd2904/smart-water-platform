package projbid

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
	TenderStatusBidding = "招标中"
	TenderStatusAwarded = "已定标"
	TenderStatusVoided  = "已废标"
	TenderStatusFrozen  = "质疑冻结"

	BondStatusEscrowed  = "托管中"
	BondStatusConverted = "已转履约保函"
	BondStatusRefunded  = "已退付"

	RefundTypeNonWinner = "未中标退付"
	RefundTypeVoided    = "废标退付"
	RefundTypeToPerf    = "中标转履约"

	RefundStatusPending = "待双签"
	RefundStatusDone    = "已办结"

	ProtestStatusOpen     = "调查中"
	ProtestStatusResolved = "已答复闭环"

	MaxBondRatePct    = 2.0
	BondToleranceYuan = 0.01
	MaxBudgetYuan     = 1e13
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(s string) error  { return requestError{code: http.StatusBadRequest, message: s} }
func denied(s string) error   { return requestError{code: http.StatusForbidden, message: s} }
func conflict(s string) error { return requestError{code: http.StatusConflict, message: s} }

var writeMu sync.Mutex

func validPositive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func validRefundType(t string) bool {
	switch strings.TrimSpace(t) {
	case RefundTypeNonWinner, RefundTypeVoided, RefundTypeToPerf:
		return true
	default:
		return false
	}
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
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

// MaxBondLimitYuan 计算标段保证金法定限额（估算价 × 比例%，保留两位小数）。
func MaxBondLimitYuan(budgetYuan, bondRatePct float64) float64 {
	if !validPositive(budgetYuan) || !validPositive(bondRatePct) {
		return 0
	}
	prod := budgetYuan * bondRatePct
	if math.IsNaN(prod) || math.IsInf(prod, 0) {
		return 0
	}
	return httputil.Round2(prod / 100.0)
}

// EnsureSchema 自动迁移 T80-04 工程招投标保证金托管四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&WaterTender{}, &BidBond{}, &BondRefund{}, &TenderProtest{})
}

// CreateTender 涉水工程标段立项，严格执行保证金比例不超 2% 红线。
func CreateTender(db *gorm.DB, row *WaterTender, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.TenderCode = strings.TrimSpace(row.TenderCode)
	row.TenderName = strings.TrimSpace(row.TenderName)
	if row.TenderCode == "" || utf8.RuneCountInString(row.TenderCode) > 64 {
		return invalid("标段编号不能为空且不超过64个字符")
	}
	if row.TenderName == "" || utf8.RuneCountInString(row.TenderName) > 128 {
		return invalid("标段名称不能为空且不超过128个字符")
	}
	if !validPositive(row.BudgetYuan) || row.BudgetYuan > MaxBudgetYuan {
		return invalid("工程估算价必须大于 0 且不超过合理上限")
	}
	if !validPositive(row.BondRatePct) || row.BondRatePct > MaxBondRatePct {
		return invalid("投标保证金比例须大于 0 且不得超过估算价的 2%")
	}
	row.ID = 0
	row.BudgetYuan = httputil.Round2(row.BudgetYuan)
	row.BondRatePct = httputil.Round2(row.BondRatePct)
	if !validPositive(row.BudgetYuan) || row.BudgetYuan > MaxBudgetYuan {
		return invalid("工程估算价必须大于 0 且不超过合理上限")
	}
	if !validPositive(row.BondRatePct) || row.BondRatePct > MaxBondRatePct {
		return invalid("投标保证金比例须大于 0 且不得超过估算价的 2%")
	}
	prod := row.BudgetYuan * row.BondRatePct
	if math.IsNaN(prod) || math.IsInf(prod, 0) {
		return invalid("工程估算价与保证金比例乘积超出数值安全范围")
	}
	limitYuan := MaxBondLimitYuan(row.BudgetYuan, row.BondRatePct)
	if math.IsNaN(limitYuan) || math.IsInf(limitYuan, 0) {
		return invalid("标段保证金法定限额计算溢出")
	}
	row.PrevStatus = ""
	row.Status = TenderStatusBidding

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("标段编号已存在")
		}
		return err
	}
	return nil
}

// CreateBond 登记投标保证金托管，校验标段状态、法定限额、非未来缴款时间与唯一防重。
func CreateBond(db *gorm.DB, row *BidBond, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.BondNo = strings.TrimSpace(row.BondNo)
	row.BidderCode = strings.TrimSpace(row.BidderCode)
	row.BidderName = strings.TrimSpace(row.BidderName)
	row.BankReceiptNo = strings.TrimSpace(row.BankReceiptNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.TenderID == 0 || row.BondNo == "" || utf8.RuneCountInString(row.BondNo) > 64 {
		return invalid("关联标段与托管单号不能为空且单号不超过64个字符")
	}
	if row.BidderCode == "" || utf8.RuneCountInString(row.BidderCode) > 64 || row.BidderName == "" || utf8.RuneCountInString(row.BidderName) > 128 {
		return invalid("投标人代码与名称不能为空且不超过长度限制")
	}
	if row.BankReceiptNo == "" || utf8.RuneCountInString(row.BankReceiptNo) > 64 {
		return invalid("银行回单号不能为空且不超过64个字符")
	}
	if !validPositive(row.AmountYuan) {
		return invalid("保证金金额必须大于 0")
	}
	if row.Creator == "" || row.CreatorUserID == 0 {
		return invalid("无法识别当前登记人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.PaidAt == nil || row.PaidAt.IsZero() {
		ts := now
		row.PaidAt = &ts
	} else if isFuture(row.PaidAt, now) {
		return invalid("缴款时间不得晚于当前时间")
	}

	rawAmount := row.AmountYuan
	roundedAmount := httputil.Round2(rawAmount)
	if !validPositive(roundedAmount) {
		return invalid("保证金金额必须大于 0")
	}

	row.ID = 0
	row.AmountYuan = roundedAmount
	row.Status = BondStatusEscrowed

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var tender WaterTender
		if err := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tender, "id = ? AND plant_id = ?", row.TenderID, row.PlantID).Error; err != nil {
			return err
		}
		if tender.Status != TenderStatusBidding {
			return invalid("仅招标中状态的标段允许登记投标保证金")
		}
		limitYuan := MaxBondLimitYuan(tender.BudgetYuan, tender.BondRatePct)
		if rawAmount > limitYuan+BondToleranceYuan+1e-9 || roundedAmount > limitYuan+BondToleranceYuan+1e-9 {
			return invalid("投标保证金金额超过标段法定限额（不超估算价 2%）")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("同一标段同一投标人保证金、托管单号或银行回单号已存在，禁止重复登记")
			}
			return err
		}
		return nil
	})
}

// CreateProtest 受理招投标质疑投诉，并在事务内行锁标段自动置为质疑冻结。
func CreateProtest(db *gorm.DB, row *TenderProtest, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ProtestNo = strings.TrimSpace(row.ProtestNo)
	row.BidderName = strings.TrimSpace(row.BidderName)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.TenderID == 0 || row.ProtestNo == "" || utf8.RuneCountInString(row.ProtestNo) > 64 {
		return invalid("关联标段与质疑单号不能为空且单号不超过64个字符")
	}
	if row.BidderName == "" || utf8.RuneCountInString(row.BidderName) > 128 {
		return invalid("质疑投标人名称不能为空且不超过128个字符")
	}
	if row.Reason == "" {
		return invalid("质疑投诉事由不能为空")
	}
	if row.Reporter == "" || row.ReporterUserID == 0 {
		return invalid("无法识别当前受理登记人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.FiledAt == nil || row.FiledAt.IsZero() {
		ts := now
		row.FiledAt = &ts
	} else if isFuture(row.FiledAt, now) {
		return invalid("质疑受理时间不得晚于当前时间")
	}

	row.ID = 0
	row.Resolver = ""
	row.ResolverUserID = 0
	row.ResolutionNote = ""
	row.ResolvedAt = nil
	row.Status = ProtestStatusOpen

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var tender WaterTender
		if err := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tender, "id = ? AND plant_id = ?", row.TenderID, row.PlantID).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("质疑单号已存在")
			}
			return err
		}
		if tender.Status != TenderStatusFrozen {
			res := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", tender.ID, tender.PlantID, tender.Status).
				Updates(map[string]any{
					"prev_status": tender.Status,
					"status":      TenderStatusFrozen,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("标段状态已变化，无法执行质疑冻结")
			}
		}
		return nil
	})
}

// ResolveProtest 异人答复闭环质疑投诉；仅当该标段下无其他调查中质疑时，才恢复原标段状态并清空 PrevStatus。
func ResolveProtest(db *gorm.DB, id uint, plantIDs []uint, resolver string, resolverID uint, resolutionNote string, now time.Time) (*TenderProtest, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	resolver = strings.TrimSpace(resolver)
	resolutionNote = strings.TrimSpace(resolutionNote)
	if resolutionNote == "" {
		return nil, invalid("答复闭环结论不能为空")
	}
	if resolverID == 0 || resolver == "" {
		return nil, invalid("无法识别当前答复闭环人身份")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var probe TenderProtest
	if err := httputil.ApplyPlantScope(db.Model(&TenderProtest{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}
	var updated TenderProtest
	err := db.Transaction(func(tx *gorm.DB) error {
		// 事务首条 SQL 即对父表 WaterTender 加 FOR UPDATE，避免 MySQL REPEATABLE READ 快照读滞后。
		var tender WaterTender
		if err := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tender, "id = ? AND plant_id = ?", probe.TenderID, probe.PlantID).Error; err != nil {
			return err
		}
		var p TenderProtest
		if err := httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&p, "id = ? AND plant_id = ? AND tender_id = ?", probe.ID, probe.PlantID, tender.ID).Error; err != nil {
			return err
		}
		if p.Status != ProtestStatusOpen {
			return conflict("质疑记录当前非调查中状态，不可重复闭环")
		}
		if sameActor(resolverID, p.ReporterUserID, resolver, p.Reporter) {
			return invalid("答复闭环人与质疑登记人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, ProtestStatusOpen).
			Updates(map[string]any{
				"status":           ProtestStatusResolved,
				"resolver":         resolver,
				"resolver_user_id": resolverID,
				"resolution_note":  resolutionNote,
				"resolved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("质疑记录状态已变化，请刷新后重试")
		}

		// 当前锁定读校验是否仍存在未闭环质疑，杜绝跨表快照读误解冻。
		var openDummy TenderProtest
		openErr := httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND tender_id = ? AND status = ?", p.PlantID, p.TenderID, ProtestStatusOpen).
			Limit(1).
			Take(&openDummy).Error
		if openErr != nil && !errors.Is(openErr, gorm.ErrRecordNotFound) {
			return openErr
		}
		if errors.Is(openErr, gorm.ErrRecordNotFound) && tender.Status == TenderStatusFrozen {
			restoreStatus := strings.TrimSpace(tender.PrevStatus)
			if restoreStatus == "" {
				restoreStatus = TenderStatusBidding
			}
			res = httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", tender.ID, tender.PlantID, TenderStatusFrozen).
				Updates(map[string]any{
					"status":      restoreStatus,
					"prev_status": "",
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("标段冻结状态已变化，无法自动解冻")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", p.ID, p.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateRefund 提交保证金退付或中标转履约申请，校验非冻结、无调查中质疑与类型合法性，并由唯一索引防重。
func CreateRefund(db *gorm.DB, row *BondRefund, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.RefundNo = strings.TrimSpace(row.RefundNo)
	row.RefundType = strings.TrimSpace(row.RefundType)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.BondID == 0 || row.RefundNo == "" || utf8.RuneCountInString(row.RefundNo) > 64 {
		return invalid("关联保证金与退付单号不能为空且单号不超过64个字符")
	}
	if !validRefundType(row.RefundType) {
		return invalid("办理类型无效，仅支持未中标退付、废标退付或中标转履约")
	}
	if row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("无法识别当前退付申请人")
	}

	reqTenderID := row.TenderID
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = RefundStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	var probe BidBond
	if err := httputil.ApplyPlantScope(db.Model(&BidBond{}), "plant_id", plantIDs).
		First(&probe, "id = ? AND plant_id = ?", row.BondID, row.PlantID).Error; err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 事务首条 SQL 即对父表 WaterTender 加 FOR UPDATE，确保当前读并统一锁序。
		var tender WaterTender
		if err := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tender, "id = ? AND plant_id = ?", probe.TenderID, row.PlantID).Error; err != nil {
			return err
		}
		var bond BidBond
		if err := httputil.ApplyPlantScope(tx.Model(&BidBond{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bond, "id = ? AND plant_id = ? AND tender_id = ?", probe.ID, row.PlantID, tender.ID).Error; err != nil {
			return err
		}
		if reqTenderID > 0 && reqTenderID != bond.TenderID {
			return invalid("所选标段与保证金归属不一致")
		}
		if bond.Status != BondStatusEscrowed {
			return invalid("仅托管中状态的保证金允许发起退付或转履约申请")
		}
		if tender.Status == TenderStatusFrozen {
			return conflict("标段处于质疑冻结状态，禁止提交退付或转履约申请")
		}
		var openDummy TenderProtest
		openErr := httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND tender_id = ? AND status = ?", row.PlantID, tender.ID, ProtestStatusOpen).
			Limit(1).
			Take(&openDummy).Error
		if openErr == nil {
			return conflict("标段存在调查中质疑投诉，禁止提交退付或转履约申请")
		}
		if !errors.Is(openErr, gorm.ErrRecordNotFound) {
			return openErr
		}
		if row.RefundType == RefundTypeToPerf && !bond.IsWinner {
			return invalid("非中标人保证金禁止申请中标转履约")
		}

		row.TenderID = bond.TenderID
		row.RefundYuan = httputil.Round2(bond.AmountYuan)
		if !validPositive(row.RefundYuan) {
			return invalid("保证金退付金额无效")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该笔保证金已存在退付/转履约申请或退付单号已重复")
			}
			return err
		}
		return nil
	})
}

// ApproveRefund 异人双签审批保证金退付/转履约单，事务内再次核验标段非冻结且无调查中质疑，并原子推进保证金状态。
func ApproveRefund(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*BondRefund, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前双签审批人身份")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var probe BondRefund
	if err := httputil.ApplyPlantScope(db.Model(&BondRefund{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}
	var updated BondRefund
	err := db.Transaction(func(tx *gorm.DB) error {
		// 事务首条 SQL 即对父表 WaterTender 加 FOR UPDATE，确保当前读并统一锁序。
		var tender WaterTender
		if err := httputil.ApplyPlantScope(tx.Model(&WaterTender{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tender, "id = ? AND plant_id = ?", probe.TenderID, probe.PlantID).Error; err != nil {
			return err
		}
		var bond BidBond
		if err := httputil.ApplyPlantScope(tx.Model(&BidBond{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bond, "id = ? AND plant_id = ? AND tender_id = ?", probe.BondID, probe.PlantID, tender.ID).Error; err != nil {
			return err
		}
		var rf BondRefund
		if err := httputil.ApplyPlantScope(tx.Model(&BondRefund{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rf, "id = ? AND plant_id = ? AND bond_id = ? AND tender_id = ?", probe.ID, probe.PlantID, bond.ID, tender.ID).Error; err != nil {
			return err
		}
		if rf.Status != RefundStatusPending {
			return conflict("退付申请单当前状态不可审批")
		}
		if bond.Status != BondStatusEscrowed {
			return conflict("关联保证金已不再处于托管中状态")
		}
		if tender.Status == TenderStatusFrozen {
			return conflict("标段处于质疑冻结状态，禁止审批放款")
		}
		var openDummy TenderProtest
		openErr := httputil.ApplyPlantScope(tx.Model(&TenderProtest{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND tender_id = ? AND status = ?", rf.PlantID, tender.ID, ProtestStatusOpen).
			Limit(1).
			Take(&openDummy).Error
		if openErr == nil {
			return conflict("标段存在调查中质疑投诉，禁止审批放款")
		}
		if !errors.Is(openErr, gorm.ErrRecordNotFound) {
			return openErr
		}
		if sameActor(approverID, rf.ProposerUserID, approver, rf.Proposer) {
			return invalid("双签审批人与退付申请人必须为不同人员")
		}
		if rf.RefundType == RefundTypeToPerf && !bond.IsWinner {
			return invalid("非中标人保证金禁止办结为中标转履约")
		}

		res := httputil.ApplyPlantScope(tx.Model(&BondRefund{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rf.ID, rf.PlantID, RefundStatusPending).
			Updates(map[string]any{
				"status":           RefundStatusDone,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("退付申请状态已变化，请刷新后重试")
		}

		targetBondStatus := BondStatusRefunded
		if rf.RefundType == RefundTypeToPerf {
			targetBondStatus = BondStatusConverted
		}
		res = httputil.ApplyPlantScope(tx.Model(&BidBond{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", bond.ID, bond.PlantID, BondStatusEscrowed).
			Update("status", targetBondStatus)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("保证金状态已变化，无法完成退付或转履约办结")
		}

		return httputil.ApplyPlantScope(tx.Model(&BondRefund{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", rf.ID, rf.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
