package canalquota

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
	// 干支渠定额管控状态。
	QuotaStatusNormal    = "正常配水"
	QuotaStatusRedLocked = "超流红牌锁闸"
	QuotaStatusExhausted = "定额耗尽"

	// 超流红牌解闸审批单状态。
	UnlockStatusPending  = "待审批"
	UnlockStatusApproved = "已核准解闸"
	UnlockStatusRejected = "已驳回"

	// 节水回购补贴单状态。
	RebateStatusPending  = "待审批"
	RebateStatusPaid     = "已核销发放"
	RebateStatusRejected = "已驳回"

	// 业务数值安全边界（防浮点溢出与精度丢失）。
	MinYear           = 2020
	MaxYear           = 2100
	MaxQuotaWanM3     = 1e8  // 单渠段年度定额/单次水量上限（万m³）
	MaxFlowLimitM3s   = 1e6  // 渠首设计/实测流量上限（m³/s）
	MaxUnitYuanPerWan = 1e8  // 节水回购单价上限（元/万m³）
	MaxRebateYuan     = 1e12 // 单笔节水回购补贴金额上限（元）
	floatEps          = 1e-9

	maxCodeRunes = 64
	maxNameRunes = 128
	maxNoteRunes = 255
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// writeMu 配合严格全局行锁序（CanalQuota -> GateReleaseLog -> GateUnlockReq -> SavingRebateOrder）防死锁与 SQLite 写锁竞争。
var writeMu sync.Mutex

// EnsureSchema 自动迁移 T86-03 数字灌区用水定额核销、超流红牌锁闸与节水回购补贴四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&CanalQuota{}, &GateReleaseLog{}, &GateUnlockReq{}, &SavingRebateOrder{})
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && t.After(now.Add(time.Minute))
}

func normalizeNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func validYear(y int) bool {
	return y >= MinYear && y <= MaxYear
}

func sameActor(idA, idB uint, nameA, nameB string) bool {
	if idA == 0 || idB == 0 {
		return true
	}
	if idA == idB {
		return true
	}
	a, b := strings.TrimSpace(nameA), strings.TrimSpace(nameB)
	if a == "" {
		return true
	}
	return b != "" && strings.EqualFold(a, b)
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
		strings.Contains(s, "duplicate key") ||
		strings.Contains(s, "duplicated key") ||
		strings.Contains(s, "error 1062")
}

func roundPositiveVolume(v float64, label string) (float64, error) {
	if !isFinite(v) || v <= 0 {
		return 0, invalid(label + "必须为大于 0 的有效数值")
	}
	if v > MaxQuotaWanM3 {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round4(v)
	if !isFinite(r) || r <= 0 {
		return 0, invalid(label + "保留四位小数后必须大于 0")
	}
	if r > MaxQuotaWanM3 {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

func roundPositiveFlow(v float64, label string) (float64, error) {
	if !isFinite(v) || v <= 0 {
		return 0, invalid(label + "必须为大于 0 的有效数值")
	}
	if v > MaxFlowLimitM3s {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round4(v)
	if !isFinite(r) || r <= 0 {
		return 0, invalid(label + "保留四位小数后必须大于 0")
	}
	if r > MaxFlowLimitM3s {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

func roundPositiveYuan(v float64, maxVal float64, label string) (float64, error) {
	if !isFinite(v) || v <= 0 {
		return 0, invalid(label + "必须为大于 0 的有效数值")
	}
	if v > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round2(v)
	if !isFinite(r) || r <= 0 {
		return 0, invalid(label + "保留两位小数后必须大于 0")
	}
	if r > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

func calcRebateYuan(savedWanM3, unitYuanPerWan float64) (float64, float64, float64, error) {
	saved, err := roundPositiveVolume(savedWanM3, "节水回购水量")
	if err != nil {
		return 0, 0, 0, err
	}
	unit, err := roundPositiveYuan(unitYuanPerWan, MaxUnitYuanPerWan, "节水补贴单价")
	if err != nil {
		return 0, 0, 0, err
	}
	rawProduct := saved * unit
	if math.IsInf(rawProduct, 0) || math.IsNaN(rawProduct) {
		return 0, 0, 0, invalid("节水回购补贴金额计算溢出，请核对水量与单价")
	}
	if rawProduct > MaxRebateYuan {
		return 0, 0, 0, invalid("节水回购补贴金额超出单笔合理上限")
	}
	rebate := httputil.Round2(rawProduct)
	if !isFinite(rebate) || rebate <= 0 {
		return 0, 0, 0, invalid("节水回购补贴金额保留两位小数后必须大于 0")
	}
	if rebate > MaxRebateYuan {
		return 0, 0, 0, invalid("节水回购补贴金额超出单笔合理上限")
	}
	return saved, unit, rebate, nil
}

// CreateQuota 登记灌区干支渠年度农业配水定额台账，服务端强制初始化余额与正常配水状态。
func CreateQuota(db *gorm.DB, row *CanalQuota, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("定额台账参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	if row.PlantID == 0 {
		return invalid("所属厂站/灌区不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.CanalCode = strings.TrimSpace(row.CanalCode)
	row.CanalName = strings.TrimSpace(row.CanalName)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.CanalCode == "" || utf8.RuneCountInString(row.CanalCode) > maxCodeRunes {
		return invalid("干支渠编码不能为空且长度不得超过 64 个字符")
	}
	if row.CanalName == "" || utf8.RuneCountInString(row.CanalName) > maxNameRunes {
		return invalid("干支渠名称不能为空且长度不得超过 128 个字符")
	}
	if !validYear(row.Year) {
		return invalid("配水年度必须在 2020 至 2100 之间")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxCodeRunes {
		return invalid("无法识别当前建档人有效身份")
	}
	annual, err := roundPositiveVolume(row.AnnualQuotaWanM3, "年度农业配水定额")
	if err != nil {
		return err
	}
	maxFlow, err := roundPositiveFlow(row.MaxFlowM3s, "渠首最大安全过流流量")
	if err != nil {
		return err
	}

	row.ID = 0
	row.AnnualQuotaWanM3 = annual
	row.UsedWanM3 = 0
	row.RemainingWanM3 = annual
	row.MaxFlowM3s = maxFlow
	row.Status = QuotaStatusNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("干支渠编码已存在")
		}
		return err
	}
	return nil
}

// CreateRelease 登记渠首开闸放水并执行超流红牌锁闸或定额原子核销。
// 统一全局锁序：CanalQuota -> GateReleaseLog。
// 1) 服务端自动判定 over_flow = flow_m3s > quota.MaxFlowM3s；
// 2) 若 over_flow == true：持久化放水异常记录不回滚，原子置渠段为超流红牌锁闸并单调推进锁闸基线（绝不将剩余定额扣成负数）；
// 3) 若正常放水：拦截超流红牌锁闸与定额耗尽渠段，校验 remaining_wan_m3 + 1e-9 >= volume_wan_m3，Go 端 Round4 算出字面量原子更新并校验 RowsAffected == 1。
func CreateRelease(db *gorm.DB, row *GateReleaseLog, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("开闸放水参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站/灌区与干支渠定额台账均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReleaseNo = strings.TrimSpace(row.ReleaseNo)
	row.Remark = strings.TrimSpace(row.Remark)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.ReleaseNo == "" || utf8.RuneCountInString(row.ReleaseNo) > maxCodeRunes {
		return invalid("开闸放水单号不能为空且长度不得超过 64 个字符")
	}
	if utf8.RuneCountInString(row.Remark) > maxNoteRunes {
		return invalid("放水说明长度不得超过 255 个字符")
	}
	if row.OperatorUserID == 0 || row.Operator == "" || utf8.RuneCountInString(row.Operator) > maxCodeRunes {
		return invalid("无法识别当前开闸放水经办人有效身份")
	}
	flow, err := roundPositiveFlow(row.FlowM3s, "实测开闸流量")
	if err != nil {
		return err
	}
	vol, err := roundPositiveVolume(row.VolumeWanM3, "本次核销放水量")
	if err != nil {
		return err
	}

	nowUTC := normalizeNow(now)
	if row.ReleasedAt == nil || row.ReleasedAt.IsZero() {
		ts := nowUTC
		row.ReleasedAt = &ts
	} else {
		ts := row.ReleasedAt.UTC()
		if isFuture(&ts, nowUTC) {
			return invalid("开闸放水时间不得晚于当前时间")
		}
		row.ReleasedAt = &ts
	}

	row.ID = 0
	row.FlowM3s = flow
	row.VolumeWanM3 = vol

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 事务内首条 SQL 锁 CanalQuota（全局锁序：CanalQuota -> GateReleaseLog）。
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}

		row.OverFlow = flow > quota.MaxFlowM3s
		if row.OverFlow {
			// 超流红牌触发：持久化放水异常记录不回滚，绝不扣减剩余定额至负数。
			if err := tx.Create(row).Error; err != nil {
				if isDuplicateErr(err) {
					return conflict("开闸放水单号已存在")
				}
				return err
			}

			nextLockID := row.ID
			if quota.LastLockID > nextLockID {
				nextLockID = quota.LastLockID
			}
			nextLockAt := row.ReleasedAt.UTC()
			if quota.LastLockAt != nil && !quota.LastLockAt.IsZero() && quota.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = quota.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ?", quota.ID, quota.PlantID).
				Updates(map[string]any{
					"status":              QuotaStatusRedLocked,
					"last_lock_id":        nextLockID,
					"last_lock_at":        &nextLockAt,
					"last_locker":         row.Operator,
					"last_locker_user_id": row.OperatorUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("干支渠超流红牌锁闸状态更新冲突，请刷新后重试")
			}
			return nil
		}

		// 正常放水：严格拦截超流红牌锁闸与定额耗尽渠段。
		if quota.Status == QuotaStatusRedLocked {
			return invalid("该干支渠处于超流红牌锁闸状态，禁止正常放水，请先复检审批解闸")
		}
		if quota.Status == QuotaStatusExhausted {
			return invalid("该干支渠年度农业用水定额已耗尽，禁止继续放水")
		}
		if quota.Status != QuotaStatusNormal {
			return invalid("该干支渠当前状态不允许正常放水")
		}
		if quota.RemainingWanM3+floatEps < vol {
			return conflict("干支渠剩余年度用水定额不足，禁止超定额放水")
		}

		newUsed := httputil.Round4(quota.UsedWanM3 + vol)
		newRemaining := httputil.Round4(quota.RemainingWanM3 - vol)
		if !isFinite(newUsed) || !isFinite(newRemaining) || newRemaining < -floatEps {
			return conflict("放水核销后剩余定额异常或为负数，已拦截超定额放水")
		}
		if newRemaining <= floatEps {
			newRemaining = 0
		}
		newStatus := QuotaStatusNormal
		if newRemaining == 0 {
			newStatus = QuotaStatusExhausted
		}

		// 明确字面量条件原子更新（禁 MySQL UPDATE SET 多列相互引用），校验 RowsAffected == 1。
		res := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND used_wan_m3 = ? AND remaining_wan_m3 = ?",
				quota.ID, quota.PlantID, QuotaStatusNormal, quota.UsedWanM3, quota.RemainingWanM3).
			Updates(map[string]any{
				"used_wan_m3":      newUsed,
				"remaining_wan_m3": newRemaining,
				"status":           newStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("干支渠用水定额发生并发变更，本次放水核销已回滚")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("开闸放水单号已存在")
			}
			return err
		}
		return nil
	})
}

// CreateUnlockReq 提交超流红牌安全复检解闸审批单。
// 仅超流红牌锁闸状态渠段允许提交，且拦截同 quota_id 重复待审批解闸单。
func CreateUnlockReq(db *gorm.DB, row *GateUnlockReq, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("解闸审批参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站/灌区与干支渠定额台账均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.CheckNote = strings.TrimSpace(row.CheckNote)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > maxCodeRunes {
		return invalid("解闸审批单号不能为空且长度不得超过 64 个字符")
	}
	if row.CheckNote == "" || utf8.RuneCountInString(row.CheckNote) > maxNoteRunes {
		return invalid("安全复检说明不能为空且长度不得超过 255 个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxCodeRunes {
		return invalid("无法识别当前解闸申请人有效身份")
	}

	row.ID = 0
	row.Status = UnlockStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 事务内首条 SQL 锁 CanalQuota（全局锁序：CanalQuota -> GateUnlockReq）。
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}
		if quota.Status != QuotaStatusRedLocked {
			return invalid("仅超流红牌锁闸状态的干支渠允许提交安全复检解闸申请")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&GateUnlockReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND quota_id = ? AND status = ?", row.PlantID, row.QuotaID, UnlockStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该干支渠已存在待审批的解闸申请单，请勿重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("解闸审批单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveUnlockReq 执行超流红牌解闸严格三方异人双签核准。
// 事务外先读取 QuotaID/PlantID，事务内首条 SQL 锁 CanalQuota，严格遵循 CanalQuota -> GateUnlockReq 锁序。
// 审批人既不同于申请人 Creator 也不同于红牌触发人 LastLocker；恢复渠段为正常配水（若余额已归零则定额耗尽）。
func ApproveUnlockReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, note string, now time.Time) (*GateUnlockReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解闸审批单编号无效")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxCodeRunes {
		return nil, invalid("无法识别当前有效审批人身份")
	}
	if utf8.RuneCountInString(note) > maxNoteRunes {
		return nil, invalid("审批意见长度不得超过 255 个字符")
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查置于事务外，确保事务内首条 SQL 即按全局锁序锁定 CanalQuota。
	var peek GateUnlockReq
	if err := httputil.ApplyPlantScope(db.Model(&GateUnlockReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "quota_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated GateUnlockReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁 CanalQuota
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", peek.QuotaID, peek.PlantID).Error; err != nil {
			return err
		}

		// 2. 锁 GateUnlockReq
		var req GateUnlockReq
		if err := httputil.ApplyPlantScope(tx.Model(&GateUnlockReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND quota_id = ?", peek.ID, peek.PlantID, peek.QuotaID).Error; err != nil {
			return err
		}
		if req.Status != UnlockStatusPending {
			return conflict("解闸审批单当前状态不可核准，无法重复审批")
		}
		if quota.Status != QuotaStatusRedLocked {
			return invalid("关联干支渠当前非超流红牌锁闸状态，无需核准解闸")
		}

		// 严格三方异人双签校验（审批人 != 申请人 && 审批人 != 红牌锁闸触发人）。
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("解闸审批人与解闸申请人必须为不同人员")
		}
		if sameActor(approverUserID, quota.LastLockerUserID, approver, quota.LastLocker) {
			return invalid("解闸审批人与超流红牌锁闸触发人必须为不同人员")
		}

		nextQuotaStatus := QuotaStatusNormal
		if quota.RemainingWanM3 <= floatEps {
			nextQuotaStatus = QuotaStatusExhausted
		}

		resQuota := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", quota.ID, quota.PlantID, QuotaStatusRedLocked).
			Update("status", nextQuotaStatus)
		if resQuota.Error != nil {
			return resQuota.Error
		}
		if resQuota.RowsAffected != 1 {
			return conflict("干支渠锁闸状态已发生并发变化，解闸操作已回滚")
		}

		updates := map[string]any{
			"status":           UnlockStatusApproved,
			"approver":         approver,
			"approver_user_id": approverUserID,
			"approved_at":      &ts,
		}
		if note != "" {
			updates["review_note"] = note
			req.ReviewNote = note
		}
		resReq := httputil.ApplyPlantScope(tx.Model(&GateUnlockReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnlockStatusPending).
			Updates(updates)
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("解闸审批单状态已发生并发变化，请刷新后重试")
		}

		req.Status = UnlockStatusApproved
		req.Approver = approver
		req.ApproverUserID = approverUserID
		req.ApprovedAt = &ts
		updated = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectUnlockReq 异人驳回待审批的超流红牌解闸申请单，校验 RowsAffected == 1。
func RejectUnlockReq(db *gorm.DB, id uint, plantIDs []uint, actor string, actorUserID uint, note string, now time.Time) (*GateUnlockReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解闸审批单编号无效")
	}
	actor = strings.TrimSpace(actor)
	note = strings.TrimSpace(note)
	if actorUserID == 0 || actor == "" || utf8.RuneCountInString(actor) > maxCodeRunes {
		return nil, invalid("无法识别当前有效操作人身份")
	}
	if utf8.RuneCountInString(note) > maxNoteRunes {
		return nil, invalid("驳回原因长度不得超过 255 个字符")
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek GateUnlockReq
	if err := httputil.ApplyPlantScope(db.Model(&GateUnlockReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "quota_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated GateUnlockReq
	err := db.Transaction(func(tx *gorm.DB) error {
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", peek.QuotaID, peek.PlantID).Error; err != nil {
			return err
		}

		var req GateUnlockReq
		if err := httputil.ApplyPlantScope(tx.Model(&GateUnlockReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND quota_id = ?", peek.ID, peek.PlantID, peek.QuotaID).Error; err != nil {
			return err
		}
		if req.Status != UnlockStatusPending {
			return invalid("仅待审批状态的解闸审批单允许驳回")
		}
		if sameActor(actorUserID, req.CreatorUserID, actor, req.Creator) {
			return invalid("解闸驳回操作人与解闸申请人必须为不同人员")
		}

		updates := map[string]any{
			"status":           UnlockStatusRejected,
			"approver":         actor,
			"approver_user_id": actorUserID,
			"approved_at":      &ts,
		}
		if note != "" {
			updates["review_note"] = note
			req.ReviewNote = note
		}
		res := httputil.ApplyPlantScope(tx.Model(&GateUnlockReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnlockStatusPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解闸审批单状态已发生并发变化，请刷新后重试")
		}

		req.Status = UnlockStatusRejected
		req.Approver = actor
		req.ApproverUserID = actorUserID
		req.ApprovedAt = &ts
		updated = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateRebateOrder 提交灌区节水精准补贴/水权回购奖励核销单。
// 仅非超流红牌锁闸渠段允许提交，拦截同 quota_id 重复待审批补贴单，服务端精确校验舍入与乘法防溢出。
func CreateRebateOrder(db *gorm.DB, row *SavingRebateOrder, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("节水回购补贴参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	if row.PlantID == 0 || row.QuotaID == 0 {
		return invalid("所属厂站/灌区与干支渠定额台账均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.RebateNo = strings.TrimSpace(row.RebateNo)
	row.BankVoucher = strings.TrimSpace(row.BankVoucher)
	row.Remark = strings.TrimSpace(row.Remark)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.RebateNo == "" || utf8.RuneCountInString(row.RebateNo) > maxCodeRunes {
		return invalid("补贴单号不能为空且长度不得超过 64 个字符")
	}
	if row.BankVoucher == "" || utf8.RuneCountInString(row.BankVoucher) > maxCodeRunes {
		return invalid("银行凭证号不能为空且长度不得超过 64 个字符")
	}
	if utf8.RuneCountInString(row.Remark) > maxNoteRunes {
		return invalid("补贴备注长度不得超过 255 个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxCodeRunes {
		return invalid("无法识别当前补贴申请人有效身份")
	}

	saved, unit, rebateYuan, err := calcRebateYuan(row.SavedWanM3, row.UnitYuanPerWan)
	if err != nil {
		return err
	}

	row.ID = 0
	row.SavedWanM3 = saved
	row.UnitYuanPerWan = unit
	row.RebateYuan = rebateYuan
	row.Status = RebateStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 事务内首条 SQL 锁 CanalQuota（全局锁序：CanalQuota -> SavingRebateOrder）。
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", row.QuotaID, row.PlantID).Error; err != nil {
			return err
		}
		if quota.Status == QuotaStatusRedLocked {
			return invalid("超流红牌锁闸状态下的干支渠禁止提交节水回购补贴申请")
		}
		if quota.RemainingWanM3+floatEps < saved {
			return conflict("干支渠剩余可回购节余水量不足，无法提交补贴申请")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND quota_id = ? AND status = ?", row.PlantID, row.QuotaID, RebateStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该干支渠已存在待审批的节水回购补贴单，请勿重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("补贴单号或银行凭证号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveRebateOrder 执行节水回购补贴异人双签核销发放。
// 事务外先读取 QuotaID/PlantID，事务内首条 SQL 锁 CanalQuota（全局锁序 CanalQuota -> SavingRebateOrder）：
// 1) 拦截超流红牌锁闸渠段；
// 2) 严格异人双签（审批人 != 申请人 Creator）；
// 3) 二次行锁校验 quota.RemainingWanM3 + 1e-9 >= saved_wan_m3，原子扣减 remaining_wan_m3 防反复套补（归零置定额耗尽）；
// 4) 原子置补贴单为已核销发放，双方更新均校验 RowsAffected == 1。
func ApproveRebateOrder(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, note string, now time.Time) (*SavingRebateOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("补贴单编号无效")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxCodeRunes {
		return nil, invalid("无法识别当前有效审批人身份")
	}
	if utf8.RuneCountInString(note) > maxNoteRunes {
		return nil, invalid("审批意见长度不得超过 255 个字符")
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查置于事务外，确保事务内首条 SQL 锁定 CanalQuota。
	var peek SavingRebateOrder
	if err := httputil.ApplyPlantScope(db.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "quota_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated SavingRebateOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁 CanalQuota
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", peek.QuotaID, peek.PlantID).Error; err != nil {
			return err
		}

		// 2. 锁 SavingRebateOrder
		var order SavingRebateOrder
		if err := httputil.ApplyPlantScope(tx.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ? AND quota_id = ?", peek.ID, peek.PlantID, peek.QuotaID).Error; err != nil {
			return err
		}
		if order.Status != RebateStatusPending {
			return conflict("节水回购补贴单状态已变化，无法重复核销发放")
		}
		if quota.Status == QuotaStatusRedLocked {
			return invalid("关联干支渠处于超流红牌锁闸状态，禁止核销发放节水回购补贴")
		}
		if sameActor(approverUserID, order.CreatorUserID, approver, order.Creator) {
			return invalid("补贴核销审批人与申请人必须为不同人员")
		}

		saved, _, rebateYuan, calcErr := calcRebateYuan(order.SavedWanM3, order.UnitYuanPerWan)
		if calcErr != nil {
			return calcErr
		}
		if quota.RemainingWanM3+floatEps < saved {
			return conflict("干支渠剩余可回购水量不足，已拦截超额或重复套补")
		}

		newRemaining := httputil.Round4(quota.RemainingWanM3 - saved)
		if !isFinite(newRemaining) || newRemaining < -floatEps {
			return conflict("核销后干支渠剩余水量异常或为负数，已拦截超额核销")
		}
		if newRemaining <= floatEps {
			newRemaining = 0
		}
		newStatus := quota.Status
		if newRemaining == 0 {
			newStatus = QuotaStatusExhausted
		}

		resQuota := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ? AND remaining_wan_m3 = ?",
				quota.ID, quota.PlantID, QuotaStatusRedLocked, quota.RemainingWanM3).
			Updates(map[string]any{
				"remaining_wan_m3": newRemaining,
				"status":           newStatus,
			})
		if resQuota.Error != nil {
			return resQuota.Error
		}
		if resQuota.RowsAffected != 1 {
			return conflict("干支渠剩余可回购水量发生并发变更，补贴核销已回滚")
		}

		updates := map[string]any{
			"status":           RebateStatusPaid,
			"rebate_yuan":      rebateYuan,
			"approver":         approver,
			"approver_user_id": approverUserID,
			"approved_at":      &ts,
		}
		if note != "" {
			updates["review_note"] = note
			order.ReviewNote = note
		}
		resOrder := httputil.ApplyPlantScope(tx.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, RebateStatusPending).
			Updates(updates)
		if resOrder.Error != nil {
			return resOrder.Error
		}
		if resOrder.RowsAffected != 1 {
			return conflict("节水回购补贴单状态已发生并发变化，请刷新后重试")
		}

		order.Status = RebateStatusPaid
		order.RebateYuan = rebateYuan
		order.Approver = approver
		order.ApproverUserID = approverUserID
		order.ApprovedAt = &ts
		updated = order
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectRebateOrder 异人驳回待审批的节水回购补贴单，校验 RowsAffected == 1。
func RejectRebateOrder(db *gorm.DB, id uint, plantIDs []uint, actor string, actorUserID uint, note string, now time.Time) (*SavingRebateOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("补贴单编号无效")
	}
	actor = strings.TrimSpace(actor)
	note = strings.TrimSpace(note)
	if actorUserID == 0 || actor == "" || utf8.RuneCountInString(actor) > maxCodeRunes {
		return nil, invalid("无法识别当前有效操作人身份")
	}
	if utf8.RuneCountInString(note) > maxNoteRunes {
		return nil, invalid("驳回原因长度不得超过 255 个字符")
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek SavingRebateOrder
	if err := httputil.ApplyPlantScope(db.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "quota_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated SavingRebateOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var quota CanalQuota
		if err := httputil.ApplyPlantScope(tx.Model(&CanalQuota{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&quota, "id = ? AND plant_id = ?", peek.QuotaID, peek.PlantID).Error; err != nil {
			return err
		}

		var order SavingRebateOrder
		if err := httputil.ApplyPlantScope(tx.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ? AND quota_id = ?", peek.ID, peek.PlantID, peek.QuotaID).Error; err != nil {
			return err
		}
		if order.Status != RebateStatusPending {
			return invalid("仅待审批状态的节水回购补贴单允许驳回")
		}
		if sameActor(actorUserID, order.CreatorUserID, actor, order.Creator) {
			return invalid("补贴驳回操作人与补贴申请人必须为不同人员")
		}

		updates := map[string]any{
			"status":           RebateStatusRejected,
			"approver":         actor,
			"approver_user_id": actorUserID,
			"approved_at":      &ts,
		}
		if note != "" {
			updates["review_note"] = note
			order.ReviewNote = note
		}
		res := httputil.ApplyPlantScope(tx.Model(&SavingRebateOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, RebateStatusPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("节水回购补贴单状态已发生并发变化，请刷新后重试")
		}

		order.Status = RebateStatusRejected
		order.Approver = actor
		order.ApproverUserID = actorUserID
		order.ApprovedAt = &ts
		updated = order
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
