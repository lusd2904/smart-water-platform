package esgcarbon

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&EmissionFactor{}, &CarbonInventory{}, &OffsetVoucher{}, &ReportLock{})
}

func validNumbers(v ...float64) bool {
	for _, n := range v {
		if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return false
		}
	}
	return true
}
func calculateInventory(v *CarbonInventory) error {
	if v.ReportYear < 2020 || v.ReportYear > 2100 || !validNumbers(v.CH4Ton, v.N2OTon, v.Scope2TCO2e, v.Scope3TCO2e) {
		return errors.New("年度或排放量不正确")
	}
	v.Scope1TCO2e = httputil.Round2(v.CH4Ton*27.9 + v.N2OTon*273)
	v.TotalTCO2e = httputil.Round2(v.Scope1TCO2e + v.Scope2TCO2e + v.Scope3TCO2e)
	return nil
}

func CreateInventory(db *gorm.DB, v *CarbonInventory, allowed bool) error {
	if !allowed || v.PlantID == 0 {
		return errors.New("无权访问该厂站数据")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var locks []ReportLock
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND report_year = ?", v.PlantID, v.ReportYear).Find(&locks).Error; err != nil {
			return err
		}
		for _, lk := range locks {
			if lk.Status == "已锁定" {
				return errors.New("年报已锁定，禁止新增盘查")
			}
		}
		if err := calculateInventory(v); err != nil {
			return err
		}
		v.RecordedAt = time.Now()
		return tx.Create(v).Error
	})
}

var writeMu sync.Mutex

func RetireVoucher(db *gorm.DB, id uint, actor string, allowed bool) error {
	if !allowed {
		return errors.New("无权访问该厂站数据")
	}
	if strings.TrimSpace(actor) == "" {
		return errors.New("核销人不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var v OffsetVoucher
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, id).Error; err != nil {
			return err
		}
		var locks []ReportLock
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND report_year = ?", v.PlantID, v.ReportYear).Find(&locks).Error; err != nil {
			return err
		}
		for _, lk := range locks {
			if lk.Status == "已锁定" {
				return errors.New("年报已锁定，禁止核销凭证")
			}
		}
		if v.Status != "可用" {
			return errors.New("凭证不可用或已核销")
		}
		now := time.Now()
		r := tx.Model(&OffsetVoucher{}).Where("id = ? AND status = ?", id, "可用").Updates(map[string]any{"status": "已核销", "retired_by": strings.TrimSpace(actor), "retired_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errors.New("凭证不可用或已核销")
		}
		return nil
	})
}

func LockReport(db *gorm.DB, id uint, verifier, cert, approver string, allowed bool) error {
	if !allowed {
		return errors.New("无权访问该厂站数据")
	}
	if strings.TrimSpace(verifier) == "" || strings.TrimSpace(cert) == "" || strings.TrimSpace(approver) == "" {
		return errors.New("核查机构、证书号和审批人不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r ReportLock
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; err != nil {
			return err
		}
		if r.Status == "已锁定" {
			return errors.New("年报已锁定")
		}
		if strings.EqualFold(strings.TrimSpace(approver), strings.TrimSpace(r.Compiler)) {
			return errors.New("编制人与审批人不得为同一人")
		}
		var gross, offset float64
		if err := tx.Model(&CarbonInventory{}).Where("plant_id = ? AND report_year = ?", r.PlantID, r.ReportYear).Select("COALESCE(SUM(total_tco2e), 0)").Scan(&gross).Error; err != nil {
			return err
		}
		if err := tx.Model(&OffsetVoucher{}).Where("plant_id = ? AND report_year = ? AND status = ?", r.PlantID, r.ReportYear, "已核销").Select("COALESCE(SUM(offset_tco2e), 0)").Scan(&offset).Error; err != nil {
			return err
		}
		now := time.Now()
		res := tx.Model(&ReportLock{}).Where("id = ? AND status = ?", r.ID, "草稿").Updates(map[string]any{"verifier_org": strings.TrimSpace(verifier), "cert_no": strings.TrimSpace(cert), "approver": strings.TrimSpace(approver), "gross_tco2e": httputil.Round2(gross), "offset_tco2e": httputil.Round2(offset), "net_tco2e": httputil.Round2(math.Max(0, gross-offset)), "status": "已锁定", "locked_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("年报已锁定")
		}
		return nil
	})
}
