package supplierperf

import (
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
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
	r := QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "E1", QualityScore: 50, DeliveryScore: 50, ServiceScore: 50, TotalScore: 100, GradeResult: "A"}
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
	e2 := QuarterlyEval{PlantID: 1, VendorID: v2.ID, EvalNo: "E2", QualityScore: 70, DeliveryScore: 70, ServiceScore: 70}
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
	r := QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "bad", QualityScore: 101}
	if createEval(db, &r) == nil {
		t.Fatal("out of range accepted")
	}
	future := time.Now().Add(2 * time.Minute)
	r = QuarterlyEval{PlantID: 1, VendorID: v.ID, EvalNo: "future", QualityScore: 90, DeliveryScore: 90, ServiceScore: 90, EvaluatedAt: &future}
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
}
