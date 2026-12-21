package ruralfee

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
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

func seedCluster(t *testing.T, db *gorm.DB, plantID uint, code string, unitPrice float64) VillageCluster {
	t.Helper()
	c := VillageCluster{
		PlantID:        plantID,
		ClusterCode:    code,
		VillageName:    "测试村组-" + code,
		HouseholdCount: 40,
		UnitPriceYuan:  unitPrice,
	}
	if err := CreateCluster(db, &c); err != nil {
		t.Fatal(err)
	}
	return c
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

func TestPlantScopeIsolationAndEmptyScopeBehavior(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "县东供水站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "县西供水站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 70}, Username: "u70", Name: "收费员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 71}, Username: "u71", Name: "无范围员"}).Error; err != nil {
		t.Fatal(err)
	}

	c1 := seedCluster(t, db, 1, "CLU-SC-1", 2.5)
	c2 := seedCluster(t, db, 2, "CLU-SC-2", 2.8)

	// 1. 非 admin 空范围：GET 返回 200 空集，POST/PUT 全部 403
	rEmpty := gin.New()
	gEmpty := rEmpty.Group("/api/biz/t82-rural-fee", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 71, Role: "operator", PlantIDs: []uint{}})
		ctx.Next()
	})
	Register(gEmpty, db)

	for _, path := range []string{"/clusters", "/bills", "/exempts", "/transfers"} {
		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-rural-fee"+path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s expected 200, got %d: %s", path, w.Code, w.Body.String())
		}
		var out struct {
			Data struct {
				List []any `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Data.List) != 0 {
			t.Fatalf("empty scope GET %s expected 0 items, got %d", path, len(out.Data.List))
		}
	}

	writeCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t82-rural-fee/clusters", `{"plantId":1,"clusterCode":"E1","villageName":"村","householdCount":10,"unitPriceYuan":2.5}`},
		{http.MethodPost, "/api/biz/t82-rural-fee/bills", fmt.Sprintf(`{"plantId":1,"clusterId":%d,"periodMonth":"2026-04","billNo":"EB1","volumeM3":100}`, c1.ID)},
		{http.MethodPut, "/api/biz/t82-rural-fee/bills/1/verify", `{"paidYuan":250,"bankReceiptNo":"R1"}`},
		{http.MethodPost, "/api/biz/t82-rural-fee/exempts", fmt.Sprintf(`{"plantId":1,"clusterId":%d,"householdCode":"H1","periodMonth":"2026-04","exemptNo":"EX1","householdName":"张三","exemptYuan":100}`, c1.ID)},
		{http.MethodPut, "/api/biz/t82-rural-fee/exempts/1/approve", `{}`},
		{http.MethodPost, "/api/biz/t82-rural-fee/transfers", `{"plantId":1,"periodMonth":"2026-04","transferNo":"TR1","grantYuan":5000,"voucherNo":"V1"}`},
		{http.MethodPut, "/api/biz/t82-rural-fee/transfers/1/approve", `{}`},
	}
	for _, tc := range writeCases {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. 厂站 1 用户只见厂站 1；查 ?plantId=2 返回 403
	rP1 := gin.New()
	gP1 := rP1.Group("/api/biz/t82-rural-fee", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 70, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(gP1, db)

	w := httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-rural-fee/clusters", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("p1 GET clusters expected 200, got %d", w.Code)
	}
	var cluResp struct {
		Data struct {
			List []VillageCluster `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cluResp); err != nil {
		t.Fatal(err)
	}
	if len(cluResp.Data.List) != 1 || cluResp.Data.List[0].PlantID != 1 {
		t.Fatalf("p1 should only see plant 1 clusters, got %+v", cluResp.Data.List)
	}

	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t82-rural-fee/clusters?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query expected 403, got %d", w.Code)
	}

	// 3. 跨厂站关联 ClusterID 必须被拦截
	err := CreateBill(db, &ClusterWaterBill{
		PlantID: 1, ClusterID: c2.ID, PeriodMonth: "2026-04", BillNo: "CROSS-B1",
		VolumeM3: 100, Creator: "收费员甲", CreatorUserID: 70,
	}, time.Now().UTC())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant clusterId bill expected ErrRecordNotFound, got %v", err)
	}

	err = CreateExemption(db, &DestituteExemption{
		PlantID: 1, ClusterID: c2.ID, HouseholdCode: "HH-X", PeriodMonth: "2026-04",
		ExemptNo: "EX-X", HouseholdName: "李四", ExemptYuan: 80,
		Applicant: "收费员甲", ApplicantUserID: 70,
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant clusterId exempt expected ErrRecordNotFound, got %v", err)
	}
}

func TestDedupConflictsAndBillVerifyRules(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	c1 := seedCluster(t, db, 1, "CLU-D1", 2.65)
	c2 := seedCluster(t, db, 1, "CLU-D2", 2.65)
	cPaused := seedCluster(t, db, 1, "CLU-PAUSED", 2.65)
	if err := db.Model(&cPaused).Update("status", ClusterStatusPaused).Error; err != nil {
		t.Fatal(err)
	}
	cOtherPlant := seedCluster(t, db, 2, "CLU-P2", 3.0)

	// 暂停供水联户禁止生成水费账单
	err := CreateBill(db, &ClusterWaterBill{
		PlantID: 1, ClusterID: cPaused.ID, PeriodMonth: "2026-04", BillNo: "B-PAUSED",
		VolumeM3: 100, Creator: "抄表员A", CreatorUserID: 101,
	}, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 正常生成账单，服务端计算 ReceivableYuan = Round2(VolumeM3 * UnitPriceYuan)
	b1 := ClusterWaterBill{
		PlantID: 1, ClusterID: c1.ID, PeriodMonth: "2026-04", BillNo: "B-202604-1",
		VolumeM3: 123.45, ReceivableYuan: 1.0, // 客户端伪造应收将被重算
		Creator: "抄表员A", CreatorUserID: 101,
	}
	if err := CreateBill(db, &b1, now); err != nil {
		t.Fatal(err)
	}
	wantRecv := httputil.Round2(123.45 * 2.65)
	if b1.ReceivableYuan != wantRecv {
		t.Fatalf("receivable=%v, want %v", b1.ReceivableYuan, wantRecv)
	}

	// 同 (plant_id, cluster_id, period_month) 重复账单返回 409
	bDupMonth := ClusterWaterBill{
		PlantID: 1, ClusterID: c1.ID, PeriodMonth: "2026-04", BillNo: "B-202604-1-DUP",
		VolumeM3: 50, Creator: "抄表员A", CreatorUserID: 101,
	}
	assertHTTPCode(t, CreateBill(db, &bDupMonth, now), http.StatusConflict)

	// 实缴金额不足 (< Round2(ReceivableYuan - 0.01)) 拒绝
	_, err = VerifyBill(db, b1.ID, []uint{1}, httputil.Round2(b1.ReceivableYuan-0.02), "RCPT-UNIQ-1", "复核员B", 102, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 允许在 -0.01 误差下限内异人核销
	verified, err := VerifyBill(db, b1.ID, []uint{1}, httputil.Round2(b1.ReceivableYuan-0.01), "RCPT-UNIQ-1", "复核员B", 102, now)
	if err != nil {
		t.Fatalf("expected verify within 0.01 tolerance to pass, got %v", err)
	}
	if verified.Status != BillStatusVerified || verified.BankReceiptNo != "RCPT-UNIQ-1" {
		t.Fatalf("unexpected verified bill: %+v", verified)
	}

	// 同厂站另一联户 & 跨厂站账单复用相同 BankReceiptNo 必须全部返回 409（全库唯一）
	b2 := ClusterWaterBill{
		PlantID: 1, ClusterID: c2.ID, PeriodMonth: "2026-04", BillNo: "B-202604-2",
		VolumeM3: 100, Creator: "抄表员A", CreatorUserID: 101,
	}
	if err := CreateBill(db, &b2, now); err != nil {
		t.Fatal(err)
	}
	_, err = VerifyBill(db, b2.ID, []uint{1}, b2.ReceivableYuan, "RCPT-UNIQ-1", "复核员B", 102, now)
	assertHTTPCode(t, err, http.StatusConflict)

	bP2 := ClusterWaterBill{
		PlantID: 2, ClusterID: cOtherPlant.ID, PeriodMonth: "2026-04", BillNo: "B-P2-202604",
		VolumeM3: 80, Creator: "抄表员C", CreatorUserID: 103,
	}
	if err := CreateBill(db, &bP2, now); err != nil {
		t.Fatal(err)
	}
	_, err = VerifyBill(db, bP2.ID, []uint{2}, bP2.ReceivableYuan, "RCPT-UNIQ-1", "复核员D", 104, now)
	assertHTTPCode(t, err, http.StatusConflict)

	// 特困减免单户月封顶 200 元 + 同户同月防重 409
	for _, badAmt := range []float64{0, -10, 200.01, math.NaN(), math.Inf(1)} {
		err = CreateExemption(db, &DestituteExemption{
			PlantID: 1, ClusterID: c1.ID, HouseholdCode: "HH-BAD", PeriodMonth: "2026-04",
			ExemptNo: fmt.Sprintf("EX-BAD-%v", badAmt), HouseholdName: "超限户", ExemptYuan: badAmt,
			Applicant: "民政员", ApplicantUserID: 201,
		})
		assertHTTPCode(t, err, http.StatusBadRequest)
	}
	ex1 := DestituteExemption{
		PlantID: 1, ClusterID: c1.ID, HouseholdCode: "HH-001", PeriodMonth: "2026-04",
		ExemptNo: "EX-001", HouseholdName: "王大爷", ExemptYuan: 200.00,
		Applicant: "民政员", ApplicantUserID: 201,
	}
	if err := CreateExemption(db, &ex1); err != nil {
		t.Fatalf("200 yuan boundary should pass, got %v", err)
	}
	exDup := DestituteExemption{
		PlantID: 1, ClusterID: c2.ID, HouseholdCode: "HH-001", PeriodMonth: "2026-04",
		ExemptNo: "EX-002", HouseholdName: "王大爷", ExemptYuan: 50,
		Applicant: "民政员", ApplicantUserID: 201,
	}
	assertHTTPCode(t, CreateExemption(db, &exDup), http.StatusConflict)

	// 财政转移支付同厂站同月 409 防重 & 财政凭证号全库唯一 409 防重
	tr1 := FiscalTransfer{
		PlantID: 1, PeriodMonth: "2026-04", TransferNo: "TR-P1-04",
		GrantYuan: 12000, VoucherNo: "VCH-202604-01",
		Proposer: "财政专干A", ProposerUserID: 301,
	}
	if err := CreateTransfer(db, &tr1); err != nil {
		t.Fatal(err)
	}
	trDupMonth := FiscalTransfer{
		PlantID: 1, PeriodMonth: "2026-04", TransferNo: "TR-P1-04-DUP",
		GrantYuan: 1000, VoucherNo: "VCH-202604-02",
		Proposer: "财政专干A", ProposerUserID: 301,
	}
	assertHTTPCode(t, CreateTransfer(db, &trDupMonth), http.StatusConflict)

	trDupVoucher := FiscalTransfer{
		PlantID: 2, PeriodMonth: "2026-04", TransferNo: "TR-P2-04",
		GrantYuan: 8000, VoucherNo: "VCH-202604-01",
		Proposer: "财政专干B", ProposerUserID: 302,
	}
	assertHTTPCode(t, CreateTransfer(db, &trDupVoucher), http.StatusConflict)
}

func TestPendingExemptionBlocksFiscalTransferAndBillPrecondition(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	c1 := seedCluster(t, db, 1, "CLU-TR-1", 2.5)

	// 无当月账单时禁止申报财政运维转移支付
	err := CreateTransfer(db, &FiscalTransfer{
		PlantID: 1, PeriodMonth: "2026-06", TransferNo: "TR-NOBILL",
		GrantYuan: 5000, VoucherNo: "VCH-NOBILL",
		Proposer: "专干甲", ProposerUserID: 401,
	})
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 建账单后允许申报转移支付
	b := ClusterWaterBill{
		PlantID: 1, ClusterID: c1.ID, PeriodMonth: "2026-06", BillNo: "B-202606-1",
		VolumeM3: 200, Creator: "抄表员", CreatorUserID: 400,
	}
	if err := CreateBill(db, &b, now); err != nil {
		t.Fatal(err)
	}
	ex := DestituteExemption{
		PlantID: 1, ClusterID: c1.ID, HouseholdCode: "HH-TK-6", PeriodMonth: "2026-06",
		ExemptNo: "EX-202606-1", HouseholdName: "张老汉", ExemptYuan: 160,
		Applicant: "民政员", ApplicantUserID: 402,
	}
	if err := CreateExemption(db, &ex); err != nil {
		t.Fatal(err)
	}
	tr := FiscalTransfer{
		PlantID: 1, PeriodMonth: "2026-06", TransferNo: "TR-202606-1",
		GrantYuan: 15000, VoucherNo: "VCH-202606-1",
		Proposer: "财政申报员", ProposerUserID: 401,
	}
	if err := CreateTransfer(db, &tr); err != nil {
		t.Fatal(err)
	}

	// 同月尚有待双签特困减免单 -> 严禁审批拨付财政补贴
	_, err = ApproveTransfer(db, tr.ID, []uint{1}, "财政审批领导", 405, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// 先异人审批闭环特困减免单
	if _, err := ApproveExemption(db, ex.ID, []uint{1}, "乡镇审批长", 403, now); err != nil {
		t.Fatal(err)
	}

	// 全部特困减免闭环后，异人双签拨付财政补贴成功
	approved, err := ApproveTransfer(db, tr.ID, []uint{1}, "财政审批领导", 405, now)
	if err != nil {
		t.Fatalf("expected transfer approval to succeed after exemptions closed, got %v", err)
	}
	if approved.Status != TransferStatusApproved || approved.ApproverUserID != 405 || approved.ApprovedAt == nil {
		t.Fatalf("unexpected approved transfer: %+v", approved)
	}
}

func TestDualSignStrictAndConcurrentRace(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	c := seedCluster(t, db, 1, "CLU-RACE", 2.5)

	bill := ClusterWaterBill{
		PlantID: 1, ClusterID: c.ID, PeriodMonth: "2026-07", BillNo: "B-RACE-1",
		VolumeM3: 100, Creator: "Alice", CreatorUserID: 501,
	}
	if err := CreateBill(db, &bill, now); err != nil {
		t.Fatal(err)
	}
	// 严格异人门禁：ReviewerUserID==0 / 同 UserID / TrimSpace+EqualFold 同名全部拦截
	if _, err := VerifyBill(db, bill.ID, []uint{1}, 250, "RCPT-R0", "Bob", 0, now); err == nil {
		t.Fatal("reviewerID=0 must fail")
	}
	if _, err := VerifyBill(db, bill.ID, []uint{1}, 250, "RCPT-R1", "Bob", 501, now); err == nil {
		t.Fatal("same userID must fail")
	}
	if _, err := VerifyBill(db, bill.ID, []uint{1}, 250, "RCPT-R2", "  alice ", 502, now); err == nil {
		t.Fatal("same name case-insensitive must fail")
	}

	ex := DestituteExemption{
		PlantID: 1, ClusterID: c.ID, HouseholdCode: "HH-RACE", PeriodMonth: "2026-07",
		ExemptNo: "EX-RACE-1", HouseholdName: "李大娘", ExemptYuan: 120,
		Applicant: "Carol", ApplicantUserID: 503,
	}
	if err := CreateExemption(db, &ex); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveExemption(db, ex.ID, []uint{1}, "  CAROL ", 504, now); err == nil {
		t.Fatal("same name exempt approve must fail")
	}
	if _, err := ApproveExemption(db, ex.ID, []uint{1}, "Dave", 503, now); err == nil {
		t.Fatal("same userID exempt approve must fail")
	}

	tr := FiscalTransfer{
		PlantID: 1, PeriodMonth: "2026-07", TransferNo: "TR-RACE-1",
		GrantYuan: 9000, VoucherNo: "VCH-RACE-1",
		Proposer: "Eve", ProposerUserID: 505,
	}
	if err := CreateTransfer(db, &tr); err != nil {
		t.Fatal(err)
	}

	const workers = 8
	// 1. 并发核销同一水费账单 -> 仅成功 1 次
	var wg sync.WaitGroup
	var mu sync.Mutex
	billOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := VerifyBill(db, bill.ID, []uint{1}, 250, fmt.Sprintf("RCPT-CONC-%d", idx), fmt.Sprintf("核销员%d", idx), uint(600+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				billOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if billOK != 1 {
		t.Fatalf("concurrent bill verify count=%d, want 1", billOK)
	}

	// 2. 并发审批同一特困减免单 -> 仅成功 1 次
	exOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveExemption(db, ex.ID, []uint{1}, fmt.Sprintf("审批员%d", idx), uint(700+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				exOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if exOK != 1 {
		t.Fatalf("concurrent exempt approve count=%d, want 1", exOK)
	}

	// 同名/同 UID 拦截转移支付审批
	if _, err := ApproveTransfer(db, tr.ID, []uint{1}, " eve ", 506, now); err == nil {
		t.Fatal("same name transfer approve must fail")
	}
	if _, err := ApproveTransfer(db, tr.ID, []uint{1}, "Frank", 505, now); err == nil {
		t.Fatal("same userID transfer approve must fail")
	}

	// 3. 并发审批同一财政转移支付单 -> 仅成功 1 次
	trOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveTransfer(db, tr.ID, []uint{1}, fmt.Sprintf("财政领导%d", idx), uint(800+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				trOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if trOK != 1 {
		t.Fatalf("concurrent transfer approve count=%d, want 1", trOK)
	}
}

func TestFutureBilledAtRejectedAndHTTPDTOForgeryBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().UTC()
	if err := db.Create(&model.User{Base: model.Base{ID: 60}, Username: "rf_op", Name: "农水收费专员"}).Error; err != nil {
		t.Fatal(err)
	}
	c := seedCluster(t, db, 1, "CLU-DTO-1", 3.0)

	// Engine 直接拒绝未来 BilledAt (> now + 1m)
	future := now.Add(2 * time.Minute)
	err := CreateBill(db, &ClusterWaterBill{
		PlantID: 1, ClusterID: c.ID, PeriodMonth: "2026-08", BillNo: "B-FUT-1",
		VolumeM3: 100, BilledAt: &future, Creator: "农水收费专员", CreatorUserID: 60,
	}, now)
	assertHTTPCode(t, err, http.StatusBadRequest)

	// HTTP 专用 DTO 防伪造验证
	r := gin.New()
	g := r.Group("/api/biz/t82-rural-fee", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 60, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造联户 ID 与 Status
	cluBody := `{"id":999,"plantId":1,"clusterCode":"CLU-HTTP-1","villageName":"大河村","householdCount":30,"unitPriceYuan":2.5,"status":"暂停供水"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-rural-fee/clusters", bytes.NewBufferString(cluBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("cluster POST status=%d body=%s", w.Code, w.Body.String())
	}
	var cluResp struct {
		Data VillageCluster `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cluResp); err != nil {
		t.Fatal(err)
	}
	if cluResp.Data.ID == 999 || cluResp.Data.Status != ClusterStatusNormal {
		t.Fatalf("cluster DTO forgery leaked: %+v", cluResp.Data)
	}

	// 2. 伪造账单 ID/ReceivableYuan/PaidYuan/BankReceiptNo/BilledAt(2099)/Status/Creator/Reviewer
	billBody := fmt.Sprintf(`{"id":888,"plantId":1,"clusterId":%d,"periodMonth":"2026-08","billNo":"BILL-HTTP-1","volumeM3":100,"receivableYuan":1,"paidYuan":1000,"bankReceiptNo":"FAKE-R","billedAt":"2099-01-01T00:00:00Z","status":"已核销","creator":"伪造人","reviewer":"伪造复核"}`, cluResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-rural-fee/bills", bytes.NewBufferString(billBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("bill POST status=%d body=%s", w.Code, w.Body.String())
	}
	var billResp struct {
		Data ClusterWaterBill `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &billResp); err != nil {
		t.Fatal(err)
	}
	b := billResp.Data
	if b.ID == 888 || b.ReceivableYuan != 250 || b.PaidYuan != 0 || b.BankReceiptNo != "" ||
		b.Status != BillStatusPending || b.Creator != "农水收费专员" || b.Reviewer != "" ||
		b.BilledAt == nil || b.BilledAt.Year() >= 2099 {
		t.Fatalf("bill DTO forgery leaked: %+v", b)
	}

	// 3. 伪造特困减免 Status/Approver
	exBody := fmt.Sprintf(`{"id":777,"plantId":1,"clusterId":%d,"householdCode":"HH-HTTP-1","periodMonth":"2026-08","exemptNo":"EX-HTTP-1","householdName":"赵五","exemptYuan":100,"status":"已减免","approver":"伪造审批"}`, cluResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-rural-fee/exempts", bytes.NewBufferString(exBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("exempt POST status=%d body=%s", w.Code, w.Body.String())
	}
	var exResp struct {
		Data DestituteExemption `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &exResp); err != nil {
		t.Fatal(err)
	}
	if exResp.Data.ID == 777 || exResp.Data.Status != ExemptStatusPending || exResp.Data.Approver != "" || exResp.Data.Applicant != "农水收费专员" {
		t.Fatalf("exempt DTO forgery leaked: %+v", exResp.Data)
	}

	// 4. 伪造财政转移支付 Status/Approver
	trBody := `{"id":666,"plantId":1,"periodMonth":"2026-08","transferNo":"TR-HTTP-1","grantYuan":10000,"voucherNo":"VCH-HTTP-1","status":"已拨付到账","approver":"伪造审批"}`
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-rural-fee/transfers", bytes.NewBufferString(trBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("transfer POST status=%d body=%s", w.Code, w.Body.String())
	}
	var trResp struct {
		Data FiscalTransfer `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &trResp); err != nil {
		t.Fatal(err)
	}
	if trResp.Data.ID == 666 || trResp.Data.Status != TransferStatusPending || trResp.Data.Approver != "" || trResp.Data.Proposer != "农水收费专员" {
		t.Fatalf("transfer DTO forgery leaked: %+v", trResp.Data)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青山乡供水站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "绿水镇供水站"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		m    any
		want int64
	}{
		{&VillageCluster{}, 4},
		{&ClusterWaterBill{}, 4},
		{&DestituteExemption{}, 4},
		{&FiscalTransfer{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T count=%d, want %d", tc.m, cnt, tc.want)
		}
	}

	// 验证演示数据前置态合法：2026-04 财政转移支付单可直接由异人双签拨付通过
	var tr FiscalTransfer
	if err := db.Where("status = ?", TransferStatusPending).First(&tr).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveTransfer(db, tr.ID, []uint{tr.PlantID}, "县财政局复核科长", 8888, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending transfer should pass dual-sign approval, got %v", err)
	}
}
