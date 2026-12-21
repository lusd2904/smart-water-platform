package biosolids

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"sync"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var gateMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	return db.AutoMigrate(&KilnUnit{}, &FlueLog{}, &AshBatch{}, &UnlockAudit{})
}
func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
func valid(v ...float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return false
		}
	}
	return true
}
func evaluate(r *FlueLog) (bool, string) {
	var a []string
	if r.PmMgNm3 > 30 {
		a = append(a, "颗粒物超过30 mg/Nm³")
	}
	if r.So2MgNm3 > 100 {
		a = append(a, "二氧化硫超过100 mg/Nm³")
	}
	if r.NoxMgNm3 > 300 {
		a = append(a, "氮氧化物超过300 mg/Nm³")
	}
	if r.HclMgNm3 > 60 {
		a = append(a, "氯化氢超过60 mg/Nm³")
	}
	if r.FurnaceTempC < 850 {
		a = append(a, "炉温低于850℃")
	}
	return len(a) == 0, strings.Join(a, "；")
}
func RecordFlueLog(db *gorm.DB, row *FlueLog) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	if row.PlantID == 0 || row.KilnID == 0 || strings.TrimSpace(row.LogNo) == "" || strings.TrimSpace(row.Tester) == "" {
		return invalid("请填写厂站、焚烧窑、化验编号及化验员")
	}
	if !valid(row.PmMgNm3, row.So2MgNm3, row.NoxMgNm3, row.HclMgNm3, row.FurnaceTempC) {
		return invalid("烟气及炉温数值必须为有限非负数")
	}
	if row.MonitoredAt.IsZero() {
		row.MonitoredAt = time.Now()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var k KilnUnit
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", row.KilnID, row.PlantID).First(&k).Error; e != nil {
			return invalid("所选厂站不存在该焚烧窑")
		}
		row.ID = 0
		row.Passed, row.FailReason = evaluate(row)
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if !row.Passed {
			now := row.MonitoredAt
			return tx.Model(&KilnUnit{}).Where("id = ? AND plant_id = ?", k.ID, row.PlantID).Updates(map[string]any{"status": "超标停窑锁定", "locked_at": now, "lock_reason": row.FailReason}).Error
		}
		return nil
	})
}
func UnlockKiln(db *gorm.DB, id uint, auditNo, note, approver string) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	auditNo, note, approver = strings.TrimSpace(auditNo), strings.TrimSpace(note), strings.TrimSpace(approver)
	if auditNo == "" || note == "" || approver == "" {
		return invalid("请填写核查编号、整改说明及审批人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var k KilnUnit
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&k, id).Error; e != nil {
			return e
		}
		if k.Status != "超标停窑锁定" || k.LockedAt == nil {
			return invalid("焚烧窑未处于可解锁状态")
		}
		var fails []FlueLog
		if e := tx.Where("plant_id = ? AND kiln_id = ? AND passed = ? AND monitored_at <= ?", k.PlantID, k.ID, false, *k.LockedAt).Order("monitored_at DESC").Limit(1).Find(&fails).Error; e != nil {
			return e
		}
		if len(fails) == 0 {
			return invalid("未找到触发停窑的化验记录")
		}
		if same(approver, fails[0].Tester) {
			return invalid("审批人不得与触发停窑化验员相同")
		}
		var retests []FlueLog
		if e := tx.Where("plant_id = ? AND kiln_id = ? AND passed = ? AND monitored_at > ?", k.PlantID, k.ID, true, *k.LockedAt).Order("monitored_at ASC").Find(&retests).Error; e != nil {
			return e
		}
		if len(retests) < 2 {
			return invalid("复产前须有至少两条停窑后的合格复测记录")
		}
		for _, r := range retests {
			if same(approver, r.Tester) {
				return invalid("审批人不得与复测化验员相同")
			}
		}
		now := time.Now()
		res := tx.Model(&KilnUnit{}).Where("id = ? AND status = ?", id, "超标停窑锁定").Updates(map[string]any{"status": "正常运行", "locked_at": nil, "lock_reason": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("焚烧窑状态已变化")
		}
		return tx.Create(&UnlockAudit{PlantID: k.PlantID, KilnID: k.ID, AuditNo: auditNo, RectifyNote: note, Approver: approver, ApprovedAt: now}).Error
	})
}
func CreateAshBatch(db *gorm.DB, row *AshBatch) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	if row.PlantID == 0 || row.KilnID == 0 || strings.TrimSpace(row.BatchNo) == "" || strings.TrimSpace(row.Operator) == "" || !valid(row.MassTon) || row.MassTon == 0 {
		return invalid("灰渣批次信息无效")
	}
	if row.AshType != "底渣" && row.AshType != "飞灰" {
		return invalid("灰渣类型无效")
	}
	if row.DisposalWay != "建材利用" && row.DisposalWay != "危废填埋" {
		return invalid("处置方式无效")
	}
	if row.AshType == "飞灰" && !row.LeachPassed && row.DisposalWay == "建材利用" {
		return invalid("未浸出达标飞灰仅允许危废填埋")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var k KilnUnit
		if e := tx.Where("id = ? AND plant_id = ?", row.KilnID, row.PlantID).First(&k).Error; e != nil {
			return invalid("所选厂站不存在该焚烧窑")
		}
		row.ID = 0
		row.Status = "待核销"
		row.Verifier = ""
		row.VerifiedAt = nil
		return tx.Create(row).Error
	})
}
func VerifyAshBatch(db *gorm.DB, id uint, verifier string) error {
	gateMu.Lock()
	defer gateMu.Unlock()
	verifier = strings.TrimSpace(verifier)
	if verifier == "" {
		return invalid("请填写核销人")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var a AshBatch
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, id).Error; e != nil {
			return e
		}
		if a.Status != "待核销" {
			return invalid("该灰渣批次已核销或状态已变化")
		}
		if same(a.Operator, verifier) {
			return invalid("核销人不得与经办人相同")
		}
		now := time.Now()
		res := tx.Model(&AshBatch{}).Where("id = ? AND status = ?", id, "待核销").Updates(map[string]any{"verifier": verifier, "status": "已核销", "verified_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("该灰渣批次已核销或状态已变化")
		}
		return nil
	})
}
