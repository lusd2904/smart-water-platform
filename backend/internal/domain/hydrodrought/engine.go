package hydrodrought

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

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: http.StatusBadRequest, message: msg} }
func forbidden(msg string) error { return requestError{code: http.StatusForbidden, message: msg} }
func conflict(msg string) error  { return requestError{code: http.StatusConflict, message: msg} }

var writeMu sync.Mutex

// EnsureSchema 初始化流域抗旱水源调度与应急送水领域数据表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&DroughtSource{}, &WaterQuotaAlloc{}, &DroughtTankerOrder{}, &DroughtLiftReq{})
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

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
		strings.Contains(msg, "error 1062") ||
		strings.Contains(msg, "duplicate key")
}

func calcDroughtGrade(currentLevelM, deadLevelM float64) string {
	if currentLevelM <= deadLevelM+1.0 {
		return GradeRedLockIndustry
	}
	if currentLevelM <= deadLevelM+3.0 {
		return GradeYellowDrought
	}
	return GradeNormal
}

func validUseCategory(cat string) bool {
	switch cat {
	case UseCategoryDomestic, UseCategoryAgriculture, UseCategoryIndustry:
		return true
	default:
		return false
	}
}

// CreateSource 登记抗旱水源水库台账并由服务端依据死水位自动评定旱情等级。
func CreateSource(db *gorm.DB, row *DroughtSource) error {
	if db == nil || row == nil {
		return invalid("抗旱水源参数无效")
	}
	row.SourceCode = strings.TrimSpace(row.SourceCode)
	row.SourceName = strings.TrimSpace(row.SourceName)
	if row.PlantID == 0 || row.SourceCode == "" || row.SourceName == "" {
		return invalid("归属厂站、水源编码与水源名称均为必填")
	}
	if utf8.RuneCountInString(row.SourceCode) > 64 {
		return invalid("水源编码长度不能超过 64 个字符")
	}
	if utf8.RuneCountInString(row.SourceName) > 128 {
		return invalid("水源名称长度不能超过 128 个字符")
	}
	if !isFinite(row.DeadLevelM) {
		return invalid("水库死水位必须为有限数值")
	}
	deadLevel := httputil.Round2(row.DeadLevelM)
	if deadLevel <= 0 {
		return invalid("水库死水位必须大于 0（保留两位小数后不得为 0）")
	}
	if !isFinite(row.CurrentLevelM) || row.CurrentLevelM < 0 {
		return invalid("当前实时水位必须为大于等于 0 的有效数值")
	}
	curLevel := httputil.Round2(row.CurrentLevelM)
	if curLevel < 0 {
		return invalid("当前实时水位必须为大于等于 0 的有效数值")
	}
	if !isFinite(row.AvailableWanM3) || row.AvailableWanM3 < 0 {
		return invalid("可用抗旱库容必须为大于等于 0 的有效数值")
	}

	row.ID = 0
	row.DeadLevelM = deadLevel
	row.CurrentLevelM = curLevel
	row.AvailableWanM3 = httputil.Round4(row.AvailableWanM3)
	row.DroughtGrade = calcDroughtGrade(row.CurrentLevelM, row.DeadLevelM)

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return conflict("抗旱水源编码已存在")
		}
		return err
	}
	return nil
}

// CreateAlloc 执行先生活后工业分档配额硬门禁校验与可用库容原子扣减核销放水。
func CreateAlloc(db *gorm.DB, row *WaterQuotaAlloc, now time.Time) error {
	if db == nil || row == nil {
		return invalid("配额核销参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	row.AllocNo = strings.TrimSpace(row.AllocNo)
	row.UseCategory = strings.TrimSpace(row.UseCategory)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.SourceID == 0 || row.AllocNo == "" {
		return invalid("归属厂站、抗旱水源与核销单号均为必填")
	}
	if utf8.RuneCountInString(row.AllocNo) > 64 {
		return invalid("核销单号长度不能超过 64 个字符")
	}
	if !validUseCategory(row.UseCategory) {
		return invalid("用水类别必须为城乡生活保供、农业灌溉或工业生产")
	}
	if row.Operator == "" || row.OperatorUserID == 0 {
		return invalid("无法识别当前配额核销经办人")
	}
	if utf8.RuneCountInString(row.Operator) > 64 {
		return invalid("经办人姓名长度不能超过 64 个字符")
	}
	if !isFinite(row.RequestWanM3) || row.RequestWanM3 <= 0 {
		return invalid("申请放水配额必须大于 0")
	}
	reqVol := httputil.Round4(row.RequestWanM3)
	if reqVol <= 0 {
		return invalid("申请放水配额精度过低，必须大于 0.0001 万m³")
	}
	row.RequestWanM3 = reqVol

	if row.AllocatedAt == nil || row.AllocatedAt.IsZero() {
		t := now
		row.AllocatedAt = &t
	} else {
		if isFuture(row.AllocatedAt, now) {
			return invalid("核销放水时间不得晚于当前时间")
		}
		t := row.AllocatedAt.UTC()
		row.AllocatedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var source DroughtSource
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}

		// 国家抗旱硬门禁：红色特旱锁工业或跌破死水位时，严禁核销工业生产与农业灌溉用水，仅放行城乡生活保供。
		if source.DroughtGrade == GradeRedLockIndustry || source.CurrentLevelM <= source.DeadLevelM {
			if row.UseCategory != UseCategoryDomestic {
				return invalid("当前水源处于红色特旱锁工业或死水位红线以下，严禁核销工业生产与农业灌溉用水，仅放行城乡生活保供")
			}
		}

		if source.AvailableWanM3 < reqVol {
			return conflict("水源可用抗旱库容不足，无法核销放水")
		}

		// 条件原子扣减可用库容，杜绝并发超扣负库容。
		res := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND available_wan_m3 >= ?", source.ID, row.PlantID, reqVol).
			Updates(map[string]any{
				"available_wan_m3": gorm.Expr("ROUND(available_wan_m3 - ?, 4)", reqVol),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("水源可用抗旱库容不足或并发扣减冲突，已拦截超扣")
		}

		row.ID = 0
		row.Status = StatusAllocDone
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("配额核销单号已存在")
			}
			return err
		}
		return nil
	})
}

// CreateTanker 提交应急拉水车队派遣申请单。
func CreateTanker(db *gorm.DB, row *DroughtTankerOrder) error {
	if db == nil || row == nil {
		return invalid("应急送水派遣参数无效")
	}
	row.OrderNo = strings.TrimSpace(row.OrderNo)
	row.TargetTown = strings.TrimSpace(row.TargetTown)
	row.Proposer = strings.TrimSpace(row.Proposer)
	if row.PlantID == 0 || row.SourceID == 0 || row.OrderNo == "" || row.TargetTown == "" {
		return invalid("归属厂站、取水水源、派遣单号与受旱乡镇均为必填")
	}
	if utf8.RuneCountInString(row.OrderNo) > 64 {
		return invalid("派遣单号长度不能超过 64 个字符")
	}
	if utf8.RuneCountInString(row.TargetTown) > 128 {
		return invalid("受旱乡镇长度不能超过 128 个字符")
	}
	if row.TruckCount <= 0 {
		return invalid("应急拉水车次必须大于 0")
	}
	if !isFinite(row.VolumeM3) {
		return invalid("应急送水方量必须为有限数值")
	}
	vol := httputil.Round2(row.VolumeM3)
	if vol <= 0 {
		return invalid("应急送水方量必须大于 0（保留两位小数后不得为 0）")
	}
	row.VolumeM3 = vol
	if row.Proposer == "" || row.ProposerUserID == 0 {
		return invalid("无法识别当前派遣申请人")
	}
	if utf8.RuneCountInString(row.Proposer) > 64 {
		return invalid("派遣申请人姓名长度不能超过 64 个字符")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var source DroughtSource
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = StatusTankerPending
		row.ApprovedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("应急送水派遣单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveTanker 执行应急拉水车队派遣异人双签审批与条件状态流转。
func ApproveTanker(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*DroughtTankerOrder, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("派遣单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别当前双签审批人身份")
	}
	if utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("审批人姓名长度不能超过 64 个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	var updated DroughtTankerOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var order DroughtTankerOrder
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtTankerOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, id).Error; err != nil {
			return err
		}
		if order.Status != StatusTankerPending {
			return conflict("应急送水派遣单状态已变化，无法重复审批")
		}
		if sameActor(approverID, order.ProposerUserID, approver, order.Proposer) {
			return invalid("应急送水双签审批人与派遣申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&DroughtTankerOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, StatusTankerPending).
			Updates(map[string]any{
				"status":           StatusTankerDone,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("应急送水派遣单状态更新冲突，无法重复审批")
		}

		if err := httputil.ApplyPlantScope(tx.Model(&DroughtTankerOrder{}), "plant_id", plantIDs).
			First(&updated, order.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// CreateLift 对非常态抗旱水源提交旱情解除复核申请。
func CreateLift(db *gorm.DB, row *DroughtLiftReq, now time.Time) error {
	if db == nil || row == nil {
		return invalid("旱情解除申请参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	row.LiftNo = strings.TrimSpace(row.LiftNo)
	row.ReplenishNote = strings.TrimSpace(row.ReplenishNote)
	row.Applicant = strings.TrimSpace(row.Applicant)
	if row.PlantID == 0 || row.SourceID == 0 || row.LiftNo == "" || row.ReplenishNote == "" {
		return invalid("归属厂站、抗旱水源、解警单号与补水复核说明均为必填")
	}
	if utf8.RuneCountInString(row.LiftNo) > 64 {
		return invalid("解警单号长度不能超过 64 个字符")
	}
	if !isFinite(row.ObservedLevelM) {
		return invalid("实测复核水位必须为有限数值")
	}
	obsLevel := httputil.Round2(row.ObservedLevelM)
	if obsLevel <= 0 {
		return invalid("实测复核水位必须大于 0（保留两位小数后不得为 0）")
	}
	row.ObservedLevelM = obsLevel
	if row.Applicant == "" || row.ApplicantUserID == 0 {
		return invalid("无法识别当前旱情解除申请人")
	}
	if utf8.RuneCountInString(row.Applicant) > 64 {
		return invalid("申请人姓名长度不能超过 64 个字符")
	}
	if row.ObservedAt == nil || row.ObservedAt.IsZero() {
		t := now
		row.ObservedAt = &t
	} else {
		if isFuture(row.ObservedAt, now) {
			return invalid("实测水位观测时间不得晚于当前时间")
		}
		t := row.ObservedAt.UTC()
		row.ObservedAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var source DroughtSource
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", row.SourceID, row.PlantID).Error; err != nil {
			return err
		}
		if source.DroughtGrade == GradeNormal {
			return invalid("该抗旱水源当前处于常态，无需提交旱情解除申请")
		}

		row.ID = 0
		row.Approver = ""
		row.ApproverUserID = 0
		row.Status = StatusLiftPending
		row.ApprovedAt = nil

		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("旱情解除申请单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveLift 执行旱情解除安全水位复核、未闭环应急送水阻塞门禁、异人双签审批与水源常态恢复。
func ApproveLift(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*DroughtLiftReq, error) {
	if db == nil {
		return nil, invalid("数据库不能为空")
	}
	if id == 0 {
		return nil, invalid("解警申请单编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" || approverID == 0 {
		return nil, invalid("无法识别当前双签审批人身份")
	}
	if utf8.RuneCountInString(approver) > 64 {
		return nil, invalid("审批人姓名长度不能超过 64 个字符")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	// 事务外只读预查父表外键，避免事务内先锁子表或过早固化 ReadView；事务内严格遵循 DroughtSource -> DroughtLiftReq -> DroughtTankerOrder 锁序。
	var probe DroughtLiftReq
	if err := httputil.ApplyPlantScope(db.Model(&DroughtLiftReq{}), "plant_id", plantIDs).
		First(&probe, id).Error; err != nil {
		return nil, err
	}

	var updated DroughtLiftReq
	err := db.Transaction(func(tx *gorm.DB) error {
		var source DroughtSource
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&source, "id = ? AND plant_id = ?", probe.SourceID, probe.PlantID).Error; err != nil {
			return err
		}

		var req DroughtLiftReq
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtLiftReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ?", probe.ID, probe.PlantID).Error; err != nil {
			return err
		}
		if req.SourceID != source.ID {
			return conflict("旱情解除申请单与水源归属关系不一致")
		}
		if req.Status != StatusLiftPending {
			return conflict("旱情解除申请单状态已变化，无法重复审批")
		}
		if sameActor(approverID, req.ApplicantUserID, approver, req.Applicant) {
			return invalid("旱情解除双签审批人与申请人必须为不同人员")
		}
		if source.DroughtGrade == GradeNormal {
			return invalid("水源已处于常态，无需重复解除旱警")
		}
		if req.ObservedLevelM <= source.DeadLevelM+3.0 {
			return invalid("复核水位未超过死水位以上 3.0m 安全线，禁止解除旱警")
		}

		var pendingTankers []DroughtTankerOrder
		if err := httputil.ApplyPlantScope(tx.Model(&DroughtTankerOrder{}), "plant_id", []uint{req.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("source_id = ? AND plant_id = ? AND status = ?", source.ID, req.PlantID, StatusTankerPending).
			Find(&pendingTankers).Error; err != nil {
			return err
		}
		if len(pendingTankers) > 0 {
			return invalid("该水源下存在未闭环的待双签派遣应急拉水单，禁止解除旱警")
		}

		resReq := httputil.ApplyPlantScope(tx.Model(&DroughtLiftReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusLiftPending).
			Updates(map[string]any{
				"status":           StatusLiftApproved,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      now,
			})
		if resReq.Error != nil {
			return resReq.Error
		}
		if resReq.RowsAffected != 1 {
			return conflict("旱情解除申请单状态更新冲突，无法重复审批")
		}

		resSource := httputil.ApplyPlantScope(tx.Model(&DroughtSource{}), "plant_id", []uint{req.PlantID}).
			Where("id = ? AND plant_id = ? AND drought_grade <> ?", source.ID, req.PlantID, GradeNormal).
			Updates(map[string]any{
				"current_level_m": req.ObservedLevelM,
				"drought_grade":   GradeNormal,
			})
		if resSource.Error != nil {
			return resSource.Error
		}
		if resSource.RowsAffected != 1 {
			return conflict("抗旱水源常态恢复状态更新冲突")
		}

		if err := httputil.ApplyPlantScope(tx.Model(&DroughtLiftReq{}), "plant_id", plantIDs).
			First(&updated, req.ID).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}
