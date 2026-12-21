package directdrink

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestQualityBoundariesAndFailures(t *testing.T) {
	q := QualityTest{TurbidityNTU: .5, BacteriaCFU: 50, TotalColiform: 0, PH: 6.5, OxygenMgL: 2, Tester: " 化验员A "}
	if err := judgeQuality(&q); err != nil || !q.Passed {
		t.Fatalf("inclusive limits should pass: %+v %v", q, err)
	}
	for _, tc := range []struct {
		name   string
		change func(*QualityTest)
	}{{"turbidity", func(x *QualityTest) { x.TurbidityNTU = .51 }}, {"bacteria", func(x *QualityTest) { x.BacteriaCFU = 50.1 }}, {"coliform", func(x *QualityTest) { x.TotalColiform = 1 }}, {"low ph", func(x *QualityTest) { x.PH = 6.49 }}, {"high ph", func(x *QualityTest) { x.PH = 8.51 }}, {"oxygen", func(x *QualityTest) { x.OxygenMgL = 2.01 }}} {
		t.Run(tc.name, func(t *testing.T) {
			x := QualityTest{TurbidityNTU: .5, BacteriaCFU: 50, PH: 7, OxygenMgL: 2, Tester: "甲"}
			tc.change(&x)
			if err := judgeQuality(&x); err != nil || x.Passed || x.FailReason == "" {
				t.Fatalf("expected recorded failure: %+v %v", x, err)
			}
		})
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), -0.01} {
		x := QualityTest{TurbidityNTU: bad, Tester: "甲"}
		if err := judgeQuality(&x); err == nil {
			t.Fatalf("accepted invalid numeric value %v", bad)
		}
	}
}
func TestFailingTestLocksStationAtomically(t *testing.T) {
	db := testDB(t)
	s := DrinkStation{PlantID: 1, StationCode: "A", Status: "正常供水"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	q := QualityTest{PlantID: 1, StationID: s.ID, TestNo: "Q1", TurbidityNTU: .6, BacteriaCFU: 1, PH: 7, OxygenMgL: 1, Tester: "甲", TestedAt: at}
	if err := recordQuality(db, &q); err != nil {
		t.Fatal(err)
	}
	var got DrinkStation
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "停水冲洗锁定" || got.LockedAt == nil || !got.LockedAt.Equal(at) || got.LockReason != q.FailReason {
		t.Fatalf("station not locked with test: %+v", got)
	}
}
func TestUnlockRequiresTwoReviewersAndIndependentApprover(t *testing.T) {
	db := testDB(t)
	locked := time.Now().Add(-time.Hour)
	s := DrinkStation{PlantID: 1, StationCode: "A", Status: "停水冲洗锁定", LockedAt: &locked}
	db.Create(&s)
	add := func(no, who string, at time.Time) {
		db.Create(&QualityTest{PlantID: 1, StationID: s.ID, TestNo: no, TurbidityNTU: .2, BacteriaCFU: 1, PH: 7, OxygenMgL: 1, Tester: who, Passed: true, TestedAt: at})
	}
	add("one", "甲", locked.Add(time.Minute))
	if err := unlockStation(db, s.ID, "乙"); err == nil {
		t.Fatal("one reviewer unlocked")
	}
	add("two", " 甲 ", locked.Add(2*time.Minute))
	if err := unlockStation(db, s.ID, "乙"); err == nil {
		t.Fatal("duplicate normalized reviewer unlocked")
	}
	add("three", "丙", locked.Add(3*time.Minute))
	if err := unlockStation(db, s.ID, "丙"); err == nil {
		t.Fatal("reviewer approved own review")
	}
	if err := unlockStation(db, s.ID, "丁"); err != nil {
		t.Fatal(err)
	}
}

func TestUnlockRejectsApproverWhoTriggeredLock(t *testing.T) {
	db := testDB(t)
	locked := time.Now().Add(-time.Hour)
	s := DrinkStation{PlantID: 1, StationCode: "A", Status: "停水冲洗锁定", LockedAt: &locked}
	db.Create(&s)
	db.Create(&QualityTest{PlantID: 1, StationID: s.ID, TestNo: "FAIL", Tester: "触发化验员", Passed: false, TestedAt: locked})
	db.Create(&QualityTest{PlantID: 1, StationID: s.ID, TestNo: "PASS1", Tester: "复检甲", Passed: true, TestedAt: locked.Add(time.Minute)})
	db.Create(&QualityTest{PlantID: 1, StationID: s.ID, TestNo: "PASS2", Tester: "复检乙", Passed: true, TestedAt: locked.Add(2 * time.Minute)})
	if err := unlockStation(db, s.ID, " 触发化验员 "); err == nil {
		t.Fatal("locking tester approved own unlock")
	}
}
func TestFilterPermitAndPressureReset(t *testing.T) {
	db := testDB(t)
	s := DrinkStation{PlantID: 1, StationCode: "A", DeltaPBar: 2.4}
	db.Create(&s)
	f := FilterChange{PlantID: 1, StationID: s.ID, ChangeNo: "C1", FilterModel: "M", ChangedAt: time.Now()}
	if err := recordFilterChange(db, &f); err == nil {
		t.Fatal("missing permit accepted")
	}
	f.HealthPermitNo = "卫水字123"
	if err := recordFilterChange(db, &f); err != nil {
		t.Fatal(err)
	}
	var got DrinkStation
	db.First(&got, s.ID)
	if got.DeltaPBar != 0 || got.LastFilterDate == nil {
		t.Fatalf("not reset: %+v", got)
	}
}
func TestConcurrentUnlockOnlyOneSucceeds(t *testing.T) {
	db := testDB(t)
	locked := time.Now().Add(-time.Hour)
	s := DrinkStation{PlantID: 1, StationCode: "A", Status: "停水冲洗锁定", LockedAt: &locked}
	db.Create(&s)
	for _, name := range []string{"甲", "乙"} {
		db.Create(&QualityTest{PlantID: 1, StationID: s.ID, TestNo: name, TurbidityNTU: .2, BacteriaCFU: 1, PH: 7, OxygenMgL: 1, Tester: name, Passed: true, TestedAt: locked.Add(time.Minute)})
	}
	var success atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if unlockStation(db, s.ID, "丙") == nil {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("successful unlocks=%d", success.Load())
	}
}
func TestCardNormalizationAndPlantScopeHelpers(t *testing.T) {
	c := WaterCard{CardNo: "A", HolderName: "甲", BalanceYuan: 0, Status: "伪造"}
	if err := prepareCard(&c); err != nil || c.Status != "正常" {
		t.Fatalf("card: %+v %v", c, err)
	}
	if err := prepareCard(&WaterCard{BalanceYuan: -1}); err == nil {
		t.Fatal("negative balance accepted")
	}
}

func TestScopeFallbackAndEmptyScopesFailClosed(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}
	h := Handler{DB: db}
	ctx, _ := gin.CreateTestContext(nil)
	ctx.Set("sw.scope", &mw.Scope{Role: "  AdMiN  ", PlantIDs: nil})
	ids := h.scope(ctx)
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("admin fallback: %v", ids)
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if ids = h.scope(ctx); len(ids) != 0 {
		t.Fatalf("ordinary user received fallback: %v", ids)
	}
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty scope allowed plant")
	}
	var count int64
	https := httputil.ApplyPlantScope(db.Model(&DrinkStation{}), "plant_id", nil)
	if err := https.Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("empty scope returned %d rows", count)
	}
}

func TestDemoSeedIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (7)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var before int64
	if err := db.Model(&DrinkStation{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	if before < 2 {
		t.Fatalf("expected realistic station seed, got %d", before)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	if err := db.Model(&DrinkStation{}).Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("demo repeated: %d => %d", before, after)
	}
}
