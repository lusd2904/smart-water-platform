package fixedasset

import (
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func card(t *testing.T, db *gorm.DB, plant uint, value, depr float64) AssetCard {
	t.Helper()
	a := AssetCard{PlantID: plant, AssetNo: time.Now().Format("150405.000000000"), AssetName: "清水泵", Category: "工艺设备", OriginalValue: value, AccumDepr: depr}
	if err := CreateCard(db, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCardNetValueAndDepreciation(t *testing.T) {
	db := testDB(t)
	a := AssetCard{PlantID: 1, AssetNo: "A-1", AssetName: "泵", Category: "工艺设备", OriginalValue: 100.005, AccumDepr: 20}
	if err := CreateCard(db, &a); err != nil {
		t.Fatal(err)
	}
	if a.NetValue != 80.01 {
		t.Fatalf("net value=%v", a.NetValue)
	}
	if err := AccrueDepreciation(db, a.ID, 80.01); err == nil {
		t.Fatal("expected over-depreciation rejection")
	}
	if err := AccrueDepreciation(db, a.ID, 30); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&a, a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if a.AccumDepr != 50 || a.NetValue != 50.01 {
		t.Fatalf("unexpected card amounts: %+v", a)
	}
}

func TestTransferReceiptAndScrapInterlock(t *testing.T) {
	db := testDB(t)
	a := card(t, db, 1, 600000, 0)
	tx := AssetTransfer{PlantID: 1, ToPlantID: 2, AssetID: a.ID, TransferNo: "T-1", Reason: "统筹调配", Applicant: "张三", ApplicantUserID: 11}
	if err := CreateTransfer(db, &tx); err != nil {
		t.Fatal(err)
	}
	if err := ReceiveTransfer(db, tx.ID, 11, "张三"); err == nil {
		t.Fatal("same actor signed transfer")
	}
	if err := ReceiveTransfer(db, tx.ID, 12, "李四"); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&a, a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if a.PlantID != 2 || a.Status != "在用" {
		t.Fatalf("transfer did not switch plant: %+v", a)
	}

	b := card(t, db, 1, 900000, 0)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		results <- CreateTransfer(db, &AssetTransfer{PlantID: 1, ToPlantID: 2, AssetID: b.ID, TransferNo: "T-race", Reason: "调配", Applicant: "甲", ApplicantUserID: 21})
	}()
	go func() {
		defer wg.Done()
		results <- CreateScrap(db, &AssetScrap{PlantID: 1, AssetID: b.ID, ScrapNo: "S-race", Reason: "报废", Applicant: "乙", ApplicantUserID: 22})
	}()
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("successful transitions=%d", ok)
	}
}

func TestScrapGatesAndIrreversibleWriteoff(t *testing.T) {
	db := testDB(t)
	a := card(t, db, 1, 500000, 100000)
	s := AssetScrap{PlantID: 1, AssetID: a.ID, ScrapNo: "S-1", Reason: "设备老化", Applicant: "王五", ApplicantUserID: 31}
	if err := CreateScrap(db, &s); err != nil {
		t.Fatal(err)
	}
	if err := ApproveScrap(db, s.ID, 32, "赵六", "", "", "", 0); err == nil {
		t.Fatal("high-value appraisal/resolution gate not enforced")
	}
	if err := ApproveScrap(db, s.ID, 31, "王五", "鉴定-1", "决议-1", "", 0); err == nil {
		t.Fatal("same actor approved scrap")
	}
	if err := ApproveScrap(db, s.ID, 32, "赵六", "鉴定-1", "决议-1", "", 10); err == nil {
		t.Fatal("salvage voucher gate not enforced")
	}
	if err := ApproveScrap(db, s.ID, 32, "赵六", "鉴定-1", "决议-1", "收款-1", 10); err != nil {
		t.Fatal(err)
	}
	if err := ApproveScrap(db, s.ID, 33, "钱七", "鉴定-2", "决议-2", "收款-2", 1); err == nil {
		t.Fatal("scrap was reversible")
	}
	if err := CreateTransfer(db, &AssetTransfer{PlantID: 1, ToPlantID: 2, AssetID: a.ID, TransferNo: "T-after", Reason: "调拨", Applicant: "陈一"}); err == nil {
		t.Fatal("written-off asset could be transferred")
	}
}

func TestStocktakeIdentityAndDemoIdempotence(t *testing.T) {
	db := testDB(t)
	a := card(t, db, 1, 1000, 250)
	s := AssetStocktake{PlantID: 1, AssetID: a.ID, StocktakeNo: "ST-1", StocktakeYear: 2026, BookNetValue: 999, Result: "相符", Counter: "盘点员", CounterUserID: 41}
	if err := CreateStocktake(db, &s); err != nil {
		t.Fatal(err)
	}
	if s.BookNetValue != 750 {
		t.Fatalf("client book value was not replaced: %v", s.BookNetValue)
	}
	if err := ReviewStocktake(db, s.ID, 41, "盘点员"); err == nil {
		t.Fatal("same actor reviewed stocktake")
	}
	if err := ReviewStocktake(db, s.ID, 42, "复核员"); err != nil {
		t.Fatal(err)
	}
	if err := ReviewStocktake(db, s.ID, 43, "另一人"); err == nil {
		t.Fatal("stocktake was reviewed twice")
	}

	if err := db.Create(&model.Plant{OrgID: 1, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{OrgID: 2, Name: "二厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range []any{&AssetCard{}, &AssetTransfer{}, &AssetScrap{}, &AssetStocktake{}} {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		want := int64(2)
		if i == 0 || i == 3 {
			want = 3
		}
		if n != want {
			t.Fatalf("%T rows=%d, want %d", m, n, want)
		}
	}
}

func TestPlantScopeRejectsNilNonAdminAndCrossPlant(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateCard(db, &AssetCard{PlantID: 1, AssetNo: "SCOPE-1", AssetName: "泵", Category: "工艺设备"}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	request := func(sc *mw.Scope, query string) int {
		r := gin.New()
		r.GET("/cards", func(c *gin.Context) { c.Set("sw.scope", sc); (&Handler{db}).cards(c) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/cards"+query, nil))
		return w.Code
	}
	if got := request(&mw.Scope{Role: "user", PlantIDs: []uint{1}}, "?plantId=2"); got != 403 {
		t.Fatalf("cross-plant status=%d", got)
	}
	if got := request(&mw.Scope{Role: "user", PlantIDs: nil}, ""); got != 403 {
		t.Fatalf("nil non-admin scope status=%d", got)
	}
}
