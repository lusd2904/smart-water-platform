package indsewage

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ruleError string

func (e ruleError) Error() string { return string(e) }
func invalid(s string) error      { return ruleError(s) }

var gate sync.Mutex

func finite(x float64) bool    { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func positive(x float64) bool  { return finite(x) && x > 0 }
func Round2(x float64) float64 { return math.Round(x*100) / 100 }
func EnsureSchema(db *gorm.DB) error {
	return db.AutoMigrate(&IndEnterprise{}, &DischargeMonitor{}, &SurchargeBill{}, &ValveControlOrder{})
}

func CreateEnterprise(db *gorm.DB, r *IndEnterprise) error {
	gate.Lock()
	defer gate.Unlock()
	if r.PlantID == 0 || strings.TrimSpace(r.EntCode) == "" || strings.TrimSpace(r.EntName) == "" || !positive(r.CodLimit) || !positive(r.Nh3nLimit) || !positive(r.TpLimit) {
		return invalid("企业信息或污染物限值无效")
	}
	r.ID = 0
	r.Status = "正常纳管"
	return db.Create(r).Error
}
func CreateMonitor(db *gorm.DB, r *DischargeMonitor) error {
	gate.Lock()
	defer gate.Unlock()
	if r.PlantID == 0 || r.EnterpriseID == 0 || !finite(r.CodVal) || r.CodVal < 0 || !finite(r.Nh3nVal) || r.Nh3nVal < 0 || !finite(r.TpVal) || r.TpVal < 0 || !finite(r.FlowM3) || r.FlowM3 < 0 {
		return invalid("监测值或流量无效")
	}
	now := time.Now()
	if r.SampledAt == nil || r.SampledAt.IsZero() {
		r.SampledAt = &now
	} else if r.SampledAt.After(now.Add(time.Minute)) {
		return invalid("采样时间不得晚于当前时间")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var ent IndEnterprise
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", r.EnterpriseID, r.PlantID).First(&ent).Error; e != nil {
			return invalid("企业不存在或厂站不匹配")
		}
		r.ID = 0
		r.ExceedRatio = Round2(math.Max(r.CodVal/ent.CodLimit, math.Max(r.Nh3nVal/ent.Nh3nLimit, r.TpVal/ent.TpLimit)))
		r.SurchargeYuan = 0
		r.RedLineTriggered = false
		r.Passed = r.ExceedRatio <= 1
		if r.ExceedRatio > 1 {
			r.SurchargeYuan = Round2(r.ExceedRatio * r.FlowM3 * 2.5)
			if r.ExceedRatio > 2 {
				r.RedLineTriggered = true
			}
		}
		if e := tx.Create(r).Error; e != nil {
			return e
		}
		if r.ExceedRatio > 1 {
			if e := tx.Create(&SurchargeBill{PlantID: r.PlantID, EnterpriseID: r.EnterpriseID, MonitorID: r.ID, BillNo: fmt.Sprintf("ISB-%d-%d", r.ID, time.Now().UnixNano()), AmountYuan: r.SurchargeYuan, Calculator: r.Analyst, CalculatorUserID: r.AnalystUserID, Status: "待核销"}).Error; e != nil {
				return e
			}
			status := "限排预警"
			if r.RedLineTriggered {
				status = "关阀停纳"
			}
			res := tx.Model(&IndEnterprise{}).Where("id = ? AND plant_id = ?", ent.ID, r.PlantID).Update("status", status)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("企业状态已变化")
			}
			if r.RedLineTriggered {
				if e := tx.Create(&ValveControlOrder{PlantID: r.PlantID, EnterpriseID: r.EnterpriseID, OrderNo: fmt.Sprintf("ISO-%d-%d", r.ID, time.Now().UnixNano()), ActionType: "关阀令", Reason: fmt.Sprintf("监测超红线 %.2f 倍", r.ExceedRatio), Proposer: "系统自动", Status: "已执行", ExecutedAt: r.SampledAt}).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func SettleBill(db *gorm.DB, id, actorID uint, actorName string) error {
	gate.Lock()
	defer gate.Unlock()
	actorName = strings.TrimSpace(actorName)
	return db.Transaction(func(tx *gorm.DB) error {
		var b SurchargeBill
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, id).Error; e != nil {
			return e
		}
		if actorID == 0 || b.CalculatorUserID == 0 || actorID == b.CalculatorUserID || strings.EqualFold(actorName, strings.TrimSpace(b.Calculator)) {
			return invalid("核销人与核算人必须为不同用户")
		}
		now := time.Now()
		res := tx.Model(&SurchargeBill{}).Where("id = ? AND status = ?", id, "待核销").Updates(map[string]any{"settler": actorName, "settler_user_id": actorID, "status": "已核销", "settled_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("加价单已核销或状态已变化")
		}
		return nil
	})
}
func ProposeReopen(db *gorm.DB, r *ValveControlOrder, actorID uint, actorName string) error {
	gate.Lock()
	defer gate.Unlock()
	if r.PlantID == 0 || r.EnterpriseID == 0 || actorID == 0 || strings.TrimSpace(actorName) == "" {
		return invalid("复排申请信息无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var ent IndEnterprise
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", r.EnterpriseID, r.PlantID).First(&ent).Error; e != nil {
			return invalid("企业不存在或厂站不匹配")
		}
		r.ID = 0
		r.ActionType = "复排令"
		r.Status = "待审批"
		r.Proposer = actorName
		r.ProposerUserID = actorID
		r.Approver = ""
		r.ApproverUserID = 0
		r.ExecutedAt = nil
		return tx.Create(r).Error
	})
}
func ApproveReopen(db *gorm.DB, id, actorID uint, actorName string) error {
	gate.Lock()
	defer gate.Unlock()
	actorName = strings.TrimSpace(actorName)
	return db.Transaction(func(tx *gorm.DB) error {
		var o ValveControlOrder
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&o, id).Error; e != nil {
			return e
		}
		if o.ActionType != "复排令" || o.Status != "待审批" {
			return invalid("仅待审批复排令可审批")
		}
		var ent IndEnterprise
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", o.EnterpriseID, o.PlantID).First(&ent).Error; e != nil {
			return e
		}
		var pending int64
		if e := tx.Model(&SurchargeBill{}).Where("enterprise_id = ? AND plant_id = ? AND status = ?", o.EnterpriseID, o.PlantID, "待核销").Count(&pending).Error; e != nil {
			return e
		}
		if pending > 0 {
			return invalid("仍有待核销加价单，不能复排")
		}
		var last DischargeMonitor
		if e := tx.Where("enterprise_id = ? AND plant_id = ? AND exceed_ratio > 1", o.EnterpriseID, o.PlantID).Order("sampled_at DESC, id DESC").First(&last).Error; e != nil {
			return invalid("没有超标监测记录")
		}
		var pass DischargeMonitor
		if e := tx.Where("enterprise_id = ? AND plant_id = ? AND passed = ? AND sampled_at > ? AND id > ?", o.EnterpriseID, o.PlantID, true, last.SampledAt, last.ID).Order("sampled_at DESC, id DESC").First(&pass).Error; e != nil {
			return invalid("须有超标后的合格复测记录")
		}
		if actorID == 0 || o.ProposerUserID == 0 || actorID == o.ProposerUserID || pass.AnalystUserID == 0 || actorID == pass.AnalystUserID || strings.EqualFold(actorName, strings.TrimSpace(o.Proposer)) || strings.EqualFold(actorName, strings.TrimSpace(pass.Analyst)) {
			return invalid("审批人须与申请人及复测分析人不同")
		}
		now := time.Now()
		res := tx.Model(&ValveControlOrder{}).Where("id = ? AND action_type = ? AND status = ?", id, "复排令", "待审批").Updates(map[string]any{"approver": actorName, "approver_user_id": actorID, "status": "已执行", "executed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("复排令状态已变化")
		}
		er := tx.Model(&IndEnterprise{}).Where("id = ? AND plant_id = ?", ent.ID, o.PlantID).Update("status", "正常纳管")
		if er.Error != nil {
			return er.Error
		}
		if er.RowsAffected != 1 {
			return invalid("企业状态已变化")
		}
		return nil
	})
}
