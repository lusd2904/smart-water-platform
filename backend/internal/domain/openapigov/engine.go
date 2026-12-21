package openapigov

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	StatusAppActive  = "启用中"
	StatusAppFrozen  = "熔断冻结"
	StatusAppRevoked = "已注销"

	StatusRotatePending = "待双签"
	StatusRotateDone    = "已轮换"

	BreachUnauthorized = "越权扫描"
	BreachRateBurst    = "超频暴冲"
	BreachKeyLeak      = "密钥泄露"

	StatusBreachPending  = "熔断待整改"
	StatusBreachUnfrozen = "已解封"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 确保政务共享 OpenAPI 领域四张数据表存在。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&OpenApiApp{}, &ApiQuotaCall{}, &ApiKeyRotation{}, &ApiBreachEvent{})
}

func validBreachType(s string) bool {
	switch strings.TrimSpace(s) {
	case BreachUnauthorized, BreachRateBurst, BreachKeyLeak:
		return true
	default:
		return false
	}
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && t.After(now.Add(time.Minute))
}

// CreateApp 备案政务共享 OpenAPI 应用，强制初始化剩余配额、密钥版本 1 与启用中状态。
func CreateApp(db *gorm.DB, row *OpenApiApp) error {
	if db == nil || row == nil {
		return invalid("应用备案参数无效")
	}
	row.AppCode = strings.TrimSpace(row.AppCode)
	row.AppName = strings.TrimSpace(row.AppName)
	row.OrgName = strings.TrimSpace(row.OrgName)
	if row.PlantID == 0 || row.AppCode == "" || row.AppName == "" || row.OrgName == "" {
		return invalid("应用所属厂站、应用编码、应用名称与所属部门均不能为空")
	}
	if row.DailyQuota <= 0 {
		return invalid("日调用配额必须大于 0")
	}
	row.ID = 0
	row.RemainingQuota = row.DailyQuota
	row.KeyVersion = 1
	row.LastBreachID = 0
	row.LastBreachAt = nil
	row.Status = StatusAppActive
	return db.Create(row).Error
}

// ConsumeQuotaCall 原子扣减同厂站启用中应用的日调用配额并写入核销记录，严防负配额与超扣。
func ConsumeQuotaCall(db *gorm.DB, row *ApiQuotaCall) error {
	if db == nil || row == nil {
		return invalid("配额扣减参数无效")
	}
	row.CallNo = strings.TrimSpace(row.CallNo)
	row.ApiPath = strings.TrimSpace(row.ApiPath)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.AppID == 0 || row.CallNo == "" || row.ApiPath == "" || row.Operator == "" || row.OperatorUserID == 0 {
		return invalid("配额核销单号、关联应用、接口路径与操作人均不能为空")
	}
	if row.CallCount <= 0 {
		return invalid("本次调用核销次数必须大于 0")
	}
	now := time.Now().UTC()
	if row.CalledAt == nil || row.CalledAt.IsZero() {
		t := now
		row.CalledAt = &t
	} else {
		t := row.CalledAt.UTC()
		if isFuture(&t, now) {
			return invalid("调用时间不得晚于当前时间")
		}
		row.CalledAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var app OpenApiApp
		if e := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; e != nil {
			return e
		}
		if app.Status != StatusAppActive {
			return invalid("应用当前非启用状态，禁止扣减调用配额")
		}

		res := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_quota >= ?",
				app.ID, row.PlantID, StatusAppActive, row.CallCount).
			Update("remaining_quota", gorm.Expr("remaining_quota - ?", row.CallCount))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("应用剩余调用配额不足或状态已变化，拒绝扣减")
		}

		row.ID = 0
		return tx.Create(row).Error
	})
}

// CreateKeyRotation 发起应用密钥双签轮换申请（允许启用中或熔断冻结应用发起以配合整改，禁止已注销应用）。
func CreateKeyRotation(db *gorm.DB, row *ApiKeyRotation) error {
	if db == nil || row == nil {
		return invalid("密钥轮换申请参数无效")
	}
	row.RotateNo = strings.TrimSpace(row.RotateNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.AppID == 0 || row.RotateNo == "" || row.Reason == "" || row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("轮换单号、关联应用、轮换原因与申请人均不能为空")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var app OpenApiApp
		if e := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; e != nil {
			return e
		}
		if app.Status == StatusAppRevoked {
			return invalid("已注销应用禁止发起密钥轮换申请")
		}

		row.ID = 0
		row.OldKeyVersion = app.KeyVersion
		row.NewKeyVersion = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusRotatePending
		return tx.Create(row).Error
	})
}

// ApproveKeyRotation 异人双签审批密钥轮换：校验异人双签、行锁递增应用密钥版本并条件更新轮换单。
func ApproveKeyRotation(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("密钥轮换单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return invalid("无法识别当前双签审批人")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	} else {
		at = at.UTC()
		if at.After(now.Add(time.Minute)) {
			return invalid("审批时间不得晚于当前时间")
		}
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var rot ApiKeyRotation
		if e := httputil.ApplyPlantScope(tx.Model(&ApiKeyRotation{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rot, "id = ?", id).Error; e != nil {
			return e
		}
		if rot.Status != StatusRotatePending {
			return invalid("密钥轮换单当前状态不可审批")
		}
		if sameActor(approverUserID, rot.ProposerUserID, approver, rot.Proposer) {
			return invalid("密钥轮换双签审批人必须与申请人不同")
		}

		var app OpenApiApp
		if e := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&app, "id = ? AND plant_id = ?", rot.AppID, rot.PlantID).Error; e != nil {
			return e
		}
		if app.Status == StatusAppRevoked {
			return invalid("已注销应用禁止执行密钥轮换")
		}

		oldVer := app.KeyVersion
		newVer := oldVer + 1
		resApp := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ? AND key_version = ?",
				app.ID, rot.PlantID, StatusAppRevoked, oldVer).
			Update("key_version", gorm.Expr("key_version + 1"))
		if resApp.Error != nil {
			return resApp.Error
		}
		if resApp.RowsAffected != 1 {
			return invalid("应用状态或密钥版本已变化")
		}

		resRot := httputil.ApplyPlantScope(tx.Model(&ApiKeyRotation{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rot.ID, rot.PlantID, StatusRotatePending).
			Updates(map[string]any{
				"old_key_version":  oldVer,
				"new_key_version":  newVer,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"status":           StatusRotateDone,
				"approved_at":      at,
			})
		if resRot.Error != nil {
			return resRot.Error
		}
		if resRot.RowsAffected != 1 {
			return invalid("密钥轮换单状态已变化")
		}
		return nil
	})
}

// CreateBreachEvent 上报接口异常调用并在事务内单调推进应用至熔断冻结状态。
func CreateBreachEvent(db *gorm.DB, row *ApiBreachEvent) error {
	if db == nil || row == nil {
		return invalid("异常熔断参数无效")
	}
	row.BreachNo = strings.TrimSpace(row.BreachNo)
	row.BreachType = strings.TrimSpace(row.BreachType)
	row.Detail = strings.TrimSpace(row.Detail)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.PlantID == 0 || row.AppID == 0 || row.BreachNo == "" || row.Detail == "" || row.Reporter == "" || row.ReporterUserID == 0 {
		return invalid("异常单号、关联应用、异常详情与上报人均不能为空")
	}
	if !validBreachType(row.BreachType) {
		return invalid("异常类型必须为越权扫描、超频暴冲或密钥泄露")
	}
	now := time.Now().UTC()
	if row.OccurredAt == nil || row.OccurredAt.IsZero() {
		t := now
		row.OccurredAt = &t
	} else {
		t := row.OccurredAt.UTC()
		if isFuture(&t, now) {
			return invalid("异常发生时间不得晚于当前时间")
		}
		row.OccurredAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var app OpenApiApp
		if e := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; e != nil {
			return e
		}
		if app.Status == StatusAppRevoked {
			return invalid("已注销应用禁止上报异常熔断")
		}

		row.ID = 0
		row.Unfreezer = ""
		row.UnfreezerUserID = 0
		row.RectifyNote = ""
		row.Status = StatusBreachPending
		row.UnfrozenAt = nil
		if e := tx.Create(row).Error; e != nil {
			return e
		}

		nextBreachAt := row.OccurredAt
		if app.LastBreachAt != nil && nextBreachAt != nil && app.LastBreachAt.After(*nextBreachAt) {
			nextBreachAt = app.LastBreachAt
		}
		res := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status <> ?", app.ID, row.PlantID, StatusAppRevoked).
			Updates(map[string]any{
				"status":         StatusAppFrozen,
				"last_breach_id": row.ID,
				"last_breach_at": nextBreachAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("应用熔断冻结状态更新冲突")
		}
		return nil
	})
}

// UnfreezeBreachEvent 异人审批解封异常熔断：密钥泄露强制要求存在泄露后的已轮换密钥单；若无其他未整改异常则恢复应用启用中。
func UnfreezeBreachEvent(db *gorm.DB, id uint, plantIDs []uint, rectifyNote, unfreezer string, unfreezerUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("异常熔断记录编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	rectifyNote = strings.TrimSpace(rectifyNote)
	unfreezer = strings.TrimSpace(unfreezer)
	if rectifyNote == "" {
		return invalid("解封整改说明不能为空")
	}
	if unfreezerUserID == 0 || unfreezer == "" {
		return invalid("无法识别当前解封审批人")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	} else {
		at = at.UTC()
		if at.After(now.Add(time.Minute)) {
			return invalid("解封时间不得晚于当前时间")
		}
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var ev ApiBreachEvent
		if e := httputil.ApplyPlantScope(tx.Model(&ApiBreachEvent{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ?", id).Error; e != nil {
			return e
		}
		if ev.Status != StatusBreachPending {
			return invalid("异常熔断记录当前状态不可解封")
		}
		if sameActor(unfreezerUserID, ev.ReporterUserID, unfreezer, ev.Reporter) {
			return invalid("解封审批人必须与异常上报人不同")
		}

		var app OpenApiApp
		if e := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&app, "id = ? AND plant_id = ?", ev.AppID, ev.PlantID).Error; e != nil {
			return e
		}
		if app.Status == StatusAppRevoked {
			return invalid("已注销应用禁止执行解封恢复")
		}

		if ev.BreachType == BreachKeyLeak {
			if ev.OccurredAt == nil || ev.OccurredAt.IsZero() {
				return invalid("密钥泄露异常缺少发生时间，禁止解封")
			}
			var rotatedCount int64
			if e := httputil.ApplyPlantScope(tx.Model(&ApiKeyRotation{}), "plant_id", plantIDs).
				Where("plant_id = ? AND app_id = ? AND status = ? AND approved_at IS NOT NULL AND approved_at > ? AND approved_at <= ?",
					ev.PlantID, ev.AppID, StatusRotateDone, ev.OccurredAt.UTC(), now.Add(time.Minute)).
				Count(&rotatedCount).Error; e != nil {
				return e
			}
			if rotatedCount == 0 {
				return invalid("密钥泄露异常解封前必须完成泄露发生后的密钥双签轮换")
			}
		}

		resEv := httputil.ApplyPlantScope(tx.Model(&ApiBreachEvent{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ev.ID, ev.PlantID, StatusBreachPending).
			Updates(map[string]any{
				"rectify_note":      rectifyNote,
				"unfreezer":         unfreezer,
				"unfreezer_user_id": unfreezerUserID,
				"status":            StatusBreachUnfrozen,
				"unfrozen_at":       at,
			})
		if resEv.Error != nil {
			return resEv.Error
		}
		if resEv.RowsAffected != 1 {
			return invalid("异常熔断记录状态已变化")
		}

		var pendingCount int64
		if e := httputil.ApplyPlantScope(tx.Model(&ApiBreachEvent{}), "plant_id", plantIDs).
			Where("plant_id = ? AND app_id = ? AND status = ?", ev.PlantID, ev.AppID, StatusBreachPending).
			Count(&pendingCount).Error; e != nil {
			return e
		}
		if pendingCount == 0 && app.Status == StatusAppFrozen {
			resApp := httputil.ApplyPlantScope(tx.Model(&OpenApiApp{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", app.ID, ev.PlantID, StatusAppFrozen).
				Update("status", StatusAppActive)
			if resApp.Error != nil {
				return resApp.Error
			}
			if resApp.RowsAffected != 1 {
				return invalid("应用解封恢复状态更新冲突")
			}
		}
		return nil
	})
}
