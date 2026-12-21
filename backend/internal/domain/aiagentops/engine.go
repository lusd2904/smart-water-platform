package aiagentops

import (
	"errors"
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
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }

// 进程内写锁仅用于削峰与 SQLite 单写连接序列化，核心一致性由事务行锁与条件更新保证。
var writeMu sync.Mutex

// EnsureSchema 初始化水务 AI 智能体安全管控领域表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&AgentProfile{}, &AgentToolGrant{}, &AgentInvokeAudit{}, &PromptIncident{})
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 || id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validDomainRole(r string) bool {
	switch r {
	case RoleSupplyDispatch, RoleWwtpDosing, RoleHotlineSeat, RoleDataWarehouse:
		return true
	default:
		return false
	}
}

func validRiskLevel(r string) bool {
	return r == RiskReadOnly || r == RiskHighWrite
}

func validAttackType(t string) bool {
	switch t {
	case AttackPromptInjection, AttackUnauthorizedPump, AttackMaskBypass:
		return true
	default:
		return false
	}
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint") || strings.Contains(msg, "error 1062")
}

// CreateProfile 备案水务 AI 智能体档案，校验日令牌上限 > 0，服务端强制初始化剩余令牌与运行中状态。
func CreateProfile(db *gorm.DB, row *AgentProfile) error {
	if db == nil || row == nil {
		return invalid("智能体档案参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.AgentCode = strings.TrimSpace(row.AgentCode)
	row.AgentName = strings.TrimSpace(row.AgentName)
	row.DomainRole = strings.TrimSpace(row.DomainRole)
	if row.AgentCode == "" || utf8.RuneCountInString(row.AgentCode) > 64 || row.AgentName == "" || utf8.RuneCountInString(row.AgentName) > 128 {
		return invalid("智能体编码与名称不能为空且不可超长")
	}
	if !validDomainRole(row.DomainRole) {
		return invalid("业务角色必须为供水调度助手、污水加药顾问、热线客服坐席或数仓问数助手")
	}
	if row.DailyTokenLimit <= 0 {
		return invalid("每日令牌配额上限必须大于 0")
	}

	row.ID = 0
	row.RemainingTokens = row.DailyTokenLimit
	row.Status = AgentStatusRunning

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateToolGrant 发起智能体工具白名单备案申请（待双签）；同 (plant_id, agent_id, tool_code) 唯一。
func CreateToolGrant(db *gorm.DB, row *AgentToolGrant) error {
	if db == nil || row == nil {
		return invalid("工具授权参数无效")
	}
	if row.PlantID == 0 || row.AgentID == 0 {
		return invalid("厂站或智能体编号无效")
	}
	row.GrantNo = strings.TrimSpace(row.GrantNo)
	row.ToolCode = strings.TrimSpace(row.ToolCode)
	row.ToolName = strings.TrimSpace(row.ToolName)
	row.RiskLevel = strings.TrimSpace(row.RiskLevel)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.GrantNo == "" || utf8.RuneCountInString(row.GrantNo) > 64 || row.ToolCode == "" || utf8.RuneCountInString(row.ToolCode) > 64 || row.ToolName == "" || utf8.RuneCountInString(row.ToolName) > 128 {
		return invalid("授权单号、工具编码与工具名称不能为空且不可超长")
	}
	if !validRiskLevel(row.RiskLevel) {
		return invalid("工具风险等级必须为只读查询或高危控写")
	}
	if row.Proposer == "" || utf8.RuneCountInString(row.Proposer) > 64 || row.ProposerUserID == 0 {
		return invalid("无法识别当前工具授权申请人或姓名超长")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var agent AgentProfile
		if err := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&agent, "id = ? AND plant_id = ?", row.AgentID, row.PlantID).Error; err != nil {
			return err
		}
		if agent.Status == AgentStatusOffline {
			return invalid("智能体已下线，禁止新增工具授权申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = GrantStatusPending
		return tx.Create(row).Error
	})
}

// ApproveToolGrant 异人双签审批工具白名单；事务内行锁智能体校验运行中，校验异人并条件更新 RowsAffected == 1。
func ApproveToolGrant(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*AgentToolGrant, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("工具授权编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || utf8.RuneCountInString(approver) > 64 || approverID == 0 {
		return nil, invalid("无法识别当前工具双签审批人或姓名超长")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外仅查父键 AgentID/PlantID，杜绝 MySQL REPEATABLE READ 事务首条无锁读固化 ReadView。
	var meta AgentToolGrant
	if err := httputil.ApplyPlantScope(db.Model(&AgentToolGrant{}), "plant_id", plantIDs).
		Select("id", "plant_id", "agent_id").
		First(&meta, id).Error; err != nil {
		return nil, err
	}

	var updated AgentToolGrant
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一先锁智能体再锁工具授权，保持全领域父->子锁序一致，避免死锁。
		var agent AgentProfile
		if err := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&agent, "id = ? AND plant_id = ?", meta.AgentID, meta.PlantID).Error; err != nil {
			return err
		}
		if agent.Status != AgentStatusRunning {
			return invalid("仅运行中状态的智能体允许审批工具白名单授权")
		}

		var grant AgentToolGrant
		if err := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&grant, "id = ? AND plant_id = ?", meta.ID, meta.PlantID).Error; err != nil {
			return err
		}
		if grant.AgentID != agent.ID {
			return invalid("工具授权归属智能体已变化，禁止审批")
		}
		if grant.Status != GrantStatusPending {
			return invalid("工具授权状态已变化，无法重复审批")
		}
		if sameActor(approverID, grant.ProposerUserID, approver, grant.Proposer) {
			return invalid("工具白名单双签审批人必须与申请人为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusPending).
			Updates(map[string]any{
				"status":           GrantStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工具授权审批状态更新冲突")
		}

		return httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RevokeToolGrant 吊销已授权的工具白名单，条件更新 status='已授权' -> '已吊销' 并校验 RowsAffected == 1。
func RevokeToolGrant(db *gorm.DB, id uint, plantIDs []uint) (*AgentToolGrant, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("工具授权编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated AgentToolGrant
	err := db.Transaction(func(tx *gorm.DB) error {
		var grant AgentToolGrant
		if err := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&grant, id).Error; err != nil {
			return err
		}
		if grant.Status != GrantStatusApproved {
			return invalid("仅已授权状态的工具白名单允许执行吊销")
		}

		res := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", grant.ID, grant.PlantID, GrantStatusApproved).
			Update("status", GrantStatusRevoked)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工具授权吊销状态更新冲突")
		}

		return httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", plantIDs).
			First(&updated, grant.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateInvoke 校验同厂站已授权工具，并在事务内执行原子令牌余额扣减（防熔断继续执行与并发超扣负值）。
func CreateInvoke(db *gorm.DB, row *AgentInvokeAudit, now time.Time) (*AgentInvokeAudit, error) {
	if db == nil || row == nil {
		return nil, invalid("工具调用审计参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.PlantID == 0 || row.AgentID == 0 || row.GrantID == 0 {
		return nil, invalid("厂站、智能体或工具授权编号无效")
	}
	row.InvokeNo = strings.TrimSpace(row.InvokeNo)
	row.PromptSummary = strings.TrimSpace(row.PromptSummary)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.InvokeNo == "" || utf8.RuneCountInString(row.InvokeNo) > 64 {
		return nil, invalid("调用单号不能为空且不可超长")
	}
	if row.TokenCost <= 0 {
		return nil, invalid("本次调用令牌消耗必须大于 0")
	}
	if row.Operator == "" || utf8.RuneCountInString(row.Operator) > 64 || row.OperatorUserID == 0 {
		return nil, invalid("无法识别当前调用操作人或姓名超长")
	}
	if row.InvokedAt == nil || row.InvokedAt.IsZero() {
		t := now
		row.InvokedAt = &t
	} else {
		if isFuture(row.InvokedAt, now) {
			return nil, invalid("工具调用时间不得晚于当前时间")
		}
		t := row.InvokedAt.UTC()
		row.InvokedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	err := db.Transaction(func(tx *gorm.DB) error {
		var agent AgentProfile
		if err := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&agent, "id = ? AND plant_id = ?", row.AgentID, row.PlantID).Error; err != nil {
			return err
		}
		if agent.Status != AgentStatusRunning {
			return invalid("智能体处于安全熔断或已下线状态，禁止执行工具调用")
		}

		var grant AgentToolGrant
		if err := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&grant, "id = ? AND plant_id = ?", row.GrantID, row.PlantID).Error; err != nil {
			return err
		}
		if grant.AgentID != agent.ID {
			return invalid("工具授权与指定智能体不匹配，禁止越权调用")
		}
		if grant.Status != GrantStatusApproved {
			return invalid("工具未获得双签授权或已被吊销，禁止调用")
		}

		res := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status = ? AND remaining_tokens >= ?",
				agent.ID, row.PlantID, AgentStatusRunning, row.TokenCost).
			Update("remaining_tokens", gorm.Expr("remaining_tokens - ?", row.TokenCost))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("智能体当日剩余令牌不足或运行状态已变更，禁止超额调用")
		}

		row.ID = 0
		return tx.Create(row).Error
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

// ReportIncident 上报提示词注入或越权安全事件并自动熔断智能体；若为越权控泵则同事务吊销全部已授权高危控写工具。
func ReportIncident(db *gorm.DB, row *PromptIncident, now time.Time) (*PromptIncident, int64, error) {
	if db == nil || row == nil {
		return nil, 0, invalid("安全事件参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.PlantID == 0 || row.AgentID == 0 {
		return nil, 0, invalid("厂站或智能体编号无效")
	}
	row.IncidentNo = strings.TrimSpace(row.IncidentNo)
	row.AttackType = strings.TrimSpace(row.AttackType)
	row.Evidence = strings.TrimSpace(row.Evidence)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.IncidentNo == "" || utf8.RuneCountInString(row.IncidentNo) > 64 {
		return nil, 0, invalid("事件单号不能为空且不可超长")
	}
	if !validAttackType(row.AttackType) {
		return nil, 0, invalid("攻击类型必须为提示词注入、越权控泵或敏感脱敏绕过")
	}
	if row.Evidence == "" {
		return nil, 0, invalid("安全事件证据摘要不能为空")
	}
	if row.Reporter == "" || utf8.RuneCountInString(row.Reporter) > 64 || row.ReporterUserID == 0 {
		return nil, 0, invalid("无法识别当前安全事件上报人或姓名超长")
	}
	if row.DetectedAt == nil || row.DetectedAt.IsZero() {
		t := now
		row.DetectedAt = &t
	} else {
		if isFuture(row.DetectedAt, now) {
			return nil, 0, invalid("事件发现时间不得晚于当前时间")
		}
		t := row.DetectedAt.UTC()
		row.DetectedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var revokedCount int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var agent AgentProfile
		if err := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&agent, "id = ? AND plant_id = ?", row.AgentID, row.PlantID).Error; err != nil {
			return err
		}
		if agent.Status == AgentStatusOffline {
			return invalid("智能体已下线，无法触发安全熔断")
		}

		row.ID = 0
		row.Unfreezer = ""
		row.UnfreezerUserID = 0
		row.FixSummary = ""
		row.UnfrozenAt = nil
		row.Status = IncidentStatusOpen
		if err := tx.Create(row).Error; err != nil {
			return err
		}

		resAgent := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status <> ?", agent.ID, row.PlantID, AgentStatusOffline).
			Update("status", AgentStatusFrozen)
		if resAgent.Error != nil {
			return resAgent.Error
		}
		if resAgent.RowsAffected != 1 {
			return invalid("智能体安全熔断状态更新冲突")
		}

		if row.AttackType == AttackUnauthorizedPump {
			resRevoke := httputil.ApplyPlantScope(tx.Model(&AgentToolGrant{}), "plant_id", []uint{row.PlantID}).
				Where("agent_id = ? AND plant_id = ? AND risk_level = ? AND status = ?",
					agent.ID, row.PlantID, RiskHighWrite, GrantStatusApproved).
				Update("status", GrantStatusRevoked)
			if resRevoke.Error != nil {
				return resRevoke.Error
			}
			revokedCount = resRevoke.RowsAffected
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return row, revokedCount, nil
}

// UnfreezeIncident 执行安全事件异人复核解封；仅当同智能体无其他熔断待核事件时才恢复运行中。
func UnfreezeIncident(db *gorm.DB, id uint, plantIDs []uint, unfreezer string, unfreezerID uint, fixSummary string, now time.Time) (*PromptIncident, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("安全事件编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	unfreezer = strings.TrimSpace(unfreezer)
	fixSummary = strings.TrimSpace(fixSummary)
	if unfreezer == "" || utf8.RuneCountInString(unfreezer) > 64 || unfreezerID == 0 {
		return nil, invalid("无法识别当前复核解封人或姓名超长")
	}
	if fixSummary == "" {
		return nil, invalid("安全整改说明不能为空")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	// 事务外仅查父键 AgentID/PlantID，杜绝 MySQL REPEATABLE READ 事务首条无锁读固化 ReadView。
	var meta PromptIncident
	if err := httputil.ApplyPlantScope(db.Model(&PromptIncident{}), "plant_id", plantIDs).
		Select("id", "plant_id", "agent_id").
		First(&meta, id).Error; err != nil {
		return nil, err
	}

	var updated PromptIncident
	err := db.Transaction(func(tx *gorm.DB) error {
		// 先锁智能体再锁事件，与 ReportIncident 保持严格父->子一致锁序。
		var agent AgentProfile
		if err := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&agent, "id = ? AND plant_id = ?", meta.AgentID, meta.PlantID).Error; err != nil {
			return err
		}

		var inc PromptIncident
		if err := httputil.ApplyPlantScope(tx.Model(&PromptIncident{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&inc, "id = ? AND plant_id = ?", meta.ID, meta.PlantID).Error; err != nil {
			return err
		}
		if inc.AgentID != agent.ID {
			return invalid("安全事件归属智能体已变化，禁止解封")
		}
		if inc.Status != IncidentStatusOpen {
			return invalid("安全事件已解封，无法重复操作")
		}
		if sameActor(unfreezerID, inc.ReporterUserID, unfreezer, inc.Reporter) {
			return invalid("安全事件复核解封人必须与上报人为不同人员")
		}

		resInc := httputil.ApplyPlantScope(tx.Model(&PromptIncident{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", inc.ID, inc.PlantID, IncidentStatusOpen).
			Updates(map[string]any{
				"status":            IncidentStatusUnfrozen,
				"unfreezer":         unfreezer,
				"unfreezer_user_id": unfreezerID,
				"fix_summary":       fixSummary,
				"unfrozen_at":       now,
			})
		if resInc.Error != nil {
			return resInc.Error
		}
		if resInc.RowsAffected != 1 {
			return invalid("安全事件解封状态更新冲突")
		}

		// FOR UPDATE 当前读统计剩余活跃熔断事件，避免 MySQL 快照读漏见并发新增熔断而误恢复运行中。
		var remainRows []PromptIncident
		if err := httputil.ApplyPlantScope(tx.Model(&PromptIncident{}), "plant_id", []uint{inc.PlantID}).
			Select("id").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("agent_id = ? AND plant_id = ? AND status = ?", inc.AgentID, inc.PlantID, IncidentStatusOpen).
			Find(&remainRows).Error; err != nil {
			return err
		}
		if len(remainRows) == 0 && agent.Status == AgentStatusFrozen {
			resAgent := httputil.ApplyPlantScope(tx.Model(&AgentProfile{}), "plant_id", []uint{inc.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ?", agent.ID, inc.PlantID, AgentStatusFrozen).
				Update("status", AgentStatusRunning)
			if resAgent.Error != nil {
				return resAgent.Error
			}
			if resAgent.RowsAffected != 1 {
				return invalid("智能体恢复运行状态冲突")
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&PromptIncident{}), "plant_id", plantIDs).
			First(&updated, inc.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
