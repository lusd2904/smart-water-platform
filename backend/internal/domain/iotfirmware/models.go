package iotfirmware

import (
	"swplatform/internal/model"
	"time"
)

type FirmwarePackage struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PkgCode        string     `gorm:"size:64;uniqueIndex" json:"pkgCode"`
	DeviceModel    string     `gorm:"size:64" json:"deviceModel"`
	Version        string     `gorm:"size:32" json:"version"`
	Sha256Hex      string     `gorm:"size:64" json:"sha256Hex"`
	Uploader       string     `gorm:"size:64" json:"uploader"`
	UploaderUserID uint       `gorm:"index" json:"uploaderUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (FirmwarePackage) TableName() string { return "t75_fw_packages" }

type OtaRollout struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	PackageID     uint       `gorm:"index" json:"packageId"`
	RolloutNo     string     `gorm:"size:64;uniqueIndex" json:"rolloutNo"`
	GrayPct       int        `json:"grayPct"`
	TotalDevices  int        `json:"totalDevices"`
	SuccessCount  int        `json:"successCount"`
	FailCount     int        `json:"failCount"`
	FailRatePct   float64    `json:"failRatePct"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Status        string     `gorm:"size:24;index" json:"status"`
	StartedAt     *time.Time `json:"startedAt"`
}

func (OtaRollout) TableName() string { return "t75_fw_rollouts" }

type DeviceOtaJob struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	RolloutID  uint       `gorm:"index" json:"rolloutId"`
	DeviceCode string     `gorm:"size:64;index" json:"deviceCode"`
	Result     string     `gorm:"size:16;index" json:"result"`
	ErrorMsg   string     `gorm:"type:text" json:"errorMsg"`
	ReportedAt *time.Time `json:"reportedAt"`
}

func (DeviceOtaJob) TableName() string { return "t75_fw_device_jobs" }

type FirmwareRollback struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	RolloutID       uint       `gorm:"index" json:"rolloutId"`
	RollbackNo      string     `gorm:"size:64;uniqueIndex" json:"rollbackNo"`
	Reason          string     `gorm:"type:text" json:"reason"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ExecutedAt      *time.Time `json:"executedAt"`
}

func (FirmwareRollback) TableName() string { return "t75_fw_rollbacks" }
