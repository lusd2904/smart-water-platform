package pppavail

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const (
	ProjStatusActive    = "履约考核中"
	ProjStatusRedPaused = "红牌暂停付费"
	ProjStatusPaidOff   = "年度付清"

	EvalStatusPending     = "待复核"
	EvalStatusFinalized   = "已定稿"
	EvalStatusRedRejected = "红牌拒付"

	RectifyStatusPending  = "待核验"
	RectifyStatusApproved = "已验收解红"
	RectifyStatusRejected = "已驳回"

	PayStatusPending  = "待拨付审批"
	PayStatusPaid     = "已核销拨付"
	PayStatusRejected = "已驳回"

	DefaultMinPassScore   = 80.0
	MinPassScoreFloor     = 60.0
	MaxScore              = 100.0
	RedCardScoreThreshold = 60.0
	DeductRatePerPoint    = 0.02

	MinYear    = 2020
	MaxYear    = 2100
	MaxCapYuan = 1e12
	floatEps   = 1e-9
)

var quarterPattern = regexp.MustCompile(`^([0-9]{4})-Q([1-4])$`)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error  { return requestError{code: http.StatusBadRequest, message: msg} }
func denied(msg string) error   { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error { return requestError{code: http.StatusConflict, message: msg} }

// writeMu 配合严格全局行锁序（PppProjectCap -> QuarterKpiEval -> RectifyAppeal -> FiscalPayOrder）防止死锁与 SQLite 写竞争。
var writeMu sync.Mutex

// EnsureSchema 确保 T85-03 PPP 可用性付费管控四张表结构存在。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&PppProjectCap{}, &QuarterKpiEval{}, &RectifyAppeal{}, &FiscalPayOrder{})
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func roundPositiveYuan(v float64, label string) (float64, error) {
	if !isFinite(v) {
		return 0, invalid(label + "必须为有效数字")
	}
	if v > MaxCapYuan {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round2(v)
	if !isFinite(r) || r <= 0 {
		return 0, invalid(label + "保留两位小数后必须大于 0")
	}
	if r > MaxCapYuan {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

func checkMaxRune(label, v string, maxLen int) error {
	if utf8.RuneCountInString(v) > maxLen {
		return invalid(label + "长度超出限制")
	}
	return nil
}

func validYear(y int) bool {
	return y >= MinYear && y <= MaxYear
}

func parseQuarterYear(q string) (int, bool) {
	m := quarterPattern.FindStringSubmatch(strings.TrimSpace(q))
	if len(m) != 3 {
		return 0, false
	}
	y, err := strconv.Atoi(m[1])
	if err != nil || !validYear(y) {
		return 0, false
	}
	return y, true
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

func activeEvalKey(evalID uint) *string {
	k := fmt.Sprintf("E-%d", evalID)
	return &k
}

// calcKpiSettlement 按合同红线核算季度扣款、应付金额与初始状态；乘减后显式判有限防 +Inf 归零绕过。
func calcKpiSettlement(baseFee, score, minPassScore float64) (deduct, payable float64, status string, redTriggered bool, err error) {
	if !isFinite(baseFee) || baseFee <= 0 || baseFee > MaxCapYuan {
		return 0, 0, "", false, invalid("季度基准可用性付费数值异常或超出上限")
	}
	if score < RedCardScoreThreshold {
		return baseFee, 0, EvalStatusRedRejected, true, nil
	}
	if score < minPassScore {
		rawDeduct := baseFee * (minPassScore - score) * DeductRatePerPoint
		if !isFinite(rawDeduct) {
			return 0, 0, "", false, invalid("绩效扣款金额计算溢出")
		}
		deduct = httputil.Round2(rawDeduct)
		if !isFinite(deduct) {
			return 0, 0, "", false, invalid("绩效扣款金额舍入异常")
		}
		if deduct > baseFee {
			deduct = baseFee
		}
		if deduct < 0 {
			deduct = 0
		}
		rawPayable := baseFee - deduct
		if !isFinite(rawPayable) {
			return 0, 0, "", false, invalid("核定应付金额计算溢出")
		}
		payable = httputil.Round2(rawPayable)
		if !isFinite(payable) {
			return 0, 0, "", false, invalid("核定应付金额舍入异常")
		}
		if payable < 0 {
			payable = 0
		}
		return deduct, payable, EvalStatusPending, false, nil
	}
	return 0, baseFee, EvalStatusPending, false, nil
}

// CreateProject 登记 PPP/特许经营项目可用性付费年度额度台账。
func CreateProject(db *gorm.DB, row *PppProjectCap, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("PPP 项目台账参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.ProjCode = strings.TrimSpace(row.ProjCode)
	row.SpvName = strings.TrimSpace(row.SpvName)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ProjCode == "" || row.SpvName == "" {
		return invalid("项目编码与项目公司（SPV）名称均不能为空")
	}
	if err := checkMaxRune("项目编码", row.ProjCode, 64); err != nil {
		return err
	}
	if err := checkMaxRune("项目公司（SPV）名称", row.SpvName, 128); err != nil {
		return err
	}
	if !validYear(row.Year) {
		return invalid("考核年度必须在 2020 至 2100 之间")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前登记人身份")
	}
	if err := checkMaxRune("登记人姓名", row.Creator, 64); err != nil {
		return err
	}
	capYuan, err := roundPositiveYuan(row.AnnualCapYuan, "年度可用性付费上限")
	if err != nil {
		return err
	}
	minScore := DefaultMinPassScore
	if row.MinPassScore != 0 {
		if !isFinite(row.MinPassScore) {
			return invalid("达标基准分必须为有效数字")
		}
		minScore = httputil.Round2(row.MinPassScore)
		if minScore < MinPassScoreFloor || minScore > MaxScore {
			return invalid("达标基准分必须在 60 至 100 之间")
		}
	}

	row.ID = 0
	row.AnnualCapYuan = capYuan
	row.PaidYuan = 0
	row.RemainingYuan = capYuan
	row.MinPassScore = minScore
	row.Status = ProjStatusActive
	row.LastRedEvalID = 0
	row.LastRedCreator = ""
	row.LastRedCreatorUID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("PPP 项目编码已存在")
			}
			return err
		}
		return nil
	})
}

// CreateEval 登记季度绩效考核并由服务端强制核算扣款；得分 < 60 原子触发红牌暂停付费（持久化不回滚）。
func CreateEval(db *gorm.DB, row *QuarterKpiEval, plantIDs []uint, now time.Time) error {
	if db == nil || row == nil {
		return invalid("季度绩效考评参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.EvalNo = strings.TrimSpace(row.EvalNo)
	row.Quarter = strings.TrimSpace(row.Quarter)
	row.Creator = strings.TrimSpace(row.Creator)
	row.Note = strings.TrimSpace(row.Note)
	if row.ProjID == 0 || row.EvalNo == "" || row.Quarter == "" {
		return invalid("关联项目、考评单号与考核季度均不能为空")
	}
	if err := checkMaxRune("考评单号", row.EvalNo, 64); err != nil {
		return err
	}
	if err := checkMaxRune("考核季度", row.Quarter, 16); err != nil {
		return err
	}
	qYear, ok := parseQuarterYear(row.Quarter)
	if !ok {
		return invalid("考核季度格式须为 YYYY-Q1 至 YYYY-Q4")
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前考评人身份")
	}
	if err := checkMaxRune("考评人姓名", row.Creator, 64); err != nil {
		return err
	}
	baseFee, err := roundPositiveYuan(row.BaseFeeYuan, "季度基准可用性付费")
	if err != nil {
		return err
	}
	if !isFinite(row.KpiScore) {
		return invalid("季度绩效得分必须为有效数字")
	}
	score := httputil.Round2(row.KpiScore)
	if score < 0 || score > MaxScore {
		return invalid("季度绩效得分必须在 0 至 100 之间")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.EvaluatedAt == nil || row.EvaluatedAt.IsZero() {
		ts := now.UTC()
		row.EvaluatedAt = &ts
	} else {
		if isFuture(row.EvaluatedAt, now) {
			return invalid("考评时间不得晚于当前时间")
		}
		ts := row.EvaluatedAt.UTC()
		row.EvaluatedAt = &ts
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序①：先锁 PppProjectCap
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", row.ProjID, row.PlantID).Error; err != nil {
			return err
		}
		if proj.Year != qYear {
			return invalid("考核季度年份必须与 PPP 项目考核年度一致")
		}
		if proj.Status == ProjStatusPaidOff {
			return invalid("该项目年度可用性付费已付清，禁止新增季度考评")
		}

		deduct, payable, status, redTriggered, err := calcKpiSettlement(baseFee, score, proj.MinPassScore)
		if err != nil {
			return err
		}
		row.ID = 0
		row.BaseFeeYuan = baseFee
		row.KpiScore = score
		row.DeductYuan = deduct
		row.PayableYuan = payable
		row.Status = status
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.ReviewedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("考评单号或同项目同季度考评记录已存在")
			}
			return err
		}

		if redTriggered {
			resProj := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
				Where("id = ? AND plant_id = ? AND status <> ?", proj.ID, proj.PlantID, ProjStatusPaidOff).
				Updates(map[string]any{
					"status":               ProjStatusRedPaused,
					"last_red_eval_id":     row.ID,
					"last_red_creator":     row.Creator,
					"last_red_creator_uid": row.CreatorUserID,
				})
			if resProj.Error != nil {
				return resProj.Error
			}
			if resProj.RowsAffected != 1 {
				return conflict("PPP 项目状态发生并发变化，红牌停付落库失败")
			}
		}
		return nil
	})
}

// ReviewEval 季度考评异人复核定稿（仅待复核可定稿，复核人严禁与考评人相同）。
func ReviewEval(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, note string, now time.Time) (*QuarterKpiEval, error) {
	if db == nil || id == 0 {
		return nil, invalid("考评记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	note = strings.TrimSpace(note)
	if reviewerID == 0 || reviewer == "" {
		return nil, invalid("无法识别当前复核人身份")
	}
	if err := checkMaxRune("复核人姓名", reviewer, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ts := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek QuarterKpiEval
	if err := httputil.ApplyPlantScope(db.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
		Select("id", "plant_id", "proj_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out QuarterKpiEval
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", peek.ProjID, peek.PlantID).Error; err != nil {
			return err
		}

		var ev QuarterKpiEval
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ? AND plant_id = ?", peek.ID, peek.PlantID).Error; err != nil {
			return err
		}
		if ev.Status != EvalStatusPending {
			return invalid("仅待复核状态的考评单允许复核定稿")
		}
		if sameActor(reviewerID, ev.CreatorUserID, reviewer, ev.Creator) {
			return invalid("复核人与考评登记人不得为同一人员")
		}

		updates := map[string]any{
			"status":           EvalStatusFinalized,
			"reviewer":         reviewer,
			"reviewer_user_id": reviewerID,
			"reviewed_at":      &ts,
		}
		if note != "" {
			updates["note"] = note
		}
		res := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", ev.ID, ev.PlantID, EvalStatusPending).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("考评单状态已发生并发变化，请刷新后重试")
		}

		ev.Status = EvalStatusFinalized
		ev.Reviewer = reviewer
		ev.ReviewerUserID = reviewerID
		ev.ReviewedAt = &ts
		if note != "" {
			ev.Note = note
		}
		out = ev
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateRectify 提交红牌违约整改申诉单（仅红牌暂停付费项目可申请，拦截同项目重复待核验整改单）。
func CreateRectify(db *gorm.DB, row *RectifyAppeal, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("红牌整改申诉参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.RectifyNo = strings.TrimSpace(row.RectifyNo)
	row.RectifyDesc = strings.TrimSpace(row.RectifyDesc)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ProjID == 0 || row.RectifyNo == "" || row.RectifyDesc == "" {
		return invalid("关联项目、整改单号与整改说明均不能为空")
	}
	if err := checkMaxRune("整改单号", row.RectifyNo, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前整改申请人身份")
	}
	if err := checkMaxRune("整改申请人姓名", row.Creator, 64); err != nil {
		return err
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> RectifyAppeal
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", row.ProjID, row.PlantID).Error; err != nil {
			return err
		}
		if proj.Status != ProjStatusRedPaused {
			return invalid("仅红牌暂停付费状态的 PPP 项目允许提交解红整改申请")
		}

		evalID := row.EvalID
		if evalID == 0 {
			evalID = proj.LastRedEvalID
		}
		if evalID == 0 {
			return invalid("缺少触发红牌停付的关联考评记录")
		}
		if proj.LastRedEvalID > 0 && evalID != proj.LastRedEvalID {
			return invalid("整改申诉必须关联最新触发红牌停付的季度考评单")
		}

		var ev QuarterKpiEval
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", evalID, proj.PlantID, proj.ID).Error; err != nil {
			return err
		}
		if ev.Status != EvalStatusRedRejected {
			return invalid("关联季度考评单非红牌拒付状态")
		}

		var pendingCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("proj_id = ? AND plant_id = ? AND status = ?", proj.ID, proj.PlantID, RectifyStatusPending).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return conflict("该项目已存在待核验的解红整改单，请勿重复提交")
		}

		row.ID = 0
		row.EvalID = ev.ID
		row.Status = RectifyStatusPending
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.ReviewNote = ""

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("整改申诉单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveRectify 验收解红审批：按统一锁序 PppProjectCap -> QuarterKpiEval -> RectifyAppeal 执行三方异人双签，并恢复项目付费状态。
func ApproveRectify(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, note string, now time.Time) (*RectifyAppeal, error) {
	if db == nil || id == 0 {
		return nil, invalid("整改申诉单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前解红审批人身份")
	}
	if err := checkMaxRune("解红审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ts := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek RectifyAppeal
	if err := httputil.ApplyPlantScope(db.Model(&RectifyAppeal{}), "plant_id", plantIDs).
		Select("id", "plant_id", "proj_id", "eval_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out RectifyAppeal
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> RectifyAppeal
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", peek.ProjID, peek.PlantID).Error; err != nil {
			return err
		}

		var ev QuarterKpiEval
		if peek.EvalID > 0 {
			if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", peek.EvalID, proj.PlantID, proj.ID).Error; err != nil {
				return err
			}
		}

		var rec RectifyAppeal
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rec, "id = ? AND plant_id = ?", peek.ID, peek.PlantID).Error; err != nil {
			return err
		}
		if rec.Status != RectifyStatusPending {
			return invalid("仅待核验状态的整改单允许验收解红")
		}
		if proj.Status != ProjStatusRedPaused {
			return invalid("关联 PPP 项目当前非红牌暂停付费状态，无需解红")
		}
		if proj.LastRedEvalID == 0 || rec.EvalID != proj.LastRedEvalID {
			return invalid("该整改申诉单未对应项目最新红牌考评，禁止绕过新红牌解红")
		}

		// 严格三方异人双签：审批人 != 整改申请人 && 审批人 != 触发红牌考评人
		if sameActor(approverID, rec.CreatorUserID, approver, rec.Creator) {
			return invalid("解红审批人与整改申请人不得为同一人员")
		}
		if sameActor(approverID, proj.LastRedCreatorUID, approver, proj.LastRedCreator) {
			return invalid("解红审批人与触发红牌的考评人不得为同一人员")
		}
		if ev.ID > 0 && sameActor(approverID, ev.CreatorUserID, approver, ev.Creator) {
			return invalid("解红审批人与触发红牌的考评人不得为同一人员")
		}

		resRec := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rec.ID, rec.PlantID, RectifyStatusPending).
			Updates(map[string]any{
				"status":           RectifyStatusApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &ts,
				"review_note":      note,
			})
		if resRec.Error != nil {
			return resRec.Error
		}
		if resRec.RowsAffected != 1 {
			return conflict("整改申诉单状态已发生并发变化，请刷新后重试")
		}

		nextProjStatus := ProjStatusActive
		if httputil.Round2(proj.RemainingYuan) <= 0 {
			nextProjStatus = ProjStatusPaidOff
		}
		resProj := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_red_eval_id = ?",
				proj.ID, proj.PlantID, ProjStatusRedPaused, proj.LastRedEvalID).
			Update("status", nextProjStatus)
		if resProj.Error != nil {
			return resProj.Error
		}
		if resProj.RowsAffected != 1 {
			return conflict("PPP 项目状态已发生并发变化，解红恢复已回滚")
		}

		rec.Status = RectifyStatusApproved
		rec.Approver = approver
		rec.ApproverUserID = approverID
		rec.ApprovedAt = &ts
		rec.ReviewNote = note
		out = rec
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectRectify 异人驳回红牌整改申诉单。
func RejectRectify(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, note string, now time.Time) (*RectifyAppeal, error) {
	if db == nil || id == 0 {
		return nil, invalid("整改申诉单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前审批人身份")
	}
	if err := checkMaxRune("审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ts := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek RectifyAppeal
	if err := httputil.ApplyPlantScope(db.Model(&RectifyAppeal{}), "plant_id", plantIDs).
		Select("id", "plant_id", "proj_id", "eval_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out RectifyAppeal
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> RectifyAppeal
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", peek.ProjID, peek.PlantID).Error; err != nil {
			return err
		}
		if peek.EvalID > 0 {
			var ev QuarterKpiEval
			if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", peek.EvalID, proj.PlantID, proj.ID).Error; err != nil {
				return err
			}
		}

		var rec RectifyAppeal
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&rec, "id = ? AND plant_id = ?", peek.ID, peek.PlantID).Error; err != nil {
			return err
		}
		if rec.Status != RectifyStatusPending {
			return invalid("仅待核验状态的整改单允许驳回")
		}
		if sameActor(approverID, rec.CreatorUserID, approver, rec.Creator) {
			return invalid("驳回人与整改申请人不得为同一人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", rec.ID, rec.PlantID, RectifyStatusPending).
			Updates(map[string]any{
				"status":           RectifyStatusRejected,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &ts,
				"review_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("整改申诉单状态已发生并发变化，请刷新后重试")
		}

		rec.Status = RectifyStatusRejected
		rec.Approver = approver
		rec.ApproverUserID = approverID
		rec.ApprovedAt = &ts
		rec.ReviewNote = note
		out = rec
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePayment 发起季度财政可用性付费请款单：强制以考评定稿应付金额为准，拦截红牌停付、超上限与一季双付。
func CreatePayment(db *gorm.DB, row *FiscalPayOrder, plantIDs []uint) error {
	if db == nil || row == nil {
		return invalid("财政请款参数不能为空")
	}
	if len(plantIDs) == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
		return denied("无权访问该厂站数据")
	}
	row.PayNo = strings.TrimSpace(row.PayNo)
	row.BankVoucher = strings.TrimSpace(row.BankVoucher)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.ProjID == 0 || row.EvalID == 0 || row.PayNo == "" || row.BankVoucher == "" {
		return invalid("关联项目、考评单、请款单号与银行凭证号均不能为空")
	}
	if err := checkMaxRune("请款单号", row.PayNo, 64); err != nil {
		return err
	}
	if err := checkMaxRune("银行凭证号", row.BankVoucher, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 || row.Creator == "" {
		return invalid("无法识别当前请款申请人身份")
	}
	if err := checkMaxRune("请款申请人姓名", row.Creator, 64); err != nil {
		return err
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> FiscalPayOrder
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", row.ProjID, row.PlantID).Error; err != nil {
			return err
		}
		if proj.Status != ProjStatusActive {
			return invalid("仅履约考核中状态的 PPP 项目允许发起财政请款（红牌停付或年度付清均拦截）")
		}

		var ev QuarterKpiEval
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", row.EvalID, proj.PlantID, proj.ID).Error; err != nil {
			return err
		}
		if ev.Status != EvalStatusFinalized {
			return invalid("仅已定稿状态的季度考评单允许发起财政请款")
		}
		if !isFinite(ev.PayableYuan) || ev.PayableYuan > MaxCapYuan {
			return invalid("季度考评应付金额异常或超出上限")
		}
		payable := httputil.Round2(ev.PayableYuan)
		if !isFinite(payable) || payable <= 0 || payable > MaxCapYuan {
			return invalid("季度考评应付金额必须大于 0 才允许请款")
		}
		if httputil.Round2(proj.RemainingYuan)+floatEps < payable {
			return conflict("项目年度可用性付费剩余额度不足，禁止发起超额请款")
		}

		var dupCnt int64
		if err := httputil.ApplyPlantScope(tx.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("eval_id = ? AND plant_id = ? AND status IN ?", ev.ID, proj.PlantID, []string{PayStatusPending, PayStatusPaid}).
			Count(&dupCnt).Error; err != nil {
			return err
		}
		if dupCnt > 0 {
			return conflict("该季度考评单已存在在途或已核销的财政请款单，严禁一季双付")
		}

		row.ID = 0
		row.AmountYuan = payable
		row.ActiveEvalKey = activeEvalKey(ev.ID)
		row.Status = PayStatusPending
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.ReviewNote = ""

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("请款单号、银行凭证号或同季度请款记录已存在")
			}
			return err
		}
		return nil
	})
}

// ApprovePayment 财政核销拨付：严格按 PppProjectCap -> QuarterKpiEval -> RectifyAppeal -> FiscalPayOrder 锁序执行三方异人双签与年度上限原子防超付。
func ApprovePayment(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, note string, now time.Time) (*FiscalPayOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("财政请款单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前拨付审批人身份")
	}
	if err := checkMaxRune("拨付审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ts := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek FiscalPayOrder
	if err := httputil.ApplyPlantScope(db.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "proj_id", "eval_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out FiscalPayOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> RectifyAppeal -> FiscalPayOrder
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", peek.ProjID, peek.PlantID).Error; err != nil {
			return err
		}

		var ev QuarterKpiEval
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", peek.EvalID, proj.PlantID, proj.ID).Error; err != nil {
			return err
		}

		var pendingRectifies []RectifyAppeal
		if err := httputil.ApplyPlantScope(tx.Model(&RectifyAppeal{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("proj_id = ? AND plant_id = ? AND status = ?", proj.ID, proj.PlantID, RectifyStatusPending).
			Order("id ASC").
			Find(&pendingRectifies).Error; err != nil {
			return err
		}

		var pay FiscalPayOrder
		if err := httputil.ApplyPlantScope(tx.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&pay, "id = ? AND plant_id = ?", peek.ID, peek.PlantID).Error; err != nil {
			return err
		}
		if pay.Status != PayStatusPending {
			return invalid("仅待拨付审批状态的请款单允许核销拨付")
		}
		if proj.Status != ProjStatusActive {
			return invalid("关联 PPP 项目当前非履约考核中状态，禁止核销拨付")
		}
		if len(pendingRectifies) > 0 {
			return invalid("关联 PPP 项目存在待核验的红牌整改单，禁止核销拨付")
		}
		if ev.Status != EvalStatusFinalized {
			return invalid("关联季度考评单非已定稿状态，禁止核销拨付")
		}

		// 严格三方异人双签：审批人 != 请款申请人 && 审批人 != 季度考评定稿人
		if sameActor(approverID, pay.CreatorUserID, approver, pay.Creator) {
			return invalid("拨付审批人与请款申请人不得为同一人员")
		}
		if sameActor(approverID, ev.ReviewerUserID, approver, ev.Reviewer) {
			return invalid("拨付审批人与季度考评定稿人不得为同一人员")
		}

		if !isFinite(pay.AmountYuan) || !isFinite(ev.PayableYuan) || !isFinite(proj.PaidYuan) || !isFinite(proj.AnnualCapYuan) || !isFinite(proj.RemainingYuan) {
			return invalid("项目额度或请款金额数据异常，拒绝拨付")
		}
		amt := httputil.Round2(pay.AmountYuan)
		if !isFinite(amt) || amt <= 0 || amt > MaxCapYuan {
			return invalid("请款金额异常，拒绝拨付")
		}
		if math.Abs(amt-httputil.Round2(ev.PayableYuan)) > 0.005 {
			return conflict("请款金额与考评定稿应付金额不一致，拒绝拨付")
		}
		if proj.RemainingYuan+floatEps < amt {
			return conflict("项目年度可用性付费剩余额度不足，拒绝超付")
		}

		// Go 端计算字面量后写入，严禁 MySQL UPDATE SET 多列相互引用；先判有限防 Round2(+Inf)==0 归零刷款
		rawPaid := proj.PaidYuan + amt
		if !isFinite(rawPaid) || rawPaid > MaxCapYuan {
			return conflict("累计付费金额计算溢出或超出上限，拒绝拨付")
		}
		newPaid := httputil.Round2(rawPaid)
		if !isFinite(newPaid) || newPaid > MaxCapYuan {
			return conflict("累计付费金额舍入异常，拒绝拨付")
		}
		rawRemaining := proj.AnnualCapYuan - newPaid
		if !isFinite(rawRemaining) {
			return conflict("剩余可用额度计算溢出，拒绝拨付")
		}
		newRemaining := httputil.Round2(rawRemaining)
		if !isFinite(newRemaining) || newRemaining < -floatEps {
			return conflict("累计付费将超出年度可用性付费上限，拒绝拨付")
		}
		if newRemaining < floatEps {
			newRemaining = 0
		}
		newStatus := ProjStatusActive
		if newRemaining == 0 {
			newStatus = ProjStatusPaidOff
		}

		resProj := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND paid_yuan = ? AND remaining_yuan = ?",
				proj.ID, proj.PlantID, ProjStatusActive, proj.PaidYuan, proj.RemainingYuan).
			Updates(map[string]any{
				"paid_yuan":      newPaid,
				"remaining_yuan": newRemaining,
				"status":         newStatus,
			})
		if resProj.Error != nil {
			return resProj.Error
		}
		if resProj.RowsAffected != 1 {
			return conflict("项目可用性付费额度发生并发变化，拨付已回滚")
		}

		resPay := httputil.ApplyPlantScope(tx.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", pay.ID, pay.PlantID, PayStatusPending).
			Updates(map[string]any{
				"status":           PayStatusPaid,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &ts,
				"review_note":      note,
			})
		if resPay.Error != nil {
			return resPay.Error
		}
		if resPay.RowsAffected != 1 {
			return conflict("请款单状态已发生并发变化，请刷新后重试")
		}

		pay.Status = PayStatusPaid
		pay.Approver = approver
		pay.ApproverUserID = approverID
		pay.ApprovedAt = &ts
		pay.ReviewNote = note
		out = pay
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectPayment 异人驳回财政请款单，并释放同季度在途请款锁以便修正后重提。
func RejectPayment(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, note string, now time.Time) (*FiscalPayOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("财政请款单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, denied("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	note = strings.TrimSpace(note)
	if approverID == 0 || approver == "" {
		return nil, invalid("无法识别当前审批人身份")
	}
	if err := checkMaxRune("审批人姓名", approver, 64); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ts := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var peek FiscalPayOrder
	if err := httputil.ApplyPlantScope(db.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "proj_id", "eval_id").
		First(&peek, "id = ?", id).Error; err != nil {
		return nil, err
	}

	var out FiscalPayOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：PppProjectCap -> QuarterKpiEval -> FiscalPayOrder
		var proj PppProjectCap
		if err := httputil.ApplyPlantScope(tx.Model(&PppProjectCap{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&proj, "id = ? AND plant_id = ?", peek.ProjID, peek.PlantID).Error; err != nil {
			return err
		}
		var ev QuarterKpiEval
		if err := httputil.ApplyPlantScope(tx.Model(&QuarterKpiEval{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ev, "id = ? AND plant_id = ? AND proj_id = ?", peek.EvalID, proj.PlantID, proj.ID).Error; err != nil {
			return err
		}

		var pay FiscalPayOrder
		if err := httputil.ApplyPlantScope(tx.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&pay, "id = ? AND plant_id = ?", peek.ID, peek.PlantID).Error; err != nil {
			return err
		}
		if pay.Status != PayStatusPending {
			return invalid("仅待拨付审批状态的请款单允许驳回")
		}
		if sameActor(approverID, pay.CreatorUserID, approver, pay.Creator) {
			return invalid("驳回人与请款申请人不得为同一人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&FiscalPayOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", pay.ID, pay.PlantID, PayStatusPending).
			Updates(map[string]any{
				"status":           PayStatusRejected,
				"active_eval_key":  nil,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      &ts,
				"review_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("请款单状态已发生并发变化，请刷新后重试")
		}

		pay.Status = PayStatusRejected
		pay.ActiveEvalKey = nil
		pay.Approver = approver
		pay.ApproverUserID = approverID
		pay.ApprovedAt = &ts
		pay.ReviewNote = note
		out = pay
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
