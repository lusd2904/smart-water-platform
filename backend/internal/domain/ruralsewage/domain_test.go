package ruralsewage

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
	db, e := gorm.Open(sqlite.Open("file:ruralsewage_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestConcurrentInspectAndDeductionCalculations(t *testing.T) {
	db := testDB(t)
	site := RuralSewageSite{PlantID: 1, SiteCode: "村站", MonthlyFeeYuan: 1000, Status: "正常运行"}
	if e := db.Create(&site).Error; e != nil {
		t.Fatal(e)
	}
	badAt := time.Date(2026, 5, 12, 12, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			at := badAt.Add(time.Duration(i) * time.Minute)
			row := SiteInspectLog{PlantID: 1, SiteID: site.ID, LogNo: string(rune('A' + i)), PowerOnline: i%2 == 0, EffluentCod: 70, EffluentNh3n: 18, Inspector: "巡检员", InspectedAt: &at}
			if e := createInspect(db, &row); e != nil {
				t.Errorf("create inspect: %v", e)
			}
		}(i)
	}
	wg.Wait()
	var current RuralSewageSite
	if e := db.First(&current, site.ID).Error; e != nil {
		t.Fatal(e)
	}
	if current.Status != "停运整改" {
		t.Fatalf("不合格巡检后状态=%s", current.Status)
	}
	row := VendorDeduction{PlantID: 1, SiteID: site.ID, PeriodMonth: "2026-05", Calculator: "核算员", CalculatorUserID: 10}
	if e := createDeduction(db, &row); e != nil {
		t.Fatal(e)
	}
	if row.FailCount != 8 || row.DeductYuan != 1000 || row.PayableYuan != 0 {
		t.Fatalf("扣款核算不正确: %+v", row)
	}
}
func TestApproveResumeRequiresNewRetestAndDifferentActors(t *testing.T) {
	db := testDB(t)
	badAt := time.Now().Add(-time.Hour)
	site := RuralSewageSite{PlantID: 1, SiteCode: "甲站", Status: "停运整改"}
	db.Create(&site)
	bad := SiteInspectLog{PlantID: 1, SiteID: site.ID, Passed: false, InspectedAt: &badAt}
	db.Create(&bad)
	oldAt := badAt.Add(-time.Hour)
	pass := SiteInspectLog{PlantID: 1, SiteID: site.ID, Passed: true, Inspector: "巡检员", InspectorUserID: 22, InspectedAt: &oldAt}
	db.Create(&pass)
	r := SiteResumeOrder{PlantID: 1, SiteID: site.ID, Applicant: "申请人", ApplicantUserID: 11, Status: "待复核"}
	db.Create(&r)
	if e := approveResume(db, r.ID, []uint{1}, "审批人", 30); e == nil {
		t.Fatal("旧合格记录不得批准复运")
	}
	newAt := badAt.Add(time.Minute)
	pass.InspectedAt = &newAt
	db.Create(&SiteInspectLog{PlantID: 1, SiteID: site.ID, Passed: true, Inspector: "巡检员", InspectorUserID: 22, InspectedAt: &newAt})
	if e := approveResume(db, r.ID, []uint{1}, "改名后巡检员", 22); e == nil {
		t.Fatal("同用户改名后不得审批自己的复检")
	}
	if e := approveResume(db, r.ID, []uint{1}, "审批人", 30); e != nil {
		t.Fatal(e)
	}
	db.First(&site, site.ID)
	if site.Status != "正常运行" {
		t.Fatalf("站点未恢复: %s", site.Status)
	}
}
func TestPlantScopeCrossPlantAndEmptyRange403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	for _, tc := range []struct {
		name  string
		ids   []uint
		plant string
	}{{"cross", []uint{1}, "2"}, {"empty", nil, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/?plantId="+tc.plant, nil)
			c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: tc.ids})
			h := &Handler{DB: db}
			_, e := h.query(c, &RuralSewageSite{})
			if e == nil {
				t.Fatal("应返回 403")
			}
			var re requestError
			if !errors.As(e, &re) || re.code != 403 {
				t.Fatalf("期望 403，得到 %v", e)
			}
		})
	}
}
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "清源污水厂"})
	db.Create(&model.Plant{OrgID: 2, Name: "南溪污水厂"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&RuralSewageSite{}, &SiteInspectLog{}, &VendorDeduction{}, &SiteResumeOrder{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n == 0 {
			t.Fatalf("%T 数据缺失", m)
		}
	}
	var n int64
	db.Model(&RuralSewageSite{}).Count(&n)
	if n != 2 {
		t.Fatalf("幂等后站点数=%d", n)
	}
}
func TestSettleRejectsSameActorName(t *testing.T) {
	db := testDB(t)
	r := VendorDeduction{PlantID: 1, Calculator: "A Li", CalculatorUserID: 0, Status: "待复核"}
	db.Create(&r)
	if e := settleDeduction(db, r.ID, []uint{1}, "a li", 99); e == nil {
		t.Fatal("同名复核应被阻止")
	}
}
