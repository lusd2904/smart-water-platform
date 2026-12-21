package waterinstall

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:waterinstall_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func app(db *gorm.DB, status, typ string) InstallApplication {
	r := InstallApplication{PlantID: 1, AppNo: status + typ, ApplicantName: "申请人", UserType: typ, Status: status}
	if e := db.Create(&r).Error; e != nil {
		panic(e)
	}
	return r
}
func TestSurveyApprovalRequiresDifferentActorAndAdvancesApplication(t *testing.T) {
	db := testDB(t)
	a := app(db, "待勘察", "居民")
	row := SiteSurvey{PlantID: 1, AppID: a.ID, SurveyNo: "SV-1", Surveyor: "勘察甲", SurveyorUserID: 10, Status: "待审核"}
	if e := db.Create(&row).Error; e != nil {
		t.Fatal(e)
	}
	if e := approveSurvey(db, row.ID, []uint{1}, "勘察甲", 20); e == nil {
		t.Fatal("同名双签应拒绝")
	}
	if e := approveSurvey(db, row.ID, []uint{1}, "审核乙", 20); e != nil {
		t.Fatal(e)
	}
	if e := db.First(&a, a.ID).Error; e != nil || a.Status != "设计施工中" {
		t.Fatalf("申请未推进: %+v %v", a, e)
	}
}
func TestAcceptanceDualGatesMeterAndConcurrentSigning(t *testing.T) {
	for _, tc := range []struct {
		name    string
		p, turb float64
		meter   string
		wantOK  bool
	}{{"pressure gate", .59, .2, "M1", false}, {"quality gate", .7, 1.01, "M2", false}, {"meter required", .7, .2, "", false}, {"valid", .7, .2, "M4", true}} {
		t.Run(tc.name, func(t *testing.T) {
			db := testDB(t)
			a := app(db, "设计施工中", "居民")
			r := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: tc.name, PressureMpa: tc.p, PressurePassed: tc.p >= .6, FlushTurbidityNTU: tc.turb, QualityPassed: tc.turb <= 1, MeterNo: tc.meter, Submitter: "填报甲", SubmitterUserID: 101, Status: "待验收"}
			if e := db.Create(&r).Error; e != nil {
				t.Fatal(e)
			}
			e := acceptConnection(db, r.ID, []uint{1}, "验收乙", 202)
			if tc.wantOK != (e == nil) {
				t.Fatalf("验收结果=%v", e)
			}
			if !tc.wantOK {
				return
			}
			a2 := InstallApplication{}
			db.First(&a2, a.ID)
			if a2.Status != "已通水归档" || a2.MeterNo != tc.meter || a2.ConnectedAt == nil {
				t.Fatalf("申请未完整归档: %+v", a2)
			}
		})
	}
	db := testDB(t)
	a := app(db, "设计施工中", "居民")
	r := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-RACE", PressureMpa: .7, PressurePassed: true, FlushTurbidityNTU: .2, QualityPassed: true, MeterNo: "M-RACE", Submitter: "填报甲", SubmitterUserID: 31, Status: "待验收"}
	db.Create(&r)
	if e := acceptConnection(db, r.ID, []uint{1}, "FILLER", 31); e == nil {
		t.Fatal("相同用户 ID 应拒绝")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if acceptConnection(db, r.ID, []uint{1}, "验收乙", 32) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("并发验收成功数=%d", ok)
	}
}
func TestFeeExemptionEligibilityAndDuplicate(t *testing.T) {
	db := testDB(t)
	regular := app(db, "待勘察", "非居民")
	if e := createExemption(db, &FeeExemption{PlantID: 1, AppID: regular.ID, ExemptNo: "EX-NO", Applicant: "甲"}); e == nil {
		t.Fatal("非小微申请必须拒绝")
	}
	micro := app(db, "待勘察", "小微企业")
	row := FeeExemption{PlantID: 1, AppID: micro.ID, ExemptNo: "EX-YES", Applicant: "甲", ApplicantUserID: 11}
	if e := createExemption(db, &row); e != nil {
		t.Fatal(e)
	}
	if e := createExemption(db, &FeeExemption{PlantID: 1, AppID: micro.ID, ExemptNo: "EX-DUP"}); e == nil {
		t.Fatal("同申请重复减免单必须拒绝")
	}
	if e := reviewExemption(db, row.ID, []uint{1}, "甲", 99); e == nil {
		t.Fatal("同名核销必须拒绝")
	}
	if e := reviewExemption(db, row.ID, []uint{1}, "乙", 99); e != nil {
		t.Fatal(e)
	}
	if e := reviewExemption(db, row.ID, []uint{1}, "丙", 100); e == nil {
		t.Fatal("重复核销必须拒绝")
	}
}
func TestFutureTimestampsRejected(t *testing.T) {
	db := testDB(t)
	a := app(db, "待勘察", "居民")
	future := time.Now().Add(2 * time.Minute)
	e := createSurvey(db, &SiteSurvey{PlantID: 1, AppID: a.ID, SurveyNo: "SV-FUTURE", SurveyedAt: &future})
	var re requestError
	if !errors.As(e, &re) || re.code != 400 {
		t.Fatalf("未来时间未拒绝: %v", e)
	}
	a = app(db, "设计施工中", "居民")
	e = createAcceptance(db, &ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-FUTURE", PressureMpa: .8, FlushTurbidityNTU: .5, SubmittedAt: &future})
	if !errors.As(e, &re) || re.code != 400 {
		t.Fatalf("未来提交时间未拒绝: %v", e)
	}
}
func TestForbiddenPlantScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := Handler{db}
	for _, sc := range []*mw.Scope{{Role: "operator", PlantIDs: nil}, {Role: "operator", PlantIDs: []uint{1}}} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/applications?plantId=2", nil)
		c.Set("sw.scope", sc)
		_, e := h.query(c, &InstallApplication{})
		var re requestError
		if !errors.As(e, &re) || re.code != 403 {
			t.Fatalf("期望 403，得到 %v", e)
		}
	}
	if httputil.ContainsPlant([]uint{1}, 2) {
		t.Fatal("跨厂站应不在可访问范围")
	}
}
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "清源厂站", ShortName: "清源"})
	db.Create(&model.Plant{OrgID: 2, Name: "南溪厂站", ShortName: "南溪"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&InstallApplication{}, &SiteSurvey{}, &ConnectAcceptance{}, &FeeExemption{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil || n == 0 {
			t.Fatalf("%T 缺少记录: %d %v", m, n, e)
		}
	}
	var n int64
	db.Model(&InstallApplication{}).Count(&n)
	if n != 2 {
		t.Fatalf("应用重复: %d", n)
	}
}
func TestHTTPPutWithInvalidPlantIdQueryDoesNotPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	_ = db.AutoMigrate(&model.User{})
	db.Create(&model.User{Base: model.Base{ID: 502}, Username: "rev502", Name: "复核乙"})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 502, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t74-water-install"), db)

	a := app(db, "待勘察", "小微企业")
	sv := SiteSurvey{PlantID: 1, AppID: a.ID, SurveyNo: "SV-Q1", PipeLengthM: 12, Surveyor: "甲", SurveyorUserID: 501, Status: "待审核"}
	db.Create(&sv)
	ex := FeeExemption{PlantID: 1, AppID: a.ID, ExemptNo: "EX-Q1", OuterLineYuan: 500, Applicant: "甲", ApplicantUserID: 501, Status: "待核销"}
	db.Create(&ex)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/biz/t74-water-install/surveys/"+strconv.Itoa(int(sv.ID))+"/approve?plantId=abc", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("approveSurvey?plantId=abc failed: %d %s", rec.Code, rec.Body.String())
	}

	ac := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-Q1", PressureMpa: 0.7, PressurePassed: true, FlushTurbidityNTU: 0.4, QualityPassed: true, MeterNo: "M-Q1", Submitter: "甲", SubmitterUserID: 501, Status: "待验收"}
	db.Create(&ac)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("PUT", "/api/biz/t74-water-install/acceptances/"+strconv.Itoa(int(ac.ID))+"/accept?plantId=abc", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("acceptConnection?plantId=abc failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("PUT", "/api/biz/t74-water-install/fee-exempts/"+strconv.Itoa(int(ex.ID))+"/review?plantId=abc", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("reviewExemption?plantId=abc failed: %d %s", rec.Code, rec.Body.String())
	}
}
func TestAcceptanceCanResubmitAfterFailureAndEmptyNosRejected(t *testing.T) {
	db := testDB(t)
	a := app(db, "设计施工中", "小微企业")
	// 空单号拦截
	if e := createSurvey(db, &SiteSurvey{PlantID: 1, AppID: a.ID, SurveyNo: "", PipeLengthM: 10}); e == nil {
		t.Fatal("空勘察单号未拒绝")
	}
	if e := createAcceptance(db, &ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: " ", PressureMpa: 0.7, FlushTurbidityNTU: 0.3}); e == nil {
		t.Fatal("空验收单号未拒绝")
	}
	if e := createExemption(db, &FeeExemption{PlantID: 1, AppID: a.ID, ExemptNo: "", OuterLineYuan: 100}); e == nil {
		t.Fatal("空减免单号未拒绝")
	}

	// 首次验收不达标
	failAcc := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-FAIL-1", PressureMpa: 0.4, FlushTurbidityNTU: 0.5, MeterNo: "M-1", Submitter: "甲", SubmitterUserID: 1}
	if e := createAcceptance(db, &failAcc); e != nil {
		t.Fatal(e)
	}
	if failAcc.Status != "不合格" {
		t.Fatalf("不达标验收单应标记为不合格，实际=%s", failAcc.Status)
	}

	// 允许再次提交漏水表号的待验收单，然后再提交完整复验单把旧单作废为不合格
	noMeterAcc := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-NOMETER", PressureMpa: 0.7, FlushTurbidityNTU: 0.3, MeterNo: "", Submitter: "甲", SubmitterUserID: 1}
	if e := createAcceptance(db, &noMeterAcc); e != nil {
		t.Fatal(e)
	}
	recheckAcc := ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-RECHECK-OK", PressureMpa: 0.75, FlushTurbidityNTU: 0.2, MeterNo: "M-OK-2", Submitter: "甲", SubmitterUserID: 1}
	if e := createAcceptance(db, &recheckAcc); e != nil {
		t.Fatalf("复验单创建失败: %v", e)
	}
	var oldNoMeter ConnectAcceptance
	db.First(&oldNoMeter, noMeterAcc.ID)
	if oldNoMeter.Status != "不合格" {
		t.Fatalf("旧未达标验收单应标为不合格，实际=%s", oldNoMeter.Status)
	}
	// 已有合格待验收单时禁止重复新建
	if e := createAcceptance(db, &ConnectAcceptance{PlantID: 1, AppID: a.ID, AcceptNo: "AC-DUP-OK", PressureMpa: 0.8, FlushTurbidityNTU: 0.2, MeterNo: "M-3", Submitter: "甲", SubmitterUserID: 1}); e == nil {
		t.Fatal("已有合格待验收单时不应允许重复新建")
	}
	// 最终异人验收通水成功
	if e := acceptConnection(db, recheckAcc.ID, []uint{1}, "乙", 2); e != nil {
		t.Fatalf("复验单通水验收失败: %v", e)
	}
	var gotApp InstallApplication
	db.First(&gotApp, a.ID)
	if gotApp.Status != "已通水归档" || gotApp.MeterNo != "M-OK-2" {
		t.Fatalf("报装申请未通水归档: %+v", gotApp)
	}
}
