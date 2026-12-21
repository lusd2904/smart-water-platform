package biosolids

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"math"
	"net/http/httptest"
	"swplatform/internal/middleware"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:biosolids_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func kiln(t *testing.T, db *gorm.DB, plant uint) KilnUnit {
	t.Helper()
	k := KilnUnit{PlantID: plant, KilnCode: "窑炉-01", KilnName: "污泥焚烧窑", DryCapTPD: 32, Status: "正常运行"}
	if e := db.Create(&k).Error; e != nil {
		t.Fatal(e)
	}
	return k
}
func TestFlueGateLocksKilnAndRejectsInvalidValues(t *testing.T) {
	db := testDB(t)
	k := kiln(t, db, 1)
	r := FlueLog{PlantID: 1, KilnID: k.ID, LogNo: "烟气-1", PmMgNm3: 31, So2MgNm3: 10, NoxMgNm3: 20, HclMgNm3: 5, FurnaceTempC: 900, Tester: "甲"}
	if e := RecordFlueLog(db, &r); e != nil {
		t.Fatal(e)
	}
	if r.Passed || r.FailReason == "" {
		t.Fatal("超标记录应不合格并包含原因")
	}
	var got KilnUnit
	db.First(&got, k.ID)
	if got.Status != "超标停窑锁定" || got.LockedAt == nil || got.LockReason == "" {
		t.Fatalf("超标应锁窑: %+v", got)
	}
	bad := r
	bad.ID = 0
	bad.LogNo = "非有限值"
	bad.PmMgNm3 = math.NaN()
	if e := RecordFlueLog(db, &bad); e == nil {
		t.Fatal("NaN 应被拒绝")
	}
}
func TestUnlockRequiresTwoGoodRetestsAndDifferentPeople(t *testing.T) {
	db := testDB(t)
	k := kiln(t, db, 1)
	if e := RecordFlueLog(db, &FlueLog{PlantID: 1, KilnID: k.ID, LogNo: "不合格", PmMgNm3: 31, FurnaceTempC: 900, Tester: "甲"}); e != nil {
		t.Fatal(e)
	}
	var cur KilnUnit
	db.First(&cur, k.ID)
	base := cur.LockedAt.Add(time.Minute)
	mk := func(no, tester string, at time.Time) {
		t.Helper()
		r := FlueLog{PlantID: 1, KilnID: k.ID, LogNo: no, PmMgNm3: 10, So2MgNm3: 10, NoxMgNm3: 10, HclMgNm3: 10, FurnaceTempC: 900, Tester: tester, MonitoredAt: at}
		if e := RecordFlueLog(db, &r); e != nil {
			t.Fatal(e)
		}
	}
	mk("复测一", "乙", base)
	if e := UnlockKiln(db, k.ID, "核查一", "已完成整改", "丙"); e == nil {
		t.Fatal("单条合格复测不应解锁")
	}
	mk("复测二", "乙", base.Add(time.Minute))
	if e := UnlockKiln(db, k.ID, "核查一", "已完成整改", "乙"); e == nil {
		t.Fatal("审批人不得与复测化验员相同")
	}
	if e := UnlockKiln(db, k.ID, "核查一", "已完成整改", "甲"); e == nil {
		t.Fatal("触发停窑化验员不应审批")
	}
	if e := UnlockKiln(db, k.ID, "核查一", "已完成整改", "丙"); e != nil {
		t.Fatal(e)
	}
	var got KilnUnit
	db.First(&got, k.ID)
	if got.Status != "正常运行" || got.LockedAt != nil {
		t.Fatalf("解锁状态异常: %+v", got)
	}
	var n int64
	db.Model(&UnlockAudit{}).Count(&n)
	if n != 1 {
		t.Fatalf("期望一条解锁审计，得到 %d", n)
	}
}
func TestFlyAshLeachGateAndVerification(t *testing.T) {
	db := testDB(t)
	k := kiln(t, db, 1)
	r := AshBatch{PlantID: 1, KilnID: k.ID, BatchNo: "灰渣-1", AshType: "飞灰", MassTon: 1, LeachPassed: false, DisposalWay: "建材利用", Operator: "甲", Status: "已核销", Verifier: "冒名"}
	if e := CreateAshBatch(db, &r); e == nil {
		t.Fatal("未达标飞灰建材利用应拒绝")
	}
	r.DisposalWay = "危废填埋"
	if e := CreateAshBatch(db, &r); e != nil {
		t.Fatal(e)
	}
	if r.ID == 0 || r.Status != "待核销" || r.Verifier != "" || r.VerifiedAt != nil {
		t.Fatalf("新建字段未重置: %+v", r)
	}
	if e := VerifyAshBatch(db, r.ID, " 甲 "); e == nil {
		t.Fatal("同人核销应拒绝")
	}
	if e := VerifyAshBatch(db, r.ID, "乙"); e != nil {
		t.Fatal(e)
	}
}
func TestConcurrentUnlockAndVerifyAreSingleUse(t *testing.T) {
	db := testDB(t)
	k := kiln(t, db, 1)
	_ = RecordFlueLog(db, &FlueLog{PlantID: 1, KilnID: k.ID, LogNo: "超标", PmMgNm3: 31, FurnaceTempC: 900, Tester: "甲"})
	var cur KilnUnit
	db.First(&cur, k.ID)
	for i, n := range []string{"乙", "丁"} {
		_ = RecordFlueLog(db, &FlueLog{PlantID: 1, KilnID: k.ID, LogNo: fmt.Sprintf("复测%d", i), PmMgNm3: 1, FurnaceTempC: 900, Tester: n, MonitoredAt: cur.LockedAt.Add(time.Duration(i+1) * time.Minute)})
	}
	a := AshBatch{PlantID: 1, KilnID: k.ID, BatchNo: "底渣", AshType: "底渣", MassTon: 1, DisposalWay: "建材利用", Operator: "甲"}
	if e := CreateAshBatch(db, &a); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	unlockOK, verifyOK := 0, 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if UnlockKiln(db, k.ID, "核查", "整改完成", "戊") == nil {
				mu.Lock()
				unlockOK++
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			if VerifyAshBatch(db, a.ID, "乙") == nil {
				mu.Lock()
				verifyOK++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if unlockOK != 1 || verifyOK != 1 {
		t.Fatalf("重复操作成功次数 unlock=%d verify=%d", unlockOK, verifyOK)
	}
}
func TestPolishDemoDataIdempotentAndEmptyPlants(t *testing.T) {
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var a, b int64
	db.Model(&KilnUnit{}).Count(&a)
	db.Model(&FlueLog{}).Count(&b)
	if a != 1 || b != 1 {
		t.Fatalf("demo 非幂等: kilns=%d logs=%d", a, b)
	}
}

func TestPlantScopeFailsClosedAndAdminFallbackNeedsPlants(t *testing.T) {
	db := testDB(t)
	kiln(t, db, 1)
	h := &Handler{DB: db}
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(nil)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: nil})
	q, err := h.scoped(c, &KilnUnit{})
	if err != nil {
		t.Fatal(err)
	}
	var rows []KilnUnit
	if err = q.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("非管理员 nil PlantIDs 必须拒绝访问，得到 %d 行", len(rows))
	}
	c.Set("sw.scope", &middleware.Scope{Role: " ADMIN ", PlantIDs: nil})
	q, err = h.scoped(c, &KilnUnit{})
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	if err = q.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatal("plants 表不存在时 admin 回退必须 fail-closed")
	}
	if err = db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO plants(id) VALUES (1)").Error; err != nil {
		t.Fatal(err)
	}
	q, err = h.scoped(c, &KilnUnit{})
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	if err = q.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("admin nil PlantIDs 应回退 plants 表，得到 %d 行", len(rows))
	}
	c.Set("sw.scope", &middleware.Scope{Role: "admin", PlantIDs: []uint{}})
	q, err = h.scoped(c, &KilnUnit{})
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	if err = q.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatal("admin 显式空权限不得回退到 plants 表")
	}
}

func TestCrossPlantKilnIsRejected(t *testing.T) {
	db := testDB(t)
	k := kiln(t, db, 2)
	e := RecordFlueLog(db, &FlueLog{PlantID: 1, KilnID: k.ID, LogNo: "越权检测", PmMgNm3: 1, FurnaceTempC: 900, Tester: "化验员"})
	if e == nil {
		t.Fatal("跨厂站窑炉操作应被拒绝")
	}
}
