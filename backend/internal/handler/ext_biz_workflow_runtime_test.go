package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29b7TestSetup(t *testing.T) (*H, *gorm.DB) {
	t.Helper()
	dsn := "file:t29b7_" + strings.NewReplacer("/", "_", " ", "_").Replace(t.Name()) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	err = db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{},
		&model.WorkOrder{}, &model.Alarm{},
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{},
		&BizFormDef{}, &BizFlowDef{}, &BizReportTpl{},
		&BizWoLog{}, &BizTaskTemplate{}, &BizTask{},
		&BizDailyReport{}, &BizLabRecord{},
		&BizMaterial{}, &BizMaterialTxn{}, &BizSupplier{}, &BizPurchaseReq{}, &BizPurchaseItem{}, &BizPurchaseFlow{},
		&T29b7FlowRule{}, &T29b7FlowInstance{}, &T29b7FlowLog{}, &T29b7FormBinding{}, &T29b7FormSubmission{},
	)
	if err != nil {
		t.Fatal(err)
	}
	// 基础组织、厂站、角色、用户
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Name: "集团总部", Code: "GRP", Type: "group", Path: "/1/"},
		{Base: model.Base{ID: 2}, ParentID: 1, Name: "华东区域", Code: "REG1", Type: "region", Path: "/1/2/"},
		{Base: model.Base{ID: 3}, ParentID: 2, Name: "金湖污水厂", Code: "PLT1", Type: "plant", Path: "/1/2/3/"},
		{Base: model.Base{ID: 4}, ParentID: 1, Name: "其他区域", Code: "REG2", Type: "region", Path: "/1/4/"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 3, Name: "金湖污水厂", ShortName: "金湖厂", Process: "AAO_DEEP", Status: "running"})
	db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 4, Name: "外区水厂", ShortName: "外区厂", Process: "MBR", Status: "running"})
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员"})
	db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "group_mgr", Name: "集团/区域管理"})
	db.Create(&model.Role{Base: model.Base{ID: 3}, Code: "plant_mgr", Name: "厂长"})
	db.Create(&model.Role{Base: model.Base{ID: 4}, Code: "operator", Name: "运行班组"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", OrgID: 1, RoleID: 1})
	db.Create(&model.User{Base: model.Base{ID: 2}, Username: "jituan", Name: "集团主管", OrgID: 1, RoleID: 2})
	db.Create(&model.User{Base: model.Base{ID: 3}, Username: "quyu", Name: "区域主管", OrgID: 2, RoleID: 2})
	db.Create(&model.User{Base: model.Base{ID: 4}, Username: "jinhu", Name: "金湖厂长", OrgID: 3, RoleID: 3})
	db.Create(&model.User{Base: model.Base{ID: 5}, Username: "banzu", Name: "班组小张", OrgID: 3, RoleID: 4})

	h := &H{DB: db}
	h.bizSeedConfig()
	h.t29b7SeedOnce()
	return h, db
}

func t29b7Router(h *H, userID uint, roleCode string, orgID uint, orgType, rootPath string, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     roleCode,
			RootPath: rootPath,
			PlantIDs: plantIDs,
			Org:      model.Org{Base: model.Base{ID: orgID}, Type: orgType, Path: rootPath},
		})
		c.Next()
	})
	h.t29b7Register(api)
	return r
}

func t29b7DoReq(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestT29b7FlowNodeReorderAndCreate(t *testing.T) {
	h, _ := t29b7TestSetup(t)
	rGroup := t29b7Router(h, 2, "group_mgr", 1, "group", "/1/", []uint{1, 2})

	// 1. 允许增删与重排工单节点
	nodes := []T29b7FlowNode{
		{Key: "pending", Name: "调度派发", Role: "厂长", RoleCode: "plant_mgr", Hours: 1, Kind: "handle"},
		{Key: "safety_check", Name: "安全交底", Role: "班组长", RoleCode: "operator", Hours: 2, Kind: "approve"},
		{Key: "processing", Name: "现场处置", Role: "运行班组", RoleCode: "operator", Hours: 10, Kind: "handle"},
		{Key: "review", Name: "厂长验收", Role: "厂长", RoleCode: "plant_mgr", Hours: 3, Kind: "review"},
	}
	code, res := t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/flows/workorder", map[string]any{
		"name":  "工单流程（含安全交底）",
		"nodes": nodes,
	})
	if code != 200 {
		t.Fatalf("expected 200 saving reordered nodes, got %d: %v", code, res)
	}
	// 验证同步写回 BizFlowDef 与 bizFlowHours
	def := h.bizFlowDef("workorder")
	if len(def.Nodes) != 4 || def.Nodes[1].Key != "safety_check" {
		t.Fatalf("BizFlowDef not synced: %+v", def.Nodes)
	}
	if hrs := h.bizFlowHours("workorder", 2); hrs != 16 {
		t.Fatalf("expected total 16h for prio 2, got %v", hrs)
	}

	// 2. 支持新增自定义流程定义
	code, res = t29b7DoReq(t, rGroup, http.MethodPost, "/api/biz/config/wf/flows", map[string]any{
		"code":              "emergency_wo",
		"name":              "应急抢修流程",
		"biz":               "爆管应急流转",
		"purchaseThreshold": 10000,
		"nodes": []T29b7FlowNode{
			{Key: "dispatch", Name: "应急出动", Role: "值班长", RoleCode: "plant_mgr", Hours: 0.5},
			{Key: "close", Name: "总结销号", Role: "区域", RoleCode: "region", Hours: 12},
		},
	})
	if code != 200 {
		t.Fatalf("expected 200 creating flow, got %d: %v", code, res)
	}

	// 3. 节点校验：重复 key 应拦截
	code, _ = t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/flows/workorder", map[string]any{
		"nodes": []T29b7FlowNode{
			{Key: "dup", Name: "A", Hours: 1},
			{Key: "dup", Name: "B", Hours: 2},
		},
	})
	if code != 400 {
		t.Fatalf("expected 400 on duplicate key, got %d", code)
	}
}

func TestT29b7PurchaseDynamicThresholdAndSimulation(t *testing.T) {
	h, db := t29b7TestSetup(t)
	rGroup := t29b7Router(h, 2, "group_mgr", 1, "group", "/1/", []uint{1})
	rRegion := t29b7Router(h, 3, "group_mgr", 2, "region", "/1/2/", []uint{1})

	// 修改采购阈值为 20000（取代写死 50000）
	code, _ := t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/flows/purchase", map[string]any{
		"purchaseThreshold": 20000,
		"nodes": []T29b7FlowNode{
			{Key: "pending_region", Name: "区域审批", Role: "区域负责人", RoleCode: "region", Hours: 12, Kind: "approve"},
			{Key: "pending_group", Name: "集团复核", Role: "集团负责人", RoleCode: "group", Hours: 24, Condition: "amount >= threshold", Kind: "approve"},
		},
	})
	if code != 200 {
		t.Fatalf("update purchase rule failed: %d", code)
	}

	// 模拟试算 15000 vs 25000
	_, simLow := t29b7DoReq(t, rGroup, http.MethodPost, "/api/biz/config/wf/flows/purchase/simulate", map[string]any{"amount": 15000})
	simLowData := simLow["data"].(map[string]any)
	if len(simLowData["activeNodes"].([]any)) != 1 {
		t.Fatalf("expected 1 active node for 15000 < 20000, got %v", simLowData)
	}
	_, simHigh := t29b7DoReq(t, rGroup, http.MethodPost, "/api/biz/config/wf/flows/purchase/simulate", map[string]any{"amount": 25000})
	simHighData := simHigh["data"].(map[string]any)
	if len(simHighData["activeNodes"].([]any)) != 2 {
		t.Fatalf("expected 2 active nodes for 25000 >= 20000, got %v", simHighData)
	}

	// 真实采购单 A (25000)：区域审批后进入集团复核
	pHigh := BizPurchaseReq{Code: "PR-HIGH", Title: "高额加药泵", PlantID: 1, OrgPath: "/1/2/3/", Applicant: "金湖厂长", ApplicantID: 4, Amount: 25000, Status: "pending_region"}
	db.Create(&pHigh)

	code, _ = t29b7DoReq(t, rRegion, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "purchase", "bizId": pHigh.ID, "action": "pass", "opinion": "区域同意",
	})
	if code != 200 {
		t.Fatalf("region approve failed: %d", code)
	}
	var refreshed BizPurchaseReq
	db.First(&refreshed, pHigh.ID)
	if refreshed.Status != "pending_group" {
		t.Fatalf("expected pending_group after region pass (25000 >= 20000), got %s", refreshed.Status)
	}

	// 区域越权审批集团节点应 403
	code, _ = t29b7DoReq(t, rRegion, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "purchase", "bizId": pHigh.ID, "action": "pass", "opinion": "越权通过",
	})
	if code != 403 {
		t.Fatalf("expected 403 when region tries group node, got %d", code)
	}

	// 集团审批通过后进入 approved
	code, _ = t29b7DoReq(t, rGroup, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "purchase", "bizId": pHigh.ID, "action": "pass", "opinion": "集团批准",
	})
	if code != 200 {
		t.Fatalf("group approve failed: %d", code)
	}
	db.First(&refreshed, pHigh.ID)
	if refreshed.Status != "approved" {
		t.Fatalf("expected approved, got %s", refreshed.Status)
	}

	// 真实采购单 B (15000)：跳过集团复核，区域一次批准
	pLow := BizPurchaseReq{Code: "PR-LOW", Title: "常规试剂", PlantID: 1, OrgPath: "/1/2/3/", Applicant: "金湖厂长", ApplicantID: 4, Amount: 15000, Status: "pending_region"}
	db.Create(&pLow)
	code, _ = t29b7DoReq(t, rRegion, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "purchase", "bizId": pLow.ID, "action": "pass", "opinion": "同意",
	})
	if code != 200 {
		t.Fatalf("region approve low failed: %d", code)
	}
	db.First(&refreshed, pLow.ID)
	if refreshed.Status != "approved" {
		t.Fatalf("expected approved directly for 15000 < 20000, got %s", refreshed.Status)
	}
}

func TestT29b7WorkOrderAndFormBindingRuntime(t *testing.T) {
	h, db := t29b7TestSetup(t)
	rGroup := t29b7Router(h, 2, "group_mgr", 1, "group", "/1/", []uint{1})
	rPlant := t29b7Router(h, 4, "plant_mgr", 3, "plant", "/1/2/3/", []uint{1})
	rOp := t29b7Router(h, 5, "operator", 3, "plant", "/1/2/3/", []uint{1})

	// 1. 绑定 defect 表单到 workorder
	var defectForm BizFormDef
	db.Where("code = ?", "defect").First(&defectForm)
	code, _ := t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/bindings", map[string]any{
		"bizType": "workorder", "formId": defectForm.ID, "enabled": true,
	})
	if code != 200 {
		t.Fatalf("binding defect form failed: %d", code)
	}

	// 验证运行班组（无 config 菜单）可调用 /api/biz/wf/schema 读取表单
	code, schemaRes := t29b7DoReq(t, rOp, http.MethodGet, "/api/biz/wf/schema?bizType=workorder", nil)
	if code != 200 || schemaRes["data"].(map[string]any)["form"] == nil {
		t.Fatalf("operator should read runtime schema, got %d: %v", code, schemaRes)
	}

	// 2. 配置工单 4 节点（含自定义安全确认节点）
	t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/flows/workorder", map[string]any{
		"nodes": []T29b7FlowNode{
			{Key: "pending", Name: "派发接单", Role: "班组", RoleCode: "operator", Hours: 2, Kind: "handle"},
			{Key: "safety_check", Name: "安全许可", Role: "厂长", RoleCode: "plant_mgr", Hours: 4, Kind: "approve"},
			{Key: "processing", Name: "现场抢修", Role: "班组", RoleCode: "operator", Hours: 8, Kind: "handle"},
			{Key: "review", Name: "结案验收", Role: "厂长", RoleCode: "plant_mgr", Hours: 2, Kind: "review"},
		},
	})

	// 3. 缺必填扩展字段建单应被拦截 (400)
	code, badWo := t29b7DoReq(t, rOp, http.MethodPost, "/api/biz/wf/workorders", map[string]any{
		"plantId": 1, "type": "维修", "title": "水泵轴承异响", "priority": 2,
		"formValues": map[string]any{"equip": "1# 提升泵"},
	})
	if code != 400 {
		t.Fatalf("expected 400 when required dynamic form field missing, got %d: %v", code, badWo)
	}

	// 4. 完整扩展字段建单成功并固化流程实例与提交快照
	code, woRes := t29b7DoReq(t, rOp, http.MethodPost, "/api/biz/wf/workorders", map[string]any{
		"plantId": 1, "type": "维修", "title": "水泵轴承异响", "priority": 2,
		"formValues": map[string]any{
			"equip": "1# 提升泵", "level": "紧急", "found": "2026-12-16", "desc": "轴承温度偏高",
		},
	})
	if code != 200 {
		t.Fatalf("expected 200 creating workorder with form, got %d: %v", code, woRes)
	}
	woID := uint(woRes["data"].(map[string]any)["workorder"].(map[string]any)["id"].(float64))

	// 验证表单提交数据可查
	code, subRes := t29b7DoReq(t, rPlant, http.MethodGet, "/api/biz/wf/submissions?bizType=workorder&bizId="+t29b7Itoa(woID), nil)
	if code != 200 || subRes["data"].(map[string]any)["values"].(map[string]any)["equip"] != "1# 提升泵" {
		t.Fatalf("submission mismatch: %v", subRes)
	}

	// 5. 推进工单 4 个节点：接单(op) -> 安全许可(plant) -> 抢修提交(op) -> 结案验收(plant)
	for _, step := range []struct {
		r    *gin.Engine
		want string
	}{
		{rOp, "safety_check"},
		{rPlant, "processing"},
		{rOp, "review"},
		{rPlant, "done"},
	} {
		code, adv := t29b7DoReq(t, step.r, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
			"bizType": "workorder", "bizId": woID, "action": "pass", "opinion": "确认通过",
		})
		if code != 200 {
			t.Fatalf("advance to %s failed (%d): %v", step.want, code, adv)
		}
		gotKey := adv["data"].(map[string]any)["instance"].(map[string]any)["currentKey"]
		if gotKey != step.want {
			t.Fatalf("expected currentKey=%s, got %v", step.want, gotKey)
		}
	}

	var wo model.WorkOrder
	db.First(&wo, woID)
	if wo.Status != "done" {
		t.Fatalf("expected workorder status done, got %s", wo.Status)
	}

	// 验证审计日志已记录
	var auditCnt int64
	db.Model(&BizAuditLog{}).Where("path LIKE ?", "/api/biz/wf/%").Count(&auditCnt)
	if auditCnt == 0 {
		t.Fatalf("expected audit logs for /api/biz/wf/* writes")
	}
}

func TestT29b7TaskAndDailyFlowDriven(t *testing.T) {
	h, db := t29b7TestSetup(t)
	rGroup := t29b7Router(h, 2, "group_mgr", 1, "group", "/1/", []uint{1})
	rPlant := t29b7Router(h, 4, "plant_mgr", 3, "plant", "/1/2/3/", []uint{1})
	rOp := t29b7Router(h, 5, "operator", 3, "plant", "/1/2/3/", []uint{1})

	// 配置 task 流程增加班长/厂长复核节点，并绑定动态表单
	t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/flows/task", map[string]any{
		"nodes": []T29b7FlowNode{
			{Key: "todo", Name: "现场执行", Role: "运行班组", RoleCode: "operator", Hours: 12, Kind: "handle"},
			{Key: "verify", Name: "厂长验收", Role: "厂长", RoleCode: "plant_mgr", Hours: 8, Kind: "approve"},
		},
	})
	var inspectForm BizFormDef
	db.Where("code = ?", "inspect").First(&inspectForm)
	t29b7DoReq(t, rGroup, http.MethodPut, "/api/biz/config/wf/bindings", map[string]any{
		"bizType": "task", "formId": inspectForm.ID, "enabled": true,
	})

	task := BizTask{TemplateID: 1, PlantID: 1, Period: "2026-12-16", Title: "加药间巡检", Kind: "巡检", DueAt: time.Now().Add(4 * time.Hour), Status: "todo"}
	db.Create(&task)

	// 班组完成任务 + 提交动态回执 -> 进入 verify（厂长验收）节点，任务状态尚未结案
	code, doneRes := t29b7DoReq(t, rOp, http.MethodPost, "/api/biz/wf/tasks/"+t29b7Itoa(task.ID)+"/done", map[string]any{
		"result": "设备运行正常",
		"formValues": map[string]any{
			"shift": "白班", "route": "加药间", "result": "正常",
		},
	})
	if code != 200 {
		t.Fatalf("task done failed (%d): %v", code, doneRes)
	}
	var tRow BizTask
	db.First(&tRow, task.ID)
	if tRow.Status != "todo" {
		t.Fatalf("expected task remain todo until verify node approved, got %s", tRow.Status)
	}

	// 厂长通过 verify 节点 -> 任务正式 done
	code, _ = t29b7DoReq(t, rPlant, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "task", "bizId": task.ID, "action": "pass", "opinion": "验收通过",
	})
	if code != 200 {
		t.Fatalf("task verify failed: %d", code)
	}
	db.First(&tRow, task.ID)
	if tRow.Status != "done" {
		t.Fatalf("expected task done after verify node, got %s", tRow.Status)
	}

	// 日报流程驱动测试
	daily := BizDailyReport{PlantID: 1, Day: "2026-12-16", Inflow: 12000, Power: 4500, Status: "submitted", Submitter: "班组小张", SubmitterID: 5}
	db.Create(&daily)
	code, _ = t29b7DoReq(t, rPlant, http.MethodPost, "/api/biz/wf/instances/advance", map[string]any{
		"bizType": "daily", "bizId": daily.ID, "action": "pass", "opinion": "日报复核无误",
	})
	if code != 200 {
		t.Fatalf("daily approve via workflow failed: %d", code)
	}
	var dRow BizDailyReport
	db.First(&dRow, daily.ID)
	if dRow.Status != "approved" {
		t.Fatalf("expected daily approved, got %s", dRow.Status)
	}
}

func TestT29b7PlantScopeIsolation(t *testing.T) {
	h, db := t29b7TestSetup(t)
	rOther := t29b7Router(h, 4, "plant_mgr", 4, "region", "/1/4/", []uint{2})

	wo := model.WorkOrder{Code: "WO-P1", PlantID: 1, OrgPath: "/1/2/3/", Title: "金湖厂工单", Status: "pending", Priority: 2}
	db.Create(&wo)

	// 无权厂站（PlantID=1 不在 [2] 中）应返回 403
	code, _ := t29b7DoReq(t, rOther, http.MethodGet, "/api/biz/wf/instances?bizType=workorder&bizId="+t29b7Itoa(wo.ID), nil)
	if code != 403 {
		t.Fatalf("expected 403 for cross-plant access, got %d", code)
	}
}

func t29b7Itoa(v uint) string {
	return strconv.FormatUint(uint64(v), 10)
}
