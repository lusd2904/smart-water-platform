package cisinvoice

import (
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	BillStatusOpen   = "可开票"
	BillStatusFull   = "已开足"
	BillStatusClosed = "月结锁定"

	InvoiceTypeSpecial = "数电专票"
	InvoiceTypeNormal  = "数电普票"

	InvoiceStatusValid       = "正常有效"
	InvoiceStatusRedPending  = "红冲待审"
	InvoiceStatusRedReversed = "已红冲"

	RedStatusPending  = "待审核"
	RedStatusApproved = "已核准红冲"
	RedStatusRejected = "已驳回"

	CloseStatusDraft  = "待定稿"
	CloseStatusClosed = "已结账"

	amountEps = 1e-9
)

var periodMonthRe = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])$`)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 自动迁移 T84-01 水费数电开票、红冲双签与月度税控结账四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&WaterBillQuota{}, &WaterInvoice{}, &RedCreditNote{}, &TaxMonthClose{})
}

func validPeriodMonth(s string) bool {
	m := periodMonthRe.FindStringSubmatch(strings.TrimSpace(s))
	if len(m) != 3 {
		return false
	}
	y, err := strconv.Atoi(m[1])
	return err == nil && y >= 2000 && y <= 2100
}

func validInvoiceType(v string) bool {
	return v == InvoiceTypeSpecial || v == InvoiceTypeNormal
}

func parsePositiveYuan(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	r := httputil.Round2(v)
	if r <= 0 {
		return 0, false
	}
	return r, true
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func samePerson(uid1, uid2 uint, name1, name2 string) bool {
	if uid1 == 0 || uid2 == 0 || uid1 == uid2 {
		return true
	}
	n1 := strings.TrimSpace(name1)
	n2 := strings.TrimSpace(name2)
	if n1 == "" || n2 == "" {
		return true
	}
	return strings.EqualFold(n1, n2)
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

// checkMonthNotClosedLocked 遵循统一锁序第 1 层：行锁 TaxMonthClose 并校验当月未结账。
func checkMonthNotClosedLocked(tx *gorm.DB, plantIDs []uint, plantID uint, periodMonth string) error {
	var cl TaxMonthClose
	err := httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
		First(&cl).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if cl.Status == CloseStatusClosed {
		return invalid("该厂站当月已完成税控结账锁定，禁止执行该业务操作")
	}
	return nil
}

// lockAndSummarizeMonthTx 在已锁 TaxMonthClose 的前提下，按统一锁序
// WaterBillQuota -> WaterInvoice -> RedCreditNote 锁定当月全部记录并汇总指标。
func lockAndSummarizeMonthTx(tx *gorm.DB, plantIDs []uint, plantID uint, periodMonth string) (bills []WaterBillQuota, totalIssued, totalRed float64, openRedCount int64, err error) {
	if err = httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
		Order("id ASC").
		Find(&bills).Error; err != nil {
		return nil, 0, 0, 0, err
	}
	if len(bills) == 0 {
		return bills, 0, 0, 0, nil
	}
	billIDs := make([]uint, 0, len(bills))
	for _, b := range bills {
		billIDs = append(billIDs, b.ID)
	}

	var invoices []WaterInvoice
	if err = httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND bill_id IN ?", plantID, billIDs).
		Order("id ASC").
		Find(&invoices).Error; err != nil {
		return nil, 0, 0, 0, err
	}
	var issuedSum float64
	for _, inv := range invoices {
		if math.IsNaN(inv.AmountYuan) || math.IsInf(inv.AmountYuan, 0) {
			return nil, 0, 0, 0, invalid("开票金额数据异常，无法执行月度汇总")
		}
		issuedSum += inv.AmountYuan
		if math.IsNaN(issuedSum) || math.IsInf(issuedSum, 0) {
			return nil, 0, 0, 0, invalid("当月开票总额累加溢出，无法执行月度汇总")
		}
	}

	var redNotes []RedCreditNote
	if err = httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND bill_id IN ?", plantID, billIDs).
		Order("id ASC").
		Find(&redNotes).Error; err != nil {
		return nil, 0, 0, 0, err
	}
	var redSum float64
	for _, rn := range redNotes {
		switch rn.Status {
		case RedStatusApproved:
			if math.IsNaN(rn.AmountYuan) || math.IsInf(rn.AmountYuan, 0) {
				return nil, 0, 0, 0, invalid("红冲金额数据异常，无法执行月度汇总")
			}
			redSum += rn.AmountYuan
			if math.IsNaN(redSum) || math.IsInf(redSum, 0) {
				return nil, 0, 0, 0, invalid("当月红冲总额累加溢出，无法执行月度汇总")
			}
		case RedStatusPending:
			openRedCount++
		}
	}
	return bills, httputil.Round2(issuedSum), httputil.Round2(redSum), openRedCount, nil
}

// CreateBill 登记已实收可开票水费账单台账。
func CreateBill(db *gorm.DB, row *WaterBillQuota, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("水费账单参数不能为空")
	}
	if len(plantIDs) == 0 || row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.BillNo = strings.TrimSpace(row.BillNo)
	row.CustomerName = strings.TrimSpace(row.CustomerName)
	row.TaxNo = strings.TrimSpace(row.TaxNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.BillNo == "" || utf8.RuneCountInString(row.BillNo) > 64 {
		return invalid("账单编号不能为空且不超过64个字符")
	}
	if row.CustomerName == "" || utf8.RuneCountInString(row.CustomerName) > 128 {
		return invalid("客户名称不能为空且不超过128个字符")
	}
	if row.TaxNo == "" || utf8.RuneCountInString(row.TaxNo) > 64 {
		return invalid("纳税人识别号不能为空且不超过64个字符")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("所属账期格式必须为 YYYY-MM")
	}
	paid, ok := parsePositiveYuan(row.PaidYuan)
	if !ok {
		return invalid("实收可开票金额舍入至分后必须大于 0")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前账单登记人或姓名超过64个字符")
	}

	row.ID = 0
	row.PaidYuan = paid
	row.InvoicedYuan = 0
	row.RemainingYuan = paid
	row.Status = BillStatusOpen

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := checkMonthNotClosedLocked(tx, plantIDs, row.PlantID, row.PeriodMonth); err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("水费账单编号已存在")
			}
			return err
		}
		return nil
	})
}

// CreateInvoice 原子开具水费数电发票，统一锁序 TaxMonthClose -> WaterBillQuota，严防超开。
func CreateInvoice(db *gorm.DB, row *WaterInvoice, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("数电发票参数不能为空")
	}
	if len(plantIDs) == 0 || row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.InvoiceNo = strings.TrimSpace(row.InvoiceNo)
	row.InvoiceType = strings.TrimSpace(row.InvoiceType)
	row.Issuer = strings.TrimSpace(row.Issuer)
	if row.BillID == 0 {
		return invalid("关联水费账单不能为空")
	}
	if row.InvoiceNo == "" || utf8.RuneCountInString(row.InvoiceNo) > 64 {
		return invalid("发票号码不能为空且不超过64个字符")
	}
	if !validInvoiceType(row.InvoiceType) {
		return invalid("发票类型仅支持：数电专票、数电普票")
	}
	amt, ok := parsePositiveYuan(row.AmountYuan)
	if !ok {
		return invalid("开票金额舍入至分后必须大于 0")
	}
	if row.IssuerUserID == 0 || row.Issuer == "" || utf8.RuneCountInString(row.Issuer) > 64 {
		return invalid("无法识别当前开票人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.IssuedAt == nil || row.IssuedAt.IsZero() {
		ts := now
		row.IssuedAt = &ts
	} else if isFuture(row.IssuedAt, now) {
		return invalid("开票时间不得晚于当前时间")
	}

	row.ID = 0
	row.AmountYuan = amt
	row.Status = InvoiceStatusValid

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁预读定位账期月份，确保事务内首条 SQL 即为 FOR UPDATE 当前读且严格遵循父->子锁序
	var peek WaterBillQuota
	if err := httputil.ApplyPlantScope(db.Model(&WaterBillQuota{}), "plant_id", plantIDs).
		Select("id", "plant_id", "period_month").
		First(&peek, "id = ? AND plant_id = ?", row.BillID, row.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := checkMonthNotClosedLocked(tx, plantIDs, peek.PlantID, peek.PeriodMonth); err != nil {
			return err
		}

		var bill WaterBillQuota
		if err := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, "id = ? AND plant_id = ?", row.BillID, row.PlantID).Error; err != nil {
			return err
		}
		if bill.PlantID != peek.PlantID || bill.PeriodMonth != peek.PeriodMonth {
			return conflict("水费账单归属或账期已变化，请刷新后重试")
		}
		if bill.Status == BillStatusClosed {
			return invalid("关联水费账单已月结锁定，禁止开具发票")
		}
		if bill.Status != BillStatusOpen {
			return conflict("水费账单可开票额度已耗尽或状态不可开票")
		}
		if bill.RemainingYuan+amountEps < amt {
			return conflict("开票金额超出账单剩余可开票额度，严禁超开")
		}

		rawInvoiced := bill.InvoicedYuan + amt
		if math.IsNaN(rawInvoiced) || math.IsInf(rawInvoiced, 0) {
			return invalid("账单累计开票金额溢出")
		}
		newInvoiced := httputil.Round2(rawInvoiced)
		newRemaining := httputil.Round2(bill.PaidYuan - newInvoiced)
		if newRemaining < -amountEps {
			return conflict("开票金额超出账单实收可开票总额，严禁超开")
		}
		newStatus := BillStatusOpen
		if newRemaining <= amountEps {
			newRemaining = 0
			newStatus = BillStatusFull
		}

		res := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_yuan >= ?",
				bill.ID, bill.PlantID, BillStatusOpen, amt-amountEps).
			Updates(map[string]any{
				"invoiced_yuan":  newInvoiced,
				"remaining_yuan": newRemaining,
				"status":         newStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("水费账单可开票额度不足或状态已变化，拒绝开票")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("数电发票号码已存在")
			}
			return err
		}
		return nil
	})
}

// CreateRedNote 发起红字冲销申请，统一锁序 TaxMonthClose -> WaterBillQuota -> WaterInvoice。
func CreateRedNote(db *gorm.DB, row *RedCreditNote, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("红字冲销申请参数不能为空")
	}
	if len(plantIDs) == 0 || row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.RedNo = strings.TrimSpace(row.RedNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.InvoiceID == 0 {
		return invalid("关联原数电发票不能为空")
	}
	if row.RedNo == "" || utf8.RuneCountInString(row.RedNo) > 64 {
		return invalid("红冲单号不能为空且不超过64个字符")
	}
	if row.Reason == "" {
		return invalid("红字冲销原因不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前红冲申请人身份或姓名超过64个字符")
	}

	reqBillID := row.BillID
	row.ID = 0
	row.Status = RedStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁预读定位 bill_id 与 period_month，避免事务内过早固化 ReadView
	var peekInv WaterInvoice
	if err := httputil.ApplyPlantScope(db.Model(&WaterInvoice{}), "plant_id", plantIDs).
		Select("id", "bill_id", "plant_id").
		First(&peekInv, "id = ? AND plant_id = ?", row.InvoiceID, row.PlantID).Error; err != nil {
		return err
	}
	if reqBillID > 0 && reqBillID != peekInv.BillID {
		return invalid("红冲申请关联账单与原发票所属账单不一致")
	}
	var peekBill WaterBillQuota
	if err := httputil.ApplyPlantScope(db.Model(&WaterBillQuota{}), "plant_id", plantIDs).
		Select("id", "plant_id", "period_month").
		First(&peekBill, "id = ? AND plant_id = ?", peekInv.BillID, peekInv.PlantID).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// 严格统一锁序：TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote
		if err := checkMonthNotClosedLocked(tx, plantIDs, peekBill.PlantID, peekBill.PeriodMonth); err != nil {
			return err
		}

		var bill WaterBillQuota
		if err := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, "id = ? AND plant_id = ?", peekBill.ID, peekBill.PlantID).Error; err != nil {
			return err
		}
		if bill.PlantID != row.PlantID || bill.PeriodMonth != peekBill.PeriodMonth {
			return conflict("水费账单归属或账期已变化，请刷新后重试")
		}
		if bill.Status == BillStatusClosed {
			return invalid("关联水费账单已月结锁定，禁止发起红字冲销")
		}

		var inv WaterInvoice
		if err := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&inv, "id = ? AND plant_id = ?", row.InvoiceID, row.PlantID).Error; err != nil {
			return err
		}
		if inv.PlantID != bill.PlantID || inv.BillID != bill.ID {
			return conflict("原发票关联账单关系异常，拒绝红冲")
		}
		if reqBillID > 0 && reqBillID != inv.BillID {
			return invalid("红冲申请关联账单与原发票所属账单不一致")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND invoice_id = ? AND status = ?", inv.PlantID, inv.ID, RedStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该发票已存在待审核红字冲销单，请勿重复发起")
		}
		if inv.Status != InvoiceStatusValid {
			return invalid("仅正常有效状态的水费发票允许发起红字冲销")
		}

		amt, ok := parsePositiveYuan(inv.AmountYuan)
		if !ok {
			return invalid("原发票金额无效，无法发起红字冲销")
		}
		row.BillID = inv.BillID
		row.AmountYuan = amt

		resInv := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", inv.ID, inv.PlantID, InvoiceStatusValid).
			Update("status", InvoiceStatusRedPending)
		if resInv.Error != nil {
			return resInv.Error
		}
		if resInv.RowsAffected != 1 {
			return conflict("原发票状态已变化，无法置为红冲待审")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("红字冲销单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveRedNote 三方异人双签核准红冲：审批人须同时不同于红冲申请人与原发票开票人，
// 按统一锁序 TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote 原子红冲并回补账单额度。
func ApproveRedNote(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*RedCreditNote, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前红冲审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁预读定位 plant_id / bill_id / invoice_id / period_month
	var peekRed RedCreditNote
	if err := httputil.ApplyPlantScope(db.Model(&RedCreditNote{}), "plant_id", plantIDs).
		Select("id", "invoice_id", "bill_id", "plant_id").
		First(&peekRed, "id = ?", id).Error; err != nil {
		return nil, err
	}
	var peekBill WaterBillQuota
	if err := httputil.ApplyPlantScope(db.Model(&WaterBillQuota{}), "plant_id", plantIDs).
		Select("id", "plant_id", "period_month").
		First(&peekBill, "id = ? AND plant_id = ?", peekRed.BillID, peekRed.PlantID).Error; err != nil {
		return nil, err
	}

	var updated RedCreditNote
	err := db.Transaction(func(tx *gorm.DB) error {
		// 严格统一锁序：TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote
		if err := checkMonthNotClosedLocked(tx, plantIDs, peekBill.PlantID, peekBill.PeriodMonth); err != nil {
			return err
		}

		var bill WaterBillQuota
		if err := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, "id = ? AND plant_id = ?", peekBill.ID, peekBill.PlantID).Error; err != nil {
			return err
		}
		if bill.PlantID != peekBill.PlantID || bill.PeriodMonth != peekBill.PeriodMonth {
			return conflict("水费账单归属或账期已变化，请刷新后重试")
		}
		if bill.Status == BillStatusClosed {
			return invalid("关联水费账单已月结锁定，禁止核准红字冲销")
		}

		var inv WaterInvoice
		if err := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&inv, "id = ? AND plant_id = ?", peekRed.InvoiceID, peekRed.PlantID).Error; err != nil {
			return err
		}

		var red RedCreditNote
		if err := httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&red, "id = ? AND plant_id = ?", peekRed.ID, peekRed.PlantID).Error; err != nil {
			return err
		}

		if red.PlantID != bill.PlantID || inv.PlantID != bill.PlantID || red.InvoiceID != inv.ID || red.BillID != bill.ID || inv.BillID != bill.ID {
			return conflict("红冲单与原发票、账单关联关系不一致")
		}
		if red.Status != RedStatusPending {
			return conflict("红字冲销申请单当前状态不可核准")
		}
		if inv.Status != InvoiceStatusRedPending {
			return conflict("原发票当前非红冲待审状态，无法核准红冲")
		}

		// 三方异人双签：审批人须同时不同于红冲申请人与原发票开票人
		if samePerson(approverID, red.CreatorUserID, approver, red.Creator) {
			return invalid("红冲审批人与红冲申请人不得为同一人员")
		}
		if samePerson(approverID, inv.IssuerUserID, approver, inv.Issuer) {
			return invalid("红冲审批人与原发票开票人不得为同一人员")
		}

		amt := httputil.Round2(red.AmountYuan)
		newInvoiced := httputil.Round2(bill.InvoicedYuan - amt)
		if newInvoiced < -amountEps {
			return conflict("账单已开票金额不足以执行本次红冲回补")
		}
		if newInvoiced < 0 {
			newInvoiced = 0
		}
		newRemaining := httputil.Round2(bill.PaidYuan - newInvoiced)
		if newRemaining > httputil.Round2(bill.PaidYuan) {
			newRemaining = httputil.Round2(bill.PaidYuan)
		}
		newBillStatus := BillStatusOpen
		if newRemaining <= amountEps {
			newRemaining = 0
			newBillStatus = BillStatusFull
		}

		approvedAt := now
		resRed := httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", red.ID, red.PlantID, RedStatusPending).
			Updates(map[string]any{
				"status":           RedStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if resRed.Error != nil {
			return resRed.Error
		}
		if resRed.RowsAffected != 1 {
			return conflict("红字冲销申请单状态已变化，请刷新后重试")
		}

		resInv := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", inv.ID, inv.PlantID, InvoiceStatusRedPending).
			Update("status", InvoiceStatusRedReversed)
		if resInv.Error != nil {
			return resInv.Error
		}
		if resInv.RowsAffected != 1 {
			return conflict("原发票状态已变化，无法完成红字冲销")
		}

		resBill := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", bill.ID, bill.PlantID, BillStatusClosed).
			Updates(map[string]any{
				"invoiced_yuan":  newInvoiced,
				"remaining_yuan": newRemaining,
				"status":         newBillStatus,
			})
		if resBill.Error != nil {
			return resBill.Error
		}
		if resBill.RowsAffected != 1 {
			return conflict("水费账单状态已变化，无法回补可开票额度")
		}

		return httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			First(&updated, red.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectRedNote 异人驳回红字冲销申请，并将原发票恢复为正常有效状态。
func RejectRedNote(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*RedCreditNote, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前驳回操作人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁预读定位 plant_id / bill_id / invoice_id / period_month
	var peekRed RedCreditNote
	if err := httputil.ApplyPlantScope(db.Model(&RedCreditNote{}), "plant_id", plantIDs).
		Select("id", "invoice_id", "bill_id", "plant_id").
		First(&peekRed, "id = ?", id).Error; err != nil {
		return nil, err
	}
	var peekBill WaterBillQuota
	if err := httputil.ApplyPlantScope(db.Model(&WaterBillQuota{}), "plant_id", plantIDs).
		Select("id", "plant_id", "period_month").
		First(&peekBill, "id = ? AND plant_id = ?", peekRed.BillID, peekRed.PlantID).Error; err != nil {
		return nil, err
	}

	var updated RedCreditNote
	err := db.Transaction(func(tx *gorm.DB) error {
		// 严格统一锁序：TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote
		if err := checkMonthNotClosedLocked(tx, plantIDs, peekBill.PlantID, peekBill.PeriodMonth); err != nil {
			return err
		}

		var bill WaterBillQuota
		if err := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bill, "id = ? AND plant_id = ?", peekBill.ID, peekBill.PlantID).Error; err != nil {
			return err
		}
		if bill.PlantID != peekBill.PlantID || bill.PeriodMonth != peekBill.PeriodMonth {
			return conflict("水费账单归属或账期已变化，请刷新后重试")
		}
		if bill.Status == BillStatusClosed {
			return invalid("关联水费账单已月结锁定，禁止驳回红字冲销")
		}

		var inv WaterInvoice
		if err := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&inv, "id = ? AND plant_id = ?", peekRed.InvoiceID, peekRed.PlantID).Error; err != nil {
			return err
		}

		var red RedCreditNote
		if err := httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&red, "id = ? AND plant_id = ?", peekRed.ID, peekRed.PlantID).Error; err != nil {
			return err
		}

		if red.PlantID != bill.PlantID || inv.PlantID != bill.PlantID || red.InvoiceID != inv.ID || red.BillID != bill.ID || inv.BillID != bill.ID {
			return conflict("红冲单与原发票、账单关联关系不一致")
		}
		if red.Status != RedStatusPending {
			return conflict("红字冲销申请单当前状态不可驳回")
		}
		if inv.Status != InvoiceStatusRedPending {
			return conflict("原发票当前非红冲待审状态，无法恢复有效")
		}
		if samePerson(approverID, red.CreatorUserID, approver, red.Creator) {
			return invalid("红冲驳回人与红冲申请人不得为同一人员")
		}

		approvedAt := now
		resRed := httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", red.ID, red.PlantID, RedStatusPending).
			Updates(map[string]any{
				"status":           RedStatusRejected,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if resRed.Error != nil {
			return resRed.Error
		}
		if resRed.RowsAffected != 1 {
			return conflict("红字冲销申请单状态已变化，请刷新后重试")
		}

		resInv := httputil.ApplyPlantScope(tx.Model(&WaterInvoice{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", inv.ID, inv.PlantID, InvoiceStatusRedPending).
			Update("status", InvoiceStatusValid)
		if resInv.Error != nil {
			return resInv.Error
		}
		if resInv.RowsAffected != 1 {
			return conflict("原发票状态已变化，无法恢复正常有效")
		}

		return httputil.ApplyPlantScope(tx.Model(&RedCreditNote{}), "plant_id", plantIDs).
			First(&updated, red.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// GenerateTaxMonthClose 生成或刷新月度税控结账草稿；若草稿已存在，仅刷新聚合指标，严禁覆盖原制单人。
func GenerateTaxMonthClose(db *gorm.DB, plantID uint, periodMonth string, plantIDs []uint, creator string, creatorID uint) (*TaxMonthClose, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 || plantID == 0 || !httputil.ContainsPlant(plantIDs, plantID) {
		return nil, forbidden("无权访问该厂站数据")
	}
	periodMonth = strings.TrimSpace(periodMonth)
	if !validPeriodMonth(periodMonth) {
		return nil, invalid("税控月份格式必须为 YYYY-MM")
	}
	creator = strings.TrimSpace(creator)
	if creatorID == 0 || creator == "" || utf8.RuneCountInString(creator) > 64 {
		return nil, invalid("无法识别当前月结制单人身份或姓名超过64个字符")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var result TaxMonthClose
	err := db.Transaction(func(tx *gorm.DB) error {
		// 严格统一锁序：TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote
		var existing TaxMonthClose
		findErr := httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
			First(&existing).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		if findErr == nil && existing.Status == CloseStatusClosed {
			return invalid("该厂站当月已完成税控结账，禁止修改或刷新草稿")
		}

		_, totalIssued, totalRed, openRedCount, err := lockAndSummarizeMonthTx(tx, plantIDs, plantID, periodMonth)
		if err != nil {
			return err
		}

		if findErr == nil {
			// 已存在草稿仅刷新聚合指标，严禁覆盖 creator / creator_user_id
			res := httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", existing.ID, existing.PlantID, CloseStatusDraft).
				Updates(map[string]any{
					"total_issued_yuan": totalIssued,
					"total_red_yuan":    totalRed,
					"open_red_count":    openRedCount,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("月度税控结账草稿状态已变化，请刷新后重试")
			}
			return httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
				First(&result, existing.ID).Error
		}

		created := TaxMonthClose{
			PlantID:         plantID,
			PeriodMonth:     periodMonth,
			TotalIssuedYuan: totalIssued,
			TotalRedYuan:    totalRed,
			OpenRedCount:    openRedCount,
			Status:          CloseStatusDraft,
			Creator:         creator,
			CreatorUserID:   creatorID,
		}
		if err := tx.Create(&created).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("该厂站当月税控结账单已存在")
			}
			return err
		}
		result = created
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// CloseTaxMonth 异人双签月度税控结账定稿：拦截待审核红冲单，原子置结账单为已结账并锁定当月全部水费账单。
func CloseTaxMonth(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*TaxMonthClose, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前结账审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated TaxMonthClose
	err := db.Transaction(func(tx *gorm.DB) error {
		// 严格统一锁序：TaxMonthClose -> WaterBillQuota -> WaterInvoice -> RedCreditNote
		var cl TaxMonthClose
		if err := httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cl, "id = ?", id).Error; err != nil {
			return err
		}
		if cl.Status != CloseStatusDraft {
			return conflict("月度税控结账单当前状态不可重复结账")
		}
		if samePerson(approverID, cl.CreatorUserID, approver, cl.Creator) {
			return invalid("税控结账审批人与月结制单人不得为同一人员")
		}

		bills, totalIssued, totalRed, openRedCount, err := lockAndSummarizeMonthTx(tx, plantIDs, cl.PlantID, cl.PeriodMonth)
		if err != nil {
			return err
		}
		if openRedCount > 0 {
			return invalid("该厂站当月仍存在待审核红字冲销单，禁止执行月度税控结账")
		}

		closedAt := now
		resClose := httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", cl.ID, cl.PlantID, CloseStatusDraft).
			Updates(map[string]any{
				"total_issued_yuan": totalIssued,
				"total_red_yuan":    totalRed,
				"open_red_count":    int64(0),
				"status":            CloseStatusClosed,
				"approver":          approver,
				"approver_user_id":  approverID,
				"closed_at":         closedAt,
			})
		if resClose.Error != nil {
			return resClose.Error
		}
		if resClose.RowsAffected != 1 {
			return conflict("月度税控结账单状态已变化，请刷新后重试")
		}

		var unlockedCnt int64
		for _, b := range bills {
			if b.Status != BillStatusClosed {
				unlockedCnt++
			}
		}
		if unlockedCnt > 0 {
			resBills := httputil.ApplyPlantScope(tx.Model(&WaterBillQuota{}), "plant_id", plantIDs).
				Where("plant_id = ? AND period_month = ? AND status <> ?", cl.PlantID, cl.PeriodMonth, BillStatusClosed).
				Update("status", BillStatusClosed)
			if resBills.Error != nil {
				return resBills.Error
			}
			if resBills.RowsAffected != unlockedCnt {
				return conflict("当月水费账单状态发生并发变化，税控结账已回滚")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&TaxMonthClose{}), "plant_id", plantIDs).
			First(&updated, cl.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
