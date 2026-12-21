package supplierperf

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func future(t *time.Time) bool { return t != nil && t.After(time.Now().Add(time.Minute)) }
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func createEval(db *gorm.DB, row *QuarterlyEval) error {
	row.EvalNo = strings.TrimSpace(row.EvalNo)
	row.Quarter = strings.TrimSpace(row.Quarter)
	if row.PlantID == 0 || row.VendorID == 0 || row.EvalNo == "" || row.Quarter == "" {
		return invalid("评定单号、季度与供应商不能为空")
	}
	for _, v := range []float64{row.QualityScore, row.DeliveryScore, row.ServiceScore} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
			return invalid("履约得分必须在 0 到 100 之间")
		}
	}
	if future(row.EvaluatedAt) {
		return invalid("评定时间不得晚于当前时间")
	}
	row.TotalScore = math.Round((row.QualityScore*.5+row.DeliveryScore*.3+row.ServiceScore*.2)*100) / 100
	row.GradeResult = "D"
	if row.TotalScore >= 90 {
		row.GradeResult = "A"
	} else if row.TotalScore >= 75 {
		row.GradeResult = "B"
	} else if row.TotalScore >= 60 {
		row.GradeResult = "C"
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var v VendorProfile
		if e := httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, "id = ? AND plant_id = ?", row.VendorID, row.PlantID).Error; e != nil {
			return e
		}
		if v.Status == "黑名单冻结" {
			return invalid("黑名单冻结供应商不可评定")
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		updates := map[string]any{"grade": row.GradeResult}
		if row.TotalScore < 75 {
			status := "观察降级"
			if row.TotalScore < 60 {
				status = "黑名单冻结"
			}
			updates["status"] = status
		}
		res := httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ?", v.ID, row.PlantID).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("供应商评分更新冲突")
		}
		return nil
	})
}
func releaseBlacklist(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r VendorBlacklist
		q := httputil.ApplyPlantScope(tx.Model(&VendorBlacklist{}), "plant_id", plantIDs)
		if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; e != nil {
			return e
		}
		if r.Status != "冻结中" {
			return invalid("黑名单记录状态已变化")
		}
		if r.BannedUntil != nil && now.Before(*r.BannedUntil) {
			return invalid("禁入期限尚未届满")
		}
		if sameActor(reviewerID, r.ApplicantUserID, reviewer, r.Applicant) {
			return invalid("复核人与申请人必须为不同人员")
		}
		var v VendorProfile
		if e := httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, "id = ? AND plant_id = ?", r.VendorID, r.PlantID).Error; e != nil {
			return e
		}
		res := httputil.ApplyPlantScope(tx.Model(&VendorBlacklist{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, r.PlantID, "冻结中").Updates(map[string]any{"status": "已解除", "reviewer": reviewer, "reviewer_user_id": reviewerID, "released_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("黑名单状态已变化")
		}
		var remaining []VendorBlacklist
		if e := httputil.ApplyPlantScope(tx.Model(&VendorBlacklist{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND vendor_id = ? AND status = ? AND id <> ?", r.PlantID, r.VendorID, "冻结中", r.ID).
			Find(&remaining).Error; e != nil {
			return e
		}
		if len(remaining) == 0 {
			res = httputil.ApplyPlantScope(tx.Model(&VendorProfile{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", r.VendorID, r.PlantID, "黑名单冻结").Update("status", "观察降级")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("供应商状态已变化")
			}
		}
		return nil
	})
}
func settleClaim(db *gorm.DB, id uint, plantIDs []uint, voucher, reviewer string, reviewerID uint, now time.Time) error {
	if strings.TrimSpace(voucher) == "" {
		return invalid("核销必须填写赔付凭证号")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r QualityClaim
		q := httputil.ApplyPlantScope(tx.Model(&QualityClaim{}), "plant_id", plantIDs)
		if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; e != nil {
			return e
		}
		if r.Status != "待核销" {
			return invalid("索赔单已核销或状态已变化")
		}
		if sameActor(reviewerID, r.ProposerUserID, reviewer, r.Proposer) {
			return invalid("复核人与提出人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&QualityClaim{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, r.PlantID, "待核销").Updates(map[string]any{"voucher_no": strings.TrimSpace(voucher), "reviewer": reviewer, "reviewer_user_id": reviewerID, "status": "已核销", "settled_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("索赔单状态已变化")
		}
		return nil
	})
}
func checkAward(db *gorm.DB, plantIDs []uint, vendorID uint) error {
	var v VendorProfile
	if e := httputil.ApplyPlantScope(db.Model(&VendorProfile{}), "plant_id", plantIDs).First(&v, "id = ?", vendorID).Error; e != nil {
		return e
	}
	if v.Status == "黑名单冻结" {
		return invalid("黑名单冻结供应商禁止新授标")
	}
	return nil
}
