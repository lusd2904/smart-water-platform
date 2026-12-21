package watertheft

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := testDBSeq.Add(1)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), seq)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedCase(t *testing.T, db *gorm.DB, plantID uint, caseNo string, refused bool, status string) TheftCase {
	t.Helper()
	now := time.Now()
	c := TheftCase{
		PlantID:         plantID,
		CaseNo:          caseNo,
		AccountNo:       "ACC-" + caseNo,
		SuspectName:     "涉事用户-" + caseNo,
		TheftMethod:     "私接旁通",
		EvidenceSummary: "现场照片与流量曲线已固化",
		RefusedRectify:  refused,
		FoundAt:         &now,
		Reporter:        "稽查员甲",
		ReporterUserID:  101,
		Status:          status,
	}
	if err := db.Create(&c).Error; err != nil {
		t.Fatal(err)
	}
	return c
}

func TestScopeIsolationAndEmptyScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二水厂"}).Error

	h := &Handler{DB: db}
	// 无 scope 时无权访问
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/cases", nil)
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("missing scope should return empty plantIDs")
	}
	// 非 admin 空范围返回 403
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if h.authorized(ctx, 1) {
		t.Fatal("non-admin nil scope should not authorize plant")
	}
	if _, err := h.query(ctx, &TheftCase{}); err == nil {
		t.Fatal("non-admin nil scope query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusForbidden {
			t.Fatalf("expected 403, got %v", err)
		}
	}
	// 跨厂站查询返回 403
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if h.authorized(ctx, 2) {
		t.Fatal("cross plant authorized")
	}
	ctx.Request = httptest.NewRequest(http.MethodGet, "/cases?plantId=2", nil)
	if _, err := h.query(ctx, &TheftCase{}); err == nil {
		t.Fatal("cross plant query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusForbidden {
			t.Fatalf("expected 403, got %v", err)
		}
	}
	// 跨厂站关联 CaseID 核定必须被拦截
	c2 := seedCase(t, db, 2, "C-P2", false, CaseStatusFiled)
	a := TheftAssessment{
		PlantID: 1, CaseID: c2.ID, AssessNo: "A-CROSS",
		DiameterMm: 50, FlowVelocityMs: 1.0, DurationHours: 10, UnitPriceYuan: 4, PenaltyRate: 3,
		Creator: "核算员", CreatorUserID: 201,
	}
	if err := CreateAssessment(db, &a, []uint{1}); err == nil {
		t.Fatal("cross plant case assessment should fail")
	}
}

func TestFutureFoundAtRejectedAndHTTPOverridesForgedFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 301}, Username: "inspector1", Name: "稽查员一号"}).Error

	// Engine 层直接拒绝未来发现时间 (> now + 1m)
	future := time.Now().Add(2 * time.Minute)
	bad := TheftCase{
		PlantID: 1, CaseNo: "C-FUT", AccountNo: "ACC-1", SuspectName: "测试户",
		TheftMethod: "磁铁干扰", FoundAt: &future, Reporter: "稽查员一号", ReporterUserID: 301,
	}
	if err := CreateCase(db, &bad, time.Now()); err == nil {
		t.Fatal("future foundAt should be rejected by engine")
	}

	// HTTP 层使用专用 DTO 忽略伪造的 status / foundAt / id / reporter
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 301, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/biz/t78-water-theft"), db)

	body := map[string]any{
		"id":          9999,
		"plantId":     1,
		"caseNo":      "C-HTTP-1",
		"accountNo":   "ACC-HTTP-1",
		"suspectName": "城南洗浴",
		"theftMethod": "倒装水表",
		"status":      CaseStatusClosed,
		"foundAt":     time.Now().Add(24 * time.Hour).Format(time.RFC3339),
		"reporter":    "伪造人员",
	}
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/biz/t78-water-theft/cases", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status %d body=%s", w.Code, w.Body.String())
	}
	var got TheftCase
	if err := db.Where("case_no = ?", "C-HTTP-1").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.ID == 9999 || got.Status != CaseStatusFiled || got.Reporter != "稽查员一号" {
		t.Fatalf("forged fields leaked: %+v", got)
	}
	if got.FoundAt == nil || got.FoundAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("foundAt was not overridden by server: %v", got.FoundAt)
	}
}

func TestAssessmentCalculationAndDualSign(t *testing.T) {
	db := testDB(t)
	tc := seedCase(t, db, 1, "C-ASSESS", false, CaseStatusFiled)
	a := TheftAssessment{
		PlantID: 1, CaseID: tc.ID, AssessNo: "AS-1",
		DiameterMm: 50, FlowVelocityMs: 1.2, DurationHours: 24, UnitPriceYuan: 4.5, PenaltyRate: 3,
		VolumeM3: 1, PenaltyYuan: 1, // 客户端伪造值必须被重算覆盖
		Creator: "Alice", CreatorUserID: 11,
	}
	if err := CreateAssessment(db, &a, []uint{1}); err != nil {
		t.Fatal(err)
	}
	wantVol := httputil.Round2(math.Pi * 0.025 * 0.025 * 1.2 * 24 * 3600)
	wantPenalty := httputil.Round2(wantVol * 4.5 * 3)
	if a.VolumeM3 != wantVol || a.PenaltyYuan != wantPenalty {
		t.Fatalf("got vol=%v penalty=%v, want %v/%v", a.VolumeM3, a.PenaltyYuan, wantVol, wantPenalty)
	}
	// 同 UserID 或忽略大小写同名均不可复核
	if err := ApproveAssessment(db, a.ID, []uint{1}, "Bob", 11, time.Now()); err == nil {
		t.Fatal("same userID approval must fail")
	}
	if err := ApproveAssessment(db, a.ID, []uint{1}, "  alice ", 12, time.Now()); err == nil {
		t.Fatal("same name (case-insensitive) approval must fail")
	}
	if err := ApproveAssessment(db, a.ID, []uint{1}, "Bob", 12, time.Now()); err != nil {
		t.Fatal(err)
	}
	var updatedCase TheftCase
	_ = db.First(&updatedCase, tc.ID).Error
	if updatedCase.Status != CaseStatusPending {
		t.Fatalf("case status=%s, want %s", updatedCase.Status, CaseStatusPending)
	}
}

func TestReferralThresholdGateAndConcurrentApprove(t *testing.T) {
	db := testDB(t)
	// 小额且未拒改案件禁止移送
	smallCase := seedCase(t, db, 1, "C-SMALL", false, CaseStatusFiled)
	smallAssess := TheftAssessment{
		PlantID: 1, CaseID: smallCase.ID, AssessNo: "AS-SMALL",
		DiameterMm: 25, FlowVelocityMs: 1.0, DurationHours: 10, UnitPriceYuan: 4, PenaltyRate: 3,
		Creator: "创建人A", CreatorUserID: 21,
	}
	if err := CreateAssessment(db, &smallAssess, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := ApproveAssessment(db, smallAssess.ID, []uint{1}, "复核人B", 22, time.Now()); err != nil {
		t.Fatal(err)
	}
	if smallAssess.PenaltyYuan >= ReferralMinAmountYuan {
		t.Fatalf("expected small penalty < 10000, got %v", smallAssess.PenaltyYuan)
	}
	refSmall := TheftReferral{
		PlantID: 1, CaseID: smallCase.ID, ReferralNo: "RF-SMALL",
		AgencyName: "水务执法支队", LegalBasis: "条款", Proposer: "法务甲", ProposerUserID: 31,
	}
	if err := CreateReferral(db, &refSmall, []uint{1}); err == nil {
		t.Fatal("small case without refusedRectify must not allow referral")
	}

	// 未达 10000 但拒不整改允许移送，且支持并发异人双签仅成功 1 次
	refuseCase := seedCase(t, db, 1, "C-REFUSE", true, CaseStatusFiled)
	rf := TheftReferral{
		PlantID: 1, CaseID: refuseCase.ID, ReferralNo: "RF-REFUSE",
		AgencyName: "水务执法支队", LegalBasis: "拒不整改强制移送", Proposer: "法务甲", ProposerUserID: 31,
	}
	if err := CreateReferral(db, &rf, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := ApproveReferral(db, rf.ID, []uint{1}, "法务甲", 32, time.Now()); err == nil {
		t.Fatal("same name referral approval must fail")
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := ApproveReferral(db, rf.ID, []uint{1}, "审批领导", uint(40+idx), time.Now()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent referral approvals=%d, want 1", okCount)
	}
	var gotCase TheftCase
	_ = db.First(&gotCase, refuseCase.ID).Error
	if gotCase.Status != CaseStatusReferred {
		t.Fatalf("case status=%s, want %s", gotCase.Status, CaseStatusReferred)
	}
}

func TestRecoveryReceiptDedupAndConcurrentVerifyClose(t *testing.T) {
	db := testDB(t)
	tc := seedCase(t, db, 1, "C-REC", false, CaseStatusFiled)
	a := TheftAssessment{
		PlantID: 1, CaseID: tc.ID, AssessNo: "AS-REC",
		DiameterMm: 50, FlowVelocityMs: 1.0, DurationHours: 20, UnitPriceYuan: 5, PenaltyRate: 2,
		Creator: "创建人1", CreatorUserID: 51,
	}
	if err := CreateAssessment(db, &a, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 未核定的核定单不能登记回单
	rPre := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-PRE",
		AmountYuan: 100, Creator: "出纳A", CreatorUserID: 61,
	}
	if err := CreateRecovery(db, &rPre, []uint{1}); err == nil {
		t.Fatal("unapproved assessment should reject recovery")
	}
	if err := ApproveAssessment(db, a.ID, []uint{1}, "复核人2", 52, time.Now()); err != nil {
		t.Fatal(err)
	}

	// 分两笔缴清，且验证银行回单号唯一防重
	part1 := httputil.Round2(a.PenaltyYuan / 2)
	part2 := httputil.Round2(a.PenaltyYuan - part1)
	r1 := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-DUP-1",
		AmountYuan: part1, Creator: "出纳A", CreatorUserID: 61,
	}
	if err := CreateRecovery(db, &r1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	rDup := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-DUP-1",
		AmountYuan: 10, Creator: "出纳A", CreatorUserID: 61,
	}
	if err := CreateRecovery(db, &rDup, []uint{1}); err == nil {
		t.Fatal("duplicate bank receipt should be rejected")
	}
	// 第一笔同人核销被拦截，异人核销后未足额仍为待追缴
	if err := VerifyRecovery(db, r1.ID, []uint{1}, "出纳A", 61, time.Now()); err == nil {
		t.Fatal("same actor verify must fail")
	}
	if err := VerifyRecovery(db, r1.ID, []uint{1}, "财务主管B", 62, time.Now()); err != nil {
		t.Fatal(err)
	}
	var midCase TheftCase
	_ = db.First(&midCase, tc.ID).Error
	if midCase.Status != CaseStatusPending {
		t.Fatalf("partial recovery should keep case pending, got %s", midCase.Status)
	}

	// 第二笔足额并发核销，仅 1 次成功并自动结案
	r2 := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-DUP-2",
		AmountYuan: part2, Creator: "出纳A", CreatorUserID: 61,
	}
	if err := CreateRecovery(db, &r2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := VerifyRecovery(db, r2.ID, []uint{1}, "财务主管B", uint(70+idx), time.Now()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent recovery verify count=%d, want 1", okCount)
	}
	var finalCase TheftCase
	_ = db.First(&finalCase, tc.ID).Error
	if finalCase.Status != CaseStatusClosed {
		t.Fatalf("full recovery should close case, got %s", finalCase.Status)
	}
}

func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		m any
		n int64
	}{
		{&TheftCase{}, 2},
		{&TheftAssessment{}, 2},
		{&TheftRecovery{}, 2},
		{&TheftReferral{}, 2},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}
}

func TestRegressionT78AuditWaterTheft(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 501}, Username: "u501", Name: "稽查员A"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 502}, Username: "u502", Name: "复核员B"}).Error

	var curScope *mw.Scope
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if curScope != nil {
			c.Set("sw.scope", curScope)
		}
		c.Next()
	})
	Register(r.Group("/api/biz/t78-water-theft"), db)

	// 1. 列表空结果返回 [] 而非 null
	curScope = &mw.Scope{UserID: 502, Role: "operator", PlantIDs: []uint{1}}
	for _, ep := range []string{"/cases", "/assessments", "/recoveries", "/referrals"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t78-water-theft"+ep, nil))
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

	// 2. PUT 入口无权/空范围优先返回 403（而非因无 actor 返回 400）
	curScope = nil
	for _, ep := range []string{"/assessments/1/approve", "/recoveries/1/verify", "/referrals/1/approve"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/biz/t78-water-theft"+ep, nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("PUT %s with nil scope status=%d want 403 body=%s", ep, w.Code, w.Body.String())
		}
	}

	// 3. Round2 后为 0 的水量/金额必须拦截
	if _, _, err := calcAssessmentMetrics(1, 0.0001, 0.01, 1, 1); err == nil {
		t.Fatal("calcAssessmentMetrics accepted volume rounding to 0")
	}

	// 4. 分次追缴总额上限保护（单笔超额、累计超额、两笔并发待核销超额）+ 3 个 PUT 带 ?plantId=abc 写后回读
	curScope = &mw.Scope{UserID: 502, Role: "operator", PlantIDs: []uint{1}}
	tc := seedCase(t, db, 1, "C-OVERPAY", true, CaseStatusFiled)
	a := TheftAssessment{
		PlantID: 1, CaseID: tc.ID, AssessNo: "AS-OVERPAY",
		DiameterMm: 50, FlowVelocityMs: 1.0, DurationHours: 10, UnitPriceYuan: 4, PenaltyRate: 2,
		Creator: "稽查员A", CreatorUserID: 501,
	}
	if err := CreateAssessment(db, &a, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// PUT approveAssessment 带 ?plantId=abc
	wA := httptest.NewRecorder()
	r.ServeHTTP(wA, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t78-water-theft/assessments/%d/approve?plantId=abc", a.ID), nil))
	if wA.Code != http.StatusOK {
		t.Fatalf("approveAssessment ?plantId=abc status=%d body=%s", wA.Code, wA.Body.String())
	}

	// Round2 为 0 的回单金额被拒
	rTiny := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-TINY",
		AmountYuan: 0.001, Creator: "稽查员A", CreatorUserID: 501,
	}
	if err := CreateRecovery(db, &rTiny, []uint{1}); err == nil {
		t.Fatal("CreateRecovery accepted amount rounding to 0")
	}

	// 单笔超过核定违约金被拒
	rOverSingle := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-OVER-1",
		AmountYuan: a.PenaltyYuan + 1, Creator: "稽查员A", CreatorUserID: 501,
	}
	if err := CreateRecovery(db, &rOverSingle, []uint{1}); err == nil {
		t.Fatal("CreateRecovery accepted single amount > penalty")
	}

	// 同时创建两笔各占 60% 的待核销回单，第一笔核销成功，第二笔核销必须因累计超额被拦截
	sixty := httputil.Round2(a.PenaltyYuan * 0.6)
	rec1 := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-60-1",
		AmountYuan: sixty, Creator: "稽查员A", CreatorUserID: 501,
	}
	rec2 := TheftRecovery{
		PlantID: 1, CaseID: tc.ID, AssessmentID: a.ID, BankReceiptNo: "RCPT-60-2",
		AmountYuan: sixty, Creator: "稽查员A", CreatorUserID: 501,
	}
	if err := CreateRecovery(db, &rec1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := CreateRecovery(db, &rec2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 第一笔带 ?plantId=abc 核销成功
	wR1 := httptest.NewRecorder()
	r.ServeHTTP(wR1, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t78-water-theft/recoveries/%d/verify?plantId=abc", rec1.ID), nil))
	if wR1.Code != http.StatusOK {
		t.Fatalf("verifyRecovery ?plantId=abc status=%d body=%s", wR1.Code, wR1.Body.String())
	}
	// 第二笔累计 120% > 100%，VerifyRecovery 必须拦截
	if err := VerifyRecovery(db, rec2.ID, []uint{1}, "复核员B", 502, time.Now()); err == nil {
		t.Fatal("VerifyRecovery allowed cumulative verified amount > penalty")
	}
	var gotRec2 TheftRecovery
	db.First(&gotRec2, rec2.ID)
	if gotRec2.Status != RecoveryStatusPending {
		t.Fatalf("rec2 status=%s want %s", gotRec2.Status, RecoveryStatusPending)
	}

	// PUT approveReferral 带 ?plantId=abc
	rf := TheftReferral{
		PlantID: 1, CaseID: tc.ID, ReferralNo: "RF-Q-01",
		AgencyName: "水务执法支队", LegalBasis: "拒不整改", Proposer: "稽查员A", ProposerUserID: 501,
	}
	if err := CreateReferral(db, &rf, []uint{1}); err != nil {
		t.Fatal(err)
	}
	wRef := httptest.NewRecorder()
	r.ServeHTTP(wRef, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t78-water-theft/referrals/%d/approve?plantId=abc", rf.ID), nil))
	if wRef.Code != http.StatusOK {
		t.Fatalf("approveReferral ?plantId=abc status=%d body=%s", wRef.Code, wRef.Body.String())
	}

	// 5. 唯一键冲突返回 409
	wDup := httptest.NewRecorder()
	reqDup := httptest.NewRequest(http.MethodPost, "/api/biz/t78-water-theft/cases", strings.NewReader(`{"plantId":1,"caseNo":"C-OVERPAY","accountNo":"ACC-DUP","suspectName":"重复案","theftMethod":"私接旁通"}`))
	reqDup.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDup, reqDup)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate case status=%d want 409 body=%s", wDup.Code, wDup.Body.String())
	}
}
