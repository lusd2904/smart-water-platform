package seawaterdesal

import (
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:swro_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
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
func TestROLogFormulaAndCIPTrigger(t *testing.T) {
	db := testDB(t)
	train := SwroTrain{PlantID: 1, TrainCode: "RO-A", Status: "正常产水"}
	if err := db.Create(&train).Error; err != nil {
		t.Fatal(err)
	}
	r := RoLog{PlantID: 1, TrainID: train.ID, LogNo: "L-1", FeedFlowM3H: 500, PermeateFlowM3H: 220, FeedTdsMgL: 35000, PermeateTdsMgL: 70, PowerKW: 770, DeltaPBar: 2.8}
	if err := recordROLog(db, &r, "值班员"); err != nil {
		t.Fatal(err)
	}
	if r.RecoveryPct != 44 || r.SaltRejPct != 99.8 || r.SpecEnergyKwhM3 != 3.5 || r.NeedCIP {
		t.Fatalf("公式错误: %+v", r)
	}
	for _, caseRow := range []RoLog{{PlantID: 1, TrainID: train.ID, FeedFlowM3H: 500, PermeateFlowM3H: 200, FeedTdsMgL: 35000, PermeateTdsMgL: 100, PowerKW: 700, DeltaPBar: 3}, {PlantID: 1, TrainID: train.ID, FeedFlowM3H: 500, PermeateFlowM3H: 200, FeedTdsMgL: 35000, PermeateTdsMgL: 600, PowerKW: 700, DeltaPBar: 2}} {
		if err := recordROLog(db, &caseRow, "值班员"); err != nil {
			t.Fatal(err)
		}
		if !caseRow.NeedCIP {
			t.Fatalf("应触发CIP: %+v", caseRow)
		}
	}
	var n int64
	db.Model(&CipOrder{}).Where("status = ?", "待清洗").Count(&n)
	if n != 2 {
		t.Fatalf("待清洗工单数=%d", n)
	}
	var got SwroTrain
	db.First(&got, train.ID)
	if got.Status != "需化学清洗" {
		t.Fatalf("膜列状态=%s", got.Status)
	}
	zero := RoLog{FeedFlowM3H: 1, FeedTdsMgL: 100, PermeateTdsMgL: 0}
	if err := prepareROLog(&zero); err != nil || zero.SpecEnergyKwhM3 != 0 {
		t.Fatalf("零产水能耗应为0: %+v %v", zero, err)
	}
}
func TestCIPGatesAndConcurrentSingleAcceptance(t *testing.T) {
	db := testDB(t)
	train := SwroTrain{PlantID: 1, TrainCode: "RO-B", Status: "需化学清洗"}
	db.Create(&train)
	order := CipOrder{PlantID: 1, TrainID: train.ID, OrderNo: "CIP-1", Operator: " 张三 ", Status: "待清洗"}
	db.Create(&order)
	if verifyCIP(db, order.ID, "李四", 2) == nil {
		t.Fatal("压差2.0应拒绝")
	}
	if verifyCIP(db, order.ID, "张三", 1.2) == nil {
		t.Fatal("同人验收应拒绝")
	}
	successes := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if verifyCIP(db, order.ID, "李四", 1.4) == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("并发成功验收数=%d", successes)
	}
	var got CipOrder
	db.First(&got, order.ID)
	if got.Status != "已验收" || got.VerifiedAt == nil || got.Verifier != "李四" {
		t.Fatalf("验收状态异常: %+v", got)
	}
	db.First(&train, train.ID)
	if train.Status != "正常产水" {
		t.Fatalf("膜列未恢复: %s", train.Status)
	}
}
func TestBrineHardLimits(t *testing.T) {
	for _, b := range []BrineDischarge{{BrineFlowM3H: 1, ResidualClMgL: .0501, TempRiseC: 1}, {BrineFlowM3H: 1, ResidualClMgL: .03, TempRiseC: 4.01}} {
		if prepareBrine(&b) == nil {
			t.Fatalf("超标排放应拒绝: %+v", b)
		}
	}
	b := BrineDischarge{BrineFlowM3H: 1, ResidualClMgL: .05, TempRiseC: 4}
	if err := prepareBrine(&b); err != nil {
		t.Fatalf("边界值应允许: %v", err)
	}
}
func TestScopeAdminFallbackAndFailClosed(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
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
	recorder := httptest.NewRecorder()
	denied, _ := gin.CreateTestContext(recorder)
	denied.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	allowed := h.plant(denied, 2)
	if allowed || recorder.Code != 403 {
		t.Fatalf("普通用户越权写入未返回403: allowed=%v status=%d", allowed, recorder.Code)
	}
	var n int64
	httputil.ApplyPlantScope(db.Model(&SwroTrain{}), "plant_id", nil).Count(&n)
	if n != 0 {
		t.Fatalf("空范围查询返回%d", n)
	}
}
func TestDemoDataIdempotenceAndEmptyPlants(t *testing.T) {
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&SwroTrain{}).Count(&n)
	if n != 0 {
		t.Fatalf("无厂站却创建膜列: %d", n)
	}
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	counts := []int64{}
	for _, m := range []any{&SwroTrain{}, &RoLog{}, &CipOrder{}, &BrineDischarge{}} {
		var c int64
		db.Model(m).Count(&c)
		counts = append(counts, c)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range []any{&SwroTrain{}, &RoLog{}, &CipOrder{}, &BrineDischarge{}} {
		var c int64
		db.Model(m).Count(&c)
		if c != counts[i] {
			t.Fatalf("补种非幂等: %v -> %d", counts, c)
		}
	}
}
