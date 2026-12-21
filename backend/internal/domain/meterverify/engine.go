package meterverify

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

var ErrDenied = errors.New("业务门禁未通过")
var opMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&TradeMeter{}, &VerifyOrder{}, &VerifyCert{}, &FeeAdjustBill{})
}
func Round2(v float64) float64 { return math.Round(v*100) / 100 }
func validNum(v float64) bool  { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func dueFrom(now time.Time, dn int) time.Time {
	if dn >= 50 {
		return now.AddDate(2, 0, 0)
	}
	return now.AddDate(6, 0, 0)
}
func actorName(a httputil.Actor) string {
	if n := strings.TrimSpace(a.Name); n != "" {
		return n
	}
	return strings.TrimSpace(a.Username)
}
func sameActor(uid, other uint, name, otherName string) bool {
	return (uid > 0 && other > 0 && uid == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}

func CreateOrder(db *gorm.DB, row *VerifyOrder, ids []uint) error {
	opMu.Lock()
	defer opMu.Unlock()
	if row == nil || row.PlantID == 0 || row.MeterID == 0 || strings.TrimSpace(row.OrderNo) == "" || !validNum(row.OldReadingM3) || row.OldReadingM3 < 0 {
		return ErrDenied
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var m TradeMeter
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND plant_id = ? AND status IN ?", row.MeterID, row.PlantID, []string{"正常计费", "超期预警"}).First(&m).Error; e != nil {
			return e
		}
		res := httputil.ApplyPlantScope(tx.Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND status IN ?", m.ID, []string{"正常计费", "超期预警"}).Update("status", "拆检中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDenied
		}
		row.ID = 0
		row.Status = "待送检"
		row.ClosedAt = nil
		return tx.Create(row).Error
	})
}
func CreateCert(db *gorm.DB, row *VerifyCert, ids []uint) error {
	opMu.Lock()
	defer opMu.Unlock()
	if row == nil || row.PlantID == 0 || row.OrderID == 0 || strings.TrimSpace(row.CertNo) == "" || !validNum(row.ErrorPct) {
		return ErrDenied
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var o VerifyOrder
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&VerifyOrder{}), "plant_id", ids).Where("id = ? AND plant_id = ?", row.OrderID, row.PlantID).First(&o).Error; e != nil {
			return e
		}
		if o.Status != "待送检" && o.Status != "待核定" {
			return ErrDenied
		}
		var m TradeMeter
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND plant_id = ? AND status = ?", o.MeterID, o.PlantID, "拆检中").First(&m).Error; e != nil {
			return e
		}
		row.ID = 0
		row.MeterID = m.ID
		row.Passed = math.Abs(row.ErrorPct) <= 2.0
		now := time.Now()
		if row.VerifiedAt == nil || row.VerifiedAt.IsZero() {
			row.VerifiedAt = &now
		} else if row.VerifiedAt.After(now.Add(time.Minute)) {
			return ErrDenied
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if row.Passed {
			now := time.Now()
			res := httputil.ApplyPlantScope(tx.Model(&VerifyOrder{}), "plant_id", ids).Where("id = ? AND status IN ?", o.ID, []string{"待送检", "待核定"}).Updates(map[string]any{"status": "已结案", "closed_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDenied
			}
			due := dueFrom(now, m.CaliberDN)
			res = httputil.ApplyPlantScope(tx.Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND status = ?", m.ID, "拆检中").Updates(map[string]any{"status": "正常计费", "next_verify_due": due})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDenied
			}
		} else {
			res := httputil.ApplyPlantScope(tx.Model(&VerifyOrder{}), "plant_id", ids).Where("id = ? AND status = ?", o.ID, "待送检").Update("status", "待核定")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDenied
			}
		}
		return nil
	})
}
func CreateAdjust(db *gorm.DB, row *FeeAdjustBill, ids []uint, actor httputil.Actor) error {
	if row == nil || row.PlantID == 0 || row.CertID == 0 || strings.TrimSpace(row.BillNo) == "" || !validNum(row.DisputeM3) || !validNum(row.UnitPrice) || row.DisputeM3 < 0 || row.UnitPrice < 0 {
		return ErrDenied
	}
	var cert VerifyCert
	if e := httputil.ApplyPlantScope(db.Model(&VerifyCert{}), "plant_id", ids).Where("id = ? AND plant_id = ?", row.CertID, row.PlantID).First(&cert).Error; e != nil {
		return e
	}
	if cert.Passed {
		return ErrDenied
	}
	row.ID = 0
	row.MeterID = cert.MeterID
	row.AdjustYuan = Round2(row.DisputeM3 * math.Abs(cert.ErrorPct) / 100 * row.UnitPrice)
	if cert.ErrorPct > 0 {
		row.Direction = "退费"
	} else {
		row.Direction = "补费"
	}
	row.Calculator = actorName(actor)
	row.CalculatorUserID = actor.UserID
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = "待审定"
	if row.Calculator == "" {
		return ErrDenied
	}
	return db.Create(row).Error
}
func ApproveAdjust(db *gorm.DB, id uint, ids []uint, actor httputil.Actor) error {
	opMu.Lock()
	defer opMu.Unlock()
	name := actorName(actor)
	if actor.UserID == 0 || name == "" {
		return ErrDenied
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var b FeeAdjustBill
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&FeeAdjustBill{}), "plant_id", ids).Where("id = ? AND status = ?", id, "待审定").First(&b).Error; e != nil {
			return e
		}
		var cert VerifyCert
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&VerifyCert{}), "plant_id", ids).Where("id = ? AND plant_id = ?", b.CertID, b.PlantID).First(&cert).Error; e != nil {
			return e
		}
		var o VerifyOrder
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&VerifyOrder{}), "plant_id", ids).Where("id = ? AND meter_id = ? AND plant_id = ? AND status = ?", cert.OrderID, b.MeterID, b.PlantID, "待核定").First(&o).Error; e != nil {
			return e
		}
		var m TradeMeter
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND plant_id = ?", b.MeterID, b.PlantID).First(&m).Error; e != nil {
			return e
		}
		if cert.Passed || cert.MeterID != m.ID || sameActor(actor.UserID, b.CalculatorUserID, name, b.Calculator) || sameActor(actor.UserID, cert.TesterUserID, name, cert.Tester) {
			return ErrDenied
		}
		now := time.Now()
		r := httputil.ApplyPlantScope(tx.Model(&FeeAdjustBill{}), "plant_id", ids).Where("id = ? AND status = ?", b.ID, "待审定").Updates(map[string]any{"status": "已审定", "approver": name, "approver_user_id": actor.UserID, "approved_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		r = httputil.ApplyPlantScope(tx.Model(&VerifyOrder{}), "plant_id", ids).Where("id = ? AND status = ?", o.ID, "待核定").Updates(map[string]any{"status": "已结案", "closed_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		r = httputil.ApplyPlantScope(tx.Model(&TradeMeter{}), "plant_id", ids).Where("id = ? AND status = ?", m.ID, "拆检中").Updates(map[string]any{"status": "正常计费", "next_verify_due": dueFrom(now, m.CaliberDN)})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
