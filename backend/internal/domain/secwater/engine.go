package secwater

import (
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{400, message} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func actorSame(actorUserID, otherUserID uint, actorName, otherName string) bool {
	if actorUserID > 0 && otherUserID > 0 && actorUserID == otherUserID {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(actorName), strings.TrimSpace(otherName)) && strings.TrimSpace(actorName) != ""
}
func actorDisplay(a httputil.Actor) string {
	if s := strings.TrimSpace(a.Name); s != "" {
		return s
	}
	return strings.TrimSpace(a.Username)
}
func timePtr(t time.Time) *time.Time { return &t }
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func createTank(db *gorm.DB, row *SecWaterTank, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if row.PlantID == 0 || strings.TrimSpace(row.TankCode) == "" || strings.TrimSpace(row.CommunityName) == "" || strings.TrimSpace(row.PumpRoomName) == "" {
		return invalid("请填写厂站、水箱编号、社区和泵房")
	}
	if !finite(row.VolumeM3) || row.VolumeM3 <= 0 {
		return invalid("水箱容积须为有限正数")
	}
	row.ID, row.CreatedAt, row.UpdatedAt = 0, time.Time{}, time.Time{}
	row.TankCode, row.CommunityName, row.PumpRoomName = strings.TrimSpace(row.TankCode), strings.TrimSpace(row.CommunityName), strings.TrimSpace(row.PumpRoomName)
	if row.CycleDays <= 0 {
		row.CycleDays = 180
	}
	row.LastWashAt, row.NextDueAt, row.Status = nil, nil, "正常"
	return db.Transaction(func(tx *gorm.DB) error { return tx.Create(row).Error })
}

func scanOverdue(db *gorm.DB, plantIDs []uint, now time.Time) (int64, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	if len(plantIDs) == 0 {
		return 0, nil
	}
	var n int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var rows []SecWaterTank
		q := httputil.ApplyPlantScope(tx.Model(&SecWaterTank{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Where("next_due_at IS NOT NULL AND next_due_at < ? AND status = ?", now, "正常").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			res := httputil.ApplyPlantScope(tx.Model(&SecWaterTank{}), "plant_id", plantIDs).Where("id = ? AND status = ?", row.ID, "正常").Update("status", "超期锁定")
			if res.Error != nil {
				return res.Error
			}
			n += res.RowsAffected
		}
		return nil
	})
	return n, err
}

func createWashOrder(db *gorm.DB, row *WashOrder, actor httputil.Actor, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	row.OrderNo, row.VendorName, row.HygieneLicenseNo, row.WorkerName, row.HealthCertNo = strings.TrimSpace(row.OrderNo), strings.TrimSpace(row.VendorName), strings.TrimSpace(row.HygieneLicenseNo), strings.TrimSpace(row.WorkerName), strings.TrimSpace(row.HealthCertNo)
	if row.PlantID == 0 || row.TankID == 0 || row.OrderNo == "" || row.VendorName == "" || row.WorkerName == "" {
		return invalid("请填写厂站、水箱、工单、服务商和作业人员")
	}
	if row.HygieneLicenseNo == "" || row.HealthCertNo == "" || row.HealthCertExpiry == nil || !row.HealthCertExpiry.After(now) {
		return invalid("涉水卫生许可证和健康证必须填写且健康证在有效期内")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var tank SecWaterTank
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.TankID, row.PlantID).First(&tank).Error; err != nil {
			return invalid("所选水箱不存在或与厂站不一致")
		}
		row.ID, row.CreatedAt, row.UpdatedAt = 0, time.Time{}, time.Time{}
		row.Creator = strings.TrimSpace(row.Creator)
		row.CreatorUserID = actor.UserID
		if actor.UserID > 0 {
			if name := actorDisplay(actor); name != "" {
				row.Creator = name
			}
		}
		if row.Creator == "" {
			return invalid("创建人不能为空")
		}
		row.Verifier, row.VerifierUserID, row.VerifiedAt, row.Status = "", 0, nil, "待复检"
		if row.WashDate == nil {
			row.WashDate = timePtr(now)
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		res := tx.Model(&SecWaterTank{}).Where("id = ? AND plant_id = ? AND status = ?", tank.ID, row.PlantID, tank.Status).Update("status", "清洗中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("水箱状态已变化，无法创建洗消工单")
		}
		return nil
	})
}

func createQualityCheck(db *gorm.DB, row *TankQualityCheck, actor httputil.Actor, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if row.PlantID == 0 || row.TankID == 0 || row.OrderID == 0 || strings.TrimSpace(row.LabName) == "" {
		return invalid("请填写厂站、水箱、工单和实验室")
	}
	if !finite(row.ResidualChlorine) || !finite(row.TurbidityNTU) || !finite(row.ColonyCountCFU) || row.ResidualChlorine < 0 || row.TurbidityNTU < 0 || row.ColonyCountCFU < 0 {
		return invalid("复检数值必须为有限非负数")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var order WashOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.OrderID, row.PlantID).First(&order).Error; err != nil {
			return invalid("工单不存在或与厂站不一致")
		}
		var tank SecWaterTank
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.TankID, row.PlantID).First(&tank).Error; err != nil {
			return invalid("水箱不存在或与厂站不一致")
		}
		if order.TankID != tank.ID {
			return invalid("复检工单与水箱不一致")
		}
		row.ID, row.CreatedAt, row.UpdatedAt = 0, time.Time{}, time.Time{}
		row.Analyst = strings.TrimSpace(row.Analyst)
		row.AnalystUserID = actor.UserID
		if actor.UserID > 0 {
			if name := actorDisplay(actor); name != "" {
				row.Analyst = name
			}
		}
		if row.Analyst == "" {
			return invalid("分析人不能为空")
		}
		row.Passed = row.ResidualChlorine >= 0.05 && row.ResidualChlorine <= 0.8 && row.TurbidityNTU <= 1.0 && row.ColonyCountCFU <= 100
		if row.SampledAt == nil {
			row.SampledAt = timePtr(now)
		}
		return tx.Create(row).Error
	})
}

func verifyWashOrder(db *gorm.DB, id uint, verifier string, actor httputil.Actor, now time.Time, plantIDs []uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	verifier = strings.TrimSpace(verifier)
	if actor.UserID > 0 {
		if name := actorDisplay(actor); name != "" {
			verifier = name
		}
	}
	if verifier == "" {
		return invalid("验收人不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var order WashOrder
		q := httputil.ApplyPlantScope(tx.Model(&WashOrder{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; err != nil {
			return err
		}
		if order.Status != "待复检" {
			return invalid("工单状态已变化，无法验收")
		}
		var tank SecWaterTank
		if err := httputil.ApplyPlantScope(tx.Model(&SecWaterTank{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", order.TankID, order.PlantID).First(&tank).Error; err != nil {
			return err
		}
		var check TankQualityCheck
		if err := tx.Where("plant_id = ? AND tank_id = ? AND order_id = ? AND passed = ?", order.PlantID, tank.ID, order.ID, true).Order("id DESC").First(&check).Error; err != nil {
			return invalid("必须存在同厂站同水箱工单的合格复检记录")
		}
		if actorSame(actor.UserID, order.CreatorUserID, verifier, order.Creator) || actorSame(actor.UserID, check.AnalystUserID, verifier, check.Analyst) {
			return invalid("验收人不得与创建人或合格复检分析人相同")
		}
		res := tx.Model(&WashOrder{}).Where("id = ? AND status = ?", id, "待复检").Updates(map[string]any{"verifier": verifier, "verifier_user_id": actor.UserID, "status": "已验收公示", "verified_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工单状态已变化，无法重复验收")
		}
		res = tx.Model(&SecWaterTank{}).Where("id = ? AND plant_id = ? AND status = ?", tank.ID, order.PlantID, "清洗中").Updates(map[string]any{"last_wash_at": now, "next_due_at": now.Add(time.Duration(maxInt(tank.CycleDays, 180)) * 24 * time.Hour), "status": "正常"})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("水箱状态已变化，无法完成验收")
		}
		return tx.Create(&TankPublicSign{PlantID: order.PlantID, TankID: order.TankID, OrderID: order.ID, Channel: "供水平台公示", Publisher: verifier, PublisherUserID: actor.UserID, PublishedAt: timePtr(now), Status: "已公示"}).Error
	})
}
