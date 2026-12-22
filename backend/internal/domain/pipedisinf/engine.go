package pipedisinf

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
	SectionStatusPending = "待试压消毒"
	SectionStatusLocked  = "复检整改锁定"
	SectionStatusTiedIn  = "已获准并网"

	PermitStatusPending  = "待审批"
	PermitStatusApproved = "已核准并网"
	PermitStatusRejected = "已驳回"

	MinTestPressureFactor = 1.5
	MaxDropMpa            = 0.05
	MinSoakHours          = 24.0
	MinChlorineMgL        = 20.0

	MaxTurbidityNtu  = 1.0
	MinResidualClMgL = 0.3
	MaxResidualClMgL = 4.0

	// 物理与业务安全上限（防超大有限浮点数在乘法与 Round2 中溢出静默归零）。
	MaxDNMm                = 10000
	MaxSectionLengthM      = 1e6
	MaxWorkPressureMpa     = 100.0
	MaxTestPressureMpa     = 150.0
	MaxDropPressureMpa     = 100.0
	MaxSoakDurationHours   = 8760.0
	MaxDisinfChlorineMgL   = 10000.0
	MaxSampleTurbidityNtu  = 10000.0
	MaxSampleResidualClMgL = 1000.0

	maxPersonNameRunes = 64

	eps = 1e-9
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// 进程内写锁用于削峰与 SQLite 单写连接序列化，并发一致性由数据库事务统一锁序与条件原子更新保障。
var writeMu sync.Mutex

// EnsureSchema 自动迁移 T86-01 供水管段台账、试压消毒记录、冲洗水质化验单与并网许可单四张业务表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&PipeSection{}, &PressureDisinf{}, &FlushLabSample{}, &TieInPermit{})
}

func validSectionStatus(s string) bool {
	switch strings.TrimSpace(s) {
	case SectionStatusPending, SectionStatusLocked, SectionStatusTiedIn:
		return true
	default:
		return false
	}
}

func validPermitStatus(s string) bool {
	switch strings.TrimSpace(s) {
	case PermitStatusPending, PermitStatusApproved, PermitStatusRejected:
		return true
	default:
		return false
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func normNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(time.Minute))
}

func sameActor(id1, id2 uint, name1, name2 string) bool {
	if id1 == 0 || strings.TrimSpace(name1) == "" {
		return true
	}
	if id2 > 0 && id1 == id2 {
		return true
	}
	a, b := strings.TrimSpace(name1), strings.TrimSpace(name2)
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
		strings.Contains(msg, "duplicated key") ||
		strings.Contains(msg, "error 1062")
}

// CreateSection 登记待并网新建/大修供水主干管段台账。
func CreateSection(db *gorm.DB, row *PipeSection, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该水厂数据")
	}
	if row.PlantID == 0 {
		return invalid("归属水厂不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该水厂数据")
	}

	row.SectionCode = strings.TrimSpace(row.SectionCode)
	row.RoadName = strings.TrimSpace(row.RoadName)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.SectionCode == "" || utf8.RuneCountInString(row.SectionCode) > 64 {
		return invalid("管段编号不能为空且不超过 64 个字符")
	}
	if row.RoadName == "" || utf8.RuneCountInString(row.RoadName) > 128 {
		return invalid("所在道路/管段名称不能为空且不超过 128 个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxPersonNameRunes {
		return invalid("无法识别当前有效建档人身份或建档人姓名超过 64 个字符")
	}
	if row.DNMm <= 0 || row.DNMm > MaxDNMm {
		return invalid("管径 DN(mm) 必须大于 0 且不超过合理业务上限")
	}
	if !isFinite(row.LengthM) || !isFinite(row.WorkMpa) {
		return invalid("管段长度与工作压力必须为有效数值")
	}
	if row.LengthM > MaxSectionLengthM {
		return invalid("管段长度（m）超出合理业务上限")
	}
	if row.WorkMpa > MaxWorkPressureMpa {
		return invalid("设计工作压力（MPa）超出合理业务上限（100 MPa）")
	}
	lengthM := httputil.Round2(row.LengthM)
	workMpa := httputil.Round2(row.WorkMpa)
	if !isFinite(lengthM) || lengthM <= 0 || lengthM > MaxSectionLengthM {
		return invalid("管段长度（m）经两位小数舍入后必须大于 0 且不超过合理业务上限")
	}
	if !isFinite(workMpa) || workMpa <= 0 || workMpa > MaxWorkPressureMpa {
		return invalid("设计工作压力（MPa）经两位小数舍入后必须大于 0 且不超过 100 MPa")
	}

	row.ID = 0
	row.LengthM = lengthM
	row.WorkMpa = workMpa
	row.Status = SectionStatusPending
	row.LastTestFailID = 0
	row.LastTestFailAt = nil
	row.LastLabFailID = 0
	row.LastLabFailAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("管段编号已存在")
		}
		return err
	}
	return nil
}

// CreateTest 录入水压试验与高氯消毒浸泡记录，服务端按 GB 50268 强制自动判定合格与否。
// 不合格记录在事务内持久化留证不回滚，并原子置管段为“复检整改锁定”且单调推进试压失败基线。
func CreateTest(db *gorm.DB, row *PressureDisinf, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该水厂数据")
	}
	if row.PlantID == 0 || row.SectionID == 0 {
		return invalid("归属水厂与关联管段均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该水厂数据")
	}

	row.TestNo = strings.TrimSpace(row.TestNo)
	row.Inspector = strings.TrimSpace(row.Inspector)
	row.Remark = strings.TrimSpace(row.Remark)

	if row.TestNo == "" || utf8.RuneCountInString(row.TestNo) > 64 {
		return invalid("试压消毒单号不能为空且不超过 64 个字符")
	}
	if utf8.RuneCountInString(row.Remark) > 255 {
		return invalid("备注说明不能超过 255 个字符")
	}
	if row.InspectorUserID == 0 || row.Inspector == "" || utf8.RuneCountInString(row.Inspector) > maxPersonNameRunes {
		return invalid("无法识别当前有效检验人身份或检验人姓名超过 64 个字符")
	}
	if !isFinite(row.TestMpa) || !isFinite(row.DropMpa) || !isFinite(row.SoakHours) || !isFinite(row.ChlorineMgL) {
		return invalid("试验压力、压降、浸泡时长与有效氯浓度均必须为有效数值")
	}
	if row.TestMpa > MaxTestPressureMpa {
		return invalid("水压试验压力（MPa）超出合理业务上限")
	}
	if row.DropMpa > MaxDropPressureMpa {
		return invalid("稳压压降（MPa）超出合理业务上限")
	}
	if row.SoakHours > MaxSoakDurationHours {
		return invalid("高氯浸泡时长（h）超出合理业务上限")
	}
	if row.ChlorineMgL > MaxDisinfChlorineMgL {
		return invalid("消毒液有效氯浓度（mg/L）超出合理业务上限")
	}
	testMpa := httputil.Round2(row.TestMpa)
	dropMpa := httputil.Round2(row.DropMpa)
	soakHours := httputil.Round2(row.SoakHours)
	chlorineMgL := httputil.Round2(row.ChlorineMgL)

	if !isFinite(testMpa) || testMpa <= 0 || testMpa > MaxTestPressureMpa {
		return invalid("水压试验压力（MPa）经两位小数舍入后必须大于 0 且不超过合理业务上限")
	}
	if !isFinite(dropMpa) || dropMpa < 0 || dropMpa > MaxDropPressureMpa {
		return invalid("稳压压降（MPa）不能为负数且不得超出合理业务上限")
	}
	if !isFinite(soakHours) || soakHours <= 0 || soakHours > MaxSoakDurationHours {
		return invalid("高氯浸泡时长（h）经两位小数舍入后必须大于 0 且不超过合理业务上限")
	}
	if !isFinite(chlorineMgL) || chlorineMgL < 0 || chlorineMgL > MaxDisinfChlorineMgL {
		return invalid("消毒液有效氯浓度（mg/L）不能为负数且不得超出合理业务上限")
	}

	now = normNow(now)
	if row.TestedAt == nil || row.TestedAt.IsZero() {
		ts := now
		row.TestedAt = &ts
	} else {
		ts := row.TestedAt.UTC()
		if isFuture(&ts, now) {
			return invalid("试压消毒完成时间不得晚于当前时间 1 分钟以上")
		}
		row.TestedAt = &ts
	}

	row.ID = 0
	row.TestMpa = testMpa
	row.DropMpa = dropMpa
	row.SoakHours = soakHours
	row.ChlorineMgL = chlorineMgL

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序首条 SQL 锁父表 PipeSection
		var sec PipeSection
		if err := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sec, "id = ? AND plant_id = ?", row.SectionID, row.PlantID).Error; err != nil {
			return err
		}
		if sec.Status == SectionStatusTiedIn {
			return invalid("该管段已获准并网通水，禁止再补录试压消毒记录")
		}

		if !isFinite(sec.WorkMpa) || sec.WorkMpa <= 0 {
			return invalid("关联管段设计工作压力配置异常，无法执行试压判定")
		}
		rawReq := MinTestPressureFactor * sec.WorkMpa
		if !isFinite(rawReq) || rawReq <= 0 || sec.WorkMpa > MaxWorkPressureMpa {
			return invalid("水压试验门限压力计算溢出或管段工作压力超出合理上限")
		}
		requiredMpa := httputil.Round2(rawReq)
		if !isFinite(requiredMpa) || requiredMpa <= 0 {
			return invalid("水压试验门限压力计算异常")
		}
		passed := testMpa+eps >= requiredMpa &&
			dropMpa <= MaxDropMpa+eps &&
			soakHours+eps >= MinSoakHours &&
			chlorineMgL+eps >= MinChlorineMgL
		row.Passed = passed

		// 无论合格与否均在事务内持久化落库留证，绝不回滚。
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("试压消毒单号已存在")
			}
			return err
		}

		if !passed {
			failID := row.ID
			if sec.LastTestFailID > failID {
				failID = sec.LastTestFailID
			}
			failAt := row.TestedAt.UTC()
			if sec.LastTestFailAt != nil && failAt.Before(sec.LastTestFailAt.UTC()) {
				failAt = sec.LastTestFailAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ? AND last_test_fail_id = ?",
					sec.ID, sec.PlantID, SectionStatusTiedIn, sec.LastTestFailID).
				Updates(map[string]any{
					"status":            SectionStatusLocked,
					"last_test_fail_id": failID,
					"last_test_fail_at": &failAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("管段试压整改锁定状态更新冲突，请刷新后重试")
			}
		}
		return nil
	})
}

// CreateSample 录入冲洗后末梢水质化验单，服务端按 GB 5749 强制自动判定合格与否。
// 不合格记录在事务内持久化留证不回滚，并原子置管段为“复检整改锁定”且单调推进化验失败基线。
func CreateSample(db *gorm.DB, row *FlushLabSample, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该水厂数据")
	}
	if row.PlantID == 0 || row.SectionID == 0 {
		return invalid("归属水厂与关联管段均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该水厂数据")
	}

	row.SampleNo = strings.TrimSpace(row.SampleNo)
	row.Analyst = strings.TrimSpace(row.Analyst)
	row.Remark = strings.TrimSpace(row.Remark)

	if row.SampleNo == "" || utf8.RuneCountInString(row.SampleNo) > 64 {
		return invalid("水质化验单号不能为空且不超过 64 个字符")
	}
	if utf8.RuneCountInString(row.Remark) > 255 {
		return invalid("备注说明不能超过 255 个字符")
	}
	if row.AnalystUserID == 0 || row.Analyst == "" || utf8.RuneCountInString(row.Analyst) > maxPersonNameRunes {
		return invalid("无法识别当前有效化验人身份或化验人姓名超过 64 个字符")
	}
	if !isFinite(row.TurbidityNtu) || !isFinite(row.ResidualClMgL) {
		return invalid("浊度与末梢余氯必须为有效数值")
	}
	if row.TurbidityNtu > MaxSampleTurbidityNtu {
		return invalid("浊度（NTU）超出合理业务上限")
	}
	if row.ResidualClMgL > MaxSampleResidualClMgL {
		return invalid("末梢余氯（mg/L）超出合理业务上限")
	}
	turbidity := httputil.Round2(row.TurbidityNtu)
	residualCl := httputil.Round2(row.ResidualClMgL)
	if !isFinite(turbidity) || turbidity < 0 || turbidity > MaxSampleTurbidityNtu {
		return invalid("浊度（NTU）不能为负数且不得超出合理业务上限")
	}
	if !isFinite(residualCl) || residualCl < 0 || residualCl > MaxSampleResidualClMgL {
		return invalid("末梢余氯（mg/L）不能为负数且不得超出合理业务上限")
	}

	now = normNow(now)
	if row.SampledAt == nil || row.SampledAt.IsZero() {
		ts := now
		row.SampledAt = &ts
	} else {
		ts := row.SampledAt.UTC()
		if isFuture(&ts, now) {
			return invalid("采样化验时间不得晚于当前时间 1 分钟以上")
		}
		row.SampledAt = &ts
	}

	row.ID = 0
	row.TurbidityNtu = turbidity
	row.ResidualClMgL = residualCl

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序首条 SQL 锁父表 PipeSection
		var sec PipeSection
		if err := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sec, "id = ? AND plant_id = ?", row.SectionID, row.PlantID).Error; err != nil {
			return err
		}
		if sec.Status == SectionStatusTiedIn {
			return invalid("该管段已获准并网通水，禁止再补录冲洗水质化验记录")
		}

		passed := turbidity <= MaxTurbidityNtu+eps &&
			residualCl+eps >= MinResidualClMgL &&
			residualCl <= MaxResidualClMgL+eps &&
			!row.ColiformDetected
		row.Passed = passed

		// 不合格化验记录同样落库留证不回滚。
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("水质化验单号已存在")
			}
			return err
		}

		if !passed {
			failID := row.ID
			if sec.LastLabFailID > failID {
				failID = sec.LastLabFailID
			}
			failAt := row.SampledAt.UTC()
			if sec.LastLabFailAt != nil && failAt.Before(sec.LastLabFailAt.UTC()) {
				failAt = sec.LastLabFailAt.UTC()
			}
			res := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ? AND last_lab_fail_id = ?",
					sec.ID, sec.PlantID, SectionStatusTiedIn, sec.LastLabFailID).
				Updates(map[string]any{
					"status":           SectionStatusLocked,
					"last_lab_fail_id": failID,
					"last_lab_fail_at": &failAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict("管段化验整改锁定状态更新冲突，请刷新后重试")
			}
		}
		return nil
	})
}

// CreatePermit 提交管段并网通水许可申请单。
// 仅非“已获准并网”管段允许提交，且拦截同管段已存在的“待审批”申请单。
func CreatePermit(db *gorm.DB, row *TieInPermit, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("请求参数不能为空")
	}
	if len(plantIDs) == 0 {
		return denied("无权访问该水厂数据")
	}
	if row.PlantID == 0 || row.SectionID == 0 {
		return invalid("归属水厂与关联管段均不能为空")
	}
	if !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该水厂数据")
	}

	row.PermitNo = strings.TrimSpace(row.PermitNo)
	row.TieInNote = strings.TrimSpace(row.TieInNote)
	row.Creator = strings.TrimSpace(row.Creator)

	if row.PermitNo == "" || utf8.RuneCountInString(row.PermitNo) > 64 {
		return invalid("并网许可单号不能为空且不超过 64 个字符")
	}
	if utf8.RuneCountInString(row.TieInNote) > 500 {
		return invalid("并网通水说明不能超过 500 个字符")
	}
	if row.CreatorUserID == 0 || row.Creator == "" || utf8.RuneCountInString(row.Creator) > maxPersonNameRunes {
		return invalid("无法识别当前有效申请人身份或申请人姓名超过 64 个字符")
	}

	row.ID = 0
	row.Status = PermitStatusPending
	row.Approver = ""
	row.ApproverUserID = 0
	row.ApprovedAt = nil
	row.RejectReason = ""

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PipeSection -> TieInPermit
		var sec PipeSection
		if err := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sec, "id = ? AND plant_id = ?", row.SectionID, row.PlantID).Error; err != nil {
			return err
		}
		if sec.Status == SectionStatusTiedIn {
			return invalid("该管段已获准并网通水，无需重复提交并网申请")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&TieInPermit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND section_id = ? AND status = ?", row.PlantID, row.SectionID, PermitStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该管段已存在待审批的并网通水许可单，请勿重复提交")
		}

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("并网许可单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApprovePermit 核准供水管段并网通水许可。
// 预查移至事务外，事务内首条 SQL 锁父表，严格遵循统一全局锁序：
// PipeSection -> PressureDisinf -> FlushLabSample -> TieInPermit，
// 强制校验试压浸泡门禁、连续两次水质化验合格门禁与三方异人双签。
func ApprovePermit(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, now time.Time) (*TieInPermit, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该水厂数据")
	}
	approver = strings.TrimSpace(approver)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxPersonNameRunes {
		return nil, invalid("无法识别当前有效审批人身份或审批人姓名超过 64 个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 所有预查移至事务外，确保事务内首条 SQL 即锁定父表 PipeSection。
	var meta struct {
		ID        uint
		PlantID   uint
		SectionID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&TieInPermit{}), "plant_id", plantIDs).
		Select("id, plant_id, section_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out TieInPermit
	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁父表 PipeSection
		var sec PipeSection
		if err := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sec, "id = ? AND plant_id = ?", meta.SectionID, meta.PlantID).Error; err != nil {
			return err
		}
		if sec.Status == SectionStatusTiedIn {
			return conflict("该管段已获准并网通水，禁止重复核准")
		}

		// 2. 锁并校验最新一条 PressureDisinf 试压消毒门禁
		var latestTest PressureDisinf
		if err := httputil.ApplyPlantScope(tx.Model(&PressureDisinf{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND section_id = ?", sec.PlantID, sec.ID).
			Order("tested_at DESC, id DESC").
			First(&latestTest).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("缺少合格的试压与高氯浸泡记录，禁止核准并网")
			}
			return err
		}
		if !latestTest.Passed || latestTest.TestedAt == nil {
			return invalid("最新试压与高氯浸泡记录未达标，禁止核准并网")
		}
		if sec.LastTestFailID > 0 {
			if sec.LastTestFailAt == nil ||
				latestTest.ID <= sec.LastTestFailID ||
				!latestTest.TestedAt.UTC().After(sec.LastTestFailAt.UTC()) {
				return invalid("最新试压与高氯浸泡记录未晚于最近一次试压不合格整改基线，禁止核准并网")
			}
		}

		// 3. 锁并校验最新两条 FlushLabSample 连续两次水质化验门禁
		var latestSamples []FlushLabSample
		if err := httputil.ApplyPlantScope(tx.Model(&FlushLabSample{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND section_id = ?", sec.PlantID, sec.ID).
			Order("sampled_at DESC, id DESC").
			Limit(2).
			Find(&latestSamples).Error; err != nil {
			return err
		}
		if len(latestSamples) < 2 {
			return invalid("未满足连续两次冲洗末梢水质化验合格门禁（当前不足 2 次），禁止核准并网")
		}
		for _, s := range latestSamples {
			if !s.Passed || s.SampledAt == nil {
				return invalid("最新连续两次冲洗水质化验存在不合格记录，禁止核准并网")
			}
			if sec.LastLabFailID > 0 {
				if sec.LastLabFailAt == nil ||
					s.ID <= sec.LastLabFailID ||
					!s.SampledAt.UTC().After(sec.LastLabFailAt.UTC()) {
					return invalid("最新连续两次冲洗水质化验未全部晚于最近一次化验不合格整改基线，禁止核准并网")
				}
			}
		}

		// 4. 锁 TieInPermit 并校验状态与严格三方异人双签
		var permit TieInPermit
		if err := httputil.ApplyPlantScope(tx.Model(&TieInPermit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&permit, "id = ? AND plant_id = ? AND section_id = ?", meta.ID, sec.PlantID, sec.ID).Error; err != nil {
			return err
		}
		if permit.Status != PermitStatusPending {
			return conflict("并网通水许可单当前非待审批状态，禁止重复审批")
		}

		if sameActor(approverUserID, permit.CreatorUserID, approver, permit.Creator) {
			return invalid("并网核准审批人与许可申请人必须为不同人员")
		}
		if sameActor(approverUserID, latestTest.InspectorUserID, approver, latestTest.Inspector) {
			return invalid("并网核准审批人与最新合格试压检验人必须为不同人员")
		}
		if sameActor(approverUserID, latestSamples[0].AnalystUserID, approver, latestSamples[0].Analyst) ||
			sameActor(approverUserID, latestSamples[1].AnalystUserID, approver, latestSamples[1].Analyst) {
			return invalid("并网核准审批人与最新连续两次合格水质化验人必须为不同人员")
		}

		// 5. 原子更新许可单与管段状态，严格校验 RowsAffected == 1
		ts := now
		res := httputil.ApplyPlantScope(tx.Model(&TieInPermit{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND section_id = ? AND status = ?",
				permit.ID, sec.PlantID, sec.ID, PermitStatusPending).
			Updates(map[string]any{
				"status":           PermitStatusApproved,
				"approver":         approver,
				"approver_user_id": approverUserID,
				"approved_at":      &ts,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("并网通水许可单状态已变化，请刷新后重试")
		}

		res = httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ? AND last_test_fail_id = ? AND last_lab_fail_id = ?",
				sec.ID, sec.PlantID, SectionStatusTiedIn, sec.LastTestFailID, sec.LastLabFailID).
			Update("status", SectionStatusTiedIn)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("管段并网状态并发冲突，请刷新后重试")
		}

		permit.Status = PermitStatusApproved
		permit.Approver = approver
		permit.ApproverUserID = approverUserID
		permit.ApprovedAt = &ts
		out = permit
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectPermit 异人双签驳回管段并网通水许可申请（驳回人必须不同于申请人）。
func RejectPermit(db *gorm.DB, id uint, plantIDs []uint, approver string, approverUserID uint, reason string, now time.Time) (*TieInPermit, error) {
	if db == nil || id == 0 {
		return nil, invalid("记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该水厂数据")
	}
	approver = strings.TrimSpace(approver)
	reason = strings.TrimSpace(reason)
	if approverUserID == 0 || approver == "" || utf8.RuneCountInString(approver) > maxPersonNameRunes {
		return nil, invalid("无法识别当前有效审批人身份或审批人姓名超过 64 个字符")
	}
	if utf8.RuneCountInString(reason) > 255 {
		return nil, invalid("驳回原因不能超过 255 个字符")
	}
	now = normNow(now)

	writeMu.Lock()
	defer writeMu.Unlock()

	// 预查移至事务外，确保事务内按统一锁序 PipeSection -> TieInPermit 加锁。
	var meta struct {
		ID        uint
		PlantID   uint
		SectionID uint
	}
	if err := httputil.ApplyPlantScope(db.Model(&TieInPermit{}), "plant_id", plantIDs).
		Select("id, plant_id, section_id").
		First(&meta, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out TieInPermit
	err := db.Transaction(func(tx *gorm.DB) error {
		var sec PipeSection
		if err := httputil.ApplyPlantScope(tx.Model(&PipeSection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&sec, "id = ? AND plant_id = ?", meta.SectionID, meta.PlantID).Error; err != nil {
			return err
		}

		var permit TieInPermit
		if err := httputil.ApplyPlantScope(tx.Model(&TieInPermit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&permit, "id = ? AND plant_id = ? AND section_id = ?", meta.ID, sec.PlantID, sec.ID).Error; err != nil {
			return err
		}
		if permit.Status != PermitStatusPending {
			return invalid("仅待审批状态的并网许可单允许驳回")
		}
		if sameActor(approverUserID, permit.CreatorUserID, approver, permit.Creator) {
			return invalid("并网驳回审批人与许可申请人必须为不同人员")
		}

		ts := now
		updates := map[string]any{
			"status":           PermitStatusRejected,
			"approver":         approver,
			"approver_user_id": approverUserID,
			"approved_at":      &ts,
		}
		if reason != "" {
			updates["reject_reason"] = reason
		}
		res := httputil.ApplyPlantScope(tx.Model(&TieInPermit{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND section_id = ? AND status = ?",
				permit.ID, sec.PlantID, sec.ID, PermitStatusPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("并网通水许可单状态已变化，请刷新后重试")
		}

		permit.Status = PermitStatusRejected
		permit.Approver = approver
		permit.ApproverUserID = approverUserID
		permit.ApprovedAt = &ts
		if reason != "" {
			permit.RejectReason = reason
		}
		out = permit
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
