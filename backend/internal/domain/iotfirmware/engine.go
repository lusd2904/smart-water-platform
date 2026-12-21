package iotfirmware

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"regexp"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }

var writeMu sync.Mutex
var sha256Pattern = regexp.MustCompile("^[0-9a-fA-F]{64}$")

func sameActor(id, other uint, name, otherName string) bool {
	return (id > 0 && other > 0 && id == other) || (strings.TrimSpace(name) != "" && strings.TrimSpace(otherName) != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(otherName)))
}
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&FirmwarePackage{}, &OtaRollout{}, &DeviceOtaJob{}, &FirmwareRollback{})
}
func CreatePackage(db *gorm.DB, row *FirmwarePackage) error {
	row.PkgCode = strings.TrimSpace(row.PkgCode)
	row.DeviceModel = strings.TrimSpace(row.DeviceModel)
	row.Version = strings.TrimSpace(row.Version)
	row.Sha256Hex = strings.TrimSpace(row.Sha256Hex)
	if !sha256Pattern.MatchString(row.Sha256Hex) {
		return invalid("SHA256必须为64位十六进制字符")
	}
	if row.PlantID == 0 || row.PkgCode == "" || row.DeviceModel == "" || row.Version == "" {
		return invalid("固件包信息不完整")
	}
	row.Status = "待审核"
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ReviewedAt = nil
	return db.Create(row).Error
}
func ReviewPackage(db *gorm.DB, id uint, plantIDs []uint, name string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p FirmwarePackage
		if e := httputil.ApplyPlantScope(tx.Model(&FirmwarePackage{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; e != nil {
			return e
		}
		if p.Status != "待审核" {
			return invalid("固件包当前状态不可审核")
		}
		if sameActor(actorID, p.UploaderUserID, name, p.Uploader) {
			return invalid("审核人必须与上传人不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&FirmwarePackage{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, "待审核").
			Updates(map[string]any{"status": "已可用", "reviewer": name, "reviewer_user_id": actorID, "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("固件包状态已变化，请刷新后重试")
		}
		return nil
	})
}
func CreateRollout(db *gorm.DB, row *OtaRollout) error {
	row.RolloutNo = strings.TrimSpace(row.RolloutNo)
	if row.GrayPct < 1 || row.GrayPct > 20 {
		return invalid("灰度比例必须在1%至20%之间")
	}
	if row.TotalDevices < 0 {
		return invalid("目标设备数不能为负数")
	}
	if row.PlantID == 0 || row.PackageID == 0 || row.RolloutNo == "" {
		return invalid("批次编号不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p FirmwarePackage
		if e := httputil.ApplyPlantScope(tx.Model(&FirmwarePackage{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&p, "id = ? AND plant_id = ?", row.PackageID, row.PlantID).Error; e != nil {
			return e
		}
		if p.Status != "已可用" {
			return invalid("仅已可用固件可创建升级批次")
		}
		now := time.Now()
		row.Status = "灰度中"
		row.StartedAt = &now
		row.SuccessCount = 0
		row.FailCount = 0
		row.FailRatePct = 0
		return tx.Create(row).Error
	})
}
func ExpandRollout(db *gorm.DB, id uint, plantIDs []uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r OtaRollout
		if e := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, id).Error; e != nil {
			return e
		}
		if r.Status != "灰度中" || r.FailRatePct > 5 {
			return invalid("仅失败率不超过5%的灰度批次可扩量")
		}
		res := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND fail_rate_pct <= ?", r.ID, r.PlantID, "灰度中", 5).
			Updates(map[string]any{"gray_pct": 100, "status": "全量中"})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("升级批次状态已变化，请刷新后重试")
		}
		return nil
	})
}
func RecordJob(db *gorm.DB, row *DeviceOtaJob) error {
	row.DeviceCode = strings.TrimSpace(row.DeviceCode)
	row.ErrorMsg = strings.TrimSpace(row.ErrorMsg)
	if row.Result != "成功" && row.Result != "失败" {
		return invalid("作业结果无效")
	}
	if row.PlantID == 0 || row.RolloutID == 0 || row.DeviceCode == "" {
		return invalid("设备编号不能为空")
	}
	now := time.Now()
	if row.ReportedAt == nil || row.ReportedAt.IsZero() {
		row.ReportedAt = &now
	} else if row.ReportedAt.After(now.Add(time.Minute)) {
		return invalid("上报时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r OtaRollout
		if e := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", []uint{row.PlantID}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, "id = ? AND plant_id = ?", row.RolloutID, row.PlantID).Error; e != nil {
			return e
		}
		prevStatus := r.Status
		if prevStatus != "灰度中" && prevStatus != "全量中" {
			return invalid("当前批次不接受作业上报")
		}
		if e := tx.Create(row).Error; e != nil {
			return e
		}
		if row.Result == "成功" {
			r.SuccessCount++
		} else {
			r.FailCount++
		}
		denom := r.SuccessCount + r.FailCount
		rate := 0.0
		if denom > 0 {
			rate = math.Round(float64(r.FailCount)/float64(denom)*10000) / 100
		}
		r.FailRatePct = rate
		if (denom >= 5 || (r.TotalDevices > 0 && denom >= r.TotalDevices)) && rate > 5 {
			r.Status = "熔断暂停"
		}
		res := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", []uint{row.PlantID}).
			Where("id = ? AND plant_id = ? AND status = ?", r.ID, r.PlantID, prevStatus).
			Updates(map[string]any{"success_count": r.SuccessCount, "fail_count": r.FailCount, "fail_rate_pct": r.FailRatePct, "status": r.Status})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("升级批次计数更新冲突")
		}
		return nil
	})
}
func CreateRollback(db *gorm.DB, row *FirmwareRollback) error {
	row.RollbackNo = strings.TrimSpace(row.RollbackNo)
	row.Reason = strings.TrimSpace(row.Reason)
	if row.PlantID == 0 || row.RolloutID == 0 || row.RollbackNo == "" || row.Reason == "" {
		return invalid("回滚单号与回滚原因不能为空")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var r OtaRollout
		if e := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&r, "id = ? AND plant_id = ?", row.RolloutID, row.PlantID).Error; e != nil {
			return e
		}
		if r.Status != "灰度中" && r.Status != "全量中" && r.Status != "熔断暂停" {
			return invalid("当前批次不可发起回滚")
		}
		row.Status = "待审批"
		row.Approver = ""
		row.ApproverUserID = 0
		row.ExecutedAt = nil
		return tx.Create(row).Error
	})
}
func ApproveRollback(db *gorm.DB, id uint, plantIDs []uint, name string, actorID uint) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var b FirmwareRollback
		if e := httputil.ApplyPlantScope(tx.Model(&FirmwareRollback{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, id).Error; e != nil {
			return e
		}
		if b.Status != "待审批" {
			return invalid("回滚单已处理")
		}
		if sameActor(actorID, b.ApplicantUserID, name, b.Applicant) {
			return invalid("审批人必须与申请人不同")
		}
		var r OtaRollout
		if e := httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&r, "id = ? AND plant_id = ?", b.RolloutID, b.PlantID).Error; e != nil {
			return e
		}
		if r.Status != "灰度中" && r.Status != "全量中" && r.Status != "熔断暂停" {
			return invalid("关联升级批次已回滚或当前状态不可回滚")
		}
		var p FirmwarePackage
		if e := httputil.ApplyPlantScope(tx.Model(&FirmwarePackage{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", r.PackageID, b.PlantID).Error; e != nil {
			return e
		}
		if p.Status != "已可用" && p.Status != "已锁定" {
			return invalid("关联固件包状态异常")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&FirmwareRollback{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", b.ID, b.PlantID, "待审批").
			Updates(map[string]any{"status": "已执行", "approver": name, "approver_user_id": actorID, "executed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("回滚单状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&OtaRollout{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status IN ?", r.ID, b.PlantID, []string{"灰度中", "全量中", "熔断暂停"}).
			Update("status", "已回滚")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("升级批次状态已变化，请刷新后重试")
		}
		res = httputil.ApplyPlantScope(tx.Model(&FirmwarePackage{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status IN ?", p.ID, b.PlantID, []string{"已可用", "已锁定"}).
			Update("status", "已锁定")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("固件包状态已变化，请刷新后重试")
		}
		return nil
	})
}
