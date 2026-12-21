package dredgesludge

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
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var settleMu sync.Mutex

func prepareBatch(b *DewaterBatch) error {
	if b.InWetWeightT <= 0 || !finite(b.InWetWeightT) || !finite(b.InMoisturePct) || !finite(b.OutMoisturePct) || b.OutMoisturePct < 0 || b.OutMoisturePct >= b.InMoisturePct || b.InMoisturePct >= 100 {
		return invalid("含水率须满足0≤出泥含水率＜进泥含水率＜100，进泥湿重须大于零")
	}
	b.DrySolidT = httputil.Round2(b.InWetWeightT * (1 - b.InMoisturePct/100))
	b.OutWetWeightT = httputil.Round2(b.DrySolidT / (1 - b.OutMoisturePct/100))
	if b.OutMoisturePct < 60 {
		b.Status = "达标待运"
	} else {
		b.Status = "返工脱水"
	}
	return nil
}
func prepareManifest(m *HaulManifest, b DewaterBatch, s DisposalSite) error {
	if b.PlantID != m.PlantID || s.PlantID != m.PlantID {
		return invalid("批次、消纳场与联单必须属于同一厂站")
	}
	if b.Status != "达标待运" {
		return invalid("脱水未达标批次禁止外运")
	}
	if s.Status != "开放" {
		return invalid("消纳场已停止收运")
	}
	if !finite(m.SendWeightT) || !finite(m.RecvWeightT) || m.SendWeightT <= 0 || m.RecvWeightT < 0 {
		return invalid("发运重量须大于零，接收重量须为非负数")
	}
	m.DiffPct = httputil.Round2(math.Abs(m.SendWeightT-m.RecvWeightT) / m.SendWeightT * 100)
	m.Status = "待核销"
	return nil
}
func settle(db *gorm.DB, id uint, reviewer, note string) error {
	settleMu.Lock()
	defer settleMu.Unlock()
	reviewer, note = strings.TrimSpace(reviewer), strings.TrimSpace(note)
	return db.Transaction(func(tx *gorm.DB) error {
		var m HaulManifest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, id).Error; err != nil {
			return err
		}
		if m.Status != "待核销" {
			return requestError{409, "联单已核销，请勿重复办理"}
		}
		if m.RecvWeightT <= 0 {
			return invalid("接收重量为零，拒绝核销")
		}
		var site DisposalSite
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", m.PlantID).First(&site, m.SiteID).Error; err != nil {
			return err
		}
		if site.UsedCapT+m.RecvWeightT > site.TotalCapT {
			return invalid("消纳场剩余库容不足")
		}
		diff := httputil.Round2(math.Abs(m.SendWeightT-m.RecvWeightT) / m.SendWeightT * 100)
		if diff > 5 && (note == "" || reviewer == "" || strings.EqualFold(reviewer, strings.TrimSpace(m.Operator))) {
			return invalid("磅单偏差超过5%，须填写偏差说明并由他人复核")
		}
		now := time.Now()
		if err := tx.Model(&DisposalSite{}).Where("id = ? AND plant_id = ?", site.ID, m.PlantID).Updates(map[string]any{"used_cap_t": site.UsedCapT + m.RecvWeightT, "status": func() string {
			if site.UsedCapT+m.RecvWeightT >= site.TotalCapT {
				return "满容停收"
			}
			return "开放"
		}()}).Error; err != nil {
			return err
		}
		if err := tx.Model(&HaulManifest{}).Where("id = ? AND status = ?", m.ID, "待核销").Updates(map[string]any{"diff_pct": diff, "reviewer": reviewer, "diff_note": note, "status": "已核销", "settled_at": now}).Error; err != nil {
			return err
		}
		res := tx.Model(&DewaterBatch{}).Where("id = ? AND plant_id = ? AND status IN ?", m.BatchID, m.PlantID, []string{"达标待运", "已外运"}).Update("status", "已外运")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("脱水批次状态已变化")
		}
		return nil
	})
}
