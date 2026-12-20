package handler

// ============================================================================
// T17 PC 业务办理端（/biz）—— 公共部分：角色权限、安全审计、我的工作、消息中心、系统管理
//
// 路由：全部挂在 /api/biz 下，按菜单分组 /api/biz/{work|report|order|equip|safety|archive|material|assess|public|data|config|system}/...
//   T22-0 起菜单为 12 组（与前端 pages/biz/menu.js 一致）；equip/safety/archive/public/data 由 T22-2~4 各自在 ext_biz_<组>.go 挂接口
//   biz 组中间件（只作用于 /api/biz，不改全局）：
//     bizAudit     记录 /api/biz 下全部写操作（POST/PUT/PATCH/DELETE）到 biz_audit_logs，含被拒绝的请求；请求体中 password 类字段打码
//     bizLoad      加载当前用户的业务端身份、菜单、按钮
//     bizMenuGuard 菜单守卫：角色未分配该菜单则整组接口 403
//   写接口另挂 bizNeed(按钮码)；GET /api/biz/me 返回生效的菜单/按钮，前端据此显示按钮，前后端同源。
//
// 角色与按钮规则（默认矩阵 bizDefaultPerms，可在“系统管理-角色权限”修改，存 biz_role_perms）：
//   系统角色 roles.code → 业务端身份
//     admin     → 管理员：全部菜单、全部按钮，不受矩阵与层级限制（防止误配置锁死）
//     group_mgr → 权限根为集团节点时是“集团”（jituan），为区域节点时是“区域”（quyu）；同一系统角色按组织层级区分
//     plant_mgr → 厂长（jinhu）
//     operator  → 运行班组（banzu）
//   按钮层级 bizButtons.Level：group = 仅集团层级可用；region = 区域及以上可用；空 = 不限
//   默认分工：
//     厂长/班组：一线录入（化验、日报、巡检）、工单派发接单与处理、出入库；厂长另有日报审核、工单审核结案/退回、
//               周期任务模板、物资档案、采购申请
//     区域：督办（工单、任务）、采购一级审批、外委合同、月度考核评分
//     集团：区域全部按钮 + 采购二级审批（≥5 万元）、供应商档案、考核指标、基础配置、安全审计查看
//     管理员：另有用户管理、角色权限配置
//   数据范围：厂站对象按 mw.Get(c).PlantIDs 过滤；非厂站对象带 org_path，可见 = 权限根以下（org_path LIKE RootPath%）
//            + 权限根的上级节点（集团统一下发的供应商、考核指标、配置）；仅权限根以下的可修改。
//            data_scope=self（班组默认）时，工单列表与待办只看本人创建/处理的。
// ============================================================================

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/auth"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var bizLoc = time.FixedZone("CST", 8*3600)

func bizNow() time.Time         { return time.Now().In(bizLoc) }
func bizToday() string          { return bizNow().Format("2006-01-02") }
func bizDay(t time.Time) string { return t.In(bizLoc).Format("2006-01-02") }

// bizPurchaseGroupThreshold 采购金额达到该值（元）需集团二级审批
const bizPurchaseGroupThreshold = 50000.0

// ---------------------------------------------------------------- 权限目录

type bizMenuDef struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// 顺序即 /api/biz/me 返回 menus 的顺序，与前端 menu.js 一致（日常协同 / 供水与营销 / 排水与污水 / 水利与农村 / 资产安全与经营 / 数字中台）
var bizMenus = []bizMenuDef{
	{"work", "我的工作"}, {"report", "运行填报与合规"}, {"order", "工单与调度"},
	{"supply", "供水生产与管网"}, {"cis", "营销营业与表务"},
	{"wwtp", "污水运营与再生水"}, {"drainage", "排水养护与水环境"},
	{"hydro", "水利四预与资源"}, {"rural", "农村供排运维"},
	{"equip", "设备资产"}, {"safety", "安全应急"}, {"archive", "档案台账"},
	{"material", "物资采购"}, {"assess", "人员考核"}, {"public", "公众服务"}, {"project", "工程建设与转固"}, {"finance", "集团业财与绩效"},
	{"data", "数据治理"}, {"iot", "物联网"}, {"config", "基础配置"}, {"system", "系统管理"}}

// T22 新增的菜单组：已有库的 biz_role_perms 行由 bizMigrateT22 按默认矩阵一次性追加
var bizMenusT22 = []string{"equip", "safety", "archive", "public", "data"}

// T41 新增的菜单组：已有库的 biz_role_perms 行由 bizMigrateT41 按默认矩阵一次性追加
var bizMenusT41 = []string{"hydro", "project", "finance"}

// T48 新增的全产业链主业菜单组：已有库的 biz_role_perms 行由 bizMigrateT48Menus 按默认矩阵一次性追加
var bizMenusT48 = []string{"supply", "cis", "wwtp", "drainage", "rural"}

type bizBtnDef struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Menu  string `json:"menu"`
	Level string `json:"level"` // ""|region|group
}

var bizButtons = []bizBtnDef{
	{"work.alarm", "预警确认/关闭", "work", ""}, // T22-1 我的工作 › 预警处置（默认授权见 ext_biz_work.go bizWorkBtnGrants）
	{"report.lab.edit", "化验录入保存", "report", ""},
	{"report.daily.edit", "日报填报/提交", "report", ""},
	{"report.daily.approve", "日报审核", "report", ""},
	{"report.inspect.edit", "巡检登记", "report", ""},
	{"report.inspect.towo", "巡检异常转工单", "report", ""},
	{"report.rural.edit", "农污抽检登记", "report", ""},     // T22-3
	{"report.fault.edit", "故障登记/响应/修复", "report", ""}, // T22-3
	{"order.create", "新建工单", "order", ""},
	{"order.handle", "派发/接单/提交审核", "order", ""},
	{"order.review", "审核结案/退回", "order", ""},
	{"order.supervise", "工单督办", "order", ""},
	{"order.comment", "处理意见", "order", ""},
	{"task.template.edit", "周期任务模板维护", "order", ""},
	{"task.done", "完成任务", "order", ""},
	{"task.supervise", "超时任务督办", "order", ""},
	{"order.leak.handle", "漏损工单确认/维修", "order", ""},     // T22-3
	{"order.leak.verify", "漏损工单核销", "order", ""},        // T22-3
	{"order.dispatch.edit", "调度指令下达/驳回", "order", ""},   // T22-3
	{"order.dispatch.exec", "调度指令执行/完成", "order", ""},   // T22-3
	{"archive.household.edit", "排水许可维护", "archive", ""}, // T22-3
	{"material.item.edit", "物资档案维护", "material", ""},
	{"material.txn", "出入库登记", "material", ""},
	{"material.purchase.apply", "采购申请", "material", ""},
	{"material.purchase.approve", "采购审批", "material", "region"},
	{"material.supplier.edit", "供应商维护", "material", "group"},
	{"assess.contract.edit", "外委合同维护", "assess", "region"},
	{"assess.indicator.edit", "考核指标维护", "assess", "group"},
	{"assess.score", "月度考核评分", "assess", "region"},
	{"public.appeal.handle", "诉求受理/转办/处置", "public", ""}, // T22-3
	{"public.appeal.visit", "诉求回访", "public", ""},        // T22-3
	{"public.disclose.edit", "信息公开维护", "public", ""},     // T22-3
	{"public.openday.edit", "开放日与科普维护", "public", ""},    // T22-3
	{"config.edit", "表单/流程/报表模板维护", "config", "group"},
	{"system.user.edit", "用户管理", "system", ""},
	{"system.role.edit", "角色权限配置", "system", ""},
	{"system.audit.view", "安全审计查看", "system", "group"},
	// T22-2 设备资产 / 安全应急 / 人员（已有库由 bizMigrateT22_2 按默认矩阵追加）
	{"equip.spare.txn", "备件出入库登记", "equip", ""},
	{"equip.inspect.edit", "巡检计划启停", "equip", ""},
	{"equip.inspect.towo", "巡检异常转工单", "equip", ""},
	{"safety.hazard.handle", "隐患整改流转", "safety", ""},
	{"safety.hazard.accept", "隐患验收/退回", "safety", ""},
	{"safety.permit.approve", "作业票审批/关闭", "safety", ""},
	{"safety.chemical.edit", "危化品盘点", "safety", ""},
	{"safety.levee.report", "堤防险情上报", "safety", ""},
	{"safety.levee.handle", "堤防险情处置", "safety", ""},
	{"safety.levee.close", "堤防险情销号", "safety", "region"},
	{"assess.staff.edit", "证书复审换证登记", "assess", ""},
	// T22-4 数据治理
	{"data.quality.fix", "数据质量问题整改/闭环", "data", ""},
	{"data.share.approve", "数据共享申请审批", "data", "region"},
	{"iot.bind.edit", "物联映射与阈值维护", "iot", ""},
	// T47 RBAC 补齐（已有库由 bizMigrateT47Buttons 按默认矩阵追加，严禁授 operator）
	{"project.edit", "工程立项/变更/转固维护", "project", ""},
	{"finance.edit", "业财结算/双碳核算/绿电核销", "finance", ""},
	{"finance.approve", "双碳签发/外委扣款终审/结算核准", "finance", "region"},
	{"report.env.approve", "排污许可审核归档/LIMS签发", "report", ""},
}

// T22-2 新增按钮码：已有库的 biz_role_perms 行由 bizMigrateT22_2 按默认矩阵一次性追加
var bizButtonsT22_2 = []string{"equip.spare.txn", "equip.inspect.edit", "equip.inspect.towo", "safety.hazard.handle", "safety.hazard.accept",
	"safety.permit.approve", "safety.chemical.edit", "safety.levee.report", "safety.levee.handle", "safety.levee.close", "assess.staff.edit"}

// T47 新增按钮码：已有库的 biz_role_perms 行由 bizMigrateT47Buttons 按默认矩阵一次性追加（绝不授 operator）
var bizButtonsT47 = []string{"project.edit", "finance.edit", "finance.approve", "report.env.approve"}

var bizScopes = []bizMenuDef{{"subtree", "本组织及下级"}, {"self", "仅本人经办"}}

type bizPermDef struct {
	menus, buttons []string
	scope          string
}

var bizDefaultPerms = map[string]bizPermDef{
	// T22：按原驾驶舱导航权限授权新组——集团/厂长原有 nav.*，新增 5 组全给；班组原只有 nav.wwtp，只给设备资产、安全应急
	// T48：新增 5 个主业组（supply/cis/wwtp/drainage/rural）；operator 仅追加 supply/wwtp/rural（不授 cis/drainage/archive）
	"admin": {[]string{"work", "report", "order", "supply", "cis", "wwtp", "drainage", "hydro", "rural", "equip", "safety", "archive", "material", "assess", "public", "project", "finance", "data", "iot", "config", "system"}, []string{"*"}, "subtree"},
	"group_mgr": {[]string{"work", "report", "order", "supply", "cis", "wwtp", "drainage", "hydro", "rural", "equip", "safety", "archive", "material", "assess", "public", "project", "finance", "data", "iot", "config", "system"}, []string{
		"order.create", "order.supervise", "order.comment", "task.supervise", "material.purchase.approve", "material.supplier.edit",
		"assess.contract.edit", "assess.indicator.edit", "assess.score", "config.edit", "system.audit.view",
		"safety.hazard.accept", "safety.levee.close", "assess.staff.edit",
		"order.dispatch.edit", "public.appeal.handle", "public.appeal.visit", "public.disclose.edit", "public.openday.edit",
		"data.quality.fix", "data.share.approve", "iot.bind.edit",
		"safety.levee.report",
		"project.edit", "finance.edit", "finance.approve", "report.env.approve"}, "subtree"}, // T22-5：原水利堤防页集团/区域可上报（hazReport = lv >= 厂站），迁移后保留
	"plant_mgr": {[]string{"work", "report", "order", "supply", "cis", "wwtp", "drainage", "hydro", "rural", "equip", "safety", "archive", "material", "assess", "public", "project", "finance", "data", "iot", "config"}, []string{
		"report.lab.edit", "report.daily.edit", "report.daily.approve", "report.inspect.edit", "report.inspect.towo",
		"order.create", "order.handle", "order.review", "order.comment", "task.template.edit", "task.done",
		"material.item.edit", "material.txn", "material.purchase.apply",
		"equip.spare.txn", "equip.inspect.edit", "equip.inspect.towo", "safety.hazard.handle", "safety.hazard.accept", "safety.permit.approve",
		"safety.chemical.edit", "safety.levee.report", "safety.levee.handle", "assess.staff.edit",
		"report.rural.edit", "report.fault.edit", "order.leak.handle", "order.leak.verify", "order.dispatch.edit", "order.dispatch.exec",
		"archive.household.edit", "public.appeal.handle", "public.appeal.visit", "public.disclose.edit", "public.openday.edit",
		"data.quality.fix", "iot.bind.edit",
		"project.edit", "finance.edit", "report.env.approve"}, "subtree"},
	"operator": {[]string{"work", "report", "order", "supply", "wwtp", "hydro", "rural", "equip", "safety", "material"}, []string{
		"report.lab.edit", "report.daily.edit", "report.inspect.edit", "report.inspect.towo",
		"order.create", "order.handle", "order.comment", "task.done", "material.txn",
		"equip.spare.txn", "equip.inspect.towo", "safety.hazard.handle", "safety.levee.report",
		"report.rural.edit", "report.fault.edit", "order.leak.handle", "order.dispatch.exec"}, "self"}, // T22-3 末行
}

// ---------------------------------------------------------------- 表

// BizRolePerm 角色在业务端的菜单/按钮/数据范围（按系统角色 code 一行）
type BizRolePerm struct {
	model.Base
	RoleCode  string `gorm:"size:32;uniqueIndex" json:"roleCode"`
	Menus     string `gorm:"type:text" json:"menus"`   // 逗号分隔
	Buttons   string `gorm:"type:text" json:"buttons"` // 逗号分隔，* 表示全部
	DataScope string `gorm:"size:16" json:"dataScope"` // subtree|self
	Updater   string `gorm:"size:64" json:"updater"`
}

func (BizRolePerm) TableName() string { return "biz_role_perms" }

// BizAuditLog 安全审计：/api/biz 下的写操作
type BizAuditLog struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	TS       time.Time `gorm:"index" json:"ts"`
	UserID   uint      `gorm:"index" json:"userId"`
	Username string    `gorm:"size:64" json:"username"`
	Name     string    `gorm:"size:64" json:"name"`
	Role     string    `gorm:"size:32" json:"role"`
	OrgPath  string    `gorm:"size:255;index" json:"-"`
	OrgName  string    `gorm:"size:128" json:"orgName"`
	Method   string    `gorm:"size:8" json:"method"`
	Path     string    `gorm:"size:255" json:"path"`
	Action   string    `gorm:"size:64" json:"action"`
	Status   int       `json:"status"`
	IP       string    `gorm:"size:64" json:"ip"`
	Body     string    `gorm:"type:text" json:"body"`
	Ms       int64     `json:"ms"`
}

func (BizAuditLog) TableName() string { return "biz_audit_logs" }

// BizMessage 站内消息（按接收人一行）
type BizMessage struct {
	model.Base
	UserID  uint       `gorm:"index" json:"userId"`
	Kind    string     `gorm:"size:16;index" json:"kind"` // workorder|alarm|approve|task|report|system
	Title   string     `gorm:"size:255" json:"title"`
	Content string     `gorm:"type:text" json:"content"`
	Link    string     `gorm:"size:255" json:"link"`
	Sender  string     `gorm:"size:64" json:"sender"`
	ReadAt  *time.Time `json:"readAt"`
}

func (BizMessage) TableName() string { return "biz_messages" }

// ---------------------------------------------------------------- 上下文

type bizCtx struct {
	sc    *mw.Scope
	User  model.User
	Role  model.Role
	Root  model.Org
	Perm  BizRolePerm
	Label string // admin|jituan|quyu|jinhu|banzu
	menus map[string]bool
	btns  map[string]bool
}

const (
	bizCtxKey     = "sw.biz"
	bizAuditedKey = "sw.bizAudited"
)

var bizLabelNames = map[string]string{"admin": "管理员", "jituan": "集团", "quyu": "区域", "jinhu": "厂长", "banzu": "运行班组"}

func bizGet(c *gin.Context) *bizCtx { return c.MustGet(bizCtxKey).(*bizCtx) }

func bizSplit(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func (b *bizCtx) admin() bool { return b.sc.Role == "admin" }

func (b *bizCtx) levelOK(l string) bool {
	switch l {
	case "group":
		return b.Root.Type == "group"
	case "region":
		return b.Root.Type == "group" || b.Root.Type == "region"
	}
	return true
}

func (b *bizCtx) compute() {
	b.menus, b.btns = map[string]bool{}, map[string]bool{}
	switch b.sc.Role {
	case "admin":
		b.Label = "admin"
	case "group_mgr":
		b.Label = "quyu"
		if b.Root.Type == "group" {
			b.Label = "jituan"
		}
	case "plant_mgr":
		b.Label = "jinhu"
	case "operator":
		b.Label = "banzu"
	default:
		b.Label = b.sc.Role
	}
	if b.Perm.ID == 0 { // 未配置时用默认矩阵
		d := bizDefaultPerms[b.sc.Role]
		b.Perm.RoleCode, b.Perm.Menus, b.Perm.Buttons, b.Perm.DataScope = b.sc.Role, strings.Join(d.menus, ","), strings.Join(d.buttons, ","), d.scope
	}
	if b.admin() {
		for _, m := range bizMenus {
			b.menus[m.Code] = true
		}
		for _, bt := range bizButtons {
			b.btns[bt.Code] = true
		}
		b.Perm.DataScope = "subtree"
		return
	}
	for _, m := range bizSplit(b.Perm.Menus) {
		b.menus[m] = true
	}
	all, set := b.Perm.Buttons == "*", map[string]bool{}
	for _, x := range bizSplit(b.Perm.Buttons) {
		set[x] = true
	}
	for _, bt := range bizButtons {
		if (all || set[bt.Code]) && b.levelOK(bt.Level) && b.menus[bt.Menu] {
			b.btns[bt.Code] = true
		}
	}
}

// self 数据范围为“仅本人经办”
func (b *bizCtx) self() bool { return !b.admin() && b.Perm.DataScope == "self" }

func (b *bizCtx) can(btn string) bool { return b.btns[btn] }

func (h *H) bizLoad() gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := mw.Get(c)
		b := &bizCtx{sc: sc}
		h.DB.Limit(1).Find(&b.User, sc.UserID)
		h.DB.Where("code = ?", sc.Role).Limit(1).Find(&b.Role)
		h.DB.Where("path = ?", sc.RootPath).Limit(1).Find(&b.Root)
		h.DB.Where("role_code = ?", sc.Role).Limit(1).Find(&b.Perm)
		b.compute()
		c.Set(bizCtxKey, b)
		c.Next()
	}
}

func bizMenuGuard(menu string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !bizGet(c).menus[menu] {
			resp.Fail(c, http.StatusForbidden, "无菜单权限："+menu)
			return
		}
		c.Next()
	}
}

// bizMenuGuardAny 拥有任一指定菜单或全部菜单权限即放行，否则返回 HTTP 403。
func bizMenuGuardAny(menus ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		b := bizGet(c)
		if b.admin() || b.menus["*"] {
			c.Next()
			return
		}
		for _, m := range menus {
			if b.menus[m] {
				c.Next()
				return
			}
		}
		resp.Fail(c, http.StatusForbidden, "无菜单权限："+strings.Join(menus, "/"))
	}
}

func bizNeed(btn string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !bizGet(c).can(btn) {
			name := btn
			for _, b := range bizButtons {
				if b.Code == btn {
					name = b.Name
				}
			}
			resp.Fail(c, http.StatusForbidden, "无操作权限："+name)
			return
		}
		c.Next()
	}
}

// bizNeedAny 拥有任一指定按钮权限（或管理员）即放行，否则返回 HTTP 403。
func bizNeedAny(btns ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		b := bizGet(c)
		if b.admin() {
			c.Next()
			return
		}
		for _, btn := range btns {
			if b.can(btn) {
				c.Next()
				return
			}
		}
		names := make([]string, 0, len(btns))
		for _, btn := range btns {
			name := btn
			for _, def := range bizButtons {
				if def.Code == btn {
					name = def.Name
					break
				}
			}
			names = append(names, name)
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限："+strings.Join(names, "/"))
	}
}

// ---------------------------------------------------------------- 审计

// bizRouteNames 方法+完整路由 → 中文操作名（审计日志与接口清单用）
var bizRouteNames = map[string]string{}

func bizR(g *gin.RouterGroup, method, path, name string, hs ...gin.HandlerFunc) {
	bizRouteNames[method+" "+g.BasePath()+path] = name
	g.Handle(method, path, hs...)
}

func bizMask(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, vv := range x {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "password") || strings.Contains(lk, "pwd") || strings.Contains(lk, "secret") || strings.Contains(lk, "token") {
				x[k] = "***"
			} else {
				x[k] = bizMask(vv)
			}
		}
	case []any:
		for i := range x {
			x[i] = bizMask(x[i])
		}
	}
	return v
}

func bizMaskBody(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return "(非 JSON 请求体，" + strconv.Itoa(len(b)) + " 字节)"
	}
	out, _ := json.Marshal(bizMask(v))
	s := string(out)
	if r := []rune(s); len(r) > 1000 {
		s = string(r[:1000]) + "…"
	}
	return s
}

func (h *H) bizAudit() gin.HandlerFunc {
	return func(c *gin.Context) {
		m := c.Request.Method
		if m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions {
			c.Next()
			return
		}
		var body []byte
		if c.Request.Body != nil {
			body, _ = io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
		}
		t0 := time.Now()
		c.Set(bizAuditedKey, true)
		c.Next()
		sc := mw.Get(c)
		var u model.User
		h.DB.Limit(1).Find(&u, sc.UserID)
		action := bizRouteNames[m+" "+c.FullPath()]
		if action == "" {
			action = "未知操作"
		}
		h.DB.Create(&BizAuditLog{TS: time.Now(), UserID: sc.UserID, Username: u.Username, Name: u.Name, Role: sc.Role, OrgPath: sc.Org.Path,
			OrgName: sc.Org.Name, Method: m, Path: c.Request.URL.Path, Action: action, Status: c.Writer.Status(), IP: c.ClientIP(),
			Body: bizMaskBody(body), Ms: time.Since(t0).Milliseconds()})
	}
}

func sanitizeAuditSummary(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > 500 {
		s = string(r[:500]) + "…"
	}
	return s
}

// recordAudit 统一审计写入辅助：若 biz_audit_logs 表不存在则静默跳过，绝不记录密码或令牌原文。
func (h *H) recordAudit(c *gin.Context, action, path, summary string, status int) {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&BizAuditLog{}) {
		return
	}
	if c != nil {
		if audited, ok := c.Get(bizAuditedKey); ok {
			if b, ok := audited.(bool); ok && b {
				return
			}
		}
	}
	var uid uint
	var role, orgPath, orgName, uname, name string
	if c != nil {
		if v, exists := c.Get("sw.scope"); exists {
			if sc, ok := v.(*mw.Scope); ok && sc != nil {
				uid = sc.UserID
				role = sc.Role
				orgPath = sc.Org.Path
				orgName = sc.Org.Name
			}
		}
		if uid > 0 && h.DB.Migrator().HasTable(&model.User{}) {
			var u model.User
			if h.DB.Select("username, name").Limit(1).Find(&u, uid).Error == nil {
				uname = u.Username
				name = u.Name
			}
		}
	}
	h.writeAuditRow(c, uid, uname, name, role, orgPath, orgName, action, path, summary, status)
}

func (h *H) recordAuditWithUser(c *gin.Context, uid uint, uname, role, action, path, summary string, status int) {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&BizAuditLog{}) {
		return
	}
	var name, orgPath, orgName string
	if uid > 0 && h.DB.Migrator().HasTable(&model.User{}) {
		var u model.User
		if h.DB.Select("username, name, org_id").Limit(1).Find(&u, uid).Error == nil {
			if uname == "" {
				uname = u.Username
			}
			name = u.Name
			if u.OrgID > 0 && h.DB.Migrator().HasTable(&model.Org{}) {
				var o model.Org
				if h.DB.Select("path, name").Limit(1).Find(&o, u.OrgID).Error == nil {
					orgPath = o.Path
					orgName = o.Name
				}
			}
		}
	}
	h.writeAuditRow(c, uid, uname, name, role, orgPath, orgName, action, path, summary, status)
}

func (h *H) writeAuditRow(c *gin.Context, uid uint, uname, name, role, orgPath, orgName, action, path, summary string, status int) {
	method, ip := "", ""
	if c != nil {
		if c.Request != nil {
			method = c.Request.Method
			if path == "" {
				path = c.Request.URL.Path
			}
		}
		ip = c.ClientIP()
	}
	entry := BizAuditLog{
		TS:       time.Now(),
		UserID:   uid,
		Username: uname,
		Name:     name,
		Role:     role,
		OrgPath:  orgPath,
		OrgName:  orgName,
		Method:   method,
		Path:     path,
		Action:   action,
		Status:   status,
		IP:       ip,
		Body:     sanitizeAuditSummary(summary),
	}
	_ = h.DB.Create(&entry).Error
}

// ---------------------------------------------------------------- 通用工具

func bizPageArgs(c *gin.Context) (int, int) {
	p, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	s, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if p < 1 {
		p = 1
	}
	if s < 1 || s > 200 {
		s = 20
	}
	return p, s
}

func bizJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func bizHasPlant(sc *mw.Scope, pid uint) bool {
	for _, id := range sc.PlantIDs {
		if id == pid {
			return true
		}
	}
	return false
}

// bizPlantIDArg 解析 ?plantId=，不传时取当前视角下第一个厂；不在权限内返回 false
func bizPlantIDArg(c *gin.Context, v string) (uint, bool) {
	sc := mw.Get(c)
	if v == "" {
		if len(sc.PlantIDs) == 0 {
			return 0, false
		}
		ids := append([]uint{}, sc.PlantIDs...)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids[0], true
	}
	id, _ := strconv.Atoi(v)
	return uint(id), bizHasPlant(sc, uint(id))
}

func (h *H) bizPlantOrgPath(pid uint) string {
	var o model.Org
	h.DB.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).Limit(1).Find(&o)
	return o.Path
}

// bizAncestors 权限根的上级路径：/1/3/ → [/1/]
func bizAncestors(p string) []string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	out := []string{}
	for i := 1; i < len(parts); i++ {
		out = append(out, "/"+strings.Join(parts[:i], "/")+"/")
	}
	if len(out) == 0 {
		out = append(out, "-") // 保证 IN 列表非空
	}
	return out
}

// bizOrgScope 非厂站对象可见范围：权限根以下 + 上级共享
func bizOrgScope(q *gorm.DB, root string) *gorm.DB {
	return q.Where("org_path LIKE ? OR org_path IN ?", root+"%", bizAncestors(root))
}

// bizOrgWritable 只有权限根以下的对象可修改
func bizOrgWritable(root, path string) bool { return path != "" && strings.HasPrefix(path, root) }

// bizNotify 给 orgPath 所在组织链上的用户（厂站本级及上级区域、集团、管理员）发消息，exclude 为操作人
func (h *H) bizNotify(orgPath string, exclude uint, kind, title, content, link, sender string) {
	var us []model.User
	h.DB.Find(&us)
	var os []model.Org
	h.DB.Select("id, path").Find(&os)
	paths := map[uint]string{}
	for _, o := range os {
		paths[o.ID] = o.Path
	}
	var msgs []BizMessage
	for _, u := range us {
		if p := paths[u.OrgID]; u.ID != exclude && p != "" && strings.HasPrefix(orgPath, p) {
			msgs = append(msgs, BizMessage{UserID: u.ID, Kind: kind, Title: title, Content: content, Link: link, Sender: sender})
		}
	}
	if len(msgs) > 0 {
		if h.DB.Create(&msgs).Error == nil {
			uids := make([]uint, 0, len(msgs))
			for _, m := range msgs {
				uids = append(uids, m.UserID)
			}
			t46SsePublish(uids, map[string]any{
				"title":  title,
				"kind":   kind,
				"link":   link,
				"sender": sender,
			})
		}
	}
}

func (h *H) bizPlantsUnder(path string) []model.Plant {
	var ps []model.Plant
	h.DB.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", path+"%").Order("plants.id").Find(&ps)
	return ps
}

// ---------------------------------------------------------------- 注册

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.bizRegister(a) })
}

func (h *H) bizRegister(a *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}); err != nil {
		fmt.Println("biz automigrate:", err)
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	bizR(b, "GET", "/me", "业务端身份", h.bizMe)

	w := b.Group("/work", bizMenuGuard("work"))
	bizR(w, "GET", "/home", "工作首页", h.bizWorkHome)
	bizR(w, "GET", "/messages", "消息列表", h.bizMessages)
	bizR(w, "POST", "/messages/:id/read", "消息标记已读", h.bizMessageRead)
	bizR(w, "POST", "/messages/read-all", "消息全部已读", h.bizMessageReadAll)
	h.bizRegWork(w) // T22-1 预警处置、工单看板（ext_biz_work.go）

	h.bizRegReport(b.Group("/report", bizMenuGuard("report")))
	h.bizRegOrder(b.Group("/order", bizMenuGuard("order")))
	h.bizRegMaterial(b.Group("/material", bizMenuGuard("material")))
	h.bizRegAssess(b.Group("/assess", bizMenuGuard("assess")))
	h.bizRegConfig(b.Group("/config", bizMenuGuard("config")))
	h.bizRegEquip(b.Group("/equip", bizMenuGuard("equip")))       // T22-2 ext_biz_equip.go
	h.bizRegSafety(b.Group("/safety", bizMenuGuard("safety")))    // T22-2 ext_biz_safety.go
	h.bizRegPublic(b.Group("/public", bizMenuGuard("public")))    // T22-3
	h.bizRegArchive(b.Group("/archive", bizMenuGuard("archive"))) // T22-3
	h.bizRegData(b.Group("/data", bizMenuGuard("data")))          // T22-4 ext_biz_data.go

	s := b.Group("/system", bizMenuGuard("system"))
	bizR(s, "GET", "/users", "用户列表", h.bizUsers)
	bizR(s, "POST", "/users", "新增用户", bizNeed("system.user.edit"), h.bizUserCreate)
	bizR(s, "PUT", "/users/:id", "修改用户", bizNeed("system.user.edit"), h.bizUserUpdate)
	bizR(s, "GET", "/roles", "角色权限列表", h.bizRoles)
	bizR(s, "PUT", "/roles/:code", "修改角色权限", bizNeed("system.role.edit"), h.bizRoleUpdate)
	bizR(s, "GET", "/audit", "审计日志", bizNeed("system.audit.view"), h.bizAuditList)

	h.bizSeedCommon()
	if ok, err := h.bizMigrateT22(); err != nil {
		fmt.Println("biz migrate t22:", err)
	} else if ok {
		fmt.Println("biz migrate: t22 menus applied")
	}
	if ok, err := h.bizMigrateT22_2(); err != nil {
		fmt.Println("biz migrate t22_2:", err)
	} else if ok {
		fmt.Println("biz migrate: t22_2 buttons applied")
	}
	h.bizMigrateT223() // T22-3：已有库追加新按钮码
	if ok, err := h.bizMigrateT22_5(); err != nil {
		fmt.Println("biz migrate t22_5:", err)
	} else if ok {
		fmt.Println("biz migrate: t22_5 levee report applied")
	}
	if ok, err := h.bizMigrateT41(); err != nil {
		fmt.Println("biz migrate t41:", err)
	} else if ok {
		fmt.Println("biz migrate: t41 hydro/project/finance menus applied")
	}
	if ok, err := h.bizMigrateT47Buttons(); err != nil {
		fmt.Println("biz migrate t47 buttons:", err)
	} else if ok {
		fmt.Println("biz migrate: t47 rbac buttons applied")
	}
	if ok, err := h.bizMigrateT48Menus(); err != nil {
		fmt.Println("biz migrate t48 menus:", err)
	} else if ok {
		fmt.Println("biz migrate: t48 supply/cis/wwtp/drainage/rural menus applied")
	}
}

// bizMigrateT22_2 已有库一次性追加 T22-2 新按钮码：每个角色行只追加默认矩阵里有、该行还没有的 bizButtonsT22_2，
// 不删、不改其他按钮；buttons 为 * 的行不动；sw_migrations 标记 t22_2_biz_buttons，之后人工去掉的按钮不会被加回。
func (h *H) bizMigrateT22_2() (bool, error) {
	return h.migrateOnce("t22_2_biz_buttons", func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, bizButtonsT22_2)
	})
}

// bizMigrateT22_5 T22-5 验收补漏：group_mgr 默认矩阵补 safety.levee.report（原水利堤防页集团/区域可上报险情），
// 规则同 bizMigrateT22_2；sw_migrations 标记 t22_5_levee_report。
func (h *H) bizMigrateT22_5() (bool, error) {
	return h.migrateOnce("t22_5_levee_report", func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, []string{"safety.levee.report"})
	})
}

// bizMigrateT47Buttons 已有库一次性追加 T47 新增的 4 个 RBAC 按钮码：
// project.edit / finance.edit / finance.approve / report.env.approve，严格按默认矩阵追加（绝不授 operator）。
func (h *H) bizMigrateT47Buttons() (bool, error) {
	return h.migrateOnce("t47_rbac_buttons", func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, bizButtonsT47)
	})
}

// bizMigrateT48Menus 已有库一次性追加 T48 新增的 5 个全产业链主业菜单组：
// supply / cis / wwtp / drainage / rural（严格按默认矩阵追加，不授 operator cis/drainage）。
func (h *H) bizMigrateT48Menus() (bool, error) {
	return h.bizMigrateAppendMenus("t48_biz_menus", bizMenusT48)
}

// bizAppendDefaultButtons 给已有 biz_role_perms 行追加 codes 中「默认矩阵里有、该行还没有」的按钮码；
// 不删、不改其他按钮，buttons 为 * 的行与默认矩阵外的角色不动。
func bizAppendDefaultButtons(tx *gorm.DB, codes []string) error {
	var rows []BizRolePerm
	if err := tx.Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		d, ok := bizDefaultPerms[r.RoleCode]
		if !ok || strings.TrimSpace(r.Buttons) == "*" {
			continue
		}
		have, want := map[string]bool{}, map[string]bool{}
		bs := bizSplit(r.Buttons)
		for _, x := range bs {
			have[x] = true
		}
		for _, x := range d.buttons {
			want[x] = true
		}
		added := false
		for _, x := range codes {
			if want[x] && !have[x] {
				bs, have[x], added = append(bs, x), true, true
			}
		}
		if !added {
			continue
		}
		if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Update("buttons", strings.Join(bs, ",")).Error; err != nil {
			return err
		}
	}
	return nil
}

// bizMigrateT22 已有库一次性追加 T22 新菜单组：每个角色行只追加默认矩阵里有、该行还没有的新组，
// 不删、不改其他菜单与按钮；sw_migrations 标记 t22_biz_menus，之后人工去掉的菜单不会被加回。
func (h *H) bizMigrateT22() (bool, error) {
	return h.bizMigrateAppendMenus("t22_biz_menus", bizMenusT22)
}

// bizMigrateT41 已有库一次性追加 T41 新增的 hydro/project/finance 菜单组。
func (h *H) bizMigrateT41() (bool, error) {
	return h.bizMigrateAppendMenus("t41_biz_menus", bizMenusT41)
}

func (h *H) bizMigrateAppendMenus(key string, targets []string) (bool, error) {
	return h.migrateOnce(key, func(tx *gorm.DB) error {
		var rows []BizRolePerm
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			d, ok := bizDefaultPerms[r.RoleCode]
			if !ok {
				continue
			}
			have, want := map[string]bool{}, map[string]bool{}
			for _, m := range bizSplit(r.Menus) {
				have[m] = true
			}
			for _, m := range d.menus {
				want[m] = true
			}
			added := false
			for _, m := range targets {
				if want[m] && !have[m] {
					have[m], added = true, true
				}
			}
			if !added {
				continue
			}
			var ms []string // 按 bizMenus 顺序重排，保留行里已有的（含非目录码，原样放末尾）
			for _, m := range bizMenus {
				if have[m.Code] {
					ms = append(ms, m.Code)
					delete(have, m.Code)
				}
			}
			for _, m := range bizSplit(r.Menus) {
				if have[m] {
					ms = append(ms, m)
				}
			}
			if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Update("menus", strings.Join(ms, ",")).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- 身份

func (h *H) bizMe(c *gin.Context) {
	b := bizGet(c)
	menus, btns := []string{}, []string{}
	for _, m := range bizMenus {
		if b.menus[m.Code] {
			menus = append(menus, m.Code)
		}
	}
	for _, x := range bizButtons {
		if b.btns[x.Code] {
			btns = append(btns, x.Code)
		}
	}
	resp.OK(c, gin.H{"user": gin.H{"id": b.User.ID, "username": b.User.Username, "name": b.User.Name},
		"role": b.sc.Role, "roleName": b.Role.Name, "label": b.Label, "labelName": bizLabelNames[b.Label],
		"rootOrg": b.Root, "currentOrg": b.sc.Org, "menus": menus, "buttons": btns, "dataScope": b.Perm.DataScope,
		"purchaseThreshold": bizPurchaseGroupThreshold})
}

// ---------------------------------------------------------------- 我的工作

type bizWorkItem struct {
	Kind    string    `json:"kind"` // workorder|alarm|purchase|daily|task
	ID      uint      `json:"id"`
	Title   string    `json:"title"`
	Sub     string    `json:"sub"`
	Status  string    `json:"status"`
	Action  string    `json:"action"` // 待办动作 / 已办动作
	Level   int       `json:"level"`
	Time    time.Time `json:"time"`
	Link    string    `json:"link"`
	Overdue bool      `json:"overdue"`
}

var bizWoStatusName = map[string]string{"draft": "待确认", "pending": "待接单", "processing": "处理中", "review": "待审核", "done": "已结案"}

func bizSortItems(list []bizWorkItem, n int) []bizWorkItem {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Time.After(list[j].Time) })
	if len(list) > n {
		list = list[:n]
	}
	return list
}

func (h *H) bizWorkHome(c *gin.Context) {
	b := bizGet(c)
	sc := b.sc
	names := h.plantNames(sc.PlantIDs)
	now := time.Now()
	todo, done, mine := []bizWorkItem{}, []bizWorkItem{}, []bizWorkItem{}

	// 待办：工单
	var sts []string
	if b.can("order.handle") {
		sts = append(sts, "draft", "pending", "processing")
	}
	if b.can("order.review") {
		sts = append(sts, "review")
	}
	if len(sts) > 0 {
		q := h.DB.Where("plant_id IN ? AND status IN ?", sc.PlantIDs, sts)
		if b.self() {
			q = q.Where("(creator = ? OR assignee = ? OR assignee = '')", b.User.Name, b.User.Name)
		}
		var wos []model.WorkOrder
		q.Order("created_at desc").Limit(60).Find(&wos)
		act := map[string]string{"draft": "确认派发", "pending": "接单", "processing": "处理并提交审核", "review": "审核结案"}
		for _, w := range wos {
			todo = append(todo, bizWorkItem{Kind: "workorder", ID: w.ID, Title: w.Title, Sub: names[w.PlantID] + " · " + w.Code, Status: bizWoStatusName[w.Status],
				Action: act[w.Status], Level: w.Priority, Time: w.CreatedAt, Link: fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), Overdue: w.DueAt != nil && w.DueAt.Before(now)})
		}
	}
	// 待办：督办过的超时工单（上级）
	if b.can("order.supervise") {
		var wos []model.WorkOrder
		h.DB.Where("plant_id IN ? AND status <> ? AND due_at IS NOT NULL AND due_at < ?", sc.PlantIDs, "done", now).Order("due_at").Limit(30).Find(&wos)
		for _, w := range wos {
			todo = append(todo, bizWorkItem{Kind: "workorder", ID: w.ID, Title: w.Title, Sub: names[w.PlantID] + " · " + w.Code, Status: bizWoStatusName[w.Status],
				Action: "超时督办", Level: w.Priority, Time: *w.DueAt, Link: fmt.Sprintf("/biz/order/workorders?id=%d", w.ID), Overdue: true})
		}
	}
	// 待办：预警（一线处理全部未确认；上级只看紧急/重要）
	if b.can("order.handle") || b.can("order.supervise") {
		q := h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "open")
		if !b.can("order.handle") {
			q = q.Where("level <= ?", 2)
		}
		var als []model.Alarm
		q.Order("level, created_at desc").Limit(30).Find(&als)
		for _, a := range als {
			todo = append(todo, bizWorkItem{Kind: "alarm", ID: a.ID, Title: a.Title, Sub: names[a.PlantID] + " · " + a.Category, Status: "未确认",
				Action: "确认预警", Level: a.Level, Time: a.CreatedAt, Link: fmt.Sprintf("/biz/work/alarms?status=all&id=%d", a.ID)})
		}
	}
	// 待办：采购审批
	if b.can("material.purchase.approve") {
		stages := []string{"pending_region"}
		if b.admin() || b.Root.Type == "group" {
			stages = append(stages, "pending_group")
		}
		var prs []BizPurchaseReq
		h.DB.Where("plant_id IN ? AND status IN ?", sc.PlantIDs, stages).Order("created_at desc").Limit(30).Find(&prs)
		for _, p := range prs {
			todo = append(todo, bizWorkItem{Kind: "purchase", ID: p.ID, Title: p.Title, Sub: fmt.Sprintf("%s · %s · ¥%.0f", names[p.PlantID], p.Applicant, p.Amount),
				Status: bizPurchaseStatusName[p.Status], Action: "采购审批", Time: p.CreatedAt, Link: fmt.Sprintf("/biz/material/purchase?id=%d", p.ID)})
		}
	}
	// 待办：日报审核
	if b.can("report.daily.approve") {
		var ds []BizDailyReport
		h.DB.Where("plant_id IN ? AND status = ?", sc.PlantIDs, "submitted").Order("day desc").Limit(30).Find(&ds)
		for _, d := range ds {
			todo = append(todo, bizWorkItem{Kind: "daily", ID: d.ID, Title: names[d.PlantID] + " " + d.Day + " 运行日报", Sub: "填报人 " + d.Submitter, Status: "待审核",
				Action: "日报审核", Time: d.UpdatedAt, Link: fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, d.Day)})
		}
	}
	// 待办：我的任务
	if b.can("task.done") {
		h.bizTaskGenerate()
		var ts []BizTask
		h.bizMyTaskQuery(b).Where("status = ?", "todo").Order("due_at").Limit(40).Find(&ts)
		for _, t := range ts {
			todo = append(todo, bizWorkItem{Kind: "task", ID: t.ID, Title: t.Title, Sub: names[t.PlantID] + " · " + t.Kind, Status: "待完成", Action: "完成任务",
				Time: t.DueAt, Link: "/biz/order/tasks", Overdue: t.DueAt.Before(now)})
		}
	}
	t44Rich, _ := h.t44HubCollectRich(sc, b.menus, names, now, false)
	for _, it := range t44Rich {
		todo = append(todo, it.bizWorkItem)
	}
	// domainCounts 与 /api/biz/t44-hub/summary 完全同源（基础待办 + T41-T45 专业待办）
	baseHubItems := h.t44HubCollectBaseTodos(b, sc, names, now)
	domainCounts := t44HubAggregateDomainCounts(t44Rich, baseHubItems)

	// 已办
	var logs []BizWoLog
	h.DB.Where("actor_id = ? AND plant_id IN ?", sc.UserID, sc.PlantIDs).Order("created_at desc").Limit(40).Find(&logs)
	for _, l := range logs {
		done = append(done, bizWorkItem{Kind: "workorder", ID: l.WorkOrderID, Title: l.WoTitle, Sub: names[l.PlantID] + " · " + l.WoCode, Status: bizWoStatusName[l.ToStatus],
			Action: bizWoActionName[l.Action], Time: l.CreatedAt, Link: fmt.Sprintf("/biz/order/workorders?id=%d", l.WorkOrderID)})
	}
	var fl []BizPurchaseFlow
	h.DB.Where("approver_id = ?", sc.UserID).Order("created_at desc").Limit(20).Find(&fl)
	for _, f := range fl {
		var p BizPurchaseReq
		if h.DB.Where("id = ? AND plant_id IN ?", f.ReqID, sc.PlantIDs).Limit(1).Find(&p); p.ID == 0 {
			continue
		}
		done = append(done, bizWorkItem{Kind: "purchase", ID: p.ID, Title: p.Title, Sub: names[p.PlantID] + " · " + p.Code, Status: bizPurchaseStatusName[p.Status],
			Action: map[bool]string{true: "审批通过", false: "审批驳回"}[f.Result == "pass"], Time: f.CreatedAt, Link: fmt.Sprintf("/biz/material/purchase?id=%d", p.ID)})
	}
	var tds []BizTask
	h.DB.Where("done_by_id = ? AND plant_id IN ?", sc.UserID, sc.PlantIDs).Order("done_at desc").Limit(20).Find(&tds)
	for _, t := range tds {
		if t.DoneAt != nil {
			done = append(done, bizWorkItem{Kind: "task", ID: t.ID, Title: t.Title, Sub: names[t.PlantID] + " · " + t.Kind, Status: "已完成", Action: "完成任务", Time: *t.DoneAt, Link: "/biz/order/tasks"})
		}
	}
	var dap []BizDailyReport
	h.DB.Where("approver_id = ? AND plant_id IN ?", sc.UserID, sc.PlantIDs).Order("approved_at desc").Limit(20).Find(&dap)
	for _, d := range dap {
		if d.ApprovedAt != nil {
			done = append(done, bizWorkItem{Kind: "daily", ID: d.ID, Title: names[d.PlantID] + " " + d.Day + " 运行日报", Sub: "填报人 " + d.Submitter,
				Status: bizDailyStatusName[d.Status], Action: "日报审核", Time: *d.ApprovedAt, Link: fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, d.Day)})
		}
	}

	// 我发起的
	var mw1 []model.WorkOrder
	h.DB.Where("plant_id IN ? AND creator = ?", sc.PlantIDs, b.User.Name).Order("created_at desc").Limit(40).Find(&mw1)
	for _, w := range mw1 {
		mine = append(mine, bizWorkItem{Kind: "workorder", ID: w.ID, Title: w.Title, Sub: names[w.PlantID] + " · " + w.Code, Status: bizWoStatusName[w.Status],
			Action: "发起工单", Level: w.Priority, Time: w.CreatedAt, Link: fmt.Sprintf("/biz/order/workorders?id=%d", w.ID)})
	}
	var mp []BizPurchaseReq
	h.DB.Where("plant_id IN ? AND applicant_id = ?", sc.PlantIDs, sc.UserID).Order("created_at desc").Limit(20).Find(&mp)
	for _, p := range mp {
		mine = append(mine, bizWorkItem{Kind: "purchase", ID: p.ID, Title: p.Title, Sub: fmt.Sprintf("%s · %s · ¥%.0f", names[p.PlantID], p.Code, p.Amount),
			Status: bizPurchaseStatusName[p.Status], Action: "采购申请", Time: p.CreatedAt, Link: fmt.Sprintf("/biz/material/purchase?id=%d", p.ID)})
	}
	var md []BizDailyReport
	h.DB.Where("plant_id IN ? AND submitter_id = ?", sc.PlantIDs, sc.UserID).Order("day desc").Limit(20).Find(&md)
	for _, d := range md {
		mine = append(mine, bizWorkItem{Kind: "daily", ID: d.ID, Title: names[d.PlantID] + " " + d.Day + " 运行日报", Sub: "审核人 " + d.Approver,
			Status: bizDailyStatusName[d.Status], Action: "日报填报", Time: d.UpdatedAt, Link: fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, d.Day)})
	}

	var msgs []BizMessage
	h.DB.Where("user_id = ?", sc.UserID).Order("created_at desc").Limit(20).Find(&msgs)
	var unread int64
	h.DB.Model(&BizMessage{}).Where("user_id = ? AND read_at IS NULL", sc.UserID).Count(&unread)

	// 待办排序：超时优先，其次时间倒序
	sort.SliceStable(todo, func(i, j int) bool {
		if todo[i].Overdue != todo[j].Overdue {
			return todo[i].Overdue
		}
		return todo[i].Time.After(todo[j].Time)
	})
	var domainTotal int64
	for _, n := range domainCounts {
		domainTotal += n
	}
	todoCount := int(domainTotal)
	if todoCount == 0 {
		todoCount = len(todo)
	}
	if len(todo) > 120 {
		todo = todo[:120]
	}
	done, mine = bizSortItems(done, 60), bizSortItems(mine, 60)
	byKind := map[string]int{}
	for _, t := range todo {
		byKind[t.Kind]++
	}
	resp.OK(c, gin.H{"todo": todo, "done": done, "mine": mine, "messages": msgs, "todoByKind": byKind, "domainCounts": domainCounts,
		"counts": gin.H{"todo": todoCount, "done": len(done), "mine": len(mine), "unread": unread}})
}

func (h *H) bizMessages(c *gin.Context) {
	uid := mw.Get(c).UserID
	q := h.DB.Model(&BizMessage{}).Where("user_id = ?", uid)
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	if c.Query("unread") == "1" {
		q = q.Where("read_at IS NULL")
	}
	var total, unread int64
	q.Count(&total)
	h.DB.Model(&BizMessage{}).Where("user_id = ? AND read_at IS NULL", uid).Count(&unread)
	p, s := bizPageArgs(c)
	var list []BizMessage
	q.Order("created_at desc").Offset((p - 1) * s).Limit(s).Find(&list)
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	var kinds []kv
	h.DB.Model(&BizMessage{}).Select("kind as k, count(*) as n").Where("user_id = ? AND read_at IS NULL", uid).Group("kind").Scan(&kinds)
	resp.OK(c, gin.H{"list": list, "total": total, "unread": unread, "unreadByKind": kinds})
}

func (h *H) bizMessageRead(c *gin.Context) {
	now := time.Now()
	r := h.DB.Model(&BizMessage{}).Where("id = ? AND user_id = ? AND read_at IS NULL", c.Param("id"), mw.Get(c).UserID).Update("read_at", &now)
	resp.OK(c, gin.H{"updated": r.RowsAffected})
}

func (h *H) bizMessageReadAll(c *gin.Context) {
	now := time.Now()
	r := h.DB.Model(&BizMessage{}).Where("user_id = ? AND read_at IS NULL", mw.Get(c).UserID).Update("read_at", &now)
	resp.OK(c, gin.H{"updated": r.RowsAffected})
}

// ---------------------------------------------------------------- 系统管理

type bizUserRow struct {
	ID        uint      `json:"id"`
	Username  string    `json:"username"`
	Name      string    `json:"name"`
	RoleID    uint      `json:"roleId"`
	RoleCode  string    `json:"roleCode"`
	RoleName  string    `json:"roleName"`
	OrgID     uint      `json:"orgId"`
	OrgName   string    `json:"orgName"`
	OrgType   string    `json:"orgType"`
	LabelName string    `json:"labelName"`
	CreatedAt time.Time `json:"createdAt"`
}

func (h *H) bizUsers(c *gin.Context) {
	sc := mw.Get(c)
	var orgs []model.Org
	h.DB.Where("path LIKE ?", sc.RootPath+"%").Find(&orgs)
	om, ids := map[uint]model.Org{}, []uint{}
	for _, o := range orgs {
		om[o.ID] = o
		ids = append(ids, o.ID)
	}
	var roles []model.Role
	h.DB.Find(&roles)
	rm := map[uint]model.Role{}
	for _, r := range roles {
		rm[r.ID] = r
	}
	q := h.DB.Where("org_id IN ?", ids)
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		q = q.Where("username LIKE ? OR name LIKE ?", "%"+kw+"%", "%"+kw+"%")
	}
	if oid := c.Query("orgId"); oid != "" {
		id, _ := strconv.Atoi(oid)
		if o, ok := om[uint(id)]; ok {
			var sub []uint
			for _, x := range orgs {
				if strings.HasPrefix(x.Path, o.Path) {
					sub = append(sub, x.ID)
				}
			}
			q = q.Where("org_id IN ?", sub)
		}
	}
	var us []model.User
	q.Order("id").Find(&us)
	out := []bizUserRow{}
	for _, u := range us {
		r, o := rm[u.RoleID], om[u.OrgID]
		b := &bizCtx{sc: &mw.Scope{Role: r.Code}, Root: o, Perm: BizRolePerm{Base: model.Base{ID: 1}}}
		b.compute()
		out = append(out, bizUserRow{ID: u.ID, Username: u.Username, Name: u.Name, RoleID: u.RoleID, RoleCode: r.Code, RoleName: r.Name,
			OrgID: u.OrgID, OrgName: o.Name, OrgType: o.Type, LabelName: bizLabelNames[b.Label], CreatedAt: u.CreatedAt})
	}
	resp.OK(c, gin.H{"list": out, "roles": roles})
}

type bizUserIn struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	RoleID   uint   `json:"roleId"`
	OrgID    uint   `json:"orgId"`
	Password string `json:"password"`
	Disabled *bool  `json:"disabled"`
}

// bizPwdOK 密码强度：至少 8 位，同时包含字母和数字
func bizPwdOK(p string) bool {
	if len(p) < 8 {
		return false
	}
	l, d := false, false
	for _, r := range p {
		switch {
		case r >= '0' && r <= '9':
			d = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			l = true
		}
	}
	return l && d
}

func (h *H) bizCheckUserIn(c *gin.Context, in bizUserIn) bool {
	sc := mw.Get(c)
	var o model.Org
	if h.DB.Limit(1).Find(&o, in.OrgID); o.ID == 0 || !strings.HasPrefix(o.Path, sc.RootPath) {
		resp.Fail(c, 400, "所属组织不存在或不在权限范围内")
		return false
	}
	var r model.Role
	if h.DB.Limit(1).Find(&r, in.RoleID); r.ID == 0 {
		resp.Fail(c, 400, "角色不存在")
		return false
	}
	return true
}

func (h *H) bizUserCreate(c *gin.Context) {
	var in bizUserIn
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Username) == "" || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "账号与姓名必填")
		return
	}
	if !bizPwdOK(in.Password) {
		resp.Fail(c, 400, "初始密码至少 8 位，需同时包含字母和数字")
		return
	}
	if !h.bizCheckUserIn(c, in) {
		return
	}
	var n int64
	h.DB.Model(&model.User{}).Where("username = ?", in.Username).Count(&n)
	if n > 0 {
		resp.Fail(c, 400, "账号已存在")
		return
	}
	pwHash, err := auth.HashErr(in.Password)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "密码加密失败")
		return
	}
	u := model.User{Username: strings.TrimSpace(in.Username), Name: strings.TrimSpace(in.Name), RoleID: in.RoleID, OrgID: in.OrgID}
	// 口令只存 bcrypt 哈希，与建用户同一事务
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&u).Error; err != nil {
			return err
		}
		return tx.Model(&u).Update("password", pwHash).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, gin.H{"id": u.ID})
}

func (h *H) bizUserUpdate(c *gin.Context) {
	var in bizUserIn
	c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	var u model.User
	if h.DB.Limit(1).Find(&u, c.Param("id")); u.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "用户不存在")
		return
	}
	var cur model.Org
	if h.DB.Limit(1).Find(&cur, u.OrgID); !strings.HasPrefix(cur.Path, sc.RootPath) {
		resp.Fail(c, http.StatusForbidden, "无权修改该用户")
		return
	}
	if in.RoleID == 0 {
		in.RoleID = u.RoleID
	}
	if in.OrgID == 0 {
		in.OrgID = u.OrgID
	}
	if !h.bizCheckUserIn(c, in) {
		return
	}
	if u.ID == sc.UserID && in.RoleID != u.RoleID {
		resp.Fail(c, http.StatusBadRequest, "不能修改自己的角色")
		return
	}
	upd := map[string]any{"role_id": in.RoleID, "org_id": in.OrgID}
	needBumpTV := in.RoleID != u.RoleID || in.OrgID != u.OrgID
	if n := strings.TrimSpace(in.Name); n != "" {
		upd["name"] = n
	}
	if in.Password != "" {
		if !bizPwdOK(in.Password) {
			resp.Fail(c, http.StatusBadRequest, "新密码至少 8 位，需同时包含字母和数字")
			return
		}
		pwHash, err := auth.HashErr(in.Password)
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "密码加密失败")
			return
		}
		upd["password"] = pwHash
		needBumpTV = true
	}
	if in.Disabled != nil && h.DB.Migrator().HasColumn(&model.User{}, "disabled") {
		var curRow struct {
			Disabled bool `gorm:"column:disabled"`
		}
		if h.DB.Model(&model.User{}).Select("disabled").Where("id = ?", u.ID).Take(&curRow).Error == nil {
			if curRow.Disabled != *in.Disabled {
				upd["disabled"] = *in.Disabled
				needBumpTV = true
			}
		} else {
			upd["disabled"] = *in.Disabled
			needBumpTV = true
		}
	}
	if needBumpTV && h.DB.Migrator().HasColumn(&model.User{}, "token_version") {
		upd["token_version"] = gorm.Expr("token_version + 1")
	}
	if err := h.DB.Model(&u).Updates(upd).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新用户失败")
		return
	}
	mw.InvalidateUserCache(u.ID)
	resp.OK(c, gin.H{"id": u.ID})
}

func (h *H) bizRoles(c *gin.Context) {
	var roles []model.Role
	h.DB.Order("id").Find(&roles)
	var ps []BizRolePerm
	h.DB.Find(&ps)
	pm := map[string]BizRolePerm{}
	for _, p := range ps {
		pm[p.RoleCode] = p
	}
	type cnt struct {
		RoleID uint
		N      int64
	}
	var cs []cnt
	h.DB.Model(&model.User{}).Select("role_id, count(*) as n").Group("role_id").Scan(&cs)
	cm := map[uint]int64{}
	for _, x := range cs {
		cm[x.RoleID] = x.N
	}
	out := []gin.H{}
	for _, r := range roles {
		p, ok := pm[r.Code]
		if !ok {
			d := bizDefaultPerms[r.Code]
			p = BizRolePerm{RoleCode: r.Code, Menus: strings.Join(d.menus, ","), Buttons: strings.Join(d.buttons, ","), DataScope: d.scope}
		}
		out = append(out, gin.H{"id": r.ID, "code": r.Code, "name": r.Name, "sysPerms": r.Perms, "users": cm[r.ID], "locked": r.Code == "admin",
			"menus": bizSplit(p.Menus), "buttons": bizSplit(p.Buttons), "dataScope": p.DataScope, "updater": p.Updater, "updatedAt": p.UpdatedAt})
	}
	resp.OK(c, gin.H{"list": out, "catalog": gin.H{"menus": bizMenus, "buttons": bizButtons, "scopes": bizScopes}})
}

func (h *H) bizRoleUpdate(c *gin.Context) {
	code := c.Param("code")
	if code == "admin" {
		resp.Fail(c, 400, "管理员角色固定拥有全部权限，不可修改")
		return
	}
	var r model.Role
	if h.DB.Where("code = ?", code).Limit(1).Find(&r); r.ID == 0 {
		resp.Fail(c, 404, "角色不存在")
		return
	}
	var in struct {
		Menus     []string `json:"menus"`
		Buttons   []string `json:"buttons"`
		DataScope string   `json:"dataScope"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	validM, validB := map[string]bool{}, map[string]bool{}
	for _, m := range bizMenus {
		validM[m.Code] = true
	}
	for _, b := range bizButtons {
		validB[b.Code] = true
	}
	var ms, bs []string
	for _, m := range in.Menus {
		if validM[m] {
			ms = append(ms, m)
		}
	}
	for _, b := range in.Buttons {
		if validB[b] {
			bs = append(bs, b)
		}
	}
	if in.DataScope != "self" {
		in.DataScope = "subtree"
	}
	var p BizRolePerm
	h.DB.Where("role_code = ?", code).Limit(1).Find(&p)
	p.RoleCode, p.Menus, p.Buttons, p.DataScope, p.Updater = code, strings.Join(ms, ","), strings.Join(bs, ","), in.DataScope, bizGet(c).User.Name
	if err := h.DB.Save(&p).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	mw.InvalidateRoleCache(code)
	resp.OK(c, p)
}

func (h *H) bizAuditList(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&BizAuditLog{}).Where("org_path LIKE ?", sc.RootPath+"%")
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("name LIKE ? OR username LIKE ? OR action LIKE ? OR path LIKE ?", lk, lk, lk, lk)
	}
	if m := c.Query("method"); m != "" {
		q = q.Where("method = ?", m)
	}
	switch c.Query("result") {
	case "ok":
		q = q.Where("status < ?", 400)
	case "fail":
		q = q.Where("status >= ?", 400)
	}
	if f := c.Query("from"); f != "" {
		if t, err := time.ParseInLocation("2006-01-02", f, bizLoc); err == nil {
			q = q.Where("ts >= ?", t)
		}
	}
	if f := c.Query("to"); f != "" {
		if t, err := time.ParseInLocation("2006-01-02", f, bizLoc); err == nil {
			q = q.Where("ts < ?", t.AddDate(0, 0, 1))
		}
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizAuditLog
	q.Order("ts desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	var fails int64
	h.DB.Model(&BizAuditLog{}).Where("org_path LIKE ? AND status >= ? AND ts >= ?", sc.RootPath+"%", 400, time.Now().AddDate(0, 0, -7)).Count(&fails)
	resp.OK(c, gin.H{"list": list, "total": total, "fail7d": fails})
}

// ---------------------------------------------------------------- 演示数据

func (h *H) bizSeedCommon() {
	db := h.DB
	// 角色权限：按角色 code 补齐缺失行（不覆盖人工调整）
	for code, d := range bizDefaultPerms {
		var n int64
		db.Model(&BizRolePerm{}).Where("role_code = ?", code).Count(&n)
		if n == 0 {
			db.Create(&BizRolePerm{RoleCode: code, Menus: strings.Join(d.menus, ","), Buttons: strings.Join(d.buttons, ","), DataScope: d.scope, Updater: "系统初始化"})
		}
	}
	if !h.DemoSeedEnabled() {
		return
	}
	var us []model.User
	db.Order("id").Find(&us)
	if len(us) == 0 {
		return
	}
	var orgs []model.Org
	db.Find(&orgs)
	om := map[uint]model.Org{}
	for _, o := range orgs {
		om[o.ID] = o
	}
	roleOf := map[uint]string{}
	var roles []model.Role
	db.Find(&roles)
	for _, r := range roles {
		roleOf[r.ID] = r.Code
	}
	r := rand.New(rand.NewSource(20261209))
	now := time.Now()

	var n int64
	db.Model(&BizMessage{}).Count(&n)
	if n == 0 {
		var msgs []BizMessage
		for _, u := range us {
			ps := h.bizPlantsUnder(om[u.OrgID].Path)
			if len(ps) == 0 {
				continue
			}
			pick := func() string { return ps[r.Intn(len(ps))].ShortName }
			tpl := []struct{ kind, title, content, link, sender string }{
				{"alarm", pick() + " 出水总磷接近限值", "在线仪表 TP 0.27 mg/L（限值 0.3），已持续 40 分钟，请关注除磷剂投加。", "/biz/work/alarms", "预警中心"},
				{"workorder", pick() + " 2# 鼓风机振动偏高工单待审核", "处理人已提交处理结果：更换进风过滤棉、紧固底座螺栓，振动降至 2.1 mm/s。", "/biz/order/workorders", "工单中心"},
				{"task", "今日周期任务已生成", "今日共生成化验采样、巡检、加药核查等周期任务，请按时完成。", "/biz/order/tasks", "任务中心"},
				{"approve", pick() + " PAC 采购申请待审批", "聚合氯化铝 30 t，金额约 7.2 万元，申请人：设备物资员。", "/biz/material/purchase", "采购管理"},
				{"report", pick() + " 昨日运行日报已提交", "处理水量、电耗、药耗已填报，请审核。", "/biz/report/daily", "运行填报"},
				{"system", "业务办理端上线通知", "PC 业务办理端已上线：化验录入、运行日报、巡检、工单、物资、考核等业务可在线办理。", "/biz/work", "系统管理员"},
				{"workorder", pick() + " 格栅机耙齿断裂工单已督办", "集团调度中心督办：请于今日 18:00 前完成处理并反馈。", "/biz/order/workorders", "集团调度中心"},
				{"alarm", pick() + " 生物池 DO 偏低", "2# 生物池好氧段 DO 0.8 mg/L，低于控制下限 1.5 mg/L。", "/biz/work/alarms", "预警中心"},
				{"task", pick() + " 有 2 项任务已超时", "“二沉池出水堰清洁”“加药间安全检查”已超过完成时限。", "/biz/order/tasks", "任务中心"},
				{"approve", pick() + " 化验试剂采购已审批通过", "区域审批通过，进入采购执行。", "/biz/material/purchase", "采购管理"},
				{"system", "密码安全提醒", "为保障账号安全，请定期修改登录密码，勿与他人共用账号。", "/biz/work/messages", "系统管理员"},
				{"report", pick() + " 化验数据出水 SS 超限", "化验录入出水 SS 12 mg/L，超过限值 10 mg/L，已自动生成预警。", "/biz/report/lab", "运行填报"},
			}
			for i, t := range tpl {
				at := now.Add(-time.Duration(i*5+r.Intn(5)) * time.Hour)
				m := BizMessage{UserID: u.ID, Kind: t.kind, Title: t.title, Content: t.content, Link: t.link, Sender: t.sender}
				m.CreatedAt, m.UpdatedAt = at, at
				if i >= 4 {
					ra := at.Add(time.Duration(10+r.Intn(50)) * time.Minute)
					m.ReadAt = &ra
				}
				msgs = append(msgs, m)
			}
		}
		db.CreateInBatches(msgs, 200)
	}

	db.Model(&BizAuditLog{}).Count(&n)
	if n == 0 {
		type act struct{ method, path, name, body string }
		acts := map[string][]act{
			"plant_mgr": {{"PUT", "/api/biz/report/lab", "化验录入保存", `{"plantId":1,"day":"…","values":{"cod_out":18.2,"nh3_out":0.41}}`},
				{"POST", "/api/biz/report/daily", "日报保存/提交", `{"plantId":1,"action":"submit"}`},
				{"POST", "/api/biz/order/workorders/1/action", "工单流转", `{"action":"approve","opinion":"处理到位，同意结案"}`},
				{"POST", "/api/biz/material/txns", "出入库登记", `{"materialId":1,"kind":"out","qty":2}`}},
			"group_mgr": {{"POST", "/api/biz/order/workorders/1/action", "工单流转", `{"action":"supervise","opinion":"请今日内完成"}`},
				{"POST", "/api/biz/material/purchases/1/approve", "采购审批", `{"pass":true,"opinion":"同意"}`},
				{"POST", "/api/biz/assess/scores", "月度考核评分", `{"month":"…","contractId":1}`}},
			"admin": {{"PUT", "/api/biz/system/roles/operator", "修改角色权限", `{"menus":["work","report"],"dataScope":"self"}`},
				{"PUT", "/api/biz/system/users/4", "修改用户", `{"name":"金湖厂厂长","password":"***"}`}},
		}
		var logs []BizAuditLog
		for i := 0; i < 60; i++ {
			u := us[r.Intn(len(us))]
			as := acts[roleOf[u.RoleID]]
			if len(as) == 0 {
				continue
			}
			a := as[r.Intn(len(as))]
			st := 200
			if r.Float64() < 0.08 {
				st = 403
			}
			o := om[u.OrgID]
			logs = append(logs, BizAuditLog{TS: now.Add(-time.Duration(r.Intn(7*24*60)) * time.Minute), UserID: u.ID, Username: u.Username, Name: u.Name,
				Role: roleOf[u.RoleID], OrgPath: o.Path, OrgName: o.Name, Method: a.method, Path: a.path, Action: a.name, Status: st,
				IP: fmt.Sprintf("10.20.%d.%d", 1+r.Intn(8), 10+r.Intn(200)), Body: a.body, Ms: int64(8 + r.Intn(120))})
		}
		db.CreateInBatches(logs, 200)
	}
}
