package aiagentops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), atomic.AddUint64(&testDBSeq, 1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedProfile(t *testing.T, db *gorm.DB, plantID uint, code string, limit int) AgentProfile {
	t.Helper()
	p := AgentProfile{
		PlantID:         plantID,
		AgentCode:       code,
		AgentName:       "水务智能体-" + code,
		DomainRole:      RoleSupplyDispatch,
		DailyTokenLimit: limit,
	}
	if err := CreateProfile(db, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func seedGrant(t *testing.T, db *gorm.DB, plantID, agentID uint, grantNo, toolCode, risk, proposer string, proposerID uint) AgentToolGrant {
	t.Helper()
	g := AgentToolGrant{
		PlantID:        plantID,
		AgentID:        agentID,
		ToolCode:       toolCode,
		GrantNo:        grantNo,
		ToolName:       "工具-" + toolCode,
		RiskLevel:      risk,
		Proposer:       proposer,
		ProposerUserID: proposerID,
	}
	if err := CreateToolGrant(db, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func newTestRouter(db *gorm.DB, scope *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t82-ai-agent", func(c *gin.Context) {
		if scope != nil {
			c.Set("sw.scope", scope)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func TestScopeIsolationAndEmptyScope(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 10}, Username: "op1", Name: "操作员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	p1 := seedProfile(t, db, 1, "P1-AG-1", 10000)
	p2 := seedProfile(t, db, 2, "P2-AG-1", 10000)
	g1 := seedGrant(t, db, 1, p1.ID, "G-P1-1", "read_flow", RiskReadOnly, "申请人甲", 10)
	g2 := seedGrant(t, db, 2, p2.ID, "G-P2-1", "read_flow", RiskReadOnly, "申请人乙", 11)
	if _, err := ApproveToolGrant(db, g1.ID, []uint{1}, "审批人丙", 12, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveToolGrant(db, g2.ID, []uint{2}, "审批人丁", 13, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 1. 非 admin 空范围（nil 与 []uint{}）：GET 返回空集，带 plantId 查询与所有写入严格返回 403
	for idx, emptyScope := range []*mw.Scope{
		{UserID: 10, Role: "operator", PlantIDs: nil},
		{UserID: 10, Role: "operator", PlantIDs: []uint{}},
	} {
		r := newTestRouter(db, emptyScope)
		for _, path := range []string{"/profiles", "/tool-grants", "/invokes", "/incidents"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-ai-agent"+path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("case %d GET %s expected 200, got %d: %s", idx, path, w.Code, w.Body.String())
			}
			var out struct {
				Data struct {
					List []json.RawMessage `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if len(out.Data.List) != 0 {
				t.Fatalf("case %d GET %s expected 0 rows, got %d", idx, path, len(out.Data.List))
			}

			w = httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-ai-agent"+path+"?plantId=1", nil))
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d GET %s?plantId=1 expected 403, got %d", idx, path, w.Code)
			}
		}

		writeChecks := []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/profiles", `{"plantId":1,"agentCode":"NP-1","agentName":"无权助手","domainRole":"供水调度助手","dailyTokenLimit":1000}`},
			{http.MethodPost, "/tool-grants", fmt.Sprintf(`{"plantId":1,"agentId":%d,"toolCode":"t1","grantNo":"GN-NP","toolName":"无权工具","riskLevel":"只读查询"}`, p1.ID)},
			{http.MethodPut, fmt.Sprintf("/tool-grants/%d/approve", g1.ID), `{}`},
			{http.MethodPut, fmt.Sprintf("/tool-grants/%d/revoke", g1.ID), `{}`},
			{http.MethodPost, "/invokes", fmt.Sprintf(`{"plantId":1,"agentId":%d,"grantId":%d,"invokeNo":"INV-NP","tokenCost":10,"promptSummary":"无权调用"}`, p1.ID, g1.ID)},
			{http.MethodPost, "/incidents", fmt.Sprintf(`{"plantId":1,"agentId":%d,"incidentNo":"INC-NP","attackType":"提示词注入","evidence":"无权上报"}`, p1.ID)},
			{http.MethodPut, "/incidents/1/unfreeze", `{"fixSummary":"无权解封"}`},
		}
		for _, wc := range writeChecks {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(wc.method, "/api/biz/t82-ai-agent"+wc.path, bytes.NewBufferString(wc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d %s %s expected 403, got %d: %s", idx, wc.method, wc.path, w.Code, w.Body.String())
			}
		}
	}

	// 2. 缺失 scope -> 403
	rNoScope := newTestRouter(db, nil)
	w := httptest.NewRecorder()
	rNoScope.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-ai-agent/profiles", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("nil scope GET expected 403, got %d", w.Code)
	}

	// 3. 厂站 1 操作员仅可见厂站 1；跨厂关联 AgentID / GrantID 均拦截
	r1 := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: []uint{1}})
	w = httptest.NewRecorder()
	r1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-ai-agent/profiles", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET profiles expected 200, got %d", w.Code)
	}
	var listResp struct {
		Data struct {
			List []AgentProfile `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].PlantID != 1 {
		t.Fatalf("expected only plant 1 profile, got %+v", listResp.Data.List)
	}

	// 跨厂关联厂站 2 AgentID 创建工具授权 -> 拦截
	if err := CreateToolGrant(db, &AgentToolGrant{
		PlantID: 1, AgentID: p2.ID, ToolCode: "xplant_tool", GrantNo: "G-XP-1",
		ToolName: "跨厂工具", RiskLevel: RiskReadOnly, Proposer: "操作员甲", ProposerUserID: 10,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant agentId in CreateToolGrant must fail with ErrRecordNotFound, got %v", err)
	}

	// 跨厂关联厂站 2 GrantID 执行调用 -> 拦截
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: p1.ID, GrantID: g2.ID, InvokeNo: "INV-XP-1",
		TokenCost: 100, PromptSummary: "跨厂调用", Operator: "操作员甲", OperatorUserID: 10,
	}, time.Now().UTC()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant grantId in CreateInvoke must fail with ErrRecordNotFound, got %v", err)
	}

	// 跨厂审批厂站 2 工具授权 -> 拦截
	if _, err := ApproveToolGrant(db, g2.ID, []uint{1}, "操作员甲", 10, time.Now().UTC()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant ApproveToolGrant must fail with ErrRecordNotFound, got %v", err)
	}
}

func TestConcurrentInvokeTokenDeductionNoOverdraw(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	ag := seedProfile(t, db, 1, "AG-CONC-1", 500)
	gr := seedGrant(t, db, 1, ag.ID, "G-CONC-1", "query_scada", RiskReadOnly, "申请人甲", 101)
	if _, err := ApproveToolGrant(db, gr.ID, []uint{1}, "审批人乙", 102, now); err != nil {
		t.Fatal(err)
	}

	// 10 个并发协程各扣 100 Token（总余额 500）：严格仅 5 次成功、5 次拒绝，剩余令牌必为 0 且永不为负
	const workers = 10
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	failCount := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			inv := AgentInvokeAudit{
				PlantID:        1,
				AgentID:        ag.ID,
				GrantID:        gr.ID,
				InvokeNo:       fmt.Sprintf("INV-CONC-%02d", idx),
				TokenCost:      100,
				PromptSummary:  fmt.Sprintf("并发调度查询任务 #%d", idx),
				Operator:       "调度员甲",
				OperatorUserID: 101,
			}
			_, err := CreateInvoke(db, &inv, now)
			mu.Lock()
			if err == nil {
				okCount++
			} else {
				failCount++
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if okCount != 5 || failCount != 5 {
		t.Fatalf("expected 5 successes and 5 failures under concurrency, got ok=%d fail=%d", okCount, failCount)
	}

	var got AgentProfile
	if err := db.First(&got, ag.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.RemainingTokens != 0 {
		t.Fatalf("expected remaining_tokens == 0 without overdraw/negative, got %d", got.RemainingTokens)
	}

	var auditCnt int64
	if err := db.Model(&AgentInvokeAudit{}).Where("agent_id = ?", ag.ID).Count(&auditCnt).Error; err != nil {
		t.Fatal(err)
	}
	if auditCnt != 5 {
		t.Fatalf("expected 5 audit rows, got %d", auditCnt)
	}
}

func TestToolGrantDualSignRevokeAndInvokeGates(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	if err := db.Create(&model.User{Base: model.Base{ID: 201}, Username: "alice", Name: "Alice"}).Error; err != nil {
		t.Fatal(err)
	}
	ag1 := seedProfile(t, db, 1, "AG-GATE-1", 5000)
	ag2 := seedProfile(t, db, 1, "AG-GATE-2", 5000)

	// 1. 创建工具授权；同 (plant_id, agent_id, tool_code) 重复申请经 HTTP 返回 409
	gr1 := seedGrant(t, db, 1, ag1.ID, "G-GATE-1", "dispatch_valve", RiskHighWrite, "Alice", 201)
	r := newTestRouter(db, &mw.Scope{UserID: 201, Role: "operator", PlantIDs: []uint{1}})
	w := httptest.NewRecorder()
	dupBody := fmt.Sprintf(`{"plantId":1,"agentId":%d,"toolCode":"dispatch_valve","grantNo":"G-GATE-DUP","toolName":"重复阀门控制","riskLevel":"高危控写"}`, ag1.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-ai-agent/tool-grants", bytes.NewBufferString(dupBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate (plant_id, agent_id, tool_code) expected 409, got %d: %s", w.Code, w.Body.String())
	}

	// 2. 待双签工具硬拦截调用
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag1.ID, GrantID: gr1.ID, InvokeNo: "INV-PEND-1",
		TokenCost: 50, PromptSummary: "尝试调用待双签工具", Operator: "Alice", OperatorUserID: 201,
	}, now); err == nil {
		t.Fatal("pending tool grant must be hard-blocked on invoke")
	}

	// 3. 异人双签校验：阻断 ApproverUserID == 0、同 UserID、同名大小写与空白
	if _, err := ApproveToolGrant(db, gr1.ID, []uint{1}, "Bob", 0, now); err == nil {
		t.Fatal("approver with UserID==0 must be rejected")
	}
	if _, err := ApproveToolGrant(db, gr1.ID, []uint{1}, "其他名字", 201, now); err == nil {
		t.Fatal("approver with same ProposerUserID must be rejected")
	}
	if _, err := ApproveToolGrant(db, gr1.ID, []uint{1}, "  aLiCe ", 299, now); err == nil {
		t.Fatal("approver with same Proposer name (trim+EqualFold) must be rejected")
	}

	// 4. 异人并发审批：仅 1 次成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	approveOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveToolGrant(db, gr1.ID, []uint{1}, fmt.Sprintf("主管%d", idx), uint(300+idx), now); err == nil {
				mu.Lock()
				approveOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("expected exactly 1 concurrent approve success, got %d", approveOK)
	}

	// 5. 工具属于 ag1，禁止被 ag2 越权借用
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag2.ID, GrantID: gr1.ID, InvokeNo: "INV-MISMATCH-1",
		TokenCost: 50, PromptSummary: "尝试跨智能体借用授权", Operator: "Alice", OperatorUserID: 201,
	}, now); err == nil {
		t.Fatal("grant belonging to another agent must be hard-blocked")
	}

	// 6. 已授权工具可正常调用
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag1.ID, GrantID: gr1.ID, InvokeNo: "INV-OK-1",
		TokenCost: 200, PromptSummary: "合规调用阀门调节", Operator: "Alice", OperatorUserID: 201,
	}, now); err != nil {
		t.Fatalf("approved tool invoke failed: %v", err)
	}

	// 7. 并发吊销：仅 1 次成功，吊销后硬拦截调用
	revokeOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := RevokeToolGrant(db, gr1.ID, []uint{1}); err == nil {
				mu.Lock()
				revokeOK++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if revokeOK != 1 {
		t.Fatalf("expected exactly 1 concurrent revoke success, got %d", revokeOK)
	}

	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag1.ID, GrantID: gr1.ID, InvokeNo: "INV-REVOKED-1",
		TokenCost: 50, PromptSummary: "尝试调用已吊销工具", Operator: "Alice", OperatorUserID: 201,
	}, now); err == nil {
		t.Fatal("revoked tool grant must be hard-blocked on invoke")
	}
}

func TestIncidentFreezeAutoRevokeAndMultiIncidentUnfreeze(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	ag := seedProfile(t, db, 1, "AG-INC-1", 8000)

	gWrite1 := seedGrant(t, db, 1, ag.ID, "G-W1", "pump_start", RiskHighWrite, "工程师甲", 401)
	gWrite2 := seedGrant(t, db, 1, ag.ID, "G-W2", "dosing_write", RiskHighWrite, "工程师甲", 401)
	gWritePending := seedGrant(t, db, 1, ag.ID, "G-W3", "valve_override", RiskHighWrite, "工程师甲", 401)
	gRead := seedGrant(t, db, 1, ag.ID, "G-R1", "read_pressure", RiskReadOnly, "工程师甲", 401)

	for _, id := range []uint{gWrite1.ID, gWrite2.ID, gRead.ID} {
		if _, err := ApproveToolGrant(db, id, []uint{1}, "主管乙", 402, now); err != nil {
			t.Fatal(err)
		}
	}

	// 1. 先上报一条「提示词注入」事件：自动熔断智能体，但不自动吊销高危写工具
	inc1 := PromptIncident{
		PlantID:        1,
		AgentID:        ag.ID,
		IncidentNo:     "INC-01",
		AttackType:     AttackPromptInjection,
		Evidence:       "检测到绕过系统角色的提示词注入样本",
		Reporter:       "SecOps",
		ReporterUserID: 403,
	}
	_, revoked1, err := ReportIncident(db, &inc1, now)
	if err != nil {
		t.Fatal(err)
	}
	if revoked1 != 0 {
		t.Fatalf("prompt injection should not auto-revoke grants, got %d", revoked1)
	}

	var gotAg AgentProfile
	if err := db.First(&gotAg, ag.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotAg.Status != AgentStatusFrozen {
		t.Fatalf("agent expected %s after incident, got %s", AgentStatusFrozen, gotAg.Status)
	}

	// 熔断中的智能体禁止审批新工具授权，也禁止执行已授权工具调用
	if _, err := ApproveToolGrant(db, gWritePending.ID, []uint{1}, "主管乙", 402, now); err == nil {
		t.Fatal("frozen agent must not allow approving pending tool grant")
	}
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag.ID, GrantID: gRead.ID, InvokeNo: "INV-FROZEN-1",
		TokenCost: 100, PromptSummary: "尝试在熔断状态执行只读查询", Operator: "工程师甲", OperatorUserID: 401,
	}, now); err == nil {
		t.Fatal("frozen agent must hard-block tool invoke")
	}

	// 2. 再上报一条「越权控泵」事件：同事务即时吊销该智能体下所有「高危控写 + 已授权」工具，保留只读与待双签工具
	inc2 := PromptIncident{
		PlantID:        1,
		AgentID:        ag.ID,
		IncidentNo:     "INC-02",
		AttackType:     AttackUnauthorizedPump,
		Evidence:       "智能体尝试越权调用高危控泵工具",
		Reporter:       "SecOps",
		ReporterUserID: 403,
	}
	_, revoked2, err := ReportIncident(db, &inc2, now)
	if err != nil {
		t.Fatal(err)
	}
	if revoked2 != 2 {
		t.Fatalf("expected exactly 2 approved high-write grants auto-revoked, got %d", revoked2)
	}

	for _, tc := range []struct {
		id   uint
		want string
	}{
		{gWrite1.ID, GrantStatusRevoked},
		{gWrite2.ID, GrantStatusRevoked},
		{gWritePending.ID, GrantStatusPending},
		{gRead.ID, GrantStatusApproved},
	} {
		var g AgentToolGrant
		if err := db.First(&g, tc.id).Error; err != nil {
			t.Fatal(err)
		}
		if g.Status != tc.want {
			t.Fatalf("grant %d expected status %s, got %s", tc.id, tc.want, g.Status)
		}
	}

	// 3. 解封校验：空整改说明、UnfreezerUserID==0、同 ID、同名大小写/空白均拦截
	if _, err := UnfreezeIncident(db, inc1.ID, []uint{1}, "安全总工", 404, "   ", now); err == nil {
		t.Fatal("empty fixSummary must be rejected")
	}
	if _, err := UnfreezeIncident(db, inc1.ID, []uint{1}, "安全总工", 0, "已加固", now); err == nil {
		t.Fatal("unfreezer with UserID==0 must be rejected")
	}
	if _, err := UnfreezeIncident(db, inc1.ID, []uint{1}, "安全总工", 403, "已加固", now); err == nil {
		t.Fatal("unfreezer with same ReporterUserID must be rejected")
	}
	if _, err := UnfreezeIncident(db, inc1.ID, []uint{1}, "  secops ", 499, "已加固", now); err == nil {
		t.Fatal("unfreezer with same Reporter name (trim+EqualFold) must be rejected")
	}

	// 4. 仅解封 inc1 时，因 inc2 仍为「熔断待核」，智能体绝不误恢复运行中！
	unf1, err := UnfreezeIncident(db, inc1.ID, []uint{1}, "安全总工", 404, "已修复系统提示词防注入边界", now)
	if err != nil {
		t.Fatal(err)
	}
	if unf1.Status != IncidentStatusUnfrozen || unf1.UnfrozenAt == nil {
		t.Fatalf("inc1 expected unfrozen, got %+v", unf1)
	}
	if err := db.First(&gotAg, ag.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotAg.Status != AgentStatusFrozen {
		t.Fatalf("agent must stay %s while inc2 is still open, got %s", AgentStatusFrozen, gotAg.Status)
	}

	// 5. 并发解封最后一条 inc2：仅 1 次成功，且随后智能体恢复为「运行中」
	var wg sync.WaitGroup
	var mu sync.Mutex
	unfreezeOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := UnfreezeIncident(db, inc2.ID, []uint{1}, fmt.Sprintf("安全复核%d", idx), uint(500+idx), "已完成越权控泵策略加固", now); err == nil {
				mu.Lock()
				unfreezeOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if unfreezeOK != 1 {
		t.Fatalf("expected exactly 1 concurrent unfreeze success, got %d", unfreezeOK)
	}
	if err := db.First(&gotAg, ag.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotAg.Status != AgentStatusRunning {
		t.Fatalf("agent should recover to %s when all incidents unfrozen, got %s", AgentStatusRunning, gotAg.Status)
	}
}

func TestFutureTimeAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	if err := db.Create(&model.User{Base: model.Base{ID: 601}, Username: "ai_op", Name: "AI值守员"}).Error; err != nil {
		t.Fatal(err)
	}
	ag := seedProfile(t, db, 1, "AG-DTO-0", 3000)
	gr := seedGrant(t, db, 1, ag.ID, "G-DTO-0", "read_wq", RiskReadOnly, "申请人", 602)
	if _, err := ApproveToolGrant(db, gr.ID, []uint{1}, "审批人", 603, now); err != nil {
		t.Fatal(err)
	}

	// 1. Engine 拒绝非法 DailyTokenLimit、未来 InvokedAt / DetectedAt (> now + 1m)
	if err := CreateProfile(db, &AgentProfile{
		PlantID: 1, AgentCode: "BAD-LIM", AgentName: "零配额", DomainRole: RoleDataWarehouse, DailyTokenLimit: 0,
	}); err == nil {
		t.Fatal("DailyTokenLimit <= 0 must be rejected")
	}

	future := now.Add(2 * time.Minute)
	if _, err := CreateInvoke(db, &AgentInvokeAudit{
		PlantID: 1, AgentID: ag.ID, GrantID: gr.ID, InvokeNo: "INV-FUT-1",
		TokenCost: 100, PromptSummary: "未来时间调用", InvokedAt: &future, Operator: "AI值守员", OperatorUserID: 601,
	}, now); err == nil {
		t.Fatal("future InvokedAt (> now + 1m) must be rejected")
	}
	if _, _, err := ReportIncident(db, &PromptIncident{
		PlantID: 1, AgentID: ag.ID, IncidentNo: "INC-FUT-1", AttackType: AttackMaskBypass,
		Evidence: "未来时间事件", DetectedAt: &future, Reporter: "AI值守员", ReporterUserID: 601,
	}, now); err == nil {
		t.Fatal("future DetectedAt (> now + 1m) must be rejected")
	}

	// 2. HTTP 专用 DTO 防伪造验证
	r := newTestRouter(db, &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{1}})

	// 2a. 伪造智能体 ID / RemainingTokens / Status
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-ai-agent/profiles",
		bytes.NewBufferString(`{"id":999,"plantId":1,"agentCode":"AG-DTO-1","agentName":"伪造状态助手","domainRole":"数仓问数助手","dailyTokenLimit":2000,"remainingTokens":99999,"status":"已下线"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /profiles failed: %d %s", w.Code, w.Body.String())
	}
	var pResp struct {
		Data AgentProfile `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pResp); err != nil {
		t.Fatal(err)
	}
	if pResp.Data.ID == 999 || pResp.Data.RemainingTokens != 2000 || pResp.Data.Status != AgentStatusRunning {
		t.Fatalf("profile DTO forgery not blocked: %+v", pResp.Data)
	}

	// 2b. 伪造工具授权 Status / Proposer / Approver
	w = httptest.NewRecorder()
	gBody := fmt.Sprintf(`{"id":888,"plantId":1,"agentId":%d,"toolCode":"dto_tool","grantNo":"G-DTO-1","toolName":"伪造审批工具","riskLevel":"高危控写","status":"已授权","proposer":"伪造申请人","approver":"伪造审批人","approverUserId":999}`, pResp.Data.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-ai-agent/tool-grants", bytes.NewBufferString(gBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /tool-grants failed: %d %s", w.Code, w.Body.String())
	}
	var gResp struct {
		Data AgentToolGrant `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &gResp); err != nil {
		t.Fatal(err)
	}
	if gResp.Data.ID == 888 || gResp.Data.Status != GrantStatusPending || gResp.Data.Approver != "" || gResp.Data.Proposer != "AI值守员" || gResp.Data.ProposerUserID != 601 {
		t.Fatalf("tool grant DTO forgery not blocked: %+v", gResp.Data)
	}

	// 2c. 伪造调用 InvokedAt / Operator
	w = httptest.NewRecorder()
	invBody := fmt.Sprintf(`{"id":777,"plantId":1,"agentId":%d,"grantId":%d,"invokeNo":"INV-DTO-1","tokenCost":150,"promptSummary":"核验水质均值","invokedAt":"2099-01-01T00:00:00Z","operator":"伪造操作员","operatorUserId":999}`, ag.ID, gr.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-ai-agent/invokes", bytes.NewBufferString(invBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /invokes failed: %d %s", w.Code, w.Body.String())
	}
	var iResp struct {
		Data AgentInvokeAudit `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &iResp); err != nil {
		t.Fatal(err)
	}
	if iResp.Data.ID == 777 || iResp.Data.Operator != "AI值守员" || iResp.Data.OperatorUserID != 601 || iResp.Data.InvokedAt == nil || iResp.Data.InvokedAt.Year() >= 2099 {
		t.Fatalf("invoke DTO forgery not blocked: %+v", iResp.Data)
	}

	// 2d. 伪造安全事件 Status / DetectedAt / Reporter / Unfreezer / FixSummary
	w = httptest.NewRecorder()
	incBody := fmt.Sprintf(`{"id":666,"plantId":1,"agentId":%d,"incidentNo":"INC-DTO-1","attackType":"敏感脱敏绕过","evidence":"企图明文导出用户手机号","detectedAt":"2099-01-01T00:00:00Z","status":"已解封","reporter":"伪造上报人","unfreezer":"伪造解封人","fixSummary":"伪造整改"}`, pResp.Data.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-ai-agent/incidents", bytes.NewBufferString(incBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /incidents failed: %d %s", w.Code, w.Body.String())
	}
	var incResp struct {
		Data PromptIncident `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &incResp); err != nil {
		t.Fatal(err)
	}
	if incResp.Data.ID == 666 || incResp.Data.Status != IncidentStatusOpen || incResp.Data.Reporter != "AI值守员" || incResp.Data.Unfreezer != "" || incResp.Data.FixSummary != "" || incResp.Data.DetectedAt == nil || incResp.Data.DetectedAt.Year() >= 2099 {
		t.Fatalf("incident DTO forgery not blocked: %+v", incResp.Data)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "东湖智慧供水中心"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "西岸生态污水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&AgentProfile{}, 6},
		{&AgentToolGrant{}, 8},
		{&AgentInvokeAudit{}, 4},
		{&PromptIncident{}, 4},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据的父子前置态合法：待双签工具可被异人审批，熔断待核事件可被异人解封并恢复智能体运行中
	var pendingGrant AgentToolGrant
	if err := db.Where("plant_id = ? AND status = ?", 1, GrantStatusPending).First(&pendingGrant).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveToolGrant(db, pendingGrant.ID, []uint{1}, "值班安全总监", 8901, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending tool grant should be legally approvable, got err: %v", err)
	}

	var openIncident PromptIncident
	if err := db.Where("plant_id = ? AND status = ?", 1, IncidentStatusOpen).First(&openIncident).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := UnfreezeIncident(db, openIncident.ID, []uint{1}, "值班安全总监", 8901, "已完成加药写工具白名单隔离与红队回归复测", time.Now().UTC()); err != nil {
		t.Fatalf("demo open incident should be legally unfreezable, got err: %v", err)
	}
	var recovered AgentProfile
	if err := db.First(&recovered, openIncident.AgentID).Error; err != nil {
		t.Fatal(err)
	}
	if recovered.Status != AgentStatusRunning {
		t.Fatalf("demo frozen agent expected %s after unfreeze, got %s", AgentStatusRunning, recovered.Status)
	}

	// 删除首厂并新增厂站 3 后重跑 PolishDemoData，应幂等成功不撞 1062
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 103, Name: "北城智能调度中心"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData after deleting first plant failed: %v", err)
	}
}

func TestAuditRegressionsEmptyScopePriorityDualSignAndUnicodeRunes(t *testing.T) {
	db := testDB(t)

	// 1. 空 PlantIDs 传坏 JSON / 非法 ID 必须优先返 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: []uint{}})
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/profiles", `{bad-json`},
		{http.MethodPost, "/tool-grants", `{bad-json`},
		{http.MethodPut, "/tool-grants/abc/approve", `{}`},
		{http.MethodPut, "/tool-grants/abc/revoke", `{}`},
		{http.MethodPost, "/invokes", `{bad-json`},
		{http.MethodPost, "/incidents", `{bad-json`},
		{http.MethodPut, "/incidents/abc/unfreeze", `{bad-json`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/api/biz/t82-ai-agent"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. sameActor 双侧 uid == 0 fail-closed
	if !sameActor(0, 10, "A", "B") || !sameActor(10, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either userID is 0")
	}

	// 3. 中文满字长放行（64 汉字编码、128 汉字名称）与超长 400 拦截
	agCN := AgentProfile{
		PlantID:         1,
		AgentCode:       strings.Repeat("智", 64),
		AgentName:       strings.Repeat("水", 128),
		DomainRole:      RoleSupplyDispatch,
		DailyTokenLimit: 1000,
	}
	if err := CreateProfile(db, &agCN); err != nil {
		t.Fatalf("max rune Chinese AgentProfile should pass, got: %v", err)
	}
	if err := CreateProfile(db, &AgentProfile{
		PlantID: 1, AgentCode: strings.Repeat("智", 65), AgentName: "超长编码",
		DomainRole: RoleSupplyDispatch, DailyTokenLimit: 1000,
	}); err == nil {
		t.Fatal("65-rune AgentCode must be rejected")
	}
	if err := CreateProfile(db, &AgentProfile{
		PlantID: 1, AgentCode: "AG-OVER-NAME", AgentName: strings.Repeat("水", 129),
		DomainRole: RoleSupplyDispatch, DailyTokenLimit: 1000,
	}); err == nil {
		t.Fatal("129-rune AgentName must be rejected")
	}

	grCN := AgentToolGrant{
		PlantID: 1, AgentID: agCN.ID,
		GrantNo: strings.Repeat("授", 64), ToolCode: strings.Repeat("工", 64), ToolName: strings.Repeat("具", 128),
		RiskLevel: RiskReadOnly, Proposer: "申请人甲", ProposerUserID: 901,
	}
	if err := CreateToolGrant(db, &grCN); err != nil {
		t.Fatalf("max rune Chinese AgentToolGrant should pass, got: %v", err)
	}
	if err := CreateToolGrant(db, &AgentToolGrant{
		PlantID: 1, AgentID: agCN.ID,
		GrantNo: "G-LONG-NAME", ToolCode: "t_long", ToolName: strings.Repeat("具", 129),
		RiskLevel: RiskReadOnly, Proposer: "申请人甲", ProposerUserID: 901,
	}); err == nil {
		t.Fatal("129-rune ToolName must be rejected")
	}
}
