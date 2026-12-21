package ruralrevital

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
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func round2(v float64) float64       { return math.Round(v*100) / 100 }
func samePerson(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
func stewardFor(db *gorm.DB, plantID, stewardID uint) error {
	var s GridSteward
	return db.Where("id = ? AND plant_id = ?", stewardID, plantID).First(&s).Error
}

func CreateFeeCollect(db *gorm.DB, row *FeeCollect) error {
	if row.PlantID == 0 || row.StewardID == 0 || strings.TrimSpace(row.Period) == "" || !finite(row.DueYuan) || !finite(row.CollectedYuan) || row.DueYuan <= 0 || row.CollectedYuan < 0 || row.CollectedYuan > row.DueYuan {
		return invalid("请填写有效的厂站、管护员、周期及收缴金额")
	}
	if err := stewardFor(db, row.PlantID, row.StewardID); err != nil {
		return err
	}
	row.ID = 0
	row.CollectRatePct = round2(row.CollectedYuan / row.DueYuan * 100)
	row.TargetMet = row.CollectRatePct >= 95
	return db.Create(row).Error
}
func CreateFundGrant(db *gorm.DB, row *FundGrant) error {
	row.AcceptDocNo, row.Applicant = strings.TrimSpace(row.AcceptDocNo), strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.StewardID == 0 || row.AcceptDocNo == "" || !finite(row.AuditedWan) || row.AuditedWan <= 0 || row.Applicant == "" {
		return invalid("请填写有效管护员、验收单号、审核金额和申请人")
	}
	if err := stewardFor(db, row.PlantID, row.StewardID); err != nil {
		return err
	}
	row.ID = 0
	row.Approver = ""
	row.Status = "待拨付"
	row.DisbursedAt = nil
	return db.Create(row).Error
}

var grantMu sync.Mutex

func DisburseFundGrant(db *gorm.DB, id uint, approver string) error {
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("请填写拨付审批人")
	}
	grantMu.Lock()
	defer grantMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var grant FundGrant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&grant, id).Error; err != nil {
			return err
		}
		if grant.Status != "待拨付" {
			return invalid("该申请单已拨付或状态已变化")
		}
		if samePerson(approver, grant.Applicant) {
			return invalid("拨付审批人与申请人必须为不同人员")
		}
		var steward GridSteward
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&steward, "id = ? AND plant_id = ?", grant.StewardID, grant.PlantID).Error; err != nil {
			return err
		}
		if !finite(steward.UsedFundWan+grant.AuditedWan) || steward.UsedFundWan+grant.AuditedWan > steward.AnnualFundWan {
			return invalid("拨付金额超过管护员年度维修基金预算")
		}
		now := time.Now()
		res := tx.Model(&FundGrant{}).Where("id = ? AND status = ?", id, "待拨付").Updates(map[string]any{"status": "已拨付", "approver": approver, "disbursed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("该申请单已拨付或状态已变化")
		}
		return tx.Model(&GridSteward{}).Where("id = ?", steward.ID).UpdateColumn("used_fund_wan", round2(steward.UsedFundWan+grant.AuditedWan)).Error
	})
}

func CreateQualityAudit(db *gorm.DB, row *QualityAudit) error {
	if row.PlantID == 0 || row.StewardID == 0 || !finite(row.ResidualClMgL) || !finite(row.TurbidityNTU) || row.ResidualClMgL < 0 || row.TurbidityNTU < 0 {
		return invalid("水质指标必须为有限非负数")
	}
	if err := stewardFor(db, row.PlantID, row.StewardID); err != nil {
		return err
	}
	row.ID = 0
	row.Passed = row.ResidualClMgL >= 0.05 && row.TurbidityNTU <= 1.0
	if row.AuditedAt.IsZero() {
		row.AuditedAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		if !row.Passed {
			return tx.Model(&GridSteward{}).Where("id = ? AND plant_id = ?", row.StewardID, row.PlantID).Update("assess_status", "待整改").Error
		}
		return nil
	})
}

func RestoreAssessment(db *gorm.DB, id uint, plantIDs []uint) (GridSteward, error) {
	grantMu.Lock()
	defer grantMu.Unlock()
	var steward GridSteward
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&GridSteward{}), "plant_id", plantIDs).First(&steward, id).Error; err != nil {
			return err
		}
		if steward.AssessStatus != "待整改" {
			return invalid("当前管护员不处于待整改状态")
		}
		var latestFail QualityAudit
		failErr := tx.Where("plant_id = ? AND steward_id = ? AND passed = ?", steward.PlantID, steward.ID, false).Order("audited_at DESC, id DESC").First(&latestFail).Error
		var passedCount int64
		q := tx.Model(&QualityAudit{}).Where("plant_id = ? AND steward_id = ? AND passed = ?", steward.PlantID, steward.ID, true)
		if failErr == nil {
			q = q.Where("audited_at > ? OR (audited_at = ? AND id > ?)", latestFail.AuditedAt, latestFail.AuditedAt, latestFail.ID)
		} else if failErr != gorm.ErrRecordNotFound {
			return failErr
		}
		if err := q.Count(&passedCount).Error; err != nil {
			return err
		}
		if passedCount == 0 {
			return invalid("缺少整改后合格末梢水质复检记录，禁止恢复为合格")
		}
		res := httputil.ApplyPlantScope(tx.Model(&GridSteward{}), "plant_id", plantIDs).Where("id = ? AND assess_status = ?", id, "待整改").Update("assess_status", "合格")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("管护员状态已变化，请重试")
		}
		steward.AssessStatus = "合格"
		return nil
	})
	return steward, err
}
