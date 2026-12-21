package ciscredit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedAccount(t *testing.T, db *gorm.DB, acc ArrearsAccount) ArrearsAccount {
	t.Helper()
	if acc.Status == "" {
		acc.Status = AccountStatusArrears
	}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatal(err)
	}
	return acc
}

func newTestRouter(db *gorm.DB, scopeFn func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t81-cis-credit"), db)
	return r
}

func doJSON(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		buf = bytes.NewReader(raw)
	} else {
		buf = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestScopeIsolationAndEmptyScope(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error

	seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-P1", CustomerName: "一水厂户", CustomerType: CustomerTypeResident,
		ArrearsYuan: 500, LateFeeYuan: 25, OverdueDays: 40, NoticeCount: 2,
	})
	p2Acc := seedAccount(t, db, ArrearsAccount{
		PlantID: 2, AccountNo: "ACC-P2", CustomerName: "二水厂户", CustomerType: CustomerTypeCommercial,
		ArrearsYuan: 800, LateFeeYuan: 40, OverdueDays: 40, NoticeCount: 2,
	})

	// 1. 无 scope 时查询和写入均返回 403
	var curScope *mw.Scope
	r := newTestRouter(db, func() *mw.Scope { return curScope })
	if w := doJSON(r, http.MethodGet, "/biz/t81-cis-credit/accounts", nil); w.Code != http.StatusForbidden {
		t.Fatalf("missing scope GET expected 403, got %d", w.Code)
	}
	if w := doJSON(r, http.MethodPost, "/biz/t81-cis-credit/accounts", map[string]any{
		"plantId": 1, "accountNo": "ACC-NO-SCOPE", "customerName": "测试", "customerType": CustomerTypeResident, "arrearsYuan": 100,
	}); w.Code != http.StatusForbidden {
		t.Fatalf("missing scope POST expected 403, got %d", w.Code)
	}

	// 2. 非 admin 空范围：GET 列表返回 200 空集，指定 plantId 返回 403，所有写入一律 403
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	w := doJSON(r, http.MethodGet, "/biz/t81-cis-credit/accounts", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("non-admin empty scope GET expected 200 empty list, got %d body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data struct {
			List []ArrearsAccount `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("non-admin empty scope GET expected 0 rows, got %d", len(listResp.Data.List))
	}
	if w := doJSON(r, http.MethodGet, "/biz/t81-cis-credit/accounts?plantId=1", nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope with plantId expected 403, got %d", w.Code)
	}
	if w := doJSON(r, http.MethodPost, "/biz/t81-cis-credit/accounts", map[string]any{
		"plantId": 1, "accountNo": "ACC-EMPTY", "customerName": "空范围户", "customerType": CustomerTypeResident, "arrearsYuan": 100,
	}); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope POST expected 403, got %d", w.Code)
	}
	if w := doJSON(r, http.MethodPut, "/biz/t81-cis-credit/shutoffs/1/approve", nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope PUT approve expected 403, got %d", w.Code)
	}

	// 3. 单厂站操作员跨厂站查询返回 403，跨厂站写入返回 403，跨厂站关联账户催缴被拒绝
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	if w := doJSON(r, http.MethodGet, "/biz/t81-cis-credit/accounts?plantId=2", nil); w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET expected 403, got %d", w.Code)
	}
	if w := doJSON(r, http.MethodPost, "/biz/t81-cis-credit/accounts", map[string]any{
		"plantId": 2, "accountNo": "ACC-CROSS", "customerName": "跨厂站户", "customerType": CustomerTypeResident, "arrearsYuan": 100,
	}); w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant POST expected 403, got %d", w.Code)
	}
	noticeCross := DunningNotice{
		PlantID: 1, AccountID: p2Acc.ID, NoticeNo: "NT-CROSS", Channel: ChannelSMS, Operator: "操作员甲", OperatorUserID: 101,
	}
	if err := CreateNotice(db, &noticeCross, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross-plant account notice should fail")
	}

	// 4. admin nil PlantIDs 可查询全量厂站
	curScope = &mw.Scope{UserID: 101, Role: "admin", PlantIDs: nil}
	w = doJSON(r, http.MethodGet, "/biz/t81-cis-credit/accounts", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET expected 200, got %d", w.Code)
	}
	listResp.Data.List = nil
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin GET expected 2 rows, got %d", len(listResp.Data.List))
	}
}

func TestLifelineShutoffRedlineLock(t *testing.T) {
	db := testDB(t)

	// 医院/学校/消防建档时即使前端传 IsLifeline=false，服务端强制 IsLifeline=true
	hosp := ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-HOSP-1", CustomerName: "市人民医院",
		CustomerType: CustomerTypeLifeline, IsLifeline: false,
		ArrearsYuan: 15000, LateFeeYuan: 500, OverdueDays: 60,
	}
	if err := CreateAccount(db, &hosp, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if !hosp.IsLifeline || hosp.Status != AccountStatusArrears || hosp.NoticeCount != 0 {
		t.Fatalf("expected lifeline=true status=%s noticeCount=0, got %+v", AccountStatusArrears, hosp)
	}

	// 补足 2 次催缴后仍严禁停水
	now := time.Now().UTC()
	for i := 1; i <= 2; i++ {
		n := DunningNotice{
			PlantID: 1, AccountID: hosp.ID, NoticeNo: fmt.Sprintf("NT-HOSP-%d", i),
			Channel: ChannelRegistered, SentAt: &now, Operator: "催收员", OperatorUserID: 201,
		}
		if err := CreateNotice(db, &n, []uint{1}, now); err != nil {
			t.Fatal(err)
		}
	}
	so := ShutoffOrder{
		PlantID: 1, AccountID: hosp.ID, OrderNo: "SO-HOSP-1",
		Reason: "逾期欠费尝试停水", Proposer: "催收员", ProposerUserID: 201,
	}
	if err := CreateShutoff(db, &so, []uint{1}); err == nil {
		t.Fatal("lifeline hospital account must reject shutoff creation")
	}

	// 普通居民户但勾选保供标志同样禁停
	medHome := ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-MED-1", CustomerName: "居家透析保障户",
		CustomerType: CustomerTypeResident, IsLifeline: true,
		ArrearsYuan: 600, LateFeeYuan: 20, OverdueDays: 45,
	}
	if err := CreateAccount(db, &medHome, []uint{1}); err != nil {
		t.Fatal(err)
	}
	db.Model(&ArrearsAccount{}).Where("id = ?", medHome.ID).Update("notice_count", 3)
	if err := CreateShutoff(db, &ShutoffOrder{
		PlantID: 1, AccountID: medHome.ID, OrderNo: "SO-MED-1",
		Reason: "测试保供锁", Proposer: "催收员", ProposerUserID: 201,
	}, []uint{1}); err == nil {
		t.Fatal("isLifeline=true account must reject shutoff creation")
	}

	// 审批前账户被紧急标记为保供户时，ApproveShutoff 也必须二次拦截
	comm := seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-LATE-LOCK", CustomerName: "临时改建医院户",
		CustomerType: CustomerTypeCommercial, IsLifeline: false,
		ArrearsYuan: 3000, LateFeeYuan: 100, OverdueDays: 45, NoticeCount: 2,
	})
	order := ShutoffOrder{
		PlantID: 1, AccountID: comm.ID, OrderNo: "SO-LATE-LOCK",
		Reason: "满次催缴停水", Proposer: "催收员A", ProposerUserID: 201,
	}
	if err := CreateShutoff(db, &order, []uint{1}); err != nil {
		t.Fatal(err)
	}
	db.Model(&ArrearsAccount{}).Where("id = ?", comm.ID).Update("is_lifeline", true)
	if _, err := ApproveShutoff(db, order.ID, []uint{1}, "所长B", 202, now); err == nil {
		t.Fatal("approve shutoff must block account switched to lifeline")
	}
}

func TestShutoffNoticeAndOverdueGatesAndDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 逾期天数不足 30 天（即使满 2 次催缴）禁止停水
	shortOverdue := seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-SHORT", CustomerName: "短逾期户",
		CustomerType: CustomerTypeCommercial, ArrearsYuan: 2000, LateFeeYuan: 50,
		OverdueDays: 29, NoticeCount: 2,
	})
	if err := CreateShutoff(db, &ShutoffOrder{
		PlantID: 1, AccountID: shortOverdue.ID, OrderNo: "SO-SHORT",
		Reason: "逾期29天", Proposer: "Alice", ProposerUserID: 301,
	}, []uint{1}); err == nil {
		t.Fatal("overdueDays < 30 must reject shutoff")
	}

	// 2. 催缴不足 2 次禁止停水；补齐 2 次后允许申请且禁止重复未结清待双签单
	acc := ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-GATE", CustomerName: "满期欠费商户",
		CustomerType: CustomerTypeCommercial, ArrearsYuan: 5000, LateFeeYuan: 250,
		OverdueDays: 35,
	}
	if err := CreateAccount(db, &acc, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := CreateShutoff(db, &ShutoffOrder{
		PlantID: 1, AccountID: acc.ID, OrderNo: "SO-N0",
		Reason: "0次催缴", Proposer: "Alice", ProposerUserID: 301,
	}, []uint{1}); err == nil {
		t.Fatal("0 notice must reject shutoff")
	}
	if err := CreateNotice(db, &DunningNotice{
		PlantID: 1, AccountID: acc.ID, NoticeNo: "NT-G1", Channel: ChannelSMS,
		SentAt: &now, Operator: "Alice", OperatorUserID: 301,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateShutoff(db, &ShutoffOrder{
		PlantID: 1, AccountID: acc.ID, OrderNo: "SO-N1",
		Reason: "1次催缴", Proposer: "Alice", ProposerUserID: 301,
	}, []uint{1}); err == nil {
		t.Fatal("1 notice must reject shutoff")
	}
	if err := CreateNotice(db, &DunningNotice{
		PlantID: 1, AccountID: acc.ID, NoticeNo: "NT-G2", Channel: ChannelDoorToDoor,
		SentAt: &now, Operator: "Alice", OperatorUserID: 301,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	var refreshed ArrearsAccount
	_ = db.First(&refreshed, acc.ID).Error
	if refreshed.NoticeCount != 2 {
		t.Fatalf("expected notice_count=2, got %d", refreshed.NoticeCount)
	}

	order := ShutoffOrder{
		PlantID: 1, AccountID: acc.ID, OrderNo: "SO-OK-1",
		Reason: "满2次催缴逾期35天停水", Proposer: "Alice", ProposerUserID: 301,
	}
	if err := CreateShutoff(db, &order, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 同账户存在待双签停水令时拒绝重复申请
	if err := CreateShutoff(db, &ShutoffOrder{
		PlantID: 1, AccountID: acc.ID, OrderNo: "SO-OK-DUP",
		Reason: "重复申请", Proposer: "Bob", ProposerUserID: 302,
	}, []uint{1}); err == nil {
		t.Fatal("duplicate pending shutoff for same account must fail")
	}

	// 异人双签校验：ApproverUserID==0、同 ID、同名大小写空格均阻断
	if _, err := ApproveShutoff(db, order.ID, []uint{1}, "Bob", 0, now); err == nil {
		t.Fatal("approverID=0 must fail")
	}
	if _, err := ApproveShutoff(db, order.ID, []uint{1}, "Bob", 301, now); err == nil {
		t.Fatal("same userID must fail")
	}
	if _, err := ApproveShutoff(db, order.ID, []uint{1}, "  aLiCe ", 302, now); err == nil {
		t.Fatal("same name (case-insensitive) must fail")
	}

	// 并发异人审批仅成功 1 次
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveShutoff(db, order.ID, []uint{1}, fmt.Sprintf("主管%d", idx), uint(400+idx), now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent shutoff approve okCount=%d, want 1", okCount)
	}

	var gotAcc ArrearsAccount
	_ = db.First(&gotAcc, acc.ID).Error
	if gotAcc.Status != AccountStatusShutoff {
		t.Fatalf("account status=%s, want %s", gotAcc.Status, AccountStatusShutoff)
	}
}

func TestConcurrentLateFeeWaiverPreventsNegative(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	acc := seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-WAIVE", CustomerName: "违约金减免户",
		CustomerType: CustomerTypeCommercial, ArrearsYuan: 2000, LateFeeYuan: 100.00,
		OverdueDays: 40, NoticeCount: 2,
	})

	// 超额申请直接拦截
	if err := CreateWaiver(db, &FeeWaiverRestore{
		PlantID: 1, AccountID: acc.ID, RecordNo: "WV-OVER", ActionType: ActionTypeWaive,
		WaiveYuan: 100.01, Proposer: "客服A", ProposerUserID: 501,
	}, []uint{1}); err == nil {
		t.Fatal("waive exceeding late fee must fail")
	}

	// 同时创建 4 笔 60 元待双签减免单，然后并发异人审批：仅 1 笔可成功，余额必须为 40.00 绝不为负
	ids := make([]uint, 0, 4)
	for i := 0; i < 4; i++ {
		w := FeeWaiverRestore{
			PlantID: 1, AccountID: acc.ID, RecordNo: fmt.Sprintf("WV-CONC-%d", i),
			ActionType: ActionTypeWaive, WaiveYuan: 60.00,
			Proposer: "客服A", ProposerUserID: 501,
		}
		if err := CreateWaiver(db, &w, []uint{1}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i, wid := range ids {
		wg.Add(1)
		go func(idx int, id uint) {
			defer wg.Done()
			if _, err := ApproveWaiver(db, id, []uint{1}, fmt.Sprintf("财务主管%d", idx), uint(600+idx), now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i, wid)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent waive okCount=%d, want 1", okCount)
	}

	var gotAcc ArrearsAccount
	_ = db.First(&gotAcc, acc.ID).Error
	if gotAcc.LateFeeYuan != 40.00 {
		t.Fatalf("remaining lateFeeYuan=%v, want 40.00", gotAcc.LateFeeYuan)
	}
}

func TestRestorePaymentGateBankReceiptDedupAndClosure(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	acc := seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-RESTORE", CustomerName: "待复水户",
		CustomerType: CustomerTypeResident, ArrearsYuan: 1000.00, LateFeeYuan: 50.00,
		OverdueDays: 45, NoticeCount: 2, Status: AccountStatusArrears,
	})
	so := ShutoffOrder{
		PlantID: 1, AccountID: acc.ID, OrderNo: "SO-RESTORE",
		Reason: "逾期停水", Proposer: "催收员A", ProposerUserID: 701,
	}
	if err := CreateShutoff(db, &so, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveShutoff(db, so.ID, []uint{1}, "所长B", 702, now); err != nil {
		t.Fatal(err)
	}

	// 1. 缴费不足额（总欠 1050.00，实缴 1049.98 < Round2(1050-0.01)=1049.99）禁复水
	under := FeeWaiverRestore{
		PlantID: 1, AccountID: acc.ID, RecordNo: "RS-UNDER",
		ActionType: ActionTypeRestore, PaidYuan: 1049.98, BankReceiptNo: "BNK-UNIQUE-001",
		Proposer: "出纳Alice", ProposerUserID: 711,
	}
	if err := CreateWaiver(db, &under, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveWaiver(db, under.ID, []uint{1}, "财务经理Bob", 712, now); err == nil {
		t.Fatal("underpaid restore must be rejected")
	}

	// 2. 相同银行回单号重复提交返回 409 Conflict；审批时发现历史重复回单号亦返回 409 Conflict
	dup := FeeWaiverRestore{
		PlantID: 1, AccountID: acc.ID, RecordNo: "RS-DUP-RCPT",
		ActionType: ActionTypeRestore, PaidYuan: 1050.00, BankReceiptNo: "BNK-UNIQUE-001",
		Proposer: "出纳Alice", ProposerUserID: 711,
	}
	err := CreateWaiver(db, &dup, []uint{1})
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("duplicate bankReceiptNo expected 409, got %v", err)
	}
	dirtyDup := FeeWaiverRestore{
		PlantID: 1, AccountID: acc.ID, RecordNo: "RS-DIRTY-RCPT",
		ActionType: ActionTypeRestore, PaidYuan: 1050.00, BankReceiptNo: "BNK-UNIQUE-001",
		Proposer: "出纳Alice", ProposerUserID: 711, Status: WaiverStatusPending,
	}
	if err := db.Create(&dirtyDup).Error; err != nil {
		t.Fatal(err)
	}
	_, err = ApproveWaiver(db, dirtyDup.ID, []uint{1}, "财务经理Bob", 712, now)
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("approve duplicate bankReceiptNo expected 409, got %v", err)
	}

	// 3. 足额缴费复水：校验异人双签（阻断同ID与大小写同名），并发审批仅 1 次成功并完成账户清零与停水令闭环
	full := FeeWaiverRestore{
		PlantID: 1, AccountID: acc.ID, RecordNo: "RS-FULL",
		ActionType: ActionTypeRestore, PaidYuan: 1049.99, BankReceiptNo: "BNK-UNIQUE-002",
		Proposer: "出纳Alice", ProposerUserID: 711,
	}
	if err := CreateWaiver(db, &full, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveWaiver(db, full.ID, []uint{1}, "财务经理Bob", 711, now); err == nil {
		t.Fatal("same userID waiver approve must fail")
	}
	if _, err := ApproveWaiver(db, full.ID, []uint{1}, "  出纳alice ", 712, now); err == nil {
		t.Fatal("same name (case-insensitive) waiver approve must fail")
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveWaiver(db, full.ID, []uint{1}, fmt.Sprintf("财务复核%d", idx), uint(720+idx), now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent restore approve okCount=%d, want 1", okCount)
	}

	var finalAcc ArrearsAccount
	_ = db.First(&finalAcc, acc.ID).Error
	if finalAcc.Status != AccountStatusRestored || finalAcc.ArrearsYuan != 0 || finalAcc.LateFeeYuan != 0 {
		t.Fatalf("expected restored zeroed account, got %+v", finalAcc)
	}

	var finalSO ShutoffOrder
	_ = db.First(&finalSO, so.ID).Error
	if finalSO.Status != ShutoffStatusRestored || finalSO.RestoredAt == nil {
		t.Fatalf("expected shutoff order closed with restoredAt, got %+v", finalSO)
	}

	// 已结清复供账户禁止再登记催缴
	if err := CreateNotice(db, &DunningNotice{
		PlantID: 1, AccountID: acc.ID, NoticeNo: "NT-AFTER-RESTORE",
		Channel: ChannelSMS, SentAt: &now, Operator: "催收员", OperatorUserID: 701,
	}, []uint{1}, now); err == nil {
		t.Fatal("restored account must reject new notice")
	}
}

func TestFutureSentAtRejectedAndDTOPreventsForgery(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 801}, Username: "collector", Name: "催收专员王明"}).Error

	acc := seedAccount(t, db, ArrearsAccount{
		PlantID: 1, AccountNo: "ACC-DTO", CustomerName: "防伪造户",
		CustomerType: CustomerTypeCommercial, ArrearsYuan: 3000, LateFeeYuan: 120,
		OverdueDays: 35, NoticeCount: 0,
	})

	// Engine 层直接拒绝未来 SentAt (> now + 1m)
	future := time.Now().UTC().Add(2 * time.Minute)
	if err := CreateNotice(db, &DunningNotice{
		PlantID: 1, AccountID: acc.ID, NoticeNo: "NT-FUTURE",
		Channel: ChannelSMS, SentAt: &future, Operator: "催收专员王明", OperatorUserID: 801,
	}, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("engine must reject future sentAt")
	}

	// HTTP 层使用专用 DTO 屏蔽伪造字段并强制覆写 SentAt = now.UTC()
	r := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}}
	})

	wAcc := doJSON(r, http.MethodPost, "/biz/t81-cis-credit/accounts", map[string]any{
		"id": 9999, "plantId": 1, "accountNo": "ACC-FORGE-1", "customerName": "伪造测试医院",
		"customerType": CustomerTypeLifeline, "isLifeline": false,
		"arrearsYuan": 2500, "lateFeeYuan": 100, "overdueDays": 40,
		"noticeCount": 99, "status": AccountStatusRestored,
	})
	if wAcc.Code != http.StatusOK {
		t.Fatalf("createAccount failed: %d %s", wAcc.Code, wAcc.Body.String())
	}
	var gotAcc ArrearsAccount
	_ = db.Where("account_no = ?", "ACC-FORGE-1").First(&gotAcc).Error
	if gotAcc.ID == 9999 || gotAcc.NoticeCount != 0 || gotAcc.Status != AccountStatusArrears || !gotAcc.IsLifeline {
		t.Fatalf("forged account fields leaked: %+v", gotAcc)
	}

	wNotice := doJSON(r, http.MethodPost, "/biz/t81-cis-credit/notices", map[string]any{
		"id": 8888, "plantId": 1, "accountId": acc.ID, "noticeNo": "NT-HTTP-1",
		"channel":  ChannelDoorToDoor,
		"sentAt":   time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"operator": "伪造人", "operatorUserId": 999,
	})
	if wNotice.Code != http.StatusOK {
		t.Fatalf("createNotice failed: %d %s", wNotice.Code, wNotice.Body.String())
	}
	var gotNotice DunningNotice
	_ = db.Where("notice_no = ?", "NT-HTTP-1").First(&gotNotice).Error
	if gotNotice.ID == 8888 || gotNotice.Operator != "催收专员王明" || gotNotice.OperatorUserID != 801 {
		t.Fatalf("forged notice fields leaked: %+v", gotNotice)
	}
	if gotNotice.SentAt == nil || gotNotice.SentAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("sentAt was not overridden by server: %v", gotNotice.SentAt)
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
		{&ArrearsAccount{}, 6},
		{&DunningNotice{}, 6},
		{&ShutoffOrder{}, 4},
		{&FeeWaiverRestore{}, 4},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 验证包含医院保供户、满次催缴待停水工商户与已停水待复水户
	var hospCnt, commCnt, shutCnt int64
	_ = db.Model(&ArrearsAccount{}).Where("customer_type = ? AND is_lifeline = ?", CustomerTypeLifeline, true).Count(&hospCnt).Error
	_ = db.Model(&ArrearsAccount{}).Where("customer_type = ? AND notice_count >= 2 AND status = ?", CustomerTypeCommercial, AccountStatusArrears).Count(&commCnt).Error
	_ = db.Model(&ArrearsAccount{}).Where("status = ?", AccountStatusShutoff).Count(&shutCnt).Error
	if hospCnt < 1 || commCnt < 1 || shutCnt < 1 {
		t.Fatalf("demo scenarios missing: hosp=%d comm=%d shut=%d", hospCnt, commCnt, shutCnt)
	}
}
