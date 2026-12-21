package hotlineops

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}

var writeMu sync.Mutex
var slaByType = map[string]int{"爆管漏水": 4, "水质异味": 8, "水压异常": 12, "账单咨询": 24}

func slaHours(issue string) (int, bool) { h, ok := slaByType[strings.TrimSpace(issue)]; return h, ok }
func validChannel(s string) bool        { return s == "96xxx" || s == "12345" }
func validTime(t *time.Time, now time.Time) error {
	if t != nil && !t.IsZero() && t.After(now.Add(time.Minute)) {
		return invalid("时间不得晚于当前时间")
	}
	return nil
}
func createTicket(db *gorm.DB, row *HotlineTicket) error {
	if db == nil || row == nil {
		return errors.New("参数不能为空")
	}
	if row.PlantID == 0 || strings.TrimSpace(row.TicketNo) == "" || !validChannel(row.Channel) {
		return invalid("热线工单参数无效")
	}
	h, ok := slaHours(row.IssueType)
	if !ok {
		return invalid("工单类型无效")
	}
	now := time.Now()
	row.ID = 0
	row.CreatedAt = time.Time{}
	row.UpdatedAt = time.Time{}
	row.SlaHours = h
	row.Status = "待派单"
	row.ResolvedAt = nil
	due := now.Add(time.Duration(h) * time.Hour)
	row.DueAt = &due
	return db.Create(row).Error
}
func createDispatch(db *gorm.DB, row *TicketDispatch) error {
	if db == nil || row == nil {
		return errors.New("参数不能为空")
	}
	if row.PlantID == 0 || row.TicketID == 0 || strings.TrimSpace(row.DispatchNo) == "" || strings.TrimSpace(row.TeamName) == "" {
		return invalid("派单参数无效")
	}
	now := time.Now()
	if err := validTime(row.DispatchedAt, now); err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var t HotlineTicket
		if err := httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, "id = ? AND plant_id = ?", row.TicketID, row.PlantID).Error; err != nil {
			return err
		}
		if t.Status != "待派单" && t.Status != "处理中" {
			return invalid("工单当前状态不可派单")
		}
		var n int64
		if err := httputil.ApplyPlantScope(tx.Model(&TicketDispatch{}), "plant_id", []uint{row.PlantID}).Where("ticket_id = ? AND status = ?", row.TicketID, "处理中").Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return invalid("该工单已有处理中派单")
		}
		row.ID = 0
		row.CreatedAt = time.Time{}
		row.UpdatedAt = time.Time{}
		row.Escalated = false
		row.Resolver = ""
		row.ResolverUserID = 0
		row.ResultNote = ""
		row.FinishedAt = nil
		row.Status = "处理中"
		row.DispatchedAt = &now
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		res := httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ? AND status IN ?", row.TicketID, row.PlantID, []string{"待派单", "处理中"}).Update("status", "处理中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工单状态已变化")
		}
		return nil
	})
}
func finishDispatch(db *gorm.DB, id uint, plantIDs []uint, resolver string, resolverID uint, note string) error {
	if id == 0 || len(plantIDs) == 0 || strings.TrimSpace(resolver) == "" {
		return invalid("结单参数无效")
	}
	now := time.Now()
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var d TicketDispatch
		if err := httputil.ApplyPlantScope(tx.Model(&TicketDispatch{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, id).Error; err != nil {
			return err
		}
		if d.Status != "处理中" {
			return invalid("派单已结单或状态已变化")
		}
		if sameActor(resolverID, d.DispatcherUserID, resolver, d.Dispatcher) {
			return invalid("结单人必须与派单人不同")
		}
		res := httputil.ApplyPlantScope(tx.Model(&TicketDispatch{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, d.PlantID, "处理中").Updates(map[string]any{"resolver": resolver, "resolver_user_id": resolverID, "result_note": note, "status": "已办结", "finished_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("派单状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", d.TicketID, d.PlantID, "处理中").Updates(map[string]any{"status": "已办结", "resolved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工单状态已变化，无法结单")
		}
		return nil
	})
}
func createCallback(db *gorm.DB, row *CitizenCallback) error {
	if db == nil || row == nil {
		return errors.New("参数不能为空")
	}
	if row.PlantID == 0 || row.TicketID == 0 || strings.TrimSpace(row.CallbackNo) == "" {
		return invalid("回访参数无效")
	}
	if row.Satisfaction != "满意" && row.Satisfaction != "基本满意" && row.Satisfaction != "不满意" {
		return invalid("满意度无效")
	}
	now := time.Now()
	if err := validTime(row.CalledAt, now); err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var t HotlineTicket
		if err := httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, "id = ? AND plant_id = ?", row.TicketID, row.PlantID).Error; err != nil {
			return err
		}
		if t.Status != "已办结" {
			return invalid("仅已办结工单可回访")
		}
		row.ID = 0
		row.CreatedAt = time.Time{}
		row.UpdatedAt = time.Time{}
		row.Reviewer = ""
		row.ReviewerUserID = 0
		row.ArchivedAt = nil
		row.CalledAt = &now
		if row.Satisfaction == "不满意" {
			row.Status = "已打回"
			if err := tx.Create(row).Error; err != nil {
				return err
			}
			res := httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", []uint{row.PlantID}).Where("id = ? AND plant_id = ? AND status = ?", row.TicketID, row.PlantID, "已办结").Updates(map[string]any{"status": "处理中", "resolved_at": nil})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("工单状态已变化")
			}
			d := TicketDispatch{PlantID: row.PlantID, TicketID: row.TicketID, DispatchNo: fmt.Sprintf("RW-%d-%d", row.TicketID, now.UnixNano()), TeamName: "返工督办", Escalated: true, Dispatcher: row.Caller, DispatcherUserID: row.CallerUserID, Status: "处理中", DispatchedAt: &now}
			return tx.Create(&d).Error
		}
		row.Status = "待复核"
		return tx.Create(row).Error
	})
}
func reviewCallback(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint) error {
	if id == 0 || len(plantIDs) == 0 || strings.TrimSpace(reviewer) == "" {
		return invalid("复核参数无效")
	}
	now := time.Now()
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var c CitizenCallback
		if err := httputil.ApplyPlantScope(tx.Model(&CitizenCallback{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, id).Error; err != nil {
			return err
		}
		if c.Status != "待复核" {
			return invalid("回访已处理")
		}
		if sameActor(reviewerID, c.CallerUserID, reviewer, c.Caller) {
			return invalid("复核人与回访人必须不同")
		}
		res := httputil.ApplyPlantScope(tx.Model(&CitizenCallback{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, c.PlantID, "待复核").Updates(map[string]any{"reviewer": reviewer, "reviewer_user_id": reviewerID, "status": "已归档", "archived_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("回访状态已变化")
		}
		res = httputil.ApplyPlantScope(tx.Model(&HotlineTicket{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", c.TicketID, c.PlantID, "已办结").Update("status", "已归档")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("工单状态已变化，无法归档")
		}
		return nil
	})
}
func periodBounds(month string) (time.Time, time.Time, error) {
	start, e := time.ParseInLocation("2006-01", month, time.Local)
	if e != nil {
		return time.Time{}, time.Time{}, invalid("月份格式应为 YYYY-MM")
	}
	return start, start.AddDate(0, 1, 0), nil
}
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func calculateSLA(db *gorm.DB, plantID uint, month string) (SlaEval, error) {
	start, end, e := periodBounds(month)
	if e != nil {
		return SlaEval{}, e
	}
	if plantID == 0 {
		return SlaEval{}, invalid("厂站无效")
	}
	var total, ontime int64
	q := db.Model(&HotlineTicket{}).Where("plant_id = ? AND created_at >= ? AND created_at < ?", plantID, start, end)
	if e = q.Session(&gorm.Session{}).Count(&total).Error; e != nil {
		return SlaEval{}, e
	}
	if e = q.Session(&gorm.Session{}).Where("resolved_at IS NOT NULL AND due_at IS NOT NULL AND resolved_at <= due_at").Count(&ontime).Error; e != nil {
		return SlaEval{}, e
	}
	var cb, sat, rw int64
	cq := db.Model(&CitizenCallback{}).Where("plant_id = ? AND called_at >= ? AND called_at < ?", plantID, start, end)
	if e = cq.Session(&gorm.Session{}).Count(&cb).Error; e != nil {
		return SlaEval{}, e
	}
	if e = cq.Session(&gorm.Session{}).Where("satisfaction IN ?", []string{"满意", "基本满意"}).Count(&sat).Error; e != nil {
		return SlaEval{}, e
	}
	if e = cq.Session(&gorm.Session{}).Where("satisfaction = ?", "不满意").Count(&rw).Error; e != nil {
		return SlaEval{}, e
	}
	den := func(v int64) int64 {
		if v < 1 {
			return 1
		}
		return v
	}
	return SlaEval{PlantID: plantID, PeriodMonth: month, TotalCount: int(total), OnTimeCount: int(ontime), OnTimeRatePct: round2(float64(ontime) * 100 / float64(den(total))), SatisfiedRatePct: round2(float64(sat) * 100 / float64(den(cb))), ReworkRatePct: round2(float64(rw) * 100 / float64(den(cb))), Status: "待复核"}, nil
}
func createSlaEval(db *gorm.DB, row *SlaEval) error {
	if db == nil || row == nil {
		return errors.New("参数不能为空")
	}
	if strings.TrimSpace(row.Calculator) == "" {
		return invalid("无法识别考核计算人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		calc, e := calculateSLA(tx, row.PlantID, row.PeriodMonth)
		if e != nil {
			return e
		}
		var old SlaEval
		e = httputil.ApplyPlantScope(tx.Model(&SlaEval{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND period_month = ?", row.PlantID, row.PeriodMonth).
			First(&old).Error
		if e == nil && old.Status == "已定稿" {
			return invalid("已定稿考核不可修改")
		}
		if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		calc.ID = old.ID
		calc.Calculator = row.Calculator
		calc.CalculatorUserID = row.CalculatorUserID
		*row = calc
		if old.ID > 0 {
			res := httputil.ApplyPlantScope(tx.Model(&SlaEval{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status <> ?", old.ID, row.PlantID, "已定稿").
				Updates(map[string]any{
					"total_count":        calc.TotalCount,
					"on_time_count":      calc.OnTimeCount,
					"on_time_rate_pct":   calc.OnTimeRatePct,
					"satisfied_rate_pct": calc.SatisfiedRatePct,
					"rework_rate_pct":    calc.ReworkRatePct,
					"calculator":         calc.Calculator,
					"calculator_user_id": calc.CalculatorUserID,
					"status":             "待复核",
					"reviewer":           "",
					"reviewer_user_id":   0,
					"reviewed_at":        nil,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return invalid("考核状态已变化，无法覆盖")
			}
			return nil
		}
		return tx.Create(row).Error
	})
}
func finalizeSlaEval(db *gorm.DB, id uint, plantIDs []uint, reviewer string, reviewerID uint) error {
	if id == 0 || len(plantIDs) == 0 || strings.TrimSpace(reviewer) == "" {
		return invalid("定稿参数无效")
	}
	now := time.Now()
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var s SlaEval
		if err := httputil.ApplyPlantScope(tx.Model(&SlaEval{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; err != nil {
			return err
		}
		if s.Status != "待复核" {
			return invalid("考核已定稿")
		}
		if sameActor(reviewerID, s.CalculatorUserID, reviewer, s.Calculator) {
			return invalid("复核人与计算人必须不同")
		}
		res := httputil.ApplyPlantScope(tx.Model(&SlaEval{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, s.PlantID, "待复核").Updates(map[string]any{"reviewer": reviewer, "reviewer_user_id": reviewerID, "status": "已定稿", "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("考核状态已变化")
		}
		return nil
	})
}
