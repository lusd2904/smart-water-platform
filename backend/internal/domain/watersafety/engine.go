package watersafety

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"sync"
	"time"
)

var writeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&SecurityCheck{}, &HazwasteManifest{}, &SentimentEvent{}, &AntiTerrorDrill{})
}

func verifySecurity(db *gorm.DB, id uint, verifier, conclusion string) error {
	verifier, conclusion = strings.TrimSpace(verifier), strings.TrimSpace(conclusion)
	if verifier == "" || conclusion == "" {
		return errors.New("复核人和复核结论不能为空")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var row SecurityCheck
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return errors.New("巡查记录不存在")
		}
		if row.Status == "已复核" {
			return errors.New("巡查记录已复核")
		}
		if verifier == strings.TrimSpace(row.Inspector) {
			return errors.New("复核人不得与巡查人相同")
		}
		now := time.Now()
		result := tx.Model(&SecurityCheck{}).Where("id = ? AND status <> ?", id, "已复核").Updates(map[string]any{"verifier": verifier, "conclusion": conclusion, "status": "已复核", "verified_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("巡查记录已复核")
		}
		return nil
	})
}

func archiveHazwaste(db *gorm.DB, id uint, licenseNo, approver, note string) error {
	licenseNo, approver, note = strings.TrimSpace(licenseNo), strings.TrimSpace(approver), strings.TrimSpace(note)
	return db.Transaction(func(tx *gorm.DB) error {
		var row HazwasteManifest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return errors.New("危废联单不存在")
		}
		if row.Status == "已归档" {
			return errors.New("危废联单已归档")
		}
		if licenseNo == "" {
			return errors.New("接收方危废经营许可证号不能为空")
		}
		if row.SendWeightKg <= 0 || math.IsNaN(row.SendWeightKg) || math.IsInf(row.SendWeightKg, 0) || math.IsNaN(row.RecvWeightKg) || math.IsInf(row.RecvWeightKg, 0) {
			return errors.New("转移重量必须有效且发送重量大于零")
		}
		diff := math.Round(math.Abs(row.SendWeightKg-row.RecvWeightKg)/row.SendWeightKg*100*100) / 100
		if diff > 2 && (note == "" || approver == "" || approver == strings.TrimSpace(row.Creator)) {
			return errors.New("偏差超过百分之二，须填写复核意见并由他人审签")
		}
		now := time.Now()
		result := tx.Model(&HazwasteManifest{}).Where("id = ? AND status <> ?", id, "已归档").Updates(map[string]any{"diff_pct": diff, "license_no": licenseNo, "approver": approver, "review_note": note, "status": "已归档", "archived_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("危废联单已归档")
		}
		return nil
	})
}

func closeSentiment(db *gorm.DB, id uint, approver, notice string) error {
	approver, notice = strings.TrimSpace(approver), strings.TrimSpace(notice)
	return db.Transaction(func(tx *gorm.DB) error {
		var row SentimentEvent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return errors.New("舆情事件不存在")
		}
		if row.Status == "已关闭" {
			return errors.New("舆情事件已关闭")
		}
		if (row.Level == "橙色" || row.Level == "红色") && (notice == "" || approver == "" || approver == strings.TrimSpace(row.Handler)) {
			return errors.New("高等级舆情须填写官方通报文号并由他人审签")
		}
		now := time.Now()
		result := tx.Model(&SentimentEvent{}).Where("id = ? AND status <> ?", id, "已关闭").Updates(map[string]any{"approver": approver, "notice_doc_no": notice, "status": "已关闭", "closed_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("舆情事件已关闭")
		}
		return nil
	})
}
