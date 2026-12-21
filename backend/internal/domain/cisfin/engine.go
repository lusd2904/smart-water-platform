package cisfin

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/httputil"
)

var (
	ErrInvalid  = errors.New("参数不完整或数值无效")
	ErrNotFound = errors.New("记录不存在或无权访问")
)

type Engine struct{ DB *gorm.DB }

var redInvoiceMu sync.Mutex
var reconcileMu sync.Mutex

func NewEngine(db *gorm.DB) *Engine { return &Engine{DB: db} }
func EnsureSchema(db *gorm.DB) error {
	return db.AutoMigrate(&EInvoice{}, &CollectionBatch{}, &CollectionDetail{}, &ClearingRule{}, &TariffHearing{}, &KeyUser{}, &AuditSignal{})
}

func (e *Engine) ApplyInvoice(v EInvoice) (EInvoice, error) {
	if v.PlantID == 0 || v.BillNo == "" || v.AccountNo == "" || v.IdempotencyKey == "" || v.Amount <= 0 || v.TaxAmount < 0 {
		return v, ErrInvalid
	}
	var old EInvoice
	if e.DB.Where("plant_id = ? AND idempotency_key = ?", v.PlantID, v.IdempotencyKey).First(&old).Error == nil {
		return old, nil
	}
	v.Amount, v.TaxAmount, v.Status = httputil.Round2(v.Amount), httputil.Round2(v.TaxAmount), "applied"
	if err := e.DB.Create(&v).Error; err != nil {
		if e.DB.Where("plant_id = ? AND idempotency_key = ?", v.PlantID, v.IdempotencyKey).First(&old).Error == nil {
			return old, nil
		}
		return v, err
	}
	return v, nil
}
func (e *Engine) IssueInvoice(id uint) (EInvoice, error) {
	var v EInvoice
	if e.DB.First(&v, id).Error != nil {
		return v, ErrNotFound
	}
	if v.Status == "issued" {
		return v, nil
	}
	if v.Status != "applied" {
		return v, errors.New("当前状态不可签发")
	}
	v.InvoiceNo = fmt.Sprintf("SW%s%08d", time.Now().Format("20060102"), v.ID)
	v.Status = "issued"
	return v, e.DB.Model(&v).Updates(map[string]any{"invoice_no": v.InvoiceNo, "status": v.Status}).Error
}
func (e *Engine) RedInvoice(id uint, amount, tax float64, reason string) (EInvoice, error) {
	redInvoiceMu.Lock()
	defer redInvoiceMu.Unlock()
	var origin EInvoice
	var red EInvoice
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&origin, id).Error; err != nil {
			return ErrNotFound
		}
		if origin.Status != "issued" {
			return errors.New("仅已签发发票可红冲")
		}
		if httputil.Round2(amount) != origin.Amount || httputil.Round2(tax) != origin.TaxAmount {
			return errors.New("红冲金额与原蓝字票金额及税额不一致")
		}
		var count int64
		if err := tx.Model(&EInvoice{}).Where("plant_id = ? AND original_id = ?", origin.PlantID, origin.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("原发票已红冲，禁止重复操作")
		}
		updated := tx.Model(&EInvoice{}).Where("id = ? AND plant_id = ? AND status = ?", origin.ID, origin.PlantID, "issued").Update("status", "voided")
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errors.New("原发票状态已变化，红冲失败")
		}
		red = EInvoice{PlantID: origin.PlantID, AccountNo: origin.AccountNo, BillNo: origin.BillNo, IdempotencyKey: fmt.Sprintf("RED-%d", origin.ID), Amount: origin.Amount, TaxAmount: origin.TaxAmount, Status: "red", OriginalID: origin.ID, Reason: reason}
		return tx.Create(&red).Error
	})
	return red, err
}

type BankLine struct {
	ChannelTxnNo string  `json:"channelTxnNo"`
	BillNo       string  `json:"billNo"`
	AccountNo    string  `json:"accountNo"`
	Amount       float64 `json:"amount"`
}

func (e *Engine) Reconcile(plantID uint, batchNo, bank string, lines []BankLine) (CollectionBatch, []CollectionDetail, error) {
	reconcileMu.Lock()
	defer reconcileMu.Unlock()
	if plantID == 0 || batchNo == "" {
		return CollectionBatch{}, nil, ErrInvalid
	}
	batch := CollectionBatch{PlantID: plantID, BatchNo: batchNo, BankName: bank, Status: "reconciled"}
	batch.TotalAmount = 0
	details := make([]CollectionDetail, 0, len(lines))
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("plant_id = ? AND batch_no = ?", plantID, batchNo).First(&batch).Error; err != nil {
			if err := tx.Create(&batch).Error; err != nil {
				return err
			}
		}
		for _, line := range lines {
			var d CollectionDetail
			err := tx.Where("plant_id = ? AND (batch_id = ? OR batch_id = 0 OR amount > 0) AND channel_txn_no = ? AND bill_no = ?", plantID, batch.ID, line.ChannelTxnNo, line.BillNo).First(&d).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				d = CollectionDetail{PlantID: plantID, BatchID: batch.ID, ChannelTxnNo: line.ChannelTxnNo, BillNo: line.BillNo, AccountNo: line.AccountNo, BankAmount: httputil.Round2(line.Amount), Status: "exception", Exception: "渠道交易号或账单号未匹配"}
				if err := tx.Create(&d).Error; err != nil {
					return err
				}
			} else {
				d.BankAmount = httputil.Round2(line.Amount)
				if d.AccountNo != line.AccountNo {
					d.Status, d.Exception = "exception", "户号不符"
				} else if httputil.Round2(d.Amount) != d.BankAmount {
					d.Status, d.Exception = "exception", "金额长短款差错"
				} else {
					d.Status, d.Exception = "matched", ""
				}
				d.BatchID = batch.ID
				if err := tx.Save(&d).Error; err != nil {
					return err
				}
			}
			details = append(details, d)
		}
		if err := tx.Model(&CollectionDetail{}).Where("plant_id = ? AND batch_id = ?", plantID, batch.ID).Select("COALESCE(SUM(bank_amount), 0)").Scan(&batch.TotalAmount).Error; err != nil {
			return err
		}
		batch.TotalAmount = httputil.Round2(batch.TotalAmount)
		return tx.Model(&batch).Updates(map[string]any{"total_amount": batch.TotalAmount, "status": batch.Status}).Error
	})
	return batch, details, err
}
func (e *Engine) SaveRule(v ClearingRule) error {
	if v.PlantID == 0 || v.Version == "" || v.Channel == "" || v.FeeRate < 0 {
		return ErrInvalid
	}
	if v.ID > 0 {
		var existing ClearingRule
		if e.DB.First(&existing, v.ID).Error == nil && existing.Locked {
			return errors.New("已锁定清分规则版本不可修改")
		}
	}
	var old ClearingRule
	if e.DB.Where("plant_id = ? AND version = ? AND channel = ?", v.PlantID, v.Version, v.Channel).First(&old).Error == nil && old.Locked {
		return errors.New("已锁定清分规则版本不可修改")
	}
	v.FeeRate = httputil.Round4(v.FeeRate)
	return e.DB.Save(&v).Error
}
func (e *Engine) Refund(id uint, applicant, reviewer string) error {
	if applicant == "" || reviewer == "" || applicant == reviewer {
		return errors.New("退款申请人与复核人必须为不同人员")
	}
	var d CollectionDetail
	if e.DB.First(&d, id).Error != nil {
		return ErrNotFound
	}
	if d.RefundStatus == "approved" {
		return errors.New("退款已复核")
	}
	return e.DB.Model(&d).Updates(map[string]any{"applicant": applicant, "reviewer": reviewer, "refund_status": "approved"}).Error
}

func (e *Engine) AdvanceHearing(id uint, action, record, approver string, days int) (TariffHearing, error) {
	var h TariffHearing
	if e.DB.First(&h, id).Error != nil {
		return h, ErrNotFound
	}
	switch action {
	case "hearing":
		if h.Status != "draft" || record == "" {
			return h, errors.New("草案需先登记听证记录")
		}
		h.HearingRecord, h.Status = record, "hearing"
	case "public":
		if h.Status != "hearing" || days < 7 {
			return h, errors.New("听证后公示天数不得少于7天")
		}
		h.PublicDays, h.Status = days, "public"
	case "approve":
		if h.Status != "public" || approver == "" {
			return h, errors.New("完成听证及公示后方可审批")
		}
		h.ApprovedBy, h.Status = approver, "approved"
	case "activate":
		if h.Status != "approved" {
			return h, errors.New("未经听证、公示、审批禁止启用")
		}
		h.Status = "active"
	default:
		return h, ErrInvalid
	}
	err := e.DB.Save(&h).Error
	return h, err
}
func PreviewImpact(oldRate, newRate, usage float64) (map[string]float64, error) {
	if oldRate < 0 || newRate < 0 || usage < 0 {
		return nil, ErrInvalid
	}
	oldAmount, newAmount := httputil.Round2(oldRate*usage), httputil.Round2(newRate*usage)
	return map[string]float64{"oldAmount": oldAmount, "newAmount": newAmount, "delta": httputil.Round2(newAmount - oldAmount)}, nil
}
func (e *Engine) CreateSignal(v *AuditSignal) error {
	if v == nil || v.PlantID == 0 || v.KeyUserID == 0 {
		return ErrInvalid
	}
	v.Status = "ai_review"
	v.RecoveryAmount = 0
	return e.DB.Create(&v).Error
}
func (e *Engine) VerifySignal(id uint, fieldChecked bool, reviewer string, amount float64) error {
	if !fieldChecked || reviewer == "" {
		return errors.New("必须完成现场核查并由人工复核")
	}
	var s AuditSignal
	if e.DB.First(&s, id).Error != nil {
		return ErrNotFound
	}
	s.FieldChecked, s.Reviewer, s.RecoveryAmount, s.Status = true, reviewer, httputil.Round2(amount), "recovery_confirmed"
	return e.DB.Save(&s).Error
}

func ScoreUser(u KeyUser) AuditSignal {
	delta := 0.0
	if u.SeasonalBaseline > 0 {
		delta = math.Abs(u.RecentUsage-u.SeasonalBaseline) / u.SeasonalBaseline
	}
	score := 0.0
	evidence := "季节基线偏差较低"
	if delta >= .35 {
		score += 50
		evidence = fmt.Sprintf("用水量较季节基线突变 %.1f%%", delta*100)
	}
	if u.NightMinFlow > 0 {
		score += math.Min(30, u.NightMinFlow*10)
		evidence += fmt.Sprintf("；夜间最小流量 %.2f", u.NightMinFlow)
	}
	if delta >= .6 {
		score += 20
	}
	return AuditSignal{PlantID: u.PlantID, KeyUserID: u.ID, Score: httputil.Round2(math.Min(score, 100)), Evidence: evidence, Status: "ai_review"}
}

var _ = fmt.Sprintf
