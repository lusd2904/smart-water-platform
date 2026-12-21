package cisfin

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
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
