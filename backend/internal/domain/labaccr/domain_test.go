package labaccr

import (
	"bytes"
	"encoding/json"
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

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := testDBSeq.Add(1)
	dsn := fmt.Sprintf("file:labaccr_%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatalf("migrate plants/users: %v", err)
	}
	return db
}

func seedPlantsAndUsers(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, p := range []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 1, Name: "城东污水厂"},
		{Base: model.Base{ID: 2}, OrgID: 2, Name: "城西污水厂"},
	} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("seed plant: %v", err)
		}
	}
	for _, u := range []model.User{
		{Base: model.Base{ID: 101}, Username: "tester_a", Name: "Alice"},
		{Base: model.Base{ID: 102}, Username: "applicant_b", Name: "Bob"},
		{Base: model.Base{ID: 103}, Username: "approver_c", Name: "Charlie"},
		{Base: model.Base{ID: 104}, Username: "alice_clone", Name: "  alice  "},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t78-lab-accr", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func TestPlantScopeIsolationAndEmptyScope(t *testing.T) {
	db := testDB(t)
	seedPlantsAndUsers(t, db)

	s1 := AccrScope{PlantID: 1, ScopeCode: "SC-P1", ItemName: "CODcr", MethodStd: "HJ 828-2017"}
	if err := CreateScope(db, []uint{1}, &s1); err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2 := AccrScope{PlantID: 2, ScopeCode: "SC-P2", ItemName: "氨氮", MethodStd: "HJ 535-2009"}
	if err := CreateScope(db, []uint{2}, &s2); err != nil {
		t.Fatalf("create s2: %v", err)
	}

	// 无 scope -> 403
	rNoScope := newTestRouter(db, nil)
	w := httptest.NewRecorder()
	rNoScope.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-lab-accr/scopes", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing scope, got %d body=%s", w.Code, w.Body.String())
	}

	// 非 admin 空范围 -> 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil})
	w = httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-lab-accr/scopes", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for empty non-admin scope, got %d", w.Code)
	}

	// 非 admin 跨厂站查询 -> 403
	rP1 := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-lab-accr/scopes?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-plant query, got %d", w.Code)
	}

	// 跨厂站关联 ScopeID 创建盲样（plantId=1 但 scopeId 属于 plantId=2）-> 404 拒绝
	body := `{"plantId":1,"scopeId":` + fmt.Sprint(s2.ID) + `,"testNo":"BT-CROSS-1","zScore":0.5}`
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t78-lab-accr/blind-tests", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rP1.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-plant scopeId, got %d body=%s", w.Code, w.Body.String())
	}

	// admin PlantIDs==nil 可正常读取全部厂站
	rAdmin := newTestRouter(db, &mw.Scope{UserID: 103, Role: "admin", PlantIDs: nil})
	w = httptest.NewRecorder()
	rAdmin.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-lab-accr/scopes", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin, got %d body=%s", w.Code, w.Body.String())
	}
	var respBody struct {
		Data struct {
			List []AccrScope `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(respBody.Data.List) != 2 {
		t.Fatalf("expected 2 scopes for admin, got %d", len(respBody.Data.List))
	}
}

func TestBlindTestVerdictAndAutoSuspendOnZScoreGE3(t *testing.T) {
	db := testDB(t)
	s := AccrScope{PlantID: 1, ScopeCode: "SC-01", ItemName: "CODcr", MethodStd: "HJ 828-2017"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}
	if s.Status != ScopeStatusValid {
		t.Fatalf("unexpected initial status: %s", s.Status)
	}

	t1 := time.Now().Add(-3 * time.Hour)
	btOk := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-OK", ZScore: 2.0, TestedAt: &t1, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btOk); err != nil {
		t.Fatal(err)
	}
	if btOk.Verdict != VerdictSatisfactory {
		t.Fatalf("expected 满意 for |Z|=2.0, got %s", btOk.Verdict)
	}

	t2 := time.Now().Add(-2 * time.Hour)
	btWarn := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-WARN", ZScore: -2.5, TestedAt: &t2, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btWarn); err != nil {
		t.Fatal(err)
	}
	if btWarn.Verdict != VerdictQuestionable {
		t.Fatalf("expected 可疑 for |Z|=2.5, got %s", btWarn.Verdict)
	}
	var got AccrScope
	db.First(&got, s.ID)
	if got.Status != ScopeStatusValid || got.LastSuspendID != 0 {
		t.Fatalf("scope should remain valid after questionable test: %+v", got)
	}

	t3 := time.Now().Add(-time.Hour)
	btFail := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-FAIL", ZScore: -3.0, TestedAt: &t3, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btFail); err != nil {
		t.Fatal(err)
	}
	if btFail.Verdict != VerdictUnsatisfactory {
		t.Fatalf("expected 不满意 for |Z|=3.0, got %s", btFail.Verdict)
	}
	db.First(&got, s.ID)
	if got.Status != ScopeStatusSuspended {
		t.Fatalf("expected 盲样暂停签发, got %s", got.Status)
	}
	if got.LastSuspendID != btFail.ID || got.LastSuspendAt == nil || !got.LastSuspendAt.Equal(t3) {
		t.Fatalf("last suspend fields mismatch: got=%+v wantID=%d wantAt=%v", got, btFail.ID, t3)
	}
}

func TestSuspendedScopeBlocksDeviationApprovalAndEnforcesDualSign(t *testing.T) {
	db := testDB(t)
	s := AccrScope{PlantID: 1, ScopeCode: "SC-DEV", ItemName: "总磷", MethodStd: "GB 11893-89"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}

	d1 := MethodDeviation{PlantID: 1, ScopeID: s.ID, DevNo: "DEV-1", Reason: "试剂换批", TempMeasure: "加测空白", Proposer: "Alice", ProposerUserID: 101}
	if err := CreateDeviation(db, []uint{1}, &d1); err != nil {
		t.Fatal(err)
	}
	// 同人（同 UserID）审批拒绝
	if err := ApproveDeviation(db, d1.ID, []uint{1}, "Bob", 101, false, time.Now()); err == nil {
		t.Fatal("same userId deviation approval should fail")
	}
	// 同人（大小写+空格变体姓名）审批拒绝
	if err := ApproveDeviation(db, d1.ID, []uint{1}, "  alice ", 102, false, time.Now()); err == nil {
		t.Fatal("same name (trim+EqualFold) deviation approval should fail")
	}
	// 异人正常批准
	if err := ApproveDeviation(db, d1.ID, []uint{1}, "Bob", 102, false, time.Now()); err != nil {
		t.Fatalf("different actor approve deviation failed: %v", err)
	}
	var gotDev MethodDeviation
	db.First(&gotDev, d1.ID)
	if gotDev.Status != DeviationStatusActive {
		t.Fatalf("expected 已生效, got %s", gotDev.Status)
	}

	// 提交第二条偏离，再因盲样不合格暂停项目 -> 暂停后禁止审批偏离
	d2 := MethodDeviation{PlantID: 1, ScopeID: s.ID, DevNo: "DEV-2", Reason: "设备代用", TempMeasure: "双平行样", Proposer: "Alice", ProposerUserID: 101}
	if err := CreateDeviation(db, []uint{1}, &d2); err != nil {
		t.Fatal(err)
	}
	tFail := time.Now().Add(-30 * time.Minute)
	btFail := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-SUSP-DEV", ZScore: 3.5, TestedAt: &tFail, Tester: "Bob", TesterUserID: 102}
	if err := CreateBlindTest(db, []uint{1}, &btFail); err != nil {
		t.Fatal(err)
	}
	if err := ApproveDeviation(db, d2.ID, []uint{1}, "Charlie", 103, false, time.Now()); err == nil {
		t.Fatal("approving deviation on suspended scope should be rejected")
	}
	var gotDev2 MethodDeviation
	db.First(&gotDev2, d2.ID)
	if gotDev2.Status != DeviationStatusPending {
		t.Fatalf("deviation status should remain 待批准, got %s", gotDev2.Status)
	}
}

func TestPreSuspendSatisfactoryTestCannotResumeAndDualSignOnResume(t *testing.T) {
	db := testDB(t)
	s := AccrScope{PlantID: 1, ScopeCode: "SC-RES", ItemName: "总氮", MethodStd: "HJ 636-2012"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}

	// 1. 暂停之前先做一条满意盲样
	tBefore := time.Now().Add(-3 * time.Hour)
	btBefore := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-PRE-OK", ZScore: 0.4, TestedAt: &tBefore, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btBefore); err != nil {
		t.Fatal(err)
	}

	// 2. 触发不满意盲样暂停
	tFail := time.Now().Add(-2 * time.Hour)
	btFail := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-FAIL-RES", ZScore: 3.8, TestedAt: &tFail, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btFail); err != nil {
		t.Fatal(err)
	}

	// 3. 提交恢复申请
	req := ResumeRequest{PlantID: 1, ScopeID: s.ID, ResumeNo: "RS-01", RectifyDesc: "已完成仪器校准", Applicant: "Bob", ApplicantUserID: 102}
	if err := CreateResume(db, []uint{1}, &req); err != nil {
		t.Fatal(err)
	}

	// 4. 仅存在暂停前的满意盲样 -> 严禁恢复
	if err := ApproveResume(db, req.ID, []uint{1}, "Charlie", 103, time.Now()); err == nil {
		t.Fatal("pre-suspend satisfactory blind test must NOT unlock resume")
	}

	// 5. 篡改暂停前满意盲样时间晚于暂停时间（但 id < last_suspend_id）-> 同表 ID 严格单调比较仍须拦截
	tAfterFake := time.Now().Add(-time.Hour)
	db.Model(&BlindTest{}).Where("id = ?", btBefore.ID).Update("tested_at", &tAfterFake)
	if err := ApproveResume(db, req.ID, []uint{1}, "Charlie", 103, time.Now()); err == nil {
		t.Fatal("blind test with id <= LastSuspendID must NOT unlock resume")
	}

	// 6. 暂停后新增合格复测盲样（id > LastSuspendID 且 tested_at > LastSuspendAt），检测人为 Alice (101)
	tRetest := time.Now().Add(-30 * time.Minute)
	btRetest := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-RETEST-OK", ZScore: -0.9, TestedAt: &tRetest, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btRetest); err != nil {
		t.Fatal(err)
	}

	// 审批人与申请人相同（含大小写空格变体）-> 拒绝
	if err := ApproveResume(db, req.ID, []uint{1}, "  bob ", 109, time.Now()); err == nil {
		t.Fatal("approver matching applicant name should be rejected")
	}
	if err := ApproveResume(db, req.ID, []uint{1}, "Other", 102, time.Now()); err == nil {
		t.Fatal("approver matching applicant userId should be rejected")
	}
	// 审批人与复测盲样检测人相同（含大小写空格变体）-> 拒绝
	if err := ApproveResume(db, req.ID, []uint{1}, " ALICE ", 109, time.Now()); err == nil {
		t.Fatal("approver matching retest tester name should be rejected")
	}
	if err := ApproveResume(db, req.ID, []uint{1}, "Other", 101, time.Now()); err == nil {
		t.Fatal("approver matching retest tester userId should be rejected")
	}

	// 独立第三人 Charlie (103) 审批 -> 成功恢复签发
	if err := ApproveResume(db, req.ID, []uint{1}, "Charlie", 103, time.Now()); err != nil {
		t.Fatalf("independent approver resume failed: %v", err)
	}
	var gotReq ResumeRequest
	var gotScope AccrScope
	db.First(&gotReq, req.ID)
	db.First(&gotScope, s.ID)
	if gotReq.Status != ResumeStatusApproved || gotScope.Status != ScopeStatusValid {
		t.Fatalf("resume failed to update states: req=%+v scope=%+v", gotReq, gotScope)
	}
}

func TestFutureTestedAtAndForgedHTTPPayloadRejected(t *testing.T) {
	db := testDB(t)
	seedPlantsAndUsers(t, db)

	s := AccrScope{PlantID: 1, ScopeCode: "SC-TIME", ItemName: "高锰酸盐指数", MethodStd: "GB 11892-89"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}

	// Engine 层直接拦截未来 testedAt (> now + 1m)
	future := time.Now().Add(5 * time.Minute)
	btFuture := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-FUTURE", ZScore: 0.2, TestedAt: &future, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btFuture); err == nil {
		t.Fatal("engine must reject testedAt > now+1m")
	}

	// HTTP 层忽略伪造的 id/verdict/testedAt/tester，强制服务端计算与覆写
	r := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	payload := map[string]any{
		"id":           99999,
		"plantId":      1,
		"scopeId":      s.ID,
		"testNo":       "BT-FORGE-HTTP",
		"zScore":       -3.6,
		"verdict":      "满意",
		"testedAt":     "2099-01-01T00:00:00Z",
		"tester":       "伪造检测人",
		"testerUserId": 999,
	}
	raw, _ := json.Marshal(payload)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t78-lab-accr/blind-tests", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var out struct {
		Data BlindTest `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.ID == 99999 || out.Data.Verdict != VerdictUnsatisfactory || out.Data.Tester != "Alice" || out.Data.TesterUserID != 101 {
		t.Fatalf("forged fields were not stripped/overridden: %+v", out.Data)
	}
	if out.Data.TestedAt == nil || out.Data.TestedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("testedAt was not overridden to server time: %+v", out.Data.TestedAt)
	}
	var gotScope AccrScope
	db.First(&gotScope, s.ID)
	if gotScope.Status != ScopeStatusSuspended {
		t.Fatalf("forged verdict prevented auto-suspend: %+v", gotScope)
	}
}

func TestConcurrentResumeApprovalRaceSafety(t *testing.T) {
	db := testDB(t)
	s := AccrScope{PlantID: 1, ScopeCode: "SC-RACE", ItemName: "悬浮物", MethodStd: "GB 11901-89"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}
	tFail := time.Now().Add(-2 * time.Hour)
	btFail := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-RACE-FAIL", ZScore: 4.1, TestedAt: &tFail, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btFail); err != nil {
		t.Fatal(err)
	}
	tPass := time.Now().Add(-time.Hour)
	btPass := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-RACE-PASS", ZScore: 0.3, TestedAt: &tPass, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btPass); err != nil {
		t.Fatal(err)
	}

	// 同时创建 2 条待双签恢复申请，并由 8 个 goroutine 并发审批，严格只允许 1 次成功
	r1 := ResumeRequest{PlantID: 1, ScopeID: s.ID, ResumeNo: "RS-RACE-1", RectifyDesc: "整改1", Applicant: "Bob", ApplicantUserID: 102}
	r2 := ResumeRequest{PlantID: 1, ScopeID: s.ID, ResumeNo: "RS-RACE-2", RectifyDesc: "整改2", Applicant: "Bob", ApplicantUserID: 102}
	if err := CreateResume(db, []uint{1}, &r1); err != nil {
		t.Fatal(err)
	}
	if err := CreateResume(db, []uint{1}, &r2); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		targetID := r1.ID
		if i%2 == 1 {
			targetID = r2.ID
		}
		approverID := uint(200 + i)
		approverName := fmt.Sprintf("审批员%d", i)
		wg.Add(1)
		go func(id, uid uint, name string) {
			defer wg.Done()
			if err := ApproveResume(db, id, []uint{1}, name, uid, time.Now()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(targetID, approverID, approverName)
	}
	wg.Wait()

	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent resume approval to succeed, got %d", okCount)
	}
	var gotScope AccrScope
	db.First(&gotScope, s.ID)
	if gotScope.Status != ScopeStatusValid {
		t.Fatalf("expected scope status 认可有效, got %s", gotScope.Status)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	seedPlantsAndUsers(t, db)

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}

	checks := []struct {
		model any
		want  int64
	}{
		{&AccrScope{}, 4},
		{&BlindTest{}, 6},
		{&MethodDeviation{}, 2},
		{&ResumeRequest{}, 2},
	}
	for _, tc := range checks {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("non-idempotent count for %T: got %d want %d", tc.model, cnt, tc.want)
		}
	}
}

func TestRegressionT78AuditLabAccr(t *testing.T) {
	db := testDB(t)
	seedPlantsAndUsers(t, db)

	r := newTestRouter(db, &mw.Scope{UserID: 103, Role: "operator", PlantIDs: []uint{1}})

	// 1. 列表空结果必须返回 [] 而非 null
	for _, ep := range []string{"/scopes", "/blind-tests", "/deviations", "/resumes"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-lab-accr"+ep, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("empty list %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		var out struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if string(out.Data["list"]) != "[]" {
			t.Fatalf("empty list %s got %s, want []", ep, string(out.Data["list"]))
		}
	}

	// 2. 二次触发锁证时 last_suspend_at 单调不减
	s := AccrScope{PlantID: 1, ScopeCode: "SC-REG-01", ItemName: "总氰化物", MethodStd: "HJ 484-2009"}
	if err := CreateScope(db, []uint{1}, &s); err != nil {
		t.Fatal(err)
	}
	tLater := time.Now().Add(-30 * time.Minute)
	bt1 := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-REG-L1", ZScore: 3.5, TestedAt: &tLater, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &bt1); err != nil {
		t.Fatal(err)
	}
	tEarlier := time.Now().Add(-2 * time.Hour)
	bt2 := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-REG-L2", ZScore: -4.0, TestedAt: &tEarlier, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &bt2); err != nil {
		t.Fatal(err)
	}
	var gotScope AccrScope
	db.First(&gotScope, s.ID)
	if gotScope.LastSuspendAt == nil || gotScope.LastSuspendAt.Before(tLater.Add(-time.Second)) {
		t.Fatalf("last_suspend_at regressed: got=%v want>=%v", gotScope.LastSuspendAt, tLater)
	}

	// 3. 暂停期允许驳回待批方法偏离单（且支持 ?plantId=abc 写后回读）
	dev := MethodDeviation{
		PlantID: 1, ScopeID: s.ID, DevNo: "DEV-SUSP-REJ",
		Reason: "备用试剂", TempMeasure: "双平行样", Proposer: "Alice", ProposerUserID: 101,
	}
	if err := CreateDeviation(db, []uint{1}, &dev); err != nil {
		t.Fatal(err)
	}
	// 批准生效仍必须拦截
	if err := ApproveDeviation(db, dev.ID, []uint{1}, "Charlie", 103, false, time.Now()); err == nil {
		t.Fatal("approving deviation on suspended scope should be rejected")
	}
	// 驳回允许执行，且 URL 携带 ?plantId=abc 不影响写后回读
	wRej := httptest.NewRecorder()
	reqRej := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t78-lab-accr/deviations/%d/approve?plantId=abc", dev.ID), strings.NewReader(`{"reject":true}`))
	reqRej.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRej, reqRej)
	if wRej.Code != http.StatusOK {
		t.Fatalf("reject deviation on suspended scope with ?plantId=abc status=%d body=%s", wRej.Code, wRej.Body.String())
	}
	var gotDev MethodDeviation
	db.First(&gotDev, dev.ID)
	if gotDev.Status != DeviationStatusRejected {
		t.Fatalf("deviation status=%s want %s", gotDev.Status, DeviationStatusRejected)
	}

	// 4. 暂停后先满意、再出现可疑考核 -> 禁止恢复签发
	reqResume := ResumeRequest{
		PlantID: 1, ScopeID: s.ID, ResumeNo: "RS-REG-01",
		RectifyDesc: "整改复测", Applicant: "Bob", ApplicantUserID: 102,
	}
	if err := CreateResume(db, []uint{1}, &reqResume); err != nil {
		t.Fatal(err)
	}
	tSat := time.Now().Add(-15 * time.Minute)
	btSat := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-REG-SAT", ZScore: 0.5, TestedAt: &tSat, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btSat); err != nil {
		t.Fatal(err)
	}
	tWarn := time.Now().Add(-10 * time.Minute)
	btWarn := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-REG-WARN", ZScore: 2.5, TestedAt: &tWarn, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btWarn); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, reqResume.ID, []uint{1}, "Charlie", 103, time.Now()); err == nil {
		t.Fatal("resume approved despite latest blind test being questionable")
	}

	// 再次满意复测后，带 ?plantId=abc 审批恢复签发成功返回 200
	tSat2 := time.Now().Add(-2 * time.Minute)
	btSat2 := BlindTest{PlantID: 1, ScopeID: s.ID, TestNo: "BT-REG-SAT2", ZScore: -0.4, TestedAt: &tSat2, Tester: "Alice", TesterUserID: 101}
	if err := CreateBlindTest(db, []uint{1}, &btSat2); err != nil {
		t.Fatal(err)
	}
	wRes := httptest.NewRecorder()
	r.ServeHTTP(wRes, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t78-lab-accr/resumes/%d/approve?plantId=abc", reqResume.ID), nil))
	if wRes.Code != http.StatusOK {
		t.Fatalf("approveResume with ?plantId=abc status=%d body=%s", wRes.Code, wRes.Body.String())
	}

	// 5. 唯一键冲突返回 409
	wDup := httptest.NewRecorder()
	reqDup := httptest.NewRequest(http.MethodPost, "/api/biz/t78-lab-accr/scopes", strings.NewReader(`{"plantId":1,"scopeCode":"SC-REG-01","itemName":"重复项目","methodStd":"HJ"}`))
	reqDup.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDup, reqDup)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate scope status=%d want 409 body=%s", wDup.Code, wDup.Body.String())
	}
}
