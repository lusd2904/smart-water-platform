package hsefire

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
	RiskLevelA = "甲类"
	RiskLevelB = "乙类"
	RiskLevelC = "丙类"

	ZoneStatusNormal   = "正常受控"
	ZoneStatusLocked   = "缺陷禁动火"
	ZoneStatusDisabled = "已停用"

	HotWorkPending  = "待双签"
	HotWorkApproved = "已批准动火"
	HotWorkClosed   = "已完工关闭"

	UnlockPending  = "待复核"
	UnlockApproved = "已解禁"

	// MinHydrantPressureMpa 依据《消防给水及消火栓系统技术规范》，最不利点静压不低于 0.15 MPa。
	MinHydrantPressureMpa = 0.15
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

// EnsureSchema 自动迁移 T81-01 厂站消防设施与动火门禁四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&FireZone{}, &FireEquipCheck{}, &HotWorkGate{}, &FireDefectClose{})
}

func validRiskLevel(level string) bool {
	switch strings.TrimSpace(level) {
	case RiskLevelA, RiskLevelB, RiskLevelC:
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

// CreateZone 登记厂站重点防火分区台账，服务端强制初始化为正常受控。
func CreateZone(db *gorm.DB, row *FireZone, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 {
		return invalid("所属厂站不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ZoneCode = strings.TrimSpace(row.ZoneCode)
	row.ZoneName = strings.TrimSpace(row.ZoneName)
	row.RiskLevel = strings.TrimSpace(row.RiskLevel)
	if row.ZoneCode == "" || row.ZoneName == "" {
		return invalid("防火区编码与名称均不能为空")
	}
	if !validRiskLevel(row.RiskLevel) {
		return invalid("火灾危险性等级无效，仅支持甲类、乙类或丙类")
	}
	if row.HydrantCount <= 0 {
		return invalid("消火栓配置数量必须大于 0")
	}
	row.ID = 0
	row.LastLockID = 0
	row.LastLockAt = nil
	row.Status = ZoneStatusNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("防火区编码已存在")
		}
		return err
	}
	return nil
}

// CreateCheck 录入消防设施巡检记录；若压力不足、器材异常或报警未联动，则同事务红牌锁定防火区禁动火。
func CreateCheck(db *gorm.DB, row *FireEquipCheck, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.ZoneID == 0 {
		return invalid("所属厂站与防火区均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.CheckNo = strings.TrimSpace(row.CheckNo)
	row.DefectNote = strings.TrimSpace(row.DefectNote)
	row.Inspector = strings.TrimSpace(row.Inspector)
	if row.CheckNo == "" {
		return invalid("巡检单号不能为空")
	}
	if row.InspectorUserID == 0 || row.Inspector == "" {
		return invalid("无法识别当前巡检人员")
	}
	if !isFinite(row.PressureMpa) || row.PressureMpa < 0 {
		return invalid("最不利点静压不得为负数或非法数值")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.CheckedAt == nil || row.CheckedAt.IsZero() {
		ts := now
		row.CheckedAt = &ts
	} else {
		ts := row.CheckedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("巡检时间不得晚于当前时间")
		}
		row.CheckedAt = &ts
	}

	row.ID = 0
	row.Passed = row.PressureMpa >= MinHydrantPressureMpa && row.ExtinguisherOk && row.AlarmLinked

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var zone FireZone
		if err := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error; err != nil {
			return err
		}
		if zone.Status == ZoneStatusDisabled {
			return invalid("已停用防火区禁止录入消防设施巡检记录")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("巡检单号已存在")
			}
			return err
		}
		if !row.Passed {
			lockID := row.ID
			if zone.LastLockID > lockID {
				lockID = zone.LastLockID
			}
			lockAt := row.CheckedAt.UTC()
			if zone.LastLockAt != nil && lockAt.Before(zone.LastLockAt.UTC()) {
				lockAt = zone.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", zone.ID, zone.PlantID, ZoneStatusDisabled).
				Updates(map[string]any{
					"status":       ZoneStatusLocked,
					"last_lock_id": lockID,
					"last_lock_at": &lockAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("防火区状态更新冲突，请刷新后重试")
			}
		}
		return nil
	})
}

// CreateHotWork 发起动火作业许可申请；事务行锁防火区校验非禁动火/非停用且气体检测合格。
func CreateHotWork(db *gorm.DB, row *HotWorkGate, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.ZoneID == 0 {
		return invalid("所属厂站与动火防火区均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.PermitNo = strings.TrimSpace(row.PermitNo)
	row.WorkDesc = strings.TrimSpace(row.WorkDesc)
	row.FireWatchName = strings.TrimSpace(row.FireWatchName)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PermitNo == "" || row.WorkDesc == "" || row.FireWatchName == "" {
		return invalid("动火票号、作业内容与现场看火人均不能为空")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前动火申请人")
	}
	if !row.GasCleared {
		return invalid("动火前气体检测未合格，禁止提交动火许可")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = HotWorkPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var zone FireZone
		if err := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error; err != nil {
			return err
		}
		if zone.Status == ZoneStatusLocked {
			return invalid("防火区处于缺陷禁动火红牌锁定状态，禁止申请动火作业")
		}
		if zone.Status == ZoneStatusDisabled || zone.Status != ZoneStatusNormal {
			return invalid("防火区已停用或非正常受控状态，禁止申请动火作业")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("动火票号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveHotWork 异人双签批准动火许可；事务行锁防火区复验非锁区/非停用且气体合格。
func ApproveHotWork(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return invalid("无法识别当前有效审批人身份")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var hw HotWorkGate
		if err := httputil.ApplyPlantScope(tx.Model(&HotWorkGate{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&hw, "id = ?", id).Error; err != nil {
			return err
		}
		if hw.Status != HotWorkPending {
			return invalid("动火许可当前状态不可审批")
		}
		if !hw.GasCleared {
			return invalid("动火许可气体检测未合格，禁止批准动火")
		}
		if sameActor(approverUserID, hw.ApplicantUserID, approver, hw.Applicant) {
			return invalid("动火审批人与申请人必须为不同人员")
		}

		var zone FireZone
		if err := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&zone, "id = ? AND plant_id = ?", hw.ZoneID, hw.PlantID).Error; err != nil {
			return err
		}
		if zone.Status == ZoneStatusLocked {
			return invalid("关联防火区已被红牌锁定禁动火，禁止批准动火许可")
		}
		if zone.Status == ZoneStatusDisabled || zone.Status != ZoneStatusNormal {
			return invalid("关联防火区已停用或非正常受控状态，禁止批准动火许可")
		}

		ts := now
		res := httputil.ApplyPlantScope(tx.Model(&HotWorkGate{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", hw.ID, hw.PlantID, HotWorkPending).
			Updates(map[string]any{
				"status":           HotWorkApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("动火许可状态已变化，请刷新后重试")
		}
		return nil
	})
}

// CloseHotWork 将已批准动火的作业票完工关闭。
func CloseHotWork(db *gorm.DB, id uint, plantIDs []uint) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var hw HotWorkGate
		if err := httputil.ApplyPlantScope(tx.Model(&HotWorkGate{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&hw, "id = ?", id).Error; err != nil {
			return err
		}
		if hw.Status != HotWorkApproved {
			return invalid("仅已批准动火状态的作业票允许完工关闭")
		}
		res := httputil.ApplyPlantScope(tx.Model(&HotWorkGate{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", hw.ID, hw.PlantID, HotWorkApproved).
			Update("status", HotWorkClosed)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("动火许可状态已变化，请刷新后重试")
		}
		return nil
	})
}

// CreateUnlock 发起消防缺陷整改解禁申请，仅允许同厂站处于缺陷禁动火状态的防火区提交。
func CreateUnlock(db *gorm.DB, row *FireDefectClose, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if row.PlantID == 0 || row.ZoneID == 0 {
		return invalid("所属厂站与防火区均不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.UnlockNo = strings.TrimSpace(row.UnlockNo)
	row.RectifyDetail = strings.TrimSpace(row.RectifyDetail)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.UnlockNo == "" || row.RectifyDetail == "" {
		return invalid("解禁单号与缺陷整改说明均不能为空")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前解禁申请人")
	}
	row.ID = 0
	row.Approver = ""
	row.ApproverUserID = 0
	row.Status = UnlockPending
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var zone FireZone
		if err := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error; err != nil {
			return err
		}
		if zone.Status != ZoneStatusLocked {
			return invalid("仅处于缺陷禁动火状态的防火区允许提交整改解禁申请")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("解禁单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveUnlock 异人双签审批消防缺陷解禁单：校验锁区后存在有效合格复检且审批人不同于申请人与复检人，原子解禁并恢复防火区正常受控。
func ApproveUnlock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) error {
	if db == nil || id == 0 {
		return invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return invalid("无法识别当前有效复核审批人身份")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var u FireDefectClose
		if err := httputil.ApplyPlantScope(tx.Model(&FireDefectClose{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&u, "id = ?", id).Error; err != nil {
			return err
		}
		if u.Status != UnlockPending {
			return invalid("解禁申请单当前状态不可审批")
		}
		if sameActor(approverUserID, u.ApplicantUserID, approver, u.Applicant) {
			return invalid("解禁审批人与整改申请人必须为不同人员")
		}

		var zone FireZone
		if err := httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&zone, "id = ? AND plant_id = ?", u.ZoneID, u.PlantID).Error; err != nil {
			return err
		}
		if zone.Status != ZoneStatusLocked || zone.LastLockID == 0 || zone.LastLockAt == nil {
			return invalid("关联防火区当前非缺陷禁动火状态或缺少锁区基线，禁止解禁")
		}

		lastLockAt := zone.LastLockAt.UTC()
		maxCheckAt := now.Add(time.Minute)
		var passCheck FireEquipCheck
		err := httputil.ApplyPlantScope(tx.Model(&FireEquipCheck{}), "plant_id", plantIDs).
			Where("plant_id = ? AND zone_id = ? AND passed = ? AND checked_at <= ? AND id > ? AND checked_at > ?",
				u.PlantID, u.ZoneID, true, maxCheckAt, zone.LastLockID, lastLockAt).
			Order("id DESC").
			First(&passCheck).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少最近一次锁区后的合格复检记录，禁止解禁防火区")
			}
			return err
		}
		if !passCheck.Passed || passCheck.ID <= zone.LastLockID || passCheck.CheckedAt == nil ||
			!passCheck.CheckedAt.UTC().After(lastLockAt) || passCheck.CheckedAt.UTC().After(maxCheckAt) {
			return invalid("复检记录未满足锁区后有效合格复检门禁，禁止解禁")
		}
		if sameActor(approverUserID, passCheck.InspectorUserID, approver, passCheck.Inspector) {
			return invalid("解禁审批人与最新合格复检巡检人必须为不同人员")
		}

		ts := now
		res := httputil.ApplyPlantScope(tx.Model(&FireDefectClose{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", u.ID, u.PlantID, UnlockPending).
			Updates(map[string]any{
				"status":           UnlockApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("解禁申请单状态已变化，请刷新后重试")
		}

		res = httputil.ApplyPlantScope(tx.Model(&FireZone{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?", zone.ID, u.PlantID, ZoneStatusLocked, zone.LastLockID).
			Update("status", ZoneStatusNormal)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("防火区状态已变化，无法恢复正常受控")
		}
		return nil
	})
}
