package waterinsure

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(msg string) error       { return requestError{http.StatusBadRequest, msg} }
func forbidden(msg string) error     { return requestError{http.StatusForbidden, msg} }
func conflict(msg string) error      { return requestError{http.StatusConflict, msg} }

var writeMu sync.Mutex

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func validPolicyType(v string) bool {
	switch v {
	case PolicyTypeProperty, PolicyTypeLiability, PolicyTypeMachinery, PolicyTypeProject:
		return true
	default:
		return false
	}
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	a := strings.TrimSpace(name)
	b := strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") ||
		strings.Contains(s, "duplicate entry") ||
		strings.Contains(s, "error 1062")
}

func createPolicy(db *gorm.DB, plantIDs []uint, row *InsurePolicy, now time.Time) error {
	if db == nil || row == nil {
		return invalid("保单参数无效")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.PolicyNo = strings.TrimSpace(row.PolicyNo)
	row.InsurerName = strings.TrimSpace(row.InsurerName)
	row.PolicyType = strings.TrimSpace(row.PolicyType)
	if row.PolicyNo == "" || row.InsurerName == "" || !validPolicyType(row.PolicyType) {
		return invalid("保单号、承保机构或险种类型无效")
	}
	if !finite(row.CoverageYuan) || !finite(row.DeductibleYuan) {
		return invalid("保额与免赔额必须为有效数值")
	}
	cov := httputil.Round2(row.CoverageYuan)
	ded := httputil.Round2(row.DeductibleYuan)
	if cov <= 0 {
		return invalid("保额必须大于 0")
	}
	if ded < 0 || ded >= cov {
		return invalid("免赔额必须大于等于 0 且小于保额")
	}
	if row.StartAt == nil || row.EndAt == nil || !row.EndAt.After(*row.StartAt) {
		return invalid("保单起止时间无效，到期时间必须晚于起保时间")
	}
	row.ID = 0
	row.CoverageYuan = cov
	row.RemainingYuan = cov
	row.DeductibleYuan = ded
	switch {
	case !row.EndAt.After(now):
		row.Status = StatusPolicyLapsed
	case row.StartAt.After(now):
		row.Status = StatusPolicyPending
	default:
		row.Status = StatusPolicyActive
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("保单号已存在，请勿重复登记")
		}
		return err
	}
	return nil
}

func createClaim(db *gorm.DB, plantIDs []uint, row *InsureClaim, now time.Time) error {
	if db == nil || row == nil {
		return invalid("出险报案参数无效")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ClaimNo = strings.TrimSpace(row.ClaimNo)
	row.IncidentDesc = strings.TrimSpace(row.IncidentDesc)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.PolicyID == 0 || row.ClaimNo == "" || row.IncidentDesc == "" || row.Reporter == "" {
		return invalid("理赔报案必填项不完整")
	}
	if !finite(row.AssessedLossYuan) {
		return invalid("定损金额必须大于 0")
	}
	assessed := httputil.Round2(row.AssessedLossYuan)
	if assessed <= 0 {
		return invalid("定损金额必须大于 0")
	}
	if row.OccurredAt == nil || row.OccurredAt.IsZero() {
		t := now
		row.OccurredAt = &t
	} else if isFuture(row.OccurredAt, now) {
		return invalid("出险时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	expiredLocked := false
	err := db.Transaction(func(tx *gorm.DB) error {
		var policy InsurePolicy
		q := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&policy, "id = ? AND plant_id = ?", row.PolicyID, row.PlantID).Error; err != nil {
			return err
		}
		if policy.StartAt != nil && policy.StartAt.After(now) {
			return invalid("保单尚未到达起保时间，禁止出险报案")
		}
		if policy.Status == StatusPolicyPending && policy.EndAt != nil && policy.EndAt.After(now) {
			if err := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", policy.ID, policy.PlantID, StatusPolicyPending).
				Update("status", StatusPolicyActive).Error; err != nil {
				return err
			}
			policy.Status = StatusPolicyActive
		}
		if policy.Status != StatusPolicyActive {
			return invalid("保单非有效在保状态，禁止出险报案")
		}
		if policy.EndAt != nil && !policy.EndAt.After(now) {
			res := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", policy.ID, policy.PlantID, StatusPolicyActive).
				Update("status", StatusPolicyLapsed)
			if res.Error != nil {
				return res.Error
			}
			expiredLocked = true
			return nil
		}

		deductible := httputil.Round2(policy.DeductibleYuan)
		payable := httputil.Round2(assessed - deductible)
		if payable <= 0 {
			return invalid("定损金额未超过免赔额，无法发起理赔")
		}

		row.ID = 0
		row.AssessedLossYuan = assessed
		row.DeductibleApplied = deductible
		row.PayableYuan = payable
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusClaimPending

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("理赔报案单号已存在，请勿重复报案")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if expiredLocked {
		return invalid("保单已到期并锁定为已脱保，禁止出险报案")
	}
	return nil
}

func approveClaim(db *gorm.DB, claimID uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*InsureClaim, error) {
	if db == nil || claimID == 0 {
		return nil, invalid("理赔单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return nil, invalid("无法识别当前核赔人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	expiredLocked := false
	var updated InsureClaim
	err := db.Transaction(func(tx *gorm.DB) error {
		var claim InsureClaim
		if err := httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&claim, claimID).Error; err != nil {
			return err
		}
		if claim.Status != StatusClaimPending {
			return invalid("理赔单状态已变化，无法重复核赔")
		}
		if sameActor(approverID, claim.ReporterUserID, approver, claim.Reporter) {
			return invalid("核赔人与报案人必须为不同人员")
		}
		if !finite(claim.PayableYuan) || claim.PayableYuan <= 0 {
			return invalid("理赔应赔金额无效")
		}

		var policy InsurePolicy
		if err := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&policy, "id = ? AND plant_id = ?", claim.PolicyID, claim.PlantID).Error; err != nil {
			return err
		}
		if policy.StartAt != nil && policy.StartAt.After(now) {
			return invalid("关联保单尚未到达起保时间，禁止核赔扣减")
		}
		if policy.Status == StatusPolicyActive && policy.EndAt != nil && !policy.EndAt.After(now) {
			res := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", policy.ID, policy.PlantID, StatusPolicyActive).
				Update("status", StatusPolicyLapsed)
			if res.Error != nil {
				return res.Error
			}
			expiredLocked = true
			return nil
		}
		if policy.Status != StatusPolicyActive {
			return invalid("关联保单非有效在保状态，禁止核赔扣减")
		}

		res := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_yuan >= ?", claim.PolicyID, claim.PlantID, StatusPolicyActive, claim.PayableYuan).
			Update("remaining_yuan", gorm.Expr("ROUND(remaining_yuan - ?, 2)", claim.PayableYuan))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("保单剩余保额不足或状态已变化，禁止超保额核赔")
		}

		res = httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", claim.ID, claim.PlantID, StatusClaimPending).
			Updates(map[string]any{
				"status":           StatusClaimApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("理赔单核赔并发冲突，请刷新重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			First(&updated, claim.ID).Error
	})
	if err != nil {
		return nil, err
	}
	if expiredLocked {
		return nil, invalid("关联保单已到期脱保，禁止核赔扣减")
	}
	return &updated, nil
}

func createPayout(db *gorm.DB, plantIDs []uint, row *InsurePayout) error {
	if db == nil || row == nil {
		return invalid("打款回单参数无效")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.BankReceiptNo = strings.TrimSpace(row.BankReceiptNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ClaimID == 0 || row.BankReceiptNo == "" || row.Creator == "" {
		return invalid("理赔单、银行回单号及制单人不能为空")
	}
	if !finite(row.AmountYuan) {
		return invalid("打款金额必须大于 0")
	}
	amt := httputil.Round2(row.AmountYuan)
	if amt <= 0 {
		return invalid("打款金额必须大于 0")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var claim InsureClaim
		if err := httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&claim, "id = ? AND plant_id = ?", row.ClaimID, row.PlantID).Error; err != nil {
			return err
		}
		if claim.Status != StatusClaimApproved {
			return invalid("仅已核赔待打款的理赔单允许登记银行回单")
		}
		var pendingPayouts int64
		if err := httputil.ApplyPlantScope(tx.Model(&InsurePayout{}), "plant_id", plantIDs).
			Where("plant_id = ? AND claim_id = ? AND status = ?", claim.PlantID, claim.ID, StatusPayoutPending).
			Count(&pendingPayouts).Error; err != nil {
			return err
		}
		if pendingPayouts > 0 {
			return conflict("该理赔单已存在待复核的银行回单，请勿重复登记")
		}
		if math.Abs(amt-httputil.Round2(claim.PayableYuan)) > 0.01 {
			return invalid("回单金额必须与理赔核定应赔金额一致")
		}

		row.ID = 0
		row.AmountYuan = amt
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.VerifiedAt = nil
		row.Status = StatusPayoutPending

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("银行回单号已存在，禁止重复登记核销")
			}
			return err
		}
		return nil
	})
}

func verifyPayout(db *gorm.DB, payoutID uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) (*InsurePayout, error) {
	if db == nil || payoutID == 0 {
		return nil, invalid("回单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return nil, invalid("无法识别当前复核人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updated InsurePayout
	err := db.Transaction(func(tx *gorm.DB) error {
		var payout InsurePayout
		if err := httputil.ApplyPlantScope(tx.Model(&InsurePayout{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&payout, payoutID).Error; err != nil {
			return err
		}
		if payout.Status != StatusPayoutPending {
			return invalid("银行回单已核销或状态已变化")
		}
		if sameActor(reviewerID, payout.CreatorUserID, reviewer, payout.Creator) {
			return invalid("复核人与制单人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&InsurePayout{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", payout.ID, payout.PlantID, StatusPayoutPending).
			Updates(map[string]any{
				"status":           StatusPayoutVerified,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"verified_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("回单核销并发冲突，请刷新重试")
		}

		res = httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", payout.ClaimID, payout.PlantID, StatusClaimApproved).
			Update("status", StatusClaimPaid)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("关联理赔单状态已变化，无法完成核销")
		}

		return httputil.ApplyPlantScope(tx.Model(&InsurePayout{}), "plant_id", plantIDs).
			First(&updated, payout.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func createRenewal(db *gorm.DB, plantIDs []uint, row *PolicyRenewal, now time.Time) error {
	if db == nil || row == nil {
		return invalid("续保申请参数无效")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.NewPolicyNo = strings.TrimSpace(row.NewPolicyNo)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.OldPolicyID == 0 || row.NewPolicyNo == "" || row.Proposer == "" {
		return invalid("原保单、新保单号及发起人不能为空")
	}
	if !finite(row.NewCoverageYuan) || !finite(row.NewDeductibleYuan) {
		return invalid("新保单保额与免赔额必须为有效数值")
	}
	newCov := httputil.Round2(row.NewCoverageYuan)
	newDed := httputil.Round2(row.NewDeductibleYuan)
	if newCov <= 0 {
		return invalid("新保单保额必须大于 0")
	}
	if newDed < 0 || newDed >= newCov {
		return invalid("新保单免赔额必须大于等于 0 且小于新保额")
	}
	if row.NewEndAt == nil || !row.NewEndAt.After(now) {
		return invalid("新保单到期时间必须晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var oldPolicy InsurePolicy
		if err := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&oldPolicy, "id = ? AND plant_id = ?", row.OldPolicyID, row.PlantID).Error; err != nil {
			return err
		}
		if oldPolicy.Status != StatusPolicyActive && oldPolicy.Status != StatusPolicyLapsed {
			return invalid("仅有效在保或已脱保保单允许发起续保")
		}
		if strings.EqualFold(oldPolicy.PolicyNo, row.NewPolicyNo) {
			return invalid("新保单号不得与原保单号相同")
		}

		row.ID = 0
		row.NewCoverageYuan = newCov
		row.NewDeductibleYuan = newDed
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusRenewalPending

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("新保单号已存在，请勿重复发起续保")
			}
			return err
		}
		return nil
	})
}

func approveRenewal(db *gorm.DB, renewalID uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*PolicyRenewal, *InsurePolicy, error) {
	if db == nil || renewalID == 0 {
		return nil, nil, invalid("续保单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return nil, nil, invalid("无法识别当前审批人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updatedRenewal PolicyRenewal
	var newPolicy InsurePolicy
	err := db.Transaction(func(tx *gorm.DB) error {
		var rn PolicyRenewal
		if err := httputil.ApplyPlantScope(tx.Model(&PolicyRenewal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rn, renewalID).Error; err != nil {
			return err
		}
		if rn.Status != StatusRenewalPending {
			return invalid("续保单已审批或状态已变化")
		}
		if sameActor(approverID, rn.ProposerUserID, approver, rn.Proposer) {
			return invalid("审批人与发起人必须为不同人员")
		}
		if rn.NewEndAt == nil || !rn.NewEndAt.After(now) {
			return invalid("新保单到期时间已过，请重新发起续保")
		}

		var oldPolicy InsurePolicy
		if err := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&oldPolicy, "id = ? AND plant_id = ?", rn.OldPolicyID, rn.PlantID).Error; err != nil {
			return err
		}
		var pendingClaimCount int64
		if err := httputil.ApplyPlantScope(tx.Model(&InsureClaim{}), "plant_id", plantIDs).
			Where("plant_id = ? AND policy_id = ? AND status = ?", oldPolicy.PlantID, oldPolicy.ID, StatusClaimPending).
			Count(&pendingClaimCount).Error; err != nil {
			return err
		}
		if pendingClaimCount > 0 {
			return invalid("原保单仍存在未结待理赔案件，请先完成核赔后再执行续保归档")
		}

		res := httputil.ApplyPlantScope(tx.Model(&InsurePolicy{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND (status = ? OR status = ?)", rn.OldPolicyID, rn.PlantID, StatusPolicyActive, StatusPolicyLapsed).
			Update("status", StatusPolicyArchived)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("原保单状态已变化，无法完成续保归档")
		}

		startAt := now
		newPolicy = InsurePolicy{
			PlantID:        rn.PlantID,
			PolicyNo:       rn.NewPolicyNo,
			InsurerName:    oldPolicy.InsurerName,
			PolicyType:     oldPolicy.PolicyType,
			CoverageYuan:   httputil.Round2(rn.NewCoverageYuan),
			RemainingYuan:  httputil.Round2(rn.NewCoverageYuan),
			DeductibleYuan: httputil.Round2(rn.NewDeductibleYuan),
			StartAt:        &startAt,
			EndAt:          rn.NewEndAt,
			Status:         StatusPolicyActive,
		}
		if err := tx.Create(&newPolicy).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("新保单号已存在，续保切换失败")
			}
			return err
		}

		res = httputil.ApplyPlantScope(tx.Model(&PolicyRenewal{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rn.ID, rn.PlantID, StatusRenewalPending).
			Updates(map[string]any{
				"status":           StatusRenewalApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("续保单审批并发冲突，请刷新重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&PolicyRenewal{}), "plant_id", plantIDs).
			First(&updatedRenewal, rn.ID).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &updatedRenewal, &newPolicy, nil
}
