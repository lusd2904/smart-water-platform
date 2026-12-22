package ruralsource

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
	// 水源类型枚举。
	SourceTypeStream    = "山溪引水"
	SourceTypeWell      = "深井地下水"
	SourceTypeReservoir = "小水库水源"

	// 水源地管控状态。
	StatusSourceNormal  = "正常取水"
	StatusSourceStopped = "异常停取切备"
	StatusSourceBackup  = "备源保供中"

	// 备源保供方式枚举。
	BackupModeWell         = "启用备井"
	BackupModeInterconnect = "邻村管网互联"
	BackupModeTruck        = "应急运水车"

	// 备源切换保供令状态。
	StatusSwitchPending  = "待审批"
	StatusSwitchActive   = "保供执行中"
	StatusSwitchFinished = "已终止归档"
	StatusSwitchRejected = "已驳回"

	// 主水源恢复取水审批单状态。
	StatusResumePending  = "待审批"
	StatusResumeApproved = "已核准复取"
	StatusResumeRejected = "已驳回"

	// 原水快检异常红线阈值。
	MaxTurbidityNtu = 10.0
	MaxNh3nMgL      = 0.5

	// 业务数值合理上限（防极大有限值导致聚合溢出）。
	MaxDesignM3Day       = 1e8
	MaxSupplyM3Day       = 1e8
	MaxTurbidityNtuLimit = 1e5
	MaxNh3nMgLLimit      = 1e5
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

// EnsureSchema 自动迁移 T85-02 农村集中供水水源地巡查停取切备与复取双签四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&RuralSource{}, &SourcePatrol{}, &BackupSwitchOrder{}, &SourceResumeReq{})
}

func validSourceType(v string) bool {
	switch strings.TrimSpace(v) {
	case SourceTypeStream, SourceTypeWell, SourceTypeReservoir:
		return true
	default:
		return false
	}
}

func validBackupMode(v string) bool {
	switch strings.TrimSpace(v) {
	case BackupModeWell, BackupModeInterconnect, BackupModeTruck:
		return true
	default:
		return false
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(idA, idB uint, nameA, nameB string) bool {
	if idA == 0 || idB == 0 {
		return true
	}
	if idA == idB {
		return true
	}
	a, b := strings.TrimSpace(nameA), strings.TrimSpace(nameB)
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
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "error 1062")
}

func normalizeNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

// CreateSource 登记农村集中供水水源地台账，服务端强制初始化状态为正常取水。
func CreateSource(db *gorm.DB, row *RuralSource, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 {
		return invalid("所属水厂不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.SourceCode = strings.TrimSpace(row.SourceCode)
	row.SourceName = strings.TrimSpace(row.SourceName)
	row.SourceType = strings.TrimSpace(row.SourceType)
	row.BackupSourceName = strings.TrimSpace(row.BackupSourceName)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.SourceCode == "" {
		return invalid("水源地编码不能为空")
	}
	if err := checkMaxRune("水源地编码", row.SourceCode, 64); err != nil {
		return err
	}
	if row.SourceName == "" {
		row.SourceName = row.SourceCode
	}
	if err := checkMaxRune("水源地名称", row.SourceName, 128); err != nil {
		return err
	}
	if !validSourceType(row.SourceType) {
		return invalid("水源类型无效，仅支持山溪引水、深井地下水或小水库水源")
	}
	if row.BackupSourceName == "" {
		return invalid("备用水源名称不能为空")
	}
	if err := checkMaxRune("备用水源名称", row.BackupSourceName, 128); err != nil {
		return err
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前建档人员身份")
	}
	if err := checkMaxRune("建档人员姓名", row.Creator, 64); err != nil {
		return err
	}
	if !isFinite(row.DesignM3Day) || row.DesignM3Day <= 0 {
		return invalid("设计日取水量必须大于 0")
	}
	if row.DesignM3Day > MaxDesignM3Day {
		return invalid("设计日取水量超出合理业务上限")
	}
	row.DesignM3Day = httputil.Round2(row.DesignM3Day)
	if !isFinite(row.DesignM3Day) || row.DesignM3Day <= 0 {
		return invalid("设计日取水量经两位小数舍入后必须大于 0")
	}
	if row.DesignM3Day > MaxDesignM3Day {
		return invalid("设计日取水量超出合理业务上限")
	}

	row.ID = 0
	row.Status = StatusSourceNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("水源地编码已存在")
		}
		return err
	}
	return nil
}

// CreatePatrol 录入水源地围网立标与原水快检巡查记录。
// 服务端按 !fence_intact || turbidity_ntu > 10.0 || nh3n_mg_l > 0.5 自动判定异常；
// 判定异常时事务内持久化落库不回滚，原子将水源置为异常停取切备并单调推进锁源基线。
func CreatePatrol(db *gorm.DB, row *SourcePatrol, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.SourceID == 0 {
		return invalid("所属水厂与水源地均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.PatrolNo = strings.TrimSpace(row.PatrolNo)
	row.Remark = strings.TrimSpace(row.Remark)
	row.Inspector = strings.TrimSpace(row.Inspector)
	if row.PatrolNo == "" {
		return invalid("巡查单号不能为空")
	}
	if err := checkMaxRune("巡查单号", row.PatrolNo, 64); err != nil {
		return err
	}
	if err := checkMaxRune("巡查说明", row.Remark, 255); err != nil {
		return err
	}
	if row.InspectorUserID == 0 || row.Inspector == "" {
		return invalid("无法识别当前巡查人员身份")
	}
	if err := checkMaxRune("巡查人员姓名", row.Inspector, 64); err != nil {
		return err
	}
	if !isFinite(row.TurbidityNtu) || row.TurbidityNtu < 0 {
		return invalid("原水浊度必须为非负有限数值")
	}
	if row.TurbidityNtu > MaxTurbidityNtuLimit {
		return invalid("原水浊度超出合理业务上限")
	}
	if !isFinite(row.Nh3nMgL) || row.Nh3nMgL < 0 {
		return invalid("原水氨氮浓度必须为非负有限数值")
	}
	if row.Nh3nMgL > MaxNh3nMgLLimit {
		return invalid("原水氨氮浓度超出合理业务上限")
	}
	row.TurbidityNtu = httputil.Round2(row.TurbidityNtu)
	row.Nh3nMgL = httputil.Round2(row.Nh3nMgL)
	if !isFinite(row.TurbidityNtu) || row.TurbidityNtu < 0 || !isFinite(row.Nh3nMgL) || row.Nh3nMgL < 0 {
		return invalid("原水浊度与氨氮浓度不得为负数")
	}
	if row.TurbidityNtu > MaxTurbidityNtuLimit || row.Nh3nMgL > MaxNh3nMgLLimit {
		return invalid("原水浊度或氨氮浓度超出合理业务上限")
	}

	nowUTC := normalizeNow(now)
	if row.PatrolledAt == nil || row.PatrolledAt.IsZero() {
		ts := nowUTC
		row.PatrolledAt = &ts
	} else {
		ts := row.PatrolledAt.UTC()
		if isFuture(&ts, nowUTC) {
			return invalid("巡查时间不得晚于当前时间")
		}
		row.PatrolledAt = &ts
	}

	row.ID = 0
	row.Abnormal = !row.FenceIntact || row.TurbidityNtu > MaxTurbidityNtu || row.Nh3nMgL > MaxNh3nMgL

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：RuralSource -> SourcePatrol
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("巡查单号已存在")
			}
			return err
		}
		if row.Abnormal {
			nextLockID := row.ID
			if source.LastLockID > nextLockID {
				nextLockID = source.LastLockID
			}
			nextLockAt := row.PatrolledAt.UTC()
			if source.LastLockAt != nil && !source.LastLockAt.IsZero() && source.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = source.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ?", source.ID, source.PlantID).
				Updates(map[string]any{
					"status":              StatusSourceStopped,
					"last_lock_id":        nextLockID,
					"last_lock_at":        &nextLockAt,
					"last_locker":         row.Inspector,
					"last_locker_user_id": row.InspectorUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("水源地停取锁源状态更新冲突，请刷新后重试")
			}
		}
		return nil
	})
}

// CreateSwitchOrder 发起备用水源切换/应急供水保供令。
// 仅非正常取水水源可发起，拦截同水源重复待审批切备单。
func CreateSwitchOrder(db *gorm.DB, row *BackupSwitchOrder, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.SourceID == 0 {
		return invalid("所属水厂与水源地均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.SwitchNo = strings.TrimSpace(row.SwitchNo)
	row.BackupMode = strings.TrimSpace(row.BackupMode)
	row.Remark = strings.TrimSpace(row.Remark)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.SwitchNo == "" {
		return invalid("切备保供令编号不能为空")
	}
	if err := checkMaxRune("切备保供令编号", row.SwitchNo, 64); err != nil {
		return err
	}
	if err := checkMaxRune("保供方案说明", row.Remark, 255); err != nil {
		return err
	}
	if !validBackupMode(row.BackupMode) {
		return invalid("备源保供方式无效，仅支持启用备井、邻村管网互联或应急运水车")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前切备申请人身份")
	}
	if err := checkMaxRune("切备申请人姓名", row.Creator, 64); err != nil {
		return err
	}
	if !isFinite(row.SupplyM3Day) || row.SupplyM3Day <= 0 {
		return invalid("应急保供日水量必须大于 0")
	}
	if row.SupplyM3Day > MaxSupplyM3Day {
		return invalid("应急保供日水量超出合理业务上限")
	}
	row.SupplyM3Day = httputil.Round2(row.SupplyM3Day)
	if !isFinite(row.SupplyM3Day) || row.SupplyM3Day <= 0 {
		return invalid("应急保供日水量经两位小数舍入后必须大于 0")
	}
	if row.SupplyM3Day > MaxSupplyM3Day {
		return invalid("应急保供日水量超出合理业务上限")
	}

	row.ID = 0
	row.Status = StatusSwitchPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.Finisher = ""
	row.FinisherUserID = 0
	row.FinishedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：RuralSource -> BackupSwitchOrder
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}
		if source.Status == StatusSourceNormal {
			return invalid("正常取水状态的水源地不允许发起应急切备保供令")
		}
		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND source_id = ? AND status = ?", row.PlantID, row.SourceID, StatusSwitchPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该水源地已存在待审批的备源切换保供令，请勿重复发起")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("切备保供令编号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveSwitchOrder 严格异人双签核准切备保供令，事务内按锁序 RuralSource -> BackupSwitchOrder
// 置切备单为保供执行中并推进水源为备源保供中（保留锁源基线字段）。
func ApproveSwitchOrder(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) (*BackupSwitchOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return nil, invalid("无法识别当前有效审批人身份")
	}
	if err := checkMaxRune("审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外定位 source_id/plant_id，确保事务首条 SQL 为父表 FOR UPDATE 当前读，避免 REPEATABLE READ 固化陈旧快照。
	var peek BackupSwitchOrder
	if err := httputil.ApplyPlantScope(db.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "source_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BackupSwitchOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", peek.SourceID, peek.PlantID).Error; err != nil {
			return err
		}

		var order BackupSwitchOrder
		if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ? AND source_id = ?", peek.ID, peek.PlantID, peek.SourceID).Error; err != nil {
			return err
		}
		if order.Status != StatusSwitchPending {
			return invalid("备源切换保供令当前状态不可核准")
		}
		if source.Status == StatusSourceNormal {
			return invalid("关联水源地已恢复正常取水，禁止核准应急切备保供令")
		}
		if sameActor(approverUserID, order.CreatorUserID, approver, order.Creator) {
			return invalid("切备审批人与申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, StatusSwitchPending).
			Updates(map[string]any{
				"status":           StatusSwitchActive,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("备源切换保供令状态已变化，请刷新后重试")
		}

		res = httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", source.ID, source.PlantID, StatusSourceNormal).
			Update("status", StatusSourceBackup)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("水源地状态已变化，推进备源保供失败")
		}

		order.Status = StatusSwitchActive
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

// RejectSwitchOrder 异人驳回待审批的备源切换保供令，校验 RowsAffected == 1。
func RejectSwitchOrder(db *gorm.DB, id uint, plantIDs []uint, actor string, actorUserID uint, reason string, now time.Time) (*BackupSwitchOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	actor = strings.TrimSpace(actor)
	if actorUserID == 0 || actor == "" {
		return nil, invalid("无法识别当前有效操作人身份")
	}
	if err := checkMaxRune("操作人姓名", actor, 64); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if err := checkMaxRune("驳回原因", reason, 255); err != nil {
		return nil, err
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek BackupSwitchOrder
	if err := httputil.ApplyPlantScope(db.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "source_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BackupSwitchOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", peek.SourceID, peek.PlantID).Error; err != nil {
			return err
		}

		var order BackupSwitchOrder
		if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ? AND source_id = ?", peek.ID, peek.PlantID, peek.SourceID).Error; err != nil {
			return err
		}
		if order.Status != StatusSwitchPending {
			return invalid("仅待审批状态的备源切换保供令允许驳回")
		}
		if sameActor(actorUserID, order.CreatorUserID, actor, order.Creator) {
			return invalid("切备驳回操作人与申请人必须为不同人员")
		}

		updates := map[string]any{
			"status":           StatusSwitchRejected,
			"approver":         actor,
			"approver_user_id": actorUserID,
			"approved_at":      &ts,
		}
		if reason != "" {
			updates["remark"] = reason
			order.Remark = reason
		}
		res := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, StatusSwitchPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("备源切换保供令状态已变化，请刷新后重试")
		}

		order.Status = StatusSwitchRejected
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

// FinishSwitchOrder 异人终止归档保供执行中的切备单，校验 RowsAffected == 1。
// 若该水源已无其他保供执行中切备单且当前处于备源保供中，则回退至异常停取切备（绝不恢复正常取水）。
func FinishSwitchOrder(db *gorm.DB, id uint, plantIDs []uint, actor string, actorUserID uint, remark string, now time.Time) (*BackupSwitchOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	actor = strings.TrimSpace(actor)
	if actorUserID == 0 || actor == "" {
		return nil, invalid("无法识别当前有效操作人身份")
	}
	if err := checkMaxRune("操作人姓名", actor, 64); err != nil {
		return nil, err
	}
	remark = strings.TrimSpace(remark)
	if err := checkMaxRune("归档备注", remark, 255); err != nil {
		return nil, err
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek BackupSwitchOrder
	if err := httputil.ApplyPlantScope(db.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "source_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated BackupSwitchOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", peek.SourceID, peek.PlantID).Error; err != nil {
			return err
		}

		var order BackupSwitchOrder
		if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND plant_id = ? AND source_id = ?", peek.ID, peek.PlantID, peek.SourceID).Error; err != nil {
			return err
		}
		if order.Status != StatusSwitchActive {
			return invalid("仅保供执行中状态的切备保供令允许终止归档")
		}
		if sameActor(actorUserID, order.CreatorUserID, actor, order.Creator) {
			return invalid("终止归档操作人与切备申请人必须为不同人员")
		}

		updates := map[string]any{
			"status":           StatusSwitchFinished,
			"finisher":         actor,
			"finisher_user_id": actorUserID,
			"finished_at":      &ts,
		}
		if remark != "" {
			updates["remark"] = remark
			order.Remark = remark
		}
		res := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, StatusSwitchActive).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("备源切换保供令状态已变化，请刷新后重试")
		}

		if source.Status == StatusSourceBackup {
			var remainActive int64
			if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("plant_id = ? AND source_id = ? AND status = ?", source.PlantID, source.ID, StatusSwitchActive).
				Count(&remainActive).Error; err != nil {
				return err
			}
			if remainActive == 0 {
				res = httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
					Where("id = ? AND plant_id = ? AND status = ?", source.ID, source.PlantID, StatusSourceBackup).
					Update("status", StatusSourceStopped)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return conflict("水源地状态已变化，终止归档回退失败")
				}
			}
		}

		order.Status = StatusSwitchFinished
		order.Finisher = actor
		order.FinisherUserID = actorUserID
		order.FinishedAt = &ts
		updated = order
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateResumeReq 发起主水源复检合格恢复取水审批单。
// 仅异常停取切备或备源保供中水源允许提交，拦截同水源重复待审批复取单。
func CreateResumeReq(db *gorm.DB, row *SourceResumeReq, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.SourceID == 0 {
		return invalid("所属水厂与水源地均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.Remark = strings.TrimSpace(row.Remark)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ReqNo == "" {
		return invalid("恢复取水申请单号不能为空")
	}
	if err := checkMaxRune("恢复取水申请单号", row.ReqNo, 64); err != nil {
		return err
	}
	if err := checkMaxRune("复取申请说明", row.Remark, 255); err != nil {
		return err
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前复取申请人身份")
	}
	if err := checkMaxRune("复取申请人姓名", row.Creator, 64); err != nil {
		return err
	}

	row.ID = 0
	row.Status = StatusResumePending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：RuralSource -> SourcePatrol -> SourceResumeReq
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}
		if source.Status != StatusSourceStopped && source.Status != StatusSourceBackup {
			return invalid("仅异常停取切备或备源保供中状态的水源地允许提交恢复取水申请")
		}

		if row.RetestPatrolID > 0 {
			var patrol SourcePatrol
			if err := httputil.ApplyPlantScope(tx.Model(&SourcePatrol{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&patrol, "id = ? AND plant_id = ? AND source_id = ?", row.RetestPatrolID, row.PlantID, row.SourceID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return invalid("指定的复检巡查记录不存在或不属于该水源地")
				}
				return err
			}
			if !patrol.FenceIntact || patrol.Abnormal {
				return invalid("指定的复检巡查记录不合格，不能作为恢复取水复检依据")
			}
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&SourceResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND source_id = ? AND status = ?", row.PlantID, row.SourceID, StatusResumePending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该水源地已存在待审批的恢复取水申请单，请勿重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("恢复取水申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveResumeReq 核准主水源恢复取水审批单。
// 事务内严格按统一锁序 RuralSource -> BackupSwitchOrder -> SourcePatrol -> SourceResumeReq 执行：
// 1) 最新一条巡查记录完全合规且严格单调晚于锁源基线（堵死复检合格后再次超标凭旧单恢复）；
// 2) 拦截待审批切备单，同事务原子终止归档保供执行中切备单；
// 3) 严格三方异人双签（审批人 != 申请人 && != 红牌锁源人 && != 最新合规复检人）；
// 4) 原子核准复取单并恢复水源地为正常取水，校验 RowsAffected == 1。
func ApproveResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) (*SourceResumeReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return nil, invalid("无法识别当前有效审批人身份")
	}
	if err := checkMaxRune("审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外定位 source_id/plant_id，确保事务首条 SQL 为父表 FOR UPDATE 当前读。
	var peek SourceResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&SourceResumeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "source_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated SourceResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁 RuralSource
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", peek.SourceID, peek.PlantID).Error; err != nil {
			return err
		}
		if source.Status != StatusSourceStopped && source.Status != StatusSourceBackup {
			return invalid("关联水源地当前非停取切备或备源保供状态，无需核准恢复取水")
		}
		if source.LastLockID == 0 || source.LastLockAt == nil || source.LastLockAt.IsZero() {
			return invalid("关联水源地缺少有效的红牌锁源基线，禁止核准恢复取水")
		}

		// 2. 锁 BackupSwitchOrder（按 id 升序防表内死锁）
		var switches []BackupSwitchOrder
		if err := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND source_id = ? AND (status = ? OR status = ?)",
				source.PlantID, source.ID, StatusSwitchPending, StatusSwitchActive).
			Order("id ASC").
			Find(&switches).Error; err != nil {
			return err
		}
		activeSwitches := make([]BackupSwitchOrder, 0, len(switches))
		for _, sw := range switches {
			if sw.Status == StatusSwitchPending {
				return invalid("该水源地存在待审批的备源切换保供令，请先处理后再核准恢复取水")
			}
			if sw.Status == StatusSwitchActive {
				activeSwitches = append(activeSwitches, sw)
			}
		}

		// 3. 锁最新一条 SourcePatrol（按 patrolled_at DESC, id DESC）
		var latest SourcePatrol
		if err := httputil.ApplyPlantScope(tx.Model(&SourcePatrol{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND source_id = ?", source.PlantID, source.ID).
			Order("patrolled_at DESC, id DESC").
			First(&latest).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少锁源后的合规复检巡查记录，禁止核准恢复取水")
			}
			return err
		}
		if !latest.FenceIntact || latest.Abnormal {
			return invalid("最新一次水源巡查仍存在围网破损或水质超标异常，禁止核准恢复取水")
		}
		if latest.PatrolledAt == nil || latest.PatrolledAt.IsZero() || isFuture(latest.PatrolledAt, ts) {
			return invalid("最新复检巡查时间无效，禁止核准恢复取水")
		}
		if latest.ID <= source.LastLockID || !latest.PatrolledAt.UTC().After(source.LastLockAt.UTC()) {
			return invalid("最新合规复检记录未严格晚于最近一次红牌锁源基线，禁止核准恢复取水")
		}

		// 4. 锁 SourceResumeReq
		var req SourceResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&SourceResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND source_id = ?", peek.ID, peek.PlantID, peek.SourceID).Error; err != nil {
			return err
		}
		if req.Status != StatusResumePending {
			return invalid("恢复取水申请单当前状态不可审批")
		}

		// 5. 严格三方异人双签校验
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("复取审批人与恢复取水申请人必须为不同人员")
		}
		if sameActor(approverUserID, source.LastLockerUserID, approver, source.LastLocker) {
			return invalid("复取审批人与红牌锁源巡检人必须为不同人员")
		}
		if sameActor(approverUserID, latest.InspectorUserID, approver, latest.Inspector) {
			return invalid("复取审批人与最新合规复检人必须为不同人员")
		}

		// 6. 原子终结保供执行中切备单
		for _, sw := range activeSwitches {
			res := httputil.ApplyPlantScope(tx.Model(&BackupSwitchOrder{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status = ?", sw.ID, source.PlantID, StatusSwitchActive).
				Updates(map[string]any{
					"status":           StatusSwitchFinished,
					"finisher":         approver,
					"finisher_user_id": approverUserID,
					"finished_at":      &ts,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("备源保供单状态已变化，自动终止归档失败")
			}
		}

		// 7. 原子核准复取单并恢复水源地正常取水
		res := httputil.ApplyPlantScope(tx.Model(&SourceResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(map[string]any{
				"status":           StatusResumeApproved,
				"retest_patrol_id": latest.ID,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("恢复取水申请单状态已变化，请刷新后重试")
		}

		res = httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND (status = ? OR status = ?) AND last_lock_id = ?",
				source.ID, source.PlantID, StatusSourceStopped, StatusSourceBackup, source.LastLockID).
			Update("status", StatusSourceNormal)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("水源地状态已变化，无法恢复正常取水")
		}

		req.Status = StatusResumeApproved
		req.RetestPatrolID = latest.ID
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

// RejectResumeReq 异人驳回待审批的恢复取水申请单，校验 RowsAffected == 1。
func RejectResumeReq(db *gorm.DB, id uint, plantIDs []uint, actor string, actorUserID uint, reason string, now time.Time) (*SourceResumeReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	actor = strings.TrimSpace(actor)
	if actorUserID == 0 || actor == "" {
		return nil, invalid("无法识别当前有效操作人身份")
	}
	if err := checkMaxRune("操作人姓名", actor, 64); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if err := checkMaxRune("驳回原因", reason, 255); err != nil {
		return nil, err
	}
	ts := normalizeNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek SourceResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&SourceResumeReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "source_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated SourceResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：RuralSource -> SourceResumeReq
		var source RuralSource
		if err := httputil.ApplyPlantScope(tx.Model(&RuralSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", peek.SourceID, peek.PlantID).Error; err != nil {
			return err
		}

		var req SourceResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&SourceResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND source_id = ?", peek.ID, peek.PlantID, peek.SourceID).Error; err != nil {
			return err
		}
		if req.Status != StatusResumePending {
			return invalid("仅待审批状态的恢复取水申请单允许驳回")
		}
		if sameActor(actorUserID, req.CreatorUserID, actor, req.Creator) {
			return invalid("复取驳回操作人与申请人必须为不同人员")
		}

		updates := map[string]any{
			"status":           StatusResumeRejected,
			"approver":         actor,
			"approver_user_id": actorUserID,
			"approved_at":      &ts,
		}
		if reason != "" {
			updates["remark"] = reason
			req.Remark = reason
		}
		res := httputil.ApplyPlantScope(tx.Model(&SourceResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("恢复取水申请单状态已变化，请刷新后重试")
		}

		req.Status = StatusResumeRejected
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
