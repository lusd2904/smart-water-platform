package envdischarge

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	PollutantCOD = "COD"
	PollutantNH3 = "氨氮"
	PollutantTN  = "总氮"
	PollutantTP  = "总磷"

	QuotaStatusNormal    = "正常受控"
	QuotaStatusLocked    = "超标红牌锁排"
	QuotaStatusExhausted = "总量耗尽"

	RectifyStatusOpen   = "整改中"
	RectifyStatusClosed = "已验收闭环"

	UnlockStatusPending  = "待审批"
	UnlockStatusApproved = "已核准解锁"
	UnlockStatusRejected = "已驳回"

	MinQuotaYear = 2020
	MaxQuotaYear = 2100

	eps = 1e-9
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 自动迁移 T84-02 排污许可总量配额、排口监测核销、整改处置与复测解锁四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&PermitQuota{}, &DischargeSample{}, &RectifyOrder{}, &UnlockPermitReq{})
}

func validPollutant(p string) bool {
	switch strings.TrimSpace(p) {
	case PollutantCOD, PollutantNH3, PollutantTN, PollutantTP:
		return true
	default:
		return false
	}
}

func validYear(y int) bool {
	return y >= MinQuotaYear && y <= MaxQuotaYear
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id1, id2 uint, name1, name2 string) bool {
	if id1 == 0 || id2 == 0 || id1 == id2 {
		return true
	}
	a, b := strings.TrimSpace(name1), strings.TrimSpace(name2)
	if a == "" || b == "" {
		return true
	}
	return strings.EqualFold(a, b)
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

// CreateQuota 登记厂站排污许可证年度污染物总量配额台账。
func CreateQuota(db *gorm.DB, row *PermitQuota, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 {
		return invalid("所属厂站不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.PermitNo = strings.TrimSpace(row.PermitNo)
	row.Pollutant = strings.TrimSpace(row.Pollutant)
	if row.PermitNo == "" || utf8.RuneCountInString(row.PermitNo) > 64 {
		return invalid("排污许可证号不能为空且不超过64个字符")
	}
	if !validPollutant(row.Pollutant) {
		return invalid("污染物因子无效，仅支持 COD、氨氮、总氮或总磷")
	}
	if !validYear(row.Year) {
		return invalid("核定年度必须在 2020 至 2100 之间")
	}
	if !isFinite(row.LimitTon) || !isFinite(row.ConcLimitMgL) {
		return invalid("核定总量与浓度红线必须为有效数值")
	}
	limitTon := httputil.Round4(row.LimitTon)
	concLimit := httputil.Round4(row.ConcLimitMgL)
	if limitTon <= 0 {
		return invalid("年度核定总量经四位小数舍入后必须大于 0")
	}
	if concLimit <= 0 {
		return invalid("浓度排放红线经四位小数舍入后必须大于 0")
	}
	if row.ValidUntil == nil || row.ValidUntil.IsZero() {
		return invalid("排污许可证有效期截止时间不能为空")
	}
	vu := row.ValidUntil.UTC()

	row.ID = 0
	row.LimitTon = limitTon
	row.UsedTon = 0
	row.RemainingTon = limitTon
	row.ConcLimitMgL = concLimit
	row.Status = QuotaStatusNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0
	row.ValidUntil = &vu

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("排污许可证号已存在")
		}
		return err
	}
	return nil
}

// CreateSample 录入排口监测记录并执行总量原子核销或超标自动红牌锁排。
// 若实测浓度超过浓度红线，事务内必须持久化超标监测记录留证，不回滚，并原子置为超标红牌锁排及单调推进锁排基线。
func CreateSample(db *gorm.DB, row *DischargeSample, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站与排污配额均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.SampleNo = strings.TrimSpace(row.SampleNo)
	row.Sampler = strings.TrimSpace(row.Sampler)
	row.Remark = strings.TrimSpace(row.Remark)
	if row.SampleNo == "" || utf8.RuneCountInString(row.SampleNo) > 64 {
		return invalid("监测采样单号不能为空且不超过64个字符")
	}
	if row.SamplerUserID == 0 || row.Sampler == "" || utf8.RuneCountInString(row.Sampler) > 64 {
		return invalid("无法识别当前有效采样人身份或姓名超过64个字符")
	}
	if utf8.RuneCountInString(row.Remark) > 255 {
		return invalid("监测备注不能超过255个字符")
	}
	if !isFinite(row.FlowM3) || !isFinite(row.ConcMgL) {
		return invalid("排放流量与实测浓度必须为有效数值")
	}
	flowM3 := httputil.Round4(row.FlowM3)
	concMgL := httputil.Round4(row.ConcMgL)
	if flowM3 <= 0 {
		return invalid("排放流量经四位小数舍入后必须大于 0")
	}
	if concMgL <= 0 {
		return invalid("实测浓度经四位小数舍入后必须大于 0")
	}
	rawLoad := flowM3 * concMgL / 1e6
	if !isFinite(rawLoad) {
		return invalid("污染物排放负荷计算溢出")
	}
	loadTon := httputil.Round4(rawLoad)
	if loadTon <= 0 {
		return invalid("核算污染物负荷（吨）经四位小数舍入后必须大于 0")
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.SampledAt == nil || row.SampledAt.IsZero() {
		ts := now
		row.SampledAt = &ts
	} else {
		ts := row.SampledAt.UTC()
		if isFuture(&ts, now) {
			return invalid("监测采样时间不得晚于当前时间 1 分钟以上")
		}
		row.SampledAt = &ts
	}

	row.ID = 0
	row.FlowM3 = flowM3
	row.ConcMgL = concMgL
	row.LoadTon = loadTon

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var quota PermitQuota
		if err := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}

		exceeded := concMgL > quota.ConcLimitMgL+eps
		row.Exceeded = exceeded

		if exceeded {
			// 超标监测：必须先持久化超标证据记录，绝不因超标回滚丢失违法证据。
			if err := tx.Create(row).Error; err != nil {
				if isDuplicateErr(err) {
					return conflict("监测采样单号已存在")
				}
				return err
			}

			// 单调推进锁排基线，防倒退。
			lockID := row.ID
			if quota.LastLockID > lockID {
				lockID = quota.LastLockID
			}
			lockAt := row.SampledAt.UTC()
			if quota.LastLockAt != nil && lockAt.Before(quota.LastLockAt.UTC()) {
				lockAt = quota.LastLockAt.UTC()
			}

			// 超标记账红牌但严禁扣出负余额。
			deduct := loadTon
			if quota.RemainingTon+eps < deduct {
				deduct = quota.RemainingTon
			}
			if deduct < 0 {
				deduct = 0
			}
			newUsed := httputil.Round4(quota.UsedTon + deduct)
			newRemaining := httputil.Round4(quota.LimitTon - newUsed)
			if newRemaining <= eps {
				newRemaining = 0
				newUsed = quota.LimitTon
			}

			res := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND last_lock_id = ?", quota.ID, quota.PlantID, quota.LastLockID).
				Updates(map[string]any{
					"used_ton":            newUsed,
					"remaining_ton":       newRemaining,
					"status":              QuotaStatusLocked,
					"last_lock_id":        lockID,
					"last_lock_at":        &lockAt,
					"last_locker":         row.Sampler,
					"last_locker_user_id": row.SamplerUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("排污配额锁排状态更新冲突，请刷新后重试")
			}
			return nil
		}

		// 合规监测（常规排污核销或锁排后合规复测）：先校许可证有效期。
		if quota.ValidUntil == nil || now.After(quota.ValidUntil.UTC()) {
			return invalid("排污许可证已超过有效期，禁止常规放行核销")
		}

		if quota.Status == QuotaStatusExhausted {
			return invalid("年度污染物总量配额已耗尽，禁止继续排污核销")
		}

		if quota.Status == QuotaStatusLocked {
			// 锁排期间允许录入合规复测样品；若仍有余额则核销，若余额已归零则保持 0 余额不扣负。
			if quota.RemainingTon > eps && quota.RemainingTon+eps < loadTon {
				return invalid("年度污染物总量配额余额不足，无法完成本次排污核销")
			}
			if err := tx.Create(row).Error; err != nil {
				if isDuplicateErr(err) {
					return conflict("监测采样单号已存在")
				}
				return err
			}
			if quota.RemainingTon+eps >= loadTon {
				newUsed := httputil.Round4(quota.UsedTon + loadTon)
				newRemaining := httputil.Round4(quota.LimitTon - newUsed)
				if newRemaining <= eps {
					newRemaining = 0
					newUsed = quota.LimitTon
				}
				res := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ? AND status = ? AND remaining_ton + ? >= ?",
						quota.ID, quota.PlantID, QuotaStatusLocked, eps, loadTon).
					Updates(map[string]any{
						"used_ton":      newUsed,
						"remaining_ton": newRemaining,
					})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return conflict("排污配额核销并发冲突，请刷新后重试")
				}
			}
			return nil
		}

		// 正常受控配额常规核销：严格校验余额并原子更新（禁 MySQL UPDATE SET 多列相互引用）。
		if quota.Status != QuotaStatusNormal {
			return invalid("排污配额当前状态不允许常规排污核销")
		}
		if quota.RemainingTon+eps < loadTon {
			return invalid("年度污染物总量配额余额不足，禁止放行核销")
		}

		newUsed := httputil.Round4(quota.UsedTon + loadTon)
		newRemaining := httputil.Round4(quota.LimitTon - newUsed)
		newStatus := QuotaStatusNormal
		if newRemaining <= eps {
			newRemaining = 0
			newUsed = quota.LimitTon
			newStatus = QuotaStatusExhausted
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("监测采样单号已存在")
			}
			return err
		}

		res := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_ton + ? >= ?",
				quota.ID, quota.PlantID, QuotaStatusNormal, eps, loadTon).
			Updates(map[string]any{
				"used_ton":      newUsed,
				"remaining_ton": newRemaining,
				"status":        newStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("排污配额总量余额不足或状态已变化，请刷新后重试")
		}
		return nil
	})
}

// CreateRectify 发起超标整改与排口溯源处置单。
func CreateRectify(db *gorm.DB, row *RectifyOrder, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站与关联排污配额均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.OrderNo = strings.TrimSpace(row.OrderNo)
	row.RootCause = strings.TrimSpace(row.RootCause)
	row.ActionPlan = strings.TrimSpace(row.ActionPlan)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.OrderNo == "" || row.RootCause == "" || row.ActionPlan == "" {
		return invalid("整改单号、超标溯源原因与整改处置方案均不能为空")
	}
	if utf8.RuneCountInString(row.OrderNo) > 64 {
		return invalid("整改单号不能超过64个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前有效发起人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.Status = RectifyStatusOpen
	row.Verifier = ""
	row.VerifierUserID = 0
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var quota PermitQuota
		if err := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("整改处置单号已存在")
			}
			return err
		}
		return nil
	})
}

// VerifyRectify 异人双签验收闭环超标整改单，严禁同人自建自验。
func VerifyRectify(db *gorm.DB, id uint, plantIDs []uint, verifier string, verifierUserID uint, now time.Time) (*RectifyOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	verifier = strings.TrimSpace(verifier)
	if verifierUserID == 0 || verifier == "" || utf8.RuneCountInString(verifier) > 64 {
		return nil, invalid("无法识别当前有效验收人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var out RectifyOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var order RectifyOrder
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status != RectifyStatusOpen {
			return invalid("仅整改中状态的处置单允许验收闭环")
		}
		if sameActor(verifierUserID, order.CreatorUserID, verifier, order.Creator) {
			return invalid("整改验收人与发起人必须为不同人员，禁止同人自建自验")
		}
		ts := now
		res := httputil.ApplyPlantScope(tx.Model(&RectifyOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, RectifyStatusOpen).
			Updates(map[string]any{
				"status":           RectifyStatusClosed,
				"verifier":         verifier,
				"verifier_user_id": verifierUserID,
				"verified_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("整改处置单状态已变化，请刷新后重试")
		}
		order.Status = RectifyStatusClosed
		order.Verifier = verifier
		order.VerifierUserID = verifierUserID
		order.VerifiedAt = &ts
		out = order
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateUnlock 提交排口复测解锁恢复排污申请单。
// 仅当 PermitQuota 处于超标红牌锁排且同配额不存在待审批解锁申请时允许提交。
func CreateUnlock(db *gorm.DB, row *UnlockPermitReq, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站与关联排污配额均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.Creator = strings.TrimSpace(row.Creator)
	row.Remark = strings.TrimSpace(row.Remark)
	if row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("解锁申请单号不能为空且不超过64个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前有效申请人身份或姓名超过64个字符")
	}
	if utf8.RuneCountInString(row.Remark) > 255 {
		return invalid("解锁申请备注不能超过255个字符")
	}

	row.ID = 0
	row.Status = UnlockStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PermitQuota -> DischargeSample -> UnlockPermitReq
		var quota PermitQuota
		if err := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}
		if quota.Status != QuotaStatusLocked {
			return invalid("仅超标红牌锁排状态的排污配额允许提交解锁申请")
		}

		if row.RetestSampleID > 0 {
			var sample DischargeSample
			if err := httputil.ApplyPlantScope(tx.Model(&DischargeSample{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&sample, "id = ? AND plant_id = ? AND quota_id = ?", row.RetestSampleID, row.PlantID, row.QuotaID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return invalid("关联复测监测记录不存在或不属于该厂站配额")
				}
				return err
			}
			if sample.Exceeded {
				return invalid("关联复测监测记录浓度超标，禁止用于解锁申请")
			}
			if quota.LastLockID > 0 && sample.ID <= quota.LastLockID {
				return invalid("关联复测监测记录早于最近一次锁排基线，禁止用于解锁申请")
			}
			if quota.LastLockAt != nil && (sample.SampledAt == nil || !sample.SampledAt.UTC().After(quota.LastLockAt.UTC())) {
				return invalid("关联复测监测时间未晚于最近一次锁排时间，禁止用于解锁申请")
			}
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND quota_id = ? AND status = ?", row.PlantID, row.QuotaID, UnlockStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该排污配额已存在待审批的解锁申请单，请勿重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("解锁申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveUnlock 核准排口复测解锁申请并恢复排污配额状态。
// 事务内严格按 PermitQuota -> RectifyOrder -> DischargeSample -> UnlockPermitReq 锁序校验四重硬门禁。
func ApproveUnlock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) (*UnlockPermitReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前有效审批人身份或姓名超过64个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外无锁定位目标申请所属配额，确保事务内首条 SQL 即为 FOR UPDATE 当前读并严格遵循统一加锁顺序。
	var meta struct {
		ID             uint
		PlantID        uint
		QuotaID        uint
		RetestSampleID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
		Select("id, plant_id, quota_id, retest_sample_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out UnlockPermitReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁定 PermitQuota
		var quota PermitQuota
		if err := httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", meta.QuotaID, meta.PlantID).Error; err != nil {
			return err
		}
		if quota.Status != QuotaStatusLocked || quota.LastLockID == 0 || quota.LastLockAt == nil {
			return invalid("关联排污配额当前非超标红牌锁排状态或缺少锁排基线，禁止核准解锁")
		}
		if quota.ValidUntil == nil || now.After(*quota.ValidUntil) {
			return invalid("排污许可证已超过有效期，禁止核准解锁恢复排污")
		}
		lastLockAt := quota.LastLockAt.UTC()

		// 2. 锁定 RectifyOrder：无任何整改中记录，且至少有一条锁排后已验收闭环整改单。
		var rectifies []RectifyOrder
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND quota_id = ?", quota.PlantID, quota.ID).
			Find(&rectifies).Error; err != nil {
			return err
		}
		hasPostLockClosed := false
		for _, r := range rectifies {
			if r.Status == RectifyStatusOpen {
				return invalid("该排污配额仍存在未闭环的整改中处置单，禁止核准解锁")
			}
			if r.Status == RectifyStatusClosed && r.VerifiedAt != nil && r.VerifiedAt.UTC().After(lastLockAt) {
				hasPostLockClosed = true
			}
		}
		if !hasPostLockClosed {
			return invalid("缺少最近一次锁排后已验收闭环的整改处置单，禁止核准解锁")
		}

		// 3. 锁定并查验最新一条 DischargeSample（及显式指定的关联复测样品），堵死复测合格后再次超标凭旧单解锁。
		var latest DischargeSample
		if err := httputil.ApplyPlantScope(tx.Model(&DischargeSample{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND quota_id = ?", quota.PlantID, quota.ID).
			Order("sampled_at DESC, id DESC").
			First(&latest).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少锁排后合规复测监测记录，禁止核准解锁")
			}
			return err
		}
		maxSampleAt := now.Add(time.Minute)
		if latest.Exceeded ||
			latest.ID <= quota.LastLockID ||
			latest.SampledAt == nil ||
			!latest.SampledAt.UTC().After(lastLockAt) ||
			latest.SampledAt.UTC().After(maxSampleAt) {
			return invalid("最新监测记录未满足锁排后合规复测门禁（可能再次超标或早于锁排基线），禁止核准解锁")
		}

		var retestSample DischargeSample
		hasExplicitRetest := false
		if meta.RetestSampleID > 0 && meta.RetestSampleID != latest.ID {
			if err := httputil.ApplyPlantScope(tx.Model(&DischargeSample{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&retestSample, "id = ? AND plant_id = ? AND quota_id = ?", meta.RetestSampleID, quota.PlantID, quota.ID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return invalid("解锁申请单关联的复测记录不存在或不属于该厂站配额")
				}
				return err
			}
			hasExplicitRetest = true
		}

		// 4. 锁定 UnlockPermitReq
		var req UnlockPermitReq
		if err := httputil.ApplyPlantScope(tx.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND quota_id = ?", meta.ID, quota.PlantID, quota.ID).Error; err != nil {
			return err
		}
		if req.PlantID != quota.PlantID || req.QuotaID != quota.ID || req.RetestSampleID != meta.RetestSampleID {
			return conflict("解锁申请单归属配额或关联复测记录已变化，请刷新后重试")
		}
		if req.Status != UnlockStatusPending {
			return invalid("解锁申请单当前状态不可审批")
		}
		if req.RetestSampleID > 0 && req.RetestSampleID <= quota.LastLockID {
			return invalid("解锁申请单关联的复测记录早于最新锁排基线，请重新提交解锁申请")
		}
		if hasExplicitRetest {
			if retestSample.Exceeded ||
				retestSample.ID <= quota.LastLockID ||
				retestSample.SampledAt == nil ||
				!retestSample.SampledAt.UTC().After(lastLockAt) ||
				retestSample.SampledAt.UTC().After(maxSampleAt) {
				return invalid("解锁申请单关联的复测记录未满足锁排后合规复测门禁")
			}
		}

		// 严格三方异人双签：审批人不得等同于申请发起人、锁排记录人、最新合规复测采样人及显式关联复测采样人。
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("解锁审批人与申请发起人必须为不同人员")
		}
		if sameActor(approverUserID, quota.LastLockerUserID, approver, quota.LastLocker) {
			return invalid("解锁审批人与锁排记录人必须为不同人员")
		}
		if sameActor(approverUserID, latest.SamplerUserID, approver, latest.Sampler) {
			return invalid("解锁审批人与最新合规复测采样人必须为不同人员")
		}
		if hasExplicitRetest && sameActor(approverUserID, retestSample.SamplerUserID, approver, retestSample.Sampler) {
			return invalid("解锁审批人与关联复测采样人必须为不同人员")
		}

		retestID := req.RetestSampleID
		if retestID == 0 {
			retestID = latest.ID
		}
		ts := now
		res := httputil.ApplyPlantScope(tx.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND quota_id = ? AND status = ?",
				req.ID, quota.PlantID, quota.ID, UnlockStatusPending).
			Updates(map[string]any{
				"status":           UnlockStatusApproved,
				"retest_sample_id": retestID,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解锁申请单状态已变化，请刷新后重试")
		}

		restoredStatus := QuotaStatusNormal
		if quota.RemainingTon <= eps {
			restoredStatus = QuotaStatusExhausted
		}
		res = httputil.ApplyPlantScope(tx.Model(&PermitQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?",
				quota.ID, quota.PlantID, QuotaStatusLocked, quota.LastLockID).
			Update("status", restoredStatus)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("排污配额状态已变化，无法恢复受控状态")
		}

		req.Status = UnlockStatusApproved
		req.RetestSampleID = retestID
		req.Approver = approver
		req.ApproverUserID = approverUserID
		req.ApprovedAt = &ts
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectUnlock 异人双签驳回排口复测解锁申请，配额保持超标红牌锁排状态。
func RejectUnlock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, remark string, now time.Time) (*UnlockPermitReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	remark = strings.TrimSpace(remark)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前有效审批人身份或姓名超过64个字符")
	}
	if utf8.RuneCountInString(remark) > 255 {
		return nil, invalid("驳回备注不能超过255个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var out UnlockPermitReq
	err := db.Transaction(func(tx *gorm.DB) error {
		var req UnlockPermitReq
		if err := httputil.ApplyPlantScope(tx.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ?", id).Error; err != nil {
			return err
		}
		if req.Status != UnlockStatusPending {
			return invalid("仅待审批状态的解锁申请单允许驳回")
		}
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("驳回审批人与申请发起人必须为不同人员")
		}

		ts := now
		updates := map[string]any{
			"status":           UnlockStatusRejected,
			"approver":         approver,
			"approver_user_id": approverUserID,
			"approved_at":      &ts,
		}
		if remark != "" {
			updates["remark"] = remark
		}
		res := httputil.ApplyPlantScope(tx.Model(&UnlockPermitReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnlockStatusPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解锁申请单状态已变化，请刷新后重试")
		}

		req.Status = UnlockStatusRejected
		req.Approver = approver
		req.ApproverUserID = approverUserID
		req.ApprovedAt = &ts
		if remark != "" {
			req.Remark = remark
		}
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
