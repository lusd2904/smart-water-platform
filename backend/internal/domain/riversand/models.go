package riversand

import (
	"swplatform/internal/model"
	"time"
)

type SandPermit struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	Station      string     `json:"station"`
	PermitNo     string     `gorm:"uniqueIndex" json:"permitNo"`
	RiverSection string     `json:"riverSection"`
	VesselNo     string     `json:"vesselNo"`
	ApprovedM3   float64    `json:"approvedM3"`
	UsedM3       float64    `json:"usedM3"`
	ValidFrom    *time.Time `json:"validFrom"`
	ValidTo      *time.Time `json:"validTo"`
	ClosedStart  string     `json:"closedStart"`
	ClosedEnd    string     `json:"closedEnd"`
	Closed       bool       `json:"closed"`
	Status       string     `json:"status"`
}

func (SandPermit) TableName() string { return "t73_rs_sand_permits" }

type TransportManifest struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	PermitID       uint       `gorm:"index" json:"permitId"`
	ManifestNo     string     `gorm:"uniqueIndex" json:"manifestNo"`
	VolumeM3       float64    `json:"volumeM3"`
	Carrier        string     `json:"carrier"`
	Destination    string     `json:"destination"`
	Status         string     `json:"status"`
	Issuer         string     `json:"issuer"`
	IssuerUserID   uint       `json:"issuerUserId"`
	Verifier       string     `json:"verifier"`
	VerifierUserID uint       `json:"verifierUserId"`
	IssuedAt       *time.Time `json:"issuedAt"`
}

func (TransportManifest) TableName() string { return "t73_rs_transport_manifests" }

type ShorelineProject struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	ProjectNo        string     `gorm:"uniqueIndex" json:"projectNo"`
	ProjectName      string     `json:"projectName"`
	RiverSection     string     `json:"riverSection"`
	ShorelineMeters  float64    `json:"shorelineMeters"`
	FloodEvalDocNo   string     `json:"floodEvalDocNo"`
	ReviewConclusion string     `json:"reviewConclusion"`
	Reviewer         string     `json:"reviewer"`
	ReviewerUserID   uint       `json:"reviewerUserId"`
	Approver         string     `json:"approver"`
	ApproverUserID   uint       `json:"approverUserId"`
	Status           string     `json:"status"`
	ApprovedAt       *time.Time `json:"approvedAt"`
}

func (ShorelineProject) TableName() string { return "t73_rs_shoreline_projects" }

type PatrolSeizure struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CaseNo         string     `gorm:"uniqueIndex" json:"caseNo"`
	Vessel         string     `json:"vessel"`
	Party          string     `json:"party"`
	RiverLocation  string     `json:"riverLocation"`
	SeizedM3       float64    `json:"seizedM3"`
	FineAmount     float64    `json:"fineAmount"`
	PaymentVoucher string     `json:"paymentVoucher"`
	Officer        string     `json:"officer"`
	OfficerUserID  uint       `json:"officerUserId"`
	Reviewer       string     `json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `json:"status"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (PatrolSeizure) TableName() string { return "t73_rs_patrol_seizures" }
