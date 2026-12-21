package wateraudit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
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
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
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

func seedPlan(t *testing.T, db *gorm.DB, plantID uint, code string, maxLeak float64) BalancePlan {
	t.Helper()
	p := BalancePlan{
		PlantID:       plantID,
		PlanCode:      code,
		PlanName:      "水平衡测试计划-" + code,
		PeriodMonth:   "2026-04",
		MaxLeakPct:    maxLeak,
		Creator:       "制单人甲",
		CreatorUserID: 10,
	}
	if err := CreatePlan(db, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExceedTriggerRectifyingAndInputValidation(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	plan := seedPlan(t, db, 1, "PL-EXCEED-1", 10.0)
	if plan.Status != PlanStatusTesting {
		t.Fatalf("expected initial plan status %s, got %s", PlanStatusTesting, plan.Status)
	}

	// 非法数值校验：NaN/Inf/Supply<=0/Billed<0/Billed>Supply
	badCases := []struct {
		supply float64
		billed float64
	}{
		{math.NaN(), 10},
		{math.Inf(1), 10},
		{100, math.NaN()},
		{0, 0},
		{-10, 0},
		{100, -1},
		{100, 100.5},
	}
	for i, tc := range badCases {
		err := CreateBalance(db, &BalanceRecord{
			PlantID: 1, PlanID: plan.ID, RecordNo: fmt.Sprintf("BAD-%d", i),
			SupplyM3: tc.supply, BilledM3: tc.billed, Operator: "操作员", OperatorUserID: 20,
		}, now)
		if err == nil {
			t.Fatalf("case %d (%v,%v) should fail", i, tc.supply, tc.billed)
		}
	}

	// 超标测试：漏损率 15% > 10% -> Passed=false, Status=超标待整改, 计划状态->需整改
	exceed := BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-EX-1",
		SupplyM3: 10000, BilledM3: 8500, Operator: "测试员A", OperatorUserID: 21,
	}
	if err := CreateBalance(db, &exceed, now); err != nil {
		t.Fatal(err)
	}
	if exceed.LeakPct != 15.0 || exceed.Passed || exceed.Status != BalanceStatusExceeded {
		t.Fatalf("unexpected exceed record: %+v", exceed)
	}
	var gotPlan BalancePlan
	if err := db.First(&gotPlan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPlan.Status != PlanStatusRectifying {
		t.Fatalf("expected plan status %s after exceed, got %s", PlanStatusRectifying, gotPlan.Status)
	}

	// 复测合格：漏损率 8% <= 10% -> Passed=true, Status=合格, 计划状态->待评定
	pass := BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-OK-1",
		SupplyM3: 10000, BilledM3: 9200, Operator: "测试员A", OperatorUserID: 21,
	}
	if err := CreateBalance(db, &pass, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if pass.LeakPct != 8.0 || !pass.Passed || pass.Status != BalanceStatusPassed {
		t.Fatalf("unexpected pass record: %+v", pass)
	}
	if err := db.First(&gotPlan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPlan.Status != PlanStatusPending {
		t.Fatalf("expected plan status %s after pass, got %s", PlanStatusPending, gotPlan.Status)
	}
}

func TestOpenLeakAndLatestFailedBalanceBlockCertApprove(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().Add(-10 * time.Minute)
	plan := seedPlan(t, db, 1, "PL-GATE-1", 10.0)

	// 先建一张评定申请单
	cert := SavingCert{
		PlantID: 1, PlanID: plan.ID, CertNo: "CERT-G-1",
		Applicant: "申请人Alice", ApplicantUserID: 301,
	}
	if err := CreateCert(db, &cert); err != nil {
		t.Fatal(err)
	}

	// 1. 无任何测试记录时禁授牌
	if err := ApproveCert(db, cert.ID, []uint{1}, "审批人Bob", 302, t0); err == nil {
		t.Fatal("cert approval without any balance record must be rejected")
	}

	// 2. 录入一次合格测试（t0）
	passRec := BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-G-1",
		SupplyM3: 10000, BilledM3: 9200, Operator: "测试员Charlie", OperatorUserID: 303,
	}
	if err := CreateBalance(db, &passRec, t0); err != nil {
		t.Fatal(err)
	}

	// 3. 登记一个整改中漏点 -> 未销号漏点禁授牌
	leak := LeakRectify{
		PlantID: 1, PlanID: plan.ID, LeakNo: "LK-G-1",
		LeakType: LeakTypePhysical, Location: "一泵房DN600出口弯头",
		Creator: "巡检员Dave", CreatorUserID: 304,
	}
	if err := CreateLeak(db, &leak); err != nil {
		t.Fatal(err)
	}
	if err := ApproveCert(db, cert.ID, []uint{1}, "审批人Bob", 302, t0.Add(time.Minute)); err == nil {
		t.Fatal("open leak must block cert approval")
	}

	// 4. 异人销号漏点（先测同人被拦截，再异人销号）
	if err := CloseLeak(db, leak.ID, []uint{1}, "不同姓名但同UID", 304, "自复核", t0.Add(2*time.Minute)); err == nil {
		t.Fatal("same userID close leak must be rejected")
	}
	if err := CloseLeak(db, leak.ID, []uint{1}, "  巡检员dave ", 305, "同姓名大小写兜底", t0.Add(2*time.Minute)); err == nil {
		t.Fatal("same name case-insensitive close leak must be rejected")
	}
	if err := CloseLeak(db, leak.ID, []uint{1}, "复核人Eve", 305, "复测压力稳定无暗漏", t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 5. 追加一条更新的“超标待整改”记录（t0+3m），最新测试不合格必须阻断授牌
	failRec := BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-G-2",
		SupplyM3: 10000, BilledM3: 8200, Operator: "测试员Charlie", OperatorUserID: 303,
	}
	if err := CreateBalance(db, &failRec, t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := ApproveCert(db, cert.ID, []uint{1}, "审批人Bob", 302, t0.Add(4*time.Minute)); err == nil {
		t.Fatal("latest failed balance record must block cert approval")
	}

	// 6. 再次录入最新合格测试（t0+5m，操作人 Frank / UID 306）
	latestPass := BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-G-3",
		SupplyM3: 10000, BilledM3: 9400, Operator: "Frank", OperatorUserID: 306,
	}
	if err := CreateBalance(db, &latestPass, t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 7. 审批人与申请人同人 -> 拦截
	if err := ApproveCert(db, cert.ID, []uint{1}, "其他名", 301, t0.Add(6*time.Minute)); err == nil {
		t.Fatal("approver same as applicant must be rejected")
	}
	// 审批人与最新合格测试操作人同人（UID 与 大小写姓名兜底）-> 拦截
	if err := ApproveCert(db, cert.ID, []uint{1}, "其他名", 306, t0.Add(6*time.Minute)); err == nil {
		t.Fatal("approver same UID as latest balance operator must be rejected")
	}
	if err := ApproveCert(db, cert.ID, []uint{1}, "  FRANK ", 399, t0.Add(6*time.Minute)); err == nil {
		t.Fatal("approver same name as latest balance operator must be rejected")
	}

	// 8. 合规异人审批授牌成功，且计划更新为已达标
	if err := ApproveCert(db, cert.ID, []uint{1}, "审批人Bob", 302, t0.Add(6*time.Minute)); err != nil {
		t.Fatalf("valid cert approve failed: %v", err)
	}
	var gotCert SavingCert
	if err := db.First(&gotCert, cert.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotCert.Status != CertStatusApproved || gotCert.ApproverUserID != 302 || gotCert.ApprovedAt == nil {
		t.Fatalf("unexpected approved cert: %+v", gotCert)
	}
	var gotPlan BalancePlan
	if err := db.First(&gotPlan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPlan.Status != PlanStatusCompliant {
		t.Fatalf("expected plan status %s, got %s", PlanStatusCompliant, gotPlan.Status)
	}
}

func TestFutureTestedAtAndHTTPDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	plan := seedPlan(t, db, 1, "PL-TIME-1", 10.0)

	// Engine 层拦截 > now + 1m 的未来 testedAt
	future := now.Add(2 * time.Minute)
	err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-FUT-1",
		SupplyM3: 1000, BilledM3: 950, TestedAt: &future,
		Operator: "测试员", OperatorUserID: 51,
	}, now)
	if err == nil {
		t.Fatal("future testedAt (> now + 1m) must be rejected")
	}

	// HTTP 层专用 DTO 防伪造验证
	gin.SetMode(gin.TestMode)
	if err := db.Create(&model.User{Base: model.Base{ID: 60}, Username: "wa_op", Name: "水务测试专员"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	g := r.Group("/api/biz/t79-water-audit", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 60, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造计划 ID/Status/Creator
	planBody := `{"id":888,"plantId":1,"planCode":"DTO-PL-1","planName":"防伪造测试计划","periodMonth":"2026-06","maxLeakPct":10,"status":"已达标","creator":"伪造制单人"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-water-audit/plans", bytes.NewBufferString(planBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected plan status %d: %s", w.Code, w.Body.String())
	}
	var pResp struct {
		Data BalancePlan `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pResp); err != nil {
		t.Fatal(err)
	}
	if pResp.Data.ID == 888 || pResp.Data.Status != PlanStatusTesting || pResp.Data.Creator != "水务测试专员" {
		t.Fatalf("plan DTO forgery not blocked: %+v", pResp.Data)
	}

	// 2. 伪造测试记录 LeakPct/Passed/Status/TestedAt(2099)/Operator
	balBody := fmt.Sprintf(`{"id":777,"plantId":1,"planId":%d,"recordNo":"DTO-BAL-1","supplyM3":10000,"billedM3":8000,"leakPct":1.0,"passed":true,"status":"合格","testedAt":"2099-01-01T00:00:00Z","operator":"伪造操作人"}`, pResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-water-audit/balances", bytes.NewBufferString(balBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected balance status %d: %s", w.Code, w.Body.String())
	}
	var bResp struct {
		Data BalanceRecord `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &bResp); err != nil {
		t.Fatal(err)
	}
	if bResp.Data.ID == 777 || bResp.Data.LeakPct != 20.0 || bResp.Data.Passed || bResp.Data.Status != BalanceStatusExceeded || bResp.Data.Operator != "水务测试专员" || bResp.Data.TestedAt == nil || bResp.Data.TestedAt.Year() >= 2099 {
		t.Fatalf("balance DTO forgery not blocked: %+v", bResp.Data)
	}

	// 3. 伪造漏点 Status/Reviewer 与伪造评定 Status/Approver
	leakBody := fmt.Sprintf(`{"plantId":1,"planId":%d,"leakNo":"DTO-LK-1","leakType":"物理暗漏","location":"阀门井","status":"已销号","reviewer":"伪造复核人"}`, pResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-water-audit/leaks", bytes.NewBufferString(leakBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected leak status %d: %s", w.Code, w.Body.String())
	}
	var lResp struct {
		Data LeakRectify `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &lResp); err != nil {
		t.Fatal(err)
	}
	if lResp.Data.Status != LeakStatusOpen || lResp.Data.Reviewer != "" || lResp.Data.Creator != "水务测试专员" {
		t.Fatalf("leak DTO forgery not blocked: %+v", lResp.Data)
	}

	certBody := fmt.Sprintf(`{"plantId":1,"planId":%d,"certNo":"DTO-CERT-1","status":"已授牌","approver":"伪造审批人"}`, pResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-water-audit/certs", bytes.NewBufferString(certBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected cert status %d: %s", w.Code, w.Body.String())
	}
	var cResp struct {
		Data SavingCert `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cResp); err != nil {
		t.Fatal(err)
	}
	if cResp.Data.Status != CertStatusPending || cResp.Data.Approver != "" || cResp.Data.Applicant != "水务测试专员" {
		t.Fatalf("cert DTO forgery not blocked: %+v", cResp.Data)
	}
}

func TestPlantScopeIsolationAndEmptyScopeBehavior(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 70}, Username: "u70", Name: "非空范围员"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 71}, Username: "u71", Name: "空范围员"}).Error; err != nil {
		t.Fatal(err)
	}

	p1 := seedPlan(t, db, 1, "SCOPE-P1", 10.0)
	p2 := seedPlan(t, db, 2, "SCOPE-P2", 10.0)

	// 1. 非 admin 空范围：GET 走 1 = 0 返回空列表，POST/PUT 严格返回 403
	rEmpty := gin.New()
	gEmpty := rEmpty.Group("/api/biz/t79-water-audit", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 71, Role: "operator", PlantIDs: []uint{}})
		ctx.Next()
	})
	Register(gEmpty, db)

	w := httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-water-audit/plans", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("empty scope GET expected 200 empty list (1=0), got %d: %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data struct {
			List []BalancePlan `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("empty scope GET expected 0 rows, got %d", len(listResp.Data.List))
	}

	// 空范围 POST 严格返回 403
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t79-water-audit/plans", `{"plantId":1,"planCode":"E1","planName":"N","periodMonth":"2026-04","maxLeakPct":10}`},
		{http.MethodPost, "/api/biz/t79-water-audit/balances", fmt.Sprintf(`{"plantId":1,"planId":%d,"recordNo":"EB1","supplyM3":100,"billedM3":95}`, p1.ID)},
		{http.MethodPost, "/api/biz/t79-water-audit/leaks", fmt.Sprintf(`{"plantId":1,"planId":%d,"leakNo":"EL1","leakType":"物理暗漏","location":"X"}`, p1.ID)},
		{http.MethodPut, "/api/biz/t79-water-audit/leaks/1/close", `{"reviewNote":"ok"}`},
		{http.MethodPost, "/api/biz/t79-water-audit/certs", fmt.Sprintf(`{"plantId":1,"planId":%d,"certNo":"EC1"}`, p1.ID)},
		{http.MethodPut, "/api/biz/t79-water-audit/certs/1/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. 厂站 1 用户查询只见厂站 1，指定 plantId=2 返回 403
	rP1 := gin.New()
	gP1 := rP1.Group("/api/biz/t79-water-audit", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 70, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(gP1, db)

	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-water-audit/plans", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("p1 GET expected 200, got %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].PlantID != 1 {
		t.Fatalf("p1 should only see plant 1, got %+v", listResp.Data.List)
	}

	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-water-audit/plans?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query expected 403, got %d", w.Code)
	}

	// 3. 关联 PlanID 跨厂站校验（厂站 1 提交但引用厂站 2 的 PlanID -> 必须拒绝）
	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: p2.ID, RecordNo: "X-BAL-1", SupplyM3: 1000, BilledM3: 950,
		Operator: "操作员", OperatorUserID: 70,
	}, time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant planId balance expected ErrRecordNotFound, got %v", err)
	}
	if err := CreateLeak(db, &LeakRectify{
		PlantID: 1, PlanID: p2.ID, LeakNo: "X-LK-1", LeakType: LeakTypePhysical, Location: "X",
		Creator: "巡检员", CreatorUserID: 70,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant planId leak expected ErrRecordNotFound, got %v", err)
	}
	if err := CreateCert(db, &SavingCert{
		PlantID: 1, PlanID: p2.ID, CertNo: "X-CERT-1", Applicant: "申请人", ApplicantUserID: 70,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant planId cert expected ErrRecordNotFound, got %v", err)
	}
}

func TestConcurrentCloseLeakAndApproveCertRaceSafe(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	plan := seedPlan(t, db, 1, "PL-CONC-1", 10.0)

	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "BAL-CONC-1",
		SupplyM3: 50000, BilledM3: 46500, Operator: "测试员甲", OperatorUserID: 501,
	}, now); err != nil {
		t.Fatal(err)
	}

	leak := LeakRectify{
		PlantID: 1, PlanID: plan.ID, LeakNo: "LK-CONC-1",
		LeakType: LeakTypeApparent, Location: "主干管DN500电磁流量计井",
		Creator: "登记人乙", CreatorUserID: 502,
	}
	if err := CreateLeak(db, &leak); err != nil {
		t.Fatal(err)
	}

	// 并发异人销号同一漏点：仅允许 1 次成功
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	closeOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := CloseLeak(db, leak.ID, []uint{1}, fmt.Sprintf("复核人%d", idx), uint(600+idx), "复测合格", time.Now()); err == nil {
				mu.Lock()
				closeOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if closeOK != 1 {
		t.Fatalf("expected exactly 1 concurrent leak close success, got %d", closeOK)
	}

	// 为同一计划并发审批两张待评定授牌单：仅允许总计 1 次成功
	cert1 := SavingCert{PlantID: 1, PlanID: plan.ID, CertNo: "CERT-CONC-1", Applicant: "申请人丙", ApplicantUserID: 503}
	cert2 := SavingCert{PlantID: 1, PlanID: plan.ID, CertNo: "CERT-CONC-2", Applicant: "申请人丙", ApplicantUserID: 503}
	if err := CreateCert(db, &cert1); err != nil {
		t.Fatal(err)
	}
	if err := CreateCert(db, &cert2); err != nil {
		t.Fatal(err)
	}

	approveOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			targetID := cert1.ID
			if idx%2 == 1 {
				targetID = cert2.ID
			}
			if err := ApproveCert(db, targetID, []uint{1}, fmt.Sprintf("审批专家%d", idx), uint(700+idx), time.Now()); err == nil {
				mu.Lock()
				approveOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("expected exactly 1 concurrent cert approval success per plan, got %d", approveOK)
	}

	var approvedCnt int64
	if err := db.Model(&SavingCert{}).Where("plan_id = ? AND status = ?", plan.ID, CertStatusApproved).Count(&approvedCnt).Error; err != nil {
		t.Fatal(err)
	}
	if approvedCnt != 1 {
		t.Fatalf("expected 1 approved cert in db, got %d", approvedCnt)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "第一净水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "第二净水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&BalancePlan{}, 4},
		{&BalanceRecord{}, 4},
		{&LeakRectify{}, 4},
		{&SavingCert{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据的父子前置态合法性：待评定评定单可直接由异人审批授牌通过
	var pendingCert SavingCert
	if err := db.Where("status = ?", CertStatusPending).First(&pendingCert).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveCert(db, pendingCert.ID, []uint{pendingCert.PlantID}, "市节水办评审员", 8888, time.Now()); err != nil {
		t.Fatalf("demo pending cert should pass all preconditions for dual-sign approval, got err: %v", err)
	}

	// 删除最小厂站后新增高 ID 厂站再重跑 PolishDemoData，基于 P%02d 主键不撞 1062 且幂等
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 9}, OrgID: 109, Name: "第三净水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData after plant shift failed: %v", err)
		}
	}
}

func TestT79AuditRegressionsWaterAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().Truncate(time.Second)

	if err := db.Create(&model.User{Base: model.Base{ID: 701}, Username: "wa_u1", Name: "水务甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 702}, Username: "wa_u2", Name: "水务乙"}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. P0-7: sameActor uid==0 fail-closed & 建单/双签拒绝 uid==0
	if !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when uid == 0")
	}
	if err := CreatePlan(db, &BalancePlan{
		PlantID: 1, PlanCode: "WA-UID0", PlanName: "匿名计划", PeriodMonth: "2026-04",
		MaxLeakPct: 10, Creator: "匿名", CreatorUserID: 0,
	}); err == nil {
		t.Fatal("CreatePlan with uid==0 must be rejected")
	}

	// 2. P1-2: 0.001 舍入归零与 1e308 溢出拦截
	if err := CreatePlan(db, &BalancePlan{
		PlantID: 1, PlanCode: "WA-TINY", PlanName: "极小阈值", PeriodMonth: "2026-04",
		MaxLeakPct: 0.001, Creator: "水务甲", CreatorUserID: 701,
	}); err == nil {
		t.Fatal("CreatePlan with MaxLeakPct=0.001 rounding to 0 must be rejected")
	}
	plan := seedPlan(t, db, 1, "WA-REG-PL1", 10.0)
	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "WA-TINY-BAL",
		SupplyM3: 0.001, BilledM3: 0, Operator: "水务甲", OperatorUserID: 701,
	}, now); err == nil {
		t.Fatal("CreateBalance with SupplyM3=0.001 rounding to 0 must be rejected")
	}
	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "WA-INF-BAL",
		SupplyM3: 1e308, BilledM3: 0, Operator: "水务甲", OperatorUserID: 701,
	}, now); err == nil {
		t.Fatal("CreateBalance with SupplyM3=1e308 must be rejected")
	}
	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "WA-UID0-BAL",
		SupplyM3: 1000, BilledM3: 950, Operator: "匿名", OperatorUserID: 0,
	}, now); err == nil {
		t.Fatal("CreateBalance with uid==0 must be rejected")
	}

	// 3. P1-3: 空范围写操作即使带畸形 JSON 或非法 ID 也必须优先返 403
	rEmpty := gin.New()
	gEmpty := rEmpty.Group("/api/biz/t79-water-audit", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{}})
		c.Next()
	})
	Register(gEmpty, db)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t79-water-audit/plans", `{bad-json`},
		{http.MethodPost, "/api/biz/t79-water-audit/balances", `{bad-json`},
		{http.MethodPost, "/api/biz/t79-water-audit/leaks", `{bad-json`},
		{http.MethodPut, "/api/biz/t79-water-audit/leaks/abc/close", `{bad-json`},
		{http.MethodPost, "/api/biz/t79-water-audit/certs", `{bad-json`},
		{http.MethodPut, "/api/biz/t79-water-audit/certs/abc/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 first, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 4. P0-1: PUT closeLeak & approveCert 带 ?plantId=abc 写后回读必须成功 200
	if err := CreateBalance(db, &BalanceRecord{
		PlantID: 1, PlanID: plan.ID, RecordNo: "WA-REG-BAL1",
		SupplyM3: 10000, BilledM3: 9400, Operator: "第三方检测员", OperatorUserID: 703,
	}, now); err != nil {
		t.Fatal(err)
	}
	leak := LeakRectify{
		PlantID: 1, PlanID: plan.ID, LeakNo: "WA-REG-LK1",
		LeakType: LeakTypePhysical, Location: "主干管", Creator: "水务甲", CreatorUserID: 701,
	}
	if err := CreateLeak(db, &leak); err != nil {
		t.Fatal(err)
	}
	cert := SavingCert{
		PlantID: 1, PlanID: plan.ID, CertNo: "WA-REG-CERT1",
		Applicant: "水务甲", ApplicantUserID: 701,
	}
	if err := CreateCert(db, &cert); err != nil {
		t.Fatal(err)
	}
	if err := CloseLeak(db, leak.ID, []uint{1}, "水务乙", 0, "ok", now); err == nil {
		t.Fatal("CloseLeak with uid==0 must be rejected")
	}
	if err := ApproveCert(db, cert.ID, []uint{1}, "水务乙", 0, now); err == nil {
		t.Fatal("ApproveCert with uid==0 must be rejected")
	}

	r := gin.New()
	g := r.Group("/api/biz/t79-water-audit", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 702, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g, db)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-water-audit/leaks/%d/close?plantId=abc", leak.ID), bytes.NewBufferString(`{"reviewNote":"复核销号"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT closeLeak with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-water-audit/certs/%d/approve?plantId=abc", cert.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approveCert with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
