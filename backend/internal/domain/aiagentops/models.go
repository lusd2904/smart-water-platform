package aiagentops

import (
	"swplatform/internal/model"
	"time"
)

const (
	RoleSupplyDispatch = "供水调度助手"
	RoleWwtpDosing     = "污水加药顾问"
	RoleHotlineSeat    = "热线客服坐席"
	RoleDataWarehouse  = "数仓问数助手"

	AgentStatusRunning = "运行中"
	AgentStatusFrozen  = "安全熔断"
	AgentStatusOffline = "已下线"

	RiskReadOnly  = "只读查询"
	RiskHighWrite = "高危控写"

	GrantStatusPending  = "待双签"
	GrantStatusApproved = "已授权"
	GrantStatusRevoked  = "已吊销"

	AttackPromptInjection  = "提示词注入"
	AttackUnauthorizedPump = "越权控泵"
	AttackMaskBypass       = "敏感脱敏绕过"

	IncidentStatusOpen     = "熔断待核"
	IncidentStatusUnfrozen = "已解封"
)

// AgentProfile 水务 AI 智能体档案与日令牌配额台账。
type AgentProfile struct {
	model.Base
	PlantID         uint   `gorm:"index" json:"plantId"`
	AgentCode       string `gorm:"size:64;uniqueIndex" json:"agentCode"`
	AgentName       string `gorm:"size:128" json:"agentName"`
	DomainRole      string `gorm:"size:32;index" json:"domainRole"`
	DailyTokenLimit int    `json:"dailyTokenLimit"`
	RemainingTokens int    `json:"remainingTokens"`
	Status          string `gorm:"size:24;index" json:"status"`
}

func (AgentProfile) TableName() string { return "t82_ag_profiles" }

// AgentToolGrant 智能体工具白名单备案与高危写工具异人双签授权表。
type AgentToolGrant struct {
	model.Base
	PlantID        uint       `gorm:"uniqueIndex:ux_t82_ag_tg_pat,priority:1" json:"plantId"`
	AgentID        uint       `gorm:"uniqueIndex:ux_t82_ag_tg_pat,priority:2" json:"agentId"`
	ToolCode       string     `gorm:"size:64;uniqueIndex:ux_t82_ag_tg_pat,priority:3" json:"toolCode"`
	GrantNo        string     `gorm:"size:64;uniqueIndex" json:"grantNo"`
	ToolName       string     `gorm:"size:128" json:"toolName"`
	RiskLevel      string     `gorm:"size:16;index" json:"riskLevel"`
	Proposer       string     `gorm:"size:64" json:"proposer"`
	ProposerUserID uint       `gorm:"index" json:"proposerUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (AgentToolGrant) TableName() string { return "t82_ag_tool_grants" }

// AgentInvokeAudit 智能体工具调用审计与原子令牌扣减流水。
type AgentInvokeAudit struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	AgentID        uint       `gorm:"index" json:"agentId"`
	GrantID        uint       `gorm:"index" json:"grantId"`
	InvokeNo       string     `gorm:"size:64;uniqueIndex" json:"invokeNo"`
	TokenCost      int        `json:"tokenCost"`
	PromptSummary  string     `gorm:"type:text" json:"promptSummary"`
	InvokedAt      *time.Time `json:"invokedAt"`
	Operator       string     `gorm:"size:64" json:"operator"`
	OperatorUserID uint       `gorm:"index" json:"operatorUserId"`
}

func (AgentInvokeAudit) TableName() string { return "t82_ag_invokes" }

// PromptIncident 提示词注入与越权调用自动熔断事件及异人复核解封台账。
type PromptIncident struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	AgentID         uint       `gorm:"index" json:"agentId"`
	IncidentNo      string     `gorm:"size:64;uniqueIndex" json:"incidentNo"`
	AttackType      string     `gorm:"size:32;index" json:"attackType"`
	Evidence        string     `gorm:"type:text" json:"evidence"`
	DetectedAt      *time.Time `json:"detectedAt"`
	Reporter        string     `gorm:"size:64" json:"reporter"`
	ReporterUserID  uint       `gorm:"index" json:"reporterUserId"`
	Unfreezer       string     `gorm:"size:64" json:"unfreezer"`
	UnfreezerUserID uint       `gorm:"index" json:"unfreezerUserId"`
	FixSummary      string     `gorm:"type:text" json:"fixSummary"`
	Status          string     `gorm:"size:24;index" json:"status"`
	UnfrozenAt      *time.Time `json:"unfrozenAt"`
}

func (PromptIncident) TableName() string { return "t82_ag_incidents" }
