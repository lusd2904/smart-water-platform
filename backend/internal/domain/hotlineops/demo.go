package hotlineops

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	var plants []model.Plant
	if e := db.Order("id").Limit(2).Find(&plants).Error; e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			n := i + 1
			ticket := HotlineTicket{PlantID: p.ID, TicketNo: "HL-74-" + time.Now().Format("200601") + "-" + string(rune('A'+i)), Channel: "12345", IssueType: "水压异常", CallerDesc: "居民反馈供水服务事项", Status: "已办结"}
			due := time.Now().Add(-2 * time.Hour)
			resolved := time.Now().Add(-time.Hour)
			ticket.DueAt = &due
			ticket.ResolvedAt = &resolved
			var cur HotlineTicket
			if e := tx.Unscoped().Where("plant_id = ? AND ticket_no = ?", p.ID, ticket.TicketNo).Attrs(ticket).FirstOrCreate(&cur).Error; e != nil {
				return e
			}
			d := TicketDispatch{PlantID: p.ID, TicketID: cur.ID, DispatchNo: "HL-D-74-" + string(rune('A'+i)), TeamName: "客服处置组", Dispatcher: "受理员", DispatcherUserID: uint(740 + n), Resolver: "班组长", ResolverUserID: uint(750 + n), Status: "已办结", DispatchedAt: &resolved, FinishedAt: &resolved}
			var dr TicketDispatch
			if e := tx.Unscoped().Where("plant_id = ? AND dispatch_no = ?", p.ID, d.DispatchNo).Attrs(d).FirstOrCreate(&dr).Error; e != nil {
				return e
			}
			cb := CitizenCallback{PlantID: p.ID, TicketID: cur.ID, CallbackNo: "HL-CB-74-" + string(rune('A'+i)), Satisfaction: "满意", Comment: "回访记录", Caller: "回访员", CallerUserID: uint(760 + n), Reviewer: "质检员", ReviewerUserID: uint(770 + n), Status: "已归档", CalledAt: &resolved, ArchivedAt: &resolved}
			var cr CitizenCallback
			if e := tx.Unscoped().Where("plant_id = ? AND callback_no = ?", p.ID, cb.CallbackNo).Attrs(cb).FirstOrCreate(&cr).Error; e != nil {
				return e
			}
			ev := SlaEval{PlantID: p.ID, PeriodMonth: time.Now().Format("2006-01"), TotalCount: 1, OnTimeCount: 1, OnTimeRatePct: 100, SatisfiedRatePct: 100, ReworkRatePct: 0, Calculator: "客服核算员", CalculatorUserID: uint(780 + n), Reviewer: "客服主管", ReviewerUserID: uint(790 + n), Status: "已定稿", ReviewedAt: &resolved}
			var er SlaEval
			if e := tx.Unscoped().Where("plant_id = ? AND period_month = ?", p.ID, ev.PeriodMonth).Attrs(ev).FirstOrCreate(&er).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
