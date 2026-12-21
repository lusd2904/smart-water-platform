package smartfleet

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/model"
)

// fleetMu 使同进程的车辆状态变更串行，数据库行锁同时保护多实例派单。
var fleetMu sync.Mutex

type requestError struct{ message string }

func (e requestError) Error() string   { return e.message }
func invalid(message string) error     { return requestError{message: message} }
func finite(v float64) bool            { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func textValid(v string, max int) bool { return strings.TrimSpace(v) != "" && len([]rune(v)) <= max }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&Vehicle{}, &Dispatch{}, &FuelLog{}, &MaintRecord{})
}

func fleetTransaction(db *gorm.DB, fn func(*gorm.DB) error) error {
	fleetMu.Lock()
	defer fleetMu.Unlock()
	return db.Transaction(fn)
}

func lockedVehicle(tx *gorm.DB, id, plantID uint) (*Vehicle, error) {
	var v Vehicle
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, id).Error; err != nil {
		return nil, err
	}
	if v.PlantID != plantID {
		return nil, errForbidden
	}
	return &v, nil
}

func activeFaults(tx *gorm.DB, v *Vehicle) (int64, error) {
	var n int64
	err := tx.Model(&MaintRecord{}).Where("plant_id = ? AND vehicle_id = ? AND maint_type = ? AND closed = ?", v.PlantID, v.ID, "重大故障", false).Count(&n).Error
	return n, err
}

func activeDispatches(tx *gorm.DB, v *Vehicle) (int64, error) {
	var n int64
	err := tx.Model(&Dispatch{}).Where("vehicle_id = ? AND status = ?", v.ID, "出车中").Count(&n).Error
	return n, err
}

func normalizeVehicle(v *Vehicle) error {
	v.PlateNo = strings.TrimSpace(v.PlateNo)
	if !textValid(v.PlateNo, 32) || (v.VehicleType != "移动泵车" && v.VehicleType != "吸污车" && v.VehicleType != "送水车" && v.VehicleType != "工程抢修车") {
		return invalid("请填写车牌及有效的特种车辆类型")
	}
	if !finite(v.StdFuelPer100Km) || v.StdFuelPer100Km <= 0 || !finite(v.OdometerKm) || v.OdometerKm < 0 {
		return invalid("标准百公里油耗须为正数，里程须为非负数")
	}
	if v.InspectionDue.IsZero() || v.InsuranceDue.IsZero() {
		return invalid("请填写年检和保险到期时间")
	}
	return nil
}

func dispatchVehicle(db *gorm.DB, in *Dispatch, now time.Time) error {
	in.DispatchNo, in.Driver, in.TaskTitle = strings.TrimSpace(in.DispatchNo), strings.TrimSpace(in.Driver), strings.TrimSpace(in.TaskTitle)
	if in.PlantID == 0 || in.VehicleID == 0 || !textValid(in.DispatchNo, 64) || !textValid(in.Driver, 64) || !textValid(in.TaskTitle, 128) || !finite(in.StartKm) || in.StartKm < 0 {
		return invalid("请填写厂站、车辆、派单编号、驾驶员、任务和有效起始里程")
	}
	return fleetTransaction(db, func(tx *gorm.DB) error {
		v, err := lockedVehicle(tx, in.VehicleID, in.PlantID)
		if err != nil {
			return err
		}
		if v.InspectionDue.IsZero() || v.InspectionDue.Before(now) {
			return invalid("车辆年检已过期，禁止出车")
		}
		if v.InsuranceDue.IsZero() || v.InsuranceDue.Before(now) {
			return invalid("车辆保险已过期，禁止出车")
		}
		faults, err := activeFaults(tx, v)
		if err != nil {
			return err
		}
		if v.FaultLocked || faults > 0 || v.Status == "故障锁车" {
			return invalid("车辆存在未闭环重大故障或故障锁车标记，禁止出车")
		}
		if v.Status == "出车中" {
			return invalid("车辆当前正在出车，禁止重复派单")
		}
		if v.Status == "停用" {
			return invalid("车辆已停用，禁止出车")
		}
		if v.Status != "待命" {
			return invalid("车辆当前状态无效，禁止出车")
		}
		n, err := activeDispatches(tx, v)
		if err != nil {
			return err
		}
		if n > 0 {
			return invalid("车辆已有未归队派单，禁止重复派单")
		}
		if in.StartKm < v.OdometerKm {
			return invalid("出车起始里程不得小于车辆台账里程")
		}
		in.Base, in.EndKm, in.ReturnedAt = model.Base{}, 0, nil
		in.Status, in.DispatchedAt = "出车中", now
		if err := tx.Create(in).Error; err != nil {
			return err
		}
		return tx.Model(v).Update("status", "出车中").Error
	})
}

func createMaint(db *gorm.DB, in *MaintRecord) error {
	in.RecordNo, in.Description = strings.TrimSpace(in.RecordNo), strings.TrimSpace(in.Description)
	if in.PlantID == 0 || in.VehicleID == 0 || !textValid(in.RecordNo, 64) || !textValid(in.Description, 10000) || (in.MaintType != "保养" && in.MaintType != "小修" && in.MaintType != "重大故障") || !finite(in.Cost) || in.Cost < 0 {
		return invalid("请填写有效的维保编号、车辆、类型、说明和非负费用")
	}
	return fleetTransaction(db, func(tx *gorm.DB) error {
		v, err := lockedVehicle(tx, in.VehicleID, in.PlantID)
		if err != nil {
			return err
		}
		in.Base, in.Closed, in.Inspector, in.ClosedAt = model.Base{}, false, "", nil
		if err := tx.Create(in).Error; err != nil {
			return err
		}
		if in.MaintType == "重大故障" {
			return tx.Model(v).Updates(map[string]any{"fault_locked": true, "status": "故障锁车"}).Error
		}
		return nil
	})
}

func closeMaint(db *gorm.DB, id uint, plantIDs []uint, inspector string, now time.Time) error {
	inspector = strings.TrimSpace(inspector)
	return fleetTransaction(db, func(tx *gorm.DB) error {
		var row MaintRecord
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if !plantAllowed(plantIDs, row.PlantID) {
			return errForbidden
		}
		v, err := lockedVehicle(tx, row.VehicleID, row.PlantID)
		if err != nil {
			return err
		}
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if !textValid(inspector, 64) {
			return invalid("维保闭环必须填写验收人，且不得超过六十四字")
		}
		if row.Closed {
			return invalid("维保记录已闭环，请勿重复办理")
		}
		row.Closed, row.Inspector, row.ClosedAt = true, inspector, &now
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		if row.MaintType == "重大故障" {
			n, err := activeFaults(tx, v)
			if err != nil {
				return err
			}
			if n == 0 {
				return tx.Model(v).Updates(map[string]any{"fault_locked": false, "status": "待命"}).Error
			}
		}
		return nil
	})
}

func returnDispatch(db *gorm.DB, id uint, plantIDs []uint, endKm float64, now time.Time) error {
	return fleetTransaction(db, func(tx *gorm.DB) error {
		var row Dispatch
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if !plantAllowed(plantIDs, row.PlantID) {
			return errForbidden
		}
		v, err := lockedVehicle(tx, row.VehicleID, row.PlantID)
		if err != nil {
			return err
		}
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "出车中" {
			return invalid("该派单已归队或状态无效")
		}
		if !finite(endKm) || endKm < row.StartKm || endKm < v.OdometerKm {
			return invalid("归队里程必须为有效数值，且不得小于出车和台账里程")
		}
		row.EndKm, row.Status, row.ReturnedAt = endKm, "已归队", &now
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		n, err := activeFaults(tx, v)
		if err != nil {
			return err
		}
		locked := v.FaultLocked || n > 0
		status := "待命"
		if locked {
			status = "故障锁车"
		}
		return tx.Model(v).Updates(map[string]any{"odometer_km": endKm, "status": status, "fault_locked": locked}).Error
	})
}

func createFuel(db *gorm.DB, in *FuelLog) error {
	in.LogNo, in.Recorder = strings.TrimSpace(in.LogNo), strings.TrimSpace(in.Recorder)
	if in.PlantID == 0 || in.VehicleID == 0 || !textValid(in.LogNo, 64) || !textValid(in.Recorder, 64) || !finite(in.MileageDeltaKm) || !finite(in.ActualLiters) || !finite(in.UnitPrice) || in.MileageDeltaKm <= 0 || in.ActualLiters <= 0 || in.UnitPrice < 0 {
		return invalid("请填写车辆、单据编号、记录人及有效里程、油量和单价")
	}
	return fleetTransaction(db, func(tx *gorm.DB) error {
		v, err := lockedVehicle(tx, in.VehicleID, in.PlantID)
		if err != nil {
			return err
		}
		in.TheoryLiters = v.StdFuelPer100Km * in.MileageDeltaKm / 100
		if !finite(in.TheoryLiters) || in.TheoryLiters <= 0 {
			return invalid("车辆标准油耗或计算里程无效，请核实车辆台账")
		}
		in.DeviationPct = (in.ActualLiters - in.TheoryLiters) / in.TheoryLiters * 100
		in.Amount = math.Round(in.ActualLiters*in.UnitPrice*100) / 100
		if !finite(in.DeviationPct) || !finite(in.Amount) {
			return invalid("油量或单价过大，无法计算对账金额")
		}
		in.Status = "待结算"
		if in.DeviationPct > 25 {
			in.Status = "异常待核查"
		}
		in.Base, in.Reviewer, in.AuditNote, in.SettledAt = model.Base{}, "", "", nil
		return tx.Create(in).Error
	})
}

func settleFuel(db *gorm.DB, id uint, plantIDs []uint, reviewer, note string, now time.Time) (*FuelLog, error) {
	var row FuelLog
	err := fleetTransaction(db, func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if !plantAllowed(plantIDs, row.PlantID) {
			return errForbidden
		}
		if row.Status != "待结算" && row.Status != "异常待核查" {
			return invalid("该油单已结算或状态无效")
		}
		reviewer, note = strings.TrimSpace(reviewer), strings.TrimSpace(note)
		if len([]rune(reviewer)) > 64 || len([]rune(note)) > 1000 {
			return invalid("复核人不得超过六十四字，核查说明不得超过一千字")
		}
		if row.Status == "异常待核查" && (reviewer == "" || reviewer == strings.TrimSpace(row.Recorder) || note == "") {
			return invalid("异常油单结算须填写不同于记录人的复核人及核查说明")
		}
		row.Reviewer, row.AuditNote, row.Status, row.SettledAt = reviewer, note, "已结算", &now
		return tx.Save(&row).Error
	})
	return &row, err
}

func errorResponse(err error) (int, string) {
	var re requestError
	switch {
	case errors.Is(err, errForbidden):
		return 403, "无权访问该厂站数据"
	case errors.Is(err, gorm.ErrRecordNotFound):
		return 404, "记录不存在"
	case errors.As(err, &re):
		return 400, re.message
	default:
		return 500, "数据库操作失败，请稍后重试或核对单据编号是否重复"
	}
}
