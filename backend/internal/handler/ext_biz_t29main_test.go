package handler

import (
	"net/http"
	"strings"
	"testing"
)

func t29mainCountBtn(code string) int {
	n := 0
	for _, b := range bizButtons {
		if b.Code == code {
			n++
		}
	}
	return n
}

func t29mainHasDefault(role, code string) bool {
	for _, x := range bizDefaultPerms[role].buttons {
		if x == code {
			return true
		}
	}
	return false
}

func TestT29mainButtonsRegisteredOnceWithDefaults(t *testing.T) {
	t29mainRegisterBtnDefs() // 重复调用不得产生重复登记
	for _, code := range []string{t29d3BtnPlanEdit, t29d3BtnPlanApprove, t29mainBtnDispatchRuleEdit} {
		if got := t29mainCountBtn(code); got != 1 {
			t.Fatalf("按钮 %s 应恰好登记 1 次，实际 %d", code, got)
		}
		if !t29d3BtnRegistered(code) {
			t.Fatalf("按钮 %s 未登记", code)
		}
	}
	for _, c := range []struct {
		role, code string
		want       bool
	}{
		{"group_mgr", t29d3BtnPlanEdit, true},
		{"group_mgr", t29d3BtnPlanApprove, true},
		{"group_mgr", t29mainBtnDispatchRuleEdit, true},
		{"plant_mgr", t29d3BtnPlanEdit, true},
		{"plant_mgr", t29d3BtnPlanApprove, true},
		{"plant_mgr", t29mainBtnDispatchRuleEdit, false},
		{"operator", t29d3BtnPlanEdit, false},
		{"operator", t29d3BtnPlanApprove, false},
		{"operator", t29mainBtnDispatchRuleEdit, false},
	} {
		if got := t29mainHasDefault(c.role, c.code); got != c.want {
			t.Fatalf("默认矩阵 %s 持有 %s 应为 %v，实际 %v", c.role, c.code, c.want, got)
		}
	}
	for i, b := range bizButtons {
		if b.Code == t29mainBtnDispatchRuleEdit && bizButtons[i].Level != "group" {
			t.Fatalf("config.dispatch.edit 应仅集团层级可用，实际 Level=%q", bizButtons[i].Level)
		}
	}
}

func TestT29mainPlanApproveSeparatedFromDispatchIssue(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	if err := db.AutoMigrate(&BizAuditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]BizRolePerm{
		{RoleCode: "dispatcher", Menus: "order", Buttons: "order.dispatch.edit,order.dispatch.exec", DataScope: "subtree"},
		{RoleCode: "planner", Menus: "order", Buttons: t29d3BtnPlanEdit, DataScope: "subtree"},
		{RoleCode: "approver", Menus: "order", Buttons: t29d3BtnPlanApprove, DataScope: "subtree"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	const missing = "/api/biz/order/dispatch/plans/999999"
	createBody := map[string]any{"plantId": 1, "name": "权限分离校验"}
	approveBody := map[string]any{"decision": "approve"}

	// 仅有调度指令下达/执行权限：不能编制、审批、启用方案
	rD := t29d3NewRouter(h, "dispatcher", 2, []uint{1})
	for _, c := range []struct {
		path string
		body any
	}{
		{"/api/biz/order/dispatch/plans", createBody},
		{missing + "/approve", approveBody},
		{missing + "/countersign", map[string]any{}},
		{missing + "/activate", map[string]any{}},
	} {
		if w := t29d3DoReq(rD, http.MethodPost, c.path, c.body); w.Code != http.StatusForbidden {
			t.Fatalf("仅持下达权限的角色调用 %s 应 403，实际 %d body=%s", c.path, w.Code, w.Body.String())
		}
	}

	// 编制人不能审批；审批人不能编制
	rP := t29d3NewRouter(h, "planner", 2, []uint{1})
	if w := t29d3DoReq(rP, http.MethodPost, missing+"/approve", approveBody); w.Code != http.StatusForbidden {
		t.Fatalf("编制角色审批应 403，实际 %d", w.Code)
	}
	if w := t29d3DoReq(rP, http.MethodPost, "/api/biz/order/dispatch/plans", createBody); w.Code == http.StatusForbidden {
		t.Fatalf("编制角色新建方案不应被按钮权限拦截，body=%s", w.Body.String())
	}
	rA := t29d3NewRouter(h, "approver", 2, []uint{1})
	if w := t29d3DoReq(rA, http.MethodPost, "/api/biz/order/dispatch/plans", createBody); w.Code != http.StatusForbidden {
		t.Fatalf("审批角色新建方案应 403，实际 %d", w.Code)
	}
	if w := t29d3DoReq(rA, http.MethodPost, missing+"/approve", approveBody); w.Code != http.StatusNotFound {
		t.Fatalf("审批角色应通过按钮校验并因方案不存在返回 404，实际 %d body=%s", w.Code, w.Body.String())
	}

	// admin 与未配置行的 plant_mgr（走默认矩阵）均可审批
	for _, role := range []string{"admin", "plant_mgr"} {
		r := t29d3NewRouter(h, role, 1, []uint{1})
		if w := t29d3DoReq(r, http.MethodPost, missing+"/approve", approveBody); w.Code != http.StatusNotFound {
			t.Fatalf("%s 审批应通过按钮校验并返回 404，实际 %d body=%s", role, w.Code, w.Body.String())
		}
	}

	// 写操作进入审计日志（含被拒绝的审批）
	var logs []BizAuditLog
	if err := db.Where("path = ? AND role = ?", missing+"/approve", "dispatcher").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Action != "调度方案审批" || logs[0].Status != http.StatusForbidden {
		t.Fatalf("被拒绝的审批应留 1 条审计，动作=调度方案审批、状态 403，实际 %+v", logs)
	}
	var gets int64
	t29d3DoReq(rA, http.MethodGet, "/api/biz/order/dispatch/plans", nil)
	db.Model(&BizAuditLog{}).Where("method = ?", http.MethodGet).Count(&gets)
	if gets != 0 {
		t.Fatalf("只读查询不应写审计，实际 %d 条", gets)
	}
}

func TestT29mainMigrateAppendsDefaultsOnce(t *testing.T) {
	db := t29d3TestDB(t)
	if err := db.AutoMigrate(&SwMigration{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]BizRolePerm{
		{RoleCode: "admin", Menus: "order", Buttons: "*"},
		{RoleCode: "group_mgr", Menus: "order,config", Buttons: "config.edit"},
		{RoleCode: "plant_mgr", Menus: "order", Buttons: "order.dispatch.edit"},
		{RoleCode: "operator", Menus: "order", Buttons: "order.dispatch.exec"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	h.t29mainMigrateBtns()
	h.t29mainMigrateBtns() // 第二次应被 migrateOnce 跳过
	get := func(role string) string {
		var p BizRolePerm
		if err := db.Where("role_code = ?", role).First(&p).Error; err != nil {
			t.Fatal(err)
		}
		return p.Buttons
	}
	count := func(s, code string) int {
		n := 0
		for _, x := range strings.Split(s, ",") {
			if strings.TrimSpace(x) == code {
				n++
			}
		}
		return n
	}
	if got := get("admin"); got != "*" {
		t.Fatalf("admin 行应保持 *，实际 %q", got)
	}
	g := get("group_mgr")
	for _, code := range []string{"config.edit", t29d3BtnPlanEdit, t29d3BtnPlanApprove, t29mainBtnDispatchRuleEdit} {
		if count(g, code) != 1 {
			t.Fatalf("group_mgr 应恰好持有 1 个 %s，实际 %q", code, g)
		}
	}
	p := get("plant_mgr")
	if count(p, t29d3BtnPlanEdit) != 1 || count(p, t29d3BtnPlanApprove) != 1 || count(p, "order.dispatch.edit") != 1 {
		t.Fatalf("plant_mgr 应补上方案编制与审批且不重复，实际 %q", p)
	}
	if count(p, t29mainBtnDispatchRuleEdit) != 0 {
		t.Fatalf("plant_mgr 不应获得调度规则维护，实际 %q", p)
	}
	if got := get("operator"); got != "order.dispatch.exec" {
		t.Fatalf("operator 行不应被追加，实际 %q", got)
	}
}
