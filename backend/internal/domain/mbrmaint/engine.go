package mbrmaint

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
	defaultMinFluxRecoveryPct = 85.0
	maxPermeateTurbNtu        = 0.5

	// 业务数值安全上限（防超大浮点数溢出）。
	maxFluxLmh      = 10000.0
	maxTmpLimitKpa  = 10000.0
	maxTurbLimitNtu = 10000.0
	maxActorRunes   = 64
)

var writeMu sync.Mutex

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validMembraneType(v string) bool {
	switch v {
	case MembranePvdfHollow, MembranePtfeFlat, MembraneCeramicUf:
		return true
	default:
		return false
	}
}

func validChemFormula(v string) bool {
	switch v {
	case ChemNaClOCitric, ChemOxalicAlkali, ChemNaClOMaint:
		return true
	default:
		return false
	}
}

func validDecisionType(v string) bool {
	return v == DecisionResume || v == DecisionScrap
}

func isFutureTime(t time.Time, now time.Time) bool {
	return t.UTC().After(now.UTC().Add(time.Minute))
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

func isNewerCip(candidate, cur MbrCipOrder) bool {
	switch {
	case candidate.CleanedAt != nil && cur.CleanedAt != nil:
		ca, cb := candidate.CleanedAt.UTC(), cur.CleanedAt.UTC()
		if !ca.Equal(cb) {
			return ca.After(cb)
		}
	case candidate.CleanedAt != nil && cur.CleanedAt == nil:
		return true
	case candidate.CleanedAt == nil && cur.CleanedAt != nil:
		return false
	}
	return candidate.ID > cur.ID
}

func isUniqueConstraintErr(err error) bool {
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
		strings.Contains(s, "error 1062") ||
		strings.Contains(s, "unique") ||
		strings.Contains(s, "duplicate")
}

// CreateTrain 登记 MBR/UF 膜列台账，强制校验厂站隔离、数值安全（先 Round2 后判范围）与安装时间不得超前。
func CreateTrain(db *gorm.DB, plantIDs []uint, row *MbrTrain) error {
	if db == nil || row == nil {
		return invalid("膜列台账参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.TrainCode = strings.TrimSpace(row.TrainCode)
	row.TrainName = strings.TrimSpace(row.TrainName)
	row.MembraneType = strings.TrimSpace(row.MembraneType)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.TrainCode == "" || utf8.RuneCountInString(row.TrainCode) > 64 {
		return invalid("归属厂站与膜列编码不能为空且长度不超过64")
	}
	if row.TrainName == "" {
		row.TrainName = row.TrainCode
	}
	if utf8.RuneCountInString(row.TrainName) > 128 {
		return invalid("膜列名称长度不能超过128")
	}
	if !validMembraneType(row.MembraneType) {
		return invalid("膜组件类型仅支持 PVDF中空纤维、PTFE平板膜 或 陶瓷超滤膜")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxActorRunes {
		return invalid("无法识别当前建档操作人或姓名长度超过64")
	}

	if !finite(row.DesignFluxLmh) || row.DesignFluxLmh > maxFluxLmh {
		return invalid("设计产水通量必须为不超过合理业务上限的有效数字")
	}
	row.DesignFluxLmh = httputil.Round2(row.DesignFluxLmh)
	if !finite(row.DesignFluxLmh) || row.DesignFluxLmh <= 0 || row.DesignFluxLmh > maxFluxLmh {
		return invalid("设计产水通量舍入后必须大于 0 LMH 且不超过合理业务上限")
	}

	if !finite(row.MaxTmpKpa) || row.MaxTmpKpa > maxTmpLimitKpa {
		return invalid("允许最大跨膜压差必须为不超过合理业务上限的有效数字")
	}
	row.MaxTmpKpa = httputil.Round2(row.MaxTmpKpa)
	if !finite(row.MaxTmpKpa) || row.MaxTmpKpa <= 0 || row.MaxTmpKpa > maxTmpLimitKpa {
		return invalid("允许最大跨膜压差舍入后必须大于 0 kPa 且不超过合理业务上限")
	}

	if !finite(row.MinFluxRecoveryPct) {
		return invalid("CIP 最低通量恢复率必须为有效数字")
	}
	if row.MinFluxRecoveryPct == 0 {
		row.MinFluxRecoveryPct = defaultMinFluxRecoveryPct
	} else {
		row.MinFluxRecoveryPct = httputil.Round2(row.MinFluxRecoveryPct)
		if row.MinFluxRecoveryPct <= 0 || row.MinFluxRecoveryPct > 100 {
			return invalid("CIP 最低通量恢复率舍入后须位于 (0, 100]% 范围内")
		}
	}

	now := time.Now().UTC()
	if row.InstallAt != nil {
		if row.InstallAt.IsZero() {
			row.InstallAt = nil
		} else {
			t := row.InstallAt.UTC()
			if isFutureTime(t, now) {
				return invalid("膜组件安装时间不得晚于当前时间")
			}
			row.InstallAt = &t
		}
	}

	row.ID = 0
	row.Status = StatusTrainNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()

	if err := db.Create(row).Error; err != nil {
		if isUniqueConstraintErr(err) {
			return conflict("膜列编码已存在")
		}
		return err
	}
	return nil
}

// CreateTmpFluxLog 录入膜列跨膜压差 TMP、产水通量与产水浊度监测记录。
// 待更换报废膜列禁止再录入；服务端自动判定 abnormal = tmp_kpa > max_tmp_kpa || permeate_turb_ntu > 0.5；
// 异常时事务内落库不回滚并原子将膜列置 TMP超限锁列，单调推进 last_lock_id 与 last_lock_at。
func CreateTmpFluxLog(db *gorm.DB, plantIDs []uint, row *TmpFluxLog) error {
	if db == nil || row == nil {
		return invalid("膜列监测记录参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.Operator = strings.TrimSpace(row.Operator)
	row.Remark = strings.TrimSpace(row.Remark)
	if row.PlantID == 0 || row.TrainID == 0 || row.LogNo == "" || utf8.RuneCountInString(row.LogNo) > 64 {
		return invalid("归属厂站、膜列与监测单号不能为空且单号长度不超过64")
	}
	if utf8.RuneCountInString(row.Remark) > 255 {
		return invalid("备注长度不能超过255")
	}
	if row.OperatorUserID == 0 || row.Operator == "" || utf8.RuneCountInString(row.Operator) > maxActorRunes {
		return invalid("无法识别当前监测录入操作人或姓名长度超过64")
	}

	if !finite(row.TmpKpa) || row.TmpKpa > maxTmpLimitKpa {
		return invalid("跨膜压差 TMP 必须为不超过合理业务上限的有效数字")
	}
	row.TmpKpa = httputil.Round2(row.TmpKpa)
	if !finite(row.TmpKpa) || row.TmpKpa <= 0 || row.TmpKpa > maxTmpLimitKpa {
		return invalid("跨膜压差 TMP 舍入后必须大于 0 kPa 且不超过合理业务上限")
	}

	if !finite(row.FluxLmh) || row.FluxLmh > maxFluxLmh {
		return invalid("产水通量必须为不超过合理业务上限的有效数字")
	}
	row.FluxLmh = httputil.Round2(row.FluxLmh)
	if !finite(row.FluxLmh) || row.FluxLmh <= 0 || row.FluxLmh > maxFluxLmh {
		return invalid("产水通量舍入后必须大于 0 LMH 且不超过合理业务上限")
	}

	if !finite(row.PermeateTurbNtu) || row.PermeateTurbNtu > maxTurbLimitNtu {
		return invalid("产水浊度必须为不超过合理业务上限的有效数字")
	}
	row.PermeateTurbNtu = httputil.Round2(row.PermeateTurbNtu)
	if !finite(row.PermeateTurbNtu) || row.PermeateTurbNtu < 0 || row.PermeateTurbNtu > maxTurbLimitNtu {
		return invalid("产水浊度不能为负数且不得超过合理业务上限")
	}

	now := time.Now().UTC()
	if row.LoggedAt == nil || row.LoggedAt.IsZero() {
		t := now
		row.LoggedAt = &t
	} else {
		t := row.LoggedAt.UTC()
		if isFutureTime(t, now) {
			return invalid("监测记录时间不得晚于当前时间")
		}
		row.LoggedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁 MbrTrain
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", row.TrainID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该 MBR/UF 膜列")
			}
			return err
		}
		if train.Status == StatusTrainScrap {
			return invalid("该膜列已转入待更换报废状态，禁止再录入监测运行记录")
		}

		row.ID = 0
		row.Abnormal = row.TmpKpa > train.MaxTmpKpa || row.PermeateTurbNtu > maxPermeateTurbNtu

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("监测记录单号已存在")
			}
			return err
		}

		if row.Abnormal {
			lockID := row.ID
			if train.LastLockID > lockID {
				lockID = train.LastLockID
			}
			lockAt := *row.LoggedAt
			if train.LastLockAt != nil && train.LastLockAt.After(lockAt) {
				lockAt = *train.LastLockAt
			}
			res := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", train.ID, train.PlantID, StatusTrainScrap).
				Updates(map[string]any{
					"status":              StatusTrainLocked,
					"last_lock_id":        lockID,
					"last_lock_at":        &lockAt,
					"last_locker":         row.Operator,
					"last_locker_user_id": row.OperatorUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("膜列状态已变化，TMP超限锁列更新失败")
			}
		}
		return nil
	})
}

// CreateCipOrder 登记离线化学清洗（CIP）与通量恢复核验单。
// 服务端强制计算 recovery_pct = Round2(post_flux_lmh / design_flux_lmh * 100) 并判定 passed。
func CreateCipOrder(db *gorm.DB, plantIDs []uint, row *MbrCipOrder) error {
	if db == nil || row == nil {
		return invalid("离线 CIP 清洗单参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.CipNo = strings.TrimSpace(row.CipNo)
	row.ChemFormula = strings.TrimSpace(row.ChemFormula)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.TrainID == 0 || row.CipNo == "" || utf8.RuneCountInString(row.CipNo) > 64 {
		return invalid("归属厂站、膜列与 CIP 单号不能为空且单号长度不超过64")
	}
	if !validChemFormula(row.ChemFormula) {
		return invalid("清洗药剂配方仅支持 次氯酸钠+柠檬酸、草酸+碱洗 或 次氯酸钠维护洗")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxActorRunes {
		return invalid("无法识别当前 CIP 清洗登记人或姓名长度超过64")
	}

	if !finite(row.PreFluxLmh) || row.PreFluxLmh > maxFluxLmh {
		return invalid("清洗前通量必须为不超过合理业务上限的有效数字")
	}
	row.PreFluxLmh = httputil.Round2(row.PreFluxLmh)
	if !finite(row.PreFluxLmh) || row.PreFluxLmh < 0 || row.PreFluxLmh > maxFluxLmh {
		return invalid("清洗前通量不能为负数且不得超过合理业务上限")
	}

	if !finite(row.PostFluxLmh) || row.PostFluxLmh > maxFluxLmh {
		return invalid("清洗后通量必须为不超过合理业务上限的有效数字")
	}
	row.PostFluxLmh = httputil.Round2(row.PostFluxLmh)
	if !finite(row.PostFluxLmh) || row.PostFluxLmh <= 0 || row.PostFluxLmh > maxFluxLmh {
		return invalid("清洗后通量舍入后必须大于 0 LMH 且不超过合理业务上限")
	}

	now := time.Now().UTC()
	if row.CleanedAt == nil || row.CleanedAt.IsZero() {
		t := now
		row.CleanedAt = &t
	} else {
		t := row.CleanedAt.UTC()
		if isFutureTime(t, now) {
			return invalid("清洗完成时间不得晚于当前时间")
		}
		row.CleanedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁 MbrTrain，再写 MbrCipOrder
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", row.TrainID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该 MBR/UF 膜列")
			}
			return err
		}
		if train.Status == StatusTrainScrap {
			return invalid("该膜列已转入待更换报废状态，禁止登记新的离线 CIP 清洗单")
		}
		if !finite(train.DesignFluxLmh) || train.DesignFluxLmh <= 0 {
			return invalid("膜列设计产水通量配置异常，无法核算通量恢复率")
		}

		rawPct := row.PostFluxLmh / train.DesignFluxLmh * 100.0
		if !finite(rawPct) {
			return invalid("通量恢复率计算结果异常")
		}
		row.ID = 0
		row.RecoveryPct = httputil.Round2(rawPct)
		row.Passed = row.RecoveryPct >= train.MinFluxRecoveryPct
		row.Status = StatusCipPending
		row.Verifier = ""
		row.VerifierUserID = 0
		row.VerifiedAt = nil
		row.VerifyNote = ""

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("CIP 清洗单号已存在")
			}
			return err
		}
		return nil
	})
}

// VerifyCipOrder 异人双签核验离线 CIP 清洗单，按 passed 原子置 清洗达标 或 通量不可逆衰减。
func VerifyCipOrder(db *gorm.DB, id uint, plantIDs []uint, verifier string, verifierUserID uint, note string, at time.Time) (*MbrCipOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("CIP 清洗单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	verifier = strings.TrimSpace(verifier)
	note = strings.TrimSpace(note)
	if verifierUserID == 0 || verifier == "" || utf8.RuneCountInString(verifier) > maxActorRunes {
		return nil, invalid("无法识别当前 CIP 核验人或姓名长度超过64")
	}
	if utf8.RuneCountInString(note) > 255 {
		return nil, invalid("核验意见长度不能超过255")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}
	atUTC := at.UTC()
	if isFutureTime(atUTC, now) {
		return nil, invalid("核验时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查移至事务外，确保事务内首条 SQL 即锁定父表 MbrTrain FOR UPDATE。
	var seed MbrCipOrder
	if err := httputil.ApplyPlantScope(db.Model(&MbrCipOrder{}), "plant_id", plantIDs).
		Select("id, plant_id, train_id").
		First(&seed, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated MbrCipOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：MbrTrain -> MbrCipOrder
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", seed.TrainID, seed.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到关联膜列")
			}
			return err
		}

		var cip MbrCipOrder
		if err := httputil.ApplyPlantScope(tx.Model(&MbrCipOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cip, "id = ? AND plant_id = ? AND train_id = ?", seed.ID, train.PlantID, train.ID).Error; err != nil {
			return err
		}
		if cip.Status != StatusCipPending {
			return conflict("该 CIP 清洗单已完成核验或状态不可操作")
		}
		if sameActor(verifierUserID, cip.CreatorUserID, verifier, cip.Creator) {
			return invalid("CIP 通量恢复核验人与清洗登记人必须为不同人员")
		}

		nextStatus := StatusCipIrreversible
		if cip.Passed {
			nextStatus = StatusCipPassed
		}
		res := httputil.ApplyPlantScope(tx.Model(&MbrCipOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", cip.ID, cip.PlantID, StatusCipPending).
			Updates(map[string]any{
				"status":           nextStatus,
				"verifier":         verifier,
				"verifier_user_id": verifierUserID,
				"verified_at":      &atUTC,
				"verify_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("CIP 清洗单状态已变化，核验失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&MbrCipOrder{}), "plant_id", plantIDs).
			First(&updated, "id = ?", cip.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateResumeReq 提交膜列复运解锁或报废更换审批单。
// 仅 TMP超限锁列 膜列允许提交，且拦截同膜列已存在的待审批申请单。
func CreateResumeReq(db *gorm.DB, plantIDs []uint, row *MbrResumeReq) error {
	if db == nil || row == nil {
		return invalid("复运/报废审批单参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.ReqNo = strings.TrimSpace(row.ReqNo)
	row.DecisionType = strings.TrimSpace(row.DecisionType)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.TrainID == 0 || row.ReqNo == "" || utf8.RuneCountInString(row.ReqNo) > 64 {
		return invalid("归属厂站、膜列与审批单号不能为空且单号长度不超过64")
	}
	if !validDecisionType(row.DecisionType) {
		return invalid("处置决策类型仅支持 恢复运行 或 转入报废更换")
	}
	if utf8.RuneCountInString(row.Reason) > 500 {
		return invalid("申请说明长度不能超过500")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxActorRunes {
		return invalid("无法识别当前申请提交人或姓名长度超过64")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：MbrTrain -> MbrResumeReq
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", row.TrainID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该 MBR/UF 膜列")
			}
			return err
		}
		if train.Status != StatusTrainLocked {
			return invalid("仅 TMP超限锁列 状态的膜列允许提交复运解锁或报废更换审批单")
		}

		var pending MbrResumeReq
		err := httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND train_id = ? AND status = ?", row.PlantID, row.TrainID, StatusResumePending).
			First(&pending).Error
		if err == nil {
			return conflict("该膜列已存在待审批的复运/报废申请单，禁止重复提交")
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		row.ID = 0
		row.Status = StatusResumePending
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.ApproveNote = ""

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("复运/报废审批单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveResumeReq 核准膜列复运解锁或转入报废更换审批单。
// 严格按统一锁序 MbrTrain -> MbrCipOrder -> TmpFluxLog -> MbrResumeReq 校验全部业务与异人双签硬门禁。
func ApproveResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, note string, at time.Time) (*MbrResumeReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("复运/报废审批单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxActorRunes {
		return nil, invalid("无法识别当前双签审批人或姓名长度超过64")
	}
	if utf8.RuneCountInString(note) > 255 {
		return nil, invalid("审批意见长度不能超过255")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}
	atUTC := at.UTC()
	if isFutureTime(atUTC, now) {
		return nil, invalid("审批时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查移至事务外，确保事务内首条 SQL 即锁定父表 MbrTrain FOR UPDATE。
	var seed MbrResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&MbrResumeReq{}), "plant_id", plantIDs).
		Select("id, plant_id, train_id").
		First(&seed, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated MbrResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁 MbrTrain
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", seed.TrainID, seed.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到关联膜列")
			}
			return err
		}

		// 2. 锁 MbrCipOrder（按主键 id ASC 升序锁定，再在内存中选出最新清洗单）
		var cips []MbrCipOrder
		if err := httputil.ApplyPlantScope(tx.Model(&MbrCipOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND train_id = ?", train.PlantID, train.ID).
			Order("id ASC").
			Find(&cips).Error; err != nil {
			return err
		}

		// 3. 锁 TmpFluxLog（按监测时间倒序、ID倒序取最新一条）
		var latestLog TmpFluxLog
		logErr := httputil.ApplyPlantScope(tx.Model(&TmpFluxLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND train_id = ?", train.PlantID, train.ID).
			Order("logged_at DESC, id DESC").
			First(&latestLog).Error
		hasLatestLog := logErr == nil
		if logErr != nil && !errors.Is(logErr, gorm.ErrRecordNotFound) {
			return logErr
		}

		// 4. 锁 MbrResumeReq
		var req MbrResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND train_id = ?", seed.ID, train.PlantID, train.ID).Error; err != nil {
			return err
		}

		if req.Status != StatusResumePending {
			return conflict("该审批单当前非待审批状态，不可重复核准")
		}
		if train.Status != StatusTrainLocked {
			return invalid("关联膜列非 TMP超限锁列 状态，禁止核准")
		}

		// 检查该膜列下是否存在待核验 CIP 单，并在内存中选出最新一条 CIP 单
		var latestCip MbrCipOrder
		for i, c := range cips {
			if c.Status == StatusCipPending {
				return invalid("该膜列下仍存在待核验的离线 CIP 清洗单，请先完成异人核验")
			}
			if i == 0 || isNewerCip(c, latestCip) {
				latestCip = c
			}
		}

		var targetTrainStatus string
		switch req.DecisionType {
		case DecisionResume:
			if train.LastLockAt == nil || train.LastLockID == 0 {
				return invalid("膜列缺少有效锁列基线记录，禁止直接复运")
			}
			if len(cips) == 0 {
				return invalid("锁列后尚无离线 CIP 清洗核验记录，禁止复运解锁")
			}
			if latestCip.Status != StatusCipPassed || latestCip.CleanedAt == nil || !latestCip.CleanedAt.After(*train.LastLockAt) {
				return invalid("锁列后最新一条 CIP 清洗单必须为清洗达标且清洗时间晚于锁列时间，禁止复运解锁")
			}
			if !hasLatestLog || latestLog.Abnormal || latestLog.ID <= train.LastLockID || latestLog.LoggedAt == nil || !latestLog.LoggedAt.After(*train.LastLockAt) {
				return invalid("锁列后最新一条 TMP/浊度复测记录必须合格且严格晚于锁列基线，禁止复运解锁")
			}
			// 严格三方异人双签：审批人 != 申请人、!= 红牌锁列人、!= 最新合规复测人
			if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
				return invalid("复运双签审批人与申请人必须为不同人员")
			}
			if sameActor(approverUserID, train.LastLockerUserID, approver, train.LastLocker) {
				return invalid("复运双签审批人与红牌锁列操作人必须为不同人员")
			}
			if sameActor(approverUserID, latestLog.OperatorUserID, approver, latestLog.Operator) {
				return invalid("复运双签审批人与最新合规复测操作人必须为不同人员")
			}
			targetTrainStatus = StatusTrainNormal

		case DecisionScrap:
			if train.LastLockAt == nil || train.LastLockID == 0 {
				return invalid("膜列缺少有效锁列基线记录，禁止直接核准转入报废更换")
			}
			if len(cips) == 0 || latestCip.Status != StatusCipIrreversible || latestCip.CleanedAt == nil || !latestCip.CleanedAt.After(*train.LastLockAt) {
				return invalid("锁列后最新一条已核验 CIP 清洗单必须为通量不可逆衰减且清洗时间晚于锁列时间，方可核准转入报废更换")
			}
			// 严格异人双签：审批人 != 申请人 且 != 红牌锁列人
			if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
				return invalid("报废更换双签审批人与申请人必须为不同人员")
			}
			if sameActor(approverUserID, train.LastLockerUserID, approver, train.LastLocker) {
				return invalid("报废更换双签审批人与红牌锁列操作人必须为不同人员")
			}
			targetTrainStatus = StatusTrainScrap

		default:
			return invalid("不支持的审批处置决策类型")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(map[string]any{
				"status":           StatusResumeApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &atUTC,
				"approve_note":     note,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("审批单状态已变化，核准失败")
		}

		resTrain := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", train.ID, train.PlantID, StatusTrainLocked).
			Updates(map[string]any{
				"status": targetTrainStatus,
			})
		if resTrain.Error != nil {
			return resTrain.Error
		}
		if resTrain.RowsAffected != 1 {
			return conflict("膜列状态已变化，核准失败")
		}

		return httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ?", req.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectResumeReq 异人驳回膜列复运解锁或报废更换审批单。
func RejectResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, note string, at time.Time) (*MbrResumeReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("复运/报废审批单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxActorRunes {
		return nil, invalid("无法识别当前审批驳回人或姓名长度超过64")
	}
	if utf8.RuneCountInString(note) > 255 {
		return nil, invalid("驳回说明长度不能超过255")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}
	atUTC := at.UTC()
	if isFutureTime(atUTC, now) {
		return nil, invalid("审批驳回时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查移至事务外，确保事务内首条 SQL 即锁定父表 MbrTrain FOR UPDATE。
	var seed MbrResumeReq
	if err := httputil.ApplyPlantScope(db.Model(&MbrResumeReq{}), "plant_id", plantIDs).
		Select("id, plant_id, train_id").
		First(&seed, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated MbrResumeReq
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：MbrTrain -> MbrResumeReq
		var train MbrTrain
		if err := httputil.ApplyPlantScope(tx.Model(&MbrTrain{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&train, "id = ? AND plant_id = ?", seed.TrainID, seed.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到关联膜列")
			}
			return err
		}

		var req MbrResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND train_id = ?", seed.ID, train.PlantID, train.ID).Error; err != nil {
			return err
		}
		if req.Status != StatusResumePending {
			return conflict("该审批单当前非待审批状态，不可驳回")
		}
		if sameActor(approverUserID, req.CreatorUserID, approver, req.Creator) {
			return invalid("审批驳回人与申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(map[string]any{
				"status":           StatusResumeRejected,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &atUTC,
				"approve_note":     note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("审批单状态已变化，驳回失败")
		}

		return httputil.ApplyPlantScope(tx.Model(&MbrResumeReq{}), "plant_id", plantIDs).
			First(&updated, "id = ?", req.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
