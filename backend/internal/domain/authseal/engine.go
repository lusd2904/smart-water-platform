package authseal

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

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(msg string) error       { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error     { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error      { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 初始化集团电子签章双人保管、授权用印与审计冻结领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&OrgSeal{}, &SealAuthGrant{}, &SealUseLog{}, &SealAuditFreeze{})
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func oneOf(v string, allow ...string) bool {
	for _, a := range allow {
		if v == a {
			return true
		}
	}
	return false
}

func sameName(a, b string) bool {
	na := strings.TrimSpace(a)
	nb := strings.TrimSpace(b)
	return na != "" && nb != "" && strings.EqualFold(na, nb)
}

func sameActorStrict(actorID, otherID uint, actorName, otherName string) bool {
	if actorID == 0 {
		return true
	}
	if otherID != 0 && actorID == otherID {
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

// CreateSeal 登记电子印章或实物印模，强制双人保管铁律（A/B 保管人不可相同）并置为在管正常。
func CreateSeal(db *gorm.DB, plantIDs []uint, row *OrgSeal) error {
	if db == nil || row == nil {
		return invalid("印章建档信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.SealCode = strings.TrimSpace(row.SealCode)
	row.SealName = strings.TrimSpace(row.SealName)
	row.SealType = strings.TrimSpace(row.SealType)
	row.CustodianA = strings.TrimSpace(row.CustodianA)
	row.CustodianB = strings.TrimSpace(row.CustodianB)

	if row.SealCode == "" || len(row.SealCode) > 64 {
		return invalid("印章编号不能为空且不超过64个字符")
	}
	if row.SealName == "" || len(row.SealName) > 128 {
		return invalid("印章名称不能为空且不超过128个字符")
	}
	if !oneOf(row.SealType, SealTypeOfficial, SealTypeContract, SealTypeFinance, SealTypeEsign) {
		return invalid("印章类型仅支持：公章、合同专用章、财务专用章、电子签章")
	}
	if row.CustodianA == "" || len(row.CustodianA) > 64 {
		return invalid("保管人A不能为空且不超过64个字符")
	}
	if row.CustodianB == "" || len(row.CustodianB) > 64 {
		return invalid("保管人B不能为空且不超过64个字符")
	}
	if strings.EqualFold(row.CustodianA, row.CustodianB) {
		return invalid("双人保管铁律：保管人A与保管人B必须为不同人员")
	}

	row.ID = 0
	row.Status = SealStatusActive

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueErr(err) {
			return conflict("印章编号已存在")
		}
		return err
	}
	return nil
}

// CreateGrant 提交用印授权申请，校验同厂站印章处于在管正常状态并强制初始化剩余次数与待双签状态。
func CreateGrant(db *gorm.DB, plantIDs []uint, row *SealAuthGrant) error {
	if db == nil || row == nil {
		return invalid("用印授权申请信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.GrantNo = strings.TrimSpace(row.GrantNo)
	row.DocTitle = strings.TrimSpace(row.DocTitle)
	row.Applicant = strings.TrimSpace(row.Applicant)

	if row.SealID == 0 {
		return invalid("必须指定关联印章")
	}
	if row.GrantNo == "" || len(row.GrantNo) > 64 {
		return invalid("授权单号不能为空且不超过64个字符")
	}
	if row.DocTitle == "" || len(row.DocTitle) > 160 {
		return invalid("用印文件标题不能为空且不超过160个字符")
	}
	if row.MaxUses <= 0 || row.MaxUses > 10000 {
		return invalid("核定最大用印次数必须为大于 0 且不超过 10000 的整数")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前用印申请人身份")
	}

	row.ID = 0
	row.RemainingUses = row.MaxUses
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Status = GrantStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var seal OrgSeal
		err := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.SealID, row.PlantID).
			First(&seal).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联印章不存在或不属于当前厂站")
			}
			return err
		}
		if seal.Status != SealStatusActive {
			return conflict("印章当前非在管正常状态，禁止发起用印授权申请")
		}
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("用印授权单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveGrant 执行用印授权异人双签：事务内行锁印章复核在管正常、校验异人双签并条件更新校验 RowsAffected == 1。
func ApproveGrant(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*SealAuthGrant, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("授权单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前双签审批人身份")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated SealAuthGrant
	err := db.Transaction(func(tx *gorm.DB) error {
		var meta SealAuthGrant
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuthGrant{}), "plant_id", plantIDs).
			First(&meta, id).Error; err != nil {
			return err
		}

		// 统一加锁顺序：先锁父表 OrgSeal，再锁子表 SealAuthGrant，避免并发死锁。
		var seal OrgSeal
		if err := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.SealID, meta.PlantID).
			First(&seal).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联印章不存在或不属于当前厂站")
			}
			return err
		}
		if seal.Status != SealStatusActive {
			return conflict("关联印章已审计冻结或已缴销，禁止双签授权")
		}

		var grant SealAuthGrant
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuthGrant{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&grant).Error; err != nil {
			return err
		}
		if grant.Status != GrantStatusPending {
			return conflict("该用印授权单已处理或状态已变化")
		}
		if sameActorStrict(approverID, grant.ApplicantUserID, approver, grant.Applicant) {
			return invalid("异人双签门禁：审批人与用印申请人必须为不同人员")
		}

		approvedAt := now.UTC()
		res := httputil.ApplyPlantScope(tx.Model(&SealAuthGrant{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusPending).
			Updates(map[string]any{
				"status":           GrantStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &approvedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("授权单状态已变化，无法重复双签")
		}
		return httputil.ApplyPlantScope(tx.Model(&SealAuthGrant{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateUseLog 核定次数原子用印：行锁印章校验在管正常，再对授权单执行条件原子扣减并校验 RowsAffected == 1。
func CreateUseLog(db *gorm.DB, plantIDs []uint, row *SealUseLog, now time.Time) error {
	if db == nil || row == nil {
		return invalid("用印流水信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.DocHash = strings.TrimSpace(row.DocHash)
	row.Operator = strings.TrimSpace(row.Operator)

	if row.GrantID == 0 {
		return invalid("必须指定关联用印授权单")
	}
	if row.LogNo == "" || len(row.LogNo) > 64 {
		return invalid("用印流水号不能为空且不超过64个字符")
	}
	if row.UseCount <= 0 {
		return invalid("本次用印次数必须大于 0")
	}
	if row.DocHash == "" || len(row.DocHash) > 128 {
		return invalid("用印文件摘要哈希不能为空且不超过128个字符")
	}
	if row.OperatorUserID == 0 || row.Operator == "" {
		return invalid("无法识别当前用印操作人身份")
	}
	if row.UsedAt == nil {
		t := now.UTC()
		row.UsedAt = &t
	} else if isFuture(row.UsedAt, now) {
		return invalid("用印时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var grant SealAuthGrant
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuthGrant{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ?", row.GrantID, row.PlantID).
			First(&grant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联用印授权单不存在或不属于当前厂站")
			}
			return err
		}
		if row.SealID != 0 && row.SealID != grant.SealID {
			return invalid("所选印章与授权单绑定的印章不一致")
		}

		// 行锁印章并强制核验在管正常：审计冻结印章立刻阻断所有已授权用印。
		var seal OrgSeal
		if err := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", grant.SealID, row.PlantID).
			First(&seal).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联印章不存在或不属于当前厂站")
			}
			return err
		}
		if seal.Status != SealStatusActive {
			return conflict("印章已审计冻结或已缴销，立即阻断所有用印操作")
		}

		// 原子条件扣减：SET 中先求值 status 再更新 remaining_uses，保证 MySQL 8.0 与 SQLite 语义完全一致且无裸 IN 子句。
		res := tx.Exec(
			"UPDATE t81_as_grants SET status = CASE WHEN remaining_uses - ? = 0 THEN ? ELSE status END, remaining_uses = remaining_uses - ?, updated_at = ? WHERE id = ? AND plant_id = ? AND status = ? AND remaining_uses >= ?",
			row.UseCount, GrantStatusExhausted, row.UseCount, now.UTC(), grant.ID, row.PlantID, GrantStatusApproved, row.UseCount,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("授权单未双签生效或剩余核定用印次数不足，禁止超次用印")
		}

		row.ID = 0
		row.SealID = grant.SealID
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("用印流水号已存在")
			}
			return err
		}
		return nil
	})
}

// CreateFreeze 登记越权用印审计冻结：校验同厂站印章非已缴销并拒绝未来时间，事务内将印章置为审计冻结。
func CreateFreeze(db *gorm.DB, plantIDs []uint, row *SealAuditFreeze, now time.Time) error {
	if db == nil || row == nil {
		return invalid("审计冻结信息不能为空")
	}
	if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.FreezeNo = strings.TrimSpace(row.FreezeNo)
	row.IssueType = strings.TrimSpace(row.IssueType)
	row.Detail = strings.TrimSpace(row.Detail)
	row.Reporter = strings.TrimSpace(row.Reporter)

	if row.SealID == 0 {
		return invalid("必须指定冻结印章")
	}
	if row.FreezeNo == "" || len(row.FreezeNo) > 64 {
		return invalid("冻结单号不能为空且不超过64个字符")
	}
	if !oneOf(row.IssueType, IssueTypeUnauthorized, IssueTypeBlankPage, IssueTypeDualMissing) {
		return invalid("违规类型仅支持：越权用印、空白页用印、双人保管缺失")
	}
	if row.Detail == "" {
		return invalid("违规事实描述不能为空")
	}
	if row.ReporterUserID == 0 || row.Reporter == "" {
		return invalid("无法识别当前冻结上报人身份")
	}
	if row.OccurredAt == nil {
		t := now.UTC()
		row.OccurredAt = &t
	} else if isFuture(row.OccurredAt, now) {
		return invalid("事发时间不得晚于当前时间")
	}

	row.ID = 0
	row.Unfreezer = ""
	row.UnfreezerUserID = 0
	row.RectifyNote = ""
	row.UnfrozenAt = nil
	row.Status = FreezeStatusPending

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var seal OrgSeal
		if err := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", row.SealID, row.PlantID).
			First(&seal).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联印章不存在或不属于当前厂站")
			}
			return err
		}
		if seal.Status == SealStatusRevoked {
			return conflict("已缴销印章无法发起审计冻结")
		}
		if seal.Status != SealStatusFrozen {
			sealRes := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", seal.ID, seal.PlantID, SealStatusActive).
				Update("status", SealStatusFrozen)
			if sealRes.Error != nil {
				return sealRes.Error
			}
			if sealRes.RowsAffected != 1 {
				return conflict("印章状态已变化，无法执行审计冻结")
			}
		}
		if err := tx.Create(row).Error; err != nil {
			if isUniqueErr(err) {
				return conflict("审计冻结单号已存在")
			}
			return err
		}
		return nil
	})
}

// UnfreezeAudit 执行审计冻结异人解封：校验整改说明非空与异人解封，仅当该印章无其他冻结待整改记录时才恢复在管正常。
func UnfreezeAudit(db *gorm.DB, id uint, plantIDs []uint, unfreezer string, unfreezerID uint, rectifyNote string, now time.Time) (*SealAuditFreeze, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("冻结记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	unfreezer = strings.TrimSpace(unfreezer)
	rectifyNote = strings.TrimSpace(rectifyNote)
	if unfreezerID == 0 || unfreezer == "" {
		return nil, invalid("无法识别当前解封复核人身份")
	}
	if rectifyNote == "" {
		return nil, invalid("解封整改说明不能为空")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated SealAuditFreeze
	err := db.Transaction(func(tx *gorm.DB) error {
		var meta SealAuditFreeze
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuditFreeze{}), "plant_id", plantIDs).
			First(&meta, id).Error; err != nil {
			return err
		}

		// 统一加锁顺序：先锁父表 OrgSeal，再锁子表 SealAuditFreeze。
		var seal OrgSeal
		if err := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.SealID, meta.PlantID).
			First(&seal).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("关联印章不存在或不属于当前厂站")
			}
			return err
		}

		var freeze SealAuditFreeze
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuditFreeze{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND plant_id = ?", meta.ID, meta.PlantID).
			First(&freeze).Error; err != nil {
			return err
		}
		if freeze.Status != FreezeStatusPending {
			return conflict("该审计冻结记录已解封或状态已变化")
		}
		if sameActorStrict(unfreezerID, freeze.ReporterUserID, unfreezer, freeze.Reporter) {
			return invalid("异人解封门禁：解封复核人与冻结上报人必须为不同人员")
		}

		unfrozenAt := now.UTC()
		res := httputil.ApplyPlantScope(tx.Model(&SealAuditFreeze{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", freeze.ID, freeze.PlantID, FreezeStatusPending).
			Updates(map[string]any{
				"status":            FreezeStatusUnfrozen,
				"unfreezer":         unfreezer,
				"unfreezer_user_id": unfreezerID,
				"rectify_note":      rectifyNote,
				"unfrozen_at":       &unfrozenAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("冻结记录状态已变化，无法重复解封")
		}

		var remainPending int64
		if err := httputil.ApplyPlantScope(tx.Model(&SealAuditFreeze{}), "plant_id", plantIDs).
			Where("seal_id = ? AND plant_id = ? AND status = ?", freeze.SealID, freeze.PlantID, FreezeStatusPending).
			Count(&remainPending).Error; err != nil {
			return err
		}
		if remainPending == 0 && seal.Status == SealStatusFrozen {
			sealRes := httputil.ApplyPlantScope(tx.Model(&OrgSeal{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", seal.ID, seal.PlantID, SealStatusFrozen).
				Update("status", SealStatusActive)
			if sealRes.Error != nil {
				return sealRes.Error
			}
			if sealRes.RowsAffected != 1 {
				return conflict("印章状态已变化，无法恢复在管正常")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&SealAuditFreeze{}), "plant_id", plantIDs).
			First(&updated, freeze.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
