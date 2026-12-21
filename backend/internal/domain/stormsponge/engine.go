package stormsponge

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

var (
	archiveMu sync.Mutex
	closeMu   sync.Mutex
)

func finiteNonNegative(v float64) bool {
	return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func CalculateRunoff(hardArea, greenArea, hardCoeff, greenCoeff float64) (composite, control float64, err error) {
	if !finiteNonNegative(hardArea) || !finiteNonNegative(greenArea) || hardArea+greenArea <= 0 ||
		hardCoeff < 0 || hardCoeff > 1 || greenCoeff < 0 || greenCoeff > 1 ||
		math.IsNaN(hardCoeff) || math.IsNaN(greenCoeff) || math.IsInf(hardCoeff, 0) || math.IsInf(greenCoeff, 0) {
		return 0, 0, invalid("硬化面积、绿地面积及径流系数参数无效")
	}
	composite = httputil.Round2((hardArea*hardCoeff + greenArea*greenCoeff) / (hardArea + greenArea))
	control = httputil.Round2((1 - composite) * 100)
	return composite, control, nil
}

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&SpongeProject{}, &RunoffCheck{}, &WaterlogPoint{}, &RectifyPlan{})
}

func CreateRunoffCheck(db *gorm.DB, row *RunoffCheck) error {
	if db == nil || row == nil {
		return errors.New("数据库或核查记录不能为空")
	}
	if row.PlantID == 0 || row.ProjectID == 0 {
		return invalid("厂站和海绵项目不能为空")
	}
	var project SpongeProject
	if err := db.Where("id = ? AND plant_id = ?", row.ProjectID, row.PlantID).First(&project).Error; err != nil {
		return err
	}
	composite, control, err := CalculateRunoff(row.HardAreaHa, row.GreenAreaHa, row.HardCoeff, row.GreenCoeff)
	if err != nil {
		return err
	}
	row.CompositeCoeff, row.ActualControlPct = composite, control
	row.Passed = control >= project.TargetControlPct
	if strings.TrimSpace(row.CheckNo) == "" {
		return invalid("核查编号不能为空")
	}
	if row.CheckedAt.IsZero() {
		row.CheckedAt = time.Now()
	}
	row.ID = 0
	return db.Create(row).Error
}

func ArchiveProject(db *gorm.DB, id uint, plantIDs []uint) error {
	if id == 0 || len(plantIDs) == 0 {
		return requestError{403, "无权访问该厂站数据"}
	}
	archiveMu.Lock()
	defer archiveMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var project SpongeProject
		q := httputil.ApplyPlantScope(tx.Model(&SpongeProject{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&project, id).Error; err != nil {
			return err
		}
		if project.Status != "建设中" {
			return invalid("海绵项目不是建设中状态，不能归档")
		}
		var passed int64
		if err := tx.Model(&RunoffCheck{}).Where("plant_id = ? AND project_id = ? AND passed = ?", project.PlantID, project.ID, true).Count(&passed).Error; err != nil {
			return err
		}
		if passed < 1 {
			return invalid("海绵项目至少需要一条达标径流核查记录")
		}
		var latest RunoffCheck
		if err := tx.Where("plant_id = ? AND project_id = ?", project.PlantID, project.ID).Order("checked_at DESC, id DESC").First(&latest).Error; err != nil {
			return err
		}
		if !latest.Passed {
			return invalid("最新径流核查未达标，禁止项目归档")
		}
		now := time.Now()
		res := tx.Model(&project).Where("status = ?", "建设中").Updates(map[string]any{"status": "已归档", "archived_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("海绵项目状态已变化，不能重复归档")
		}
		return nil
	})
}

func CloseRectifyPlan(db *gorm.DB, id uint, verifier string, rainMM, depthCM float64, plantIDs []uint) error {
	if id == 0 || len(plantIDs) == 0 {
		return requestError{403, "无权访问该厂站数据"}
	}
	closeMu.Lock()
	defer closeMu.Unlock()
	verifier = strings.TrimSpace(verifier)
	return db.Transaction(func(tx *gorm.DB) error {
		var plan RectifyPlan
		q := httputil.ApplyPlantScope(tx.Model(&RectifyPlan{}), "plant_id", plantIDs)
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&plan, id).Error; err != nil {
			return err
		}
		if plan.Status != "整改中" {
			return invalid("整改方案不是整改中状态，不能销号")
		}
		var point WaterlogPoint
		pq := httputil.ApplyPlantScope(tx.Model(&WaterlogPoint{}), "plant_id", plantIDs)
		if err := pq.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", plan.PointID, plan.PlantID).First(&point).Error; err != nil {
			return err
		}
		if point.Status != "整治中" {
			return invalid("积水点不是整治中状态，不能销号")
		}
		if rainMM < 50 || math.IsNaN(rainMM) || math.IsInf(rainMM, 0) || depthCM < 0 || depthCM > 15 || math.IsNaN(depthCM) || math.IsInf(depthCM, 0) {
			return invalid("暴雨复核须达到50毫米且最大积水深度应在0至15厘米")
		}
		if verifier == "" || strings.EqualFold(verifier, strings.TrimSpace(plan.Owner)) {
			return invalid("复核人不能为空且不得与整改责任人相同")
		}
		now := time.Now()
		res := tx.Model(&plan).Where("status = ?", "整改中").Updates(map[string]any{"verifier": verifier, "verify_rain_mm": rainMM, "max_depth_cm": depthCM, "status": "已销号", "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("整改方案状态已变化，不能重复销号")
		}
		return tx.Model(&point).Update("status", "已销号").Error
	})
}

func archiveProject(db *gorm.DB, id uint, plantIDs []uint) error {
	return ArchiveProject(db, id, plantIDs)
}
func closeRectifyPlan(db *gorm.DB, id uint, verifier string, rainMM, depthCM float64, plantIDs []uint) error {
	return CloseRectifyPlan(db, id, verifier, rainMM, depthCM, plantIDs)
}
