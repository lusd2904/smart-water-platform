package supplychem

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

const emergencyBoostMultiplier = 1.5

var (
	writeMu          sync.Mutex
	periodMonthRegex = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(msg string) error       { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error     { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error      { return requestError{code: http.StatusConflict, message: msg} }

// EnsureSchema 幂等初始化 T83-03 水厂混凝消毒投加管控四张核心数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&DoseLine{}, &DoseLog{}, &EmergencyBoost{}, &MonthChemLock{})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validChemType(t string) bool {
	switch t {
	case ChemTypePAC, ChemTypePAM, ChemTypeNaClO:
		return true
	default:
		return false
	}
}

func validPeriodMonth(m string) bool {
	return periodMonthRegex.MatchString(strings.TrimSpace(m))
}

func validNotFuture(t time.Time, now time.Time) bool {
	return !t.IsZero() && !t.UTC().After(now.UTC().Add(time.Minute))
}

// sameActor 严格异人双签判重：任一 uid==0 视为身份不完整直接拒绝，并辅以姓名 trim+忽略大小写兜底。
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
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "error 1062") ||
		strings.Contains(msg, "unique") ||
		strings.Contains(msg, "duplicate")
}

// CreateDoseLine 新增供水厂药剂投加线台账，服务端初始化基准/红线参数与正常投加状态。
func CreateDoseLine(db *gorm.DB, plantIDs []uint, row *DoseLine) error {
	if db == nil || row == nil {
		return invalid("投加线参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LineCode = strings.TrimSpace(row.LineCode)
	row.LineName = strings.TrimSpace(row.LineName)
	row.ChemType = strings.TrimSpace(row.ChemType)
	if row.PlantID == 0 || row.LineCode == "" || utf8.RuneCountInString(row.LineCode) > 64 || row.LineName == "" || utf8.RuneCountInString(row.LineName) > 128 {
		return invalid("水厂、投加线编码与名称不能为空且长度需合法")
	}
	if !validChemType(row.ChemType) {
		return invalid("药剂类型仅支持聚合氯化铝PAC、聚丙烯酰胺PAM或次氯酸钠")
	}
	if !finite(row.StdDoseMgL) || !finite(row.MaxDoseMgL) {
		return invalid("基准投加率与常规红线上限必须为有限数值")
	}
	row.StdDoseMgL = httputil.Round3(row.StdDoseMgL)
	row.MaxDoseMgL = httputil.Round3(row.MaxDoseMgL)
	if row.StdDoseMgL <= 0 || row.MaxDoseMgL <= row.StdDoseMgL {
		return invalid("基准投加率须大于 0 且常规红线上限须大于基准投加率")
	}

	row.ID = 0
	row.Status = LineStatusNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isUniqueConstraintErr(err) {
			return conflict("投加线编码已存在")
		}
		return err
	}
	return nil
}

// calcMonthStats 汇总厂站指定月份药耗总量、平均偏差率，以及厂站当前未闭环锁线数与待审批提量单数。
func calcMonthStats(tx *gorm.DB, plantID uint, periodMonth string) (totalKg float64, avgDevPct float64, openLockCount int, pendingBoostCount int, err error) {
	var logs []DoseLog
	if err = tx.Where("plant_id = ? AND period_month = ?", plantID, periodMonth).Find(&logs).Error; err != nil {
		return 0, 0, 0, 0, err
	}
	if len(logs) > 0 {
		var sumKg, sumDev float64
		for _, l := range logs {
			sumKg += l.ActualKg
			sumDev += l.DeviationPct
		}
		totalKg = httputil.Round3(sumKg)
		avgDevPct = httputil.Round2(sumDev / float64(len(logs)))
	}
	var lockedCnt int64
	if err = tx.Model(&DoseLine{}).
		Where("plant_id = ? AND status = ?", plantID, LineStatusLocked).
		Count(&lockedCnt).Error; err != nil {
		return 0, 0, 0, 0, err
	}
	var pendingCnt int64
	if err = tx.Model(&EmergencyBoost{}).
		Where("plant_id = ? AND status = ?", plantID, BoostStatusPending).
		Count(&pendingCnt).Error; err != nil {
		return 0, 0, 0, 0, err
	}
	return totalKg, avgDevPct, int(lockedCnt), int(pendingCnt), nil
}

// CreateDoseLog 登记水厂投加运行记录：
// 1) 校验进水量/投加量舍入后大于 0、非有限数拒绝、投加时间不得晚于 now+1m；
// 2) 当月已定稿锁定时禁止新增投加；
// 3) 服务端核算 actual_dose_mg_l = actual_kg * 1000 / inflow_m3 与偏差率；
// 4) 超常规红线且无有效未过期高浊应急提量单（或仍超应急上限）时，事务内自动锁线并单调推进 last_lock_id / last_lock_at。
func CreateDoseLog(db *gorm.DB, plantIDs []uint, row *DoseLog, now time.Time) error {
	if db == nil || row == nil {
		return invalid("投加记录参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.LogNo = strings.TrimSpace(row.LogNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.LineID == 0 || row.LogNo == "" || utf8.RuneCountInString(row.LogNo) > 64 {
		return invalid("水厂、投加线与投加单号不能为空且长度不超过64")
	}
	if row.Operator == "" || row.OperatorUserID == 0 || utf8.RuneCountInString(row.Operator) > 64 {
		return invalid("无法识别当前投加操作人或姓名长度超限")
	}
	if !finite(row.InflowM3) || !finite(row.ActualKg) {
		return invalid("进水量与实际投加量必须为有限数值")
	}
	row.InflowM3 = httputil.Round2(row.InflowM3)
	row.ActualKg = httputil.Round3(row.ActualKg)
	if row.InflowM3 <= 0 {
		return invalid("进水量必须大于 0（保留两位小数后不得为 0）")
	}
	if row.ActualKg <= 0 {
		return invalid("实际投加量必须大于 0（保留三位小数后不得为 0）")
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.DosedAt == nil || row.DosedAt.IsZero() {
		ts := now
		row.DosedAt = &ts
	} else {
		if !validNotFuture(*row.DosedAt, now) {
			return invalid("投加时间不得晚于当前时间")
		}
		ts := row.DosedAt.UTC()
		row.DosedAt = &ts
	}

	derivedMonth := row.DosedAt.UTC().Format("2006-01")
	if row.PeriodMonth == "" {
		row.PeriodMonth = derivedMonth
	} else {
		if !validPeriodMonth(row.PeriodMonth) {
			return invalid("归属月份格式须为 YYYY-MM")
		}
		if row.PeriodMonth != derivedMonth {
			return invalid("归属月份必须与投加时间所在月份一致")
		}
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 严格锁序：MonthChemLock -> DoseLine -> EmergencyBoost，避免死锁并阻断与月报定稿并发竞态。
		var mlock MonthChemLock
		mErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			First(&mlock).Error
		if mErr == nil {
			if mlock.Status == MonthLockStatusLocked {
				return invalid("该月度药耗考核已定稿锁定，禁止新增投加记录")
			}
		} else if !errors.Is(mErr, gorm.ErrRecordNotFound) {
			return mErr
		}

		var line DoseLine
		if err := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}

		// 若首次未查到月度锁行，在拿到 DoseLine 行锁后复核一次，防止与月度定稿事务交错通过校验。
		if errors.Is(mErr, gorm.ErrRecordNotFound) {
			var recheck MonthChemLock
			rErr := tx.Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
				First(&recheck).Error
			if rErr == nil {
				mlock = recheck
				mErr = nil
				if mlock.Status == MonthLockStatusLocked {
					return invalid("该月度药耗考核已定稿锁定，禁止新增投加记录")
				}
			} else if !errors.Is(rErr, gorm.ErrRecordNotFound) {
				return rErr
			}
		}

		rawDose := row.ActualKg * 1000.0 / row.InflowM3
		if !finite(rawDose) {
			return invalid("实测投加率计算结果异常")
		}
		actualDose := httputil.Round3(rawDose)
		if !finite(actualDose) || actualDose <= 0 {
			return invalid("实测投加率过小或计算异常")
		}
		rawDev := (rawDose - line.StdDoseMgL) / line.StdDoseMgL * 100.0
		if !finite(rawDev) {
			return invalid("投加偏差率计算结果异常")
		}
		devPct := httputil.Round2(rawDev)

		effectiveLimit := line.MaxDoseMgL
		var matchedBoostID uint
		overRedline := false
		status := LogStatusNormal

		if actualDose > line.MaxDoseMgL || rawDose > line.MaxDoseMgL+1e-9 {
			// 超常规红线时，仅当存在已生效且未过期（晚于当前时间及投加时间）的高浊应急提量单才允许容忍至其上限（最高 150%）。
			checkAt := now
			if row.DosedAt.UTC().After(checkAt) {
				checkAt = row.DosedAt.UTC()
			}
			var boost EmergencyBoost
			bErr := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
				Where("plant_id = ? AND line_id = ? AND status = ? AND valid_until IS NOT NULL AND valid_until > ?",
					row.PlantID, line.ID, BoostStatusActive, checkAt).
				Order("requested_dose_mg_l DESC, id DESC").
				First(&boost).Error
			if bErr != nil && !errors.Is(bErr, gorm.ErrRecordNotFound) {
				return bErr
			}
			if bErr == nil {
				hardCap := httputil.Round3(line.MaxDoseMgL * emergencyBoostMultiplier)
				boostLimit := httputil.Round3(boost.RequestedDoseMgL)
				if boostLimit > hardCap {
					boostLimit = hardCap
				}
				if boostLimit > effectiveLimit {
					effectiveLimit = boostLimit
				}
				if actualDose <= effectiveLimit && rawDose <= effectiveLimit+1e-9 {
					matchedBoostID = boost.ID
					overRedline = false
					status = LogStatusBoosted
				} else {
					overRedline = true
					status = LogStatusOverRedline
				}
			} else {
				overRedline = true
				status = LogStatusOverRedline
			}
		}

		row.ID = 0
		row.StdDoseMgL = line.StdDoseMgL
		row.MaxDoseMgL = line.MaxDoseMgL
		row.EffectiveLimitMgL = effectiveLimit
		row.ActualDoseMgL = actualDose
		row.DeviationPct = devPct
		row.OverRedline = overRedline
		row.BoostID = matchedBoostID
		row.Status = status

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("投加单号已存在")
			}
			return err
		}

		if row.OverRedline {
			nextLockID := row.ID
			if line.LastLockID > nextLockID {
				nextLockID = line.LastLockID
			}
			nextLockAt := row.DosedAt.UTC()
			if line.LastLockAt != nil && !line.LastLockAt.IsZero() && line.LastLockAt.UTC().After(nextLockAt) {
				nextLockAt = line.LastLockAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ?", line.ID, row.PlantID).
				Updates(map[string]any{
					"status":              LineStatusLocked,
					"last_lock_id":        nextLockID,
					"last_lock_at":        &nextLockAt,
					"last_locker":         row.Operator,
					"last_locker_user_id": row.OperatorUserID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("投加线锁线状态更新冲突")
			}
		}

		// 若该月已有待定稿草稿，仅同步统计指标，严禁覆写 creator/creator_user_id。
		if mErr == nil && mlock.Status == MonthLockStatusDraft {
			totalKg, avgDev, openLocks, pendingBoosts, err := calcMonthStats(tx, row.PlantID, row.PeriodMonth)
			if err != nil {
				return err
			}
			if err := tx.Model(&MonthChemLock{}).
				Where("id = ? AND plant_id = ? AND status = ?", mlock.ID, row.PlantID, MonthLockStatusDraft).
				Updates(map[string]any{
					"total_kg":            totalKg,
					"avg_deviation_pct":   avgDev,
					"open_lock_count":     openLocks,
					"pending_boost_count": pendingBoosts,
				}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// UnlockDoseLine 异人双签解除超红线锁线投加线：
// 1) 仅超红线锁线状态允许解锁，解锁人不得等同于锁线人；
// 2) 须满足以下任一恢复条件：
//   - 存在锁后合格正常投加记录（id > last_lock_id && dosed_at > last_lock_at && status=='正常'），且解锁人不同于该合格投加操作人；
//   - 或存在已生效且未过期的高浊应急提量单（status=='已生效' && valid_until > now），且解锁人不同于该提量单申请人。
func UnlockDoseLine(db *gorm.DB, id uint, plantIDs []uint, actorName string, actorID uint, now time.Time) (*DoseLine, error) {
	if db == nil || id == 0 {
		return nil, invalid("投加线编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	actorName = strings.TrimSpace(actorName)
	if actorID == 0 || actorName == "" {
		return nil, invalid("无法识别当前解锁审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updated DoseLine
	err := db.Transaction(func(tx *gorm.DB) error {
		var line DoseLine
		if err := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ?", id).Error; err != nil {
			return err
		}
		if line.Status != LineStatusLocked {
			return invalid("仅超红线锁线状态的投加线允许解锁")
		}
		if sameActor(actorID, line.LastLockerUserID, actorName, line.LastLocker) {
			return invalid("解锁审批人不得等同于锁线人")
		}

		// 检查途径一：锁后最新一条投加记录（去除合格预过滤，先取最新一条再断言其满足 !OverRedline && Status == LogStatusNormal）
		var latestLog DoseLog
		hasPassLog := false
		passLogActorConflict := false
		nowPlus1m := now.Add(time.Minute)
		logQ := httputil.ApplyPlantScope(tx.Model(&DoseLog{}), "plant_id", plantIDs).
			Where("plant_id = ? AND line_id = ? AND dosed_at IS NOT NULL AND dosed_at <= ?",
				line.PlantID, line.ID, nowPlus1m)
		if line.LastLockID > 0 {
			if line.LastLockAt == nil || line.LastLockAt.IsZero() {
				return invalid("缺少有效的锁线基准时间，禁止解锁")
			}
			logQ = logQ.Where("id > ? AND dosed_at > ?", line.LastLockID, line.LastLockAt.UTC())
		}
		if lErr := logQ.Order("dosed_at DESC, id DESC").First(&latestLog).Error; lErr == nil {
			if !latestLog.OverRedline && latestLog.Status == LogStatusNormal &&
				latestLog.DosedAt != nil && !latestLog.DosedAt.UTC().After(nowPlus1m) &&
				(line.LastLockID == 0 || (latestLog.ID > line.LastLockID && line.LastLockAt != nil && latestLog.DosedAt.UTC().After(line.LastLockAt.UTC()))) {
				if sameActor(actorID, latestLog.OperatorUserID, actorName, latestLog.Operator) {
					passLogActorConflict = true
				} else {
					hasPassLog = true
				}
			}
		} else if !errors.Is(lErr, gorm.ErrRecordNotFound) {
			return lErr
		}

		// 检查途径二：已生效且未过期的高浊应急提量单
		hasActiveBoost := false
		boostActorConflict := false
		if !hasPassLog {
			var boosts []EmergencyBoost
			if bErr := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
				Where("plant_id = ? AND line_id = ? AND status = ? AND valid_until IS NOT NULL AND valid_until > ?",
					line.PlantID, line.ID, BoostStatusActive, now).
				Order("id DESC").
				Find(&boosts).Error; bErr != nil {
				return bErr
			}
			for _, b := range boosts {
				if sameActor(actorID, b.CreatorUserID, actorName, b.Creator) {
					boostActorConflict = true
					continue
				}
				hasActiveBoost = true
				break
			}
		}

		if !hasPassLog && !hasActiveBoost {
			if passLogActorConflict {
				return invalid("解锁审批人不得等同于锁后合格投加操作人")
			}
			if boostActorConflict {
				return invalid("解锁审批人不得等同于高浊应急提量申请人")
			}
			return invalid("缺少锁线后的合格正常投加记录或已生效未过期的高浊应急提量单，禁止解锁")
		}

		res := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", line.ID, line.PlantID, LineStatusLocked).
			Update("status", LineStatusNormal)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("投加线状态已变化，解锁失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			First(&updated, "id = ?", line.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateEmergencyBoost 提交高浊度/突发水质应急提量申请（上限强制 <= 150% 常规红线，有效期晚于当前时间）。
func CreateEmergencyBoost(db *gorm.DB, plantIDs []uint, row *EmergencyBoost, now time.Time) error {
	if db == nil || row == nil {
		return invalid("应急提量申请参数无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return forbidden("无权访问该厂站数据")
	}
	row.BoostNo = strings.TrimSpace(row.BoostNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.LineID == 0 || row.BoostNo == "" || utf8.RuneCountInString(row.BoostNo) > 64 || row.Reason == "" {
		return invalid("水厂、投加线、提量单号与高浊应急事由均不能为空且单号不超过64字符")
	}
	if row.Creator == "" || row.CreatorUserID == 0 || utf8.RuneCountInString(row.Creator) > 64 {
		return invalid("无法识别当前应急提量申请人或姓名长度超限")
	}
	if !finite(row.TurbidityNtu) || !finite(row.RequestedDoseMgL) {
		return invalid("原水浊度与申请投加率必须为有限数值")
	}
	row.TurbidityNtu = httputil.Round2(row.TurbidityNtu)
	row.RequestedDoseMgL = httputil.Round3(row.RequestedDoseMgL)
	if row.TurbidityNtu <= 0 {
		return invalid("原水浊度必须大于 0")
	}
	if row.RequestedDoseMgL <= 0 {
		return invalid("申请应急投加率必须大于 0")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.ValidUntil == nil || row.ValidUntil.IsZero() || !row.ValidUntil.UTC().After(now) {
		return invalid("应急提量有效期必须晚于当前时间")
	}
	vu := row.ValidUntil.UTC()
	row.ValidUntil = &vu

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var line DoseLine
		if err := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", row.LineID, row.PlantID).Error; err != nil {
			return err
		}
		maxAllowed := httputil.Round3(line.MaxDoseMgL * emergencyBoostMultiplier)
		if row.RequestedDoseMgL <= line.MaxDoseMgL {
			return invalid("申请应急投加率必须大于常规红线上限")
		}
		if row.RequestedDoseMgL > maxAllowed || row.RequestedDoseMgL > line.MaxDoseMgL*emergencyBoostMultiplier+1e-9 {
			return invalid("高浊应急提量上限不得超过常规红线上限的 150%")
		}

		row.ID = 0
		row.MaxDoseMgL = line.MaxDoseMgL
		row.Status = BoostStatusPending
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.ReviewNote = ""
		row.Closer = ""
		row.CloserUserID = 0
		row.ClosedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return conflict("应急提量单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveEmergencyBoost 异人三方双签批准高浊应急提量单生效：
// 1) 审批人不得等同于申请人；
// 2) 若投加线处于超红线锁线状态，审批人亦不得等同于锁线人；
// 3) 有效期必须晚于当前时间且申请剂量不超 150% 红线。
func ApproveEmergencyBoost(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, note string, now time.Time) (*EmergencyBoost, error) {
	if db == nil || id == 0 {
		return nil, invalid("应急提量单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前双签审批人或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读探测提量单归属的 line_id，确保事务内首条 SQL 即父->子行锁（DoseLine -> EmergencyBoost），避免固化旧 ReadView 与死锁。
	var pre EmergencyBoost
	if err := httputil.ApplyPlantScope(db.Model(&EmergencyBoost{}), "plant_id", plantIDs).
		First(&pre, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var updated EmergencyBoost
	err := db.Transaction(func(tx *gorm.DB) error {
		var line DoseLine
		if err := httputil.ApplyPlantScope(tx.Model(&DoseLine{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&line, "id = ? AND plant_id = ?", pre.LineID, pre.PlantID).Error; err != nil {
			return err
		}

		var boost EmergencyBoost
		if err := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&boost, "id = ? AND plant_id = ?", pre.ID, pre.PlantID).Error; err != nil {
			return err
		}
		if boost.LineID != line.ID {
			return conflict("应急提量单与投加线归属关系不一致")
		}
		if boost.Status != BoostStatusPending {
			return invalid("仅待审批状态的高浊应急提量单可执行双签审批")
		}
		if boost.ValidUntil == nil || !boost.ValidUntil.UTC().After(now) {
			return invalid("应急提量申请已超过有效期，禁止批准生效")
		}
		maxAllowed := httputil.Round3(line.MaxDoseMgL * emergencyBoostMultiplier)
		if boost.RequestedDoseMgL <= line.MaxDoseMgL || boost.RequestedDoseMgL > maxAllowed {
			return invalid("申请应急投加率超出常规红线 150% 上限，禁止批准")
		}
		if sameActor(approverID, boost.CreatorUserID, approver, boost.Creator) {
			return invalid("审批人与高浊应急提量申请人必须为不同人员")
		}
		if line.Status == LineStatusLocked && sameActor(approverID, line.LastLockerUserID, approver, line.LastLocker) {
			return invalid("投加线处于锁线状态时，审批人不得等同于锁线人")
		}

		res := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", boost.ID, boost.PlantID, BoostStatusPending).
			Updates(map[string]any{
				"status":           BoostStatusActive,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &now,
				"review_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("高浊应急提量单状态已变化，审批失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			First(&updated, "id = ?", boost.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// RejectEmergencyBoost 异人驳回待审批的高浊应急提量申请。
func RejectEmergencyBoost(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, note string, now time.Time) (*EmergencyBoost, error) {
	if db == nil || id == 0 {
		return nil, invalid("应急提量单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	note = strings.TrimSpace(note)
	if reviewerID == 0 || reviewer == "" || utf8.RuneCountInString(reviewer) > 64 {
		return nil, invalid("无法识别当前审批人或姓名长度超限")
	}
	if note == "" {
		return nil, invalid("驳回高浊应急提量申请须填写驳回说明")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updated EmergencyBoost
	err := db.Transaction(func(tx *gorm.DB) error {
		var boost EmergencyBoost
		if err := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&boost, "id = ?", id).Error; err != nil {
			return err
		}
		if boost.Status != BoostStatusPending {
			return invalid("仅待审批状态的高浊应急提量单允许驳回")
		}
		if sameActor(reviewerID, boost.CreatorUserID, reviewer, boost.Creator) {
			return invalid("驳回审批人与申请人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", boost.ID, boost.PlantID, BoostStatusPending).
			Updates(map[string]any{
				"status":           BoostStatusRejected,
				"approver":         reviewer,
				"approver_user_id": reviewerID,
				"approved_at":      &now,
				"review_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("高浊应急提量单状态已变化")
		}
		return httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			First(&updated, "id = ?", boost.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CloseEmergencyBoost 关闭已生效的高浊应急提量单，恢复按常规红线上限管控。
func CloseEmergencyBoost(db *gorm.DB, id uint, plantIDs []uint, closer string, closerID uint, now time.Time) (*EmergencyBoost, error) {
	if db == nil || id == 0 {
		return nil, invalid("应急提量单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	closer = strings.TrimSpace(closer)
	if closerID == 0 || closer == "" || utf8.RuneCountInString(closer) > 64 {
		return nil, invalid("无法识别当前关闭操作人或姓名长度超限")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updated EmergencyBoost
	err := db.Transaction(func(tx *gorm.DB) error {
		var boost EmergencyBoost
		if err := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&boost, "id = ?", id).Error; err != nil {
			return err
		}
		if boost.Status != BoostStatusActive {
			return invalid("仅已生效状态的高浊应急提量单允许关闭")
		}
		res := httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", boost.ID, boost.PlantID, BoostStatusActive).
			Updates(map[string]any{
				"status":         BoostStatusClosed,
				"closer":         closer,
				"closer_user_id": closerID,
				"closed_at":      &now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("高浊应急提量单状态已变化")
		}
		return httputil.ApplyPlantScope(tx.Model(&EmergencyBoost{}), "plant_id", plantIDs).
			First(&updated, "id = ?", boost.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateOrRefreshMonthLock 生成或刷新月度药耗考核草稿；
// 硬门禁：若草稿已存在，仅刷新汇总统计，严禁覆写既有 Creator/CreatorUserID；若已定稿则拒绝修改。
func CreateOrRefreshMonthLock(db *gorm.DB, plantIDs []uint, plantID uint, periodMonth, creator string, creatorID uint) (*MonthChemLock, error) {
	if db == nil || plantID == 0 {
		return nil, invalid("水厂编号无效")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, plantID) {
		return nil, forbidden("无权访问该厂站数据")
	}
	periodMonth = strings.TrimSpace(periodMonth)
	creator = strings.TrimSpace(creator)
	if !validPeriodMonth(periodMonth) {
		return nil, invalid("考核月份格式须为 YYYY-MM")
	}
	if creatorID == 0 || creator == "" || utf8.RuneCountInString(creator) > 64 {
		return nil, invalid("无法识别当前月度药耗发起人或姓名长度超限")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var result MonthChemLock
	err := db.Transaction(func(tx *gorm.DB) error {
		var existing MonthChemLock
		findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
			First(&existing).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}

		totalKg, avgDev, openLocks, pendingBoosts, statErr := calcMonthStats(tx, plantID, periodMonth)
		if statErr != nil {
			return statErr
		}

		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			created := MonthChemLock{
				PlantID:           plantID,
				PeriodMonth:       periodMonth,
				TotalKg:           totalKg,
				AvgDeviationPct:   avgDev,
				OpenLockCount:     openLocks,
				PendingBoostCount: pendingBoosts,
				Status:            MonthLockStatusDraft,
				Creator:           creator,
				CreatorUserID:     creatorID,
			}
			if cerr := tx.Create(&created).Error; cerr != nil {
				if !isUniqueConstraintErr(cerr) {
					return cerr
				}
				// 并发创建冲突时回退重查并保留原有 creator/creator_user_id
				if ferr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
					First(&existing).Error; ferr != nil {
					return ferr
				}
			} else {
				result = created
				return nil
			}
		}

		if existing.Status == MonthLockStatusLocked {
			return invalid("该月度药耗考核已定稿锁定，禁止重复发起或修改")
		}

		// 刷新草稿严禁修改 creator / creator_user_id！
		res := tx.Model(&MonthChemLock{}).
			Where("id = ? AND plant_id = ? AND status = ?", existing.ID, plantID, MonthLockStatusDraft).
			Updates(map[string]any{
				"total_kg":            totalKg,
				"avg_deviation_pct":   avgDev,
				"open_lock_count":     openLocks,
				"pending_boost_count": pendingBoosts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("月度药耗考核状态已变化")
		}
		return tx.First(&result, existing.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// LockMonthChemLock 异人双签定稿锁定月度药耗考核：
// 1) 事务内按固定锁序锁定 MonthChemLock -> 该厂站全部 DoseLine -> 待审批 EmergencyBoost；
// 2) 严格校验无未闭环超红线锁线投加线、无待审批高浊应急提量单；
// 3) 严格异人双签（approver != creator 且双方 uid != 0）；
// 4) 条件原子更新为已定稿并校验 RowsAffected == 1。
func LockMonthChemLock(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, at time.Time) (*MonthChemLock, error) {
	if db == nil || id == 0 {
		return nil, invalid("月度药耗考核记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" || utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("无法识别当前定稿审批人或姓名长度超限")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	} else {
		if !validNotFuture(at, now) {
			return nil, invalid("定稿时间不得晚于当前时间")
		}
		at = at.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var locked MonthChemLock
	err := db.Transaction(func(tx *gorm.DB) error {
		var row MonthChemLock
		if err := httputil.ApplyPlantScope(tx.Model(&MonthChemLock{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.Status != MonthLockStatusDraft {
			return invalid("该月度药耗考核已定稿锁定")
		}
		if sameActor(approverID, row.CreatorUserID, approver, row.Creator) {
			return invalid("定稿审批人与月报发起人必须为不同人员")
		}

		// 行锁协调该厂站全部投加线，消除与 CreateDoseLog 的并发锁线竞态。
		var lines []DoseLine
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ?", row.PlantID).
			Order("id ASC").
			Find(&lines).Error; err != nil {
			return err
		}
		openLockCount := 0
		for _, ln := range lines {
			if ln.Status == LineStatusLocked {
				openLockCount++
			}
		}
		if openLockCount > 0 {
			return invalid("该厂站仍存在未闭环的超红线锁线投加线，禁止月度药耗定稿")
		}

		var pendingBoosts []EmergencyBoost
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND status = ?", row.PlantID, BoostStatusPending).
			Order("id ASC").
			Find(&pendingBoosts).Error; err != nil {
			return err
		}
		if len(pendingBoosts) > 0 {
			return invalid("该厂站仍存在待审批的高浊应急提量单，禁止月度药耗定稿")
		}

		totalKg, avgDev, _, _, err := calcMonthStats(tx, row.PlantID, row.PeriodMonth)
		if err != nil {
			return err
		}

		res := httputil.ApplyPlantScope(tx.Model(&MonthChemLock{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, MonthLockStatusDraft).
			Updates(map[string]any{
				"total_kg":            totalKg,
				"avg_deviation_pct":   avgDev,
				"open_lock_count":     0,
				"pending_boost_count": 0,
				"status":              MonthLockStatusLocked,
				"approver":            approver,
				"approver_user_id":    approverID,
				"locked_at":           &at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("月度药耗考核状态已变化，定稿失败")
		}
		return httputil.ApplyPlantScope(tx.Model(&MonthChemLock{}), "plant_id", plantIDs).
			First(&locked, "id = ?", row.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &locked, nil
}
