package damtelemetry

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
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
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }

var (
	writeMu    sync.Mutex
	quarterReg = regexp.MustCompile(`^(\d{4})-Q([1-4])$`)
)

// EnsureSchema 初始化大坝安全监测领域数据表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&DamSensor{}, &SensorReading{}, &DamAlarm{}, &QuarterArchive{})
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

func validMetricType(m string) bool {
	switch m {
	case MetricSeepagePressure, MetricHorizDisplacement, MetricSettlement, MetricSeepageFlow:
		return true
	default:
		return false
	}
}

func quarterRange(q string) (time.Time, time.Time, bool) {
	m := quarterReg.FindStringSubmatch(strings.TrimSpace(q))
	if len(m) != 3 {
		return time.Time{}, time.Time{}, false
	}
	year, err1 := strconv.Atoi(m[1])
	qNum, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || year < 2000 || year > 2100 {
		return time.Time{}, time.Time{}, false
	}
	startMonth := time.Month((qNum-1)*3 + 1)
	start := time.Date(year, startMonth, 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 3, 0), true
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

// CreateSensor 登记水库大坝安全监测测点，强制校验阈值合法性并初始化为正常监测状态。
func CreateSensor(db *gorm.DB, row *DamSensor) error {
	if db == nil || row == nil {
		return invalid("测点参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.SensorCode = strings.TrimSpace(row.SensorCode)
	row.SensorName = strings.TrimSpace(row.SensorName)
	row.MetricType = strings.TrimSpace(row.MetricType)
	if row.SensorCode == "" || row.SensorName == "" {
		return invalid("测点编码与测点名称不能为空")
	}
	if !validMetricType(row.MetricType) {
		return invalid("监测指标类型必须为渗压、水平位移、沉降或渗流量")
	}
	if !isFinite(row.WarnThreshold) || !isFinite(row.RedThreshold) {
		return invalid("预警阈值与红警阈值必须为有效数值")
	}
	if row.RedThreshold <= row.WarnThreshold {
		return invalid("红警阈值必须严格大于预警阈值")
	}

	row.ID = 0
	row.LastAlarmID = 0
	row.LastAlarmAt = nil
	row.Status = SensorStatusNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateReading 录入测点读数；事务内锁定测点，超红警阈值自动锁定测点并生成红警待核告警单。
func CreateReading(db *gorm.DB, row *SensorReading, now time.Time) (*DamAlarm, error) {
	if db == nil || row == nil {
		return nil, invalid("监测读数参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if row.PlantID == 0 || row.SensorID == 0 {
		return nil, invalid("厂站或测点编号无效")
	}
	row.ReadingNo = strings.TrimSpace(row.ReadingNo)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.ReadingNo == "" {
		return nil, invalid("读数单号不能为空")
	}
	if row.OperatorUserID == 0 || row.Operator == "" {
		return nil, invalid("无法识别当前监测读数操作人")
	}
	if !isFinite(row.Value) {
		return nil, invalid("监测读数必须为有效数值")
	}
	if row.MeasuredAt == nil || row.MeasuredAt.IsZero() {
		t := now
		row.MeasuredAt = &t
	} else {
		if isFuture(row.MeasuredAt, now) {
			return nil, invalid("监测采集时间不得晚于当前时间")
		}
		t := row.MeasuredAt.UTC()
		row.MeasuredAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var triggered *DamAlarm
	err := db.Transaction(func(tx *gorm.DB) error {
		var sensor DamSensor
		if err := httputil.ApplyPlantScope(tx.Model(&DamSensor{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sensor, "id = ? AND plant_id = ?", row.SensorID, row.PlantID).Error; err != nil {
			return err
		}
		if sensor.Status == SensorStatusDisabled {
			return invalid("测点已停用，禁止录入监测读数")
		}

		row.ID = 0
		row.Passed = row.Value <= sensor.RedThreshold
		if err := tx.Create(row).Error; err != nil {
			return err
		}

		if !row.Passed {
			alarmID := row.ID
			if sensor.LastAlarmID > alarmID {
				alarmID = sensor.LastAlarmID
			}
			alarmAt := row.MeasuredAt.UTC()
			if sensor.LastAlarmAt != nil && sensor.LastAlarmAt.UTC().After(alarmAt) {
				alarmAt = sensor.LastAlarmAt.UTC()
			}
			up := httputil.ApplyPlantScope(tx.Model(&DamSensor{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ?", sensor.ID, row.PlantID).
				Updates(map[string]any{
					"status":        SensorStatusRedLocked,
					"last_alarm_id": alarmID,
					"last_alarm_at": &alarmAt,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("测点红警锁定状态更新冲突")
			}

			alarm := DamAlarm{
				PlantID:       row.PlantID,
				SensorID:      sensor.ID,
				ReadingID:     row.ID,
				AlarmNo:       fmt.Sprintf("DT-ALM-%d-%d", row.PlantID, row.ID),
				PeakValue:     row.Value,
				Creator:       row.Operator,
				CreatorUserID: row.OperatorUserID,
				Status:        AlarmStatusOpen,
			}
			if err := tx.Create(&alarm).Error; err != nil {
				return err
			}
			triggered = &alarm
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return triggered, nil
}

// CloseAlarm 执行大坝红警人工复测核验与异人双签销警；同测点无其他未销警告警时原子恢复正常监测。
func CloseAlarm(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, closeNote string, now time.Time) (*DamAlarm, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("告警编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	closeNote = strings.TrimSpace(closeNote)
	if reviewerID == 0 || reviewer == "" {
		return nil, invalid("无法识别当前销警复核人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated DamAlarm
	err := db.Transaction(func(tx *gorm.DB) error {
		var alarm DamAlarm
		if err := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&alarm, id).Error; err != nil {
			return err
		}
		if alarm.Status != AlarmStatusOpen {
			return invalid("告警单状态已变化，无法重复销警")
		}
		if sameActor(reviewerID, alarm.CreatorUserID, reviewer, alarm.Creator) {
			return invalid("销警复核人与告警触发人必须为不同人员")
		}

		var sensor DamSensor
		if err := httputil.ApplyPlantScope(tx.Model(&DamSensor{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sensor, "id = ? AND plant_id = ?", alarm.SensorID, alarm.PlantID).Error; err != nil {
			return err
		}
		if sensor.Status != SensorStatusRedLocked {
			return invalid("仅处于红警锁定状态的测点可执行销警")
		}
		if sensor.LastAlarmID == 0 || sensor.LastAlarmAt == nil {
			return invalid("测点缺少有效的红警锁定基线记录")
		}

		lastAt := sensor.LastAlarmAt.UTC()
		var latestAny SensorReading
		err := httputil.ApplyPlantScope(tx.Model(&SensorReading{}), "plant_id", []uint{alarm.PlantID}).
			Where("sensor_id = ? AND plant_id = ? AND measured_at > ? AND id > ?",
				sensor.ID, alarm.PlantID, lastAt, sensor.LastAlarmID).
			Order("measured_at DESC, id DESC").
			First(&latestAny).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("缺少晚于红警锁定基线的人工合格复测记录，禁止销警")
		}
		if err != nil {
			return err
		}
		if latestAny.MeasuredAt == nil || !latestAny.MeasuredAt.UTC().After(lastAt) || latestAny.ID <= sensor.LastAlarmID {
			return invalid("最新监测记录未严格晚于最近红警锁定基线，禁止销警")
		}
		if isFuture(latestAny.MeasuredAt, now) {
			return invalid("最新监测记录时间异常晚于当前时间，禁止销警")
		}
		if !latestAny.Passed {
			return invalid("红警锁定后最新一次监测读数仍超红警阈值，禁止销警")
		}

		var checkReading SensorReading
		err = httputil.ApplyPlantScope(tx.Model(&SensorReading{}), "plant_id", []uint{alarm.PlantID}).
			Where("sensor_id = ? AND plant_id = ? AND is_manual_check = ? AND measured_at > ? AND id > ?",
				sensor.ID, alarm.PlantID, true, lastAt, sensor.LastAlarmID).
			Order("measured_at DESC, id DESC").
			First(&checkReading).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("缺少晚于红警锁定基线的人工合格复测记录，禁止销警")
		}
		if err != nil {
			return err
		}
		if checkReading.MeasuredAt == nil || !checkReading.MeasuredAt.UTC().After(lastAt) || checkReading.ID <= sensor.LastAlarmID {
			return invalid("人工合格复测记录未严格晚于最近红警锁定基线，禁止销警")
		}
		if isFuture(checkReading.MeasuredAt, now) {
			return invalid("人工复测记录时间异常晚于当前时间，禁止销警")
		}
		if !checkReading.Passed {
			return invalid("红警锁定后最新一次人工复测仍超红警阈值，禁止销警")
		}
		if sameActor(reviewerID, checkReading.OperatorUserID, reviewer, checkReading.Operator) {
			return invalid("销警复核人与人工合格复测操作人必须为不同人员")
		}

		resAlarm := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", alarm.ID, alarm.PlantID, AlarmStatusOpen).
			Updates(map[string]any{
				"status":           AlarmStatusClosed,
				"close_note":       closeNote,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"closed_at":        now,
			})
		if resAlarm.Error != nil {
			return resAlarm.Error
		}
		if resAlarm.RowsAffected != 1 {
			return invalid("告警单销警状态更新冲突")
		}

		var remain int64
		if err := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", []uint{alarm.PlantID}).
			Where("sensor_id = ? AND plant_id = ? AND status = ?", sensor.ID, alarm.PlantID, AlarmStatusOpen).
			Count(&remain).Error; err != nil {
			return err
		}
		if remain == 0 {
			resSensor := httputil.ApplyPlantScope(tx.Model(&DamSensor{}), "plant_id", []uint{alarm.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ? AND last_alarm_id = ?",
					sensor.ID, alarm.PlantID, SensorStatusRedLocked, sensor.LastAlarmID).
				Update("status", SensorStatusNormal)
			if resSensor.Error != nil {
				return resSensor.Error
			}
			if resSensor.RowsAffected != 1 {
				return invalid("测点恢复正常监测状态冲突")
			}
		}

		if err := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", plantIDs).
			First(&updated, alarm.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateArchive 发起季度安全归档草单，服务端统计该季度读数数与厂站当前待核红警数。
func CreateArchive(db *gorm.DB, row *QuarterArchive) error {
	if db == nil || row == nil {
		return invalid("季度归档参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.Quarter = strings.TrimSpace(row.Quarter)
	row.ArchiveNo = strings.TrimSpace(row.ArchiveNo)
	row.Creator = strings.TrimSpace(row.Creator)
	qStart, qEnd, ok := quarterRange(row.Quarter)
	if !ok {
		return invalid("归档季度格式必须为 YYYY-Q1 至 YYYY-Q4（如 2026-Q4）")
	}
	if row.ArchiveNo == "" {
		return invalid("归档编号不能为空")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前归档发起人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var readingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&SensorReading{}), "plant_id", []uint{row.PlantID}).
			Where("plant_id = ? AND measured_at >= ? AND measured_at < ?", row.PlantID, qStart, qEnd).
			Count(&readingCnt).Error; err != nil {
			return err
		}
		var openAlarmCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", []uint{row.PlantID}).
			Where("plant_id = ? AND status = ?", row.PlantID, AlarmStatusOpen).
			Count(&openAlarmCnt).Error; err != nil {
			return err
		}

		row.ID = 0
		row.ReadingCount = int(readingCnt)
		row.OpenAlarmCount = int(openAlarmCnt)
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = ArchiveStatusPending
		row.LockedAt = nil
		return tx.Create(row).Error
	})
}

// LockArchive 执行季度安全归档异人双签锁定；同厂站存在红警待核告警时强制拒绝。
func LockArchive(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*QuarterArchive, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("归档编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前归档审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated QuarterArchive
	err := db.Transaction(func(tx *gorm.DB) error {
		var arch QuarterArchive
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterArchive{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&arch, id).Error; err != nil {
			return err
		}
		if arch.Status != ArchiveStatusPending {
			return invalid("季度安全归档单已锁定，无法重复审批")
		}
		if sameActor(approverID, arch.CreatorUserID, approver, arch.Creator) {
			return invalid("归档双签审批人与归档发起人必须为不同人员")
		}

		// 互斥屏障：先按 id ASC 锁定同厂站全部测点（与 CreateReading 行锁互斥），再锁定读校验无活跃红警
		var lockedSensors []DamSensor
		if err := httputil.ApplyPlantScope(tx.Model(&DamSensor{}), "plant_id", []uint{arch.PlantID}).
			Where("plant_id = ?", arch.PlantID).
			Order("id ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Find(&lockedSensors).Error; err != nil {
			return err
		}

		var openAlarms []DamAlarm
		if err := httputil.ApplyPlantScope(tx.Model(&DamAlarm{}), "plant_id", []uint{arch.PlantID}).
			Where("plant_id = ? AND status = ?", arch.PlantID, AlarmStatusOpen).
			Order("id ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Limit(1).
			Find(&openAlarms).Error; err != nil {
			return err
		}
		if len(openAlarms) > 0 {
			return invalid("同厂站仍存在红警待核告警，禁止锁定季度安全归档")
		}

		var readingCnt int64
		rq := httputil.ApplyPlantScope(tx.Model(&SensorReading{}), "plant_id", []uint{arch.PlantID}).
			Where("plant_id = ?", arch.PlantID)
		if qStart, qEnd, ok := quarterRange(arch.Quarter); ok {
			rq = rq.Where("measured_at >= ? AND measured_at < ?", qStart, qEnd)
		}
		if err := rq.Count(&readingCnt).Error; err != nil {
			return err
		}

		res := httputil.ApplyPlantScope(tx.Model(&QuarterArchive{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", arch.ID, arch.PlantID, ArchiveStatusPending).
			Updates(map[string]any{
				"status":           ArchiveStatusLocked,
				"reading_count":    int(readingCnt),
				"open_alarm_count": 0,
				"approver":         approver,
				"approver_user_id": approverID,
				"locked_at":        now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("季度安全归档状态更新冲突")
		}

		if err := httputil.ApplyPlantScope(tx.Model(&QuarterArchive{}), "plant_id", plantIDs).
			First(&updated, arch.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
