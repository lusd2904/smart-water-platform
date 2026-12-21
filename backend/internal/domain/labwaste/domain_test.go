package labwaste

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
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
	var p1Drum WasteDrum
	if e := db.Where("plant_id = ?", 1).First(&p1Drum).Error; e != nil {
		t.Fatal(e)
	}
	if p1Drum.Status != "超期待转" && p1Drum.Status != "满容待转" {
		t.Fatalf("plant 1 demo drum status inconsistent with manifest: %s", p1Drum.Status)
	}
	var p1Manifest WasteManifest
	if e := db.Where("plant_id = ?", 1).First(&p1Manifest).Error; e != nil {
		t.Fatal(e)
	}
	if e := closeManifest(db, p1Manifest.ID, []uint{1}, "复核主管", 999, "抽检复核一致", time.Now()); e != nil {
		t.Fatalf("plant 1 demo manifest should close cleanly: %v", e)
	}
}

func TestAuditEmptyDrumForgedFillFreezeCommitAndPutScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	_ = db.Create(&model.User{Base: model.Base{ID: 301}, Username: "labuser", Name: "危废员"}).Error

	// 1) adjustStock 事务内发现刚过期试剂时，落库 "过期冻结" 必须提交而非随错误回滚
	past := time.Now().Add(-2 * time.Hour)
	staleInStock := LabReagent{PlantID: 1, ReagentCode: "R-STALE", Name: "刚过期仍在库试剂", Category: "剧毒", StockGram: 50, Unit: "g", ExpiryDate: &past, Status: "在库"}
	if e := db.Create(&staleInStock).Error; e != nil {
		t.Fatal(e)
	}
	if e := adjustStock(db, staleInStock.ID, []uint{1}, 10); e == nil {
		t.Fatal("expired reagent adjustStock must return error")
	}
	var reloadedReagent LabReagent
	if e := db.First(&reloadedReagent, staleInStock.ID).Error; e != nil {
		t.Fatal(e)
	}
	if reloadedReagent.Status != "过期冻结" || reloadedReagent.StockGram != 50 {
		t.Fatalf("expected committed 过期冻结 with stock=50, got %+v", reloadedReagent)
	}

	// 2) HTTP POST /drums 空桶伪造 90 天前 firstFillAt 必须强制清空为 nil；POST /manifests 清空 reviewNote
	var curScope *mw.Scope
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if curScope != nil {
			c.Set("sw.scope", curScope)
		}
		c.Next()
	})
	Register(router.Group("/api/biz/t75-lab-waste"), db)

	doReq := func(method, path string, payload any) *httptest.ResponseRecorder {
		var raw []byte
		if payload != nil {
			raw, _ = json.Marshal(payload)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	curScope = &mw.Scope{UserID: 301, Role: "operator", PlantIDs: []uint{1}}
	forgedOld := time.Now().Add(-120 * 24 * time.Hour)
	rec := doReq(http.MethodPost, "/api/biz/t75-lab-waste/drums", map[string]any{
		"plantId": 1, "drumCode": "DR-EMPTY-FORGE", "wasteCode": "HW49", "capacityKg": 100, "currentKg": 0, "firstFillAt": forgedOld,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /drums failed %d: %s", rec.Code, rec.Body.String())
	}
	var emptyDrum WasteDrum
	if e := db.Where("drum_code = ?", "DR-EMPTY-FORGE").First(&emptyDrum).Error; e != nil {
		t.Fatal(e)
	}
	if emptyDrum.FirstFillAt != nil || emptyDrum.Status != "暂存中" {
		t.Fatalf("0kg drum must clear FirstFillAt and remain 暂存中, got %+v", emptyDrum)
	}
	if rec = doReq(http.MethodPost, "/api/biz/t75-lab-waste/manifests", map[string]any{
		"plantId": 1, "drumId": emptyDrum.ID, "manifestNo": "MF-BYPASS", "carrier": "转运商", "outWeightKg": 10, "recvWeightKg": 10,
	}); rec.Code == http.StatusOK {
		t.Fatal("empty drum should not pass manifest gate")
	}

	fullDrum := WasteDrum{PlantID: 1, DrumCode: "DR-FULL-NOTE", WasteCode: "HW49", CapacityKg: 50, CurrentKg: 50, Status: "满容待转"}
	_ = db.Create(&fullDrum).Error
	rec = doReq(http.MethodPost, "/api/biz/t75-lab-waste/manifests", map[string]any{
		"plantId": 1, "drumId": fullDrum.ID, "manifestNo": "MF-NOTE-CLEAN", "carrier": "转运商", "outWeightKg": 50, "recvWeightKg": 49, "reviewNote": "伪造备注",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /manifests failed %d: %s", rec.Code, rec.Body.String())
	}
	var createdManifest WasteManifest
	_ = db.Where("manifest_no = ?", "MF-NOTE-CLEAN").First(&createdManifest).Error
	if createdManifest.ReviewNote != "" {
		t.Fatalf("expected empty ReviewNote on POST /manifests, got %q", createdManifest.ReviewNote)
	}

	// 3) 非 admin 空范围调用所有 PUT / dump 写接口严格返回 403
	curScope = &mw.Scope{UserID: 301, Role: "operator", PlantIDs: nil}
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodPut, "/api/biz/t75-lab-waste/reagents/1/stock"},
		{http.MethodPut, "/api/biz/t75-lab-waste/reagent-txns/1/confirm"},
		{http.MethodPut, "/api/biz/t75-lab-waste/manifests/1/close"},
		{http.MethodPost, "/api/biz/t75-lab-waste/drums/1/dump"},
	} {
		r := doReq(tc.method, tc.path, map[string]any{"delta": 1, "addKg": 1, "reviewNote": "x"})
		if r.Code != http.StatusForbidden {
			t.Fatalf("%s %s expected 403 for empty scope, got %d: %s", tc.method, tc.path, r.Code, r.Body.String())
		}
	}
}
