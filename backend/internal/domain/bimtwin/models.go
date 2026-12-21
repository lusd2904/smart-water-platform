package bimtwin

import (
	"swplatform/internal/model"
	"time"
)

type BimModel struct {
	model.Base
	PlantID       uint       `gorm:"index:idx_bt_plant_model,priority:1;uniqueIndex:ux_bt_model_version,priority:1" json:"plantId"`
	ModelCode     string     `gorm:"size:64;index:idx_bt_plant_model,priority:2;uniqueIndex:ux_bt_model_version,priority:2" json:"modelCode"`
	VersionTag    string     `gorm:"size:32;uniqueIndex:ux_bt_model_version,priority:3" json:"versionTag"`
	ModelName     string     `gorm:"size:128" json:"modelName"`
	Discipline    string     `gorm:"size:32" json:"discipline"`
	FormatSpec    string     `gorm:"size:16" json:"formatSpec"`
	FileDigest    string     `gorm:"size:128" json:"fileDigest"`
	Creator       string     `gorm:"size:64" json:"creator"`
	CreatorUserID uint       `json:"creatorUserId"`
	Status        string     `gorm:"size:24;index" json:"status"`
	PublishedAt   *time.Time `json:"publishedAt"`
}

func (BimModel) TableName() string { return "t74_bt_models" }

type HandoverCheck struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ModelID        uint       `gorm:"index" json:"modelId"`
	CheckNo        string     `gorm:"size:64;uniqueIndex" json:"checkNo"`
	GeometryScore  float64    `json:"geometryScore"`
	AttributeScore float64    `json:"attributeScore"`
	CodingScore    float64    `json:"codingScore"`
	TotalScore     float64    `json:"totalScore"`
	Passed         bool       `gorm:"index" json:"passed"`
	Remark         string     `gorm:"type:text" json:"remark"`
	Checker        string     `gorm:"size:64" json:"checker"`
	CheckerUserID  uint       `json:"checkerUserId"`
	CheckedAt      *time.Time `json:"checkedAt"`
}

func (HandoverCheck) TableName() string { return "t74_bt_handover_checks" }

type AssetLink struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_bt_asset_element,priority:1" json:"plantId"`
	ModelID        uint       `gorm:"uniqueIndex:ux_bt_asset_element,priority:2" json:"modelId"`
	ElementCode    string     `gorm:"size:64;index:ux_bt_asset_element,priority:3;uniqueIndex:ux_bt_asset_element,priority:3" json:"elementCode"`
	AssetCode      string     `gorm:"size:64" json:"assetCode"`
	AssetType      string     `gorm:"size:16" json:"assetType"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
}

func (AssetLink) TableName() string { return "t74_bt_asset_links" }

type ChangeRelease struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	ModelID        uint       `gorm:"index" json:"modelId"`
	ReleaseNo      string     `gorm:"size:64;uniqueIndex" json:"releaseNo"`
	ChangeNote     string     `gorm:"type:text" json:"changeNote"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (ChangeRelease) TableName() string { return "t74_bt_change_releases" }
