package smartmeter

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
var replaceMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未配置")
	}
	return db.AutoMigrate(&MeterDevice{}, &MeterAlert{}, &ReplaceOrder{}, &CommStat{})
}

func AlertSeverity(a MeterAlert) (string, error) {
	switch a.AlertType {
	case "磁干扰", "倒流":
		return "严重", nil
	case "欠压":
		if a.ReadingVolt < 3.0 {
			return "严重", nil
		}
		return "一般", nil
	case "长期离线":
		if a.OfflineHours >= 72 {
			return "严重", nil
		}
		return "一般", nil
	default:
		return "", ErrDenied
	}
}

func CreateAlert(db *gorm.DB, a *MeterAlert) error {
	severity, err := AlertSeverity(*a)
	if err != nil {
		return err
	}
	if a.MeterID == 0 || strings.TrimSpace(a.AlertNo) == "" {
		return ErrDenied
	}
	var meter MeterDevice
	q := httputil.ApplyPlantScope(db.Model(&MeterDevice{}), "plant_id", []uint{a.PlantID})
	if err = q.Where("id = ?", a.MeterID).First(&meter).Error; err != nil {
		return err
	}
	a.Severity, a.Status = severity, "待处置"
	return db.Create(a).Error
}

func CloseAlert(db *gorm.DB, id uint, plantIDs []uint) error {
	q := httputil.ApplyPlantScope(db.Model(&MeterAlert{}), "plant_id", plantIDs)
	res := q.Where("id = ? AND status = ?", id, "待处置").Update("status", "已闭环")
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrDenied
	}
	return nil
}

func CreateReplaceOrder(db *gorm.DB, order *ReplaceOrder) error {
	replaceMu.Lock()
	defer replaceMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if order.OldEndIndex < 0 || order.NewStartIndex < 0 || strings.TrimSpace(order.NewVerifyCertNo) == "" || strings.TrimSpace(order.OrderNo) == "" || strings.TrimSpace(order.NewMeterCode) == "" || order.OldMeterID == 0 {
			return ErrDenied
		}
		var meter MeterDevice
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&MeterDevice{}), "plant_id", []uint{order.PlantID})
		if err := q.Where("id = ?", order.OldMeterID).First(&meter).Error; err != nil {
			return err
		}
		if meter.Status == "已退役" {
			return ErrDenied
		}
		updated := httputil.ApplyPlantScope(tx.Model(&MeterDevice{}), "plant_id", []uint{order.PlantID}).Where("id = ? AND status <> ?", meter.ID, "已退役").Update("status", "已退役")
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrDenied
		}
		newMeter := MeterDevice{PlantID: order.PlantID, MeterCode: order.NewMeterCode, Protocol: meter.Protocol, DnMM: meter.DnMM, BatteryVolt: meter.BatteryVolt, VerifyDue: meter.VerifyDue, Status: "在运"}
		if err := tx.Create(&newMeter).Error; err != nil {
			return err
		}
		order.Status = "已完成"
		now := time.Now()
		order.CompletedAt = &now
		return tx.Create(order).Error
	})
}

func CompleteReplaceOrder(db *gorm.DB, id uint, plantIDs []uint) error {
	replaceMu.Lock()
	defer replaceMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&ReplaceOrder{}), "plant_id", plantIDs)
		var order ReplaceOrder
		if err := q.Where("id = ? AND status = ?", id, "待执行").First(&order).Error; err != nil {
			return err
		}
		if order.OldEndIndex < 0 || order.NewStartIndex < 0 || strings.TrimSpace(order.NewVerifyCertNo) == "" {
			return ErrDenied
		}
		updated := httputil.ApplyPlantScope(tx.Model(&MeterDevice{}), "plant_id", []uint{order.PlantID}).Where("id = ? AND status <> ?", order.OldMeterID, "已退役").Update("status", "已退役")
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrDenied
		}
		now := time.Now()
		finished := httputil.ApplyPlantScope(tx.Model(&ReplaceOrder{}), "plant_id", []uint{order.PlantID}).Where("id = ? AND status = ?", id, "待执行").Updates(map[string]any{"status": "已完成", "completed_at": now})
		if finished.Error != nil {
			return finished.Error
		}
		if finished.RowsAffected != 1 {
			return ErrDenied
		}
		newMeter := MeterDevice{PlantID: order.PlantID, MeterCode: order.NewMeterCode, Protocol: "NB-IoT", DnMM: 25, Status: "在运"}
		if err := tx.Create(&newMeter).Error; err != nil {
			return err
		}
		return nil
	})
}

func NormalizeCommStat(stat *CommStat) error {
	if stat.TotalCount <= 0 || stat.OnlineCount < 0 || stat.OnlineCount > stat.TotalCount {
		return ErrDenied
	}
	stat.CommRatePct = math.Round(float64(stat.OnlineCount)/float64(stat.TotalCount)*10000) / 100
	stat.TargetMet = stat.CommRatePct >= 98.0
	return nil
}
