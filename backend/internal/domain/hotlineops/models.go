package hotlineops

import (
	"swplatform/internal/model"
	"time"
)

type HotlineTicket struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TicketNo       string     `gorm:"size:64;uniqueIndex" json:"ticketNo"`
	Channel        string     `gorm:"size:16;index" json:"channel"`
	IssueType      string     `gorm:"size:24;index" json:"issueType"`
	CallerDesc     string     `gorm:"type:text" json:"callerDesc"`
	SlaHours       int        `json:"slaHours"`
	DueAt          *time.Time `json:"dueAt"`
	Receiver       string     `gorm:"size:64" json:"receiver"`
	ReceiverUserID uint       `gorm:"index" json:"receiverUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
}

func (HotlineTicket) TableName() string { return "t74_hl_tickets" }

type TicketDispatch struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	TicketID         uint       `gorm:"index" json:"ticketId"`
	DispatchNo       string     `gorm:"size:64;uniqueIndex" json:"dispatchNo"`
	TeamName         string     `gorm:"size:64" json:"teamName"`
	Escalated        bool       `gorm:"index" json:"escalated"`
	Dispatcher       string     `gorm:"size:64" json:"dispatcher"`
	DispatcherUserID uint       `gorm:"index" json:"dispatcherUserId"`
	Resolver         string     `gorm:"size:64" json:"resolver"`
	ResolverUserID   uint       `gorm:"index" json:"resolverUserId"`
	ResultNote       string     `gorm:"type:text" json:"resultNote"`
	Status           string     `gorm:"size:16;index" json:"status"`
	DispatchedAt     *time.Time `json:"dispatchedAt"`
	FinishedAt       *time.Time `json:"finishedAt"`
}

func (TicketDispatch) TableName() string { return "t74_hl_dispatches" }

type CitizenCallback struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TicketID       uint       `gorm:"index" json:"ticketId"`
	CallbackNo     string     `gorm:"size:64;uniqueIndex" json:"callbackNo"`
	Satisfaction   string     `gorm:"size:16;index" json:"satisfaction"`
	Comment        string     `gorm:"type:text" json:"comment"`
	Caller         string     `gorm:"size:64" json:"caller"`
	CallerUserID   uint       `gorm:"index" json:"callerUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:16;index" json:"status"`
	CalledAt       *time.Time `json:"calledAt"`
	ArchivedAt     *time.Time `json:"archivedAt"`
}

func (CitizenCallback) TableName() string { return "t74_hl_callbacks" }

type SlaEval struct {
	model.Base
	PlantID          uint       `gorm:"uniqueIndex:ux_t74_hl_sla_pm,priority:1" json:"plantId"`
	PeriodMonth      string     `gorm:"size:7;uniqueIndex:ux_t74_hl_sla_pm,priority:2" json:"periodMonth"`
	TotalCount       int        `json:"totalCount"`
	OnTimeCount      int        `json:"onTimeCount"`
	OnTimeRatePct    float64    `json:"onTimeRatePct"`
	SatisfiedRatePct float64    `json:"satisfiedRatePct"`
	ReworkRatePct    float64    `json:"reworkRatePct"`
	Calculator       string     `gorm:"size:64" json:"calculator"`
	CalculatorUserID uint       `gorm:"index" json:"calculatorUserId"`
	Reviewer         string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID   uint       `gorm:"index" json:"reviewerUserId"`
	Status           string     `gorm:"size:16;index" json:"status"`
	ReviewedAt       *time.Time `json:"reviewedAt"`
}

func (SlaEval) TableName() string { return "t74_hl_sla_evals" }
