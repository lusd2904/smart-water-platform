package aivoiceops

import (
	"swplatform/internal/model"
	"time"
)

const (
	SceneOutageNotice = "停水抢修通知"
	SceneBillReminder = "水费账单提醒"
	SceneQualityVisit = "水质公开回访"
	SceneFloodAlert   = "应急防汛叫应"

	ScriptStatusPending  = "待审签"
	ScriptStatusActive   = "已生效"
	ScriptStatusTripped  = "投诉熔断停呼"
	ScriptStatusRejected = "已驳回"

	TaskStatusDispatched = "已下发"
	TaskStatusCancelled  = "已取消"

	SeverityMinor = "一般建议"
	SeverityMajor = "重大骚扰或幻觉"

	ComplaintStatusPending = "待核查"
	ComplaintStatusClosed  = "已核销闭环"

	ResumeStatusPending  = "待审批"
	ResumeStatusApproved = "已核准复呼"
	ResumeStatusRejected = "已驳回"

	MinScriptRuneLen   = 20
	MaxScriptRuneLen   = 500
	DayWindowStartHour = 8
	DayWindowEndHour   = 21
)

// VoiceScript 水务 96xxx AI 语音外呼话术模板与日配额台账。
type VoiceScript struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ScriptCode       string     `gorm:"size:64;uniqueIndex" json:"scriptCode"`
	SceneType        string     `gorm:"size:32;index" json:"sceneType"`
	Content          string     `gorm:"type:text" json:"content"`
	CharLen          int        `json:"charLen"`
	DailyCap         int        `json:"dailyCap"`
	UsedToday        int        `json:"usedToday"`
	Status           string     `gorm:"size:24;index" json:"status"`
	LastLockID       uint       `gorm:"index" json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
	Approver         string     `gorm:"size:64" json:"approver"`
	ApproverUserID   uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt       *time.Time `json:"approvedAt"`
	ReviewNote       string     `gorm:"type:text" json:"reviewNote"`
}

func (VoiceScript) TableName() string { return "t85_av_scripts" }

// OutboundTask 批量 AI 语音外呼任务单。
type OutboundTask struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TaskNo         string     `gorm:"size:64;uniqueIndex" json:"taskNo"`
	ScriptID       uint       `gorm:"index" json:"scriptId"`
	TargetCount    int        `json:"targetCount"`
	CallWindowHour int        `json:"callWindowHour"`
	ScheduledAt    *time.Time `json:"scheduledAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
}

func (OutboundTask) TableName() string { return "t85_av_tasks" }

// CallComplaint 市民骚扰、误呼或 AI 幻觉投诉单。
type CallComplaint struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ComplaintNo    string     `gorm:"size:64;uniqueIndex" json:"complaintNo"`
	ScriptID       uint       `gorm:"index" json:"scriptId"`
	TaskID         uint       `gorm:"index" json:"taskId"`
	Severity       string     `gorm:"size:32;index" json:"severity"`
	Detail         string     `gorm:"type:text" json:"detail"`
	ReportedAt     *time.Time `json:"reportedAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Closer         string     `gorm:"size:64" json:"closer"`
	CloserUserID   uint       `gorm:"index" json:"closerUserId"`
	ClosedAt       *time.Time `json:"closedAt"`
	CloseNote      string     `gorm:"type:text" json:"closeNote"`
}

func (CallComplaint) TableName() string { return "t85_av_complaints" }

// ScriptResumeReq 熔断话术整改复呼审批单。
type ScriptResumeReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	ScriptID       uint       `gorm:"index" json:"scriptId"`
	RectifyNote    string     `gorm:"type:text" json:"rectifyNote"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ReviewNote     string     `gorm:"type:text" json:"reviewNote"`
}

func (ScriptResumeReq) TableName() string { return "t85_av_resumes" }
