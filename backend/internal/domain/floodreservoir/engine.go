package floodreservoir

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var issueMu sync.Mutex
var ackMu sync.Mutex

func calculate(db *gorm.DB, r *PreReleaseCalc, now time.Time) error {
	if !finite(r.InflowM3S) || r.InflowM3S < 0 || !finite(r.OutflowM3S) || r.OutflowM3S < 0 || !finite(r.DurationHours) || r.DurationHours <= 0 {
		return invalid("入流和出流须为有限非负数，历时须为有限正数")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var a ReservoirAsset
		if err := tx.Where("plant_id = ?", r.PlantID).First(&a, r.ReservoirID).Error; err != nil {
			return err
		}
		r.ID = 0
		r.VacatedWanM3 = httputil.Round2(math.Max(0, (r.OutflowM3S-r.InflowM3S)*r.DurationHours*3600/10000))
		if r.CalculatedAt.IsZero() {
			r.CalculatedAt = now
		}
		return tx.Create(r).Error
	})
}

func actorDisplay(a httputil.Actor) string {
	if s := strings.TrimSpace(a.Name); s != "" {
		return s
	}
	return strings.TrimSpace(a.Username)
}

func issue(db *gorm.DB, id uint, reviewer string, now time.Time) error {
	return issueWithActor(db, id, reviewer, httputil.Actor{}, now)
}

func issueWithActor(db *gorm.DB, id uint, clientReviewer string, actor httputil.Actor, now time.Time) error {
	issueMu.Lock()
	defer issueMu.Unlock()
	reviewer := strings.TrimSpace(clientReviewer)
	if actor.UserID > 0 {
		if n := actorDisplay(actor); n != "" {
			reviewer = n
		}
	}
	if reviewer == "" {
		return invalid("复核人不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var o DispatchOrder
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&o, id).Error; e != nil {
			return e
		}
		if o.Status != "待双签" {
			return invalid("调度令状态已变化，无法签发")
		}
		if actor.UserID > 0 && o.DrafterUserID > 0 && actor.UserID == o.DrafterUserID {
			return invalid("起草人与复核人不能为同一登录用户")
		}
		if strings.EqualFold(strings.TrimSpace(o.Drafter), reviewer) {
			return invalid("起草人与复核人必须为不同人员")
		}
		if o.TargetOutflowM3S >= 200 {
			var total, pending int64
			if e := tx.Model(&DownstreamAck{}).Where("plant_id = ? AND order_id = ?", o.PlantID, o.ID).Count(&total).Error; e != nil {
				return e
			}
			if e := tx.Model(&DownstreamAck{}).Where("plant_id = ? AND order_id = ? AND status <> ?", o.PlantID, o.ID, "已叫应").Count(&pending).Error; e != nil {
				return e
			}
			if total == 0 || pending > 0 {
				return invalid("大流量泄洪须先完成全部下游乡镇叫应")
			}
		}
		res := tx.Model(&DispatchOrder{}).Where("id = ? AND status = ?", id, "待双签").Updates(map[string]any{"reviewer": reviewer, "reviewer_user_id": actor.UserID, "status": "已签发", "issued_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("调度令状态已变化，无法重复签发")
		}
		return tx.Model(&ReservoirAsset{}).Where("id = ? AND plant_id = ?", o.ReservoirID, o.PlantID).Update("status", "泄洪调度中").Error
	})
}

func acknowledge(db *gorm.DB, id uint, note string, now time.Time) error {
	ackMu.Lock()
	defer ackMu.Unlock()
	note = strings.TrimSpace(note)
	if note == "" {
		return invalid("叫应记录不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var a DownstreamAck
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, id).Error; e != nil {
			return e
		}
		if a.Status != "待叫应" {
			return invalid("叫应状态已变化，无法重复确认")
		}
		res := tx.Model(&DownstreamAck{}).Where("id = ? AND status = ?", id, "待叫应").Updates(map[string]any{"ack_note": note, "status": "已叫应", "acked_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("叫应状态已变化，无法重复确认")
		}
		return nil
	})
}
