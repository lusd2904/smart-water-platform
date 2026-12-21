package chemstock

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"sync"
	"time"
)

type ruleError string

func (e ruleError) Error() string { return string(e) }
func bad(s string) error          { return ruleError(s) }

var gate sync.Mutex
var classes = map[string]bool{"强酸": true, "强碱": true, "强氧化剂": true, "还原有机物": true, "一般药剂": true}

func finitePositive(x float64) bool { return x > 0 && !math.IsNaN(x) && !math.IsInf(x, 0) }
func incompatible(a, b string) bool {
	return (a == "强酸" && (b == "强碱" || b == "强氧化剂")) || (b == "强酸" && (a == "强碱" || a == "强氧化剂")) || (a == "强氧化剂" && b == "还原有机物") || (b == "强氧化剂" && a == "还原有机物")
}
func Round2(v float64) float64 { return math.Round(v*100) / 100 }
func EnsureSchema(db *gorm.DB) error {
	return db.AutoMigrate(&StorageBay{}, &ChemLot{}, &ChemTxn{}, &StocktakeAudit{})
}
func isExpired(l ChemLot, now time.Time) bool {
	return l.ExpiryDate != nil && !l.ExpiryDate.IsZero() && l.ExpiryDate.Before(now)
}
func lotStatus(l ChemLot, qty float64, now time.Time) string {
	if qty <= 0 {
		return "耗尽"
	}
	if l.Status == "过期冻结" || isExpired(l, now) {
		return "过期冻结"
	}
	return "在库"
}
func CreateLot(db *gorm.DB, r *ChemLot) error {
	gate.Lock()
	defer gate.Unlock()
	if r.PlantID == 0 || r.BayID == 0 || strings.TrimSpace(r.LotNo) == "" || strings.TrimSpace(r.ChemName) == "" || !finitePositive(r.QtyTon) || !classes[r.HazardClass] {
		return bad("批次信息或数量无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var b StorageBay
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", r.BayID, r.PlantID).First(&b).Error; e != nil {
			return bad("库位不存在或厂站不匹配")
		}
		if b.Status != "正常" {
			return bad("库位已停用")
		}
		var lots []ChemLot
		if e := tx.Where("bay_id=? AND plant_id=? AND qty_ton > 0", b.ID, r.PlantID).Find(&lots).Error; e != nil {
			return e
		}
		if incompatible(b.HazardClass, r.HazardClass) {
			return bad("药剂与库位危险类别禁配")
		}
		for _, l := range lots {
			if incompatible(l.HazardClass, r.HazardClass) {
				return bad("MSDS 禁配药剂禁止混存")
			}
		}
		r.ID = 0
		r.Status = ""
		r.Status = lotStatus(*r, r.QtyTon, time.Now())
		return tx.Create(r).Error
	})
}
func CreateTxn(db *gorm.DB, r *ChemTxn) error {
	if r.PlantID == 0 || r.BayID == 0 || r.LotID == 0 || !finitePositive(r.QtyTon) || strings.TrimSpace(r.Handler) == "" || (r.TxnType != "入库" && r.TxnType != "出库") {
		return bad("流水信息或数量无效")
	}
	var l ChemLot
	if e := db.Where("id=? AND plant_id=? AND bay_id=?", r.LotID, r.PlantID, r.BayID).First(&l).Error; e != nil {
		return bad("批次与厂站库位不匹配")
	}
	r.ID = 0
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.Status = "待复核"
	r.ConfirmedAt = nil
	return db.Create(r).Error
}
func ConfirmTxn(db *gorm.DB, id uint, reviewer string) error {
	return ConfirmTxnByActor(db, id, reviewer, 0)
}
func ConfirmTxnByActor(db *gorm.DB, id uint, reviewer string, actorUserID uint) error {
	gate.Lock()
	defer gate.Unlock()
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return bad("请填写复核人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var t ChemTxn
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, id).Error; e != nil {
			return e
		}
		if t.Status != "待复核" {
			return bad("流水已处理")
		}
		if (actorUserID > 0 && t.HandlerUserID > 0 && actorUserID == t.HandlerUserID) || strings.EqualFold(reviewer, strings.TrimSpace(t.Handler)) {
			return bad("经办人与复核人必须不同")
		}
		var l ChemLot
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=? AND bay_id=?", t.LotID, t.PlantID, t.BayID).First(&l).Error; e != nil {
			return bad("批次不存在")
		}
		now := time.Now()
		if t.TxnType == "出库" {
			if l.Status == "过期冻结" || isExpired(l, now) || l.QtyTon < t.QtyTon {
				return bad("批次冻结或库存不足")
			}
			res := tx.Model(&ChemLot{}).Where("id=? AND qty_ton >= ?", l.ID, t.QtyTon).Update("qty_ton", gorm.Expr("qty_ton - ?", t.QtyTon))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return bad("库存不足")
			}
			if l.QtyTon == t.QtyTon {
				if e := tx.Model(&ChemLot{}).Where("id=?", l.ID).Update("status", "耗尽").Error; e != nil {
					return e
				}
			}
		} else {
			newQty := l.QtyTon + t.QtyTon
			if e := tx.Model(&ChemLot{}).Where("id=?", l.ID).Updates(map[string]any{"qty_ton": gorm.Expr("qty_ton + ?", t.QtyTon), "status": lotStatus(l, newQty, now)}).Error; e != nil {
				return e
			}
		}
		res := tx.Model(&ChemTxn{}).Where("id=? AND status=?", id, "待复核").Updates(map[string]any{"reviewer": reviewer, "reviewer_user_id": actorUserID, "status": "已完成", "confirmed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("流水已处理")
		}
		return nil
	})
}
func CreateStocktake(db *gorm.DB, r *StocktakeAudit) error {
	if r.PlantID == 0 || r.LotID == 0 || !finitePositive(r.CountedQtyTon) && r.CountedQtyTon != 0 || strings.TrimSpace(r.Counter) == "" {
		return bad("盘点信息无效")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var l ChemLot
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", r.LotID, r.PlantID).First(&l).Error; e != nil {
			return bad("批次不存在或厂站不匹配")
		}
		r.ID = 0
		r.BookQtyTon = l.QtyTon
		r.DiffTon = Round2(r.CountedQtyTon - r.BookQtyTon)
		r.Approver = ""
		r.ApproverUserID = 0
		r.Status = "待审核"
		r.ApprovedAt = nil
		return tx.Create(r).Error
	})
}
func ApproveStocktake(db *gorm.DB, id uint, approver string) error {
	return ApproveStocktakeByActor(db, id, approver, 0)
}
func ApproveStocktakeByActor(db *gorm.DB, id uint, approver string, actorUserID uint) error {
	gate.Lock()
	defer gate.Unlock()
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return bad("请填写审核人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var a StocktakeAudit
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, id).Error; e != nil {
			return e
		}
		if a.Status != "待审核" {
			return bad("盘点已核销")
		}
		if (actorUserID > 0 && a.CounterUserID > 0 && actorUserID == a.CounterUserID) || strings.EqualFold(approver, strings.TrimSpace(a.Counter)) {
			return bad("盘点人与审核人必须不同")
		}
		var l ChemLot
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND plant_id=?", a.LotID, a.PlantID).First(&l).Error; e != nil {
			return bad("批次不存在")
		}
		now := time.Now()
		st := lotStatus(l, a.CountedQtyTon, now)
		if e := tx.Model(&ChemLot{}).Where("id=?", l.ID).Updates(map[string]any{"qty_ton": a.CountedQtyTon, "status": st}).Error; e != nil {
			return e
		}
		res := tx.Model(&StocktakeAudit{}).Where("id=? AND status=?", id, "待审核").Updates(map[string]any{"approver": approver, "approver_user_id": actorUserID, "status": "已核销", "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return bad("盘点已核销")
		}
		return nil
	})
}
func IsRuleError(e error) bool { var r ruleError; return errors.As(e, &r) }
