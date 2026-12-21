package wwtpenergy

import (
	"errors"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	overAlertThresholdPct = 15.0
	maxTargetSavePct      = 40.0
	minSafeDoMgL          = 1.5
	maxTreatedM3          = 1e11
	maxPowerKwh           = 1e11
	maxBenchKwhPerM3      = 1e6
)

var (
	writeMu          sync.Mutex
	periodMonthRegex = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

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

func validProcessStage(stage string) bool {
	switch stage {
	case StageAeration, StageInflowLift, StageSludgeDewater, StageDeepFilter:
		return true
	default:
		return false
	}
}

func validUnitStatus(status string) bool {
	return status == StatusUnitMonitoring || status == StatusUnitMaint
}

func validPeriodMonth(m string) bool {
	return periodMonthRegex.MatchString(strings.TrimSpace(m))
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
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique") || strings.Contains(s, "duplicate")
}

// CreateUnit 登记污水厂高耗能工艺单元台账。
func CreateUnit(db *gorm.DB, plantIDs []uint, row *EnergyUnit) error {
	if db == nil || row == nil {
		return invalid("高耗能单元参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.UnitCode = strings.TrimSpace(row.UnitCode)
	row.UnitName = strings.TrimSpace(row.UnitName)
	row.ProcessStage = strings.TrimSpace(row.ProcessStage)
	row.Status = strings.TrimSpace(row.Status)
	if row.Status == "" {
		row.Status = StatusUnitMonitoring
	}
	if row.PlantID == 0 || row.UnitCode == "" || utf8.RuneCountInString(row.UnitCode) > 64 {
		return invalid("所属厂站与单元编码不能为空且长度不超过64")
	}
	if row.UnitName == "" || utf8.RuneCountInString(row.UnitName) > 128 {
		return invalid("高耗能单元名称不能为空且长度不超过128")
	}
	if !validProcessStage(row.ProcessStage) {
		return invalid("工艺段仅支持鼓风曝气、进水提升、污泥脱水或深度过滤")
	}
	if !finite(row.BenchKwhPerM3) || row.BenchKwhPerM3 <= 0 || row.BenchKwhPerM3 > maxBenchKwhPerM3 {
		return invalid("基准吨水电耗必须大于 0 且不超过合理业务上限")
	}
	if !validUnitStatus(row.Status) {
		return invalid("单元状态仅支持运行监控或检修停运")
	}
	row.BenchKwhPerM3 = httputil.Round4(row.BenchKwhPerM3)
	if row.BenchKwhPerM3 <= 0 {
		return invalid("基准吨水电耗必须大于 0 kWh/m³")
	}
	row.ID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueConstraintErr(err) {
			return conflict("高耗能单元编码已存在")
		}
		return err
	}
	return nil
}

// CreatePowerLog 录入单元吨水电耗监测记录：
// 事务内锁定同厂同月 EnergyMonthLock（已定稿锁定则硬拦截禁止补录）、行锁校验单元处于运行监控、
// 服务端自动核算吨水电耗与超耗偏差率，超过 15% 自动触发红牌告警置为超耗待核。
func CreatePowerLog(db *gorm.DB, plantIDs []uint, row *UnitPowerLog) error {
	if db == nil || row == nil {
		return invalid("吨水电耗记录参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.UnitID == 0 || row.LogNo == "" || utf8.RuneCountInString(row.LogNo) > 64 {
		return invalid("所属厂站、高耗能单元与监测单号不能为空且长度不超过64")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("核算月份格式须为 YYYY-MM")
	}
	if !finite(row.TreatedM3) || row.TreatedM3 <= 0 || row.TreatedM3 > maxTreatedM3 {
		return invalid("处理水量必须大于 0 且不超过 1e11 m³")
	}
	if !finite(row.PowerKwh) || row.PowerKwh <= 0 || row.PowerKwh > maxPowerKwh {
		return invalid("耗电量必须大于 0 且不超过 1e11 kWh")
	}
	if row.OperatorUserID == 0 || row.Operator == "" || utf8.RuneCountInString(row.Operator) > 64 {
		return invalid("无法识别当前电耗登记操作人或姓名长度超限")
	}

	now := time.Now().UTC()
	if row.LoggedAt == nil || row.LoggedAt.IsZero() {
		t := now
		row.LoggedAt = &t
	} else {
		t := row.LoggedAt.UTC()
		if isFutureTime(t, now) {
			return invalid("电耗记录时间不得晚于当前时间")
		}
		row.LoggedAt = &t
	}

	row.TreatedM3 = httputil.Round2(row.TreatedM3)
	row.PowerKwh = httputil.Round2(row.PowerKwh)
	if row.TreatedM3 <= 0 || row.PowerKwh <= 0 {
		return invalid("处理水量与耗电量折算后必须大于 0")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 事务内行锁检查同 (plant_id, period_month) 月度定稿锁，已定稿锁定严禁补录。
		var lock EnergyMonthLock
		lockErr := httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			First(&lock).Error
		if lockErr == nil {
			if lock.Status == StatusLockFinalized {
				return invalid("该厂站当月能效已定稿锁定，严禁补录电耗记录")
			}
		} else if !errors.Is(lockErr, gorm.ErrRecordNotFound) {
			return lockErr
		}

		// 2. 事务内行锁校验同厂站高耗能单元存在且处于运行监控状态。
		var unit EnergyUnit
		if err := httputil.ApplyPlantScope(tx.Model(&EnergyUnit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", row.UnitID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该高耗能单元")
			}
			return err
		}
		if unit.Status != StatusUnitMonitoring {
			return invalid("该高耗能单元处于检修停运状态，禁止录入吨水电耗")
		}
		if unit.BenchKwhPerM3 <= 0 {
			return invalid("高耗能单元基准吨水电耗配置异常")
		}

		// 3. 服务端自动核算吨水电耗与超耗偏差率，Round 前严防除法溢出 (+Inf/NaN) 静默归零绕过红牌。
		rawUnitKwh := row.PowerKwh / row.TreatedM3
		if !finite(rawUnitKwh) {
			return invalid("实测吨水电耗计算溢出，请核对处理水量与耗电量")
		}
		unitKwh := httputil.Round4(rawUnitKwh)
		if !finite(unitKwh) {
			return invalid("实测吨水电耗计算结果无效")
		}
		rawOverPctRaw := (rawUnitKwh - unit.BenchKwhPerM3) / unit.BenchKwhPerM3 * 100.0
		rawOverPct := (unitKwh - unit.BenchKwhPerM3) / unit.BenchKwhPerM3 * 100.0
		if !finite(rawOverPctRaw) || !finite(rawOverPct) {
			return invalid("超耗偏差率计算溢出，请核对耗电量与基准单耗")
		}
		overPct := httputil.Round2(rawOverPct)
		if !finite(overPct) {
			return invalid("超耗偏差率计算结果无效")
		}

		row.ID = 0
		row.UnitKwhPerM3 = unitKwh
		row.OverPct = overPct
		row.OverAlert = row.OverPct > overAlertThresholdPct
		if row.OverAlert {
			row.Status = StatusLogOverPending
		} else {
			row.Status = StatusLogNormal
		}
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.ReviewNote = ""
		row.ReviewedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("电耗监测单号已存在")
			}
			return err
		}
		return nil
	})
}

// ReviewPowerLog 执行红牌超耗记录异人归因复核，校验非空说明、异人门禁与条件原子更新 RowsAffected == 1。
func ReviewPowerLog(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerUserID uint, note string, at time.Time) (*UnitPowerLog, error) {
	if db == nil || id == 0 {
		return nil, invalid("电耗记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	note = strings.TrimSpace(note)
	if reviewerUserID == 0 || reviewer == "" || utf8.RuneCountInString(reviewer) > 64 {
		return nil, invalid("无法识别当前超耗复核人或姓名长度超限")
	}
	if note == "" {
		return nil, invalid("请填写红牌超耗归因复核说明")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}
	atUTC := at.UTC()
	if isFutureTime(atUTC, now) {
		return nil, invalid("复核时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读预查外键，事务内严格统一锁序：EnergyMonthLock -> EnergyUnit -> UnitPowerLog，彻底消除 AB-BA 死锁。
	var probe UnitPowerLog
	if err := httputil.ApplyPlantScope(db.Model(&UnitPowerLog{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated UnitPowerLog
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 先锁同厂同月 EnergyMonthLock：若对应月度定稿锁已定稿，禁止修改历史复核记录。
		var lock EnergyMonthLock
		lockErr := httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", probe.PlantID, probe.PeriodMonth).
			First(&lock).Error
		if lockErr == nil && lock.Status == StatusLockFinalized {
			return invalid("该厂站当月能效已定稿锁定，禁止变更历史复核状态")
		} else if lockErr != nil && !errors.Is(lockErr, gorm.ErrRecordNotFound) {
			return lockErr
		}

		// 2. 再锁关联 EnergyUnit，保持全局一致锁序。
		var unit EnergyUnit
		if err := httputil.ApplyPlantScope(tx.Model(&EnergyUnit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", probe.UnitID, probe.PlantID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		// 3. 最后锁目标 UnitPowerLog 并校验外键与状态。
		var row UnitPowerLog
		if err := httputil.ApplyPlantScope(tx.Model(&UnitPowerLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if row.PeriodMonth != probe.PeriodMonth || row.UnitID != probe.UnitID {
			return conflict("电耗监测记录归属关系已变化，请刷新后重试")
		}
		if row.Status != StatusLogOverPending {
			return invalid("仅超耗待核状态的红牌记录支持归因复核")
		}
		if sameActor(reviewerUserID, row.OperatorUserID, reviewer, row.Operator) {
			return invalid("红牌超耗复核人与电耗操作人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&UnitPowerLog{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, StatusLogOverPending).
			Updates(map[string]any{
				"status":           StatusLogReviewed,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerUserID,
				"review_note":      note,
				"reviewed_at":      &atUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("电耗记录状态已变化，复核归因失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&UnitPowerLog{}), "plant_id", plantIDs).First(&updated, "id = ?", row.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreatePeakShiftPlan 提交低谷错峰曝气优化方案，硬校验单元运行监控、目标节电率 (0, 40%] 与 DO 安全下限 >= 1.5 mg/L。
func CreatePeakShiftPlan(db *gorm.DB, plantIDs []uint, row *PeakShiftPlan) error {
	if db == nil || row == nil {
		return invalid("错峰曝气方案参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.PlanNo = strings.TrimSpace(row.PlanNo)
	row.StrategyDesc = strings.TrimSpace(row.StrategyDesc)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.UnitID == 0 || row.PlanNo == "" || utf8.RuneCountInString(row.PlanNo) > 64 {
		return invalid("所属厂站、高耗能单元与方案编号不能为空且长度不超过64")
	}
	if row.StrategyDesc == "" {
		return invalid("请填写低谷错峰曝气调控策略说明")
	}
	if row.ProposerUserID == 0 || row.Proposer == "" || utf8.RuneCountInString(row.Proposer) > 64 {
		return invalid("无法识别当前方案提报人或姓名长度超限")
	}
	if !finite(row.TargetSavePct) || row.TargetSavePct <= 0 || row.TargetSavePct > maxTargetSavePct {
		return invalid("目标节电率须位于 (0, 40]% 合理范围内")
	}
	if !finite(row.DoLowerBoundMgL) || row.DoLowerBoundMgL < minSafeDoMgL {
		return invalid("溶解氧 DO 控制下限不得低于 1.5 mg/L 安全红线，严禁危及硝化出水水质")
	}
	row.TargetSavePct = httputil.Round2(row.TargetSavePct)
	row.DoLowerBoundMgL = httputil.Round2(row.DoLowerBoundMgL)
	if row.TargetSavePct <= 0 || row.TargetSavePct > maxTargetSavePct {
		return invalid("目标节电率须位于 (0, 40]% 合理范围内")
	}
	if row.DoLowerBoundMgL < minSafeDoMgL {
		return invalid("溶解氧 DO 控制下限不得低于 1.5 mg/L 安全红线")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var unit EnergyUnit
		if err := httputil.ApplyPlantScope(tx.Model(&EnergyUnit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", row.UnitID, row.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该高耗能单元")
			}
			return err
		}
		if unit.Status != StatusUnitMonitoring {
			return invalid("该高耗能单元处于检修停运状态，禁止提交错峰曝气方案")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusPlanPending

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("错峰曝气方案编号已存在")
			}
			return err
		}
		return nil
	})
}

// ApprovePeakShiftPlan 执行低谷错峰曝气优化方案异人双签审批启用。
func ApprovePeakShiftPlan(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) (*PeakShiftPlan, error) {
	if db == nil || id == 0 {
		return nil, invalid("错峰曝气方案编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前双签审批人或姓名长度超限")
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

	// 事务外只读预查父单元外键，事务内严格遵循 EnergyUnit -> PeakShiftPlan 锁序，消除 AB-BA 死锁。
	var probe PeakShiftPlan
	if err := httputil.ApplyPlantScope(db.Model(&PeakShiftPlan{}), "plant_id", plantIDs).
		First(&probe, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated PeakShiftPlan
	err := db.Transaction(func(tx *gorm.DB) error {
		var unit EnergyUnit
		if err := httputil.ApplyPlantScope(tx.Model(&EnergyUnit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&unit, "id = ? AND plant_id = ?", probe.UnitID, probe.PlantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该高耗能单元")
			}
			return err
		}

		var plan PeakShiftPlan
		if err := httputil.ApplyPlantScope(tx.Model(&PeakShiftPlan{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&plan, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if plan.UnitID != unit.ID {
			return conflict("错峰曝气方案与高耗能单元归属关系不一致")
		}
		if plan.Status != StatusPlanPending {
			return invalid("该错峰曝气方案已启用或状态不可审批")
		}
		if plan.DoLowerBoundMgL < minSafeDoMgL {
			return invalid("方案溶解氧 DO 下限低于 1.5 mg/L 安全红线，禁止审批启用")
		}
		if plan.TargetSavePct <= 0 || plan.TargetSavePct > maxTargetSavePct {
			return invalid("方案目标节电率超出安全范围，禁止审批启用")
		}
		if sameActor(approverUserID, plan.ProposerUserID, approver, plan.Proposer) {
			return invalid("错峰方案双签审批人与方案提报人必须为不同人员")
		}
		if unit.Status != StatusUnitMonitoring {
			return invalid("关联高耗能单元非运行监控状态，禁止启用错峰曝气方案")
		}

		res := httputil.ApplyPlantScope(tx.Model(&PeakShiftPlan{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", plan.ID, plan.PlantID, StatusPlanPending).
			Updates(map[string]any{
				"status":           StatusPlanEnabled,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &atUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("错峰曝气方案状态已变化，双签审批失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&PeakShiftPlan{}), "plant_id", plantIDs).First(&updated, "id = ?", plan.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// summarizeMonthLogs 以 FOR UPDATE 当前读汇总厂站指定月份全部电耗监测记录，返回总水量、总电耗、加权吨水电耗、记录数与待核红牌数。
func summarizeMonthLogs(tx *gorm.DB, plantIDs []uint, plantID uint, periodMonth string) (totalTreatedM3, totalPowerKwh, avgKwhPerM3 float64, totalCount, openOverCount int, err error) {
	var logs []UnitPowerLog
	if err = httputil.ApplyPlantScope(tx.Model(&UnitPowerLog{}), "plant_id", plantIDs).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
		Order("id ASC").
		Find(&logs).Error; err != nil {
		return 0, 0, 0, 0, 0, err
	}
	totalCount = len(logs)
	var sumM3, sumKwh float64
	for _, item := range logs {
		sumM3 += item.TreatedM3
		sumKwh += item.PowerKwh
		if item.Status == StatusLogOverPending {
			openOverCount++
		}
	}
	if !finite(sumM3) || !finite(sumKwh) {
		return 0, 0, 0, 0, 0, invalid("月度电耗汇总数值溢出")
	}
	totalTreatedM3 = httputil.Round2(sumM3)
	totalPowerKwh = httputil.Round2(sumKwh)
	avgKwhPerM3 = httputil.Round4(httputil.SafeDiv(sumKwh, sumM3))
	return totalTreatedM3, totalPowerKwh, avgKwhPerM3, totalCount, openOverCount, nil
}

// CreateMonthLock 创建厂站月度能效定稿单，自动汇总当月全部电耗（防除零）；同 (plant_id, period_month) 唯一冲突返回 409。
func CreateMonthLock(db *gorm.DB, plantIDs []uint, row *EnergyMonthLock) error {
	if db == nil || row == nil {
		return invalid("月度能效定稿单参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.LockNo = strings.TrimSpace(row.LockNo)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.LockNo == "" || utf8.RuneCountInString(row.LockNo) > 64 {
		return invalid("所属厂站与定稿单号不能为空且长度不超过64")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("定稿月份格式须为 YYYY-MM")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前月度定稿发起人或姓名长度超限")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var existing EnergyMonthLock
		err := httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			First(&existing).Error
		if err == nil {
			return conflict("该厂站该月份已存在月度能效定稿单，禁止重复发起")
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		totalM3, totalKwh, avgKwh, _, _, err := summarizeMonthLogs(tx, plantIDs, row.PlantID, row.PeriodMonth)
		if err != nil {
			return err
		}

		row.ID = 0
		row.TotalTreatedM3 = totalM3
		row.TotalPowerKwh = totalKwh
		row.AvgKwhPerM3 = avgKwh
		row.Approver = ""
		row.ApproverUserID = 0
		row.LockedAt = nil
		row.Status = StatusLockPending

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("该厂站该月份定稿单或定稿单号已存在")
			}
			return err
		}
		return nil
	})
}

// FinalizeMonthLock 执行月度能效异人双签定稿锁定：
// 事务内行锁协调 (plant_id, period_month)，校验当月至少 1 条电耗记录且无未闭环超耗待核记录、异人双签，
// 条件原子更新 RowsAffected == 1，定稿锁定后严禁该月补录电耗。
func FinalizeMonthLock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, at time.Time) (*EnergyMonthLock, error) {
	if db == nil || id == 0 {
		return nil, invalid("月度能效定稿单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前双签定稿人或姓名长度超限")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}
	atUTC := at.UTC()
	if isFutureTime(atUTC, now) {
		return nil, invalid("定稿锁定时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var locked EnergyMonthLock
	err := db.Transaction(func(tx *gorm.DB) error {
		var row EnergyMonthLock
		if err := httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.Status != StatusLockPending {
			return invalid("该月度能效定稿单已锁定或状态不可操作")
		}
		if sameActor(approverUserID, row.CreatorUserID, approver, row.Creator) {
			return invalid("月度定稿双签审批人与发起人必须为不同人员")
		}

		totalM3, totalKwh, avgKwh, totalCnt, openOverCnt, err := summarizeMonthLogs(tx, plantIDs, row.PlantID, row.PeriodMonth)
		if err != nil {
			return err
		}
		if totalCnt == 0 {
			return invalid("当月尚无任何吨水电耗监测记录，禁止定稿锁定")
		}
		if openOverCnt > 0 {
			return invalid("当月仍存在未复核归因的超耗待核红牌记录，禁止定稿锁定")
		}

		res := httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, StatusLockPending).
			Updates(map[string]any{
				"total_treated_m3": totalM3,
				"total_power_kwh":  totalKwh,
				"avg_kwh_per_m3":   avgKwh,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"status":           StatusLockFinalized,
				"locked_at":        &atUTC,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("月度能效定稿单状态已变化，锁定失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&EnergyMonthLock{}), "plant_id", plantIDs).First(&locked, "id = ?", row.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &locked, nil
}
