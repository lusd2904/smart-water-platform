package shiftdispatch

import (
	"errors"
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
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func validTime(t *time.Time, now time.Time) bool {
	return t == nil || (!t.IsZero() && !t.After(now.Add(time.Minute)))
}
func plantQuery(db *gorm.DB, model any, ids []uint) *gorm.DB {
	return httputil.ApplyPlantScope(db.Model(model), "plant_id", ids)
}
func clauseLock() clause.Expression { return clause.Locking{Strength: "UPDATE"} }

func hasOpenRed(tx *gorm.DB, plant uint) (bool, error) {
	var rows []DutyEscalation
	e := plantQuery(tx, &DutyEscalation{}, []uint{plant}).
		Clauses(clauseLock()).
		Select("id").
		Where("plant_id = ? AND level = ? AND status = ?", plant, "红牌", "督办中").
		Find(&rows).Error
	return len(rows) > 0, e
}
func createHandover(db *gorm.DB, row *ShiftHandover) error {
	if row.PlantID == 0 || strings.TrimSpace(row.HandoverNo) == "" || strings.TrimSpace(row.HandoverBy) == "" || row.HandoverUserID == 0 || (row.ShiftCode != "早班" && row.ShiftCode != "中班" && row.ShiftCode != "夜班") {
		return invalid("交接班信息无效")
	}
	if row.OpenRedFlags != 0 {
		return invalid("存在未处置红牌，禁止发起交接班")
	}
	now := time.Now()
	if !validTime(row.HandoverAt, now) {
		return invalid("交班时间不得晚于当前时间")
	}
	row.HandoverAt = &now
	row.Status = "待接班"
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		red, e := hasOpenRed(tx, row.PlantID)
		if e != nil {
			return e
		}
		if red {
			return invalid("存在未销号红牌督办，禁止交接班")
		}
		return tx.Create(row).Error
	})
}
func receiveHandover(db *gorm.DB, id uint, plantIDs []uint, receiver string, actorID uint) error {
	if strings.TrimSpace(receiver) == "" || actorID == 0 {
		return invalid("无法识别接班人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row ShiftHandover
		if e := plantQuery(tx, &ShiftHandover{}, plantIDs).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待接班" {
			return invalid("交接班状态已变化")
		}
		if sameActor(actorID, row.HandoverUserID, receiver, row.HandoverBy) {
			return invalid("接班人必须与交班人不同")
		}
		red, e := hasOpenRed(tx, row.PlantID)
		if e != nil {
			return e
		}
		if row.OpenRedFlags != 0 || red {
			return invalid("存在未处置红牌，禁止确认交接")
		}
		now := time.Now()
		res := plantQuery(tx, &ShiftHandover{}, plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待接班").Updates(map[string]any{"receiver": receiver, "receiver_user_id": actorID, "status": "已交接", "received_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("交接班状态已变化，请刷新后重试")
		}
		return nil
	})
}
func createBulletin(db *gorm.DB, row *EventBulletin) error {
	now := time.Now()
	if row.PlantID == 0 || strings.TrimSpace(row.BulletinNo) == "" || strings.TrimSpace(row.Title) == "" || row.OccurredAt == nil || !validTime(row.OccurredAt, now) {
		return invalid("快报信息无效或发生时间晚于当前时间")
	}
	if row.OccurredAt.After(now) {
		return invalid("事件发生时间不得晚于当前时间")
	}
	if row.Stage != "初报" && row.Stage != "续报" && row.Stage != "终报" {
		return invalid("快报阶段无效")
	}
	if row.Severity != "一般" && row.Severity != "较大" && row.Severity != "重大" {
		return invalid("事件等级无效")
	}
	row.ReportedAt = &now
	row.Overdue = now.Sub(*row.OccurredAt) > time.Hour
	return db.Create(row).Error
}
func createDirective(db *gorm.DB, row *DispatchDirective) error {
	if row.PlantID == 0 || strings.TrimSpace(row.DirectiveNo) == "" || strings.TrimSpace(row.TargetUnit) == "" || strings.TrimSpace(row.Content) == "" || strings.TrimSpace(row.Issuer) == "" || row.IssuerUserID == 0 {
		return invalid("调度指令信息无效")
	}
	row.Status = "待签收"
	return db.Create(row).Error
}
func acceptDirective(db *gorm.DB, id uint, ids []uint, name string, uid uint) error {
	name = strings.TrimSpace(name)
	if name == "" || uid == 0 {
		return invalid("无法识别签收人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row DispatchDirective
		if e := plantQuery(tx, &DispatchDirective{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待签收" {
			return invalid("指令状态已变化")
		}
		if sameActor(uid, row.IssuerUserID, name, row.Issuer) {
			return invalid("签收人与下达人必须不同")
		}
		now := time.Now()
		r := plantQuery(tx, &DispatchDirective{}, ids).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待签收").Updates(map[string]any{"acceptor": name, "acceptor_user_id": uid, "accepted_at": now, "status": "执行中"})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("指令状态已变化，请刷新后重试")
		}
		return nil
	})
}
func finishDirective(db *gorm.DB, id uint, ids []uint, name string, uid uint) error {
	name = strings.TrimSpace(name)
	if name == "" || uid == 0 {
		return invalid("无法识别执行人")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row DispatchDirective
		if e := plantQuery(tx, &DispatchDirective{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "执行中" {
			return invalid("指令状态已变化")
		}
		if sameActor(uid, row.IssuerUserID, name, row.Issuer) {
			return invalid("执行核销人与下达人必须不同")
		}
		now := time.Now()
		r := plantQuery(tx, &DispatchDirective{}, ids).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "执行中").Updates(map[string]any{"executor": name, "executor_user_id": uid, "finished_at": now, "status": "已完成"})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("指令状态已变化，请刷新后重试")
		}
		return nil
	})
}
func createEscalation(db *gorm.DB, row *DutyEscalation) error {
	row.EscalationNo = strings.TrimSpace(row.EscalationNo)
	row.Reason = strings.TrimSpace(row.Reason)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.EscalationNo == "" || row.Reason == "" || row.Creator == "" || row.CreatorUserID == 0 || (row.Level != "黄牌" && row.Level != "红牌") {
		return invalid("督办信息无效")
	}
	row.Status = "督办中"
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if row.DirectiveID > 0 {
			var dir DispatchDirective
			if e := plantQuery(tx, &DispatchDirective{}, []uint{row.PlantID}).Clauses(clauseLock()).First(&dir, "id = ? AND plant_id = ?", row.DirectiveID, row.PlantID).Error; e != nil {
				if errors.Is(e, gorm.ErrRecordNotFound) {
					return invalid("关联调度指令不存在或不属于当前厂站")
				}
				return e
			}
		}
		return tx.Create(row).Error
	})
}
func closeEscalation(db *gorm.DB, id uint, ids []uint, name, conclusion string, uid uint) error {
	name = strings.TrimSpace(name)
	conclusion = strings.TrimSpace(conclusion)
	if name == "" || conclusion == "" || uid == 0 {
		return invalid("销号人和处置结论不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row DutyEscalation
		if e := plantQuery(tx, &DutyEscalation{}, ids).Clauses(clauseLock()).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "督办中" {
			return invalid("督办单状态已变化")
		}
		if sameActor(uid, row.CreatorUserID, name, row.Creator) {
			return invalid("销号复核人必须与创建人不同")
		}
		now := time.Now()
		r := plantQuery(tx, &DutyEscalation{}, ids).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "督办中").Updates(map[string]any{"closer": name, "closer_user_id": uid, "conclusion": conclusion, "closed_at": now, "status": "已销号"})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return invalid("督办单状态已变化，请刷新后重试")
		}
		return nil
	})
}
