package cisfin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return NewEngine(db)
}
func TestInvoiceIdempotencyAndExactRedAmount(t *testing.T) {
	e := testEngine(t)
	first, err := e.ApplyInvoice(EInvoice{PlantID: 1, AccountNo: "A1", BillNo: "B1", IdempotencyKey: "idem-1", Amount: 10.005, TaxAmount: 1.235})
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.ApplyInvoice(EInvoice{PlantID: 1, AccountNo: "A1", BillNo: "B1", IdempotencyKey: "idem-1", Amount: 99, TaxAmount: 9})
	if err != nil || first.ID != second.ID {
		t.Fatalf("idempotent request mismatch: %v", err)
	}
	otherPlant, err := e.ApplyInvoice(EInvoice{PlantID: 2, AccountNo: "A2", BillNo: "B2", IdempotencyKey: "idem-1", Amount: 15, TaxAmount: 1.5})
	if err != nil || otherPlant.ID == first.ID {
		t.Fatalf("idempotency key crossed plant boundary: %#v %v", otherPlant, err)
	}
	issued, err := e.IssueInvoice(first.ID)
	if err != nil || issued.InvoiceNo == "" {
		t.Fatalf("issue failed: %v", err)
	}
	if _, err = e.RedInvoice(issued.ID, issued.Amount+.01, issued.TaxAmount, "金额错误"); err == nil {
		t.Fatal("expected exact red invoice amount check")
	}
	if _, err = e.RedInvoice(issued.ID, issued.Amount, issued.TaxAmount, "冲红"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.RedInvoice(issued.ID, issued.Amount, issued.TaxAmount, "重复"); err == nil {
		t.Fatal("expected duplicate red invoice rejection")
	}
}

func TestConcurrentRedInvoiceOnlyCreatesOne(t *testing.T) {
	e := testEngine(t)
	v, err := e.ApplyInvoice(EInvoice{PlantID: 1, AccountNo: "A", BillNo: "B", IdempotencyKey: "idem-red", Amount: 20, TaxAmount: 2})
	if err != nil {
		t.Fatal(err)
	}
	v, err = e.IssueInvoice(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var successes int
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.RedInvoice(v.ID, v.Amount, v.TaxAmount, "并发红冲"); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	var count int64
	if err := e.DB.Model(&EInvoice{}).Where("plant_id = ? AND original_id = ?", v.PlantID, v.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if successes != 1 || count != 1 {
		t.Fatalf("并发红冲成功数=%d，红字票数=%d", successes, count)
	}
}
func TestHearingWorkflowAndPreview(t *testing.T) {
	e := testEngine(t)
	h := TariffHearing{PlantID: 1, Version: "2026-01", Status: "draft", OldRate: 2, NewRate: 2.5}
	if err := e.DB.Create(&h).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := e.AdvanceHearing(h.ID, "activate", "", "", 0); err == nil {
		t.Fatal("draft must not activate")
	}
	h, err := e.AdvanceHearing(h.ID, "hearing", "居民代表听证", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AdvanceHearing(h.ID, "public", "", "", 6); err == nil {
		t.Fatal("public period below seven days must fail")
	}
	h, err = e.AdvanceHearing(h.ID, "public", "", "", 7)
	if err != nil {
		t.Fatal(err)
	}
	h, err = e.AdvanceHearing(h.ID, "approve", "", "审批人", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AdvanceHearing(h.ID, "activate", "", "", 0); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewImpact(2, 2.5, 10)
	if err != nil || preview["delta"] != 5 {
		t.Fatalf("unexpected preview: %#v %v", preview, err)
	}
}
func TestAuditSignalRequiresFieldReviewAndRounding(t *testing.T) {
	e := testEngine(t)
	u := KeyUser{PlantID: 1, AccountNo: "U1", SeasonalBaseline: 100, RecentUsage: 180, NightMinFlow: 2}
	if err := e.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	signal := ScoreUser(u)
	if signal.Score < 70 || signal.Evidence == "" || signal.Status != "ai_review" {
		t.Fatalf("unexpected AI signal: %#v", signal)
	}
	if err := e.CreateSignal(&signal); err != nil {
		t.Fatal(err)
	}
	if err := e.DB.Where("key_user_id = ?", u.ID).First(&signal).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.VerifySignal(signal.ID, false, "复核人", 20); err == nil {
		t.Fatal("unverified AI lead must not become recovery")
	}
	if err := e.VerifySignal(signal.ID, true, "复核人", 20.126); err != nil {
		t.Fatal(err)
	}
	var saved AuditSignal
	if err := e.DB.First(&saved, signal.ID).Error; err != nil || saved.RecoveryAmount != httputil.Round2(20.126) {
		t.Fatalf("rounded recovery amount not stored: %#v %v", saved, err)
	}
}
func TestRefundRequiresDifferentPeopleAndRuleLock(t *testing.T) {
	e := testEngine(t)
	d := CollectionDetail{PlantID: 1, ChannelTxnNo: "TX-1", BillNo: "B1", AccountNo: "A1", Amount: 12}
	if err := e.DB.Create(&d).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.Refund(d.ID, "申请人", "申请人"); err == nil {
		t.Fatal("same person must not review refund")
	}
	r := ClearingRule{PlantID: 1, Version: "V1", Channel: "bank", Locked: true}
	if err := e.DB.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	r.FeeRate = .2
	if err := e.SaveRule(r); err == nil {
		t.Fatal("locked rule must not be modified")
	}
}

func TestReconcileRequiresBothKeysAndChecksAccountAndAmount(t *testing.T) {
	e := testEngine(t)
	local := CollectionDetail{PlantID: 1, ChannelTxnNo: "TX-1", BillNo: "B1", AccountNo: "A1", Amount: 12.34, Status: "pending"}
	if err := e.DB.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	_, rows, err := e.Reconcile(1, "BATCH-1", "测试银行", []BankLine{{ChannelTxnNo: "TX-1", BillNo: "B1", AccountNo: "A1", Amount: 12.34}})
	if err != nil || len(rows) != 1 || rows[0].Status != "matched" {
		t.Fatalf("matching channel transaction and bill should reconcile: %#v %v", rows, err)
	}
	_, rows, err = e.Reconcile(1, "BATCH-2", "测试银行", []BankLine{{ChannelTxnNo: "TX-1", BillNo: "B1", AccountNo: "OTHER", Amount: 12}})
	if err != nil || len(rows) != 1 || rows[0].Status != "exception" || rows[0].Exception != "户号不符" {
		t.Fatalf("account mismatch should enter exception queue: %#v %v", rows, err)
	}
	_, rows, err = e.Reconcile(1, "BATCH-3", "测试银行", []BankLine{{ChannelTxnNo: "TX-1", BillNo: "WRONG", AccountNo: "A1", Amount: 12.34}})
	if err != nil || len(rows) != 1 || rows[0].Status != "exception" {
		t.Fatalf("missing bill match should enter exception queue: %#v %v", rows, err)
	}
}

func TestReconcileRepeatedBatchDoesNotAccumulate(t *testing.T) {
	e := testEngine(t)
	line := []BankLine{{ChannelTxnNo: "TX-REPEAT", BillNo: "B-REPEAT", AccountNo: "A", Amount: 12.34}}
	first, rows, err := e.Reconcile(3, "BATCH-REPEAT", "测试银行", line)
	if err != nil || len(rows) != 1 {
		t.Fatalf("首次对账失败：%v", err)
	}
	second, rows, err := e.Reconcile(3, "BATCH-REPEAT", "测试银行", line)
	if err != nil || len(rows) != 1 {
		t.Fatalf("重复对账失败：%v", err)
	}
	var count int64
	if err := e.DB.Model(&CollectionDetail{}).Where("batch_id = ?", first.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if first.TotalAmount != second.TotalAmount || second.TotalAmount != 12.34 || count != 1 {
		t.Fatalf("重复对账发生累加：首次=%v 二次=%v 明细=%d", first.TotalAmount, second.TotalAmount, count)
	}
}

func TestPolishDemoDataEmptyAndIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:cisfin-demo-empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&EInvoice{}) {
		t.Fatal("empty database must not create cisfin tables")
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&EInvoice{}) {
		t.Fatal("plants table without rows must not create cisfin tables")
	}
	for i := 1; i <= 4; i++ {
		if err := db.Create(&model.Plant{OrgID: uint(i), Name: fmt.Sprintf("演示厂站%d", i), Status: "active"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	models := []any{&EInvoice{}, &CollectionBatch{}, &CollectionDetail{}, &ClearingRule{}, &TariffHearing{}, &KeyUser{}, &AuditSignal{}}
	counts := make([]int64, len(models))
	for i, model := range models {
		if err := db.Model(model).Count(&counts[i]).Error; err != nil {
			t.Fatal(err)
		}
		if counts[i] < 3 {
			t.Fatalf("%T has %d demo rows", model, counts[i])
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, model := range models {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != counts[i] {
			t.Fatalf("%T demo data duplicated: before=%d after=%d", model, counts[i], count)
		}
	}
}

func TestHTTPRoutesCoverCisFinLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := testEngine(t)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); c.Next() })
	NewHandler(e.DB).Register(router.Group("/api/biz/t60-cis-fin"))
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var result map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		return w.Code, result
	}
	data := func(result map[string]any) map[string]any {
		t.Helper()
		out, ok := result["data"].(map[string]any)
		if !ok {
			t.Fatalf("missing response data: %#v", result)
		}
		return out
	}
	if code, _ := call(http.MethodGet, "/api/biz/t60-cis-fin/overview", nil); code != 200 {
		t.Fatalf("overview status %d", code)
	}
	code, result := call(http.MethodPost, "/api/biz/t60-cis-fin/einvoices", map[string]any{"plantId": 1, "accountNo": "户号一", "billNo": "账单一", "idempotencyKey": "http-key-1", "amount": 100, "taxAmount": 6})
	if code != 200 {
		t.Fatalf("invoice apply: %d %#v", code, result)
	}
	invoiceID := int(data(result)["id"].(float64))
	code, _ = call(http.MethodPost, fmt.Sprintf("/api/biz/t60-cis-fin/einvoices/%d/issue", invoiceID), map[string]any{})
	if code != 200 {
		t.Fatalf("invoice issue status %d", code)
	}
	code, _ = call(http.MethodPost, fmt.Sprintf("/api/biz/t60-cis-fin/einvoices/%d/red", invoiceID), map[string]any{"amount": 99, "taxAmount": 6})
	if code != 400 {
		t.Fatalf("invalid red invoice status %d", code)
	}
	code, _ = call(http.MethodPost, fmt.Sprintf("/api/biz/t60-cis-fin/einvoices/%d/red", invoiceID), map[string]any{"amount": 100, "taxAmount": 6, "reason": "校验通过"})
	if code != 200 {
		t.Fatalf("red invoice status %d", code)
	}
	code, result = call(http.MethodPost, "/api/biz/t60-cis-fin/collections", map[string]any{"plantId": 1, "channelTxnNo": "渠道一", "billNo": "账单二", "accountNo": "户号二", "amount": 88})
	if code != 200 {
		t.Fatalf("collection registration: %d %#v", code, result)
	}
	collectionID := int(data(result)["id"].(float64))
	code, _ = call(http.MethodPost, "/api/biz/t60-cis-fin/collections/reconcile", map[string]any{"plantId": 1, "batchNo": "对账批次HTTP", "bankName": "测试银行", "lines": []any{map[string]any{"channelTxnNo": "渠道一", "billNo": "账单二", "accountNo": "户号二", "amount": 88}}})
	if code != 200 {
		t.Fatalf("reconcile status %d", code)
	}
	refundPath := fmt.Sprintf("/api/biz/t60-cis-fin/collections/%d/refund-review", collectionID)
	code, _ = call(http.MethodPost, refundPath, map[string]any{"applicant": "甲", "reviewer": "甲"})
	if code != 400 {
		t.Fatalf("same-person refund review status %d", code)
	}
	code, _ = call(http.MethodPost, refundPath, map[string]any{"applicant": "甲", "reviewer": "乙"})
	if code != 200 {
		t.Fatalf("refund review status %d", code)
	}
	code, result = call(http.MethodPost, "/api/biz/t60-cis-fin/tariff-hearings", map[string]any{"plantId": 1, "version": "听证HTTP-1", "oldRate": 2, "newRate": 2.5})
	if code != 200 {
		t.Fatalf("hearing creation: %d %#v", code, result)
	}
	hearingID := int(data(result)["id"].(float64))
	advance := fmt.Sprintf("/api/biz/t60-cis-fin/tariff-hearings/%d/advance", hearingID)
	code, _ = call(http.MethodPost, advance, map[string]any{"action": "activate"})
	if code != 400 {
		t.Fatalf("early activation status %d", code)
	}
	steps := []map[string]any{{"action": "hearing", "record": "居民代表参加听证"}, {"action": "public", "publicDays": 7}, {"action": "approve", "approver": "审批人"}, {"action": "activate"}}
	for _, step := range steps {
		code, _ = call(http.MethodPost, advance, step)
		if code != 200 {
			t.Fatalf("hearing workflow step %#v: %d", step, code)
		}
	}
	code, result = call(http.MethodPost, "/api/biz/t60-cis-fin/tariff-hearings/preview", map[string]any{"oldRate": 2, "newRate": 2.5, "usage": 10})
	if code != 200 || data(result)["delta"] != float64(5) {
		t.Fatalf("preview response: %d %#v", code, result)
	}
	user := KeyUser{PlantID: 1, AccountNo: "重点户HTTP", SeasonalBaseline: 100, RecentUsage: 190, NightMinFlow: 2}
	if err := e.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	code, result = call(http.MethodPost, fmt.Sprintf("/api/biz/t60-cis-fin/key-users/%d/score", user.ID), map[string]any{})
	if code != 200 {
		t.Fatalf("AI score status %d %#v", code, result)
	}
	signalID := int(data(result)["id"].(float64))
	verify := fmt.Sprintf("/api/biz/t60-cis-fin/audit-signals/%d/verify", signalID)
	code, _ = call(http.MethodPost, verify, map[string]any{"fieldChecked": true, "reviewer": "复核员", "recoveryAmount": "12.5"})
	if code != 400 {
		t.Fatalf("string recovery amount should fail binding: %d", code)
	}
	code, _ = call(http.MethodPost, verify, map[string]any{"fieldChecked": false, "reviewer": "复核员", "recoveryAmount": 12.5})
	if code != 400 {
		t.Fatalf("unchecked field review should fail: %d", code)
	}
	code, _ = call(http.MethodPost, verify, map[string]any{"fieldChecked": true, "reviewer": "复核员", "recoveryAmount": 12.5})
	if code != 200 {
		t.Fatalf("verified recovery status %d", code)
	}
	var saved AuditSignal
	if err := e.DB.First(&saved, signalID).Error; err != nil || saved.RecoveryAmount != 12.5 {
		t.Fatalf("recovery amount was not persisted: %#v %v", saved, err)
	}
}
