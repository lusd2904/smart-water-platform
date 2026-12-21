package watersafety

import "time"

type SecurityCheck struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	PlantID    uint       `gorm:"index;not null" json:"plantId"`
	CheckNo    string     `gorm:"size:64;not null" json:"checkNo"`
	AreaName   string     `gorm:"size:120;not null" json:"areaName"`
	DualLockOK bool       `json:"dualLockOK"`
	FenceOK    bool       `json:"fenceOK"`
	CameraOK   bool       `json:"cameraOK"`
	Inspector  string     `gorm:"size:80" json:"inspector"`
	Verifier   string     `gorm:"size:80" json:"verifier"`
	Conclusion string     `gorm:"type:text" json:"conclusion"`
	Status     string     `gorm:"size:24;index" json:"status"`
	VerifiedAt *time.Time `json:"verifiedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

func (SecurityCheck) TableName() string { return "t64_ws_sec_checks" }

type HazwasteManifest struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	PlantID      uint       `gorm:"index;not null" json:"plantId"`
	ManifestNo   string     `gorm:"size:64;not null" json:"manifestNo"`
	WasteName    string     `gorm:"size:120;not null" json:"wasteName"`
	WasteCode    string     `gorm:"size:40" json:"wasteCode"`
	ReceiverName string     `gorm:"size:120" json:"receiverName"`
	LicenseNo    string     `gorm:"size:80" json:"licenseNo"`
	SendWeightKg float64    `json:"sendWeightKg"`
	RecvWeightKg float64    `json:"recvWeightKg"`
	DiffPct      float64    `json:"diffPct"`
	Creator      string     `gorm:"size:80" json:"creator"`
	Approver     string     `gorm:"size:80" json:"approver"`
	ReviewNote   string     `gorm:"type:text" json:"reviewNote"`
	Status       string     `gorm:"size:24;index" json:"status"`
	ArchivedAt   *time.Time `json:"archivedAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

func (HazwasteManifest) TableName() string { return "t64_ws_hazwaste_manifests" }

type SentimentEvent struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PlantID     uint       `gorm:"index;not null" json:"plantId"`
	EventNo     string     `gorm:"size:64;not null" json:"eventNo"`
	Title       string     `gorm:"size:200;not null" json:"title"`
	Level       string     `gorm:"size:16;index" json:"level"`
	Channel     string     `gorm:"size:80" json:"channel"`
	Handler     string     `gorm:"size:80" json:"handler"`
	Approver    string     `gorm:"size:80" json:"approver"`
	NoticeDocNo string     `gorm:"size:80" json:"noticeDocNo"`
	Status      string     `gorm:"size:24;index" json:"status"`
	ClosedAt    *time.Time `json:"closedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func (SentimentEvent) TableName() string { return "t64_ws_sentiment_events" }

type AntiTerrorDrill struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	PlantID      uint      `gorm:"index;not null" json:"plantId"`
	DrillNo      string    `gorm:"size:64;not null" json:"drillNo"`
	Scenario     string    `gorm:"type:text" json:"scenario"`
	Participants int       `json:"participants"`
	Score        float64   `json:"score"`
	Assessor     string    `gorm:"size:80" json:"assessor"`
	Summary      string    `gorm:"type:text" json:"summary"`
	Status       string    `gorm:"size:24;index" json:"status"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (AntiTerrorDrill) TableName() string { return "t64_ws_drills" }
