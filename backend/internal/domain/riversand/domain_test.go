package riversand

import (
	"bytes"
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
	"sync"
	"testing"
	"time"
)

func dbForTest(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.OpenMemorySQLite(t)
	var e error
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestPermitGatesAndConcurrentIssue(t *testing.T) {
	db := dbForTest(t)
	now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	p := SandPermit{PlantID: 1, PermitNo: "许可-01", ApprovedM3: 100, Status: "生效中", ValidFrom: &past, ValidTo: ptrTime(now.Add(time.Hour)), ClosedStart: "06-01", ClosedEnd: "08-31"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	actor := httputil.Actor{UserID: 1, Name: "签发员"}
	mk := func(no string, v float64) TransportManifest {
		return TransportManifest{PlantID: 1, PermitID: p.ID, ManifestNo: no, VolumeM3: v, Carrier: "运砂船", Destination: "东湾堆场"}
	}
	if e := IssueManifest(db, &TransportManifest{PlantID: 1, PermitID: p.ID, ManifestNo: "禁采", VolumeM3: 1, Carrier: "船", Destination: "堆场"}, actor, []uint{1}, now); e == nil {
		t.Fatal("禁采期应拒绝")
	}
	if e := IssueManifest(db, &TransportManifest{PlantID: 1, PermitID: p.ID, ManifestNo: "过期", VolumeM3: 1, Carrier: "船", Destination: "堆场"}, actor, []uint{1}, now.AddDate(1, 0, 0)); e == nil {
		t.Fatal("过期应拒绝")
	}
	p.ClosedStart = "01-01"
	p.ClosedEnd = "01-02"
	if e := db.Save(&p).Error; e != nil {
		t.Fatal(e)
	}
	over := mk("超量", 101)
	if e := IssueManifest(db, &over, actor, []uint{1}, now); e == nil {
		t.Fatal("超量应拒绝")
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if IssueManifest(db, ptrManifest(mk(string(rune('A'+i)), 20)), actor, []uint{1}, now) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 5 {
		t.Fatalf("成功数=%d，期望 5", ok)
	}
	var got SandPermit
	db.First(&got, p.ID)
	if got.UsedM3 != 100 {
		t.Fatalf("累计许可量=%v", got.UsedM3)
	}
}
func ptrTime(t time.Time) *time.Time                     { return &t }
func ptrManifest(m TransportManifest) *TransportManifest { return &m }
func TestShorelineDoubleSignAndClientState(t *testing.T) {
	db := dbForTest(t)
	p := ShorelineProject{PlantID: 1, ProjectNo: "岸线-1", ProjectName: "堤防", ShorelineMeters: 80, Status: "已批复", Approver: "伪造", ApproverUserID: 9}
	if e := CreateShoreline(db, &p); e != nil {
		t.Fatal(e)
	}
	if p.Status != "待审查" || p.ApproverUserID != 0 {
		t.Fatal("客户端状态未清除")
	}
	if e := ReviewShoreline(db, p.ID, []uint{1}, httputil.Actor{UserID: 2, Name: "审查员"}, "通过"); e != nil {
		t.Fatal(e)
	}
	if e := ApproveShoreline(db, p.ID, []uint{1}, httputil.Actor{UserID: 2, Name: "不同姓名"}); e == nil {
		t.Fatal("相同 UserID 应拒绝")
	}
	if e := ApproveShoreline(db, p.ID, []uint{1}, httputil.Actor{UserID: 3, Name: "审查员"}); e == nil {
		t.Fatal("相同姓名应拒绝")
	}
	if e := ApproveShoreline(db, p.ID, []uint{1}, httputil.Actor{UserID: 3, Name: "批准员"}); e == nil {
		t.Fatal("缺洪评文号应拒绝")
	}
	db.Model(&p).Update("flood_eval_doc_no", "洪评〔2026〕1号")
	if e := ApproveShoreline(db, p.ID, []uint{1}, httputil.Actor{UserID: 3, Name: "批准员"}); e != nil {
		t.Fatal(e)
	}
}
func TestPlantIsolationAndDemoIdempotence(t *testing.T) {
	db := dbForTest(t)
	p := SandPermit{PlantID: 2, PermitNo: "许可-2", ApprovedM3: 2, Status: "生效中"}
	db.Create(&p)
	m := TransportManifest{PlantID: 2, PermitID: p.ID, ManifestNo: "联单-2", VolumeM3: 1, Carrier: "船", Destination: "场"}
	if e := IssueManifest(db, &m, httputil.Actor{UserID: 1, Name: "签发"}, []uint{1}, time.Now()); e == nil {
		t.Fatal("跨厂站应拒绝")
	}
	if ids := PlantIDsForScope(db, &mw.Scope{Role: "operator", PlantIDs: nil}); ids != nil {
		t.Fatal("非管理员空权限必须关闭")
	}
	plant := model.Plant{Name: "河务厂站", BizType: "hydro"}
	if e := db.Create(&plant).Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var permits, projects, seizures int64
	if e := db.Model(&SandPermit{}).Where("permit_no = ?", "河砂许可-2026-0038").Count(&permits).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Model(&ShorelineProject{}).Where("project_no = ?", "岸线工程-2026-021").Count(&projects).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Model(&PatrolSeizure{}).Where("case_no = ?", "执法查扣-2026-014").Count(&seizures).Error; e != nil {
		t.Fatal(e)
	}
	if permits != 1 || projects != 1 || seizures != 1 {
		t.Fatalf("种子幂等失败: %d/%d/%d", permits, projects, seizures)
	}
}

func TestEmptyScopePutReturns403AndPermitValidation(t *testing.T) {
	db := dbForTest(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 5, Role: "operator", PlantIDs: nil})
		c.Next()
	})
	Register(g, db)
	for _, tc := range []struct{ path, body string }{
		{"/manifests/1/verify", `{}`},
		{"/shoreline-projects/1/review", `{"reviewConclusion":"ok"}`},
		{"/shoreline-projects/1/approve", `{}`},
		{"/seizures/1/payable", `{}`},
		{"/seizures/1/close", `{"paymentVoucher":"V-1"}`},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("PUT", tc.path, bytes.NewBufferString(tc.body)))
		if w.Code != 403 {
			t.Fatalf("空范围 PUT %s 应返回 403，实际 %d: %s", tc.path, w.Code, w.Body.String())
		}
	}

	r2 := gin.New()
	g2 := r2.Group("", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 5, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g2, db)
	for _, body := range []string{
		`{"plantId":1,"permitNo":"","approvedM3":100}`,
		`{"plantId":1,"permitNo":"P-0","approvedM3":0}`,
		`{"plantId":1,"permitNo":"P-NEG","approvedM3":-5}`,
	} {
		w := httptest.NewRecorder()
		r2.ServeHTTP(w, httptest.NewRequest("POST", "/permits", bytes.NewBufferString(body)))
		if w.Code != 400 {
			t.Fatalf("非法许可应返回 400，实际 %d: %s", w.Code, w.Body.String())
		}
	}
	if e := CreateSeizure(db, &PatrolSeizure{PlantID: 1, CaseNo: "C-NAN", Officer: "甲", SeizedM3: 10, FineAmount: math.NaN()}); e == nil {
		t.Fatal("NaN 罚款金额应拒绝")
	}
}

func TestCloseSeizureConcurrentAndRuleError(t *testing.T) {
	db := dbForTest(t)
	s := PatrolSeizure{PlantID: 1, CaseNo: "CASE-CONC", Officer: "办案人", OfficerUserID: 10, SeizedM3: 15, FineAmount: 2000}
	if e := CreateSeizure(db, &s); e != nil {
		t.Fatal(e)
	}
	if e := MarkPayable(db, s.ID, 1, []uint{1}); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	var errs []error
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := CloseSeizure(db, s.ID, 1, []uint{1}, httputil.Actor{UserID: uint(20 + i), Name: "复核员" + string(rune('A'+i))}, "V-001")
			mu.Lock()
			if e == nil {
				ok++
			} else {
				errs = append(errs, e)
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("并发销案成功数=%d，期望 1", ok)
	}
	for _, e := range errs {
		var re RuleError
		if !errors.As(e, &re) {
			t.Fatalf("并发销案冲突应返回 RuleError 而非 500 错误: %v", e)
		}
	}
}
