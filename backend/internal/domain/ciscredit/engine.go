package ciscredit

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
	CustomerTypeResident   = "居民"
	CustomerTypeCommercial = "工商"
	CustomerTypeLifeline   = "医院学校消防"

	AccountStatusArrears  = "欠费催缴中"
	AccountStatusShutoff  = "已停水"
	AccountStatusRestored = "已结清复供"

	ChannelSMS        = "短信"
	ChannelDoorToDoor = "上门送达"
	ChannelRegistered = "挂号函"

	ShutoffStatusPending  = "待双签"
	ShutoffStatusExecuted = "已执行停水"
	ShutoffStatusRestored = "已复水闭环"

	ActionTypeWaive   = "违约金减免"
	ActionTypeRestore = "缴费复水"

	WaiverStatusPending  = "待双签"
	WaiverStatusVerified = "已核销"

	MinShutoffNotices     = 2
	MinShutoffOverdueDays = 30
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(s string) error   { return requestError{code: http.StatusBadRequest, message: s} }
func forbidden(s string) error { return requestError{code: http.StatusForbidden, message: s} }
func conflict(s string) error  { return requestError{code: http.StatusConflict, message: s} }

var writeMu sync.Mutex

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func validCustomerType(v string) bool {
	switch v {
	case CustomerTypeResident, CustomerTypeCommercial, CustomerTypeLifeline:
		return true
	default:
		return false
	}
}

func validNoticeChannel(v string) bool {
	switch v {
	case ChannelSMS, ChannelDoorToDoor, ChannelRegistered:
		return true
	default:
		return false
	}
}

func validWaiverAction(v string) bool {
	switch v {
	case ActionTypeWaive, ActionTypeRestore:
		return true
	default:
		return false
	}
}

func validateDualSign(approverID, proposerID uint, approverName, proposerName string) error {
	if approverID == 0 {
		return invalid("无法识别当前审批人用户身份")
	}
	if approverID == proposerID {
		return invalid("双签审批人与提请人必须为不同人员")
	}
	a := strings.TrimSpace(approverName)
	b := strings.TrimSpace(proposerName)
	if a != "" && b != "" && strings.EqualFold(a, b) {
		return invalid("双签审批人与提请人姓名不可相同")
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

// EnsureSchema 自动迁移 T81-03 供水欠费催缴、保供禁停锁与缴费复水四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&ArrearsAccount{}, &DunningNotice{}, &ShutoffOrder{}, &FeeWaiverRestore{})
}

// CreateAccount 建档供水欠费户；医院/学校/消防户服务端强制锁定保供属性。
func CreateAccount(db *gorm.DB, row *ArrearsAccount, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.AccountNo = strings.TrimSpace(row.AccountNo)
	row.CustomerName = strings.TrimSpace(row.CustomerName)
	row.CustomerType = strings.TrimSpace(row.CustomerType)
	if row.AccountNo == "" || len(row.AccountNo) > 64 {
		return invalid("水费户号不能为空且不超过64个字符")
	}
	if row.CustomerName == "" || len(row.CustomerName) > 128 {
		return invalid("客户名称不能为空且不超过128个字符")
	}
	if !validCustomerType(row.CustomerType) {
		return invalid("客户类型仅支持：居民、工商、医院学校消防")
	}
	if !finite(row.ArrearsYuan) || row.ArrearsYuan <= 0 {
		return invalid("欠费本金必须大于 0")
	}
	if !finite(row.LateFeeYuan) || row.LateFeeYuan < 0 {
		return invalid("违约金不能小于 0")
	}
	if row.OverdueDays < 0 {
		return invalid("逾期天数不能小于 0")
	}
	if row.CustomerType == CustomerTypeLifeline {
		row.IsLifeline = true
	}
	row.ID = 0
	row.ArrearsYuan = httputil.Round2(row.ArrearsYuan)
	row.LateFeeYuan = httputil.Round2(row.LateFeeYuan)
	if row.ArrearsYuan <= 0 {
		return invalid("欠费本金必须大于 0")
	}
	row.NoticeCount = 0
	row.Status = AccountStatusArrears

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("水费户号已存在")
		}
		return err
	}
	return nil
}

// CreateNotice 登记欠费催缴送达记录并原子递增账户催缴次数。
func CreateNotice(db *gorm.DB, row *DunningNotice, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.NoticeNo = strings.TrimSpace(row.NoticeNo)
	row.Channel = strings.TrimSpace(row.Channel)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.AccountID == 0 {
		return invalid("关联欠费户不能为空")
	}
	if row.NoticeNo == "" || len(row.NoticeNo) > 64 {
		return invalid("催缴单号不能为空且不超过64个字符")
	}
	if !validNoticeChannel(row.Channel) {
		return invalid("催缴方式仅支持：短信、上门送达、挂号函")
	}
	if row.Operator == "" {
		return invalid("无法识别当前催缴经办人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.SentAt == nil || row.SentAt.IsZero() {
		ts := now
		row.SentAt = &ts
	} else if isFuture(row.SentAt, now) {
		return invalid("催缴送达时间不得晚于当前时间")
	}
	row.ID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var acc ArrearsAccount
		if err := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&acc, "id = ? AND plant_id = ?", row.AccountID, row.PlantID).Error; err != nil {
			return err
		}
		if acc.Status == AccountStatusRestored {
			return invalid("已结清复供账户不可继续登记催缴记录")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("催缴单号已存在")
			}
			return err
		}
		res := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", acc.ID, acc.PlantID, AccountStatusRestored).
			Update("notice_count", gorm.Expr("notice_count + 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("欠费户状态已变化，无法更新催缴次数")
		}
		return nil
	})
}

func checkShutoffGates(acc *ArrearsAccount) error {
	if acc.IsLifeline || acc.CustomerType == CustomerTypeLifeline {
		return invalid("医院/学校/消防等民生保供户已锁定禁停红线，严禁发起或执行停水")
	}
	if acc.NoticeCount < MinShutoffNotices || acc.OverdueDays < MinShutoffOverdueDays {
		return invalid("欠费户须满 2 次催缴且逾期满 30 天方可停水")
	}
	if acc.Status != AccountStatusArrears {
		return invalid("仅欠费催缴中状态账户允许执行停水流程")
	}
	return nil
}

// CreateShutoff 发起欠费停水令申请，在事务内行锁账户并执行三大红线门禁校验。
func CreateShutoff(db *gorm.DB, row *ShutoffOrder, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.OrderNo = strings.TrimSpace(row.OrderNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.AccountID == 0 {
		return invalid("关联欠费户不能为空")
	}
	if row.OrderNo == "" || len(row.OrderNo) > 64 {
		return invalid("停水令编号不能为空且不超过64个字符")
	}
	if row.Reason == "" {
		return invalid("停水事由不能为空")
	}
	if row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("无法识别当前停水提请人")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = ShutoffStatusPending
	row.ApprovedAt = nil
	row.RestoredAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var acc ArrearsAccount
		if err := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&acc, "id = ? AND plant_id = ?", row.AccountID, row.PlantID).Error; err != nil {
			return err
		}
		if err := checkShutoffGates(&acc); err != nil {
			return err
		}
		var pendingCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
			Where("plant_id = ? AND account_id = ? AND status = ?", acc.PlantID, acc.ID, ShutoffStatusPending).
			Count(&pendingCount).Error; err != nil {
			return err
		}
		if pendingCount > 0 {
			return conflict("该欠费户存在未结清待双签停水令，禁止重复提交")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("停水令编号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveShutoff 异人双签审批欠费停水令，复验三大红线并原子更新停水令与账户状态。
func ApproveShutoff(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*ShutoffOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别当前停水审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated ShutoffOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var order ShutoffOrder
		if err := httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status != ShutoffStatusPending {
			return conflict("停水令当前状态不可审批")
		}
		if err := validateDualSign(approverID, order.ProposerUserID, approver, order.Proposer); err != nil {
			return err
		}
		var acc ArrearsAccount
		if err := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&acc, "id = ? AND plant_id = ?", order.AccountID, order.PlantID).Error; err != nil {
			return err
		}
		if err := checkShutoffGates(&acc); err != nil {
			return err
		}
		approvedAt := now
		res := httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, ShutoffStatusPending).
			Updates(map[string]any{
				"status":           ShutoffStatusExecuted,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("停水令状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", acc.ID, acc.PlantID, AccountStatusArrears).
			Update("status", AccountStatusShutoff)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("欠费户状态已变化，无法执行停水")
		}
		return httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
			First(&updated, order.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateWaiver 提交违约金减免或缴费复水双签申请（缴费复水强制全库银行回单号防重）。
func CreateWaiver(db *gorm.DB, row *FeeWaiverRestore, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.RecordNo = strings.TrimSpace(row.RecordNo)
	row.ActionType = strings.TrimSpace(row.ActionType)
	row.BankReceiptNo = strings.TrimSpace(row.BankReceiptNo)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.AccountID == 0 {
		return invalid("关联欠费户不能为空")
	}
	if row.RecordNo == "" || len(row.RecordNo) > 64 {
		return invalid("业务单号不能为空且不超过64个字符")
	}
	if !validWaiverAction(row.ActionType) {
		return invalid("业务类型仅支持：违约金减免、缴费复水")
	}
	if row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("无法识别当前申请提请人")
	}
	if !finite(row.WaiveYuan) || row.WaiveYuan < 0 || !finite(row.PaidYuan) || row.PaidYuan < 0 {
		return invalid("减免金额与实缴金额不能为负数或无效数值")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = WaiverStatusPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var acc ArrearsAccount
		if err := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&acc, "id = ? AND plant_id = ?", row.AccountID, row.PlantID).Error; err != nil {
			return err
		}
		if acc.Status == AccountStatusRestored {
			return invalid("已结清复供账户不可再发起减免或缴费复水申请")
		}
		switch row.ActionType {
		case ActionTypeWaive:
			waive := httputil.Round2(row.WaiveYuan)
			if waive <= 0 || waive > httputil.Round2(acc.LateFeeYuan) {
				return invalid("违约金减免金额必须大于 0 且不超过当前应缴违约金")
			}
			row.WaiveYuan = waive
			row.PaidYuan = 0
			row.BankReceiptNo = ""
		case ActionTypeRestore:
			paid := httputil.Round2(row.PaidYuan)
			if paid <= 0 {
				return invalid("缴费复水实缴金额必须大于 0")
			}
			if row.BankReceiptNo == "" || len(row.BankReceiptNo) > 64 {
				return invalid("缴费复水必须填写有效银行回单号且不超过64个字符")
			}
			var dupCount int64
			if err := tx.Unscoped().Model(&FeeWaiverRestore{}).
				Where("bank_receipt_no = ?", row.BankReceiptNo).
				Count(&dupCount).Error; err != nil {
				return err
			}
			if dupCount > 0 {
				return conflict("银行回单号已存在，禁止重复提交")
			}
			row.PaidYuan = paid
			row.WaiveYuan = 0
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("业务单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveWaiver 异人双签审批违约金减免或缴费复水申请。
func ApproveWaiver(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*FeeWaiverRestore, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别当前核销审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated FeeWaiverRestore
	err := db.Transaction(func(tx *gorm.DB) error {
		var w FeeWaiverRestore
		if err := httputil.ApplyPlantScope(tx.Model(&FeeWaiverRestore{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&w, "id = ?", id).Error; err != nil {
			return err
		}
		if w.Status != WaiverStatusPending {
			return conflict("单据当前状态不可审批")
		}
		if err := validateDualSign(approverID, w.ProposerUserID, approver, w.Proposer); err != nil {
			return err
		}
		var acc ArrearsAccount
		if err := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&acc, "id = ? AND plant_id = ?", w.AccountID, w.PlantID).Error; err != nil {
			return err
		}
		if acc.Status == AccountStatusRestored {
			return invalid("关联账户已结清复供，不可重复核销")
		}

		switch w.ActionType {
		case ActionTypeWaive:
			waive := httputil.Round2(w.WaiveYuan)
			if waive <= 0 || waive > httputil.Round2(acc.LateFeeYuan) {
				return invalid("减免金额超过账户当前剩余违约金，禁止超额减免")
			}
			res := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ? AND ROUND(late_fee_yuan, 2) >= ?", acc.ID, acc.PlantID, AccountStatusRestored, waive).
				Update("late_fee_yuan", gorm.Expr("ROUND(late_fee_yuan - ?, 2)", waive))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("账户剩余违约金不足或状态已变化，无法完成减免")
			}
		case ActionTypeRestore:
			receiptNo := strings.TrimSpace(w.BankReceiptNo)
			if receiptNo == "" {
				return invalid("缴费复水缺少有效银行回单号")
			}
			var dupCount int64
			if err := tx.Unscoped().Model(&FeeWaiverRestore{}).
				Where("bank_receipt_no = ? AND id <> ?", receiptNo, w.ID).
				Count(&dupCount).Error; err != nil {
				return err
			}
			if dupCount > 0 {
				return conflict("银行回单号已被其他记录使用，禁止重复复水")
			}
			required := httputil.Round2(acc.ArrearsYuan + acc.LateFeeYuan - 0.01)
			if httputil.Round2(w.PaidYuan) < required {
				return invalid("实缴金额不足以结清欠费本金与违约金，禁止复水")
			}
			res := httputil.ApplyPlantScope(tx.Model(&ArrearsAccount{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", acc.ID, acc.PlantID, AccountStatusRestored).
				Updates(map[string]any{
					"arrears_yuan":  0,
					"late_fee_yuan": 0,
					"status":        AccountStatusRestored,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("欠费户状态已变化，无法完成结清复供")
			}
			var activeShutoffs []ShutoffOrder
			if err := httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("plant_id = ? AND account_id = ? AND status = ?", acc.PlantID, acc.ID, ShutoffStatusExecuted).
				Find(&activeShutoffs).Error; err != nil {
				return err
			}
			restoredAt := now
			for _, so := range activeShutoffs {
				sRes := httputil.ApplyPlantScope(tx.Model(&ShutoffOrder{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ? AND status = ?", so.ID, so.PlantID, ShutoffStatusExecuted).
					Updates(map[string]any{
						"status":      ShutoffStatusRestored,
						"restored_at": restoredAt,
					})
				if sRes.Error != nil {
					return sRes.Error
				}
				if sRes.RowsAffected != 1 {
					return conflict("关联停水令状态已变化，无法完成复水闭环")
				}
			}
		default:
			return invalid("不支持的减免或复水业务类型")
		}

		approvedAt := now
		wRes := httputil.ApplyPlantScope(tx.Model(&FeeWaiverRestore{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", w.ID, w.PlantID, WaiverStatusPending).
			Updates(map[string]any{
				"status":           WaiverStatusVerified,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if wRes.Error != nil {
			return wRes.Error
		}
		if wRes.RowsAffected != 1 {
			return conflict("单据状态已变化，请刷新后重试")
		}
		return httputil.ApplyPlantScope(tx.Model(&FeeWaiverRestore{}), "plant_id", plantIDs).
			First(&updated, w.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
