package floodreservoir

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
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
func asset(t *testing.T, db *gorm.DB, plant uint) ReservoirAsset {
	t.Helper()
	a := ReservoirAsset{PlantID: plant, ResCode: "SK", ResName: "水库", Status: "汛限预警"}
	if e := db.Create(&a).Error; e != nil {
		t.Fatal(e)
	}
	return a
}
func TestCalculateAndPlantIsolation(t *testing.T) {
	db := testDB(t)
	a := asset(t, db, 1)
	r := PreReleaseCalc{PlantID: 1, ReservoirID: a.ID, InflowM3S: 20, OutflowM3S: 30, DurationHours: 2, VacatedWanM3: 999}
	if e := calculate(db, &r, time.Now()); e != nil {
		t.Fatal(e)
	}
	if r.VacatedWanM3 != 7.2 {
		t.Fatalf("calculated=%v", r.VacatedWanM3)
	}
	bad := PreReleaseCalc{PlantID: 2, ReservoirID: a.ID, InflowM3S: 1, OutflowM3S: 2, DurationHours: 1}
	if e := calculate(db, &bad, time.Now()); e == nil {
		t.Fatal("cross plant calculation passed")
	}
}
func TestIssueThresholdAndAckRelease(t *testing.T) {
	db := testDB(t)
	a := asset(t, db, 1)
	o := DispatchOrder{PlantID: 1, ReservoirID: a.ID, OrderNo: "调度令一", TargetOutflowM3S: 200, Drafter: "张工", Status: "待双签"}
	db.Create(&o)
	if e := issue(db, o.ID, "李工", time.Now()); e == nil {
		t.Fatal("missing ack passed")
	}
	ack := DownstreamAck{PlantID: 1, OrderID: o.ID, AckNo: "叫应一", TownName: "安宁镇", Status: "待叫应"}
	db.Create(&ack)
	if e := issue(db, o.ID, "李工", time.Now()); e == nil {
		t.Fatal("pending ack passed")
	}
	if e := acknowledge(db, ack.ID, "已通知并确认", time.Now()); e != nil {
		t.Fatal(e)
	}
	if e := issue(db, o.ID, "张工", time.Now()); e == nil {
		t.Fatal("same drafter passed")
	}
	if e := issue(db, o.ID, "李工", time.Now()); e != nil {
		t.Fatal(e)
	}
	var got ReservoirAsset
	db.First(&got, a.ID)
	if got.Status != "泄洪调度中" {
		t.Fatalf("status=%s", got.Status)
	}
}
func TestConcurrentIssueAndAckSingleWinner(t *testing.T) {
	db := testDB(t)
	a := asset(t, db, 1)
	o := DispatchOrder{PlantID: 1, ReservoirID: a.ID, OrderNo: "并发令", TargetOutflowM3S: 20, Drafter: "甲", Status: "待双签"}
	db.Create(&o)
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if issue(db, o.ID, "乙", time.Now()) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("issue successes=%d", success)
	}
	ack := DownstreamAck{PlantID: 1, OrderID: o.ID, AckNo: "并发叫应", TownName: "南镇", Status: "待叫应"}
	db.Create(&ack)
	success = 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if acknowledge(db, ack.ID, "已叫应", time.Now()) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("ack successes=%d", success)
	}
}
func TestPolishDemoDataNoPlants(t *testing.T) {
	db, e := gorm.Open(sqlite.Open("file:empty-plants?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
}

func TestScopeNilPlantIDsFailsClosedExceptAdmin(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}
	h := Handler{DB: db}
	c, _ := gin.CreateTestContext(nil)
	c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if got := h.scope(c); got != nil {
		t.Fatalf("non-admin nil scope=%v", got)
	}
	c.Set("sw.scope", &mw.Scope{Role: "AdMiN", PlantIDs: nil})
	if got := h.scope(c); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("admin fallback=%v", got)
	}
}

func TestPolishDemoDataIdempotentWithPlants(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (7)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&ReservoirAsset{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("reservoir count=%d", count)
	}
}

func TestIssueBlocksSameUserSpoofedName(t *testing.T) {
	db := testDB(t)
	a := asset(t, db, 1)
	o := DispatchOrder{PlantID: 1, ReservoirID: a.ID, OrderNo: "防伪造令", TargetOutflowM3S: 50, Drafter: "张工", DrafterUserID: 20, Status: "待双签"}
	if e := db.Create(&o).Error; e != nil {
		t.Fatal(e)
	}
	if e := issueWithActor(db, o.ID, "伪造李工", httputil.Actor{UserID: 20}, time.Now()); e == nil {
		t.Fatal("同一登录用户伪造姓名签发被接受")
	}
	if e := issueWithActor(db, o.ID, "李工", httputil.Actor{UserID: 21}, time.Now()); e != nil {
		t.Fatalf("异人签发失败: %v", e)
	}
	var got DispatchOrder
	if e := db.First(&got, o.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.ReviewerUserID != 21 || got.Status != "已签发" {
		t.Fatalf("unexpected order=%+v", got)
	}
}
