package aivoiceops

import (
	"errors"
	"fmt"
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

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// writeMu 配合事务行锁（严格全局锁序：VoiceScript -> OutboundTask -> CallComplaint -> ScriptResumeReq）
// 削峰并序列化 SQLite 单写连接，核心一致性由事务行锁与条件原子更新共同保证。
var writeMu sync.Mutex

// EnsureSchema 初始化水务 96xxx AI 语音客服管控领域四张表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&VoiceScript{}, &OutboundTask{}, &CallComplaint{}, &ScriptResumeReq{})
}

func validSceneType(s string) bool {
	switch strings.TrimSpace(s) {
	case SceneOutageNotice, SceneBillReminder, SceneQualityVisit, SceneFloodAlert:
		return true
	default:
		return false
	}
}

func validSeverity(s string) bool {
	switch strings.TrimSpace(s) {
	case SeverityMinor, SeverityMajor:
		return true
	default:
		return false
	}
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && !t.IsZero() && t.After(now.Add(time.Minute))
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

func checkMaxRune(label, v string, maxLen int) error {
	if utf8.RuneCountInString(v) > maxLen {
		return invalid(label + "长度超出限制")
	}
	return nil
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

// CreateScript 登记 AI 语音外呼话术模板，服务端强制按 Unicode 字符数校验 [20, 500] 并持久化 char_len，严禁信任客户端长度。
func CreateScript(db *gorm.DB, row *VoiceScript, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("话术模板参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ScriptCode = strings.TrimSpace(row.ScriptCode)
	row.SceneType = strings.TrimSpace(row.SceneType)
	row.Content = strings.TrimSpace(row.Content)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.ScriptCode == "" || utf8.RuneCountInString(row.ScriptCode) > 64 {
		return invalid("话术编码不能为空且不超过64个字符")
	}
	if !validSceneType(row.SceneType) {
		return invalid("外呼场景无效，须为停水抢修通知、水费账单提醒、水质公开回访或应急防汛叫应")
	}
	runeLen := utf8.RuneCountInString(row.Content)
	if runeLen < MinScriptRuneLen || runeLen > MaxScriptRuneLen {
		return invalid(fmt.Sprintf("话术正文字符数必须在 %d 至 %d 字之间（当前 %d 字）", MinScriptRuneLen, MaxScriptRuneLen, runeLen))
	}
	if row.DailyCap < 1 {
		return invalid("单日外呼配额上限必须大于等于 1")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前话术创建人身份")
	}
	if err := checkMaxRune("话术创建人姓名", row.Creator, 64); err != nil {
		return err
	}

	row.ID = 0
	row.CharLen = runeLen
	row.UsedToday = 0
	row.Status = ScriptStatusPending
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("话术编码已存在，请勿重复提交")
		}
		return err
	}
	return nil
}

// ApproveScript 异人双签审签话术模板生效；仅待审签状态可操作，审批人须不同于创建人，校验 RowsAffected == 1。
func ApproveScript(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*VoiceScript, error) {
	return reviewScript(db, id, plantIDs, approver, approverUserID, reviewNote, ScriptStatusActive, now)
}

// RejectScript 异人双签驳回待审签话术模板；审批人须不同于创建人，校验 RowsAffected == 1。
func RejectScript(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*VoiceScript, error) {
	return reviewScript(db, id, plantIDs, approver, approverUserID, reviewNote, ScriptStatusRejected, now)
}

func reviewScript(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, targetStatus string, now time.Time) (*VoiceScript, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("话术编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUserID == 0 || approver == "" {
		return nil, invalid("无法识别当前话术审签人身份")
	}
	if err := checkMaxRune("话术审签人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated VoiceScript
	err := db.Transaction(func(tx *gorm.DB) error {
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ?", id).Error; err != nil {
			return err
		}
		if script.Status != ScriptStatusPending {
			return conflict("仅待审签状态的话术允许执行审签或驳回")
		}
		if sameActor(approverUserID, script.CreatorUserID, approver, script.Creator) {
			return invalid("话术审签人与创建人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", script.ID, script.PlantID, ScriptStatusPending).
			Updates(map[string]any{
				"status":           targetStatus,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("话术审签状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", script.ID, script.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateOutboundTask 下发批量 AI 语音外呼任务单：强制防扰民时段红线与事务内原子日配额扣减。
// 严格遵循全局锁序：VoiceScript -> OutboundTask。
func CreateOutboundTask(db *gorm.DB, row *OutboundTask, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("外呼任务参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.TaskNo = strings.TrimSpace(row.TaskNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ScriptID == 0 || row.TaskNo == "" || utf8.RuneCountInString(row.TaskNo) > 64 {
		return invalid("关联话术与外呼任务单号不能为空且单号不超过64个字符")
	}
	if row.TargetCount < 1 {
		return invalid("外呼目标户数必须大于等于 1")
	}
	if row.CallWindowHour < 0 || row.CallWindowHour > 23 {
		return invalid("外呼拨打时段小时必须在 0 至 23 之间")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前外呼任务下发人身份")
	}
	if err := checkMaxRune("外呼任务下发人姓名", row.Creator, 64); err != nil {
		return err
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.ScheduledAt == nil || row.ScheduledAt.IsZero() {
		ts := now
		row.ScheduledAt = &ts
	} else {
		ts := row.ScheduledAt.UTC()
		if isFuture(&ts, now) {
			return invalid("任务下发时间不得晚于当前时间")
		}
		row.ScheduledAt = &ts
	}

	row.ID = 0
	row.Status = TaskStatusDispatched

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", row.ScriptID, row.PlantID).Error; err != nil {
			return err
		}
		if script.Status != ScriptStatusActive {
			return conflict("仅已生效状态的话术允许下发 AI 语音外呼任务")
		}
		if script.SceneType != SceneFloodAlert && (row.CallWindowHour < DayWindowStartHour || row.CallWindowHour > DayWindowEndHour) {
			return invalid("非应急防汛叫应场景严禁夜间（22:00-次日07:59）拨打，仅允许 08:00-21:59 时段外呼")
		}
		if script.UsedToday < 0 || row.TargetCount > script.DailyCap-script.UsedToday {
			return conflict(fmt.Sprintf("话术当日剩余外呼配额不足（已用 %d / 上限 %d，本次申请 %d）", script.UsedToday, script.DailyCap, row.TargetCount))
		}

		// Go 端计算字面量 newUsed，禁止 MySQL UPDATE SET 多列相互引用，并在 WHERE 子句原子复核配额与状态。
		newUsed := script.UsedToday + row.TargetCount
		res := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND used_today = ? AND used_today + ? <= daily_cap",
				script.ID, script.PlantID, ScriptStatusActive, script.UsedToday, row.TargetCount).
			Update("used_today", newUsed)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("话术当日配额扣减或状态更新冲突，禁止超发外呼")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("外呼任务单号已存在，请勿重复提交")
			}
			return err
		}
		return nil
	})
}

// CreateComplaint 上报市民投诉单；若级别为重大骚扰或幻觉，事务内按 VoiceScript -> OutboundTask -> CallComplaint 锁序
// 持久化投诉单不回滚，并原子将话术置为投诉熔断停呼且单调推进 last_lock_id 与 last_lock_at。
func CreateComplaint(db *gorm.DB, row *CallComplaint, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("投诉单参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ComplaintNo = strings.TrimSpace(row.ComplaintNo)
	row.Severity = strings.TrimSpace(row.Severity)
	row.Detail = strings.TrimSpace(row.Detail)
	row.Reporter = strings.TrimSpace(row.Reporter)

	if row.ScriptID == 0 || row.ComplaintNo == "" || utf8.RuneCountInString(row.ComplaintNo) > 64 {
		return invalid("关联话术与投诉单号不能为空且单号不超过64个字符")
	}
	if !validSeverity(row.Severity) {
		return invalid("投诉严重级别无效，须为一般建议或重大骚扰或幻觉")
	}
	if row.Detail == "" {
		return invalid("市民投诉详情不能为空")
	}
	if row.ReporterUserID == 0 || row.Reporter == "" {
		return invalid("无法识别当前投诉上报人身份")
	}
	if err := checkMaxRune("投诉上报人姓名", row.Reporter, 64); err != nil {
		return err
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.ReportedAt == nil || row.ReportedAt.IsZero() {
		ts := now
		row.ReportedAt = &ts
	} else {
		ts := row.ReportedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("投诉上报时间不得晚于当前时间")
		}
		row.ReportedAt = &ts
	}

	row.ID = 0
	row.Status = ComplaintStatusPending
	row.Closer = ""
	row.CloserUserID = 0
	row.ClosedAt = nil
	row.CloseNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：VoiceScript -> OutboundTask -> CallComplaint
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", row.ScriptID, row.PlantID).Error; err != nil {
			return err
		}
		if script.Status != ScriptStatusActive && script.Status != ScriptStatusTripped {
			return conflict("仅已生效或投诉熔断停呼状态的话术允许登记市民外呼投诉")
		}

		if row.TaskID > 0 {
			var task OutboundTask
			if err := httputil.ApplyPlantScope(tx.Model(&OutboundTask{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&task, "id = ? AND plant_id = ?", row.TaskID, row.PlantID).Error; err != nil {
				return err
			}
			if task.ScriptID != script.ID {
				return invalid("所选外呼任务单与关联话术不匹配")
			}
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("投诉单号已存在，请勿重复提交")
			}
			return err
		}

		if row.Severity == SeverityMajor {
			nextLockAt := row.ReportedAt.UTC()
			if script.LastLockAt != nil && script.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = script.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status IN ?", script.ID, script.PlantID, []string{ScriptStatusActive, ScriptStatusTripped}).
				Updates(map[string]any{
					"status":              ScriptStatusTripped,
					"last_lock_id":        row.ID,
					"last_lock_at":        nextLockAt,
					"last_locker":         row.Reporter,
					"last_locker_user_id": row.ReporterUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("话术投诉熔断状态更新冲突")
			}
		}
		return nil
	})
}

// CloseComplaint 异人双签核销市民投诉闭环；核销人须不同于上报人，校验 RowsAffected == 1。
func CloseComplaint(db *gorm.DB, id uint, plantIDs []uint, closer string, closerUserID uint, closeNote string, now time.Time) (*CallComplaint, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("投诉单编号无效")
	}
	closer = strings.TrimSpace(closer)
	closeNote = strings.TrimSpace(closeNote)
	if closerUserID == 0 || closer == "" {
		return nil, invalid("无法识别当前投诉核销人身份")
	}
	if err := checkMaxRune("投诉核销人姓名", closer, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外探测获取 script_id，确保事务首条 SQL 为父表 VoiceScript FOR UPDATE 当前读。
	var probe CallComplaint
	if err := httputil.ApplyPlantScope(db.Model(&CallComplaint{}), "plant_id", plantIDs).
		Select("id", "plant_id", "script_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated CallComplaint
	err := db.Transaction(func(tx *gorm.DB) error {
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", probe.ScriptID, probe.PlantID).Error; err != nil {
			return err
		}

		var comp CallComplaint
		if err := httputil.ApplyPlantScope(tx.Model(&CallComplaint{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&comp, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if comp.ScriptID != script.ID {
			return conflict("投诉单与话术归属关系不一致")
		}
		if comp.Status != ComplaintStatusPending {
			return conflict("投诉单当前非待核查状态，不可重复核销")
		}
		if sameActor(closerUserID, comp.ReporterUserID, closer, comp.Reporter) {
			return invalid("投诉核销人与上报人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&CallComplaint{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", comp.ID, comp.PlantID, ComplaintStatusPending).
			Updates(map[string]any{
				"status":         ComplaintStatusClosed,
				"closer":         closer,
				"closer_user_id": closerUserID,
				"closed_at":      now,
				"close_note":     closeNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("投诉核销状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&CallComplaint{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", comp.ID, comp.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateResumeReq 提交熔断话术整改复呼审批单；仅投诉熔断停呼话术允许提交，拦截同 script_id 重复待审批单。
func CreateResumeReq(db *gorm.DB, row *ScriptResumeReq, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("复呼申请参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.RectifyNote = strings.TrimSpace(row.RectifyNote)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.ScriptID == 0 || row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("关联话术与复呼申请单号不能为空且单号不超过64个字符")
	}
	if row.RectifyNote == "" {
		return invalid("话术整改说明不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前复呼申请人身份")
	}
	if err := checkMaxRune("复呼申请人姓名", row.Creator, 64); err != nil {
		return err
	}

	row.ID = 0
	row.Status = ResumeStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：VoiceScript -> ScriptResumeReq
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", row.ScriptID, row.PlantID).Error; err != nil {
			return err
		}
		if script.Status != ScriptStatusTripped {
			return conflict("仅处于投诉熔断停呼状态的话术允许提交整改复呼申请")
		}

		var pending []ScriptResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND script_id = ? AND status = ?", row.PlantID, script.ID, ResumeStatusPending).
			Find(&pending).Error; err != nil {
			return err
		}
		if len(pending) > 0 {
			return conflict("该熔断话术已存在待审批的复呼申请单，禁止重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("复呼申请单号已存在，请勿重复提交")
			}
			return err
		}
		return nil
	})
}

// ApproveResumeReq 核准熔断话术整改复呼：按 VoiceScript -> CallComplaint -> ScriptResumeReq 锁序校验
// 无任何待核查投诉且最新投诉必为已核销闭环，严格三方异人双签（审批人 != 申请人 且 != 熔断触发人），原子恢复话术为已生效。
func ApproveResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*ScriptResumeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("复呼申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUserID == 0 || approver == "" {
		return nil, invalid("无法识别当前复呼审批人身份")
	}
	if err := checkMaxRune("复呼审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外探测获取 script_id，确保事务首条 SQL 为父表 VoiceScript FOR UPDATE 当前读。
	var probe ScriptResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "script_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated ScriptResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", probe.ScriptID, probe.PlantID).Error; err != nil {
			return err
		}

		var complaints []CallComplaint
		if err := httputil.ApplyPlantScope(tx.Model(&CallComplaint{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND script_id = ?", probe.PlantID, script.ID).
			Order("id ASC").
			Find(&complaints).Error; err != nil {
			return err
		}

		var req ScriptResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.ScriptID != script.ID {
			return conflict("复呼申请与话术归属关系不一致")
		}
		if req.Status != ResumeStatusPending {
			return conflict("复呼申请单当前非待审批状态，不可重复审批")
		}
		if script.Status != ScriptStatusTripped {
			return conflict("话术当前非投诉熔断停呼状态，无法执行核准复呼")
		}
		if script.LastLockID == 0 {
			return conflict("话术缺少有效的熔断锁定基线，禁止核准复呼")
		}
		if len(complaints) == 0 {
			return conflict("未检索到该熔断话术对应的闭环投诉记录，禁止核准复呼")
		}
		latestComp := complaints[0]
		foundLockComplaint := false
		for _, comp := range complaints {
			if comp.ID > latestComp.ID {
				latestComp = comp
			}
			if comp.Status == ComplaintStatusPending {
				return conflict("该话术下仍存在待核查投诉，必须全部核销闭环后方可核准复呼")
			}
			if comp.ID == script.LastLockID {
				if comp.Status != ComplaintStatusClosed {
					return conflict("触发熔断的投诉单尚未核销闭环，禁止核准复呼")
				}
				foundLockComplaint = true
			}
		}
		if latestComp.Status != ComplaintStatusClosed {
			return conflict("该话术最新一条投诉尚未核销闭环，禁止核准复呼")
		}
		if !foundLockComplaint {
			return conflict("触发熔断的关联投诉记录缺失或未闭环，禁止核准复呼")
		}

		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("复呼审批人与复呼申请人必须为不同人员")
		}
		if sameActor(approverUserID, script.LastLockerUserID, approver, script.LastLocker) {
			return invalid("复呼审批人与熔断触发人必须为不同人员（三方异人双签约束）")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, ResumeStatusPending).
			Updates(map[string]any{
				"status":           ResumeStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("复呼申请单状态已变化，请刷新后重试")
		}

		resScript := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", script.ID, script.PlantID, ScriptStatusTripped).
			Update("status", ScriptStatusActive)
		if resScript.Error != nil {
			return resScript.Error
		}
		if resScript.RowsAffected != 1 {
			return conflict("话术恢复已生效状态冲突")
		}

		return httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectResumeReq 异人驳回熔断话术整改复呼申请，审批人须不同于申请人，校验 RowsAffected == 1。
func RejectResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reviewNote string, now time.Time) (*ScriptResumeReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	if id == 0 {
		return nil, invalid("复呼申请单编号无效")
	}
	approver = strings.TrimSpace(approver)
	reviewNote = strings.TrimSpace(reviewNote)
	if approverUserID == 0 || approver == "" {
		return nil, invalid("无法识别当前复呼驳回人身份")
	}
	if err := checkMaxRune("复呼驳回人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var probe ScriptResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "script_id").
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated ScriptResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		var script VoiceScript
		if err := httputil.ApplyPlantScope(tx.Model(&VoiceScript{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&script, "id = ? AND plant_id = ?", probe.ScriptID, probe.PlantID).Error; err != nil {
			return err
		}

		var req ScriptResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.ScriptID != script.ID {
			return conflict("复呼申请与话术归属关系不一致")
		}
		if req.Status != ResumeStatusPending {
			return conflict("复呼申请单当前非待审批状态，不可驳回")
		}
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("复呼驳回人与复呼申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, ResumeStatusPending).
			Updates(map[string]any{
				"status":           ResumeStatusRejected,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      now,
				"review_note":      reviewNote,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("复呼申请单状态已变化，请刷新后重试")
		}

		return httputil.ApplyPlantScope(tx.Model(&ScriptResumeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ? AND plant_id = ?", req.ID, req.PlantID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
