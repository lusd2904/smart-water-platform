package privgrant

import (
	"time"

	"swplatform/internal/model"
)

const (
	// 特权系统域枚举
	DomainSCADA    = "SCADA集控"
	DomainProdDB   = "生产数据库"
	DomainTreasury = "财务司库"
	DomainGovData  = "政务数据中台"

	// 特权岗位席位池状态枚举
	RoleStatusOpen   = "正常开放"
	RoleStatusFrozen = "安全熔断冻结"

	// 限时提权申请状态枚举
	GrantStatusPending  = "待审批"
	GrantStatusActive   = "生效中"
	GrantStatusRevoked  = "已回收"
	GrantStatusRejected = "已驳回"
	GrantStatusViolated = "违规吊销"

	// 审计告警严重程度枚举
	SeverityMinor    = "一般违纪"
	SeverityCritical = "高危越权"

	// 审计告警处置状态枚举
	AlertStatusOpen   = "待处置"
	AlertStatusClosed = "已核销闭环"

	// 岗位解封双签审批单状态枚举
	UnfreezeStatusPending  = "待审批"
	UnfreezeStatusApproved = "已核准解封"
	UnfreezeStatusRejected = "已驳回"

	MinMaxHours      = 1
	MaxMaxHours      = 24
	MinMaxConcurrent = 1
	MaxMaxConcurrent = 10000
)

// PrivRolePool 特权岗位与并发席位配额池。
type PrivRolePool struct {
	model.Base
	PlantID          uint       `gorm:"index" json:"plantId"`
	RoleCode         string     `gorm:"size:64;uniqueIndex" json:"roleCode"`
	RoleName         string     `gorm:"size:128" json:"roleName"`
	SysDomain        string     `gorm:"size:32;index" json:"sysDomain"` // SCADA集控/生产数据库/财务司库/政务数据中台
	MaxHours         int        `json:"maxHours"`                       // 强制 1..24
	MaxConcurrent    int        `json:"maxConcurrent"`                  // 强制 >= 1
	ActiveCount      int        `json:"activeCount"`
	Status           string     `gorm:"size:24;index" json:"status"` // 正常开放/安全熔断冻结
	LastLockID       uint       `json:"lastLockId"`
	LastLockAt       *time.Time `json:"lastLockAt"`
	LastLocker       string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID uint       `gorm:"index" json:"lastLockerUserId"`
	Creator          string     `gorm:"size:64" json:"creator"`
	CreatorUserID    uint       `gorm:"index" json:"creatorUserId"`
}

func (PrivRolePool) TableName() string { return "t84_pg_roles" }

// PrivGrantReq 限时特权提权申请与发放台账。
type PrivGrantReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	RoleID         uint       `gorm:"index" json:"roleId"`
	GrantNo        string     `gorm:"size:64;uniqueIndex" json:"grantNo"`
	GranteeName    string     `gorm:"size:64" json:"granteeName"`
	GranteeUID     uint       `gorm:"index" json:"granteeUid"`
	DurationHours  int        `json:"durationHours"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Status         string     `gorm:"size:24;index" json:"status"` // 待审批/生效中/已回收/已驳回/违规吊销
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ExpireAt       *time.Time `json:"expireAt"`
	Revoker        string     `gorm:"size:64" json:"revoker"`
	RevokerUserID  uint       `gorm:"index" json:"revokerUserId"`
	RevokedAt      *time.Time `json:"revokedAt"`
}

func (PrivGrantReq) TableName() string { return "t84_pg_grants" }

// PrivAuditAlert 特权会话越权与高危操作审计告警。
type PrivAuditAlert struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	RoleID         uint       `gorm:"index" json:"roleId"`
	GrantID        uint       `gorm:"index" json:"grantId"`
	AlertNo        string     `gorm:"size:64;uniqueIndex" json:"alertNo"`
	Severity       string     `gorm:"size:24;index" json:"severity"` // 一般违纪/高危越权
	CmdSummary     string     `gorm:"type:text" json:"cmdSummary"`
	DetectedAt     *time.Time `json:"detectedAt"`
	Status         string     `gorm:"size:24;index" json:"status"` // 待处置/已核销闭环
	Reporter       string     `gorm:"size:64" json:"reporter"`
	ReporterUserID uint       `gorm:"index" json:"reporterUserId"`
	Closer         string     `gorm:"size:64" json:"closer"`
	CloserUserID   uint       `gorm:"index" json:"closerUserId"`
	ClosedAt       *time.Time `json:"closedAt"`
}

func (PrivAuditAlert) TableName() string { return "t84_pg_alerts" }

// RoleUnfreezeReq 特权岗位熔断解封双签审批单。
type RoleUnfreezeReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	RoleID         uint       `gorm:"index" json:"roleId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	AuditReportNo  string     `gorm:"size:64" json:"auditReportNo"`
	Status         string     `gorm:"size:24;index" json:"status"` // 待审批/已核准解封/已驳回
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (RoleUnfreezeReq) TableName() string { return "t84_pg_unfreezes" }
