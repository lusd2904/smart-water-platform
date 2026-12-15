package handler

// T29 主线程统一登记：D3 调度方案编制/审批、D1 调度规则版本维护的按钮权限码。
// 做法同 ext_biz_emergency_loop.go（B6）与 ext_biz_audit_fix.go（FLU）：
// 在 init 里追加到 bizButtons 与 bizDefaultPerms，不改 ext_biz.go；
// 已有 biz_role_perms 行通过一次性迁移 t29main_dispatch_btns_v1 补上默认矩阵中的新码。
//
// 登记后的鉴权口径：
//   - order.plan.edit    调度方案新建/编辑/升版/提交/归档（group_mgr、plant_mgr）
//   - order.plan.approve 调度方案会签/审批/启用（group_mgr、plant_mgr）
//   - config.dispatch.edit 调度规则版本维护，仅集团层级（group_mgr）；D1 仍同时认 config.edit
// 仅持有 order.dispatch.edit（调度指令下达）的自定义角色不再能编制或审批方案。

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t29mainBtnDispatchRuleEdit = "config.dispatch.edit"
	t29mainMigrateKey          = "t29main_dispatch_btns_v1"
)

var t29mainBtnDefs = []bizBtnDef{
	{Code: t29d3BtnPlanEdit, Name: "调度方案编制/升版/提交/归档", Menu: "order", Level: ""},
	{Code: t29d3BtnPlanApprove, Name: "调度方案会签/审批/启用", Menu: "order", Level: ""},
	{Code: t29mainBtnDispatchRuleEdit, Name: "调度规则版本维护", Menu: "config", Level: "group"},
}

var t29mainBtnGrants = map[string][]string{
	"group_mgr": {t29d3BtnPlanEdit, t29d3BtnPlanApprove, t29mainBtnDispatchRuleEdit},
	"plant_mgr": {t29d3BtnPlanEdit, t29d3BtnPlanApprove},
}

func init() {
	t29mainRegisterBtnDefs()
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29mainMigrateBtns()
	})
}

func t29mainRegisterBtnDefs() {
	have := map[string]bool{}
	for _, b := range bizButtons {
		have[b.Code] = true
	}
	for _, b := range t29mainBtnDefs {
		if !have[b.Code] {
			bizButtons = append(bizButtons, b)
			have[b.Code] = true
		}
	}
	for role, add := range t29mainBtnGrants {
		d, ok := bizDefaultPerms[role]
		if !ok {
			continue
		}
		set := make(map[string]bool, len(d.buttons))
		for _, x := range d.buttons {
			set[x] = true
		}
		next := append([]string{}, d.buttons...)
		for _, x := range add {
			if !set[x] {
				next = append(next, x)
				set[x] = true
			}
		}
		d.buttons = next
		bizDefaultPerms[role] = d
	}
}

func (h *H) t29mainMigrateBtns() {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&BizRolePerm{}) {
		return
	}
	codes := make([]string, 0, len(t29mainBtnDefs))
	for _, b := range t29mainBtnDefs {
		codes = append(codes, b.Code)
	}
	if ok, err := h.migrateOnce(t29mainMigrateKey, func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, codes)
	}); err != nil {
		fmt.Println("t29main migrate btns:", err)
	} else if ok {
		fmt.Println("t29main migrate: order.plan.edit/order.plan.approve/config.dispatch.edit applied")
	}
}
