package shiftdispatch

import (
	"swplatform/internal/model"
	"time"
)

type ShiftHandover struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	HandoverNo     string     `gorm:"size:64;uniqueIndex" json:"handoverNo"`
	ShiftCode      string     `gorm:"size:24" json:"shiftCode"`
	Summary        string     `gorm:"type:text" json:"summary"`
	OpenRedFlags   int        `json:"openRedFlags"`
	HandoverBy     string     `gorm:"size:64" json:"handoverBy"`
	HandoverUserID uint       `gorm:"index" json:"handoverUserId"`
	Receiver       string     `gorm:"size:64" json:"receiver"`
	ReceiverUserID uint       `gorm:"index" json:"receiverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	HandoverAt     *time.Time `json:"handoverAt"`
	ReceivedAt     *time.Time `json:"receivedAt"`
}

func (ShiftHandover) TableName() string { return "t75_sd_handovers" }

type EventBulletin struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	BulletinNo     string     `gorm:"size:64;uniqueIndex" json:"bulletinNo"`
	Stage          string     `gorm:"size:16" json:"stage"`
	Severity       string     `gorm:"size:16;index" json:"severity"`
	OccurredAt     *time.Time `json:"occurredAt"`
	ReportedAt     *time.Time `json:"reportedAt"`
	Overdue        bool       `gorm:"index" json:"overdue"`
	Title          string     `gorm:"size:160" json:"title"`
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
}

func (EventBulletin) TableName() string { return "t75_sd_bulletins" }

type DispatchDirective struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	DirectiveNo    string     `gorm:"size:64;uniqueIndex" json:"directiveNo"`
	TargetUnit     string     `gorm:"size:128" json:"targetUnit"`
	Content        string     `gorm:"type:text" json:"content"`
	Issuer         string     `gorm:"size:64" json:"issuer"`
	IssuerUserID   uint       `gorm:"index" json:"issuerUserId"`
	Acceptor       string     `gorm:"size:64" json:"acceptor"`
	AcceptorUserID uint       `gorm:"index" json:"acceptorUserId"`
	Executor       string     `gorm:"size:64" json:"executor"`
	ExecutorUserID uint       `gorm:"index" json:"executorUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	DueAt          *time.Time `json:"dueAt"`
	AcceptedAt     *time.Time `json:"acceptedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
}

func (DispatchDirective) TableName() string { return "t75_sd_directives" }

type DutyEscalation struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	DirectiveID   uint       `gorm:"index" json:"directiveId"`
	EscalationNo  string     `gorm:"size:64;uniqueIndex" json:"escalationNo"`
	Level         string     `gorm:"size:16;index" json:"level"`
	Reason        string     `gorm:"type:text" json:"reason"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Closer        string     `gorm:"size:64" json:"closer"`
	CloserUserID  uint       `gorm:"index" json:"closerUserId"`
	Conclusion    string     `gorm:"type:text" json:"conclusion"`
	Status        string     `gorm:"size:24;index" json:"status"`
	ClosedAt      *time.Time `json:"closedAt"`
}

func (DutyEscalation) TableName() string { return "t75_sd_escalations" }
