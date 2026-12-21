package iotfirmware

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if e := tx.Order("id").Limit(2).Find(&plants).Error; e != nil {
			return e
		}
		now := time.Now()
		for i, p := range plants {
			suffix := fmt.Sprintf("%02d", i+1)
			pkg := FirmwarePackage{PlantID: p.ID, PkgCode: "FW-IOT-" + suffix, DeviceModel: "水质遥测终端", Version: "2.6." + suffix, Sha256Hex: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Uploader: "固件管理员", UploaderUserID: uint(710 + i), Reviewer: "安全审核员", ReviewerUserID: uint(720 + i), Status: "已可用", ReviewedAt: &now}
			if e := tx.Unscoped().Where("plant_id = ? AND pkg_code = ?", p.ID, pkg.PkgCode).Attrs(pkg).FirstOrCreate(&FirmwarePackage{}).Error; e != nil {
				return e
			}
			var got FirmwarePackage
			if e := tx.Where("plant_id = ? AND pkg_code = ?", p.ID, pkg.PkgCode).First(&got).Error; e != nil {
				return e
			}
			r := OtaRollout{PlantID: p.ID, PackageID: got.ID, RolloutNo: "OTA-IOT-" + suffix, GrayPct: 10, TotalDevices: 20, SuccessCount: 8, FailCount: 0, FailRatePct: 0, Creator: "设备运维员", CreatorUserID: uint(730 + i), Status: "灰度中", StartedAt: &now}
			if e := tx.Unscoped().Where("plant_id = ? AND rollout_no = ?", p.ID, r.RolloutNo).Attrs(r).FirstOrCreate(&OtaRollout{}).Error; e != nil {
				return e
			}
			var rr OtaRollout
			if e := tx.Where("plant_id = ? AND rollout_no = ?", p.ID, r.RolloutNo).First(&rr).Error; e != nil {
				return e
			}
			j := DeviceOtaJob{PlantID: p.ID, RolloutID: rr.ID, DeviceCode: "IOT-TERM-" + suffix, Result: "成功", ReportedAt: &now}
			if e := tx.Unscoped().Where("plant_id = ? AND rollout_id = ? AND device_code = ?", p.ID, rr.ID, j.DeviceCode).Attrs(j).FirstOrCreate(&DeviceOtaJob{}).Error; e != nil {
				return e
			}
			b := FirmwareRollback{PlantID: p.ID, RolloutID: rr.ID, RollbackNo: "RB-IOT-" + suffix, Reason: "首批灰度演练审批记录", Applicant: "现场值班员", ApplicantUserID: uint(740 + i), Status: "待审批"}
			if e := tx.Unscoped().Where("plant_id = ? AND rollback_no = ?", p.ID, b.RollbackNo).Attrs(b).FirstOrCreate(&FirmwareRollback{}).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
