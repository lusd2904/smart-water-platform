package dredgesludge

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
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDewaterFormulaAndHaulGate(t *testing.T) {
	b := DewaterBatch{InWetWeightT: 100, InMoisturePct: 80, OutMoisturePct: 50}
	if err := prepareBatch(&b); err != nil {
		t.Fatal(err)
	}
	if b.DrySolidT != 20 || b.OutWetWeightT != 40 || b.Status != "达标待运" {
		t.Fatalf("公式结果不符: %+v", b)
	}
	b.OutMoisturePct = 60
	if err := prepareBatch(&b); err != nil || b.Status != "返工脱水" {
		t.Fatalf("返工门禁异常: %+v %v", b, err)
	}
	if err := prepareManifest(&HaulManifest{PlantID: 1, SendWeightT: 10}, b, DisposalSite{PlantID: 1, Status: "开放"}); err == nil {
		t.Fatal("返工批次不应允许外运")
	}
}

func TestSettleChecksAndConcurrentCapacity(t *testing.T) {
	db := testDB(t)
	b := DewaterBatch{PlantID: 1, BatchNo: "批次", Status: "达标待运"}
	s := DisposalSite{PlantID: 1, SiteCode: "场地", SiteName: "消纳中心", SiteType: "建材利用", TotalCapT: 10, Status: "开放"}
	db.Create(&b)
	db.Create(&s)
	m := HaulManifest{PlantID: 1, BatchID: b.ID, SiteID: s.ID, ManifestNo: "联单", SendWeightT: 10, RecvWeightT: 9, Operator: "李明", Status: "待核销"}
	db.Create(&m)
	if err := db.Model(&m).Update("recv_weight_t", 0).Error; err != nil {
		t.Fatal(err)
	}
	if settle(db, m.ID, "王敏", "") == nil {
		t.Fatal("零接收重量必须拒绝核销")
	}
	if err := db.Model(&m).Update("recv_weight_t", 9).Error; err != nil {
		t.Fatal(err)
	}
	if settle(db, m.ID, "李明", "偏差原因") == nil {
		t.Fatal("不允许同人复核")
	}
	if settle(db, m.ID, "王敏", "") == nil {
		t.Fatal("偏差说明必填")
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if settle(db, m.ID, "王敏", "车辆途中有少量遗撒") == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("同单成功核销应为1，实际%d", success)
	}
	var got DisposalSite
	db.First(&got, s.ID)
	if got.UsedCapT != 9 {
		t.Fatalf("库容未原子累计: %+v", got)
	}
}

func TestSettleCapacityAndDemoIdempotence(t *testing.T) {
	db := testDB(t)
	b := DewaterBatch{PlantID: 1, Status: "达标待运"}
	s := DisposalSite{PlantID: 1, SiteCode: "场地", SiteName: "场地", TotalCapT: 5, Status: "开放"}
	db.Create(&b)
	db.Create(&s)
	for i := 0; i < 8; i++ {
		batch := DewaterBatch{PlantID: 1, Status: "达标待运"}
		db.Create(&batch)
		m := HaulManifest{PlantID: 1, BatchID: batch.ID, SiteID: s.ID, ManifestNo: string(rune('A' + i)), SendWeightT: 3, RecvWeightT: 3, Status: "待核销"}
		db.Create(&m)
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := uint(1); i <= 8; i++ {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if settle(db, id, "复核人", "") == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("仅剩5吨库容，3吨单据应成功1笔，实际%d", success)
	}
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var before int64
	db.Model(&DredgeProject{}).Count(&before)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&DredgeProject{}).Count(&after)
	if before != after {
		t.Fatalf("幂等失败: %d -> %d", before, after)
	}
}

func TestPlantScopeAdminFallbackAndFailClosed(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}
	contextFor := func(role string, ids []uint) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("sw.scope", &mw.Scope{Role: role, PlantIDs: ids})
		return c
	}
	h := Handler{DB: db}
	if ids := h.scope(contextFor("admin", []uint{2})); len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("admin既有范围应保留: %v", ids)
	}
	if ids := h.scope(contextFor(" ADMIN ", nil)); len(ids) != 2 {
		t.Fatalf("admin nil范围应回退厂站表: %v", ids)
	}
	if ids := h.scope(contextFor("operator", nil)); ids != nil {
		t.Fatalf("普通角色不得回退范围: %v", ids)
	}
	if ids := h.scope(contextFor("admin", []uint{})); ids == nil || len(ids) != 0 {
		t.Fatalf("非nil空范围不得触发admin回退: %v", ids)
	}
	if httputil.ContainsPlant(h.scope(contextFor("operator", nil)), 1) {
		t.Fatal("空权限范围必须拒绝写入")
	}
	var count int64
	if err := httputil.ApplyPlantScope(db.Model(&DredgeProject{}), "plant_id", nil).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 || httputil.ContainsPlant(nil, 1) {
		t.Fatalf("空权限范围未fail-closed: count=%d", count)
	}
}

func TestDemoReturnsWhenPlantsTableIsEmpty(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&DredgeProject{}).Count(&count)
	if count != 0 {
		t.Fatalf("空厂站不应种数据: %d", count)
	}
}
