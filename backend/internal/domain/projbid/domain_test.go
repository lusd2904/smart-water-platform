package projbid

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
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := atomic.AddUint64(&testDBSeq, 1)
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedTender(t *testing.T, db *gorm.DB, plantID uint, code string, budget, rate float64, status string) WaterTender {
	t.Helper()
	row := WaterTender{
		PlantID:     plantID,
		TenderCode:  code,
		TenderName:  "涉水工程-" + code,
		BudgetYuan:  budget,
		BondRatePct: rate,
		Status:      status,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func seedBond(t *testing.T, db *gorm.DB, plantID, tenderID uint, bondNo, bidderCode, receiptNo string, amount float64, winner bool) BidBond {
	t.Helper()
	now := time.Now().UTC()
	row := BidBond{
		PlantID:       plantID,
		TenderID:      tenderID,
		BondNo:        bondNo,
		BidderCode:    bidderCode,
		BidderName:    "投标单位-" + bidderCode,
		AmountYuan:    amount,
		BankReceiptNo: receiptNo,
		IsWinner:      winner,
		PaidAt:        &now,
		Creator:       "招采员甲",
		CreatorUserID: 101,
		Status:        BondStatusEscrowed,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func assertReqErrCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %d, got nil", want)
	}
	var re requestError
	if !errors.As(err, &re) || re.code != want {
		t.Fatalf("expected error code %d, got %v", want, err)
	}
}

func TestScopeIsolationAndEmptyScope403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 201}, Username: "op1", Name: "操作员甲"}).Error
	seedTender(t, db, 1, "T-P1", 1000000, 1.5, TenderStatusBidding)
	t2 := seedTender(t, db, 2, "T-P2", 1000000, 1.5, TenderStatusBidding)

	// 1. 非 admin 空范围：GET 查询返回空集 200，写入一律返回 403
	rEmpty := gin.New()
	rEmpty.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 201, Role: "operator", PlantIDs: nil})
		c.Next()
	})
	Register(rEmpty.Group("/biz/t80-proj-bid"), db)

	w := httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t80-proj-bid/tenders", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("empty scope GET status=%d, want 200 body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Code int `json:"code"`
		Data struct {
			List []WaterTender `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("empty scope GET should return empty list, got %d", len(listResp.Data.List))
	}

	// 空范围显式跨厂站查询返回 403
	w = httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t80-proj-bid/tenders?plantId=1", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("empty scope GET plantId=1 status=%d, want 403", w.Code)
	}

	// 空范围写入返回 403
	for _, tc := range []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodPost, "/biz/t80-proj-bid/tenders", map[string]any{"plantId": 1, "tenderCode": "X1", "tenderName": "标段", "budgetYuan": 100000, "bondRatePct": 1}},
		{http.MethodPost, "/biz/t80-proj-bid/bonds", map[string]any{"plantId": 1, "tenderId": 1, "bondNo": "B1", "bidderCode": "BC1", "bidderName": "甲", "amountYuan": 1000, "bankReceiptNo": "R1"}},
		{http.MethodPost, "/biz/t80-proj-bid/refunds", map[string]any{"plantId": 1, "bondId": 1, "refundNo": "RF1", "refundType": RefundTypeNonWinner}},
		{http.MethodPut, "/biz/t80-proj-bid/refunds/1/approve", map[string]any{}},
		{http.MethodPost, "/biz/t80-proj-bid/protests", map[string]any{"plantId": 1, "tenderId": 1, "protestNo": "P1", "bidderName": "乙", "reason": "质疑"}},
		{http.MethodPut, "/biz/t80-proj-bid/protests/1/resolve", map[string]any{"resolutionNote": "结论"}},
	} {
		raw, _ := json.Marshal(tc.body)
		w = httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s status=%d, want 403 body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. 厂站 1 权限不能访问或关联厂站 2 数据
	rP1 := gin.New()
	rP1.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 201, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(rP1.Group("/biz/t80-proj-bid"), db)

	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t80-proj-bid/tenders?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query status=%d, want 403", w.Code)
	}

	crossBond := BidBond{
		PlantID: 1, TenderID: t2.ID, BondNo: "B-CROSS", BidderCode: "BC-1", BidderName: "跨厂单位",
		AmountYuan: 1000, BankReceiptNo: "RCPT-CROSS", Creator: "操作员甲", CreatorUserID: 201,
	}
	if err := CreateBond(db, &crossBond, []uint{1}, time.Now().UTC()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross plant tender bond should fail with not found, got %v", err)
	}
}

func TestBondRateRedlineAndLimit(t *testing.T) {
	db := testDB(t)

	// 比例 <= 0 或 > 2.0 必须拒绝
	for _, badRate := range []float64{0, -1, 2.01, 2.5, 5.0} {
		row := WaterTender{
			PlantID: 1, TenderCode: fmt.Sprintf("T-BAD-%.2f", badRate), TenderName: "超红线标段",
			BudgetYuan: 1000000, BondRatePct: badRate,
		}
		assertReqErrCode(t, CreateTender(db, &row, []uint{1}), http.StatusBadRequest)
	}

	// 2.0% 合法标段立项，估算价 1,000,000 -> 法定限额 20,000.00 元
	tender := WaterTender{
		PlantID: 1, TenderCode: "T-REDLINE-OK", TenderName: "合规标段",
		BudgetYuan: 1000000, BondRatePct: 2.0,
		Status: TenderStatusAwarded, PrevStatus: TenderStatusVoided,
	}
	if err := CreateTender(db, &tender, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if tender.Status != TenderStatusBidding || tender.PrevStatus != "" {
		t.Fatalf("server must force initial tender status, got status=%s prev=%s", tender.Status, tender.PrevStatus)
	}

	// 超过法定限额 + 0.01 元允差必须拒绝（20000.02）
	overBond := BidBond{
		PlantID: 1, TenderID: tender.ID, BondNo: "BND-OVER", BidderCode: "B-OVER", BidderName: "超限单位",
		AmountYuan: 20000.02, BankReceiptNo: "RCPT-OVER", Creator: "招采甲", CreatorUserID: 10,
	}
	assertReqErrCode(t, CreateBond(db, &overBond, []uint{1}, time.Now().UTC()), http.StatusBadRequest)

	// 0.01 元允差内（20000.01）允许通过
	okBond := BidBond{
		PlantID: 1, TenderID: tender.ID, BondNo: "BND-TOL", BidderCode: "B-TOL", BidderName: "合规单位",
		AmountYuan: 20000.01, BankReceiptNo: "RCPT-TOL", Creator: "招采甲", CreatorUserID: 10,
	}
	if err := CreateBond(db, &okBond, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatalf("within 0.01 tolerance should succeed, got %v", err)
	}
}

func TestBondDuplicateBidderAndReceipt409(t *testing.T) {
	db := testDB(t)
	tender := seedTender(t, db, 1, "T-DUP", 500000, 2.0, TenderStatusBidding)
	tender2 := seedTender(t, db, 1, "T-DUP-2", 500000, 2.0, TenderStatusBidding)

	first := BidBond{
		PlantID: 1, TenderID: tender.ID, BondNo: "BND-1", BidderCode: "COMP-A", BidderName: "甲建设",
		AmountYuan: 8000, BankReceiptNo: "RCPT-UNIQUE-1", Creator: "招采员", CreatorUserID: 11,
	}
	if err := CreateBond(db, &first, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 同标段同投标人返回 409
	dupBidder := BidBond{
		PlantID: 1, TenderID: tender.ID, BondNo: "BND-2", BidderCode: "COMP-A", BidderName: "甲建设",
		AmountYuan: 8000, BankReceiptNo: "RCPT-UNIQUE-2", Creator: "招采员", CreatorUserID: 11,
	}
	assertReqErrCode(t, CreateBond(db, &dupBidder, []uint{1}, time.Now().UTC()), http.StatusConflict)

	// 不同标段复用同一银行回单号返回 409
	dupReceipt := BidBond{
		PlantID: 1, TenderID: tender2.ID, BondNo: "BND-3", BidderCode: "COMP-B", BidderName: "乙建设",
		AmountYuan: 8000, BankReceiptNo: "RCPT-UNIQUE-1", Creator: "招采员", CreatorUserID: 11,
	}
	assertReqErrCode(t, CreateBond(db, &dupReceipt, []uint{1}, time.Now().UTC()), http.StatusConflict)
}

func TestProtestFreezeMultiResolveAndRestore(t *testing.T) {
	db := testDB(t)
	// 初始状态为已定标，验证冻结记录 PrevStatus 并在全部质疑闭环后恢复为已定标
	tender := seedTender(t, db, 1, "T-PROTEST", 2000000, 1.5, TenderStatusAwarded)
	bond := seedBond(t, db, 1, tender.ID, "BND-P1", "BID-P1", "RCPT-P1", 25000, true)

	// 在未冻结前先提交一笔待双签退付/转履约申请，验证并发/后置质疑冻结仍可阻断放款审批
	rf := BondRefund{
		PlantID: 1, BondID: bond.ID, RefundNo: "RFD-P1", RefundType: RefundTypeToPerf,
		Proposer: "申请人A", ProposerUserID: 301,
	}
	if err := CreateRefund(db, &rf, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 提交第 1 条质疑 -> 标段冻结并记录 PrevStatus="已定标"
	p1 := TenderProtest{
		PlantID: 1, TenderID: tender.ID, ProtestNo: "PRT-1", BidderName: "质疑方一",
		Reason: "技术分计算异议", Reporter: "监督员甲", ReporterUserID: 401,
	}
	if err := CreateProtest(db, &p1, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotTender WaterTender
	_ = db.First(&gotTender, tender.ID).Error
	if gotTender.Status != TenderStatusFrozen || gotTender.PrevStatus != TenderStatusAwarded {
		t.Fatalf("expected frozen with prev=已定标, got status=%s prev=%s", gotTender.Status, gotTender.PrevStatus)
	}

	// 质疑冻结状态下审批已有退付单必须被阻断（409）
	assertReqErrCode(t, func() error {
		_, err := ApproveRefund(db, rf.ID, []uint{1}, "审批人B", 302, time.Now().UTC())
		return err
	}(), http.StatusConflict)

	// 质疑冻结状态下新提交退付申请也必须被阻断
	bond2 := seedBond(t, db, 1, tender.ID, "BND-P2", "BID-P2", "RCPT-P2", 20000, false)
	rfBlocked := BondRefund{
		PlantID: 1, BondID: bond2.ID, RefundNo: "RFD-P2-BLOCKED", RefundType: RefundTypeNonWinner,
		Proposer: "申请人A", ProposerUserID: 301,
	}
	assertReqErrCode(t, CreateRefund(db, &rfBlocked, []uint{1}), http.StatusConflict)

	// 提交第 2 条质疑 -> PrevStatus 不得被覆盖为"质疑冻结"
	p2 := TenderProtest{
		PlantID: 1, TenderID: tender.ID, ProtestNo: "PRT-2", BidderName: "质疑方二",
		Reason: "报价汇总核验异议", Reporter: "监督员甲", ReporterUserID: 401,
	}
	if err := CreateProtest(db, &p2, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotTender, tender.ID).Error
	if gotTender.PrevStatus != TenderStatusAwarded {
		t.Fatalf("second protest must preserve PrevStatus=已定标, got %s", gotTender.PrevStatus)
	}

	// 空答复结论、0 UserID、同 ID、同名大小写闭环均必须被拒绝
	assertReqErrCode(t, func() error {
		_, err := ResolveProtest(db, p1.ID, []uint{1}, "复核人乙", 402, "   ", time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	assertReqErrCode(t, func() error {
		_, err := ResolveProtest(db, p1.ID, []uint{1}, "复核人乙", 0, "核查无误", time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	assertReqErrCode(t, func() error {
		_, err := ResolveProtest(db, p1.ID, []uint{1}, "复核人乙", 401, "核查无误", time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	assertReqErrCode(t, func() error {
		_, err := ResolveProtest(db, p1.ID, []uint{1}, " 监督员甲 ", 402, "核查无误", time.Now().UTC())
		return err
	}(), http.StatusBadRequest)

	// 仅闭环第 1 条质疑时，标段必须保持"质疑冻结"，不得误解冻
	if _, err := ResolveProtest(db, p1.ID, []uint{1}, "复核人乙", 402, "第一条质疑已答复澄清", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotTender, tender.ID).Error
	if gotTender.Status != TenderStatusFrozen || gotTender.PrevStatus != TenderStatusAwarded {
		t.Fatalf("resolving 1 of 2 protests must NOT unfreeze, got status=%s prev=%s", gotTender.Status, gotTender.PrevStatus)
	}
	// 此时退付审批仍必须被阻断
	assertReqErrCode(t, func() error {
		_, err := ApproveRefund(db, rf.ID, []uint{1}, "审批人B", 302, time.Now().UTC())
		return err
	}(), http.StatusConflict)

	// 闭环第 2 条质疑后，标段自动恢复原状态"已定标"并清空 PrevStatus
	if _, err := ResolveProtest(db, p2.ID, []uint{1}, "复核人丙", 403, "第二条质疑核验无误并书面答复", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotTender, tender.ID).Error
	if gotTender.Status != TenderStatusAwarded || gotTender.PrevStatus != "" {
		t.Fatalf("resolving all protests should restore status=已定标 and clear prev, got status=%s prev=%s", gotTender.Status, gotTender.PrevStatus)
	}

	// 解冻后退付/转履约双签审批可通过，保证金转为已转履约保函
	if _, err := ApproveRefund(db, rf.ID, []uint{1}, "审批人B", 302, time.Now().UTC()); err != nil {
		t.Fatalf("approve refund after unfreeze failed: %v", err)
	}
	var gotBond BidBond
	_ = db.First(&gotBond, bond.ID).Error
	if gotBond.Status != BondStatusConverted {
		t.Fatalf("expected bond status %s, got %s", BondStatusConverted, gotBond.Status)
	}

	// 验证 PrevStatus 为空时默认恢复为"招标中"
	tEmptyPrev := seedTender(t, db, 1, "T-EMPTY-PREV", 500000, 1.0, TenderStatusFrozen)
	pEmpty := TenderProtest{
		PlantID: 1, TenderID: tEmptyPrev.ID, ProtestNo: "PRT-EMPTY", BidderName: "质疑方三",
		Reason: "历史冻结标段质疑", Reporter: "Alice", ReporterUserID: 411,
	}
	if err := CreateProtest(db, &pEmpty, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	// 忽略大小写同名（alice）也必须拦截
	assertReqErrCode(t, func() error {
		_, err := ResolveProtest(db, pEmpty.ID, []uint{1}, "  ALICE ", 412, "结论", time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	if _, err := ResolveProtest(db, pEmpty.ID, []uint{1}, "Bob", 412, "已核查闭环", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&tEmptyPrev, tEmptyPrev.ID).Error
	if tEmptyPrev.Status != TenderStatusBidding || tEmptyPrev.PrevStatus != "" {
		t.Fatalf("empty prevStatus should restore to 招标中, got status=%s prev=%s", tEmptyPrev.Status, tEmptyPrev.PrevStatus)
	}
}

func TestRefundDualSignRulesAndConcurrentRace(t *testing.T) {
	db := testDB(t)
	tender := seedTender(t, db, 1, "T-RFD", 1000000, 2.0, TenderStatusAwarded)
	loserBond := seedBond(t, db, 1, tender.ID, "BND-LOSE", "BID-LOSE", "RCPT-LOSE", 15000, false)

	// 非中标人禁止申请中标转履约
	badType := BondRefund{
		PlantID: 1, BondID: loserBond.ID, RefundNo: "RFD-BADTYPE", RefundType: RefundTypeToPerf,
		Proposer: "Alice", ProposerUserID: 501,
	}
	assertReqErrCode(t, CreateRefund(db, &badType, []uint{1}), http.StatusBadRequest)

	// 并发提交同一保证金退付申请，仅 1 次成功，其余 409 防重
	var wg sync.WaitGroup
	var mu sync.Mutex
	createOK := 0
	var createdID uint
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rf := BondRefund{
				PlantID: 1, BondID: loserBond.ID, RefundNo: fmt.Sprintf("RFD-RACE-%d", idx),
				RefundType: RefundTypeNonWinner, RefundYuan: 999999, // 客户端篡改金额必须被覆盖
				Proposer: "Alice", ProposerUserID: 501,
			}
			if err := CreateRefund(db, &rf, []uint{1}); err == nil {
				mu.Lock()
				createOK++
				createdID = rf.ID
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if createOK != 1 || createdID == 0 {
		t.Fatalf("concurrent CreateRefund ok=%d, want 1", createOK)
	}
	var gotRf BondRefund
	_ = db.First(&gotRf, createdID).Error
	if gotRf.RefundYuan != loserBond.AmountYuan {
		t.Fatalf("RefundYuan=%v, want %v", gotRf.RefundYuan, loserBond.AmountYuan)
	}

	// 异人双签阻断：0 ID、同 UserID、忽略大小写与空格同名
	assertReqErrCode(t, func() error {
		_, err := ApproveRefund(db, createdID, []uint{1}, "Bob", 0, time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	assertReqErrCode(t, func() error {
		_, err := ApproveRefund(db, createdID, []uint{1}, "Bob", 501, time.Now().UTC())
		return err
	}(), http.StatusBadRequest)
	assertReqErrCode(t, func() error {
		_, err := ApproveRefund(db, createdID, []uint{1}, "  alice  ", 502, time.Now().UTC())
		return err
	}(), http.StatusBadRequest)

	// 并发异人双签审批同一退付单，仅 1 次成功，保证金置为已退付
	approveOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveRefund(db, createdID, []uint{1}, fmt.Sprintf("审批人%d", idx), uint(600+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				approveOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("concurrent ApproveRefund ok=%d, want 1", approveOK)
	}
	var finalBond BidBond
	_ = db.First(&finalBond, loserBond.ID).Error
	if finalBond.Status != BondStatusRefunded {
		t.Fatalf("final bond status=%s, want %s", finalBond.Status, BondStatusRefunded)
	}
}

func TestFutureTimeAndDTOAntiForgery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "中心水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 701}, Username: "bidop", Name: "招采专员一号"}).Error

	tender := seedTender(t, db, 1, "T-TIME", 1000000, 2.0, TenderStatusBidding)
	future := time.Now().UTC().Add(3 * time.Minute)

	// Engine 层直接拒绝未来 PaidAt 与 FiledAt
	badBond := BidBond{
		PlantID: 1, TenderID: tender.ID, BondNo: "BND-FUT", BidderCode: "B-FUT", BidderName: "测试单位",
		AmountYuan: 10000, BankReceiptNo: "RCPT-FUT", PaidAt: &future, Creator: "招采专员一号", CreatorUserID: 701,
	}
	assertReqErrCode(t, CreateBond(db, &badBond, []uint{1}, time.Now().UTC()), http.StatusBadRequest)

	badProtest := TenderProtest{
		PlantID: 1, TenderID: tender.ID, ProtestNo: "PRT-FUT", BidderName: "质疑单位",
		Reason: "异议", FiledAt: &future, Reporter: "招采专员一号", ReporterUserID: 701,
	}
	assertReqErrCode(t, CreateProtest(db, &badProtest, []uint{1}, time.Now().UTC()), http.StatusBadRequest)

	// HTTP 层验证专用 DTO 屏蔽伪造字段并强制覆盖 PaidAt / FiledAt / RefundYuan / Status / Creator
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/biz/t80-proj-bid"), db)

	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 伪造标段字段
	w := postJSON("/biz/t80-proj-bid/tenders", map[string]any{
		"id": 9999, "plantId": 1, "tenderCode": "T-HTTP-1", "tenderName": "HTTP标段",
		"budgetYuan": 500000, "bondRatePct": 1.5, "status": TenderStatusAwarded, "prevStatus": TenderStatusVoided,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST /tenders failed: %d %s", w.Code, w.Body.String())
	}
	var gotTender WaterTender
	_ = db.Where("tender_code = ?", "T-HTTP-1").First(&gotTender).Error
	if gotTender.ID == 9999 || gotTender.Status != TenderStatusBidding || gotTender.PrevStatus != "" {
		t.Fatalf("tender forged fields leaked: %+v", gotTender)
	}

	// 2. 伪造保证金字段与未来 PaidAt
	w = postJSON("/biz/t80-proj-bid/bonds", map[string]any{
		"id": 8888, "plantId": 1, "tenderId": gotTender.ID, "bondNo": "BND-HTTP-1",
		"bidderCode": "BC-HTTP-1", "bidderName": "合规投标人", "amountYuan": 6000,
		"bankReceiptNo": "RCPT-HTTP-1", "isWinner": false,
		"paidAt": future.Format(time.RFC3339), "status": BondStatusRefunded, "creator": "伪造人员", "creatorUserId": 999,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST /bonds failed: %d %s", w.Code, w.Body.String())
	}
	var gotBond BidBond
	_ = db.Where("bond_no = ?", "BND-HTTP-1").First(&gotBond).Error
	if gotBond.ID == 8888 || gotBond.Status != BondStatusEscrowed || gotBond.Creator != "招采专员一号" || gotBond.CreatorUserID != 701 {
		t.Fatalf("bond forged fields leaked: %+v", gotBond)
	}
	if gotBond.PaidAt == nil || gotBond.PaidAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("bond paidAt was not overridden by server: %v", gotBond.PaidAt)
	}

	// 3. 伪造退付金额与状态
	w = postJSON("/biz/t80-proj-bid/refunds", map[string]any{
		"id": 7777, "plantId": 1, "bondId": gotBond.ID, "refundNo": "RFD-HTTP-1",
		"refundType": RefundTypeNonWinner, "refundYuan": 999999,
		"status": RefundStatusDone, "proposer": "伪造申请人", "approver": "伪造审批人",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST /refunds failed: %d %s", w.Code, w.Body.String())
	}
	var gotRf BondRefund
	_ = db.Where("refund_no = ?", "RFD-HTTP-1").First(&gotRf).Error
	if gotRf.ID == 7777 || gotRf.Status != RefundStatusPending || gotRf.RefundYuan != 6000 || gotRf.Proposer != "招采专员一号" || gotRf.Approver != "" {
		t.Fatalf("refund forged fields leaked: %+v", gotRf)
	}

	// 4. 伪造质疑状态、答复人与未来 FiledAt
	w = postJSON("/biz/t80-proj-bid/protests", map[string]any{
		"id": 6666, "plantId": 1, "tenderId": gotTender.ID, "protestNo": "PRT-HTTP-1",
		"bidderName": "质疑单位甲", "reason": "质疑技术参数",
		"filedAt": future.Format(time.RFC3339), "status": ProtestStatusResolved,
		"reporter": "伪造登记人", "resolver": "伪造答复人", "resolutionNote": "伪造结论",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST /protests failed: %d %s", w.Code, w.Body.String())
	}
	var gotPrt TenderProtest
	_ = db.Where("protest_no = ?", "PRT-HTTP-1").First(&gotPrt).Error
	if gotPrt.ID == 6666 || gotPrt.Status != ProtestStatusOpen || gotPrt.Reporter != "招采专员一号" || gotPrt.Resolver != "" || gotPrt.ResolutionNote != "" {
		t.Fatalf("protest forged fields leaked: %+v", gotPrt)
	}
	if gotPrt.FiledAt == nil || gotPrt.FiledAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("protest filedAt was not overridden by server: %v", gotPrt.FiledAt)
	}
}

func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		m any
		n int64
	}{
		{&WaterTender{}, 2},
		{&BidBond{}, 2},
		{&BondRefund{}, 2},
		{&TenderProtest{}, 2},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 删厂替换后按真实厂站主键造单号，不因循环下标漂移撞 1062
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 3, Name: "南区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after plant switch should succeed: %v", err)
	}
	var cntP3 int64
	db.Model(&WaterTender{}).Where("tender_code = ?", "PB-TND-T80-P03").Count(&cntP3)
	if cntP3 != 1 {
		t.Fatalf("expected PB-TND-T80-P03 seeded, got %d", cntP3)
	}
}

func TestRoundingOverflowChineseRunesZeroUIDAndAuthOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)

	// 1. Round2 后归零 (0.001) 与超大值/Inf/NaN 溢出保护
	for _, tc := range []struct {
		code   string
		budget float64
		rate   float64
	}{
		{"T-TINY-BUDGET", 0.001, 1.0},
		{"T-TINY-RATE", 100000, 0.001},
		{"T-HUGE-BUDGET", 1e308, 2.0},
		{"T-OVER-CAP", MaxBudgetYuan + 1, 1.0},
		{"T-INF-BUDGET", math.Inf(1), 1.0},
		{"T-NAN-BUDGET", math.NaN(), 1.0},
	} {
		row := WaterTender{
			PlantID: 1, TenderCode: tc.code, TenderName: "数值保护测试",
			BudgetYuan: tc.budget, BondRatePct: tc.rate,
		}
		assertReqErrCode(t, CreateTender(db, &row, []uint{1}), http.StatusBadRequest)
	}
	if got := MaxBondLimitYuan(1e308, 2.0); got != 0 {
		t.Fatalf("MaxBondLimitYuan overflow should return 0, got %v", got)
	}

	// 2. 中文 50 字（150 字节但仅 50 字符 <= 128）不得被误拦；超过 128 字符仍拦截
	cn50 := strings.Repeat("水", 50)
	cn129 := strings.Repeat("水", 129)
	tCN := WaterTender{
		PlantID: 1, TenderCode: "T-CN-50", TenderName: cn50,
		BudgetYuan: 1000000, BondRatePct: 2.0,
	}
	if err := CreateTender(db, &tCN, []uint{1}); err != nil {
		t.Fatalf("50-char Chinese tenderName must be accepted, got %v", err)
	}
	tCNTooLong := WaterTender{
		PlantID: 1, TenderCode: "T-CN-129", TenderName: cn129,
		BudgetYuan: 1000000, BondRatePct: 2.0,
	}
	assertReqErrCode(t, CreateTender(db, &tCNTooLong, []uint{1}), http.StatusBadRequest)

	bCN := BidBond{
		PlantID: 1, TenderID: tCN.ID, BondNo: "BND-CN-50", BidderCode: "BID-CN-50", BidderName: cn50,
		AmountYuan: 10000, BankReceiptNo: "RCPT-CN-50", Creator: "招采甲", CreatorUserID: 901,
	}
	if err := CreateBond(db, &bCN, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatalf("50-char Chinese bidderName must be accepted, got %v", err)
	}
	pCN := TenderProtest{
		PlantID: 1, TenderID: tCN.ID, ProtestNo: "PRT-CN-50", BidderName: cn50,
		Reason: "核查技术参数", Reporter: "监督甲", ReporterUserID: 902,
	}
	if err := CreateProtest(db, &pCN, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatalf("50-char Chinese protest bidderName must be accepted, got %v", err)
	}

	// 3. uid == 0 拒绝与 sameActor fail-closed
	if !sameActor(0, 902, "甲", "乙") || !sameActor(902, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed when either id is 0")
	}
	assertReqErrCode(t, CreateBond(db, &BidBond{
		PlantID: 1, TenderID: tCN.ID, BondNo: "BND-Z0", BidderCode: "BC-Z0", BidderName: "单位",
		AmountYuan: 1000, BankReceiptNo: "RCPT-Z0", Creator: "登记人", CreatorUserID: 0,
	}, []uint{1}, time.Now().UTC()), http.StatusBadRequest)
	assertReqErrCode(t, CreateProtest(db, &TenderProtest{
		PlantID: 1, TenderID: tCN.ID, ProtestNo: "PRT-Z0", BidderName: "单位", Reason: "事由",
		Reporter: "登记人", ReporterUserID: 0,
	}, []uint{1}, time.Now().UTC()), http.StatusBadRequest)
	assertReqErrCode(t, CreateRefund(db, &BondRefund{
		PlantID: 1, BondID: bCN.ID, RefundNo: "RFD-Z0", RefundType: RefundTypeNonWinner,
		Proposer: "申请人", ProposerUserID: 0,
	}, []uint{1}), http.StatusBadRequest)

	// 4. 空范围写接口优先返回 403，早于 parseID / bindJSON
	rEmpty := gin.New()
	rEmpty.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 901, Role: "operator", PlantIDs: []uint{}})
		c.Next()
	})
	Register(rEmpty.Group("/biz/t80-proj-bid"), db)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/biz/t80-proj-bid/tenders", `{bad`},
		{http.MethodPost, "/biz/t80-proj-bid/bonds", `{bad`},
		{http.MethodPost, "/biz/t80-proj-bid/refunds", `{bad`},
		{http.MethodPut, "/biz/t80-proj-bid/refunds/abc/approve", `{bad`},
		{http.MethodPost, "/biz/t80-proj-bid/protests", `{bad`},
		{http.MethodPut, "/biz/t80-proj-bid/protests/abc/resolve", `{bad`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 first, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestResolveProtestAndApproveRefundCurrentReadRace(t *testing.T) {
	db := testDB(t)
	tender := seedTender(t, db, 1, "T-CR-RACE", 2000000, 2.0, TenderStatusAwarded)
	bond := seedBond(t, db, 1, tender.ID, "BND-CR-1", "BID-CR-1", "RCPT-CR-1", 10000, false)
	rf := BondRefund{
		PlantID: 1, BondID: bond.ID, RefundNo: "RFD-CR-1", RefundType: RefundTypeNonWinner,
		Proposer: "申请人", ProposerUserID: 801,
	}
	if err := CreateRefund(db, &rf, []uint{1}); err != nil {
		t.Fatal(err)
	}
	p1 := TenderProtest{
		PlantID: 1, TenderID: tender.ID, ProtestNo: "PRT-CR-1", BidderName: "质疑方一",
		Reason: "条款异议", Reporter: "监督员", ReporterUserID: 802,
	}
	if err := CreateProtest(db, &p1, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 并发闭环 p1、并发新增 p2、并发审批退付：只要存在未闭环质疑，绝不可错误放款或错误解冻
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, _ = ResolveProtest(db, p1.ID, []uint{1}, "复核人乙", 803, "已答复", time.Now().UTC())
	}()
	go func() {
		defer wg.Done()
		p2 := TenderProtest{
			PlantID: 1, TenderID: tender.ID, ProtestNo: "PRT-CR-2", BidderName: "质疑方二",
			Reason: "新质疑", Reporter: "监督员", ReporterUserID: 802,
		}
		_ = CreateProtest(db, &p2, []uint{1}, time.Now().UTC())
	}()
	go func() {
		defer wg.Done()
		_, _ = ApproveRefund(db, rf.ID, []uint{1}, "审批人丙", 804, time.Now().UTC())
	}()
	wg.Wait()

	var openCnt int64
	db.Model(&TenderProtest{}).Where("tender_id = ? AND status = ?", tender.ID, ProtestStatusOpen).Count(&openCnt)
	var gotTender WaterTender
	db.First(&gotTender, tender.ID)
	if openCnt > 0 && gotTender.Status != TenderStatusFrozen {
		t.Fatalf("invariant violated: openProtests=%d but tender status=%s", openCnt, gotTender.Status)
	}
}
