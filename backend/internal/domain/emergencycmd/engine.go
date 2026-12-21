package emergencycmd

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var stockMu sync.Mutex

func samePerson(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
func validLevel(s string) bool { return s == "IV" || s == "III" || s == "II" || s == "I" }
func commandGate(level, reporter, commander string) error {
	if (level == "I" || level == "II") && (strings.TrimSpace(commander) == "" || samePerson(reporter, commander)) {
		return invalid("Ⅱ级及以上事件必须填写与报告人不同的总指挥")
	}
	if !validLevel(level) {
		return invalid("响应等级仅支持IV、III、II、I级")
	}
	return nil
}

func CreateTransfer(db *gorm.DB, row *TransferOrder) error {
	if row.Qty <= 0 || row.PlantID == 0 || row.ToPlantID == 0 || row.PlantID == row.ToPlantID {
		return invalid("请填写有效的调出厂站、调入厂站和调拨数量")
	}
	if strings.TrimSpace(row.TransferNo) == "" || strings.TrimSpace(row.Dispatcher) == "" || strings.TrimSpace(row.Receiver) == "" {
		return invalid("请填写调拨单号、调度人和接收人")
	}
	stockMu.Lock()
	defer stockMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var item WarehouseItem
		if err := tx.Clauses(clauseLock()).First(&item, row.ItemID).Error; err != nil {
			return err
		}
		if item.PlantID != row.PlantID {
			return invalid("物资不属于所选调出厂站")
		}
		res := tx.Model(&WarehouseItem{}).Where("id = ? AND available_qty >= ?", row.ItemID, row.Qty).UpdateColumn("available_qty", gorm.Expr("available_qty - ?", row.Qty))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("可用库存不足，禁止超量调拨")
		}
		row.Status, row.DispatchedAt = "调拨中", time.Now()
		return tx.Create(row).Error
	})
}

func clauseLock() clause.Locking { return clause.Locking{Strength: "UPDATE"} }

func ReturnTransfer(db *gorm.DB, id uint, plantIDs []uint) error {
	stockMu.Lock()
	defer stockMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row TransferOrder
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if !contains(plantIDs, row.PlantID) || !contains(plantIDs, row.ToPlantID) {
			return requestError{403, "无权访问调拨涉及的厂站"}
		}
		res := tx.Model(&TransferOrder{}).Where("id = ? AND status = ?", id, "调拨中").Updates(map[string]any{"status": "已归还", "returned_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("该调拨单已归还或状态已变化，不能重复归还")
		}
		if err := tx.Model(&WarehouseItem{}).Where("id = ?", row.ItemID).UpdateColumn("available_qty", gorm.Expr("available_qty + ?", row.Qty)).Error; err != nil {
			return err
		}
		return nil
	})
}
func contains(ids []uint, id uint) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func archiveAfterAction(db *gorm.DB, row *AfterAction) error {
	row.Author, row.Reviewer = strings.TrimSpace(row.Author), strings.TrimSpace(row.Reviewer)
	if row.Reviewer == "" || row.Author == "" || samePerson(row.Author, row.Reviewer) {
		return invalid("复盘归档必须填写与作者不同的复核人")
	}
	if strings.TrimSpace(row.RootCause) == "" || strings.TrimSpace(row.Measures) == "" {
		return invalid("请填写根因分析和改进措施")
	}
	now := time.Now()
	row.Archived, row.ArchivedAt = true, &now
	return db.Save(row).Error
}

func closeIncident(db *gorm.DB, row *Incident) error {
	if row.Level == "I" || row.Level == "II" {
		var n int64
		if err := db.Model(&AfterAction{}).Where("incident_id = ? AND archived = ? AND reviewer <> author AND reviewer <> ''", row.ID, true).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return invalid("I级或II级事件结案前，必须完成至少一条复核人不同于作者的复盘归档")
		}
	}
	now := time.Now()
	row.Status, row.ClosedAt = "已结案", &now
	return db.Save(row).Error
}
func appendUpgradeTrail(summary, from, to string) string {
	return strings.TrimSpace(summary) + fmt.Sprintf("\n响应等级调整：%s→%s，时间：%s", from, to, time.Now().Format(time.RFC3339))
}
