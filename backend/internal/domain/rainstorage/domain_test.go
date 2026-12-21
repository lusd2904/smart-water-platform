package rainstorage

import (
	"bytes"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"swplatform/internal/httputil"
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
func seedTank(t *testing.T, db *gorm.DB, vol float64) StorageTank {
	t.Helper()
	x := StorageTank{PlantID: 1, TankCode: "A", Name: "调蓄池", CapacityM3: 100, CurrentVolM3: vol, LevelPct: vol, InflowCODMgL: 100, InflowSSMgL: 200, Status: "蓄水中"}
	if e := db.Create(&x).Error; e != nil {
		t.Fatal(e)
	}
	return x
}
func TestCaptureOverflowReductionAndFutureTimeServerSet(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 80)
	x := CaptureEvent{PlantID: 1, TankID: tank.ID, InflowM3: 40, RainMM: 10, OccurredAt: func() *time.Time { f := time.Now().Add(48 * time.Hour); return &f }()}
	if e := capture(db, &x, time.Now()); e != nil {
		t.Fatal(e)
	}
	if x.CapturedM3 != 20 || x.OverflowM3 != 20 || x.ReducedCODKg != 2 || x.ReducedSSKg != 4 || x.OccurredAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("bad event: %+v", x)
	}
	var got StorageTank
	db.First(&got, tank.ID)
	if got.CurrentVolM3 != 100 || got.Status != "超容警戒" {
		t.Fatalf("bad tank: %+v", got)
	}
}
func TestDrainConcurrencyAndGuards(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 60)
	bad := DrainOrder{PlantID: 1, TankID: tank.ID, DrainVolM3: 21, PlantMarginM3: 20}
	if createDrain(db, &bad) == nil {
		t.Fatal("margin accepted")
	}
	d := DrainOrder{PlantID: 1, TankID: tank.ID, DrainVolM3: 40, PlantMarginM3: 50, Dispatcher: "甲", DispatcherUserID: 1}
	if e := createDrain(db, &d); e != nil {
		t.Fatal(e)
	}
	if executeDrain(db, d.ID, 1, httputil.Actor{UserID: 1, Name: "甲"}, time.Now()) == nil {
		t.Fatal("same actor accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if executeDrain(db, d.ID, 1, httputil.Actor{UserID: 2, Name: "乙"}, time.Now()) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	var tankGot StorageTank
	db.First(&tankGot, tank.ID)
	if ok != 1 || tankGot.CurrentVolM3 < 0 {
		t.Fatalf("successful=%d tank=%+v", ok, tankGot)
	}
}
func TestReadyThresholdAndFlushReview(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 20)
	if setReady(db, tank.ID, 1) == nil {
		t.Fatal("20 percent was ready")
	}
	f := FlushRecord{PlantID: 1, TankID: tank.ID, Executor: "甲", ExecutorUserID: 10, Status: "待复核"}
	db.Create(&f)
	if acceptFlush(db, f.ID, 1, httputil.Actor{UserID: 11, Name: "乙"}, time.Now()) == nil {
		t.Fatal("dirty tank accepted")
	}
	db.Model(&StorageTank{}).Where("id = ?", tank.ID).Updates(map[string]any{"current_vol_m3": 19, "level_pct": 19})
	if acceptFlush(db, f.ID, 1, httputil.Actor{UserID: 10, Name: "乙"}, time.Now()) == nil {
		t.Fatal("same user accepted")
	}
	if acceptFlush(db, f.ID, 1, httputil.Actor{UserID: 11, Name: "甲"}, time.Now()) == nil {
		t.Fatal("same name accepted")
	}
	if e := acceptFlush(db, f.ID, 1, httputil.Actor{UserID: 11, Name: "乙"}, time.Now()); e != nil {
		t.Fatal(e)
	}
}

func TestScopeDeniesCrossPlantAndNilScope(t *testing.T) {
	db := testDB(t)
	seedTank(t, db, 1)
	cases := []struct {
		name  string
		scope *mw.Scope
		want  int
	}{
		{"cross plant", &mw.Scope{Role: "operator", PlantIDs: []uint{2}}, 403},
		{"non admin nil", &mw.Scope{Role: "operator", PlantIDs: nil}, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			path := "/tanks"
			if tc.name == "cross plant" {
				path += "?plantId=1"
			}
			c.Request = httptest.NewRequest("GET", path, nil)
			c.Set("sw.scope", tc.scope)
			(&Handler{db}).listTanks(c)
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	p := model.Plant{Name: "真实厂站", ShortName: "真实厂站"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"t73_rst_tanks", "t73_rst_capture_events", "t73_rst_drain_orders", "t73_rst_flush_records"} {
		var n int64
		if e := db.Table(table).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 1 {
			t.Fatalf("%s rows=%d", table, n)
		}
	}
}

func TestExecuteDrainZeroCapacityGuardAndHandlerRequiredNos(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}, &model.User{}); e != nil {
		t.Fatal(e)
	}
	p := model.Plant{Name: "一厂"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&model.User{Base: model.Base{ID: 3}, Username: "u3", Name: "操作员"}).Error; e != nil {
		t.Fatal(e)
	}
	zeroCap := StorageTank{PlantID: p.ID, TankCode: "Z0", Name: "零容池", CapacityM3: 0, CurrentVolM3: 10, Status: "蓄水中"}
	if e := db.Create(&zeroCap).Error; e != nil {
		t.Fatal(e)
	}
	d := DrainOrder{PlantID: p.ID, TankID: zeroCap.ID, OrderNo: "D-ZERO", DrainVolM3: 5, PlantMarginM3: 10, Dispatcher: "甲", DispatcherUserID: 1, Status: "待执行"}
	if e := db.Create(&d).Error; e != nil {
		t.Fatal(e)
	}
	if e := executeDrain(db, d.ID, p.ID, httputil.Actor{UserID: 2, Name: "乙"}, time.Now()); e == nil {
		t.Fatal("设计库容 <= 0 时应拒绝放空避免除零")
	}

	tank := StorageTank{PlantID: p.ID, TankCode: "TK-1", Name: "调蓄池1", CapacityM3: 100, CurrentVolM3: 50, LevelPct: 50, Status: "蓄水中"}
	if e := db.Create(&tank).Error; e != nil {
		t.Fatal(e)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 3, Role: "operator", PlantIDs: []uint{p.ID}})
		c.Next()
	})
	Register(g, db)
	for _, tc := range []struct{ path, body string }{
		{"/captures", `{"plantId":1,"tankId":2,"eventNo":"","rainMM":5,"inflowM3":10}`},
		{"/drains", `{"plantId":1,"tankId":2,"orderNo":"","plantMarginM3":20,"drainVolM3":10}`},
		{"/flushes", `{"plantId":1,"tankId":2,"flushNo":"","sludgeTon":1}`},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", tc.path, bytes.NewBufferString(tc.body)))
		if w.Code != 400 {
			t.Fatalf("空单号 POST %s 应返回 400，实际 %d: %s", tc.path, w.Code, w.Body.String())
		}
	}
}
