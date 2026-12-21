package supplierperf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func seedVendor(t *testing.T, db *gorm.DB, status string) VendorProfile {
	t.Helper()
	v := VendorProfile{PlantID: 1, VendorCode: "V-" + status, VendorName: "水务供应商", Category: "药剂", Grade: "A", Status: status}
	if e := db.Create(&v).Error; e != nil {
		t.Fatal(e)
	}
	return v
}
func TestEvalRecalculatesAndDowngrades(t *testing.T) {
	db := testDB(t)
	v := seedVendor(t, db, "正常准入")
	r := QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "E1", Quarter: "2026-Q4", QualityScore: 50, DeliveryScore: 50, ServiceScore: 50, TotalScore: 100, GradeResult: "A"}
	if e := createEval(db, &r); e != nil {
		t.Fatal(e)
	}
	if r.TotalScore != 50 || r.GradeResult != "D" {
		t.Fatalf("server result = %v/%s", r.TotalScore, r.GradeResult)
	}
	var got VendorProfile
	_ = db.First(&got, v.ID).Error
	if got.Status != "黑名单冻结" {
		t.Fatalf("status=%s", got.Status)
	}
	v2 := VendorProfile{PlantID: 1, VendorCode: "V-watch", VendorName: "另一供应商", Category: "设备", Status: "正常准入"}
	if e := db.Create(&v2).Error; e != nil {
		t.Fatal(e)
	}
	e2 := QuarterlyEval{PlantID: 1, VendorID: v2.ID, EvalNo: "E2", Quarter: "2026-Q4", QualityScore: 70, DeliveryScore: 70, ServiceScore: 70}
	if e := createEval(db, &e2); e != nil {
		t.Fatal(e)
	}
	got = VendorProfile{}
	if e := db.First(&got, v2.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.Status != "观察降级" || got.Grade != "C" {
		t.Fatalf("watch status/grade=%s/%s", got.Status, got.Grade)
	}
}
func TestEvalScoreBoundsAndTimestamp(t *testing.T) {
	db := testDB(t)
	v := seedVendor(t, db, "正常准入")
	r := QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "bad", Quarter: "2026-Q4", QualityScore: 101}
	if createEval(db, &r) == nil {
		t.Fatal("out of range accepted")
	}
	if createEval(db, &QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "   ", Quarter: "2026-Q4", QualityScore: 80, DeliveryScore: 80, ServiceScore: 80}) == nil {
		t.Fatal("whitespace evalNo accepted")
	}
	if createEval(db, &QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "E-EMPTY-Q", Quarter: "   ", QualityScore: 80, DeliveryScore: 80, ServiceScore: 80}) == nil {
		t.Fatal("whitespace quarter accepted")
	}
	future := time.Now().Add(2 * time.Minute)
	r = QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "future", Quarter: "2026-Q4", QualityScore: 90, DeliveryScore: 90, ServiceScore: 90, EvaluatedAt: &future}
	if createEval(db, &r) == nil {
		t.Fatal("future timestamp accepted")
	}
}
func TestBlacklistExpiryIdentityAndScope(t *testing.T) {
	db := testDB(t)
	v := seedVendor(t, db, "黑名单冻结")
	until := time.Now().Add(time.Hour)
	b := VendorBlacklist{PlantID: 1, VendorID: v.ID, CaseNo: "B1", Applicant: "Alice", ApplicantUserID: 7, Status: "冻结中", BannedUntil: &until}
	if e := db.Create(&b).Error; e != nil {
		t.Fatal(e)
	}
	if e := releaseBlacklist(db, b.ID, []uint{1}, "Bob", 8, time.Now()); e == nil {
		t.Fatal("early release accepted")
	}
	past := time.Now().Add(-time.Hour)
	_ = db.Model(&b).Update("banned_until", past).Error
	if e := releaseBlacklist(db, b.ID, []uint{1}, "ALICE", 8, time.Now()); e == nil {
		t.Fatal("same name accepted")
	}
	if e := releaseBlacklist(db, b.ID, []uint{1}, "Bob", 8, time.Now()); e != nil {
		t.Fatal(e)
	}
	var got VendorProfile
	_ = db.First(&got, v.ID).Error
	if got.Status != "观察降级" {
		t.Fatalf("status=%s", got.Status)
	}
	if e := releaseBlacklist(db, b.ID, []uint{2}, "Carol", 9, time.Now()); e == nil {
		t.Fatal("cross plant accepted")
	}
}
func TestClaimVoucherAndConcurrentSettle(t *testing.T) {
	db := testDB(t)
	v := seedVendor(t, db, "正常准入")
	c := QualityClaim{PlantID: 1, VendorID: v.ID, ClaimNo: "C1", Proposer: "Owner", ProposerUserID: 11, Status: "待核销"}
	if e := db.Create(&c).Error; e != nil {
		t.Fatal(e)
	}
	if e := settleClaim(db, c.ID, []uint{1}, "", "Reviewer", 12, time.Now()); e == nil {
		t.Fatal("empty voucher accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if settleClaim(db, c.ID, []uint{1}, "PAY-1", "Reviewer", 12, time.Now()) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("successful settlements=%d", ok)
	}
}
func TestAuthorizationNilAndCrossPlant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{db}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("missing scope gave access")
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("non-admin nil scope gave access")
	}
	if h.authorized(ctx, 1) {
		t.Fatal("non-admin nil scope authorized plant")
	}
	if _, e := h.query(ctx, &VendorProfile{}); e == nil {
		t.Fatal("non-admin nil scope query was accepted")
	} else {
		var re requestError
		if !errors.As(e, &re) || re.code != 403 {
			t.Fatalf("expected 403, got %v", e)
		}
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if h.authorized(ctx, 2) {
		t.Fatal("cross plant authorized")
	}
	ctx.Request = httptest.NewRequest("GET", "/?plantId=2", nil)
	if _, e := h.query(ctx, &VendorProfile{}); e == nil {
		t.Fatal("cross plant query was accepted")
	} else {
		var re requestError
		if !errors.As(e, &re) || re.code != 403 {
			t.Fatalf("expected cross plant 403, got %v", e)
		}
	}
}
func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "水厂一"}).Error; e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	for _, x := range []struct {
		m any
		n int64
	}{{&VendorProfile{}, 1}, {&QuarterlyEval{}, 1}, {&VendorBlacklist{}, 1}, {&QualityClaim{}, 1}} {
		var n int64
		_ = db.Model(x.m).Count(&n).Error
		if n != x.n {
			t.Fatalf("%T count=%d", x.m, n)
		}
	}
	var demoVendor VendorProfile
	_ = db.First(&demoVendor).Error
	if demoVendor.Status != "黑名单冻结" {
		t.Fatalf("demo vendor status should match frozen blacklist, got %s", demoVendor.Status)
	}
	var demoEval QuarterlyEval
	_ = db.First(&demoEval).Error
	now := time.Now()
	wantQuarter := fmt.Sprintf("%d-Q%d", now.Year(), (int(now.Month())-1)/3+1)
	if demoEval.Quarter != wantQuarter {
		t.Fatalf("demo eval quarter=%s want=%s", demoEval.Quarter, wantQuarter)
	}
}

func TestAuditBlacklistFutureMultiFreezeAndInvalidQueryNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "applicant", Name: "申请人"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 102}, Username: "reviewer", Name: "复核人"}).Error
	v := seedVendor(t, db, "正常准入")

	var curScope *mw.Scope
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if curScope != nil {
			c.Set("sw.scope", curScope)
		}
		c.Next()
	})
	Register(router.Group("/api/biz/t75-supplier-perf"), db)

	doJSON := func(method, path string, payload any) *httptest.ResponseRecorder {
		var body []byte
		if payload != nil {
			body, _ = json.Marshal(payload)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	past := time.Now().Add(-time.Hour)
	if rec := doJSON(http.MethodPost, "/api/biz/t75-supplier-perf/blacklists", map[string]any{
		"plantId": 1, "vendorId": v.ID, "caseNo": "BL-PAST", "reason": "过去时间测试", "bannedUntil": past,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("past bannedUntil expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	future := time.Now().Add(48 * time.Hour)
	if rec := doJSON(http.MethodPost, "/api/biz/t75-supplier-perf/blacklists", map[string]any{
		"plantId": 1, "vendorId": v.ID, "caseNo": "   ", "reason": "不良行为", "bannedUntil": future,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty caseNo expected 400, got %d", rec.Code)
	}
	if rec := doJSON(http.MethodPost, "/api/biz/t75-supplier-perf/blacklists", map[string]any{
		"plantId": 1, "vendorId": v.ID, "caseNo": "BL-NO-REASON", "reason": "   ", "bannedUntil": future,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty reason expected 400, got %d", rec.Code)
	}

	rec1 := doJSON(http.MethodPost, "/api/biz/t75-supplier-perf/blacklists", map[string]any{
		"plantId": 1, "vendorId": v.ID, "caseNo": "BL-FUT-1", "reason": "第一次违规", "bannedUntil": future,
	})
	if rec1.Code != http.StatusOK {
		t.Fatalf("future bannedUntil 1 failed %d: %s", rec1.Code, rec1.Body.String())
	}
	rec2 := doJSON(http.MethodPost, "/api/biz/t75-supplier-perf/blacklists", map[string]any{
		"plantId": 1, "vendorId": v.ID, "caseNo": "BL-FUT-2", "reason": "第二次违规", "bannedUntil": future,
	})
	if rec2.Code != http.StatusOK {
		t.Fatalf("future bannedUntil 2 failed %d: %s", rec2.Code, rec2.Body.String())
	}

	var b1, b2 VendorBlacklist
	_ = db.Where("case_no = ?", "BL-FUT-1").First(&b1).Error
	_ = db.Where("case_no = ?", "BL-FUT-2").First(&b2).Error
	expired := time.Now().Add(-time.Minute)
	_ = db.Model(&b1).Update("banned_until", expired).Error

	// 非 admin 空范围 PUT 严格返回 403
	curScope = &mw.Scope{UserID: 102, Role: "operator", PlantIDs: nil}
	if rec := doJSON(http.MethodPut, fmt.Sprintf("/api/biz/t75-supplier-perf/blacklists/%d/release", b1.ID), map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("empty scope release expected 403, got %d", rec.Code)
	}
	if rec := doJSON(http.MethodPut, "/api/biz/t75-supplier-perf/claims/1/settle", map[string]any{"voucherNo": "V1"}); rec.Code != http.StatusForbidden {
		t.Fatalf("empty scope settle expected 403, got %d", rec.Code)
	}

	// 解除第一条黑名单（带 ?plantId=abc 不 panic），因第二条仍冻结中，供应商保持黑名单冻结
	curScope = &mw.Scope{UserID: 102, Role: "operator", PlantIDs: []uint{1}}
	if rec := doJSON(http.MethodPut, fmt.Sprintf("/api/biz/t75-supplier-perf/blacklists/%d/release?plantId=abc", b1.ID), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("release b1 with bogus plantId expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var gotVendor VendorProfile
	_ = db.First(&gotVendor, v.ID).Error
	if gotVendor.Status != "黑名单冻结" {
		t.Fatalf("vendor unfrozen prematurely while b2 still frozen: status=%s", gotVendor.Status)
	}
	if checkAward(db, []uint{1}, v.ID) == nil {
		t.Fatal("vendor with remaining frozen blacklist should not be eligible for award")
	}

	// 第二条到期并解除后，供应商恢复观察降级
	_ = db.Model(&b2).Update("banned_until", expired).Error
	if rec := doJSON(http.MethodPut, fmt.Sprintf("/api/biz/t75-supplier-perf/blacklists/%d/release?plantId=abc", b2.ID), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("release b2 failed %d: %s", rec.Code, rec.Body.String())
	}
	gotVendor = VendorProfile{}
	_ = db.First(&gotVendor, v.ID).Error
	if gotVendor.Status != "观察降级" {
		t.Fatalf("expected 观察降级 after all blacklists released, got %s", gotVendor.Status)
	}

	// settle 带 ?plantId=abc 同样不 panic
	claim := QualityClaim{PlantID: 1, VendorID: v.ID, ClaimNo: "CL-NOPANIC", ClaimAmountYuan: 100, Proposer: "申请人", ProposerUserID: 101, Status: "待核销"}
	_ = db.Create(&claim).Error
	if rec := doJSON(http.MethodPut, fmt.Sprintf("/api/biz/t75-supplier-perf/claims/%d/settle?plantId=abc", claim.ID), map[string]any{"voucherNo": "VC-001"}); rec.Code != http.StatusOK {
		t.Fatalf("settle with bogus plantId expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
