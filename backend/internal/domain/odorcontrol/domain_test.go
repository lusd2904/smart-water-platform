package odorcontrol

import (
	"fmt"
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
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestEvaluateBoundaries(t *testing.T) {
	for _, tc := range []struct {
		h, n, o float64
		ok      bool
	}{{.03, 1, 10, true}, {.03001, 1, 10, false}, {.03, 1.01, 10, false}, {.03, 1, 10.01, false}, {-1, 0, 0, false}, {0, 0, 0, true}} {
		if !validValues(tc.h, tc.n, tc.o) {
			if tc.h >= 0 {
				t.Fatalf("unexpected invalid values")
			}
			continue
		}
		ok, _ := evaluate(tc.h, tc.n, tc.o)
		if ok != tc.ok {
			t.Fatalf("evaluate(%v,%v,%v)=%v", tc.h, tc.n, tc.o, ok)
		}
	}
}
func TestOverLimitCreatesReplace(t *testing.T) {
	db := testDB(t)
	u := OdorUnit{PlantID: 1, UnitName: "滤池", Status: "正常运行"}
	db.Create(&u)
	m := MonitorLog{PlantID: 1, UnitID: u.ID, H2SMgM3: .04, MonitoredAt: time.Now()}
	if e := RecordMonitor(db, &m, "user-1"); e != nil {
		t.Fatal(e)
	}
	var got OdorUnit
	db.First(&got, u.ID)
	var order CarbonReplace
	db.Where("monitor_log_id = ?", m.ID).First(&order)
	if m.Passed || got.Status != "超标待处置" || order.Status != "待更换" || order.Operator != "user-1" {
		t.Fatalf("monitor linkage failed: %+v %+v", got, order)
	}
}
func TestVerifyGates(t *testing.T) {
	for _, tc := range []struct {
		name, cert, verifier string
		passed               bool
		wantErr              bool
	}{{"no retest", "C", "B", false, true}, {"no cert", "", "B", true, true}, {"same operator", "C", " a ", true, true}, {"ok", "C", "B", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			db := testDB(t)
			u := OdorUnit{PlantID: 1, Status: "超标待处置"}
			db.Create(&u)
			created := time.Now().Add(-time.Hour)
			r := CarbonReplace{PlantID: 1, UnitID: u.ID, Operator: "A", Status: "待更换", CreatedAt: created}
			db.Create(&r)
			if tc.passed {
				db.Create(&MonitorLog{PlantID: 1, UnitID: u.ID, Passed: true, MonitoredAt: time.Now()})
			}
			e := VerifyReplace(db, r.ID, tc.cert, tc.verifier)
			if (e != nil) != tc.wantErr {
				t.Fatalf("err=%v", e)
			}
		})
	}
}
func TestCloseAndConcurrentGates(t *testing.T) {
	db := testDB(t)
	c := OdorComplaint{PlantID: 1, Handler: "值班员", Status: "待处置"}
	db.Create(&c)
	if e := CloseComplaint(db, c.ID, "清洗并巡查", "满意", "值班员", c.Handler); e == nil {
		t.Fatal("same-person close accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if CloseComplaint(db, c.ID, "清洗", "满意", "复核员", c.Handler) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("close success count=%d", ok)
	}
	u := OdorUnit{PlantID: 2}
	db.Create(&u)
	order := CarbonReplace{PlantID: 2, UnitID: u.ID, Operator: "操作员", Status: "待更换", CreatedAt: time.Now().Add(-time.Hour)}
	db.Create(&order)
	db.Create(&MonitorLog{PlantID: 2, UnitID: u.ID, Passed: true, MonitoredAt: time.Now()})
	ok = 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if VerifyReplace(db, order.ID, "CERT", "验收员") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("verify success count=%d", ok)
	}
}
func TestPlantScopeFailClosedAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty plant scope allowed")
	}
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants (id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var a int64
	db.Model(&OdorUnit{}).Count(&a)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var b int64
	db.Model(&OdorUnit{}).Count(&b)
	if a == 0 || a != b {
		t.Fatalf("demo not idempotent: %d %d", a, b)
	}
}

func TestAdminPlantFallbackAndOrdinaryFailClosed(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (7)").Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{DB: db}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	ctx.Set("sw.scope", &mw.Scope{Role: " AdMiN ", PlantIDs: nil})
	if ids := h.plantIDs(ctx); !httputil.ContainsPlant(ids, 7) {
		t.Fatalf("admin fallback missing plant: %v", ids)
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if ids := h.plantIDs(ctx); ids != nil || httputil.ContainsPlant(ids, 7) {
		t.Fatalf("ordinary user unexpectedly received fallback: %v", ids)
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "admin", PlantIDs: []uint{}})
	if ids := h.plantIDs(ctx); len(ids) != 0 {
		t.Fatalf("explicit empty scope should fail closed: %v", ids)
	}
}
