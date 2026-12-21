package damtelemetry

import (
	"swplatform/internal/model"
	"time"
)

const (
	MetricSeepagePressure   = "渗压"
	MetricHorizDisplacement = "水平位移"
	MetricSettlement        = "沉降"
	MetricSeepageFlow       = "渗流量"

	SensorStatusNormal    = "正常监测"
	SensorStatusRedLocked = "红警锁定"
	SensorStatusDisabled  = "停用"

	AlarmStatusOpen   = "红警待核"
	AlarmStatusClosed = "已销警"

	ArchiveStatusPending = "待双签"
	ArchiveStatusLocked  = "已锁定"
)

// DamSensor 水库大坝安全监测测点台账。
type DamSensor struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	SensorCode    string     `gorm:"size:64;uniqueIndex" json:"sensorCode"`
	SensorName    string     `gorm:"size:128" json:"sensorName"`
	MetricType    string     `gorm:"size:24;index" json:"metricType"`
	WarnThreshold float64    `json:"warnThreshold"`
	RedThreshold  float64    `json:"redThreshold"`
	LastAlarmID   uint       `gorm:"index" json:"lastAlarmId"`
	LastAlarmAt   *time.Time `json:"lastAlarmAt"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (DamSensor) TableName() string { return "t79_dt_sensors" }

// SensorReading 大坝测点自动遥测与人工复测读数记录。
type SensorReading struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SensorID       uint       `gorm:"index" json:"sensorId"`
	ReadingNo      string     `gorm:"size:64;uniqueIndex" json:"readingNo"`
	Value          float64    `json:"value"`
	IsManualCheck  bool       `json:"isManualCheck"`
	Passed         bool       `json:"passed"`
	MeasuredAt     *time.Time `json:"measuredAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (SensorReading) TableName() string { return "t79_dt_readings" }

// DamAlarm 大坝超限红警与人工复测异人双签销警单。
type DamAlarm struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SensorID       uint       `gorm:"index" json:"sensorId"`
	ReadingID      uint       `gorm:"index" json:"readingId"`
	AlarmNo        string     `gorm:"size:64;uniqueIndex" json:"alarmNo"`
	PeakValue      float64    `json:"peakValue"`
	CloseNote      string     `gorm:"type:text" json:"closeNote"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (DamAlarm) TableName() string { return "t79_dt_alarms" }

// QuarterArchive 大坝安全监测季度归档双签台账。
type QuarterArchive struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t79_dt_arch_pq,priority:1" json:"plantId"`
	Quarter        string     `gorm:"size:16;uniqueIndex:ux_t79_dt_arch_pq,priority:2" json:"quarter"`
	ArchiveNo      string     `gorm:"size:64;uniqueIndex" json:"archiveNo"`
	ReadingCount   int        `json:"readingCount"`
	OpenAlarmCount int        `json:"openAlarmCount"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	LockedAt       *time.Time `json:"lockedAt"`
}

func (QuarterArchive) TableName() string { return "t79_dt_archives" }
