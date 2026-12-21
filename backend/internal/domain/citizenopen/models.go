package citizenopen

import (
	"swplatform/internal/model"
	"time"
)

// OpenSession 水厂公众开放日场次主档。
type OpenSession struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SessionCode    string     `gorm:"size:64;uniqueIndex" json:"sessionCode"`
	Title          string     `gorm:"size:128" json:"title"`
	OpenDate       *time.Time `json:"openDate"`
	MaxCapacity    int        `json:"maxCapacity"`
	RemainingSeats int        `json:"remainingSeats"`
	LeadGuide      string     `gorm:"size:64" json:"leadGuide"`
	Status         string     `gorm:"size:24;index" json:"status"`
}

func (OpenSession) TableName() string { return "t80_co_sessions" }

// OpenBooking 水厂公众开放日团体预约记录。
type OpenBooking struct {
	model.Base
	PlantID       uint       `gorm:"index" json:"plantId"`
	SessionID     uint       `gorm:"index" json:"sessionId"`
	BookingNo     string     `gorm:"size:64;uniqueIndex" json:"bookingNo"`
	GroupName     string     `gorm:"size:128" json:"groupName"`
	ContactName   string     `gorm:"size:64" json:"contactName"`
	ContactPhone  string     `gorm:"size:32" json:"contactPhone"`
	VisitorCount  int        `json:"visitorCount"`
	HasMinors     bool       `json:"hasMinors"`
	BookedAt      *time.Time `json:"bookedAt"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `gorm:"index" json:"creatorUserId"`
	Status        string     `gorm:"size:24;index" json:"status"`
}

func (OpenBooking) TableName() string { return "t80_co_bookings" }

// SafetyBriefSignoff 开放日参观安全告知与放行双签单。
type SafetyBriefSignoff struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	SessionID       uint       `gorm:"index" json:"sessionId"`
	SignoffNo       string     `gorm:"size:64;uniqueIndex" json:"signoffNo"`
	SafetyChecklist string     `gorm:"type:text" json:"safetyChecklist"`
	PPEVerified     bool       `json:"ppeVerified"`
	MinorEscortOk   bool       `json:"minorEscortOk"`
	Proposer        string     `gorm:"size:64" json:"proposer"`
	ProposerUserID  uint       `gorm:"index" json:"proposerUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"`
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (SafetyBriefSignoff) TableName() string { return "t80_co_signoffs" }

// OpenFeedback 开放日科普满意度回访记录。
type OpenFeedback struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	SessionID      uint       `gorm:"index" json:"sessionId"`
	FeedbackNo     string     `gorm:"size:64;uniqueIndex" json:"feedbackNo"`
	BookingID      uint       `gorm:"index" json:"bookingId"`
	Rating         int        `json:"rating"`
	Comment        string     `gorm:"type:text" json:"comment"`
	SubmittedAt    *time.Time `json:"submittedAt"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ArchivedAt     *time.Time `json:"archivedAt"`
}

func (OpenFeedback) TableName() string { return "t80_co_feedbacks" }
