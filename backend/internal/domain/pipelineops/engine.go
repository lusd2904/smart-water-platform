package pipelineops

import (
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/httputil"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var ingestMu sync.Mutex

func samePerson(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&ExcavationPermit{}, &PressureTest{}, &WatertightTest{}, &GisIntake{})
}

func validateExcavation(v *ExcavationPermit) error {
	v.PermitNo, v.ProjectName, v.RoadSection, v.Builder, v.Supervisor = strings.TrimSpace(v.PermitNo), strings.TrimSpace(v.ProjectName), strings.TrimSpace(v.RoadSection), strings.TrimSpace(v.Builder), strings.TrimSpace(v.Supervisor)
	v.PipeBriefed = strings.TrimSpace(v.PipeBriefed)
	if v.PermitNo == "" || v.ProjectName == "" || v.RoadSection == "" || v.PipeBriefed == "" || v.Builder == "" || v.StartDate.IsZero() || v.EndDate.Before(v.StartDate) {
		return invalid("请填写完整开挖许可信息和有效施工日期")
	}
	if v.Status == "" {
		v.Status = "申报中"
	}
	if v.Status != "申报中" && v.Status != "已批准" && v.Status != "已完工" {
		return invalid("开挖许可状态无效")
	}
	return nil
}
func createPressure(db *gorm.DB, v *PressureTest) error {
	v.TestNo, v.PipeSection, v.Tester = strings.TrimSpace(v.TestNo), strings.TrimSpace(v.PipeSection), strings.TrimSpace(v.Tester)
	if v.TestNo == "" || v.PipeSection == "" || v.Tester == "" || v.DesignPressureMPa <= 0 || v.TestPressureMPa < 0 || v.Drop10MinMPa < 0 {
		return invalid("请填写有效打压试验数据")
	}
	var permit ExcavationPermit
	if err := httputil.ApplyPlantScope(db.Model(&ExcavationPermit{}), "plant_id", []uint{v.PlantID}).Where("id = ? AND plant_id = ?", v.ExcavationID, v.PlantID).First(&permit).Error; err != nil {
		return err
	}
	v.Passed = v.TestPressureMPa >= max(1.5*v.DesignPressureMPa, 0.9) && v.Drop10MinMPa <= 0.05
	if v.TestedAt.IsZero() {
		v.TestedAt = time.Now()
	}
	return db.Create(v).Error
}
func createWatertight(db *gorm.DB, v *WatertightTest) error {
	v.TestNo, v.PipeSection, v.Tester = strings.TrimSpace(v.TestNo), strings.TrimSpace(v.PipeSection), strings.TrimSpace(v.Tester)
	if v.TestNo == "" || v.PipeSection == "" || v.Tester == "" || v.AllowedLeakM3 < 0 || v.MeasuredLeakM3 < 0 {
		return invalid("请填写有效闭水试验数据")
	}
	var permit ExcavationPermit
	if err := httputil.ApplyPlantScope(db.Model(&ExcavationPermit{}), "plant_id", []uint{v.PlantID}).Where("id = ? AND plant_id = ?", v.ExcavationID, v.PlantID).First(&permit).Error; err != nil {
		return err
	}
	v.Passed = v.MeasuredLeakM3 <= v.AllowedLeakM3
	if v.TestedAt.IsZero() {
		v.TestedAt = time.Now()
	}
	return db.Create(v).Error
}
func Ingest(db *gorm.DB, id uint, plantIDs []uint) error {
	ingestMu.Lock()
	defer ingestMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var row GisIntake
		q := httputil.ApplyPlantScope(tx.Model(&GisIntake{}), "plant_id", plantIDs)
		if err := q.First(&row, id).Error; err != nil {
			return err
		}
		if row.PlantID == 0 || !httputil.ContainsPlant(plantIDs, row.PlantID) {
			return requestError{403, "无权访问该厂站数据"}
		}
		if row.Status != "待入库" {
			return invalid("该移交记录已处理，不能重复入库")
		}
		if strings.TrimSpace(row.Supervisor) == "" || strings.TrimSpace(row.Builder) == "" || samePerson(row.Supervisor, row.Builder) {
			return invalid("移交复核人必须填写且不得与施工方相同")
		}
		var passed bool
		var err error
		if row.TestType == "打压" {
			var v PressureTest
			err = httputil.ApplyPlantScope(tx.Model(&PressureTest{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", row.TestID, row.PlantID).First(&v).Error
			passed = v.Passed
		} else if row.TestType == "闭水" {
			var v WatertightTest
			err = httputil.ApplyPlantScope(tx.Model(&WatertightTest{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ?", row.TestID, row.PlantID).First(&v).Error
			passed = v.Passed
		} else {
			return invalid("试验类型无效")
		}
		if err != nil {
			return err
		}
		if !passed {
			return invalid("关联试验未通过，禁止竣工入库")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&GisIntake{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待入库").Updates(map[string]any{"status": "已入库", "ingested_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("记录状态已变化，不能重复入库")
		}
		return nil
	})
}
