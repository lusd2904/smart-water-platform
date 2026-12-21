package waterlab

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
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{400, message} }

var releaseMu sync.Mutex

func closePatrol(db *gorm.DB, row *PatrolIssue, enforceOrderNo, verifyConclusion string, plantIDs []uint) error {
	if row == nil {
		return errors.New("巡查记录不存在")
	}
	enforceOrderNo, verifyConclusion = strings.TrimSpace(enforceOrderNo), strings.TrimSpace(verifyConclusion)
	return db.Transaction(func(tx *gorm.DB) error {
		var current PatrolIssue
		q := httputil.ApplyPlantScope(tx.Model(&PatrolIssue{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, row.ID).Error; err != nil {
			return err
		}
		var zone ProtectionZone
		if current.ZoneID != 0 {
			zq := httputil.ApplyPlantScope(tx.Model(&ProtectionZone{}), "plant_id", plantIDs)
			if err := zq.First(&zone, "id = ? AND plant_id = ?", current.ZoneID, current.PlantID).Error; err != nil {
				return err
			}
		}
		if zone.Level == "一级" && current.Violation && (enforceOrderNo == "" || verifyConclusion == "") {
			return invalid("一级保护区违法问题销号须填写执法单号和现场核查结论")
		}
		if current.Status == "已销号" {
			return invalid("巡查问题已销号")
		}
		now := time.Now()
		if err := httputil.ApplyPlantScope(tx.Model(&PatrolIssue{}), "plant_id", plantIDs).Where("id = ?", current.ID).Updates(map[string]any{"enforce_order_no": enforceOrderNo, "verify_conclusion": verifyConclusion, "status": "已销号", "closed_at": now}).Error; err != nil {
			return err
		}
		current.EnforceOrderNo, current.VerifyConclusion, current.Status, current.ClosedAt = enforceOrderNo, verifyConclusion, "已销号", &now
		*row = current
		return nil
	})
}

func createPollution(db *gorm.DB, row *PollutionIncident) error {
	if row.LimitVal <= 0 || row.MeasuredVal < 0 || row.FlowM3H < 0 {
		return invalid("实测值、限值和流量不正确")
	}
	ratio := row.MeasuredVal / row.LimitVal
	factor := map[string]float64{"活性炭": .02, "高锰酸钾": .01, "聚合氯化铝": .015}[strings.TrimSpace(row.Chemical)]
	if factor == 0 {
		return invalid("请选择有效药剂")
	}
	row.ExceedRatio = math.Round(ratio*100) / 100
	row.SuggestedDoseKgH = math.Round(row.FlowM3H*math.Max(ratio-1, 0)*factor*100) / 100
	row.Status, row.ReportedAt = "处置中", time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		if row.RiskLevel == "高" {
			var zone ProtectionZone
			q := httputil.ApplyPlantScope(tx.Model(&ProtectionZone{}), "plant_id", []uint{row.PlantID})
			if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&zone, "id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Error; err != nil {
				return err
			}
			if zone.IntakeStatus != "应急停水/切换备源" {
				if err := tx.Model(&zone).Updates(map[string]any{"intake_status": "应急停水/切换备源"}).Error; err != nil {
					return err
				}
			}
			if err := tx.Create(row).Error; err != nil {
				return err
			}
			return tx.Model(&zone).Update("active_incident_id", row.ID).Error
		}
		return tx.Create(row).Error
	})
}

func createSample(db *gorm.DB, row *TraceSample) error {
	if row.LimitVal < 0 || row.MeasuredVal < 0 || strings.TrimSpace(row.Tester) == "" {
		return invalid("请填写化验员及有效检测结果")
	}
	row.Passed = row.MeasuredVal <= row.LimitVal
	if row.SampledAt.IsZero() {
		row.SampledAt = time.Now()
	}
	return db.Create(row).Error
}

func releasePollution(db *gorm.DB, id uint, releasedBy string, plantIDs []uint) error {
	releaseMu.Lock()
	defer releaseMu.Unlock()
	releasedBy = strings.TrimSpace(releasedBy)
	return db.Transaction(func(tx *gorm.DB) error {
		var row PollutionIncident
		q := httputil.ApplyPlantScope(tx.Model(&PollutionIncident{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if releasedBy == "" || strings.EqualFold(strings.TrimSpace(row.ReportedBy), releasedBy) {
			return invalid("解封人必须填写且不得与报告人相同")
		}
		var samples []TraceSample
		if err := tx.Where("incident_id = ? AND plant_id = ? AND passed = ?", row.ID, row.PlantID, true).Find(&samples).Error; err != nil {
			return err
		}
		testers := map[string]struct{}{}
		for _, sample := range samples {
			if tester := strings.ToLower(strings.Join(strings.Fields(sample.Tester), "")); tester != "" {
				testers[tester] = struct{}{}
			}
		}
		if len(testers) < 2 {
			return invalid("至少需要两名不同化验员复检合格后才能解封")
		}
		if row.Status == "已解封" {
			return invalid("污染事件已解封")
		}
		now := time.Now()
		if err := tx.Model(&row).Updates(map[string]any{"status": "已解封", "released_by": releasedBy, "released_at": now}).Error; err != nil {
			return err
		}
		if row.ZoneID != 0 {
			return httputil.ApplyPlantScope(tx.Model(&ProtectionZone{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", row.ZoneID, row.PlantID).Updates(map[string]any{"intake_status": "正常取水", "active_incident_id": 0}).Error
		}
		return nil
	})
}
