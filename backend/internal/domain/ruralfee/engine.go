package ruralfee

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
	MaxUnitPriceYuan = 1e6
	MaxVolumeM3      = 1e9
	MaxAmountYuan    = 1e12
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

// EnsureSchema 初始化 T82-01 农村供水联户分摊水费、特困减免与财政转移支付数据表。
// 对存量老库在建 bank_receipt_no 唯一索引前平滑将列改可空（MySQL）、清洗历史空串为 NULL 并清理旧非唯一索引。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if db.Migrator().HasTable(&ClusterWaterBill{}) && db.Migrator().HasColumn(&ClusterWaterBill{}, "bank_receipt_no") {
		if db.Dialector.Name() == "mysql" {
			needModify := true
			if cols, err := db.Migrator().ColumnTypes(&ClusterWaterBill{}); err == nil {
				for _, col := range cols {
					if strings.EqualFold(col.Name(), "bank_receipt_no") {
						if nullable, ok := col.Nullable(); ok && nullable {
							needModify = false
						}
						break
					}
				}
			}
			if needModify {
				if err := db.Exec("ALTER TABLE t82_rf_bills MODIFY COLUMN bank_receipt_no varchar(64) NULL").Error; err != nil {
					return err
				}
			}
		}
		if err := db.Exec("UPDATE t82_rf_bills SET bank_receipt_no = NULL WHERE bank_receipt_no = ''").Error; err != nil {
			return err
		}
		if indexes, err := db.Migrator().GetIndexes(&ClusterWaterBill{}); err == nil {
			for _, idx := range indexes {
				cols := idx.Columns()
				if len(cols) == 1 && strings.EqualFold(cols[0], "bank_receipt_no") {
					if unique, ok := idx.Unique(); !ok || !unique {
						if err := db.Migrator().DropIndex(&ClusterWaterBill{}, idx.Name()); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return db.AutoMigrate(&VillageCluster{}, &ClusterWaterBill{}, &DestituteExemption{}, &FiscalTransfer{})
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

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func validPeriodMonth(s string) bool {
	if len(s) != 7 || s[4] != '-' {
		return false
	}
	_, err := time.Parse("2006-01", s)
	return err == nil
}

func sameActorStrict(reviewerID, creatorID uint, reviewerName, creatorName string) bool {
	if reviewerID == 0 || creatorID == 0 || reviewerID == creatorID {
		return true
	}
	a := strings.TrimSpace(reviewerName)
	b := strings.TrimSpace(creatorName)
	return a != "" && b != "" && strings.EqualFold(a, b)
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
		strings.Contains(s, "duplicate key") ||
		strings.Contains(s, "duplicated key") ||
		strings.Contains(s, "error 1062")
}

// CreateCluster 登记农村供水村级联户台账，初始化为正常收缴状态。
func CreateCluster(db *gorm.DB, row *VillageCluster) error {
	if db == nil || row == nil {
		return invalid("联户台账参数无效")
	}
	if row.PlantID == 0 {
		return invalid("归属厂站编号无效")
	}
	var err error
	if row.ClusterCode, err = requireText("联户编码", row.ClusterCode, 64); err != nil {
		return err
	}
	if row.VillageName, err = requireText("村组名称", row.VillageName, 128); err != nil {
		return err
	}
	if row.HouseholdCount <= 0 {
		return invalid("联户户数必须大于 0")
	}
	if !isFinite(row.UnitPriceYuan) || row.UnitPriceYuan <= 0 || row.UnitPriceYuan > MaxUnitPriceYuan {
		return invalid("执行水价必须为大于 0 且不超过合理上限的有效数值")
	}
	roundedPrice := httputil.Round2(row.UnitPriceYuan)
	if roundedPrice <= 0 || roundedPrice > MaxUnitPriceYuan {
		return invalid("执行水价必须为大于 0 且不超过合理上限的有效数值")
	}

	row.ID = 0
	row.UnitPriceYuan = roundedPrice
	row.Status = ClusterStatusNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("联户编码已存在，请勿重复登记")
		}
		return err
	}
	return nil
}

// CreateBill 生成农村联户分摊水费账单；事务内校验联户归属与正常收缴状态，服务端强制计算应收金额。
func CreateBill(db *gorm.DB, row *ClusterWaterBill, now time.Time) error {
	if db == nil || row == nil {
		return invalid("水费账单参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.PlantID == 0 || row.ClusterID == 0 {
		return invalid("归属厂站或联户编号无效")
	}
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	var err error
	if row.BillNo, err = requireText("水费账单编号", row.BillNo, 64); err != nil {
		return err
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("账期月份格式必须为 YYYY-MM")
	}
	if !isFinite(row.VolumeM3) || row.VolumeM3 <= 0 || row.VolumeM3 > MaxVolumeM3 {
		return invalid("抄表用水量必须大于 0 且不超过合理上限")
	}
	roundedVol := httputil.Round2(row.VolumeM3)
	if roundedVol <= 0 || roundedVol > MaxVolumeM3 {
		return invalid("抄表用水量必须大于 0 且不超过合理上限")
	}
	row.VolumeM3 = roundedVol
	if row.Creator, err = requireText("账单制单人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
		return invalid("无法识别当前账单制单人")
	}
	if row.BilledAt == nil || row.BilledAt.IsZero() {
		t := now
		row.BilledAt = &t
	} else if isFuture(row.BilledAt, now) {
		return invalid("开账时间不得晚于当前时间")
	} else {
		t := row.BilledAt.UTC()
		row.BilledAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var cluster VillageCluster
		if err := httputil.ApplyPlantScope(tx.Model(&VillageCluster{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cluster, "id = ? AND plant_id = ?", row.ClusterID, row.PlantID).Error; err != nil {
			return err
		}
		if cluster.Status != ClusterStatusNormal {
			return invalid("该农村联户当前为暂停供水状态，禁止生成水费账单")
		}

		rawReceivable := row.VolumeM3 * cluster.UnitPriceYuan
		if !isFinite(rawReceivable) {
			return invalid("应收水费核算结果溢出")
		}
		receivable := httputil.Round2(rawReceivable)
		if !isFinite(receivable) || receivable <= 0 || receivable > MaxAmountYuan {
			return invalid("应收水费核算结果无效")
		}

		row.ID = 0
		row.ReceivableYuan = receivable
		row.PaidYuan = 0
		row.BankReceiptNo = nil
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.Status = BillStatusPending
		row.VerifiedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该联户当月账单或账单编号已存在，禁止重复开账")
			}
			return err
		}
		return nil
	})
}

// VerifyBill 异人复核并核销联户水费账单；校验足额实缴、银行回单全库唯一与条件更新 RowsAffected == 1。
func VerifyBill(db *gorm.DB, id uint, plantIDs []uint, paidYuan float64, bankReceiptNo string, reviewer string, reviewerID uint, now time.Time) (*ClusterWaterBill, error) {
	if db == nil || id == 0 {
		return nil, invalid("账单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	var err error
	if bankReceiptNo, err = requireText("银行回单号", bankReceiptNo, 64); err != nil {
		return nil, err
	}
	if reviewer, err = requireText("核销复核人", reviewer, 64); err != nil {
		return nil, err
	}
	if !isFinite(paidYuan) || paidYuan <= 0 || paidYuan > MaxAmountYuan {
		return nil, invalid("实缴水费金额必须大于 0 且不超过合理上限")
	}
	roundedPaid := httputil.Round2(paidYuan)
	if roundedPaid <= 0 || roundedPaid > MaxAmountYuan {
		return nil, invalid("实缴水费金额必须大于 0 且不超过合理上限")
	}
	if reviewerID == 0 {
		return nil, invalid("无法识别当前核销复核人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated ClusterWaterBill
	err = db.Transaction(func(tx *gorm.DB) error {
		var bill ClusterWaterBill
		if err := httputil.ApplyPlantScope(tx.Model(&ClusterWaterBill{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, id).Error; err != nil {
			return err
		}
		if bill.Status != BillStatusPending {
			return conflict("该水费账单已核销或状态已变化，无法重复核销")
		}
		if sameActorStrict(reviewerID, bill.CreatorUserID, reviewer, bill.Creator) {
			return invalid("核销复核人与账单制单人必须为不同人员")
		}
		minPaid := httputil.Round2(bill.ReceivableYuan - 0.01)
		if roundedPaid < minPaid {
			return invalid("实缴水费金额不足，须不低于应收水费允许误差下限")
		}

		var dupRows []ClusterWaterBill
		if err := tx.Unscoped().Model(&ClusterWaterBill{}).
			Select("id").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("bank_receipt_no = ? AND id <> ?", bankReceiptNo, bill.ID).
			Find(&dupRows).Error; err != nil {
			return err
		}
		if len(dupRows) > 0 {
			return conflict("银行回单号已被其他账单核销，禁止重复使用")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ClusterWaterBill{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", bill.ID, bill.PlantID, BillStatusPending).
			Updates(map[string]any{
				"paid_yuan":        roundedPaid,
				"bank_receipt_no":  bankReceiptNo,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"status":           BillStatusVerified,
				"verified_at":      now,
			})
		if res.Error != nil {
			if isDuplicateErr(res.Error) {
				return conflict("银行回单号已被其他账单核销，禁止重复使用")
			}
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("水费账单状态已变化，请刷新后重试")
		}
		return httputil.ApplyPlantScope(tx.Model(&ClusterWaterBill{}), "plant_id", plantIDs).
			First(&updated, bill.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateExemption 申报特困/五保户兜底减免；校验同厂站联户、单户月兜底封顶 200 元与同户同月防重。
func CreateExemption(db *gorm.DB, row *DestituteExemption) error {
	if db == nil || row == nil {
		return invalid("特困减免参数无效")
	}
	if row.PlantID == 0 || row.ClusterID == 0 {
		return invalid("归属厂站或联户编号无效")
	}
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	var err error
	if row.ExemptNo, err = requireText("减免单号", row.ExemptNo, 64); err != nil {
		return err
	}
	if row.HouseholdCode, err = requireText("特困户号", row.HouseholdCode, 64); err != nil {
		return err
	}
	if row.HouseholdName, err = requireText("户主姓名", row.HouseholdName, 64); err != nil {
		return err
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("账期月份格式必须为 YYYY-MM")
	}
	if !isFinite(row.ExemptYuan) || row.ExemptYuan <= 0 || row.ExemptYuan > MaxExemptYuanPerHousehold {
		return invalid("单户月兜底减免金额必须在 (0, 200] 元区间内")
	}
	rounded := httputil.Round2(row.ExemptYuan)
	if rounded <= 0 || rounded > MaxExemptYuanPerHousehold {
		return invalid("单户月兜底减免金额必须在 (0, 200] 元区间内")
	}
	if row.Applicant, err = requireText("减免申请人", row.Applicant, 64); err != nil {
		return err
	}
	if row.ApplicantUserID == 0 {
		return invalid("无法识别当前减免申请人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var cluster VillageCluster
		if err := httputil.ApplyPlantScope(tx.Model(&VillageCluster{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cluster, "id = ? AND plant_id = ?", row.ClusterID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.ExemptYuan = rounded
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = ExemptStatusPending
		row.ApprovedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该特困户当月减免记录或减免单号已存在，禁止重复申领")
			}
			return err
		}
		return nil
	})
}

// ApproveExemption 异人双签审批特困/五保户水费兜底减免单。
func ApproveExemption(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*DestituteExemption, error) {
	if db == nil || id == 0 {
		return nil, invalid("减免单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	var err error
	if approver, err = requireText("减免审批人", approver, 64); err != nil {
		return nil, err
	}
	if approverID == 0 {
		return nil, invalid("无法识别当前减免审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated DestituteExemption
	err = db.Transaction(func(tx *gorm.DB) error {
		var ex DestituteExemption
		if err := httputil.ApplyPlantScope(tx.Model(&DestituteExemption{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ex, id).Error; err != nil {
			return err
		}
		if ex.Status != ExemptStatusPending {
			return conflict("该特困减免单已审批或状态已变化，无法重复审批")
		}
		if sameActorStrict(approverID, ex.ApplicantUserID, approver, ex.Applicant) {
			return invalid("特困减免审批人与申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&DestituteExemption{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ex.ID, ex.PlantID, ExemptStatusPending).
			Updates(map[string]any{
				"status":           ExemptStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("特困减免单状态已变化，请刷新后重试")
		}
		return httputil.ApplyPlantScope(tx.Model(&DestituteExemption{}), "plant_id", plantIDs).
			First(&updated, ex.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateTransfer 申报县财政农村供水运维转移支付；校验同厂站同月至少存在 1 条账单记录与凭证防重。
func CreateTransfer(db *gorm.DB, row *FiscalTransfer) error {
	if db == nil || row == nil {
		return invalid("财政转移支付参数无效")
	}
	if row.PlantID == 0 {
		return invalid("归属厂站编号无效")
	}
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	var err error
	if row.TransferNo, err = requireText("拨付单号", row.TransferNo, 64); err != nil {
		return err
	}
	if row.VoucherNo, err = requireText("财政凭证号", row.VoucherNo, 64); err != nil {
		return err
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("账期月份格式必须为 YYYY-MM")
	}
	if !isFinite(row.GrantYuan) || row.GrantYuan <= 0 || row.GrantYuan > MaxAmountYuan {
		return invalid("财政拨付金额必须大于 0 且不超过合理上限")
	}
	rounded := httputil.Round2(row.GrantYuan)
	if rounded <= 0 || rounded > MaxAmountYuan {
		return invalid("财政拨付金额必须大于 0 且不超过合理上限")
	}
	if row.Proposer, err = requireText("转移支付申报人", row.Proposer, 64); err != nil {
		return err
	}
	if row.ProposerUserID == 0 {
		return invalid("无法识别当前转移支付申报人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var billCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&ClusterWaterBill{}), "plant_id", []uint{row.PlantID}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			Count(&billCnt).Error; err != nil {
			return err
		}
		if billCnt == 0 {
			return invalid("该厂站当月尚无联户水费账单记录，禁止申报财政运维转移支付")
		}

		row.ID = 0
		row.GrantYuan = rounded
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = TransferStatusPending
		row.ApprovedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该厂站当月财政转移支付、拨付单号或财政凭证号已存在，禁止重复申报")
			}
			return err
		}
		return nil
	})
}

// ApproveTransfer 异人双签审批财政运维转移支付；事务内拦截同厂站同月存在未闭环待双签的特困减免单。
func ApproveTransfer(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*FiscalTransfer, error) {
	if db == nil || id == 0 {
		return nil, invalid("转移支付单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	var err error
	if approver, err = requireText("转移支付审批人", approver, 64); err != nil {
		return nil, err
	}
	if approverID == 0 {
		return nil, invalid("无法识别当前转移支付审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外只读探测目标厂站，避免 MySQL REPEATABLE READ 事务首条无锁读过早固化 ReadView。
	var meta FiscalTransfer
	if err = httputil.ApplyPlantScope(db.Model(&FiscalTransfer{}), "plant_id", plantIDs).
		Select("id", "plant_id", "period_month").
		First(&meta, id).Error; err != nil {
		return nil, err
	}

	var updated FiscalTransfer
	err = db.Transaction(func(tx *gorm.DB) error {
		// 按全局统一锁序先锁同厂站全部 VillageCluster（Order id ASC FOR UPDATE），与 CreateExemption 形成严格互斥防并发穿透。
		var clusters []VillageCluster
		if err := httputil.ApplyPlantScope(tx.Model(&VillageCluster{}), "plant_id", []uint{meta.PlantID}).
			Select("id").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ?", meta.PlantID).
			Order("id ASC").
			Find(&clusters).Error; err != nil {
			return err
		}

		var tr FiscalTransfer
		if err := httputil.ApplyPlantScope(tx.Model(&FiscalTransfer{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tr, "id = ? AND plant_id = ?", meta.ID, meta.PlantID).Error; err != nil {
			return err
		}
		if tr.Status != TransferStatusPending {
			return conflict("该财政转移支付单已拨付或状态已变化，无法重复审批")
		}
		if sameActorStrict(approverID, tr.ProposerUserID, approver, tr.Proposer) {
			return invalid("财政转移支付审批人与申报人必须为不同人员")
		}

		// 对同厂站同月待双签特困减免单执行 FOR UPDATE 当前读，防止并发新建/审批穿透门禁。
		var pendingExempts []DestituteExemption
		if err := httputil.ApplyPlantScope(tx.Model(&DestituteExemption{}), "plant_id", []uint{tr.PlantID}).
			Select("id").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ? AND status = ?", tr.PlantID, tr.PeriodMonth, ExemptStatusPending).
			Find(&pendingExempts).Error; err != nil {
			return err
		}
		if len(pendingExempts) > 0 {
			return invalid("该厂站当月尚有待双签的特困/五保户减免单，须全部审批闭环后再拨付财政补贴")
		}

		res := httputil.ApplyPlantScope(tx.Model(&FiscalTransfer{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", tr.ID, tr.PlantID, TransferStatusPending).
			Updates(map[string]any{
				"status":           TransferStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("财政转移支付单状态已变化，请刷新后重试")
		}
		return httputil.ApplyPlantScope(tx.Model(&FiscalTransfer{}), "plant_id", plantIDs).
			First(&updated, tr.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
