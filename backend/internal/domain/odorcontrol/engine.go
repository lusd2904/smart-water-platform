package odorcontrol

import (
	"fmt"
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
func invalid(s string) error         { return requestError{400, s} }
func EnsureSchema(db *gorm.DB) error {
	return db.AutoMigrate(&OdorUnit{}, &MonitorLog{}, &CarbonReplace{}, &OdorComplaint{})
}
func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
func validValues(h, n, o float64) bool {
	return !math.IsNaN(h) && !math.IsInf(h, 0) && !math.IsNaN(n) && !math.IsInf(n, 0) && !math.IsNaN(o) && !math.IsInf(o, 0) && h >= 0 && n >= 0 && o >= 0
}
func evaluate(h, n, o float64) (bool, string) {
	var reasons []string
	if h > 0.03 {
		reasons = append(reasons, "硫化氢超过厂界限值 0.03 mg/m³")
	}
	if n > 1 {
		reasons = append(reasons, "氨超过厂界限值 1.0 mg/m³")
	}
	if o > 10 {
		reasons = append(reasons, "臭气浓度超过厂界限值 10")
	}
	return len(reasons) == 0, strings.Join(reasons, "；")
}

var gateMu sync.Mutex

func RecordMonitor(db *gorm.DB, row *MonitorLog, operator string) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	if row.PlantID == 0 || row.UnitID == 0 {
		return invalid("请选择厂站及除臭设施")
	}
	if !validValues(row.H2SMgM3, row.NH3MgM3, row.OdorDimensionless) {
		return invalid("监测值必须为有限非负数")
	}
	if row.MonitoredAt.IsZero() {
		row.MonitoredAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var unit OdorUnit
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.UnitID, row.PlantID).First(&unit).Error; e != nil {
			return invalid("所选厂站不存在该除臭设施")
		}
		row.ID = 0
		row.Passed, row.FailReason = evaluate(row.H2SMgM3, row.NH3MgM3, row.OdorDimensionless)
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if !row.Passed {
			if e := tx.Model(&OdorUnit{}).Where("id = ? AND plant_id = ?", unit.ID, row.PlantID).Update("status", "超标待处置").Error; e != nil {
				return e
			}
			if strings.TrimSpace(operator) == "" {
				operator = "在线监测系统"
			}
			return tx.Create(&CarbonReplace{PlantID: row.PlantID, UnitID: row.UnitID, MonitorLogID: row.ID, OrderNo: fmt.Sprintf("CR-%d-%d", row.ID, time.Now().UnixNano()), Operator: strings.TrimSpace(operator), Status: "待更换", CreatedAt: row.MonitoredAt}).Error
		}
		return nil
	})
}
func VerifyReplace(db *gorm.DB, id uint, cert, verifier string) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	cert, verifier = strings.TrimSpace(cert), strings.TrimSpace(verifier)
	if cert == "" || verifier == "" {
		return invalid("请填写填料合格证号及验收人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var order CarbonReplace
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; e != nil {
			return e
		}
		if order.Status != "待更换" {
			return invalid("该更换工单已验收或状态已变化")
		}
		if same(order.Operator, verifier) {
			return invalid("验收人不得与更换操作人相同")
		}
		var unit OdorUnit
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", order.UnitID, order.PlantID).First(&unit).Error; e != nil {
			return e
		}
		var count int64
		if e := tx.Model(&MonitorLog{}).Where("plant_id = ? AND unit_id = ? AND passed = ? AND monitored_at > ?", order.PlantID, order.UnitID, true, order.CreatedAt).Count(&count).Error; e != nil {
			return e
		}
		if count == 0 {
			return invalid("更换后须有同厂站同设施合格复测方可验收")
		}
		now := time.Now()
		res := tx.Model(&CarbonReplace{}).Where("id = ? AND status = ?", id, "待更换").Updates(map[string]any{"cert_no": cert, "verifier": verifier, "status": "已验收", "verified_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("该更换工单已验收或状态已变化")
		}
		var pending int64
		if e := tx.Model(&CarbonReplace{}).Where("plant_id = ? AND unit_id = ? AND status = ?", order.PlantID, order.UnitID, "待更换").Count(&pending).Error; e != nil {
			return e
		}
		if pending == 0 {
			return tx.Model(&OdorUnit{}).Where("id = ? AND plant_id = ?", unit.ID, order.PlantID).Update("status", "正常运行").Error
		}
		return nil
	})
}
func CloseComplaint(db *gorm.DB, id uint, measure, satisfaction, reviewer, handler string) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	measure, reviewer = strings.TrimSpace(measure), strings.TrimSpace(reviewer)
	if measure == "" || reviewer == "" {
		return invalid("请填写处置措施及复核人")
	}
	if satisfaction != "满意" && satisfaction != "基本满意" && satisfaction != "不满意" {
		return invalid("请选择有效的满意度")
	}
	if same(reviewer, handler) {
		return invalid("复核人不得与经办人相同")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var row OdorComplaint
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待处置" {
			return invalid("投诉已闭环或状态已变化")
		}
		now := time.Now()
		res := tx.Model(&OdorComplaint{}).Where("id = ? AND status = ?", id, "待处置").Updates(map[string]any{"measure_desc": measure, "satisfaction": satisfaction, "reviewer": reviewer, "status": "已闭环", "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("投诉已闭环或状态已变化")
		}
		return nil
	})
}
func scoped(db *gorm.DB, ids []uint, model any) *gorm.DB {
	return httputil.ApplyPlantScope(db.Model(model), "plant_id", ids)
}
