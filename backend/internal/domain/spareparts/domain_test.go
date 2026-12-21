package spareparts

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedCatalog(t *testing.T, db *gorm.DB, qty int) SpareCatalog {
	t.Helper()
	c := SpareCatalog{PlantID: 1, PartCode: "P-001", PartName: "污水泵机械密封", AbcClass: "A类关键", SafeStock: 20, OnHandQty: qty, UnitCostYuan: 100, Status: "正常"}
	if err := db.Create(&c).Error; err != nil {
		t.Fatal(err)
	}
	return c
}

func seedIssue(t *testing.T, db *gorm.DB, c SpareCatalog, no string, applicantID uint) StockIssueOrder {
	t.Helper()
	x := StockIssueOrder{PlantID: 1, CatalogID: c.ID, OrderNo: no, IssueQty: 60, Applicant: "申请人甲", ApplicantUserID: applicantID, Status: "待审批"}
	if err := db.Create(&x).Error; err != nil {
		t.Fatal(err)
	}
	return x
}

func TestConcurrentApprovalPreventsOverdraw(t *testing.T) {
	db := testDB(t)
	c := seedCatalog(t, db, 100)
	a := seedIssue(t, db, c, "领用-001", 11)
	b := seedIssue(t, db, c, "领用-002", 12)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for _, x := range []StockIssueOrder{a, b} {
		wg.Add(1)
		go func(row StockIssueOrder) {
			defer wg.Done()
			if approveIssue(db, row.ID, "审批人", row.ApplicantUserID+100, []uint{1}) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(x)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("expected one approval, got %d", success)
	}
	var got SpareCatalog
	if err := db.First(&got, c.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.OnHandQty != 40 {
		t.Fatalf("expected 40 remaining, got %d", got.OnHandQty)
	}
}

func TestAClassForcesOldReturnAndLowStockCreatesReplenish(t *testing.T) {
	db := testDB(t)
	c := seedCatalog(t, db, 50)
	x := StockIssueOrder{PlantID: 1, CatalogID: c.ID, OrderNo: "领用-关键-001", IssueQty: 40, Applicant: "申请人甲"}
	if err := createIssue(db, &x, "申请人甲", 101, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if !x.RequireOldReturn {
		t.Fatal("A class issue must require old return")
	}
	if err := approveIssue(db, x.ID, "审批人乙", 202, []uint{1}); err != nil {
		t.Fatal(err)
	}
	var issue StockIssueOrder
	if err := db.First(&issue, x.ID).Error; err != nil {
		t.Fatal(err)
	}
	if issue.Status != "已出库待还旧" {
		t.Fatalf("unexpected issue status %s", issue.Status)
	}
	var reqs []ReplenishReq
	if err := db.Find(&reqs).Error; err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Status != "待审批" {
		t.Fatalf("expected one pending replenish request, got %+v", reqs)
	}
	var catalog SpareCatalog
	if err := db.First(&catalog, c.ID).Error; err != nil {
		t.Fatal(err)
	}
	if catalog.Status != "低库存预警" {
		t.Fatalf("expected low stock alert, got %s", catalog.Status)
	}
	if err := createReturn(db, &OldPartReturn{IssueID: x.ID, ReturnNo: "还旧-001", OldSerialNo: "OLD-001", ScrapDisposal: "返修"}, "核收人丙", 303, []uint{1}); err != nil {
		t.Fatal(err)
	}
}

func TestSameUserRenameAndScopeBlocked(t *testing.T) {
	db := testDB(t)
	c := seedCatalog(t, db, 100)
	x := seedIssue(t, db, c, "领用-003", 77)
	if err := approveIssue(db, x.ID, "改名后的用户", 77, []uint{1}); err == nil {
		t.Fatal("same user with renamed name was allowed")
	}
	h := Handler{DB: db}
	ctx, _ := gin.CreateTestContext(nil)
	ctx.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: []uint{2}})
	if h.allowed(ctx, 1) == nil {
		t.Fatal("cross-plant access was allowed")
	}
	ctx.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: nil})
	if h.allowed(ctx, 1) == nil {
		t.Fatal("empty scope was allowed")
	}
}

func TestDemoDataIdempotentAndDatesPresent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Name: "北城污水处理厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{&SpareCatalog{}, &StockIssueOrder{}, &OldPartReturn{}, &ReplenishReq{}} {
		var count int64
		if err := db.Model(value).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("demo table %T is empty", value)
		}
	}
	var n int64
	if err := db.Model(&SpareCatalog{}).Where("created_at = ?", time.Time{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("demo catalog has zero timestamp")
	}
}
