package handler

// T29-B7 审批流引擎与动态表单运行时：
// 1. 扩展流程编排：支持节点增删/重排、角色级别(roleCode)、触发条件(amount >= threshold / overdue_only)与可配采购阈值，
//    同步持久化 T29b7FlowRule 与 BizFlowDef，驱动 workorder / task / daily / purchase 审批流转。
// 2. 动态表单绑定与提交：将 BizFormDef 绑定到业务对象（workorder / task / daily / purchase），
//    提供 schema 下发、服务端校验与提交快照存储（T29b7FormBinding / T29b7FormSubmission）。
// 3. 所有写接口挂在 /api/biz 下（含 h.bizAudit + h.bizLoad），按业务权限码与 mw.Get(c).PlantIDs 校验。

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29b7Register(a) })
}

// ---------------------------------------------------------------- 数据表与结构

// T29b7FlowNode 扩展流程节点（兼容 BizFlowNode 并增加角色码与流转条件）
type T29b7FlowNode struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	Role      string  `json:"role"`
	RoleCode  string  `json:"roleCode,omitempty"` // operator|plant_mgr|region|group|admin
	Hours     float64 `json:"hours"`
	Condition string  `json:"condition,omitempty"` // ""|amount >= threshold|overdue_only
	Kind      string  `json:"kind,omitempty"`      // handle|approve|review|supervise
	Required  bool    `json:"required,omitempty"`
}

// T29b7FlowRule 流程规则与阈值配置（按 flowCode 唯一）
type T29b7FlowRule struct {
	model.Base
	FlowCode           string          `gorm:"size:32;uniqueIndex" json:"flowCode"`
	Enabled            bool            `json:"enabled"`
	PurchaseThreshold  float64         `json:"purchaseThreshold"`
	AutoSuperviseHours float64         `json:"autoSuperviseHours"`
	AllowSkip          bool            `json:"allowSkip"`
	NodesJSON          string          `gorm:"column:nodes_json;type:text" json:"-"`
	Nodes              []T29b7FlowNode `gorm:"-" json:"nodes"`
	Updater            string          `gorm:"size:64" json:"updater"`
	Remark             string          `gorm:"type:text" json:"remark"`
}

func (T29b7FlowRule) TableName() string { return "t29b7_flow_rules" }

// T29b7FlowInstance 审批流运行时实例
type T29b7FlowInstance struct {
	model.Base
	BizType           string          `gorm:"size:24;uniqueIndex:idx_t29b7_inst_biz,priority:1" json:"bizType"`
	BizID             uint            `gorm:"uniqueIndex:idx_t29b7_inst_biz,priority:2;index" json:"bizId"`
	PlantID           uint            `gorm:"index" json:"plantId"`
	FlowCode          string          `gorm:"size:32;index" json:"flowCode"`
	FlowVersion       int             `json:"flowVersion"`
	CurrentStep       int             `json:"currentStep"`
	CurrentKey        string          `gorm:"size:32" json:"currentKey"`
	CurrentName       string          `gorm:"size:64" json:"currentName"`
	Status            string          `gorm:"size:16;index" json:"status"` // active|approved|rejected|overdue
	Amount            float64         `json:"amount"`
	PurchaseThreshold float64         `json:"purchaseThreshold"`
	DueAt             *time.Time      `json:"dueAt"`
	TotalDueAt        *time.Time      `json:"totalDueAt"`
	NodesSnapshotJSON string          `gorm:"column:nodes_snapshot_json;type:text" json:"-"`
	Nodes             []T29b7FlowNode `gorm:"-" json:"nodes"`
	SkippedKeysJSON   string          `gorm:"column:skipped_keys_json;type:text" json:"-"`
	SkippedKeys       []string        `gorm:"-" json:"skippedKeys"`
	Overdue           bool            `gorm:"-" json:"overdue"`
}

func (T29b7FlowInstance) TableName() string { return "t29b7_flow_instances" }

// T29b7FlowLog 审批流流转留痕
type T29b7FlowLog struct {
	model.Base
	InstanceID uint   `gorm:"index" json:"instanceId"`
	BizType    string `gorm:"size:24;index:idx_t29b7_log_biz,priority:1" json:"bizType"`
	BizID      uint   `gorm:"index:idx_t29b7_log_biz,priority:2" json:"bizId"`
	PlantID    uint   `gorm:"index" json:"plantId"`
	StepIndex  int    `json:"stepIndex"`
	NodeKey    string `gorm:"size:32" json:"nodeKey"`
	NodeName   string `gorm:"size:64" json:"nodeName"`
	Action     string `gorm:"size:16" json:"action"` // start|pass|reject|skip|supervise
	ActorID    uint   `json:"actorId"`
	Actor      string `gorm:"size:64" json:"actor"`
	ActorRole  string `gorm:"size:32" json:"actorRole"`
	Opinion    string `gorm:"type:text" json:"opinion"`
}

func (T29b7FlowLog) TableName() string { return "t29b7_flow_logs" }

// T29b7FormBinding 表单与业务对象绑定关系
type T29b7FormBinding struct {
	model.Base
	BizType  string `gorm:"size:24;uniqueIndex:idx_t29b7_bind,priority:1" json:"bizType"`
	SubType  string `gorm:"size:64;uniqueIndex:idx_t29b7_bind,priority:2" json:"subType"`
	FormID   uint   `gorm:"index" json:"formId"`
	FormCode string `gorm:"size:32" json:"formCode"`
	FormName string `gorm:"-" json:"formName"`
	Enabled  bool   `json:"enabled"`
	Updater  string `gorm:"size:64" json:"updater"`
}

func (T29b7FormBinding) TableName() string { return "t29b7_form_bindings" }

// T29b7FormSubmission 动态表单单据提交快照
type T29b7FormSubmission struct {
	model.Base
	BizType            string         `gorm:"size:24;index:idx_t29b7_sub_biz,priority:1" json:"bizType"`
	BizID              uint           `gorm:"index:idx_t29b7_sub_biz,priority:2" json:"bizId"`
	PlantID            uint           `gorm:"index" json:"plantId"`
	FormID             uint           `gorm:"index" json:"formId"`
	FormCode           string         `gorm:"size:32" json:"formCode"`
	FormName           string         `gorm:"size:64" json:"formName"`
	FormVersion        int            `json:"formVersion"`
	SchemaSnapshotJSON string         `gorm:"column:schema_snapshot_json;type:text" json:"-"`
	Fields             []BizFormField `gorm:"-" json:"fields"`
	ValuesJSON         string         `gorm:"column:values_json;type:text" json:"-"`
	Values             map[string]any `gorm:"-" json:"values"`
	SubmitterID        uint           `json:"submitterId"`
	Submitter          string         `gorm:"size:64" json:"submitter"`
}

func (T29b7FormSubmission) TableName() string { return "t29b7_form_submissions" }

var (
	t29b7KeyRe       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)
	t29b7BizMenu     = map[string]string{"workorder": "order", "task": "order", "daily": "report", "purchase": "material"}
	t29b7BizTypeName = map[string]string{"workorder": "工单任务", "task": "周期任务", "daily": "运行日报", "purchase": "采购申请"}
	t29b7RoleCodes   = map[string]bool{"": true, "operator": true, "plant_mgr": true, "region": true, "group": true, "admin": true}
	t29b7Conditions  = map[string]bool{"": true, "amount >= threshold": true, "overdue_only": true}
)

var t29b7DefaultNodeMeta = map[string]struct{ roleCode, kind, cond string }{
	"pending":        {"plant_mgr", "handle", ""},
	"processing":     {"operator", "handle", ""},
	"review":         {"plant_mgr", "review", ""},
	"pending_region": {"region", "approve", ""},
	"pending_group":  {"group", "approve", "amount >= threshold"},
	"approved":       {"operator", "handle", ""},
	"draft":          {"operator", "handle", ""},
	"submitted":      {"plant_mgr", "approve", ""},
	"todo":           {"operator", "handle", ""},
	"supervise":      {"region", "supervise", "overdue_only"},
}

// ---------------------------------------------------------------- 路由注册与迁移

func (h *H) t29b7Register(a *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(
		&T29b7FlowRule{},
		&T29b7FlowInstance{},
		&T29b7FlowLog{},
		&T29b7FormBinding{},
		&T29b7FormSubmission{},
	); err != nil {
		fmt.Println("t29b7 automigrate:", err)
	}
	h.t29b7SeedOnce()

	b := a.Group("/biz", h.bizAudit(), h.bizLoad())

	cfg := b.Group("/config/wf", bizMenuGuard("config"))
	bizR(cfg, "GET", "/flows", "配置化流程列表", h.t29b7ConfigFlows)
	bizR(cfg, "POST", "/flows", "新增审批流程", bizNeed("config.edit"), h.t29b7ConfigFlowCreate)
	bizR(cfg, "PUT", "/flows/:code", "保存审批流节点与阈值", bizNeed("config.edit"), h.t29b7ConfigFlowSave)
	bizR(cfg, "POST", "/flows/:code/simulate", "模拟审批流路径", h.t29b7ConfigFlowSimulate)
	bizR(cfg, "GET", "/bindings", "表单绑定列表", h.t29b7ConfigBindings)
	bizR(cfg, "PUT", "/bindings", "更新表单业务绑定", bizNeed("config.edit"), h.t29b7ConfigBindingSave)

	wf := b.Group("/wf")
	bizR(wf, "GET", "/schema", "获取业务表单与流程配置", h.t29b7RuntimeSchema)
	bizR(wf, "GET", "/submissions", "获取单据动态表单数据", h.t29b7SubmissionGet)
	bizR(wf, "POST", "/submissions", "保存单据动态表单数据", h.t29b7SubmissionSave)
	bizR(wf, "GET", "/instances", "获取审批流实例", h.t29b7InstanceGet)
	bizR(wf, "POST", "/instances/start", "启动审批流实例", h.t29b7InstanceStart)
	bizR(wf, "POST", "/instances/advance", "推进配置化审批节点", h.t29b7InstanceAdvance)
	bizR(wf, "POST", "/workorders", "创建工单并提交动态表单", bizMenuGuard("order"), bizNeed("order.create"), h.t29b7CreateWorkOrderWithForm)
	bizR(wf, "POST", "/tasks/:id/done", "完成周期任务并提交回执", bizMenuGuard("order"), bizNeed("task.done"), h.t29b7TaskDoneWithFlow)
}

func (h *H) t29b7SeedOnce() {
	if h.DB == nil || !h.DemoSeedEnabled() {
		return
	}
	for _, d := range bizFlowDefaults {
		var r T29b7FlowRule
		if h.DB.Where("flow_code = ?", d.Code).Limit(1).Find(&r); r.ID == 0 {
			def := h.bizFlowDef(d.Code)
			nodes := t29b7FromBizNodes(def.Nodes)
			thr := 0.0
			sup := 24.0
			if d.Code == "purchase" {
				thr = bizPurchaseGroupThreshold
			}
			if d.Code == "daily" {
				sup = 24
			}
			if d.Code == "task" {
				sup = 24
			}
			h.DB.Create(&T29b7FlowRule{
				FlowCode:           d.Code,
				Enabled:            true,
				PurchaseThreshold:  thr,
				AutoSuperviseHours: sup,
				AllowSkip:          true,
				NodesJSON:          bizJSON(nodes),
				Updater:            "系统初始化",
				Remark:             "初始化自默认流程",
			})
		}
	}
}

// ---------------------------------------------------------------- 解码与规则解析

func t29b7FromBizNodes(src []BizFlowNode) []T29b7FlowNode {
	out := make([]T29b7FlowNode, 0, len(src))
	for _, n := range src {
		meta := t29b7DefaultNodeMeta[n.Key]
		out = append(out, T29b7FlowNode{
			Key:       n.Key,
			Name:      n.Name,
			Role:      n.Role,
			RoleCode:  meta.roleCode,
			Hours:     n.Hours,
			Condition: meta.cond,
			Kind:      meta.kind,
			Required:  meta.cond == "",
		})
	}
	return out
}

func t29b7ToBizNodes(src []T29b7FlowNode) []BizFlowNode {
	out := make([]BizFlowNode, 0, len(src))
	for _, n := range src {
		out = append(out, BizFlowNode{Key: n.Key, Name: n.Name, Role: n.Role, Hours: n.Hours})
	}
	return out
}

func (r *T29b7FlowRule) t29b7Decode() {
	r.Nodes = nil
	if r.NodesJSON != "" {
		_ = json.Unmarshal([]byte(r.NodesJSON), &r.Nodes)
	}
	if r.Nodes == nil {
		r.Nodes = []T29b7FlowNode{}
	}
}

func (inst *T29b7FlowInstance) t29b7Decode() {
	inst.Nodes = nil
	if inst.NodesSnapshotJSON != "" {
		_ = json.Unmarshal([]byte(inst.NodesSnapshotJSON), &inst.Nodes)
	}
	if inst.Nodes == nil {
		inst.Nodes = []T29b7FlowNode{}
	}
	inst.SkippedKeys = nil
	if inst.SkippedKeysJSON != "" {
		_ = json.Unmarshal([]byte(inst.SkippedKeysJSON), &inst.SkippedKeys)
	}
	if inst.SkippedKeys == nil {
		inst.SkippedKeys = []string{}
	}
	inst.Overdue = inst.Status == "active" && inst.DueAt != nil && inst.DueAt.Before(time.Now())
}

func (s *T29b7FormSubmission) t29b7Decode() {
	s.Fields = nil
	if s.SchemaSnapshotJSON != "" {
		_ = json.Unmarshal([]byte(s.SchemaSnapshotJSON), &s.Fields)
	}
	if s.Fields == nil {
		s.Fields = []BizFormField{}
	}
	s.Values = map[string]any{}
	if s.ValuesJSON != "" {
		_ = json.Unmarshal([]byte(s.ValuesJSON), &s.Values)
	}
}

type t29b7FlowView struct {
	ID                 uint            `json:"id"`
	Code               string          `json:"code"`
	Name               string          `json:"name"`
	Biz                string          `json:"biz"`
	Version            int             `json:"version"`
	Updater            string          `json:"updater"`
	UpdatedAt          time.Time       `json:"updatedAt"`
	Remark             string          `json:"remark"`
	Total              float64         `json:"total"`
	Enabled            bool            `json:"enabled"`
	PurchaseThreshold  float64         `json:"purchaseThreshold"`
	AutoSuperviseHours float64         `json:"autoSuperviseHours"`
	AllowSkip          bool            `json:"allowSkip"`
	Nodes              []T29b7FlowNode `json:"nodes"`
}

func (h *H) t29b7LoadFlowView(code string) t29b7FlowView {
	def := h.bizFlowDef(code)
	var rule T29b7FlowRule
	h.DB.Where("flow_code = ?", code).Limit(1).Find(&rule)
	nodes := t29b7FromBizNodes(def.Nodes)
	enabled := true
	thr := 0.0
	if code == "purchase" {
		thr = bizPurchaseGroupThreshold
	}
	sup := 24.0
	allowSkip := true
	if rule.ID > 0 {
		rule.t29b7Decode()
		if len(rule.Nodes) > 0 {
			nodes = rule.Nodes
		}
		enabled = rule.Enabled
		thr = rule.PurchaseThreshold
		sup = rule.AutoSuperviseHours
		allowSkip = rule.AllowSkip
	}
	total := 0.0
	for _, n := range nodes {
		total += n.Hours
	}
	return t29b7FlowView{
		ID:                 def.ID,
		Code:               def.Code,
		Name:               def.Name,
		Biz:                def.Biz,
		Version:            def.Version,
		Updater:            def.Updater,
		UpdatedAt:          def.UpdatedAt,
		Remark:             def.Remark,
		Total:              total,
		Enabled:            enabled,
		PurchaseThreshold:  thr,
		AutoSuperviseHours: sup,
		AllowSkip:          allowSkip,
		Nodes:              nodes,
	}
}

func t29b7ValidateNodes(nodes []T29b7FlowNode) error {
	if len(nodes) == 0 {
		return fmt.Errorf("流程至少需要保留 1 个节点")
	}
	seen := map[string]bool{}
	for i := range nodes {
		n := &nodes[i]
		n.Key = strings.TrimSpace(n.Key)
		n.Name = strings.TrimSpace(n.Name)
		n.Role = strings.TrimSpace(n.Role)
		n.RoleCode = strings.TrimSpace(n.RoleCode)
		n.Condition = strings.TrimSpace(n.Condition)
		n.Kind = strings.TrimSpace(n.Kind)
		if !t29b7KeyRe.MatchString(n.Key) {
			return fmt.Errorf("第 %d 个节点标识「%s」须以字母开头，仅含字母/数字/下划线", i+1, n.Key)
		}
		if seen[n.Key] {
			return fmt.Errorf("节点标识「%s」重复", n.Key)
		}
		seen[n.Key] = true
		if n.Name == "" {
			return fmt.Errorf("节点「%s」名称必填", n.Key)
		}
		if n.Hours < 0 || n.Hours > 720 {
			return fmt.Errorf("节点「%s」时限须在 0~720 小时之间", n.Name)
		}
		if !t29b7RoleCodes[n.RoleCode] {
			return fmt.Errorf("节点「%s」角色级别无效", n.Name)
		}
		if !t29b7Conditions[n.Condition] {
			return fmt.Errorf("节点「%s」条件表达式无效", n.Name)
		}
		if n.Kind == "" {
			if meta, ok := t29b7DefaultNodeMeta[n.Key]; ok {
				n.Kind = meta.kind
			} else {
				n.Kind = "approve"
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------- 配置端：流程编排与表单绑定

func (h *H) t29b7ConfigFlows(c *gin.Context) {
	var defs []BizFlowDef
	h.DB.Order("id").Find(&defs)
	seen := map[string]bool{}
	out := []t29b7FlowView{}
	for _, d := range defs {
		seen[d.Code] = true
		out = append(out, h.t29b7LoadFlowView(d.Code))
	}
	for _, d := range bizFlowDefaults {
		if !seen[d.Code] {
			out = append(out, h.t29b7LoadFlowView(d.Code))
		}
	}
	resp.OK(c, out)
}

func (h *H) t29b7ConfigFlowCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Code               string          `json:"code"`
		Name               string          `json:"name"`
		Biz                string          `json:"biz"`
		Remark             string          `json:"remark"`
		Enabled            *bool           `json:"enabled"`
		PurchaseThreshold  float64         `json:"purchaseThreshold"`
		AutoSuperviseHours float64         `json:"autoSuperviseHours"`
		AllowSkip          *bool           `json:"allowSkip"`
		Nodes              []T29b7FlowNode `json:"nodes"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if !t29b7KeyRe.MatchString(code) || name == "" {
		resp.Fail(c, 400, "流程编码（字母开头）和名称必填")
		return
	}
	if in.PurchaseThreshold < 0 || in.AutoSuperviseHours < 0 {
		resp.Fail(c, 400, "阈值与督办小时不能为负")
		return
	}
	if err := t29b7ValidateNodes(in.Nodes); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	var cnt int64
	if h.DB.Model(&BizFlowDef{}).Where("code = ?", code).Count(&cnt); cnt > 0 {
		resp.Fail(c, 400, "流程编码已存在")
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	allowSkip := true
	if in.AllowSkip != nil {
		allowSkip = *in.AllowSkip
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		def := BizFlowDef{
			Code:      code,
			Name:      name,
			Biz:       strings.TrimSpace(in.Biz),
			NodesJSON: bizJSON(t29b7ToBizNodes(in.Nodes)),
			Version:   1,
			Updater:   b.User.Name,
			Remark:    strings.TrimSpace(in.Remark),
		}
		if err := tx.Create(&def).Error; err != nil {
			return err
		}
		rule := T29b7FlowRule{
			FlowCode:           code,
			Enabled:            enabled,
			PurchaseThreshold:  in.PurchaseThreshold,
			AutoSuperviseHours: in.AutoSuperviseHours,
			AllowSkip:          allowSkip,
			NodesJSON:          bizJSON(in.Nodes),
			Updater:            b.User.Name,
			Remark:             strings.TrimSpace(in.Remark),
		}
		return tx.Create(&rule).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, h.t29b7LoadFlowView(code))
}

func (h *H) t29b7ConfigFlowSave(c *gin.Context) {
	b := bizGet(c)
	code := strings.TrimSpace(c.Param("code"))
	var in struct {
		Name               string          `json:"name"`
		Biz                *string         `json:"biz"`
		Remark             *string         `json:"remark"`
		Enabled            *bool           `json:"enabled"`
		PurchaseThreshold  *float64        `json:"purchaseThreshold"`
		AutoSuperviseHours *float64        `json:"autoSuperviseHours"`
		AllowSkip          *bool           `json:"allowSkip"`
		Nodes              []T29b7FlowNode `json:"nodes"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数格式错误")
		return
	}
	if err := t29b7ValidateNodes(in.Nodes); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	if in.PurchaseThreshold != nil && *in.PurchaseThreshold < 0 {
		resp.Fail(c, 400, "采购审批阈值不能为负")
		return
	}
	if in.AutoSuperviseHours != nil && (*in.AutoSuperviseHours < 0 || *in.AutoSuperviseHours > 720) {
		resp.Fail(c, 400, "超时督办阈值须在 0~720 小时之间")
		return
	}
	var def BizFlowDef
	h.DB.Where("code = ?", code).Limit(1).Find(&def)
	if def.ID == 0 {
		// 若是尚未落库的默认流程，自动创建
		d := h.bizFlowDef(code)
		if d.Code == "" {
			resp.Fail(c, 404, "流程不存在")
			return
		}
		def = BizFlowDef{Code: d.Code, Name: d.Name, Biz: d.Biz, Version: 0}
	}
	var rule T29b7FlowRule
	h.DB.Where("flow_code = ?", code).Limit(1).Find(&rule)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if s := strings.TrimSpace(in.Name); s != "" {
			def.Name = s
		}
		if in.Biz != nil {
			def.Biz = strings.TrimSpace(*in.Biz)
		}
		if in.Remark != nil {
			def.Remark = strings.TrimSpace(*in.Remark)
		}
		def.NodesJSON = bizJSON(t29b7ToBizNodes(in.Nodes))
		def.Version++
		def.Updater = b.User.Name
		if err := tx.Save(&def).Error; err != nil {
			return err
		}

		rule.FlowCode = code
		if rule.ID == 0 {
			rule.Enabled = true
			rule.AllowSkip = true
			if code == "purchase" {
				rule.PurchaseThreshold = bizPurchaseGroupThreshold
			}
		}
		if in.Enabled != nil {
			rule.Enabled = *in.Enabled
		}
		if in.AllowSkip != nil {
			rule.AllowSkip = *in.AllowSkip
		}
		if in.PurchaseThreshold != nil {
			rule.PurchaseThreshold = *in.PurchaseThreshold
		}
		if in.AutoSuperviseHours != nil {
			rule.AutoSuperviseHours = *in.AutoSuperviseHours
		}
		if in.Remark != nil {
			rule.Remark = strings.TrimSpace(*in.Remark)
		}
		rule.NodesJSON = bizJSON(in.Nodes)
		rule.Updater = b.User.Name
		return tx.Save(&rule).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, h.t29b7LoadFlowView(code))
}

func (h *H) t29b7ConfigFlowSimulate(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	var in struct {
		Amount   float64 `json:"amount"`
		Priority int     `json:"priority"`
		Overdue  bool    `json:"overdue"`
	}
	_ = c.ShouldBindJSON(&in)
	view := h.t29b7LoadFlowView(code)
	if len(view.Nodes) == 0 {
		resp.Fail(c, 404, "流程不存在")
		return
	}
	active, skipped := t29b7FilterNodes(view, in.Amount, in.Overdue)
	factor := 1.0
	if code == "workorder" {
		if f, ok := bizPrioFactor[in.Priority]; ok {
			factor = f
		}
	}
	hours := 0.0
	for _, n := range active {
		hours += n.Hours * factor
	}
	resp.OK(c, gin.H{
		"flowCode":          code,
		"purchaseThreshold": view.PurchaseThreshold,
		"activeNodes":       active,
		"skippedKeys":       skipped,
		"effectiveHours":    math.Round(hours*100) / 100,
	})
}

func (h *H) t29b7ConfigBindings(c *gin.Context) {
	var list []T29b7FormBinding
	h.DB.Order("biz_type, sub_type, id").Find(&list)
	var forms []BizFormDef
	h.DB.Find(&forms)
	fmap := map[uint]BizFormDef{}
	for _, f := range forms {
		fmap[f.ID] = f
	}
	for i := range list {
		if f, ok := fmap[list[i].FormID]; ok {
			list[i].FormName = f.Name
			list[i].FormCode = f.Code
		}
	}
	resp.OK(c, list)
}

func (h *H) t29b7ConfigBindingSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		BizType string `json:"bizType"`
		SubType string `json:"subType"`
		FormID  uint   `json:"formId"`
		Enabled *bool  `json:"enabled"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	in.BizType = strings.TrimSpace(in.BizType)
	in.SubType = strings.TrimSpace(in.SubType)
	if _, ok := t29b7BizMenu[in.BizType]; !ok {
		resp.Fail(c, 400, "业务类型必须是 workorder/task/daily/purchase")
		return
	}
	var rec T29b7FormBinding
	h.DB.Where("biz_type = ? AND sub_type = ?", in.BizType, in.SubType).Limit(1).Find(&rec)
	if in.FormID == 0 {
		// 解绑
		if rec.ID > 0 {
			h.DB.Delete(&rec)
		}
		resp.OK(c, gin.H{"unbound": true, "bizType": in.BizType, "subType": in.SubType})
		return
	}
	var f BizFormDef
	if h.DB.Limit(1).Find(&f, in.FormID); f.ID == 0 {
		resp.Fail(c, 404, "目标表单不存在")
		return
	}
	rec.BizType = in.BizType
	rec.SubType = in.SubType
	rec.FormID = f.ID
	rec.FormCode = f.Code
	rec.Updater = b.User.Name
	rec.Enabled = true
	if in.Enabled != nil {
		rec.Enabled = *in.Enabled
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	rec.FormName = f.Name
	resp.OK(c, rec)
}

// ---------------------------------------------------------------- 节点条件与权限辅助

func t29b7FilterNodes(view t29b7FlowView, amount float64, overdue bool) ([]T29b7FlowNode, []string) {
	active := []T29b7FlowNode{}
	skipped := []string{}
	for _, n := range view.Nodes {
		skip := false
		switch n.Condition {
		case "amount >= threshold":
			if view.AllowSkip && amount < view.PurchaseThreshold {
				skip = true
			}
		case "overdue_only":
			if view.AllowSkip && !overdue {
				skip = true
			}
		}
		if skip {
			skipped = append(skipped, n.Key)
		} else {
			active = append(active, n)
		}
	}
	if len(active) == 0 && len(view.Nodes) > 0 {
		active = append(active, view.Nodes[0])
	}
	return active, skipped
}

func (b *bizCtx) t29b7CheckBizMenu(bizType string) bool {
	menu, ok := t29b7BizMenu[bizType]
	return ok && b.menus[menu]
}

func (b *bizCtx) t29b7CanHandleNode(bizType string, node T29b7FlowNode, action string) (bool, string) {
	if !b.t29b7CheckBizMenu(bizType) {
		return false, "无菜单权限"
	}
	if action == "supervise" {
		if bizType == "task" && !b.can("task.supervise") {
			return false, "无操作权限：超时任务督办"
		}
		if bizType == "workorder" && !b.can("order.supervise") {
			return false, "无操作权限：工单督办"
		}
		return true, ""
	}
	// 先校验节点声明的角色级别
	if !b.admin() && node.RoleCode != "" {
		switch node.RoleCode {
		case "admin":
			return false, "当前节点仅管理员可处理"
		case "group":
			if b.Root.Type != "group" {
				return false, "当前节点「" + node.Name + "」需集团层级审批"
			}
		case "region":
			if b.Root.Type != "group" && b.Root.Type != "region" {
				return false, "当前节点「" + node.Name + "」需区域及以上层级审批"
			}
		case "plant_mgr":
			if b.Label != "jinhu" && b.Root.Type != "group" && b.Root.Type != "region" {
				return false, "当前节点「" + node.Name + "」需厂长及以上角色处理"
			}
		}
	}
	// 再校验业务按钮权限
	switch bizType {
	case "workorder":
		if node.Key == "review" || node.Kind == "review" || node.Kind == "approve" {
			if !b.can("order.review") && !b.can("order.handle") {
				return false, "无工单流转或审核权限"
			}
			if (node.Key == "review" || node.Kind == "review") && !b.can("order.review") {
				return false, "无操作权限：审核结案/退回"
			}
		} else if !b.can("order.handle") && !b.can("order.review") {
			return false, "无操作权限：工单办理"
		}
	case "task":
		if node.Key == "supervise" {
			if !b.can("task.supervise") {
				return false, "无操作权限：超时任务督办"
			}
		} else if node.Kind == "approve" || node.Kind == "review" {
			if !b.can("task.supervise") && !b.can("order.review") && !b.can("task.done") {
				return false, "无操作权限：任务节点审批"
			}
		} else if !b.can("task.done") {
			return false, "无操作权限：完成任务"
		}
	case "daily":
		if node.Key == "draft" {
			if !b.can("report.daily.edit") {
				return false, "无操作权限：日报填报/提交"
			}
		} else if !b.can("report.daily.approve") {
			return false, "无操作权限：日报审核"
		}
	case "purchase":
		if !b.can("material.purchase.approve") && node.Kind == "approve" {
			return false, "无操作权限：采购审批"
		}
	}
	return true, ""
}

// ---------------------------------------------------------------- 运行时表单 Schema 与提交校验

func (h *H) t29b7ResolveBinding(bizType, subType string) (*T29b7FormBinding, *BizFormDef) {
	var bind T29b7FormBinding
	if subType != "" {
		h.DB.Where("biz_type = ? AND sub_type = ? AND enabled = ?", bizType, subType, true).Limit(1).Find(&bind)
	}
	if bind.ID == 0 {
		h.DB.Where("biz_type = ? AND sub_type = '' AND enabled = ?", bizType, true).Limit(1).Find(&bind)
	}
	if bind.ID == 0 || bind.FormID == 0 {
		return nil, nil
	}
	var form BizFormDef
	if h.DB.Limit(1).Find(&form, bind.FormID); form.ID == 0 || !form.Enabled {
		return nil, nil
	}
	form.decode()
	bind.FormName = form.Name
	bind.FormCode = form.Code
	return &bind, &form
}

func t29b7ValidateFormValues(fields []BizFormField, values map[string]any) (map[string]any, error) {
	if values == nil {
		values = map[string]any{}
	}
	clean := map[string]any{}
	for _, f := range fields {
		raw, exists := values[f.Key]
		strVal := ""
		if exists && raw != nil {
			strVal = strings.TrimSpace(fmt.Sprint(raw))
		}
		if f.Required && (!exists || raw == nil || strVal == "") {
			return nil, fmt.Errorf("扩展字段「%s」为必填项", f.Label)
		}
		if !exists || raw == nil || strVal == "" {
			continue
		}
		switch f.Type {
		case "number":
			num, err := strconv.ParseFloat(strVal, 64)
			if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
				return nil, fmt.Errorf("扩展字段「%s」须填写有效数字", f.Label)
			}
			if f.Min != nil && num < *f.Min {
				return nil, fmt.Errorf("扩展字段「%s」不能小于 %v", f.Label, *f.Min)
			}
			if f.Max != nil && num > *f.Max {
				return nil, fmt.Errorf("扩展字段「%s」不能大于 %v", f.Label, *f.Max)
			}
			clean[f.Key] = num
		case "select":
			valid := false
			for _, o := range f.Options {
				if o == strVal {
					valid = true
					break
				}
			}
			if !valid {
				return nil, fmt.Errorf("扩展字段「%s」选项「%s」无效", f.Label, strVal)
			}
			clean[f.Key] = strVal
		default:
			clean[f.Key] = strVal
		}
	}
	return clean, nil
}

func (h *H) t29b7CheckBizRecord(b *bizCtx, bizType string, bizID uint) (plantID uint, amount float64, prio int, status string, overdue bool, ok bool, code int, msg string) {
	switch bizType {
	case "workorder":
		var w model.WorkOrder
		h.DB.Limit(1).Find(&w, bizID)
		if w.ID == 0 {
			return 0, 0, 2, "", false, false, 404, "工单不存在"
		}
		if !bizHasPlant(b.sc, w.PlantID) {
			return 0, 0, 2, "", false, false, 403, "无权访问该厂站工单"
		}
		if b.self() && w.Creator != b.User.Name && w.Assignee != b.User.Name && w.Assignee != "" {
			return 0, 0, 2, "", false, false, 403, "仅可查看或办理本人经办的工单"
		}
		return w.PlantID, 0, w.Priority, w.Status, w.Status != "done" && w.DueAt != nil && w.DueAt.Before(time.Now()), true, 200, ""
	case "task":
		var t BizTask
		h.DB.Limit(1).Find(&t, bizID)
		if t.ID == 0 {
			return 0, 0, 2, "", false, false, 404, "任务不存在"
		}
		if !bizHasPlant(b.sc, t.PlantID) {
			return 0, 0, 2, "", false, false, 403, "无权访问该厂站任务"
		}
		if b.self() && t.Assignee != b.User.Name && t.Assignee != "" {
			return 0, 0, 2, "", false, false, 403, "仅可查看或办理本人任务"
		}
		return t.PlantID, 0, 2, t.Status, t.Status == "todo" && t.DueAt.Before(time.Now()), true, 200, ""
	case "daily":
		var d BizDailyReport
		h.DB.Limit(1).Find(&d, bizID)
		if d.ID == 0 {
			return 0, 0, 2, "", false, false, 404, "日报不存在"
		}
		if !bizHasPlant(b.sc, d.PlantID) {
			return 0, 0, 2, "", false, false, 403, "无权访问该厂站日报"
		}
		return d.PlantID, 0, 2, d.Status, false, true, 200, ""
	case "purchase":
		var p BizPurchaseReq
		h.DB.Limit(1).Find(&p, bizID)
		if p.ID == 0 {
			return 0, 0, 2, "", false, false, 404, "采购申请不存在"
		}
		if !bizHasPlant(b.sc, p.PlantID) {
			return 0, 0, 2, "", false, false, 403, "无权访问该厂站采购申请"
		}
		return p.PlantID, p.Amount, 2, p.Status, false, true, 200, ""
	}
	return 0, 0, 2, "", false, false, 400, "不支持的业务类型"
}

func (h *H) t29b7RuntimeSchema(c *gin.Context) {
	b := bizGet(c)
	bizType := strings.TrimSpace(c.Query("bizType"))
	subType := strings.TrimSpace(c.Query("subType"))
	if !b.t29b7CheckBizMenu(bizType) {
		resp.Fail(c, 403, "无该业务菜单权限")
		return
	}
	bind, form := h.t29b7ResolveBinding(bizType, subType)
	flow := h.t29b7LoadFlowView(bizType)
	resp.OK(c, gin.H{
		"bizType": bizType,
		"binding": bind,
		"form":    form,
		"flow":    flow,
	})
}

func (h *H) t29b7SubmissionGet(c *gin.Context) {
	b := bizGet(c)
	bizType := strings.TrimSpace(c.Query("bizType"))
	bizID, _ := strconv.Atoi(c.Query("bizId"))
	if !b.t29b7CheckBizMenu(bizType) || bizID <= 0 {
		resp.Fail(c, 400, "参数错误或无菜单权限")
		return
	}
	_, _, _, _, _, ok, code, msg := h.t29b7CheckBizRecord(b, bizType, uint(bizID))
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	var sub T29b7FormSubmission
	h.DB.Where("biz_type = ? AND biz_id = ?", bizType, bizID).Order("id desc").Limit(1).Find(&sub)
	if sub.ID == 0 {
		resp.OK(c, nil)
		return
	}
	sub.t29b7Decode()
	resp.OK(c, sub)
}

func (h *H) t29b7SaveSubmissionTx(tx *gorm.DB, b *bizCtx, bizType string, bizID, plantID uint, subType string, values map[string]any) (*T29b7FormSubmission, error) {
	_, form := h.t29b7ResolveBinding(bizType, subType)
	if form == nil {
		return nil, nil
	}
	clean, err := t29b7ValidateFormValues(form.Fields, values)
	if err != nil {
		return nil, err
	}
	var sub T29b7FormSubmission
	tx.Where("biz_type = ? AND biz_id = ? AND form_id = ?", bizType, bizID, form.ID).Order("id desc").Limit(1).Find(&sub)
	sub.BizType = bizType
	sub.BizID = bizID
	sub.PlantID = plantID
	sub.FormID = form.ID
	sub.FormCode = form.Code
	sub.FormName = form.Name
	sub.FormVersion = form.Version
	sub.SchemaSnapshotJSON = bizJSON(form.Fields)
	sub.ValuesJSON = bizJSON(clean)
	sub.SubmitterID = b.User.ID
	sub.Submitter = b.User.Name
	if err := tx.Save(&sub).Error; err != nil {
		return nil, err
	}
	sub.t29b7Decode()
	return &sub, nil
}

func (h *H) t29b7SubmissionSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		BizType string         `json:"bizType"`
		BizID   uint           `json:"bizId"`
		SubType string         `json:"subType"`
		Values  map[string]any `json:"values"`
	}
	if c.ShouldBindJSON(&in) != nil || in.BizID == 0 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !b.t29b7CheckBizMenu(in.BizType) {
		resp.Fail(c, 403, "无权操作该业务")
		return
	}
	plantID, _, _, _, _, ok, code, msg := h.t29b7CheckBizRecord(b, in.BizType, in.BizID)
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	_, form := h.t29b7ResolveBinding(in.BizType, in.SubType)
	if form == nil {
		resp.Fail(c, 400, "当前业务尚未绑定已启用的动态表单")
		return
	}
	var sub *T29b7FormSubmission
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var e error
		sub, e = h.t29b7SaveSubmissionTx(tx, b, in.BizType, in.BizID, plantID, in.SubType, in.Values)
		return e
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, sub)
}

// ---------------------------------------------------------------- 运行时审批流实例与推进

func t29b7CalcNodeDue(now time.Time, hours float64, bizType string, prio int) *time.Time {
	k := 1.0
	if bizType == "workorder" {
		if f, ok := bizPrioFactor[prio]; ok {
			k = f
		}
	}
	h := hours * k
	if h <= 0 {
		return nil
	}
	t := now.Add(time.Duration(h * float64(time.Hour)))
	return &t
}

func (h *H) t29b7EnsureInstance(tx *gorm.DB, b *bizCtx, bizType string, bizID, plantID uint, amount float64, prio int, bizStatus string, overdue bool) (*T29b7FlowInstance, error) {
	var inst T29b7FlowInstance
	tx.Where("biz_type = ? AND biz_id = ?", bizType, bizID).Limit(1).Find(&inst)
	if inst.ID > 0 {
		inst.t29b7Decode()
		return &inst, nil
	}
	view := h.t29b7LoadFlowView(bizType)
	activeNodes, skipped := t29b7FilterNodes(view, amount, overdue)
	if len(activeNodes) == 0 {
		return nil, fmt.Errorf("流程「%s」未配置节点", bizType)
	}
	// 根据已有单据状态映射到初始步数
	step := 0
	instStatus := "active"
	for i, n := range activeNodes {
		if n.Key == bizStatus {
			step = i
			break
		}
	}
	if bizStatus == "done" || bizStatus == "approved" || bizStatus == "received" {
		step = len(activeNodes)
		instStatus = "approved"
	} else if bizStatus == "rejected" {
		instStatus = "rejected"
	}
	now := time.Now()
	totalHours := 0.0
	for _, n := range activeNodes {
		totalHours += n.Hours
	}
	var curKey, curName string
	var dueAt *time.Time
	if step < len(activeNodes) {
		curKey = activeNodes[step].Key
		curName = activeNodes[step].Name
		dueAt = t29b7CalcNodeDue(now, activeNodes[step].Hours, bizType, prio)
	} else {
		curKey = "done"
		curName = "已办结"
	}
	inst = T29b7FlowInstance{
		BizType:           bizType,
		BizID:             bizID,
		PlantID:           plantID,
		FlowCode:          view.Code,
		FlowVersion:       view.Version,
		CurrentStep:       step,
		CurrentKey:        curKey,
		CurrentName:       curName,
		Status:            instStatus,
		Amount:            amount,
		PurchaseThreshold: view.PurchaseThreshold,
		DueAt:             dueAt,
		TotalDueAt:        t29b7CalcNodeDue(now, totalHours, bizType, prio),
		NodesSnapshotJSON: bizJSON(activeNodes),
		SkippedKeysJSON:   bizJSON(skipped),
	}
	if err := tx.Create(&inst).Error; err != nil {
		return nil, err
	}
	actorID := uint(0)
	actor := "系统"
	role := ""
	if b != nil {
		actorID, actor, role = b.User.ID, b.User.Name, b.Label
	}
	if err := tx.Create(&T29b7FlowLog{
		InstanceID: inst.ID,
		BizType:    bizType,
		BizID:      bizID,
		PlantID:    plantID,
		StepIndex:  step,
		NodeKey:    curKey,
		NodeName:   curName,
		Action:     "start",
		ActorID:    actorID,
		Actor:      actor,
		ActorRole:  role,
		Opinion:    fmt.Sprintf("启动 %s v%d（生效节点 %d 个）", view.Name, view.Version, len(activeNodes)),
	}).Error; err != nil {
		return nil, err
	}
	inst.t29b7Decode()
	return &inst, nil
}

func (h *H) t29b7InstanceGet(c *gin.Context) {
	b := bizGet(c)
	bizType := strings.TrimSpace(c.Query("bizType"))
	bizID, _ := strconv.Atoi(c.Query("bizId"))
	if !b.t29b7CheckBizMenu(bizType) || bizID <= 0 {
		resp.Fail(c, 400, "参数错误或无菜单权限")
		return
	}
	plantID, amount, prio, bizStatus, overdue, ok, code, msg := h.t29b7CheckBizRecord(b, bizType, uint(bizID))
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	var inst *T29b7FlowInstance
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var e error
		inst, e = h.t29b7EnsureInstance(tx, b, bizType, uint(bizID), plantID, amount, prio, bizStatus, overdue)
		return e
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	var logs []T29b7FlowLog
	h.DB.Where("instance_id = ?", inst.ID).Order("id").Find(&logs)
	canAct := false
	actReason := ""
	if inst.Status == "active" && inst.CurrentStep < len(inst.Nodes) {
		canAct, actReason = b.t29b7CanHandleNode(bizType, inst.Nodes[inst.CurrentStep], "pass")
	}
	resp.OK(c, gin.H{
		"instance":  inst,
		"logs":      logs,
		"canAct":    canAct,
		"actReason": actReason,
	})
}

func (h *H) t29b7InstanceStart(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		BizType string `json:"bizType"`
		BizID   uint   `json:"bizId"`
	}
	if c.ShouldBindJSON(&in) != nil || in.BizID == 0 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !b.t29b7CheckBizMenu(in.BizType) {
		resp.Fail(c, 403, "无菜单权限")
		return
	}
	plantID, amount, prio, bizStatus, overdue, ok, code, msg := h.t29b7CheckBizRecord(b, in.BizType, in.BizID)
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	var inst *T29b7FlowInstance
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var e error
		inst, e = h.t29b7EnsureInstance(tx, b, in.BizType, in.BizID, plantID, amount, prio, bizStatus, overdue)
		return e
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, inst)
}

func (h *H) t29b7InstanceAdvance(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		BizType string `json:"bizType"`
		BizID   uint   `json:"bizId"`
		Action  string `json:"action"` // pass|reject|supervise
		Opinion string `json:"opinion"`
	}
	if c.ShouldBindJSON(&in) != nil || in.BizID == 0 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.Action == "" {
		in.Action = "pass"
	}
	if in.Action != "pass" && in.Action != "reject" && in.Action != "supervise" {
		resp.Fail(c, 400, "无效动作："+in.Action)
		return
	}
	in.Opinion = strings.TrimSpace(in.Opinion)
	if in.Action == "reject" && in.Opinion == "" {
		resp.Fail(c, 400, "请填写退回/驳回原因")
		return
	}
	if in.Opinion == "" {
		in.Opinion = map[string]string{"pass": "同意", "supervise": "督办跟进"}[in.Action]
	}
	plantID, amount, prio, bizStatus, overdue, ok, code, msg := h.t29b7CheckBizRecord(b, in.BizType, in.BizID)
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	var inst *T29b7FlowInstance
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var e error
		inst, e = h.t29b7EnsureInstance(tx, b, in.BizType, in.BizID, plantID, amount, prio, bizStatus, overdue)
		if e != nil {
			return e
		}
		if inst.Status != "active" && in.Action != "supervise" {
			return fmt.Errorf("流程当前状态为「%s」，不可继续流转", inst.Status)
		}
		if inst.CurrentStep >= len(inst.Nodes) && in.Action != "supervise" {
			return fmt.Errorf("流程已办结")
		}
		curNode := T29b7FlowNode{Key: inst.CurrentKey, Name: inst.CurrentName}
		if inst.CurrentStep < len(inst.Nodes) {
			curNode = inst.Nodes[inst.CurrentStep]
		}
		if allowed, reason := b.t29b7CanHandleNode(in.BizType, curNode, in.Action); !allowed {
			return fmt.Errorf("403:%s", reason)
		}

		// 督办动作不推进节点，只写留痕并同步业务督办计数
		if in.Action == "supervise" {
			if in.BizType == "task" {
				tx.Model(&BizTask{}).Where("id = ?", in.BizID).Update("supervise", gorm.Expr("supervise + 1"))
			} else if in.BizType == "workorder" {
				var w model.WorkOrder
				tx.Limit(1).Find(&w, in.BizID)
				tx.Create(&BizWoLog{WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title, Action: "supervise",
					FromStatus: w.Status, ToStatus: w.Status, ActorID: b.User.ID, Actor: b.User.Name, Opinion: in.Opinion})
			}
			return tx.Create(&T29b7FlowLog{
				InstanceID: inst.ID, BizType: in.BizType, BizID: in.BizID, PlantID: plantID,
				StepIndex: inst.CurrentStep, NodeKey: curNode.Key, NodeName: curNode.Name,
				Action: "supervise", ActorID: b.User.ID, Actor: b.User.Name, ActorRole: b.Label, Opinion: in.Opinion,
			}).Error
		}

		if in.Action == "reject" {
			if err := h.t29b7SyncBizOnReject(tx, b, in.BizType, in.BizID, inst, curNode, in.Opinion); err != nil {
				return err
			}
		} else {
			nextStep := inst.CurrentStep + 1
			if nextStep >= len(inst.Nodes) {
				inst.CurrentStep = len(inst.Nodes)
				inst.CurrentKey = "done"
				inst.CurrentName = "已办结"
				inst.Status = "approved"
				inst.DueAt = nil
			} else {
				inst.CurrentStep = nextStep
				inst.CurrentKey = inst.Nodes[nextStep].Key
				inst.CurrentName = inst.Nodes[nextStep].Name
				inst.DueAt = t29b7CalcNodeDue(time.Now(), inst.Nodes[nextStep].Hours, in.BizType, prio)
			}
			if err := tx.Save(inst).Error; err != nil {
				return err
			}
			if err := h.t29b7SyncBizOnPass(tx, b, in.BizType, in.BizID, inst, curNode, in.Opinion); err != nil {
				return err
			}
		}
		return tx.Create(&T29b7FlowLog{
			InstanceID: inst.ID, BizType: in.BizType, BizID: in.BizID, PlantID: plantID,
			StepIndex: inst.CurrentStep, NodeKey: curNode.Key, NodeName: curNode.Name,
			Action: in.Action, ActorID: b.User.ID, Actor: b.User.Name, ActorRole: b.Label, Opinion: in.Opinion,
		}).Error
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "403:") {
			resp.Fail(c, 403, strings.TrimPrefix(err.Error(), "403:"))
		} else {
			resp.Fail(c, 400, err.Error())
		}
		return
	}
	inst.t29b7Decode()
	var logs []T29b7FlowLog
	h.DB.Where("instance_id = ?", inst.ID).Order("id").Find(&logs)
	resp.OK(c, gin.H{"instance": inst, "logs": logs})
}

func (h *H) t29b7SyncBizOnPass(tx *gorm.DB, b *bizCtx, bizType string, bizID uint, inst *T29b7FlowInstance, curNode T29b7FlowNode, opinion string) error {
	switch bizType {
	case "workorder":
		var w model.WorkOrder
		if tx.Limit(1).Find(&w, bizID); w.ID == 0 {
			return fmt.Errorf("工单不存在")
		}
		nextStatus := w.Status
		if inst.Status == "approved" {
			nextStatus = "done"
		} else if inst.CurrentKey == "pending" || inst.CurrentKey == "processing" || inst.CurrentKey == "review" {
			nextStatus = inst.CurrentKey
		} else if curNode.Key == "pending" && w.Status == "pending" {
			nextStatus = "processing"
		} else if curNode.Key == "processing" && w.Status == "processing" {
			nextStatus = "review"
		}
		upd := map[string]any{}
		if nextStatus != w.Status {
			upd["status"] = nextStatus
		}
		if nextStatus == "processing" && w.Assignee == "" {
			upd["assignee"] = b.User.Name
		}
		if len(upd) > 0 {
			if err := tx.Model(&model.WorkOrder{}).Where("id = ?", w.ID).Updates(upd).Error; err != nil {
				return err
			}
		}
		act := "comment"
		switch {
		case nextStatus == "done":
			act = "approve"
		case nextStatus == "processing" && w.Status == "pending":
			act = "accept"
		case nextStatus == "review" && w.Status == "processing":
			act = "submit"
		}
		return tx.Create(&BizWoLog{
			WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title,
			Action: act, FromStatus: w.Status, ToStatus: nextStatus,
			ActorID: b.User.ID, Actor: b.User.Name, Opinion: fmt.Sprintf("[%s] %s", curNode.Name, opinion),
		}).Error
	case "task":
		if inst.Status == "approved" {
			now := time.Now()
			return tx.Model(&BizTask{}).Where("id = ?", bizID).Updates(map[string]any{
				"status": "done", "done_by_id": b.User.ID, "done_by": b.User.Name, "done_at": now, "result": opinion,
			}).Error
		}
	case "daily":
		if inst.Status == "approved" {
			now := time.Now()
			return tx.Model(&BizDailyReport{}).Where("id = ?", bizID).Updates(map[string]any{
				"status": "approved", "approver": b.User.Name, "approver_id": b.User.ID, "approved_at": now, "opinion": opinion,
			}).Error
		} else if inst.CurrentKey == "submitted" {
			now := time.Now()
			return tx.Model(&BizDailyReport{}).Where("id = ?", bizID).Updates(map[string]any{
				"status": "submitted", "submitted_at": &now,
			}).Error
		}
	case "purchase":
		next := "pending_region"
		if inst.Status == "approved" {
			next = "approved"
		} else if inst.CurrentKey == "pending_group" || inst.CurrentKey == "approved" {
			next = inst.CurrentKey
		} else if curNode.Key == "pending_region" && inst.CurrentStep < len(inst.Nodes) {
			next = "pending_group"
		}
		if err := tx.Model(&BizPurchaseReq{}).Where("id = ?", bizID).Update("status", next).Error; err != nil {
			return err
		}
		stage := "region"
		if curNode.RoleCode == "group" || curNode.Key == "pending_group" {
			stage = "group"
		}
		return tx.Create(&BizPurchaseFlow{
			ReqID: bizID, Stage: stage, ApproverID: b.User.ID, Approver: b.User.Name,
			Result: "pass", Opinion: fmt.Sprintf("[%s] %s", curNode.Name, opinion),
		}).Error
	}
	return nil
}

func (h *H) t29b7SyncBizOnReject(tx *gorm.DB, b *bizCtx, bizType string, bizID uint, inst *T29b7FlowInstance, curNode T29b7FlowNode, opinion string) error {
	switch bizType {
	case "workorder":
		// 工单退回上一处理节点（若是第一步以后退回，回到前一步或 processing）
		targetStep := inst.CurrentStep - 1
		if targetStep < 0 {
			targetStep = 0
		}
		inst.CurrentStep = targetStep
		inst.CurrentKey = inst.Nodes[targetStep].Key
		inst.CurrentName = inst.Nodes[targetStep].Name
		inst.Status = "active"
		inst.DueAt = t29b7CalcNodeDue(time.Now(), inst.Nodes[targetStep].Hours, "workorder", 2)
		if err := tx.Save(inst).Error; err != nil {
			return err
		}
		var w model.WorkOrder
		tx.Limit(1).Find(&w, bizID)
		targetStatus := "processing"
		if inst.CurrentKey == "pending" {
			targetStatus = "pending"
		}
		if err := tx.Model(&model.WorkOrder{}).Where("id = ?", w.ID).Update("status", targetStatus).Error; err != nil {
			return err
		}
		return tx.Create(&BizWoLog{
			WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title,
			Action: "reject", FromStatus: w.Status, ToStatus: targetStatus,
			ActorID: b.User.ID, Actor: b.User.Name, Opinion: fmt.Sprintf("[%s] %s", curNode.Name, opinion),
		}).Error
	case "task":
		// 退回待执行
		inst.CurrentStep = 0
		if len(inst.Nodes) > 0 {
			inst.CurrentKey = inst.Nodes[0].Key
			inst.CurrentName = inst.Nodes[0].Name
		}
		inst.Status = "active"
		if err := tx.Save(inst).Error; err != nil {
			return err
		}
		return tx.Model(&BizTask{}).Where("id = ?", bizID).Update("status", "todo").Error
	case "daily":
		inst.Status = "rejected"
		if err := tx.Save(inst).Error; err != nil {
			return err
		}
		now := time.Now()
		return tx.Model(&BizDailyReport{}).Where("id = ?", bizID).Updates(map[string]any{
			"status": "rejected", "approver": b.User.Name, "approver_id": b.User.ID, "approved_at": now, "opinion": opinion,
		}).Error
	case "purchase":
		inst.Status = "rejected"
		if err := tx.Save(inst).Error; err != nil {
			return err
		}
		if err := tx.Model(&BizPurchaseReq{}).Where("id = ?", bizID).Update("status", "rejected").Error; err != nil {
			return err
		}
		stage := "region"
		if curNode.RoleCode == "group" || curNode.Key == "pending_group" {
			stage = "group"
		}
		return tx.Create(&BizPurchaseFlow{
			ReqID: bizID, Stage: stage, ApproverID: b.User.ID, Approver: b.User.Name,
			Result: "reject", Opinion: fmt.Sprintf("[%s] %s", curNode.Name, opinion),
		}).Error
	}
	return nil
}

// ---------------------------------------------------------------- 一站式工单与任务办理

func (h *H) t29b7CreateWorkOrderWithForm(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID    uint           `json:"plantId"`
		Type       string         `json:"type"`
		Title      string         `json:"title"`
		Content    string         `json:"content"`
		Priority   int            `json:"priority"`
		Assignee   string         `json:"assignee"`
		DueHours   float64        `json:"dueHours"`
		FormValues map[string]any `json:"formValues"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Title) == "" {
		resp.Fail(c, 400, "工单标题必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站创建工单")
		return
	}
	if strings.TrimSpace(in.Type) == "" {
		in.Type = "维修"
	}
	if in.Priority < 1 || in.Priority > 3 {
		in.Priority = 2
	}
	view := h.t29b7LoadFlowView("workorder")
	activeNodes, _ := t29b7FilterNodes(view, 0, false)
	totalHours := 0.0
	for _, n := range activeNodes {
		totalHours += n.Hours
	}
	dueHours := in.DueHours
	if dueHours <= 0 {
		k := 1.0
		if f, ok := bizPrioFactor[in.Priority]; ok {
			k = f
		}
		dueHours = math.Max(1, totalHours*k)
	}
	due := time.Now().Add(time.Duration(dueHours * float64(time.Hour)))
	initStatus := "pending"
	if len(activeNodes) > 0 && (activeNodes[0].Key == "pending" || activeNodes[0].Key == "processing") {
		initStatus = activeNodes[0].Key
	}
	w := model.WorkOrder{
		Code:     bizWoCode(),
		PlantID:  in.PlantID,
		OrgPath:  h.bizPlantOrgPath(in.PlantID),
		Type:     strings.TrimSpace(in.Type),
		Title:    strings.TrimSpace(in.Title),
		Content:  strings.TrimSpace(in.Content),
		Priority: in.Priority,
		Status:   initStatus,
		Assignee: strings.TrimSpace(in.Assignee),
		Creator:  b.User.Name,
		DueAt:    &due,
	}

	var inst *T29b7FlowInstance
	var sub *T29b7FormSubmission
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		if err := tx.Create(&BizWoLog{
			WorkOrderID: w.ID, PlantID: w.PlantID, WoCode: w.Code, WoTitle: w.Title,
			Action: "create", ToStatus: w.Status, ActorID: b.User.ID, Actor: b.User.Name,
		}).Error; err != nil {
			return err
		}
		var err error
		sub, err = h.t29b7SaveSubmissionTx(tx, b, "workorder", w.ID, w.PlantID, w.Type, in.FormValues)
		if err != nil {
			return err
		}
		inst, err = h.t29b7EnsureInstance(tx, b, "workorder", w.ID, w.PlantID, 0, w.Priority, w.Status, false)
		return err
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	h.bizNotify(w.OrgPath, b.User.ID, "workorder", "新工单待接单："+w.Title,
		fmt.Sprintf("%s 发起，处理时限 %s。", b.User.Name, due.In(bizLoc).Format("01-02 15:04")),
		fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), b.User.Name)
	resp.OK(c, gin.H{"workorder": w, "instance": inst, "submission": sub})
}

func (h *H) t29b7TaskDoneWithFlow(c *gin.Context) {
	b := bizGet(c)
	tid, _ := strconv.Atoi(c.Param("id"))
	if tid <= 0 {
		resp.Fail(c, 400, "任务 ID 无效")
		return
	}
	plantID, _, _, status, overdue, ok, code, msg := h.t29b7CheckBizRecord(b, "task", uint(tid))
	if !ok {
		resp.Fail(c, code, msg)
		return
	}
	if status != "todo" {
		resp.Fail(c, 400, "任务已完成")
		return
	}
	var in struct {
		Result     string         `json:"result"`
		FormValues map[string]any `json:"formValues"`
	}
	_ = c.ShouldBindJSON(&in)
	in.Result = strings.TrimSpace(in.Result)
	if in.Result == "" {
		in.Result = "已按要求完成"
	}

	var inst *T29b7FlowInstance
	var sub *T29b7FormSubmission
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		sub, err = h.t29b7SaveSubmissionTx(tx, b, "task", uint(tid), plantID, "", in.FormValues)
		if err != nil {
			return err
		}
		inst, err = h.t29b7EnsureInstance(tx, b, "task", uint(tid), plantID, 0, 2, "todo", overdue)
		if err != nil {
			return err
		}
		if inst.Status != "active" || inst.CurrentStep >= len(inst.Nodes) {
			return fmt.Errorf("任务流程已办结")
		}
		curNode := inst.Nodes[inst.CurrentStep]
		if allowed, reason := b.t29b7CanHandleNode("task", curNode, "pass"); !allowed {
			return fmt.Errorf("403:%s", reason)
		}
		nextStep := inst.CurrentStep + 1
		if nextStep >= len(inst.Nodes) {
			inst.CurrentStep = len(inst.Nodes)
			inst.CurrentKey = "done"
			inst.CurrentName = "已办结"
			inst.Status = "approved"
			inst.DueAt = nil
		} else {
			inst.CurrentStep = nextStep
			inst.CurrentKey = inst.Nodes[nextStep].Key
			inst.CurrentName = inst.Nodes[nextStep].Name
			inst.DueAt = t29b7CalcNodeDue(time.Now(), inst.Nodes[nextStep].Hours, "task", 2)
		}
		if err := tx.Save(inst).Error; err != nil {
			return err
		}
		if err := tx.Create(&T29b7FlowLog{
			InstanceID: inst.ID, BizType: "task", BizID: uint(tid), PlantID: plantID,
			StepIndex: inst.CurrentStep, NodeKey: curNode.Key, NodeName: curNode.Name,
			Action: "pass", ActorID: b.User.ID, Actor: b.User.Name, ActorRole: b.Label, Opinion: in.Result,
		}).Error; err != nil {
			return err
		}
		if inst.Status == "approved" {
			now := time.Now()
			return tx.Model(&BizTask{}).Where("id = ?", tid).Updates(map[string]any{
				"status": "done", "done_by_id": b.User.ID, "done_by": b.User.Name, "done_at": now, "result": in.Result,
			}).Error
		}
		return tx.Model(&BizTask{}).Where("id = ?", tid).Updates(map[string]any{
			"result": in.Result,
		}).Error
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "403:") {
			resp.Fail(c, 403, strings.TrimPrefix(err.Error(), "403:"))
		} else {
			resp.Fail(c, 400, err.Error())
		}
		return
	}
	inst.t29b7Decode()
	resp.OK(c, gin.H{"id": tid, "instance": inst, "submission": sub})
}
