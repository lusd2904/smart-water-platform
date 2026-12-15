package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29b1TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:t29b1_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.Role{},
		&model.User{},
		&model.MetricDef{},
		&model.Alarm{},
		&BizRolePerm{},
		&BizAuditLog{},
		&DrFloodLaunch{},
		&AIAgentReport{},
		&aiReportTemplate{},
		&AIGenPage{},
		&SwMigration{},
	); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "PLT1", Name: "一厂", Type: "plant"},
		{Base: model.Base{ID: 3}, ParentID: 1, Path: "/1/3/", Code: "PLT2", Name: "二厂", Type: "plant"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "一厂", ShortName: "一厂"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "二厂", ShortName: "二厂"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"},
		{Base: model.Base{ID: 2}, Code: "group_mgr", Name: "集团管理", Perms: "nav.*,report.save"},
		{Base: model.Base{ID: 3}, Code: "plant_mgr", Name: "厂长", Perms: "nav.*,report.save"},
		{Base: model.Base{ID: 4}, Code: "operator", Name: "运行班组", Perms: "nav.wwtp"},
	}
	if err := db.Create(&roles).Error; err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "grp", Name: "集团主管", RoleID: 2, OrgID: 1},
		{Base: model.Base{ID: 3}, Username: "pm1", Name: "一厂厂长", RoleID: 3, OrgID: 2},
		{Base: model.Base{ID: 4}, Username: "pm2", Name: "二厂厂长", RoleID: 3, OrgID: 3},
		{Base: model.Base{ID: 5}, Username: "op1", Name: "一厂班组", RoleID: 4, OrgID: 2},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MetricDef{Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

type t29b1TestHarness struct {
	h      *H
	router *gin.Engine
	scope  *mw.Scope
}

func t29b1NewHarness(t *testing.T, db *gorm.DB) *t29b1TestHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	th := &t29b1TestHarness{h: &H{DB: db}, router: gin.New()}
	a := th.router.Group("/api", func(c *gin.Context) {
		if th.scope != nil {
			c.Set("sw.scope", th.scope)
		}
		c.Next()
	})
	th.h.t29b1Register(a)
	return th
}

func t29b1LastAudit(t *testing.T, db *gorm.DB) BizAuditLog {
	t.Helper()
	var audit BizAuditLog
	if err := db.Order("id desc").First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	return audit
}

func (th *t29b1TestHarness) do(method, path string, body any, sc *mw.Scope) *httptest.ResponseRecorder {
	th.scope = sc
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	th.router.ServeHTTP(w, req)
	return w
}

func TestT29b1FloodLaunchAuditAndPerms(t *testing.T) {
	db := t29b1TestDB(t)
	th := t29b1NewHarness(t, db)

	if err := db.Create([]DrFloodLaunch{
		{Batch: "YA-P1", PlantID: 1, Level: 2, Reason: "一厂暴雨预警", Issuer: "一厂厂长", Status: "draft"},
		{Batch: "YA-P2", PlantID: 2, Level: 2, Reason: "二厂暴雨预警", Issuer: "二厂厂长", Status: "draft"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	opScope := &mw.Scope{UserID: 5, Role: "operator", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}
	pm1Scope := &mw.Scope{UserID: 3, Role: "plant_mgr", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}

	// 1. operator 列表仅见本厂站启动单
	w := th.do(http.MethodGet, "/api/biz/safety/flood/launches", nil, opScope)
	if w.Code != http.StatusOK {
		t.Fatalf("GET flood launches status=%d body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data []struct {
			Batch string `json:"batch"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data) != 1 || listResp.Data[0].Batch != "YA-P1" {
		t.Fatalf("expected only YA-P1, got %+v", listResp.Data)
	}

	// 2. operator 无 safety.flood.edit 按钮权限，返回 403 且记入 biz_audit_logs
	w = th.do(http.MethodPost, "/api/biz/safety/flood/launches/YA-P1/status", map[string]string{"status": "confirmed"}, opScope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("operator update expected 403, got %d: %s", w.Code, w.Body.String())
	}
	audit := t29b1LastAudit(t, db)
	if audit.Status != http.StatusForbidden || audit.Action != "防汛启动单办理" {
		t.Fatalf("unexpected audit log for 403: %+v", audit)
	}

	// 3. pm1 不能越权操作二厂启动单（404 + 审计留痕）
	w = th.do(http.MethodPost, "/api/biz/safety/flood/launches/YA-P2/status", map[string]string{"status": "confirmed"}, pm1Scope)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-plant flood update expected 404, got %d: %s", w.Code, w.Body.String())
	}
	audit = t29b1LastAudit(t, db)
	if audit.Status != http.StatusNotFound || audit.Action != "防汛启动单办理" {
		t.Fatalf("unexpected audit log for cross-plant 404: %+v", audit)
	}

	// 4. pm1 合法确认本厂启动单（200 + 审计留痕 + 状态变更）
	w = th.do(http.MethodPost, "/api/biz/safety/flood/launches/YA-P1/status", map[string]string{"status": "confirmed"}, pm1Scope)
	if w.Code != http.StatusOK {
		t.Fatalf("pm1 flood update expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var updated DrFloodLaunch
	db.Where("batch = ?", "YA-P1").First(&updated)
	if updated.Status != "confirmed" {
		t.Fatalf("expected confirmed, got %q", updated.Status)
	}
	audit = t29b1LastAudit(t, db)
	if audit.Status != http.StatusOK || audit.UserID != 3 || audit.Action != "防汛启动单办理" {
		t.Fatalf("unexpected audit log for 200: %+v", audit)
	}
}

func TestT29b1AgentSignAuditAndPerms(t *testing.T) {
	db := t29b1TestDB(t)
	th := t29b1NewHarness(t, db)

	if err := db.Create([]model.Alarm{
		{Base: model.Base{ID: 11}, PlantID: 1, OrgPath: "/1/2/", Level: 1, Category: "水质", Source: "ai", Title: "一厂总氮偏高", Status: "open"},
		{Base: model.Base{ID: 12}, PlantID: 2, OrgPath: "/1/3/", Level: 1, Category: "水质", Source: "ai", Title: "二厂总氮偏高", Status: "open"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 显式撤回 operator 的 work.alarm 权限以测试按钮守卫与审计
	if err := db.Create(&BizRolePerm{RoleCode: "operator", Menus: "work", Buttons: "order.handle", DataScope: "self"}).Error; err != nil {
		t.Fatal(err)
	}
	opScope := &mw.Scope{UserID: 5, Role: "operator", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}
	pm1Scope := &mw.Scope{UserID: 3, Role: "plant_mgr", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}

	body := map[string]any{"agent": "水质研判智能体", "conclusion": "建议增投碳源", "confidence": 0.9, "opinion": "同意", "verdict": "agree"}

	// 1. 无 work.alarm 权限时返回 403 且写入审计日志
	w := th.do(http.MethodPost, "/api/biz/work/agent/alarms/11/sign", body, opScope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("sign without work.alarm expected 403, got %d: %s", w.Code, w.Body.String())
	}
	audit := t29b1LastAudit(t, db)
	if audit.Status != http.StatusForbidden || audit.Action != "AI 研判报告复核签发" {
		t.Fatalf("unexpected audit log: %+v", audit)
	}

	// 2. 跨厂站签发返回 404 且写入审计日志
	w = th.do(http.MethodPost, "/api/biz/work/agent/alarms/12/sign", body, pm1Scope)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-plant sign expected 404, got %d: %s", w.Code, w.Body.String())
	}
	audit = t29b1LastAudit(t, db)
	if audit.Status != http.StatusNotFound {
		t.Fatalf("unexpected audit log for 404: %+v", audit)
	}

	// 3. 合法签发返回 200，告警转 ack，生成签发记录与审计日志
	w = th.do(http.MethodPost, "/api/biz/work/agent/alarms/11/sign", body, pm1Scope)
	if w.Code != http.StatusOK {
		t.Fatalf("valid sign expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var al model.Alarm
	db.First(&al, 11)
	if al.Status != "ack" {
		t.Fatalf("expected alarm status ack, got %q", al.Status)
	}
	var repCnt int64
	db.Model(&AIAgentReport{}).Where("alarm_id = ?", 11).Count(&repCnt)
	if repCnt != 1 {
		t.Fatalf("expected 1 agent report, got %d", repCnt)
	}
	audit = t29b1LastAudit(t, db)
	if audit.Status != http.StatusOK || audit.Action != "AI 研判报告复核签发" {
		t.Fatalf("unexpected audit log for 200: %+v", audit)
	}

	// 4. 签发历史查询按 PlantIDs 隔离
	if err := db.Create(&AIAgentReport{AlarmID: 12, PlantID: 2, Verdict: "agree", Reviewer: "二厂厂长"}).Error; err != nil {
		t.Fatal(err)
	}
	w = th.do(http.MethodGet, "/api/biz/work/agent/reports", nil, pm1Scope)
	if w.Code != http.StatusOK {
		t.Fatalf("GET agent reports status=%d", w.Code)
	}
	var repResp struct {
		Data []AIAgentReport `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &repResp); err != nil {
		t.Fatal(err)
	}
	if len(repResp.Data) != 1 || repResp.Data[0].PlantID != 1 {
		t.Fatalf("agent reports leaked across plants: %+v", repResp.Data)
	}
}

func TestT29b1AIReportIsolationAndConfigAudit(t *testing.T) {
	db := t29b1TestDB(t)
	th := t29b1NewHarness(t, db)

	if err := db.Create([]aiReportTemplate{
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 1}, Name: "预置模板", DSL: `{"metrics":["cod_out"]}`, Creator: t29b1PresetCreator}},
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 2}, Name: "一厂专属", DSL: `{"metrics":["cod_out"],"plantIds":[1]}`, Creator: "一厂厂长"}, CreatorID: 3, OrgID: 2},
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 3}, Name: "二厂专属", DSL: `{"metrics":["cod_out"],"plantIds":[2]}`, Creator: "二厂厂长"}, CreatorID: 4, OrgID: 3},
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 4}, Name: "全厂联合", DSL: `{"metrics":["cod_out"],"plantIds":[1,2]}`, Creator: "集团主管"}, CreatorID: 2, OrgID: 1},
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 5}, Name: "二厂无plantId", DSL: `{"metrics":["cod_out"]}`, Creator: "二厂厂长"}, CreatorID: 4, OrgID: 3},
		{ReportTemplate: model.ReportTemplate{Base: model.Base{ID: 6}, Name: "旧接口二厂", DSL: `{"metrics":["cod_out"]}`, Creator: "二厂厂长"}},
	}).Error; err != nil {
		t.Fatal(err)
	}

	grpScope := &mw.Scope{UserID: 2, Role: "group_mgr", RootPath: "/1/", Org: model.Org{Base: model.Base{ID: 1}, Path: "/1/", Type: "group"}, PlantIDs: []uint{1, 2}}
	pm1Scope := &mw.Scope{UserID: 3, Role: "plant_mgr", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}
	opScope := &mw.Scope{UserID: 5, Role: "operator", RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}, PlantIDs: []uint{1}}

	// 1. 一厂厂长仅见预置 + 一厂专属，不泄露二厂/全厂联合/旧二厂模板
	w := th.do(http.MethodGet, "/api/biz/config/ai/reports", nil, pm1Scope)
	if w.Code != http.StatusOK {
		t.Fatalf("GET ai reports pm1 status=%d body=%s", w.Code, w.Body.String())
	}
	var rList struct {
		Data []aiReportTemplate `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rList); err != nil {
		t.Fatal(err)
	}
	if len(rList.Data) != 2 {
		t.Fatalf("pm1 expected 2 visible reports, got %d: %+v", len(rList.Data), rList.Data)
	}
	gotNames := map[string]bool{}
	for _, item := range rList.Data {
		gotNames[item.Name] = true
	}
	if !gotNames["预置模板"] || !gotNames["一厂专属"] {
		t.Fatalf("unexpected visible reports for pm1: %+v", rList.Data)
	}

	// 2. 一厂厂长越权执行二厂模板被拒 403 且写入审计日志
	w = th.do(http.MethodPost, "/api/biz/config/ai/reports/3/exec", nil, pm1Scope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant report exec expected 403, got %d: %s", w.Code, w.Body.String())
	}
	audit := t29b1LastAudit(t, db)
	if audit.Status != http.StatusForbidden || audit.Action != "运行 AI 报表模板" {
		t.Fatalf("unexpected audit log for report exec 403: %+v", audit)
	}

	// 3. operator 无 config 菜单权限，读写均 403 且写操作记审计
	w = th.do(http.MethodGet, "/api/biz/config/ai/reports", nil, opScope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("operator GET ai reports expected 403, got %d", w.Code)
	}
	w = th.do(http.MethodPost, "/api/biz/config/ai/pages", map[string]any{"name": "x"}, opScope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("operator POST ai pages expected 403, got %d", w.Code)
	}
	audit = t29b1LastAudit(t, db)
	if audit.Status != http.StatusForbidden || audit.Action != "保存 AI 生成页面" {
		t.Fatalf("unexpected audit log for operator 403: %+v", audit)
	}

	// 4. plant_mgr 无 config.edit 按钮权限，不能删改报表与页面
	w = th.do(http.MethodPost, "/api/biz/config/ai/reports/2/delete", nil, pm1Scope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("pm1 delete report expected 403, got %d", w.Code)
	}

	// 5. group_mgr 具备 config.edit：可保存报表、保存/修改/删除页面，且全量记入 biz_audit_logs
	w = th.do(http.MethodPost, "/api/biz/config/ai/reports", map[string]any{
		"name": "集团新报表", "prompt": "COD", "dsl": `{"metrics":["cod_out"],"plantIds":[1,2]}`,
	}, grpScope)
	if w.Code != http.StatusOK {
		t.Fatalf("group_mgr save report expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var savedRep struct {
		Data aiReportTemplate `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &savedRep); err != nil {
		t.Fatal(err)
	}
	if savedRep.Data.OrgID != 1 || savedRep.Data.CreatorID != 2 {
		t.Fatalf("saved report missing ownership: %+v", savedRep.Data)
	}

	spec := `{"title":"集团看板","cols":2,"rows":2,"components":[{"id":"c1","type":"line","x":0,"y":0,"w":2,"h":1,"title":"出水COD","dsl":{"metrics":["cod_out"],"plantIds":[1,2],"groupBy":"time","granularity":"day","timeRange":{"preset":"last_7d"}}}]}`
	w = th.do(http.MethodPost, "/api/biz/config/ai/pages", map[string]any{
		"name": "集团看板", "prompt": "做一个看板", "spec": spec,
	}, grpScope)
	if w.Code != http.StatusOK {
		t.Fatalf("group_mgr save page expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var savedPage struct {
		Data AIGenPage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &savedPage); err != nil {
		t.Fatal(err)
	}
	pageID := strconv.FormatUint(uint64(savedPage.Data.ID), 10)

	w = th.do(http.MethodPut, "/api/biz/config/ai/pages/"+pageID, map[string]any{"name": "集团看板V2"}, grpScope)
	if w.Code != http.StatusOK {
		t.Fatalf("group_mgr update page expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var updatedPage AIGenPage
	db.First(&updatedPage, savedPage.Data.ID)
	if updatedPage.Name != "集团看板V2" {
		t.Fatalf("expected updated name 集团看板V2, got %q", updatedPage.Name)
	}

	// pm1 无 config.edit 且非创建人，修改/删除失败
	w = th.do(http.MethodPost, "/api/biz/config/ai/pages/"+pageID+"/delete", nil, pm1Scope)
	if w.Code != http.StatusForbidden {
		t.Fatalf("pm1 delete page expected 403, got %d", w.Code)
	}

	// group_mgr 删除自己保存的页面和报表
	w = th.do(http.MethodDelete, "/api/biz/config/ai/pages/"+pageID, nil, grpScope)
	if w.Code != http.StatusOK {
		t.Fatalf("group_mgr delete page expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w = th.do(http.MethodDelete, "/api/biz/config/ai/reports/"+strconv.FormatUint(uint64(savedRep.Data.ID), 10), nil, grpScope)
	if w.Code != http.StatusOK {
		t.Fatalf("group_mgr delete report expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var logCnt int64
	db.Model(&BizAuditLog{}).Where("user_id = ? AND status = 200", 2).Count(&logCnt)
	if logCnt != 5 {
		t.Fatalf("expected 5 successful audit logs for group_mgr, got %d", logCnt)
	}
}
