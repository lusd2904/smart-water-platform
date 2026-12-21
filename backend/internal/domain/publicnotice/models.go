package publicnotice

import (
	"swplatform/internal/model"
	"time"
)

type QualityReport struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ReportNo       string     `gorm:"size:64;index" json:"reportNo"`
	PeriodMonth    string     `gorm:"size:16" json:"periodMonth"`
	WaterType      string     `gorm:"size:24" json:"waterType"`
	TotalCount     int        `json:"totalCount"`
	PassedCount    int        `json:"passedCount"`
	PassRatePct    float64    `json:"passRatePct"`
	Preparer       string     `gorm:"size:64" json:"preparer"`
	PreparerUserID uint       `json:"preparerUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	PublishedAt    *time.Time `json:"publishedAt"`
}

func (QualityReport) TableName() string { return "t69_wp_quality_reports" }

type OutageNotice struct {
	model.Base
	PlantID       uint      `gorm:"index" json:"plantId"`
	NoticeNo      string    `gorm:"size:64;index" json:"noticeNo"`
	NoticeType    string    `gorm:"size:24" json:"noticeType"`
	AffectedArea  string    `gorm:"size:240" json:"affectedArea"`
	RepairOrderNo string    `gorm:"size:64" json:"repairOrderNo"`
	NotifyAt      time.Time `json:"notifyAt"`
	StartAt       time.Time `json:"startAt"`
	EndAt         time.Time `json:"endAt"`
	Publisher     string    `gorm:"size:64" json:"publisher"`
	Status        string    `gorm:"size:16;index" json:"status"`
}

func (OutageNotice) TableName() string { return "t69_wp_outage_notices" }

type RestoreLog struct {
	model.Base
	PlantID        uint      `gorm:"index" json:"plantId"`
	NoticeID       uint      `gorm:"index" json:"noticeId"`
	RestoreNo      string    `gorm:"size:64" json:"restoreNo"`
	Operator       string    `gorm:"size:64" json:"operator"`
	OperatorUserID uint      `json:"operatorUserId"`
	Note           string    `gorm:"type:text" json:"note"`
	RestoredAt     time.Time `json:"restoredAt"`
}

func (RestoreLog) TableName() string { return "t69_wp_restore_logs" }

type PublicFeedback struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	NoticeID       uint       `gorm:"index" json:"noticeId"`
	FeedbackNo     string     `gorm:"size:64;index" json:"feedbackNo"`
	Satisfaction   string     `gorm:"size:16" json:"satisfaction"`
	Comment        string     `gorm:"type:text" json:"comment"`
	Handler        string     `gorm:"size:64" json:"handler"`
	HandlerUserID  uint       `json:"handlerUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (PublicFeedback) TableName() string { return "t69_wp_feedbacks" }
