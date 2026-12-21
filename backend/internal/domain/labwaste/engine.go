package labwaste

import (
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

var writeMu sync.Mutex

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func validTime(t *time.Time) bool {
	return t == nil || (!t.IsZero() && !t.After(time.Now().Add(time.Minute)))
}
func reagentState(r *LabReagent, now time.Time) string {
	if r.ExpiryDate != nil && (r.ExpiryDate.Before(now) || r.ExpiryDate.Equal(now)) {
		return "过期冻结"
	}
	if r.StockGram <= 0 {
		return "耗尽"
	}
	return "在库"
}
func createReagent(db *gorm.DB, row *LabReagent) error {
	if row.PlantID == 0 || strings.TrimSpace(row.ReagentCode) == "" || strings.TrimSpace(row.Name) == "" || row.StockGram < 0 || !finite(row.StockGram) || (row.Category != "剧毒" && row.Category != "易制爆" && row.Category != "强腐蚀") {
		return invalid("试剂信息无效")
	}
	if row.Unit == "" {
		row.Unit = "g"
	}
	if row.ExpiryDate != nil && row.ExpiryDate.IsZero() {
		row.ExpiryDate = nil
	}
	row.Status = reagentState(row, time.Now())
	return db.Create(row).Error
}
func adjustStock(db *gorm.DB, id uint, plantIDs []uint, delta float64) error {
	if !finite(delta) || delta == 0 {
		return invalid("库存调整量无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var r LabReagent
		if e := httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, "id = ?", id).Error; e != nil {
			return e
		}
		if r.Status == "过期冻结" || reagentState(&r, time.Now()) == "过期冻结" {
			blocked = invalid("过期冻结试剂禁止补库或盘点")
			if r.Status != "过期冻结" {
				return httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", r.ID, r.PlantID).Update("status", "过期冻结").Error
			}
			return nil
		}
		n := r.StockGram + delta
		if n < 0 {
			return invalid("库存不足")
		}
		status := "在库"
		if n == 0 {
			status = "耗尽"
		}
		res := httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status <> ?", id, r.PlantID, "过期冻结").Updates(map[string]any{"stock_gram": n, "status": status})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("试剂状态已变化")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}
func createTxn(db *gorm.DB, row *ReagentTxn) error {
	if row.PlantID == 0 || row.ReagentID == 0 || strings.TrimSpace(row.TxnNo) == "" || (row.TxnType != "领用" && row.TxnType != "归还") || !finite(row.QtyGram) || row.QtyGram <= 0 || strings.TrimSpace(row.Purpose) == "" {
		return invalid("领用核销单信息无效")
	}
	if !validTime(row.RequestedAt) {
		return invalid("创建时间不得晚于当前时间")
	}
	row.Status = "待复核"
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ConfirmedAt = nil
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r LabReagent
		if e := httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, "id = ?", row.ReagentID).Error; e != nil {
			return e
		}
		if row.TxnType == "领用" && (r.Status == "过期冻结" || (r.ExpiryDate != nil && !r.ExpiryDate.After(time.Now()))) {
			return invalid("过期冻结试剂禁止领用")
		}
		if row.TxnType == "领用" && r.StockGram < row.QtyGram {
			return invalid("试剂库存不足")
		}
		if row.RequestedAt == nil || row.RequestedAt.IsZero() {
			n := time.Now()
			row.RequestedAt = &n
		}
		return tx.Create(row).Error
	})
}
func confirmTxn(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, at time.Time) error {
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("确认时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row ReagentTxn
		if e := httputil.ApplyPlantScope(tx.Model(&ReagentTxn{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; e != nil {
			return e
		}
		if row.Status != "待复核" {
			return invalid("领用单已处理")
		}
		if sameActor(actorID, row.ApplicantUserID, reviewer, row.Applicant) {
			return invalid("复核人与申请人必须为不同人员")
		}
		var r LabReagent
		if e := httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, "id = ? AND plant_id = ?", row.ReagentID, row.PlantID).Error; e != nil {
			return e
		}
		if r.Status == "过期冻结" || (r.ExpiryDate != nil && !r.ExpiryDate.After(time.Now())) {
			return invalid("过期冻结试剂禁止核销")
		}
		n := r.StockGram
		if row.TxnType == "领用" {
			if n < row.QtyGram {
				return invalid("试剂库存不足")
			}
			n -= row.QtyGram
		} else {
			n += row.QtyGram
		}
		status := "在库"
		if n == 0 {
			status = "耗尽"
		}
		res := httputil.ApplyPlantScope(tx.Model(&LabReagent{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status <> ?", r.ID, row.PlantID, "过期冻结").Updates(map[string]any{"stock_gram": n, "status": status})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("试剂库存状态冲突")
		}
		res = httputil.ApplyPlantScope(tx.Model(&ReagentTxn{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待复核").Updates(map[string]any{"status": "已核销", "reviewer": reviewer, "reviewer_user_id": actorID, "confirmed_at": at})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("领用单状态已变化")
		}
		return nil
	})
}
func updateDrumState(d *WasteDrum, now time.Time) {
	if d.Status == "已转出" {
		return
	}
	if d.FirstFillAt != nil && !d.FirstFillAt.IsZero() && !now.Before(d.FirstFillAt.Add(90*24*time.Hour)) {
		d.Status = "超期待转"
		return
	}
	if d.CurrentKg >= d.CapacityKg {
		d.Status = "满容待转"
		return
	}
	if d.CurrentKg > 0 {
		d.Status = "暂存中"
	}
}
func createDrum(db *gorm.DB, d *WasteDrum) error {
	d.DrumCode = strings.TrimSpace(d.DrumCode)
	d.WasteCode = strings.TrimSpace(d.WasteCode)
	if d.PlantID == 0 || d.DrumCode == "" || d.WasteCode == "" || !finite(d.CapacityKg) || !finite(d.CurrentKg) || d.CapacityKg <= 0 || d.CurrentKg < 0 || d.CurrentKg > d.CapacityKg {
		return invalid("危废桶信息无效")
	}
	if d.CurrentKg == 0 {
		d.FirstFillAt = nil
	} else {
		n := time.Now()
		d.FirstFillAt = &n
	}
	d.Status = "暂存中"
	updateDrumState(d, time.Now())
	return db.Create(d).Error
}
func dumpWaste(db *gorm.DB, id uint, plantIDs []uint, add float64, at time.Time) error {
	if !finite(add) || add <= 0 || at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("投倒重量或时间无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var blocked error
	err := db.Transaction(func(tx *gorm.DB) error {
		var d WasteDrum
		if e := httputil.ApplyPlantScope(tx.Model(&WasteDrum{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, id).Error; e != nil {
			return e
		}
		updateDrumState(&d, at)
		if d.Status != "暂存中" {
			blocked = invalid("危废桶已锁定，禁止继续投倒")
			return tx.Model(&d).Update("status", d.Status).Error
		}
		if d.CurrentKg+add > d.CapacityKg {
			d.Status = "满容待转"
			blocked = invalid("投倒将超过桶容量")
			return tx.Model(&d).Update("status", d.Status).Error
		}
		first := d.FirstFillAt
		if first == nil {
			first = &at
		}
		status := "暂存中"
		if d.CurrentKg+add >= d.CapacityKg {
			status = "满容待转"
		}
		if !at.Before(first.Add(90 * 24 * time.Hour)) {
			status = "超期待转"
		}
		res := httputil.ApplyPlantScope(tx.Model(&WasteDrum{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "暂存中").Updates(map[string]any{"current_kg": d.CurrentKg + add, "first_fill_at": first, "status": status})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("危废桶状态冲突")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}
func createManifest(db *gorm.DB, m *WasteManifest) error {
	m.ManifestNo = strings.TrimSpace(m.ManifestNo)
	m.Carrier = strings.TrimSpace(m.Carrier)
	if m.PlantID == 0 || m.DrumID == 0 || m.ManifestNo == "" || m.Carrier == "" || !finite(m.OutWeightKg) || !finite(m.RecvWeightKg) || m.OutWeightKg <= 0 || m.RecvWeightKg < 0 {
		return invalid("转移联单信息无效")
	}
	if m.RecvWeightKg > m.OutWeightKg*2 {
		return invalid("接收重量异常")
	}
	m.DeviationPct = math.Round(math.Abs(m.OutWeightKg-m.RecvWeightKg)/m.OutWeightKg*100*100) / 100
	m.Status = "待复核"
	if m.DeviationPct > 5 {
		m.Status = "偏差拦截"
	}
	m.Reviewer = ""
	m.ReviewerUserID = 0
	m.ReviewNote = ""
	m.ClosedAt = nil
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var d WasteDrum
		if e := httputil.ApplyPlantScope(tx.Model(&WasteDrum{}), "plant_id", []uint{m.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, "id = ? AND plant_id = ?", m.DrumID, m.PlantID).Error; e != nil {
			return e
		}
		if d.Status != "满容待转" && d.Status != "超期待转" {
			return invalid("暂存桶未达到转移条件")
		}
		return tx.Create(m).Error
	})
}
func closeManifest(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, note string, at time.Time) error {
	if at.IsZero() || at.After(time.Now().Add(time.Minute)) {
		return invalid("结案时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var m WasteManifest
		if e := httputil.ApplyPlantScope(tx.Model(&WasteManifest{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, id).Error; e != nil {
			return e
		}
		if m.Status != "待复核" && m.Status != "偏差拦截" {
			return invalid("联单已处理")
		}
		if sameActor(actorID, m.CreatorUserID, reviewer, m.Creator) {
			return invalid("复核人与联单创建人必须为不同人员")
		}
		if m.DeviationPct > 5 && strings.TrimSpace(note) == "" {
			return invalid("偏差超过5%，须填写核查说明")
		}
		var d WasteDrum
		if e := httputil.ApplyPlantScope(tx.Model(&WasteDrum{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, "id = ? AND plant_id = ?", m.DrumID, m.PlantID).Error; e != nil {
			return e
		}
		res := httputil.ApplyPlantScope(tx.Model(&WasteManifest{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status IN ?", id, m.PlantID, []string{"待复核", "偏差拦截"}).Updates(map[string]any{"status": "已结案", "reviewer": reviewer, "reviewer_user_id": actorID, "review_note": strings.TrimSpace(note), "closed_at": at})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("联单状态已变化")
		}
		res = httputil.ApplyPlantScope(tx.Model(&WasteDrum{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status IN ?", d.ID, m.PlantID, []string{"满容待转", "超期待转"}).Update("status", "已转出")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("暂存桶状态已变化")
		}
		return nil
	})
}
