package watertheft

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	CaseStatusFiled    = "已立案"
	CaseStatusPending  = "待追缴"
	CaseStatusClosed   = "已结案"
	CaseStatusReferred = "移送执法"

	AssessStatusPending  = "待复核"
	AssessStatusApproved = "已核定"

	RecoveryStatusPending  = "待核销"
	RecoveryStatusVerified = "已核销"

	ReferralStatusPending  = "待批准"
	ReferralStatusReferred = "已移送"

	ReferralMinAmountYuan = 10000.0
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(s string) error  { return requestError{code: http.StatusBadRequest, message: s} }
func conflict(s string) error { return requestError{code: http.StatusConflict, message: s} }
func denied(s string) error   { return requestError{code: http.StatusForbidden, message: s} }

var writeMu sync.Mutex

func validTheftMethod(m string) bool {
	switch strings.TrimSpace(m) {
	case "私接旁通", "倒装水表", "磁铁干扰", "盗用消火栓":
		return true
	default:
		return false
	}
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validPositive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "error 1062")
}

// calcAssessmentMetrics 依据管径(mm)、流速(m/s)、持续时长(h)、水价(元/m³)与违约金倍率核算水量与违约金。
func calcAssessmentMetrics(diameterMm, velocityMs, durationHours, unitPriceYuan, penaltyRate float64) (float64, float64, error) {
	for _, v := range []float64{diameterMm, velocityMs, durationHours, unitPriceYuan, penaltyRate} {
		if !validPositive(v) {
			return 0, 0, invalid("管径、流速、时长、水价与违约倍率均必须为正数")
		}
	}
	radiusM := (diameterMm / 1000.0) / 2.0
	areaM2 := math.Pi * radiusM * radiusM
	rawVol := areaM2 * velocityMs * durationHours * 3600.0
	if !validPositive(rawVol) {
		return 0, 0, invalid("违约水量计算结果无效")
	}
	vol := httputil.Round2(rawVol)
	if !validPositive(vol) {
		return 0, 0, invalid("违约水量计算结果无效")
	}
	rawPenalty := vol * unitPriceYuan * penaltyRate
	if !validPositive(rawPenalty) {
		return 0, 0, invalid("违约金计算结果无效")
	}
	penalty := httputil.Round2(rawPenalty)
	if !validPositive(penalty) {
		return 0, 0, invalid("违约金计算结果无效")
	}
	return vol, penalty, nil
}

// EnsureSchema 自动迁移 T78-01 反窃水稽查领域四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&TheftCase{}, &TheftAssessment{}, &TheftRecovery{}, &TheftReferral{})
}

// CreateCase 登记窃水稽查立案记录。
func CreateCase(db *gorm.DB, row *TheftCase, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 {
		return invalid("所属厂站不能为空")
	}
	row.CaseNo = strings.TrimSpace(row.CaseNo)
	row.AccountNo = strings.TrimSpace(row.AccountNo)
	row.SuspectName = strings.TrimSpace(row.SuspectName)
	row.TheftMethod = strings.TrimSpace(row.TheftMethod)
	row.EvidenceSummary = strings.TrimSpace(row.EvidenceSummary)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.CaseNo == "" || row.AccountNo == "" || row.SuspectName == "" {
		return invalid("案件编号、户号与嫌疑对象均不能为空")
	}
	if !validTheftMethod(row.TheftMethod) {
		return invalid("窃水方式无效，仅支持私接旁通、倒装水表、磁铁干扰或盗用消火栓")
	}
	if row.Reporter == "" {
		return invalid("无法识别当前立案人")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.FoundAt == nil || row.FoundAt.IsZero() {
		ts := now
		row.FoundAt = &ts
	} else if isFuture(row.FoundAt, now) {
		return invalid("发现时间不得晚于当前时间")
	}
	row.ID = 0
	row.Status = CaseStatusFiled

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("案件编号已存在")
		}
		return err
	}
	return nil
}

// CreateAssessment 为同厂站已立案案件创建违约水量与金额核定单。
func CreateAssessment(db *gorm.DB, row *TheftAssessment, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.AssessNo = strings.TrimSpace(row.AssessNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.AssessNo == "" || row.CaseID == 0 {
		return invalid("核定单号与关联案件不能为空")
	}
	if row.Creator == "" {
		return invalid("无法识别当前核定人")
	}
	vol, penalty, err := calcAssessmentMetrics(
		row.DiameterMm,
		row.FlowVelocityMs,
		row.DurationHours,
		row.UnitPriceYuan,
		row.PenaltyRate,
	)
	if err != nil {
		return err
	}
	row.ID = 0
	row.VolumeM3 = vol
	row.PenaltyYuan = penalty
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.Status = AssessStatusPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", row.CaseID, row.PlantID).Error; err != nil {
			return err
		}
		if c.Status != CaseStatusFiled {
			return invalid("仅已立案状态案件允许新建违约核定单")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("核定单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveAssessment 异人复核违约核定单，并原子推进案件状态至待追缴。
func ApproveAssessment(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前复核人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var a TheftAssessment
		if err := httputil.ApplyPlantScope(tx.Model(&TheftAssessment{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&a, "id = ?", id).Error; err != nil {
			return err
		}
		if a.Status != AssessStatusPending {
			return invalid("核定单当前状态不可复核")
		}
		if sameActor(reviewerID, a.CreatorUserID, reviewer, a.Creator) {
			return invalid("复核人与核定创建人必须为不同人员")
		}
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", a.CaseID, a.PlantID).Error; err != nil {
			return err
		}
		if c.Status != CaseStatusFiled {
			return invalid("关联案件当前状态不可核定追缴")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TheftAssessment{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", a.ID, a.PlantID, AssessStatusPending).
			Updates(map[string]any{
				"status":           AssessStatusApproved,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("核定单状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", a.CaseID, a.PlantID, CaseStatusFiled).
			Update("status", CaseStatusPending)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("案件状态已变化，无法推进至待追缴")
		}
		return nil
	})
}

// CreateRecovery 登记违约金银行回单追缴记录（依赖 BankReceiptNo 唯一索引防重）。
func CreateRecovery(db *gorm.DB, row *TheftRecovery, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.BankReceiptNo = strings.TrimSpace(row.BankReceiptNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.BankReceiptNo == "" || row.AssessmentID == 0 {
		return invalid("银行回单号与关联核定单不能为空")
	}
	if !validPositive(row.AmountYuan) {
		return invalid("追缴实收金额必须大于 0")
	}
	row.AmountYuan = httputil.Round2(row.AmountYuan)
	if !validPositive(row.AmountYuan) {
		return invalid("追缴实收金额必须大于 0")
	}
	if row.Creator == "" {
		return invalid("无法识别当前登记人")
	}
	row.ID = 0
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.Status = RecoveryStatusPending
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var a TheftAssessment
		if err := httputil.ApplyPlantScope(tx.Model(&TheftAssessment{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&a, "id = ? AND plant_id = ?", row.AssessmentID, row.PlantID).Error; err != nil {
			return err
		}
		if a.Status != AssessStatusApproved {
			return invalid("仅已核定状态的核定单允许登记追缴回单")
		}
		if row.CaseID > 0 && row.CaseID != a.CaseID {
			return invalid("所选案件与核定单归属不一致")
		}
		row.CaseID = a.CaseID
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", row.CaseID, row.PlantID).Error; err != nil {
			return err
		}
		if c.Status != CaseStatusPending {
			return invalid("关联案件当前非待追缴状态，无法登记追缴回单")
		}
		var verifiedSum float64
		if err := httputil.ApplyPlantScope(tx.Model(&TheftRecovery{}), "plant_id", plantIDs).
			Where("plant_id = ? AND assessment_id = ? AND status = ?", row.PlantID, row.AssessmentID, RecoveryStatusVerified).
			Select("COALESCE(SUM(amount_yuan), 0)").
			Scan(&verifiedSum).Error; err != nil {
			return err
		}
		if httputil.Round2(verifiedSum+row.AmountYuan) > httputil.Round2(a.PenaltyYuan)+1e-6 {
			return invalid("追缴金额超过核定违约金剩余待缴总额，禁止超额登记")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("银行回单号已存在，禁止重复登记")
			}
			return err
		}
		return nil
	})
}

// VerifyRecovery 异人双签核销追缴回单；累计已核销金额达到核定违约金时原子结案。
func VerifyRecovery(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前核销复核人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r TheftRecovery
		if err := httputil.ApplyPlantScope(tx.Model(&TheftRecovery{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&r, "id = ?", id).Error; err != nil {
			return err
		}
		if r.Status != RecoveryStatusPending {
			return invalid("追缴记录当前状态不可核销")
		}
		if sameActor(reviewerID, r.CreatorUserID, reviewer, r.Creator) {
			return invalid("核销复核人与回单登记人必须为不同人员")
		}
		var a TheftAssessment
		if err := httputil.ApplyPlantScope(tx.Model(&TheftAssessment{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&a, "id = ? AND plant_id = ?", r.AssessmentID, r.PlantID).Error; err != nil {
			return err
		}
		if a.Status != AssessStatusApproved {
			return invalid("关联核定单尚未完成核定")
		}
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", r.CaseID, r.PlantID).Error; err != nil {
			return err
		}
		if c.Status != CaseStatusPending {
			return invalid("关联案件当前非待追缴状态，无法核销")
		}
		var verifiedBefore float64
		if err := httputil.ApplyPlantScope(tx.Model(&TheftRecovery{}), "plant_id", plantIDs).
			Where("plant_id = ? AND assessment_id = ? AND status = ?", r.PlantID, r.AssessmentID, RecoveryStatusVerified).
			Select("COALESCE(SUM(amount_yuan), 0)").
			Scan(&verifiedBefore).Error; err != nil {
			return err
		}
		if httputil.Round2(verifiedBefore+r.AmountYuan) > httputil.Round2(a.PenaltyYuan)+1e-6 {
			return invalid("累计核销金额超过核定违约金总额，禁止超额核销")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TheftRecovery{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, RecoveryStatusPending).
			Updates(map[string]any{
				"status":           RecoveryStatusVerified,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"verified_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("追缴记录状态已变化，请刷新后重试")
		}
		var totalVerified float64
		if err := httputil.ApplyPlantScope(tx.Model(&TheftRecovery{}), "plant_id", plantIDs).
			Where("plant_id = ? AND assessment_id = ? AND status = ?", r.PlantID, r.AssessmentID, RecoveryStatusVerified).
			Select("COALESCE(SUM(amount_yuan), 0)").
			Scan(&totalVerified).Error; err != nil {
			return err
		}
		if httputil.Round2(totalVerified)+1e-6 >= httputil.Round2(a.PenaltyYuan) {
			res = httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", r.CaseID, r.PlantID, CaseStatusPending).
				Update("status", CaseStatusClosed)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("案件状态已变化，无法自动结案")
			}
		}
		return nil
	})
}

// CreateReferral 发起重大窃水案件移送行政执法申请。
// 门禁：涉案已核定违约金 >= 10000 元，或原案件拒不整改（RefusedRectify == true）。
func CreateReferral(db *gorm.DB, row *TheftReferral, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReferralNo = strings.TrimSpace(row.ReferralNo)
	row.AgencyName = strings.TrimSpace(row.AgencyName)
	row.LegalBasis = strings.TrimSpace(row.LegalBasis)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.ReferralNo == "" || row.CaseID == 0 || row.AgencyName == "" || row.LegalBasis == "" {
		return invalid("移送单号、关联案件、执法机关与法律依据均不能为空")
	}
	if row.Proposer == "" {
		return invalid("无法识别当前提请人")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = ReferralStatusPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", row.CaseID, row.PlantID).Error; err != nil {
			return err
		}
		if c.Status == CaseStatusClosed || c.Status == CaseStatusReferred {
			return invalid("当前案件已结案或已移送执法，不可重复移送")
		}
		var assessedAmount float64
		if err := httputil.ApplyPlantScope(tx.Model(&TheftAssessment{}), "plant_id", plantIDs).
			Where("plant_id = ? AND case_id = ? AND status = ?", row.PlantID, row.CaseID, AssessStatusApproved).
			Select("COALESCE(SUM(penalty_yuan), 0)").
			Scan(&assessedAmount).Error; err != nil {
			return err
		}
		assessedAmount = httputil.Round2(assessedAmount)
		if assessedAmount < ReferralMinAmountYuan && !c.RefusedRectify {
			return invalid("涉案核定违约金未达 10000 元且未拒不整改，禁止移送行政执法")
		}
		row.AmountYuan = assessedAmount
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("移送单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveReferral 异人双签批准移送行政执法，并原子更新案件状态为移送执法。
func ApproveReferral(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前批准人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var rf TheftReferral
		if err := httputil.ApplyPlantScope(tx.Model(&TheftReferral{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rf, "id = ?", id).Error; err != nil {
			return err
		}
		if rf.Status != ReferralStatusPending {
			return invalid("移送申请单当前状态不可批准")
		}
		if sameActor(approverID, rf.ProposerUserID, approver, rf.Proposer) {
			return invalid("批准人与移送提请人必须为不同人员")
		}
		var c TheftCase
		if err := httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&c, "id = ? AND plant_id = ?", rf.CaseID, rf.PlantID).Error; err != nil {
			return err
		}
		if c.Status != CaseStatusFiled && c.Status != CaseStatusPending {
			return invalid("关联案件当前状态不可移送执法")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TheftReferral{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rf.ID, rf.PlantID, ReferralStatusPending).
			Updates(map[string]any{
				"status":           ReferralStatusReferred,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("移送申请状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&TheftCase{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND (status = ? OR status = ?)", rf.CaseID, rf.PlantID, CaseStatusFiled, CaseStatusPending).
			Update("status", CaseStatusReferred)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("案件状态已变化，无法更新为移送执法")
		}
		return nil
	})
}
