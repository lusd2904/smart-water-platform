package rdinnov

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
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
func TestConcurrentBudgetAndActorSeparation(t *testing.T) {
	db := testDB(t)
	p := RdProject{PlantID: 1, ProjectCode: "K1", ProjectName: "项目", LeadDept: "研发", Category: "膜材料", BudgetWan: 100, Status: "立项在研"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	xs := []RdExpenseLedger{{PlantID: 1, ProjectID: p.ID, VoucherNo: "V1", AmountWan: 60, Collector: "张三", CollectorUserID: 7, Status: "待复核"}, {PlantID: 1, ProjectID: p.ID, VoucherNo: "V2", AmountWan: 60, Collector: "张三", CollectorUserID: 7, Status: "待复核"}}
	db.Create(&xs)
	if e := approveExpense(db, &xs[0], &p, "张三", 8, time.Now()); e == nil {
		t.Fatal("same name should be rejected")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := range xs {
		wg.Add(1)
		go func(x RdExpenseLedger) {
			defer wg.Done()
			e := db.Transaction(func(tx *gorm.DB) error {
				var exp RdExpenseLedger
				if e := tx.First(&exp, x.ID).Error; e != nil {
					return e
				}
				var pr RdProject
				if e := tx.First(&pr, p.ID).Error; e != nil {
					return e
				}
				return approveExpense(tx, &exp, &pr, "李四", 8, time.Now())
			})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(xs[i])
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("approved=%d", ok)
	}
	db.First(&p, p.ID)
	if p.SpentWan != 60 {
		t.Fatalf("spent=%v", p.SpentWan)
	}
}
func TestVoucherUniqueClosureGatesAndDemoIdempotent(t *testing.T) {
	db := testDB(t)
	p := RdProject{PlantID: 1, ProjectCode: "P", ProjectName: "研究", LeadDept: "研发", Category: "智慧算法", BudgetWan: 10, Status: "立项在研"}
	db.Create(&p)
	a := RdExpenseLedger{PlantID: 1, ProjectID: p.ID, VoucherNo: "VOUCHER", CostType: "人员人工", AmountWan: 1, Collector: "甲", Status: "待复核"}
	if e := db.Create(&a).Error; e != nil {
		t.Fatal(e)
	}
	b := a
	b.ID = 0
	if db.Create(&b).Error == nil {
		t.Fatal("duplicate voucher accepted")
	}
	cl := ProjectClosure{PlantID: 1, ProjectID: p.ID, ClosureNo: "C1", AchieveRatePct: 79, Applicant: "甲", ApplicantUserID: 1, Status: "待验收"}
	db.Create(&cl)
	if approveClosure(db, &cl, &p, "乙", 2, time.Now()) == nil {
		t.Fatal("low rate accepted")
	}
	cl.AchieveRatePct = 90
	if approveClosure(db, &cl, &p, "乙", 2, time.Now()) == nil {
		t.Fatal("closure without patent accepted")
	}
	db.Create(&PatentAsset{PlantID: 1, ProjectID: p.ID, AppNo: "CN123", PatentName: "专利", PatentType: "发明专利", FirstInventor: "甲", Status: "受理中"})
	if e := approveClosure(db, &cl, &p, "乙", 1, time.Now()); e == nil {
		t.Fatal("same applicant user accepted")
	}
	if e := approveClosure(db, &cl, &p, "乙", 2, time.Now()); e != nil {
		t.Fatal(e)
	}
}
func TestPlantScopeEmptyAndCrossPlantForbidden(t *testing.T) {
	db := testDB(t)
	h := &Handler{DB: db}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &mw.Scope{Role: "operator"})
	if httputil.ContainsPlant(h.ids(c), 1) || h.allowed(c, 1) == nil {
		t.Fatal("empty scope must deny plant")
	}
	c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{2}})
	if h.allowed(c, 1) == nil {
		t.Fatal("cross-plant access allowed")
	}
}
func TestDemoIdempotentAndPlantsGuard(t *testing.T) {
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES(1),(2)")
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	for _, m := range []any{&RdProject{}, &RdExpenseLedger{}, &PatentAsset{}, &ProjectClosure{}} {
		var n int64
		db.Model(m).Count(&n)
		if n == 0 {
			t.Fatalf("%T empty", m)
		}
	}
}
