package sludgegas

import (
	"errors"
	"math"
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

var writeMu sync.Mutex

// EnsureSchema 初始化厌氧消化沼气与 CHP 热电领域数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&BiogasDigester{}, &GasQualityCheck{}, &ChpRunLog{}, &GasResumeReq{})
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

func validPeriodMonth(s string) bool {
	if len(s) != 7 {
		return false
	}
	_, err := time.Parse("2006-01", s)
	return err == nil
}

// CreateDigester 登记厌氧消化池与沼气柜台账，初始状态强制由服务端置为正常产气。
func CreateDigester(db *gorm.DB, row *BiogasDigester) error {
	if db == nil || row == nil {
		return invalid("消化池参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	row.DigesterCode = strings.TrimSpace(row.DigesterCode)
	row.DigesterName = strings.TrimSpace(row.DigesterName)
	if row.DigesterCode == "" || row.DigesterName == "" {
		return invalid("消化池编码与名称不能为空")
	}
	if !isFinite(row.MaxH2sPpm) || row.MaxH2sPpm <= 0 {
		return invalid("硫化氢上限阈值必须大于 0 ppm")
	}
	if !isFinite(row.MinCh4Pct) || row.MinCh4Pct <= 0 || row.MinCh4Pct > 100 {
		return invalid("甲烷最低含量阈值必须在 0 到 100% 之间")
	}

	row.ID = 0
	row.LastTripID = 0
	row.LastTripAt = nil
	row.Status = StatusDigesterNormal

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreateGasCheck 录入沼气成分脱硫检测，不达标时在事务内自动联锁切火炬并记录切火炬基线。
func CreateGasCheck(db *gorm.DB, row *GasQualityCheck, now time.Time) error {
	if db == nil || row == nil {
		return invalid("沼气检测参数无效")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if row.PlantID == 0 || row.DigesterID == 0 {
		return invalid("厂站或消化池编号无效")
	}
	row.CheckNo = strings.TrimSpace(row.CheckNo)
	row.Checker = strings.TrimSpace(row.Checker)
	if row.CheckNo == "" {
		return invalid("检测单号不能为空")
	}
	if row.CheckerUserID == 0 || row.Checker == "" {
		return invalid("无法识别当前检测人")
	}
	if !isFinite(row.H2sPpm) || row.H2sPpm < 0 {
		return invalid("硫化氢实测浓度不能为负数")
	}
	if !isFinite(row.Ch4Pct) || row.Ch4Pct < 0 || row.Ch4Pct > 100 {
		return invalid("甲烷实测含量必须在 0 到 100% 之间")
	}
	if row.CheckedAt == nil || row.CheckedAt.IsZero() {
		t := now
		row.CheckedAt = &t
	} else if isFuture(row.CheckedAt, now) {
		return invalid("检测时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var digester BiogasDigester
		if err := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&digester, "id = ? AND plant_id = ?", row.DigesterID, row.PlantID).Error; err != nil {
			return err
		}
		if digester.Status == StatusDigesterMaint {
			return invalid("消化池处于停机检修状态，禁止录入沼气脱硫检测")
		}

		row.ID = 0
		row.Passed = row.H2sPpm <= digester.MaxH2sPpm && row.Ch4Pct >= digester.MinCh4Pct
		if err := tx.Create(row).Error; err != nil {
			return err
		}

		if !row.Passed {
			tripID := row.ID
			if digester.LastTripID > tripID {
				tripID = digester.LastTripID
			}
			tripAt := *row.CheckedAt
			if digester.LastTripAt != nil && digester.LastTripAt.After(tripAt) {
				tripAt = *digester.LastTripAt
			}
			up := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status <> ?", digester.ID, row.PlantID, StatusDigesterMaint).
				Updates(map[string]any{
					"status":       StatusDigesterFlared,
					"last_trip_id": tripID,
					"last_trip_at": &tripAt,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("消化池联锁切火炬状态更新冲突")
			}
		}
		return nil
	})
}

// CreateChpRun 填报 CHP 热电并网运行记录，事务内行锁校验消化池处于正常产气状态。
func CreateChpRun(db *gorm.DB, row *ChpRunLog) error {
	if db == nil || row == nil {
		return invalid("CHP 运行记录参数无效")
	}
	if row.PlantID == 0 || row.DigesterID == 0 {
		return invalid("厂站或消化池编号无效")
	}
	row.RunNo = strings.TrimSpace(row.RunNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.RunNo == "" {
		return invalid("运行单号不能为空")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("核算账期月份格式必须为 YYYY-MM")
	}
	if row.OperatorUserID == 0 || row.Operator == "" {
		return invalid("无法识别当前运行填报人")
	}
	if !isFinite(row.BiogasNm3) || row.BiogasNm3 <= 0 {
		return invalid("沼气消耗量必须大于 0 Nm³")
	}
	if !isFinite(row.PowerKwh) || row.PowerKwh < 0 {
		return invalid("并网发电量不能为负数")
	}
	if !isFinite(row.HeatGj) || row.HeatGj < 0 {
		return invalid("余热回收量不能为负数")
	}
	if row.PowerKwh == 0 && row.HeatGj == 0 {
		return invalid("并网发电量与余热回收量不能同时为 0")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var digester BiogasDigester
		if err := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&digester, "id = ? AND plant_id = ?", row.DigesterID, row.PlantID).Error; err != nil {
			return err
		}
		if digester.Status == StatusDigesterFlared {
			return invalid("消化池处于联锁切火炬状态，禁止新增 CHP 并网发电运行记录")
		}
		if digester.Status == StatusDigesterMaint {
			return invalid("消化池处于停机检修状态，禁止新增 CHP 并网发电运行记录")
		}
		if digester.Status != StatusDigesterNormal {
			return invalid("消化池当前状态不允许新增 CHP 并网发电运行记录")
		}

		row.ID = 0
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.VerifiedAt = nil
		row.Status = StatusChpPending
		return tx.Create(row).Error
	})
}

// VerifyChpRun 执行 CHP 热电并网运行记录异人双签核销。
func VerifyChpRun(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewerID == 0 || reviewer == "" {
		return invalid("无法识别当前核销复核人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var run ChpRunLog
		if err := httputil.ApplyPlantScope(tx.Model(&ChpRunLog{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&run, id).Error; err != nil {
			return err
		}
		if run.Status != StatusChpPending {
			return invalid("该 CHP 运行记录已核销，无法重复操作")
		}
		if sameActor(reviewerID, run.OperatorUserID, reviewer, run.Operator) {
			return invalid("核销复核人与运行填报人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ChpRunLog{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", run.ID, run.PlantID, StatusChpPending).
			Updates(map[string]any{
				"status":           StatusChpVerified,
				"reviewer":         reviewer,
				"reviewer_user_id": reviewerID,
				"verified_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("CHP 运行记录核销状态更新冲突")
		}
		return nil
	})
}

// CreateResumeReq 提交脱硫整改复供申请单。
func CreateResumeReq(db *gorm.DB, row *GasResumeReq) error {
	if db == nil || row == nil {
		return invalid("恢复产气申请参数无效")
	}
	if row.PlantID == 0 || row.DigesterID == 0 {
		return invalid("厂站或消化池编号无效")
	}
	row.ResumeNo = strings.TrimSpace(row.ResumeNo)
	row.RectifyNote = strings.TrimSpace(row.RectifyNote)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.ResumeNo == "" || row.RectifyNote == "" {
		return invalid("恢复单号与脱硫整改说明不能为空")
	}
	if row.ApplicantUserID == 0 || row.Applicant == "" {
		return invalid("无法识别当前整改申请人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var digester BiogasDigester
		if err := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&digester, "id = ? AND plant_id = ?", row.DigesterID, row.PlantID).Error; err != nil {
			return err
		}
		if digester.Status != StatusDigesterFlared {
			return invalid("仅处于联锁切火炬状态的消化池允许提交恢复产气申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		row.Status = StatusResumePending
		return tx.Create(row).Error
	})
}

// ApproveResumeReq 审批脱硫整改复测复供双签单，满足切火炬后合格复测与三方异人门禁后恢复正常产气。
func ApproveResumeReq(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) error {
	if db == nil {
		return invalid("数据库不能为空")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approverID == 0 || approver == "" {
		return invalid("无法识别当前双签审批人")
	}
	if now.IsZero() {
		now = time.Now()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var req GasResumeReq
		if err := httputil.ApplyPlantScope(tx.Model(&GasResumeReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, id).Error; err != nil {
			return err
		}
		if req.Status != StatusResumePending {
			return invalid("恢复产气申请单状态已变化，无法重复审批")
		}
		if sameActor(approverID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("复供双签审批人与整改申请人必须为不同人员")
		}

		var digester BiogasDigester
		if err := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&digester, "id = ? AND plant_id = ?", req.DigesterID, req.PlantID).Error; err != nil {
			return err
		}
		if digester.Status != StatusDigesterFlared {
			return invalid("仅处于联锁切火炬状态的消化池可办理恢复产气双签")
		}
		if digester.LastTripID == 0 || digester.LastTripAt == nil || digester.LastTripAt.IsZero() {
			return invalid("缺少有效的切火炬联锁基线记录，无法校验复测时序")
		}

		var latestCheck GasQualityCheck
		err := httputil.ApplyPlantScope(tx.Model(&GasQualityCheck{}), "plant_id", plantIDs).
			Where("digester_id = ? AND plant_id = ? AND checked_at > ? AND id > ?",
				digester.ID, req.PlantID, *digester.LastTripAt, digester.LastTripID).
			Order("checked_at DESC, id DESC").
			First(&latestCheck).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("未查到切火炬联锁之后的脱硫复测合格记录，禁止恢复产气")
		}
		if err != nil {
			return err
		}
		if latestCheck.CheckedAt == nil || !latestCheck.CheckedAt.After(*digester.LastTripAt) || latestCheck.ID <= digester.LastTripID {
			return invalid("脱硫复测记录未严格晚于切火炬联锁基线，禁止恢复产气")
		}
		if isFuture(latestCheck.CheckedAt, now) {
			return invalid("合格复测记录时间异常晚于当前时间，禁止恢复产气")
		}
		if !latestCheck.Passed {
			return invalid("切火炬后最新一次脱硫复测未达标，禁止恢复产气")
		}
		if sameActor(approverID, latestCheck.CheckerUserID, approver, latestCheck.Checker) {
			return invalid("复供双签审批人不得与合格复测检测人为同一人")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&GasResumeReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusResumePending).
			Updates(map[string]any{
				"status":           StatusResumeApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return invalid("恢复产气申请单状态更新冲突")
		}

		resDig := httputil.ApplyPlantScope(tx.Model(&BiogasDigester{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_trip_id = ?",
				digester.ID, req.PlantID, StatusDigesterFlared, digester.LastTripID).
			Update("status", StatusDigesterNormal)
		if resDig.Error != nil {
			return resDig.Error
		}
		if resDig.RowsAffected != 1 {
			return invalid("消化池恢复产气状态更新冲突")
		}
		return nil
	})
}
