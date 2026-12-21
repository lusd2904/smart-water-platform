package cisinvoice

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
	})
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedUsersAndPlants(t *testing.T, db *gorm.DB) {
	t.Helper()
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 101, Name: "城东自来水厂", ShortName: "城东水厂"},
		{Base: model.Base{ID: 2}, OrgID: 102, Name: "城西自来水厂", ShortName: "城西水厂"},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	users := []model.User{
		{Base: model.Base{ID: 101}, Username: "u101", Name: "开票员甲"},
		{Base: model.Base{ID: 102}, Username: "u102", Name: "红冲申请人乙"},
		{Base: model.Base{ID: 103}, Username: "u103", Name: "复核主管丙"},
		{Base: model.Base{ID: 104}, Username: "u104", Name: "财务总监丁"},
		{Base: model.Base{ID: 105}, Username: "u105", Name: "无范围员"},
		{Base: model.Base{ID: 106}, Username: "u106", Name: "开票员甲"},
		{Base: model.Base{ID: 107}, Username: "u107", Name: "红冲申请人乙"},
	}
	for _, u := range users {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func newRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t84-cis-invoice", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func assertHTTPCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with status %d, got nil", want)
	}
	var re requestError
	if !errors.As(err, &re) || re.code != want {
		t.Fatalf("expected status %d, got %v", want, err)
	}
}

func doJSON(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	}
	r.ServeHTTP(w, req)
	return w
}

func TestEmptyScopeWrite403AndEmptyListJSON(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)

	// 1. 正常范围空库列表返回 JSON 空切片 [] 而非 null
	rP1 := newRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	for _, path := range []string{"/bills", "/invoices", "/red-notes", "/tax-closes"} {
		w := doJSON(rP1, http.MethodGet, "/api/biz/t84-cis-invoice"+path, "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d: %s", path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), `"list":null`) {
			t.Fatalf("GET %s returned null list instead of []: %s", path, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s expected empty list [], got: %s", path, w.Body.String())
		}
	}

	// 2. 非 admin 空 PlantIDs：GET 200 空切片 []，所有 POST/PUT 写入口全部 403（即使 uid==0）
	rEmpty := newRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	for _, path := range []string{"/bills", "/invoices", "/red-notes", "/tax-closes"} {
		w := doJSON(rEmpty, http.MethodGet, "/api/biz/t84-cis-invoice"+path, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("empty scope GET %s expected 200 with [], got %d: %s", path, w.Code, w.Body.String())
		}
	}

	writeCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t84-cis-invoice/bills", `{"plantId":1,"billNo":"B1","customerName":"客户A","taxNo":"913201","periodMonth":"2026-06","paidYuan":100}`},
		{http.MethodPost, "/api/biz/t84-cis-invoice/invoices", `{"plantId":1,"billId":1,"invoiceNo":"INV1","invoiceType":"数电专票","amountYuan":100}`},
		{http.MethodPost, "/api/biz/t84-cis-invoice/red-notes", `{"plantId":1,"invoiceId":1,"redNo":"RED1","reason":"换票"}`},
		{http.MethodPut, "/api/biz/t84-cis-invoice/red-notes/1/approve", `{}`},
		{http.MethodPut, "/api/biz/t84-cis-invoice/red-notes/1/reject", `{}`},
		{http.MethodPost, "/api/biz/t84-cis-invoice/tax-closes", `{"plantId":1,"periodMonth":"2026-06"}`},
		{http.MethodPut, "/api/biz/t84-cis-invoice/tax-closes/1/close", `{}`},
	}
	for _, tc := range writeCases {
		w := doJSON(rEmpty, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. nil scope 全部 403
	rNil := newRouter(db, nil)
	w := doJSON(rNil, http.MethodPut, "/api/biz/t84-cis-invoice/red-notes/1/approve", `{}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("nil scope PUT expected 403, got %d", w.Code)
	}
}

func TestConcurrent10GoroutinesNoOverIssue(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)
	now := time.Now().UTC()

	bill := WaterBillQuota{
		BillNo:        "B-CONC-01",
		PlantID:       1,
		CustomerName:  "并发测试工业户",
		TaxNo:         "91320100MA1CONC01",
		PeriodMonth:   "2026-06",
		PaidYuan:      1000,
		Creator:       "开票员甲",
		CreatorUserID: 101,
	}
	if err := CreateBill(db, &bill, []uint{1}); err != nil {
		t.Fatal(err)
	}

	const workers = 10
	var wg sync.WaitGroup
	var okCount atomic.Int32
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			<-start
			inv := WaterInvoice{
				InvoiceNo:    fmt.Sprintf("INV-CONC-%02d", idx+1),
				BillID:       bill.ID,
				PlantID:      1,
				InvoiceType:  InvoiceTypeSpecial,
				AmountYuan:   300,
				Issuer:       "开票员甲",
				IssuerUserID: 101,
			}
			if err := CreateInvoice(db, &inv, []uint{1}, now); err == nil {
				okCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := okCount.Load(); got != 3 {
		t.Fatalf("expected exactly 3 invoices of 300 yuan from 1000 quota, got %d", got)
	}

	var refreshed WaterBillQuota
	if err := db.First(&refreshed, bill.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.InvoicedYuan != 900 || refreshed.RemainingYuan != 100 || refreshed.Status != BillStatusOpen {
		t.Fatalf("unexpected bill quota after concurrent issue: %+v", refreshed)
	}

	// 再补开 100 元精确归零 -> 置已开足；继续开 0.01 元拦截
	finalInv := WaterInvoice{
		InvoiceNo:    "INV-CONC-FINAL",
		BillID:       bill.ID,
		PlantID:      1,
		InvoiceType:  InvoiceTypeNormal,
		AmountYuan:   100,
		Issuer:       "开票员甲",
		IssuerUserID: 101,
	}
	if err := CreateInvoice(db, &finalInv, []uint{1}, now); err != nil {
		t.Fatalf("expected final 100 yuan invoice to succeed, got %v", err)
	}
	if err := db.First(&refreshed, bill.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.InvoicedYuan != 1000 || refreshed.RemainingYuan != 0 || refreshed.Status != BillStatusFull {
		t.Fatalf("expected bill status 已开足 with 0 remaining, got %+v", refreshed)
	}

	overInv := WaterInvoice{
		InvoiceNo:    "INV-CONC-OVER",
		BillID:       bill.ID,
		PlantID:      1,
		InvoiceType:  InvoiceTypeNormal,
		AmountYuan:   0.01,
		Issuer:       "开票员甲",
		IssuerUserID: 101,
	}
	assertHTTPCode(t, CreateInvoice(db, &overInv, []uint{1}, now), http.StatusConflict)
}

func TestRedNoteThreePartyDualSignRejectApproveReissueAndBadQueryReadback(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)
	now := time.Now().UTC()

	bill := WaterBillQuota{
		BillNo:        "B-RED-01",
		PlantID:       1,
		CustomerName:  "红冲链路测试户",
		TaxNo:         "91320100MA1RED001",
		PeriodMonth:   "2026-07",
		PaidYuan:      500,
		Creator:       "开票员甲",
		CreatorUserID: 101,
	}
	if err := CreateBill(db, &bill, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 满额开票 500 -> 账单变已开足
	inv := WaterInvoice{
		InvoiceNo:    "INV-RED-01",
		BillID:       bill.ID,
		PlantID:      1,
		InvoiceType:  InvoiceTypeSpecial,
		AmountYuan:   500,
		Issuer:       "开票员甲",
		IssuerUserID: 101,
	}
	if err := CreateInvoice(db, &inv, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 1. 乙发起红冲 -> 原发票变红冲待审
	red1 := RedCreditNote{
		RedNo:         "RED-FLOW-01",
		InvoiceID:     inv.ID,
		PlantID:       1,
		Reason:        "客户抬头误填需作废重开",
		Creator:       "红冲申请人乙",
		CreatorUserID: 102,
	}
	if err := CreateRedNote(db, &red1, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 拦截同发票重复发起待审核红冲单
	redDup := RedCreditNote{
		RedNo:         "RED-FLOW-01-DUP",
		InvoiceID:     inv.ID,
		PlantID:       1,
		Reason:        "重复申请",
		Creator:       "红冲申请人乙",
		CreatorUserID: 102,
	}
	assertHTTPCode(t, CreateRedNote(db, &redDup, []uint{1}), http.StatusConflict)

	// 2. 驳回红冲：拦截同申请人，丙通过带 ?plantId=abc 的 HTTP PUT 驳回成功并恢复原发票正常有效
	_, err := RejectRedNote(db, red1.ID, []uint{1}, "红冲申请人乙", 102, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	rApprover := newRouter(db, &mw.Scope{UserID: 103, Role: "operator", PlantIDs: []uint{1}})
	w := doJSON(rApprover, http.MethodPut, fmt.Sprintf("/api/biz/t84-cis-invoice/red-notes/%d/reject?plantId=abc", red1.ID), `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT reject with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var invAfterReject WaterInvoice
	if err := db.First(&invAfterReject, inv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if invAfterReject.Status != InvoiceStatusValid {
		t.Fatalf("expected invoice restored to 正常有效 after reject, got %s", invAfterReject.Status)
	}

	// 3. 乙再次发起红冲，验证三方异人双签：
	//    - uid==0 拒绝
	//    - 同申请人 uid=102 拒绝
	//    - 异 uid=107 但同名(含空白/大小写)拒绝
	//    - 同原开票人 uid=101 拒绝
	//    - 异 uid=106 但同原开票人姓名拒绝
	red2 := RedCreditNote{
		RedNo:         "RED-FLOW-02",
		InvoiceID:     inv.ID,
		PlantID:       1,
		Reason:        "确认换开数电专票",
		Creator:       "红冲申请人乙",
		CreatorUserID: 102,
	}
	if err := CreateRedNote(db, &red2, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// HTTP 入口 uid==0 拦截（有厂站权限但无有效操作人 -> 400）
	rNoUID := newRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}})
	w = doJSON(rNoUID, http.MethodPut, fmt.Sprintf("/api/biz/t84-cis-invoice/red-notes/%d/approve", red2.ID), `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("PUT approve with uid=0 expected 400, got %d: %s", w.Code, w.Body.String())
	}

	_, err = ApproveRedNote(db, red2.ID, []uint{1}, "复核主管丙", 0, now)
	assertHTTPCode(t, err, http.StatusBadRequest)
	_, err = ApproveRedNote(db, red2.ID, []uint{1}, "红冲申请人乙", 102, now)
	assertHTTPCode(t, err, http.StatusBadRequest)
	_, err = ApproveRedNote(db, red2.ID, []uint{1}, "  红冲申请人乙  ", 107, now)
	assertHTTPCode(t, err, http.StatusBadRequest)
	_, err = ApproveRedNote(db, red2.ID, []uint{1}, "开票员甲", 101, now)
	assertHTTPCode(t, err, http.StatusBadRequest)
	_, err = ApproveRedNote(db, red2.ID, []uint{1}, " 开票员甲 ", 106, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 第三人丙通过带 ?plantId=abc 的 HTTP PUT 核准红冲成功
	w = doJSON(rApprover, http.MethodPut, fmt.Sprintf("/api/biz/t84-cis-invoice/red-notes/%d/approve?plantId=abc", red2.ID), `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var invAfterApprove WaterInvoice
	var billAfterApprove WaterBillQuota
	if err := db.First(&invAfterApprove, inv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&billAfterApprove, bill.ID).Error; err != nil {
		t.Fatal(err)
	}
	if invAfterApprove.Status != InvoiceStatusRedReversed {
		t.Fatalf("expected invoice status 已红冲, got %s", invAfterApprove.Status)
	}
	if billAfterApprove.InvoicedYuan != 0 || billAfterApprove.RemainingYuan != 500 || billAfterApprove.Status != BillStatusOpen {
		t.Fatalf("expected bill quota restored to 0/500 可开票, got %+v", billAfterApprove)
	}

	// 4. 额度回补后允许重开新票
	reissue := WaterInvoice{
		InvoiceNo:    "INV-RED-REISSUE-01",
		BillID:       bill.ID,
		PlantID:      1,
		InvoiceType:  InvoiceTypeSpecial,
		AmountYuan:   500,
		Issuer:       "开票员甲",
		IssuerUserID: 101,
	}
	if err := CreateInvoice(db, &reissue, []uint{1}, now); err != nil {
		t.Fatalf("expected reissue after red reversal to succeed, got %v", err)
	}
}

func TestTaxMonthCloseDraftPreservesCreatorBlocksOpenRedAndLocksMonth(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)
	now := time.Now().UTC()

	bill := WaterBillQuota{
		BillNo:        "B-CLOSE-01",
		PlantID:       1,
		CustomerName:  "月结测试水务大户",
		TaxNo:         "91320100MA1CLS001",
		PeriodMonth:   "2026-08",
		PaidYuan:      2000,
		Creator:       "开票员甲",
		CreatorUserID: 101,
	}
	if err := CreateBill(db, &bill, []uint{1}); err != nil {
		t.Fatal(err)
	}

	inv1 := WaterInvoice{
		InvoiceNo:    "INV-CLOSE-01",
		BillID:       bill.ID,
		PlantID:      1,
		InvoiceType:  InvoiceTypeSpecial,
		AmountYuan:   1200,
		Issuer:       "开票员甲",
		IssuerUserID: 101,
	}
	if err := CreateInvoice(db, &inv1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 用户丙(103)生成草稿
	draft1, err := GenerateTaxMonthClose(db, 1, "2026-08", []uint{1}, "复核主管丙", 103)
	if err != nil {
		t.Fatal(err)
	}
	if draft1.Creator != "复核主管丙" || draft1.CreatorUserID != 103 || draft1.TotalIssuedYuan != 1200 || draft1.OpenRedCount != 0 {
		t.Fatalf("unexpected initial draft: %+v", draft1)
	}

	// 发起一笔红冲申请（未闭环）
	red := RedCreditNote{
		RedNo:         "RED-CLOSE-01",
		InvoiceID:     inv1.ID,
		PlantID:       1,
		Reason:        "税率更正",
		Creator:       "红冲申请人乙",
		CreatorUserID: 102,
	}
	if err := CreateRedNote(db, &red, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 用户丁(104)刷新草稿：聚合指标更新，但绝不覆写 Creator / CreatorUserID！
	draft2, err := GenerateTaxMonthClose(db, 1, "2026-08", []uint{1}, "财务总监丁", 104)
	if err != nil {
		t.Fatal(err)
	}
	if draft2.ID != draft1.ID {
		t.Fatalf("expected same draft ID %d, got %d", draft1.ID, draft2.ID)
	}
	if draft2.Creator != "复核主管丙" || draft2.CreatorUserID != 103 {
		t.Fatalf("refresh draft must NOT overwrite creator! got creator=%s uid=%d", draft2.Creator, draft2.CreatorUserID)
	}
	if draft2.OpenRedCount != 1 {
		t.Fatalf("expected OpenRedCount=1 after refresh, got %d", draft2.OpenRedCount)
	}

	// 未闭环红冲阻断月结
	_, err = CloseTaxMonth(db, draft2.ID, []uint{1}, "财务总监丁", 104, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 核准红冲后，先验证原制单人丙(103)不可自审结账，再由丁(104)通过带 ?plantId=abc 的 HTTP PUT 异人结账定稿
	if _, err := ApproveRedNote(db, red.ID, []uint{1}, "财务总监丁", 104, now); err != nil {
		t.Fatal(err)
	}
	_, err = CloseTaxMonth(db, draft2.ID, []uint{1}, "复核主管丙", 103, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	rDing := newRouter(db, &mw.Scope{UserID: 104, Role: "operator", PlantIDs: []uint{1}})
	w := doJSON(rDing, http.MethodPut, fmt.Sprintf("/api/biz/t84-cis-invoice/tax-closes/%d/close?plantId=abc", draft2.ID), `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT close with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var closed TaxMonthClose
	if err := db.First(&closed, draft2.ID).Error; err != nil {
		t.Fatal(err)
	}
	if closed.Status != CloseStatusClosed || closed.TotalIssuedYuan != 1200 || closed.TotalRedYuan != 1200 || closed.OpenRedCount != 0 {
		t.Fatalf("unexpected closed tax month: %+v", closed)
	}

	var lockedBill WaterBillQuota
	if err := db.First(&lockedBill, bill.ID).Error; err != nil {
		t.Fatal(err)
	}
	if lockedBill.Status != BillStatusClosed {
		t.Fatalf("expected bill locked to 月结锁定 after month close, got %s", lockedBill.Status)
	}

	// 月结锁定后：禁新增当月账单、禁开票、禁发起红冲
	err = CreateBill(db, &WaterBillQuota{
		BillNo: "B-CLOSE-LATE", PlantID: 1, CustomerName: "客户", TaxNo: "9132", PeriodMonth: "2026-08",
		PaidYuan: 100, Creator: "开票员甲", CreatorUserID: 101,
	}, []uint{1})
	assertHTTPCode(t, err, http.StatusBadRequest)

	err = CreateInvoice(db, &WaterInvoice{
		InvoiceNo: "INV-CLOSE-LATE", BillID: bill.ID, PlantID: 1, InvoiceType: InvoiceTypeSpecial,
		AmountYuan: 100, Issuer: "开票员甲", IssuerUserID: 101,
	}, []uint{1}, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 准备一张已锁月份的正常有效发票验证禁红冲
	billLocked2 := WaterBillQuota{
		BillNo: "B-CLOSE-02", PlantID: 1, CustomerName: "历史户", TaxNo: "913202", PeriodMonth: "2026-08",
		PaidYuan: 300, InvoicedYuan: 300, RemainingYuan: 0, Status: BillStatusClosed, Creator: "开票员甲", CreatorUserID: 101,
	}
	if err := db.Create(&billLocked2).Error; err != nil {
		t.Fatal(err)
	}
	invLocked := WaterInvoice{
		InvoiceNo: "INV-CLOSE-VALID", BillID: billLocked2.ID, PlantID: 1, InvoiceType: InvoiceTypeNormal,
		AmountYuan: 300, Status: InvoiceStatusValid, Issuer: "开票员甲", IssuerUserID: 101, IssuedAt: &now,
	}
	if err := db.Create(&invLocked).Error; err != nil {
		t.Fatal(err)
	}
	err = CreateRedNote(db, &RedCreditNote{
		RedNo: "RED-CLOSE-LATE", InvoiceID: invLocked.ID, PlantID: 1, Reason: "结账后红冲",
		Creator: "红冲申请人乙", CreatorUserID: 102,
	}, []uint{1})
	assertHTTPCode(t, err, http.StatusBadRequest)
}

func TestRounding0001FutureTimeCrossPlantAndUnique409(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)
	now := time.Now().UTC()

	// 1. 0.001 舍入拦截与 NaN/Inf 拦截
	for _, badAmt := range []float64{0.001, 0.004, 0, -10, math.NaN(), math.Inf(1)} {
		err := CreateBill(db, &WaterBillQuota{
			BillNo: fmt.Sprintf("B-BAD-%v", badAmt), PlantID: 1, CustomerName: "客户", TaxNo: "9132",
			PeriodMonth: "2026-09", PaidYuan: badAmt, Creator: "开票员甲", CreatorUserID: 101,
		}, []uint{1})
		assertHTTPCode(t, err, http.StatusBadRequest)
	}

	bill1 := WaterBillQuota{
		BillNo: "B-UNIQ-01", PlantID: 1, CustomerName: "厂1客户", TaxNo: "913201", PeriodMonth: "2026-09",
		PaidYuan: 1000, Creator: "开票员甲", CreatorUserID: 101,
	}
	if err := CreateBill(db, &bill1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	bill2 := WaterBillQuota{
		BillNo: "B-UNIQ-P2", PlantID: 2, CustomerName: "厂2客户", TaxNo: "913202", PeriodMonth: "2026-09",
		PaidYuan: 1000, Creator: "开票员甲", CreatorUserID: 101,
	}
	if err := CreateBill(db, &bill2, []uint{2}); err != nil {
		t.Fatal(err)
	}

	// 开票 0.001 拦截 + 未来时间 (> now + 1m) 拦截
	assertHTTPCode(t, CreateInvoice(db, &WaterInvoice{
		InvoiceNo: "INV-TINY", BillID: bill1.ID, PlantID: 1, InvoiceType: InvoiceTypeSpecial,
		AmountYuan: 0.001, Issuer: "开票员甲", IssuerUserID: 101,
	}, []uint{1}, now), http.StatusBadRequest)

	futureAt := now.Add(2 * time.Minute)
	assertHTTPCode(t, CreateInvoice(db, &WaterInvoice{
		InvoiceNo: "INV-FUTURE", BillID: bill1.ID, PlantID: 1, InvoiceType: InvoiceTypeSpecial,
		AmountYuan: 100, Issuer: "开票员甲", IssuerUserID: 101, IssuedAt: &futureAt,
	}, []uint{1}, now), http.StatusBadRequest)

	// 跨厂站外键校验：厂 1 开票引用厂 2 账单必须拦截
	err := CreateInvoice(db, &WaterInvoice{
		InvoiceNo: "INV-CROSS", BillID: bill2.ID, PlantID: 1, InvoiceType: InvoiceTypeSpecial,
		AmountYuan: 100, Issuer: "开票员甲", IssuerUserID: 101,
	}, []uint{1, 2}, now)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant billId expected ErrRecordNotFound, got %v", err)
	}

	// 2. HTTP 唯一键冲突映射为 409
	rP1 := newRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	w := doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/bills",
		`{"plantId":1,"billNo":"B-UNIQ-01","customerName":"重复账单","taxNo":"913201","periodMonth":"2026-09","paidYuan":200}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate billNo expected 409, got %d: %s", w.Code, w.Body.String())
	}

	w = doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/invoices",
		fmt.Sprintf(`{"plantId":1,"billId":%d,"invoiceNo":"INV-UNIQ-01","invoiceType":"数电专票","amountYuan":200}`, bill1.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("first invoice expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var invResp struct {
		Data WaterInvoice `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &invResp); err != nil {
		t.Fatal(err)
	}
	w = doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/invoices",
		fmt.Sprintf(`{"plantId":1,"billId":%d,"invoiceNo":"INV-UNIQ-01","invoiceType":"数电专票","amountYuan":100}`, bill1.ID))
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate invoiceNo expected 409, got %d: %s", w.Code, w.Body.String())
	}
	// 确认冲突回滚后账单未多扣
	var billAfter WaterBillQuota
	if err := db.First(&billAfter, bill1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if billAfter.InvoicedYuan != 200 || billAfter.RemainingYuan != 800 {
		t.Fatalf("duplicate invoice rollback failed, bill=%+v", billAfter)
	}

	// 另开一张票以测试重复红冲单号 409
	w = doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/invoices",
		fmt.Sprintf(`{"plantId":1,"billId":%d,"invoiceNo":"INV-UNIQ-02","invoiceType":"数电普票","amountYuan":100}`, bill1.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("second invoice expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var inv2Resp struct {
		Data WaterInvoice `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &inv2Resp); err != nil {
		t.Fatal(err)
	}
	w = doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/red-notes",
		fmt.Sprintf(`{"plantId":1,"invoiceId":%d,"redNo":"RED-UNIQ-01","reason":"测试红冲"}`, invResp.Data.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("first red note expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w = doJSON(rP1, http.MethodPost, "/api/biz/t84-cis-invoice/red-notes",
		fmt.Sprintf(`{"plantId":1,"invoiceId":%d,"redNo":"RED-UNIQ-01","reason":"重复单号"}`, inv2Resp.Data.ID))
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate redNo expected 409, got %d: %s", w.Code, w.Body.String())
	}

	// 校验 Round2 精度辅助
	if got := httputil.Round2(0.001); got != 0 {
		t.Fatalf("expected Round2(0.001)==0, got %v", got)
	}
}

func TestPolishDemoDataCrossMonthIdempotent(t *testing.T) {
	db := testDB(t)
	seedUsersAndPlants(t, db)

	m1 := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	m2 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	if err := polishDemoDataAt(db, m1); err != nil {
		t.Fatalf("first polishDemoDataAt(m1) failed: %v", err)
	}
	var bCnt1, iCnt1, rCnt1, cCnt1 int64
	db.Model(&WaterBillQuota{}).Count(&bCnt1)
	db.Model(&WaterInvoice{}).Count(&iCnt1)
	db.Model(&RedCreditNote{}).Count(&rCnt1)
	db.Model(&TaxMonthClose{}).Count(&cCnt1)
	if bCnt1 == 0 || iCnt1 == 0 || rCnt1 == 0 || cCnt1 == 0 {
		t.Fatalf("expected non-empty demo counts, got bills=%d inv=%d red=%d close=%d", bCnt1, iCnt1, rCnt1, cCnt1)
	}

	// 同月重跑严格幂等
	if err := polishDemoDataAt(db, m1); err != nil {
		t.Fatalf("second polishDemoDataAt(m1) failed: %v", err)
	}
	var bCnt1b, iCnt1b, rCnt1b, cCnt1b int64
	db.Model(&WaterBillQuota{}).Count(&bCnt1b)
	db.Model(&WaterInvoice{}).Count(&iCnt1b)
	db.Model(&RedCreditNote{}).Count(&rCnt1b)
	db.Model(&TaxMonthClose{}).Count(&cCnt1b)
	if bCnt1 != bCnt1b || iCnt1 != iCnt1b || rCnt1 != rCnt1b || cCnt1 != cCnt1b {
		t.Fatalf("same-month PolishDemoData not idempotent: before=(%d,%d,%d,%d) after=(%d,%d,%d,%d)",
			bCnt1, iCnt1, rCnt1, cCnt1, bCnt1b, iCnt1b, rCnt1b, cCnt1b)
	}

	// 跨月运行不发生唯一键冲突，且再重跑同月严格幂等
	if err := polishDemoDataAt(db, m2); err != nil {
		t.Fatalf("cross-month polishDemoDataAt(m2) failed: %v", err)
	}
	var bCnt2, iCnt2, rCnt2, cCnt2 int64
	db.Model(&WaterBillQuota{}).Count(&bCnt2)
	db.Model(&WaterInvoice{}).Count(&iCnt2)
	db.Model(&RedCreditNote{}).Count(&rCnt2)
	db.Model(&TaxMonthClose{}).Count(&cCnt2)

	if err := polishDemoDataAt(db, m2); err != nil {
		t.Fatalf("repeat cross-month polishDemoDataAt(m2) failed: %v", err)
	}
	var bCnt2b, iCnt2b, rCnt2b, cCnt2b int64
	db.Model(&WaterBillQuota{}).Count(&bCnt2b)
	db.Model(&WaterInvoice{}).Count(&iCnt2b)
	db.Model(&RedCreditNote{}).Count(&rCnt2b)
	db.Model(&TaxMonthClose{}).Count(&cCnt2b)
	if bCnt2 != bCnt2b || iCnt2 != iCnt2b || rCnt2 != rCnt2b || cCnt2 != cCnt2b {
		t.Fatalf("cross-month repeat PolishDemoData not idempotent: before=(%d,%d,%d,%d) after=(%d,%d,%d,%d)",
			bCnt2, iCnt2, rCnt2, cCnt2, bCnt2b, iCnt2b, rCnt2b, cCnt2b)
	}

	// 公开入口也可无错幂等执行
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData failed: %v", err)
	}
}
