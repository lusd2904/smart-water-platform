package watershedbio

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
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
func TestSeverityEdges(t *testing.T) {
	cases := []struct {
		c, d float64
		want string
	}{{4.99, 499, "正常"}, {5, 0, "轻度水华"}, {0, 500, "轻度水华"}, {15, 0, "中度水华"}, {0, 2000, "中度水华"}, {30, 0, "重度水华"}, {0, 5000, "重度水华"}}
	for _, x := range cases {
		got, e := Severity(x.c, x.d)
		if e != nil || got != x.want {
			t.Fatalf("Severity(%v,%v)=%q,%v want %q", x.c, x.d, got, e, x.want)
		}
	}
	if _, e := Severity(-1, 0); e == nil {
		t.Fatal("negative accepted")
	}
}
func TestAlertCreatesTaskAndGates(t *testing.T) {
	db := testDB(t)
	s := BioStation{PlantID: 1, StationCode: "A", Status: "在运"}
	db.Create(&s)
	a := BloomAlert{PlantID: 1, StationID: s.ID, AlertNo: "A1", ChlAUgL: 30}
	if e := CreateBloomAlert(db, &a, 7); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&SalvageTask{}).Where("alert_id = ? AND status = ? AND operator = ?", a.ID, "待处置", "用户#7").Count(&n)
	if n != 1 {
		t.Fatalf("automatic salvage task count=%d", n)
	}
}
func TestCloseGatesAndConcurrency(t *testing.T) {
	db := testDB(t)
	task := SalvageTask{PlantID: 1, TaskNo: "T", Operator: " Alice ", Status: "待处置"}
	db.Create(&task)
	if CloseSalvage(db, task.ID, []uint{1}, 0, "合规处置", "Bob") == nil {
		t.Fatal("zero weight accepted")
	}
	if CloseSalvage(db, task.ID, []uint{1}, 2, "随意倾倒", "Bob") == nil {
		t.Fatal("bad disposal accepted")
	}
	if CloseSalvage(db, task.ID, []uint{1}, 2, "合规处置", "alice") == nil {
		t.Fatal("same verifier accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if CloseSalvage(db, task.ID, []uint{1}, 2, "合规处置", "Bob") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("close successes=%d", ok)
	}
}
func TestApproveGatesAndConcurrency(t *testing.T) {
	db := testDB(t)
	row := EcoReplenish{PlantID: 1, FlowM3S: 1, TargetLevelM: 2, Issuer: " Alice ", Status: "待审批"}
	db.Create(&row)
	if ApproveReplenish(db, row.ID, []uint{1}, "alice") == nil {
		t.Fatal("same approver accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ApproveReplenish(db, row.ID, []uint{1}, "Bob") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("approval successes=%d", ok)
	}
}
func TestPlantScopeEmptyAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty scope allowed plant")
	}
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&BioStation{}, &BloomAlert{}, &SalvageTask{}, &EcoReplenish{}} {
		var n int64
		db.Model(m).Count(&n)
		if n == 0 {
			t.Fatalf("demo table %T empty", m)
		}
	}
}
func TestAdminFallbackAndOrdinaryScope(t *testing.T) {
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	h := &Handler{DB: db}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &mw.Scope{Role: " AdMiN "})
	if ids := h.ids(c); len(ids) != 2 || !httputil.ContainsPlant(ids, 2) {
		t.Fatalf("admin fallback ids=%v", ids)
	}
	c.Set("sw.scope", &mw.Scope{Role: "user"})
	if ids := h.ids(c); len(ids) != 0 {
		t.Fatalf("ordinary user fell back to all plants: %v", ids)
	}
	q, code := h.scoped(c, &BioStation{})
	if code != 0 {
		t.Fatalf("scope status=%d", code)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("empty scope count=%d err=%v", n, err)
	}
	c.Set("sw.scope", &mw.Scope{Role: "user", PlantIDs: []uint{1}})
	if ids := h.ids(c); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("ordinary allowed ids=%v", ids)
	}
}
