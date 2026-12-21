package meterverify

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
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
func TestCertAdjustAndApprovalFlow(t *testing.T) {
	db := testDB(t)
	m := TradeMeter{PlantID: 1, MeterCode: "M1", CaliberDN: 80, Status: "正常计费"}
	if e := db.Create(&m).Error; e != nil {
		t.Fatal(e)
	}
	o := VerifyOrder{PlantID: 1, MeterID: m.ID, OrderNo: "O1", Status: "待送检"}
	if e := CreateOrder(db, &o, []uint{1}); e != nil {
		t.Fatal(e)
	}
	cert := VerifyCert{PlantID: 1, OrderID: o.ID, CertNo: "C1", ErrorPct: 2.5, Passed: true, Tester: "检定甲"}
	if e := CreateCert(db, &cert, []uint{1}); e != nil {
		t.Fatal(e)
	}
	if cert.Passed {
		t.Fatal("server did not override passed")
	}
	bill := FeeAdjustBill{PlantID: 1, CertID: cert.ID, BillNo: "B1", DisputeM3: 1000, UnitPrice: 3.2}
	actor := httputil.Actor{UserID: 8, Name: "核算员"}
	if e := CreateAdjust(db, &bill, []uint{1}, actor); e != nil {
		t.Fatal(e)
	}
	if bill.Direction != "退费" || bill.AdjustYuan != 80 {
		t.Fatalf("bill=%+v", bill)
	}
	if e := ApproveAdjust(db, bill.ID, []uint{1}, httputil.Actor{UserID: 8, Name: "核算员改名"}); e == nil {
		t.Fatal("same user could self approve after rename")
	}
	if e := ApproveAdjust(db, bill.ID, []uint{1}, httputil.Actor{UserID: 9, Name: "审核员"}); e != nil {
		t.Fatal(e)
	}
	var got TradeMeter
	db.First(&got, m.ID)
	if got.Status != "正常计费" || got.NextVerifyDue == nil || got.NextVerifyDue.Before(time.Now().AddDate(1, 11, 0)) {
		t.Fatalf("meter not restored: %+v", got)
	}
}
func TestPassedCertCannotAdjustAndNegativeErrorIsSupplement(t *testing.T) {
	db := testDB(t)
	m := TradeMeter{PlantID: 1, MeterCode: "M2", CaliberDN: 40, Status: "拆检中"}
	db.Create(&m)
	o := VerifyOrder{PlantID: 1, MeterID: m.ID, OrderNo: "O2", Status: "待送检"}
	db.Create(&o)
	ok := VerifyCert{PlantID: 1, MeterID: m.ID, OrderID: o.ID, CertNo: "C2", ErrorPct: 1.9, Passed: true}
	db.Create(&ok)
	if e := CreateAdjust(db, &FeeAdjustBill{PlantID: 1, CertID: ok.ID, BillNo: "B2"}, []uint{1}, httputil.Actor{UserID: 1, Name: "核算"}); e == nil {
		t.Fatal("passed cert accepted")
	}
	bad := VerifyCert{PlantID: 1, MeterID: m.ID, OrderID: o.ID, CertNo: "C3", ErrorPct: -1.5}
	db.Create(&bad)
	bill := FeeAdjustBill{PlantID: 1, CertID: bad.ID, BillNo: "B3", DisputeM3: 200, UnitPrice: 5}
	if e := CreateAdjust(db, &bill, []uint{1}, httputil.Actor{UserID: 3, Name: "核算"}); e != nil {
		t.Fatal(e)
	}
	if bill.Direction != "补费" || bill.AdjustYuan != 15 {
		t.Fatalf("unexpected bill %+v", bill)
	}
}
func TestConcurrentApprovalOnlyOneWinner(t *testing.T) {
	db := testDB(t)
	m := TradeMeter{PlantID: 1, MeterCode: "M3", CaliberDN: 50, Status: "拆检中"}
	db.Create(&m)
	o := VerifyOrder{PlantID: 1, MeterID: m.ID, OrderNo: "O3", Status: "待核定"}
	db.Create(&o)
	c := VerifyCert{PlantID: 1, MeterID: m.ID, OrderID: o.ID, CertNo: "C4", ErrorPct: 3, Passed: false, Tester: "测试员", TesterUserID: 77}
	db.Create(&c)
	b := FeeAdjustBill{PlantID: 1, MeterID: m.ID, CertID: c.ID, BillNo: "B4", Status: "待审定", Calculator: "计费员", CalculatorUserID: 76}
	db.Create(&b)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ApproveAdjust(db, b.ID, []uint{1}, httputil.Actor{UserID: 78, Name: "审核员"}) == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("successful approvals=%d", wins)
	}
}
func TestScopeAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) || httputil.ContainsPlant([]uint{2}, 1) {
		t.Fatal("scope allowed unauthorized plant")
	}
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&TradeMeter{}, &VerifyOrder{}, &VerifyCert{}, &FeeAdjustBill{}} {
		var n int64
		db.Model(m).Count(&n)
		if n != 1 {
			t.Fatalf("%T rows=%d", m, n)
		}
	}
}
func TestRoundAndFinite(t *testing.T) {
	if Round2(3.145) != 3.15 || !validNum(0.0) || validNum(math.Inf(1)) {
		t.Fatal("numeric helpers failed")
	}
}
