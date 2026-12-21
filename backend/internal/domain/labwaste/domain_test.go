package labwaste

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:labwaste_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestExpiredReagentAndReplenishmentRemainFrozen(t *testing.T) {
	db := testDB(t)
	past := time.Now().Add(-time.Hour)
	r := LabReagent{PlantID: 1, ReagentCode: "R1", Name: "试剂", Category: "剧毒", StockGram: 20, ExpiryDate: &past}
	if e := createReagent(db, &r); e != nil {
		t.Fatal(e)
	}
	if r.Status != "过期冻结" {
		t.Fatal(r.Status)
	}
	e := createTxn(db, &ReagentTxn{PlantID: 1, ReagentID: r.ID, TxnNo: "T1", TxnType: "领用", QtyGram: 1, Purpose: "检验"})
	if e == nil {
		t.Fatal("expired reagent accepted")
	}
	if e = adjustStock(db, r.ID, []uint{1}, 10); e == nil {
		t.Fatal("expired reagent replenished")
	}
	var got LabReagent
	db.First(&got, r.ID)
	if got.Status != "过期冻结" || got.StockGram != 20 {
		t.Fatalf("frozen stock changed: %+v", got)
	}
}
func TestConcurrentIssueCannotOverspend(t *testing.T) {
	db := testDB(t)
	r := LabReagent{PlantID: 1, ReagentCode: "R2", Name: "试剂", Category: "易制爆", StockGram: 10, Status: "在库"}
	db.Create(&r)
	for i := 0; i < 8; i++ {
		row := ReagentTxn{PlantID: 1, ReagentID: r.ID, TxnNo: string(rune('A' + i)), TxnType: "领用", QtyGram: 2, Purpose: "分析", Applicant: "申请人", ApplicantUserID: 10, Status: "待复核"}
		db.Create(&row)
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		var row ReagentTxn
		db.Order("id").Offset(i).First(&row)
		wg.Add(1)
		go func(x ReagentTxn) {
			defer wg.Done()
			if confirmTxn(db, x.ID, []uint{1}, "复核人", 20, time.Now()) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(row)
	}
	wg.Wait()
	var got LabReagent
	db.First(&got, r.ID)
	if success != 5 || got.StockGram != 0 {
		t.Fatalf("success=%d stock=%v", success, got.StockGram)
	}
}
func TestDifferentActorAndForgeryAreRejected(t *testing.T) {
	db := testDB(t)
	r := LabReagent{PlantID: 1, ReagentCode: "R3", Name: "试剂", Category: "剧毒", StockGram: 5, Status: "在库"}
	db.Create(&r)
	x := ReagentTxn{PlantID: 1, ReagentID: r.ID, TxnNo: "T3", TxnType: "领用", QtyGram: 1, Purpose: "分析", Applicant: "Alice", ApplicantUserID: 7, Status: "待复核"}
	db.Create(&x)
	if e := confirmTxn(db, x.ID, []uint{1}, "alice", 8, time.Now()); e == nil {
		t.Fatal("same name forgery passed")
	}
	if e := confirmTxn(db, x.ID, []uint{1}, "Bob", 7, time.Now()); e == nil {
		t.Fatal("same user passed")
	}
}
func TestDrumOver90DaysAndFullCannotReceiveMore(t *testing.T) {
	db := testDB(t)
	old := time.Now().Add(-91 * 24 * time.Hour)
	d := WasteDrum{PlantID: 1, DrumCode: "D1", WasteCode: "HW49", CapacityKg: 20, CurrentKg: 5, FirstFillAt: &old, Status: "暂存中"}
	db.Create(&d)
	if e := dumpWaste(db, d.ID, []uint{1}, 1, time.Now()); e == nil {
		t.Fatal("overdue dump accepted")
	}
	d2 := WasteDrum{PlantID: 1, DrumCode: "D2", WasteCode: "HW49", CapacityKg: 10, CurrentKg: 10, Status: "满容待转"}
	db.Create(&d2)
	if e := dumpWaste(db, d2.ID, []uint{1}, 1, time.Now()); e == nil {
		t.Fatal("full drum dump accepted")
	}
	var got WasteDrum
	db.First(&got, d.ID)
	if got.Status != "超期待转" {
		t.Fatalf("status=%s", got.Status)
	}
}
func TestManifestDeviationGateAndClose(t *testing.T) {
	db := testDB(t)
	d := WasteDrum{PlantID: 1, DrumCode: "D3", WasteCode: "HW49", CapacityKg: 10, CurrentKg: 10, Status: "满容待转"}
	db.Create(&d)
	m := WasteManifest{PlantID: 1, DrumID: d.ID, ManifestNo: "M3", Carrier: "承运单位", OutWeightKg: 100, RecvWeightKg: 94, Creator: "Alice", CreatorUserID: 1}
	if e := createManifest(db, &m); e != nil {
		t.Fatal(e)
	}
	if m.Status != "偏差拦截" || m.DeviationPct != 6 {
		t.Fatalf("manifest=%+v", m)
	}
	if e := closeManifest(db, m.ID, []uint{1}, "Bob", 2, "", time.Now()); e == nil {
		t.Fatal("missing note accepted")
	}
	if e := closeManifest(db, m.ID, []uint{1}, "ALICE", 2, "核查", time.Now()); e == nil {
		t.Fatal("same-name reviewer accepted")
	}
	if e := closeManifest(db, m.ID, []uint{1}, "Bob", 2, "复秤确认", time.Now()); e != nil {
		t.Fatal(e)
	}
	var got WasteDrum
	db.First(&got, d.ID)
	if got.Status != "已转出" {
		t.Fatal(got.Status)
	}
}
func TestPlantScopeRejectsCrossPlantAndMissingScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}
	router := gin.New()
	router.GET("/list", func(c *gin.Context) { h.reagents(c) })
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/list", nil)
	router.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("missing scope status=%d body=%s", w.Code, w.Body.String())
	}
	router2 := gin.New()
	router2.GET("/list", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
		h.reagents(c)
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/list?plantId=2", nil)
	router2.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("cross plant status=%d", w.Code)
	}
	router3 := gin.New()
	router3.GET("/list", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil}); h.reagents(c) })
	w = httptest.NewRecorder()
	router3.ServeHTTP(w, httptest.NewRequest("GET", "/list", nil))
	if w.Code != 403 {
		t.Fatalf("nil plant scope status=%d", w.Code)
	}
}
func TestPolishDemoDataIsIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key autoincrement)").Error; e != nil {
		t.Fatal(e)
	}
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&LabReagent{}, &ReagentTxn{}, &WasteDrum{}, &WasteManifest{}} {
		var n int64
		db.Model(m).Count(&n)
		if n != 2 {
			t.Fatalf("non-idempotent table %T count=%d", m, n)
		}
	}
}
