package carbonchem

import (
	"errors"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

const defaultMaxOverPct = 15.0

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

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validChemType(t string) bool {
	switch t {
	case ChemTypeSodiumAcetate, ChemTypeGlucose, ChemTypePAC, ChemTypePFS:
		return true
	default:
		return false
	}
}

func validPeriodMonth(m string) bool {
	return periodMonthRegex.MatchString(strings.TrimSpace(m))
}

func validNotFuture(t *time.Time) bool {
	return t == nil || (!t.IsZero() && !t.After(time.Now().Add(time.Minute)))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id > 0 && other > 0 && id == other {
		return true
	}
	n1 := strings.TrimSpace(name)
	n2 := strings.TrimSpace(otherName)
	return n1 != "" && n2 != "" && strings.EqualFold(n1, n2)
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

// createBatch 创建药剂到厂化验批次；实测有效含量低于最低标准自动置为“拒收锁批”。
func createBatch(db *gorm.DB, row *ChemBatch) error {
	if db == nil || row == nil {
		return invalid("批次化验参数无效")
	}
	row.BatchNo = strings.TrimSpace(row.BatchNo)
	row.ChemType = strings.TrimSpace(row.ChemType)
	row.Inspector = strings.TrimSpace(row.Inspector)
	if row.PlantID == 0 || row.BatchNo == "" || len(row.BatchNo) > 64 {
		return invalid("厂站与批次号不能为空且长度不超过64")
	}
	if !validChemType(row.ChemType) {
		return invalid("药剂类型仅支持乙酸钠、葡萄糖、PAC或聚合硫酸铁")
	}
	if !finite(row.MinPurityPct) || row.MinPurityPct <= 0 || row.MinPurityPct > 100 {
		return invalid("最低合格纯度须位于 (0, 100] 范围内")
	}
	if !finite(row.ActualPurityPct) || row.ActualPurityPct < 0 || row.ActualPurityPct > 100 {
		return invalid("实测纯度须位于 [0, 100] 范围内")
	}
	if !finite(row.StockTon) || row.StockTon < 0 {
		return invalid("入库库存吨数无效")
	}
	if row.Inspector == "" {
		return invalid("无法识别当前化验人")
	}
	if !validNotFuture(row.TestedAt) {
		return invalid("化验时间不得晚于当前时间")
	}
	if row.TestedAt == nil || row.TestedAt.IsZero() {
		now := time.Now()
		row.TestedAt = &now
	}
	row.MinPurityPct = httputil.Round2(row.MinPurityPct)
	if !finite(row.MinPurityPct) || row.MinPurityPct <= 0 || row.MinPurityPct > 100 {
		return invalid("最低合格纯度须位于 (0, 100] 范围内")
	}
	row.ActualPurityPct = httputil.Round2(row.ActualPurityPct)
	row.StockTon = httputil.Round4(row.StockTon)

	switch {
	case row.ActualPurityPct < row.MinPurityPct:
		row.Status = StatusBatchRejected
	case row.StockTon == 0:
		row.Status = StatusBatchDepleted
	default:
		row.Status = StatusBatchQualified
	}

	if err := db.Create(row).Error; err != nil {
		if isUniqueConstraintErr(err) {
			return requestError{code: http.StatusConflict, message: "药剂批次号已存在"}
		}
		return err
	}
	return nil
}

// upsertBenchmark 新增或更新厂站药剂单耗基准配置。
func upsertBenchmark(db *gorm.DB, row *ChemBenchmark) error {
	if db == nil || row == nil {
		return invalid("单耗基准参数无效")
	}
	row.ChemType = strings.TrimSpace(row.ChemType)
	row.UpdatedBy = strings.TrimSpace(row.UpdatedBy)
	row.Status = strings.TrimSpace(row.Status)
	if row.Status == "" {
		row.Status = StatusBenchmarkActive
	}
	if row.PlantID == 0 || !validChemType(row.ChemType) {
		return invalid("厂站与药剂类型无效")
	}
	if !finite(row.StdDoseMgL) || row.StdDoseMgL <= 0 {
		return invalid("标准投加单耗须大于0")
	}
	if !finite(row.MaxOverPct) || row.MaxOverPct <= 0 || row.MaxOverPct > 200 {
		return invalid("超耗告警阈值须位于 (0, 200] 范围内")
	}
	if row.Status != StatusBenchmarkActive && row.Status != StatusBenchmarkDisabled {
		return invalid("基准状态仅支持生效中或停用")
	}
	if row.UpdatedBy == "" {
		return invalid("无法识别当前维护人")
	}
	row.StdDoseMgL = httputil.Round2(row.StdDoseMgL)
	row.MaxOverPct = httputil.Round2(row.MaxOverPct)
	if !finite(row.StdDoseMgL) || row.StdDoseMgL <= 0 {
		return invalid("标准投加单耗须大于0")
	}
	if !finite(row.MaxOverPct) || row.MaxOverPct <= 0 || row.MaxOverPct > 200 {
		return invalid("超耗告警阈值须位于 (0, 200] 范围内")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		var existing ChemBenchmark
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND chem_type = ?", row.PlantID, row.ChemType).
			First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if cerr := tx.Create(row).Error; cerr != nil {
				if !isUniqueConstraintErr(cerr) {
					return cerr
				}
				if ferr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("plant_id = ? AND chem_type = ?", row.PlantID, row.ChemType).
					First(&existing).Error; ferr != nil {
					return ferr
				}
			} else {
				return nil
			}
		}
		res := tx.Model(&ChemBenchmark{}).
			Where("id = ? AND plant_id = ?", existing.ID, row.PlantID).
			Updates(map[string]any{
				"std_dose_mg_l": row.StdDoseMgL,
				"max_over_pct":  row.MaxOverPct,
				"updated_by":    row.UpdatedBy,
				"status":        row.Status,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("单耗基准状态冲突")
		}
		existing.StdDoseMgL = row.StdDoseMgL
		existing.MaxOverPct = row.MaxOverPct
		existing.UpdatedBy = row.UpdatedBy
		existing.Status = row.Status
		*row = existing
		return nil
	})
}

// lockOrInitMonthAudit 在事务内以 FOR UPDATE 锁定 (plant_id, period_month) 协调行；
// 若尚不存在则先以 ON CONFLICT DO NOTHING 插入待定稿占位行再加锁重查，消除多实例竞态。
func lockOrInitMonthAudit(tx *gorm.DB, plantID uint, periodMonth, creator string, creatorID uint) (*ChemMonthAudit, error) {
	var audit ChemMonthAudit
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
		First(&audit).Error
	if err == nil {
		return &audit, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	placeholder := ChemMonthAudit{
		PlantID:       plantID,
		PeriodMonth:   periodMonth,
		Creator:       strings.TrimSpace(creator),
		CreatorUserID: creatorID,
		Status:        StatusAuditDraft,
	}
	if cerr := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&placeholder).Error; cerr != nil {
		if !isUniqueConstraintErr(cerr) {
			return nil, cerr
		}
	}
	if ferr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND period_month = ?", plantID, periodMonth).
		First(&audit).Error; ferr != nil {
		return nil, ferr
	}
	return &audit, nil
}

// calcMonthSummary 统计厂站指定月份的全部投加消耗、平均偏差与待复核告警数。
func calcMonthSummary(tx *gorm.DB, plantID uint, periodMonth string) (totalTon float64, avgDevPct float64, openAlertCount int, err error) {
	var dosages []ChemDosage
	if err = tx.Where("plant_id = ? AND period_month = ?", plantID, periodMonth).Find(&dosages).Error; err != nil {
		return 0, 0, 0, err
	}
	if len(dosages) == 0 {
		return 0, 0, 0, nil
	}
	var sumKg, sumDev float64
	for _, d := range dosages {
		sumKg += d.ActualKg
		sumDev += d.DeviationPct
		if d.Status == StatusDosagePendingReview {
			openAlertCount++
		}
	}
	totalTon = httputil.Round4(sumKg / 1000.0)
	avgDevPct = httputil.Round2(sumDev / float64(len(dosages)))
	return totalTon, avgDevPct, openAlertCount, nil
}

// createDosage 登记精准投加、校验月报未锁定与批次合格可用、原子扣减库存并计算 C/N 超耗告警。
func createDosage(db *gorm.DB, row *ChemDosage) error {
	if db == nil || row == nil {
		return invalid("投加参数无效")
	}
	row.DosageNo = strings.TrimSpace(row.DosageNo)
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Operator = strings.TrimSpace(row.Operator)
	if row.PlantID == 0 || row.BatchID == 0 || row.DosageNo == "" || len(row.DosageNo) > 64 {
		return invalid("厂站、药剂批次与投加单号不能为空")
	}
	if !validPeriodMonth(row.PeriodMonth) {
		return invalid("考核月份格式须为 YYYY-MM")
	}
	if !finite(row.InflowM3) || row.InflowM3 <= 0 {
		return invalid("进水处理量须大于0")
	}
	row.InflowM3 = httputil.Round2(row.InflowM3)
	if !finite(row.InflowM3) || row.InflowM3 <= 0 {
		return invalid("进水处理量须大于0")
	}
	if !finite(row.ActualKg) || row.ActualKg <= 0 {
		return invalid("实际投加量须大于0")
	}
	row.ActualKg = httputil.Round2(row.ActualKg)
	if !finite(row.ActualKg) || row.ActualKg <= 0 {
		return invalid("实际投加量须大于0")
	}
	if !finite(row.TargetDoseMgL) || row.TargetDoseMgL < 0 {
		return invalid("目标投加单耗无效")
	}
	if row.TargetDoseMgL > 0 {
		row.TargetDoseMgL = httputil.Round2(row.TargetDoseMgL)
		if !finite(row.TargetDoseMgL) || row.TargetDoseMgL <= 0 {
			return invalid("目标投加单耗须大于0")
		}
	}
	if row.Operator == "" {
		return invalid("无法识别当前投加操作人")
	}
	if !validNotFuture(row.DosedAt) {
		return invalid("投加时间不得晚于当前时间")
	}
	if row.DosedAt == nil || row.DosedAt.IsZero() {
		now := time.Now()
		row.DosedAt = &now
	}

	consumeTon := httputil.Round4(row.ActualKg / 1000.0)
	if consumeTon <= 0 {
		return invalid("投加量过小，折算吨数须大于0")
	}

	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewNote = ""

	writeMu.Lock()
	defer writeMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁定 (plant_id, period_month) 月度定稿协调行，阻断“先过校验后锁月报”并发竞态。
		audit, err := lockOrInitMonthAudit(tx, row.PlantID, row.PeriodMonth, row.Operator, row.OperatorUserID)
		if err != nil {
			return err
		}
		if audit.Status == StatusAuditLocked {
			return invalid("该月度单耗考核已锁定，禁止补录投加记录")
		}

		// 2. 校验批次归属同一厂站并加锁检查状态与库存。
		var batch ChemBatch
		err = httputil.ApplyPlantScope(tx.Model(&ChemBatch{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&batch, "id = ?", row.BatchID).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("所属厂站下未找到该药剂批次")
			}
			return err
		}
		if batch.Status == StatusBatchRejected {
			return invalid("该药剂批次已拒收锁批，严禁投加使用")
		}
		if batch.Status != StatusBatchQualified {
			return invalid("该药剂批次已耗尽或不可用，禁止投加")
		}
		if batch.StockTon+1e-9 < consumeTon {
			return invalid("药剂批次可用库存不足")
		}

		// 3. 查询当前厂站该药剂的生效基准（若存在则联动默认单耗与超耗阈值，并拦截超基准目标值规避告警）。
		maxOverPct := defaultMaxOverPct
		var bm ChemBenchmark
		bmErr := tx.Where("plant_id = ? AND chem_type = ? AND status = ?", row.PlantID, batch.ChemType, StatusBenchmarkActive).
			First(&bm).Error
		if bmErr == nil {
			bmStd := httputil.Round2(bm.StdDoseMgL)
			if row.TargetDoseMgL == 0 && bmStd > 0 {
				row.TargetDoseMgL = bmStd
			} else if bmStd > 0 && row.TargetDoseMgL > bmStd {
				return invalid("目标投加单耗不得高于当前生效单耗基准")
			}
			if bm.MaxOverPct > 0 {
				maxOverPct = bm.MaxOverPct
			}
		} else if !errors.Is(bmErr, gorm.ErrRecordNotFound) {
			return bmErr
		}
		row.TargetDoseMgL = httputil.Round2(row.TargetDoseMgL)
		if !finite(row.TargetDoseMgL) || row.TargetDoseMgL <= 0 {
			return invalid("目标投加单耗须大于0")
		}

		// 4. 自动计算并严格校验实测单耗与偏差率为有限数，杜绝舍入归零导致 +Inf 静默归零。
		rawActualDose := row.ActualKg * 1000.0 / row.InflowM3
		if !finite(rawActualDose) || rawActualDose <= 0 {
			return invalid("实测投加单耗计算异常")
		}
		dev := (rawActualDose - row.TargetDoseMgL) / row.TargetDoseMgL * 100.0
		if !finite(dev) {
			return invalid("单耗偏差率计算异常")
		}
		row.ActualDoseMgL = httputil.Round2(rawActualDose)
		row.DeviationPct = httputil.Round2(dev)
		row.OverAlert = row.DeviationPct > maxOverPct
		if row.OverAlert {
			row.Status = StatusDosagePendingReview
		} else {
			row.Status = StatusDosageNormal
		}

		// 5. 条件原子扣减批次库存（对齐浮点容差 1e-9）。
		newStock := httputil.Round4(batch.StockTon - consumeTon)
		if newStock < 0 {
			newStock = 0
		}
		newBatchStatus := StatusBatchQualified
		if newStock == 0 {
			newBatchStatus = StatusBatchDepleted
		}
		res := httputil.ApplyPlantScope(tx.Model(&ChemBatch{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status = ? AND stock_ton + 1e-9 >= ?", batch.ID, row.PlantID, StatusBatchQualified, consumeTon).
			Updates(map[string]any{
				"stock_ton": newStock,
				"status":    newBatchStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("药剂批次库存不足或状态已变化")
		}

		if err := tx.Create(row).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return requestError{code: http.StatusConflict, message: "投加单号已存在"}
			}
			return err
		}

		// 6. 同步更新当月考核汇总数据。
		totalTon, avgDev, openAlerts, err := calcMonthSummary(tx, row.PlantID, row.PeriodMonth)
		if err != nil {
			return err
		}
		if err := tx.Model(&ChemMonthAudit{}).
			Where("id = ? AND plant_id = ? AND status = ?", audit.ID, row.PlantID, StatusAuditDraft).
			Updates(map[string]any{
				"total_ton":         totalTon,
				"avg_deviation_pct": avgDev,
				"open_alert_count":  openAlerts,
			}).Error; err != nil {
			return err
		}
		return nil
	})
}

// reviewDosage 超耗异常归因异人复核。
func reviewDosage(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, note string) (*ChemDosage, error) {
	if db == nil || id == 0 {
		return nil, invalid("投加记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	note = strings.TrimSpace(note)
	if reviewer == "" {
		return nil, invalid("无法识别当前复核人")
	}
	if note == "" {
		return nil, invalid("请填写超耗异常归因说明")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var updated ChemDosage
	err := db.Transaction(func(tx *gorm.DB) error {
		var row ChemDosage
		if err := httputil.ApplyPlantScope(tx.Model(&ChemDosage{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != StatusDosagePendingReview {
			return invalid("仅超耗待复核记录支持归因复核")
		}
		if sameActor(actorID, row.OperatorUserID, reviewer, row.Operator) {
			return invalid("复核人与投加操作人必须为不同人员")
		}

		// 若对应月报已存在且已锁定，禁止再变更历史记录。
		var audit ChemMonthAudit
		aErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			First(&audit).Error
		if aErr == nil && audit.Status == StatusAuditLocked {
			return invalid("该月度单耗考核已锁定，禁止修改投加复核状态")
		} else if aErr != nil && !errors.Is(aErr, gorm.ErrRecordNotFound) {
			return aErr
		}

		res := httputil.ApplyPlantScope(tx.Model(&ChemDosage{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, StatusDosagePendingReview).
			Updates(map[string]any{
				"status":           StatusDosageReviewed,
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"review_note":      note,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("投加记录状态已变化")
		}

		if aErr == nil {
			totalTon, avgDev, openAlerts, err := calcMonthSummary(tx, row.PlantID, row.PeriodMonth)
			if err != nil {
				return err
			}
			if err := tx.Model(&ChemMonthAudit{}).
				Where("id = ? AND plant_id = ? AND status = ?", audit.ID, row.PlantID, StatusAuditDraft).
				Updates(map[string]any{
					"total_ton":         totalTon,
					"avg_deviation_pct": avgDev,
					"open_alert_count":  openAlerts,
				}).Error; err != nil {
				return err
			}
		}

		return httputil.ApplyPlantScope(tx.Model(&ChemDosage{}), "plant_id", plantIDs).First(&updated, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// createOrRefreshAudit 生成或刷新厂站月度单耗考核草稿。
func createOrRefreshAudit(db *gorm.DB, plantID uint, periodMonth, creator string, creatorID uint) (*ChemMonthAudit, error) {
	if db == nil || plantID == 0 {
		return nil, invalid("厂站编号无效")
	}
	periodMonth = strings.TrimSpace(periodMonth)
	creator = strings.TrimSpace(creator)
	if !validPeriodMonth(periodMonth) {
		return nil, invalid("考核月份格式须为 YYYY-MM")
	}
	if creator == "" {
		return nil, invalid("无法识别当前月报创建人")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var result ChemMonthAudit
	err := db.Transaction(func(tx *gorm.DB) error {
		audit, err := lockOrInitMonthAudit(tx, plantID, periodMonth, creator, creatorID)
		if err != nil {
			return err
		}
		if audit.Status == StatusAuditLocked {
			return invalid("该月度单耗考核已锁定，禁止重复发起或修改")
		}
		totalTon, avgDev, openAlerts, err := calcMonthSummary(tx, plantID, periodMonth)
		if err != nil {
			return err
		}
		upd := map[string]any{
			"total_ton":         totalTon,
			"avg_deviation_pct": avgDev,
			"open_alert_count":  openAlerts,
		}
		if strings.TrimSpace(audit.Creator) == "" && audit.CreatorUserID == 0 {
			upd["creator"] = creator
			upd["creator_user_id"] = creatorID
		}
		res := tx.Model(&ChemMonthAudit{}).
			Where("id = ? AND plant_id = ? AND status = ?", audit.ID, plantID, StatusAuditDraft).
			Updates(upd)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("月度考核状态冲突")
		}
		return tx.First(&result, audit.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// lockAudit 异人双签定稿锁定月度单耗考核；若当月仍存在超耗待复核记录则拒绝锁定。
func lockAudit(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint, at time.Time) (*ChemMonthAudit, error) {
	if db == nil || id == 0 {
		return nil, invalid("月度考核记录编号无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return nil, invalid("无法识别当前定稿审批人")
	}
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return nil, invalid("定稿时间不得晚于当前时间")
	}

	writeMu.Lock()
	defer writeMu.Unlock()

	var locked ChemMonthAudit
	err := db.Transaction(func(tx *gorm.DB) error {
		var audit ChemMonthAudit
		if err := httputil.ApplyPlantScope(tx.Model(&ChemMonthAudit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&audit, id).Error; err != nil {
			return err
		}
		if audit.Status != StatusAuditDraft {
			return invalid("该月度单耗考核已锁定")
		}
		if sameActor(actorID, audit.CreatorUserID, approver, audit.Creator) {
			return invalid("定稿审批人与月报创建人必须为不同人员")
		}

		totalTon, avgDev, openAlerts, err := calcMonthSummary(tx, audit.PlantID, audit.PeriodMonth)
		if err != nil {
			return err
		}
		if openAlerts > 0 {
			return invalid("当月仍存在未复核的超耗告警记录，禁止定稿锁定")
		}

		res := httputil.ApplyPlantScope(tx.Model(&ChemMonthAudit{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", id, audit.PlantID, StatusAuditDraft).
			Updates(map[string]any{
				"total_ton":         totalTon,
				"avg_deviation_pct": avgDev,
				"open_alert_count":  0,
				"approver":          approver,
				"approver_user_id":  actorID,
				"status":            StatusAuditLocked,
				"locked_at":         at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("月度单耗考核状态已变化")
		}
		return httputil.ApplyPlantScope(tx.Model(&ChemMonthAudit{}), "plant_id", plantIDs).First(&locked, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &locked, nil
}
