package watershedbio

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

var ErrDenied = errors.New("业务门禁未通过")
var opMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&BioStation{}, &BloomAlert{}, &SalvageTask{}, &EcoReplenish{})
}
func Severity(chl, density float64) (string, error) {
	if math.IsNaN(chl) || math.IsInf(chl, 0) || math.IsNaN(density) || math.IsInf(density, 0) || chl < 0 || density < 0 {
		return "", ErrDenied
	}
	if chl >= 30 || density >= 5000 {
		return "重度水华", nil
	}
	if chl >= 15 || density >= 2000 {
		return "中度水华", nil
	}
	if chl >= 5 || density >= 500 {
		return "轻度水华", nil
	}
	return "正常", nil
}
func CreateBloomAlert(db *gorm.DB, a *BloomAlert, uid uint) error {
	sev, e := Severity(a.ChlAUgL, a.AlgaeDensityWanL)
	if e != nil || a.PlantID == 0 || a.StationID == 0 || strings.TrimSpace(a.AlertNo) == "" {
		return ErrDenied
	}
	var station BioStation
	if e = db.Where("id = ? AND plant_id = ? AND status = ?", a.StationID, a.PlantID, "在运").First(&station).Error; e != nil {
		return e
	}
	a.Severity = sev
	if a.ObservedAt.IsZero() {
		a.ObservedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(a).Error; e != nil {
			return e
		}
		if sev == "重度水华" {
			op := "遥感值守系统"
			if uid > 0 {
				op = "用户#" + strconv.FormatUint(uint64(uid), 10)
			}
			task := SalvageTask{PlantID: a.PlantID, AlertID: a.ID, TaskNo: fmt.Sprintf("打捞-%d", a.ID), Operator: op, Status: "待处置"}
			return tx.Create(&task).Error
		}
		return nil
	})
}
func CloseSalvage(db *gorm.DB, id uint, ids []uint, weight float64, way, verifier string) error {
	opMu.Lock()
	defer opMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row SalvageTask
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SalvageTask{}), "plant_id", ids)
		if e := q.Where("id = ? AND status = ?", id, "待处置").First(&row).Error; e != nil {
			return e
		}
		way = strings.TrimSpace(way)
		valid := way == "藻泥资源化" || way == "厌氧发酵" || way == "合规处置"
		if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) || !valid || strings.TrimSpace(verifier) == "" || strings.EqualFold(strings.TrimSpace(verifier), strings.TrimSpace(row.Operator)) {
			return ErrDenied
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&SalvageTask{}), "plant_id", ids).Where("id = ? AND status = ?", id, "待处置").Updates(map[string]any{"wet_weight_t": weight, "disposal_way": way, "verifier": strings.TrimSpace(verifier), "status": "已核销", "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
func actorDisplay(actor httputil.Actor) string {
	if s := strings.TrimSpace(actor.Name); s != "" {
		return s
	}
	return strings.TrimSpace(actor.Username)
}

func ApproveReplenish(db *gorm.DB, id uint, ids []uint, approver string) error {
	return ApproveReplenishWithActor(db, id, ids, approver, httputil.Actor{})
}

func ApproveReplenishWithActor(db *gorm.DB, id uint, ids []uint, clientApprover string, actor httputil.Actor) error {
	opMu.Lock()
	defer opMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row EcoReplenish
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&EcoReplenish{}), "plant_id", ids)
		if e := q.Where("id = ? AND status = ?", id, "待审批").First(&row).Error; e != nil {
			return e
		}
		if actor.UserID > 0 && row.IssuerUserID > 0 && actor.UserID == row.IssuerUserID {
			return ErrDenied
		}
		approver := strings.TrimSpace(clientApprover)
		if actor.UserID > 0 {
			if n := actorDisplay(actor); n != "" {
				approver = n
			}
		}
		if row.FlowM3S <= 0 || row.TargetLevelM <= 0 || math.IsNaN(row.FlowM3S) || math.IsInf(row.FlowM3S, 0) || strings.EqualFold(approver, strings.TrimSpace(row.Issuer)) || approver == "" {
			return ErrDenied
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&EcoReplenish{}), "plant_id", ids).Where("id = ? AND status = ?", id, "待审批").Updates(map[string]any{"approver": approver, "approver_user_id": actor.UserID, "status": "已批复", "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
