package scadactrl

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"sync"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var executeMu sync.Mutex

func execute(db *gorm.DB, id uint, issuedBy string, now time.Time) (CommandReceipt, error) {
	executeMu.Lock()
	defer executeMu.Unlock()
	var receipt CommandReceipt
	err := db.Transaction(func(tx *gorm.DB) error {
		var t ControlTicket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, id).Error; err != nil {
			return err
		}
		if t.Status != "已复核" {
			return invalid("操作票状态不是已复核，无法执行")
		}
		var rule InterlockRule
		err := tx.Where("plant_id = ? AND enabled = ? AND (id = ? OR device_tag = ?)", t.PlantID, true, t.InterlockRuleID, t.DeviceTag).Order("id DESC").First(&rule).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("该厂站设备未配置启用的防误联锁规则，禁止执行")
		}
		if err != nil {
			return err
		}
		overrideID := uint(0)
		blocked := t.TargetValue < rule.MinLimit || t.TargetValue > rule.MaxLimit
		if blocked {
			var a OverrideAudit
			q := tx.Where("plant_id = ? AND status = ? AND expires_at > ?", t.PlantID, "已批准", now).Where("interlock_rule_id = ? OR device_tag = ?", t.InterlockRuleID, t.DeviceTag).Order("id DESC")
			if e := q.First(&a).Error; e != nil {
				return invalid("目标设定值超出启用联锁范围，且不存在同厂站有效的已批准强解审批单")
			}
			overrideID = a.ID
		}
		updated := tx.Model(&ControlTicket{}).Where("id = ? AND status = ?", id, "已复核").Updates(map[string]any{"status": "已执行", "executed_at": now})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return invalid("操作票已被其他人员执行或状态已变化")
		}
		receipt = CommandReceipt{PlantID: t.PlantID, TicketID: t.ID, CommandNo: fmt.Sprintf("指令-%d-%d", t.ID, now.UnixNano()), DeviceTag: t.DeviceTag, TargetValue: t.TargetValue, OverrideAuditID: overrideID, IssuedBy: issuedBy, ResultStatus: "执行成功", ReceiptMsg: "指令已下发并完成回执登记", IssuedAt: now}
		return tx.Create(&receipt).Error
	})
	return receipt, err
}

func review(db *gorm.DB, id uint, guardian string, now time.Time) error {
	guardian = strings.TrimSpace(guardian)
	if guardian == "" {
		return invalid("监护人不能为空")
	}
	var t ControlTicket
	if err := db.First(&t, id).Error; err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(t.Operator), guardian) {
		return invalid("监护人与操作人必须为不同人员")
	}
	r := db.Model(&ControlTicket{}).Where("id = ? AND status = ?", id, "待复核").Updates(map[string]any{"guardian": guardian, "status": "已复核", "reviewed_at": now})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return invalid("操作票已复核或状态已变化")
	}
	return nil
}
