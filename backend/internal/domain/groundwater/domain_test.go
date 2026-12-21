package groundwater

import (
	"net/http/httptest"
	"sync"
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
	db, err := gorm.Open(sqlite.Open("file:gw_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sql.Close() })
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRedAlertLocksWellAndRejectsExtraction(t *testing.T) {
	db := testDB(t)
	well := MonitorWell{PlantID: 1, WellCode: "GW-01", ControlDepthM: 12, AnnualQuotaM3: 100, Status: "正常取水"}
	db.Create(&well)
	observed := time.Now().UTC().Truncate(time.Second)
	log := LevelLog{PlantID: 1, WellID: well.ID, LogNo: "水位-001", MeasuredDepthM: 12.01, ObservedAt: observed}
	if err := recordLevel(db, &log); err != nil {
		t.Fatal(err)
	}
	if log.AlertLevel != "超采红警" {
		t.Fatalf("警级=%s", log.AlertLevel)
	}
	var got MonitorWell
	db.First(&got, well.ID)
	if got.Status != "限采锁定" || got.LockedAt == nil || !got.LockedAt.Equal(observed) {
		t.Fatalf("锁井状态异常: %+v", got)
	}
	if err := recordExtraction(db, &ExtractQuota{PlantID: 1, WellID: well.ID, ExtractM3: 1}); err == nil {
		t.Fatal("锁定井应拒绝取水")
	}
}

func TestConcurrentExtractionCannotExceedQuota(t *testing.T) {
	db := testDB(t)
	well := MonitorWell{PlantID: 1, WellCode: "GW-02", AnnualQuotaM3: 100, UsedQuotaM3: 90, Status: "正常取水"}
	db.Create(&well)
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := recordExtraction(db, &ExtractQuota{PlantID: 1, WellID: well.ID, RecordNo: "核销", ExtractM3: 2})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	var got MonitorWell
	db.First(&got, well.ID)
	if successes != 5 || got.UsedQuotaM3 != 100 {
		t.Fatalf("并发核销成功数=%d, 已取=%v", successes, got.UsedQuotaM3)
	}
}

func TestRechargeQualityHardGate(t *testing.T) {
	db := testDB(t)
	well := MonitorWell{PlantID: 1, WellCode: "GW-03", Status: "正常取水"}
	db.Create(&well)
	for _, row := range []RechargeLog{{PlantID: 1, WellID: well.ID, RechargeM3: 1, TurbidityNTU: 1.01, QualityPassed: true}, {PlantID: 1, WellID: well.ID, RechargeM3: 1, TurbidityNTU: .5, QualityPassed: false}} {
		if err := recordRecharge(db, &row); err == nil {
			t.Fatalf("不合格回灌被放行: %+v", row)
		}
	}
	row := RechargeLog{PlantID: 1, WellID: well.ID, RechargeM3: 1, TurbidityNTU: 1, QualityPassed: true}
	if err := recordRecharge(db, &row); err != nil || row.BalanceRatePct != 100 {
		t.Fatalf("达标回灌异常: %+v %v", row, err)
	}
}

func TestUnfreezeRequiresRecoveryAndDifferentApprover(t *testing.T) {
	db := testDB(t)
	locked := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	well := MonitorWell{PlantID: 1, WellCode: "GW-04", Status: "限采锁定", LockedAt: &locked}
	db.Create(&well)
	if err := unfreezeWell(db, well.ID, "李四", "张三"); err == nil {
		t.Fatal("缺少回升记录应拒绝")
	}
	log := LevelLog{PlantID: 1, WellID: well.ID, AlertLevel: "正常", ObservedAt: locked.Add(time.Second)}
	db.Create(&log)
	if err := unfreezeWell(db, well.ID, " 张三 ", "张三"); err == nil {
		t.Fatal("同人审批应拒绝")
	}
	if err := unfreezeWell(db, well.ID, "李四", "张三"); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentUnfreezeOnlyOneSucceeds(t *testing.T) {
	db := testDB(t)
	locked := time.Now().UTC().Add(-time.Hour)
	well := MonitorWell{PlantID: 1, WellCode: "GW-05", Status: "限采锁定", LockedAt: &locked}
	db.Create(&well)
	db.Create(&LevelLog{PlantID: 1, WellID: well.ID, AlertLevel: "正常", ObservedAt: locked.Add(time.Second)})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if unfreezeWell(db, well.ID, "李四", "张三") == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("并发解封成功数=%d", successes)
	}
}

func TestScopeAdminFallbackAndFailClosed(t *testing.T) {
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	ctx := func(role string, ids []uint) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("sw.scope", &mw.Scope{Role: role, PlantIDs: ids})
		return c
	}
	h := Handler{DB: db}
	if x := h.scope(ctx(" ADMIN ", nil)); len(x) != 2 {
		t.Fatalf("admin回退失败: %v", x)
	}
	if x := h.scope(ctx("operator", nil)); x != nil {
		t.Fatalf("普通用户不得回退: %v", x)
	}
	if x := h.scope(ctx("admin", []uint{})); x == nil || len(x) != 0 {
		t.Fatalf("空范围被扩大: %v", x)
	}
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("空范围必须拒绝")
	}
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if h.plant(c, 2) || r.Code != 403 {
		t.Fatalf("越权写入未拒绝: %d", r.Code)
	}
	var n int64
	httputil.ApplyPlantScope(db.Model(&MonitorWell{}), "plant_id", nil).Count(&n)
	if n != 0 {
		t.Fatalf("空范围查询返回%d", n)
	}
}

func TestDemoDataIdempotence(t *testing.T) {
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&MonitorWell{}).Count(&n)
	if n != 0 {
		t.Fatalf("无厂站却创建机井: %d", n)
	}
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	models := []any{&MonitorWell{}, &LevelLog{}, &ExtractQuota{}, &RechargeLog{}}
	counts := make([]int64, len(models))
	for i, m := range models {
		db.Model(m).Count(&counts[i])
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range models {
		var got int64
		db.Model(m).Count(&got)
		if got != counts[i] {
			t.Fatalf("补种非幂等: %v -> %d", counts, got)
		}
	}
}
