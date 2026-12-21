package ruralfee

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
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 初始化 T82-01 农村供水联户分摊水费、特困减免与财政转移支付数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&VillageCluster{}, &ClusterWaterBill{}, &DestituteExemption{}, &FiscalTransfer{})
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
	if reviewerID == 0 || (creatorID > 0 && reviewerID == creatorID) {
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
	row.ClusterCode = strings.TrimSpace(row.ClusterCode)
	row.VillageName = strings.TrimSpace(row.VillageName)
	if row.ClusterCode == "" || row.VillageName == "" {
		return invalid("联户编码与村组名称不能为空")
	}
	if row.HouseholdCount <= 0 {
		return invalid("联户户数必须大于 0")
	}
	if !isFinite(row.UnitPriceYuan) || row.UnitPriceYuan <= 0 {
		return invalid("执行水价必须为大于 0 的有效数值")
	}

	row.ID = 0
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
	row.BillNo = strings.TrimSpace(row.BillNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.BillNo == "" {
		return invalid("水费账单编号不能为空")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("账期月份格式必须为 YYYY-MM")
	}
	if !isFinite(row.VolumeM3) || row.VolumeM3 <= 0 {
		return invalid("抄表用水量必须大于 0")
	}
	if row.Creator == "" || row.CreatorUserID == 0 {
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

		receivable := httputil.Round2(row.VolumeM3 * cluster.UnitPriceYuan)
		if !isFinite(receivable) || receivable <= 0 {
			return invalid("应收水费核算结果无效")
		}

		row.ID = 0
		row.ReceivableYuan = receivable
		row.PaidYuan = 0
		row.BankReceiptNo = ""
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
	bankReceiptNo = strings.TrimSpace(bankReceiptNo)
	reviewer = strings.TrimSpace(reviewer)
	if bankReceiptNo == "" {
		return nil, invalid("银行回单号不能为空")
	}
	if !isFinite(paidYuan) || paidYuan <= 0 {
		return nil, invalid("实缴水费金额必须大于 0")
	}
	if reviewerID == 0 || reviewer == "" {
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
	err := db.Transaction(func(tx *gorm.DB) error {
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
		if paidYuan < minPaid {
			return invalid("实缴水费金额不足，须不低于应收水费允许误差下限")
		}

		var dupCnt int64
		if err := tx.Unscoped().Model(&ClusterWaterBill{}).
			Where("bank_receipt_no = ? AND id <> ?", bankReceiptNo, bill.ID).
			Count(&dupCnt).Error; err != nil {
			return err
		}
		if dupCnt > 0 {
			return conflict("银行回单号已被其他账单核销，禁止重复使用")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ClusterWaterBill{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", bill.ID, bill.PlantID, BillStatusPending).
			Updates(map[string]any{
				"paid_yuan":        httputil.Round2(paidYuan),
				"bank_receipt_no":  bankReceiptNo,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"status":           BillStatusVerified,
				"verified_at":      now,
			})
		if res.Error != nil {
			if isDuplicateErr(res.Error) {
				return conflict("银行回单号重复，核销冲突")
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
	row.HouseholdCode = strings.TrimSpace(row.HouseholdCode)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.ExemptNo = strings.TrimSpace(row.ExemptNo)
	row.HouseholdName = strings.TrimSpace(row.HouseholdName)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.HouseholdCode == "" || row.ExemptNo == "" || row.HouseholdName == "" {
		return invalid("减免单号、特困户号与户主姓名均不能为空")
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
	if row.Applicant == "" || row.ApplicantUserID == 0 {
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
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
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
	err := db.Transaction(func(tx *gorm.DB) error {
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
	row.TransferNo = strings.TrimSpace(row.TransferNo)
	row.VoucherNo = strings.TrimSpace(row.VoucherNo)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.TransferNo == "" || row.VoucherNo == "" {
		return invalid("拨付单号与财政凭证号均不能为空")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("账期月份格式必须为 YYYY-MM")
	}
	if !isFinite(row.GrantYuan) || row.GrantYuan <= 0 {
		return invalid("财政拨付金额必须大于 0")
	}
	rounded := httputil.Round2(row.GrantYuan)
	if rounded <= 0 {
		return invalid("财政拨付金额必须大于 0")
	}
	if row.Proposer == "" || row.ProposerUserID == 0 {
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
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前转移支付审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated FiscalTransfer
	err := db.Transaction(func(tx *gorm.DB) error {
		var tr FiscalTransfer
		if err := httputil.ApplyPlantScope(tx.Model(&FiscalTransfer{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tr, id).Error; err != nil {
			return err
		}
		if tr.Status != TransferStatusPending {
			return conflict("该财政转移支付单已拨付或状态已变化，无法重复审批")
		}
		if sameActorStrict(approverID, tr.ProposerUserID, approver, tr.Proposer) {
			return invalid("财政转移支付审批人与申报人必须为不同人员")
		}

		var pendingExempts int64
		if err := httputil.ApplyPlantScope(tx.Model(&DestituteExemption{}), "plant_id", []uint{tr.PlantID}).
			Where("plant_id = ? AND period_month = ? AND status = ?", tr.PlantID, tr.PeriodMonth, ExemptStatusPending).
			Count(&pendingExempts).Error; err != nil {
			return err
		}
		if pendingExempts > 0 {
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
