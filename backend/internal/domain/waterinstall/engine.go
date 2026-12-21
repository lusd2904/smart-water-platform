package waterinstall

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

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func validTime(t *time.Time) error {
	if t != nil && t.After(time.Now().Add(time.Minute)) {
		return invalid("业务时间不得晚于当前时间")
	}
	return nil
}
func createSurvey(db *gorm.DB, row *SiteSurvey) error {
	if strings.TrimSpace(row.SurveyNo) == "" {
		return invalid("勘察单号不能为空")
	}
	if !finite(row.PipeLengthM) || row.PipeLengthM < 0 {
		return invalid("管线长度无效")
	}
	if err := validTime(row.SurveyedAt); err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var app InstallApplication
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; err != nil {
			return err
		}
		if app.Status != "待勘察" {
			return invalid("仅待勘察申请可创建踏勘单")
		}
		var n int64
		if err := tx.Model(&SiteSurvey{}).Where("app_id = ? AND plant_id = ?", row.AppID, row.PlantID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return invalid("该申请已有踏勘单")
		}
		row.Status = "待审核"
		return tx.Create(row).Error
	})
}
func approveSurvey(db *gorm.DB, id uint, plants []uint, reviewer string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row SiteSurvey
		if err := httputil.ApplyPlantScope(tx.Model(&SiteSurvey{}), "plant_id", plants).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待审核" {
			return invalid("踏勘单已审核或状态已变化")
		}
		if sameActor(actorID, row.SurveyorUserID, reviewer, row.Surveyor) {
			return invalid("审核人与踏勘人必须不同")
		}
		var app InstallApplication
		if err := httputil.ApplyPlantScope(tx.Model(&InstallApplication{}), "plant_id", plants).Clauses(clause.Locking{Strength: "UPDATE"}).First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; err != nil {
			return err
		}
		if app.Status != "待勘察" {
			return invalid("报装申请状态已变化")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&SiteSurvey{}), "plant_id", plants).Where("id = ? AND status = ?", id, "待审核").Updates(map[string]any{"status": "已通过", "reviewer": reviewer, "reviewer_user_id": actorID, "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("踏勘单状态已变化")
		}
		res = httputil.ApplyPlantScope(tx.Model(&InstallApplication{}), "plant_id", plants).Where("id = ? AND plant_id = ? AND status = ?", app.ID, row.PlantID, "待勘察").Update("status", "设计施工中")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("报装申请状态已变化")
		}
		return nil
	})
}
func createAcceptance(db *gorm.DB, row *ConnectAcceptance) error {
	if strings.TrimSpace(row.AcceptNo) == "" {
		return invalid("验收单号不能为空")
	}
	if !finite(row.PressureMpa) || !finite(row.FlushTurbidityNTU) || row.PressureMpa < 0 || row.FlushTurbidityNTU < 0 {
		return invalid("验收指标无效")
	}
	if err := validTime(row.SubmittedAt); err != nil {
		return err
	}
	row.PressurePassed = row.PressureMpa >= .6
	row.QualityPassed = row.FlushTurbidityNTU <= 1
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var app InstallApplication
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; err != nil {
			return err
		}
		if app.Status != "设计施工中" {
			return invalid("仅设计施工中申请可提交验收")
		}
		var existing []ConnectAcceptance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("app_id = ? AND plant_id = ?", row.AppID, row.PlantID).Find(&existing).Error; err != nil {
			return err
		}
		var staleIDs []uint
		for _, item := range existing {
			if item.Status == "已通水" {
				return invalid("该申请已通水验收")
			}
			if item.Status == "待验收" {
				if item.PressurePassed && item.QualityPassed && strings.TrimSpace(item.MeterNo) != "" {
					return invalid("该申请已有待验收单")
				}
				staleIDs = append(staleIDs, item.ID)
			}
		}
		if len(staleIDs) > 0 {
			if err := tx.Model(&ConnectAcceptance{}).Where("id IN ? AND plant_id = ? AND status = ?", staleIDs, row.PlantID, "待验收").Update("status", "不合格").Error; err != nil {
				return err
			}
		}
		if !row.PressurePassed || !row.QualityPassed {
			row.Status = "不合格"
		} else {
			row.Status = "待验收"
		}
		return tx.Create(row).Error
	})
}
func acceptConnection(db *gorm.DB, id uint, plants []uint, acceptor string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row ConnectAcceptance
		if err := httputil.ApplyPlantScope(tx.Model(&ConnectAcceptance{}), "plant_id", plants).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待验收" {
			return invalid("验收单已处理")
		}
		if !row.PressurePassed || !row.QualityPassed {
			return invalid("试压与冲洗水质必须同时合格")
		}
		if strings.TrimSpace(row.MeterNo) == "" {
			return invalid("通水验收必须填写水表号")
		}
		if sameActor(actorID, row.SubmitterUserID, acceptor, row.Submitter) {
			return invalid("验收人与填报人必须不同")
		}
		var app InstallApplication
		if err := httputil.ApplyPlantScope(tx.Model(&InstallApplication{}), "plant_id", plants).Clauses(clause.Locking{Strength: "UPDATE"}).First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; err != nil {
			return err
		}
		if app.Status != "设计施工中" {
			return invalid("报装申请状态已变化")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&ConnectAcceptance{}), "plant_id", plants).Where("id = ? AND status = ?", id, "待验收").Updates(map[string]any{"status": "已通水", "acceptor": acceptor, "acceptor_user_id": actorID, "accepted_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("验收单状态已变化")
		}
		res = httputil.ApplyPlantScope(tx.Model(&InstallApplication{}), "plant_id", plants).Where("id = ? AND plant_id = ? AND status = ?", app.ID, row.PlantID, "设计施工中").Updates(map[string]any{"status": "已通水归档", "meter_no": row.MeterNo, "connected_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("报装申请状态更新冲突")
		}
		return nil
	})
}
func createExemption(db *gorm.DB, row *FeeExemption) error {
	if strings.TrimSpace(row.ExemptNo) == "" {
		return invalid("减免单号不能为空")
	}
	if !finite(row.OuterLineYuan) || row.OuterLineYuan < 0 {
		return invalid("外线费用无效")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var app InstallApplication
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&app, "id = ? AND plant_id = ?", row.AppID, row.PlantID).Error; err != nil {
			return err
		}
		if app.UserType != "小微企业" {
			return invalid("仅小微企业可申请三零服务减免")
		}
		var n int64
		if err := tx.Model(&FeeExemption{}).Where("app_id = ? AND plant_id = ?", row.AppID, row.PlantID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return invalid("该申请已有减免核销单")
		}
		row.Status = "待核销"
		return tx.Create(row).Error
	})
}
func reviewExemption(db *gorm.DB, id uint, plants []uint, reviewer string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row FeeExemption
		if err := httputil.ApplyPlantScope(tx.Model(&FeeExemption{}), "plant_id", plants).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待核销" {
			return invalid("减免核销单已处理")
		}
		if sameActor(actorID, row.ApplicantUserID, reviewer, row.Applicant) {
			return invalid("核销人与申请人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&FeeExemption{}), "plant_id", plants).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待核销").Updates(map[string]any{"status": "已核销", "reviewer": reviewer, "reviewer_user_id": actorID, "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("减免核销单状态已变化")
		}
		return nil
	})
}
