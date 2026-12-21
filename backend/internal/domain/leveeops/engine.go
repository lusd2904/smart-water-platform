package leveeops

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

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{http.StatusBadRequest, s} }
func forbidden(s string) error       { return requestError{http.StatusForbidden, s} }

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

const (
	secNormal = "正常"
	secRed    = "红色预警"
	secRescue = "抢险中"

	hzDealing = "处置中"
	hzPending = "待复核销警"
	hzClosed  = "已销警"

	maxNoLen = 56
)

// 进程内互斥仅用于削峰（降低 SQLite 等单写库的锁冲突），正确性由事务 + 条件更新保证。
var writeMu sync.Mutex

func sameActor(id, other uint, name, otherName string) bool {
	n1, n2 := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return (id > 0 && other > 0 && id == other) || (n1 != "" && n2 != "" && strings.EqualFold(n1, n2))
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func plantQuery(db *gorm.DB, model any, ids []uint) *gorm.DB {
	return httputil.ApplyPlantScope(db.Model(model), "plant_id", ids)
}
func clauseLock() clause.Expression { return clause.Locking{Strength: "UPDATE"} }

func inSet(v string, set ...string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- 堤段台账

func createSection(db *gorm.DB, row *LeveeSection) error {
	row.SectionCode = strings.TrimSpace(row.SectionCode)
	row.RiverName = strings.TrimSpace(row.RiverName)
	row.StakeRange = strings.TrimSpace(row.StakeRange)
	if row.PlantID == 0 || row.SectionCode == "" || len(row.SectionCode) > maxNoLen || row.RiverName == "" || row.StakeRange == "" {
		return invalid("堤段信息无效")
	}
	if !inSet(row.RiskLevel, "一般", "重点", "极高") {
		return invalid("险段等级无效")
	}
	if !finite(row.CrestElevM) || !finite(row.WarnLevelM) || row.CrestElevM <= 0 || row.WarnLevelM <= 0 || row.WarnLevelM > row.CrestElevM {
		return invalid("堤顶高程与警戒水位无效（警戒水位须大于 0 且不高于堤顶高程）")
	}
	row.Status = secNormal
	return db.Create(row).Error
}

// ---------------------------------------------------------------- 巡堤查险

// severityOf 按险情类型与水位推定告警等级。
func severityOf(defect string, level float64, s LeveeSection) string {
	switch {
	case defect == "漫溢" || level >= s.CrestElevM:
		return "红警"
	case defect == "管涌" || defect == "滑坡":
		if level >= s.WarnLevelM {
			return "红警"
		}
		return "橙警"
	case defect == "渗漏":
		if level >= s.WarnLevelM {
			return "橙警"
		}
		return "黄警"
	default:
		return "橙警"
	}
}

func defaultMeasure(defect string) string {
	switch defect {
	case "渗漏":
		return "前堤截渗、背水坡导渗反滤，加密巡查频次"
	case "管涌":
		return "围井反滤导渗压盖，禁止抽排扰动，专人看守"
	case "滑坡":
		return "削坡减载、坡脚压重固脚，设置警戒并转移险区人员"
	case "漫溢":
		return "抢筑子堰、加高土袋围堰，启动联合抢险预案"
	default:
		return "水位超警戒，加密巡堤并上报防汛指挥部"
	}
}

// createPatrol 事务内创建巡查记录；命中告警条件时同步置红警、堤段红色预警并生成处置中险情单。
func createPatrol(db *gorm.DB, row *LeveePatrol) (*LeveeHazard, error) {
	row.PatrolNo = strings.TrimSpace(row.PatrolNo)
	row.Patroller = strings.TrimSpace(row.Patroller)
	if row.PlantID == 0 || row.SectionID == 0 || row.PatrolNo == "" || len(row.PatrolNo) > maxNoLen {
		return nil, invalid("巡查记录信息无效")
	}
	if row.Patroller == "" || row.PatrollerUserID == 0 {
		return nil, invalid("无法识别巡查人")
	}
	if !inSet(row.DefectType, "无异常", "渗漏", "管涌", "滑坡", "漫溢") {
		return nil, invalid("险情类型无效")
	}
	if !finite(row.WaterLevelM) || row.WaterLevelM < 0 || row.WaterLevelM > 10000 {
		return nil, invalid("水位数值无效")
	}
	now := time.Now()
	if row.PatrolledAt == nil {
		row.PatrolledAt = &now
	} else if row.PatrolledAt.IsZero() || row.PatrolledAt.After(now.Add(time.Minute)) {
		return nil, invalid("巡查时间不得晚于当前时间")
	}
	row.AlertTriggered = false
	writeMu.Lock()
	defer writeMu.Unlock()
	var hazard *LeveeHazard
	err := db.Transaction(func(tx *gorm.DB) error {
		var sec LeveeSection
		// 先锁堤段，与销警事务串行，避免销警时漏看新生险情。
		if e := tx.Clauses(clauseLock()).Where("id = ? AND plant_id = ?", row.SectionID, row.PlantID).First(&sec).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return invalid("堤段不存在或不属于该厂站")
			}
			return e
		}
		alert := row.DefectType != "无异常" || row.WaterLevelM >= sec.WarnLevelM
		row.AlertTriggered = alert
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if !alert {
			return nil
		}
		hz := &LeveeHazard{
			PlantID: row.PlantID, SectionID: sec.ID, PatrolID: row.ID,
			HazardNo: "HZ-" + row.PatrolNo, DefectType: row.DefectType,
			Severity: severityOf(row.DefectType, row.WaterLevelM, sec), MeasureDesc: defaultMeasure(row.DefectType),
			Creator: row.Patroller, CreatorUserID: row.PatrollerUserID, Status: hzDealing,
		}
		if e := tx.Create(hz).Error; e != nil {
			return e
		}
		if sec.Status != secRescue {
			if e := tx.Model(&LeveeSection{}).Where("id = ? AND plant_id = ?", sec.ID, sec.PlantID).Update("status", secRed).Error; e != nil {
				return e
			}
		}
		hazard = hz
		return nil
	})
	if err != nil {
		row.AlertTriggered = false
		return nil, err
	}
	return hazard, nil
}

// ---------------------------------------------------------------- 险情闭环

func submitHazard(db *gorm.DB, id uint, ids []uint, submitter string, submitterID uint, measure string) error {
	if len(ids) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	submitter = strings.TrimSpace(submitter)
	if submitter == "" || submitterID == 0 {
		return invalid("无法识别处置提交人")
	}
	measure = strings.TrimSpace(measure)
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row LeveeHazard
		if e := plantQuery(tx, &LeveeHazard{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != hzDealing {
			return invalid("险情单状态已变化")
		}
		upd := map[string]any{
			"status":            hzPending,
			"submitter":         submitter,
			"submitter_user_id": submitterID,
			"submitted_at":      time.Now(),
		}
		if measure != "" {
			upd["measure_desc"] = measure
		}
		res := plantQuery(tx, &LeveeHazard{}, ids).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, hzDealing).Updates(upd)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("险情单状态已变化，请刷新后重试")
		}
		return nil
	})
}

// closeHazard 异人复核销警；仅当堤段再无未销警险情时才恢复正常。
func closeHazard(db *gorm.DB, id uint, ids []uint, reviewer string, reviewerID uint) error {
	if len(ids) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" || reviewerID == 0 {
		return invalid("无法识别复核人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row LeveeHazard
		if e := plantQuery(tx, &LeveeHazard{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != hzPending {
			return invalid("险情单未处于待复核销警状态")
		}
		if sameActor(reviewerID, row.CreatorUserID, reviewer, row.Creator) {
			return invalid("销警复核人必须与险情创建人不同")
		}
		if sameActor(reviewerID, row.SubmitterUserID, reviewer, row.Submitter) {
			return invalid("销警复核人必须与处置提交人不同")
		}
		var sec LeveeSection
		if e := tx.Clauses(clauseLock()).Where("id = ? AND plant_id = ?", row.SectionID, row.PlantID).First(&sec).Error; e != nil {
			return e
		}
		res := plantQuery(tx, &LeveeHazard{}, ids).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, hzPending).
			Updates(map[string]any{"status": hzClosed, "reviewer": reviewer, "reviewer_user_id": reviewerID, "closed_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("险情单状态已变化，请刷新后重试")
		}
		var open int64
		if e := tx.Model(&LeveeHazard{}).Where("plant_id = ? AND section_id = ? AND id <> ? AND status <> ?", row.PlantID, row.SectionID, id, hzClosed).Count(&open).Error; e != nil {
			return e
		}
		if open == 0 {
			return tx.Model(&LeveeSection{}).Where("id = ? AND plant_id = ?", sec.ID, sec.PlantID).Update("status", secNormal).Error
		}
		return nil
	})
}

// ---------------------------------------------------------------- 防汛物料

func materialStatus(stock, minReserve float64) string {
	switch {
	case stock <= 0 || stock < minReserve/2:
		return "告急"
	case stock < minReserve:
		return "紧缺"
	default:
		return "充足"
	}
}

func createMaterial(db *gorm.DB, row *FloodMaterial, operator string) error {
	row.ItemCode = strings.TrimSpace(row.ItemCode)
	row.ItemName = strings.TrimSpace(row.ItemName)
	row.Unit = strings.TrimSpace(row.Unit)
	if row.PlantID == 0 || row.ItemCode == "" || len(row.ItemCode) > maxNoLen || row.ItemName == "" || row.Unit == "" {
		return invalid("物料信息无效")
	}
	if !finite(row.StockQty) || !finite(row.MinReserveQty) || row.StockQty < 0 || row.MinReserveQty < 0 || row.StockQty > 1e9 || row.MinReserveQty > 1e9 {
		return invalid("库存数量无效")
	}
	row.StockQty = httputil.Round4(row.StockQty)
	row.MinReserveQty = httputil.Round4(row.MinReserveQty)
	row.LastDispatchNo = ""
	row.UpdatedBy = strings.TrimSpace(operator)
	row.Status = materialStatus(row.StockQty, row.MinReserveQty)
	return db.Create(row).Error
}

func validQty(q float64) bool { return finite(q) && q > 0 && q <= 1e9 }

// dispatchMaterial 条件更新原子扣减库存，防超发与浮点残留：库存不足时 RowsAffected == 0。
func dispatchMaterial(db *gorm.DB, id uint, ids []uint, qty float64, dispatchNo, operator string) error {
	if len(ids) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	dispatchNo = strings.TrimSpace(dispatchNo)
	operator = strings.TrimSpace(operator)
	if !validQty(qty) {
		return invalid("调运数量、调运单号或经办人无效")
	}
	qty = httputil.Round4(qty)
	if !validQty(qty) || dispatchNo == "" || len(dispatchNo) > maxNoLen || operator == "" {
		return invalid("调运数量、调运单号或经办人无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row FloodMaterial
		if e := plantQuery(tx, &FloodMaterial{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.StockQty+1e-9 < qty {
			return invalid("库存不足，禁止超发调运")
		}
		newStock := httputil.Round4(row.StockQty - qty)
		if newStock < 0 {
			newStock = 0
		}
		newStatus := materialStatus(newStock, row.MinReserveQty)
		res := plantQuery(tx, &FloodMaterial{}, ids).
			Where("id = ? AND plant_id = ? AND stock_qty + 1e-9 >= ?", id, row.PlantID, qty).
			Updates(map[string]any{
				"stock_qty":        newStock,
				"status":           newStatus,
				"last_dispatch_no": dispatchNo,
				"updated_by":       operator,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("库存不足，禁止超发调运")
		}
		return nil
	})
}

func restockMaterial(db *gorm.DB, id uint, ids []uint, qty float64, operator string) error {
	if len(ids) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	operator = strings.TrimSpace(operator)
	if !validQty(qty) {
		return invalid("补库数量或经办人无效")
	}
	qty = httputil.Round4(qty)
	if !validQty(qty) || operator == "" {
		return invalid("补库数量或经办人无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row FloodMaterial
		if e := plantQuery(tx, &FloodMaterial{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		newStock := httputil.Round4(row.StockQty + qty)
		if !finite(newStock) || newStock > 1e9 {
			return invalid("补库后库存超出上限")
		}
		newStatus := materialStatus(newStock, row.MinReserveQty)
		res := plantQuery(tx, &FloodMaterial{}, ids).Where("id = ? AND plant_id = ?", id, row.PlantID).
			Updates(map[string]any{"stock_qty": newStock, "status": newStatus, "updated_by": operator})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("物料状态已变化，请刷新后重试")
		}
		return nil
	})
}
