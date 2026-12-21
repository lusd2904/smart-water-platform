package chemstock

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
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
func bay(t *testing.T, db *gorm.DB, p uint, class string) StorageBay {
	t.Helper()
	b := StorageBay{PlantID: p, BayCode: time.Now().Format("150405.000000000"), BayName: "库位", HazardClass: class, CapacityTon: 50, Status: "正常"}
	if e := db.Create(&b).Error; e != nil {
		t.Fatal(e)
	}
	return b
}
func lot(t *testing.T, db *gorm.DB, p uint, b StorageBay, class string, q float64, expiry time.Time) ChemLot {
	t.Helper()
	exp := expiry
	r := ChemLot{PlantID: p, BayID: b.ID, LotNo: time.Now().Format("150405.000000000"), ChemName: "药剂", HazardClass: class, QtyTon: q, ExpiryDate: &exp}
	if e := CreateLot(db, &r); e != nil {
		t.Fatal(e)
	}
	return r
}
func TestMSDSCombinations(t *testing.T) {
	for _, pair := range [][2]string{{"强酸", "强氧化剂"}, {"强酸", "强碱"}, {"强氧化剂", "还原有机物"}} {
		db := testDB(t)
		b := bay(t, db, 1, "一般药剂")
		lot(t, db, 1, b, pair[0], 1, time.Now().AddDate(1, 0, 0))
		r := ChemLot{PlantID: 1, BayID: b.ID, LotNo: "B", ChemName: "药剂", HazardClass: pair[1], QtyTon: 1}
		if e := CreateLot(db, &r); e == nil {
			t.Fatalf("expected incompatible %v", pair)
		}
	}
}
func TestDualLockAndConcurrentStock(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	l := lot(t, db, 1, b, "一般药剂", 1, time.Now().AddDate(1, 0, 0))
	mk := func(no string) ChemTxn {
		return ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: no, TxnType: "出库", QtyTon: .7, Handler: "Alice"}
	}
	a, c := mk("A"), mk("B")
	if e := CreateTxn(db, &a); e != nil {
		t.Fatal(e)
	}
	if e := CreateTxn(db, &c); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, a.ID, " alice "); e == nil {
		t.Fatal("same person")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for _, id := range []uint{a.ID, c.ID} {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if ConfirmTxn(db, id, "Bob") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("confirmed %d", ok)
	}
	var got ChemLot
	if e := db.First(&got, l.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.QtyTon < 0 || got.QtyTon > .31 {
		t.Fatalf("bad stock %v", got.QtyTon)
	}
}
func TestExpiryAndReceipt(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	l := lot(t, db, 1, b, "一般药剂", 1, time.Now().Add(-time.Hour))
	if l.Status != "过期冻结" {
		t.Fatal(l.Status)
	}
	tx := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "out", TxnType: "出库", QtyTon: .2, Handler: "A"}
	if e := CreateTxn(db, &tx); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, tx.ID, "B"); e == nil {
		t.Fatal("expired outbound accepted")
	}
	in := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "in", TxnType: "入库", QtyTon: .2, Handler: "A"}
	if e := CreateTxn(db, &in); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, in.ID, "B"); e != nil {
		t.Fatal(e)
	}
}
func TestStocktakeAndRaces(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	l := lot(t, db, 1, b, "一般药剂", 1, time.Now().AddDate(1, 0, 0))
	a := StocktakeAudit{PlantID: 1, LotID: l.ID, AuditNo: "A", CountedQtyTon: 1.236, Counter: "C"}
	if e := CreateStocktake(db, &a); e != nil {
		t.Fatal(e)
	}
	if a.BookQtyTon != 1 || a.DiffTon != .24 {
		t.Fatalf("%+v", a)
	}
	if e := ApproveStocktake(db, a.ID, "c"); e == nil {
		t.Fatal("same approver")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ApproveStocktake(db, a.ID, "D") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("approved %d", ok)
	}
	var got ChemLot
	db.First(&got, l.ID)
	if got.QtyTon != a.CountedQtyTon {
		t.Fatal(got.QtyTon)
	}
}
func TestCrossPlantAndDemoIdempotent(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	r := ChemLot{PlantID: 2, BayID: b.ID, LotNo: "x", ChemName: "x", HazardClass: "一般药剂", QtyTon: 1}
	if e := CreateLot(db, &r); e == nil {
		t.Fatal("cross plant bay accepted")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
}
func TestScopeNilPlantIDsFailClosed(t *testing.T) {
	db := testDB(t)
	if got := scopePlantIDs(db, "admin", nil); len(got) != 0 {
		t.Fatalf("admin without plants table must be closed: %v", got)
	}
	if got := scopePlantIDs(db, "operator", nil); got != nil {
		t.Fatalf("non-admin nil scope must stay nil: %v", got)
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if got := scopePlantIDs(db, "admin", nil); len(got) != 0 {
		t.Fatalf("admin empty plants must remain closed: %v", got)
	}
	p := model.Plant{Name: "Plant A"}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if got := scopePlantIDs(db, " ADMIN ", nil); len(got) != 1 || got[0] != p.ID {
		t.Fatalf("admin fallback = %v", got)
	}
	if got := scopePlantIDs(db, "operator", []uint{p.ID}); len(got) != 1 || got[0] != p.ID {
		t.Fatalf("scoped ids = %v", got)
	}
}
func TestSameUserSpoofedNameBlocked(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	l := lot(t, db, 1, b, "一般药剂", 2, time.Now().AddDate(1, 0, 0))
	tx := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "TX-SPOOF", TxnType: "出库", QtyTon: 0.2, Handler: "张三", HandlerUserID: 101}
	if e := CreateTxn(db, &tx); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxnByActor(db, tx.ID, "李四", 101); e == nil {
		t.Fatal("same user spoofed name confirmed txn")
	}
	if e := ConfirmTxnByActor(db, tx.ID, "李四", 102); e != nil {
		t.Fatal(e)
	}
	audit := StocktakeAudit{PlantID: 1, LotID: l.ID, AuditNo: "ST-SPOOF", CountedQtyTon: 1.7, Counter: "王五", CounterUserID: 201}
	if e := CreateStocktake(db, &audit); e != nil {
		t.Fatal(e)
	}
	if e := ApproveStocktakeByActor(db, audit.ID, "赵六", 201); e == nil {
		t.Fatal("same user spoofed name approved stocktake")
	}
	if e := ApproveStocktakeByActor(db, audit.ID, "赵六", 202); e != nil {
		t.Fatal(e)
	}
}
func TestExpiredLotCannotUnfreezeByInboundOrStocktake(t *testing.T) {
	db := testDB(t)
	b := bay(t, db, 1, "一般药剂")
	l := lot(t, db, 1, b, "一般药剂", 1, time.Now().Add(-time.Hour))
	if l.Status != "过期冻结" {
		t.Fatalf("期望过期冻结，得到 %s", l.Status)
	}
	in := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "IN-EXP", TxnType: "入库", QtyTon: 0.5, Handler: "A"}
	if e := CreateTxn(db, &in); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, in.ID, "B"); e != nil {
		t.Fatal(e)
	}
	var got ChemLot
	if e := db.First(&got, l.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.Status != "过期冻结" {
		t.Fatalf("入库确认后过期批次被解冻：%s", got.Status)
	}
	out1 := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "OUT-EXP-1", TxnType: "出库", QtyTon: 0.2, Handler: "A"}
	if e := CreateTxn(db, &out1); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, out1.ID, "B"); e == nil {
		t.Fatal("入库后过期批次不应允许出库")
	}
	st := StocktakeAudit{PlantID: 1, LotID: l.ID, AuditNo: "ST-EXP", CountedQtyTon: 2.0, Counter: "C"}
	if e := CreateStocktake(db, &st); e != nil {
		t.Fatal(e)
	}
	if e := ApproveStocktake(db, st.ID, "D"); e != nil {
		t.Fatal(e)
	}
	if e := db.First(&got, l.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.Status != "过期冻结" {
		t.Fatalf("正数盘点后过期批次被解冻：%s", got.Status)
	}
	out2 := ChemTxn{PlantID: 1, BayID: b.ID, LotID: l.ID, TxnNo: "OUT-EXP-2", TxnType: "出库", QtyTon: 0.2, Handler: "A"}
	if e := CreateTxn(db, &out2); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, out2.ID, "B"); e == nil {
		t.Fatal("盘点后过期批次不应允许出库")
	}
	// 原本为“在库”但有效期已过的批次，出库时也必须按有效期拦截。
	past := time.Now().Add(-2 * time.Hour)
	stale := ChemLot{PlantID: 1, BayID: b.ID, LotNo: "STALE-IN-STOCK", ChemName: "药剂", HazardClass: "一般药剂", QtyTon: 1, ExpiryDate: &past, Status: "在库"}
	if e := db.Create(&stale).Error; e != nil {
		t.Fatal(e)
	}
	out3 := ChemTxn{PlantID: 1, BayID: b.ID, LotID: stale.ID, TxnNo: "OUT-STALE", TxnType: "出库", QtyTon: 0.1, Handler: "A"}
	if e := CreateTxn(db, &out3); e != nil {
		t.Fatal(e)
	}
	if e := ConfirmTxn(db, out3.ID, "B"); e == nil {
		t.Fatal("在库但已过期的批次不应允许出库")
	}
}
