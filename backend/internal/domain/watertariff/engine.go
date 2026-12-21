package watertariff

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
	return db.AutoMigrate(&CostAudit{}, &TariffPlan{}, &HearingRecord{}, &SubsidyClaim{})
}
func finiteNonNegative(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }
func finitePositive(v float64) bool    { return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 }
func Round2(v float64) float64         { return math.Round(v*100) / 100 }

func CreateCostAudit(db *gorm.DB, v *CostAudit) error {
	if v.PlantID == 0 || strings.TrimSpace(v.AuditNo) == "" || v.PeriodYear < 2000 || v.PeriodYear > 9999 || !finiteNonNegative(v.PermittedCostWan) || !finiteNonNegative(v.EffectiveAssetWan) || !finiteNonNegative(v.ReturnRatePct) || v.ReturnRatePct > 8 {
		return ErrDenied
	}
	v.ID = 0
	v.PermittedRevWan = Round2(v.PermittedCostWan + v.EffectiveAssetWan*v.ReturnRatePct/100)
	v.Reviewer, v.Status, v.ReviewedAt = "", "待审定", nil
	return db.Create(v).Error
}
func ReviewCostAudit(db *gorm.DB, id uint, ids []uint, reviewer string) error {
	opMu.Lock()
	defer opMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var v CostAudit
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&CostAudit{}), "plant_id", ids)
		if e := q.Where("id = ? AND status = ?", id, "待审定").First(&v).Error; e != nil {
			return e
		}
		reviewer = strings.TrimSpace(reviewer)
		if reviewer == "" || strings.EqualFold(reviewer, strings.TrimSpace(v.Preparer)) {
			return ErrDenied
		}
		now := time.Now()
		r := httputil.ApplyPlantScope(tx.Model(&CostAudit{}), "plant_id", ids).Where("id = ? AND status = ?", id, "待审定").Updates(map[string]any{"reviewer": reviewer, "status": "已审定", "reviewed_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
func CreateTariffPlan(db *gorm.DB, v *TariffPlan) error {
	if v.PlantID == 0 || v.AuditID == 0 || strings.TrimSpace(v.PlanNo) == "" || !finitePositive(v.CurrentPriceYuan) || !finitePositive(v.ProposedPriceYuan) || strings.TrimSpace(v.Applicant) == "" {
		return ErrDenied
	}
	v.ID = 0
	if v.CustomerClass != "居民生活" && v.CustomerClass != "非居民" && v.CustomerClass != "特种行业" {
		return ErrDenied
	}
	var a CostAudit
	if err := db.Where("id = ? AND plant_id = ?", v.AuditID, v.PlantID).First(&a).Error; err != nil {
		return err
	}
	v.Approver, v.Status, v.ApprovedAt = "", "草稿", nil
	return db.Create(v).Error
}
func ApproveTariffPlan(db *gorm.DB, id uint, ids []uint, approver string) error {
	opMu.Lock()
	defer opMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var v TariffPlan
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&TariffPlan{}), "plant_id", ids)
		if e := q.Where("id = ? AND status = ?", id, "草稿").First(&v).Error; e != nil {
			return e
		}
		var a CostAudit
		if e := tx.Where("id = ? AND plant_id = ?", v.AuditID, v.PlantID).First(&a).Error; e != nil {
			return e
		}
		if a.Status != "已审定" {
			return ErrDenied
		}
		if v.ProposedPriceYuan > v.CurrentPriceYuan {
			var n int64
			if e := tx.Model(&HearingRecord{}).Where("plant_id = ? AND plan_id = ?", v.PlantID, v.ID).Count(&n).Error; e != nil {
				return e
			}
			if n < 1 {
				return ErrDenied
			}
		}
		approver = strings.TrimSpace(approver)
		if approver == "" || strings.EqualFold(approver, strings.TrimSpace(v.Applicant)) {
			return ErrDenied
		}
		now := time.Now()
		r := httputil.ApplyPlantScope(tx.Model(&TariffPlan{}), "plant_id", ids).Where("id = ? AND status = ?", id, "草稿").Updates(map[string]any{"approver": approver, "status": "已批准", "approved_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
func CreateHearingRecord(db *gorm.DB, v *HearingRecord) error {
	if v.PlantID == 0 || v.PlanID == 0 || strings.TrimSpace(v.HearingNo) == "" || strings.TrimSpace(v.Venue) == "" || v.AttendeeCount < 1 || strings.TrimSpace(v.Summary) == "" {
		return ErrDenied
	}
	v.ID = 0
	var p TariffPlan
	if e := db.Where("id = ? AND plant_id = ?", v.PlanID, v.PlantID).First(&p).Error; e != nil {
		return e
	}
	if v.HeldAt.IsZero() {
		v.HeldAt = time.Now()
	}
	return db.Create(v).Error
}
func CreateSubsidyClaim(db *gorm.DB, v *SubsidyClaim) error {
	if v.PlantID == 0 || strings.TrimSpace(v.ClaimNo) == "" || strings.TrimSpace(v.PolicyBasis) == "" || !finitePositive(v.AmountWan) || strings.TrimSpace(v.Applicant) == "" {
		return ErrDenied
	}
	v.ID = 0
	v.Approver, v.Status, v.DisbursedAt = "", "待拨付", nil
	return db.Create(v).Error
}
func DisburseSubsidy(db *gorm.DB, id uint, ids []uint, approver string) error {
	opMu.Lock()
	defer opMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var v SubsidyClaim
		q := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&SubsidyClaim{}), "plant_id", ids)
		if e := q.Where("id = ? AND status = ?", id, "待拨付").First(&v).Error; e != nil {
			return e
		}
		approver = strings.TrimSpace(approver)
		if approver == "" || strings.EqualFold(approver, strings.TrimSpace(v.Applicant)) {
			return ErrDenied
		}
		now := time.Now()
		r := httputil.ApplyPlantScope(tx.Model(&SubsidyClaim{}), "plant_id", ids).Where("id = ? AND status = ?", id, "待拨付").Updates(map[string]any{"approver": approver, "status": "已拨付", "disbursed_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDenied
		}
		return nil
	})
}
