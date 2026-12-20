package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t47TestSeq atomic.Int64

func t47OpenTestDB(t *testing.T) (*gorm.DB, *H) {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t47TestSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开 SQLite 内存库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层数据库连接失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&SwMigration{},
		&BizRolePerm{},
		&BizAuditLog{},
		&BizMessage{},
		&BizPurchaseReq{},
		&BizDailyReport{},
		&BizTask{},
		&BizWoLog{},
		&BizPurchaseFlow{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("初始化基础表失败: %v", err)
	}
	return db, &H{DB: db}
}

func t47SeedBase(t *testing.T, db *gorm.DB, h *H) (model.Org, model.Org) {
	t.Helper()
	groupOrg := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"}
	plant1Org := model.Org{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "P1", Name: "金湖水厂组织", Type: "plant"}
	if err := db.Create(&groupOrg).Error; err != nil {
		t.Fatalf("创建集团组织失败: %v", err)
	}
	if err := db.Create(&plant1Org).Error; err != nil {
		t.Fatalf("创建厂站组织失败: %v", err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "金湖水质净化厂", ShortName: "金湖厂"}).Error; err != nil {
		t.Fatalf("创建厂站失败: %v", err)
	}
	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员"},
		{Base: model.Base{ID: 2}, Code: "group_mgr", Name: "集团管理"},
		{Base: model.Base{ID: 3}, Code: "plant_mgr", Name: "厂长"},
		{Base: model.Base{ID: 4}, Code: "operator", Name: "运行班组"},
	}
	for _, r := range roles {
		db.Create(&r)
	}
	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Name: "管理员", OrgID: 1, RoleID: 1},
		{Base: model.Base{ID: 2}, Username: "jituan", Name: "集团领导", OrgID: 1, RoleID: 2},
		{Base: model.Base{ID: 3}, Username: "jinhu", Name: "金湖厂长", OrgID: 2, RoleID: 3},
		{Base: model.Base{ID: 4}, Username: "banzu", Name: "运行班组", OrgID: 2, RoleID: 4},
	}
	for _, u := range users {
		db.Create(&u)
	}
	h.bizSeedCommon()
	return groupOrg, plant1Org
}

func t47NewRouter(h *H, userID uint, role string, org model.Org, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: org.Path,
			Org:      org,
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	api := r.Group("/api")
	h.bizRegister(api)
	h.registerT41Lims(api)
	h.registerT41HseOps(api)
	h.registerT41SludgeChem(api)
	h.registerT41DrainageOps(api)
	h.registerT41HydroOps(api)
	h.registerT41SupplyOps(api)
	h.registerT41GroupCore(api)
	h.registerT42CisOps(api)
	h.registerT42EamOps(api)
	h.registerT42FieldOps(api)
	h.registerT42PipeGis(api)
	h.registerT43IotGateway(api)
	h.registerT43DataGov(api)
	h.registerT43AiCollab(api)
	h.registerT44AssessRural(api)
	h.registerT44UnifiedHub(api)
	h.registerT45EnvPermit(api)
	h.registerT45CarbonOps(api)
	h.registerT45MobileOps(api)
	h.registerT45SafetyDoc(api)
	return r
}

func t47DoReq(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body == "" {
		rd = bytes.NewReader(nil)
	} else {
		rd = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t47Decode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("预期 HTTP 200，实际=%d body=%s", w.Code, w.Body.String())
	}
	var wrap struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wrap); err != nil {
		t.Fatalf("JSON 解析失败: %v body=%s", err, w.Body.String())
	}
	if wrap.Code != 0 {
		t.Fatalf("业务返回错误 code=%d msg=%s", wrap.Code, wrap.Msg)
	}
	if dst != nil && len(wrap.Data) > 0 {
		if err := json.Unmarshal(wrap.Data, dst); err != nil {
			t.Fatalf("data 解析失败: %v raw=%s", err, string(wrap.Data))
		}
	}
}

// TestT47OperatorMenuAndApproveRBAC 验证运行班组访问无权菜单与审批/签发写接口均被 403 拦截，且 overview 按权限裁剪。
func TestT47OperatorMenuAndApproveRBAC(t *testing.T) {
	db, h := t47OpenTestDB(t)
	groupOrg, plant1Org := t47SeedBase(t, db, h)

	rOp := t47NewRouter(h, 4, "operator", plant1Org, []uint{1})
	rPlant := t47NewRouter(h, 3, "plant_mgr", plant1Org, []uint{1})
	rGroup := t47NewRouter(h, 2, "group_mgr", groupOrg, []uint{1})
	rAdmin := t47NewRouter(h, 1, "admin", groupOrg, []uint{1})

	// 1. operator 访问无权菜单模块全部 403
	forbiddenPaths := []string{
		"/api/biz/t41-group/projects",
		"/api/biz/t41-group/settlements",
		"/api/biz/t41-drainage/cctv",
		"/api/biz/t42-cis/accounts",
		"/api/biz/t42-pipe-gis/profiles",
		"/api/biz/t43-iot/overview",
		"/api/biz/t43-data/quality/runs",
		"/api/biz/t43-ai/overview",
		"/api/biz/t44-assess/deductions",
		"/api/biz/t45-carbon/overview",
		"/api/biz/t45-carbon/inventories",
		"/api/biz/t45-safety-doc/handovers",
		"/api/biz/t45-safety-doc/tech-docs",
	}
	for _, p := range forbiddenPaths {
		w := t47DoReq(rOp, http.MethodGet, p, "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("operator 访问 %s 预期 403，实际=%d body=%s", p, w.Code, w.Body.String())
		}
	}

	// 2. operator 访问授权模块中的审批/签发/发证/销号写接口全部 403
	forbiddenWrites := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/biz/t41-hse/permits/1/approve", `{}`},
		{http.MethodPost, "/api/biz/t41-hse/permits/1/close", `{}`},
		{http.MethodPost, "/api/biz/t41-lims/worksheets/1/review", `{}`},
		{http.MethodPost, "/api/biz/t41-lims/worksheets/1/publish", `{}`},
		{http.MethodPost, "/api/biz/t45-safety-doc/trainings", `{"plantId":1,"personName":"张三"}`},
		{http.MethodPost, "/api/biz/t45-safety-doc/trainings/1/score", `{"score":90}`},
		{http.MethodPost, "/api/biz/t45-safety-doc/sos-events/1/close", `{"result":"已处置"}`},
		{http.MethodPost, "/api/biz/t41-sludge-chem/sludge-manifests/1/diff-approve", `{}`},
		{http.MethodPost, "/api/biz/t41-hydro/dispatches", `{"reservoirId":1}`},
		{http.MethodPost, "/api/biz/t42-eam/locks/1/unlock", `{}`},
		{http.MethodPost, "/api/biz/t42-field/reviews/generate", `{}`},
		{http.MethodPost, "/api/biz/t45-env/online-marks/1/review", `{}`},
		{http.MethodPost, "/api/biz/t45-env/exec-reports/1/archive", `{}`},
		{http.MethodPost, "/api/biz/t45-env/inspections/1/close", `{}`},
	}
	for _, tc := range forbiddenWrites {
		w := t47DoReq(rOp, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("operator 执行 %s %s 预期 403，实际=%d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. operator 访问 t45-safety-doc/overview（有 safety，无 archive）：200 且不得包含 docs/handover 段
	var opOverview map[string]any
	t47Decode(t, t47DoReq(rOp, http.MethodGet, "/api/biz/t45-safety-doc/overview", ""), &opOverview)
	if _, hasDocs := opOverview["docs"]; hasDocs {
		t.Fatalf("operator 不应看到 overview.docs 段: %+v", opOverview)
	}
	if _, hasHandover := opOverview["handover"]; hasHandover {
		t.Fatalf("operator 不应看到 overview.handover 段: %+v", opOverview)
	}
	if charts, ok := opOverview["charts"].(map[string]any); ok {
		if _, hasDocChart := charts["docsByCategory"]; hasDocChart {
			t.Fatalf("operator 不应看到 charts.docsByCategory: %+v", charts)
		}
	}

	// 4. operator 访问移动端外勤（work 菜单）保持 200
	if w := t47DoReq(rOp, http.MethodGet, "/api/biz/t45-mobile/summary", ""); w.Code != http.StatusOK {
		t.Fatalf("operator 访问移动端工作台预期 200，实际=%d body=%s", w.Code, w.Body.String())
	}

	// 5. plant_mgr / group_mgr / admin 访问各自授权模块读/写正常 200
	for name, rr := range map[string]*gin.Engine{"plant_mgr": rPlant, "group_mgr": rGroup, "admin": rAdmin} {
		for _, p := range []string{
			"/api/biz/t41-group/projects",
			"/api/biz/t41-group/settlements",
			"/api/biz/t41-drainage/cctv",
			"/api/biz/t42-cis/accounts",
			"/api/biz/t42-pipe-gis/profiles",
			"/api/biz/t43-iot/overview",
			"/api/biz/t43-data/quality/runs",
			"/api/biz/t43-ai/overview",
			"/api/biz/t44-assess/deductions",
			"/api/biz/t45-carbon/overview",
			"/api/biz/t45-env/overview",
			"/api/biz/t45-safety-doc/handovers",
		} {
			if w := t47DoReq(rr, http.MethodGet, p, ""); w.Code != http.StatusOK {
				t.Fatalf("%s 访问 %s 预期 200，实际=%d body=%s", name, p, w.Code, w.Body.String())
			}
		}
		var ov map[string]any
		t47Decode(t, t47DoReq(rr, http.MethodGet, "/api/biz/t45-safety-doc/overview", ""), &ov)
		if _, ok := ov["docs"]; !ok {
			t.Fatalf("%s 访问 safety-doc overview 应包含 docs 段", name)
		}
		if _, ok := ov["handover"]; !ok {
			t.Fatalf("%s 访问 safety-doc overview 应包含 handover 段", name)
		}
	}

	// 写操作正向验证：plant_mgr 新建工程（project.edit）、group_mgr/admin 新建技术文档草稿
	if w := t47DoReq(rPlant, http.MethodPost, "/api/biz/t41-group/projects", `{"plantId":1,"projCode":"PRJ-T47-01","projName":"T47测试工程","projType":"智慧水务","budgetWan":100,"progressPct":20}`); w.Code != http.StatusOK {
		t.Fatalf("plant_mgr 新建涉水工程预期 200，实际=%d body=%s", w.Code, w.Body.String())
	}
	if w := t47DoReq(rGroup, http.MethodPost, "/api/biz/t45-safety-doc/trainings", `{"plantId":1,"topic":"T47有限空间培训","category":"有限空间","trainDate":"2026-12-20","traineeName":"李四"}`); w.Code != http.StatusOK {
		t.Fatalf("group_mgr 新建安全培训预期 200，实际=%d body=%s", w.Code, w.Body.String())
	}
	if w := t47DoReq(rAdmin, http.MethodPost, "/api/biz/t41-lims/samples", `{"plantId":1,"barcode":"SMP-T47-01","pointName":"出水总排口"}`); w.Code != http.StatusOK {
		t.Fatalf("admin 新建 LIMS 样本预期 200，实际=%d body=%s", w.Code, w.Body.String())
	}
}

// TestT47MigrateButtonsIdempotentAndNoOperatorGrant 验证 bizMigrateT47Buttons() 幂等且绝不给 operator 追加新按钮。
func TestT47MigrateButtonsIdempotentAndNoOperatorGrant(t *testing.T) {
	db, h := t47OpenTestDB(t)
	// 模拟老库：三个角色均缺失 T47 新按钮码
	db.Create(&BizRolePerm{RoleCode: "group_mgr", Menus: "work,report,project,finance", Buttons: "order.create,assess.score", DataScope: "subtree"})
	db.Create(&BizRolePerm{RoleCode: "plant_mgr", Menus: "work,report,project,finance", Buttons: "report.lab.edit", DataScope: "subtree"})
	db.Create(&BizRolePerm{RoleCode: "operator", Menus: "work,report,order", Buttons: "report.lab.edit,order.handle", DataScope: "self"})

	// 首次迁移应生效
	applied, err := h.bizMigrateT47Buttons()
	if err != nil || !applied {
		t.Fatalf("首次执行 bizMigrateT47Buttons 预期 applied=true err=nil，实际 applied=%v err=%v", applied, err)
	}
	check := func(role string, want, forbid []string) {
		var p BizRolePerm
		db.Where("role_code = ?", role).First(&p)
		set := map[string]bool{}
		for _, bt := range bizSplit(p.Buttons) {
			set[bt] = true
		}
		for _, w := range want {
			if !set[w] {
				t.Fatalf("角色 %s 迁移后应包含按钮 %s，实际=%s", role, w, p.Buttons)
			}
		}
		for _, f := range forbid {
			if set[f] {
				t.Fatalf("角色 %s 迁移后严禁包含按钮 %s，实际=%s", role, f, p.Buttons)
			}
		}
	}
	check("group_mgr", []string{"project.edit", "finance.edit", "finance.approve", "report.env.approve"}, nil)
	check("plant_mgr", []string{"project.edit", "finance.edit", "report.env.approve"}, []string{"finance.approve"})
	check("operator", nil, []string{"project.edit", "finance.edit", "finance.approve", "report.env.approve"})

	// 人工移除后再次执行应幂等不重复追加
	db.Model(&BizRolePerm{}).Where("role_code = ?", "plant_mgr").Update("buttons", "report.lab.edit")
	applied2, err2 := h.bizMigrateT47Buttons()
	if err2 != nil || applied2 {
		t.Fatalf("二次执行 bizMigrateT47Buttons 预期 applied=false err=nil，实际 applied=%v err=%v", applied2, err2)
	}
	check("plant_mgr", nil, []string{"project.edit", "finance.edit", "report.env.approve"})
}

// TestT47WorkHomeAndHubDomainCountsMatchAndLinksHaveID 验证工作台与指挥中心一本账相等且专业待办均含 id=。
func TestT47WorkHomeAndHubDomainCountsMatchAndLinksHaveID(t *testing.T) {
	db, h := t47OpenTestDB(t)
	groupOrg, _ := t47SeedBase(t, db, h)
	now := time.Now()
	// 补齐 T41-T45 专业待办表
	t44HubTestSeedAllTenCategories(t, db, now)
	if err := db.AutoMigrate(&T45FenceSosEvent{}, &T45FireFacility{}, &T45EnvOnlineMark{}, &T45EnvInspection{}); err != nil {
		t.Fatalf("迁移 T45 表失败: %v", err)
	}
	// 覆盖基础待办：预警、工单、采购、日报、周期任务
	db.Create(&model.Alarm{PlantID: 1, Category: "水质预警", Level: 1, Title: "出水TP偏高", Status: "open"})
	db.Create(&model.WorkOrder{Code: "WO-T47-1", PlantID: 1, Type: "维修", Title: "水泵异响", Status: "pending", Priority: 1})
	db.Create(&BizPurchaseReq{Code: "PR-T47-1", PlantID: 1, Title: "PAC 采购申请", Applicant: "设备员", Amount: 12000, Status: "pending_region"})
	db.Create(&BizDailyReport{PlantID: 1, Day: now.Format("2006-01-02"), Submitter: "运行班组", Status: "submitted"})
	db.Create(&BizTask{PlantID: 1, Title: "每日余氯核查", Kind: "化验", DueAt: now.Add(-time.Hour), Status: "todo"})
	// 补齐 T45 待办
	db.Create(&T45FenceSosEvent{EventCode: "SOS-T47-1", PlantID: 1, EventType: "sos_help", ZoneName: "沼气区", PersonName: "王巡检", TriggeredAt: now, Status: "open"})
	db.Create(&T45FireFacility{FacCode: "FIRE-T47-1", PlantID: 1, Name: "干粉灭火器", Location: "加药间", Status: "overdue"})
	db.Create(&T45EnvOnlineMark{MarkCode: "MK-T47-1", PlantID: 1, PointName: "总排口", MetricCode: "cod_out", MarkType: "fault", NeedsDualReview: true, Status: "pending"})
	db.Create(&T45EnvInspection{InspectCode: "INSP-T47-1", PlantID: 1, SourceOrg: "环保局", Severity: "major", IssueDesc: "保温整改", Status: "open"})

	r := t47NewRouter(h, 1, "admin", groupOrg, []uint{1})

	var workResp struct {
		Todo         []bizWorkItem    `json:"todo"`
		DomainCounts map[string]int64 `json:"domainCounts"`
	}
	var hubResp struct {
		Items        []t44HubItem     `json:"items"`
		DomainCounts map[string]int64 `json:"domainCounts"`
		Counts       map[string]int64 `json:"counts"`
	}
	t47Decode(t, t47DoReq(r, http.MethodGet, "/api/biz/work/home", ""), &workResp)
	t47Decode(t, t47DoReq(r, http.MethodGet, "/api/biz/t44-hub/summary", ""), &hubResp)

	var workTotal, hubTotal int64
	for _, k := range t44HubDomainOrder {
		wv, hv := workResp.DomainCounts[k], hubResp.DomainCounts[k]
		if wv != hv {
			t.Fatalf("域 %s 计数不一致：work/home=%d t44-hub/summary=%d", k, wv, hv)
		}
		workTotal += wv
		hubTotal += hv
	}
	if workTotal == 0 || workTotal != hubTotal || hubTotal != hubResp.Counts["allTotal"] {
		t.Fatalf("domainCounts 总计异常：work=%d hub=%d hub.allTotal=%d", workTotal, hubTotal, hubResp.Counts["allTotal"])
	}

	// 验证所有专业待办与基础待办链接均含 id=（运行日报使用 plantId+day 定位除外）
	for _, it := range hubResp.Items {
		if it.Kind == "daily" {
			continue
		}
		wantToken := fmt.Sprintf("id=%d", it.ID)
		if !strings.Contains(it.Link, wantToken) {
			t.Fatalf("待办项 %s#%d 链接缺少 %s：%s", it.Kind, it.ID, wantToken, it.Link)
		}
	}
}
