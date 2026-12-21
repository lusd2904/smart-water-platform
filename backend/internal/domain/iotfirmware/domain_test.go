package iotfirmware

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func usable(db *gorm.DB, plant uint) FirmwarePackage {
	p := FirmwarePackage{PlantID: plant, PkgCode: fmt.Sprintf("PKG-%d", plant), DeviceModel: "终端A", Version: "1.0", Sha256Hex: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Status: "已可用"}
	db.Create(&p)
	return p
}
func rollout(db *gorm.DB, plant uint, status string) OtaRollout {
	p := usable(db, plant)
	r := OtaRollout{PlantID: plant, PackageID: p.ID, RolloutNo: fmt.Sprintf("RUN-%d", plant), GrayPct: 10, TotalDevices: 20, Status: status}
	db.Create(&r)
	return r
}
func TestGatesAndLifecycle(t *testing.T) {
	db := testDB(t)
	bad := FirmwarePackage{PlantID: 1, PkgCode: "bad", Sha256Hex: "xyz"}
	if CreatePackage(db, &bad) == nil {
		t.Fatal("invalid SHA accepted")
	}
	pending := FirmwarePackage{PlantID: 1, PkgCode: "pending", DeviceModel: "x", Version: "1", Sha256Hex: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Status: "已可用"}
	if e := CreatePackage(db, &pending); e != nil {
		t.Fatal(e)
	}
	if pending.Status != "待审核" {
		t.Fatal(pending.Status)
	}
	r := OtaRollout{PlantID: 1, PackageID: pending.ID, RolloutNo: "pending-run", GrayPct: 10}
	if CreateRollout(db, &r) == nil {
		t.Fatal("pending package accepted")
	}
	p := usable(db, 2)
	r = OtaRollout{PlantID: 2, PackageID: p.ID, RolloutNo: "too-gray", GrayPct: 21}
	if CreateRollout(db, &r) == nil {
		t.Fatal("large gray accepted")
	}
	r = rollout(db, 3, "灰度中")
	for i := 0; i < 5; i++ {
		j := DeviceOtaJob{PlantID: 3, RolloutID: r.ID, DeviceCode: fmt.Sprintf("d-%d", i), Result: "失败"}
		if e := RecordJob(db, &j); e != nil {
			t.Fatal(e)
		}
	}
	var got OtaRollout
	db.First(&got, r.ID)
	if got.Status != "熔断暂停" || got.FailRatePct != 100 {
		t.Fatalf("not fused: %+v", got)
	}
	if ExpandRollout(db, r.ID, []uint{3}) == nil {
		t.Fatal("fused rollout expanded")
	}
}
func TestConcurrentCountsAndRollback(t *testing.T) {
	db := testDB(t)
	r := rollout(db, 1, "灰度中")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			j := DeviceOtaJob{PlantID: 1, RolloutID: r.ID, DeviceCode: fmt.Sprintf("d-%02d", i), Result: "成功"}
			if e := RecordJob(db, &j); e != nil {
				t.Errorf("job: %v", e)
			}
		}(i)
	}
	wg.Wait()
	var got OtaRollout
	db.First(&got, r.ID)
	var count int64
	db.Model(&DeviceOtaJob{}).Count(&count)
	if got.SuccessCount != 20 || count != 20 {
		t.Fatalf("lost counts row=%d jobs=%d", got.SuccessCount, count)
	}
	b := FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "RB-1", Applicant: "Alice", ApplicantUserID: 11, Status: "待审批"}
	db.Create(&b)
	if ApproveRollback(db, b.ID, []uint{1}, "ALICE", 12) == nil {
		t.Fatal("same-name actor approved")
	}
	if e := ApproveRollback(db, b.ID, []uint{1}, "Bob", 12); e != nil {
		t.Fatal(e)
	}
	db.First(&got, r.ID)
	var p FirmwarePackage
	db.First(&p, r.PackageID)
	db.First(&b, b.ID)
	if got.Status != "已回滚" || p.Status != "已锁定" || b.Status != "已执行" || b.ExecutedAt == nil {
		t.Fatalf("rollback not atomic: %+v %+v %+v", got, p, b)
	}
	r = rollout(db, 2, "灰度中")
	if e := ExpandRollout(db, r.ID, []uint{1}); e == nil {
		t.Fatal("cross-plant expansion allowed")
	}
}
func TestScopeAndDemoIdempotence(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty scope allowed")
	}
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("INSERT INTO plants(id) VALUES (1)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var a int64
	db.Model(&FirmwarePackage{}).Count(&a)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var b int64
	db.Model(&FirmwarePackage{}).Count(&b)
	if a == 0 || a != b {
		t.Fatalf("not idempotent %d %d", a, b)
	}
}

func TestHTTPPlantScopeFailsClosed(t *testing.T) {
	db := testDB(t)
	h := &Handler{DB: db}
	for _, tc := range []struct {
		name, query string
		scope       *mw.Scope
	}{
		{"missing scope", "", nil},
		{"ordinary user without plants", "", &mw.Scope{Role: "operator", PlantIDs: nil}},
		{"cross plant filter", "?plantId=2", &mw.Scope{Role: "operator", PlantIDs: []uint{1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/packages"+tc.query, nil)
			if tc.scope != nil {
				c.Set("sw.scope", tc.scope)
			}
			h.packages(c)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestAuditDuplicateRollbackValidationAndPutScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	p := usable(db, 1)
	if CreateRollout(db, &OtaRollout{PlantID: 1, PackageID: p.ID, RolloutNo: "NEG-DEV", GrayPct: 10, TotalDevices: -1}) == nil {
		t.Fatal("negative totalDevices accepted")
	}
	r := OtaRollout{PlantID: 1, PackageID: p.ID, RolloutNo: "RUN-DUP-RB", GrayPct: 10, TotalDevices: 10}
	if e := CreateRollout(db, &r); e != nil {
		t.Fatal(e)
	}
	if CreateRollback(db, &FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "   ", Reason: "故障"}) == nil {
		t.Fatal("whitespace rollbackNo accepted")
	}
	if CreateRollback(db, &FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "RB-NO-REASON", Reason: "   "}) == nil {
		t.Fatal("whitespace rollback reason accepted")
	}

	b1 := FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "RB-DUP-1", Reason: "灰度异常一", Applicant: "Alice", ApplicantUserID: 11}
	b2 := FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "RB-DUP-2", Reason: "灰度异常二", Applicant: "Alice", ApplicantUserID: 11}
	if e := CreateRollback(db, &b1); e != nil {
		t.Fatal(e)
	}
	if e := CreateRollback(db, &b2); e != nil {
		t.Fatal(e)
	}
	if e := ApproveRollback(db, b1.ID, []uint{1}, "Bob", 12); e != nil {
		t.Fatal(e)
	}
	if e := ApproveRollback(db, b2.ID, []uint{1}, "Bob", 12); e == nil {
		t.Fatal("duplicate rollback on already rolled-back rollout must be rejected")
	}
	if CreateRollback(db, &FirmwareRollback{PlantID: 1, RolloutID: r.ID, RollbackNo: "RB-DUP-3", Reason: "重复发起"}) == nil {
		t.Fatal("rollback creation on rolled-back rollout must be rejected")
	}
	if CreateRollout(db, &OtaRollout{PlantID: 1, PackageID: p.ID, RolloutNo: "LOCKED-PKG-RUN", GrayPct: 10}) == nil {
		t.Fatal("locked package must reject new rollout")
	}

	// 非 admin 空范围调用所有 PUT 处理器严格返回 403
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 99, Role: "operator", PlantIDs: nil})
		c.Next()
	})
	Register(router.Group("/api/biz/t75-iot-firmware"), db)
	for _, path := range []string{
		"/api/biz/t75-iot-firmware/packages/1/review",
		"/api/biz/t75-iot-firmware/rollouts/1/expand",
		"/api/biz/t75-iot-firmware/rollbacks/1/approve",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, path, nil)
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("PUT %s expected 403 for empty scope, got %d: %s", path, w.Code, w.Body.String())
		}
	}
}
