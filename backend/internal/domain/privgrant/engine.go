package privgrant

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(msg string) error       { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error     { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error      { return requestError{code: http.StatusConflict, message: msg} }

// 进程内写锁用于削峰与 SQLite 单写连接序列化，核心并发安全由事务统一锁序与条件原子更新保障。
var writeMu sync.Mutex

// EnsureSchema 初始化特权账号限时席位发放、越权熔断与解封双签领域全部数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&PrivRolePool{}, &PrivGrantReq{}, &PrivAuditAlert{}, &RoleUnfreezeReq{})
}

func oneOf(v string, allow ...string) bool {
	for _, a := range allow {
		if v == a {
			return true
		}
	}
	return false
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func normNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func sameName(a, b string) bool {
	na := strings.TrimSpace(a)
	nb := strings.TrimSpace(b)
	return na != "" && nb != "" && strings.EqualFold(na, nb)
}

func sameActorStrict(actorID, otherID uint, actorName, otherName string) bool {
	if actorID == 0 || otherID == 0 || actorID == otherID {
		return true
	}
	if strings.TrimSpace(actorName) == "" || strings.TrimSpace(otherName) == "" {
		return true
	}
	return sameName(actorName, otherName)
}

func isUniqueErr(err error) bool {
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

// CreateRole 登记特权岗位与并发席位配额池，服务端强制初始化激活席位为 0 与正常开放状态。
func CreateRole(db *gorm.DB, plantIDs []uint, row *PrivRolePool) error {
	if db == nil || row == nil {
		return invalid("特权岗位配置信息不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.RoleCode = strings.TrimSpace(row.RoleCode)
	row.RoleName = strings.TrimSpace(row.RoleName)
	row.SysDomain = strings.TrimSpace(row.SysDomain)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.RoleCode == "" || utf8.RuneCountInString(row.RoleCode) > 64 {
		return invalid("特权岗位编码不能为空且不超过64个字符")
	}
	if row.RoleName == "" {
		row.RoleName = row.RoleCode
	}
	if utf8.RuneCountInString(row.RoleName) > 128 {
		return invalid("特权岗位名称不能超过128个字符")
	}
	if !oneOf(row.SysDomain, DomainSCADA, DomainProdDB, DomainTreasury, DomainGovData) {
		return invalid("归属系统域仅支持：SCADA集控、生产数据库、财务司库、政务数据中台")
	}
	if row.MaxHours < MinMaxHours || row.MaxHours > MaxMaxHours {
		return invalid("单次最大提权时长必须在 1 至 24 小时范围内")
	}
	if row.MaxConcurrent < MinMaxConcurrent || row.MaxConcurrent > MaxMaxConcurrent {
		return invalid("最大并发席位数必须为大于等于 1 的合理整数")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前建档操作人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.ActiveCount = 0
	row.Status = RoleStatusOpen
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueErr(err) {
			return conflict("特权岗位编码已存在")
		}
		return err
	}
	return nil
}

// CreateGrant 提交限时特权提权申请；事务内行锁特权岗位校验正常开放且申请时长不超过岗位上限。
func CreateGrant(db *gorm.DB, plantIDs []uint, row *PrivGrantReq) error {
	if db == nil || row == nil {
		return invalid("特权提权申请信息不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.GrantNo = strings.TrimSpace(row.GrantNo)
	row.GranteeName = strings.TrimSpace(row.GranteeName)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.RoleID == 0 {
		return invalid("必须指定关联特权岗位")
	}
	if row.GrantNo == "" || utf8.RuneCountInString(row.GrantNo) > 64 {
		return invalid("提权申请单号不能为空且不超过64个字符")
	}
	if row.GranteeName == "" || utf8.RuneCountInString(row.GranteeName) > 64 {
		return invalid("被授权人姓名不能为空且不超过64个字符")
	}
	if row.GranteeUID == 0 {
		return invalid("被授权人用户编号必须大于 0")
	}
	if row.DurationHours < MinMaxHours || row.DurationHours > MaxMaxHours {
		return invalid("申请提权时长必须在 1 至 24 小时范围内")
	}
	if row.Reason == "" {
		return invalid("提权申请事由不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前提权申请人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.Status = GrantStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ExpireAt = nil
	row.Revoker = ""
	row.RevokerUserID = 0
	row.RevokedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoleID, row.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}
		if role.Status != RoleStatusOpen {
			return conflict("特权岗位处于安全熔断冻结状态，禁止发起提权申请")
		}
		if row.DurationHours < 1 || row.DurationHours > role.MaxHours {
			return invalid("申请提权时长超过该特权岗位核定单次最大时长上限")
		}
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("提权申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveGrant 核准发放限时特权席位：按锁序 PrivRolePool -> PrivGrantReq 校验正常开放、三方异人双签与并发席位原子递增。
func ApproveGrant(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, now time.Time) (*PrivGrantReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("提权申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前双签审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&PrivGrantReq{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated PrivGrantReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivGrantReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var grant PrivGrantReq
		if err := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&grant).Error; err != nil {
			return err
		}
		if grant.PlantID != role.PlantID || grant.RoleID != role.ID {
			return conflict("提权申请单归属特权岗位已变化，请刷新后重试")
		}
		if grant.Status != GrantStatusPending {
			return conflict("该提权申请单状态已变化，无法重复审批")
		}
		if role.Status != RoleStatusOpen {
			return conflict("关联特权岗位已安全熔断冻结，禁止核准发放席位")
		}
		if grant.DurationHours < 1 || grant.DurationHours > role.MaxHours {
			return invalid("提权申请时长超出岗位核定上限，禁止核准")
		}
		if sameActorStrict(approverUID, grant.CreatorUserID, approver, grant.Creator) {
			return invalid("三方异人双签门禁：审批人与提权申请人必须为不同人员")
		}
		if sameActorStrict(approverUID, grant.GranteeUID, approver, grant.GranteeName) {
			return invalid("三方异人双签门禁：审批人与被授权人必须为不同人员")
		}
		if role.ActiveCount < 0 {
			return conflict("特权岗位并发席位计数异常")
		}
		if role.ActiveCount >= role.MaxConcurrent {
			return conflict("特权岗位并发席位已满，无法继续发放")
		}

		// Go 端算好明确字面量并执行条件原子更新，杜绝多列引用与并发超发。
		newActive := role.ActiveCount + 1
		resRole := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND active_count = ? AND active_count < max_concurrent",
				role.ID, role.PlantID, RoleStatusOpen, role.ActiveCount).
			Update("active_count", newActive)
		if resRole.Error != nil {
			return resRole.Error
		}
		if resRole.RowsAffected != 1 {
			return conflict("特权岗位并发席位状态已变化或已达上限，请刷新后重试")
		}

		approvedAt := now
		expireAt := now.Add(time.Duration(grant.DurationHours) * time.Hour)
		resGrant := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusPending).
			Updates(map[string]any{
				"status":           GrantStatusActive,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      &approvedAt,
				"expire_at":        &expireAt,
			})
		if resGrant.Error != nil {
			return resGrant.Error
		}
		if resGrant.RowsAffected != 1 {
			return conflict("提权申请单状态已变化，无法重复发放")
		}

		return httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectGrant 异人驳回待审批提权申请单（审批人须不同于申请人），原子置已驳回。
func RejectGrant(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, now time.Time) (*PrivGrantReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("提权申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&PrivGrantReq{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated PrivGrantReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivGrantReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var grant PrivGrantReq
		if err := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&grant).Error; err != nil {
			return err
		}
		if grant.PlantID != role.PlantID || grant.RoleID != role.ID {
			return conflict("提权申请单归属特权岗位已变化，请刷新后重试")
		}
		if grant.Status != GrantStatusPending {
			return conflict("该提权申请单状态已变化，无法执行驳回")
		}
		if sameActorStrict(approverUID, grant.CreatorUserID, approver, grant.Creator) {
			return invalid("异人审批门禁：驳回人与提权申请人必须为不同人员")
		}

		approvedAt := now
		res := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusPending).
			Updates(map[string]any{
				"status":           GrantStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      &approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("提权申请单状态已变化，驳回失败")
		}

		return httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RevokeGrant 回收生效中特权席位：按锁序 PrivRolePool -> PrivGrantReq 原子置已回收并精确回补并发席位计数。
func RevokeGrant(db *gorm.DB, id uint, plantIDs []uint, revoker string, revokerUID uint, now time.Time) (*PrivGrantReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("提权申请单编号无效")
	}
	revoker = strings.TrimSpace(revoker)
	if revokerUID == 0 || revoker == "" || utf8.RuneCountInString(revoker) > 64 {
		return nil, invalid("无法识别当前回收操作人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&PrivGrantReq{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated PrivGrantReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivGrantReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var grant PrivGrantReq
		if err := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&grant).Error; err != nil {
			return err
		}
		if grant.PlantID != role.PlantID || grant.RoleID != role.ID {
			return conflict("提权申请单归属特权岗位已变化，请刷新后重试")
		}
		if grant.Status != GrantStatusActive {
			return conflict("仅生效中的特权授权允许执行回收")
		}

		revokedAt := now
		resGrant := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusActive).
			Updates(map[string]any{
				"status":          GrantStatusRevoked,
				"revoker":         revoker,
				"revoker_user_id": revokerUID,
				"revoked_at":      &revokedAt,
			})
		if resGrant.Error != nil {
			return resGrant.Error
		}
		if resGrant.RowsAffected != 1 {
			return conflict("提权单状态已变化，无法重复回收")
		}

		newActive := role.ActiveCount - 1
		if newActive < 0 {
			newActive = 0
		}
		resRole := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND active_count = ?", role.ID, role.PlantID, role.ActiveCount).
			Update("active_count", newActive)
		if resRole.Error != nil {
			return resRole.Error
		}
		if resRole.RowsAffected != 1 {
			return conflict("特权岗位并发席位计数冲突，回收失败")
		}

		return httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateAlert 上报特权会话越权或高危操作审计告警。
// 若为高危越权，事务内按锁序 PrivRolePool -> PrivGrantReq -> PrivAuditAlert 持久落库告警，
// 原子熔断岗位并单调推进锁基线，且若关联提权单处于生效中则一并原子吊销为违规吊销并扣减席位。
func CreateAlert(db *gorm.DB, plantIDs []uint, row *PrivAuditAlert, now time.Time) error {
	if db == nil || row == nil {
		return invalid("审计告警信息不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	now = normNow(now)

	row.AlertNo = strings.TrimSpace(row.AlertNo)
	row.Severity = strings.TrimSpace(row.Severity)
	row.CmdSummary = strings.TrimSpace(row.CmdSummary)
	row.Reporter = strings.TrimSpace(row.Reporter)

	if row.RoleID == 0 {
		return invalid("必须指定关联特权岗位")
	}
	if row.AlertNo == "" || utf8.RuneCountInString(row.AlertNo) > 64 {
		return invalid("审计告警单号不能为空且不超过64个字符")
	}
	if !oneOf(row.Severity, SeverityMinor, SeverityCritical) {
		return invalid("告警等级仅支持：一般违纪、高危越权")
	}
	if row.CmdSummary == "" {
		return invalid("高危命令或违纪行为摘要不能为空")
	}
	if row.ReporterUserID == 0 || row.Reporter == "" || utf8.RuneCountInString(row.Reporter) > 64 {
		return invalid("无法识别当前告警上报人身份或姓名超过64个字符")
	}
	if row.DetectedAt == nil || row.DetectedAt.IsZero() {
		ts := now
		row.DetectedAt = &ts
	} else {
		ts := row.DetectedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("告警发现时间不得晚于当前时间")
		}
		row.DetectedAt = &ts
	}

	row.ID = 0
	row.Status = AlertStatusOpen
	row.Closer = ""
	row.CloserUserID = 0
	row.ClosedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivGrantReq -> PrivAuditAlert
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoleID, row.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var grant PrivGrantReq
		hasGrant := false
		if row.GrantID > 0 {
			if err := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND plant_id = ?", row.GrantID, row.PlantID).
				First(&grant).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return invalid("关联提权申请单不存在或不属于当前厂站")
				}
				return err
			}
			if grant.RoleID != role.ID {
				return invalid("关联提权申请单与指定特权岗位不匹配")
			}
			hasGrant = true
		}

		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("审计告警单号已存在")
			}
			return err
		}

		if row.Severity == SeverityCritical {
			newActive := role.ActiveCount
			if hasGrant && grant.Status == GrantStatusActive {
				revokedAt := now
				resGrant := httputil.ApplyPlantScope(tx.Model(&PrivGrantReq{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusActive).
					Updates(map[string]any{
						"status":          GrantStatusViolated,
						"revoker":         row.Reporter,
						"revoker_user_id": row.ReporterUserID,
						"revoked_at":      &revokedAt,
					})
				if resGrant.Error != nil {
					return resGrant.Error
				}
				if resGrant.RowsAffected != 1 {
					return conflict("关联特权会话状态已变化，违规吊销失败")
				}
				newActive = role.ActiveCount - 1
				if newActive < 0 {
					newActive = 0
				}
			}

			// 单调推进锁基线：防止后到或补录的历史告警造成 last_lock_id / last_lock_at 倒退。
			nextLockID := row.ID
			nextLocker := row.Reporter
			nextLockerUID := row.ReporterUserID
			if role.LastLockID > nextLockID {
				nextLockID = role.LastLockID
				if role.LastLockerUserID > 0 && strings.TrimSpace(role.LastLocker) != "" {
					nextLocker = role.LastLocker
					nextLockerUID = role.LastLockerUserID
				}
			}
			nextLockAt := row.DetectedAt.UTC()
			if role.LastLockAt != nil && role.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = role.LastLockAt.UTC()
			}

			resRole := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND active_count = ?", role.ID, role.PlantID, role.ActiveCount).
				Updates(map[string]any{
					"status":              RoleStatusFrozen,
					"active_count":        newActive,
					"last_lock_id":        nextLockID,
					"last_lock_at":        &nextLockAt,
					"last_locker":         nextLocker,
					"last_locker_user_id": nextLockerUID,
				})
			if resRole.Error != nil {
				return resRole.Error
			}
			if resRole.RowsAffected != 1 {
				return conflict("特权岗位熔断状态更新冲突，请重试")
			}
		}

		return nil
	})
}

// CloseAlert 执行审计告警异人双签核销闭环（核销人须不同于告警上报人），校验 RowsAffected == 1。
func CloseAlert(db *gorm.DB, id uint, plantIDs []uint, closer string, closerUID uint, now time.Time) (*PrivAuditAlert, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("审计告警编号无效")
	}
	closer = strings.TrimSpace(closer)
	if closerUID == 0 || closer == "" || utf8.RuneCountInString(closer) > 64 {
		return nil, invalid("无法识别当前告警核销人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated PrivAuditAlert
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivAuditAlert
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var alert PrivAuditAlert
		if err := httputil.ApplyPlantScope(tx.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&alert).Error; err != nil {
			return err
		}
		if alert.PlantID != role.PlantID || alert.RoleID != role.ID {
			return conflict("审计告警归属特权岗位已变化，请刷新后重试")
		}
		if alert.Status != AlertStatusOpen {
			return conflict("该审计告警已核销闭环或状态已变化")
		}
		if sameActorStrict(closerUID, alert.ReporterUserID, closer, alert.Reporter) {
			return invalid("异人双签门禁：告警核销人与告警上报人必须为不同人员")
		}

		closedAt := now
		res := httputil.ApplyPlantScope(tx.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", alert.ID, alert.PlantID, AlertStatusOpen).
			Updates(map[string]any{
				"status":         AlertStatusClosed,
				"closer":         closer,
				"closer_user_id": closerUID,
				"closed_at":      &closedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("审计告警状态已变化，无法重复核销")
		}

		return httputil.ApplyPlantScope(tx.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
			First(&updated, alert.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateUnfreeze 提交特权岗位熔断解封双签审批单：仅安全熔断冻结岗位可提交，并拦截同岗位已存在的待审批解封单。
func CreateUnfreeze(db *gorm.DB, plantIDs []uint, row *RoleUnfreezeReq) error {
	if db == nil || row == nil {
		return invalid("解封审批单信息不能为空")
	}
	if row.PlantID == 0 || len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.AuditReportNo = strings.TrimSpace(row.AuditReportNo)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.RoleID == 0 {
		return invalid("必须指定申请解封的特权岗位")
	}
	if row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("解封审批单号不能为空且不超过64个字符")
	}
	if row.AuditReportNo == "" || utf8.RuneCountInString(row.AuditReportNo) > 64 {
		return invalid("安全审计整改报告编号不能为空且不超过64个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前解封申请人身份或姓名超过64个字符")
	}

	row.ID = 0
	row.Status = UnfreezeStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> RoleUnfreezeReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.RoleID, row.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}
		if role.Status != RoleStatusFrozen {
			return conflict("仅处于安全熔断冻结状态的特权岗位允许提交解封申请")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("role_id = ? AND plant_id = ? AND status = ?", role.ID, role.PlantID, UnfreezeStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该特权岗位已存在待审批解封单，禁止重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("解封审批单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveUnfreeze 核准特权岗位熔断解封：
// 按统一锁序 PrivRolePool -> PrivAuditAlert -> RoleUnfreezeReq 校验无待处置告警且最新告警已闭环，
// 严格执行三方异人双签（审批人不同于解封申请人与熔断触发人），原子解封并恢复岗位正常开放。
func ApproveUnfreeze(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, now time.Time) (*RoleUnfreezeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解封审批单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前解封审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated RoleUnfreezeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> PrivAuditAlert -> RoleUnfreezeReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}
		if role.Status != RoleStatusFrozen {
			return conflict("关联特权岗位当前非安全熔断冻结状态，禁止重复解封")
		}

		var openAlerts int64
		if err := httputil.ApplyPlantScope(tx.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("role_id = ? AND plant_id = ? AND status = ?", role.ID, role.PlantID, AlertStatusOpen).
			Count(&openAlerts).Error; err != nil {
			return err
		}
		if openAlerts > 0 {
			return conflict("该特权岗位仍存在待处置审计告警，禁止核准解封")
		}

		var latestAlert PrivAuditAlert
		if err := httputil.ApplyPlantScope(tx.Model(&PrivAuditAlert{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("role_id = ? AND plant_id = ?", role.ID, role.PlantID).
			Order("id DESC").
			First(&latestAlert).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return conflict("该特权岗位缺少已核销闭环的审计告警记录，禁止核准解封")
			}
			return err
		}
		if latestAlert.Status != AlertStatusClosed {
			return conflict("该特权岗位最新审计告警尚未核销闭环，禁止核准解封")
		}
		if role.LastLockID > 0 && latestAlert.ID < role.LastLockID {
			return conflict("最新审计告警早于岗位熔断锁基线，禁止核准解封")
		}

		var req RoleUnfreezeReq
		if err := httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&req).Error; err != nil {
			return err
		}
		if req.PlantID != role.PlantID || req.RoleID != role.ID {
			return conflict("解封审批单归属特权岗位已变化，请刷新后重试")
		}
		if req.Status != UnfreezeStatusPending {
			return conflict("该解封审批单状态已变化，无法重复审批")
		}
		if sameActorStrict(approverUID, req.CreatorUserID, approver, req.Creator) {
			return invalid("三方异人双签门禁：解封审批人与解封申请人必须为不同人员")
		}
		if sameActorStrict(approverUID, role.LastLockerUserID, approver, role.LastLocker) {
			return invalid("三方异人双签门禁：解封审批人与熔断触发人必须为不同人员")
		}

		approvedAt := now
		resReq := httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnfreezeStatusPending).
			Updates(map[string]any{
				"status":           UnfreezeStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      &approvedAt,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("解封审批单状态已变化，核准失败")
		}

		resRole := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?",
				role.ID, role.PlantID, RoleStatusFrozen, role.LastLockID).
			Update("status", RoleStatusOpen)
		if resRole.Error != nil {
			return resRole.Error
		}
		if resRole.RowsAffected != 1 {
			return conflict("特权岗位熔断基线或状态已变化，无法恢复正常开放")
		}

		return httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			First(&updated, req.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectUnfreeze 异人驳回待审批解封单，保持特权岗位处于安全熔断冻结状态。
func RejectUnfreeze(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUID uint, now time.Time) (*RoleUnfreezeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("解封审批单编号无效")
	}
	approver = strings.TrimSpace(approver)
	if approverUID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前审批人身份或姓名超过64个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var meta struct {
		ID      uint
		PlantID uint
		RoleID  uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
		Select("id, plant_id, role_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated RoleUnfreezeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PrivRolePool -> RoleUnfreezeReq
		var role PrivRolePool
		if err := httputil.ApplyPlantScope(tx.Model(&PrivRolePool{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.RoleID, meta.PlantID).
			First(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联特权岗位不存在或不属于当前厂站")
			}
			return err
		}

		var req RoleUnfreezeReq
		if err := httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&req).Error; err != nil {
			return err
		}
		if req.PlantID != role.PlantID || req.RoleID != role.ID {
			return conflict("解封审批单归属特权岗位已变化，请刷新后重试")
		}
		if req.Status != UnfreezeStatusPending {
			return conflict("该解封审批单状态已变化，无法执行驳回")
		}
		if sameActorStrict(approverUID, req.CreatorUserID, approver, req.Creator) {
			return invalid("异人审批门禁：解封驳回人与解封申请人必须为不同人员")
		}

		approvedAt := now
		res := httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, UnfreezeStatusPending).
			Updates(map[string]any{
				"status":           UnfreezeStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUID,
				"approved_at":      &approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解封审批单状态已变化，驳回失败")
		}

		return httputil.ApplyPlantScope(tx.Model(&RoleUnfreezeReq{}), "plant_id", plantIDs).
			First(&updated, req.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
