package ruraltank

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
	minResidualClMgL = 0.05
	maxResidualClMgL = 2.0
	maxTurbidityNtu  = 1.0
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 确保农村高位水池液位投氯与洗消复供领域表结构存在。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&HighTank{}, &ChlorineLog{}, &TankCleanOrder{}, &TankRestoreReq{})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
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

func validNotFuture(t time.Time) bool {
	return !t.IsZero() && !t.UTC().After(time.Now().UTC().Add(time.Minute))
}

func evaluateChlorineLog(tank HighTank, levelM, residualClMgL, turbidityNtu float64) (bool, string) {
	var reasons []string
	if levelM < tank.MinLevelM {
		reasons = append(reasons, "液位低于防干烧下限")
	}
	if levelM > tank.MaxLevelM {
		reasons = append(reasons, "液位高于防溢流上限")
	}
	if residualClMgL < minResidualClMgL {
		reasons = append(reasons, "游离余氯低于0.05mg/L")
	} else if residualClMgL > maxResidualClMgL {
		reasons = append(reasons, "游离余氯高于2.0mg/L")
	}
	if turbidityNtu > maxTurbidityNtu {
		reasons = append(reasons, "出水浊度高于1.0NTU")
	}
	if len(reasons) == 0 {
		return true, ""
	}
	return false, strings.Join(reasons, "；")
}

// CreateTank 新增农村高位水池台账，强制校验容积/液位上下限并初始化状态为正常蓄水。
func CreateTank(db *gorm.DB, plantIDs []uint, row *HighTank) error {
	if db == nil || row == nil {
		return invalid("高位水池参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.TankCode = strings.TrimSpace(row.TankCode)
	row.TankName = strings.TrimSpace(row.TankName)
	row.VillageName = strings.TrimSpace(row.VillageName)
	if row.PlantID == 0 || row.TankCode == "" || row.TankName == "" || row.VillageName == "" {
		return invalid("高位水池编号、名称与服务村庄不能为空")
	}
	if !finite(row.CapacityM3) || row.CapacityM3 <= 0 {
		return invalid("蓄水池容积必须大于 0")
	}
	if !finite(row.MinLevelM) || row.MinLevelM <= 0 {
		return invalid("防干烧最低液位必须大于 0")
	}
	if !finite(row.MaxLevelM) || row.MaxLevelM <= row.MinLevelM {
		return invalid("防溢流最高液位必须大于最低液位")
	}

	row.CapacityM3 = httputil.Round2(row.CapacityM3)
	row.MinLevelM = httputil.Round3(row.MinLevelM)
	row.MaxLevelM = httputil.Round3(row.MaxLevelM)
	if row.CapacityM3 <= 0 || row.MinLevelM <= 0 || row.MaxLevelM <= row.MinLevelM {
		return invalid("水池容积与液位上下限参数无效")
	}

	row.ID = 0
	row.LastLockID = 0
	row.LastLockAt = nil
	row.Status = StatusTankNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateChlorineLog 录入液位与投氯余氯巡测记录；服务端判定合规性，任一超标同事务锁池并单调推进锁池基准。
func CreateChlorineLog(db *gorm.DB, plantIDs []uint, row *ChlorineLog) error {
	if db == nil || row == nil {
		return invalid("巡测记录参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.TankID == 0 || row.LogNo == "" || row.Operator == "" || row.OperatorUserID == 0 {
		return invalid("巡测单号、高位水池与巡测操作人不能为空")
	}
	if !finite(row.LevelM) || row.LevelM < 0 ||
		!finite(row.ResidualClMgL) || row.ResidualClMgL < 0 ||
		!finite(row.TurbidityNtu) || row.TurbidityNtu < 0 {
		return invalid("液位、游离余氯与浊度读数必须为非负有限数值")
	}
	now := time.Now().UTC()
	if row.SampledAt == nil || row.SampledAt.IsZero() {
		t := now
		row.SampledAt = &t
	} else {
		t := row.SampledAt.UTC()
		if t.After(now.Add(time.Minute)) {
			return invalid("采样时间不得晚于当前时间")
		}
		row.SampledAt = &t
	}

	row.LevelM = httputil.Round3(row.LevelM)
	row.ResidualClMgL = httputil.Round3(row.ResidualClMgL)
	row.TurbidityNtu = httputil.Round3(row.TurbidityNtu)

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var tank HighTank
		if err := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tank, "id = ? AND plant_id = ?", row.TankID, row.PlantID).Error; err != nil {
			return err
		}
		if tank.Status == StatusTankDisabled {
			return invalid("已停用高位水池禁止录入巡测记录")
		}

		passed, reason := evaluateChlorineLog(tank, row.LevelM, row.ResidualClMgL, row.TurbidityNtu)
		row.ID = 0
		row.Passed = passed
		row.FailReason = reason

		if err := tx.Create(row).Error; err != nil {
			return err
		}

		if !row.Passed {
			nextLockID := row.ID
			if tank.LastLockID > nextLockID {
				nextLockID = tank.LastLockID
			}
			nextLockAt := row.SampledAt.UTC()
			if tank.LastLockAt != nil && !tank.LastLockAt.IsZero() && tank.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = tank.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", tank.ID, row.PlantID, StatusTankDisabled).
				Updates(map[string]any{
					"status":       StatusTankLocked,
					"last_lock_id": nextLockID,
					"last_lock_at": &nextLockAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("高位水池停泵锁池状态更新冲突")
			}
		}
		return nil
	})
}

// CreateCleanOrder 创建水池清洗消毒工单，并将同厂站非停用水池同步置为清洗消毒中。
func CreateCleanOrder(db *gorm.DB, plantIDs []uint, row *TankCleanOrder) error {
	if db == nil || row == nil {
		return invalid("清洗消毒工单参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.OrderNo = strings.TrimSpace(row.OrderNo)
	row.Disinfectant = strings.TrimSpace(row.Disinfectant)
	row.CleanTeam = strings.TrimSpace(row.CleanTeam)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.TankID == 0 || row.OrderNo == "" || row.Disinfectant == "" || row.CleanTeam == "" || row.Creator == "" || row.CreatorUserID == 0 {
		return invalid("洗消单号、水池、消毒剂、洗消班组与创建人均不能为空")
	}
	row.ID = 0
	row.Status = StatusCleanInProgress
	row.Verifier = ""
	row.VerifierUserID = 0
	row.VerifiedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var tank HighTank
		if err := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tank, "id = ? AND plant_id = ?", row.TankID, row.PlantID).Error; err != nil {
			return err
		}
		if tank.Status == StatusTankDisabled {
			return invalid("已停用高位水池禁止发起清洗消毒工单")
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		res := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", tank.ID, row.PlantID, StatusTankDisabled).
			Update("status", StatusTankCleaning)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("高位水池清洗消毒状态更新冲突")
		}
		return nil
	})
}

// VerifyCleanOrder 清洗消毒工单异人验收（验收合格不直接解除锁池，仍须复检合格并走复供双签）。
func VerifyCleanOrder(db *gorm.DB, id uint, plantIDs []uint, verifier string, verifierUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("清洗消毒工单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	verifier = strings.TrimSpace(verifier)
	if verifierUserID == 0 || verifier == "" {
		return invalid("无法识别当前洗消验收人")
	}
	if !validNotFuture(at) {
		return invalid("验收时间不得晚于当前时间")
	}
	atUTC := at.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var order TankCleanOrder
		if err := httputil.ApplyPlantScope(tx.Model(&TankCleanOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status != StatusCleanInProgress {
			return invalid("清洗消毒工单当前状态不可验收")
		}
		if sameActor(verifierUserID, order.CreatorUserID, verifier, order.Creator) {
			return invalid("清洗消毒验收人必须与工单创建人不同")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TankCleanOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, StatusCleanInProgress).
			Updates(map[string]any{
				"status":           StatusCleanVerified,
				"verifier":         verifier,
				"verifier_user_id": verifierUserID,
				"verified_at":      &atUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("清洗消毒工单状态已变化")
		}
		return nil
	})
}

// CreateRestoreReq 发起高位水池复供双签解锁申请（仅停泵锁池或清洗消毒中水池允许）。
func CreateRestoreReq(db *gorm.DB, plantIDs []uint, row *TankRestoreReq) error {
	if db == nil || row == nil {
		return invalid("复供申请参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.RestoreNo = strings.TrimSpace(row.RestoreNo)
	row.RectifyNote = strings.TrimSpace(row.RectifyNote)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.TankID == 0 || row.RestoreNo == "" || row.RectifyNote == "" || row.Applicant == "" || row.ApplicantUserID == 0 {
		return invalid("复供单号、高位水池、整改复检说明与申请人均不能为空")
	}
	row.ID = 0
	row.Status = StatusRestorePending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var tank HighTank
		if err := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tank, "id = ? AND plant_id = ?", row.TankID, row.PlantID).Error; err != nil {
			return err
		}
		if tank.Status != StatusTankLocked && tank.Status != StatusTankCleaning {
			return invalid("仅停泵锁池或清洗消毒中的高位水池允许发起复供申请")
		}
		return tx.Create(row).Error
	})
}

// ApproveRestoreReq 异人双签审批复供解锁：
// 1) 无未完成的洗消中工单；
// 2) 存在锁池之后的同厂同池合格复检 ChlorineLog；
// 3) 审批人非 0 且不同于申请人与最新合格复检操作人（ID + TrimSpace/EqualFold 双重兜底）；
// 4) 条件原子更新复供单与高位水池状态并校验 RowsAffected == 1。
func ApproveRestoreReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("复供申请单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" {
		return invalid("无法识别当前双签审批人")
	}
	if !validNotFuture(at) {
		return invalid("审批时间不得晚于当前时间")
	}
	atUTC := at.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var req TankRestoreReq
		if err := httputil.ApplyPlantScope(tx.Model(&TankRestoreReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ?", id).Error; err != nil {
			return err
		}
		if req.Status != StatusRestorePending {
			return invalid("复供申请单当前状态不可审批")
		}
		if sameActor(approverUserID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("双签审批人必须与复供申请人不同")
		}

		var tank HighTank
		if err := httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tank, "id = ? AND plant_id = ?", req.TankID, req.PlantID).Error; err != nil {
			return err
		}
		if tank.Status != StatusTankLocked && tank.Status != StatusTankCleaning {
			return invalid("高位水池当前非锁池或洗消状态，禁止执行复供解锁")
		}

		var activeCleanProbe TankCleanOrder
		activeErr := httputil.ApplyPlantScope(tx.Model(&TankCleanOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("plant_id = ? AND tank_id = ? AND status = ?", req.PlantID, tank.ID, StatusCleanInProgress).
			Limit(1).
			Take(&activeCleanProbe).Error
		if activeErr == nil {
			return invalid("存在未验收完成的清洗消毒工单，禁止复供解锁")
		}
		if !errors.Is(activeErr, gorm.ErrRecordNotFound) {
			return activeErr
		}

		// 查询该水池最新一条清洗消毒工单（若存在），计算复检时间基线 max(LastLockAt, latestClean.CreatedAt, latestClean.VerifiedAt)
		var latestClean TankCleanOrder
		hasClean := false
		if err := httputil.ApplyPlantScope(tx.Model(&TankCleanOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND tank_id = ?", req.PlantID, tank.ID).
			Order("id DESC").
			First(&latestClean).Error; err == nil {
			hasClean = true
			if latestClean.Status != StatusCleanVerified {
				return invalid("存在未验收完成的清洗消毒工单，禁止复供解锁")
			}
			if latestClean.VerifiedAt == nil || latestClean.VerifiedAt.IsZero() {
				return invalid("清洗消毒工单缺少有效验收时间，禁止复供解锁")
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var baselineAt time.Time
		if tank.LastLockID > 0 {
			if tank.LastLockAt == nil || tank.LastLockAt.IsZero() {
				return invalid("缺少有效的锁池基准时间，禁止复供解锁")
			}
			baselineAt = tank.LastLockAt.UTC()
		} else if tank.LastLockAt != nil && !tank.LastLockAt.IsZero() {
			baselineAt = tank.LastLockAt.UTC()
		}
		if hasClean {
			if !latestClean.CreatedAt.IsZero() && latestClean.CreatedAt.UTC().After(baselineAt) {
				baselineAt = latestClean.CreatedAt.UTC()
			}
			if latestClean.VerifiedAt != nil && !latestClean.VerifiedAt.IsZero() && latestClean.VerifiedAt.UTC().After(baselineAt) {
				baselineAt = latestClean.VerifiedAt.UTC()
			}
		}

		// 严禁预先加 passed = true 过滤，强制读取该水池最新一条巡测记录并要求其本身合规且晚于全部基线时间。
		var latestLog ChlorineLog
		if err := httputil.ApplyPlantScope(tx.Model(&ChlorineLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND tank_id = ?", req.PlantID, tank.ID).
			Order("id DESC").
			First(&latestLog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少锁池或洗消后的合格液位与余氯复检记录，禁止复供解锁")
			}
			return err
		}
		nowPlus1m := time.Now().UTC().Add(time.Minute)
		if !latestLog.Passed {
			return invalid("最新一条液位与余氯巡测记录不达标，禁止复供解锁")
		}
		if latestLog.SampledAt == nil || latestLog.SampledAt.IsZero() || latestLog.SampledAt.UTC().After(nowPlus1m) {
			return invalid("复检记录采样时间无效，禁止复供解锁")
		}
		if tank.LastLockID > 0 && latestLog.ID <= tank.LastLockID {
			return invalid("复检记录不满足锁池后严格单调复检要求，禁止复供解锁")
		}
		if !baselineAt.IsZero() && !latestLog.SampledAt.UTC().After(baselineAt) {
			return invalid("复检记录采样时间必须晚于锁池及清洗消毒验收时间，禁止复供解锁")
		}
		if sameActor(approverUserID, latestLog.OperatorUserID, approver, latestLog.Operator) {
			return invalid("双签审批人必须与最新合格复检操作人不同")
		}

		res := httputil.ApplyPlantScope(tx.Model(&TankRestoreReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusRestorePending).
			Updates(map[string]any{
				"status":           StatusRestoreApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &atUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("复供申请单状态已变化")
		}

		res = httputil.ApplyPlantScope(tx.Model(&HighTank{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND (status = ? OR status = ?)", tank.ID, req.PlantID, StatusTankLocked, StatusTankCleaning).
			Update("status", StatusTankNormal)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("高位水池状态已变化，复供解锁失败")
		}
		return nil
	})
}
